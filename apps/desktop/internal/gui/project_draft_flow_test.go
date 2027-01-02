package gui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// draftFlowMockServer simulates a real skeind daemon for zero-session OpenProject ->
// draft harness selection -> first-message auto-CreateSession + StartTurn + streamed reply.
type draftFlowMockServer struct {
	mu        sync.Mutex
	hostID    string
	hostName  string
	harnesses []protocol.HarnessInfo
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	branches  map[string][]protocol.BranchRef
	sessions  []protocol.Session

	createSessionErr  *protocol.RPCError
	createSessionGate chan struct{}
	startTurnErr      *protocol.RPCError
	startTurnGate     chan struct{}
	worktreeListGate  chan struct{}
	worktreeDiffGate  chan struct{}
	sessionListGate   chan struct{}
	createCalls       []protocol.CreateSessionParams
	startTurnCalls    []protocol.StartTurnParams
	setHarnessCalls   []protocol.SetSessionHarnessParams
	filesCalls        []protocol.ListWorktreeFilesParams
	worktreeListCalls []string
	worktreeDiffCalls []string
	sessionListCalls  []string
	workspaceFiles    []string

	seq       atomic.Uint64
	projSeq   atomic.Int64
	sessSeq   atomic.Int64
	activeSrv *pipeJSONStream
}

func newDraftFlowMockServer() *draftFlowMockServer {
	s := &draftFlowMockServer{
		hostID:    "host-local",
		hostName:  "local",
		worktrees: make(map[string][]protocol.WorktreeInfo),
		branches:  make(map[string][]protocol.BranchRef),
		workspaceFiles: []string{
			"README.md",
			"cmd/skeind/main.go",
			"internal/daemon/router.go",
			"apps/desktop/internal/gui/composer_autocomplete.go",
		},
		harnesses: []protocol.HarnessInfo{
			{
				Kind:          protocol.HarnessCodex,
				DisplayName:   "Codex CLI",
				Available:     true,
				Version:       "0.172.0",
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{
						ID:              "gpt-5.3-codex",
						DisplayName:     "GPT-5.3 Codex",
						Provider:        "OpenAI",
						Default:         true,
						ReasoningEffort: "medium",
						Efforts:         []string{"low", "medium", "high", "xhigh"},
					},
				},
			},
			{
				Kind:          protocol.HarnessOMP,
				DisplayName:   "OMP",
				Available:     true,
				Version:       "omp/19.1.1",
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{
						ID:              "anthropic/claude-opus-4-6",
						DisplayName:     "Claude Opus 4.6",
						Provider:        "Anthropic",
						Default:         true,
						ReasoningEffort: "high",
						Efforts:         []string{"low", "medium", "high", "xhigh"},
					},
				},
			},
			{
				Kind:          protocol.HarnessOpenCode,
				DisplayName:   "OpenCode",
				Available:     true,
				Version:       "1.19.6",
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{
						ID:              "anthropic/claude-sonnet-4-5",
						DisplayName:     "Claude Sonnet 4.5",
						Provider:        "Anthropic",
						Default:         true,
						ReasoningEffort: "medium",
						Efforts:         []string{"low", "medium", "high"},
					},
				},
			},
			{Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity", Available: false},
		},
	}
	s.seq.Store(1)
	return s
}

func (s *draftFlowMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *draftFlowMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *draftFlowMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
	s.mu.Lock()
	srv := s.activeSrv
	s.mu.Unlock()
	if srv == nil {
		return
	}
	nextSeq := s.seq.Add(1)
	ev, err := protocol.NewEventEnvelope(nextSeq, nextSeq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, *ev)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (s *draftFlowMockServer) serve(st *pipeJSONStream) {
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
		sendErr := func(rpcErr *protocol.RPCError) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   rpcErr,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			s.mu.Lock()
			hs := append([]protocol.HarnessInfo(nil), s.harnesses...)
			s.mu.Unlock()
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-draft-test",
				HostID:        s.hostID,
				HostName:      s.hostName,
				CurrentSeq:    s.seq.Load(),
				Harnesses:     hs,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: s.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			s.mu.Lock()
			s.activeSrv = st
			s.mu.Unlock()
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectOpen:
			var p struct {
				Path     string `json:"path"`
				RootPath string `json:"root_path"`
				Name     string `json:"name"`
			}
			_ = json.Unmarshal(req.Params, &p)
			root := strings.TrimSpace(p.Path)
			if root == "" {
				root = strings.TrimSpace(p.RootPath)
			}
			name := strings.TrimSpace(p.Name)
			if name == "" {
				name = filepath.Base(root)
			}
			n := s.projSeq.Add(1)
			projID := fmt.Sprintf("proj-%d", n)
			proj := protocol.Project{
				ID:            projID,
				HostID:        s.hostID,
				Name:          name,
				RootPath:      root,
				DefaultBranch: "main",
				CreatedAt:     time.Now().UTC(),
			}
			wt := protocol.WorktreeInfo{
				ID:        fmt.Sprintf("wt-%d-main", n),
				ProjectID: projID,
				Name:      "main",
				Path:      root,
				Branch:    "main",
				IsMain:    true,
			}
			s.mu.Lock()
			s.projects = append(s.projects, proj)
			s.worktrees[projID] = []protocol.WorktreeInfo{wt}
			s.mu.Unlock()
			// Like real skeind handleProjectOpen, creates 0 sessions!
			sendOK(proj)
		case protocol.MethodProjectList:
			s.mu.Lock()
			out := append([]protocol.Project(nil), s.projects...)
			s.mu.Unlock()
			sendOK(out)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.worktreeListCalls = append(s.worktreeListCalls, p.ProjectID)
			out := append([]protocol.WorktreeInfo(nil), s.worktrees[p.ProjectID]...)
			gate := s.worktreeListGate
			s.mu.Unlock()
			if gate != nil {
				go func(resp []protocol.WorktreeInfo) {
					<-gate
					sendOK(resp)
				}(out)
				continue
			}
			sendOK(out)
		case protocol.MethodWorktreeBranches:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			if extra, ok := s.branches[p.ProjectID]; ok && len(extra) > 0 {
				out := append([]protocol.BranchRef(nil), extra...)
				s.mu.Unlock()
				sendOK(out)
				continue
			}
			wts := s.worktrees[p.ProjectID]
			var out []protocol.BranchRef
			for _, wt := range wts {
				out = append(out, protocol.BranchRef{
					Name:       wt.Branch,
					Current:    wt.IsMain,
					IsDefault:  wt.IsMain,
					WorktreeID: wt.ID,
				})
			}
			s.mu.Unlock()
			sendOK(out)
		case protocol.MethodWorktreeDiff:
			var p struct {
				WorktreeID string `json:"worktree_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.worktreeDiffCalls = append(s.worktreeDiffCalls, p.WorktreeID)
			gate := s.worktreeDiffGate
			s.mu.Unlock()
			if gate != nil {
				go func(wtID string) {
					<-gate
					sendOK(protocol.DiffUpdatedPayload{WorktreeID: wtID})
				}(p.WorktreeID)
				continue
			}
			sendOK(protocol.DiffUpdatedPayload{WorktreeID: p.WorktreeID})
		case protocol.MethodWorktreeFiles:
			var p protocol.ListWorktreeFilesParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.filesCalls = append(s.filesCalls, p)
			files := append([]string(nil), s.workspaceFiles...)
			s.mu.Unlock()
			sendOK(protocol.ListWorktreeFilesResult{
				WorktreeID: p.WorktreeID,
				Files:      files,
			})
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.sessionListCalls = append(s.sessionListCalls, p.ProjectID)
			var out []protocol.Session
			for _, sess := range s.sessions {
				if p.ProjectID == "" || sess.ProjectID == p.ProjectID {
					out = append(out, sess)
				}
			}
			gate := s.sessionListGate
			s.mu.Unlock()
			if gate != nil {
				go func(resp []protocol.Session) {
					<-gate
					sendOK(resp)
				}(out)
				continue
			}
			sendOK(out)
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		case protocol.MethodSessionCreate:
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.createCalls = append(s.createCalls, p)
			failErr := s.createSessionErr
			gate := s.createSessionGate
			s.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if failErr != nil {
				sendErr(failErr)
				continue
			}

			n := s.sessSeq.Add(1)
			sessID := fmt.Sprintf("sess-%d", n)
			wtID := ""
			wtBranch := "main"
			wtPath := ""
			s.mu.Lock()
			var proj protocol.Project
			for _, pr := range s.projects {
				if pr.ID == p.ProjectID {
					proj = pr
					break
				}
			}
			if p.CreateWorktree {
				wtID = fmt.Sprintf("wt-auto-%d", n)
				if strings.TrimSpace(p.WorktreeBranch) != "" {
					wtBranch = strings.TrimSpace(p.WorktreeBranch)
				} else {
					wtBranch = fmt.Sprintf("skein/%06x", n)
				}
				wtPath = filepath.Join(proj.RootPath, ".wt-"+sessID)
				s.worktrees[p.ProjectID] = append(s.worktrees[p.ProjectID], protocol.WorktreeInfo{
					ID:         wtID,
					ProjectID:  p.ProjectID,
					Name:       wtID,
					Path:       wtPath,
					Branch:     wtBranch,
					BaseBranch: proj.DefaultBranch,
					IsMain:     false,
				})
			} else if wts := s.worktrees[p.ProjectID]; len(wts) > 0 {
				matched := wts[0]
				if strings.TrimSpace(p.WorktreeID) != "" {
					for _, cand := range wts {
						if cand.ID == strings.TrimSpace(p.WorktreeID) {
							matched = cand
							break
						}
					}
				}
				wtID = matched.ID
				wtBranch = matched.Branch
				wtPath = matched.Path
			}
			access := p.AccessMode
			if access == "" {
				access = protocol.AccessFullAuto
			}
			model := strings.TrimSpace(p.Model)
			if model == "" {
				model = string(p.Harness)
			}
			sess := protocol.Session{
				ID:              sessID,
				ProjectID:       p.ProjectID,
				WorktreeID:      wtID,
				HostID:          s.hostID,
				Title:           p.Title,
				Harness:         p.Harness,
				Model:           model,
				ReasoningEffort: strings.TrimSpace(p.ReasoningEffort),
				AccessMode:      access,
				Status:          protocol.SessionIdle,
				Capabilities: protocol.Capabilities{
					CanSteer:            p.Harness == protocol.HarnessCodex || p.Harness == protocol.HarnessOMP,
					CanResume:           true,
					SupportsThinking:    true,
					SupportsApprovals:   true,
					SupportsModelSwitch: true,
					SupportsCancel:      true,
				},
				SourceContext: &protocol.SessionSourceContext{
					RepoRoot:     proj.RootPath,
					WorktreePath: wtPath,
					Branch:       wtBranch,
				},
				CreatedAt: time.Now().UTC(),
				UpdatedAt: time.Now().UTC(),
			}
			s.sessions = append(s.sessions, sess)
			s.mu.Unlock()
			sendOK(sess)
			go s.pushEvent(sess.ID, "", protocol.EventSessionCreated, sess)
		case protocol.MethodSessionSetHarness:
			var p protocol.SetSessionHarnessParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.setHarnessCalls = append(s.setHarnessCalls, p)
			var updated protocol.Session
			for i := range s.sessions {
				if s.sessions[i].ID == p.SessionID {
					s.sessions[i].Harness = p.Harness
					if strings.TrimSpace(p.Model) != "" {
						s.sessions[i].Model = strings.TrimSpace(p.Model)
					} else {
						s.sessions[i].Model = string(p.Harness)
					}
					if strings.TrimSpace(p.ReasoningEffort) != "" {
						s.sessions[i].ReasoningEffort = strings.TrimSpace(p.ReasoningEffort)
					}
					updated = s.sessions[i]
					break
				}
			}
			s.mu.Unlock()
			sendOK(updated)
			go s.pushEvent(updated.ID, "", protocol.EventSessionUpdated, updated)
		case protocol.MethodTurnStart:
			var p struct {
				protocol.StartTurnParams
				ClientMsgID string `json:"client_msg_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.startTurnCalls = append(s.startTurnCalls, p.StartTurnParams)
			gate := s.startTurnGate
			s.mu.Unlock()
			handleTurnStart := func(p struct {
				protocol.StartTurnParams
				ClientMsgID string `json:"client_msg_id"`
			}) {
				if gate != nil {
					<-gate
				}
				s.mu.Lock()
				failErr := s.startTurnErr
				s.mu.Unlock()
				if failErr != nil {
					sendErr(failErr)
					return
				}
				turnID := fmt.Sprintf("turn-%d", s.seq.Load()+1)
				sendOK(map[string]any{
					"turn_id":       turnID,
					"session_id":    p.SessionID,
					"client_msg_id": p.ClientMsgID,
				})
				startedPayload := map[string]any{
					"turn_id":       turnID,
					"prompt":        p.Prompt,
					"client_msg_id": p.ClientMsgID,
				}
				if len(p.Attachments) > 0 {
					startedPayload["attachments"] = p.Attachments
				}
				s.pushEvent(p.SessionID, turnID, protocol.EventTurnStarted, startedPayload)
				s.pushEvent(p.SessionID, turnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
					MessageID: "msg-" + turnID,
					Role:      protocol.RoleAssistant,
					Delta:     "ACK: " + p.Prompt,
				})
				s.pushEvent(p.SessionID, turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
					TurnID:     turnID,
					StopReason: "end_turn",
				})
			}
			if gate != nil {
				go handleTurnStart(p)
				continue
			}
			handleTurnStart(p)
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func connectDraftFlowPool(t *testing.T, srv *draftFlowMockServer) *client.Pool {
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
		Address:       "mock://local",
		ZeroTelemetry: true,
	}, "tok-local"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	return pool
}

