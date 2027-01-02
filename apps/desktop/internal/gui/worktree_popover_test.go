package gui_test

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func assertSymmetricHorizontalInsets(t *testing.T, label string, panel, child ui.Rect, tol float32) {
	t.Helper()
	if panel.W <= 0 || child.W <= 0 {
		t.Fatalf("%s: expected non-zero bounds; panel=%+v child=%+v", label, panel, child)
	}
	leftInset := child.X - panel.X
	rightInset := (panel.X + panel.W) - (child.X + child.W)
	if leftInset < 4 || rightInset < 4 {
		t.Fatalf("%s: expected positive horizontal insets >= 4px; left=%.2f right=%.2f panel=%+v child=%+v",
			label, leftInset, rightInset, panel, child)
	}
	diff := float32(math.Abs(float64(leftInset - rightInset)))
	if diff > tol {
		t.Fatalf("%s: asymmetric horizontal insets inside popover (left=%.2f right=%.2f diff=%.2f > tol=%.2f); panel=%+v child=%+v",
			label, leftInset, rightInset, diff, tol, panel, child)
	}
}

func TestWorktreeAndAccessPopoversSymmetricHorizontalCentering(t *testing.T) {
	for _, tc := range []struct {
		name          string
		locale        string
		winW          int
		winH          int
		popupLabel    string
		currentPrefix string
		searchLabel   string
		createLabel   string
		accessChip    string
		accessPopup   string
		accessOptions []string
	}{
		{
			name:          "en-US-standard",
			locale:        "en-US",
			winW:          1380,
			winH:          860,
			popupLabel:    "Select Thread Worktree",
			currentPrefix: "Current: ",
			searchLabel:   "Search branches…",
			createLabel:   "New isolated worktree",
			accessChip:    "Full access",
			accessPopup:   "Access",
			accessOptions: []string{"Supervised", "Auto-accept edits", "Full access"},
		},
		{
			name:          "zh-CN-standard",
			locale:        "zh-CN",
			winW:          1380,
			winH:          860,
			popupLabel:    "选择会话工作树",
			currentPrefix: "当前: ",
			searchLabel:   "搜索分支…",
			createLabel:   "新建隔离工作树",
			accessChip:    "完全访问",
			accessPopup:   "访问权限",
			accessOptions: []string{"需批准", "自动接受编辑", "完全访问"},
		},
		{
			name:          "en-US-narrow",
			locale:        "en-US",
			winW:          340,
			winH:          640,
			popupLabel:    "Select Thread Worktree",
			currentPrefix: "Current: ",
			searchLabel:   "Search branches…",
			createLabel:   "New isolated worktree",
			accessChip:    "Full access",
			accessPopup:   "Access",
			accessOptions: []string{"Supervised", "Auto-accept edits", "Full access"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, float32(tc.winW), float32(tc.winH))

			// 1. Open Worktree popover via action so it works across both wide and narrow viewports.
			if err := app.Vim().Registry().Execute("session.select_worktree", nil); err != nil {
				t.Fatalf("execute session.select_worktree: %v", err)
			}
			tt.Frame()
			if !app.IsWherePopoverOpen() {
				t.Fatal("expected worktree popover open")
			}

			wtPanel, ok := tt.AccessByRole(ui.RolePopup, tc.popupLabel)
			if !ok {
				t.Fatalf("missing RolePopup %q; access=%+v", tc.popupLabel, tt.AccessAll())
			}

			// S4: standalone "Current:" preview card is removed; current worktree is top option with ✓.
			if _, ok := findRoleAccessContaining(tt, ui.RoleGroup, tc.currentPrefix); ok {
				t.Fatalf("unexpected legacy current worktree RoleGroup (%q) still present", tc.currentPrefix)
			}

			searchField, ok := tt.AccessByRole(ui.RoleTextField, tc.searchLabel)
			if !ok {
				t.Fatalf("missing search field %q; access=%+v", tc.searchLabel, tt.AccessAll())
			}
			assertSymmetricHorizontalInsets(t, "worktree-search-input", wtPanel.Bounds, searchField.Bounds, 2.0)

			optionCount := 0
			for _, acc := range tt.AccessAll() {
				if acc.Role == ui.RoleListItem && acc.Selectable && !acc.Offscreen &&
					acc.Bounds.X >= wtPanel.Bounds.X &&
					acc.Bounds.X+acc.Bounds.W <= wtPanel.Bounds.X+wtPanel.Bounds.W+1 &&
					acc.Bounds.Y >= wtPanel.Bounds.Y &&
					acc.Bounds.Y+acc.Bounds.H <= wtPanel.Bounds.Y+wtPanel.Bounds.H+1 {
					optionCount++
					assertSymmetricHorizontalInsets(t, "worktree-option-"+acc.Name, wtPanel.Bounds, acc.Bounds, 2.0)
				}
			}
			if optionCount == 0 {
				t.Fatalf("expected at least 1 worktree RoleOption inside popover; access=%+v", tt.AccessAll())
			}

			createBtn, ok := tt.AccessByRole(ui.RoleButton, tc.createLabel)
			if !ok {
				t.Fatalf("missing create worktree button %q; access=%+v", tc.createLabel, tt.AccessAll())
			}
			assertSymmetricHorizontalInsets(t, "worktree-create-btn", wtPanel.Bounds, createBtn.Bounds, 2.0)

			tt.Key(0, ui.KeyEscape)
			if app.IsWherePopoverOpen() {
				t.Fatal("expected Esc to close worktree popover")
			}

			// 2. Open Access popover and verify symmetric horizontal insets on every option row.
			accChip, ok := findRoleAccessContaining(tt, ui.RoleButton, tc.accessChip)
			if !ok {
				t.Fatalf("missing access chip %q; access=%+v", tc.accessChip, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: accChip.Bounds.X + accChip.Bounds.W/2, Y: accChip.Bounds.Y + accChip.Bounds.H/2})
			if !app.IsAccessPopoverOpen() {
				t.Fatal("expected access popover open")
			}
			accessPanel, ok := tt.AccessByRole(ui.RolePopup, tc.accessPopup)
			if !ok {
				t.Fatalf("missing Access RolePopup %q; access=%+v", tc.accessPopup, tt.AccessAll())
			}
			for _, optName := range tc.accessOptions {
				opt, ok := tt.AccessByRole(ui.RoleListItem, optName)
				if !ok {
					t.Fatalf("missing access option %q; access=%+v", optName, tt.AccessAll())
				}
				assertSymmetricHorizontalInsets(t, "access-option-"+optName, accessPanel.Bounds, opt.Bounds, 2.0)
			}
		})
	}
}

