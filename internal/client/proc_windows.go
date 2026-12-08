//go:build windows

package client

import (
	"os/exec"
	"syscall"
)

const (
	winCreateNoWindow        = 0x08000000
	winCreateNewProcessGroup = 0x00000200
)

func configureDetachedProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: winCreateNoWindow | winCreateNewProcessGroup,
		HideWindow:    true,
	}
}
