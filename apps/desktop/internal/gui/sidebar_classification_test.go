package gui_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSidebarClassificationDefaultsPopoverBoundsAndIMENormalPreservation(t *testing.T) {
	cases := []struct {
		name          string
		w, h          int
		locale        string
		rightOpen     bool
		triggerLabel  string
		groupHeader   string
		sortHeader    string
		modeLabels    []string
		sortLabels    []string
		targetMode    string
		targetSort    string
		wantModeAfter string
		wantSortAfter string
	}{
		{
			name:          "standard-en-1380x860",
			w:             1380,
			h:             860,
			locale:        "en-US",
			triggerLabel:  "Group & sort sessions",
			groupHeader:   "Group by",
			sortHeader:    "Sort by",
			modeLabels:    []string{"Projects", "Attention", "Status", "Host", "Harness", "Recent"},
			sortLabels:    []string{"Last updated", "Created"},
			targetMode:    "Harness",
			targetSort:    "Created",
			wantModeAfter: "harness",
			wantSortAfter: "created",
		},
		{
			name:          "standard-zh-1380x860",
			w:             1380,
			h:             860,
			locale:        "zh-CN",
			triggerLabel:  "会话分组与排序",
			groupHeader:   "分组方式",
			sortHeader:    "排序方式",
			modeLabels:    []string{"按项目", "注意力", "按状态", "按主机", "按引擎", "最近"},
			sortLabels:    []string{"最近更新", "创建时间"},
			targetMode:    "按引擎",
			targetSort:    "创建时间",
			wantModeAfter: "harness",
			wantSortAfter: "created",
		},
		{
			name:          "compact-en-920x580",
			w:             920,
			h:             580,
			locale:        "en-US",
			rightOpen:     true,
			triggerLabel:  "Group & sort sessions",
			groupHeader:   "Group by",
			sortHeader:    "Sort by",
			modeLabels:    []string{"Projects", "Attention", "Status", "Host", "Harness", "Recent"},
			sortLabels:    []string{"Last updated", "Created"},
			targetMode:    "Recent",
			targetSort:    "Created",
			wantModeAfter: "recent",
			wantSortAfter: "created",
		},
		{
			name:          "compact-zh-920x580",
			w:             920,
			h:             580,
			locale:        "zh-CN",
			rightOpen:     true,
			triggerLabel:  "会话分组与排序",
			groupHeader:   "分组方式",
			sortHeader:    "排序方式",
			modeLabels:    []string{"按项目", "注意力", "按状态", "按主机", "按引擎", "最近"},
			sortLabels:    []string{"最近更新", "创建时间"},
			targetMode:    "最近",
			targetSort:    "创建时间",
			wantModeAfter: "recent",
			wantSortAfter: "created",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, float32(tc.w), float32(tc.h))
			if tc.rightOpen {
				if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
					t.Fatalf("open right panel: %v", err)
				}
				tt.Frame()
			}

			// 1. Defaults: "projects" + "updated" + NORMAL IME-off.
			if app.SidebarView() != "projects" {
				t.Fatalf("[%s] expected default SidebarView='projects', got %q", tc.name, app.SidebarView())
			}
			if app.SidebarSort() != "updated" {
				t.Fatalf("[%s] expected default SidebarSort='updated', got %q", tc.name, app.SidebarSort())
			}
			assertNormalIMEOff(t, tt, app, tc.name+"-initial")

			// 2. Trigger button fits strictly inside sidebar bounds with zero overflow.
			divs := splitDividerBounds(t, tt)
			if len(divs) < 1 {
				t.Fatalf("[%s] expected at least 1 splitter", tc.name)
			}
			sidebarRect := ui.Rect{X: 0, Y: 0, W: divs[0].X, H: float32(tc.h)}
			winRect := ui.Rect{X: 0, Y: 0, W: float32(tc.w), H: float32(tc.h)}

			trig := requireAccess(t, tt, ui.RoleButton, tc.triggerLabel)
			assertRectInside(t, tc.name+" trigger inside sidebar", trig.Bounds, sidebarRect)

			// 3. Click trigger -> opens popover while keeping Vim NORMAL + IME-off intact!
			tt.ClickAt(ui.Point{X: trig.Bounds.X + trig.Bounds.W/2, Y: trig.Bounds.Y + trig.Bounds.H/2})
			if !app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] expected sidebar group popover open after clicking trigger", tc.name)
			}
			assertNormalIMEOff(t, tt, app, tc.name+"-popover-open")

			// Popover menu & all 6+2 RoleMenuItemRadio items fit cleanly inside viewport with zero clipping.
			menuAcc := requireAccess(t, tt, ui.RoleMenu, tc.triggerLabel)
			assertRectInside(t, tc.name+" popover menu inside window", menuAcc.Bounds, winRect)
			if !tt.HasText(tc.groupHeader) || !tt.HasText(tc.sortHeader) {
				t.Fatalf("[%s] popover missing section headers %q / %q; texts=%v", tc.name, tc.groupHeader, tc.sortHeader, tt.Texts())
			}
			for i, lbl := range tc.modeLabels {
				opt := requireAccess(t, tt, ui.RoleMenuItemRadio, lbl)
				assertRectInside(t, tc.name+" mode option "+lbl+" inside window", opt.Bounds, winRect)
				wantChecked := i == 0 // Projects is active by default
				if opt.Checked != wantChecked {
					t.Fatalf("[%s] mode %q Checked=%v, want %v", tc.name, lbl, opt.Checked, wantChecked)
				}
			}
			for i, lbl := range tc.sortLabels {
				opt := requireAccess(t, tt, ui.RoleMenuItemRadio, lbl)
				assertRectInside(t, tc.name+" sort option "+lbl+" inside window", opt.Bounds, winRect)
				wantChecked := i == 0 // Last updated is active by default
				if opt.Checked != wantChecked {
					t.Fatalf("[%s] sort %q Checked=%v, want %v", tc.name, lbl, opt.Checked, wantChecked)
				}
			}
			assertStrictNoTelemetryCopy(t, "sidebar-group-popover-"+tc.name, tt.Texts())

			// 4. Escape closes popover cleanly and preserves NORMAL + IME-off.
			tt.Key(0, ui.KeyEscape)
			if app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] expected Escape to close sidebar group popover", tc.name)
			}
			assertNormalIMEOff(t, tt, app, tc.name+"-after-esc")

			// 5. Reopen via ActionSidebarToggleGroupMenu, pick mode -> updates mode, closes popover, keeps NORMAL + IME-off.
			if err := app.Vim().Registry().Execute(vim.ActionSidebarToggleGroupMenu, nil); err != nil {
				t.Fatalf("[%s] execute ActionSidebarToggleGroupMenu: %v", tc.name, err)
			}
			tt.Frame()
			if !app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] expected popover open after ActionSidebarToggleGroupMenu", tc.name)
			}
			modeOpt := requireAccess(t, tt, ui.RoleMenuItemRadio, tc.targetMode)
			tt.ClickAt(ui.Point{X: modeOpt.Bounds.X + modeOpt.Bounds.W/2, Y: modeOpt.Bounds.Y + modeOpt.Bounds.H/2})
			if app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] selecting mode option should close popover", tc.name)
			}
			if app.SidebarView() != tc.wantModeAfter {
				t.Fatalf("[%s] SidebarView = %q, want %q", tc.name, app.SidebarView(), tc.wantModeAfter)
			}
			assertNormalIMEOff(t, tt, app, tc.name+"-after-select-mode")

			// 6. Reopen via trigger, pick sort -> updates sort, closes popover, keeps NORMAL + IME-off.
			trig = requireAccess(t, tt, ui.RoleButton, tc.triggerLabel)
			tt.ClickAt(ui.Point{X: trig.Bounds.X + trig.Bounds.W/2, Y: trig.Bounds.Y + trig.Bounds.H/2})
			sortOpt := requireAccess(t, tt, ui.RoleMenuItemRadio, tc.targetSort)
			tt.ClickAt(ui.Point{X: sortOpt.Bounds.X + sortOpt.Bounds.W/2, Y: sortOpt.Bounds.Y + sortOpt.Bounds.H/2})
			if app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] selecting sort option should close popover", tc.name)
			}
			if app.SidebarSort() != tc.wantSortAfter {
				t.Fatalf("[%s] SidebarSort = %q, want %q", tc.name, app.SidebarSort(), tc.wantSortAfter)
			}
			assertNormalIMEOff(t, tt, app, tc.name+"-after-select-sort")

			// 7. Reopen and click outside (neutral bottom status bar) -> dismisses popover while keeping NORMAL + IME-off.
			if err := app.Vim().Registry().Execute(vim.ActionSidebarToggleGroupMenu, nil); err != nil {
				t.Fatalf("[%s] reopen via ActionSidebarToggleGroupMenu: %v", tc.name, err)
			}
			tt.Frame()
			if !app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] expected popover reopened", tc.name)
			}
			tt.ClickAt(ui.Point{X: sidebarRect.W + 40, Y: float32(tc.h) - 10})
			if app.IsSidebarGroupMenuOpen() {
				t.Fatalf("[%s] expected outside click to dismiss popover", tc.name)
			}
			assertNormalIMEOff(t, tt, app, tc.name+"-after-outside-click")
		})
	}
}

