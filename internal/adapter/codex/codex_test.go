package codex_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/adapter/codex"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestMain(m *testing.M) {
	// Intercept mock `codex --version` and `codex app-server ...` subprocess invocations
	// before Go's test flag parser runs. Works identically across Windows, macOS, and Linux.
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "--version":
			_, _ = fmt.Fprintln(os.Stdout, "codex-cli 0.172.0")
			os.Exit(0)
		case "app-server":
			os.Exit(runMockCodexAppServer(os.Args[1:]))
		}
	}
	if os.Getenv("SKEIN_TEST_CODEX_HELPER") == "1" {
		os.Exit(runMockCodexAppServer([]string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"}))
	}
	os.Exit(m.Run())
}

// TestHelperCodexServer is the cross-platform mock `codex app-server` entrypoint
// invoked via os.Args[0] during unit tests.
func TestHelperCodexServer(t *testing.T) {
	if os.Getenv("SKEIN_TEST_CODEX_HELPER") != "1" {
		return
	}
	code := runMockCodexAppServer([]string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"})
	if code != 0 {
		t.Fatalf("mock codex server exited with %d", code)
	}
}

// --- Recorded Event Sink & Configurable Approval Gate ---

type recordedEvent struct {
	Type    protocol.EventType
	TurnID  string
	Payload any
}

type recordingSink struct {
	mu       sync.Mutex
	events   []recordedEvent
	notifyCh chan struct{}
}

func newRecordingSink() *recordingSink {
	return &recordingSink{
		notifyCh: make(chan struct{}, 1),
	}
}

func (s *recordingSink) Emit(_ context.Context, typ protocol.EventType, turnID string, payload any) error {
	s.mu.Lock()
	s.events = append(s.events, recordedEvent{
		Type:    typ,
		TurnID:  turnID,
		Payload: payload,
	})
	s.mu.Unlock()
	select {
	case s.notifyCh <- struct{}{}:
	default:
	}
	return nil
}

func (s *recordingSink) snapshot() []recordedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]recordedEvent, len(s.events))
	copy(out, s.events)
	return out
}

func (s *recordingSink) waitFor(t *testing.T, timeout time.Duration, pred func([]recordedEvent) bool) []recordedEvent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		snap := s.snapshot()
		if pred(snap) {
			return snap
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			t.Fatalf("timed out waiting for expected events; got %d events: %v", len(snap), summarizeEvents(snap))
		}
		select {
		case <-s.notifyCh:
		case <-time.After(min(rem, 25*time.Millisecond)):
		}
	}
}

func summarizeEvents(evs []recordedEvent) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		if se, ok := ev.Payload.(protocol.SessionErrorPayload); ok {
			out = append(out, fmt.Sprintf("%s(turn=%s, err=%s, args=%v)", ev.Type, ev.TurnID, se.Error.Message, se.Error.Args))
			continue
		}
		out = append(out, fmt.Sprintf("%s(turn=%s)", ev.Type, ev.TurnID))
	}
	return out
}

type funcApprovalGate struct {
	fn func(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error)
}

func (g funcApprovalGate) RequestApproval(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
	return g.fn(ctx, req)
}

func testExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

// --- Unit & Integration Tests ---

func TestDriverProbeAvailableAndMissing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	drv := codex.NewDriver(testExecutable(t))
	if drv.Kind() != protocol.HarnessCodex {
		t.Fatalf("expected HarnessCodex, got %q", drv.Kind())
	}

	info, err := drv.Probe(ctx)
	if err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if !info.Available {
		t.Fatal("expected Available = true for test executable")
	}
	if info.Version != "0.172.0" {
		t.Fatalf("expected parsed version 0.172.0, got %q", info.Version)
	}
	wantCaps := protocol.Capabilities{
		CanSteer:            true,
		CanFork:             true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	if info.Capabilities != wantCaps {
		t.Fatalf("expected all 7 capabilities true, got %+v", info.Capabilities)
	}
	if len(info.Models) == 0 || info.Models[0].ID != "gpt-5.3-codex" || !info.Models[0].Default || info.Models[0].Provider != "OpenAI" || len(info.Models[0].Efforts) == 0 {
		t.Fatalf("expected curated codex models on Probe, got %+v", info.Models)
	}

	missingPath := filepath.Join(t.TempDir(), "does-not-exist-codex.exe")
	missingDrv := codex.NewDriver(missingPath)
	missingInfo, err := missingDrv.Probe(ctx)
	if err != nil {
		t.Fatalf("Probe for missing binary returned error: %v", err)
	}
	if missingInfo.Available {
		t.Fatal("expected Available = false when codex binary is missing")
	}
	if missingInfo.Capabilities != wantCaps {
		t.Fatalf("expected static capabilities preserved when unavailable, got %+v", missingInfo.Capabilities)
	}
}

func TestHandshakeStartResumeForkAndAccessModes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	workDir := t.TempDir()

	cases := []struct {
		mode       protocol.AccessMode
		wantPolicy string
		wantSand   string
	}{
		{protocol.AccessAsk, "untrusted", "workspace-write"},
		{protocol.AccessAutoEdit, "on-request", "workspace-write"},
		{protocol.AccessFullAuto, "never", "danger-full-access"},
		{protocol.AccessPlan, "untrusted", "read-only"},
	}

	for _, tc := range cases {
		t.Run(string(tc.mode), func(t *testing.T) {
			drv := codex.NewDriver(exe)
			sink := newRecordingSink()
			sess, err := drv.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-" + string(tc.mode),
				WorktreePath: workDir,
				Model:        "gpt-5.3-codex",
				AccessMode:   tc.mode,
				ExtraEnv: map[string]string{
					"MOCK_CODEX_SCENARIO":    "verify_handshake",
					"MOCK_EXPECT_POLICY":     tc.wantPolicy,
					"MOCK_EXPECT_SANDBOX":    tc.wantSand,
					"MOCK_EXPECT_CWD":        workDir,
					"MOCK_RETURN_THREAD_ID":  "thr_new_" + string(tc.mode),
					"MOCK_EXPECT_RESUME_TOK": "",
				},
				Sink: sink,
			})
			if err != nil {
				t.Fatalf("StartSession(%s) failed: %v", tc.mode, err)
			}
			defer func() { _ = sess.Close() }()

			rtp, ok := sess.(adapter.ResumeTokenProvider)
			if !ok {
				t.Fatal("SessionHandle does not implement adapter.ResumeTokenProvider")
			}
			if got := rtp.ResumeToken(); got != "thr_new_"+string(tc.mode) {
				t.Fatalf("unexpected ResumeToken %q", got)
			}

			forker, ok := sess.(codex.SessionForker)
			if !ok {
				t.Fatal("SessionHandle does not implement codex.SessionForker")
			}
			forkDir := t.TempDir()
			forkedID, err := forker.ForkSession(ctx, forkDir)
			if err != nil {
				t.Fatalf("ForkSession failed: %v", err)
			}
			if forkedID != "thr_forked_from_thr_new_"+string(tc.mode) {
				t.Fatalf("unexpected forked thread ID %q", forkedID)
			}
		})
	}

	// Verify thread/resume path when ResumeToken is non-empty.
	t.Run("resume", func(t *testing.T) {
		drv := codex.NewDriver(exe)
		sess, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-resume",
			ResumeToken:  "thr_persisted_777",
			WorktreePath: workDir,
			AccessMode:   protocol.AccessAutoEdit,
			ExtraEnv: map[string]string{
				"MOCK_CODEX_SCENARIO":    "verify_handshake",
				"MOCK_EXPECT_POLICY":     "on-request",
				"MOCK_EXPECT_SANDBOX":    "workspace-write",
				"MOCK_EXPECT_CWD":        workDir,
				"MOCK_EXPECT_RESUME_TOK": "thr_persisted_777",
			},
		})
		if err != nil {
			t.Fatalf("StartSession(resume) failed: %v", err)
		}
		defer func() { _ = sess.Close() }()

		if got := sess.(adapter.ResumeTokenProvider).ResumeToken(); got != "thr_persisted_777" {
			t.Fatalf("expected resumed token thr_persisted_777, got %q", got)
		}
	})
}