func makeTempGitRepo(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir git repo %s: %v", name, err)
	}
	return dir
}

func TestOpenProjectSidebarShowsProjectInfoNeverEmptySearch(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repoA := makeTempGitRepo(t, "aurora-repo")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoA, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Open Project modal opens automatically for empty live workspace; pick repoA (0 sessions).
	if !app.IsProjectModalOpen() {
		t.Fatalf("expected Open Project modal on empty live workspace")
	}
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1
	}, "live OpenProject succeeds with 0 sessions")

	// 1. Default sidebar view is now By Project ("projects"): shows collapsible project folder & empty cue,
	//    never "Projects (1)" overview or broken "No threads matching \"\"."!
	if app.SidebarView() != "projects" {
		t.Fatalf("expected default sidebar view 'projects', got %q", app.SidebarView())
	}
	if tt.HasText(`No threads matching "".`) {
		t.Fatalf("broken empty-search message rendered after opening project: texts=%v", tt.Texts())
	}
	if tt.HasText("Projects (1)") || tt.HasText("已打开项目") {
		t.Fatalf("sidebar must not render removed Projects overview section; texts=%v", tt.Texts())
	}
	if !tt.HasText("aurora-repo") || !tt.HasText("No threads yet") {
		t.Fatalf("expected project group header & empty cue in default Projects view; texts=%v", tt.Texts())
	}
	// Chat header must also display active project context instead of blank bar.
	if !tt.HasText("aurora-repo /") {
		t.Fatalf("expected active project name in chat header during draft state; texts=%v", tt.Texts())
	}
	assertStrictNoTelemetryCopy(t, "sidebar-draft-en", tt.Texts())

	// Collapsing the sole project must keep its header visible so user can re-expand it!
	if err := tt.Click("aurora-repo"); err != nil {
		t.Fatalf("collapse project header: %v", err)
	}
	if !tt.HasText("▸ aurora-repo") {
		t.Fatalf("collapsed project header vanished instead of staying visible; texts=%v", tt.Texts())
	}
	if tt.HasText(`No threads matching "".`) {
		t.Fatalf("collapsing all projects triggered false empty-search state; texts=%v", tt.Texts())
	}
	// Re-expand.
	if err := tt.Click("▸ aurora-repo"); err != nil {
		t.Fatalf("re-expand project header: %v", err)
	}
	if !tt.HasText("aurora-repo") || tt.HasText("▸ aurora-repo") {
		t.Fatalf("expected project header expanded again; texts=%v", tt.Texts())
	}

	// 2. Attention view (reachable via <Space>sv from projects): shows minimal empty cue & "+ New thread".
	tt.Type(" sv")
	if app.SidebarView() != "attention" {
		t.Fatalf("expected attention view after <Space>sv from projects, got %q", app.SidebarView())
	}
	for _, want := range []string{"No threads yet", "+ New thread"} {
		if !tt.HasText(want) {
			t.Fatalf("expected clean empty-threads cue %q in Attention sidebar; texts=%v", want, tt.Texts())
		}
	}

	// 3. Explicit non-matching sidebar search query STILL renders SidebarSearchEmpty(query).
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil); err != nil {
		t.Fatalf("switch back to projects view: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Search threads & files…"); err != nil {
		t.Fatalf("focus sidebar search: %v", err)
	}
	tt.Type("zzz-no-match")
	if !tt.HasText(`No threads matching "zzz-no-match".`) {
		t.Fatalf("expected SidebarSearchEmpty for explicit non-matching query; texts=%v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("aurora-repo") {
		t.Fatalf("expected project restored after clearing search query; texts=%v", tt.Texts())
	}

	// 4. zh-CN localization renders redesigned sidebar cleanly without Projects overview or telemetry copy.
	if err := app.Vim().Registry().Execute("app.toggle_locale", nil); err != nil {
		t.Fatalf("toggle locale to zh-CN: %v", err)
	}
	tt.Type(" sv") // projects -> attention (Attention Inbox)
	tt.Frame()
	if tt.HasText("已打开项目") {
		t.Fatalf("zh-CN sidebar must not show 已打开项目 section; texts=%v", tt.Texts())
	}
	if !tt.HasText("暂无会话") || !tt.HasText("+ 新建会话") {
		t.Fatalf("expected zh-CN empty-threads cue and + 新建会话 CTA; texts=%v", tt.Texts())
	}
	assertStrictNoTelemetryCopy(t, "sidebar-draft-zh", tt.Texts())

	// 5. Minimum 920x580 viewport: sidebar empty CTA & draft footer chips stay within bounds
	// (right panel starts hidden -> 1 splitter; open right panel to also verify tight 3-column bounds).
	tt.Resize(920, 580)
	if app.RightPanelOpen() {
		t.Fatal("expected right panel hidden by default at 920x580")
	}
	var defaultDivs []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Name == "Divider" && a.Bounds.W > 0 && a.Bounds.H > 0 {
			defaultDivs = append(defaultDivs, a.Bounds)
		}
	}
	if len(defaultDivs) != 1 {
		t.Fatalf("expected 1 splitter with right panel hidden by default at 920x580, got %d", len(defaultDivs))
	}
	if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("open right panel at 920x580: %v", err)
	}
	tt.Frame()
	var divs []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Name == "Divider" && a.Bounds.W > 0 && a.Bounds.H > 0 {
			divs = append(divs, a.Bounds)
		}
	}
	if len(divs) < 2 {
		t.Fatalf("expected 2 splitters at 920x580 with right panel open, got %d", len(divs))
	}
	sidebarRect := ui.Rect{X: 0, Y: 0, W: divs[0].X, H: 580}
	centerRect := ui.Rect{X: divs[0].X, Y: 0, W: divs[1].X - divs[0].X, H: 580}
	emptyNewBtn := requireAccess(t, tt, ui.RoleButton, "+ 新建会话")
	assertRectInside(t, "sidebar empty new-thread button inside 920x580 sidebar", emptyNewBtn.Bounds, sidebarRect)
	accessChip := requireAccess(t, tt, ui.RoleButton, "完全访问")
	assertRectInside(t, "draft access chip inside 920x580 center", accessChip.Bounds, centerRect)
	modelChip := requireAccess(t, tt, ui.RoleButton, "Codex · GPT-5.3 Codex · 中")
	assertRectInside(t, "draft model/harness chip inside 920x580 center", modelChip.Bounds, centerRect)
}

