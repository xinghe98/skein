package client

import (
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSidebarGroupDefaultsNormalizationAndCycle(t *testing.T) {
	if got := NormalizeSidebarGroupMode(""); got != SidebarGroupProjects {
		t.Fatalf("default mode = %q, want projects", got)
	}
	if got := NormalizeSidebarGroupMode("unknown"); got != SidebarGroupProjects {
		t.Fatalf("unknown mode = %q, want projects", got)
	}
	if got := NormalizeSidebarSortOrder(""); got != SidebarSortUpdated {
		t.Fatalf("default sort = %q, want updated", got)
	}
	if got := NormalizeSidebarSortOrder("invalid"); got != SidebarSortUpdated {
		t.Fatalf("invalid sort = %q, want updated", got)
	}

	// Verify cycle walks all 6 modes and wraps back to projects.
	cur := SidebarGroupProjects
	seen := make([]SidebarGroupMode, 0, 6)
	for i := 0; i < 6; i++ {
		seen = append(seen, cur)
		cur = NextSidebarGroupMode(string(cur))
	}
	if cur != SidebarGroupProjects {
		t.Fatalf("expected cycle to wrap back to projects, got %q (seen=%v)", cur, seen)
	}
	want := AllSidebarGroupModes()
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("cycle[%d] = %q, want %q", i, seen[i], want[i])
		}
	}
}

func TestGroupSessionsAllSixModesAndTwoSortOrders(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Hosts: []HostState{
			{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}},
			{Host: protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportSSH}},
		},
		Projects: []protocol.Project{
			{ID: "proj-a", HostID: "host-local", Name: "skein"},
			{ID: "proj-b", HostID: "host-dev", Name: "api-srv"},
			{ID: "proj-empty", HostID: "host-local", Name: "empty-repo"},
		},
		Sessions: map[string]protocol.Session{
			// Created earliest, updated latest!
			"s-appr": {
				ID: "s-appr", ProjectID: "proj-b", HostID: "host-dev",
				Title: "SSH keepalive", Harness: protocol.HarnessOMP,
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				CreatedAt: t0.Add(-3 * time.Hour), UpdatedAt: t0.Add(-1 * time.Minute),
			},
			"s-work": {
				ID: "s-work", ProjectID: "proj-a", HostID: "host-local",
				Title: "Sidebar polish", Harness: protocol.HarnessCodex,
				Status: protocol.SessionRunning,
				CreatedAt: t0.Add(-2 * time.Hour), UpdatedAt: t0.Add(-5 * time.Minute),
			},
			// Created latest, updated earliest!
			"s-idle": {
				ID: "s-idle", ProjectID: "proj-a", HostID: "host-local",
				Title: "ACP docs", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle,
				CreatedAt: t0.Add(-10 * time.Minute), UpdatedAt: t0.Add(-30 * time.Minute),
			},
		},
	}

	// 1. By Project (default): preserves empty project, sorts threads by UpdatedAt desc.
	projGroups := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(projGroups) != 3 {
		t.Fatalf("projects groups = %d, want 3: %+v", len(projGroups), projGroups)
	}
	if projGroups[0].ProjectID != "proj-a" || len(projGroups[0].SessionIDs) != 2 || projGroups[0].SessionIDs[0] != "s-work" {
		t.Fatalf("unexpected proj-a updated order: %+v", projGroups[0])
	}
	if projGroups[2].ProjectID != "proj-empty" || projGroups[2].TotalCount != 0 {
		t.Fatalf("expected empty project retained in projects view: %+v", projGroups[2])
	}

	// Sort by CreatedAt desc flips proj-a order (s-idle created newer than s-work).
	projCreated := GroupSessions(snap, SidebarGroupProjects, SidebarSortCreated, "")
	if projCreated[0].SessionIDs[0] != "s-idle" || projCreated[0].SessionIDs[1] != "s-work" {
		t.Fatalf("expected created_at desc [s-idle, s-work], got %v", projCreated[0].SessionIDs)
	}

	// 2. By Status: Needs You -> Working -> Settled.
	statusGroups := GroupSessions(snap, SidebarGroupStatus, SidebarSortUpdated, "")
	if len(statusGroups) != 3 ||
		statusGroups[0].Label != "needs_you" || statusGroups[0].SessionIDs[0] != "s-appr" ||
		statusGroups[1].Label != "working" || statusGroups[1].SessionIDs[0] != "s-work" ||
		statusGroups[2].Label != "settled" || statusGroups[2].SessionIDs[0] != "s-idle" {
		t.Fatalf("unexpected status groups: %+v", statusGroups)
	}

	// 3. By Host: local first, then devbox.
	hostGroups := GroupSessions(snap, SidebarGroupHost, SidebarSortUpdated, "")
	if len(hostGroups) != 2 || hostGroups[0].HostID != "host-local" || hostGroups[0].TotalCount != 2 || hostGroups[1].HostID != "host-dev" {
		t.Fatalf("unexpected host groups: %+v", hostGroups)
	}

	// 4. By Harness: canonical Codex -> OMP -> Antigravity order.
	harnessGroups := GroupSessions(snap, SidebarGroupHarness, SidebarSortUpdated, "")
	if len(harnessGroups) != 3 ||
		harnessGroups[0].Harness != protocol.HarnessCodex ||
		harnessGroups[1].Harness != protocol.HarnessOMP ||
		harnessGroups[2].Harness != protocol.HarnessAntigravity {
		t.Fatalf("unexpected harness groups: %+v", harnessGroups)
	}

	// 5. Recent (flat chronological): UpdatedAt desc vs CreatedAt desc.
	recentUpd := GroupSessions(snap, SidebarGroupRecent, SidebarSortUpdated, "")
	if len(recentUpd) != 1 || recentUpd[0].SessionIDs[0] != "s-appr" || recentUpd[0].SessionIDs[2] != "s-idle" {
		t.Fatalf("unexpected recent(updated): %+v", recentUpd)
	}
	recentCrt := GroupSessions(snap, SidebarGroupRecent, SidebarSortCreated, "")
	if len(recentCrt) != 1 || recentCrt[0].SessionIDs[0] != "s-idle" || recentCrt[0].SessionIDs[2] != "s-appr" {
		t.Fatalf("unexpected recent(created): %+v", recentCrt)
	}

	// 6. Query filters out empty projects cleanly.
	filtered := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "keepalive")
	if len(filtered) != 1 || filtered[0].ProjectID != "proj-b" || len(filtered[0].SessionIDs) != 1 {
		t.Fatalf("unexpected filtered project groups: %+v", filtered)
	}
}

