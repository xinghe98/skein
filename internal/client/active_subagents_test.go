package client

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestResolveActiveSubagentsForParent_DeduplicatesAndTracksIdleParent(t *testing.T) {
	now := time.Now().UTC()
	parentID := "sess_parent"
	childID := "sess_child_agy"

	snap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {
				ID:        parentID,
				HostID:    "local",
				ProjectID: "proj1",
				Title:     "Review project",
				Harness:   protocol.HarnessDroid,
				Status:    protocol.SessionIdle,
				UpdatedAt: now,
			},
			childID: {
				ID:              childID,
				ParentSessionID: parentID,
				HostID:          "local",
				ProjectID:       "proj1",
				Title:           "自动寻边裁剪修复",
				Harness:         protocol.HarnessAntigravity,
				Model:           "gemini-4-neon",
				ReasoningEffort: "high",
				Ephemeral:       true,
				Status:          protocol.SessionRunning,
				CreatedAt:       now.Add(-20 * time.Second),
				UpdatedAt:       now,
			},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				WorkLog: []protocol.WorkLogPayload{
					{
						EntryID: "peer_spawn_" + childID,
						Kind:    "subagent",
						Title:   "自动寻边裁剪修复",
						Status:  "running",
						Subagent: &protocol.SubagentRunMeta{
							ChildSessionID:  childID,
							Harness:         protocol.HarnessAntigravity,
							Model:           "gemini-4-neon",
							ReasoningEffort: "high",
							Ephemeral:       true,
						},
					},
					{
						EntryID: "peer_wait_" + childID,
						Kind:    "subagent",
						Title:   "自动寻边裁剪修复",
						Status:  "running",
						Subagent: &protocol.SubagentRunMeta{
							ChildSessionID: childID,
							Harness:        protocol.HarnessAntigravity,
							Model:          "gemini-4-neon",
							Ephemeral:      true,
						},
					},
				},
			},
		},
		PeerPresences: map[string]protocol.PeerPresence{
			childID: {
				SessionID:     childID,
				Status:        protocol.SessionRunning,
				CurrentIntent: "Fixing autocrop edge detection",
			},
		},
	}

	// Parent's own turn is NOT running (keeps composer Send intact).
	if IsSessionEffectivelyRunning(snap.Sessions[parentID], snap.Timelines[parentID]) {
		t.Fatal("parent own turn should remain idle")
	}

	// Deduplicated active subagent list must contain exactly 1 child.
	items := ResolveActiveSubagentsForParent(snap, parentID)
	if len(items) != 1 {
		t.Fatalf("got %d active subagents, want 1: %+v", len(items), items)
	}
	if items[0].ChildSessionID != childID {
		t.Fatalf("ChildSessionID = %q, want %q", items[0].ChildSessionID, childID)
	}
	if items[0].Harness != protocol.HarnessAntigravity || items[0].Model != "gemini-4-neon" {
		t.Fatalf("unexpected harness/model: %+v", items[0])
	}
	if items[0].ActivityDetail != "Fixing autocrop edge detection" {
		t.Fatalf("ActivityDetail = %q, want peer intent", items[0].ActivityDetail)
	}

	// Status grouping & Attention buckets & LiveActivity must roll up parent into Working!
	statusGroups := GroupSessions(snap, SidebarGroupStatus, SidebarSortUpdated, "")
	if len(statusGroups) != 1 || statusGroups[0].Label != "working" || len(statusGroups[0].SessionIDs) != 1 || statusGroups[0].SessionIDs[0] != parentID {
		t.Fatalf("expected parent rolled up into working status group, got %+v", statusGroups)
	}
	buckets := BuildAttentionBuckets(snap)
	if len(buckets.Working) != 1 || buckets.Working[0].SessionID != parentID {
		t.Fatalf("expected parent in attention Working bucket, got %+v", buckets)
	}
	live := ComputeLiveActivityState(snap)
	if !live.Active || live.Status != LiveStatusRunning || live.RunningSessionCount != 1 {
		t.Fatalf("expected LiveActivity Running (RunningSessionCount=1), got active=%v status=%q count=%d", live.Active, live.Status, live.RunningSessionCount)
	}
}

