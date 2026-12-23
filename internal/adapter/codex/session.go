package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	initialScannerBufSize = 1 * 1024 * 1024  // 1 MiB initial stdout scanner buffer
	maxScannerBufSize     = 32 * 1024 * 1024 // 32 MiB max stdout scanner buffer
	defaultCloseTimeout   = 5 * time.Second
	stderrCrashTailBytes  = 4096
)

type pendingCall struct {
	ch        chan codexEnvelope
	onSuccess func(json.RawMessage)
}

type pendingApproval struct {
	rawID       json.RawMessage
	approvalID  string
	turnID      string
	method      string
	permissions json.RawMessage
	form        *protocol.ParsedElicitationForm
	questions   []protocol.QuestionPrompt
	cancelCtx   context.CancelFunc
	respondOnce sync.Once
}

type turnStartMeta struct {
	skeinTurnID string
	payload     protocol.TurnStartedPayload
	startedAt   time.Time
	emitted     bool
}

type cachedItemMeta struct {
	itemType           string
	command            string
	cwd                string
	workKind           string
	filePath           string
	filePaths          []string
	locations          []protocol.FileLocation
	patch              string
	additions          int
	deletions          int
	emittedOutputBytes int
}

// Session implements adapter.SessionHandle, adapter.ResumeTokenProvider,
// adapter.ReasoningEffortSetter, adapter.ActiveModelProvider, adapter.ModelCatalogObserver,
// adapter.CommandCatalogObserver, and adapter.QuotaLiveObserver over a dedicated
// `codex app-server` stdio subprocess.
type Session struct {
	proc         *adapter.ManagedProcess
	sink         adapter.EventSink
	approvals    adapter.ApprovalGate
	sessionID    string
	worktreePath string

	bgCtx    context.Context
	bgCancel context.CancelFunc

	writeMu sync.Mutex
	nextID  atomic.Int64

	mu                     sync.Mutex
	caps                   protocol.Capabilities
	threadID               string
	title                  string
	model                  string
	overrideModel          string
	reasoningEffort        string
	overrideEffort         string
	accessMode             protocol.AccessMode
	approvalPolicy         string
	sandbox                string
	overrideApprovalPolicy string
	overrideSandbox        string
	status                 protocol.SessionStatus
	discoveredModels       []protocol.ModelInfo
	onModelsChanged        func([]protocol.ModelInfo)
	discoveredCommands     []protocol.SlashCommand
	onCommandsChanged      func([]protocol.SlashCommand)
	onQuotasChanged        func([]protocol.UsageQuotaEntry)
	lastAccountInfo        *codexAccount
	lastRateLimitSnap      *codexRateLimitSnapshot
	lastRateLimitsByID     map[string]*codexRateLimitSnapshot
	lastResetCredits       *codexRateLimitResetCredits

	pendingRPC        map[string]*pendingCall
	pendingApprovals  map[string]*pendingApproval
	resolvedApprovals map[string]struct{}

	pendingTurnStart  *turnStartMeta
	turnReadyCh       chan struct{}
	activeSkeinTurnID string
	activeCodexTurnID string
	activeTurnModel   string
	activeTurnStart   time.Time
	turnIDMap         map[string]string // codexTurnID -> skeinTurnID
	lastTokenUsage    *protocol.TokenUsage
	lastContextWindow int64
	prevThreadTotal   *codexTokenBreakdown
	latestTurnTotal   *codexTokenBreakdown
	thoughtStarts     map[string]time.Time
	msgBuffers        map[string]*strings.Builder
	msgEmitted        map[string]bool
	activeItems       map[string]*cachedItemMeta
	tempUploadFiles   []string
	exitRPCError      *protocol.RPCError

	handshakeDone atomic.Bool
	closing       atomic.Bool
	readExited    atomic.Bool
	readDone      chan struct{}
	wg            sync.WaitGroup
	closeOnce     sync.Once
	closeErr      error
}

var (
	_ adapter.SessionHandle          = (*Session)(nil)
	_ adapter.ResumeTokenProvider    = (*Session)(nil)
	_ adapter.ReasoningEffortSetter  = (*Session)(nil)
	_ adapter.ActiveModelProvider    = (*Session)(nil)
	_ adapter.ModelCatalogObserver   = (*Session)(nil)
	_ adapter.CommandCatalogObserver = (*Session)(nil)
	_ adapter.QuotaLiveObserver      = (*Session)(nil)
)

func newSession(
	proc *adapter.ManagedProcess,
	cfg adapter.SessionConfig,
	mode protocol.AccessMode,
	approvalPolicy string,
	sandbox string,
) *Session {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	s := &Session{
		proc:              proc,
		sink:              cfg.Sink,
		approvals:         cfg.Approvals,
		sessionID:         cfg.SessionID,
		worktreePath:      cfg.WorktreePath,
		bgCtx:             bgCtx,
		bgCancel:          bgCancel,
		caps:              StaticCapabilities(),
		model:             strings.TrimSpace(cfg.Model),
		reasoningEffort:   strings.TrimSpace(cfg.ReasoningEffort),
		accessMode:        mode,
		approvalPolicy:    approvalPolicy,
		sandbox:           sandbox,
		status:            protocol.SessionIdle,
		pendingRPC:        make(map[string]*pendingCall),
		pendingApprovals:  make(map[string]*pendingApproval),
		resolvedApprovals: make(map[string]struct{}),
		turnIDMap:         make(map[string]string),
		thoughtStarts:     make(map[string]time.Time),
		msgBuffers:        make(map[string]*strings.Builder),
		msgEmitted:        make(map[string]bool),
		activeItems:       make(map[string]*cachedItemMeta),
		readDone:          make(chan struct{}),
	}
	go s.readLoop()
	return s
}

// Kind returns protocol.HarnessCodex.
func (s *Session) Kind() protocol.HarnessKind {
	return protocol.HarnessCodex
}

// Capabilities returns the negotiated Codex session capabilities.
func (s *Session) Capabilities() protocol.Capabilities {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.caps
}

// ResumeToken returns the persistent Codex `thread.id` negotiated during StartSession.
func (s *Session) ResumeToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.threadID
}

// ActiveModel returns the concrete active model ID for this Codex session.
func (s *Session) ActiveModel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeModelLocked()
}

func (s *Session) activeModelLocked() string {
	if m := strings.TrimSpace(s.overrideModel); m != "" {
		return m
	}
	return strings.TrimSpace(s.model)
}

// DiscoveredModels returns a snapshot of models discovered during session startup.
func (s *Session) DiscoveredModels() []protocol.ModelInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return adapter.CloneModelInfos(s.discoveredModels)
}

// SetOnModelsChanged registers a callback invoked when the session updates its discovered model catalog.
func (s *Session) SetOnModelsChanged(fn func([]protocol.ModelInfo)) {
	s.mu.Lock()
	s.onModelsChanged = fn
	s.mu.Unlock()
}

// DiscoveredCommands returns a snapshot of slash commands discovered during session startup.
func (s *Session) DiscoveredCommands() []protocol.SlashCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	return adapter.CloneSlashCommands(s.discoveredCommands)
}

// SetOnCommandsChanged registers a callback invoked when the session updates its discovered command catalog.
func (s *Session) SetOnCommandsChanged(fn func([]protocol.SlashCommand)) {
	s.mu.Lock()
	s.onCommandsChanged = fn
	s.mu.Unlock()
}

// SetOnQuotasChanged registers a callback invoked when the live session receives
// real-time rate-limit push updates (`account/rateLimits/updated`).
func (s *Session) SetOnQuotasChanged(fn func([]protocol.UsageQuotaEntry)) {
	s.mu.Lock()
	s.onQuotasChanged = fn
	s.mu.Unlock()
}

