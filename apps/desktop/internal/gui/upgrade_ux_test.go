package gui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// upgradeMockServer is a full-featured in-memory JSON-RPC 2.0 daemon stub for
// deterministic headless UX verification across live client.Pool projections.
type upgradeMockServer struct {
	mu        sync.Mutex
	hostID    string
	hostName  string
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	sessions  []protocol.Session
	approvals map[string][]protocol.ApprovalRequest
	diffs     map[string]protocol.DiffUpdatedPayload

	seq       atomic.Uint64
	queueSeq  atomic.Int64
	pushMu    sync.Mutex
	activeSrv *pipeJSONStream

	queuedCalls          []protocol.QueueTurnParams
	dequeuedCalls        []protocol.DequeueTurnParams
	steeredCalls         []protocol.SteerTurnParams
	cancelledSessions    []string
	submittedAnnotations []protocol.SubmitAnnotationsParams
	updatedPlans         []protocol.UpdatePlanParams
}

func newUpgradeMockServer() *upgradeMockServer {
	s := &upgradeMockServer{
		hostID:    "host-ux",
		hostName:  "uxbox",
		worktrees: make(map[string][]protocol.WorktreeInfo),
		approvals: make(map[string][]protocol.ApprovalRequest),
		diffs:     make(map[string]protocol.DiffUpdatedPayload),
	}
	s.seq.Store(1)
	return s
}

func (s *upgradeMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *upgradeMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *upgradeMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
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

func (s *upgradeMockServer) serve(st *pipeJSONStream) {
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

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-ux",
				HostID:        s.hostID,
				HostName:      s.hostName,
				CurrentSeq:    s.seq.Load(),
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
			out := append([]protocol.WorktreeInfo(nil), s.worktrees[p.ProjectID]...)
			s.mu.Unlock()
			sendOK(out)
		case protocol.MethodWorktreeDiff:
			var p struct {
				WorktreeID string `json:"worktree_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			diff := s.diffs[p.WorktreeID]
			s.mu.Unlock()
			sendOK(diff)
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			var out []protocol.Session
			for _, sess := range s.sessions {
				if p.ProjectID == "" || sess.ProjectID == p.ProjectID {
					out = append(out, sess)
				}
			}
			s.mu.Unlock()
			sendOK(out)
		case protocol.MethodApprovalList:
			var p struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			var out []protocol.ApprovalRequest
			if p.SessionID != "" {
				out = append(out, s.approvals[p.SessionID]...)
			} else {
				for _, list := range s.approvals {
					out = append(out, list...)
				}
			}
			s.mu.Unlock()
			sendOK(out)
		case protocol.MethodTurnQueue:
			var p protocol.QueueTurnParams
			_ = json.Unmarshal(req.Params, &p)
			qid := fmt.Sprintf("q-%d", s.queueSeq.Add(1))
			s.mu.Lock()
			s.queuedCalls = append(s.queuedCalls, p)
			pos := len(s.queuedCalls)
			s.mu.Unlock()
			sendOK(protocol.QueueTurnResult{
				QueueID:   qid,
				SessionID: p.SessionID,
				Position:  pos,
			})
			go s.pushEvent(p.SessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
				QueueID:   qid,
				SessionID: p.SessionID,
				Prompt:    p.Prompt,
				Action:    "queued",
				Position:  pos,
			})
		case protocol.MethodTurnDequeue:
			var p protocol.DequeueTurnParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.dequeuedCalls = append(s.dequeuedCalls, p)
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
			go s.pushEvent(p.SessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
				QueueID:   p.QueueID,
				SessionID: p.SessionID,
				Action:    "dequeued",
			})
		case protocol.MethodTurnSteer:
			var p struct {
				protocol.SteerTurnParams
				ClientMsgID string `json:"client_msg_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.steeredCalls = append(s.steeredCalls, p.SteerTurnParams)
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
			go s.pushEvent(p.SessionID, "turn-steer", protocol.EventTurnSteered, map[string]any{
				"turn_id":       "turn-steer",
				"instruction":   p.Instruction,
				"client_msg_id": p.ClientMsgID,
			})
		case protocol.MethodTurnCancel:
			var p struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.cancelledSessions = append(s.cancelledSessions, p.SessionID)
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
			go s.pushEvent(p.SessionID, "turn-active", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     "turn-active",
				StopReason: "cancelled",
			})
		case protocol.MethodTurnSubmitAnnotations:
			var p protocol.SubmitAnnotationsParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.submittedAnnotations = append(s.submittedAnnotations, p)
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
		case protocol.MethodPlanUpdate:
			var p protocol.UpdatePlanParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.updatedPlans = append(s.updatedPlans, p)
			s.mu.Unlock()
			sendOK(protocol.PlanUpdatedPayload{Steps: p.Steps})
			go s.pushEvent(p.SessionID, "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
				Steps: p.Steps,
			})
		case protocol.MethodApprovalRespond:
			var p protocol.RespondApprovalParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			delete(s.approvals, p.SessionID)
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
			go s.pushEvent(p.SessionID, "", protocol.EventApprovalResolved, protocol.ApprovalResolution{
				ApprovalID: p.ApprovalID,
				SessionID:  p.SessionID,
				Decision:   p.Decision,
				ResolvedAt: time.Now().UTC(),
			})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func connectUpgradePool(t *testing.T, srv *upgradeMockServer) *client.Pool {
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
	}, "tok-ux"); err != nil {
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
		wts, _ := pool.ListWorktrees(ctx, srv.hostID, proj.ID)
		for _, wt := range wts {
			_, _ = pool.DiffWorktree(ctx, srv.hostID, wt.ID)
		}
		_, _ = pool.ListSessions(ctx, srv.hostID, proj.ID, false)
	}
	_, _ = pool.ListApprovals(ctx, srv.hostID, "")
	return pool
}

func makeUnifiedMultiFilePatch(files []struct {
	Path string
	Old  string
	New  string
}) string {
	patches := make([]editor.FilePatch, 0, len(files))
	for _, f := range files {
		patches = append(patches, editor.DiffPatch(f.Path, f.Path, f.Old, f.New))
	}
	return editor.FormatPatch(patches)
}

func assertStrictNoTelemetryCopy(t *testing.T, label string, texts []string) {
	t.Helper()
	forbidden := regexp.MustCompile(`(?i)(telemetry|0tel|零遥测|无遥测)`)
	for _, txt := range texts {
		if forbidden.MatchString(txt) {
			t.Errorf("[%s] forbidden telemetry copy rendered: %q", label, txt)
		}
		if !utf8.ValidString(txt) || strings.ContainsRune(txt, '\ufffd') {
			t.Errorf("[%s] invalid UTF-8 rendered: %q", label, txt)
		}
	}
}

