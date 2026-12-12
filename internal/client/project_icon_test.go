package client_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPoolNotifyProjectUpdatedUpdatesAndClearsIcon(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const (
		canonicalHostID = "host-icon-remote"
		token           = "project-icon-notify-token"
		samplePNG       = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
		sampleHash      = "sha256-sample-icon-hash-001"
		sampleSource    = "favicon.png"
	)

	// Mock server reports a different self HostID ("local") so we verify canonical host scoping.
	mock := newMockDaemonServer("local", "remote-dev", token, nil)
	mock.projects["proj-logo"] = protocol.Project{
		ID:            "proj-logo",
		HostID:        "local",
		Name:          "nebula",
		RootPath:      "/workspace/nebula",
		DefaultBranch: "main",
	}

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

	findProj := func(snap client.StateSnapshot, id string) (protocol.Project, bool) {
		for _, p := range snap.Projects {
			if p.ID == id {
				return p, true
			}
		}
		return protocol.Project{}, false
	}

	initial, ok := findProj(pool.Snapshot(), "proj-logo")
	if !ok {
		t.Fatalf("initial snapshot missing proj-logo")
	}
	if initial.HostID != canonicalHostID {
		t.Fatalf("initial HostID = %q, want %q", initial.HostID, canonicalHostID)
	}
	if initial.IconHash != "" || initial.IconPNGBase64 != "" || initial.IconSource != "" {
		t.Fatalf("expected empty initial icon fields, got %+v", initial)
	}

	subCh := make(chan struct{}, 16)
	unsub := pool.Subscribe(func() {
		select {
		case subCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	drainSub := func() {
		for {
			select {
			case <-subCh:
			default:
				return
			}
		}
	}

	waitSub := func(desc string, cond func(client.StateSnapshot) bool) client.StateSnapshot {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			snap := pool.Snapshot()
			if cond(snap) {
				return snap
			}
			select {
			case <-subCh:
			case <-deadline:
				t.Fatalf("timed out waiting for %s; snapshot projects=%+v", desc, pool.Snapshot().Projects)
			}
		}
	}

	// 1. Live push with populated icon must update Snapshot().Projects, scope HostID canonically, and notify subscribers.
	drainSub()
	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:            "proj-logo",
			HostID:        "local", // server's self ID; Pool must rewrite to canonicalHostID
			Name:          "nebula",
			RootPath:      "/workspace/nebula",
			DefaultBranch: "main",
			IconPNGBase64: samplePNG,
			IconHash:      sampleHash,
			IconSource:    sampleSource,
		},
	})

	snap := waitSub("project icon populated via NotifyProjectUpdated", func(s client.StateSnapshot) bool {
		p, found := findProj(s, "proj-logo")
		return found && p.IconHash == sampleHash && p.IconPNGBase64 == samplePNG && p.IconSource == sampleSource
	})
	got, _ := findProj(snap, "proj-logo")
	if got.HostID != canonicalHostID {
		t.Fatalf("updated project HostID = %q, want canonical %q", got.HostID, canonicalHostID)
	}

	// 2. Live push clearing icon fields must clear IconPNGBase64 / IconHash / IconSource in Snapshot().Projects.
	drainSub()
	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:            "proj-logo",
			HostID:        "local",
			Name:          "nebula",
			RootPath:      "/workspace/nebula",
			DefaultBranch: "main",
		},
	})

	snap = waitSub("project icon cleared via NotifyProjectUpdated", func(s client.StateSnapshot) bool {
		p, found := findProj(s, "proj-logo")
		return found && p.IconHash == "" && p.IconPNGBase64 == "" && p.IconSource == ""
	})
	got, _ = findProj(snap, "proj-logo")
	if got.HostID != canonicalHostID {
		t.Fatalf("cleared project HostID = %q, want canonical %q", got.HostID, canonicalHostID)
	}

	// 3. Notification with empty project ID must be ignored without polluting Snapshot().Projects.
	drainSub()
	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:            "",
			Name:          "ghost",
			IconPNGBase64: samplePNG,
			IconHash:      "ghost-hash",
		},
	})
	// Push a valid newly created project afterwards as a fence so we know the empty-ID frame was processed.
	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:            "proj-new",
			HostID:        "local",
			Name:          "aurora",
			RootPath:      "/workspace/aurora",
			DefaultBranch: "main",
			IconPNGBase64: samplePNG,
			IconHash:      "aurora-hash",
			IconSource:    "logo.png",
		},
	})

	snap = waitSub("newly pushed project proj-new", func(s client.StateSnapshot) bool {
		p, found := findProj(s, "proj-new")
		return found && p.IconHash == "aurora-hash"
	})
	if _, hasEmpty := findProj(snap, ""); hasEmpty {
		t.Fatalf("empty project ID must be ignored; projects=%+v", snap.Projects)
	}
	newProj, _ := findProj(snap, "proj-new")
	if newProj.HostID != canonicalHostID {
		t.Fatalf("new project HostID = %q, want canonical %q", newProj.HostID, canonicalHostID)
	}
}
