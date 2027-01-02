package gui_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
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
			modeLabels:    []string{"Projects", "Attention", "Status", "Harness", "Recent"},
			sortLabels:    []string{"Last updated", "Created", "Manual"},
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
			modeLabels:    []string{"按项目", "注意力", "按状态", "按引擎", "最近"},
			sortLabels:    []string{"最近更新", "创建时间", "手动排序"},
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
			modeLabels:    []string{"Projects", "Attention", "Status", "Harness", "Recent"},
			sortLabels:    []string{"Last updated", "Created", "Manual"},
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
			modeLabels:    []string{"按项目", "注意力", "按状态", "按引擎", "最近"},
			sortLabels:    []string{"最近更新", "创建时间", "手动排序"},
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

			// Popover menu & all 5+2 RoleMenuItemRadio items fit cleanly inside viewport with zero clipping.
			// Peer "Host" / "按主机" mode is elevated to the top-level host scope bar and absent here.
			menuAcc := requireAccess(t, tt, ui.RoleMenu, tc.triggerLabel)
			assertRectInside(t, tc.name+" popover menu inside window", menuAcc.Bounds, winRect)
			if !tt.HasText(tc.groupHeader) || !tt.HasText(tc.sortHeader) {
				t.Fatalf("[%s] popover missing section headers %q / %q; texts=%v", tc.name, tc.groupHeader, tc.sortHeader, tt.Texts())
			}
			for _, forbidden := range []string{"Host", "按主机"} {
				if _, found := tt.AccessByRole(ui.RoleMenuItemRadio, forbidden); found {
					t.Fatalf("[%s] deprecated peer host mode %q must not appear in Group-By popover", tc.name, forbidden)
				}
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

	// 0. Single-host setup renders a top-header host switcher inside the 44px bar (above + New thread / search),
	//    with no redundant inline "All Hosts" pill row. Clicking opens an anchored popover with ZERO layout shift
	//    on the sidebar actions/projects below, preserving Vim NORMAL + IME-off.
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("single-host host switcher popover must start closed")
	}
	if _, hasAllHosts := tt.AccessByRole(ui.RoleButton, "All Hosts"); hasAllHosts {
		t.Fatalf("single-host setup must not render All Hosts button when collapsed; all=%+v", tt.AccessAll())
	}
	hostStatusBtn := requireAccess(t, tt, ui.RoleButton, "Connected · uxbox")
	newThreadBtnBefore := requireAccess(t, tt, ui.RoleButton, "New thread")
	alphaHdrBefore := requireAccess(t, tt, ui.RoleButton, "alpha")
	if hostStatusBtn.Bounds.Y+hostStatusBtn.Bounds.H > 44.5 {
		t.Fatalf("single-host switcher trigger must sit inside 44px top header; bounds=%+v", hostStatusBtn.Bounds)
	}
	if !(hostStatusBtn.Bounds.Y+hostStatusBtn.Bounds.H < newThreadBtnBefore.Bounds.Y) {
		t.Fatalf("single-host switcher trigger must sit above + New thread; host=%+v newThread=%+v", hostStatusBtn.Bounds, newThreadBtnBefore.Bounds)
	}
	if !tt.HasText("uxbox") {
		t.Fatalf("single-host header switcher must display host name 'uxbox'; texts=%v", tt.Texts())
	}
	assertNormalIMEOff(t, tt, app, "single-host-before-popover")

	tt.ClickAt(ui.Point{X: hostStatusBtn.Bounds.X + hostStatusBtn.Bounds.W/2, Y: hostStatusBtn.Bounds.Y + hostStatusBtn.Bounds.H/2})
	if !app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover open after clicking Connected · uxbox header trigger")
	}
	assertNormalIMEOff(t, tt, app, "single-host-popover-open")
	// Zero layout shift: + New thread and alpha project header Y bounds must remain identical!
	newThreadBtnOpen := requireAccess(t, tt, ui.RoleButton, "New thread")
	alphaHdrOpen := requireAccess(t, tt, ui.RoleButton, "alpha")
	if newThreadBtnOpen.Bounds.Y != newThreadBtnBefore.Bounds.Y || alphaHdrOpen.Bounds.Y != alphaHdrBefore.Bounds.Y {
		t.Fatalf("opening host switcher popover shifted sidebar layout below! newThread Y: %.1f->%.1f, alpha Y: %.1f->%.1f",
			newThreadBtnBefore.Bounds.Y, newThreadBtnOpen.Bounds.Y, alphaHdrBefore.Bounds.Y, alphaHdrOpen.Bounds.Y)
	}
	if _, hasAllHosts := tt.AccessByRole(ui.RoleButton, "All Hosts"); hasAllHosts {
		t.Fatalf("single-host expanded details popover must not render All Hosts filter button; all=%+v", tt.AccessAll())
	}
	for _, want := range []string{"uxbox", "local", "Live", "3 projects · 4 threads"} {
		if !tt.HasText(want) {
			t.Fatalf("single-host expanded popover missing %q; texts=%v", want, tt.Texts())
		}
	}
	requireAccess(t, tt, ui.RoleButton, "Manage hosts & pairing")
	// Clicking the header trigger again closes the popover cleanly and preserves NORMAL + IME-off.
	hostStatusBtn = requireAccess(t, tt, ui.RoleButton, "Connected · uxbox")
	tt.ClickAt(ui.Point{X: hostStatusBtn.Bounds.X + hostStatusBtn.Bounds.W/2, Y: hostStatusBtn.Bounds.Y + hostStatusBtn.Bounds.H/2})
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover closed after clicking header trigger a second time")
	}
	assertNormalIMEOff(t, tt, app, "single-host-popover-closed")
	if _, hasManage := tt.AccessByRole(ui.RoleButton, "Manage hosts & pairing"); hasManage {
		t.Fatal("closed host switcher popover must hide Manage hosts & pairing action")
	}

	// 1. Default "projects" + "updated":
	//    - Empty project "empty-lab" stays visible with "No threads yet".
	//    - Inside proj-alpha: sess-a-old-created (-1m) precedes sess-a-new-created (-30m).
	//    - Inside proj-beta: sess-b-settled (-5m) precedes sess-b-agy (-1h).
	//    - Child cards omit redundant project badge "AL" (appears ONLY once on folder header, not 3 times!).
	if !tt.HasText("alpha") || !tt.HasText("empty-lab") || !tt.HasText("No threads yet") || !tt.HasText("beta") {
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

	// Switch sort to "created" -> flips thread order inside projects AND moves proj-beta
	// (sess-b-agy created -5m) ahead of proj-alpha (sess-a-new-created created -10m)!
	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortCreated, nil); err != nil {
		t.Fatalf("execute ActionSidebarSortCreated: %v", err)
	}
	tt.Frame()
	wantProjectsCreated := []string{"sess-b-agy", "sess-b-settled", "sess-a-new-created", "sess-a-old-created"}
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

	findButtonsNamed := func(name string) []ui.AccessInfo {
		var out []ui.AccessInfo
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
				out = append(out, a)
			}
		}
		return out
	}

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

	// 2. Legacy ActionSidebarViewHost upgrades cleanly to All Hosts + Host-Partitioned Projects.
	//    While sort="created", hosts sort globally by newest CreatedAt (Local < lab < devbox).
	//    Switching to "updated" sorts globally by newest UpdatedAt (devbox < Local < lab).
	//    Switching to "manual" restores local-first alphabetical order (Local < devbox < lab).
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewHost, nil); err != nil {
		t.Fatalf("switch to host: %v", err)
	}
	tt.Frame()
	if app.SidebarView() != "projects" || app.SidebarHostFilter() != "" {
		t.Fatalf("ActionSidebarViewHost got view=%q hostFilter=%q, want projects / empty",
			app.SidebarView(), app.SidebarHostFilter())
	}
	wantHostCreated := []string{"sess-mygo-smoke", "sess-agy-acp", "sess-ssh-pinning"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHostCreated) {
		t.Fatalf("host-partitioned projects/created FlatThreadIDs = %v, want %v", got, wantHostCreated)
	}
	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortUpdated, nil); err != nil {
		t.Fatalf("switch sort to updated: %v", err)
	}
	tt.Frame()
	wantHostUpdated := []string{"sess-ssh-pinning", "sess-mygo-smoke", "sess-agy-acp"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHostUpdated) {
		t.Fatalf("host-partitioned projects/updated FlatThreadIDs = %v, want %v", got, wantHostUpdated)
	}
	if err := app.Vim().Registry().Execute(vim.ActionSidebarSortManual, nil); err != nil {
		t.Fatalf("switch sort to manual: %v", err)
	}
	tt.Frame()
	wantHostOrder := []string{"sess-mygo-smoke", "sess-ssh-pinning", "sess-agy-acp"}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHostOrder) {
		t.Fatalf("host-partitioned projects/manual FlatThreadIDs = %v, want %v", got, wantHostOrder)
	}

	// Collapsed by default: top header switcher sits inside the 44px bar showing "All Hosts" + "1/3"
	// with accessible status "1/3 hosts connected", and NO standalone "All Hosts" filter row below.
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected multi-host switcher popover closed by default")
	}
	if _, hasAllHosts := tt.AccessByRole(ui.RoleButton, "All Hosts"); hasAllHosts {
		t.Fatalf("collapsed multi-host sidebar must not render standalone All Hosts pill row; all=%+v", tt.AccessAll())
	}
	hostSummaryBtn := requireAccess(t, tt, ui.RoleButton, "1/3 hosts connected")
	newThreadBtnBefore := requireAccess(t, tt, ui.RoleButton, "New thread")
	if hostSummaryBtn.Bounds.Y+hostSummaryBtn.Bounds.H > 44.5 {
		t.Fatalf("multi-host switcher trigger must sit inside 44px top header; bounds=%+v", hostSummaryBtn.Bounds)
	}
	if !(hostSummaryBtn.Bounds.Y+hostSummaryBtn.Bounds.H < newThreadBtnBefore.Bounds.Y) {
		t.Fatalf("multi-host switcher trigger must sit above + New thread; host=%+v newThread=%+v", hostSummaryBtn.Bounds, newThreadBtnBefore.Bounds)
	}
	for _, want := range []string{"All Hosts", "1/3", "Local", "local", "devbox", "SSH", "lab", "Relay(E2EE)"} {
		if !tt.HasText(want) {
			t.Fatalf("multi-host projects view missing %q; texts=%v", want, tt.Texts())
		}
	}

	// With the host popover closed, each host has only 1 button (its host partition header) in canonical Y order.
	localBtns := findButtonsNamed("Local")
	devboxBtns := findButtonsNamed("devbox")
	labBtns := findButtonsNamed("lab")
	if len(localBtns) != 1 || len(devboxBtns) != 1 || len(labBtns) != 1 {
		t.Fatalf("expected 1 button each (host partition header only while popover closed) for Local/devbox/lab, got %d/%d/%d",
			len(localBtns), len(devboxBtns), len(labBtns))
	}
	localHdr, devboxHdr, labHdr := localBtns[0], devboxBtns[0], labBtns[0]
	if !(localHdr.Bounds.Y < devboxHdr.Bounds.Y && devboxHdr.Bounds.Y < labHdr.Bounds.Y) {
		t.Fatalf("expected canonical host partition order Local < devbox < lab; Y=%v/%v/%v",
			localHdr.Bounds.Y, devboxHdr.Bounds.Y, labHdr.Bounds.Y)
	}

	// 3. Collapse devbox host partition header -> hides sess-ssh-pinning from FlatThreadIDs; re-expand restores it.
	tt.ClickAt(ui.Point{X: devboxHdr.Bounds.X + devboxHdr.Bounds.W/2, Y: devboxHdr.Bounds.Y + devboxHdr.Bounds.H/2})
	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-mygo-smoke", "sess-agy-acp"}) {
		t.Fatalf("FlatThreadIDs after collapsing devbox host section = %v", got)
	}
	devboxBtns = findButtonsNamed("devbox")
	devboxHdr = devboxBtns[0]
	tt.ClickAt(ui.Point{X: devboxHdr.Bounds.X + devboxHdr.Bounds.W/2, Y: devboxHdr.Bounds.Y + devboxHdr.Bounds.H/2})
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHostOrder) {
		t.Fatalf("FlatThreadIDs after re-expanding devbox host section = %v, want %v", got, wantHostOrder)
	}

	// 4. Clicking `+` on lab host partition header opens Open Project Modal pre-selected to host-lab!
	openLabBtn := requireAccess(t, tt, ui.RoleButton, "Open project on lab")
	tt.ClickAt(ui.Point{X: openLabBtn.Bounds.X + openLabBtn.Bounds.W/2, Y: openLabBtn.Bounds.Y + openLabBtn.Bounds.H/2})
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project Modal open after clicking + on lab host partition header")
	}
	if got := app.OpenProjectTargetHostID(); got != "host-lab" {
		t.Fatalf("OpenProjectTargetHostID = %q, want host-lab", got)
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsProjectModalOpen() {
		t.Fatal("expected Escape to close Open Project Modal")
	}

	// 5. Clicking the top header switcher opens the anchored popover with ZERO layout shift on sidebar items below,
	//    preserving Vim NORMAL + IME-off, showing All Hosts (Checked=true) + Local/devbox/lab + Manage action.
	newThreadBtnBefore = requireAccess(t, tt, ui.RoleButton, "New thread")
	localHdrBefore := findButtonsNamed("Local")[0]
	assertNormalIMEOff(t, tt, app, "multi-host-before-popover")
	hostSummaryBtn = requireAccess(t, tt, ui.RoleButton, "1/3 hosts connected")
	tt.ClickAt(ui.Point{X: hostSummaryBtn.Bounds.X + hostSummaryBtn.Bounds.W/2, Y: hostSummaryBtn.Bounds.Y + hostSummaryBtn.Bounds.H/2})
	if !app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover open after clicking header switcher")
	}
	assertNormalIMEOff(t, tt, app, "multi-host-popover-open")
	newThreadBtnOpen := requireAccess(t, tt, ui.RoleButton, "New thread")
	if newThreadBtnOpen.Bounds.Y != newThreadBtnBefore.Bounds.Y {
		t.Fatalf("opening multi-host popover shifted + New thread Y: %.1f -> %.1f", newThreadBtnBefore.Bounds.Y, newThreadBtnOpen.Bounds.Y)
	}
	// Verify Escape closes the host switcher popover cleanly while keeping NORMAL + IME-off.
	tt.Key(0, ui.KeyEscape)
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected Escape to close host switcher popover")
	}
	assertNormalIMEOff(t, tt, app, "multi-host-popover-after-esc")

	// Reopen popover for host selection verification.
	hostSummaryBtn = requireAccess(t, tt, ui.RoleButton, "1/3 hosts connected")
	tt.ClickAt(ui.Point{X: hostSummaryBtn.Bounds.X + hostSummaryBtn.Bounds.W/2, Y: hostSummaryBtn.Bounds.Y + hostSummaryBtn.Bounds.H/2})
	if !app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover reopened")
	}
	// Confirm Local partition header below did NOT shift Y while popover is open (pick the higher-Y partition header).
	localBtnsWhileOpen := findButtonsNamed("Local")
	if len(localBtnsWhileOpen) < 2 {
		t.Fatalf("expected 2 Local buttons while popover open (popover row + partition header), got %d", len(localBtnsWhileOpen))
	}
	partitionLocalY := max(localBtnsWhileOpen[0].Bounds.Y, localBtnsWhileOpen[1].Bounds.Y)
	if partitionLocalY != localHdrBefore.Bounds.Y {
		t.Fatalf("opening multi-host popover shifted Local partition header Y: %.1f -> %.1f", localHdrBefore.Bounds.Y, partitionLocalY)
	}

	allOption := requireAccess(t, tt, ui.RoleButton, "All Hosts")
	if !allOption.Checked {
		t.Fatalf("expected All Hosts option Checked=true by default: %+v", allOption)
	}
	for _, want := range []string{"3 projects · 3 threads", "Live · 1 project · 1 thread", "Disconnected · 1 project · 1 thread"} {
		if !tt.HasText(want) {
			t.Fatalf("expanded multi-host details popover missing %q; texts=%v", want, tt.Texts())
		}
	}
	requireAccess(t, tt, ui.RoleButton, "Manage hosts & pairing")

	// Popover rows appear above project list headers (2 buttons each for Local/devbox/lab while open).
	devboxBtns = findButtonsNamed("devbox")
	if len(devboxBtns) != 2 {
		t.Fatalf("expected 2 devbox buttons while host popover open (popover option + partition header), got %d", len(devboxBtns))
	}
	// Pick the popover option (smaller Y) and click devbox -> filters ALL 5 sidebar modes, auto-closes popover,
	// updates header switcher to "devbox" with devbox's connection status ("Disconnected · devbox"),
	// omits redundant host partition header in Projects mode, and pre-selects devbox on Ctrl+O.
	devboxOption := devboxBtns[0]
	if devboxBtns[1].Bounds.Y < devboxOption.Bounds.Y {
		devboxOption = devboxBtns[1]
	}
	tt.ClickAt(ui.Point{X: devboxOption.Bounds.X + devboxOption.Bounds.W/2, Y: devboxOption.Bounds.Y + devboxOption.Bounds.H/2})
	if app.SidebarHostFilter() != "host-devbox" {
		t.Fatalf("SidebarHostFilter = %q, want host-devbox", app.SidebarHostFilter())
	}
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover to auto-close after selecting a host")
	}
	assertNormalIMEOff(t, tt, app, "multi-host-after-select-devbox")
	if len(findButtonsNamed("devbox")) != 0 {
		t.Fatalf("specific host selection with closed popover must omit redundant host partition header; devbox buttons=%d", len(findButtonsNamed("devbox")))
	}
	if !tt.HasText("devbox") {
		t.Fatalf("header host switcher must display selected host name 'devbox'; texts=%v", tt.Texts())
	}
	requireAccess(t, tt, ui.RoleButton, "Disconnected · devbox")
	for _, action := range []string{
		vim.ActionSidebarViewProjects,
		vim.ActionSidebarViewAttention,
		vim.ActionSidebarViewStatus,
		vim.ActionSidebarViewHarness,
		vim.ActionSidebarViewRecent,
	} {
		if err := app.Vim().Registry().Execute(action, nil); err != nil {
			t.Fatalf("execute %s under devbox host filter: %v", action, err)
		}
		tt.Frame()
		if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-ssh-pinning"}) {
			t.Fatalf("action %s under devbox host filter FlatThreadIDs = %v, want [sess-ssh-pinning]", action, got)
		}
	}

	// Opening Open Project Modal while devbox is selected pre-selects host-devbox.
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project Modal open on Cmd/Ctrl+O")
	}
	if got := app.OpenProjectTargetHostID(); got != "host-devbox" {
		t.Fatalf("OpenProjectTargetHostID with active devbox filter = %q, want host-devbox", got)
	}
	tt.Key(0, ui.KeyEscape)

	// Reopening the header switcher (now showing "Disconnected · devbox") and clicking All Hosts
	// restores all 3 threads, restores "All Hosts" + "1/3" in the header, and auto-closes the popover.
	_ = app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil)
	tt.Frame()
	hostSummaryBtn = requireAccess(t, tt, ui.RoleButton, "Disconnected · devbox")
	tt.ClickAt(ui.Point{X: hostSummaryBtn.Bounds.X + hostSummaryBtn.Bounds.W/2, Y: hostSummaryBtn.Bounds.Y + hostSummaryBtn.Bounds.H/2})
	if !app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover reopened")
	}
	devboxOption = findButtonsNamed("devbox")[0]
	if !devboxOption.Checked {
		t.Fatalf("expected devbox option Checked=true while filtered to host-devbox: %+v", devboxOption)
	}
	allOption = requireAccess(t, tt, ui.RoleButton, "All Hosts")
	tt.ClickAt(ui.Point{X: allOption.Bounds.X + allOption.Bounds.W/2, Y: allOption.Bounds.Y + allOption.Bounds.H/2})
	if app.SidebarHostFilter() != "" {
		t.Fatalf("expected empty SidebarHostFilter after clicking All Hosts, got %q", app.SidebarHostFilter())
	}
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover to auto-close after selecting All Hosts")
	}
	requireAccess(t, tt, ui.RoleButton, "1/3 hosts connected")
	if !tt.HasText("All Hosts") || !tt.HasText("1/3") {
		t.Fatalf("expected header switcher restored to All Hosts + 1/3; texts=%v", tt.Texts())
	}
	if got := app.FlatThreadIDs(); !slices.Equal(got, wantHostOrder) {
		t.Fatalf("FlatThreadIDs after restoring All Hosts = %v, want %v", got, wantHostOrder)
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

	// 1. Command mode supports all 5 classification modes, sort verbs, and upgrades legacy :host cleanly.
	app.SetSidebarHostFilter("host-devbox")
	tt.Frame()
	cmdCases := []struct {
		cmd            string
		wantView       string
		wantSort       string
		wantHostFilter string
	}{
		{"inbox", "attention", "updated", "host-devbox"},
		{"status", "status", "updated", "host-devbox"},
		{"host", "projects", "updated", ""},
		{"harness", "harness", "updated", ""},
		{"recent", "recent", "updated", ""},
		{"projects", "projects", "updated", ""},
		{"attention", "attention", "updated", ""},
		{"sort-created", "attention", "created", ""},
		{"sort-updated", "attention", "updated", ""},
	}
	for _, cc := range cmdCases {
		tt.Type(":")
		tt.Type(cc.cmd)
		tt.Key(0, ui.KeyEnter)
		if app.SidebarView() != cc.wantView || app.SidebarSort() != cc.wantSort || app.SidebarHostFilter() != cc.wantHostFilter {
			t.Fatalf("after :%s got view=%q sort=%q hostFilter=%q, want view=%q sort=%q hostFilter=%q",
				cc.cmd, app.SidebarView(), app.SidebarSort(), app.SidebarHostFilter(),
				cc.wantView, cc.wantSort, cc.wantHostFilter)
		}
	}

	// 2. Settings Appearance exposes all 5 views and both sort orders with zero overflow at 920x580.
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
	if _, found := tt.AccessByRole(ui.RoleRadio, "Host"); found {
		t.Fatal("deprecated peer Host radio must not appear in Settings Appearance sidebar view selector")
	}
	for _, label := range []string{"Projects", "Attention", "Status", "Harness", "Recent", "Last updated", "Created"} {
		acc := requireAccess(t, tt, ui.RoleRadio, label)
		if acc.Offscreen {
			t.Fatalf("settings option %q is still offscreen after scrolling: %+v", label, acc.Bounds)
		}
		assertRectInside(t, "settings option "+label+" inside 920x580 viewport", acc.Bounds, winRect)
	}

	// Select "Harness" and "Created" in Settings -> persists to config.toml preserving comments!
	harnessRadio := requireAccess(t, tt, ui.RoleRadio, "Harness")
	tt.ClickAt(ui.Point{X: harnessRadio.Bounds.X + harnessRadio.Bounds.W/2, Y: harnessRadio.Bounds.Y + harnessRadio.Bounds.H/2})
	createdRadio := requireAccess(t, tt, ui.RoleRadio, "Created")
	tt.ClickAt(ui.Point{X: createdRadio.Bounds.X + createdRadio.Bounds.W/2, Y: createdRadio.Bounds.Y + createdRadio.Bounds.H/2})

	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	cfgText := string(rawCfg)
	for _, wantLine := range []string{
		"# Preserve user comment",
		`sidebar_view = "harness"`,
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
	if reloaded.SidebarView() != "harness" || reloaded.SidebarSort() != "created" {
		t.Fatalf("reloaded app got view=%q sort=%q, want view='harness' sort='created'",
			reloaded.SidebarView(), reloaded.SidebarSort())
	}

	// 4. Legacy config.toml with sidebar_view = "host" upgrades cleanly to "projects".
	legacyDir := t.TempDir()
	legacyCfgPath := filepath.Join(legacyDir, "config.toml")
	if err := os.WriteFile(legacyCfgPath, []byte("[layout]\nsidebar_view = \"host\"\nsidebar_sort = \"created\"\n"), 0o600); err != nil {
		t.Fatalf("write legacy config.toml: %v", err)
	}
	upgraded := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       legacyDir,
	})
	defer upgraded.Close()
	if upgraded.SidebarView() != "projects" || upgraded.SidebarSort() != "created" {
		t.Fatalf("legacy sidebar_view='host' got view=%q sort=%q, want view='projects' sort='created'",
			upgraded.SidebarView(), upgraded.SidebarSort())
	}

	// Also verify zh-CN Settings Appearance options fit inside 920x580 with zero horizontal overflow.
	ttZh := ui.NewTester(reloaded.View, 920, 580)
	ttZh.Key(ui.Cmd, ui.KeyComma)
	if err := ttZh.Click("外观"); err != nil {
		t.Fatalf("open zh-CN 外观 settings: %v", err)
	}
	if _, found := ttZh.AccessByRole(ui.RoleRadio, "按主机"); found {
		t.Fatal("deprecated peer 按主机 radio must not appear in zh-CN Settings Appearance sidebar view selector")
	}
	for _, label := range []string{"按项目", "注意力", "按状态", "按引擎", "最近", "最近更新", "创建时间"} {
		acc := requireAccess(t, ttZh, ui.RoleRadio, label)
		if acc.Bounds.X < winRect.X-1 || acc.Bounds.X+acc.Bounds.W > winRect.X+winRect.W+1 {
			t.Fatalf("zh-CN settings option %q horizontally overflows 920x580 viewport: %+v", label, acc.Bounds)
		}
	}
	assertStrictNoTelemetryCopy(t, "settings-sidebar-classification-zh", ttZh.Texts())
}

