package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func makeProjectReorderTestApp(t *testing.T) *App {
	t.Helper()
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	t.Cleanup(app.Close)

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	app.hosts = []client.HostState{
		{
			Host:  protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal, Connected: true},
			Phase: client.PhaseLive,
		},
	}
	app.projects = []*projectGroup{
		{
			ID:          "proj-a",
			HostID:      "host-local",
			Name:        "Alpha",
			HostCapsule: "local",
			Threads: []*threadItem{
				{
					ID: "sess-a1", ProjectID: "proj-a", ProjectName: "Alpha",
					HostID: "host-local", HostCapsule: "local", Title: "Alpha task",
					Status: protocol.SessionIdle, CreatedAt: now.Add(-3 * time.Minute), UpdatedAt: now.Add(-3 * time.Minute),
				},
			},
		},
		{
			ID:          "proj-b",
			HostID:      "host-local",
			Name:        "Beta",
			HostCapsule: "local",
			Threads: []*threadItem{
				{
					ID: "sess-b1", ProjectID: "proj-b", ProjectName: "Beta",
					HostID: "host-local", HostCapsule: "local", Title: "Hidden middle task",
					Status: protocol.SessionIdle, CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
				},
			},
		},
		{
			ID:          "proj-c",
			HostID:      "host-local",
			Name:        "Gamma",
			HostCapsule: "local",
			Threads: []*threadItem{
				{
					ID: "sess-c1", ProjectID: "proj-c", ProjectName: "Gamma",
					HostID: "host-local", HostCapsule: "local", Title: "Alpha second task",
					Status: protocol.SessionIdle, CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
				},
			},
		},
	}
	app.sidebarView = string(client.SidebarGroupProjects)
	app.sidebarSort = string(client.SidebarSortManual)
	app.selectedProjectID = "proj-b"
	app.selectedProjIdx = 1
	app.activeThreadID = "sess-b1"
	app.rebuildFlatThreads()
	app.notifySidebar()
	return app
}

