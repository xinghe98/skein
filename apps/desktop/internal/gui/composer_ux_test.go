package gui_test

import (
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

func TestComposerTwoStageModelPickerSearchStarredAndEffortSlider(t *testing.T) {
	homeDir := t.TempDir()
	srv := newWorkbenchUXMockServer()
	srv.sessions[0].Model = "gpt-5.3-codex"
	srv.sessions[0].ReasoningEffort = "medium"

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, homeDir)

	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}

	// 1. Clicking footer model chip opens Stage 1 (folded): current model row + EffortSlider, NO provider tabs yet.
	accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
	if !ok {
		t.Fatalf("missing ModelPicker chip showing GPT-5.3 Codex; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
	if !app.IsModelPickerOpen() || app.IsModelPickerExpanded() {
		t.Fatalf("expected ModelPicker open in Stage 1 (folded); open=%v expanded=%v", app.IsModelPickerOpen(), app.IsModelPickerExpanded())
	}
	if !tt.HasText("REASONING") {
		t.Fatalf("expected REASONING EffortSlider header in Stage 1; texts=%v", tt.Texts())
	}
	if _, hasTab := tt.AccessByRole(ui.RoleTab, "Codex"); hasTab {
		t.Fatal("Stage 1 (folded) must NOT show provider tabs before expanding")
	}

	// 2. Click "High" effort stop inside Stage 1 -> updates ReasoningEffort, sends RPC, persists default_effort, stays open.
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

	// 3. Click current model row in Stage 1 -> expands to Stage 2 with provider tabs & search.
	accCurRow, ok := tt.AccessByRole(ui.RoleButton, "GPT-5.3 Codex")
	if !ok {
		t.Fatalf("missing Stage 1 current model row button; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accCurRow.Bounds.X + accCurRow.Bounds.W/2, Y: accCurRow.Bounds.Y + accCurRow.Bounds.H/2})
	if !app.IsModelPickerExpanded() {
		t.Fatal("expected clicking Stage 1 current model row to expand to Stage 2")
	}
	for _, tabName := range []string{"Starred", "Codex", "OMP", "OpenCode", "Antigravity", "Droid"} {
		if _, ok := tt.AccessByRole(ui.RoleTab, tabName); !ok {
			t.Fatalf("Stage 2 missing provider tab %q", tabName)
		}
	}

	// 4. Esc in Stage 2 collapses back to Stage 1; second Esc closes popover cleanly.
	tt.Key(0, ui.KeyEscape)
	if !app.IsModelPickerOpen() || app.IsModelPickerExpanded() {
		t.Fatalf("expected first Esc to collapse Stage 2 -> Stage 1; open=%v expanded=%v", app.IsModelPickerOpen(), app.IsModelPickerExpanded())
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsModelPickerOpen() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected second Esc to close ModelPicker and restore NORMAL; open=%v mode=%s", app.IsModelPickerOpen(), app.Vim().Mode())
	}

	// 5. Open Stage 2 directly via session.switch_harness, verify unavailable Antigravity state,
	//    upstream provider search on OMP, starring + config.toml persistence, and cross-harness pick from Starred!
	if err := app.Vim().Registry().Execute("session.switch_harness", nil); err != nil {
		t.Fatalf("execute session.switch_harness: %v", err)
	}
	tt.Frame()
	if !app.IsModelPickerExpanded() {
		t.Fatal("expected session.switch_harness to open ModelPicker directly in Stage 2")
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

	// Switch to Starred tab and pick Claude Opus 4.6 -> atomically switches Codex -> OMP + model!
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
		return app.ActiveThreadHarness() == protocol.HarnessOMP && !app.IsModelPickerOpen()
	}, "atomic cross-harness model pick from Starred tab")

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
		`default_effort = "high"`,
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

	// 3. ModelPicker Stage 1 & Stage 2 in zh-CN
	accModel, ok := findRoleAccessContaining(tt, ui.RoleButton, "Claude Opus 4.6")
	if !ok {
		t.Fatalf("missing zh-CN Model chip; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModel.Bounds.X + accModel.Bounds.W/2, Y: accModel.Bounds.Y + accModel.Bounds.H/2})
	if !tt.HasText("推理强度") {
		t.Fatalf("zh-CN ModelPicker Stage 1 missing 推理强度; texts=%v", tt.Texts())
	}
	accCurRow, ok := tt.AccessByRole(ui.RoleButton, "Claude Opus 4.6")
	if !ok {
		t.Fatalf("missing zh-CN Stage 1 current model button; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accCurRow.Bounds.X + accCurRow.Bounds.W/2, Y: accCurRow.Bounds.Y + accCurRow.Bounds.H/2})
	if _, ok := tt.AccessByRole(ui.RoleTab, "已加星标"); !ok {
		t.Fatalf("zh-CN ModelPicker Stage 2 missing 已加星标 tab; access=%+v", tt.AccessAll())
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

	// Verify the 3 compact action icon buttons align cleanly on the same horizontal row.
	pickerBtn := requireAccess(t, tt, ui.RoleButton, "快速跳转")
	openBtn := requireAccess(t, tt, ui.RoleButton, "打开项目")
	newBtn := requireAccess(t, tt, ui.RoleButton, "新建会话")
	if pickerBtn.Bounds.Y != openBtn.Bounds.Y || openBtn.Bounds.Y != newBtn.Bounds.Y ||
		pickerBtn.Bounds.H != openBtn.Bounds.H || openBtn.Bounds.H != newBtn.Bounds.H {
		t.Fatalf("expected identical Y/H for sidebar compact action icons; picker=%+v open=%+v new=%+v",
			pickerBtn.Bounds, openBtn.Bounds, newBtn.Bounds)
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

	// Open Stage 2 ModelPicker: Codex tab MUST show live loading state and ZERO hardcoded fallback models!
	if err := app.Vim().Registry().Execute("session.switch_harness", nil); err != nil {
		t.Fatalf("open ModelPicker Stage 2: %v", err)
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
