package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

// -----------------------------------------------------------------------------
// Handoff / Multi-Harness Test Doubles
// -----------------------------------------------------------------------------

type handoffRecordingHandle struct {
	kind protocol.HarnessKind
	cfg  adapter.SessionConfig

	mu              sync.Mutex
	caps            protocol.Capabilities
	resumeToken     string
	holdTurn        bool
	turnRelease     map[string]chan struct{}
	receivedPrompts []string
	nextTurnErr     error
	onTurnStart     func(h *handoffRecordingHandle, req adapter.TurnRequest)
	replyPrefix     string

	sessCtx    context.Context
	sessCancel context.CancelFunc
	wg         sync.WaitGroup
	closeCount atomic.Int32
}

var (
	_ adapter.SessionHandle       = (*handoffRecordingHandle)(nil)
	_ adapter.ResumeTokenProvider = (*handoffRecordingHandle)(nil)
)

func newHandoffRecordingHandle(
	kind protocol.HarnessKind,
	cfg adapter.SessionConfig,
	caps protocol.Capabilities,
	token string,
	replyPrefix string,
	onTurnStart func(*handoffRecordingHandle, adapter.TurnRequest),
) *handoffRecordingHandle {
	sessCtx, cancel := context.WithCancel(context.Background())
	return &handoffRecordingHandle{
		kind:        kind,
		cfg:         cfg,
		caps:        caps,
		resumeToken: token,
		turnRelease: make(map[string]chan struct{}),
		replyPrefix: replyPrefix,
		onTurnStart: onTurnStart,
		sessCtx:     sessCtx,
		sessCancel:  cancel,
	}
}

func (h *handoffRecordingHandle) Kind() protocol.HarnessKind { return h.kind }

func (h *handoffRecordingHandle) Capabilities() protocol.Capabilities {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.caps
}

func (h *handoffRecordingHandle) ResumeToken() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resumeToken
}

func (h *handoffRecordingHandle) ReceivedPrompts() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.receivedPrompts)
}

func (h *handoffRecordingHandle) SetHoldTurn(hold bool) {
	h.mu.Lock()
	h.holdTurn = hold
	h.mu.Unlock()
}

func (h *handoffRecordingHandle) SetNextTurnErr(err error) {
	h.mu.Lock()
	h.nextTurnErr = err
	h.mu.Unlock()
}

func (h *handoffRecordingHandle) ReleaseTurn(turnID string) {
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

func (h *handoffRecordingHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	if h.nextTurnErr != nil {
		err := h.nextTurnErr
		h.nextTurnErr = nil
		h.mu.Unlock()
		return err
	}
	h.receivedPrompts = append(h.receivedPrompts, req.Prompt)
	hold := h.holdTurn
	onStart := h.onTurnStart
	prefix := h.replyPrefix
	rel := make(chan struct{})
	h.turnRelease[req.TurnID] = rel
	h.mu.Unlock()

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		if onStart != nil {
			onStart(h, req)
		}
		if hold {
			select {
			case <-h.sessCtx.Done():
				return
			case <-rel:
			}
		}
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   prefix + " handled turn",
		})
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}()
	return nil
}

func (h *handoffRecordingHandle) SteerTurn(context.Context, adapter.SteerRequest) error    { return nil }
func (h *handoffRecordingHandle) CancelTurn(context.Context, string) error                 { return nil }
func (h *handoffRecordingHandle) SetModel(context.Context, string) error                   { return nil }
func (h *handoffRecordingHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }

func (h *handoffRecordingHandle) Close() error {
	h.closeCount.Add(1)
	h.sessCancel()
	h.wg.Wait()
	return nil
}

type handoffRecordingDriver struct {
	kind protocol.HarnessKind

	mu           sync.Mutex
	caps         protocol.Capabilities
	startErr     error
	rejectResume bool
	seq          int
	startCalls   []adapter.SessionConfig
	forkCalls    []adapter.SessionConfig
	handles      []*handoffRecordingHandle
	onTurnStart  func(*handoffRecordingHandle, adapter.TurnRequest)
}

var (
	_ adapter.Driver             = (*handoffRecordingDriver)(nil)
	_ adapter.SessionForkStarter = (*handoffRecordingDriver)(nil)
)

func newHandoffRecordingDriver(kind protocol.HarnessKind, canFork bool) *handoffRecordingDriver {
	return &handoffRecordingDriver{
		kind: kind,
		caps: protocol.Capabilities{
			CanSteer:            true,
			CanFork:             canFork,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}
}

func (d *handoffRecordingDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *handoffRecordingDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	d.mu.Lock()
	caps := d.caps
	d.mu.Unlock()
	return protocol.HarnessInfo{
		Kind:         d.kind,
		DisplayName:  "Recording " + string(d.kind),
		Available:    true,
		Capabilities: caps,
	}, nil
}

func (d *handoffRecordingDriver) SetStartError(err error) {
	d.mu.Lock()
	d.startErr = err
	d.mu.Unlock()
}

func (d *handoffRecordingDriver) SetRejectResume(reject bool) {
	d.mu.Lock()
	d.rejectResume = reject
	d.mu.Unlock()
}

func (d *handoffRecordingDriver) SetOnTurnStart(fn func(*handoffRecordingHandle, adapter.TurnRequest)) {
	d.mu.Lock()
	d.onTurnStart = fn
	d.mu.Unlock()
}

func (d *handoffRecordingDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.startCalls = append(d.startCalls, cfg)
	if d.startErr != nil {
		err := d.startErr
		d.mu.Unlock()
		return nil, err
	}
	if d.rejectResume && strings.TrimSpace(cfg.ResumeToken) != "" {
		d.mu.Unlock()
		return nil, errors.New("upstream refused resume across changed worktree")
	}
	d.seq++
	tok := strings.TrimSpace(cfg.ResumeToken)
	if tok == "" {
		tok = fmt.Sprintf("rtok_%s_%d_%s", d.kind, d.seq, cfg.SessionID)
	}
	h := newHandoffRecordingHandle(d.kind, cfg, d.caps, tok, string(d.kind), d.onTurnStart)
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *handoffRecordingDriver) StartForkedSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateForkConfig(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.forkCalls = append(d.forkCalls, cfg)
	if d.startErr != nil {
		err := d.startErr
		d.mu.Unlock()
		return nil, err
	}
	d.seq++
	tok := fmt.Sprintf("rtok_fork_%s_%d_%s", d.kind, d.seq, cfg.SessionID)
	h := newHandoffRecordingHandle(d.kind, cfg, d.caps, tok, string(d.kind), d.onTurnStart)
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *handoffRecordingDriver) Snapshot() (startCalls, forkCalls []adapter.SessionConfig, handles []*handoffRecordingHandle) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.startCalls), slices.Clone(d.forkCalls), slices.Clone(d.handles)
}

func waitForTurnCompletedEvent(t *testing.T, ctx context.Context, srv *daemon.Server, sessionID, turnID string) {
	t.Helper()
	waitForCondition(t, 4*time.Second, fmt.Sprintf("turn %s completion", turnID), func() bool {
		rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID: sessionID,
			Limit:     500,
		})
		if err != nil {
			return false
		}
		for _, ev := range rep.Events {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == turnID {
				return true
			}
		}
		return false
	})
}

// -----------------------------------------------------------------------------
// 1. ContextHandoffService Token Budgeting, Compactness, Filtering & Delta Mode
// -----------------------------------------------------------------------------

