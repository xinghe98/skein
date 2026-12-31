package acp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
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
	var inTurn2 atomic.Bool
	var racedLoads atomic.Int32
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
		inTurn2.Store(true)
		time.Sleep(60 * time.Millisecond)
		// Turn 2 completes call_long_1, so reconciler must not restart after Turn 2.
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.UpdateToolCall(
				"call_long_1",
				acp.WithUpdateStatus(acp.ToolCallStatusCompleted),
			),
		})
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Turn 2 ok"),
		})
		inTurn2.Store(false)
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		if inTurn2.Load() {
			racedLoads.Add(1)
		}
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
	if racedLoads.Load() != 0 {
		t.Fatalf("background reconciler raced %d session/load call(s) during Turn 2", racedLoads.Load())
	}

	agent.mu.Lock()
	loadsAfterTurn2 := agent.loadCalls
	agent.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	agent.mu.Lock()
	loadsLater := agent.loadCalls
	agent.mu.Unlock()
	if loadsLater != loadsAfterTurn2 {
		t.Fatalf("background reconciler kept polling after Turn 2 completed call_long_1: %d -> %d", loadsAfterTurn2, loadsLater)
	}
}

func TestAntigravityBackgroundReconcileResumesAcrossStatusTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var promptCount atomic.Int32
	var turn2Done atomic.Bool
	var postTurn2Polls atomic.Int32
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
						ToolCallId:    "call_long_build",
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
		// Turn 2 ("好了吗"): build is still running in the background.
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Still building..."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		name := "run_command"
		conn := a.peer()
		if !turn2Done.Load() {
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_long_build",
						Name:          &name,
						Title:         "long build",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusInProgress,
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("build"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Building..."),
			})
		} else {
			p := postTurn2Polls.Add(1)
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("好了吗"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Still building..."),
			})
			if p >= 2 {
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update: acp.SessionUpdate{
						ToolCall: &acp.SessionUpdateToolCall{
							SessionUpdate: "tool_call",
							ToolCallId:    "call_long_build",
							Name:          &name,
							Title:         "long build",
							Kind:          acp.ToolKindExecute,
							Status:        acp.ToolCallStatusCompleted,
							Content:       []acp.ToolCallContent{acp.ToolContent(acp.TextBlock("EXPORT SUCCEEDED"))},
						},
					},
				})
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("Build finished!"),
				})
			} else {
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update: acp.SessionUpdate{
						ToolCall: &acp.SessionUpdateToolCall{
							SessionUpdate: "tool_call",
							ToolCallId:    "call_long_build",
							Name:          &name,
							Title:         "long build",
							Kind:          acp.ToolKindExecute,
							Status:        acp.ToolCallStatusInProgress,
						},
					},
				})
			}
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
		SessionID:    "sess-agy-resume-watch",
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

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "build"}); err != nil {
		t.Fatalf("StartTurn 1: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1"
	})

	// User checks in ("好了吗") while background build is still running.
	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "好了吗"}); err != nil {
		t.Fatalf("StartTurn 2: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-2"
	})
	turn2Done.Store(true)

	// Reconciler must automatically resume after Turn 2 and deliver the completion message!
	reactiveDone := waitForMatchingEvent(t, sink, 4*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-")
	})
	var sawFinish bool
	for _, ev := range sink.snapshot() {
		if ev.typ == protocol.EventMessageCompleted && ev.turnID == reactiveDone.turnID {
			if p, ok := ev.payload.(protocol.MessageCompletedPayload); ok && p.Content == "Build finished!" {
				sawFinish = true
			}
		}
	}
	if !sawFinish {
		t.Fatalf("expected resumed reconciler to emit 'Build finished!' on %s", reactiveDone.turnID)
	}
}

