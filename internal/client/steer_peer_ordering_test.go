package client

import (
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func mustTestEventEnvelope(t *testing.T, seq uint64, sid, turnID string, ts time.Time, typ protocol.EventType, payload any) protocol.EventEnvelope {
	t.Helper()
	ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, ts, typ, payload)
	if err != nil {
		t.Fatalf("NewEventEnvelope(%s): %v", typ, err)
	}
	return *ev
}

func TestProjectionAndPresenter_SteeredBubbleAndPeerOverlapNotTrappedAtBottomOnCollidingMsgID(t *testing.T) {
	base := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	sid := "sess-agy-steer-order"
	turnID := "turn-1"

	// Simulate an already-persisted Antigravity/ACP session where pre-steer and post-steer
	// assistant messages & thoughts collide on the same IDs (`turn-1-msg-1`, `turn-1-thought-1`),
	// separated by a human steer AND a [skein peer overlap] alert steer.
	events := []protocol.EventEnvelope{
		mustTestEventEnvelope(t, 1, sid, "", base, protocol.EventSessionCreated, protocol.Session{
			ID:        sid,
			ProjectID: "proj-1",
			Title:     "Optimize VPN sync",
			Harness:   protocol.HarnessAntigravity,
			Status:    protocol.SessionIdle,
			CreatedAt: base,
			UpdatedAt: base,
		}),
		mustTestEventEnvelope(t, 2, sid, turnID, base.Add(1*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  turnID,
			Prompt:  "Optimize VPN reconnect",
			Harness: protocol.HarnessAntigravity,
		}),
		mustTestEventEnvelope(t, 3, sid, turnID, base.Add(2*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "turn-1-thought-1",
			Delta:     "Inspecting reconnect path...",
			Completed: true,
		}),
		mustTestEventEnvelope(t, 4, sid, turnID, base.Add(3*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Delta:     "Checking pool reconnect logic first.",
		}),
		mustTestEventEnvelope(t, 5, sid, turnID, base.Add(4*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Content:   "Checking pool reconnect logic first.",
		}),
		mustTestEventEnvelope(t, 6, sid, turnID, base.Add(10*time.Second), protocol.EventTurnSteered, protocol.TurnSteeredPayload{
			TurnID:      turnID,
			Instruction: "Make sure other features are unaffected",
		}),
		mustTestEventEnvelope(t, 7, sid, turnID, base.Add(11*time.Second), protocol.EventTurnSteered, protocol.TurnSteeredPayload{
			TurnID:      turnID,
			Instruction: "[skein peer overlap] apps/desktop/internal/gui/app.go is also touched by sess-b(Peer); coordinate before overwriting.",
		}),
		// Colliding thought & message IDs emitted after the steer barriers!
		mustTestEventEnvelope(t, 8, sid, turnID, base.Add(12*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "turn-1-thought-1",
			Delta:     "Re-checking compatibility and peer overlap...",
			Completed: true,
		}),
		mustTestEventEnvelope(t, 9, sid, turnID, base.Add(15*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Delta:     "All VPN optimizations completed without affecting other features.",
		}),
		mustTestEventEnvelope(t, 10, sid, turnID, base.Add(16*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Content:   "All VPN optimizations completed without affecting other features.",
		}),
		mustTestEventEnvelope(t, 11, sid, turnID, base.Add(17*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     turnID,
			StopReason: "end_turn",
			DurationMs: 16000,
		}),
	}

	ps := newProjectionStore()
	for _, ev := range events {
		ps.applyEvent("host-local", ev)
	}

	tl := ps.cloneTimeline(sid, ps.timelines[sid])
	if tl == nil {
		t.Fatalf("expected timeline for %s", sid)
	}
	if len(tl.Thoughts) != 2 {
		t.Fatalf("expected 2 distinct thought blocks across steer barrier, got %d: %+v", len(tl.Thoughts), tl.Thoughts)
	}
	if tl.Thoughts[0].ThoughtID == tl.Thoughts[1].ThoughtID {
		t.Fatalf("expected post-steer thought to get unique scoped ThoughtID, both were %q", tl.Thoughts[0].ThoughtID)
	}

	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, false)
	wantKinds := []TimelineRenderKind{
		TimelineKindUser,
		TimelineKindAssistantTurn,
		TimelineKindUser,
		TimelineKindPeer,
		TimelineKindAssistantTurn,
	}
	if len(items) != len(wantKinds) {
		t.Fatalf("got %d timeline items, want %d: %+v", len(items), len(wantKinds), items)
	}
	for i, wk := range wantKinds {
		if items[i].Kind != wk {
			t.Fatalf("items[%d].Kind = %q, want %q (all=%+v)", i, items[i].Kind, wk, items)
		}
	}
	if items[1].Message == nil || items[1].Message.Content != "Checking pool reconnect logic first." {
		t.Fatalf("pre-steer assistant content was clobbered: %+v", items[1].Message)
	}
	if items[2].Message == nil || !items[2].Message.Steered || items[2].Message.Content != "Make sure other features are unaffected" {
		t.Fatalf("expected steered user bubble at index 2, got %+v", items[2].Message)
	}
	if !items[3].PeerSteeredTurn || items[3].PeerMessage == nil || items[3].PeerMessage.Kind != protocol.PeerMsgAlert {
		t.Fatalf("expected overlap alert peer card at index 3, got %+v", items[3])
	}
	last := items[len(items)-1]
	if last.Kind != TimelineKindAssistantTurn || last.Message == nil ||
		last.Message.Content != "All VPN optimizations completed without affecting other features." {
		t.Fatalf("expected final post-steer assistant answer at the bottom, got %+v", last)
	}
}

