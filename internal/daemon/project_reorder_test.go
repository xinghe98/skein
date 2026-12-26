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
	reorderedCh := make(chan protocol.ProjectsReorderedPayload, 16)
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

	waitReorderBroadcast := func(wantIDs []string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case pushed := <-reorderedCh:
				if len(pushed.Projects) != len(wantIDs) {
					continue
				}
				matched := true
				for i, wantID := range wantIDs {
					if pushed.Projects[i].ID != wantID || pushed.Projects[i].SortOrder != i+1 {
						matched = false
						break
					}
				}
				if matched {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for projects.reordered broadcast with order %v", wantIDs)
			}
		}
	}

	openProj := func(path, name string) ProjectOpenResult {
		var res ProjectOpenResult
		if err := client1.Call(ctx, protocol.MethodProjectOpen, ProjectOpenParams{Path: path, Name: name}, &res); err != nil {
			t.Fatalf("project.open(%s): %v", name, err)
		}
		return res
	}

	pA := openProj(dirA, "Alpha").Project
	waitReorderBroadcast([]string{pA.ID})
	pB := openProj(dirB, "Beta").Project
	waitReorderBroadcast([]string{pB.ID, pA.ID})
	resC := openProj(dirC, "Gamma")
	pC := resC.Project
	if pC.SortOrder != 1 || len(resC.Projects) != 3 ||
		resC.Projects[0].ID != pC.ID || resC.Projects[1].ID != pB.ID || resC.Projects[2].ID != pA.ID {
		t.Fatalf("opening Gamma must prepend ahead of Beta and Alpha: proj=%+v projects=%+v", pC, resC.Projects)
	}
	waitReorderBroadcast([]string{pC.ID, pB.ID, pA.ID})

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
	waitReorderBroadcast(wantOrder)

	// Reopening an existing project preserves its manual sort_order.
	reopenedRes := openProj(dirA, "Alpha")
	if reopenedRes.Project.SortOrder != 2 || len(reopenedRes.Projects) != 0 {
		t.Fatalf("reopened Alpha = (sort=%d, projects=%d), want (sort=2, projects=0)",
			reopenedRes.Project.SortOrder, len(reopenedRes.Projects))
	}

	// Opening a brand-new project prepends it at sort_order=1 and shifts existing projects behind it.
	resD := openProj(dirD, "Delta")
	pD := resD.Project
	if pD.SortOrder != 1 {
		t.Fatalf("new project Delta SortOrder = %d, want 1", pD.SortOrder)
	}
	wantAll := []string{pD.ID, pC.ID, pA.ID, pB.ID}
	if len(resD.Projects) != len(wantAll) {
		t.Fatalf("len(resD.Projects) = %d, want %d", len(resD.Projects), len(wantAll))
	}
	for i, wantID := range wantAll {
		if resD.Projects[i].ID != wantID || resD.Projects[i].SortOrder != i+1 {
			t.Fatalf("resD.Projects[%d] = (%s, sort=%d), want (%s, sort=%d)",
				i, resD.Projects[i].ID, resD.Projects[i].SortOrder, wantID, i+1)
		}
	}
	waitReorderBroadcast(wantAll)

	var listed []protocol.Project
	if err := client1.Call(ctx, protocol.MethodProjectList, map[string]any{}, &listed); err != nil {
		t.Fatalf("project.list: %v", err)
	}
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
