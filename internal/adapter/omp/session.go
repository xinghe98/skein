package omp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultHandshakeTimeout = 15 * time.Second
	defaultCloseTimeout     = 5 * time.Second
	maxStdoutLineBytes      = DefaultMaxReassembledFrameBytes + (4 << 20)
)

type pendingRPCCall struct {
	onSuccess func(rpcResponseFrame)
	ch        chan rpcCallResult
}

type rpcCallResult struct {
	resp rpcResponseFrame
	err  error
}

type pendingApproval struct {
	approvalID        string
	turnID            string
	method            string
	options           []string
	isQuestion        bool
	cancel            context.CancelFunc
	cancelledByServer atomic.Bool
	resolveOnce       sync.Once
}

type activeTurnState struct {
	turnID              string
	prompt              string
	attachments         []protocol.ContextAttachment
	startedAt           time.Time
	startedOnce         sync.Once
	model               string
	usage               protocol.TokenUsage
	lastMsgContextToks  int64
	hasUsage            bool
	lastStopReason      string
	msgSeq              int
	activeDefaultMsgID  string
	msgBuffers          map[string]*strings.Builder
	msgEmitted          map[string]bool
	thoughtStarts       map[string]time.Time
	activeTools         []*activeToolCall
	deferredResult      *promptResultFrame
	settledBeforeResult bool
}

// ompProc encapsulates a single `omp --mode rpc` child process and its dedicated stdout reader.
type ompProc struct {
	parent        *sessionHandle
	proc          *adapter.ManagedProcess
	reassembler   *chunkReassembler
	maxFrameBytes atomic.Int64

	writeMu sync.Mutex

	pendingMu     sync.Mutex
	pending       map[string]*pendingRPCCall
	pendingClosed bool

	readyOnce  sync.Once
	readyCh    chan readyFrame
	readerDone chan struct{}
	closing    atomic.Bool
	approvalWG sync.WaitGroup
}

// sessionHandle implements adapter.SessionHandle, adapter.ResumeTokenProvider,
// adapter.ReasoningEffortSetter, adapter.ActiveModelProvider, and adapter.ModelCatalogObserver.
type sessionHandle struct {
	binPath string
	cfg     adapter.SessionConfig

	lifecycleMu sync.Mutex
	emitMu      sync.Mutex

	mu               sync.Mutex
	activeProc       *ompProc
	accessMode       protocol.AccessMode
	model            string
	reasoningEffort  string
	title            string
	resumeToken      string
	status           protocol.SessionStatus
	capabilities     protocol.Capabilities
	closed           bool
	activeTurn       *activeTurnState
	unsolicitedTurn  *activeTurnState
	pendingApprovals map[string]*pendingApproval
	discoveredModels []protocol.ModelInfo
	onModelsChanged  func([]protocol.ModelInfo)

	seq atomic.Uint64
}

var (
	_ adapter.SessionHandle         = (*sessionHandle)(nil)
	_ adapter.ResumeTokenProvider   = (*sessionHandle)(nil)
	_ adapter.ReasoningEffortSetter = (*sessionHandle)(nil)
	_ adapter.ActiveModelProvider   = (*sessionHandle)(nil)
	_ adapter.ModelCatalogObserver  = (*sessionHandle)(nil)
)

func newSessionHandle(binPath string, cfg adapter.SessionConfig, initialMode protocol.AccessMode) *sessionHandle {
	return &sessionHandle{
		binPath:          binPath,
		cfg:              cfg,
		accessMode:       initialMode,
		model:            strings.TrimSpace(cfg.Model),
		reasoningEffort:  strings.TrimSpace(cfg.ReasoningEffort),
		resumeToken:      strings.TrimSpace(cfg.ResumeToken),
		status:           protocol.SessionIdle,
		capabilities:     ompBaselineCapabilities(),
		pendingApprovals: make(map[string]*pendingApproval),
	}
}

func (h *sessionHandle) Kind() protocol.HarnessKind {
	return protocol.HarnessOMP
}

func (h *sessionHandle) Capabilities() protocol.Capabilities {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.capabilities
}

func (h *sessionHandle) ResumeToken() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resumeToken
}

func (h *sessionHandle) ActiveModel() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.model
}

func (h *sessionHandle) DiscoveredModels() []protocol.ModelInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	return adapter.CloneModelInfos(h.discoveredModels)
}

func (h *sessionHandle) SetOnModelsChanged(fn func([]protocol.ModelInfo)) {
	h.mu.Lock()
	h.onModelsChanged = fn
	h.mu.Unlock()
}

func (h *sessionHandle) nextID(prefix string) string {
	n := h.seq.Add(1)
	return fmt.Sprintf("%s-%d", prefix, n)
}

func (h *sessionHandle) emit(ctx context.Context, typ protocol.EventType, turnID string, payload any) {
	if h.cfg.Sink == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h.emitMu.Lock()
	defer h.emitMu.Unlock()
	_ = h.cfg.Sink.Emit(ctx, typ, turnID, payload)
}

func (h *sessionHandle) sessionSnapshot() protocol.Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now().UTC()
	return protocol.Session{
		ID:              h.cfg.SessionID,
		Title:           h.title,
		Harness:         protocol.HarnessOMP,
		Model:           h.model,
		ReasoningEffort: h.reasoningEffort,
		AccessMode:      h.accessMode,
		Status:          h.status,
		Capabilities:    h.capabilities,
		UpdatedAt:       now,
	}
}

// spawnAndHandshake launches a fresh `omp --mode rpc` process, negotiates Protocol v2,
// enables delta message filtering, captures initial session state, and best-effort
// fetches available models for the catalog observer.
func (h *sessionHandle) spawnAndHandshake(ctx context.Context, mode protocol.AccessMode, resumeToken string) error {
	trimmedResume := strings.TrimSpace(resumeToken)

	args, err := buildOMPRPCArgs(h.cfg.WorktreePath, mode, trimmedResume)
	if err != nil {
		return err
	}

	env := adapter.BuildHeadlessEnv(map[string]string{"PI_NO_TITLE": "1"}, h.cfg.ExtraEnv)
	mp, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: h.binPath,
		Args:   args,
		Dir:    h.cfg.WorktreePath,
		Env:    env,
	})
	if err != nil {
		return protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("failed to start omp --mode rpc: %v", err),
			map[string]any{"binary": h.binPath},
		)
	}

	p := &ompProc{
		parent:      h,
		proc:        mp,
		reassembler: newChunkReassembler(DefaultMaxReassembledFrameBytes),
		pending:     make(map[string]*pendingRPCCall),
		readyCh:     make(chan readyFrame, 1),
		readerDone:  make(chan struct{}),
	}
	p.maxFrameBytes.Store(DefaultMaxFrameBytes)

	go p.readLoop()

	hsCtx := ctx
	var hsCancel context.CancelFunc
	if _, hasDL := ctx.Deadline(); !hasDL {
		hsCtx, hsCancel = context.WithTimeout(ctx, defaultHandshakeTimeout)
		defer hsCancel()
	}

	var ready readyFrame
	select {
	case ready = <-p.readyCh:
	case <-p.readerDone:
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = p.gracefulClose(closeCtx)
		cancel()
		return protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"omp exited before emitting ready frame",
			map[string]any{
				"binary":      h.binPath,
				"stderr_tail": mp.StderrTail(4096),
			},
		)
	case <-hsCtx.Done():
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = p.gracefulClose(closeCtx)
		cancel()
		return protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("timed out waiting for omp ready frame: %v", hsCtx.Err()),
			map[string]any{
				"binary":      h.binPath,
				"stderr_tail": mp.StderrTail(4096),
			},
		)
	}

	if ready.MaxFrameBytes > 0 {
		p.maxFrameBytes.Store(int64(ready.MaxFrameBytes))
	}

	if ready.supportsProtocolV2() {
		if _, err := p.callRPC(hsCtx, "init-proto", negotiateProtocolCmd{
			ID:              "init-proto",
			Type:            "negotiate_protocol",
			ProtocolVersion: 2,
		}, nil); err != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = p.gracefulClose(closeCtx)
			cancel()
			return err
		}
	}

	if _, err := p.callRPC(hsCtx, "init-filter", setEventFilterCmd{
		ID:             "init-filter",
		Type:           "set_event_filter",
		Events:         nil,
		MessageUpdates: "delta",
	}, nil); err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = p.gracefulClose(closeCtx)
		cancel()
		return err
	}

	stateResp, err := p.callRPC(hsCtx, "init-state", simpleCmd{
		ID:   "init-state",
		Type: "get_state",
	}, nil)
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = p.gracefulClose(closeCtx)
		cancel()
		return err
	}

	var state getStateData
	if len(stateResp.Data) > 0 {
		_ = json.Unmarshal(stateResp.Data, &state)
	}

	// Best-effort query of live available models right after `get_state` (non-fatal if unsupported).
	var parsedModels []protocol.ModelInfo
	modelCtx, modelCancel := context.WithTimeout(hsCtx, 3*time.Second)
	modelsResp, modelsErr := p.callRPC(modelCtx, "init-models", simpleCmd{
		ID:   "init-models",
		Type: "get_available_models",
	}, nil)
	modelCancel()
	if modelsErr == nil && len(modelsResp.Data) > 0 {
		parsedModels = parseOMPAvailableModels(modelsResp.Data, state)
	}

	newToken := strings.TrimSpace(state.SessionFile)
	if newToken == "" {
		newToken = strings.TrimSpace(state.SessionID)
	}

	var initialPlan []protocol.PlanStep
	if len(state.TodoPhases) > 0 {
		initialPlan = flattenTodoPhases(state.TodoPhases)
	}

	h.mu.Lock()
	desiredModel := strings.TrimSpace(h.model)
	desiredEffort := strings.TrimSpace(h.reasoningEffort)
	h.mu.Unlock()

	appliedModel := ""
	if state.Model != nil {
		appliedModel = strings.TrimSpace(state.Model.CanonicalID())
	}
	modelSwitched := false

	// Pass 1 (Model): Apply explicit initial cfg.Model before reasoning effort so
	// per-model thinking support matches the newly applied model.
	if desiredModel != "" && !ompModelMatchesState(desiredModel, state.Model) {
		provider, modelID, parseErr := resolveOMPModelPair(desiredModel, parsedModels)
		if parseErr != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = p.gracefulClose(closeCtx)
			cancel()
			return wrapInitialModelError(desiredModel, parseErr)
		}
		cmdID := h.nextID("model")
		if _, setErr := p.callRPC(hsCtx, cmdID, setModelCmd{
			ID:       cmdID,
			Type:     "set_model",
			Provider: provider,
			ModelID:  modelID,
		}, nil); setErr != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = p.gracefulClose(closeCtx)
			cancel()
			return wrapInitialModelError(desiredModel, setErr)
		}
		appliedModel = provider + "/" + modelID
		state.Model = &ompModelRef{Provider: provider, ID: modelID}
		modelSwitched = true
	} else if desiredModel != "" && appliedModel == "" {
		appliedModel = desiredModel
	}

	// Pass 2 (ReasoningEffort): Apply desired effort after set_model so per-model
	// thinking capabilities reflect the active model.
	if desiredEffort != "" && (modelSwitched || !strings.EqualFold(desiredEffort, strings.TrimSpace(state.ThinkingLevel))) {
		cmdID := h.nextID("effort")
		if _, err := p.callRPC(hsCtx, cmdID, setThinkingLevelCmd{
			ID:    cmdID,
			Type:  "set_thinking_level",
			Level: desiredEffort,
		}, nil); err != nil && !isOMPUnsupportedError(err) {
			// Preserve best-effort behavior during initial handshake without tearing down session.
			_ = err
		}
	}

	var onModelsChanged func([]protocol.ModelInfo)
	var modelsSnap []protocol.ModelInfo

	h.mu.Lock()
	h.activeProc = p
	h.accessMode = mode
	if newToken != "" {
		h.resumeToken = newToken
	}
	if appliedModel != "" {
		h.model = appliedModel
	}
	if desiredEffort == "" {
		h.reasoningEffort = strings.TrimSpace(state.ThinkingLevel)
	}
	if len(parsedModels) > 0 {
		h.discoveredModels = parsedModels
		onModelsChanged = h.onModelsChanged
		modelsSnap = adapter.CloneModelInfos(parsedModels)
	}
	h.mu.Unlock()

	if onModelsChanged != nil && len(modelsSnap) > 0 {
		onModelsChanged(modelsSnap)
	}

	if len(initialPlan) > 0 {
		h.emit(ctx, protocol.EventPlanUpdated, "", protocol.PlanUpdatedPayload{Steps: initialPlan})
	}
	return nil
}