func TestAntigravityBackgroundReconcileCoalescesStreamingChunks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var loadStep atomic.Int32
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		name := "schedule"
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "call_sched_1",
					Name:          &name,
					Title:         "Run schedule",
					Kind:          acp.ToolKindOther,
					Status:        acp.ToolCallStatusInProgress,
				},
			},
		})
		_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("ARMED"),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		step := loadStep.Add(1)
		name := "schedule"
		conn := a.peer()
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateUserMessageText("arm"),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "call_sched_1",
					Name:          &name,
					Title:         "Run schedule",
					Kind:          acp.ToolKindOther,
					Status:        acp.ToolCallStatusCompleted,
				},
			},
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("ARMED"),
		})
		// Emit a thinking boundary so the new reactive reply is distinct from ARMED, then split chunks mid-stream!
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentThoughtText("Timer fired"),
		})
		if step == 1 {
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("AUTO_"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("CHECK"),
			})
		} else {
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("AUTO_CHECK_DONE"),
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
		SessionID:    "sess-agy-coalesce",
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
		quietConfirm:  45 * time.Millisecond,
	}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "arm"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	reactiveDone := waitForMatchingEvent(t, sink, 4*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-")
	})

	var completed []string
	for _, ev := range sink.snapshot() {
		if ev.typ == protocol.EventMessageCompleted && ev.turnID == reactiveDone.turnID {
			completed = append(completed, ev.payload.(protocol.MessageCompletedPayload).Content)
		}
	}
	if !slices.Equal(completed, []string{"AUTO_CHECK_DONE"}) {
		t.Fatalf("expected single coalesced assistant bubble [AUTO_CHECK_DONE], got %q", completed)
	}
}

