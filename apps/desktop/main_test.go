package main

import (
	"path/filepath"
	"runtime"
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