func (s *Session) handshake(ctx context.Context, resumeToken string) error {
	trimmedResume := strings.TrimSpace(resumeToken)

	initParams := initializeParams{
		ClientInfo: clientInfo{
			Name:    "skein",
			Title:   "Skein",
			Version: "0.1.0",
		},
		Capabilities: clientCapabilities{
			ExperimentalAPI: true,
		},
	}
	if _, err := s.callRPCWithHook(ctx, "initialize", initParams, nil); err != nil {
		return err
	}

	if err := s.writeFrame(codexClientNotification{Method: "initialized"}); err != nil {
		return err
	}

	s.mu.Lock()
	model := s.model
	approvalPolicy := s.approvalPolicy
	sandbox := s.sandbox
	cwd := s.worktreePath
	s.mu.Unlock()

	var rawThreadResp json.RawMessage
	var err error
	if trimmedResume != "" {
		rawThreadResp, err = s.callRPCWithHook(ctx, "thread/resume", threadResumeParams{
			ThreadID:       trimmedResume,
			Cwd:            cwd,
			Model:          model,
			ApprovalPolicy: approvalPolicy,
			Sandbox:        sandbox,
		}, nil)
	} else {
		rawThreadResp, err = s.callRPCWithHook(ctx, "thread/start", threadStartParams{
			Cwd:               cwd,
			Model:             model,
			ApprovalPolicy:    approvalPolicy,
			Sandbox:           sandbox,
			ApprovalsReviewer: "user",
		}, nil)
	}
	if err != nil {
		return err
	}

	var threadRes threadResponseResult
	if len(rawThreadResp) > 0 {
		_ = json.Unmarshal(rawThreadResp, &threadRes)
	}

	threadID := strings.TrimSpace(threadRes.Thread.ID)
	if threadID == "" {
		threadID = trimmedResume
	}
	if threadID == "" {
		return s.wrapProtocolError(protocol.CodeInternalError, protocol.ErrInternal, "codex thread handshake returned empty thread.id")
	}

	s.mu.Lock()
	s.threadID = threadID
	if threadRes.Thread.Name != "" {
		s.title = threadRes.Thread.Name
	}
	if threadRes.Model != "" {
		s.model = threadRes.Model
	}
	s.mu.Unlock()

	// Best-effort live model & command catalog discovery during handshake (non-fatal if unsupported).
	s.fetchModelsBestEffort(ctx)
	if !s.readExited.Load() {
		s.fetchCommandsBestEffort(ctx)
	}
	if s.readExited.Load() {
		s.mu.Lock()
		exitErr := s.exitRPCError
		s.mu.Unlock()
		if exitErr != nil {
			return exitErr
		}
		return s.wrapProtocolError(protocol.CodeInternalError, protocol.ErrInternal, "codex app-server exited during handshake")
	}

	s.handshakeDone.Store(true)
	return nil
}

func (s *Session) fetchModelsBestEffort(ctx context.Context) {
	modelCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	var allEntries []codexModelEntry
	seenCursors := make(map[string]struct{})
	cursor := ""
	for page := 0; page < maxModelListPages; page++ {
		raw, err := s.callRPCWithHook(modelCtx, "model/list", modelListParams{
			Limit:         100,
			Cursor:        cursor,
			IncludeHidden: false,
		}, nil)
		if err != nil {
			return
		}
		var res modelListResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return
		}
		entries := res.Data
		if len(entries) == 0 && len(res.Models) > 0 {
			entries = res.Models
		}
		allEntries = append(allEntries, entries...)

		next := strings.TrimSpace(res.NextCursor)
		if next == "" {
			break
		}
		if _, dup := seenCursors[next]; dup {
			break
		}
		seenCursors[next] = struct{}{}
		cursor = next
	}

	parsed := parseCodexModels(allEntries)
	if len(parsed) == 0 {
		return
	}

	s.mu.Lock()
	s.discoveredModels = parsed
	cb := s.onModelsChanged
	snapshot := adapter.CloneModelInfos(parsed)
	s.mu.Unlock()

	if cb != nil {
		cb(snapshot)
	}
}

func (s *Session) fetchCommandsBestEffort(ctx context.Context) {
	cmdCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	s.mu.Lock()
	cwd := strings.TrimSpace(s.worktreePath)
	s.mu.Unlock()

	var params skillsListParams
	if cwd != "" {
		params.Cwds = []string{cwd}
	}

	var skills []protocol.SlashCommand
	if raw, err := s.callRPCWithHook(cmdCtx, "skills/list", params, nil); err == nil {
		if parsed, pErr := parseCodexSkills(raw); pErr == nil && len(parsed) > 0 {
			skills = parsed
		}
	}
	if len(skills) == 0 {
		skills = adapter.ScanWorkspaceSkills(cwd, codexUserSkillDirs()...)
	}
	merged := adapter.MergeSlashCommands(codexBuiltinCommands(), skills)

	s.mu.Lock()
	s.discoveredCommands = merged
	cb := s.onCommandsChanged
	snapshot := adapter.CloneSlashCommands(merged)
	s.mu.Unlock()

	if cb != nil {
		cb(snapshot)
	}
}

// StartTurn begins a new user prompt turn (`turn/start`), mapping ContextAttachments
// and emitting `EventTurnStarted`.
func (s *Session) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	s.mu.Lock()
	threadID := s.threadID
	worktreePath := s.worktreePath
	model := s.overrideModel
	if model == "" {
		model = s.model
	}
	effort := s.overrideEffort
	if effort == "" {
		effort = s.reasoningEffort
	}
	approvalPolicy := s.overrideApprovalPolicy
	sandbox := s.overrideSandbox

	skeinTurnID := strings.TrimSpace(req.TurnID)
	now := time.Now()
	meta := &turnStartMeta{
		skeinTurnID: skeinTurnID,
		payload: protocol.TurnStartedPayload{
			TurnID:      skeinTurnID,
			Prompt:      req.Prompt,
			Attachments: req.Attachments,
		},
		startedAt: now,
	}
	s.pendingTurnStart = meta
	if s.turnReadyCh != nil {
		close(s.turnReadyCh)
	}
	s.turnReadyCh = make(chan struct{})
	s.activeSkeinTurnID = skeinTurnID
	s.activeCodexTurnID = ""
	s.activeTurnModel = strings.TrimSpace(model)
	s.activeTurnStart = now
	s.lastTokenUsage = nil
	s.latestTurnTotal = nil
	s.msgBuffers = make(map[string]*strings.Builder)
	s.thoughtStarts = make(map[string]time.Time)
	s.activeItems = make(map[string]*cachedItemMeta)
	s.mu.Unlock()

	params := turnStartParams{
		ThreadID:       threadID,
		Input:          buildTurnInputsWithImageMaterializer(worktreePath, req.Prompt, req.Attachments, s.materializeUploadedImage),
		Cwd:            worktreePath,
		Model:          model,
		Effort:         effort,
		ApprovalPolicy: approvalPolicy,
		Sandbox:        sandbox,
	}

	_, err := s.callRPCWithHook(ctx, "turn/start", params, func(rawResult json.RawMessage) {
		var res turnStartResult
		_ = json.Unmarshal(rawResult, &res)
		s.claimAndEmitTurnStarted(res.Turn.ID)
	})
	if err != nil {
		s.mu.Lock()
		if s.pendingTurnStart == meta {
			s.pendingTurnStart = nil
			s.activeSkeinTurnID = ""
			s.activeTurnModel = ""
			if s.turnReadyCh != nil {
				close(s.turnReadyCh)
				s.turnReadyCh = nil
			}
		}
		s.mu.Unlock()
		return err
	}
	return nil
}

func (s *Session) claimAndEmitTurnStarted(codexTurnID string) {
	codexTurnID = strings.TrimSpace(codexTurnID)
	var toEmit *protocol.TurnStartedPayload
	var skeinTurnID string

	s.mu.Lock()
	if codexTurnID != "" {
		s.activeCodexTurnID = codexTurnID
		if s.activeSkeinTurnID == "" {
			s.activeSkeinTurnID = codexTurnID
		}
		s.turnIDMap[codexTurnID] = s.activeSkeinTurnID
		if s.turnReadyCh != nil {
			close(s.turnReadyCh)
			s.turnReadyCh = nil
		}
	}
	if s.pendingTurnStart != nil && !s.pendingTurnStart.emitted {
		s.pendingTurnStart.emitted = true
		p := s.pendingTurnStart.payload
		if p.TurnID == "" {
			p.TurnID = s.activeSkeinTurnID
		}
		skeinTurnID = p.TurnID
		toEmit = &p
		s.pendingTurnStart = nil
	}
	s.mu.Unlock()

	if toEmit != nil {
		s.emit(s.bgCtx, protocol.EventTurnStarted, skeinTurnID, *toEmit)
	}
}

// SteerTurn injects mid-turn instructions, attachments, and/or diff review annotations via
// `turn/steer` using the active Codex `expectedTurnId`, waiting briefly if a turn start is
// still awaiting its upstream turn ID so early steers never fail due to startup races.
func (s *Session) SteerTurn(ctx context.Context, req adapter.SteerRequest) error {
	s.mu.Lock()
	threadID := s.threadID
	worktreePath := s.worktreePath
	expectedTurnID := s.activeCodexTurnID
	readyCh := s.turnReadyCh
	pending := s.pendingTurnStart != nil
	skeinTurnID := strings.TrimSpace(req.TurnID)
	if skeinTurnID == "" {
		skeinTurnID = s.activeSkeinTurnID
	}
	s.mu.Unlock()

	if expectedTurnID == "" && pending && readyCh != nil {
		waitTimer := time.NewTimer(2 * time.Second)
		select {
		case <-readyCh:
		case <-waitTimer.C:
		case <-ctx.Done():
			waitTimer.Stop()
			return ctx.Err()
		}
		waitTimer.Stop()

		s.mu.Lock()
		expectedTurnID = s.activeCodexTurnID
		if skeinTurnID == "" {
			skeinTurnID = s.activeSkeinTurnID
		}
		s.mu.Unlock()
	}

	if expectedTurnID == "" {
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"cannot steer: no active codex turn",
			nil,
		)
	}

	inputs := buildSteerInputsWithAttachments(
		worktreePath,
		req.Instruction,
		req.Annotations,
		req.Attachments,
		s.materializeUploadedImage,
	)

	params := turnSteerParams{
		ThreadID:       threadID,
		ExpectedTurnID: expectedTurnID,
		Input:          inputs,
	}

	payload := protocol.TurnSteeredPayload{
		TurnID:      skeinTurnID,
		Instruction: req.Instruction,
		Attachments: req.Attachments,
		Annotations: req.Annotations,
	}

	_, err := s.callRPCWithHook(ctx, "turn/steer", params, func(_ json.RawMessage) {
		s.emit(s.bgCtx, protocol.EventTurnSteered, skeinTurnID, payload)
	})
	return err
}

