package daemon

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

func createBareGitFixture(t *testing.T, bareRoot, relPath, readmeContent string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit(src, "init", "-b", "main")
	runGit(src, "config", "user.name", "Skein Test")
	runGit(src, "config", "user.email", "test@skein.local")
	if err := os.WriteFile(filepath.Join(src, "README.md"), []byte(readmeContent), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(src, "add", "README.md")
	runGit(src, "commit", "-m", "initial commit")

	dest := filepath.Join(bareRoot, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatalf("mkdir bare parent: %v", err)
	}
	runGit(filepath.Dir(dest), "clone", "--bare", src, dest)
}

func TestHandleProjectOpenClonesGitURLDedupAndDisambiguates(t *testing.T) {
	bareRoot := t.TempDir()
	createBareGitFixture(t, bareRoot, "org-a/demo.git", "# org-a demo\n")
	createBareGitFixture(t, bareRoot, "org-b/demo.git", "# org-b demo\n")

	localPrefix := filepath.ToSlash(bareRoot) + "/"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+localPrefix+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://git.example.test/")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	srv, err := NewServer(ctx, Config{
		HomeDir:            homeDir,
		HostID:             "host-clone-test",
		HostName:           "clone-test",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		WorktreeMgr:        worktree.NewManager(""),
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() {
		_ = srv.Shutdown(context.Background())
	}()

	// 1. First clone of org-a/demo.git lands at <homeDir>/repos/demo with clean Name "demo".
	resA, err := srv.handleProjectOpen(ctx, ProjectOpenParams{
		Path: "https://git.example.test/org-a/demo.git",
	})
	if err != nil {
		t.Fatalf("handleProjectOpen(org-a/demo.git): %v", err)
	}
	if resA.WorkspaceKind != protocol.WorkspaceKindGit {
		t.Fatalf("WorkspaceKind = %q, want %q", resA.WorkspaceKind, protocol.WorkspaceKindGit)
	}
	if resA.Name != "demo" {
		t.Fatalf("Name = %q, want %q", resA.Name, "demo")
	}
	wantPrimaryDir := filepath.Join(homeDir, "repos", "demo")
	if normalizeComparePath(resA.RootPath) != normalizeComparePath(wantPrimaryDir) {
		t.Fatalf("RootPath = %q, want %q", resA.RootPath, wantPrimaryDir)
	}
	if len(resA.Worktrees) == 0 {
		t.Fatalf("expected main worktree discovered after clone")
	}

	// 2. Re-opening the same URL (without .git suffix and with trailing slash) reuses existing project.
	resA2, err := srv.handleProjectOpen(ctx, ProjectOpenParams{
		Path: "https://git.example.test/org-a/demo/",
	})
	if err != nil {
		t.Fatalf("handleProjectOpen(reopen org-a/demo): %v", err)
	}
	if resA2.ID != resA.ID || normalizeComparePath(resA2.RootPath) != normalizeComparePath(resA.RootPath) {
		t.Fatalf("expected idempotent reuse: got ID=%q path=%q, want ID=%q path=%q",
			resA2.ID, resA2.RootPath, resA.ID, resA.RootPath)
	}

	// 3. Opening a different origin with the same leaf name disambiguates to <homeDir>/repos/demo-<hash8>.
	resB, err := srv.handleProjectOpen(ctx, ProjectOpenParams{
		Path: "https://git.example.test/org-b/demo.git",
	})
	if err != nil {
		t.Fatalf("handleProjectOpen(org-b/demo.git): %v", err)
	}
	if resB.ID == resA.ID || normalizeComparePath(resB.RootPath) == normalizeComparePath(resA.RootPath) {
		t.Fatalf("expected distinct project for org-b/demo.git, collided with org-a: %+v", resB)
	}
	if resB.Name != "demo" {
		t.Fatalf("org-b Name = %q, want %q", resB.Name, "demo")
	}
	if !strings.HasPrefix(filepath.Base(resB.RootPath), "demo-") {
		t.Fatalf("expected disambiguated dir leaf demo-<hash>, got %q", resB.RootPath)
	}

	// 4. Missing remote repo returns structured ERR_GIT_CLONE_FAILED without leaking credentials.
	secret := "tok_secret_9876"
	_, err = srv.handleProjectOpen(ctx, ProjectOpenParams{
		Path: "https://user:" + secret + "@git.example.test/org-a/does-not-exist.git",
	})
	if err == nil {
		t.Fatal("expected error for missing remote git repo")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
	}
	if rpcErr.ErrorCode != protocol.ErrGitCloneFailed {
		t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrGitCloneFailed)
	}
	if strings.Contains(rpcErr.Error(), secret) {
		t.Fatalf("RPCError leaked secret credential: %s", rpcErr.Error())
	}
}
