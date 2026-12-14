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

func TestGroupSessionsPinnedAlwaysOnTopAcrossAllModesAndOrders(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Hosts: []HostState{
			{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}},
			{Host: protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportSSH}},
		},
		Projects: []protocol.Project{
			{ID: "proj-a", HostID: "host-local", Name: "alpha"},
			{ID: "proj-b", HostID: "host-dev", Name: "beta"},
		},
		Sessions: map[string]protocol.Session{
			// Unpinned urgent session updated most recently
			"s-appr": {
				ID: "s-appr", ProjectID: "proj-a", HostID: "host-local",
				Title: "Urgent approval", Harness: protocol.HarnessCodex,
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				CreatedAt: t0.Add(-5 * time.Minute), UpdatedAt: t0.Add(-1 * time.Minute),
			},
			// Pinned idle session from proj-b: created newer, updated older
			"s-pin-b": {
				ID: "s-pin-b", ProjectID: "proj-b", HostID: "host-dev",
				Title: "Pinned older update", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle, Pinned: true,
				CreatedAt: t0.Add(-20 * time.Minute), UpdatedAt: t0.Add(-40 * time.Minute),
			},
			// Pinned idle session from proj-a: created older, updated newer than s-pin-b
			"s-pin-a": {
				ID: "s-pin-a", ProjectID: "proj-a", HostID: "host-local",
				Title: "Pinned newer update", Harness: protocol.HarnessOMP,
				Status: protocol.SessionIdle, Pinned: true,
				CreatedAt: t0.Add(-60 * time.Minute), UpdatedAt: t0.Add(-15 * time.Minute),
			},
			// Unpinned working session
			"s-work": {
				ID: "s-work", ProjectID: "proj-b", HostID: "host-dev",
				Title: "Running job", Harness: protocol.HarnessCodex,
				Status: protocol.SessionRunning,
				CreatedAt: t0.Add(-10 * time.Minute), UpdatedAt: t0.Add(-2 * time.Minute),
			},
		},
	}

	// 1. Projects mode: pinned group hoisted to top; multiple pinned respect Updated vs Created; no duplicates.
	projUpd := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(projUpd) != 3 || projUpd[0].Kind != SidebarGroupKindPinned || projUpd[0].Key != SidebarGroupKindPinned {
		t.Fatalf("expected leading pinned group + 2 project groups, got %+v", projUpd)
	}
	if len(projUpd[0].SessionIDs) != 2 || projUpd[0].SessionIDs[0] != "s-pin-a" || projUpd[0].SessionIDs[1] != "s-pin-b" {
		t.Fatalf("pinned(updated) order = %v, want [s-pin-a s-pin-b]", projUpd[0].SessionIDs)
	}
	if len(projUpd[1].SessionIDs) != 1 || projUpd[1].SessionIDs[0] != "s-appr" {
		t.Fatalf("proj-a should only hold unpinned s-appr, got %+v", projUpd[1])
	}
	if len(projUpd[2].SessionIDs) != 1 || projUpd[2].SessionIDs[0] != "s-work" {
		t.Fatalf("proj-b should only hold unpinned s-work, got %+v", projUpd[2])
	}

	projCrt := GroupSessions(snap, SidebarGroupProjects, SidebarSortCreated, "")
	if len(projCrt[0].SessionIDs) != 2 || projCrt[0].SessionIDs[0] != "s-pin-b" || projCrt[0].SessionIDs[1] != "s-pin-a" {
		t.Fatalf("pinned(created) order = %v, want [s-pin-b s-pin-a]", projCrt[0].SessionIDs)
	}

	// 2. Attention mode: pinned idle sessions appear BEFORE unpinned NeedsYou & Working.
	attUpd := GroupSessions(snap, SidebarGroupAttention, SidebarSortUpdated, "")
	if len(attUpd) != 1 || len(attUpd[0].SessionIDs) != 4 {
		t.Fatalf("unexpected attention groups: %+v", attUpd)
	}
	wantAttUpd := []string{"s-pin-a", "s-pin-b", "s-appr", "s-work"}
	for i, w := range wantAttUpd {
		if attUpd[0].SessionIDs[i] != w {
			t.Fatalf("attention(updated)[%d] = %q, want %q (all=%v)", i, attUpd[0].SessionIDs[i], w, attUpd[0].SessionIDs)
		}
	}
	attCrt := GroupSessions(snap, SidebarGroupAttention, SidebarSortCreated, "")
	if attCrt[0].SessionIDs[0] != "s-pin-b" || attCrt[0].SessionIDs[1] != "s-pin-a" {
		t.Fatalf("attention(created) pinned order = %v, want [s-pin-b s-pin-a ...]", attCrt[0].SessionIDs)
	}

	// 3. Status, Host, Harness modes all prepend a top pinned group without duplicating sessions.
	for _, mode := range []SidebarGroupMode{SidebarGroupStatus, SidebarGroupHost, SidebarGroupHarness} {
		groups := GroupSessions(snap, mode, SidebarSortUpdated, "")
		if len(groups) < 2 || groups[0].Kind != SidebarGroupKindPinned {
			t.Fatalf("mode %q expected leading pinned group, got %+v", mode, groups)
		}
		if len(groups[0].SessionIDs) != 2 || groups[0].SessionIDs[0] != "s-pin-a" || groups[0].SessionIDs[1] != "s-pin-b" {
			t.Fatalf("mode %q pinned order = %v, want [s-pin-a s-pin-b]", mode, groups[0].SessionIDs)
		}
		seen := make(map[string]bool)
		for _, g := range groups {
			for _, id := range g.SessionIDs {
				if seen[id] {
					t.Fatalf("mode %q duplicated session %q across groups: %+v", mode, id, groups)
				}
				seen[id] = true
			}
		}
		if len(seen) != 4 {
			t.Fatalf("mode %q total unique sessions = %d, want 4", mode, len(seen))
		}
	}

	// 4. Recent mode: flat list with pinned first, then unpinned in sortOrder.
	recentUpd := GroupSessions(snap, SidebarGroupRecent, SidebarSortUpdated, "")
	wantRecUpd := []string{"s-pin-a", "s-pin-b", "s-appr", "s-work"}
	for i, w := range wantRecUpd {
		if recentUpd[0].SessionIDs[i] != w {
			t.Fatalf("recent(updated)[%d] = %q, want %q (all=%v)", i, recentUpd[0].SessionIDs[i], w, recentUpd[0].SessionIDs)
		}
	}
	recentCrt := GroupSessions(snap, SidebarGroupRecent, SidebarSortCreated, "")
	wantRecCrt := []string{"s-pin-b", "s-pin-a", "s-appr", "s-work"}
	for i, w := range wantRecCrt {
		if recentCrt[0].SessionIDs[i] != w {
			t.Fatalf("recent(created)[%d] = %q, want %q (all=%v)", i, recentCrt[0].SessionIDs[i], w, recentCrt[0].SessionIDs)
		}
	}

	// 5. Query filtering hides pinned section when no pinned session matches, and hides empty projects.
	filteredUnpinned := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "running")
	if len(filteredUnpinned) != 1 || filteredUnpinned[0].Kind != "project" || filteredUnpinned[0].ProjectID != "proj-b" {
		t.Fatalf("expected only proj-b for query 'running', got %+v", filteredUnpinned)
	}
	filteredPinned := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "pinned older")
	if len(filteredPinned) != 1 || filteredPinned[0].Kind != SidebarGroupKindPinned || len(filteredPinned[0].SessionIDs) != 1 || filteredPinned[0].SessionIDs[0] != "s-pin-b" {
		t.Fatalf("expected only pinned group with s-pin-b, got %+v", filteredPinned)
	}
}

