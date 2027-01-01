package client

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return raw
}

func makeDispatchedActivityItem(id, turnID string, seq uint64, name string) ActivityItem {
	return ActivityItem{
		ID:       id,
		TurnID:   turnID,
		Seq:      seq,
		Category: ActivityCategorySubagent,
		Title:    name,
		Status:   "done",
		Active:   false,
		Collab: &SubagentCollab{
			Kind:        CollabKindAssignment,
			Role:        name,
			DisplayName: name,
			Phase:       "dispatched",
			Summary:     "Running background task",
		},
	}
}

func TestProjectionBackgroundUpdatedPreservesUpdatedAtAndLastSeq(t *testing.T) {
	ps := newProjectionStore()
	const sid = "sess_bg_proj"
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       5,
		SessionID: sid,
		Timestamp: t0,
		Type:      protocol.EventSessionCreated,
		Payload: mustJSON(t, protocol.Session{
			ID:        sid,
			HostID:    "local",
			ProjectID: "proj-1",
			Title:     "Parent",
			Harness:   protocol.HarnessAntigravity,
			Status:    protocol.SessionIdle,
			CreatedAt: t0,
			UpdatedAt: t0,
			LastSeq:   5,
		}),
	})

	revBefore := ps.sessionRev[sid]

	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       0,
		SessionID: sid,
		Timestamp: t0.Add(45 * time.Second),
		Type:      protocol.EventSessionBackgroundUpdated,
		Payload: mustJSON(t, protocol.SessionBackgroundPayload{
			BackgroundSubagents: 2,
			BackgroundTools:     1,
		}),
	})

	got := ps.sessions[sid]
	if got.BackgroundSubagents != 2 || got.BackgroundTools != 1 {
		t.Fatalf("bg counters = (%d, %d), want (2, 1)", got.BackgroundSubagents, got.BackgroundTools)
	}
	if ps.sessionRev[sid] != revBefore+1 {
		t.Fatalf("sessionRev = %d, want %d", ps.sessionRev[sid], revBefore+1)
	}
	if !got.UpdatedAt.Equal(t0) {
		t.Fatalf("UpdatedAt = %v, want unchanged %v", got.UpdatedAt, t0)
	}
	if got.LastSeq != 5 {
		t.Fatalf("LastSeq = %d, want unchanged 5", got.LastSeq)
	}

	// Identical ephemeral update must not bump sessionRev.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       0,
		SessionID: sid,
		Timestamp: t0.Add(50 * time.Second),
		Type:      protocol.EventSessionBackgroundUpdated,
		Payload: mustJSON(t, protocol.SessionBackgroundPayload{
			BackgroundSubagents: 2,
			BackgroundTools:     1,
		}),
	})
	if ps.sessionRev[sid] != revBefore+1 {
		t.Fatalf("duplicate background update bumped sessionRev: got %d, want %d", ps.sessionRev[sid], revBefore+1)
	}

	// Clearing via negative values clamps cleanly to 0 and bumps sessionRev.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       0,
		SessionID: sid,
		Timestamp: t0.Add(60 * time.Second),
		Type:      protocol.EventSessionBackgroundUpdated,
		Payload: mustJSON(t, protocol.SessionBackgroundPayload{
			BackgroundSubagents: -2,
			BackgroundTools:     -1,
		}),
	})
	got = ps.sessions[sid]
	if got.BackgroundSubagents != 0 || got.BackgroundTools != 0 {
		t.Fatalf("clamped bg counters = (%d, %d), want (0, 0)", got.BackgroundSubagents, got.BackgroundTools)
	}
	if ps.sessionRev[sid] != revBefore+2 {
		t.Fatalf("sessionRev after clear = %d, want %d", ps.sessionRev[sid], revBefore+2)
	}
	if !got.UpdatedAt.Equal(t0) || got.LastSeq != 5 {
		t.Fatalf("UpdatedAt/LastSeq drifted after clear: updated=%v lastSeq=%d", got.UpdatedAt, got.LastSeq)
	}
}