// CancelTurn resolves any pending server->client approval requests with `"cancel"`
// and invokes `turn/interrupt` on the active Codex turn.
func (s *Session) CancelTurn(ctx context.Context, turnID string) error {
	s.cancelPendingApprovals()

	s.mu.Lock()
	threadID := s.threadID
	codexTurnID := s.activeCodexTurnID
	if codexTurnID == "" {
		// Check reverse mapping if caller passed a Skein TurnID or raw Codex TurnID.
		for cID, sID := range s.turnIDMap {
			if sID == turnID || cID == turnID {
				codexTurnID = cID
				break
			}
		}
		if codexTurnID == "" {
			codexTurnID = strings.TrimSpace(turnID)
		}
	}
	s.mu.Unlock()

	if threadID == "" || codexTurnID == "" {
		return nil
	}

	_, err := s.callRPCWithHook(ctx, "turn/interrupt", turnInterruptParams{
		ThreadID: threadID,
		TurnID:   codexTurnID,
	}, nil)
	return err
}

// SetModel stores the updated model ID for subsequent `turn/start` calls and emits `EventSessionUpdated`.
func (s *Session) SetModel(ctx context.Context, modelID string) error {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"model ID must not be empty",
			nil,
		)
	}

	s.mu.Lock()
	s.model = trimmed
	s.overrideModel = trimmed
	snap := s.sessionSnapshotLocked()
	s.mu.Unlock()

	s.emit(ctx, protocol.EventSessionUpdated, "", snap)
	return nil
}

// SetReasoningEffort stores the updated reasoning effort for subsequent `turn/start` calls
// and emits `EventSessionUpdated`.
func (s *Session) SetReasoningEffort(ctx context.Context, effort string) error {
	trimmed := strings.TrimSpace(effort)

	s.mu.Lock()
	s.reasoningEffort = trimmed
	s.overrideEffort = trimmed
	snap := s.sessionSnapshotLocked()
	s.mu.Unlock()

	s.emit(ctx, protocol.EventSessionUpdated, "", snap)
	return nil
}

// SetAccessMode updates the approval/sandbox policy for subsequent turns and in-flight
// approval gates, emitting `EventSessionUpdated`.
func (s *Session) SetAccessMode(ctx context.Context, mode protocol.AccessMode) error {
	if mode == "" {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"access_mode must not be empty",
			nil,
		)
	}
	approvalPolicy, sandbox, err := mapAccessMode(mode)
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.accessMode = mode
	s.approvalPolicy = approvalPolicy
	s.sandbox = sandbox
	s.overrideApprovalPolicy = approvalPolicy
	s.overrideSandbox = sandbox
	snap := s.sessionSnapshotLocked()
	s.mu.Unlock()

	s.emit(ctx, protocol.EventSessionUpdated, "", snap)
	return nil
}

// Close performs deterministic 3-stage subprocess teardown while keeping stdout drained to EOF.
func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		s.closing.Store(true)
		s.cancelPendingApprovals()
		s.bgCancel()

		closeCtx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
		defer cancel()

		s.closeErr = s.proc.Close(closeCtx)
		<-s.readDone
		s.wg.Wait()
		s.cleanupTempUploadFiles()
	})
	return s.closeErr
}

func (s *Session) materializeUploadedImage(img adapter.ImageAttachmentData) (string, error) {
	ext := adapter.CanonicalImageExtForMime(img.MimeType)
	f, err := os.CreateTemp("", "skein-upload-*"+ext)
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err := f.Chmod(0o600); err != nil {
		// Best-effort on Windows where chmod bits are limited.
		_ = err
	}
	if _, err := f.Write(img.Raw); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	s.mu.Lock()
	s.tempUploadFiles = append(s.tempUploadFiles, path)
	s.mu.Unlock()
	return path, nil
}

func (s *Session) cleanupTempUploadFiles() {
	s.mu.Lock()
	paths := s.tempUploadFiles
	s.tempUploadFiles = nil
	s.mu.Unlock()
	for _, p := range paths {
		_ = os.Remove(p)
	}
}

// --- Wire Transport, Reader Loop & Multiplexing ---

func (s *Session) writeFrame(msg any) error {
	raw, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("codex: marshal frame: %w", err)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}

	frame := make([]byte, len(trimmed)+1)
	copy(frame, trimmed)
	frame[len(trimmed)] = '\n'

	s.writeMu.Lock()
	_, wErr := s.proc.Stdin().Write(frame)
	s.writeMu.Unlock()
	if wErr != nil {
		return s.wrapProtocolError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"codex stdin write failed: "+wErr.Error(),
		)
	}
	return nil
}

func (s *Session) callRPCWithHook(
	ctx context.Context,
	method string,
	params any,
	onSuccess func(json.RawMessage),
) (json.RawMessage, error) {
	if s.closing.Load() {
		return nil, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"codex session is closing",
			nil,
		)
	}

	id := s.nextID.Add(1)
	key := "n:" + fmt.Sprintf("%d", id)
	pc := &pendingCall{
		ch:        make(chan codexEnvelope, 1),
		onSuccess: onSuccess,
	}

	s.mu.Lock()
	if s.readExited.Load() {
		exitErr := s.exitRPCError
		s.mu.Unlock()
		if exitErr != nil {
			return nil, exitErr
		}
		return nil, s.wrapProtocolError(protocol.CodeInternalError, protocol.ErrInternal, "codex app-server exited")
	}
	s.pendingRPC[key] = pc
	s.mu.Unlock()

	if err := s.writeFrame(codexClientRequest{
		ID:     id,
		Method: method,
		Params: params,
	}); err != nil {
		s.mu.Lock()
		delete(s.pendingRPC, key)
		s.mu.Unlock()
		return nil, err
	}

	select {
	case env := <-pc.ch:
		if env.Error != nil {
			args := map[string]any{
				"method":        method,
				"upstream_code": env.Error.Code,
			}
			if tail := s.proc.StderrTail(stderrCrashTailBytes); tail != "" {
				args["stderr_tail"] = tail
			}
			code := protocol.CodeInternalError
			errCode := protocol.ErrInternal
			if env.Error.Code == protocol.CodeMethodNotFound {
				code = protocol.CodeCapabilityUnsupported
				errCode = protocol.ErrCapabilityUnsupported
			}
			return nil, protocol.NewRPCError(
				code,
				errCode,
				fmt.Sprintf("codex %s failed: %s", method, env.Error.Message),
				args,
			)
		}
		return env.Result, nil

	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pendingRPC, key)
		s.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (s *Session) readLoop() {
	defer close(s.readDone)

	scanner := bufio.NewScanner(s.proc.Stdout())
	scanner.Buffer(make([]byte, initialScannerBufSize), maxScannerBufSize)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var env codexEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			if !s.closing.Load() && s.handshakeDone.Load() {
				rpcErr := protocol.NewRPCError(
					protocol.CodeParseError,
					protocol.ErrParseError,
					"invalid JSON frame from codex app-server: "+err.Error(),
					nil,
				)
				s.emit(s.bgCtx, protocol.EventSessionError, "", protocol.SessionErrorPayload{
					Error:       *rpcErr,
					Recoverable: true,
				})
			}
			continue
		}

		hasID := hasNonNullID(env.ID)
		switch {
		case hasID && env.Method != "":
			// Bidirectional server->client request: dispatch concurrently so reader never blocks!
			envCopy := codexEnvelope{
				ID:     append(json.RawMessage(nil), env.ID...),
				Method: env.Method,
				Params: append(json.RawMessage(nil), env.Params...),
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.handleServerRequest(envCopy)
			}()

		case !hasID && env.Method != "":
			s.handleNotification(env)

		case hasID && env.Method == "":
			s.handleRPCResponse(env)
		}
	}

	scanErr := scanner.Err()
	closing := s.closing.Load()

	// Allow stderr ring buffer to flush trailing diagnostics when subprocess exits unexpectedly.
	var waitErr error
	if !closing {
		select {
		case <-s.proc.Done():
			waitErr = s.proc.WaitErr()
		case <-time.After(150 * time.Millisecond):
		}
	}

	stderrTail := s.proc.StderrTail(stderrCrashTailBytes)
	errMsg := "codex app-server stdout closed unexpectedly"
	if scanErr != nil {
		errMsg = "codex app-server stdout read error: " + scanErr.Error()
	} else if waitErr != nil {
		errMsg = "codex app-server exited unexpectedly: " + waitErr.Error()
	}

	args := map[string]any{}
	if stderrTail != "" {
		args["stderr_tail"] = stderrTail
	}
	if waitErr != nil {
		args["exit_error"] = waitErr.Error()
	}
	if len(args) == 0 {
		args = nil
	}
	rpcErr := protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, errMsg, args)

	s.mu.Lock()
	s.readExited.Store(true)
	s.exitRPCError = rpcErr

	pendingCalls := make([]*pendingCall, 0, len(s.pendingRPC))
	for k, pc := range s.pendingRPC {
		pendingCalls = append(pendingCalls, pc)
		delete(s.pendingRPC, k)
	}
	pendingApps := make([]*pendingApproval, 0, len(s.pendingApprovals))
	for k, pa := range s.pendingApprovals {
		pendingApps = append(pendingApps, pa)
		delete(s.pendingApprovals, k)
	}
	hasActiveWork := s.activeCodexTurnID != "" || s.activeSkeinTurnID != "" || s.pendingTurnStart != nil || len(pendingCalls) > 0 || len(pendingApps) > 0
	var stoppedSnap protocol.Session
	if !closing {
		if hasActiveWork {
			s.status = protocol.SessionError
		} else {
			s.status = protocol.SessionStopped
			stoppedSnap = s.sessionSnapshotLocked()
			stoppedSnap.Model = s.activeModelLocked()
			stoppedSnap.Status = protocol.SessionStopped
		}
	}
	s.mu.Unlock()

	for _, pa := range pendingApps {
		if pa.cancelCtx != nil {
			pa.cancelCtx()
		}
	}
	for _, pc := range pendingCalls {
		pc.ch <- codexEnvelope{
			Error: &codexRPCError{
				Code:    protocol.CodeInternalError,
				Message: errMsg,
			},
		}
	}

	if !closing && s.handshakeDone.Load() {
		if hasActiveWork {
			s.emit(context.Background(), protocol.EventSessionError, "", protocol.SessionErrorPayload{
				Error:       *rpcErr,
				Recoverable: false,
			})
		} else {
			s.emit(context.Background(), protocol.EventSessionUpdated, "", stoppedSnap)
		}
	}
}

