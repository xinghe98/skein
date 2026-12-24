package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/xinghe98/skein/apps/desktop/locales"
)

type fakeTrayWindow struct {
	visible         bool
	minimized       bool
	showCalls       int
	hideCalls       int
	restoreCalls    int
	focusCalls      int
	invalidateCalls int
	updateCalls     int
	order           []string
}

func (w *fakeTrayWindow) IsVisible() bool   { return w.visible }
func (w *fakeTrayWindow) IsMinimized() bool { return w.minimized }
func (w *fakeTrayWindow) Show() {
	w.showCalls++
	w.visible = true
	w.order = append(w.order, "show")
}
func (w *fakeTrayWindow) Hide() {
	w.hideCalls++
	w.visible = false
	w.order = append(w.order, "hide")
}
func (w *fakeTrayWindow) Restore() {
	w.restoreCalls++
	w.minimized = false
	w.order = append(w.order, "restore")
}
func (w *fakeTrayWindow) Focus() {
	w.focusCalls++
	w.order = append(w.order, "focus")
}
func (w *fakeTrayWindow) Invalidate() {
	w.invalidateCalls++
	w.order = append(w.order, "invalidate")
}
func (w *fakeTrayWindow) Update(fn func()) {
	w.updateCalls++
	w.order = append(w.order, "update")
	if fn != nil {
		fn()
	}
}

type fakeTrayHandle struct {
	opts         mygo.TrayOptions
	toolTip      string
	menu         *mygo.Menu
	setMenuCalls int
	onClick      func()
	destroyCalls int
}

func (t *fakeTrayHandle) SetToolTip(tip string) { t.toolTip = tip }
func (t *fakeTrayHandle) SetMenu(m *mygo.Menu) {
	t.menu = m
	t.setMenuCalls++
}
func (t *fakeTrayHandle) OnClick(fn func()) func() {
	t.onClick = fn
	return func() { t.onClick = nil }
}
func (t *fakeTrayHandle) Destroy() { t.destroyCalls++ }

