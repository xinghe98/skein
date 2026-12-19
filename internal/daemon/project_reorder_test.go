package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestProjectReorderRPCAndBroadcastIntegration(t *testing.T) {
	srv, _ := startIconTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Create 4 plain folder workspaces (fast, no git subprocess overhead).
	dirA := filepath.Join(t.TempDir(), "alpha")
	dirB := filepath.Join(t.TempDir(), "beta")
	dirC := filepath.Join(t.TempDir(), "gamma")
	dirD := filepath.Join(t.TempDir(), "delta")
	for _, d := range []string{dirA, dirB, dirC, dirD} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	client1 := dialIconTestRPC(t, ctx, srv)

	// Second connected client verifies live NotifyProjectsReordered broadcast.
	conn2, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       srv.LocalToken(),
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial conn2: %v", err)
	}
	reorderedCh := make(chan protocol.ProjectsReorderedPayload, 4)
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for {
			raw, rErr := conn2.ReadFrame(context.Background())
			if rErr != nil {
				return
			}
			var frame iconTestWireFrame
			if json.Unmarshal(raw, &frame) != nil {
				continue
			}
			if frame.Method == protocol.NotifyProjectsReordered {
				var payload protocol.ProjectsReorderedPayload
				if json.Unmarshal(frame.Params, &payload) == nil {
					select {
					case reorderedCh <- payload:
					default:
					}
				}
			}
		}
	}()
	defer func() {
		_ = conn2.Close()
		<-doneCh
	}()

	openProj := func(path, name string) protocol.Project {
		var res ProjectOpenResult
		if err := client1.Call(ctx, protocol.MethodProjectOpen, ProjectOpenParams{Path: path, Name: name}, &res); err != nil {
			t.Fatalf("project.open(%s): %v", name, err)
		}
		return res.Project
	}

	pA := openProj(dirA, "Alpha")
	pB := openProj(dirB, "Beta")
	pC := openProj(dirC, "Gamma")

	// Empty project_ids must be rejected with ERR_INVALID_PARAMS.
	if err := client1.Call(ctx, protocol.MethodProjectReorder, protocol.ProjectReorderParams{}, nil); err == nil {
		t.Fatalf("expected error for empty project_ids")
	}

	// Reorder to [Gamma, Alpha, Beta].
	var reordered []protocol.Project
	if err := client1.Call(ctx, protocol.MethodProjectReorder, protocol.ProjectReorderParams{
		ProjectIDs: []string{pC.ID, pA.ID, pB.ID},
	}, &reordered); err != nil {
		t.Fatalf("project.reorder: %v", err)
	}
	wantOrder := []string{pC.ID, pA.ID, pB.ID}
	if len(reordered) != 3 {
		t.Fatalf("len(reordered) = %d, want 3", len(reordered))
	}
	for i, wantID := range wantOrder {
		if reordered[i].ID != wantID || reordered[i].SortOrder != i+1 {
			t.Fatalf("reordered[%d] = (%s, sort=%d), want (%s, sort=%d)",
				i, reordered[i].ID, reordered[i].SortOrder, wantID, i+1)
		}
	}

	// Second client must receive live projects.reordered broadcast with matching order.
	select {
	case pushed := <-reorderedCh:
		if len(pushed.Projects) != 3 || pushed.Projects[0].ID != pC.ID || pushed.Projects[1].ID != pA.ID || pushed.Projects[2].ID != pB.ID {
			t.Fatalf("unexpected projects.reordered broadcast: %+v", pushed)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for projects.reordered broadcast")
	}

	// Reopening an existing project preserves its manual sort_order.
	reopenedA := openProj(dirA, "Alpha")
	if reopenedA.SortOrder != 2 {
		t.Fatalf("reopened Alpha SortOrder = %d, want 2", reopenedA.SortOrder)
	}

	// Opening a brand-new project after manual ordering appends it at maxSortOrder+1 (=4).
	pD := openProj(dirD, "Delta")
	if pD.SortOrder != 4 {
		t.Fatalf("new project Delta SortOrder = %d, want 4", pD.SortOrder)
	}

	var listed []protocol.Project
	if err := client1.Call(ctx, protocol.MethodProjectList, map[string]any{}, &listed); err != nil {
		t.Fatalf("project.list: %v", err)
	}
	wantAll := []string{pC.ID, pA.ID, pB.ID, pD.ID}
	if len(listed) != len(wantAll) {
		t.Fatalf("len(listed) = %d, want %d", len(listed), len(wantAll))
	}
	for i, wantID := range wantAll {
		if listed[i].ID != wantID || listed[i].SortOrder != i+1 {
			t.Fatalf("listed[%d] = (%s, sort=%d), want (%s, sort=%d)",
				i, listed[i].ID, listed[i].SortOrder, wantID, i+1)
		}
	}
}
