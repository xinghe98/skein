//go:build darwin

package main

import _ "embed"

// dockIconPNG is the macOS Dock variant: the same illustration safely cropped
// into a ~824px continuous-curvature squircle on a transparent 1024 canvas,
// matching the Big Sur icon grid.
//
//go:embed resources/icon-macos.png
var dockIconPNG []byte

// macOS windows have no per-window icon; the Dock icon covers it.
const debugWindowIconSupported = false
