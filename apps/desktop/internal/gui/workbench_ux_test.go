package gui_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type workbenchUXMockServer struct {
	mu        sync.Mutex
	activeSrv *pipeJSONStream
	harnesses []protocol.HarnessInfo
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	branches  map[string][]protocol.BranchRef
	sessions  []protocol.Session

	createCalls    []protocol.CreateSessionParams
	harnessCalls   []protocol.SetSessionHarnessParams
	refreshCalls   []protocol.RefreshHarnessModelsParams
	setModelCalls  []struct{ SessionID, Model, ReasoningEffort string }
	setAccessCalls []struct {
		SessionID  string
		AccessMode protocol.AccessMode
	}
	moveWTCalls  []protocol.MoveSessionWorktreeParams
	mergeWTCalls []client.MergeWorktreeParams
	seq          int

	blockHarnessCh chan struct{}
	harnessErr     error
	blockMoveWTCh  chan struct{}
	moveWTErr      error
	refreshErr     error
}

func newWorkbenchUXMockServer() *workbenchUXMockServer {
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	now := time.Now().UTC()
	return &workbenchUXMockServer{
		harnesses: []protocol.HarnessInfo{
			{
				Kind:          protocol.HarnessCodex,
				DisplayName:   "Codex CLI",
				Available:     true,
				Capabilities:  caps,
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Provider: "OpenAI", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high", "xhigh"}, Default: true},
					{ID: "gpt-5.2-codex", DisplayName: "GPT-5.2 Codex", Provider: "OpenAI", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high"}},
				},
			},
			{
				Kind:          protocol.HarnessOMP,
				DisplayName:   "OMP",
				Available:     true,
				Capabilities:  caps,
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{ID: "anthropic/claude-opus-4-6", DisplayName: "Claude Opus 4.6", Provider: "Anthropic", ReasoningEffort: "high", Efforts: []string{"off", "minimal", "low", "medium", "high", "xhigh"}, Default: true},
					{ID: "anthropic/claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5", Provider: "Anthropic", ReasoningEffort: "medium", Efforts: []string{"off", "minimal", "low", "medium", "high"}},
					{ID: "google/gemini-3-pro", DisplayName: "Gemini 3 Pro", Provider: "Google", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high"}},
				},
			},
			{
				Kind:          protocol.HarnessOpenCode,
				DisplayName:   "OpenCode",
				Available:     true,
				Capabilities:  caps,
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{ID: "anthropic/claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5", Provider: "Anthropic", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high"}, Default: true},
					{ID: "opencode/big-pickle", DisplayName: "Big Pickle", Provider: "OpenCode"},
				},
			},
			{
				Kind:         protocol.HarnessAntigravity,
				DisplayName:  "Antigravity ACP",
				Available:    false,
				Capabilities: caps,
			},
		},
		projects: []protocol.Project{
			{ID: "proj-alpha", HostID: "host-wb", Name: "alpha", RootPath: "/repo/alpha", DefaultBranch: "main"},
			{ID: "proj-beta", HostID: "host-wb", Name: "beta", RootPath: "/repo/beta", DefaultBranch: "develop"},
		},
		worktrees: map[string][]protocol.WorktreeInfo{
			"proj-alpha": {
				{ID: "wt-alpha-main", ProjectID: "proj-alpha", Name: "main", Path: "/repo/alpha", Branch: "main", BaseBranch: "main", IsMain: true},
			},
			"proj-beta": {
				{ID: "wt-beta-main", ProjectID: "proj-beta", Name: "main", Path: "/repo/beta", Branch: "develop", BaseBranch: "develop", IsMain: true},
				{ID: "wt-beta-feat", ProjectID: "proj-beta", Name: "wt-feat", Path: "/repo/beta/.wt/feat", Branch: "feat/beta-ui", BaseBranch: "develop", IsMain: false},
			},
		},
		sessions: []protocol.Session{
			{
				ID:           "sess-alpha-1",
				ProjectID:    "proj-alpha",
				WorktreeID:   "wt-alpha-main",
				HostID:       "host-wb",
				Title:        "Alpha root session",
				Harness:      protocol.HarnessCodex,
				Model:        "gpt-5",
				AccessMode:   protocol.AccessAsk,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-20 * time.Minute),
				UpdatedAt:    now.Add(-10 * time.Minute),
			},
			{
				ID:           "sess-beta-1",
				ProjectID:    "proj-beta",
				WorktreeID:   "wt-beta-feat",
				HostID:       "host-wb",
				Title:        "Beta feature session",
				Harness:      protocol.HarnessOMP,
				Model:        "omp-v19",
				AccessMode:   protocol.AccessAsk,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				Additions:    24,
				Deletions:    3,
				CreatedAt:    now.Add(-10 * time.Minute),
				UpdatedAt:    now.Add(-2 * time.Minute),
			},
		},
	}
}

