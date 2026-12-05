package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

// -----------------------------------------------------------------------------
// Fork Test Doubles & Helpers
// -----------------------------------------------------------------------------

func assertRPCError(t *testing.T, err error, wantCode int, wantErrCode protocol.ErrorCode) *protocol.RPCError {
	t.Helper()
	rpcErr := assertRPCErrorCode(t, err, wantErrCode)
	if rpcErr.Code != wantCode {
		t.Fatalf("Code = %d, want %d (error_code=%q msg=%q args=%+v)",
			rpcErr.Code, wantCode, rpcErr.ErrorCode, rpcErr.Message, rpcErr.Args)
	}
	return rpcErr
}

func storedResumeToken(t *testing.T, ctx context.Context, st *store.Store, projectID, sessionID string) (string, bool) {
	t.Helper()
	entries, err := st.ListMemories(ctx, projectID, "session")
	if err != nil {
		t.Fatalf("ListMemories: %v", err)
	}
	for _, e := range entries {
		if e.SessionID == sessionID && e.Key == "resume_token" {
			return strings.TrimSpace(e.Content), true
		}
	}
	return "", false
}

func openTestForkStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open(:memory:): %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// forkTestHandle is a controllable SessionHandle + ResumeTokenProvider (does NOT implement SessionForker).
type forkTestHandle struct {
	kind protocol.HarnessKind
	cfg  adapter.SessionConfig

	mu          sync.Mutex
	caps        protocol.Capabilities
	resumeToken string
	holdTurn    bool
	turnRelease map[string]chan struct{}

	sessCtx    context.Context
	sessCancel context.CancelFunc
	wg         sync.WaitGroup
	closeCount atomic.Int32
}

var (
	_ adapter.SessionHandle       = (*forkTestHandle)(nil)
	_ adapter.ResumeTokenProvider = (*forkTestHandle)(nil)
)

func newForkTestHandle(kind protocol.HarnessKind, cfg adapter.SessionConfig, caps protocol.Capabilities, token string) *forkTestHandle {
	sessCtx, cancel := context.WithCancel(context.Background())
	return &forkTestHandle{
		kind:        kind,
		cfg:         cfg,
		caps:        caps,
		resumeToken: token,
		turnRelease: make(map[string]chan struct{}),
		sessCtx:     sessCtx,
		sessCancel:  cancel,
	}
}

func (h *forkTestHandle) Kind() protocol.HarnessKind { return h.kind }

func (h *forkTestHandle) Capabilities() protocol.Capabilities {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.caps
}

func (h *forkTestHandle) SetCapabilities(caps protocol.Capabilities) {
	h.mu.Lock()
	h.caps = caps
	h.mu.Unlock()
}

func (h *forkTestHandle) ResumeToken() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resumeToken
}

func (h *forkTestHandle) SetHoldTurn(hold bool) {
	h.mu.Lock()
	h.holdTurn = hold
	h.mu.Unlock()
}

func (h *forkTestHandle) ReleaseTurn(turnID string) {
	h.mu.Lock()
	ch := h.turnRelease[turnID]
	h.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}

func (h *forkTestHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	hold := h.holdTurn
	rel := make(chan struct{})
	h.turnRelease[req.TurnID] = rel
	h.mu.Unlock()

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		if hold {
			select {
			case <-h.sessCtx.Done():
				return
			case <-rel:
			}
		}
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}()
	return nil
}

func (h *forkTestHandle) SteerTurn(context.Context, adapter.SteerRequest) error    { return nil }
func (h *forkTestHandle) CancelTurn(context.Context, string) error                 { return nil }
func (h *forkTestHandle) SetModel(context.Context, string) error                   { return nil }
func (h *forkTestHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }

func (h *forkTestHandle) Close() error {
	h.closeCount.Add(1)
	h.sessCancel()
	h.wg.Wait()
	return nil
}

// forkStarterTestDriver implements adapter.Driver + adapter.SessionForkStarter.
type forkStarterTestDriver struct {
	kind protocol.HarnessKind

	mu             sync.Mutex
	startCaps      protocol.Capabilities
	startTokenFn   func(cfg adapter.SessionConfig) string
	forkTokenFn    func(cfg adapter.SessionConfig) string
	beforeForkHook func(cfg adapter.SessionConfig)
	forkErr        error
	startCalls     []adapter.SessionConfig
	forkCalls      []adapter.SessionConfig
	startHandles   []*forkTestHandle
	forkHandles    []*forkTestHandle
}

var (
	_ adapter.Driver             = (*forkStarterTestDriver)(nil)
	_ adapter.SessionForkStarter = (*forkStarterTestDriver)(nil)
)

