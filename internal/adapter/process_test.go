package adapter

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestResolveHarnessBinaryWindowsAllowlist(t *testing.T) {
	dir := t.TempDir()
	// Create extensionless POSIX shim, .ps1 shim, and .cmd shim side by side.
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codex.ps1"), []byte("Write-Host hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmdPath := filepath.Join(dir, "codex.cmd")
	if err := os.WriteFile(cmdPath, []byte("@echo off\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := resolveHarnessBinaryOS("windows", dir, "", "codex", nil)
	if err != nil {
		t.Fatalf("resolveHarnessBinaryOS failed: %v", err)
	}
	if got != cmdPath {
		t.Fatalf("expected %q, got %q", cmdPath, got)
	}

	// Passing a .ps1 override with a sibling .cmd resolves to the .cmd shim.
	gotOverride, err := resolveHarnessBinaryOS("windows", "", filepath.Join(dir, "codex.ps1"), "codex", nil)
	if err != nil {
		t.Fatalf("override .ps1 with sibling .cmd failed: %v", err)
	}
	if gotOverride != cmdPath {
		t.Fatalf("expected sibling %q, got %q", cmdPath, gotOverride)
	}

	// Passing a standalone .ps1 with no sibling .exe/.cmd fails cleanly.
	onlyPS1 := filepath.Join(dir, "standalone.ps1")
	if err := os.WriteFile(onlyPS1, []byte("exit 0"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveHarnessBinaryOS("windows", "", onlyPS1, "standalone", nil); err == nil {
		t.Fatal("expected error for standalone .ps1 override on Windows")
	}
}

func TestStderrRingWrapAround(t *testing.T) {
	r := NewStderrRing(16)
	_, _ = r.Write([]byte("0123456789"))
	_, _ = r.Write([]byte("abcdefghij"))
	tail := r.Tail(16)
	if tail != "456789abcdefghij" {
		t.Fatalf("unexpected ring tail %q", tail)
	}
}

func TestManagedProcessLifecycle(t *testing.T) {
	var bin string
	var args []string
	if runtime.GOOS == "windows" {
		bin = "cmd.exe"
		args = []string{"/c", "echo ready && echo warn 1>&2"}
	} else {
		bin = "sh"
		args = []string{"-c", "echo ready; echo warn >&2"}
	}
	proc, err := StartProcess(ProcessSpec{
		Binary: bin,
		Args:   args,
	})
	if err != nil {
		t.Fatalf("StartProcess: %v", err)
	}
	out, err := io.ReadAll(proc.Stdout())
	if err != nil {
		t.Fatalf("ReadAll stdout: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = proc.Close(ctx)

	if !strings.Contains(string(out), "ready") {
		t.Fatalf("expected stdout 'ready', got %q", string(out))
	}
	if !strings.Contains(proc.StderrTail(1024), "warn") {
		t.Fatalf("expected stderr 'warn', got %q", proc.StderrTail(1024))
	}
}