// StartTurn formats prompt & context attachments, sends `{"type":"prompt"}` to OMP,
// and emits EventTurnStarted.
func (h *sessionHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()

	turnID := strings.TrimSpace(req.TurnID)
	if turnID == "" {
		turnID = h.nextID("turn")
	}

	formattedMsg, images := formatPromptAndAttachments(h.cfg.WorktreePath, req.Prompt, req.Attachments)

	h.mu.Lock()
	if h.closed || h.activeProc == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrSessionNotFound,
			"omp session is closed",
			nil,
		)
	}
	if h.activeTurn != nil {
		busyTurn := h.activeTurn.turnID
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"an omp turn is already in progress",
			map[string]any{"turn_id": busyTurn},
		)
	}
	if h.unsolicitedTurn != nil {
		h.mu.Unlock()
		h.completeUnsolicitedTurn()
		h.mu.Lock()
		if h.closed || h.activeProc == nil {
			h.mu.Unlock()
			return protocol.NewRPCError(
				protocol.CodeInvalidRequest,
				protocol.ErrSessionNotFound,
				"omp session is closed",
				nil,
			)
		}
		if h.activeTurn != nil {
			busyTurn := h.activeTurn.turnID
			h.mu.Unlock()
			return protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrSessionBusy,
				"an omp turn is already in progress",
				map[string]any{"turn_id": busyTurn},
			)
		}
	}

	p := h.activeProc
	ts := &activeTurnState{
		turnID:        turnID,
		prompt:        req.Prompt,
		attachments:   req.Attachments,
		startedAt:     time.Now(),
		msgBuffers:    make(map[string]*strings.Builder),
		msgEmitted:    make(map[string]bool),
		thoughtStarts: make(map[string]time.Time),
	}
	h.activeTurn = ts
	h.status = protocol.SessionRunning
	h.mu.Unlock()

	emitStarted := func() {
		ts.startedOnce.Do(func() {
			h.emit(ctx, protocol.EventTurnStarted, turnID, protocol.TurnStartedPayload{
				TurnID:      turnID,
				Prompt:      req.Prompt,
				Attachments: req.Attachments,
			})
		})
	}

	_, err := p.callRPC(ctx, turnID, promptCmd{
		ID:      turnID,
		Type:    "prompt",
		Message: formattedMsg,
		Images:  images,
	}, func(_ rpcResponseFrame) {
		emitStarted()
	})
	if err != nil {
		h.mu.Lock()
		if h.activeTurn == ts {
			h.activeTurn = nil
			h.status = protocol.SessionIdle
		}
		h.mu.Unlock()
		return err
	}

	emitStarted()
	return nil
}

// SteerTurn injects mid-turn guidance, attachments, and formatted diff review annotations via `{"type":"steer"}`.
func (h *sessionHandle) SteerTurn(ctx context.Context, req adapter.SteerRequest) error {
	h.mu.Lock()
	if h.closed || h.activeProc == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrSessionNotFound,
			"omp session is closed",
			nil,
		)
	}
	if h.activeTurn == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"cannot steer: no active omp turn",
			nil,
		)
	}
	p := h.activeProc
	turnID := strings.TrimSpace(req.TurnID)
	if turnID == "" {
		turnID = h.activeTurn.turnID
	}
	h.mu.Unlock()

	steerID := h.nextID("steer")
	baseMsg := formatSteerMessage(req.Instruction, req.Annotations)
	msg, images := formatPromptAndAttachments(h.cfg.WorktreePath, baseMsg, req.Attachments)

	var emittedOnce sync.Once
	emitSteered := func() {
		emittedOnce.Do(func() {
			h.emit(ctx, protocol.EventTurnSteered, turnID, protocol.TurnSteeredPayload{
				TurnID:      turnID,
				Instruction: req.Instruction,
				Attachments: req.Attachments,
				Annotations: req.Annotations,
			})
		})
	}

	if _, err := p.callRPC(ctx, steerID, steerCmd{
		ID:      steerID,
		Type:    "steer",
		Message: msg,
		Images:  images,
	}, func(_ rpcResponseFrame) {
		emitSteered()
	}); err != nil {
		return err
	}

	emitSteered()
	return nil
}

// CancelTurn cancels all in-flight local ApprovalGate waits and sends `{"type":"abort"}`.
func (h *sessionHandle) CancelTurn(ctx context.Context, turnID string) error {
	h.mu.Lock()
	if h.closed || h.activeProc == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrSessionNotFound,
			"omp session is closed",
			nil,
		)
	}
	p := h.activeProc
	var toCancel []*pendingApproval
	for id, pa := range h.pendingApprovals {
		if turnID == "" || pa.turnID == "" || pa.turnID == turnID {
			toCancel = append(toCancel, pa)
			delete(h.pendingApprovals, id)
		}
	}
	h.mu.Unlock()

	cancelledFlag := true
	for _, pa := range toCancel {
		pa.cancel()
		_ = p.writeFrame(extensionUIResponseFrame{
			Type:      "extension_ui_response",
			ID:        pa.approvalID,
			Cancelled: &cancelledFlag,
		})
		pa.resolveOnce.Do(func() {
			h.emit(ctx, protocol.EventApprovalResolved, pa.turnID, protocol.ApprovalResolution{
				ApprovalID: pa.approvalID,
				SessionID:  h.cfg.SessionID,
				Decision:   protocol.DecisionDeny,
				ResolvedAt: time.Now().UTC(),
			})
		})
	}

	abortID := h.nextID("abort")
	_, err := p.callRPC(ctx, abortID, simpleCmd{
		ID:   abortID,
		Type: "abort",
	}, nil)
	return err
}

