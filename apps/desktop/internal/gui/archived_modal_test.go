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

type archivedTurnSendRPC struct {
	SessionID string
	Prompt    string
}

type archivedMockDaemon struct {
	mu            sync.Mutex
	project       protocol.Project
	worktrees     []protocol.WorktreeInfo
	sessions      map[string]protocol.Session
	sessionEvents map[string][]protocol.EventEnvelope
	nextSeq       uint64
	archiveCalls  []archivedArchiveRPC
	turnSendCalls []archivedTurnSendRPC
	setStateCalls []protocol.SetSessionStateParams
	replayCalls   []protocol.ReplayEventsParams
	replayGates   map[string]chan struct{}
	replayEntered map[string]chan struct{}
	listArchived  int
}

func (m *archivedMockDaemon) currentSeqLocked() uint64 {
	cur := m.nextSeq
	if cur == 0 {
		cur = 1
	}
	for _, evs := range m.sessionEvents {
		for _, ev := range evs {
			if ev.Seq > cur {
				cur = ev.Seq
			}
		}
	}
	if cur > m.nextSeq {
		m.nextSeq = cur
	}
	return cur
}

func mustMarshalRawJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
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
			m.mu.Lock()
			curSeq := m.currentSeqLocked()
			m.mu.Unlock()
			sendOK(protocol.AuthHandshakeResponse{
				HostID:        "host-arch",
				HostName:      "archbox",
				DaemonVersion: "0.1.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    curSeq,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			if p.SessionID != "" {
				m.replayCalls = append(m.replayCalls, p)
			}
			var gate chan struct{}
			var entered chan struct{}
			if p.SessionID != "" {
				gate = m.replayGates[p.SessionID]
				entered = m.replayEntered[p.SessionID]
			}
			m.mu.Unlock()
			if entered != nil {
				select {
				case entered <- struct{}{}:
				default:
				}
			}
			respondReplay := func(reqID json.RawMessage, rp protocol.ReplayEventsParams) {
				m.mu.Lock()
				curSeq := m.currentSeqLocked()
				var events []protocol.EventEnvelope
				if rp.SessionID != "" {
					for _, ev := range m.sessionEvents[rp.SessionID] {
						if ev.Seq > rp.AfterSeq {
							events = append(events, ev)
						}
					}
				}
				m.mu.Unlock()
				resp, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      reqID,
					"result":  protocol.ReplayEventsResult{Events: events, CurrentSeq: curSeq, HasMore: false},
				})
				_ = s.WriteFrame(context.Background(), resp)
			}
			if gate != nil {
				reqIDCopy := append(json.RawMessage(nil), req.ID...)
				go func(g chan struct{}, id json.RawMessage, rp protocol.ReplayEventsParams) {
					<-g
					respondReplay(id, rp)
				}(gate, reqIDCopy, p)
				continue
			}
			respondReplay(req.ID, p)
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
		case protocol.MethodSessionSetState:
			var p protocol.SetSessionStateParams
			_ = json.Unmarshal(req.Params, &p)
			now := time.Now().UTC()
			m.mu.Lock()
			m.setStateCalls = append(m.setStateCalls, p)
			sess, ok := m.sessions[p.SessionID]
			var pushed *protocol.EventEnvelope
			if ok {
				if p.Unread != nil {
					sess.Unread = *p.Unread
				}
				if p.Muted != nil {
					sess.Muted = *p.Muted
				}
				if p.Pinned != nil && !sess.Archived {
					sess.Pinned = *p.Pinned
				}
				sess.UpdatedAt = now
				seq := m.currentSeqLocked() + 1
				m.nextSeq = seq
				sess.LastSeq = seq
				m.sessions[p.SessionID] = sess
				evUpd := protocol.EventEnvelope{
					Seq:       seq,
					SessionID: p.SessionID,
					Type:      protocol.EventSessionUpdated,
					Timestamp: now,
					Payload:   mustMarshalRawJSON(sess),
				}
				if m.sessionEvents == nil {
					m.sessionEvents = make(map[string][]protocol.EventEnvelope)
				}
				m.sessionEvents[p.SessionID] = append(m.sessionEvents[p.SessionID], evUpd)
				pushed = &evUpd
			}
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
			if pushed != nil {
				notif, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"method":  protocol.NotifyEvent,
					"params":  *pushed,
				})
				_ = s.WriteFrame(context.Background(), notif)
			}
			sendOK(map[string]any{"session": sess})
		case protocol.MethodTurnSend:
			var p protocol.SendTurnParams
			_ = json.Unmarshal(req.Params, &p)
			now := time.Now().UTC()
			m.mu.Lock()
			m.turnSendCalls = append(m.turnSendCalls, archivedTurnSendRPC{
				SessionID: p.SessionID,
				Prompt:    p.Prompt,
			})
			turnID := "turn-auto-reactivate-1"
			if len(m.turnSendCalls) > 1 {
				turnID = "turn-auto-reactivate-" + string(rune('0'+min(9, len(m.turnSendCalls))))
			}
			var pushed []protocol.EventEnvelope
			if sess, ok := m.sessions[p.SessionID]; ok {
				wasArchived := sess.Archived
				sess.Archived = false
				sess.Status = protocol.SessionRunning
				sess.UpdatedAt = now
				if wasArchived {
					seq := m.currentSeqLocked() + 1
					m.nextSeq = seq
					sess.LastSeq = seq
					m.sessions[p.SessionID] = sess
					evUpd := protocol.EventEnvelope{
						Seq:       seq,
						SessionID: p.SessionID,
						Type:      protocol.EventSessionUpdated,
						Timestamp: now,
						Payload:   mustMarshalRawJSON(sess),
					}
					if m.sessionEvents == nil {
						m.sessionEvents = make(map[string][]protocol.EventEnvelope)
					}
					m.sessionEvents[p.SessionID] = append(m.sessionEvents[p.SessionID], evUpd)
					pushed = append(pushed, evUpd)
				}
				seq := m.currentSeqLocked() + 1
				m.nextSeq = seq
				sess.LastSeq = seq
				m.sessions[p.SessionID] = sess
				evTurn := protocol.EventEnvelope{
					Seq:       seq,
					SessionID: p.SessionID,
					TurnID:    turnID,
					Type:      protocol.EventTurnStarted,
					Timestamp: now,
					Payload: mustMarshalRawJSON(struct {
						protocol.TurnStartedPayload
						ClientMsgID string `json:"client_msg_id,omitempty"`
					}{
						TurnStartedPayload: protocol.TurnStartedPayload{
							TurnID:  turnID,
							Prompt:  p.Prompt,
							Harness: sess.Harness,
						},
						ClientMsgID: p.ClientMsgID,
					}),
				}
				if m.sessionEvents == nil {
					m.sessionEvents = make(map[string][]protocol.EventEnvelope)
				}
				m.sessionEvents[p.SessionID] = append(m.sessionEvents[p.SessionID], evTurn)
				pushed = append(pushed, evTurn)
			}
			m.mu.Unlock()
			for _, ev := range pushed {
				notif, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"method":  protocol.NotifyEvent,
					"params":  ev,
				})
				_ = s.WriteFrame(context.Background(), notif)
			}
			sendOK(protocol.SendTurnResult{
				Action:      "started",
				SessionID:   p.SessionID,
				TurnID:      turnID,
				ClientMsgID: p.ClientMsgID,
			})
		case protocol.MethodEventsSubscribe:
			m.mu.Lock()
			curSeq := m.currentSeqLocked()
			m.mu.Unlock()
			sendOK(map[string]any{"subscribed": true, "last_seq": curSeq})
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