func newForkStarterTestDriver(kind protocol.HarnessKind) *forkStarterTestDriver {
	return &forkStarterTestDriver{
		kind: kind,
		startCaps: protocol.Capabilities{
			CanSteer:            true,
			CanFork:             true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
		startTokenFn: func(cfg adapter.SessionConfig) string {
			if cfg.ResumeToken != "" {
				return cfg.ResumeToken
			}
			return "rtok_parent_" + cfg.SessionID
		},
		forkTokenFn: func(cfg adapter.SessionConfig) string {
			return "rtok_fork_" + cfg.SessionID + "_from_" + cfg.ForkSourceToken
		},
	}
}

func (d *forkStarterTestDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *forkStarterTestDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	d.mu.Lock()
	caps := d.startCaps
	d.mu.Unlock()
	return protocol.HarnessInfo{
		Kind:         d.kind,
		DisplayName:  "ForkStarter " + string(d.kind),
		Available:    true,
		Capabilities: caps,
	}, nil
}

func (d *forkStarterTestDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	caps := d.startCaps
	tok := d.startTokenFn(cfg)
	h := newForkTestHandle(d.kind, cfg, caps, tok)
	d.startCalls = append(d.startCalls, cfg)
	d.startHandles = append(d.startHandles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *forkStarterTestDriver) StartForkedSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateForkConfig(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	hook := d.beforeForkHook
	d.mu.Unlock()
	if hook != nil {
		hook(cfg)
	}
	d.mu.Lock()
	d.forkCalls = append(d.forkCalls, cfg)
	if d.forkErr != nil {
		err := d.forkErr
		d.mu.Unlock()
		return nil, err
	}
	caps := d.startCaps
	tok := d.forkTokenFn(cfg)
	h := newForkTestHandle(d.kind, cfg, caps, tok)
	d.forkHandles = append(d.forkHandles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *forkStarterTestDriver) Snapshot() (startCalls, forkCalls []adapter.SessionConfig, startHandles, forkHandles []*forkTestHandle) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.startCalls), slices.Clone(d.forkCalls), slices.Clone(d.startHandles), slices.Clone(d.forkHandles)
}

// forkerOnlyHandle extends forkTestHandle with adapter.SessionForker.
type forkerOnlyHandle struct {
	*forkTestHandle

	forkMu      sync.Mutex
	forkCwds    []string
	forkTokenFn func(targetCwd string) (string, error)
}

var (
	_ adapter.SessionHandle       = (*forkerOnlyHandle)(nil)
	_ adapter.ResumeTokenProvider = (*forkerOnlyHandle)(nil)
	_ adapter.SessionForker       = (*forkerOnlyHandle)(nil)
)

func (h *forkerOnlyHandle) ForkSession(_ context.Context, targetCwd string) (string, error) {
	h.forkMu.Lock()
	h.forkCwds = append(h.forkCwds, targetCwd)
	fn := h.forkTokenFn
	h.forkMu.Unlock()
	if fn != nil {
		return fn(targetCwd)
	}
	return "rtok_forked_from_" + h.ResumeToken(), nil
}

func (h *forkerOnlyHandle) ForkCwds() []string {
	h.forkMu.Lock()
	defer h.forkMu.Unlock()
	return slices.Clone(h.forkCwds)
}

// forkerOnlyDriver implements adapter.Driver ONLY (deliberately NOT SessionForkStarter).
type forkerOnlyDriver struct {
	kind protocol.HarnessKind

	mu              sync.Mutex
	capsFn          func(callIdx int, cfg adapter.SessionConfig) protocol.Capabilities
	tokenFn         func(callIdx int, cfg adapter.SessionConfig) string
	forkTokenFn     func(parentToken, targetCwd string) (string, error)
	startCalls      []adapter.SessionConfig
	handles         []*forkerOnlyHandle
	nextForkCounter int
}

var _ adapter.Driver = (*forkerOnlyDriver)(nil)

func newForkerOnlyDriver(kind protocol.HarnessKind) *forkerOnlyDriver {
	defaultCaps := protocol.Capabilities{
		CanSteer:            true,
		CanFork:             true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	d := &forkerOnlyDriver{
		kind: kind,
		capsFn: func(int, adapter.SessionConfig) protocol.Capabilities {
			return defaultCaps
		},
		tokenFn: func(_ int, cfg adapter.SessionConfig) string {
			if strings.TrimSpace(cfg.ResumeToken) != "" {
				return strings.TrimSpace(cfg.ResumeToken)
			}
			return "rtok_forker_parent_" + cfg.SessionID
		},
	}
	d.forkTokenFn = func(parentToken, _ string) (string, error) {
		d.mu.Lock()
		d.nextForkCounter++
		seq := d.nextForkCounter
		d.mu.Unlock()
		return fmt.Sprintf("rtok_forker_child_%d_from_%s", seq, parentToken), nil
	}
	return d
}

func (d *forkerOnlyDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *forkerOnlyDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "ForkerOnly " + string(d.kind),
		Available:   true,
		Capabilities: protocol.Capabilities{
			CanFork:   true,
			CanResume: true,
		},
	}, nil
}

func (d *forkerOnlyDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	idx := len(d.startCalls)
	caps := d.capsFn(idx, cfg)
	tok := d.tokenFn(idx, cfg)
	forkFn := d.forkTokenFn
	base := newForkTestHandle(d.kind, cfg, caps, tok)
	h := &forkerOnlyHandle{
		forkTestHandle: base,
		forkTokenFn: func(targetCwd string) (string, error) {
			return forkFn(base.ResumeToken(), targetCwd)
		},
	}
	d.startCalls = append(d.startCalls, cfg)
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *forkerOnlyDriver) Snapshot() ([]adapter.SessionConfig, []*forkerOnlyHandle) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.startCalls), slices.Clone(d.handles)
}

// unsupportedForkDriver implements adapter.Driver ONLY and returns plain forkTestHandle
// (neither SessionForkStarter nor SessionForker), while claiming Capabilities.CanFork=true.
type unsupportedForkDriver struct {
	kind protocol.HarnessKind
}

var _ adapter.Driver = (*unsupportedForkDriver)(nil)

func (d *unsupportedForkDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *unsupportedForkDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:         d.kind,
		DisplayName:  "UnsupportedFork " + string(d.kind),
		Available:    true,
		Capabilities: protocol.Capabilities{CanFork: true, CanResume: true},
	}, nil
}

func (d *unsupportedForkDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	return newForkTestHandle(d.kind, cfg, protocol.Capabilities{CanFork: true, CanResume: true}, "rtok_bare_"+cfg.SessionID), nil
}

// -----------------------------------------------------------------------------
// Native Session Fork Regression Tests
// -----------------------------------------------------------------------------

