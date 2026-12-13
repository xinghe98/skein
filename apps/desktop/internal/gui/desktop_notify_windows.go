//go:build windows

package gui

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

const winToastPowerShellScript = `$ErrorActionPreference = 'SilentlyContinue'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$t = [System.Security.SecurityElement]::Escape([string]$env:SKEIN_NOTIFY_TITLE)
$b = [System.Security.SecurityElement]::Escape([string]$env:SKEIN_NOTIFY_BODY)
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml("<toast><visual><binding template='ToastGeneric'><text>$t</text><text>$b</text></binding></visual></toast>")
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
$appId = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show($toast)`

var (
	winNotifyOnce sync.Once
	winNotifyBin  string

	// Bounded semaphore prevents notification bursts from piling up PowerShell
	// subprocesses or blocking the UI thread.
	winNotifySem = make(chan struct{}, 2)
)

func resolveWindowsPowerShell() string {
	winNotifyOnce.Do(func() {
		if bin, err := exec.LookPath("powershell.exe"); err == nil && bin != "" {
			winNotifyBin = bin
		}
	})
	return winNotifyBin
}

// dispatchPlatformNotification delivers a non-blocking Windows Toast notification
// via Windows PowerShell WinRT ToastNotificationManager, passing title and body
// strictly through environment variables and XML-escaping them in PowerShell so
// untrusted text can never inject script or markup.
func dispatchPlatformNotification(n DesktopNotification) {
	bin := resolveWindowsPowerShell()
	if bin == "" {
		return
	}
	select {
	case winNotifySem <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-winNotifySem }()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		cmd := exec.CommandContext(
			ctx,
			bin,
			"-NoProfile",
			"-NonInteractive",
			"-WindowStyle", "Hidden",
			"-Command", winToastPowerShellScript,
		)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Env = append(
			os.Environ(),
			"SKEIN_NOTIFY_TITLE="+n.Title,
			"SKEIN_NOTIFY_BODY="+n.Body,
		)
		_ = cmd.Run()
	}()
}