func TestProjectionSessionUpdatedPreservesLiveBackgroundCountsAndClearsOnStopped(t *testing.T) {
	ps := newProjectionStore()
	const sid = "sess_bg_merge"
	t0 := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       1,
		SessionID: sid,
		Timestamp: t0,
		Type:      protocol.EventSessionCreated,
		Payload: mustJSON(t, protocol.Session{
			ID:        sid,
			HostID:    "local",
			ProjectID: "proj-1",
			Title:     "Initial",
			Harness:   protocol.HarnessAntigravity,
			Status:    protocol.SessionIdle,
			CreatedAt: t0,
			UpdatedAt: t0,
			LastSeq:   1,
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       0,
		SessionID: sid,
		Timestamp: t0.Add(10 * time.Second),
		Type:      protocol.EventSessionBackgroundUpdated,
		Payload: mustJSON(t, protocol.SessionBackgroundPayload{
			BackgroundSubagents: 2,
			BackgroundTools:     1,
		}),
	})

	// Store-backed EventSessionUpdated with ProjectID != "" and zero background counts preserves live counts.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       2,
		SessionID: sid,
		Timestamp: t0.Add(15 * time.Second),
		Type:      protocol.EventSessionUpdated,
		Payload: mustJSON(t, protocol.Session{
			ID:                  sid,
			ProjectID:           "proj-1",
			Title:               "Renamed",
			Status:              protocol.SessionIdle,
			BackgroundSubagents: 0,
			BackgroundTools:     0,
		}),
	})
	got := ps.sessions[sid]
	if got.Title != "Renamed" || got.LastSeq != 2 {
		t.Fatalf("unexpected merged session metadata: %+v", got)
	}
	if got.BackgroundSubagents != 2 || got.BackgroundTools != 1 {
		t.Fatalf("store-backed EventSessionUpdated clobbered live bg counters: got (%d, %d), want (2, 1)", got.BackgroundSubagents, got.BackgroundTools)
	}

	// Non-stopped EventSessionUpdated with non-zero counts updates them.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       3,
		SessionID: sid,
		Timestamp: t0.Add(20 * time.Second),
		Type:      protocol.EventSessionUpdated,
		Payload: mustJSON(t, protocol.Session{
			ID:                  sid,
			ProjectID:           "proj-1",
			Status:              protocol.SessionIdle,
			BackgroundSubagents: 3,
			BackgroundTools:     2,
		}),
	})
	got = ps.sessions[sid]
	if got.BackgroundSubagents != 3 || got.BackgroundTools != 2 {
		t.Fatalf("non-zero EventSessionUpdated bg counters = (%d, %d), want (3, 2)", got.BackgroundSubagents, got.BackgroundTools)
	}

	// SessionStopped clears both counters even if incoming carries stale non-zero values.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       4,
		SessionID: sid,
		Timestamp: t0.Add(25 * time.Second),
		Type:      protocol.EventSessionUpdated,
		Payload: mustJSON(t, protocol.Session{
			ID:                  sid,
			ProjectID:           "proj-1",
			Status:              protocol.SessionStopped,
			BackgroundSubagents: 3,
			BackgroundTools:     2,
		}),
	})
	got = ps.sessions[sid]
	if got.Status != protocol.SessionStopped {
		t.Fatalf("status = %q, want %q", got.Status, protocol.SessionStopped)
	}
	if got.BackgroundSubagents != 0 || got.BackgroundTools != 0 {
		t.Fatalf("SessionStopped left bg counters (%d, %d), want (0, 0)", got.BackgroundSubagents, got.BackgroundTools)
	}
}

