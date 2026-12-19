package gui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// reviewMockServer extends in-memory JSON-RPC 2.0 daemon simulation with
// deterministic RPC gating, error injection, delayed session publication,
// and turn.start vs turn.steer call tracking.
type reviewMockServer struct {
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
	activeSrv *pipeJSONStream

	// Call logs
	startedTurns  []protocol.StartTurnParams
	steeredCalls  []protocol.SteerTurnParams
	queuedCalls   []protocol.QueueTurnParams
	updatedPlans  []protocol.UpdatePlanParams
	archivedCalls []string

	// Deterministic hooks for in-flight locks, error banners, and delayed snapshots
	planBlockCh   chan struct{}
	planStartedCh chan struct{}
	planErr       *protocol.RPCError
	replayGate    chan struct{}

	createDelayAdd bool
	createCustomID string
}

func newReviewMockServer() *reviewMockServer {
	s := &reviewMockServer{
		hostID:    "host-rev",
		hostName:  "revbox",
		worktrees: make(map[string][]protocol.WorktreeInfo),
		approvals: make(map[string][]protocol.ApprovalRequest),
		diffs:     make(map[string]protocol.DiffUpdatedPayload),
	}
	s.seq.Store(1)
	return s
}

func (s *reviewMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *reviewMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *reviewMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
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

func (s *reviewMockServer) serve(st *pipeJSONStream) {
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
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-rev",
				HostID:        s.hostID,
				HostName:      s.hostName,
				CurrentSeq:    s.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			s.mu.Lock()
			gate := s.replayGate
			s.mu.Unlock()
			if gate != nil {
				<-gate
			}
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
		case protocol.MethodSessionArchive:
			var p struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.archivedCalls = append(s.archivedCalls, p.SessionID)
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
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
		case protocol.MethodTurnStart:
			var p protocol.StartTurnParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.startedTurns = append(s.startedTurns, p)
			s.mu.Unlock()
			sendOK(map[string]any{"turn_id": "turn-start-1"})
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
		case protocol.MethodPlanUpdate:
			var p protocol.UpdatePlanParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.updatedPlans = append(s.updatedPlans, p)
			blockCh := s.planBlockCh
			startedCh := s.planStartedCh
			planErr := s.planErr
			s.mu.Unlock()
			if startedCh != nil {
				select {
				case startedCh <- struct{}{}:
				default:
				}
			}
			// Handle in a goroutine if gated so other RPCs/notifications aren't blocked.
			replyPlan := func() {
				if blockCh != nil {
					<-blockCh
				}
				if planErr != nil {
					sendErr(planErr)
					return
				}
				sendOK(protocol.PlanUpdatedPayload{Steps: p.Steps})
				go s.pushEvent(p.SessionID, "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
					Steps: p.Steps,
				})
			}
			if blockCh != nil {
				go replyPlan()
			} else {
				replyPlan()
			}
		case protocol.MethodSessionCreate:
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			delayAdd := s.createDelayAdd
			customID := s.createCustomID
			s.mu.Unlock()
			id := customID
			if id == "" {
				id = "sess-created-rev"
			}
			title := strings.TrimSpace(p.Title)
			if title == "" {
				title = "New thread"
			}
			created := protocol.Session{
				ID:         id,
				ProjectID:  p.ProjectID,
				HostID:     s.hostID,
				WorktreeID: p.WorktreeID,
				Title:      title,
				Harness:    p.Harness,
				Model:      p.Model,
				AccessMode: p.AccessMode,
				Status:     protocol.SessionIdle,
				Capabilities: protocol.Capabilities{
					CanSteer:            true,
					SupportsModelSwitch: true,
					SupportsCancel:      true,
				},
				CreatedAt: time.Now().UTC(),
				UpdatedAt: time.Now().UTC(),
			}
			if !delayAdd {
				s.mu.Lock()
				s.sessions = append(s.sessions, created)
				s.mu.Unlock()
			}
			sendOK(created)
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func connectReviewPool(t *testing.T, srv *reviewMockServer) *client.Pool {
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
	}, "tok-rev"); err != nil {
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

func assertRectInside(t *testing.T, label string, inner, outer ui.Rect) {
	t.Helper()
	const eps float32 = 0.5
	if inner.W <= 0 || inner.H <= 0 {
		t.Fatalf("[%s] expected non-empty bounds, got %+v", label, inner)
	}
	if inner.X < outer.X-eps || inner.Y < outer.Y-eps ||
		inner.X+inner.W > outer.X+outer.W+eps || inner.Y+inner.H > outer.Y+outer.H+eps {
		t.Fatalf("[%s] rect %+v overflows container %+v", label, inner, outer)
	}
}

func requireAccess(t *testing.T, tt *ui.Tester, role ui.AccessRole, name string) ui.AccessInfo {
	t.Helper()
	acc, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("missing accessibility node role=%v name=%q; all=%+v", role, name, tt.AccessAll())
	}
	return acc
}

func splitDividerBounds(t *testing.T, tt *ui.Tester) []ui.Rect {
	t.Helper()
	var divs []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Name == "Divider" && a.Bounds.W > 0 && a.Bounds.H > 0 {
			divs = append(divs, a.Bounds)
		}
	}
	slices.SortFunc(divs, func(a, b ui.Rect) int {
		switch {
		case a.X < b.X:
			return -1
		case a.X > b.X:
			return 1
		default:
			return 0
		}
	})
	return divs
}