func TestAttentionTriageSidebarSourceContextAndStableTabline(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte(`
language = "en-US"
[layout]
show_tabline = true
sidebar_view = "attention"
`), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	now := time.Now().UTC()
	fullCaps := protocol.Capabilities{
		CanSteer: true, SupportsApprovals: true, SupportsModelSwitch: true, SupportsCancel: true,
	}

	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-alpha", HostID: srv.hostID, Name: "alpha", RootPath: "/ws/alpha", DefaultBranch: "main"},
		{ID: "proj-beta", HostID: srv.hostID, Name: "beta", RootPath: "/ws/beta", DefaultBranch: "main"},
	}
	// Note: worktree wt-alpha has checked out a DIFFERENT branch ("feat/moved-checkout") than
	// sess-appr's recorded SourceContext.Branch ("feat/pinned-alpha")!
	srv.worktrees["proj-alpha"] = []protocol.WorktreeInfo{
		{ID: "wt-alpha", ProjectID: "proj-alpha", Name: "wt-alpha", Path: "/ws/alpha", Branch: "feat/moved-checkout"},
	}
	srv.worktrees["proj-beta"] = []protocol.WorktreeInfo{
		{ID: "wt-beta", ProjectID: "proj-beta", Name: "wt-beta", Path: "/ws/beta", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-appr", ProjectID: "proj-alpha", HostID: srv.hostID, WorktreeID: "wt-alpha",
			Title: "Alpha approval task", Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
			Capabilities: fullCaps, CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now,
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/alpha", WorktreePath: "/ws/alpha", Branch: "feat/pinned-alpha", HeadSHA: "abc1234",
			},
		},
		{
			ID: "sess-work", ProjectID: "proj-alpha", HostID: srv.hostID, WorktreeID: "wt-alpha",
			Title: "Alpha running worker", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: fullCaps, CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now,
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/alpha", WorktreePath: "/ws/alpha", Branch: "feat/live-worker", HeadSHA: "def5678",
			},
		},
		{
			ID: "sess-err", ProjectID: "proj-beta", HostID: srv.hostID, WorktreeID: "wt-beta",
			Title: "Beta failed build", Harness: protocol.HarnessCodex, Status: protocol.SessionError,
			Capabilities: fullCaps, CreatedAt: now.Add(-3 * time.Minute), UpdatedAt: now,
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/beta", WorktreePath: "/ws/beta", Branch: "fix/err-branch", HeadSHA: "999aaaa",
			},
		},
		{
			ID: "sess-ready", ProjectID: "proj-beta", HostID: srv.hostID, WorktreeID: "wt-beta",
			Title: "Beta ready docs", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: fullCaps, CreatedAt: now.Add(-4 * time.Minute), UpdatedAt: now,
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/beta", WorktreePath: "/ws/beta", Branch: "main", HeadSHA: "111bbbb",
			},
		},
	}
	srv.approvals["sess-appr"] = []protocol.ApprovalRequest{{
		ApprovalID: "appr-alpha-1",
		SessionID:  "sess-appr",
		Kind:       protocol.ApprovalNetwork,
		Command:    "curl https://api.example.com",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	}}

	pool := connectUpgradePool(t, srv)
	srv.pushEvent("sess-err", "turn-err", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "build exited 2", nil),
	})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Default sidebar renders 3-line thread cards, semantic status pills, Working & Settled bottom drawers.
	if app.SidebarView() != "attention" {
		t.Fatalf("expected default sidebar view 'attention', got %q", app.SidebarView())
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		workingHits := 0
		for _, txt := range tt.Texts() {
			if txt == "Working" {
				workingHits++
			}
		}
		hasApprovalBadge := false
		hasLegacyApprovalBadge := false
		for _, txt := range tt.Texts() {
			if txt == "Approval" {
				hasApprovalBadge = true
			}
			if txt == "⚠ Approval" {
				hasLegacyApprovalBadge = true
			}
		}
		return workingHits >= 3 &&
			!tt.HasText("◌ Working") &&
			tt.HasText("2 need you") &&
			hasApprovalBadge &&
			!hasLegacyApprovalBadge &&
			tt.HasText("✕ Error") &&
			tt.HasText("feat/live-worker") &&
			tt.HasText("fix/err-branch")
	}, "sidebar cards, semantic status badges, and Working section")

	// 2. Session.SourceContext (feat/pinned-alpha) is preserved even though wt-alpha moved to feat/moved-checkout.
	if err := tt.Click("Alpha approval task"); err != nil {
		t.Fatalf("select Alpha approval task: %v", err)
	}
	if !tt.HasText("feat/pinned-alpha") {
		t.Fatalf("expected SourceContext branch 'feat/pinned-alpha' displayed; texts=%v", tt.Texts())
	}
	if tt.HasText("feat/moved-checkout") {
		t.Fatalf("SourceContext must override live worktree checkout branch 'feat/moved-checkout'; texts=%v", tt.Texts())
	}

	// 3. Tabline preserves stable project order (proj-alpha tabs 1..2, proj-beta tabs 3..4)
	//    regardless of Attention ordering putting sess-err ahead of sess-work.
	for _, wantTab := range []string{
		"1. Alpha approval task",
		"2. Alpha running worker",
		"3. Beta failed build",
		"4. Beta ready docs",
	} {
		if !tt.HasText(wantTab) {
			t.Fatalf("expected stable project-ordered tab %q in attention mode; texts=%v", wantTab, tt.Texts())
		}
	}

	// 4. Cycle across all 5 classification modes via <Space>sv (ActionSidebarCycleView).
	// Starting from config-pinned "attention": attention -> status -> harness -> recent -> projects -> attention.
	wantCycle := []string{"status", "harness", "recent", "projects", "attention"}
	for _, want := range wantCycle {
		tt.Type(" sv")
		if app.SidebarView() != want {
			t.Fatalf("expected sidebarView %q after <Space>sv, got %q", want, app.SidebarView())
		}
		if want == "projects" {
			if !tt.HasText("alpha") || !tt.HasText("beta") || slices.Contains(tt.Texts(), "Settled") {
				t.Fatalf("expected project groups without bottom Working/Settled drawers in projects view; texts=%v", tt.Texts())
			}
			// Tabline order must remain identical in projects view.
			if !tt.HasText("2. Alpha running worker") || !tt.HasText("3. Beta failed build") {
				t.Fatalf("expected stable tabline order in projects view; texts=%v", tt.Texts())
			}
		}
		if want == "attention" {
			if !tt.HasText("Working") || !tt.HasText("2 need you") {
				t.Fatalf("expected <Space>sv to cycle back to attention view, view=%q texts=%v", app.SidebarView(), tt.Texts())
			}
		}
	}

	// 5. ]a (ActionJumpNextNeedsYou) deterministically cycles across Needs You threads only
	//    in current FlatThreadIDs order (sess-appr & sess-err, skipping sess-work & sess-ready).
	if err := tt.Click("Beta ready docs"); err != nil {
		t.Fatalf("select Beta ready docs: %v", err)
	}
	var wantNeedsYou []string
	for _, id := range app.FlatThreadIDs() {
		if id == "sess-appr" || id == "sess-err" {
			wantNeedsYou = append(wantNeedsYou, id)
		}
	}
	if len(wantNeedsYou) != 2 {
		t.Fatalf("expected exactly 2 Needs You threads in FlatThreadIDs, got %v", wantNeedsYou)
	}
	tt.Type("]a")
	if app.Vim().ActiveTarget() != wantNeedsYou[0] {
		t.Fatalf("expected first ]a from Ready thread to jump to %q, got %q", wantNeedsYou[0], app.Vim().ActiveTarget())
	}
	tt.Type("]a")
	if app.Vim().ActiveTarget() != wantNeedsYou[1] {
		t.Fatalf("expected second ]a to cycle to %q, got %q", wantNeedsYou[1], app.Vim().ActiveTarget())
	}
	tt.Type("]a")
	if app.Vim().ActiveTarget() != wantNeedsYou[0] {
		t.Fatalf("expected third ]a to wrap back to %q, got %q", wantNeedsYou[0], app.Vim().ActiveTarget())
	}
}

