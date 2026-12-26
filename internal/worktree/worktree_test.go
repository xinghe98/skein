package worktree

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestListFilesGitTrackedUntrackedAndGitignore(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	mgr := NewManager("")

	// Tracked files + .gitignore already exist in repo (README.md, old.txt, .gitignore with "*.ignored").
	writeTestFile(t, repo, "internal/vim/buffer.go", "package vim\n")
	writeTestFile(t, repo, "internal/vim/my_buffer.go", "package vim\n")
	runTestGit(t, repo, "add", "internal/vim/buffer.go")
	runTestGit(t, repo, "commit", "-m", "feat: add buffer.go")

	// Untracked non-ignored file + ignored files.
	writeTestFile(t, repo, "internal/notes/todo.md", "todo\n")
	writeTestFile(t, repo, "secret.ignored", "ignored\n")
	writeTestFile(t, repo, "nested/skip.ignored", "ignored\n")

	files, truncated, err := mgr.ListFiles(ctx, repo, "", 0)
	if err != nil {
		t.Fatalf("ListFiles failed: %v", err)
	}
	if truncated {
		t.Fatalf("expected truncated=false for small repo, got true")
	}

	want := []string{
		".gitignore",
		"README.md",
		"internal/notes/todo.md",
		"internal/vim/buffer.go",
		"internal/vim/my_buffer.go",
		"old.txt",
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("ListFiles git result mismatch:\ngot:  %v\nwant: %v", files, want)
	}
}

func TestListFilesQueryRankingAndLimitTruncation(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	mgr := NewManager("")

	writeTestFile(t, repo, "internal/vim/buffer.go", "package vim\n")
	writeTestFile(t, repo, "internal/vim/buffer_test.go", "package vim\n")
	writeTestFile(t, repo, "internal/buffer/index.go", "package buffer\n")
	writeTestFile(t, repo, "internal/vim/my_buffer.go", "package vim\n")
	writeTestFile(t, repo, "internal/vim/rebuf.go", "package vim\n")
	writeTestFile(t, repo, "internal/b/u/file.go", "package b\n")
	writeTestFile(t, repo, "docs/unrelated.md", "hello\n")

	// Case-insensitive query "BUF" should rank:
	// 1. exact basename prefix (shorter path first): internal/vim/buffer.go, internal/vim/buffer_test.go
	// 2. segment/word-start match (shorter path first): internal/buffer/index.go, internal/vim/my_buffer.go
	// 3. substring match: internal/vim/rebuf.go
	// 4. subsequence match: internal/b/u/file.go
	files, truncated, err := mgr.ListFiles(ctx, repo, "BUF", 100)
	if err != nil {
		t.Fatalf("ListFiles query failed: %v", err)
	}
	if truncated {
		t.Fatalf("expected truncated=false, got true")
	}
	wantOrder := []string{
		"internal/vim/buffer.go",
		"internal/vim/buffer_test.go",
		"internal/buffer/index.go",
		"internal/vim/my_buffer.go",
		"internal/vim/rebuf.go",
		"internal/b/u/file.go",
	}
	if !reflect.DeepEqual(files, wantOrder) {
		t.Fatalf("ListFiles ranking mismatch:\ngot:  %v\nwant: %v", files, wantOrder)
	}

	// Limit & truncation check.
	limited, truncated, err := mgr.ListFiles(ctx, repo, "BUF", 3)
	if err != nil {
		t.Fatalf("ListFiles limited query failed: %v", err)
	}
	if !truncated {
		t.Fatalf("expected truncated=true when matched(%d) > limit(3)", len(wantOrder))
	}
	if !reflect.DeepEqual(limited, wantOrder[:3]) {
		t.Fatalf("ListFiles limited mismatch:\ngot:  %v\nwant: %v", limited, wantOrder[:3])
	}

	// Exact limit (6 matched, limit 6) -> truncated=false.
	exact, truncated, err := mgr.ListFiles(ctx, repo, "BUF", len(wantOrder))
	if err != nil {
		t.Fatalf("ListFiles exact limit failed: %v", err)
	}
	if truncated || len(exact) != len(wantOrder) {
		t.Fatalf("expected truncated=false and %d files, got truncated=%v len=%d", len(wantOrder), truncated, len(exact))
	}

	// Limit above max (5000) gets capped cleanly without error.
	capped, _, err := mgr.ListFiles(ctx, repo, "", 5000)
	if err != nil || len(capped) == 0 {
		t.Fatalf("ListFiles high limit failed: len=%d err=%v", len(capped), err)
	}
}

