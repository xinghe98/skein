package codex_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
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
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	if info.Capabilities != wantCaps {
		t.Fatalf("expected all 6 capabilities true, got %+v", info.Capabilities)
	}
	if len(info.Models) != 0 {
		t.Fatalf("expected Probe() to return nil/empty Models (no hardcoded lists), got %+v", info.Models)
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

func TestHandshakeStartResumeAndAccessModes(t *testing.T) {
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

func TestModelContextHelpersAndFingerprintInvalidation(t *testing.T) {
	dir := t.TempDir()
	binFile := filepath.Join(dir, "codex.exe")
	cfgFile := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(binFile, []byte("bin-v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgFile, []byte(`{"token":"aaa"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "sk-secret-1")

	fp1 := adapter.ComputeContextFingerprint(binFile, []string{cfgFile}, []string{"OPENAI_API_KEY", "CODEX_HOME"})
	fp2 := adapter.ComputeContextFingerprint(binFile, []string{cfgFile}, []string{"CODEX_HOME", "OPENAI_API_KEY"})
	if fp1 == "" || len(fp1) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex digest, got %q", fp1)
	}
	if fp1 != fp2 {
		t.Fatalf("expected deterministic fingerprint independent of key order: %q != %q", fp1, fp2)
	}

	// Same-second content edit (identical length!) must invalidate fingerprint via content hash.
	now := time.Now().Truncate(time.Second)
	_ = os.Chtimes(cfgFile, now, now)
	fpBeforeEdit := adapter.ComputeContextFingerprint(binFile, []string{cfgFile}, []string{"OPENAI_API_KEY"})
	if err := os.WriteFile(cfgFile, []byte(`{"token":"bbb"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(cfgFile, now, now)
	fpAfterEdit := adapter.ComputeContextFingerprint(binFile, []string{cfgFile}, []string{"OPENAI_API_KEY"})
	if fpBeforeEdit == fpAfterEdit {
		t.Fatal("expected small config content edit with identical mtime/size to invalidate fingerprint")
	}

	// Env value change must invalidate fingerprint without leaking raw secret.
	t.Setenv("OPENAI_API_KEY", "sk-secret-2")
	fpAfterEnv := adapter.ComputeContextFingerprint(binFile, []string{cfgFile}, []string{"OPENAI_API_KEY"})
	if fpAfterEnv == fpAfterEdit {
		t.Fatal("expected env value change to invalidate fingerprint")
	}
	if strings.Contains(fpAfterEnv, "sk-secret") {
		t.Fatal("fingerprint must never contain raw secret")
	}

	// Provider normalization & inference.
	if got := adapter.NormalizeProviderName("openai-codex"); got != "OpenAI" {
		t.Fatalf("NormalizeProviderName(openai-codex) = %q, want OpenAI", got)
	}
	if got := adapter.NormalizeProviderName("google-gemini"); got != "Google" {
		t.Fatalf("NormalizeProviderName(google-gemini) = %q, want Google", got)
	}
	if got := adapter.NormalizeProviderName("openrouter"); got != "OpenRouter" {
		t.Fatalf("NormalizeProviderName(openrouter) = %q, want OpenRouter", got)
	}
	if got := adapter.NormalizeProviderName("xai"); got != "xAI" {
		t.Fatalf("NormalizeProviderName(xai) = %q, want xAI", got)
	}
	if got := adapter.NormalizeProviderName("deepseek"); got != "DeepSeek" {
		t.Fatalf("NormalizeProviderName(deepseek) = %q, want DeepSeek", got)
	}
	if got := adapter.NormalizeProviderName("magpie"); got != "Magpie" {
		t.Fatalf("NormalizeProviderName(magpie) = %q, want Magpie", got)
	}
	if got := adapter.NormalizeProviderName("custom-labs"); got != "Custom Labs" {
		t.Fatalf("NormalizeProviderName(custom-labs) = %q, want Custom Labs", got)
	}

	for _, tc := range []struct {
		id, name, want string
	}{
		{"anthropic/claude-sonnet-4-5", "Claude Sonnet 4.5", "Anthropic"},
		{"claude-opus-5-5", "Claude Opus 5.5", "Anthropic"},
		{"gemini-4-neon", "Gemini 4 Neon", "Google"},
		{"gemini-pro-orchestrator-v1", "Orchestrator", "Google"},
		{"gpt-5.4-codex", "GPT-5.4 Codex", "OpenAI"},
		{"o4-mini", "o4-mini", "OpenAI"},
		{"grok-4", "Grok 4", "xAI"},
		{"deepseek-r1", "DeepSeek R1", "DeepSeek"},
		{"glm-4.5", "GLM 4.5", "Zhipu"},
	} {
		if got := adapter.InferProviderFromModelID(tc.id, tc.name); got != tc.want {
			t.Fatalf("InferProviderFromModelID(%q, %q) = %q, want %q", tc.id, tc.name, got, tc.want)
		}
	}

	for _, tc := range []struct {
		in, want string
	}{
		{"x-high", "xhigh"},
		{"Extra High", "xhigh"},
		{"extra", "xhigh"},
		{"ULTRA", "ultra"},
		{"minimal", "minimal"},
		{"none", "none"},
		{"off", "off"},
		{"Preview", ""},
	} {
		if got := adapter.NormalizeEffortLevel(tc.in); got != tc.want {
			t.Fatalf("NormalizeEffortLevel(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCodexModelDiscovererPaginationHiddenDefaultHoistingAndUltra(t *testing.T) {
	codexHome := t.TempDir()
	authPath := filepath.Join(codexHome, "auth.json")
	if err := os.WriteFile(authPath, []byte(`{"auth":"v1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("OPENAI_API_KEY", "sk-test-codex-1")
	t.Setenv("MOCK_CODEX_MODELS_MODE", "paginated")

	drv := codex.NewDriver(testExecutable(t))
	disc, ok := drv.(adapter.ModelDiscoverer)
	if !ok {
		t.Fatal("codex Driver does not implement adapter.ModelDiscoverer")
	}
	if disc.DiscoveryTimeout() != 20*time.Second {
		t.Fatalf("DiscoveryTimeout() = %v, want 20s", disc.DiscoveryTimeout())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	fp1, err := disc.ContextFingerprint(ctx)
	if err != nil || fp1 == "" {
		t.Fatalf("ContextFingerprint failed: fp=%q err=%v", fp1, err)
	}

	res, err := disc.DiscoverModels(ctx)
	if err != nil {
		t.Fatalf("DiscoverModels failed: %v", err)
	}
	if res.ContextHash != fp1 {
		t.Fatalf("ContextHash mismatch: got %q, want %q", res.ContextHash, fp1)
	}
	if res.FetchedAt.IsZero() {
		t.Fatal("expected non-zero FetchedAt")
	}

	// Expect 3 visible deduplicated models:
	// [0] hoisted default "gpt-5.4-codex" (from page 2!) with ultra effort
	// [1] "gpt-5.3-codex" (from page 1, model field preferred over id)
	// [2] "o4-mini" (from page 2, fallback to id)
	// Hidden model "gpt-internal-hidden" must be skipped; duplicate "gpt-5.3-codex" skipped;
	// repeated nextCursor "page-2" must not cause infinite loop.
	if len(res.Models) != 3 {
		t.Fatalf("expected 3 parsed codex models, got %d: %+v", len(res.Models), res.Models)
	}
	if res.Models[0].ID != "gpt-5.4-codex" || !res.Models[0].Default || res.Models[0].DisplayName != "GPT-5.4 Codex" || res.Models[0].Provider != "OpenAI" {
		t.Fatalf("expected default gpt-5.4-codex hoisted to index 0, got %+v", res.Models[0])
	}
	wantUltraEfforts := []string{"low", "medium", "high", "xhigh", "max", "ultra"}
	if !slices.Equal(res.Models[0].Efforts, wantUltraEfforts) {
		t.Fatalf("expected efforts %v (including ultra), got %v", wantUltraEfforts, res.Models[0].Efforts)
	}
	if res.Models[0].ReasoningEffort != "xhigh" {
		t.Fatalf("expected ReasoningEffort xhigh, got %q", res.Models[0].ReasoningEffort)
	}
	if res.Models[1].ID != "gpt-5.3-codex" || res.Models[1].Default || res.Models[1].Provider != "OpenAI" {
		t.Fatalf("unexpected model[1]: %+v", res.Models[1])
	}
	if res.Models[2].ID != "o4-mini" || res.Models[2].DisplayName != "o4-mini" || res.Models[2].Default {
		t.Fatalf("unexpected model[2]: %+v", res.Models[2])
	}

	// Mutate CODEX_HOME/auth.json -> ContextFingerprint must change.
	if err := os.WriteFile(authPath, []byte(`{"auth":"v2"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fp2, err := disc.ContextFingerprint(ctx)
	if err != nil || fp2 == fp1 {
		t.Fatalf("expected ContextFingerprint to change after auth.json edit (fp1=%q fp2=%q err=%v)", fp1, fp2, err)
	}
}

func TestCodexModelDiscovererErrorClassifications(t *testing.T) {
	ctx := context.Background()

	t.Run("missing_executable", func(t *testing.T) {
		missingDrv := codex.NewDriver(filepath.Join(t.TempDir(), "missing-codex.exe")).(adapter.ModelDiscoverer)
		_, err := missingDrv.DiscoverModels(ctx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailMissingExecutable {
			t.Fatalf("expected CatalogFailMissingExecutable, got %v", err)
		}
		if catErr.AllowsStale() {
			t.Fatal("missing_executable must not allow stale cache")
		}
	})

	t.Run("auth_required", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_MODELS_MODE", "auth_error")
		drv := codex.NewDriver(testExecutable(t)).(adapter.ModelDiscoverer)
		_, err := drv.DiscoverModels(ctx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailAuthRequired {
			t.Fatalf("expected CatalogFailAuthRequired, got %v", err)
		}
		if catErr.AllowsStale() {
			t.Fatal("auth_required must not allow stale cache")
		}
	})

	t.Run("timeout", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_MODELS_MODE", "hang")
		drv := codex.NewDriver(testExecutable(t)).(adapter.ModelDiscoverer)
		timeoutCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		_, err := drv.DiscoverModels(timeoutCtx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailTimeout {
			t.Fatalf("expected CatalogFailTimeout, got %v", err)
		}
		if !catErr.AllowsStale() {
			t.Fatal("timeout must allow stale cache retention")
		}
	})
}

func TestCodexLiveSessionModelCatalogObserver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-models-obs",
		WorktreePath: t.TempDir(),
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO":    "verify_handshake",
			"MOCK_CODEX_MODELS_MODE": "paginated",
		},
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	obs, ok := sess.(adapter.ModelCatalogObserver)
	if !ok {
		t.Fatal("codex Session does not implement adapter.ModelCatalogObserver")
	}
	models := obs.DiscoveredModels()
	if len(models) != 3 || models[0].ID != "gpt-5.4-codex" || !models[0].Default {
		t.Fatalf("expected live session DiscoveredModels() to contain 3 paginated models with gpt-5.4-codex default, got %+v", models)
	}

	// Mutating returned slice must not mutate session internal state.
	models[0].ID = "tampered"
	if got := obs.DiscoveredModels(); got[0].ID != "gpt-5.4-codex" {
		t.Fatalf("DiscoveredModels did not return defensive clone: got %q", got[0].ID)
	}

	// Verify SetOnModelsChanged registers cleanly without panicking.
	obs.SetOnModelsChanged(func([]protocol.ModelInfo) {})
}

func TestCodexCommandDiscovererAndCommandCatalogObserver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("structured_skills_list_and_builtin_merge", func(t *testing.T) {
		workDir := t.TempDir()
		t.Setenv("MOCK_CODEX_SKILLS_MODE", "structured")
		t.Setenv("MOCK_EXPECT_SKILLS_CWD", workDir)

		drv := codex.NewDriver(testExecutable(t))
		disc, ok := drv.(adapter.CommandDiscoverer)
		if !ok {
			t.Fatal("codex Driver does not implement adapter.CommandDiscoverer")
		}

		cmds, err := disc.DiscoverCommands(ctx, workDir)
		if err != nil {
			t.Fatalf("DiscoverCommands failed: %v", err)
		}

		byName := make(map[string]protocol.SlashCommand, len(cmds))
		for _, c := range cmds {
			byName[c.Name] = c
		}

		// Standard built-ins must be present with Source == "builtin".
		for _, builtin := range []string{"plan", "review", "compact", "diff", "new"} {
			got, ok := byName[builtin]
			if !ok || got.Source != "builtin" || got.Description == "" {
				t.Fatalf("expected builtin command %q, got %+v", builtin, got)
			}
		}

		// Skills from data[].skills[] must be normalized, collapsed, capped <= 160 runes, and enabled-filtered.
		dep, ok := byName["deploy-release"]
		if !ok || dep.Source != "skill" || dep.Description != "Run release verification and tag artifacts" {
			t.Fatalf("unexpected skill deploy-release: %+v", dep)
		}
		longSkill, ok := byName["long-doc"]
		if !ok || longSkill.Source != "skill" || len([]rune(longSkill.Description)) > 160 || !strings.HasSuffix(longSkill.Description, "…") {
			t.Fatalf("expected long-doc description capped to <=160 runes with ellipsis, got %+v (runes=%d)", longSkill, len([]rune(longSkill.Description)))
		}
		if _, exists := byName["disabled-skill"]; exists {
			t.Fatal("disabled skill must not be returned")
		}
	})

	t.Run("flat_skills_list_shape", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_SKILLS_MODE", "flat")
		drv := codex.NewDriver(testExecutable(t)).(adapter.CommandDiscoverer)
		cmds, err := drv.DiscoverCommands(ctx, t.TempDir())
		if err != nil {
			t.Fatalf("DiscoverCommands(flat) failed: %v", err)
		}
		found := false
		for _, c := range cmds {
			if c.Name == "flat-skill" && c.Source == "skill" && c.Description == "Flat format skill" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected flat-skill from flat response shape, got %+v", cmds)
		}
	})

	t.Run("transient_error_and_empty_fall_back_to_workspace_and_user_skills", func(t *testing.T) {
		for _, mode := range []string{"error", "empty"} {
			t.Run(mode, func(t *testing.T) {
				workDir := t.TempDir()
				codexHome := t.TempDir()
				t.Setenv("CODEX_HOME", codexHome)
				t.Setenv("MOCK_CODEX_SKILLS_MODE", mode)

				wsSkillDir := filepath.Join(workDir, ".agents", "skills", "ws-lint")
				if err := os.MkdirAll(wsSkillDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(wsSkillDir, "SKILL.md"), []byte("---\nname: ws-lint\ndescription: Workspace lint helper\n---\n"), 0o600); err != nil {
					t.Fatal(err)
				}

				userSkillDir := filepath.Join(codexHome, "skills", "user-codex-skill")
				if err := os.MkdirAll(userSkillDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(userSkillDir, "SKILL.md"), []byte("---\nname: user-codex-skill\ndescription: User CODEX_HOME skill\n---\n"), 0o600); err != nil {
					t.Fatal(err)
				}

				drv := codex.NewDriver(testExecutable(t)).(adapter.CommandDiscoverer)
				cmds, err := drv.DiscoverCommands(ctx, workDir)
				if err != nil {
					t.Fatalf("DiscoverCommands(%s) should fall back without error, got: %v", mode, err)
				}
				byName := make(map[string]protocol.SlashCommand, len(cmds))
				for _, c := range cmds {
					byName[c.Name] = c
				}
				if byName["plan"].Source != "builtin" {
					t.Fatalf("expected builtin plan in fallback, got %+v", byName["plan"])
				}
				if byName["ws-lint"].Source != "skill" || byName["ws-lint"].Description != "Workspace lint helper" {
					t.Fatalf("expected workspace ws-lint skill in fallback, got %+v", byName["ws-lint"])
				}
				if byName["user-codex-skill"].Source != "skill" || byName["user-codex-skill"].Description != "User CODEX_HOME skill" {
					t.Fatalf("expected user CODEX_HOME skill in fallback, got %+v", byName["user-codex-skill"])
				}
			})
		}
	})

	t.Run("missing_binary_returns_error", func(t *testing.T) {
		missingDrv := codex.NewDriver(filepath.Join(t.TempDir(), "missing-codex.exe")).(adapter.CommandDiscoverer)
		if _, err := missingDrv.DiscoverCommands(ctx, t.TempDir()); err == nil {
			t.Fatal("expected error when codex binary is missing")
		}
	})

	t.Run("live_session_command_catalog_observer", func(t *testing.T) {
		workDir := t.TempDir()
		drv := codex.NewDriver(testExecutable(t))
		sess, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-cmds-obs",
			WorktreePath: workDir,
			ExtraEnv: map[string]string{
				"MOCK_CODEX_SCENARIO":    "verify_handshake",
				"MOCK_CODEX_SKILLS_MODE": "structured",
				"MOCK_EXPECT_SKILLS_CWD": workDir,
			},
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = sess.Close() }()

		obs, ok := sess.(adapter.CommandCatalogObserver)
		if !ok {
			t.Fatal("codex Session does not implement adapter.CommandCatalogObserver")
		}
		cmds := obs.DiscoveredCommands()
		hasPlan := false
		hasDeploy := false
		for _, c := range cmds {
			if c.Name == "plan" && c.Source == "builtin" {
				hasPlan = true
			}
			if c.Name == "deploy-release" && c.Source == "skill" {
				hasDeploy = true
			}
		}
		if !hasPlan || !hasDeploy {
			t.Fatalf("expected live session DiscoveredCommands to include plan + deploy-release, got %+v", cmds)
		}

		// Defensive clone check.
		cmds[0].Name = "tampered"
		if got := obs.DiscoveredCommands(); got[0].Name == "tampered" {
			t.Fatal("DiscoveredCommands did not return defensive clone")
		}
		obs.SetOnCommandsChanged(func([]protocol.SlashCommand) {})
	})
}

func TestCodexRelativeAttachmentPathsResolvedAgainstWorktree(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workDir := t.TempDir()
	sink := newRecordingSink()
	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-rel-att",
		WorktreePath: workDir,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "verify_relative_attachments",
			"MOCK_EXPECT_CWD":     workDir,
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-rel-1",
		Prompt: "Inspect relative attachments",
		Attachments: []protocol.ContextAttachment{
			{Kind: "file", Path: filepath.Join("assets", "screen.png")},
			{Kind: "file", Path: filepath.Join("internal", "app.go")},
		},
	}); err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted {
				return true
			}
		}
		return false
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
	wantPrefix := []string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"}
	if len(args) < len(wantPrefix) || !slices.Equal(args[:len(wantPrefix)], wantPrefix) {
		_, _ = fmt.Fprintf(os.Stderr, "mock codex invalid CLI args prefix: got %v, want prefix %v\n", args, wantPrefix)
		return 2
	}
	extraArgs := args[len(wantPrefix):]
	if len(extraArgs)%2 != 0 {
		_, _ = fmt.Fprintf(os.Stderr, "mock codex unexpected trailing args: %v\n", extraArgs)
		return 2
	}
	for i := 0; i < len(extraArgs); i += 2 {
		if extraArgs[i] != "-c" ||
			(!strings.HasPrefix(extraArgs[i+1], "shell_environment_policy.set.SKEIN_") &&
				!strings.HasPrefix(extraArgs[i+1], "shell_environment_policy.set.SKEIND_BIN=")) {
			_, _ = fmt.Fprintf(os.Stderr, "mock codex unexpected extra arg pair: %q %q\n", extraArgs[i], extraArgs[i+1])
			return 2
		}
		if strings.Contains(strings.ToUpper(extraArgs[i+1]), "SKEIN_PEER_TOKEN") {
			_, _ = fmt.Fprintf(os.Stderr, "mock codex SECURITY VIOLATION: SKEIN_PEER_TOKEN leaked into CLI args: %q\n", extraArgs[i+1])
			return 2
		}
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

	handleModelList := func(f mockInFrame) bool {
		mode := os.Getenv("MOCK_CODEX_MODELS_MODE")
		switch mode {
		case "hang":
			time.Sleep(5 * time.Second)
			return false
		case "auth_error":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32000,
					"message": "Authentication required: please log in to Codex",
				},
			})
			return true
		case "paginated":
			var mp struct {
				Limit         int    `json:"limit"`
				Cursor        string `json:"cursor"`
				IncludeHidden bool   `json:"includeHidden"`
			}
			_ = json.Unmarshal(f.Params, &mp)
			if mp.Cursor == "" {
				sendRaw(map[string]any{
					"id": f.ID,
					"result": map[string]any{
						"data": []map[string]any{
							{
								"id":          "internal-hidden-id",
								"model":       "gpt-internal-hidden",
								"displayName": "Hidden Internal",
								"hidden":      true,
								"isDefault":   true,
							},
							{
								"id":                     "legacy-53-id",
								"model":                  "gpt-5.3-codex",
								"displayName":            "GPT-5.3 Codex",
								"defaultReasoningEffort": "high",
								"supportedReasoningEfforts": []map[string]any{
									{"reasoningEffort": "low"},
									{"reasoningEffort": "medium"},
									{"reasoningEffort": "high"},
								},
							},
						},
						"nextCursor": "page-2",
					},
				})
				return true
			}
			if mp.Cursor == "page-2" {
				sendRaw(map[string]any{
					"id": f.ID,
					"result": map[string]any{
						"data": []map[string]any{
							{
								"id":          "dup-53",
								"model":       "gpt-5.3-codex",
								"displayName": "Duplicate 5.3",
							},
							{
								"id":                     "codex-54-id",
								"model":                  "gpt-5.4-codex",
								"displayName":            "GPT-5.4 Codex",
								"isDefault":              true,
								"defaultReasoningEffort": "xhigh",
								"supportedReasoningEfforts": []map[string]any{
									{"reasoningEffort": "low"},
									{"reasoningEffort": "medium"},
									{"reasoningEffort": "high"},
									{"reasoningEffort": "xhigh"},
									{"reasoningEffort": "max"},
									{"reasoningEffort": "ultra"},
								},
							},
							{
								"id": "o4-mini",
							},
						},
						// Repeat cursor "page-2" to verify seenCursors loop guard!
						"nextCursor": "page-2",
					},
				})
				return true
			}
			sendRaw(map[string]any{
				"id":     f.ID,
				"result": map[string]any{"data": []any{}},
			})
			return true
		default:
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32601,
					"message": "Method not found: model/list",
				},
			})
			return true
		}
	}

	handleSkillsList := func(f mockInFrame) bool {
		if wantCwd := os.Getenv("MOCK_EXPECT_SKILLS_CWD"); wantCwd != "" {
			var sp struct {
				Cwds []string `json:"cwds"`
			}
			_ = json.Unmarshal(f.Params, &sp)
			if len(sp.Cwds) != 1 || sp.Cwds[0] != wantCwd {
				_, _ = fmt.Fprintf(os.Stderr, "skills/list cwds mismatch: got %v, want [%q]\n", sp.Cwds, wantCwd)
				sendRaw(map[string]any{
					"id": f.ID,
					"error": map[string]any{
						"code":    -32602,
						"message": "unexpected cwds",
					},
				})
				return true
			}
		}

		mode := os.Getenv("MOCK_CODEX_SKILLS_MODE")
		switch mode {
		case "structured":
			enabledTrue := true
			enabledFalse := false
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"data": []map[string]any{
						{
							"cwd": os.Getenv("MOCK_EXPECT_SKILLS_CWD"),
							"skills": []map[string]any{
								{
									"name":        "/deploy-release",
									"description": "Run release\n  verification   and tag artifacts",
									"path":        "/repo/.agents/skills/deploy-release/SKILL.md",
									"enabled":     enabledTrue,
								},
								{
									"name":        "long-doc",
									"description": strings.Repeat("documentation ", 25),
									"path":        "/repo/.agents/skills/long-doc/SKILL.md",
								},
								{
									"name":        "disabled-skill",
									"description": "Should be skipped",
									"enabled":     enabledFalse,
								},
							},
						},
					},
				},
			})
			return true
		case "flat":
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"skills": []map[string]any{
						{
							"name":        "flat-skill",
							"description": "Flat format skill",
						},
					},
				},
			})
			return true
		case "empty":
			sendRaw(map[string]any{
				"id":     f.ID,
				"result": map[string]any{"data": []map[string]any{{"skills": []any{}}}},
			})
			return true
		case "error":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32001,
					"message": "temporary skills backend failure",
				},
			})
			return true
		case "hang":
			time.Sleep(5 * time.Second)
			return false
		default:
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32601,
					"message": "Method not found: skills/list",
				},
			})
			return true
		}
	}

	handleAccountRead := func(f mockInFrame) bool {
		// Verify exact {"refreshToken": false} wire contract.
		var rawParams map[string]any
		if err := json.Unmarshal(f.Params, &rawParams); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "account/read invalid params: %v (%s)\n", err, string(f.Params))
			return false
		}
		rt, exists := rawParams["refreshToken"]
		if !exists || rt != false {
			_, _ = fmt.Fprintf(os.Stderr, "account/read expected refreshToken=false, got %s\n", string(f.Params))
			return false
		}

		mode := os.Getenv("MOCK_CODEX_QUOTA_MODE")
		switch mode {
		case "plus_success", "transient_429", "transient_network", "hang":
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"account": map[string]any{
						"type":     "chatgpt",
						"email":    "alice.smith@example.com",
						"planType": "plus",
					},
					"requiresOpenaiAuth": true,
					"userId":             "user_abc123",
				},
			})
			return true
		case "account_nil_auth_required":
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"account":            nil,
					"requiresOpenaiAuth": true,
					"userId":             nil,
				},
			})
			return true
		case "apikey_unsupported":
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"account": map[string]any{
						"type": "apiKey",
					},
					"requiresOpenaiAuth": true,
				},
			})
			return true
		case "bedrock_unsupported":
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"account": map[string]any{
						"type": "amazonBedrock",
					},
					"requiresOpenaiAuth": false,
				},
			})
			return true
		case "gcp_unsupported":
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"account": map[string]any{
						"type": "gcp",
					},
					"requiresOpenaiAuth": false,
				},
			})
			return true
		default:
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32601,
					"message": "Method not found: account/read",
				},
			})
			return true
		}
	}

	handleAccountRateLimitsRead := func(f mockInFrame) bool {
		if trimmed := bytes.TrimSpace(f.Params); string(trimmed) != "{}" {
			_, _ = fmt.Fprintf(os.Stderr, "account/rateLimits/read expected params={}, got %q\n", string(trimmed))
			return false
		}
		mode := os.Getenv("MOCK_CODEX_QUOTA_MODE")
		switch mode {
		case "plus_success", "account_read_unsupported_but_limits_ok":
			codexSnap := map[string]any{
				"limitId":  "codex",
				"planType": "plus",
				"primary": map[string]any{
					"usedPercent":        25,
					"windowDurationMins": 300,
					"resetsAt":           1797400000,
				},
				"secondary": map[string]any{
					"usedPercent":        82,
					"windowDurationMins": 10080,
					"resetsAt":           1797900000,
				},
				"credits": map[string]any{
					"hasCredits": true,
					"unlimited":  false,
					"balance":    "125",
				},
			}
			sparkSnap := map[string]any{
				"limitId":         "codex_spark",
				"limitName":       "GPT-5.3-Codex-Spark",
				"normalModelSlug": "gpt-5.3-codex-spark",
				"primary": map[string]any{
					"usedPercent":        10,
					"windowDurationMins": 300,
					"resetsAt":           1797405000,
				},
			}
			sendRaw(map[string]any{
				"id": f.ID,
				"result": map[string]any{
					"accountId":            "acct_999",
					"ordinaryUsageAllowed": true,
					"rateLimits":           codexSnap,
					"rateLimitsByLimitId": map[string]any{
						"codex":       codexSnap,
						"codex_spark": sparkSnap,
					},
					"rateLimitResetCredits": map[string]any{
						"availableCount": 2,
						"credits":        []any{},
					},
				},
			})
			return true
		case "account_nil_auth_required", "rate_limits_auth_required":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32600,
					"message": "codex account authentication required",
				},
			})
			return true
		case "apikey_unsupported":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32600,
					"message": "chatgpt authentication required to read rate limits",
				},
			})
			return true
		case "bedrock_unsupported":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32600,
					"message": "codex account authentication required",
				},
			})
			return true
		case "gcp_unsupported":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32600,
					"message": "rate limits are only available for chatgpt accounts",
				},
			})
			return true
		case "transient_429":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32000,
					"message": "HTTP 429 Too Many Requests: please try again later",
				},
			})
			return true
		case "transient_network":
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32000,
					"message": "network error: dial tcp 104.18.0.1:443: connection refused",
				},
			})
			return true
		case "hang":
			time.Sleep(5 * time.Second)
			return false
		default:
			sendRaw(map[string]any{
				"id": f.ID,
				"error": map[string]any{
					"code":    -32601,
					"message": "Method not found: account/rateLimits/read",
				},
			})
			return true
		}
	}

	readFrameHandlingModels := func() (mockInFrame, bool) {
		for {
			f, ok := readFrame()
			if !ok {
				return mockInFrame{}, false
			}
			if f.Method == "model/list" {
				if !handleModelList(f) {
					return mockInFrame{}, false
				}
				continue
			}
			if f.Method == "skills/list" {
				if !handleSkillsList(f) {
					return mockInFrame{}, false
				}
				continue
			}
			return f, true
		}
	}

	// Step 3: Handle standalone `model/list` / `skills/list` / `account/*` OR `thread/start` / `thread/resume`
	threadFrame, ok := readFrame()
	if !ok {
		return 0
	}
	if threadFrame.Method == "model/list" ||
		threadFrame.Method == "skills/list" ||
		threadFrame.Method == "account/read" ||
		threadFrame.Method == "account/rateLimits/read" {
		dispatchStandalone := func(f mockInFrame) bool {
			switch f.Method {
			case "model/list":
				return handleModelList(f)
			case "skills/list":
				return handleSkillsList(f)
			case "account/read":
				return handleAccountRead(f)
			case "account/rateLimits/read":
				return handleAccountRateLimitsRead(f)
			default:
				return true
			}
		}
		if !dispatchStandalone(threadFrame) {
			return 0
		}
		for {
			f, ok := readFrame()
			if !ok {
				return 0
			}
			if !dispatchStandalone(f) {
				return 0
			}
		}
	}

	activeThreadID := os.Getenv("MOCK_RETURN_THREAD_ID")
	if activeThreadID == "" {
		activeThreadID = "thr_default_01"
	}

	expectResume := os.Getenv("MOCK_EXPECT_RESUME_TOK")
	if expectResume != "" {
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
	} else {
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
			if _, ok := readFrameHandlingModels(); !ok {
				return 0
			}
		}

	case "full_turn_stream":
		return runScenarioFullTurnStream(readFrameHandlingModels, sendRaw, activeThreadID)

	case "steer_and_cancel":
		return runScenarioSteerAndCancel(readFrameHandlingModels, sendRaw, activeThreadID)

	case "large_frame_then_crash":
		return runScenarioLargeFrameThenCrash(readFrameHandlingModels, sendRaw, activeThreadID)

	case "permissions_elicitation_and_errors":
		return runScenarioPermissionsElicitationAndErrors(readFrameHandlingModels, sendRaw, activeThreadID)

	case "verify_relative_attachments":
		return runScenarioVerifyRelativeAttachments(readFrameHandlingModels, sendRaw, activeThreadID, os.Getenv("MOCK_EXPECT_CWD"))

	case "verify_peer_awareness_and_env":
		return runScenarioVerifyPeerAwarenessAndEnv(args, readFrameHandlingModels, sendRaw, activeThreadID)

	case "failed_turn_and_empty_item_id":
		return runScenarioFailedTurnAndEmptyItemID(readFrameHandlingModels, sendRaw, activeThreadID, os.Getenv("MOCK_EXPECT_CWD"))

	case "verify_uploaded_inline_images":
		return runScenarioVerifyUploadedInlineImages(readFrameHandlingModels, sendRaw, activeThreadID, os.Getenv("MOCK_IMAGE_PATHS_OUT"))

	case "multi_step_usage_totals":
		return runScenarioMultiStepUsageTotals(readFrameHandlingModels, sendRaw, activeThreadID)

	case "live_rate_limits":
		return runScenarioLiveRateLimits(readFrameHandlingModels, sendRaw, activeThreadID)

	case "ignore_stdin_eof":
		for {
			if _, ok := readFrameHandlingModels(); !ok {
				// Deliberately ignore stdin EOF so Close() exercises Stage 2/3 process termination.
				time.Sleep(10 * time.Second)
				return 0
			}
		}

	case "idle_exit_on_signal_file":
		signalPath := os.Getenv("MOCK_EXIT_SIGNAL_FILE")
		go func() {
			for {
				if signalPath != "" {
					if _, err := os.Stat(signalPath); err == nil {
						os.Exit(1)
					}
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		for {
			if _, ok := readFrameHandlingModels(); !ok {
				return 0
			}
		}

	default:
		for {
			if _, ok := readFrameHandlingModels(); !ok {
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

func runScenarioVerifyRelativeAttachments(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
	workDir string,
) int {
	f, ok := readFrame()
	if !ok || f.Method != "turn/start" {
		return 2
	}
	var ts struct {
		Input []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Path string `json:"path"`
			Name string `json:"name"`
		} `json:"input"`
	}
	_ = json.Unmarshal(f.Params, &ts)
	if len(ts.Input) != 3 {
		_, _ = fmt.Fprintf(os.Stderr, "expected 3 inputs, got %d: %+v\n", len(ts.Input), ts.Input)
		return 2
	}
	wantImg := filepath.Join(workDir, "assets", "screen.png")
	wantFile := filepath.Join(workDir, "internal", "app.go")
	if ts.Input[1].Type != "localImage" || ts.Input[1].Path != wantImg {
		_, _ = fmt.Fprintf(os.Stderr, "localImage path mismatch: got %+v, want %q\n", ts.Input[1], wantImg)
		return 2
	}
	if ts.Input[2].Type != "mention" || ts.Input[2].Path != wantFile || ts.Input[2].Name != "app.go" {
		_, _ = fmt.Fprintf(os.Stderr, "mention mismatch: got %+v, want path=%q name=app.go\n", ts.Input[2], wantFile)
		return 2
	}
	sendRaw(map[string]any{
		"id": f.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": "turn_rel_ok", "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "turn_rel_ok", "status": "completed", "durationMs": 10},
		},
	})
	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func TestAppServerArgsForEnv(t *testing.T) {
	base := codex.AppServerArgs()
	if got := codex.AppServerArgsForEnv(nil); !slices.Equal(got, base) {
		t.Fatalf("nil env should equal AppServerArgs: got %v, want %v", got, base)
	}

	credPath := `C:\Users\skein\run\peer_sess-1.json`
	skeindBin := `C:\Users\skein\bin\skeind.exe`
	skeinBin := `C:\Users\skein\bin\skeind.exe`
	args := codex.AppServerArgsForEnv(map[string]string{
		"SKEIN_PEER_CRED_FILE": credPath,
		"SKEIN_PEER_ADDR":      "127.0.0.1:41234",
		"SKEIN_SESSION_ID":     "sess-1",
		"SKEIN_PROJECT_ID":     "proj-1",
		"SKEIND_BIN":           skeindBin,
		"SKEIN_BIN":            skeinBin,
		"SKEIN_PEER_TOKEN":     "skp_super_secret_must_never_appear_on_argv",
		"OTHER_RANDOM_ENV":     "ignored",
	})
	want := append(slices.Clone(base),
		"-c", "shell_environment_policy.set.SKEIN_PEER_CRED_FILE="+strconv.Quote(credPath),
		"-c", "shell_environment_policy.set.SKEIN_PEER_ADDR="+strconv.Quote("127.0.0.1:41234"),
		"-c", "shell_environment_policy.set.SKEIN_SESSION_ID="+strconv.Quote("sess-1"),
		"-c", "shell_environment_policy.set.SKEIN_PROJECT_ID="+strconv.Quote("proj-1"),
		"-c", "shell_environment_policy.set.SKEIND_BIN="+strconv.Quote(skeindBin),
		"-c", "shell_environment_policy.set.SKEIN_BIN="+strconv.Quote(skeinBin),
	)
	if !slices.Equal(args, want) {
		t.Fatalf("AppServerArgsForEnv mismatch:\n got: %v\nwant: %v", args, want)
	}
	for _, a := range args {
		if strings.Contains(a, "SKEIN_PEER_TOKEN") || strings.Contains(a, "skp_super_secret") {
			t.Fatalf("secret token leaked into codex CLI args: %v", args)
		}
		if strings.HasPrefix(a, "shell_environment_policy.set.PATH=") {
			t.Fatalf("PATH should be inherited from BuildHeadlessEnv rather than overridden on CLI argv: %v", args)
		}
	}

	// Omitting SKEIN_BIN must not emit an empty shell_environment_policy.set.SKEIN_BIN flag.
	argsWithoutBin := codex.AppServerArgsForEnv(map[string]string{
		"SKEIN_SESSION_ID": "sess-2",
		"SKEIN_PEER_TOKEN": "skp_must_stay_hidden",
	})
	for _, a := range argsWithoutBin {
		if strings.Contains(a, "SKEIN_BIN") || strings.Contains(a, "SKEIN_PEER_TOKEN") || strings.Contains(a, "skp_must_stay_hidden") {
			t.Fatalf("unexpected arg in AppServerArgsForEnv without SKEIN_BIN: %v", argsWithoutBin)
		}
	}
}

func TestCodexPeerAwarenessAttachmentAndExtraEnv(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workDir := t.TempDir()
	credPath := filepath.Join(workDir, "peer.json")
	skeindBinDir := t.TempDir()
	skeindBin := filepath.Join(skeindBinDir, "skeind")
	skeinBin := skeindBin
	sink := newRecordingSink()

	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-codex-peer",
		WorktreePath: workDir,
		ExtraEnv: map[string]string{
			"":                     "ignored-empty-key",
			"MOCK_CODEX_SCENARIO":  "verify_peer_awareness_and_env",
			"MOCK_EXPECT_CRED":     credPath,
			"MOCK_EXPECT_SKEIND":   skeindBin,
			"MOCK_EXPECT_BIN":      skeinBin,
			"SKEIN_PEER_CRED_FILE": credPath,
			"SKEIN_PEER_ADDR":      "127.0.0.1:45555",
			"SKEIN_SESSION_ID":     "sess-codex-peer",
			"SKEIN_PROJECT_ID":     "proj-codex-peer",
			"SKEIND_BIN":           skeindBin,
			"SKEIN_BIN":            skeinBin,
			"SKEIN_PEER_TOKEN":     "skp_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-peer-codex",
		Prompt: "Continue API refactor",
		Attachments: []protocol.ContextAttachment{
			{
				Kind:    "peer_awareness",
				Content: "<skein_workspace_peers><peer id=\"sess-b\" status=\"running\"/></skein_workspace_peers>",
			},
		},
	}); err != nil {
		t.Fatalf("StartTurn with peer_awareness failed: %v", err)
	}

	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted {
				if p, ok := ev.Payload.(protocol.TurnCompletedPayload); ok && p.StopReason == "end_turn" {
					return true
				}
			}
		}
		return false
	})
}

func runScenarioVerifyPeerAwarenessAndEnv(
	args []string,
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	wantCred := os.Getenv("MOCK_EXPECT_CRED")
	wantSkeind := os.Getenv("MOCK_EXPECT_SKEIND")
	wantBin := os.Getenv("MOCK_EXPECT_BIN")
	if got := os.Getenv("SKEIN_PEER_CRED_FILE"); got != wantCred {
		_, _ = fmt.Fprintf(os.Stderr, "codex SKEIN_PEER_CRED_FILE mismatch: got %q, want %q\n", got, wantCred)
		return 2
	}
	if got := os.Getenv("SKEIN_SESSION_ID"); got != "sess-codex-peer" {
		_, _ = fmt.Fprintf(os.Stderr, "codex SKEIN_SESSION_ID mismatch: got %q\n", got)
		return 2
	}
	if got := os.Getenv("SKEIND_BIN"); got != wantSkeind {
		_, _ = fmt.Fprintf(os.Stderr, "codex SKEIND_BIN mismatch: got %q, want %q\n", got, wantSkeind)
		return 2
	}
	if got := os.Getenv("SKEIN_BIN"); got != wantBin {
		_, _ = fmt.Fprintf(os.Stderr, "codex SKEIN_BIN mismatch: got %q, want %q\n", got, wantBin)
		return 2
	}
	if wantSkeind != "" {
		wantDir := filepath.Clean(filepath.Dir(wantSkeind))
		pathParts := filepath.SplitList(os.Getenv("PATH"))
		if len(pathParts) == 0 || filepath.Clean(pathParts[0]) != wantDir {
			_, _ = fmt.Fprintf(os.Stderr, "codex PATH missing prepended SKEIND_BIN dir %q: got %v\n", wantDir, pathParts)
			return 2
		}
	}
	wantConfigArgs := []string{
		"shell_environment_policy.set.SKEIN_PEER_CRED_FILE=" + strconv.Quote(wantCred),
		"shell_environment_policy.set.SKEIN_PEER_ADDR=" + strconv.Quote("127.0.0.1:45555"),
		"shell_environment_policy.set.SKEIN_SESSION_ID=" + strconv.Quote("sess-codex-peer"),
		"shell_environment_policy.set.SKEIN_PROJECT_ID=" + strconv.Quote("proj-codex-peer"),
		"shell_environment_policy.set.SKEIND_BIN=" + strconv.Quote(wantSkeind),
		"shell_environment_policy.set.SKEIN_BIN=" + strconv.Quote(wantBin),
	}
	for _, wantArg := range wantConfigArgs {
		if !slices.Contains(args, wantArg) {
			_, _ = fmt.Fprintf(os.Stderr, "codex missing shell_environment_policy arg %q in %v\n", wantArg, args)
			return 2
		}
	}
	for _, a := range args {
		if strings.Contains(a, "SKEIN_PEER_TOKEN") || strings.Contains(a, "skp_0123456789") {
			_, _ = fmt.Fprintf(os.Stderr, "codex leaked secret token into CLI args: %v\n", args)
			return 2
		}
	}

	f, ok := readFrame()
	if !ok || f.Method != "turn/start" {
		return 2
	}
	var ts struct {
		Input []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"input"`
	}
	_ = json.Unmarshal(f.Params, &ts)
	if len(ts.Input) != 1 || ts.Input[0].Type != "text" {
		_, _ = fmt.Fprintf(os.Stderr, "expected single text input, got %+v\n", ts.Input)
		return 2
	}
	text := ts.Input[0].Text
	if !strings.Contains(text, `<context_attachment kind="peer_awareness">`) ||
		!strings.Contains(text, `<skein_workspace_peers><peer id="sess-b" status="running"/></skein_workspace_peers>`) ||
		!strings.Contains(text, "Continue API refactor") {
		_, _ = fmt.Fprintf(os.Stderr, "unexpected peer_awareness turn text: %q\n", text)
		return 2
	}
	sendRaw(map[string]any{
		"id": f.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": "turn_peer_ok", "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "turn_peer_ok", "status": "completed", "durationMs": 10},
		},
	})
	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func TestCodexFailedTurnErrorStatusResetEmptyItemIDAndCwd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workDir := t.TempDir()
	sink := newRecordingSink()
	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-codex-regressions",
		WorktreePath: workDir,
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "failed_turn_and_empty_item_id",
			"MOCK_EXPECT_CWD":     workDir,
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Turn 1: thread/status/changed -> active, empty itemId delta+completed, turn/completed(completed) resets s.status to idle.
	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-ok-1",
		Prompt: "First turn checking cwd and empty item id",
	}); err != nil {
		t.Fatalf("StartTurn #1 failed: %v", err)
	}
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "sk-turn-ok-1" {
				return true
			}
		}
		return false
	})

	// Trigger sessionSnapshotLocked() via SetModel -> status MUST be SessionIdle (not stale SessionRunning!).
	if err := sess.SetModel(ctx, "gpt-5.4-codex"); err != nil {
		t.Fatalf("SetModel after turn #1 failed: %v", err)
	}
	afterTurn1Events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventSessionUpdated {
				if ps, ok := ev.Payload.(protocol.Session); ok && ps.Model == "gpt-5.4-codex" {
					return true
				}
			}
		}
		return false
	})
	var sawIdleSnapshot, sawFallbackDelta, sawFallbackCompleted bool
	for _, ev := range afterTurn1Events {
		switch ev.Type {
		case protocol.EventSessionUpdated:
			if ps, ok := ev.Payload.(protocol.Session); ok && ps.Model == "gpt-5.4-codex" && ps.Status == protocol.SessionIdle {
				sawIdleSnapshot = true
			}
		case protocol.EventMessageDelta:
			if p, ok := ev.Payload.(protocol.MessageDeltaPayload); ok && p.MessageID == "sk-turn-ok-1-msg" && p.Delta == "Fallback ID reply" {
				sawFallbackDelta = true
			}
		case protocol.EventMessageCompleted:
			if p, ok := ev.Payload.(protocol.MessageCompletedPayload); ok && p.MessageID == "sk-turn-ok-1-msg" && p.Content == "Fallback ID reply" {
				sawFallbackCompleted = true
			}
		}
	}
	if !sawIdleSnapshot {
		t.Fatalf("expected SetModel snapshot status=idle after completed turn, events=%+v", afterTurn1Events)
	}
	if !sawFallbackDelta || !sawFallbackCompleted {
		t.Fatalf("expected fallback MessageID sk-turn-ok-1-msg (delta=%v completed=%v)", sawFallbackDelta, sawFallbackCompleted)
	}

	// Turn 2: failed turn/completed MUST emit EventSessionError BEFORE EventTurnCompleted and set s.status = SessionError.
	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "sk-turn-fail-2",
		Prompt: "Second turn failing",
	}); err != nil {
		t.Fatalf("StartTurn #2 failed: %v", err)
	}
	afterTurn2Events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "sk-turn-fail-2" {
				return true
			}
		}
		return false
	})

	errIdx := -1
	doneIdx := -1
	for i, ev := range afterTurn2Events {
		if ev.TurnID != "sk-turn-fail-2" {
			continue
		}
		if ev.Type == protocol.EventSessionError {
			p := ev.Payload.(protocol.SessionErrorPayload)
			if p.Recoverable && strings.Contains(p.Error.Message, "Model execution failed: backend timeout") {
				errIdx = i
			}
		}
		if ev.Type == protocol.EventTurnCompleted {
			p := ev.Payload.(protocol.TurnCompletedPayload)
			if p.StopReason == "error" {
				doneIdx = i
			}
		}
	}
	if errIdx < 0 || doneIdx < 0 || errIdx >= doneIdx {
		t.Fatalf("expected EventSessionError before EventTurnCompleted(error): errIdx=%d doneIdx=%d", errIdx, doneIdx)
	}

	// Trigger sessionSnapshotLocked() via SetModel -> status MUST be SessionError!
	if err := sess.SetModel(ctx, "o4-mini"); err != nil {
		t.Fatalf("SetModel after failed turn failed: %v", err)
	}
	afterSetModel2 := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventSessionUpdated {
				if ps, ok := ev.Payload.(protocol.Session); ok && ps.Model == "o4-mini" {
					return true
				}
			}
		}
		return false
	})
	sawErrorSnapshot := false
	for _, ev := range afterSetModel2 {
		if ev.Type == protocol.EventSessionUpdated {
			if ps, ok := ev.Payload.(protocol.Session); ok && ps.Model == "o4-mini" && ps.Status == protocol.SessionError {
				sawErrorSnapshot = true
			}
		}
	}
	if !sawErrorSnapshot {
		t.Fatalf("expected SetModel snapshot status=error after failed turn, events=%+v", afterSetModel2)
	}
}

func runScenarioFailedTurnAndEmptyItemID(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
	expectCwd string,
) int {
	// Turn 1
	f1, ok := readFrame()
	if !ok || f1.Method != "turn/start" {
		return 2
	}
	var p1 struct {
		Cwd string `json:"cwd"`
	}
	_ = json.Unmarshal(f1.Params, &p1)
	if expectCwd != "" && p1.Cwd != expectCwd {
		_, _ = fmt.Fprintf(os.Stderr, "turn/start #1 cwd mismatch: got %q, want %q\n", p1.Cwd, expectCwd)
		return 2
	}
	sendRaw(map[string]any{
		"id": f1.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": "cturn_1", "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "thread/status/changed",
		"params": map[string]any{
			"threadId": threadID,
			"status":   map[string]any{"type": "active"},
		},
	})
	sendRaw(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "cturn_1",
			"itemId":   "",
			"delta":    "Fallback ID reply",
		},
	})
	sendRaw(map[string]any{
		"method": "item/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "cturn_1",
			"item": map[string]any{
				"id":   "",
				"type": "agentMessage",
				"text": "",
			},
		},
	})
	// Complete Turn 1 WITHOUT sending trailing thread/status/changed idle.
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "cturn_1", "status": "completed", "durationMs": 25},
		},
	})

	// Turn 2
	f2, ok := readFrame()
	if !ok || f2.Method != "turn/start" {
		return 2
	}
	var p2 struct {
		Cwd string `json:"cwd"`
	}
	_ = json.Unmarshal(f2.Params, &p2)
	if expectCwd != "" && p2.Cwd != expectCwd {
		_, _ = fmt.Fprintf(os.Stderr, "turn/start #2 cwd mismatch: got %q, want %q\n", p2.Cwd, expectCwd)
		return 2
	}
	sendRaw(map[string]any{
		"id": f2.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": "cturn_2", "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "thread/status/changed",
		"params": map[string]any{
			"threadId": threadID,
			"status":   map[string]any{"type": "active"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn": map[string]any{
				"id":         "cturn_2",
				"status":     "failed",
				"durationMs": 40,
				"error": map[string]any{
					"message":           "Model execution failed",
					"additionalDetails": "backend timeout",
					"codexErrorInfo":    "internalError",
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

func TestCodexUploadedInlineImageMaterializationAndCleanup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workDir := t.TempDir()
	recordedPathsFile := filepath.Join(t.TempDir(), "materialized-paths.txt")
	sink := newRecordingSink()

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	jpgBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}

	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-codex-inline-img",
		WorktreePath: workDir,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO":  "verify_uploaded_inline_images",
			"MOCK_IMAGE_PATHS_OUT": recordedPathsFile,
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	if err := sess.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-codex-inline-img",
		Prompt: "Analyze uploaded images",
		Attachments: []protocol.ContextAttachment{
			{
				Kind:    "file",
				Path:    "upload.png",
				Content: base64.StdEncoding.EncodeToString(pngBytes),
			},
			{
				Kind:    "file",
				Path:    "camera_shot.jpg",
				Content: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBytes),
			},
		},
	}); err != nil {
		_ = sess.Close()
		t.Fatalf("StartTurn with inline images failed: %v", err)
	}

	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == "turn-codex-inline-img" {
				return true
			}
		}
		return false
	})

	if err := sess.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	rawPaths, err := os.ReadFile(recordedPathsFile)
	if err != nil {
		t.Fatalf("read recorded materialized paths: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawPaths)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 materialized temp image paths, got %d: %q", len(lines), string(rawPaths))
	}
	for _, p := range lines {
		p = strings.TrimSpace(p)
		if p == "" {
			t.Fatal("empty materialized temp path recorded")
		}
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Fatalf("expected materialized temp image %q to be deleted on Close(), statErr=%v", p, statErr)
		}
	}
}

func runScenarioVerifyUploadedInlineImages(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
	outFile string,
) int {
	f, ok := readFrame()
	if !ok || f.Method != "turn/start" {
		return 2
	}
	var ts struct {
		Input []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Path string `json:"path"`
		} `json:"input"`
	}
	_ = json.Unmarshal(f.Params, &ts)
	if len(ts.Input) != 3 {
		_, _ = fmt.Fprintf(os.Stderr, "expected 3 inputs (text + 2 localImages), got %d: %+v\n", len(ts.Input), ts.Input)
		return 2
	}
	if ts.Input[1].Type != "localImage" || !strings.HasSuffix(ts.Input[1].Path, ".png") {
		_, _ = fmt.Fprintf(os.Stderr, "input[1] expected .png localImage, got %+v\n", ts.Input[1])
		return 2
	}
	if ts.Input[2].Type != "localImage" || !strings.HasSuffix(ts.Input[2].Path, ".jpg") {
		_, _ = fmt.Fprintf(os.Stderr, "input[2] expected .jpg localImage, got %+v\n", ts.Input[2])
		return 2
	}
	raw1, err1 := os.ReadFile(ts.Input[1].Path)
	raw2, err2 := os.ReadFile(ts.Input[2].Path)
	if err1 != nil || len(raw1) < 8 || raw1[0] != 0x89 || raw1[1] != 'P' {
		_, _ = fmt.Fprintf(os.Stderr, "materialized PNG invalid: err=%v raw=%x\n", err1, raw1)
		return 2
	}
	if err2 != nil || len(raw2) < 3 || raw2[0] != 0xFF || raw2[1] != 0xD8 {
		_, _ = fmt.Fprintf(os.Stderr, "materialized JPEG invalid: err=%v raw=%x\n", err2, raw2)
		return 2
	}
	if outFile != "" {
		_ = os.WriteFile(outFile, []byte(ts.Input[1].Path+"\n"+ts.Input[2].Path+"\n"), 0o600)
	}

	sendRaw(map[string]any{
		"id": f.ID,
		"result": map[string]any{
			"turn": map[string]any{"id": "turn_inline_img_ok", "status": "inProgress"},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "turn_inline_img_ok", "status": "completed", "durationMs": 15},
		},
	})
	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func TestCodexMultiStepUsageTotalsCacheWriteAndActiveModel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sink := newRecordingSink()
	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-codex-usage-totals",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "multi_step_usage_totals",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	amp, ok := sess.(adapter.ActiveModelProvider)
	if !ok {
		t.Fatal("Codex Session must implement adapter.ActiveModelProvider")
	}
	if got := amp.ActiveModel(); got != "gpt-5.3-codex" {
		t.Fatalf("initial ActiveModel() = %q, want %q", got, "gpt-5.3-codex")
	}

	waitTurnDone := func(turnID string) protocol.TurnCompletedPayload {
		t.Helper()
		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.Type == protocol.EventTurnCompleted && ev.TurnID == turnID {
					return true
				}
			}
			return false
		})
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == turnID {
				return ev.Payload.(protocol.TurnCompletedPayload)
			}
		}
		t.Fatalf("missing TurnCompleted for %s", turnID)
		return protocol.TurnCompletedPayload{}
	}

	// Turn 1: two steps within one turn -> must emit exact cumulative total (not just last step!).
	if err := sess.StartTurn(ctx, adapter.TurnRequest{TurnID: "sk-usage-1", Prompt: "multi-step turn 1"}); err != nil {
		t.Fatalf("Turn 1 StartTurn: %v", err)
	}
	done1 := waitTurnDone("sk-usage-1")
	if done1.Harness != protocol.HarnessCodex || done1.Model != "gpt-5.3-codex" {
		t.Fatalf("Turn 1 Harness/Model = (%q, %q)", done1.Harness, done1.Model)
	}
	want1 := protocol.TokenUsage{
		InputTokens:      2600,
		OutputTokens:     400,
		ReasoningTokens:  90,
		CachedTokens:     1100,
		CacheWriteTokens: 170,
		ContextTokens:    1970,
	}
	if done1.Usage == nil || *done1.Usage != want1 {
		t.Fatalf("Turn 1 Usage = %+v, want %+v", done1.Usage, want1)
	}

	// Switch model before Turn 2 -> ActiveModel() and Turn 2 Model must update.
	if err := sess.SetModel(ctx, "gpt-5.4-codex"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if got := amp.ActiveModel(); got != "gpt-5.4-codex" {
		t.Fatalf("post-SetModel ActiveModel() = %q, want %q", got, "gpt-5.4-codex")
	}

	// Turn 2: two steps with cumulative thread totals -> must emit exact delta (latestTotal - prevThreadTotal).
	if err := sess.StartTurn(ctx, adapter.TurnRequest{TurnID: "sk-usage-2", Prompt: "multi-step turn 2"}); err != nil {
		t.Fatalf("Turn 2 StartTurn: %v", err)
	}
	done2 := waitTurnDone("sk-usage-2")
	if done2.Harness != protocol.HarnessCodex || done2.Model != "gpt-5.4-codex" {
		t.Fatalf("Turn 2 Harness/Model = (%q, %q)", done2.Harness, done2.Model)
	}
	want2 := protocol.TokenUsage{
		InputTokens:      1800,
		OutputTokens:     300,
		ReasoningTokens:  60,
		CachedTokens:     1200,
		CacheWriteTokens: 120,
		ContextTokens:    1020,
	}
	if done2.Usage == nil || *done2.Usage != want2 {
		t.Fatalf("Turn 2 Usage = %+v, want %+v", done2.Usage, want2)
	}

	// Turn 3: counter reset/compaction (total < prevThreadTotal) -> treated as fresh baseline.
	if err := sess.StartTurn(ctx, adapter.TurnRequest{TurnID: "sk-usage-3", Prompt: "post-compaction turn 3"}); err != nil {
		t.Fatalf("Turn 3 StartTurn: %v", err)
	}
	done3 := waitTurnDone("sk-usage-3")
	if done3.Harness != protocol.HarnessCodex || done3.Model != "gpt-5.4-codex" {
		t.Fatalf("Turn 3 Harness/Model = (%q, %q)", done3.Harness, done3.Model)
	}
	want3 := protocol.TokenUsage{
		InputTokens:      900,
		OutputTokens:     120,
		ReasoningTokens:  20,
		CachedTokens:     300,
		CacheWriteTokens: 40,
		ContextTokens:    1060,
	}
	if done3.Usage == nil || *done3.Usage != want3 {
		t.Fatalf("Turn 3 Usage = %+v, want %+v", done3.Usage, want3)
	}
}

func runScenarioMultiStepUsageTotals(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	// Turn 1: 2 steps in one turn.
	f1, ok := readFrame()
	if !ok || f1.Method != "turn/start" {
		return 2
	}
	sendRaw(map[string]any{
		"id":     f1.ID,
		"result": map[string]any{"turn": map[string]any{"id": "turn_ms_1", "status": "inProgress"}},
	})
	sendRaw(map[string]any{
		"method": "thread/tokenUsage/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "turn_ms_1",
			"tokenUsage": map[string]any{
				"last": map[string]any{
					"inputTokens":           1000,
					"outputTokens":          150,
					"reasoningOutputTokens": 30,
					"cachedInputTokens":     200,
					"cacheWriteInputTokens": 50,
					"totalTokens":           1150,
				},
				"total": map[string]any{
					"inputTokens":           1000,
					"outputTokens":          150,
					"reasoningOutputTokens": 30,
					"cachedInputTokens":     200,
					"cacheWriteInputTokens": 50,
					"totalTokens":           1150,
				},
			},
		},
	})
	sendRaw(map[string]any{
		"method": "thread/tokenUsage/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "turn_ms_1",
			"tokenUsage": map[string]any{
				"last": map[string]any{
					"inputTokens":           1600,
					"outputTokens":          250,
					"reasoningOutputTokens": 60,
					"cachedInputTokens":     900,
					"cacheWriteInputTokens": 120,
					"totalTokens":           1850,
				},
				"total": map[string]any{
					"inputTokens":           2600,
					"outputTokens":          400,
					"reasoningOutputTokens": 90,
					"cachedInputTokens":     1100,
					"cacheWriteInputTokens": 170,
					"totalTokens":           3000,
				},
			},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "turn_ms_1", "status": "completed", "durationMs": 200},
		},
	})

	// Turn 2: 2 steps with cumulative totals.
	f2, ok := readFrame()
	if !ok || f2.Method != "turn/start" {
		return 2
	}
	sendRaw(map[string]any{
		"id":     f2.ID,
		"result": map[string]any{"turn": map[string]any{"id": "turn_ms_2", "status": "inProgress"}},
	})
	sendRaw(map[string]any{
		"method": "thread/tokenUsage/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "turn_ms_2",
			"tokenUsage": map[string]any{
				"last": map[string]any{
					"inputTokens":           1000,
					"outputTokens":          150,
					"reasoningOutputTokens": 30,
					"cachedInputTokens":     600,
					"cacheWriteInputTokens": 50,
					"totalTokens":           1150,
				},
				"total": map[string]any{
					"inputTokens":           3600,
					"outputTokens":          550,
					"reasoningOutputTokens": 120,
					"cachedInputTokens":     1700,
					"cacheWriteInputTokens": 220,
					"totalTokens":           4150,
				},
			},
		},
	})
	sendRaw(map[string]any{
		"method": "thread/tokenUsage/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "turn_ms_2",
			"tokenUsage": map[string]any{
				"last": map[string]any{
					"inputTokens":           800,
					"outputTokens":          150,
					"reasoningOutputTokens": 30,
					"cachedInputTokens":     600,
					"cacheWriteInputTokens": 70,
					"totalTokens":           950,
				},
				"total": map[string]any{
					"inputTokens":           4400,
					"outputTokens":          700,
					"reasoningOutputTokens": 150,
					"cachedInputTokens":     2300,
					"cacheWriteInputTokens": 290,
					"totalTokens":           5100,
				},
			},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "turn_ms_2", "status": "completed", "durationMs": 220},
		},
	})

	// Turn 3: counter reset/compaction where total < prevThreadTotal.
	f3, ok := readFrame()
	if !ok || f3.Method != "turn/start" {
		return 2
	}
	sendRaw(map[string]any{
		"id":     f3.ID,
		"result": map[string]any{"turn": map[string]any{"id": "turn_ms_3", "status": "inProgress"}},
	})
	sendRaw(map[string]any{
		"method": "thread/tokenUsage/updated",
		"params": map[string]any{
			"threadId": threadID,
			"turnId":   "turn_ms_3",
			"tokenUsage": map[string]any{
				"last": map[string]any{
					"inputTokens":           900,
					"outputTokens":          120,
					"reasoningOutputTokens": 20,
					"cachedInputTokens":     300,
					"cacheWriteInputTokens": 40,
					"totalTokens":           1020,
				},
				"total": map[string]any{
					"inputTokens":           900,
					"outputTokens":          120,
					"reasoningOutputTokens": 20,
					"cachedInputTokens":     300,
					"cacheWriteInputTokens": 40,
					"totalTokens":           1020,
				},
			},
		},
	})
	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": "turn_ms_3", "status": "completed", "durationMs": 95},
		},
	})

	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}

func TestIdleSubprocessExitTransitionsToStoppedWithoutError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	signalPath := filepath.Join(t.TempDir(), "exit-now")
	sink := newRecordingSink()
	drv := codex.NewDriver(testExecutable(t))
	sess, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-codex-idle-exit",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO":   "idle_exit_on_signal_file",
			"MOCK_EXIT_SIGNAL_FILE": signalPath,
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Trigger unexpected subprocess exit while the session is completely idle.
	if err := os.WriteFile(signalPath, []byte("exit"), 0o600); err != nil {
		t.Fatalf("write exit signal file: %v", err)
	}

	events := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.Type == protocol.EventSessionUpdated {
				if snap, ok := ev.Payload.(protocol.Session); ok && snap.Status == protocol.SessionStopped {
					return true
				}
			}
		}
		return false
	})

	var stoppedSnap *protocol.Session
	for _, ev := range events {
		if ev.Type == protocol.EventSessionError {
			t.Fatalf("idle Codex subprocess exit must NOT emit EventSessionError, got: %+v", ev.Payload)
		}
		if ev.Type == protocol.EventSessionUpdated {
			if snap, ok := ev.Payload.(protocol.Session); ok && snap.Status == protocol.SessionStopped {
				cp := snap
				stoppedSnap = &cp
			}
		}
	}
	if stoppedSnap == nil {
		t.Fatal("expected EventSessionUpdated with Status == SessionStopped")
	}
	if stoppedSnap.ID != "sess-codex-idle-exit" || stoppedSnap.Harness != protocol.HarnessCodex || stoppedSnap.Model != "gpt-5.3-codex" {
		t.Fatalf("unexpected stopped session snapshot: %+v", *stoppedSnap)
	}

	// Subsequent StartTurn fails cleanly with *protocol.RPCError rather than hanging.
	turnErr := sess.StartTurn(ctx, adapter.TurnRequest{TurnID: "after-idle-exit", Prompt: "ping"})
	if turnErr == nil {
		t.Fatal("expected StartTurn after idle subprocess exit to fail")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(turnErr, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError after idle exit, got %T: %v", turnErr, turnErr)
	}
}

func runScenarioLiveRateLimits(
	readFrame func() (mockInFrame, bool),
	sendRaw func(map[string]any),
	threadID string,
) int {
	f1, ok := readFrame()
	if !ok || f1.Method != "turn/start" {
		return 2
	}
	turnID := "turn_live_rl_1"
	sendRaw(map[string]any{
		"id":     f1.ID,
		"result": map[string]any{"turn": map[string]any{"id": turnID, "status": "inProgress"}},
	})

	// 1. Full initial snapshot with planType, credits, primary (5h), secondary (7d).
	sendRaw(map[string]any{
		"method": "account/rateLimits/updated",
		"params": map[string]any{
			"rateLimits": map[string]any{
				"limitId":  "codex",
				"planType": "pro",
				"primary": map[string]any{
					"usedPercent":        20,
					"windowDurationMins": 300,
					"resetsAt":           1797400000,
				},
				"secondary": map[string]any{
					"usedPercent":        45,
					"windowDurationMins": 10080,
					"resetsAt":           1797900000,
				},
				"credits": map[string]any{
					"hasCredits": true,
					"unlimited":  false,
					"balance":    "250",
				},
			},
		},
	})

	// 2. Sparse rolling update: omits planType, credits, secondary, limitId, windowDurationMins, resetsAt!
	// Previously observed metadata MUST be preserved!
	sendRaw(map[string]any{
		"method": "account/rateLimits/updated",
		"params": map[string]any{
			"rateLimits": map[string]any{
				"primary": map[string]any{
					"usedPercent": 85,
				},
			},
		},
	})

	// 3. Separate model bucket update (`codex_spark`) MUST NOT clobber primary `codex` bucket.
	sendRaw(map[string]any{
		"method": "account/rateLimits/updated",
		"params": map[string]any{
			"rateLimits": map[string]any{
				"limitId":         "codex_spark",
				"limitName":       "GPT-5.3-Codex-Spark",
				"normalModelSlug": "gpt-5.3-codex-spark",
				"primary": map[string]any{
					"usedPercent":        12,
					"windowDurationMins": 300,
					"resetsAt":           1797401111,
				},
			},
		},
	})

	sendRaw(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{
			"threadId": threadID,
			"turn":     map[string]any{"id": turnID, "status": "completed", "durationMs": 30},
		},
	})

	for {
		if _, ok := readFrame(); !ok {
			return 0
		}
	}
}