func TestArchivedSessionClickViewAndSendAutoReactivates(t *testing.T) {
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

	// 1. Archive the active thread and open the Archived Sessions modal.
	app.archiveThread(target, true)
	tt.Frame()
	if len(app.flatThreads) != initialCount-1 {
		t.Fatalf("expected %d active threads after archive, got %d", initialCount-1, len(app.flatThreads))
	}
	app.openArchivedModal()
	tt.Frame()
	if !app.IsArchivedModalOpen() {
		t.Fatal("expected Archived Sessions modal open")
	}

	// 2. Click the archived thread row title (NOT Reactivate).
	if err := tt.Click(origTitle); err != nil {
		t.Fatalf("click archived row %q: %v", origTitle, err)
	}
	tt.Frame()

	if app.IsArchivedModalOpen() {
		t.Fatal("expected Archived Sessions modal to close after clicking archived thread row")
	}
	cur := app.activeThread()
	if cur == nil || cur.ID != origID || !cur.Archived {
		t.Fatalf("expected viewing archived thread %q with Archived=true, got %+v", origID, cur)
	}
	for _, item := range app.flatThreads {
		if item.ID == origID {
			t.Fatalf("viewing archived thread %q must NOT leak into active flatThreads", origID)
		}
	}

	// 3. Inline archived banner is visible in en-US and header pin button is hidden + guarded.
	const enBanner = "This session is archived. Sending a message will reactivate it."
	const zhBanner = "当前会话已归档，发送消息将自动重新激活。"
	if !tt.HasText(enBanner) {
		t.Fatalf("expected en-US archived banner %q; texts=%v", enBanner, tt.Texts())
	}
	if _, hasPin := tt.AccessByRole(ui.RoleButton, "Pin"); hasPin {
		t.Fatal("expected header Pin button hidden while viewing archived session")
	}
	if _, hasUnpin := tt.AccessByRole(ui.RoleButton, "Unpin"); hasUnpin {
		t.Fatal("expected header Unpin button hidden while viewing archived session")
	}
	app.setThreadPinned(cur, true)
	if cur.Pinned {
		t.Fatal("expected setThreadPinned to be a no-op for archived session")
	}

	// 4. Switching to zh-CN updates the inline banner copy immediately.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	if !tt.HasText(zhBanner) {
		t.Fatalf("expected zh-CN archived banner %q; texts=%v", zhBanner, tt.Texts())
	}

	// 5. Switch back to en-US and send a message via composer -> auto-reactivates thread.
	app.localeOverride = "en-US"
	app.notifyAll()
	tt.Frame()
	app.composerDraft = "continue this task"
	app.submitPrompt()
	tt.Frame()

	curAfter := app.activeThread()
	if curAfter == nil || curAfter.ID != origID || curAfter.Archived {
		t.Fatalf("expected thread %q auto-reactivated with Archived=false, got %+v", origID, curAfter)
	}
	if app.viewingArchivedThread != nil {
		t.Fatalf("expected viewingArchivedThread cleared after auto-reactivation, got %+v", app.viewingArchivedThread)
	}
	if len(app.archivedThreads) != 0 {
		t.Fatalf("expected archivedThreads empty after auto-reactivation, got %+v", app.archivedThreads)
	}
	foundInFlat := false
	for _, item := range app.flatThreads {
		if item.ID == origID && !item.Archived {
			foundInFlat = true
			break
		}
	}
	if !foundInFlat {
		t.Fatalf("expected reactivated thread %q restored to active flatThreads", origID)
	}
	if tt.HasText(enBanner) {
		t.Fatalf("expected archived banner hidden after auto-reactivation; texts=%v", tt.Texts())
	}
	if _, hasPin := tt.AccessByRole(ui.RoleButton, "Pin"); !hasPin {
		t.Fatalf("expected header Pin button visible after reactivation; access=%+v", tt.AccessAll())
	}
	foundUserMsg := false
	for _, msg := range curAfter.Messages {
		if msg != nil && msg.Role == protocol.RoleUser && msg.Content == "continue this task" {
			foundUserMsg = true
			break
		}
	}
	if !foundUserMsg {
		t.Fatalf("expected sent message %q in reactivated thread timeline, got %+v", "continue this task", curAfter.Messages)
	}

	// 6. Zero reactive hygiene violations.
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

