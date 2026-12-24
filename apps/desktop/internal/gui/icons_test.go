package gui

import (
	"io/fs"
	"strings"
	"testing"
)

// TestLucideIconsParseAndCoverDictionary verifies S0: every icon in the
// signoff §4.3 dictionary is embedded, parses as SVG, renders as a 16px
// currentColor stroke-1.5 Lucide glyph, and no stray SVG escapes the table.
func TestLucideIconsParseAndCoverDictionary(t *testing.T) {
	want := []string{
		"panel-left", "panel-right", "square-terminal", "search", "list-filter", "folder", "folder-plus", "square-pen",
		"settings", "monitor-smartphone", "bar-chart-3", "folder-git-2", "git-fork", "git-branch",
		"shield-check", "pencil-line", "shield-off", "list-checks", "refresh-cw",
		"star", "star-filled", "arrow-up",
		"wrench", "terminal", "file-pen",
		"moon", "bell", "bell-off", "trash-2", "archive", "archive-restore", "pin", "pin-off",
		"info", "circle-check", "triangle-alert", "download", "x",
	}
	if len(iconFiles) != len(want) {
		t.Fatalf("icon table has %d entries, want %d", len(iconFiles), len(want))
	}
	listed := make(map[string]bool, len(iconFiles))
	for _, it := range iconFiles {
		listed[it.file] = true
		if it.dst == nil || *it.dst == nil {
			t.Fatalf("icon %s was not parsed at init", it.file)
		}
		if w, h := (*it.dst).Size(); w != 16 || h != 16 {
			t.Fatalf("icon %s size = %vx%v, want 16x16", it.file, w, h)
		}
		if missing := (*it.dst).Unsupported(); len(missing) > 0 {
			t.Fatalf("icon %s uses unsupported SVG features: %v", it.file, missing)
		}
		raw, err := iconFS.ReadFile("icons/" + it.file)
		if err != nil {
			t.Fatalf("read %s: %v", it.file, err)
		}
		src := string(raw)
		wantStroke := `stroke-width="1.5"`
		if it.file == "arrow-up.svg" {
			// arrow-up renders at 14x14 inside the 28x28 circular send pill,
			// so it uses stroke-width="2.2" (~1.28 DIP effective) to stay crisp on 1x
			// displays and match the optical weight of the 10x10 solid stop square.
			wantStroke = `stroke-width="2.2"`
		}
		for _, attr := range []string{`stroke="currentColor"`, wantStroke, `width="16"`, `height="16"`} {
			if !strings.Contains(src, attr) {
				t.Fatalf("icon %s missing %s", it.file, attr)
			}
		}
	}
	for _, name := range want {
		if !listed[name+".svg"] {
			t.Fatalf("dictionary icon %s.svg missing from icon table", name)
		}
	}
	entries, err := fs.ReadDir(iconFS, "icons")
	if err != nil {
		t.Fatalf("read icons dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".svg") && !listed[e.Name()] {
			t.Fatalf("embedded icon %s is not registered in iconFiles", e.Name())
		}
	}
	if worktreeIcon(true) != iconFolderGit2 || worktreeIcon(false) != iconGitFork {
		t.Fatalf("worktreeIcon must map main->folder-git-2 and isolated->git-fork")
	}
}
