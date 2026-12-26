package client_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPoolOpenProjectInlineWorktreesAndBareFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const token = "open-project-inline-wt-token"
	mock := newMockDaemonServer("host-op", "local", token, nil)
	httpSrv := startMockHTTPServer(t, mock)
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-op",
		Name:    "local",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-op"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	t.Run("EmbeddedProjectOpenResult", func(t *testing.T) {
		wantWTs := []protocol.WorktreeInfo{
			{ID: "wt-main", ProjectID: "proj-emb", Name: "repo", Path: "/repo", Branch: "main", IsMain: true},
			{ID: "wt-feat", ProjectID: "proj-emb", Name: "wt-feat", Path: "/repo-wt/feat", Branch: "feat/fast", Dirty: true, Additions: 5, Deletions: 2, ChangedFiles: 1},
		}
		mock.mu.Lock()
		mock.branches = map[string][]protocol.BranchRef{
			"proj-emb": {{Name: "main", Current: true, IsDefault: true, WorktreeID: "wt-main", WorktreePath: "/repo"}},
		}
		mock.onPeerList = func(p protocol.PeerListParams) (protocol.PeerListResult, *protocol.RPCError) {
			return protocol.PeerListResult{ProjectID: p.ProjectID}, nil
		}
		mock.onProjectOpen = func(rootPath, name string) (any, *protocol.RPCError) {
			return struct {
				protocol.Project
				Worktrees []protocol.WorktreeInfo `json:"worktrees"`
			}{
				Project: protocol.Project{
					ID:            "proj-emb",
					HostID:        "host-op",
					Name:          name,
					RootPath:      rootPath,
					DefaultBranch: "main",
				},
				Worktrees: wantWTs,
			}, nil
		}
		mock.mu.Unlock()

		proj, err := pool.OpenProject(ctx, "host-op", "/repo", "repo")
		if err != nil {
			t.Fatalf("OpenProject (embedded): %v", err)
		}
		if proj.ID != "proj-emb" {
			t.Fatalf("proj.ID = %q, want proj-emb", proj.ID)
		}

		snap := pool.Snapshot()
		gotWTs := snap.Worktrees["proj-emb"]
		if len(gotWTs) != 2 || gotWTs[0].ID != "wt-main" || gotWTs[1].ID != "wt-feat" || gotWTs[1].Additions != 5 {
			t.Fatalf("expected inline worktrees to be projected, got %+v", gotWTs)
		}
		if len(snap.Branches["proj-emb"]) != 1 || snap.Branches["proj-emb"][0].Name != "main" {
			t.Fatalf("expected concurrent branches sync to project main, got %+v", snap.Branches["proj-emb"])
		}
	})

	t.Run("WrappedProjectAndWorktrees", func(t *testing.T) {
		wantWTs := []protocol.WorktreeInfo{
			{ID: "wt-wrap-main", ProjectID: "proj-wrap", Name: "wrap", Path: "/wrap", Branch: "main", IsMain: true},
		}
		mock.mu.Lock()
		mock.onProjectOpen = func(rootPath, name string) (any, *protocol.RPCError) {
			return map[string]any{
				"project": protocol.Project{
					ID:            "proj-wrap",
					HostID:        "host-op",
					Name:          name,
					RootPath:      rootPath,
					DefaultBranch: "main",
				},
				"worktrees": wantWTs,
			}, nil
		}
		mock.mu.Unlock()

		proj, err := pool.OpenProject(ctx, "host-op", "/wrap", "wrap")
		if err != nil {
			t.Fatalf("OpenProject (wrapped): %v", err)
		}
		if proj.ID != "proj-wrap" {
			t.Fatalf("proj.ID = %q, want proj-wrap", proj.ID)
		}
		gotWTs := pool.Snapshot().Worktrees["proj-wrap"]
		if len(gotWTs) != 1 || gotWTs[0].ID != "wt-wrap-main" {
			t.Fatalf("expected wrapped inline worktrees to be projected, got %+v", gotWTs)
		}
	})

	t.Run("BareProjectFallback", func(t *testing.T) {
		mock.mu.Lock()
		mock.onProjectOpen = nil // default mock returns bare protocol.Project
		mock.mu.Unlock()

		proj, err := pool.OpenProject(ctx, "host-op", "/bare", "bare")
		if err != nil {
			t.Fatalf("OpenProject (bare): %v", err)
		}
		if proj.ID != "proj-1" || proj.Name != "bare" {
			t.Fatalf("unexpected bare project result: %+v", proj)
		}
		snap := pool.Snapshot()
		foundBare := false
		for _, p := range snap.Projects {
			if p.ID == "proj-1" {
				foundBare = true
				break
			}
		}
		if !foundBare {
			t.Fatalf("expected bare project proj-1 in snapshot, got %+v", snap.Projects)
		}
		if _, hasWT := snap.Worktrees["proj-1"]; hasWT {
			t.Fatalf("did not expect worktrees entry when bare project omits worktrees, got %+v", snap.Worktrees["proj-1"])
		}
	})

	t.Run("PrependsNewProjectWithAuthoritativeProjectsList", func(t *testing.T) {
		mock.mu.Lock()
		mock.onProjectOpen = func(rootPath, name string) (any, *protocol.RPCError) {
			newProj := protocol.Project{
				ID:            "proj-zz-top",
				HostID:        "host-op",
				Name:          name,
				RootPath:      rootPath,
				DefaultBranch: "main",
				SortOrder:     1,
			}
			return struct {
				protocol.Project
				Worktrees []protocol.WorktreeInfo `json:"worktrees"`
				Projects  []protocol.Project      `json:"projects"`
			}{
				Project: newProj,
				Projects: []protocol.Project{
					newProj,
					{ID: "proj-1", HostID: "host-op", Name: "bare", RootPath: "/bare", SortOrder: 2},
					{ID: "proj-emb", HostID: "host-op", Name: "repo", RootPath: "/repo", SortOrder: 3},
					{ID: "proj-wrap", HostID: "host-op", Name: "wrap", RootPath: "/wrap", SortOrder: 4},
				},
			}, nil
		}
		mock.mu.Unlock()

		proj, err := pool.OpenProject(ctx, "host-op", "/zz-top", "zz-top")
		if err != nil {
			t.Fatalf("OpenProject (prepend): %v", err)
		}
		if proj.ID != "proj-zz-top" || proj.SortOrder != 1 {
			t.Fatalf("unexpected prepended project: %+v", proj)
		}
		snap := pool.Snapshot()
		wantIDs := []string{"proj-zz-top", "proj-1", "proj-emb", "proj-wrap"}
		if len(snap.Projects) != len(wantIDs) {
			t.Fatalf("len(snap.Projects) = %d, want %d (%+v)", len(snap.Projects), len(wantIDs), snap.Projects)
		}
		for i, wantID := range wantIDs {
			if snap.Projects[i].ID != wantID || snap.Projects[i].SortOrder != i+1 {
				t.Fatalf("snap.Projects[%d] = (%s, sort=%d), want (%s, sort=%d)",
					i, snap.Projects[i].ID, snap.Projects[i].SortOrder, wantID, i+1)
			}
		}
	})
}
