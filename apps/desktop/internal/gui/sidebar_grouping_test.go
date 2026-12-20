package gui_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSidebarThreeLineCardsNoProjectsOverviewAndBilingual(t *testing.T) {
	cases := []struct {
		locale          string
		wantApproval    string
		wantWorkingHdr  string
		wantSettledHdr  string
		wantGroupMenu   string
		wantProjectsLbl string
		wantPicker      string
		wantOpenProject string
		wantNewThread   string
		wantSettings    string
		wantHosts       string
		wantToggle      string
		wantSearchLabel string
	}{
		{
			locale:          "en-US",
			wantApproval:    "Approval",
			wantWorkingHdr:  "Working",
			wantSettledHdr:  "Settled",
			wantGroupMenu:   "Group & sort sessions",
			wantProjectsLbl: "Projects",
			wantPicker:      "Picker",
			wantOpenProject: "Open project",
			wantNewThread:   "New thread",
			wantSettings:    "Settings",
			wantHosts:       "Hosts & Pairing",
			wantToggle:      "Toggle sidebar",
			wantSearchLabel: "Search threads & files…",
		},
		{
			locale:          "zh-CN",
			wantApproval:    "审批",
			wantWorkingHdr:  "运行中",
			wantSettledHdr:  "已就绪",
			wantGroupMenu:   "会话分组与排序",
			wantProjectsLbl: "按项目",
			wantPicker:      "快速跳转",
			wantOpenProject: "打开项目",
			wantNewThread:   "新建会话",
			wantSettings:    "设置",
			wantHosts:       "主机与配对",
			wantToggle:      "切换左侧栏",
			wantSearchLabel: "搜索会话与文件…",
		},
	}

	for _, tc := range cases {
		t.Run(tc.locale, func(t *testing.T) {
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
			})
			defer app.Close()
			app.SetNowFuncForTest(func() time.Time {
				return time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
			})

			tt := ui.NewTester(app.View, 1380, 860)
			texts := tt.Texts()

			// 1. Default view is By Project ("projects"); must NEVER render removed "Projects (N)" / "已打开项目" overview or Attention/Projects radio bar.
			if app.SidebarView() != "projects" {
				t.Fatalf("[%s] expected default SidebarView='projects', got %q", tc.locale, app.SidebarView())
			}
			for _, forbidden := range []string{"Projects (3)", "已打开项目 (3)", "已打开项目"} {
				if tt.HasText(forbidden) {
					t.Fatalf("[%s] removed opened-projects copy %q still rendered; texts=%v", tc.locale, forbidden, texts)
				}
			}
			for _, forbiddenRadio := range []string{"Attention", "Projects", "注意力", "按项目"} {
				if _, ok := tt.AccessByRole(ui.RoleRadio, forbiddenRadio); ok {
					t.Fatalf("[%s] removed sidebar radio %q must not exist", tc.locale, forbiddenRadio)
				}
			}

			// 2. Top header (with compact group/sort trigger) + Search + 3 compact action icons + bottom icon footer exist with accessible roles.
			requireAccess(t, tt, ui.RoleButton, tc.wantToggle)
			requireAccess(t, tt, ui.RoleButton, tc.wantGroupMenu)
			requireAccess(t, tt, ui.RoleTextField, tc.wantSearchLabel)
			requireAccess(t, tt, ui.RoleButton, tc.wantPicker)
			requireAccess(t, tt, ui.RoleButton, tc.wantOpenProject)
			requireAccess(t, tt, ui.RoleButton, tc.wantNewThread)
			requireAccess(t, tt, ui.RoleButton, tc.wantSettings)
			requireAccess(t, tt, ui.RoleButton, tc.wantHosts)

			// 3. Default Projects view: collapsible project folders + clean 2-line child thread cards,
			//    pure circular "?" approval badge (no legacy "⚠ Approval" text), and bilingual completed relative age on read-idle cards.
			wantAge8m := "8m ago"
			wantAge1h := "1h ago"
			if tc.locale == "zh-CN" {
				wantAge8m = "8m前"
				wantAge1h = "1h前"
			}
			for _, want := range []string{
				tc.wantProjectsLbl,
				"SK", "skein", "MyGo D3D11 120Hz smoke check", wantAge8m, "main", "+64",
				"TR", "trainer", "Antigravity ACP stdio adapter", wantAge1h, "feat/acp-driver", "+42", "-3",
				"AP", "api-srv", tc.wantApproval, "SSH keepalive & Ed25519 pinning", "feat/wss", "+138", "-7",
			} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] default Projects sidebar missing %q; texts=%v", tc.locale, want, texts)
				}
			}
			for _, legacyApprovalText := range []string{"⚠ Approval", "⚠ 审批"} {
				for _, txt := range texts {
					if txt == legacyApprovalText {
						t.Fatalf("[%s] approval badge must use pure circular ? icon without legacy %q text; texts=%v", tc.locale, legacyApprovalText, texts)
					}
				}
			}
			apprRect, okAppr := tt.Find(tc.wantApproval)
			if !okAppr || apprRect.W != 15 || apprRect.H != 15 {
				t.Fatalf("[%s] expected 15x15 circular approval status icon labeled %q, got ok=%v bounds=%+v", tc.locale, tc.wantApproval, okAppr, apprRect)
			}
			for _, brand := range []string{"Codex", "Antigravity", "OMP"} {
				if !tt.HasText(brand) {
					t.Fatalf("[%s] default Projects sidebar missing colored brand logo %q; texts=%v", tc.locale, brand, texts)
				}
			}
			for _, legacyGlyph := range []string{"◈", "◆", "✦"} {
				if tt.HasText(legacyGlyph) {
					t.Fatalf("[%s] legacy monochrome diamond glyph %q must be replaced by colored brand logo in Projects view; texts=%v", tc.locale, legacyGlyph, texts)
				}
			}
			if tt.HasText(tc.wantWorkingHdr) || tt.HasText(tc.wantSettledHdr) {
				t.Fatalf("[%s] default Projects view must not render bottom Working/Settled drawers; texts=%v", tc.locale, texts)
			}

			// 4. Attention (Inbox) view: 3-line thread cards with waiting approval at top (NOT swallowed
			//    into bottom Working drawer), Needs You counter, Peek badge, and hidden Settled drawer.
			//    Line 1: 2-char project badge (SK/AP/TR) + project name + age or semantic status badge
			//    Line 2: Thread title
			//    Line 3: main (plain) or worktree branch + diff stats + colored brand logo (zero legacy diamond runes)
			if err := app.Vim().Registry().Execute(vim.ActionSidebarViewAttention, nil); err != nil {
				t.Fatalf("[%s] switch to attention view: %v", tc.locale, err)
			}
			tt.Frame()
			texts = tt.Texts()
			wantNeedsYou := "1 needs you"
			if tc.locale == "zh-CN" {
				wantNeedsYou = "1 需要你"
			}
			for _, want := range []string{
				"SK", "skein", "MyGo D3D11 120Hz smoke check", wantAge8m, "main", "+64",
				"TR", "trainer", "Antigravity ACP stdio adapter", wantAge1h, "feat/acp-driver", "+42", "-3",
				"AP", "api-srv", tc.wantApproval, "SSH keepalive & Ed25519 pinning", "feat/wss", "+138", "-7",
				wantNeedsYou,
			} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] Attention sidebar missing %q; texts=%v", tc.locale, want, texts)
				}
			}
			// WaitingApproval must NEVER be swallowed into the bottom Working drawer when no thread is actively running.
			if tt.HasText(tc.wantWorkingHdr) {
				t.Fatalf("[%s] WaitingApproval thread must stay in main Attention list and not spawn bottom %q drawer; texts=%v", tc.locale, tc.wantWorkingHdr, texts)
			}
			for _, brand := range []string{"Codex", "Antigravity", "OMP"} {
				if !tt.HasText(brand) {
					t.Fatalf("[%s] sidebar missing colored brand logo %q; texts=%v", tc.locale, brand, texts)
				}
			}
			for _, legacyGlyph := range []string{"◈", "◆", "✦"} {
				if tt.HasText(legacyGlyph) {
					t.Fatalf("[%s] legacy monochrome diamond glyph %q must be replaced by colored brand logo; texts=%v", tc.locale, legacyGlyph, texts)
				}
			}
			// S2: Settled drawer is hidden when all settled threads fit in the main list (no duplication).
			if tt.HasText(tc.wantSettledHdr) {
				t.Fatalf("[%s] Settled drawer must be hidden when no overflow settled threads exist; texts=%v", tc.locale, texts)
			}
			// S0: Worktree icons use Lucide SVGs, never legacy "⎇" text prefix.
			if tt.HasText("⎇") {
				t.Fatalf("[%s] legacy '⎇' text glyph must not appear in sidebar; texts=%v", tc.locale, texts)
			}

			assertStrictNoTelemetryCopy(t, "sidebar-attention-"+tc.locale, texts)
		})
	}
}

