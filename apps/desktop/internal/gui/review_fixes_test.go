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
	handoffCalls  []protocol.SessionHandoffParams
	archivedCalls []string

	// Deterministic hooks for in-flight locks, error banners, and delayed snapshots
	planBlockCh   chan struct{}
	planStartedCh chan struct{}
	planErr       *protocol.RPCError

	handoffBlockCh      chan struct{}
	handoffStartedCh    chan struct{}
	handoffErr          *protocol.RPCError
	handoffDelayAdd     bool
	handoffCustomChildID string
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
		case protocol.MethodSessionHandoff:
			var p protocol.SessionHandoffParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.handoffCalls = append(s.handoffCalls, p)
			callNum := len(s.handoffCalls)
			blockCh := s.handoffBlockCh
			startedCh := s.handoffStartedCh
			handoffErr := s.handoffErr
			delayAdd := s.handoffDelayAdd
			customID := s.handoffCustomChildID
			var parent protocol.Session
			for _, sess := range s.sessions {
				if sess.ID == p.SessionID {
					parent = sess
					break
				}
			}
			s.mu.Unlock()
			if startedCh != nil {
				select {
				case startedCh <- struct{}{}:
				default:
				}
			}
			replyHandoff := func() {
				if blockCh != nil {
					<-blockCh
				}
				if handoffErr != nil {
					sendErr(handoffErr)
					return
				}
				childID := customID
				if childID == "" {
					childID = fmt.Sprintf("sess-handoff-rev-%d", callNum)
				}
				childTitle := strings.TrimSpace(p.Title)
				if childTitle == "" {
					childTitle = strings.TrimSpace(p.Goal)
				}
				if childTitle == "" {
					childTitle = parent.Title + " → Handoff"
				}
				child := protocol.Session{
					ID:              childID,
					ProjectID:       parent.ProjectID,
					HostID:          s.hostID,
					WorktreeID:      parent.WorktreeID,
					ParentSessionID: parent.ID,
					Title:           childTitle,
					Harness:         parent.Harness,
					Model:           parent.Model,
					AccessMode:      parent.AccessMode,
					Status:          protocol.SessionIdle,
					Capabilities:    parent.Capabilities,
					SourceContext:   parent.SourceContext,
					CreatedAt:       time.Now().UTC(),
					UpdatedAt:       time.Now().UTC(),
				}
				if !delayAdd {
					s.mu.Lock()
					s.sessions = append(s.sessions, child)
					s.mu.Unlock()
				}
				sendOK(protocol.SessionHandoffResult{
					Session: child,
					TurnID:  "turn-handoff-rev-1",
				})
				if !delayAdd {
					go func() {
						s.pushEvent(child.ID, "turn-handoff-rev-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
							TurnID: "turn-handoff-rev-1",
							Prompt: p.SummaryPrompt,
						})
						s.pushEvent(child.ID, "turn-handoff-rev-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
							TurnID:     "turn-handoff-rev-1",
							StopReason: "end_turn",
						})
					}()
				}
			}
			if blockCh != nil {
				go replyHandoff()
			} else {
				replyHandoff()
			}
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