func TestProjectReorderRelativeAndSearchPreservation(t *testing.T) {
	app := makeProjectReorderTestApp(t)

	// 1. Insert before: drag proj-c before proj-a -> [proj-c, proj-a, proj-b]
	if !app.reorderProjectRelative("host-local", "proj-c", "proj-a", false) {
		t.Fatal("expected reorderProjectRelative(proj-c before proj-a) to succeed")
	}
	want := []string{"proj-c", "proj-a", "proj-b"}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, want) {
		t.Fatalf("order after before-insert = %v, want %v", got, want)
	}
	for i, id := range want {
		if pg := app.projectByID(id); pg == nil || pg.SortOrder != i+1 {
			t.Fatalf("project %s SortOrder = %v, want %d", id, pg, i+1)
		}
	}
	if app.selectedProjectID != "proj-b" || app.selectedProjIdx != 2 {
		t.Fatalf("selectedProject tracking drifted: id=%q idx=%d, want proj-b / 2", app.selectedProjectID, app.selectedProjIdx)
	}
	if gotThreads := threadIDsOf(app.flatThreads); !slices.Equal(gotThreads, []string{"sess-c1", "sess-a1", "sess-b1"}) {
		t.Fatalf("flatThreads order = %v, want [sess-c1 sess-a1 sess-b1]", gotThreads)
	}

	// 2. Insert after: drag proj-c after proj-a -> [proj-a, proj-c, proj-b]
	if !app.reorderProjectRelative("host-local", "proj-c", "proj-a", true) {
		t.Fatal("expected reorderProjectRelative(proj-c after proj-a) to succeed")
	}
	wantAfter := []string{"proj-a", "proj-c", "proj-b"}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, wantAfter) {
		t.Fatalf("order after after-insert = %v, want %v", got, wantAfter)
	}

	// 3. No-op moves return false.
	if app.reorderProjectRelative("host-local", "proj-a", "proj-a", false) {
		t.Fatal("expected self-drop to be no-op")
	}
	if app.reorderProjectRelative("host-local", "proj-a", "proj-c", false) {
		t.Fatal("expected dropping immediately before next sibling to be no-op")
	}
	if app.reorderProjectRelative("host-local", "proj-c", "proj-a", true) {
		t.Fatal("expected dropping immediately after prev sibling to be no-op")
	}

	// 4. Cross-host drops are rejected without mutating either host.
	app.projects = append(app.projects,
		&projectGroup{ID: "proj-r1", HostID: "host-remote", Name: "Remote1", HostCapsule: "remote"},
		&projectGroup{ID: "proj-r2", HostID: "host-remote", Name: "Remote2", HostCapsule: "remote"},
	)
	sortProjectGroupsForDisplay(app.projects)
	if app.reorderProjectRelative("host-local", "proj-r1", "proj-a", false) {
		t.Fatal("expected cross-host drag (remote -> local) to be rejected")
	}
	if app.reorderProjectRelative("host-remote", "proj-a", "proj-r1", true) {
		t.Fatal("expected cross-host drag (local -> remote) to be rejected")
	}
	if !app.reorderProjectRelative("host-remote", "proj-r2", "proj-r1", false) {
		t.Fatal("expected same-host reorder on host-remote to succeed")
	}
	if got := app.hostProjectIDsInOrder("host-remote"); !slices.Equal(got, []string{"proj-r2", "proj-r1"}) {
		t.Fatalf("host-remote order = %v, want [proj-r2 proj-r1]", got)
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, wantAfter) {
		t.Fatalf("host-local order unexpectedly changed: %v, want %v", got, wantAfter)
	}

	// 5. Reordering while a search query filters out middle project preserves it.
	// Reset host-local to [proj-a, proj-b, proj-c] where proj-b does not match "alpha".
	app.projectByID("proj-a").SortOrder = 1
	app.projectByID("proj-b").SortOrder = 2
	app.projectByID("proj-c").SortOrder = 3
	sortProjectGroupsForDisplay(app.projects)
	app.sidebarQuery.Set("alpha")
	app.rebuildFlatThreads()
	if got := threadIDsOf(app.flatThreads); !slices.Equal(got, []string{"sess-a1", "sess-c1"}) {
		t.Fatalf("filtered flatThreads = %v, want [sess-a1 sess-c1]", got)
	}
	if !app.reorderProjectRelative("host-local", "proj-c", "proj-a", false) {
		t.Fatal("expected filtered reorder (proj-c before proj-a) to succeed")
	}
	wantPreserved := []string{"proj-c", "proj-a", "proj-b"}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, wantPreserved) {
		t.Fatalf("order after filtered reorder = %v, want %v (proj-b must be preserved)", got, wantPreserved)
	}
	if pgB := app.projectByID("proj-b"); pgB == nil || pgB.SortOrder != 3 {
		t.Fatalf("filtered-out proj-b SortOrder = %v, want 3", pgB)
	}
}

func TestProjectReorderMoveByDeltaAndMoveToTop(t *testing.T) {
	app := makeProjectReorderTestApp(t)

	// Boundary clamping & zero delta -> no-op.
	if app.moveProjectByDelta("proj-a", -1) {
		t.Fatal("expected moveProjectByDelta(first, -1) to be no-op")
	}
	if app.moveProjectByDelta("proj-c", 1) {
		t.Fatal("expected moveProjectByDelta(last, +1) to be no-op")
	}
	if app.moveProjectByDelta("proj-b", 0) {
		t.Fatal("expected moveProjectByDelta(delta=0) to be no-op")
	}
	if app.moveProjectToTop("proj-a") {
		t.Fatal("expected moveProjectToTop(already first) to be no-op")
	}

	// Move middle project up.
	if !app.moveProjectByDelta("proj-b", -1) {
		t.Fatal("expected moveProjectByDelta(proj-b, -1) to succeed")
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-b", "proj-a", "proj-c"}) {
		t.Fatalf("after move up: %v, want [proj-b proj-a proj-c]", got)
	}
	if app.selectedProjIdx != 0 || app.selectedProjectID != "proj-b" {
		t.Fatalf("selectedProjIdx = %d (%s), want 0 (proj-b)", app.selectedProjIdx, app.selectedProjectID)
	}

	// Move down with oversized delta clamps cleanly to last index.
	if !app.moveProjectByDelta("proj-b", 10) {
		t.Fatal("expected moveProjectByDelta(proj-b, 10) to clamp to last")
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-a", "proj-c", "proj-b"}) {
		t.Fatalf("after clamped move down: %v, want [proj-a proj-c proj-b]", got)
	}
	if app.selectedProjIdx != 2 || app.selectedProjectID != "proj-b" {
		t.Fatalf("selectedProjIdx = %d (%s), want 2 (proj-b)", app.selectedProjIdx, app.selectedProjectID)
	}

	// Move last project to top.
	if !app.moveProjectToTop("proj-b") {
		t.Fatal("expected moveProjectToTop(proj-b) to succeed")
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-b", "proj-a", "proj-c"}) {
		t.Fatalf("after moveProjectToTop: %v, want [proj-b proj-a proj-c]", got)
	}
}