func TestBottomLeftHarnessSelectorAndDraftPromptAutoCreateSession(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repoA := makeTempGitRepo(t, "nebula-repo")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoA, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Open repoA (0 sessions -> draft composer state).
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("open project: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1
	}, "project opened")

	// 1. Composer footer chips (Access, Place, Model/Harness) are immediately rendered and clickable even with 0 sessions!
	modelChipAcc, ok := tt.AccessByRole(ui.RoleButton, "Codex · GPT-5.3 Codex · Medium")
	if !ok || modelChipAcc.Disabled {
		t.Fatalf("expected enabled model/harness chip in draft state; ok=%v acc=%+v texts=%v", ok, modelChipAcc, tt.Texts())
	}
	// Click model chip -> opens directly into unified catalog with provider tabs & effort slider.
	clickByRole(t, tt, ui.RoleButton, "Codex · GPT-5.3 Codex · Medium")
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected model picker open in draft state")
	}
	// Unavailable harness tab (Antigravity) clearly shows unavailable message.
	clickByRole(t, tt, ui.RoleTab, "Antigravity")
	if !tt.HasText("Antigravity is not installed or unavailable on this host") {
		t.Fatalf("expected unavailable Antigravity message; texts=%v", tt.Texts())
	}
	// Switch to available OpenCode tab and select Claude Sonnet 4.5 (multi-effort -> stays open on OpenCode tab).
	clickByRole(t, tt, ui.RoleTab, "OpenCode")
	clickByRole(t, tt, ui.RoleListItem, "Claude Sonnet 4.5")
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected model picker to remain open after draft selection of multi-effort model; open=%v",
			app.IsModelPickerOpen())
	}
	if app.ActiveThreadHarness() != protocol.HarnessOpenCode || app.ActiveThreadModel() != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("expected selected draft harness=opencode model=anthropic/claude-sonnet-4-5; got harness=%q model=%q",
			app.ActiveThreadHarness(), app.ActiveThreadModel())
	}
	// User can immediately tweak draft effort without reopening!
	clickByRole(t, tt, ui.RoleListItem, "High")
	if app.ActiveThreadEffort() != "high" {
		t.Fatalf("expected draft effort updated to high, got %q", app.ActiveThreadEffort())
	}

	// 2. Clicking "Full access" transitions cleanly out of ModelPicker into Access popover.
	if err := tt.Click("Full access"); err != nil {
		t.Fatalf("open draft access popover: %v", err)
	}
	if app.IsModelPickerOpen() || !app.IsAccessPopoverOpen() {
		t.Fatalf("expected clicking Full access to close ModelPicker and open Access popover; modelOpen=%v accessOpen=%v",
			app.IsModelPickerOpen(), app.IsAccessPopoverOpen())
	}
	if err := tt.Click("Auto-accept edits"); err != nil {
		t.Fatalf("select Auto-accept edits in draft state: %v", err)
	}
	if app.ActiveThreadAccessMode() != protocol.AccessAutoEdit {
		t.Fatalf("expected draft access mode auto_edit, got %q", app.ActiveThreadAccessMode())
	}

	if err := tt.Click("nebula-repo › main"); err != nil {
		t.Fatalf("open draft worktree popover: %v", err)
	}
	if !app.IsWherePopoverOpen() {
		t.Fatalf("expected worktree popover open in draft state")
	}
	if err := tt.Click("New isolated worktree"); err != nil {
		t.Fatalf("select New isolated worktree in draft state: %v", err)
	}
	if !app.IsWherePopoverOpen() || !tt.HasText("New Worktree") {
		t.Fatalf("expected custom-name submenu open after clicking New isolated worktree in draft state; open=%v texts=%v", app.IsWherePopoverOpen(), tt.Texts())
	}
	focusTextFieldByLabel(t, tt, "Worktree / branch name (e.g. feat/login)…")
	tt.Type("feat/draft-custom")
	if err := tt.Click("Create & Move"); err != nil {
		t.Fatalf("submit custom draft worktree name: %v", err)
	}
	if app.EnvMode() != "worktree" {
		t.Fatalf("expected envMode=worktree, got %q", app.EnvMode())
	}
	if !app.DraftCreateWorktree() || app.DraftWorktreeBranch() != "feat/draft-custom" {
		t.Fatalf("expected DraftCreateWorktree=true DraftWorktreeBranch=feat/draft-custom, got create=%v branch=%q",
			app.DraftCreateWorktree(), app.DraftWorktreeBranch())
	}
	if app.IsWherePopoverOpen() {
		t.Fatalf("expected worktree popover closed after submitting custom worktree name")
	}

	// 3. Failure during auto-CreateSession restores user's draft text and shows error toast (never silently drops!).
	srv.mu.Lock()
	srv.createSessionErr = protocol.NewRPCError(
		protocol.CodeHarnessUnavailable,
		protocol.ErrHarnessUnavailable,
		"opencode unavailable",
		map[string]any{"harness": "opencode"},
	)
	srv.mu.Unlock()

	tt.Type("i")
	tt.Type("Investigate startup latency")
	tt.Key(0, ui.KeyEnter)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ComposerDraft() == "Investigate startup latency" &&
			tt.HasText("Harness opencode is unavailable on this host.")
	}, "draft text restored & error toast shown on CreateSession failure")

	// Clear injected error and switch to OMP (Claude Opus 4.6) via Model Picker, then send!
	srv.mu.Lock()
	srv.createSessionErr = nil
	srv.mu.Unlock()

	clickByRole(t, tt, ui.RoleButton, "OpenCode · Claude Sonnet 4.5 · High")
	clickByRole(t, tt, ui.RoleTab, "OMP")
	clickByRole(t, tt, ui.RoleListItem, "Claude Opus 4.6")
	if !app.IsModelPickerOpen() {
		t.Fatalf("expected draft pick of Claude Opus 4.6 to keep ModelPicker open; open=%v",
			app.IsModelPickerOpen())
	}
	if app.ActiveThreadHarness() != protocol.HarnessOMP || app.ActiveThreadModel() != "anthropic/claude-opus-4-6" {
		t.Fatalf("expected draft harness=omp model=anthropic/claude-opus-4-6, got harness=%q model=%q",
			app.ActiveThreadHarness(), app.ActiveThreadModel())
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsModelPickerOpen() {
		t.Fatal("expected single Esc to close ModelPicker")
	}

	// 4. Send message via circular Send button from draft state -> auto-creates session with omp + model + effort + auto_edit + worktree & starts turn!
	clickByRole(t, tt, ui.RoleButton, "Send")

	waitForCondition(t, tt, 4*time.Second, func() bool {
		return app.ActiveThreadID() != "" &&
			tt.HasText("ACK: Investigate startup latency") &&
			app.ActiveThreadHarness() == protocol.HarnessOMP
	}, "draft send auto-created session, dispatched turn.start, and rendered streamed reply")

	srv.mu.Lock()
	if len(srv.createCalls) < 2 {
		srv.mu.Unlock()
		t.Fatalf("expected 2 session.create calls (1 failed + 1 succeeded), got %d", len(srv.createCalls))
	}
	lastCreate := srv.createCalls[len(srv.createCalls)-1]
	turnCount := len(srv.startTurnCalls)
	var firstTurn protocol.StartTurnParams
	if turnCount > 0 {
		firstTurn = srv.startTurnCalls[0]
	}
	srv.mu.Unlock()

	if lastCreate.Harness != protocol.HarnessOMP {
		t.Fatalf("expected CreateSession Harness=omp, got %q", lastCreate.Harness)
	}
	if lastCreate.Model != "anthropic/claude-opus-4-6" {
		t.Fatalf("expected CreateSession Model=anthropic/claude-opus-4-6, got %q", lastCreate.Model)
	}
	if lastCreate.ReasoningEffort != "high" {
		t.Fatalf("expected CreateSession ReasoningEffort=high, got %q", lastCreate.ReasoningEffort)
	}
	if lastCreate.AccessMode != protocol.AccessAutoEdit {
		t.Fatalf("expected CreateSession AccessMode=auto_edit, got %q", lastCreate.AccessMode)
	}
	if !lastCreate.CreateWorktree || lastCreate.WorktreeBranch != "feat/draft-custom" {
		t.Fatalf("expected CreateSession CreateWorktree=true WorktreeBranch=feat/draft-custom, got create=%v branch=%q",
			lastCreate.CreateWorktree, lastCreate.WorktreeBranch)
	}
	if lastCreate.Title != "Investigate startup latency" {
		t.Fatalf("expected derived session title from prompt, got %q", lastCreate.Title)
	}
	if turnCount != 1 || firstTurn.Prompt != "Investigate startup latency" {
		t.Fatalf("expected 1 StartTurn call with prompt; count=%d first=%+v", turnCount, firstTurn)
	}

	// 5. Opening a 2nd project focuses the new project in draft mode (without wiping the 1st project's thread).
	repoB := makeTempGitRepo(t, "zenith-repo")
	if err := tt.Click("Open project"); err != nil {
		t.Fatalf("open project modal for 2nd project: %v", err)
	}
	if !app.IsProjectModalOpen() {
		t.Fatalf("expected Open Project modal opened")
	}
	// Focus manual path input cleanly by role text field.
	var pathLabel string
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleTextField && strings.Contains(a.Name, "repository path") {
			pathLabel = a.Name
			break
		}
	}
	if pathLabel == "" {
		t.Fatalf("missing manual repository path input in project modal")
	}
	clickByRole(t, tt, ui.RoleTextField, pathLabel)
	tt.Type(repoB)
	tt.Key(0, ui.KeyEnter)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 2 && tt.HasText("zenith-repo /")
	}, "opening 2nd zero-session project switches chat header to zenith-repo draft state")

	if app.ActiveThreadID() != "" {
		t.Fatalf("expected draft state (ActiveThreadID==\"\") for newly opened zero-session project, got %q", app.ActiveThreadID())
	}
	if tt.HasText("Projects (2)") {
		t.Fatalf("sidebar must not render Projects (2) overview section; texts=%v", tt.Texts())
	}
	if !tt.HasText("Investigate startup latency") {
		t.Fatalf("expected first project's thread preserved in sidebar; texts=%v", tt.Texts())
	}

	// 6. Switching between nebula-repo's thread (via sidebar click) and empty zenith-repo (via Open Project modal)
	//    seamlessly toggles between active session view and draft composer state.
	if err := tt.Click("Investigate startup latency"); err != nil {
		t.Fatalf("click nebula-repo thread in sidebar: %v", err)
	}
	if app.ActiveThreadID() == "" || !tt.HasText("nebula-repo /") {
		t.Fatalf("expected clicking nebula-repo thread to activate its session; active=%q texts=%v", app.ActiveThreadID(), tt.Texts())
	}
	clickByRole(t, tt, ui.RoleButton, "Open project")
	if !app.IsProjectModalOpen() {
		t.Fatalf("expected Open Project modal open when switching projects")
	}
	clickByRole(t, tt, ui.RoleButton, "zenith-repo")
	if app.ActiveThreadID() != "" || !tt.HasText("zenith-repo /") {
		t.Fatalf("expected selecting empty zenith-repo to enter draft state; active=%q texts=%v", app.ActiveThreadID(), tt.Texts())
	}

	// 7. Disconnected host in draft mode must preserve composer draft and show error toast.
	if err := pool.DisconnectHost(srv.hostID); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	app.SyncFromPool()
	tt.Frame()
	tt.Type("i")
	tt.Type("Offline draft message")
	tt.Key(0, ui.KeyEnter)
	if app.ComposerDraft() != "Offline draft message" {
		t.Fatalf("expected disconnected draft submit to preserve composer text, got %q", app.ComposerDraft())
	}
	if !tt.HasText("Host is not connected.") {
		t.Fatalf("expected disconnected error toast; texts=%v", tt.Texts())
	}
}