// -----------------------------------------------------------------------------
// P1-1 & P1-3: Zero horizontal clipping across all 3 panes at 920x580 + enterHint
// -----------------------------------------------------------------------------
func TestMinWindow920x580ZeroHorizontalClippingAcrossShell(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-clip", HostID: srv.hostID, Name: "clipcheck", RootPath: "/ws/clip", DefaultBranch: "main"},
	}
	srv.worktrees["proj-clip"] = []protocol.WorktreeInfo{
		{ID: "wt-clip", ProjectID: "proj-clip", Name: "feat-clip", Path: "/ws/clip", Branch: "feat/clip-bounds"},
	}
	longTitle := "Extremely Long Thread Title For Minimum Window Horizontal Layout Clipping Regression Audit"
	srv.sessions = []protocol.Session{
		{
			ID: "sess-clip-steer", ProjectID: "proj-clip", HostID: srv.hostID, WorktreeID: "wt-clip",
			Title: longTitle, Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Additions: 42, Deletions: 9,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsModelSwitch: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/clip", WorktreePath: "/ws/clip", Branch: "feat/clip-bounds",
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "sess-clip-nosteer", ProjectID: "proj-clip", HostID: srv.hostID, WorktreeID: "wt-clip",
			Title: "Running No-Steer Compact Check", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{CanSteer: false, SupportsModelSwitch: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/clip", WorktreePath: "/ws/clip", Branch: "feat/clip-bounds",
			},
			CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}

	pool := connectReviewPool(t, srv)
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "u-clip-1",
		Role:      protocol.RoleUser,
		Content:   "Audit narrow viewport activity layout bounds.",
	})
	longLivePath := "packages/extremely-long-monorepo-workspace-segment/internal/deeply/nested/timeline_activity_overflow_regression_guard_live_file.go"
	longDetailPath := "packages/extremely-long-monorepo-workspace-segment/internal/deeply/nested/second_super_long_path_component_for_pill_truncation_audit.go"
	longSubagentTitle := "Deep Architecture Reviewer Examining Extremely Long Narrow Viewport Subagent Chip Middle Truncation Bounds"
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-clip-live",
		Name:       "bash",
		Kind:       "execute",
		Input:      json.RawMessage(`{"command":"go test -v ./apps/desktop/internal/gui/..."}`),
		Locations:  []protocol.FileLocation{{Path: longLivePath, StartLine: 142, EndLine: 289}},
		Status:     "running",
	})
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-clip-read",
		Name:       "read_file",
		Kind:       "read",
		Input:      json.RawMessage(`{"path":"` + longDetailPath + `"}`),
		Locations:  []protocol.FileLocation{{Path: longDetailPath, StartLine: 10, EndLine: 88}},
		Status:     "running",
	})
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-clip-read",
		Status:      "done",
		OutputDelta: "package gui\n// long path audit detail output",
	})
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-clip-subagent",
		TurnID:  "t1",
		Kind:    "subagent",
		Title:   longSubagentTitle,
		Status:  "done",
	})
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "a-clip-1",
		Role:      protocol.RoleAssistant,
		Content:   "Verified narrow viewport activity summary and detail bounds.",
	})
	srv.pushEvent("sess-clip-steer", "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "p1", Title: "Audit sidebar header", Status: "done"},
			{ID: "p2", Title: "Audit chat header and composer", Status: "in_progress"},
		},
	})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	// Mount at minimum 920x580 with ALL 3 panes open (sidebarOpen=true, rightPanelOpen=true).
	tt := ui.NewTester(app.View, 920, 580)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText(longTitle) && tt.HasText("Plan · 1/2") && tt.HasText("Ran 1 command and used 1 tool")
	}, "running session with long title, plan, and activity summary synced")

	// Open Editable Plan in right panel so Send Revised Plan + Cancel + Done all render.
	tt.Type(" pe")
	if !tt.HasText("Send Revised Plan") || !tt.HasText("Cancel") || !tt.HasText("Done") {
		t.Fatalf("expected Editable Plan header buttons rendered; texts=%v", tt.Texts())
	}

	// Type draft so Queue and Steer ↵ are active.
	tt.Type("i")
	tt.Type("Draft for 920x580")
	tt.Key(0, ui.KeyEscape)

	divs := splitDividerBounds(t, tt)
	if len(divs) < 2 {
		t.Fatalf("expected 2 split dividers with all 3 panes open, got %d (%+v)", len(divs), divs)
	}
	sidebarRect := ui.Rect{X: 0, Y: 0, W: divs[0].X, H: 580}
	centerRect := ui.Rect{X: divs[0].X + divs[0].W, Y: 0, W: divs[1].X - (divs[0].X + divs[0].W), H: 580}
	rightRect := ui.Rect{X: divs[1].X + divs[1].W, Y: 0, W: 920 - (divs[1].X + divs[1].W), H: 580}

	// 1) Sidebar header buttons (btn-collapse-sidebar, +, picker) strictly inside sidebar bounds.
	collapseBtn := requireAccess(t, tt, ui.RoleButton, "Toggle sidebar")
	openProjBtn := requireAccess(t, tt, ui.RoleButton, "Open project")
	pickerBtn := requireAccess(t, tt, ui.RoleButton, "Picker")
	assertRectInside(t, "btn-collapse-sidebar inside sidebar", collapseBtn.Bounds, sidebarRect)
	assertRectInside(t, "btn-sidebar-open-project inside sidebar", openProjBtn.Bounds, sidebarRect)
	assertRectInside(t, "btn-open-picker inside sidebar", pickerBtn.Bounds, sidebarRect)

	// 2) Chat header title has W > 20 and right-side header buttons stay inside center card bounds.
	titleRect, okTitle := tt.Find(longTitle)
	if !okTitle {
		t.Fatalf("could not locate thread title in layout; texts=%v", tt.Texts())
	}
	// EditableText in chat header sits inside centerRect (note sidebar also has the title text;
	// check the Accessibility or find the title inside centerRect!).
	var headerTitleRect ui.Rect
	foundHeaderTitle := false
	for _, a := range tt.AccessAll() {
		if (a.Name == longTitle || a.Value == longTitle) && a.Bounds.X >= centerRect.X-1 && a.Bounds.X < centerRect.X+centerRect.W {
			headerTitleRect = a.Bounds
			foundHeaderTitle = true
			break
		}
	}
	if !foundHeaderTitle && titleRect.X >= centerRect.X-1 && titleRect.X < centerRect.X+centerRect.W {
		headerTitleRect = titleRect
		foundHeaderTitle = true
	}
	if !foundHeaderTitle {
		// Fall back to searching any non-button element in the top 48px of centerRect.
		for _, a := range tt.AccessAll() {
			if a.Bounds.X >= centerRect.X-1 && a.Bounds.X+a.Bounds.W <= centerRect.X+centerRect.W+1 &&
				a.Bounds.Y >= 0 && a.Bounds.Y < 56 && strings.Contains(a.Name+a.Value, "Extremely Long") {
				headerTitleRect = a.Bounds
				foundHeaderTitle = true
				break
			}
		}
	}
	if !foundHeaderTitle {
		t.Fatalf("could not find chat header title bounds inside centerRect %+v; access=%+v", centerRect, tt.AccessAll())
	}
	if headerTitleRect.W <= 20 {
		t.Fatalf("chat header title squashed: W=%.1f <= 20 (bounds=%+v)", headerTitleRect.W, headerTitleRect)
	}
	assertRectInside(t, "chat header title inside center", headerTitleRect, centerRect)

	toggleRightBtn := requireAccess(t, tt, ui.RoleButton, "Toggle review panel")
	toggleTermBtn := requireAccess(t, tt, ui.RoleButton, "Toggle terminal drawer")
	if _, ok := tt.AccessByRole(ui.RoleButton, "Open in nvim"); ok {
		t.Fatal("expected Open in nvim header button to be removed")
	}
	commitSummaryBtn := requireAccess(t, tt, ui.RoleButton, "Commit")
	assertRectInside(t, "btn-toggle-right inside center", toggleRightBtn.Bounds, centerRect)
	assertRectInside(t, "btn-toggle-terminal inside center", toggleTermBtn.Bounds, centerRect)
	assertRectInside(t, "btn-commit-summary inside center", commitSummaryBtn.Bounds, centerRect)

	// 3) Plan header action buttons stay strictly inside right-panel bounds (X+W <= 920).
	planSendBtn := requireAccess(t, tt, ui.RoleButton, "Send Revised Plan")
	planCancelBtn := requireAccess(t, tt, ui.RoleButton, "Cancel")
	planDoneBtn := requireAccess(t, tt, ui.RoleButton, "Done")
	assertRectInside(t, "btn-plan-send-revised inside right panel", planSendBtn.Bounds, rightRect)
	assertRectInside(t, "btn-plan-cancel inside right panel", planCancelBtn.Bounds, rightRect)
	assertRectInside(t, "btn-plan-edit-toggle inside right panel", planDoneBtn.Bounds, rightRect)

	// 3b) P1-2: Compact activity summary bar (with inline live preview), long-titled colleague card,
	// and expanded detail drawer (including tc-file pill & 1-tap Copy) must all stay inside centerRect at 920x580.
	activitySummaryBtn := requireAccess(t, tt, ui.RoleButton, "Expand activity details: Ran 1 command and used 1 tool")
	assertRectInside(t, "activity summary bar inside center at 920x580", activitySummaryBtn.Bounds, centerRect)
	if inlinePreviewRect, okPreview := tt.Find("· go test -v ./apps/desktop/internal/gui/..."); okPreview {
		if inlinePreviewRect.W > 0 {
			assertRectInside(t, "inline active preview inside center at 920x580", inlinePreviewRect, centerRect)
		}
	} else {
		t.Fatalf("expected inline active preview inside folded summary bar at 920x580; texts=%v", tt.Texts())
	}

	colleagueCardBtn := requireAccess(t, tt, ui.RoleButton, "Deep Architecture Reviewer Examining Ex…")
	assertRectInside(t, "long colleague card inside center at 920x580", colleagueCardBtn.Bounds, centerRect)
	if tt.HasText("🤖") {
		t.Fatalf("expected zero robot emoji in colleague card at 920x580; texts=%v", tt.Texts())
	}

	// Click collapsed summary bar -> expands activity panel; then click running command row -> opens detail drawer.
	tt.ClickAt(ui.Point{X: activitySummaryBtn.Bounds.X + activitySummaryBtn.Bounds.W/2, Y: activitySummaryBtn.Bounds.Y + activitySummaryBtn.Bounds.H/2})
	expandedCmdRow := requireAccess(t, tt, ui.RoleButton, "go test -v ./apps/desktop/internal/gui/...")
	tt.ClickAt(ui.Point{X: expandedCmdRow.Bounds.X + expandedCmdRow.Bounds.W/2, Y: expandedCmdRow.Bounds.Y + expandedCmdRow.Bounds.H/2})
	// At minimum 920x580 height with 15px session typography and Plan/Composer docks,
	// FollowEnd can pin the expanded message below the summary bar; scroll up within the
	// timeline log so the summary bar and expanded detail drawer are in-viewport for bounds auditing.
	if logAcc, ok := tt.AccessByRole(ui.RoleLog, ""); ok && logAcc.Bounds.W > 0 && logAcc.Bounds.H > 0 {
		tt.Scroll(ui.Point{X: logAcc.Bounds.X + logAcc.Bounds.W/2, Y: logAcc.Bounds.Y + logAcc.Bounds.H/2}, 0, -110)
	}
	expandedSummaryBtn := requireAccess(t, tt, ui.RoleButton, "Collapse activity details: Ran 1 command and used 1 tool")
	assertRectInside(t, "expanded activity summary bar inside center at 920x580", expandedSummaryBtn.Bounds, centerRect)
	expandedCmdRow = requireAccess(t, tt, ui.RoleButton, "go test -v ./apps/desktop/internal/gui/...")
	assertRectInside(t, "expanded command row inside center at 920x580", expandedCmdRow.Bounds, centerRect)
	expandedReadRow := requireAccess(t, tt, ui.RoleButton, "read_file")
	assertRectInside(t, "expanded read_file row inside center at 920x580", expandedReadRow.Bounds, centerRect)
	if expandedLocRect, okLoc := tt.Find("second_super_long_path_component_for_pill_truncation_audit.go:L10"); okLoc {
		assertRectInside(t, "expanded read_file locText inside center at 920x580", expandedLocRect, centerRect)
	}
	if filePillRect, okPill := tt.Find(longLivePath + ":L142-L289"); okPill {
		assertRectInside(t, "tc-file pill inside center at 920x580", filePillRect, centerRect)
	} else {
		t.Fatalf("expected tc-file pill %q in expanded detail drawer at 920x580; texts=%v", longLivePath+":L142-L289", tt.Texts())
	}
	copyDetailBtn := requireAccess(t, tt, ui.RoleButton, "Copy")
	assertRectInside(t, "activity detail Copy button inside center at 920x580", copyDetailBtn.Bounds, centerRect)

	// Collapse activity panel back before composer checks so viewport stays clean.
	tt.ClickAt(ui.Point{X: expandedSummaryBtn.Bounds.X + expandedSummaryBtn.Bounds.W/2, Y: expandedSummaryBtn.Bounds.Y + expandedSummaryBtn.Bounds.H/2})

	// 4) Composer 4-verb buttons stay inside chat-composer & center bounds, and enterHint responsiveness.
	composerInput := requireAccess(t, tt, ui.RoleTextField, "Send")
	assertRectInside(t, "composer-input inside center", composerInput.Bounds, centerRect)
	// Composer card has 14px horizontal padding around composer-input; verify action buttons fit inside composer horizontal envelope & centerRect.
	composerHorizEnvelope := ui.Rect{
		X: max(centerRect.X, composerInput.Bounds.X-16),
		Y: centerRect.Y,
		W: min(centerRect.X+centerRect.W, composerInput.Bounds.X+composerInput.Bounds.W+16) - max(centerRect.X, composerInput.Bounds.X-16),
		H: centerRect.H,
	}
	// Empty draft while running shows the single circular Stop button.
	stopBtn := requireAccess(t, tt, ui.RoleButton, "Stop")
	assertRectInside(t, "btn-stop-turn inside center", stopBtn.Bounds, centerRect)
	assertRectInside(t, "btn-stop-turn inside composer", stopBtn.Bounds, composerHorizEnvelope)

	// Typing a draft while running + CanSteer=true reveals Stop + Queue + Steer inside composer bounds.
	tt.Type("i")
	tt.Type("Steer or queue check")
	tt.Key(0, ui.KeyEscape)
	stopBtn = requireAccess(t, tt, ui.RoleButton, "Stop")
	queueBtn := requireAccess(t, tt, ui.RoleButton, "Queue")
	steerBtn := requireAccess(t, tt, ui.RoleButton, "Steer")
	assertRectInside(t, "btn-stop-turn inside center", stopBtn.Bounds, centerRect)
	assertRectInside(t, "btn-queue-turn inside center", queueBtn.Bounds, centerRect)
	assertRectInside(t, "btn-send-turn inside center", steerBtn.Bounds, centerRect)
	assertRectInside(t, "btn-stop-turn inside composer", stopBtn.Bounds, composerHorizEnvelope)
	assertRectInside(t, "btn-queue-turn inside composer", queueBtn.Bounds, composerHorizEnvelope)
	assertRectInside(t, "btn-send-turn inside composer", steerBtn.Bounds, composerHorizEnvelope)

	// S6: running threads hide the bottom enterHint at all widths.
	hasRunningEnterHint := func() bool {
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, "Enter to send") || strings.Contains(txt, "Enter steers") {
				return true
			}
		}
		return false
	}
	if hasRunningEnterHint() {
		t.Fatalf("expected enterHint hidden while running at 920x580; texts=%v", tt.Texts())
	}
	tt.Resize(1380, 860)
	if hasRunningEnterHint() {
		t.Fatalf("expected enterHint hidden while running at 1380x860; texts=%v", tt.Texts())
	}
	tt.Resize(1440, 900)
	if hasRunningEnterHint() {
		t.Fatalf("expected enterHint hidden while running at 1440x900; texts=%v", tt.Texts())
	}

	// 5) At 920x580 on running && !canSteer thread: secondary Stop circle + enabled primary Queue pill (no disabled Steer) stay inside bounds and auto-queue.
	tt.Resize(920, 580)
	if err := tt.Click("Running No-Steer Compact Check"); err != nil {
		t.Fatalf("select no-steer thread: %v", err)
	}
	tt.Type("i")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Queue while steer unsupported")
	tt.Key(0, ui.KeyEscape)

	if _, hasSteer := tt.AccessByRole(ui.RoleButton, "Steer"); hasSteer {
		t.Fatalf("expected Steer button omitted when running && !canSteer (primary pill becomes Queue)")
	}
	stopNoSteer := requireAccess(t, tt, ui.RoleButton, "Stop")
	queueNoSteer := requireAccess(t, tt, ui.RoleButton, "Queue")
	if queueNoSteer.Disabled {
		t.Fatalf("expected btn-queue-turn enabled when running && !canSteer: %+v", queueNoSteer)
	}
	if !strings.Contains(queueNoSteer.Description, "automatically steers after this turn") || !strings.Contains(queueNoSteer.Description, "↵") {
		t.Fatalf("expected auto-steer tooltip with dynamic keycap on Queue pill, got %q", queueNoSteer.Description)
	}
	if autoHintRect, okHint := tt.Find("Auto-steers after this turn"); !okHint {
		t.Fatalf("expected muted 'Auto-steers after this turn' cue while typing draft on !canSteer at 920x580; texts=%v", tt.Texts())
	} else {
		assertRectInside(t, "no-steer composer auto-steer hint inside center", autoHintRect, centerRect)
		assertRectInside(t, "no-steer composer auto-steer hint inside composer", autoHintRect, composerHorizEnvelope)
	}
	assertRectInside(t, "no-steer btn-stop-turn inside center", stopNoSteer.Bounds, centerRect)
	assertRectInside(t, "no-steer btn-queue-turn inside center", queueNoSteer.Bounds, centerRect)
	assertRectInside(t, "no-steer btn-stop-turn inside composer", stopNoSteer.Bounds, composerHorizEnvelope)
	assertRectInside(t, "no-steer btn-queue-turn inside composer", queueNoSteer.Bounds, composerHorizEnvelope)
	tt.ClickAt(ui.Point{X: queueNoSteer.Bounds.X + queueNoSteer.Bounds.W/2, Y: queueNoSteer.Bounds.Y + queueNoSteer.Bounds.H/2})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (1)") && tt.HasText("Auto-steers after this turn") && tt.HasText("#1") && tt.HasText("Queue while steer unsupported")
	}, "Queue button auto-queues with #1 numbering when running && !canSteer at 920x580")
	if tt.HasText("does not support mid-turn steering") {
		t.Fatalf("unexpected unsupported-steer text at 920x580; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); ok {
		t.Fatalf("expected no disabled Steer now button on !canSteer Queue Tray at 920x580")
	}
	removeBtn := requireAccess(t, tt, ui.RoleButton, "Remove")
	assertRectInside(t, "queue tray Remove inside center at 920x580", removeBtn.Bounds, centerRect)
}

