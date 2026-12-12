package client_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPoolArchiveListAndReactivateKeepsSnapshotActiveOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-arch", "arch-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-arch",
		Name:    "arch-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-arch"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	proj, err := pool.OpenProject(ctx, "host-arch", "/repo/arch", "arch")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	s1, err := pool.CreateSession(ctx, "host-arch", protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Active Session",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession s1: %v", err)
	}
	s2, err := pool.CreateSession(ctx, "host-arch", protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Archived Session",
		Harness:   protocol.HarnessOMP,
	})
	if err != nil {
		t.Fatalf("CreateSession s2: %v", err)
	}

	// Archive s2: removed from active StateSnapshot.Sessions.
	if err := pool.ArchiveSession(ctx, "host-arch", s2.ID, true); err != nil {
		t.Fatalf("ArchiveSession(true): %v", err)
	}
	snap := pool.Snapshot()
	if _, ok := snap.Sessions[s2.ID]; ok {
		t.Fatalf("expected archived session %q absent from StateSnapshot.Sessions", s2.ID)
	}
	if _, ok := snap.Sessions[s1.ID]; !ok {
		t.Fatalf("expected active session %q still in StateSnapshot.Sessions", s1.ID)
	}

	// ListSessions(..., includeArchived=true) returns s2 with Archived=true
	// WITHOUT polluting StateSnapshot.Sessions!
	all, err := pool.ListSessions(ctx, "host-arch", "", true)
	if err != nil {
		t.Fatalf("ListSessions(includeArchived=true): %v", err)
	}
	var foundArchived bool
	for _, s := range all {
		if s.ID == s2.ID {
			foundArchived = s.Archived
		}
	}
	if !foundArchived {
		t.Fatalf("expected ListSessions(includeArchived=true) to return %q with Archived=true, got %+v", s2.ID, all)
	}
	if _, polluted := pool.Snapshot().Sessions[s2.ID]; polluted {
		t.Fatalf("ListSessions(includeArchived=true) must NOT insert archived session %q into StateSnapshot.Sessions", s2.ID)
	}

	// Reactivating s2 (ArchiveSession(..., false)) restores it immediately into StateSnapshot.Sessions!
	if err := pool.ArchiveSession(ctx, "host-arch", s2.ID, false); err != nil {
		t.Fatalf("ArchiveSession(false): %v", err)
	}
	snapAfterRestore := pool.Snapshot()
	restored, ok := snapAfterRestore.Sessions[s2.ID]
	if !ok {
		t.Fatalf("expected reactivated session %q back in StateSnapshot.Sessions", s2.ID)
	}
	if restored.Archived {
		t.Fatalf("expected reactivated session %q to have Archived=false", s2.ID)
	}
}