func (m *workbenchUXMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *workbenchUXMockServer) pushHarnessesUpdated(harnesses []protocol.HarnessInfo) {
	m.mu.Lock()
	m.harnesses = append([]protocol.HarnessInfo(nil), harnesses...)
	srv := m.activeSrv
	m.mu.Unlock()
	if srv == nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyHarnessesUpdated, protocol.HarnessesUpdatedPayload{
		Harnesses: harnesses,
	})
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *workbenchUXMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *workbenchUXMockServer) serve(s *pipeJSONStream) {
	defer s.Close()
	done := make(chan struct{})
	defer close(done)

	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		_ = s.WriteFrame(context.Background(), resp)
	}
	sendErr := func(reqID json.RawMessage, err error) {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr == nil {
			rpcErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
		}
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"error":   rpcErr,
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
			m.mu.Lock()
			harnesses := append([]protocol.HarnessInfo(nil), m.harnesses...)
			m.mu.Unlock()
			sendOK(reqID, protocol.AuthHandshakeResponse{
				HostID:        "host-wb",
				HostName:      "wbbox",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    1,
				ZeroTelemetry: true,
				Harnesses:     harnesses,
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			m.mu.Lock()
			m.activeSrv = s
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodHarnessRefreshModels:
			var p protocol.RefreshHarnessModelsParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.refreshCalls = append(m.refreshCalls, p)
			errToSend := m.refreshErr
			harnesses := append([]protocol.HarnessInfo(nil), m.harnesses...)
			m.mu.Unlock()
			if errToSend != nil {
				sendErr(reqID, errToSend)
				continue
			}
			sendOK(reqID, harnesses)
		case protocol.MethodProjectList:
			m.mu.Lock()
			projs := append([]protocol.Project(nil), m.projects...)
			m.mu.Unlock()
			sendOK(reqID, projs)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			wts := append([]protocol.WorktreeInfo(nil), m.worktrees[p.ProjectID]...)
			m.mu.Unlock()
			sendOK(reqID, wts)
		case protocol.MethodWorktreeBranches:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			brs := append([]protocol.BranchRef(nil), m.branches[p.ProjectID]...)
			m.mu.Unlock()
			sendOK(reqID, brs)
		case protocol.MethodSessionSetModel:
			var p struct {
				SessionID       string `json:"session_id"`
				Model           string `json:"model"`
				ReasoningEffort string `json:"reasoning_effort,omitempty"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.setModelCalls = append(m.setModelCalls, struct{ SessionID, Model, ReasoningEffort string }{
				SessionID:       p.SessionID,
				Model:           p.Model,
				ReasoningEffort: p.ReasoningEffort,
			})
			for i := range m.sessions {
				if m.sessions[i].ID == p.SessionID {
					if p.Model != "" {
						m.sessions[i].Model = p.Model
					}
					if p.ReasoningEffort != "" {
						m.sessions[i].ReasoningEffort = p.ReasoningEffort
					}
					break
				}
			}
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"updated": true})
		case protocol.MethodSessionSetAccessMode:
			var p struct {
				SessionID  string              `json:"session_id"`
				AccessMode protocol.AccessMode `json:"access_mode"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.setAccessCalls = append(m.setAccessCalls, struct {
				SessionID  string
				AccessMode protocol.AccessMode
			}{SessionID: p.SessionID, AccessMode: p.AccessMode})
			for i := range m.sessions {
				if m.sessions[i].ID == p.SessionID {
					m.sessions[i].AccessMode = p.AccessMode
					break
				}
			}
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"updated": true})
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			var list []protocol.Session
			for _, sess := range m.sessions {
				if p.ProjectID == "" || sess.ProjectID == p.ProjectID {
					list = append(list, sess)
				}
			}
			m.mu.Unlock()
			sendOK(reqID, list)
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodSessionCreate:
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.createCalls = append(m.createCalls, p)
			m.seq++
			wtID := p.WorktreeID
			if p.CreateWorktree {
				branch := p.WorktreeBranch
				if branch == "" {
					branch = fmt.Sprintf("skein/%06x", m.seq)
				}
				wtID = fmt.Sprintf("wt-created-%d", m.seq)
				m.worktrees[p.ProjectID] = append(m.worktrees[p.ProjectID], protocol.WorktreeInfo{
					ID:         wtID,
					ProjectID:  p.ProjectID,
					Name:       wtID,
					Path:       "/repo/wt/" + wtID,
					Branch:     branch,
					BaseBranch: p.BaseBranch,
					IsMain:     false,
				})
			} else if wtID == "" && len(m.worktrees[p.ProjectID]) > 0 {
				wtID = m.worktrees[p.ProjectID][0].ID
			}
			now := time.Now().UTC()
			created := protocol.Session{
				ID:         fmt.Sprintf("sess-created-%d", m.seq),
				ProjectID:  p.ProjectID,
				WorktreeID: wtID,
				HostID:     "host-wb",
				Title:      p.Title,
				Harness:    p.Harness,
				Model:      string(p.Harness) + "-model",
				AccessMode: p.AccessMode,
				Status:     protocol.SessionIdle,
				Capabilities: protocol.Capabilities{
					CanSteer:            true,
					SupportsModelSwitch: true,
					SupportsCancel:      true,
				},
				CreatedAt: now,
				UpdatedAt: now,
			}
			m.sessions = append(m.sessions, created)
			m.mu.Unlock()
			sendOK(reqID, created)
		case protocol.MethodSessionSetHarness:
			var p protocol.SetSessionHarnessParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.harnessCalls = append(m.harnessCalls, p)
			blockCh := m.blockHarnessCh
			m.mu.Unlock()
			handle := func() {
				if blockCh != nil {
					select {
					case <-blockCh:
					case <-done:
						return
					}
				}
				m.mu.Lock()
				if m.harnessErr != nil {
					retErr := m.harnessErr
					m.mu.Unlock()
					sendErr(reqID, retErr)
					return
				}
				var updated protocol.Session
				for i := range m.sessions {
					if m.sessions[i].ID == p.SessionID {
						m.sessions[i].Harness = p.Harness
						if p.Model != "" {
							m.sessions[i].Model = p.Model
						} else {
							m.sessions[i].Model = string(p.Harness) + "-switched"
						}
						if p.ReasoningEffort != "" {
							m.sessions[i].ReasoningEffort = p.ReasoningEffort
						}
						updated = m.sessions[i]
						break
					}
				}
				m.mu.Unlock()
				sendOK(reqID, updated)
			}
			if blockCh != nil {
				go handle()
			} else {
				handle()
			}
		case protocol.MethodSessionMoveWorktree:
			var p protocol.MoveSessionWorktreeParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.moveWTCalls = append(m.moveWTCalls, p)
			blockCh := m.blockMoveWTCh
			m.mu.Unlock()
			handle := func() {
				if blockCh != nil {
					select {
					case <-blockCh:
					case <-done:
						return
					}
				}
				m.mu.Lock()
				if m.moveWTErr != nil {
					retErr := m.moveWTErr
					m.mu.Unlock()
					sendErr(reqID, retErr)
					return
				}
				m.seq++
				var updated protocol.Session
				for i := range m.sessions {
					if m.sessions[i].ID == p.SessionID {
						wtID := p.WorktreeID
						if p.CreateWorktree {
							branch := p.Branch
							if branch == "" {
								branch = fmt.Sprintf("skein/%06x", m.seq)
							}
							wtID = fmt.Sprintf("wt-moved-%d", m.seq)
							m.worktrees[m.sessions[i].ProjectID] = append(m.worktrees[m.sessions[i].ProjectID], protocol.WorktreeInfo{
								ID:         wtID,
								ProjectID:  m.sessions[i].ProjectID,
								Name:       wtID,
								Path:       "/repo/wt/" + wtID,
								Branch:     branch,
								BaseBranch: p.BaseBranch,
								IsMain:     false,
							})
						}
						m.sessions[i].WorktreeID = wtID
						updated = m.sessions[i]
						break
					}
				}
				m.mu.Unlock()
				sendOK(reqID, updated)
			}
			if blockCh != nil {
				go handle()
			} else {
				handle()
			}
		case protocol.MethodWorktreeMerge:
			var p client.MergeWorktreeParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.mergeWTCalls = append(m.mergeWTCalls, p)
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"merged": true})
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func setupWorkbenchUXLiveApp(t *testing.T, srv *workbenchUXMockServer, homeDir string) (*gui.App, *client.Pool, *ui.Tester) {
	t.Helper()
	return setupWorkbenchUXLiveAppWithSize(t, srv, homeDir, 1380, 860)
}