func TestSidebarHostScopeZeroProjectRemoteHostEmptyState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	localSrv := newUpgradeMockServer()
	localSrv.hostID = "host-local"
	localSrv.hostName = "local"
	localSrv.projects = []protocol.Project{
		{ID: "proj-local-1", HostID: "host-local", Name: "alpha", RootPath: "/ws/alpha", DefaultBranch: "main"},
	}
	localSrv.worktrees["proj-local-1"] = []protocol.WorktreeInfo{
		{ID: "wt-l-1", ProjectID: "proj-local-1", Name: "main", Path: "/ws/alpha", Branch: "main", IsMain: true},
	}
	localSrv.sessions = []protocol.Session{
		{ID: "sess-local-1", ProjectID: "proj-local-1", HostID: "host-local", WorktreeID: "wt-l-1", Title: "Local build", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle},
	}

	remoteSrv := newUpgradeMockServer()
	remoteSrv.hostID = "host-gpu"
	remoteSrv.hostName = "gpu-node"
	remoteSrv.projects = nil
	remoteSrv.sessions = nil

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          localSrv,
		SSHDialer:            remoteSrv,
		DisableAutoReconnect: true,
	})
	t.Cleanup(func() { _ = pool.Close() })

	if err := pool.AddHost(protocol.HostInfo{
		ID: "host-local", Name: "local", Mode: protocol.TransportLocal, Address: "127.0.0.1", ZeroTelemetry: true,
	}, "tok-local"); err != nil {
		t.Fatalf("AddHost local: %v", err)
	}
	if err := pool.AddHost(protocol.HostInfo{
		ID: "host-gpu", Name: "gpu-node", Mode: protocol.TransportSSH, Address: "ssh://gpu-node", ZeroTelemetry: true,
	}, "tok-gpu"); err != nil {
		t.Fatalf("AddHost gpu-node: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-local"); err != nil {
		t.Fatalf("ConnectHost local: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-gpu"); err != nil {
		t.Fatalf("ConnectHost gpu-node: %v", err)
	}
	if _, err := pool.ListProjects(ctx, "host-local"); err != nil {
		t.Fatalf("ListProjects local: %v", err)
	}
	if _, err := pool.ListProjects(ctx, "host-gpu"); err != nil {
		t.Fatalf("ListProjects gpu-node: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-local", "", false); err != nil {
		t.Fatalf("ListSessions local: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		_, hasHeader := tt.AccessByRole(ui.RoleButton, "2/2 hosts connected")
		return tt.HasText("Local build") && tt.HasText("gpu-node") && hasHeader
	}, "multi-host pool with zero-project remote hydrated")

	// Collapsed by default: no standalone All Hosts pill row.
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover closed by default")
	}
	if _, hasAllHosts := tt.AccessByRole(ui.RoleButton, "All Hosts"); hasAllHosts {
		t.Fatalf("collapsed sidebar must not show standalone All Hosts pill row; all=%+v", tt.AccessAll())
	}

	// In All Hosts + Projects mode, gpu-node appears immediately even with 0 projects!
	if !tt.HasText("No projects on this host yet") {
		t.Fatalf("expected zero-project remote host empty cue in All Hosts + Projects mode; texts=%v", tt.Texts())
	}

	// Open top header host switcher popover -> shows details for gpu-node + All Hosts; select gpu-node ->
	// auto-closes popover, updates header to "Connected · gpu-node", and shows dedicated host empty state + Open Project pre-selected to host-gpu!
	summaryBtn := requireAccess(t, tt, ui.RoleButton, "2/2 hosts connected")
	tt.ClickAt(ui.Point{X: summaryBtn.Bounds.X + summaryBtn.Bounds.W/2, Y: summaryBtn.Bounds.Y + summaryBtn.Bounds.H/2})
	if !app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover open")
	}
	requireAccess(t, tt, ui.RoleButton, "All Hosts")
	if !tt.HasText("Live · gpu-node · No projects on this host yet") {
		t.Fatalf("expected gpu-node details line inside host switcher popover; texts=%v", tt.Texts())
	}
	var gpuButtons []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "gpu-node" && a.Bounds.W > 0 && a.Bounds.H > 0 {
			gpuButtons = append(gpuButtons, a)
		}
	}
	if len(gpuButtons) < 1 {
		t.Fatalf("expected gpu-node host option button inside host switcher popover; all=%+v", tt.AccessAll())
	}
	gpuOption := gpuButtons[0]
	for _, btn := range gpuButtons[1:] {
		if btn.Bounds.Y < gpuOption.Bounds.Y {
			gpuOption = btn
		}
	}
	tt.ClickAt(ui.Point{X: gpuOption.Bounds.X + gpuOption.Bounds.W/2, Y: gpuOption.Bounds.Y + gpuOption.Bounds.H/2})
	if app.SidebarHostFilter() != "host-gpu" {
		t.Fatalf("SidebarHostFilter = %q, want host-gpu", app.SidebarHostFilter())
	}
	if app.IsSidebarHostPanelOpen() {
		t.Fatal("expected host switcher popover to auto-close after selecting gpu-node")
	}
	requireAccess(t, tt, ui.RoleButton, "Connected · gpu-node")
	if len(app.FlatThreadIDs()) != 0 {
		t.Fatalf("expected 0 FlatThreadIDs on empty remote host, got %v", app.FlatThreadIDs())
	}
	if !tt.HasText("No projects on this host yet") {
		t.Fatalf("expected empty-host state text when gpu-node selected; texts=%v", tt.Texts())
	}
	openBtn := requireAccess(t, tt, ui.RoleButton, "+ Open Project…")
	tt.ClickAt(ui.Point{X: openBtn.Bounds.X + openBtn.Bounds.W/2, Y: openBtn.Bounds.Y + openBtn.Bounds.H/2})
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project Modal open from empty-host cue")
	}
	if got := app.OpenProjectTargetHostID(); got != "host-gpu" {
		t.Fatalf("OpenProjectTargetHostID = %q, want host-gpu", got)
	}
}
