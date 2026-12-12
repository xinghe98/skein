package gui_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func findModelPickerPopup(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RolePopup && !acc.Offscreen && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
			return acc.Bounds
		}
	}
	t.Fatalf("missing visible RolePopup for ModelPicker; access=%+v", tt.AccessAll())
	return ui.Rect{}
}

func findRoleInsideRect(t *testing.T, tt *ui.Tester, role ui.AccessRole, outer ui.Rect) ui.AccessInfo {
	t.Helper()
	for _, acc := range tt.AccessAll() {
		if acc.Role != role || acc.Offscreen || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
			continue
		}
		if acc.Bounds.X >= outer.X-1 && acc.Bounds.Y >= outer.Y-1 &&
			acc.Bounds.X+acc.Bounds.W <= outer.X+outer.W+1 &&
			acc.Bounds.Y+acc.Bounds.H <= outer.Y+outer.H+1 {
			return acc
		}
	}
	t.Fatalf("missing role %v inside popup %+v; access=%+v", role, outer, tt.AccessAll())
	return ui.AccessInfo{}
}

func findScrollInsideRect(t *testing.T, tt *ui.Tester, outer ui.Rect) ui.AccessInfo {
	t.Helper()
	return findRoleInsideRect(t, tt, ui.RoleScroll, outer)
}

func assertSymmetricHorizontalMargins(t *testing.T, label string, outer ui.Rect, innerLeft, innerRight float32) {
	t.Helper()
	leftMargin := innerLeft - outer.X
	rightMargin := (outer.X + outer.W) - innerRight
	if leftMargin < 0 || rightMargin < 0 {
		t.Fatalf("%s overflows popup bounds: outer=%+v inner=[%.1f..%.1f] leftMargin=%.2f rightMargin=%.2f",
			label, outer, innerLeft, innerRight, leftMargin, rightMargin)
	}
	if diff := math.Abs(float64(leftMargin - rightMargin)); diff > 1.5 {
		t.Fatalf("%s asymmetric horizontal margins: left=%.2f right=%.2f (diff=%.2f > 1.5) outer=%+v inner=[%.1f..%.1f]",
			label, leftMargin, rightMargin, diff, outer, innerLeft, innerRight)
	}
	if rightMargin > 18 {
		t.Fatalf("%s excessive right dead-space margin=%.2f (left=%.2f) outer=%+v inner=[%.1f..%.1f]",
			label, rightMargin, leftMargin, outer, innerLeft, innerRight)
	}
}

func measureUnconstrainedSingleLineTextWidth(label string, fontSize float32, bold bool) float32 {
	var measured float32
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			txt := ui.Text(label).Style(style.FontSize(fontSize), style.SingleLine(true), style.NoShrink(true))
			if bold {
				txt.Style(style.FontWeight(style.Bold))
			}
		})
	}, 600, 120)
	if r, ok := tt.Find(label); ok {
		measured = r.W
	}
	return measured
}