func TestDraftProjectModeAtFileAutocompleteAndInitialAttachments(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repoDir := makeTempGitRepo(t, "draft-ac-repo")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoDir, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Open repoDir with 0 existing sessions -> enters draftProjectMode (ActiveThreadID == "").
	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("open project: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1 && app.ActiveThreadID() == ""
	}, "zero-session draft project ready")

	// Enter composer INSERT mode and trigger '@' file autocomplete while th == nil.
	tt.Type("i")
	tt.Type("Review @router.go")
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return app.IsComposerAutocompleteOpen() &&
			app.ComposerAutocompleteKind() == "file" &&
			app.ComposerAutocompleteCount() == 1
	}, "draft mode @router.go loaded workspace files via worktree.files")

	srv.mu.Lock()
	filesCallCount := len(srv.filesCalls)
	var firstFilesCall protocol.ListWorktreeFilesParams
	if filesCallCount > 0 {
		firstFilesCall = srv.filesCalls[0]
	}
	srv.mu.Unlock()
	if filesCallCount == 0 {
		t.Fatal("expected worktree.files RPC to be called in zero-session draft mode")
	}
	if firstFilesCall.ProjectID == "" {
		t.Fatalf("expected non-empty ProjectID in draft mode worktree.files call: %+v", firstFilesCall)
	}

	// Tab keeps single-item autocomplete open; Enter accepts -> inserts @internal/daemon/router.go into draft.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !app.IsComposerAutocompleteOpen() {
		t.Fatal("expected Tab to keep autocomplete open in draft mode")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after Enter acceptance in draft mode")
	}
	if got := app.ComposerDraft(); got != "Review @internal/daemon/router.go " {
		t.Fatalf("expected draft %q, got %q", "Review @internal/daemon/router.go ", got)
	}

	// Submit first prompt -> auto-creates session AND forwards ContextAttachments to initial StartTurn!
	tt.Key(0, ui.KeyEnter)
	waitForCondition(t, tt, 4*time.Second, func() bool {
		srv.mu.Lock()
		turns := len(srv.startTurnCalls)
		srv.mu.Unlock()
		return app.ActiveThreadID() != "" && turns == 1
	}, "draft prompt created session and dispatched first turn")

	srv.mu.Lock()
	gotTurn := srv.startTurnCalls[0]
	srv.mu.Unlock()
	if len(gotTurn.Attachments) != 1 || gotTurn.Attachments[0].Kind != "file" || gotTurn.Attachments[0].Path != "internal/daemon/router.go" {
		t.Fatalf("expected initial StartTurn to receive @file attachment internal/daemon/router.go, got %+v", gotTurn.Attachments)
	}
}

