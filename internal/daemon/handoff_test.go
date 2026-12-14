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
	handles      []*handoffRecordingHandle
	onTurnStart  func(*handoffRecordingHandle, adapter.TurnRequest)
}

var _ adapter.Driver = (*handoffRecordingDriver)(nil)

func newHandoffRecordingDriver(kind protocol.HarnessKind) *handoffRecordingDriver {
	return &handoffRecordingDriver{
		kind: kind,
		caps: protocol.Capabilities{
			CanSteer:            true,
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

func (d *handoffRecordingDriver) Snapshot() (startCalls []adapter.SessionConfig, handles []*handoffRecordingHandle) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.startCalls), slices.Clone(d.handles)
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
		st := openTestStore(t)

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

	drvA := newHandoffRecordingDriver(protocol.HarnessCodex)
	drvB := newHandoffRecordingDriver(protocol.HarnessOMP)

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
	_, handlesA := drvA.Snapshot()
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
	startCallsB, handlesB := drvB.Snapshot()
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

	startCallsA, handlesA := drvA.Snapshot()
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

	startCallsA, _ = drvA.Snapshot()
	if len(startCallsA) != 3 || startCallsA[2].ResumeToken != origTokenA {
		t.Fatalf("expected lazy resume of A with %q after rollback, got %+v", origTokenA, startCallsA)
	}
}

// -----------------------------------------------------------------------------
// 3. Auto-Worktree Branch Creation (skein/<hex>) on worktree.create & session.create
// -----------------------------------------------------------------------------

func TestAutoWorktreeBranchCreation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvCodex := newHandoffRecordingDriver(protocol.HarnessCodex)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvCodex},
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
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:      openRes.ID,
		CreateWorktree: true,
		Title:          "auto-wt-thread",
		Harness:        protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create(CreateWorktree): %v", err)
	}
	if sess.WorktreeID == "" {
		t.Fatalf("unexpected session without WorktreeID: %+v", sess)
	}
	sessWT, err := srv.Store().GetWorktree(ctx, sess.WorktreeID)
	if err != nil {
		t.Fatalf("GetWorktree(session): %v", err)
	}
	if !skeinBranchRE.MatchString(sessWT.Branch) {
		t.Fatalf("session.create auto worktree branch = %q, want skein/<8-hex>", sessWT.Branch)
	}
	if _, statErr := os.Stat(sessWT.Path); statErr != nil {
		t.Fatalf("expected session worktree path %q to exist on disk: %v", sessWT.Path, statErr)
	}
	startCalls, _ := drvCodex.Snapshot()
	if len(startCalls) != 1 || startCalls[0].WorktreePath != sessWT.Path {
		t.Fatalf("StartSession WorktreePath mismatch: calls=%+v want=%q", startCalls, sessWT.Path)
	}
}

// -----------------------------------------------------------------------------
// 4. Worktree Migration (Main -> New Worktree, Worktree -> Worktree + Fallback + Busy Guard)
// -----------------------------------------------------------------------------

