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

func TestAntigravitySwarmLifecycleMonitorSkipStatusAndDonePost(t *testing.T) {
	sh := &sessionHandle{
		profile:                 harnessProfile{kind: protocol.HarnessAntigravity},
		processedBgControlTools: make(map[string]struct{}),
	}
	// 1. monitor worker (by name or swarm_monitor brief) must be skipped.
	sh.observeBgControlToolLocked("sw-mon-1", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"add","name":"monitor","brief":"Watch the swarm"}`), "")
	sh.observeBgControlToolLocked("sw-mon-2", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"add","name":"watchdog","brief":"Load swarm_monitor skill"}`), "")
	if sh.pendingSubagentWakeups != 0 || len(sh.pendingBgSubagents) != 0 {
		t.Fatalf("expected monitor workers skipped, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 2. Add real workers + one unrelated invoke_subagent.
	sh.observeBgControlToolLocked("sw-add-a", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"add","name":"worker-a","brief":"Fix A"}`), "")
	sh.observeBgControlToolLocked("sw-add-b", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"add","name":"worker-b","brief":"Fix B"}`), "")
	sh.observeBgControlToolLocked("sub-1", "invoke_subagent", "Run invoke_subagent", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Role":"Scout"}`), `{"conversationId":"conv-scout"}`)
	if sh.pendingSubagentWakeups != 3 || len(sh.pendingBgSubagents) != 3 {
		t.Fatalf("expected 3 tracked items (2 swarm + 1 subagent), got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 3. Killing monitor must not pop real workers.
	sh.observeBgControlToolLocked("sw-kill-mon", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"kill","name":"monitor"}`), "")
	if sh.pendingSubagentWakeups != 3 || len(sh.pendingBgSubagents) != 3 {
		t.Fatalf("expected killing monitor to be no-op, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 4. swarm(status) prunes waiting worker-b while keeping working worker-a and unrelated subagent.
	sh.observeBgControlToolLocked("sw-status-1", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"status"}`),
		`{"members":[{"name":"coordinator","role":"coordinator","state":"working"},{"name":"monitor","role":"worker","state":"working"},{"name":"worker-a","role":"worker","state":"working"},{"name":"worker-b","role":"worker","state":"waiting"}]}`)
	if sh.pendingSubagentWakeups != 2 || len(sh.pendingBgSubagents) != 2 {
		t.Fatalf("expected worker-b pruned (2 remaining), got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 5. swarm(status) with 0 working workers (ignoring coordinator & monitor) clears all swarm entries but preserves subagent.
	sh.observeBgControlToolLocked("sw-status-2", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"status"}`),
		`{"members":[{"name":"coordinator","role":"coordinator","state":"working"},{"name":"monitor","role":"worker","state":"working"},{"name":"worker-a","role":"worker","state":"waiting"},{"name":"worker-b","role":"worker","state":"waiting"}]}`)
	if sh.pendingSubagentWakeups != 1 || len(sh.pendingBgSubagents) != 1 || sh.pendingBgSubagents[0].Kind != protocol.BackgroundActivitySubagent {
		t.Fatalf("expected only unrelated subagent left after 0 working swarm status, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 6. post_message("@worker-a please fix") re-arms known worker-a without duplicating or waking coordinator.
	sh.observeBgControlToolLocked("pm-1", "post_message", "Run post_message", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"text":"@coordinator @worker-a please fix review item"}`), "")
	sh.observeBgControlToolLocked("pm-2", "post_message", "Run post_message", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"text":"@worker-a follow-up detail"}`), "")
	if sh.pendingSubagentWakeups != 2 || len(sh.pendingBgSubagents) != 2 {
		t.Fatalf("expected worker-a re-armed once alongside subagent, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 7. post_message("[done] all fixed") clears all swarm entries even with empty output, preserving invoke_subagent.
	sh.observeBgControlToolLocked("pm-done", "post_message", "Run post_message", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"text":"[done] all fixed"}`), "")
	if sh.pendingSubagentWakeups != 1 || len(sh.pendingBgSubagents) != 1 || sh.pendingBgSubagents[0].ChildSessionID != "conv-scout" {
		t.Fatalf("expected [done] post to clear swarm while preserving subagent, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// 8. Worker post with @coordinator + [done] must NOT be treated as final swarm completion.
	sh.observeBgControlToolLocked("pm-rewake-b", "post_message", "Run post_message", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"text":"@worker-b recheck"}`), "")
	sh.observeBgControlToolLocked("pm-worker-done", "post_message", "Run post_message", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"text":"[done] checked with @coordinator"}`), "")
	if sh.pendingSubagentWakeups != 2 || len(sh.pendingBgSubagents) != 2 {
		t.Fatalf("expected [done] containing @mention not to clear swarm, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}
}

func TestAntigravityCancelTurnClearsPendingBgSubagentsNoResurrection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var turnNum atomic.Int32
	agent := newMockACPAgent()
	agent.promptHandler = func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		conn := a.peer()
		if turnNum.Add(1) == 1 {
			emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_ghost_1", "GhostA")
			emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_ghost_2", "GhostB")
		} else {
			emitInvokeSubagentCompleted(ctx, conn, params.SessionId, "call_fresh_1", "FreshA")
		}
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Dispatched."),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}
	agent.loadHandler = func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
		a.mu.Lock()
		opts := a.buildConfigOptionsLocked()
		a.mu.Unlock()
		return acp.LoadSessionResponse{ConfigOptions: opts}, nil
	}

	hRaw, sh, sink := startAntigravityBgTestSession(t, ctx, "sess-agy-no-resurrect", agent, &bgWatchTiming{
		pollInitial:     20 * time.Millisecond,
		pollMax:         30 * time.Millisecond,
		settleTimeout:   80 * time.Millisecond,
		subagentTimeout: 5 * time.Second,
		quietConfirm:    25 * time.Millisecond,
	})

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "dispatch ghosts"}); err != nil {
		t.Fatalf("StartTurn 1: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		p, ok := ev.payload.(protocol.SessionBackgroundPayload)
		return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 2
	})

	if err := hRaw.CancelTurn(ctx, ""); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	sh.mu.Lock()
	if sh.pendingSubagentWakeups != 0 || len(sh.pendingBgSubagents) != 0 {
		sh.mu.Unlock()
		t.Fatalf("CancelTurn leaked pending bg state: count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}
	sh.mu.Unlock()

	if err := hRaw.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "dispatch fresh"}); err != nil {
		t.Fatalf("StartTurn 2: %v", err)
	}
	waitForMatchingEvent(t, sink, 3*time.Second, func(ev recordedEvent) bool {
		p, ok := ev.payload.(protocol.SessionBackgroundPayload)
		return ev.typ == protocol.EventSessionBackgroundUpdated && ok && p.BackgroundSubagents == 1
	})

	sh.mu.Lock()
	gotCount := sh.pendingSubagentWakeups
	gotItems := append([]protocol.BackgroundActivity(nil), sh.pendingBgSubagents...)
	sh.mu.Unlock()
	if gotCount != 1 || len(gotItems) != 1 || gotItems[0].SourceToolID != "call_fresh_1" {
		t.Fatalf("cancelled ghost subagents resurrected: count=%d items=%+v", gotCount, gotItems)
	}
}

