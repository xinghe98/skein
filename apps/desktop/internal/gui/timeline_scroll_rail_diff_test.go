package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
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

func seedScrollableThreadMessages(prefix string, count int) []*timelineMessage {
	msgs := make([]*timelineMessage, 0, count)
	for i := 0; i < count; i++ {
		role := protocol.RoleUser
		body := fmt.Sprintf("%s user prompt #%d with enough detail to ensure wrapping and predictable vertical layout height.", prefix, i+1)
		if i%2 == 1 {
			role = protocol.RoleAssistant
			body = fmt.Sprintf(
				"%s assistant reply #%d:\n- Line 1 verifying deterministic scrollable height.\n- Line 2 verifying FollowEnd and turn-rail tracking.\n- Line 3 verifying layout settle.\n- Line 4 verifying end-of-thread visibility.",
				prefix, i+1,
			)
		}
		msgs = append(msgs, &timelineMessage{
			ID:      i + 1,
			MsgKey:  fmt.Sprintf("%s-msg-%d", prefix, i+1),
			Role:    role,
			Harness: protocol.HarnessOMP,
			Content: body,
			Done:    true,
		})
	}
	return msgs
}

func advanceMotionUntilIdle(tt *ui.Tester, maxSteps int) {
	for range maxSteps {
		if !tt.FrameRequested() {
			break
		}
		tt.Advance(16 * time.Millisecond)
	}
	tt.Frame()
}

func timelineLogCenter(t *testing.T, tt *ui.Tester) (float32, float32) {
	t.Helper()
	acc, ok := tt.AccessByRole(ui.RoleLog, "")
	if !ok || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("expected visible timeline RoleLog container, ok=%v acc=%+v", ok, acc)
	}
	return acc.Bounds.X + acc.Bounds.W*0.5, acc.Bounds.Y + acc.Bounds.H*0.5
}

//  1. Animated send auto-scroll (EnableMotion: true):
//     Sending a prompt under live FollowAnimation must smoothly glide all the way to the bottom
//     instead of aborting on Frame 1 when timelineScroll.Y = MaxY - lag.
func TestAnimatedSendAutoScrollsToBottom(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected initial active thread")
	}
	th.Messages = seedScrollableThreadMessages("anim", 10)
	app.focusedMsgIdx = len(th.Messages) - 1

	tt := ui.NewTester(app.View, 1380, 620)
	advanceMotionUntilIdle(tt, 60)

	if app.timelineScroll.MaxY() <= 100 {
		t.Fatalf("precondition: expected scrollable timeline (MaxY > 100), got %.1f", app.timelineScroll.MaxY())
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("precondition: expected initial scroll at bottom (Y=%.1f, MaxY=%.1f)", app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if app.FocusedMessageIndex() != len(th.Messages)-1 {
		t.Fatalf("precondition: expected FocusedMessageIndex=%d, got %d", len(th.Messages)-1, app.FocusedMessageIndex())
	}

	prevMaxY := app.timelineScroll.MaxY()
	prevCount := len(th.Messages)

	tt.Type("i")
	tt.Type("Send a new prompt under animated FollowAnimation")
	tt.Key(0, ui.KeyEnter)
	if !tt.FrameRequested() {
		t.Fatal("expected FollowAnimation glide to be pending immediately after animated send")
	}
	advanceMotionUntilIdle(tt, 90)

	if len(th.Messages) <= prevCount {
		t.Fatalf("expected prompt submit to append messages: before=%d after=%d", prevCount, len(th.Messages))
	}
	if app.timelineScroll.MaxY() <= prevMaxY {
		t.Fatalf("expected timeline MaxY to grow after submit: before=%.1f after=%.1f", prevMaxY, app.timelineScroll.MaxY())
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("animated send failed to scroll to bottom: Y=%.1f MaxY=%.1f (prevMaxY=%.1f)",
			app.timelineScroll.Y(), app.timelineScroll.MaxY(), prevMaxY)
	}
	if !app.timelineList.AtEnd() {
		t.Fatalf("expected timelineList.AtEnd() == true after animated send (Y=%.1f MaxY=%.1f)",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if got, want := app.FocusedMessageIndex(), len(th.Messages)-1; got != want {
		t.Fatalf("expected FocusedMessageIndex=%d after animated send, got %d", want, got)
	}
}

//  2. Scrolled-up send auto-scroll (both keyboard `gg` and mouse wheel `tt.Scroll`):
//     When the user has scrolled up to read earlier history and sends a new prompt,
//     the timeline must jump/scroll back to the bottom and focus the latest message.
func TestScrolledUpSendAutoScrollsToBottomKeyboardAndWheel(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected initial active thread")
	}
	th.Messages = seedScrollableThreadMessages("scrolled", 10)
	app.focusedMsgIdx = len(th.Messages) - 1

	tt := ui.NewTester(app.View, 1380, 600)
	advanceMotionUntilIdle(tt, 60)
	if app.timelineScroll.MaxY() <= 150 {
		t.Fatalf("precondition: expected scrollable timeline (MaxY > 150), got %.1f", app.timelineScroll.MaxY())
	}

	// Case A: Scroll to top via keyboard `gg`, then send prompt.
	tt.Type("gg")
	advanceMotionUntilIdle(tt, 30)
	if app.timelineScroll.Y() > 2 || app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected gg to jump to top (Y<=2, focused=0), got Y=%.1f focused=%d",
			app.timelineScroll.Y(), app.FocusedMessageIndex())
	}

	tt.Type("i")
	tt.Type("Prompt sent while scrolled up via keyboard gg")
	tt.Key(0, ui.KeyEnter)
	advanceMotionUntilIdle(tt, 90)

	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("keyboard-scrolled send did not scroll to bottom: Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if got, want := app.FocusedMessageIndex(), len(th.Messages)-1; got != want {
		t.Fatalf("keyboard-scrolled send expected FocusedMessageIndex=%d, got %d", want, got)
	}
	if !app.timelineList.AtEnd() {
		t.Fatalf("expected AtEnd()==true after keyboard-scrolled send")
	}

	// Case B: Scroll to top via mouse wheel (`tt.Scroll`), then send prompt.
	cx, cy := timelineLogCenter(t, tt)
	tt.Scroll(ui.Point{X: cx, Y: cy}, 0, -4000)
	advanceMotionUntilIdle(tt, 30)
	if app.timelineScroll.Y() > 2 {
		t.Fatalf("expected wheel scroll up to reach top (Y<=2), got Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected wheel scroll to top to update FocusedMessageIndex=0, got %d", app.FocusedMessageIndex())
	}

	tt.Type("i")
	tt.Type("Prompt sent while scrolled up via mouse wheel")
	tt.Key(0, ui.KeyEnter)
	advanceMotionUntilIdle(tt, 90)

	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("wheel-scrolled send did not scroll to bottom: Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if got, want := app.FocusedMessageIndex(), len(th.Messages)-1; got != want {
		t.Fatalf("wheel-scrolled send expected FocusedMessageIndex=%d, got %d", want, got)
	}
	if !app.timelineList.AtEnd() {
		t.Fatalf("expected AtEnd()==true after wheel-scrolled send")
	}
}