func TestAntigravityBackgroundReconcileUnblocksPendingReactiveTool(t *testing.T) {
	runCase := func(t *testing.T, accessMode protocol.AccessMode, approveDecision protocol.ApprovalDecision) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var promptCount atomic.Int32
		var permGranted atomic.Bool
		agent := newMockACPAgent()
		agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			n := promptCount.Add(1)
			if n == 1 {
				name := "schedule"
				_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update: acp.SessionUpdate{
						ToolCall: &acp.SessionUpdateToolCall{
							SessionUpdate: "tool_call",
							ToolCallId:    "call_sched_pending",
							Name:          &name,
							Title:         "Run schedule",
							Kind:          acp.ToolKindOther,
							Status:        acp.ToolCallStatusInProgress,
						},
					},
				})
				_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("ARMED"),
				})
				return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
			}

			// Continuation prompt unblocks RequestPermission for call_cmd_pending (exact agy 1.5.9 behavior).
			permResp, err := a.peer().RequestPermission(ctx, acp.RequestPermissionRequest{
				SessionId: params.SessionId,
				ToolCall: acp.ToolCallUpdate{
					ToolCallId: "call_cmd_pending",
					Title:      acp.PatchSet("echo UNBLOCK_OK"),
					Kind:       acp.PatchSet(acp.ToolKindExecute),
					RawInput:   acp.PatchSet(json.RawMessage(`{"CommandLine":"echo UNBLOCK_OK"}`)),
				},
				Options: []acp.PermissionOption{
					{OptionId: "allow_once", Name: "Allow once", Kind: acp.PermissionOptionKindAllowOnce},
					{OptionId: "reject_once", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
				},
			})
			if err != nil {
				return acp.PromptResponse{}, err
			}
			if permResp.Outcome.Selected != nil && permResp.Outcome.Selected.OptionId == "allow_once" {
				permGranted.Store(true)
			}
			_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.UpdateToolCall(
					"call_cmd_pending",
					acp.WithUpdateStatus(acp.ToolCallStatusCompleted),
					acp.WithUpdateContent([]acp.ToolCallContent{acp.ToolContent(acp.TextBlock("UNBLOCK_OK"))}),
				),
			})
			_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("UNBLOCK_DONE"),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}

		agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
			schedName := "schedule"
			cmdName := "run_command"
			conn := a.peer()
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("arm"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_sched_pending",
						Name:          &schedName,
						Title:         "Run schedule",
						Kind:          acp.ToolKindOther,
						Status:        acp.ToolCallStatusCompleted,
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("ARMED"),
			})
			// Timer fired and launched run_command, which is stuck in pending waiting for RequestPermission.
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_cmd_pending",
						Name:          &cmdName,
						Title:         "echo UNBLOCK_OK",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusPending,
						RawInput:      json.RawMessage(`{"CommandLine":"echo UNBLOCK_OK"}`),
					},
				},
			})
			a.mu.Lock()
			opts := a.buildConfigOptionsLocked()
			a.mu.Unlock()
			return acp.LoadSessionResponse{ConfigOptions: opts}, nil
		}

		sink := newRecordingSink()
		var approvalsSeen atomic.Int32
		gate := &funcApprovalGate{
			fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
				approvalsSeen.Add(1)
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   approveDecision,
				}, nil
			},
		}

		drv := NewAntigravityDriver("").(*Driver)
		drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-agy-pending-unblock",
			WorktreePath: t.TempDir(),
			AccessMode:   accessMode,
			Approvals:    gate,
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = hRaw.Close() }()

		sh := hRaw.(*sessionHandle)
		sh.mu.Lock()
		sh.bgTimingOverride = &bgWatchTiming{
			pollInitial:       20 * time.Millisecond,
			pollMax:           40 * time.Millisecond,
			settleTimeout:     2 * time.Second,
			quietConfirm:      35 * time.Millisecond,
			pendingNudgePolls: 2,
		}
		sh.mu.Unlock()

		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "arm"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}
		reactiveDone := waitForMatchingEvent(t, sink, 4*time.Second, func(ev recordedEvent) bool {
			return ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-")
		})

		if !permGranted.Load() {
			t.Fatalf("expected RequestPermission to be granted via continuation prompt")
		}
		if accessMode == protocol.AccessAsk && approvalsSeen.Load() != 1 {
			t.Fatalf("AccessAsk mode: expected 1 interactive approval prompt, got %d", approvalsSeen.Load())
		}
		if accessMode == protocol.AccessFullAuto && approvalsSeen.Load() != 0 {
			t.Fatalf("AccessFullAuto mode: expected 0 interactive approval prompts, got %d", approvalsSeen.Load())
		}

		var turnCompletedCount int
		var sawReply bool
		for _, ev := range sink.snapshot() {
			if ev.turnID != reactiveDone.turnID {
				continue
			}
			if ev.typ == protocol.EventTurnCompleted {
				turnCompletedCount++
			}
			if ev.typ == protocol.EventMessageCompleted {
				if p, ok := ev.payload.(protocol.MessageCompletedPayload); ok && p.Content == "UNBLOCK_DONE" {
					sawReply = true
				}
			}
		}
		if turnCompletedCount != 1 {
			t.Fatalf("expected exactly 1 EventTurnCompleted for %s, got %d", reactiveDone.turnID, turnCompletedCount)
		}
		if !sawReply {
			t.Fatalf("expected UNBLOCK_DONE message on %s", reactiveDone.turnID)
		}
	}

	t.Run("full_auto_auto_approves_stuck_pending_tool", func(t *testing.T) {
		runCase(t, protocol.AccessFullAuto, protocol.DecisionApproveOnce)
	})
	t.Run("ask_mode_surfaces_interactive_approval_for_stuck_pending_tool", func(t *testing.T) {
		runCase(t, protocol.AccessAsk, protocol.DecisionApproveOnce)
	})
	t.Run("user_start_turn_cleanly_preempts_inflight_reactive_continuation", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var promptCount atomic.Int32
		approvalStarted := make(chan struct{})
		agent := newMockACPAgent()
		agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			n := promptCount.Add(1)
			switch n {
			case 1:
				name := "schedule"
				_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update: acp.SessionUpdate{
						ToolCall: &acp.SessionUpdateToolCall{
							SessionUpdate: "tool_call",
							ToolCallId:    "call_sched_preempt",
							Name:          &name,
							Title:         "Run schedule",
							Kind:          acp.ToolKindOther,
							Status:        acp.ToolCallStatusInProgress,
						},
					},
				})
				_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("ARMED"),
				})
				return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
			case 2:
				// Reactive continuation blocks in RequestPermission until preempted by real user StartTurn.
				_, _ = a.peer().RequestPermission(ctx, acp.RequestPermissionRequest{
					SessionId: params.SessionId,
					ToolCall: acp.ToolCallUpdate{
						ToolCallId: "call_cmd_preempt",
						Title:      acp.PatchSet("echo PREEMPT"),
						Kind:       acp.PatchSet(acp.ToolKindExecute),
					},
					Options: []acp.PermissionOption{
						{OptionId: "allow_once", Name: "Allow once", Kind: acp.PermissionOptionKindAllowOnce},
					},
				})
				return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
			default:
				_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("USER_TURN_OK"),
				})
				return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
			}
		}
		agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
			schedName := "schedule"
			cmdName := "run_command"
			conn := a.peer()
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("arm"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_sched_preempt",
						Name:          &schedName,
						Title:         "Run schedule",
						Kind:          acp.ToolKindOther,
						Status:        acp.ToolCallStatusCompleted,
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("ARMED"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_cmd_preempt",
						Name:          &cmdName,
						Title:         "echo PREEMPT",
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusPending,
					},
				},
			})
			a.mu.Lock()
			opts := a.buildConfigOptionsLocked()
			a.mu.Unlock()
			return acp.LoadSessionResponse{ConfigOptions: opts}, nil
		}

		sink := newRecordingSink()
		gate := &funcApprovalGate{
			fn: func(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
				select {
				case <-approvalStarted:
				default:
					close(approvalStarted)
				}
				<-ctx.Done()
				return protocol.ApprovalResolution{}, ctx.Err()
			},
		}

		drv := NewAntigravityDriver("").(*Driver)
		drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-agy-preempt",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			Approvals:    gate,
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = hRaw.Close() }()

		sh := hRaw.(*sessionHandle)
		sh.mu.Lock()
		sh.bgTimingOverride = &bgWatchTiming{
			pollInitial:       20 * time.Millisecond,
			pollMax:           40 * time.Millisecond,
			settleTimeout:     2 * time.Second,
			quietConfirm:      35 * time.Millisecond,
			pendingNudgePolls: 2,
		}
		sh.mu.Unlock()

		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "arm"}); err != nil {
			t.Fatalf("StartTurn 1: %v", err)
		}
		select {
		case <-approvalStarted:
		case <-time.After(4 * time.Second):
			t.Fatal("timed out waiting for reactive continuation approval prompt")
		}

		// User sends a new prompt while reactive continuation is blocked in RequestPermission.
		// StartTurn MUST preempt cleanly without returning ERR_SESSION_BUSY!
		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-user", Prompt: "interrupt"}); err != nil {
			t.Fatalf("StartTurn while reactive continuation active failed: %v", err)
		}
		waitForMatchingEvent(t, sink, 4*time.Second, func(ev recordedEvent) bool {
			return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-user"
		})
	})
}