func TestSidebarWorkingAndSettledCollapsibleSections(t *testing.T) {
	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-postplan", HostID: srv.hostID, Name: "postplan", RootPath: "/ws/postplan", DefaultBranch: "main"},
		{ID: "proj-workbench", HostID: srv.hostID, Name: "workbench", RootPath: "/ws/workbench", DefaultBranch: "main"},
	}
	srv.worktrees["proj-postplan"] = []protocol.WorktreeInfo{
		{ID: "wt-pp-main", ProjectID: "proj-postplan", Name: "main", Path: "/ws/postplan", Branch: "main", IsMain: true},
		{ID: "wt-pp-feat", ProjectID: "proj-postplan", Name: "wt-feat", Path: "/ws/postplan-feat", Branch: "feat/draft-links", IsMain: false},
	}
	srv.worktrees["proj-workbench"] = []protocol.WorktreeInfo{
		{ID: "wt-wb-main", ProjectID: "proj-workbench", Name: "main", Path: "/ws/workbench", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-working", ProjectID: "proj-postplan", HostID: srv.hostID, WorktreeID: "wt-pp-main",
			Title: "Add Expiring Draft Share Links", Harness: protocol.HarnessOMP, Status: protocol.SessionRunning,
			CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now,
		},
		{
			ID: "sess-error", ProjectID: "proj-postplan", HostID: srv.hostID, WorktreeID: "wt-pp-feat",
			Title: "Fix broken upload webhook", Harness: protocol.HarnessOpenCode, Status: protocol.SessionError,
			CreatedAt: now.Add(-5 * time.Minute), UpdatedAt: now,
		},
		{
			ID: "sess-settled-1", ProjectID: "proj-workbench", HostID: srv.hostID, WorktreeID: "wt-wb-main",
			Title: "Built-in Screenshot Cropping", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: now.Add(-15 * time.Minute), UpdatedAt: now,
		},
		{
			ID: "sess-settled-2", ProjectID: "proj-postplan", HostID: srv.hostID, WorktreeID: "wt-pp-feat",
			Title: "Dark Mode Dashboard Polish", Harness: protocol.HarnessAntigravity, Status: protocol.SessionIdle,
			CreatedAt: now.Add(-45 * time.Minute), UpdatedAt: now,
		},
	}
	// S2: Settled drawer only holds older settled threads beyond the 12-item main list cap (zero duplication).
	for i := 3; i <= 14; i++ {
		srv.sessions = append(srv.sessions, protocol.Session{
			ID: fmt.Sprintf("sess-settled-%02d", i), ProjectID: "proj-workbench", HostID: srv.hostID, WorktreeID: "wt-wb-main",
			Title: fmt.Sprintf("Older Settled Thread %02d", i), Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: now.Add(-time.Duration(50+i) * time.Minute), UpdatedAt: now,
		})
	}

	pool := connectUpgradePool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewAttention, nil); err != nil {
		t.Fatalf("switch to attention view: %v", err)
	}
	tt.Frame()
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Add Expiring Draft Share Links") &&
			tt.HasText("Built-in Screenshot Cropping") &&
			tt.HasText("Dark Mode Dashboard Polish")
	}, "all mock sessions hydrated into sidebar")

	// Verify semantic badges & colored harness brand logos for all 4 harnesses.
	for _, want := range []string{"Working", "✕ Error", "PO", "WO"} {
		if !tt.HasText(want) {
			t.Fatalf("missing expected sidebar card element %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("◌ Working") {
		t.Fatalf("static unicode '◌ Working' badge must be replaced by animated GPU loader + Working text; texts=%v", tt.Texts())
	}
	for _, brand := range []string{"Codex", "OMP", "OpenCode", "Antigravity"} {
		if !tt.HasText(brand) {
			t.Fatalf("missing colored harness logo %q in sidebar; texts=%v", brand, tt.Texts())
		}
	}
	for _, legacyGlyph := range []string{"◈", "◆", "✦"} {
		if tt.HasText(legacyGlyph) {
			t.Fatalf("legacy monochrome diamond glyph %q must not appear in sidebar; texts=%v", legacyGlyph, tt.Texts())
		}
	}

	countButtonsNamed := func(name string) int {
		n := 0
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == name {
				n++
			}
		}
		return n
	}

	// 1. Working section starts expanded with count 1 and card visible.
	workingBtn := requireAccess(t, tt, ui.RoleButton, "Working")
	if n := countButtonsNamed("Add Expiring Draft Share Links"); n != 1 {
		t.Fatalf("expected Working card expanded by default (count=1), got %d; texts=%v", n, tt.Texts())
	}
	// Click Working header -> collapses Working drawer (hides Working card & status badge while keeping header visible).
	tt.ClickAt(ui.Point{X: workingBtn.Bounds.X + workingBtn.Bounds.W/2, Y: workingBtn.Bounds.Y + workingBtn.Bounds.H/2})
	if n := countButtonsNamed("Add Expiring Draft Share Links"); n != 0 {
		t.Fatalf("expected Working drawer collapsed after clicking Working header (count=0), got %d; texts=%v", n, tt.Texts())
	}
	// Click Working header again -> expands back cleanly.
	workingBtn = requireAccess(t, tt, ui.RoleButton, "Working")
	tt.ClickAt(ui.Point{X: workingBtn.Bounds.X + workingBtn.Bounds.W/2, Y: workingBtn.Bounds.Y + workingBtn.Bounds.H/2})
	if n := countButtonsNamed("Add Expiring Draft Share Links"); n != 1 {
		t.Fatalf("expected Working drawer re-expanded after second click (count=1), got %d; texts=%v", n, tt.Texts())
	}

	// 2. Settled section starts collapsed and contains ONLY overflow threads (not in main list!).
	if n := countButtonsNamed("Built-in Screenshot Cropping"); n != 1 {
		t.Fatalf("expected main settled thread rendered once, got %d", n)
	}
	if n := countButtonsNamed("Older Settled Thread 14"); n != 0 {
		t.Fatalf("expected overflow settled thread hidden while Settled collapsed, got %d", n)
	}

	// Click Settled header -> expands overflow settled threads with ZERO duplication of main list!
	settledBtn := requireAccess(t, tt, ui.RoleButton, "Settled")
	tt.ClickAt(ui.Point{X: settledBtn.Bounds.X + settledBtn.Bounds.W/2, Y: settledBtn.Bounds.Y + settledBtn.Bounds.H/2})
	if n := countButtonsNamed("Built-in Screenshot Cropping"); n != 1 {
		t.Fatalf("expected main thread NOT duplicated in Settled drawer (still 1), got %d", n)
	}
	if n := countButtonsNamed("Older Settled Thread 14"); n != 1 {
		t.Fatalf("expected overflow settled thread shown once after expanding Settled drawer, got %d", n)
	}

	// Click Settled header again -> collapses cleanly back to 0.
	settledBtn = requireAccess(t, tt, ui.RoleButton, "Settled")
	tt.ClickAt(ui.Point{X: settledBtn.Bounds.X + settledBtn.Bounds.W/2, Y: settledBtn.Bounds.Y + settledBtn.Bounds.H/2})
	if n := countButtonsNamed("Older Settled Thread 14"); n != 0 {
		t.Fatalf("expected overflow settled thread hidden after collapsing Settled drawer, got %d", n)
	}
}