func TestArchivedSessionLivePoolClickHydrateAndSendAutoReactivates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	archivedSess := protocol.Session{
		ID:         "sess-arch-hist",
		HostID:     "host-arch",
		ProjectID:  "proj-arch",
		WorktreeID: "wt-main",
		Title:      "Archived History Thread",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionStopped,
		Archived:   true,
		CreatedAt:  t0,
		UpdatedAt:  t0.Add(2 * time.Hour),
	}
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
			"sess-arch-hist": archivedSess,
		},
		sessionEvents: map[string][]protocol.EventEnvelope{
			"sess-arch-hist": {
				{
					Seq:       2,
					SessionID: "sess-arch-hist",
					TurnID:    "turn-hist-1",
					Type:      protocol.EventTurnStarted,
					Timestamp: t0.Add(10 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnStartedPayload{
						TurnID:  "turn-hist-1",
						Prompt:  "Previous question before archive",
						Harness: protocol.HarnessCodex,
					}),
				},
				{
					Seq:       3,
					SessionID: "sess-arch-hist",
					TurnID:    "turn-hist-1",
					Type:      protocol.EventMessageCompleted,
					Timestamp: t0.Add(11 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.MessageCompletedPayload{
						MessageID: "msg-hist-1",
						Role:      protocol.RoleAssistant,
						Content:   "Previous answer before archive",
					}),
				},
				{
					Seq:       4,
					SessionID: "sess-arch-hist",
					TurnID:    "turn-hist-1",
					Type:      protocol.EventTurnCompleted,
					Timestamp: t0.Add(12 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnCompletedPayload{
						TurnID:     "turn-hist-1",
						StopReason: "end_turn",
					}),
				},
				{
					Seq:       5,
					SessionID: "sess-arch-hist",
					Type:      protocol.EventSessionUpdated,
					Timestamp: t0.Add(2 * time.Hour),
					Payload:   mustMarshalRawJSON(archivedSess),
				},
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

	// 1. Open Archived Sessions modal and wait for archived session row.
	app.openArchivedModal()
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Archived History Thread")
	}, "archived session row loaded in modal")

	// 2. Click archived session row title (NOT Reactivate).
	if err := tt.Click("Archived History Thread"); err != nil {
		t.Fatalf("click Archived History Thread row: %v", err)
	}
	tt.Frame()
	if app.IsArchivedModalOpen() {
		t.Fatal("expected archived modal closed after clicking row")
	}

	// 3. Wait for full historical messages to hydrate into viewingArchivedThread while keeping it archived.
	const enBanner = "This session is archived. Sending a message will reactivate it."
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		if cur == nil || cur.ID != "sess-arch-hist" || !cur.Archived {
			return false
		}
		hasQ, hasA := false, false
		for _, m := range cur.Messages {
			if m == nil {
				continue
			}
			if m.Content == "Previous question before archive" {
				hasQ = true
			}
			if m.Content == "Previous answer before archive" {
				hasA = true
			}
		}
		return hasQ && hasA
	}, "archived session history hydrated into active viewingArchivedThread")

	for _, item := range app.flatThreads {
		if item.ID == "sess-arch-hist" {
			t.Fatal("archived session must remain absent from active flatThreads before sending")
		}
	}
	if _, leaked := pool.Snapshot().Sessions["sess-arch-hist"]; leaked {
		t.Fatal("archived session must remain absent from pool StateSnapshot.Sessions before sending")
	}
	if !tt.HasText(enBanner) {
		t.Fatalf("expected inline archived banner visible while viewing archived session; texts=%v", tt.Texts())
	}
	if _, hasPin := tt.AccessByRole(ui.RoleButton, "Pin"); hasPin {
		t.Fatal("expected Pin button hidden while viewing archived session")
	}

	// 4. Send a message via composer -> turn.send auto-unarchives and seamlessly promotes thread into active flatThreads.
	app.composerDraft = "follow up after archive"
	app.submitPrompt()

	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		mockSrv.mu.Lock()
		sent := false
		for _, c := range mockSrv.turnSendCalls {
			if c.SessionID == "sess-arch-hist" && c.Prompt == "follow up after archive" {
				sent = true
				break
			}
		}
		mockSrv.mu.Unlock()
		if !sent {
			return false
		}
		cur := app.activeThread()
		if cur == nil || cur.ID != "sess-arch-hist" || cur.Archived || app.viewingArchivedThread != nil {
			return false
		}
		inFlat := false
		for _, item := range app.flatThreads {
			if item.ID == "sess-arch-hist" {
				inFlat = true
				break
			}
		}
		return inFlat && !tt.HasText(enBanner)
	}, "turn.send auto-reactivation and seamless promotion into active flatThreads")

	for _, item := range app.archivedThreads {
		if item != nil && item.ID == "sess-arch-hist" {
			t.Fatalf("expected reactivated session removed from archivedThreads, got %+v", app.archivedThreads)
		}
	}
	cur := app.activeThread()
	if cur == nil || cur.ID != "sess-arch-hist" || cur.Archived {
		t.Fatalf("expected sess-arch-hist to remain active after promotion, got %+v", cur)
	}
	if _, hasPin := tt.AccessByRole(ui.RoleButton, "Pin"); !hasPin {
		t.Fatalf("expected header Pin button visible after promotion; access=%+v", tt.AccessAll())
	}
	hasHistQ, hasHistA, hasFollowUp := false, false, false
	for _, m := range cur.Messages {
		if m == nil {
			continue
		}
		switch m.Content {
		case "Previous question before archive":
			hasHistQ = true
		case "Previous answer before archive":
			hasHistA = true
		case "follow up after archive":
			hasFollowUp = true
		}
	}
	if !hasHistQ || !hasHistA || !hasFollowUp {
		t.Fatalf("expected historical + follow-up messages preserved after reactivation; got %+v", cur.Messages)
	}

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

