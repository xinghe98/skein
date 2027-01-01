package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

type trackedToolCall struct {
	id                 string
	name               string
	title              string
	acpKind            acp.ToolKind
	status             acp.ToolCallStatus
	locations          []acp.ToolCallLocation
	rawInput           json.RawMessage
	prevOutput         string
	emittedOutputBytes int
	additions          int
	deletions          int
	startedAtMs        int64
}

type turnState struct {
	turnID          string
	startedAt       time.Time
	promptCtx       context.Context
	promptCancel    context.CancelFunc
	done                   chan struct{}
	cancelRequested        bool
	isReactiveContinuation bool

	// Populated for promoted prompt-steered continuations (Antigravity `promptSteers`).
	steerSettledCh chan struct{}
	steerResp      acp.PromptResponse
	steerErr       error

	// Streaming message & reasoning segment accumulators (protected by sessionHandle.mu).
	thoughtSeq       int
	activeThoughtID  string
	thoughtStartedAt time.Time

	msgSeq           int
	activeMsgID      string
	activeMsg        strings.Builder
	activeMsgEmitted bool
	reconcileSkipBuf strings.Builder
	seenRawMsgs      []string
}

type sessionHandle struct {
	profile   harnessProfile
	cfg       adapter.SessionConfig
	cwd       string
	transport sessionTransport
	conn      *acp.ClientSideConnection
	bridge    *acpClientBridge

	sessionCtx    context.Context
	sessionCancel context.CancelFunc
	closeOnce     sync.Once

	turnSeq     atomic.Uint64
	approvalSeq atomic.Uint64

	mu                          sync.Mutex
	closed                      bool
	unexpectedDisconnectEmitted bool
	suppressReplay              bool

	acpSessionID    acp.SessionId
	agentCaps       acp.AgentCapabilities
	sessionSteering bool
	promptSteers    bool
	caps            protocol.Capabilities

	title             string
	model             string
	reasoningEffort   string
	accessMode        protocol.AccessMode
	status            protocol.SessionStatus
	models            []protocol.ModelInfo
	onModelsChanged   func([]protocol.ModelInfo)
	commands          []protocol.SlashCommand
	onCommandsChanged func([]protocol.SlashCommand)

	configOptions        []acp.SessionConfigOption
	modelConfigID        acp.SessionConfigId
	thoughtConfigID      acp.SessionConfigId
	thoughtOptions       []string
	thoughtWireValues    map[string]string
	legacyModels         *acpLegacyModels
	variantByModelEffort map[string]map[string]string
	variantToBase        map[string]acpCollapsedVariant
	modeConfigID         acp.SessionConfigId
	modeOptionValues     []string
	currentUpstreamMode  string
	hasLegacyModes       bool
	legacyModeValues     []string

	prevUsage    acp.Usage
	hasPrevUsage bool

	prevReportedCostUSD float64
	hasPrevReportedCost bool
	turnReportedCostUSD  float64
	hasTurnReportedCost  bool
	lastContextUsed      int64
	lastContextSize      int64
	hasTurnContextUpdate bool

	activeTurn           *turnState
	steeringTurn         *turnState
	unsolicitedTurn      *turnState
	unsolicitedIdleTimer *time.Timer
	reconcileCapture     *loadReconcileCapture
	bgWatchCancel        context.CancelFunc
	bgWatchDone          chan struct{}
	bgTimingOverride     *bgWatchTiming
	replayTailUntil      time.Time
	pendingPerms            map[string]context.CancelFunc
	tools                   map[string]*trackedToolCall
	activeBgTools           map[string]*trackedToolCall
	seenToolTerminal        map[string]acp.ToolCallStatus
	pendingSubagentWakeups  int
	pendingBgSubagents      []protocol.BackgroundActivity
	lastEmittedBgSubagents  int
	lastEmittedBgTools      int
	lastEmittedBgItems      []protocol.BackgroundActivity
	processedBgControlTools map[string]struct{}
	reconciledTools         map[string]struct{}
	reconciledMsgs          []string
	diffs                   *diffTracker
}

var (
	_ adapter.SessionHandle          = (*sessionHandle)(nil)
	_ adapter.ResumeTokenProvider    = (*sessionHandle)(nil)
	_ adapter.ReasoningEffortSetter  = (*sessionHandle)(nil)
	_ adapter.ActiveModelProvider    = (*sessionHandle)(nil)
	_ adapter.ModelCatalogObserver   = (*sessionHandle)(nil)
	_ adapter.CommandCatalogObserver = (*sessionHandle)(nil)
)

func startACPSession(
	ctx context.Context,
	profile harnessProfile,
	cfg adapter.SessionConfig,
	cwd string,
	transport sessionTransport,
) (*sessionHandle, error) {
	sessionCtx, sessionCancel := context.WithCancel(context.Background())

	accessMode := cfg.AccessMode
	if accessMode == "" {
		accessMode = protocol.AccessAsk
	}

	s := &sessionHandle{
		profile:         profile,
		cfg:             cfg,
		cwd:             cwd,
		transport:       transport,
		sessionCtx:      sessionCtx,
		sessionCancel:   sessionCancel,
		accessMode:      accessMode,
		status:          protocol.SessionIdle,
		model:           strings.TrimSpace(cfg.Model),
		reasoningEffort: strings.TrimSpace(cfg.ReasoningEffort),
		promptSteers:    profile.kind == protocol.HarnessAntigravity,
		caps:            baselineCapabilitiesFor(profile.kind),
		pendingPerms:            make(map[string]context.CancelFunc),
		tools:                   make(map[string]*trackedToolCall),
		activeBgTools:           make(map[string]*trackedToolCall),
		seenToolTerminal:        make(map[string]acp.ToolCallStatus),
		processedBgControlTools: make(map[string]struct{}),
		reconciledTools:         make(map[string]struct{}),
		diffs:                   newDiffTracker(cwd),
	}
	s.bridge = &acpClientBridge{session: s}
	stdoutTee := newACPStdoutTeeReader(transport.Stdout(), func(line []byte) {
		if legacy := extractLegacyModelsFromLine(line); legacy != nil {
			s.mu.Lock()
			s.legacyModels = legacy
			s.mu.Unlock()
		}
	})
	defer stdoutTee.stopCapturing()
	s.conn = acp.NewClientSideConnection(s.bridge, transport.Stdin(), stdoutTee)
	s.conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))

	handshakeCtx := ctx
	var handshakeCancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		handshakeCtx, handshakeCancel = context.WithTimeout(ctx, defaultHandshakeTimeout)
		defer handshakeCancel()
	}

	initResp, err := s.conn.Initialize(handshakeCtx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo: &acp.Implementation{
			Name:    "skein",
			Title:   acp.Ptr("Skein"),
			Version: "0.1.0",
		},
		ClientCapabilities: acp.ClientCapabilities{
			Fs:       acp.FileSystemCapabilities{ReadTextFile: false, WriteTextFile: false},
			Terminal: false,
			Session: &acp.ClientSessionCapabilities{
				ConfigOptions: &acp.SessionConfigOptionsCapabilities{
					Boolean: &acp.BooleanConfigOptionCapabilities{},
				},
				Notices: &acp.NoticeCapabilities{},
			},
			Elicitation: &acp.ElicitationCapabilities{
				Form: &acp.ElicitationFormCapabilities{},
				Url:  &acp.ElicitationUrlCapabilities{},
			},
		},
	})
	if err != nil {
		sessionCancel()
		return nil, s.wrapHandshakeError("ACP initialize failed", err)
	}

	s.mu.Lock()
	s.agentCaps = initResp.AgentCapabilities
	s.sessionSteering = acpMetaSupportsSteering(initResp.Meta)
	s.promptSteers = profile.kind == protocol.HarnessAntigravity || acpAgentCapsSupportsPromptWhileRunning(initResp.AgentCapabilities.Meta)
	s.caps.CanSteer = s.sessionSteering || s.promptSteers
	s.mu.Unlock()

	if err := s.setupOrResumeSession(handshakeCtx); err != nil {
		sessionCancel()
		return nil, err
	}
	stdoutTee.stopCapturing()

	desiredEffort := adapter.NormalizeEffortLevel(cfg.ReasoningEffort)
	if desiredEffort == "" {
		desiredEffort = strings.TrimSpace(cfg.ReasoningEffort)
	}

	// Pass 1: Apply initial Model selection first (updates configOptions including
	// per-model thought_level options on Antigravity 1.5.x).
	if desiredModel := strings.TrimSpace(cfg.Model); desiredModel != "" {
		s.mu.Lock()
		modelCfgID := s.modelConfigID
		currModel := s.model
		sid := s.acpSessionID
		targetVal := desiredModel
		if s.thoughtConfigID == "" && desiredEffort != "" {
			if v := s.resolveVariantValueLocked(desiredModel, desiredEffort); v != "" {
				targetVal = v
			}
		}
		s.mu.Unlock()

		if modelCfgID != "" && !strings.EqualFold(currModel, desiredModel) {
			resp, err := s.conn.SetSessionConfigOption(handshakeCtx, acp.SetSessionConfigOptionRequest{
				ValueId: &acp.SetSessionConfigOptionValueId{
					SessionId: sid,
					ConfigId:  modelCfgID,
					Value:     acp.SessionConfigValueId(targetVal),
				},
			})
			if err != nil {
				sessionCancel()
				return nil, s.wrapHandshakeError("ACP initial model configuration failed", err)
			}
			s.mu.Lock()
			s.applyConfigStateLocked(resp.ConfigOptions, nil)
			if s.model == "" {
				s.model = desiredModel
			}
			s.mu.Unlock()
		}
	}

	// Pass 2: Apply initial ReasoningEffort second using updated thought_level configOptions.
	if desiredEffort != "" {
		s.mu.Lock()
		thoughtCfgID := s.thoughtConfigID
		currEffort := s.reasoningEffort
		sid := s.acpSessionID
		wireVal, supported := s.resolveThoughtWireValueLocked(desiredEffort)
		s.mu.Unlock()

		if thoughtCfgID != "" && supported && !strings.EqualFold(currEffort, desiredEffort) {
			resp, err := s.conn.SetSessionConfigOption(handshakeCtx, acp.SetSessionConfigOptionRequest{
				ValueId: &acp.SetSessionConfigOptionValueId{
					SessionId: sid,
					ConfigId:  thoughtCfgID,
					Value:     acp.SessionConfigValueId(wireVal),
				},
			})
			if err != nil {
				sessionCancel()
				return nil, s.wrapHandshakeError("ACP initial reasoning effort configuration failed", err)
			}
			s.mu.Lock()
			s.applyConfigStateLocked(resp.ConfigOptions, nil)
			s.reasoningEffort = desiredEffort
			s.mu.Unlock()
		}
	}

	// Apply initial access mode upstream when Plan mode is requested or upstream
	// advertises access/autonomy modes (e.g., Factory Droid `autonomy_level` or
	// Antigravity `default`/`accept-edits`/`auto`/`plan`).
	s.mu.Lock()
	upstreamHasAccessModes := hasUpstreamAccessModes(s.modeOptionValues) || hasUpstreamAccessModes(s.legacyModeValues)
	s.mu.Unlock()
	if accessMode == protocol.AccessPlan || upstreamHasAccessModes {
		if err := s.syncUpstreamMode(handshakeCtx, accessMode); err != nil {
			sessionCancel()
			return nil, s.wrapHandshakeError("ACP initial access mode configuration failed", err)
		}
		s.mu.Lock()
		s.accessMode = accessMode
		s.mu.Unlock()
	}

	go s.watchDisconnect()
	return s, nil
}