func TestProjection_DelayedPreSteerCompletedFlushDoesNotDuplicateBelowSteer(t *testing.T) {
	base := time.Date(2026, 12, 14, 18, 5, 0, 0, time.UTC)
	sid := "sess-delayed-flush"
	turnID := "turn-1"

	events := []protocol.EventEnvelope{
		mustTestEventEnvelope(t, 1, sid, turnID, base, protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  turnID,
			Prompt:  "Start work",
			Harness: protocol.HarnessAntigravity,
		}),
		mustTestEventEnvelope(t, 2, sid, turnID, base.Add(1*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Delta:     "Partial pre-steer output",
		}),
		mustTestEventEnvelope(t, 3, sid, turnID, base.Add(2*time.Second), protocol.EventTurnSteered, protocol.TurnSteeredPayload{
			TurnID:      turnID,
			Instruction: "Adjust plan",
		}),
		// Delayed completion flush for the pre-steer streaming message arrives right after EventTurnSteered:
		mustTestEventEnvelope(t, 4, sid, turnID, base.Add(3*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Content:   "Partial pre-steer output",
		}),
		// Post-steer message reusing the same MessageID arrives next:
		mustTestEventEnvelope(t, 5, sid, turnID, base.Add(5*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Delta:     "Adjusted final answer",
		}),
		mustTestEventEnvelope(t, 6, sid, turnID, base.Add(6*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "turn-1-msg-1",
			Role:      protocol.RoleAssistant,
			Content:   "Adjusted final answer",
		}),
	}

	ps := newProjectionStore()
	for _, ev := range events {
		ps.applyEvent("host-local", ev)
	}

	items := BuildInterleavedTimeline(ps.cloneTimeline(sid, ps.timelines[sid]), protocol.HarnessAntigravity, nil, false)
	if len(items) != 4 {
		t.Fatalf("expected [User, PreAsst, Steered, PostAsst] with no duplicate pre-steer flush, got %d: %+v", len(items), items)
	}
	if items[1].Message == nil || items[1].Message.Content != "Partial pre-steer output" || items[1].IsStreaming {
		t.Fatalf("expected finalized pre-steer assistant at index 1, got %+v", items[1])
	}
	if items[2].Kind != TimelineKindUser || items[2].Message == nil || !items[2].Message.Steered {
		t.Fatalf("expected steered user bubble at index 2, got %+v", items[2])
	}
	if items[3].Kind != TimelineKindAssistantTurn || items[3].Message == nil || items[3].Message.Content != "Adjusted final answer" {
		t.Fatalf("expected post-steer answer at index 3, got %+v", items[3])
	}
}

