package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
)

// appIconPNG embeds the canonical square application icon so unpackaged debug
// runs (`scripts/dev-debug.sh`, `scripts/dev-debug.ps1`, `go run ./apps/desktop`,
// IDE debuggers) display the skein logo in the macOS Dock, Windows taskbar and
// title bar, and Linux default window icon without needing a packaged bundle.
//
//go:embed resources/icon.png
var appIconPNG []byte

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

// applyDebugDockIcon installs the embedded PNG as the Dock / taskbar / default
// window icon when running outside a packaged bundle (`!mygo.App.IsPackaged()`).
// Packaged builds (`mygo build` / `mygo dev`) keep their bundle icon untouched.
func applyDebugDockIcon() {
	applyDebugDockIconWith(mygo.App.IsPackaged, appIconPNG, mygo.App.Dock.SetIcon, log.Printf)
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