type railPipeStream struct {
	r   *bufio.Reader
	rc  io.Closer
	w   io.WriteCloser
	wMu sync.Mutex
}

func (p *railPipeStream) ReadFrame(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	line, err := p.r.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return []byte(strings.TrimSpace(string(line))), nil
}

func (p *railPipeStream) WriteFrame(ctx context.Context, payload []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.wMu.Lock()
	defer p.wMu.Unlock()
	if _, err := p.w.Write(append(append([]byte(nil), payload...), '\n')); err != nil {
		return err
	}
	return nil
}

func (p *railPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (p *railPipeStream) Close() error {
	_ = p.rc.Close()
	return p.w.Close()
}

type railStreamMockServer struct {
	mu          sync.Mutex
	seq         atomic.Uint64
	sessionSeq  atomic.Uint64
	activeSrv   *railPipeStream
	replyGateCh chan struct{}
	turnCount   atomic.Int32
}

func newRailStreamMockServer() *railStreamMockServer {
	return &railStreamMockServer{
		replyGateCh: make(chan struct{}),
	}
}

func (m *railStreamMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *railStreamMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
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

func (m *railStreamMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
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

func (m *railStreamMockServer) serve(s *railPipeStream) {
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
				HostID:        "host-rail",
				HostName:      "railbox",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    m.seq.Load(),
				ZeroTelemetry: true,
				Harnesses: []protocol.HarnessInfo{
					{
						Kind:         protocol.HarnessCodex,
						DisplayName:  "Codex",
						Available:    true,
						Capabilities: caps,
					},
				},
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: m.seq.Load(), HasMore: false})
		case protocol.MethodEventsSubscribe:
			m.mu.Lock()
			m.activeSrv = s
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(reqID, []protocol.Project{
				{
					ID:            "proj-rail",
					HostID:        "host-rail",
					Name:          "skein-rail",
					RootPath:      "/tmp/skein-rail",
					DefaultBranch: "main",
					CreatedAt:     now.Add(-time.Hour),
					UpdatedAt:     now,
				},
			})
		case protocol.MethodWorktreeList:
			sendOK(reqID, []protocol.WorktreeInfo{
				{ID: "wt-rail-main", ProjectID: "proj-rail", Name: "main", Branch: "main", IsMain: true},
			})
		case protocol.MethodSessionList:
			sendOK(reqID, []protocol.Session{
				{
					ID:           "sess-rail",
					ProjectID:    "proj-rail",
					HostID:       "host-rail",
					WorktreeID:   "wt-rail-main",
					Title:        "Live Rail Stream Thread",
					Harness:      protocol.HarnessCodex,
					Model:        "gpt-5.3-codex",
					AccessMode:   protocol.AccessAsk,
					Status:       protocol.SessionIdle,
					Capabilities: caps,
					CreatedAt:    now.Add(-30 * time.Minute),
					UpdatedAt:    now,
				},
			})
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodTurnStart:
			var p struct {
				protocol.StartTurnParams
				ClientMsgID string `json:"client_msg_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			n := m.turnCount.Add(1)
			turnID := fmt.Sprintf("live-turn-%d", n)
			sendOK(reqID, map[string]any{
				"turn_id":       turnID,
				"session_id":    p.SessionID,
				"client_msg_id": p.ClientMsgID,
			})
			go func(sid, tid, prompt, cmid string) {
				m.pushEvent(sid, tid, protocol.EventTurnStarted, map[string]any{
					"turn_id":       tid,
					"prompt":        prompt,
					"client_msg_id": cmid,
				})
				<-m.replyGateCh
				m.pushEvent(sid, tid, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
					MessageID: "asst-" + tid,
					Role:      protocol.RoleAssistant,
					Delta:     "Live streamed reply for: " + prompt + "\nLine 2 of reply.\nLine 3 of reply.\nLine 4 of reply.",
				})
				m.pushEvent(sid, tid, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
					TurnID:     tid,
					StopReason: "end_turn",
				})
			}(p.SessionID, turnID, p.Prompt, p.ClientMsgID)
		default:
			sendOK(reqID, map[string]any{"ok": true})
		}
	}
}

func waitUntil(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
}

//  3. Live pool streaming + turn rail active dot tracking:
//     Grows a live streamed session past >= 6 messages so timeline-turn-rail is visible,
//     verifies FocusedMessageIndex() automatically tracks the latest message on send and reply,
//     verifies wheel scrolling up updates FocusedMessageIndex() and scrolling back to bottom
//     snaps FocusedMessageIndex() back to len(msgs)-1 and resumes auto-tracking.
func TestLivePoolStreamingAndTurnRailAutoFollowsAndWheelTracks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv := newRailStreamMockServer()
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-rail",
		Name:          "railbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://railbox",
		ZeroTelemetry: true,
	}, "tok-rail"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-rail"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-rail")
	_, _ = pool.ListSessions(ctx, "host-rail", "proj-rail", false)

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 560)
	waitUntil(t, tt, 3*time.Second, func() bool {
		return app.ActiveThreadID() == "sess-rail"
	}, "sess-rail active")

	// Stream 3 full turns (6 messages) to cross timelineTurnRailMinMsgs (6) and make timeline scrollable.
	for i := 1; i <= 3; i++ {
		tid := fmt.Sprintf("seed-turn-%d", i)
		srv.pushEvent("sess-rail", tid, protocol.EventTurnStarted, map[string]any{
			"turn_id": tid,
			"prompt":  fmt.Sprintf("Seed live turn prompt #%d", i),
		})
		srv.pushEvent("sess-rail", tid, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: fmt.Sprintf("seed-asst-%d", i),
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("Seed live assistant reply #%d.\nDetail line A.\nDetail line B.\nDetail line C.\nDetail line D.", i),
		})
		srv.pushEvent("sess-rail", tid, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     tid,
			StopReason: "end_turn",
		})
	}

	waitUntil(t, tt, 3*time.Second, func() bool {
		th := app.activeThread()
		return th != nil && len(th.Messages) >= 6 && app.timelineScroll.MaxY() > 0
	}, "6 streamed messages and scrollable timeline")
	tt.Frame()

	th := app.activeThread()
	if _, ok := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("Turn %d of %d", len(th.Messages), len(th.Messages))); !ok {
		t.Fatalf("expected timeline-turn-rail visible with Turn %d of %d; maxY=%.1f",
			len(th.Messages), len(th.Messages), app.timelineScroll.MaxY())
	}
	if got, want := app.FocusedMessageIndex(), len(th.Messages)-1; got != want {
		t.Fatalf("expected rail active index to track latest message %d, got %d", want, got)
	}

	// Send a 4th prompt via composer (reply gated so we verify tracking both mid-turn and after reply).
	tt.Type("i")
	tt.Type("Check turn rail auto tracking")
	tt.Key(0, ui.KeyEnter)

	waitUntil(t, tt, 3*time.Second, func() bool {
		cur := app.activeThread()
		return cur != nil && len(cur.Messages) >= 7 && tt.HasText("Check turn rail auto tracking")
	}, "user prompt projected on live pool")
	tt.Frame()

	cur := app.activeThread()
	if got, want := app.FocusedMessageIndex(), len(cur.Messages)-1; got != want {
		t.Fatalf("expected rail focus to track latest message (%d) immediately after live send, got %d", want, got)
	}

	// Release the assistant reply and confirm focus & scroll automatically advance to the reply.
	close(srv.replyGateCh)
	waitUntil(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Live streamed reply for: Check turn rail auto tracking")
	}, "live assistant reply projected")
	tt.Frame()

	cur = app.activeThread()
	if got, want := app.FocusedMessageIndex(), len(cur.Messages)-1; got != want {
		t.Fatalf("expected rail focus to track latest message (%d) after assistant reply, got %d", want, got)
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("expected timeline at bottom after live reply: Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}

	// Wheel scroll UP partway -> FocusedMessageIndex must move up off the last message.
	cx, cy := timelineLogCenter(t, tt)
	tt.Scroll(ui.Point{X: cx, Y: cy}, 0, -450)
	tt.Frame()
	if app.FocusedMessageIndex() >= len(cur.Messages)-1 {
		t.Fatalf("expected wheel scroll up to move FocusedMessageIndex off last (%d), got %d (Y=%.1f MaxY=%.1f)",
			len(cur.Messages)-1, app.FocusedMessageIndex(), app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}

	// Wheel scroll UP all the way to top -> FocusedMessageIndex == 0.
	tt.Scroll(ui.Point{X: cx, Y: cy}, 0, -4000)
	tt.Frame()
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected wheel scroll to top to set FocusedMessageIndex=0, got %d (Y=%.1f)",
			app.FocusedMessageIndex(), app.timelineScroll.Y())
	}

	// Wheel scroll DOWN all the way back to bottom -> FocusedMessageIndex snaps back to len-1.
	tt.Scroll(ui.Point{X: cx, Y: cy}, 0, 5000)
	tt.Frame()
	if got, want := app.FocusedMessageIndex(), len(cur.Messages)-1; got != want {
		t.Fatalf("expected wheel scroll back to bottom to snap FocusedMessageIndex=%d, got %d (Y=%.1f MaxY=%.1f)",
			want, got, app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}

	// Stream one more turn after re-attaching at bottom -> focus must auto-advance to new tail.
	srv.pushEvent("sess-rail", "post-reattach", protocol.EventTurnStarted, map[string]any{
		"turn_id": "post-reattach",
		"prompt":  "After wheel back to bottom",
	})
	srv.pushEvent("sess-rail", "post-reattach", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "asst-post-reattach",
		Role:      protocol.RoleAssistant,
		Delta:     "Final reply after re-attaching at bottom.",
	})
	srv.pushEvent("sess-rail", "post-reattach", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "post-reattach",
		StopReason: "end_turn",
	})
	waitUntil(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Final reply after re-attaching at bottom.")
	}, "post-reattach assistant reply")
	tt.Frame()

	cur = app.activeThread()
	if got, want := app.FocusedMessageIndex(), len(cur.Messages)-1; got != want {
		t.Fatalf("expected post-reattach reply to auto-advance FocusedMessageIndex=%d, got %d", want, got)
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("expected post-reattach reply to stay at bottom: Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}

	// Wheel scroll UP to top and send another live prompt -> must immediately jump back to bottom and track latest!
	tt.Scroll(ui.Point{X: cx, Y: cy}, 0, -5000)
	tt.Frame()
	if app.FocusedMessageIndex() != 0 || app.timelineScroll.Y() > 2 {
		t.Fatalf("expected wheel to top before live scrolled-up send, got focused=%d Y=%.1f",
			app.FocusedMessageIndex(), app.timelineScroll.Y())
	}
	tt.Type("i")
	tt.Type("Live prompt sent while scrolled up")
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Live streamed reply for: Live prompt sent while scrolled up")
	}, "live assistant reply after scrolled-up send")
	tt.Frame()

	cur = app.activeThread()
	if got, want := app.FocusedMessageIndex(), len(cur.Messages)-1; got != want {
		t.Fatalf("expected live scrolled-up send to advance FocusedMessageIndex=%d, got %d", want, got)
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("expected live scrolled-up send to scroll back to bottom: Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
}

//  4. Thread switching lands at bottom:
//     Switching from scrollable Thread A (even scrolled to top) to scrollable Thread B
//     must discard Thread A's heights and land Thread B at its latest message (bottom).
func TestThreadSwitchLandsAtBottom(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	if len(app.flatThreads) < 2 {
		t.Fatalf("expected at least 2 seeded threads, got %d", len(app.flatThreads))
	}
	threadA := app.flatThreads[0]
	threadB := app.flatThreads[1]
	threadA.Messages = seedScrollableThreadMessages("threadA", 10)
	threadB.Messages = seedScrollableThreadMessages("threadB", 12)
	app.selectActiveThread(threadA)

	tt := ui.NewTester(app.View, 1380, 600)
	tt.Frame()
	if app.timelineScroll.MaxY() <= 100 {
		t.Fatalf("precondition: expected Thread A scrollable (MaxY > 100), got %.1f", app.timelineScroll.MaxY())
	}

	// Scroll Thread A all the way to the top.
	tt.Type("gg")
	tt.Frame()
	if app.timelineScroll.Y() > 2 || app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected Thread A at top after gg, got Y=%.1f focused=%d",
			app.timelineScroll.Y(), app.FocusedMessageIndex())
	}

	// Switch to Thread B via sidebar click.
	if err := tt.Click(threadB.Title); err != nil {
		t.Fatalf("click Thread B %q in sidebar: %v", threadB.Title, err)
	}
	tt.Frame()

	if app.ActiveThreadID() != threadB.ID {
		t.Fatalf("expected active thread %q, got %q", threadB.ID, app.ActiveThreadID())
	}
	if app.timelineScroll.MaxY() <= 100 {
		t.Fatalf("expected Thread B scrollable (MaxY > 100), got %.1f", app.timelineScroll.MaxY())
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("expected Thread B to land at bottom after switch, got Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if got, want := app.FocusedMessageIndex(), len(threadB.Messages)-1; got != want {
		t.Fatalf("expected Thread B FocusedMessageIndex=%d, got %d", want, got)
	}
	if !app.timelineList.AtEnd() {
		t.Fatalf("expected Thread B timelineList.AtEnd() == true after switch")
	}

	// Switch back to Thread A -> must also land at the bottom, not stale Y=0.
	if err := tt.Click(threadA.Title); err != nil {
		t.Fatalf("click Thread A %q in sidebar: %v", threadA.Title, err)
	}
	tt.Frame()

	if app.ActiveThreadID() != threadA.ID {
		t.Fatalf("expected active thread %q, got %q", threadA.ID, app.ActiveThreadID())
	}
	if app.timelineScroll.Y() < app.timelineScroll.MaxY()-2 {
		t.Fatalf("expected Thread A to land at bottom on return switch, got Y=%.1f MaxY=%.1f",
			app.timelineScroll.Y(), app.timelineScroll.MaxY())
	}
	if got, want := app.FocusedMessageIndex(), len(threadA.Messages)-1; got != want {
		t.Fatalf("expected Thread A FocusedMessageIndex=%d on return switch, got %d", want, got)
	}
}

//  5. Right diff panel default hidden & clean toggle:
//     Verifies gui.New starts with RightPanelOpen()==false, no Diff tab rendered,
//     and toggling via button or ActionToggleRightPanel opens and closes it cleanly.
func TestRightDiffPanelHiddenByDefaultAndTogglesCleanly(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	if app.RightPanelOpen() {
		t.Fatal("expected RightPanelOpen() == false by default")
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Diff"); ok {
		t.Fatal("expected no Diff tab rendered while right review panel is hidden by default")
	}

	// Toggle open via header button ("Toggle review panel").
	if err := tt.Click("Toggle review panel"); err != nil {
		t.Fatalf("click Toggle review panel: %v", err)
	}
	if !app.RightPanelOpen() {
		t.Fatal("expected RightPanelOpen() == true after clicking Toggle review panel")
	}
	if acc, ok := tt.AccessByRole(ui.RoleTab, "Diff"); !ok || acc.Offscreen {
		t.Fatalf("expected visible Diff tab after opening right review panel, ok=%v acc=%+v", ok, acc)
	}

	// Toggle closed via ActionToggleRightPanel.
	if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("execute ActionToggleRightPanel: %v", err)
	}
	tt.Frame()
	if app.RightPanelOpen() {
		t.Fatal("expected RightPanelOpen() == false after toggling right review panel closed")
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Diff"); ok {
		t.Fatal("expected Diff tab absent after closing right review panel")
	}
}
