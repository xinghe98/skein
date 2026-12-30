//go:build !windows

package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

const (
	unixTerminateGraceTimeout = 2 * time.Second
	unixTerminatePollInterval = 50 * time.Millisecond
)

func terminateLocalDaemonProcess(ctx context.Context, pid int) error {
	if pid <= 0 {
		return fmt.Errorf("updater: invalid daemon pid %d", pid)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return fmt.Errorf("updater: send SIGTERM to pid %d: %w", pid, err)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	deadline := time.NewTimer(unixTerminateGraceTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(unixTerminatePollInterval)
	defer ticker.Stop()

	for {
		if !isUnixProcessAlive(pid) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			if !isUnixProcessAlive(pid) {
				return nil
			}
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				return fmt.Errorf("updater: send SIGKILL to pid %d: %w", pid, err)
			}
			for i := 0; i < 10; i++ {
				if !isUnixProcessAlive(pid) {
					return nil
				}
				time.Sleep(25 * time.Millisecond)
			}
			return nil
		case <-ticker.C:
		}
	}
}

func isUnixProcessAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return !errors.Is(err, syscall.ESRCH)
}

// ensureOwnerWritableBundleDir heals read-only macOS .app bundle directories
// (e.g. 0555 directories copied from historical DMG builds created with mkisofs -r)
// strictly when the directory is already owned by the current effective UID.
// It never attempts privilege escalation and never modifies root-owned or other-user directories.
func ensureOwnerWritableBundleDir(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return false
	}
	perm := info.Mode().Perm()
	if perm&0o200 != 0 {
		return false
	}
	if err := os.Chmod(dir, perm|0o200); err != nil {
		return false
	}
	return true
}
