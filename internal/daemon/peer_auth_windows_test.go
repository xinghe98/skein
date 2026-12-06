//go:build windows

package daemon_test

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/xinghe98/skein/internal/daemon"
)

func TestPeerCredFileWindowsOwnerOnlyProtectedDACL(t *testing.T) {
	home := t.TempDir()
	mgr := daemon.NewPeerAuthManager(home, func() (string, string) {
		return "127.0.0.1:41234", "ws://127.0.0.1:41234/ws"
	})

	_, credPath, err := mgr.IssueForSession("sess-win-acl", "proj-win-acl")
	if err != nil {
		t.Fatalf("IssueForSession failed: %v", err)
	}

	sd, err := windows.GetNamedSecurityInfo(
		credPath,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		t.Fatalf("GetNamedSecurityInfo failed: %v", err)
	}

	ctrl, _, err := sd.Control()
	if err != nil {
		t.Fatalf("SecurityDescriptor.Control failed: %v", err)
	}
	if ctrl&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("expected SE_DACL_PROTECTED bit set on %q, got control=0x%x", credPath, ctrl)
	}

	dacl, defaulted, err := sd.DACL()
	if err != nil {
		t.Fatalf("SecurityDescriptor.DACL failed: %v", err)
	}
	if dacl == nil || defaulted {
		t.Fatalf("expected explicit non-default DACL on %q (dacl=%v defaulted=%v)", credPath, dacl, defaulted)
	}

	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("GetTokenUser failed: %v", err)
	}
	wantSID := tokenUser.User.Sid

	if dacl.AceCount != 1 {
		t.Fatalf("expected exactly 1 owner ACE in protected DACL, got AceCount=%d", dacl.AceCount)
	}

	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatalf("GetAce(0) failed: %v", err)
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
		t.Fatalf("expected ACCESS_ALLOWED_ACE_TYPE, got %d", ace.Header.AceType)
	}
	aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
	if !windows.EqualSid(aceSID, wantSID) {
		t.Fatalf("expected ACE SID %s to match current user SID %s", aceSID.String(), wantSID.String())
	}

	// Ensure the owner can still read and RevokeSession can cleanly delete the hardened file.
	if raw, err := os.ReadFile(credPath); err != nil || len(raw) == 0 {
		t.Fatalf("owner read of hardened peer cred file failed: len=%d err=%v", len(raw), err)
	}
	mgr.RevokeSession("sess-win-acl")
	if _, err := os.Stat(credPath); !os.IsNotExist(err) {
		t.Fatalf("expected RevokeSession to remove hardened cred file, stat err=%v", err)
	}
}
