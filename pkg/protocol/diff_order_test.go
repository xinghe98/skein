package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestClassifyDiffFile(t *testing.T) {
	cases := []struct {
		path   string
		want   protocol.DiffFileImportance
		reason string
	}{
		// Core production code
		{"internal/daemon/server.go", protocol.DiffImportanceCore, "source"},
		{"apps/web/src/App.tsx", protocol.DiffImportanceCore, "source"},
		{"apps/web/src/styles.css", protocol.DiffImportanceCore, "source"},
		{"crates/engine/src/lib.rs", protocol.DiffImportanceCore, "source"},
		{"apps/android/MainActivity.kt", protocol.DiffImportanceCore, "source"},
		{"apps/ios/ContentView.swift", protocol.DiffImportanceCore, "source"},
		{"migrations/001_init.sql", protocol.DiffImportanceCore, "source"},
		{"native/bridge.cpp", protocol.DiffImportanceCore, "source"},
		{"native/bridge.h", protocol.DiffImportanceCore, "source"},

		// Supporting docs / config / locales / scripts / build / manifest / meta
		{"README.md", protocol.DiffImportanceSupporting, "docs"},
		{"docs/architecture.md", protocol.DiffImportanceSupporting, "docs"},
		{"apps/desktop/locales/zh-CN.json", protocol.DiffImportanceSupporting, "locale"},
		{"apps/desktop/locales/messages_en.go", protocol.DiffImportanceSupporting, "locale"},
		{"scripts/release.py", protocol.DiffImportanceSupporting, "script"},
		{"config.toml", protocol.DiffImportanceSupporting, "config"},
		{"deploy/service.yaml", protocol.DiffImportanceSupporting, "config"},
		{"Makefile", protocol.DiffImportanceSupporting, "build"},
		{"Dockerfile", protocol.DiffImportanceSupporting, "build"},
		{"go.mod", protocol.DiffImportanceSupporting, "manifest"},
		{".gitignore", protocol.DiffImportanceSupporting, "meta"},
		{"", protocol.DiffImportanceSupporting, "other"},

		// Muted tests / generated / lockfiles / fixtures / testdata / mocks / snapshots / minified
		{"internal/daemon/server_test.go", protocol.DiffImportanceMuted, "test"},
		{"apps/web/src/App.test.tsx", protocol.DiffImportanceMuted, "test"},
		{"apps/web/src/router.spec.ts", protocol.DiffImportanceMuted, "test"},
		{"pkg/api/v1/service.pb.go", protocol.DiffImportanceMuted, "generated"},
		{"internal/store/queries_gen.go", protocol.DiffImportanceMuted, "generated"},
		{"go.sum", protocol.DiffImportanceMuted, "lockfile"},
		{"package-lock.json", protocol.DiffImportanceMuted, "lockfile"},
		{"pnpm-lock.yaml", protocol.DiffImportanceMuted, "lockfile"},
		{"yarn.lock", protocol.DiffImportanceMuted, "lockfile"},
		{"Cargo.lock", protocol.DiffImportanceMuted, "lockfile"},
		{"internal/store/testdata/seed.go", protocol.DiffImportanceMuted, "testdata"},
		{"tests/fixtures/sample.ts", protocol.DiffImportanceMuted, "fixture"},
		{"internal/client/mocks/pool.go", protocol.DiffImportanceMuted, "mock"},
		{"apps/web/__snapshots__/card.snap", protocol.DiffImportanceMuted, "snapshot"},
		{"static/vendor.min.js", protocol.DiffImportanceMuted, "minified"},
		{`internal\daemon\server_test.go`, protocol.DiffImportanceMuted, "test"},
		{`internal\daemon\server.go`, protocol.DiffImportanceCore, "source"},
	}

	for _, tc := range cases {
		got, reason := protocol.ClassifyDiffFile(tc.path)
		if got != tc.want || reason != tc.reason {
			t.Errorf("ClassifyDiffFile(%q) = (%q, %q), want (%q, %q)", tc.path, got, reason, tc.want, tc.reason)
		}
	}
}