func TestSessionMoveWorktree_MainToNewAndBetweenWorktrees(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newHandoffRecordingDriver(protocol.HarnessCodex)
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

	_, handles := drv.Snapshot()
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
	if moved1.SourceContext == nil ||
		moved1.SourceContext.Branch != "feat/move-one" ||
		moved1.SourceContext.WorktreePath != wt1.Path ||
		moved1.SourceContext.HeadSHA != wt1.HeadCommit ||
		moved1.SourceContext.RepoRoot != openRes.RootPath {
		t.Fatalf("moved1.SourceContext mismatch: got %+v, want branch=feat/move-one path=%q head=%q root=%q",
			moved1.SourceContext, wt1.Path, wt1.HeadCommit, openRes.RootPath)
	}
	var persisted1 protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionGet, daemon.SessionIDParams{SessionID: sess.ID}, &persisted1); err != nil {
		t.Fatalf("session.get after move #1: %v", err)
	}
	if persisted1.SourceContext == nil ||
		persisted1.SourceContext.Branch != "feat/move-one" ||
		persisted1.SourceContext.WorktreePath != wt1.Path ||
		persisted1.SourceContext.HeadSHA != wt1.HeadCommit {
		t.Fatalf("persisted session SourceContext after move #1 mismatch: %+v", persisted1.SourceContext)
	}
	startCalls, handles := drv.Snapshot()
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
	if moved2.SourceContext == nil ||
		moved2.SourceContext.Branch != "feat/move-two" ||
		moved2.SourceContext.WorktreePath != wt2.Path ||
		moved2.SourceContext.HeadSHA != wt2.HeadCommit ||
		moved2.SourceContext.RepoRoot != openRes.RootPath {
		t.Fatalf("moved2.SourceContext mismatch: got %+v, want branch=feat/move-two path=%q head=%q root=%q",
			moved2.SourceContext, wt2.Path, wt2.HeadCommit, openRes.RootPath)
	}
	var persisted2 protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionGet, daemon.SessionIDParams{SessionID: sess.ID}, &persisted2); err != nil {
		t.Fatalf("session.get after move #2: %v", err)
	}
	if persisted2.SourceContext == nil ||
		persisted2.SourceContext.Branch != "feat/move-two" ||
		persisted2.SourceContext.WorktreePath != wt2.Path ||
		persisted2.SourceContext.HeadSHA != wt2.HeadCommit {
		t.Fatalf("persisted session SourceContext after move #2 mismatch: %+v", persisted2.SourceContext)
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

	_, handles = drv.Snapshot()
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
// 5. Shared-Worktree Diff Fan-Out Across Sibling Sessions
// -----------------------------------------------------------------------------

func TestSharedWorktreeDiffFanOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repo := initGitRepo(t)
	wtMgr := worktree.NewManager("")
	drv := newHandoffRecordingDriver(protocol.HarnessCodex)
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

	drvCodex := newHandoffRecordingDriver(protocol.HarnessCodex)
	drvOMP := newHandoffRecordingDriver(protocol.HarnessOMP)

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

func TestLogTurnStartedRecordsPerTurnHarnessAcrossSwitchAndPaths(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// drvA (codex): emits EventTurnStarted directly from the adapter (customPayload without Harness).
	drvA := newHandoffRecordingDriver(protocol.HarnessCodex)
	drvA.SetOnTurnStart(func(h *handoffRecordingHandle, req adapter.TurnRequest) {
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnStarted, req.TurnID, protocol.TurnStartedPayload{
			TurnID:      req.TurnID,
			Prompt:      req.Prompt,
			Attachments: req.Attachments,
		})
	})
	// drvB (omp): on Turn 2a (with handoff) emits EventTurnStarted with echoed handoff XML so
	// logTurnStarted rewrites it; on Turn 2b uses daemon default payload.
	var ompEmitCustom atomic.Bool
	ompEmitCustom.Store(true)
	drvB := newHandoffRecordingDriver(protocol.HarnessOMP)
	drvB.SetOnTurnStart(func(h *handoffRecordingHandle, req adapter.TurnRequest) {
		if ompEmitCustom.Load() {
			_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnStarted, req.TurnID, protocol.TurnStartedPayload{
				TurnID:      req.TurnID,
				Prompt:      req.Prompt,
				Attachments: req.Attachments,
			})
		}
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvA, drvB},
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
		Title:     "per-turn-harness-test",
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5-codex",
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Turn 1 on codex (adapter-emitted non-handoff custom payload).
	var t1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "turn-1-codex"},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t1.TurnID)

	// Switch codex -> omp.
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessOMP,
		Model:     "claude-sonnet-4",
	}, nil); err != nil {
		t.Fatalf("session.set_harness: %v", err)
	}

	// Turn 2a on omp (handoff-rewritten custom payload).
	var t2a daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "turn-2a-omp-handoff"},
	}, &t2a); err != nil {
		t.Fatalf("turn.start #2a: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2a.TurnID)

	// Turn 2b on omp (daemon default payload).
	ompEmitCustom.Store(false)
	var t2b daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "turn-2b-omp-default"},
	}, &t2b); err != nil {
		t.Fatalf("turn.start #2b: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2b.TurnID)

	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID, Limit: 200})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}

	harnessByTurn := make(map[string]protocol.HarnessKind)
	promptByTurn := make(map[string]string)
	for _, ev := range rep.Events {
		if ev.Type != protocol.EventTurnStarted {
			continue
		}
		var p protocol.TurnStartedPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatalf("unmarshal EventTurnStarted (%s): %v", ev.TurnID, err)
		}
		harnessByTurn[ev.TurnID] = p.Harness
		promptByTurn[ev.TurnID] = p.Prompt
	}

	if harnessByTurn[t1.TurnID] != protocol.HarnessCodex {
		t.Fatalf("Turn 1 (adapter-emitted non-handoff) harness = %q, want %q", harnessByTurn[t1.TurnID], protocol.HarnessCodex)
	}
	if harnessByTurn[t2a.TurnID] != protocol.HarnessOMP || promptByTurn[t2a.TurnID] != "turn-2a-omp-handoff" {
		t.Fatalf("Turn 2a (handoff rewritten) harness=%q prompt=%q, want omp / turn-2a-omp-handoff",
			harnessByTurn[t2a.TurnID], promptByTurn[t2a.TurnID])
	}
	if harnessByTurn[t2b.TurnID] != protocol.HarnessOMP {
		t.Fatalf("Turn 2b (daemon default payload) harness = %q, want %q", harnessByTurn[t2b.TurnID], protocol.HarnessOMP)
	}
}

