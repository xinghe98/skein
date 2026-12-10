//go:build !windows

package gui

import "github.com/egoist/mygo"

// syncNativeWindowChrome syncs OS window button appearance on non-Windows platforms.
func syncNativeWindowChrome(win *mygo.Window, spec ThemeSpec, _ bool) {
	syncWindowButtonsTheme(win, spec.Dark)
}
