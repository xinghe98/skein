package gui_test

import (
	"testing"

	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestClassifyDiffFile(t *testing.T) {
	cases := []struct {
		path string
		want gui.DiffFileImportance
	}{
		// Core production code
		{"internal/daemon/server.go", gui.DiffImportanceCore},
		{"apps/web/src/App.tsx", gui.DiffImportanceCore},
		{"apps/web/src/styles.css", gui.DiffImportanceCore},
		{"crates/engine/src/lib.rs", gui.DiffImportanceCore},
		{"apps/android/MainActivity.kt", gui.DiffImportanceCore},
		{"apps/ios/ContentView.swift", gui.DiffImportanceCore},
		{"migrations/001_init.sql", gui.DiffImportanceCore},
		{"native/bridge.cpp", gui.DiffImportanceCore},
		{"native/bridge.h", gui.DiffImportanceCore},

		// Supporting docs / config / locales / scripts / build
		{"README.md", gui.DiffImportanceSupporting},
		{"docs/architecture.md", gui.DiffImportanceSupporting},
		{"apps/desktop/locales/zh-CN.json", gui.DiffImportanceSupporting},
		{"apps/desktop/locales/messages_en.go", gui.DiffImportanceSupporting},
		{"scripts/release.py", gui.DiffImportanceSupporting},
		{"config.toml", gui.DiffImportanceSupporting},
		{"deploy/service.yaml", gui.DiffImportanceSupporting},
		{"Makefile", gui.DiffImportanceSupporting},
		{"Dockerfile", gui.DiffImportanceSupporting},

		// Muted tests / generated / lockfiles / fixtures / testdata / mocks / snapshots / minified
		{"internal/daemon/server_test.go", gui.DiffImportanceMuted},
		{"apps/web/src/App.test.tsx", gui.DiffImportanceMuted},
		{"apps/web/src/router.spec.ts", gui.DiffImportanceMuted},
		{"pkg/api/v1/service.pb.go", gui.DiffImportanceMuted},
		{"internal/store/queries_gen.go", gui.DiffImportanceMuted},
		{"go.sum", gui.DiffImportanceMuted},
		{"package-lock.json", gui.DiffImportanceMuted},
		{"pnpm-lock.yaml", gui.DiffImportanceMuted},
		{"yarn.lock", gui.DiffImportanceMuted},
		{"Cargo.lock", gui.DiffImportanceMuted},
		{"internal/store/testdata/seed.go", gui.DiffImportanceMuted},
		{"tests/fixtures/sample.ts", gui.DiffImportanceMuted},
		{"internal/client/mocks/pool.go", gui.DiffImportanceMuted},
		{"apps/web/__snapshots__/card.snap", gui.DiffImportanceMuted},
		{"static/vendor.min.js", gui.DiffImportanceMuted},
		// Windows-style separators must normalize identically
		{`internal\daemon\server_test.go`, gui.DiffImportanceMuted},
		{`internal\daemon\server.go`, gui.DiffImportanceCore},
	}

	for _, tc := range cases {
		got, reason := gui.ClassifyDiffFile(tc.path)
		if got != tc.want {
			t.Errorf("ClassifyDiffFile(%q) = (%q, %q), want %q", tc.path, got, reason, tc.want)
		}
		if reason == "" {
			t.Errorf("ClassifyDiffFile(%q) returned empty reason", tc.path)
		}
	}
}

func TestOrderDiffFilesSmartAndAlpha(t *testing.T) {
	if got := gui.OrderDiffFiles(nil, gui.DiffOrderSmart); len(got) != 0 {
		t.Fatalf("OrderDiffFiles(nil) = %+v, want empty", got)
	}
	if got := gui.OrderDiffFiles([]protocol.DiffFileStat{}, gui.DiffOrderAlpha); len(got) != 0 {
		t.Fatalf("OrderDiffFiles(empty) = %+v, want empty", got)
	}

	input := []protocol.DiffFileStat{
		{Path: "go.sum", Status: "M", Additions: 400, Deletions: 200},
		{Path: "internal/daemon/server_test.go", Status: "M", Additions: 120, Deletions: 10},
		{Path: "README.md", Status: "M", Additions: 30, Deletions: 5},
		{Path: "internal/transport/tls.go", Status: "M", Additions: 20, Deletions: 10},      // core, mag=30
		{Path: "internal/transport/ssh.go", Status: "M", Additions: 80, Deletions: 20},      // core, mag=100
		{Path: "internal/transport/alpha.go", Status: "M", Additions: 15, Deletions: 15},    // core, mag=30 (tie-break before tls.go)
		{Path: "pkg/api/schema.pb.go", Status: "M", Additions: 900, Deletions: 100},         // muted generated
		{Path: "apps/desktop/locales/en-US.json", Status: "M", Additions: 40, Deletions: 2}, // supporting, mag=42
	}
	origSnapshot := append([]protocol.DiffFileStat(nil), input...)

	// 1. Smart order: Core (magnitude desc, path asc) -> Supporting -> Muted
	smart := gui.OrderDiffFiles(input, gui.DiffOrderSmart)
	wantSmartPaths := []string{
		"internal/transport/ssh.go",        // Core, mag=100, orig=4
		"internal/transport/alpha.go",      // Core, mag=30,  orig=5
		"internal/transport/tls.go",        // Core, mag=30,  orig=3
		"apps/desktop/locales/en-US.json",  // Supporting, mag=42, orig=7
		"README.md",                        // Supporting, mag=35, orig=2
		"pkg/api/schema.pb.go",             // Muted, mag=1000, orig=6
		"go.sum",                           // Muted, mag=600,  orig=0
		"internal/daemon/server_test.go",   // Muted, mag=130,  orig=1
	}
	if len(smart) != len(wantSmartPaths) {
		t.Fatalf("smart len = %d, want %d", len(smart), len(wantSmartPaths))
	}
	for i, wantPath := range wantSmartPaths {
		if smart[i].Stat.Path != wantPath {
			t.Errorf("smart[%d].Stat.Path = %q, want %q", i, smart[i].Stat.Path, wantPath)
		}
		// OriginalIdx must map directly back to the exact input element.
		if input[smart[i].OriginalIdx].Path != smart[i].Stat.Path {
			t.Errorf("smart[%d].OriginalIdx = %d points to %q, want %q",
				i, smart[i].OriginalIdx, input[smart[i].OriginalIdx].Path, smart[i].Stat.Path)
		}
	}

	// 2. Alpha order: alphabetical by Path while retaining Importance classification.
	alpha := gui.OrderDiffFiles(input, gui.DiffOrderAlpha)
	wantAlphaPaths := []string{
		"README.md",
		"apps/desktop/locales/en-US.json",
		"go.sum",
		"internal/daemon/server_test.go",
		"internal/transport/alpha.go",
		"internal/transport/ssh.go",
		"internal/transport/tls.go",
		"pkg/api/schema.pb.go",
	}
	for i, wantPath := range wantAlphaPaths {
		if alpha[i].Stat.Path != wantPath {
			t.Errorf("alpha[%d].Stat.Path = %q, want %q", i, alpha[i].Stat.Path, wantPath)
		}
		if input[alpha[i].OriginalIdx].Path != alpha[i].Stat.Path {
			t.Errorf("alpha[%d].OriginalIdx = %d mismatch", i, alpha[i].OriginalIdx)
		}
	}
	// Verify muted metadata is still attached in alpha mode.
	if alpha[2].Importance != gui.DiffImportanceMuted || alpha[3].Importance != gui.DiffImportanceMuted {
		t.Fatalf("expected muted importance preserved in alpha mode: %+v %+v", alpha[2], alpha[3])
	}

	// 3. Input slice must never be mutated.
	for i := range input {
		if input[i] != origSnapshot[i] {
			t.Fatalf("OrderDiffFiles mutated input[%d]: got %+v, want %+v", i, input[i], origSnapshot[i])
		}
	}
}
