//go:build !darwin

package main

// dockIconPNG is the taskbar / default application icon on Windows and Linux:
// the full-bleed rounded squircle icon.
var dockIconPNG = appIconPNG

// Windows and Linux windows carry their own title bar / taskbar icon.
const debugWindowIconSupported = true