func TestSessionEventSinkMergesPartialSessionUpdatedAndWorktreeListPreservesCustomName(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newHandoffRecordingDriver(protocol.HarnessCodex)
	drv.SetOnTurnStart(func(h *handoffRecordingHandle, _ adapter.TurnRequest) {
		// Emit a partial adapter EventSessionUpdated (omitting ProjectID, WorktreeID, HostID, SourceContext, CreatedAt).
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventSessionUpdated, "", protocol.Session{
			ID:     h.cfg.SessionID,
			Title:  "Adapter Retitled Thread",
			Model:  "gpt-5.4-codex",
			Status: protocol.SessionRunning,
		})
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// 1. Verify worktree.list preserves custom worktree Name distinct from filepath.Base(path).
	customDir := filepath.Join(t.TempDir(), "wt-dir-leaf")
	var customWT protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID:   openRes.ID,
		Name:        "Custom Display Name",
		Branch:      "feat/custom-name",
		WorktreeDir: customDir,
	}, &customWT); err != nil {
		t.Fatalf("worktree.create: %v", err)
	}
	if customWT.Name != "Custom Display Name" {
		t.Fatalf("worktree.create Name = %q, want %q", customWT.Name, "Custom Display Name")
	}

	var listedWTs []protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: openRes.ID}, &listedWTs); err != nil {
		t.Fatalf("worktree.list: %v", err)
	}
	foundCustom := false
	for _, wt := range listedWTs {
		if wt.ID == customWT.ID {
			foundCustom = true
			if wt.Name != "Custom Display Name" {
				t.Fatalf("worktree.list overwrote custom Name: got %q, want %q", wt.Name, "Custom Display Name")
			}
		}
	}
	if !foundCustom {
		t.Fatalf("custom worktree %q missing from worktree.list: %+v", customWT.ID, listedWTs)
	}

	// 2. Create session in customWT and subscribe before running a turn that emits a partial EventSessionUpdated.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: customWT.ID,
		Title:      "initial-title",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5-codex",
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if sess.SourceContext == nil || sess.SourceContext.Branch != "feat/custom-name" {
		t.Fatalf("expected initial SourceContext on feat/custom-name, got %+v", sess.SourceContext)
	}

	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "Trigger partial EventSessionUpdated",
		},
	}, &turnRes); err != nil {
		t.Fatalf("turn.start: %v", err)
	}

	var liveUpdated *protocol.Session
	deadline := time.After(5 * time.Second)
	for liveUpdated == nil {
		select {
		case env := <-cli.eventsCh:
			if env.Type == protocol.EventSessionUpdated && env.SessionID == sess.ID {
				var got protocol.Session
				if err := json.Unmarshal(env.Payload, &got); err != nil {
					t.Fatalf("unmarshal live EventSessionUpdated: %v", err)
				}
				liveUpdated = &got
			}
		case <-deadline:
			t.Fatal("timed out waiting for live merged EventSessionUpdated")
		}
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, turnRes.TurnID)

	assertMergedSession := func(label string, got protocol.Session) {
		t.Helper()
		if got.ProjectID != openRes.ID {
			t.Fatalf("%s ProjectID = %q, want %q", label, got.ProjectID, openRes.ID)
		}
		if got.WorktreeID != customWT.ID {
			t.Fatalf("%s WorktreeID = %q, want %q", label, got.WorktreeID, customWT.ID)
		}
		if got.HostID != sess.HostID || got.HostID == "" {
			t.Fatalf("%s HostID = %q, want %q", label, got.HostID, sess.HostID)
		}
		if got.Title != "Adapter Retitled Thread" || got.Model != "gpt-5.4-codex" || got.Status != protocol.SessionRunning {
			t.Fatalf("%s merged fields mismatch: title=%q model=%q status=%q", label, got.Title, got.Model, got.Status)
		}
		if got.SourceContext == nil || got.SourceContext.Branch != "feat/custom-name" || got.SourceContext.WorktreePath != customWT.Path {
			t.Fatalf("%s lost SourceContext: %+v", label, got.SourceContext)
		}
		if got.CreatedAt.IsZero() {
			t.Fatalf("%s lost CreatedAt", label)
		}
	}
	assertMergedSession("live EventHub EventSessionUpdated", *liveUpdated)

	// Verify SQLite event log also stored the complete merged EventSessionUpdated payload.
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID, Limit: 100})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	var replayedUpdated *protocol.Session
	for _, ev := range rep.Events {
		if ev.Type == protocol.EventSessionUpdated {
			var got protocol.Session
			if err := json.Unmarshal(ev.Payload, &got); err != nil {
				t.Fatalf("unmarshal replayed EventSessionUpdated: %v", err)
			}
			replayedUpdated = &got
		}
	}
	if replayedUpdated == nil {
		t.Fatal("missing EventSessionUpdated in SQLite event replay")
	}
	assertMergedSession("replayed SQLite EventSessionUpdated", *replayedUpdated)
}