func (s *sessionHandle) setupOrResumeSession(ctx context.Context) error {
	resumeToken := strings.TrimSpace(s.cfg.ResumeToken)

	s.mu.Lock()
	agentCaps := s.agentCaps
	s.mu.Unlock()

	if resumeToken != "" {
		targetID := acp.SessionId(resumeToken)
		switch {
		case agentCaps.SessionCapabilities.Resume != nil:
			resp, err := s.conn.ResumeSession(ctx, acp.ResumeSessionRequest{
				SessionId:  targetID,
				Cwd:        s.cwd,
				McpServers: []acp.McpServer{},
			})
			if err != nil {
				return s.wrapHandshakeError("ACP session/resume failed", err)
			}
			s.mu.Lock()
			s.acpSessionID = targetID
			s.applyConfigStateLocked(resp.ConfigOptions, resp.Modes)
			s.mu.Unlock()
			return nil

		case agentCaps.LoadSession:
			s.mu.Lock()
			s.suppressReplay = true
			s.mu.Unlock()

			resp, err := s.conn.LoadSession(ctx, acp.LoadSessionRequest{
				SessionId:  targetID,
				Cwd:        s.cwd,
				McpServers: []acp.McpServer{},
			})

			s.mu.Lock()
			s.suppressReplay = false
			if err == nil {
				s.acpSessionID = targetID
				s.applyConfigStateLocked(resp.ConfigOptions, resp.Modes)
			}
			s.mu.Unlock()

			if err != nil {
				return s.wrapHandshakeError("ACP session/load failed", err)
			}
			return nil
		}
	}

	newResp, err := s.conn.NewSession(ctx, acp.NewSessionRequest{
		Cwd:        s.cwd,
		McpServers: []acp.McpServer{},
	})
	if err != nil {
		return s.wrapHandshakeError("ACP session/new failed", err)
	}

	s.mu.Lock()
	s.acpSessionID = newResp.SessionId
	s.applyConfigStateLocked(newResp.ConfigOptions, newResp.Modes)
	s.mu.Unlock()
	return nil
}

func (s *sessionHandle) applyConfigStateLocked(
	opts []acp.SessionConfigOption,
	modes *acp.SessionModeState,
) (modelsChanged bool, updatedModels []protocol.ModelInfo) {
	if opts != nil {
		s.configOptions = opts
		s.modeConfigID = ""
		s.modeOptionValues = nil

		for _, opt := range opts {
			sel := opt.Select
			if sel == nil {
				continue
			}
			isMode := (sel.Category != nil && *sel.Category == acp.SessionConfigOptionCategoryMode) ||
				strings.EqualFold(string(sel.Id), "mode") ||
				strings.EqualFold(string(sel.Id), "autonomy_level")
			if isMode {
				s.modeConfigID = sel.Id
				if sel.CurrentValue != "" {
					s.currentUpstreamMode = string(sel.CurrentValue)
				}
				for _, item := range flattenSelectOptions(sel.Options) {
					s.modeOptionValues = append(s.modeOptionValues, string(item.Value))
				}
			}
		}
	}

	if opts != nil || (len(s.models) == 0 && s.legacyModels != nil) {
		extracted := extractACPModels(fromSDKConfigOptions(opts), s.legacyModels, s.profile)
		s.modelConfigID = extracted.ModelConfigID
		s.thoughtConfigID = extracted.ThoughtConfigID
		s.thoughtOptions = extracted.ThoughtOptions
		s.thoughtWireValues = extracted.ThoughtWireValues
		s.variantByModelEffort = extracted.VariantByModelEffort
		s.variantToBase = extracted.VariantToBase

		if extracted.CurrentModel != "" {
			s.model = extracted.CurrentModel
		}
		if extracted.CurrentEffort != "" {
			s.reasoningEffort = extracted.CurrentEffort
		}
		if len(extracted.Models) > 0 && !modelInfosEqual(s.models, extracted.Models) {
			s.models = extracted.Models
			modelsChanged = true
			updatedModels = adapter.CloneModelInfos(s.models)
		}
	}

	if modes != nil {
		s.hasLegacyModes = len(modes.AvailableModes) > 0 || modes.CurrentModeId != ""
		if modes.CurrentModeId != "" {
			s.currentUpstreamMode = string(modes.CurrentModeId)
		}
		s.legacyModeValues = s.legacyModeValues[:0]
		for _, m := range modes.AvailableModes {
			s.legacyModeValues = append(s.legacyModeValues, string(m.Id))
		}
	}

	s.syncAccessModeFromUpstreamLocked()

	s.caps = protocol.Capabilities{
		CanSteer:            s.sessionSteering || s.promptSteers,
		CanResume:           s.agentCaps.LoadSession || s.agentCaps.SessionCapabilities.Resume != nil,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: s.modelConfigID != "",
		SupportsCancel:      true,
	}
	return modelsChanged, updatedModels
}

func (s *sessionHandle) resolveThoughtWireValueLocked(desiredEffort string) (string, bool) {
	if len(s.thoughtOptions) == 0 {
		return desiredEffort, true
	}
	if wire, ok := s.thoughtWireValues[desiredEffort]; ok && wire != "" {
		return wire, true
	}
	for _, opt := range s.thoughtOptions {
		if strings.EqualFold(opt, desiredEffort) {
			return opt, true
		}
	}
	return "", false
}

func (s *sessionHandle) resolveVariantValueLocked(baseModel, effort string) string {
	if len(s.variantByModelEffort) == 0 {
		return ""
	}
	variants := s.variantByModelEffort[strings.ToLower(strings.TrimSpace(baseModel))]
	if len(variants) == 0 {
		return ""
	}
	if v, ok := variants[effort]; ok {
		return v
	}
	return ""
}