// -----------------------------------------------------------------------------
// P1-5: Responsive panel widths clamp on narrow resize and restore losslessly
// -----------------------------------------------------------------------------
func TestResponsivePanelWidthsRestoreLosslesslyAfterNarrowResize(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	cfgBody := `
language = "en-US"
[layout]
sidebar_width = 280
right_panel_width = 480
`
	if err := os.WriteFile(cfgPath, []byte(cfgBody), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	// 1. Start at 1440x900 with right panel opened: effective widths match preferred custom widths (280 / 480).
	tt := ui.NewTester(app.View, 1440, 900)
	if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("open right panel: %v", err)
	}
	tt.Frame()
	if app.PreferredSidebarWidth() != 280 || app.PreferredRightPanelWidth() != 480 {
		t.Fatalf("loaded preferred widths = (%.0f, %.0f), want (280, 480)",
			app.PreferredSidebarWidth(), app.PreferredRightPanelWidth())
	}
	if app.SidebarWidth() != 280 || app.RightPanelWidth() != 480 {
		t.Fatalf("1440x900 effective widths = (%.0f, %.0f), want (280, 480)",
			app.SidebarWidth(), app.RightPanelWidth())
	}

	// 2. Shrink to 920x580: effective widths clamp cleanly, preferred widths stay untouched!
	tt.Resize(920, 580)
	tt.Frame()
	if app.SidebarWidth() > 200 {
		t.Fatalf("920x580 effective SidebarWidth = %.0f, want <= 200", app.SidebarWidth())
	}
	if app.RightPanelWidth() >= 480 {
		t.Fatalf("920x580 effective RightPanelWidth = %.0f, want < 480", app.RightPanelWidth())
	}
	if app.PreferredSidebarWidth() != 280 {
		t.Fatalf("narrow resize clobbered PreferredSidebarWidth = %.0f, want 280", app.PreferredSidebarWidth())
	}
	if app.PreferredRightPanelWidth() != 480 {
		t.Fatalf("narrow resize clobbered PreferredRightPanelWidth = %.0f, want 480", app.PreferredRightPanelWidth())
	}

	// 3. Widen back to 1440x900: effective widths restore losslessly to 280 / 480!
	tt.Resize(1440, 900)
	tt.Frame()
	if app.SidebarWidth() != 280 || app.RightPanelWidth() != 480 {
		t.Fatalf("widened 1440x900 effective widths = (%.0f, %.0f), want (280, 480)",
			app.SidebarWidth(), app.RightPanelWidth())
	}
	if app.PreferredSidebarWidth() != 280 || app.PreferredRightPanelWidth() != 480 {
		t.Fatalf("widened 1440x900 preferred widths = (%.0f, %.0f), want (280, 480)",
			app.PreferredSidebarWidth(), app.PreferredRightPanelWidth())
	}
}