func TestOrderDiffFilesSmartAlphaAndJSON(t *testing.T) {
	if got := protocol.OrderDiffFiles(nil, protocol.DiffOrderSmart); len(got) != 0 {
		t.Fatalf("OrderDiffFiles(nil) = %+v, want empty", got)
	}
	if got := protocol.OrderDiffFiles([]protocol.DiffFileStat{}, protocol.DiffOrderAlpha); len(got) != 0 {
		t.Fatalf("OrderDiffFiles(empty) = %+v, want empty", got)
	}

	input := []protocol.DiffFileStat{
		{Path: "go.sum", Status: "M", Additions: 400, Deletions: 200},
		{Path: "internal/daemon/server_test.go", Status: "M", Additions: 120, Deletions: 10},
		{Path: "README.md", Status: "M", Additions: 30, Deletions: 5},
		{Path: "internal/transport/tls.go", Status: "M", Additions: 20, Deletions: 10},
		{Path: "internal/transport/ssh.go", Status: "M", Additions: 80, Deletions: 20},
		{Path: "internal/transport/alpha.go", Status: "M", Additions: 15, Deletions: 15},
		{Path: "pkg/api/schema.pb.go", Status: "M", Additions: 900, Deletions: 100},
		{Path: "apps/desktop/locales/en-US.json", Status: "M", Additions: 40, Deletions: 2},
	}
	origSnapshot := append([]protocol.DiffFileStat(nil), input...)

	// 1. Smart order (default when empty too)
	smart := protocol.OrderDiffFiles(input, "")
	wantSmartPaths := []string{
		"internal/transport/ssh.go",
		"internal/transport/alpha.go",
		"internal/transport/tls.go",
		"apps/desktop/locales/en-US.json",
		"README.md",
		"pkg/api/schema.pb.go",
		"go.sum",
		"internal/daemon/server_test.go",
	}
	if len(smart) != len(wantSmartPaths) {
		t.Fatalf("smart len = %d, want %d", len(smart), len(wantSmartPaths))
	}
	for i, wantPath := range wantSmartPaths {
		if smart[i].Stat.Path != wantPath {
			t.Errorf("smart[%d].Stat.Path = %q, want %q", i, smart[i].Stat.Path, wantPath)
		}
		if input[smart[i].OriginalIdx].Path != smart[i].Stat.Path {
			t.Errorf("smart[%d].OriginalIdx = %d mismatch", i, smart[i].OriginalIdx)
		}
	}

	// 2. Verify JSON tags on OrderedDiffFile
	raw, err := json.Marshal(smart[0])
	if err != nil {
		t.Fatalf("json.Marshal(OrderedDiffFile): %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("json.Unmarshal(OrderedDiffFile): %v", err)
	}
	for _, key := range []string{"original_idx", "stat", "importance", "reason"} {
		if _, ok := obj[key]; !ok {
			t.Fatalf("OrderedDiffFile JSON missing key %q: %s", key, string(raw))
		}
	}
	if obj["importance"] != string(protocol.DiffImportanceCore) || obj["reason"] != "source" {
		t.Fatalf("unexpected OrderedDiffFile JSON values: %s", string(raw))
	}

	// 3. Alpha order preserves importance metadata
	alpha := protocol.OrderDiffFiles(input, protocol.DiffOrderAlpha)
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
	}
	if alpha[2].Importance != protocol.DiffImportanceMuted || alpha[3].Importance != protocol.DiffImportanceMuted {
		t.Fatalf("expected muted importance preserved in alpha mode: %+v %+v", alpha[2], alpha[3])
	}

	// 4. Input slice must never be mutated
	for i := range input {
		if input[i] != origSnapshot[i] {
			t.Fatalf("OrderDiffFiles mutated input[%d]: got %+v, want %+v", i, input[i], origSnapshot[i])
		}
	}
}