func flattenSelectOptions(opts acp.SessionConfigSelectOptions) []acp.SessionConfigSelectOption {
	if opts.Ungrouped != nil {
		return []acp.SessionConfigSelectOption(*opts.Ungrouped)
	}
	if opts.Grouped != nil {
		var out []acp.SessionConfigSelectOption
		for _, grp := range *opts.Grouped {
			out = append(out, grp.Options...)
		}
		return out
	}
	return nil
}

// Kind implements adapter.SessionHandle.
func (s *sessionHandle) Kind() protocol.HarnessKind {
	return s.profile.kind
}

// Capabilities implements adapter.SessionHandle.
func (s *sessionHandle) Capabilities() protocol.Capabilities {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.caps
}

// ResumeToken implements adapter.ResumeTokenProvider.
func (s *sessionHandle) ResumeToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.acpSessionID)
}

// ActiveModel implements adapter.ActiveModelProvider.
func (s *sessionHandle) ActiveModel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.model
}

// DiscoveredModels implements adapter.ModelCatalogObserver.
func (s *sessionHandle) DiscoveredModels() []protocol.ModelInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return adapter.CloneModelInfos(s.models)
}

// SetOnModelsChanged implements adapter.ModelCatalogObserver.
func (s *sessionHandle) SetOnModelsChanged(fn func([]protocol.ModelInfo)) {
	s.mu.Lock()
	s.onModelsChanged = fn
	s.mu.Unlock()
}

// DiscoveredCommands implements adapter.CommandCatalogObserver.
func (s *sessionHandle) DiscoveredCommands() []protocol.SlashCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	return adapter.CloneSlashCommands(s.commands)
}

// SetOnCommandsChanged implements adapter.CommandCatalogObserver.
func (s *sessionHandle) SetOnCommandsChanged(fn func([]protocol.SlashCommand)) {
	s.mu.Lock()
	s.onCommandsChanged = fn
	s.mu.Unlock()
}

func (s *sessionHandle) applyAvailableCommandsLocked(raw []acp.AvailableCommand) (bool, []protocol.SlashCommand) {
	converted := convertACPAvailableCommands(raw)
	if slashCommandsEqual(s.commands, converted) {
		return false, nil
	}
	s.commands = converted
	return true, adapter.CloneSlashCommands(s.commands)
}

// StartTurn implements adapter.SessionHandle.
func (s *sessionHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.stopBackgroundWatchAndWait(ctx)
	s.emitBackgroundState(0, 0)
	s.flushAndClearUnsolicitedTurn("end_turn")

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrHarnessUnavailable,
			"ACP session is closed",
			map[string]any{"session_id": s.cfg.SessionID},
		)
	}
	if s.activeTurn != nil {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"a prompt turn is already active on this ACP session",
			map[string]any{"session_id": s.cfg.SessionID},
		)
	}

	turnID := strings.TrimSpace(req.TurnID)
	if turnID == "" {
		turnID = fmt.Sprintf("turn-%d", s.turnSeq.Add(1))
	}
	promptCaps := s.agentCaps.PromptCapabilities
	promptCtx, promptCancel := context.WithCancel(s.sessionCtx)
	ts := &turnState{
		turnID:       turnID,
		startedAt:    time.Now(),
		promptCtx:    promptCtx,
		promptCancel: promptCancel,
		done:         make(chan struct{}),
	}
	s.activeTurn = ts
	s.replayTailUntil = time.Time{}
	s.status = protocol.SessionRunning
	s.turnReportedCostUSD = 0
	s.hasTurnReportedCost = false
	s.mu.Unlock()

	blocks := buildPromptBlocks(s.cwd, promptCaps, req)
	s.emit(ctx, protocol.EventTurnStarted, turnID, protocol.TurnStartedPayload{
		TurnID:      turnID,
		Prompt:      req.Prompt,
		Attachments: req.Attachments,
	})

	go s.runTurn(ts, blocks)
	return nil
}

func (s *sessionHandle) runTurn(ts *turnState, blocks []acp.ContentBlock) {
	doneCh := ts.done
	cur := ts
	defer func() {
		if cur != nil && cur != ts {
			cur.promptCancel()
		}
		ts.promptCancel()
		close(doneCh)
	}()

	s.mu.Lock()
	sid := s.acpSessionID
	s.mu.Unlock()

	resp, promptErr := s.conn.Prompt(cur.promptCtx, acp.PromptRequest{
		SessionId: sid,
		Prompt:    blocks,
	})

	var usageDelta *protocol.TokenUsage
	for {
		// Flush any open thought/assistant message segments and compute per-turn Usage delta.
		var pendingEvents []queuedEmit
		var wasCancelled bool
		var promoted *turnState
		var cancelledSteer *turnState
		var resolvedModel string
		var permCancels []context.CancelFunc
		var openBgTools map[string]*trackedToolCall
		var pendingSubagentWakeups int
		var baselineMsgs []string

		s.mu.Lock()
		pendingEvents = append(pendingEvents, s.flushActiveThoughtLocked(cur)...)
		pendingEvents = append(pendingEvents, s.flushActiveMessageLocked(cur, false)...)
		wasCancelled = cur.cancelRequested
		if resp.Usage != nil {
			u := s.computeTurnUsageDeltaLocked(*resp.Usage)
			if usageDelta == nil {
				usageDelta = &u
			} else {
				usageDelta.InputTokens += u.InputTokens
				usageDelta.OutputTokens += u.OutputTokens
				usageDelta.ReasoningTokens += u.ReasoningTokens
				usageDelta.CachedTokens += u.CachedTokens
				usageDelta.CacheWriteTokens += u.CacheWriteTokens
			}
		}
		// Only promote a concurrent steering turn when the current prompt completed cleanly;
		// never promote on error/cancellation (e.g. model_usage_exhausted) or runTurn can wedge
		// waiting indefinitely on steerSettledCh.
		if s.steeringTurn != nil && !s.closed && promptErr == nil && !wasCancelled {
			promoted = s.steeringTurn
			s.steeringTurn = nil
			if promoted.msgSeq < cur.msgSeq {
				promoted.msgSeq = cur.msgSeq
			}
			if promoted.thoughtSeq < cur.thoughtSeq {
				promoted.thoughtSeq = cur.thoughtSeq
			}
			promoted.done = doneCh
			s.activeTurn = promoted
			cur.promptCancel()
		} else {
			if s.steeringTurn != nil {
				cancelledSteer = s.steeringTurn
				s.steeringTurn = nil
			}
			if s.hasTurnReportedCost && s.turnReportedCostUSD > 0 {
				if usageDelta == nil {
					usageDelta = &protocol.TokenUsage{}
				}
				usageDelta.CostUSD = s.turnReportedCostUSD
				usageDelta.CostSource = protocol.UsageCostSourceReported
			}
			if (s.lastContextUsed > 0 || s.lastContextSize > 0) && (usageDelta != nil || s.hasTurnContextUpdate) {
				if usageDelta == nil {
					usageDelta = &protocol.TokenUsage{}
				}
				if s.lastContextUsed > 0 {
					usageDelta.ContextTokens = s.lastContextUsed
				}
				if s.lastContextSize > 0 {
					usageDelta.ContextWindow = s.lastContextSize
				}
			}
			s.turnReportedCostUSD = 0
			s.hasTurnReportedCost = false
			s.hasTurnContextUpdate = false
			resolvedModel = strings.TrimSpace(s.model)
			for id, cancel := range s.pendingPerms {
				permCancels = append(permCancels, cancel)
				delete(s.pendingPerms, id)
			}
			finalToolStatus := "done"
			if promptErr != nil || wasCancelled {
				finalToolStatus = "failed"
			}
			if wasCancelled {
				clear(s.activeBgTools)
				s.pendingSubagentWakeups = 0
				s.pendingBgSubagents = nil
			} else if promptErr == nil && resp.StopReason == acp.StopReasonEndTurn && s.canWatchAntigravityBackgroundLocked() {
				openBgTools = s.mergeAndCollectActiveBgToolsLocked()
				pendingSubagentWakeups = s.pendingSubagentWakeups
				if len(openBgTools) > 0 || pendingSubagentWakeups > 0 {
					baselineMsgs = slices.Clone(cur.seenRawMsgs)
				}
			}
			clear(s.reconciledTools)
			s.reconciledMsgs = nil
			pendingEvents = append(pendingEvents, s.finalizeOpenToolsLocked(cur.turnID, finalToolStatus)...)
		}
		s.mu.Unlock()

		for _, cancel := range permCancels {
			cancel()
		}
		if cancelledSteer != nil {
			cancelledSteer.promptCancel()
		}

		for _, ev := range pendingEvents {
			s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
		}

		if promoted != nil {
			cur = promoted
			<-cur.steerSettledCh
			s.mu.Lock()
			resp = cur.steerResp
			promptErr = cur.steerErr
			s.mu.Unlock()
			continue
		}

		stopReason := mapStopReason(resp.StopReason, promptErr, wasCancelled)
		if promptErr != nil && stopReason == "error" {
			s.emitPromptError(cur.turnID, promptErr)
		}

		// Clear activeTurn only after emitPromptError has claimed any disconnect,
		// so watchDisconnect cannot mistake a mid-turn disconnect for an idle exit.
		s.mu.Lock()
		if s.activeTurn == cur {
			s.activeTurn = nil
		}
		if !s.closed {
			if stopReason == "error" {
				s.status = protocol.SessionError
			} else {
				s.status = protocol.SessionIdle
			}
		}
		s.mu.Unlock()

		durationMs := max(int64(0), time.Since(ts.startedAt).Milliseconds())
		s.emit(context.Background(), protocol.EventTurnCompleted, cur.turnID, protocol.TurnCompletedPayload{
			TurnID:     cur.turnID,
			StopReason: stopReason,
			DurationMs: durationMs,
			Harness:    s.profile.kind,
			Model:      resolvedModel,
			Usage:      usageDelta,
		})
		if len(openBgTools) > 0 || pendingSubagentWakeups > 0 {
			s.startBackgroundReconciler(openBgTools, pendingSubagentWakeups, baselineMsgs)
		}
		return
	}
}