func TestFourVerbComposerQueueSteerStopAndTelescopingPlanTray(t *testing.T) {
	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-run", HostID: srv.hostID, Name: "runner", RootPath: "/ws/runner", DefaultBranch: "main"},
	}
	srv.worktrees["proj-run"] = []protocol.WorktreeInfo{
		{ID: "wt-run", ProjectID: "proj-run", Name: "main", Path: "/ws/runner", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-nosteer", ProjectID: "proj-run", HostID: srv.hostID, WorktreeID: "wt-run",
			Title: "Running No-Steer Session", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{
				CanSteer: false, SupportsApprovals: true, SupportsModelSwitch: true, SupportsCancel: true,
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "sess-steer", ProjectID: "proj-run", HostID: srv.hostID, WorktreeID: "wt-run",
			Title: "Running Steerable Session", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{
				CanSteer: true, SupportsApprovals: true, SupportsModelSwitch: true, SupportsCancel: true,
			},
			CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}

	pool := connectUpgradePool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// --- Part A: Running thread with CanSteer == false sends directly to auto-steer Queue Tray (no disabled Steer)! ---
	if err := tt.Click("Running No-Steer Session"); err != nil {
		t.Fatalf("select no-steer session: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Stop"); !ok {
		t.Fatalf("expected 'Stop' button on running session; texts=%v", tt.Texts())
	}
	if tt.HasText("Enter to send") {
		t.Fatalf("expected enter hint hidden on running session; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Steer"); ok {
		t.Fatalf("expected no Steer button when CanSteer=false")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Queue"); ok {
		t.Fatalf("expected Queue hidden while draft empty when CanSteer=false")
	}

	// Queue via <Cmd-S-Enter> while CanSteer == false.
	tt.Type("i")
	tt.Type("Queued item one")
	if accQueue, ok := tt.AccessByRole(ui.RoleButton, "Queue"); !ok || accQueue.Disabled || !strings.Contains(accQueue.Description, "automatically steers after this turn") {
		t.Fatalf("expected Queue pill ENABLED with auto-steer tooltip when CanSteer=false, ok=%v acc=%+v", ok, accQueue)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Steer"); ok {
		t.Fatalf("expected no Steer button when CanSteer=false even with draft")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (1)") && tt.HasText("Auto-steers after this turn") && tt.HasText("Queued item one")
	}, "queue tray rendered on <Cmd-S-Enter> with CanSteer=false")

	// Queue second item via <A-Enter>.
	tt.Type("Queued item two")
	tt.Key(ui.Alt, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (2)") && tt.HasText("Queued item two")
	}, "second queued item via <A-Enter>")

	// Queue third item via <Cmd-Enter> (direct send -> auto-steer queue, never unsupported error).
	tt.Type("Queued item three")
	tt.Key(ui.Cmd, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (3)") && tt.HasText("Queued item three")
	}, "third queued item via <Cmd-Enter> on CanSteer=false")

	// Queue fourth item via clicking primary Queue pill.
	tt.Type("Queued item four")
	if err := tt.Click("Queue"); err != nil {
		t.Fatalf("click Queue pill on CanSteer=false: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (4)") && tt.HasText("Queued item four")
	}, "fourth queued item via clicking Queue pill on CanSteer=false")

	if tt.HasText("does not support mid-turn steering") {
		t.Fatalf("unexpected unsupported-steer copy on CanSteer=false; texts=%v", tt.Texts())
	}

	// Queue Tray must NOT render a disabled Steer now button when CanSteer == false, while Remove works.
	if accSteerNow, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); ok {
		t.Fatalf("expected no Steer now button on Queue Tray when CanSteer=false, got acc=%+v", accSteerNow)
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("click Remove on Queue Tray: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (3)") && !tt.HasText("Queued item one")
	}, "Queue Tray Remove dequeued item")
	srv.mu.Lock()
	if len(srv.steeredCalls) != 0 || len(srv.queuedCalls) != 4 {
		t.Fatalf("expected 0 steers and 4 queued calls on CanSteer=false, got steers=%d queued=%d", len(srv.steeredCalls), len(srv.queuedCalls))
	}
	srv.mu.Unlock()
	tt.Key(0, ui.KeyEscape)

	// --- Part B: Running thread with CanSteer == true supports Queue -> Steer now, <Cmd-Enter> Steer, and <Space>tx Stop ---
	if err := tt.Click("Running Steerable Session"); err != nil {
		t.Fatalf("select steerable session: %v", err)
	}
	tt.Type("i")
	tt.Type("Promote queued prompt")
	if err := tt.Click("Queue"); err != nil {
		t.Fatalf("click Queue button: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (1)") && tt.HasText("Promote queued prompt")
	}, "queue tray rendered on Queue button click")

	if accSteerNow, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); !ok || accSteerNow.Disabled {
		t.Fatalf("expected Queue Tray Steer now ENABLED when CanSteer=true, ok=%v acc=%+v", ok, accSteerNow)
	}
	if err := tt.Click("Steer now"); err != nil {
		t.Fatalf("click Steer now: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !tt.HasText("Queued (1)") && tt.HasText("Promote queued prompt")
	}, "Steer now promoted queued prompt into timeline")

	// Direct Steer via <Cmd-Enter> (ActionComposerSteer).
	tt.Type("Direct mid-turn steer")
	tt.Key(ui.Cmd, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Direct mid-turn steer")
	}, "<Cmd-Enter> steer projected into timeline")
	tt.Key(0, ui.KeyEscape)

	// --- Part C: Telescoping Plan/Todo Tray (>6 steps sliding window + honest running vs idle glyphs) ---
	steps := []protocol.PlanStep{
		{ID: "s1", Title: "Step 1 bootstrap", Status: "done"},
		{ID: "s2", Title: "Step 2 protocol", Status: "done"},
		{ID: "s3", Title: "Step 3 store", Status: "done"},
		{ID: "s4", Title: "Step 4 transport", Status: "done"},
		{ID: "s5", Title: "Step 5 active work", Status: "in_progress"},
		{ID: "s6", Title: "Step 6 diff review", Status: "pending"},
		{ID: "s7", Title: "Step 7 polish", Status: "pending"},
		{ID: "s8", Title: "Step 8 release", Status: "pending"},
	}
	srv.pushEvent("sess-steer", "turn-active", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{Steps: steps})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Plan · 4/8 · Step 5 active work")
	}, "telescoping plan tray headline rendered")

	// Collapsed by default: individual non-headline steps hidden; running glyph '●' shown.
	if tt.HasText("Step 4 transport") || tt.HasText("Step 6 diff review") {
		t.Fatal("expected Plan Tray collapsed by default")
	}
	if !tt.HasText("●") {
		t.Fatalf("expected running glyph '●' on active in_progress plan tray; texts=%v", tt.Texts())
	}

	// Click tray header -> expands 3-item sliding window centered on in_progress (indices 3, 4, 5) with earlier/later counters!
	if err := tt.Click("Plan · 4/8 · Step 5 active work"); err != nil {
		t.Fatalf("expand plan tray: %v", err)
	}
	for _, want := range []string{"3 earlier", "Step 4 transport", "Step 5 active work", "Step 6 diff review", "2 later"} {
		if !tt.HasText(want) {
			t.Fatalf("expanded 3-item sliding window missing %q; texts=%v", want, tt.Texts())
		}
	}
	for _, hidden := range []string{"Step 1 bootstrap", "Step 2 protocol", "Step 7 polish", "Step 8 release"} {
		if tt.HasText(hidden) {
			t.Fatalf("step %q should be outside 3-item sliding window before clicking earlier/later", hidden)
		}
	}

	// Clicking "3 earlier" reveals all 8 steps.
	if err := tt.Click("3 earlier"); err != nil {
		t.Fatalf("click 3 earlier: %v", err)
	}
	if !tt.HasText("Step 1 bootstrap") || !tt.HasText("Step 8 release") {
		t.Fatalf("expected all 8 plan steps visible after clicking 3 earlier; texts=%v", tt.Texts())
	}

	// Stop active turn via <Space>tx (ActionTurnStop) -> transitions to idle, Enter hint updates,
	// and in_progress plan glyph honestly switches from '●' to '◎'!
	tt.Type(" tx")
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Enter to send · Shift+Enter for newline") && tt.HasText("◎")
	}, "<Space>tx Stop transitions session to idle with idle hint and ◎ glyph")

	srv.mu.Lock()
	cancelled := slices.Clone(srv.cancelledSessions)
	steeredN := len(srv.steeredCalls)
	srv.mu.Unlock()
	if !slices.Contains(cancelled, "sess-steer") {
		t.Fatalf("expected turn.cancel called for sess-steer, got %v", cancelled)
	}
	if steeredN < 2 {
		t.Fatalf("expected >= 2 turn.steer calls (Steer now + Cmd+Enter), got %d", steeredN)
	}

	// Collapse Plan Tray again -> hides expanded steps cleanly.
	if err := tt.Click("Plan · 4/8 · Step 5 active work"); err != nil {
		t.Fatalf("collapse plan tray: %v", err)
	}
	if tt.HasText("Step 1 bootstrap") {
		t.Fatal("expected Plan Tray collapsed after second header click")
	}
}