func setupWorkbenchUXLiveAppWithSize(t *testing.T, srv *workbenchUXMockServer, homeDir string, width, height int) (*gui.App, *client.Pool, *ui.Tester) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{LocalDialer: srv, DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-wb",
		Name:          "wbbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://wbbox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-wb"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	projs, err := pool.ListProjects(ctx, "host-wb")
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	for _, p := range projs {
		_, _ = pool.ListWorktrees(ctx, "host-wb", p.ID)
		_, _ = pool.ListSessions(ctx, "host-wb", p.ID, false)
	}

	var cfgMgr *config.Manager
	if homeDir != "" {
		mgr, _, err := config.NewManager(homeDir)
		if err != nil {
			t.Fatalf("config.NewManager: %v", err)
		}
		cfgMgr = mgr
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	t.Cleanup(func() { app.Close() })

	tt := ui.NewTester(app.View, float32(width), float32(height))
	return app, pool, tt
}

func assertBoundsInViewport(t *testing.T, label string, r ui.Rect, width, height float32) {
	t.Helper()
	if r.W <= 0 || r.H <= 0 {
		t.Fatalf("%s has non-visible bounds %+v", label, r)
	}
	if r.X < 0 || r.Y < 0 || r.X+r.W > width || r.Y+r.H > height {
		t.Fatalf("%s bounds %+v exceed viewport [0..%.0f] x [0..%.0f]", label, r, width, height)
	}
}

func focusTextFieldByLabel(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	acc, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("missing text field %q; access=%+v", label, tt.AccessAll())
	}
	if acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("text field %q has zero bounds %+v", label, acc.Bounds)
	}
	tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
	return acc
}

func findRoleAccessContaining(tt *ui.Tester, role ui.AccessRole, substr string) (ui.AccessInfo, bool) {
	for _, acc := range tt.AccessAll() {
		if acc.Role == role && strings.Contains(acc.Name, substr) {
			return acc, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestDynamicNewThreadHarnessEnvModeActiveProjectAndSettingsPersistence(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, "config.toml")
	initialCfg := strings.Join([]string{
		"# preserve user comment",
		`language = "en-US"`,
		`default_harness = "opencode"`,
		`default_env_mode = "worktree"`,
		`editor = "hx"`,
		"",
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(initialCfg), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	srv := newWorkbenchUXMockServer()
	app, _, tt := setupWorkbenchUXLiveApp(t, srv, homeDir)

	if app.DefaultHarness() != "opencode" {
		t.Fatalf("expected DefaultHarness=opencode from config.toml, got %q", app.DefaultHarness())
	}
	if app.EnvMode() != "worktree" {
		t.Fatalf("expected EnvMode=worktree from config.toml, got %q", app.EnvMode())
	}

	// Select a thread belonging to the SECOND project ("proj-beta", not index 0!).
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}

	// Trigger thread.new via ActionRegistry (must target proj-beta, NOT hardcoded projIdx=0,
	// must use DefaultHarness=opencode, and CreateWorktree=true!).
	if err := app.Vim().Registry().Execute(vim.ActionNewThread, nil); err != nil {
		t.Fatalf("execute thread.new: %v", err)
	}

	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.createCalls)
		srv.mu.Unlock()
		return n >= 1
	}, "session.create RPC call")

	srv.mu.Lock()
	gotCreate := srv.createCalls[0]
	srv.mu.Unlock()
	if gotCreate.ProjectID != "proj-beta" {
		t.Fatalf("thread.new targeted project %q, want active project %q", gotCreate.ProjectID, "proj-beta")
	}
	if gotCreate.Harness != protocol.HarnessOpenCode {
		t.Fatalf("thread.new harness = %q, want %q", gotCreate.Harness, protocol.HarnessOpenCode)
	}
	if !gotCreate.CreateWorktree {
		t.Fatalf("thread.new expected CreateWorktree=true when default_env_mode=worktree")
	}
	if gotCreate.BaseBranch != "develop" {
		t.Fatalf("thread.new BaseBranch = %q, want %q", gotCreate.BaseBranch, "develop")
	}

	// Verify Settings -> General selectors update default_harness & default_env_mode non-destructively.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() || !tt.HasText("Default Harness") || !tt.HasText("Default Workspace Mode") {
		t.Fatalf("expected Session Defaults section in Settings -> General; texts=%v", tt.Texts())
	}
	assertNoTelemetryMarketing(t, "settings-session-defaults", tt.Texts())

	if err := tt.Click("OMP"); err != nil {
		t.Fatalf("select OMP in Settings Default Harness: %v", err)
	}
	if err := tt.Click("Local"); err != nil {
		t.Fatalf("select Local in Settings Default Workspace Mode: %v", err)
	}
	if app.DefaultHarness() != "omp" || app.EnvMode() != "local" {
		t.Fatalf("expected DefaultHarness=omp EnvMode=local, got %q / %q", app.DefaultHarness(), app.EnvMode())
	}

	afterBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	after := string(afterBytes)
	for _, want := range []string{
		"# preserve user comment",
		`default_harness = "omp"`,
		`default_env_mode = "local"`,
		`editor = "hx"`,
	} {
		if !strings.Contains(after, want) {
			t.Fatalf("config.toml non-clobber writeback missing %q:\n%s", want, after)
		}
	}
}

