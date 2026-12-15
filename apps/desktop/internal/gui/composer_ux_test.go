package gui_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestComposerAccessAndPlanPopover(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}
	if app.ActiveThreadAccessMode() != protocol.AccessAsk {
		t.Fatalf("expected initial AccessAsk, got %q", app.ActiveThreadAccessMode())
	}

	// 1. Click quiet Access footer chip -> opens anchored Access & Plan popover.
	if err := tt.Click("Supervised"); err != nil {
		t.Fatalf("click Supervised access chip: %v", err)
	}
	if !app.IsAccessPopoverOpen() {
		t.Fatal("expected Access & Plan popover open")
	}
	for _, want := range []string{
		"Supervised",
		"Auto-accept edits",
		"Full access",
		"Plan mode",
	} {
		if !tt.HasText(want) {
			t.Fatalf("Access popover missing %q; texts=%v", want, tt.Texts())
		}
	}

	// 2. Toggle orthogonal Plan mode switch ON -> stays open, chip displays Plan badge, RPC sends AccessPlan.
	accSwitch, ok := tt.AccessByRole(ui.RoleSwitch, "Plan mode")
	if !ok || accSwitch.Checked {
		t.Fatalf("expected unchecked Plan mode RoleSwitch; ok=%v acc=%+v", ok, accSwitch)
	}
	tt.ClickAt(ui.Point{X: accSwitch.Bounds.X + accSwitch.Bounds.W/2, Y: accSwitch.Bounds.Y + accSwitch.Bounds.H/2})
	if !app.IsAccessPopoverOpen() {
		t.Fatal("toggling Plan mode switch should keep Access popover open")
	}
	if app.ActiveThreadAccessMode() != protocol.AccessPlan {
		t.Fatalf("expected AccessPlan after enabling Plan mode, got %q", app.ActiveThreadAccessMode())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.setAccessCalls)
		srv.mu.Unlock()
		return n >= 1
	}, "SetSessionAccessMode(plan) RPC")

	// 3. Toggle Plan mode OFF -> restores remembered base access (AccessAsk).
	accSwitchOn, ok := tt.AccessByRole(ui.RoleSwitch, "Plan mode")
	if !ok || !accSwitchOn.Checked {
		t.Fatalf("expected checked Plan mode RoleSwitch; ok=%v acc=%+v", ok, accSwitchOn)
	}
	tt.ClickAt(ui.Point{X: accSwitchOn.Bounds.X + accSwitchOn.Bounds.W/2, Y: accSwitchOn.Bounds.Y + accSwitchOn.Bounds.H/2})
	if app.ActiveThreadAccessMode() != protocol.AccessAsk {
		t.Fatalf("expected restored base AccessAsk after turning Plan mode off, got %q", app.ActiveThreadAccessMode())
	}

	// 4. Choose Full access (previously unreachable!) -> updates session & closes popover.
	if err := tt.Click("Full access"); err != nil {
		t.Fatalf("click Full access option: %v", err)
	}
	if app.IsAccessPopoverOpen() {
		t.Fatal("selecting access mode option should close Access popover")
	}
	if app.ActiveThreadAccessMode() != protocol.AccessFullAuto {
		t.Fatalf("expected AccessFullAuto, got %q", app.ActiveThreadAccessMode())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setAccessCalls) >= 3 && srv.setAccessCalls[len(srv.setAccessCalls)-1].AccessMode == protocol.AccessFullAuto
	}, "SetSessionAccessMode(full_auto) RPC")
}