func TestFoldedToolsSubagentChipsAndTurnMinimapRail(t *testing.T) {
	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-tl", HostID: srv.hostID, Name: "timeline-proj", RootPath: "/ws/tl", DefaultBranch: "main"},
	}
	srv.worktrees["proj-tl"] = []protocol.WorktreeInfo{
		{ID: "wt-tl", ProjectID: "proj-tl", Name: "main", Path: "/ws/tl", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-tl", ProjectID: "proj-tl", HostID: srv.hostID, WorktreeID: "wt-tl",
			Title: "Folded tools & minimap session", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
	}

	pool := connectUpgradePool(t, srv)
	// Seed 2 turns with completed worklog entries, a subagent entry, and a completed tool call.
	srv.pushEvent("sess-tl", "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "First user turn prompt"})
	srv.pushEvent("sess-tl", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Content: "First assistant response body.",
	})
	srv.pushEvent("sess-tl", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: "t1", StopReason: "end_turn"})

	srv.pushEvent("sess-tl", "t2", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t2", Prompt: "Second user turn prompt"})
	srv.pushEvent("sess-tl", "t2", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-edit", Kind: "edit", Title: "Patched diff engine", FilePaths: []string{"internal/diff.go"}, Additions: 12, Deletions: 3, Status: "done",
	})
	srv.pushEvent("sess-tl", "t2", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-sub", Kind: "subagent", Title: "Code Reviewer", Status: "done",
	})
	srv.pushEvent("sess-tl", "t2", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-done-1", Name: "ripgrep_search", Kind: "search", Status: "done",
		Locations: []protocol.FileLocation{{Path: "internal/diff.go", StartLine: 18}},
	})
	srv.pushEvent("sess-tl", "t2", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m2", Role: protocol.RoleAssistant, Content: "Second assistant response with folded tools.",
	})
	srv.pushEvent("sess-tl", "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: "t2", StopReason: "end_turn"})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Completed tool calls & worklog entries are folded by default behind one summary pill,
	//    while the subagent chip remains visible!
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Second assistant response with folded tools.") &&
			tt.HasText("1 colleague") &&
			tt.HasText("Code Reviewer") &&
			tt.HasText("Reported back") &&
			!tt.HasText("🤖")
	}, "folded worklog summary and visible colleague card")

	if tt.HasText("ripgrep_search") {
		t.Fatal("completed tool call 'ripgrep_search' must be collapsed by default")
	}
	if !tt.HasText("Used 1 tool and edited 1 file") {
		t.Fatalf("expected collapsed summary bar reporting activity summary; texts=%v", tt.Texts())
	}

	// 2. Lowercase 'zt' must NOT expand tools (kept free for Vim vim_style scroll-to-top).
	tt.Type("zt")
	if tt.HasText("ripgrep_search") || tt.HasText("Patched diff engine") {
		t.Fatalf("lowercase 'zt' must not toggle tool fold (reserved for vim_style); texts=%v", tt.Texts())
	}

	// Press 'zT' (ActionTimelineToggleTools) -> expands tool call & worklog details; second 'zT' collapses again.
	tt.Type("zT")
	if !tt.HasText("ripgrep_search") || !tt.HasText("Patched diff engine") {
		t.Fatalf("expected 'zT' to expand tool call & worklog details; texts=%v", tt.Texts())
	}
	tt.Type("zT")
	if tt.HasText("ripgrep_search") {
		t.Fatal("expected second 'zT' to collapse tool call details")
	}

	// Also verify clicking the collapsed summary row expands it (S5: no (+N -M) duplication).
	if err := tt.Click("Used 1 tool and edited 1 file"); err != nil {
		t.Fatalf("click collapsed worklog summary row: %v", err)
	}
	if !tt.HasText("ripgrep_search") {
		t.Fatal("expected clicking worklog summary row to expand completed tool calls")
	}

	// 3. S3: Turn Minimap Rail is hidden for short (<6 msg) conversations, and appears on the
	//    right side once there are >= 6 scrollable messages.
	if _, ok := tt.AccessByRole(ui.RoleButton, "Turn 1 of 4"); ok {
		t.Fatal("expected Turn Minimap Rail hidden when conversation has < 6 messages")
	}
	longBody := strings.Repeat("Long assistant explanation line to guarantee scrollable timeline overflow.\n", 8)
	for i := 3; i <= 5; i++ {
		tid := fmt.Sprintf("t%d", i)
		srv.pushEvent("sess-tl", tid, protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: tid, Prompt: fmt.Sprintf("User prompt %d", i)})
		srv.pushEvent("sess-tl", tid, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: fmt.Sprintf("m%d", i), Role: protocol.RoleAssistant, Content: fmt.Sprintf("Reply %d\n%s", i, longBody),
		})
		srv.pushEvent("sess-tl", tid, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: tid, StopReason: "end_turn"})
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		acc, ok := tt.AccessByRole(ui.RoleButton, "Turn 1 of 10")
		return ok && acc.Bounds.W > 0 && acc.Bounds.H > 0
	}, "Turn Minimap Rail appears for >= 6 scrollable messages")
	if _, ok := tt.AccessByRole(ui.RoleButton, "Turn 10 of 10"); !ok {
		t.Fatalf("expected Turn Minimap Rail tick 'Turn 10 of 10'")
	}
	clickByRole(t, tt, ui.RoleButton, "Turn 1 of 10")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected clicking Turn Minimap Rail tick to focus NORMAL/CtxTimeline, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	clickByRole(t, tt, ui.RoleButton, "Turn 10 of 10")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected clicking Turn 10 of 10 tick to preserve NORMAL/CtxTimeline")
	}
}