func (s *sessionHandle) recordReportedCostLocked(cost *acp.Cost) {
	if cost == nil || cost.Amount <= 0 || !strings.EqualFold(strings.TrimSpace(cost.Currency), "USD") {
		return
	}
	amount := cost.Amount
	var delta float64
	if !s.hasPrevReportedCost || amount < s.prevReportedCostUSD {
		delta = amount
	} else {
		delta = amount - s.prevReportedCostUSD
	}
	s.prevReportedCostUSD = amount
	s.hasPrevReportedCost = true
	if delta > 0 {
		s.turnReportedCostUSD += delta
		s.hasTurnReportedCost = true
	}
}

func (s *sessionHandle) computeTurnUsageDeltaLocked(curr acp.Usage) protocol.TokenUsage {
	currThought := derefInt64(curr.ThoughtTokens)
	currCached := derefInt64(curr.CachedReadTokens)
	currCacheWrite := derefInt64(curr.CachedWriteTokens)
	currTotal := curr.TotalTokens
	if currTotal == 0 {
		currTotal = curr.InputTokens + curr.OutputTokens + currThought + currCached + currCacheWrite
	}

	if !s.hasPrevUsage {
		s.prevUsage = curr
		s.hasPrevUsage = true
		return protocol.TokenUsage{
			InputTokens:      max(int64(0), curr.InputTokens),
			OutputTokens:     max(int64(0), curr.OutputTokens),
			ReasoningTokens:  max(int64(0), currThought),
			CachedTokens:     max(int64(0), currCached),
			CacheWriteTokens: max(int64(0), currCacheWrite),
		}
	}

	prev := s.prevUsage
	prevThought := derefInt64(prev.ThoughtTokens)
	prevCached := derefInt64(prev.CachedReadTokens)
	prevCacheWrite := derefInt64(prev.CachedWriteTokens)
	prevTotal := prev.TotalTokens
	if prevTotal == 0 {
		prevTotal = prev.InputTokens + prev.OutputTokens + prevThought + prevCached + prevCacheWrite
	}

	s.prevUsage = curr
	if currTotal < prevTotal {
		// Context compaction/reset occurred; treat curr as fresh baseline.
		return protocol.TokenUsage{
			InputTokens:      max(int64(0), curr.InputTokens),
			OutputTokens:     max(int64(0), curr.OutputTokens),
			ReasoningTokens:  max(int64(0), currThought),
			CachedTokens:     max(int64(0), currCached),
			CacheWriteTokens: max(int64(0), currCacheWrite),
		}
	}

	return protocol.TokenUsage{
		InputTokens:      max(int64(0), curr.InputTokens-prev.InputTokens),
		OutputTokens:     max(int64(0), curr.OutputTokens-prev.OutputTokens),
		ReasoningTokens:  max(int64(0), currThought-prevThought),
		CachedTokens:     max(int64(0), currCached-prevCached),
		CacheWriteTokens: max(int64(0), currCacheWrite-prevCacheWrite),
	}
}

// SteerTurn implements adapter.SessionHandle.
// Supports both ACP `_session/steering` extension (when advertised in initialize `_meta.steering.supported`)
// and Antigravity concurrent `session/prompt` steering (`promptSteers`).
func (s *sessionHandle) SteerTurn(ctx context.Context, req adapter.SteerRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrHarnessUnavailable,
			"ACP session is closed",
			map[string]any{"session_id": s.cfg.SessionID},
		)
	}
	if !s.sessionSteering && !s.promptSteers {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"ACP harness does not support mid-turn steering",
			map[string]any{"harness": string(s.profile.kind)},
		)
	}
	active := s.activeTurn
	if active == nil {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"cannot steer: no active ACP turn",
			map[string]any{"session_id": s.cfg.SessionID},
		)
	}
	turnID := strings.TrimSpace(req.TurnID)
	if turnID == "" {
		turnID = active.turnID
	}
	sid := s.acpSessionID
	promptCaps := s.agentCaps.PromptCapabilities
	useExt := s.sessionSteering
	usePromptSteer := s.promptSteers
	if !useExt && usePromptSteer && (s.steeringTurn != nil || active.cancelRequested) {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"ACP session already has a pending steer",
			map[string]any{"session_id": s.cfg.SessionID, "turn_id": turnID},
		)
	}
	s.mu.Unlock()

	blocks := buildPromptBlocks(s.cwd, promptCaps, adapter.TurnRequest{
		TurnID:      turnID,
		Prompt:      formatACPSteerInstruction(req.Instruction, req.Annotations),
		Attachments: req.Attachments,
	})

	if useExt {
		raw, err := s.conn.CallExtension(ctx, "_session/steering", map[string]any{
			"sessionId": sid,
			"prompt":    blocks,
		})
		if err != nil {
			return protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrSessionBusy,
				"ACP _session/steering failed: "+err.Error(),
				map[string]any{"session_id": s.cfg.SessionID, "turn_id": turnID},
			)
		}
		var res struct {
			Outcome string `json:"outcome"`
		}
		if err := json.Unmarshal(raw, &res); err != nil || res.Outcome != "injected" {
			return protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrSessionBusy,
				fmt.Sprintf("ACP _session/steering outcome %q", res.Outcome),
				map[string]any{"session_id": s.cfg.SessionID, "turn_id": turnID, "outcome": res.Outcome},
			)
		}
		var flushed []queuedEmit
		s.mu.Lock()
		flushed = append(flushed, s.flushActiveThoughtLocked(s.activeTurn)...)
		flushed = append(flushed, s.flushActiveMessageLocked(s.activeTurn, false)...)
		s.mu.Unlock()
		for _, ev := range flushed {
			s.emit(ctx, ev.typ, ev.turnID, ev.payload)
		}
		s.emit(ctx, protocol.EventTurnSteered, turnID, protocol.TurnSteeredPayload{
			TurnID:      turnID,
			Instruction: req.Instruction,
			Attachments: req.Attachments,
			Annotations: req.Annotations,
		})
		return nil
	}

	// Antigravity concurrent session/prompt steering.
	steerCtx, steerCancel := context.WithCancel(s.sessionCtx)
	steerTS := &turnState{
		turnID:         turnID,
		startedAt:      time.Now(),
		promptCtx:      steerCtx,
		promptCancel:   steerCancel,
		steerSettledCh: make(chan struct{}),
	}
	var flushed []queuedEmit
	s.mu.Lock()
	if s.closed || s.activeTurn == nil || s.steeringTurn != nil || s.activeTurn.cancelRequested {
		s.mu.Unlock()
		steerCancel()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"cannot steer: ACP turn state changed",
			map[string]any{"session_id": s.cfg.SessionID, "turn_id": turnID},
		)
	}
	steerTS.msgSeq = s.activeTurn.msgSeq
	steerTS.thoughtSeq = s.activeTurn.thoughtSeq
	flushed = append(flushed, s.flushActiveThoughtLocked(s.activeTurn)...)
	flushed = append(flushed, s.flushActiveMessageLocked(s.activeTurn, false)...)
	s.steeringTurn = steerTS
	s.mu.Unlock()

	for _, ev := range flushed {
		s.emit(ctx, ev.typ, ev.turnID, ev.payload)
	}
	s.emit(ctx, protocol.EventTurnSteered, turnID, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: req.Instruction,
		Attachments: req.Attachments,
		Annotations: req.Annotations,
	})

	go func() {
		resp, err := s.conn.Prompt(steerTS.promptCtx, acp.PromptRequest{
			SessionId: sid,
			Prompt:    blocks,
		})
		s.mu.Lock()
		steerTS.steerResp = resp
		steerTS.steerErr = err
		close(steerTS.steerSettledCh)
		s.mu.Unlock()
	}()

	return nil
}