func TestAntigravityAccessModeSyncAndTransitions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agySessionNewPayload := func(currMode string) map[string]any {
		return map[string]any{
			"sessionId": "ses_agy_modes_1",
			"modes": map[string]any{
				"currentModeId": currMode,
				"availableModes": []map[string]any{
					{"id": "default", "name": "Default"},
					{"id": "accept-edits", "name": "Accept edits"},
					{"id": "auto", "name": "Auto"},
					{"id": "plan", "name": "Plan"},
				},
			},
			"configOptions": []map[string]any{
				{
					"id":           "mode",
					"name":         "Mode",
					"category":     "mode",
					"type":         "select",
					"currentValue": currMode,
					"options": []map[string]any{
						{"value": "default", "name": "Default"},
						{"value": "accept-edits", "name": "Accept edits"},
						{"value": "auto", "name": "Auto"},
						{"value": "plan", "name": "Plan"},
					},
				},
			},
		}
	}

	var (
		mu           sync.Mutex
		currMode     = "default"
		rawTransport *rawACPPipeTransport
	)
	sink := newRecordingSink()
	d := NewAntigravityDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		rawTransport = newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
			switch req.Method {
			case "initialize":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"protocolVersion": 1,
						"agentCapabilities": map[string]any{
							"loadSession":         true,
							"sessionCapabilities": map[string]any{"close": map[string]any{}},
						},
					},
				})
			case "session/new":
				mu.Lock()
				payload := agySessionNewPayload(currMode)
				mu.Unlock()
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": payload})
			case "session/set_config_option":
				var p struct {
					ConfigID string `json:"configId"`
					Value    string `json:"value"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				if p.ConfigID == "mode" {
					currMode = p.Value
				}
				payload := agySessionNewPayload(currMode)
				mu.Unlock()
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"configOptions": payload["configOptions"]},
				})
			case "session/close":
				send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
			}
		})
		return rawTransport, nil
	}

	// StartSession with AccessFullAuto MUST immediately sync Antigravity upstream mode from "default" -> "auto".
	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-agy-modes",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessFullAuto,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession(AccessFullAuto) failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	mu.Lock()
	gotInitial := currMode
	mu.Unlock()
	if gotInitial != "auto" {
		t.Fatalf("initial Antigravity upstream mode = %q, want %q", gotInitial, "auto")
	}

	for _, tr := range []struct {
		target   protocol.AccessMode
		wantMode string
	}{
		{protocol.AccessAutoEdit, "accept-edits"},
		{protocol.AccessAsk, "default"},
		{protocol.AccessPlan, "plan"},
		{protocol.AccessFullAuto, "auto"},
	} {
		if err := handle.SetAccessMode(ctx, tr.target); err != nil {
			t.Fatalf("SetAccessMode(%s) failed: %v", tr.target, err)
		}
		mu.Lock()
		got := currMode
		mu.Unlock()
		if got != tr.wantMode {
			t.Fatalf("after SetAccessMode(%s), upstream mode = %q, want %q", tr.target, got, tr.wantMode)
		}
	}

	// Upstream CurrentModeUpdate notifications map Antigravity modes back to canonical AccessMode.
	for _, up := range []struct {
		modeID     string
		wantAccess protocol.AccessMode
	}{
		{"plan", protocol.AccessPlan},
		{"accept-edits", protocol.AccessAutoEdit},
		{"auto", protocol.AccessFullAuto},
		{"default", protocol.AccessAsk},
	} {
		sink.reset()
		rawTransport.sendNotification("session/update", map[string]any{
			"sessionId": "ses_agy_modes_1",
			"update": map[string]any{
				"sessionUpdate": "current_mode_update",
				"currentModeId": up.modeID,
			},
		})
		ev := waitForMatchingEvent(t, sink, 3*time.Second, func(e recordedEvent) bool {
			return e.typ == protocol.EventSessionUpdated
		})
		sess, ok := ev.payload.(protocol.Session)
		if !ok || sess.AccessMode != up.wantAccess {
			t.Fatalf("CurrentModeUpdate(%q) -> AccessMode=%v, want %v", up.modeID, sess.AccessMode, up.wantAccess)
		}
	}
}

func TestAntigravityBackgroundReconcileCapturesCompletedInvokeSubagentMultiWakeups(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	var (
		promptCount atomic.Int32
		loadStep    atomic.Int32
	)
	agent := newMockACPAgent()

	emitSyncCompletedTool := func(ctx context.Context, conn *acp.AgentSideConnection, sid acp.SessionId, id acp.ToolCallId, name, title, rawJSON string) {
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: sid,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    id,
					Name:          &name,
					Title:         title,
					Kind:          acp.ToolKindOther,
					Status:        acp.ToolCallStatusInProgress,
					RawInput:      json.RawMessage(rawJSON),
				},
			},
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: sid,
			Update: acp.UpdateToolCall(
				id,
				acp.WithUpdateStatus(acp.ToolCallStatusCompleted),
			),
		})
	}

	replayCompletedTool := func(ctx context.Context, conn *acp.AgentSideConnection, sid acp.SessionId, id acp.ToolCallId, name, title, rawJSON, outText string) {
		var contents []acp.ToolCallContent
		if outText != "" {
			contents = []acp.ToolCallContent{acp.ToolContent(acp.TextBlock(outText))}
		}
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: sid,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    id,
					Name:          &name,
					Title:         title,
					Kind:          acp.ToolKindOther,
					Status:        acp.ToolCallStatusCompleted,
					RawInput:      json.RawMessage(rawJSON),
					Content:       contents,
				},
			},
		})
	}

	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := promptCount.Add(1)
		conn := a.peer()
		if n == 1 {
			// Exact agy 1.5.9 behavior: invoke_subagent and manage_subagents complete
			// synchronously with empty ACP output BEFORE end_turn, leaving 0 tools in_progress.
			emitSyncCompletedTool(ctx, conn, params.SessionId, "call_sub_1", "invoke_subagent", "Run invoke_subagent", `{"TypeName":"self","Role":"Slice 1","Prompt":"Fix daemon"}`)
			emitSyncCompletedTool(ctx, conn, params.SessionId, "call_sub_2", "invoke_subagent", "Run invoke_subagent", `{"TypeName":"self","Role":"Slice 2","Prompt":"Fix client"}`)
			emitSyncCompletedTool(ctx, conn, params.SessionId, "call_sub_3", "invoke_subagent", "Run invoke_subagent", `{"TypeName":"self","Role":"Slice 3","Prompt":"Fix mobile"}`)
			emitSyncCompletedTool(ctx, conn, params.SessionId, "call_list_0", "manage_subagents", "Run manage_subagents", `{"Action":"list"}`)
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("SPAWNED_3_SUBAGENTS"),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}

		// Turn 2: simulate agy 1.5.9 flushing buffered post-Turn-1 trajectory steps at the
		// start of session/prompt before emitting Turn 2's actual reply.
		replayCompletedTool(ctx, conn, params.SessionId, "call_list_1", "manage_subagents", "Run manage_subagents", `{"Action":"list"}`, "")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("WAKE_1_DONE"),
		})
		replayCompletedTool(ctx, conn, params.SessionId, "call_list_2", "manage_subagents", "Run manage_subagents", `{"Action":"list"}`, "")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("WAKE_2_DONE"),
		})
		replayCompletedTool(ctx, conn, params.SessionId, "call_kill_all", "manage_subagents", "Run manage_subagents", `{"Action":"kill_all"}`, "")
		replayCompletedTool(ctx, conn, params.SessionId, "call_gate_cmd", "run_command", "verify gates", `{"CommandLine":"verify_gates.py"}`, "ALL_GATES_PASSED")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("RUNNING_FINAL_GATES"),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("ALL_3_SLICES_COMPLETE"),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentThoughtText("Answering user follow-up"),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("TURN_2_REAL_REPLY"),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		step := loadStep.Add(1)
		conn := a.peer()

		// Replay Turn 1 baseline.
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateUserMessageText("修复掉"),
		})
		replayCompletedTool(ctx, conn, params.SessionId, "call_sub_1", "invoke_subagent", "Run invoke_subagent", `{"TypeName":"self"}`, "")
		replayCompletedTool(ctx, conn, params.SessionId, "call_sub_2", "invoke_subagent", "Run invoke_subagent", `{"TypeName":"self"}`, "")
		replayCompletedTool(ctx, conn, params.SessionId, "call_sub_3", "invoke_subagent", "Run invoke_subagent", `{"TypeName":"self"}`, "")
		replayCompletedTool(ctx, conn, params.SessionId, "call_list_0", "manage_subagents", "Run manage_subagents", `{"Action":"list"}`, "")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("SPAWNED_3_SUBAGENTS"),
		})

		// Steps 1..4 stay quiet (longer than settleTimeout=50ms!) to prove subagentTimeout governs waiting.
		if step >= 5 {
			// Wakeup 1 (even if <SYSTEM_MESSAGE> is replayed as a UserMessageChunk, baseline must stay intact).
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("The following is a <SYSTEM_MESSAGE>\n[Message] sender=sub1"),
			})
			replayCompletedTool(ctx, conn, params.SessionId, "call_list_1", "manage_subagents", "Run manage_subagents", `{"Action":"list"}`, "")
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("WAKE_1_DONE"),
			})
		}
		if step >= 8 {
			// Wakeup 2
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("<SYSTEM_MESSAGE>\n[Message] sender=sub2</SYSTEM_MESSAGE>"),
			})
			replayCompletedTool(ctx, conn, params.SessionId, "call_list_2", "manage_subagents", "Run manage_subagents", `{"Action":"list"}`, "")
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("WAKE_2_DONE"),
			})
		}
		if step >= 11 {
			// Wakeup 3: kills all subagents and launches an async verification run_command.
			replayCompletedTool(ctx, conn, params.SessionId, "call_kill_all", "manage_subagents", "Run manage_subagents", `{"Action":"kill_all"}`, "")
			cmdName := "run_command"
			if step < 13 {
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update: acp.SessionUpdate{
						ToolCall: &acp.SessionUpdateToolCall{
							SessionUpdate: "tool_call",
							ToolCallId:    "call_gate_cmd",
							Name:          &cmdName,
							Title:         "verify gates",
							Kind:          acp.ToolKindExecute,
							Status:        acp.ToolCallStatusInProgress,
							RawInput:      json.RawMessage(`{"CommandLine":"verify_gates.py"}`),
						},
					},
				})
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("RUNNING_FINAL_GATES"),
				})
			} else {
				replayCompletedTool(ctx, conn, params.SessionId, "call_gate_cmd", "run_command", "verify gates", `{"CommandLine":"verify_gates.py"}`, "ALL_GATES_PASSED")
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("RUNNING_FINAL_GATES"),
				})
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentThoughtText("Summarizing final report"),
				})
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("ALL_3_SLICES_COMPLETE"),
				})
			}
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
		SessionID:    "sess-agy-subagent-multiwake",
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
		pollInitial:     15 * time.Millisecond,
		pollMax:         20 * time.Millisecond,
		settleTimeout:   50 * time.Millisecond,
		subagentTimeout: 3 * time.Second,
		quietConfirm:    25 * time.Millisecond,
	}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "修复掉"}); err != nil {
		t.Fatalf("StartTurn 1: %v", err)
	}

	// Wait for all 3 staggered background wakeups to stream autonomously without any user Turn 2!
	waitForMatchingEvent(t, sink, 5*time.Second, func(ev recordedEvent) bool {
		if ev.typ != protocol.EventMessageCompleted {
			return false
		}
		p, ok := ev.payload.(protocol.MessageCompletedPayload)
		return ok && p.Content == "ALL_3_SLICES_COMPLETE"
	})

	// Wait for the final ext-turn-* completion after ALL_3_SLICES_COMPLETE settles.
	sink.waitFor(t, 3*time.Second, func(evs []recordedEvent) bool {
		sawFinalMsg := false
		for _, ev := range evs {
			if ev.typ == protocol.EventMessageCompleted {
				if p, ok := ev.payload.(protocol.MessageCompletedPayload); ok && p.Content == "ALL_3_SLICES_COMPLETE" {
					sawFinalMsg = true
				}
			} else if sawFinalMsg && ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-") {
				return true
			}
		}
		return false
	})

	// Reconciler must stop polling once all subagents were killed and pending tools settled.
	time.Sleep(80 * time.Millisecond)
	loadsAtSettle := loadStep.Load()
	time.Sleep(80 * time.Millisecond)
	if later := loadStep.Load(); later != loadsAtSettle {
		t.Fatalf("reconciler kept polling after all subagents and tools settled: %d -> %d", loadsAtSettle, later)
	}

	// Now send Turn 2 ("好了没，怎么又停掉了") where upstream replays buffered background steps:
	// reconciled tools and messages MUST NOT be duplicated!
	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "好了没，怎么又停掉了"}); err != nil {
		t.Fatalf("StartTurn 2: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-2"
	})

	msgCounts := make(map[string]int)
	toolStartCounts := make(map[string]int)
	for _, ev := range sink.snapshot() {
		switch ev.typ {
		case protocol.EventMessageCompleted:
			p := ev.payload.(protocol.MessageCompletedPayload)
			msgCounts[p.Content]++
		case protocol.EventToolCallStarted:
			p := ev.payload.(protocol.ToolCallPayload)
			toolStartCounts[p.ToolCallID]++
		}
	}

	for _, wantMsg := range []string{
		"SPAWNED_3_SUBAGENTS",
		"WAKE_1_DONE",
		"WAKE_2_DONE",
		"RUNNING_FINAL_GATES",
		"ALL_3_SLICES_COMPLETE",
		"TURN_2_REAL_REPLY",
	} {
		if msgCounts[wantMsg] != 1 {
			t.Fatalf("message %q emitted %d times, want exactly 1 (all counts=%v)", wantMsg, msgCounts[wantMsg], msgCounts)
		}
	}
	for _, wantTool := range []string{"call_list_1", "call_list_2", "call_kill_all", "call_gate_cmd"} {
		if toolStartCounts[wantTool] != 1 {
			t.Fatalf("reconciled tool %q started %d times, want exactly 1 (counts=%v)", wantTool, toolStartCounts[wantTool], toolStartCounts)
		}
	}
}

func TestAntigravityBackgroundReconcileResumesSubagentWatchAcrossStatusTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var (
		promptCount   atomic.Int32
		turn2Done     atomic.Bool
		postTurn2Poll atomic.Int32
	)
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := promptCount.Add(1)
		conn := a.peer()
		if n == 1 {
			name := "invoke_subagent"
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_sub_resume",
						Name:          &name,
						Title:         "Run invoke_subagent",
						Kind:          acp.ToolKindOther,
						Status:        acp.ToolCallStatusCompleted,
						RawInput:      json.RawMessage(`{"TypeName":"research","Role":"Explorer","Prompt":"Audit repo"}`),
					},
				},
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Subagent launched."),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Subagent still running..."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		conn := a.peer()
		if !turn2Done.Load() {
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("audit"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Subagent launched."),
			})
		} else {
			p := postTurn2Poll.Add(1)
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("好了吗"),
			})
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Subagent still running..."),
			})
			if p >= 2 {
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentThoughtText("Subagent replied"),
				})
				_ = conn.SessionUpdate(ctx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("Subagent audit finished!"),
				})
			}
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
		SessionID:    "sess-agy-subagent-resume",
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
		pollInitial:     15 * time.Millisecond,
		pollMax:         30 * time.Millisecond,
		settleTimeout:   50 * time.Millisecond,
		subagentTimeout: 2 * time.Second,
		quietConfirm:    30 * time.Millisecond,
	}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "audit"}); err != nil {
		t.Fatalf("StartTurn 1: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1"
	})

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "好了吗"}); err != nil {
		t.Fatalf("StartTurn 2: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-2"
	})
	turn2Done.Store(true)

	reactiveDone := waitForMatchingEvent(t, sink, 4*time.Second, func(ev recordedEvent) bool {
		return ev.typ == protocol.EventTurnCompleted && strings.HasPrefix(ev.turnID, "ext-turn-")
	})

	var sawFinish bool
	for _, ev := range sink.snapshot() {
		if ev.typ == protocol.EventMessageCompleted && ev.turnID == reactiveDone.turnID {
			if p, ok := ev.payload.(protocol.MessageCompletedPayload); ok && p.Content == "Subagent audit finished!" {
				sawFinish = true
			}
		}
	}
	if !sawFinish {
		t.Fatalf("expected resumed subagent reconciler to emit 'Subagent audit finished!' on %s", reactiveDone.turnID)
	}
}