func TestDraftWorktreePreservedOnEarlyReturnAndRestoredOnCreateSessionError(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repoDir := makeTempGitRepo(t, "wt-rollback-repo")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoDir, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("open project: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1 && app.ActiveThreadID() == ""
	}, "zero-session draft project opened")

	projID := app.SelectedProjectID()
	if projID == "" {
		t.Fatal("expected non-empty SelectedProjectID")
	}

	// Seed an existing secondary worktree (wt-feat-auth) and an untracked Git branch (feat/rollback-branch).
	srv.mu.Lock()
	srv.worktrees[projID] = append(srv.worktrees[projID], protocol.WorktreeInfo{
		ID:         "wt-feat-auth",
		ProjectID:  projID,
		Name:       "wt-feat-auth",
		Path:       filepath.Join(repoDir, ".wt-feat-auth"),
		Branch:     "feat/auth",
		BaseBranch: "main",
		IsMain:     false,
	})
	srv.branches[projID] = []protocol.BranchRef{
		{Name: "main", Current: true, IsDefault: true, WorktreeID: "wt-1-main"},
		{Name: "feat/auth", WorktreeID: "wt-feat-auth"},
		{Name: "feat/rollback-branch"},
	}
	srv.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = pool.ListWorktrees(ctx, srv.hostID, projID)
	_, _ = pool.ListBranches(ctx, srv.hostID, projID)
	app.SyncFromPool()
	tt.Frame()

	// 1. Select existing non-default worktree (wt-feat-auth) in draft mode, then trigger synchronous early-return
	//    via disconnected host (both "+ New thread" direct createNewThread and draft Enter submit).
	if err := tt.Click("wt-rollback-repo › main"); err != nil {
		t.Fatalf("open Where popover: %v", err)
	}
	if err := tt.Click("feat/auth"); err != nil {
		t.Fatalf("select existing worktree feat/auth: %v", err)
	}
	if app.DraftWorktreeID() != "wt-feat-auth" || app.DraftCreateWorktree() || app.DraftWorktreeBranch() != "" {
		t.Fatalf("expected DraftWorktreeID=wt-feat-auth, got id=%q branch=%q create=%v",
			app.DraftWorktreeID(), app.DraftWorktreeBranch(), app.DraftCreateWorktree())
	}
	if !tt.HasText("wt-rollback-repo › feat/auth") {
		t.Fatalf("expected Where chip to show selected worktree feat/auth; texts=%v", tt.Texts())
	}

	if err := pool.DisconnectHost(srv.hostID); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	app.SyncFromPool()
	tt.Frame()

	// Direct createNewThread early-return while disconnected must NOT clear DraftWorktreeID!
	if err := app.Vim().Registry().Execute(vim.ActionNewThread, nil); err != nil {
		t.Fatalf("execute ActionNewThread while disconnected: %v", err)
	}
	tt.Frame()
	if app.DraftWorktreeID() != "wt-feat-auth" || app.DraftCreateWorktree() {
		t.Fatalf("synchronous early return in createNewThread wiped draft worktree: id=%q create=%v",
			app.DraftWorktreeID(), app.DraftCreateWorktree())
	}

	// Reconnect host and verify async CreateSession failure rolls back DraftWorktreeID + draft text!
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	app.SyncFromPool()
	tt.Frame()

	srv.mu.Lock()
	srv.createSessionErr = protocol.NewRPCError(
		protocol.CodeHarnessUnavailable,
		protocol.ErrHarnessUnavailable,
		"codex temporarily unavailable",
		map[string]any{"harness": "codex"},
	)
	srv.mu.Unlock()

	tt.Type("i")
	tt.Type("Verify worktree rollback")
	tt.Key(0, ui.KeyEnter)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.ComposerDraft() == "Verify worktree rollback" &&
			app.DraftWorktreeID() == "wt-feat-auth" &&
			!app.DraftCreateWorktree()
	}, "async CreateSession failure restores draft text and DraftWorktreeID=wt-feat-auth")
	if !tt.HasText("wt-rollback-repo › feat/auth") {
		t.Fatalf("expected Where chip restored to feat/auth after CreateSession failure; texts=%v", tt.Texts())
	}

	// 2. Also verify createWorktree + named branch ("feat/rollback-branch") rolls back on async CreateSession failure
	//    and succeeds cleanly on subsequent retry!
	if err := tt.Click("wt-rollback-repo › feat/auth"); err != nil {
		t.Fatalf("re-open Where popover: %v", err)
	}
	// S4: un-checked-out branches appear only when searching, under "Create from branch".
	tt.Type("rollback")
	if err := tt.Click("feat/rollback-branch"); err != nil {
		t.Fatalf("select untracked branch feat/rollback-branch: %v", err)
	}
	if !app.DraftCreateWorktree() || app.DraftWorktreeBranch() != "feat/rollback-branch" || app.DraftWorktreeID() != "" {
		t.Fatalf("expected DraftCreateWorktree=true branch=feat/rollback-branch, got id=%q branch=%q create=%v",
			app.DraftWorktreeID(), app.DraftWorktreeBranch(), app.DraftCreateWorktree())
	}

	clickByRole(t, tt, ui.RoleButton, "Send")
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		calls := len(srv.createCalls)
		srv.mu.Unlock()
		return calls >= 2 &&
			app.ComposerDraft() == "Verify worktree rollback" &&
			app.DraftCreateWorktree() &&
			app.DraftWorktreeBranch() == "feat/rollback-branch" &&
			app.DraftWorktreeID() == ""
	}, "async CreateSession failure restores DraftCreateWorktree=true and DraftWorktreeBranch")

	// Clear error and retry -> CreateSession receives preserved CreateWorktree=true + WorktreeBranch="feat/rollback-branch"!
	srv.mu.Lock()
	srv.createSessionErr = nil
	srv.mu.Unlock()

	clickByRole(t, tt, ui.RoleButton, "Send")
	waitForCondition(t, tt, 4*time.Second, func() bool {
		return app.ActiveThreadID() != "" && tt.HasText("ACK: Verify worktree rollback")
	}, "retry after rollback creates session and completes turn")

	srv.mu.Lock()
	lastCreate := srv.createCalls[len(srv.createCalls)-1]
	srv.mu.Unlock()
	if !lastCreate.CreateWorktree || lastCreate.WorktreeBranch != "feat/rollback-branch" {
		t.Fatalf("expected retried CreateSession to use rolled-back CreateWorktree=true WorktreeBranch=feat/rollback-branch, got %+v", lastCreate)
	}
}

func TestComposerStartingStateVisibleWithoutHoverBilingual(t *testing.T) {
	for _, tc := range []struct {
		locale         string
		openProjBtn    string
		wantStarting   string
		wantLiveStatus string
		idleHint       string
	}{
		{
			locale:         "en-US",
			openProjBtn:    "Browse Local Folder…",
			wantStarting:   "Starting codex session…",
			wantLiveStatus: "Starting session",
			idleHint:       "Enter to send · Shift+Enter for newline",
		},
		{
			locale:         "zh-CN",
			openProjBtn:    "浏览本地文件夹…",
			wantStarting:   "正在启动 codex 会话…",
			wantLiveStatus: "正在启动会话",
			idleHint:       "Enter 发送 · Shift+Enter 换行",
		},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			gate := make(chan struct{})
			srv := newDraftFlowMockServer()
			srv.createSessionGate = gate
			pool := connectDraftFlowPool(t, srv)
			repo := makeTempGitRepo(t, "starting-vis-repo")

			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: tc.locale,
				Pool:          pool,
				DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
					return repo, nil
				},
			})
			defer func() {
				select {
				case <-gate:
				default:
					close(gate)
				}
				app.Close()
			}()

			// Use narrow 920x580 viewport so we verify starting status stays visible
			// even when the idle Enter hint would be hidden on narrow screens.
			tt := ui.NewTester(app.View, 920, 580)
			if err := tt.Click(tc.openProjBtn); err != nil {
				t.Fatalf("[%s] open project: %v", tc.locale, err)
			}
			waitForCondition(t, tt, 3*time.Second, func() bool {
				return !app.IsProjectModalOpen() && app.ProjectCount() == 1
			}, "project opened")

			tt.Type("i")
			tt.Type("Check starting indicator")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()

			// While CreateSession is blocked:
			// 1. Composer send button is a disabled 28x28 circular mascot button with starting tooltip/label.
			// 2. NO duplicate composer-starting-status pill is rendered inside the composer action row.
			// 3. Timeline bottom live status bar displays "Starting session" / "正在启动会话" without requiring hover.
			startBtn, ok := tt.AccessByRole(ui.RoleButton, tc.wantStarting)
			if !ok || !startBtn.Disabled {
				t.Fatalf("[%s] expected disabled circular starting button %q; ok=%v acc=%+v", tc.locale, tc.wantStarting, ok, startBtn)
			}
			if startBtn.Bounds.W < 27 || startBtn.Bounds.W > 29 || startBtn.Bounds.H < 27 || startBtn.Bounds.H > 29 {
				t.Fatalf("[%s] expected 28x28 circular starting button, got %+v", tc.locale, startBtn.Bounds)
			}
			for _, acc := range tt.AccessAll() {
				if acc.Role == ui.RoleStatus && acc.Name == tc.wantStarting && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
					if acc.Bounds.Y >= startBtn.Bounds.Y-4 && acc.Bounds.Y <= startBtn.Bounds.Y+startBtn.Bounds.H {
						t.Fatalf("[%s] composer-starting-status pill must be removed from composer row; found %+v aligned with startBtn=%+v",
							tc.locale, acc, startBtn.Bounds)
					}
				}
			}
			liveAcc, ok := tt.AccessByRole(ui.RoleStatus, tc.wantLiveStatus)
			if !ok || liveAcc.Bounds.W <= 0 || liveAcc.Bounds.H <= 0 {
				t.Fatalf("[%s] expected visible timeline bottom live status RoleStatus %q while starting; texts=%v access=%+v",
					tc.locale, tc.wantLiveStatus, tt.Texts(), tt.AccessAll())
			}
			if tt.HasText(tc.idleHint) {
				t.Fatalf("[%s] idle enter hint must be suppressed while starting", tc.locale)
			}

			// Release gate -> session finishes starting and starting status clears.
			close(gate)
			waitForCondition(t, tt, 4*time.Second, func() bool {
				return app.ActiveThreadID() != "" && tt.HasText("ACK: Check starting indicator")
			}, "session finished starting and replied")
		})
	}
}

