package acp

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func backgroundCountsEqual(got, want []protocol.SessionBackgroundPayload) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].BackgroundSubagents != want[i].BackgroundSubagents || got[i].BackgroundTools != want[i].BackgroundTools {
			return false
		}
	}
	return true
}

func backgroundEvents(sink *recordingSink) []protocol.SessionBackgroundPayload {
	var out []protocol.SessionBackgroundPayload
	for _, ev := range sink.snapshot() {
		if ev.typ != protocol.EventSessionBackgroundUpdated {
			continue
		}
		if p, ok := ev.payload.(protocol.SessionBackgroundPayload); ok {
			out = append(out, p)
		}
	}
	return out
}

func emitInvokeSubagentCompleted(ctx context.Context, conn acp.Client, sid acp.SessionId, toolID, role string) {
	name := "invoke_subagent"
	rawIn, _ := json.Marshal(map[string]string{
		"TypeName": "research",
		"Role":     role,
		"Prompt":   "Audit " + role,
	})
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: sid,
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				SessionUpdate: "tool_call",
				ToolCallId:    acp.ToolCallId(toolID),
				Name:          &name,
				Title:         "Run invoke_subagent",
				Kind:          acp.ToolKindOther,
				Status:        acp.ToolCallStatusCompleted,
				RawInput:      rawIn,
			},
		},
	})
}

func startAntigravityBgTestSession(
	t *testing.T,
	ctx context.Context,
	sessionID string,
	agent *mockACPAgent,
	timing *bgWatchTiming,
) (adapter.SessionHandle, *sessionHandle, *recordingSink) {
	t.Helper()
	sink := newRecordingSink()
	drv := NewAntigravityDriver("").(*Driver)
	drv.testTransportFactory = func(_ context.Context, _ adapter.SessionConfig, _ []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}
	hRaw, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    sessionID,
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	t.Cleanup(func() { _ = hRaw.Close() })

	sh := hRaw.(*sessionHandle)
	if timing != nil {
		sh.mu.Lock()
		sh.bgTimingOverride = timing
		sh.mu.Unlock()
	}
	return hRaw, sh, sink
}

func TestAntigravityBackgroundActivityEmitsCountsAndDeduplicates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var loadStep atomic.Int32
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		conn := a.peer()
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_1", "ExplorerA")
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_2", "ExplorerB")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Dispatched 2 subagents."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		loadStep.Add(1)
		conn := a.peer()
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateUserMessageText("dispatch two"),
		})
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_1", "ExplorerA")
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_2", "ExplorerB")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Dispatched 2 subagents."),
		})
		a.mu.Lock()
		opts := a.buildConfigOptionsLocked()
		a.mu.Unlock()
		return acp.LoadSessionResponse{ConfigOptions: opts}, nil
	}

	hRaw, _, sink := startAntigravityBgTestSession(t, ctx, "sess-agy-bg-emit", agent, &bgWatchTiming{
		pollInitial:     15 * time.Millisecond,
		pollMax:         20 * time.Millisecond,
		settleTimeout:   50 * time.Millisecond,
		subagentTimeout: 5 * time.Second,
		quietConfirm:    25 * time.Millisecond,
	})

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "dispatch two"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		if ev.typ != protocol.EventSessionBackgroundUpdated {
			return false
		}
		p, ok := ev.payload.(protocol.SessionBackgroundPayload)
		return ok && p.BackgroundSubagents == 2 && p.BackgroundTools == 0
	})

	// Wait for multiple poll ticks to confirm deduplication prevents spam.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && loadStep.Load() < 4 {
		time.Sleep(15 * time.Millisecond)
	}
	if gotLoads := loadStep.Load(); gotLoads < 4 {
		t.Fatalf("expected at least 4 background poll ticks, got %d", gotLoads)
	}

	events := sink.snapshot()
	turnDoneIdx := -1
	var bgIdx []int
	var bgPayloads []protocol.SessionBackgroundPayload
	for i, ev := range events {
		if ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-1" && turnDoneIdx < 0 {
			turnDoneIdx = i
		}
		if ev.typ == protocol.EventSessionBackgroundUpdated {
			bgIdx = append(bgIdx, i)
			bgPayloads = append(bgPayloads, ev.payload.(protocol.SessionBackgroundPayload))
		}
	}
	if turnDoneIdx < 0 {
		t.Fatal("missing EventTurnCompleted for turn-1")
	}
	want := []protocol.SessionBackgroundPayload{{BackgroundSubagents: 2, BackgroundTools: 0}}
	if !backgroundCountsEqual(bgPayloads, want) {
		t.Fatalf("EventSessionBackgroundUpdated payloads = %+v, want strictly %+v (loads=%d)", bgPayloads, want, loadStep.Load())
	}
	if len(bgPayloads[0].BackgroundActivities) != 2 {
		t.Fatalf("expected 2 structured BackgroundActivities, got %+v", bgPayloads[0].BackgroundActivities)
	}
	for _, it := range bgPayloads[0].BackgroundActivities {
		if it.Kind != protocol.BackgroundActivitySubagent || it.SourceToolID == "" || it.StartedAtMs <= 0 {
			t.Fatalf("unexpected structured BackgroundActivity: %+v", it)
		}
	}
	if bgIdx[0] <= turnDoneIdx {
		t.Fatalf("expected EventSessionBackgroundUpdated (idx=%d) strictly after EventTurnCompleted (idx=%d)", bgIdx[0], turnDoneIdx)
	}
}

