//go:build windows

package gui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func openPathWithSystemAppOS(absPath string) error {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return nil
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", clean)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func revealPathInFileManagerOS(absPath string) error {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return nil
	}
	safe := strings.ReplaceAll(clean, `"`, "")
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: fmt.Sprintf(`explorer.exe /select,"%s"`, safe),
	}
	return cmd.Start()
}
