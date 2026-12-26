package gui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type peekMockDaemon struct {
	*statusDotMockDaemon
	respMu        sync.Mutex
	approvalResps []protocol.RespondApprovalParams
}

func newPeekMockDaemon() *peekMockDaemon {
	return &peekMockDaemon{
		statusDotMockDaemon: newStatusDotMockDaemon(),
	}
}

func (d *peekMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := pipePair()
	s2cR, s2cW := pipePair()
	cli := newStatusDotPipeStream(s2cR, c2sW)
	srv := newStatusDotPipeStream(c2sR, s2cW)
	go d.servePeek(srv)
	return cli, nil
}

func pipePair() (*pipeReaderAlias, *pipeWriterAlias) {
	return newPipePairImpl()
}

func (d *peekMockDaemon) servePeek(st *statusDotPipeStream) {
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
				DaemonVersion: "0.1.0-peek",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: d.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			d.mu.Lock()
			d.activeSrv = st
			d.mu.Unlock()
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			d.mu.Lock()
			out := append([]protocol.Project(nil), d.projects...)
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			out := append([]protocol.WorktreeInfo(nil), d.worktrees[p.ProjectID]...)
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			var out []protocol.Session
			for _, sess := range d.sessions {
				if p.ProjectID == "" || sess.ProjectID == p.ProjectID {
					out = append(out, sess)
				}
			}
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodApprovalList:
			d.mu.Lock()
			var out []protocol.ApprovalRequest
			for _, list := range d.approvals {
				out = append(out, list...)
			}
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodApprovalRespond:
			var p protocol.RespondApprovalParams
			_ = json.Unmarshal(req.Params, &p)
			d.respMu.Lock()
			d.approvalResps = append(d.approvalResps, p)
			d.respMu.Unlock()

			d.mu.Lock()
			if list := d.approvals[p.SessionID]; len(list) > 0 {
				kept := list[:0]
				for _, item := range list {
					if item.ApprovalID != p.ApprovalID {
						kept = append(kept, item)
					}
				}
				if len(kept) == 0 {
					delete(d.approvals, p.SessionID)
				} else {
					d.approvals[p.SessionID] = kept
				}
			}
			d.mu.Unlock()

			sendOK(map[string]any{"ok": true})
			d.pushEvent(p.SessionID, "t-resp", protocol.EventApprovalResolved, protocol.ApprovalResolution{
				ApprovalID: p.ApprovalID,
				SessionID:  p.SessionID,
				Decision:   p.Decision,
				Answers:    p.Answers,
				ResolvedAt: time.Now().UTC(),
			})
		case protocol.MethodSessionSetState:
			var p protocol.SetSessionStateParams
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			d.setStateCalls = append(d.setStateCalls, p)
			var updated protocol.Session
			for i := range d.sessions {
				if d.sessions[i].ID == p.SessionID {
					if p.Unread != nil {
						d.sessions[i].Unread = *p.Unread
					}
					if p.Muted != nil {
						d.sessions[i].Muted = *p.Muted
					}
					updated = d.sessions[i]
					break
				}
			}
			d.mu.Unlock()
			sendOK(updated)
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func (d *peekMockDaemon) recordedApprovals() []protocol.RespondApprovalParams {
	d.respMu.Lock()
	defer d.respMu.Unlock()
	out := make([]protocol.RespondApprovalParams, len(d.approvalResps))
	copy(out, d.approvalResps)
	return out
}

func connectPeekPool(t *testing.T, srv *peekMockDaemon) *client.Pool {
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
	}, "tok-peek"); err != nil {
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
		_, _ = pool.ListWorktrees(ctx, srv.hostID, proj.ID)
		_, _ = pool.ListSessions(ctx, srv.hostID, proj.ID, false)
	}
	_, _ = pool.ListApprovals(ctx, srv.hostID, "")
	return pool
}