func TestFullTurnStreamingApprovalsDiffPlanAndOverrides(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	workDir := t.TempDir()
	sink := newRecordingSink()

	var approvalCalls []protocol.ApprovalRequest
	var approvalMu sync.Mutex

	gate := funcApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			approvalMu.Lock()
			approvalCalls = append(approvalCalls, req)
			idx := len(approvalCalls)
			approvalMu.Unlock()

			switch idx {
			case 1:
				// 1st command approval -> DecisionApproveOnce ("accept")
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionApproveOnce,
				}, nil
			case 2:
				// 2nd command approval -> DecisionDeny ("decline", NOT "cancel"!)
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionDeny,
					Note:       "avoid destructive rm",
				}, nil
			default:
				// 3rd fileChange approval -> DecisionApproveSession ("acceptForSession")
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionApproveSession,
				}, nil
			}
		},
	}

	drv := codex.NewDriver(exe)
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-stream-1",
		WorktreePath: workDir,
		Model:        "gpt-5.3-codex",
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "full_turn_stream",
		},
		Sink:      sink,
		Approvals: gate,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	imgPath := filepath.Join(workDir, "mockup.png")
	codePath := filepath.Join(workDir, "main.go")
	err = sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-101",
		Prompt: "Fix the failing build and update tests",
		Attachments: []protocol.ContextAttachment{
			{Kind: "file", Path: imgPath},
			{Kind: "file", Path: codePath},
			{Kind: "range", Path: "pkg/foo.go", StartLine: 10, EndLine: 20, Content: "func broken() {}"},
		},
	})
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted {
				return true
			}
		}
		return false
	})

	// Verify TurnStarted is the very first turn-scoped event!
	if len(events) == 0 || events[0].Type != protocol.EventTurnStarted {
		t.Fatalf("expected first event to be turn.started, got %v", summarizeEvents(events))
	}
	if events[0].TurnID != "sk-turn-101" {
		t.Fatalf("expected canonical skein TurnID sk-turn-101, got %q", events[0].TurnID)
	}

	// Verify all 3 bidirectional approvals captured expected metadata (including cached fileChange patch).
	approvalMu.Lock()
	gotApprovals := append([]protocol.ApprovalRequest(nil), approvalCalls...)
	approvalMu.Unlock()
	if len(gotApprovals) != 3 {
		t.Fatalf("expected 3 approval requests, got %d", len(gotApprovals))
	}
	if gotApprovals[0].Kind != protocol.ApprovalCommand || gotApprovals[0].Command != "go test ./..." {
		t.Fatalf("unexpected 1st approval request: %+v", gotApprovals[0])
	}
	if gotApprovals[1].Kind != protocol.ApprovalCommand || gotApprovals[1].Command != "rm -rf /tmp/build" {
		t.Fatalf("unexpected 2nd approval request: %+v", gotApprovals[1])
	}
	if gotApprovals[2].Kind != protocol.ApprovalFileEdit || gotApprovals[2].FilePath != "internal/foo.go" || !strings.Contains(gotApprovals[2].Patch, "+return nil") {
		t.Fatalf("expected 3rd approval to carry cached fileChange path & patch, got %+v", gotApprovals[2])
	}

	// Inspect emitted canonical payloads across all event types in the stream.
	var (
		sawThoughtText      bool
		sawThoughtCompleted bool
		sawToolStarted      int
		sawToolUpdated      int
		sawWorkLog          int
		sawApprovalReq      int
		sawApprovalRes      int
		diffPayload         *protocol.DiffUpdatedPayload
		planPayload         *protocol.PlanUpdatedPayload
		msgDeltas           strings.Builder
		msgCompleted        *protocol.MessageCompletedPayload
		turnCompleted       *protocol.TurnCompletedPayload
		sessionUpdates      []protocol.Session
	)

	for _, ev := range events {
		switch ev.Type {
		case protocol.EventThoughtDelta:
			p := ev.Payload.(protocol.ThoughtDeltaPayload)
			if p.Delta != "" {
				sawThoughtText = true
			}
			if p.Completed {
				sawThoughtCompleted = true
			}
		case protocol.EventToolCallStarted:
			sawToolStarted++
		case protocol.EventToolCallUpdated:
			sawToolUpdated++
		case protocol.EventWorkLogEntry:
			sawWorkLog++
		case protocol.EventApprovalRequested:
			sawApprovalReq++
		case protocol.EventApprovalResolved:
			sawApprovalRes++
		case protocol.EventDiffUpdated:
			p := ev.Payload.(protocol.DiffUpdatedPayload)
			diffPayload = &p
		case protocol.EventPlanUpdated:
			p := ev.Payload.(protocol.PlanUpdatedPayload)
			planPayload = &p
		case protocol.EventMessageDelta:
			p := ev.Payload.(protocol.MessageDeltaPayload)
			msgDeltas.WriteString(p.Delta)
		case protocol.EventMessageCompleted:
			p := ev.Payload.(protocol.MessageCompletedPayload)
			msgCompleted = &p
		case protocol.EventSessionUpdated:
			p := ev.Payload.(protocol.Session)
			sessionUpdates = append(sessionUpdates, p)
		case protocol.EventTurnCompleted:
			p := ev.Payload.(protocol.TurnCompletedPayload)
			turnCompleted = &p
		}
	}

	if !sawThoughtText || !sawThoughtCompleted {
		t.Fatalf("expected both streaming and completed thought.delta events (text=%v, completed=%v)", sawThoughtText, sawThoughtCompleted)
	}
	if sawToolStarted < 3 || sawToolUpdated < 3 || sawWorkLog < 3 {
		t.Fatalf("expected tool/worklog lifecycle events, got started=%d updated=%d worklog=%d", sawToolStarted, sawToolUpdated, sawWorkLog)
	}
	if sawApprovalReq != 3 || sawApprovalRes != 3 {
		t.Fatalf("expected 3 approval.requested & 3 approval.resolved events, got %d and %d", sawApprovalReq, sawApprovalRes)
	}

	// Check parsed unified diff stats (Modified + Added + Deleted + Renamed).
	if diffPayload == nil {
		t.Fatal("expected diff.updated event")
	}
	if len(diffPayload.Files) != 4 {
		t.Fatalf("expected 4 parsed diff files, got %d: %+v", len(diffPayload.Files), diffPayload.Files)
	}
	if diffPayload.Files[0].Path != "internal/foo.go" || diffPayload.Files[0].Status != "M" || diffPayload.Files[0].Additions != 2 || diffPayload.Files[0].Deletions != 1 {
		t.Fatalf("unexpected diff file[0]: %+v", diffPayload.Files[0])
	}
	if diffPayload.Files[1].Path != "internal/new_test.go" || diffPayload.Files[1].Status != "A" || diffPayload.Files[1].Additions != 3 {
		t.Fatalf("unexpected diff file[1]: %+v", diffPayload.Files[1])
	}
	if diffPayload.Files[2].Path != "internal/legacy.go" || diffPayload.Files[2].Status != "D" || diffPayload.Files[2].Deletions != 2 {
		t.Fatalf("unexpected diff file[2]: %+v", diffPayload.Files[2])
	}
	if diffPayload.Files[3].Path != "internal/renamed_new.go" || diffPayload.Files[3].OldPath != "internal/renamed_old.go" || diffPayload.Files[3].Status != "R" {
		t.Fatalf("unexpected diff file[3]: %+v", diffPayload.Files[3])
	}
	if diffPayload.TotalAdditions != 6 || diffPayload.TotalDeletions != 3 {
		t.Fatalf("expected total +6/-3, got +%d/-%d", diffPayload.TotalAdditions, diffPayload.TotalDeletions)
	}

	// Check plan steps.
	if planPayload == nil || len(planPayload.Steps) != 2 {
		t.Fatalf("unexpected plan.updated payload: %+v", planPayload)
	}
	if planPayload.Steps[0].ID != "step-1" || planPayload.Steps[0].Status != "done" || planPayload.Steps[1].Status != "in_progress" {
		t.Fatalf("unexpected plan steps: %+v", planPayload.Steps)
	}

	// Check thread/name/updated and thread/status/changed session updates.
	if len(sessionUpdates) < 2 {
		t.Fatalf("expected session.updated from thread/name/updated and thread/status/changed, got %+v", sessionUpdates)
	}
	hasTitle := slices.ContainsFunc(sessionUpdates, func(s protocol.Session) bool {
		return s.Title == "Fix build & tests"
	})
	hasWaiting := slices.ContainsFunc(sessionUpdates, func(s protocol.Session) bool {
		return s.Status == protocol.SessionWaitingApproval
	})
	if !hasTitle || !hasWaiting {
		t.Fatalf("expected title and waiting_approval status in session updates: %+v", sessionUpdates)
	}

	// Check assistant message delta + completed.
	if msgDeltas.String() != "All fixes applied and verified." {
		t.Fatalf("unexpected concatenated message deltas: %q", msgDeltas.String())
	}
	if msgCompleted == nil || msgCompleted.Content != "All fixes applied and verified." || msgCompleted.Role != protocol.RoleAssistant {
		t.Fatalf("unexpected message.completed: %+v", msgCompleted)
	}

	// Check turn.completed + token usage.
	if turnCompleted == nil {
		t.Fatal("missing turn.completed")
	}
	if turnCompleted.StopReason != "end_turn" || turnCompleted.DurationMs != 1840 {
		t.Fatalf("unexpected turn.completed metadata: %+v", turnCompleted)
	}
	if turnCompleted.Usage == nil ||
		turnCompleted.Usage.InputTokens != 2100 ||
		turnCompleted.Usage.OutputTokens != 450 ||
		turnCompleted.Usage.ReasoningTokens != 120 ||
		turnCompleted.Usage.CachedTokens != 900 {
		t.Fatalf("unexpected token usage: %+v", turnCompleted.Usage)
	}

	// Test SetModel + SetReasoningEffort + SetAccessMode overrides passed on subsequent turn/start!
	if err := sess.SetModel(ctx, "o4-mini"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	effortSetter, ok := sess.(adapter.ReasoningEffortSetter)
	if !ok {
		t.Fatal("codex Session does not implement adapter.ReasoningEffortSetter")
	}
	if err := effortSetter.SetReasoningEffort(ctx, "xhigh"); err != nil {
		t.Fatalf("SetReasoningEffort: %v", err)
	}
	if err := sess.SetAccessMode(ctx, protocol.AccessFullAuto); err != nil {
		t.Fatalf("SetAccessMode: %v", err)
	}
	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-102",
		Prompt: "Verify model and policy override on second turn",
	}); err != nil {
		t.Fatalf("second StartTurn with overrides failed: %v", err)
	}
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "sk-turn-102" {
				return true
			}
		}
		return false
	})
}