func TestAntigravityBackgroundActivityClearedByCancelStartAndClose(t *testing.T) {
	newAgent := func(promptFn func(context.Context, *mockACPAgent, acp.PromptRequest) (acp.PromptResponse, error)) (*mockACPAgent, *atomic.Int32) {
		var loads atomic.Int32
		agent := newMockACPAgent()
		agent.promptHandler = promptFn
		agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
			loads.Add(1)
			conn := a.peer()
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateUserMessageText("dispatch two"),
			})
			emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_1", "ExplorerA")
			emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_2", "ExplorerB")
			_ = conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Dispatched 2 subagents."),
			})
			a.mu.Lock()
			opts := a.buildConfigOptionsLocked()
			a.mu.Unlock()
			return acp.LoadSessionResponse{ConfigOptions: opts}, nil
		}
		return agent, &loads
	}

	dispatchTurn1 := func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		conn := a.peer()
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_1", "ExplorerA")
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_2", "ExplorerB")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Dispatched 2 subagents."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	timing := func() *bgWatchTiming {
		return &bgWatchTiming{
			pollInitial:     15 * time.Millisecond,
			pollMax:         25 * time.Millisecond,
			settleTimeout:   50 * time.Millisecond,
			subagentTimeout: 5 * time.Second,
			quietConfirm:    25 * time.Millisecond,
		}
	}

	t.Run("cancel_when_idle", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		agent, loads := newAgent(dispatchTurn1)
		hRaw, sh, sink := startAntigravityBgTestSession(t, ctx, "sess-agy-bg-cancel", agent, timing())

		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "dispatch two"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}
		waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
			p, ok := ev.payload.(protocol.SessionBackgroundPayload)
			return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 2
		})

		sh.mu.Lock()
		hasActive := sh.activeTurn != nil
		sh.mu.Unlock()
		if hasActive {
			t.Fatal("expected activeTurn == nil before CancelTurn")
		}

		if err := hRaw.CancelTurn(ctx, ""); err != nil {
			t.Fatalf("CancelTurn: %v", err)
		}
		waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
			p, ok := ev.payload.(protocol.SessionBackgroundPayload)
			return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 0 && p.BackgroundTools == 0
		})

		loadsAfterCancel := loads.Load()
		time.Sleep(80 * time.Millisecond)
		if later := loads.Load(); later != loadsAfterCancel {
			t.Fatalf("reconciler kept polling after CancelTurn: %d -> %d", loadsAfterCancel, later)
		}

		want := []protocol.SessionBackgroundPayload{
			{BackgroundSubagents: 2, BackgroundTools: 0},
			{BackgroundSubagents: 0, BackgroundTools: 0},
		}
		if got := backgroundEvents(sink); !backgroundCountsEqual(got, want) {
			t.Fatalf("background events = %+v, want %+v", got, want)
		}
	})

	t.Run("start_new_turn", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var promptCount atomic.Int32
		turn2Started := make(chan struct{})
		releaseTurn2 := make(chan struct{})

		agent, _ := newAgent(func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			if promptCount.Add(1) == 1 {
				return dispatchTurn1(ctx, a, params)
			}
			close(turn2Started)
			select {
			case <-releaseTurn2:
			case <-ctx.Done():
				return acp.PromptResponse{}, ctx.Err()
			}
			name := "manage_subagents"
			_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_kill_all",
						Name:          &name,
						Title:         "Run manage_subagents",
						Kind:          acp.ToolKindOther,
						Status:        acp.ToolCallStatusCompleted,
						RawInput:      json.RawMessage(`{"Action":"kill_all"}`),
					},
				},
			})
			_ = a.peer().SessionUpdate(ctx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Stopped subagents."),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		})
		hRaw, _, sink := startAntigravityBgTestSession(t, ctx, "sess-agy-bg-start-turn", agent, timing())

		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "dispatch two"}); err != nil {
			t.Fatalf("StartTurn 1: %v", err)
		}
		waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
			p, ok := ev.payload.(protocol.SessionBackgroundPayload)
			return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 2
		})

		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "stop"}); err != nil {
			t.Fatalf("StartTurn 2: %v", err)
		}
		select {
		case <-turn2Started:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for turn-2 prompt handler")
		}

		want := []protocol.SessionBackgroundPayload{
			{BackgroundSubagents: 2, BackgroundTools: 0},
			{BackgroundSubagents: 0, BackgroundTools: 0},
		}
		if got := backgroundEvents(sink); !backgroundCountsEqual(got, want) {
			t.Fatalf("background events at turn-2 start = %+v, want %+v", got, want)
		}

		close(releaseTurn2)
		waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
			return ev.typ == protocol.EventTurnCompleted && ev.turnID == "turn-2"
		})
		if got := backgroundEvents(sink); !backgroundCountsEqual(got, want) {
			t.Fatalf("background events after turn-2 kill_all = %+v, want %+v", got, want)
		}
	})

	t.Run("close_session", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		agent, _ := newAgent(dispatchTurn1)
		hRaw, _, sink := startAntigravityBgTestSession(t, ctx, "sess-agy-bg-close", agent, timing())

		if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "dispatch two"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}
		waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
			p, ok := ev.payload.(protocol.SessionBackgroundPayload)
			return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 2
		})

		if err := hRaw.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}

		want := []protocol.SessionBackgroundPayload{
			{BackgroundSubagents: 2, BackgroundTools: 0},
			{BackgroundSubagents: 0, BackgroundTools: 0},
		}
		if got := backgroundEvents(sink); !backgroundCountsEqual(got, want) {
			t.Fatalf("background events after Close = %+v, want %+v", got, want)
		}
	})
}