func TestPeekOverlayOpenNavigateDeferResolveAndAutoCloseWithoutChangingActiveThread(t *testing.T) {
	baseNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	srv := newPeekMockDaemon()
	srv.projects = []protocol.Project{
		{ID: "proj-peek", HostID: srv.hostID, Name: "skein", RootPath: "/ws/skein", DefaultBranch: "main"},
	}
	srv.worktrees["proj-peek"] = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: "proj-peek", Name: "main", Path: "/ws/skein", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-active", ProjectID: "proj-peek", HostID: srv.hostID, WorktreeID: "wt-main",
			Title: "Active Main Session", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: baseNow.Add(-10 * time.Minute), UpdatedAt: baseNow,
		},
		{
			ID: "sess-bg-cmd", ProjectID: "proj-peek", HostID: srv.hostID, WorktreeID: "wt-main",
			Title: "Background Build Session", Harness: protocol.HarnessOMP, Status: protocol.SessionWaitingApproval,
			CreatedAt: baseNow.Add(-15 * time.Minute), UpdatedAt: baseNow.Add(-3 * time.Minute),
		},
		{
			ID: "sess-bg-q", ProjectID: "proj-peek", HostID: srv.hostID, WorktreeID: "wt-main",
			Title: "Background Question Session", Harness: protocol.HarnessOpenCode, Status: protocol.SessionWaitingApproval,
			CreatedAt: baseNow.Add(-20 * time.Minute), UpdatedAt: baseNow.Add(-1 * time.Minute),
		},
	}
	srv.approvals["sess-bg-cmd"] = []protocol.ApprovalRequest{{
		ApprovalID: "appr-bg-1",
		SessionID:  "sess-bg-cmd",
		Kind:       protocol.ApprovalCommand,
		Command:    "git push --force-with-lease",
		Patch:      "--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+new",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionApproveSession, protocol.DecisionDeny},
		CreatedAt:  baseNow.Add(-3 * time.Minute),
	}}
	srv.approvals["sess-bg-q"] = []protocol.ApprovalRequest{{
		ApprovalID: "appr-bg-2",
		SessionID:  "sess-bg-q",
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Deploy target",
		Questions: []protocol.QuestionPrompt{
			{
				ID:       "env",
				Header:   "Target",
				Question: "Choose deployment environment",
				Options: []protocol.QuestionOption{
					{ID: "staging", Label: "Staging"},
					{ID: "prod", Label: "Production"},
				},
			},
			{
				ID:        "notes",
				Header:    "Notes",
				Question:  "Optional note",
				Skippable: true,
			},
		},
		Options:   []protocol.ApprovalDecision{protocol.DecisionAnswer},
		CreatedAt: baseNow.Add(-1 * time.Minute),
	}}

	pool := connectPeekPool(t, srv)
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return baseNow })

	tt := ui.NewTester(app.View, 1380, 920)
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.PendingApprovalCount() == 2 && app.findThread(srv.hostID, "sess-active") != nil
	}, "both background approvals projected into app.allPendingApprovals")

	// Anchor activeThreadID on sess-active; Peek MUST NOT mutate it while triaging background sessions.
	app.selectActiveThread(app.findThread(srv.hostID, "sess-active"))
	tt.Frame()
	if got := app.ActiveThreadID(); got != "sess-active" {
		t.Fatalf("expected activeThreadID=sess-active, got %q", got)
	}

	// 1. Sidebar Peek badge renders and opens Peek overlay without changing activeThreadID.
	peekBadge, okBadge := tt.AccessByRole(ui.RoleButton, "Peek pending approvals (2)")
	if !okBadge {
		t.Fatalf("missing sidebar Peek trigger badge; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: peekBadge.Bounds.X + peekBadge.Bounds.W/2, Y: peekBadge.Bounds.Y + peekBadge.Bounds.H/2})
	if !app.IsPeekOverlayOpen() {
		t.Fatal("expected Peek overlay open after clicking sidebar badge")
	}
	if got := app.ActiveThreadID(); got != "sess-active" {
		t.Fatalf("opening Peek must not change activeThreadID, got %q", got)
	}
	if got := app.PeekSelectedApprovalID(); got != "appr-bg-1" {
		t.Fatalf("expected oldest approval appr-bg-1 first (chrono ascending), got %q", got)
	}
	for _, want := range []string{"Peek approvals", "1 / 2", "Background Build Session", "Waiting 3m", "git push --force-with-lease", "Details"} {
		if !tt.HasText(want) {
			t.Fatalf("Peek overlay missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Expand & collapse diff patch details inside Peek.
	if err := tt.Click("Details"); err != nil {
		t.Fatalf("click Details toggle: %v", err)
	}
	if !tt.HasText("Hide details") || !tt.HasText("--- a/main.go") {
		t.Fatalf("expected diff patch preview expanded; texts=%v", tt.Texts())
	}
	if err := tt.Click("Hide details"); err != nil {
		t.Fatalf("click Hide details: %v", err)
	}

	// 2. Navigate forward to item 2/2 (structured question) via Next button & back via Prev.
	if err := tt.Click("Next"); err != nil {
		t.Fatalf("click Next: %v", err)
	}
	if app.PeekSelectedApprovalID() != "appr-bg-2" {
		t.Fatalf("expected appr-bg-2 after Next, got %q", app.PeekSelectedApprovalID())
	}
	for _, want := range []string{"2 / 2", "Background Question Session", "Choose deployment environment", "Staging"} {
		if !tt.HasText(want) {
			t.Fatalf("Peek question view missing %q; texts=%v", want, tt.Texts())
		}
	}
	if err := tt.Click("Previous"); err != nil {
		t.Fatalf("click Previous: %v", err)
	}
	if app.PeekSelectedApprovalID() != "appr-bg-1" {
		t.Fatalf("expected appr-bg-1 after Previous, got %q", app.PeekSelectedApprovalID())
	}

	// 3. Pressing Esc defers current item (appr-bg-1) and advances to non-deferred appr-bg-2;
	//    pressing Esc again defers appr-bg-2 and closes Peek while keeping both in Needs You.
	tt.Key(0, ui.KeyEscape)
	if !app.IsPeekOverlayOpen() || app.PeekSelectedApprovalID() != "appr-bg-2" {
		t.Fatalf("expected Esc to defer appr-bg-1 and advance to appr-bg-2; open=%v sel=%q", app.IsPeekOverlayOpen(), app.PeekSelectedApprovalID())
	}
	if !app.PeekDeferredIDs()["appr-bg-1"] {
		t.Fatal("expected appr-bg-1 recorded in peekDeferredIDs")
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsPeekOverlayOpen() {
		t.Fatal("expected second Esc to close Peek when all items deferred")
	}
	if app.PendingApprovalCount() != 2 {
		t.Fatalf("deferred approvals must remain in Needs You queue, got count=%d", app.PendingApprovalCount())
	}

	// 4. Re-open Peek via ActionApprovalPeekToggle (<Leader>ak), resolve appr-bg-1 for sess-bg-cmd!
	if err := app.Vim().Registry().Execute(vim.ActionApprovalPeekToggle, nil); err != nil {
		t.Fatalf("execute ActionApprovalPeekToggle: %v", err)
	}
	tt.Frame()
	if !app.IsPeekOverlayOpen() {
		t.Fatal("expected Peek reopened via ActionApprovalPeekToggle")
	}
	if err := app.Vim().Registry().Execute(vim.ActionApprovalOnce, nil); err != nil {
		t.Fatalf("execute ActionApprovalOnce in Peek: %v", err)
	}
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.PendingApprovalCount() == 1 && app.PeekSelectedApprovalID() == "appr-bg-2"
	}, "appr-bg-1 resolved and Peek advanced to appr-bg-2")

	resps := srv.recordedApprovals()
	if len(resps) != 1 || resps[0].SessionID != "sess-bg-cmd" || resps[0].ApprovalID != "appr-bg-1" || resps[0].Decision != protocol.DecisionApproveOnce {
		t.Fatalf("unexpected first approval response: %+v", resps)
	}
	if got := app.ActiveThreadID(); got != "sess-active" {
		t.Fatalf("resolving background approval via Peek must keep activeThreadID=sess-active, got %q", got)
	}

	// 5. Answer structured question inside Peek (select Staging -> Next -> Submit) -> auto-closes Peek!
	if err := tt.Click("Staging"); err != nil {
		t.Fatalf("click Staging option: %v", err)
	}
	if err := tt.Click("Next"); err != nil {
		t.Fatalf("click question Next step: %v", err)
	}
	if err := tt.Click("Submit"); err != nil {
		t.Fatalf("click Submit: %v", err)
	}
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.PendingApprovalCount() == 0 && !app.IsPeekOverlayOpen()
	}, "last approval resolved and Peek auto-closed")

	resps = srv.recordedApprovals()
	if len(resps) != 2 || resps[1].SessionID != "sess-bg-q" || resps[1].ApprovalID != "appr-bg-2" || resps[1].Decision != protocol.DecisionAnswer {
		t.Fatalf("unexpected question approval response: %+v", resps)
	}
	if got := app.ActiveThreadID(); got != "sess-active" {
		t.Fatalf("auto-closing Peek after resolving last approval must preserve activeThreadID=sess-active, got %q", got)
	}

	// Zero reactive hygiene violations.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}
}

func TestPeekOpenSessionButtonJumpsAndClosesPeek(t *testing.T) {
	baseNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return baseNow })

	// Smoke projects have sess-mygo-smoke (idle) and sess-ssh-pinning (waiting approval).
	smoke := app.threadByID("sess-mygo-smoke")
	if smoke == nil {
		t.Fatal("missing smoke thread sess-mygo-smoke")
	}
	app.selectActiveThread(smoke)

	tt := ui.NewTester(app.View, 1380, 900)
	app.OpenPeekOverlay("")
	tt.Frame()
	if !app.IsPeekOverlayOpen() {
		t.Fatal("expected Peek open")
	}
	if app.ActiveThreadID() != "sess-mygo-smoke" {
		t.Fatalf("expected activeThreadID unchanged while peeking, got %q", app.ActiveThreadID())
	}

	if err := tt.Click("Open session"); err != nil {
		t.Fatalf("click Open session: %v", err)
	}
	if app.IsPeekOverlayOpen() {
		t.Fatal("expected Peek closed after Open session")
	}
	if app.ActiveThreadID() != "sess-ssh-pinning" {
		t.Fatalf("expected activeThreadID switched to sess-ssh-pinning, got %q", app.ActiveThreadID())
	}
}