func TestGroupSessionsExcludesEphemeralAcrossAllSixModes(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Hosts: []HostState{
			{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}},
		},
		Projects: []protocol.Project{
			{ID: "proj-a", HostID: "host-local", Name: "skein"},
		},
		Sessions: map[string]protocol.Session{
			"s-main": {
				ID: "s-main", ProjectID: "proj-a", HostID: "host-local",
				Title: "Primary feature", Harness: protocol.HarnessCodex,
				Status: protocol.SessionRunning, UpdatedAt: t0, CreatedAt: t0,
			},
			"s-ephem-running": {
				ID: "s-ephem-running", ProjectID: "proj-a", HostID: "host-local",
				ParentSessionID: "s-main", Role: "review", Ephemeral: true,
				Title: "Ephemeral reviewer", Harness: protocol.HarnessOMP,
				Status: protocol.SessionRunning, UpdatedAt: t0.Add(time.Minute), CreatedAt: t0.Add(time.Minute),
			},
			"s-ephem-pinned": {
				ID: "s-ephem-pinned", ProjectID: "proj-a", HostID: "host-local",
				ParentSessionID: "s-main", Role: "fast", Ephemeral: true, Pinned: true,
				Title: "Ephemeral pinned worker", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				UpdatedAt: t0.Add(2 * time.Minute), CreatedAt: t0.Add(2 * time.Minute),
			},
		},
	}

	// Ephemeral sessions remain accessible in snap.Sessions for inspection/lookup.
	if _, ok := snap.Sessions["s-ephem-running"]; !ok {
		t.Fatal("expected ephemeral session present in snap.Sessions")
	}

	for _, mode := range AllSidebarGroupModes() {
		for _, order := range AllSidebarSortOrders() {
			groups := GroupSessions(snap, mode, order, "")
			var gotIDs []string
			for _, g := range groups {
				gotIDs = append(gotIDs, g.SessionIDs...)
			}
			if len(gotIDs) != 1 || gotIDs[0] != "s-main" {
				t.Fatalf("mode=%q order=%q leaked ephemeral sessions: got %v (groups=%+v)", mode, order, gotIDs, groups)
			}
		}
		// Searching directly for ephemeral title must still exclude it.
		filtered := GroupSessions(snap, mode, SidebarSortUpdated, "ephemeral")
		for _, g := range filtered {
			if len(g.SessionIDs) > 0 {
				t.Fatalf("mode=%q query='ephemeral' leaked ephemeral sessions: %+v", mode, filtered)
			}
		}
	}
}

func TestEffectiveLastTurnHarness(t *testing.T) {
	if got := EffectiveLastTurnHarness(protocol.Session{
		Harness:         protocol.HarnessAntigravity,
		LastTurnHarness: protocol.HarnessCodex,
	}); got != protocol.HarnessCodex {
		t.Fatalf("EffectiveLastTurnHarness = %q, want %q", got, protocol.HarnessCodex)
	}
	if got := EffectiveLastTurnHarness(protocol.Session{
		Harness: protocol.HarnessOMP,
	}); got != protocol.HarnessOMP {
		t.Fatalf("EffectiveLastTurnHarness fallback = %q, want %q", got, protocol.HarnessOMP)
	}
}
