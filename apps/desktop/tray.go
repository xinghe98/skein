package main

import (
	"log"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/xinghe98/skein/apps/desktop/locales"
)

const (
	trayIconID         = "skein.main"
	trayMenuToggleID   = "tray.toggle_window"
	trayMenuSettingsID = "tray.settings"
	trayMenuQuitID     = "tray.quit"
)

// trayWindow captures the subset of *mygo.Window operations needed by
// desktopTrayController so tray & close-to-tray behavior can be unit tested
// deterministically without a live OS window.
type trayWindow interface {
	IsVisible() bool
	IsMinimized() bool
	Show()
	Hide()
	Restore()
	Focus()
	Invalidate()
	Update(func())
}

// trayHandle captures the subset of *mygo.Tray operations needed by
// desktopTrayController.
type trayHandle interface {
	SetToolTip(string)
	SetMenu(*mygo.Menu)
	OnClick(func()) func()
	Destroy()
}

type desktopTrayOptions struct {
	Window       trayWindow
	OpenSettings func()
	FocusApp     func()
	QuitApp      func()
	LocaleMsgs   func() locales.Messages
	NewTray      func(mygo.TrayOptions) (trayHandle, error)
	IconPNG      []byte
	Logf         func(string, ...any)
}

// desktopTrayController manages the desktop system tray icon, dynamic context
// menu, close-window-to-tray interception, single-instance / Dock activation,
// and clean teardown on actual application quit.
type desktopTrayController struct {
	mu           sync.Mutex
	opts         desktopTrayOptions
	win          trayWindow
	tray         trayHandle
	active       bool
	destroyed    bool
	visible      bool
	minimized    bool
	menuSynced   bool
	menuForShown bool

	quitting atomic.Bool
}

func newDesktopTrayController(opts desktopTrayOptions) *desktopTrayController {
	if opts.LocaleMsgs == nil {
		opts.LocaleMsgs = func() locales.Messages {
			return locales.In(i18n.Locale())
		}
	}
	if opts.NewTray == nil {
		opts.NewTray = func(to mygo.TrayOptions) (trayHandle, error) {
			return mygo.NewTray(to)
		}
	}
	if opts.FocusApp == nil {
		opts.FocusApp = mygo.App.Focus
	}
	if opts.QuitApp == nil {
		opts.QuitApp = mygo.App.Quit
	}
	if len(opts.IconPNG) == 0 {
		opts.IconPNG = trayIconPNG
	}
	if opts.Logf == nil {
		opts.Logf = log.Printf
	}
	return &desktopTrayController{
		opts:    opts,
		win:     opts.Window,
		visible: true,
	}
}

// AttachWindow binds the main window once created inside mygo.App.WhenReady.
func (c *desktopTrayController) AttachWindow(win trayWindow) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.win = win
	c.visible = true
	c.minimized = false
	c.mu.Unlock()
}

// Init creates the native system tray icon and wires left-click restoration.
// When the platform cannot create a tray icon, Init logs a warning and leaves
// Active() == false so closing the window still exits normally instead of
// stranding the user without a way to restore or quit the app.
func (c *desktopTrayController) Init() error {
	if c == nil {
		return nil
	}
	msgs := c.opts.LocaleMsgs()
	shown := c.currentShownState()
	menu := c.buildMenu(msgs, shown)
	t, err := c.opts.NewTray(mygo.TrayOptions{
		ID:      trayIconID,
		Icon:    c.opts.IconPNG,
		ToolTip: msgs.TrayTooltip(),
		Menu:    menu,
	})
	if err != nil {
		if c.opts.Logf != nil {
			c.opts.Logf("skein: system tray unavailable (closing window will quit normally): %v", err)
		}
		return err
	}

	c.mu.Lock()
	if c.destroyed {
		c.mu.Unlock()
		t.Destroy()
		return nil
	}
	c.tray = t
	c.active = true
	c.menuSynced = true
	c.menuForShown = shown
	c.mu.Unlock()

	t.OnClick(c.ShowWindow)
	return nil
}

// Active reports whether a live system tray icon is currently installed.
func (c *desktopTrayController) Active() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	active := c.active
	c.mu.Unlock()
	return active
}

// IsQuitting reports whether an explicit application quit is in progress.
func (c *desktopTrayController) IsQuitting() bool {
	if c == nil {
		return false
	}
	return c.quitting.Load()
}

// MarkBeforeQuit should be called from mygo.App.OnBeforeQuit so subsequent
// window close events proceed cleanly instead of hiding to the tray.
func (c *desktopTrayController) MarkBeforeQuit() {
	if c == nil {
		return
	}
	c.quitting.Store(true)
}

// MarkQuitCanceled should be called from mygo.App.OnQuitCanceled to clear the
// quitting flag if a quit attempt was aborted.
func (c *desktopTrayController) MarkQuitCanceled() {
	if c == nil {
		return
	}
	c.quitting.Store(false)
}

// HandleClose intercepts window close requests when the tray icon is active
// and the application is not explicitly quitting: it prevents window
// destruction and hides the window to the tray, keeping the desktop UI alive.
// It returns true when close was intercepted and hidden.
func (c *desktopTrayController) HandleClose(e *mygo.CloseEvent) bool {
	if c == nil || !c.Active() || c.quitting.Load() {
		return false
	}
	if e != nil {
		e.PreventDefault()
	}
	c.HideWindow()
	return true
}

