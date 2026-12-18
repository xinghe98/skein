package gui

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestActiveSubagentsParentIdleEphemeralRunningInspectAndReturn(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	const parentID = "sess-parent-subagent"
	const childID = "sess-eph-agy-1"

	parentMsg := &timelineMessage{
		ID:      10,
		Role:    protocol.RoleAssistant,
		Content: "Delegated the architecture audit to Antigravity.",
		Done:    true,
		WorkLogEntries: []protocol.WorkLogPayload{
			{
				EntryID: "wl-spawn-1",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "Antigravity Auditor",
				Summary: "Spawned cross-harness audit",
				Status:  "running",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID:  childID,
					Role:            "review",
					Harness:         protocol.HarnessAntigravity,
					Model:           "gemini-3-pro",
					ReasoningEffort: "high",
					Ephemeral:       true,
					Prompt:          "Audit desktop sidebar and tray.",
				},
			},
			{
				EntryID: "wl-wait-2",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "Antigravity Auditor",
				Summary: "Checking live audit progress",
				Status:  "running",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID:  childID,
					Role:            "review",
					Harness:         protocol.HarnessAntigravity,
					Model:           "gemini-3-pro",
					ReasoningEffort: "high",
					Ephemeral:       true,
				},
			},
		},
	}
	populateMessageActivity(parentMsg)

	parent := &threadItem{
		ID:              parentID,
		ProjectID:       "proj-tray",
		ProjectName:     "skein",
		HostID:          "host-local",
		HostCapsule:     "local",
		BranchName:      "main",
		Title:           "Parent Coordinator",
		Harness:         protocol.HarnessDroid,
		LastTurnHarness: protocol.HarnessDroid,
		Status:          protocol.SessionIdle,
		CreatedAt:       now,
		UpdatedAt:       now,
		Messages:        []*timelineMessage{parentMsg},
	}
	ephChild := &threadItem{
		ID:              childID,
		ProjectID:       "proj-tray",
		ProjectName:     "skein",
		HostID:          "host-local",
		HostCapsule:     "local",
		ParentSessionID: parentID,
		BranchName:      "main",
		Title:           "Antigravity Auditor",
		Harness:         protocol.HarnessAntigravity,
		LastTurnHarness: protocol.HarnessAntigravity,
		ModelLabel:      "gemini-3-pro",
		ReasoningEffort: "high",
		Role:            "review",
		Ephemeral:       true,
		Status:          protocol.SessionRunning,
		CreatedAt:       now.Add(time.Second),
		UpdatedAt:       now.Add(2 * time.Second),
		Messages: []*timelineMessage{
			{
				ID:      201,
				Role:    protocol.RoleAssistant,
				Content: "Inspecting sidebar status rollups...",
				Done:    false,
			},
		},
	}

	app.projects = []*projectGroup{
		{
			ID:            "proj-tray",
			HostID:        "host-local",
			Name:          "skein",
			HostCapsule:   "local",
			DefaultBranch: "main",
			Threads:       []*threadItem{parent},
		},
	}
	app.ephemeralThreads[childID] = ephChild
	app.activeSubagentsByParent[parentID] = []client.ActiveSubagentItem{
		{
			ID:              "sess:" + childID,
			ChildSessionID:  childID,
			HostID:          "host-local",
			Title:           "Antigravity Auditor",
			Harness:         protocol.HarnessAntigravity,
			Model:           "gemini-3-pro",
			ReasoningEffort: "high",
			Role:            "review",
			Ephemeral:       true,
			ActivityDetail:  "Inspecting sidebar status rollups",
			StartedAtMs:     now.Add(time.Second).UnixMilli(),
			UpdatedAtMs:     now.Add(2 * time.Second).UnixMilli(),
			SourceItemID:    "wl-wait-2",
		},
	}
	app.activeThreadID = parentID
	app.sidebarView = string(client.SidebarGroupProjects)
	app.rebuildFlatThreads()

	// 1. Parent's OWN running state stays strictly false (composer remains Send-ready!).
	if app.isThreadRunning(parent) {
		t.Fatal("expected app.isThreadRunning(parent) == false while only child subagent runs")
	}

	// 2. Active subagents are deduplicated to 1 item even with 2 parent colleague entries for childID.
	active := app.activeSubagentsForThread(parent)
	if len(active) != 1 {
		t.Fatalf("expected 1 deduplicated active subagent, got %d: %+v", len(active), active)
	}
	if active[0].ChildSessionID != childID {
		t.Fatalf("expected ChildSessionID=%q, got %q", childID, active[0].ChildSessionID)
	}

	// 3. Sidebar dot & classification roll up Working while parent is idle.
	if dot := app.threadStatusDot(parent); dot != client.SessionCardDotWorking {
		t.Fatalf("threadStatusDot(parent) = %v, want SessionCardDotWorking", dot)
	}
	if !isSidebarWorkingThread(app, parent) {
		t.Fatal("expected parent with running child subagent to classify as sidebar working")
	}
	working, _, _ := classifySidebarThreads(app, app.flatThreads)
	if len(working) != 1 || working[0].ID != parentID {
		t.Fatalf("expected parent in sidebar working tier, got %+v", working)
	}

	// 4. Headless render: pinned tray + sidebar colleague badge mount without panic.
	tt := ui.NewTester(app.View, 1380, 900)
	if !tt.HasText("Colleague running · Antigravity Auditor") {
		t.Fatalf("expected pinned ActiveSubagentsTray summary; texts=%v", tt.Texts())
	}
	if !tt.HasText("1 colleague") {
		t.Fatalf("expected sidebar running colleague badge; texts=%v", tt.Texts())
	}

	// Expand tray and verify Inspect action + model/detail line mount cleanly.
	app.subagentTrayExpanded = true
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("Inspect") {
		t.Fatalf("expected Inspect CTA inside expanded ActiveSubagentsTray; texts=%v", tt.Texts())
	}
	if !tt.HasText("gemini-3-pro · high · Inspecting sidebar status rollups") {
		t.Fatalf("expected model·effort·detail line in expanded tray; texts=%v", tt.Texts())
	}

	// Expand colleague ledger drawer in parent timeline and verify Inspect CTA next to Copy Transcript.
	app.activityItemExpanded[activityDetailKey(parentMsg.toolFoldKey(), "wl-spawn-1")] = true
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("Copy transcript") {
		t.Fatalf("expected colleague ledger drawer expanded; texts=%v", tt.Texts())
	}
	// Verify colleague ledger drawer renders its own Inspect CTA (in addition to the tray's).
	app.subagentTrayExpanded = false
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("Inspect") {
		t.Fatalf("expected Inspect CTA in colleague ledger drawer header even when tray is collapsed; texts=%v", tt.Texts())
	}

	// Re-expand tray, then switch to ephemeral child and verify subagentTrayExpanded resets to false.
	app.subagentTrayExpanded = true
	if !app.openChildSubagentThread(childID) {
		t.Fatal("expected openChildSubagentThread(childID) to return true")
	}
	if app.subagentTrayExpanded {
		t.Fatal("expected subagentTrayExpanded reset to false when switching into ephemeral child")
	}
	if cur := app.activeThread(); cur == nil || cur.ID != childID {
		t.Fatalf("expected activeThread=%q, got %+v", childID, cur)
	}
	if len(app.flatThreads) != 1 || app.flatThreads[0].ID != parentID {
		t.Fatalf("ephemeral child must not pollute flatThreads; got %+v", app.flatThreads)
	}
	if len(app.projects[0].Threads) != 1 || app.projects[0].Threads[0].ID != parentID {
		t.Fatalf("ephemeral child must not pollute pg.Threads; got %+v", app.projects[0].Threads)
	}

	tt.Frame()
	if !tt.HasText("Viewing live colleague · Antigravity Auditor") {
		t.Fatalf("expected viewing ephemeral banner; texts=%v", tt.Texts())
	}
	if !tt.HasText("Back to parent") {
		t.Fatalf("expected Back to parent button; texts=%v", tt.Texts())
	}
	if !tt.HasText("Inspecting sidebar status rollups...") {
		t.Fatalf("expected ephemeral child timeline content rendered; texts=%v", tt.Texts())
	}

	// 6. Return to parent clears viewingEphemeralThread and banner.
	app.returnFromEphemeralThread()
	if cur := app.activeThread(); cur == nil || cur.ID != parentID {
		t.Fatalf("expected returnFromEphemeralThread to restore parent %q, got %+v", parentID, cur)
	}
	if app.viewingEphemeralThread != nil {
		t.Fatal("expected viewingEphemeralThread == nil after returning to parent")
	}
	tt.Frame()
	if tt.HasText("Viewing live colleague · Antigravity Auditor") {
		t.Fatalf("expected ephemeral viewing banner dismissed after returning; texts=%v", tt.Texts())
	}
}

