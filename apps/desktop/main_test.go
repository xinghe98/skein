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

func TestDerivedDebugIconsDecodeAndKeepOriginal(t *testing.T) {
	// icon.png: full-bleed 1024x1024 rounded squircle (transparent corners, opaque edges & center).
	img1024, err := png.Decode(bytes.NewReader(appIconPNG))
	if err != nil {
		t.Fatalf("decode embedded appIconPNG: %v", err)
	}
	if b := img1024.Bounds(); b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("expected 1024x1024 app icon, got %dx%d", b.Dx(), b.Dy())
	}
	if _, _, _, a := img1024.At(4, 4).RGBA(); a != 0 {
		t.Fatalf("expected transparent rounded corner on app icon, alpha=%d", a)
	}
	if _, _, _, a := img1024.At(512, 4).RGBA(); a != 0xffff {
		t.Fatalf("expected full-bleed opaque top edge on app icon, alpha=%d", a)
	}
	if _, _, _, a := img1024.At(512, 512).RGBA(); a != 0xffff {
		t.Fatalf("expected opaque app icon center, alpha=%d", a)
	}

	// icon-256: pre-scaled 256x256 rounded window icon.
	img256, err := png.Decode(bytes.NewReader(windowIconPNG))
	if err != nil {
		t.Fatalf("decode embedded windowIconPNG: %v", err)
	}
	if b := img256.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("expected 256x256 window icon, got %dx%d", b.Dx(), b.Dy())
	}
	if _, _, _, a := img256.At(1, 1).RGBA(); a != 0 {
		t.Fatalf("expected transparent rounded corner on 256px window icon, alpha=%d", a)
	}
	if _, _, _, a := img256.At(128, 128).RGBA(); a != 0xffff {
		t.Fatalf("expected opaque 256px window icon center, alpha=%d", a)
	}

	// icon-tray: pre-scaled 64x64 rounded system tray icon.
	if len(trayIconPNG) == 0 {
		t.Fatal("expected embedded trayIconPNG to be non-empty")
	}
	imgTray, err := png.Decode(bytes.NewReader(trayIconPNG))
	if err != nil {
		t.Fatalf("decode embedded trayIconPNG: %v", err)
	}
	if b := imgTray.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Fatalf("expected 64x64 tray icon, got %dx%d", b.Dx(), b.Dy())
	}
	if _, _, _, a := imgTray.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("expected transparent rounded corner on 64px tray icon, alpha=%d", a)
	}
	if _, _, _, a := imgTray.At(32, 32).RGBA(); a != 0xffff {
		t.Fatalf("expected opaque 64px tray icon center, alpha=%d", a)
	}

	// icon-macos: 1024 transparent canvas with an opaque Big Sur squircle body.
	rawMac, err := os.ReadFile(filepath.Join("resources", "icon-macos.png"))
	if err != nil {
		t.Fatalf("read icon-macos.png: %v", err)
	}
	mac, err := png.Decode(bytes.NewReader(rawMac))
	if err != nil {
		t.Fatalf("decode icon-macos.png: %v", err)
	}
	if b := mac.Bounds(); b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("expected 1024x1024 macOS icon, got %dx%d", b.Dx(), b.Dy())
	}
	if _, _, _, a := mac.At(4, 4).RGBA(); a != 0 {
		t.Fatalf("expected transparent macOS icon corner, alpha=%d", a)
	}
	if _, _, _, a := mac.At(512, 512).RGBA(); a != 0xffff {
		t.Fatalf("expected opaque macOS icon body, alpha=%d", a)
	}
	// The rounded full-bleed icon is the packaged icon and the non-darwin Dock icon.
	if runtime.GOOS != "darwin" && !bytes.Equal(dockIconPNG, appIconPNG) {
		t.Fatal("expected Windows/Linux Dock icon to use the rounded full-bleed icon.png")
	}
	if runtime.GOOS == "darwin" && !bytes.Equal(dockIconPNG, rawMac) {
		t.Fatal("expected macOS Dock icon to use resources/icon-macos.png")
	}
}

func TestApplyDebugWindowIcon(t *testing.T) {
	t.Run("unpackaged sets pre-scaled 256px icon", func(t *testing.T) {
		var got []byte
		calls := 0
		applyDebugWindowIconWith(
			func() bool { return false },
			windowIconPNG,
			func(data []byte) error { calls++; got = data; return nil },
			func(string, ...any) { t.Fatal("unexpected log on success") },
		)
		if calls != 1 || !bytes.Equal(got, windowIconPNG) {
			t.Fatalf("expected one SetIcon call with windowIconPNG, calls=%d", calls)
		}
	})
	t.Run("packaged keeps bundle icon", func(t *testing.T) {
		calls := 0
		applyDebugWindowIconWith(
			func() bool { return true },
			windowIconPNG,
			func([]byte) error { calls++; return nil },
			nil,
		)
		if calls != 0 {
			t.Fatalf("expected no SetIcon when packaged, got %d", calls)
		}
	})
	t.Run("setter error is logged", func(t *testing.T) {
		var logs []string
		applyDebugWindowIconWith(
			func() bool { return false },
			windowIconPNG,
			func([]byte) error { return errors.New("hicon failed") },
			func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) },
		)
		if len(logs) != 1 || !strings.Contains(logs[0], "hicon failed") || !strings.Contains(logs[0], "window icon") {
			t.Fatalf("expected one window-icon warning, got %v", logs)
		}
	})
	t.Run("nil window is a safe no-op", func(t *testing.T) {
		applyDebugWindowIcon(nil)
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