func (s *Session) handleRPCResponse(env codexEnvelope) {
	key := normalizeIDKey(env.ID)
	s.mu.Lock()
	pc, ok := s.pendingRPC[key]
	if ok {
		delete(s.pendingRPC, key)
	}
	s.mu.Unlock()

	if !ok {
		return
	}
	if env.Error == nil && pc.onSuccess != nil {
		pc.onSuccess(env.Result)
	}
	pc.ch <- env
}

// --- Server->Client Notifications -> Canonical Skein Events ---

func (s *Session) handleNotification(env codexEnvelope) {
	switch env.Method {
	case "thread/started":
		var p struct {
			Thread struct {
				ID   string `json:"id"`
				Name string `json:"name,omitempty"`
			} `json:"thread"`
		}
		if err := json.Unmarshal(env.Params, &p); err == nil && p.Thread.ID != "" {
			s.mu.Lock()
			if s.threadID == "" {
				s.threadID = p.Thread.ID
			}
			if p.Thread.Name != "" && s.title == "" {
				s.title = p.Thread.Name
			}
			s.mu.Unlock()
		}

	case "thread/name/updated":
		var p threadNameUpdatedParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		name := p.ThreadName
		if name == "" {
			name = p.Name
		}
		s.mu.Lock()
		s.title = name
		snap := s.sessionSnapshotLocked()
		s.mu.Unlock()
		s.emit(s.bgCtx, protocol.EventSessionUpdated, "", snap)

	case "thread/status/changed":
		var p threadStatusChangedParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		status, ok := parseThreadStatus(p.Status)
		if !ok {
			return
		}
		s.mu.Lock()
		s.status = status
		snap := s.sessionSnapshotLocked()
		s.mu.Unlock()
		s.emit(s.bgCtx, protocol.EventSessionUpdated, "", snap)

	case "turn/started":
		var p turnLifecycleParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		s.claimAndEmitTurnStarted(p.Turn.ID)

	case "item/started":
		var p itemLifecycleParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		s.handleItemStarted(p)

	case "item/agentMessage/delta":
		var p itemDeltaParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		msgID := strings.TrimSpace(p.ItemID)
		if msgID == "" && turnID != "" {
			msgID = fmt.Sprintf("%s-msg", turnID)
		}
		emitDelta := p.Delta
		shouldEmit := true
		s.mu.Lock()
		buf, ok := s.msgBuffers[msgID]
		if !ok {
			buf = &strings.Builder{}
			s.msgBuffers[msgID] = buf
		}
		buf.WriteString(p.Delta)
		if !s.msgEmitted[msgID] {
			if strings.TrimSpace(buf.String()) == "" {
				shouldEmit = false
			} else {
				s.msgEmitted[msgID] = true
				emitDelta = buf.String()
			}
		}
		s.mu.Unlock()

		if shouldEmit {
			s.emit(s.bgCtx, protocol.EventMessageDelta, turnID, protocol.MessageDeltaPayload{
				MessageID: msgID,
				Role:      protocol.RoleAssistant,
				Delta:     emitDelta,
			})
		}

	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		var p itemDeltaParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		s.mu.Lock()
		if _, exists := s.thoughtStarts[p.ItemID]; !exists {
			s.thoughtStarts[p.ItemID] = time.Now()
		}
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventThoughtDelta, turnID, protocol.ThoughtDeltaPayload{
			ThoughtID: p.ItemID,
			Delta:     p.Delta,
		})

	case "item/commandExecution/outputDelta":
		var p itemDeltaParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		delta := s.boundItemOutputDelta(p.ItemID, p.Delta)
		if delta == "" {
			return
		}
		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID:  p.ItemID,
			Status:      "running",
			OutputDelta: delta,
		})

	case "item/fileChange/patchUpdated", "item/fileChange/outputDelta":
		var p itemDeltaParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		patchText := firstNonEmpty(p.Diff, p.Patch, p.Delta)
		add, del := countPatchLines(patchText)
		var locs []protocol.FileLocation
		if p.Path != "" {
			locs = []protocol.FileLocation{{Path: p.Path}}
		}

		s.mu.Lock()
		cached, ok := s.activeItems[p.ItemID]
		if !ok {
			cached = &cachedItemMeta{}
			s.activeItems[p.ItemID] = cached
		}
		if patchText != "" {
			cached.patch = patchText
			cached.additions = add
			cached.deletions = del
		}
		if p.Path != "" && cached.filePath == "" {
			cached.filePath = p.Path
		}
		boundedPatch := adapter.BoundToolOutputDelta(&cached.emittedOutputBytes, patchText, adapter.MaxEmittedToolOutputBytes)
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID:  p.ItemID,
			Status:      "running",
			OutputDelta: boundedPatch,
			Locations:   locs,
			Additions:   add,
			Deletions:   del,
		})

	case "mcpToolCall/progress", "item/mcpToolCall/progress":
		var p itemDeltaParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		delta := s.boundItemOutputDelta(p.ItemID, firstNonEmpty(p.Message, p.Delta))
		if delta == "" {
			return
		}
		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID:  p.ItemID,
			Status:      "running",
			OutputDelta: delta,
		})

	case "item/completed":
		var p itemLifecycleParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		s.handleItemCompleted(p)

	case "turn/diff/updated":
		var p turnDiffUpdatedParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		files, totalAdd, totalDel := ParseUnifiedDiff(p.Diff)
		s.emit(s.bgCtx, protocol.EventDiffUpdated, turnID, protocol.DiffUpdatedPayload{
			Patch:          p.Diff,
			Files:          files,
			TotalAdditions: totalAdd,
			TotalDeletions: totalDel,
		})

	case "turn/plan/updated":
		var p turnPlanUpdatedParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		steps := make([]protocol.PlanStep, 0, len(p.Plan))
		for i, st := range p.Plan {
			steps = append(steps, protocol.PlanStep{
				ID:     fmt.Sprintf("step-%d", i+1),
				Title:  st.Step,
				Status: mapPlanStepStatus(st.Status),
			})
		}
		s.emit(s.bgCtx, protocol.EventPlanUpdated, turnID, protocol.PlanUpdatedPayload{
			Steps: steps,
		})

	case "thread/tokenUsage/updated":
		var p tokenUsageUpdatedParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		var lastUsage *protocol.TokenUsage
		if p.TokenUsage.Last.hasAny() {
			lastUsage = &protocol.TokenUsage{
				InputTokens:      max(int64(0), p.TokenUsage.Last.InputTokens),
				OutputTokens:     max(int64(0), p.TokenUsage.Last.OutputTokens),
				ReasoningTokens:  max(int64(0), p.TokenUsage.Last.ReasoningOutputTokens),
				CachedTokens:     max(int64(0), p.TokenUsage.Last.CachedInputTokens),
				CacheWriteTokens: max(int64(0), p.TokenUsage.Last.CacheWriteInputTokens),
			}
		}
		ctxWin := p.TokenUsage.ModelContextWindow
		if ctxWin <= 0 {
			ctxWin = p.TokenUsage.ContextWindow
		}
		if ctxWin <= 0 {
			ctxWin = p.ModelContextWindow
		}
		hasTotal := p.TokenUsage.Total.hasAny()
		s.mu.Lock()
		if ctxWin > 0 {
			s.lastContextWindow = ctxWin
		}
		if !s.handshakeDone.Load() {
			if hasTotal {
				tot := p.TokenUsage.Total
				s.prevThreadTotal = &tot
			}
		} else {
			if lastUsage != nil {
				s.lastTokenUsage = lastUsage
			}
			if hasTotal {
				tot := p.TokenUsage.Total
				s.latestTurnTotal = &tot
			}
		}
		s.mu.Unlock()

	case "account/rateLimits/updated":
		var p accountRateLimitsUpdatedNotification
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		s.handleRateLimitsUpdated(p)

	case "turn/completed":
		var p turnLifecycleParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		s.handleTurnCompleted(p)

	case "serverRequest/resolved":
		var p serverRequestResolvedParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		s.handleServerRequestResolved(p)

	case "error":
		var p errorNotificationParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return
		}
		turnID := s.resolveSkeinTurnID(p.TurnID)
		msg := "codex session error"
		args := map[string]any{}
		if p.Error != nil {
			if p.Error.Message != "" {
				msg = p.Error.Message
			}
			if len(p.Error.CodexErrorInfo) > 0 {
				args["codex_error_info"] = string(bytes.TrimSpace(p.Error.CodexErrorInfo))
			}
		}
		if tail := s.proc.StderrTail(stderrCrashTailBytes); tail != "" {
			args["stderr_tail"] = tail
		}
		if len(args) == 0 {
			args = nil
		}
		recoverable := p.WillRetry || p.TurnID != ""
		rpcErr := protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, msg, args)
		s.emit(s.bgCtx, protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
			Error:       *rpcErr,
			Recoverable: recoverable,
		})
	}
}