func TestDiffFirstSmartVsAlphaOrderingAndOriginalIdxFidelity(t *testing.T) {
	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-diff", HostID: srv.hostID, Name: "diffproj", RootPath: "/ws/diffproj", DefaultBranch: "main"},
	}
	srv.worktrees["proj-diff"] = []protocol.WorktreeInfo{
		{ID: "wt-diff", ProjectID: "proj-diff", Name: "feat-order", Path: "/ws/diffproj", Branch: "feat/order"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-diff", ProjectID: "proj-diff", HostID: srv.hostID, WorktreeID: "wt-diff",
			Title: "Smart diff ordering check", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
	}

	mixedFiles := []struct {
		Path string
		Old  string
		New  string
	}{
		{Path: "pkg/foo_test.go", Old: "package pkg\nfunc TestFoo() {}\n", New: "package pkg\nfunc TestFoo() { /* tested */ }\n"},
		{Path: "README.md", Old: "# DiffProj\n", New: "# DiffProj\n\nSmart ordering docs.\n"},
		{Path: "pkg/foo_gen.go", Old: "// Code generated.\npackage pkg\nvar GenV = 1\n", New: "// Code generated.\npackage pkg\nvar GenV = 2\n"},
		{Path: "go.mod", Old: "module example.com/diffproj\n\ngo 1.27\n", New: "module example.com/diffproj\n\ngo 1.27.3\n"},
		{Path: "pkg/foo.go", Old: "package pkg\nfunc CoreLogic() int { return 1 }\n", New: "package pkg\nfunc CoreLogic() int { return 42 }\n"},
	}
	stats := []protocol.DiffFileStat{
		{Path: "pkg/foo_test.go", Status: "M", Additions: 12, Deletions: 2}, // OriginalIdx 0 (Muted)
		{Path: "README.md", Status: "M", Additions: 8, Deletions: 1},        // OriginalIdx 1 (Supporting)
		{Path: "pkg/foo_gen.go", Status: "M", Additions: 50, Deletions: 0},  // OriginalIdx 2 (Muted)
		{Path: "go.mod", Status: "M", Additions: 4, Deletions: 1},           // OriginalIdx 3 (Supporting)
		{Path: "pkg/foo.go", Status: "M", Additions: 30, Deletions: 5},      // OriginalIdx 4 (Core)
	}
	srv.diffs["wt-diff"] = protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-diff",
		Patch:          makeUnifiedMultiFilePatch(mixedFiles),
		Files:          stats,
		TotalAdditions: 104,
		TotalDeletions: 9,
	}

	pool := connectUpgradePool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Open right review panel and switch to Files (5) tab.
	if err := tt.Click("Toggle review panel"); err != nil {
		t.Fatalf("open right review panel: %v", err)
	}
	if err := tt.Click("Files (5)"); err != nil {
		t.Fatalf("click Files (5) tab: %v", err)
	}

	// 1. Default Smart mode renders Core Changes / Config & Docs / Tests & Generated tiers in order.
	if app.DiffOrderMode() != gui.DiffOrderSmart {
		t.Fatalf("expected default diff order 'smart', got %q", app.DiffOrderMode())
	}
	for _, tier := range []string{"Core Changes", "Config & Docs", "Tests & Generated"} {
		if !tt.HasText(tier) {
			t.Fatalf("Smart Files tab missing tier %q; texts=%v", tier, tt.Texts())
		}
	}
	rCore, okCore := tt.AccessByRole(ui.RoleButton, "pkg/foo.go")
	rDocs, okDocs := tt.AccessByRole(ui.RoleButton, "README.md")
	rMod, okMod := tt.AccessByRole(ui.RoleButton, "go.mod")
	rGen, okGen := tt.AccessByRole(ui.RoleButton, "pkg/foo_gen.go")
	rTest, okTest := tt.AccessByRole(ui.RoleButton, "pkg/foo_test.go")
	if !okCore || !okDocs || !okMod || !okGen || !okTest {
		t.Fatalf("missing file rows in Files tab: core=%v docs=%v mod=%v gen=%v test=%v", okCore, okDocs, okMod, okGen, okTest)
	}
	if !(rCore.Bounds.Y < rDocs.Bounds.Y && rDocs.Bounds.Y < rMod.Bounds.Y && rMod.Bounds.Y < rGen.Bounds.Y && rGen.Bounds.Y < rTest.Bounds.Y) {
		t.Fatalf("Smart visual order violated: foo.go(Y=%.0f) README(Y=%.0f) go.mod(Y=%.0f) foo_gen(Y=%.0f) foo_test(Y=%.0f)",
			rCore.Bounds.Y, rDocs.Bounds.Y, rMod.Bounds.Y, rGen.Bounds.Y, rTest.Bounds.Y)
	}

	// 2. Toggle to A–Z via btn-diff-sort-mode ("Smart" -> "A–Z").
	if err := tt.Click("Smart"); err != nil {
		t.Fatalf("click Smart sort toggle button: %v", err)
	}
	if app.DiffOrderMode() != gui.DiffOrderAlpha || !tt.HasText("A–Z") {
		t.Fatalf("expected A–Z order after toggle, mode=%q texts=%v", app.DiffOrderMode(), tt.Texts())
	}
	if tt.HasText("Core Changes") {
		t.Fatal("A–Z flat view should not render Core Changes tier header")
	}
	rDocs, _ = tt.AccessByRole(ui.RoleButton, "README.md")
	rMod, _ = tt.AccessByRole(ui.RoleButton, "go.mod")
	rCore, _ = tt.AccessByRole(ui.RoleButton, "pkg/foo.go")
	rGen, _ = tt.AccessByRole(ui.RoleButton, "pkg/foo_gen.go")
	rTest, _ = tt.AccessByRole(ui.RoleButton, "pkg/foo_test.go")
	if !(rDocs.Bounds.Y < rMod.Bounds.Y && rMod.Bounds.Y < rCore.Bounds.Y && rCore.Bounds.Y < rGen.Bounds.Y && rGen.Bounds.Y < rTest.Bounds.Y) {
		t.Fatalf("A–Z visual order violated: README(Y=%.0f) go.mod(Y=%.0f) foo.go(Y=%.0f) foo_gen(Y=%.0f) foo_test(Y=%.0f)",
			rDocs.Bounds.Y, rMod.Bounds.Y, rCore.Bounds.Y, rGen.Bounds.Y, rTest.Bounds.Y)
	}

	// 3. Toggle via <Space>do AND 'go' in CtxDiff.
	tt.Type(" do") // <Space>do -> smart
	if app.DiffOrderMode() != gui.DiffOrderSmart {
		t.Fatalf("expected <Space>do to switch back to smart, got %q", app.DiffOrderMode())
	}
	tt.Type(" l") // CtxDiff
	tt.Type("go") // go in CtxDiff -> alpha
	if app.DiffOrderMode() != gui.DiffOrderAlpha {
		t.Fatalf("expected 'go' in CtxDiff to switch to alpha, got %q", app.DiffOrderMode())
	}
	tt.Type("go") // go -> smart
	if app.DiffOrderMode() != gui.DiffOrderSmart {
		t.Fatalf("expected second 'go' in CtxDiff to switch back to smart, got %q", app.DiffOrderMode())
	}

	// 4. Selecting pkg/foo.go (visual index 0 in Smart, true OriginalIdx == 4) and submitting an inline
	//    annotation MUST target "pkg/foo.go" (never OriginalIdx 0 = "pkg/foo_test.go")!
	clickByRole(t, tt, ui.RoleButton, "pkg/foo.go")
	if !tt.HasText("foo.go") || tt.HasText("foo_test.go") {
		t.Fatalf("expected Diff tab showing foo.go after Smart click; texts=%v", tt.Texts())
	}
	if err := tt.Click("+ Add inline note"); err != nil {
		t.Fatalf("click + Add inline note on foo.go: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Verify CoreLogic return value")
	tt.Key(0, ui.KeyEnter)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.submittedAnnotations)
		srv.mu.Unlock()
		return n >= 1
	}, "inline annotation RPC for pkg/foo.go")

	// Also test selecting pkg/foo_gen.go (OriginalIdx == 2) from Smart Files tab & annotating it.
	if err := tt.Click("Files (5)"); err != nil {
		t.Fatalf("re-open Files (5): %v", err)
	}
	clickByRole(t, tt, ui.RoleButton, "pkg/foo_gen.go")
	if err := tt.Click("+ Add inline note"); err != nil {
		t.Fatalf("click + Add inline note on foo_gen.go: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Confirm generator version")
	tt.Key(0, ui.KeyEnter)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.submittedAnnotations)
		srv.mu.Unlock()
		return n >= 2
	}, "inline annotation RPC for pkg/foo_gen.go")

	srv.mu.Lock()
	ann1 := srv.submittedAnnotations[0]
	ann2 := srv.submittedAnnotations[1]
	srv.mu.Unlock()
	if len(ann1.Annotations) != 1 || ann1.Annotations[0].FilePath != "pkg/foo.go" {
		t.Fatalf("first annotation targeted %+v, want FilePath='pkg/foo.go' (OriginalIdx=4)", ann1.Annotations)
	}
	if len(ann2.Annotations) != 1 || ann2.Annotations[0].FilePath != "pkg/foo_gen.go" {
		t.Fatalf("second annotation targeted %+v, want FilePath='pkg/foo_gen.go' (OriginalIdx=2)", ann2.Annotations)
	}
}