func TestModelPickerStage1AndStage2SymmetricMargins(t *testing.T) {
	t.Run("live-en-US", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		srv.sessions[0].Model = "gpt-5.3-codex"
		srv.sessions[0].ReasoningEffort = "medium"

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}

		// Open Stage 1 (folded).
		chip, ok := findRoleAccessContaining(tt, ui.RoleButton, "GPT-5.3 Codex")
		if !ok {
			t.Fatalf("missing model chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: chip.Bounds.X + chip.Bounds.W/2, Y: chip.Bounds.Y + chip.Bounds.H/2})
		if !app.IsModelPickerOpen() || app.IsModelPickerExpanded() {
			t.Fatalf("expected Stage 1 open; open=%v expanded=%v", app.IsModelPickerOpen(), app.IsModelPickerExpanded())
		}

		pop1 := findModelPickerPopup(t, tt)
		curRow, ok := tt.AccessByRole(ui.RoleButton, "GPT-5.3 Codex")
		if !ok {
			t.Fatalf("missing Stage 1 current model row; access=%+v", tt.AccessAll())
		}
		assertSymmetricHorizontalMargins(t, "Stage1/current-row", pop1, curRow.Bounds.X, curRow.Bounds.X+curRow.Bounds.W)

		slider1, ok := tt.AccessByRole(ui.RoleSlider, "REASONING")
		if !ok {
			t.Fatalf("missing Stage 1 effort slider; access=%+v", tt.AccessAll())
		}
		assertSymmetricHorizontalMargins(t, "Stage1/effort-slider", pop1, slider1.Bounds.X, slider1.Bounds.X+slider1.Bounds.W)

		// Expand to Stage 2.
		tt.ClickAt(ui.Point{X: curRow.Bounds.X + curRow.Bounds.W/2, Y: curRow.Bounds.Y + curRow.Bounds.H/2})
		if !app.IsModelPickerExpanded() {
			t.Fatal("expected Stage 2 expanded")
		}

		pop2 := findModelPickerPopup(t, tt)
		if pop2.W <= pop1.W {
			t.Fatalf("expected Stage 2 popover (%.1f) wider than Stage 1 (%.1f) to fit full harness names cleanly", pop2.W, pop1.W)
		}

		tabList := findRoleInsideRect(t, tt, ui.RoleTabList, pop2)
		assertSymmetricHorizontalMargins(t, "Stage2/tab-list", pop2, tabList.Bounds.X, tabList.Bounds.X+tabList.Bounds.W)

		searchField, ok := tt.AccessByRole(ui.RoleTextField, "Search Codex models…")
		if !ok {
			t.Fatalf("missing Stage 2 search box; access=%+v", tt.AccessAll())
		}
		refreshBtn, ok := tt.AccessByRole(ui.RoleButton, "Refresh models")
		if !ok {
			t.Fatalf("missing Stage 2 refresh button; access=%+v", tt.AccessAll())
		}
		assertSymmetricHorizontalMargins(t, "Stage2/search-row", pop2, searchField.Bounds.X, refreshBtn.Bounds.X+refreshBtn.Bounds.W)

		scroll := findScrollInsideRect(t, tt, pop2)
		assertSymmetricHorizontalMargins(t, "Stage2/scroll", pop2, scroll.Bounds.X, scroll.Bounds.X+scroll.Bounds.W)

		slider2, ok := tt.AccessByRole(ui.RoleSlider, "REASONING")
		if !ok {
			t.Fatalf("missing Stage 2 effort slider; access=%+v", tt.AccessAll())
		}
		assertSymmetricHorizontalMargins(t, "Stage2/effort-slider", pop2, slider2.Bounds.X, slider2.Bounds.X+slider2.Bounds.W)
	})

	t.Run("offline-zh-CN-and-narrow-window", func(t *testing.T) {
		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "zh-CN",
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		chip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Claude Opus 4.6")
		if !ok {
			t.Fatalf("missing zh-CN model chip; access=%+v", tt.AccessAll())
		}
		tt.ClickAt(ui.Point{X: chip.Bounds.X + chip.Bounds.W/2, Y: chip.Bounds.Y + chip.Bounds.H/2})
		pop1 := findModelPickerPopup(t, tt)
		curRow, ok := tt.AccessByRole(ui.RoleButton, "Claude Opus 4.6")
		if !ok {
			t.Fatalf("missing zh-CN Stage 1 current model row")
		}
		assertSymmetricHorizontalMargins(t, "zh-CN/Stage1/current-row", pop1, curRow.Bounds.X, curRow.Bounds.X+curRow.Bounds.W)

		tt.ClickAt(ui.Point{X: curRow.Bounds.X + curRow.Bounds.W/2, Y: curRow.Bounds.Y + curRow.Bounds.H/2})
		pop2 := findModelPickerPopup(t, tt)
		searchField, ok := tt.AccessByRole(ui.RoleTextField, "搜索 OMP 模型…")
		if !ok {
			t.Fatalf("missing zh-CN search box; access=%+v", tt.AccessAll())
		}
		assertSymmetricHorizontalMargins(t, "zh-CN/Stage2/search", pop2, searchField.Bounds.X, searchField.Bounds.X+searchField.Bounds.W)

		// Narrow viewport should still clamp cleanly with symmetric margins and fit all 6 tabs.
		tt.Resize(380, 760)
		tt.Frame()
		popNarrow := findModelPickerPopup(t, tt)
		if popNarrow.W > 380 {
			t.Fatalf("narrow viewport popover width %.1f exceeds window width 380", popNarrow.W)
		}
		tabListNarrow := findRoleInsideRect(t, tt, ui.RoleTabList, popNarrow)
		assertSymmetricHorizontalMargins(t, "narrow/Stage2/tab-list", popNarrow, tabListNarrow.Bounds.X, tabListNarrow.Bounds.X+tabListNarrow.Bounds.W)
		narrowTabOrder := []string{"已加星标", "Codex", "OMP", "OpenCode", "Antigravity", "Droid"}
		var prevNarrowTab ui.AccessInfo
		for i, label := range narrowTabOrder {
			acc, ok := tt.AccessByRole(ui.RoleTab, label)
			if !ok || acc.Offscreen || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
				t.Fatalf("narrow viewport missing visible RoleTab %q; ok=%v acc=%+v", label, ok, acc)
			}
			if acc.Bounds.X < tabListNarrow.Bounds.X-0.5 || acc.Bounds.X+acc.Bounds.W > tabListNarrow.Bounds.X+tabListNarrow.Bounds.W+0.5 {
				t.Fatalf("narrow viewport tab %q bounds %+v escape tab list %+v", label, acc.Bounds, tabListNarrow.Bounds)
			}
			if i > 0 {
				if prevNarrowTab.Bounds.X+prevNarrowTab.Bounds.W > acc.Bounds.X+0.5 {
					t.Fatalf("narrow viewport tabs %q (%+v) and %q (%+v) overlap horizontally",
						prevNarrowTab.Name, prevNarrowTab.Bounds, acc.Name, acc.Bounds)
				}
				if math.Abs(float64(prevNarrowTab.Bounds.Y-acc.Bounds.Y)) > 1.0 || math.Abs(float64(prevNarrowTab.Bounds.H-acc.Bounds.H)) > 1.0 {
					t.Fatalf("narrow viewport tabs %q (%+v) and %q (%+v) misaligned vertically",
						prevNarrowTab.Name, prevNarrowTab.Bounds, acc.Name, acc.Bounds)
				}
			}
			prevNarrowTab = acc
		}
		scrollNarrow := findScrollInsideRect(t, tt, popNarrow)
		assertSymmetricHorizontalMargins(t, "narrow/Stage2/scroll", popNarrow, scrollNarrow.Bounds.X, scrollNarrow.Bounds.X+scrollNarrow.Bounds.W)
	})
}