func acpMetaSupportsSteering(meta any) bool {
	switch m := meta.(type) {
	case acp.Meta:
		if len(m) == 0 {
			return false
		}
		var steering struct {
			Supported bool `json:"supported"`
		}
		if err := m.Get("steering", &steering); err == nil {
			return steering.Supported
		}
		return false
	case map[string]any:
		if m == nil {
			return false
		}
		steering, ok := m["steering"].(map[string]any)
		if !ok || steering == nil {
			return false
		}
		supported, _ := steering["supported"].(bool)
		return supported
	default:
		return false
	}
}

func formatACPSteerInstruction(instruction string, annotations []protocol.InlineAnnotation) string {
	if len(annotations) == 0 {
		return instruction
	}
	var notes []string
	for _, ann := range annotations {
		side := ann.Side
		if side == "" {
			side = "new"
		}
		notes = append(notes, fmt.Sprintf(
			"<diff_review_note file=%q side=%q line=\"%d\">%s</diff_review_note>",
			ann.FilePath, side, ann.Line, ann.Comment,
		))
	}
	joined := strings.Join(notes, "\n")
	if strings.TrimSpace(instruction) == "" {
		return joined
	}
	return joined + "\n\n" + instruction
}

// CancelTurn implements adapter.SessionHandle.
// Per ACP v1.32.0, all pending RequestPermission calls MUST resolve with the
// `cancelled` outcome when `session/cancel` is sent.
func (s *sessionHandle) CancelTurn(ctx context.Context, turnID string) error {
	s.mu.Lock()
	ts := s.activeTurn
	if ts == nil {
		clear(s.activeBgTools)
		s.pendingSubagentWakeups = 0
		s.mu.Unlock()
		s.stopBackgroundWatchAndWait(ctx)
		s.emitBackgroundState(0, 0)
		s.flushAndClearUnsolicitedTurn("cancelled")
		return nil
	}
	if trimmed := strings.TrimSpace(turnID); trimmed != "" && ts.turnID != trimmed {
		s.mu.Unlock()
		return nil
	}
	ts.cancelRequested = true
	var steerCancel context.CancelFunc
	if s.steeringTurn != nil {
		s.steeringTurn.cancelRequested = true
		steerCancel = s.steeringTurn.promptCancel
	}
	sid := s.acpSessionID
	cancels := make([]context.CancelFunc, 0, len(s.pendingPerms))
	for id, fn := range s.pendingPerms {
		cancels = append(cancels, fn)
		delete(s.pendingPerms, id)
	}
	doneCh := ts.done
	promptCancel := ts.promptCancel
	s.mu.Unlock()

	// Step 1: Unblock all pending RequestPermission calls with Cancelled outcome.
	for _, fn := range cancels {
		fn()
	}

	// Step 2: Send ACP session/cancel notification.
	cancelErr := s.conn.Cancel(ctx, acp.CancelNotification{SessionId: sid})

	// Step 3: Wait for in-flight Prompt to return StopReasonCancelled.
	select {
	case <-doneCh:
		return cancelErr
	case <-ctx.Done():
		promptCancel()
		if steerCancel != nil {
			steerCancel()
		}
		return ctx.Err()
	}
}

// SetModel implements adapter.SessionHandle.
func (s *sessionHandle) SetModel(ctx context.Context, modelID string) error {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"model ID must not be empty",
			nil,
		)
	}

	s.stopBackgroundWatchAndWait(ctx)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrHarnessUnavailable,
			"ACP session is closed",
			nil,
		)
	}
	sid := s.acpSessionID
	modelCfgID := s.modelConfigID
	targetVal := modelID
	if s.thoughtConfigID == "" && s.reasoningEffort != "" {
		if v := s.resolveVariantValueLocked(modelID, s.reasoningEffort); v != "" {
			targetVal = v
		}
	}
	s.mu.Unlock()

	if modelCfgID == "" {
		return protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"ACP agent does not advertise a selectable model option",
			map[string]any{"harness": string(s.profile.kind)},
		)
	}

	resp, err := s.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
		ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: sid,
			ConfigId:  modelCfgID,
			Value:     acp.SessionConfigValueId(targetVal),
		},
	})
	if err != nil {
		return convertACPErrorForHarness(s.profile.kind, "failed to switch ACP session model", err, s.transport.StderrTail(stderrDiagnosticBytes))
	}

	s.mu.Lock()
	modelsChanged, updatedModels := s.applyConfigStateLocked(resp.ConfigOptions, nil)
	s.model = modelID
	snap := s.sessionSnapshotLocked()
	cb := s.onModelsChanged
	s.mu.Unlock()

	if modelsChanged && cb != nil {
		cb(updatedModels)
	}
	s.emit(ctx, protocol.EventSessionUpdated, "", snap)
	return nil
}

// SetReasoningEffort implements adapter.ReasoningEffortSetter by updating the
// upstream `thought_level` configOption (or collapsed 1.2 model variant) when available.
func (s *sessionHandle) SetReasoningEffort(ctx context.Context, effort string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(effort)
	norm := adapter.NormalizeEffortLevel(trimmed)
	if norm == "" {
		norm = trimmed
	}

	s.stopBackgroundWatchAndWait(ctx)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrHarnessUnavailable,
			"ACP session is closed",
			nil,
		)
	}
	sid := s.acpSessionID
	thoughtCfgID := s.thoughtConfigID
	modelCfgID := s.modelConfigID
	currModel := s.model
	wireVal, matched := s.resolveThoughtWireValueLocked(norm)
	if !matched {
		wireVal = norm
	}
	variant := s.resolveVariantValueLocked(currModel, norm)
	s.mu.Unlock()

	var (
		modelsChanged bool
		updatedModels []protocol.ModelInfo
	)

	switch {
	case thoughtCfgID != "" && norm != "":
		resp, err := s.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
			ValueId: &acp.SetSessionConfigOptionValueId{
				SessionId: sid,
				ConfigId:  thoughtCfgID,
				Value:     acp.SessionConfigValueId(wireVal),
			},
		})
		if err != nil {
			return convertACPErrorForHarness(s.profile.kind, "failed to set ACP reasoning effort", err, s.transport.StderrTail(stderrDiagnosticBytes))
		}
		s.mu.Lock()
		modelsChanged, updatedModels = s.applyConfigStateLocked(resp.ConfigOptions, nil)
		s.reasoningEffort = norm
		snap := s.sessionSnapshotLocked()
		cb := s.onModelsChanged
		s.mu.Unlock()

		if modelsChanged && cb != nil {
			cb(updatedModels)
		}
		s.emit(ctx, protocol.EventSessionUpdated, "", snap)
		return nil

	case thoughtCfgID == "" && modelCfgID != "" && variant != "":
		resp, err := s.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
			ValueId: &acp.SetSessionConfigOptionValueId{
				SessionId: sid,
				ConfigId:  modelCfgID,
				Value:     acp.SessionConfigValueId(variant),
			},
		})
		if err != nil {
			return convertACPErrorForHarness(s.profile.kind, "failed to set ACP reasoning effort variant", err, s.transport.StderrTail(stderrDiagnosticBytes))
		}
		s.mu.Lock()
		modelsChanged, updatedModels = s.applyConfigStateLocked(resp.ConfigOptions, nil)
		s.reasoningEffort = norm
		snap := s.sessionSnapshotLocked()
		cb := s.onModelsChanged
		s.mu.Unlock()

		if modelsChanged && cb != nil {
			cb(updatedModels)
		}
		s.emit(ctx, protocol.EventSessionUpdated, "", snap)
		return nil

	default:
		s.mu.Lock()
		s.reasoningEffort = norm
		snap := s.sessionSnapshotLocked()
		s.mu.Unlock()

		s.emit(ctx, protocol.EventSessionUpdated, "", snap)
		return nil
	}
}

// SetAccessMode implements adapter.SessionHandle.
func (s *sessionHandle) SetAccessMode(ctx context.Context, mode protocol.AccessMode) error {
	switch mode {
	case protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto, protocol.AccessPlan:
	default:
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported access mode %q", mode),
			map[string]any{"access_mode": string(mode)},
		)
	}

	s.stopBackgroundWatchAndWait(ctx)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrHarnessUnavailable,
			"ACP session is closed",
			nil,
		)
	}
	s.accessMode = mode
	s.mu.Unlock()

	if err := s.syncUpstreamMode(ctx, mode); err != nil {
		return err
	}

	s.mu.Lock()
	s.accessMode = mode
	snap := s.sessionSnapshotLocked()
	s.mu.Unlock()

	s.emit(ctx, protocol.EventSessionUpdated, "", snap)
	return nil
}

