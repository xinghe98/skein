package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type sessionLaunchMockServer struct {
	mu              sync.Mutex
	seq             atomic.Uint64
	sessionSeq      atomic.Uint64
	createSeq       atomic.Uint64
	activeSrv       *railPipeStream
	sessions        []protocol.Session
	createGate      chan struct{}
	createStartedCh chan struct{}
	createErr       *protocol.RPCError
	turnGate        chan struct{}
	turnStartedCh   chan struct{}
}

func newSessionLaunchMockServer() *sessionLaunchMockServer {
	now := time.Now().UTC()
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	return &sessionLaunchMockServer{
		createStartedCh: make(chan struct{}, 4),
		turnStartedCh:   make(chan struct{}, 4),
		sessions: []protocol.Session{
			{
				ID:           "sess-existing",
				ProjectID:    "proj-launch",
				HostID:       "host-launch",
				WorktreeID:   "wt-launch-main",
				Title:        "Existing conversation",
				Harness:      protocol.HarnessCodex,
				Model:        "gpt-5.3-codex",
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-5 * time.Minute),
				UpdatedAt:    now.Add(-1 * time.Minute),
			},
			{
				ID:           "sess-sibling",
				ProjectID:    "proj-launch",
				HostID:       "host-launch",
				WorktreeID:   "wt-launch-main",
				Title:        "Sibling conversation",
				Harness:      protocol.HarnessCodex,
				Model:        "gpt-5.3-codex",
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now.Add(-10 * time.Minute),
				UpdatedAt:    now.Add(-3 * time.Minute),
			},
		},
	}
}

func (m *sessionLaunchMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *sessionLaunchMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	m.mu.Lock()
	m.activeSrv = srv
	m.mu.Unlock()
	go m.serve(srv)
	return cli, nil
}