func indexOfTimelineContent(msgs []*timelineMessage, want string) int {
	for i, m := range msgs {
		if m != nil && m.Content == want {
			return i
		}
	}
	return -1
}

func countTimelineContent(msgs []*timelineMessage, want string) int {
	n := 0
	for _, m := range msgs {
		if m != nil && m.Content == want {
			n++
		}
	}
	return n
}

func TestArchivedUnreadSessionViewSetStateAndSendAutoReactivates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t0 := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)
	unreadArchivedSess := protocol.Session{
		ID:         "sess-arch-unread",
		HostID:     "local",
		ProjectID:  "proj-arch",
		WorktreeID: "wt-main",
		Title:      "Unread Archived Thread",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		Unread:     true,
		Archived:   true,
		LastSeq:    8,
		CreatedAt:  t0,
		UpdatedAt:  t0.Add(2 * time.Hour),
	}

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
		},
		sessions: map[string]protocol.Session{
			"sess-active": {
				ID:         "sess-active",
				HostID:     "host-arch",
				ProjectID:  "proj-arch",
				WorktreeID: "wt-main",
				Title:      "Active Baseline Thread",
				Harness:    protocol.HarnessCodex,
				Status:     protocol.SessionIdle,
				CreatedAt:  t0,
				UpdatedAt:  t0.Add(3 * time.Hour),
			},
			"sess-arch-unread": unreadArchivedSess,
		},
		sessionEvents: map[string][]protocol.EventEnvelope{
			"sess-arch-unread": {
				{
					Seq:       2,
					SessionID: "sess-arch-unread",
					TurnID:    "turn-unread-1",
					Type:      protocol.EventTurnStarted,
					Timestamp: t0.Add(5 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnStartedPayload{
						TurnID:  "turn-unread-1",
						Prompt:  "Unread archive question 1",
						Harness: protocol.HarnessCodex,
					}),
				},
				{
					Seq:       3,
					SessionID: "sess-arch-unread",
					TurnID:    "turn-unread-1",
					Type:      protocol.EventMessageCompleted,
					Timestamp: t0.Add(6 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.MessageCompletedPayload{
						MessageID: "msg-unread-1",
						Role:      protocol.RoleAssistant,
						Content:   "Unread archive answer 1",
					}),
				},
				{
					Seq:       4,
					SessionID: "sess-arch-unread",
					TurnID:    "turn-unread-1",
					Type:      protocol.EventTurnCompleted,
					Timestamp: t0.Add(7 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnCompletedPayload{
						TurnID:     "turn-unread-1",
						StopReason: "end_turn",
					}),
				},
				{
					Seq:       5,
					SessionID: "sess-arch-unread",
					TurnID:    "turn-unread-2",
					Type:      protocol.EventTurnStarted,
					Timestamp: t0.Add(15 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnStartedPayload{
						TurnID:  "turn-unread-2",
						Prompt:  "Unread archive question 2",
						Harness: protocol.HarnessCodex,
					}),
				},
				{
					Seq:       6,
					SessionID: "sess-arch-unread",
					TurnID:    "turn-unread-2",
					Type:      protocol.EventMessageCompleted,
					Timestamp: t0.Add(16 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.MessageCompletedPayload{
						MessageID: "msg-unread-2",
						Role:      protocol.RoleAssistant,
						Content:   "Unread archive answer 2",
					}),
				},
				{
					Seq:       7,
					SessionID: "sess-arch-unread",
					TurnID:    "turn-unread-2",
					Type:      protocol.EventTurnCompleted,
					Timestamp: t0.Add(17 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnCompletedPayload{
						TurnID:     "turn-unread-2",
						StopReason: "end_turn",
					}),
				},
				{
					Seq:       8,
					SessionID: "sess-arch-unread",
					Type:      protocol.EventSessionUpdated,
					Timestamp: t0.Add(2 * time.Hour),
					Payload:   mustMarshalRawJSON(unreadArchivedSess),
				},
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
		return tt.HasText("Active Baseline Thread")
	}, "initial active baseline thread synced")

	// 1. Open Archived Sessions modal and click the unread archived session.
	//    selectActiveThread triggers setThreadUnread(th, false) -> session.set_state while archived.
	app.openArchivedModal()
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Unread Archived Thread")
	}, "unread archived session loaded in modal")

	if err := tt.Click("Unread Archived Thread"); err != nil {
		t.Fatalf("click Unread Archived Thread row: %v", err)
	}

	wantHist := []string{
		"Unread archive question 1",
		"Unread archive answer 1",
		"Unread archive question 2",
		"Unread archive answer 2",
	}

	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		mockSrv.mu.Lock()
		sawUnreadClear := false
		for _, c := range mockSrv.setStateCalls {
			if c.SessionID == "sess-arch-unread" && c.Unread != nil && !*c.Unread {
				sawUnreadClear = true
				break
			}
		}
		mockSrv.mu.Unlock()
		if !sawUnreadClear {
			return false
		}
		cur := app.activeThread()
		if cur == nil || cur.ID != "sess-arch-unread" || !cur.Archived || cur.Unread {
			return false
		}
		for _, w := range wantHist {
			if indexOfTimelineContent(cur.Messages, w) < 0 || !tt.HasText(w) {
				return false
			}
		}
		return true
	}, "unread archived session cleared unread via session.set_state and hydrated full history")

	// Settle across extra frames after session.set_state + EventSessionUpdated(Archived=true)
	// to ensure historical messages are never evicted while viewing the archived session.
	time.Sleep(30 * time.Millisecond)
	app.SyncFromPool()
	tt.Frame()
	if _, leaked := pool.Snapshot().Sessions["sess-arch-unread"]; leaked {
		t.Fatal("session.set_state on an archived session must not leak it into StateSnapshot.Sessions")
	}
	for _, w := range wantHist {
		if indexOfTimelineContent(app.activeThread().Messages, w) < 0 || !tt.HasText(w) {
			t.Fatalf("historical message %q disappeared after session.set_state while archived; texts=%v", w, tt.Texts())
		}
	}

	// 2. Send a composer message to auto-reactivate -> all historical turns + new turn remain visible.
	const followUp = "Follow-up on unread archived thread"
	app.composerDraft = followUp
	app.submitPrompt()

	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		if cur == nil || cur.ID != "sess-arch-unread" || cur.Archived || app.viewingArchivedThread != nil {
			return false
		}
		for _, w := range wantHist {
			if indexOfTimelineContent(cur.Messages, w) < 0 || !tt.HasText(w) {
				return false
			}
		}
		return indexOfTimelineContent(cur.Messages, followUp) >= 0 && tt.HasText(followUp)
	}, "unread archived session auto-reactivated with all historical + follow-up messages rendered")

	cur := app.activeThread()
	allExpected := append(append([]string(nil), wantHist...), followUp)
	prevPos := -1
	for _, exp := range allExpected {
		pos := indexOfTimelineContent(cur.Messages, exp)
		if pos <= prevPos {
			t.Fatalf("expected %q in strictly ascending chronological order (pos=%d, prev=%d); messages=%+v", exp, pos, prevPos, cur.Messages)
		}
		if cnt := countTimelineContent(cur.Messages, exp); cnt != 1 {
			t.Fatalf("expected message %q exactly once, got %d copies", exp, cnt)
		}
		prevPos = pos
	}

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