func TestInPlaceHarnessSwitchWorktreeMoveAndEnvModeToggle(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

	// 1. In-place harness + model switch via unified ModelPicker popover -> OpenCode tab -> Claude Sonnet 4.5.
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}
	accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
	if !ok {
		t.Fatalf("missing ModelPicker chip for OMP; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected ModelPicker popover open; texts=%v", tt.Texts())
	}
	if err := tt.Click("OpenCode"); err != nil {
		t.Fatalf("click OpenCode provider tab in ModelPicker: %v", err)
	}
	if err := tt.Click("Claude Sonnet 4.5"); err != nil {
		t.Fatalf("click Claude Sonnet 4.5 model in ModelPicker: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ActiveThreadHarness() == protocol.HarnessOpenCode &&
			app.IsModelPickerOpen()
	}, "in-place harness+model switch to opencode staying open on OpenCode tab")
	if !tt.HasText("REASONING") {
		t.Fatalf("expected effort slider open after cross-harness multi-effort switch; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsModelPickerOpen() {
		t.Fatal("expected single Esc to close ModelPicker")
	}

	srv.mu.Lock()
	if len(srv.harnessCalls) != 1 || srv.harnessCalls[0].Harness != protocol.HarnessOpenCode || srv.harnessCalls[0].Model != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("unexpected SetSessionHarness calls: %+v", srv.harnessCalls)
	}
	srv.mu.Unlock()

	// 2. Direct args execution of session.switch_harness also works without opening popover.
	if err := app.Vim().Registry().Execute("session.switch_harness", map[string]string{"harness": "codex"}); err != nil {
		t.Fatalf("direct session.switch_harness: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ActiveThreadHarness() == protocol.HarnessCodex
	}, "direct session.switch_harness to codex")
	if app.IsModelPickerOpen() {
		t.Fatal("direct session.switch_harness must NOT open a closed ModelPicker")
	}

	// 3. Toggle default env mode local -> worktree via session.toggle_env_mode action.
	if app.EnvMode() != "local" {
		t.Fatalf("expected initial EnvMode=local, got %q", app.EnvMode())
	}
	if err := app.Vim().Registry().Execute("session.toggle_env_mode", nil); err != nil {
		t.Fatalf("execute session.toggle_env_mode: %v", err)
	}
	tt.Frame()
	if app.EnvMode() != "worktree" {
		t.Fatalf("expected EnvMode toggled to worktree, got %q", app.EnvMode())
	}
	if !tt.HasText("Default mode for new threads set to Worktree.") {
		t.Fatalf("expected EnvMode toggle toast; texts=%v", tt.Texts())
	}

	// 4. Simplified Worktree popover: clicking "+ New isolated worktree" opens the
	// custom-naming submenu (never auto-creates!), validates empty input, and submits
	// MoveSessionWorktree(CreateWorktree=true, Branch="feat/custom-wt").
	accWhereChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
	if !ok {
		t.Fatalf("missing Worktree chip containing feat/beta-ui; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accWhereChip.Bounds.X + accWhereChip.Bounds.W/2, Y: accWhereChip.Bounds.Y + accWhereChip.Bounds.H/2})
	if !app.IsWherePopoverOpen() || !tt.HasText("Select Thread Worktree") || !tt.HasText("✓") {
		t.Fatalf("expected simplified Worktree popover with title & current checkmark; open=%v texts=%v", app.IsWherePopoverOpen(), tt.Texts())
	}
	if err := tt.Click("New isolated worktree"); err != nil {
		t.Fatalf("click New isolated worktree in Worktree popover: %v", err)
	}
	if !app.IsWherePopoverOpen() || !tt.HasText("New Worktree") {
		t.Fatalf("expected custom-name submenu open after clicking New isolated worktree; open=%v texts=%v", app.IsWherePopoverOpen(), tt.Texts())
	}
	srv.mu.Lock()
	if len(srv.moveWTCalls) != 0 {
		srv.mu.Unlock()
		t.Fatalf("clicking New isolated worktree must not auto-call MoveSessionWorktree; got %+v", srv.moveWTCalls)
	}
	srv.mu.Unlock()

	// Empty submit must show RoleAlert validation error and NOT call MoveSessionWorktree.
	if err := tt.Click("Create & Move"); err != nil {
		t.Fatalf("click Create & Move while empty: %v", err)
	}
	alertNode, hasAlert := tt.AccessByRole(ui.RoleAlert, "")
	if !hasAlert || !tt.HasText("Enter a worktree or branch name.") {
		t.Fatalf("expected RoleAlert validation error on empty branch name; hasAlert=%v alert=%+v texts=%v", hasAlert, alertNode, tt.Texts())
	}
	srv.mu.Lock()
	if len(srv.moveWTCalls) != 0 {
		srv.mu.Unlock()
		t.Fatalf("empty submit must not call MoveSessionWorktree; got %+v", srv.moveWTCalls)
	}
	srv.mu.Unlock()

	// Enter custom name and submit -> calls MoveSessionWorktree(CreateWorktree=true, Branch="feat/custom-wt").
	focusTextFieldByLabel(t, tt, "Worktree / branch name (e.g. feat/login)…")
	tt.Type("feat/custom-wt")
	if err := tt.Click("Create & Move"); err != nil {
		t.Fatalf("click Create & Move with custom name: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.moveWTCalls)
		srv.mu.Unlock()
		return n >= 1 && !app.IsWherePopoverOpen() && strings.HasPrefix(app.ActiveThreadWorktreeID(), "wt-moved-")
	}, "MoveSessionWorktree CreateWorktree=true Branch=feat/custom-wt")

	srv.mu.Lock()
	if !srv.moveWTCalls[0].CreateWorktree || srv.moveWTCalls[0].SessionID != "sess-beta-1" || srv.moveWTCalls[0].Branch != "feat/custom-wt" {
		t.Fatalf("unexpected MoveSessionWorktree params: %+v", srv.moveWTCalls[0])
	}
	srv.mu.Unlock()

	// 5. Verify active actions appear in Command Picker Actions tab and removed fork actions do not.
	tt.Key(ui.Cmd, ui.KeyP)
	if err := tt.Click("Actions"); err != nil {
		t.Fatalf("click Picker Actions tab: %v", err)
	}
	for _, wantAct := range []string{
		"session.switch_harness",
		"session.select_worktree",
		"session.toggle_env_mode",
		"harness.refresh_models",
	} {
		tt.Type(wantAct)
		if !tt.HasText(wantAct) {
			t.Fatalf("Command Picker missing action %q; texts=%v", wantAct, tt.Texts())
		}
		for range len(wantAct) {
			tt.Key(0, ui.KeyBackspace)
		}
	}
	for _, bannedAct := range []string{
		"session.fork",
		"session.merge_back",
		"session.handoff",
	} {
		tt.Type(bannedAct)
		if !tt.HasText(`No matching items for "` + bannedAct + `".`) {
			t.Fatalf("Command Picker must not expose deleted fork action %q; texts=%v", bannedAct, tt.Texts())
		}
		for range len(bannedAct) {
			tt.Key(0, ui.KeyBackspace)
		}
	}
	tt.Key(0, ui.KeyEscape)
}

func TestSharedWorktreeWarningAndDynamicMergeTargetBranch(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	now := time.Now().UTC()
	caps := srv.sessions[0].Capabilities
	// Seed a second session in proj-beta sharing wt-beta-feat -> SharedWorktreeCount == 2!
	srv.sessions = append(srv.sessions,
		protocol.Session{
			ID:           "sess-beta-peer",
			ProjectID:    "proj-beta",
			WorktreeID:   "wt-beta-feat",
			HostID:       "host-wb",
			Title:        "Beta peer session",
			Harness:      protocol.HarnessOpenCode,
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			CreatedAt:    now.Add(-1 * time.Minute),
			UpdatedAt:    now.Add(-1 * time.Minute),
		},
	)

	_, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

	if tt.HasText("fork") || tt.HasText("↳") {
		t.Fatalf("sidebar must not show deleted fork badge or lineage glyph; texts=%v", tt.Texts())
	}

	// 1. Shared-worktree warning pill rendered when SharedWorktreeCount > 1.
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}
	if !tt.HasText("2 threads share this worktree") {
		t.Fatalf("expected shared worktree warning pill for wt-beta-feat; texts=%v", tt.Texts())
	}

	// 2. Dynamic merge target branch: proj-beta has DefaultBranch="develop" (NOT hardcoded "main"!).
	if err := tt.Click("Commit"); err != nil {
		t.Fatalf("click Commit popover button: %v", err)
	}
	if !tt.HasText("Linear Merge (feat/beta-ui → develop)") {
		t.Fatalf("expected dynamic target branch 'develop' in commit popover title; texts=%v", tt.Texts())
	}
	if err := tt.Click("Linear Merge"); err != nil {
		t.Fatalf("submit Linear Merge: %v", err)
	}

	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.mergeWTCalls)
		srv.mu.Unlock()
		return n >= 1
	}, "worktree.merge RPC call")

	srv.mu.Lock()
	gotMerge := srv.mergeWTCalls[0]
	srv.mu.Unlock()
	if gotMerge.TargetBranch != "develop" {
		t.Fatalf("runPoolMergeWorktree TargetBranch = %q, want dynamic %q (not hardcoded main)", gotMerge.TargetBranch, "develop")
	}
}