func TestProjectReorderActionRegistry(t *testing.T) {
	app := makeProjectReorderTestApp(t)
	reg := app.vim.Registry()

	// Verify localized descriptions in en-US and zh-CN.
	if got, want := app.localizedActionDesc(actionProjectMoveUp, ""), app.msgs().ProjectActionMoveUp(); got != want || got == "" {
		t.Fatalf("en-US localizedActionDesc(%s) = %q, want %q", actionProjectMoveUp, got, want)
	}
	if got, want := app.localizedActionDesc(actionProjectMoveDown, ""), app.msgs().ProjectActionMoveDown(); got != want || got == "" {
		t.Fatalf("en-US localizedActionDesc(%s) = %q, want %q", actionProjectMoveDown, got, want)
	}
	app.localeOverride = "zh-CN"
	if got, want := app.localizedActionDesc(actionProjectMoveUp, ""), app.msgs().ProjectActionMoveUp(); got != want || got == "" {
		t.Fatalf("zh-CN localizedActionDesc(%s) = %q, want %q", actionProjectMoveUp, got, want)
	}
	app.localeOverride = "en-US"

	// Active thread is sess-b1 in proj-b; sidebarView is projects.
	if err := reg.Execute(actionProjectMoveUp, nil); err != nil {
		t.Fatalf("Execute(%s): %v", actionProjectMoveUp, err)
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-b", "proj-a", "proj-c"}) {
		t.Fatalf("after %s: %v, want [proj-b proj-a proj-c]", actionProjectMoveUp, got)
	}

	if err := reg.Execute(actionProjectMoveDown, nil); err != nil {
		t.Fatalf("Execute(%s): %v", actionProjectMoveDown, err)
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-a", "proj-b", "proj-c"}) {
		t.Fatalf("after %s: %v, want [proj-a proj-b proj-c]", actionProjectMoveDown, got)
	}

	// Non-projects sidebar views must ignore project.move_up / project.move_down.
	app.sidebarView = string(client.SidebarGroupAttention)
	if err := reg.Execute(actionProjectMoveUp, nil); err != nil {
		t.Fatalf("Execute(%s) in attention mode: %v", actionProjectMoveUp, err)
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-a", "proj-b", "proj-c"}) {
		t.Fatalf("attention view should not reorder projects: got %v", got)
	}
	app.sidebarView = string(client.SidebarGroupRecent)
	if err := reg.Execute(actionProjectMoveDown, nil); err != nil {
		t.Fatalf("Execute(%s) in recent mode: %v", actionProjectMoveDown, err)
	}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-a", "proj-b", "proj-c"}) {
		t.Fatalf("recent view should not reorder projects: got %v", got)
	}
}

type reorderPipeStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	br  *bufio.Reader
	wmu sync.Mutex
}

func newReorderPipeStream(r *io.PipeReader, w *io.PipeWriter) *reorderPipeStream {
	return &reorderPipeStream{r: r, w: w, br: bufio.NewReader(r)}
}

func (s *reorderPipeStream) ReadFrame(_ context.Context) ([]byte, error) {
	return s.br.ReadBytes('\n')
}

func (s *reorderPipeStream) WriteFrame(_ context.Context, payload []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.w.Write(append(payload, '\n'))
	return err
}

func (s *reorderPipeStream) Close() error {
	_ = s.w.Close()
	return s.r.Close()
}

