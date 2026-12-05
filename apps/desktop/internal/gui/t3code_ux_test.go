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

type t3UXMockServer struct {
	mu        sync.Mutex
	harnesses []protocol.HarnessInfo
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	branches  map[string][]protocol.BranchRef
	sessions  []protocol.Session

	createCalls    []protocol.CreateSessionParams
	forkCalls      []protocol.ForkSessionParams
	handoffCalls   []protocol.SessionHandoffParams
	harnessCalls   []protocol.SetSessionHarnessParams
	setModelCalls  []struct{ SessionID, Model, ReasoningEffort string }
	setAccessCalls []struct {
		SessionID  string
		AccessMode protocol.AccessMode
	}
	moveWTCalls   []protocol.MoveSessionWorktreeParams
	mergeBackCall []protocol.MergeBackSessionParams
	mergeWTCalls  []client.MergeWorktreeParams
	seq           int

	blockForkCh      chan struct{}
	forkErr          error
	blockHarnessCh   chan struct{}
	harnessErr       error
	blockMoveWTCh    chan struct{}
	moveWTErr        error
	blockMergeBackCh chan struct{}
	mergeBackErr     error
}

func newT3UXMockServer() *t3UXMockServer {
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanFork:             true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	now := time.Now().UTC()
	return &t3UXMockServer{
		harnesses: []protocol.HarnessInfo{
			{Kind: protocol.HarnessCodex, DisplayName: "Codex CLI", Available: true, Capabilities: caps},
			{Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true, Capabilities: caps},
			{Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true, Capabilities: caps},
			{Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity ACP", Available: false, Capabilities: caps},
		},
		projects: []protocol.Project{
			{ID: "proj-alpha", HostID: "host-t3", Name: "alpha", RootPath: "/repo/alpha", DefaultBranch: "main"},
			{ID: "proj-beta", HostID: "host-t3", Name: "beta", RootPath: "/repo/beta", DefaultBranch: "develop"},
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
				HostID:       "host-t3",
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
				HostID:       "host-t3",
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

func (m *t3UXMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *t3UXMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *t3UXMockServer) serve(s *pipeJSONStream) {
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
				HostID:        "host-t3",
				HostName:      "t3box",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    1,
				ZeroTelemetry: true,
				Harnesses:     harnesses,
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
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
				HostID:     "host-t3",
				Title:      p.Title,
				Harness:    p.Harness,
				Model:      string(p.Harness) + "-model",
				AccessMode: p.AccessMode,
				Status:     protocol.SessionIdle,
				Capabilities: protocol.Capabilities{
					CanSteer:            true,
					CanFork:             true,
					SupportsModelSwitch: true,
					SupportsCancel:      true,
				},
				CreatedAt: now,
				UpdatedAt: now,
			}
			m.sessions = append(m.sessions, created)
			m.mu.Unlock()
			sendOK(reqID, created)
		case protocol.MethodSessionFork:
			var p protocol.ForkSessionParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.forkCalls = append(m.forkCalls, p)
			blockCh := m.blockForkCh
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
				if m.forkErr != nil {
					retErr := m.forkErr
					m.mu.Unlock()
					sendErr(reqID, retErr)
					return
				}
				m.seq++
				var parent protocol.Session
				for _, s := range m.sessions {
					if s.ID == p.SessionID {
						parent = s
						break
					}
				}
				wtID := p.WorktreeID
				if p.CreateWorktree {
					branch := p.WorktreeBranch
					if branch == "" {
						branch = fmt.Sprintf("skein/%06x", m.seq)
					}
					wtID = fmt.Sprintf("wt-fork-%d", m.seq)
					m.worktrees[parent.ProjectID] = append(m.worktrees[parent.ProjectID], protocol.WorktreeInfo{
						ID:         wtID,
						ProjectID:  parent.ProjectID,
						Name:       wtID,
						Path:       "/repo/wt/" + wtID,
						Branch:     branch,
						BaseBranch: p.BaseBranch,
						IsMain:     false,
					})
				} else if wtID == "" {
					wtID = parent.WorktreeID
				}
				targetHarness := p.TargetHarness
				if targetHarness == "" {
					targetHarness = parent.Harness
				}
				now := time.Now().UTC()
				forked := protocol.Session{
					ID:              fmt.Sprintf("sess-fork-%d", m.seq),
					ProjectID:       parent.ProjectID,
					WorktreeID:      wtID,
					HostID:          "host-t3",
					ParentSessionID: parent.ID,
					Title:           p.Title,
					Harness:         targetHarness,
					Model:           string(targetHarness) + "-model",
					AccessMode:      parent.AccessMode,
					Status:          protocol.SessionIdle,
					Capabilities:    parent.Capabilities,
					CreatedAt:       now,
					UpdatedAt:       now,
				}
				m.sessions = append(m.sessions, forked)
				m.mu.Unlock()
				sendOK(reqID, forked)
			}
			if blockCh != nil {
				go handle()
			} else {
				handle()
			}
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
		case protocol.MethodSessionMergeBack:
			var p protocol.MergeBackSessionParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.mergeBackCall = append(m.mergeBackCall, p)
			blockCh := m.blockMergeBackCh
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
				if m.mergeBackErr != nil {
					retErr := m.mergeBackErr
					m.mu.Unlock()
					sendErr(reqID, retErr)
					return
				}
				var parentID string
				for _, s := range m.sessions {
					if s.ID == p.ChildSessionID {
						parentID = s.ParentSessionID
						break
					}
				}
				m.mu.Unlock()
				sendOK(reqID, protocol.MergeBackSessionResult{
					ParentSessionID:   parentID,
					ChildSessionID:    p.ChildSessionID,
					QueuedForNextTurn: true,
				})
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
		case protocol.MethodSessionHandoff:
			var p protocol.SessionHandoffParams
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			m.handoffCalls = append(m.handoffCalls, p)
			m.seq++
			var parent protocol.Session
			for _, s := range m.sessions {
				if s.ID == p.SessionID {
					parent = s
					break
				}
			}
			wtID := p.WorktreeID
			if p.CreateWorktree {
				branch := p.WorktreeBranch
				if branch == "" {
					branch = fmt.Sprintf("skein/%06x", m.seq)
				}
				wtID = fmt.Sprintf("wt-handoff-%d", m.seq)
				m.worktrees[parent.ProjectID] = append(m.worktrees[parent.ProjectID], protocol.WorktreeInfo{
					ID:         wtID,
					ProjectID:  parent.ProjectID,
					Name:       wtID,
					Path:       "/repo/wt/" + wtID,
					Branch:     branch,
					BaseBranch: p.BaseBranch,
					IsMain:     false,
				})
			} else if wtID == "" {
				wtID = parent.WorktreeID
			}
			targetHarness := p.TargetHarness
			if targetHarness == "" {
				targetHarness = parent.Harness
			}
			title := strings.TrimSpace(p.Title)
			if title == "" {
				title = "Handoff child"
			}
			now := time.Now().UTC()
			child := protocol.Session{
				ID:              fmt.Sprintf("sess-handoff-%d", m.seq),
				ProjectID:       parent.ProjectID,
				WorktreeID:      wtID,
				HostID:          "host-t3",
				ParentSessionID: parent.ID,
				Title:           title,
				Harness:         targetHarness,
				Model:           string(targetHarness) + "-model",
				AccessMode:      parent.AccessMode,
				Status:          protocol.SessionIdle,
				Capabilities:    parent.Capabilities,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			m.sessions = append(m.sessions, child)
			m.mu.Unlock()
			sendOK(reqID, protocol.SessionHandoffResult{
				Session: child,
				TurnID:  fmt.Sprintf("turn-handoff-%d", m.seq),
			})
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func setupT3UXLiveApp(t *testing.T, srv *t3UXMockServer, homeDir string) (*gui.App, *client.Pool, *ui.Tester) {
	t.Helper()
	return setupT3UXLiveAppWithSize(t, srv, homeDir, 1380, 860)
}

func setupT3UXLiveAppWithSize(t *testing.T, srv *t3UXMockServer, homeDir string, width, height int) (*gui.App, *client.Pool, *ui.Tester) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{LocalDialer: srv, DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-t3",
		Name:          "t3box",
		Mode:          protocol.TransportLocal,
		Address:       "mock://t3box",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-t3"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	projs, err := pool.ListProjects(ctx, "host-t3")
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	for _, p := range projs {
		_, _ = pool.ListWorktrees(ctx, "host-t3", p.ID)
		_, _ = pool.ListSessions(ctx, "host-t3", p.ID, false)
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

	tt := ui.NewTester(app.View, width, height)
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
	tt.ClickAt(acc.Bounds.X+acc.Bounds.W/2, acc.Bounds.Y+acc.Bounds.H/2)
	return acc
}

func findRoleAccessContaining(tt *ui.Tester, role ui.Role, substr string) (ui.AccessInfo, bool) {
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

	srv := newT3UXMockServer()
	app, _, tt := setupT3UXLiveApp(t, srv, homeDir)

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

	if err := tt.Click("omp"); err != nil {
		t.Fatalf("select omp in Settings Default Harness: %v", err)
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

func TestForkModalStrictLockSmartDefaultHarnessHandoffAndSubmit(t *testing.T) {
	srv := newT3UXMockServer()
	app, _, tt := setupT3UXLiveApp(t, srv, "")

	// Select Beta feature session (which lives in non-main worktree wt-beta-feat, Harness=omp).
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}

	// Click Fork button in composer -> opens strict Fork Destination Chooser modal.
	if err := tt.Click("Fork"); err != nil {
		t.Fatalf("click Fork button: %v", err)
	}
	if !app.IsForkModalOpen() {
		t.Fatal("expected Fork Destination Chooser modal to open")
	}
	if !tt.HasText("Fork Thread") {
		t.Fatalf("expected Fork modal title 'Fork Thread'; texts=%v", tt.Texts())
	}
	assertNoTelemetryMarketing(t, "fork-modal", tt.Texts())

	// Smart default (T3 Code #27065): parent is in non-main worktree -> New Isolated Worktree MUST be pre-selected!
	accNewWT, ok := tt.AccessByRole(ui.RoleRadio, "New Isolated Worktree")
	if !ok || !accNewWT.Checked {
		t.Fatalf("expected New Isolated Worktree pre-selected for non-main worktree parent; ok=%v acc=%+v", ok, accNewWT)
	}
	if !tt.HasText("Native Fork") {
		t.Fatalf("expected Native Fork badge when target harness matches parent harness; texts=%v", tt.Texts())
	}

	// Option C deduplication: proj-beta parent is on wt-beta-feat (wt-feat), so Option C MUST show
	// main (develop) and MUST NOT duplicate wt-feat as an existing-worktree radio option!
	if !tt.HasText("Or target an existing worktree") {
		t.Fatalf("expected Option C heading when project has other worktrees; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, "main (develop)"); !ok {
		t.Fatalf("expected Option C to list non-parent worktree 'main (develop)'; access=%+v", tt.AccessAll())
	}
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleRadio && strings.Contains(acc.Name, "wt-feat") {
			t.Fatalf("Option C must not duplicate parent worktree wt-feat; found radio %+v", acc)
		}
	}

	// 4-Layer Strict Modal Lock: clicking scrim corners and pressing global shortcuts/NORMAL keys must NOT dismiss or leak!
	for _, pt := range [][2]float32{{20, 20}, {20, 810}, {1320, 20}} {
		tt.ClickAt(pt[0], pt[1])
		if !app.IsForkModalOpen() || app.IsSettingsOpen() {
			t.Fatalf("scrim click at (%.0f, %.0f) broke strict Fork modal lock: fork=%v settings=%v",
				pt[0], pt[1], app.IsForkModalOpen(), app.IsSettingsOpen())
		}
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Key(ui.Cmd, ui.KeyP)
	if !app.IsForkModalOpen() || app.IsSettingsOpen() {
		t.Fatal("Cmd shortcuts leaked past strict Fork modal lock")
	}

	// Switch target harness to opencode -> badge switches to Portable Handoff!
	if err := tt.Click("opencode"); err != nil {
		t.Fatalf("select opencode target harness in fork modal: %v", err)
	}
	if !tt.HasText("Portable Handoff") || tt.HasText("Native Fork") {
		t.Fatalf("expected Portable Handoff badge after switching target harness; texts=%v", tt.Texts())
	}

	// Unavailable harness (agy) must be disabled in fork modal.
	if accAgy, ok := tt.AccessByRole(ui.RoleRadio, "agy"); !ok || !accAgy.Disabled {
		t.Fatalf("expected unavailable harness agy to be disabled in fork modal; ok=%v acc=%+v", ok, accAgy)
	}

	// Submit Create Fork -> calls ForkSessionWithOptions with CreateWorktree=true and TargetHarness=opencode!
	if err := tt.Click("Create Fork"); err != nil {
		t.Fatalf("click Create Fork: %v", err)
	}

	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.forkCalls)
		srv.mu.Unlock()
		return n >= 1 && !app.IsForkModalOpen()
	}, "ForkSessionWithOptions completion & modal close")

	srv.mu.Lock()
	gotFork := srv.forkCalls[0]
	srv.mu.Unlock()
	if gotFork.SessionID != "sess-beta-1" {
		t.Fatalf("fork SessionID = %q, want sess-beta-1", gotFork.SessionID)
	}
	if !gotFork.CreateWorktree {
		t.Fatalf("fork expected CreateWorktree=true")
	}
	if gotFork.TargetHarness != protocol.HarnessOpenCode {
		t.Fatalf("fork TargetHarness = %q, want opencode", gotFork.TargetHarness)
	}
	if gotFork.BaseBranch != "develop" {
		t.Fatalf("fork BaseBranch = %q, want develop", gotFork.BaseBranch)
	}

	// Verify Esc closes modal cleanly when reopened on Alpha root session (main checkout -> defaults to Same Checkout)
	// and Option C is completely hidden when proj-alpha has only the parent's single worktree.
	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session: %v", err)
	}
	if err := tt.Click("Fork"); err != nil {
		t.Fatalf("reopen Fork modal on main checkout: %v", err)
	}
	accSame, ok := tt.AccessByRole(ui.RoleRadio, "Same Checkout")
	if !ok || !accSame.Checked {
		t.Fatalf("expected Same Checkout default for unshared main checkout; ok=%v acc=%+v", ok, accSame)
	}
	if tt.HasText("Or target an existing worktree") {
		t.Fatalf("Option C must be hidden when project only has parent's own worktree; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsForkModalOpen() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Esc to close Fork modal and restore NORMAL; open=%v mode=%s", app.IsForkModalOpen(), app.Vim().Mode())
	}
}

func TestInPlaceHarnessSwitchWorktreeMoveEnvModeToggleAndChildMergeBack(t *testing.T) {
	srv := newT3UXMockServer()
	app, _, tt := setupT3UXLiveApp(t, srv, "")

	// 1. In-place harness + model switch via Zeron unified ModelPicker popover -> OpenCode tab -> Claude Sonnet 4.5.
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}
	accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
	if !ok {
		t.Fatalf("missing Zeron ModelPicker chip for OMP; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(accModelChip.Bounds.X+accModelChip.Bounds.W/2, accModelChip.Bounds.Y+accModelChip.Bounds.H/2)
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected Zeron ModelPicker popover open; texts=%v", tt.Texts())
	}
	if err := tt.Click("OpenCode"); err != nil {
		t.Fatalf("click OpenCode provider tab in ModelPicker: %v", err)
	}
	if err := tt.Click("Claude Sonnet 4.5"); err != nil {
		t.Fatalf("click Claude Sonnet 4.5 model in ModelPicker: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ActiveThreadHarness() == protocol.HarnessOpenCode && !app.IsModelPickerOpen()
	}, "in-place harness+model switch to opencode")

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

	// 3. Zeron unified Place popover: Checkout submenu toggles Local checkout -> Worktree & persists default_env_mode.
	if app.EnvMode() != "local" {
		t.Fatalf("expected initial EnvMode=local, got %q", app.EnvMode())
	}
	accWhereChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
	if !ok {
		t.Fatalf("missing Zeron Place chip containing feat/beta-ui; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(accWhereChip.Bounds.X+accWhereChip.Bounds.W/2, accWhereChip.Bounds.Y+accWhereChip.Bounds.H/2)
	if !app.IsWherePopoverOpen() || !tt.HasText("Work in") || !tt.HasText("Checkout") {
		t.Fatalf("expected Zeron Place popover with Work in & Checkout; open=%v texts=%v", app.IsWherePopoverOpen(), tt.Texts())
	}
	if err := tt.Click("Checkout"); err != nil {
		t.Fatalf("open Checkout submenu inside Place popover: %v", err)
	}
	accLocalOpt, ok := tt.AccessByRole(ui.RoleOption, "Local checkout")
	if !ok || !accLocalOpt.Selected {
		t.Fatalf("expected selected RoleOption 'Local checkout'; ok=%v acc=%+v", ok, accLocalOpt)
	}
	if err := tt.Click("Worktree"); err != nil {
		t.Fatalf("select Worktree in Checkout submenu: %v", err)
	}
	if app.EnvMode() != "worktree" {
		t.Fatalf("expected EnvMode toggled to worktree, got %q", app.EnvMode())
	}
	if !tt.HasText("Default mode for new threads set to Worktree.") {
		t.Fatalf("expected EnvMode toggle toast; texts=%v", tt.Texts())
	}

	// 4. Still inside Place popover (back at root): click "+ New isolated worktree" -> MoveSessionWorktree(CreateWorktree=true).
	if err := tt.Click("New isolated worktree"); err != nil {
		t.Fatalf("click New isolated worktree in Place popover: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.moveWTCalls)
		srv.mu.Unlock()
		return n >= 1 && strings.HasPrefix(app.ActiveThreadWorktreeID(), "wt-moved-")
	}, "MoveSessionWorktree CreateWorktree=true")

	srv.mu.Lock()
	if !srv.moveWTCalls[0].CreateWorktree || srv.moveWTCalls[0].SessionID != "sess-beta-1" {
		t.Fatalf("unexpected MoveSessionWorktree params: %+v", srv.moveWTCalls[0])
	}
	srv.mu.Unlock()

	// 5. Fork child via quick args -> composer shows "↩ Merge Summary" -> opens confirmation popover -> Send Summary calls MergeBackSession!
	if err := app.Vim().Registry().Execute("session.fork", map[string]string{
		"quick":           "true",
		"create_worktree": "true",
		"title":           "Child exploration",
	}); err != nil {
		t.Fatalf("quick session.fork: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ActiveThreadParentID() == "sess-beta-1" && tt.HasText("↩ Merge Summary")
	}, "forked child thread active with Merge Summary button")

	if err := tt.Click("↩ Merge Summary"); err != nil {
		t.Fatalf("click Merge Summary button: %v", err)
	}
	if !app.IsMergeBackPopoverOpen() {
		t.Fatal("expected Merge Summary confirmation popover to open")
	}
	for _, wantText := range []string{
		"Merge Summary to Parent",
		"Beta feature session",
		"Start parent turn immediately",
		"Send Summary",
	} {
		if !tt.HasText(wantText) {
			t.Fatalf("Merge Summary popover missing %q; texts=%v", wantText, tt.Texts())
		}
	}
	focusTextFieldByLabel(t, tt, "Handoff Note (optional)")
	tt.Type("Verified branch isolation")
	accStartTurn, ok := tt.AccessByRole(ui.RoleCheckBox, "Start parent turn immediately")
	if !ok || accStartTurn.Checked {
		t.Fatalf("expected unchecked 'Start parent turn immediately' checkbox; ok=%v acc=%+v", ok, accStartTurn)
	}
	if err := tt.Click("Start parent turn immediately"); err != nil {
		t.Fatalf("toggle Start parent turn immediately checkbox: %v", err)
	}
	if accStartTurnAfter, ok := tt.AccessByRole(ui.RoleCheckBox, "Start parent turn immediately"); !ok || !accStartTurnAfter.Checked {
		t.Fatalf("expected checked 'Start parent turn immediately' checkbox after click; ok=%v acc=%+v", ok, accStartTurnAfter)
	}
	if err := tt.Click("Send Summary"); err != nil {
		t.Fatalf("click Send Summary confirm button: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.mergeBackCall)
		srv.mu.Unlock()
		return n >= 1 && !app.IsMergeBackPopoverOpen() && tt.HasText("Merged child progress back into")
	}, "MergeBackSession RPC, popover close, and toast")

	srv.mu.Lock()
	gotMergeBack := srv.mergeBackCall[0]
	srv.mu.Unlock()
	if gotMergeBack.Note != "Verified branch isolation" {
		t.Fatalf("MergeBackSession Note = %q, want %q", gotMergeBack.Note, "Verified branch isolation")
	}
	if !gotMergeBack.StartTurn {
		t.Fatalf("MergeBackSession StartTurn = false, want true")
	}

	// 6. Verify all 4 new actions appear in Command Picker Actions tab.
	tt.Key(ui.Cmd, ui.KeyP)
	if err := tt.Click("Actions"); err != nil {
		t.Fatalf("click Picker Actions tab: %v", err)
	}
	for _, wantAct := range []string{
		"session.switch_harness",
		"session.select_worktree",
		"session.toggle_env_mode",
		"session.merge_back",
	} {
		tt.Type(wantAct)
		if !tt.HasText(wantAct) {
			t.Fatalf("Command Picker missing action %q; texts=%v", wantAct, tt.Texts())
		}
		for range len(wantAct) {
			tt.Key(0, ui.KeyBackspace)
		}
	}
	tt.Key(0, ui.KeyEscape)
}

func TestSidebarLineageOrderingSharedWorktreeWarningAndDynamicMergeTargetBranch(t *testing.T) {
	srv := newT3UXMockServer()
	now := time.Now().UTC()
	caps := srv.sessions[0].Capabilities
	// Seed a second root session in proj-beta AND a child forked from sess-beta-1 sharing wt-beta-feat!
	srv.sessions = append(srv.sessions,
		protocol.Session{
			ID:           "sess-beta-other-root",
			ProjectID:    "proj-beta",
			WorktreeID:   "wt-beta-main",
			HostID:       "host-t3",
			Title:        "Beta second root",
			Harness:      protocol.HarnessCodex,
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			CreatedAt:    now.Add(-5 * time.Minute),
			UpdatedAt:    now.Add(-5 * time.Minute),
		},
		protocol.Session{
			ID:              "sess-beta-child",
			ProjectID:       "proj-beta",
			WorktreeID:      "wt-beta-feat", // Shares wt-beta-feat with sess-beta-1 -> SharedWorktreeCount == 2!
			HostID:          "host-t3",
			ParentSessionID: "sess-beta-1",
			Title:           "Beta forked child",
			Harness:         protocol.HarnessOpenCode,
			AccessMode:      protocol.AccessAsk,
			Status:          protocol.SessionIdle,
			Capabilities:    caps,
			CreatedAt:       now.Add(-1 * time.Minute),
			UpdatedAt:       now.Add(-1 * time.Minute),
		},
	)

	app, _, tt := setupT3UXLiveApp(t, srv, "")

	// 1a. Default Attention view uses "fork" badge without "↳" child indentation.
	if !tt.HasText("fork") {
		t.Fatalf("expected fork badge in default Attention sidebar view; texts=%v", tt.Texts())
	}
	if tt.HasText("↳") {
		t.Fatalf("expected no child lineage glyph ↳ in Attention sidebar view; texts=%v", tt.Texts())
	}

	// 1b. Projects view renders "↳" child indentation AND groups sess-beta-child immediately
	//     after sess-beta-1, matching j/k FlatThreadIDs() navigation order!
	if err := tt.Click("Projects"); err != nil {
		t.Fatalf("switch sidebar to Projects view: %v", err)
	}
	flat := app.FlatThreadIDs()
	parentIdx, childIdx := -1, -1
	for i, id := range flat {
		if id == "sess-beta-1" {
			parentIdx = i
		}
		if id == "sess-beta-child" {
			childIdx = i
		}
	}
	if parentIdx < 0 || childIdx != parentIdx+1 {
		t.Fatalf("expected sess-beta-child immediately after sess-beta-1 in FlatThreadIDs, got %v", flat)
	}
	if !tt.HasText("↳") {
		t.Fatalf("expected child lineage glyph ↳ in Projects sidebar view; texts=%v", tt.Texts())
	}

	// 2. Shared-worktree warning pill rendered when SharedWorktreeCount > 1.
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}
	if !tt.HasText("2 threads share this worktree") {
		t.Fatalf("expected shared worktree warning pill for wt-beta-feat; texts=%v", tt.Texts())
	}

	// 3. Dynamic merge target branch: proj-beta has DefaultBranch="develop" (NOT hardcoded "main"!).
	if err := tt.Click("+24 -3 Commit"); err != nil {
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

func TestOfflineSmokeForkSwitchWorktreeAndMergeBack(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Fork default smoke thread (sshThread on wt-auth) -> opens Fork modal defaulting to New Isolated Worktree.
	if err := tt.Click("Fork"); err != nil {
		t.Fatalf("click Fork in offline smoke mode: %v", err)
	}
	if !app.IsForkModalOpen() {
		t.Fatal("expected Fork modal open in offline smoke mode")
	}
	if err := tt.Click("Create Fork"); err != nil {
		t.Fatalf("submit offline Create Fork: %v", err)
	}
	if app.IsForkModalOpen() {
		t.Fatal("expected Fork modal closed after offline fork")
	}
	if app.ActiveThreadParentID() != "sess-ssh-pinning" {
		t.Fatalf("expected offline forked thread ParentSessionID=sess-ssh-pinning, got %q", app.ActiveThreadParentID())
	}

	// Offline Merge Summary opens confirmation popover -> Send Summary appends summary note back into parent thread and shows localized toast.
	if err := tt.Click("↩ Merge Summary"); err != nil {
		t.Fatalf("click Merge Summary in offline smoke mode: %v", err)
	}
	if !app.IsMergeBackPopoverOpen() {
		t.Fatal("expected Merge Summary confirmation popover open in offline smoke mode")
	}
	if err := tt.Click("Send Summary"); err != nil {
		t.Fatalf("click Send Summary in offline smoke mode: %v", err)
	}
	if app.IsMergeBackPopoverOpen() {
		t.Fatal("expected Merge Summary popover closed after offline submit")
	}
	if !tt.HasText("Merged child progress back into") {
		t.Fatalf("expected offline merge-back toast; texts=%v", tt.Texts())
	}
	// Switch back to parent thread and verify appended merge-back summary message!
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("switch back to parent thread: %v", err)
	}
	if !tt.HasText("Merged progress summary back from forked child") {
		t.Fatalf("expected offline merge-back summary appended to parent timeline; texts=%v", tt.Texts())
	}
}

func TestProbedHarnessFallbackAndCrossHarnessForkWhenNativeForkUnsupported(t *testing.T) {
	srv := newT3UXMockServer()
	// Make codex unavailable and opencode the first available probed harness; start with 0 sessions.
	srv.harnesses = []protocol.HarnessInfo{
		{Kind: protocol.HarnessCodex, DisplayName: "Codex CLI", Available: false},
		{Kind: protocol.HarnessOpenCode, DisplayName: "OpenCode", Available: true},
		{Kind: protocol.HarnessOMP, DisplayName: "OMP", Available: true},
	}
	srv.sessions = nil

	app, _, tt := setupT3UXLiveApp(t, srv, "")

	// 1. With no DefaultHarness and no active thread, thread.new MUST pick first available probed harness (opencode)!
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

	// 2. When CanFork=false on a thread, Fork remains enabled if another available harness exists
	//    on the host, defaulting the Fork modal to Portable Handoff with same-harness disabled.
	srv2 := newT3UXMockServer()
	srv2.sessions[0].Capabilities.CanFork = false
	app2, _, tt2 := setupT3UXLiveApp(t, srv2, "")

	if err := tt2.Click("Alpha root session"); err != nil {
		t.Fatalf("select Alpha root session (CanFork=false): %v", err)
	}
	// Because omp & opencode are available on host, Fork button MUST be enabled for cross-harness portable handoff!
	if accFork, ok := tt2.AccessByRole(ui.RoleButton, "Fork"); !ok || accFork.Disabled {
		t.Fatalf("expected Fork enabled when alternative available harness exists; ok=%v acc=%+v", ok, accFork)
	}
	if err := tt2.Click("Fork"); err != nil {
		t.Fatalf("open Fork modal with CanFork=false + alt harness: %v", err)
	}
	if !app2.IsForkModalOpen() || !tt2.HasText("Portable Handoff") {
		t.Fatalf("expected Fork modal defaulting to Portable Handoff; open=%v texts=%v", app2.IsForkModalOpen(), tt2.Texts())
	}
	// Option C must NOT render when proj-alpha only has the parent's own worktree.
	if tt2.HasText("Or target an existing worktree") {
		t.Fatalf("Option C must be hidden when proj-alpha has only the parent's own worktree; texts=%v", tt2.Texts())
	}
	accCodex, ok := tt2.AccessByRole(ui.RoleRadio, "codex")
	if !ok || !accCodex.Disabled {
		t.Fatalf("expected same-harness codex radio disabled when CanFork=false; ok=%v acc=%+v", ok, accCodex)
	}
	if accCodex.Description == "" || !strings.Contains(strings.ToLower(accCodex.Description), "native") {
		t.Fatalf("expected disabled codex radio tooltip description explaining native fork unsupported, got %q", accCodex.Description)
	}
	if err := tt2.Click("Create Fork"); err != nil {
		t.Fatalf("submit cross-harness portable handoff fork: %v", err)
	}
	waitForCondition(t, tt2, 3*time.Second, func() bool {
		srv2.mu.Lock()
		n := len(srv2.forkCalls)
		srv2.mu.Unlock()
		return n >= 1
	}, "cross-harness fork RPC")
	srv2.mu.Lock()
	if got := srv2.forkCalls[0].TargetHarness; got != protocol.HarnessOMP {
		srv2.mu.Unlock()
		t.Fatalf("expected cross-harness fork target omp, got %q", got)
	}
	srv2.mu.Unlock()
}

func TestMinimumViewport920x580LayoutAndOverflowRegression(t *testing.T) {
	const (
		minW = 920
		minH = 580
	)
	const longBranch = "feat/very-long-branch-name-for-narrow-viewport-middle-truncation-check"

	srv := newT3UXMockServer()
	caps := srv.sessions[0].Capabilities
	now := time.Now().UTC()

	// Seed a single project with 3 worktrees and a 3-level deep parent -> child -> grandchild chain
	// so sidebar, right panel, narrow branch toolbar, and ForkModal Option C are all exercised simultaneously.
	srv.projects = []protocol.Project{
		{ID: "proj-narrow", HostID: "host-t3", Name: "narrow-app", RootPath: "/repo/narrow", DefaultBranch: "develop"},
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
			HostID:       "host-t3",
			Title:        "Root Architecture Thread",
			Harness:      protocol.HarnessCodex,
			Model:        "gpt-5",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			CreatedAt:    now.Add(-30 * time.Minute),
			UpdatedAt:    now.Add(-20 * time.Minute),
		},
		{
			ID:              "sess-narrow-child",
			ProjectID:       "proj-narrow",
			WorktreeID:      "wt-narrow-feat",
			HostID:          "host-t3",
			ParentSessionID: "sess-narrow-root",
			Title:           "Child Narrow Viewport Thread",
			Harness:         protocol.HarnessOMP,
			Model:           "omp-v19",
			AccessMode:      protocol.AccessAsk,
			Status:          protocol.SessionIdle,
			Capabilities:    caps,
			Additions:       120,
			Deletions:       45,
			CreatedAt:       now.Add(-20 * time.Minute),
			UpdatedAt:       now.Add(-10 * time.Minute),
		},
		{
			ID:              "sess-narrow-grandchild",
			ProjectID:       "proj-narrow",
			WorktreeID:      "wt-narrow-extra",
			HostID:          "host-t3",
			ParentSessionID: "sess-narrow-child",
			Title:           "Unique Grandchild Leaf",
			Harness:         protocol.HarnessOpenCode,
			Model:           "opencode-1",
			AccessMode:      protocol.AccessAsk,
			Status:          protocol.SessionIdle,
			Capabilities:    caps,
			Additions:       120,
			Deletions:       45,
			CreatedAt:       now.Add(-10 * time.Minute),
			UpdatedAt:       now.Add(-2 * time.Minute),
		},
	}

	app, _, tt := setupT3UXLiveAppWithSize(t, srv, "", minW, minH)

	// Select depth-1 non-main worktree thread (with the very long branch name).
	if err := tt.Click("Child Narrow Viewport Thread"); err != nil {
		t.Fatalf("select Child Narrow Viewport Thread at 920x580: %v", err)
	}

	// 1. Verify Zeron Composer Footer (Access + Place + Model) at 920x580 (with sidebar AND right panel both open).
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
		t.Fatalf("missing/offscreen Zeron Access chip at 920x580; ok=%v acc=%+v", ok, accAccess)
	}
	assertBoundsInViewport(t, "Composer Access chip", accAccess.Bounds, minW, minH)

	accWT, ok := findRoleAccessContaining(tt, ui.RoleButton, longBranch)
	if !ok {
		t.Fatalf("missing Zeron Place chip at 920x580; access=%+v", tt.AccessAll())
	}
	if strings.Contains(accWT.Name, "t3box") || strings.Contains(accWT.Name, "⬡") {
		t.Fatalf("expected compact Zeron Place chip label without host prefix at 920x580, got %q", accWT.Name)
	}
	if accWT.Offscreen {
		t.Fatalf("Zeron Place chip must not be offscreen at 920x580: %+v", accWT)
	}
	assertBoundsInViewport(t, "Zeron Place chip", accWT.Bounds, minW, minH)
	if accWT.Bounds.X+accWT.Bounds.W > accDiffTab.Bounds.X {
		t.Fatalf("Zeron Place chip %+v overflowed center pane into right panel (Diff tab X=%.1f)",
			accWT.Bounds, accDiffTab.Bounds.X)
	}

	accModel, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
	if !ok || accModel.Offscreen {
		t.Fatalf("missing/offscreen Zeron Model chip at 920x580; ok=%v acc=%+v", ok, accModel)
	}
	assertBoundsInViewport(t, "Zeron Model chip", accModel.Bounds, minW, minH)
	if accModel.Bounds.X+accModel.Bounds.W > accDiffTab.Bounds.X {
		t.Fatalf("Zeron Model chip %+v overflowed center pane into right panel (Diff tab X=%.1f)",
			accModel.Bounds, accDiffTab.Bounds.X)
	}

	// 2. Verify ForkModal at 920x580 on non-main worktree thread
	//    (New Isolated Worktree + branch input + 2 other existing worktrees in Option C all active).
	if err := tt.Click("Fork"); err != nil {
		t.Fatalf("open Fork modal at 920x580: %v", err)
	}
	if !app.IsForkModalOpen() {
		t.Fatal("expected Fork modal open at 920x580")
	}
	if accNew, ok := tt.AccessByRole(ui.RoleRadio, "New Isolated Worktree"); !ok || !accNew.Checked {
		t.Fatalf("expected New Isolated Worktree pre-selected at 920x580; ok=%v acc=%+v", ok, accNew)
	}
	if !tt.HasText("Or target an existing worktree") {
		t.Fatalf("expected Option C rendered at 920x580; texts=%v", tt.Texts())
	}

	hdrRect, ok := tt.Find("Fork Thread")
	if !ok {
		t.Fatalf("missing Fork Thread header at 920x580; texts=%v", tt.Texts())
	}
	assertBoundsInViewport(t, "ForkModal header", hdrRect, minW, minH)

	accCancel, ok := tt.AccessByRole(ui.RoleButton, "Cancel")
	if !ok || accCancel.Offscreen {
		t.Fatalf("missing/offscreen Cancel button in ForkModal at 920x580; ok=%v acc=%+v", ok, accCancel)
	}
	assertBoundsInViewport(t, "ForkModal Cancel button", accCancel.Bounds, minW, minH)

	accSubmit, ok := tt.AccessByRole(ui.RoleButton, "Create Fork")
	if !ok || accSubmit.Offscreen {
		t.Fatalf("missing/offscreen Create Fork button in ForkModal at 920x580; ok=%v acc=%+v", ok, accSubmit)
	}
	assertBoundsInViewport(t, "ForkModal Create Fork button", accSubmit.Bounds, minW, minH)

	// Select an occupied other worktree in Option C ("main (develop)", occupied by sess-narrow-root)
	// and verify shared-worktree caution appears while footer buttons remain strictly in viewport.
	accMainOpt, ok := tt.AccessByRole(ui.RoleRadio, "main (develop)")
	if !ok {
		t.Fatalf("missing Option C radio 'main (develop)' at 920x580; access=%+v", tt.AccessAll())
	}
	for range 4 {
		if !accMainOpt.Offscreen && accMainOpt.Bounds.H >= 12 {
			break
		}
		tt.Wheel(minW/2, minH/2, 0, -140)
		accMainOpt, _ = tt.AccessByRole(ui.RoleRadio, "main (develop)")
	}
	if accMainOpt.Offscreen || accMainOpt.Bounds.H <= 0 || accMainOpt.Bounds.W <= 0 {
		t.Fatalf("Option C radio 'main (develop)' could not be scrolled into view at 920x580: %+v", accMainOpt)
	}
	tt.ClickAt(accMainOpt.Bounds.X+accMainOpt.Bounds.W/2, accMainOpt.Bounds.Y+accMainOpt.Bounds.H/2)

	if accMainOptAfter, ok := tt.AccessByRole(ui.RoleRadio, "main (develop)"); !ok || !accMainOptAfter.Checked {
		t.Fatalf("expected 'main (develop)' selected after click; ok=%v acc=%+v", ok, accMainOptAfter)
	}
	if !tt.HasText("already has") {
		t.Fatalf("expected Option C shared-worktree caution ('already has') when selecting occupied worktree; texts=%v", tt.Texts())
	}

	accCancelAfter, ok := tt.AccessByRole(ui.RoleButton, "Cancel")
	if !ok || accCancelAfter.Offscreen {
		t.Fatalf("Cancel button clipped/offscreen after Option C caution at 920x580; ok=%v acc=%+v", ok, accCancelAfter)
	}
	assertBoundsInViewport(t, "ForkModal Cancel button (with Option C caution)", accCancelAfter.Bounds, minW, minH)

	accSubmitAfter, ok := tt.AccessByRole(ui.RoleButton, "Create Fork")
	if !ok || accSubmitAfter.Offscreen {
		t.Fatalf("Create Fork button clipped/offscreen after Option C caution at 920x580; ok=%v acc=%+v", ok, accSubmitAfter)
	}
	assertBoundsInViewport(t, "ForkModal Create Fork button (with Option C caution)", accSubmitAfter.Bounds, minW, minH)

	// Close ForkModal with Esc.
	tt.Key(0, ui.KeyEscape)
	if app.IsForkModalOpen() {
		t.Fatal("expected Esc to close ForkModal at 920x580")
	}

	// 3. Verify Sidebar narrow-width layout (P1-3), Attention vs Projects lineage rules, & search orphan-arrow fix (P2-1).
	if !tt.HasText("fork") || tt.HasText("↳") {
		t.Fatalf("expected Attention view to show 'fork' badge without ↳ indentation; texts=%v", tt.Texts())
	}
	if err := tt.Click("Projects"); err != nil {
		t.Fatalf("switch sidebar to Projects view at 920x580: %v", err)
	}
	if !tt.HasText("↳") {
		t.Fatalf("expected lineage arrow ↳ in Projects view when parent -> child -> grandchild are visible; texts=%v", tt.Texts())
	}
	for _, title := range []string{"Child Narrow Viewport Thread", "Unique Grandchild Leaf"} {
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
		t.Fatalf("expected diff stats +120 -45 visible on child/grandchild rows at 920x580; texts=%v", tt.Texts())
	}

	// Filter sidebar to match ONLY the grandchild (hiding its parent & grandparent):
	// zero orphan "↳" arrow should render, and "fork" badge MUST appear instead!
	focusTextFieldByLabel(t, tt, "Search threads & files…")
	tt.Type("Grandchild")

	if !tt.HasText("Unique Grandchild Leaf") {
		t.Fatalf("expected filtered grandchild thread visible; texts=%v", tt.Texts())
	}
	if tt.HasText("↳") {
		t.Fatalf("orphan lineage arrow ↳ must NOT render when parent is filtered out; texts=%v", tt.Texts())
	}
	if !tt.HasText("fork") {
		t.Fatalf("expected 'fork' badge on filtered orphan child thread; texts=%v", tt.Texts())
	}
}

func TestForkSourcePinningEmptyWorktreeSharedCountAndInFlightGuards(t *testing.T) {
	t.Run("ForkSourcePinning", func(t *testing.T) {
		srv := newT3UXMockServer()
		app, _, tt := setupT3UXLiveApp(t, srv, "")

		if err := tt.Click("Alpha root session"); err != nil {
			t.Fatalf("select Alpha root session: %v", err)
		}
		if app.ActiveThreadID() != "sess-alpha-1" {
			t.Fatalf("expected active thread sess-alpha-1, got %q", app.ActiveThreadID())
		}
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open Fork modal on sess-alpha-1: %v", err)
		}
		if !app.IsForkModalOpen() || !tt.HasText("Alpha root session") {
			t.Fatalf("expected Fork modal pinned to Alpha root session; open=%v texts=%v", app.IsForkModalOpen(), tt.Texts())
		}

		// Simulate background active-thread switch while ForkModal stays open.
		app.Vim().SetContext(vim.CtxSidebar)
		if err := app.Vim().Registry().Execute(vim.ActionNavDown, nil); err != nil {
			t.Fatalf("execute ActionNavDown while ForkModal open: %v", err)
		}
		app.Vim().SetContext(vim.CtxOverlay)
		tt.Frame()

		if app.ActiveThreadID() != "sess-beta-1" {
			t.Fatalf("expected active thread shifted to sess-beta-1 underneath ForkModal, got %q", app.ActiveThreadID())
		}
		if !tt.HasText(`for the fork of "Alpha root session"`) {
			t.Fatalf("ForkModal subtitle drifted away from pinned source session; texts=%v", tt.Texts())
		}
		if err := tt.Click("Create Fork"); err != nil {
			t.Fatalf("submit pinned ForkModal: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.forkCalls)
			srv.mu.Unlock()
			return n >= 1 && !app.IsForkModalOpen()
		}, "pinned ForkSession completion")

		srv.mu.Lock()
		gotSourceID := srv.forkCalls[0].SessionID
		srv.mu.Unlock()
		if gotSourceID != "sess-alpha-1" {
			t.Fatalf("fork RPC used SessionID=%q, want pinned source %q", gotSourceID, "sess-alpha-1")
		}
	})

	t.Run("EmptyWorktreeSharedCountAndClickableWarningPill", func(t *testing.T) {
		srv := newT3UXMockServer()
		caps := srv.sessions[0].Capabilities
		now := time.Now().UTC()
		// Seed 2 sessions in proj-alpha with empty WorktreeID == "" (implicit main checkout).
		srv.sessions[0].WorktreeID = ""
		srv.sessions = append(srv.sessions, protocol.Session{
			ID:           "sess-alpha-2",
			ProjectID:    "proj-alpha",
			WorktreeID:   "",
			HostID:       "host-t3",
			Title:        "Alpha second main session",
			Harness:      protocol.HarnessOMP,
			Model:        "omp-v19",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			CreatedAt:    now.Add(-5 * time.Minute),
			UpdatedAt:    now.Add(-4 * time.Minute),
		})

		app, _, tt := setupT3UXLiveApp(t, srv, "")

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
		srv := newT3UXMockServer()
		caps := srv.sessions[0].Capabilities
		now := time.Now().UTC()
		srv.sessions = append(srv.sessions,
			protocol.Session{
				ID:              "sess-beta-running-child",
				ProjectID:       "proj-beta",
				WorktreeID:      "wt-beta-feat",
				HostID:          "host-t3",
				ParentSessionID: "sess-beta-1",
				Title:           "Beta running child",
				Harness:         protocol.HarnessOMP,
				Model:           "omp-v19",
				AccessMode:      protocol.AccessAsk,
				Status:          protocol.SessionRunning,
				Capabilities:    caps,
				CreatedAt:       now.Add(-4 * time.Minute),
				UpdatedAt:       now.Add(-1 * time.Minute),
			},
			protocol.Session{
				ID:              "sess-beta-idle-child",
				ProjectID:       "proj-beta",
				WorktreeID:      "wt-beta-feat",
				HostID:          "host-t3",
				ParentSessionID: "sess-beta-1",
				Title:           "Beta idle child",
				Harness:         protocol.HarnessOpenCode,
				Model:           "opencode-1",
				AccessMode:      protocol.AccessAsk,
				Status:          protocol.SessionIdle,
				Capabilities:    caps,
				CreatedAt:       now.Add(-3 * time.Minute),
				UpdatedAt:       now.Add(-1 * time.Minute),
			},
		)

		app, _, tt := setupT3UXLiveApp(t, srv, "")
		tt.UseScreenReader()

		// A. Running-session lockout: Zeron Model chip, Place chip, and btn-merge-back
		//    must ALL be disabled with busy tooltip descriptions.
		if err := tt.Click("Beta running child"); err != nil {
			t.Fatalf("select Beta running child: %v", err)
		}
		accHarness, ok := findRoleAccessContaining(tt, ui.RoleButton, "OMP")
		if !ok || !accHarness.Disabled || !strings.Contains(strings.ToLower(accHarness.Description), "running") {
			t.Fatalf("expected Zeron ModelPicker chip disabled with busy description on running session; ok=%v acc=%+v", ok, accHarness)
		}
		accWTBtn, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
		if !ok || !accWTBtn.Disabled || !strings.Contains(strings.ToLower(accWTBtn.Description), "running") {
			t.Fatalf("expected Zeron Place chip disabled with busy description on running session; ok=%v acc=%+v", ok, accWTBtn)
		}
		accMergeBtn, ok := tt.AccessByRole(ui.RoleButton, "↩ Merge Summary")
		if !ok || !accMergeBtn.Disabled || !strings.Contains(strings.ToLower(accMergeBtn.Description), "running") {
			t.Fatalf("expected btn-merge-back disabled with busy description on running child; ok=%v acc=%+v", ok, accMergeBtn)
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
			t.Fatalf("expected enabled Zeron Place chip on idle session; ok=%v acc=%+v", ok, idleWTBtn)
		}
		tt.ClickAt(idleWTBtn.Bounds.X+idleWTBtn.Bounds.W/2, idleWTBtn.Bounds.Y+idleWTBtn.Bounds.H/2)
		if !app.IsWherePopoverOpen() {
			t.Fatal("expected Zeron Place popover open")
		}
		focusTextFieldByLabel(t, tt, "Search branches…")
		tt.Type("feat/dup")
		_ = tt.Alerts() // drain any prior screen reader alerts

		if err := tt.Click(`Create worktree "feat/dup"`); err != nil {
			t.Fatalf("click Create worktree feat/dup: %v", err)
		}
		if !app.IsWherePopoverOpen() || !tt.HasText("Moving worktree…") {
			t.Fatalf("expected Zeron Place popover open showing 'Moving worktree…'; open=%v texts=%v", app.IsWherePopoverOpen(), tt.Texts())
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
			return !tt.HasText("Moving worktree…")
		}, "MoveSessionWorktree error settlement")

		if !app.IsWherePopoverOpen() {
			t.Fatal("Zeron Place popover must stay open after RPC error")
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
			t.Fatalf("expected enabled Zeron ModelPicker chip on idle session; ok=%v acc=%+v", ok, idleModelChip)
		}
		tt.ClickAt(idleModelChip.Bounds.X+idleModelChip.Bounds.W/2, idleModelChip.Bounds.Y+idleModelChip.Bounds.H/2)
		if !app.IsModelPickerOpen() {
			t.Fatal("expected Zeron ModelPicker popover open")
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

		// D. Merge Summary popover in-flight dedup + RoleAlert error retention + draft preservation.
		if err := tt.Click("Beta idle child"); err != nil {
			t.Fatalf("select Beta idle child: %v", err)
		}
		blockMerge := make(chan struct{})
		srv.mu.Lock()
		srv.blockMergeBackCh = blockMerge
		srv.mergeBackErr = protocol.NewRPCError(protocol.CodeConflict, protocol.ErrSessionBusy, "busy", nil)
		srv.mu.Unlock()

		if err := tt.Click("↩ Merge Summary"); err != nil {
			t.Fatalf("open Merge Summary popover: %v", err)
		}
		if !app.IsMergeBackPopoverOpen() {
			t.Fatal("expected Merge Summary popover open")
		}
		focusTextFieldByLabel(t, tt, "Handoff Note (optional)")
		tt.Type("keep this note")
		_ = tt.Alerts()

		if err := tt.Click("Send Summary"); err != nil {
			t.Fatalf("click Send Summary: %v", err)
		}
		if !app.IsMergeBackPopoverOpen() || !tt.HasText("Merging…") {
			t.Fatalf("expected Merge Summary popover open showing 'Merging…'; open=%v texts=%v", app.IsMergeBackPopoverOpen(), tt.Texts())
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.mergeBackCall)
			srv.mu.Unlock()
			return n == 1
		}, "in-flight MergeBackSession RPC reached server")

		if err := app.Vim().Registry().Execute("session.merge_back", map[string]string{
			"quick": "true",
			"note":  "duplicate",
		}); err != nil {
			t.Fatalf("duplicate session.merge_back: %v", err)
		}
		tt.Frame()
		srv.mu.Lock()
		if len(srv.mergeBackCall) != 1 {
			srv.mu.Unlock()
			t.Fatalf("expected in-flight merge-back dedup (1 RPC), got %d calls", len(srv.mergeBackCall))
		}
		srv.mu.Unlock()

		close(blockMerge)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !tt.HasText("Merging…") && tt.HasText("Send Summary")
		}, "MergeBackSession error settlement")

		if !app.IsMergeBackPopoverOpen() {
			t.Fatal("Merge Summary popover must stay open after RPC error")
		}
		mAlerts := strings.Join(tt.Alerts(), " | ")
		mAlertNode, hasMAlertNode := tt.AccessByRole(ui.RoleAlert, "")
		if !tt.HasText("currently running a turn") || !hasMAlertNode || (!strings.Contains(mAlerts, "currently running a turn") && !strings.Contains(mAlertNode.Name, "currently running a turn")) {
			t.Fatalf("expected RoleAlert busy error in Merge Summary popover; alerts=%q node=%+v hasNode=%v texts=%v",
				mAlerts, mAlertNode, hasMAlertNode, tt.Texts())
		}
		accNoteAfter, ok := tt.AccessByRole(ui.RoleTextField, "Handoff Note (optional)")
		if !ok || accNoteAfter.Value != "keep this note" {
			t.Fatalf("expected handoff note draft 'keep this note' preserved after error; ok=%v acc=%+v", ok, accNoteAfter)
		}
		if err := tt.Click("Cancel"); err != nil {
			t.Fatalf("close Merge Summary popover via Cancel: %v", err)
		}
		if app.IsMergeBackPopoverOpen() {
			t.Fatal("expected Merge Summary popover closed after Cancel")
		}

		// E. ForkModal in-flight dedup + RoleAlert error retention + branch draft preservation.
		if err := tt.Click("Beta feature session"); err != nil {
			t.Fatalf("select Beta feature session for ForkModal error test: %v", err)
		}
		blockFork := make(chan struct{})
		srv.mu.Lock()
		srv.blockForkCh = blockFork
		srv.forkErr = protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "fork branch exists", map[string]any{"branch": "feat/fork-dup"})
		srv.mu.Unlock()

		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open Fork modal for in-flight error test: %v", err)
		}
		if !app.IsForkModalOpen() {
			t.Fatal("expected Fork modal open")
		}
		focusTextFieldByLabel(t, tt, "Branch name (leave blank for auto skein/<hex>)…")
		tt.Type("feat/fork-dup")
		_ = tt.Alerts()

		if err := tt.Click("Create Fork"); err != nil {
			t.Fatalf("click Create Fork: %v", err)
		}
		if !app.IsForkModalOpen() || !tt.HasText("Forking…") {
			t.Fatalf("expected Fork modal open showing 'Forking…'; open=%v texts=%v", app.IsForkModalOpen(), tt.Texts())
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.forkCalls)
			srv.mu.Unlock()
			return n == 1
		}, "in-flight ForkSession RPC reached server")

		if err := app.Vim().Registry().Execute("session.fork", map[string]string{
			"quick":           "true",
			"create_worktree": "true",
			"worktree_branch": "feat/fork-second",
		}); err != nil {
			t.Fatalf("duplicate session.fork: %v", err)
		}
		tt.Frame()
		srv.mu.Lock()
		if len(srv.forkCalls) != 1 {
			srv.mu.Unlock()
			t.Fatalf("expected in-flight fork dedup (1 RPC), got %d calls", len(srv.forkCalls))
		}
		srv.mu.Unlock()

		close(blockFork)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !tt.HasText("Forking…") && tt.HasText("Create Fork")
		}, "ForkSession error settlement")

		if !app.IsForkModalOpen() {
			t.Fatal("ForkModal must stay open after RPC error")
		}
		fAlerts := strings.Join(tt.Alerts(), " | ")
		fAlertNode, hasFAlertNode := tt.AccessByRole(ui.RoleAlert, "")
		if !tt.HasText("feat/fork-dup") || !hasFAlertNode || (!strings.Contains(fAlerts, "feat/fork-dup") && !strings.Contains(fAlertNode.Name, "feat/fork-dup")) {
			t.Fatalf("expected RoleAlert error showing feat/fork-dup in ForkModal; alerts=%q node=%+v hasNode=%v texts=%v",
				fAlerts, fAlertNode, hasFAlertNode, tt.Texts())
		}
		accForkBranchAfter, ok := tt.AccessByRole(ui.RoleTextField, "Branch name (leave blank for auto skein/<hex>)…")
		if !ok || accForkBranchAfter.Value != "feat/fork-dup" {
			t.Fatalf("expected fork branch draft 'feat/fork-dup' preserved after error; ok=%v acc=%+v", ok, accForkBranchAfter)
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsForkModalOpen() {
			t.Fatal("expected Esc to close ForkModal after error")
		}
	})
}

