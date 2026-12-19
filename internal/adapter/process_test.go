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

func TestPrependPathDir(t *testing.T) {
	t.Run("windows_prepend_and_case_insensitive_dedup", func(t *testing.T) {
		got := prependPathDirOS("windows", ';', `C:\Windows\System32;C:\Tools`, `C:\Program Files\Skein`)
		want := `C:\Program Files\Skein;C:\Windows\System32;C:\Tools`
		if got != want {
			t.Fatalf("prependPathDirOS(windows) = %q, want %q", got, want)
		}

		// Deduplicate case-insensitively and across trailing slash / quotes while promoting to front.
		gotDedup := prependPathDirOS("windows", ';', `C:\Windows\System32;"c:\program files\skein\";C:\Tools`, `C:\Program Files\Skein`)
		if gotDedup != want {
			t.Fatalf("prependPathDirOS(windows dedup) = %q, want %q", gotDedup, want)
		}

		// Idempotent when already first.
		if again := prependPathDirOS("windows", ';', want, `C:\Program Files\Skein`); again != want {
			t.Fatalf("prependPathDirOS(windows idempotent) = %q, want %q", again, want)
		}
	})

	t.Run("posix_prepend_and_dedup", func(t *testing.T) {
		got := prependPathDirOS("linux", ':', "/usr/bin:/bin", "/opt/skein/bin")
		want := "/opt/skein/bin:/usr/bin:/bin"
		if got != want {
			t.Fatalf("prependPathDirOS(linux) = %q, want %q", got, want)
		}

		gotDedup := prependPathDirOS("linux", ':', "/usr/bin:/opt/skein/bin/:/bin", "/opt/skein/bin")
		if gotDedup != want {
			t.Fatalf("prependPathDirOS(linux dedup) = %q, want %q", gotDedup, want)
		}

		// Case-sensitive on Linux: /Opt/skein/bin is distinct from /opt/skein/bin.
		gotCase := prependPathDirOS("linux", ':', "/Opt/skein/bin:/usr/bin", "/opt/skein/bin")
		if gotCase != "/opt/skein/bin:/Opt/skein/bin:/usr/bin" {
			t.Fatalf("prependPathDirOS(linux case-sensitive) = %q", gotCase)
		}
	})

	t.Run("empty_and_dot_dirs_noop", func(t *testing.T) {
		if got := PrependPathDir("foo", ""); got != "foo" {
			t.Fatalf("PrependPathDir empty dir = %q, want foo", got)
		}
		if got := PrependPathDir("foo", "."); got != "foo" {
			t.Fatalf("PrependPathDir dot dir = %q, want foo", got)
		}
		binDir := t.TempDir()
		if got := PrependPathDir("", binDir); got != filepath.Clean(binDir) {
			t.Fatalf("PrependPathDir empty currentPath = %q, want %q", got, filepath.Clean(binDir))
		}
	})
}

