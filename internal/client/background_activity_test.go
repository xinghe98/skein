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
