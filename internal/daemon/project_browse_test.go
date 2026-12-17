package daemon_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestProjectBrowseDirsRPCAndPeerDenied(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Create a synthetic directory tree on disk:
	// root/
	//   alpha/        (plain folder)
	//   BetaRepo/     (has .git dir)
	//   gamma-wt/     (has .git file, simulating a git worktree)
	//   .hidden-dir/  (dotfile hidden directory)
	//   readme.txt    (regular file, must be excluded)
	root := t.TempDir()
	for _, sub := range []string{"alpha", "BetaRepo", "gamma-wt", ".hidden-dir"} {
		if err := os.Mkdir(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "BetaRepo", ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "gamma-wt", ".git"), []byte("gitdir: ../.git/worktrees/gamma-wt\n"), 0o644); err != nil {
		t.Fatalf("write .git file: %v", err)
	}
	filePath := filepath.Join(root, "readme.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write readme.txt: %v", err)
	}

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-browse",
		HostName:       "browse-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
	})

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}

	// 1. Default empty path resolves to a valid directory with roots.
	defRes, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{})
	if err != nil {
		t.Fatalf("BrowseProjectDirs default: %v", err)
	}
	if strings.TrimSpace(defRes.Path) == "" || defRes.PathSep != string(filepath.Separator) {
		t.Fatalf("unexpected default browse result: %+v", defRes)
	}
	if len(defRes.Roots) == 0 {
		t.Fatalf("expected non-empty roots in default browse result: %+v", defRes)
	}
	if runtime.GOOS == "windows" {
		hasDrive := false
		for _, r := range defRes.Roots {
			if r.Kind == protocol.ProjectBrowseRootDrive {
				hasDrive = true
				break
			}
		}
		if !hasDrive {
			t.Fatalf("expected Windows drive roots, got %+v", defRes.Roots)
		}
	}

	// 2. Listing synthetic root hides dotfiles by default and detects .git dir + .git file.
	res, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{Path: root})
	if err != nil {
		t.Fatalf("BrowseProjectDirs(root): %v", err)
	}
	if len(res.Entries) != 3 {
		t.Fatalf("expected 3 visible directories, got %d: %+v", len(res.Entries), res.Entries)
	}
	if res.Entries[0].Name != "alpha" || res.Entries[0].IsGit {
		t.Fatalf("expected alpha non-git first, got %+v", res.Entries[0])
	}
	if res.Entries[1].Name != "BetaRepo" || !res.Entries[1].IsGit {
		t.Fatalf("expected BetaRepo git second, got %+v", res.Entries[1])
	}
	if res.Entries[2].Name != "gamma-wt" || !res.Entries[2].IsGit {
		t.Fatalf("expected gamma-wt git third, got %+v", res.Entries[2])
	}
	if res.ParentPath != filepath.Dir(filepath.Clean(root)) {
		t.Fatalf("ParentPath = %q, want %q", res.ParentPath, filepath.Dir(filepath.Clean(root)))
	}

	// 3. include_hidden=true includes dotfile directories after non-hidden entries.
	hiddenRes, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{
		Path:          root,
		IncludeHidden: true,
	})
	if err != nil {
		t.Fatalf("BrowseProjectDirs(include_hidden): %v", err)
	}
	if len(hiddenRes.Entries) != 4 || hiddenRes.Entries[3].Name != ".hidden-dir" || !hiddenRes.Entries[3].IsHidden {
		t.Fatalf("expected .hidden-dir last with IsHidden=true, got %+v", hiddenRes.Entries)
	}

	// 4. Case-insensitive query + limit/truncated.
	qRes, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{
		Path:  root,
		Query: "beta",
	})
	if err != nil {
		t.Fatalf("BrowseProjectDirs(query): %v", err)
	}
	if len(qRes.Entries) != 1 || qRes.Entries[0].Name != "BetaRepo" {
		t.Fatalf("expected only BetaRepo for query=beta, got %+v", qRes.Entries)
	}
	limRes, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{
		Path:  root,
		Limit: 2,
	})
	if err != nil {
		t.Fatalf("BrowseProjectDirs(limit): %v", err)
	}
	if len(limRes.Entries) != 2 || !limRes.Truncated {
		t.Fatalf("expected 2 entries with Truncated=true, got %+v", limRes)
	}

	// 5. Missing directory and regular file return structured RPC errors.
	if _, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{
		Path: filepath.Join(root, "does-not-exist"),
	}); err == nil {
		t.Fatal("expected error for missing directory")
	}
	if _, err := pool.BrowseProjectDirs(ctx, hs.Host.ID, protocol.BrowseProjectDirsParams{
		Path: filePath,
	}); err == nil {
		t.Fatal("expected error for regular file path")
	}

	// 6. Security: peer connections must be rejected from browsing host directories.
	if srv.PeerAuth() != nil {
		cred, _, err := srv.PeerAuth().IssueForSession("sess-peer-test", "proj-peer-test")
		if err != nil {
			t.Fatalf("IssueForSession: %v", err)
		}
		peerTok := cred.Token
		peerStream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
			Address: srv.LoopbackWSURL(),
		})
		if err != nil {
			t.Fatalf("peer local dial: %v", err)
		}
		peerCli := newTestRPCClient(peerStream)
		defer peerCli.Close()

		var hsResp protocol.AuthHandshakeResponse
		if err := peerCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
			ClientName: "peer-probe",
			Token:      peerTok,
		}, &hsResp); err != nil {
			t.Fatalf("peer handshake: %v", err)
		}

		var dummy protocol.BrowseProjectDirsResult
		peerErr := peerCli.Call(ctx, protocol.MethodProjectBrowseDirs, protocol.BrowseProjectDirsParams{Path: root}, &dummy)
		if peerErr == nil {
			t.Fatal("peer connection must not be permitted to invoke project.browse_dirs")
		}
		var rpcErr *protocol.RPCError
		if !errors.As(peerErr, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized {
			t.Fatalf("expected CodeUnauthorized for peer project.browse_dirs, got %v", peerErr)
		}
	}
}