func TestPeekAutoSummonQuietWindowDefersWhileTypingAndOpensAfterSilence(t *testing.T) {
	curNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	srv := newPeekMockDaemon()
	srv.projects = []protocol.Project{
		{ID: "proj-q", HostID: srv.hostID, Name: "skein", RootPath: "/ws/skein", DefaultBranch: "main"},
	}
	srv.worktrees["proj-q"] = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: "proj-q", Name: "main", Path: "/ws/skein", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID: "sess-front", ProjectID: "proj-q", HostID: srv.hostID, WorktreeID: "wt-main",
			Title: "Foreground Typing", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			CreatedAt: curNow.Add(-5 * time.Minute), UpdatedAt: curNow,
		},
		{
			ID: "sess-back", ProjectID: "proj-q", HostID: srv.hostID, WorktreeID: "wt-main",
			Title: "Background Approval", Harness: protocol.HarnessOMP, Status: protocol.SessionRunning,
			CreatedAt: curNow.Add(-10 * time.Minute), UpdatedAt: curNow.Add(-1 * time.Minute),
		},
	}

	pool := connectPeekPool(t, srv)
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return curNow })

	tt := ui.NewTester(app.View, 1380, 900)
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.findThread(srv.hostID, "sess-front") != nil && app.findThread(srv.hostID, "sess-back") != nil
	}, "sessions hydrated")
	app.selectActiveThread(app.findThread(srv.hostID, "sess-front"))
	tt.Frame()

	// 1. Default AutoSummonPeek == false (User A1): arriving approval must NOT auto-open Peek.
	if app.AutoSummonPeekEnabled() {
		t.Fatal("expected AutoSummonPeekEnabled() == false by default")
	}
	srv.pushEvent("sess-back", "t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-default-off",
		SessionID:  "sess-back",
		Kind:       protocol.ApprovalCommand,
		Command:    "echo hi",
		CreatedAt:  curNow,
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.PendingApprovalCount() == 1
	}, "first background approval synced")
	if app.IsPeekOverlayOpen() || app.HasPendingAutoSummon() {
		t.Fatal("AutoSummonPeek=false must not auto-open or arm Peek")
	}

	// 2. Enable AutoSummonPeek, record typing at t=0, push second approval at t+200ms.
	app.setAutoSummonPeekPreference(true)
	app.RecordUserTypingForTest(curNow)

	curNow = curNow.Add(200 * time.Millisecond)
	srv.pushEvent("sess-back", "t2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-quiet-1",
		SessionID:  "sess-back",
		Kind:       protocol.ApprovalCommand,
		Command:    "npm publish",
		CreatedAt:  curNow,
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return app.PendingApprovalCount() == 2
	}, "second background approval synced")

	if app.IsPeekOverlayOpen() {
		t.Fatal("Peek must NOT open mid-keystroke within QUIET_MS=1000ms")
	}
	if !app.HasPendingAutoSummon() {
		t.Fatal("expected pending auto-summon timer armed during quiet window")
	}

	// At t+600ms (still < 1000ms since last typing at t=0): must NOT fire.
	curNow = curNow.Add(400 * time.Millisecond)
	if app.FlushAutoSummonPeekForTest(curNow) || app.IsPeekOverlayOpen() {
		t.Fatal("Peek must stay deferred at 600ms (< 1000ms quiet window)")
	}

	// User types again at t+700ms: pushes quiet window deadline to t+1700ms!
	curNow = curNow.Add(100 * time.Millisecond)
	app.RecordUserTypingForTest(curNow)

	// At t+1400ms (700ms since last keystroke): still NOT open.
	curNow = curNow.Add(700 * time.Millisecond)
	if app.FlushAutoSummonPeekForTest(curNow) || app.IsPeekOverlayOpen() {
		t.Fatal("Peek must stay deferred when user kept typing (only 700ms silent)")
	}

	// At t+1700ms (full 1000ms of silence): fires cleanly and opens Peek targeting appr-quiet-1!
	curNow = curNow.Add(300 * time.Millisecond)
	if !app.FlushAutoSummonPeekForTest(curNow) || !app.IsPeekOverlayOpen() {
		t.Fatal("expected Peek to auto-summon after 1 full second of typing silence")
	}
	if got := app.PeekSelectedApprovalID(); got != "appr-quiet-1" {
		t.Fatalf("expected auto-summoned Peek focused on appr-quiet-1, got %q", got)
	}
	if got := app.ActiveThreadID(); got != "sess-front" {
		t.Fatalf("auto-summon must preserve activeThreadID=sess-front, got %q", got)
	}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), "npm publish") {
		t.Fatalf("expected auto-summoned Peek to render npm publish; texts=%v", tt.Texts())
	}
}