// -----------------------------------------------------------------------------
// P1-4 & Non-Visual Bug #1: Editable Plan Cancel, Delete, Unsent badge,
// in-flight lock, tray Edit shortcut, localized status tooltips, blur-to-NORMAL
// -----------------------------------------------------------------------------
func TestEditablePlanCancelDeleteUnsentBadgeInFlightLockAndTrayShortcut(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-p", HostID: srv.hostID, Name: "planproj", RootPath: "/ws/planproj", DefaultBranch: "main"},
	}
	srv.worktrees["proj-p"] = []protocol.WorktreeInfo{
		{ID: "wt-p", ProjectID: "proj-p", Name: "main", Path: "/ws/planproj", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-plan", ProjectID: "proj-p", HostID: srv.hostID, WorktreeID: "wt-p",
			Title: "Editable Plan Verification", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
	}

	pool := connectReviewPool(t, srv)
	srv.pushEvent("sess-plan", "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "s1", Title: "Pending step alpha", Status: "pending"},
			{ID: "s2", Title: "In-progress step beta", Status: "in_progress"},
			{ID: "s3", Title: "Done step gamma", Status: "done"},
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
		return tt.HasText("Plan · 1/3 · In-progress step beta")
	}, "initial 3-step plan tray rendered")

	// 1. Click btn-plan-tray-edit ("Edit") from main timeline Plan Tray -> opens right panel Plan tab in edit mode.
	if err := tt.Click("Edit"); err != nil {
		t.Fatalf("click btn-plan-tray-edit ('Edit'): %v", err)
	}
	if !tt.HasText("Cancel") || !tt.HasText("Done") || !tt.HasText("Send Revised Plan") {
		t.Fatalf("expected Plan tab open in edit mode after clicking tray Edit; texts=%v", tt.Texts())
	}

	// 2. Verify localized status tooltips in en-US (Pending / In Progress / Done).
	assertStatusTooltips := func(wantPending, wantInProg, wantDone string) {
		t.Helper()
		pAcc := requireAccess(t, tt, ui.RoleButton, "○")
		ipAcc := requireAccess(t, tt, ui.RoleButton, "◎")
		dAcc := requireAccess(t, tt, ui.RoleButton, "✓")
		if pAcc.Description != wantPending {
			t.Fatalf("pending status tooltip = %q, want %q", pAcc.Description, wantPending)
		}
		if ipAcc.Description != wantInProg {
			t.Fatalf("in_progress status tooltip = %q, want %q", ipAcc.Description, wantInProg)
		}
		if dAcc.Description != wantDone {
			t.Fatalf("done status tooltip = %q, want %q", dAcc.Description, wantDone)
		}
	}
	assertStatusTooltips("Pending", "In Progress", "Done")

	// 3. Focus plan step input -> enters INSERT; edit it; click outside -> blur returns to NORMAL!
	clickByRole(t, tt, ui.RoleTextField, "In-progress step beta")
	if app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected ModeInsert when focusing plan step input, got %s", app.Vim().Mode())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Temporarily edited beta")

	// Click outside on the Plan header summary (non-timeline) to exercise panels.go blur-to-NORMAL directly!
	planHdrRect, okHdr := tt.Find("Plan · 1/3")
	if !okHdr {
		t.Fatalf("could not locate Plan header text; texts=%v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: planHdrRect.X + planHdrRect.W/2, Y: planHdrRect.Y + planHdrRect.H/2})
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected blur from plan step input to return to ModeNormal/CtxDiff, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 4. Delete step 0 via btn-plan-delete-0 ("Delete step"), then click Cancel -> restores original 3 steps cleanly!
	clickByRole(t, tt, ui.RoleButton, "Delete step")
	if tt.HasText("Pending step alpha") {
		t.Fatal("expected step 0 deleted from edit view")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click btn-plan-cancel: %v", err)
	}
	for _, orig := range []string{"Pending step alpha", "In-progress step beta", "Done step gamma"} {
		if !tt.HasText(orig) {
			t.Fatalf("Cancel did not restore original plan step %q; texts=%v", orig, tt.Texts())
		}
	}
	if tt.HasText("Unsent") || tt.HasText("Temporarily edited beta") {
		t.Fatalf("Cancel left dirty state behind; texts=%v", tt.Texts())
	}

	// 5. Verify zh-CN localized status tooltips (待处理 / 进行中 / 已完成).
	tt.Type(":")
	tt.Type("locale zh-CN")
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("编辑计划"); err != nil {
		t.Fatalf("click 编辑计划 in zh-CN: %v", err)
	}
	assertStatusTooltips("待处理", "进行中", "已完成")

	// Delete step 0 in zh-CN, click Done ("完成编辑") -> verify plan-unsent-badge ("未发送")!
	clickByRole(t, tt, ui.RoleButton, "删除步骤")
	if err := tt.Click("完成编辑"); err != nil {
		t.Fatalf("click 完成编辑 in zh-CN: %v", err)
	}
	if !tt.HasText("未发送") {
		t.Fatalf("expected zh-CN plan-unsent-badge '未发送' after deleting step & clicking Done; texts=%v", tt.Texts())
	}

	// 6a. Gated plan.update RPC in zh-CN: rapid double click sends ONLY ONE RPC and shows disabled "发送中…".
	srv.mu.Lock()
	srv.planBlockCh = make(chan struct{})
	srv.planStartedCh = make(chan struct{}, 4)
	srv.mu.Unlock()

	sendBtnZH := requireAccess(t, tt, ui.RoleButton, "发送修订计划")
	if err := tt.Click("发送修订计划"); err != nil {
		t.Fatalf("first click 发送修订计划: %v", err)
	}
	select {
	case <-srv.planStartedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first plan.update RPC (zh-CN)")
	}
	tt.Frame()

	sendingZH := requireAccess(t, tt, ui.RoleButton, "发送中…")
	if !sendingZH.Disabled {
		t.Fatalf("expected '发送中…' disabled while plan.update in flight: %+v", sendingZH)
	}
	// Attempt second rapid click on the same coordinates while RPC is blocked.
	tt.ClickAt(ui.Point{X: sendBtnZH.Bounds.X + sendBtnZH.Bounds.W/2, Y: sendBtnZH.Bounds.Y + sendBtnZH.Bounds.H/2})
	tt.Frame()
	srv.mu.Lock()
	callsDuringLockZH := len(srv.updatedPlans)
	srv.mu.Unlock()
	if callsDuringLockZH != 1 {
		t.Fatalf("in-flight lock failed (zh-CN): expected 1 plan.update RPC, got %d", callsDuringLockZH)
	}

	close(srv.planBlockCh)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("已保存修订计划并发送给 Agent。") && !tt.HasText("发送中…") && !tt.HasText("未发送")
	}, "zh-CN plan.update completed, lock cleared, toast shown")

	// 6b. Switch back to en-US, re-enter edit mode, delete another step, click Done -> "Unsent" badge,
	//     and verify gated en-US "Sending…" + double-click lock + completion toast.
	tt.Type(":")
	tt.Type("locale en-US")
	tt.Key(0, ui.KeyEnter)

	if err := tt.Click("Edit Plan"); err != nil {
		t.Fatalf("click Edit Plan in en-US: %v", err)
	}
	clickByRole(t, tt, ui.RoleButton, "Delete step")
	if err := tt.Click("Done"); err != nil {
		t.Fatalf("click Done in en-US: %v", err)
	}
	if !tt.HasText("Unsent") {
		t.Fatalf("expected en-US plan-unsent-badge 'Unsent'; texts=%v", tt.Texts())
	}

	srv.mu.Lock()
	srv.planBlockCh = make(chan struct{})
	srv.planStartedCh = make(chan struct{}, 4)
	beforeEN := len(srv.updatedPlans)
	srv.mu.Unlock()

	sendBtnEN := requireAccess(t, tt, ui.RoleButton, "Send Revised Plan")
	if err := tt.Click("Send Revised Plan"); err != nil {
		t.Fatalf("first click Send Revised Plan: %v", err)
	}
	select {
	case <-srv.planStartedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for plan.update RPC (en-US)")
	}
	tt.Frame()

	sendingEN := requireAccess(t, tt, ui.RoleButton, "Sending…")
	if !sendingEN.Disabled {
		t.Fatalf("expected 'Sending…' disabled while plan.update in flight: %+v", sendingEN)
	}
	// Second rapid click while blocked must NOT fire a duplicate RPC.
	tt.ClickAt(ui.Point{X: sendBtnEN.Bounds.X + sendBtnEN.Bounds.W/2, Y: sendBtnEN.Bounds.Y + sendBtnEN.Bounds.H/2})
	tt.Frame()
	srv.mu.Lock()
	afterSecondClickEN := len(srv.updatedPlans)
	srv.mu.Unlock()
	if afterSecondClickEN != beforeEN+1 {
		t.Fatalf("in-flight lock failed (en-US): expected %d plan.update RPCs, got %d", beforeEN+1, afterSecondClickEN)
	}

	close(srv.planBlockCh)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Revised plan saved and sent to agent.") && !tt.HasText("Sending…") && !tt.HasText("Unsent")
	}, "en-US plan.update completed, lock cleared, toast shown")
}