func TestResolveActiveSubagentsForParent_SettledChildOverridesStaleWorkLog(t *testing.T) {
	now := time.Now().UTC()
	parentID := "sess_parent"
	childID := "sess_child_done"

	snap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionIdle, UpdatedAt: now},
			childID: {
				ID:              childID,
				ParentSessionID: parentID,
				Title:           "Finished child",
				Ephemeral:       true,
				Status:          protocol.SessionIdle,
				UpdatedAt:       now,
			},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				WorkLog: []protocol.WorkLogPayload{
					{
						EntryID: "peer_spawn_" + childID,
						Kind:    "subagent",
						Title:   "Finished child",
						Status:  "running", // lagging worklog status
						Subagent: &protocol.SubagentRunMeta{
							ChildSessionID: childID,
							Ephemeral:      true,
						},
					},
				},
			},
		},
	}

	items := ResolveActiveSubagentsForParent(snap, parentID)
	if len(items) != 0 {
		t.Fatalf("settled child must not appear as ghost active subagent: %+v", items)
	}
}

func TestResolveActiveSubagentsForParent_WaitingApprovalPrioritizedAndRolledUp(t *testing.T) {
	now := time.Now().UTC()
	parentID := "sess_parent"
	runningID := "sess_child_run"
	waitingID := "sess_child_wait"

	snap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionIdle, UpdatedAt: now},
			runningID: {
				ID:              runningID,
				ParentSessionID: parentID,
				Title:           "Running child",
				Ephemeral:       true,
				Status:          protocol.SessionRunning,
				UpdatedAt:       now,
			},
			waitingID: {
				ID:              waitingID,
				ParentSessionID: parentID,
				Title:           "Approval child",
				Ephemeral:       true,
				Status:          protocol.SessionWaitingApproval,
				UnreadApprovals: 1,
				UpdatedAt:       now.Add(-5 * time.Second),
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			waitingID: {{ApprovalID: "appr_1", SessionID: waitingID}},
		},
	}

	items := ResolveActiveSubagentsForParent(snap, parentID)
	if len(items) != 2 {
		t.Fatalf("got %d active subagents, want 2", len(items))
	}
	if items[0].ChildSessionID != waitingID || !items[0].WaitingApproval {
		t.Fatalf("expected approval-waiting child first, got %+v", items[0])
	}
	statusGroups := GroupSessions(snap, SidebarGroupStatus, SidebarSortUpdated, "")
	if len(statusGroups) != 1 || statusGroups[0].Label != "needs_you" {
		t.Fatalf("expected parent rolled up into needs_you when child awaits approval, got %+v", statusGroups)
	}
}