func TestProbedHarnessFallbackForNewThread(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	// Make codex unavailable and opencode the first available probed harness; start with 0 sessions.
	srv.harnesses = []protocol.HarnessInfo{
		{Kind: protocol.HarnessCodex, DisplayName: "Codex CLI", Available: false},
		{Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true},
		{Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true},
	}
	srv.sessions = nil

	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

	// With no DefaultHarness and no active thread, thread.new MUST pick first available probed harness (opencode)!
	if err := app.Vim().Registry().Execute(vim.ActionNewThread, nil); err != nil {
		t.Fatalf("execute thread.new on empty project: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.createCalls)
		srv.mu.Unlock()
		return n >= 1
	}, "probed harness session.create")

	srv.mu.Lock()
	if got := srv.createCalls[0].Harness; got != protocol.HarnessOpenCode {
		srv.mu.Unlock()
		t.Fatalf("expected probed fallback harness opencode, got %q", got)
	}
	srv.mu.Unlock()
}

func TestMinimumViewport920x580LayoutAndOverflowRegression(t *testing.T) {
	const (
		minW = 920
		minH = 580
	)
	const longBranch = "feat/very-long-branch-name-for-narrow-viewport-middle-truncation-check"

	srv := newWorkbenchUXMockServer()
	caps := srv.sessions[0].Capabilities
	now := time.Now().UTC()

	srv.projects = []protocol.Project{
		{ID: "proj-narrow", HostID: "host-wb", Name: "narrow-app", RootPath: "/repo/narrow", DefaultBranch: "develop"},
	}
	srv.worktrees = map[string][]protocol.WorktreeInfo{
		"proj-narrow": {
			{ID: "wt-narrow-main", ProjectID: "proj-narrow", Name: "main", Path: "/repo/narrow", Branch: "develop", BaseBranch: "develop", IsMain: true},
			{ID: "wt-narrow-feat", ProjectID: "proj-narrow", Name: "wt-feat", Path: "/repo/narrow/.wt/feat", Branch: longBranch, BaseBranch: "develop", IsMain: false},
			{ID: "wt-narrow-extra", ProjectID: "proj-narrow", Name: "wt-extra", Path: "/repo/narrow/.wt/extra", Branch: "feat/extra-branch", BaseBranch: "develop", IsMain: false},
		},
	}
	srv.sessions = []protocol.Session{
		{
			ID:           "sess-narrow-root",
			ProjectID:    "proj-narrow",
			WorktreeID:   "wt-narrow-main",
			HostID:       "host-wb",
			Title:        "Root Architecture Thread",
			Harness:      protocol.HarnessCodex,
			Model:        "gpt-5.3-codex",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			CreatedAt:    now.Add(-30 * time.Minute),
			UpdatedAt:    now.Add(-20 * time.Minute),
		},
		{
			ID:           "sess-narrow-feat",
			ProjectID:    "proj-narrow",
			WorktreeID:   "wt-narrow-feat",
			HostID:       "host-wb",
			Title:        "Feature Narrow Viewport Thread",
			Harness:      protocol.HarnessOMP,
			Model:        "anthropic/claude-opus-4-6",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			Additions:    120,
			Deletions:    45,
			CreatedAt:    now.Add(-20 * time.Minute),
			UpdatedAt:    now.Add(-10 * time.Minute),
		},
		{
			ID:           "sess-narrow-extra",
			ProjectID:    "proj-narrow",
			WorktreeID:   "wt-narrow-extra",
			HostID:       "host-wb",
			Title:        "Unique Extra Leaf",
			Harness:      protocol.HarnessOpenCode,
			Model:        "anthropic/claude-sonnet-4-5",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			Additions:    120,
			Deletions:    45,
			CreatedAt:    now.Add(-10 * time.Minute),
			UpdatedAt:    now.Add(-2 * time.Minute),
		},
	}

	app, _, tt := setupWorkbenchUXLiveAppWithSize(t, srv, "", minW, minH)

	if err := tt.Click("Feature Narrow Viewport Thread"); err != nil {
		t.Fatalf("select Feature Narrow Viewport Thread at 920x580: %v", err)
	}

	// 1. Verify right panel starts hidden at 920x580, then open it to verify 3-column Composer Footer (Access + Place + Model).
	if app.RightPanelOpen() {
		t.Fatal("expected right panel hidden by default at 920x580")
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Diff"); ok {
		t.Fatal("expected right panel Diff tab absent before opening right panel")
	}
	if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("open right panel at 920x580: %v", err)
	}
	tt.Frame()

	accSidebarSearch, ok := tt.AccessByRole(ui.RoleTextField, "Search threads & files…")
	if !ok || accSidebarSearch.Offscreen {
		t.Fatalf("expected sidebar open at 920x580; ok=%v acc=%+v", ok, accSidebarSearch)
	}
	assertBoundsInViewport(t, "Sidebar search at 920x580", accSidebarSearch.Bounds, minW, minH)

	accDiffTab, ok := tt.AccessByRole(ui.RoleTab, "Diff")
	if !ok || accDiffTab.Offscreen {
		t.Fatalf("expected right panel open (Diff tab visible) at 920x580; ok=%v acc=%+v", ok, accDiffTab)
	}
	assertBoundsInViewport(t, "Right panel Diff tab at 920x580", accDiffTab.Bounds, minW, minH)

	accAccess, ok := tt.AccessByRole(ui.RoleButton, "Supervised")
	if !ok || accAccess.Offscreen {
		t.Fatalf("missing/offscreen Access chip at 920x580; ok=%v acc=%+v", ok, accAccess)
	}
	assertBoundsInViewport(t, "Composer Access chip", accAccess.Bounds, minW, minH)

	accWT, ok := findRoleAccessContaining(tt, ui.RoleButton, longBranch)
	if !ok {
		t.Fatalf("missing Place chip at 920x580; access=%+v", tt.AccessAll())
	}
	if strings.Contains(accWT.Name, "wbbox") || strings.Contains(accWT.Name, "⬡") {
		t.Fatalf("expected compact Place chip label without host prefix at 920x580, got %q", accWT.Name)
	}
	if accWT.Offscreen {
		t.Fatalf("Place chip must not be offscreen at 920x580: %+v", accWT)
	}
	assertBoundsInViewport(t, "Place chip", accWT.Bounds, minW, minH)
	if accWT.Bounds.X+accWT.Bounds.W > accDiffTab.Bounds.X {
		t.Fatalf("Place chip %+v overflowed center pane into right panel (Diff tab X=%.1f)",
			accWT.Bounds, accDiffTab.Bounds.X)
	}

	accModel, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
	if !ok || accModel.Offscreen {
		t.Fatalf("missing/offscreen Model chip at 920x580; ok=%v acc=%+v", ok, accModel)
	}
	assertBoundsInViewport(t, "Model chip", accModel.Bounds, minW, minH)
	if accModel.Bounds.X+accModel.Bounds.W > accDiffTab.Bounds.X {
		t.Fatalf("Model chip %+v overflowed center pane into right panel (Diff tab X=%.1f)",
			accModel.Bounds, accDiffTab.Bounds.X)
	}

	// 2. Verify sidebar narrow-width layout & search filter cleanly without overflow at 920x580.
	for _, title := range []string{"Feature Narrow Viewport Thread", "Unique Extra Leaf"} {
		accTh, ok := tt.AccessByRole(ui.RoleButton, title)
		if !ok || accTh.Offscreen {
			t.Fatalf("expected visible sidebar thread button %q at 920x580; ok=%v acc=%+v", title, ok, accTh)
		}
		assertBoundsInViewport(t, "Sidebar thread "+title, accTh.Bounds, minW, minH)
		if accTh.Bounds.X+accTh.Bounds.W > accWT.Bounds.X {
			t.Fatalf("Sidebar thread %q bounds %+v overflowed sidebar into center pane (BranchToolbar X=%.1f)",
				title, accTh.Bounds, accWT.Bounds.X)
		}
	}
	if !tt.HasText("+120") || !tt.HasText("-45") {
		t.Fatalf("expected diff stats +120 -45 visible on thread rows at 920x580; texts=%v", tt.Texts())
	}

	focusTextFieldByLabel(t, tt, "Search threads & files…")
	tt.Type("Extra")
	if !tt.HasText("Unique Extra Leaf") {
		t.Fatalf("expected filtered thread visible; texts=%v", tt.Texts())
	}
}

