package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type newThreadPickerMockServer struct {
	mu          sync.Mutex
	hostID      string
	hostName    string
	projects    []protocol.Project
	sessions    map[string][]protocol.Session
	createCalls []protocol.CreateSessionParams
	nextSessNum int
}

func newNewThreadPickerMockServer(hostID, hostName string, projects []protocol.Project, sessions map[string][]protocol.Session) *newThreadPickerMockServer {
	if sessions == nil {
		sessions = make(map[string][]protocol.Session)
	}
	return &newThreadPickerMockServer{
		hostID:   hostID,
		hostName: hostName,
		projects: projects,
		sessions: sessions,
	}
}

func (s *newThreadPickerMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *newThreadPickerMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *newThreadPickerMockServer) serve(st *railPipeStream) {
	defer st.Close()
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		_ = st.WriteFrame(context.Background(), resp)
	}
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
		reqID := append(json.RawMessage(nil), req.ID...)
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				HostID:        s.hostID,
				HostName:      s.hostName,
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    0,
				ZeroTelemetry: true,
				Harnesses: []protocol.HarnessInfo{
					{Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, Capabilities: caps},
				},
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: 0, HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			s.mu.Lock()
			list := append([]protocol.Project(nil), s.projects...)
			s.mu.Unlock()
			sendOK(reqID, list)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sendOK(reqID, []protocol.WorktreeInfo{
				{ID: "wt-" + p.ProjectID, ProjectID: p.ProjectID, Name: "main", Branch: "main", BaseBranch: "main", IsMain: true},
			})
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			list := append([]protocol.Session(nil), s.sessions[p.ProjectID]...)
			s.mu.Unlock()
			sendOK(reqID, list)
		case protocol.MethodSessionCreate:
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			now := time.Now().UTC()
			s.mu.Lock()
			s.createCalls = append(s.createCalls, p)
			s.nextSessNum++
			created := protocol.Session{
				ID:           fmt.Sprintf("sess-created-%d", s.nextSessNum),
				ProjectID:    p.ProjectID,
				HostID:       s.hostID,
				WorktreeID:   "wt-" + p.ProjectID,
				Title:        p.Title,
				Harness:      p.Harness,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			s.sessions[p.ProjectID] = append([]protocol.Session{created}, s.sessions[p.ProjectID]...)
			s.mu.Unlock()
			sendOK(reqID, created)
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func (s *newThreadPickerMockServer) CreateCalls() []protocol.CreateSessionParams {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]protocol.CreateSessionParams(nil), s.createCalls...)
}

func clickAccessCenter(t *testing.T, tt *ui.Tester, acc ui.AccessInfo) {
	t.Helper()
	if acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("access element %q has non-positive bounds %+v", acc.Name, acc.Bounds)
	}
	tt.ClickAt(ui.Point{
		X: acc.Bounds.X + acc.Bounds.W/2,
		Y: acc.Bounds.Y + acc.Bounds.H/2,
	})
}

func waitUntilPickerCondition(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()
	if !pred() {
		t.Fatalf("timed out waiting for %s", desc)
	}
}