func TestResolveActiveSubagentsForParent_CompactedMobileSnapshotPreservesMetadataAndDispatchedPhase(t *testing.T) {
	now := time.Now().UTC()
	parentID := "sess_parent_compact"

	rawTL := &SessionTimeline{
		SessionID: parentID,
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "Audit architecture"},
		},
		ToolCalls: []ToolCallState{
			{
				ToolCallID: "call_working",
				Seq:        2,
				TurnID:     "turn-1",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input:      json.RawMessage(`{"Role":"Codebase Researcher","TypeName":"research","Model":"pro","Prompt":"Inspect layer 1 parity"}`),
				Output:     `{"conversation_id":"conv_work_1"}`,
				Status:     "running",
				Timestamp:  now,
			},
			{
				ToolCallID: "call_dispatched",
				Seq:        3,
				TurnID:     "turn-1",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input:      json.RawMessage(`{"Role":"Mobile Fixer","TypeName":"self","Model":"pro","Prompt":"Fix timeline cache"}`),
				Output:     `{"conversationId":"conv_disp_1"}`,
				Status:     "done",
				Timestamp:  now,
			},
		},
	}
	summary := SummarizeActivity(rawTL.ToolCalls, rawTL.WorkLog)
	rawTL.ActivitySummary = &summary

	// Verify canonical ActivitySummary classifies call_dispatched as "dispatched".
	var dispItem *ActivityItem
	for i := range rawTL.ActivitySummary.Items {
		if rawTL.ActivitySummary.Items[i].ID == "call_dispatched" {
			dispItem = &rawTL.ActivitySummary.Items[i]
			break
		}
	}
	if dispItem == nil || dispItem.Collab == nil || dispItem.Collab.Phase != "dispatched" {
		t.Fatalf("expected call_dispatched to have collab phase=dispatched, got %+v", dispItem)
	}

	origSnap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {
				ID:        parentID,
				HostID:    "local",
				ProjectID: "proj1",
				Title:     "Parent",
				Harness:   protocol.HarnessAntigravity,
				Status:    protocol.SessionRunning,
				UpdatedAt: now,
			},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: rawTL,
		},
	}

	compactSnap := CompactSnapshotForMobile(origSnap)
	// Confirm compaction really stripped raw ToolCalls Input/Output.
	for _, tc := range compactSnap.Timelines[parentID].ToolCalls {
		if tc.Input != nil || tc.Output != "" {
			t.Fatalf("expected CompactSnapshotForMobile to strip Input/Output on %q, got input=%s output=%q", tc.ToolCallID, string(tc.Input), tc.Output)
		}
	}

	items := ResolveActiveSubagentsForParent(compactSnap, parentID)
	if len(items) != 2 {
		t.Fatalf("expected 2 active subagents (working + dispatched) on compacted snapshot, got %d: %+v", len(items), items)
	}
	bySource := make(map[string]ActiveSubagentItem, len(items))
	for _, it := range items {
		bySource[it.SourceItemID] = it
	}
	work, ok := bySource["call_working"]
	if !ok {
		t.Fatalf("missing call_working in active subagents: %+v", items)
	}
	if work.Title != "Codebase Researcher" || work.ActivityDetail != "Inspect layer 1 parity" {
		t.Fatalf("expected call_working rich title/detail preserved from canonical ActivitySummary, got %+v", work)
	}
	disp, ok := bySource["call_dispatched"]
	if !ok {
		t.Fatalf("missing call_dispatched in active subagents: %+v", items)
	}
	if disp.Title != "Mobile Fixer" || disp.ActivityDetail != "Fix timeline cache" {
		t.Fatalf("expected call_dispatched rich title/detail preserved from canonical ActivitySummary, got %+v", disp)
	}
}