func TestActiveSubagentsWaitingApprovalOrderingAndSettlingClearsGhosts(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	const parentID = "sess-parent-appr"
	const childRunID = "sess-child-running"
	const childApprID = "sess-child-approval"

	parentMsg := &timelineMessage{
		ID:      20,
		Role:    protocol.RoleAssistant,
		Content: "Running two background subagents.",
		Done:    true,
		WorkLogEntries: []protocol.WorkLogPayload{
			{
				EntryID: "wl-run",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "Fast Researcher",
				Summary: "Scanning repo",
				Status:  "running",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID: childRunID,
					Harness:        protocol.HarnessOpenCode,
					Ephemeral:      true,
				},
			},
			{
				EntryID: "wl-appr",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "Patch Applier",
				Summary: "Waiting to run git apply",
				Status:  "running",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID: childApprID,
					Harness:        protocol.HarnessCodex,
					Ephemeral:      true,
				},
			},
		},
	}
	populateMessageActivity(parentMsg)

	parent := &threadItem{
		ID:          parentID,
		ProjectID:   "proj-appr",
		ProjectName: "skein",
		HostID:      "host-local",
		Title:       "Parent With Approval Child",
		Harness:     protocol.HarnessCodex,
		Status:      protocol.SessionIdle,
		CreatedAt:   now,
		UpdatedAt:   now,
		Messages:    []*timelineMessage{parentMsg},
	}
	childRun := &threadItem{
		ID:              childRunID,
		ProjectID:       "proj-appr",
		HostID:          "host-local",
		ParentSessionID: parentID,
		Title:           "Fast Researcher",
		Harness:         protocol.HarnessOpenCode,
		Ephemeral:       true,
		Status:          protocol.SessionRunning,
		CreatedAt:       now.Add(2 * time.Second),
		UpdatedAt:       now.Add(10 * time.Second), // newer than childAppr, yet childAppr must sort first!
	}
	childAppr := &threadItem{
		ID:              childApprID,
		ProjectID:       "proj-appr",
		HostID:          "host-local",
		ParentSessionID: parentID,
		Title:           "Patch Applier",
		Harness:         protocol.HarnessCodex,
		Ephemeral:       true,
		Status:          protocol.SessionWaitingApproval,
		PendingApproval: &protocol.ApprovalRequest{
			ApprovalID: "appr-child-1",
			SessionID:  childApprID,
			Command:    "git apply fix.patch",
		},
		CreatedAt: now.Add(time.Second),
		UpdatedAt: now.Add(3 * time.Second),
	}

	app.projects = []*projectGroup{
		{
			ID:      "proj-appr",
			HostID:  "host-local",
			Name:    "skein",
			Threads: []*threadItem{parent},
		},
	}
	app.ephemeralThreads[childRunID] = childRun
	app.ephemeralThreads[childApprID] = childAppr
	app.activeThreadID = parentID
	app.rebuildFlatThreads()

	// 1. Approval-waiting child sorts FIRST and rolls up SessionCardDotNeedsInput on parent.
	items := app.activeSubagentsForThread(parent)
	if len(items) != 2 {
		t.Fatalf("expected 2 active subagents, got %d: %+v", len(items), items)
	}
	if !items[0].WaitingApproval || items[0].ChildSessionID != childApprID {
		t.Fatalf("expected approval-waiting child %q sorted first, got %+v", childApprID, items)
	}
	if dot := app.threadStatusDot(parent); dot != client.SessionCardDotNeedsInput {
		t.Fatalf("threadStatusDot(parent) = %v, want SessionCardDotNeedsInput", dot)
	}
	if !app.threadNeedsAttention(parent) {
		t.Fatal("expected threadNeedsAttention(parent) == true while child awaits approval")
	}
	if b := app.effectiveThreadStatusBucket(parent); b != "needs_you" {
		t.Fatalf("effectiveThreadStatusBucket(parent) = %q, want needs_you", b)
	}

	tt := ui.NewTester(app.View, 1380, 900)
	if !tt.HasText("2 colleagues active · 1 need approval") {
		t.Fatalf("expected multi-approval tray summary; texts=%v", tt.Texts())
	}
	if !tt.HasText("Review") {
		t.Fatalf("expected quick Review CTA on collapsed approval tray; texts=%v", tt.Texts())
	}

	// 2. Both children settle to SessionIdle even though parent WorkLogEntries still say Status:"running".
	//    Zero ghost items must remain and parent dot must clear Working/NeedsInput immediately.
	childAppr.PendingApproval = nil
	childAppr.Status = protocol.SessionIdle
	childRun.Status = protocol.SessionIdle
	app.activeSubagentsByParent = make(map[string][]client.ActiveSubagentItem)
	app.notifySidebar()
	app.notifyTimeline()

	if remaining := app.activeSubagentsForThread(parent); len(remaining) != 0 {
		t.Fatalf("expected settled children to leave 0 active subagents despite lagging worklog, got %+v", remaining)
	}
	if dot := app.threadStatusDot(parent); dot != client.SessionCardDotNone {
		t.Fatalf("expected parent dot cleared to SessionCardDotNone after children settled, got %v", dot)
	}
	if isSidebarWorkingThread(app, parent) {
		t.Fatal("expected parent no longer sidebar working after children settled")
	}

	tt.Frame()
	if tt.HasText("colleagues active") || tt.HasText("Colleague running") {
		t.Fatalf("expected tray hidden after all children settled; texts=%v", tt.Texts())
	}
}

