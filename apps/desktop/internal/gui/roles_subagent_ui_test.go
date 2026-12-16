package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestOptionASessionCardLastTurnHarnessPlacementAndReactivity(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. Unit check: effectiveLastTurnHarness fallback & bilingual tooltip copy.
	th := &threadItem{
		ID:      "sess-last-turn-check",
		Harness: protocol.HarnessCodex,
	}
	if got := th.effectiveLastTurnHarness(); got != protocol.HarnessCodex {
		t.Fatalf("effectiveLastTurnHarness fallback = %q, want %q", got, protocol.HarnessCodex)
	}
	if tip := app.threadLastTurnHarnessTooltip(th); tip != "Last turn: Codex" {
		t.Fatalf("en-US same-harness tooltip = %q, want %q", tip, "Last turn: Codex")
	}

	th.LastTurnHarness = protocol.HarnessOMP
	if got := th.effectiveLastTurnHarness(); got != protocol.HarnessOMP {
		t.Fatalf("effectiveLastTurnHarness explicit = %q, want %q", got, protocol.HarnessOMP)
	}
	if tip := app.threadLastTurnHarnessTooltip(th); tip != "Last turn: OMP · Next: Codex" {
		t.Fatalf("en-US split-harness tooltip = %q, want %q", tip, "Last turn: OMP · Next: Codex")
	}

	app.localeOverride = "zh-CN"
	if tip := app.threadLastTurnHarnessTooltip(th); tip != "上一轮：OMP · 下轮：Codex" {
		t.Fatalf("zh-CN split-harness tooltip = %q, want %q", tip, "上一轮：OMP · 下轮：Codex")
	}
	th.LastTurnHarness = ""
	if tip := app.threadLastTurnHarnessTooltip(th); tip != "上一轮：Codex" {
		t.Fatalf("zh-CN fallback tooltip = %q, want %q", tip, "上一轮：Codex")
	}
	app.localeOverride = "en-US"

	// 2. Render sidebar in Projects mode (2-line card) and verify Option A reactivity
	//    when LastTurnHarness changes without changing Harness, plus ephemeral filtering.
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	mainTh := &threadItem{
		ID:              "sess-opt-a-main",
		ProjectID:       "proj-opt-a",
		ProjectName:     "alpha",
		HostID:          "host-local",
		HostCapsule:     "local",
		BranchName:      "feat/roles",
		Title:           "Option A Sidebar Card",
		Harness:         protocol.HarnessCodex,
		LastTurnHarness: protocol.HarnessCodex,
		Status:          protocol.SessionIdle,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	ephemeralTh := &threadItem{
		ID:          "sess-opt-a-ephemeral",
		ProjectID:   "proj-opt-a",
		ProjectName: "alpha",
		HostID:      "host-local",
		HostCapsule: "local",
		BranchName:  "feat/roles",
		Title:       "Hidden Ephemeral Subagent",
		Harness:     protocol.HarnessOpenCode,
		Role:        "task",
		Ephemeral:   true,
		Status:      protocol.SessionStopped,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	app.projects = []*projectGroup{
		{
			ID:            "proj-opt-a",
			HostID:        "host-local",
			Name:          "alpha",
			HostCapsule:   "local",
			DefaultBranch: "main",
			Threads:       []*threadItem{mainTh, ephemeralTh},
		},
	}
	app.activeThreadID = mainTh.ID
	app.sidebarView = string(client.SidebarGroupProjects)
	app.rebuildFlatThreads()

	if len(app.flatThreads) != 1 || app.flatThreads[0].ID != mainTh.ID {
		t.Fatalf("expected ephemeral thread filtered from flatThreads, got %d items", len(app.flatThreads))
	}

	tt := ui.NewTester(app.View, 1380, 860)
	if tt.HasText("Hidden Ephemeral Subagent") {
		t.Fatalf("ephemeral thread must never leak into sidebar; texts=%v", tt.Texts())
	}
	if !tt.HasText("Option A Sidebar Card") || !tt.HasText("Codex") {
		t.Fatalf("expected Option A card and Codex last-turn logo; texts=%v", tt.Texts())
	}

	// Verify geometry: left-aligned last-turn harness logo sits at the left edge of Line 1
	// (immediately after the tree connector, left of the indented branch line and above it).
	rowAcc, okRow := tt.AccessByRole(ui.RoleButton, "Option A Sidebar Card")
	if !okRow {
		t.Fatalf("missing accessible button for Option A Sidebar Card")
	}
	if rowAcc.Bounds.W <= 0 || rowAcc.Bounds.H <= 0 {
		t.Fatalf("unexpected Option A row bounds: %+v", rowAcc.Bounds)
	}
	logoRect, okLogo := tt.Find("Codex")
	branchRect, okBranch := tt.Find("feat/roles")
	if !okLogo || !okBranch {
		t.Fatalf("expected Codex logo (%v) and branch (%v) rects", okLogo, okBranch)
	}
	wantLogoX := rowAcc.Bounds.X + sidebarTreeConnectorW
	if logoRect.X != wantLogoX {
		t.Fatalf("expected harness logo at left edge X=%.1f (row=%+v), got logo=%+v", wantLogoX, rowAcc.Bounds, logoRect)
	}
	if !(logoRect.X+logoRect.W <= branchRect.X && logoRect.Y < branchRect.Y) {
		t.Fatalf("expected harness logo on Line 1 left of indented branch: logo=%+v branch=%+v", logoRect, branchRect)
	}

	// Mutate ONLY LastTurnHarness (Codex -> OpenCode) and verify immediate reactive refresh!
	mainTh.LastTurnHarness = protocol.HarnessOpenCode
	app.notifySidebar()
	tt.Frame()
	if !tt.HasText("OpenCode") {
		t.Fatalf("expected sidebar row to reactively switch last-turn harness logo to OpenCode; texts=%v", tt.Texts())
	}

	// 2b. Multi-harness stacked icons on the left: main session's harness MUST be first (leftmost),
	// followed by secondary harnesses (e.g. task subagent Droid) overlapped cleanly on the left,
	// with the branch line indented past the full stack width and bilingual stack tooltips.
	mainTh.UsedHarnesses = []protocol.HarnessKind{protocol.HarnessDroid, protocol.HarnessOpenCode, protocol.HarnessCodex}
	if tip := app.threadLastTurnHarnessTooltip(mainTh); tip != "Main: OpenCode · Also used: Droid, Codex · Next: Codex" {
		t.Fatalf("en-US multi-harness stack tooltip = %q", tip)
	}
	app.localeOverride = "zh-CN"
	if tip := app.threadLastTurnHarnessTooltip(mainTh); tip != "主会话：OpenCode · 其他：Droid, Codex · 下轮：Codex" {
		t.Fatalf("zh-CN multi-harness stack tooltip = %q", tip)
	}
	app.localeOverride = "en-US"
	app.notifySidebar()
	tt.Frame()

	mainStackLogo, okMainStack := tt.Find("OpenCode")
	droidStackLogo, okDroidStack := tt.Find("Droid")
	codexStackLogo, okCodexStack := tt.Find("Codex")
	stackedBranchRect, okStackedBranch := tt.Find("feat/roles")
	if !okMainStack || !okDroidStack || !okCodexStack || !okStackedBranch {
		t.Fatalf("expected stacked OpenCode(%v)/Droid(%v)/Codex(%v) logos and branch(%v)",
			okMainStack, okDroidStack, okCodexStack, okStackedBranch)
	}
	if !(mainStackLogo.X < droidStackLogo.X && droidStackLogo.X < codexStackLogo.X) {
		t.Fatalf("expected main harness first (leftmost) in stack: main=%+v droid=%+v codex=%+v",
			mainStackLogo, droidStackLogo, codexStackLogo)
	}
	if !(codexStackLogo.X+codexStackLogo.W <= stackedBranchRect.X) {
		t.Fatalf("expected branch line indented past 3-icon stack: codex=%+v branch=%+v",
			codexStackLogo, stackedBranchRect)
	}
	mainTh.UsedHarnesses = nil

	// 3. Attention view with >12 settled threads -> Settled compact 1-line row also shows
	//    last-turn harness logo on the left of the title and reacts to LastTurnHarness changes.
	pg := app.projects[0]
	for i := 0; i < 14; i++ {
		pg.Threads = append(pg.Threads, &threadItem{
			ID:              fmt.Sprintf("sess-settled-a-%02d", i),
			ProjectID:       "proj-opt-a",
			ProjectName:     "alpha",
			HostID:          "host-local",
			HostCapsule:     "local",
			BranchName:      "main",
			Title:           fmt.Sprintf("Settled Card %02d", i),
			Harness:         protocol.HarnessCodex,
			LastTurnHarness: protocol.HarnessCodex,
			Status:          protocol.SessionStopped,
			CreatedAt:       now.Add(-time.Duration(i+1) * time.Minute),
			UpdatedAt:       now.Add(-time.Duration(i+1) * time.Minute),
		})
	}
	overflowTh := pg.Threads[len(pg.Threads)-1]
	overflowTh.LastTurnHarness = protocol.HarnessDroid
	app.sidebarView = string(client.SidebarGroupAttention)
	app.sidebarSettledExpanded.Set(true)
	app.rebuildFlatThreads()
	app.notifySidebar()
	tt.Frame()

	if !tt.HasText(overflowTh.Title) || !tt.HasText("Droid") {
		t.Fatalf("expected Settled compact row to render Droid last-turn harness logo; texts=%v", tt.Texts())
	}
	settledRowAcc, okSettledRow := tt.AccessByRole(ui.RoleButton, overflowTh.Title)
	settledLogoRect, okSettledLogo := tt.Find("Droid")
	if !okSettledRow || !okSettledLogo {
		t.Fatalf("expected settled row (%v) and Droid logo (%v) rects", okSettledRow, okSettledLogo)
	}
	if !rectStrictlyInside(settledLogoRect, settledRowAcc.Bounds) ||
		!(settledLogoRect.X < settledRowAcc.Bounds.X+settledRowAcc.Bounds.W/3) {
		t.Fatalf("expected settled row harness logo on left side of row: logo=%+v row=%+v", settledLogoRect, settledRowAcc.Bounds)
	}
	overflowTh.LastTurnHarness = protocol.HarnessAntigravity
	app.notifySidebar()
	tt.Frame()
	if !tt.HasText("Antigravity") {
		t.Fatalf("expected Settled compact row to reactively update last-turn harness logo to Antigravity; texts=%v", tt.Texts())
	}
}

func TestSubagentTelemetryStripRenderingAndAntiFakeData(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. Unit checks for cost formatting and anti-fake-data suppression.
	if txt, _ := formatSubagentCostUSD(nil); txt != "" {
		t.Fatalf("nil metrics must suppress cost, got %q", txt)
	}
	if txt, _ := formatSubagentCostUSD(&client.SubagentTelemetry{CostUSD: 0, CostSource: protocol.UsageCostSourceUnknown}); txt != "" {
		t.Fatalf("unknown zero cost must be suppressed, got %q", txt)
	}
	if txt, _ := formatSubagentCostUSD(&client.SubagentTelemetry{CostUSD: 0, CostSource: ""}); txt != "" {
		t.Fatalf("empty-source zero cost must be suppressed, got %q", txt)
	}
	if txt, est := formatSubagentCostUSD(&client.SubagentTelemetry{CostUSD: 0.0018, CostSource: protocol.UsageCostSourceEstimated}); txt != "~$0.0018" || !est {
		t.Fatalf("estimated small cost = (%q, %v), want (~$0.0018, true)", txt, est)
	}
	if txt, est := formatSubagentCostUSD(&client.SubagentTelemetry{CostUSD: 0.0042, CostSource: protocol.UsageCostSourceReported}); txt != "$0.0042" || est {
		t.Fatalf("reported small cost = (%q, %v), want ($0.0042, false)", txt, est)
	}
	if txt, est := formatSubagentCostUSD(&client.SubagentTelemetry{CostUSD: 0.14, CostSource: protocol.UsageCostSourceReported}); txt != "$0.14" || est {
		t.Fatalf("reported regular cost = (%q, %v), want ($0.14, false)", txt, est)
	}

	// Verify ThroughputTier color mapping across themes uses theme tokens.
	spec := app.currentTheme()
	if got := ThroughputTierColor(spec, client.ThroughputTierFast); got != spec.Tokens.StatusDone {
		t.Fatalf("ThroughputTierFast color mismatch")
	}
	if got := ThroughputTierColor(spec, client.ThroughputTierSteady); got != spec.Tokens.StatusWorking {
		t.Fatalf("ThroughputTierSteady color mismatch")
	}
	if got := ThroughputTierColor(spec, client.ThroughputTierSlow); got != spec.UI.TextMuted {
		t.Fatalf("ThroughputTierSlow color mismatch")
	}

	// 2. Render running subagent (NO metrics yet) + completed subagent (FULL metrics).
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.PendingApproval = nil

	baseTS := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	runningWL := protocol.WorkLogPayload{
		EntryID: "sa-run-1",
		TurnID:  "turn-sa-tel",
		Kind:    "subagent",
		Title:   "Task Search",
		Summary: "Scanning handler routes",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID:  "child-task-1",
			Role:            "task",
			Harness:         protocol.HarnessOpenCode,
			Model:           "deepseek-chat",
			ReasoningEffort: "low",
			Ephemeral:       true,
			Prompt:          "Find all RPC handlers touching roles.",
		},
	}
	doneWL := protocol.WorkLogPayload{
		EntryID: "sa-done-2",
		TurnID:  "turn-sa-tel",
		Kind:    "subagent",
		Title:   "Security Reviewer",
		Summary: "Audited role validation",
		Status:  "done",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID:  "child-review-2",
			Role:            "review",
			Harness:         protocol.HarnessOMP,
			Model:           "claude-sonnet-4-6",
			ReasoningEffort: "high",
			Ephemeral:       true,
			Prompt:          "Audit role validation and fallback resolution.",
			FinalReply:      "All 5 structured harnesses validated; PTY rejected cleanly.",
			DurationMs:      3400,
			ActiveStreamMs:  2800,
			TTFTMs:          600,
			TokensPerSec:    84.2,
			Usage: &protocol.TokenUsage{
				InputTokens:     3100,
				OutputTokens:    1100,
				CachedTokens:    600,
				ReasoningTokens: 200,
				CostUSD:         0.0018,
				CostSource:      protocol.UsageCostSourceEstimated,
			},
		},
	}

	msg := &timelineMessage{
		ID:             951,
		MsgKey:         "msg-sa-telemetry",
		TurnID:         "turn-sa-tel",
		Role:           protocol.RoleAssistant,
		Harness:        protocol.HarnessCodex,
		WorkLogEntries: []protocol.WorkLogPayload{runningWL, doneWL},
		Content:        "Dispatched task and review role subagents.",
		Done:           false,
	}
	populateMessageActivity(msg)
	// Ensure timestamps for running item cleanly reflect elapsed context without fake metrics.
	for i := range msg.Activity.Items {
		msg.Activity.Items[i].StartedAt = baseTS
	}

	th.Messages = []*timelineMessage{
		{ID: 950, MsgKey: "u-sa-tel", Role: protocol.RoleUser, Content: "Run role subagents", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	// Collapsed cards show harness logos + concise role/model/effort config.
	if !tt.HasText("Task Search") || !tt.HasText("task · deepseek-chat · low") {
		t.Fatalf("expected running role subagent card with 'task · deepseek-chat · low'; texts=%v", tt.Texts())
	}
	if !tt.HasText("Security Reviewer") || !tt.HasText("review · claude-sonnet-4-6") {
		t.Fatalf("expected completed role subagent card with role+model; texts=%v", tt.Texts())
	}

	// Open running subagent ledger -> MUST show config strip and MUST NOT show fake $0.00 or 0 tok/s!
	if err := tt.Click("Task Search"); err != nil {
		t.Fatalf("click Task Search card: %v", err)
	}
	if !tt.HasText("OpenCode · deepseek-chat · low") || !tt.HasText("task") {
		t.Fatalf("expected running telemetry strip to show known config 'OpenCode · deepseek-chat · low' and role 'task'; texts=%v", tt.Texts())
	}
	for _, fake := range []string{"$0.00", "0 tok/s", "0.0 tok/s", "0 tok"} {
		if tt.HasText(fake) {
			t.Fatalf("running subagent with nil metrics must NEVER display fake placeholder %q; texts=%v", fake, tt.Texts())
		}
	}

	// Open completed subagent ledger -> renders full Run Telemetry Strip (config + estimated ~ cost + speed + tokens + duration + TTFT).
	if err := tt.Click("Security Reviewer"); err != nil {
		t.Fatalf("click Security Reviewer card: %v", err)
	}
	for _, want := range []string{
		"OMP · claude-sonnet-4-6 · high",
		"review",
		"~$0.0018",
		"84.2 tok/s",
		"5K tok",
		"In 3.1K · Out 1.1K · Cache 600 · Reason 200",
		"3.4s",
		"TTFT 600ms",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected completed subagent telemetry strip to contain %q; texts=%v", want, tt.Texts())
		}
	}

	// Verify zh-CN localization on telemetry breakdown.
	app.localeOverride = "zh-CN"
	app.notifyTheme()
	app.notifyTimeline()
	tt.Frame()
	zh := locales.In("zh-CN")
	wantZhIn := zh.TimelineTurnMetricsDetailInput(client.FormatCompactTokensForLocale(3100, "zh-CN"))
	if !tt.HasText(zh.TimelineTurnMetricsDetailTtft("600ms")) || !tt.HasText(wantZhIn) {
		t.Fatalf("expected zh-CN telemetry labels (%q, %q) in strip; texts=%v", zh.TimelineTurnMetricsDetailTtft("600ms"), wantZhIn, tt.Texts())
	}
}

func TestSettingsModelRolesNavigationSearchCRUDAndLivePool(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. stepSettingsPage order: General -> Roles -> Appearance.
	app.openSettings(settingsPageGeneral)
	app.stepSettingsPage(1)
	if app.settingsPage != settingsPageRoles {
		t.Fatalf("stepSettingsPage(+1) from General = %q, want %q", app.settingsPage, settingsPageRoles)
	}
	app.stepSettingsPage(1)
	if app.settingsPage != settingsPageAppearance {
		t.Fatalf("stepSettingsPage(+1) from Roles = %q, want %q", app.settingsPage, settingsPageAppearance)
	}
	app.stepSettingsPage(-1)
	if app.settingsPage != settingsPageRoles {
		t.Fatalf("stepSettingsPage(-1) from Appearance = %q, want %q", app.settingsPage, settingsPageRoles)
	}

	// 2. Settings search index finds Model Roles in both en-US and zh-CN.
	tt := ui.NewTester(app.View, 1380, 900)
	app.settingsQuery.Set("fallback")
	app.notifySettings()
	tt.Frame()
	if !tt.HasText("Model Roles") {
		t.Fatalf("expected Settings search for 'fallback' to match Model Roles; texts=%v", tt.Texts())
	}
	app.settingsQuery.Set("")
	app.selectSettingsPage(settingsPageRoles)
	tt.Frame()

	// Verify canonical 4 built-in roles render in order even before configuration.
	for _, want := range []string{"Default", "Task", "Review", "Plan", "Not configured"} {
		if !tt.HasText(want) {
			t.Fatalf("expected Model Roles page to render %q; texts=%v", want, tt.Texts())
		}
	}

	// 3. Cross-harness catalog excludes PTY and aggregates all 5 structured harnesses.
	hostID := app.ensureRolesSelectedHost()
	catalogEntries := app.roleCatalogEntriesForHost(hostID, "")
	if len(catalogEntries) == 0 {
		t.Fatal("expected offline smoke catalog entries for roles editor")
	}
	seenHarnesses := make(map[protocol.HarnessKind]bool)
	for _, e := range catalogEntries {
		if e.Harness == protocol.HarnessPTY || !protocol.IsStructuredHarness(e.Harness) {
			t.Fatalf("non-structured harness %q leaked into roles catalog", e.Harness)
		}
		seenHarnesses[e.Harness] = true
	}
	if len(seenHarnesses) < 5 {
		t.Fatalf("expected all 5 structured harnesses in aggregated catalog, got %v", seenHarnesses)
	}

	// 4. Configure built-in 'task' role via cross-harness model pick + fallback + save + clear.
	var taskRole protocol.ResolvedModelRole
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleTask {
			taskRole = r
			break
		}
	}
	app.openRoleEditorForRole(taskRole)
	tt.Frame()

	// Pick OpenCode model from cross-harness catalog -> sets BOTH harness and model!
	var openCodeEntry modelCatalogEntry
	for _, e := range catalogEntries {
		if e.Harness == protocol.HarnessOpenCode {
			openCodeEntry = e
			break
		}
	}
	app.selectRoleEditorCatalogModel(hostID, openCodeEntry)
	if app.rolesEditorHarness != protocol.HarnessOpenCode || app.rolesEditorModel != openCodeEntry.Model.ID {
		t.Fatalf("selecting catalog model did not bind both harness and model: harness=%q model=%q", app.rolesEditorHarness, app.rolesEditorModel)
	}
	app.rolesEditorEffort = "low"
	app.rolesEditorAccessMode = protocol.AccessPlan
	app.rolesEditorWhenDraft.Set("Use for routine subtasks and searches")
	app.rolesEditorEphemeralSig.Set(true)
	app.rolesEditorFallbacks = []protocol.ModelRoleTarget{
		{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "low"},
	}

	if !app.submitRoleEditorSave(hostID) {
		t.Fatalf("submitRoleEditorSave(task) failed: err=%q", app.rolesEditorErr)
	}
	tt.Frame()

	var savedTask protocol.ResolvedModelRole
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleTask {
			savedTask = r
			break
		}
	}
	if !savedTask.Configured || savedTask.Target.Harness != protocol.HarnessOpenCode || savedTask.Target.Model != openCodeEntry.Model.ID || savedTask.Target.Effort != "low" {
		t.Fatalf("unexpected saved task role: %+v", savedTask)
	}
	if len(savedTask.Fallback) != 1 || savedTask.Fallback[0].Harness != protocol.HarnessCodex {
		t.Fatalf("expected 1 Codex fallback on saved task role, got %+v", savedTask.Fallback)
	}
	if !tt.HasText(openCodeEntry.Model.DisplayName) {
		t.Fatalf("expected rendered Roles page to display bound model DisplayName %q; texts=%v", openCodeEntry.Model.DisplayName, tt.Texts())
	}

	// Clear built-in role resets it back to unconfigured.
	app.clearBuiltinRole(hostID, protocol.BuiltinRoleTask)
	tt.Frame()
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleTask && r.Configured {
			t.Fatalf("expected cleared built-in task role to be unconfigured, got %+v", r)
		}
	}

	// 5. Custom role validation (invalid slug, missing harness, valid create, duplicate check, delete).
	app.openNewCustomRoleEditor()
	app.rolesEditorNameDraft.Set("Bad Slug!")
	if app.submitRoleEditorSave(hostID) || app.rolesEditorErr == "" {
		t.Fatal("expected invalid custom role slug to fail validation")
	}

	app.rolesEditorNameDraft.Set("vision_task")
	app.rolesEditorHarness = ""
	if app.submitRoleEditorSave(hostID) || app.rolesEditorErr == "" {
		t.Fatal("expected custom role without harness to fail validation")
	}

	app.selectRoleEditorCatalogModel(hostID, openCodeEntry)
	if !app.submitRoleEditorSave(hostID) {
		t.Fatalf("expected valid custom role save to succeed, err=%q", app.rolesEditorErr)
	}
	tt.Frame()
	if !tt.HasText("vision_task") {
		t.Fatalf("expected custom role 'vision_task' rendered in Custom Roles section; texts=%v", tt.Texts())
	}

	// Duplicate custom role name rejected cleanly.
	app.openNewCustomRoleEditor()
	app.rolesEditorNameDraft.Set("vision_task")
	app.selectRoleEditorCatalogModel(hostID, openCodeEntry)
	if app.submitRoleEditorSave(hostID) || !strings.Contains(app.rolesEditorErr, "vision_task") {
		t.Fatalf("expected duplicate role error for vision_task, got %q", app.rolesEditorErr)
	}
	app.closeRoleEditor()

	// Delete custom role removes it cleanly from state and custom roles section.
	app.deleteCustomRole(hostID, "vision_task")
	tt.Frame()
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == "vision_task" {
			t.Fatalf("expected deleted custom role 'vision_task' removed from rolesForHost, got %+v", r)
		}
	}
	if !tt.HasText("No custom roles configured on this host yet.") {
		t.Fatalf("expected empty custom roles state after deletion; texts=%v", tt.Texts())
	}

	// 6. Reactive hygiene check while interacting with editor, model catalog, and fallback slots!
	app.openNewCustomRoleEditor()
	app.rolesEditorFallbacks = []protocol.ModelRoleTarget{{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex"}}
	app.rolesEditorFallbackPick = 0
	app.notifySettings()
	tt.Frame()
	app.closeRoleEditor()
	app.notifySettings()
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("Roles page untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("Roles page owned writes: %v", w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("Roles page static effects: %v", st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("Roles page store writes: %v", sw)
	}
}

type desktopRolesMockServer struct {
	mu                 sync.Mutex
	roles              []protocol.ResolvedModelRole
	customSessions     []protocol.Session
	timelines          map[string][]protocol.EventEnvelope
	peerMessages       []protocol.PeerMessage
	listCalls          int
	sessionListCalls   int
	refreshModelsCalls []protocol.RefreshHarnessModelsParams
	lastRefresh        bool
	lastSetRoles       map[string]protocol.ModelRoleConfig
	conn               *websocket.Conn
}

func (m *desktopRolesMockServer) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "bye")
		m.mu.Lock()
		m.conn = conn
		m.mu.Unlock()

		ctx := r.Context()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				m.mu.Lock()
				var maxSeq uint64
				for _, evs := range m.timelines {
					for _, ev := range evs {
						if ev.Seq > maxSeq {
							maxSeq = ev.Seq
						}
					}
				}
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					SchemaVersion: protocol.SchemaVersion,
					HostID:        "host-roles-live",
					HostName:      "roles-devbox",
					DaemonVersion: "0.1.0-test",
					CurrentSeq:    maxSeq,
					ZeroTelemetry: true,
					Harnesses: []protocol.HarnessInfo{
						{
							Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true,
							Models: []protocol.ModelInfo{{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true}},
						},
						{
							Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true,
						},
						{
							Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true,
							Models: []protocol.ModelInfo{{ID: "deepseek-chat", DisplayName: "DeepSeek Chat", Default: true}},
						},
						{
							Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity", Available: true,
							Models: []protocol.ModelInfo{{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Default: true}},
						},
					},
				})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				var replay []protocol.EventEnvelope
				var maxSeq uint64
				for sid, evs := range m.timelines {
					for _, ev := range evs {
						if ev.Seq > maxSeq {
							maxSeq = ev.Seq
						}
						if p.SessionID != "" && sid != p.SessionID {
							continue
						}
						if ev.Seq > p.AfterSeq {
							replay = append(replay, ev)
						}
					}
				}
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     replay,
					CurrentSeq: maxSeq,
					HasMore:    false,
				})
			case protocol.MethodPeerMessages:
				m.mu.Lock()
				msgs := append([]protocol.PeerMessage(nil), m.peerMessages...)
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerMessagesResult{Messages: msgs})
			case protocol.MethodHarnessRefreshModels:
				var p protocol.RefreshHarnessModelsParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.refreshModelsCalls = append(m.refreshModelsCalls, p)
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, []protocol.HarnessInfo{
					{
						Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, CatalogStatus: "ready",
						Models: []protocol.ModelInfo{{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true}},
					},
					{
						Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true, CatalogStatus: "ready",
						Models: []protocol.ModelInfo{{ID: "anthropic/claude-opus-4-6", DisplayName: "Claude Opus 4.6", Provider: "Anthropic", Default: true}},
					},
					{
						Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true, CatalogStatus: "ready",
						Models: []protocol.ModelInfo{{ID: "deepseek-chat", DisplayName: "DeepSeek Chat", Default: true}},
					},
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{
					{ID: "proj-1", HostID: "host-roles-live", Name: "skein", RootPath: "/ws/skein"},
				})
			case protocol.MethodSessionList:
				var p struct {
					IncludeArchived bool `json:"include_archived"`
				}
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.sessionListCalls++
				custom := append([]protocol.Session(nil), m.customSessions...)
				m.mu.Unlock()
				if len(custom) > 0 {
					var sessions []protocol.Session
					for _, s := range custom {
						if s.Archived && !p.IncludeArchived {
							continue
						}
						sessions = append(sessions, s)
					}
					resp, _ = protocol.NewResponse(*req.ID, sessions)
					break
				}
				sessions := []protocol.Session{
					{ID: "sess-visible", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Visible Main Session", Harness: protocol.HarnessCodex, LastTurnHarness: protocol.HarnessOMP, Status: protocol.SessionIdle},
					{ID: "sess-hidden-ephemeral", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Hidden Ephemeral Child", Harness: protocol.HarnessOpenCode, Role: "task", Ephemeral: true, Status: protocol.SessionStopped},
				}
				if p.IncludeArchived {
					sessions = append(sessions,
						protocol.Session{ID: "sess-archived-visible", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Archived Feature Thread", Harness: protocol.HarnessCodex, LastTurnHarness: protocol.HarnessAntigravity, Role: "plan", Archived: true, Status: protocol.SessionStopped},
						protocol.Session{ID: "sess-archived-ephemeral", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Archived Hidden Child", Harness: protocol.HarnessOpenCode, Role: "task", Ephemeral: true, Archived: true, Status: protocol.SessionStopped},
					)
				}
				resp, _ = protocol.NewResponse(*req.ID, sessions)
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
			case protocol.MethodRolesList:
				var p protocol.RolesListParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.listCalls++
				m.lastRefresh = p.Refresh
				cur := append([]protocol.ResolvedModelRole(nil), m.roles...)
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.RolesListResult{Roles: cur})
			case protocol.MethodRolesSet:
				var p protocol.RolesSetParams
				_ = json.Unmarshal(req.Params, &p)
				m.mu.Lock()
				m.lastSetRoles = p.Roles
				updated := make([]protocol.ResolvedModelRole, 0, len(p.Roles))
				for name, cfg := range p.Roles {
					updated = append(updated, protocol.ResolvedModelRole{
						Name:            name,
						Builtin:         protocol.IsBuiltinRole(name),
						Configured:      cfg.HasTarget(),
						Target:          cfg.PrimaryTarget(),
						EffectiveTarget: cfg.PrimaryTarget(),
						Fallback:        cfg.Fallback,
						Available:       cfg.HasTarget(),
						AccessMode:      cfg.EffectiveAccessMode(name),
						When:            cfg.When,
						Ephemeral:       cfg.EffectiveEphemeral(name),
					})
				}
				m.roles = updated
				m.mu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, protocol.RolesSetResult{Roles: updated})
			default:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{})
			}
			if resp != nil {
				out, _ := json.Marshal(resp)
				_ = conn.Write(ctx, websocket.MessageText, out)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func (m *desktopRolesMockServer) pushRolesUpdated(t *testing.T, roles []protocol.ResolvedModelRole) {
	t.Helper()
	m.mu.Lock()
	c := m.conn
	m.roles = append([]protocol.ResolvedModelRole(nil), roles...)
	m.mu.Unlock()
	if c == nil {
		t.Fatal("mock server has no active connection")
	}
	notif, err := protocol.NewNotification(protocol.NotifyRolesUpdated, protocol.RolesUpdatedPayload{Roles: roles})
	if err != nil {
		t.Fatalf("NewNotification: %v", err)
	}
	raw, _ := json.Marshal(notif)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatalf("write roles.updated: %v", err)
	}
}