func TestWorktreePopoverSimplifiedNoClutterAndSwitchingBilingual(t *testing.T) {
	for _, tc := range []struct {
		locale           string
		title            string
		currentBadge     string
		searchLabel      string
		createAutoLabel  string
		createNamedFmt   string
		forbiddenGlobal  []string
		forbiddenInPopup []string
	}{
		{
			locale:           "en-US",
			title:            "Select Thread Worktree",
			currentBadge:     "✓",
			searchLabel:      "Search branches…",
			createAutoLabel:  "New isolated worktree",
			createNamedFmt:   "New \u201c%s\u201d",
			forbiddenGlobal:  []string{"Work in", "Checkout", "Local checkout"},
			forbiddenInPopup: []string{"Work in", "Host", "Project", "Checkout", "Local checkout"},
		},
		{
			locale:           "zh-CN",
			title:            "选择会话工作树",
			currentBadge:     "✓",
			searchLabel:      "搜索分支…",
			createAutoLabel:  "新建隔离工作树",
			createNamedFmt:   "新建「%s」",
			forbiddenGlobal:  []string{"工作位置", "检出", "本地检出"},
			forbiddenInPopup: []string{"工作位置", "主机", "项目", "检出", "本地检出"},
		},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			srv := newWorkbenchUXMockServer()
			srv.branches = map[string][]protocol.BranchRef{
				"proj-beta": {
					{Name: "feat/beta-ui", Current: true, WorktreeID: "wt-beta-feat"},
					{Name: "develop", IsDefault: true, WorktreeID: "wt-beta-main"},
					{Name: "feat/isolated-new"},
				},
			}

			app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
			if tc.locale == "zh-CN" {
				if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
					t.Fatalf("switch locale to zh-CN: %v", err)
				}
				tt.Frame()
			}
			if app.EffectiveLocale() != tc.locale {
				t.Fatalf("expected locale %q, got %q", tc.locale, app.EffectiveLocale())
			}

			if err := tt.Click("Beta feature session"); err != nil {
				t.Fatalf("select Beta feature session: %v", err)
			}

			// Open simplified Worktree popover.
			accWhereChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
			if !ok {
				t.Fatalf("missing worktree chip for feat/beta-ui; access=%+v", tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: accWhereChip.Bounds.X + accWhereChip.Bounds.W/2, Y: accWhereChip.Bounds.Y + accWhereChip.Bounds.H/2})
			if !app.IsWherePopoverOpen() {
				t.Fatal("expected worktree popover open")
			}

			// S4: Empty query shows ONLY existing worktrees (never un-checked-out branches) + auto create.
			for _, want := range []string{tc.title, tc.currentBadge, "feat/beta-ui", "develop", tc.createAutoLabel} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] worktree popover missing %q; texts=%v", tc.locale, want, tt.Texts())
				}
			}
			if tt.HasText("feat/isolated-new") {
				t.Fatalf("[%s] un-checked-out branch must NOT appear on empty query; texts=%v", tc.locale, tt.Texts())
			}
			// Typing a query reveals the un-checked-out branch under "Create from branch".
			focusTextFieldByLabel(t, tt, tc.searchLabel)
			tt.Type("isolated")
			waitForCondition(t, tt, 3*time.Second, func() bool {
				return tt.HasText("feat/isolated-new")
			}, "async branch list synced when searching")
			// Clear search to return to existing worktree list.
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()

			curOpt, ok := tt.AccessByRole(ui.RoleListItem, "feat/beta-ui")
			if !ok || !curOpt.Selected {
				t.Fatalf("[%s] expected feat/beta-ui RoleOption selected; ok=%v acc=%+v", tc.locale, ok, curOpt)
			}

			// 2. NO Host / Project / Checkout clutter anywhere inside the popover.
			wtPanel, ok := tt.AccessByRole(ui.RolePopup, tc.title)
			if !ok {
				t.Fatalf("[%s] missing RolePopup %q", tc.locale, tc.title)
			}
			for _, forbidden := range tc.forbiddenGlobal {
				if tt.HasText(forbidden) {
					t.Fatalf("[%s] worktree popover must not show clutter text %q; texts=%v", tc.locale, forbidden, tt.Texts())
				}
			}
			for _, forbidden := range tc.forbiddenInPopup {
				for _, acc := range tt.AccessAll() {
					if acc.Bounds.X >= wtPanel.Bounds.X && acc.Bounds.X+acc.Bounds.W <= wtPanel.Bounds.X+wtPanel.Bounds.W+1 &&
						acc.Bounds.Y >= wtPanel.Bounds.Y && acc.Bounds.Y+acc.Bounds.H <= wtPanel.Bounds.Y+wtPanel.Bounds.H+1 {
						if strings.Contains(acc.Name, forbidden) {
							t.Fatalf("[%s] worktree popover must not expose clutter element %q (%+v)", tc.locale, forbidden, acc)
						}
					}
				}
			}

			// 3. Switch to existing main worktree ("develop").
			devOpt, ok := tt.AccessByRole(ui.RoleListItem, "develop")
			if !ok {
				t.Fatalf("[%s] missing develop RoleOption; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: devOpt.Bounds.X + devOpt.Bounds.W/2, Y: devOpt.Bounds.Y + devOpt.Bounds.H/2})
			waitForCondition(t, tt, 3*time.Second, func() bool {
				srv.mu.Lock()
				n := len(srv.moveWTCalls)
				srv.mu.Unlock()
				return n >= 1 && !app.IsWherePopoverOpen() && app.ActiveThreadWorktreeID() == "wt-beta-main"
			}, "switch to existing main worktree wt-beta-main")

			srv.mu.Lock()
			firstMove := srv.moveWTCalls[0]
			srv.mu.Unlock()
			if firstMove.CreateWorktree || firstMove.WorktreeID != "wt-beta-main" {
				t.Fatalf("[%s] expected MoveSessionWorktree(CreateWorktree=false, WorktreeID=wt-beta-main), got %+v", tc.locale, firstMove)
			}

			// 4. Re-open popover -> develop is now checked, then create a named isolated worktree.
			accDevChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "develop")
			if !ok {
				t.Fatalf("[%s] missing updated worktree chip for develop; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: accDevChip.Bounds.X + accDevChip.Bounds.W/2, Y: accDevChip.Bounds.Y + accDevChip.Bounds.H/2})
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] expected worktree popover reopened", tc.locale)
			}
			if devChecked, ok := tt.AccessByRole(ui.RoleListItem, "develop"); !ok || !devChecked.Selected {
				t.Fatalf("[%s] expected develop RoleOption selected after switch; ok=%v acc=%+v", tc.locale, ok, devChecked)
			}

			focusTextFieldByLabel(t, tt, tc.searchLabel)
			tt.Type("feat/brand-new")
			createNamed := fmt.Sprintf(tc.createNamedFmt, "feat/brand-new")
			if err := tt.Click(createNamed); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, createNamed, err)
			}
			waitForCondition(t, tt, 3*time.Second, func() bool {
				srv.mu.Lock()
				n := len(srv.moveWTCalls)
				srv.mu.Unlock()
				return n >= 2 && !app.IsWherePopoverOpen() && strings.HasPrefix(app.ActiveThreadWorktreeID(), "wt-moved-")
			}, "create named isolated worktree feat/brand-new")

			srv.mu.Lock()
			secondMove := srv.moveWTCalls[1]
			srv.mu.Unlock()
			if !secondMove.CreateWorktree || secondMove.Branch != "feat/brand-new" {
				t.Fatalf("[%s] expected MoveSessionWorktree(CreateWorktree=true, Branch=feat/brand-new), got %+v", tc.locale, secondMove)
			}
		})
	}
}

