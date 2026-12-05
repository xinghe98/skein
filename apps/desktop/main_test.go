package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigWatcherPathsIncludeLuaPlugins(t *testing.T) {
	watchedDirs := []string{
		"themes",
		"./themes",
		"/themes/",
		"plugins",
		"./plugins",
		"plugins/sub",
		"plugins/sub/nested",
		filepath.Join("plugins", "sub", "nested"),
	}
	if runtime.GOOS == "windows" {
		watchedDirs = append(watchedDirs, `plugins\sub\nested`)
	}
	for _, d := range watchedDirs {
		if !isWatchedConfigDir(d) {
			t.Errorf("expected directory %q to be watched", d)
		}
	}

	ignoredDirs := []string{
		".git",
		"worktrees",
		"logs",
		"plugins-backup",
		"themes2",
	}
	for _, d := range ignoredDirs {
		if isWatchedConfigDir(d) {
			t.Errorf("expected directory %q to be ignored", d)
		}
	}

	watchedFiles := []string{
		"config.toml",
		"./keymap.toml",
		"/hooks.toml",
		"init.lua",
		"./init.lua",
		"themes/nord.toml",
		"themes/everforest.TOML",
		filepath.Join("themes", "everforest.TOML"),
		"plugins/01_maps.lua",
		"plugins/sub/helper.lua",
		filepath.Join("plugins", "sub", "helper.lua"),
		"plugins/EXTRA.LUA",
	}
	if runtime.GOOS == "windows" {
		watchedFiles = append(watchedFiles,
			`themes\everforest.TOML`,
			`plugins\sub\helper.lua`,
		)
	}
	for _, f := range watchedFiles {
		if !isWatchedConfigRelPath(f) {
			t.Errorf("expected file %q to trigger config reload", f)
		}
	}

	ignoredFiles := []string{
		"daemon.json",
		"notes.lua",
		"plugins/README.md",
		"themes/README.md",
		"worktrees/init.lua",
		"plugins-old/foo.lua",
	}
	for _, f := range ignoredFiles {
		if isWatchedConfigRelPath(f) {
			t.Errorf("expected file %q to be ignored", f)
		}
	}
}

func TestEmbeddedAppIconPNG(t *testing.T) {
	if len(appIconPNG) == 0 {
		t.Fatal("expected embedded appIconPNG to be non-empty")
	}
	img, err := png.Decode(bytes.NewReader(appIconPNG))
	if err != nil {
		t.Fatalf("failed to decode embedded appIconPNG: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != bounds.Dy() {
		t.Fatalf("expected square app icon, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	if bounds.Dx() < 256 {
		t.Fatalf("expected app icon resolution >= 256x256, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestMyGoJSONDeclaresIcon(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatalf("failed to read mygo.json: %v", err)
	}
	var cfg struct {
		Icon string `json:"icon"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("failed to parse mygo.json: %v", err)
	}
	if cfg.Icon != "resources/icon.png" {
		t.Fatalf("expected mygo.json icon to be %q, got %q", "resources/icon.png", cfg.Icon)
	}
	onDisk, err := os.ReadFile(filepath.FromSlash(cfg.Icon))
	if err != nil {
		t.Fatalf("expected mygo.json icon path %q to exist: %v", cfg.Icon, err)
	}
	if !bytes.Equal(onDisk, appIconPNG) {
		t.Fatalf("embedded appIconPNG bytes differ from %q", cfg.Icon)
	}
}

func TestApplyDebugDockIcon(t *testing.T) {
	t.Run("unpackaged sets embedded icon", func(t *testing.T) {
		var calls int
		var got []byte
		var logs []string

		applyDebugDockIconWith(
			func() bool { return false },
			appIconPNG,
			func(data []byte) error {
				calls++
				got = data
				return nil
			},
			func(format string, args ...any) {
				logs = append(logs, fmt.Sprintf(format, args...))
			},
		)

		if calls != 1 {
			t.Fatalf("expected setIcon to be called once, got %d", calls)
		}
		if !bytes.Equal(got, appIconPNG) {
			t.Fatal("expected setIcon to receive embedded appIconPNG")
		}
		if len(logs) != 0 {
			t.Fatalf("expected no warning logs on success, got %v", logs)
		}
	})

	t.Run("packaged skips overriding bundled icon", func(t *testing.T) {
		var calls int
		applyDebugDockIconWith(
			func() bool { return true },
			appIconPNG,
			func([]byte) error {
				calls++
				return nil
			},
			func(string, ...any) {
				t.Fatal("unexpected log call when packaged")
			},
		)
		if calls != 0 {
			t.Fatalf("expected setIcon not to be called when packaged, got %d", calls)
		}
	})

	t.Run("setter error is logged without failing", func(t *testing.T) {
		var logs []string
		applyDebugDockIconWith(
			func() bool { return false },
			appIconPNG,
			func([]byte) error {
				return errors.New("boom")
			},
			func(format string, args ...any) {
				logs = append(logs, fmt.Sprintf(format, args...))
			},
		)
		if len(logs) != 1 || !strings.Contains(logs[0], "boom") {
			t.Fatalf("expected single warning containing error, got %v", logs)
		}
	})

	t.Run("empty icon payload is a safe no-op", func(t *testing.T) {
		var calls int
		applyDebugDockIconWith(
			func() bool { return false },
			nil,
			func([]byte) error {
				calls++
				return nil
			},
			nil,
		)
		if calls != 0 {
			t.Fatalf("expected setIcon not to be called for empty icon, got %d", calls)
		}
	})
}

func TestApplyDebugAppName(t *testing.T) {
	t.Run("unpackaged sets app name to skein", func(t *testing.T) {
		var got string
		applyDebugAppNameWith(
			func() bool { return false },
			func(name string) { got = name },
		)
		if got != "skein" {
			t.Fatalf("expected app name %q, got %q", "skein", got)
		}
	})

	t.Run("packaged preserves bundle name", func(t *testing.T) {
		var called bool
		applyDebugAppNameWith(
			func() bool { return true },
			func(string) { called = true },
		)
		if called {
			t.Fatal("expected packaged build not to override bundle app name")
		}
	})
}