func countExactTextOccurrences(texts []string, target string) int {
	n := 0
	for _, s := range texts {
		if s == target {
			n++
		}
	}
	return n
}

func countColoredPixelsInRect(tt *ui.Tester, rect ui.Rect) int {
	img := tt.Image()
	if img == nil {
		return 0
	}
	b := img.Bounds()
	x0 := max(b.Min.X, int(math.Floor(float64(rect.X))))
	x1 := min(b.Max.X, int(math.Ceil(float64(rect.X+rect.W))))
	// Exclude the bottom 3px active underline so we sample the brand logo icon band.
	y0 := max(b.Min.Y, int(math.Floor(float64(rect.Y+2))))
	y1 := min(b.Max.Y, int(math.Ceil(float64(rect.Y+rect.H-4))))
	colored := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			if px.A == 0 {
				continue
			}
			hi := max(px.R, max(px.G, px.B))
			lo := min(px.R, min(px.G, px.B))
			if hi-lo >= 24 {
				colored++
			}
		}
	}
	return colored
}

func countContrastPixelsInRect(tt *ui.Tester, rect ui.Rect) int {
	img := tt.Image()
	if img == nil {
		return 0
	}
	b := img.Bounds()
	x0 := max(b.Min.X, int(math.Floor(float64(rect.X))))
	x1 := min(b.Max.X, int(math.Ceil(float64(rect.X+rect.W))))
	// Exclude the bottom 3px active underline so we sample the brand logo icon band.
	y0 := max(b.Min.Y, int(math.Floor(float64(rect.Y+2))))
	y1 := min(b.Max.Y, int(math.Ceil(float64(rect.Y+rect.H-4))))
	if x1-x0 < 6 || y1-y0 < 4 {
		return 0
	}
	bg := img.RGBAAt(x0+2, y0)
	absDiff := func(a, b uint8) int {
		if a >= b {
			return int(a - b)
		}
		return int(b - a)
	}
	visible := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			if px.A == 0 {
				continue
			}
			if max(absDiff(px.R, bg.R), max(absDiff(px.G, bg.G), absDiff(px.B, bg.B))) >= 24 {
				visible++
			}
		}
	}
	return visible
}

