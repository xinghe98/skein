//go:build !windows

package gui

import (
	"context"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

const macOSNotifyScript = `on run argv
	if (count of argv) >= 2 then
		display notification (item 2 of argv) with title (item 1 of argv)
	else if (count of argv) = 1 then
		display notification "" with title (item 1 of argv)
	end if
end run`

var (
	otherNotifyOnce sync.Once
	otherNotifyBin  string

	// Bounded semaphore prevents notification bursts from piling up background
	// subprocesses or blocking the UI thread.
	otherNotifySem = make(chan struct{}, 2)
)

func resolvePlatformNotifierBin() string {
	otherNotifyOnce.Do(func() {
		candidate := "notify-send"
		if runtime.GOOS == "darwin" {
			candidate = "osascript"
		}
		if bin, err := exec.LookPath(candidate); err == nil && bin != "" {
			otherNotifyBin = bin
		}
	})
	return otherNotifyBin
}

// dispatchPlatformNotification delivers a non-blocking OS notification on macOS
// (via osascript argv without string interpolation) or Linux/BSD (via notify-send
// with "--" option termination), silently no-oping if the system tool is absent.
func dispatchPlatformNotification(n DesktopNotification) {
	bin := resolvePlatformNotifierBin()
	if bin == "" {
		return
	}
	select {
	case otherNotifySem <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-otherNotifySem }()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		var cmd *exec.Cmd
		if runtime.GOOS == "darwin" {
			cmd = exec.CommandContext(ctx, bin, "-e", macOSNotifyScript, "--", n.Title, n.Body)
		} else {
			cmd = exec.CommandContext(ctx, bin, "--app-name=Skein", "--", n.Title, n.Body)
		}
		_ = cmd.Run()
	}()
}