func TestSteerTurnAndCancelTurnResolvesPendingApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	sink := newRecordingSink()

	approvalEntered := make(chan protocol.ApprovalRequest, 1)
	gate := funcApprovalGate{
		fn: func(reqCtx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			approvalEntered <- req
			<-reqCtx.Done()
			return protocol.ApprovalResolution{}, reqCtx.Err()
		},
	}

	drv := codex.NewDriver(exe)
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-steer-cancel",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "steer_and_cancel",
		},
		Sink:      sink,
		Approvals: gate,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-steer",
		Prompt: "Refactor driver",
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	// Inject mid-turn steer with InlineAnnotation; mock server verifies expectedTurnId & <diff_review_note>.
	err = sess.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      "sk-turn-steer",
		Instruction: "Keep exported API minimal",
		Annotations: []protocol.InlineAnnotation{
			{
				ID:       "ann-1",
				FilePath: "internal/adapter/codex/driver.go",
				Side:     "new",
				Line:     42,
				Comment:  "Avoid exposing internal wire structs",
			},
		},
	})
	if err != nil {
		t.Fatalf("SteerTurn: %v", err)
	}

	// After receiving turn/steer, mock server emits a blocking item/commandExecution/requestApproval.
	select {
	case req := <-approvalEntered:
		if req.ApprovalID != "codex-req-205" {
			t.Fatalf("expected ApprovalID codex-req-205, got %q", req.ApprovalID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server->client approval request after steer")
	}

	// CancelTurn must resolve the pending approval with {"decision":"cancel"} AND send turn/interrupt!
	if err := sess.CancelTurn(ctx, "sk-turn-steer"); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}

	events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted {
				return true
			}
		}
		return false
	})

	var sawSteered, sawApprovalCancelled, sawTurnCancelled bool
	for _, ev := range events {
		switch ev.Type {
		case protocol.EventTurnSteered:
			p := ev.Payload.(protocol.TurnSteeredPayload)
			if p.Instruction == "Keep exported API minimal" && len(p.Annotations) == 1 {
				sawSteered = true
			}
		case protocol.EventApprovalResolved:
			p := ev.Payload.(protocol.ApprovalResolution)
			if p.ApprovalID == "codex-req-205" {
				sawApprovalCancelled = true
			}
		case protocol.EventTurnCompleted:
			p := ev.Payload.(protocol.TurnCompletedPayload)
			if p.StopReason == "cancelled" {
				sawTurnCancelled = true
			}
		}
	}
	if !sawSteered || !sawApprovalCancelled || !sawTurnCancelled {
		t.Fatalf("missing expected steer/cancel events (steered=%v, approvalCancelled=%v, turnCancelled=%v)",
			sawSteered, sawApprovalCancelled, sawTurnCancelled)
	}
}

func TestLargeStdoutFrameAndCrashStderrReporting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	sink := newRecordingSink()

	drv := codex.NewDriver(exe)
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-large-crash",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "large_frame_then_crash",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-crash",
		Prompt: "Generate huge diff then crash",
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventSessionError {
				return true
			}
		}
		return false
	})

	var sawLargeDiff bool
	var crashErr *protocol.SessionErrorPayload
	for _, ev := range events {
		switch ev.Type {
		case protocol.EventDiffUpdated:
			p := ev.Payload.(protocol.DiffUpdatedPayload)
			if len(p.Patch) > 1200*1024 {
				sawLargeDiff = true
			}
		case protocol.EventSessionError:
			p := ev.Payload.(protocol.SessionErrorPayload)
			crashErr = &p
		}
	}

	if !sawLargeDiff {
		t.Fatal("expected >1.2 MiB diff.updated frame to decode cleanly via 32 MiB scanner buffer")
	}
	if crashErr == nil {
		t.Fatal("expected session.error on unexpected subprocess crash")
	}
	if crashErr.Recoverable {
		t.Fatal("expected Recoverable = false on subprocess crash")
	}
	tail, _ := crashErr.Error.Args["stderr_tail"].(string)
	if !strings.Contains(tail, "FATAL codex_app_server::transport: simulated rust panic") {
		t.Fatalf("expected stderr_tail to contain diagnostic panic line, got %q", tail)
	}

	// Verify subsequent RPC fails cleanly with RPCError rather than hanging.
	err = sess.StartTurn(ctx, adapter.TurnRequest{TurnID: "after-crash", Prompt: "ping"})
	if err == nil {
		t.Fatal("expected StartTurn after crash to fail")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError after crash, got %T: %v", err, err)
	}
}

func TestGracefulCloseDoesNotEmitSpuriousSessionError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sink := newRecordingSink()
	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-clean-close",
		WorktreePath: t.TempDir(),
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "verify_handshake",
			"MOCK_EXPECT_POLICY":  "untrusted",
			"MOCK_EXPECT_SANDBOX": "workspace-write",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	if err := sess.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	for _, ev := range sink.snapshot() {
		if ev.Type == protocol.EventSessionError {
			t.Fatalf("unexpected session.error during intentional Close(): %+v", ev.Payload)
		}
	}
}

func TestPermissionsElicitationErrorAndContextMaxTokens(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sink := newRecordingSink()
	var callIdx int
	var mu sync.Mutex
	gate := funcApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			mu.Lock()
			callIdx++
			idx := callIdx
			mu.Unlock()
			if idx == 1 {
				// permissions -> DecisionApproveSession ("scope": "session")
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionApproveSession,
				}, nil
			}
			// mcpServer/elicitation/request -> DecisionDeny ("action": "decline")
			return protocol.ApprovalResolution{
				ApprovalID: req.ApprovalID,
				SessionID:  req.SessionID,
				Decision:   protocol.DecisionDeny,
			}, nil
		},
	}

	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-perms-elicitation",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "permissions_elicitation_and_errors",
		},
		Sink:      sink,
		Approvals: gate,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-edge",
		Prompt: "Test permissions, MCP elicitation, recoverable error, and contextWindowExceeded",
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted {
				return true
			}
		}
		return false
	})

	var sawRecoverableErr, sawMaxTokens bool
	for _, ev := range events {
		switch ev.Type {
		case protocol.EventSessionError:
			p := ev.Payload.(protocol.SessionErrorPayload)
			if p.Recoverable && strings.Contains(p.Error.Message, "Transient rate limit") {
				sawRecoverableErr = true
			}
		case protocol.EventTurnCompleted:
			p := ev.Payload.(protocol.TurnCompletedPayload)
			if p.StopReason == "max_tokens" {
				sawMaxTokens = true
			}
		}
	}
	if !sawRecoverableErr || !sawMaxTokens {
		t.Fatalf("expected recoverable error (%v) and max_tokens stop reason (%v)", sawRecoverableErr, sawMaxTokens)
	}
}

func TestThreeStageCloseWhenProcessIgnoresStdinEOF(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sink := newRecordingSink()
	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-stubborn-close",
		WorktreePath: t.TempDir(),
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "ignore_stdin_eof",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	if err := sess.Close(); err != nil {
		t.Fatalf("Close on stubborn process failed: %v", err)
	}

	for _, ev := range sink.snapshot() {
		if ev.Type == protocol.EventSessionError {
			t.Fatalf("unexpected session.error during stubborn Close(): %+v", ev.Payload)
		}
	}
}