func TestListFilesNonGitFallbackAndValidation(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	// Validation errors.
	if _, _, err := mgr.ListFiles(ctx, "", "", 10); err == nil {
		t.Fatal("expected error for empty dir")
	}
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	_, _, err := mgr.ListFiles(ctx, missing, "", 10)
	assertRPCError(t, err, protocol.ErrWorktreeNotFound)

	nonDir := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(nonDir, []byte("hi"), 0o644); err != nil {
		t.Fatalf("write nonDir: %v", err)
	}
	_, _, err = mgr.ListFiles(ctx, nonDir, "", 10)
	assertRPCError(t, err, protocol.ErrInvalidParams)

	// Non-git directory fallback with skipped vendor/build/cache directories.
	plainDir := t.TempDir()
	writeTestFile(t, plainDir, "src/main.go", "package main\n")
	writeTestFile(t, plainDir, "src/util/helper.go", "package util\n")
	writeTestFile(t, plainDir, "README.md", "# Plain\n")
	for _, skip := range []string{".git", "node_modules", "vendor", ".next", "dist", "build", "target", ".venv", "__pycache__"} {
		writeTestFile(t, plainDir, fmt.Sprintf("%s/ignored.txt", skip), "skip me\n")
	}

	files, truncated, err := mgr.ListFiles(ctx, plainDir, "", 200)
	if err != nil {
		t.Fatalf("non-git ListFiles failed: %v", err)
	}
	if truncated {
		t.Fatalf("expected truncated=false, got true")
	}
	want := []string{
		"README.md",
		"src/main.go",
		"src/util/helper.go",
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("non-git fallback mismatch:\ngot:  %v\nwant: %v", files, want)
	}

	// Fuzzy query against non-git fallback.
	matched, truncated, err := mgr.ListFiles(ctx, plainDir, "uhp", 10)
	if err != nil {
		t.Fatalf("non-git fuzzy query failed: %v", err)
	}
	if truncated || !reflect.DeepEqual(matched, []string{"src/util/helper.go"}) {
		t.Fatalf("non-git fuzzy match mismatch: got %v truncated=%v", matched, truncated)
	}
}

func TestListFilesBFSPrioritizesShallowFilesOverDeepSubdirsAndHiddenCaches(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")
	plainDir := t.TempDir()

	// Ignored IDE/Gradle caches and native build folders.
	for _, skip := range []string{".gradle", ".kotlin", ".idea", ".vscode", "out", "coverage", ".cxx"} {
		for i := 0; i < 20; i++ {
			writeTestFile(t, plainDir, fmt.Sprintf("%s/cache_%02d.bin", skip, i), "cache")
		}
	}
	// Hidden non-skipped custom dot-dir with many files that sort before 'A'/'a' in ASCII.
	for i := 0; i < 30; i++ {
		writeTestFile(t, plainDir, fmt.Sprintf(".custom_meta/item_%02d.json", i), "{}")
	}
	// Root and shallow project files (including CJK APK name sorting at end of UTF-8).
	writeTestFile(t, plainDir, "README.md", "# bfdX\n")
	writeTestFile(t, plainDir, "build.gradle.kts", "plugins {}\n")
	writeTestFile(t, plainDir, "新百福钉.apk", "binary")
	writeTestFile(t, plainDir, "app/src/MainActivity.kt", "class MainActivity\n")

	// Truncate full index fetch to limit=4 -> must retain all 4 shallow non-hidden project files!
	files, truncated, err := mgr.ListFiles(ctx, plainDir, "", 4)
	if err != nil {
		t.Fatalf("ListFiles truncated plainDir: %v", err)
	}
	if !truncated {
		t.Fatal("expected truncated=true when hidden .custom_meta exceeds limit=4")
	}
	want := []string{
		"README.md",
		"app/src/MainActivity.kt",
		"build.gradle.kts",
		"新百福钉.apk",
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("shallow priority truncation mismatch:\ngot:  %v\nwant: %v", files, want)
	}
}