func TestOrchestratorForkSession_StarterOnline(t *testing.T) {
	ctx := context.Background()
	st := openTestForkStore(t)
	drv := newForkStarterTestDriver(protocol.HarnessCodex)
	orch, _, hub, proj := newTestOrchestratorWithStore(t, st, drv)

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "parent-thread",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5-codex",
		AccessMode: protocol.AccessAutoEdit,
	})
	if err != nil {
		t.Fatalf("CreateSession(parent): %v", err)
	}
	parentTok, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
	if !ok || parentTok == "" {
		t.Fatalf("expected stored parent resume_token, got ok=%v tok=%q", ok, parentTok)
	}

	sub, cancelSub := hub.Subscribe(nil)
	defer cancelSub()

	child, err := orch.ForkSession(ctx, parent.ID, "", "child-online-fork")
	if err != nil {
		t.Fatalf("ForkSession(online): %v", err)
	}

	if child.ParentSessionID != parent.ID {
		t.Fatalf("child.ParentSessionID = %q, want %q", child.ParentSessionID, parent.ID)
	}
	if child.Title != "child-online-fork" {
		t.Fatalf("child.Title = %q, want %q", child.Title, "child-online-fork")
	}
	if child.Harness != parent.Harness || child.Model != parent.Model || child.AccessMode != parent.AccessMode {
		t.Fatalf("child metadata mismatch: child=%+v parent=%+v", child, parent)
	}

	startCalls, forkCalls, startHandles, forkHandles := drv.Snapshot()
	if len(startCalls) != 1 {
		t.Fatalf("expected StartSession called once (parent only), got %d", len(startCalls))
	}
	if len(forkCalls) != 1 || len(forkHandles) != 1 {
		t.Fatalf("expected StartForkedSession called once, got calls=%d handles=%d", len(forkCalls), len(forkHandles))
	}
	if forkCalls[0].ForkSourceToken != parentTok {
		t.Fatalf("ForkSourceToken = %q, want %q", forkCalls[0].ForkSourceToken, parentTok)
	}
	if forkCalls[0].ResumeToken != "" {
		t.Fatalf("ResumeToken must be empty for StartForkedSession, got %q", forkCalls[0].ResumeToken)
	}

	childTok, ok := storedResumeToken(t, ctx, st, proj.ID, child.ID)
	if !ok || childTok == "" || childTok == parentTok {
		t.Fatalf("expected distinct persisted child resume_token, got ok=%v childTok=%q parentTok=%q", ok, childTok, parentTok)
	}
	if childTok != forkHandles[0].ResumeToken() {
		t.Fatalf("stored child resume_token=%q != handle token %q", childTok, forkHandles[0].ResumeToken())
	}

	// Verify parent stored token and live handle token remain untouched.
	parentTokAfter, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
	if !ok || parentTokAfter != parentTok {
		t.Fatalf("parent stored resume_token mutated: got %q, want %q", parentTokAfter, parentTok)
	}
	if startHandles[0].ResumeToken() != parentTok || startHandles[0].closeCount.Load() != 0 {
		t.Fatalf("parent live handle disturbed: tok=%q closeCount=%d", startHandles[0].ResumeToken(), startHandles[0].closeCount.Load())
	}

	// Verify EventSessionCreated emitted over hub and persisted in store.
	select {
	case env := <-sub.Events():
		if env.Type != protocol.EventSessionCreated || env.SessionID != child.ID {
			t.Fatalf("unexpected hub event: type=%q session=%q (want %q/%q)", env.Type, env.SessionID, protocol.EventSessionCreated, child.ID)
		}
		var payloadSess protocol.Session
		if err := json.Unmarshal(env.Payload, &payloadSess); err != nil {
			t.Fatalf("unmarshal EventSessionCreated payload: %v", err)
		}
		if payloadSess.ID != child.ID || payloadSess.ParentSessionID != parent.ID {
			t.Fatalf("EventSessionCreated payload mismatch: %+v", payloadSess)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for EventSessionCreated on EventHub")
	}

	rep, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: child.ID})
	if err != nil {
		t.Fatalf("ReplayEvents(child): %v", err)
	}
	if len(rep.Events) != 1 || rep.Events[0].Type != protocol.EventSessionCreated {
		t.Fatalf("expected single persisted EventSessionCreated for child, got %+v", rep.Events)
	}
}

func TestOrchestratorForkSession_StarterOffline(t *testing.T) {
	ctx := context.Background()
	st := openTestForkStore(t)
	drv := newForkStarterTestDriver(protocol.HarnessCodex)
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "offline-parent",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession(parent): %v", err)
	}
	parentTok, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
	if !ok || parentTok == "" {
		t.Fatalf("expected stored parent resume_token")
	}

	if err := orch.CloseSession(parent.ID); err != nil {
		t.Fatalf("CloseSession(parent): %v", err)
	}
	if live, _, _ := orch.SessionStateForTest(parent.ID); live {
		t.Fatal("expected parent to be offline after CloseSession")
	}

	child, err := orch.ForkSession(ctx, parent.ID, "", "")
	if err != nil {
		t.Fatalf("ForkSession(offline): %v", err)
	}
	if child.ParentSessionID != parent.ID {
		t.Fatalf("child.ParentSessionID = %q, want %q", child.ParentSessionID, parent.ID)
	}
	if child.Title != "offline-parent (fork)" {
		t.Fatalf("default fork title = %q, want %q", child.Title, "offline-parent (fork)")
	}

	startCalls, forkCalls, _, _ := drv.Snapshot()
	if len(startCalls) != 1 {
		t.Fatalf("offline starter fork must not respawn parent; StartSession calls = %d", len(startCalls))
	}
	if live, _, _ := orch.SessionStateForTest(parent.ID); live {
		t.Fatal("expected parent to remain offline after SessionForkStarter fork")
	}
	if len(forkCalls) != 1 || forkCalls[0].ForkSourceToken != parentTok || forkCalls[0].ResumeToken != "" {
		t.Fatalf("unexpected StartForkedSession cfg: %+v (want ForkSourceToken=%q, ResumeToken='')", forkCalls, parentTok)
	}

	childTok, ok := storedResumeToken(t, ctx, st, proj.ID, child.ID)
	if !ok || childTok == "" || childTok == parentTok {
		t.Fatalf("expected distinct persisted child token, got ok=%v childTok=%q parentTok=%q", ok, childTok, parentTok)
	}
	parentTokAfter, _ := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
	if parentTokAfter != parentTok {
		t.Fatalf("parent stored token changed: got %q want %q", parentTokAfter, parentTok)
	}
}