func TestProjection_OpenStreamSplitAcrossSteerAndCombinedCompletedDedup(t *testing.T) {
	base := time.Date(2026, 12, 14, 18, 7, 0, 0, time.UTC)
	sid := "sess-open-split"
	turnID := "turn-1"

	// Legacy harness that didn't flush before EventTurnSteered and emitted combined pre+post text in EventMessageCompleted:
	events := []protocol.EventEnvelope{
		mustTestEventEnvelope(t, 1, sid, turnID, base, protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  turnID,
			Prompt:  "Start work",
			Harness: protocol.HarnessCodex,
		}),
		mustTestEventEnvelope(t, 2, sid, turnID, base.Add(1*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "turn-1-msg",
			Role:      protocol.RoleAssistant,
			Delta:     "Before steer. ",
		}),
		mustTestEventEnvelope(t, 3, sid, turnID, base.Add(2*time.Second), protocol.EventTurnSteered, protocol.TurnSteeredPayload{
			TurnID:      turnID,
			Instruction: "Add mobile support too",
		}),
		mustTestEventEnvelope(t, 4, sid, turnID, base.Add(3*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "turn-1-msg",
			Role:      protocol.RoleAssistant,
			Delta:     "After steer with mobile support.",
		}),
		mustTestEventEnvelope(t, 5, sid, turnID, base.Add(4*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "turn-1-msg",
			Role:      protocol.RoleAssistant,
			Content:   "Before steer. After steer with mobile support.",
		}),
	}

	ps := newProjectionStore()
	for _, ev := range events {
		ps.applyEvent("host-local", ev)
	}

	items := BuildInterleavedTimeline(ps.cloneTimeline(sid, ps.timelines[sid]), protocol.HarnessCodex, nil, false)
	if len(items) != 4 {
		t.Fatalf("expected [User, PreAsst, Steered, PostAsst], got %d: %+v", len(items), items)
	}
	if items[1].Message == nil || items[1].Message.Content != "Before steer. " || items[1].IsStreaming {
		t.Fatalf("unexpected pre-steer assistant: %+v", items[1])
	}
	if items[2].Kind != TimelineKindUser || items[2].Message == nil || !items[2].Message.Steered {
		t.Fatalf("unexpected steer item: %+v", items[2])
	}
	if items[3].Message == nil || items[3].Message.Content != "After steer with mobile support." {
		t.Fatalf("expected post-steer message to avoid duplicating pre-steer prefix, got %+v", items[3].Message)
	}
}

func TestProjectionAndPresenter_MidStreamPeerMessageDoesNotTrailFinalAssistantReply(t *testing.T) {
	base := time.Date(2026, 12, 14, 18, 10, 0, 0, time.UTC)
	sid := "sess-midstream-peer"
	turnID := "turn-1"

	peerMsg := protocol.PeerMessage{
		ID:            "pmsg-mid-1",
		ProjectID:     "proj-1",
		FromSessionID: "sess-sibling",
		FromTitle:     "Sibling Worker",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/sibling",
		ToSessionID:   sid,
		Kind:          protocol.PeerMsgInfo,
		Body:          "Heads up: editing router.go",
		CreatedAt:     base.Add(15 * time.Second),
	}

	events := []protocol.EventEnvelope{
		mustTestEventEnvelope(t, 1, sid, turnID, base, protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  turnID,
			Prompt:  "Write full analysis",
			Harness: protocol.HarnessAntigravity,
		}),
		mustTestEventEnvelope(t, 2, sid, turnID, base.Add(2*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m1",
			Role:      protocol.RoleAssistant,
			Delta:     "Part 1. ",
		}),
		// Peer message arrives while m1 is still streaming!
		mustTestEventEnvelope(t, 5, sid, "", base.Add(15*time.Second), protocol.EventPeerMessage, protocol.PeerMessagePayload{
			Message: peerMsg,
		}),
		// m1 continues streaming and finishes well after the peer message!
		mustTestEventEnvelope(t, 8, sid, turnID, base.Add(30*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m1",
			Role:      protocol.RoleAssistant,
			Delta:     "Part 2 final summary.",
		}),
		mustTestEventEnvelope(t, 9, sid, turnID, base.Add(45*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "m1",
			Role:      protocol.RoleAssistant,
			Content:   "Part 1. Part 2 final summary.",
		}),
		mustTestEventEnvelope(t, 10, sid, turnID, base.Add(46*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     turnID,
			StopReason: "end_turn",
		}),
	}

	ps := newProjectionStore()
	for _, ev := range events {
		ps.applyEvent("host-local", ev)
	}

	tl := ps.cloneTimeline(sid, ps.timelines[sid])
	if tl == nil || len(tl.Messages) != 2 {
		t.Fatalf("unexpected timeline messages: %+v", tl)
	}
	if tl.Messages[1].LastSeq != 9 || !tl.Messages[1].UpdatedAt.Equal(base.Add(45*time.Second)) {
		t.Fatalf("expected assistant LastSeq=9 UpdatedAt=+45s, got LastSeq=%d UpdatedAt=%v", tl.Messages[1].LastSeq, tl.Messages[1].UpdatedAt)
	}

	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, false)
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d: %+v", len(items), items)
	}
	if items[0].Kind != TimelineKindUser ||
		items[1].Kind != TimelineKindPeer ||
		items[2].Kind != TimelineKindAssistantTurn {
		t.Fatalf("expected [User, Peer, Assistant] so completed final reply stays at bottom, got: [%s, %s, %s]",
			items[0].Kind, items[1].Kind, items[2].Kind)
	}
}

