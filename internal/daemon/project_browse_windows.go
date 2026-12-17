//go:build windows

package daemon

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	winDriveRemovable = 2
	winDriveFixed     = 3
	winDriveRAMDisk   = 6
)

var (
	browseKernel32         = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalDrives   = browseKernel32.NewProc("GetLogicalDrives")
	procGetDriveTypeW      = browseKernel32.NewProc("GetDriveTypeW")
	windowsSystemHiddenDir = map[string]bool{
		"$recycle.bin":              true,
		"system volume information": true,
		"$winreagent":               true,
		"recovery":                  true,
		"config.msi":                true,
	}
)

func platformProjectBrowseRoots() []protocol.ProjectBrowseRoot {
	mask, _, _ := procGetLogicalDrives.Call()
	if mask == 0 {
		return nil
	}
	roots := make([]protocol.ProjectBrowseRoot, 0, 8)
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		rootPath := letter + `:\`
		ptr, err := syscall.UTF16PtrFromString(rootPath)
		if err != nil {
			continue
		}
		driveType, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(ptr)))
		// Skip optical/network drives during root enumeration so listing never hangs on empty or offline media.
		if driveType != winDriveFixed && driveType != winDriveRAMDisk && driveType != winDriveRemovable {
			continue
		}
		roots = append(roots, protocol.ProjectBrowseRoot{
			Label: letter + ":",
			Path:  rootPath,
			Kind:  protocol.ProjectBrowseRootDrive,
		})
	}
	return roots
}

func isBrowseDirHidden(fullPath, name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if windowsSystemHiddenDir[strings.ToLower(name)] {
		return true
	}
	ptr, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}
