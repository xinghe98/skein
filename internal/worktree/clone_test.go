package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// setupOfflineGitRemote creates a real bare Git repository on disk and configures
// git's built-in url.<local>.insteadOf rewrite (via t.Setenv) so real `git clone`
// calls against synthetic https://example.test/... URLs work 100% offline inside
// network-isolated sandboxes while preserving the real HTTPS origin URL in .git/config.
func setupOfflineGitRemote(t *testing.T, urlPathPrefix, repoName string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	mgr := NewManager("")
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	run := func(dir string, args ...string) {
		t.Helper()
		if _, stderr, err := mgr.runGit(ctx, dir, "", args...); err != nil {
			t.Fatalf("git %v failed: %v (stderr=%s)", args, err, stderr)
		}
	}
	run(srcDir, "init", "-b", "main")
	run(srcDir, "config", "user.name", "Skein Test")
	run(srcDir, "config", "user.email", "test@skein.local")
	if err := os.WriteFile(filepath.Join(srcDir, "README.md"), []byte("# "+repoName+"\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	run(srcDir, "add", "README.md")
	run(srcDir, "commit", "-m", "initial commit")

	serveRoot := filepath.Join(tmp, "remotes")
	bareDir := filepath.Join(serveRoot, repoName+".git")
	if err := os.MkdirAll(serveRoot, 0o755); err != nil {
		t.Fatalf("mkdir remotes: %v", err)
	}
	run(serveRoot, "clone", "--bare", srcDir, bareDir)

	baseURL := "https://example.test/" + strings.Trim(urlPathPrefix, "/") + "/"
	localPrefix := filepath.ToSlash(serveRoot) + "/"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+localPrefix+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", baseURL)

	return baseURL + repoName + ".git"
}

func TestManagerCloneAndIdempotentReuse(t *testing.T) {
	repoURL := setupOfflineGitRemote(t, "org", "sample-project")

	mgr := NewManager("")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	destDir := filepath.Join(t.TempDir(), "repos", "sample-project")
	clonedRoot, err := mgr.Clone(ctx, repoURL, destDir)
	if err != nil {
		t.Fatalf("Clone(%q): %v", repoURL, err)
	}
	if !samePath(clonedRoot, destDir) {
		t.Fatalf("clonedRoot = %q, want %q", clonedRoot, destDir)
	}
	readmeBytes, err := os.ReadFile(filepath.Join(clonedRoot, "README.md"))
	if err != nil || !strings.Contains(string(readmeBytes), "sample-project") {
		t.Fatalf("expected README.md cloned into %q, err=%v content=%q", clonedRoot, err, string(readmeBytes))
	}

	info, ok := protocol.ParseGitCloneURL(repoURL)
	if !ok {
		t.Fatalf("ParseGitCloneURL(%q) = false", repoURL)
	}
	if !mgr.MatchesRemoteOrigin(ctx, clonedRoot, info.CanonicalKey) {
		t.Fatalf("MatchesRemoteOrigin expected true for %q", info.CanonicalKey)
	}

	// Re-cloning the same URL (even without .git suffix) into the same destination must succeed idempotently.
	withoutGitSuffix := strings.TrimSuffix(repoURL, ".git")
	reusedRoot, err := mgr.Clone(ctx, withoutGitSuffix, destDir)
	if err != nil {
		t.Fatalf("second Clone (idempotent reuse) failed: %v", err)
	}
	if !samePath(reusedRoot, clonedRoot) {
		t.Fatalf("reusedRoot = %q, want %q", reusedRoot, clonedRoot)
	}

	// Ensure no leftover .clone-* temp directories exist in parent.
	entries, err := os.ReadDir(filepath.Dir(destDir))
	if err != nil {
		t.Fatalf("ReadDir parent: %v", err)
	}
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".clone-") {
			t.Fatalf("unexpected leftover temp clone directory: %s", ent.Name())
		}
	}
}

func TestManagerCloneFailureCleansTempDirAndSanitizesCredentials(t *testing.T) {
	// Point https://example.test/missing/ at an empty local directory so git fails fast offline.
	emptyRoot := t.TempDir()
	localPrefix := filepath.ToSlash(emptyRoot) + "/"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+localPrefix+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://example.test/missing/")

	mgr := NewManager("")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Embed fake token in URL to verify it is stripped from RPCError args & message.
	secret := "ghp_super_secret_token_12345"
	badURL := "https://oauth2:" + secret + "@example.test/missing/nope.git"
	parentDir := filepath.Join(t.TempDir(), "repos")
	destDir := filepath.Join(parentDir, "nope")

	_, err := mgr.Clone(ctx, badURL, destDir)
	if err == nil {
		t.Fatal("expected Clone of missing repository to fail")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
	}
	if rpcErr.ErrorCode != protocol.ErrGitCloneFailed {
		t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrGitCloneFailed)
	}
	if strings.Contains(rpcErr.Error(), secret) {
		t.Fatalf("RPCError leaked credentials: %s", rpcErr.Error())
	}
	if u, _ := rpcErr.Args["url"].(string); strings.Contains(u, secret) {
		t.Fatalf("RPCError args.url leaked credentials: %q", u)
	}

	// Destination must not exist and no .clone-* temp dir may remain.
	if _, statErr := os.Stat(destDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed clone must not leave destDir behind: %v", statErr)
	}
	entries, _ := os.ReadDir(parentDir)
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".clone-") {
			t.Fatalf("failed clone left temp dir behind: %s", ent.Name())
		}
	}
}