func TestContextHandoffService_TokenBudgetAndExtraction(t *testing.T) {
	// 1a. ResolveHandoffTokenCap clamping & SKEIN_CONTEXT_HANDOFF_TOKEN_CAP parsing.
	t.Run("resolve_token_cap", func(t *testing.T) {
		t.Setenv(daemon.EnvHandoffTokenCap, "")
		if got := daemon.ResolveHandoffTokenCap(0); got != daemon.DefaultHandoffTokenCap {
			t.Fatalf("default cap = %d, want %d", got, daemon.DefaultHandoffTokenCap)
		}
		if got := daemon.ResolveHandoffTokenCap(500); got != daemon.MinHandoffTokenCap {
			t.Fatalf("override below min = %d, want %d", got, daemon.MinHandoffTokenCap)
		}
		if got := daemon.ResolveHandoffTokenCap(99999); got != daemon.MaxHandoffTokenCap {
			t.Fatalf("override above max = %d, want %d", got, daemon.MaxHandoffTokenCap)
		}
		if got := daemon.ResolveHandoffTokenCap(4096); got != 4096 {
			t.Fatalf("override mid = %d, want 4096", got)
		}

		t.Setenv(daemon.EnvHandoffTokenCap, "2048")
		if got := daemon.ResolveHandoffTokenCap(0); got != 2048 {
			t.Fatalf("env valid = %d, want 2048", got)
		}
		t.Setenv(daemon.EnvHandoffTokenCap, "100")
		if got := daemon.ResolveHandoffTokenCap(0); got != daemon.MinHandoffTokenCap {
			t.Fatalf("env below min = %d, want %d", got, daemon.MinHandoffTokenCap)
		}
		t.Setenv(daemon.EnvHandoffTokenCap, "120000")
		if got := daemon.ResolveHandoffTokenCap(0); got != daemon.MaxHandoffTokenCap {
			t.Fatalf("env above max = %d, want %d", got, daemon.MaxHandoffTokenCap)
		}
		t.Setenv(daemon.EnvHandoffTokenCap, "not-an-int")
		if got := daemon.ResolveHandoffTokenCap(0); got != daemon.DefaultHandoffTokenCap {
			t.Fatalf("env invalid = %d, want %d", got, daemon.DefaultHandoffTokenCap)
		}
	})

	// 1b. Canonical 6-item extraction, noise filtering, 240-char compactness, budget clamping & delta mode.
	t.Run("extract_filter_budget_and_delta", func(t *testing.T) {
		ctx := context.Background()
		st := openTestForkStore(t)

		proj := protocol.Project{ID: "proj_hf", HostID: "local", Name: "skein", RootPath: t.TempDir()}
		if err := st.UpsertProject(ctx, proj); err != nil {
			t.Fatalf("UpsertProject: %v", err)
		}
		sess := protocol.Session{
			ID:        "sess_hf",
			ProjectID: proj.ID,
			HostID:    "local",
			Title:     "handoff-session",
			Harness:   protocol.HarnessCodex,
		}
		if err := st.CreateSession(ctx, sess); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		// Empty session with only session.created & thought.delta -> empty PromptText.
		if _, err := st.AppendEvent(ctx, sess.ID, "", protocol.EventSessionCreated, sess); err != nil {
			t.Fatalf("append session.created: %v", err)
		}
		if _, err := st.AppendEvent(ctx, sess.ID, "t0", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th0", Delta: "SECRET_INTERNAL_THOUGHT_MUST_BE_SKIPPED",
		}); err != nil {
			t.Fatalf("append thought.delta: %v", err)
		}
		emptyPkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
			SourceSessionID: sess.ID,
			SourceHarness:   protocol.HarnessCodex,
			TargetHarness:   protocol.HarnessOMP,
			Mode:            daemon.HandoffModeFull,
		})
		if err != nil {
			t.Fatalf("BuildContextHandoff(empty): %v", err)
		}
		if emptyPkt.PromptText != "" || emptyPkt.IncludedItems != 0 || emptyPkt.EstimatedTokens != 0 {
			t.Fatalf("expected empty handoff packet, got %+v", emptyPkt)
		}

		// Populate rich events across all 6 canonical types + noise + base64 blob + long command.
		const origPrompt = "ORIGIN_REQUEST: Refactor daemon handoff and keep tests fast"
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "t1", Prompt: origPrompt,
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m1", Role: protocol.RoleAssistant, Delta: "STREAMING_DELTA_NOISE_SKIP_ME",
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
			ApprovalID: "apr_1", SessionID: sess.ID, Kind: protocol.ApprovalCommand, Command: "APPROVAL_NOISE_SKIP_ME",
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventApprovalResolved, protocol.ApprovalResolution{
			ApprovalID: "apr_1", SessionID: sess.ID, Decision: protocol.DecisionApproveOnce,
		})
		// Very long command worklog (> 240 chars) with messy whitespace.
		longCmd := "go test   -v   ./internal/daemon/...   " + strings.Repeat("verbose_flag_token ", 25)
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "wl_cmd_1", Kind: "command", Title: "Run test suite", Summary: longCmd, Status: "done",
		})
		// Tool call command execution.
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "tc_cmd_1", Name: "shell", Kind: "execute",
			Input:  json.RawMessage(`{"command":"git status --short"}`),
			Status: "running",
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
			ToolCallID: "tc_cmd_1", Status: "done", OutputDelta: "M internal/daemon/handoff.go",
		})
		// File changes (worklog edit + diff updated) with duplicates to verify deduplication.
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "wl_edit_1", Kind: "edit", Title: "Edited handoff", FilePaths: []string{"internal/daemon/handoff.go", "internal/daemon/router.go"}, Additions: 40, Deletions: 5, Status: "done",
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID: "wt_1",
			Files: []protocol.DiffFileStat{
				{Path: "internal/daemon/handoff.go", Status: "M", Additions: 40, Deletions: 5},
				{Path: "internal/daemon/orchestrator.go", Status: "M", Additions: 25, Deletions: 2},
			},
			TotalAdditions: 65,
			TotalDeletions: 7,
		})
		// Plan update (superseded by a newer plan later).
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
			Steps: []protocol.PlanStep{{Title: "OLD_PLAN_STEP", Status: "in_progress"}},
		})
		// Assistant message containing raw base64 image blob.
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "m1", Role: protocol.RoleAssistant,
			Content: "TURN_1_ASSISTANT_REPLY with image data:image/png;base64," + strings.Repeat("QUFB", 40) + " end",
		})
		// Prior handoff worklog.
		_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "wl_hf_1", Kind: "handoff", Title: "Prior handoff summary", Summary: "Switched from codex to omp", Status: "done",
		})
		midEnv, _ := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID: "t1", StopReason: "end_turn",
		})

		// Add many verbose turns to force budget trimming under MinHandoffTokenCap (1024).
		for i := 2; i <= 14; i++ {
			tid := fmt.Sprintf("t%d", i)
			_, _ = st.AppendEvent(ctx, sess.ID, tid, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID: tid, Prompt: fmt.Sprintf("USER_TURN_%02d: %s", i, strings.Repeat("padding_word ", 40)),
			})
			_, _ = st.AppendEvent(ctx, sess.ID, tid, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "m_" + tid, Role: protocol.RoleAssistant,
				Content: fmt.Sprintf("ASSISTANT_TURN_%02d: %s", i, strings.Repeat("result_detail ", 40)),
			})
		}
		// Final latest plan + final steer + final assistant reply.
		_, _ = st.AppendEvent(ctx, sess.ID, "t15", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "t15", Prompt: "LATEST_USER_TURN_15",
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t15", protocol.EventTurnSteered, protocol.TurnSteeredPayload{
			TurnID: "t15", Instruction: "LATEST_STEER_15",
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t15", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
			Steps: []protocol.PlanStep{
				{Title: "Implement handoff", Status: "done"},
				{Title: "LATEST_PLAN_STEP_VERIFY", Status: "in_progress"},
			},
		})
		_, _ = st.AppendEvent(ctx, sess.ID, "t15", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "m15", Role: protocol.RoleAssistant, Content: "LATEST_ASSISTANT_TURN_15",
		})

		// Build full packet with generous cap first to inspect compactness & filtering.
		fullPkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
			SourceSessionID: sess.ID,
			SourceHarness:   protocol.HarnessCodex,
			TargetHarness:   protocol.HarnessOMP,
			Mode:            daemon.HandoffModeFull,
			TokenCap:        16000,
		})
		if err != nil {
			t.Fatalf("BuildContextHandoff(full): %v", err)
		}
		if fullPkt.EstimatedTokens > fullPkt.TokenCap {
			t.Fatalf("EstimatedTokens %d > TokenCap %d", fullPkt.EstimatedTokens, fullPkt.TokenCap)
		}
		// Verify excluded noise.
		for _, forbidden := range []string{
			"SECRET_INTERNAL_THOUGHT_MUST_BE_SKIPPED",
			"STREAMING_DELTA_NOISE_SKIP_ME",
			"APPROVAL_NOISE_SKIP_ME",
			strings.Repeat("QUFB", 20),
		} {
			if strings.Contains(fullPkt.PromptText, forbidden) {
				t.Fatalf("handoff PromptText leaked excluded content %q", forbidden)
			}
		}
		if !strings.Contains(fullPkt.PromptText, "[binary omitted]") {
			t.Fatalf("expected binary data-URI blob replaced with [binary omitted]")
		}
		// Verify 240-char compactness on command line.
		for _, line := range strings.Split(fullPkt.PromptText, "\n") {
			if strings.HasPrefix(line, "[command] Run test suite") {
				body := strings.TrimPrefix(line, "[command] ")
				if len([]rune(body)) > 240 || !strings.HasSuffix(body, "...") {
					t.Fatalf("command worklog not compacted to <=240 runes with ellipsis: len=%d line=%q", len([]rune(body)), body)
				}
			}
		}
		// Verify deduplicated ChangedFiles.
		wantFiles := []string{"internal/daemon/handoff.go", "internal/daemon/router.go", "internal/daemon/orchestrator.go"}
		if !slices.Equal(fullPkt.ChangedFiles, wantFiles) {
			t.Fatalf("ChangedFiles = %v, want %v", fullPkt.ChangedFiles, wantFiles)
		}
		if len(fullPkt.PlanSteps) != 2 || fullPkt.PlanSteps[1].Title != "LATEST_PLAN_STEP_VERIFY" {
			t.Fatalf("expected latest plan steps, got %+v", fullPkt.PlanSteps)
		}

		// Build tight-budget packet (1024 tokens) and verify budget clamping & recency priority!
		tightPkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
			SourceSessionID: sess.ID,
			SourceHarness:   protocol.HarnessCodex,
			TargetHarness:   protocol.HarnessOMP,
			Mode:            daemon.HandoffModeFull,
			TokenCap:        1024,
		})
		if err != nil {
			t.Fatalf("BuildContextHandoff(tight): %v", err)
		}
		if tightPkt.TokenCap != 1024 || tightPkt.EstimatedTokens > 1024 {
			t.Fatalf("tight budget exceeded: estimated=%d cap=%d len=%d", tightPkt.EstimatedTokens, tightPkt.TokenCap, len(tightPkt.PromptText))
		}
		if tightPkt.OmittedItems == 0 || tightPkt.IncludedItems == 0 {
			t.Fatalf("expected partial trimming on tight budget, got included=%d omitted=%d", tightPkt.IncludedItems, tightPkt.OmittedItems)
		}
		for _, mustHave := range []string{
			origPrompt,
			"internal/daemon/handoff.go",
			"LATEST_PLAN_STEP_VERIFY",
			"LATEST_USER_TURN_15",
			"LATEST_STEER_15",
			"LATEST_ASSISTANT_TURN_15",
		} {
			if !strings.Contains(tightPkt.PromptText, mustHave) {
				t.Fatalf("tight handoff missing required item %q:\n%s", mustHave, tightPkt.PromptText)
			}
		}
		if strings.Contains(tightPkt.PromptText, "USER_TURN_02:") {
			t.Fatalf("expected oldest turn USER_TURN_02 omitted under tight 1024-token budget")
		}

		// Delta mode starting from midEnv.Seq must exclude Turn 1 history items while keeping OriginalRequest!
		deltaPkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
			SourceSessionID: sess.ID,
			SourceHarness:   protocol.HarnessOMP,
			TargetHarness:   protocol.HarnessCodex,
			Mode:            daemon.HandoffModeDelta,
			AfterSeq:        midEnv.Seq,
			TokenCap:        16000,
		})
		if err != nil {
			t.Fatalf("BuildContextHandoff(delta): %v", err)
		}
		if deltaPkt.Mode != daemon.HandoffModeDelta || deltaPkt.OriginalRequest != origPrompt {
			t.Fatalf("delta packet header mismatch: mode=%q orig=%q", deltaPkt.Mode, deltaPkt.OriginalRequest)
		}
		if strings.Contains(deltaPkt.PromptText, "TURN_1_ASSISTANT_REPLY") {
			t.Fatalf("delta handoff must NOT re-include pre-cursor Turn 1 reply")
		}
		if !strings.Contains(deltaPkt.PromptText, "LATEST_ASSISTANT_TURN_15") {
			t.Fatalf("delta handoff missing post-cursor latest turn")
		}
	})
}