func (s *sessionHandle) syncUpstreamMode(ctx context.Context, mode protocol.AccessMode) error {
	s.mu.Lock()
	sid := s.acpSessionID
	modeCfgID := s.modeConfigID
	modeOpts := append([]string(nil), s.modeOptionValues...)
	hasLegacy := s.hasLegacyModes
	legacyOpts := append([]string(nil), s.legacyModeValues...)
	currUpstream := s.currentUpstreamMode
	s.mu.Unlock()

	if modeCfgID != "" {
		target := chooseUpstreamModeValue(mode, currUpstream, modeOpts)
		if target != "" && !strings.EqualFold(target, currUpstream) {
			resp, err := s.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
				ValueId: &acp.SetSessionConfigOptionValueId{
					SessionId: sid,
					ConfigId:  modeCfgID,
					Value:     acp.SessionConfigValueId(target),
				},
			})
			if err != nil {
				return convertACPErrorForHarness(s.profile.kind, "failed to set ACP mode config option", err, s.transport.StderrTail(stderrDiagnosticBytes))
			}
			s.mu.Lock()
			var modelsChanged bool
			var updatedModels []protocol.ModelInfo
			if len(resp.ConfigOptions) > 0 {
				modelsChanged, updatedModels = s.applyConfigStateLocked(resp.ConfigOptions, nil)
			} else {
				s.currentUpstreamMode = target
			}
			s.accessMode = mode
			cb := s.onModelsChanged
			s.mu.Unlock()

			if modelsChanged && cb != nil {
				cb(updatedModels)
			}
		}
		return nil
	}

	if hasLegacy {
		target := chooseUpstreamModeValue(mode, currUpstream, legacyOpts)
		if target != "" && !strings.EqualFold(target, currUpstream) {
			if _, err := s.conn.SetSessionMode(ctx, acp.SetSessionModeRequest{
				SessionId: sid,
				ModeId:    acp.SessionModeId(target),
			}); err != nil {
				return convertACPErrorForHarness(s.profile.kind, "failed to set ACP legacy session mode", err, s.transport.StderrTail(stderrDiagnosticBytes))
			}
			s.mu.Lock()
			s.currentUpstreamMode = target
			s.accessMode = mode
			s.mu.Unlock()
		}
	}
	return nil
}

func hasAutonomyModes(available []string) bool {
	hasNormal := false
	hasAuto := false
	for _, v := range available {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "normal":
			hasNormal = true
		case "auto-low", "auto-medium", "auto-high":
			hasAuto = true
		}
	}
	return hasNormal && hasAuto
}

func hasAntigravityAccessModes(available []string) bool {
	hasDefault := false
	hasAutoOrAccept := false
	for _, v := range available {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "default":
			hasDefault = true
		case "auto", "accept-edits":
			hasAutoOrAccept = true
		}
	}
	return hasDefault && hasAutoOrAccept
}

func hasUpstreamAccessModes(available []string) bool {
	return hasAutonomyModes(available) || hasAntigravityAccessModes(available)
}

func isPlanUpstreamMode(mode string) bool {
	return strings.EqualFold(mode, "plan") || strings.EqualFold(mode, "spec")
}

func mapUpstreamModeToAccessMode(upstream string) (protocol.AccessMode, bool) {
	switch strings.ToLower(strings.TrimSpace(upstream)) {
	case "plan", "spec":
		return protocol.AccessPlan, true
	case "normal":
		return protocol.AccessAsk, true
	case "auto-low", "accept-edits":
		return protocol.AccessAutoEdit, true
	case "auto-medium", "auto-high", "auto":
		return protocol.AccessFullAuto, true
	default:
		return "", false
	}
}

func (s *sessionHandle) syncAccessModeFromUpstreamLocked() {
	if mapped, ok := mapUpstreamModeToAccessMode(s.currentUpstreamMode); ok {
		s.accessMode = mapped
		return
	}
	if strings.EqualFold(strings.TrimSpace(s.currentUpstreamMode), "default") &&
		(hasAntigravityAccessModes(s.modeOptionValues) || hasAntigravityAccessModes(s.legacyModeValues)) {
		s.accessMode = protocol.AccessAsk
		return
	}
	if s.currentUpstreamMode != "" && s.accessMode == protocol.AccessPlan {
		s.accessMode = protocol.AccessAsk
	} else if s.accessMode == "" {
		s.accessMode = protocol.AccessAsk
	}
}

func chooseUpstreamModeValue(desired protocol.AccessMode, current string, available []string) string {
	findOption := func(candidates ...string) string {
		for _, want := range candidates {
			for _, v := range available {
				if strings.EqualFold(v, want) {
					return v
				}
			}
		}
		return ""
	}

	if desired == protocol.AccessPlan {
		if v := findOption("plan", "spec"); v != "" {
			return v
		}
		if len(available) == 0 {
			return "plan"
		}
		return ""
	}

	if hasAutonomyModes(available) {
		switch desired {
		case protocol.AccessAsk:
			return findOption("normal")
		case protocol.AccessAutoEdit:
			return findOption("auto-low", "normal")
		case protocol.AccessFullAuto:
			return findOption("auto-high", "auto-medium", "auto-low")
		}
	}

	if hasAntigravityAccessModes(available) {
		switch desired {
		case protocol.AccessAsk:
			return findOption("default", "normal")
		case protocol.AccessAutoEdit:
			return findOption("accept-edits", "default")
		case protocol.AccessFullAuto:
			return findOption("auto", "accept-edits", "default")
		}
	}

	// Non-plan access mode: only need to switch upstream if currently in "plan"/"spec".
	if !isPlanUpstreamMode(current) && current != "" {
		return current
	}
	if v := findOption("build", "code", "default", "agent"); v != "" {
		return v
	}
	for _, v := range available {
		if !isPlanUpstreamMode(v) {
			return v
		}
	}
	return ""
}

