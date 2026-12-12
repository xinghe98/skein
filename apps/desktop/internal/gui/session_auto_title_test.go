package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type autoTitlePoolMockServer struct {
	mu           sync.Mutex
	seq          atomic.Uint64
	sessionSeq   atomic.Uint64
	createCalls  []protocol.CreateSessionParams
	createDoneCh chan protocol.CreateSessionParams
}

func newAutoTitlePoolMockServer() *autoTitlePoolMockServer {
	return &autoTitlePoolMockServer{
		createDoneCh: make(chan protocol.CreateSessionParams, 8),
	}
}

func (m *autoTitlePoolMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *autoTitlePoolMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *autoTitlePoolMockServer) serve(s *railPipeStream) {
	defer s.Close()
	now := time.Now().UTC()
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
		_ = s.WriteFrame(context.Background(), resp)
	}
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
		reqID := append(json.RawMessage(nil), req.ID...)
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				HostID:        "host-title",
				HostName:      "titlebox",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    m.seq.Load(),
				ZeroTelemetry: true,
				Harnesses: []protocol.HarnessInfo{
					{Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, Capabilities: caps},
				},
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: m.seq.Load(), HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(reqID, []protocol.Project{
				{ID: "proj-title", HostID: "host-title", Name: "skein-title", RootPath: "/tmp/skein-title", DefaultBranch: "main"},
			})
		case protocol.MethodSessionList:
			sendOK(reqID, []protocol.Session{})
		case protocol.MethodWorktreeList:
			sendOK(reqID, []protocol.WorktreeInfo{
				{ID: "wt-main", ProjectID: "proj-title", Name: "main", Path: "/tmp/skein-title", Branch: "main", BaseBranch: "main", IsMain: true},
			})
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodSessionCreate:
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.createCalls = append(m.createCalls, p)
			m.mu.Unlock()
			id := fmt.Sprintf("sess-auto-%d", m.sessionSeq.Add(1))
			sendOK(reqID, protocol.Session{
				ID:           id,
				ProjectID:    p.ProjectID,
				HostID:       "host-title",
				WorktreeID:   "wt-main",
				Title:        p.Title,
				Harness:      p.Harness,
				Model:        p.Model,
				AccessMode:   p.AccessMode,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now,
				UpdatedAt:    now,
			})
			select {
			case m.createDoneCh <- p:
			default:
			}
		case protocol.MethodTurnStart:
			sendOK(reqID, map[string]any{"turn_id": "turn-1"})
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func waitCreateCall(t *testing.T, srv *autoTitlePoolMockServer, app *App, tt *ui.Tester) protocol.CreateSessionParams {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	var got protocol.CreateSessionParams
	select {
	case got = <-srv.createDoneCh:
	case <-deadline.C:
		t.Fatal("timed out waiting for CreateSession RPC")
	}
	// Drain pending async completion so sessionCreateInFlight resets before the next call.
	drainDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(drainDeadline) {
		app.drainPendingAsyncState()
		tt.Frame()
		if !app.sessionCreateInFlight {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if app.sessionCreateInFlight {
		t.Fatal("sessionCreateInFlight did not clear after CreateSession completed")
	}
	return got
}

func TestDesktopCreateSessionSendsLocaleAndDerivesAutoTitle(t *testing.T) {
	runPoolCases := func(t *testing.T, locale string, prompt string, wantPromptTitle string, attPath string, wantAttTitle string, wantEmptyTitle string) {
		t.Helper()
		srv := newAutoTitlePoolMockServer()
		pool := client.NewPool(client.PoolOptions{
			LocalDialer:          srv,
			DisableAutoReconnect: true,
		})
		defer pool.Close()

		ctx := context.Background()
		if err := pool.AddHost(protocol.HostInfo{
			ID:            "host-title",
			Name:          "titlebox",
			Mode:          protocol.TransportLocal,
			Address:       "mock://titlebox",
			ZeroTelemetry: true,
		}, "tok-title"); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, "host-title"); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}
		_, _ = pool.ListProjects(ctx, "host-title")
		_, _ = pool.ListSessions(ctx, "host-title", "proj-title", false)

		app := New(Options{
			Headless:      true,
			InitialLocale: locale,
			Pool:          pool,
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		app.SyncFromPool()
		tt.Frame()

		// 1. Draft composer submit with prompt -> derives clean localized title and sends Locale.
		app.draftProjectMode = true
		app.composerDraft = prompt
		app.submitPrompt()
		gotPrompt := waitCreateCall(t, srv, app, tt)
		if gotPrompt.Locale != locale {
			t.Fatalf("[%s] prompt CreateSessionParams.Locale = %q, want %q", locale, gotPrompt.Locale, locale)
		}
		if gotPrompt.Title != wantPromptTitle {
			t.Fatalf("[%s] prompt CreateSessionParams.Title = %q, want %q", locale, gotPrompt.Title, wantPromptTitle)
		}

		// 2. Attachment-only creation (empty customTitle + empty prompt) -> derives localized attachment title.
		app.createNewThreadWithOptionsAndAttachments(0, "", protocol.HarnessCodex, protocol.AccessFullAuto, "", []protocol.ContextAttachment{
			{Kind: protocol.ContextAttachmentFile, Path: attPath},
		})
		gotAtt := waitCreateCall(t, srv, app, tt)
		if gotAtt.Locale != locale {
			t.Fatalf("[%s] attachment CreateSessionParams.Locale = %q, want %q", locale, gotAtt.Locale, locale)
		}
		if gotAtt.Title != wantAttTitle {
			t.Fatalf("[%s] attachment CreateSessionParams.Title = %q, want %q", locale, gotAtt.Title, wantAttTitle)
		}

		// 3. Empty thread creation -> keeps localized SidebarNewThread placeholder and sends Locale.
		app.createNewThread(0)
		gotEmpty := waitCreateCall(t, srv, app, tt)
		if gotEmpty.Locale != locale {
			t.Fatalf("[%s] empty CreateSessionParams.Locale = %q, want %q", locale, gotEmpty.Locale, locale)
		}
		if gotEmpty.Title != wantEmptyTitle {
			t.Fatalf("[%s] empty CreateSessionParams.Title = %q, want %q", locale, gotEmpty.Title, wantEmptyTitle)
		}
	}

	t.Run("PoolZhCN", func(t *testing.T) {
		runPoolCases(
			t,
			protocol.LocaleZhCN,
			"## 渲染再优化一下，像文件链接应该是超链接形式",
			"渲染再优化一下，像文件链接应该是超链接形式",
			"internal/daemon/engine.go",
			"查看 engine.go",
			"新建会话",
		)
	})

	t.Run("PoolEnUS", func(t *testing.T) {
		runPoolCases(
			t,
			protocol.LocaleEnUS,
			"Fix WebSocket reconnect race condition. Add regression test.",
			"Fix WebSocket reconnect race condition",
			"internal/daemon/engine.go",
			"Inspect engine.go",
			"New thread",
		)
	})

	t.Run("OfflineLocalDemoDerivation", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: protocol.LocaleZhCN})
		defer app.Close()

		app.createNewThreadWithOptionsAndAttachments(0, "", protocol.HarnessCodex, protocol.AccessFullAuto, "## 排查会话标题国际化问题", nil)
		if th := app.activeThread(); th == nil || th.Title != "排查会话标题国际化问题" {
			t.Fatalf("offline zh-CN prompt title = %+v, want %q", th, "排查会话标题国际化问题")
		}

		app.createNewThreadWithOptionsAndAttachments(0, "", protocol.HarnessCodex, protocol.AccessFullAuto, "", []protocol.ContextAttachment{
			{Kind: protocol.ContextAttachmentFile, Path: "apps/desktop/internal/gui/sidebar.go"},
		})
		if th := app.activeThread(); th == nil || th.Title != "查看 sidebar.go" {
			t.Fatalf("offline zh-CN attachment title = %+v, want %q", th, "查看 sidebar.go")
		}

		app.setLocale(protocol.LocaleEnUS)
		app.createNewThreadWithOptionsAndAttachments(0, "", protocol.HarnessCodex, protocol.AccessFullAuto, "Refactor session title derivation helper", nil)
		if th := app.activeThread(); th == nil || th.Title != "Refactor session title derivation helper" {
			t.Fatalf("offline en-US prompt title = %+v, want %q", th, "Refactor session title derivation helper")
		}

		app.createNewThreadWithOptionsAndAttachments(0, "", protocol.HarnessCodex, protocol.AccessFullAuto, "", []protocol.ContextAttachment{
			{Kind: protocol.ContextAttachmentFile, Path: "apps/desktop/internal/gui/sidebar.go"},
		})
		if th := app.activeThread(); th == nil || th.Title != "Inspect sidebar.go" {
			t.Fatalf("offline en-US attachment title = %+v, want %q", th, "Inspect sidebar.go")
		}
	})
}

