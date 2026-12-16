//go:build windows

package acp

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	winCredTypeGeneric = 1
	winErrorNotFound   = 1168
)

var (
	droidAdvapi32          = syscall.NewLazyDLL("advapi32.dll")
	droidProcCredReadW     = droidAdvapi32.NewProc("CredReadW")
	droidProcCredFree      = droidAdvapi32.NewProc("CredFree")
	droidWindowsKeyTargets = []string{
		"Factory CLI/auth-encryption-key",
		"Factory CLI",
	}
)

// winCredentialW mirrors Win32 CREDENTIALW from <wincred.h> (CGO-free).
type winCredentialW struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

// readDroidKeyringKey reads Factory CLI's 32-byte AES-256 auth encryption key
// strictly read-only from Windows Credential Manager without CGO.
func readDroidKeyringKey(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := droidProcCredReadW.Find(); err != nil {
		return nil, fmt.Errorf("%w: advapi32 CredReadW unavailable", errDroidKeyringUnavailable)
	}
	if err := droidProcCredFree.Find(); err != nil {
		return nil, fmt.Errorf("%w: advapi32 CredFree unavailable", errDroidKeyringUnavailable)
	}

	var firstErr error
	for _, target := range droidWindowsKeyTargets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, err := readWindowsGenericCredential(target)
		if err == nil {
			return key, nil
		}
		if errors.Is(err, errDroidKeyringNotFound) {
			continue
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, errDroidKeyringNotFound
}

func readWindowsGenericCredential(target string) ([]byte, error) {
	targetPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return nil, fmt.Errorf("encode Windows credential target: %w", err)
	}

	var cred *winCredentialW
	r1, _, callErr := droidProcCredReadW.Call(
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(winCredTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	if r1 == 0 {
		if errors.Is(callErr, syscall.Errno(winErrorNotFound)) {
			return nil, errDroidKeyringNotFound
		}
		return nil, fmt.Errorf("Windows Credential Manager read failed: %w", callErr)
	}
	if cred == nil {
		return nil, errDroidKeyringNotFound
	}
	defer func(p *winCredentialW) {
		_, _, _ = droidProcCredFree.Call(uintptr(unsafe.Pointer(p)))
	}(cred)

	if cred.CredentialBlob == nil || cred.CredentialBlobSize == 0 {
		return nil, errDroidKeyringNotFound
	}
	if cred.CredentialBlobSize > maxDroidKeyBlobBytes {
		return nil, errors.New("Droid keyring credential exceeds maximum expected size")
	}

	blob := unsafe.Slice(cred.CredentialBlob, int(cred.CredentialBlobSize))
	raw := make([]byte, len(blob))
	copy(raw, blob)
	defer clear(raw)

	return decodeDroidEncryptionKey(raw)
}