// Close implements adapter.SessionHandle with deterministic teardown.
func (s *sessionHandle) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.replayTailUntil = time.Time{}
		s.status = protocol.SessionStopped
		bgCancel := s.bgWatchCancel
		bgDone := s.bgWatchDone
		s.bgWatchCancel = nil
		s.bgWatchDone = nil
		if s.unsolicitedIdleTimer != nil {
			s.unsolicitedIdleTimer.Stop()
			s.unsolicitedIdleTimer = nil
		}
		s.unsolicitedTurn = nil
		clear(s.activeBgTools)
		s.pendingSubagentWakeups = 0
		cancels := make([]context.CancelFunc, 0, len(s.pendingPerms))
		for id, fn := range s.pendingPerms {
			cancels = append(cancels, fn)
			delete(s.pendingPerms, id)
		}
		var active, steering *turnState
		activeTurnID := ""
		if s.activeTurn != nil {
			s.activeTurn.cancelRequested = true
			active = s.activeTurn
			activeTurnID = active.turnID
		}
		if s.steeringTurn != nil {
			s.steeringTurn.cancelRequested = true
			steering = s.steeringTurn
		}
		closedToolEvents := s.finalizeOpenToolsLocked(activeTurnID, "failed")
		canCloseSess := s.agentCaps.SessionCapabilities.Close != nil && s.acpSessionID != ""
		sid := s.acpSessionID
		s.mu.Unlock()

		for _, ev := range closedToolEvents {
			s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
		}
		s.emitBackgroundState(0, 0)

		for _, fn := range cancels {
			fn()
		}
		if bgCancel != nil {
			bgCancel()
		}
		if active != nil {
			active.promptCancel()
		}
		if steering != nil {
			steering.promptCancel()
		}
		if canCloseSess {
			closeSessCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			_, _ = s.conn.CloseSession(closeSessCtx, acp.CloseSessionRequest{SessionId: sid})
			cancel()
		}

		s.sessionCancel()

		closeCtx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
		defer cancel()
		closeErr = s.transport.Close(closeCtx)

		if active != nil {
			select {
			case <-active.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
		if bgDone != nil {
			select {
			case <-bgDone:
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
	return closeErr
}

func (s *sessionHandle) watchDisconnect() {
	select {
	case <-s.sessionCtx.Done():
		return
	case <-s.conn.Done():
	}

	s.mu.Lock()
	if s.closed || s.unexpectedDisconnectEmitted {
		s.mu.Unlock()
		return
	}
	// If a turn is active, runTurn will observe the prompt error and emit EventSessionError once.
	if s.activeTurn != nil {
		s.mu.Unlock()
		return
	}
	s.unexpectedDisconnectEmitted = true
	s.closed = true
	s.status = protocol.SessionStopped
	bgCancel := s.bgWatchCancel
	s.bgWatchCancel = nil
	s.bgWatchDone = nil
	if s.unsolicitedIdleTimer != nil {
		s.unsolicitedIdleTimer.Stop()
		s.unsolicitedIdleTimer = nil
	}
	s.unsolicitedTurn = nil
	clear(s.activeBgTools)
	s.pendingSubagentWakeups = 0
	closedToolEvents := s.finalizeOpenToolsLocked("", "failed")
	snap := s.sessionSnapshotLocked()
	snap.Status = protocol.SessionStopped
	s.mu.Unlock()

	if bgCancel != nil {
		bgCancel()
	}
	s.emitBackgroundState(0, 0)
	s.sessionCancel()
	for _, ev := range closedToolEvents {
		s.emit(context.Background(), ev.typ, ev.turnID, ev.payload)
	}
	s.emit(context.Background(), protocol.EventSessionUpdated, "", snap)
}

func (s *sessionHandle) emitPromptError(turnID string, err error) {
	disconnected := false
	select {
	case <-s.conn.Done():
		disconnected = true
	default:
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if disconnected {
		if s.unexpectedDisconnectEmitted {
			s.mu.Unlock()
			return
		}
		s.unexpectedDisconnectEmitted = true
	}
	s.mu.Unlock()

	rpcErr := convertACPErrorForHarness(s.profile.kind, "ACP prompt failed", err, s.transport.StderrTail(stderrDiagnosticBytes))
	s.emit(context.Background(), protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
		Recoverable: !disconnected,
		Error:       *rpcErr,
	})
}

func (s *sessionHandle) finalizeOpenToolsLocked(turnID, status string) []queuedEmit {
	if len(s.tools) == 0 {
		return nil
	}
	if status == "" {
		status = "failed"
	}
	ids := make([]string, 0, len(s.tools))
	for id := range s.tools {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]queuedEmit, 0, len(ids)*2)
	for _, toolID := range ids {
		tracked := s.tools[toolID]
		delete(s.tools, toolID)
		if tracked == nil {
			continue
		}
		out = append(out, queuedEmit{
			typ:    protocol.EventToolCallUpdated,
			turnID: turnID,
			payload: protocol.ToolCallUpdatePayload{
				ToolCallID: toolID,
				Status:     status,
				Locations:  mapACPLocations(tracked.locations),
				Additions:  tracked.additions,
				Deletions:  tracked.deletions,
			},
		})
		out = append(out, queuedEmit{
			typ:    protocol.EventWorkLogEntry,
			turnID: turnID,
			payload: protocol.WorkLogPayload{
				EntryID:   toolID,
				Kind:      mapWorkLogKind(tracked.acpKind, nonEmpty(tracked.name, tracked.title)),
				Title:     nonEmpty(tracked.title, tracked.name, toolID),
				FilePaths: collectApprovalPaths(tracked.locations, nil, extractRawInputPaths(tracked.rawInput)),
				Additions: tracked.additions,
				Deletions: tracked.deletions,
				Status:    status,
			},
		})
	}
	return out
}

func (s *sessionHandle) sessionSnapshotLocked() protocol.Session {
	status := s.status
	if s.closed {
		status = protocol.SessionStopped
	} else if s.activeTurn != nil {
		status = protocol.SessionRunning
	} else if status == "" {
		status = protocol.SessionIdle
	}
	return protocol.Session{
		ID:              s.cfg.SessionID,
		Title:           s.title,
		Harness:         s.profile.kind,
		Model:           s.model,
		ReasoningEffort: s.reasoningEffort,
		AccessMode:      s.accessMode,
		Status:          status,
		Capabilities:    s.caps,
		UpdatedAt:       time.Now().UTC(),
	}
}

func (s *sessionHandle) emit(ctx context.Context, typ protocol.EventType, turnID string, payload any) {
	if s.cfg.Sink == nil {
		return
	}
	_ = s.cfg.Sink.Emit(ctx, typ, turnID, payload)
}

func (s *sessionHandle) wrapHandshakeError(prefix string, err error) error {
	return convertACPErrorForHarness(s.profile.kind, prefix, err, s.transport.StderrTail(stderrDiagnosticBytes))
}

func convertACPError(prefix string, err error, stderrTail string) *protocol.RPCError {
	return convertACPErrorForHarness("", prefix, err, stderrTail)
}

func convertACPErrorForHarness(harness protocol.HarnessKind, prefix string, err error, stderrTail string) *protocol.RPCError {
	var existing *protocol.RPCError
	if errors.As(err, &existing) {
		return existing
	}

	args := map[string]any{}
	if stderrTail != "" {
		args["stderr_tail"] = stderrTail
	}

	var reqErr *acp.RequestError
	if errors.As(err, &reqErr) {
		args["acp_code"] = reqErr.Code
		var decoded any
		if len(reqErr.Data) > 0 && string(reqErr.Data) != "null" {
			if json.Unmarshal(reqErr.Data, &decoded) == nil {
				args["acp_data"] = decoded
			} else {
				args["acp_data"] = string(reqErr.Data)
			}
		}
		detail := extractACPRequestErrorDetail(decoded)
		if reqErr.Code == protocol.CodeInternalError && isACPTransportLifecycleDetail(detail) {
			if harness != "" {
				args["harness"] = string(harness)
			}
			if reason := compactACPReason(prefix, errors.New(detail), stderrTail); reason != "" {
				args["reason"] = reason
			}
			return protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				prefix+": "+detail,
				args,
			)
		}
		code := protocol.CodeInternalError
		errCode := protocol.ErrInternal
		if reqErr.Code == protocol.CodeInvalidParams {
			code = protocol.CodeInvalidParams
			errCode = protocol.ErrInvalidParams
		} else if reqErr.Code == protocol.CodeMethodNotFound {
			code = protocol.CodeCapabilityUnsupported
			errCode = protocol.ErrCapabilityUnsupported
		} else if protocol.IsQuotaExhaustedMessage(reqErr.Message) || protocol.IsQuotaExhaustedMessage(detail) {
			code = protocol.CodeRateLimited
			errCode = protocol.ErrQuotaExhausted
		}
		msg := prefix + ": " + reqErr.Message
		if detail != "" && !strings.Contains(strings.ToLower(reqErr.Message), strings.ToLower(detail)) {
			msg += ": " + detail
		}
		if len(args) == 0 {
			args = nil
		}
		return protocol.NewRPCError(code, errCode, msg, args)
	}

	if protocol.IsQuotaExhaustedMessage(err.Error()) {
		if len(args) == 0 {
			args = nil
		}
		return protocol.NewRPCError(protocol.CodeRateLimited, protocol.ErrQuotaExhausted, prefix+": "+err.Error(), args)
	}
	if harness != "" {
		args["harness"] = string(harness)
	}
	if reason := compactACPReason(prefix, err, stderrTail); reason != "" {
		args["reason"] = reason
	}
	if len(args) == 0 {
		args = nil
	}
	return protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, prefix+": "+err.Error(), args)
}

func extractACPRequestErrorDetail(decoded any) string {
	switch v := decoded.(type) {
	case string:
		return strings.Join(strings.Fields(v), " ")
	case map[string]any:
		for _, key := range []string{"error", "details", "message"} {
			if raw, ok := v[key].(string); ok {
				if collapsed := strings.Join(strings.Fields(raw), " "); collapsed != "" {
					return collapsed
				}
			}
		}
	}
	return ""
}

func isACPTransportLifecycleDetail(detail string) bool {
	low := strings.ToLower(strings.TrimSpace(detail))
	if low == "" {
		return false
	}
	return strings.Contains(low, "context deadline exceeded") ||
		strings.Contains(low, "peer disconnected") ||
		strings.Contains(low, "request context ended") ||
		strings.Contains(low, "broken pipe") ||
		low == "eof" ||
		strings.HasSuffix(low, ": eof")
}

func compactACPReason(prefix string, err error, stderrTail string) string {
	const maxReasonRunes = 220

	var base string
	errText := ""
	if err != nil {
		errText = strings.Join(strings.Fields(err.Error()), " ")
	}
	cleanPrefix := strings.Join(strings.Fields(prefix), " ")
	switch {
	case cleanPrefix != "" && errText != "":
		base = cleanPrefix + ": " + errText
	case errText != "":
		base = errText
	default:
		base = cleanPrefix
	}

	if tailLine := lastNonEmptyStderrLine(stderrTail); tailLine != "" {
		if base == "" {
			base = tailLine
		} else if !strings.Contains(strings.ToLower(base), strings.ToLower(tailLine)) {
			base += " (" + tailLine + ")"
		}
	}

	runes := []rune(base)
	if len(runes) > maxReasonRunes {
		return strings.TrimSpace(string(runes[:maxReasonRunes-3])) + "..."
	}
	return base
}