func TestSidebarBoundsZeroOverflowAt920x580And1380x860(t *testing.T) {
	viewports := []struct {
		name   string
		w, h   int
		locale string
	}{
		{"compact-en-920x580", 920, 580, "en-US"},
		{"compact-zh-920x580", 920, 580, "zh-CN"},
		{"standard-en-1380x860", 1380, 860, "en-US"},
		{"standard-zh-1380x860", 1380, 860, "zh-CN"},
	}

	for _, vp := range viewports {
		t.Run(vp.name, func(t *testing.T) {
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: vp.locale,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, float32(vp.w), float32(vp.h))

			divs := splitDividerBounds(t, tt)
			if len(divs) < 1 {
				t.Fatalf("[%s] expected at least 1 splitter, got %d", vp.name, len(divs))
			}
			sidebarRect := ui.Rect{X: 0, Y: 0, W: divs[0].X, H: float32(vp.h)}

			var projectsBtns []string
			var attentionExtraBtn string
			var searchName string
			if vp.locale == "zh-CN" {
				searchName = "搜索会话与文件…"
				projectsBtns = []string{
					"切换左侧栏",
					"会话分组与排序",
					"快速跳转",
					"打开项目",
					"新建会话",
					"MyGo D3D11 120Hz smoke check",
					"Antigravity ACP stdio adapter",
					"SSH keepalive & Ed25519 pinning",
					"设置",
					"主机与配对",
				}
				attentionExtraBtn = "下一待办"
			} else {
				searchName = "Search threads & files…"
				projectsBtns = []string{
					"Toggle sidebar",
					"Group & sort sessions",
					"Picker",
					"Open project",
					"New thread",
					"MyGo D3D11 120Hz smoke check",
					"Antigravity ACP stdio adapter",
					"SSH keepalive & Ed25519 pinning",
					"Settings",
					"Hosts & Pairing",
				}
				attentionExtraBtn = "Next Needs You"
			}

			searchAcc := requireAccess(t, tt, ui.RoleTextField, searchName)
			assertRectInside(t, vp.name+" search input inside sidebar", searchAcc.Bounds, sidebarRect)

			for _, name := range projectsBtns {
				acc := requireAccess(t, tt, ui.RoleButton, name)
				if acc.Offscreen {
					t.Fatalf("[%s] sidebar button %q is offscreen: %+v", vp.name, name, acc)
				}
				assertRectInside(t, vp.name+" button "+name+" inside sidebar", acc.Bounds, sidebarRect)
			}

			// Switch to Attention view and verify Working drawer header also fits cleanly inside sidebar.
			if err := app.Vim().Registry().Execute(vim.ActionSidebarViewAttention, nil); err != nil {
				t.Fatalf("[%s] switch to attention view: %v", vp.name, err)
			}
			tt.Frame()
			workAcc := requireAccess(t, tt, ui.RoleButton, attentionExtraBtn)
			assertRectInside(t, vp.name+" Working drawer header inside sidebar", workAcc.Bounds, sidebarRect)

			// Verify bottom footer Hosts & Pairing icon opens Settings -> Hosts cleanly.
			hostsName := "Hosts & Pairing"
			if vp.locale == "zh-CN" {
				hostsName = "主机与配对"
			}
			hostsBtn := requireAccess(t, tt, ui.RoleButton, hostsName)
			tt.ClickAt(ui.Point{X: hostsBtn.Bounds.X + hostsBtn.Bounds.W/2, Y: hostsBtn.Bounds.Y + hostsBtn.Bounds.H/2})
			if !app.IsSettingsOpen() {
				t.Fatalf("[%s] clicking bottom Hosts & Pairing icon should open Hosts settings view", vp.name)
			}
		})
	}
}