func TestDraftReadyHintHorizontalLayoutNotCollapsed(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repo1 := makeTempGitRepo(t, "skein")
	repo2 := makeTempGitRepo(t, "IHR")
	pickIdx := 0
	repos := []string{repo1, repo2}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			p := repos[min(pickIdx, len(repos)-1)]
			pickIdx++
			return p, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	if err := tt.Click("浏览本地文件夹…"); err != nil {
		t.Fatalf("open project 1: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1
	}, "project 1 opened")
	tt.Frame()

	// Now open a 2nd project (IHR) while skein is already open in draft mode.
	if err := tt.Click("打开项目"); err != nil {
		t.Fatalf("open project modal: %v", err)
	}
	tt.Frame()
	if err := tt.Click("浏览本地文件夹…"); err != nil {
		t.Fatalf("open project 2: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 2
	}, "project 2 opened")
	tt.Frame()

	checkHint := func(step, substr string) {
		t.Helper()
		var logBounds, hintBounds ui.Rect
		var hasLog, hasHint bool
		for _, acc := range tt.AccessAll() {
			if acc.Role == ui.RoleLog {
				logBounds = acc.Bounds
				hasLog = true
			}
			if strings.Contains(acc.Name, substr) {
				hintBounds = acc.Bounds
				hasHint = true
			}
		}
		t.Logf("[%s] RoleLog found=%v bounds=%+v; draftHint(%q) found=%v bounds=%+v", step, hasLog, logBounds, substr, hasHint, hintBounds)
		if !hasLog || logBounds.W < 400 {
			t.Fatalf("[%s] expected RoleLog (messages-timeline) width >= 400, found=%v bounds=%+v", step, hasLog, logBounds)
		}
		if !hasHint {
			t.Fatalf("[%s] expected draftHint %q in accessibility tree; texts=%v", step, substr, tt.Texts())
		}
		if hintBounds.W < 240 {
			t.Fatalf("[%s] draftHint collapsed vertically! log=%+v hint=%+v", step, logBounds, hintBounds)
		}
		if hintBounds.H > 120 {
			t.Fatalf("[%s] draftHint wrapped into tall vertical strip! log=%+v hint=%+v", step, logBounds, hintBounds)
		}
		if hintBounds.X < logBounds.X+20 {
			t.Fatalf("[%s] draftHint jammed against left seam of messages-timeline! log=%+v hint=%+v", step, logBounds, hintBounds)
		}
		logCenterX := logBounds.X + logBounds.W/2
		hintCenterX := hintBounds.X + hintBounds.W/2
		if diff := hintCenterX - logCenterX; diff < -24 || diff > 24 {
			t.Fatalf("[%s] draftHint not horizontally centered inside messages-timeline! logCenterX=%.1f hintCenterX=%.1f log=%+v hint=%+v",
				step, logCenterX, hintCenterX, logBounds, hintBounds)
		}
	}

	checkHint("after-open-2nd-project", "已在 IHR")

	// Also simulate switching projects in sidebar and switching window widths.
	tt.Resize(1080, 720)
	tt.Frame()
	checkHint("after-resize-1080", "已在 IHR")

	// Switch back to skein and back to IHR.
	if err := tt.Click("skein"); err != nil {
		t.Logf("click skein err: %v", err)
	}
	tt.Frame()
	if err := tt.Click("IHR"); err != nil {
		t.Logf("click IHR err: %v", err)
	}
	tt.Frame()
	checkHint("after-switch-back-IHR", "已在 IHR")

	// Trigger a pure timeline/vim revision while listEl stays empty and window size is unchanged:
	// ui.Dynamic inside messages-timeline-empty recreates the Text node!
	tt.Type("i")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	checkHint("after-vim-mode-roundtrip", "已在 IHR")

	// Now switch harness to opencode (exact state shown in screenshot: IHR/main/opencode),
	// where RoleLog size does NOT change while ui.Dynamic recreates the Text node!
	if err := tt.Click("GPT-5.3 Codex"); err != nil {
		t.Fatalf("open model picker: %v", err)
	}
	tt.Frame()
	if err := tt.Click("OpenCode"); err != nil {
		t.Fatalf("pick OpenCode harness: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Claude Sonnet 4.5"); err != nil {
		t.Fatalf("pick opencode model: %v", err)
	}
	tt.Frame()
	checkHint("after-switch-harness-opencode", "已在 IHR")

	// Now trigger a background pool refresh (like refreshOpenedProjectAsync / ListBranches) while
	// RoleLog's outer box does NOT change size at all: ui.Dynamic recreates the Text node!
	app.SyncFromPool()
	tt.Frame()
	checkHint("after-pool-sync-same-size", "已在 IHR")

	// Also verify narrow 920x580 viewport after SyncFromPool() wraps cleanly and stays centered.
	tt.Resize(920, 580)
	tt.Frame()
	app.SyncFromPool()
	tt.Frame()
	checkHint("after-narrow-920x580-pool-sync", "已在 IHR")
}

func TestOpenProjectClosesModalImmediatelyWithoutBlockingOnSlowRefresh(t *testing.T) {
	srv := newDraftFlowMockServer()
	repoExisting := makeTempGitRepo(t, "existing-heavy-repo")
	repoFast := makeTempGitRepo(t, "fast-open-repo")

	// Pre-seed an existing heavy project with a worktree so we also prove opening a 2nd
	// project never re-scans unrelated projects or waits for their diffs/worktrees/sessions.
	srv.mu.Lock()
	srv.projects = append(srv.projects, protocol.Project{
		ID:            "proj-existing",
		HostID:        srv.hostID,
		Name:          "existing-heavy-repo",
		RootPath:      repoExisting,
		DefaultBranch: "main",
		CreatedAt:     time.Now().UTC(),
	})
	srv.worktrees["proj-existing"] = []protocol.WorktreeInfo{
		{
			ID:        "wt-existing-main",
			ProjectID: "proj-existing",
			Name:      "main",
			Path:      repoExisting,
			Branch:    "main",
			IsMain:    true,
		},
	}
	srv.mu.Unlock()

	pool := connectDraftFlowPool(t, srv)
	initCtx, initCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer initCancel()
	if err := pool.HydrateHostWorkspace(initCtx, srv.hostID); err != nil {
		t.Fatalf("initial HydrateHostWorkspace: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoFast, nil
		},
	})

	slowGate := make(chan struct{})
	var closeGateOnce sync.Once
	releaseGate := func() {
		closeGateOnce.Do(func() { close(slowGate) })
	}
	defer func() {
		releaseGate()
		app.Close()
	}()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()
	if app.ProjectCount() != 1 {
		t.Fatalf("expected 1 pre-existing project, got %d", app.ProjectCount())
	}

	// Block worktree.list, worktree.diff, and session.list behind slowGate and clear prior counters.
	srv.mu.Lock()
	srv.worktreeListCalls = nil
	srv.worktreeDiffCalls = nil
	srv.sessionListCalls = nil
	srv.worktreeListGate = slowGate
	srv.worktreeDiffGate = slowGate
	srv.sessionListGate = slowGate
	srv.mu.Unlock()

	if err := tt.Click("Open project"); err != nil {
		t.Fatalf("open project modal: %v", err)
	}
	tt.Frame()
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project modal open")
	}

	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder: %v", err)
	}

	// Modal MUST close and select fast-open-repo immediately after project.open returns,
	// while worktree.list / worktree.diff / session.list are STILL blocked on slowGate!
	waitForCondition(t, tt, 1500*time.Millisecond, func() bool {
		return !app.IsProjectModalOpen() &&
			app.ProjectCount() == 2 &&
			tt.HasText("fast-open-repo /")
	}, "OpenProject modal closes immediately without blocking on slow background refresh")

	openedProjID := app.SelectedProjectID()
	if openedProjID == "" || openedProjID == "proj-existing" {
		t.Fatalf("expected newly opened project selected, got %q", openedProjID)
	}

	// Now release slowGate and confirm background refresh hydrates ONLY the newly opened project.
	releaseGate()
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.worktreeListCalls) >= 1 &&
			len(srv.worktreeDiffCalls) >= 1 &&
			len(srv.sessionListCalls) >= 1
	}, "background refreshOpenedProjectAsync completes after slowGate released")

	srv.mu.Lock()
	wtCalls := append([]string(nil), srv.worktreeListCalls...)
	diffCalls := append([]string(nil), srv.worktreeDiffCalls...)
	sessCalls := append([]string(nil), srv.sessionListCalls...)
	srv.mu.Unlock()

	for _, pid := range wtCalls {
		if pid != openedProjID {
			t.Fatalf("worktree.list re-scanned unrelated project %q (want only %q); calls=%v", pid, openedProjID, wtCalls)
		}
	}
	for _, pid := range sessCalls {
		if pid != openedProjID {
			t.Fatalf("session.list re-scanned unrelated project %q (want only %q); calls=%v", pid, openedProjID, sessCalls)
		}
	}
	for _, wtID := range diffCalls {
		if wtID == "wt-existing-main" {
			t.Fatalf("worktree.diff re-scanned unrelated existing worktree %q; calls=%v", wtID, diffCalls)
		}
	}
}