func TestWorktreePopoverOverflowScrollbarGutter(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	for i := 1; i <= 8; i++ {
		srv.worktrees["proj-beta"] = append(srv.worktrees["proj-beta"], protocol.WorktreeInfo{
			ID:        fmt.Sprintf("wt-beta-extra-%02d", i),
			ProjectID: "proj-beta",
			Name:      fmt.Sprintf("wt-extra-%02d", i),
			Path:      fmt.Sprintf("/ws/beta-extra-%02d", i),
			Branch:    fmt.Sprintf("feat/extra-branch-%02d", i),
		})
	}

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}
	if err := app.Vim().Registry().Execute("session.select_worktree", nil); err != nil {
		t.Fatalf("open worktree popover: %v", err)
	}
	tt.Frame()

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("feat/extra-branch-01")
	}, "overflow worktree entries synced")

	wtPanel, ok := tt.AccessByRole(ui.RolePopup, "Select Thread Worktree")
	if !ok {
		t.Fatalf("missing RolePopup; access=%+v", tt.AccessAll())
	}
	searchField, ok := tt.AccessByRole(ui.RoleTextField, "Search branches…")
	if !ok {
		t.Fatalf("missing Search branches… field")
	}
	assertSymmetricHorizontalInsets(t, "overflow-search-input", wtPanel.Bounds, searchField.Bounds, 2.0)

	curOpt, ok := tt.AccessByRole(ui.RoleListItem, "feat/beta-ui")
	if !ok {
		t.Fatalf("missing feat/beta-ui option in overflow list")
	}
	// Right edge of option rows must stay at least 8px clear of the scroll container's
	// right edge (aligned with searchField's right edge) so the 8px slim scrollbar never overlaps ✓/badges.
	rightGutter := (searchField.Bounds.X + searchField.Bounds.W) - (curOpt.Bounds.X + curOpt.Bounds.W)
	if rightGutter < 8.0 {
		t.Fatalf("expected >= 8px right scrollbar gutter on overflowing worktree rows, got %.2f (search=%+v row=%+v)",
			rightGutter, searchField.Bounds, curOpt.Bounds)
	}
}