// SetModel resolves `<provider>/<modelId>` (or a discovered unprefixed model ID)
// and sends `{"type":"set_model"}`.
func (h *sessionHandle) SetModel(ctx context.Context, modelID string) error {
	h.mu.Lock()
	closed := h.closed || h.activeProc == nil
	p := h.activeProc
	models := h.discoveredModels
	h.mu.Unlock()

	provider, id, err := resolveOMPModelPair(modelID, models)
	if err != nil {
		return err
	}
	if closed {
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrSessionNotFound,
			"omp session is closed",
			nil,
		)
	}

	cmdID := h.nextID("model")
	if _, err := p.callRPC(ctx, cmdID, setModelCmd{
		ID:       cmdID,
		Type:     "set_model",
		Provider: provider,
		ModelID:  id,
	}, nil); err != nil {
		return err
	}

	canonical := provider + "/" + id
	h.mu.Lock()
	h.model = canonical
	h.mu.Unlock()

	h.emit(ctx, protocol.EventSessionUpdated, "", h.sessionSnapshot())
	return nil
}

func ompModelMatchesState(desired string, stateModel *ompModelRef) bool {
	trimmed := strings.TrimSpace(desired)
	if trimmed == "" || stateModel == nil {
		return false
	}
	if cid := strings.TrimSpace(stateModel.CanonicalID()); cid != "" && strings.EqualFold(trimmed, cid) {
		return true
	}
	rawID := strings.TrimSpace(stateModel.ID)
	if rawID != "" && strings.EqualFold(trimmed, rawID) {
		return true
	}
	prov := strings.TrimSpace(stateModel.Provider)
	if prov != "" && len(rawID) > len(prov)+1 && strings.EqualFold(rawID[:len(prov)], prov) && rawID[len(prov)] == '/' {
		if strings.EqualFold(trimmed, strings.TrimSpace(rawID[len(prov)+1:])) {
			return true
		}
	}
	return false
}

func resolveOMPModelPair(modelID string, models []protocol.ModelInfo) (provider, id string, err error) {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return "", "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"omp model ID must have format <provider>/<modelId>",
			map[string]any{"model": modelID},
		)
	}
	if prov, mid, ok := strings.Cut(trimmed, "/"); ok {
		prov = strings.TrimSpace(prov)
		mid = strings.TrimSpace(mid)
		if prov == "" || mid == "" {
			return "", "", protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"omp model ID must have format <provider>/<modelId>",
				map[string]any{"model": modelID},
			)
		}
		return prov, mid, nil
	}
	var ciProv, ciID string
	for _, m := range models {
		candProv, candID, ok := strings.Cut(strings.TrimSpace(m.ID), "/")
		candProv = strings.TrimSpace(candProv)
		candID = strings.TrimSpace(candID)
		if !ok || candProv == "" || candID == "" {
			continue
		}
		if candID == trimmed {
			return candProv, candID, nil
		}
		if ciProv == "" && strings.EqualFold(candID, trimmed) {
			ciProv, ciID = candProv, candID
		}
	}
	if ciProv != "" {
		return ciProv, ciID, nil
	}
	return "", "", protocol.NewRPCError(
		protocol.CodeInvalidParams,
		protocol.ErrInvalidParams,
		"omp model ID must have format <provider>/<modelId>",
		map[string]any{"model": modelID},
	)
}

func wrapInitialModelError(desiredModel string, err error) error {
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		args := map[string]any{"model": desiredModel}
		for k, v := range rpcErr.Args {
			args[k] = v
		}
		return protocol.NewRPCError(
			rpcErr.Code,
			rpcErr.ErrorCode,
			fmt.Sprintf("omp initial set_model %q failed: %s", desiredModel, rpcErr.Message),
			args,
		)
	}
	return protocol.NewRPCError(
		protocol.CodeInternalError,
		protocol.ErrInternal,
		fmt.Sprintf("omp initial set_model %q failed: %v", desiredModel, err),
		map[string]any{"model": desiredModel},
	)
}

// SetReasoningEffort updates the session's thinking/reasoning level, sending
// `{"type":"set_thinking_level"}` to the live OMP process and gracefully ignoring
// unsupported-command rejections.
func (h *sessionHandle) SetReasoningEffort(ctx context.Context, effort string) error {
	trimmed := strings.TrimSpace(effort)

	h.mu.Lock()
	if h.closed || h.activeProc == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrSessionNotFound,
			"omp session is closed",
			nil,
		)
	}
	p := h.activeProc
	h.mu.Unlock()

	if trimmed != "" {
		cmdID := h.nextID("effort")
		if _, err := p.callRPC(ctx, cmdID, setThinkingLevelCmd{
			ID:    cmdID,
			Type:  "set_thinking_level",
			Level: trimmed,
		}, nil); err != nil && !isOMPUnsupportedError(err) {
			return err
		}
	}

	h.mu.Lock()
	h.reasoningEffort = trimmed
	h.mu.Unlock()

	h.emit(ctx, protocol.EventSessionUpdated, "", h.sessionSnapshot())
	return nil
}

func isOMPUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		if rpcErr.Code == protocol.CodeMethodNotFound ||
			rpcErr.ErrorCode == protocol.ErrMethodNotFound ||
			rpcErr.Code == protocol.CodeCapabilityUnsupported ||
			rpcErr.ErrorCode == protocol.ErrCapabilityUnsupported {
			return true
		}
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "unknown command") ||
		strings.Contains(lower, "unknown type") ||
		strings.Contains(lower, "unsupported") ||
		strings.Contains(lower, "not supported") ||
		strings.Contains(lower, "unrecognized")
}

// SetAccessMode updates the in-memory approval policy atomically across all modes
// (`ask`, `auto_edit`, `full_auto`, `plan`) and emits EventSessionUpdated without
// restarting the subprocess. Real `omp` runs with `--approval-mode always-ask` and
// has no `--approval-mode plan` flag; `evaluateAccessPolicy` enforces every mode
// directly on incoming `extension_ui_request` dialogs.
func (h *sessionHandle) SetAccessMode(ctx context.Context, mode protocol.AccessMode) error {
	if err := validateAccessMode(mode); err != nil {
		return err
	}

	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()

	h.mu.Lock()
	if h.closed || h.activeProc == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrSessionNotFound,
			"omp session is closed",
			nil,
		)
	}
	h.accessMode = mode
	h.mu.Unlock()

	h.emit(ctx, protocol.EventSessionUpdated, "", h.sessionSnapshot())
	return nil
}

// Close executes 3-stage graceful teardown: cancels active approvals, closes stdin while
// keeping stdout draining until io.EOF, and completes ManagedProcess.Close.
func (h *sessionHandle) Close() error {
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()

	h.mu.Lock()
	if h.closed && h.activeProc == nil {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	h.status = protocol.SessionStopped
	p := h.activeProc
	h.activeProc = nil

	var approvals []*pendingApproval
	for id, pa := range h.pendingApprovals {
		approvals = append(approvals, pa)
		delete(h.pendingApprovals, id)
	}
	h.mu.Unlock()

	for _, pa := range approvals {
		pa.cancel()
	}

	if p == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
	defer cancel()
	return p.gracefulClose(ctx)
}

// --- Per-Process RPC & Wire Transport (`ompProc`) ---

func (p *ompProc) writeFrame(frame any) error {
	raw, err := json.Marshal(frame)
	if err != nil {
		return fmt.Errorf("omp marshal frame: %w", err)
	}
	limit := p.maxFrameBytes.Load()
	if limit <= 0 {
		limit = DefaultMaxFrameBytes
	}
	if int64(len(raw)+1) >= limit {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"inbound omp RPC frame exceeds maxFrameBytes",
			map[string]any{"bytes": len(raw) + 1, "max_bytes": limit},
		)
	}
	raw = append(raw, '\n')

	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if p.closing.Load() {
		return protocol.NewRPCError(
			protocol.CodeInvalidRequest,
			protocol.ErrHarnessUnavailable,
			"omp stdin is closing",
			nil,
		)
	}
	_, err = p.proc.Stdin().Write(raw)
	return err
}

func (p *ompProc) callRPC(
	ctx context.Context,
	id string,
	payload any,
	onSuccess func(rpcResponseFrame),
) (rpcResponseFrame, error) {
	call := &pendingRPCCall{
		onSuccess: onSuccess,
		ch:        make(chan rpcCallResult, 1),
	}

	p.pendingMu.Lock()
	if p.pendingClosed {
		p.pendingMu.Unlock()
		return rpcResponseFrame{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"omp RPC connection is closed",
			map[string]any{"stderr_tail": p.proc.StderrTail(4096)},
		)
	}
	p.pending[id] = call
	p.pendingMu.Unlock()

	if err := p.writeFrame(payload); err != nil {
		p.pendingMu.Lock()
		delete(p.pending, id)
		p.pendingMu.Unlock()
		return rpcResponseFrame{}, err
	}

	select {
	case res := <-call.ch:
		return res.resp, res.err
	case <-ctx.Done():
		p.pendingMu.Lock()
		delete(p.pending, id)
		p.pendingMu.Unlock()
		return rpcResponseFrame{}, ctx.Err()
	}
}

