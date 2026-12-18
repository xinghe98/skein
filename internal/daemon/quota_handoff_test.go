package daemon_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

type failingResumeDriver struct {
	*handoffRecordingDriver
	mu               sync.Mutex
	failResumeTokens map[string]bool
}

func (d *failingResumeDriver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	shouldFail := cfg.ResumeToken != "" && d.failResumeTokens[cfg.ResumeToken]
	d.mu.Unlock()
	if shouldFail {
		return nil, errors.New("upstream rejected stale resume token")
	}
	return d.handoffRecordingDriver.StartSession(ctx, cfg)
}

type quotaFailingHandle struct {
	*handoffRecordingHandle
	failFirstTurn sync.Once
}

func (h *quotaFailingHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	failed := false
	h.failFirstTurn.Do(func() {
		failed = true
		go func() {
			_ = h.cfg.Sink.Emit(context.Background(), protocol.EventSessionError, req.TurnID, protocol.SessionErrorPayload{
				Recoverable: true,
				Error: *protocol.NewRPCError(
					protocol.CodeInternalError,
					protocol.ErrInternal,
					"ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
					nil,
				),
			})
			_ = h.cfg.Sink.Emit(context.Background(), protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
				TurnID:     req.TurnID,
				StopReason: "error",
				Harness:    protocol.HarnessAntigravity,
			})
		}()
	})
	if failed {
		return nil
	}
	return h.handoffRecordingHandle.StartTurn(ctx, req)
}

type quotaFailingDriver struct {
	*handoffRecordingDriver
}

func (d *quotaFailingDriver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	h, err := d.handoffRecordingDriver.StartSession(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &quotaFailingHandle{handoffRecordingHandle: h.(*handoffRecordingHandle)}, nil
}

func TestSessionQuotaExhausted_SetHarnessResetsErrorAndContinuesWithHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvA := &quotaFailingDriver{handoffRecordingDriver: newHandoffRecordingDriver(protocol.HarnessAntigravity)}
	drvB := &failingResumeDriver{
		handoffRecordingDriver: newHandoffRecordingDriver(protocol.HarnessCodex),
		failResumeTokens:       make(map[string]bool),
	}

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
		Title:     "quota-handoff",
		Harness:   protocol.HarnessAntigravity,
		Model:     "gemini-4-neon",
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Start a turn on Harness A that exhausts quota.
	var turn1 struct {
		TurnID string `json:"turn_id"`
	}
	if err := cli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Please review the autocrop module",
	}, &turn1); err != nil {
		t.Fatalf("turn.start: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, turn1.TurnID)

	// Verify EventSessionError was upgraded to ERR_QUOTA_EXHAUSTED in the event log.
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID, Limit: 100})
	if err != nil {
		t.Fatalf("replay events: %v", err)
	}
	sawQuotaCode := false
	for _, ev := range rep.Events {
		if ev.Type == protocol.EventSessionError {
			if strings.Contains(string(ev.Payload), string(protocol.ErrQuotaExhausted)) {
				sawQuotaCode = true
			}
		}
	}
	if !sawQuotaCode {
		t.Fatalf("expected EventSessionError upgraded to %s", protocol.ErrQuotaExhausted)
	}

	// Verify session is settled in SessionError.
	curSess, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if curSess.Status != protocol.SessionError {
		t.Fatalf("status after quota error = %q, want %q", curSess.Status, protocol.SessionError)
	}

	// Switch harness to Codex -> MUST succeed and reset status to SessionIdle!
	var switched protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5.4",
	}, &switched); err != nil {
		t.Fatalf("session.set_harness after quota error failed: %v", err)
	}
	if switched.Harness != protocol.HarnessCodex {
		t.Fatalf("switched harness = %q, want codex", switched.Harness)
	}
	if switched.Status != protocol.SessionIdle {
		t.Fatalf("switched status = %q, want %q (must clear SessionError)", switched.Status, protocol.SessionIdle)
	}

	// Continuing on the new harness MUST succeed and include handoff context.
	var turn2 struct {
		TurnID string `json:"turn_id"`
	}
	if err := cli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "继续",
	}, &turn2); err != nil {
		t.Fatalf("turn.start on new harness failed: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, turn2.TurnID)

	_, handlesB := drvB.Snapshot()
	if len(handlesB) != 1 {
		t.Fatalf("expected 1 handle on drvB, got %d", len(handlesB))
	}
	promptsB := handlesB[0].ReceivedPrompts()
	if len(promptsB) != 1 || !strings.Contains(promptsB[0], "继续") || !strings.Contains(promptsB[0], "autocrop") {
		t.Fatalf("expected handoff + prompt on codex, got %#v", promptsB)
	}

	// Now mark Codex's resume token as rejected by upstream, switch back to Antigravity,
	// then switch back to Codex -> MUST fall back cleanly to fresh session + full handoff!
	staleTokenB := handlesB[0].ResumeToken()
	drvB.mu.Lock()
	drvB.failResumeTokens[staleTokenB] = true
	drvB.mu.Unlock()

	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessAntigravity,
	}, &switched); err != nil {
		t.Fatalf("switch back to agy failed: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessCodex,
	}, &switched); err != nil {
		t.Fatalf("switch back to codex with stale resume token should fall back cleanly, got error: %v", err)
	}
	if switched.Status != protocol.SessionIdle {
		t.Fatalf("fallback switch status = %q, want idle", switched.Status)
	}
}