func TestDraftSendAndOptimisticUserBubbleNormalChatLayout(t *testing.T) {
	absf := func(v float32) float32 {
		if v < 0 {
			return -v
		}
		return v
	}
	assertRectClose := func(t *testing.T, label string, got, want ui.Rect, tol float32) {
		t.Helper()
		if absf(got.X-want.X) > tol || absf(got.Y-want.Y) > tol || absf(got.W-want.W) > tol || absf(got.H-want.H) > tol {
			t.Fatalf("%s bounds shifted beyond %.1fpx: got=%+v want=%+v", label, tol, got, want)
		}
	}
	findLogBounds := func(t *testing.T, tt *ui.Tester) ui.Rect {
		t.Helper()
		for _, acc := range tt.AccessAll() {
			if acc.Role == ui.RoleLog && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
				return acc.Bounds
			}
		}
		t.Fatalf("expected visible RoleLog (messages-timeline); all=%+v", tt.AccessAll())
		return ui.Rect{}
	}
	findTextBoundsInLog := func(t *testing.T, tt *ui.Tester, logBounds ui.Rect, exact string) ui.Rect {
		t.Helper()
		for _, acc := range tt.AccessAll() {
			if acc.Role == ui.RoleText && acc.Name == exact && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
				if acc.Bounds.X >= logBounds.X && acc.Bounds.X+acc.Bounds.W <= logBounds.X+logBounds.W &&
					acc.Bounds.Y >= logBounds.Y && acc.Bounds.Y+acc.Bounds.H <= logBounds.Y+logBounds.H {
					return acc.Bounds
				}
			}
		}
		t.Fatalf("expected visible RoleText %q inside RoleLog %+v; texts=%v", exact, logBounds, tt.Texts())
		return ui.Rect{}
	}

	t.Run("draft-to-optimistic-to-delivered-geometry", func(t *testing.T) {
		createGate := make(chan struct{})
		turnGate := make(chan struct{})
		var closeCreate, closeTurn sync.Once
		srv := newDraftFlowMockServer()
		srv.createSessionGate = createGate
		srv.startTurnGate = turnGate
		pool := connectDraftFlowPool(t, srv)
		repo := makeTempGitRepo(t, "bubble-layout-repo")

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			Pool:          pool,
			DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
				return repo, nil
			},
		})
		defer func() {
			closeCreate.Do(func() { close(createGate) })
			closeTurn.Do(func() { close(turnGate) })
			app.Close()
		}()

		tt := ui.NewTester(app.View, 1380, 860)
		if err := tt.Click("Browse Local Folder…"); err != nil {
			t.Fatalf("open project: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !app.IsProjectModalOpen() && app.ProjectCount() == 1 && app.ActiveThreadID() == ""
		}, "project opened in draft mode")

		const prompt = "Hello chat"
		tt.Type("i")
		tt.Type(prompt)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()

		// Stage 1: CreateSession is blocked. Bubble must render at the normal top-right chat position,
		// NOT vertically centered in the viewport, with compact width and subtle loader to its left.
		logBounds := findLogBounds(t, tt)
		draftTextBounds := findTextBoundsInLog(t, tt, logBounds, prompt)
		if draftTextBounds.Y >= logBounds.Y+80 {
			t.Fatalf("draft user bubble must sit near top of RoleLog (not centered!): log=%+v text=%+v", logBounds, draftTextBounds)
		}
		logMidY := logBounds.Y + logBounds.H/2
		if absf(draftTextBounds.Y-logMidY) < 120 {
			t.Fatalf("draft user bubble appears vertically centered: logMidY=%.1f log=%+v text=%+v", logMidY, logBounds, draftTextBounds)
		}
		if draftTextBounds.X <= logBounds.X+logBounds.W/2 {
			t.Fatalf("draft user bubble must be right-aligned in RoleLog: log=%+v text=%+v", logBounds, draftTextBounds)
		}
		if draftTextBounds.W >= 220 {
			t.Fatalf("short draft user bubble stretched unexpectedly wide: text=%+v", draftTextBounds)
		}
		dotsAcc, ok := tt.AccessByRole(ui.RoleStatus, "Sending…")
		if !ok {
			t.Fatalf("expected RoleStatus 'Sending…' loader next to draft user bubble; all=%+v", tt.AccessAll())
		}
		if dotsAcc.Bounds.X+dotsAcc.Bounds.W > draftTextBounds.X {
			t.Fatalf("expected 'Sending…' loader to the LEFT of user bubble: dots=%+v text=%+v", dotsAcc.Bounds, draftTextBounds)
		}
		if absf((dotsAcc.Bounds.Y+dotsAcc.Bounds.H/2)-(draftTextBounds.Y+draftTextBounds.H/2)) > 10 {
			t.Fatalf("expected 'Sending…' loader vertically aligned with user bubble: dots=%+v text=%+v", dotsAcc.Bounds, draftTextBounds)
		}
		for _, acc := range tt.AccessAll() {
			if acc.Role == ui.RoleStatus && acc.Name == "Starting codex session…" &&
				acc.Bounds.Y >= logBounds.Y && acc.Bounds.Y+acc.Bounds.H <= logBounds.Y+logBounds.H {
				t.Fatalf("expected no centered 'Starting codex session…' pill inside RoleLog once prompt is sent: log=%+v pill=%+v", logBounds, acc.Bounds)
			}
		}

		// Stage 2: CreateSession completes, StartTurn is blocked (optimistic IsOptimistic=true, DeliveryFailed=false).
		closeCreate.Do(func() { close(createGate) })
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			calls := len(srv.startTurnCalls)
			srv.mu.Unlock()
			return app.ActiveThreadID() != "" && calls == 1
		}, "session created and optimistic turn in flight")
		tt.Frame()

		optTextBounds := findTextBoundsInLog(t, tt, findLogBounds(t, tt), prompt)
		assertRectClose(t, "optimistic-vs-draft", optTextBounds, draftTextBounds, 2)
		optDots, ok := tt.AccessByRole(ui.RoleStatus, "Sending…")
		if !ok {
			t.Fatalf("expected RoleStatus 'Sending…' loader during optimistic send; all=%+v", tt.AccessAll())
		}
		if optDots.Bounds.X+optDots.Bounds.W > optTextBounds.X {
			t.Fatalf("expected optimistic 'Sending…' loader to the LEFT of user bubble: dots=%+v text=%+v", optDots.Bounds, optTextBounds)
		}

		// Stage 3: StartTurn completes and reconciles to normal delivered user bubble (IsOptimistic=false).
		closeTurn.Do(func() { close(turnGate) })
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return tt.HasText("ACK: " + prompt)
		}, "turn confirmed and assistant replied")
		tt.Frame()

		if _, stillSending := tt.AccessByRole(ui.RoleStatus, "Sending…"); stillSending {
			t.Fatalf("expected 'Sending…' loader removed once delivered")
		}
		deliveredTextBounds := findTextBoundsInLog(t, tt, findLogBounds(t, tt), prompt)
		assertRectClose(t, "delivered-vs-draft", deliveredTextBounds, draftTextBounds, 2)
		assertRectClose(t, "delivered-vs-optimistic", deliveredTextBounds, optTextBounds, 2)
	})

	t.Run("draft-attachments-preserved-across-phases", func(t *testing.T) {
		createGate := make(chan struct{})
		turnGate := make(chan struct{})
		var closeCreate, closeTurn sync.Once
		srv := newDraftFlowMockServer()
		srv.createSessionGate = createGate
		srv.startTurnGate = turnGate
		pool := connectDraftFlowPool(t, srv)
		repo := makeTempGitRepo(t, "bubble-att-repo")

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			Pool:          pool,
			DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
				return repo, nil
			},
		})
		defer func() {
			closeCreate.Do(func() { close(createGate) })
			closeTurn.Do(func() { close(turnGate) })
			app.Close()
		}()

		tt := ui.NewTester(app.View, 1380, 860)
		if err := tt.Click("Browse Local Folder…"); err != nil {
			t.Fatalf("open project: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !app.IsProjectModalOpen() && app.ProjectCount() == 1 && app.ActiveThreadID() == ""
		}, "project opened in draft mode")

		tt.Type("i")
		tt.Type("Check @README.md")
		waitForCondition(t, tt, 2*time.Second, func() bool {
			return app.IsComposerAutocompleteOpen() && app.ComposerAutocompleteCount() >= 1
		}, "file autocomplete loaded README.md")
		tt.Key(0, ui.KeyEnter) // accept @README.md completion
		tt.Key(0, ui.KeyEnter) // submit draft prompt
		tt.Frame()

		const prompt = "Check @README.md"
		draftLog := findLogBounds(t, tt)
		draftChip := findTextBoundsInLog(t, tt, draftLog, "@README.md")
		draftText := findTextBoundsInLog(t, tt, draftLog, prompt)

		closeCreate.Do(func() { close(createGate) })
		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			calls := len(srv.startTurnCalls)
			srv.mu.Unlock()
			return app.ActiveThreadID() != "" && calls == 1
		}, "optimistic turn with attachment in flight")
		tt.Frame()

		optLog := findLogBounds(t, tt)
		optChip := findTextBoundsInLog(t, tt, optLog, "@README.md")
		optText := findTextBoundsInLog(t, tt, optLog, prompt)
		assertRectClose(t, "optimistic-chip-vs-draft", optChip, draftChip, 2)
		assertRectClose(t, "optimistic-text-vs-draft", optText, draftText, 2)

		closeTurn.Do(func() { close(turnGate) })
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return tt.HasText("ACK: " + prompt)
		}, "turn with attachment confirmed")
		tt.Frame()

		delivLog := findLogBounds(t, tt)
		delivChip := findTextBoundsInLog(t, tt, delivLog, "@README.md")
		delivText := findTextBoundsInLog(t, tt, delivLog, prompt)
		assertRectClose(t, "delivered-chip-vs-draft", delivChip, draftChip, 2)
		assertRectClose(t, "delivered-text-vs-draft", delivText, draftText, 2)
	})

	t.Run("failed-optimistic-keeps-normal-bubble-geometry-with-actions-below", func(t *testing.T) {
		srv := newDraftFlowMockServer()
		pool := connectDraftFlowPool(t, srv)
		repo := makeTempGitRepo(t, "bubble-fail-repo")

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			Pool:          pool,
			DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
				return repo, nil
			},
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		if err := tt.Click("Browse Local Folder…"); err != nil {
			t.Fatalf("open project: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return !app.IsProjectModalOpen() && app.ProjectCount() == 1
		}, "project opened")

		// Establish active thread via Turn 1.
		tt.Type("i")
		tt.Type("Seed turn")
		tt.Key(0, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return app.ActiveThreadID() != "" && tt.HasText("ACK: Seed turn")
		}, "seed turn delivered")

		// Turn 2: hold turn.start behind a gate, then fail it to inspect loading -> failed -> retried delivered geometry.
		turnGate := make(chan struct{})
		var closeTurn sync.Once
		defer closeTurn.Do(func() { close(turnGate) })
		srv.mu.Lock()
		srv.startTurnGate = turnGate
		srv.startTurnErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "simulated drop", nil)
		srv.mu.Unlock()

		const prompt = "Short fail check"
		tt.Type("i")
		tt.Type(prompt)
		tt.Key(0, ui.KeyEnter)
		waitForCondition(t, tt, 2*time.Second, func() bool {
			return tt.HasText(prompt)
		}, "optimistic bubble visible")
		tt.Frame()

		logBounds := findLogBounds(t, tt)
		loadingBounds := findTextBoundsInLog(t, tt, logBounds, prompt)
		if loadingBounds.W >= 240 {
			t.Fatalf("loading optimistic short bubble stretched too wide: %+v", loadingBounds)
		}
		if dotsAcc, ok := tt.AccessByRole(ui.RoleStatus, "Sending…"); !ok || dotsAcc.Bounds.X+dotsAcc.Bounds.W > loadingBounds.X {
			t.Fatalf("expected 'Sending…' loader to the LEFT of loading bubble; ok=%v dots=%+v text=%+v", ok, dotsAcc.Bounds, loadingBounds)
		}

		// Release gate with error -> transitions to DeliveryFailed=true.
		closeTurn.Do(func() { close(turnGate) })
		waitForCondition(t, tt, 3*time.Second, func() bool {
			_, ok := tt.AccessByRole(ui.RoleButton, "! Not delivered · Click to Retry")
			return ok
		}, "delivery failed recovery buttons shown")
		tt.Frame()

		failedBounds := findTextBoundsInLog(t, tt, findLogBounds(t, tt), prompt)
		assertRectClose(t, "failed-vs-loading", failedBounds, loadingBounds, 2)
		retryBtn, ok := tt.AccessByRole(ui.RoleButton, "! Not delivered · Click to Retry")
		if !ok {
			t.Fatal("missing retry button")
		}
		dismissBtn, ok := tt.AccessByRole(ui.RoleButton, "Dismiss")
		if !ok {
			t.Fatal("missing dismiss button")
		}
		if retryBtn.Bounds.Y < failedBounds.Y+failedBounds.H {
			t.Fatalf("expected Retry button BELOW user bubble, got retry=%+v text=%+v", retryBtn.Bounds, failedBounds)
		}
		if dismissBtn.Bounds.Y < failedBounds.Y+failedBounds.H {
			t.Fatalf("expected Dismiss button BELOW user bubble, got dismiss=%+v text=%+v", dismissBtn.Bounds, failedBounds)
		}
		if retryBtn.Bounds.X <= logBounds.X+logBounds.W/2 {
			t.Fatalf("expected failed action row right-aligned: log=%+v retry=%+v", logBounds, retryBtn.Bounds)
		}

		// Clear error, click Retry, verify delivered bubble keeps identical geometry!
		srv.mu.Lock()
		srv.startTurnGate = nil
		srv.startTurnErr = nil
		srv.mu.Unlock()
		if err := tt.Click("! Not delivered · Click to Retry"); err != nil {
			t.Fatalf("click retry: %v", err)
		}
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return tt.HasText("ACK: " + prompt)
		}, "retried turn delivered")
		tt.Frame()

		deliveredBounds := findTextBoundsInLog(t, tt, findLogBounds(t, tt), prompt)
		assertRectClose(t, "delivered-vs-loading", deliveredBounds, loadingBounds, 2)
		assertRectClose(t, "delivered-vs-failed", deliveredBounds, failedBounds, 2)
	})
}

