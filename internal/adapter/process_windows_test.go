//go:build windows

package adapter

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestConfigureSysProcAttrSuppressesConsoleWindow(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/c", "echo", "ok")
	configureSysProcAttr(cmd)

	if cmd.SysProcAttr == nil {
		t.Fatal("expected non-nil SysProcAttr")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("expected SysProcAttr.HideWindow == true")
	}
	wantFlags := uint32(windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW)
	if cmd.SysProcAttr.CreationFlags != wantFlags {
		t.Fatalf("CreationFlags = 0x%x, want 0x%x (CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW)", cmd.SysProcAttr.CreationFlags, wantFlags)
	}
}