func (s *Session) handleItemStarted(p itemLifecycleParams) {
	turnID := s.resolveSkeinTurnID(p.TurnID)
	it := p.Item

	switch it.Type {
	case "reasoning":
		s.mu.Lock()
		s.thoughtStarts[it.ID] = time.Now()
		s.mu.Unlock()

	case "agentMessage":
		msgID := strings.TrimSpace(it.ID)
		if msgID == "" && turnID != "" {
			msgID = fmt.Sprintf("%s-msg", turnID)
		}
		s.mu.Lock()
		if _, ok := s.msgBuffers[msgID]; !ok {
			s.msgBuffers[msgID] = &strings.Builder{}
		}
		s.mu.Unlock()

	case "commandExecution":
		toolKind, workKind := classifyCommandActions(it.CommandActions)
		inputJSON, _ := json.Marshal(map[string]string{
			"command": it.Command,
			"cwd":     it.Cwd,
		})
		s.mu.Lock()
		s.activeItems[it.ID] = &cachedItemMeta{
			itemType: it.Type,
			command:  it.Command,
			cwd:      it.Cwd,
			workKind: workKind,
		}
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
			ToolCallID: it.ID,
			Name:       "bash",
			Kind:       toolKind,
			Input:      inputJSON,
			Status:     "running",
		})
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID: it.ID,
			Kind:    workKind,
			Title:   firstNonEmpty(it.Command, "bash"),
			Summary: it.Cwd,
			Status:  "running",
		})

	case "fileChange":
		locs, paths, patch, add, del := summarizeFileChanges(it.Changes)
		inputJSON, _ := json.Marshal(map[string]any{"changes": it.Changes})
		var firstPath string
		if len(paths) > 0 {
			firstPath = paths[0]
		}
		s.mu.Lock()
		s.activeItems[it.ID] = &cachedItemMeta{
			itemType:  it.Type,
			workKind:  "edit",
			filePath:  firstPath,
			filePaths: paths,
			locations: locs,
			patch:     patch,
			additions: add,
			deletions: del,
		}
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
			ToolCallID: it.ID,
			Name:       "apply_patch",
			Kind:       "edit",
			Input:      adapter.BoundToolInputJSON(inputJSON, adapter.MaxEmittedToolInputBytes),
			Locations:  locs,
			Status:     "running",
		})
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID:   it.ID,
			Kind:      "edit",
			Title:     formatFileEditTitle(paths),
			FilePaths: paths,
			Additions: add,
			Deletions: del,
			Status:    "running",
		})

	case "mcpToolCall":
		name := it.Tool
		if it.Server != "" {
			name = it.Server + "/" + it.Tool
		}
		s.emit(s.bgCtx, protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
			ToolCallID: it.ID,
			Name:       firstNonEmpty(name, "mcp"),
			Kind:       "mcp",
			Input:      adapter.BoundToolInputJSON(it.Arguments, adapter.MaxEmittedToolInputBytes),
			Status:     "running",
		})

	case "dynamicToolCall":
		s.emit(s.bgCtx, protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
			ToolCallID: it.ID,
			Name:       firstNonEmpty(it.Tool, "tool"),
			Kind:       "other",
			Input:      adapter.BoundToolInputJSON(it.Arguments, adapter.MaxEmittedToolInputBytes),
			Status:     "running",
		})

	case "webSearch":
		inputJSON, _ := json.Marshal(map[string]string{"query": it.Query})
		s.emit(s.bgCtx, protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
			ToolCallID: it.ID,
			Name:       "web_search",
			Kind:       "search",
			Input:      inputJSON,
			Status:     "running",
		})
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID: it.ID,
			Kind:    "search",
			Title:   firstNonEmpty(it.Query, "web_search"),
			Status:  "running",
		})

	case "imageView":
		inputJSON, _ := json.Marshal(map[string]string{"path": it.Path})
		var locs []protocol.FileLocation
		if it.Path != "" {
			locs = []protocol.FileLocation{{Path: it.Path}}
		}
		s.emit(s.bgCtx, protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
			ToolCallID: it.ID,
			Name:       "image_view",
			Kind:       "read",
			Input:      inputJSON,
			Locations:  locs,
			Status:     "running",
		})

	case "collabAgentToolCall", "subAgentActivity":
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID: it.ID,
			Kind:    "subagent",
			Title:   firstNonEmpty(it.Tool, it.Prompt, "subagent"),
			Status:  "running",
		})
	}
}