func TestResolveAndRollupActiveSubagents_BackgroundWaiting(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const parentID = "sess_parent_bg"

	t.Run("idle_parent_returns_matching_dispatched_items", func(t *testing.T) {
		snap := StateSnapshot{
			Sessions: map[string]protocol.Session{
				parentID: {
					ID:                  parentID,
					Status:              protocol.SessionIdle,
					BackgroundSubagents: 2,
					UpdatedAt:           now,
				},
			},
			Timelines: map[string]*SessionTimeline{
				parentID: {
					SessionID: parentID,
					ActivitySummary: &ActivitySummary{
						SubagentCount: 2,
						TotalCount:    2,
						Items: []ActivityItem{
							makeDispatchedActivityItem("disp-1", "turn-1", 2, "Worker 1"),
							makeDispatchedActivityItem("disp-2", "turn-1", 3, "Worker 2"),
						},
					},
				},
			},
		}

		items := ResolveActiveSubagentsForParent(snap, parentID)
		if len(items) != 2 {
			t.Fatalf("got %d active subagents, want 2: %+v", len(items), items)
		}
		seen := make(map[string]bool, len(items))
		for _, it := range items {
			if !it.BackgroundWaiting {
				t.Fatalf("expected BackgroundWaiting=true on %+v", it)
			}
			seen[it.SourceItemID] = true
		}
		if !seen["disp-1"] || !seen["disp-2"] {
			t.Fatalf("expected disp-1 and disp-2, got %+v", items)
		}

		rollup := RollupParentActiveSubagents(BuildActiveSubagentsByParent(snap), parentID)
		if rollup.Count != 2 || rollup.BackgroundCount != 2 || rollup.WaitingApproval {
			t.Fatalf("unexpected rollup: %+v", rollup)
		}
	})

	t.Run("caps_to_background_subagents_most_recent", func(t *testing.T) {
		snap := StateSnapshot{
			Sessions: map[string]protocol.Session{
				parentID: {
					ID:                  parentID,
					Status:              protocol.SessionIdle,
					BackgroundSubagents: 1,
					UpdatedAt:           now,
				},
			},
			Timelines: map[string]*SessionTimeline{
				parentID: {
					SessionID: parentID,
					ActivitySummary: &ActivitySummary{
						SubagentCount: 3,
						TotalCount:    3,
						Items: []ActivityItem{
							makeDispatchedActivityItem("disp-1", "turn-1", 2, "Worker 1"),
							makeDispatchedActivityItem("disp-2", "turn-1", 3, "Worker 2"),
							makeDispatchedActivityItem("disp-3", "turn-1", 4, "Worker 3"),
						},
					},
				},
			},
		}

		items := ResolveActiveSubagentsForParent(snap, parentID)
		if len(items) != 1 || items[0].SourceItemID != "disp-3" || !items[0].BackgroundWaiting {
			t.Fatalf("expected only most-recent disp-3 with BackgroundWaiting=true, got %+v", items)
		}
		rollup := RollupParentActiveSubagents(BuildActiveSubagentsByParent(snap), parentID)
		if rollup.Count != 1 || rollup.BackgroundCount != 1 {
			t.Fatalf("unexpected rollup: %+v", rollup)
		}
	})

	t.Run("latest_turn_scoping_ignores_earlier_turn", func(t *testing.T) {
		snap := StateSnapshot{
			Sessions: map[string]protocol.Session{
				parentID: {
					ID:                  parentID,
					Status:              protocol.SessionIdle,
					BackgroundSubagents: 2,
					UpdatedAt:           now,
				},
			},
			Timelines: map[string]*SessionTimeline{
				parentID: {
					SessionID: parentID,
					Messages: []TimelineMessage{
						{ID: "u1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "First"},
						{ID: "u2", Seq: 10, TurnID: "turn-2", Role: protocol.RoleUser, Content: "Second"},
					},
					ActivitySummary: &ActivitySummary{
						SubagentCount: 2,
						TotalCount:    2,
						Items: []ActivityItem{
							makeDispatchedActivityItem("disp-old", "turn-1", 2, "Stale Turn 1"),
							makeDispatchedActivityItem("disp-new", "turn-2", 11, "Live Turn 2"),
						},
					},
				},
			},
		}

		items := ResolveActiveSubagentsForParent(snap, parentID)
		if len(items) != 1 || items[0].SourceItemID != "disp-new" || !items[0].BackgroundWaiting {
			t.Fatalf("expected only turn-2 disp-new, got %+v", items)
		}
		rollup := RollupParentActiveSubagents(BuildActiveSubagentsByParent(snap), parentID)
		if rollup.Count != 1 || rollup.BackgroundCount != 1 {
			t.Fatalf("unexpected rollup: %+v", rollup)
		}
	})

	t.Run("zero_background_subagents_returns_none", func(t *testing.T) {
		snap := StateSnapshot{
			Sessions: map[string]protocol.Session{
				parentID: {
					ID:                  parentID,
					Status:              protocol.SessionIdle,
					BackgroundSubagents: 0,
					UpdatedAt:           now,
				},
			},
			Timelines: map[string]*SessionTimeline{
				parentID: {
					SessionID: parentID,
					ActivitySummary: &ActivitySummary{
						SubagentCount: 2,
						TotalCount:    2,
						Items: []ActivityItem{
							makeDispatchedActivityItem("disp-1", "turn-1", 2, "Worker 1"),
							makeDispatchedActivityItem("disp-2", "turn-1", 3, "Worker 2"),
						},
					},
				},
			},
		}

		if items := ResolveActiveSubagentsForParent(snap, parentID); len(items) != 0 {
			t.Fatalf("expected 0 dispatched items when BackgroundSubagents==0, got %+v", items)
		}
		if rollup := RollupParentActiveSubagents(BuildActiveSubagentsByParent(snap), parentID); rollup.Count != 0 || rollup.BackgroundCount != 0 {
			t.Fatalf("expected zero rollup, got %+v", rollup)
		}
	})

	t.Run("terminal_or_archived_parent_returns_none", func(t *testing.T) {
		cases := []struct {
			name     string
			status   protocol.SessionStatus
			archived bool
		}{
			{name: "stopped", status: protocol.SessionStopped},
			{name: "error", status: protocol.SessionError},
			{name: "archived", status: protocol.SessionIdle, archived: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				snap := StateSnapshot{
					Sessions: map[string]protocol.Session{
						parentID: {
							ID:                  parentID,
							Status:              tc.status,
							Archived:            tc.archived,
							BackgroundSubagents: 2,
							UpdatedAt:           now,
						},
					},
					Timelines: map[string]*SessionTimeline{
						parentID: {
							SessionID: parentID,
							ActivitySummary: &ActivitySummary{
								SubagentCount: 2,
								TotalCount:    2,
								Items: []ActivityItem{
									makeDispatchedActivityItem("disp-1", "turn-1", 2, "Worker 1"),
									makeDispatchedActivityItem("disp-2", "turn-1", 3, "Worker 2"),
								},
							},
						},
					},
				}

				if items := ResolveActiveSubagentsForParent(snap, parentID); len(items) != 0 {
					t.Fatalf("%s: expected 0 dispatched items, got %+v", tc.name, items)
				}
				if rollup := RollupParentActiveSubagents(BuildActiveSubagentsByParent(snap), parentID); rollup.Count != 0 || rollup.BackgroundCount != 0 {
					t.Fatalf("%s: expected zero rollup, got %+v", tc.name, rollup)
				}
			})
		}
	})
}

