package gui

import (
	"testing"

	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestColleaguePhasePresentationBackground(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	spec := app.currentTheme()
	zh := locales.In("zh-CN")
	en := locales.In("en-US")
	dispatched := client.ActivityItem{
		ID:     "sub-bg-1",
		Status: "done",
		Collab: &client.SubagentCollab{Phase: "dispatched"},
	}

	if isSubagentLive(dispatched, false) {
		t.Fatal("expected dispatched subagent with turnActive=false to remain non-live")
	}

	zhLabel, zhCol := colleaguePhasePresentation(zh, spec, dispatched, false, true)
	if zhLabel != zh.CollabPhaseBackground() || zhLabel != "后台运行中" {
		t.Fatalf("zh background label = %q, want %q", zhLabel, "后台运行中")
	}
	enLabel, enCol := colleaguePhasePresentation(en, spec, dispatched, false, true)
	if enLabel != en.CollabPhaseBackground() || enLabel != "In background" {
		t.Fatalf("en background label = %q, want %q", enLabel, "In background")
	}
	if zhCol != spec.Tokens.StatusBackground || enCol != spec.Tokens.StatusBackground {
		t.Fatalf("background color = (%v, %v), want StatusBackground (%v)", zhCol, enCol, spec.Tokens.StatusBackground)
	}
	if zhCol == spec.Tokens.StatusApproval {
		t.Fatal("background phase must not use alarm StatusApproval color")
	}

	zhHanded, _ := colleaguePhasePresentation(zh, spec, dispatched, false, false)
	if zhHanded != zh.CollabPhaseDispatched() || zhHanded != "已交接" {
		t.Fatalf("zh handed off label = %q, want %q", zhHanded, "已交接")
	}
	enHanded, _ := colleaguePhasePresentation(en, spec, dispatched, false, false)
	if enHanded != en.CollabPhaseDispatched() || enHanded != "Handed off" {
		t.Fatalf("en handed off label = %q, want %q", enHanded, "Handed off")
	}
}

func TestActiveSubagentsForThreadBackgroundWaiting(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	th := &threadItem{
		ID:                  "sess-bg-1",
		ProjectID:           "proj-1",
		Status:              protocol.SessionIdle,
		BackgroundSubagents: 1,
		Messages: []*timelineMessage{
			{
				ID:     1,
				Role:   protocol.RoleAssistant,
				TurnID: "t1",
				Done:   true,
				Activity: client.ActivitySummary{
					SubagentCount: 1,
					Items: []client.ActivityItem{
						{
							ID:       "sa-old",
							TurnID:   "t1",
							Seq:      1,
							Category: client.ActivityCategorySubagent,
							Title:    "Old Worker",
							Status:   "done",
							Collab:   &client.SubagentCollab{Phase: "dispatched", DisplayName: "Old Worker"},
						},
					},
				},
			},
			{
				ID:     2,
				Role:   protocol.RoleAssistant,
				TurnID: "t2",
				Done:   true,
				Activity: client.ActivitySummary{
					SubagentCount: 1,
					Items: []client.ActivityItem{
						{
							ID:       "sa-latest",
							TurnID:   "t2",
							Seq:      2,
							Category: client.ActivityCategorySubagent,
							Title:    "Latest Worker",
							Status:   "done",
							Collab:   &client.SubagentCollab{Phase: "dispatched", DisplayName: "Latest Worker"},
						},
					},
				},
			},
		},
	}

	items := app.activeSubagentsForThread(th)
	if len(items) != 1 {
		t.Fatalf("expected 1 background-waiting subagent, got %d (%+v)", len(items), items)
	}
	if items[0].SourceItemID != "sa-latest" {
		t.Fatalf("expected latest turn item sa-latest, got %q", items[0].SourceItemID)
	}
	if !items[0].BackgroundWaiting {
		t.Fatal("expected BackgroundWaiting=true when BackgroundSubagents > 0")
	}
	rollup := app.parentSubagentRollup(th)
	if rollup.Count != 1 || rollup.BackgroundCount != 1 {
		t.Fatalf("unexpected rollup: %+v", rollup)
	}

	// Clearing BackgroundSubagents hides the dispatched card immediately (including stale pool cache).
	th.BackgroundSubagents = 0
	app.activeSubagentsByParent[th.ID] = []client.ActiveSubagentItem{
		{
			ID:                "item:sa-latest",
			SourceItemID:      "sa-latest",
			Title:             "Latest Worker",
			BackgroundWaiting: true,
		},
	}
	if got := app.activeSubagentsForThread(th); len(got) != 0 {
		t.Fatalf("expected 0 items when BackgroundSubagents == 0, got %+v", got)
	}
}

func TestFormatSubagentAndBackgroundTraySummaries(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	m := app.msgs()

	singleBG := []client.ActiveSubagentItem{
		{ID: "item:1", Title: "Researcher", BackgroundWaiting: true},
	}
	if got, waiting := formatSubagentTraySummary(app, singleBG); waiting != 0 || got != m.SubagentTrayBackgroundSingle("Researcher") {
		t.Fatalf("single bg summary = (%q, %d), want (%q, 0)", got, waiting, m.SubagentTrayBackgroundSingle("Researcher"))
	}

	manyBG := []client.ActiveSubagentItem{
		{ID: "item:1", Title: "Researcher", BackgroundWaiting: true},
		{ID: "item:2", Title: "Reviewer", BackgroundWaiting: true},
	}
	if got, waiting := formatSubagentTraySummary(app, manyBG); waiting != 0 || got != m.SubagentTrayBackgroundMany(2, "Researcher") {
		t.Fatalf("many bg summary = (%q, %d), want (%q, 0)", got, waiting, m.SubagentTrayBackgroundMany(2, "Researcher"))
	}

	singleActive := []client.ActiveSubagentItem{
		{ID: "item:1", Title: "Researcher", BackgroundWaiting: false},
	}
	if got, waiting := formatSubagentTraySummary(app, singleActive); waiting != 0 || got != m.SubagentTrayRunningSingle("Researcher") {
		t.Fatalf("single active summary = (%q, %d), want (%q, 0)", got, waiting, m.SubagentTrayRunningSingle("Researcher"))
	}

	// Background tools only (no subagent items loaded).
	thTool1 := &threadItem{ID: "s-tool-1", Status: protocol.SessionIdle, BackgroundTools: 1}
	if !app.shouldShowSubagentTray(thTool1) {
		t.Fatal("expected tray to show when BackgroundTools == 1")
	}
	if got, waiting, bgOnly := formatBackgroundTraySummary(app, thTool1, nil); got != m.BgToolsTraySingle() || waiting != 0 || !bgOnly {
		t.Fatalf("tool1 summary = (%q, %d, %t), want (%q, 0, true)", got, waiting, bgOnly, m.BgToolsTraySingle())
	}

	thTool3 := &threadItem{ID: "s-tool-3", Status: protocol.SessionIdle, BackgroundTools: 3}
	if got, waiting, bgOnly := formatBackgroundTraySummary(app, thTool3, nil); got != m.BgToolsTrayMany(3) || waiting != 0 || !bgOnly {
		t.Fatalf("tool3 summary = (%q, %d, %t), want (%q, 0, true)", got, waiting, bgOnly, m.BgToolsTrayMany(3))
	}

	// Unloaded background subagents fallback badge.
	thSub2 := &threadItem{ID: "s-sub-2", Status: protocol.SessionIdle, BackgroundSubagents: 2}
	if got, waiting, bgOnly := formatBackgroundTraySummary(app, thSub2, nil); got != m.SidebarSubagentRunningBadge(2) || waiting != 0 || !bgOnly {
		t.Fatalf("sub2 summary = (%q, %d, %t), want (%q, 0, true)", got, waiting, bgOnly, m.SidebarSubagentRunningBadge(2))
	}

	// Tray signature changes with BackgroundTools, BackgroundSubagents, and BackgroundWaiting.
	sig1 := app.activeSubagentsTraySignature(thTool1, nil)
	sig3 := app.activeSubagentsTraySignature(thTool3, nil)
	if sig1 == 0 || sig3 == 0 || sig1 == sig3 {
		t.Fatalf("expected distinct non-zero signatures for BackgroundTools 1 vs 3, got %d vs %d", sig1, sig3)
	}
	sigItemBG := app.activeSubagentsTraySignature(thSub2, singleBG)
	sigItemFG := app.activeSubagentsTraySignature(thSub2, singleActive)
	if sigItemBG == sigItemFG {
		t.Fatal("expected tray signature to change when BackgroundWaiting changes")
	}

	// Stopped/archived/error threads suppress background tray visibility.
	for _, tc := range []*threadItem{
		{ID: "arch", Archived: true, BackgroundTools: 1},
		{ID: "stop", Status: protocol.SessionStopped, BackgroundTools: 1},
		{ID: "err", Status: protocol.SessionError, BackgroundSubagents: 1},
	} {
		if app.shouldShowSubagentTray(tc) {
			t.Fatalf("expected tray hidden for thread %s", tc.ID)
		}
	}

	// Metadata change detection covers background counts.
	thMeta := &threadItem{ID: "m1", Status: protocol.SessionIdle}
	sideBefore := captureSidebarThreadMeta(thMeta)
	tlBefore := captureActiveThreadMeta(thMeta).timeline
	thMeta.BackgroundTools = 2
	if captureSidebarThreadMeta(thMeta) == sideBefore {
		t.Fatal("expected sidebarThreadMeta to detect BackgroundTools change")
	}
	if captureActiveThreadMeta(thMeta).timeline == tlBefore {
		t.Fatal("expected activeThreadTimelineMeta to detect BackgroundTools change")
	}
}