// -----------------------------------------------------------------------------
// Non-Visual Bug #2: Live-pool new thread delayed snapshot preserves active thread
// without resetting to index 0, then auto-switches once target thread arrives
// -----------------------------------------------------------------------------
func TestLivePoolNewThreadDelayedSnapshotPreservesTargetThread(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-del", HostID: srv.hostID, Name: "delayproj", RootPath: "/ws/delay", DefaultBranch: "main"},
	}
	srv.worktrees["proj-del"] = []protocol.WorktreeInfo{
		{ID: "wt-del", ProjectID: "proj-del", Name: "main", Path: "/ws/delay", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-0", ProjectID: "proj-del", HostID: srv.hostID, WorktreeID: "wt-del",
			Title: "Index Zero Session", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
		{
			ID: "sess-1", ProjectID: "proj-del", HostID: srv.hostID, WorktreeID: "wt-del",
			Title: "Index One Source Session", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}
	srv.createDelayAdd = true
	srv.createCustomID = "sess-created-delayed"

	pool := connectReviewPool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Index Zero Session") && tt.HasText("Index One Source Session")
	}, "both initial sessions rendered")

	// Select index 1 (sess-1), NOT index 0 (sess-0).
	if err := tt.Click("Index One Source Session"); err != nil {
		t.Fatalf("select sess-1: %v", err)
	}
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("expected ActiveTarget='sess-1', got %q", app.Vim().ActiveTarget())
	}

	// Create a new thread; mock server returns sess-created-delayed BEFORE adding it to srv.sessions.
	if err := app.Vim().Registry().Execute(vim.ActionNewThread, nil); err != nil {
		t.Fatalf("execute ActionNewThread: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := pool.Snapshot().Sessions["sess-created-delayed"]; ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := pool.Snapshot().Sessions["sess-created-delayed"]; !ok {
		t.Fatal("timed out waiting for session.create RPC response")
	}

	// Simulate delayed snapshot visibility where pool.Snapshot() does not contain sess-created-delayed yet.
	if err := pool.ArchiveSession(context.Background(), srv.hostID, "sess-created-delayed", true); err != nil {
		t.Fatalf("simulate delayed snapshot absence: %v", err)
	}
	if _, stillThere := pool.Snapshot().Sessions["sess-created-delayed"]; stillThere {
		t.Fatal("expected sess-created-delayed absent from snapshot during delayed window")
	}

	// Intermediate syncFromPool ticks must NOT reset active selection to index 0 (sess-0)!
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("intermediate sync reset active selection to %q (wanted 'sess-1', never 'sess-0')", app.Vim().ActiveTarget())
	}
	app.SyncFromPool()
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("second intermediate syncFromPool reset active selection to %q, want 'sess-1'", app.Vim().ActiveTarget())
	}
	srv.pushEvent("sess-0", "t-bg", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-bg", Role: protocol.RoleAssistant, Content: "Background update on index 0",
	})
	tt.Frame()
	app.SyncFromPool()
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("unrelated event on sess-0 caused reset to %q while awaiting new thread target", app.Vim().ActiveTarget())
	}

	// Now publish sess-created-delayed into srv.sessions and sync pool -> app auto-switches to it!
	newSess := protocol.Session{
		ID:           "sess-created-delayed",
		ProjectID:    "proj-del",
		HostID:       srv.hostID,
		WorktreeID:   "wt-del",
		Title:        "Delayed Created Thread",
		Harness:      protocol.HarnessCodex,
		Status:       protocol.SessionIdle,
		Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	srv.mu.Lock()
	srv.sessions = append(srv.sessions, newSess)
	srv.mu.Unlock()
	if _, err := pool.ListSessions(context.Background(), srv.hostID, "proj-del", false); err != nil {
		t.Fatalf("pool.ListSessions with newly published thread: %v", err)
	}

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.Vim().ActiveTarget() == "sess-created-delayed" && tt.HasText("Delayed Created Thread")
	}, "auto-switch to sess-created-delayed once published in snapshot")
}