func TestModelPickerAllFiveHarnessTabsFullNamesNoOverlap(t *testing.T) {
	for _, tc := range []struct {
		locale            string
		starredName       string
		searchAgentFmt    string
		searchStarredText string
	}{
		{"en-US", "Starred", "Search %s models…", "Search starred models…"},
		{"zh-CN", "已加星标", "搜索 %s 模型…", "搜索已加星标的模型…"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, 1380, 860)

			providerNames := []string{"Codex", "OMP", "OpenCode", "Antigravity", "Droid"}
			beforeCounts := make(map[string]int, len(providerNames))
			beforeTexts := tt.Texts()
			for _, name := range providerNames {
				beforeCounts[name] = countExactTextOccurrences(beforeTexts, name)
			}

			if err := app.Vim().Registry().Execute("session.switch_harness", nil); err != nil {
				t.Fatalf("open ModelPicker Stage 2: %v", err)
			}
			tt.Frame()

			if tt.HasText("Agy") {
				t.Fatalf("[%s] Antigravity tab must not render abbreviated 'Agy'; texts=%v", tc.locale, tt.Texts())
			}

			// Each provider tab exposes its accessible Label(shortName) once in tt.Texts()
			// without rendering a duplicate inner ui.Text(shortName) child inside tab bounds.
			afterTexts := tt.Texts()
			for _, name := range providerNames {
				delta := countExactTextOccurrences(afterTexts, name) - beforeCounts[name]
				if delta != 1 {
					t.Fatalf("[%s] provider tab %q added %d exact text/label nodes, want 1 (accessible Label only, no rendered text label); texts=%v",
						tc.locale, name, delta, afterTexts)
				}
			}

			longNameW := measureUnconstrainedSingleLineTextWidth("Antigravity", 12, false)
			if longNameW <= 0 {
				t.Fatal("failed to measure unconstrained text width for Antigravity")
			}

			tabOrder := []string{tc.starredName, "Codex", "OMP", "OpenCode", "Antigravity", "Droid"}
			popRect := findModelPickerPopup(t, tt)

			verifyTabs := func(activeTab string) {
				t.Helper()
				tabList := findRoleInsideRect(t, tt, ui.RoleTabList, popRect)
				assertSymmetricHorizontalMargins(t, tc.locale+"/"+activeTab+"/tab-list", popRect, tabList.Bounds.X, tabList.Bounds.X+tabList.Bounds.W)

				tabs := make([]ui.AccessInfo, 0, len(tabOrder))
				for _, label := range tabOrder {
					acc, ok := tt.AccessByRole(ui.RoleTab, label)
					if !ok || acc.Offscreen || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
						t.Fatalf("[%s active=%s] missing visible RoleTab %q; ok=%v acc=%+v", tc.locale, activeTab, label, ok, acc)
					}
					if acc.Bounds.W < 24 {
						t.Fatalf("[%s active=%s] tab %q width %.1f < 24px comfortable hit width", tc.locale, activeTab, label, acc.Bounds.W)
					}
					if acc.Bounds.X < tabList.Bounds.X-0.5 || acc.Bounds.X+acc.Bounds.W > tabList.Bounds.X+tabList.Bounds.W+0.5 {
						t.Fatalf("[%s active=%s] tab %q bounds %+v escape tab list %+v", tc.locale, activeTab, label, acc.Bounds, tabList.Bounds)
					}
					if acc.Bounds.Y < popRect.Y-0.5 || acc.Bounds.Y+acc.Bounds.H > popRect.Y+popRect.H+0.5 {
						t.Fatalf("[%s active=%s] tab %q vertical bounds %+v escape popover %+v", tc.locale, activeTab, label, acc.Bounds, popRect)
					}
					tabs = append(tabs, acc)
				}

				for i := 1; i < len(tabs); i++ {
					prev := tabs[i-1]
					cur := tabs[i]
					if prev.Bounds.X+prev.Bounds.W > cur.Bounds.X+0.5 {
						t.Fatalf("[%s active=%s] tabs %q (%+v) and %q (%+v) overlap horizontally",
							tc.locale, activeTab, prev.Name, prev.Bounds, cur.Name, cur.Bounds)
					}
					if math.Abs(float64(prev.Bounds.Y-cur.Bounds.Y)) > 1.0 || math.Abs(float64(prev.Bounds.H-cur.Bounds.H)) > 1.0 {
						t.Fatalf("[%s active=%s] tabs %q (%+v) and %q (%+v) misaligned vertically",
							tc.locale, activeTab, prev.Name, prev.Bounds, cur.Name, cur.Bounds)
					}
				}

				for _, name := range providerNames {
					tabAcc, _ := tt.AccessByRole(ui.RoleTab, name)
					if tabAcc.Bounds.W >= longNameW {
						t.Fatalf("[%s active=%s] icon-only tab %q width %.1f >= full 'Antigravity' text width %.1f",
							tc.locale, activeTab, name, tabAcc.Bounds.W, longNameW)
					}
					switch name {
					case "Codex", "OpenCode":
						if visible := countContrastPixelsInRect(tt, tabAcc.Bounds); visible < 25 {
							t.Fatalf("[%s active=%s] monochrome provider tab %q rendered only %d contrast pixels inside %+v; expected visible currentColor brand logo",
								tc.locale, activeTab, name, visible, tabAcc.Bounds)
						}
					default:
						if colored := countColoredPixelsInRect(tt, tabAcc.Bounds); colored < 15 {
							t.Fatalf("[%s active=%s] provider tab %q rendered only %d colored pixels inside %+v; expected colored brand logo",
								tc.locale, activeTab, name, colored, tabAcc.Bounds)
						}
					}
				}
			}

			verifyTabs("initial")

			// Click through every RoleTab and verify tabs stay aligned and search placeholder updates.
			for _, step := range []struct {
				label       string
				placeholder string
			}{
				{"Droid", fmt.Sprintf(tc.searchAgentFmt, "Droid")},
				{"Antigravity", fmt.Sprintf(tc.searchAgentFmt, "Antigravity")},
				{"OpenCode", fmt.Sprintf(tc.searchAgentFmt, "OpenCode")},
				{"Codex", fmt.Sprintf(tc.searchAgentFmt, "Codex")},
				{"OMP", fmt.Sprintf(tc.searchAgentFmt, "OMP")},
				{tc.starredName, tc.searchStarredText},
			} {
				acc, ok := tt.AccessByRole(ui.RoleTab, step.label)
				if !ok {
					t.Fatalf("[%s] missing tab %q", tc.locale, step.label)
				}
				tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
				popRect = findModelPickerPopup(t, tt)
				verifyTabs(step.label)
				if _, ok := tt.AccessByRole(ui.RoleTextField, step.placeholder); !ok {
					t.Fatalf("[%s active=%s] missing search field with placeholder %q; access=%+v",
						tc.locale, step.label, step.placeholder, tt.AccessAll())
				}
			}
		})
	}
}

