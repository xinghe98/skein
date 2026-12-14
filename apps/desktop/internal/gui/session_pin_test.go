package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type pinPipeStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	br  *bufio.Reader
	wmu sync.Mutex
}

func newPinPipeStream(r *io.PipeReader, w *io.PipeWriter) *pinPipeStream {
	return &pinPipeStream{r: r, w: w, br: bufio.NewReader(r)}
}

func (s *pinPipeStream) ReadFrame(_ context.Context) ([]byte, error) {
	return s.br.ReadBytes('\n')
}

func (s *pinPipeStream) WriteFrame(_ context.Context, payload []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.w.Write(append(payload, '\n'))
	return err
}

func (s *pinPipeStream) Close() error {
	_ = s.w.Close()
	return s.r.Close()
}

func (s *pinPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

type pinMockDaemon struct {
	mu            sync.Mutex
	hostID        string
	hostName      string
	projects      []protocol.Project
	worktrees     map[string][]protocol.WorktreeInfo
	sessions      []protocol.Session
	setStateCalls []protocol.SetSessionStateParams
	failSetState  bool
	seq           atomic.Uint64
}

func newPinMockDaemon() *pinMockDaemon {
	d := &pinMockDaemon{
		hostID:    "host-pin",
		hostName:  "pinbox",
		worktrees: make(map[string][]protocol.WorktreeInfo),
	}
	d.seq.Store(1)
	return d
}

func (d *pinMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *pinMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := newPinPipeStream(s2cR, c2sW)
	srv := newPinPipeStream(c2sR, s2cW)
	go d.serve(srv)
	return cli, nil
}

func (d *pinMockDaemon) serve(st *pinPipeStream) {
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
				DaemonVersion: "0.1.0-pin",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: d.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			d.mu.Lock()
			out := append([]protocol.Project(nil), d.projects...)
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			out := append([]protocol.WorktreeInfo(nil), d.worktrees[p.ProjectID]...)
			d.mu.Unlock()
			sendOK(out)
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
		case protocol.MethodSessionSetState:
			var p protocol.SetSessionStateParams
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			d.setStateCalls = append(d.setStateCalls, p)
			shouldFail := d.failSetState
			var updated protocol.Session
			if !shouldFail {
				for i := range d.sessions {
					if d.sessions[i].ID == p.SessionID {
						if p.Unread != nil {
							d.sessions[i].Unread = *p.Unread
						}
						if p.Muted != nil {
							d.sessions[i].Muted = *p.Muted
						}
						if p.Pinned != nil {
							d.sessions[i].Pinned = *p.Pinned
						}
						updated = d.sessions[i]
						break
					}
				}
			}
			d.mu.Unlock()
			if shouldFail {
				sendErr(-32000, "pin state rejected")
				continue
			}
			sendOK(updated)
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func connectPinPool(t *testing.T, srv *pinMockDaemon) *client.Pool {
	t.Helper()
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
	}, "tok-pin"); err != nil {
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
		_, _ = pool.ListWorktrees(ctx, srv.hostID, proj.ID)
		_, _ = pool.ListSessions(ctx, srv.hostID, proj.ID, false)
	}
	return pool
}

