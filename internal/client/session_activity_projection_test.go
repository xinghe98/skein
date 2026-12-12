package client

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func mustMarshalPayload(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return b
}

func TestProjectionKeepsSessionOrderStableDuringStreamingAndPromotesOnMilestones(t *testing.T) {
	ps := newProjectionStore()
	t0 := time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC)
	t1 := t0.Add(1 * time.Minute)
	t2 := t0.Add(2 * time.Minute)

	ps.projects["proj_1"] = protocol.Project{
		ID:     "proj_1",
		HostID: "local",
		Name:   "skein",
	}
	ps.sessions["sess_a"] = protocol.Session{
		ID:        "sess_a",
		ProjectID: "proj_1",
		HostID:    "local",
		Title:     "Agent A",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: t0,
		UpdatedAt: t1,
	}
	ps.sessions["sess_b"] = protocol.Session{
		ID:        "sess_b",
		ProjectID: "proj_1",
		HostID:    "local",
		Title:     "Agent B",
		Harness:   protocol.HarnessOMP,
		Status:    protocol.SessionRunning,
		CreatedAt: t0,
		UpdatedAt: t2,
	}

	// High-frequency streaming, tool, worklog, intermediate message, diff fan-out, and metadata
	// events on sess_a at timestamps AFTER t2 must NOT reorder sess_a ahead of sess_b.
	seq := uint64(10)
	nonMilestoneEvents := []struct {
		typ     protocol.EventType
		payload any
	}{
		{protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Role: protocol.RoleAssistant, Delta: "Streaming chunk 1"}},
		{protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th1", Delta: "Reasoning chunk 1"}},
		{protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc1", Name: "read_file", Status: "running"}},
		{protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{ToolCallID: "tc1", OutputDelta: "ok", Status: "done"}},
		{protocol.EventWorkLogEntry, protocol.WorkLogPayload{EntryID: "wl1", Title: "Read file", Status: "done"}},
		{protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "m1", Role: protocol.RoleAssistant, Content: "Streaming chunk 1 done"}},
		{protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{WorktreeID: "wt1", TotalAdditions: 25, TotalDeletions: 7}},
		{protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{Steps: []protocol.PlanStep{{ID: "s1", Title: "Plan", Status: "in_progress"}}}},
		{protocol.EventCommandsUpdated, protocol.CommandsUpdatedPayload{}},
		{protocol.EventTurnQueued, protocol.TurnQueuedPayload{QueueID: "q1", SessionID: "sess_a", Prompt: "follow-up", Action: "queued"}},
		{protocol.EventApprovalResolved, protocol.ApprovalResolution{ApprovalID: "ap_old", SessionID: "sess_a", Decision: protocol.DecisionApproveOnce}},
		{protocol.EventPeerMessage, protocol.PeerMessage{ID: "pm1", Body: "fyi"}},
	}

	for i, tc := range nonMilestoneEvents {
		seq++
		evTS := t2.Add(time.Duration(i+1) * time.Second)
		ps.applyEvent("local", protocol.EventEnvelope{
			Seq:       seq,
			SessionID: "sess_a",
			TurnID:    "turn_a1",
			Timestamp: evTS,
			Type:      tc.typ,
			Payload:   mustMarshalPayload(t, tc.payload),
		})

		snap := ps.snapshot(nil)
		if got := snap.Sessions["sess_a"].UpdatedAt; !got.Equal(t1) {
			t.Fatalf("event %s mutated sess_a.UpdatedAt: got %v, want %v", tc.typ, got, t1)
		}
		groups := GroupSessions(snap, SidebarGroupRecent, SidebarSortUpdated, "")
		if len(groups) != 1 || len(groups[0].SessionIDs) != 2 || groups[0].SessionIDs[0] != "sess_b" {
			t.Fatalf("event %s reshuffled session order: got %v, want [sess_b, sess_a]", tc.typ, groups[0].SessionIDs)
		}
	}

	// Verify live session state (messages, thoughts, tools, diff stats) still projected cleanly.
	snap := ps.snapshot(nil)
	if snap.Sessions["sess_a"].Additions != 25 || snap.Sessions["sess_a"].Deletions != 7 {
		t.Fatalf("expected live diff stats +25/-7, got +%d/-%d", snap.Sessions["sess_a"].Additions, snap.Sessions["sess_a"].Deletions)
	}
	if tl := snap.Timelines["sess_a"]; tl == nil || len(tl.Messages) == 0 || len(tl.ToolCalls) == 0 || len(tl.Thoughts) == 0 {
		t.Fatalf("expected live timeline content projected while UpdatedAt stayed stable: %+v", tl)
	}

	// Milestone event (turn.completed) on sess_a at t3 > t2 MUST advance UpdatedAt and promote sess_a.
	t3 := t2.Add(5 * time.Minute)
	seq++
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       seq,
		SessionID: "sess_a",
		TurnID:    "turn_a1",
		Timestamp: t3,
		Type:      protocol.EventTurnCompleted,
		Payload:   mustMarshalPayload(t, protocol.TurnCompletedPayload{TurnID: "turn_a1", StopReason: "end_turn"}),
	})

	afterComplete := ps.snapshot(nil)
	if got := afterComplete.Sessions["sess_a"].UpdatedAt; !got.Equal(t3) {
		t.Fatalf("turn.completed did not advance sess_a.UpdatedAt: got %v, want %v", got, t3)
	}
	groups := GroupSessions(afterComplete, SidebarGroupRecent, SidebarSortUpdated, "")
	if len(groups) != 1 || groups[0].SessionIDs[0] != "sess_a" || groups[0].SessionIDs[1] != "sess_b" {
		t.Fatalf("expected [sess_a, sess_b] after turn.completed, got %v", groups[0].SessionIDs)
	}

	// Milestone event (approval.requested) on sess_b at t4 > t3 MUST promote sess_b back to top.
	t4 := t3.Add(1 * time.Minute)
	seq++
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       seq,
		SessionID: "sess_b",
		TurnID:    "turn_b1",
		Timestamp: t4,
		Type:      protocol.EventApprovalRequested,
		Payload:   mustMarshalPayload(t, protocol.ApprovalRequest{ApprovalID: "ap_b1", SessionID: "sess_b", TurnID: "turn_b1", Title: "Run bash", Command: "bash"}),
	})

	afterAppr := ps.snapshot(nil)
	if got := afterAppr.Sessions["sess_b"].UpdatedAt; !got.Equal(t4) {
		t.Fatalf("approval.requested did not advance sess_b.UpdatedAt: got %v, want %v", got, t4)
	}
	groups = GroupSessions(afterAppr, SidebarGroupRecent, SidebarSortUpdated, "")
	if len(groups) != 1 || groups[0].SessionIDs[0] != "sess_b" || groups[0].SessionIDs[1] != "sess_a" {
		t.Fatalf("expected [sess_b, sess_a] after approval.requested, got %v", groups[0].SessionIDs)
	}
}