func TestOrchestratorForkSession_TargetWorktreeOverride(t *testing.T) {
	ctx := context.Background()
	st := openTestForkStore(t)
	drv := newForkStarterTestDriver(protocol.HarnessCodex)
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	wtMain := protocol.WorktreeInfo{
		ID:        "wt_main_fork",
		ProjectID: proj.ID,
		Name:      "main",
		Path:      proj.RootPath,
		Branch:    "main",
		IsMain:    true,
	}
	wtFeature := protocol.WorktreeInfo{
		ID:         "wt_feature_fork",
		ProjectID:  proj.ID,
		Name:       "feature",
		Path:       t.TempDir(),
		Branch:     "feat/fork-target",
		BaseBranch: "main",
	}
	if err := st.UpsertWorktree(ctx, wtMain); err != nil {
		t.Fatalf("UpsertWorktree(main): %v", err)
	}
	if err := st.UpsertWorktree(ctx, wtFeature); err != nil {
		t.Fatalf("UpsertWorktree(feature): %v", err)
	}

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wtMain.ID,
		Title:      "main-wt-parent",
		Harness:    protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession(parent): %v", err)
	}

	child, err := orch.ForkSession(ctx, parent.ID, wtFeature.ID, "feature-wt-child")
	if err != nil {
		t.Fatalf("ForkSession(worktree override): %v", err)
	}
	if child.WorktreeID != wtFeature.ID {
		t.Fatalf("child.WorktreeID = %q, want %q", child.WorktreeID, wtFeature.ID)
	}

	_, forkCalls, _, _ := drv.Snapshot()
	if len(forkCalls) != 1 || forkCalls[0].WorktreePath != wtFeature.Path {
		t.Fatalf("StartForkedSession WorktreePath = %+v, want %q", forkCalls, wtFeature.Path)
	}

	storedChild, err := st.GetSession(ctx, child.ID)
	if err != nil {
		t.Fatalf("GetSession(child): %v", err)
	}
	if storedChild.WorktreeID != wtFeature.ID {
		t.Fatalf("stored child WorktreeID = %q, want %q", storedChild.WorktreeID, wtFeature.ID)
	}
	storedParent, err := st.GetSession(ctx, parent.ID)
	if err != nil {
		t.Fatalf("GetSession(parent): %v", err)
	}
	if storedParent.WorktreeID != wtMain.ID {
		t.Fatalf("parent WorktreeID mutated to %q, want %q", storedParent.WorktreeID, wtMain.ID)
	}
}

func TestOrchestratorForkSession_ActiveTurnConflict(t *testing.T) {
	ctx := context.Background()
	st := openTestForkStore(t)
	drv := newForkStarterTestDriver(protocol.HarnessCodex)
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "busy-parent",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession(parent): %v", err)
	}
	_, _, startHandles, _ := drv.Snapshot()
	parentHandle := startHandles[0]
	parentHandle.SetHoldTurn(true)

	turnID, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: parent.ID,
		Prompt:    "long running turn",
	}, "cmsg-busy-fork")
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	defer func() {
		parentHandle.ReleaseTurn(turnID)
		waitForCondition(t, 3*time.Second, "held turn completion", func() bool {
			_, hasActive, _ := orch.SessionStateForTest(parent.ID)
			return !hasActive
		})
	}()

	live, hasActive, _ := orch.SessionStateForTest(parent.ID)
	if !live || !hasActive {
		t.Fatalf("expected active turn on parent, got live=%v hasActive=%v", live, hasActive)
	}

	_, err = orch.ForkSession(ctx, parent.ID, "", "should-fail-busy")
	rpcErr := assertRPCError(t, err, protocol.CodeConflict, protocol.ErrSessionBusy)
	if gotTurn, _ := rpcErr.Args["turn_id"].(string); gotTurn != turnID {
		t.Fatalf("RPCError turn_id = %q, want %q", gotTurn, turnID)
	}

	_, forkCalls, _, _ := drv.Snapshot()
	if len(forkCalls) != 0 {
		t.Fatalf("expected StartForkedSession not called while busy, got %d", len(forkCalls))
	}
	sessions, err := st.ListSessions(ctx, proj.ID, true)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != parent.ID {
		t.Fatalf("expected zero orphan child rows, got %+v", sessions)
	}
	if orch.LiveSessionCountForTest() != 1 {
		t.Fatalf("expected 1 live session, got %d", orch.LiveSessionCountForTest())
	}
}