func waitForPinCondition(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if tt != nil {
			tt.Frame()
		}
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestSessionPinSortThreadsByOrder(t *testing.T) {
	base := time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC)

	makeThreads := func() []*threadItem {
		return []*threadItem{
			{ID: "unpinned-newest", Pinned: false, CreatedAt: base.Add(-1 * time.Minute), UpdatedAt: base.Add(-1 * time.Minute)},
			{ID: "pinned-old-upd-new-cre", Pinned: true, CreatedAt: base.Add(-5 * time.Minute), UpdatedAt: base.Add(-30 * time.Minute)},
			{ID: "pinned-new-upd-old-cre", Pinned: true, CreatedAt: base.Add(-2 * time.Hour), UpdatedAt: base.Add(-10 * time.Minute)},
			{ID: "unpinned-older", Pinned: false, CreatedAt: base.Add(-3 * time.Hour), UpdatedAt: base.Add(-45 * time.Minute)},
		}
	}

	byUpdated := makeThreads()
	sortThreadsByOrder(byUpdated, client.SidebarSortUpdated)
	wantUpdated := []string{"pinned-new-upd-old-cre", "pinned-old-upd-new-cre", "unpinned-newest", "unpinned-older"}
	if got := threadIDsOf(byUpdated); !slices.Equal(got, wantUpdated) {
		t.Fatalf("sortThreadsByOrder(Updated) = %v, want %v", got, wantUpdated)
	}

	byCreated := makeThreads()
	sortThreadsByOrder(byCreated, client.SidebarSortCreated)
	wantCreated := []string{"pinned-old-upd-new-cre", "pinned-new-upd-old-cre", "unpinned-newest", "unpinned-older"}
	if got := threadIDsOf(byCreated); !slices.Equal(got, wantCreated) {
		t.Fatalf("sortThreadsByOrder(Created) = %v, want %v", got, wantCreated)
	}
}