func TestComposerModelPickerSearchStarredAndEffortSlider(t *testing.T) {
	homeDir := t.TempDir()
	srv := newWorkbenchUXMockServer()
	srv.sessions[0].Model = "gpt-5.3-codex"
	srv.sessions[0].ReasoningEffort = "medium"

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, homeDir)

	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}

	// 1. Clicking footer model chip opens directly into the unified Model & Harness catalog:
	//    provider tabs, search box, model list, and docked EffortSlider are all immediately visible.
	accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
	if !ok {
		t.Fatalf("missing ModelPicker chip showing GPT-5.3 Codex; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected unified ModelPicker open; open=%v", app.IsModelPickerOpen())
	}
	if !tt.HasText("REASONING") {
		t.Fatalf("expected REASONING EffortSlider header in unified ModelPicker; texts=%v", tt.Texts())
	}
	for _, tabName := range []string{"Starred", "Codex", "OMP", "OpenCode", "Antigravity", "Droid"} {
		if _, ok := tt.AccessByRole(ui.RoleTab, tabName); !ok {
			t.Fatalf("unified ModelPicker missing provider tab %q", tabName)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "Search Codex models…"); !ok {
		t.Fatalf("unified ModelPicker missing search box; access=%+v", tt.AccessAll())
	}

	// 2. Click "High" effort stop directly inside the unified picker -> updates ReasoningEffort, sends RPC, persists default_effort, stays open.
	accHighStop, ok := tt.AccessByRole(ui.RoleListItem, "High")
	if !ok {
		t.Fatalf("missing High effort stop option in EffortSlider; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accHighStop.Bounds.X + accHighStop.Bounds.W/2, Y: accHighStop.Bounds.Y + accHighStop.Bounds.H/2})
	if !app.IsModelPickerOpen() {
		t.Fatal("changing EffortSlider should keep ModelPicker open")
	}
	if app.ActiveThreadEffort() != "high" {
		t.Fatalf("expected ActiveThreadEffort=high, got %q", app.ActiveThreadEffort())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setModelCalls) >= 1 && srv.setModelCalls[0].ReasoningEffort == "high"
	}, "SetSessionModelWithEffort(high) RPC")

	// 3. Single Esc closes the unified ModelPicker cleanly and restores NORMAL mode.
	tt.Key(0, ui.KeyEscape)
	if app.IsModelPickerOpen() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected single Esc to close ModelPicker and restore NORMAL; open=%v mode=%s", app.IsModelPickerOpen(), app.Vim().Mode())
	}

	// 4. Open unified ModelPicker via session.switch_harness, verify unavailable Antigravity state,
	//    upstream provider search on OMP, starring + config.toml persistence, and cross-harness pick from Starred!
	if err := app.Vim().Registry().Execute("session.switch_harness", nil); err != nil {
		t.Fatalf("execute session.switch_harness: %v", err)
	}
	tt.Frame()
	if !app.IsModelPickerOpen() {
		t.Fatal("expected session.switch_harness to open unified ModelPicker")
	}

	// Unavailable harness tab shows clean unavailable message.
	accAgyTab, ok := tt.AccessByRole(ui.RoleTab, "Antigravity")
	if !ok {
		t.Fatal("missing Antigravity tab")
	}
	tt.ClickAt(ui.Point{X: accAgyTab.Bounds.X + accAgyTab.Bounds.W/2, Y: accAgyTab.Bounds.Y + accAgyTab.Bounds.H/2})
	if !tt.HasText("Antigravity is not installed or unavailable on this host") {
		t.Fatalf("expected unavailable message on Antigravity tab; texts=%v", tt.Texts())
	}

	// Switch to OMP tab & search by upstream provider "Anthropic".
	accOMPTab, ok := tt.AccessByRole(ui.RoleTab, "OMP")
	if !ok {
		t.Fatal("missing OMP tab")
	}
	tt.ClickAt(ui.Point{X: accOMPTab.Bounds.X + accOMPTab.Bounds.W/2, Y: accOMPTab.Bounds.Y + accOMPTab.Bounds.H/2})
	focusTextFieldByLabel(t, tt, "Search OMP models…")
	tt.Type("Anthropic")
	if !tt.HasText("Claude Opus 4.6") || !tt.HasText("Claude Sonnet 4.5") {
		t.Fatalf("expected Anthropic models matched by upstream provider search; texts=%v", tt.Texts())
	}
	if tt.HasText("Gemini 3 Pro") {
		t.Fatalf("expected non-Anthropic Gemini 3 Pro filtered out; texts=%v", tt.Texts())
	}

	// Star "Claude Opus 4.6" -> persists to config.toml without closing picker!
	accStarBtn, ok := tt.AccessByRole(ui.RoleButton, "Star Claude Opus 4.6")
	if !ok {
		t.Fatalf("missing Star button for Claude Opus 4.6; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accStarBtn.Bounds.X + accStarBtn.Bounds.W/2, Y: accStarBtn.Bounds.Y + accStarBtn.Bounds.H/2})
	if !app.IsModelPickerOpen() {
		t.Fatal("starring a model must NOT close ModelPicker")
	}
	starred := app.StarredModels()
	if len(starred) != 1 || starred[0] != "omp:anthropic/claude-opus-4-6" {
		t.Fatalf("expected StarredModels=[omp:anthropic/claude-opus-4-6], got %v", starred)
	}

	// Switch to Starred tab and pick Claude Opus 4.6 -> atomically switches Codex -> OMP + model
	// and keeps the unified picker open on the OMP tab (because Claude Opus 4.6 has multiple efforts).
	accStarTab, ok := tt.AccessByRole(ui.RoleTab, "Starred")
	if !ok {
		t.Fatal("missing Starred tab")
	}
	tt.ClickAt(ui.Point{X: accStarTab.Bounds.X + accStarTab.Bounds.W/2, Y: accStarTab.Bounds.Y + accStarTab.Bounds.H/2})
	if !tt.HasText("Claude Opus 4.6") {
		t.Fatalf("expected starred model Claude Opus 4.6 on Starred tab; texts=%v", tt.Texts())
	}
	if err := tt.Click("Claude Opus 4.6"); err != nil {
		t.Fatalf("click Claude Opus 4.6 from Starred tab: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ActiveThreadHarness() == protocol.HarnessOMP &&
			app.IsModelPickerOpen()
	}, "atomic cross-harness model pick from Starred tab staying open on OMP tab")

	if !tt.HasText("REASONING") {
		t.Fatalf("expected REASONING slider after picking multi-effort model; texts=%v", tt.Texts())
	}
	if ompTab, hasTab := tt.AccessByRole(ui.RoleTab, "OMP"); !hasTab || !ompTab.Selected {
		t.Fatalf("expected unified picker focused on OMP tab after selection; hasTab=%v tab=%+v", hasTab, ompTab)
	}
	if app.Vim().Mode() != vim.ModeOverlay {
		t.Fatalf("expected Vim to stay in OVERLAY mode while adjusting effort, got %s", app.Vim().Mode())
	}

	// User can immediately adjust thinking level on the newly selected model without reopening.
	accXHighStop, ok := tt.AccessByRole(ui.RoleListItem, "XHigh")
	if !ok {
		t.Fatalf("missing XHigh effort stop option for Claude Opus 4.6; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accXHighStop.Bounds.X + accXHighStop.Bounds.W/2, Y: accXHighStop.Bounds.Y + accXHighStop.Bounds.H/2})
	if !app.IsModelPickerOpen() {
		t.Fatalf("adjusting effort should keep unified ModelPicker open; open=%v", app.IsModelPickerOpen())
	}
	if app.ActiveThreadEffort() != "xhigh" {
		t.Fatalf("expected ActiveThreadEffort=xhigh after effort adjustment, got %q", app.ActiveThreadEffort())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setModelCalls) >= 2 && srv.setModelCalls[len(srv.setModelCalls)-1].ReasoningEffort == "xhigh"
	}, "SetSessionModelWithEffort(xhigh) RPC on newly selected model")

	// Pressing Esc once closes the unified picker cleanly.
	tt.Key(0, ui.KeyEscape)
	if app.IsModelPickerOpen() {
		t.Fatal("expected single Esc to close ModelPicker")
	}

	srv.mu.Lock()
	if len(srv.harnessCalls) != 1 || srv.harnessCalls[0].Harness != protocol.HarnessOMP || srv.harnessCalls[0].Model != "anthropic/claude-opus-4-6" {
		srv.mu.Unlock()
		t.Fatalf("unexpected SetSessionHarness call from Starred tab: %+v", srv.harnessCalls)
	}
	srv.mu.Unlock()

	rawCfg, err := os.ReadFile(filepath.Join(homeDir, "config.toml"))
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	cfgStr := string(rawCfg)
	for _, wantLine := range []string{
		`default_harness = "omp"`,
		`default_model = "anthropic/claude-opus-4-6"`,
		`default_effort = "xhigh"`,
		`starred_models = ["omp:anthropic/claude-opus-4-6"]`,
	} {
		if !strings.Contains(cfgStr, wantLine) {
			t.Fatalf("config.toml missing %q;\nfull config.toml:\n%s", wantLine, cfgStr)
		}
	}
}

func TestComposerPlacePopoverWorkInProjectCheckoutBranchesAndCreate(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	srv.branches = map[string][]protocol.BranchRef{
		"proj-beta": {
			{Name: "feat/beta-ui", Current: true, WorktreeID: "wt-beta-feat"},
			{Name: "develop", IsDefault: true, WorktreeID: "wt-beta-main"},
			{Name: "feat/untracked-branch"},
		},
	}

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}

	// Open Place popover via quiet place_line chip.
	accWhereChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
	if !ok {
		t.Fatalf("missing Place chip for feat/beta-ui; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accWhereChip.Bounds.X + accWhereChip.Bounds.W/2, Y: accWhereChip.Bounds.Y + accWhereChip.Bounds.H/2})
	if !app.IsWherePopoverOpen() {
		t.Fatal("expected Place popover open")
	}

	// Verify simplified Worktree popover: empty query shows existing worktrees only; typing reveals un-checked-out branches under "Create from branch".
	for _, want := range []string{"Select Thread Worktree", "✓", "feat/beta-ui", "develop"} {
		if !tt.HasText(want) {
			t.Fatalf("Worktree popover missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("feat/untracked-branch") {
		t.Fatalf("un-checked-out branch must stay hidden on empty query; texts=%v", tt.Texts())
	}
	focusTextFieldByLabel(t, tt, "Search branches…")
	tt.Type("untracked")
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("feat/untracked-branch") && tt.HasText("Create from branch")
	}, "async worktree.branches sync into Place popover when searching")
	wtPanel, hasPanel := tt.AccessByRole(ui.RolePopup, "Select Thread Worktree")
	if !hasPanel {
		t.Fatalf("missing Worktree RolePopup; access=%+v", tt.AccessAll())
	}
	for _, forbidden := range []string{"Work in", "Checkout", "Local checkout"} {
		if tt.HasText(forbidden) {
			t.Fatalf("Worktree popover must NOT show clutter text %q; texts=%v", forbidden, tt.Texts())
		}
	}
	for _, acc := range tt.AccessAll() {
		if acc.Bounds.X >= wtPanel.Bounds.X && acc.Bounds.X+acc.Bounds.W <= wtPanel.Bounds.X+wtPanel.Bounds.W+1 &&
			acc.Bounds.Y >= wtPanel.Bounds.Y && acc.Bounds.Y+acc.Bounds.H <= wtPanel.Bounds.Y+wtPanel.Bounds.H+1 {
			for _, forbidden := range []string{"Work in", "Host", "Project", "Checkout"} {
				if strings.Contains(acc.Name, forbidden) {
					t.Fatalf("Worktree popover must NOT show clutter element %q (%+v)", forbidden, acc)
				}
			}
		}
	}

	// Click non-worktree Git branch -> creates & moves into isolated worktree for that branch!
	if err := tt.Click("feat/untracked-branch"); err != nil {
		t.Fatalf("click Git branch feat/untracked-branch: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.moveWTCalls)
		srv.mu.Unlock()
		return n >= 1 && !app.IsWherePopoverOpen()
	}, "MoveSessionWorktree for selected Git branch")

	srv.mu.Lock()
	call := srv.moveWTCalls[0]
	srv.mu.Unlock()
	if !call.CreateWorktree || call.Branch != "feat/untracked-branch" {
		t.Fatalf("expected MoveSessionWorktree(CreateWorktree=true, Branch=feat/untracked-branch), got %+v", call)
	}
}

func TestComposerBilingualZhCN(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Verify footer chips render in Simplified Chinese.
	for _, want := range []string{"完全访问", "Claude Opus 4.6", "高"} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN composer footer missing %q; texts=%v", want, tt.Texts())
		}
	}

	// 1. Access & Plan popover in zh-CN
	if err := tt.Click("完全访问"); err != nil {
		t.Fatalf("open zh-CN Access popover: %v", err)
	}
	for _, want := range []string{"需批准", "自动接受编辑", "完全访问", "计划模式"} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN Access popover missing %q; texts=%v", want, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)

	// 2. Worktree popover in zh-CN (simplified: current worktree + worktree switch + create)
	accWhere, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/wss")
	if !ok {
		t.Fatalf("missing zh-CN Place chip; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accWhere.Bounds.X + accWhere.Bounds.W/2, Y: accWhere.Bounds.Y + accWhere.Bounds.H/2})
	for _, want := range []string{"选择会话工作树", "✓", "feat/wss", "新建隔离工作树"} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN Worktree popover missing %q; texts=%v", want, tt.Texts())
		}
	}
	wtPanelZh, hasPanelZh := tt.AccessByRole(ui.RolePopup, "选择会话工作树")
	if !hasPanelZh {
		t.Fatalf("missing zh-CN Worktree RolePopup; access=%+v", tt.AccessAll())
	}
	for _, forbidden := range []string{"工作位置", "检出", "本地检出"} {
		if tt.HasText(forbidden) {
			t.Fatalf("zh-CN Worktree popover must NOT show clutter %q; texts=%v", forbidden, tt.Texts())
		}
	}
	for _, acc := range tt.AccessAll() {
		if acc.Bounds.X >= wtPanelZh.Bounds.X && acc.Bounds.X+acc.Bounds.W <= wtPanelZh.Bounds.X+wtPanelZh.Bounds.W+1 &&
			acc.Bounds.Y >= wtPanelZh.Bounds.Y && acc.Bounds.Y+acc.Bounds.H <= wtPanelZh.Bounds.Y+wtPanelZh.Bounds.H+1 {
			for _, forbidden := range []string{"工作位置", "主机", "项目", "检出"} {
				if strings.Contains(acc.Name, forbidden) {
					t.Fatalf("zh-CN Worktree popover must NOT show clutter element %q (%+v)", forbidden, acc)
				}
			}
		}
	}
	tt.Key(0, ui.KeyEscape)

	// 3. Unified ModelPicker in zh-CN (tabs, search, and reasoning slider immediately visible)
	accModel, ok := findRoleAccessContaining(tt, ui.RoleButton, "Claude Opus 4.6")
	if !ok {
		t.Fatalf("missing zh-CN Model chip; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModel.Bounds.X + accModel.Bounds.W/2, Y: accModel.Bounds.Y + accModel.Bounds.H/2})
	if !tt.HasText("推理强度") {
		t.Fatalf("zh-CN unified ModelPicker missing 推理强度; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "已加星标"); !ok {
		t.Fatalf("zh-CN unified ModelPicker missing 已加星标 tab; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "搜索 OMP 模型…"); !ok {
		t.Fatalf("zh-CN unified ModelPicker missing 搜索 OMP 模型… input; access=%+v", tt.AccessAll())
	}
}

func TestSidebarViewSwitcherActiveStateAndAlignment(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Segmented Attention/Projects radio bar is removed in favor of the clean sidebar.
	if _, ok := tt.AccessByRole(ui.RoleRadio, "注意力"); ok {
		t.Fatal("removed 注意力 RoleRadio must not appear in sidebar")
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, "按项目"); ok {
		t.Fatal("removed 按项目 RoleRadio must not appear in sidebar")
	}

	// Verify the stacked full-width sidebar nav rows align cleanly in vertical order:
	// New thread -> Search (+ Picker) -> Open project.
	pickerBtn := requireAccess(t, tt, ui.RoleButton, "快速跳转")
	openBtn := requireAccess(t, tt, ui.RoleButton, "打开项目")
	newBtn := requireAccess(t, tt, ui.RoleButton, "新建会话")
	if newBtn.Bounds.X != openBtn.Bounds.X || newBtn.Bounds.W != openBtn.Bounds.W || newBtn.Bounds.H != openBtn.Bounds.H {
		t.Fatalf("expected identical X/W/H for stacked sidebar nav rows; new=%+v open=%+v",
			newBtn.Bounds, openBtn.Bounds)
	}
	if !(newBtn.Bounds.Y < pickerBtn.Bounds.Y && pickerBtn.Bounds.Y < openBtn.Bounds.Y) {
		t.Fatalf("expected stacked nav order New thread -> Search/Picker -> Open project; new=%+v picker=%+v open=%+v",
			newBtn.Bounds, pickerBtn.Bounds, openBtn.Bounds)
	}

	// ActionSidebarCycleView (<Space>sv) defaults to projects and cycles cleanly across all 6 modes.
	if app.SidebarView() != "projects" {
		t.Fatalf("expected default SidebarView=projects, got %q", app.SidebarView())
	}
	for _, want := range []string{"attention", "status", "host", "harness", "recent", "projects"} {
		if err := app.Vim().Registry().Execute(vim.ActionSidebarCycleView, nil); err != nil {
			t.Fatalf("cycle sidebar view -> %s: %v", want, err)
		}
		tt.Frame()
		if app.SidebarView() != want {
			t.Fatalf("expected SidebarView=%s after ActionSidebarCycleView, got %q", want, app.SidebarView())
		}
	}
}

func TestLiveModelCatalogStatesRefreshAndUltraEffort(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	caps := srv.sessions[0].Capabilities
	// Start with live dynamic catalog statuses: Codex loading, OMP auth_required, OpenCode error, Agy ready.
	srv.harnesses = []protocol.HarnessInfo{
		{Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, Capabilities: caps, CatalogStatus: "loading"},
		{Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true, Capabilities: caps, CatalogStatus: "auth_required"},
		{Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true, Capabilities: caps, CatalogStatus: "error", CatalogError: "opencode acp timeout"},
		{Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity", Available: true, Capabilities: caps, CatalogStatus: "ready", Models: []protocol.ModelInfo{
			{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Provider: "Google", ReasoningEffort: "xhigh", Efforts: []string{"low", "medium", "high", "xhigh"}, Default: true},
		}},
	}
	srv.sessions[0].Model = ""

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}

	// Open unified ModelPicker: Codex tab MUST show live loading state and ZERO hardcoded fallback models!
	if err := app.Vim().Registry().Execute("session.switch_harness", nil); err != nil {
		t.Fatalf("open ModelPicker: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Loading models…") {
		t.Fatalf("expected Codex tab to show 'Loading models…'; texts=%v", tt.Texts())
	}
	if tt.HasText("GPT-5.3 Codex") || tt.HasText("o4-mini") {
		t.Fatalf("live ModelPicker must NEVER inject hardcoded static models during loading; texts=%v", tt.Texts())
	}

	// Switch to OMP tab -> shows auth_required state.
	accOMP, ok := tt.AccessByRole(ui.RoleTab, "OMP")
	if !ok {
		t.Fatal("missing OMP tab")
	}
	tt.ClickAt(ui.Point{X: accOMP.Bounds.X + accOMP.Bounds.W/2, Y: accOMP.Bounds.Y + accOMP.Bounds.H/2})
	if !tt.HasText("Sign in required") {
		t.Fatalf("expected OMP tab to show 'Sign in required'; texts=%v", tt.Texts())
	}

	// Switch to OpenCode tab -> shows error state with CatalogError + Refresh button.
	accOC, ok := tt.AccessByRole(ui.RoleTab, "OpenCode")
	if !ok {
		t.Fatal("missing OpenCode tab")
	}
	tt.ClickAt(ui.Point{X: accOC.Bounds.X + accOC.Bounds.W/2, Y: accOC.Bounds.Y + accOC.Bounds.H/2})
	if !tt.HasText("Failed to load models") || !tt.HasText("opencode acp timeout") {
		t.Fatalf("expected OpenCode tab to show error state + error detail; texts=%v", tt.Texts())
	}

	// Click Refresh button -> dispatches harness.refresh_models RPC with Force=true for opencode!
	accRefresh, ok := tt.AccessByRole(ui.RoleButton, "Refresh models")
	if !ok {
		t.Fatalf("missing Refresh models button; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accRefresh.Bounds.X + accRefresh.Bounds.W/2, Y: accRefresh.Bounds.Y + accRefresh.Bounds.H/2})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.refreshCalls)
		srv.mu.Unlock()
		return n >= 1
	}, "harness.refresh_models RPC dispatched")
	srv.mu.Lock()
	gotRef := srv.refreshCalls[0]
	srv.mu.Unlock()
	if gotRef.Harness != protocol.HarnessOpenCode || !gotRef.Force {
		t.Fatalf("unexpected RefreshHarnessModels params: %+v", gotRef)
	}

	// Push live harnesses.updated notification with modern Codex model supporting "ultra" effort!
	srv.pushHarnessesUpdated([]protocol.HarnessInfo{
		{
			Kind:          protocol.HarnessCodex,
			DisplayName:   "Codex",
			Available:     true,
			Capabilities:  caps,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "gpt-6.2-sol", DisplayName: "gpt-6.2-sol", Provider: "OpenAI", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high", "xhigh", "ultra"}, Default: true},
			},
		},
		{
			Kind:          protocol.HarnessAntigravity,
			DisplayName:   "Antigravity",
			Available:     true,
			Capabilities:  caps,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Provider: "Google", ReasoningEffort: "xhigh", Efforts: []string{"low", "medium", "high", "xhigh"}, Default: true},
			},
		},
	})

	// Wait for live harnesses.updated to reach the UI (popover height changes when efforts arrive)
	// before locating & clicking the Codex tab.
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("GPT 6.2 Sol")
	}, "live harnesses.updated synced into chip")
	accCodex, ok := tt.AccessByRole(ui.RoleTab, "Codex")
	if !ok {
		t.Fatal("missing Codex tab")
	}
	tt.ClickAt(ui.Point{X: accCodex.Bounds.X + accCodex.Bounds.W/2, Y: accCodex.Bounds.Y + accCodex.Bounds.H/2})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("gpt-6.2-sol") && tt.HasText("Ultra")
	}, "live harnesses.updated pushed gpt-6.2-sol and Ultra effort stop into ModelPicker")
}