func TestStartForkedSessionAndStartSessionWithForkSourceToken(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	drv := codex.NewDriver(exe)
	forkStarter, ok := drv.(adapter.SessionForkStarter)
	if !ok {
		t.Fatal("codex Driver does not implement adapter.SessionForkStarter")
	}

	t.Run("StartForkedSession_wire_params_and_turn", func(t *testing.T) {
		workDir := t.TempDir()
		sink := newRecordingSink()

		sess, err := forkStarter.StartForkedSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-forked-1",
			ForkSourceToken: "thr_parent_001",
			WorktreePath:    workDir,
			Model:           "gpt-5.4-codex",
			AccessMode:      protocol.AccessAutoEdit,
			ExtraEnv: map[string]string{
				"MOCK_CODEX_SCENARIO":   "fork_simple_turn",
				"MOCK_EXPECT_FORK_TOK":  "thr_parent_001",
				"MOCK_EXPECT_CWD":       workDir,
				"MOCK_EXPECT_MODEL":     "gpt-5.4-codex",
				"MOCK_EXPECT_POLICY":    "on-request",
				"MOCK_EXPECT_SANDBOX":   "workspace-write",
				"MOCK_EXPECT_REVIEWER":  "user",
				"MOCK_RETURN_THREAD_ID": "thr_forked_child_01",
			},
			Sink: sink,
		})
		if err != nil {
			t.Fatalf("StartForkedSession failed: %v", err)
		}
		defer func() { _ = sess.Close() }()

		rtp, ok := sess.(adapter.ResumeTokenProvider)
		if !ok {
			t.Fatal("SessionHandle does not implement adapter.ResumeTokenProvider")
		}
		if got := rtp.ResumeToken(); got != "thr_forked_child_01" {
			t.Fatalf("expected distinct forked ResumeToken thr_forked_child_01, got %q", got)
		}
		if _, ok := sess.(adapter.SessionForker); !ok {
			t.Fatal("SessionHandle does not implement adapter.SessionForker")
		}
		if _, ok := sess.(codex.SessionForker); !ok {
			t.Fatal("SessionHandle does not implement codex.SessionForker alias")
		}

		if err := sess.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "sk-fork-turn-1",
			Prompt: "Continue work on the forked branch",
		}); err != nil {
			t.Fatalf("StartTurn on forked session failed: %v", err)
		}

		events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "sk-fork-turn-1" {
					return true
				}
			}
			return false
		})

		var sawMsg bool
		for _, ev := range events {
			if ev.Type == protocol.EventMessageCompleted {
				p := ev.Payload.(protocol.MessageCompletedPayload)
				if p.Content == "Forked turn reply." {
					sawMsg = true
				}
			}
		}
		if !sawMsg {
			t.Fatalf("expected message.completed from forked turn, got %v", summarizeEvents(events))
		}
	})

	t.Run("StartSession_with_ForkSourceToken", func(t *testing.T) {
		workDir := t.TempDir()
		sink := newRecordingSink()

		sess, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-forked-2",
			ForkSourceToken: "thr_parent_002",
			WorktreePath:    workDir,
			Model:           "o4-mini",
			AccessMode:      protocol.AccessFullAuto,
			ExtraEnv: map[string]string{
				"MOCK_CODEX_SCENARIO":   "fork_simple_turn",
				"MOCK_EXPECT_FORK_TOK":  "thr_parent_002",
				"MOCK_EXPECT_CWD":       workDir,
				"MOCK_EXPECT_MODEL":     "o4-mini",
				"MOCK_EXPECT_POLICY":    "never",
				"MOCK_EXPECT_SANDBOX":   "danger-full-access",
				"MOCK_EXPECT_REVIEWER":  "user",
				"MOCK_RETURN_THREAD_ID": "thr_forked_child_02",
			},
			Sink: sink,
		})
		if err != nil {
			t.Fatalf("StartSession(ForkSourceToken) failed: %v", err)
		}
		defer func() { _ = sess.Close() }()

		if got := sess.(adapter.ResumeTokenProvider).ResumeToken(); got != "thr_forked_child_02" {
			t.Fatalf("expected forked ResumeToken thr_forked_child_02, got %q", got)
		}

		if err := sess.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "sk-fork-turn-2",
			Prompt: "Verify forked StartSession turn",
		}); err != nil {
			t.Fatalf("StartTurn on StartSession-forked handle failed: %v", err)
		}
		sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "sk-fork-turn-2" {
					return true
				}
			}
			return false
		})
	})
}

func TestForkTokenValidationAndMutualExclusion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Use a missing binary path to verify token validation rejects before resolving/spawning.
	missingBin := filepath.Join(t.TempDir(), "missing-codex-binary.exe")
	drv := codex.NewDriver(missingBin)
	forkStarter := drv.(adapter.SessionForkStarter)

	assertInvalidParams := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected invalid params error, got nil")
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
		}
		if rpcErr.Code != protocol.CodeInvalidParams || rpcErr.ErrorCode != protocol.ErrInvalidParams {
			t.Fatalf("expected CodeInvalidParams/ErrInvalidParams, got code=%d error_code=%q msg=%q",
				rpcErr.Code, rpcErr.ErrorCode, rpcErr.Message)
		}
	}

	t.Run("StartSession_mutually_exclusive_tokens", func(t *testing.T) {
		_, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-both",
			ResumeToken:     "thr_resume_1",
			ForkSourceToken: "thr_fork_1",
			WorktreePath:    t.TempDir(),
		})
		assertInvalidParams(t, err)
	})

	t.Run("StartForkedSession_mutually_exclusive_tokens", func(t *testing.T) {
		_, err := forkStarter.StartForkedSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-both-fork",
			ResumeToken:     "thr_resume_1",
			ForkSourceToken: "thr_fork_1",
			WorktreePath:    t.TempDir(),
		})
		assertInvalidParams(t, err)
	})

	t.Run("StartForkedSession_empty_fork_source_token", func(t *testing.T) {
		_, err := forkStarter.StartForkedSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-empty-fork",
			ForkSourceToken: "   ",
			WorktreePath:    t.TempDir(),
		})
		assertInvalidParams(t, err)
	})
}

func TestHandshakeForkRejectsInvalidThreadIDAndUnsupportedMethod(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	drv := codex.NewDriver(exe)
	forkStarter := drv.(adapter.SessionForkStarter)

	cases := []struct {
		name        string
		extraEnv    map[string]string
		wantCode    int
		wantErrCode protocol.ErrorCode
	}{
		{
			name: "empty_thread_id",
			extraEnv: map[string]string{
				"MOCK_FORK_RETURN_MODE": "empty",
			},
			wantCode:    protocol.CodeInternalError,
			wantErrCode: protocol.ErrInternal,
		},
		{
			name: "identical_parent_thread_id",
			extraEnv: map[string]string{
				"MOCK_FORK_RETURN_MODE": "same",
			},
			wantCode:    protocol.CodeInternalError,
			wantErrCode: protocol.ErrInternal,
		},
		{
			name: "method_not_found_32601",
			extraEnv: map[string]string{
				"MOCK_FORK_ERROR_CODE": "-32601",
				"MOCK_FORK_ERROR_MSG":  "Method not found: thread/fork",
			},
			wantCode:    protocol.CodeCapabilityUnsupported,
			wantErrCode: protocol.ErrCapabilityUnsupported,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := t.TempDir()
			markerFile := filepath.Join(workDir, "mock-exited.marker")

			env := map[string]string{
				"MOCK_CODEX_SCENARIO":   "verify_handshake",
				"MOCK_EXPECT_FORK_TOK":  "thr_parent_bad",
				"MOCK_EXPECT_CWD":       workDir,
				"MOCK_EXPECT_REVIEWER":  "user",
				"MOCK_EXIT_MARKER_FILE": markerFile,
			}
			for k, v := range tc.extraEnv {
				env[k] = v
			}

			sess, err := forkStarter.StartForkedSession(ctx, adapter.SessionConfig{
				SessionID:       "sess-bad-fork-" + tc.name,
				ForkSourceToken: "thr_parent_bad",
				WorktreePath:    workDir,
				ExtraEnv:        env,
			})
			if err == nil {
				_ = sess.Close()
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if sess != nil {
				t.Fatalf("expected nil session on failed fork handshake, got %v", sess)
			}

			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) {
				t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
			}
			if rpcErr.Code != tc.wantCode || rpcErr.ErrorCode != tc.wantErrCode {
				t.Fatalf("expected code=%d error_code=%q, got code=%d error_code=%q msg=%q",
					tc.wantCode, tc.wantErrCode, rpcErr.Code, rpcErr.ErrorCode, rpcErr.Message)
			}

			// Verify StartSession deterministically tore down the subprocess before returning.
			data, statErr := os.ReadFile(markerFile)
			if statErr != nil || strings.TrimSpace(string(data)) != "closed" {
				t.Fatalf("expected subprocess exit marker %q after failed fork handshake (err=%v, data=%q)",
					markerFile, statErr, string(data))
			}
		})
	}
}