func TestSessionPinAllSixModesGroupingOrderAndShortcutSlots(t *testing.T) {
	base := time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	pinRunning := &threadItem{
		ID: "pin-run", ProjectID: "proj-b", ProjectName: "beta",
		HostID: "host-remote", HostCapsule: "remote·SSH",
		Title: "Pinned Running Task", Harness: protocol.HarnessOMP,
		Status: protocol.SessionRunning, Pinned: true,
		CreatedAt: base.Add(-2 * time.Hour), UpdatedAt: base.Add(-10 * time.Minute),
	}
	pinIdle := &threadItem{
		ID: "pin-idle", ProjectID: "proj-a", ProjectName: "alpha",
		HostID: "host-local", HostCapsule: "local",
		Title: "Pinned Idle Anchor", Harness: protocol.HarnessCodex,
		Status: protocol.SessionIdle, Pinned: true,
		CreatedAt: base.Add(-3 * time.Hour), UpdatedAt: base.Add(-2 * time.Minute),
	}
	unpAppr := &threadItem{
		ID: "unp-appr", ProjectID: "proj-a", ProjectName: "alpha",
		HostID: "host-local", HostCapsule: "local",
		Title: "Unpinned Approval", Harness: protocol.HarnessCodex,
		Status: protocol.SessionWaitingApproval,
		PendingApproval: &protocol.ApprovalRequest{ApprovalID: "ap-1", SessionID: "unp-appr", Kind: protocol.ApprovalCommand, Command: "go test"},
		CreatedAt: base.Add(-1 * time.Hour), UpdatedAt: base.Add(-1 * time.Minute),
	}
	unpIdle := &threadItem{
		ID: "unp-idle", ProjectID: "proj-b", ProjectName: "beta",
		HostID: "host-remote", HostCapsule: "remote·SSH",
		Title: "Unpinned Idle", Harness: protocol.HarnessOpenCode,
		Status: protocol.SessionIdle,
		CreatedAt: base.Add(-30 * time.Minute), UpdatedAt: base.Add(-5 * time.Minute),
	}

	app.projects = []*projectGroup{
		{ID: "proj-a", HostID: "host-local", Name: "alpha", HostCapsule: "local", Threads: []*threadItem{unpAppr, pinIdle}},
		{ID: "proj-b", HostID: "host-remote", Name: "beta", HostCapsule: "remote·SSH", Threads: []*threadItem{unpIdle, pinRunning}},
	}
	app.sidebarSort = string(client.SidebarSortUpdated)

	wantPinnedPrefix := []string{"pin-idle", "pin-run"}

	for _, mode := range client.AllSidebarGroupModes() {
		app.sidebarView = string(mode)
		app.collapsedGroups = make(map[string]bool)
		app.collapsedProjects = make(map[string]bool)
		app.rebuildFlatThreads()

		flatIDs := app.FlatThreadIDs()
		if len(flatIDs) != 4 {
			t.Fatalf("mode=%s flatThreads len=%d (%v), want 4 with no duplicates", mode, len(flatIDs), flatIDs)
		}
		if !slices.Equal(flatIDs[:2], wantPinnedPrefix) {
			t.Fatalf("mode=%s flatThreads prefix=%v, want pinned first %v", mode, flatIDs[:2], wantPinnedPrefix)
		}

		// Verify zero duplicates in flatThreads.
		seen := make(map[string]bool, len(flatIDs))
		for _, id := range flatIDs {
			if seen[id] {
				t.Fatalf("mode=%s duplicate thread %q in flatThreads: %v", mode, id, flatIDs)
			}
			seen[id] = true
		}

		// Verify shortcut slots 1..2 map to pinned threads first.
		shortcutIDs := threadIDsOf(app.sidebarShortcutThreads())
		if len(shortcutIDs) < 2 || !slices.Equal(shortcutIDs[:2], wantPinnedPrefix) {
			t.Fatalf("mode=%s sidebarShortcutThreads=%v, want pinned prefix %v", mode, shortcutIDs, wantPinnedPrefix)
		}

		// For the 4 grouped modes, verify buildSidebarGroupsForMode prepends a single Pinned group with no duplicates.
		switch mode {
		case client.SidebarGroupProjects, client.SidebarGroupStatus, client.SidebarGroupHost, client.SidebarGroupHarness:
			groups := app.buildSidebarGroupsForMode(mode)
			if len(groups) < 2 {
				t.Fatalf("mode=%s expected >=2 groups (pinned + lower), got %d", mode, len(groups))
			}
			if !groups[0].IsPinned || groups[0].Key != client.SidebarGroupKindPinned || groups[0].CollapseKey != client.SidebarGroupKindPinned {
				t.Fatalf("mode=%s first group is not Pinned: %+v", mode, groups[0])
			}
			if got := threadIDsOf(groups[0].Threads); !slices.Equal(got, wantPinnedPrefix) {
				t.Fatalf("mode=%s pinned group threads=%v, want %v", mode, got, wantPinnedPrefix)
			}
			groupSeen := make(map[string]bool, 4)
			for _, g := range groups {
				for _, th := range g.Threads {
					if groupSeen[th.ID] {
						t.Fatalf("mode=%s duplicate thread %q across buildSidebarGroupsForMode groups", mode, th.ID)
					}
					groupSeen[th.ID] = true
				}
			}
			if len(groupSeen) != 4 {
				t.Fatalf("mode=%s buildSidebarGroupsForMode total unique threads=%d, want 4", mode, len(groupSeen))
			}

			// Collapsing the pinned group hides pinned threads from flatThreads when search is empty...
			app.collapsedGroups[client.SidebarGroupKindPinned] = true
			app.rebuildFlatThreads()
			collapsedIDs := app.FlatThreadIDs()
			if slices.Contains(collapsedIDs, "pin-idle") || slices.Contains(collapsedIDs, "pin-run") {
				t.Fatalf("mode=%s collapsed pinned group must hide pinned threads from flatThreads, got %v", mode, collapsedIDs)
			}
			// ...and search bypasses collapse to surface matching pinned threads.
			app.sidebarQuery.Set("Anchor")
			app.rebuildFlatThreads()
			if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"pin-idle"}) {
				t.Fatalf("mode=%s search while pinned collapsed = %v, want [pin-idle]", mode, got)
			}
			app.sidebarQuery.Set("")
		}
	}
}