func TestOrchestratorForkSession_CapabilityGuards(t *testing.T) {
	t.Run("stored_can_fork_false", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkStarterTestDriver(protocol.HarnessCodex)
		drv.startCaps.CanFork = false
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "no-fork-parent",
			Harness:   protocol.HarnessCodex,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		_, err = orch.ForkSession(ctx, parent.ID, "", "should-fail")
		assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

		// Also verify guard holds when parent is offline.
		if err := orch.CloseSession(parent.ID); err != nil {
			t.Fatalf("CloseSession: %v", err)
		}
		_, err = orch.ForkSession(ctx, parent.ID, "", "should-fail-offline")
		assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

		_, forkCalls, _, _ := drv.Snapshot()
		if len(forkCalls) != 0 {
			t.Fatalf("expected 0 StartForkedSession calls, got %d", len(forkCalls))
		}
		sessions, _ := st.ListSessions(ctx, proj.ID, true)
		if len(sessions) != 1 {
			t.Fatalf("expected 0 orphan child rows, got %d sessions", len(sessions))
		}
	})

	t.Run("live_handle_dynamically_disables_can_fork", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkStarterTestDriver(protocol.HarnessCodex)
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "dynamic-cap-parent",
			Harness:   protocol.HarnessCodex,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if !parent.Capabilities.CanFork {
			t.Fatal("expected stored parent Capabilities.CanFork == true initially")
		}

		// Live handle dynamically flips CanFork to false while stored row still has CanFork == true.
		_, _, startHandles, _ := drv.Snapshot()
		caps := startHandles[0].Capabilities()
		caps.CanFork = false
		startHandles[0].SetCapabilities(caps)

		_, err = orch.ForkSession(ctx, parent.ID, "", "should-fail-dynamic")
		assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

		_, forkCalls, _, _ := drv.Snapshot()
		if len(forkCalls) != 0 {
			t.Fatalf("expected 0 StartForkedSession calls, got %d", len(forkCalls))
		}
		sessions, _ := st.ListSessions(ctx, proj.ID, true)
		if len(sessions) != 1 {
			t.Fatalf("expected 0 orphan child rows, got %d sessions", len(sessions))
		}
	})
}

func TestOrchestratorForkSession_FallbackSessionForker(t *testing.T) {
	t.Run("online_parent_with_worktree_override", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkerOnlyDriver(protocol.HarnessOpenCode)
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		wtMain := protocol.WorktreeInfo{
			ID:        "wt_forker_main",
			ProjectID: proj.ID,
			Name:      "main",
			Path:      proj.RootPath,
			Branch:    "main",
			IsMain:    true,
		}
		wtOther := protocol.WorktreeInfo{
			ID:        "wt_forker_other",
			ProjectID: proj.ID,
			Name:      "other",
			Path:      t.TempDir(),
			Branch:    "feat/forker",
		}
		if err := st.UpsertWorktree(ctx, wtMain); err != nil {
			t.Fatalf("UpsertWorktree(main): %v", err)
		}
		if err := st.UpsertWorktree(ctx, wtOther); err != nil {
			t.Fatalf("UpsertWorktree(other): %v", err)
		}

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID:  proj.ID,
			WorktreeID: wtMain.ID,
			Title:      "forker-online-parent",
			Harness:    protocol.HarnessOpenCode,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		parentTok, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
		if !ok || parentTok == "" {
			t.Fatalf("expected parent resume_token stored")
		}

		child, err := orch.ForkSession(ctx, parent.ID, wtOther.ID, "forker-online-child")
		if err != nil {
			t.Fatalf("ForkSession(forker online): %v", err)
		}
		if child.ParentSessionID != parent.ID || child.WorktreeID != wtOther.ID {
			t.Fatalf("unexpected child session: %+v", child)
		}

		startCalls, handles := drv.Snapshot()
		if len(startCalls) != 2 || len(handles) != 2 {
			t.Fatalf("expected 2 StartSession calls (parent + child), got calls=%d handles=%d", len(startCalls), len(handles))
		}
		forkCwds := handles[0].ForkCwds()
		if len(forkCwds) != 1 || forkCwds[0] != wtOther.Path {
			t.Fatalf("parent ForkSession cwds = %v, want [%q]", forkCwds, wtOther.Path)
		}

		childStartCfg := startCalls[1]
		if childStartCfg.ForkSourceToken != "" {
			t.Fatalf("expected empty ForkSourceToken on SessionForker child start, got %q", childStartCfg.ForkSourceToken)
		}
		if childStartCfg.ResumeToken == "" || childStartCfg.ResumeToken == parentTok {
			t.Fatalf("expected distinct forked ResumeToken on child StartSession, got %q (parent=%q)", childStartCfg.ResumeToken, parentTok)
		}
		if childStartCfg.WorktreePath != wtOther.Path {
			t.Fatalf("child StartSession WorktreePath = %q, want %q", childStartCfg.WorktreePath, wtOther.Path)
		}

		childTok, ok := storedResumeToken(t, ctx, st, proj.ID, child.ID)
		if !ok || childTok != childStartCfg.ResumeToken || childTok == parentTok {
			t.Fatalf("stored child resume_token = %q (ok=%v), want %q (distinct from %q)", childTok, ok, childStartCfg.ResumeToken, parentTok)
		}
		parentTokAfter, _ := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
		if parentTokAfter != parentTok || handles[0].ResumeToken() != parentTok {
			t.Fatalf("parent token mutated: stored=%q handle=%q want=%q", parentTokAfter, handles[0].ResumeToken(), parentTok)
		}
	})

	t.Run("offline_resumable_parent", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkerOnlyDriver(protocol.HarnessOpenCode)
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "forker-offline-parent",
			Harness:   protocol.HarnessOpenCode,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		parentTok, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
		if !ok || parentTok == "" {
			t.Fatalf("expected stored parent resume_token")
		}

		if err := orch.CloseSession(parent.ID); err != nil {
			t.Fatalf("CloseSession: %v", err)
		}
		if live, _, _ := orch.SessionStateForTest(parent.ID); live {
			t.Fatal("expected parent offline before fork")
		}

		child, err := orch.ForkSession(ctx, parent.ID, "", "forker-offline-child")
		if err != nil {
			t.Fatalf("ForkSession(forker offline): %v", err)
		}
		if child.ParentSessionID != parent.ID {
			t.Fatalf("child.ParentSessionID = %q, want %q", child.ParentSessionID, parent.ID)
		}

		startCalls, handles := drv.Snapshot()
		// 0: original parent create, 1: lazy parent resume, 2: child start with forkedToken
		if len(startCalls) != 3 || len(handles) != 3 {
			t.Fatalf("expected 3 StartSession calls (create, lazy resume, child), got %d", len(startCalls))
		}
		if startCalls[1].SessionID != parent.ID || startCalls[1].ResumeToken != parentTok {
			t.Fatalf("lazy resume cfg mismatch: %+v (want SessionID=%q ResumeToken=%q)", startCalls[1], parent.ID, parentTok)
		}
		resumedParentHandle := handles[1]
		if cwds := resumedParentHandle.ForkCwds(); len(cwds) != 1 || cwds[0] != proj.RootPath {
			t.Fatalf("expected ForkSession invoked on resumed parent with %q, got %v", proj.RootPath, cwds)
		}
		if startCalls[2].SessionID != child.ID || startCalls[2].ResumeToken == "" || startCalls[2].ResumeToken == parentTok || startCalls[2].ForkSourceToken != "" {
			t.Fatalf("unexpected child StartSession cfg: %+v (parentTok=%q)", startCalls[2], parentTok)
		}

		childTok, ok := storedResumeToken(t, ctx, st, proj.ID, child.ID)
		if !ok || childTok != startCalls[2].ResumeToken || childTok == parentTok {
			t.Fatalf("stored child token mismatch: got %q (ok=%v), want %q", childTok, ok, startCalls[2].ResumeToken)
		}
		parentTokAfter, _ := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
		if parentTokAfter != parentTok {
			t.Fatalf("parent stored token mutated: got %q want %q", parentTokAfter, parentTok)
		}
	})

	t.Run("offline_resumed_parent_disables_can_fork", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkerOnlyDriver(protocol.HarnessOpenCode)
		drv.capsFn = func(callIdx int, _ adapter.SessionConfig) protocol.Capabilities {
			// Initial creation supports fork + resume, but lazily-resumed handle reports CanFork=false.
			return protocol.Capabilities{
				CanFork:   callIdx == 0,
				CanResume: true,
			}
		}
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "forker-offline-cap-drop",
			Harness:   protocol.HarnessOpenCode,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		if err := orch.CloseSession(parent.ID); err != nil {
			t.Fatalf("CloseSession: %v", err)
		}

		_, err = orch.ForkSession(ctx, parent.ID, "", "should-fail-after-resume")
		assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

		_, handles := drv.Snapshot()
		if len(handles) != 2 {
			t.Fatalf("expected 2 handles (initial + resumed parent), got %d", len(handles))
		}
		if len(handles[1].ForkCwds()) != 0 {
			t.Fatalf("expected ForkSession NOT called when resumed handle has CanFork=false")
		}
		sessions, _ := st.ListSessions(ctx, proj.ID, true)
		if len(sessions) != 1 {
			t.Fatalf("expected zero orphan child rows, got %d sessions", len(sessions))
		}
	})
}

