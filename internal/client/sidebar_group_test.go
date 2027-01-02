package client

import (
	"strings"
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
	if got := NormalizeSidebarGroupMode("host"); got != SidebarGroupProjects {
		t.Fatalf("legacy host mode = %q, want projects", got)
	}
	if !IsValidSidebarGroupMode("host") {
		t.Fatal("expected legacy host mode accepted by IsValidSidebarGroupMode for config compatibility")
	}
	if got := NormalizeSidebarSortOrder(""); got != SidebarSortUpdated {
		t.Fatalf("default sort = %q, want updated", got)
	}
	if got := NormalizeSidebarSortOrder("invalid"); got != SidebarSortUpdated {
		t.Fatalf("invalid sort = %q, want updated", got)
	}

	// Verify cycle walks all 5 user-selectable modes (excluding elevated Host) and wraps back to projects.
	want := AllSidebarGroupModes()
	if len(want) != 5 {
		t.Fatalf("AllSidebarGroupModes len = %d, want 5 (%v)", len(want), want)
	}
	cur := SidebarGroupProjects
	seen := make([]SidebarGroupMode, 0, len(want))
	for i := 0; i < len(want); i++ {
		seen = append(seen, cur)
		cur = NextSidebarGroupMode(string(cur))
	}
	if cur != SidebarGroupProjects {
		t.Fatalf("expected cycle to wrap back to projects, got %q (seen=%v)", cur, seen)
	}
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

	// 1. By Project (default): preserves empty project, sorts projects AND sessions globally by UpdatedAt desc.
	projGroups := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(projGroups) != 3 {
		t.Fatalf("projects groups = %d, want 3: %+v", len(projGroups), projGroups)
	}
	if projGroups[0].ProjectID != "proj-b" || projGroups[0].SessionIDs[0] != "s-appr" {
		t.Fatalf("expected proj-b first under global updated sort: %+v", projGroups)
	}
	if projGroups[1].ProjectID != "proj-a" || len(projGroups[1].SessionIDs) != 2 || projGroups[1].SessionIDs[0] != "s-work" {
		t.Fatalf("unexpected proj-a updated order: %+v", projGroups[1])
	}
	if projGroups[2].ProjectID != "proj-empty" || projGroups[2].TotalCount != 0 {
		t.Fatalf("expected empty project retained last in projects view: %+v", projGroups[2])
	}

	// Sort by CreatedAt desc globally reorders BOTH projects (proj-a has s-idle -10m > proj-b -3h) AND threads!
	projCreated := GroupSessions(snap, SidebarGroupProjects, SidebarSortCreated, "")
	if projCreated[0].ProjectID != "proj-a" || projCreated[0].SessionIDs[0] != "s-idle" || projCreated[0].SessionIDs[1] != "s-work" {
		t.Fatalf("expected proj-a first with created_at desc [s-idle, s-work], got %+v", projCreated)
	}
	if projCreated[1].ProjectID != "proj-b" || projCreated[2].ProjectID != "proj-empty" {
		t.Fatalf("unexpected project order under created sort: %+v", projCreated)
	}

	// Sort by Manual preserves snapshot/manual project order (proj-a, proj-b, proj-empty).
	projManual := GroupSessions(snap, SidebarGroupProjects, SidebarSortManual, "")
	if projManual[0].ProjectID != "proj-a" || projManual[1].ProjectID != "proj-b" || projManual[2].ProjectID != "proj-empty" {
		t.Fatalf("unexpected project order under manual sort: %+v", projManual)
	}

	// 2. By Status: Needs You -> Working -> Settled.
	statusGroups := GroupSessions(snap, SidebarGroupStatus, SidebarSortUpdated, "")
	if len(statusGroups) != 3 ||
		statusGroups[0].Label != "needs_you" || statusGroups[0].SessionIDs[0] != "s-appr" ||
		statusGroups[1].Label != "working" || statusGroups[1].SessionIDs[0] != "s-work" ||
		statusGroups[2].Label != "settled" || statusGroups[2].SessionIDs[0] != "s-idle" {
		t.Fatalf("unexpected status groups: %+v", statusGroups)
	}

	// 3. Legacy "host" mode upgrades smoothly to Projects view; top-level host scoping
	// handles host ordering and per-host project filtering.
	legacyHostGroups := GroupSessions(snap, SidebarGroupHost, SidebarSortUpdated, "")
	if len(legacyHostGroups) != 3 || legacyHostGroups[0].Kind != "project" {
		t.Fatalf("legacy host mode should upgrade to project groups, got %+v", legacyHostGroups)
	}
	hostEntries := BuildSidebarHostScopeEntries(snap)
	if len(hostEntries) != 2 || hostEntries[0].HostID != "host-local" || !hostEntries[0].IsLocal || hostEntries[0].ProjectCount != 2 || hostEntries[0].SessionCount != 2 ||
		hostEntries[1].HostID != "host-dev" || hostEntries[1].ProjectCount != 1 || hostEntries[1].SessionCount != 1 {
		t.Fatalf("unexpected BuildSidebarHostScopeEntries: %+v", hostEntries)
	}
	devSnap := FilterSnapshotByHost(snap, "host-dev")
	devProjGroups := GroupSessions(devSnap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(devProjGroups) != 1 || devProjGroups[0].ProjectID != "proj-b" || len(devProjGroups[0].SessionIDs) != 1 || devProjGroups[0].SessionIDs[0] != "s-appr" {
		t.Fatalf("unexpected host-filtered project groups for host-dev: %+v", devProjGroups)
	}
	if got := NormalizeSidebarHostFilter("host-dev", hostEntries); got != "host-dev" {
		t.Fatalf("NormalizeSidebarHostFilter valid = %q, want host-dev", got)
	}
	if got := NormalizeSidebarHostFilter("host-missing", hostEntries); got != "" {
		t.Fatalf("NormalizeSidebarHostFilter missing = %q, want empty", got)
	}
	if got := NormalizeSidebarHostFilter("host-local", hostEntries[:1]); got != "" {
		t.Fatalf("NormalizeSidebarHostFilter single-host = %q, want empty", got)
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

func TestResolveSessionCardMascotMotion(t *testing.T) {
	tests := []struct {
		dot        SessionCardStatusDot
		toolActive bool
		want       SessionCardMascotMotion
	}{
		{SessionCardDotWorking, false, SessionCardMascotMotionTyping},
		{SessionCardDotWorking, true, SessionCardMascotMotionBounce},
		{SessionCardDotNeedsInput, false, SessionCardMascotMotionBounce},
		{SessionCardDotNeedsInput, true, SessionCardMascotMotionBounce},
		{SessionCardDotCompletedUnread, true, SessionCardMascotMotionNone},
		{SessionCardDotNone, false, SessionCardMascotMotionNone},
	}
	for _, tc := range tests {
		if got := ResolveSessionCardMascotMotion(tc.dot, tc.toolActive); got != tc.want {
			t.Fatalf("ResolveSessionCardMascotMotion(%q, %v) = %q, want %q", tc.dot, tc.toolActive, got, tc.want)
		}
	}
}

func TestSessionCardToolActive(t *testing.T) {
	tests := []struct {
		name          string
		timeline      bool
		presenceTool  string
		selfRunning   bool
		subagentCount int
		want          bool
	}{
		{"replying", false, "", true, 0, false},
		{"timeline tool", true, "", true, 0, true},
		{"presence tool", false, " bash ", true, 0, true},
		{"blank presence", false, "   ", true, 0, false},
		{"delegated to subagents only", false, "", false, 2, true},
		{"self running with subagents", false, "", true, 2, false},
		{"idle", false, "", false, 0, false},
	}
	for _, tc := range tests {
		if got := SessionCardToolActive(tc.timeline, tc.presenceTool, tc.selfRunning, tc.subagentCount); got != tc.want {
			t.Fatalf("%s: SessionCardToolActive = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSessionTimelineHasOpenToolStep(t *testing.T) {
	if SessionTimelineHasOpenToolStep(nil) {
		t.Fatal("nil timeline must not report an open tool step")
	}
	doneTurn := map[string]TurnSummary{"t1": {TurnID: "t1", Completed: true}}
	openTurns := map[string]TurnSummary{
		"t1": {TurnID: "t1", Completed: true},
		"t2": {TurnID: "t2"},
	}
	tests := []struct {
		name string
		tl   *SessionTimeline
		want bool
	}{
		{"no tools (plain reply)", &SessionTimeline{Turns: openTurns}, false},
		{"running tool on open turn", &SessionTimeline{
			Turns:     openTurns,
			ToolCalls: []ToolCallState{{TurnID: "t1", Status: "done"}, {TurnID: "t2", Status: "running"}},
		}, true},
		{"finished tools on open turn (reply streaming after tools)", &SessionTimeline{
			Turns:     openTurns,
			ToolCalls: []ToolCallState{{TurnID: "t2", Status: "done"}, {TurnID: "t2", Status: "failed"}},
		}, false},
		{"stale unterminated tool on completed turn", &SessionTimeline{
			Turns:     doneTurn,
			ToolCalls: []ToolCallState{{TurnID: "t1", Status: "running"}},
		}, false},
		{"empty status on known open turn", &SessionTimeline{
			Turns:     openTurns,
			ToolCalls: []ToolCallState{{TurnID: "t2"}},
		}, true},
		{"empty status without turn metadata", &SessionTimeline{
			ToolCalls: []ToolCallState{{Name: "legacy"}},
		}, false},
		{"running work-log step", &SessionTimeline{
			Turns:   openTurns,
			WorkLog: []protocol.WorkLogPayload{{TurnID: "t2", Kind: "command", Status: "running"}},
		}, true},
		{"older completed turn stops scan", &SessionTimeline{
			Turns: openTurns,
			ToolCalls: []ToolCallState{
				{TurnID: "", Status: "running"},
				{TurnID: "t1", Status: "done"},
				{TurnID: "t2", Status: "done"},
			},
		}, false},
	}
	for _, tc := range tests {
		if got := SessionTimelineHasOpenToolStep(tc.tl); got != tc.want {
			t.Fatalf("%s: SessionTimelineHasOpenToolStep = %v, want %v", tc.name, got, tc.want)
		}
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

	// 3. Status and Harness modes prepend a top pinned group without duplicating sessions.
	for _, mode := range []SidebarGroupMode{SidebarGroupStatus, SidebarGroupHarness} {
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

func TestGroupSessionsNestsChildrenDirectlyUnderParentAndPreservesDetachedAndCycleSafety(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Hosts: []HostState{
			{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}},
		},
		Projects: []protocol.Project{
			{ID: "proj-a", HostID: "host-local", Name: "skein"},
		},
		Sessions: map[string]protocol.Session{
			// Root P1 updated oldest, but its child C1 updated newest — C1 must still nest directly under P1!
			"s-p1": {
				ID: "s-p1", ProjectID: "proj-a", HostID: "host-local",
				Title: "Logo Redesign", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(1 * time.Minute), CreatedAt: t0.Add(1 * time.Minute),
			},
			"s-c1": {
				ID: "s-c1", ProjectID: "proj-a", HostID: "host-local",
				ParentSessionID: "s-p1", Title: "Add Mascot Child A", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(5 * time.Minute), CreatedAt: t0.Add(3 * time.Minute),
			},
			"s-c2": {
				ID: "s-c2", ProjectID: "proj-a", HostID: "host-local",
				ParentSessionID: "s-p1", Title: "Add Mascot Child B", Harness: protocol.HarnessCodex,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(4 * time.Minute), CreatedAt: t0.Add(4 * time.Minute),
			},
			// Root P2 updated between P1 and C1.
			"s-p2": {
				ID: "s-p2", ProjectID: "proj-a", HostID: "host-local",
				Title: "Archive Auto Reactivate", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(2 * time.Minute), CreatedAt: t0.Add(2 * time.Minute),
			},
			// Detached child whose parent is pinned (in separate Pinned group) -> stays root in project group.
			"s-pinned-parent": {
				ID: "s-pinned-parent", ProjectID: "proj-a", HostID: "host-local",
				Title: "Pinned Parent", Harness: protocol.HarnessAntigravity, Pinned: true,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(6 * time.Minute), CreatedAt: t0.Add(0),
			},
			"s-detached-child": {
				ID: "s-detached-child", ProjectID: "proj-a", HostID: "host-local",
				ParentSessionID: "s-pinned-parent", Title: "Detached Child", Harness: protocol.HarnessAntigravity,
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(3 * time.Minute), CreatedAt: t0.Add(5 * time.Minute),
			},
		},
	}

	// 1. Projects mode (Updated desc):
	//    Pinned group: [s-pinned-parent]
	//    Project group roots ordered by Updated desc: s-detached-child (t+3m), s-p2 (t+2m), s-p1 (t+1m) -> children [s-c1 (t+5m), s-c2 (t+4m)]
	groups := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups (pinned + project), got %+v", groups)
	}
	wantPinned := []string{"s-pinned-parent"}
	if strings.Join(groups[0].SessionIDs, ",") != strings.Join(wantPinned, ",") {
		t.Fatalf("pinned IDs = %v, want %v", groups[0].SessionIDs, wantPinned)
	}
	wantProj := []string{"s-detached-child", "s-p2", "s-p1", "s-c1", "s-c2"}
	if strings.Join(groups[1].SessionIDs, ",") != strings.Join(wantProj, ",") {
		t.Fatalf("project IDs = %v, want %v", groups[1].SessionIDs, wantProj)
	}

	// 2. Projects mode (Created desc):
	//    s-c2 (t+4m) sorts before s-c1 (t+3m) under s-p1!
	groupsCreated := GroupSessions(snap, SidebarGroupProjects, SidebarSortCreated, "")
	wantProjCreated := []string{"s-detached-child", "s-p2", "s-p1", "s-c2", "s-c1"}
	if strings.Join(groupsCreated[1].SessionIDs, ",") != strings.Join(wantProjCreated, ",") {
		t.Fatalf("project IDs (created) = %v, want %v", groupsCreated[1].SessionIDs, wantProjCreated)
	}

	// 3. Harness mode: s-c2 (codex) is in a different harness group than s-p1 (agy),
	//    so s-c2 stays cleanly in codex while s-c1 nests under s-p1 in agy.
	harnessGroups := GroupSessions(snap, SidebarGroupHarness, SidebarSortUpdated, "")
	var codexIDs, agyIDs []string
	for _, g := range harnessGroups {
		switch g.Harness {
		case protocol.HarnessCodex:
			codexIDs = g.SessionIDs
		case protocol.HarnessAntigravity:
			agyIDs = g.SessionIDs
		}
	}
	if strings.Join(codexIDs, ",") != "s-c2" {
		t.Fatalf("codex group IDs = %v, want [s-c2]", codexIDs)
	}
	if strings.Join(agyIDs, ",") != "s-detached-child,s-p2,s-p1,s-c1" {
		t.Fatalf("agy group IDs = %v, want [s-detached-child s-p2 s-p1 s-c1]", agyIDs)
	}

	// 4. Cycle safety: pure cycle A <-> B never drops items or loops infinitely.
	cycled := OrderSidebarTreeIndices([]SidebarTreeNode{
		{ID: "a", ParentSessionID: "b"},
		{ID: "b", ParentSessionID: "a"},
	})
	if len(cycled) != 2 || cycled[0] != 0 || cycled[1] != 1 {
		t.Fatalf("expected cycle fallback [0 1], got %v", cycled)
	}
}

func TestBuildSidebarTreeRowsExactConnectorTopology(t *testing.T) {
	// Scenario A: Parent P1 with 2 children (C1, C2) followed by Root P2 (last root) with 1 child (C3).
	nodes := []SidebarTreeNode{
		{ID: "p1"},
		{ID: "c1", ParentSessionID: "p1"},
		{ID: "c2", ParentSessionID: "p1"},
		{ID: "p2"},
		{ID: "c3", ParentSessionID: "p2"},
	}
	rows := BuildSidebarTreeRows(nodes)
	if len(rows) != len(nodes) {
		t.Fatalf("len(rows) = %d, want %d", len(rows), len(nodes))
	}

	want := []SidebarTreeRowMeta{
		// p1: root, has nested children, another root p2 follows -> outer ├─ + downward stub
		{Depth: 0, NestedUnderParent: false, HasNestedChildren: true, OuterStemContinues: true, IsLastBranch: false},
		// c1: child 1 of p1 -> outer │ continues, inner ├─
		{Depth: 1, NestedUnderParent: true, HasNestedChildren: false, OuterStemContinues: true, IsLastBranch: false},
		// c2: last child of p1 -> outer │ continues, inner └─
		{Depth: 1, NestedUnderParent: true, HasNestedChildren: false, OuterStemContinues: true, IsLastBranch: true},
		// p2: last root, has nested child c3 -> outer └─ (stops!) + downward stub
		{Depth: 0, NestedUnderParent: false, HasNestedChildren: true, OuterStemContinues: false, IsLastBranch: true},
		// c3: last child of last root p2 -> NO outer stem, inner └─
		{Depth: 1, NestedUnderParent: true, HasNestedChildren: false, OuterStemContinues: false, IsLastBranch: true},
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("row[%d] (%s) = %+v, want %+v", i, nodes[i].ID, rows[i], want[i])
		}
	}

	// Scenario B: Detached child (parent absent from group) remains Depth=0 root.
	detached := BuildSidebarTreeRows([]SidebarTreeNode{
		{ID: "orphan", ParentSessionID: "missing-parent"},
		{ID: "root-2"},
	})
	if detached[0].Depth != 0 || detached[0].NestedUnderParent || !detached[0].OuterStemContinues || detached[0].IsLastBranch {
		t.Fatalf("unexpected detached row meta: %+v", detached[0])
	}
	if detached[1].Depth != 0 || detached[1].OuterStemContinues || !detached[1].IsLastBranch {
		t.Fatalf("unexpected second root row meta: %+v", detached[1])
	}

	// Scenario C: Multi-bucket flat list (e.g. Attention pinned + needsYou + settled) where
	// an unrelated root sits between parent P and child C must keep C detached (Depth == 0).
	separated := BuildSidebarTreeRows([]SidebarTreeNode{
		{ID: "p-pinned"},
		{ID: "x-unrelated"},
		{ID: "c-settled", ParentSessionID: "p-pinned"},
	})
	if separated[0].HasNestedChildren || !separated[0].OuterStemContinues {
		t.Fatalf("unexpected separated parent meta: %+v", separated[0])
	}
	if separated[2].Depth != 0 || separated[2].NestedUnderParent || separated[2].OuterStemContinues || !separated[2].IsLastBranch {
		t.Fatalf("expected separated child to remain detached Depth=0, got %+v", separated[2])
	}
}

func TestEffectiveWaitingWorkingSinceAndElapsedDurationBucket(t *testing.T) {
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	// 1. EffectiveSessionWaitingSince priority: earliest approval -> earliest waiting subagent -> UpdatedAt -> CreatedAt -> zero.
	sess := protocol.Session{
		ID:        "s-1",
		CreatedAt: base.Add(-30 * time.Minute),
		UpdatedAt: base.Add(-10 * time.Minute),
	}
	approvals := []protocol.ApprovalRequest{
		{ApprovalID: "a-zero"},
		{ApprovalID: "a-later", CreatedAt: base.Add(-2 * time.Minute)},
		{ApprovalID: "a-early", CreatedAt: base.Add(-5 * time.Minute)},
	}
	subs := []ActiveSubagentItem{
		{ID: "run", WaitingApproval: false, StartedAtMs: base.Add(-20 * time.Minute).UnixMilli(), UpdatedAtMs: base.Add(-15 * time.Minute).UnixMilli()},
		{ID: "wait-late", WaitingApproval: true, UpdatedAtMs: base.Add(-3 * time.Minute).UnixMilli()},
		{ID: "wait-early", WaitingApproval: true, StartedAtMs: base.Add(-7 * time.Minute).UnixMilli()},
	}
	if got := EffectiveSessionWaitingSince(sess, approvals, subs); !got.Equal(base.Add(-5 * time.Minute)) {
		t.Fatalf("WaitingSince(approvals) = %v, want %v", got, base.Add(-5*time.Minute))
	}
	if got := EffectiveSessionWaitingSince(sess, nil, subs); !got.Equal(base.Add(-7 * time.Minute)) {
		t.Fatalf("WaitingSince(waiting subagent StartedAtMs fallback) = %v, want %v", got, base.Add(-7*time.Minute))
	}
	if got := EffectiveSessionWaitingSince(sess, nil, subs[:1]); !got.Equal(base.Add(-10 * time.Minute)) {
		t.Fatalf("WaitingSince(UpdatedAt fallback) = %v, want %v", got, base.Add(-10*time.Minute))
	}
	sessCreatedOnly := protocol.Session{ID: "s-c", CreatedAt: base.Add(-30 * time.Minute)}
	if got := EffectiveSessionWaitingSince(sessCreatedOnly, nil, nil); !got.Equal(base.Add(-30 * time.Minute)) {
		t.Fatalf("WaitingSince(CreatedAt fallback) = %v, want %v", got, base.Add(-30*time.Minute))
	}
	if got := EffectiveSessionWaitingSince(protocol.Session{ID: "s-z"}, nil, nil); !got.IsZero() {
		t.Fatalf("WaitingSince(zero) = %v, want zero", got)
	}

	// 2. EffectiveSessionWorkingSince priority: active turn StartedAt -> earliest active tool -> running subagent StartedAtMs -> UpdatedAt -> CreatedAt.
	tlTurn := &SessionTimeline{
		SessionID: "s-1",
		Turns: map[string]TurnSummary{
			"t-done":   {TurnID: "t-done", StartedAt: base.Add(-40 * time.Minute), Completed: true},
			"t-active": {TurnID: "t-active", StartedAt: base.Add(-4 * time.Minute), Completed: false},
		},
		ToolCalls: []ToolCallState{
			{ToolCallID: "tc-run", Status: "running", Timestamp: base.Add(-2 * time.Minute)},
		},
	}
	runningSess := protocol.Session{ID: "s-1", Status: protocol.SessionRunning, UpdatedAt: base.Add(-1 * time.Minute), CreatedAt: base.Add(-50 * time.Minute)}
	if got := EffectiveSessionWorkingSince(runningSess, tlTurn, subs); !got.Equal(base.Add(-4 * time.Minute)) {
		t.Fatalf("WorkingSince(active turn) = %v, want %v", got, base.Add(-4*time.Minute))
	}

	tlToolsOnly := &SessionTimeline{
		SessionID: "s-1",
		Turns: map[string]TurnSummary{
			"t-done": {TurnID: "t-done", StartedAt: base.Add(-40 * time.Minute), Completed: true},
		},
		ToolCalls: []ToolCallState{
			{ToolCallID: "tc-done", Status: "done", Timestamp: base.Add(-12 * time.Minute)},
			{ToolCallID: "tc-run-2", Status: "running", Timestamp: base.Add(-3 * time.Minute)},
			{ToolCallID: "tc-run-1", Status: "in_progress", Timestamp: base.Add(-6 * time.Minute)},
		},
	}
	if got := EffectiveSessionWorkingSince(runningSess, tlToolsOnly, subs); !got.Equal(base.Add(-6 * time.Minute)) {
		t.Fatalf("WorkingSince(earliest active tool) = %v, want %v", got, base.Add(-6*time.Minute))
	}

	idleParent := protocol.Session{ID: "s-p", Status: protocol.SessionIdle, UpdatedAt: base.Add(-1 * time.Minute)}
	if got := EffectiveSessionWorkingSince(idleParent, &SessionTimeline{SessionID: "s-p"}, subs); !got.Equal(base.Add(-20 * time.Minute)) {
		t.Fatalf("WorkingSince(running child subagent) = %v, want %v", got, base.Add(-20*time.Minute))
	}
	if got := EffectiveSessionWorkingSince(idleParent, nil, nil); !got.Equal(base.Add(-1 * time.Minute)) {
		t.Fatalf("WorkingSince(UpdatedAt fallback) = %v, want %v", got, base.Add(-1*time.Minute))
	}
	if got := EffectiveSessionWorkingSince(sessCreatedOnly, nil, nil); !got.Equal(base.Add(-30 * time.Minute)) {
		t.Fatalf("WorkingSince(CreatedAt fallback) = %v, want %v", got, base.Add(-30*time.Minute))
	}

	// 3. ComputeElapsedDurationBucket clamps negative durations to RelativeAgeJustNow.
	if b := ComputeElapsedDurationBucket(time.Time{}, base); b.Unit != RelativeAgeNone || b.Count != 0 {
		t.Fatalf("elapsed(zero) = %+v, want none/0", b)
	}
	if b := ComputeElapsedDurationBucket(base.Add(5*time.Second), base); b.Unit != RelativeAgeJustNow || b.Count != 0 {
		t.Fatalf("elapsed(negative clock skew) = %+v, want now/0", b)
	}
	if b := ComputeElapsedDurationBucket(base.Add(-12*time.Second), base); b.Unit != RelativeAgeSeconds || b.Count != 12 {
		t.Fatalf("elapsed(12s) = %+v, want s/12", b)
	}
	if b := ComputeElapsedDurationBucket(base.Add(-4*time.Minute), base); b.Unit != RelativeAgeMinutes || b.Count != 4 {
		t.Fatalf("elapsed(4m) = %+v, want m/4", b)
	}
	if b := ComputeElapsedDurationBucket(base.Add(-2*time.Hour), base); b.Unit != RelativeAgeHours || b.Count != 2 {
		t.Fatalf("elapsed(2h) = %+v, want h/2", b)
	}
	if b := ComputeElapsedDurationBucket(base.Add(-24*time.Hour), base); b.Unit != RelativeAgeDays || b.Count != 1 {
		t.Fatalf("elapsed(1d) = %+v, want d/1", b)
	}
}

func TestGroupSessionsBucketAwareAscendingNeedsYouWorkingAndDescendingSettledProjects(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Hosts:    []HostState{{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}}},
		Projects: []protocol.Project{{ID: "proj-a", HostID: "host-local", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			// NeedsYou: wait-long (approval at t-15m), wait-tie-a & wait-tie-b (t-5m), wait-zero (zero timestamps -> last).
			"s-wait-short": {
				ID: "s-wait-short", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				UpdatedAt: t0.Add(-1 * time.Minute),
			},
			"s-wait-long": {
				ID: "s-wait-long", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				UpdatedAt: t0.Add(-1 * time.Minute), // UpdatedAt is recent, but approval CreatedAt is t-15m!
			},
			"s-wait-tie-b": {
				ID: "s-wait-tie-b", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				UpdatedAt: t0.Add(-5 * time.Minute),
			},
			"s-wait-tie-a": {
				ID: "s-wait-tie-a", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				UpdatedAt: t0.Add(-5 * time.Minute),
			},
			"s-wait-zero": {
				ID: "s-wait-zero", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
			},
			// Working: work-long (active turn started at t-12m), work-short (t-2m), work-zero (zero timestamps -> last).
			"s-work-short": {
				ID: "s-work-short", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionRunning, UpdatedAt: t0.Add(-2 * time.Minute),
			},
			"s-work-long": {
				ID: "s-work-long", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionRunning, UpdatedAt: t0.Add(-30 * time.Second),
			},
			"s-work-zero": {
				ID: "s-work-zero", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionRunning,
			},
			// Settled: stays descending by UpdatedAt (settled-new before settled-old).
			"s-settled-old": {
				ID: "s-settled-old", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(-20 * time.Minute),
			},
			"s-settled-new": {
				ID: "s-settled-new", ProjectID: "proj-a", HostID: "host-local",
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(-3 * time.Minute),
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-wait-long":  {{ApprovalID: "ap-long", SessionID: "s-wait-long", CreatedAt: t0.Add(-15 * time.Minute)}},
			"s-wait-short": {{ApprovalID: "ap-short", SessionID: "s-wait-short", CreatedAt: t0.Add(-1 * time.Minute)}},
		},
		Timelines: map[string]*SessionTimeline{
			"s-work-long": {
				SessionID: "s-work-long",
				Turns: map[string]TurnSummary{
					"t-1": {TurnID: "t-1", StartedAt: t0.Add(-12 * time.Minute), Completed: false},
				},
			},
		},
	}

	wantNeeds := "s-wait-long,s-wait-tie-a,s-wait-tie-b,s-wait-short,s-wait-zero"
	wantWork := "s-work-long,s-work-short,s-work-zero"
	wantSettled := "s-settled-new,s-settled-old"

	// Status mode: needs_you ascending, working ascending, settled descending.
	statusGroups := GroupSessions(snap, SidebarGroupStatus, SidebarSortUpdated, "")
	if len(statusGroups) != 3 {
		t.Fatalf("expected 3 status groups, got %+v", statusGroups)
	}
	if got := strings.Join(statusGroups[0].SessionIDs, ","); got != wantNeeds {
		t.Fatalf("status needs_you = %s, want %s", got, wantNeeds)
	}
	if got := strings.Join(statusGroups[1].SessionIDs, ","); got != wantWork {
		t.Fatalf("status working = %s, want %s", got, wantWork)
	}
	if got := strings.Join(statusGroups[2].SessionIDs, ","); got != wantSettled {
		t.Fatalf("status settled = %s, want %s", got, wantSettled)
	}

	// Attention mode: same intra-bucket ordering concatenated.
	attnGroups := GroupSessions(snap, SidebarGroupAttention, SidebarSortUpdated, "")
	wantAttn := wantNeeds + "," + wantWork + "," + wantSettled
	if len(attnGroups) != 1 || strings.Join(attnGroups[0].SessionIDs, ",") != wantAttn {
		t.Fatalf("attention IDs = %v, want %s", attnGroups, wantAttn)
	}

	// Projects mode stays descending by UpdatedAt (s-work-long at -30s comes before s-work-short at -2m and s-settled-old at -20m).
	projGroups := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	if len(projGroups) != 1 || projGroups[0].SessionIDs[0] != "s-work-long" {
		t.Fatalf("expected Projects mode to keep UpdatedAt desc with s-work-long first, got %+v", projGroups)
	}
}

func TestBuildHostSwitcherSummary(t *testing.T) {
	// 1. Empty hosts & entries.
	empty := BuildHostSwitcherSummary(nil, nil, "")
	if empty.Mode != HostSwitcherModeEmpty || empty.Tone != HostSwitcherToneOffline || empty.TotalCount != 0 {
		t.Fatalf("empty summary = %+v", empty)
	}

	// 2. Single host: live / syncing (75%, 99% cap, unknown) / offline.
	singleEntries := []SidebarHostScopeEntry{
		{HostID: "host-local", Name: "uxbox", Transport: string(protocol.TransportLocal), IsLocal: true, Connected: true},
	}
	singleLive := BuildHostSwitcherSummary(singleEntries, []HostState{
		{Host: protocol.HostInfo{ID: "host-local", Name: "uxbox", Mode: protocol.TransportLocal, Connected: true}, Phase: PhaseLive},
	}, "")
	if singleLive.Mode != HostSwitcherModeSingleHost || singleLive.Tone != HostSwitcherToneLive ||
		singleLive.SelectedHostID != "host-local" || singleLive.SelectedHostName != "uxbox" ||
		!singleLive.SelectedIsLocal || singleLive.LiveCount != 1 || singleLive.TotalCount != 1 || singleLive.ReconnectHostID != "" {
		t.Fatalf("single live summary = %+v", singleLive)
	}

	singleSyncing := BuildHostSwitcherSummary(
		[]SidebarHostScopeEntry{{HostID: "host-dev", Name: "devbox", Transport: string(protocol.TransportWSS)}},
		[]HostState{{
			Host:          protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportWSS},
			Phase:         PhaseSyncingSeq,
			SyncLocalSeq:  84,
			SyncTargetSeq: 112,
		}},
		"",
	)
	if singleSyncing.Mode != HostSwitcherModeSingleHost || singleSyncing.Tone != HostSwitcherToneConnecting ||
		!singleSyncing.ActiveConnecting || !singleSyncing.SyncPercentKnown || singleSyncing.SyncPercent != 75 {
		t.Fatalf("single syncing summary = %+v", singleSyncing)
	}

	singleSyncUnknown := BuildHostSwitcherSummary(
		[]SidebarHostScopeEntry{{HostID: "host-dev", Name: "devbox", Transport: string(protocol.TransportWSS)}},
		[]HostState{{
			Host:  protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportWSS},
			Phase: PhaseSyncingSeq,
		}},
		"",
	)
	if singleSyncUnknown.SyncPercentKnown || singleSyncUnknown.Tone != HostSwitcherToneConnecting {
		t.Fatalf("single syncing unknown summary = %+v", singleSyncUnknown)
	}

	singleOffline := BuildHostSwitcherSummary(
		[]SidebarHostScopeEntry{{HostID: "host-dev", Name: "devbox", Transport: string(protocol.TransportSSH)}},
		[]HostState{{
			Host:  protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportSSH, Connected: false},
			Phase: PhaseDisconnected,
		}},
		"",
	)
	if singleOffline.Mode != HostSwitcherModeSingleHost || singleOffline.Tone != HostSwitcherToneOffline || singleOffline.ReconnectHostID != "host-dev" {
		t.Fatalf("single offline summary = %+v", singleOffline)
	}

	// 3. Multi-host: AllHosts vs ScopedHost (live vs offline vs syncing).
	multiEntries := []SidebarHostScopeEntry{
		{HostID: "host-local", Name: "local", Transport: string(protocol.TransportLocal), IsLocal: true, Connected: true},
		{HostID: "host-dev", Name: "devbox", Transport: string(protocol.TransportSSH), Connected: false},
		{HostID: "host-lab", Name: "lab", Transport: string(protocol.TransportRelay), Connected: false},
	}
	multiHosts := []HostState{
		{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal, Connected: true}, Phase: PhaseLive},
		{Host: protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportSSH, Connected: false}, Phase: PhaseDisconnected},
		{Host: protocol.HostInfo{ID: "host-lab", Name: "lab", Mode: protocol.TransportRelay, Connected: false}, Phase: PhaseDisconnected},
	}

	allSummary := BuildHostSwitcherSummary(multiEntries, multiHosts, "")
	if allSummary.Mode != HostSwitcherModeAllHosts || allSummary.Tone != HostSwitcherToneLive ||
		allSummary.LiveCount != 1 || allSummary.TotalCount != 3 || allSummary.SelectedHostID != "" || allSummary.ReconnectHostID != "" {
		t.Fatalf("multi all summary = %+v", allSummary)
	}

	scopedOffline := BuildHostSwitcherSummary(multiEntries, multiHosts, "host-dev")
	if scopedOffline.Mode != HostSwitcherModeScopedHost || scopedOffline.Tone != HostSwitcherToneOffline ||
		scopedOffline.SelectedHostID != "host-dev" || scopedOffline.SelectedHostName != "devbox" ||
		scopedOffline.ReconnectHostID != "host-dev" || scopedOffline.LiveCount != 1 || scopedOffline.TotalCount != 3 {
		t.Fatalf("multi scoped offline summary = %+v", scopedOffline)
	}

	scopedLive := BuildHostSwitcherSummary(multiEntries, multiHosts, "host-local")
	if scopedLive.Mode != HostSwitcherModeScopedHost || scopedLive.Tone != HostSwitcherToneLive ||
		scopedLive.SelectedHostID != "host-local" || !scopedLive.SelectedIsLocal || scopedLive.ReconnectHostID != "" {
		t.Fatalf("multi scoped live summary = %+v", scopedLive)
	}

	// When a remote host is syncing, AllHosts reflects connecting progress while scoping to local stays live.
	multiHostsSync := []HostState{
		multiHosts[0],
		{
			Host:          protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportSSH},
			Phase:         PhaseSyncingSeq,
			SyncLocalSeq:  999,
			SyncTargetSeq: 1000,
		},
		multiHosts[2],
	}
	allSync := BuildHostSwitcherSummary(multiEntries, multiHostsSync, "")
	if allSync.Mode != HostSwitcherModeAllHosts || allSync.Tone != HostSwitcherToneConnecting ||
		!allSync.ActiveConnecting || allSync.ConnectingHostID != "host-dev" || !allSync.SyncPercentKnown || allSync.SyncPercent != 99 {
		t.Fatalf("multi all syncing summary = %+v", allSync)
	}
	scopedLocalWhileRemoteSyncs := BuildHostSwitcherSummary(multiEntries, multiHostsSync, "host-local")
	if scopedLocalWhileRemoteSyncs.Tone != HostSwitcherToneLive || scopedLocalWhileRemoteSyncs.ActiveConnecting {
		t.Fatalf("scoped local should stay live while unrelated host syncs: %+v", scopedLocalWhileRemoteSyncs)
	}

	// All offline in AllHosts exposes first offline host for quick inline reconnect.
	allOfflineHosts := []HostState{
		{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}, Phase: PhaseDisconnected},
		{Host: protocol.HostInfo{ID: "host-dev", Name: "devbox", Mode: protocol.TransportSSH}, Phase: PhaseDisconnected},
	}
	allOffline := BuildHostSwitcherSummary(multiEntries[:2], allOfflineHosts, "")
	if allOffline.Mode != HostSwitcherModeAllHosts || allOffline.Tone != HostSwitcherToneOffline || allOffline.ReconnectHostID != "host-local" {
		t.Fatalf("multi all offline summary = %+v", allOffline)
	}
}