func TestAntigravityBackgroundActivityClearedOnSubagentTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var loads atomic.Int32
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		conn := a.peer()
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_1", "ExplorerA")
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_2", "ExplorerB")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Waiting on subagents."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		loads.Add(1)
		conn := a.peer()
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateUserMessageText("dispatch two"),
		})
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_1", "ExplorerA")
		emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_sub_2", "ExplorerB")
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Waiting on subagents."),
		})
		a.mu.Lock()
		opts := a.buildConfigOptionsLocked()
		a.mu.Unlock()
		return acp.LoadSessionResponse{ConfigOptions: opts}, nil
	}

	hRaw, sh, sink := startAntigravityBgTestSession(t, ctx, "sess-agy-bg-timeout", agent, &bgWatchTiming{
		pollInitial:     15 * time.Millisecond,
		pollMax:         20 * time.Millisecond,
		settleTimeout:   50 * time.Millisecond,
		subagentTimeout: 70 * time.Millisecond,
		quietConfirm:    25 * time.Millisecond,
	})

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "dispatch two"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		p, ok := ev.payload.(protocol.SessionBackgroundPayload)
		return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 0 && p.BackgroundTools == 0
	})

	sh.mu.Lock()
	remaining := sh.pendingSubagentWakeups
	sh.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("pendingSubagentWakeups after natural timeout = %d, want 0", remaining)
	}

	loadsAtTimeout := loads.Load()
	time.Sleep(80 * time.Millisecond)
	if later := loads.Load(); later != loadsAtTimeout {
		t.Fatalf("reconciler kept polling after subagentTimeout: %d -> %d", loadsAtTimeout, later)
	}

	want := []protocol.SessionBackgroundPayload{
		{BackgroundSubagents: 2, BackgroundTools: 0},
		{BackgroundSubagents: 0, BackgroundTools: 0},
	}
	if got := backgroundEvents(sink); !backgroundCountsEqual(got, want) {
		t.Fatalf("background events = %+v, want %+v", got, want)
	}
}