func TestResolveActiveSubagentsForParent_DispatchedTurnSettlementAndNoIdleGhosts(t *testing.T) {
	now := time.Now().UTC()
	parentID := "sess_parent_disp"

	makeDispatchedItem := func(id, turnID string, seq uint64, name, childID string) ActivityItem {
		return ActivityItem{
			ID:       id,
			TurnID:   turnID,
			Seq:      seq,
			Category: ActivityCategorySubagent,
			Title:    name,
			Status:   "done",
			Active:   false,
			Collab: &SubagentCollab{
				Kind:           CollabKindAssignment,
				ChildSessionID: childID,
				Role:           name,
				DisplayName:    name,
				Phase:          "dispatched",
				Summary:        "Running background task",
			},
		}
	}

	// 1. Active Turn 1 while parent is running -> dispatched item IS active.
	runningTurn1 := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionRunning, UpdatedAt: now},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				SessionID: parentID,
				Messages: []TimelineMessage{
					{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "Do work"},
				},
				ActivitySummary: &ActivitySummary{
					SubagentCount: 1,
					TotalCount:    1,
					Items:         []ActivityItem{makeDispatchedItem("disp-1", "turn-1", 2, "Turn 1 Worker", "")},
				},
			},
		},
	}
	if got := ResolveActiveSubagentsForParent(runningTurn1, parentID); len(got) != 1 || got[0].SourceItemID != "disp-1" {
		t.Fatalf("expected dispatched item active during running turn-1, got %+v", got)
	}

	// 2. Idle parent -> NEVER produces ghost active badges for dispatched item.
	idleSnap := runningTurn1
	idleSnap.Sessions = map[string]protocol.Session{
		parentID: {ID: parentID, Status: protocol.SessionIdle, UpdatedAt: now},
	}
	if got := ResolveActiveSubagentsForParent(idleSnap, parentID); len(got) != 0 {
		t.Fatalf("idle parent must not show ghost dispatched subagent, got %+v", got)
	}

	// 3. Turn 1 explicitly marked Completed while parent is running -> dispatched item settles.
	completedTurn1 := runningTurn1
	completedTL := *runningTurn1.Timelines[parentID]
	completedTL.Turns = map[string]TurnSummary{
		"turn-1": {TurnID: "turn-1", Completed: true},
	}
	completedTurn1.Timelines = map[string]*SessionTimeline{parentID: &completedTL}
	if got := ResolveActiveSubagentsForParent(completedTurn1, parentID); len(got) != 0 {
		t.Fatalf("completed turn-1 must settle dispatched subagent, got %+v", got)
	}

	// 4. Turn 2 starts while Turn 1 Completed flag was NOT set yet (sequenced):
	//    Turn 1 dispatched subagent must NOT be resurrected; Turn 2 dispatched subagent IS active.
	turn2SeqSnap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionRunning, UpdatedAt: now},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				SessionID: parentID,
				Messages: []TimelineMessage{
					{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "First"},
					{ID: "a1", Seq: 3, TurnID: "turn-1", Role: protocol.RoleAssistant, Content: "Done first"},
					{ID: "u2", Seq: 10, TurnID: "turn-2", Role: protocol.RoleUser, Content: "Second"},
				},
				WorkLog: []protocol.WorkLogPayload{
					// Legacy unsequenced worklog from turn-1 must not confuse latestTurnID.
					{EntryID: "wl-legacy", TurnID: "turn-1", Seq: 0, Kind: "tool", Title: "Legacy", Status: "done"},
				},
				ActivitySummary: &ActivitySummary{
					SubagentCount: 2,
					TotalCount:    2,
					Items: []ActivityItem{
						makeDispatchedItem("disp-1", "turn-1", 2, "Turn 1 Worker", ""),
						makeDispatchedItem("disp-2", "turn-2", 11, "Turn 2 Worker", ""),
					},
				},
			},
		},
	}
	gotTurn2 := ResolveActiveSubagentsForParent(turn2SeqSnap, parentID)
	if len(gotTurn2) != 1 || gotTurn2[0].SourceItemID != "disp-2" {
		t.Fatalf("expected only turn-2 dispatched worker active (turn-1 must not resurrect), got %+v", gotTurn2)
	}

	// 5. Turn 2 starts with Seq == 0 everywhere (tail-order fallback) and no Turn 2 tool calls yet:
	//    Turn 1 dispatched subagent must still NOT be resurrected.
	turn2UnseqSnap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionRunning, UpdatedAt: now},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				SessionID: parentID,
				Messages: []TimelineMessage{
					{ID: "u1", Seq: 0, TurnID: "turn-1", Role: protocol.RoleUser, Content: "First"},
					{ID: "a1", Seq: 0, TurnID: "turn-1", Role: protocol.RoleAssistant, Content: "Done first"},
					{ID: "u2", Seq: 0, TurnID: "turn-2", Role: protocol.RoleUser, Content: "Second"},
				},
				ActivitySummary: &ActivitySummary{
					SubagentCount: 1,
					TotalCount:    1,
					Items:         []ActivityItem{makeDispatchedItem("disp-1", "turn-1", 0, "Turn 1 Worker", "")},
				},
			},
		},
	}
	if got := ResolveActiveSubagentsForParent(turn2UnseqSnap, parentID); len(got) != 0 {
		t.Fatalf("unsequenced turn-2 must settle turn-1 dispatched worker, got %+v", got)
	}

	// 6. Settled child session takes precedence over dispatched timeline item even while parent runs.
	settledChildSnap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID:         {ID: parentID, Status: protocol.SessionRunning, UpdatedAt: now},
			"sess_child_fin": {ID: "sess_child_fin", ParentSessionID: parentID, Status: protocol.SessionIdle, Ephemeral: true, UpdatedAt: now},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				SessionID: parentID,
				Messages:  []TimelineMessage{{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "Go"}},
				ActivitySummary: &ActivitySummary{
					SubagentCount: 1,
					TotalCount:    1,
					Items:         []ActivityItem{makeDispatchedItem("disp-child", "turn-1", 2, "Finished Child", "sess_child_fin")},
				},
			},
		},
	}
	if got := ResolveActiveSubagentsForParent(settledChildSnap, parentID); len(got) != 0 {
		t.Fatalf("settled child session must override dispatched timeline entry, got %+v", got)
	}

	// 7. Unkeyed (blank TurnID) dispatched subagent from Turn 1 (Seq=2) must NOT resurrect
	//    on Turn 2 (minSeq=10) or after Turn 1 completes (maxSeq=3), whereas an unkeyed
	//    dispatched subagent emitted during Turn 2 (Seq=11 >= 10) stays active.
	unkeyedTurn2Snap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionRunning, UpdatedAt: now},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				SessionID: parentID,
				Messages: []TimelineMessage{
					{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "First"},
					{ID: "a1", Seq: 3, TurnID: "turn-1", Role: protocol.RoleAssistant, Content: "Done"},
					{ID: "u2", Seq: 10, TurnID: "turn-2", Role: protocol.RoleUser, Content: "Second"},
				},
				Turns: map[string]TurnSummary{
					"turn-1": {Completed: true},
				},
				ActivitySummary: &ActivitySummary{
					SubagentCount: 2,
					TotalCount:    2,
					Items: []ActivityItem{
						makeDispatchedItem("disp-unkeyed-t1", "", 2, "Stale Unkeyed T1", ""),
						makeDispatchedItem("disp-unkeyed-t2", "", 11, "Live Unkeyed T2", ""),
					},
				},
			},
		},
	}
	gotUnkeyedTurn2 := ResolveActiveSubagentsForParent(unkeyedTurn2Snap, parentID)
	if len(gotUnkeyedTurn2) != 1 || gotUnkeyedTurn2[0].SourceItemID != "disp-unkeyed-t2" {
		t.Fatalf("expected only seq=11 unkeyed dispatched worker active in turn-2, got %+v", gotUnkeyedTurn2)
	}

	unkeyedCompletedTurn1Snap := StateSnapshot{
		Sessions: map[string]protocol.Session{
			parentID: {ID: parentID, Status: protocol.SessionRunning, UpdatedAt: now},
		},
		Timelines: map[string]*SessionTimeline{
			parentID: {
				SessionID: parentID,
				Messages: []TimelineMessage{
					{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "First"},
					{ID: "a1", Seq: 3, TurnID: "turn-1", Role: protocol.RoleAssistant, Content: "Done"},
				},
				Turns: map[string]TurnSummary{
					"turn-1": {Completed: true},
				},
				ActivitySummary: &ActivitySummary{
					SubagentCount: 1,
					TotalCount:    1,
					Items: []ActivityItem{
						makeDispatchedItem("disp-unkeyed-t1", "", 2, "Stale Unkeyed T1", ""),
					},
				},
			},
		},
	}
	if got := ResolveActiveSubagentsForParent(unkeyedCompletedTurn1Snap, parentID); len(got) != 0 {
		t.Fatalf("unkeyed dispatched worker within completed turn-1 (seq<=maxSeq) must settle, got %+v", got)
	}
}
