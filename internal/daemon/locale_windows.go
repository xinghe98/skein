//go:build windows

package daemon

import (
	"syscall"
	"unsafe"

	"github.com/xinghe98/skein/pkg/protocol"
)

var (
	modKernel32Locale          = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultLocaleFn = modKernel32Locale.NewProc("GetUserDefaultLocaleName")
)

func detectPlatformSystemLocale() string {
	// Respect explicit env overrides first (useful for CLI/tests).
	if envLoc := detectEnvLocale(); envLoc != "" {
		return envLoc
	}
	const localeNameMaxLength = 85
	var buf [localeNameMaxLength]uint16
	r1, _, _ := procGetUserDefaultLocaleFn.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if r1 == 0 {
		return ""
	}
	raw := syscall.UTF16ToString(buf[:])
	return protocol.NormalizeLocaleTag(raw)
}