func TestWorktreeCreateCustomNamingSubmenuBilingual(t *testing.T) {
	for _, tc := range []struct {
		locale           string
		popupTitle       string
		searchLabel      string
		createAutoLabel  string
		createSubTitle   string
		baseHint         string
		inputPlaceholder string
		submitBtn        string
		requiredErr      string
		invalidNameErr   string
	}{
		{
			locale:           "en-US",
			popupTitle:       "Select Thread Worktree",
			searchLabel:      "Search branches…",
			createAutoLabel:  "New isolated worktree",
			createSubTitle:   "New Worktree",
			baseHint:         "Based on develop",
			inputPlaceholder: "Worktree / branch name (e.g. feat/login)…",
			submitBtn:        "Create & Move",
			requiredErr:      "Enter a worktree or branch name.",
			invalidNameErr:   "Invalid branch name. Avoid spaces, '..', or special Git ref characters.",
		},
		{
			locale:           "zh-CN",
			popupTitle:       "选择会话工作树",
			searchLabel:      "搜索分支…",
			createAutoLabel:  "新建隔离工作树",
			createSubTitle:   "新建工作树",
			baseHint:         "基于分支：develop",
			inputPlaceholder: "输入工作树 / 分支名称（如 feat/login）…",
			submitBtn:        "创建并切换",
			requiredErr:      "请输入工作树或分支名称。",
			invalidNameErr:   "名称格式无效，请勿包含空格、“..”或 Git 非法引用字符。",
		},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			srv := newWorkbenchUXMockServer()
			app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
			if tc.locale == "zh-CN" {
				if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
					t.Fatalf("switch locale to zh-CN: %v", err)
				}
				tt.Frame()
			}
			if app.EffectiveLocale() != tc.locale {
				t.Fatalf("expected locale %q, got %q", tc.locale, app.EffectiveLocale())
			}

			if err := tt.Click("Beta feature session"); err != nil {
				t.Fatalf("select Beta feature session: %v", err)
			}

			accWhereChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
			if !ok {
				t.Fatalf("[%s] missing worktree chip for feat/beta-ui; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: accWhereChip.Bounds.X + accWhereChip.Bounds.W/2, Y: accWhereChip.Bounds.Y + accWhereChip.Bounds.H/2})
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] expected worktree popover open", tc.locale)
			}

			// 1. Clicking "New isolated worktree" opens custom-naming submenu instead of auto-creating.
			if err := tt.Click(tc.createAutoLabel); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.createAutoLabel, err)
			}
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] worktree popover must stay open when entering custom-naming submenu", tc.locale)
			}
			for _, want := range []string{tc.createSubTitle, tc.baseHint, tc.submitBtn} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] custom-naming submenu missing %q; texts=%v", tc.locale, want, tt.Texts())
				}
			}
			srv.mu.Lock()
			if len(srv.moveWTCalls) != 0 {
				srv.mu.Unlock()
				t.Fatalf("[%s] opening custom-naming submenu must not call MoveSessionWorktree; got %+v", tc.locale, srv.moveWTCalls)
			}
			srv.mu.Unlock()

			// Symmetric horizontal insets inside the submenu popover.
			wtPanel, ok := tt.AccessByRole(ui.RolePopup, tc.popupTitle)
			if !ok {
				t.Fatalf("[%s] missing RolePopup %q", tc.locale, tc.popupTitle)
			}
			nameField, ok := tt.AccessByRole(ui.RoleTextField, tc.inputPlaceholder)
			if !ok {
				t.Fatalf("[%s] missing custom name field %q; access=%+v", tc.locale, tc.inputPlaceholder, tt.AccessAll())
			}
			assertSymmetricHorizontalInsets(t, tc.locale+"-where-create-input", wtPanel.Bounds, nameField.Bounds, 2.0)

			// 2. Typing a partial draft then pressing Esc returns to the root menu while keeping the popover open.
			focusTextFieldByLabel(t, tt, tc.inputPlaceholder)
			tt.Type("temp/discard")
			tt.Key(0, ui.KeyEscape)
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] Esc from custom-naming submenu must return to root menu without closing popover", tc.locale)
			}
			if _, ok := tt.AccessByRole(ui.RoleTextField, tc.searchLabel); !ok {
				t.Fatalf("[%s] expected root search field %q after Esc from submenu; texts=%v", tc.locale, tc.searchLabel, tt.Texts())
			}

			// 3. Re-enter submenu (draft must be cleared!) and test empty + invalid name validation (RoleAlert, zero RPCs).
			if err := tt.Click(tc.createAutoLabel); err != nil {
				t.Fatalf("[%s] re-enter custom-naming submenu: %v", tc.locale, err)
			}
			if reField, ok := tt.AccessByRole(ui.RoleTextField, tc.inputPlaceholder); !ok || reField.Value != "" {
				t.Fatalf("[%s] expected cleared custom name draft on re-entry; ok=%v field=%+v", tc.locale, ok, reField)
			}
			if err := tt.Click(tc.submitBtn); err != nil {
				t.Fatalf("[%s] submit empty branch name: %v", tc.locale, err)
			}
			if alertNode, ok := tt.AccessByRole(ui.RoleAlert, ""); !ok || !tt.HasText(tc.requiredErr) {
				t.Fatalf("[%s] expected RoleAlert %q on empty submit; ok=%v node=%+v texts=%v", tc.locale, tc.requiredErr, ok, alertNode, tt.Texts())
			}

			for _, badName := range []string{"bad name", "a..b"} {
				focusTextFieldByLabel(t, tt, tc.inputPlaceholder)
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Key(0, ui.KeyBackspace)
				tt.Type(badName)
				tt.Key(0, ui.KeyEnter)
				if !app.IsWherePopoverOpen() {
					t.Fatalf("[%s] popover must stay open on invalid name %q", tc.locale, badName)
				}
				if alertNode, ok := tt.AccessByRole(ui.RoleAlert, ""); !ok || !tt.HasText(tc.invalidNameErr) {
					t.Fatalf("[%s] expected RoleAlert %q for invalid name %q; ok=%v node=%+v texts=%v", tc.locale, tc.invalidNameErr, badName, ok, alertNode, tt.Texts())
				}
			}

			srv.mu.Lock()
			if len(srv.moveWTCalls) != 0 {
				srv.mu.Unlock()
				t.Fatalf("[%s] invalid/empty submits must not call MoveSessionWorktree; got %+v", tc.locale, srv.moveWTCalls)
			}
			srv.mu.Unlock()

			// 4. Valid custom name submits MoveSessionWorktree and updates composer chip + sidebar.
			focusTextFieldByLabel(t, tt, tc.inputPlaceholder)
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			tt.Type("feat/my-worktree")
			if err := tt.Click(tc.submitBtn); err != nil {
				t.Fatalf("[%s] click %q for valid custom name: %v", tc.locale, tc.submitBtn, err)
			}
			waitForCondition(t, tt, 3*time.Second, func() bool {
				srv.mu.Lock()
				n := len(srv.moveWTCalls)
				srv.mu.Unlock()
				return n >= 1 && !app.IsWherePopoverOpen() && strings.HasPrefix(app.ActiveThreadWorktreeID(), "wt-moved-")
			}, "custom worktree created and switched")

			srv.mu.Lock()
			call := srv.moveWTCalls[0]
			srv.mu.Unlock()
			if !call.CreateWorktree || call.Branch != "feat/my-worktree" {
				t.Fatalf("[%s] expected MoveSessionWorktree(CreateWorktree=true, Branch=feat/my-worktree), got %+v", tc.locale, call)
			}

			if _, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/my-worktree"); !ok {
				t.Fatalf("[%s] expected composer worktree chip updated to feat/my-worktree; access=%+v", tc.locale, tt.AccessAll())
			}
			if !tt.HasText("feat/my-worktree") {
				t.Fatalf("[%s] expected sidebar and workspace to reflect feat/my-worktree; texts=%v", tc.locale, tt.Texts())
			}
		})
	}
}