func TestActiveSubagentInHarnessLocateExpandsAndFocusesMessage(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	msg0 := &timelineMessage{
		ID:      1,
		Role:    protocol.RoleAssistant,
		Content: "Running in-harness research subagent.",
		Done:    false,
		WorkLogEntries: []protocol.WorkLogPayload{
			{
				EntryID: "wl-inharness-1",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "In-Harness Researcher",
				Summary: "Searching codebase symbols",
				Status:  "running",
			},
		},
	}
	populateMessageActivity(msg0)
	msg1 := &timelineMessage{
		ID:      2,
		Role:    protocol.RoleAssistant,
		Content: "Later assistant message.",
		Done:    true,
	}

	parent := &threadItem{
		ID:          "sess-inharness",
		ProjectID:   "proj-inharness",
		ProjectName: "skein",
		HostID:      "host-local",
		Title:       "In-Harness Parent",
		Harness:     protocol.HarnessAntigravity,
		Status:      protocol.SessionIdle,
		CreatedAt:   now,
		UpdatedAt:   now,
		Messages:    []*timelineMessage{msg0, msg1},
	}
	app.projects = []*projectGroup{
		{
			ID:      "proj-inharness",
			HostID:  "host-local",
			Name:    "skein",
			Threads: []*threadItem{parent},
		},
	}
	app.activeThreadID = parent.ID
	app.setFocusedMsgIdx(1)
	app.rebuildFlatThreads()

	items := app.activeSubagentsForThread(parent)
	if len(items) != 1 || items[0].ChildSessionID != "" || items[0].SourceItemID != "wl-inharness-1" {
		t.Fatalf("expected 1 pure in-harness active subagent, got %+v", items)
	}

	// Render expanded tray and confirm Locate CTA is shown (not Inspect).
	app.subagentTrayExpanded = true
	tt := ui.NewTester(app.View, 1380, 900)
	if !tt.HasText("Locate") {
		t.Fatalf("expected Locate CTA for pure in-harness subagent; texts=%v", tt.Texts())
	}

	if !app.locateSubagentInTimeline(parent, "wl-inharness-1", "") {
		t.Fatal("expected locateSubagentInTimeline to match msg0")
	}
	if app.focusedMsgIdx != 0 {
		t.Fatalf("expected focusedMsgIdx=0 after locate, got %d", app.focusedMsgIdx)
	}
	if !app.activityItemExpanded[activityDetailKey(msg0.toolFoldKey(), "wl-inharness-1")] {
		t.Fatal("expected colleague ledger expanded after locateSubagentInTimeline")
	}
}