func TestOrchestratorForkSession_MisbehavingDistinctTokenInvariant(t *testing.T) {
	t.Run("starter_returns_identical_token", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkStarterTestDriver(protocol.HarnessCodex)
		drv.forkTokenFn = func(cfg adapter.SessionConfig) string {
			// Buggy driver returns the exact parent token instead of a fresh child token.
			return cfg.ForkSourceToken
		}
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "parent-identical",
			Harness:   protocol.HarnessCodex,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		parentTok, _ := storedResumeToken(t, ctx, st, proj.ID, parent.ID)

		_, err = orch.ForkSession(ctx, parent.ID, "", "bad-identical-fork")
		assertRPCError(t, err, protocol.CodeInternalError, protocol.ErrInternal)

		_, _, startHandles, forkHandles := drv.Snapshot()
		if len(forkHandles) != 1 || forkHandles[0].closeCount.Load() != 1 {
			t.Fatalf("expected rejected child handle closed once, handles=%d", len(forkHandles))
		}
		if orch.LiveSessionCountForTest() != 1 {
			t.Fatalf("expected only parent live, got %d", orch.LiveSessionCountForTest())
		}
		sessions, err := st.ListSessions(ctx, proj.ID, true)
		if err != nil || len(sessions) != 1 || sessions[0].ID != parent.ID {
			t.Fatalf("expected child row rolled back, got %+v (err=%v)", sessions, err)
		}
		mems, err := st.ListMemories(ctx, proj.ID, "session")
		if err != nil || len(mems) != 1 || mems[0].SessionID != parent.ID || mems[0].Content != parentTok {
			t.Fatalf("expected only untouched parent resume_token memory, got %+v (err=%v)", mems, err)
		}
		if startHandles[0].closeCount.Load() != 0 || startHandles[0].ResumeToken() != parentTok {
			t.Fatalf("parent handle disturbed on rollback")
		}
	})

	t.Run("starter_returns_empty_token", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkStarterTestDriver(protocol.HarnessCodex)
		drv.forkTokenFn = func(adapter.SessionConfig) string { return "   " }
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "parent-empty-child-tok",
			Harness:   protocol.HarnessCodex,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		parentTok, _ := storedResumeToken(t, ctx, st, proj.ID, parent.ID)

		_, err = orch.ForkSession(ctx, parent.ID, "", "bad-empty-fork")
		assertRPCError(t, err, protocol.CodeInternalError, protocol.ErrInternal)

		_, _, startHandles, forkHandles := drv.Snapshot()
		if len(forkHandles) != 1 || forkHandles[0].closeCount.Load() != 1 {
			t.Fatalf("expected rejected empty-token child handle closed once, handles=%d", len(forkHandles))
		}
		if orch.LiveSessionCountForTest() != 1 {
			t.Fatalf("expected only parent live, got %d", orch.LiveSessionCountForTest())
		}
		sessions, _ := st.ListSessions(ctx, proj.ID, true)
		if len(sessions) != 1 || sessions[0].ID != parent.ID {
			t.Fatalf("expected child row rolled back, got %+v", sessions)
		}
		parentTokAfter, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
		if !ok || parentTokAfter != parentTok || startHandles[0].closeCount.Load() != 0 {
			t.Fatalf("parent state disturbed on rollback")
		}
	})

	t.Run("forker_returns_identical_or_empty_token", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			fn   func(parentTok, _ string) (string, error)
		}{
			{
				name: "identical",
				fn:   func(parentTok, _ string) (string, error) { return parentTok, nil },
			},
			{
				name: "empty",
				fn:   func(_, _ string) (string, error) { return "", nil },
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := context.Background()
				st := openTestForkStore(t)
				drv := newForkerOnlyDriver(protocol.HarnessOpenCode)
				drv.forkTokenFn = tc.fn
				orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

				parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
					ProjectID: proj.ID,
					Title:     "forker-bad-" + tc.name,
					Harness:   protocol.HarnessOpenCode,
				})
				if err != nil {
					t.Fatalf("CreateSession: %v", err)
				}

				_, err = orch.ForkSession(ctx, parent.ID, "", "should-fail")
				assertRPCError(t, err, protocol.CodeInternalError, protocol.ErrInternal)

				startCalls, _ := drv.Snapshot()
				if len(startCalls) != 1 {
					t.Fatalf("child StartSession must not be invoked on invalid ForkSession token; startCalls=%d", len(startCalls))
				}
				sessions, _ := st.ListSessions(ctx, proj.ID, true)
				if len(sessions) != 1 || sessions[0].ID != parent.ID {
					t.Fatalf("expected zero orphan child rows, got %+v", sessions)
				}
				if orch.LiveSessionCountForTest() != 1 {
					t.Fatalf("expected 1 live session, got %d", orch.LiveSessionCountForTest())
				}
			})
		}
	})

	t.Run("forker_child_start_aliases_parent_token", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)
		drv := newForkerOnlyDriver(protocol.HarnessOpenCode)
		var parentTok string
		drv.tokenFn = func(callIdx int, cfg adapter.SessionConfig) string {
			if callIdx == 0 {
				parentTok = "rtok_parent_alias_check"
				return parentTok
			}
			// Child handle ignores cfg.ResumeToken and returns parent's token!
			return parentTok
		}
		orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

		parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
			ProjectID: proj.ID,
			Title:     "forker-alias-child",
			Harness:   protocol.HarnessOpenCode,
		})
		if err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		_, err = orch.ForkSession(ctx, parent.ID, "", "bad-child-start")
		assertRPCError(t, err, protocol.CodeInternalError, protocol.ErrInternal)

		_, handles := drv.Snapshot()
		if len(handles) != 2 || handles[1].closeCount.Load() != 1 {
			t.Fatalf("expected misbehaving child handle closed once, handles=%d", len(handles))
		}
		if orch.LiveSessionCountForTest() != 1 {
			t.Fatalf("expected only parent live, got %d", orch.LiveSessionCountForTest())
		}
		sessions, _ := st.ListSessions(ctx, proj.ID, true)
		if len(sessions) != 1 || sessions[0].ID != parent.ID {
			t.Fatalf("expected child row rolled back, got %+v", sessions)
		}
	})
}

