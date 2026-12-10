//go:build windows

package gui

import (
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	dwmapiDLL                = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttr     = dwmapiDLL.NewProc("DwmSetWindowAttribute")
)

const (
	dwmwaUseImmersiveDarkMode uint32 = 20
	dwmwaBorderColor          uint32 = 34
)

// syncNativeWindowChrome keeps Windows native caption buttons, DWM dark/light
// frame polarity, and Windows 11's 1px DWM window border color harmonized with
// the active Skein theme and focus state. On Windows 10 (where attribute 34 is
// unsupported), the border call is a safe no-op.
func syncNativeWindowChrome(win *mygo.Window, spec ThemeSpec, focused bool) {
	if win == nil {
		return
	}
	syncWindowButtonsTheme(win, spec.Dark)

	hwnd := win.NativeHandle()
	if hwnd == 0 || procDwmSetWindowAttr.Find() != nil {
		return
	}

	var darkVal uint32
	if spec.Dark {
		darkVal = 1
	}
	_, _, _ = procDwmSetWindowAttr.Call(
		hwnd,
		uintptr(dwmwaUseImmersiveDarkMode),
		uintptr(unsafe.Pointer(&darkVal)),
		unsafe.Sizeof(darkVal),
	)

	borderRef := colorToWin32COLORREF(windowsWindowBorderColor(spec, focused))
	_, _, _ = procDwmSetWindowAttr.Call(
		hwnd,
		uintptr(dwmwaBorderColor),
		uintptr(unsafe.Pointer(&borderRef)),
		unsafe.Sizeof(borderRef),
	)
}