func TestDesktopLivePoolRolesSyncEphemeralFilterAndSetRoles(t *testing.T) {
	mock := &desktopRolesMockServer{
		roles: []protocol.ResolvedModelRole{
			{
				Name:            protocol.BuiltinRoleTask,
				Builtin:         true,
				Configured:      true,
				Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessOpenCode, Model: "deepseek-chat", Effort: "low"},
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOpenCode, Model: "deepseek-chat", Effort: "low"},
				Available:       true,
				Ephemeral:       true,
			},
		},
	}
	wsURL := mock.start(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const hostID = "host-roles-live"
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "roles-devbox",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-live-roles"); err != nil {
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

	// 1. Live pool sync filters ephemeral sessions out of sidebar & propagates LastTurnHarness.
	if !tt.HasText("Visible Main Session") {
		t.Fatalf("expected visible live session in sidebar; texts=%v", tt.Texts())
	}
	if tt.HasText("Hidden Ephemeral Child") {
		t.Fatalf("ephemeral live session leaked into sidebar; texts=%v", tt.Texts())
	}
	visTh := app.threadByID("sess-visible")
	if visTh == nil || visTh.effectiveLastTurnHarness() != protocol.HarnessOMP {
		t.Fatalf("expected LastTurnHarness=omp propagated onto threadItem, got %+v", visTh)
	}

	// 2. Open Settings -> Model Roles: shows live hydrated 'DeepSeek Chat' DisplayName binding.
	app.openSettings(settingsPageRoles)
	tt.Frame()
	if !tt.HasText("DeepSeek Chat") {
		t.Fatalf("expected hydrated task role model 'DeepSeek Chat' on Roles page; texts=%v", tt.Texts())
	}

	// 3. saveHostRolesAsync calls pool.SetRoles atomically and updates UI.
	app.saveHostRolesAsync(hostID, map[string]protocol.ModelRoleConfig{
		protocol.BuiltinRoleReview: {
			Harness:    protocol.HarnessCodex,
			Model:      "gpt-5.3-codex",
			Effort:     "high",
			AccessMode: protocol.AccessPlan,
		},
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.drainAllAsyncAndSync()
		tt.Frame()
		if tt.HasText("GPT-5.3 Codex") && !app.rolesSaving {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("GPT-5.3 Codex") {
		t.Fatalf("expected saved review role 'GPT-5.3 Codex' on Roles page; texts=%v", tt.Texts())
	}

	// 4. Live NotifyRolesUpdated push from daemon updates HostState.Roles and bumps settingsRev!
	mock.pushRolesUpdated(t, []protocol.ResolvedModelRole{
		{
			Name:            protocol.BuiltinRolePlan,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOpenCode, Model: "deepseek-chat"},
			FallbackUsed:    true,
			Available:       true,
		},
	})
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.drainAllAsyncAndSync()
		tt.Frame()
		if tt.HasText("Fallback: OpenCode") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("Fallback: OpenCode") {
		t.Fatalf("expected live NotifyRolesUpdated fallback badge 'Fallback: OpenCode' on Roles page; texts=%v", tt.Texts())
	}

	// 5. Auto-fetch live catalog via ui.Watch when viewing an available harness with empty Models.
	var defaultRole protocol.ResolvedModelRole
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleDefault {
			defaultRole = r
			break
		}
	}
	app.openRoleEditorForRole(defaultRole)
	tt.Frame()
	app.rolesEditorPickerTab = string(protocol.HarnessOMP)
	app.notifySettings()
	tt.Frame()

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.drainAllAsyncAndSync()
		tt.Frame()
		if tt.HasText("Claude Opus 4.6") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("Claude Opus 4.6") {
		t.Fatalf("expected auto-fetch to populate OMP 'Claude Opus 4.6' in role picker; texts=%v", tt.Texts())
	}
	mock.mu.Lock()
	refreshCalls := append([]protocol.RefreshHarnessModelsParams(nil), mock.refreshModelsCalls...)
	mock.mu.Unlock()
	if len(refreshCalls) == 0 || refreshCalls[0].Harness != protocol.HarnessOMP || refreshCalls[0].Force {
		t.Fatalf("expected non-forced auto-fetch RPC for OMP, got %+v", refreshCalls)
	}
}

func TestArchivedModalEphemeralFilterNoThrashAndRoleUnavailableReasons(t *testing.T) {
	// 1. Live pool archived fetch: excludes ephemeral archived sessions, preserves LastTurnHarness & Role,
	// and syncArchivedModalWithActiveSessions does NOT thrash when ephemeral sessions exist in snap.Sessions.
	mock := &desktopRolesMockServer{}
	wsURL := mock.start(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const hostID = "host-roles-live"
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "roles-devbox",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-archived-roles"); err != nil {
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

	// Fetch archived sessions directly from pool and verify H4 + L1.
	archived := app.fetchArchivedThreadsFromPool(ctx)
	if len(archived) != 1 {
		t.Fatalf("expected exactly 1 non-ephemeral archived session, got %d: %+v", len(archived), archived)
	}
	if archived[0].ID != "sess-archived-visible" {
		t.Fatalf("unexpected archived session ID %q", archived[0].ID)
	}
	if archived[0].LastTurnHarness != protocol.HarnessAntigravity || archived[0].effectiveLastTurnHarness() != protocol.HarnessAntigravity {
		t.Fatalf("archived session lost LastTurnHarness: got LastTurnHarness=%q effective=%q",
			archived[0].LastTurnHarness, archived[0].effectiveLastTurnHarness())
	}
	if archived[0].Role != "plan" || archived[0].Ephemeral {
		t.Fatalf("archived session metadata mismatch: role=%q ephemeral=%v", archived[0].Role, archived[0].Ephemeral)
	}

	// Open Archived Modal and verify UI renders archived LastTurnHarness ("Antigravity") and hides ephemeral entries.
	app.archivedThreads = append(archived, &threadItem{
		ID:        "sess-archived-ephemeral-inmem",
		Title:     "Injected Ephemeral Archived",
		Harness:   protocol.HarnessOpenCode,
		Ephemeral: true,
	})
	ensureBool(&app.archivedModalOpen).Set(true)
	app.notifyArchived()
	tt.Frame()
	if !tt.HasText("Archived Feature Thread") || !tt.HasText("Antigravity") {
		t.Fatalf("expected archived modal row with LastTurnHarness 'Antigravity'; texts=%v", tt.Texts())
	}
	if tt.HasText("Injected Ephemeral Archived") || tt.HasText("Archived Hidden Child") {
		t.Fatalf("ephemeral archived session leaked into archived modal UI; texts=%v", tt.Texts())
	}

	// Verify M3: repeated SyncFromPool while Archived Modal is open and snap.Sessions includes
	// an ephemeral session MUST NOT bump archivedFetchSeq or trigger redundant session.list RPCs!
	seqBefore := app.archivedFetchSeq.Load()
	mock.mu.Lock()
	callsBefore := mock.sessionListCalls
	mock.mu.Unlock()

	for i := 0; i < 4; i++ {
		app.SyncFromPool()
		tt.Frame()
	}
	if gotSeq := app.archivedFetchSeq.Load(); gotSeq != seqBefore {
		t.Fatalf("archivedFetchSeq thrashed from %d to %d despite unchanged non-ephemeral active sessions", seqBefore, gotSeq)
	}
	mock.mu.Lock()
	callsAfter := mock.sessionListCalls
	mock.mu.Unlock()
	if callsAfter != callsBefore {
		t.Fatalf("session.list RPC thrashed while archived modal open with ephemeral active session: before=%d after=%d", callsBefore, callsAfter)
	}

	// Direct unit check on syncArchivedModalWithActiveSessions:
	// Adding ONLY an ephemeral active session does not refresh; adding a real non-ephemeral session DOES refresh.
	prevActive := map[string]struct{}{"sess-visible": {}}
	app.syncArchivedModalWithActiveSessions(prevActive, map[string]protocol.Session{
		"sess-visible":          {ID: "sess-visible", Ephemeral: false},
		"sess-hidden-ephemeral": {ID: "sess-hidden-ephemeral", Ephemeral: true},
		"sess-extra-ephemeral":  {ID: "sess-extra-ephemeral", Ephemeral: true},
	})
	if gotSeq := app.archivedFetchSeq.Load(); gotSeq != seqBefore {
		t.Fatalf("adding only ephemeral sessions must not refresh archived modal: seq before=%d after=%d", seqBefore, gotSeq)
	}
	app.syncArchivedModalWithActiveSessions(prevActive, map[string]protocol.Session{
		"sess-visible":     {ID: "sess-visible", Ephemeral: false},
		"sess-new-visible": {ID: "sess-new-visible", Ephemeral: false},
	})
	if gotSeq := app.archivedFetchSeq.Load(); gotSeq == seqBefore {
		t.Fatalf("adding a new non-ephemeral active session should trigger archived modal refresh")
	}

	// 2. Verify M1 alignment: local offline resolver emits daemon canonical snake_case UnavailableReason codes
	// AND UI tooltip mapper localizes them cleanly in both en-US and zh-CN without exposing raw codes.
	offlineApp := New(Options{Headless: true, InitialLocale: "en-US"})
	defer offlineApp.Close()

	// Seed deterministic catalog on host-local with one available harness (codex) + one unavailable (opencode).
	offlineApp.hosts = []client.HostState{
		{
			Host:  protocol.HostInfo{ID: "host-local", Name: "local", Connected: true},
			Phase: client.PhaseLive,
			Harnesses: []protocol.HarnessInfo{
				{
					Kind:          protocol.HarnessCodex,
					DisplayName:   "Codex",
					Available:     true,
					CatalogStatus: "ready",
					Models: []protocol.ModelInfo{
						{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true, Efforts: []string{"low", "medium", "high"}},
					},
				},
				{
					Kind:        protocol.HarnessOpenCode,
					DisplayName: "OpenCode",
					Available:   false,
				},
			},
		},
	}

	resolved := offlineApp.resolveOfflineRoles("host-local", map[string]protocol.ModelRoleConfig{
		protocol.BuiltinRoleTask: {
			Harness: protocol.HarnessOpenCode,
			Model:   "deepseek-chat",
		},
		protocol.BuiltinRoleReview: {
			Harness: protocol.HarnessCodex,
			Model:   "missing-model-id",
		},
		protocol.BuiltinRolePlan: {
			Harness: protocol.HarnessCodex,
			Model:   "gpt-5.3-codex",
			Effort:  "xhigh",
		},
	})
	byName := make(map[string]protocol.ResolvedModelRole, len(resolved))
	for _, r := range resolved {
		byName[r.Name] = r
	}
	if got := byName[protocol.BuiltinRoleDefault].UnavailableReason; got != roleUnavailableNotConfigured {
		t.Fatalf("unconfigured default role reason = %q, want %q", got, roleUnavailableNotConfigured)
	}
	if got := byName[protocol.BuiltinRoleTask].UnavailableReason; got != roleUnavailableHarnessUnavail {
		t.Fatalf("unavailable harness role reason = %q, want %q", got, roleUnavailableHarnessUnavail)
	}
	if got := byName[protocol.BuiltinRoleReview].UnavailableReason; got != roleUnavailableModelNotFound {
		t.Fatalf("missing model role reason = %q, want %q", got, roleUnavailableModelNotFound)
	}
	if got := byName[protocol.BuiltinRolePlan].UnavailableReason; got != roleUnavailableEffortUnsupported {
		t.Fatalf("unsupported effort role reason = %q, want %q", got, roleUnavailableEffortUnsupported)
	}

	for _, loc := range []string{"en-US", "zh-CN"} {
		offlineApp.localeOverride = loc
		m := locales.In(loc)
		for _, roleName := range []string{
			protocol.BuiltinRoleDefault,
			protocol.BuiltinRoleTask,
			protocol.BuiltinRoleReview,
			protocol.BuiltinRolePlan,
		} {
			r := byName[roleName]
			tip := offlineApp.roleUnavailableReasonTooltip(m, r)
			if strings.TrimSpace(tip) == "" {
				t.Fatalf("locale %s role %s returned empty tooltip", loc, roleName)
			}
			if tip == r.UnavailableReason || strings.Contains(tip, "_") {
				t.Fatalf("locale %s role %s leaked raw snake_case code %q in tooltip %q", loc, roleName, r.UnavailableReason, tip)
			}
		}
	}
}

func TestSettingsModelRolesComposerGradePickerAndTaskMigration(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	app.openSettings(settingsPageRoles)
	tt := ui.NewTester(app.View, 1380, 920)
	hostID := app.ensureRolesSelectedHost()

	// 1. Built-in Task role renders updated en-US & zh-CN copy and Settings search matches "task" / "子任务".
	enMsgs := locales.In("en-US")
	if !tt.HasText(enMsgs.SettingsRoleTitleTask()) || !tt.HasText(enMsgs.SettingsRoleDescTask()) {
		t.Fatalf("expected en-US Task role title & description; texts=%v", tt.Texts())
	}
	if tt.HasText("Low-latency, low-cost model") {
		t.Fatalf("obsolete Fast role description still rendered; texts=%v", tt.Texts())
	}

	app.localeOverride = "zh-CN"
	app.notifySettings()
	tt.Frame()
	zhMsgs := locales.In("zh-CN")
	if !tt.HasText(zhMsgs.SettingsRoleTitleTask()) || !tt.HasText(zhMsgs.SettingsRoleDescTask()) {
		t.Fatalf("expected zh-CN Task role title (%q) & description (%q); texts=%v", zhMsgs.SettingsRoleTitleTask(), zhMsgs.SettingsRoleDescTask(), tt.Texts())
	}
	app.settingsQuery.Set("子任务")
	app.notifySettings()
	tt.Frame()
	if !tt.HasText(zhMsgs.SettingsPageRoles()) {
		t.Fatalf("expected zh-CN Settings search for '子任务' to match Model Roles; texts=%v", tt.Texts())
	}

	app.settingsQuery.Set("")
	app.localeOverride = "en-US"
	app.selectSettingsPage(settingsPageRoles)
	tt.Frame()
	app.settingsQuery.Set("task")
	app.notifySettings()
	tt.Frame()
	if !tt.HasText("Model Roles") {
		t.Fatalf("expected en-US Settings search for 'task' to match Model Roles; texts=%v", tt.Texts())
	}
	app.settingsQuery.Set("")
	app.selectSettingsPage(settingsPageRoles)
	tt.Frame()

	// 2. Legacy "fast" config normalizes cleanly to "task" (and explicit "task" takes precedence).
	migrated := app.resolveOfflineRoles(hostID, map[string]protocol.ModelRoleConfig{
		protocol.LegacyBuiltinRoleFast: {
			Harness: protocol.HarnessOpenCode,
			Model:   "opencode/big-pickle",
		},
	})
	var foundMigratedTask *protocol.ResolvedModelRole
	for i := range migrated {
		if migrated[i].Name == protocol.LegacyBuiltinRoleFast {
			t.Fatalf("legacy 'fast' leaked into resolved roles: %+v", migrated)
		}
		if migrated[i].Name == protocol.BuiltinRoleTask {
			foundMigratedTask = &migrated[i]
		}
	}
	if foundMigratedTask == nil || !foundMigratedTask.Configured || foundMigratedTask.Target.Model != "opencode/big-pickle" {
		t.Fatalf("expected legacy 'fast' migrated to configured 'task', got %+v", foundMigratedTask)
	}

	precedence := app.resolveOfflineRoles(hostID, map[string]protocol.ModelRoleConfig{
		protocol.LegacyBuiltinRoleFast: {Harness: protocol.HarnessOpenCode, Model: "opencode/big-pickle"},
		protocol.BuiltinRoleTask:       {Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex"},
	})
	for _, r := range precedence {
		if r.Name == protocol.BuiltinRoleTask && r.Target.Model != "gpt-5.3-codex" {
			t.Fatalf("expected explicit 'task' to override legacy 'fast', got %+v", r)
		}
	}

	canon := canonicalResolvedRoles([]protocol.ResolvedModelRole{
		{Name: protocol.LegacyBuiltinRoleFast, Configured: true, Target: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex"}},
	})
	foundCanonTask := false
	for _, r := range canon {
		if r.Name == protocol.LegacyBuiltinRoleFast {
			t.Fatalf("canonicalResolvedRoles did not normalize legacy 'fast': %+v", canon)
		}
		if r.Name == protocol.BuiltinRoleTask && r.Configured && r.Target.Model == "gpt-5.2-codex" {
			foundCanonTask = true
		}
	}
	if !foundCanonTask {
		t.Fatalf("expected canonicalResolvedRoles to migrate legacy 'fast' to 'task': %+v", canon)
	}

	// 3. Open editor for unconfigured Task role -> Composer-grade picker auto-opens,
	//    NO manual model ID TextInput exists, and NO separate harness segmented radio bar exists!
	var taskRole protocol.ResolvedModelRole
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleTask {
			taskRole = r
			break
		}
	}
	app.openRoleEditorForRole(taskRole)
	tt.Frame()

	if !app.rolesEditorModelPicker {
		t.Fatal("expected unconfigured built-in role editor to auto-open Composer-grade catalog picker")
	}
	// Verify zero manual model ID textboxes and zero harness radio buttons.
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleTextField && (strings.Contains(strings.ToLower(acc.Name), "model & harness") || strings.Contains(strings.ToLower(acc.Name), "model id")) {
			t.Fatalf("manual model ID TextInput must NOT exist in role editor: %+v", acc)
		}
		if acc.Role == ui.RoleRadio {
			for _, hName := range []string{"Codex", "OMP", "OpenCode", "Antigravity", "Droid"} {
				if acc.Name == hName {
					t.Fatalf("redundant harness segmented radio %q must NOT exist in role editor", hName)
				}
			}
		}
	}
	// Verify all 5 structured harnesses + Starred appear as RoleTab inside the picker (never PTY).
	for _, tabName := range []string{"Starred", "Codex", "OMP", "OpenCode", "Antigravity", "Droid"} {
		if _, ok := tt.AccessByRole(ui.RoleTab, tabName); !ok {
			t.Fatalf("expected RoleTab %q in Composer-grade role catalog picker", tabName)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "PTY"); ok {
		t.Fatal("PTY must NEVER appear as a RoleTab in model roles picker")
	}

	// 4. Switch harness tabs -> displays active tab's models.
	app.rolesEditorPickerTab = string(protocol.HarnessOpenCode)
	app.notifySettings()
	tt.Frame()
	if !tt.HasText("Big Pickle") || !tt.HasText("Claude Sonnet 4.5") {
		t.Fatalf("expected OpenCode tab to list Big Pickle and Claude Sonnet 4.5; texts=%v", tt.Texts())
	}
	if tt.HasText("GPT-5.3 Codex") {
		t.Fatalf("Codex model should not appear while browsing OpenCode tab with empty query; texts=%v", tt.Texts())
	}

	// 5. Cross-harness search from ANY tab (while on OpenCode tab, search "gpt-5" and "gemini").
	app.rolesEditorModelQuery.Set("gpt-5")
	tt.Frame()
	if !tt.HasText("GPT-5.3 Codex") || !tt.HasText("Codex · OpenAI") {
		t.Fatalf("expected cross-harness search 'gpt-5' from OpenCode tab to surface GPT-5.3 Codex with harness badge; texts=%v", tt.Texts())
	}
	// Clear button (✕) appears when query is non-empty and clears query.
	if _, ok := tt.AccessByRole(ui.RoleButton, "Clear"); !ok {
		t.Fatalf("expected Clear button in role picker search bar when query is non-empty")
	}
	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("click Clear button: %v", err)
	}
	if got := app.rolesEditorModelQuery.Peek(); got != "" {
		t.Fatalf("Clear button did not empty rolesEditorModelQuery, got %q", got)
	}

	// Search "pickle" while on Codex tab -> pick "Big Pickle" (which has NO configurable efforts).
	app.rolesEditorPickerTab = string(protocol.HarnessCodex)
	app.notifySettings()
	app.rolesEditorModelQuery.Set("pickle")
	tt.Frame()
	if err := tt.Click("Big Pickle"); err != nil {
		t.Fatalf("click Big Pickle search result: %v", err)
	}
	if app.rolesEditorHarness != protocol.HarnessOpenCode || app.rolesEditorModel != "opencode/big-pickle" {
		t.Fatalf("picking Big Pickle bound harness=%q model=%q, want opencode/opencode/big-pickle", app.rolesEditorHarness, app.rolesEditorModel)
	}
	if app.rolesEditorModelPicker {
		t.Fatal("picking a model should collapse the catalog picker")
	}
	// Trigger shows DisplayName ("Big Pickle") + harness badge ("OpenCode"), and NO effort selector renders for model without efforts!
	if !tt.HasText("Big Pickle") || !tt.HasText("OpenCode") {
		t.Fatalf("expected trigger button to show 'Big Pickle' and 'OpenCode'; texts=%v", tt.Texts())
	}
	if tt.HasText("Reasoning Effort") {
		t.Fatalf("model without configurable efforts must not display Reasoning Effort options; texts=%v", tt.Texts())
	}
	// With picker collapsed, ONLY the Routing Hint textbox exists inside the built-in editor.
	textFieldCount := 0
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleTextField && acc.Name != "Filter settings…" {
			textFieldCount++
			if acc.Name != "Routing Hint" {
				t.Fatalf("unexpected textbox in built-in role editor: %+v (only Routing Hint allowed)", acc)
			}
		}
	}
	if textFieldCount != 1 {
		t.Fatalf("expected exactly 1 textbox (Routing Hint) inside collapsed built-in role editor, got %d", textFieldCount)
	}

	// 6. Re-open picker via trigger, select Codex GPT-5.3 Codex (efforts: low, medium, high, xhigh),
	//    verify scoped effort radios, then switch to OpenCode Claude Sonnet 4.5 (efforts: low, medium, high)
	//    and verify unsupported effort "xhigh" automatically resets!
	if err := tt.Click("OpenCode · Big Pickle"); err != nil {
		t.Fatalf("re-open primary model trigger: %v", err)
	}
	if !app.rolesEditorModelPicker {
		t.Fatal("clicking selected model trigger should re-open catalog picker")
	}
	app.rolesEditorModelQuery.Set("gpt-5.3")
	tt.Frame()
	if err := tt.Click("GPT-5.3 Codex"); err != nil {
		t.Fatalf("click GPT-5.3 Codex: %v", err)
	}
	if app.rolesEditorHarness != protocol.HarnessCodex || app.rolesEditorModel != "gpt-5.3-codex" {
		t.Fatalf("unexpected Codex binding: %q / %q", app.rolesEditorHarness, app.rolesEditorModel)
	}
	// Scoped efforts: Default + Low, Medium, High, XHigh — NOT Max or Off!
	for _, wantEff := range []string{"Low", "Medium", "High", "XHigh"} {
		if _, ok := tt.AccessByRole(ui.RoleRadio, wantEff); !ok {
			t.Fatalf("expected effort radio %q for GPT-5.3 Codex", wantEff)
		}
	}
	for _, forbidEff := range []string{"Max", "Off", "Minimal"} {
		if _, ok := tt.AccessByRole(ui.RoleRadio, forbidEff); ok {
			t.Fatalf("unsupported effort radio %q must not appear for GPT-5.3 Codex", forbidEff)
		}
	}
	app.rolesEditorEffort = "xhigh"
	app.notifySettings()
	tt.Frame()

	// Switch to OpenCode Claude Sonnet 4.5 (supports low/medium/high only) -> resets unsupported "xhigh" to ""!
	app.selectRoleEditorCatalogModel(hostID, modelCatalogEntry{
		Harness:      protocol.HarnessOpenCode,
		HarnessLabel: "OpenCode",
		Available:    true,
		Model:        protocol.ModelInfo{ID: "anthropic/claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5", Provider: "Anthropic", Efforts: []string{"low", "medium", "high"}},
	})
	tt.Frame()
	if app.rolesEditorEffort != "" {
		t.Fatalf("expected unsupported effort 'xhigh' to reset to '' when switching to Sonnet 4.5, got %q", app.rolesEditorEffort)
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, "XHigh"); ok {
		t.Fatal("unsupported effort 'XHigh' must not appear for OpenCode Claude Sonnet 4.5")
	}

	// 7. Fallback target uses the exact same Composer-grade picker (NO harness radio bar, NO manual typing).
	if err := tt.Click("+ Add Fallback"); err != nil {
		t.Fatalf("click + Add Fallback: %v", err)
	}
	if app.rolesEditorFallbackPick != 0 {
		t.Fatalf("expected fallback slot 0 picker open, got %d", app.rolesEditorFallbackPick)
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Antigravity"); !ok {
		t.Fatal("expected fallback picker to render Composer-grade Antigravity RoleTab")
	}
	app.rolesEditorModelQuery.Set("neon")
	tt.Frame()
	if err := tt.Click("Gemini 4 Neon"); err != nil {
		t.Fatalf("pick fallback Gemini 4 Neon: %v", err)
	}
	if len(app.rolesEditorFallbacks) != 1 || app.rolesEditorFallbacks[0].Harness != protocol.HarnessAntigravity || app.rolesEditorFallbacks[0].Model != "gemini-4-neon" {
		t.Fatalf("unexpected fallback target after pick: %+v", app.rolesEditorFallbacks)
	}
	if !tt.HasText("Gemini 4 Neon") || !tt.HasText("Antigravity") {
		t.Fatalf("expected fallback slot to render DisplayName 'Gemini 4 Neon' and 'Antigravity'; texts=%v", tt.Texts())
	}

	// 8. Reactive hygiene verification across all picker interactions.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("Composer-grade role picker untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("Composer-grade role picker owned writes: %v", w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("Composer-grade role picker static effects: %v", st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("Composer-grade role picker store writes: %v", sw)
	}
}