func TestOrchestratorForkSession_DriverWithoutForkInterfaces(t *testing.T) {
	ctx := context.Background()
	st := openTestForkStore(t)
	drv := &unsupportedForkDriver{kind: protocol.HarnessOMP}
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "bare-driver-parent",
		Harness:   protocol.HarnessOMP,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if !parent.Capabilities.CanFork {
		t.Fatal("expected bare driver session to claim CanFork == true")
	}

	_, err = orch.ForkSession(ctx, parent.ID, "", "unsupported-fork")
	assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

	sessions, err := st.ListSessions(ctx, proj.ID, true)
	if err != nil || len(sessions) != 1 || sessions[0].ID != parent.ID {
		t.Fatalf("expected zero orphan child rows, got %+v (err=%v)", sessions, err)
	}
	if orch.LiveSessionCountForTest() != 1 {
		t.Fatalf("expected 1 live session, got %d", orch.LiveSessionCountForTest())
	}
}

func TestOrchestratorForkSession_MissingParentResumeToken(t *testing.T) {
	ctx := context.Background()
	st := openTestForkStore(t)
	drv := newForkStarterTestDriver(protocol.HarnessCodex)
	drv.startTokenFn = func(adapter.SessionConfig) string {
		// Parent handle emits no resume token -> neither live handle nor SQLite has one.
		return ""
	}
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "no-token-parent",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if tok, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID); ok || tok != "" {
		t.Fatalf("expected no stored parent resume_token, got ok=%v tok=%q", ok, tok)
	}

	// Online parent without resume token.
	_, err = orch.ForkSession(ctx, parent.ID, "", "missing-token-online")
	assertRPCError(t, err, protocol.CodeConflict, protocol.ErrInvalidRequest)

	// Offline parent without resume token.
	if err := orch.CloseSession(parent.ID); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
	_, err = orch.ForkSession(ctx, parent.ID, "", "missing-token-offline")
	assertRPCError(t, err, protocol.CodeConflict, protocol.ErrInvalidRequest)

	_, forkCalls, _, _ := drv.Snapshot()
	if len(forkCalls) != 0 {
		t.Fatalf("expected 0 StartForkedSession calls when parent resume_token is missing, got %d", len(forkCalls))
	}
	sessions, err := st.ListSessions(ctx, proj.ID, true)
	if err != nil || len(sessions) != 1 || sessions[0].ID != parent.ID {
		t.Fatalf("expected zero orphan child rows, got %+v (err=%v)", sessions, err)
	}
}