func TestStructuredBackgroundActivities_MultiTurnLiveStatusAndLiveActivity(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	startedMs := now.Add(-11*time.Minute - 3*time.Second).UnixMilli()
	const sid = "sess_struct_bg"

	t.Run("exact_multi_turn_subagent_match_and_tool_map", func(t *testing.T) {
		sess := protocol.Session{
			ID:                  sid,
			Status:              protocol.SessionIdle,
			BackgroundSubagents: 1,
			BackgroundTools:     1,
			BackgroundActivities: []protocol.BackgroundActivity{
				{
					ID:           "conv-old",
					Kind:         protocol.BackgroundActivitySubagent,
					Title:        "Researcher",
					SourceToolID: "disp-old",
					StartedAtMs:  startedMs,
				},
				{
					ID:           "cmd-1",
					Kind:         protocol.BackgroundActivityCommand,
					Title:        "./scripts/publish-desktop-update.sh",
					SourceToolID: "cmd-1",
					StartedAtMs:  startedMs + 5000,
				},
			},
			UpdatedAt: now,
		}
		items := []ActivityItem{
			makeDispatchedActivityItem("disp-old", "turn-1", 2, "Old Still Running"),
			makeDispatchedActivityItem("disp-new", "turn-2", 11, "Settled Later"),
		}
		ids := ResolveBackgroundWaitingDispatchedIDs(sess, items)
		if !ids["disp-old"] || ids["disp-new"] {
			t.Fatalf("expected exact match on disp-old only, got %+v", ids)
		}
		toolMap := ResolveActiveBackgroundToolMap(sess)
		if _, ok := toolMap["cmd-1"]; !ok {
			t.Fatalf("expected cmd-1 in active background tool map, got %+v", toolMap)
		}
		matched := ResolveBackgroundWaitingActivities(sess, items)
		if matched["disp-old"].StartedAtMs != startedMs {
			t.Fatalf("expected startedMs=%d, got %+v", startedMs, matched)
		}
	})

	t.Run("bottom_live_status_waiting_background_command", func(t *testing.T) {
		sess := protocol.Session{
			ID:              sid,
			Status:          protocol.SessionIdle,
			BackgroundTools: 1,
			BackgroundActivities: []protocol.BackgroundActivity{
				{
					ID:           "cmd-1",
					Kind:         protocol.BackgroundActivityCommand,
					Title:        "./scripts/publish-desktop-update.sh",
					SourceToolID: "cmd-1",
					StartedAtMs:  startedMs,
				},
			},
		}
		st := ResolveTimelineLiveStatusFromSnapshot(sess, nil, "", false, false, false)
		if !st.Active || st.Phase != TimelineLivePhaseWaitingBackground {
			t.Fatalf("expected active waiting_background live status, got %+v", st)
		}
		if st.BackgroundKind != protocol.BackgroundActivityCommand || st.StartedAtMs != startedMs || st.ActiveCount != 1 {
			t.Fatalf("unexpected waiting_background fields: %+v", st)
		}
	})

	t.Run("live_activity_includes_pure_background_tools_and_bg_only_subagents", func(t *testing.T) {
		toolOnlySnap := StateSnapshot{
			Sessions: map[string]protocol.Session{
				sid: {
					ID:              sid,
					Title:           "commit并push",
					Status:          protocol.SessionIdle,
					BackgroundTools: 1,
					BackgroundActivities: []protocol.BackgroundActivity{
						{
							ID:           "cmd-1",
							Kind:         protocol.BackgroundActivityCommand,
							Title:        "publish",
							SourceToolID: "cmd-1",
							StartedAtMs:  startedMs,
						},
					},
					UpdatedAt: now,
				},
			},
		}
		live := ComputeLiveActivityState(toolOnlySnap)
		if !live.Active || live.Status != LiveStatusWaitingBackground || live.PrimaryPhase != LivePhaseWaitingBackground {
			t.Fatalf("expected active waiting_background LiveActivity, got %+v", live)
		}
		if live.BackgroundCount != 1 || live.ActiveCount != 1 || live.BackgroundStartedAtMs != startedMs {
			t.Fatalf("unexpected LiveActivity background counts: %+v", live)
		}

		subOnlySnap := StateSnapshot{
			Sessions: map[string]protocol.Session{
				sid: {
					ID:                  sid,
					Title:               "connection ui",
					Status:              protocol.SessionIdle,
					BackgroundSubagents: 1,
					BackgroundActivities: []protocol.BackgroundActivity{
						{
							ID:           "conv-1",
							Kind:         protocol.BackgroundActivitySubagent,
							Title:        "Researcher",
							SourceToolID: "disp-1",
							StartedAtMs:  startedMs,
						},
					},
					UpdatedAt: now,
				},
			},
			Timelines: map[string]*SessionTimeline{
				sid: {
					SessionID: sid,
					ActivitySummary: &ActivitySummary{
						SubagentCount: 1,
						TotalCount:    1,
						Items:         []ActivityItem{makeDispatchedActivityItem("disp-1", "turn-1", 2, "Researcher")},
					},
				},
			},
		}
		liveSub := ComputeLiveActivityState(subOnlySnap)
		if !liveSub.Active || liveSub.Status != LiveStatusWaitingBackground || liveSub.BackgroundCount != 1 || liveSub.RunningSessionCount != 0 {
			t.Fatalf("expected bg-only subagent LiveActivity waiting_background, got %+v", liveSub)
		}
	})
}