func TestLiveForkSessionBusyRejectionIdleSuccessAndValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exe := testExecutable(t)
	drv := codex.NewDriver(exe)

	t.Run("busy_during_active_turn_then_idle", func(t *testing.T) {
		workDir := t.TempDir()
		forkDir := t.TempDir()
		sink := newRecordingSink()

		sess, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-live-fork",
			WorktreePath: workDir,
			ExtraEnv: map[string]string{
				"MOCK_CODEX_SCENARIO":   "live_fork_busy_then_idle",
				"MOCK_RETURN_THREAD_ID": "thr_live_parent_1",
			},
			Sink: sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = sess.Close() }()

		rtp := sess.(adapter.ResumeTokenProvider)
		forker := sess.(adapter.SessionForker)

		if err := sess.StartTurn(ctx, adapter.TurnRequest{
			TurnID: "sk-turn-live-busy",
			Prompt: "Hold turn open while attempting fork",
		}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}

		// Live ForkSession MUST be rejected while a turn is active.
		_, err = forker.ForkSession(ctx, forkDir)
		if err == nil {
			t.Fatal("expected ErrSessionBusy while turn is active, got nil")
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
		}
		if rpcErr.Code != protocol.CodeConflict || rpcErr.ErrorCode != protocol.ErrSessionBusy {
			t.Fatalf("expected CodeConflict/ErrSessionBusy, got code=%d error_code=%q msg=%q",
				rpcErr.Code, rpcErr.ErrorCode, rpcErr.Message)
		}
		if gotSessID, _ := rpcErr.Args["session_id"].(string); gotSessID != "sess-live-fork" {
			t.Fatalf("expected session_id=sess-live-fork in error args, got %+v", rpcErr.Args)
		}

		// Complete the active turn via SteerTurn trigger.
		if err := sess.SteerTurn(ctx, adapter.SteerRequest{
			TurnID:      "sk-turn-live-busy",
			Instruction: "finish turn now",
		}); err != nil {
			t.Fatalf("SteerTurn: %v", err)
		}

		sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "sk-turn-live-busy" {
					return true
				}
			}
			return false
		})

		// Now idle: ForkSession MUST succeed and MUST NOT mutate parent ResumeToken().
		forkedID, err := forker.ForkSession(ctx, forkDir)
		if err != nil {
			t.Fatalf("ForkSession when idle failed: %v", err)
		}
		if forkedID != "thr_forked_from_thr_live_parent_1" {
			t.Fatalf("unexpected forked thread ID %q", forkedID)
		}
		if parentToken := rtp.ResumeToken(); parentToken != "thr_live_parent_1" {
			t.Fatalf("live ForkSession mutated parent ResumeToken: got %q, want thr_live_parent_1", parentToken)
		}

		// Calling ForkSession after Close() must fail cleanly.
		if err := sess.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if _, err := forker.ForkSession(ctx, forkDir); err == nil {
			t.Fatal("expected error calling ForkSession after Close()")
		}
	})

	t.Run("invalid_or_unsupported_live_fork_responses", func(t *testing.T) {
		cases := []struct {
			name        string
			mode        string
			wantCode    int
			wantErrCode protocol.ErrorCode
		}{
			{"empty", "empty", protocol.CodeInternalError, protocol.ErrInternal},
			{"same", "same", protocol.CodeInternalError, protocol.ErrInternal},
			{"method_not_found", "method_not_found", protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				sess, err := drv.StartSession(ctx, adapter.SessionConfig{
					SessionID:    "sess-live-bad-" + tc.name,
					WorktreePath: t.TempDir(),
					ExtraEnv: map[string]string{
						"MOCK_CODEX_SCENARIO":   "verify_handshake",
						"MOCK_RETURN_THREAD_ID": "thr_parent_live_" + tc.name,
						"MOCK_LIVE_FORK_MODE":   tc.mode,
					},
				})
				if err != nil {
					t.Fatalf("StartSession: %v", err)
				}
				defer func() { _ = sess.Close() }()

				_, err = sess.(adapter.SessionForker).ForkSession(ctx, t.TempDir())
				if err == nil {
					t.Fatalf("expected error for live fork mode %q", tc.mode)
				}
				var rpcErr *protocol.RPCError
				if !errors.As(err, &rpcErr) {
					t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
				}
				if rpcErr.Code != tc.wantCode || rpcErr.ErrorCode != tc.wantErrCode {
					t.Fatalf("expected code=%d error_code=%q, got code=%d error_code=%q msg=%q",
						tc.wantCode, tc.wantErrCode, rpcErr.Code, rpcErr.ErrorCode, rpcErr.Message)
				}
				if got := sess.(adapter.ResumeTokenProvider).ResumeToken(); got != "thr_parent_live_"+tc.name {
					t.Fatalf("parent ResumeToken mutated on failed live fork: got %q", got)
				}
			})
		}
	})
}

// ============================================================================
// Mock `codex app-server` Implementation (Runs inside Child Process)
// ============================================================================

type mockInFrame struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   any             `json:"error,omitempty"`
}

