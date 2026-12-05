package gui_test

import (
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
			accessChip:    "Supervised",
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
			accessChip:    "需批准",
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
			accessChip:    "Supervised",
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

			tt := ui.NewTester(app.View, tc.winW, tc.winH)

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
				if acc.Role == ui.RoleOption &&
					acc.Bounds.X >= wtPanel.Bounds.X &&
					acc.Bounds.X+acc.Bounds.W <= wtPanel.Bounds.X+wtPanel.Bounds.W+1 {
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
			tt.ClickAt(accChip.Bounds.X+accChip.Bounds.W/2, accChip.Bounds.Y+accChip.Bounds.H/2)
			if !app.IsAccessPopoverOpen() {
				t.Fatal("expected access popover open")
			}
			accessPanel, ok := tt.AccessByRole(ui.RolePopup, tc.accessPopup)
			if !ok {
				t.Fatalf("missing Access RolePopup %q; access=%+v", tc.accessPopup, tt.AccessAll())
			}
			for _, optName := range tc.accessOptions {
				opt, ok := tt.AccessByRole(ui.RoleOption, optName)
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
		locale            string
		title             string
		currentBadge      string
		searchLabel       string
		createAutoLabel   string
		createNamedFmt    string
		forbiddenGlobal   []string
		forbiddenInPopup  []string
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
			srv := newT3UXMockServer()
			srv.branches = map[string][]protocol.BranchRef{
				"proj-beta": {
					{Name: "feat/beta-ui", Current: true, WorktreeID: "wt-beta-feat"},
					{Name: "develop", IsDefault: true, WorktreeID: "wt-beta-main"},
					{Name: "feat/isolated-new"},
				},
			}

			app, _, tt := setupT3UXLiveApp(t, srv, "")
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
			tt.ClickAt(accWhereChip.Bounds.X+accWhereChip.Bounds.W/2, accWhereChip.Bounds.Y+accWhereChip.Bounds.H/2)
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

			curOpt, ok := tt.AccessByRole(ui.RoleOption, "feat/beta-ui")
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
			devOpt, ok := tt.AccessByRole(ui.RoleOption, "develop")
			if !ok {
				t.Fatalf("[%s] missing develop RoleOption; access=%+v", tc.locale, tt.AccessAll())
			}
			tt.ClickAt(devOpt.Bounds.X+devOpt.Bounds.W/2, devOpt.Bounds.Y+devOpt.Bounds.H/2)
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
			tt.ClickAt(accDevChip.Bounds.X+accDevChip.Bounds.W/2, accDevChip.Bounds.Y+accDevChip.Bounds.H/2)
			if !app.IsWherePopoverOpen() {
				t.Fatalf("[%s] expected worktree popover reopened", tc.locale)
			}
			if devChecked, ok := tt.AccessByRole(ui.RoleOption, "develop"); !ok || !devChecked.Selected {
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
	srv := newT3UXMockServer()
	for i := 1; i <= 8; i++ {
		srv.worktrees["proj-beta"] = append(srv.worktrees["proj-beta"], protocol.WorktreeInfo{
			ID:        fmt.Sprintf("wt-beta-extra-%02d", i),
			ProjectID: "proj-beta",
			Name:      fmt.Sprintf("wt-extra-%02d", i),
			Path:      fmt.Sprintf("/ws/beta-extra-%02d", i),
			Branch:    fmt.Sprintf("feat/extra-branch-%02d", i),
		})
	}

	app, _, tt := setupT3UXLiveApp(t, srv, "")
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

	curOpt, ok := tt.AccessByRole(ui.RoleOption, "feat/beta-ui")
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