// -----------------------------------------------------------------------------
// Non-Visual Bug #3: Unified running state matches streaming message even when
// Session.Status is transiently SessionIdle (both CanSteer=false and CanSteer=true)
// -----------------------------------------------------------------------------
func TestUnifiedRunningStateMatchesStreamingMessageWithoutRunningStatus(t *testing.T) {
	t.Run("CanSteerFalse_BlocksSubmitInsteadOfIdleSend", func(t *testing.T) {
		now := time.Now().UTC()
		srv := newReviewMockServer()
		srv.projects = []protocol.Project{
			{ID: "proj-u1", HostID: srv.hostID, Name: "u1", RootPath: "/ws/u1", DefaultBranch: "main"},
		}
		srv.worktrees["proj-u1"] = []protocol.WorktreeInfo{
			{ID: "wt-u1", ProjectID: "proj-u1", Name: "main", Path: "/ws/u1", Branch: "main"},
		}
		srv.sessions = []protocol.Session{
			{
				ID: "sess-u-nosteer", ProjectID: "proj-u1", HostID: srv.hostID, WorktreeID: "wt-u1",
				Title: "Streaming Idle Snapshot No-Steer", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
				Capabilities: protocol.Capabilities{CanSteer: false, SupportsCancel: true},
				CreatedAt:    now, UpdatedAt: now,
			},
		}

		pool := connectReviewPool(t, srv)
		// Push streaming assistant delta WITHOUT EventTurnStarted -> Status remains SessionIdle while Done==false!
		srv.pushEvent("sess-u-nosteer", "t-stream", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-stream-1",
			Role:      protocol.RoleAssistant,
			Delta:     "Actively streaming tokens without running status…",
		})

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			Pool:          pool,
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			tl := pool.Snapshot().Timelines["sess-u-nosteer"]
			_, hasStop := tt.AccessByRole(ui.RoleButton, "Stop")
			return tl != nil && len(tl.Messages) > 0 && tl.Messages[0].Streaming && hasStop
		}, "streaming message delta projected into running UI")
		// Advance Tester clock so markdown.Stream ByWord reveal finishes rendering the streaming text.
		tt.Advance(2 * time.Second)
		if !tt.HasText("Actively streaming tokens without running status…") {
			t.Fatalf("expected streaming delta text revealed; texts=%v", tt.Texts())
		}

		snap := pool.Snapshot()
		if snap.Sessions["sess-u-nosteer"].Status != protocol.SessionIdle {
			t.Fatalf("precondition failed: expected transient Status=SessionIdle, got %s", snap.Sessions["sess-u-nosteer"].Status)
		}
		if !tt.HasText("Working") || tt.HasText("◌ Working") {
			t.Fatalf("expected sidebar Working section and animated Working badge (without static ◌ glyph) to match unified running state; texts=%v", tt.Texts())
		}
		workingHits := 0
		for _, txt := range tt.Texts() {
			if txt == "Working" {
				workingHits++
			}
		}
		if workingHits < 2 {
			t.Fatalf("expected card status dot + animated Working badge (>=2 hits), got %d; texts=%v", workingHits, tt.Texts())
		}

		// UI must reflect running state: empty draft shows circular Stop button; typing reveals primary Queue pill (and no Steer when !CanSteer).
		stopAcc := requireAccess(t, tt, ui.RoleButton, "Stop")
		if stopAcc.Disabled {
			t.Fatalf("expected Stop enabled on streaming thread: %+v", stopAcc)
		}
		if _, hasSteer := tt.AccessByRole(ui.RoleButton, "Steer"); hasSteer {
			t.Fatalf("expected no Steer button when streaming && !CanSteer")
		}
		if _, hasQueue := tt.AccessByRole(ui.RoleButton, "Queue"); hasQueue {
			t.Fatalf("expected Queue hidden while draft empty when streaming && !CanSteer")
		}

		// Both Ctrl+Enter and plain Enter queue directly via turn.queue instead of turn.start or unsupported-steer error!
		tt.Type("i")
		tt.Type("Should auto-steer on Ctrl+Enter")
		queueAcc := requireAccess(t, tt, ui.RoleButton, "Queue")
		if queueAcc.Disabled || !strings.Contains(queueAcc.Description, "automatically steers after this turn") {
			t.Fatalf("expected Queue primary pill enabled with auto-steer tooltip when streaming && !CanSteer with draft: %+v", queueAcc)
		}
		tt.Key(ui.Ctrl, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return tt.HasText("Queued (1)") && tt.HasText("Auto-steers after this turn") && tt.HasText("Should auto-steer on Ctrl+Enter")
		}, "Ctrl+Enter during streaming && !CanSteer queues prompt instead of error or turn.start")
		if tt.HasText("does not support mid-turn steering") {
			t.Fatalf("unexpected unsupported-steer text during streaming; texts=%v", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); ok {
			t.Fatalf("expected no Steer now button in Queue Tray while streaming && !CanSteer")
		}

		tt.Type("Should queue on plain Enter")
		tt.Key(0, ui.KeyEnter)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			return tt.HasText("Queued (2)") && tt.HasText("Should queue on plain Enter")
		}, "plain Enter during streaming && !CanSteer queues prompt instead of turn.start")
		srv.mu.Lock()
		starts := len(srv.startedTurns)
		steers := len(srv.steeredCalls)
		queued := len(srv.queuedCalls)
		srv.mu.Unlock()
		if starts != 0 || steers != 0 || queued != 2 {
			t.Fatalf("expected 0 turn.start, 0 turn.steer, and 2 turn.queue calls when !CanSteer, got start=%d steer=%d queue=%d", starts, steers, queued)
		}
	})

	t.Run("CanSteerTrue_SubmitsAsSteerNotIdleStart", func(t *testing.T) {
		now := time.Now().UTC()
		srv := newReviewMockServer()
		srv.projects = []protocol.Project{
			{ID: "proj-u2", HostID: srv.hostID, Name: "u2", RootPath: "/ws/u2", DefaultBranch: "main"},
		}
		srv.worktrees["proj-u2"] = []protocol.WorktreeInfo{
			{ID: "wt-u2", ProjectID: "proj-u2", Name: "main", Path: "/ws/u2", Branch: "main"},
		}
		srv.sessions = []protocol.Session{
			{
				ID: "sess-u-steer", ProjectID: "proj-u2", HostID: srv.hostID, WorktreeID: "wt-u2",
				Title: "Streaming Idle Snapshot Steerable", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
				Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
				CreatedAt:    now, UpdatedAt: now,
			},
		}

		pool := connectReviewPool(t, srv)
		srv.pushEvent("sess-u-steer", "t-stream-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-stream-2",
			Role:      protocol.RoleAssistant,
			Delta:     "Steerable live stream tokens…",
		})

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "en-US",
			Pool:          pool,
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		waitForCondition(t, tt, 3*time.Second, func() bool {
			tl := pool.Snapshot().Timelines["sess-u-steer"]
			_, hasStop := tt.AccessByRole(ui.RoleButton, "Stop")
			return tl != nil && len(tl.Messages) > 0 && tl.Messages[0].Streaming && hasStop
		}, "steerable streaming delta projected into running UI")
		tt.Advance(2 * time.Second)
		if !tt.HasText("Steerable live stream tokens…") {
			t.Fatalf("expected steerable streaming delta text revealed; texts=%v", tt.Texts())
		}

		if pool.Snapshot().Sessions["sess-u-steer"].Status != protocol.SessionIdle {
			t.Fatalf("precondition failed: expected Status=SessionIdle")
		}

		// Type draft -> Steer is enabled; <Enter> submits as turn.steer (NOT turn.start)!
		tt.Type("i")
		tt.Type("Steer during transient idle snapshot")
		steerAcc := requireAccess(t, tt, ui.RoleButton, "Steer")
		if steerAcc.Disabled {
			t.Fatalf("expected Steer enabled when streaming && CanSteer: %+v", steerAcc)
		}
		tt.Key(0, ui.KeyEnter)

		waitForCondition(t, tt, 3*time.Second, func() bool {
			srv.mu.Lock()
			n := len(srv.steeredCalls)
			srv.mu.Unlock()
			return n == 1 && tt.HasText("↳ Steer")
		}, "turn.steer RPC dispatched and steered badge rendered for streaming message with idle status")

		srv.mu.Lock()
		starts := len(srv.startedTurns)
		steerInstruction := srv.steeredCalls[0].Instruction
		srv.mu.Unlock()
		if starts != 0 {
			t.Fatalf("expected 0 turn.start RPCs (must use turn.steer), got %d", starts)
		}
		if steerInstruction != "Steer during transient idle snapshot" {
			t.Fatalf("unexpected steer instruction %q", steerInstruction)
		}
	})
}

