package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestDesktopShellReactiveHygiene exercises the retained MyGo 1.0 desktop shell
// across workspace panes, composer popovers, modals, overlays, settings pages,
// theme/locale flips, and Vim/Standard toggles, asserting zero untracked reads,
// zero owned-scope writes, zero static effects, and zero outside store writes.
func TestDesktopShellReactiveHygiene(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})

	// 1. Toggle right review panel (Diff / Files / Plan) and bottom terminal drawer.
	app.rightPanelOpen = true
	app.notifyShell()
	app.notifyDiff()
	tt.Frame()

	for _, tab := range []int{rightTabFiles, rightTabPlan, rightTabDiff} {
		app.rightTab = tab
		app.notifyDiff()
		app.notifyPlan()
		tt.Frame()
	}

	app.toggleTerminal(true)
	tt.Frame()
	app.toggleTerminal(false)
	tt.Frame()

	// 2. Sidebar views (Projects <-> Attention) and collapse/expand.
	app.sidebarView = "attention"
	app.notifySidebar()
	tt.Frame()
	app.sidebarView = "projects"
	app.notifySidebar()
	tt.Frame()
	app.sidebarOpen = false
	app.notifyShell()
	tt.Frame()
	app.sidebarOpen = true
	app.notifyShell()
	tt.Frame()

	// 3. Composer popovers: Access, Where (+ create submenu), Model Picker (Stage 1 & Stage 2).
	app.openAccessPopover()
	tt.Frame()
	app.closeAccessPopover()
	tt.Frame()

	app.openWherePopover()
	tt.Frame()
	app.openWhereCreateSubmenu("feat/hygiene-check")
	tt.Frame()
	app.exitWhereCreateSubmenu()
	tt.Frame()
	app.closeWherePopover()
	tt.Frame()

	app.openModelPicker(false)
	tt.Frame()
	app.openModelPicker(true)
	tt.Frame()
	app.closeModelPicker()
	tt.Frame()

	// 4. Overlays & Modals: Picker, Command Bar, Open Project Modal, Remote Hosts Modal, Toast.
	app.openPicker("threads")
	tt.Frame()
	app.closePicker()
	tt.Frame()

	app.openProjectModal(false)
	tt.Frame()
	app.closeOpenProjectModal(true)
	tt.Frame()

	app.remoteModalOpen.Set(true)
	app.notifyOverlay()
	tt.Frame()
	app.remoteModalOpen.Set(false)
	app.notifyOverlay()
	tt.Frame()

	app.showToast("Reactive hygiene verified", false)
	tt.Frame()
	app.clearToast()
	tt.Frame()

	// 5. Settings shell across all 7 pages + Keymap Inspector + locale/theme/Vim flips.
	for _, page := range []string{
		settingsPageGeneral,
		settingsPageAppearance,
		settingsPageShortcuts,
		settingsPageProjects,
		settingsPageHosts,
		settingsPageUsage,
		settingsPageAbout,
	} {
		app.openSettings(page)
		tt.Frame()
	}
	app.closeSettings()
	tt.Frame()

	// Theme & locale cycles + Standard/Vim toggle.
	app.themeIdx = (app.themeIdx + 1) % len(app.themes)
	app.notifyTheme()
	tt.Frame()

	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	app.localeOverride = "en-US"
	app.notifyAll()
	tt.Frame()

	app.setVimModePreference(false)
	tt.Frame()
	app.setVimModePreference(true)
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("detected %d static effects reading no signals:\n%v", len(s), s)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}
