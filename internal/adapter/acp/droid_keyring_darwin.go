//go:build darwin

package acp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

// readDroidKeyringKey reads Factory CLI's 32-byte AES-256 auth encryption key
// strictly read-only from macOS Keychain via /usr/bin/security without CGO.
func readDroidKeyringKey(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	runCtx, cancel := context.WithTimeout(ctx, droidKeyringTimeout)
	defer cancel()

	cmd := exec.CommandContext(
		runCtx,
		"/usr/bin/security",
		"find-generic-password",
		"-s", "Factory CLI",
		"-a", "auth-encryption-key",
		"-w",
	)

	stdout := newBoundedSecretBuffer(maxDroidKeyBlobBytes)
	defer stdout.Clear()
	cmd.Stdout = stdout
	cmd.Stderr = io.Discard

	err := cmd.Run()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%w: /usr/bin/security not found", errDroidKeyringUnavailable)
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		if errors.Is(runCtx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 44 {
			return nil, errDroidKeyringNotFound
		}
		return nil, fmt.Errorf("macOS Keychain lookup failed: %w", err)
	}

	if stdout.Exceeded() {
		return nil, errors.New("Droid keyring credential exceeds maximum expected size")
	}
	raw := stdout.Bytes()
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errDroidKeyringNotFound
	}
	return decodeDroidEncryptionKey(raw)
}