func (p *ompProc) failAllPending(err error) int {
	p.pendingMu.Lock()
	if p.pendingClosed {
		p.pendingMu.Unlock()
		return 0
	}
	p.pendingClosed = true
	calls := make([]*pendingRPCCall, 0, len(p.pending))
	for id, c := range p.pending {
		calls = append(calls, c)
		delete(p.pending, id)
	}
	p.pendingMu.Unlock()

	for _, c := range calls {
		c.ch <- rpcCallResult{err: err}
	}
	return len(calls)
}

func (p *ompProc) gracefulClose(ctx context.Context) error {
	p.closing.Store(true)
	p.failAllPending(protocol.NewRPCError(
		protocol.CodeInvalidRequest,
		protocol.ErrHarnessUnavailable,
		"omp process shutting down",
		nil,
	))

	// Stage 1: Close stdin first while keeping readLoop draining stdout until io.EOF!
	p.writeMu.Lock()
	_ = p.proc.Stdin().Close()
	p.writeMu.Unlock()

	closeErr := p.proc.Close(ctx)

	select {
	case <-p.readerDone:
	case <-time.After(1 * time.Second):
	}
	p.approvalWG.Wait()
	return closeErr
}

func readLineBounded(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var accum []byte
	for {
		frag, err := r.ReadSlice('\n')
		if err == nil {
			if len(accum) == 0 {
				out := make([]byte, len(frag))
				copy(out, frag)
				return out, nil
			}
			if len(accum)+len(frag) > maxBytes {
				return nil, protocol.NewRPCError(
					protocol.CodeParseError,
					protocol.ErrParseError,
					"omp stdout frame exceeds maximum line buffer",
					map[string]any{"max_bytes": maxBytes},
				)
			}
			accum = append(accum, frag...)
			return accum, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			if len(accum)+len(frag) > maxBytes {
				return nil, protocol.NewRPCError(
					protocol.CodeParseError,
					protocol.ErrParseError,
					"omp stdout frame exceeds maximum line buffer",
					map[string]any{"max_bytes": maxBytes},
				)
			}
			accum = append(accum, frag...)
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(frag) > 0 {
				if len(accum)+len(frag) > maxBytes {
					return nil, protocol.NewRPCError(
						protocol.CodeParseError,
						protocol.ErrParseError,
						"omp stdout frame exceeds maximum line buffer",
						map[string]any{"max_bytes": maxBytes},
					)
				}
				accum = append(accum, frag...)
			}
			if len(accum) > 0 {
				return accum, nil
			}
			return nil, io.EOF
		}
		return nil, err
	}
}

func (p *ompProc) readLoop() {
	var loopErr error
	defer func() {
		close(p.readerDone)

		eofErr := loopErr
		if eofErr == nil {
			eofErr = p.reassembler.CheckEOF()
		}

		failErr := eofErr
		if failErr == nil {
			failErr = protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				"omp stdout reached EOF",
				map[string]any{"stderr_tail": p.proc.StderrTail(4096)},
			)
		}
		failedRPCs := p.failAllPending(failErr)

		if !p.closing.Load() && p.parent != nil {
			p.parent.handleUnexpectedDisconnect(p, eofErr, failedRPCs > 0)
		}
	}()

	reader := bufio.NewReaderSize(p.proc.Stdout(), 64*1024)
	for {
		line, err := readLineBounded(reader, maxStdoutLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			loopErr = err
			if !p.closing.Load() && p.parent != nil {
				p.parent.emitProtocolError(err, true)
			}
			return
		}

		frame, ready, chunkErr := p.reassembler.FeedLine(line)
		if chunkErr != nil {
			if p.parent != nil {
				p.parent.emitProtocolError(chunkErr, true)
			}
			continue
		}
		if !ready {
			continue
		}
		p.dispatchFrame(frame)
	}
}

func mapOMPCommandError(resp rpcResponseFrame, fallbackMsg string) *protocol.RPCError {
	msg := fallbackMsg
	if resp.Error != nil && resp.Error.Message != "" {
		msg = resp.Error.Message
	}
	if resp.Error != nil &&
		(strings.EqualFold(strings.TrimSpace(resp.Error.Category), "session_busy") ||
			strings.Contains(strings.ToLower(resp.Error.Message), "session_busy")) {
		return protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			msg,
			map[string]any{"command": resp.Command},
		)
	}
	return protocol.NewRPCError(
		protocol.CodeInternalError,
		protocol.ErrInternal,
		msg,
		map[string]any{"command": resp.Command},
	)
}

func (p *ompProc) dispatchFrame(frame []byte) {
	var probe frameTypeProbe
	if err := json.Unmarshal(frame, &probe); err != nil {
		return
	}

	switch probe.Type {
	case "ready":
		var rf readyFrame
		if err := json.Unmarshal(frame, &rf); err == nil {
			if rf.MaxReassembledFrameBytes > 0 {
				p.reassembler.setMaxReassembledBytes(rf.MaxReassembledFrameBytes)
			}
			p.readyOnce.Do(func() {
				p.readyCh <- rf
			})
		}

	case "response":
		var resp rpcResponseFrame
		if err := json.Unmarshal(frame, &resp); err != nil {
			return
		}
		p.pendingMu.Lock()
		call, ok := p.pending[resp.ID]
		if ok {
			delete(p.pending, resp.ID)
		}
		p.pendingMu.Unlock()

		if !ok {
			if !resp.Success && p.parent != nil {
				p.parent.emitProtocolError(mapOMPCommandError(resp, "omp command failed"), true)
			}
			return
		}

		if !resp.Success {
			rpcErr := mapOMPCommandError(resp, fmt.Sprintf("omp %s failed", resp.Command))
			call.ch <- rpcCallResult{resp: resp, err: rpcErr}
			return
		}

		if call.onSuccess != nil {
			call.onSuccess(resp)
		}
		call.ch <- rpcCallResult{resp: resp}

	default:
		if p.parent == nil {
			return
		}
		switch probe.Type {
		case "message_update":
			var f messageUpdateFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onMessageUpdate(f)
			}

		case "message_end":
			var f messageEndFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onMessageEnd(f)
			}

		case "tool_execution_start":
			var f toolExecutionStartFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onToolExecutionStart(f)
			}

		case "tool_execution_update":
			var f toolExecutionUpdateFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onToolExecutionUpdate(f)
			}

		case "tool_stream_update":
			var f toolStreamUpdateFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onToolStreamUpdate(f)
			}

		case "tool_execution_end":
			var f toolExecutionEndFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onToolExecutionEnd(f)
			}

		case "subagent_lifecycle":
			var f subagentLifecycleFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onSubagentLifecycle(f)
			}

		case "extension_ui_request":
			var f extensionUIRequestFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onExtensionUIRequest(p, f)
			}

		case "prompt_result":
			var f promptResultFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onPromptResult(f)
			}

		case "agent_end":
			var f agentEndFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				p.parent.onAgentEnd(f)
			}

		case "session_settled":
			p.parent.onSessionSettled()

		case "extension_error":
			var f extensionErrorFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				msg := "omp extension error"
				if f.Error != nil && f.Error.Message != "" {
					msg = f.Error.Message
				}
				p.parent.emitProtocolError(protocol.NewRPCError(
					protocol.CodeInternalError,
					protocol.ErrInternal,
					msg,
					map[string]any{"extension": f.ExtensionPath, "event": f.Event},
				), true)
			}

		case "notice":
			var f noticeFrame
			if err := json.Unmarshal(frame, &f); err == nil {
				lvl := strings.ToLower(strings.TrimSpace(f.Level))
				if lvl == "" {
					lvl = strings.ToLower(strings.TrimSpace(f.Severity))
				}
				if lvl == "error" {
					msg := f.Message
					if msg == "" {
						msg = f.Title
					}
					if msg == "" {
						msg = "omp error notice"
					}
					p.parent.emitProtocolError(protocol.NewRPCError(
						protocol.CodeInternalError,
						protocol.ErrInternal,
						msg,
						nil,
					), true)
				}
			}
		}
	}
}

// --- Event Normalization Handlers on `sessionHandle` ---

func (h *sessionHandle) currentTurnAndEnsureStarted() (*activeTurnState, string) {
	h.mu.Lock()
	ts := h.activeTurn
	h.mu.Unlock()
	if ts == nil {
		return nil, ""
	}
	ts.startedOnce.Do(func() {
		h.emit(context.Background(), protocol.EventTurnStarted, ts.turnID, protocol.TurnStartedPayload{
			TurnID:      ts.turnID,
			Prompt:      ts.prompt,
			Attachments: ts.attachments,
		})
	})
	return ts, ts.turnID
}

func (h *sessionHandle) ensureUnsolicitedTurnLocked() *activeTurnState {
	if h.unsolicitedTurn == nil {
		h.unsolicitedTurn = &activeTurnState{
			turnID:        h.nextID("ext-turn"),
			startedAt:     time.Now(),
			msgBuffers:    make(map[string]*strings.Builder),
			thoughtStarts: make(map[string]time.Time),
		}
	}
	if !h.closed && h.status != protocol.SessionWaitingApproval {
		h.status = protocol.SessionRunning
	}
	return h.unsolicitedTurn
}

