//go:build !windows

package adapter

import (
	"os/exec"
	"syscall"
)

type platformProcHandle struct{}

func configureSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func attachPlatformProc(_ *exec.Cmd) *platformProcHandle {
	return &platformProcHandle{}
}

func (h *platformProcHandle) softTerminate(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}

func (h *platformProcHandle) hardKill(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}

func (h *platformProcHandle) release() {}