func (m *sessionLaunchMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
	m.mu.Lock()
	srv := m.activeSrv
	m.mu.Unlock()
	if srv == nil {
		return
	}
	seq := m.seq.Add(1)
	sseq := m.sessionSeq.Add(1)
	env, err := protocol.NewEventEnvelope(seq, sseq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, env)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *sessionLaunchMockServer) serve(s *railPipeStream) {
	defer s.Close()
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
	sendErr := func(reqID json.RawMessage, rpcErr *protocol.RPCError) {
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
			sendOK(reqID, protocol.AuthHandshakeResponse{
				HostID:        "host-launch",
				HostName:      "launchbox",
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
				{
					ID:            "proj-launch",
					HostID:        "host-launch",
					Name:          "launch-repo",
					RootPath:      "/tmp/launch-repo",
					DefaultBranch: "main",
				},
			})
		case protocol.MethodSessionList:
			m.mu.Lock()
			list := append([]protocol.Session(nil), m.sessions...)
			m.mu.Unlock()
			sendOK(reqID, list)
		case protocol.MethodSessionCreate:
			select {
			case m.createStartedCh <- struct{}{}:
			default:
			}
			m.mu.Lock()
			gate := m.createGate
			rpcErr := m.createErr
			m.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if rpcErr != nil {
				sendErr(reqID, rpcErr)
				continue
			}
			var p protocol.CreateSessionParams
			_ = json.Unmarshal(req.Params, &p)
			n := m.createSeq.Add(1)
			now := time.Now().UTC()
			created := protocol.Session{
				ID:           fmt.Sprintf("sess-created-%d", n),
				ProjectID:    p.ProjectID,
				HostID:       "host-launch",
				WorktreeID:   "wt-launch-main",
				Title:        p.Title,
				Harness:      p.Harness,
				Model:        p.Model,
				Status:       protocol.SessionIdle,
				Capabilities: caps,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if created.ProjectID == "" {
				created.ProjectID = "proj-launch"
			}
			if created.Harness == "" {
				created.Harness = protocol.HarnessCodex
			}
			if created.Title == "" {
				created.Title = "New thread"
			}
			m.mu.Lock()
			m.sessions = append([]protocol.Session{created}, m.sessions...)
			m.mu.Unlock()
			sendOK(reqID, created)
		case protocol.MethodTurnStart:
			var p struct {
				protocol.StartTurnParams
				ClientMsgID string `json:"client_msg_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			select {
			case m.turnStartedCh <- struct{}{}:
			default:
			}
			m.mu.Lock()
			gate := m.turnGate
			m.mu.Unlock()
			if gate != nil {
				<-gate
			}
			sendOK(reqID, map[string]any{
				"turn_id":       "turn-launch-1",
				"session_id":    p.SessionID,
				"client_msg_id": p.ClientMsgID,
			})
		case protocol.MethodWorktreeList:
			sendOK(reqID, []protocol.WorktreeInfo{
				{
					ID:         "wt-launch-main",
					ProjectID:  "proj-launch",
					Name:       "main",
					Path:       "/tmp/launch-repo",
					Branch:     "main",
					BaseBranch: "main",
					IsMain:     true,
				},
			})
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func setupSessionLaunchHarness(t *testing.T, headless bool, locale string) (*sessionLaunchMockServer, *client.Pool, *App) {
	t.Helper()
	srv := newSessionLaunchMockServer()
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	t.Cleanup(func() { _ = pool.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-launch",
		Name:          "launchbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://launchbox",
		ZeroTelemetry: true,
	}, "tok-launch"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-launch"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListProjects(ctx, "host-launch"); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-launch", "proj-launch", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	// Seed a completed user + assistant turn on sess-existing so we can verify
	// old conversation messages immediately disappear when launching a new thread.
	srv.pushEvent("sess-existing", "turn-old-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-old-1",
		Prompt: "Old session prompt",
	})
	srv.pushEvent("sess-existing", "turn-old-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "asst-old-1",
		Role:      protocol.RoleAssistant,
		Delta:     "Old session reply body",
	})
	srv.pushEvent("sess-existing", "turn-old-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "turn-old-1",
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := pool.Snapshot()
		if tl := snap.Timelines["sess-existing"]; tl != nil && len(tl.Messages) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	app := New(Options{
		Headless:      headless,
		InitialLocale: locale,
		Pool:          pool,
	})
	t.Cleanup(func() { app.Close() })
	return srv, pool, app
}

func waitForGUI(t *testing.T, app *App, tt *ui.Tester, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		app.SyncFromPool()
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	app.SyncFromPool()
	tt.Frame()
	if !cond() {
		t.Fatalf("timed out waiting for %s; activeThreadID=%q draftMode=%v explicit=%v inFlight=%v texts=%v",
			desc, app.activeThreadID, app.draftProjectMode, app.draftProjectExplicit, app.sessionCreateInFlight, tt.Texts())
	}
}

func TestSessionLaunchImmediateExitFromActiveSessionPreservesDraftAndShowsMascotStage(t *testing.T) {
	srv, _, app := setupSessionLaunchHarness(t, true, "en-US")
	gate := make(chan struct{})
	srv.createGate = gate
	gateClosed := false
	defer func() {
		if !gateClosed {
			close(gate)
		}
	}()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return app.activeThread() != nil && app.activeThread().ID == "sess-existing" && tt.HasText("Old session reply body")
	}, "existing session mounted with messages")

	// Seed an unsaved draft + right-panel state on the outgoing session.
	app.composerDraft = "Preserve outgoing session draft"
	app.syncComposerFromDraft()
	app.planSteps = []protocol.PlanStep{{ID: "p1", Title: "Old plan step", Status: "in_progress"}}
	app.notifyWorkspace()
	tt.Frame()

	// Trigger New Thread while viewing sess-existing (CreateSession blocked on gate).
	if err := app.vim.Registry().Execute(vim.ActionNewThread, nil); err != nil {
		t.Fatalf("execute ActionNewThread: %v", err)
	}
	tt.Frame()

	// 1. Immediate UI-level exit from sess-existing.
	if !app.draftProjectMode || !app.draftProjectExplicit {
		t.Fatalf("expected draftProjectMode=true draftProjectExplicit=true immediately on launch, got mode=%v explicit=%v",
			app.draftProjectMode, app.draftProjectExplicit)
	}
	if app.activeThread() != nil || app.activeThreadID != "" {
		t.Fatalf("expected activeThread cleared immediately on launch, got id=%q th=%v", app.activeThreadID, app.activeThread())
	}
	if !app.sessionCreateInFlight {
		t.Fatal("expected sessionCreateInFlight == true while CreateSession is blocked")
	}
	if app.composerDraft != "" {
		t.Fatalf("expected live composer draft cleared after leaving session, got %q", app.composerDraft)
	}
	if saved := app.sessionDrafts["sess-existing"]; saved.Text != "Preserve outgoing session draft" {
		t.Fatalf("expected outgoing session draft saved in sessionDrafts, got %+v", saved)
	}
	if len(app.planSteps) != 0 {
		t.Fatalf("expected outgoing session planSteps reset on launch, got %+v", app.planSteps)
	}

	// 2. Old session's messages are hidden immediately.
	if tt.HasText("Old session prompt") || tt.HasText("Old session reply body") {
		t.Fatalf("old session messages must not remain visible during new-session launch; texts=%v", tt.Texts())
	}

	// 3. Centered animated mascot stage is shown; NO composer-starting-status below composer.
	wantStatus := "Starting codex session…"
	statusAcc, ok := tt.AccessByRole(ui.RoleStatus, wantStatus)
	if !ok {
		t.Fatalf("expected centered RoleStatus %q during launch; access=%+v", wantStatus, tt.AccessAll())
	}
	matches := 0
	var logBounds ui.Rect
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleLog {
			logBounds = acc.Bounds
		}
		if acc.Role == ui.RoleStatus && acc.Name == wantStatus {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("expected exactly 1 RoleStatus %q (centered stage only, no composer-starting-status), got %d", wantStatus, matches)
	}
	if statusAcc.Bounds.H < mascotStartingStageSize+Space3 {
		t.Fatalf("expected centered starting stage height >= %.1f for 76dp mascot + label, got %+v",
			mascotStartingStageSize+Space3, statusAcc.Bounds)
	}
	// Verify rich mascot pixels painted in the top 76dp of draft-starting-status, and NO static welcome mascot above it.
	centerX := statusAcc.Bounds.X + statusAcc.Bounds.W/2
	mascotArea := image.Rect(
		int(centerX-mascotStartingStageSize/2),
		int(statusAcc.Bounds.Y),
		int(centerX+mascotStartingStageSize/2),
		int(statusAcc.Bounds.Y+mascotStartingStageSize),
	)
	if distinct := countDistinctColorsInRect(tt.Image(), mascotArea); distinct < 24 {
		t.Fatalf("expected 76dp chibi mascot pixels inside %v, got only %d distinct colors", mascotArea, distinct)
	}
	aboveStage := image.Rect(
		int(logBounds.X+logBounds.W*0.20),
		int(logBounds.Y)+4,
		int(logBounds.X+logBounds.W*0.80),
		max(int(logBounds.Y)+8, int(statusAcc.Bounds.Y)-8),
	)
	if distinct := countDistinctColorsInRect(tt.Image(), aboveStage); distinct > 8 {
		t.Fatalf("expected static welcome mascot hidden above draft-starting-status in %v, got %d distinct colors", aboveStage, distinct)
	}

	// 4. Send button is a disabled 28x28 circular mascot button with painted mascot pixels.
	sendBtn, ok := tt.AccessByRole(ui.RoleButton, wantStatus)
	if !ok || !sendBtn.Disabled {
		t.Fatalf("expected disabled circular send button %q; ok=%v acc=%+v", wantStatus, ok, sendBtn)
	}
	if sendBtn.Bounds.W < 27 || sendBtn.Bounds.W > 29 || sendBtn.Bounds.H < 27 || sendBtn.Bounds.H > 29 {
		t.Fatalf("expected 28x28 circular send button, got %+v", sendBtn.Bounds)
	}
	btnRect := image.Rect(int(sendBtn.Bounds.X), int(sendBtn.Bounds.Y), int(sendBtn.Bounds.X+sendBtn.Bounds.W), int(sendBtn.Bounds.Y+sendBtn.Bounds.H))
	if distinct := countDistinctColorsInRect(tt.Image(), btnRect); distinct < 10 {
		t.Fatalf("expected chibi mascot painted inside 28x28 send button %v, got only %d distinct colors", btnRect, distinct)
	}

	// 5. Release CreateSession -> transitions cleanly into newly created session.
	close(gate)
	gateClosed = true
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return !app.sessionCreateInFlight && app.activeThread() != nil && app.activeThread().ID == "sess-created-1"
	}, "transition into newly created session")

	if app.draftProjectMode || app.draftProjectExplicit {
		t.Fatalf("expected draftProjectMode=false draftProjectExplicit=false after session creation, got mode=%v explicit=%v",
			app.draftProjectMode, app.draftProjectExplicit)
	}
	assertZeroReactiveHygiene(t, tt, "session-launch-immediate-exit")
}

func TestSessionLaunchLiveAnimationAndReduceMotion(t *testing.T) {
	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	// 1. Live mode advances mascot pixels in both stage and send button, and stops once settled.
	srvLive, _, appLive := setupSessionLaunchHarness(t, false, "en-US")
	gateLive := make(chan struct{})
	srvLive.createGate = gateLive
	liveClosed := false
	defer func() {
		if !liveClosed {
			close(gateLive)
		}
	}()

	ttLive := ui.NewTesterWith(appLive.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	waitForGUI(t, appLive, ttLive, 3*time.Second, func() bool {
		return appLive.activeThread() != nil && appLive.activeThread().ID == "sess-existing"
	}, "live harness ready")

	appLive.createNewThread(0)
	ttLive.Frame()

	wantStatus := "Starting codex session…"
	stageAcc, ok := ttLive.AccessByRole(ui.RoleStatus, wantStatus)
	if !ok {
		t.Fatalf("live: missing centered starting status %q", wantStatus)
	}
	btnAcc, ok := ttLive.AccessByRole(ui.RoleButton, wantStatus)
	if !ok {
		t.Fatalf("live: missing starting send button %q", wantStatus)
	}
	if !ttLive.FrameRequested() && ttLive.Timers() == 0 {
		t.Fatal("live: expected starting mascot loaders to schedule animation frames")
	}

	centerX := stageAcc.Bounds.X + stageAcc.Bounds.W/2
	stageMascotRect := image.Rect(
		int(centerX-mascotStartingStageSize/2),
		int(stageAcc.Bounds.Y),
		int(centerX+mascotStartingStageSize/2),
		int(stageAcc.Bounds.Y+mascotStartingStageSize),
	)
	btnRect := image.Rect(int(btnAcc.Bounds.X), int(btnAcc.Bounds.Y), int(btnAcc.Bounds.X+btnAcc.Bounds.W), int(btnAcc.Bounds.Y+btnAcc.Bounds.H))

	img0 := cloneRGBA(ttLive.Image())
	ttLive.Advance(210 * time.Millisecond)
	img1 := cloneRGBA(ttLive.Image())

	if diff := countChangedPixelsInRect(img0, img1, stageMascotRect); diff < 20 {
		t.Fatalf("live: expected centered starting mascot to animate across 210ms in %v, got %d changed pixels", stageMascotRect, diff)
	}
	if diff := countChangedPixelsInRect(img0, img1, btnRect); diff < 8 {
		t.Fatalf("live: expected starting send button mascot to animate across 210ms in %v, got %d changed pixels", btnRect, diff)
	}

	close(gateLive)
	liveClosed = true
	waitForGUI(t, appLive, ttLive, 3*time.Second, func() bool {
		return !appLive.sessionCreateInFlight && appLive.activeThread() != nil && appLive.activeThread().ID == "sess-created-1"
	}, "live session created")
	ttLive.Advance(500 * time.Millisecond)
	if ttLive.FrameRequested() {
		t.Fatal("live: expected 0 requested animation frames once session launch settled idle")
	}
	assertZeroReactiveHygiene(t, ttLive, "session-launch-live-anim")

	// 2. ReduceMotion deterministically holds Frame 0 with 0 pixel diff and 0 pending frames/timers.
	srvRM, _, appRM := setupSessionLaunchHarness(t, false, "en-US")
	gateRM := make(chan struct{})
	srvRM.createGate = gateRM
	defer close(gateRM)

	ttRM := ui.NewTesterWith(appRM.View, 1380, 860, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	waitForGUI(t, appRM, ttRM, 3*time.Second, func() bool {
		return appRM.activeThread() != nil && appRM.activeThread().ID == "sess-existing"
	}, "RM harness ready")

	appRM.createNewThread(0)
	ttRM.Frame()
	ttRM.Advance(250 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("ReduceMotion: expected 0 pending frames/timers while starting; frameReq=%v timers=%d",
			ttRM.FrameRequested(), ttRM.Timers())
	}
	rmStageAcc, ok := ttRM.AccessByRole(ui.RoleStatus, wantStatus)
	if !ok {
		t.Fatalf("ReduceMotion: missing centered starting status %q", wantStatus)
	}
	rmBtnAcc, ok := ttRM.AccessByRole(ui.RoleButton, wantStatus)
	if !ok {
		t.Fatalf("ReduceMotion: missing starting send button %q", wantStatus)
	}
	rmCenterX := rmStageAcc.Bounds.X + rmStageAcc.Bounds.W/2
	rmStageRect := image.Rect(
		int(rmCenterX-mascotStartingStageSize/2),
		int(rmStageAcc.Bounds.Y),
		int(rmCenterX+mascotStartingStageSize/2),
		int(rmStageAcc.Bounds.Y+mascotStartingStageSize),
	)
	rmBtnRect := image.Rect(int(rmBtnAcc.Bounds.X), int(rmBtnAcc.Bounds.Y), int(rmBtnAcc.Bounds.X+rmBtnAcc.Bounds.W), int(rmBtnAcc.Bounds.Y+rmBtnAcc.Bounds.H))
	rm0 := cloneRGBA(ttRM.Image())
	ttRM.Advance(500 * time.Millisecond)
	ttRM.Frame()
	rm1 := cloneRGBA(ttRM.Image())
	if diff := countChangedPixelsInRect(rm0, rm1, rmStageRect); diff != 0 {
		t.Fatalf("ReduceMotion: expected 0 pixel diff on centered starting mascot, got %d", diff)
	}
	if diff := countChangedPixelsInRect(rm0, rm1, rmBtnRect); diff != 0 {
		t.Fatalf("ReduceMotion: expected 0 pixel diff on starting send button mascot, got %d", diff)
	}
	assertZeroReactiveHygiene(t, ttRM, "session-launch-reduce-motion")
}

func TestSessionLaunchMidFlightUserNavigationAway(t *testing.T) {
	srv, _, app := setupSessionLaunchHarness(t, true, "en-US")
	gate := make(chan struct{})
	srv.createGate = gate
	gateClosed := false
	defer func() {
		if !gateClosed {
			close(gate)
		}
	}()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return app.activeThread() != nil && app.activeThread().ID == "sess-existing" && tt.HasText("Old session reply body")
	}, "existing session ready")

	app.composerDraft = "Draft on existing"
	app.syncComposerFromDraft()
	tt.Frame()

	// Launch new thread -> immediately leaves sess-existing.
	app.createNewThread(0)
	tt.Frame()
	if !app.draftProjectMode || app.activeThread() != nil || !app.sessionCreateInFlight {
		t.Fatalf("expected immediate exit into draft starting state; draftMode=%v th=%v inFlight=%v",
			app.draftProjectMode, app.activeThread(), app.sessionCreateInFlight)
	}

	// Mid-flight, user clicks/navigates back to sess-existing.
	existing := app.threadByID("sess-existing")
	if existing == nil {
		t.Fatal("missing sess-existing thread")
	}
	app.selectActiveThread(existing)
	tt.Frame()

	if !app.sessionCreateUserNavigatedAway {
		t.Fatal("expected sessionCreateUserNavigatedAway == true after navigating away mid-flight")
	}
	if app.draftProjectMode || app.draftProjectExplicit {
		t.Fatalf("expected draftProjectMode=false draftProjectExplicit=false after returning to sess-existing; mode=%v explicit=%v",
			app.draftProjectMode, app.draftProjectExplicit)
	}
	if app.activeThreadID != "sess-existing" || app.composerDraft != "Draft on existing" {
		t.Fatalf("expected sess-existing restored with draft, got id=%q draft=%q", app.activeThreadID, app.composerDraft)
	}
	if !tt.HasText("Old session reply body") {
		t.Fatalf("expected sess-existing messages restored; texts=%v", tt.Texts())
	}

	// Release CreateSession -> must NOT hijack user away from sess-existing!
	close(gate)
	gateClosed = true
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return !app.sessionCreateInFlight && app.threadByID("sess-created-1") != nil
	}, "background session creation finished")

	if app.activeThread() == nil || app.activeThread().ID != "sess-existing" {
		t.Fatalf("expected focus to stay on sess-existing after mid-flight navigation away, got %v", app.activeThread())
	}
	if app.composerDraft != "Draft on existing" {
		t.Fatalf("expected sess-existing composer draft untouched, got %q", app.composerDraft)
	}
	assertZeroReactiveHygiene(t, tt, "session-launch-nav-away")
}

func TestSessionLaunchCreateFailureStaysOnTargetProjectDraftPage(t *testing.T) {
	srv, _, app := setupSessionLaunchHarness(t, true, "en-US")
	srv.createErr = protocol.NewRPCError(
		protocol.CodeHarnessUnavailable,
		protocol.ErrHarnessUnavailable,
		"codex harness failed to start",
		map[string]any{"harness": "codex"},
	)

	tt := ui.NewTester(app.View, 1380, 860)
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return app.activeThread() != nil && app.activeThread().ID == "sess-existing" && tt.HasText("Old session reply body")
	}, "existing session ready")

	app.composerDraft = "Keep S1 draft safe"
	app.syncComposerFromDraft()
	tt.Frame()

	// 1. Launch new thread without prompt -> immediately exits S1, then CreateSession fails.
	app.createNewThread(0)
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return !app.sessionCreateInFlight && app.hasVisibleToasts()
	}, "CreateSession failure settled with error toast")

	// Force additional SyncFromPool passes to verify pool_bridge.go does NOT snap back to sess-existing
	// even though proj-launch has existing threads and no prompt draft.
	app.SyncFromPool()
	tt.Frame()
	app.SyncFromPool()
	tt.Frame()

	if !app.draftProjectMode || !app.draftProjectExplicit || app.activeThread() != nil {
		t.Fatalf("expected failure recovery to stay on target project draft page; mode=%v explicit=%v th=%v",
			app.draftProjectMode, app.draftProjectExplicit, app.activeThread())
	}
	if app.selectedProjectID != "proj-launch" {
		t.Fatalf("expected selectedProjectID=proj-launch, got %q", app.selectedProjectID)
	}
	if tt.HasText("Old session reply body") {
		t.Fatalf("old session messages must not reappear after CreateSession failure; texts=%v", tt.Texts())
	}
	if !tt.HasText("Ready in launch-repo") {
		t.Fatalf("expected target project draft-ready hint after failure; texts=%v", tt.Texts())
	}
	if saved := app.sessionDrafts["sess-existing"]; saved.Text != "Keep S1 draft safe" {
		t.Fatalf("expected outgoing S1 draft still preserved, got %+v", saved)
	}

	// 2. Submitting a prompt from the draft page when CreateSession fails restores the prompt and stays in draft mode.
	app.composerDraft = "Retry prompt on draft page"
	app.syncComposerFromDraft()
	app.submitPrompt()
	waitForGUI(t, app, tt, 3*time.Second, func() bool {
		return !app.sessionCreateInFlight && app.composerDraft == "Retry prompt on draft page"
	}, "failed draft prompt restored on draft page")

	app.SyncFromPool()
	tt.Frame()
	if !app.draftProjectMode || !app.draftProjectExplicit || app.activeThread() != nil {
		t.Fatalf("expected failed draft prompt to stay on draft page; mode=%v explicit=%v th=%v",
			app.draftProjectMode, app.draftProjectExplicit, app.activeThread())
	}

	// 3. Explicitly selecting S1 later clears draftProjectExplicit and restores S1's draft.
	app.selectActiveThread(app.threadByID("sess-existing"))
	tt.Frame()
	if app.draftProjectMode || app.draftProjectExplicit {
		t.Fatalf("expected draft flags cleared after selecting S1; mode=%v explicit=%v",
			app.draftProjectMode, app.draftProjectExplicit)
	}
	if app.composerDraft != "Keep S1 draft safe" {
		t.Fatalf("expected S1 draft restored, got %q", app.composerDraft)
	}
	assertZeroReactiveHygiene(t, tt, "session-launch-create-failure")
}

func TestSessionLaunchDraftPromptShowsTimelineLiveStatusMascot(t *testing.T) {
	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		locale         string
		wantLiveStatus string
		wantBtnLabel   string
	}{
		{locale: "en-US", wantLiveStatus: "Starting session", wantBtnLabel: "Starting codex session…"},
		{locale: "zh-CN", wantLiveStatus: "正在启动会话", wantBtnLabel: "正在启动 codex 会话…"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			srv, _, app := setupSessionLaunchHarness(t, false, tc.locale)
			gate := make(chan struct{})
			srv.createGate = gate
			gateClosed := false
			defer func() {
				if !gateClosed {
					close(gate)
				}
			}()

			tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
			waitForGUI(t, app, tt, 3*time.Second, func() bool {
				return app.activeThread() != nil && app.activeThread().ID == "sess-existing"
			}, "existing session mounted")

			// Enter draft mode and submit a prompt while CreateSession is blocked.
			app.openDraftProjectMode(0)
			tt.Frame()
			app.composerDraft = "Launch with live status mascot"
			app.syncComposerFromDraft()
			app.submitPrompt()
			tt.Frame()

			if !tt.HasText("Launch with live status mascot") {
				t.Fatalf("[%s] expected optimistic draft user prompt in timeline; texts=%v", tc.locale, tt.Texts())
			}

			// Timeline bottom live status bar renders TimelineLivePhaseStarting with 20x20 chibi mascot.
			liveAcc, ok := tt.AccessByRole(ui.RoleStatus, tc.wantLiveStatus)
			if !ok || liveAcc.Bounds.W <= 0 || liveAcc.Bounds.H <= 0 {
				t.Fatalf("[%s] expected RoleStatus %q in timeline bottom live status; access=%+v",
					tc.locale, tc.wantLiveStatus, tt.AccessAll())
			}
			// Centered draft-starting-status and composer-starting-status must NOT appear when prompt is sent.
			for _, acc := range tt.AccessAll() {
				if acc.Role == ui.RoleStatus && acc.Name == tc.wantBtnLabel {
					t.Fatalf("[%s] unexpected RoleStatus %q when optimistic prompt + bottom live status are active: %+v",
						tc.locale, tc.wantBtnLabel, acc)
				}
			}

			// Leading 20x20 slot of timeline-bottom-live-status contains painted mascot artwork and animates.
			liveMascotRect := image.Rect(
				int(liveAcc.Bounds.X),
				int(liveAcc.Bounds.Y),
				int(liveAcc.Bounds.X+mascotStartingInlineSize+2),
				int(liveAcc.Bounds.Y+liveAcc.Bounds.H),
			)
			img0 := cloneRGBA(tt.Image())
			if distinct := countDistinctColorsInRect(img0, liveMascotRect); distinct < 10 {
				t.Fatalf("[%s] expected 20x20 chibi mascot pixels in leading slot %v of timeline-bottom-live-status, got only %d distinct colors",
					tc.locale, liveMascotRect, distinct)
			}
			tt.Advance(210 * time.Millisecond)
			img1 := cloneRGBA(tt.Image())
			if diff := countChangedPixelsInRect(img0, img1, liveMascotRect); diff < 8 {
				t.Fatalf("[%s] expected timeline-bottom-live-status starting mascot to animate across 210ms in %v, got %d changed pixels",
					tc.locale, liveMascotRect, diff)
			}

			// Composer send button also shows disabled 28x28 circular mascot loader.
			sendBtn, ok := tt.AccessByRole(ui.RoleButton, tc.wantBtnLabel)
			if !ok || !sendBtn.Disabled {
				t.Fatalf("[%s] expected disabled circular starting send button %q; ok=%v acc=%+v",
					tc.locale, tc.wantBtnLabel, ok, sendBtn)
			}
			if sendBtn.Bounds.W < 27 || sendBtn.Bounds.W > 29 || sendBtn.Bounds.H < 27 || sendBtn.Bounds.H > 29 {
				t.Fatalf("[%s] expected 28x28 circular starting send button, got %+v", tc.locale, sendBtn.Bounds)
			}
			btnRect := image.Rect(int(sendBtn.Bounds.X), int(sendBtn.Bounds.Y), int(sendBtn.Bounds.X+sendBtn.Bounds.W), int(sendBtn.Bounds.Y+sendBtn.Bounds.H))
			if distinct := countDistinctColorsInRect(img0, btnRect); distinct < 10 {
				t.Fatalf("[%s] expected chibi mascot pixels inside starting send button %v, got only %d distinct colors",
					tc.locale, btnRect, distinct)
			}
			if diff := countChangedPixelsInRect(img0, img1, btnRect); diff < 8 {
				t.Fatalf("[%s] expected starting send button mascot to animate across 210ms in %v, got %d changed pixels",
					tc.locale, btnRect, diff)
			}

			close(gate)
			gateClosed = true
			waitForGUI(t, app, tt, 3*time.Second, func() bool {
				return !app.sessionCreateInFlight && app.activeThread() != nil && app.activeThread().ID == "sess-created-1"
			}, "session created and started turn")
			assertZeroReactiveHygiene(t, tt, "session-launch-draft-prompt-"+tc.locale)
		})
	}
}