func TestArchivedSessionSendBeforeReplayFinishesPreservesAndHydratesHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t0 := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)
	coldArchivedSess := protocol.Session{
		ID:         "sess-arch-cold-race",
		HostID:     "host-arch",
		ProjectID:  "proj-arch",
		WorktreeID: "wt-main",
		Title:      "Cold Archived Race Thread",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionStopped,
		Archived:   true,
		LastSeq:    5,
		CreatedAt:  t0,
		UpdatedAt:  t0.Add(1 * time.Hour),
	}
	activeSess := protocol.Session{
		ID:         "sess-active-warm",
		HostID:     "host-arch",
		ProjectID:  "proj-arch",
		WorktreeID: "wt-main",
		Title:      "Warm Active Thread",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		LastSeq:    8,
		CreatedAt:  t0,
		UpdatedAt:  t0.Add(3 * time.Hour),
	}

	coldGate := make(chan struct{})
	coldEntered := make(chan struct{}, 1)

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
		},
		sessions: map[string]protocol.Session{
			"sess-active-warm":    activeSess,
			"sess-arch-cold-race": coldArchivedSess,
		},
		replayGates: map[string]chan struct{}{
			"sess-arch-cold-race": coldGate,
		},
		replayEntered: map[string]chan struct{}{
			"sess-arch-cold-race": coldEntered,
		},
		sessionEvents: map[string][]protocol.EventEnvelope{
			"sess-arch-cold-race": {
				{
					Seq:       2,
					SessionID: "sess-arch-cold-race",
					TurnID:    "turn-cold-1",
					Type:      protocol.EventTurnStarted,
					Timestamp: t0.Add(10 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnStartedPayload{
						TurnID:  "turn-cold-1",
						Prompt:  "Cold historical question",
						Harness: protocol.HarnessCodex,
					}),
				},
				{
					Seq:       3,
					SessionID: "sess-arch-cold-race",
					TurnID:    "turn-cold-1",
					Type:      protocol.EventMessageCompleted,
					Timestamp: t0.Add(11 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.MessageCompletedPayload{
						MessageID: "msg-cold-1",
						Role:      protocol.RoleAssistant,
						Content:   "Cold historical answer",
					}),
				},
				{
					Seq:       4,
					SessionID: "sess-arch-cold-race",
					TurnID:    "turn-cold-1",
					Type:      protocol.EventTurnCompleted,
					Timestamp: t0.Add(12 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnCompletedPayload{
						TurnID:     "turn-cold-1",
						StopReason: "end_turn",
					}),
				},
				{
					Seq:       5,
					SessionID: "sess-arch-cold-race",
					Type:      protocol.EventSessionUpdated,
					Timestamp: t0.Add(1 * time.Hour),
					Payload:   mustMarshalRawJSON(coldArchivedSess),
				},
			},
			"sess-active-warm": {
				{
					Seq:       6,
					SessionID: "sess-active-warm",
					TurnID:    "turn-warm-1",
					Type:      protocol.EventTurnStarted,
					Timestamp: t0.Add(30 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnStartedPayload{
						TurnID:  "turn-warm-1",
						Prompt:  "Warm historical question",
						Harness: protocol.HarnessCodex,
					}),
				},
				{
					Seq:       7,
					SessionID: "sess-active-warm",
					TurnID:    "turn-warm-1",
					Type:      protocol.EventMessageCompleted,
					Timestamp: t0.Add(31 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.MessageCompletedPayload{
						MessageID: "msg-warm-1",
						Role:      protocol.RoleAssistant,
						Content:   "Warm historical answer",
					}),
				},
				{
					Seq:       8,
					SessionID: "sess-active-warm",
					TurnID:    "turn-warm-1",
					Type:      protocol.EventTurnCompleted,
					Timestamp: t0.Add(32 * time.Minute),
					Payload: mustMarshalRawJSON(protocol.TurnCompletedPayload{
						TurnID:     "turn-warm-1",
						StopReason: "end_turn",
					}),
				},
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
		return tt.HasText("Warm Active Thread") &&
			tt.HasText("Warm historical question") &&
			tt.HasText("Warm historical answer")
	}, "warm active thread hydrated on startup")

	// Part A: Cold archived session opened and auto-reactivated BEFORE events.replay finishes.
	app.openArchivedModal()
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Cold Archived Race Thread")
	}, "cold archived session visible in modal")

	if err := tt.Click("Cold Archived Race Thread"); err != nil {
		t.Fatalf("click Cold Archived Race Thread: %v", err)
	}

	select {
	case <-coldEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for gated events.replay on sess-arch-cold-race")
	}

	// Send composer prompt immediately while events.replay is still blocked on coldGate.
	const coldFollowUp = "Immediate message before replay finishes"
	app.composerDraft = coldFollowUp
	app.submitPrompt()

	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		return cur != nil &&
			cur.ID == "sess-arch-cold-race" &&
			!cur.Archived &&
			app.viewingArchivedThread == nil &&
			indexOfTimelineContent(cur.Messages, coldFollowUp) >= 0 &&
			tt.HasText(coldFollowUp)
	}, "cold archived session promoted into active thread while events.replay is still gated")

	// Release coldGate: historical messages must hydrate seamlessly into the active thread without switching away.
	close(coldGate)
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		if cur == nil || cur.ID != "sess-arch-cold-race" || cur.TimelineIncomplete {
			return false
		}
		return indexOfTimelineContent(cur.Messages, "Cold historical question") >= 0 &&
			indexOfTimelineContent(cur.Messages, "Cold historical answer") >= 0 &&
			indexOfTimelineContent(cur.Messages, coldFollowUp) >= 0 &&
			tt.HasText("Cold historical question") &&
			tt.HasText("Cold historical answer") &&
			tt.HasText(coldFollowUp)
	}, "cold archived session historical + new messages hydrated seamlessly after replay completes")

	coldCur := app.activeThread()
	qIdx := indexOfTimelineContent(coldCur.Messages, "Cold historical question")
	aIdx := indexOfTimelineContent(coldCur.Messages, "Cold historical answer")
	fIdx := indexOfTimelineContent(coldCur.Messages, coldFollowUp)
	if !(qIdx >= 0 && qIdx < aIdx && aIdx < fIdx) {
		t.Fatalf("expected chronological order [Cold question (%d), Cold answer (%d), Follow-up (%d)]; messages=%+v", qIdx, aIdx, fIdx, coldCur.Messages)
	}

	// Part B: Zero-flicker preservation of already-hydrated promotedArchived.Messages during
	// transient TimelineIncomplete promotion + raw store HostID ("local") resolution & deduplication.
	var warmTh *threadItem
	for _, item := range app.flatThreads {
		if item != nil && item.ID == "sess-active-warm" {
			warmTh = item
			break
		}
	}
	if warmTh == nil {
		t.Fatal("expected sess-active-warm in active flatThreads")
	}
	app.selectActiveThread(warmTh)
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		return cur != nil &&
			cur.ID == "sess-active-warm" &&
			indexOfTimelineContent(cur.Messages, "Warm historical question") >= 0 &&
			indexOfTimelineContent(cur.Messages, "Warm historical answer") >= 0
	}, "selected sess-active-warm with hydrated messages")

	app.archiveThread(warmTh, true)
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		mockSrv.mu.Lock()
		defer mockSrv.mu.Unlock()
		for _, c := range mockSrv.archiveCalls {
			if c.SessionID == "sess-active-warm" && c.Archived {
				return true
			}
		}
		return false
	}, "sess-active-warm archived on daemon and evicted from active pool projection")

	warmGate := make(chan struct{})
	warmEntered := make(chan struct{}, 1)
	mockSrv.mu.Lock()
	mockSrv.replayGates["sess-active-warm"] = warmGate
	mockSrv.replayEntered["sess-active-warm"] = warmEntered
	baselineWarmReplays := 0
	for _, rc := range mockSrv.replayCalls {
		if rc.SessionID == "sess-active-warm" {
			baselineWarmReplays++
		}
	}
	mockSrv.mu.Unlock()

	var localArchWarm *threadItem
	for _, item := range app.archivedThreads {
		if item != nil && item.ID == "sess-active-warm" {
			localArchWarm = item
			break
		}
	}
	if localArchWarm == nil || len(localArchWarm.Messages) < 2 {
		t.Fatalf("expected archived sess-active-warm with cached Messages, got %+v", localArchWarm)
	}
	// Simulate raw SQLite store host_id ("local") on the archived thread to verify resolvePoolHostID normalization.
	localArchWarm.HostID = "local"
	app.openArchivedThread(localArchWarm)

	select {
	case <-warmEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for ensureThreadTimelineHydrated with raw HostID='local' to reach events.replay")
	}

	const warmFollowUp = "Zero-flicker promotion prompt"
	app.composerDraft = warmFollowUp
	app.submitPrompt()

	// While warmGate is STILL blocked (TimelineIncomplete == true), promotion must preserve
	// the already-hydrated Warm historical messages with zero flicker and zero duplicate replay goroutines.
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		return cur != nil &&
			cur.ID == "sess-active-warm" &&
			!cur.Archived &&
			app.viewingArchivedThread == nil &&
			indexOfTimelineContent(cur.Messages, warmFollowUp) >= 0
	}, "sess-active-warm promoted into active thread while warmGate is still blocked")

	tt.Frame()
	promotedMidFlight := app.activeThread()
	if !promotedMidFlight.TimelineIncomplete {
		t.Fatal("expected TimelineIncomplete=true while warmGate is still blocking events.replay")
	}
	for _, want := range []string{"Warm historical question", "Warm historical answer", warmFollowUp} {
		if indexOfTimelineContent(promotedMidFlight.Messages, want) < 0 || !tt.HasText(want) {
			t.Fatalf("expected %q preserved with zero flicker while TimelineIncomplete=true; messages=%+v, texts=%v",
				want, promotedMidFlight.Messages, tt.Texts())
		}
	}

	mockSrv.mu.Lock()
	midFlightWarmReplays := 0
	for _, rc := range mockSrv.replayCalls {
		if rc.SessionID == "sess-active-warm" {
			midFlightWarmReplays++
		}
	}
	mockSrv.mu.Unlock()
	if midFlightWarmReplays != baselineWarmReplays+1 {
		t.Fatalf("expected hydratingThreads to deduplicate in-flight replay calls to 1, got %d", midFlightWarmReplays-baselineWarmReplays)
	}

	close(warmGate)
	waitUntilGUI(t, tt, 5*time.Second, func() bool {
		cur := app.activeThread()
		return cur != nil && cur.ID == "sess-active-warm" && !cur.TimelineIncomplete
	}, "sess-active-warm backfill completed after releasing warmGate")

	warmCur := app.activeThread()
	prevPos := -1
	for _, exp := range []string{"Warm historical question", "Warm historical answer", warmFollowUp} {
		pos := indexOfTimelineContent(warmCur.Messages, exp)
		if pos <= prevPos {
			t.Fatalf("expected %q in strictly ascending order (pos=%d, prev=%d); messages=%+v", exp, pos, prevPos, warmCur.Messages)
		}
		if cnt := countTimelineContent(warmCur.Messages, exp); cnt != 1 {
			t.Fatalf("expected %q exactly once after backfill settled, got %d copies", exp, cnt)
		}
		if !tt.HasText(exp) {
			t.Fatalf("expected %q rendered in timeline after backfill settled; texts=%v", exp, tt.Texts())
		}
		prevPos = pos
	}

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
