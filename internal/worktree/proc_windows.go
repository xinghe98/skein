//go:build windows

package worktree

import (
	"os/exec"
	"syscall"
)

const winCreateNoWindow = 0x08000000

func configureGitCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: winCreateNoWindow,
		HideWindow:    true,
	}
}