func TestLivePoolSyncEphemeralSubagentVisibilityAndRemoval(t *testing.T) {
	baseTS := time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)
	const hostID = "host-live-subagent"

	mock := &desktopRolesMockServer{
		customSessions: []protocol.Session{
			{
				ID:        "sess-parent-live",
				ProjectID: "proj-1",
				HostID:    hostID,
				Title:     "Live Parent",
				Harness:   protocol.HarnessDroid,
				Status:    protocol.SessionIdle,
				CreatedAt: baseTS,
				UpdatedAt: baseTS.Add(2 * time.Second),
			},
			{
				ID:              "sess-eph-live",
				ProjectID:       "proj-1",
				HostID:          hostID,
				ParentSessionID: "sess-parent-live",
				Title:           "Live Antigravity Worker",
				Harness:         protocol.HarnessAntigravity,
				Model:           "gemini-3-pro",
				Role:            "review",
				Ephemeral:       true,
				Status:          protocol.SessionRunning,
				CreatedAt:       baseTS.Add(time.Second),
				UpdatedAt:       baseTS.Add(3 * time.Second),
			},
		},
	}
	wsURL := mock.start(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "subagent-devbox",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-subagent-live"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	app.SyncFromPool()
	tt.Frame()

	// Ephemeral child is in app.ephemeralThreads, NOT in flatThreads or pg.Threads.
	if _, ok := app.ephemeralThreads["sess-eph-live"]; !ok {
		t.Fatal("expected sess-eph-live synced into app.ephemeralThreads")
	}
	for _, th := range app.flatThreads {
		if th.ID == "sess-eph-live" {
			t.Fatalf("ephemeral child leaked into flatThreads: %+v", th)
		}
	}

	parent := app.threadByID("sess-parent-live")
	if parent == nil {
		t.Fatal("missing projected parent thread")
	}
	if app.isThreadRunning(parent) {
		t.Fatal("expected parent own running state false")
	}
	if dot := app.threadStatusDot(parent); dot != client.SessionCardDotWorking {
		t.Fatalf("expected parent dot Working from live pool sync, got %v", dot)
	}
	if !tt.HasText("Colleague running · Live Antigravity Worker") {
		t.Fatalf("expected pinned tray after live pool sync; texts=%v", tt.Texts())
	}

	// Open the live ephemeral child and verify banner mounts cleanly.
	if !app.openChildSubagentThread("sess-eph-live") {
		t.Fatal("expected openChildSubagentThread(sess-eph-live) to succeed")
	}
	tt.Frame()
	if !tt.HasText("Viewing live colleague · Live Antigravity Worker") {
		t.Fatalf("expected viewing ephemeral banner after live inspect; texts=%v", tt.Texts())
	}

	// Push live events for the inspected ephemeral child (message + approval request) and verify
	// viewingEphemeralThread streams messages, status, and pending approval in real time.
	pushEvent := func(ev protocol.EventEnvelope) {
		t.Helper()
		mock.mu.Lock()
		c := mock.conn
		mock.mu.Unlock()
		if c == nil {
			t.Fatal("mock server has no active connection")
		}
		notif, err := protocol.NewNotification(protocol.NotifyEvent, ev)
		if err != nil {
			t.Fatalf("NewNotification: %v", err)
		}
		raw, _ := json.Marshal(notif)
		if err := c.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatalf("write live event: %v", err)
		}
	}
	msgPayload, _ := json.Marshal(protocol.MessageCompletedPayload{
		MessageID: "asst-eph-1",
		Role:      protocol.RoleAssistant,
		Content:   "Audited sidebar rollup — requesting git apply approval.",
	})
	pushEvent(protocol.EventEnvelope{
		Seq:       1,
		SessionID: "sess-eph-live",
		TurnID:    "turn-eph-1",
		Type:      protocol.EventMessageCompleted,
		Timestamp: baseTS.Add(4 * time.Second),
		Payload:   msgPayload,
	})
	apprPayload, _ := json.Marshal(protocol.ApprovalRequest{
		ApprovalID: "appr-eph-live-1",
		SessionID:  "sess-eph-live",
		TurnID:     "turn-eph-1",
		Kind:       protocol.ApprovalCommand,
		Command:    "git apply fix.patch",
	})
	pushEvent(protocol.EventEnvelope{
		Seq:       2,
		SessionID: "sess-eph-live",
		TurnID:    "turn-eph-1",
		Type:      protocol.EventApprovalRequested,
		Timestamp: baseTS.Add(5 * time.Second),
		Payload:   apprPayload,
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.SyncFromPool()
		tt.Frame()
		if app.viewingEphemeralThread != nil &&
			app.viewingEphemeralThread.PendingApproval != nil &&
			app.viewingEphemeralThread.Status == protocol.SessionWaitingApproval &&
			len(app.viewingEphemeralThread.Messages) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if app.viewingEphemeralThread == nil ||
		app.viewingEphemeralThread.Status != protocol.SessionWaitingApproval ||
		app.viewingEphemeralThread.PendingApproval == nil {
		t.Fatalf("expected viewingEphemeralThread refreshed with live approval in real time, got %+v", app.viewingEphemeralThread)
	}
	if !tt.HasText("Audited sidebar rollup — requesting git apply approval.") {
		t.Fatalf("expected live streamed message in viewingEphemeralThread; texts=%v", tt.Texts())
	}

	// Simulate ephemeral session deletion from daemon; next SyncFromPool must fall back cleanly to parent.
	mock.mu.Lock()
	mock.customSessions = mock.customSessions[:1]
	mock.mu.Unlock()
	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("re-HydrateHostWorkspace: %v", err)
	}
	app.SyncFromPool()
	tt.Frame()

	if app.viewingEphemeralThread != nil {
		t.Fatal("expected viewingEphemeralThread cleared after ephemeral session disappeared")
	}
	if cur := app.activeThread(); cur == nil || cur.ID != "sess-parent-live" {
		t.Fatalf("expected fallback to parent sess-parent-live, got %+v", cur)
	}
}