func (s *Session) handleItemCompleted(p itemLifecycleParams) {
	turnID := s.resolveSkeinTurnID(p.TurnID)
	it := p.Item
	status := mapItemCompletionStatus(it.Status)

	switch it.Type {
	case "agentMessage":
		msgID := strings.TrimSpace(it.ID)
		if msgID == "" && turnID != "" {
			msgID = fmt.Sprintf("%s-msg", turnID)
		}
		content := it.Text
		wasEmitted := false
		s.mu.Lock()
		if buf, ok := s.msgBuffers[msgID]; ok {
			if content == "" {
				content = buf.String()
			}
			delete(s.msgBuffers, msgID)
		}
		wasEmitted = s.msgEmitted[msgID]
		delete(s.msgEmitted, msgID)
		s.mu.Unlock()

		if !wasEmitted && strings.TrimSpace(content) == "" {
			return
		}
		s.emit(s.bgCtx, protocol.EventMessageCompleted, turnID, protocol.MessageCompletedPayload{
			MessageID: msgID,
			Role:      protocol.RoleAssistant,
			Content:   content,
		})

	case "reasoning":
		var durMs int64
		if it.DurationMs != nil {
			durMs = *it.DurationMs
		}
		s.mu.Lock()
		if started, ok := s.thoughtStarts[it.ID]; ok {
			if durMs == 0 {
				durMs = time.Since(started).Milliseconds()
			}
			delete(s.thoughtStarts, it.ID)
		}
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventThoughtDelta, turnID, protocol.ThoughtDeltaPayload{
			ThoughtID:  it.ID,
			DurationMs: durMs,
			Completed:  true,
		})

	case "commandExecution":
		_, workKind := classifyCommandActions(it.CommandActions)
		cmdTitle := it.Command
		cwdSummary := it.Cwd

		s.mu.Lock()
		if cached, ok := s.activeItems[it.ID]; ok {
			if cmdTitle == "" {
				cmdTitle = cached.command
			}
			if cwdSummary == "" {
				cwdSummary = cached.cwd
			}
			if len(it.CommandActions) == 0 && cached.workKind != "" {
				workKind = cached.workKind
			}
			delete(s.activeItems, it.ID)
		}
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID: it.ID,
			Status:     status,
		})
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID: it.ID,
			Kind:    workKind,
			Title:   firstNonEmpty(cmdTitle, "bash"),
			Summary: cwdSummary,
			Status:  status,
		})

	case "fileChange":
		locs, paths, _, add, del := summarizeFileChanges(it.Changes)
		s.mu.Lock()
		if cached, ok := s.activeItems[it.ID]; ok {
			if len(paths) == 0 {
				paths = cached.filePaths
				locs = cached.locations
				add = cached.additions
				del = cached.deletions
			}
			delete(s.activeItems, it.ID)
		}
		s.mu.Unlock()

		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID: it.ID,
			Status:     status,
			Locations:  locs,
			Additions:  add,
			Deletions:  del,
		})
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID:   it.ID,
			Kind:      "edit",
			Title:     formatFileEditTitle(paths),
			FilePaths: paths,
			Additions: add,
			Deletions: del,
			Status:    status,
		})

	case "mcpToolCall", "dynamicToolCall", "imageView":
		s.mu.Lock()
		delete(s.activeItems, it.ID)
		s.mu.Unlock()
		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID: it.ID,
			Status:     status,
		})

	case "webSearch":
		s.emit(s.bgCtx, protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
			ToolCallID: it.ID,
			Status:     status,
		})
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID: it.ID,
			Kind:    "search",
			Title:   firstNonEmpty(it.Query, "web_search"),
			Status:  status,
		})

	case "collabAgentToolCall", "subAgentActivity":
		s.emit(s.bgCtx, protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
			EntryID: it.ID,
			Kind:    "subagent",
			Title:   firstNonEmpty(it.Tool, it.Prompt, "subagent"),
			Status:  status,
		})
	}
}

func (s *Session) boundItemOutputDelta(itemID, delta string) string {
	if delta == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cached, ok := s.activeItems[itemID]
	if !ok {
		cached = &cachedItemMeta{}
		s.activeItems[itemID] = cached
	}
	return adapter.BoundToolOutputDelta(&cached.emittedOutputBytes, delta, adapter.MaxEmittedToolOutputBytes)
}

func (s *Session) handleRateLimitsUpdated(p accountRateLimitsUpdatedNotification) {
	if p.RateLimits == nil && len(p.RateLimitsByLimitID) == 0 {
		return
	}

	s.mu.Lock()
	if p.RateLimits != nil {
		incomingID := normalizeLimitID(derefString(p.RateLimits.LimitID))
		primaryID := ""
		if s.lastRateLimitSnap != nil {
			primaryID = normalizeLimitID(derefString(s.lastRateLimitSnap.LimitID))
		}
		if s.lastRateLimitSnap == nil ||
			incomingID == "" ||
			(primaryID != "" && incomingID == primaryID) ||
			(primaryID == "" && incomingID == "codex") {
			s.lastRateLimitSnap = mergeCodexRateLimitSnapshot(s.lastRateLimitSnap, p.RateLimits)
		} else {
			if s.lastRateLimitsByID == nil {
				s.lastRateLimitsByID = make(map[string]*codexRateLimitSnapshot)
			}
			key := strings.TrimSpace(*p.RateLimits.LimitID)
			s.lastRateLimitsByID[key] = mergeCodexRateLimitSnapshot(s.lastRateLimitsByID[key], p.RateLimits)
		}
	}
	for k, snap := range p.RateLimitsByLimitID {
		if snap == nil {
			continue
		}
		if s.lastRateLimitsByID == nil {
			s.lastRateLimitsByID = make(map[string]*codexRateLimitSnapshot)
		}
		s.lastRateLimitsByID[k] = mergeCodexRateLimitSnapshot(s.lastRateLimitsByID[k], snap)
	}
	if p.RateLimitResetCredits != nil {
		cp := &codexRateLimitResetCredits{
			AvailableCount: p.RateLimitResetCredits.AvailableCount,
		}
		if len(p.RateLimitResetCredits.Credits) > 0 {
			cp.Credits = append([]json.RawMessage(nil), p.RateLimitResetCredits.Credits...)
		}
		s.lastResetCredits = cp
	}

	acct := cloneCodexAccount(s.lastAccountInfo)
	res := &codexAccountRateLimitsResult{
		RateLimits: cloneCodexRateLimitSnapshot(s.lastRateLimitSnap),
	}
	if len(s.lastRateLimitsByID) > 0 {
		res.RateLimitsByLimitID = make(map[string]*codexRateLimitSnapshot, len(s.lastRateLimitsByID))
		for k, v := range s.lastRateLimitsByID {
			res.RateLimitsByLimitID[k] = cloneCodexRateLimitSnapshot(v)
		}
	}
	if s.lastResetCredits != nil {
		cp := *s.lastResetCredits
		res.RateLimitResetCredits = &cp
	}
	cb := s.onQuotasChanged
	s.mu.Unlock()

	if cb == nil || s.closing.Load() {
		return
	}
	entry := buildCodexQuotaEntry(acct, res, protocol.QuotaSourceCodexLive, time.Now().UTC())
	cb([]protocol.UsageQuotaEntry{entry})
}

func (s *Session) handleTurnCompleted(p turnLifecycleParams) {
	turnID := s.resolveSkeinTurnID(p.Turn.ID)

	stopReason := "end_turn"
	switch p.Turn.Status {
	case "completed", "":
		stopReason = "end_turn"
	case "interrupted", "cancelled", "canceled":
		stopReason = "cancelled"
	case "failed":
		if p.Turn.Error.isContextWindowExceeded() {
			stopReason = "max_tokens"
		} else {
			stopReason = "error"
		}
	default:
		stopReason = "error"
	}

	s.mu.Lock()
	var usage *protocol.TokenUsage
	lastStep := s.lastTokenUsage
	if s.latestTurnTotal != nil {
		curr := *s.latestTurnTotal
		usage = computeCodexTurnUsageDelta(curr, s.prevThreadTotal)
		s.prevThreadTotal = &curr
		s.latestTurnTotal = nil
	} else {
		usage = lastStep
	}
	if usage != nil {
		if lastStep != nil {
			if ctxTok := protocol.EffectiveTotalTokens(protocol.HarnessCodex, *lastStep); ctxTok > 0 {
				usage.ContextTokens = ctxTok
			}
		}
		if s.lastContextWindow > 0 {
			usage.ContextWindow = s.lastContextWindow
		}
	}
	s.lastTokenUsage = nil
	resolvedModel := strings.TrimSpace(s.activeTurnModel)
	if resolvedModel == "" {
		resolvedModel = s.activeModelLocked()
	}
	startedAt := s.activeTurnStart
	if s.activeCodexTurnID == p.Turn.ID || p.Turn.ID == "" {
		s.activeCodexTurnID = ""
		s.activeSkeinTurnID = ""
		s.activeTurnModel = ""
		if s.turnReadyCh != nil {
			close(s.turnReadyCh)
			s.turnReadyCh = nil
		}
	}
	if !s.closing.Load() {
		if stopReason == "error" {
			s.status = protocol.SessionError
		} else {
			s.status = protocol.SessionIdle
		}
	}
	s.mu.Unlock()

	var durMs int64
	if p.Turn.DurationMs != nil {
		durMs = *p.Turn.DurationMs
	} else if !startedAt.IsZero() {
		durMs = time.Since(startedAt).Milliseconds()
	}

	if p.Turn.Status == "failed" || (stopReason == "error" && p.Turn.Error != nil) {
		msg := ""
		args := map[string]any{}
		if p.Turn.Error != nil {
			msg = strings.TrimSpace(p.Turn.Error.Message)
			if addInfo := strings.TrimSpace(p.Turn.Error.AdditionalInfo); addInfo != "" {
				if msg != "" {
					msg += ": " + addInfo
				} else {
					msg = addInfo
				}
			}
			if len(p.Turn.Error.CodexErrorInfo) > 0 {
				args["codex_error_info"] = string(bytes.TrimSpace(p.Turn.Error.CodexErrorInfo))
			}
		}
		if msg == "" {
			msg = "Codex turn failed"
		}
		if len(args) == 0 {
			args = nil
		}
		rpcErr := protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, msg, args)
		s.emit(s.bgCtx, protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
			Error:       *rpcErr,
			Recoverable: true,
		})
	}

	s.emit(s.bgCtx, protocol.EventTurnCompleted, turnID, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: stopReason,
		DurationMs: durMs,
		Harness:    protocol.HarnessCodex,
		Model:      resolvedModel,
		Usage:      usage,
	})
}