// ShowWindow restores (if minimized), shows, focuses, and invalidates the main
// window, bringing the desktop UI back to the foreground.
func (c *desktopTrayController) ShowWindow() {
	if c == nil {
		return
	}
	c.mu.Lock()
	win := c.win
	c.mu.Unlock()
	if win == nil {
		return
	}
	if win.IsMinimized() {
		win.Restore()
	}
	win.Show()
	if c.opts.FocusApp != nil {
		c.opts.FocusApp()
	}
	win.Focus()
	win.Invalidate()
	c.SetWindowState(true, false)
}

// HideWindow hides the main window while keeping the desktop UI running in the
// system tray.
func (c *desktopTrayController) HideWindow() {
	if c == nil {
		return
	}
	c.mu.Lock()
	win := c.win
	c.mu.Unlock()
	if win == nil {
		return
	}
	win.Hide()
	c.SetWindowState(false, false)
}

// ToggleWindow hides the window when it is currently visible and unminimized,
// otherwise restores and focuses it.
func (c *desktopTrayController) ToggleWindow() {
	if c == nil {
		return
	}
	c.mu.Lock()
	win := c.win
	fallbackShown := c.visible && !c.minimized
	c.mu.Unlock()

	shown := fallbackShown
	if win != nil {
		shown = win.IsVisible() && !win.IsMinimized()
	}
	if shown {
		c.HideWindow()
		return
	}
	c.ShowWindow()
}

// OpenSettings restores the main window and opens the Settings screen.
func (c *desktopTrayController) OpenSettings() {
	if c == nil {
		return
	}
	c.ShowWindow()
	if c.opts.OpenSettings == nil {
		return
	}
	c.mu.Lock()
	win := c.win
	c.mu.Unlock()
	if win != nil {
		win.Update(c.opts.OpenSettings)
		return
	}
	c.opts.OpenSettings()
}

// RequestQuit triggers a full desktop application exit (Tray -> Quit).
func (c *desktopTrayController) RequestQuit() {
	if c == nil || c.opts.QuitApp == nil {
		return
	}
	c.opts.QuitApp()
}

// SetWindowState updates tracked visibility/minimized state and refreshes the
// tray menu label whenever the effective shown state changes.
func (c *desktopTrayController) SetWindowState(visible, minimized bool) {
	if c == nil {
		return
	}
	shown := visible && !minimized
	c.mu.Lock()
	c.visible = visible
	c.minimized = minimized
	t := c.tray
	needRefresh := t != nil && (!c.menuSynced || c.menuForShown != shown)
	if needRefresh {
		c.menuSynced = true
		c.menuForShown = shown
	}
	c.mu.Unlock()

	if needRefresh {
		msgs := c.opts.LocaleMsgs()
		t.SetMenu(c.buildMenu(msgs, shown))
	}
}

// RefreshLocale updates the tray tooltip and rebuilds the tray context menu in
// the active display language.
func (c *desktopTrayController) RefreshLocale() {
	if c == nil {
		return
	}
	c.mu.Lock()
	t := c.tray
	shown := c.visible && !c.minimized
	if t != nil {
		c.menuSynced = true
		c.menuForShown = shown
	}
	c.mu.Unlock()
	if t == nil {
		return
	}
	msgs := c.opts.LocaleMsgs()
	t.SetToolTip(msgs.TrayTooltip())
	t.SetMenu(c.buildMenu(msgs, shown))
}

// Destroy idempotently removes the system tray icon on exit.
func (c *desktopTrayController) Destroy() {
	if c == nil {
		return
	}
	c.mu.Lock()
	t := c.tray
	c.tray = nil
	c.active = false
	c.destroyed = true
	c.mu.Unlock()
	if t != nil {
		t.Destroy()
	}
}

func (c *desktopTrayController) currentShownState() bool {
	c.mu.Lock()
	shown := c.visible && !c.minimized
	c.mu.Unlock()
	return shown
}

func (c *desktopTrayController) buildMenu(msgs locales.Messages, windowShown bool) *mygo.Menu {
	toggleLabel := msgs.TrayShowWindow()
	if windowShown {
		toggleLabel = msgs.TrayHideWindow()
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			ID:    trayMenuToggleID,
			Label: toggleLabel,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				c.ToggleWindow()
			},
		},
		{
			ID:    trayMenuSettingsID,
			Label: msgs.TrayOpenSettings(),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				c.OpenSettings()
			},
		},
		mygo.Separator(),
		{
			ID:    trayMenuQuitID,
			Label: msgs.TrayQuit(),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				c.RequestQuit()
			},
		},
	})
}

// shouldUseSingleInstanceLock enables single-instance forwarding for standard
// user launches so re-opening skein from the Start Menu / desktop shortcut
// brings back the window hidden in the system tray instead of spawning a
// duplicate process, while keeping isolated `-home` dev runs and `-autoclose-ms`
// smoke runs independent.
func shouldUseSingleInstanceLock(homeFlag string, autoCloseMs int) bool {
	return strings.TrimSpace(homeFlag) == "" && autoCloseMs <= 0
}