func TestForkFeatureCompletelyRemovedFromUIAndActions(t *testing.T) {
	for _, locale := range []string{"en-US", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: locale,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, 1380, 860)
			for _, forbidden := range []string{"Fork", "分叉", "Merge Summary", "合回父会话"} {
				if _, ok := tt.AccessByRole(ui.RoleButton, forbidden); ok {
					t.Fatalf("[%s] forbidden fork button %q still present in UI", locale, forbidden)
				}
			}
			for _, actionID := range []string{"session.fork", "session.merge_back", "session.handoff"} {
				if err := app.Vim().Registry().Execute(actionID, nil); err == nil {
					t.Fatalf("[%s] expected deleted action %q to fail execution, got nil", locale, actionID)
				}
			}
		})
	}
}

func TestModelPickerSelectionEffortSettlement(t *testing.T) {
	t.Run("ZeroAndSingleEffortModelsClosePickerImmediately", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.harnesses[2].Models = append(srv.harnesses[2].Models, protocol.ModelInfo{
			ID:              "opencode/fixed-tier",
			DisplayName:     "Fixed Tier",
			Provider:        "OpenCode",
			ReasoningEffort: "medium",
			Efforts:         []string{"medium"},
		})
		srv.sessions[0].Harness = protocol.HarnessCodex
		srv.sessions[0].Model = "gpt-5.3-codex"
		srv.sessions[0].ReasoningEffort = "medium"

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}

		// 1. 0-effort model (opencode/big-pickle) closes immediately.
		accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
		if !ok {
			t.Fatalf("missing ModelPicker chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatal("expected unified ModelPicker open")
		}

		accOCTab, ok := tt.AccessByRole(ui.RoleTab, "OpenCode")
		if !ok {
			t.Fatal("missing OpenCode tab")
		}
		tt.ClickAt(ui.Point{X: accOCTab.Bounds.X + accOCTab.Bounds.W/2, Y: accOCTab.Bounds.Y + accOCTab.Bounds.H/2})
		if err := tt.Click("Big Pickle"); err != nil {
			t.Fatalf("click Big Pickle (0 efforts): %v", err)
		}

		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadHarness() == protocol.HarnessOpenCode &&
				app.ActiveThreadModel() == "opencode/big-pickle" &&
				!app.IsModelPickerOpen()
		}, "zero-effort model selection closes ModelPicker immediately")

		// 2. Single-effort model (len(Efforts) == 1) also closes immediately.
		accBPChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Big Pickle")
		if !ok {
			t.Fatalf("missing Big Pickle chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accBPChip.Bounds.X + accBPChip.Bounds.W/2, Y: accBPChip.Bounds.Y + accBPChip.Bounds.H/2})
		if err := tt.Click("Fixed Tier"); err != nil {
			t.Fatalf("click Fixed Tier (1 effort): %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadModel() == "opencode/fixed-tier" && !app.IsModelPickerOpen()
		}, "single-effort model selection closes ModelPicker immediately")
	})

	t.Run("AlreadyActiveMultiEffortModelStaysOpenWithoutComposerFocus", func(t *testing.T) {
		// Use Standard (non-Vim) mode so any erroneous returnFocusFromComposerPopover()
		// would immediately jump focus into the composer editor and accept typed text!
		homeDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(homeDir, "config.toml"), []byte("vim_mode = false\n"), 0o600); err != nil {
			t.Fatalf("write config.toml: %v", err)
		}
		srv := newWorkbenchUXMockServer()
		srv.sessions[0].Harness = protocol.HarnessCodex
		srv.sessions[0].Model = "gpt-5.3-codex"
		srv.sessions[0].ReasoningEffort = "medium"

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, homeDir)
		if app.VimEnabled() {
			t.Fatal("expected Standard mode (vim_mode = false)")
		}
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}

		// Open unified ModelPicker directly.
		accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
		if !ok {
			t.Fatalf("missing ModelPicker chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatal("expected unified ModelPicker open")
		}

		// Click the already-active GPT-5.3 Codex row (no-op selection).
		accOpt, ok := tt.AccessByRole(ui.RoleListItem, "GPT-5.3 Codex")
		if !ok {
			t.Fatalf("missing option GPT-5.3 Codex; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accOpt.Bounds.X + accOpt.Bounds.W/2, Y: accOpt.Bounds.Y + accOpt.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatalf("expected no-op click on active multi-effort model to keep unified ModelPicker open; open=%v",
				app.IsModelPickerOpen())
		}
		if app.Vim().Mode() != vim.ModeOverlay || app.Vim().Context() != vim.CtxOverlay {
			t.Fatalf("expected OVERLAY mode/context after clicking active multi-effort model, got mode=%s ctx=%s",
				app.Vim().Mode(), app.Vim().Context())
		}

		// Typing while unified picker is open must NOT leak into the composer draft (focus did not jump to composer).
		tt.Type("nope")
		if app.ComposerDraft() != "" {
			t.Fatalf("composer stole focus after active multi-effort click; draft=%q", app.ComposerDraft())
		}

		// Focus search box, type "5.3", press Enter on active model -> keeps unified picker open in OVERLAY mode without composer focus.
		focusTextFieldByLabel(t, tt, "Search Codex models…")
		tt.Type("5.3")
		tt.Key(0, ui.KeyEnter)
		if !app.IsModelPickerOpen() {
			t.Fatalf("expected Enter in search box on multi-effort model to keep ModelPicker open; open=%v",
				app.IsModelPickerOpen())
		}
		if app.Vim().Mode() != vim.ModeOverlay || app.Vim().Context() != vim.CtxOverlay {
			t.Fatalf("expected OVERLAY mode/context after Enter selection, got mode=%s ctx=%s",
				app.Vim().Mode(), app.Vim().Context())
		}
		tt.Type("still-overlay")
		if app.ComposerDraft() != "" {
			t.Fatalf("composer stole focus after search-Enter selection; draft=%q", app.ComposerDraft())
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsModelPickerOpen() {
			t.Fatal("expected single Esc to close ModelPicker")
		}
		// After Esc closes unified ModelPicker in Standard mode, composer regains focus cleanly.
		tt.Type("ready")
		if app.ComposerDraft() != "ready" {
			t.Fatalf("expected composer focus restored after closing ModelPicker in Standard mode; draft=%q", app.ComposerDraft())
		}
	})

	t.Run("LivePoolAsyncSwitchFromZeroEffortToMultiEffortStaysOpen", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		// Start on a 0-effort model so the OLD thread state has len(Efforts)==0 before syncFromPoolIfNeeded()!
		srv.sessions[0].Harness = protocol.HarnessOpenCode
		srv.sessions[0].Model = "opencode/big-pickle"
		srv.sessions[0].ReasoningEffort = ""

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}

		// Opening the picker opens directly into the unified catalog.
		accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Big Pickle")
		if !ok {
			t.Fatalf("missing Big Pickle chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatalf("expected unified ModelPicker open for 0-effort model; open=%v", app.IsModelPickerOpen())
		}

		// Gate SetSessionHarness so async completion genuinely drains after syncFromPoolIfNeeded().
		blockCh := make(chan struct{})
		srv.mu.Lock()
		srv.blockHarnessCh = blockCh
		srv.mu.Unlock()

		accCodexTab, ok := tt.AccessByRole(ui.RoleTab, "Codex")
		if !ok {
			t.Fatal("missing Codex tab")
		}
		tt.ClickAt(ui.Point{X: accCodexTab.Bounds.X + accCodexTab.Bounds.W/2, Y: accCodexTab.Bounds.Y + accCodexTab.Bounds.H/2})
		if err := tt.Click("GPT-5.3 Codex"); err != nil {
			t.Fatalf("click GPT-5.3 Codex: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			return len(srv.harnessCalls) == 1
		}, "gated SetSessionHarness RPC reached mock server")
		close(blockCh)

		// After async settlement, NEW model (GPT-5.3 Codex) has 4 efforts -> must stay open on Codex tab with slider!
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadHarness() == protocol.HarnessCodex &&
				app.ActiveThreadModel() == "gpt-5.3-codex" &&
				!tt.HasText("Switching harness…")
		}, "async cross-harness switch from 0-effort to multi-effort settled")

		if !app.IsModelPickerOpen() {
			t.Fatalf("expected ModelPicker open after async switch from 0-effort -> multi-effort; open=%v",
				app.IsModelPickerOpen())
		}
		if !tt.HasText("REASONING") {
			t.Fatalf("expected REASONING slider for GPT-5.3 Codex; texts=%v", tt.Texts())
		}

		// Adjust effort on newly switched model directly in unified picker.
		accXHigh, ok := tt.AccessByRole(ui.RoleListItem, "XHigh")
		if !ok {
			t.Fatalf("missing XHigh stop; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accXHigh.Bounds.X + accXHigh.Bounds.W/2, Y: accXHigh.Bounds.Y + accXHigh.Bounds.H/2})
		if app.ActiveThreadEffort() != "xhigh" {
			t.Fatalf("expected ActiveThreadEffort=xhigh, got %q", app.ActiveThreadEffort())
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsModelPickerOpen() {
			t.Fatal("expected single Esc to close ModelPicker after async switch")
		}
	})

	t.Run("LivePoolSameHarnessAsyncSwitchFromZeroEffortToMultiEffortStaysOpen", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.sessions[0].Harness = protocol.HarnessOpenCode
		srv.sessions[0].Model = "opencode/big-pickle"
		srv.sessions[0].ReasoningEffort = ""

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}

		accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Big Pickle")
		if !ok {
			t.Fatalf("missing Big Pickle chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatalf("expected unified ModelPicker open for 0-effort model; open=%v", app.IsModelPickerOpen())
		}

		// Switch within OpenCode from 0-effort Big Pickle -> multi-effort Claude Sonnet 4.5 (SetSessionModelWithEffort).
		if err := tt.Click("Claude Sonnet 4.5"); err != nil {
			t.Fatalf("click Claude Sonnet 4.5: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadModel() == "anthropic/claude-sonnet-4-5" &&
				app.IsModelPickerOpen()
		}, "same-harness async switch from 0-effort to multi-effort stays open")

		if !tt.HasText("REASONING") {
			t.Fatalf("expected REASONING slider after same-harness async switch; texts=%v", tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsModelPickerOpen() {
			t.Fatal("expected single Esc to close ModelPicker")
		}
	})

	t.Run("ProgrammaticSelectionDoesNotOpenClosedPicker", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.sessions[0].Harness = protocol.HarnessCodex
		srv.sessions[0].Model = "gpt-5.3-codex"
		srv.sessions[0].ReasoningEffort = "medium"

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}
		if app.IsModelPickerOpen() {
			t.Fatal("expected picker initially closed")
		}

		if err := app.Vim().Registry().Execute("session.select_model", map[string]string{
			"harness": "codex",
			"model":   "gpt-5.2-codex",
			"effort":  "high",
		}); err != nil {
			t.Fatalf("programmatic session.select_model: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadModel() == "gpt-5.2-codex"
		}, "programmatic model switch completed")
		if app.IsModelPickerOpen() {
			t.Fatal("programmatic model selection must NOT open a closed ModelPicker")
		}
	})

	t.Run("OfflineSmokeModeSameAndCrossHarnessSettlement", func(t *testing.T) {
		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)

		// Default offline smoke thread is OMP / Claude Opus 4.6 (multi-effort).
		accChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Claude Opus 4.6")
		if !ok {
			t.Fatalf("missing offline ModelPicker chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: accChip.Bounds.X + accChip.Bounds.W/2, Y: accChip.Bounds.Y + accChip.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatal("expected offline unified ModelPicker open")
		}

		// 1. Same-harness offline pick -> Claude Sonnet 4.5 (multi-effort) keeps unified picker open.
		if err := tt.Click("Claude Sonnet 4.5"); err != nil {
			t.Fatalf("click Claude Sonnet 4.5 in offline mode: %v", err)
		}
		if !app.IsModelPickerOpen() {
			t.Fatalf("expected offline same-harness multi-effort pick to keep ModelPicker open; open=%v",
				app.IsModelPickerOpen())
		}
		if app.ActiveThreadModel() != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("expected offline model anthropic/claude-sonnet-4-5, got %q", app.ActiveThreadModel())
		}

		// 2. Cross-harness offline pick -> Codex / GPT-5.3 Codex (multi-effort) keeps unified picker open on Codex tab.
		accCodexTab, ok := tt.AccessByRole(ui.RoleTab, "Codex")
		if !ok {
			t.Fatal("missing Codex tab in offline ModelPicker")
		}
		tt.ClickAt(ui.Point{X: accCodexTab.Bounds.X + accCodexTab.Bounds.W/2, Y: accCodexTab.Bounds.Y + accCodexTab.Bounds.H/2})
		if err := tt.Click("GPT-5.3 Codex"); err != nil {
			t.Fatalf("click GPT-5.3 Codex in offline mode: %v", err)
		}
		if !app.IsModelPickerOpen() {
			t.Fatalf("expected offline cross-harness multi-effort pick to keep ModelPicker open; open=%v",
				app.IsModelPickerOpen())
		}
		if app.ActiveThreadHarness() != protocol.HarnessCodex || app.ActiveThreadModel() != "gpt-5.3-codex" {
			t.Fatalf("expected offline codex/gpt-5.3-codex, got %q/%q", app.ActiveThreadHarness(), app.ActiveThreadModel())
		}

		// 3. Cross-harness offline pick -> OpenCode / Big Pickle (0 efforts) closes immediately.
		accOCTab, ok := tt.AccessByRole(ui.RoleTab, "OpenCode")
		if !ok {
			t.Fatal("missing OpenCode tab in offline ModelPicker")
		}
		tt.ClickAt(ui.Point{X: accOCTab.Bounds.X + accOCTab.Bounds.W/2, Y: accOCTab.Bounds.Y + accOCTab.Bounds.H/2})
		if err := tt.Click("Big Pickle"); err != nil {
			t.Fatalf("click Big Pickle in offline mode: %v", err)
		}
		if app.IsModelPickerOpen() {
			t.Fatal("expected offline 0-effort pick (Big Pickle) to close ModelPicker immediately")
		}
	})
}

