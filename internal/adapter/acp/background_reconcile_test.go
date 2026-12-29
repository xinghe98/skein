package acp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func waitForMatchingEvent(t *testing.T, sink *recordingSink, timeout time.Duration, pred func(recordedEvent) bool) recordedEvent {
	t.Helper()
	var matched recordedEvent
	sink.waitFor(t, timeout, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if pred(ev) {
				matched = ev
				return true
			}
		}
		return false
	})
	return matched
}

func TestDiffReplayedMessages(t *testing.T) {
	cases := []struct {
		name     string
		replayed []string
		baseline []string
		want     []string
	}{
		{
			name:     "exact_one_to_one_prefix_with_new_reactive_reply",
			replayed: []string{"WAITING_BG", "FINAL_WAKE_SUCCESS: BG_PROBE_OK"},
			baseline: []string{"WAITING_BG"},
			want:     []string{"FINAL_WAKE_SUCCESS: BG_PROBE_OK"},
		},
		{
			name:     "no_new_messages",
			replayed: []string{"SCHED_ARMED"},
			baseline: []string{"SCHED_ARMED"},
			want:     nil,
		},
		{
			name:     "split_replayed_chunks_matching_single_baseline_message",
			replayed: []string{"SCHED_", "ARMED", "SCHED_RECEIVED_99"},
			baseline: []string{"SCHED_ARMED"},
			want:     []string{"SCHED_RECEIVED_99"},
		},
		{
			name:     "merged_single_chunk_containing_baseline_and_suffix",
			replayed: []string{"ARMED\nNOW DONE"},
			baseline: []string{"ARMED"},
			want:     []string{"\nNOW DONE"},
		},
		{
			name:     "empty_baseline_returns_all",
			replayed: []string{"hello", "world"},
			baseline: nil,
			want:     []string{"hello", "world"},
		},
		{
			name:     "drift_fallback_uses_count",
			replayed: []string{"compacted", "new reactive reply"},
			baseline: []string{"original"},
			want:     []string{"new reactive reply"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := diffReplayedMessages(tc.replayed, tc.baseline)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("diffReplayedMessages(%q, %q) = %q, want %q", tc.replayed, tc.baseline, got, tc.want)
			}
		})
	}
}

func TestACPUnsolicitedSessionUpdateCapturedAndSettled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Initial reply"),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink := newRecordingSink()
	drv := NewOpenCodeDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-acp-unsolicited",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = hRaw.Close() }()

	sh := hRaw.(*sessionHandle)
	sh.mu.Lock()
	sh.bgTimingOverride = &bgWatchTiming{unsolicitedSettle: 40 * time.Millisecond}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "hello"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1"
	})

	// Push an unsolicited thought + assistant message after end_turn (activeTurn == nil).
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentThoughtText("Waking up from background event..."),
	})
	_ = agent.peer().SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "ses_subproc_1",
		Update:    acp.UpdateAgentMessageText("Background task finished!"),
	})

	completedEv := waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-")
	})

	events := sink.snapshot()
	var sawThought, sawDelta, sawCompleted bool
	for _, ev := range events {
		if ev.turnID != completedEv.turnID {
			continue
		}
		switch ev.typ {
		case protocol.EventThoughtDelta:
			if p, ok := ev.payload.(protocol.ThoughtDeltaPayload); ok && strings.Contains(p.Delta, "Waking up") {
				sawThought = true
			}
		case protocol.EventMessageDelta:
			if p, ok := ev.payload.(protocol.MessageDeltaPayload); ok && strings.Contains(p.Delta, "Background task finished!") {
				sawDelta = true
			}
		case protocol.EventMessageCompleted:
			if p, ok := ev.payload.(protocol.MessageCompletedPayload); ok && p.Content == "Background task finished!" {
				sawCompleted = true
			}
		}
	}
	if !sawThought || !sawDelta || !sawCompleted {
		t.Fatalf("unsolicited ACP updates missing: thought=%v delta=%v completed=%v (events=%+v)", sawThought, sawDelta, sawCompleted, events)
	}
}

