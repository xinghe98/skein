package client

import (
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestResolveSessionTrailingKindPriorityMatrix(t *testing.T) {
	cases := []struct {
		name                  string
		status                protocol.SessionStatus
		isRunning             bool
		hasPendingApproval    bool
		isQuestionApproval    bool
		subagentNeedsApproval bool
		activeSubagentCount   int
		unread                bool
		archived              bool
		want                  SidebarTrailingKind
	}{
		{
			name:               "archived hides all trailing indicators",
			status:             protocol.SessionWaitingApproval,
			hasPendingApproval: true,
			unread:             true,
			archived:           true,
			want:               SidebarTrailingNone,
		},
		{
			name:               "question approval beats unread and running",
			status:             protocol.SessionWaitingApproval,
			hasPendingApproval: true,
			isQuestionApproval: true,
			unread:             true,
			want:               SidebarTrailingApprovalQuestion,
		},
		{
			name:               "command approval maps to circular approval icon",
			status:             protocol.SessionWaitingApproval,
			hasPendingApproval: true,
			isQuestionApproval: false,
			unread:             false,
			want:               SidebarTrailingApproval,
		},
		{
			name:                  "subagent waiting approval rolls up to circular approval icon",
			status:                protocol.SessionIdle,
			subagentNeedsApproval: true,
			activeSubagentCount:   1,
			want:                  SidebarTrailingApproval,
		},
		{
			name:   "error session maps to error",
			status: protocol.SessionError,
			unread: true,
			want:   SidebarTrailingError,
		},
		{
			name:      "running session maps to working",
			status:    protocol.SessionRunning,
			isRunning: true,
			unread:    true,
			want:      SidebarTrailingWorking,
		},
		{
			name:                "active subagent on idle session maps to subagent_working",
			status:              protocol.SessionIdle,
			activeSubagentCount: 2,
			unread:              false,
			want:                SidebarTrailingSubagentWorking,
		},
		{
			name:   "stopped session maps to sleeping",
			status: protocol.SessionStopped,
			unread: true,
			want:   SidebarTrailingSleeping,
		},
		{
			name:   "idle unread session keeps circular checkmark",
			status: protocol.SessionIdle,
			unread: true,
			want:   SidebarTrailingUnreadDone,
		},
		{
			name:   "idle read session shows elapsed time since completion",
			status: protocol.SessionIdle,
			unread: false,
			want:   SidebarTrailingCompletedAge,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveSessionTrailingKind(
				tc.status,
				tc.isRunning,
				tc.hasPendingApproval,
				tc.isQuestionApproval,
				tc.subagentNeedsApproval,
				tc.activeSubagentCount,
				tc.unread,
				tc.archived,
			)
			if got != tc.want {
				t.Fatalf("ResolveSessionTrailingKind() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEffectiveSessionCompletedAtAndRelativeAgeBuckets(t *testing.T) {
	now := time.Date(2026, 12, 19, 15, 30, 0, 0, time.UTC)
	created := now.Add(-3 * time.Hour)
	updated := now.Add(-5 * time.Minute)
	completed := now.Add(-2 * time.Hour)

	if got := EffectiveSessionCompletedAt(&completed, updated, created); !got.Equal(completed) {
		t.Fatalf("expected LastCompletedAt (%v), got %v", completed, got)
	}
	if got := EffectiveSessionCompletedAt(nil, updated, created); !got.Equal(updated) {
		t.Fatalf("expected UpdatedAt fallback (%v), got %v", updated, got)
	}
	if got := EffectiveSessionCompletedAt(nil, time.Time{}, created); !got.Equal(created) {
		t.Fatalf("expected CreatedAt fallback (%v), got %v", created, got)
	}
	if got := EffectiveSessionCompletedAt(nil, time.Time{}, time.Time{}); !got.IsZero() {
		t.Fatalf("expected zero time when all inputs empty, got %v", got)
	}

	bucketCases := []struct {
		name      string
		ts        time.Time
		wantUnit  RelativeAgeUnit
		wantCount int
	}{
		{name: "zero timestamp", ts: time.Time{}, wantUnit: RelativeAgeNone, wantCount: 0},
		{name: "remote clock skew in future", ts: now.Add(3 * time.Second), wantUnit: RelativeAgeJustNow, wantCount: 0},
		{name: "exact now", ts: now, wantUnit: RelativeAgeJustNow, wantCount: 0},
		{name: "sub-second", ts: now.Add(-900 * time.Millisecond), wantUnit: RelativeAgeJustNow, wantCount: 0},
		{name: "1 second", ts: now.Add(-1 * time.Second), wantUnit: RelativeAgeSeconds, wantCount: 1},
		{name: "5 seconds", ts: now.Add(-5 * time.Second), wantUnit: RelativeAgeSeconds, wantCount: 5},
		{name: "59 seconds", ts: now.Add(-59 * time.Second), wantUnit: RelativeAgeSeconds, wantCount: 59},
		{name: "1 minute", ts: now.Add(-60 * time.Second), wantUnit: RelativeAgeMinutes, wantCount: 1},
		{name: "59 minutes", ts: now.Add(-59 * time.Minute), wantUnit: RelativeAgeMinutes, wantCount: 59},
		{name: "1 hour", ts: now.Add(-60 * time.Minute), wantUnit: RelativeAgeHours, wantCount: 1},
		{name: "5 hours", ts: now.Add(-5 * time.Hour), wantUnit: RelativeAgeHours, wantCount: 5},
		{name: "23 hours", ts: now.Add(-23 * time.Hour), wantUnit: RelativeAgeHours, wantCount: 23},
		{name: "1 day", ts: now.Add(-24 * time.Hour), wantUnit: RelativeAgeDays, wantCount: 1},
		{name: "5 days", ts: now.Add(-5 * 24 * time.Hour), wantUnit: RelativeAgeDays, wantCount: 5},
	}

	for _, tc := range bucketCases {
		t.Run(tc.name, func(t *testing.T) {
			u, c := ComputeRelativeAgeBucket(tc.ts, now)
			if u != tc.wantUnit || c != tc.wantCount {
				t.Fatalf("ComputeRelativeAgeBucket(%v) = (%q, %d), want (%q, %d)", tc.ts, u, c, tc.wantUnit, tc.wantCount)
			}
		})
	}
}

func TestProjectionUpdatesAndPreservesLastCompletedAt(t *testing.T) {
	ps := newProjectionStore()
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	tDone := base.Add(2 * time.Minute)
	tRename := base.Add(10 * time.Minute)

	ps.upsertAuthoritativeSession(protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		HostID:    "host-1",
		Title:     "Before",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: base,
		UpdatedAt: base,
	}, false)

	// Turn completed stamps LastCompletedAt.
	evDone, err := protocol.NewEventEnvelope(2, 2, "sess-1", "turn-1", tDone, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope: %v", err)
	}
	ps.applyEvent("host-1", *evDone)

	snap1 := ps.snapshot(nil)
	got1 := snap1.Sessions["sess-1"]
	if got1.LastCompletedAt == nil || !got1.LastCompletedAt.Equal(tDone) {
		t.Fatalf("after turn.completed LastCompletedAt = %v, want %v", got1.LastCompletedAt, tDone)
	}

	// Session rename update without LastCompletedAt preserves prior LastCompletedAt.
	evRename, err := protocol.NewEventEnvelope(3, 3, "sess-1", "", tRename, protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		HostID:    "host-1",
		Title:     "Renamed",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		Unread:    false,
		UpdatedAt: tRename,
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope rename: %v", err)
	}
	ps.applyEvent("host-1", *evRename)

	snap2 := ps.snapshot(nil)
	got2 := snap2.Sessions["sess-1"]
	if got2.Title != "Renamed" || got2.Unread {
		t.Fatalf("unexpected renamed session state: %+v", got2)
	}
	if got2.LastCompletedAt == nil || !got2.LastCompletedAt.Equal(tDone) {
		t.Fatalf("rename clobbered LastCompletedAt: got %v, want %v", got2.LastCompletedAt, tDone)
	}

	// Error turn.completed must not overwrite LastCompletedAt.
	evErr, err := protocol.NewEventEnvelope(4, 4, "sess-1", "turn-err", tRename.Add(time.Minute), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-err",
		StopReason: "error",
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope err: %v", err)
	}
	ps.applyEvent("host-1", *evErr)

	snap3 := ps.snapshot(nil)
	got3 := snap3.Sessions["sess-1"]
	if got3.LastCompletedAt == nil || !got3.LastCompletedAt.Equal(tDone) {
		t.Fatalf("error turn.completed clobbered LastCompletedAt: got %v, want %v", got3.LastCompletedAt, tDone)
	}
}