func runMockCodexAppServer(args []string) int {
	wantArgs := []string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"}
	if !slices.Equal(args, wantArgs) {
		_, _ = fmt.Fprintf(os.Stderr, "mock codex invalid CLI args: got %v, want %v\n", args, wantArgs)
		return 2
	}
	if os.Getenv("NO_COLOR") != "1" || os.Getenv("TERM") != "dumb" {
		_, _ = fmt.Fprintf(os.Stderr, "mock codex missing headless env hygiene: NO_COLOR=%q TERM=%q\n",
			os.Getenv("NO_COLOR"), os.Getenv("TERM"))
		return 2
	}

	var writeMu sync.Mutex
	sendRaw := func(obj map[string]any) {
		// Deliberately NEVER include `"jsonrpc": "2.0"` to verify Codex wire framing rule!
		delete(obj, "jsonrpc")
		b, err := json.Marshal(obj)
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "mock marshal error: %v\n", err)
			os.Exit(2)
		}
		writeMu.Lock()
		_, _ = os.Stdout.Write(append(b, '\n'))
		writeMu.Unlock()
	}

	scenario := os.Getenv("MOCK_CODEX_SCENARIO")
	reader := bufio.NewReaderSize(os.Stdin, 2*1024*1024)

	readFrame := func() (mockInFrame, bool) {
		rawLine, err := reader.ReadBytes('\n')
		if len(rawLine) == 0 && err != nil {
			return mockInFrame{}, false
		}
		trimmed := bytes.TrimRight(rawLine, "\r\n")
		if len(bytes.TrimSpace(trimmed)) == 0 {
			// Enforce zero-blank-line rule strictly!
			_, _ = fmt.Fprintln(os.Stderr, "PROTOCOL VIOLATION: blank line received on codex app-server stdin!")
			os.Exit(3)
		}
		var f mockInFrame
		if uErr := json.Unmarshal(trimmed, &f); uErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "invalid JSON on stdin: %v (%s)\n", uErr, string(trimmed))
			os.Exit(3)
		}
		return f, true
	}

	// Step 1: Require `initialize` with `experimentalApi: true`
	initFrame, ok := readFrame()
	if !ok {
		return 0
	}
	if initFrame.Method != "initialize" || len(initFrame.ID) == 0 {
		_, _ = fmt.Fprintf(os.Stderr, "expected initialize request first, got %+v\n", initFrame)
		return 2
	}
	var initP struct {
		Capabilities struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(initFrame.Params, &initP)
	if !initP.Capabilities.ExperimentalAPI {
		_, _ = fmt.Fprintln(os.Stderr, "expected capabilities.experimentalApi == true")
		return 2
	}
	sendRaw(map[string]any{
		"id": initFrame.ID,
		"result": map[string]any{
			"userAgent":      "skein-mock/0.172.0",
			"platformFamily": "cross-platform",
		},
	})

	// Step 2: Mandatory `initialized` notification gate!
	initedFrame, ok := readFrame()
	if !ok {
		return 0
	}
	if initedFrame.Method != "initialized" || len(bytes.TrimSpace(initedFrame.ID)) != 0 {
		sendRaw(map[string]any{
			"id": initedFrame.ID,
			"error": map[string]any{
				"code":    -32600,
				"message": "Not initialized: expected initialized notification before any RPC",
			},
		})
		return 2
	}

	// Step 3: Require `thread/start`, `thread/resume`, or `thread/fork`
	threadFrame, ok := readFrame()
	if !ok {
		return 0
	}
	activeThreadID := os.Getenv("MOCK_RETURN_THREAD_ID")
	if activeThreadID == "" {
		activeThreadID = "thr_default_01"
	}

	writeExitMarker := func() {
		if marker := os.Getenv("MOCK_EXIT_MARKER_FILE"); marker != "" {
			_ = os.WriteFile(marker, []byte("closed\n"), 0o600)
		}
	}

	expectFork := os.Getenv("MOCK_EXPECT_FORK_TOK")
	expectResume := os.Getenv("MOCK_EXPECT_RESUME_TOK")
	switch {
	case expectFork != "":
		if threadFrame.Method != "thread/fork" {
			_, _ = fmt.Fprintf(os.Stderr, "expected thread/fork, got %q\n", threadFrame.Method)
			return 2
		}
		var fp struct {
			ThreadID          string `json:"threadId"`
			Cwd               string `json:"cwd"`
			Model             string `json:"model"`
			ApprovalPolicy    string `json:"approvalPolicy"`
			Sandbox           string `json:"sandbox"`
			ApprovalsReviewer string `json:"approvalsReviewer"`
		}
		_ = json.Unmarshal(threadFrame.Params, &fp)
		if fp.ThreadID != expectFork {
			_, _ = fmt.Fprintf(os.Stderr, "expected fork threadId %q, got %q\n", expectFork, fp.ThreadID)
			return 2
		}
		if wantCwd := os.Getenv("MOCK_EXPECT_CWD"); wantCwd != "" && fp.Cwd != wantCwd {
			_, _ = fmt.Fprintf(os.Stderr, "fork cwd mismatch: got %q, want %q\n", fp.Cwd, wantCwd)
			return 2
		}
		if wantModel := os.Getenv("MOCK_EXPECT_MODEL"); wantModel != "" && fp.Model != wantModel {
			_, _ = fmt.Fprintf(os.Stderr, "fork model mismatch: got %q, want %q\n", fp.Model, wantModel)
			return 2
		}
		if wantP := os.Getenv("MOCK_EXPECT_POLICY"); wantP != "" && fp.ApprovalPolicy != wantP {
			_, _ = fmt.Fprintf(os.Stderr, "fork approvalPolicy mismatch: got %q, want %q\n", fp.ApprovalPolicy, wantP)
			return 2
		}
		if wantS := os.Getenv("MOCK_EXPECT_SANDBOX"); wantS != "" && fp.Sandbox != wantS {
			_, _ = fmt.Fprintf(os.Stderr, "fork sandbox mismatch: got %q, want %q\n", fp.Sandbox, wantS)
			return 2
		}
		if wantR := os.Getenv("MOCK_EXPECT_REVIEWER"); wantR != "" && fp.ApprovalsReviewer != wantR {
			_, _ = fmt.Fprintf(os.Stderr, "fork approvalsReviewer mismatch: got %q, want %q\n", fp.ApprovalsReviewer, wantR)
			return 2
		}

		if errCodeStr := os.Getenv("MOCK_FORK_ERROR_CODE"); errCodeStr != "" {
			code, err := strconv.Atoi(errCodeStr)
			if err != nil {
				_, _ = fmt.Fprintf(os.Stderr, "invalid MOCK_FORK_ERROR_CODE %q: %v\n", errCodeStr, err)
				return 2
			}
			msg := os.Getenv("MOCK_FORK_ERROR_MSG")
			if msg == "" {
				msg = "thread/fork failed"
			}
			sendRaw(map[string]any{
				"id": threadFrame.ID,
				"error": map[string]any{
					"code":    code,
					"message": msg,
				},
			})
			for {
				if _, ok := readFrame(); !ok {
					writeExitMarker()
					return 0
				}
			}
		}

		switch os.Getenv("MOCK_FORK_RETURN_MODE") {
		case "empty":
			sendRaw(map[string]any{
				"id": threadFrame.ID,
				"result": map[string]any{
					"thread": map[string]any{"id": ""},
				},
			})
			for {
				if _, ok := readFrame(); !ok {
					writeExitMarker()
					return 0
				}
			}
		case "same":
			sendRaw(map[string]any{
				"id": threadFrame.ID,
				"result": map[string]any{
					"thread": map[string]any{"id": fp.ThreadID},
				},
			})
			for {
				if _, ok := readFrame(); !ok {
					writeExitMarker()
					return 0
				}
			}
		default:
			if os.Getenv("MOCK_RETURN_THREAD_ID") == "" {
				activeThreadID = "thr_forked_from_" + fp.ThreadID
			}
		}

	case expectResume != "":
		if threadFrame.Method != "thread/resume" {
			_, _ = fmt.Fprintf(os.Stderr, "expected thread/resume, got %q\n", threadFrame.Method)
			return 2
		}
		var rp struct {
			ThreadID string `json:"threadId"`
			Cwd      string `json:"cwd"`
		}
		_ = json.Unmarshal(threadFrame.Params, &rp)
		if rp.ThreadID != expectResume {
			_, _ = fmt.Fprintf(os.Stderr, "expected resume threadId %q, got %q\n", expectResume, rp.ThreadID)
			return 2
		}
		activeThreadID = rp.ThreadID

	default:
		if threadFrame.Method != "thread/start" {
			_, _ = fmt.Fprintf(os.Stderr, "expected thread/start, got %q\n", threadFrame.Method)
			return 2
		}
		var sp struct {
			Cwd            string `json:"cwd"`
			ApprovalPolicy string `json:"approvalPolicy"`
			Sandbox        string `json:"sandbox"`
		}
		_ = json.Unmarshal(threadFrame.Params, &sp)
		if wantP := os.Getenv("MOCK_EXPECT_POLICY"); wantP != "" && sp.ApprovalPolicy != wantP {
			_, _ = fmt.Fprintf(os.Stderr, "approvalPolicy mismatch: got %q, want %q\n", sp.ApprovalPolicy, wantP)
			return 2
		}
		if wantS := os.Getenv("MOCK_EXPECT_SANDBOX"); wantS != "" && sp.Sandbox != wantS {
			_, _ = fmt.Fprintf(os.Stderr, "sandbox mismatch: got %q, want %q\n", sp.Sandbox, wantS)
			return 2
		}
		if wantCwd := os.Getenv("MOCK_EXPECT_CWD"); wantCwd != "" && sp.Cwd != wantCwd {
			_, _ = fmt.Fprintf(os.Stderr, "cwd mismatch: got %q, want %q\n", sp.Cwd, wantCwd)
			return 2
		}
	}

	sendRaw(map[string]any{
		"id": threadFrame.ID,
		"result": map[string]any{
			"thread": map[string]any{
				"id": activeThreadID,
			},
			"model": "gpt-5.3-codex",
		},
	})
	sendRaw(map[string]any{
		"method": "thread/started",
		"params": map[string]any{
			"thread": map[string]any{"id": activeThreadID},
		},
	})

	switch scenario {
	case "verify_handshake":
		for {
			f, ok := readFrame()
			if !ok {
				return 0
			}
			if f.Method == "thread/fork" {
				var fp struct {
					ThreadID string `json:"threadId"`
					Cwd      string `json:"cwd"`
				}
				_ = json.Unmarshal(f.Params, &fp)
				switch os.Getenv("MOCK_LIVE_FORK_MODE") {
				case "empty":
					sendRaw(map[string]any{
						"id":     f.ID,
						"result": map[string]any{"thread": map[string]any{"id": ""}},
					})
				case "same":
					sendRaw(map[string]any{
						"id":     f.ID,
						"result": map[string]any{"thread": map[string]any{"id": fp.ThreadID}},
					})
				case "method_not_found":
					sendRaw(map[string]any{
						"id": f.ID,
						"error": map[string]any{
							"code":    -32601,
							"message": "Method not found: thread/fork",
						},
					})
				default:
					sendRaw(map[string]any{
						"id": f.ID,
						"result": map[string]any{
							"thread": map[string]any{
								"id": "thr_forked_from_" + fp.ThreadID,
							},
						},
					})
				}
			}
		}

	case "fork_simple_turn":
		return runScenarioForkSimpleTurn(readFrame, sendRaw, activeThreadID)

	case "live_fork_busy_then_idle":
		return runScenarioLiveForkBusyThenIdle(readFrame, sendRaw, activeThreadID)

	case "full_turn_stream":
		return runScenarioFullTurnStream(readFrame, sendRaw, activeThreadID)

	case "steer_and_cancel":
		return runScenarioSteerAndCancel(readFrame, sendRaw, activeThreadID)

	case "large_frame_then_crash":
		return runScenarioLargeFrameThenCrash(readFrame, sendRaw, activeThreadID)

	case "permissions_elicitation_and_errors":
		return runScenarioPermissionsElicitationAndErrors(readFrame, sendRaw, activeThreadID)

	case "ignore_stdin_eof":
		for {
			if _, ok := readFrame(); !ok {
				// Deliberately ignore stdin EOF so Close() exercises Stage 2/3 process termination.
				time.Sleep(10 * time.Second)
				return 0
			}
		}

	default:
		for {
			if _, ok := readFrame(); !ok {
				return 0
			}
		}
	}
}