func (h *sessionHandle) currentOrUnsolicitedTurn() (*activeTurnState, string) {
	h.mu.Lock()
	if ts := h.activeTurn; ts != nil {
		h.mu.Unlock()
		ts.startedOnce.Do(func() {
			h.emit(context.Background(), protocol.EventTurnStarted, ts.turnID, protocol.TurnStartedPayload{
				TurnID:      ts.turnID,
				Prompt:      ts.prompt,
				Attachments: ts.attachments,
			})
		})
		return ts, ts.turnID
	}
	ts := h.ensureUnsolicitedTurnLocked()
	turnID := ts.turnID
	h.mu.Unlock()
	return ts, turnID
}

func (h *sessionHandle) resolveMessageID(ts *activeTurnState, rawID string, finalize bool) string {
	if trimmed := strings.TrimSpace(rawID); trimmed != "" {
		return trimmed
	}
	if ts == nil {
		return "msg-default"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if ts.activeDefaultMsgID == "" {
		ts.msgSeq++
		ts.activeDefaultMsgID = fmt.Sprintf("%s-msg-%d", ts.turnID, ts.msgSeq)
	}
	id := ts.activeDefaultMsgID
	if finalize {
		ts.activeDefaultMsgID = ""
	}
	return id
}

func (h *sessionHandle) onMessageUpdate(f messageUpdateFrame) {
	ev := f.AssistantMessageEvent
	producesEvent := false
	switch ev.Type {
	case "text_delta":
		producesEvent = ev.Delta != ""
	case "text_end":
		producesEvent = ev.Content != ""
	case "thinking_delta", "thinking_end":
		producesEvent = true
	}
	if !producesEvent {
		h.currentTurnAndEnsureStarted()
		return
	}

	ts, turnID := h.currentOrUnsolicitedTurn()
	msgID := h.resolveMessageID(ts, f.MessageID, false)

	switch ev.Type {
	case "text_delta":
		if ev.Delta == "" {
			return
		}
		emitDelta := ev.Delta
		shouldEmit := true
		if ts != nil {
			h.mu.Lock()
			if ts.msgBuffers == nil {
				ts.msgBuffers = make(map[string]*strings.Builder)
			}
			if ts.msgEmitted == nil {
				ts.msgEmitted = make(map[string]bool)
			}
			sb, ok := ts.msgBuffers[msgID]
			if !ok {
				sb = &strings.Builder{}
				ts.msgBuffers[msgID] = sb
			}
			sb.WriteString(ev.Delta)
			if !ts.msgEmitted[msgID] {
				if adapter.IsDegenerateToolFiller(sb.String()) {
					shouldEmit = false
				} else {
					ts.msgEmitted[msgID] = true
					emitDelta = sb.String()
				}
			}
			h.mu.Unlock()
		}
		if shouldEmit {
			h.emit(context.Background(), protocol.EventMessageDelta, turnID, protocol.MessageDeltaPayload{
				MessageID: msgID,
				Role:      protocol.RoleAssistant,
				Delta:     emitDelta,
			})
		}

	case "text_end":
		if ev.Content == "" {
			return
		}
		emitDelta := ev.Content
		shouldEmit := true
		if ts != nil {
			h.mu.Lock()
			if ts.msgBuffers == nil {
				ts.msgBuffers = make(map[string]*strings.Builder)
			}
			if ts.msgEmitted == nil {
				ts.msgEmitted = make(map[string]bool)
			}
			if ts.msgEmitted[msgID] {
				shouldEmit = false
			} else {
				sb, ok := ts.msgBuffers[msgID]
				if !ok {
					sb = &strings.Builder{}
					ts.msgBuffers[msgID] = sb
				}
				if sb.Len() == 0 {
					sb.WriteString(ev.Content)
				}
				full := sb.String()
				if adapter.IsDegenerateToolFiller(full) {
					shouldEmit = false
				} else {
					ts.msgEmitted[msgID] = true
					emitDelta = full
				}
			}
			h.mu.Unlock()
		} else if adapter.IsDegenerateToolFiller(ev.Content) {
			shouldEmit = false
		}
		if shouldEmit {
			h.emit(context.Background(), protocol.EventMessageDelta, turnID, protocol.MessageDeltaPayload{
				MessageID: msgID,
				Role:      protocol.RoleAssistant,
				Delta:     emitDelta,
			})
		}

	case "thinking_delta":
		thoughtID := fmt.Sprintf("%s-th-%d", msgID, ev.ContentIndex)
		if ts != nil {
			h.mu.Lock()
			if _, exists := ts.thoughtStarts[thoughtID]; !exists {
				ts.thoughtStarts[thoughtID] = time.Now()
			}
			h.mu.Unlock()
		}
		h.emit(context.Background(), protocol.EventThoughtDelta, turnID, protocol.ThoughtDeltaPayload{
			ThoughtID: thoughtID,
			Delta:     ev.Delta,
		})

	case "thinking_end":
		thoughtID := fmt.Sprintf("%s-th-%d", msgID, ev.ContentIndex)
		var durMs int64
		if ts != nil {
			h.mu.Lock()
			if started, exists := ts.thoughtStarts[thoughtID]; exists {
				durMs = max(int64(0), time.Since(started).Milliseconds())
				delete(ts.thoughtStarts, thoughtID)
			}
			h.mu.Unlock()
		}
		h.emit(context.Background(), protocol.EventThoughtDelta, turnID, protocol.ThoughtDeltaPayload{
			ThoughtID:  thoughtID,
			DurationMs: durMs,
			Completed:  true,
		})
	}
}

func (h *sessionHandle) onMessageEnd(f messageEndFrame) {
	role := strings.ToLower(strings.TrimSpace(f.Message.Role))
	if role != "" && role != "assistant" {
		return
	}
	ts, turnID := h.currentOrUnsolicitedTurn()

	msgID := h.resolveMessageID(ts, f.MessageID, true)

	var contentBuilder strings.Builder
	for _, c := range f.Message.Content {
		if c.Type == "text" {
			contentBuilder.WriteString(c.Text)
		}
	}
	content := contentBuilder.String()
	if content == "" && f.Message.Text != "" {
		content = f.Message.Text
	}

	wasEmitted := false
	if ts != nil {
		h.mu.Lock()
		if content == "" {
			if sb, ok := ts.msgBuffers[msgID]; ok {
				content = sb.String()
			}
		}
		wasEmitted = ts.msgEmitted[msgID]
		delete(ts.msgBuffers, msgID)
		delete(ts.msgEmitted, msgID)

		if f.Message.StopReason != "" {
			ts.lastStopReason = f.Message.StopReason
		}
		if msgModel := f.Message.canonicalModel(); msgModel != "" {
			ts.model = msgModel
		}
		if f.Message.Usage != nil {
			if u, present := f.Message.Usage.toTokenUsage(); present {
				ts.usage.InputTokens += u.InputTokens
				ts.usage.OutputTokens += u.OutputTokens
				ts.usage.ReasoningTokens += u.ReasoningTokens
				ts.usage.CachedTokens += u.CachedTokens
				ts.usage.CacheWriteTokens += u.CacheWriteTokens
				ts.usage.CostUSD += u.CostUSD
				if u.CostUSD > 0 {
					ts.usage.CostSource = protocol.UsageCostSourceReported
				}
				if stepCtx := protocol.EffectiveTotalTokens(protocol.HarnessOMP, u); stepCtx > 0 {
					ts.lastMsgContextToks = stepCtx
				}
				ts.hasUsage = true
			}
		}
		h.mu.Unlock()
	}

	suppressFiller := !wasEmitted && (strings.TrimSpace(content) == "" ||
		(ompMessageHasToolUse(f.Message) && adapter.IsDegenerateToolFiller(content)))
	if content != "" && !suppressFiller {
		h.emit(context.Background(), protocol.EventMessageCompleted, turnID, protocol.MessageCompletedPayload{
			MessageID: msgID,
			Role:      protocol.RoleAssistant,
			Content:   content,
		})
	} else if errMsg := strings.TrimSpace(f.Message.ErrorMessage); errMsg != "" || strings.EqualFold(strings.TrimSpace(f.Message.StopReason), "error") {
		if errMsg == "" {
			errMsg = "assistant turn failed"
		}
		h.emit(context.Background(), protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
			Error:       *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, errMsg, nil),
			Recoverable: true,
		})
	}
}

func ompMessageHasToolUse(m ompMessage) bool {
	switch strings.ToLower(strings.TrimSpace(m.StopReason)) {
	case "tooluse", "tool_use", "tool_calls", "toolcall", "function_call":
		return true
	}
	for _, c := range m.Content {
		switch strings.ToLower(strings.TrimSpace(c.Type)) {
		case "toolcall", "tool_call", "tool_use":
			return true
		}
	}
	return false
}

