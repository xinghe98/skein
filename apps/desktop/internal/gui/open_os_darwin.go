//go:build darwin

package gui

import (
	"os/exec"
	"path/filepath"
	"strings"
)

func openPathWithSystemAppOS(absPath string) error {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return nil
	}
	return exec.Command("open", clean).Start()
}

func revealPathInFileManagerOS(absPath string) error {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return nil
	}
	return exec.Command("open", "-R", clean).Start()
}
