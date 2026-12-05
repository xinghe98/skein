package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
)

// appIconPNG embeds the canonical square application icon (the original
// illustration, never modified) so unpackaged debug runs (`scripts/dev-debug.sh`,
// `scripts/dev-debug.ps1`, `go run ./apps/desktop`, IDE debuggers) display the
// skein logo without needing a packaged bundle. It is also what mygo.json
// packages.
//
//go:embed resources/icon.png
var appIconPNG []byte

// windowIconPNG is a Lanczos pre-scaled 256x256 copy of the same
// illustration. Windows builds per-DPI small/large window icons from it,
// which stays crisp where downscaling the 1024px master in
// CreateIconFromResourceEx would alias.
//
//go:embed resources/icon-256.png
var windowIconPNG []byte

// applyDebugAppName sets the application name to "skein" for unpackaged debug
// executables (e.g. `go run`, `skein-auto`, debugger binaries) while keeping
// packaged bundle names (including `mygo dev`'s "skein Dev" isolation) intact.
func applyDebugAppName() {
	applyDebugAppNameWith(mygo.App.IsPackaged, mygo.App.SetName)
}

func applyDebugAppNameWith(isPackaged func() bool, setName func(string)) {
	if isPackaged != nil && isPackaged() {
		return
	}
	if setName != nil {
		setName("skein")
	}
}

// applyDebugDockIcon installs the platform Dock / taskbar icon when running
// outside a packaged bundle (`!mygo.App.IsPackaged()`): the squircle-safe crop
// (resources/icon-macos.png) on macOS, the original icon.png elsewhere.
// Packaged builds (`mygo build` / `mygo dev`) keep their bundle icon untouched.
func applyDebugDockIcon() {
	applyDebugDockIconWith(mygo.App.IsPackaged, dockIconPNG, mygo.App.Dock.SetIcon, log.Printf)
}

// applyDebugWindowIcon sets the pre-scaled 256px window icon (title bar and
// taskbar button) on Windows/Linux for unpackaged runs. macOS windows carry
// no icon of their own, so it is a no-op there.
func applyDebugWindowIcon(win *mygo.Window) {
	if win == nil || !debugWindowIconSupported {
		return
	}
	applyDebugWindowIconWith(mygo.App.IsPackaged, windowIconPNG, win.SetIcon, log.Printf)
}

func applyDebugWindowIconWith(
	isPackaged func() bool,
	iconPNG []byte,
	setIcon func([]byte) error,
	logf func(string, ...any),
) {
	if isPackaged != nil && isPackaged() {
		return
	}
	if len(iconPNG) == 0 || setIcon == nil {
		return
	}
	if err := setIcon(iconPNG); err != nil && logf != nil {
		logf("skein: failed to apply debug window icon: %v", err)
	}
}

func applyDebugDockIconWith(
	isPackaged func() bool,
	iconPNG []byte,
	setIcon func([]byte) error,
	logf func(string, ...any),
) {
	if isPackaged != nil && isPackaged() {
		return
	}
	if len(iconPNG) == 0 || setIcon == nil {
		return
	}
	if err := setIcon(iconPNG); err != nil && logf != nil {
		logf("skein: failed to apply debug dock icon: %v", err)
	}
}
