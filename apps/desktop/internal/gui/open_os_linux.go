//go:build !windows && !darwin

package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func openPathWithSystemAppOS(absPath string) error {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return nil
	}
	return exec.Command("xdg-open", clean).Start()
}

func revealPathInFileManagerOS(absPath string) error {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return nil
	}
	target := clean
	if info, err := os.Stat(clean); err == nil && !info.IsDir() {
		target = filepath.Dir(clean)
	}
	return exec.Command("xdg-open", target).Start()
}