func (h *sessionHandle) onToolExecutionStart(f toolExecutionStartFrame) {
	ts, turnID := h.currentOrUnsolicitedTurn()
	locs, filePaths, cmd, cwd := extractToolArgsMeta(f.Args)

	var inputRaw json.RawMessage
	if len(bytes.TrimSpace(f.Args)) > 0 {
		inputRaw = append(json.RawMessage(nil), f.Args...)
	}

	tc := &activeToolCall{
		toolCallID: f.ToolCallID,
		toolName:   f.ToolName,
		intent:     f.Intent,
		argsRaw:    inputRaw,
		locations:  locs,
		filePaths:  filePaths,
		command:    cmd,
		cwd:        cwd,
	}

	if ts != nil {
		h.mu.Lock()
		ts.activeTools = append(ts.activeTools, tc)
		h.mu.Unlock()
	}

	h.emit(context.Background(), protocol.EventToolCallStarted, turnID, protocol.ToolCallPayload{
		ToolCallID: f.ToolCallID,
		Name:       f.ToolName,
		Kind:       classifyToolCallKind(f.ToolName),
		Input:      adapter.BoundToolInputJSON(inputRaw, adapter.MaxEmittedToolInputBytes),
		Locations:  locs,
		Status:     "running",
	})

	title := strings.TrimSpace(f.Intent)
	if title == "" {
		title = f.ToolName
	}
	h.emit(context.Background(), protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
		EntryID:   f.ToolCallID,
		Kind:      classifyWorkLogKind(f.ToolName),
		Title:     title,
		FilePaths: filePaths,
		Status:    "running",
	})
}

func (h *sessionHandle) onToolExecutionUpdate(f toolExecutionUpdateFrame) {
	ts, turnID := h.currentOrUnsolicitedTurn()
	text := f.PartialResult.extractText()
	delta := text

	if ts != nil {
		h.mu.Lock()
		for _, tc := range ts.activeTools {
			if tc.toolCallID == f.ToolCallID {
				if tc.partialText != "" && strings.HasPrefix(text, tc.partialText) {
					delta = text[len(tc.partialText):]
				}
				tc.partialText = text
				delta = adapter.BoundToolOutputDelta(&tc.emittedOutputBytes, delta, adapter.MaxEmittedToolOutputBytes)
				break
			}
		}
		h.mu.Unlock()
	} else {
		var zero int
		delta = adapter.BoundToolOutputDelta(&zero, delta, adapter.MaxEmittedToolOutputBytes)
	}

	if delta == "" {
		return
	}
	h.emit(context.Background(), protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
		ToolCallID:  f.ToolCallID,
		Status:      "running",
		OutputDelta: delta,
	})
}

func (h *sessionHandle) onToolStreamUpdate(f toolStreamUpdateFrame) {
	ts, turnID := h.currentOrUnsolicitedTurn()
	delta := f.Delta
	if delta == "" {
		delta = f.Text
	}
	if delta == "" {
		delta = f.Output
	}
	if delta == "" && f.PartialResult != nil {
		delta = f.PartialResult.extractText()
	}

	if ts != nil {
		h.mu.Lock()
		found := false
		for _, tc := range ts.activeTools {
			if tc.toolCallID == f.ToolCallID {
				delta = adapter.BoundToolOutputDelta(&tc.emittedOutputBytes, delta, adapter.MaxEmittedToolOutputBytes)
				found = true
				break
			}
		}
		h.mu.Unlock()
		if !found {
			var zero int
			delta = adapter.BoundToolOutputDelta(&zero, delta, adapter.MaxEmittedToolOutputBytes)
		}
	} else {
		var zero int
		delta = adapter.BoundToolOutputDelta(&zero, delta, adapter.MaxEmittedToolOutputBytes)
	}
	if delta == "" {
		return
	}

	h.emit(context.Background(), protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
		ToolCallID:  f.ToolCallID,
		Status:      "running",
		OutputDelta: delta,
	})
}

func (h *sessionHandle) onToolExecutionEnd(f toolExecutionEndFrame) {
	ts, turnID := h.currentOrUnsolicitedTurn()

	var matched *activeToolCall
	if ts != nil {
		h.mu.Lock()
		for i, tc := range ts.activeTools {
			if tc.toolCallID == f.ToolCallID {
				matched = tc
				ts.activeTools = append(ts.activeTools[:i], ts.activeTools[i+1:]...)
				break
			}
		}
		h.mu.Unlock()
	}

	toolName := f.ToolName
	var title string
	var locs []protocol.FileLocation
	var filePaths []string
	var argsRaw json.RawMessage = f.Args

	if matched != nil {
		if toolName == "" {
			toolName = matched.toolName
		}
		title = strings.TrimSpace(matched.intent)
		locs = matched.locations
		filePaths = matched.filePaths
		if len(argsRaw) == 0 {
			argsRaw = matched.argsRaw
		}
	}
	if title == "" {
		title = toolName
	}

	fullText := f.Result.extractText()
	outputDelta := fullText
	if matched != nil {
		if matched.partialText != "" && strings.HasPrefix(fullText, matched.partialText) {
			outputDelta = fullText[len(matched.partialText):]
		}
		outputDelta = adapter.BoundToolOutputDelta(&matched.emittedOutputBytes, outputDelta, adapter.MaxEmittedToolOutputBytes)
	} else {
		var zero int
		outputDelta = adapter.BoundToolOutputDelta(&zero, outputDelta, adapter.MaxEmittedToolOutputBytes)
	}

	var details toolResultDetails
	if len(f.Result.Details) > 0 {
		_ = json.Unmarshal(f.Result.Details, &details)
	}

	var diffPayload *protocol.DiffUpdatedPayload
	additions := details.Additions
	deletions := details.Deletions
	if strings.TrimSpace(details.Diff) != "" {
		fallbackPath := ""
		if len(filePaths) > 0 {
			fallbackPath = filePaths[0]
		}
		parsed := parseDiffUpdated("", details.Diff, fallbackPath)
		diffPayload = &parsed
		if additions == 0 && deletions == 0 {
			additions = parsed.TotalAdditions
			deletions = parsed.TotalDeletions
		}
	}

	status := "done"
	if f.IsError {
		status = "failed"
	}

	h.emit(context.Background(), protocol.EventToolCallUpdated, turnID, protocol.ToolCallUpdatePayload{
		ToolCallID:  f.ToolCallID,
		Status:      status,
		OutputDelta: outputDelta,
		Locations:   locs,
		Additions:   additions,
		Deletions:   deletions,
	})

	h.emit(context.Background(), protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
		EntryID:   f.ToolCallID,
		Kind:      classifyWorkLogKind(toolName),
		Title:     title,
		FilePaths: filePaths,
		Additions: additions,
		Deletions: deletions,
		Status:    status,
	})

	if strings.EqualFold(strings.TrimSpace(toolName), "todo_write") {
		if steps, ok := extractPlanSteps(f.Result.Details, argsRaw); ok {
			h.emit(context.Background(), protocol.EventPlanUpdated, turnID, protocol.PlanUpdatedPayload{
				Steps: steps,
			})
		}
	}

	if diffPayload != nil {
		h.emit(context.Background(), protocol.EventDiffUpdated, turnID, *diffPayload)
	}
}

func (h *sessionHandle) onSubagentLifecycle(f subagentLifecycleFrame) {
	_, turnID := h.currentOrUnsolicitedTurn()
	id := f.SubagentID
	if id == "" {
		id = f.ID
	}
	if id == "" {
		id = h.nextID("subagent")
	}
	title := f.Title
	if title == "" {
		title = f.Task
	}
	if title == "" {
		title = "subagent"
	}
	status := "running"
	switch strings.ToLower(strings.TrimSpace(f.Status)) {
	case "completed", "done", "finished":
		status = "done"
	case "failed", "error", "aborted", "cancelled":
		status = "failed"
	}
	if f.IsError {
		status = "failed"
	}
	h.emit(context.Background(), protocol.EventWorkLogEntry, turnID, protocol.WorkLogPayload{
		EntryID: id,
		Kind:    "subagent",
		Title:   title,
		Summary: f.Summary,
		Status:  status,
	})
}