func TestDesktopSidebarContextMenuRenameSelectsTargetAndStartsInlineEdit(t *testing.T) {
	cases := []struct {
		name       string
		locale     string
		vimEnabled bool
		wantLabel  string
	}{
		{name: "EnUS_Vim", locale: protocol.LocaleEnUS, vimEnabled: true, wantLabel: "Rename"},
		{name: "ZhCN_Vim", locale: protocol.LocaleZhCN, vimEnabled: true, wantLabel: "重命名"},
		{name: "EnUS_Standard", locale: protocol.LocaleEnUS, vimEnabled: false, wantLabel: "Rename"},
		{name: "ZhCN_Standard", locale: protocol.LocaleZhCN, vimEnabled: false, wantLabel: "重命名"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: tc.locale})
			defer app.Close()

			if !tc.vimEnabled {
				app.setVimModePreference(false)
			}

			if len(app.flatThreads) < 2 {
				t.Fatalf("expected at least 2 smoke threads, got %d", len(app.flatThreads))
			}
			primary := app.flatThreads[0]
			target := app.flatThreads[1]
			if primary.ID == target.ID {
				t.Fatalf("expected distinct primary and secondary threads")
			}
			app.selectActiveThread(primary)

			tt := ui.NewTester(app.View, 1380, 860)
			if app.activeThread() == nil || app.activeThread().ID != primary.ID {
				t.Fatalf("expected initial active thread %q, got %+v", primary.ID, app.activeThread())
			}

			// Right-click the NON-active target thread row in the sidebar.
			rowRect, ok := tt.Find(target.Title)
			if !ok || rowRect.W <= 0 || rowRect.H <= 0 {
				t.Fatalf("expected sidebar row for %q rendered; texts=%v", target.Title, tt.Texts())
			}
			tt.RightClickAt(ui.Point{X: rowRect.X + rowRect.W/2, Y: rowRect.Y + rowRect.H/2})
			tt.Frame()

			menuItems := tt.Menu()
			if len(menuItems) == 0 || menuItems[0] != tc.wantLabel {
				t.Fatalf("[%s] expected first context menu item %q, got %v", tc.name, tc.wantLabel, menuItems)
			}

			if err := tt.ChooseMenuItem(tc.wantLabel); err != nil {
				t.Fatalf("[%s] choose %q from context menu: %v", tc.name, tc.wantLabel, err)
			}
			tt.Frame()

			if cur := app.activeThread(); cur == nil || cur.ID != target.ID {
				t.Fatalf("[%s] expected active thread switched to %q, got %+v", tc.name, target.ID, cur)
			}
			if !app.titleEditActive {
				t.Fatalf("[%s] expected app.titleEditActive == true after choosing Rename", tc.name)
			}
			if app.titleEditOrig != target.Title {
				t.Fatalf("[%s] expected app.titleEditOrig == %q, got %q", tc.name, target.Title, app.titleEditOrig)
			}
			if gotDraft := ensureString(&app.titleEditDraft).Peek(); gotDraft != target.Title {
				t.Fatalf("[%s] expected titleEditDraft pre-filled with %q, got %q", tc.name, target.Title, gotDraft)
			}
			if !app.titleWrapHandle.Focused() {
				t.Fatalf("[%s] expected inline title input focused after choosing Rename", tc.name)
			}

			// Commit a new title with Enter and verify the target thread updates cleanly.
			renamed := "Renamed Thread " + tc.name
			ensureString(&app.titleEditDraft).Set(renamed)
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if app.titleEditActive {
				t.Fatalf("[%s] expected titleEditActive == false after Enter commit", tc.name)
			}
			if target.Title != renamed {
				t.Fatalf("[%s] expected target thread title updated to %q, got %q", tc.name, renamed, target.Title)
			}

			assertZeroReactiveHygiene(t, tt, "sidebar-ctx-rename-"+tc.name)
		})
	}
}