func computeCodexTurnUsageDelta(curr codexTokenBreakdown, prev *codexTokenBreakdown) *protocol.TokenUsage {
	if prev == nil || curr.InputTokens < prev.InputTokens || curr.TotalTokens < prev.TotalTokens {
		return &protocol.TokenUsage{
			InputTokens:      max(int64(0), curr.InputTokens),
			OutputTokens:     max(int64(0), curr.OutputTokens),
			ReasoningTokens:  max(int64(0), curr.ReasoningOutputTokens),
			CachedTokens:     max(int64(0), curr.CachedInputTokens),
			CacheWriteTokens: max(int64(0), curr.CacheWriteInputTokens),
		}
	}
	return &protocol.TokenUsage{
		InputTokens:      max(int64(0), curr.InputTokens-prev.InputTokens),
		OutputTokens:     max(int64(0), curr.OutputTokens-prev.OutputTokens),
		ReasoningTokens:  max(int64(0), curr.ReasoningOutputTokens-prev.ReasoningOutputTokens),
		CachedTokens:     max(int64(0), curr.CachedInputTokens-prev.CachedInputTokens),
		CacheWriteTokens: max(int64(0), curr.CacheWriteInputTokens-prev.CacheWriteInputTokens),
	}
}

// --- Bidirectional Server->Client Approval Handling ---

func (s *Session) handleServerRequest(env codexEnvelope) {
	switch env.Method {
	case "item/commandExecution/requestApproval",
		"item/fileChange/requestApproval",
		"item/permissions/requestApproval",
		"item/tool/requestUserInput",
		"mcpServer/elicitation/request":
	default:
		_ = s.writeFrame(codexClientErrorResponse{
			ID: env.ID,
			Error: &codexRPCError{
				Code:    protocol.CodeMethodNotFound,
				Message: "unsupported server request method: " + env.Method,
			},
		})
		return
	}

	var params approvalRequestParams
	_ = json.Unmarshal(env.Params, &params)

	approvalID := strings.TrimSpace(params.ApprovalID)
	if approvalID == "" {
		approvalID = "codex-req-" + formatIDLabel(env.ID)
	}
	turnID := s.resolveSkeinTurnID(params.TurnID)

	req, parsedForm := s.buildApprovalRequest(env.Method, approvalID, turnID, params)

	// Check active AccessMode policy before blocking on ApprovalGate.
	// Interactive questions (ApprovalQuestion) are NEVER auto-approved.
	s.mu.Lock()
	mode := s.accessMode
	worktreePath := s.worktreePath
	s.mu.Unlock()

	if req.Kind != protocol.ApprovalQuestion {
		if autoDecision, autoNote, autoOK := evaluateAutoApprovalPolicy(mode, env.Method, worktreePath, req.FilePath, params); autoOK {
			s.emit(s.bgCtx, protocol.EventApprovalRequested, turnID, req)
			result := buildApprovalWireResult(env.Method, params.Permissions, autoDecision, false)
			_ = s.writeFrame(codexClientResultResponse{ID: env.ID, Result: result})
			s.markAndEmitApprovalResolved(approvalID, turnID, autoDecision, autoNote, nil)
			return
		}
	}

	idKey := normalizeIDKey(env.ID)
	approvalCtx, cancelApproval := context.WithCancel(s.bgCtx)
	pa := &pendingApproval{
		rawID:       env.ID,
		approvalID:  approvalID,
		turnID:      turnID,
		method:      env.Method,
		permissions: params.Permissions,
		form:        parsedForm,
		questions:   req.Questions,
		cancelCtx:   cancelApproval,
	}

	s.mu.Lock()
	if s.closing.Load() || s.readExited.Load() {
		s.mu.Unlock()
		cancelApproval()
		return
	}
	s.pendingApprovals[idKey] = pa
	s.mu.Unlock()

	s.emit(s.bgCtx, protocol.EventApprovalRequested, turnID, req)

	if s.approvals == nil {
		s.removePendingApproval(idKey)
		cancelApproval()
		s.resolvePendingApproval(pa, protocol.DecisionDeny, "approval gate unavailable", nil, false)
		return
	}

	res, err := s.approvals.RequestApproval(approvalCtx, req)
	cancelled := err != nil || approvalCtx.Err() != nil
	s.removePendingApproval(idKey)
	cancelApproval()

	if cancelled {
		s.resolvePendingApproval(pa, protocol.DecisionDeny, "cancelled", nil, true)
		return
	}

	decision := res.Decision
	switch decision {
	case protocol.DecisionApproveOnce, protocol.DecisionApproveSession, protocol.DecisionDeny, protocol.DecisionAnswer:
	default:
		decision = protocol.DecisionDeny
	}
	s.resolvePendingApproval(pa, decision, res.Note, res.Answers, false)
}

func (s *Session) buildApprovalRequest(
	method string,
	approvalID string,
	turnID string,
	params approvalRequestParams,
) (protocol.ApprovalRequest, *protocol.ParsedElicitationForm) {
	req := protocol.ApprovalRequest{
		ApprovalID: approvalID,
		SessionID:  s.sessionID,
		TurnID:     turnID,
		ToolCallID: params.ItemID,
		Command:    params.Command,
		Cwd:        params.Cwd,
		ReasonCode: firstNonEmpty(params.Reason, params.Message),
		Options: []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionApproveSession,
			protocol.DecisionDeny,
		},
		CreatedAt: time.Now().UTC(),
	}

	s.mu.Lock()
	cached := s.activeItems[params.ItemID]
	s.mu.Unlock()

	var parsedForm *protocol.ParsedElicitationForm
	switch method {
	case "item/commandExecution/requestApproval":
		if hasNonNullID(params.NetworkApprovalContext) {
			req.Kind = protocol.ApprovalNetwork
		} else {
			req.Kind = protocol.ApprovalCommand
		}
		if cached != nil {
			if req.Command == "" {
				req.Command = cached.command
			}
			if req.Cwd == "" {
				req.Cwd = cached.cwd
			}
		}

	case "item/fileChange/requestApproval":
		req.Kind = protocol.ApprovalFileEdit
		if cached != nil {
			req.FilePath = cached.filePath
			if len(cached.filePaths) > 0 {
				req.FilePaths = append([]string(nil), cached.filePaths...)
			}
			req.Patch = cached.patch
		}
		if req.FilePath == "" {
			req.FilePath = params.GrantRoot
		}
		if len(req.FilePaths) == 0 && req.FilePath != "" {
			req.FilePaths = []string{req.FilePath}
		}

	case "item/permissions/requestApproval":
		rawPerms := strings.ToLower(string(params.Permissions))
		switch {
		case strings.Contains(rawPerms, "network"):
			req.Kind = protocol.ApprovalNetwork
		case strings.Contains(rawPerms, "filesystem") || strings.Contains(rawPerms, "file"):
			req.Kind = protocol.ApprovalFileEdit
		default:
			req.Kind = protocol.ApprovalCommand
		}

	case "item/tool/requestUserInput":
		req.Kind = protocol.ApprovalQuestion
		req.Boundary = protocol.BoundaryQuestion
		req.Message = strings.TrimSpace(params.Message)
		req.Options = []protocol.ApprovalDecision{protocol.DecisionAnswer, protocol.DecisionDeny}
		questions := make([]protocol.QuestionPrompt, 0, len(params.Questions))
		for qi, q := range params.Questions {
			qid := strings.TrimSpace(q.ID)
			if qid == "" {
				qid = fmt.Sprintf("q%d", qi+1)
			}
			opts := make([]protocol.QuestionOption, 0, len(q.Options))
			for oi, o := range q.Options {
				opts = append(opts, protocol.QuestionOption{
					ID:          fmt.Sprintf("o%d", oi+1),
					Label:       o.Label,
					Description: o.Description,
				})
			}
			questions = append(questions, protocol.QuestionPrompt{
				ID:         qid,
				Header:     strings.TrimSpace(q.Header),
				Question:   strings.TrimSpace(q.Question),
				Options:    opts,
				AllowOther: q.IsOther || len(opts) == 0,
				IsSecret:   q.IsSecret,
			})
		}
		req.Questions = questions
		if len(questions) > 0 && req.Title == "" {
			req.Title = firstNonEmpty(questions[0].Header, questions[0].Question)
		}

	case "mcpServer/elicitation/request":
		if strings.EqualFold(strings.TrimSpace(params.Mode), "form") && len(bytes.TrimSpace(params.RequestedSchema)) > 0 {
			if parsed, err := protocol.ParseElicitationForm(params.Message, params.RequestedSchema, false); err == nil && len(parsed.Questions) > 0 {
				parsedForm = parsed
				req.Kind = protocol.ApprovalQuestion
				req.Boundary = protocol.BoundaryQuestion
				req.Title = strings.TrimSpace(params.ServerName)
				req.Message = strings.TrimSpace(params.Message)
				req.Questions = parsed.Questions
				req.Options = []protocol.ApprovalDecision{protocol.DecisionAnswer, protocol.DecisionDeny}
				break
			}
		}
		req.Kind = protocol.ApprovalExternalMCP
		if req.Command == "" {
			req.Command = params.ServerName
		}
	}
	return req, parsedForm
}