func TestBuildHeadlessEnvSkeindBinPathPropagation(t *testing.T) {
	t.Run("windows_preserves_Path_casing_and_deduplicates", func(t *testing.T) {
		binDir := `C:\Users\skein\bin`
		binPath := binDir + `\skeind.exe`
		env := buildHeadlessEnvFrom(
			"windows",
			';',
			[]string{`Path=C:\Windows\System32;c:\users\skein\bin\;C:\Tools`},
			nil,
			map[string]string{"SKEIND_BIN": binPath},
		)

		pathEntries := 0
		var pathKey, pathVal, skeindVal string
		for _, entry := range env {
			k, v, ok := strings.Cut(entry, "=")
			if !ok {
				continue
			}
			if strings.EqualFold(k, "PATH") {
				pathEntries++
				pathKey = k
				pathVal = v
			}
			if strings.EqualFold(k, "SKEIND_BIN") {
				skeindVal = v
			}
		}
		if skeindVal != binPath {
			t.Fatalf("SKEIND_BIN = %q, want %q", skeindVal, binPath)
		}
		if pathEntries != 1 {
			t.Fatalf("expected exactly 1 Path/PATH entry on Windows, got %d in %v", pathEntries, env)
		}
		if pathKey != "Path" {
			t.Fatalf("expected original Windows key casing 'Path', got %q", pathKey)
		}
		wantPath := `C:\Users\skein\bin;C:\Windows\System32;C:\Tools`
		if pathVal != wantPath {
			t.Fatalf("Path = %q, want %q", pathVal, wantPath)
		}
	})

	t.Run("posix_prepends_dir_to_PATH", func(t *testing.T) {
		env := buildHeadlessEnvFrom(
			"linux",
			':',
			[]string{"PATH=/usr/local/bin:/usr/bin"},
			nil,
			map[string]string{"SKEIND_BIN": "/opt/skein/bin/skeind"},
		)
		found := map[string]string{}
		for _, entry := range env {
			if k, v, ok := strings.Cut(entry, "="); ok {
				found[k] = v
			}
		}
		if found["SKEIND_BIN"] != "/opt/skein/bin/skeind" {
			t.Fatalf("SKEIND_BIN = %q, want /opt/skein/bin/skeind", found["SKEIND_BIN"])
		}
		if found["PATH"] != "/opt/skein/bin:/usr/local/bin:/usr/bin" {
			t.Fatalf("PATH = %q, want /opt/skein/bin:/usr/local/bin:/usr/bin", found["PATH"])
		}
	})

	t.Run("bare_binary_name_keeps_SKEIND_BIN_without_dot_in_PATH", func(t *testing.T) {
		env := buildHeadlessEnvFrom(
			"linux",
			':',
			[]string{"PATH=/usr/bin"},
			nil,
			map[string]string{"SKEIND_BIN": "skeind"},
		)
		found := map[string]string{}
		for _, entry := range env {
			if k, v, ok := strings.Cut(entry, "="); ok {
				found[k] = v
			}
		}
		if found["SKEIND_BIN"] != "skeind" {
			t.Fatalf("SKEIND_BIN = %q, want skeind", found["SKEIND_BIN"])
		}
		if found["PATH"] != "/usr/bin" {
			t.Fatalf("bare SKEIND_BIN must not prepend '.' to PATH; got %q", found["PATH"])
		}
	})

	t.Run("live_BuildHeadlessEnv_host_os", func(t *testing.T) {
		binDir := t.TempDir()
		binPath := filepath.Join(binDir, "skeind")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		env := BuildHeadlessEnv(nil, map[string]string{"SKEIND_BIN": binPath})

		var pathVal, skeindVal string
		pathCount := 0
		for _, entry := range env {
			k, v, ok := strings.Cut(entry, "=")
			if !ok {
				continue
			}
			if (runtime.GOOS == "windows" && strings.EqualFold(k, "PATH")) || k == "PATH" {
				pathCount++
				pathVal = v
			}
			if k == "SKEIND_BIN" {
				skeindVal = v
			}
		}
		if skeindVal != binPath {
			t.Fatalf("SKEIND_BIN = %q, want %q", skeindVal, binPath)
		}
		if pathCount != 1 {
			t.Fatalf("expected 1 PATH entry, got %d", pathCount)
		}
		parts := filepath.SplitList(pathVal)
		if len(parts) == 0 || filepath.Clean(parts[0]) != filepath.Clean(binDir) {
			t.Fatalf("expected first PATH entry to be %q, got %v", binDir, parts)
		}
	})
}