func runScenarioFullTurnStream(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	// Turn 1: Rich streaming + 3 bidirectional approvals
	f1, ok := readFrame()
	if !ok || f1.Method != "turn/start" {
		return 2
	}
	var ts1 struct {
		ThreadID string `json:"threadId"`
		Input    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Path string `json:"path"`
			Name string `json:"name"`
		} `json:"input"`
	}
	_ = json.Unmarshal(f1.Params, &ts1)

	// Verify ContextAttachments serialization (text with <context_attachment>, localImage, mention)
	if len(ts1.Input) != 3 {
		_, _ = fmt.Fprintf(os.Stderr, "expected 3 turn input blocks, got %d: %+v\n", len(ts1.Input), ts1.Input)
		return 2
	}
	if ts1.Input[0].Type != "text" || !strings.Contains(ts1.Input[0].Text, `<context_attachment path="pkg/foo.go" lines="10-20">func broken() {}</context_attachment>`) {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected text input[0]: %+v\n", ts1.Input[0])
		return 2
	}
	if ts1.Input[1].Type != "localImage" || !strings.HasSuffix(ts1.Input[1].Path, "mockup.png") {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected localImage input[1]: %+v\n", ts1.Input[1])
		return 2
	}
	if ts1.Input[2].Type != "mention" || ts1.Input[2].Name != "main.go" {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected mention input[2]: %+v\n", ts1.Input[2])
		return 2
	}

	turnID := "codex_turn_01"
	sendRaw(map[string]any{
		"id": f1.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": turnID, "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/started",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "inProgress"},
		},
	})

	// Thread metadata & status notifications
	sendRaw(map[string]any{
		"method": "thread/name/updated",
		"params": map[string]any{
			"threadId":   threadID,
			"threadName": "Fix build & tests",
		},
	})
	sendRaw(map[string]any{
		"method": "thread/status/changed",
		"params": map[string]any{
			"threadId": threadID,
			"status": map[string]any{
				"type":        "active",
				"activeFlags": []string{"waitingOnApproval"},
			},
		},
	})

	// Reasoning item + delta + completed
	sendRaw(map[string]any{
		"method": "item/started",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "reasoning", "id": "rs_1"},
		},
	})
	sendRaw(map[string]any{
		"method": "item/reasoning/summaryTextDelta",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "rs_1",
			"delta":    "Analyzing build error...",
		},
	})
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "reasoning", "id": "rs_1", "durationMs": 210},
		},
	})

	// Command 1 + bidirectional approval -> expect "accept"
	sendRaw(map[string]any{
		"method": "item/started",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item": map[string]any{
				"type":    "commandExecution",
				"id":      "cmd_1",
				"command": "go test ./...",
				"cwd":     "/repo",
				"status":  "inProgress",
			},
		},
	})
	sendRaw(map[string]any{
		"id":     90,
		"method": "item/commandExecution/requestApproval",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "cmd_1",
			"command":  "go test ./...",
			"cwd":      "/repo",
			"reason":   "Run test suite",
		},
	})
	resp90, ok := readFrame()
	if !ok {
		return 2
	}
	var dec90 struct {
		Decision string `json:"decision"`
	}
	_ = json.Unmarshal(resp90.Result, &dec90)
	if dec90.Decision != "accept" {
		_, _ = fmt.Fprintf(os.Stderr, "expected decision accept for id=90, got %q (%s)\n", dec90.Decision, string(resp90.Result))
		return 2
	}
	sendRaw(map[string]any{
		"method": "serverRequest/resolved",
		"params": map[string]any{"threadId": threadID, "requestId": 90},
	})
	sendRaw(map[string]any{
		"method": "item/commandExecution/outputDelta",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "cmd_1",
			"delta":    "PASS\n",
		},
	})
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "commandExecution", "id": "cmd_1", "status": "completed"},
		},
	})

	// Command 2 + bidirectional approval -> expect "decline" (NOT "cancel"!)
	sendRaw(map[string]any{
		"method": "item/started",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item": map[string]any{
				"type":    "commandExecution",
				"id":      "cmd_2",
				"command": "rm -rf /tmp/build",
				"status":  "inProgress",
			},
		},
	})
	sendRaw(map[string]any{
		"id":     91,
		"method": "item/commandExecution/requestApproval",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "cmd_2",
			"command":  "rm -rf /tmp/build",
		},
	})
	resp91, ok := readFrame()
	if !ok {
		return 2
	}
	var dec91 struct {
		Decision string `json:"decision"`
	}
	_ = json.Unmarshal(resp91.Result, &dec91)
	if dec91.Decision != "decline" {
		_, _ = fmt.Fprintf(os.Stderr, "expected decision decline for DecisionDeny (id=91), got %q\n", dec91.Decision)
		return 2
	}
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "commandExecution", "id": "cmd_2", "status": "declined"},
		},
	})

	// FileChange + requestApproval -> expect "acceptForSession"
	sendRaw(map[string]any{
		"method": "item/started",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item": map[string]any{
				"type":   "fileChange",
				"id":     "fc_1",
				"status": "inProgress",
				"changes": []map[string]any{
					{
						"path": "internal/foo.go",
						"diff": "@@ -1,2 +1,3 @@\n-return err\n+if err != nil { return err }\n+return nil\n",
					},
				},
			},
		},
	})
	sendRaw(map[string]any{
		"id":     92,
		"method": "item/fileChange/requestApproval",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "fc_1",
			"reason":   "Apply workspace edit",
		},
	})
	resp92, ok := readFrame()
	if !ok {
		return 2
	}
	var dec92 struct {
		Decision string `json:"decision"`
	}
	_ = json.Unmarshal(resp92.Result, &dec92)
	if dec92.Decision != "acceptForSession" {
		_, _ = fmt.Fprintf(os.Stderr, "expected acceptForSession for id=92, got %q\n", dec92.Decision)
		return 2
	}
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "fileChange", "id": "fc_1", "status": "completed"},
		},
	})

	// Turn diff & plan updates
	unifiedPatch := strings.Join([]string{
		"diff --git a/internal/foo.go b/internal/foo.go",
		"index 1111111..2222222 100644",
		"--- a/internal/foo.go",
		"+++ b/internal/foo.go",
		"@@ -10,3 +10,4 @@",
		" func run() error {",
		"-	return errOld",
		"+	if err := step(); err != nil { return err }",
		"+	return nil",
		" }",
		"diff --git a/internal/new_test.go b/internal/new_test.go",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/internal/new_test.go",
		"@@ -0,0 +1,3 @@",
		"+package internal",
		"+",
		"+func TestRun() {}",
		"diff --git a/internal/legacy.go b/internal/legacy.go",
		"deleted file mode 100644",
		"--- a/internal/legacy.go",
		"+++ /dev/null",
		"@@ -1,2 +0,0 @@",
		"-package internal",
		"-var dead = true",
		"diff --git a/internal/renamed_old.go b/internal/renamed_new.go",
		"similarity index 90%",
		"rename from internal/renamed_old.go",
		"rename to internal/renamed_new.go",
		"--- a/internal/renamed_old.go",
		"+++ b/internal/renamed_new.go",
		"@@ -1,1 +1,2 @@",
		" package internal",
		"+const renamed = true",
		"",
	}, "\n")
	sendRaw(map[string]any{
		"method": "turn/diff/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"diff":     unifiedPatch,
		},
	})

	sendRaw(map[string]any{
		"method": "turn/plan/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"plan": []map[string]any{
				{"step": "Fix error check in foo.go", "status": "completed"},
				{"step": "Verify test suite", "status": "inProgress"},
			},
		},
	})

	// Agent message streaming + completion
	sendRaw(map[string]any{
		"method": "item/started",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "agentMessage", "id": "msg_1", "text": ""},
		},
	})
	sendRaw(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "msg_1",
			"delta":    "All fixes applied ",
		},
	})
	sendRaw(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "msg_1",
			"delta":    "and verified.",
		},
	})
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "agentMessage", "id": "msg_1", "text": "All fixes applied and verified."},
		},
	})

	// Token usage + turn completion
	sendRaw(map[string]any{
		"method": "thread/tokenUsage/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"tokenUsage": map[string]any{
				"last": map[string]any{
					"inputTokens":           2100,
					"outputTokens":          450,
					"reasoningOutputTokens": 120,
					"cachedInputTokens":     900,
					"totalTokens":           2550,
				},
			},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn": map[string]any{
				"id":         turnID,
				"status":     "completed",
				"durationMs": 1840,
			},
		},
	})

	// Turn 2: Verify SetModel & SetAccessMode overrides arrive in turn/start!
	f2, ok := readFrame()
	if !ok {
		return 0
	}
	if f2.Method != "turn/start" {
		_, _ = fmt.Fprintf(os.Stderr, "expected second turn/start, got %q\n", f2.Method)
		return 2
	}
	var ts2 struct {
		Model          string `json:"model"`
		Effort         string `json:"effort"`
		ApprovalPolicy string `json:"approvalPolicy"`
		Sandbox        string `json:"sandbox"`
	}
	_ = json.Unmarshal(f2.Params, &ts2)
	if ts2.Model != "o4-mini" || ts2.Effort != "xhigh" || ts2.ApprovalPolicy != "never" || ts2.Sandbox != "danger-full-access" {
		_, _ = fmt.Fprintf(os.Stderr, "turn/start override mismatch: got %+v\n", ts2)
		return 2
	}

	sendRaw(map[string]any{
		"id": f2.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": "codex_turn_02", "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "codex_turn_02", "status": "completed", "durationMs": 50},
		},
	})

	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func runScenarioSteerAndCancel(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	fStart, ok := readFrame()
	if !ok || fStart.Method != "turn/start" {
		return 2
	}
	turnID := "turn_steer_1"
	sendRaw(map[string]any{
		"id": fStart.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": turnID, "status": "inProgress"},
		},
	})

	// Expect turn/steer with expectedTurnId == "turn_steer_1" and <diff_review_note ...>
	fSteer, ok := readFrame()
	if !ok || fSteer.Method != "turn/steer" {
		_, _ = fmt.Fprintf(os.Stderr, "expected turn/steer, got %+v\n", fSteer)
		return 2
	}
	var sp struct {
		ThreadID       string `json:"threadId"`
		ExpectedTurnID string `json:"expectedTurnId"`
		Input          []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"input"`
	}
	_ = json.Unmarshal(fSteer.Params, &sp)
	if sp.ExpectedTurnID != turnID {
		_, _ = fmt.Fprintf(os.Stderr, "expectedTurnId mismatch: got %q, want %q\n", sp.ExpectedTurnID, turnID)
		return 2
	}
	wantNote := `<diff_review_note file="internal/adapter/codex/driver.go" side="new" line="42">Avoid exposing internal wire structs</diff_review_note>`
	if len(sp.Input) != 1 || !strings.Contains(sp.Input[0].Text, wantNote) || !strings.Contains(sp.Input[0].Text, "Keep exported API minimal") {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected steer input: %+v\n", sp.Input)
		return 2
	}
	sendRaw(map[string]any{
		"id":     fSteer.ID,
		"result": map[string]any{"turnId": turnID},
	})

	// Emit server->client approval request (id=205) and wait for BOTH:
	//   1. {"id":205,"result":{"decision":"cancel"}}
	//   2. {"id":...,"method":"turn/interrupt","params":{"threadId":...,"turnId":"turn_steer_1"}}
	sendRaw(map[string]any{
		"id":     205,
		"method": "item/commandExecution/requestApproval",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "cmd_hang",
			"command":  "sleep 60",
		},
	})

	var gotApprovalCancel, gotInterrupt bool
	for !(gotApprovalCancel && gotInterrupt) {
		f, ok := readFrame()
		if !ok {
			return 2
		}
		if f.Method == "" && string(bytes.TrimSpace(f.ID)) == "205" {
			var res struct {
				Decision string `json:"decision"`
			}
			_ = json.Unmarshal(f.Result, &res)
			if res.Decision != "cancel" {
				_, _ = fmt.Fprintf(os.Stderr, "expected cancel decision on CancelTurn, got %q\n", res.Decision)
				return 2
			}
			gotApprovalCancel = true
			continue
		}
		if f.Method == "turn/interrupt" {
			var ip struct {
				ThreadID string `json:"threadId"`
				TurnID   string `json:"turnId"`
			}
			_ = json.Unmarshal(f.Params, &ip)
			if ip.TurnID != turnID {
				_, _ = fmt.Fprintf(os.Stderr, "unexpected turn/interrupt turnId %q\n", ip.TurnID)
				return 2
			}
			gotInterrupt = true
			sendRaw(map[string]any{
				"id":     f.ID,
				"result": map[string]any{},
			})
		}
	}

	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "interrupted", "durationMs": 310},
		},
	})

	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func runScenarioLargeFrameThenCrash(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	fStart, ok := readFrame()
	if !ok || fStart.Method != "turn/start" {
		return 2
	}
	turnID := "turn_crash_1"
	sendRaw(map[string]any{
		"id": fStart.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": turnID, "status": "inProgress"},
		},
	})

	// Emit a ~1.4 MiB diff frame (exceeding default 64 KiB and 1 MiB initial buffer)
	var bigDiff strings.Builder
	bigDiff.WriteString("diff --git a/big.txt b/big.txt\n--- a/big.txt\n+++ b/big.txt\n@@ -0,0 +1,20000 @@\n")
	row := "+" + strings.Repeat("x", 72) + "\n"
	for bigDiff.Len() < 1400*1024 {
		bigDiff.WriteString(row)
	}

	sendRaw(map[string]any{
		"method": "turn/diff/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"diff":     bigDiff.String(),
		},
	})

	// Write Rust-style diagnostic trace to stderr, then crash with exit code 101!
	_, _ = fmt.Fprintln(os.Stderr, "2026-12-03T10:42:00Z WARN codex_core: transport backpressure high")
	_, _ = fmt.Fprintln(os.Stderr, "2026-12-03T10:42:01Z FATAL codex_app_server::transport: simulated rust panic at src/lib.rs:99")
	return 101
}

func runScenarioPermissionsElicitationAndErrors(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	fStart, ok := readFrame()
	if !ok || fStart.Method != "turn/start" {
		return 2
	}
	turnID := "turn_edge_1"
	sendRaw(map[string]any{
		"id": fStart.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": turnID, "status": "inProgress"},
		},
	})

	// 1. item/permissions/requestApproval -> expect {"permissions":{"network":{"enabled":true}},"scope":"session"}
	sendRaw(map[string]any{
		"id":     301,
		"method": "item/permissions/requestApproval",
		"params": map[string]any{
			"threadId":    threadID,
			"turnId":      turnID,
			"itemId":      "perm_1",
			"reason":      "Needs outbound network",
			"permissions": map[string]any{"network": map[string]any{"enabled": true}},
		},
	})
	r301, ok := readFrame()
	if !ok {
		return 2
	}
	var permResp struct {
		Permissions map[string]any `json:"permissions"`
		Scope       string         `json:"scope"`
	}
	_ = json.Unmarshal(r301.Result, &permResp)
	if permResp.Scope != "session" || permResp.Permissions["network"] == nil {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected permissions response: %s\n", string(r301.Result))
		return 2
	}

	// 2. mcpServer/elicitation/request -> expect {"action":"decline","content":null}
	sendRaw(map[string]any{
		"id":     302,
		"method": "mcpServer/elicitation/request",
		"params": map[string]any{
			"threadId":   threadID,
			"turnId":     turnID,
			"serverName": "github-mcp",
			"message":    "Provide personal access token",
		},
	})
	r302, ok := readFrame()
	if !ok {
		return 2
	}
	var elicResp struct {
		Action  string          `json:"action"`
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(r302.Result, &elicResp)
	if elicResp.Action != "decline" || string(bytes.TrimSpace(elicResp.Content)) != "null" {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected elicitation response: %s\n", string(r302.Result))
		return 2
	}

	// 3. Recoverable turn-scoped `error` notification
	sendRaw(map[string]any{
		"method": "error",
		"params": map[string]any{
			"threadId":  threadID,
			"turnId":    turnID,
			"willRetry": true,
			"error": map[string]any{
				"message":        "Transient rate limit, retrying",
				"codexErrorInfo": "usageLimitExceeded",
			},
		},
	})

	// 4. Turn failed due to contextWindowExceeded -> StopReason == "max_tokens"
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn": map[string]any{
				"id":         turnID,
				"status":     "failed",
				"durationMs": 400,
				"error": map[string]any{
					"message":        "Context window exceeded",
					"codexErrorInfo": "contextWindowExceeded",
				},
			},
		},
	})

	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func runScenarioForkSimpleTurn(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	fStart, ok := readFrame()
	if !ok {
		return 0
	}
	if fStart.Method != "turn/start" {
		_, _ = fmt.Fprintf(os.Stderr, "expected turn/start on forked thread, got %q\n", fStart.Method)
		return 2
	}
	var ts struct {
		ThreadID string `json:"threadId"`
	}
	_ = json.Unmarshal(fStart.Params, &ts)
	if ts.ThreadID != threadID {
		_, _ = fmt.Fprintf(os.Stderr, "forked turn/start threadId mismatch: got %q, want %q\n", ts.ThreadID, threadID)
		return 2
	}

	turnID := "codex_fork_turn_01"
	sendRaw(map[string]any{
		"id": fStart.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": turnID, "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/started",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "item/started",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "agentMessage", "id": "msg_fork_1", "text": ""},
		},
	})
	sendRaw(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"itemId":   "msg_fork_1",
			"delta":    "Forked turn reply.",
		},
	})
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   turnID,
			"item":     map[string]any{"type": "agentMessage", "id": "msg_fork_1", "text": "Forked turn reply."},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "completed", "durationMs": 42},
		},
	})

	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func runScenarioLiveForkBusyThenIdle(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	fStart, ok := readFrame()
	if !ok || fStart.Method != "turn/start" {
		_, _ = fmt.Fprintf(os.Stderr, "expected turn/start, got %+v\n", fStart)
		return 2
	}
	turnID := "codex_busy_turn_1"
	sendRaw(map[string]any{
		"id": fStart.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": turnID, "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/started",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "inProgress"},
		},
	})

	// While turn is active, client MUST NOT send thread/fork; next frame must be turn/steer.
	fNext, ok := readFrame()
	if !ok {
		return 0
	}
	if fNext.Method != "turn/steer" {
		_, _ = fmt.Fprintf(os.Stderr, "expected turn/steer while turn is active (not %q)\n", fNext.Method)
		return 2
	}
	sendRaw(map[string]any{
		"id":     fNext.ID,
		"result": map[string]any{"turnId": turnID},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "completed", "durationMs": 25},
		},
	})

	for {
		f, ok := readFrame()
		if !ok {
			return 0
		}
		if f.Method == "thread/fork" {
			var fp struct {
				ThreadID string `json:"threadId"`
				Cwd      string `json:"cwd"`
			}
			_ = json.Unmarshal(f.Params, &fp)
			if fp.ThreadID != threadID {
				_, _ = fmt.Fprintf(os.Stderr, "live thread/fork threadId mismatch: got %q, want %q\n", fp.ThreadID, threadID)
				return 2
			}
			forkedID := "thr_forked_from_" + fp.ThreadID
			sendRaw(map[string]any{
				"method": "thread/started",
				"params": map[string]any{
					"thread": map[string]any{"id": forkedID},
				},
			})
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"thread": map[string]any{"id": forkedID},
				},
			})
		}
	}
}
