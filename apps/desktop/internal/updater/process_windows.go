//go:build windows

package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

const windowsTerminateSettleDelay = 150 * time.Millisecond

func terminateLocalDaemonProcess(ctx context.Context, pid int) error {
	if pid <= 0 {
		return fmt.Errorf("updater: invalid daemon pid %d", pid)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return fmt.Errorf("updater: find daemon process %d: %w", pid, err)
	}
	defer func() { _ = proc.Release() }()

	if err := proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("updater: kill daemon process %d: %w", pid, err)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	timer := time.NewTimer(windowsTerminateSettleDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	return nil
}

func ensureOwnerWritableBundleDir(dir string) bool {
	return false
}