func TestShiftLeftEditablePlanTab(t *testing.T) {
	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-plan", HostID: srv.hostID, Name: "planner", RootPath: "/ws/planner", DefaultBranch: "main"},
	}
	srv.worktrees["proj-plan"] = []protocol.WorktreeInfo{
		{ID: "wt-plan", ProjectID: "proj-plan", Name: "feat-plan", Path: "/ws/planner", Branch: "feat/plan-edit"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-parent", ProjectID: "proj-plan", HostID: srv.hostID, WorktreeID: "wt-plan",
			Title: "Parent planning thread", Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsApprovals: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/planner", WorktreePath: "/ws/planner", Branch: "feat/plan-edit",
			},
			CreatedAt: now, UpdatedAt: now,
		},
	}
	srv.approvals["sess-parent"] = []protocol.ApprovalRequest{{
		ApprovalID: "appr-parent", SessionID: "sess-parent", Kind: protocol.ApprovalCommand, Command: "go test ./...",
		Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	}}
	srv.diffs["wt-plan"] = protocol.DiffUpdatedPayload{
		WorktreeID: "wt-plan",
		Files:      []protocol.DiffFileStat{{Path: "internal/plan.go", Status: "M", Additions: 18, Deletions: 2}},
		Patch: makeUnifiedMultiFilePatch([]struct{ Path, Old, New string }{
			{Path: "internal/plan.go", Old: "package internal\n", New: "package internal\nvar PlanRev = 2\n"},
		}),
	}

	pool := connectUpgradePool(t, srv)
	srv.pushEvent("sess-parent", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-parent", Role: protocol.RoleAssistant, Content: "Completed phase 1 analysis and ready to split handoff.",
	})
	srv.pushEvent("sess-parent", "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "p1", Title: "Audit modal focus", Status: "pending"},
			{ID: "p2", Title: "Draft architecture note", Status: "in_progress"},
		},
	})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Parent planning thread") && tt.HasText("Plan · 0/2")
	}, "parent session and initial plan synced")

	// --- Part 1: Shift-Left Editable Plan Tab ---
	tt.Type(" pe") // <Space>pe -> enables Plan edit mode
	if !tt.HasText("Done") || !tt.HasText("Send Revised Plan") {
		t.Fatalf("expected <Space>pe to open editable Plan tab; texts=%v", tt.Texts())
	}
	// Toggle off & back on via btn-plan-edit-toggle ("Done" -> "Edit Plan").
	if err := tt.Click("Done"); err != nil {
		t.Fatalf("click Done plan edit button: %v", err)
	}
	if !tt.HasText("Edit Plan") {
		t.Fatalf("expected Edit Plan button after clicking Done; texts=%v", tt.Texts())
	}
	if err := tt.Click("Edit Plan"); err != nil {
		t.Fatalf("click Edit Plan button: %v", err)
	}

	// Cycle step 0 status: pending ("○") -> in_progress ("◎") -> done ("✓").
	clickByRole(t, tt, ui.RoleButton, "○")
	clickByRole(t, tt, ui.RoleButton, "◎") // wait: step 1 is also ◎, first ◎ is step 0!

	// Edit step 1 title via its TextInput.
	clickByRole(t, tt, ui.RoleTextField, "Draft architecture note")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Finalize revised architecture")

	// Add a new step via Add input + "+ Add" button.
	clickByRole(t, tt, ui.RoleTextField, "Add a plan step…")
	tt.Type("Add headless E2E verification")
	if err := tt.Click("+ Add"); err != nil {
		t.Fatalf("click + Add plan step: %v", err)
	}
	if !tt.HasText("Add headless E2E verification") {
		t.Fatalf("expected newly added plan step visible; texts=%v", tt.Texts())
	}

	// Click Send Revised Plan -> plan.update RPC fires with SendToAgent=true and exits edit mode cleanly.
	if err := tt.Click("Send Revised Plan"); err != nil {
		t.Fatalf("click Send Revised Plan: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.updatedPlans)
		srv.mu.Unlock()
		return n >= 1 && tt.HasText("Revised plan saved and sent to agent.") && !tt.HasText("Send Revised Plan")
	}, "plan.update RPC completed and edit mode exited")

	assertNormalIMEOff(t, tt, app, "after-live-plan-send-revised")

	srv.mu.Lock()
	planReq := srv.updatedPlans[0]
	srv.mu.Unlock()
	if !planReq.SendToAgent || len(planReq.Steps) != 3 {
		t.Fatalf("unexpected plan.update payload: %+v", planReq)
	}
	if planReq.Steps[0].Status != "done" || planReq.Steps[1].Title != "Finalize revised architecture" || planReq.Steps[2].Title != "Add headless E2E verification" {
		t.Fatalf("unexpected revised plan steps: %+v", planReq.Steps)
	}
}

