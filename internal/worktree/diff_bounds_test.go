package worktree

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestDiffBoundsOversizedUntrackedFileAndTotalPatch(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.name", "Skein Test")
	runGit("config", "user.email", "test@skein.local")
	writeTestFile(t, repo, "README.md", "hello\n")
	runGit("add", "README.md")
	runGit("commit", "-m", "init")

	// Create a >512 KiB untracked text file and a small untracked text file.
	writeTestFile(t, repo, "small.txt", "small line\n")
	writeTestFile(t, repo, "huge.log", strings.Repeat("log line payload 0123456789\n", 25000)) // ~700 KiB

	mgr := NewManager("")
	diff, err := mgr.Diff(context.Background(), repo)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}

	var sawSmall, sawHuge bool
	for _, f := range diff.Files {
		switch f.Path {
		case "small.txt":
			sawSmall = true
			if f.Binary {
				t.Fatalf("expected small.txt to be non-binary")
			}
		case "huge.log":
			sawHuge = true
			if !f.Binary {
				t.Fatalf("expected oversized untracked huge.log (>512 KiB) marked Binary=true to avoid patch bloat")
			}
			if f.SizeBytes <= maxUntrackedTextDiffBytes {
				t.Fatalf("expected accurate SizeBytes > %d, got %d", maxUntrackedTextDiffBytes, f.SizeBytes)
			}
		}
	}
	if !sawSmall || !sawHuge {
		t.Fatalf("expected both small.txt (%v) and huge.log (%v) in diff.Files", sawSmall, sawHuge)
	}
	if strings.Contains(diff.Patch, "log line payload") {
		t.Fatalf("oversized untracked file body must not be inlined into Patch")
	}

	// Verify boundWorktreePatch caps multi-megabyte patches cleanly.
	hugePatch := strings.Repeat("+added line content\n", 150000) // ~3 MiB
	bounded := boundWorktreePatch(hugePatch, maxWorktreePatchBytes)
	if len(bounded) > maxWorktreePatchBytes+128 {
		t.Fatalf("bounded patch len = %d, want <= %d+128", len(bounded), maxWorktreePatchBytes)
	}
	if !strings.Contains(bounded, "diff patch truncated") {
		t.Fatalf("expected truncation notice in bounded patch")
	}
}
