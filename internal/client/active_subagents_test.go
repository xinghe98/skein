package client

import (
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