func TestWorktreeSwitchUpdatesChipSidebarAndDraftHint(t *testing.T) {
	t.Run("existing-session-stale-source-context-updates-chip-and-sidebar", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		// Start Beta feature session on wt-beta-main with an explicit SourceContext pinned to "main".
		// The mock server intentionally leaves SourceContext untouched on MoveSessionWorktree,
		// verifying defense-in-depth syncing in syncFromPool so stale SourceContext never masks the switch.
		srv.sessions[1].WorktreeID = "wt-beta-main"
		srv.sessions[1].SourceContext = &protocol.SessionSourceContext{
			RepoRoot:     "/repo/beta",
			WorktreePath: "/repo/beta",
			Branch:       "main",
		}

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Beta feature session"); err != nil {
			t.Fatalf("select Beta feature session: %v", err)
		}
		if app.ActiveThreadWorktreeID() != "wt-beta-main" {
			t.Fatalf("expected initial worktree wt-beta-main, got %q", app.ActiveThreadWorktreeID())
		}
		initialChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "beta › main")
		if !ok {
			t.Fatalf("expected initial composer chip showing beta › main; access=%+v", tt.AccessAll())
		}

		// Open popover and click existing worktree feat/beta-ui.
		tt.ClickAt(ui.Point{X: initialChip.Bounds.X + initialChip.Bounds.W/2, Y: initialChip.Bounds.Y + initialChip.Bounds.H/2})
		if !app.IsWherePopoverOpen() {
			t.Fatal("expected worktree popover open")
		}
		featOpt, ok := tt.AccessByRole(ui.RoleListItem, "feat/beta-ui")
		if !ok {
			t.Fatalf("missing feat/beta-ui RoleOption; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: featOpt.Bounds.X + featOpt.Bounds.W/2, Y: featOpt.Bounds.Y + featOpt.Bounds.H/2})

		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !app.IsWherePopoverOpen() && app.ActiveThreadWorktreeID() == "wt-beta-feat"
		}, "session switched from wt-beta-main to wt-beta-feat")

		// Composer chip must show feat/beta-ui (not stale "main")!
		updatedChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
		if !ok {
			t.Fatalf("expected composer chip updated to feat/beta-ui after switch; access=%+v", tt.AccessAll())
		}
		if _, stale := findRoleAccessContaining(tt, ui.RoleButton, "beta › main"); stale {
			t.Fatalf("composer chip still showing stale beta › main after switch; access=%+v", tt.AccessAll())
		}
		// Sidebar thread subtitle/branch must also reflect feat/beta-ui!
		if !tt.HasText("feat/beta-ui") {
			t.Fatalf("expected sidebar and timeline to reflect feat/beta-ui; texts=%v", tt.Texts())
		}

		// Re-open popover and confirm feat/beta-ui is marked Selected (✓), not merely focused.
		tt.ClickAt(ui.Point{X: updatedChip.Bounds.X + updatedChip.Bounds.W/2, Y: updatedChip.Bounds.Y + updatedChip.Bounds.H/2})
		if !app.IsWherePopoverOpen() {
			t.Fatal("expected worktree popover reopened")
		}
		if selectedFeat, ok := tt.AccessByRole(ui.RoleListItem, "feat/beta-ui"); !ok || !selectedFeat.Selected {
			t.Fatalf("expected feat/beta-ui RoleOption selected after switch; ok=%v acc=%+v", ok, selectedFeat)
		}
	})

	t.Run("draft-mode-custom-worktree-chip-and-ready-hint", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		// Keep only proj-beta with zero sessions so the app opens in draft mode for beta.
		srv.projects = []protocol.Project{srv.projects[1]}
		srv.sessions = nil

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if app.ActiveThreadID() != "" {
			t.Fatalf("expected draft mode (empty ActiveThreadID), got %q", app.ActiveThreadID())
		}
		if !tt.HasText("Ready in beta (develop)") {
			t.Fatalf("expected initial draft ready hint for beta (develop); texts=%v", tt.Texts())
		}

		// 1. Create custom-named draft worktree -> updates chip, draft ready hint, and popover checkmark!
		chip, ok := findRoleAccessContaining(tt, ui.RoleButton, "develop")
		if !ok {
			t.Fatalf("missing initial draft worktree chip for develop; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: chip.Bounds.X + chip.Bounds.W/2, Y: chip.Bounds.Y + chip.Bounds.H/2})
		if !app.IsWherePopoverOpen() {
			t.Fatal("expected draft worktree popover open")
		}
		if err := tt.Click("New isolated worktree"); err != nil {
			t.Fatalf("open custom-name submenu in draft mode: %v", err)
		}
		focusTextFieldByLabel(t, tt, "Worktree / branch name (e.g. feat/login)…")
		tt.Type("feat/draft-custom")
		if err := tt.Click("Create & Move"); err != nil {
			t.Fatalf("submit custom draft worktree name: %v", err)
		}
		if app.IsWherePopoverOpen() {
			t.Fatal("expected worktree popover closed after draft custom name submit")
		}
		if !app.DraftCreateWorktree() || app.DraftWorktreeBranch() != "feat/draft-custom" {
			t.Fatalf("expected DraftCreateWorktree=true DraftWorktreeBranch=feat/draft-custom; got create=%v branch=%q",
				app.DraftCreateWorktree(), app.DraftWorktreeBranch())
		}
		draftChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/draft-custom")
		if !ok {
			t.Fatalf("expected composer chip showing feat/draft-custom in draft mode; access=%+v", tt.AccessAll())
		}
		if !tt.HasText("Ready in beta (feat/draft-custom)") {
			t.Fatalf("expected draft ready hint updated to feat/draft-custom; texts=%v", tt.Texts())
		}

		// Re-open popover -> synthetic current entry for pending custom draft worktree is checked!
		tt.ClickAt(ui.Point{X: draftChip.Bounds.X + draftChip.Bounds.W/2, Y: draftChip.Bounds.Y + draftChip.Bounds.H/2})
		if !app.IsWherePopoverOpen() {
			t.Fatal("expected draft worktree popover reopened")
		}
		if draftOpt, ok := tt.AccessByRole(ui.RoleListItem, "feat/draft-custom"); !ok || !draftOpt.Selected {
			t.Fatalf("expected synthetic draft worktree RoleOption feat/draft-custom selected; ok=%v acc=%+v", ok, draftOpt)
		}

		// 2. Switching to existing worktree feat/beta-ui in draft mode updates chip & ready hint too!
		featOpt, ok := tt.AccessByRole(ui.RoleListItem, "feat/beta-ui")
		if !ok {
			t.Fatalf("missing existing feat/beta-ui RoleOption in draft mode; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: featOpt.Bounds.X + featOpt.Bounds.W/2, Y: featOpt.Bounds.Y + featOpt.Bounds.H/2})
		if app.IsWherePopoverOpen() || app.DraftWorktreeID() != "wt-beta-feat" {
			t.Fatalf("expected draft switched to wt-beta-feat; open=%v wtID=%q", app.IsWherePopoverOpen(), app.DraftWorktreeID())
		}
		if _, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui"); !ok {
			t.Fatalf("expected draft composer chip showing feat/beta-ui; access=%+v", tt.AccessAll())
		}
		if !tt.HasText("Ready in beta (feat/beta-ui)") {
			t.Fatalf("expected draft ready hint updated to feat/beta-ui; texts=%v", tt.Texts())
		}
	})
}

func hasDrawnSpinnerPixels(tt *ui.Tester, container ui.Rect) bool {
	img := tt.Image()
	if img == nil || container.W <= 0 || container.H <= 0 {
		return false
	}
	// Sample the leading 16x16 slot inside the container (left-aligned with 6-12px horizontal padding, vertically centered).
	bounds := img.Bounds()
	x0 := max(bounds.Min.X, int(container.X)+4)
	x1 := min(bounds.Max.X, int(container.X)+26)
	y0 := max(bounds.Min.Y, int(container.Y+container.H/2)-8)
	y1 := min(bounds.Max.Y, int(container.Y+container.H/2)+8)
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	// Count pixels differing from the container's corner background color.
	bg := img.RGBAAt(max(bounds.Min.X, int(container.X)+2), max(bounds.Min.Y, int(container.Y)+2))
	diff := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			dr := int(px.R) - int(bg.R)
			dg := int(px.G) - int(bg.G)
			db := int(px.B) - int(bg.B)
			if dr*dr+dg*dg+db*db > 120 {
				diff++
			}
		}
	}
	return diff >= 8
}