func TestAntigravityPartialSubagentListAndInTurnWakeupReconcile(t *testing.T) {
	sh := &sessionHandle{
		profile:                 harnessProfile{kind: protocol.HarnessAntigravity},
		processedBgControlTools: make(map[string]struct{}),
	}
	sh.observeBgControlToolLocked("sub-a", "invoke_subagent", "Run invoke_subagent", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Role":"Alpha"}`), `{"conversationId":"conv-alpha"}`)
	sh.observeBgControlToolLocked("sub-b", "invoke_subagent", "Run invoke_subagent", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Role":"Beta"}`), `{"conversationId":"conv-beta"}`)
	sh.observeBgControlToolLocked("sub-c", "invoke_subagent", "Run invoke_subagent", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Role":"Gamma"}`), `{"conversationId":"conv-gamma"}`)

	// Partial manage_subagents(list) prunes idle conv-alpha while keeping running conv-beta and conv-gamma.
	sh.observeBgControlToolLocked("list-1", "manage_subagents", "Run manage_subagents", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Action":"list"}`),
		`[{"conversationId":"conv-alpha","state":"idle"},{"conversationId":"conv-beta","state":"running"},{"conversationId":"conv-gamma","state":"running"}]`)
	if sh.pendingSubagentWakeups != 2 || len(sh.pendingBgSubagents) != 2 {
		t.Fatalf("expected partial list to prune conv-alpha only, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}

	// Ignore [swarm] and /task-... system wakeup messages.
	sh.reconcileSubagentWakeupMessageLocked("<SYSTEM_MESSAGE>\nsender=conv-beta content=[swarm] new board message #1\n</SYSTEM_MESSAGE>")
	sh.reconcileSubagentWakeupMessageLocked("<SYSTEM_MESSAGE>\nsender=conv-beta/task-123 finished\n</SYSTEM_MESSAGE>")
	if sh.pendingSubagentWakeups != 2 {
		t.Fatalf("expected swarm/task wakeup messages ignored, got count=%d", sh.pendingSubagentWakeups)
	}

	// Genuine subagent <SYSTEM_MESSAGE> wakeup clears matching conv-beta before end_turn.
	sh.reconcileSubagentWakeupMessageLocked("The following is a <SYSTEM_MESSAGE>\n[Message] timestamp=2027-01-01T00:00:00Z sender=conv-beta priority=HIGH content=done\n</SYSTEM_MESSAGE>")
	if sh.pendingSubagentWakeups != 1 || len(sh.pendingBgSubagents) != 1 || sh.pendingBgSubagents[0].ChildSessionID != "conv-gamma" {
		t.Fatalf("expected in-turn wakeup to clear conv-beta only, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}
}

func TestAntigravityReadOnlyBgStatusEmptyOutputNotCached(t *testing.T) {
	sh := &sessionHandle{
		profile:                 harnessProfile{kind: protocol.HarnessAntigravity},
		processedBgControlTools: make(map[string]struct{}),
	}
	sh.observeBgControlToolLocked("sw-1", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"add","name":"worker-a","brief":"Work"}`), "")
	sh.observeBgControlToolLocked("sub-1", "invoke_subagent", "Run invoke_subagent", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Role":"Scout"}`), `{"conversationId":"conv-1"}`)

	// Empty live output on read-only status calls must NOT permanently insert into processedBgControlTools.
	sh.observeBgControlToolLocked("status-empty", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"status"}`), "")
	sh.observeBgControlToolLocked("list-empty", "manage_subagents", "Run manage_subagents", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Action":"list"}`), "   ")
	if _, cached := sh.processedBgControlTools["status-empty"]; cached {
		t.Fatal("empty swarm(status) must not be cached in processedBgControlTools")
	}
	if _, cached := sh.processedBgControlTools["list-empty"]; cached {
		t.Fatal("empty manage_subagents(list) must not be cached in processedBgControlTools")
	}

	// Replaying the same tool IDs with populated output must parse and clear entries.
	sh.observeBgControlToolLocked("status-empty", "swarm", "Run swarm", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"action":"status"}`),
		`{"members":[{"name":"worker-a","role":"worker","state":"waiting"}]}`)
	if sh.pendingSubagentWakeups != 1 || sh.pendingBgSubagents[0].Kind != protocol.BackgroundActivitySubagent {
		t.Fatalf("expected replayed swarm(status) to clear swarm worker, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}
	sh.observeBgControlToolLocked("list-empty", "manage_subagents", "Run manage_subagents", acp.ToolCallStatusCompleted,
		json.RawMessage(`{"Action":"list"}`),
		`[{"conversationId":"conv-1","state":"idle"}]`)
	if sh.pendingSubagentWakeups != 0 || len(sh.pendingBgSubagents) != 0 {
		t.Fatalf("expected replayed manage_subagents(list) to clear subagent, got count=%d items=%+v", sh.pendingSubagentWakeups, sh.pendingBgSubagents)
	}
}
