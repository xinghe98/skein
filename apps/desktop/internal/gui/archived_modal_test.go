package gui

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestArchivedSessionsContextMenuModalDeleteAndReactiveHygiene(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	target := app.activeThread()
	if target == nil {
		t.Fatal("expected initial active thread")
	}
	origID := target.ID
	origTitle := target.Title
	initialCount := len(app.flatThreads)

	// 1. Right-click thread row -> choose "Archive" removes it from active sidebar and records in archivedThreads.
	rowRect, okRow := tt.Find(origTitle)
	if !okRow || rowRect.W <= 0 || rowRect.H <= 0 {
		t.Fatalf("expected sidebar thread row %q rendered; texts=%v", origTitle, tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: rowRect.X + rowRect.W/2, Y: rowRect.Y + rowRect.H/2})
	if err := tt.ChooseMenuItem("Archive"); err != nil {
		t.Fatalf("choose Archive from context menu: %v", err)
	}
	tt.Frame()

	if len(app.flatThreads) != initialCount-1 {
		t.Fatalf("expected %d active threads after archive, got %d", initialCount-1, len(app.flatThreads))
	}
	for _, item := range app.flatThreads {
		if item.ID == origID {
			t.Fatalf("archived thread %q still present in active flatThreads", origID)
		}
	}
	if len(app.archivedThreads) != 1 || app.archivedThreads[0].ID != origID {
		t.Fatalf("expected archivedThreads to contain %q, got %+v", origID, app.archivedThreads)
	}

	// 2. Click sidebar footer archived entry button -> opens Archived Sessions modal.
	//    Entry button stays compact 28x28 icon-only without a count badge.
	archBtn, okBtn := tt.AccessByRole(ui.RoleButton, "View archived sessions")
	if !okBtn {
		t.Fatalf("missing sidebar archived sessions button; access=%+v", tt.AccessAll())
	}
	if archBtn.Bounds.W != 28 || archBtn.Bounds.H != 28 {
		t.Fatalf("expected archived footer button to stay 28x28 icon-only without count badge, got %.1fx%.1f", archBtn.Bounds.W, archBtn.Bounds.H)
	}
	tt.ClickAt(ui.Point{X: archBtn.Bounds.X + archBtn.Bounds.W/2, Y: archBtn.Bounds.Y + archBtn.Bounds.H/2})
	if !app.IsArchivedModalOpen() {
		t.Fatal("expected Archived Sessions modal open after clicking footer button")
	}
	if !tt.HasText("Archived Sessions") || !tt.HasText(origTitle) || !tt.HasText("Reactivate") {
		t.Fatalf("expected modal header, archived title %q, and Reactivate button; texts=%v", origTitle, tt.Texts())
	}

	// 3. Switch to zh-CN while open -> bilingual modal copy updates immediately.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	if !tt.HasText("已归档会话") || !tt.HasText("重新激活") {
		t.Fatalf("expected zh-CN archived modal strings; texts=%v", tt.Texts())
	}

	// 4. Escape dismisses modal and restores Vim NORMAL mode.
	tt.Key(0, ui.KeyEscape)
	if app.IsArchivedModalOpen() {
		t.Fatal("expected Esc to close Archived Sessions modal")
	}
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Vim ModeNormal after closing modal, got %s", app.Vim().Mode())
	}

	// 5. Switch back to en-US, reopen via ActionRegistry, reactivate restores thread into active sidebar.
	app.localeOverride = "en-US"
	app.notifyAll()
	if err := app.vim.Registry().Execute(actionArchivedOpen, nil); err != nil {
		t.Fatalf("execute %s: %v", actionArchivedOpen, err)
	}
	tt.Frame()
	if !app.IsArchivedModalOpen() {
		t.Fatal("expected actionArchivedOpen to open Archived Sessions modal")
	}
	if err := tt.Click("Reactivate"); err != nil {
		t.Fatalf("click Reactivate: %v", err)
	}
	tt.Frame()
	if len(app.archivedThreads) != 0 {
		t.Fatalf("expected 0 archived threads after reactivate, got %d", len(app.archivedThreads))
	}
	if !tt.HasText("No archived sessions") {
		t.Fatalf("expected empty state after reactivating last archived thread; texts=%v", tt.Texts())
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("expected %d active threads after reactivate, got %d", initialCount, len(app.flatThreads))
	}
	foundRestored := false
	for _, item := range app.flatThreads {
		if item.ID == origID {
			foundRestored = true
			break
		}
	}
	if !foundRestored {
		t.Fatalf("reactivated thread %q not restored to active flatThreads", origID)
	}

	// 6. Archive again, open modal, click Delete -> confirm deletes archived thread cleanly.
	app.closeArchivedModal()
	tt.Frame()
	app.archiveThread(target, true)
	tt.Frame()
	app.openArchivedModal()
	tt.Frame()
	delBtn, okDel := tt.AccessByRole(ui.RoleButton, "Delete")
	if !okDel {
		t.Fatalf("expected Delete button inside archived row; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: delBtn.Bounds.X + delBtn.Bounds.W/2, Y: delBtn.Bounds.Y + delBtn.Bounds.H/2})
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected Delete confirmation modal open from archived row Delete button")
	}
	app.confirmDeleteThread()
	tt.Frame()
	if len(app.archivedThreads) != 0 {
		t.Fatalf("expected deleted archived thread removed from archivedThreads, got %+v", app.archivedThreads)
	}

	// 7. Zero reactive hygiene violations.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(s), s)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}

type archivedArchiveRPC struct {
	SessionID string
	Archived  bool
}

type archivedMockDaemon struct {
	mu           sync.Mutex
	project      protocol.Project
	worktrees    []protocol.WorktreeInfo
	sessions     map[string]protocol.Session
	archiveCalls []archivedArchiveRPC
	listArchived int
}

func (m *archivedMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *archivedMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &archivedPipeStream{r: s2cR, w: c2sW}
	srv := &archivedPipeStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *archivedMockDaemon) serve(s *archivedPipeStream) {
	defer s.Close()
	for {
		raw, err := s.ReadFrame(context.Background())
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
			_ = s.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				HostID:        "host-arch",
				HostName:      "archbox",
				DaemonVersion: "0.1.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    1,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodDaemonPing:
			sendOK(map[string]any{"pong": true, "schema_version": protocol.SchemaVersion})
		case protocol.MethodDaemonInfo:
			sendOK(map[string]any{"host_id": "host-arch", "host_name": "archbox", "schema_version": protocol.SchemaVersion})
		case protocol.MethodProjectList:
			m.mu.Lock()
			proj := m.project
			m.mu.Unlock()
			sendOK(map[string]any{"projects": []protocol.Project{proj}})
		case protocol.MethodWorktreeList:
			m.mu.Lock()
			wts := append([]protocol.WorktreeInfo(nil), m.worktrees...)
			m.mu.Unlock()
			sendOK(map[string]any{"worktrees": wts})
		case protocol.MethodSessionList:
			var p struct {
				IncludeArchived bool `json:"include_archived"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			if p.IncludeArchived {
				m.listArchived++
			}
			out := make([]protocol.Session, 0, len(m.sessions))
			for _, sess := range m.sessions {
				if sess.Archived && !p.IncludeArchived {
					continue
				}
				out = append(out, sess)
			}
			m.mu.Unlock()
			sendOK(map[string]any{"sessions": out})
		case protocol.MethodSessionGet:
			var p struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			sess, ok := m.sessions[p.SessionID]
			m.mu.Unlock()
			if !ok {
				resp, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error": map[string]any{
						"code":       -32000,
						"error_code": protocol.ErrSessionNotFound,
						"message":    "not found",
					},
				})
				_ = s.WriteFrame(context.Background(), resp)
				continue
			}
			sendOK(map[string]any{"session": sess})
		case protocol.MethodSessionArchive:
			var p struct {
				SessionID string `json:"session_id"`
				Archived  bool   `json:"archived"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.archiveCalls = append(m.archiveCalls, archivedArchiveRPC{
				SessionID: p.SessionID,
				Archived:  p.Archived,
			})
			if sess, ok := m.sessions[p.SessionID]; ok {
				sess.Archived = p.Archived
				sess.UpdatedAt = time.Now().UTC()
				m.sessions[p.SessionID] = sess
			}
			m.mu.Unlock()
			sendOK(map[string]any{"ok": true})
		case protocol.MethodSessionDelete:
			var p struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			delete(m.sessions, p.SessionID)
			m.mu.Unlock()
			sendOK(map[string]any{"ok": true})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true, "last_seq": 1})
		default:
			sendOK(map[string]any{})
		}
	}
}

type archivedPipeStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	mu  sync.Mutex
	dec *json.Decoder
}

func (p *archivedPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (p *archivedPipeStream) ReadFrame(context.Context) ([]byte, error) {
	if p.dec == nil {
		p.dec = json.NewDecoder(p.r)
	}
	var raw json.RawMessage
	if err := p.dec.Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (p *archivedPipeStream) WriteFrame(_ context.Context, frame []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := p.w.Write(append(append([]byte(nil), frame...), '\n'))
	return err
}

func (p *archivedPipeStream) Close() error {
	_ = p.r.Close()
	return p.w.Close()
}

func waitUntilGUI(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
}

func TestArchivedSessionsMockDaemonListFilterReactivateAndArchive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	mockSrv := &archivedMockDaemon{
		project: protocol.Project{
			ID:            "proj-arch",
			HostID:        "host-arch",
			Name:          "skein-core",
			RootPath:      "/repo/skein",
			DefaultBranch: "main",
		},
		worktrees: []protocol.WorktreeInfo{
			{ID: "wt-main", ProjectID: "proj-arch", Name: "main", Branch: "main", IsMain: true},
			{ID: "wt-cache", ProjectID: "proj-arch", Name: "cache", Branch: "feat/cache-layer", IsMain: false},
		},
		sessions: map[string]protocol.Session{
			"sess-active": {
				ID:         "sess-active",
				HostID:     "host-arch",
				ProjectID:  "proj-arch",
				WorktreeID: "wt-main",
				Title:      "Active Feature Thread",
				Harness:    protocol.HarnessCodex,
				Status:     protocol.SessionIdle,
				CreatedAt:  t0,
				UpdatedAt:  t0.Add(3 * time.Hour),
			},
			"sess-arch-1": {
				ID:         "sess-arch-1",
				HostID:     "host-arch",
				ProjectID:  "proj-arch",
				WorktreeID: "wt-main",
				Title:      "Legacy Auth Migration",
				Harness:    protocol.HarnessOpenCode,
				Status:     protocol.SessionIdle,
				Archived:   true,
				CreatedAt:  t0,
				UpdatedAt:  t0.Add(1 * time.Hour),
			},
			"sess-arch-2": {
				ID:         "sess-arch-2",
				HostID:     "host-arch",
				ProjectID:  "proj-arch",
				WorktreeID: "wt-cache",
				Title:      "Old Cache Refactor",
				Harness:    protocol.HarnessOMP,
				Status:     protocol.SessionIdle,
				Archived:   true,
				CreatedAt:  t0,
				UpdatedAt:  t0.Add(2 * time.Hour),
			},
		},
	}

	pool := client.NewPool(client.PoolOptions{LocalDialer: mockSrv, DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-arch",
		Name:          "archbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://archbox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-arch"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListProjects(ctx, "host-arch"); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := pool.ListWorktrees(ctx, "host-arch", "proj-arch"); err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-arch", "", false); err != nil {
		t.Fatalf("ListSessions active: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 900)
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Active Feature Thread")
	}, "initial active thread synced from mock daemon")

	// Archived sessions must NOT leak into active sidebar before reactivation.
	if tt.HasText("Legacy Auth Migration") || tt.HasText("Old Cache Refactor") {
		t.Fatalf("archived sessions must not appear in active sidebar; texts=%v", tt.Texts())
	}

	// 1. Open Archived Sessions modal via ActionRegistry -> fetches via ListSessions(..., true).
	if err := app.vim.Registry().Execute(actionArchivedOpen, nil); err != nil {
		t.Fatalf("execute %s: %v", actionArchivedOpen, err)
	}
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Old Cache Refactor") && tt.HasText("Legacy Auth Migration")
	}, "archived sessions loaded in modal")

	// Sorted desc by UpdatedAt: sess-arch-2 (t0+2h) before sess-arch-1 (t0+1h).
	if len(app.archivedThreads) != 2 || app.archivedThreads[0].ID != "sess-arch-2" || app.archivedThreads[1].ID != "sess-arch-1" {
		t.Fatalf("expected archivedThreads sorted by UpdatedAt desc [sess-arch-2, sess-arch-1], got %+v", app.archivedThreads)
	}
	if !tt.HasText("feat/cache-layer") {
		t.Fatalf("expected archived worktree branch rendered in modal; texts=%v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if txt == "2" {
			t.Fatalf("archived sessions drawer/modal must not render count badge '2'; texts=%v", tt.Texts())
		}
	}
	// Verify StateSnapshot.Sessions still excludes archived sessions.
	snap := pool.Snapshot()
	if _, leaked := snap.Sessions["sess-arch-1"]; leaked {
		t.Fatal("ListSessions(includeArchived=true) must not leak archived session into StateSnapshot.Sessions")
	}

	// 2. Search filtering narrows visible rows by title/branch.
	app.archivedQuery.Set("Cache")
	app.notifyArchived()
	tt.Frame()
	if !tt.HasText("Old Cache Refactor") || tt.HasText("Legacy Auth Migration") {
		t.Fatalf("expected search filter 'Cache' to show only Old Cache Refactor; texts=%v", tt.Texts())
	}

	// 3. Click Reactivate on Old Cache Refactor -> calls session.archive(archived: false) and restores to active sidebar.
	if err := tt.Click("Reactivate"); err != nil {
		t.Fatalf("click Reactivate on filtered Old Cache Refactor: %v", err)
	}
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		mockSrv.mu.Lock()
		defer mockSrv.mu.Unlock()
		for _, c := range mockSrv.archiveCalls {
			if c.SessionID == "sess-arch-2" && !c.Archived {
				return true
			}
		}
		return false
	}, "session.archive(archived=false) RPC for sess-arch-2")

	app.closeArchivedModal()
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		for _, th := range app.flatThreads {
			if th.ID == "sess-arch-2" {
				return true
			}
		}
		return false
	}, "reactivated sess-arch-2 restored into active sidebar")

	// 4. Archive an active session -> calls session.archive(archived: true), removes from active sidebar, appears in archived list.
	var activeTarget *threadItem
	for _, th := range app.flatThreads {
		if th.ID == "sess-active" {
			activeTarget = th
			break
		}
	}
	if activeTarget == nil {
		t.Fatal("expected sess-active in active flatThreads")
	}
	app.archiveThread(activeTarget, true)
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		mockSrv.mu.Lock()
		defer mockSrv.mu.Unlock()
		for _, c := range mockSrv.archiveCalls {
			if c.SessionID == "sess-active" && c.Archived {
				return true
			}
		}
		return false
	}, "session.archive(archived=true) RPC for sess-active")

	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		for _, th := range app.flatThreads {
			if th.ID == "sess-active" {
				return false
			}
		}
		return true
	}, "sess-active removed from active flatThreads after archive")

	app.openArchivedModal()
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Active Feature Thread") && tt.HasText("Legacy Auth Migration")
	}, "newly archived Active Feature Thread visible in modal")
}