func (h *sessionHandle) onPromptResult(f promptResultFrame) {
	h.mu.Lock()
	ts := h.activeTurn
	if ts != nil && f.SessionSettled != nil && !*f.SessionSettled && !ts.settledBeforeResult {
		fCopy := f
		ts.deferredResult = &fCopy
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()

	h.completeTurn(f)
}

func (h *sessionHandle) onAgentEnd(f agentEndFrame) {
	if f.WillContinue {
		return
	}
	h.completeUnsolicitedTurn()
}

func (h *sessionHandle) onSessionSettled() {
	h.mu.Lock()
	var deferred *promptResultFrame
	completeUnsolicited := false
	if h.activeTurn != nil {
		if h.activeTurn.deferredResult != nil {
			deferred = h.activeTurn.deferredResult
			h.activeTurn.deferredResult = nil
		} else {
			h.activeTurn.settledBeforeResult = true
		}
	} else if h.unsolicitedTurn != nil {
		completeUnsolicited = true
	}
	h.mu.Unlock()

	if deferred != nil {
		h.completeTurn(*deferred)
		return
	}
	if completeUnsolicited {
		h.completeUnsolicitedTurn()
	}
}

func (h *sessionHandle) resolveTurnCompletionLocked(ts *activeTurnState) (durMs int64, resolvedModel string, usagePtr *protocol.TokenUsage, lastStop string) {
	resolvedModel = strings.TrimSpace(h.model)
	if ts == nil {
		return 0, resolvedModel, nil, ""
	}
	durMs = max(int64(0), time.Since(ts.startedAt).Milliseconds())
	lastStop = ts.lastStopReason
	if m := strings.TrimSpace(ts.model); m != "" {
		resolvedModel = m
	}
	if ts.hasUsage {
		uCopy := ts.usage
		if ts.lastMsgContextToks > 0 {
			uCopy.ContextTokens = ts.lastMsgContextToks
		}
		if resolvedModel != "" {
			for _, dm := range h.discoveredModels {
				if dm.ContextWindow > 0 && strings.EqualFold(strings.TrimSpace(dm.ID), resolvedModel) {
					uCopy.ContextWindow = dm.ContextWindow
					break
				}
			}
		}
		usagePtr = &uCopy
	}
	return durMs, resolvedModel, usagePtr, lastStop
}

func (h *sessionHandle) completeUnsolicitedTurn() {
	h.mu.Lock()
	if h.activeTurn != nil || h.unsolicitedTurn == nil {
		h.mu.Unlock()
		return
	}
	ts := h.unsolicitedTurn
	h.unsolicitedTurn = nil
	if !h.closed && len(h.pendingApprovals) == 0 {
		h.status = protocol.SessionIdle
	}
	durMs, resolvedModel, usagePtr, lastStop := h.resolveTurnCompletionLocked(ts)
	h.mu.Unlock()

	stopReason := "end_turn"
	if lastStop == "length" {
		stopReason = "max_tokens"
	} else if strings.EqualFold(lastStop, "error") {
		stopReason = "error"
	}

	h.emit(context.Background(), protocol.EventTurnCompleted, ts.turnID, protocol.TurnCompletedPayload{
		TurnID:     ts.turnID,
		StopReason: stopReason,
		DurationMs: durMs,
		Harness:    protocol.HarnessOMP,
		Model:      resolvedModel,
		Usage:      usagePtr,
	})
}

func (h *sessionHandle) completeTurn(f promptResultFrame) {
	h.mu.Lock()
	ts := h.activeTurn
	h.activeTurn = nil
	if !h.closed {
		h.status = protocol.SessionIdle
	}

	turnID := f.ID
	if ts != nil {
		turnID = ts.turnID
	}
	durMs, resolvedModel, usagePtr, lastStop := h.resolveTurnCompletionLocked(ts)
	h.mu.Unlock()

	if ts != nil {
		ts.startedOnce.Do(func() {
			h.emit(context.Background(), protocol.EventTurnStarted, ts.turnID, protocol.TurnStartedPayload{
				TurnID:      ts.turnID,
				Prompt:      ts.prompt,
				Attachments: ts.attachments,
			})
		})
	}

	status := strings.ToLower(strings.TrimSpace(f.Status))
	stopReason := "end_turn"
	switch status {
	case "completed", "":
		if lastStop == "length" {
			stopReason = "max_tokens"
		} else {
			stopReason = "end_turn"
		}
	case "aborted", "cancelled", "canceled":
		stopReason = "cancelled"
	case "error", "failed":
		stopReason = "error"
	}

	if stopReason == "error" {
		errMsg := "omp turn ended with error"
		args := map[string]any{}
		if f.Error != nil {
			if f.Error.Message != "" {
				errMsg = f.Error.Message
			}
			if f.Error.Category != "" {
				args["category"] = f.Error.Category
			}
			args["transient"] = f.Error.Transient
		}
		if len(args) == 0 {
			args = nil
		}
		h.emit(context.Background(), protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
			Error:       *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, errMsg, args),
			Recoverable: true,
		})
	}

	h.emit(context.Background(), protocol.EventTurnCompleted, turnID, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: stopReason,
		DurationMs: durMs,
		Harness:    protocol.HarnessOMP,
		Model:      resolvedModel,
		Usage:      usagePtr,
	})
}

// --- Section 4.6 Bidirectional `extension_ui_request` Dispatcher ---

func (h *sessionHandle) onExtensionUIRequest(p *ompProc, f extensionUIRequestFrame) {
	switch f.Method {
	case "cancel":
		// Server-initiated dialog cancellation: cancel in-flight ApprovalGate wait for targetId
		// and NEVER send an extension_ui_response!
		targetID := strings.TrimSpace(f.TargetID)
		if targetID == "" {
			return
		}
		h.mu.Lock()
		pa, ok := h.pendingApprovals[targetID]
		if ok {
			delete(h.pendingApprovals, targetID)
		}
		if len(h.pendingApprovals) == 0 && (h.activeTurn != nil || h.unsolicitedTurn != nil) && h.status == protocol.SessionWaitingApproval {
			h.status = protocol.SessionRunning
		}
		h.mu.Unlock()

		if ok {
			pa.cancelledByServer.Store(true)
			pa.cancel()
			pa.resolveOnce.Do(func() {
				h.emit(context.Background(), protocol.EventApprovalResolved, pa.turnID, protocol.ApprovalResolution{
					ApprovalID: pa.approvalID,
					SessionID:  h.cfg.SessionID,
					Decision:   protocol.DecisionDeny,
					ResolvedAt: time.Now().UTC(),
				})
			})
		}

	case "setTitle":
		newTitle := strings.TrimSpace(f.Title)
		if newTitle == "" {
			newTitle = strings.TrimSpace(f.Value)
		}
		if newTitle == "" {
			newTitle = strings.TrimSpace(f.Message)
		}
		if newTitle != "" {
			h.mu.Lock()
			h.title = newTitle
			h.mu.Unlock()
			h.emit(context.Background(), protocol.EventSessionUpdated, "", h.sessionSnapshot())
		}

	case "notify", "setStatus", "setWidget", "set_editor_text":
		// Fire-and-forget informational UI frames; no response sent.
		return

	case "form":
		// Headless unstructured `form` without options/message cancels immediately so turns never hang.
		if len(bytes.TrimSpace(f.Questions)) == 0 && len(f.Options) == 0 && strings.TrimSpace(f.Message) == "" {
			cancelled := true
			_ = p.writeFrame(extensionUIResponseFrame{
				Type:      "extension_ui_response",
				ID:        f.ID,
				Cancelled: &cancelled,
			})
			return
		}
		fallthrough

	case "input", "editor", "ask":
		if h.cfg.Approvals == nil {
			cancelled := true
			_ = p.writeFrame(extensionUIResponseFrame{
				Type:      "extension_ui_response",
				ID:        f.ID,
				Cancelled: &cancelled,
			})
			return
		}
		_, turnID := h.currentOrUnsolicitedTurn()
		questionReq := buildOMPQuestionPrompt(f, h.cfg.SessionID, turnID)
		reqCtx, cancel := context.WithCancel(context.Background())
		pa := &pendingApproval{
			approvalID: f.ID,
			turnID:     turnID,
			method:     f.Method,
			options:    append([]string(nil), f.Options...),
			isQuestion: true,
			cancel:     cancel,
		}
		h.mu.Lock()
		if h.closed || p.closing.Load() {
			h.mu.Unlock()
			cancel()
			return
		}
		h.pendingApprovals[f.ID] = pa
		h.status = protocol.SessionWaitingApproval
		h.mu.Unlock()

		p.approvalWG.Add(1)
		go func() {
			defer p.approvalWG.Done()
			h.runApprovalDialog(reqCtx, p, pa, questionReq)
		}()

	case "select", "confirm":
		ts, turnID := h.currentOrUnsolicitedTurn()

		// Non-approval `select` dialogs are interactive user questions.
		if f.Method == "select" && !isOMPApprovalSelectPrompt(f) {
			if h.cfg.Approvals == nil {
				cancelled := true
				_ = p.writeFrame(extensionUIResponseFrame{
					Type:      "extension_ui_response",
					ID:        f.ID,
					Cancelled: &cancelled,
				})
				return
			}
			questionReq := buildOMPQuestionPrompt(f, h.cfg.SessionID, turnID)
			reqCtx, cancel := context.WithCancel(context.Background())
			pa := &pendingApproval{
				approvalID: f.ID,
				turnID:     turnID,
				method:     f.Method,
				options:    append([]string(nil), f.Options...),
				isQuestion: true,
				cancel:     cancel,
			}
			h.mu.Lock()
			if h.closed || p.closing.Load() {
				h.mu.Unlock()
				cancel()
				return
			}
			h.pendingApprovals[f.ID] = pa
			h.status = protocol.SessionWaitingApproval
			h.mu.Unlock()

			p.approvalWG.Add(1)
			go func() {
				defer p.approvalWG.Done()
				h.runApprovalDialog(reqCtx, p, pa, questionReq)
			}()
			return
		}

		h.mu.Lock()
		mode := h.accessMode
		var toolsSnapshot []*activeToolCall
		if ts != nil && len(ts.activeTools) > 0 {
			toolsSnapshot = make([]*activeToolCall, len(ts.activeTools))
			copy(toolsSnapshot, ts.activeTools)
		}
		h.mu.Unlock()

		approvalReq := parseApprovalPrompt(f, toolsSnapshot, h.cfg.SessionID, turnID, h.cfg.WorktreePath)

		// Apply in-adapter AccessMode policy before consulting ApprovalGate.
		if autoDecision, autoHandled := h.evaluateAccessPolicy(mode, approvalReq); autoHandled {
			uiResp := buildApprovalUIResponse(f.ID, f.Method, f.Options, autoDecision)
			_ = p.writeFrame(uiResp)
			return
		}

		if h.cfg.Approvals == nil {
			uiResp := buildApprovalUIResponse(f.ID, f.Method, f.Options, protocol.DecisionDeny)
			_ = p.writeFrame(uiResp)
			return
		}

		reqCtx, cancel := context.WithCancel(context.Background())
		pa := &pendingApproval{
			approvalID: f.ID,
			turnID:     turnID,
			method:     f.Method,
			options:    append([]string(nil), f.Options...),
			cancel:     cancel,
		}

		// Register in pendingApprovals synchronously BEFORE launching goroutine so an immediate
		// subsequent `method: "cancel"` frame on stdout can never miss it!
		h.mu.Lock()
		if h.closed || p.closing.Load() {
			h.mu.Unlock()
			cancel()
			return
		}
		h.pendingApprovals[f.ID] = pa
		h.status = protocol.SessionWaitingApproval
		h.mu.Unlock()

		p.approvalWG.Add(1)
		go func() {
			defer p.approvalWG.Done()
			h.runApprovalDialog(reqCtx, p, pa, approvalReq)
		}()
	}
}