func TestResolveSessionCardStatusDot(t *testing.T) {
	tests := []struct {
		name               string
		status             protocol.SessionStatus
		isRunning          bool
		hasPendingApproval bool
		unread             bool
		archived           bool
		want               SessionCardStatusDot
	}{
		{
			name:   "completed and read stays without dot",
			status: protocol.SessionIdle,
			want:   SessionCardDotNone,
		},
		{
			name:   "stopped and read stays without dot",
			status: protocol.SessionStopped,
			want:   SessionCardDotNone,
		},
		{
			name:   "completed unread shows completed_unread dot",
			status: protocol.SessionIdle,
			unread: true,
			want:   SessionCardDotCompletedUnread,
		},
		{
			name:   "sleeping but still unread shows completed_unread dot",
			status: protocol.SessionStopped,
			unread: true,
			want:   SessionCardDotCompletedUnread,
		},
		{
			name:      "running shows working dot",
			status:    protocol.SessionRunning,
			isRunning: true,
			want:      SessionCardDotWorking,
		},
		{
			name:      "streaming idle fallback shows working dot over unread",
			status:    protocol.SessionIdle,
			isRunning: true,
			unread:    true,
			want:      SessionCardDotWorking,
		},
		{
			name:               "waiting approval shows needs_input dot",
			status:             protocol.SessionWaitingApproval,
			hasPendingApproval: true,
			want:               SessionCardDotNeedsInput,
		},
		{
			name:               "pending approval overrides working and unread",
			status:             protocol.SessionRunning,
			isRunning:          true,
			hasPendingApproval: true,
			unread:             true,
			want:               SessionCardDotNeedsInput,
		},
		{
			name:   "error session does not show completed_unread dot",
			status: protocol.SessionError,
			unread: true,
			want:   SessionCardDotNone,
		},
		{
			name:               "archived session never shows status dot",
			status:             protocol.SessionWaitingApproval,
			isRunning:          true,
			hasPendingApproval: true,
			unread:             true,
			archived:           true,
			want:               SessionCardDotNone,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveSessionCardStatusDot(tc.status, tc.isRunning, tc.hasPendingApproval, tc.unread, tc.archived)
			if got != tc.want {
				t.Fatalf("ResolveSessionCardStatusDot(%q, running=%v, pending=%v, unread=%v, archived=%v) = %q, want %q",
					tc.status, tc.isRunning, tc.hasPendingApproval, tc.unread, tc.archived, got, tc.want)
			}
		})
	}
}