func lastNonEmptyStderrLine(stderrTail string) string {
	if strings.TrimSpace(stderrTail) == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(stderrTail, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		collapsed := strings.Join(strings.Fields(lines[i]), " ")
		if collapsed != "" {
			return collapsed
		}
	}
	return ""
}

func mapStopReason(sr acp.StopReason, promptErr error, cancelRequested bool) string {
	if promptErr != nil {
		if cancelRequested || errors.Is(promptErr, context.Canceled) {
			return "cancelled"
		}
		var reqErr *acp.RequestError
		if errors.As(promptErr, &reqErr) && reqErr.Code == -32800 {
			return "cancelled"
		}
		return "error"
	}
	switch sr {
	case acp.StopReasonEndTurn:
		if cancelRequested {
			return "cancelled"
		}
		return "end_turn"
	case acp.StopReasonCancelled:
		return "cancelled"
	case acp.StopReasonMaxTokens:
		return "max_tokens"
	case acp.StopReasonMaxTurnRequests, acp.StopReasonRefusal:
		return "error"
	default:
		if cancelRequested {
			return "cancelled"
		}
		return "end_turn"
	}
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// buildPromptBlocks serializes TurnRequest.Attachments and TurnRequest.Prompt into
// ACP ContentBlocks according to negotiated PromptCapabilities (Section 2.3).
func buildPromptBlocks(cwd string, caps acp.PromptCapabilities, req adapter.TurnRequest) []acp.ContentBlock {
	blocks := make([]acp.ContentBlock, 0, len(req.Attachments)+1)

	for _, att := range req.Attachments {
		if caps.Image {
			if img, ok := adapter.DecodeImageAttachment(cwd, att); ok {
				blocks = append(blocks, acp.ImageBlock(img.Base64, img.MimeType))
				continue
			}
		}

		if caps.EmbeddedContext && isEmbeddedResourceAttachment(att) {
			uri := filePathToURI(cwd, att.Path, att.StartLine, att.EndLine)
			text := resolveAttachmentText(cwd, att)
			if text != "" {
				blocks = append(blocks, acp.ResourceBlock(acp.EmbeddedResourceResource{
					TextResourceContents: &acp.TextResourceContents{
						Uri:  uri,
						Text: text,
					},
				}))
				continue
			}
			name := protocol.MentionPathDisplayBase(att.Path)
			if name == "" {
				name = filepath.Base(att.Path)
			}
			blocks = append(blocks, acp.ResourceLinkBlock(name, uri))
			continue
		}

		blocks = append(blocks, acp.TextBlock(formatFallbackAttachmentXML(cwd, att)))
	}

	if req.Prompt != "" || len(blocks) == 0 {
		blocks = append(blocks, acp.TextBlock(req.Prompt))
	}
	return blocks
}

func isEmbeddedResourceAttachment(att protocol.ContextAttachment) bool {
	if strings.TrimSpace(att.Path) == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(att.Kind)) {
	case "", "file", "range":
		return true
	default:
		return false
	}
}

const (
	maxEmbeddedAttachmentTextBytes = 256 * 1024
	maxSlicedAttachmentReadBytes   = 2 * 1024 * 1024
	attachmentBinaryProbeBytes     = 8000
)

func isBase64DataURI(s string) bool {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) < 5 || !strings.EqualFold(trimmed[:5], "data:") {
		return false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma < 0 {
		return false
	}
	return strings.Contains(strings.ToLower(trimmed[:comma]), ";base64")
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && maxBytes-cut < utf8.UTFMax && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n...[truncated]"
}

func isBinaryAttachmentBytes(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	probe := raw[:min(len(raw), attachmentBinaryProbeBytes)]
	if bytes.IndexByte(probe, 0) >= 0 {
		return true
	}
	switch {
	case len(probe) >= 4 && bytes.Equal(probe[:4], []byte{'P', 'K', 0x03, 0x04}):
		return true
	case len(probe) >= 4 && bytes.Equal(probe[:4], []byte{'P', 'K', 0x05, 0x06}):
		return true
	case len(probe) >= 4 && bytes.Equal(probe[:4], []byte{'P', 'K', 0x07, 0x08}):
		return true
	case len(probe) >= 5 && bytes.Equal(probe[:5], []byte("%PDF-")):
		return true
	case len(probe) >= 8 && bytes.Equal(probe[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return true
	case len(probe) >= 3 && probe[0] == 0xFF && probe[1] == 0xD8 && probe[2] == 0xFF:
		return true
	case len(probe) >= 6 && (bytes.Equal(probe[:6], []byte("GIF87a")) || bytes.Equal(probe[:6], []byte("GIF89a"))):
		return true
	case len(probe) >= 12 && bytes.Equal(probe[:4], []byte("RIFF")) && bytes.Equal(probe[8:12], []byte("WEBP")):
		return true
	case len(probe) >= 8 && bytes.Equal(probe[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}):
		return true
	case len(probe) >= 3 && probe[0] == 0x1F && probe[1] == 0x8B && probe[2] == 0x08:
		return true
	case len(probe) >= 4 && bytes.Equal(probe[:4], []byte{0x7F, 'E', 'L', 'F'}):
		return true
	case len(probe) >= 6 && bytes.Equal(probe[:6], []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}):
		return true
	case len(probe) >= 6 && bytes.Equal(probe[:6], []byte{'R', 'a', 'r', '!', 0x1A, 0x07}):
		return true
	}
	return false
}

func resolveAttachmentText(cwd string, att protocol.ContextAttachment) string {
	if att.Content != "" {
		if isBase64DataURI(att.Content) {
			return ""
		}
		if len(att.Content) > maxEmbeddedAttachmentTextBytes {
			return truncateUTF8Bytes(att.Content, maxEmbeddedAttachmentTextBytes)
		}
		return att.Content
	}
	if !isEmbeddedResourceAttachment(att) {
		return ""
	}
	target := att.Path
	if !filepath.IsAbs(target) && cwd != "" {
		target = filepath.Join(cwd, target)
	}
	f, err := os.Open(target)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	if info, statErr := f.Stat(); statErr == nil && info.IsDir() {
		return ""
	}

	readLimit := maxEmbeddedAttachmentTextBytes
	if att.StartLine > 0 {
		readLimit = maxSlicedAttachmentReadBytes
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(readLimit)+1))
	if err != nil {
		return ""
	}
	if isBinaryAttachmentBytes(raw) {
		return ""
	}
	if att.StartLine <= 0 {
		if len(raw) > maxEmbeddedAttachmentTextBytes {
			return ""
		}
		return string(raw)
	}

	truncatedRead := len(raw) > readLimit
	if truncatedRead {
		raw = raw[:readLimit]
	}
	text := string(raw)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	start := max(1, att.StartLine) - 1
	if start >= len(lines) {
		return ""
	}
	end := len(lines)
	if att.EndLine >= att.StartLine {
		if truncatedRead && len(lines) <= att.EndLine {
			return ""
		}
		end = min(len(lines), att.EndLine)
	} else if truncatedRead {
		return ""
	}
	sliced := strings.Join(lines[start:end], "\n")
	if len(sliced) > maxEmbeddedAttachmentTextBytes {
		return truncateUTF8Bytes(sliced, maxEmbeddedAttachmentTextBytes)
	}
	return sliced
}

func filePathToURI(cwd, path string, startLine, endLine int) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return "file:///context"
	}
	if !filepath.IsAbs(p) && cwd != "" {
		p = filepath.Join(cwd, p)
	}
	slashed := filepath.ToSlash(filepath.Clean(p))
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := (&url.URL{Scheme: "file", Path: slashed}).String()
	if startLine > 0 {
		if endLine > startLine {
			u += fmt.Sprintf("#L%d-L%d", startLine, endLine)
		} else {
			u += fmt.Sprintf("#L%d", startLine)
		}
	}
	return u
}

func formatFallbackAttachmentXML(cwd string, att protocol.ContextAttachment) string {
	var attrs []string
	if att.Kind != "" {
		attrs = append(attrs, fmt.Sprintf("kind=%q", att.Kind))
	}
	if att.Path != "" {
		attrs = append(attrs, fmt.Sprintf("path=%q", att.Path))
	}
	if att.StartLine > 0 {
		if att.EndLine > att.StartLine {
			attrs = append(attrs, fmt.Sprintf("lines=\"%d-%d\"", att.StartLine, att.EndLine))
		} else {
			attrs = append(attrs, fmt.Sprintf("lines=\"%d\"", att.StartLine))
		}
	}
	body := resolveAttachmentText(cwd, att)
	header := "<context_attachment"
	if len(attrs) > 0 {
		header += " " + strings.Join(attrs, " ")
	}
	header += ">"
	if body == "" {
		return header + "</context_attachment>"
	}
	return header + "\n" + body + "\n</context_attachment>"
}