func TestGlobalSidebarSortScopeHostsAndWorkspaces(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	snap := StateSnapshot{
		Hosts: []HostState{
			{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}},
			{Host: protocol.HostInfo{ID: "host-remote-a", Name: "alpha", Mode: protocol.TransportSSH}},
			{Host: protocol.HostInfo{ID: "host-remote-b", Name: "beta", Mode: protocol.TransportWSS}},
			{Host: protocol.HostInfo{ID: "host-empty", Name: "zeta", Mode: protocol.TransportSSH}},
		},
		Projects: []protocol.Project{
			{ID: "proj-local-old", HostID: "host-local", Name: "local-old", SortOrder: 1, CreatedAt: t0.Add(-5 * time.Hour), UpdatedAt: t0.Add(-4 * time.Hour)},
			{ID: "proj-local-empty", HostID: "host-local", Name: "local-empty", SortOrder: 2, CreatedAt: t0.Add(-20 * time.Minute), UpdatedAt: t0.Add(-25 * time.Minute)},
			{ID: "proj-remote-a", HostID: "host-remote-a", Name: "remote-a", SortOrder: 1, CreatedAt: t0.Add(-6 * time.Hour), UpdatedAt: t0.Add(-6 * time.Hour)},
			{ID: "proj-remote-b", HostID: "host-remote-b", Name: "remote-b", SortOrder: 1, CreatedAt: t0.Add(-2 * time.Hour), UpdatedAt: t0.Add(-2 * time.Hour)},
		},
		Sessions: map[string]protocol.Session{
			"s-local": {
				ID: "s-local", ProjectID: "proj-local-old", HostID: "host-local",
				Title: "local task", CreatedAt: t0.Add(-2 * time.Hour), UpdatedAt: t0.Add(-30 * time.Minute),
			},
			// Archived session is newest, must NOT promote proj-local-old or host-local.
			"s-local-arch": {
				ID: "s-local-arch", ProjectID: "proj-local-old", HostID: "host-local",
				Title: "archived newest", Archived: true, CreatedAt: t0.Add(-1 * time.Second), UpdatedAt: t0.Add(-1 * time.Second),
			},
			// Ephemeral session is newest, must NOT promote proj-remote-b or host-remote-b.
			"s-remote-b-eph": {
				ID: "s-remote-b-eph", ProjectID: "proj-remote-b", HostID: "host-remote-b",
				Title: "ephemeral newest", Ephemeral: true, CreatedAt: t0.Add(-1 * time.Second), UpdatedAt: t0.Add(-1 * time.Second),
			},
			// Remote A has the newest UpdatedAt (even though CreatedAt is oldest),
			// AND is pinned so we verify pinned sessions still contribute to project/host aggregation.
			"s-remote-a": {
				ID: "s-remote-a", ProjectID: "proj-remote-a", HostID: "host-remote-a",
				Title: "remote-a pinned", Pinned: true, CreatedAt: t0.Add(-10 * time.Hour), UpdatedAt: t0.Add(-2 * time.Minute),
			},
			// Remote B has the newest CreatedAt (older UpdatedAt than local).
			"s-remote-b": {
				ID: "s-remote-b", ProjectID: "proj-remote-b", HostID: "host-remote-b",
				Title: "remote-b created newest", CreatedAt: t0.Add(-5 * time.Minute), UpdatedAt: t0.Add(-50 * time.Minute),
			},
		},
	}

	// Host sorting: global time desc across all hosts (local NOT pinned above newer remote).
	hostsUpdated := BuildSidebarHostScopeEntriesSorted(snap, SidebarSortUpdated)
	wantHostsUpdated := []string{"host-remote-a", "host-local", "host-remote-b", "host-empty"}
	for i, want := range wantHostsUpdated {
		if hostsUpdated[i].HostID != want {
			t.Fatalf("hostsUpdated[%d] = %q, want %q (all=%+v)", i, hostsUpdated[i].HostID, want, hostsUpdated)
		}
	}

	hostsCreated := BuildSidebarHostScopeEntriesSorted(snap, SidebarSortCreated)
	wantHostsCreated := []string{"host-remote-b", "host-local", "host-remote-a", "host-empty"}
	for i, want := range wantHostsCreated {
		if hostsCreated[i].HostID != want {
			t.Fatalf("hostsCreated[%d] = %q, want %q (all=%+v)", i, hostsCreated[i].HostID, want, hostsCreated)
		}
	}

	hostsManual := BuildSidebarHostScopeEntriesSorted(snap, SidebarSortManual)
	wantHostsManual := []string{"host-local", "host-remote-a", "host-remote-b", "host-empty"}
	for i, want := range wantHostsManual {
		if hostsManual[i].HostID != want {
			t.Fatalf("hostsManual[%d] = %q, want %q (all=%+v)", i, hostsManual[i].HostID, want, hostsManual)
		}
	}

	// Project sorting overrides manual SortOrder in updated/created modes and falls back to project timestamps.
	projUpdated := GroupSessions(snap, SidebarGroupProjects, SidebarSortUpdated, "")
	var gotProjUpdated []string
	for _, g := range projUpdated {
		if g.Kind == "project" {
			gotProjUpdated = append(gotProjUpdated, g.ProjectID)
		}
	}
	wantProjUpdated := []string{"proj-remote-a", "proj-local-empty", "proj-local-old", "proj-remote-b"}
	if strings.Join(gotProjUpdated, ",") != strings.Join(wantProjUpdated, ",") {
		t.Fatalf("projUpdated = %v, want %v", gotProjUpdated, wantProjUpdated)
	}

	projCreated := GroupSessions(snap, SidebarGroupProjects, SidebarSortCreated, "")
	var gotProjCreated []string
	for _, g := range projCreated {
		if g.Kind == "project" {
			gotProjCreated = append(gotProjCreated, g.ProjectID)
		}
	}
	wantProjCreated := []string{"proj-remote-b", "proj-local-empty", "proj-local-old", "proj-remote-a"}
	if strings.Join(gotProjCreated, ",") != strings.Join(wantProjCreated, ",") {
		t.Fatalf("projCreated = %v, want %v", gotProjCreated, wantProjCreated)
	}

	// Manual mode honors SortOrder (1 before 2).
	projManual := append([]protocol.Project(nil), snap.Projects...)
	SortProjectsBySidebarOrder(projManual, nil, SidebarSortManual)
	if projManual[0].SortOrder != 1 || projManual[len(projManual)-1].ID != "proj-local-empty" {
		t.Fatalf("projManual unexpected: %+v", projManual)
	}

	// Manual sort order is valid and included in AllSidebarSortOrders.
	if !IsValidSidebarSortOrder("manual") || NormalizeSidebarSortOrder("MANUAL") != SidebarSortManual {
		t.Fatal("expected manual recognized as valid SidebarSortOrder")
	}
}