func TestPresenter_QueuedPeerWakeStaysCoupledAboveWokenTurn(t *testing.T) {
	base := time.Date(2026, 12, 14, 18, 20, 0, 0, time.UTC)
	wakeXML := `<skein_peer_message id="pmsg-wake-q" from="sess-a" from_title="Alpha" from_harness="codex" kind="question">Check API contract?</skein_peer_message>`

	tl := &SessionTimeline{
		SessionID: "sess-b",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Task 1", Timestamp: base},
			{ID: "a1", Seq: 2, LastSeq: 8, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Task 1 done", Timestamp: base.Add(2 * time.Second), UpdatedAt: base.Add(20 * time.Second)},
			{ID: "u2", Seq: 9, TurnID: "t2", Role: protocol.RoleUser, Content: wakeXML, Timestamp: base.Add(21 * time.Second)},
			{ID: "a2", Seq: 10, TurnID: "t2", Role: protocol.RoleAssistant, Content: "Contract looks good", Timestamp: base.Add(25 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pmsg-wake-q",
				FromSessionID: "sess-a",
				ToSessionID:   "sess-b",
				Kind:          protocol.PeerMsgQuestion,
				Body:          "Check API contract?",
				DeliveredSeq:  5,
				CreatedAt:     base.Add(5 * time.Second),
			},
		},
	}

	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, false)
	if len(items) != 4 {
		t.Fatalf("expected 4 items, got %d: %+v", len(items), items)
	}
	wantKinds := []TimelineRenderKind{
		TimelineKindUser,
		TimelineKindAssistantTurn,
		TimelineKindPeer,
		TimelineKindAssistantTurn,
	}
	for i, wk := range wantKinds {
		if items[i].Kind != wk {
			t.Fatalf("items[%d].Kind = %q, want %q (all=%+v)", i, items[i].Kind, wk, items)
		}
	}
	if !items[2].PeerWokeTurn || items[3].TurnID != "t2" {
		t.Fatalf("expected queued-then-woken peer card coupled directly above t2 assistant, got [2]=%+v [3]=%+v", items[2], items[3])
	}
}

func TestProjection_UpsertPeerMessagePreservesDeliveredSeqOnZeroHydration(t *testing.T) {
	base := time.Date(2026, 12, 14, 18, 30, 0, 0, time.UTC)
	sid := "sess-preserve-seq"
	ps := newProjectionStore()
	ev := mustTestEventEnvelope(t, 42, sid, "", base, protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{
			ID:            "pmsg-seq-keep",
			ProjectID:     "proj-1",
			FromSessionID: "sess-other",
			FromBranch:    "feat/other",
			ToSessionID:   sid,
			Kind:          protocol.PeerMsgInfo,
			Body:          "Sync info",
			CreatedAt:     base,
		},
	})
	ps.applyEvent("host-local", ev)

	// Simulate subsequent ListPeerMessages hydration with DeliveredSeq=0 and missing FromBranch:
	ps.projectPeerMessagesBatch(sid, []protocol.PeerMessage{{
		ID:            "pmsg-seq-keep",
		ProjectID:     "proj-1",
		FromSessionID: "sess-other",
		ToSessionID:   sid,
		Kind:          protocol.PeerMsgInfo,
		Body:          "Sync info",
		DeliveredSeq:  0,
		CreatedAt:     base,
	}})

	tl := ps.cloneTimeline(sid, ps.timelines[sid])
	if tl == nil || len(tl.PeerMessages) != 1 {
		t.Fatalf("expected 1 peer message, got %+v", tl)
	}
	pm := tl.PeerMessages[0]
	if pm.DeliveredSeq != 42 {
		t.Fatalf("expected DeliveredSeq=42 preserved across zero-seq upsert, got %d", pm.DeliveredSeq)
	}
	if pm.FromBranch != "feat/other" {
		t.Fatalf("expected FromBranch preserved across sparse upsert, got %q", pm.FromBranch)
	}
}