// -----------------------------------------------------------------------------
// 2. Same-Thread Harness Switching (A -> B Full -> A Delta + Resume + Guards)
// -----------------------------------------------------------------------------

func TestSessionSetHarness_FullAndDeltaHandoffWithNativeResume(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvA := newHandoffRecordingDriver(protocol.HarnessCodex, true)
	drvB := newHandoffRecordingDriver(protocol.HarnessOMP, false)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvA, drvB},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// Create session on Harness A (codex).
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "multi-harness-thread",
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5-codex",
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	_, _, handlesA := drvA.Snapshot()
	if len(handlesA) != 1 {
		t.Fatalf("expected 1 handle on drvA, got %d", len(handlesA))
	}
	origTokenA := handlesA[0].ResumeToken()

	// Turn 1 on A.
	var t1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "TURN_1_ON_CODEX_ORIGINAL_REQUEST",
		},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t1.TurnID)

	// Switch A -> B via session.set_harness.
	var switchedB protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessOMP,
		Model:     "claude-sonnet-4",
	}, &switchedB); err != nil {
		t.Fatalf("session.set_harness A->B: %v", err)
	}
	if switchedB.Harness != protocol.HarnessOMP || switchedB.Model != "claude-sonnet-4" {
		t.Fatalf("unexpected switched session: %+v", switchedB)
	}
	if handlesA[0].closeCount.Load() != 1 {
		t.Fatalf("expected old A handle closed once, got %d", handlesA[0].closeCount.Load())
	}

	// Verify B received a fresh start (no ResumeToken) and worklog handoff boundary was persisted.
	startCallsB, _, handlesB := drvB.Snapshot()
	if len(startCallsB) != 1 || startCallsB[0].ResumeToken != "" {
		t.Fatalf("expected fresh StartSession on B with empty ResumeToken, got %+v", startCallsB)
	}

	// Simulate a transient StartTurn failure on B -> pending_handoff MUST NOT be lost!
	handlesB[0].SetNextTurnErr(errors.New("temporary B backend error"))
	err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "TURN_2_ON_OMP_USER_PROMPT",
		},
	}, nil)
	if err == nil {
		t.Fatal("expected transient StartTurn failure on B")
	}

	// Retry Turn 2 on B -> MUST receive full handoff preamble + UNTRUNCATED user prompt!
	var t2 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "TURN_2_ON_OMP_USER_PROMPT",
		},
	}, &t2); err != nil {
		t.Fatalf("turn.start #2 on B: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2.TurnID)

	promptsB := handlesB[0].ReceivedPrompts()
	if len(promptsB) != 1 {
		t.Fatalf("expected 1 delivered prompt on B, got %d", len(promptsB))
	}
	if !strings.Contains(promptsB[0], `mode="full"`) ||
		!strings.Contains(promptsB[0], "TURN_1_ON_CODEX_ORIGINAL_REQUEST") ||
		!strings.HasSuffix(promptsB[0], "\n\nTURN_2_ON_OMP_USER_PROMPT") {
		t.Fatalf("unexpected full handoff prompt delivered to B:\n%s", promptsB[0])
	}

	// Verify EventTurnStarted logged clean user prompt without handoff XML.
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID, Limit: 500})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	foundCleanT2 := false
	foundHandoffWL := false
	for _, ev := range rep.Events {
		if ev.Type == protocol.EventTurnStarted && ev.TurnID == t2.TurnID {
			var p protocol.TurnStartedPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.Prompt != "TURN_2_ON_OMP_USER_PROMPT" {
				t.Fatalf("EventTurnStarted leaked handoff XML into timeline prompt: %q", p.Prompt)
			}
			foundCleanT2 = true
		}
		if ev.Type == protocol.EventWorkLogEntry {
			var wl protocol.WorkLogPayload
			_ = json.Unmarshal(ev.Payload, &wl)
			if wl.Kind == "handoff" && strings.Contains(wl.Title, "codex -> omp") {
				foundHandoffWL = true
			}
		}
	}
	if !foundCleanT2 || !foundHandoffWL {
		t.Fatalf("expected clean turn.started (%v) and handoff worklog (%v)", foundCleanT2, foundHandoffWL)
	}

	// Second turn on B must NOT re-inject the consumed handoff.
	var t2b daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "TURN_2B_ON_OMP_NO_PREAMBLE",
		},
	}, &t2b); err != nil {
		t.Fatalf("turn.start #2b on B: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2b.TurnID)
	promptsB = handlesB[0].ReceivedPrompts()
	if len(promptsB) != 2 || promptsB[1] != "TURN_2B_ON_OMP_NO_PREAMBLE" {
		t.Fatalf("expected second turn on B to receive bare prompt, got %q", promptsB)
	}

	// Switch back B -> A: MUST restore A's native ResumeToken AND inject DELTA-only handoff!
	var switchedBackA protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5-codex",
	}, &switchedBackA); err != nil {
		t.Fatalf("session.set_harness B->A: %v", err)
	}
	if switchedBackA.Harness != protocol.HarnessCodex {
		t.Fatalf("expected harness back on codex, got %q", switchedBackA.Harness)
	}

	startCallsA, _, handlesA := drvA.Snapshot()
	if len(startCallsA) != 2 || startCallsA[1].ResumeToken != origTokenA {
		t.Fatalf("expected A restored with original ResumeToken %q, got calls=%+v", origTokenA, startCallsA)
	}

	var t3 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "TURN_3_BACK_ON_CODEX",
		},
	}, &t3); err != nil {
		t.Fatalf("turn.start #3 back on A: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t3.TurnID)

	promptsA2 := handlesA[1].ReceivedPrompts()
	if len(promptsA2) != 1 {
		t.Fatalf("expected 1 prompt on restored A handle, got %d", len(promptsA2))
	}
	if !strings.Contains(promptsA2[0], `mode="delta"`) ||
		!strings.Contains(promptsA2[0], "TURN_2_ON_OMP_USER_PROMPT") ||
		!strings.Contains(promptsA2[0], "TURN_2B_ON_OMP_NO_PREAMBLE") ||
		!strings.Contains(promptsA2[0], "<original_request>TURN_1_ON_CODEX_ORIGINAL_REQUEST</original_request>") ||
		strings.Contains(promptsA2[0], "[user] TURN_1_ON_CODEX_ORIGINAL_REQUEST") ||
		!strings.HasSuffix(promptsA2[0], "\n\nTURN_3_BACK_ON_CODEX") {
		t.Fatalf("unexpected delta handoff prompt on return to A:\n%s", promptsA2[0])
	}

	// Active-turn guard: SetHarness while turn is running MUST return CodeConflict/ErrSessionBusy.
	handlesA[1].SetHoldTurn(true)
	var heldTurn daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "held turn on A",
		},
	}, &heldTurn); err != nil {
		t.Fatalf("held StartTurn: %v", err)
	}
	busyErr := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessOMP,
	}, nil)
	assertRPCError(t, busyErr, protocol.CodeConflict, protocol.ErrSessionBusy)
	handlesA[1].ReleaseTurn(heldTurn.TurnID)
	handlesA[1].SetHoldTurn(false)
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, heldTurn.TurnID)

	// Target driver failure rollback: stored sess.Harness stays A and lazily resumes A on next turn!
	drvB.SetStartError(errors.New("omp spawn boom"))
	failErr := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessOMP,
	}, nil)
	if failErr == nil {
		t.Fatal("expected SetHarness to fail when target driver errors")
	}
	drvB.SetStartError(nil)

	var afterFailSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionGet, daemon.SessionIDParams{SessionID: sess.ID}, &afterFailSess); err != nil {
		t.Fatalf("session.get after failed SetHarness: %v", err)
	}
	if afterFailSess.Harness != protocol.HarnessCodex {
		t.Fatalf("stored harness mutated on failed switch: got %q, want codex", afterFailSess.Harness)
	}

	// Next turn lazily resumes A cleanly with origTokenA!
	var t4 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "TURN_4_LAZY_RECOVERY_ON_A",
		},
	}, &t4); err != nil {
		t.Fatalf("turn.start after failed SetHarness rollback: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t4.TurnID)

	startCallsA, _, _ = drvA.Snapshot()
	if len(startCallsA) != 3 || startCallsA[2].ResumeToken != origTokenA {
		t.Fatalf("expected lazy resume of A with %q after rollback, got %+v", origTokenA, startCallsA)
	}
}

// -----------------------------------------------------------------------------
// 3. Cross-Harness Fork, Auto-Worktree (skein/<hex>), Timeline Seeding & ListChildren
// -----------------------------------------------------------------------------

func TestCrossHarnessForkAutoWorktreeAndTimelineSeeding(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Parent driver explicitly sets CanFork=false to verify cross-harness fork does NOT require native CanFork!
	drvCodex := newHandoffRecordingDriver(protocol.HarnessCodex, false)
	drvOMP := newHandoffRecordingDriver(protocol.HarnessOMP, true)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvCodex, drvOMP},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	skeinBranchRE := regexp.MustCompile(`^skein/[0-9a-f]{8}$`)

	// 3a. worktree.create with empty branch auto-generates skein/<8-hex>.
	var autoWT protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: openRes.ID,
	}, &autoWT); err != nil {
		t.Fatalf("worktree.create(auto branch): %v", err)
	}
	if !skeinBranchRE.MatchString(autoWT.Branch) {
		t.Fatalf("worktree.create auto branch = %q, want skein/<8-hex>", autoWT.Branch)
	}

	// 3b. session.create with CreateWorktree: true auto-creates a skein/<8-hex> worktree.
	var parent protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:      openRes.ID,
		CreateWorktree: true,
		Title:          "parent-auto-wt",
		Harness:        protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("session.create(CreateWorktree): %v", err)
	}
	if parent.WorktreeID == "" || parent.Capabilities.CanFork {
		t.Fatalf("unexpected parent session: %+v", parent)
	}
	parentWT, err := srv.Store().GetWorktree(ctx, parent.WorktreeID)
	if err != nil {
		t.Fatalf("GetWorktree(parent): %v", err)
	}
	if !skeinBranchRE.MatchString(parentWT.Branch) {
		t.Fatalf("session.create auto worktree branch = %q, want skein/<8-hex>", parentWT.Branch)
	}

	// Run a turn on parent so there is real timeline history to clone and hand off.
	var t1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "PARENT_DESIGN_SPEC_PROMPT",
		},
	}, &t1); err != nil {
		t.Fatalf("parent turn.start: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, t1.TurnID)

	// Invalid TargetHarness values must be explicitly rejected with CodeInvalidParams/ErrInvalidParams.
	for _, badHarness := range []protocol.HarnessKind{"unknown_harness", protocol.HarnessPTY} {
		badErr := cli.Call(ctx, protocol.MethodSessionFork, protocol.ForkSessionParams{
			SessionID:     parent.ID,
			TargetHarness: badHarness,
		}, nil)
		assertRPCError(t, badErr, protocol.CodeInvalidParams, protocol.ErrInvalidParams)
	}

	// Subscribe to live events before forking to assert live EventHub delivery of cloned events!
	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	// 3c. Cross-harness fork (Codex[CanFork=false] -> OMP) with CreateWorktree: true!
	var child protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionFork, protocol.ForkSessionParams{
		SessionID:      parent.ID,
		CreateWorktree: true,
		Title:          "child-omp-fork",
		TargetHarness:  protocol.HarnessOMP,
		TargetModel:    "claude-sonnet-4",
	}, &child); err != nil {
		t.Fatalf("cross-harness session.fork: %v", err)
	}
	if child.ParentSessionID != parent.ID || child.Harness != protocol.HarnessOMP || child.Model != "claude-sonnet-4" {
		t.Fatalf("unexpected child session: %+v", child)
	}
	if child.WorktreeID == "" || child.WorktreeID == parent.WorktreeID {
		t.Fatalf("expected distinct new worktree for child, got %q (parent=%q)", child.WorktreeID, parent.WorktreeID)
	}
	childWT, err := srv.Store().GetWorktree(ctx, child.WorktreeID)
	if err != nil {
		t.Fatalf("GetWorktree(child): %v", err)
	}
	if !skeinBranchRE.MatchString(childWT.Branch) {
		t.Fatalf("fork auto worktree branch = %q, want skein/<8-hex>", childWT.Branch)
	}
	if _, statErr := os.Stat(childWT.Path); statErr != nil {
		t.Fatalf("expected child worktree path %q to exist on disk: %v", childWT.Path, statErr)
	}

	// Verify OMP driver received childWT.Path during StartSession!
	ompCalls, _, ompHandles := drvOMP.Snapshot()
	if len(ompCalls) != 1 || ompCalls[0].WorktreePath != childWT.Path {
		t.Fatalf("OMP StartSession WorktreePath mismatch: calls=%+v want=%q", ompCalls, childWT.Path)
	}

	// Verify cloned parent events were delivered live over EventHub for child!
	sawChildCreated := false
	sawClonedTurnStarted := false
	sawClonedAssistant := false
	deadline := time.After(4 * time.Second)
	for !(sawChildCreated && sawClonedTurnStarted && sawClonedAssistant) {
		select {
		case env := <-cli.eventsCh:
			if env.SessionID != child.ID {
				continue
			}
			switch env.Type {
			case protocol.EventSessionCreated:
				sawChildCreated = true
			case protocol.EventTurnStarted:
				var p protocol.TurnStartedPayload
				if json.Unmarshal(env.Payload, &p) == nil && p.Prompt == "PARENT_DESIGN_SPEC_PROMPT" {
					sawClonedTurnStarted = true
				}
			case protocol.EventMessageCompleted:
				sawClonedAssistant = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for cloned child events over hub: created=%v turnStarted=%v assistant=%v",
				sawChildCreated, sawClonedTurnStarted, sawClonedAssistant)
		}
	}

	// Verify child's first turn receives parent's portable handoff preamble + untruncated user prompt!
	var childTurn daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: child.ID,
			Prompt:    "CHILD_FIRST_PROMPT_UNTRUNCATED",
		},
	}, &childTurn); err != nil {
		t.Fatalf("child turn.start: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, child.ID, childTurn.TurnID)

	ompPrompts := ompHandles[0].ReceivedPrompts()
	if len(ompPrompts) != 1 ||
		!strings.Contains(ompPrompts[0], `mode="full"`) ||
		!strings.Contains(ompPrompts[0], "PARENT_DESIGN_SPEC_PROMPT") ||
		!strings.HasSuffix(ompPrompts[0], "\n\nCHILD_FIRST_PROMPT_UNTRUNCATED") {
		t.Fatalf("unexpected child handoff prompt:\n%v", ompPrompts)
	}

	// Verify session.list_children returns the forked child.
	var children []protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionListChildren, protocol.ListChildSessionsParams{
		ParentSessionID: parent.ID,
	}, &children); err != nil {
		t.Fatalf("session.list_children: %v", err)
	}
	if len(children) != 1 || children[0].ID != child.ID {
		t.Fatalf("unexpected session.list_children result: %+v", children)
	}

	// 3d. Same-harness native fork with CreateWorktree: true creates worktree BEFORE StartForkedSession
	// and passes the new worktree path to the fork driver.
	var grandChild protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionFork, protocol.ForkSessionParams{
		SessionID:      child.ID,
		CreateWorktree: true,
		Title:          "grandchild-same-harness-autowt",
	}, &grandChild); err != nil {
		t.Fatalf("same-harness session.fork(CreateWorktree): %v", err)
	}
	if grandChild.WorktreeID == "" || grandChild.WorktreeID == child.WorktreeID {
		t.Fatalf("expected distinct worktree on same-harness fork, got %q", grandChild.WorktreeID)
	}
	gcWT, err := srv.Store().GetWorktree(ctx, grandChild.WorktreeID)
	if err != nil {
		t.Fatalf("GetWorktree(grandChild): %v", err)
	}
	if !skeinBranchRE.MatchString(gcWT.Branch) {
		t.Fatalf("same-harness fork auto branch = %q, want skein/<8-hex>", gcWT.Branch)
	}
	_, ompForkCalls, _ := drvOMP.Snapshot()
	if len(ompForkCalls) != 1 || ompForkCalls[0].WorktreePath != gcWT.Path {
		t.Fatalf("StartForkedSession did not receive newly created worktree path %q: %+v", gcWT.Path, ompForkCalls)
	}
}