func TestLocalAutoConnectFailureShowsDiagnosticAndReconnectAction(t *testing.T) {
	homeDir := t.TempDir()
	missingBin := filepath.Join(homeDir, "definitely-missing-skeind.exe")

	pool := client.NewPool(client.PoolOptions{
		HomeDir:        homeDir,
		AutoSpawnLocal: true,
		LocalSpawnCmd:  []string{missingBin},
	})
	defer pool.Close()

	app := gui.New(gui.Options{
		Headless:         true,
		InitialLocale:    "en-US",
		Pool:             pool,
		HomeDir:          homeDir,
		AutoConnectLocal: true,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1280, 820)

	waitForCondition(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Local host is not connected.") && tt.HasText("definitely-missing-skeind.exe")
	}, "open project modal surfaces local daemon error diagnostic")

	if _, ok := tt.AccessByRole(ui.RoleButton, "↻ Reconnect"); !ok {
		t.Fatalf("expected reconnect action button inside open project modal when local daemon fails to connect")
	}
}

func TestCreateSessionRespectsUserNavigationWhileInFlight(t *testing.T) {
	srv := newDraftFlowMockServer()
	pool := connectDraftFlowPool(t, srv)
	repoDir := makeTempGitRepo(t, "nav-guard-repo")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoDir, nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	if err := tt.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("open project: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsProjectModalOpen() && app.ProjectCount() == 1 && app.ActiveThreadID() == ""
	}, "zero-session draft project ready")

	// Seed an initial session so the user has another thread to navigate to.
	tt.Type("i")
	tt.Type("Initial session")
	tt.Key(0, ui.KeyEnter)
	waitForCondition(t, tt, 4*time.Second, func() bool {
		return app.ActiveThreadID() != "" && len(app.FlatThreadIDs()) == 1
	}, "first session created and active")
	firstSessID := app.ActiveThreadID()

	// 1. Block the second CreateSession behind createSessionGate, click New thread
	//    (which immediately leaves firstSessID into the draft starting stage),
	//    then immediately navigate to Settings while CreateSession is in flight.
	//    When CreateSession completes, desktop must NOT hijack focus away from Settings
	//    or switch ActiveThreadID onto the newly created session.
	createGate := make(chan struct{})
	srv.mu.Lock()
	srv.createSessionGate = createGate
	srv.mu.Unlock()

	newThreadBtn := requireAccess(t, tt, ui.RoleButton, "New thread")
	tt.ClickAt(ui.Point{X: newThreadBtn.Bounds.X + newThreadBtn.Bounds.W/2, Y: newThreadBtn.Bounds.Y + newThreadBtn.Bounds.H/2})
	tt.Frame()
	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatal("expected global New thread button to open project selector popover")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := app.ActiveThreadID(); got != "" {
		t.Fatalf("expected New thread to immediately leave %q into draft starting stage, got %q", firstSessID, got)
	}

	settingsBtn := requireAccess(t, tt, ui.RoleButton, "Settings")
	tt.ClickAt(ui.Point{X: settingsBtn.Bounds.X + settingsBtn.Bounds.W/2, Y: settingsBtn.Bounds.Y + settingsBtn.Bounds.H/2})
	tt.Frame()
	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings open after user navigated away during in-flight CreateSession")
	}

	close(createGate)
	waitForCondition(t, tt, 4*time.Second, func() bool {
		return len(app.FlatThreadIDs()) == 2
	}, "second session created in background")
	tt.Frame()

	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings to remain open after background CreateSession completed")
	}
	if got := app.ActiveThreadID(); got != "" {
		t.Fatalf("expected ActiveThreadID to remain empty (not hijacked to newly created session) while Settings is open, got %q", got)
	}

	// Close Settings, then test switching to another thread while a third CreateSession is in flight.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsSettingsOpen() {
		t.Fatal("expected Settings closed on Escape")
	}

	var secondSessID string
	for _, id := range app.FlatThreadIDs() {
		if id != firstSessID {
			secondSessID = id
			break
		}
	}
	if secondSessID == "" {
		t.Fatalf("expected second session in FlatThreadIDs, got %v", app.FlatThreadIDs())
	}

	createGate2 := make(chan struct{})
	srv.mu.Lock()
	srv.createSessionGate = createGate2
	srv.mu.Unlock()

	newThreadBtn2 := requireAccess(t, tt, ui.RoleButton, "New thread")
	tt.ClickAt(ui.Point{X: newThreadBtn2.Bounds.X + newThreadBtn2.Bounds.W/2, Y: newThreadBtn2.Bounds.Y + newThreadBtn2.Bounds.H/2})
	tt.Frame()
	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatal("expected global New thread button to open project selector popover (second time)")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if !app.JumpToThread(srv.hostID, secondSessID) {
		t.Fatalf("expected JumpToThread(%q) to succeed while CreateSession is in flight", secondSessID)
	}
	tt.Frame()
	if got := app.ActiveThreadID(); got != secondSessID {
		t.Fatalf("expected ActiveThreadID == %q, got %q", secondSessID, got)
	}

	close(createGate2)
	waitForCondition(t, tt, 4*time.Second, func() bool {
		return len(app.FlatThreadIDs()) == 3
	}, "third session created in background")
	tt.Frame()

	if got := app.ActiveThreadID(); got != secondSessID {
		t.Fatalf("expected ActiveThreadID to stay on user-selected %q instead of hijacking to new session, got %q", secondSessID, got)
	}
}