func TestModelPickerEffortSliderDirectInteractionAndHygiene(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	srv.sessions[0].Harness = protocol.HarnessCodex
	srv.sessions[0].Model = "gpt-5.3-codex"
	srv.sessions[0].ReasoningEffort = "medium"

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}

	// Open unified ModelPicker showing the stepped REASONING slider directly.
	accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
	if !ok {
		t.Fatalf("missing ModelPicker chip; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected unified ModelPicker open; open=%v", app.IsModelPickerOpen())
	}

	slider, ok := tt.AccessByRole(ui.RoleSlider, "REASONING")
	if !ok {
		t.Fatalf("missing REASONING RoleSlider in unified ModelPicker; access=%+v", tt.AccessAll())
	}

	// 1. Hover and press/release near the far-right stop ("xhigh") on the slider track directly.
	//    GPT-5.3 Codex has 4 stops ("low", "medium", "high", "xhigh"); the last stop center sits at 7/8 of width.
	farRight := ui.Point{
		X: slider.Bounds.X + slider.Bounds.W*7/8,
		Y: slider.Bounds.Y + slider.Bounds.H/2,
	}
	tt.MoveTo(farRight)
	tt.Frame()
	tt.Press(farRight, 0)
	tt.Frame()
	tt.Release(farRight)
	tt.Frame()

	if !app.IsModelPickerOpen() {
		t.Fatalf("interacting directly with RoleSlider should keep ModelPicker open; open=%v",
			app.IsModelPickerOpen())
	}
	if app.ActiveThreadEffort() != "xhigh" {
		t.Fatalf("expected ActiveThreadEffort=xhigh after clicking far-right slider stop, got %q", app.ActiveThreadEffort())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setModelCalls) >= 1 && srv.setModelCalls[len(srv.setModelCalls)-1].ReasoningEffort == "xhigh"
	}, "SetSessionModelWithEffort(xhigh) RPC from direct RoleSlider interaction")

	// 2. Click near the far-left stop ("low") and step right via keyboard arrow on the focused slider.
	farLeft := ui.Point{
		X: slider.Bounds.X + slider.Bounds.W/8,
		Y: slider.Bounds.Y + slider.Bounds.H/2,
	}
	tt.ClickAt(farLeft)
	tt.Frame()
	if app.ActiveThreadEffort() != "low" {
		t.Fatalf("expected ActiveThreadEffort=low after clicking far-left slider stop, got %q", app.ActiveThreadEffort())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setModelCalls) >= 2 && srv.setModelCalls[len(srv.setModelCalls)-1].ReasoningEffort == "low"
	}, "SetSessionModelWithEffort(low) RPC from direct RoleSlider click")

	// Step one notch right via keyboard Right arrow while the slider has focus ("low" -> "medium").
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !app.IsModelPickerOpen() {
		t.Fatalf("keyboard stepping on RoleSlider should keep ModelPicker open; open=%v",
			app.IsModelPickerOpen())
	}
	if app.ActiveThreadEffort() != "medium" {
		t.Fatalf("expected ActiveThreadEffort=medium after KeyRight on focused slider, got %q", app.ActiveThreadEffort())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setModelCalls) >= 3 && srv.setModelCalls[len(srv.setModelCalls)-1].ReasoningEffort == "medium"
	}, "SetSessionModelWithEffort(medium) RPC from keyboard Right arrow on RoleSlider")

	// Move pointer away to exercise hover-exit repaint path, then check theme switch reactivity while open.
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.Frame()
	if err := app.Vim().Registry().Execute(vim.ActionCycleTheme, nil); err != nil {
		t.Fatalf("cycle theme while effort slider open: %v", err)
	}
	tt.Frame()

	// 3. Zero reactive hygiene warnings across hover, press, click, RPC settlement, and theme switch.
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("effort-slider: unexpected untracked reads (%d): %v", len(got), got)
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("effort-slider: unexpected owned writes (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Errorf("effort-slider: unexpected static effects (%d): %v", len(got), got)
	}
	if got := tt.StoreWrites(); len(got) > 0 {
		t.Errorf("effort-slider: unexpected store writes (%d): %v", len(got), got)
	}
}