func TestPeek1HzTickPreservesQuestionInputAndScrollAndInlineApprovalDetails(t *testing.T) {
	curNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return curNow })

	// 1. P0-3: Open Peek on a structured question approval, focus its TextInput,
	//    and advance the 1Hz age ticker — the waiting clock updates in-place with
	//    zero panel/input teardown and zero focus loss.
	qReq := protocol.ApprovalRequest{
		ApprovalID: "appr-peek-tick-q",
		SessionID:  "sess-bg-q",
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Confirm deployment target",
		CreatedAt:  curNow.Add(-10 * time.Second),
		Questions: []protocol.QuestionPrompt{
			{
				ID:          "env",
				Header:      "Target",
				Question:    "Enter target environment name",
				Placeholder: "staging or prod",
			},
		},
	}
	// Clear smoke thread pending approvals and attach our structured question to a background thread.
	for _, th := range app.flatThreads {
		th.PendingApproval = nil
	}
	bgThread := &threadItem{
		ID:              "sess-bg-q",
		ProjectID:       app.projects[0].ID,
		ProjectName:     app.projects[0].Name,
		HostID:          app.projects[0].HostID,
		Title:           "Background Deploy",
		Harness:         protocol.HarnessCodex,
		Status:          protocol.SessionWaitingApproval,
		UpdatedAt:       curNow.Add(-10 * time.Second),
		PendingApproval: &qReq,
	}
	app.sidebarOpen = false
	app.projects[0].Threads = append(app.projects[0].Threads, bgThread)
	app.rebuildFlatThreads()
	app.OpenPeekOverlay("appr-peek-tick-q")

	tt := ui.NewTester(app.View, 1180, 760)
	if !tt.HasText("Waiting 10s") {
		t.Fatalf("expected initial waiting elapsed badge 'Waiting 10s'; texts=%v", tt.Texts())
	}

	inputAcc, ok := tt.AccessByRole(ui.RoleTextField, "Enter target environment name")
	if !ok {
		// Fall back to matching by placeholder if accessible name differs.
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleTextField && a.Placeholder == "staging or prod" {
				inputAcc = a
				ok = true
				break
			}
		}
	}
	if !ok {
		t.Fatalf("expected Peek question text field; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: inputAcc.Bounds.X + inputAcc.Bounds.W/2, Y: inputAcc.Bounds.Y + inputAcc.Bounds.H/2})
	tt.Type("stag")

	// Advance clock by 25s and trigger 1Hz tick — must NOT rebuild Peek panel or drop focus!
	madeBeforeTick := tt.Stats().Made
	curNow = curNow.Add(25 * time.Second)
	app.NotifySidebarAgeTickForTest()
	tt.Frame()
	if gotMade := tt.Stats().Made; gotMade != madeBeforeTick {
		t.Fatalf("1Hz sidebarAgeTickRev must NOT tear down or recreate Peek overlay nodes: made before=%d after=%d", madeBeforeTick, gotMade)
	}
	if !tt.HasText("Waiting 35s") {
		t.Fatalf("expected leaf elapsed timer updated to 'Waiting 35s'; texts=%v", tt.Texts())
	}
	// Typing immediately continues into the same focused input without re-clicking.
	tt.Type("ing")
	if got := app.questionDrafts["appr-peek-tick-q"].otherSig.Peek(); got != "staging" {
		t.Fatalf("expected uninterrupted typing across 1Hz tick -> %q, got %q", "staging", got)
	}

	// 2. P1-2: Long multi-line risk approval in Peek keeps Approve/Deny buttons
	//    strictly inside viewport height (never pushed offscreen!).
	longCmd := strings.Repeat("go test -v ./internal/very/long/package/path/line\n", 36)
	longMsg := strings.Repeat("Detailed security review notice line explaining scope and impact.\n", 28)
	bgThread.PendingApproval = &protocol.ApprovalRequest{
		ApprovalID: "appr-peek-long",
		SessionID:  bgThread.ID,
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryCommand,
		Command:    longCmd,
		Message:    longMsg,
		Cwd:        "/ws/skein",
		FilePaths:  []string{"apps/desktop/internal/gui/peek_overlay.go"},
		CreatedAt:  curNow.Add(-5 * time.Second),
		Options: []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionDeny,
		},
	}
	app.ClosePeekOverlay()
	app.OpenPeekOverlay("appr-peek-long")
	ttCompact := ui.NewTester(app.View, 920, 580)
	for _, btnName := range []string{"Approve [y]", "Deny [d]"} {
		acc, ok := ttCompact.AccessByRole(ui.RoleButton, btnName)
		if !ok {
			t.Fatalf("missing Peek action button %q on 920x580; texts=%v", btnName, ttCompact.Texts())
		}
		if acc.Bounds.Y < 0 || acc.Bounds.Y+acc.Bounds.H > 580 {
			t.Fatalf("Peek action button %q clipped vertically on 920x580: bounds=%+v", btnName, acc.Bounds)
		}
	}

	// 3. P1-9: Active thread's inline risk approval banner supports Details toggle drawer.
	bgThread.PendingApproval = nil
	app.ClosePeekOverlay()
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = &protocol.ApprovalRequest{
		ApprovalID: "appr-inline-details",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryCommand,
		Command:    "git push --force-with-lease origin feat/test",
		Cwd:        "/ws/skein-worktree",
		FilePaths:  []string{"internal/client/pool.go"},
		Patch:      "@@ -1,2 +1,2 @@\n-old\n+new",
	}
	app.notifyAll()
	ttInline := ui.NewTester(app.View, 1280, 820)
	if ttInline.HasText("/ws/skein-worktree") {
		t.Fatal("expected inline approval details drawer collapsed by default")
	}
	if err := ttInline.Click("Details"); err != nil {
		t.Fatalf("click inline approval Details toggle: %v", err)
	}
	for _, want := range []string{"/ws/skein-worktree", "internal/client/pool.go", "@@ -1,2 +1,2 @@", "Hide details"} {
		if !ttInline.HasText(want) {
			t.Fatalf("expanded inline approval details missing %q; texts=%v", want, ttInline.Texts())
		}
	}
	if !app.peekDetailsExpanded["appr-inline-details"] {
		t.Fatal("expected inline approval details expansion persisted in peekDetailsExpanded")
	}
	if err := ttInline.Click("Hide details"); err != nil {
		t.Fatalf("collapse inline approval Details toggle: %v", err)
	}
	if ttInline.HasText("/ws/skein-worktree") {
		t.Fatal("expected inline approval details collapsed after clicking Hide details")
	}
}