func TestModelPickerScrollableListStarButtonsClearOfScrollbarGutter(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	caps := srv.sessions[0].Capabilities
	efforts := []string{"low", "medium", "high", "xhigh"}

	agyModels := []protocol.ModelInfo{
		{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Provider: "Google", ReasoningEffort: "xhigh", Efforts: efforts, Default: true},
		{ID: "gemini-4-carbon", DisplayName: "Gemini 4 Carbon", Provider: "Google", ReasoningEffort: "high", Efforts: efforts},
		{ID: "gemini-4-hydrogen", DisplayName: "Gemini 4 Hydrogen", Provider: "Google", ReasoningEffort: "medium", Efforts: efforts},
		{ID: "orchestrator-neon", DisplayName: "Orchestrator (Neon)", Provider: "Google", ReasoningEffort: "high", Efforts: efforts},
		{ID: "orchestrator-carbon", DisplayName: "Orchestrator (Carbon)", Provider: "Google", ReasoningEffort: "medium", Efforts: efforts},
		{ID: "orchestrator-argon", DisplayName: "Orchestrator (Argon)", Provider: "Google", ReasoningEffort: "low", Efforts: efforts},
		{ID: "gemini-3.5-pro", DisplayName: "Gemini 3.5 Pro", Provider: "Google", ReasoningEffort: "medium", Efforts: efforts},
		{ID: "gemini-3.5-flash", DisplayName: "Gemini 3.5 Flash", Provider: "Google", ReasoningEffort: "low", Efforts: efforts},
	}

	srv.harnesses = []protocol.HarnessInfo{
		{Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, Capabilities: caps, CatalogStatus: "ready", Models: srv.harnesses[0].Models},
		{Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true, Capabilities: caps, CatalogStatus: "ready", Models: srv.harnesses[1].Models},
		{Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true, Capabilities: caps, CatalogStatus: "ready", Models: srv.harnesses[2].Models},
		{Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity", Available: true, Capabilities: caps, CatalogStatus: "ready", Models: agyModels},
	}
	srv.sessions[0].Harness = protocol.HarnessAntigravity
	srv.sessions[0].Model = "gemini-4-neon"
	srv.sessions[0].ReasoningEffort = "xhigh"

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}

	if err := app.Vim().Registry().Execute("session.switch_harness", nil); err != nil {
		t.Fatalf("open ModelPicker Stage 2: %v", err)
	}
	tt.Frame()

	popRect := findModelPickerPopup(t, tt)
	scroll := findScrollInsideRect(t, tt, popRect)

	// Confirm the 8-model list genuinely overflows the scroll viewport.
	lastOptBefore, ok := tt.AccessByRole(ui.RoleListItem, "Gemini 3.5 Flash")
	if ok && !lastOptBefore.Offscreen && lastOptBefore.Bounds.H > 0 {
		t.Fatalf("expected 8th model to initially be clipped/offscreen in scrollable viewport; bounds=%+v scroll=%+v",
			lastOptBefore.Bounds, scroll.Bounds)
	}

	checkVisibleStarButtons := func(phase string) int {
		t.Helper()
		checked := 0
		for _, acc := range tt.AccessAll() {
			if acc.Role != ui.RoleButton || acc.Offscreen || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
				continue
			}
			var modelName string
			switch {
			case strings.HasPrefix(acc.Name, "Star "):
				modelName = strings.TrimPrefix(acc.Name, "Star ")
			case strings.HasPrefix(acc.Name, "Unstar "):
				modelName = strings.TrimPrefix(acc.Name, "Unstar ")
			default:
				continue
			}
			checked++
			starRight := acc.Bounds.X + acc.Bounds.W
			maxAllowedRight := scroll.Bounds.X + scroll.Bounds.W - 8
			if starRight > maxAllowedRight {
				t.Fatalf("[%s] star button %q right edge %.1f encroaches on scrollbar gutter (max %.1f, scroll=%+v, star=%+v)",
					phase, acc.Name, starRight, maxAllowedRight, scroll.Bounds, acc.Bounds)
			}
			if acc.Bounds.X < scroll.Bounds.X {
				t.Fatalf("[%s] star button %q left edge %.1f outside scroll bounds %+v",
					phase, acc.Name, acc.Bounds.X, scroll.Bounds)
			}
			if opt, ok := tt.AccessByRole(ui.RoleListItem, modelName); ok && !opt.Offscreen && opt.Bounds.W > 0 {
				if opt.Bounds.X+opt.Bounds.W > acc.Bounds.X+0.5 {
					t.Fatalf("[%s] model option %q (%+v) overlaps its star button (%+v)",
						phase, modelName, opt.Bounds, acc.Bounds)
				}
			}
		}
		return checked
	}

	topCount := checkVisibleStarButtons("top")
	if topCount < 4 {
		t.Fatalf("expected at least 4 visible star buttons before scrolling, got %d", topCount)
	}

	// Scroll down to bottom models and verify their star buttons are also clear of the scrollbar gutter.
	cx := scroll.Bounds.X + scroll.Bounds.W/2
	cy := scroll.Bounds.Y + scroll.Bounds.H/2
	tt.Scroll(ui.Point{X: cx, Y: cy}, 0, 240)
	lastOptAfter, ok := tt.AccessByRole(ui.RoleListItem, "Gemini 3.5 Flash")
	if !ok || lastOptAfter.Offscreen || lastOptAfter.Bounds.H <= 0 {
		t.Fatalf("expected 8th model visible after scroll; ok=%v opt=%+v", ok, lastOptAfter)
	}
	bottomCount := checkVisibleStarButtons("scrolled")
	if bottomCount < 4 {
		t.Fatalf("expected at least 4 visible star buttons after scrolling, got %d", bottomCount)
	}
}