func TestRiskBoundaryApprovalBadgesAllSix(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name   string
		req    protocol.ApprovalRequest
		wantEN string
		wantZH string
	}{
		{
			name: "workspace_write",
			req: protocol.ApprovalRequest{
				ApprovalID: "a-ws", SessionID: "sess-bound", Kind: protocol.ApprovalFileEdit,
				FilePath: "/ws/app/main.go", Command: "write /ws/app/main.go",
				Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			},
			wantEN: "Workspace Write",
			wantZH: "工作区写入",
		},
		{
			name: "outside_workspace",
			req: protocol.ApprovalRequest{
				ApprovalID: "a-out", SessionID: "sess-bound", Kind: protocol.ApprovalFileEdit,
				FilePath: "/etc/hosts", Command: "write /etc/hosts",
				Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			},
			wantEN: "Outside Workspace",
			wantZH: "越出工作区",
		},
		{
			name: "network",
			req: protocol.ApprovalRequest{
				ApprovalID: "a-net", SessionID: "sess-bound", Kind: protocol.ApprovalCommand,
				Command: "curl https://api.example.com/status",
				Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			},
			wantEN: "Network Access",
			wantZH: "外网访问",
		},
		{
			name: "secrets",
			req: protocol.ApprovalRequest{
				ApprovalID: "a-sec", SessionID: "sess-bound", Kind: protocol.ApprovalCommand,
				Command: "cat .env",
				Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			},
			wantEN: "Sensitive Credentials",
			wantZH: "敏感凭证",
		},
		{
			name: "destructive_git",
			req: protocol.ApprovalRequest{
				ApprovalID: "a-git", SessionID: "sess-bound", Kind: protocol.ApprovalCommand,
				Command: "git push --force origin main",
				Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			},
			wantEN: "Destructive Git/FS",
			wantZH: "高危 Git/文件操作",
		},
		{
			name: "command",
			req: protocol.ApprovalRequest{
				ApprovalID: "a-cmd", SessionID: "sess-bound", Kind: protocol.ApprovalCommand,
				Command: "go test ./...",
				Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			},
			wantEN: "Command",
			wantZH: "命令执行",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newUpgradeMockServer()
			srv.projects = []protocol.Project{
				{ID: "proj-b", HostID: srv.hostID, Name: "app", RootPath: "/ws/app", DefaultBranch: "main"},
			}
			srv.worktrees["proj-b"] = []protocol.WorktreeInfo{
				{ID: "wt-b", ProjectID: "proj-b", Name: "main", Path: "/ws/app", Branch: "main"},
			}
			srv.sessions = []protocol.Session{
				{
					ID: "sess-bound", ProjectID: "proj-b", HostID: srv.hostID, WorktreeID: "wt-b",
					Title: "Boundary check " + tc.name, Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
					Capabilities: protocol.Capabilities{SupportsApprovals: true},
					CreatedAt:    now, UpdatedAt: now,
				},
			}
			srv.approvals["sess-bound"] = []protocol.ApprovalRequest{tc.req}

			pool := connectUpgradePool(t, srv)
			app := gui.New(gui.Options{
				Headless:      true,
				InitialLocale: "en-US",
				Pool:          pool,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, 1380, 860)
			if !tt.HasText(tc.wantEN) {
				t.Fatalf("en-US approval banner missing boundary badge %q; texts=%v", tc.wantEN, tt.Texts())
			}
			assertStrictNoTelemetryCopy(t, "approval-en-"+tc.name, tt.Texts())

			// Switch to zh-CN via command bar and verify localized boundary badge + zero telemetry copy.
			tt.Type(":")
			tt.Type("locale zh-CN")
			tt.Key(0, ui.KeyEnter)
			if !tt.HasText(tc.wantZH) {
				t.Fatalf("zh-CN approval banner missing boundary badge %q; texts=%v", tc.wantZH, tt.Texts())
			}
			assertStrictNoTelemetryCopy(t, "approval-zh-"+tc.name, tt.Texts())
		})
	}
}