// -----------------------------------------------------------------------------
// P1-6: Unified zh-CN Steer terminology ("引导"/"立即引导"/"Enter 引导", never "转向")
// and zero telemetry marketing copy
// -----------------------------------------------------------------------------
func TestZhCNUnifiedSteerTerminologyAndZeroTelemetry(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-zh", HostID: srv.hostID, Name: "zhproj", RootPath: "/ws/zh", DefaultBranch: "main"},
	}
	srv.worktrees["proj-zh"] = []protocol.WorktreeInfo{
		{ID: "wt-zh", ProjectID: "proj-zh", Name: "main", Path: "/ws/zh", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-zh-steer", ProjectID: "proj-zh", HostID: srv.hostID, WorktreeID: "wt-zh",
			Title: "中文运行引导验证", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
		{
			ID: "sess-zh-nosteer", ProjectID: "proj-zh", HostID: srv.hostID, WorktreeID: "wt-zh",
			Title: "中文禁止引导提示", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{CanSteer: false, SupportsCancel: true},
			CreatedAt:    now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}

	pool := connectReviewPool(t, srv)
	srv.pushEvent("sess-zh-steer", "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
		QueueID:   "q-zh-1",
		SessionID: "sess-zh-steer",
		Prompt:    "排队跟进测试",
		Action:    "queued",
		Position:  1,
	})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
	})
	defer app.Close()

	// 1440x900 ensures centerW >= 660 so enterHint renders in zh-CN.
	tt := ui.NewTester(app.View, 1440, 900)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("排队消息 (1)") && tt.HasText("立即引导")
	}, "zh-CN running thread and queue tray rendered")

	checkNoZhuanXiangAndNoTelemetry := func(stage string) {
		t.Helper()
		texts := tt.Texts()
		assertStrictNoTelemetryCopy(t, stage, texts)
		for _, txt := range texts {
			if strings.Contains(txt, "转向") {
				t.Fatalf("[%s] forbidden non-unified term '转向' found in rendered text: %q", stage, txt)
			}
		}
	}

	// Send a mid-turn steer so the Steer pill button (label "引导") and steered badge ("↳ 中途引导") both render.
	tt.Type("i")
	tt.Type("请优先修复中文术语")
	texts := tt.Texts()
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"引导", "立即引导"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("zh-CN running view missing unified steer term %q; texts=%v", want, texts)
		}
	}
	steerZhAcc := requireAccess(t, tt, ui.RoleButton, "引导")
	if !strings.Contains(steerZhAcc.Description, "引导当前轮次") {
		t.Fatalf("expected zh-CN steer tooltip with '引导当前轮次', got %q", steerZhAcc.Description)
	}
	checkNoZhuanXiangAndNoTelemetry("zh-CN-running-queued")
	tt.Key(0, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("请优先修复中文术语") && tt.HasText("↳ 中途引导")
	}, "zh-CN steered message badge rendered")
	tt.Key(0, ui.KeyEscape)
	checkNoZhuanXiangAndNoTelemetry("zh-CN-after-steer")

	// Also verify zh-CN auto-steer queue experience on non-steerable session uses unified "引导" (never "转向" or "不支持中途引导").
	if err := tt.Click("中文禁止引导提示"); err != nil {
		t.Fatalf("select zh no-steer session: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "引导"); ok {
		t.Fatalf("expected no disabled '引导' button on zh-CN !CanSteer session")
	}
	tt.Type("i")
	tt.Type("直接发送等待自动引导")
	queueZhAcc := requireAccess(t, tt, ui.RoleButton, "排队")
	if queueZhAcc.Disabled || !strings.Contains(queueZhAcc.Description, "本轮结束后自动引导") {
		t.Fatalf("expected enabled zh-CN '排队' pill with '本轮结束后自动引导' tooltip, got %+v", queueZhAcc)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "引导"); ok {
		t.Fatalf("expected no disabled '引导' button on zh-CN !CanSteer session with draft")
	}
	tt.Key(ui.Ctrl, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("排队消息 (1)") && tt.HasText("本轮结束后自动引导") && tt.HasText("直接发送等待自动引导")
	}, "zh-CN auto-steer queue tray rendered on Ctrl+Enter")
	if tt.HasText("不支持中途引导") {
		t.Fatalf("unexpected zh-CN unsupported-steer text; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "立即引导"); ok {
		t.Fatalf("expected no disabled '立即引导' button on zh-CN !CanSteer queue tray")
	}
	requireAccess(t, tt, ui.RoleButton, "移除")
	checkNoZhuanXiangAndNoTelemetry("zh-CN-auto-steer-queue")
}