// -----------------------------------------------------------------------------
// 4. Worktree Migration (Main -> New Worktree, Worktree -> Worktree + Fallback + Busy Guard)
// -----------------------------------------------------------------------------

func TestSessionMoveWorktree_MainToNewAndBetweenWorktrees(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newHandoffRecordingDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// Create session in main checkout.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "movable-thread",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	origWT := sess.WorktreeID

	var t1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "PRE_MOVE_CONTEXT_PROMPT",
		},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t1.TurnID)

	_, _, handles := drv.Snapshot()
	origToken := handles[0].ResumeToken()

	// Move 1: Main checkout -> newly auto-created worktree (native ResumeToken migration succeeds).
	var moved1 protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionMoveWorktree, protocol.MoveSessionWorktreeParams{
		SessionID:      sess.ID,
		CreateWorktree: true,
		Branch:         "feat/move-one",
	}, &moved1); err != nil {
		t.Fatalf("session.move_worktree #1: %v", err)
	}
	if moved1.WorktreeID == "" || moved1.WorktreeID == origWT {
		t.Fatalf("expected moved WorktreeID distinct from %q, got %q", origWT, moved1.WorktreeID)
	}
	wt1, err := srv.Store().GetWorktree(ctx, moved1.WorktreeID)
	if err != nil {
		t.Fatalf("GetWorktree(wt1): %v", err)
	}
	startCalls, _, handles := drv.Snapshot()
	if len(startCalls) != 2 || startCalls[1].WorktreePath != wt1.Path || startCalls[1].ResumeToken != origToken {
		t.Fatalf("expected native resume in wt1 %q with token %q, got %+v", wt1.Path, origToken, startCalls)
	}

	// Create a second worktree wt2 and simulate upstream refusing ResumeToken across new CWD!
	var wt2 protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: openRes.ID,
		Branch:    "feat/move-two",
	}, &wt2); err != nil {
		t.Fatalf("worktree.create wt2: %v", err)
	}
	drv.SetRejectResume(true)

	// Move 2: wt1 -> wt2 (already in a worktree!) -> falls back to fresh session + portable handoff!
	var moved2 protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionMoveWorktree, protocol.MoveSessionWorktreeParams{
		SessionID:  sess.ID,
		WorktreeID: wt2.ID,
	}, &moved2); err != nil {
		t.Fatalf("session.move_worktree #2 (wt->wt fallback): %v", err)
	}
	if moved2.WorktreeID != wt2.ID {
		t.Fatalf("moved2.WorktreeID = %q, want %q", moved2.WorktreeID, wt2.ID)
	}
	drv.SetRejectResume(false)

	// Verify next turn in wt2 receives fallback portable context handoff!
	var t2 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "POST_FALLBACK_MOVE_PROMPT",
		},
	}, &t2); err != nil {
		t.Fatalf("turn.start after fallback move: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2.TurnID)

	_, _, handles = drv.Snapshot()
	latestHandle := handles[len(handles)-1]
	prompts := latestHandle.ReceivedPrompts()
	if len(prompts) != 1 ||
		!strings.Contains(prompts[0], "PRE_MOVE_CONTEXT_PROMPT") ||
		!strings.HasSuffix(prompts[0], "\n\nPOST_FALLBACK_MOVE_PROMPT") {
		t.Fatalf("expected portable handoff fallback on wt1->wt2 move, got:\n%v", prompts)
	}

	// Active-turn busy guard on MoveWorktree.
	latestHandle.SetHoldTurn(true)
	var held daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "busy move turn",
		},
	}, &held); err != nil {
		t.Fatalf("held turn.start: %v", err)
	}
	busyErr := cli.Call(ctx, protocol.MethodSessionMoveWorktree, protocol.MoveSessionWorktreeParams{
		SessionID:  sess.ID,
		WorktreeID: wt1.ID,
	}, nil)
	assertRPCError(t, busyErr, protocol.CodeConflict, protocol.ErrSessionBusy)
	latestHandle.ReleaseTurn(held.TurnID)
	latestHandle.SetHoldTurn(false)
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, held.TurnID)
}