func TestSessionPinClassifySidebarThreadsNeverDemotesPinned(t *testing.T) {
	base := time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	app.sidebarView = string(client.SidebarGroupAttention)
	pg := &projectGroup{ID: "proj-p", HostID: "host-local", Name: "pinproj", HostCapsule: "local"}

	// Create 15 unpinned idle threads, 1 unpinned running thread, 1 pinned running thread,
	// and 1 pinned very-old idle thread (would be beyond sidebarMainSettledLimit if unpinned).
	pinnedRunning := &threadItem{
		ID: "pinned-running", ProjectID: pg.ID, ProjectName: pg.Name, Title: "Pinned Running",
		Harness: protocol.HarnessCodex, Status: protocol.SessionRunning, Pinned: true,
		CreatedAt: base.Add(-1 * time.Hour), UpdatedAt: base.Add(-1 * time.Hour),
	}
	pinnedOldIdle := &threadItem{
		ID: "pinned-old-idle", ProjectID: pg.ID, ProjectName: pg.Name, Title: "Pinned Old Idle",
		Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, Pinned: true,
		CreatedAt: base.Add(-48 * time.Hour), UpdatedAt: base.Add(-48 * time.Hour),
	}
	unpinnedRunning := &threadItem{
		ID: "unpinned-running", ProjectID: pg.ID, ProjectName: pg.Name, Title: "Unpinned Running",
		Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
		CreatedAt: base.Add(-2 * time.Minute), UpdatedAt: base.Add(-2 * time.Minute),
	}
	pg.Threads = append(pg.Threads, pinnedRunning, pinnedOldIdle, unpinnedRunning)

	const unpinnedIdleTotal = sidebarMainSettledLimit + 3
	for i := 0; i < unpinnedIdleTotal; i++ {
		ts := base.Add(-time.Duration(i+1) * time.Minute)
		pg.Threads = append(pg.Threads, &threadItem{
			ID: fmt.Sprintf("unpinned-idle-%02d", i), ProjectID: pg.ID, ProjectName: pg.Name,
			Title: fmt.Sprintf("Idle %02d", i), Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: ts, UpdatedAt: ts,
		})
	}
	app.projects = []*projectGroup{pg}
	app.rebuildFlatThreads()

	working, mainList, settled := classifySidebarThreads(app, app.flatThreads)
	mainIDs := threadIDsOf(mainList)
	workingIDs := threadIDsOf(working)
	settledIDs := threadIDsOf(settled)

	if len(mainIDs) < 2 || !slices.Equal(mainIDs[:2], []string{"pinned-running", "pinned-old-idle"}) {
		t.Fatalf("expected pinned threads first in main list, got %v", mainIDs)
	}
	if slices.Contains(workingIDs, "pinned-running") || slices.Contains(workingIDs, "pinned-old-idle") {
		t.Fatalf("pinned threads must never enter working drawer: %v", workingIDs)
	}
	if slices.Contains(settledIDs, "pinned-running") || slices.Contains(settledIDs, "pinned-old-idle") {
		t.Fatalf("pinned threads must never enter settled drawer: %v", settledIDs)
	}
	if !slices.Equal(workingIDs, []string{"unpinned-running"}) {
		t.Fatalf("expected only unpinned-running in working drawer, got %v", workingIDs)
	}
	// Pinned threads must not consume sidebarMainSettledLimit slots.
	if len(mainIDs) != 2+sidebarMainSettledLimit {
		t.Fatalf("expected main list len=%d (2 pinned + %d settled), got %d", 2+sidebarMainSettledLimit, sidebarMainSettledLimit, len(mainIDs))
	}
	if len(settledIDs) != unpinnedIdleTotal-sidebarMainSettledLimit {
		t.Fatalf("expected settled drawer len=%d, got %d", unpinnedIdleTotal-sidebarMainSettledLimit, len(settledIDs))
	}
}