func pushMockRolesUpdated(t *testing.T, srv *workbenchUXMockServer, roles []protocol.ResolvedModelRole) {
	t.Helper()
	srv.mu.Lock()
	activeSrv := srv.activeSrv
	srv.mu.Unlock()
	if activeSrv == nil {
		t.Fatal("workbenchUXMockServer has no active stream for roles.updated")
	}
	notif, err := protocol.NewNotification(protocol.NotifyRolesUpdated, protocol.RolesUpdatedPayload{
		Roles: roles,
	})
	if err != nil {
		t.Fatalf("NewNotification(roles.updated): %v", err)
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		t.Fatalf("marshal roles.updated: %v", err)
	}
	if err := activeSrv.WriteFrame(context.Background(), raw); err != nil {
		t.Fatalf("write roles.updated frame: %v", err)
	}
}

func TestComposerModelPickerQuickRolesSwitchChipBadgeAndAction(t *testing.T) {
	testRoles := []protocol.ResolvedModelRole{
		{
			Name:            protocol.BuiltinRoleDefault,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "medium"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "medium"},
			Available:       true,
		},
		{
			Name:            protocol.BuiltinRoleTask,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessOpenCode, Model: "opencode/big-pickle"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOpenCode, Model: "opencode/big-pickle"},
			Available:       true,
			When:            "Routine subtasks and quick searches",
			Ephemeral:       true,
		},
		{
			Name:            protocol.BuiltinRoleReview,
			Builtin:         true,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "anthropic/claude-sonnet-4-5", Effort: "high"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "anthropic/claude-sonnet-4-5", Effort: "high"},
			Available:       true,
			AccessMode:      protocol.AccessPlan,
			When:            "Read-only code review",
			Ephemeral:       true,
		},
		{
			Name:              protocol.BuiltinRolePlan,
			Builtin:           true,
			Configured:        false,
			Available:         false,
			UnavailableReason: "not_configured",
			AccessMode:        protocol.AccessPlan,
		},
		{
			Name:            "auditor",
			Builtin:         false,
			Configured:      true,
			Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex", Effort: "high"},
			EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex", Effort: "high"},
			Available:       true,
			When:            "Security and architecture audit",
			Ephemeral:       true,
		},
		{
			Name:              "offline_agy",
			Builtin:           false,
			Configured:        true,
			Target:            protocol.ModelRoleTarget{Harness: protocol.HarnessAntigravity, Model: "gemini-4-neon"},
			Available:         false,
			UnavailableReason: "harness_unavailable",
		},
	}

	t.Run("ExistingSessionQuickRolesBarChipBadgeAndAction", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.sessions[0].Harness = protocol.HarnessCodex
		srv.sessions[0].Model = "gpt-5.3-codex"
		srv.sessions[0].ReasoningEffort = "medium"
		srv.sessions[0].AccessMode = protocol.AccessAsk

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}

		// 1. With no roles configured on host, Model Picker must NOT render the Roles section.
		if err := app.Vim().Registry().Execute("composer.select_role", nil); err != nil {
			t.Fatalf("execute composer.select_role (no args): %v", err)
		}
		tt.Frame()
		if !app.IsModelPickerOpen() {
			t.Fatal("expected composer.select_role without role arg to open ModelPicker")
		}
		if tt.HasText("Roles") {
			t.Fatalf("expected no Roles quick bar when host has zero quick-selectable roles; texts=%v", tt.Texts())
		}

		// 2. Push live roles.updated -> Quick Roles bar appears ABOVE Provider Tab Bar with only available configured roles.
		pushMockRolesUpdated(t, srv, testRoles)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return tt.HasText("Roles")
		}, "live roles.updated renders Quick Roles bar inside ModelPicker")

		pop := findModelPickerPopup(t, tt)
		tabList := findRoleInsideRect(t, tt, ui.RoleTabList, pop)
		for _, wantRole := range []string{"Default", "Task", "Review", "auditor"} {
			btn, ok := tt.AccessByRole(ui.RoleButton, wantRole)
			if !ok || btn.Offscreen || btn.Bounds.W <= 0 || btn.Bounds.H <= 0 {
				t.Fatalf("missing quick role button %q; ok=%v acc=%+v", wantRole, ok, btn)
			}
			if btn.Bounds.Y+btn.Bounds.H > tabList.Bounds.Y+1 {
				t.Fatalf("expected quick role button %q (%+v) above Provider Tab Bar (%+v)", wantRole, btn.Bounds, tabList.Bounds)
			}
		}
		for _, hiddenRole := range []string{"Plan", "offline_agy"} {
			if _, ok := tt.AccessByRole(ui.RoleButton, hiddenRole); ok {
				t.Fatalf("unconfigured/unavailable role %q must not appear in Quick Roles bar", hiddenRole)
			}
		}

		// Active tuple (codex/gpt-5.3-codex/medium) matches built-in `default`:
		// - Default pill is checked;
		// - Composer Model Chip hides badge for `default` (zero visual noise).
		defaultBtn, _ := tt.AccessByRole(ui.RoleButton, "Default")
		if !defaultBtn.Checked {
			t.Fatalf("expected Default role button checked when matching default role; acc=%+v", defaultBtn)
		}
		modelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
		if !ok {
			t.Fatalf("missing ModelPicker chip; access=%+v", tt.AccessAll())
		}
		if strings.Contains(modelChip.Name, "Default") {
			t.Fatalf("expected Model Chip to stay clean without 'Default' prefix; got %q", modelChip.Name)
		}

		// 3. Same-harness role switch ("auditor" -> codex / gpt-5.2-codex / high):
		//    even though gpt-5.2-codex has multiple efforts, one-click role switch closes popover smoothly!
		auditorBtn, ok := tt.AccessByRole(ui.RoleButton, "auditor")
		if !ok {
			t.Fatal("missing auditor role button")
		}
		tt.ClickAt(ui.Point{X: auditorBtn.Bounds.X + auditorBtn.Bounds.W/2, Y: auditorBtn.Bounds.Y + auditorBtn.Bounds.H/2})
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadHarness() == protocol.HarnessCodex &&
				app.ActiveThreadModel() == "gpt-5.2-codex" &&
				app.ActiveThreadEffort() == "high" &&
				!app.IsModelPickerOpen()
		}, "same-harness role click (auditor) switches model+effort and closes popover")

		// Non-default matched role renders compact role badge on Composer Model Chip.
		auditorChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.2 Codex")
		if !ok || !strings.Contains(auditorChip.Name, "auditor") {
			t.Fatalf("expected Composer Model Chip to include active non-default role 'auditor'; ok=%v chip=%+v", ok, auditorChip)
		}
		if !tt.HasText("auditor") {
			t.Fatalf("expected visible 'auditor' badge on Composer Model Chip; texts=%v", tt.Texts())
		}

		// 4. Cross-harness role switch with AccessMode ("Review" -> omp / claude-sonnet-4-5 / high + AccessPlan).
		if err := app.Vim().Registry().Execute("composer.select_role", nil); err != nil {
			t.Fatalf("reopen ModelPicker via composer.select_role: %v", err)
		}
		tt.Frame()
		reviewBtn, ok := tt.AccessByRole(ui.RoleButton, "Review")
		if !ok {
			t.Fatalf("missing Review role button; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: reviewBtn.Bounds.X + reviewBtn.Bounds.W/2, Y: reviewBtn.Bounds.Y + reviewBtn.Bounds.H/2})
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadHarness() == protocol.HarnessOMP &&
				app.ActiveThreadModel() == "anthropic/claude-sonnet-4-5" &&
				app.ActiveThreadEffort() == "high" &&
				app.ActiveThreadAccessMode() == protocol.AccessPlan &&
				!app.IsModelPickerOpen()
		}, "cross-harness Review role click switches harness/model/effort, applies AccessPlan, and closes popover")

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			return len(srv.harnessCalls) >= 1 &&
				srv.harnessCalls[len(srv.harnessCalls)-1].Harness == protocol.HarnessOMP &&
				srv.harnessCalls[len(srv.harnessCalls)-1].Model == "anthropic/claude-sonnet-4-5" &&
				srv.harnessCalls[len(srv.harnessCalls)-1].ReasoningEffort == "high" &&
				len(srv.setAccessCalls) >= 1 &&
				srv.setAccessCalls[len(srv.setAccessCalls)-1].AccessMode == protocol.AccessPlan
		}, "Review role RPCs (SetSessionHarnessWithEffort + SetSessionAccessMode)")

		reviewChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Claude Sonnet 4.5")
		if !ok || !strings.Contains(reviewChip.Name, "Review") {
			t.Fatalf("expected Composer Model Chip to display Review badge; ok=%v chip=%+v", ok, reviewChip)
		}

		// 5. Programmatic composer.select_role with explicit role arg (including legacy "fast" -> "task" canonicalization)
		//    switches directly without opening ModelPicker.
		if err := app.Vim().Registry().Execute("composer.select_role", map[string]string{"role": "fast"}); err != nil {
			t.Fatalf("execute composer.select_role(role=fast): %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadHarness() == protocol.HarnessOpenCode &&
				app.ActiveThreadModel() == "opencode/big-pickle"
		}, "programmatic composer.select_role(fast->task) switches to OpenCode/big-pickle")
		if app.IsModelPickerOpen() {
			t.Fatal("programmatic composer.select_role(role=...) must not open closed ModelPicker")
		}
		taskChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Big Pickle")
		if !ok || !strings.Contains(taskChip.Name, "Task") {
			t.Fatalf("expected Composer Model Chip to display Task badge; ok=%v chip=%+v", ok, taskChip)
		}

		// 6. Switch back to default via action -> Model Chip badge disappears again.
		if err := app.Vim().Registry().Execute("composer.select_role", map[string]string{"role": "default"}); err != nil {
			t.Fatalf("execute composer.select_role(role=default): %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadHarness() == protocol.HarnessCodex &&
				app.ActiveThreadModel() == "gpt-5.3-codex" &&
				app.ActiveThreadEffort() == "medium"
		}, "programmatic composer.select_role(default) restores default target")
		restoredChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
		if !ok || strings.Contains(restoredChip.Name, "Default") || strings.Contains(restoredChip.Name, "Task") {
			t.Fatalf("expected clean Model Chip after switching back to default; ok=%v chip=%+v", ok, restoredChip)
		}

		// 7. Zero reactive hygiene warnings across live role push, clicks, and action switching.
		if got := tt.Untracked(); len(got) > 0 {
			t.Errorf("quick-roles: unexpected untracked reads (%d): %v", len(got), got)
		}
		if got := tt.OwnedWrites(); len(got) > 0 {
			t.Errorf("quick-roles: unexpected owned writes (%d): %v", len(got), got)
		}
		if got := tt.StaticEffects(); len(got) > 0 {
			t.Errorf("quick-roles: unexpected static effects (%d): %v", len(got), got)
		}
		if got := tt.StoreWrites(); len(got) > 0 {
			t.Errorf("quick-roles: unexpected store writes (%d): %v", len(got), got)
		}
	})

	t.Run("DraftModeQuickRolesAndBilingualZhCN", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.sessions = nil // No sessions -> app opens in Draft mode on proj-alpha!

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if app.ActiveThreadID() != "" {
			t.Fatalf("expected Draft mode (empty ActiveThreadID), got %q", app.ActiveThreadID())
		}
		pushMockRolesUpdated(t, srv, testRoles)
		tt.Frame()

		// Open Model Picker in Draft mode and click Review role -> updates draft harness/model/effort/accessMode and closes picker.
		if err := app.Vim().Registry().Execute("composer.select_role", nil); err != nil {
			t.Fatalf("open ModelPicker in Draft mode: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			_, ok := tt.AccessByRole(ui.RoleButton, "Review")
			return app.IsModelPickerOpen() && ok
		}, "Quick Roles visible in Draft mode ModelPicker")

		reviewBtn, _ := tt.AccessByRole(ui.RoleButton, "Review")
		tt.ClickAt(ui.Point{X: reviewBtn.Bounds.X + reviewBtn.Bounds.W/2, Y: reviewBtn.Bounds.Y + reviewBtn.Bounds.H/2})
		tt.Frame()
		if app.IsModelPickerOpen() {
			t.Fatal("expected Draft mode role selection to close ModelPicker smoothly")
		}
		if app.ActiveThreadHarness() != protocol.HarnessOMP ||
			app.ActiveThreadModel() != "anthropic/claude-sonnet-4-5" ||
			app.ActiveThreadEffort() != "high" ||
			app.ActiveThreadAccessMode() != protocol.AccessPlan {
			t.Fatalf("unexpected Draft state after Review role click: harness=%q model=%q effort=%q access=%q",
				app.ActiveThreadHarness(), app.ActiveThreadModel(), app.ActiveThreadEffort(), app.ActiveThreadAccessMode())
		}

		// Switch UI locale to zh-CN and verify localized Quick Roles labels + Model Chip role badge.
		if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
			t.Fatalf("toggle locale to zh-CN: %v", err)
		}
		tt.Frame()
		zhChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "审查")
		if !ok || !strings.Contains(zhChip.Name, "Claude Sonnet 4.5") {
			t.Fatalf("expected zh-CN Composer Model Chip with '审查' badge; ok=%v chip=%+v", ok, zhChip)
		}

		if err := app.Vim().Registry().Execute("composer.select_role", nil); err != nil {
			t.Fatalf("reopen zh-CN ModelPicker: %v", err)
		}
		tt.Frame()
		if !tt.HasText("角色") {
			t.Fatalf("expected zh-CN Quick Roles label '角色'; texts=%v", tt.Texts())
		}
		for _, wantZh := range []string{"默认", "子任务", "审查", "auditor"} {
			if _, ok := tt.AccessByRole(ui.RoleButton, wantZh); !ok {
				t.Fatalf("missing zh-CN quick role button %q; access=%+v", wantZh, tt.AccessAll())
			}
		}

		// Click "子任务" (task) in Draft mode -> switches draft to OpenCode/big-pickle with empty effort and closes picker.
		taskBtn, _ := tt.AccessByRole(ui.RoleButton, "子任务")
		tt.ClickAt(ui.Point{X: taskBtn.Bounds.X + taskBtn.Bounds.W/2, Y: taskBtn.Bounds.Y + taskBtn.Bounds.H/2})
		tt.Frame()
		if app.IsModelPickerOpen() {
			t.Fatal("expected zh-CN Draft task click to close ModelPicker")
		}
		if app.ActiveThreadHarness() != protocol.HarnessOpenCode ||
			app.ActiveThreadModel() != "opencode/big-pickle" ||
			app.ActiveThreadEffort() != "" {
			t.Fatalf("unexpected Draft state after Task click: harness=%q model=%q effort=%q",
				app.ActiveThreadHarness(), app.ActiveThreadModel(), app.ActiveThreadEffort())
		}
	})

	t.Run("RunningSessionBlocksRoleSwitch", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.sessions[0].Harness = protocol.HarnessCodex
		srv.sessions[0].Model = "gpt-5.3-codex"
		srv.sessions[0].ReasoningEffort = "medium"
		srv.sessions[0].AccessMode = protocol.AccessAsk
		srv.sessions[0].Status = protocol.SessionRunning

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select running session: %v", err)
		}
		pushMockRolesUpdated(t, srv, testRoles)
		tt.Frame()

		if err := app.Vim().Registry().Execute("composer.select_role", map[string]string{"role": "review"}); err != nil {
			t.Fatalf("execute composer.select_role on running session: %v", err)
		}
		tt.Frame()

		if app.ActiveThreadHarness() != protocol.HarnessCodex ||
			app.ActiveThreadModel() != "gpt-5.3-codex" ||
			app.ActiveThreadAccessMode() != protocol.AccessAsk {
			t.Fatalf("running session must ignore role switch; got harness=%q model=%q access=%q",
				app.ActiveThreadHarness(), app.ActiveThreadModel(), app.ActiveThreadAccessMode())
		}
		srv.mu.Lock()
		nHarness := len(srv.harnessCalls)
		nModel := len(srv.setModelCalls)
		nAccess := len(srv.setAccessCalls)
		srv.mu.Unlock()
		if nHarness != 0 || nModel != 0 || nAccess != 0 {
			t.Fatalf("running session must not dispatch switch RPCs; harness=%d model=%d access=%d", nHarness, nModel, nAccess)
		}
	})
}