func TestPlanSaveAcrossSessionSwitchPreservesInFlightLockAndOtherSessionDraft(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-plan-race", HostID: srv.hostID, Name: "raceproj", RootPath: "/ws/race", DefaultBranch: "main"},
	}
	srv.worktrees["proj-plan-race"] = []protocol.WorktreeInfo{
		{ID: "wt-race", ProjectID: "proj-plan-race", Name: "main", Path: "/ws/race", Branch: "main"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-plan-a", ProjectID: "proj-plan-race", HostID: srv.hostID, WorktreeID: "wt-race",
			Title: "Plan Session Alpha", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
		{
			ID: "sess-plan-b", ProjectID: "proj-plan-race", HostID: srv.hostID, WorktreeID: "wt-race",
			Title: "Plan Session Beta", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, SupportsCancel: true},
			CreatedAt:    now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}

	pool := connectReviewPool(t, srv)
	srv.pushEvent("sess-plan-a", "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "a1", Title: "Alpha server step 1", Status: "pending"},
			{ID: "a2", Title: "Alpha server step 2", Status: "done"},
		},
	})
	srv.pushEvent("sess-plan-b", "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "b1", Title: "Beta server step 1", Status: "pending"},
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
		return tt.HasText("Plan Session Alpha") && tt.HasText("Plan Session Beta")
	}, "both plan sessions synced")

	// 1. On sess-plan-a, open right panel and Plan tab in edit mode, delete a step, and start a gated plan.update RPC.
	if err := tt.Click("Plan Session Alpha"); err != nil {
		t.Fatalf("select sess-plan-a: %v", err)
	}
	if err := tt.Click("Toggle review panel"); err != nil {
		t.Fatalf("open right review panel: %v", err)
	}
	if err := tt.Click("Plan"); err != nil {
		t.Fatalf("click Plan tab: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Alpha server step 1")
	}, "sess-plan-a plan steps rendered")

	if err := tt.Click("Edit Plan"); err != nil {
		t.Fatalf("click Edit Plan on sess-plan-a: %v", err)
	}
	clickByRole(t, tt, ui.RoleButton, "Delete step")

	srv.mu.Lock()
	srv.planBlockCh = make(chan struct{})
	srv.planStartedCh = make(chan struct{}, 4)
	srv.mu.Unlock()

	if err := tt.Click("Send Revised Plan"); err != nil {
		t.Fatalf("click Send Revised Plan on sess-plan-a: %v", err)
	}
	select {
	case <-srv.planStartedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for sess-plan-a plan.update RPC to start")
	}
	tt.Frame()

	// 2. While sess-plan-a's plan.update goroutine is STILL blocked, switch to sess-plan-b!
	if err := tt.Click("Plan Session Beta"); err != nil {
		t.Fatalf("switch to sess-plan-b while sess-plan-a save in flight: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Beta server step 1")
	}, "sess-plan-b plan loaded")

	// 3. On sess-plan-b, open edit mode and draft a brand-new step while sess-plan-a is still saving.
	if err := tt.Click("Edit Plan"); err != nil {
		t.Fatalf("click Edit Plan on sess-plan-b: %v", err)
	}
	clickByRole(t, tt, ui.RoleTextField, "Add a plan step…")
	tt.Type("Beta unsaved local draft")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("Beta unsaved local draft") {
		t.Fatalf("expected sess-plan-b local draft step added; texts=%v", tt.Texts())
	}

	// Verify in-flight lock was NOT cleared by switching sessions: Send button stays disabled ("Sending…")
	// and clicking it MUST NOT fire a concurrent second plan.update RPC!
	sendingB := requireAccess(t, tt, ui.RoleButton, "Sending…")
	if !sendingB.Disabled {
		t.Fatalf("expected sess-plan-b send button disabled while sess-plan-a save is still in flight: %+v", sendingB)
	}
	tt.ClickAt(ui.Point{X: sendingB.Bounds.X + sendingB.Bounds.W/2, Y: sendingB.Bounds.Y + sendingB.Bounds.H/2})
	tt.Frame()
	srv.mu.Lock()
	callsDuringSwitch := len(srv.updatedPlans)
	srv.mu.Unlock()
	if callsDuringSwitch != 1 {
		t.Fatalf("switching sessions cleared planSavingInFlight: expected 1 plan.update RPC, got %d", callsDuringSwitch)
	}

	// 4. Complete sess-plan-a's in-flight UpdatePlan AND emit a server snapshot tick for sess-plan-b!
	close(srv.planBlockCh)
	srv.pushEvent("sess-plan-b", "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "b1", Title: "Beta server step 1", Status: "pending"},
		},
	})

	// Wait until sess-plan-a's save finishes and re-enables "Send Revised Plan" on sess-plan-b.
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Send Revised Plan") && !tt.HasText("Sending…")
	}, "sess-plan-a completion unlocked sess-plan-b send button")

	// 5. CRITICAL INVARIANT: sess-plan-a finishing MUST NOT clear sess-plan-b's edit mode or overwrite
	//    sess-plan-b's dirty local draft with the snapshot!
	if !tt.HasText("Beta unsaved local draft") {
		t.Fatalf("sess-plan-a completion clobbered sess-plan-b's local plan draft! texts=%v", tt.Texts())
	}
	if !tt.HasText("Cancel") || !tt.HasText("Done") {
		t.Fatalf("sess-plan-a completion illegally exited sess-plan-b's planEditMode! texts=%v", tt.Texts())
	}

	// 6. Now submit sess-plan-b's preserved draft and verify the 2nd RPC targets sess-plan-b with the draft!
	srv.mu.Lock()
	srv.planBlockCh = nil
	srv.planStartedCh = make(chan struct{}, 4)
	srv.mu.Unlock()

	if err := tt.Click("Send Revised Plan"); err != nil {
		t.Fatalf("click Send Revised Plan on sess-plan-b after unlock: %v", err)
	}
	select {
	case <-srv.planStartedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for sess-plan-b plan.update RPC")
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !tt.HasText("Cancel") && !tt.HasText("Unsent") && tt.HasText("Beta unsaved local draft")
	}, "sess-plan-b plan.update succeeded and exited edit mode cleanly")

	srv.mu.Lock()
	gotPlans := append([]protocol.UpdatePlanParams(nil), srv.updatedPlans...)
	srv.mu.Unlock()
	if len(gotPlans) != 2 {
		t.Fatalf("expected exactly 2 sequential plan.update RPCs (alpha then beta), got %d: %+v", len(gotPlans), gotPlans)
	}
	if gotPlans[0].SessionID != "sess-plan-a" {
		t.Fatalf("first plan.update targeted %q, want sess-plan-a", gotPlans[0].SessionID)
	}
	if gotPlans[1].SessionID != "sess-plan-b" {
		t.Fatalf("second plan.update targeted %q, want sess-plan-b", gotPlans[1].SessionID)
	}
	foundBetaDraft := false
	for _, st := range gotPlans[1].Steps {
		if st.Title == "Beta unsaved local draft" {
			foundBetaDraft = true
		}
	}
	if !foundBetaDraft {
		t.Fatalf("second plan.update for sess-plan-b missing local draft step: %+v", gotPlans[1].Steps)
	}
}

func TestApplyPoolSnapshotClearsStaleDiffCountsWhenLiveDiffIsClean(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-diff-clean", HostID: srv.hostID, Name: "diffproj", RootPath: "/ws/diffproj", DefaultBranch: "main"},
	}
	srv.worktrees["proj-diff-clean"] = []protocol.WorktreeInfo{
		{ID: "wt-clean", ProjectID: "proj-diff-clean", Name: "clean", Path: "/ws/diffproj-clean", Branch: "feat/clean"},
		{ID: "wt-live", ProjectID: "proj-diff-clean", Name: "live", Path: "/ws/diffproj-live", Branch: "feat/live"},
	}
	srv.diffs["wt-clean"] = protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-clean",
		TotalAdditions: 0,
		TotalDeletions: 0,
	}
	srv.diffs["wt-live"] = protocol.DiffUpdatedPayload{
		WorktreeID: "wt-live",
		Files: []protocol.DiffFileStat{
			{Path: "main.go", Status: "M", Additions: 7, Deletions: 2},
		},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-stale-clean", ProjectID: "proj-diff-clean", HostID: srv.hostID, WorktreeID: "wt-clean",
			Title: "Clean Diff Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Additions: 15726, Deletions: 3344,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "sess-live-files", ProjectID: "proj-diff-clean", HostID: srv.hostID, WorktreeID: "wt-live",
			Title: "Live Diff Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Additions: 999, Deletions: 111,
			CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now.Add(-1 * time.Minute),
		},
		{
			ID: "sess-no-live-diff", ProjectID: "proj-diff-clean", HostID: srv.hostID, WorktreeID: "",
			Title: "Fallback Diff Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Additions: 42, Deletions: 5,
			CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
		},
	}

	pool := connectReviewPool(t, srv)
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Clean Diff Thread") &&
			tt.HasText("Live Diff Thread") &&
			tt.HasText("Fallback Diff Thread")
	}, "all diff test threads synced")

	// 1. Clean live worktree diff (+0 -0) MUST clear stale session +15726 -3344 counts.
	if tt.HasText("+15726") || tt.HasText("-3344") {
		t.Fatalf("stale session diff counts leaked despite clean live diff: texts=%v", tt.Texts())
	}

	// 2. Non-empty live diff uses summed file additions/deletions (+7 -2) over stale session counts (+999 -111).
	if !tt.HasText("+7") || !tt.HasText("-2") {
		t.Fatalf("expected live diff file totals +7 -2 in sidebar, texts=%v", tt.Texts())
	}
	if tt.HasText("+999") || tt.HasText("-111") {
		t.Fatalf("stale session diff counts (+999 -111) leaked over live file diff: texts=%v", tt.Texts())
	}

	// 3. Session without any live diff entry keeps session fallback counts (+42 -5).
	if !tt.HasText("+42") || !tt.HasText("-5") {
		t.Fatalf("expected fallback session diff counts +42 -5 when no live diff exists, texts=%v", tt.Texts())
	}

	// 4. Pushing a live clean session diff event clears +7 -2 to 0/0 without reverting to stale +999 -111.
	srv.pushEvent("sess-live-files", "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-live",
		Files:          nil,
		TotalAdditions: 0,
		TotalDeletions: 0,
	})
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !tt.HasText("+7") && !tt.HasText("-2")
	}, "live clean diff event cleared previous +7 -2 counts")
	if tt.HasText("+999") || tt.HasText("-111") {
		t.Fatalf("clearing live diff reverted to stale session counts (+999 -111): texts=%v", tt.Texts())
	}
}