func TestAntigravityBackgroundReconcileCapturesPostTurnReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var loadStep atomic.Int32
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		rawIn := json.RawMessage(`{"CommandLine":"sleep 6 && echo BG_PROBE_OK","WaitMsBeforeAsync":500}`)
		name := "run_command"
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "call_bg_1",
					Name:          &name,
					Title:         "sleep 6 && echo BG_PROBE_OK",
					Kind:          acp.ToolKindExecute,
					Status:        acp.ToolCallStatusInProgress,
					RawInput:      rawIn,
				},
			},
		})
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("WAITING_BG"),
		})
		// Return end_turn while call_bg_1 is STILL in_progress (exact agy 1.5.9 behavior).
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		step := loadStep.Add(1)
		name := "run_command"
		conn := a.peer()
		switch step {
		case 1:
			// Poll 1: tool still in_progress, replayed BEFORE user_message_chunk (exact agy 1.5.9 behavior).
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_bg_1",
						Name:          &name,
						Title:         "sleep 6 && echo BG_PROBE_OK",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusInProgress,
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("run bg cmd"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("WAITING_BG"),
			})

		case 2:
			// Poll 2: background tool completed, reactive LLM is still thinking (no new message yet).
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("run bg cmd"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_bg_1",
						Name:          &name,
						Title:         "sleep 6 && echo BG_PROBE_OK",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusCompleted,
						Content: []acp.ToolCallContent{
							acp.ToolContent(acp.TextBlock("BG_PROBE_OK")),
						},
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("WAITING_BG"),
			})

		default:
			// Poll 3+: reactive wakeup assistant message has appeared after WAITING_BG.
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("run bg cmd"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_bg_1",
						Name:          &name,
						Title:         "sleep 6 && echo BG_PROBE_OK",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusCompleted,
						Content: []acp.ToolCallContent{
							acp.ToolContent(acp.TextBlock("BG_PROBE_OK")),
						},
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("WAITING_BG"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("FINAL_WAKE_SUCCESS: BG_PROBE_OK"),
			})
		}

		a.mu.Lock()
		opts := a.buildConfigOptionsLocked()
		a.mu.Unlock()
		return acp.LoadSessionResponse{ConfigOptions: opts}, nil
	}

	sink := newRecordingSink()
	drv := NewAntigravityDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-agy-bg-reconcile",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = hRaw.Close() }()

	sh := hRaw.(*sessionHandle)
	sh.mu.Lock()
	sh.bgTimingOverride = &bgWatchTiming{
		pollInitial:   20 * time.Millisecond,
		pollMax:       40 * time.Millisecond,
		settleTimeout: 2 * time.Second,
		quietConfirm:  35 * time.Millisecond,
	}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "run bg cmd"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	// Wait for the reactive ext-turn to complete autonomously without any Turn 2 prompt!
	reactiveDone := waitForMatchingEvent(t, sink, 4*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-")
	})

	events := sink.snapshot()
	waitingCount := 0
	finalCount := 0
	sawBgToolOutput := false
	for _, ev := range events {
		switch ev.typ {
		case protocol.EventMessageCompleted:
			p := ev.payload.(protocol.MessageCompletedPayload)
			if p.Content == "WAITING_BG" {
				waitingCount++
			}
			if p.Content == "FINAL_WAKE_SUCCESS: BG_PROBE_OK" && ev.turnID == reactiveDone.turnID {
				finalCount++
			}
		case protocol.EventToolCallUpdated:
			p := ev.payload.(protocol.ToolCallUpdatePayload)
			if p.ToolCallID == "call_bg_1" && ev.turnID == reactiveDone.turnID && strings.Contains(p.OutputDelta, "BG_PROBE_OK") {
				sawBgToolOutput = true
			}
		}
	}
	if waitingCount != 1 {
		t.Fatalf("WAITING_BG emitted %d times, want exactly 1 (must never duplicate baseline)", waitingCount)
	}
	if finalCount != 1 {
		t.Fatalf("FINAL_WAKE_SUCCESS emitted %d times, want exactly 1", finalCount)
	}
	if !sawBgToolOutput {
		t.Fatalf("expected reactive EventToolCallUpdated with BG_PROBE_OK output on %s", reactiveDone.turnID)
	}
}

func TestAntigravityBackgroundReconcileSkipsDaemonTools(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		rawIn := json.RawMessage(`{"CommandLine":"npm run dev","IsDaemon":true,"WaitMsBeforeAsync":500}`)
		name := "run_command"
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "call_daemon_1",
					Name:          &name,
					Title:         "npm run dev",
					Kind:          acp.ToolKindExecute,
					Status:        acp.ToolCallStatusInProgress,
					RawInput:      rawIn,
				},
			},
		})
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Dev server started."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink := newRecordingSink()
	drv := NewAntigravityDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-agy-daemon-skip",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = hRaw.Close() }()

	sh := hRaw.(*sessionHandle)
	sh.mu.Lock()
	sh.bgTimingOverride = &bgWatchTiming{pollInitial: 15 * time.Millisecond, pollMax: 30 * time.Millisecond}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "start dev server"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1"
	})

	time.Sleep(100 * time.Millisecond)
	agent.mu.Lock()
	loads := agent.loadCalls
	agent.mu.Unlock()
	if loads != 0 {
		t.Fatalf("daemon tool triggered %d session/load calls, want 0", loads)
	}
}

func TestAntigravityBackgroundReconcileCancelledByNewTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var promptCount atomic.Int32
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := promptCount.Add(1)
		if n == 1 {
			name := "run_command"
			_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_long_1",
						Name:          &name,
						Title:         "long build",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusInProgress,
					},
				},
			})
			_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Building..."),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Turn 2 ok"),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		name := "run_command"
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "call_long_1",
					Name:          &name,
					Title:         "long build",
					Kind:          acp.ToolKindExecute,
					Status:        acp.ToolCallStatusInProgress,
				},
			},
		})
		a.mu.Lock()
		opts := a.buildConfigOptionsLocked()
		a.mu.Unlock()
		return acp.LoadSessionResponse{ConfigOptions: opts}, nil
	}

	sink := newRecordingSink()
	drv := NewAntigravityDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-agy-cancel-reconcile",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = hRaw.Close() }()

	sh := hRaw.(*sessionHandle)
	sh.mu.Lock()
	sh.bgTimingOverride = &bgWatchTiming{pollInitial: 20 * time.Millisecond, pollMax: 40 * time.Millisecond}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "build"}); err != nil {
		t.Fatalf("StartTurn 1: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1"
	})

	// Wait until at least one background poll ran.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		agent.mu.Lock()
		n := agent.loadCalls
		agent.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Start Turn 2: must stop the background reconciler cleanly without racing.
	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "status?"}); err != nil {
		t.Fatalf("StartTurn 2: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-2"
	})

	agent.mu.Lock()
	loadsAfterTurn2 := agent.loadCalls
	agent.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	agent.mu.Lock()
	loadsLater := agent.loadCalls
	agent.mu.Unlock()
	if loadsLater != loadsAfterTurn2 {
		t.Fatalf("background reconciler kept polling after Turn 2: %d -> %d", loadsAfterTurn2, loadsLater)
	}
}