func hasSpinnerInBounds(tt *ui.Tester, container ui.Rect, wantName string) bool {
	for _, acc := range tt.AccessAll() {
		if acc.Role != ui.RoleStatus {
			continue
		}
		if wantName != "" && acc.Name != wantName {
			continue
		}
		if acc.Bounds.W >= 12 && acc.Bounds.W <= 16 && acc.Bounds.H >= 12 && acc.Bounds.H <= 16 &&
			acc.Bounds.X >= container.X-1 && acc.Bounds.X+acc.Bounds.W <= container.X+container.W+1 &&
			acc.Bounds.Y >= container.Y-1 && acc.Bounds.Y+acc.Bounds.H <= container.Y+container.H+1 {
			return true
		}
	}
	return false
}

func TestWorktreeAnimatedCreationAndSwitchFeedbackBilingual(t *testing.T) {
	for _, tc := range []struct {
		locale           string
		popupTitle       string
		createAutoLabel  string
		inputPlaceholder string
		submitBtn        string
		creatingBtn      string
		creatingStatus   string
		chipCreating     string
		toastCreated     string
		switchingStatus  string
		chipSwitching    string
		toastMoved       string
	}{
		{
			locale:           "en-US",
			popupTitle:       "Select Thread Worktree",
			createAutoLabel:  "New isolated worktree",
			inputPlaceholder: "Worktree / branch name (e.g. feat/login)…",
			submitBtn:        "Create & Move",
			creatingBtn:      "Creating…",
			creatingStatus:   "Creating worktree \u201cfeat/slow-wt\u201d…",
			chipCreating:     "Creating feat/slow-wt…",
			toastCreated:     "Created & switched to worktree (feat/slow-wt).",
			switchingStatus:  "Switching to worktree \u201cdevelop\u201d…",
			chipSwitching:    "Switching…",
			toastMoved:       "Moved thread to worktree (develop).",
		},
		{
			locale:           "zh-CN",
			popupTitle:       "选择会话工作树",
			createAutoLabel:  "新建隔离工作树",
			inputPlaceholder: "输入工作树 / 分支名称（如 feat/login）…",
			submitBtn:        "创建并切换",
			creatingBtn:      "正在创建…",
			creatingStatus:   "正在创建工作树「feat/slow-wt」…",
			chipCreating:     "正在创建 feat/slow-wt…",
			toastCreated:     "已创建并切换至工作树（feat/slow-wt）。",
			switchingStatus:  "正在切换至工作树「develop」…",
			chipSwitching:    "正在切换…",
			toastMoved:       "已将会话切换至工作树（develop）。",
		},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			srv := newWorkbenchUXMockServer()
			blockCreate := make(chan struct{})
			srv.blockMoveWTCh = blockCreate
			createClosed := false
			defer func() {
				if !createClosed {
					close(blockCreate)
				}
			}()

			app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
			if tc.locale == "zh-CN" {
				if err := app.Vim().Registry().Execute(vim.ActionToggleLocale, nil); err != nil {
					t.Fatalf("switch locale to zh-CN: %v", err)
				}
				tt.Frame()
			}
			if app.EffectiveLocale() != tc.locale {
				t.Fatalf("expected locale %q, got %q", tc.locale, app.EffectiveLocale())
			}

			if err := tt.Click("Beta feature session"); err != nil {
				t.Fatalf("select Beta feature session: %v", err)
			}

			// 1. Open popover and verify drill-in chevron cue on "New isolated worktree" row.
			chip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
			if !ok {
				t.Fatalf("[%s] missing worktree chip for feat/beta-ui; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: chip.Bounds.X + chip.Bounds.W/2, Y: chip.Bounds.Y + chip.Bounds.H/2})
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] expected worktree popover open", tc.locale)
			}
			createAutoRow, ok := tt.AccessByRole(ui.RoleButton, tc.createAutoLabel)
			if !ok {
				t.Fatalf("[%s] missing %q button; access=%+v", tc.locale, tc.createAutoLabel, tt.AccessAll())
			}
			if chevronRect, foundChevron := tt.Find("›"); !foundChevron ||
				chevronRect.Y < createAutoRow.Bounds.Y-2 || chevronRect.Y > createAutoRow.Bounds.Y+createAutoRow.Bounds.H+2 {
				// Note: the composer chip also contains "›" ("beta › feat/beta-ui"), so verify the chevron is present inside the create row or texts.
				if !tt.HasExactText("›") {
					t.Fatalf("[%s] expected drill-in chevron '›' on %q row; texts=%v", tc.locale, tc.createAutoLabel, tt.Texts())
				}
			}

			// 2. Enter custom-naming submenu, type "feat/slow-wt", and submit while RPC is blocked.
			if err := tt.Click(tc.createAutoLabel); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.createAutoLabel, err)
			}
			focusTextFieldByLabel(t, tt, tc.inputPlaceholder)
			tt.Type("feat/slow-wt")
			if err := tt.Click(tc.submitBtn); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.submitBtn, err)
			}
			waitForCondition(t, tt, 3*time.Second, func() bool {
				srv.mu.Lock()
				n := len(srv.moveWTCalls)
				srv.mu.Unlock()
				return n == 1
			}, "blocked MoveSessionWorktree create call reached server")
			tt.Frame()

			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] popover must stay open while creating worktree", tc.locale)
			}
			wtPanel, ok := tt.AccessByRole(ui.RolePopup, tc.popupTitle)
			if !ok {
				t.Fatalf("[%s] missing RolePopup %q while creating", tc.locale, tc.popupTitle)
			}
			if !tt.HasText(tc.creatingStatus) {
				t.Fatalf("[%s] expected creating status %q in popover; texts=%v", tc.locale, tc.creatingStatus, tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleStatus, tc.creatingStatus); !ok {
				t.Fatalf("[%s] expected RoleStatus %q while creating; access=%+v", tc.locale, tc.creatingStatus, tt.AccessAll())
			}
			if !hasSpinnerInBounds(tt, wtPanel.Bounds, tc.creatingStatus) {
				t.Fatalf("[%s] expected 14x14 animated spinner inside where-moving-status; panel=%+v access=%+v", tc.locale, wtPanel.Bounds, tt.AccessAll())
			}
			creatingBtnAcc, ok := tt.AccessByRole(ui.RoleButton, tc.creatingBtn)
			if !ok || !creatingBtnAcc.Disabled {
				t.Fatalf("[%s] expected disabled submit button %q while creating; ok=%v acc=%+v", tc.locale, tc.creatingBtn, ok, creatingBtnAcc)
			}
			busyChip, ok := tt.AccessByRole(ui.RoleButton, tc.chipCreating)
			if !ok || !busyChip.Disabled || busyChip.Description != tc.creatingStatus {
				t.Fatalf("[%s] expected disabled composer worktree chip %q with tooltip %q while creating; ok=%v acc=%+v",
					tc.locale, tc.chipCreating, tc.creatingStatus, ok, busyChip)
			}
			if !hasDrawnSpinnerPixels(tt, busyChip.Bounds) {
				t.Fatalf("[%s] expected animated spinner drawn inside composer worktree chip while creating; chip=%+v", tc.locale, busyChip.Bounds)
			}

			// 3. Release create RPC -> popover closes, spinner unmounts, chip updates, creation toast appears.
			close(blockCreate)
			createClosed = true
			waitForCondition(t, tt, 3*time.Second, func() bool {
				return !app.IsWherePopoverOpen() && strings.HasPrefix(app.ActiveThreadWorktreeID(), "wt-moved-")
			}, "custom worktree creation settled")
			tt.Frame()

			settledChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/slow-wt")
			if !ok || settledChip.Disabled {
				t.Fatalf("[%s] expected enabled composer worktree chip updated to feat/slow-wt; ok=%v acc=%+v", tc.locale, ok, settledChip)
			}
			if hasSpinnerInBounds(tt, settledChip.Bounds, "") {
				t.Fatalf("[%s] expected spinner unmounted from composer chip after creation settled; chip=%+v access=%+v", tc.locale, settledChip.Bounds, tt.AccessAll())
			}
			if !tt.HasText(tc.toastCreated) {
				t.Fatalf("[%s] expected creation toast %q; texts=%v", tc.locale, tc.toastCreated, tt.Texts())
			}

			// 4. Switch to existing worktree ("develop") while blocked -> shows switching status, row spinner, chip spinner.
			blockSwitch := make(chan struct{})
			switchClosed := false
			defer func() {
				if !switchClosed {
					close(blockSwitch)
				}
			}()
			srv.mu.Lock()
			srv.blockMoveWTCh = blockSwitch
			srv.mu.Unlock()

			tt.ClickAt(ui.Point{X: settledChip.Bounds.X + settledChip.Bounds.W/2, Y: settledChip.Bounds.Y + settledChip.Bounds.H/2})
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] expected worktree popover reopened for switch test", tc.locale)
			}
			devOpt, ok := tt.AccessByRole(ui.RoleListItem, "develop")
			if !ok {
				t.Fatalf("[%s] missing develop option; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: devOpt.Bounds.X + devOpt.Bounds.W/2, Y: devOpt.Bounds.Y + devOpt.Bounds.H/2})
			waitForCondition(t, tt, 3*time.Second, func() bool {
				srv.mu.Lock()
				n := len(srv.moveWTCalls)
				srv.mu.Unlock()
				return n == 2
			}, "blocked MoveSessionWorktree switch call reached server")
			tt.Frame()

			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] popover must stay open while switching worktree", tc.locale)
			}
			if !tt.HasText(tc.switchingStatus) {
				t.Fatalf("[%s] expected switching status %q in popover; texts=%v", tc.locale, tc.switchingStatus, tt.Texts())
			}
			devOptBusy, ok := tt.AccessByRole(ui.RoleListItem, "develop")
			if !ok {
				t.Fatalf("[%s] missing develop row while switching", tc.locale)
			}
			if !hasSpinnerInBounds(tt, devOptBusy.Bounds, tc.switchingStatus) {
				t.Fatalf("[%s] expected 14x14 animated row spinner in leading slot of develop row; row=%+v access=%+v", tc.locale, devOptBusy.Bounds, tt.AccessAll())
			}
			switchChip, ok := tt.AccessByRole(ui.RoleButton, tc.chipSwitching)
			if !ok || !switchChip.Disabled || switchChip.Description != tc.switchingStatus {
				t.Fatalf("[%s] expected disabled composer worktree chip %q with tooltip %q while switching; ok=%v acc=%+v",
					tc.locale, tc.chipSwitching, tc.switchingStatus, ok, switchChip)
			}
			if !hasDrawnSpinnerPixels(tt, switchChip.Bounds) {
				t.Fatalf("[%s] expected animated spinner drawn inside composer chip while switching; chip=%+v", tc.locale, switchChip.Bounds)
			}

			close(blockSwitch)
			switchClosed = true
			waitForCondition(t, tt, 3*time.Second, func() bool {
				return !app.IsWherePopoverOpen() && app.ActiveThreadWorktreeID() == "wt-beta-main"
			}, "worktree switch to develop settled")
			tt.Frame()

			if _, ok := findRoleAccessContaining(tt, ui.RoleButton, "develop"); !ok {
				t.Fatalf("[%s] expected composer chip updated to develop after switch; access=%+v", tc.locale, tt.AccessAll())
			}
			if !tt.HasText(tc.toastMoved) {
				t.Fatalf("[%s] expected switch toast %q; texts=%v", tc.locale, tc.toastMoved, tt.Texts())
			}
		})
	}
}

