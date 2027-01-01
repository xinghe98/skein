package acp

import (
	"context"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestACPReplayTailSuppressesTerminalToolAndTrailingChunks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		name := "edit_file"
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					ToolCallId: "call_done_1",
					Name:       &name,
					Title:      "File foo.go",
					Kind:       acp.ToolKindEdit,
					Status:     acp.ToolCallStatusCompleted,
				},
			},
		})
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Turn 1 complete."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink := newRecordingSink()
	drv := NewOpenCodeDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-replay-tail",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = hRaw.Close() }()

	sh := hRaw.(*sessionHandle)
	sh.mu.Lock()
	sh.bgTimingOverride = &bgWatchTiming{unsolicitedSettle: 120 * time.Millisecond}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "edit foo"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1"
	})
	beforeCount := len(sink.snapshot())

	// Simulate Antigravity streaming historical replay asynchronously AFTER LoadSession returned:
	// already-terminal ToolCall + ToolCallUpdate + trailing thought & assistant message chunks.
	name := "edit_file"
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				ToolCallId: "call_done_1",
				Name:       &name,
				Title:      "File foo.go",
				Kind:       acp.ToolKindEdit,
				Status:     acp.ToolCallStatusCompleted,
			},
		},
	})
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update: acp.SessionUpdate{
			ToolCallUpdate: &acp.SessionToolCallUpdate{
				SessionUpdate: "tool_call_update",
				ToolCallId:    "call_done_1",
				Status:        acp.PatchSet(acp.ToolCallStatusCompleted),
			},
		},
	})
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentThoughtText("Stale replayed thought"),
	})
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentMessageText("Turn 1 complete."),
	})

	time.Sleep(180 * time.Millisecond)
	for _, ev := range sink.snapshot()[beforeCount:] {
		t.Fatalf("expected late historical replay to be completely suppressed, got %+v", ev)
	}

	// After the replay tail window expires, genuine live unsolicited updates still work normally.
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentMessageText("Genuine reactive reply."),
	})
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		if ev.typ != protocol.EventMessageCompleted || !strings.HasPrefix(ev.turnID, "ext-turn-") {
			return false
		}
		p, ok := ev.payload.(protocol.MessageCompletedPayload)
		return ok && p.Content == "Genuine reactive reply."
	})
}

func TestACPReplayTailClearedByNewToolAndSystemWakeupGuard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agent := newMockACPAgent()
	sink := newRecordingSink()
	drv := NewOpenCodeDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-replay-tail-wakeup",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = hRaw.Close() }()

	sh := hRaw.(*sessionHandle)
	sh.mu.Lock()
	sh.bgTimingOverride = &bgWatchTiming{unsolicitedSettle: 300 * time.Millisecond}
	sh.bgWatchCancel = func() {}
	sh.seenToolTerminal["call_old"] = acp.ToolCallStatusCompleted
	sh.mu.Unlock()
	defer func() {
		sh.mu.Lock()
		sh.bgWatchCancel = nil
		sh.mu.Unlock()
	}()

	// 1. Non-wakeup UserMessageChunk during active bg watch arms replay tail suppression.
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateUserMessageText("Original historical user prompt"),
	})
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentMessageText("Stale replayed assistant reply"),
	})
	time.Sleep(80 * time.Millisecond)
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("expected non-wakeup UserMessageChunk to suppress trailing replay, got %+v", sink.snapshot())
	}

	// 2. A brand-new unseen ToolCall immediately clears replayTailUntil and emits normally.
	newName := "run_command"
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				ToolCallId: "call_fresh_1",
				Name:       &newName,
				Title:      "Run echo ok",
				Kind:       acp.ToolKindExecute,
				Status:     acp.ToolCallStatusCompleted,
			},
		},
	})
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		if ev.typ != protocol.EventToolCallStarted || !strings.HasPrefix(ev.turnID, "ext-turn-") {
			return false
		}
		p, ok := ev.payload.(protocol.ToolCallPayload)
		return ok && p.ToolCallID == "call_fresh_1"
	})

	// 3. System wakeup UserMessageChunk MUST NOT arm replayTailUntil.
	sh.mu.Lock()
	sh.replayTailUntil = time.Time{}
	sh.mu.Unlock()
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateUserMessageText("<SYSTEM_MESSAGE>Subagent completed</SYSTEM_MESSAGE>"),
	})
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentMessageText("Live wakeup answer"),
	})
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		if ev.typ != protocol.EventMessageCompleted || !strings.HasPrefix(ev.turnID, "ext-turn-") {
			return false
		}
		p, ok := ev.payload.(protocol.MessageCompletedPayload)
		return ok && p.Content == "Live wakeup answer"
	})
}
