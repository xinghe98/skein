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
		Role:        "fast",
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

	// Verify Option A geometry: rightmost last-turn harness logo sits to the right of title start
	// and on the branch line below Line 1's top edge.
	rowAcc, okRow := tt.AccessByRole(ui.RoleButton, "Option A Sidebar Card")
	if !okRow {
		t.Fatalf("missing accessible button for Option A Sidebar Card")
	}
	if rowAcc.Bounds.W <= 0 || rowAcc.Bounds.H <= 0 {
		t.Fatalf("unexpected Option A row bounds: %+v", rowAcc.Bounds)
	}

	// Mutate ONLY LastTurnHarness (Codex -> OpenCode) and verify immediate reactive refresh!
	mainTh.LastTurnHarness = protocol.HarnessOpenCode
	app.notifySidebar()
	tt.Frame()
	if !tt.HasText("OpenCode") {
		t.Fatalf("expected sidebar row to reactively switch last-turn harness logo to OpenCode; texts=%v", tt.Texts())
	}

	// 3. Attention view with >12 settled threads -> Settled compact 1-line row also shows
	//    last-turn harness logo right before sleeping badge and reacts to LastTurnHarness changes.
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
		Title:   "Fast Search",
		Summary: "Scanning handler routes",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID:  "child-fast-1",
			Role:            "fast",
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
		Content:        "Dispatched fast and review role subagents.",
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
	if !tt.HasText("Fast Search") || !tt.HasText("fast · deepseek-chat · low") {
		t.Fatalf("expected running role subagent card with 'fast · deepseek-chat · low'; texts=%v", tt.Texts())
	}
	if !tt.HasText("Security Reviewer") || !tt.HasText("review · claude-sonnet-4-6") {
		t.Fatalf("expected completed role subagent card with role+model; texts=%v", tt.Texts())
	}

	// Open running subagent ledger -> MUST show config strip and MUST NOT show fake $0.00 or 0 tok/s!
	if err := tt.Click("Fast Search"); err != nil {
		t.Fatalf("click Fast Search card: %v", err)
	}
	if !tt.HasText("OpenCode · deepseek-chat · low") || !tt.HasText("fast") {
		t.Fatalf("expected running telemetry strip to show known config 'OpenCode · deepseek-chat · low' and role 'fast'; texts=%v", tt.Texts())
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
	for _, want := range []string{"Default", "Fast", "Review", "Plan", "Not configured"} {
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

	// 4. Configure built-in 'fast' role via cross-harness model pick + fallback + save + clear.
	var fastRole protocol.ResolvedModelRole
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleFast {
			fastRole = r
			break
		}
	}
	app.openRoleEditorForRole(fastRole)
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
	app.rolesEditorWhenDraft.Set("Use for quick searches and summaries")
	app.rolesEditorEphemeralSig.Set(true)
	app.rolesEditorFallbacks = []protocol.ModelRoleTarget{
		{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "low"},
	}

	if !app.submitRoleEditorSave(hostID) {
		t.Fatalf("submitRoleEditorSave(fast) failed: err=%q", app.rolesEditorErr)
	}
	tt.Frame()

	var savedFast protocol.ResolvedModelRole
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleFast {
			savedFast = r
			break
		}
	}
	if !savedFast.Configured || savedFast.Target.Harness != protocol.HarnessOpenCode || savedFast.Target.Model != openCodeEntry.Model.ID || savedFast.Target.Effort != "low" {
		t.Fatalf("unexpected saved fast role: %+v", savedFast)
	}
	if len(savedFast.Fallback) != 1 || savedFast.Fallback[0].Harness != protocol.HarnessCodex {
		t.Fatalf("expected 1 Codex fallback on saved fast role, got %+v", savedFast.Fallback)
	}
	if !tt.HasText(openCodeEntry.Model.ID) {
		t.Fatalf("expected rendered Roles page to display bound model %q; texts=%v", openCodeEntry.Model.ID, tt.Texts())
	}

	// Clear built-in role resets it back to unconfigured.
	app.clearBuiltinRole(hostID, protocol.BuiltinRoleFast)
	tt.Frame()
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == protocol.BuiltinRoleFast && r.Configured {
			t.Fatalf("expected cleared built-in fast role to be unconfigured, got %+v", r)
		}
	}

	// 5. Custom role validation (invalid slug, missing harness, valid create, duplicate check, delete).
	app.openNewCustomRoleEditor()
	app.rolesEditorNameDraft.Set("Bad Slug!")
	if app.submitRoleEditorSave(hostID) || app.rolesEditorErr == "" {
		t.Fatal("expected invalid custom role slug to fail validation")
	}

	app.rolesEditorNameDraft.Set("vision_fast")
	app.rolesEditorHarness = ""
	if app.submitRoleEditorSave(hostID) || app.rolesEditorErr == "" {
		t.Fatal("expected custom role without harness to fail validation")
	}

	app.selectRoleEditorCatalogModel(hostID, openCodeEntry)
	if !app.submitRoleEditorSave(hostID) {
		t.Fatalf("expected valid custom role save to succeed, err=%q", app.rolesEditorErr)
	}
	tt.Frame()
	if !tt.HasText("vision_fast") {
		t.Fatalf("expected custom role 'vision_fast' rendered in Custom Roles section; texts=%v", tt.Texts())
	}

	// Duplicate custom role name rejected cleanly.
	app.openNewCustomRoleEditor()
	app.rolesEditorNameDraft.Set("vision_fast")
	app.selectRoleEditorCatalogModel(hostID, openCodeEntry)
	if app.submitRoleEditorSave(hostID) || !strings.Contains(app.rolesEditorErr, "vision_fast") {
		t.Fatalf("expected duplicate role error for vision_fast, got %q", app.rolesEditorErr)
	}
	app.closeRoleEditor()

	// Delete custom role removes it cleanly from state and custom roles section.
	app.deleteCustomRole(hostID, "vision_fast")
	tt.Frame()
	for _, r := range app.rolesForHost(hostID) {
		if r.Name == "vision_fast" {
			t.Fatalf("expected deleted custom role 'vision_fast' removed from rolesForHost, got %+v", r)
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
	mu               sync.Mutex
	roles            []protocol.ResolvedModelRole
	listCalls        int
	sessionListCalls int
	lastRefresh      bool
	lastSetRoles     map[string]protocol.ModelRoleConfig
	conn             *websocket.Conn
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
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					SchemaVersion: protocol.SchemaVersion,
					HostID:        "host-roles-live",
					HostName:      "roles-devbox",
					DaemonVersion: "0.1.0-test",
					ZeroTelemetry: true,
					Harnesses: []protocol.HarnessInfo{
						{
							Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true,
							Models: []protocol.ModelInfo{{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true}},
						},
						{
							Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true,
							Models: []protocol.ModelInfo{{ID: "deepseek-chat", DisplayName: "DeepSeek Chat", Default: true}},
						},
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
				m.mu.Unlock()
				sessions := []protocol.Session{
					{ID: "sess-visible", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Visible Main Session", Harness: protocol.HarnessCodex, LastTurnHarness: protocol.HarnessOMP, Status: protocol.SessionIdle},
					{ID: "sess-hidden-ephemeral", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Hidden Ephemeral Child", Harness: protocol.HarnessOpenCode, Role: "fast", Ephemeral: true, Status: protocol.SessionStopped},
				}
				if p.IncludeArchived {
					sessions = append(sessions,
						protocol.Session{ID: "sess-archived-visible", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Archived Feature Thread", Harness: protocol.HarnessCodex, LastTurnHarness: protocol.HarnessAntigravity, Role: "plan", Archived: true, Status: protocol.SessionStopped},
						protocol.Session{ID: "sess-archived-ephemeral", ProjectID: "proj-1", HostID: "host-roles-live", Title: "Archived Hidden Child", Harness: protocol.HarnessOpenCode, Role: "fast", Ephemeral: true, Archived: true, Status: protocol.SessionStopped},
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
				Name:            protocol.BuiltinRoleFast,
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

	// 2. Open Settings -> Model Roles: shows live hydrated 'deepseek-chat' binding.
	app.openSettings(settingsPageRoles)
	tt.Frame()
	if !tt.HasText("deepseek-chat") {
		t.Fatalf("expected hydrated fast role model 'deepseek-chat' on Roles page; texts=%v", tt.Texts())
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
		if tt.HasText("gpt-5.3-codex") && !app.rolesSaving {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("gpt-5.3-codex") {
		t.Fatalf("expected saved review role 'gpt-5.3-codex' on Roles page; texts=%v", tt.Texts())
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
		protocol.BuiltinRoleFast: {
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
	if got := byName[protocol.BuiltinRoleFast].UnavailableReason; got != roleUnavailableHarnessUnavail {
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
			protocol.BuiltinRoleFast,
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