func TestSessionPinOptimisticRPCRevertActionAndPoolSync(t *testing.T) {
	now := time.Now().UTC()
	srv := newPinMockDaemon()
	srv.projects = []protocol.Project{
		{ID: "proj-1", HostID: srv.hostID, Name: "demo", RootPath: "/ws/demo", DefaultBranch: "main"},
	}
	srv.worktrees["proj-1"] = []protocol.WorktreeInfo{
		{ID: "wt-1", ProjectID: "proj-1", Name: "main", Path: "/ws/demo", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-newer", ProjectID: "proj-1", HostID: srv.hostID, WorktreeID: "wt-1",
			Title: "Newer Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
		},
		{
			ID: "sess-older", ProjectID: "proj-1", HostID: srv.hostID, WorktreeID: "wt-1",
			Title: "Older Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: now.Add(-20 * time.Minute), UpdatedAt: now.Add(-20 * time.Minute),
		},
	}

	pool := connectPinPool(t, srv)
	app := New(Options{Headless: true, InitialLocale: "en-US", Pool: pool})
	defer app.Close()

	tt := ui.NewTester(app.View, 1280, 760)
	waitForPinCondition(t, tt, 3*time.Second, func() bool {
		return len(app.flatThreads) == 2 && app.threadByID("sess-older") != nil
	}, "mock sessions hydrated")

	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-newer", "sess-older"}) {
		t.Fatalf("initial order = %v, want [sess-newer sess-older]", got)
	}

	// 1. Optimistic setThreadPinned(true) updates order immediately and sends session.set_state(pinned=true).
	older := app.threadByID("sess-older")
	app.setThreadPinned(older, true)
	if !older.Pinned {
		t.Fatal("expected older.Pinned=true optimistically")
	}
	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-older", "sess-newer"}) {
		t.Fatalf("optimistic order after pin = %v, want [sess-older sess-newer]", got)
	}

	waitForPinCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setStateCalls) == 1 && srv.setStateCalls[0].SessionID == "sess-older" &&
			srv.setStateCalls[0].Pinned != nil && *srv.setStateCalls[0].Pinned
	}, "session.set_state pinned=true RPC")

	// 2. ActionSessionTogglePin toggles active thread pin off via ActionRegistry.
	app.selectActiveThread(older)
	tt.Frame()
	if err := app.vim.Registry().Execute(vim.ActionSessionTogglePin, nil); err != nil {
		t.Fatalf("Execute ActionSessionTogglePin: %v", err)
	}
	if older.Pinned {
		t.Fatal("expected ActionSessionTogglePin to set older.Pinned=false")
	}
	if got := app.FlatThreadIDs(); !slices.Equal(got, []string{"sess-newer", "sess-older"}) {
		t.Fatalf("order after unpin = %v, want [sess-newer sess-older]", got)
	}
	waitForPinCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setStateCalls) == 2 && srv.setStateCalls[1].SessionID == "sess-older" &&
			srv.setStateCalls[1].Pinned != nil && !*srv.setStateCalls[1].Pinned
	}, "session.set_state pinned=false RPC")

	// 3. Pressing 'p' in CtxSidebar NORMAL mode toggles pin via Vim preset binding.
	app.returnToNormalFocus(vim.CtxSidebar)
	tt.Frame()
	tt.Type("p")
	if !older.Pinned {
		t.Fatal("expected 'p' in CtxSidebar NORMAL mode to pin active thread")
	}
	waitForPinCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.setStateCalls) == 3 && srv.setStateCalls[2].Pinned != nil && *srv.setStateCalls[2].Pinned
	}, "session.set_state pinned=true via 'p' key")

	// 4. Error revert: if daemon rejects session.set_state, optimistic state reverts cleanly.
	srv.mu.Lock()
	srv.failSetState = true
	srv.mu.Unlock()
	app.setThreadPinned(older, false)
	if older.Pinned {
		t.Fatal("expected optimistic older.Pinned=false before RPC error returns")
	}
	waitForPinCondition(t, tt, 3*time.Second, func() bool {
		return older.Pinned && slices.Equal(app.FlatThreadIDs(), []string{"sess-older", "sess-newer"})
	}, "optimistic pin revert on RPC error")

	// 5. Remote / incremental pool sync propagates Pinned=false from daemon and reorders flatThreads.
	srv.mu.Lock()
	srv.failSetState = false
	for i := range srv.sessions {
		if srv.sessions[i].ID == "sess-older" {
			srv.sessions[i].Pinned = false
		}
	}
	srv.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := pool.ListSessions(ctx, srv.hostID, "proj-1", false); err != nil {
		t.Fatalf("ListSessions after remote unpin: %v", err)
	}
	waitForPinCondition(t, tt, 3*time.Second, func() bool {
		cur := app.threadByID("sess-older")
		return cur != nil && !cur.Pinned && slices.Equal(app.FlatThreadIDs(), []string{"sess-newer", "sess-older"})
	}, "incremental pool sync of remote unpin")
}

