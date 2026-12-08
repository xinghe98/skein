//go:build windows

package client

import (
	"os/exec"
	"testing"
)

func TestConfigureDetachedProcessSuppressesConsoleWindow(t *testing.T) {
	cmd := exec.Command("skeind.exe")
	configureDetachedProcess(cmd)

	if cmd.SysProcAttr == nil {
		t.Fatal("expected non-nil SysProcAttr")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("expected SysProcAttr.HideWindow == true")
	}
	wantFlags := uint32(winCreateNoWindow | winCreateNewProcessGroup)
	if cmd.SysProcAttr.CreationFlags != wantFlags {
		t.Fatalf("CreationFlags = 0x%x, want 0x%x (CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP)", cmd.SysProcAttr.CreationFlags, wantFlags)
	}
}
