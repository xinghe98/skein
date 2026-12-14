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
