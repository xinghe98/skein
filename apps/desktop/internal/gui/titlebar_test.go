package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComputeTitleBarClearanceAndEdgePad(t *testing.T) {
	t.Run("computeTitleBarClearance", func(t *testing.T) {
		cases := []struct {
			name string
			in   ui.TitleBar
			want titleBarClearance
		}{
			{
				name: "headless-zero",
				in:   ui.TitleBar{},
				want: titleBarClearance{Height: integratedTitleBarH, Integrated: false},
			},
			{
				name: "negative-clamped",
				in:   ui.TitleBar{Height: -10, Left: -4, Right: -8, Bottom: -2},
				want: titleBarClearance{Height: integratedTitleBarH, Integrated: false},
			},
			{
				name: "macos-left-78",
				in:   ui.TitleBar{Height: 44, Left: 78, Bottom: 28},
				want: titleBarClearance{Height: 44, Left: 78, Right: 0, Bottom: 28, Integrated: true},
			},
			{
				name: "windows-right-138",
				in:   ui.TitleBar{Height: 44, Right: 138, Bottom: 44},
				want: titleBarClearance{Height: 44, Left: 0, Right: 138, Bottom: 44, Integrated: true},
			},
			{
				name: "linux-split-left-40-right-80",
				in:   ui.TitleBar{Height: 44, Left: 40, Right: 80, Bottom: 44},
				want: titleBarClearance{Height: 44, Left: 40, Right: 80, Bottom: 44, Integrated: true},
			},
			{
				name: "custom-taller-height-52",
				in:   ui.TitleBar{Height: 52, Right: 138, Bottom: 52},
				want: titleBarClearance{Height: 52, Left: 0, Right: 138, Bottom: 52, Integrated: true},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := computeTitleBarClearance(tc.in)
				if got != tc.want {
					t.Fatalf("computeTitleBarClearance(%+v) = %+v, want %+v", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("titleBarEdgePad", func(t *testing.T) {
		cases := []struct {
			name       string
			basePad    float32
			buttonSpan float32
			outerInset float32
			want       float32
		}{
			{
				name:       "headless-zero",
				basePad:    Space3,
				buttonSpan: 0,
				outerInset: Space1,
				want:       Space3,
			},
			{
				name:       "negative-span-falls-back",
				basePad:    SpaceSnug,
				buttonSpan: -4,
				outerInset: Space1,
				want:       SpaceSnug,
			},
			{
				name:       "macos-left-78-inset",
				basePad:    Space3,
				buttonSpan: 78,
				outerInset: Space1,
				want:       78 - Space1 + Space2,
			},
			{
				name:       "macos-left-78-flat",
				basePad:    Space3,
				buttonSpan: 78,
				outerInset: 0,
				want:       78 + Space2,
			},
			{
				name:       "windows-right-138-inset",
				basePad:    SpaceSnug,
				buttonSpan: 138,
				outerInset: Space1,
				want:       138 - Space1 + Space2,
			},
			{
				name:       "linux-left-40-inset",
				basePad:    Space3,
				buttonSpan: 40,
				outerInset: Space1,
				want:       40 - Space1 + Space2,
			},
			{
				name:       "linux-right-80-inset",
				basePad:    SpaceSnug,
				buttonSpan: 80,
				outerInset: Space1,
				want:       80 - Space1 + Space2,
			},
			{
				name:       "base-pad-wins-when-larger",
				basePad:    Space4,
				buttonSpan: 6,
				outerInset: Space1,
				want:       Space4,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := titleBarEdgePad(tc.basePad, tc.buttonSpan, tc.outerInset)
				if got != tc.want {
					t.Fatalf("titleBarEdgePad(%.1f, %.1f, %.1f) = %.1f, want %.1f",
						tc.basePad, tc.buttonSpan, tc.outerInset, got, tc.want)
				}
			})
		}
	})

	t.Run("shellOuterInsets", func(t *testing.T) {
		app := &App{insetCards: true}
		if got := app.shellOuterInsets(titleBarClearance{Height: integratedTitleBarH, Integrated: false}); got != (edgeInsets{Top: Space1, Right: Space1, Bottom: Space1, Left: Space1}) {
			t.Fatalf("non-integrated insetCards shellOuterInsets = %+v, want all Space1", got)
		}
		if got := app.shellOuterInsets(titleBarClearance{Height: integratedTitleBarH, Left: 78, Integrated: true}); got != (edgeInsets{Top: 0, Right: Space1, Bottom: Space1, Left: Space1}) {
			t.Fatalf("macOS integrated insetCards shellOuterInsets = %+v, want top=0 and sides/bottom=Space1", got)
		}
		if got := app.shellOuterInsets(titleBarClearance{Height: integratedTitleBarH, Right: 138, Bottom: 44, Integrated: true}); got != (edgeInsets{}) {
			t.Fatalf("Windows integrated insetCards shellOuterInsets = %+v, want flush zero insets", got)
		}
		if app.usesInsetCardChrome(titleBarClearance{Height: integratedTitleBarH, Right: 138, Bottom: 44, Integrated: true}) {
			t.Fatal("Windows integrated chrome must flush panes to native DWM frame instead of double-bordered inset cards")
		}
		if !app.usesInsetCardChrome(titleBarClearance{Height: integratedTitleBarH, Left: 78, Bottom: 28, Integrated: true}) {
			t.Fatal("macOS integrated chrome must preserve insetCards framing")
		}
		app.settingsOpen = true
		if got := app.shellOuterInsets(titleBarClearance{Height: integratedTitleBarH, Left: 78, Integrated: true}); got != (edgeInsets{}) {
			t.Fatalf("settingsOpen shellOuterInsets = %+v, want zero", got)
		}
		app.settingsOpen = false
		app.insetCards = false
		if got := app.shellOuterInsets(titleBarClearance{Height: integratedTitleBarH, Right: 138, Integrated: true}); got != (edgeInsets{}) {
			t.Fatalf("flat shellOuterInsets = %+v, want zero", got)
		}
	})

	t.Run("windowsWindowBorderAndPaneFocusColors", func(t *testing.T) {
		for _, spec := range BuiltinThemes() {
			focusedCol := windowsWindowBorderColor(spec, true)
			blurredCol := windowsWindowBorderColor(spec, false)
			if focusedCol == blurredCol {
				t.Fatalf("theme %q: focused and blurred Windows DWM border colors must differ (%+v)", spec.Name, focusedCol)
			}
			focusedRef := colorToWin32COLORREF(focusedCol)
			blurredRef := colorToWin32COLORREF(blurredCol)
			if focusedRef == 0 || blurredRef == 0 || focusedRef == blurredRef {
				t.Fatalf("theme %q: invalid Windows COLORREF focused=0x%06x blurred=0x%06x", spec.Name, focusedRef, blurredRef)
			}

			restPane := paneFocusBorderColor(spec, false)
			focusPane := paneFocusBorderColor(spec, true)
			if restPane == focusPane {
				t.Fatalf("theme %q: focused pane border must differ subtly from resting hairline", spec.Name)
			}
			if focusPane == spec.Tokens.ActiveBorder {
				t.Fatalf("theme %q: focused pane border should be softened rather than raw opaque ActiveBorder", spec.Name)
			}

			restHdrW, restHdrCol := paneFocusHeaderBorder(spec, false)
			focusHdrW, focusHdrCol := paneFocusHeaderBorder(spec, true)
			if restHdrW != 1 || focusHdrW != 1.5 || restHdrCol == focusHdrCol {
				t.Fatalf("theme %q: unexpected pane header border rest=(%.1f,%+v) focus=(%.1f,%+v)",
					spec.Name, restHdrW, restHdrCol, focusHdrW, focusHdrCol)
			}
		}
	})

	t.Run("syncNativeWindowChromeNilSafe", func(t *testing.T) {
		syncWindowButtonsTheme(nil, true)
		syncWindowButtonsTheme(nil, false)
		for _, spec := range BuiltinThemes() {
			syncNativeWindowChrome(nil, spec, true)
			syncNativeWindowChrome(nil, spec, false)
		}
	})
}

func requireTitleBarButton(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	acc, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("missing RoleButton %q; access=%+v", name, tt.AccessAll())
	}
	if acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("RoleButton %q has empty bounds: %+v", name, acc.Bounds)
	}
	return acc
}

func TestIntegratedTitleBarClearanceLayouts(t *testing.T) {
	const winW = float32(1380)
	const winH = float32(860)

	newTestApp := func(t *testing.T) (*App, *ui.Tester) {
		t.Helper()
		app := New(Options{
			Headless:      true,
			InitialLocale: "en-US",
		})
		t.Cleanup(app.Close)
		tt := ui.NewTester(app.View, float32(winW), float32(winH))
		return app, tt
	}

	t.Run("macOS", func(t *testing.T) {
		bar := ui.TitleBar{Height: 44, Left: 78, Bottom: 28}
		for _, inset := range []bool{true, false} {
			mode := "flat"
			if inset {
				mode = "inset"
			}
			t.Run(mode, func(t *testing.T) {
				app, tt := newTestApp(t)
				app.insetCards = inset
				tt.SetTitleBar(bar)
				m := app.msgs()

				// 1. sidebarOpen: btn-collapse-sidebar clears macOS traffic lights (Left=78).
				collapseBtn := requireTitleBarButton(t, tt, m.HeaderToggleSidebar())
				if collapseBtn.Bounds.X < bar.Left {
					t.Fatalf("macOS (%s) btn-collapse-sidebar overlaps traffic lights: X=%.2f < Left=%.2f (bounds=%+v)",
						mode, collapseBtn.Bounds.X, bar.Left, collapseBtn.Bounds)
				}

				// 2. !sidebarOpen: btn-expand-sidebar clears macOS traffic lights (Left=78).
				app.sidebarOpen = false
				tt.Frame()
				expandBtn := requireTitleBarButton(t, tt, m.HeaderToggleSidebar())
				if expandBtn.Bounds.X < bar.Left {
					t.Fatalf("macOS (%s) btn-expand-sidebar overlaps traffic lights: X=%.2f < Left=%.2f (bounds=%+v)",
						mode, expandBtn.Bounds.X, bar.Left, expandBtn.Bounds)
				}

				// 3. settingsOpen: btn-settings-back clears macOS traffic-light rect (0, 0, Left=78, Bottom=28).
				app.openSettings(settingsPageGeneral)
				tt.Frame()
				backBtn := requireTitleBarButton(t, tt, m.SettingsNavBack())
				if backBtn.Bounds.X < bar.Left && backBtn.Bounds.Y < bar.Bottom {
					t.Fatalf("macOS (%s) btn-settings-back overlaps traffic lights (0,0,%.0f,%.0f): bounds=%+v",
						mode, bar.Left, bar.Bottom, backBtn.Bounds)
				}
			})
		}
	})

	t.Run("Windows", func(t *testing.T) {
		bar := ui.TitleBar{Height: 44, Right: 138, Bottom: 44}
		for _, inset := range []bool{true, false} {
			mode := "flat"
			if inset {
				mode = "inset"
			}
			t.Run(mode, func(t *testing.T) {
				app, tt := newTestApp(t)
				app.insetCards = inset
				app.rightPanelOpen = false
				app.notifyShell()
				tt.SetTitleBar(bar)
				m := app.msgs()

				// 1. !rightPanelOpen: btn-toggle-right stays left of Windows caption buttons (winW - 138).
				toggleRight := requireTitleBarButton(t, tt, m.HeaderToggleRightPanel())
				if rightEdge := toggleRight.Bounds.X + toggleRight.Bounds.W; rightEdge > winW-bar.Right {
					t.Fatalf("Windows (%s) btn-toggle-right overlaps caption buttons: rightEdge=%.2f > %.2f (bounds=%+v)",
						mode, rightEdge, winW-bar.Right, toggleRight.Bounds)
				}

				// 1b. Flush Windows outer edges: top-right corner under Close button & outer right edge
				// must carry HeaderBg/Background directly, never InsetFrameBg gutter or opaque ActiveBorder.
				img := tt.Image()
				spec := app.currentTheme()
				headerBg := spec.HeaderBg.SRGB()
				activeBorder := spec.Tokens.ActiveBorder.SRGB()
				topRightPx := img.RGBAAt(int(winW)-2, 2)
				if topRightPx.R != headerBg.R || topRightPx.G != headerBg.G || topRightPx.B != headerBg.B {
					t.Fatalf("Windows (%s) top-right under caption buttons not flush with HeaderBg: got (%d,%d,%d) want (%d,%d,%d)",
						mode, topRightPx.R, topRightPx.G, topRightPx.B, headerBg.R, headerBg.G, headerBg.B)
				}
				rightEdgePx := img.RGBAAt(int(winW)-1, 120)
				if rightEdgePx.R == activeBorder.R && rightEdgePx.G == activeBorder.G && rightEdgePx.B == activeBorder.B {
					t.Fatalf("Windows (%s) outer right window edge must not paint raw ActiveBorder purple frame", mode)
				}

				// 2. rightPanelOpen: btn-close-right stays left of Windows caption buttons and within top header band.
				app.rightPanelOpen = true
				app.notifyShell()
				tt.Frame()
				closeRight := requireTitleBarButton(t, tt, m.RightClose())
				if rightEdge := closeRight.Bounds.X + closeRight.Bounds.W; rightEdge > winW-bar.Right {
					t.Fatalf("Windows (%s) btn-close-right overlaps caption buttons: rightEdge=%.2f > %.2f (bounds=%+v)",
						mode, rightEdge, winW-bar.Right, closeRight.Bounds)
				}
				if bottomEdge := closeRight.Bounds.Y + closeRight.Bounds.H; bottomEdge > bar.Height+2 {
					t.Fatalf("Windows (%s) btn-close-right outside 44px top header band: bottomEdge=%.2f > %.2f (bounds=%+v)",
						mode, bottomEdge, bar.Height+2, closeRight.Bounds)
				}
			})
		}
	})

	t.Run("LinuxSplitControls", func(t *testing.T) {
		bar := ui.TitleBar{Height: 44, Left: 40, Right: 80, Bottom: 44}
		app, tt := newTestApp(t)
		app.rightPanelOpen = false
		app.notifyShell()
		tt.SetTitleBar(bar)
		m := app.msgs()

		// Both sidebar collapse button (left) and right-panel toggle button (right) stay clear.
		collapseBtn := requireTitleBarButton(t, tt, m.HeaderToggleSidebar())
		if collapseBtn.Bounds.X < bar.Left {
			t.Fatalf("Linux split btn-collapse-sidebar overlaps left controls: X=%.2f < Left=%.2f (bounds=%+v)",
				collapseBtn.Bounds.X, bar.Left, collapseBtn.Bounds)
		}
		toggleRight := requireTitleBarButton(t, tt, m.HeaderToggleRightPanel())
		if rightEdge := toggleRight.Bounds.X + toggleRight.Bounds.W; rightEdge > winW-bar.Right {
			t.Fatalf("Linux split btn-toggle-right overlaps right controls: rightEdge=%.2f > %.2f (bounds=%+v)",
				rightEdge, winW-bar.Right, toggleRight.Bounds)
		}

		// With sidebar collapsed and right panel open, expand button (left) and close button (right) stay clear.
		app.sidebarOpen = false
		app.rightPanelOpen = true
		app.notifyShell()
		tt.Frame()
		expandBtn := requireTitleBarButton(t, tt, m.HeaderToggleSidebar())
		if expandBtn.Bounds.X < bar.Left {
			t.Fatalf("Linux split btn-expand-sidebar overlaps left controls: X=%.2f < Left=%.2f (bounds=%+v)",
				expandBtn.Bounds.X, bar.Left, expandBtn.Bounds)
		}
		closeRight := requireTitleBarButton(t, tt, m.RightClose())
		if rightEdge := closeRight.Bounds.X + closeRight.Bounds.W; rightEdge > winW-bar.Right {
			t.Fatalf("Linux split btn-close-right overlaps right controls: rightEdge=%.2f > %.2f (bounds=%+v)",
				rightEdge, winW-bar.Right, closeRight.Bounds)
		}

		// Settings back button also clears left controls.
		app.openSettings(settingsPageGeneral)
		tt.Frame()
		backBtn := requireTitleBarButton(t, tt, m.SettingsNavBack())
		if backBtn.Bounds.X < bar.Left && backBtn.Bounds.Y < bar.Bottom {
			t.Fatalf("Linux split btn-settings-back overlaps left controls (0,0,%.0f,%.0f): bounds=%+v",
				bar.Left, bar.Bottom, backBtn.Bounds)
		}
	})

	t.Run("TablineRendersBelowChatHeader", func(t *testing.T) {
		bar := ui.TitleBar{Height: 44, Right: 138, Bottom: 44}
		app, tt := newTestApp(t)
		app.showTabline = true
		app.rightPanelOpen = false
		app.notifyShell()
		tt.SetTitleBar(bar)
		m := app.msgs()

		toggleRight := requireTitleBarButton(t, tt, m.HeaderToggleRightPanel())
		if bottomEdge := toggleRight.Bounds.Y + toggleRight.Bounds.H; bottomEdge > bar.Height+2 {
			t.Fatalf("chat-header button pushed below top 44px band when showTabline=true: bounds=%+v", toggleRight.Bounds)
		}

		var firstTab *threadItem
		for _, pg := range app.projects {
			for _, th := range pg.Threads {
				if app.indexOfThread(th.ID) >= 0 {
					firstTab = th
					break
				}
			}
			if firstTab != nil {
				break
			}
		}
		if firstTab == nil {
			t.Fatal("expected at least one thread for tabline check")
		}
		tabBtn := requireTitleBarButton(t, tt, m.TablinePrefix(1, firstTab.Title))
		if tabBtn.Bounds.Y < integratedTitleBarH {
			t.Fatalf("expected tabline button below 44px chat-header, got Y=%.2f (bounds=%+v)", tabBtn.Bounds.Y, tabBtn.Bounds)
		}
	})
}

func TestIntegratedTitleBarDragAndDoubleClickAllPanes(t *testing.T) {
	const winW = float32(1380)
	const winH = float32(860)
	winBar := ui.TitleBar{Height: 44, Right: 138, Bottom: 44}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	t.Cleanup(app.Close)
	app.sidebarOpen = true
	app.rightPanelOpen = true
	app.preferredRightPanelWidth = 560
	app.rightPanelWidth = 560
	app.rightPanelWidthSig.Set(560)
	app.notifyShell()

	tt := ui.NewTester(app.View, winW, winH)
	tt.SetTitleBar(winBar)
	tt.Frame()
	m := app.msgs()

	// 1. Left sidebar header empty drag region.
	collapseBtn := requireTitleBarButton(t, tt, m.HeaderToggleSidebar())
	sidebarDragPt := ui.Point{X: collapseBtn.Bounds.X - 24, Y: 22}
	if !tt.DragRegionAt(sidebarDragPt) {
		t.Fatalf("sidebar-header empty space at %+v should be a window drag region", sidebarDragPt)
	}
	dragsBefore := tt.WindowDrags()
	doublesBefore := tt.TitleBarDoubleClicks()
	tt.ClickAt(sidebarDragPt)
	tt.ClickCount(sidebarDragPt, 2)
	tt.Frame()
	if tt.WindowDrags() != dragsBefore+1 || tt.TitleBarDoubleClicks() != doublesBefore+1 {
		t.Fatalf("sidebar-header drag/dblclick counts: drags=%d(+%d) doubles=%d(+%d), want +1/+1",
			tt.WindowDrags(), tt.WindowDrags()-dragsBefore, tt.TitleBarDoubleClicks(), tt.TitleBarDoubleClicks()-doublesBefore)
	}

	// 2. Center chat header empty drag region (between left title/badges and right-side header buttons).
	cur := app.activeThread()
	if cur == nil {
		t.Fatal("expected active thread for chat-header drag test")
	}
	// Find the leftmost interactive button on the right half of chat-header (Y < 44, X inside center pane).
	// Sidebar is ~248px, right panel is 520px -> center pane spans roughly [248, 860].
	var centerLeftmostActionX float32 = winW
	for _, acc := range tt.AccessAll() {
		if acc.Role != ui.RoleButton || acc.Bounds.W <= 0 || acc.Bounds.Y >= integratedTitleBarH {
			continue
		}
		if acc.Bounds.X > 360 && acc.Bounds.X < winW-520 {
			if acc.Bounds.X < centerLeftmostActionX {
				centerLeftmostActionX = acc.Bounds.X
			}
		}
	}
	if centerLeftmostActionX >= winW {
		t.Fatalf("could not find right-side action buttons in chat-header; access=%+v", tt.AccessAll())
	}
	chatEmptyPt := ui.Point{X: centerLeftmostActionX - 24, Y: 22}
	if !tt.DragRegionAt(chatEmptyPt) {
		t.Fatalf("chat-header empty space at %+v should be a window drag region (leftmostActionX=%.1f)",
			chatEmptyPt, centerLeftmostActionX)
	}
	dragsBefore = tt.WindowDrags()
	doublesBefore = tt.TitleBarDoubleClicks()
	tt.ClickAt(chatEmptyPt)
	tt.ClickCount(chatEmptyPt, 2)
	tt.Frame()
	if tt.WindowDrags() != dragsBefore+1 || tt.TitleBarDoubleClicks() != doublesBefore+1 {
		t.Fatalf("chat-header empty space drag/dblclick: drags=+%d doubles=+%d, want +1/+1",
			tt.WindowDrags()-dragsBefore, tt.TitleBarDoubleClicks()-doublesBefore)
	}
	if app.titleEditActive {
		t.Fatalf("double-clicking empty space in chat-header must maximize window, not enter title edit")
	}

	// 2b. Dragging directly on the thread title text moves the window, while
	// double-clicking directly on the title text opens inline rename.
	// Locate the header title inside chat-header (Y < 44, X > sidebar width).
	// The project prefix sits at X ~= sidebarW + 14; place a point on the title text just right of it.
	projPrefixRect, ok := tt.Find(cur.ProjectName + " /")
	if !ok || projPrefixRect.Y >= integratedTitleBarH {
		t.Fatalf("could not find project prefix %q in chat-header: rect=%+v ok=%v", cur.ProjectName+" /", projPrefixRect, ok)
	}
	titleCenter := ui.Point{X: projPrefixRect.X + projPrefixRect.W + 24, Y: 22}
	if !tt.DragRegionAt(titleCenter) {
		t.Fatalf("thread title text at %+v should participate in window drag (prefix=%+v)", titleCenter, projPrefixRect)
	}
	dragsBefore = tt.WindowDrags()
	doublesBefore = tt.TitleBarDoubleClicks()
	tt.ClickAt(titleCenter)
	tt.Frame()
	if tt.WindowDrags() != dragsBefore+1 {
		t.Fatalf("pressing thread title text should start window drag, got +%d", tt.WindowDrags()-dragsBefore)
	}
	tt.ClickCount(titleCenter, 2)
	tt.Frame()
	if !app.titleEditActive {
		t.Fatalf("double-clicking thread title text should enter inline rename")
	}
	if tt.TitleBarDoubleClicks() != doublesBefore {
		t.Fatalf("double-clicking thread title text should rename instead of maximizing window")
	}
	// Cancel title edit cleanly with Escape.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.titleEditActive {
		t.Fatalf("expected Escape to exit inline title edit")
	}

	// 2c. Also verify center chat-header drag works when right panel is closed (wide center header).
	app.rightPanelOpen = false
	app.notifyShell()
	tt.Frame()
	wideCenterDragPt := ui.Point{X: 700, Y: 22}
	if !tt.DragRegionAt(wideCenterDragPt) {
		t.Fatalf("wide chat-header empty space at %+v should be a window drag region", wideCenterDragPt)
	}
	dragsBefore = tt.WindowDrags()
	doublesBefore = tt.TitleBarDoubleClicks()
	tt.ClickAt(wideCenterDragPt)
	tt.ClickCount(wideCenterDragPt, 2)
	tt.Frame()
	if tt.WindowDrags() != dragsBefore+1 || tt.TitleBarDoubleClicks() != doublesBefore+1 {
		t.Fatalf("wide chat-header drag/dblclick: drags=+%d doubles=+%d, want +1/+1",
			tt.WindowDrags()-dragsBefore, tt.TitleBarDoubleClicks()-doublesBefore)
	}
	app.rightPanelOpen = true
	app.notifyShell()
	tt.Frame()

	// 3. Right review panel header empty drag region (between tabs and close button).
	closeRightBtn := requireTitleBarButton(t, tt, m.RightClose())
	rightDragPt := ui.Point{X: closeRightBtn.Bounds.X - 24, Y: 22}
	if !tt.DragRegionAt(rightDragPt) {
		t.Fatalf("right-panel-header empty space at %+v should be a window drag region (close=%+v)",
			rightDragPt, closeRightBtn.Bounds)
	}
	dragsBefore = tt.WindowDrags()
	doublesBefore = tt.TitleBarDoubleClicks()
	tt.ClickAt(rightDragPt)
	tt.ClickCount(rightDragPt, 2)
	tt.Frame()
	if tt.WindowDrags() != dragsBefore+1 || tt.TitleBarDoubleClicks() != doublesBefore+1 {
		t.Fatalf("right-panel-header empty space drag/dblclick: drags=+%d doubles=+%d, want +1/+1",
			tt.WindowDrags()-dragsBefore, tt.TitleBarDoubleClicks()-doublesBefore)
	}
	// Vertical margin above a tab button inside the 44px right-panel-header is also draggable.
	rightTopMarginPt := ui.Point{X: closeRightBtn.Bounds.X - 80, Y: 4}
	if !tt.DragRegionAt(rightTopMarginPt) {
		t.Fatalf("right-panel-header top strip at %+v should be a window drag region", rightTopMarginPt)
	}

	// Clicking an actual button (close right panel) must click the button, NOT drag the window.
	dragsBefore = tt.WindowDrags()
	tt.ClickAt(closeRightBtn.Bounds.Center())
	tt.Frame()
	if app.rightPanelOpen {
		t.Fatalf("clicking btn-close-right should close right panel")
	}
	if tt.WindowDrags() != dragsBefore {
		t.Fatalf("clicking btn-close-right must not start window drag")
	}

	// 4. Settings view top bars (both nav column and content column).
	app.openSettings(settingsPageGeneral)
	tt.Frame()
	settingsNavPt := ui.Point{X: 110, Y: 22}
	settingsContentPt := ui.Point{X: 700, Y: 22}
	for _, tc := range []struct {
		name string
		pt   ui.Point
	}{
		{"settings-nav-titlebar", settingsNavPt},
		{"settings-content-titlebar", settingsContentPt},
	} {
		if !tt.DragRegionAt(tc.pt) {
			t.Fatalf("%s at %+v should be a window drag region", tc.name, tc.pt)
		}
		dragsBefore = tt.WindowDrags()
		doublesBefore = tt.TitleBarDoubleClicks()
		tt.ClickAt(tc.pt)
		tt.ClickCount(tc.pt, 2)
		tt.Frame()
		if tt.WindowDrags() != dragsBefore+1 || tt.TitleBarDoubleClicks() != doublesBefore+1 {
			t.Fatalf("%s drag/dblclick: drags=+%d doubles=+%d, want +1/+1",
				tc.name, tt.WindowDrags()-dragsBefore, tt.TitleBarDoubleClicks()-doublesBefore)
		}
	}

	// 5. Usage Quotas drawer top 44px bar.
	app.closeSettings()
	app.openUsageQuotasDrawer()
	tt.Frame()
	drawerTitlePt := ui.Point{X: winW - 220, Y: 22}
	if !tt.DragRegionAt(drawerTitlePt) {
		t.Fatalf("usage-quotas-drawer-titlebar at %+v should be a window drag region", drawerTitlePt)
	}
	dragsBefore = tt.WindowDrags()
	doublesBefore = tt.TitleBarDoubleClicks()
	tt.ClickAt(drawerTitlePt)
	tt.ClickCount(drawerTitlePt, 2)
	tt.Frame()
	if tt.WindowDrags() != dragsBefore+1 || tt.TitleBarDoubleClicks() != doublesBefore+1 {
		t.Fatalf("usage-quotas-drawer-titlebar drag/dblclick: drags=+%d doubles=+%d, want +1/+1",
			tt.WindowDrags()-dragsBefore, tt.TitleBarDoubleClicks()-doublesBefore)
	}

	assertZeroReactiveHygiene(t, tt, "integrated-titlebar-drag-all-panes")
}
