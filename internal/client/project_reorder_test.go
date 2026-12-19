package client_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestProjectManualSortOrderHelpersAndGrouping(t *testing.T) {
	projects := []protocol.Project{
		{ID: "proj-b", HostID: "host-a", Name: "Beta", SortOrder: 0},
		{ID: "proj-a", HostID: "host-a", Name: "Alpha", SortOrder: 2},
		{ID: "proj-c", HostID: "host-a", Name: "Gamma", SortOrder: 1},
		{ID: "proj-r2", HostID: "host-b", Name: "Remote2", SortOrder: 1},
		{ID: "proj-r1", HostID: "host-b", Name: "Remote1", SortOrder: 0},
	}
	client.SortProjectsForDisplay(projects)
	gotIDs := make([]string, len(projects))
	for i, p := range projects {
		gotIDs[i] = p.ID
	}
	wantIDs := []string{"proj-c", "proj-a", "proj-b", "proj-r2", "proj-r1"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("SortProjectsForDisplay = %v, want %v", gotIDs, wantIDs)
	}

	// GroupSessions in Projects mode respects manual SortOrder.
	snap := client.StateSnapshot{
		Projects: []protocol.Project{
			{ID: "proj-a", HostID: "host-a", Name: "Alpha", SortOrder: 3},
			{ID: "proj-b", HostID: "host-a", Name: "Beta", SortOrder: 1},
			{ID: "proj-c", HostID: "host-a", Name: "Gamma", SortOrder: 2},
		},
	}
	groups := client.GroupSessions(snap, client.SidebarGroupProjects, client.SidebarSortUpdated, "")
	if len(groups) != 3 || groups[0].ProjectID != "proj-b" || groups[1].ProjectID != "proj-c" || groups[2].ProjectID != "proj-a" {
		t.Fatalf("GroupSessions project order = %+v, want [proj-b, proj-c, proj-a]", groups)
	}

	// ReorderProjectIDs basic & clamping checks.
	if got := client.ReorderProjectIDs([]string{"a", "b", "c"}, 2, 0); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("ReorderProjectIDs(2->0) = %v", got)
	}
	if got := client.ReorderProjectIDs([]string{"a", "b", "c"}, 1, 1); got != nil {
		t.Fatalf("ReorderProjectIDs no-op = %v, want nil", got)
	}

	// ReorderVisibleProjectIDs preserves filtered-out projects on the same host.
	full := []string{"a", "b", "c", "d", "e"}
	visible := []string{"a", "d", "e"}
	if got := client.ReorderVisibleProjectIDs(full, visible, "e", "a", false); !reflect.DeepEqual(got, []string{"e", "a", "b", "c", "d"}) {
		t.Fatalf("ReorderVisibleProjectIDs(e before a) = %v", got)
	}
	if got := client.ReorderVisibleProjectIDs(full, visible, "a", "e", true); !reflect.DeepEqual(got, []string{"b", "c", "d", "e", "a"}) {
		t.Fatalf("ReorderVisibleProjectIDs(a after e) = %v", got)
	}
	if got := client.ReorderVisibleProjectIDs(full, visible, "a", "b", false); got != nil {
		t.Fatalf("ReorderVisibleProjectIDs no-op = %v, want nil", got)
	}
}

func TestPoolReorderProjectsAndLiveNotification(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const (
		canonicalHostID = "host-order-remote"
		token           = "project-order-token"
	)

	mock := newMockDaemonServer("local", "remote-dev", token, nil)
	mock.projects["proj-a"] = protocol.Project{ID: "proj-a", HostID: "local", Name: "Alpha", RootPath: "/w/a"}
	mock.projects["proj-b"] = protocol.Project{ID: "proj-b", HostID: "local", Name: "Beta", RootPath: "/w/b"}
	mock.projects["proj-c"] = protocol.Project{ID: "proj-c", HostID: "local", Name: "Gamma", RootPath: "/w/c"}

	httpSrv := startMockHTTPServer(t, mock)
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      canonicalHostID,
		Name:    "remote-dev",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, canonicalHostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListProjects(ctx, canonicalHostID); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}

	// 1. ReorderProjects RPC updates snapshot projection and GroupedSessions immediately.
	list, err := pool.ReorderProjects(ctx, canonicalHostID, []string{"proj-c", "proj-a", "proj-b"})
	if err != nil {
		t.Fatalf("ReorderProjects: %v", err)
	}
	if len(list) != 3 || list[0].ID != "proj-c" || list[0].HostID != canonicalHostID {
		t.Fatalf("unexpected ReorderProjects result: %+v", list)
	}
	snap := pool.Snapshot()
	if len(snap.Projects) != 3 || snap.Projects[0].ID != "proj-c" || snap.Projects[1].ID != "proj-a" || snap.Projects[2].ID != "proj-b" {
		t.Fatalf("snapshot projects order = %+v, want [proj-c, proj-a, proj-b]", snap.Projects)
	}

	// 2. Partial NotifyProjectUpdated without SortOrder must preserve manual SortOrder.
	subCh := make(chan struct{}, 16)
	unsub := pool.Subscribe(func() {
		select {
		case subCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:        "proj-c",
			HostID:    "local",
			Name:      "Gamma",
			RootPath:  "/w/c",
			IconHash:  "hash-1",
			SortOrder: 0,
		},
	})
	deadline := time.After(3 * time.Second)
	for {
		s := pool.Snapshot()
		if len(s.Projects) == 3 && s.Projects[0].ID == "proj-c" && s.Projects[0].IconHash == "hash-1" {
			if s.Projects[0].SortOrder != 1 {
				t.Fatalf("partial NotifyProjectUpdated clobbered SortOrder: got %d, want 1", s.Projects[0].SortOrder)
			}
			break
		}
		select {
		case <-subCh:
		case <-deadline:
			t.Fatalf("timed out waiting for NotifyProjectUpdated")
		}
	}

	// 3. Live NotifyProjectsReordered from another device updates local projection atomically.
	mock.broadcastNotification(protocol.NotifyProjectsReordered, protocol.ProjectsReorderedPayload{
		HostID: "local",
		Projects: []protocol.Project{
			{ID: "proj-b", HostID: "local", Name: "Beta", RootPath: "/w/b", SortOrder: 1},
			{ID: "proj-c", HostID: "local", Name: "Gamma", RootPath: "/w/c", SortOrder: 2},
			{ID: "proj-a", HostID: "local", Name: "Alpha", RootPath: "/w/a", SortOrder: 3},
		},
	})
	deadline2 := time.After(3 * time.Second)
	for {
		s := pool.Snapshot()
		if len(s.Projects) == 3 && s.Projects[0].ID == "proj-b" && s.Projects[1].ID == "proj-c" && s.Projects[2].ID == "proj-a" {
			// Verify icon on proj-c was also preserved even when broadcast omitted icon fields.
			if s.Projects[1].IconHash != "hash-1" {
				t.Fatalf("NotifyProjectsReordered clobbered proj-c icon: %+v", s.Projects[1])
			}
			break
		}
		select {
		case <-subCh:
		case <-deadline2:
			t.Fatalf("timed out waiting for NotifyProjectsReordered; got %+v", pool.Snapshot().Projects)
		}
	}
}
