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

func TestBuildHeadlessEnvSkipsEmptyAndMalformedKeys(t *testing.T) {
	env := BuildHeadlessEnv(
		map[string]string{
			"":              "bad-default",
			"   ":           "blank-default",
			"BAD=DEFAULT":   "bad-eq",
			"BAD\x00KEY":    "bad-nul",
			"SKEIN_DEFAULT": "from-default",
			"SKEIN_SHARED":  "default-val",
		},
		map[string]string{
			"":                     "bad-extra",
			"\t":                   "blank-extra",
			"BAD=EXTRA":            "bad-eq-extra",
			"SKEIN_SHARED":         "extra-val",
			"SKEIN_PEER_CRED_FILE": "/tmp/peer-cred.json",
		},
	)

	found := make(map[string]string, len(env))
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("env entry missing '=': %q", entry)
		}
		if strings.TrimSpace(k) == "" {
			t.Fatalf("BuildHeadlessEnv emitted empty/blank key entry: %q", entry)
		}
		if strings.ContainsAny(k, "=\x00") {
			t.Fatalf("BuildHeadlessEnv emitted malformed key: %q", entry)
		}
		found[k] = v
	}

	if found["NO_COLOR"] != "1" || found["TERM"] != "dumb" {
		t.Fatalf("expected deterministic NO_COLOR=1 and TERM=dumb, got NO_COLOR=%q TERM=%q", found["NO_COLOR"], found["TERM"])
	}
	if found["SKEIN_DEFAULT"] != "from-default" {
		t.Fatalf("expected SKEIN_DEFAULT=from-default, got %q", found["SKEIN_DEFAULT"])
	}
	if found["SKEIN_SHARED"] != "extra-val" {
		t.Fatalf("expected extra to override default for SKEIN_SHARED, got %q", found["SKEIN_SHARED"])
	}
	if found["SKEIN_PEER_CRED_FILE"] != "/tmp/peer-cred.json" {
		t.Fatalf("expected SKEIN_PEER_CRED_FILE propagated, got %q", found["SKEIN_PEER_CRED_FILE"])
	}
}