func (h *sessionHandle) evaluateAccessPolicy(mode protocol.AccessMode, req protocol.ApprovalRequest) (protocol.ApprovalDecision, bool) {
	switch mode {
	case protocol.AccessFullAuto:
		return protocol.DecisionApproveOnce, true
	case protocol.AccessAutoEdit:
		if req.Kind == protocol.ApprovalFileEdit &&
			protocol.ClassifyApprovalBoundary(req, h.cfg.WorktreePath) == protocol.BoundaryWorkspaceWrite {
			paths := req.FilePaths
			if len(paths) == 0 && strings.TrimSpace(req.FilePath) != "" {
				paths = []string{req.FilePath}
			}
			allInside := len(paths) > 0
			for _, p := range paths {
				if !isPathWithinWorktree(h.cfg.WorktreePath, p) {
					allInside = false
					break
				}
			}
			if allInside {
				return protocol.DecisionApproveOnce, true
			}
		}
		return "", false
	case protocol.AccessPlan:
		if req.Kind == protocol.ApprovalFileEdit ||
			req.Kind == protocol.ApprovalCommand ||
			req.Kind == protocol.ApprovalExternalMCP {
			return protocol.DecisionDeny, true
		}
		return "", false
	default:
		return "", false
	}
}

func (h *sessionHandle) runApprovalDialog(
	reqCtx context.Context,
	p *ompProc,
	pa *pendingApproval,
	approvalReq protocol.ApprovalRequest,
) {
	defer pa.cancel()

	h.emit(context.Background(), protocol.EventApprovalRequested, pa.turnID, approvalReq)

	res, err := h.cfg.Approvals.RequestApproval(reqCtx, approvalReq)

	h.mu.Lock()
	delete(h.pendingApprovals, pa.approvalID)
	if len(h.pendingApprovals) == 0 && (h.activeTurn != nil || h.unsolicitedTurn != nil) && h.status == protocol.SessionWaitingApproval {
		h.status = protocol.SessionRunning
	}
	h.mu.Unlock()

	if pa.cancelledByServer.Load() {
		// Server sent `method: "cancel"` — NEVER send extension_ui_response!
		pa.resolveOnce.Do(func() {
			h.emit(context.Background(), protocol.EventApprovalResolved, pa.turnID, protocol.ApprovalResolution{
				ApprovalID: pa.approvalID,
				SessionID:  h.cfg.SessionID,
				Decision:   protocol.DecisionDeny,
				ResolvedAt: time.Now().UTC(),
			})
		})
		return
	}

	if err != nil {
		cancelled := true
		_ = p.writeFrame(extensionUIResponseFrame{
			Type:      "extension_ui_response",
			ID:        pa.approvalID,
			Cancelled: &cancelled,
		})
		pa.resolveOnce.Do(func() {
			h.emit(context.Background(), protocol.EventApprovalResolved, pa.turnID, protocol.ApprovalResolution{
				ApprovalID: pa.approvalID,
				SessionID:  h.cfg.SessionID,
				Decision:   protocol.DecisionDeny,
				ResolvedAt: time.Now().UTC(),
			})
		})
		return
	}

	decision := res.Decision
	if pa.isQuestion {
		if decision != protocol.DecisionAnswer && decision != protocol.DecisionDeny {
			decision = protocol.DecisionDeny
		}
	} else if decision != protocol.DecisionApproveOnce &&
		decision != protocol.DecisionApproveSession &&
		decision != protocol.DecisionDeny {
		decision = protocol.DecisionDeny
	}

	resolvedAt := res.ResolvedAt
	if resolvedAt.IsZero() {
		resolvedAt = time.Now().UTC()
	}

	// Emit EventApprovalResolved right before dispatching extension_ui_response to guarantee
	// causal ordering before OMP emits subsequent tool_execution_update / prompt_result frames.
	pa.resolveOnce.Do(func() {
		h.emit(context.Background(), protocol.EventApprovalResolved, pa.turnID, protocol.ApprovalResolution{
			ApprovalID: pa.approvalID,
			SessionID:  h.cfg.SessionID,
			Decision:   decision,
			Note:       res.Note,
			Answers:    res.Answers,
			ResolvedAt: resolvedAt,
		})
	})

	var uiResp extensionUIResponseFrame
	if pa.isQuestion {
		uiResp = buildOMPQuestionUIResponse(pa.approvalID, pa.method, pa.options, protocol.ApprovalResolution{
			Decision: decision,
			Answers:  res.Answers,
		})
	} else {
		uiResp = buildApprovalUIResponse(pa.approvalID, pa.method, pa.options, decision)
	}
	_ = p.writeFrame(uiResp)
}

func (h *sessionHandle) emitProtocolError(err error, recoverable bool) {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		rpcErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
	}
	h.mu.Lock()
	var turnID string
	if h.activeTurn != nil {
		turnID = h.activeTurn.turnID
	} else if h.unsolicitedTurn != nil {
		turnID = h.unsolicitedTurn.turnID
	}
	h.mu.Unlock()

	h.emit(context.Background(), protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
		Error:       *rpcErr,
		Recoverable: recoverable,
	})
}

func (h *sessionHandle) handleUnexpectedDisconnect(p *ompProc, eofErr error, hasPendingRPC bool) {
	h.mu.Lock()
	if h.closed || h.activeProc != p {
		h.mu.Unlock()
		return
	}
	ts := h.activeTurn
	h.activeTurn = nil
	if ts == nil && h.unsolicitedTurn != nil {
		ts = h.unsolicitedTurn
	}
	h.unsolicitedTurn = nil
	durMs, resolvedModel, disconnectUsage, _ := h.resolveTurnCompletionLocked(ts)

	var approvals []*pendingApproval
	for id, pa := range h.pendingApprovals {
		approvals = append(approvals, pa)
		delete(h.pendingApprovals, id)
	}

	if ts == nil && len(approvals) == 0 && !hasPendingRPC {
		h.status = protocol.SessionStopped
		h.closed = true
		snap := protocol.Session{
			ID:              h.cfg.SessionID,
			Title:           h.title,
			Harness:         protocol.HarnessOMP,
			Model:           resolvedModel,
			ReasoningEffort: h.reasoningEffort,
			AccessMode:      h.accessMode,
			Status:          protocol.SessionStopped,
			Capabilities:    h.capabilities,
			UpdatedAt:       time.Now().UTC(),
		}
		h.mu.Unlock()
		h.emit(context.Background(), protocol.EventSessionUpdated, "", snap)
		return
	}

	h.status = protocol.SessionError
	h.mu.Unlock()

	for _, pa := range approvals {
		pa.cancel()
	}

	var turnID string
	if ts != nil {
		turnID = ts.turnID
	}

	var rpcErr *protocol.RPCError
	if eofErr != nil && errors.As(eofErr, &rpcErr) && rpcErr != nil {
		if rpcErr.Args == nil {
			rpcErr.Args = map[string]any{}
		}
		if tail := p.proc.StderrTail(4096); tail != "" {
			rpcErr.Args["stderr_tail"] = tail
		}
	} else {
		msg := "omp subprocess exited unexpectedly"
		if eofErr != nil {
			msg = fmt.Sprintf("omp subprocess exited unexpectedly: %v", eofErr)
		}
		args := map[string]any{}
		if tail := p.proc.StderrTail(4096); tail != "" {
			args["stderr_tail"] = tail
		}
		if len(args) == 0 {
			args = nil
		}
		rpcErr = protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, msg, args)
	}

	h.emit(context.Background(), protocol.EventSessionError, turnID, protocol.SessionErrorPayload{
		Error:       *rpcErr,
		Recoverable: false,
	})

	if ts != nil {
		h.emit(context.Background(), protocol.EventTurnCompleted, ts.turnID, protocol.TurnCompletedPayload{
			TurnID:     ts.turnID,
			StopReason: "error",
			DurationMs: durMs,
			Harness:    protocol.HarnessOMP,
			Model:      resolvedModel,
			Usage:      disconnectUsage,
		})
	}
}