func TestSidebarZeroThreadsOpenedProjectMinimalEmptyState(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repo := makeTempGitRepo(t, "empty-demo-repo")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repo, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	if err := tt.Click("浏览本地文件夹…"); err != nil {
		t.Fatalf("click browse folder: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1
	}, "opened zero-session project")

	texts := tt.Texts()
	for _, txt := range texts {
		if strings.Contains(txt, "已打开项目") || strings.Contains(txt, "Projects (") {
			t.Fatalf("opened-projects section must not render in sidebar; found %q in %v", txt, texts)
		}
		if strings.Contains(txt, `未找到匹配“”`) || strings.Contains(txt, `No threads matching "".`) {
			t.Fatalf("empty query must never render empty-search message; found %q in %v", txt, texts)
		}
	}
	if !tt.HasText("empty-demo-repo") || !tt.HasText("暂无会话") {
		t.Fatalf("expected empty opened project retained in default Projects view with 暂无会话 cue; texts=%v", texts)
	}
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewAttention, nil); err != nil {
		t.Fatalf("switch to attention view: %v", err)
	}
	tt.Frame()
	texts = tt.Texts()
	if !tt.HasText("暂无会话") || !tt.HasText("+ 新建会话") {
		t.Fatalf("expected minimal empty-threads cue and + 新建会话 CTA in Attention view; texts=%v", texts)
	}
}