func findMenuItemByID(m *mygo.Menu, id string) *mygo.MenuItem {
	if m == nil {
		return nil
	}
	for _, it := range m.Items() {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func TestDesktopTrayCloseHidesWindowAndKeepsUIAlive(t *testing.T) {
	win := &fakeTrayWindow{visible: true}
	var fakeTray *fakeTrayHandle
	quitCalls := 0
	focusAppCalls := 0
	locale := "zh-CN"

	ctrl := newDesktopTrayController(desktopTrayOptions{
		Window: win,
		FocusApp: func() {
			focusAppCalls++
			win.order = append(win.order, "focusApp")
		},
		QuitApp:    func() { quitCalls++ },
		LocaleMsgs: func() locales.Messages { return locales.In(locale) },
		NewTray: func(opts mygo.TrayOptions) (trayHandle, error) {
			fakeTray = &fakeTrayHandle{
				opts:    opts,
				toolTip: opts.ToolTip,
				menu:    opts.Menu,
			}
			return fakeTray, nil
		},
	})

	if err := ctrl.Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	if !ctrl.Active() {
		t.Fatal("expected tray controller to be active after Init")
	}
	if fakeTray.opts.ID != trayIconID {
		t.Fatalf("tray ID = %q, want %q", fakeTray.opts.ID, trayIconID)
	}
	if !bytes.Equal(fakeTray.opts.Icon, trayIconPNG) {
		t.Fatal("expected tray icon to use embedded 64x64 rounded trayIconPNG")
	}
	if fakeTray.opts.IconIsTemplate {
		t.Fatal("expected full-color mascot tray icon not to be marked as monochrome template")
	}
	if fakeTray.toolTip != locales.In("zh-CN").TrayTooltip() {
		t.Fatalf("initial tooltip = %q, want %q", fakeTray.toolTip, locales.In("zh-CN").TrayTooltip())
	}
	if got := findMenuItemByID(fakeTray.menu, trayMenuToggleID).Label; got != locales.In("zh-CN").TrayHideWindow() {
		t.Fatalf("visible window toggle label = %q, want %q", got, locales.In("zh-CN").TrayHideWindow())
	}

	// Closing the window must prevent close and hide instead of quitting.
	ev := &mygo.CloseEvent{}
	if !ctrl.HandleClose(ev) {
		t.Fatal("expected HandleClose to intercept window close while tray is active")
	}
	if !ev.DefaultPrevented() {
		t.Fatal("expected CloseEvent.DefaultPrevented() to be true when hiding to tray")
	}
	if win.visible || win.hideCalls != 1 {
		t.Fatalf("expected window hidden once, visible=%v hideCalls=%d", win.visible, win.hideCalls)
	}
	if quitCalls != 0 {
		t.Fatalf("expected QuitApp not to be called on window close, got %d", quitCalls)
	}
	if got := findMenuItemByID(fakeTray.menu, trayMenuToggleID).Label; got != locales.In("zh-CN").TrayShowWindow() {
		t.Fatalf("hidden window toggle label = %q, want %q", got, locales.In("zh-CN").TrayShowWindow())
	}

	// Left-clicking the tray icon restores, shows, activates, focuses, and invalidates the window.
	win.order = nil
	if fakeTray.onClick == nil {
		t.Fatal("expected tray OnClick handler to be registered")
	}
	fakeTray.onClick()
	if !win.visible || win.showCalls != 1 || focusAppCalls != 1 || win.focusCalls != 1 || win.invalidateCalls != 1 {
		t.Fatalf("unexpected restore state: visible=%v show=%d focusApp=%d focus=%d invalidate=%d",
			win.visible, win.showCalls, focusAppCalls, win.focusCalls, win.invalidateCalls)
	}
	if gotOrder := strings.Join(win.order, ","); gotOrder != "show,focusApp,focus,invalidate" {
		t.Fatalf("restore call order = %q, want %q", gotOrder, "show,focusApp,focus,invalidate")
	}
	if got := findMenuItemByID(fakeTray.menu, trayMenuToggleID).Label; got != locales.In("zh-CN").TrayHideWindow() {
		t.Fatalf("restored window toggle label = %q, want %q", got, locales.In("zh-CN").TrayHideWindow())
	}
}

func TestDesktopTrayQuitAndCancelLifecycle(t *testing.T) {
	win := &fakeTrayWindow{visible: true}
	var fakeTray *fakeTrayHandle
	quitCalls := 0

	ctrl := newDesktopTrayController(desktopTrayOptions{
		Window:     win,
		FocusApp:   func() {},
		QuitApp:    func() { quitCalls++ },
		LocaleMsgs: func() locales.Messages { return locales.In("en-US") },
		NewTray: func(opts mygo.TrayOptions) (trayHandle, error) {
			fakeTray = &fakeTrayHandle{opts: opts, toolTip: opts.ToolTip, menu: opts.Menu}
			return fakeTray, nil
		},
	})
	if err := ctrl.Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}

	// Clicking "Quit skein" in the tray menu calls QuitApp.
	quitItem := findMenuItemByID(fakeTray.menu, trayMenuQuitID)
	if quitItem == nil || quitItem.Click == nil {
		t.Fatal("expected Quit menu item with Click handler")
	}
	quitItem.Click(quitItem, nil)
	if quitCalls != 1 {
		t.Fatalf("expected QuitApp called once, got %d", quitCalls)
	}

	// OnBeforeQuit allows window close to proceed without PreventDefault.
	ctrl.MarkBeforeQuit()
	if !ctrl.IsQuitting() {
		t.Fatal("expected IsQuitting() == true after MarkBeforeQuit")
	}
	ev := &mygo.CloseEvent{}
	if ctrl.HandleClose(ev) {
		t.Fatal("expected HandleClose not to intercept close during quit")
	}
	if ev.DefaultPrevented() {
		t.Fatal("expected CloseEvent not prevented during quit")
	}

	// If a quit is canceled, close-to-tray must resume working.
	ctrl.MarkQuitCanceled()
	if ctrl.IsQuitting() {
		t.Fatal("expected IsQuitting() == false after MarkQuitCanceled")
	}
	ev2 := &mygo.CloseEvent{}
	if !ctrl.HandleClose(ev2) || !ev2.DefaultPrevented() {
		t.Fatal("expected HandleClose to resume hiding after MarkQuitCanceled")
	}

	// Destroy must remove tray icon idempotently.
	ctrl.Destroy()
	ctrl.Destroy()
	if fakeTray.destroyCalls != 1 {
		t.Fatalf("expected tray Destroy called once, got %d", fakeTray.destroyCalls)
	}
	if ctrl.Active() {
		t.Fatal("expected Active() == false after Destroy")
	}
}

func TestDesktopTrayUnavailableFallsBackToNormalClose(t *testing.T) {
	win := &fakeTrayWindow{visible: true}
	var logs []string
	ctrl := newDesktopTrayController(desktopTrayOptions{
		Window:     win,
		FocusApp:   func() {},
		QuitApp:    func() {},
		LocaleMsgs: func() locales.Messages { return locales.In("en-US") },
		NewTray: func(mygo.TrayOptions) (trayHandle, error) {
			return nil, errors.New("no StatusNotifierWatcher")
		},
		Logf: func(format string, args ...any) {
			logs = append(logs, fmt.Sprintf(format, args...))
		},
	})

	if err := ctrl.Init(); err == nil {
		t.Fatal("expected Init to return tray creation error")
	}
	if ctrl.Active() {
		t.Fatal("expected Active() == false when tray creation fails")
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "no StatusNotifierWatcher") {
		t.Fatalf("expected single warning log, got %v", logs)
	}

	// Closing must NOT be intercepted when no tray icon exists.
	ev := &mygo.CloseEvent{}
	if ctrl.HandleClose(ev) || ev.DefaultPrevented() || win.hideCalls != 0 {
		t.Fatalf("expected normal close when tray unavailable; prevented=%v hideCalls=%d", ev.DefaultPrevented(), win.hideCalls)
	}
}

func TestDesktopTrayMenuActionsMinimizedRestoreAndLocaleRefresh(t *testing.T) {
	win := &fakeTrayWindow{visible: true, minimized: true}
	var fakeTray *fakeTrayHandle
	settingsOpened := 0
	locale := "en-US"

	ctrl := newDesktopTrayController(desktopTrayOptions{
		Window:       win,
		OpenSettings: func() { settingsOpened++ },
		FocusApp:     func() {},
		QuitApp:      func() {},
		LocaleMsgs:   func() locales.Messages { return locales.In(locale) },
		NewTray: func(opts mygo.TrayOptions) (trayHandle, error) {
			fakeTray = &fakeTrayHandle{opts: opts, toolTip: opts.ToolTip, menu: opts.Menu}
			return fakeTray, nil
		},
	})
	if err := ctrl.Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}

	// Minimized window should offer "Show skein" and call Restore -> Show on click.
	ctrl.SetWindowState(true, true)
	toggle := findMenuItemByID(fakeTray.menu, trayMenuToggleID)
	if toggle.Label != locales.In("en-US").TrayShowWindow() {
		t.Fatalf("minimized toggle label = %q, want %q", toggle.Label, locales.In("en-US").TrayShowWindow())
	}
	toggle.Click(toggle, nil)
	if win.restoreCalls != 1 || win.showCalls != 1 || win.minimized {
		t.Fatalf("expected minimized window restored and shown: restore=%d show=%d minimized=%v",
			win.restoreCalls, win.showCalls, win.minimized)
	}

	// Clicking toggle again while visible hides the window.
	toggle = findMenuItemByID(fakeTray.menu, trayMenuToggleID)
	if toggle.Label != locales.In("en-US").TrayHideWindow() {
		t.Fatalf("visible toggle label = %q, want %q", toggle.Label, locales.In("en-US").TrayHideWindow())
	}
	toggle.Click(toggle, nil)
	if win.visible || win.hideCalls != 1 {
		t.Fatalf("expected toggle to hide visible window: visible=%v hideCalls=%d", win.visible, win.hideCalls)
	}

	// Switching locale updates tooltip and menu labels live.
	locale = "zh-CN"
	ctrl.RefreshLocale()
	if fakeTray.toolTip != locales.In("zh-CN").TrayTooltip() {
		t.Fatalf("refreshed tooltip = %q, want %q", fakeTray.toolTip, locales.In("zh-CN").TrayTooltip())
	}
	settingsItem := findMenuItemByID(fakeTray.menu, trayMenuSettingsID)
	if settingsItem.Label != locales.In("zh-CN").TrayOpenSettings() {
		t.Fatalf("refreshed settings label = %q, want %q", settingsItem.Label, locales.In("zh-CN").TrayOpenSettings())
	}
	if quitItem := findMenuItemByID(fakeTray.menu, trayMenuQuitID); quitItem.Label != locales.In("zh-CN").TrayQuit() {
		t.Fatalf("refreshed quit label = %q, want %q", quitItem.Label, locales.In("zh-CN").TrayQuit())
	}

	// Clicking Settings restores the hidden window and invokes OpenSettings via Window.Update.
	settingsItem.Click(settingsItem, nil)
	if !win.visible || win.updateCalls != 1 || settingsOpened != 1 {
		t.Fatalf("expected Settings item to show window and open settings: visible=%v update=%d opened=%d",
			win.visible, win.updateCalls, settingsOpened)
	}
}

func TestShouldUseSingleInstanceLock(t *testing.T) {
	if !shouldUseSingleInstanceLock("", 0) {
		t.Fatal("expected single-instance lock enabled for standard desktop launch")
	}
	if !shouldUseSingleInstanceLock("   ", 0) {
		t.Fatal("expected single-instance lock enabled when homeFlag is whitespace")
	}
	if shouldUseSingleInstanceLock(".skein-dev", 0) {
		t.Fatal("expected single-instance lock disabled when explicit -home override is set")
	}
	if shouldUseSingleInstanceLock("", 1500) {
		t.Fatal("expected single-instance lock disabled for -autoclose-ms smoke runs")
	}
}