func TestSidebarAllSixModesSortOrdersCollapseSearchAndEmptyProjects(t *testing.T) {
	base := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-alpha", HostID: srv.hostID, Name: "alpha", RootPath: "/ws/alpha", DefaultBranch: "main"},
		{ID: "proj-empty", HostID: srv.hostID, Name: "empty-lab", RootPath: "/ws/empty-lab", DefaultBranch: "main"},
		{ID: "proj-beta", HostID: srv.hostID, Name: "beta", RootPath: "/ws/beta", DefaultBranch: "main"},
	}
	srv.worktrees["proj-alpha"] = []protocol.WorktreeInfo{
		{ID: "wt-a-main", ProjectID: "proj-alpha", Name: "main", Path: "/ws/alpha", Branch: "main", IsMain: true},
	}
	srv.worktrees["proj-empty"] = []protocol.WorktreeInfo{
		{ID: "wt-e-main", ProjectID: "proj-empty", Name: "main", Path: "/ws/empty-lab", Branch: "main", IsMain: true},
	}
	srv.worktrees["proj-beta"] = []protocol.WorktreeInfo{
		{ID: "wt-b-main", ProjectID: "proj-beta", Name: "main", Path: "/ws/beta", Branch: "main", IsMain: true},
	}
	// Deliberately invert CreatedAt vs UpdatedAt across threads so updated vs created orderings differ!
	// Inside proj-alpha:
	//   sess-a-old-created: CreatedAt = -4h (older), UpdatedAt = -1m (newer!)  [WaitingApproval, OMP]
	//   sess-a-new-created: CreatedAt = -10m (newer!), UpdatedAt = -30m (older) [Running, Codex]
	// Inside proj-beta:
	//   sess-b-settled:     CreatedAt = -2h, UpdatedAt = -5m                   [Idle, OpenCode]
	//   sess-b-agy:         CreatedAt = -5m (newest created!), UpdatedAt = -1h (oldest updated!) [Idle, Antigravity]
	srv.sessions = []protocol.Session{
		{
			ID: "sess-a-old-created", ProjectID: "proj-alpha", HostID: srv.hostID, WorktreeID: "wt-a-main",
			Title: "Alpha approval task", Harness: protocol.HarnessOMP, Status: protocol.SessionWaitingApproval,
			CreatedAt: base.Add(-4 * time.Hour), UpdatedAt: base.Add(-1 * time.Minute),
		},
		{
			ID: "sess-a-new-created", ProjectID: "proj-alpha", HostID: srv.hostID, WorktreeID: "wt-a-main",
			Title: "Alpha active worker", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			CreatedAt: base.Add(-10 * time.Minute), UpdatedAt: base.Add(-30 * time.Minute),
		},
		{
			ID: "sess-b-settled", ProjectID: "proj-beta", HostID: srv.hostID, WorktreeID: "wt-b-main",
			Title: "Beta docs polish", Harness: protocol.HarnessOpenCode, Status: protocol.SessionIdle,
			CreatedAt: base.Add(-2 * time.Hour), UpdatedAt: base.Add(-5 * time.Minute),
		},
		{
			ID: "sess-b-agy", ProjectID: "proj-beta", HostID: srv.hostID, WorktreeID: "wt-b-main",
			Title: "Beta ACP smoke", Harness: protocol.HarnessAntigravity, Status: protocol.SessionIdle,
			CreatedAt: base.Add(-5 * time.Minute), UpdatedAt: base.Add(-1 * time.Hour),
		},
	}
	srv.approvals["sess-a-old-created"] = []protocol.ApprovalRequest{
		{ApprovalID: "appr-cls-1", SessionID: "sess-a-old-created", Kind: protocol.ApprovalCommand, Command: "go test ./..."},
	}

	pool := connectUpgradePool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Alpha approval task") && tt.HasText("Beta ACP smoke")
	}, "all mock sessions hydrated")

	// 1. Default "projects" + "updated":
	//    - Empty project "empty-lab" stays visible with "No threads yet".
	//    - Inside proj-alpha: sess-a-old-created (-1m) precedes sess-a-new-created (-30m).
	//    - Inside proj-beta: sess-b-settled (-5m) precedes sess-b-agy (-1h).
	//    - Child cards omit redundant project badge "AL" (appears ONLY once on folder header, not 3 times!).
	if !tt.HasText("▾ alpha") || !tt.HasText("▾ empty-lab") || !tt.HasText("No threads yet") || !tt.HasText("▾ beta") {
		t.Fatalf("projects view missing project folders or empty project retention; texts=%v", tt.Texts())
	}
	alBadgeCount := 0
	for _, txt := range tt.Texts() {
		if txt == "AL" {
			alBadgeCount++
		}
	}
	if alBadgeCount != 1 {
		t.Fatalf("expected project badge 'AL' rendered once on folder header (2-line child cards omit project badge), got %d", alBadgeCount)
	}
	wantProjectsUpdated := []string{"sess-a-old-created", "sess-a-new-created", "sess-b-settled", "sess-b-agy"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantProjectsUpdated) {
		t.Fatalf("projects/updated FlatThreadIDs = %v, want %v", got, wantProjectsUpdated)
	}

	// Switch sort to "created" -> flips thread order inside BOTH proj-alpha and proj-beta!
	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortCreated, nil); err != nil {
		t.Fatalf("execute ActionSidebarSortCreated: %v", err)
	}
	tt.Frame()
	wantProjectsCreated := []string{"sess-a-new-created", "sess-a-old-created", "sess-b-agy", "sess-b-settled"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantProjectsCreated) {
		t.Fatalf("projects/created FlatThreadIDs = %v, want %v", got, wantProjectsCreated)
	}

	// Restore sort to "updated".
	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortUpdated, nil); err != nil {
		t.Fatalf("execute ActionSidebarSortUpdated: %v", err)
	}
	tt.Frame()

	// 2. "recent" view: flat chronological list ordered strictly by UpdatedAt vs CreatedAt, NO bottom drawers!
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewRecent, nil); err != nil {
		t.Fatalf("execute ActionSidebarViewRecent: %v", err)
	}
	tt.Frame()
	wantRecentUpdated := []string{"sess-a-old-created", "sess-b-settled", "sess-a-new-created", "sess-b-agy"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantRecentUpdated) {
		t.Fatalf("recent/updated FlatThreadIDs = %v, want %v", got, wantRecentUpdated)
	}
	if _, hasWorkingDrawer := tt.AccessByRole(ui.RoleButton, "Working"); hasWorkingDrawer {
		t.Fatalf("recent flat view must not show bottom Working drawer button; texts=%v", tt.Texts())
	}
	if _, hasSettledDrawer := tt.AccessByRole(ui.RoleButton, "Settled"); hasSettledDrawer {
		t.Fatalf("recent flat view must not show bottom Settled drawer button; texts=%v", tt.Texts())
	}
	// In 3-line card modes, project badge "AL" renders on each alpha thread card (2 cards).
	alBadgeCount = 0
	for _, txt := range tt.Texts() {
		if txt == "AL" {
			alBadgeCount++
		}
	}
	if alBadgeCount != 2 {
		t.Fatalf("expected 3-line cards in recent view to render 'AL' on both alpha threads, got %d", alBadgeCount)
	}

	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortCreated, nil); err != nil {
		t.Fatalf("sort created in recent view: %v", err)
	}
	tt.Frame()
	wantRecentCreated := []string{"sess-b-agy", "sess-a-new-created", "sess-b-settled", "sess-a-old-created"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantRecentCreated) {
		t.Fatalf("recent/created FlatThreadIDs = %v, want %v", got, wantRecentCreated)
	}

	// Reset sort back to "updated".
	_ = app.Vim().Registry().Execute(vim.ActionSidebarSortUpdated, nil)
	tt.Frame()

	// 3. "status" view: Needs You / Working / Settled collapsible sections + search bypasses collapse!
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewStatus, nil); err != nil {
		t.Fatalf("execute ActionSidebarViewStatus: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Needs You", "Working", "Settled"} {
		if !tt.HasText(want) {
			t.Fatalf("status view missing section header %q; texts=%v", want, tt.Texts())
		}
	}
	wantStatusOrder := []string{"sess-a-old-created", "sess-a-new-created", "sess-b-settled", "sess-b-agy"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantStatusOrder) {
		t.Fatalf("status/updated FlatThreadIDs = %v, want %v", got, wantStatusOrder)
	}

	// Collapse "Settled" group -> hides settled threads from FlatThreadIDs and view, keeps header visible!
	settledHdr := requireAccess(t, tt, ui.RoleButton, "Settled")
	tt.ClickAt(ui.Point{X: settledHdr.Bounds.X + settledHdr.Bounds.W/2, Y: settledHdr.Bounds.Y + settledHdr.Bounds.H/2})
	if tt.HasText("Beta docs polish") || tt.HasText("Beta ACP smoke") {
		t.Fatalf("expected collapsed Settled group threads hidden; texts=%v", tt.Texts())
	}
	if !tt.HasText("Settled") {
		t.Fatalf("expected collapsed Settled header to remain visible")
	}
	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-a-old-created", "sess-a-new-created"}) {
		t.Fatalf("expected FlatThreadIDs to omit collapsed Settled group, got %v", got)
	}

	// Search must bypass collapse and surface "Beta docs polish"!
	if err := tt.Click("Search threads & files…"); err != nil {
		t.Fatalf("focus sidebar search: %v", err)
	}
	tt.Type("docs polish")
	if !tt.HasText("Beta docs polish") {
		t.Fatalf("search must bypass collapsed status group and show matching thread; texts=%v", tt.Texts())
	}
	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-b-settled"}) {
		t.Fatalf("expected search FlatThreadIDs=[sess-b-settled], got %v", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEscape)

	// Re-expand "Settled" group.
	settledHdr = requireAccess(t, tt, ui.RoleButton, "Settled")
	tt.ClickAt(ui.Point{X: settledHdr.Bounds.X + settledHdr.Bounds.W/2, Y: settledHdr.Bounds.Y + settledHdr.Bounds.H/2})
	if !tt.HasText("Beta docs polish") {
		t.Fatalf("expected Settled group re-expanded")
	}

	// 4. "harness" view: canonical order Codex ◈, OMP ◆, OpenCode ◎, Antigravity ✦!
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewHarness, nil); err != nil {
		t.Fatalf("execute ActionSidebarViewHarness: %v", err)
	}
	tt.Frame()
	wantHarnessOrder := []string{"sess-a-new-created", "sess-a-old-created", "sess-b-settled", "sess-b-agy"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHarnessOrder) {
		t.Fatalf("harness canonical FlatThreadIDs = %v, want %v", got, wantHarnessOrder)
	}
	for _, want := range []string{"Codex", "OMP", "OpenCode", "Antigravity"} {
		requireAccess(t, tt, ui.RoleButton, want)
	}

	// Collapse OMP group and confirm it hides sess-a-old-created.
	ompHdr := requireAccess(t, tt, ui.RoleButton, "OMP")
	tt.ClickAt(ui.Point{X: ompHdr.Bounds.X + ompHdr.Bounds.W/2, Y: ompHdr.Bounds.Y + ompHdr.Bounds.H/2})
	if slices.Contains(app.FlatThreadIDs(), "sess-a-old-created") {
		t.Fatalf("expected OMP thread excluded after collapsing OMP group, got %v", app.FlatThreadIDs())
	}
	ompHdr = requireAccess(t, tt, ui.RoleButton, "OMP")
	tt.ClickAt(ui.Point{X: ompHdr.Bounds.X + ompHdr.Bounds.W/2, Y: ompHdr.Bounds.Y + ompHdr.Bounds.H/2})
}