// -----------------------------------------------------------------------------
// 5. Child-to-Parent Merge-Back (Delta Since fork_base_seq, Worklog, Idempotency)
// -----------------------------------------------------------------------------

func TestSessionMergeBack_DeltaCursorAndIdempotency(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvCodex := newHandoffRecordingDriver(protocol.HarnessCodex, true)
	drvOMP := newHandoffRecordingDriver(protocol.HarnessOMP, true)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvCodex, drvOMP},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// Parent runs Turn 1.
	var parent protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "parent-main-thread",
		Harness:   protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("session.create(parent): %v", err)
	}
	var pTurn1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "PARENT_PRE_FORK_WORK",
		},
	}, &pTurn1); err != nil {
		t.Fatalf("parent turn.start: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, pTurn1.TurnID)

	// Root session cannot be merged back.
	rootErr := cli.Call(ctx, protocol.MethodSessionMergeBack, protocol.MergeBackSessionParams{
		ChildSessionID: parent.ID,
	}, nil)
	assertRPCError(t, rootErr, protocol.CodeInvalidParams, protocol.ErrInvalidParams)

	// Fork parent -> child on OMP.
	var child protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionFork, protocol.ForkSessionParams{
		SessionID:     parent.ID,
		Title:         "child-research-branch",
		TargetHarness: protocol.HarnessOMP,
	}, &child); err != nil {
		t.Fatalf("session.fork(child): %v", err)
	}

	// Child runs post-fork Turn 2 and emits an edit worklog.
	var cTurn1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: child.ID,
			Prompt:    "CHILD_POST_FORK_DISCOVERY_1",
		},
	}, &cTurn1); err != nil {
		t.Fatalf("child turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, child.ID, cTurn1.TurnID)
	if _, err := srv.Store().AppendEvent(ctx, child.ID, cTurn1.TurnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "wl_child_edit_1",
		Kind:      "edit",
		Title:     "Implemented cache",
		FilePaths: []string{"internal/cache/cache.go"},
		Additions: 30,
		Deletions: 2,
		Status:    "done",
	}); err != nil {
		t.Fatalf("append child worklog: %v", err)
	}

	// Merge back (queued for parent's next turn).
	var mb1 protocol.MergeBackSessionResult
	if err := cli.Call(ctx, protocol.MethodSessionMergeBack, protocol.MergeBackSessionParams{
		ChildSessionID: child.ID,
		Note:           "Ready for parent review",
		StartTurn:      false,
	}, &mb1); err != nil {
		t.Fatalf("session.merge_back #1: %v", err)
	}
	if mb1.ParentSessionID != parent.ID || mb1.ChildSessionID != child.ID || !mb1.QueuedForNextTurn || mb1.TurnID != "" {
		t.Fatalf("unexpected merge_back #1 result: %+v", mb1)
	}
	if mb1.Handoff.Mode != daemon.HandoffModeMergeBack ||
		!strings.Contains(mb1.Handoff.PromptText, "CHILD_POST_FORK_DISCOVERY_1") ||
		!strings.Contains(mb1.Handoff.PromptText, "Ready for parent review") ||
		!slices.Contains(mb1.Handoff.ChangedFiles, "internal/cache/cache.go") ||
		strings.Contains(mb1.Handoff.PromptText, "[user] PARENT_PRE_FORK_WORK") {
		t.Fatalf("unexpected merge_back #1 handoff packet:\n%+v", mb1.Handoff)
	}

	// Verify parent worklog entry & merge_back:<childID> memory record.
	repParent, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: parent.ID, Limit: 500})
	if err != nil {
		t.Fatalf("ReplayEvents(parent): %v", err)
	}
	foundMergeWL := false
	for _, ev := range repParent.Events {
		if ev.Type == protocol.EventWorkLogEntry {
			var wl protocol.WorkLogPayload
			_ = json.Unmarshal(ev.Payload, &wl)
			if wl.Kind == "subagent" && strings.HasPrefix(wl.EntryID, "mergeback-"+child.ID+"-") &&
				strings.Contains(wl.Title, child.Title) {
				foundMergeWL = true
			}
		}
	}
	if !foundMergeWL {
		t.Fatal("expected subagent mergeback EventWorkLogEntry on parent")
	}

	var parentMems []protocol.MemoryRecord
	if err := cli.Call(ctx, protocol.MethodMemoryList, protocol.MemoryListParams{
		ProjectID: openRes.ID,
		SessionID: parent.ID,
		Scope:     "session",
	}, &parentMems); err != nil {
		t.Fatalf("memory.list(parent): %v", err)
	}
	foundMergeMem := false
	for _, m := range parentMems {
		if m.Key == "merge_back:"+child.ID {
			foundMergeMem = true
		}
	}
	if !foundMergeMem {
		t.Fatalf("expected merge_back:%s in memory.list, got %+v", child.ID, parentMems)
	}

	// Parent's next turn consumes the queued merge-back handoff.
	var pTurn2 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "PARENT_INTEGRATE_PROMPT",
		},
	}, &pTurn2); err != nil {
		t.Fatalf("parent turn.start #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, pTurn2.TurnID)

	_, _, parentHandles := drvCodex.Snapshot()
	parentPrompts := parentHandles[0].ReceivedPrompts()
	if len(parentPrompts) != 2 ||
		!strings.Contains(parentPrompts[1], `mode="merge_back"`) ||
		!strings.Contains(parentPrompts[1], "CHILD_POST_FORK_DISCOVERY_1") ||
		!strings.HasSuffix(parentPrompts[1], "\n\nPARENT_INTEGRATE_PROMPT") {
		t.Fatalf("parent turn #2 did not consume merge_back handoff properly:\n%v", parentPrompts)
	}

	// Second immediate merge_back with no new child events -> idempotent cursor (0 items, empty PromptText).
	var mb2 protocol.MergeBackSessionResult
	if err := cli.Call(ctx, protocol.MethodSessionMergeBack, protocol.MergeBackSessionParams{
		ChildSessionID: child.ID,
	}, &mb2); err != nil {
		t.Fatalf("session.merge_back #2 (idempotent): %v", err)
	}
	if mb2.Handoff.IncludedItems != 0 || mb2.Handoff.PromptText != "" || mb2.QueuedForNextTurn {
		t.Fatalf("expected empty idempotent merge_back #2, got %+v", mb2)
	}

	// Child runs Turn 3, then merge_back with StartTurn: true -> starts parent turn immediately with ONLY Turn 3 delta!
	var cTurn2 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: child.ID,
			Prompt:    "CHILD_POST_FORK_DISCOVERY_2",
		},
	}, &cTurn2); err != nil {
		t.Fatalf("child turn.start #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, child.ID, cTurn2.TurnID)

	var mb3 protocol.MergeBackSessionResult
	if err := cli.Call(ctx, protocol.MethodSessionMergeBack, protocol.MergeBackSessionParams{
		ChildSessionID: child.ID,
		Note:           "Second delta",
		StartTurn:      true,
	}, &mb3); err != nil {
		t.Fatalf("session.merge_back #3 (StartTurn=true): %v", err)
	}
	if mb3.TurnID == "" || mb3.QueuedForNextTurn {
		t.Fatalf("expected immediate turn on parent for StartTurn=true, got %+v", mb3)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, mb3.TurnID)

	parentPrompts = parentHandles[0].ReceivedPrompts()
	if len(parentPrompts) != 3 ||
		!strings.Contains(parentPrompts[2], "CHILD_POST_FORK_DISCOVERY_2") ||
		strings.Contains(parentPrompts[2], "CHILD_POST_FORK_DISCOVERY_1") {
		t.Fatalf("expected third merge_back turn to include ONLY Turn 3 delta, got:\n%s", parentPrompts[2])
	}

	// Active-turn guard on child blocks merge_back with ErrSessionBusy.
	_, _, childHandles := drvOMP.Snapshot()
	childHandles[0].SetHoldTurn(true)
	var heldChild daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: child.ID,
			Prompt:    "busy child turn",
		},
	}, &heldChild); err != nil {
		t.Fatalf("held child turn.start: %v", err)
	}
	busyErr := cli.Call(ctx, protocol.MethodSessionMergeBack, protocol.MergeBackSessionParams{
		ChildSessionID: child.ID,
	}, nil)
	assertRPCError(t, busyErr, protocol.CodeConflict, protocol.ErrSessionBusy)
	childHandles[0].ReleaseTurn(heldChild.TurnID)
	childHandles[0].SetHoldTurn(false)
	waitForTurnCompletedEvent(t, ctx, srv, child.ID, heldChild.TurnID)
}

