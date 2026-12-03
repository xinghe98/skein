//go:build windows

package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/xinghe98/skein/pkg/protocol"
	"golang.org/x/sys/windows"
)

func toExtendedWindowsPath(p string) string {
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		abs = filepath.Clean(p)
	}
	if strings.HasPrefix(abs, `\\?\`) {
		return abs
	}
	if strings.HasPrefix(abs, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(abs, `\\`)
	}
	return `\\?\` + abs
}

func isSharingViolationErr(err error) bool {
	if err == nil {
		return false
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == windows.ERROR_SHARING_VIOLATION || errno == windows.ERROR_LOCK_VIOLATION
	}
	var winErrno windows.Errno
	if errors.As(err, &winErrno) {
		return winErrno == windows.ERROR_SHARING_VIOLATION || winErrno == windows.ERROR_LOCK_VIOLATION
	}
	return isWindowsLockStderr(err.Error())
}

func isWindowsLockStderr(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "being used by another process") ||
		strings.Contains(lower, "sharing violation") ||
		strings.Contains(lower, "lock violation") ||
		strings.Contains(lower, "permission denied")
}

func removeResidualDir(worktreePath string) error {
	if _, statErr := os.Lstat(worktreePath); errors.Is(statErr, os.ErrNotExist) {
		return nil
	}

	err := os.RemoveAll(worktreePath)
	if err == nil {
		return nil
	}
	if isSharingViolationErr(err) {
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "worktree directory is locked by another process", map[string]any{
			"locked_path": worktreePath,
			"reason":      err.Error(),
		})
	}

	// Retry with Windows extended-length path prefix to bypass MAX_PATH (260).
	extPath := toExtendedWindowsPath(worktreePath)
	extErr := os.RemoveAll(extPath)
	if extErr == nil {
		return nil
	}
	if isSharingViolationErr(extErr) {
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "worktree directory is locked by another process", map[string]any{
			"locked_path": worktreePath,
			"reason":      extErr.Error(),
		})
	}
	return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "failed to remove residual worktree directory", map[string]any{
		"locked_path": worktreePath,
		"reason":      extErr.Error(),
	})
}