func TestPresenter_PostSteerAndPostQuestionActivityRendersBelowBarrierNotAboveMsg1(t *testing.T) {
	base := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	sid := "sess-post-steer-activity"
	turnID := "turn-1"

	// Reproduces the real Antigravity session lifecycle:
	//   User -> thought-1 -> msg-1(completed, ask_question lead-in) -> ask_question -> post-answer tools
	//   -> Steer1 -> post-steer thoughts/tools -> Steer2 -> waiting placeholder -> tools -> msg-2 -> subagents -> msg-3
	ps := newProjectionStore()
	apply := func(seq uint64, offsetSec int, typ protocol.EventType, payload any) {
		ps.applyEvent("host-local", mustTestEventEnvelope(t, seq, sid, turnID, base.Add(time.Duration(offsetSec)*time.Second), typ, payload))
	}

	ps.applyEvent("host-local", mustTestEventEnvelope(t, 1, sid, "", base, protocol.EventSessionCreated, protocol.Session{
		ID:        sid,
		ProjectID: "proj-1",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionRunning,
		CreatedAt: base,
		UpdatedAt: base,
	}))
	apply(2, 1, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  turnID,
		Prompt:  "未见修复范围",
		Harness: protocol.HarnessAntigravity,
	})
	apply(3, 2, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-1",
		Delta:      "Previous message omitted ask_question.",
		DurationMs: 1200,
		Completed:  true,
	})
	apply(4, 3, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "抱歉，上一轮漏发了选项卡片，现补上请直接点选：",
	})
	apply(5, 4, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "抱歉，上一轮漏发了选项卡片，现补上请直接点选：",
	})
	apply(6, 5, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-ask",
		Name:       "ask_question",
		Kind:       "other",
		Status:     "done",
	})
	apply(7, 5, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-ask",
		TurnID:  turnID,
		Kind:    "tool",
		Title:   "Run ask_question",
		Status:  "done",
	})

	// Phase 1 (before any steer): post-answer thinking & tools must render BELOW msg-1, NOT above it.
	apply(8, 20, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-2",
		Delta:      "Checking tests after option 1 selected.",
		DurationMs: 2500,
		Completed:  true,
	})
	apply(9, 22, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-read-pre",
		Name:       "read_file",
		Kind:       "read",
		Status:     "done",
	})

	tlPhase1 := ps.cloneTimeline(sid, ps.timelines[sid])
	items1 := BuildInterleavedTimeline(tlPhase1, protocol.HarnessAntigravity, nil, true)
	if len(items1) != 3 {
		t.Fatalf("Phase 1: expected [User, msg-1, live-post-msg1-activity], got %d: %+v", len(items1), items1)
	}
	if items1[1].Message == nil || items1[1].Message.ID != "msg-1" {
		t.Fatalf("Phase 1: expected msg-1 at index 1, got %+v", items1[1])
	}
	if len(items1[1].Thoughts) != 1 || items1[1].Thoughts[0].ThoughtID != "th-1" || len(items1[1].ToolCalls) != 0 {
		t.Fatalf("Phase 1: msg-1 must keep only pre-msg-1 thought and zero post-msg-1 tools, got thoughts=%+v tools=%+v", items1[1].Thoughts, items1[1].ToolCalls)
	}
	if !items1[2].IsSyntheticPlaceholder || !items1[2].IsStreaming || len(items1[2].ToolCalls) != 2 {
		t.Fatalf("Phase 1: expected live post-msg-1 activity block below msg-1 with 2 tools, got %+v", items1[2])
	}

	// Phase 2: Human steer arrives, followed by post-steer thinking and commands.
	apply(10, 25, protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: "具体代码交给 @task，你只负责审核是否完成",
	})
	apply(11, 30, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-3",
		Delta:     "Checking skeind peer roles for @task...",
		Completed: false,
	})
	apply(12, 32, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-roles",
		Name:       "run_command",
		Kind:       "execute",
		Status:     "running",
	})
	apply(13, 32, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-roles",
		TurnID:  turnID,
		Kind:    "command",
		Title:   "skeind peer roles --json",
		Status:  "running",
	})

	tlPhase2 := ps.cloneTimeline(sid, ps.timelines[sid])
	items2 := BuildInterleavedTimeline(tlPhase2, protocol.HarnessAntigravity, nil, true)
	// Expected: [User(0), msg-1(1), pre-steer activity(2), Steer1(3), live post-steer activity(4)]
	if len(items2) != 5 {
		t.Fatalf("Phase 2: expected 5 items [User, msg-1, pre-steer, Steer1, live-post-steer], got %d: %+v", len(items2), items2)
	}
	if items2[1].Message == nil || len(items2[1].ToolCalls) != 0 || items2[1].TurnMetrics != nil {
		t.Fatalf("Phase 2: msg-1 must NOT absorb post-steer tools or live TurnMetrics: %+v", items2[1])
	}
	if !items2[2].IsSyntheticPlaceholder || items2[2].IsStreaming || len(items2[2].ToolCalls) != 2 {
		t.Fatalf("Phase 2: pre-steer activity card must be settled above Steer1 with 2 tools, got %+v", items2[2])
	}
	if items2[3].Kind != TimelineKindUser || items2[3].Message == nil || !items2[3].Message.Steered {
		t.Fatalf("Phase 2: expected Steer1 user bubble at index 3, got %+v", items2[3])
	}
	postSteer := items2[4]
	if postSteer.Kind != TimelineKindAssistantTurn || !postSteer.IsSyntheticPlaceholder || !postSteer.IsStreaming {
		t.Fatalf("Phase 2: expected live post-steer assistant block at index 4, got %+v", postSteer)
	}
	if len(postSteer.Thoughts) != 1 || postSteer.Thoughts[0].ThoughtID != "th-3" || len(postSteer.ActiveToolCalls) != 1 || postSteer.ActiveToolCalls[0].ToolCallID != "tc-roles" {
		t.Fatalf("Phase 2: post-steer block missing live thought/tool: thoughts=%+v tools=%+v", postSteer.Thoughts, postSteer.ToolCalls)
	}
	if postSteer.TurnMetrics == nil || !postSteer.TurnMetrics.IsLive {
		t.Fatalf("Phase 2: expected live TurnMetrics on bottom post-steer block, got %+v", postSteer.TurnMetrics)
	}

	// Phase 3: Post-steer tools settle, then user sends Steer2 ("怎么还没反应") while model is silent.
	apply(14, 120, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-3",
		DurationMs: 90000,
		Completed:  true,
	})
	apply(15, 120, protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc-roles",
		Status:     "done",
	})
	apply(16, 120, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-roles",
		TurnID:  turnID,
		Kind:    "command",
		Title:   "skeind peer roles --json",
		Status:  "done",
	})
	apply(17, 150, protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: "怎么还没反应",
	})

	tlPhase3 := ps.cloneTimeline(sid, ps.timelines[sid])
	items3 := BuildInterleavedTimeline(tlPhase3, protocol.HarnessAntigravity, nil, true)
	// Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), pre-steer2(4), Steer2(5), live waiting placeholder(6)]
	if len(items3) != 7 {
		t.Fatalf("Phase 3: expected 7 items with live waiting placeholder below Steer2, got %d: %+v", len(items3), items3)
	}
	if items3[4].IsStreaming || len(items3[4].ToolCalls) != 1 {
		t.Fatalf("Phase 3: pre-steer2 card should be settled above Steer2, got %+v", items3[4])
	}
	if items3[5].Kind != TimelineKindUser || items3[5].Message == nil || !items3[5].Message.Steered || items3[5].Message.Content != "怎么还没反应" {
		t.Fatalf("Phase 3: expected Steer2 at index 5, got %+v", items3[5])
	}
	if items3[6].Kind != TimelineKindAssistantTurn || !items3[6].IsSyntheticPlaceholder || !items3[6].IsStreaming {
		t.Fatalf("Phase 3: expected live streaming placeholder below Steer2 at index 6, got %+v", items3[6])
	}

	// Phase 4: Agent writes prompt files, sends msg-2, spawns subagent worklog (with Seq=21), sends msg-3, completes turn.
	apply(18, 165, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-write-prompt",
		Name:       "write_file",
		Kind:       "edit",
		Status:     "done",
	})
	apply(19, 170, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Content:   "现已并行派发 @task 子任务：",
	})
	apply(20, 171, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "peer_spawn_sess_child_1",
		TurnID:  turnID,
		Kind:    "subagent",
		Title:   "task-dewarp",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "sess_child_1",
			Role:           "task",
			Harness:        protocol.HarnessDroid,
		},
	})
	apply(21, 175, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-3",
		Role:      protocol.RoleAssistant,
		Content:   "子任务已在后台运行中。",
	})
	apply(22, 180, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: "end_turn",
		DurationMs: 179000,
	})

	tlPhase4 := ps.cloneTimeline(sid, ps.timelines[sid])
	if len(tlPhase4.WorkLog) == 0 || tlPhase4.WorkLog[len(tlPhase4.WorkLog)-1].Seq != 20 {
		t.Fatalf("Phase 4: expected subagent WorkLogPayload.Seq=20 preserved in projection, got %+v", tlPhase4.WorkLog)
	}
	items4 := BuildInterleavedTimeline(tlPhase4, protocol.HarnessAntigravity, nil, false)
	// Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), pre-steer2(4), Steer2(5), msg-2(6), msg-3(7)]
	if len(items4) != 8 {
		t.Fatalf("Phase 4: expected 8 items after completion, got %d: %+v", len(items4), items4)
	}
	if items4[6].Message == nil || items4[6].Message.ID != "msg-2" || len(items4[6].ToolCalls) != 1 || items4[6].ToolCalls[0].ToolCallID != "tc-write-prompt" {
		t.Fatalf("Phase 4: expected msg-2 to own post-steer2 write_file tool, got %+v", items4[6])
	}
	if items4[7].Message == nil || items4[7].Message.ID != "msg-3" || len(items4[7].PinnedSubagents) != 1 || items4[7].PinnedSubagents[0].EntryID != "peer_spawn_sess_child_1" {
		t.Fatalf("Phase 4: expected msg-3 at bottom to own spawned subagent card, got %+v", items4[7])
	}
	if len(items4[1].PinnedSubagents) != 0 || len(items4[1].ToolCalls) != 0 {
		t.Fatalf("Phase 4: msg-1 must remain clean without post-steer tools or subagents, got %+v", items4[1])
	}
}