func (s *reorderPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

type reorderMockDaemon struct {
	mu           sync.Mutex
	hostID       string
	hostName     string
	projects     []protocol.Project
	sessions     []protocol.Session
	reorderCalls [][]string
	failReorder  bool
	srvStream    *reorderPipeStream
	seq          atomic.Uint64
}

func newReorderMockDaemon() *reorderMockDaemon {
	d := &reorderMockDaemon{
		hostID:   "host-reorder",
		hostName: "reorderbox",
	}
	d.seq.Store(1)
	return d
}

func (d *reorderMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *reorderMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := newReorderPipeStream(s2cR, c2sW)
	srv := newReorderPipeStream(c2sR, s2cW)
	d.mu.Lock()
	d.srvStream = srv
	d.mu.Unlock()
	go d.serve(srv)
	return cli, nil
}

func (d *reorderMockDaemon) pushProjectsReordered(projects []protocol.Project) {
	d.mu.Lock()
	st := d.srvStream
	d.projects = append([]protocol.Project(nil), projects...)
	d.mu.Unlock()
	if st == nil {
		return
	}
	d.seq.Add(1)
	notif, err := protocol.NewNotification(protocol.NotifyProjectsReordered, protocol.ProjectsReorderedPayload{
		HostID:   d.hostID,
		Projects: projects,
	})
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = st.WriteFrame(context.Background(), raw)
}

func (d *reorderMockDaemon) serve(st *reorderPipeStream) {
	defer st.Close()
	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}
		sendErr := func(code int, msg string) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error": map[string]any{
					"code":    code,
					"message": msg,
				},
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-reorder",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{CurrentSeq: d.seq.Load()})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			d.mu.Lock()
			out := append([]protocol.Project(nil), d.projects...)
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodProjectReorder:
			var p protocol.ProjectReorderParams
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			d.reorderCalls = append(d.reorderCalls, append([]string(nil), p.ProjectIDs...))
			shouldFail := d.failReorder
			if !shouldFail {
				orderMap := make(map[string]int, len(p.ProjectIDs))
				for i, id := range p.ProjectIDs {
					orderMap[id] = i + 1
				}
				nextOrd := len(p.ProjectIDs) + 1
				for i := range d.projects {
					if ord, ok := orderMap[d.projects[i].ID]; ok {
						d.projects[i].SortOrder = ord
					} else {
						d.projects[i].SortOrder = nextOrd
						nextOrd++
					}
				}
				client.SortProjectsForDisplay(d.projects)
			}
			out := append([]protocol.Project(nil), d.projects...)
			d.mu.Unlock()
			if shouldFail {
				sendErr(-32000, "reorder rejected")
				continue
			}
			sendOK(out)
		case protocol.MethodWorktreeList:
			sendOK([]protocol.WorktreeInfo{})
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			var out []protocol.Session
			for _, sess := range d.sessions {
				if p.ProjectID == "" || sess.ProjectID == p.ProjectID {
					out = append(out, sess)
				}
			}
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func TestProjectReorderPoolSyncAndRollback(t *testing.T) {
	srv := newReorderMockDaemon()
	now := time.Now().UTC()
	srv.projects = []protocol.Project{
		{ID: "proj-a", HostID: srv.hostID, Name: "Alpha", RootPath: "/repo/a", SortOrder: 2},
		{ID: "proj-b", HostID: srv.hostID, Name: "Beta", RootPath: "/repo/b", SortOrder: 0},
		{ID: "proj-c", HostID: srv.hostID, Name: "Gamma", RootPath: "/repo/c", SortOrder: 1},
	}
	srv.sessions = []protocol.Session{
		{ID: "sess-a", ProjectID: "proj-a", HostID: srv.hostID, Title: "Alpha session", Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now},
		{ID: "sess-b", ProjectID: "proj-b", HostID: srv.hostID, Title: "Beta session", Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now},
		{ID: "sess-c", ProjectID: "proj-c", HostID: srv.hostID, Title: "Gamma session", Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	t.Cleanup(func() { _ = pool.Close() })

	if err := pool.AddHost(protocol.HostInfo{
		ID:            srv.hostID,
		Name:          srv.hostName,
		Mode:          protocol.TransportLocal,
		Address:       "mock://" + srv.hostName,
		ZeroTelemetry: true,
	}, "tok-reorder"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	projects, err := pool.ListProjects(ctx, srv.hostID)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	for _, proj := range projects {
		_, _ = pool.ListSessions(ctx, srv.hostID, proj.ID, false)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US", Pool: pool})
	defer app.Close()

	// 1. Initial syncFromPool preserves manual SortOrder (1, 2, then unordered 0).
	wantInit := []string{"proj-c", "proj-a", "proj-b"}
	if got := app.hostProjectIDsInOrder(srv.hostID); !slices.Equal(got, wantInit) {
		t.Fatalf("initial synced project order = %v, want %v", got, wantInit)
	}
	if app.projectByID("proj-c").SortOrder != 1 || app.projectByID("proj-a").SortOrder != 2 || app.projectByID("proj-b").SortOrder != 0 {
		t.Fatalf("unexpected initial SortOrders: c=%d a=%d b=%d",
			app.projectByID("proj-c").SortOrder, app.projectByID("proj-a").SortOrder, app.projectByID("proj-b").SortOrder)
	}

	// 2. projectsListChanged detects SortOrder changes even when ID order stays identical.
	prevSnap := []*projectGroup{{ID: "proj-a", HostID: srv.hostID, SortOrder: 0}}
	nextSnap := []*projectGroup{{ID: "proj-a", HostID: srv.hostID, SortOrder: 1}}
	if !projectsListChanged(prevSnap, nextSnap) {
		t.Fatal("expected projectsListChanged to detect SortOrder change")
	}
	if projectsListChanged(prevSnap, []*projectGroup{{ID: "proj-a", HostID: srv.hostID, SortOrder: 0}}) {
		t.Fatal("expected projectsListChanged to return false for identical groups")
	}

	// 3. Reorder via moveProjectToTop persists through Pool.ReorderProjects.
	if !app.moveProjectToTop("proj-b") {
		t.Fatal("expected moveProjectToTop(proj-b) to succeed")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		nCalls := len(srv.reorderCalls)
		srv.mu.Unlock()
		if nCalls >= 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	app.drainAllAsyncAndSync()

	srv.mu.Lock()
	if len(srv.reorderCalls) != 1 || !slices.Equal(srv.reorderCalls[0], []string{"proj-b", "proj-c", "proj-a"}) {
		t.Fatalf("unexpected ReorderProjects calls: %v", srv.reorderCalls)
	}
	srv.mu.Unlock()
	if got := app.hostProjectIDsInOrder(srv.hostID); !slices.Equal(got, []string{"proj-b", "proj-c", "proj-a"}) {
		t.Fatalf("order after persisted reorder = %v, want [proj-b proj-c proj-a]", got)
	}

	// 4. Failed RPC rolls back optimistic reorder & surfaces error toast.
	srv.mu.Lock()
	srv.failReorder = true
	srv.mu.Unlock()
	if !app.moveProjectByDelta("proj-a", -1) {
		t.Fatal("expected optimistic moveProjectByDelta(proj-a, -1) to return true")
	}
	// Optimistically updated immediately before RPC returns.
	if got := app.hostProjectIDsInOrder(srv.hostID); !slices.Equal(got, []string{"proj-b", "proj-a", "proj-c"}) {
		t.Fatalf("optimistic order = %v, want [proj-b proj-a proj-c]", got)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.poolMu.Lock()
		hasErr := len(app.pendingActionErrs) > 0 || len(app.pendingProjectReorderReverts) > 0
		app.poolMu.Unlock()
		if hasErr {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	app.drainAllAsyncAndSync()
	if got := app.hostProjectIDsInOrder(srv.hostID); !slices.Equal(got, []string{"proj-b", "proj-c", "proj-a"}) {
		t.Fatalf("order after rollback = %v, want [proj-b proj-c proj-a]", got)
	}
	if !app.toastIsError || app.toastText == "" {
		t.Fatalf("expected error toast on failed reorder, got isError=%v text=%q", app.toastIsError, app.toastText)
	}

	// 5. Live NotifyProjectsReordered from another client updates Desktop immediately.
	prevSidebarRev := app.sidebarRev.Peek()
	srv.pushProjectsReordered([]protocol.Project{
		{ID: "proj-a", HostID: srv.hostID, Name: "Alpha", RootPath: "/repo/a", SortOrder: 1},
		{ID: "proj-b", HostID: srv.hostID, Name: "Beta", RootPath: "/repo/b", SortOrder: 2},
		{ID: "proj-c", HostID: srv.hostID, Name: "Gamma", RootPath: "/repo/c", SortOrder: 3},
	})
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.syncFromPoolIfNeeded()
		if slices.Equal(app.hostProjectIDsInOrder(srv.hostID), []string{"proj-a", "proj-b", "proj-c"}) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := app.hostProjectIDsInOrder(srv.hostID); !slices.Equal(got, []string{"proj-a", "proj-b", "proj-c"}) {
		t.Fatalf("order after live NotifyProjectsReordered = %v, want [proj-a proj-b proj-c]", got)
	}
	if app.sidebarRev.Peek() == prevSidebarRev {
		t.Fatal("expected live NotifyProjectsReordered to bump sidebarRev")
	}
}

func TestProjectReorderDragDropAndContextMenuUI(t *testing.T) {
	app := makeProjectReorderTestApp(t)
	tt := ui.NewTester(app.View, 1280, 760)
	tt.Frame()

	// 1. Right-click context menu on Beta (middle) -> Move Project Up.
	betaRect, ok := tt.Find("Beta")
	if !ok || betaRect.W <= 0 || betaRect.H <= 0 {
		t.Fatalf("expected Beta header rendered; texts=%v", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: betaRect.X + betaRect.W/2, Y: betaRect.Y + betaRect.H/2})
	if err := tt.ChooseMenuItem(app.msgs().ProjectActionMoveUp()); err != nil {
		t.Fatalf("ChooseMenuItem(%q): %v (menu=%v)", app.msgs().ProjectActionMoveUp(), err, tt.Menu())
	}
	tt.Frame()
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-b", "proj-a", "proj-c"}) {
		t.Fatalf("after context menu Move Up: %v, want [proj-b proj-a proj-c]", got)
	}

	// 2. Right-click context menu on Gamma (last) -> Move to Top.
	gammaRect, ok := tt.Find("Gamma")
	if !ok {
		t.Fatalf("expected Gamma header rendered; texts=%v", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: gammaRect.X + gammaRect.W/2, Y: gammaRect.Y + gammaRect.H/2})
	if err := tt.ChooseMenuItem(app.msgs().ProjectActionMoveTop()); err != nil {
		t.Fatalf("ChooseMenuItem(%q): %v", app.msgs().ProjectActionMoveTop(), err)
	}
	tt.Frame()
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-c", "proj-b", "proj-a"}) {
		t.Fatalf("after context menu Move to Top: %v, want [proj-c proj-b proj-a]", got)
	}

	// 3. Pointer drag-and-drop: drag Alpha (last) onto top of Gamma (first) -> moves before Gamma.
	alphaRect, okA := tt.Find("Alpha")
	gammaRect, okG := tt.Find("Gamma")
	if !okA || !okG {
		t.Fatalf("expected Alpha & Gamma headers rendered; okA=%v okG=%v", okA, okG)
	}
	tt.Drag(
		ui.Point{X: alphaRect.X + alphaRect.W/2, Y: alphaRect.Y + alphaRect.H/2},
		ui.Point{X: gammaRect.X + gammaRect.W/2, Y: gammaRect.Y + 2},
	)
	tt.Frame()
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-a", "proj-c", "proj-b"}) {
		t.Fatalf("after drag-drop before Gamma: %v, want [proj-a proj-c proj-b]", got)
	}
	if app.draggingProjectID != "" || app.projectDropTargetID != "" || app.projectDropAfter {
		t.Fatalf("drag state not cleared after drop: dragging=%q target=%q after=%v",
			app.draggingProjectID, app.projectDropTargetID, app.projectDropAfter)
	}

	// 3b. Pointer drag-and-drop (insertAfter=true): drag Alpha (first) onto lower edge of Beta's thread row -> moves after Beta.
	alphaRect, okA = tt.Find("Alpha")
	betaThreadRect, okBT := tt.Find("Hidden middle task")
	if !okA || !okBT {
		t.Fatalf("expected Alpha header & Beta thread row rendered; okA=%v okBT=%v", okA, okBT)
	}
	tt.Drag(
		ui.Point{X: alphaRect.X + alphaRect.W/2, Y: alphaRect.Y + alphaRect.H/2},
		ui.Point{X: betaThreadRect.X + betaThreadRect.W/2, Y: betaThreadRect.Y + betaThreadRect.H - 2},
	)
	tt.Frame()
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-c", "proj-b", "proj-a"}) {
		t.Fatalf("after drag-drop after Beta: %v, want [proj-c proj-b proj-a]", got)
	}

	// 3c. Right-click context menu on Gamma (first) -> Move Project Down works; Move Up on first is disabled/no-op.
	gammaRect, okG = tt.Find("Gamma")
	if !okG {
		t.Fatalf("expected Gamma header rendered")
	}
	tt.RightClickAt(ui.Point{X: gammaRect.X + gammaRect.W/2, Y: gammaRect.Y + gammaRect.H/2})
	if err := tt.ChooseMenuItem(app.msgs().ProjectActionMoveDown()); err != nil {
		t.Fatalf("ChooseMenuItem(%q): %v", app.msgs().ProjectActionMoveDown(), err)
	}
	tt.Frame()
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, []string{"proj-b", "proj-c", "proj-a"}) {
		t.Fatalf("after context menu Move Down: %v, want [proj-b proj-c proj-a]", got)
	}

	// 4. Verify zero reactive hygiene violations during drag & menu flows.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("static effects: %v", st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}

func TestOpenNewProjectPrependsBeforeExistingProjectsOffline(t *testing.T) {
	app := makeProjectReorderTestApp(t)
	app.projects = []*projectGroup{
		{ID: "proj-a", HostID: "host-local", Name: "Alpha", RootPath: "/repo/a", SortOrder: 1},
		{ID: "proj-b", HostID: "host-local", Name: "Beta", RootPath: "/repo/b", SortOrder: 2},
	}

	newDir := t.TempDir()
	app.openProjectModal(false)
	app.submitOpenProject(newDir)

	if len(app.projects) != 3 {
		t.Fatalf("len(app.projects) = %d, want 3", len(app.projects))
	}
	if app.projects[0].RootPath != newDir || app.projects[0].SortOrder != 1 {
		t.Fatalf("newly opened project must be first with SortOrder=1; got projects[0]=%+v", app.projects[0])
	}
	if app.projects[1].ID != "proj-a" || app.projects[1].SortOrder != 2 ||
		app.projects[2].ID != "proj-b" || app.projects[2].SortOrder != 3 {
		t.Fatalf("existing projects must shift behind newly opened project; got [%s:%d, %s:%d]",
			app.projects[1].ID, app.projects[1].SortOrder, app.projects[2].ID, app.projects[2].SortOrder)
	}
	if app.selectedProjIdx != 0 || app.selectedProjectID != app.projects[0].ID {
		t.Fatalf("selected project = (idx=%d, id=%q), want (0, %q)", app.selectedProjIdx, app.selectedProjectID, app.projects[0].ID)
	}
}

func TestReorderProjectInUpdatedModeSeedsFromVisualOrderAndSwitchesToManual(t *testing.T) {
	app := makeProjectReorderTestApp(t)
	// Start in global "updated" mode where proj-c (-1m) < proj-b (-2m) < proj-a (-3m),
	// overriding stored SortOrder (proj-a=1, proj-b=2, proj-c=3).
	app.projectByID("proj-a").SortOrder = 1
	app.projectByID("proj-b").SortOrder = 2
	app.projectByID("proj-c").SortOrder = 3
	app.sidebarSort = string(client.SidebarSortUpdated)
	app.rebuildFlatThreads()

	wantVisual := []string{"proj-c", "proj-b", "proj-a"}
	if got := app.orderedHostProjectIDs("host-local", client.SidebarSortUpdated); !slices.Equal(got, wantVisual) {
		t.Fatalf("visual updated order = %v, want %v", got, wantVisual)
	}

	// Moving proj-b up 1 slot from visual order [c, b, a] should yield [b, c, a]
	// and automatically switch sidebarSort to "manual".
	if !app.moveProjectByDelta("proj-b", -1) {
		t.Fatal("expected moveProjectByDelta(proj-b, -1) to succeed from updated mode")
	}
	if app.SidebarSort() != string(client.SidebarSortManual) {
		t.Fatalf("SidebarSort = %q, want %q after manual reorder", app.SidebarSort(), client.SidebarSortManual)
	}
	wantManual := []string{"proj-b", "proj-c", "proj-a"}
	if got := app.hostProjectIDsInOrder("host-local"); !slices.Equal(got, wantManual) {
		t.Fatalf("manual order after reorder = %v, want %v", got, wantManual)
	}
	if gotThreads := threadIDsOf(app.flatThreads); !slices.Equal(gotThreads, []string{"sess-b1", "sess-c1", "sess-a1"}) {
		t.Fatalf("flatThreads after reorder = %v, want [sess-b1 sess-c1 sess-a1]", gotThreads)
	}
}