func TestWorktreeDraftStartingAnimatedStatusBilingual(t *testing.T) {
	for _, tc := range []struct {
		locale           string
		openProjBtn      string
		createAutoLabel  string
		inputPlaceholder string
		submitBtn        string
		wantStartStatus  string
		wantChipCreating string
		wantChipTip      string
	}{
		{
			locale:           "en-US",
			openProjBtn:      "Browse Local Folder…",
			createAutoLabel:  "New isolated worktree",
			inputPlaceholder: "Worktree / branch name (e.g. feat/login)…",
			submitBtn:        "Create & Move",
			wantStartStatus:  "Creating worktree \u201cfeat/draft-anim\u201d & starting codex…",
			wantChipCreating: "Creating feat/draft-anim…",
			wantChipTip:      "Creating worktree \u201cfeat/draft-anim\u201d…",
		},
		{
			locale:           "zh-CN",
			openProjBtn:      "浏览本地文件夹…",
			createAutoLabel:  "新建隔离工作树",
			inputPlaceholder: "输入工作树 / 分支名称（如 feat/login）…",
			submitBtn:        "创建并切换",
			wantStartStatus:  "正在创建工作树「feat/draft-anim」并启动 codex…",
			wantChipCreating: "正在创建 feat/draft-anim…",
			wantChipTip:      "正在创建工作树「feat/draft-anim」…",
		},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			gate := make(chan struct{})
			srv := newDraftFlowMockServer()
			srv.createSessionGate = gate
			pool := connectDraftFlowPool(t, srv)
			repo := makeTempGitRepo(t, "draft-wt-anim-repo")

			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
				Pool:          pool,
				DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
					return repo, nil
				},
			})
			gateClosed := false
			defer func() {
				if !gateClosed {
					close(gate)
				}
				app.Close()
			}()

			tt := ui.NewTester(app.View, 1180, 760)
			if err := tt.Click(tc.openProjBtn); err != nil {
				t.Fatalf("[%s] open project: %v", tc.locale, err)
			}
			waitForCondition(t, tt, 3*time.Second, func() bool {
				return !app.IsProjectModalOpen() && app.ProjectCount() == 1
			}, "project opened")

			// Select custom draft worktree name "feat/draft-anim".
			chip, ok := findRoleAccessContaining(tt, ui.RoleButton, "main")
			if !ok {
				t.Fatalf("[%s] missing initial draft worktree chip; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: chip.Bounds.X + chip.Bounds.W/2, Y: chip.Bounds.Y + chip.Bounds.H/2})
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] expected draft worktree popover open", tc.locale)
			}
			if err := tt.Click(tc.createAutoLabel); err != nil {
				t.Fatalf("[%s] click %q: %v", tc.locale, tc.createAutoLabel, err)
			}
			focusTextFieldByLabel(t, tt, tc.inputPlaceholder)
			tt.Type("feat/draft-anim")
			if err := tt.Click(tc.submitBtn); err != nil {
				t.Fatalf("[%s] submit custom draft worktree: %v", tc.locale, err)
			}

			// Trigger session creation without prompt so centered draft-starting-status & chip mascot show (no composer-starting-status).
			if err := app.Vim().Registry().Execute(vim.ActionNewThread, nil); err != nil {
				t.Fatalf("[%s] execute new thread: %v", tc.locale, err)
			}
			tt.Frame()

			startAcc, ok := tt.AccessByRole(ui.RoleStatus, tc.wantStartStatus)
			if !ok {
				t.Fatalf("[%s] expected RoleStatus %q while creating draft worktree session; texts=%v access=%+v",
					tc.locale, tc.wantStartStatus, tt.Texts(), tt.AccessAll())
			}
			startMatches := 0
			for _, acc := range tt.AccessAll() {
				if acc.Role == ui.RoleStatus && acc.Name == tc.wantStartStatus {
					startMatches++
				}
			}
			if startMatches != 1 {
				t.Fatalf("[%s] expected exactly 1 RoleStatus %q (centered stage only, no composer-starting-status), got %d; access=%+v",
					tc.locale, tc.wantStartStatus, startMatches, tt.AccessAll())
			}
			if startAcc.Bounds.H < 80 {
				t.Fatalf("[%s] expected centered mascot + label stage height >= 80dp, got %+v", tc.locale, startAcc.Bounds)
			}
			busyChip, ok := tt.AccessByRole(ui.RoleButton, tc.wantChipCreating)
			if !ok || !busyChip.Disabled || busyChip.Description != tc.wantChipTip {
				t.Fatalf("[%s] expected disabled composer worktree chip %q (tip=%q) during draft worktree creation; ok=%v acc=%+v",
					tc.locale, tc.wantChipCreating, tc.wantChipTip, ok, busyChip)
			}
			if !hasDrawnSpinnerPixels(tt, busyChip.Bounds) {
				t.Fatalf("[%s] expected animated mascot pixels drawn inside composer chip during draft worktree creation; chip=%+v", tc.locale, busyChip.Bounds)
			}

			// Release CreateSession and verify state settles cleanly.
			close(gate)
			gateClosed = true
			waitForCondition(t, tt, 3*time.Second, func() bool {
				return app.ActiveThreadID() != ""
			}, "draft session with worktree created")
			tt.Frame()
			if _, stillStarting := tt.AccessByRole(ui.RoleStatus, tc.wantStartStatus); stillStarting {
				t.Fatalf("[%s] expected starting status cleared after session creation", tc.locale)
			}
		})
	}
}