// -----------------------------------------------------------------------------
// 6. Shared-Worktree Diff Fan-Out Across Sibling Sessions
// -----------------------------------------------------------------------------

func TestSharedWorktreeDiffFanOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repo := initGitRepo(t)
	wtMgr := worktree.NewManager("")
	drv := newHandoffRecordingDriver(protocol.HarnessCodex, true)
	drv.SetOnTurnStart(func(h *handoffRecordingHandle, _ adapter.TurnRequest) {
		// Mutate README.md in the session's worktree before EventTurnCompleted triggers background diff refresh.
		readmePath := filepath.Join(h.cfg.WorktreePath, "README.md")
		_ = os.WriteFile(readmePath, []byte("alpha\nbeta-fanout-edited\ngamma\n"), 0o644)
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:     []adapter.Driver{drv},
		WorktreeMgr: wtMgr,
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var wt1, wt2 protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: openRes.ID,
		Branch:    "feat/fanout-wt1",
	}, &wt1); err != nil {
		t.Fatalf("worktree.create wt1: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: openRes.ID,
		Branch:    "feat/fanout-wt2",
	}, &wt2); err != nil {
		t.Fatalf("worktree.create wt2: %v", err)
	}

	// Create Session A & Sibling Session B on wt1, Archived Session C on wt1, and Session D on wt2.
	var sessA, sessB, sessC, sessD protocol.Session
	for _, spec := range []struct {
		dst   *protocol.Session
		wtID  string
		title string
	}{
		{&sessA, wt1.ID, "wt1-session-A"},
		{&sessB, wt1.ID, "wt1-sibling-B"},
		{&sessC, wt1.ID, "wt1-archived-C"},
		{&sessD, wt2.ID, "wt2-other-D"},
	} {
		if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID:  openRes.ID,
			WorktreeID: spec.wtID,
			Title:      spec.title,
			Harness:    protocol.HarnessCodex,
		}, spec.dst); err != nil {
			t.Fatalf("session.create %s: %v", spec.title, err)
		}
	}
	if err := cli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{
		SessionID: sessC.ID,
	}, nil); err != nil {
		t.Fatalf("session.archive C: %v", err)
	}

	// Subscribe to all events before running turn on A.
	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "modify README in shared worktree",
		},
	}, &turnRes); err != nil {
		t.Fatalf("turn.start A: %v", err)
	}

	gotDiffA := false
	gotDiffB := false
	deadline := time.After(6 * time.Second)
	for !(gotDiffA && gotDiffB) {
		select {
		case env := <-cli.eventsCh:
			if env.Type != protocol.EventDiffUpdated {
				continue
			}
			var diff protocol.DiffUpdatedPayload
			if json.Unmarshal(env.Payload, &diff) != nil {
				continue
			}
			if !strings.Contains(diff.Patch, "+beta-fanout-edited") {
				continue
			}
			switch env.SessionID {
			case sessA.ID:
				gotDiffA = true
			case sessB.ID:
				gotDiffB = true
			case sessC.ID:
				t.Fatalf("archived session C should NOT receive EventDiffUpdated")
			case sessD.ID:
				t.Fatalf("different-worktree session D should NOT receive EventDiffUpdated")
			}
		case <-deadline:
			t.Fatalf("timed out waiting for shared-worktree EventDiffUpdated fan-out: gotA=%v gotB=%v", gotDiffA, gotDiffB)
		}
	}

	// Also verify SQLite persistence: B has EventDiffUpdated, while C and D do not.
	for _, check := range []struct {
		id       string
		wantDiff bool
	}{
		{sessA.ID, true},
		{sessB.ID, true},
		{sessC.ID, false},
		{sessD.ID, false},
	} {
		rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: check.id, Limit: 100})
		if err != nil {
			t.Fatalf("ReplayEvents(%s): %v", check.id, err)
		}
		hasDiff := false
		for _, ev := range rep.Events {
			if ev.Type == protocol.EventDiffUpdated {
				hasDiff = true
			}
		}
		if hasDiff != check.wantDiff {
			t.Fatalf("session %s EventDiffUpdated=%v, want %v", check.id, hasDiff, check.wantDiff)
		}
	}
}