func TestThemesCraftSettingsPersistenceSoundAndCopyAuditBilingual(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	initialTOML := strings.Join([]string{
		"# 保留用户自定义注释",
		`language = "en-US"`,
		`theme = "Skein Dark"`,
		`preset = "qwerty-hjkl"`,
		`editor = "hx"`,
		"",
		"[layout]",
		"inset_cards = true",
		`sidebar_view = "attention"`,
		`diff_order = "smart"`,
		"",
		"[daemon]",
		`loopback_listen = "127.0.0.1:49281"`,
		"",
		"[harnesses.codex]",
		`binary = "/opt/bin/codex"`,
		"",
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(initialTOML), 0o600); err != nil {
		t.Fatalf("write initial config.toml: %v", err)
	}

	cfgMgr, _, err := config.NewManager(homeDir)
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}

	now := time.Now().UTC()
	srv := newUpgradeMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-craft", HostID: srv.hostID, Name: "craft", RootPath: "/ws/craft", DefaultBranch: "main"},
	}
	srv.worktrees["proj-craft"] = []protocol.WorktreeInfo{
		{ID: "wt-craft", ProjectID: "proj-craft", Name: "main", Path: "/ws/craft", Branch: "feat/craft"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-craft", ProjectID: "proj-craft", HostID: srv.hostID, WorktreeID: "wt-craft",
			Title: "Craft & Sound Verification", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities:  protocol.Capabilities{CanSteer: true, SupportsApprovals: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{RepoRoot: "/ws/craft", WorktreePath: "/ws/craft", Branch: "feat/craft"},
			CreatedAt:     now, UpdatedAt: now,
		},
	}
	srv.diffs["wt-craft"] = protocol.DiffUpdatedPayload{
		WorktreeID: "wt-craft",
		Files: []protocol.DiffFileStat{
			{Path: "pkg/core.go", Status: "M", Additions: 10, Deletions: 2},
			{Path: "README.md", Status: "M", Additions: 4, Deletions: 0},
			{Path: "pkg/core_test.go", Status: "M", Additions: 8, Deletions: 1},
		},
		Patch: makeUnifiedMultiFilePatch([]struct{ Path, Old, New string }{
			{Path: "pkg/core.go", Old: "package pkg\n", New: "package pkg\nvar A = 1\n"},
			{Path: "README.md", Old: "# Craft\n", New: "# Craft\nDocs\n"},
			{Path: "pkg/core_test.go", Old: "package pkg\n", New: "package pkg\nfunc TestA() {}\n"},
		}),
	}

	pool := connectUpgradePool(t, srv)
	srv.pushEvent("sess-craft", "t0", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{{ID: "1", Title: "Check themes", Status: "in_progress"}},
	})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
		Pool:          pool,
	})
	defer app.Close()

	// Use tall viewport so all Settings Appearance rows are directly reachable.
	tt := ui.NewTester(app.View, 1380, 1100)

	// --- Part 1: SoundPlayer records done / needs_input / attention cues on real snapshot transitions & obeys mute ---
	app.SoundPlayer().ClearRecentCues()

	// Running -> Idle (EventTurnCompleted) while unfocused => SoundCueDone (Done-in-Sight suppresses focused active thread).
	app.SetHeadlessWindowBlurredForTest(true)
	srv.pushEvent("sess-craft", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return slices.Contains(app.SoundPlayer().RecentCues(), gui.SoundCueDone)
	}, "SoundCueDone recorded on turn completion")
	app.SetHeadlessWindowBlurredForTest(false)

	// ApprovalRequested => SoundCueNeedsInput.
	srv.pushEvent("sess-craft", "t2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-snd-1", SessionID: "sess-craft", Kind: protocol.ApprovalNetwork, Command: "curl https://example.com",
		Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return slices.Contains(app.SoundPlayer().RecentCues(), gui.SoundCueNeedsInput)
	}, "SoundCueNeedsInput recorded on approval request")

	// Non-recoverable SessionError => SoundCueAttention.
	srv.pushEvent("sess-craft", "t2", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "process crashed", nil),
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return slices.Contains(app.SoundPlayer().RecentCues(), gui.SoundCueAttention)
	}, "SoundCueAttention recorded on session error")

	// --- Part 2: Sweep EVERY newly added view for zero telemetry copy in BOTH en-US and zh-CN ---
	sweepAllViews := func(lang string) {
		assertStrictNoTelemetryCopy(t, lang+"-main-attention-approval", tt.Texts())

		// Diff Smart view (Files tab)
		if !app.RightPanelOpen() {
			if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
				t.Fatalf("open right review panel for %s sweep: %v", lang, err)
			}
			tt.Frame()
		}
		if lang == "en-US" {
			if err := tt.Click("Files (3)"); err != nil {
				t.Fatalf("click Files (3) in %s sweep: %v", lang, err)
			}
		} else {
			if err := tt.Click("文件 (3)"); err != nil {
				t.Fatalf("click 文件 (3) in %s sweep: %v", lang, err)
			}
		}
		assertStrictNoTelemetryCopy(t, lang+"-diff-smart-files", tt.Texts())

		// Editable Plan tab
		tt.Type(" pe")
		assertStrictNoTelemetryCopy(t, lang+"-editable-plan", tt.Texts())
		tt.Type(" pe") // exit edit mode

		// Settings: General, Appearance, Shortcuts & Input, Projects, Hosts & Pairing, About
		tt.Key(ui.Cmd, ui.KeyComma)
		var navPages []string
		if lang == "en-US" {
			navPages = []string{"General", "Appearance", "Shortcuts & Input", "Projects", "Hosts & Pairing", "About"}
		} else {
			navPages = []string{"通用", "外观", "快捷键与输入", "项目", "主机与配对", "关于"}
		}
		for _, page := range navPages {
			clickByRole(t, tt, ui.RoleTab, page)
			assertStrictNoTelemetryCopy(t, lang+"-settings-"+page, tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
	}

	sweepAllViews("en-US")

	// Switch to zh-CN and sweep EVERY view again.
	tt.Type(":")
	tt.Type("locale zh-CN")
	tt.Key(0, ui.KeyEnter)
	if app.EffectiveLocale() != "zh-CN" {
		t.Fatalf("expected zh-CN locale, got %q", app.EffectiveLocale())
	}
	sweepAllViews("zh-CN")

	// Switch back to en-US for Settings craft persistence checks.
	tt.Type(":")
	tt.Type("locale en-US")
	tt.Key(0, ui.KeyEnter)

	// --- Part 3: Switch all 6 themes, toggle Inset Card Shell, Sound, Approval Policy, Sidebar View, Diff Order ---
	tt.Key(ui.Cmd, ui.KeyComma)
	clickByRole(t, tt, ui.RoleTab, "Appearance")

	allSixThemes := []string{"Skein Dark", "Everforest", "Gruvbox", "Skein Light", "Dusk Dark", "Dusk Light"}
	for _, themeName := range allSixThemes {
		clickByRole(t, tt, ui.RoleRadio, themeName)
		if app.CurrentThemeName() != themeName {
			t.Fatalf("expected active theme %q, got %q", themeName, app.CurrentThemeName())
		}
	}

	// Toggle Inset Card Shell -> false.
	if !app.InsetCards() {
		t.Fatal("expected InsetCards initially true")
	}
	clickByRole(t, tt, ui.RoleSwitch, "Inset Card Shell")
	if app.InsetCards() {
		t.Fatal("expected InsetCards toggled to false")
	}

	// Switch Default Sidebar View -> Projects, Diff File Ordering -> A–Z.
	clickByRole(t, tt, ui.RoleRadio, "Projects")
	if app.SidebarView() != "projects" {
		t.Fatalf("expected SidebarView 'projects', got %q", app.SidebarView())
	}
	clickByRole(t, tt, ui.RoleRadio, "A–Z")
	if app.DiffOrderMode() != gui.DiffOrderAlpha {
		t.Fatalf("expected DiffOrderMode 'alpha', got %q", app.DiffOrderMode())
	}

	// Go to General -> toggle Notification Sounds OFF & switch Approval Policy to Ask All.
	clickByRole(t, tt, ui.RoleTab, "General")
	if !app.SoundPlayer().Config().Enabled {
		t.Fatal("expected Notification Sounds initially enabled")
	}
	clickByRole(t, tt, ui.RoleSwitch, "Notification Sounds")
	if app.SoundPlayer().Config().Enabled {
		t.Fatal("expected Notification Sounds muted after switch toggle")
	}
	clickByRole(t, tt, ui.RoleRadio, "Ask All")
	tt.Key(0, ui.KeyEscape)

	// Verify muted SoundPlayer records ZERO cues on subsequent snapshot transitions!
	app.SoundPlayer().ClearRecentCues()
	srv.pushEvent("sess-craft", "t2", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "appr-snd-1", SessionID: "sess-craft", Decision: protocol.DecisionApproveOnce, ResolvedAt: time.Now().UTC(),
	})
	srv.pushEvent("sess-craft", "turn-3", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "turn-3", Prompt: "Muted run"})
	srv.pushEvent("sess-craft", "turn-3", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: "turn-3", StopReason: "end_turn"})
	srv.pushEvent("sess-craft", "t4", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-muted-1", SessionID: "sess-craft", Kind: protocol.ApprovalCommand, Command: "go vet ./...",
		Options: []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("go vet ./...")
	}, "muted approval event synced")
	if cues := app.SoundPlayer().RecentCues(); len(cues) != 0 {
		t.Fatalf("expected 0 sound cues while muted, got %v", cues)
	}

	// --- Part 4: Verify non-clobber TOML persistence & reload into a fresh App ---
	diskBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	disk := string(diskBytes)
	for _, want := range []string{
		"# 保留用户自定义注释",
		`editor = "hx"`,
		"[daemon]",
		`loopback_listen = "127.0.0.1:49281"`,
		"[harnesses.codex]",
		`binary = "/opt/bin/codex"`,
		`theme = "Dusk Light"`,
		"inset_cards = false",
		`sidebar_view = "projects"`,
		`diff_order = "alpha"`,
		"sound_enabled = false",
		`mode = "ask_all"`,
	} {
		if !strings.Contains(disk, want) {
			t.Fatalf("persisted config.toml missing %q:\n%s", want, disk)
		}
	}

	reloadedMgr, diags, reloadErr := config.NewManager(homeDir)
	if reloadErr != nil || len(diags) != 0 {
		t.Fatalf("reloaded config.toml failed validation: err=%v diags=%+v\n%s", reloadErr, diags, disk)
	}
	if reloadedMgr.Current().Config.Approval.Mode != "ask_all" {
		t.Fatalf("reloaded Approval.Mode = %q, want 'ask_all'", reloadedMgr.Current().Config.Approval.Mode)
	}

	app2 := gui.New(gui.Options{
		Headless:  true,
		ConfigMgr: reloadedMgr,
		HomeDir:   homeDir,
	})
	defer app2.Close()

	if app2.CurrentThemeName() != "Dusk Light" {
		t.Fatalf("reloaded theme = %q, want 'Dusk Light'", app2.CurrentThemeName())
	}
	if app2.InsetCards() {
		t.Fatal("reloaded InsetCards = true, want false")
	}
	if app2.SidebarView() != "projects" {
		t.Fatalf("reloaded SidebarView = %q, want 'projects'", app2.SidebarView())
	}
	if app2.DiffOrderMode() != gui.DiffOrderAlpha {
		t.Fatalf("reloaded DiffOrderMode = %q, want 'alpha'", app2.DiffOrderMode())
	}
	if app2.SoundPlayer().Config().Enabled {
		t.Fatal("reloaded SoundPlayer.Config().Enabled = true, want false")
	}
}