func TestBuildHeadlessEnvHostTerminalStrippingAndSkeinManaged(t *testing.T) {
	toMap := func(env []string) map[string]string {
		out := make(map[string]string, len(env))
		for _, entry := range env {
			if k, v, ok := strings.Cut(entry, "="); ok {
				out[k] = v
			}
		}
		return out
	}

	osCases := []struct {
		goos    string
		sep     rune
		pathKey string
		pathVal string
	}{
		{goos: "windows", sep: ';', pathKey: "Path", pathVal: `C:\Windows\System32;C:\Tools`},
		{goos: "linux", sep: ':', pathKey: "PATH", pathVal: "/usr/local/bin:/usr/bin"},
	}

	t.Run("strips_inherited_host_terminal_vars_and_keeps_unrelated", func(t *testing.T) {
		strippedKeys := []string{
			"HERDR_ENV",
			"HERDR_PANE_ID",
			"HERDR_WORKSPACE_ID",
			"HERDR_SOCKET_PATH",
			"HERDR_BIN_PATH",
			"HC_TERMINAL_ID",
			"TERN_PANE",
			"TERM_PROGRAM",
			"ORCA_PANE_KEY",
			"ORCA_AGENT_HOOK_PORT",
			"ORCA_AGENT_HOOK_TOKEN",
			"ORCA_PI_STATUS_OWNED",
			"Herdr_Env",
			"Orca_Pane_Key",
			"hc_terminal_id",
			"Tern_Pane",
			"term_program",
		}

		for _, tc := range osCases {
			t.Run(tc.goos, func(t *testing.T) {
				base := []string{
					"HOME=/home/skein",
					tc.pathKey + "=" + tc.pathVal,
					"OPENAI_API_KEY=sk-test-123",
					"TERM_COLOR=truecolor",
					"MY_ORCA_NOTE=keep-me",
					"SKEIN_MANAGED=0",
				}
				for _, k := range strippedKeys {
					base = append(base, k+"=inherited-val")
				}

				got := toMap(buildHeadlessEnvFrom(tc.goos, tc.sep, base, nil, nil))

				for k := range got {
					if isInheritedHostTerminalEnv(k) {
						t.Fatalf("[%s] expected inherited host terminal var %q to be stripped; env=%v", tc.goos, k, got)
					}
				}
				if got["SKEIN_MANAGED"] != "1" {
					t.Fatalf("[%s] expected SKEIN_MANAGED=1 by default, got %q", tc.goos, got["SKEIN_MANAGED"])
				}
				if got["NO_COLOR"] != "1" || got["TERM"] != "dumb" {
					t.Fatalf("[%s] expected NO_COLOR=1 and TERM=dumb, got NO_COLOR=%q TERM=%q", tc.goos, got["NO_COLOR"], got["TERM"])
				}
				if got["HOME"] != "/home/skein" {
					t.Fatalf("[%s] expected HOME preserved, got %q", tc.goos, got["HOME"])
				}
				if got[tc.pathKey] != tc.pathVal {
					t.Fatalf("[%s] expected %s=%q preserved, got %q", tc.goos, tc.pathKey, tc.pathVal, got[tc.pathKey])
				}
				if got["OPENAI_API_KEY"] != "sk-test-123" {
					t.Fatalf("[%s] expected OPENAI_API_KEY preserved, got %q", tc.goos, got["OPENAI_API_KEY"])
				}
				if got["TERM_COLOR"] != "truecolor" {
					t.Fatalf("[%s] expected non-TERM_PROGRAM var TERM_COLOR preserved, got %q", tc.goos, got["TERM_COLOR"])
				}
				if got["MY_ORCA_NOTE"] != "keep-me" {
					t.Fatalf("[%s] expected non-ORCA_-prefixed var MY_ORCA_NOTE preserved, got %q", tc.goos, got["MY_ORCA_NOTE"])
				}
			})
		}
	})

	t.Run("SKEIN_MANAGED_overridable_via_defaults_or_extra", func(t *testing.T) {
		for _, tc := range osCases {
			t.Run(tc.goos, func(t *testing.T) {
				gotDefault := toMap(buildHeadlessEnvFrom(
					tc.goos,
					tc.sep,
					nil,
					map[string]string{"SKEIN_MANAGED": "0"},
					nil,
				))
				if gotDefault["SKEIN_MANAGED"] != "0" {
					t.Fatalf("[%s] expected defaults to override SKEIN_MANAGED, got %q", tc.goos, gotDefault["SKEIN_MANAGED"])
				}

				gotExtra := toMap(buildHeadlessEnvFrom(
					tc.goos,
					tc.sep,
					nil,
					map[string]string{"SKEIN_MANAGED": "0"},
					map[string]string{"SKEIN_MANAGED": "custom"},
				))
				if gotExtra["SKEIN_MANAGED"] != "custom" {
					t.Fatalf("[%s] expected extra to override SKEIN_MANAGED, got %q", tc.goos, gotExtra["SKEIN_MANAGED"])
				}
			})
		}
	})

	t.Run("explicit_defaults_and_extra_for_stripped_keys_are_preserved", func(t *testing.T) {
		for _, tc := range osCases {
			t.Run(tc.goos, func(t *testing.T) {
				base := []string{
					"HERDR_ENV=from-base",
					"TERM_PROGRAM=from-base",
					"ORCA_PANE_KEY=from-base",
					"HC_TERMINAL_ID=from-base",
					"TERN_PANE=from-base",
				}
				defaults := map[string]string{
					"HERDR_ENV":    "from-default",
					"TERM_PROGRAM": "from-default",
				}
				extra := map[string]string{
					"TERM_PROGRAM":  "from-extra",
					"ORCA_PANE_KEY": "from-extra",
				}

				got := toMap(buildHeadlessEnvFrom(tc.goos, tc.sep, base, defaults, extra))
				if got["HERDR_ENV"] != "from-default" {
					t.Fatalf("[%s] expected explicit defaults HERDR_ENV preserved, got %q", tc.goos, got["HERDR_ENV"])
				}
				if got["TERM_PROGRAM"] != "from-extra" {
					t.Fatalf("[%s] expected explicit extra TERM_PROGRAM preserved, got %q", tc.goos, got["TERM_PROGRAM"])
				}
				if got["ORCA_PANE_KEY"] != "from-extra" {
					t.Fatalf("[%s] expected explicit extra ORCA_PANE_KEY preserved, got %q", tc.goos, got["ORCA_PANE_KEY"])
				}
				if _, exists := got["HC_TERMINAL_ID"]; exists {
					t.Fatalf("[%s] expected un-overridden HC_TERMINAL_ID to remain stripped", tc.goos)
				}
				if _, exists := got["TERN_PANE"]; exists {
					t.Fatalf("[%s] expected un-overridden TERN_PANE to remain stripped", tc.goos)
				}
			})
		}
	})

	t.Run("live_BuildHeadlessEnv_strips_host_and_sets_SKEIN_MANAGED", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "pane-live")
		t.Setenv("HC_TERMINAL_ID", "hc-live")
		t.Setenv("TERN_PANE", "tern-live")
		t.Setenv("TERM_PROGRAM", "WezTerm")
		t.Setenv("ORCA_PANE_KEY", "orca-live")
		t.Setenv("ORCA_AGENT_HOOK_PORT", "12345")

		got := toMap(BuildHeadlessEnv(nil, nil))
		for k := range got {
			if isInheritedHostTerminalEnv(k) {
				t.Fatalf("live BuildHeadlessEnv leaked host terminal var %q", k)
			}
		}
		if got["SKEIN_MANAGED"] != "1" {
			t.Fatalf("live BuildHeadlessEnv expected SKEIN_MANAGED=1, got %q", got["SKEIN_MANAGED"])
		}
	})
}
