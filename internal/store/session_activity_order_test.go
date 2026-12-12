package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestAppendEventAdvancesUpdatedAtOnlyOnMilestones(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "milestone-order.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	tOlder := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	tNewer := tOlder.Add(10 * time.Minute)

	proj := protocol.Project{
		ID:            "proj_milestone",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
		CreatedAt:     tOlder,
		UpdatedAt:     tNewer,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sessOld := protocol.Session{
		ID:         "sess_old",
		ProjectID:  proj.ID,
		HostID:     "local",
		Title:      "Streaming Session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionRunning,
		CreatedAt:  tOlder,
		UpdatedAt:  tOlder,
	}
	sessNew := protocol.Session{
		ID:         "sess_new",
		ProjectID:  proj.ID,
		HostID:     "local",
		Title:      "Newer Session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionRunning,
		CreatedAt:  tNewer,
		UpdatedAt:  tNewer,
	}
	if err := st.CreateSession(ctx, sessOld); err != nil {
		t.Fatalf("CreateSession old: %v", err)
	}
	if err := st.CreateSession(ctx, sessNew); err != nil {
		t.Fatalf("CreateSession new: %v", err)
	}

	// Non-milestone streaming/progress/diff/metadata events must NOT bump updated_at_ms
	// or reorder sess_old ahead of sess_new, while still projecting digest columns.
	nonMilestones := []struct {
		typ     protocol.EventType
		payload any
	}{
		{protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Role: protocol.RoleAssistant, Delta: "Working..."}},
		{protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th1", Delta: "Thinking..."}},
		{protocol.EventToolCallStarted, protocol.ToolCallPayload{ToolCallID: "tc1", Name: "edit_file", Status: "running"}},
		{protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{ToolCallID: "tc1", Status: "done"}},
		{protocol.EventWorkLogEntry, protocol.WorkLogPayload{EntryID: "wl1", Kind: "step", Title: "Checked files", Status: "done"}},
		{protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "m1", Role: protocol.RoleAssistant, Content: "Intermediate update"}},
		{protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{WorktreeID: "wt1", TotalAdditions: 12, TotalDeletions: 3}},
		{protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{Steps: []protocol.PlanStep{{ID: "1", Title: "Step 1", Status: "in_progress"}}}},
		{protocol.EventCommandsUpdated, protocol.CommandsUpdatedPayload{}},
		{protocol.EventTurnQueued, protocol.TurnQueuedPayload{QueueID: "q1", SessionID: sessOld.ID, Prompt: "next", Action: "queued"}},
		{protocol.EventApprovalResolved, protocol.ApprovalResolution{ApprovalID: "a1", SessionID: sessOld.ID, Decision: protocol.DecisionApproveOnce}},
		{protocol.EventPeerMessage, protocol.PeerMessagePayload{}},
		{protocol.EventSessionUpdated, sessOld},
	}

	for _, tc := range nonMilestones {
		if _, err := st.AppendEvent(ctx, sessOld.ID, "turn_1", tc.typ, tc.payload); err != nil {
			t.Fatalf("AppendEvent(%s): %v", tc.typ, err)
		}
		got, err := st.GetSession(ctx, sessOld.ID)
		if err != nil {
			t.Fatalf("GetSession after %s: %v", tc.typ, err)
		}
		if !got.UpdatedAt.Equal(tOlder) {
			t.Fatalf("event %s bumped UpdatedAt: got %v, want %v", tc.typ, got.UpdatedAt, tOlder)
		}
	}

	// Verify digest columns still updated even though UpdatedAt remained frozen.
	gotOld, err := st.GetSession(ctx, sessOld.ID)
	if err != nil {
		t.Fatalf("GetSession old: %v", err)
	}
	if gotOld.Additions != 12 || gotOld.Deletions != 3 {
		t.Fatalf("expected diff stats +12/-3 projected, got +%d/-%d", gotOld.Additions, gotOld.Deletions)
	}
	digestOld, err := st.GetSessionDigest(ctx, sessOld.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest old: %v", err)
	}
	if digestOld.Summary != "Intermediate update" {
		t.Fatalf("expected summary projected in digest, got %q", digestOld.Summary)
	}
	if !digestOld.UpdatedAt.Equal(tOlder) {
		t.Fatalf("expected digest UpdatedAt preserved (%v), got %v", tOlder, digestOld.UpdatedAt)
	}

	list, err := st.ListSessions(ctx, proj.ID, false)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(list) != 2 || list[0].ID != sessNew.ID || list[1].ID != sessOld.ID {
		t.Fatalf("expected stable order [sess_new, sess_old], got %+v", []string{list[0].ID, list[1].ID})
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopen from disk and confirm milestone events advance updated_at_ms & promote sess_old.
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	milestones := []struct {
		typ     protocol.EventType
		payload any
	}{
		{protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t2", Prompt: "hello"}},
		{protocol.EventTurnSteered, protocol.TurnSteeredPayload{TurnID: "t2", Instruction: "adjust"}},
		{protocol.EventApprovalRequested, protocol.ApprovalRequest{ApprovalID: "ap1", SessionID: sessOld.ID, TurnID: "t2", Title: "Run bash", Command: "bash"}},
		{protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: "t2", StopReason: "end_turn"}},
		{protocol.EventSessionError, protocol.SessionErrorPayload{Error: protocol.RPCError{Message: "boom"}}},
	}

	prevUpdated := tOlder
	for _, tc := range milestones {
		// Sleep 2ms so unix-ms wall clock strictly advances between milestone checks.
		time.Sleep(2 * time.Millisecond)
		if _, err := reopened.AppendEvent(ctx, sessOld.ID, "t2", tc.typ, tc.payload); err != nil {
			t.Fatalf("AppendEvent milestone %s: %v", tc.typ, err)
		}
		got, err := reopened.GetSession(ctx, sessOld.ID)
		if err != nil {
			t.Fatalf("GetSession after milestone %s: %v", tc.typ, err)
		}
		if !got.UpdatedAt.After(prevUpdated) {
			t.Fatalf("milestone %s did not advance UpdatedAt: prev=%v got=%v", tc.typ, prevUpdated, got.UpdatedAt)
		}
		prevUpdated = got.UpdatedAt
	}

	afterList, err := reopened.ListSessions(ctx, proj.ID, false)
	if err != nil {
		t.Fatalf("ListSessions after milestones: %v", err)
	}
	if len(afterList) != 2 || afterList[0].ID != sessOld.ID || afterList[1].ID != sessNew.ID {
		t.Fatalf("expected sess_old promoted to top after milestone, got [%s, %s]", afterList[0].ID, afterList[1].ID)
	}
}