func TestSidebarHostGroupingOrderAndSmokeTimestamps(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Smoke timestamps produce distinct deterministic orderings in Recent mode.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewRecent, nil); err != nil {
		t.Fatalf("switch to recent: %v", err)
	}
	tt.Frame()
	wantUpdated := []string{"sess-ssh-pinning", "sess-mygo-smoke", "sess-agy-acp"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantUpdated) {
		t.Fatalf("smoke recent/updated FlatThreadIDs = %v, want %v", got, wantUpdated)
	}
	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortCreated, nil); err != nil {
		t.Fatalf("switch sort to created: %v", err)
	}
	tt.Frame()
	wantCreated := []string{"sess-mygo-smoke", "sess-agy-acp", "sess-ssh-pinning"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantCreated) {
		t.Fatalf("smoke recent/created FlatThreadIDs = %v, want %v", got, wantCreated)
	}

	// 2. Host grouping puts Local first, then remotes sorted alphabetically (devbox < lab), with transport badges.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewHost, nil); err != nil {
		t.Fatalf("switch to host: %v", err)
	}
	tt.Frame()
	wantHostOrder := []string{"sess-mygo-smoke", "sess-ssh-pinning", "sess-agy-acp"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHostOrder) {
		t.Fatalf("host FlatThreadIDs = %v, want %v", got, wantHostOrder)
	}
	for _, want := range []string{"Local", "local", "devbox", "SSH", "lab", "Relay(E2EE)"} {
		if !tt.HasText(want) {
			t.Fatalf("host view missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Collapse devbox host group -> removes sess-ssh-pinning from FlatThreadIDs.
	devboxHdr := requireAccess(t, tt, ui.RoleButton, "devbox")
	tt.ClickAt(ui.Point{X: devboxHdr.Bounds.X + devboxHdr.Bounds.W/2, Y: devboxHdr.Bounds.Y + devboxHdr.Bounds.H/2})
	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-mygo-smoke", "sess-agy-acp"}) {
		t.Fatalf("host FlatThreadIDs after collapsing devbox = %v", got)
	}
}

func TestSidebarClassificationConfigPersistenceSettingsAndCommands(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, "config.toml")
	initialTOML := "# Preserve user comment\n[layout]\nstatusbar = \"minimal\"\n"
	if err := os.WriteFile(cfgPath, []byte(initialTOML), 0o600); err != nil {
		t.Fatalf("write initial config.toml: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 920, 580)

	// 1. Command mode supports all classification and sort verbs.
	cmdCases := []struct {
		cmd      string
		wantView string
		wantSort string
	}{
		{"inbox", "attention", "updated"},
		{"status", "status", "updated"},
		{"host", "host", "updated"},
		{"harness", "harness", "updated"},
		{"recent", "recent", "updated"},
		{"projects", "projects", "updated"},
		{"attention", "attention", "updated"},
		{"sort-created", "attention", "created"},
		{"sort-updated", "attention", "updated"},
	}
	for _, cc := range cmdCases {
		tt.Type(":")
		tt.Type(cc.cmd)
		tt.Key(0, ui.KeyEnter)
		if app.SidebarView() != cc.wantView || app.SidebarSort() != cc.wantSort {
			t.Fatalf("after :%s got view=%q sort=%q, want view=%q sort=%q",
				cc.cmd, app.SidebarView(), app.SidebarSort(), cc.wantView, cc.wantSort)
		}
	}

	// 2. Settings Appearance exposes all 6 views and both sort orders with zero overflow at 920x580.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings open")
	}
	if err := tt.Click("Appearance"); err != nil {
		t.Fatalf("open Appearance settings: %v", err)
	}
	// Scroll the right Settings Appearance pane down so the Window Chrome rows
	// (Default Sidebar View & Sidebar Thread Sort) are visible inside the 580px viewport.
	if acc := requireAccess(t, tt, ui.RoleRadio, "Created"); acc.Offscreen {
		tt.Scroll(ui.Point{X: 600, Y: 300}, 0, -600)
	}
	if acc := requireAccess(t, tt, ui.RoleRadio, "Created"); acc.Offscreen {
		tt.Scroll(ui.Point{X: 600, Y: 300}, 0, 1200)
	}
	winRect := ui.Rect{X: 0, Y: 0, W: 920, H: 580}
	for _, label := range []string{"Projects", "Attention", "Status", "Host", "Harness", "Recent", "Last updated", "Created"} {
		acc := requireAccess(t, tt, ui.RoleRadio, label)
		if acc.Offscreen {
			t.Fatalf("settings option %q is still offscreen after scrolling: %+v", label, acc.Bounds)
		}
		assertRectInside(t, "settings option "+label+" inside 920x580 viewport", acc.Bounds, winRect)
	}

	// Select "Host" and "Created" in Settings -> persists to config.toml preserving comments!
	hostRadio := requireAccess(t, tt, ui.RoleRadio, "Host")
	tt.ClickAt(ui.Point{X: hostRadio.Bounds.X + hostRadio.Bounds.W/2, Y: hostRadio.Bounds.Y + hostRadio.Bounds.H/2})
	createdRadio := requireAccess(t, tt, ui.RoleRadio, "Created")
	tt.ClickAt(ui.Point{X: createdRadio.Bounds.X + createdRadio.Bounds.W/2, Y: createdRadio.Bounds.Y + createdRadio.Bounds.H/2})

	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	cfgText := string(rawCfg)
	for _, wantLine := range []string{
		"# Preserve user comment",
		`sidebar_view = "host"`,
		`sidebar_sort = "created"`,
	} {
		if !strings.Contains(cfgText, wantLine) {
			t.Fatalf("config.toml missing %q;\nfull:\n%s", wantLine, cfgText)
		}
	}

	// 3. Reloading a fresh App from the same HomeDir restores both sidebar_view and sidebar_sort!
	reloaded := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		HomeDir:       homeDir,
	})
	defer reloaded.Close()
	if reloaded.SidebarView() != "host" || reloaded.SidebarSort() != "created" {
		t.Fatalf("reloaded app got view=%q sort=%q, want view='host' sort='created'",
			reloaded.SidebarView(), reloaded.SidebarSort())
	}

	// Also verify zh-CN Settings Appearance options fit inside 920x580 with zero horizontal overflow.
	ttZh := ui.NewTester(reloaded.View, 920, 580)
	ttZh.Key(ui.Cmd, ui.KeyComma)
	if err := ttZh.Click("外观"); err != nil {
		t.Fatalf("open zh-CN 外观 settings: %v", err)
	}
	for _, label := range []string{"按项目", "注意力", "按状态", "按主机", "按引擎", "最近", "最近更新", "创建时间"} {
		acc := requireAccess(t, ttZh, ui.RoleRadio, label)
		if acc.Bounds.X < winRect.X-1 || acc.Bounds.X+acc.Bounds.W > winRect.X+winRect.W+1 {
			t.Fatalf("zh-CN settings option %q horizontally overflows 920x580 viewport: %+v", label, acc.Bounds)
		}
	}
	assertStrictNoTelemetryCopy(t, "settings-sidebar-classification-zh", ttZh.Texts())
}
