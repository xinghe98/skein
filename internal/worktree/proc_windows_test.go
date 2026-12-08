//go:build windows

package worktree

import (
	"os/exec"
	"testing"
)

func TestConfigureGitCmdSuppressesConsoleWindow(t *testing.T) {
	cmd := exec.Command("git", "--version")
	configureGitCmd(cmd)

	if cmd.SysProcAttr == nil {
		t.Fatal("expected non-nil SysProcAttr")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("expected SysProcAttr.HideWindow == true")
	}
	if cmd.SysProcAttr.CreationFlags&winCreateNoWindow == 0 {
		t.Fatalf("expected CREATE_NO_WINDOW (0x%x) in CreationFlags, got 0x%x", winCreateNoWindow, cmd.SysProcAttr.CreationFlags)
	}
}