func TestOrchestratorForkSession_ResumeTokenPersistFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	st, faultDB := openFileTestStoreWithFaultDB(t)
	drv := newForkStarterTestDriver(protocol.HarnessCodex)
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "persist-fail-parent",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	parentTok, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
	if !ok || parentTok == "" {
		t.Fatal("expected parent resume_token stored")
	}

	execSQL(t, faultDB, fmt.Sprintf(`CREATE TRIGGER fail_child_resume_token BEFORE INSERT ON session_memories
WHEN NEW.session_id != '%s' AND NEW.mem_key = 'resume_token'
BEGIN
	SELECT RAISE(ABORT, 'injected resume_token persist failure');
END;`, parent.ID))
	defer dropTrigger(t, faultDB, "fail_child_resume_token")

	if _, err := orch.ForkSession(ctx, parent.ID, "", "fail-persist-child"); err == nil {
		t.Fatal("expected ForkSession to fail when persisting child resume_token fails")
	}

	_, _, startHandles, forkHandles := drv.Snapshot()
	if len(forkHandles) != 1 || forkHandles[0].closeCount.Load() != 1 {
		t.Fatalf("expected failed child handle closed once, handles=%d", len(forkHandles))
	}
	if orch.LiveSessionCountForTest() != 1 {
		t.Fatalf("expected only parent live after persist rollback, got %d", orch.LiveSessionCountForTest())
	}
	sessions, err := st.ListSessions(ctx, proj.ID, true)
	if err != nil || len(sessions) != 1 || sessions[0].ID != parent.ID {
		t.Fatalf("expected child row deleted on persist rollback, got %+v (err=%v)", sessions, err)
	}
	parentTokAfter, ok := storedResumeToken(t, ctx, st, proj.ID, parent.ID)
	if !ok || parentTokAfter != parentTok || startHandles[0].closeCount.Load() != 0 {
		t.Fatalf("parent state disturbed on child persist rollback")
	}
}

func TestForkSessionBlocksConcurrentStartTurnWhileInFlight(t *testing.T) {
	for _, tc := range []struct {
		name    string
		offline bool
	}{
		{name: "online_parent", offline: false},
		{name: "offline_parent", offline: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			st := openTestForkStore(t)
			drv := newForkStarterTestDriver(protocol.HarnessCodex)
			orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

			parent, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
				ProjectID: proj.ID,
				Title:     "toctou-parent-" + tc.name,
				Harness:   protocol.HarnessCodex,
			})
			if err != nil {
				t.Fatalf("CreateSession(parent): %v", err)
			}
			if tc.offline {
				if err := orch.CloseSession(parent.ID); err != nil {
					t.Fatalf("CloseSession(parent): %v", err)
				}
			}

			forkEntered := make(chan struct{})
			forkRelease := make(chan struct{})
			var enteredOnce sync.Once
			drv.mu.Lock()
			drv.beforeForkHook = func(adapter.SessionConfig) {
				enteredOnce.Do(func() { close(forkEntered) })
				<-forkRelease
			}
			drv.mu.Unlock()

			type forkRes struct {
				sess protocol.Session
				err  error
			}
			forkDone := make(chan forkRes, 1)
			go func() {
				child, fErr := orch.ForkSession(ctx, parent.ID, "", "child-in-flight")
				forkDone <- forkRes{sess: child, err: fErr}
			}()

			select {
			case <-forkEntered:
			case <-time.After(3 * time.Second):
				close(forkRelease)
				t.Fatal("timed out waiting for StartForkedSession barrier")
			}

			// Concurrent StartTurn on parent while fork is in flight MUST fail immediately with ErrSessionBusy.
			_, turnErr := orch.StartTurn(ctx, protocol.StartTurnParams{
				SessionID: parent.ID,
				Prompt:    "concurrent turn while fork in flight",
			}, "cmsg-concurrent-start")
			assertRPCError(t, turnErr, protocol.CodeConflict, protocol.ErrSessionBusy)

			// Concurrent second ForkSession on parent while first fork is in flight MUST also fail with ErrSessionBusy.
			_, secondForkErr := orch.ForkSession(ctx, parent.ID, "", "second-concurrent-fork")
			assertRPCError(t, secondForkErr, protocol.CodeConflict, protocol.ErrSessionBusy)

			// Release first fork and verify it succeeds cleanly.
			close(forkRelease)
			var res forkRes
			select {
			case res = <-forkDone:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for first ForkSession to finish")
			}
			if res.err != nil {
				t.Fatalf("first ForkSession failed: %v", res.err)
			}
			if res.sess.ParentSessionID != parent.ID {
				t.Fatalf("child.ParentSessionID = %q, want %q", res.sess.ParentSessionID, parent.ID)
			}

			// Subsequent StartTurn on parent MUST succeed cleanly after fork completes.
			turnID, err := orch.StartTurn(ctx, protocol.StartTurnParams{
				SessionID: parent.ID,
				Prompt:    "post-fork turn",
			}, "cmsg-post-fork")
			if err != nil || turnID == "" {
				t.Fatalf("post-fork StartTurn failed: turnID=%q err=%v", turnID, err)
			}
			waitForCondition(t, 3*time.Second, "post-fork turn completion", func() bool {
				_, hasActive, _ := orch.SessionStateForTest(parent.ID)
				return !hasActive
			})
		})
	}
}