func TestForkModalHandoffFallbackFocusRestoreTabBranchKeyAndSymmetricToast(t *testing.T) {
	t.Run("NoForkAutoFallbackToHandoffViaButtonAndCommand", func(t *testing.T) {
		srv := newT3UXMockServer()
		// Disable native fork AND all alternative harnesses so only Handoff is viable.
		// (sess-alpha-1 uses protocol.HarnessCodex, so leave only HarnessCodex available with CanFork=false.)
		for i := range srv.harnesses {
			srv.harnesses[i].Available = srv.harnesses[i].Kind == protocol.HarnessCodex
			srv.harnesses[i].Capabilities.CanFork = false
		}
		for i := range srv.sessions {
			srv.sessions[i].Capabilities.CanFork = false
		}

		app, _, tt := setupT3UXLiveApp(t, srv, "")

		accForkBtn, ok := tt.AccessByRole(ui.RoleButton, "Fork")
		if !ok || accForkBtn.Disabled {
			t.Fatalf("expected Composer Fork button clickable when CanFork=false, ok=%v acc=%+v", ok, accForkBtn)
		}
		assertNoTelemetryMarketing(t, "fork-fallback-button", tt.Texts())

		// 1. Clicking Composer "Fork" button auto-falls back to Handoff tab.
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("click Composer Fork button: %v", err)
		}
		if !app.IsForkModalOpen() || !app.IsHandoffModalOpen() || !tt.HasText("Goal-Directed Handoff") {
			t.Fatalf("expected ForkModal opened in Handoff fallback tab; forkOpen=%v handoffOpen=%v texts=%v",
				app.IsForkModalOpen(), app.IsHandoffModalOpen(), tt.Texts())
		}
		if accNativeTab, ok := tt.AccessByRole(ui.RoleTab, "Fork"); !ok || !accNativeTab.Disabled {
			t.Fatalf("expected Fork RoleTab disabled when !canFork; ok=%v acc=%+v", ok, accNativeTab)
		}
		tt.Key(0, ui.KeyEscape)
		if app.IsForkModalOpen() {
			t.Fatal("expected Esc to close fallback ForkModal")
		}

		// 2. Typing :fork in Command Bar ALSO auto-falls back to Handoff tab.
		tt.Type(":")
		tt.Type("fork")
		tt.Key(0, ui.KeyEnter)
		if !app.IsForkModalOpen() || !app.IsHandoffModalOpen() {
			t.Fatalf("expected :fork command to auto-fallback to Handoff tab; forkOpen=%v handoffOpen=%v",
				app.IsForkModalOpen(), app.IsHandoffModalOpen())
		}
		tt.Key(0, ui.KeyEscape)
	})

	t.Run("CancelRestoresPriorPaneContextWhileSubmitFocusesTimeline", func(t *testing.T) {
		srv := newT3UXMockServer()
		app, _, tt := setupT3UXLiveApp(t, srv, "")

		// A. Open from Sidebar -> Esc restores CtxSidebar.
		if err := app.Vim().Registry().Execute(vim.ActionPaneLeft, nil); err != nil {
			t.Fatalf("focus sidebar: %v", err)
		}
		tt.Frame()
		if app.Vim().Context() != vim.CtxSidebar {
			t.Fatalf("expected CtxSidebar before opening ForkModal, got %q", app.Vim().Context())
		}
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open ForkModal from CtxSidebar: %v", err)
		}
		tt.Key(0, ui.KeyEscape)
		if app.Vim().Context() != vim.CtxSidebar {
			t.Fatalf("cancelling ForkModal via Esc lost CtxSidebar: got %q", app.Vim().Context())
		}

		// B. Open from Diff -> Cancel button restores CtxDiff.
		if err := app.Vim().Registry().Execute(vim.ActionPaneRight, nil); err != nil {
			t.Fatalf("focus right panel: %v", err)
		}
		if err := app.Vim().Registry().Execute(vim.ActionPaneRight, nil); err != nil {
			t.Fatalf("ensure CtxDiff: %v", err)
		}
		tt.Frame()
		if app.Vim().Context() != vim.CtxDiff {
			t.Fatalf("expected CtxDiff before opening ForkModal, got %q", app.Vim().Context())
		}
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open ForkModal from CtxDiff: %v", err)
		}
		if err := tt.Click("Cancel"); err != nil {
			t.Fatalf("click Cancel in ForkModal: %v", err)
		}
		if app.Vim().Context() != vim.CtxDiff {
			t.Fatalf("cancelling ForkModal via Cancel lost CtxDiff: got %q", app.Vim().Context())
		}

		// C. Open from Composer NORMAL -> close button restores CtxComposer.
		if err := app.Vim().Registry().Execute(vim.ActionPaneComposer, nil); err != nil {
			t.Fatalf("focus composer normal: %v", err)
		}
		tt.Frame()
		if app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("expected CtxComposer before opening ForkModal, got %q", app.Vim().Context())
		}
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open ForkModal from CtxComposer: %v", err)
		}
		clickByRole(t, tt, ui.RoleButton, "Close")
		if app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("cancelling ForkModal via Close button lost CtxComposer: got %q", app.Vim().Context())
		}

		// D. Submitting Fork from CtxSidebar switches to new child thread in CtxTimeline.
		if err := app.Vim().Registry().Execute(vim.ActionPaneLeft, nil); err != nil {
			t.Fatalf("focus sidebar before submit: %v", err)
		}
		tt.Frame()
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open ForkModal for submit: %v", err)
		}
		if err := tt.Click("Create Fork"); err != nil {
			t.Fatalf("click Create Fork: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !app.IsForkModalOpen() && len(srv.forkCalls) == 1
		}, "Fork submit settled")
		if app.Vim().Context() != vim.CtxTimeline {
			t.Fatalf("expected CtxTimeline after successful Fork submit, got %q", app.Vim().Context())
		}
	})

	t.Run("TabPassthroughHandoffBranchCmdEnterInFlightReopenGuardAndToast", func(t *testing.T) {
		srv := newT3UXMockServer()
		app, _, tt := setupT3UXLiveApp(t, srv, "")

		if err := tt.Click("Beta feature session"); err != nil {
			t.Fatalf("select Beta feature session: %v", err)
		}

		// 1. Non-visual-1: while forkInFlight is true, re-invoking openForkModal / openHandoffModal must no-op.
		blockFork := make(chan struct{})
		srv.mu.Lock()
		srv.blockForkCh = blockFork
		srv.mu.Unlock()

		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open ForkModal: %v", err)
		}
		// Tab key passes through root gate without dismissing modal or leaking to workspace Vim.
		tt.Key(0, ui.KeyTab)
		if !app.IsForkModalOpen() {
			t.Fatal("pressing Tab inside ForkModal must not close ForkModal")
		}
		if err := tt.Click("Create Fork"); err != nil {
			t.Fatalf("click Create Fork: %v", err)
		}
		if !tt.HasText("Forking…") {
			t.Fatalf("expected 'Forking…' in-flight state; texts=%v", tt.Texts())
		}
		_ = app.Vim().Registry().Execute("session.fork", nil)
		_ = app.Vim().Registry().Execute(vim.ActionSessionHandoff, nil)
		tt.Frame()
		if !app.IsForkModalOpen() || app.IsHandoffModalOpen() || !tt.HasText("Forking…") {
			t.Fatalf("re-opening Fork/Handoff while forkInFlight must be ignored; forkOpen=%v handoffOpen=%v texts=%v",
				app.IsForkModalOpen(), app.IsHandoffModalOpen(), tt.Texts())
		}
		srv.mu.Lock()
		srv.blockForkCh = nil
		srv.mu.Unlock()
		close(blockFork)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !app.IsForkModalOpen()
		}, "in-flight Fork completed")

		// 2. P2-4 & Non-visual-2: In Handoff tab, fork-branch-input ignores bare Enter and submits on Cmd+Enter with symmetric toast.
		if err := tt.Click("Beta feature session"); err != nil {
			t.Fatalf("re-select Beta feature session: %v", err)
		}
		if err := tt.Click("Fork"); err != nil {
			t.Fatalf("open ForkModal: %v", err)
		}
		if err := tt.Click("Handoff"); err != nil {
			t.Fatalf("switch to Handoff tab: %v", err)
		}
		tt.Type("Verify Handoff branch Cmd+Enter")

		if err := tt.Click("New Isolated Worktree"); err != nil {
			t.Fatalf("select New Isolated Worktree in Handoff mode: %v", err)
		}
		focusTextFieldByLabel(t, tt, "Branch name (leave blank for auto skein/<hex>)…")
		tt.Type("feat/handoff-cmd-enter")

		// Bare Enter must NOT submit in Handoff mode!
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		srv.mu.Lock()
		nBefore := len(srv.handoffCalls)
		srv.mu.Unlock()
		if nBefore != 0 || !app.IsHandoffModalOpen() {
			t.Fatalf("bare Enter in fork-branch-input under Handoff mode must NOT submit; calls=%d open=%v", nBefore, app.IsHandoffModalOpen())
		}

		// Cmd+Enter submits Handoff and displays symmetric ToastHandoffSucceeded!
		tt.Key(ui.Cmd, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.handoffCalls)
			srv.mu.Unlock()
			return n == 1 && !app.IsForkModalOpen()
		}, "Handoff Cmd+Enter submission")

		srv.mu.Lock()
		gotHandoff := srv.handoffCalls[0]
		srv.mu.Unlock()
		if !gotHandoff.CreateWorktree || gotHandoff.WorktreeBranch != "feat/handoff-cmd-enter" {
			t.Fatalf("unexpected Handoff worktree params: %+v", gotHandoff)
		}
		if !tt.HasText(`Created handoff thread "Verify Handoff branch Cmd+Enter".`) {
			t.Fatalf("expected symmetric ToastHandoffSucceeded toast; texts=%v", tt.Texts())
		}
		if app.Vim().Context() != vim.CtxTimeline {
			t.Fatalf("expected CtxTimeline after Handoff submit, got %q", app.Vim().Context())
		}
		assertNoTelemetryMarketing(t, "after-handoff-toast", tt.Texts())
	})
}
