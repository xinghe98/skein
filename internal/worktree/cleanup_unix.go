//go:build !windows

package worktree

import (
	"errors"
	"os"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

func isSharingViolationErr(err error) bool {
	if err == nil {
		return false
	}
	return isWindowsLockStderr(err.Error())
}

func isWindowsLockStderr(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "text file busy") ||
		strings.Contains(lower, "resource busy") ||
		strings.Contains(lower, "device or resource busy")
}

func removeResidualDir(worktreePath string) error {
	if _, statErr := os.Lstat(worktreePath); errors.Is(statErr, os.ErrNotExist) {
		return nil
	}
	if err := os.RemoveAll(worktreePath); err != nil {
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "failed to remove residual worktree directory", map[string]any{
			"locked_path": worktreePath,
			"reason":      err.Error(),
		})
	}
	return nil
}