func requireAccess(t *testing.T, tt *ui.Tester, role ui.Role, name string) ui.AccessInfo {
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
// P0-2: Handoff Modal scroll & clickable footer at minimum 920x580 viewport
// -----------------------------------------------------------------------------
func TestMinWindow920x580HandoffModalScrollAndFooterClickable(t *testing.T) {
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-ho", HostID: srv.hostID, Name: "handoff-proj", RootPath: "/ws/handoff", DefaultBranch: "main"},
	}
	srv.worktrees["proj-ho"] = []protocol.WorktreeInfo{
		{ID: "wt-ho", ProjectID: "proj-ho", Name: "feat-handoff", Path: "/ws/handoff", Branch: "feat/handoff-scroll"},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-ho", ProjectID: "proj-ho", HostID: srv.hostID, WorktreeID: "wt-ho",
			Title: "Long Handoff Parent Thread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/handoff", WorktreePath: "/ws/handoff", Branch: "feat/handoff-scroll",
			},
			CreatedAt: now, UpdatedAt: now,
		},
	}

	// Seed 9 diff files and 12 remaining plan steps so buildHandoffDraft produces 25+ lines.
	var files []struct{ Path, Old, New string }
	var stats []protocol.DiffFileStat
	for i := 1; i <= 9; i++ {
		p := fmt.Sprintf("internal/module_%d.go", i)
		files = append(files, struct{ Path, Old, New string }{
			Path: p,
			Old:  fmt.Sprintf("package internal\nvar M%d = 1\n", i),
			New:  fmt.Sprintf("package internal\nvar M%d = 2\n", i),
		})
		stats = append(stats, protocol.DiffFileStat{Path: p, Status: "M", Additions: 10 + i, Deletions: 2})
	}
	srv.diffs["wt-ho"] = protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-ho",
		Files:          stats,
		Patch:          makeUnifiedMultiFilePatch(files),
		TotalAdditions: 135,
		TotalDeletions: 18,
	}

	pool := connectReviewPool(t, srv)
	srv.pushEvent("sess-ho", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-ho-1",
		Role:      protocol.RoleAssistant,
		Content:   "Completed extensive audit across nine modules and compiled a thorough handoff summary for the next thread.",
	})
	var manySteps []protocol.PlanStep
	for i := 1; i <= 12; i++ {
		manySteps = append(manySteps, protocol.PlanStep{
			ID:     fmt.Sprintf("p-%d", i),
			Title:  fmt.Sprintf("Remaining plan item #%d: verify module_%d invariants", i, i),
			Status: "pending",
		})
	}
	srv.pushEvent("sess-ho", "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{Steps: manySteps})

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 920, 580)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Long Handoff Parent Thread") && tt.HasText("Plan · 0/12")
	}, "handoff source session and 12-step plan synced")

	// Open Handoff modal at minimum 920x580 viewport.
	tt.Type(" sh")
	if !app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal open on <Space>sh")
	}

	draftAcc := requireAccess(t, tt, ui.RoleTextField, "Editable Handoff Prompt")
	lineCount := strings.Count(draftAcc.Value, "\n") + 1
	if lineCount < 25 {
		t.Fatalf("expected >= 25 lines in multi-section handoff draft, got %d:\n%s", lineCount, draftAcc.Value)
	}

	// Inject an RPC failure to trigger the inline RoleAlert error banner inside handoff-modal-body.
	srv.mu.Lock()
	srv.handoffErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "handoff rpc failed: daemon busy", nil)
	srv.mu.Unlock()

	if err := tt.Click("Create Handoff Thread"); err != nil {
		t.Fatalf("click Create Handoff Thread to trigger error banner: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("handoff rpc failed: daemon busy")
	}, "handoff error banner displayed")

	// Verify handoff-modal-panel fits inside 920x580 and footer buttons remain strictly inside panel & viewport.
	viewport := ui.Rect{X: 0, Y: 0, W: 920, H: 580}
	panelAcc := requireAccess(t, tt, ui.RoleDialog, "Goal-Directed Handoff")
	assertRectInside(t, "handoff-modal-panel in 920x580", panelAcc.Bounds, viewport)

	cancelAcc := requireAccess(t, tt, ui.RoleButton, "Cancel")
	createAcc := requireAccess(t, tt, ui.RoleButton, "Create Handoff Thread")
	assertRectInside(t, "btn-handoff-cancel in panel", cancelAcc.Bounds, panelAcc.Bounds)
	assertRectInside(t, "btn-handoff-cancel in viewport", cancelAcc.Bounds, viewport)
	assertRectInside(t, "btn-handoff-create in panel", createAcc.Bounds, panelAcc.Bounds)
	assertRectInside(t, "btn-handoff-create in viewport", createAcc.Bounds, viewport)

	// Scroll inside the modal body and verify error banner is reachable while footer stays pinned in panel.
	bodyCenterX := panelAcc.Bounds.X + panelAcc.Bounds.W/2
	bodyCenterY := panelAcc.Bounds.Y + panelAcc.Bounds.H/2
	tt.Wheel(bodyCenterX, bodyCenterY, 0, -240)
	errRect, foundErr := tt.Find("⚠ handoff rpc failed: daemon busy")
	if !foundErr || errRect.W <= 0 || errRect.H <= 0 {
		t.Fatalf("expected scrollable handoff-modal-body to reveal error banner, found=%v rect=%+v", foundErr, errRect)
	}
	cancelAfterScroll := requireAccess(t, tt, ui.RoleButton, "Cancel")
	createAfterScroll := requireAccess(t, tt, ui.RoleButton, "Create Handoff Thread")
	assertRectInside(t, "btn-handoff-cancel after scroll", cancelAfterScroll.Bounds, panelAcc.Bounds)
	assertRectInside(t, "btn-handoff-create after scroll", createAfterScroll.Bounds, panelAcc.Bounds)

	// Clicking Cancel must cleanly dismiss the modal.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel in Handoff modal: %v", err)
	}
	if app.IsHandoffModalOpen() {
		t.Fatal("expected clicking Cancel to close Handoff modal")
	}

	// Re-open Handoff modal, gate RPC in flight, submit via <Cmd-Enter>, verify "Creating…" label + lock.
	srv.mu.Lock()
	srv.handoffErr = nil
	srv.handoffBlockCh = make(chan struct{})
	srv.handoffStartedCh = make(chan struct{}, 2)
	srv.mu.Unlock()

	tt.Type(" sh")
	if !app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal reopened")
	}
	tt.Type("Cmd-Enter Quick Handoff")
	tt.Key(ui.Cmd, ui.KeyEnter)

	select {
	case <-srv.handoffStartedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for <Cmd-Enter> session.handoff RPC to start")
	}
	tt.Frame()

	creatingAcc := requireAccess(t, tt, ui.RoleButton, "Creating…")
	if !creatingAcc.Disabled {
		t.Fatalf("expected 'Creating…' button disabled while handoff RPC in flight: %+v", creatingAcc)
	}
	cancelBusy := requireAccess(t, tt, ui.RoleButton, "Cancel")
	if !cancelBusy.Disabled {
		t.Fatalf("expected Cancel disabled while handoff RPC in flight: %+v", cancelBusy)
	}
	// <Esc> while RPC in flight must NOT dismiss the modal.
	tt.Key(0, ui.KeyEscape)
	if !app.IsHandoffModalOpen() {
		t.Fatal("<Esc> must not close Handoff modal while RPC is in flight")
	}

	// Unblock RPC -> modal closes and new child thread activates.
	close(srv.handoffBlockCh)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsHandoffModalOpen() && tt.HasText("Cmd-Enter Quick Handoff")
	}, "handoff modal closed and child activated after RPC unblock")

	// Also verify <Ctrl-Enter> quick-submit from inside Editable Handoff Prompt textarea.
	srv.mu.Lock()
	srv.handoffBlockCh = nil
	srv.handoffStartedCh = nil
	prevCalls := len(srv.handoffCalls)
	srv.mu.Unlock()

	tt.Type(" sh")
	if !app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal open for <Ctrl-Enter> test")
	}
	clickByRole(t, tt, ui.RoleTextField, "Editable Handoff Prompt")
	tt.Key(ui.Cmd, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.Type("Submitted via Ctrl-Enter")
	tt.Key(ui.Ctrl, ui.KeyEnter)

	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.handoffCalls)
		srv.mu.Unlock()
		return n > prevCalls && !app.IsHandoffModalOpen()
	}, "<Ctrl-Enter> quick-submit inside handoff prompt textarea")

	// Also verify direct click on Create Handoff Thread works cleanly at 920x580.
	srv.mu.Lock()
	prevCalls = len(srv.handoffCalls)
	srv.mu.Unlock()
	tt.Type(" sh")
	tt.Type("Direct Click Handoff")
	if err := tt.Click("Create Handoff Thread"); err != nil {
		t.Fatalf("direct click Create Handoff Thread at 920x580: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		n := len(srv.handoffCalls)
		srv.mu.Unlock()
		return n > prevCalls && !app.IsHandoffModalOpen() && tt.HasText("Direct Click Handoff")
	}, "direct click Create Handoff Thread at 920x580")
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
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsModelSwitch: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/clip", WorktreePath: "/ws/clip", Branch: "feat/clip-bounds",
			},
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "sess-clip-nosteer", ProjectID: "proj-clip", HostID: srv.hostID, WorktreeID: "wt-clip",
			Title: "Running No-Steer Compact Check", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Capabilities: protocol.Capabilities{CanSteer: false, CanFork: true, SupportsModelSwitch: true, SupportsCancel: true},
			SourceContext: &protocol.SessionSourceContext{
				RepoRoot: "/ws/clip", WorktreePath: "/ws/clip", Branch: "feat/clip-bounds",
			},
			CreatedAt: now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}

	pool := connectReviewPool(t, srv)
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
		return tt.HasText(longTitle) && tt.HasText("Plan · 1/2")
	}, "running session with long title and plan synced")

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
	openEditorBtn := requireAccess(t, tt, ui.RoleButton, "Open in nvim")
	commitSummaryBtn := requireAccess(t, tt, ui.RoleButton, "+42 -9 Commit")
	assertRectInside(t, "btn-toggle-right inside center", toggleRightBtn.Bounds, centerRect)
	assertRectInside(t, "btn-toggle-terminal inside center", toggleTermBtn.Bounds, centerRect)
	assertRectInside(t, "btn-open-editor inside center", openEditorBtn.Bounds, centerRect)
	assertRectInside(t, "btn-commit-summary inside center", commitSummaryBtn.Bounds, centerRect)

	// 3) Plan header action buttons stay strictly inside right-panel bounds (X+W <= 920).
	planSendBtn := requireAccess(t, tt, ui.RoleButton, "Send Revised Plan")
	planCancelBtn := requireAccess(t, tt, ui.RoleButton, "Cancel")
	planDoneBtn := requireAccess(t, tt, ui.RoleButton, "Done")
	assertRectInside(t, "btn-plan-send-revised inside right panel", planSendBtn.Bounds, rightRect)
	assertRectInside(t, "btn-plan-cancel inside right panel", planCancelBtn.Bounds, rightRect)
	assertRectInside(t, "btn-plan-edit-toggle inside right panel", planDoneBtn.Bounds, rightRect)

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
	stopBtn := requireAccess(t, tt, ui.RoleButton, "■ Stop")
	queueBtn := requireAccess(t, tt, ui.RoleButton, "Queue")
	steerBtn := requireAccess(t, tt, ui.RoleButton, "Steer ↵")
	assertRectInside(t, "btn-stop-turn inside center", stopBtn.Bounds, centerRect)
	assertRectInside(t, "btn-queue-turn inside center", queueBtn.Bounds, centerRect)
	assertRectInside(t, "btn-send-turn inside center", steerBtn.Bounds, centerRect)
	assertRectInside(t, "btn-stop-turn inside composer", stopBtn.Bounds, composerHorizEnvelope)
	assertRectInside(t, "btn-queue-turn inside composer", queueBtn.Bounds, composerHorizEnvelope)
	assertRectInside(t, "btn-send-turn inside composer", steerBtn.Bounds, composerHorizEnvelope)

	hasEnterHint := func() bool {
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, "Enter steers ·") {
				return true
			}
		}
		return false
	}
	if hasEnterHint() {
		t.Fatalf("expected enterHint hidden at 920x580; texts=%v", tt.Texts())
	}
	tt.SetSize(1280, 800)
	if hasEnterHint() {
		t.Fatalf("expected enterHint hidden at 1280x800 (centerW < 660); texts=%v", tt.Texts())
	}
	tt.SetSize(1380, 860)
	if !hasEnterHint() {
		t.Fatalf("expected enterHint visible at 1380x860; texts=%v", tt.Texts())
	}
	tt.SetSize(1440, 900)
	if !hasEnterHint() {
		t.Fatalf("expected enterHint visible at 1440x900; texts=%v", tt.Texts())
	}

	// 5) At 920x580 on running && !canSteer thread: Queue is enabled & actionable while Steer ↵ is disabled.
	tt.SetSize(920, 580)
	if err := tt.Click("Running No-Steer Compact Check"); err != nil {
		t.Fatalf("select no-steer thread: %v", err)
	}
	tt.Type("i")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Queue while steer unsupported")
	tt.Key(0, ui.KeyEscape)

	queueNoSteer := requireAccess(t, tt, ui.RoleButton, "Queue")
	steerNoSteer := requireAccess(t, tt, ui.RoleButton, "Steer ↵")
	if queueNoSteer.Disabled {
		t.Fatalf("expected btn-queue-turn enabled when running && !canSteer: %+v", queueNoSteer)
	}
	if !steerNoSteer.Disabled {
		t.Fatalf("expected btn-send-turn (Steer ↵) disabled when running && !canSteer: %+v", steerNoSteer)
	}
	if err := tt.Click("Queue"); err != nil {
		t.Fatalf("click Queue on running && !canSteer thread: %v", err)
	}
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (1)") && tt.HasText("Queue while steer unsupported")
	}, "Queue button actionable when running && !canSteer at 920x580")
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

	// 1. Start at 1440x900: effective widths match preferred custom widths (280 / 480).
	tt := ui.NewTester(app.View, 1440, 900)
	if app.PreferredSidebarWidth() != 280 || app.PreferredRightPanelWidth() != 480 {
		t.Fatalf("loaded preferred widths = (%.0f, %.0f), want (280, 480)",
			app.PreferredSidebarWidth(), app.PreferredRightPanelWidth())
	}
	if app.SidebarWidth() != 280 || app.RightPanelWidth() != 480 {
		t.Fatalf("1440x900 effective widths = (%.0f, %.0f), want (280, 480)",
			app.SidebarWidth(), app.RightPanelWidth())
	}

	// 2. Shrink to 920x580: effective widths clamp cleanly, preferred widths stay untouched!
	tt.SetSize(920, 580)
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
	tt.SetSize(1440, 900)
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
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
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
	tt.ClickAt(planHdrRect.X+planHdrRect.W/2, planHdrRect.Y+planHdrRect.H/2)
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
	tt.ClickAt(sendBtnZH.Bounds.X+sendBtnZH.Bounds.W/2, sendBtnZH.Bounds.Y+sendBtnZH.Bounds.H/2)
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
	tt.ClickAt(sendBtnEN.Bounds.X+sendBtnEN.Bounds.W/2, sendBtnEN.Bounds.Y+sendBtnEN.Bounds.H/2)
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
// Non-Visual Bug #2: Live-pool handoff delayed snapshot preserves active thread
// without resetting to index 0, then auto-switches once target thread arrives
// -----------------------------------------------------------------------------
func TestLivePoolHandoffDelayedSnapshotPreservesTargetThread(t *testing.T) {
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
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
		{
			ID: "sess-1", ProjectID: "proj-del", HostID: srv.hostID, WorktreeID: "wt-del",
			Title: "Index One Source Session", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
			CreatedAt:    now.Add(-1 * time.Minute), UpdatedAt: now,
		},
	}
	srv.handoffDelayAdd = true
	srv.handoffCustomChildID = "sess-handoff-new"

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

	// Open Handoff modal and submit; mock server returns sess-handoff-new BEFORE adding it to srv.sessions.
	tt.Type(" sh")
	if !app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal open")
	}
	tt.Type("Delayed Handoff Child")
	if err := tt.Click("Create Handoff Thread"); err != nil {
		t.Fatalf("click Create Handoff Thread: %v", err)
	}

	// Wait until pool.HandoffSession completes RPC (without rendering a frame yet).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := pool.Snapshot().Sessions["sess-handoff-new"]; ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := pool.Snapshot().Sessions["sess-handoff-new"]; !ok {
		t.Fatal("timed out waiting for session.handoff RPC response")
	}

	// Simulate delayed snapshot visibility where pool.Snapshot() does not contain sess-handoff-new yet
	// when drainPendingAsyncState + intermediate syncFromPool ticks run.
	if err := pool.ArchiveSession(context.Background(), srv.hostID, "sess-handoff-new", true); err != nil {
		t.Fatalf("simulate delayed snapshot absence: %v", err)
	}
	if _, stillThere := pool.Snapshot().Sessions["sess-handoff-new"]; stillThere {
		t.Fatal("expected sess-handoff-new absent from snapshot during delayed window")
	}

	// Drain pending handoff result (modal closes, awaitingHandoffThreadID="sess-handoff-new" latched).
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return !app.IsHandoffModalOpen()
	}, "handoff modal closed after RPC")

	// Intermediate syncFromPool ticks must NOT reset active selection to index 0 (sess-0)!
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("intermediate sync reset active selection to %q (wanted 'sess-1', never 'sess-0')", app.Vim().ActiveTarget())
	}
	app.SyncFromPool()
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("second intermediate syncFromPool reset active selection to %q, want 'sess-1'", app.Vim().ActiveTarget())
	}
	// Even an unrelated event on sess-0 must keep active selection on sess-1 while awaiting sess-handoff-new.
	srv.pushEvent("sess-0", "t-bg", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-bg", Role: protocol.RoleAssistant, Content: "Background update on index 0",
	})
	tt.Frame()
	app.SyncFromPool()
	tt.Frame()
	if app.Vim().ActiveTarget() != "sess-1" {
		t.Fatalf("unrelated event on sess-0 caused reset to %q while awaiting handoff target", app.Vim().ActiveTarget())
	}

	// Now publish sess-handoff-new into srv.sessions and notify/sync pool -> app auto-switches to sess-handoff-new!
	childSess := protocol.Session{
		ID:              "sess-handoff-new",
		ProjectID:       "proj-del",
		HostID:          srv.hostID,
		WorktreeID:      "wt-del",
		ParentSessionID: "sess-1",
		Title:           "Delayed Handoff Child",
		Harness:         protocol.HarnessCodex,
		Status:          protocol.SessionIdle,
		Capabilities:    protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
		CreatedAt:       time.Now().UTC(),
		UpdatedAt:       time.Now().UTC(),
	}
	srv.mu.Lock()
	srv.sessions = append(srv.sessions, childSess)
	srv.mu.Unlock()
	if _, err := pool.ListSessions(context.Background(), srv.hostID, "proj-del", false); err != nil {
		t.Fatalf("pool.ListSessions with newly published handoff child: %v", err)
	}

	waitForCondition(t, tt, 3*time.Second, func() bool {
		return app.Vim().ActiveTarget() == "sess-handoff-new" && tt.HasText("Delayed Handoff Child")
	}, "auto-switch to sess-handoff-new once published in snapshot")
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
			return tl != nil && len(tl.Messages) > 0 && tl.Messages[0].Streaming && tt.HasText("■ Stop")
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
		if !tt.HasText("Working (1)") {
			t.Fatalf("expected sidebar attention bucket Working (1) to match unified running state; texts=%v", tt.Texts())
		}

		// UI must reflect running state: ■ Stop, Queue, and disabled Steer ↵.
		stopAcc := requireAccess(t, tt, ui.RoleButton, "■ Stop")
		if stopAcc.Disabled {
			t.Fatalf("expected ■ Stop enabled on streaming thread: %+v", stopAcc)
		}
		requireAccess(t, tt, ui.RoleButton, "Queue")
		steerAcc := requireAccess(t, tt, ui.RoleButton, "Steer ↵")
		if !steerAcc.Disabled {
			t.Fatalf("expected Steer ↵ disabled when streaming && !CanSteer: %+v", steerAcc)
		}

		// ActionComposerSubmit (<Enter>) must agree 100% with UI: block with unsupported-steer toast, NOT send turn.start!
		tt.Type("i")
		tt.Type("Should be blocked by unified running check")
		tt.Key(0, ui.KeyEnter)
		tt.Frame()

		if !tt.HasText("This harness does not support mid-turn steering") {
			t.Fatalf("expected unsupported-steer toast on submit during streaming; texts=%v", tt.Texts())
		}
		srv.mu.Lock()
		starts := len(srv.startedTurns)
		steers := len(srv.steeredCalls)
		srv.mu.Unlock()
		if starts != 0 || steers != 0 {
			t.Fatalf("expected 0 turn.start and 0 turn.steer calls when blocked, got start=%d steer=%d", starts, steers)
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
			return tl != nil && len(tl.Messages) > 0 && tl.Messages[0].Streaming && tt.HasText("■ Stop")
		}, "steerable streaming delta projected into running UI")
		tt.Advance(2 * time.Second)
		if !tt.HasText("Steerable live stream tokens…") {
			t.Fatalf("expected steerable streaming delta text revealed; texts=%v", tt.Texts())
		}

		if pool.Snapshot().Sessions["sess-u-steer"].Status != protocol.SessionIdle {
			t.Fatalf("precondition failed: expected Status=SessionIdle")
		}

		// Type draft -> Steer ↵ is enabled; <Enter> submits as turn.steer (NOT turn.start)!
		tt.Type("i")
		tt.Type("Steer during transient idle snapshot")
		steerAcc := requireAccess(t, tt, ui.RoleButton, "Steer ↵")
		if steerAcc.Disabled {
			t.Fatalf("expected Steer ↵ enabled when streaming && CanSteer: %+v", steerAcc)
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
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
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

	texts := tt.Texts()
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"引导", "立即引导", "Enter 引导"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("zh-CN running view missing unified steer term %q; texts=%v", want, texts)
		}
	}
	checkNoZhuanXiangAndNoTelemetry("zh-CN-running-queued")

	// Send a mid-turn steer so the steered badge ("↳ 中途引导") also renders, then check texts.
	tt.Type("i")
	tt.Type("请优先修复中文术语")
	tt.Key(0, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("请优先修复中文术语") && tt.HasText("↳ 中途引导")
	}, "zh-CN steered message badge rendered")
	tt.Key(0, ui.KeyEscape)
	checkNoZhuanXiangAndNoTelemetry("zh-CN-after-steer")

	// Also verify unsupported-steer error toast on non-steerable session uses "中途引导" (never "转向").
	if err := tt.Click("中文禁止引导提示"); err != nil {
		t.Fatalf("select zh no-steer session: %v", err)
	}
	tt.Type("i")
	tt.Type("触发不支持引导提示")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("不支持中途引导") {
		t.Fatalf("expected zh-CN unsupported-steer toast with '不支持中途引导'; texts=%v", tt.Texts())
	}
	checkNoZhuanXiangAndNoTelemetry("zh-CN-unsupported-steer-toast")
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
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
			CreatedAt:    now, UpdatedAt: now,
		},
		{
			ID: "sess-plan-b", ProjectID: "proj-plan-race", HostID: srv.hostID, WorktreeID: "wt-race",
			Title: "Plan Session Beta", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			Capabilities: protocol.Capabilities{CanSteer: true, CanFork: true, SupportsCancel: true},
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

	// 1. On sess-plan-a, open Plan tab in edit mode, delete a step, and start a gated plan.update RPC.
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
	tt.ClickAt(sendingB.Bounds.X+sendingB.Bounds.W/2, sendingB.Bounds.Y+sendingB.Bounds.H/2)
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