func TestContextHandoffNormalizesAndDeduplicatesWindowsPaths(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	const winRepo = `C:\Users\dev\skein`
	proj := protocol.Project{
		ID:       "proj_hf_win",
		HostID:   "local",
		Name:     "skein",
		RootPath: winRepo,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:        "sess_hf_win",
		ProjectID: proj.ID,
		HostID:    "local",
		Title:     "win-handoff",
		Harness:   protocol.HarnessCodex,
		SourceContext: &protocol.SessionSourceContext{
			WorktreePath: winRepo,
			RepoRoot:     winRepo,
		},
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1", Prompt: "Fix Windows path deduplication",
	})
	_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc_1",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
		Locations: []protocol.FileLocation{
			{Path: `C:\Users\dev\skein\internal\daemon\peer_presence.go`},
			{Path: `/C:/Users/dev/skein/internal/daemon/peer_presence.go`},
			{Path: `file:///C:/Users/dev/skein/internal/daemon/peer_presence.go`},
			{Path: `internal/daemon/peer_presence.go`},
			{Path: `C:\Users\dev\.gemini\notes.md`},
			{Path: `/C:/Users/dev/.gemini/notes.md`},
			{Path: `c:\Users\dev\.gemini\notes.md`},
		},
	})
	_, _ = st.AppendEvent(ctx, sess.ID, "t1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "wl_1",
		Kind:      "edit",
		Title:     "Edited relative path",
		FilePaths: []string{"/C:/Users/dev/skein/internal/daemon/peer_presence.go", "pkg/already_relative.go"},
		Status:    "done",
	})

	pkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
		SourceSessionID: sess.ID,
		SourceHarness:   protocol.HarnessCodex,
		TargetHarness:   protocol.HarnessOMP,
		Mode:            daemon.HandoffModeFull,
	})
	if err != nil {
		t.Fatalf("BuildContextHandoff: %v", err)
	}

	want := []string{
		"internal/daemon/peer_presence.go",
		"C:/Users/dev/.gemini/notes.md",
		"pkg/already_relative.go",
	}
	if !slices.Equal(pkt.ChangedFiles, want) {
		t.Fatalf("ChangedFiles = %v, want %v", pkt.ChangedFiles, want)
	}
	if strings.Contains(pkt.PromptText, "/C:/") {
		t.Fatalf("handoff PromptText leaked unnormalized /C:/ path:\n%s", pkt.PromptText)
	}
}