// -----------------------------------------------------------------------------
// 7. Memory RPCs (Filtering + Reserved Key Write Protection) & Handoff Preview
// -----------------------------------------------------------------------------

func TestMemoryRPCsAndHandoffPreview(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvCodex := newHandoffRecordingDriver(protocol.HarnessCodex, true)
	drvOMP := newHandoffRecordingDriver(protocol.HarnessOMP, true)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvCodex, drvOMP},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "memory-preview-thread",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Run two turns so internal runtime keys (resume_token, resume_token:codex, handoff_cursor:codex) are populated.
	var t1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "FIRST_PREVIEW_TURN"},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t1.TurnID)
	afterTurn1Seq := srv.Store().CurrentSeq()

	var t2 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "SECOND_PREVIEW_TURN"},
	}, &t2); err != nil {
		t.Fatalf("turn.start #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2.TurnID)

	// 7a. memory.upsert rejects ALL reserved internal keys with CodePolicyViolation / ErrInvalidParams.
	reservedKeys := []string{
		"resume_token",
		"resume_token:codex",
		"handoff_cursor:codex",
		"pending_handoff",
		"fork_base_seq",
		"merge_back_cursor",
	}
	for _, key := range reservedKeys {
		err := cli.Call(ctx, protocol.MethodMemoryUpsert, protocol.MemoryUpsertParams{
			ProjectID: openRes.ID,
			SessionID: sess.ID,
			Scope:     "session",
			Key:       key,
			Content:   "malicious overwrite",
		}, nil)
		assertRPCError(t, err, protocol.CodePolicyViolation, protocol.ErrInvalidParams)
	}

	// 7b. memory.upsert succeeds for normal user keys across project/session/preference scopes.
	var recProj, recSess protocol.MemoryRecord
	if err := cli.Call(ctx, protocol.MethodMemoryUpsert, protocol.MemoryUpsertParams{
		ProjectID: openRes.ID,
		Scope:     "project",
		Key:       "architecture_note",
		Content:   "Zero WebView, pure MyGo native UI",
		Tags:      []string{"architecture"},
	}, &recProj); err != nil {
		t.Fatalf("memory.upsert(project): %v", err)
	}
	if recProj.ID == "" || recProj.Key != "architecture_note" {
		t.Fatalf("unexpected project MemoryRecord: %+v", recProj)
	}

	if err := cli.Call(ctx, protocol.MethodMemoryUpsert, protocol.MemoryUpsertParams{
		ProjectID: openRes.ID,
		SessionID: sess.ID,
		Scope:     "session",
		Key:       "user_goal",
		Content:   "Ship V2 orchestration",
		Tags:      []string{"goal"},
	}, &recSess); err != nil {
		t.Fatalf("memory.upsert(session): %v", err)
	}

	// 7c. memory.list filters out ALL internal runtime keys and supports SessionID / Scope filtering.
	var allMems []protocol.MemoryRecord
	if err := cli.Call(ctx, protocol.MethodMemoryList, protocol.MemoryListParams{
		ProjectID: openRes.ID,
	}, &allMems); err != nil {
		t.Fatalf("memory.list(all): %v", err)
	}
	if len(allMems) != 2 {
		t.Fatalf("expected exactly 2 user memories (no internal runtime keys), got %+v", allMems)
	}
	for _, m := range allMems {
		if m.Key == "resume_token" || strings.HasPrefix(m.Key, "resume_token:") || strings.HasPrefix(m.Key, "handoff_cursor:") {
			t.Fatalf("memory.list leaked internal key %q", m.Key)
		}
	}

	var sessMems []protocol.MemoryRecord
	if err := cli.Call(ctx, protocol.MethodMemoryList, protocol.MemoryListParams{
		ProjectID: openRes.ID,
		SessionID: sess.ID,
		Scope:     "session",
	}, &sessMems); err != nil {
		t.Fatalf("memory.list(session): %v", err)
	}
	if len(sessMems) != 1 || sessMems[0].Key != "user_goal" {
		t.Fatalf("unexpected session-filtered memory.list: %+v", sessMems)
	}

	// 7d. session.handoff_preview supports full preview, explicit after_seq delta, and token_cap clamping.
	var fullPreview protocol.ContextHandoffPacket
	if err := cli.Call(ctx, protocol.MethodSessionHandoffPreview, protocol.HandoffPreviewParams{
		SessionID:     sess.ID,
		TargetHarness: protocol.HarnessOMP,
		TokenCap:      2048,
	}, &fullPreview); err != nil {
		t.Fatalf("session.handoff_preview(full): %v", err)
	}
	if fullPreview.Mode != daemon.HandoffModeFull ||
		fullPreview.TokenCap != 2048 ||
		!strings.Contains(fullPreview.PromptText, "FIRST_PREVIEW_TURN") ||
		!strings.Contains(fullPreview.PromptText, "SECOND_PREVIEW_TURN") {
		t.Fatalf("unexpected full preview packet: %+v", fullPreview)
	}

	var deltaPreview protocol.ContextHandoffPacket
	if err := cli.Call(ctx, protocol.MethodSessionHandoffPreview, protocol.HandoffPreviewParams{
		SessionID:     sess.ID,
		TargetHarness: protocol.HarnessOMP,
		AfterSeq:      afterTurn1Seq,
	}, &deltaPreview); err != nil {
		t.Fatalf("session.handoff_preview(delta): %v", err)
	}
	if deltaPreview.Mode != daemon.HandoffModeDelta ||
		deltaPreview.OriginalRequest != "FIRST_PREVIEW_TURN" ||
		strings.Contains(deltaPreview.PromptText, "[user] FIRST_PREVIEW_TURN") ||
		!strings.Contains(deltaPreview.PromptText, "SECOND_PREVIEW_TURN") {
		t.Fatalf("unexpected delta preview packet: %+v", deltaPreview)
	}
}