func TestEmptyWorktreeSharedCountAndInFlightGuards(t *testing.T) {
	t.Run("EmptyWorktreeSharedCountAndClickableWarningPill", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		caps := srv.sessions[0].Capabilities
		now := time.Now().UTC()
		// Seed 2 sessions in proj-alpha with empty WorktreeID == "" (implicit main checkout).
		srv.sessions[0].WorktreeID = ""
		srv.sessions = append(srv.sessions, protocol.Session{
			ID:           "sess-alpha-2",
			ProjectID:    "proj-alpha",
			WorktreeID:   "",
			HostID:       "host-wb",
			Title:        "Alpha second main session",
			Harness:      protocol.HarnessOMP,
			Model:        "anthropic/claude-opus-4-6",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			CreatedAt:    now.Add(-5 * time.Minute),
			UpdatedAt:    now.Add(-4 * time.Minute),
		})

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}
		if got := app.ActiveThreadSharedWorktreeCount(); got != 2 {
			t.Fatalf("ActiveThreadSharedWorktreeCount() = %d, want 2 for empty WorktreeID main checkout", got)
		}
		if !tt.HasText("2 threads share this worktree") {
			t.Fatalf("expected shared worktree warning pill for empty-WorktreeID main checkout; texts=%v", tt.Texts())
		}
		if err := tt.Click("⚠ 2 threads share this worktree"); err != nil {
			t.Fatalf("click shared worktree warning pill: %v", err)
		}
		if !app.IsWorktreeSwitcherOpen() {
			t.Fatal("clicking shared-worktree warning pill must open Worktree Switcher")
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsWorktreeSwitcherOpen() {
			t.Fatal("expected Esc to close Worktree Switcher")
		}
	})

	t.Run("RunningLockoutInFlightDedupErrorRetentionAndDraftPreservation", func(t *testing.T) {
		srv := newWorkbenchUXMockServer()
		caps := srv.sessions[0].Capabilities
		now := time.Now().UTC()
		srv.sessions = append(srv.sessions,
			protocol.Session{
				ID:           "sess-beta-running",
				ProjectID:    "proj-beta",
				WorktreeID:   "wt-beta-feat",
				HostID:       "host-wb",
				Title:        "Beta running thread",
				Harness:      protocol.HarnessOMP,
				Model:        "anthropic/claude-opus-4-6",
				AccessMode:   protocol.AccessAsk,
				Status:       protocol.SessionRunning,
				Capabilities: caps,
				CreatedAt:    now.Add(-4 * time.Minute),
				UpdatedAt:    now.Add(-1 * time.Minute),
			},
		)

		app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")
		tt.UseScreenReader()

		// A. Running-session lockout: Model chip & Place chip must be disabled with busy tooltip descriptions.
		if err := tt.Click("Beta running thread"); err != nil {
			t.Fatalf("select Beta running thread: %v", err)
		}
		accHarness, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
		if !ok || !accHarness.Disabled || !strings.Contains(strings.ToLower(accHarness.Description), "running") {
			t.Fatalf("expected ModelPicker chip disabled with busy description on running session; ok=%v acc=%+v", ok, accHarness)
		}
		accWTBtn, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
		if !ok || !accWTBtn.Disabled || !strings.Contains(strings.ToLower(accWTBtn.Description), "running") {
			t.Fatalf("expected Place chip disabled with busy description on running session; ok=%v acc=%+v", ok, accWTBtn)
		}

		// B. Place popover in-flight dedup + RoleAlert error retention + search draft preservation.
		if err := tt.Click("Beta feature session"); err != nil {
			t.Fatalf("select idle Beta feature session: %v", err)
		}
		blockWT := make(chan struct{})
		srv.mu.Lock()
		srv.blockMoveWTCh = blockWT
		srv.moveWTErr = protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "branch exists", map[string]any{"branch": "feat/dup"})
		srv.mu.Unlock()

		idleWTBtn, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
		if !ok || idleWTBtn.Disabled {
			t.Fatalf("expected enabled Place chip on idle session; ok=%v acc=%+v", ok, idleWTBtn)
		}
		tt.ClickAt(ui.Point{X: idleWTBtn.Bounds.X + idleWTBtn.Bounds.W/2, Y: idleWTBtn.Bounds.Y + idleWTBtn.Bounds.H/2})
		if !app.IsWherePopoverOpen() {
			t.Fatal("expected Place popover open")
		}
		focusTextFieldByLabel(t, tt, "Search branches…")
		tt.Type("feat/dup")
		_ = tt.Alerts() // drain any prior screen reader alerts

		if err := tt.Click("New \u201cfeat/dup\u201d"); err != nil {
			t.Fatalf("click New feat/dup: %v", err)
		}
		if !app.IsWherePopoverOpen() || !tt.HasText("Creating worktree \u201cfeat/dup\u201d…") {
			t.Fatalf("expected Place popover open showing 'Creating worktree “feat/dup”…'; open=%v texts=%v", app.IsWherePopoverOpen(), tt.Texts())
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.moveWTCalls)
			srv.mu.Unlock()
			return n == 1
		}, "in-flight MoveSessionWorktree RPC reached server")

		// Second trigger while in-flight MUST be deduped (no second RPC!).
		if err := app.Vim().Registry().Execute("session.select_worktree", map[string]string{
			"create_worktree": "true",
			"branch":          "feat/dup-second",
		}); err != nil {
			t.Fatalf("duplicate session.select_worktree: %v", err)
		}
		tt.Frame()
		srv.mu.Lock()
		if len(srv.moveWTCalls) != 1 {
			srv.mu.Unlock()
			t.Fatalf("expected in-flight worktree dedup (1 RPC), got %d calls", len(srv.moveWTCalls))
		}
		srv.mu.Unlock()

		close(blockWT)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !tt.HasText("Creating worktree \u201cfeat/dup\u201d…")
		}, "MoveSessionWorktree error settlement")

		if !app.IsWherePopoverOpen() {
			t.Fatal("Place popover must stay open after RPC error")
		}
		wtAlerts := strings.Join(tt.Alerts(), " | ")
		wtAlertNode, hasWTAlertNode := tt.AccessByRole(ui.RoleAlert, "")
		if !tt.HasText("feat/dup") || !hasWTAlertNode || (!strings.Contains(wtAlerts, "feat/dup") && !strings.Contains(wtAlertNode.Name, "feat/dup")) {
			t.Fatalf("expected RoleAlert error showing feat/dup in Place popover; alerts=%q node=%+v hasNode=%v texts=%v",
				wtAlerts, wtAlertNode, hasWTAlertNode, tt.Texts())
		}
		accBranchAfter, ok := tt.AccessByRole(ui.RoleTextField, "Search branches…")
		if !ok || accBranchAfter.Value != "feat/dup" {
			t.Fatalf("expected branch search draft 'feat/dup' preserved after error; ok=%v acc=%+v", ok, accBranchAfter)
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsWherePopoverOpen() {
			t.Fatal("expected Esc to close Place popover after error")
		}

		// C. ModelPicker in-flight dedup + RoleAlert error retention.
		blockHarness := make(chan struct{})
		srv.mu.Lock()
		srv.blockHarnessCh = blockHarness
		srv.harnessErr = protocol.NewRPCError(protocol.CodeConflict, protocol.ErrSessionBusy, "busy", nil)
		srv.mu.Unlock()

		idleModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
		if !ok || idleModelChip.Disabled {
			t.Fatalf("expected enabled ModelPicker chip on idle session; ok=%v acc=%+v", ok, idleModelChip)
		}
		tt.ClickAt(ui.Point{X: idleModelChip.Bounds.X + idleModelChip.Bounds.W/2, Y: idleModelChip.Bounds.Y + idleModelChip.Bounds.H/2})
		if !app.IsModelPickerOpen() {
			t.Fatal("expected ModelPicker popover open")
		}
		if err := tt.Click("OpenCode"); err != nil {
			t.Fatalf("click OpenCode tab in ModelPicker: %v", err)
		}
		_ = tt.Alerts()
		if err := tt.Click("Claude Sonnet 4.5"); err != nil {
			t.Fatalf("click Claude Sonnet 4.5 in ModelPicker: %v", err)
		}
		if !app.IsModelPickerOpen() || !tt.HasText("Switching harness…") {
			t.Fatalf("expected ModelPicker open showing 'Switching harness…'; open=%v texts=%v", app.IsModelPickerOpen(), tt.Texts())
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.harnessCalls)
			srv.mu.Unlock()
			return n == 1
		}, "in-flight SetSessionHarness RPC reached server")

		if err := app.Vim().Registry().Execute("session.switch_harness", map[string]string{"harness": "codex"}); err != nil {
			t.Fatalf("duplicate session.switch_harness: %v", err)
		}
		tt.Frame()
		srv.mu.Lock()
		if len(srv.harnessCalls) != 1 {
			srv.mu.Unlock()
			t.Fatalf("expected in-flight harness dedup (1 RPC), got %d calls", len(srv.harnessCalls))
		}
		srv.mu.Unlock()

		close(blockHarness)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !tt.HasText("Switching harness…")
		}, "SetSessionHarness error settlement")

		if !app.IsModelPickerOpen() {
			t.Fatal("ModelPicker must stay open after RPC error")
		}
		hAlerts := strings.Join(tt.Alerts(), " | ")
		hAlertNode, hasHAlertNode := tt.AccessByRole(ui.RoleAlert, "")
		if !tt.HasText("currently running a turn") || !hasHAlertNode || (!strings.Contains(hAlerts, "currently running a turn") && !strings.Contains(hAlertNode.Name, "currently running a turn")) {
			t.Fatalf("expected RoleAlert busy error in ModelPicker; alerts=%q node=%+v hasNode=%v texts=%v",
				hAlerts, hAlertNode, hasHAlertNode, tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsModelPickerOpen() {
			t.Fatal("expected Esc to close ModelPicker after error")
		}
	})
}