func (s *Session) resolvePendingApproval(
	pa *pendingApproval,
	decision protocol.ApprovalDecision,
	note string,
	answers []protocol.QuestionAnswer,
	cancelled bool,
) {
	pa.respondOnce.Do(func() {
		var result any
		switch {
		case pa.method == "item/tool/requestUserInput":
			result = buildCodexUserInputWireResult(pa.questions, answers, cancelled || decision == protocol.DecisionDeny)
		case pa.form != nil:
			if cancelled || decision == protocol.DecisionDeny {
				result = elicitationResponse{Action: "cancel", Content: nil}
			} else if content, err := pa.form.BuildContent(answers); err == nil {
				result = elicitationResponse{Action: "accept", Content: content}
			} else {
				result = elicitationResponse{Action: "cancel", Content: nil}
			}
		default:
			result = buildApprovalWireResult(pa.method, pa.permissions, decision, cancelled)
		}
		_ = s.writeFrame(codexClientResultResponse{
			ID:     pa.rawID,
			Result: result,
		})
		s.markAndEmitApprovalResolved(pa.approvalID, pa.turnID, decision, note, answers)
	})
}

func (s *Session) cancelPendingApprovals() {
	s.mu.Lock()
	apps := make([]*pendingApproval, 0, len(s.pendingApprovals))
	for k, pa := range s.pendingApprovals {
		apps = append(apps, pa)
		delete(s.pendingApprovals, k)
	}
	s.mu.Unlock()

	for _, pa := range apps {
		if pa.cancelCtx != nil {
			pa.cancelCtx()
		}
		s.resolvePendingApproval(pa, protocol.DecisionDeny, "cancelled", nil, true)
	}
}

func (s *Session) removePendingApproval(idKey string) {
	s.mu.Lock()
	delete(s.pendingApprovals, idKey)
	s.mu.Unlock()
}

func (s *Session) markAndEmitApprovalResolved(
	approvalID string,
	turnID string,
	decision protocol.ApprovalDecision,
	note string,
	answers []protocol.QuestionAnswer,
) {
	s.mu.Lock()
	if _, already := s.resolvedApprovals[approvalID]; already {
		s.mu.Unlock()
		return
	}
	s.resolvedApprovals[approvalID] = struct{}{}
	s.mu.Unlock()

	s.emit(s.bgCtx, protocol.EventApprovalResolved, turnID, protocol.ApprovalResolution{
		ApprovalID: approvalID,
		SessionID:  s.sessionID,
		Decision:   decision,
		Note:       note,
		Answers:    answers,
		ResolvedAt: time.Now().UTC(),
	})
}

func (s *Session) handleServerRequestResolved(p serverRequestResolvedParams) {
	idKey := normalizeIDKey(p.RequestID)
	approvalID := "codex-req-" + formatIDLabel(p.RequestID)

	s.mu.Lock()
	if pa, ok := s.pendingApprovals[idKey]; ok {
		approvalID = pa.approvalID
		delete(s.pendingApprovals, idKey)
		if pa.cancelCtx != nil {
			pa.cancelCtx()
		}
	}
	_, already := s.resolvedApprovals[approvalID]
	if !already {
		s.resolvedApprovals[approvalID] = struct{}{}
	}
	s.mu.Unlock()

	if !already {
		s.emit(s.bgCtx, protocol.EventApprovalResolved, "", protocol.ApprovalResolution{
			ApprovalID: approvalID,
			SessionID:  s.sessionID,
			Decision:   protocol.DecisionApproveOnce,
			ResolvedAt: time.Now().UTC(),
		})
	}
}

func evaluateAutoApprovalPolicy(
	mode protocol.AccessMode,
	method string,
	worktreePath string,
	filePath string,
	params approvalRequestParams,
) (protocol.ApprovalDecision, string, bool) {
	switch mode {
	case protocol.AccessFullAuto:
		return protocol.DecisionApproveOnce, "auto-approved by full_auto policy", true

	case protocol.AccessPlan:
		if method == "item/commandExecution/requestApproval" || method == "item/fileChange/requestApproval" {
			return protocol.DecisionDeny, "denied by plan read-only policy", true
		}

	case protocol.AccessAutoEdit:
		if method == "item/fileChange/requestApproval" {
			if strings.Contains(strings.ToLower(params.Reason), "outside") {
				return "", "", false
			}
			target := firstNonEmpty(filePath, params.GrantRoot)
			if isPathWithinWorktree(worktreePath, target) {
				return protocol.DecisionApproveOnce, "auto-approved workspace edit", true
			}
		}
	}
	return "", "", false
}

func isPathWithinWorktree(worktreePath, targetPath string) bool {
	wt := strings.TrimSpace(worktreePath)
	tp := strings.TrimSpace(targetPath)
	if wt == "" || tp == "" {
		return false
	}
	absWT, err1 := filepath.Abs(wt)
	if err1 != nil {
		return false
	}
	if !filepath.IsAbs(tp) {
		tp = filepath.Join(absWT, tp)
	}
	absTP, err2 := filepath.Abs(tp)
	if err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absWT, absTP)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// --- State & Formatting Helpers ---

func (s *Session) resolveSkeinTurnID(codexTurnID string) string {
	codexTurnID = strings.TrimSpace(codexTurnID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if codexTurnID != "" {
		if mapped, ok := s.turnIDMap[codexTurnID]; ok && mapped != "" {
			return mapped
		}
	}
	if s.activeSkeinTurnID != "" {
		return s.activeSkeinTurnID
	}
	return codexTurnID
}

func (s *Session) sessionSnapshotLocked() protocol.Session {
	return protocol.Session{
		ID:           s.sessionID,
		Title:           s.title,
		Harness:         protocol.HarnessCodex,
		Model:           s.model,
		ReasoningEffort: s.reasoningEffort,
		AccessMode:      s.accessMode,
		Status:          s.status,
		Capabilities:    s.caps,
		UpdatedAt:       time.Now().UTC(),
	}
}

func (s *Session) emit(ctx context.Context, typ protocol.EventType, turnID string, payload any) {
	if s.sink == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_ = s.sink.Emit(ctx, typ, turnID, payload)
}

func (s *Session) wrapProtocolError(code int, errCode protocol.ErrorCode, msg string) *protocol.RPCError {
	var args map[string]any
	if tail := s.proc.StderrTail(stderrCrashTailBytes); tail != "" {
		args = map[string]any{"stderr_tail": tail}
	}
	return protocol.NewRPCError(code, errCode, msg, args)
}

func classifyCommandActions(actions []codexCommandAction) (toolKind string, workKind string) {
	if len(actions) == 0 {
		return "execute", "command"
	}
	allRead := true
	hasSearch := false
	for _, a := range actions {
		switch a.Type {
		case "read", "listFiles":
		case "search":
			allRead = false
			hasSearch = true
		default:
			allRead = false
		}
	}
	if allRead {
		return "read", "read"
	}
	if hasSearch {
		return "search", "search"
	}
	return "execute", "command"
}

func summarizeFileChanges(changes []codexFileEditChange) (
	locs []protocol.FileLocation,
	paths []string,
	combinedPatch string,
	totalAdd int,
	totalDel int,
) {
	var patchBuilder strings.Builder
	for _, ch := range changes {
		if ch.Path != "" {
			locs = append(locs, protocol.FileLocation{Path: ch.Path})
			paths = append(paths, ch.Path)
		}
		if ch.Diff != "" {
			if patchBuilder.Len() > 0 {
				patchBuilder.WriteByte('\n')
			}
			patchBuilder.WriteString(ch.Diff)
			a, d := countPatchLines(ch.Diff)
			totalAdd += a
			totalDel += d
		}
	}
	return locs, paths, patchBuilder.String(), totalAdd, totalDel
}

func formatFileEditTitle(paths []string) string {
	switch len(paths) {
	case 0:
		return "apply_patch"
	case 1:
		return paths[0]
	default:
		return fmt.Sprintf("%s (+%d more)", paths[0], len(paths)-1)
	}
}

func mapItemCompletionStatus(raw string) string {
	switch raw {
	case "completed", "":
		return "done"
	case "inProgress", "running":
		return "running"
	default:
		return "failed"
	}
}

func mapPlanStepStatus(raw string) string {
	switch raw {
	case "inProgress", "in_progress":
		return "in_progress"
	case "completed", "done":
		return "done"
	case "skipped":
		return "skipped"
	case "failed":
		return "failed"
	default:
		return "pending"
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