func TestPresenter_CollapsesDegenerateDotAndWhitespaceFillerMessagesIntoUnifiedActivity(t *testing.T) {
	base := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	sid := "sess-omp-dot-filler"
	turnID := "turn-refactor"

	ps := newProjectionStore()
	apply := func(seq uint64, offsetSec int, typ protocol.EventType, payload any) {
		ps.applyEvent("host-local", mustTestEventEnvelope(t, seq, sid, turnID, base.Add(time.Duration(offsetSec)*time.Second), typ, payload))
	}

	ps.applyEvent("host-local", mustTestEventEnvelope(t, 1, sid, "", base, protocol.EventSessionCreated, protocol.Session{
		ID:        sid,
		ProjectID: "proj-1",
		Harness:   protocol.HarnessOMP,
		Status:    protocol.SessionRunning,
		CreatedAt: base,
		UpdatedAt: base,
	}))
	apply(2, 1, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  turnID,
		Prompt:  "重构此项目的前端页面",
		Harness: protocol.HarnessOMP,
	})

	// Three consecutive tool-calling steps where the model emits "." or "\n" before tool calls.
	apply(3, 2, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th-1", Delta: "Reading PRODUCT.md", DurationMs: 100, Completed: true})
	apply(4, 2, protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "msg-1", Role: protocol.RoleAssistant, Delta: "."})
	apply(5, 3, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "msg-1", Role: protocol.RoleAssistant, Content: "."})
	apply(6, 3, protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc-1", Name: "bash", Kind: "execute", Status: "done"})
	apply(7, 3, protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc-2", Name: "read", Kind: "read", Status: "done"})

	apply(8, 5, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th-2", Delta: "Reading App.tsx", DurationMs: 1200, Completed: true})
	apply(9, 5, protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "msg-2", Role: protocol.RoleAssistant, Delta: "."})
	apply(10, 6, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "msg-2", Role: protocol.RoleAssistant, Content: "."})
	apply(11, 6, protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc-3", Name: "read", Kind: "read", Status: "done"})

	apply(12, 8, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th-3", Delta: "Checking layout", DurationMs: 700, Completed: true})
	apply(13, 8, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "msg-3", Role: protocol.RoleAssistant, Content: "\n"})
	apply(14, 9, protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc-4", Name: "bash", Kind: "execute", Status: "running"})

	// While running before any real prose arrives: all 3 filler messages collapse into ONE live activity card!
	tlLive := ps.cloneTimeline(sid, ps.timelines[sid])
	liveItems := BuildInterleavedTimeline(tlLive, protocol.HarnessOMP, nil, true)
	if len(liveItems) != 2 {
		t.Fatalf("live: expected [User, 1 unified live activity card], got %d: %+v", len(liveItems), liveItems)
	}
	if liveItems[1].Kind != TimelineKindAssistantTurn || !liveItems[1].IsSyntheticPlaceholder || !liveItems[1].IsStreaming {
		t.Fatalf("live: expected single streaming synthetic assistant card, got %+v", liveItems[1])
	}
	if liveItems[1].Message != nil {
		t.Fatalf("live: expected nil message on unified activity card (no '.' bubble), got %+v", liveItems[1].Message)
	}
	if len(liveItems[1].Thoughts) != 3 || len(liveItems[1].ToolCalls) != 4 {
		t.Fatalf("live: expected all 3 thoughts and 4 tools unified, got thoughts=%d tools=%d", len(liveItems[1].Thoughts), len(liveItems[1].ToolCalls))
	}

	// Real prose update arrives ("msg-4"), followed by one more "." + tool, then final summary ("msg-6").
	apply(15, 10, protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{ToolCallID: "tc-4", Status: "done"})
	apply(16, 12, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-4",
		Role:      protocol.RoleAssistant,
		Content:   "设计方向已定：开始重构前端页面。",
	})
	apply(17, 13, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "msg-5", Role: protocol.RoleAssistant, Content: "."})
	apply(18, 14, protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc-5", Name: "write", Kind: "edit", Status: "done"})
	apply(19, 16, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-6",
		Role:      protocol.RoleAssistant,
		Content:   ".gitignore 与前端重构已完成。",
	})
	apply(20, 17, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: "end_turn",
		DurationMs: 16000,
	})

	tlDone := ps.cloneTimeline(sid, ps.timelines[sid])
	doneItems := BuildInterleavedTimeline(tlDone, protocol.HarnessOMP, nil, false)
	// Expected: [User, msg-4 (owning th-1..3 + tc-1..4), msg-6 (owning tc-5)] — ZERO "." cards!
	if len(doneItems) != 3 {
		t.Fatalf("done: expected [User, msg-4, msg-6] with all '.' messages collapsed, got %d: %+v", len(doneItems), doneItems)
	}
	if doneItems[1].Message == nil || doneItems[1].Message.ID != "msg-4" || len(doneItems[1].ToolCalls) != 4 || len(doneItems[1].Thoughts) != 3 {
		t.Fatalf("done: msg-4 should absorb pre-msg-4 thoughts/tools, got %+v", doneItems[1])
	}
	if doneItems[2].Message == nil || doneItems[2].Message.ID != "msg-6" || doneItems[2].Message.Content != ".gitignore 与前端重构已完成。" || len(doneItems[2].ToolCalls) != 1 || doneItems[2].ToolCalls[0].ToolCallID != "tc-5" {
		t.Fatalf("done: msg-6 should absorb post-msg-4 tc-5 and preserve leading dot prose, got %+v", doneItems[2])
	}

	// Positive control: a completed single-turn reply where the model genuinely answered "." with NO tools/steers is preserved.
	tlLiteralDot := &SessionTimeline{
		SessionID: "sess-literal-dot",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Reply with a single dot", Timestamp: base},
			{ID: "a1", Seq: 3, TurnID: "t1", Role: protocol.RoleAssistant, Content: ".", Timestamp: base.Add(2 * time.Second)},
		},
		Thoughts: []ThoughtBlock{
			{ThoughtID: "th1", Seq: 2, TurnID: "t1", Content: "User explicitly asked for a dot.", Completed: true, Timestamp: base.Add(time.Second)},
		},
		Turns: map[string]TurnSummary{
			"t1": {TurnID: "t1", StopReason: "end_turn", Completed: true},
		},
	}
	dotItems := BuildInterleavedTimeline(tlLiteralDot, protocol.HarnessOMP, nil, false)
	if len(dotItems) != 2 || dotItems[1].Message == nil || dotItems[1].Message.Content != "." {
		t.Fatalf("literal standalone '.' reply with no tools must be preserved, got %+v", dotItems)
	}
}
