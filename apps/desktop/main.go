// Command skein is the cross-platform 120fps native desktop UI for skein,
// built exclusively on MyGo Native UI (Direct3D 11 / Metal / OpenGL, CGO_ENABLED=0,
// zero Electron, zero WebView).
package main

import (
	"context"
	"flag"
	"log"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/apps/desktop/internal/updater"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
)

func main() {
	var (
		autoCloseMs = flag.Int("autoclose-ms", 0, "automatically close window after N ms (for smoke/frame-stats runs)")
		initLocale  = flag.String("locale", "", "initial locale override (en-US or zh-CN)")
		homeFlag    = flag.String("home", "", "override skein config/state directory (defaults to $SKEIN_HOME or ~/.skein)")
	)
	flag.Parse()

	// Best-effort cleanup of renamed .old-* binaries left over after a Windows self-update restart.
	if installTarget, err := updater.ResolveInstallTarget(); err == nil {
		updater.CleanupOldBinaries(installTarget)
	}

	cfgMgr, _, cfgInitErr := config.NewManager(strings.TrimSpace(*homeFlag))
	var homeDir string
	if cfgMgr != nil {
		homeDir = cfgMgr.Current().HomeDir
	} else if cfgInitErr != nil {
		log.Printf("skein: config initialization warning (continuing with safe defaults): %v", cfgInitErr)
		if resolved, err := config.ResolveHomeDir(); err == nil {
			homeDir = resolved
		}
	}

	pool := client.NewPool(client.PoolOptions{
		HomeDir:        homeDir,
		AutoSpawnLocal: true,
	})

	app := gui.New(gui.Options{
		InitialLocale:    *initLocale,
		Pool:             pool,
		ConfigMgr:        cfgMgr,
		HomeDir:          homeDir,
		AutoConnectLocal: true,
	})

	applyDebugAppName()

	if shouldUseSingleInstanceLock(*homeFlag, *autoCloseMs) {
		if !mygo.App.RequestSingleInstanceLock() {
			return
		}
	}

	if err := gui.EnsureBuiltinFontsRegistered(); err != nil {
		log.Printf("skein: builtin UI font registration warning: %v", err)
	}

	trayCtrl := newDesktopTrayController(desktopTrayOptions{
		OpenSettings: app.OpenSettings,
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		trayCtrl.MarkBeforeQuit()
	})
	mygo.App.OnQuitCanceled(func() {
		trayCtrl.MarkQuitCanceled()
	})
	mygo.App.OnQuit(func() {
		trayCtrl.Destroy()
	})
	mygo.App.OnActivate(func(bool) {
		trayCtrl.ShowWindow()
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		trayCtrl.ShowWindow()
	})

	mygo.App.WhenReady(func() {
		applyDebugDockIcon()
		if *initLocale != "" {
			mygo.App.SetLocale(*initLocale)
		}
		winOpts := mygo.WindowOptions{
			Title:          locales.AppTitle(),
			Width:          1380,
			Height:         860,
			MinWidth:       920,
			MinHeight:      580,
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: 44,
			Content:        ui.View(app.View),
		}
		if runtime.GOOS == "darwin" {
			winOpts.TrafficLightPosition = &mygo.Point{X: 16, Y: 16}
		}
		win := mygo.NewWindow(winOpts)
		applyDebugWindowIcon(win)
		app.BindWindow(win)
		trayCtrl.AttachWindow(win)
		_ = trayCtrl.Init()

		win.OnClose(func(e *mygo.CloseEvent) {
			trayCtrl.HandleClose(e)
		})
		win.OnShow(func() {
			trayCtrl.SetWindowState(true, win.IsMinimized())
		})
		win.OnHide(func() {
			trayCtrl.SetWindowState(false, false)
		})
		win.OnMinimize(func() {
			trayCtrl.SetWindowState(true, true)
		})
		win.OnRestore(func() {
			trayCtrl.SetWindowState(true, false)
		})

		mygo.App.OnLocaleChanged(func(string) {
			win.SetTitle(locales.AppTitle())
			trayCtrl.RefreshLocale()
		})

		watchCtx, cancelWatch := context.WithCancel(context.Background())
		if homeDir != "" {
			startConfigWatcher(watchCtx, homeDir, win, app)
		}

		win.OnClosed(func() {
			trayCtrl.Destroy()
			cancelWatch()
			app.Close()
			_ = pool.Close()
		})

		if *autoCloseMs > 0 {
			go func() {
				time.Sleep(time.Duration(*autoCloseMs) * time.Millisecond)
				mygo.App.Quit()
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func startConfigWatcher(ctx context.Context, homeDir string, win *mygo.Window, app *gui.App) {
	watcher, err := mygo.WatchFiles(ctx, homeDir, mygo.FileWatchOptions{
		Recursive: true,
		Debounce:  80 * time.Millisecond,
		Ignore: func(relPath string, isDir bool) bool {
			clean := strings.TrimPrefix(filepath.ToSlash(relPath), "./")
			if clean == "." || clean == "" {
				return false
			}
			if isDir {
				return !isWatchedConfigDir(clean)
			}
			return !isWatchedConfigRelPath(clean)
		},
	})
	if err != nil {
		log.Printf("skein: config watcher unavailable for %s: %v", homeDir, err)
		return
	}

	go func() {
		defer watcher.Close()
		for {
			events, nextErr := watcher.Next(ctx)
			if nextErr != nil {
				return
			}
			shouldReload := false
			for _, ev := range events {
				if isWatchedConfigRelPath(filepath.ToSlash(ev.Path)) {
					shouldReload = true
					break
				}
			}
			if !shouldReload {
				continue
			}
			win.Update(func() {
				app.ReloadConfigs()
			})
			win.Invalidate()
		}
	}()
}

func isWatchedConfigDir(rel string) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	rel = strings.Trim(rel, "/")
	return rel == "themes" || rel == "plugins" || strings.HasPrefix(rel, "plugins/")
}

func isWatchedConfigRelPath(rel string) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	rel = strings.TrimPrefix(rel, "/")
	switch rel {
	case "config.toml", "keymap.toml", "hooks.toml", "init.lua":
		return true
	}
	lower := strings.ToLower(rel)
	if strings.HasPrefix(rel, "themes/") && strings.HasSuffix(lower, ".toml") {
		return true
	}
	return strings.HasPrefix(rel, "plugins/") && strings.HasSuffix(lower, ".lua")
}