func TestGroupSessionsGuardsDuplicateProjectsAndSessionIDs(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Projects: []protocol.Project{
			{ID: "proj-dup", HostID: "host-1", Name: "Primary Project"},
			{ID: "proj-dup", HostID: "host-1", Name: "Duplicate Project Entry"},
			{ID: "proj-other", HostID: "host-1", Name: "Other Project"},
		},
		Sessions: map[string]protocol.Session{
			"s-1": {
				ID: "s-1", ProjectID: "proj-dup", HostID: "host-1",
				Title: "First copy", Harness: protocol.HarnessCodex,
				Status: protocol.SessionRunning, UpdatedAt: t0,
			},
			"s-1-alias": {
				ID: "s-1", ProjectID: "proj-dup", HostID: "host-1",
				Title: "Stale duplicate ID under distinct map key", Harness: protocol.HarnessCodex,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(-time.Minute),
			},
			"s-no-id": {
				ID: "", ProjectID: "proj-other", HostID: "host-1",
				Title: "Map-key fallback ID", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(-2 * time.Minute),
			},
		},
	}

	for _, mode := range AllSidebarGroupModes() {
		groups := GroupSessions(snap, mode, SidebarSortUpdated, "")
		seenGroupKeys := make(map[string]bool, len(groups))
		for _, g := range groups {
			if seenGroupKeys[g.Key] {
				t.Fatalf("mode %q emitted duplicate SidebarGroup.Key %q: %+v", mode, g.Key, groups)
			}
			seenGroupKeys[g.Key] = true

			seenSessionIDs := make(map[string]bool, len(g.SessionIDs))
			for _, sid := range g.SessionIDs {
				if sid == "" {
					t.Fatalf("mode %q group %q emitted empty session ID: %+v", mode, g.Key, g)
				}
				if seenSessionIDs[sid] {
					t.Fatalf("mode %q group %q emitted duplicate session ID %q: %+v", mode, g.Key, sid, g)
				}
				seenSessionIDs[sid] = true
			}
			if g.TotalCount != len(g.SessionIDs) {
				t.Fatalf("mode %q group %q TotalCount=%d != len(SessionIDs)=%d", mode, g.Key, g.TotalCount, len(g.SessionIDs))
			}
		}
	}

	projGroups := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(projGroups) != 2 {
		t.Fatalf("expected 2 deduplicated project groups, got %d: %+v", len(projGroups), projGroups)
	}
	if projGroups[0].ProjectID != "proj-dup" || len(projGroups[0].SessionIDs) != 1 || projGroups[0].SessionIDs[0] != "s-1" {
		t.Fatalf("unexpected proj-dup group: %+v", projGroups[0])
	}
	if projGroups[1].ProjectID != "proj-other" || len(projGroups[1].SessionIDs) != 1 || projGroups[1].SessionIDs[0] != "s-no-id" {
		t.Fatalf("unexpected proj-other group: %+v", projGroups[1])
	}
}