func TestCrossHarnessEphemeralSpawnColleagueCardSuppressesPeerSpawnAndPlanDefaultEphemeral(t *testing.T) {
	// 1. Built-in 'plan' role defaults to Ephemeral: true in canonicalResolvedRoles(nil)
	//    (only 'default' stays non-ephemeral; 'task', 'review', 'plan' default to ephemeral).
	canonDefaults := canonicalResolvedRoles(nil)
	byName := make(map[string]protocol.ResolvedModelRole, len(canonDefaults))
	for _, r := range canonDefaults {
		byName[r.Name] = r
	}
	if byName[protocol.BuiltinRoleDefault].Ephemeral {
		t.Fatalf("expected built-in 'default' role Ephemeral=false in canonicalResolvedRoles(nil), got %+v", byName[protocol.BuiltinRoleDefault])
	}
	for _, ephRole := range []string{protocol.BuiltinRoleTask, protocol.BuiltinRoleReview, protocol.BuiltinRolePlan} {
		r, ok := byName[ephRole]
		if !ok || !r.Ephemeral {
			t.Fatalf("expected built-in %q role Ephemeral=true in canonicalResolvedRoles(nil), got %+v", ephRole, r)
		}
	}

	// 2. Live pool -> pool_bridge.go projection:
	//    a) Cross-harness ephemeral subagent spawned WITHOUT --role (Role:"", Harness:agy, Model:"gemini-4-neon", Ephemeral:true)
	//       renders inside the parent's Colleague Card UI (with target title + model, hidden from sidebar)
	//       and suppresses its redundant outgoing PeerMsgSpawn card ("Spawned"/"已拉起" NOT emitted for it).
	//    b) Non-ephemeral --keep-open child (Ephemeral:false) in the same parent timeline STILL emits its outgoing PeerMsgSpawn card cleanly.
	const hostID = "host-roles-live"
	baseTS := time.Date(2026, 12, 16, 4, 30, 0, 0, time.UTC)

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		return b
	}

	mock := &desktopRolesMockServer{
		customSessions: []protocol.Session{
			{
				ID:        "sess-parent",
				ProjectID: "proj-1",
				HostID:    hostID,
				Title:     "Parent Coordinator",
				Harness:   protocol.HarnessCodex,
				Model:     "gpt-5.3-codex",
				Status:    protocol.SessionIdle,
				LastSeq:   4,
				CreatedAt: baseTS,
				UpdatedAt: baseTS.Add(5 * time.Second),
			},
			{
				ID:              "sess-ephemeral-agy",
				ProjectID:       "proj-1",
				HostID:          hostID,
				ParentSessionID: "sess-parent",
				Title:           "Hidden Antigravity Auditor",
				Harness:         protocol.HarnessAntigravity,
				Model:           "gemini-4-neon",
				Role:            "",
				Ephemeral:       true,
				Status:          protocol.SessionStopped,
				CreatedAt:       baseTS.Add(1 * time.Second),
				UpdatedAt:       baseTS.Add(2 * time.Second),
			},
			{
				ID:              "sess-keepopen-omp",
				ProjectID:       "proj-1",
				HostID:          hostID,
				ParentSessionID: "sess-parent",
				Title:           "Keep-Open OMP Worker",
				Harness:         protocol.HarnessOMP,
				Model:           "claude-sonnet-4-6",
				Role:            "",
				Ephemeral:       false,
				Status:          protocol.SessionIdle,
				CreatedAt:       baseTS.Add(2 * time.Second),
				UpdatedAt:       baseTS.Add(3 * time.Second),
			},
		},
		timelines: map[string][]protocol.EventEnvelope{
			"sess-parent": {
				{
					Seq:       1,
					SessionID: "sess-parent",
					TurnID:    "turn-1",
					Type:      protocol.EventTurnStarted,
					Timestamp: baseTS,
					Payload: mustMarshal(protocol.TurnStartedPayload{
						TurnID: "turn-1",
						Prompt: "Run cross-harness audit and open persistent OMP helper",
					}),
				},
				{
					Seq:       2,
					SessionID: "sess-parent",
					TurnID:    "turn-1",
					Type:      protocol.EventWorkLogEntry,
					Timestamp: baseTS.Add(2 * time.Second),
					Payload: mustMarshal(protocol.WorkLogPayload{
						EntryID: "peer_spawn_sess-ephemeral-agy",
						TurnID:  "turn-1",
						Kind:    "subagent",
						Title:   "Cross-Harness Sidebar Auditor",
						Summary: "Audited sidebar_tree.go cleanly",
						Status:  "done",
						Subagent: &protocol.SubagentRunMeta{
							ChildSessionID: "sess-ephemeral-agy",
							Role:           "",
							Harness:        protocol.HarnessAntigravity,
							Model:          "gemini-4-neon",
							Ephemeral:      true,
							Prompt:         "Audit sidebar_tree.go for bounds clipping.",
							FinalReply:     "Verified sidebar_tree.go bounds; zero clipping found.",
						},
					}),
				},
				{
					Seq:       3,
					SessionID: "sess-parent",
					TurnID:    "turn-1",
					Type:      protocol.EventWorkLogEntry,
					Timestamp: baseTS.Add(3 * time.Second),
					Payload: mustMarshal(protocol.WorkLogPayload{
						EntryID: "peer_spawn_sess-keepopen-omp",
						TurnID:  "turn-1",
						Kind:    "subagent",
						Title:   "Keep-Open OMP Worker",
						Summary: "Interactive child session opened",
						Status:  "done",
						Subagent: &protocol.SubagentRunMeta{
							ChildSessionID: "sess-keepopen-omp",
							Role:           "",
							Harness:        protocol.HarnessOMP,
							Model:          "claude-sonnet-4-6",
							Ephemeral:      false,
							Prompt:         "Keep working interactively on follow-up tests.",
						},
					}),
				},
				{
					Seq:       4,
					SessionID: "sess-parent",
					TurnID:    "turn-1",
					Type:      protocol.EventMessageCompleted,
					Timestamp: baseTS.Add(4 * time.Second),
					Payload: mustMarshal(protocol.MessageCompletedPayload{
						MessageID: "asst-parent-1",
						Role:      protocol.RoleAssistant,
						Content:   "Delegated audit to Antigravity and opened persistent OMP worker.",
					}),
				},
			},
		},
		peerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-spawn-ephemeral",
				ProjectID:     "proj-1",
				FromSessionID: "sess-parent",
				FromTitle:     "Parent Coordinator",
				FromHarness:   protocol.HarnessCodex,
				ToSessionID:   "sess-ephemeral-agy",
				ToTitle:       "Hidden Antigravity Auditor",
				Kind:          protocol.PeerMsgSpawn,
				Body:          "Ephemeral spawn body that must be suppressed in parent timeline.",
				DeliveredSeq:  2,
				CreatedAt:     baseTS.Add(2 * time.Second),
			},
			{
				ID:            "pm-spawn-keepopen",
				ProjectID:     "proj-1",
				FromSessionID: "sess-parent",
				FromTitle:     "Parent Coordinator",
				FromHarness:   protocol.HarnessCodex,
				ToSessionID:   "sess-keepopen-omp",
				ToTitle:       "Keep-Open OMP Worker",
				Kind:          protocol.PeerMsgSpawn,
				Body:          "Keep-open spawn body that must remain visible.",
				DeliveredSeq:  3,
				CreatedAt:     baseTS.Add(3 * time.Second),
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
		Name:    "roles-devbox",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-cross-harness-spawn"); err != nil {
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
	if !app.JumpToThread(hostID, "sess-parent") {
		t.Fatal("expected JumpToThread(sess-parent) to succeed")
	}
	tt.Frame()

	// Sidebar check: ephemeral cross-harness worker is hidden; keep-open worker remains visible.
	for _, th := range app.flatThreads {
		if th.ID == "sess-ephemeral-agy" {
			t.Fatalf("ephemeral cross-harness subagent leaked into flatThreads: %+v", th)
		}
	}
	if app.threadByID("sess-keepopen-omp") == nil {
		t.Fatal("expected non-ephemeral --keep-open child to remain visible in sidebar")
	}
	if tt.HasText("Hidden Antigravity Auditor") {
		t.Fatalf("ephemeral cross-harness child leaked into sidebar or peer card UI; texts=%v", tt.Texts())
	}

	// Projected timeline data check:
	// - Ephemeral subagent is projected into parent's Colleague Card Activity with target harness/model.
	// - Redundant outgoing PeerMsgSpawn for sess-ephemeral-agy is suppressed.
	// - Non-ephemeral --keep-open PeerMsgSpawn for sess-keepopen-omp is preserved.
	parentTh := app.threadByID("sess-parent")
	if parentTh == nil {
		t.Fatal("missing projected parent thread")
	}
	var peerCards []*timelinePeerCard
	var foundEphemeralColleague bool
	for _, msg := range parentTh.Messages {
		if msg.PeerCard != nil {
			peerCards = append(peerCards, msg.PeerCard)
		}
		for _, it := range msg.Activity.Items {
			if it.Category == client.ActivityCategorySubagent && it.Collab != nil &&
				it.Collab.ChildSessionID == "sess-ephemeral-agy" &&
				it.Collab.Harness == protocol.HarnessAntigravity &&
				it.Collab.ModelRaw == "gemini-4-neon" &&
				it.Collab.Ephemeral {
				foundEphemeralColleague = true
			}
		}
	}
	if !foundEphemeralColleague {
		t.Fatalf("expected cross-harness ephemeral subagent projected into parent Colleague Card activity; messages=%+v", parentTh.Messages)
	}
	if len(peerCards) != 1 || peerCards[0].MessageID != "pm-spawn-keepopen" || peerCards[0].ToSessionID != "sess-keepopen-omp" || peerCards[0].Kind != protocol.PeerMsgSpawn {
		t.Fatalf("expected ONLY non-ephemeral --keep-open PeerMsgSpawn card preserved (ephemeral spawn suppressed), got %+v", peerCards)
	}

	// Rendered UI check (en-US):
	// - Colleague Card renders title + target model "gemini-4-neon" (without needing --role).
	// - Suppressed ephemeral PeerMsgSpawn body is absent; keep-open PeerMsgSpawn card renders "Spawned".
	if !tt.HasText("Cross-Harness Sidebar Auditor") || !tt.HasText("gemini-4-neon") {
		t.Fatalf("expected parent Colleague Card to render title and target model 'gemini-4-neon'; texts=%v", tt.Texts())
	}
	if tt.HasText("Ephemeral spawn body that must be suppressed in parent timeline.") {
		t.Fatalf("suppressed ephemeral PeerMsgSpawn body leaked into rendered timeline; texts=%v", tt.Texts())
	}
	if !tt.HasText("Keep-open spawn body that must remain visible.") {
		t.Fatalf("expected non-ephemeral --keep-open PeerMsgSpawn card body in rendered timeline; texts=%v", tt.Texts())
	}
	spawnCountEN := 0
	for _, txt := range tt.Texts() {
		if txt == "Spawned" {
			spawnCountEN++
		}
	}
	if spawnCountEN != 1 {
		t.Fatalf("expected exactly 1 'Spawned' peer card badge (for keep-open child only), got %d; texts=%v", spawnCountEN, tt.Texts())
	}

	// Clicking the cross-harness Colleague Card opens its ledger with Antigravity + gemini-4-neon + final reply.
	if err := tt.Click("Cross-Harness Sidebar Auditor"); err != nil {
		t.Fatalf("click Cross-Harness Sidebar Auditor colleague card: %v", err)
	}
	if !tt.HasText("Antigravity · gemini-4-neon") || !tt.HasText("Verified sidebar_tree.go bounds; zero clipping found.") {
		t.Fatalf("expected cross-harness colleague ledger to display 'Antigravity · gemini-4-neon' and final reply; texts=%v", tt.Texts())
	}

	// Rendered UI check (zh-CN): exactly 1 "已拉起" badge (only for keep-open child).
	app.localeOverride = "zh-CN"
	app.notifyTheme()
	app.notifyTimeline()
	tt.Frame()
	spawnCountZH := 0
	for _, txt := range tt.Texts() {
		if txt == "已拉起" {
			spawnCountZH++
		}
	}
	if spawnCountZH != 1 {
		t.Fatalf("expected exactly 1 zh-CN '已拉起' peer card badge (for keep-open child only), got %d; texts=%v", spawnCountZH, tt.Texts())
	}

	// 3. Verify peerReplyIndex is still built from ALL peer messages even when a PeerMsgSpawn is suppressed.
	replyTL := &client.SessionTimeline{
		SessionID: "sess-parent",
		WorkLog: []protocol.WorkLogPayload{
			{
				EntryID: "peer_spawn_sess-ephemeral-agy",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "Cross-Harness Sidebar Auditor",
				Status:  "done",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID: "sess-ephemeral-agy",
					Harness:        protocol.HarnessAntigravity,
					Model:          "gemini-4-neon",
					Ephemeral:      true,
				},
			},
		},
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-spawn-ephemeral",
				ProjectID:     "proj-1",
				FromSessionID: "sess-parent",
				FromHarness:   protocol.HarnessCodex,
				ToSessionID:   "sess-ephemeral-agy",
				Kind:          protocol.PeerMsgSpawn,
				Body:          "Original ephemeral spawn prompt for reply index",
				DeliveredSeq:  2,
				CreatedAt:     baseTS.Add(2 * time.Second),
			},
			{
				ID:            "pm-answer-followup",
				ProjectID:     "proj-1",
				FromSessionID: "sess-ephemeral-agy",
				FromHarness:   protocol.HarnessAntigravity,
				ToSessionID:   "sess-parent",
				Kind:          protocol.PeerMsgAnswer,
				ReplyToID:     "pm-spawn-ephemeral",
				Body:          "Follow-up peer answer referencing suppressed spawn.",
				DeliveredSeq:  3,
				CreatedAt:     baseTS.Add(3 * time.Second),
			},
		},
	}
	replyMsgs := app.buildTimelineFromSnapshotWithState(
		protocol.Session{ID: "sess-parent", ProjectID: "proj-1", Harness: protocol.HarnessCodex},
		replyTL,
		protocol.DiffUpdatedPayload{},
		client.StateSnapshot{},
	)
	var replyPeerCards []*timelinePeerCard
	for _, m := range replyMsgs {
		if m.PeerCard != nil {
			replyPeerCards = append(replyPeerCards, m.PeerCard)
		}
	}
	if len(replyPeerCards) != 1 || replyPeerCards[0].MessageID != "pm-answer-followup" {
		t.Fatalf("expected suppressed spawn excluded and answer card kept, got %+v", replyPeerCards)
	}
	if !strings.Contains(replyPeerCards[0].ReplyToPreview, "Original ephemeral spawn prompt") {
		t.Fatalf("expected peerReplyIndex to still resolve ReplyToPreview from suppressed PeerMsgSpawn, got %+v", replyPeerCards[0])
	}
}
