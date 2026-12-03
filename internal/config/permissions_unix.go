//go:build !windows

package config

import (
	"fmt"
	"os"
)

func ensureSecureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

func enforceSecretFileMode(path string) error {
	return os.Chmod(path, 0o600)
}

func verifySecretFileMode(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("config: secret file %q is a directory", path)
	}
	if info.Size() == 0 {
		return fmt.Errorf("config: secret file %q is empty", path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("config: secret file %q has insecure permissions %#o (want 0600)", path, perm)
	}
	return nil
}