func TestNewThreadProjectRowsFilterSortAndShorten(t *testing.T) {
	if got := shortenProjectPath("/Users/alice/work/skein", "/Users/alice"); got != "~/work/skein" {
		t.Fatalf("shortenProjectPath unix = %q, want ~/work/skein", got)
	}
	if got := shortenProjectPath(`C:\Users\Alice\Documents\skein`, `C:\Users\alice\`); got != `~\Documents\skein` {
		t.Fatalf("shortenProjectPath windows = %q, want ~\\Documents\\skein", got)
	}
	if got := shortenProjectPath("/opt/shared/repo", "/Users/alice"); got != "/opt/shared/repo" {
		t.Fatalf("shortenProjectPath unrelated = %q, want /opt/shared/repo", got)
	}

	projects := []*projectGroup{
		{ID: "p-off", HostID: "h-off", Name: "OfflineRepo", HostCapsule: "off-box", RootPath: "/srv/off", WorkspaceKind: protocol.WorkspaceKindGit},
		{ID: "p-sync", HostID: "h-sync", Name: "SyncRepo", HostCapsule: "sync-box", RootPath: "/srv/sync", WorkspaceKind: protocol.WorkspaceKindGit},
		{ID: "p-on1", HostID: "h-local", Name: "AlphaNotes", HostCapsule: "local", RootPath: "/Users/alice/notes", WorkspaceKind: protocol.WorkspaceKindFolder},
		{ID: "p-on2", HostID: "h-gpu", Name: "BetaService", HostCapsule: "gpu·SSH", RootPath: "/srv/billing/beta", WorkspaceKind: protocol.WorkspaceKindGit},
	}
	hosts := []client.HostState{
		{Host: protocol.HostInfo{ID: "h-local", Name: "local", Mode: protocol.TransportLocal}, ActiveMode: protocol.TransportLocal, Phase: client.PhaseLive},
		{Host: protocol.HostInfo{ID: "h-gpu", Name: "gpu-cluster", Mode: protocol.TransportSSH}, ActiveMode: protocol.TransportSSH, Phase: client.PhaseLive},
		{Host: protocol.HostInfo{ID: "h-sync", Name: "sync-node", Mode: protocol.TransportWSS}, ActiveMode: protocol.TransportWSS, Phase: client.PhaseConnectingWSS},
		{Host: protocol.HostInfo{ID: "h-off", Name: "offline-node", Mode: protocol.TransportWSS}, ActiveMode: protocol.TransportWSS, Phase: client.PhaseDisconnected},
	}
	availFn := func(hostID string) newThreadProjAvailability {
		switch hostID {
		case "h-off":
			return newThreadProjOffline
		case "h-sync":
			return newThreadProjSyncing
		default:
			return newThreadProjOnline
		}
	}

	rows := buildNewThreadProjectRowsWithHome(projects, hosts, "p-on2", "", availFn, "Open project…", "/Users/alice")
	if len(rows) != 5 {
		t.Fatalf("expected 4 projects + 1 footer row, got %d: %+v", len(rows), rows)
	}
	wantOrder := []string{"proj:p-on1", "proj:p-on2", "proj:p-sync", "proj:p-off", newThreadProjOpenProjectRowKey}
	for i, want := range wantOrder {
		if rows[i].Key != want {
			t.Fatalf("row[%d].Key = %q, want %q (all=%+v)", i, rows[i].Key, want, rows)
		}
	}
	if !rows[0].IsFolder || rows[0].PathDisplay != "~/notes" || !rows[0].ShowHost {
		t.Fatalf("unexpected row[0] metadata: %+v", rows[0])
	}
	if !rows[1].IsCurrent || rows[1].IsFolder || rows[1].Availability != newThreadProjOnline {
		t.Fatalf("unexpected row[1] metadata: %+v", rows[1])
	}
	if rows[2].Selectable() || rows[3].Selectable() || !rows[4].Selectable() {
		t.Fatalf("expected syncing/offline non-selectable and footer selectable")
	}

	// Highlight defaults to first selectable row and skips syncing/offline rows.
	// Stepping +1 from empty currentKey advances directly from the default highlight.
	if hl := newThreadProjStepHighlight(rows, "", +1); hl != "proj:p-on2" {
		t.Fatalf("step +1 from empty currentKey = %q, want proj:p-on2", hl)
	}
	hl := newThreadProjDefaultHighlight(rows)
	if hl != "proj:p-on1" {
		t.Fatalf("default highlight = %q, want proj:p-on1", hl)
	}
	hl = newThreadProjStepHighlight(rows, hl, +1)
	if hl != "proj:p-on2" {
		t.Fatalf("step +1 = %q, want proj:p-on2", hl)
	}
	hl = newThreadProjStepHighlight(rows, hl, +1)
	if hl != newThreadProjOpenProjectRowKey {
		t.Fatalf("step +1 across unavailable rows = %q, want %q", hl, newThreadProjOpenProjectRowKey)
	}
	hl = newThreadProjStepHighlight(rows, hl, -1)
	if hl != "proj:p-on2" {
		t.Fatalf("step -1 across unavailable rows = %q, want proj:p-on2", hl)
	}

	// Search filters by resolved host name, path, and returns footer even with 0 matches.
	byHost := buildNewThreadProjectRowsWithHome(projects, hosts, "p-on2", "gpu-cluster", availFn, "Open project…", "/Users/alice")
	if len(byHost) != 2 || byHost[0].Key != "proj:p-on2" || byHost[1].Key != newThreadProjOpenProjectRowKey {
		t.Fatalf("search by resolved host name unexpected: %+v", byHost)
	}
	byPath := buildNewThreadProjectRowsWithHome(projects, hosts, "p-on2", "/srv/billing", availFn, "Open project…", "/Users/alice")
	if len(byPath) != 2 || byPath[0].Key != "proj:p-on2" {
		t.Fatalf("search by path unexpected: %+v", byPath)
	}
	noMatch := buildNewThreadProjectRowsWithHome(projects, hosts, "p-on2", "does-not-exist", availFn, "Open project…", "/Users/alice")
	if len(noMatch) != 1 || noMatch[0].Key != newThreadProjOpenProjectRowKey {
		t.Fatalf("no-match search must still include footer row, got %+v", noMatch)
	}
	if def := newThreadProjDefaultHighlight(noMatch); def != newThreadProjOpenProjectRowKey {
		t.Fatalf("default highlight on no-match = %q, want %q", def, newThreadProjOpenProjectRowKey)
	}

	// Single local host hides @ host label.
	singleLocal := buildNewThreadProjectRowsWithHome(
		[]*projectGroup{projects[2]},
		[]client.HostState{hosts[0]},
		"p-on1",
		"",
		nil,
		"Open project…",
		"/Users/alice",
	)
	if len(singleLocal) != 2 || singleLocal[0].ShowHost {
		t.Fatalf("single local host should hide host label, got %+v", singleLocal)
	}
}

func TestNewThreadProjectPopoverOpensAndTargetsChosenProjectLivePool(t *testing.T) {
	now := time.Now().UTC()
	srv := newNewThreadPickerMockServer(
		"host-ntp",
		"local",
		[]protocol.Project{
			{ID: "proj-alpha", HostID: "host-ntp", Name: "AlphaRepo", RootPath: "/repo/alpha", DefaultBranch: "main"},
			{ID: "proj-beta", HostID: "host-ntp", Name: "BetaRepo", RootPath: "/repo/beta", DefaultBranch: "develop"},
		},
		map[string][]protocol.Session{
			"proj-alpha": {
				{ID: "sess-a1", ProjectID: "proj-alpha", HostID: "host-ntp", Title: "Alpha existing thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now},
			},
			"proj-beta": {
				{ID: "sess-b1", ProjectID: "proj-beta", HostID: "host-ntp", Title: "Beta existing thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute)},
			},
		},
	)
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx := context.Background()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-ntp",
		Name:          "local",
		Mode:          protocol.TransportLocal,
		Address:       "mock://local",
		ZeroTelemetry: true,
	}, "tok-ntp"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-ntp"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-ntp")
	_, _ = pool.ListSessions(ctx, "host-ntp", "proj-alpha", false)
	_, _ = pool.ListSessions(ctx, "host-ntp", "proj-beta", false)

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()

	// Ensure Alpha is active and Beta is collapsed.
	app.collapsedProjects["proj-beta"] = true
	app.notifySidebar()
	tt.Frame()

	btn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok || btn.Disabled {
		t.Fatalf("expected enabled SidebarNewThread button; ok=%v acc=%+v", ok, btn)
	}

	// Clicking btn-sidebar-new-thread with 2+ projects MUST open the popover, NOT immediately create a session.
	clickAccessCenter(t, tt, btn)
	tt.Frame()

	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected new-thread project picker popover to be open after clicking btn-sidebar-new-thread")
	}
	if calls := srv.CreateCalls(); len(calls) != 0 {
		t.Fatalf("expected 0 session.create RPC calls before picking a project, got %+v", calls)
	}
	if !tt.HasText(app.msgs().NewThreadPickerTitle()) {
		t.Fatalf("expected popover title %q visible; texts=%v", app.msgs().NewThreadPickerTitle(), tt.Texts())
	}

	// Click the NON-active project (BetaRepo).
	betaOpt, ok := tt.AccessByRole(ui.RoleListItem, "BetaRepo")
	if !ok || betaOpt.Disabled {
		t.Fatalf("expected enabled BetaRepo option in popover; ok=%v acc=%+v", ok, betaOpt)
	}
	clickAccessCenter(t, tt, betaOpt)
	tt.Frame()

	if app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover to close after selecting BetaRepo")
	}
	if app.collapsedProjects["proj-beta"] {
		t.Fatalf("expected collapsed proj-beta to expand upon selection")
	}

	waitUntilPickerCondition(t, tt, 3*time.Second, func() bool {
		return len(srv.CreateCalls()) >= 1
	}, "session.create RPC for proj-beta")

	calls := srv.CreateCalls()
	if calls[0].ProjectID != "proj-beta" {
		t.Fatalf("session.create targeted %q, want non-active project %q", calls[0].ProjectID, "proj-beta")
	}

	assertZeroReactiveHygiene(t, tt, "new-thread-picker-live-pool")
}

func TestNewThreadProjectPopoverSearchFilterAndNoMatches(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	app.hosts = []client.HostState{
		{Host: protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal}, ActiveMode: protocol.TransportLocal, Phase: client.PhaseLive},
		{Host: protocol.HostInfo{ID: "host-gpu", Name: "gpu-box", Mode: protocol.TransportSSH}, ActiveMode: protocol.TransportSSH, Phase: client.PhaseLive},
	}
	app.projects = []*projectGroup{
		{ID: "proj-alpha", HostID: "host-local", Name: "AlphaCore", HostCapsule: "local", RootPath: "/work/alpha-core", DefaultBranch: "main"},
		{ID: "proj-billing", HostID: "host-local", Name: "BillingDocs", HostCapsule: "local", RootPath: "/srv/billing/docs", WorkspaceKind: protocol.WorkspaceKindFolder},
		{ID: "proj-train", HostID: "host-gpu", Name: "ModelTrainer", HostCapsule: "gpu·SSH", RootPath: "/ml/trainer", DefaultBranch: "main"},
	}
	app.selectedProjIdx = 0
	app.selectedProjectID = "proj-alpha"
	app.rebuildFlatThreads()

	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()

	btn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok {
		t.Fatalf("missing SidebarNewThread button")
	}
	clickAccessCenter(t, tt, btn)
	tt.Frame()

	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover open")
	}
	// Folder workspace pill is visible.
	if !tt.HasText(app.msgs().WorkspaceKindFolder()) {
		t.Fatalf("expected folder pill for non-git project; texts=%v", tt.Texts())
	}

	// Filter by name via live typing.
	tt.Type("billing")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "BillingDocs"); !ok {
		t.Fatalf("expected BillingDocs visible for name query")
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "AlphaCore"); ok {
		t.Fatalf("expected AlphaCore filtered out for query 'billing'")
	}

	// Filter by resolved host name ("gpu-box").
	ensureString(&app.newThreadProjQuery).Set("gpu-box")
	app.notifyOverlay()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "ModelTrainer"); !ok {
		t.Fatalf("expected ModelTrainer visible when filtering by host name 'gpu-box'")
	}
	if _, ok := tt.AccessByRole(ui.RoleListItem, "BillingDocs"); ok {
		t.Fatalf("expected BillingDocs filtered out for host query 'gpu-box'")
	}

	// Filter by path ("/work/alpha-core").
	ensureString(&app.newThreadProjQuery).Set("/work/alpha-core")
	app.notifyOverlay()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleListItem, "AlphaCore"); !ok {
		t.Fatalf("expected AlphaCore visible when filtering by path")
	}

	// No matches -> displays NewThreadPickerNoMatches while keeping + Open project… visible.
	ensureString(&app.newThreadProjQuery).Set("zzz-no-such-project")
	app.notifyOverlay()
	tt.Frame()
	if !tt.HasText(app.msgs().NewThreadPickerNoMatches()) {
		t.Fatalf("expected %q on unmatched query; texts=%v", app.msgs().NewThreadPickerNoMatches(), tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, app.msgs().NewThreadPickerOpenProject()); !ok {
		t.Fatalf("expected pinned %q footer button to remain visible on no matches", app.msgs().NewThreadPickerOpenProject())
	}

	assertZeroReactiveHygiene(t, tt, "new-thread-picker-search")
}

func TestNewThreadProjectPopoverKeyboardNavigationAndEscape(t *testing.T) {
	now := time.Now().UTC()
	srv := newNewThreadPickerMockServer(
		"host-online",
		"local",
		[]protocol.Project{
			{ID: "proj-a", HostID: "host-online", Name: "AlphaRepo", RootPath: "/repo/a", DefaultBranch: "main"},
			{ID: "proj-b", HostID: "host-online", Name: "BetaRepo", RootPath: "/repo/b", DefaultBranch: "main"},
		},
		map[string][]protocol.Session{
			"proj-a": {{ID: "sess-a1", ProjectID: "proj-a", HostID: "host-online", Title: "Alpha thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now}},
		},
	)
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx := context.Background()
	_ = pool.AddHost(protocol.HostInfo{ID: "host-online", Name: "local", Mode: protocol.TransportLocal, Address: "mock://local", ZeroTelemetry: true}, "tok-1")
	_ = pool.ConnectHost(ctx, "host-online")
	_, _ = pool.ListProjects(ctx, "host-online")
	_, _ = pool.ListSessions(ctx, "host-online", "proj-a", false)

	// Second host added to pool but NOT connected -> offline!
	_ = pool.AddHost(protocol.HostInfo{ID: "host-offline", Name: "nas-offline", Mode: protocol.TransportWSS, Address: "wss://127.0.0.1:1/ws", ZeroTelemetry: true}, "tok-2")

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	app.projects = append(app.projects, &projectGroup{
		ID:          "proj-off",
		HostID:      "host-offline",
		Name:        "OfflineRepo",
		HostCapsule: "nas-offline·WSS",
		RootPath:    "/nas/repo",
	})
	app.notifySidebar()
	tt.Frame()

	// Open via ActionRegistry.
	if err := app.vim.Registry().Execute(actionNewThreadProjectPicker, nil); err != nil {
		t.Fatalf("execute %s: %v", actionNewThreadProjectPicker, err)
	}
	tt.Frame()
	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover open via action %s", actionNewThreadProjectPicker)
	}

	// KeyDown moves Alpha -> Beta -> (skips OfflineRepo) -> open-project.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if app.newThreadProjHighlightKey != "proj:proj-b" {
		t.Fatalf("after 1st KeyDown highlight = %q, want proj:proj-b", app.newThreadProjHighlightKey)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if app.newThreadProjHighlightKey != newThreadProjOpenProjectRowKey {
		t.Fatalf("after 2nd KeyDown highlight = %q, want %q (must skip offline host)", app.newThreadProjHighlightKey, newThreadProjOpenProjectRowKey)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if app.newThreadProjHighlightKey != "proj:proj-b" {
		t.Fatalf("after KeyUp highlight = %q, want proj:proj-b", app.newThreadProjHighlightKey)
	}

	// Ctrl+N / Ctrl+P also navigate.
	tt.Key(ui.Ctrl, ui.KeyN)
	tt.Frame()
	if app.newThreadProjHighlightKey != newThreadProjOpenProjectRowKey {
		t.Fatalf("after Ctrl+N highlight = %q, want %q", app.newThreadProjHighlightKey, newThreadProjOpenProjectRowKey)
	}
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Frame()
	if app.newThreadProjHighlightKey != "proj:proj-b" {
		t.Fatalf("after Ctrl+P highlight = %q, want proj:proj-b", app.newThreadProjHighlightKey)
	}

	// Escape closes cleanly without creating any session.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected KeyEscape to close popover")
	}
	if calls := srv.CreateCalls(); len(calls) != 0 {
		t.Fatalf("expected 0 create calls after Esc, got %+v", calls)
	}

	// Re-open, step down to BetaRepo, press Enter -> creates session in proj-b!
	_ = app.vim.Registry().Execute(actionNewThreadProjectPicker, nil)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected Enter to close popover")
	}
	waitUntilPickerCondition(t, tt, 3*time.Second, func() bool {
		return len(srv.CreateCalls()) >= 1
	}, "session.create RPC via keyboard Enter")
	if got := srv.CreateCalls()[0].ProjectID; got != "proj-b" {
		t.Fatalf("keyboard Enter created session in %q, want proj-b", got)
	}

	// Wait for in-flight RPC to settle before opening again.
	waitUntilPickerCondition(t, tt, 3*time.Second, func() bool {
		return !app.sessionCreateInFlight
	}, "sessionCreateInFlight cleared")

	// Re-open, step down to + Open project…, press Enter -> opens Open Project modal!
	_ = app.vim.Registry().Execute(actionNewThreadProjectPicker, nil)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover closed after activating + Open project…")
	}
	if !ensureBool(&app.projectModalOpen).Peek() {
		t.Fatalf("expected Open Project modal to open after Enter on + Open project…")
	}

	assertZeroReactiveHygiene(t, tt, "new-thread-picker-keyboard")
}

func TestNewThreadProjectPopoverOfflineSyncingBlockedAndFooterClick(t *testing.T) {
	srv := newNewThreadPickerMockServer(
		"host-live",
		"local",
		[]protocol.Project{
			{ID: "proj-live", HostID: "host-live", Name: "LiveRepo", RootPath: "/repo/live", DefaultBranch: "main"},
		},
		nil,
	)
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx := context.Background()
	_ = pool.AddHost(protocol.HostInfo{ID: "host-live", Name: "local", Mode: protocol.TransportLocal, Address: "mock://local", ZeroTelemetry: true}, "tok-live")
	_ = pool.ConnectHost(ctx, "host-live")
	_, _ = pool.ListProjects(ctx, "host-live")
	_ = pool.AddHost(protocol.HostInfo{ID: "host-off", Name: "off-host", Mode: protocol.TransportWSS, Address: "wss://127.0.0.1:2/ws", ZeroTelemetry: true}, "tok-off")

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()

	// Add a syncing host state plus syncing and offline projects.
	app.hosts = append(app.hosts, client.HostState{
		Host: protocol.HostInfo{
			ID:   "host-sync",
			Name: "sync-host",
			Mode: protocol.TransportWSS,
		},
		ActiveMode: protocol.TransportWSS,
		Phase:      client.PhaseConnectingWSS,
	})
	app.projects = append(app.projects,
		&projectGroup{ID: "proj-sync", HostID: "host-sync", Name: "SyncingRepo", HostCapsule: "sync-host·WSS", RootPath: "/srv/sync"},
		&projectGroup{ID: "proj-off", HostID: "host-off", Name: "OfflineRepo", HostCapsule: "off-host·WSS", RootPath: "/srv/off"},
	)
	app.notifySidebar()
	tt.Frame()

	btn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok {
		t.Fatalf("missing SidebarNewThread button")
	}
	clickAccessCenter(t, tt, btn)
	tt.Frame()

	if !tt.HasText(app.msgs().NewThreadPickerHostSyncing()) {
		t.Fatalf("expected syncing status %q visible; texts=%v", app.msgs().NewThreadPickerHostSyncing(), tt.Texts())
	}
	if !tt.HasText(app.msgs().NewThreadPickerHostOffline()) {
		t.Fatalf("expected offline status %q visible; texts=%v", app.msgs().NewThreadPickerHostOffline(), tt.Texts())
	}

	syncOpt, ok := tt.AccessByRole(ui.RoleListItem, "SyncingRepo")
	if !ok || !syncOpt.Disabled {
		t.Fatalf("expected SyncingRepo option to be Disabled; ok=%v acc=%+v", ok, syncOpt)
	}
	offOpt, ok := tt.AccessByRole(ui.RoleListItem, "OfflineRepo")
	if !ok || !offOpt.Disabled {
		t.Fatalf("expected OfflineRepo option to be Disabled; ok=%v acc=%+v", ok, offOpt)
	}

	// Clicking unavailable rows must NOT close the popover or invoke session.create.
	clickAccessCenter(t, tt, syncOpt)
	clickAccessCenter(t, tt, offOpt)
	tt.Frame()
	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover to stay open after clicking disabled rows")
	}
	if calls := srv.CreateCalls(); len(calls) != 0 {
		t.Fatalf("expected 0 session.create RPC calls from unavailable hosts, got %+v", calls)
	}

	// Clicking pinned + Open project… closes popover and opens Open Project modal.
	openProjFooter, ok := tt.AccessByRole(ui.RoleButton, app.msgs().NewThreadPickerOpenProject())
	if !ok || openProjFooter.Disabled {
		t.Fatalf("expected enabled footer button %q; ok=%v acc=%+v", app.msgs().NewThreadPickerOpenProject(), ok, openProjFooter)
	}
	clickAccessCenter(t, tt, openProjFooter)
	tt.Frame()

	if app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover closed after clicking + Open project…")
	}
	if !ensureBool(&app.projectModalOpen).Peek() {
		t.Fatalf("expected Open Project modal open after clicking + Open project…")
	}

	assertZeroReactiveHygiene(t, tt, "new-thread-picker-offline-syncing")
}

func TestNewThreadProjectButtonWithZeroProjectsOpensProjectModal(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	app.projects = nil
	app.flatThreads = nil
	app.activeThreadID = ""
	app.projectModalDismissedEmpty = true
	app.notifyWorkspace()

	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()

	btn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok {
		t.Fatalf("expected SidebarNewThread button present with 0 projects")
	}
	if btn.Disabled {
		t.Fatalf("expected SidebarNewThread button ENABLED with 0 projects (when not in-flight); acc=%+v", btn)
	}

	clickAccessCenter(t, tt, btn)
	tt.Frame()

	if app.IsNewThreadProjectPickerOpen() {
		t.Fatalf("expected popover NOT to open when 0 projects exist")
	}
	if !ensureBool(&app.projectModalOpen).Peek() {
		t.Fatalf("expected clicking btn-sidebar-new-thread with 0 projects to directly open Open Project modal")
	}

	// Verify sessionCreateInFlight disables the button even with 0 projects.
	app.closeOpenProjectModal(true)
	app.sessionCreateInFlight = true
	app.notifySidebar()
	tt.Frame()

	disabledBtn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok || !disabledBtn.Disabled {
		t.Fatalf("expected SidebarNewThread disabled while sessionCreateInFlight; ok=%v acc=%+v", ok, disabledBtn)
	}

	assertZeroReactiveHygiene(t, tt, "new-thread-picker-zero-projects")
}

func TestNewThreadProjectPopoverBilingualLocalesAndActionDesc(t *testing.T) {
	for _, loc := range []string{"en-US", "zh-CN"} {
		t.Run(loc, func(t *testing.T) {
			app := New(Options{
				Headless:      true,
				InitialLocale: loc,
			})
			defer app.Close()

			app.projects = []*projectGroup{
				{ID: "proj-1", HostID: "host-local", Name: "SkeinCore", HostCapsule: "local", RootPath: "/repo/skein"},
				{ID: "proj-2", HostID: "host-local", Name: "DocsFolder", HostCapsule: "local", RootPath: "/repo/docs", WorkspaceKind: protocol.WorkspaceKindFolder},
			}
			app.selectedProjIdx = 0
			app.selectedProjectID = "proj-1"
			app.rebuildFlatThreads()

			tt := ui.NewTester(app.View, 1380, 860)
			tt.Frame()

			if got := app.localizedActionDesc(actionNewThreadProjectPicker, ""); got != app.msgs().ActionDescNewThreadChooseProject() {
				t.Fatalf("localizedActionDesc(%s) = %q, want %q", loc, got, app.msgs().ActionDescNewThreadChooseProject())
			}

			btn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
			if !ok {
				t.Fatalf("missing SidebarNewThread button in %s", loc)
			}
			clickAccessCenter(t, tt, btn)
			tt.Frame()

			if !tt.HasText(app.msgs().NewThreadPickerTitle()) {
				t.Fatalf("%s: missing title %q; texts=%v", loc, app.msgs().NewThreadPickerTitle(), tt.Texts())
			}
			if !tt.HasText(app.msgs().NewThreadPickerOpenProject()) {
				t.Fatalf("%s: missing footer %q; texts=%v", loc, app.msgs().NewThreadPickerOpenProject(), tt.Texts())
			}

			ensureString(&app.newThreadProjQuery).Set("no-match-xyz")
			app.notifyOverlay()
			tt.Frame()
			if !tt.HasText(app.msgs().NewThreadPickerNoMatches()) {
				t.Fatalf("%s: missing no-matches text %q; texts=%v", loc, app.msgs().NewThreadPickerNoMatches(), tt.Texts())
			}

			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if app.IsNewThreadProjectPickerOpen() {
				t.Fatalf("%s: expected Esc to close popover", loc)
			}

			assertZeroReactiveHygiene(t, tt, "new-thread-picker-locale-"+loc)
		})
	}
}