func TestSessionPinSidebarContextMenuPinnedSectionAndChatHeaderButton(t *testing.T) {
	cases := []struct {
		locale        string
		wantPin       string
		wantUnpin     string
		wantSection   string
		wantActionDsc string
	}{
		{"en-US", "Pin", "Unpin", "Pinned", "Pin or unpin active thread"},
		{"zh-CN", "置顶", "取消置顶", "置顶", "置顶或取消置顶当前会话"},
	}

	for _, tc := range cases {
		t.Run(tc.locale, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: tc.locale})
			defer app.Close()

			tt := ui.NewTester(app.View, 1380, 860)

			// Verify localizedActionDesc for ActionSessionTogglePin.
			if got := app.localizedActionDesc(vim.ActionSessionTogglePin, ""); got != tc.wantActionDsc {
				t.Fatalf("[%s] localizedActionDesc = %q, want %q", tc.locale, got, tc.wantActionDsc)
			}

			th := app.activeThread()
			if th == nil {
				t.Fatal("expected initial active thread")
			}
			origTitle := th.Title
			if th.Pinned {
				t.Fatal("expected initial active thread unpinned")
			}

			// 1. Chat header renders btn-toggle-pin labeled Pin / 置顶; clicking it pins the thread!
			pinBtn, okPin := tt.AccessByRole(ui.RoleButton, tc.wantPin)
			if !okPin || pinBtn.Bounds.W <= 0 || pinBtn.Bounds.H <= 0 {
				t.Fatalf("[%s] expected chat header %q button; access=%+v", tc.locale, tc.wantPin, tt.AccessAll())
			}
			tt.ClickAt(ui.Point{X: pinBtn.Bounds.X + pinBtn.Bounds.W/2, Y: pinBtn.Bounds.Y + pinBtn.Bounds.H/2})
			if !th.Pinned {
				t.Fatalf("[%s] expected active thread pinned after clicking chat header button", tc.locale)
			}

			// Header button label switches immediately to Unpin / 取消置顶.
			if _, okUnpin := tt.AccessByRole(ui.RoleButton, tc.wantUnpin); !okUnpin {
				t.Fatalf("[%s] expected chat header button label %q after pinning", tc.locale, tc.wantUnpin)
			}

			// Sidebar in Projects mode now renders the top Pinned section with zero row duplication.
			pinnedHdr, okHdr := tt.AccessByRole(ui.RoleButton, tc.wantSection)
			if !okHdr || pinnedHdr.Bounds.W <= 0 {
				t.Fatalf("[%s] expected sidebar %q group header after pinning; texts=%v", tc.locale, tc.wantSection, tt.Texts())
			}
			rowMatches := 0
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton && a.Name == origTitle {
					rowMatches++
				}
			}
			if rowMatches != 1 {
				t.Fatalf("[%s] expected pinned thread %q rendered exactly once (no duplication), got %d", tc.locale, origTitle, rowMatches)
			}

			// 2. Clicking the Pinned section header collapses and re-expands it cleanly.
			tt.ClickAt(ui.Point{X: pinnedHdr.Bounds.X + pinnedHdr.Bounds.W/2, Y: pinnedHdr.Bounds.Y + pinnedHdr.Bounds.H/2})
			if tt.HasText(origTitle) {
				// origTitle still appears in chat header, so check sidebar row button absence instead.
				for _, a := range tt.AccessAll() {
					if a.Role == ui.RoleButton && a.Name == origTitle {
						t.Fatalf("[%s] expected pinned row hidden when Pinned group collapsed", tc.locale)
					}
				}
			}
			pinnedHdr, okHdr = tt.AccessByRole(ui.RoleButton, tc.wantSection)
			if !okHdr {
				t.Fatalf("[%s] expected collapsed %q header to remain visible", tc.locale, tc.wantSection)
			}
			tt.ClickAt(ui.Point{X: pinnedHdr.Bounds.X + pinnedHdr.Bounds.W/2, Y: pinnedHdr.Bounds.Y + pinnedHdr.Bounds.H/2})
			rowAcc, okRow := tt.AccessByRole(ui.RoleButton, origTitle)
			if !okRow || rowAcc.Bounds.W <= 0 {
				t.Fatalf("[%s] expected pinned row visible after re-expanding Pinned group", tc.locale)
			}

			// 3. Right-click sidebar row -> context menu offers Unpin (ctx-session-pin) right next to Rename -> unpins thread.
			tt.RightClickAt(ui.Point{X: rowAcc.Bounds.X + rowAcc.Bounds.W/2, Y: rowAcc.Bounds.Y + rowAcc.Bounds.H/2})
			if menu := tt.Menu(); len(menu) < 2 || menu[1] != tc.wantUnpin {
				t.Fatalf("[%s] expected %q right next to Rename at menu[1], got %v", tc.locale, tc.wantUnpin, menu)
			}
			if err := tt.ChooseMenuItem(tc.wantUnpin); err != nil {
				t.Fatalf("[%s] choose %q from sidebar context menu: %v", tc.locale, tc.wantUnpin, err)
			}
			if th.Pinned {
				t.Fatalf("[%s] expected thread unpinned via sidebar context menu", tc.locale)
			}

			// Right-click again -> context menu now offers Pin -> re-pins thread!
			rowAcc, okRow = tt.AccessByRole(ui.RoleButton, origTitle)
			if !okRow {
				t.Fatalf("[%s] expected unpinned thread row back in its project folder", tc.locale)
			}
			tt.RightClickAt(ui.Point{X: rowAcc.Bounds.X + rowAcc.Bounds.W/2, Y: rowAcc.Bounds.Y + rowAcc.Bounds.H/2})
			if menu := tt.Menu(); len(menu) < 2 || menu[1] != tc.wantPin {
				t.Fatalf("[%s] expected %q right next to Rename at menu[1], got %v", tc.locale, tc.wantPin, menu)
			}
			if err := tt.ChooseMenuItem(tc.wantPin); err != nil {
				t.Fatalf("[%s] choose %q from sidebar context menu: %v", tc.locale, tc.wantPin, err)
			}
			if !th.Pinned {
				t.Fatalf("[%s] expected thread re-pinned via sidebar context menu", tc.locale)
			}

			// 3b. In Projects mode during search matching ONLY a pinned thread, its project folder
			//     must not render an empty project header (thread appears solely in Pinned section).
			app.sidebarQuery.Set("Ed25519")
			app.rebuildFlatThreads()
			app.notifySidebar()
			tt.Frame()
			if _, hasEmptyProjHdr := tt.AccessByRole(ui.RoleButton, "api-srv"); hasEmptyProjHdr {
				t.Fatalf("[%s] project whose only search match is pinned must not show empty project header; texts=%v", tc.locale, tt.Texts())
			}
			if _, okPinnedMatch := tt.AccessByRole(ui.RoleButton, origTitle); !okPinnedMatch {
				t.Fatalf("[%s] expected pinned search match %q rendered in Pinned section", tc.locale, origTitle)
			}
			app.sidebarQuery.Set("")
			app.rebuildFlatThreads()
			app.notifySidebar()
			tt.Frame()

			// 4. Reactive hygiene check: zero untracked reads, owned writes, static effects, or outside store writes.
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("[%s] untracked reads: %v", tc.locale, u)
			}
			if w := tt.OwnedWrites(); len(w) > 0 {
				t.Errorf("[%s] owned writes: %v", tc.locale, w)
			}
			if se := tt.StaticEffects(); len(se) > 0 {
				t.Errorf("[%s] static effects: %v", tc.locale, se)
			}
			if sw := tt.StoreWrites(); len(sw) > 0 {
				t.Errorf("[%s] store writes: %v", tc.locale, sw)
			}
		})
	}
}
