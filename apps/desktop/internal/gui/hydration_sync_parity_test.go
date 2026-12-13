package gui

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopIncompleteTimelineNeverReportsRunningParity(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()

	cases := []struct {
		name        string
		th          *threadItem
		sess        protocol.Session
		tl          *client.SessionTimeline
		wantRunning bool
		wantDot     client.SessionCardStatusDot
	}{
		{
			name: "idle_incomplete_timeline_with_partial_thought_never_reports_running",
			th: &threadItem{
				ID:                 "sess-partial-idle",
				Status:             protocol.SessionIdle,
				TimelineIncomplete: true,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "", ThoughtStreaming: true, Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-partial-idle", Status: protocol.SessionIdle, LastSeq: 60146},
			tl: &client.SessionTimeline{
				TimelineIncomplete: true,
				Thoughts:           []client.ThoughtBlock{{ThoughtID: "th-1", Seq: 54658, Content: "partial", Completed: false}},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotNone,
		},
		{
			name: "idle_incomplete_unread_shows_completed_unread_not_working",
			th: &threadItem{
				ID:                 "sess-partial-unread",
				Status:             protocol.SessionIdle,
				TimelineIncomplete: true,
				Unread:             true,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "delta", Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-partial-unread", Status: protocol.SessionIdle, Unread: true, LastSeq: 60146},
			tl: &client.SessionTimeline{
				TimelineIncomplete: true,
				Messages:           []client.TimelineMessage{{ID: "m-1", Seq: 53003, Role: protocol.RoleAssistant, Content: "delta", Streaming: true}},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotCompletedUnread,
		},
		{
			name: "running_incomplete_timeline_still_reports_running",
			th: &threadItem{
				ID:                 "sess-partial-running",
				Status:             protocol.SessionRunning,
				TimelineIncomplete: true,
			},
			sess:        protocol.Session{ID: "sess-partial-running", Status: protocol.SessionRunning, LastSeq: 60146},
			tl:          &client.SessionTimeline{TimelineIncomplete: true},
			wantRunning: true,
			wantDot:     client.SessionCardDotWorking,
		},
		{
			name: "complete_idle_timeline_with_live_streaming_still_reports_running",
			th: &threadItem{
				ID:                 "sess-complete-live",
				Status:             protocol.SessionIdle,
				TimelineIncomplete: false,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "streaming...", Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-complete-live", Status: protocol.SessionIdle},
			tl: &client.SessionTimeline{
				TimelineIncomplete: false,
				Messages:           []client.TimelineMessage{{ID: "m-live", Role: protocol.RoleAssistant, Content: "streaming...", Streaming: true}},
			},
			wantRunning: true,
			wantDot:     client.SessionCardDotWorking,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := client.IsSessionEffectivelyRunning(tc.sess, tc.tl); got != tc.wantRunning {
				t.Fatalf("Layer1 IsSessionEffectivelyRunning = %v, want %v", got, tc.wantRunning)
			}
			if got := isThreadRunningItem(tc.th); got != tc.wantRunning {
				t.Fatalf("isThreadRunningItem = %v, want %v", got, tc.wantRunning)
			}
			if got := isThreadRunning(tc.th); got != tc.wantRunning {
				t.Fatalf("isThreadRunning = %v, want %v", got, tc.wantRunning)
			}
			if got := app.isThreadRunning(tc.th); got != tc.wantRunning {
				t.Fatalf("app.isThreadRunning = %v, want %v", got, tc.wantRunning)
			}
			if gotDot := app.threadStatusDot(tc.th); gotDot != tc.wantDot {
				t.Fatalf("app.threadStatusDot = %q, want %q", gotDot, tc.wantDot)
			}
		})
	}
}

type partialHydrateMockDaemon struct {
	mu          sync.Mutex
	hostID      string
	hostName    string
	projects    []protocol.Project
	worktrees   map[string][]protocol.WorktreeInfo
	sessions    []protocol.Session
	events      []protocol.EventEnvelope
	seq         atomic.Uint64
	failPage2   atomic.Bool
	replayCalls []protocol.ReplayEventsParams
}

func (d *partialHydrateMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *partialHydrateMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := newCtxPipeStream(s2cR, c2sW)
	srv := newCtxPipeStream(c2sR, s2cW)
	go d.serve(srv)
	return cli, nil
}

func (d *partialHydrateMockDaemon) serve(st *ctxPipeStream) {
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
		sendErr := func(code int, msg string) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error": map[string]any{
					"code":    code,
					"message": msg,
				},
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		d.mu.Lock()
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-hydratetest",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID != "" {
				d.replayCalls = append(d.replayCalls, p)
				if p.AfterSeq >= 3 && d.failPage2.Load() {
					sendErr(protocol.CodeInternalError, "simulated page-2 timeout")
					break
				}
				var page []protocol.EventEnvelope
				hasMore := false
				for _, ev := range d.events {
					if ev.SessionID != p.SessionID || ev.Seq <= p.AfterSeq {
						continue
					}
					if p.ExcludeDiffs && ev.Type == protocol.EventDiffUpdated {
						continue
					}
					if len(page) >= 3 {
						hasMore = true
						break
					}
					page = append(page, ev)
				}
				sendOK(protocol.ReplayEventsResult{
					Events:     page,
					CurrentSeq: d.seq.Load(),
					HasMore:    hasMore,
					Compacted:  true,
				})
			} else {
				sendOK(protocol.ReplayEventsResult{
					Events:     nil,
					CurrentSeq: d.seq.Load(),
					HasMore:    false,
					Compacted:  true,
				})
			}
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(append([]protocol.Project(nil), d.projects...))
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sendOK(append([]protocol.WorktreeInfo(nil), d.worktrees[p.ProjectID]...))
		case protocol.MethodSessionList:
			sendOK(append([]protocol.Session(nil), d.sessions...))
		default:
			sendOK(map[string]any{})
		}
		d.mu.Unlock()
	}
}

func TestDesktopSelectActiveThreadResumesIncompleteTimelineBackfill(t *testing.T) {
	now := time.Date(2026, 12, 13, 13, 21, 46, 0, time.UTC)

	mustEv := func(seq, sseq uint64, sid, tid string, ts time.Time, typ protocol.EventType, payload any) protocol.EventEnvelope {
		t.Helper()
		ev, err := protocol.NewEventEnvelope(seq, sseq, sid, tid, ts, typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope(%s): %v", typ, err)
		}
		return *ev
	}

	sessPartial := protocol.Session{
		ID:         "sess-partial",
		ProjectID:  "proj-h",
		HostID:     "host-h",
		WorktreeID: "wt-h",
		Title:      "Partially Hydrated Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		LastSeq:    7,
		CreatedAt:  now,
		UpdatedAt:  now.Add(10 * time.Minute),
	}
	sessOther := protocol.Session{
		ID:         "sess-other",
		ProjectID:  "proj-h",
		HostID:     "host-h",
		WorktreeID: "wt-h",
		Title:      "Newest Idle Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		LastSeq:    1,
		CreatedAt:  now.Add(20 * time.Minute),
		UpdatedAt:  now.Add(20 * time.Minute),
	}

	events := []protocol.EventEnvelope{
		mustEv(1, 1, "sess-partial", "", now, protocol.EventSessionCreated, sessPartial),
		mustEv(2, 2, "sess-partial", "turn-1", now.Add(time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Prompt:  "Fix mobile loading state",
			Harness: protocol.HarnessAntigravity,
		}),
		mustEv(3, 3, "sess-partial", "turn-1", now.Add(2*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th-1",
			Delta:     "Inspecting partial replay boundary...",
			Completed: false,
		}),
		mustEv(4, 4, "sess-partial", "turn-1", now.Add(5*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID:  "th-1",
			DurationMs: 3000,
			Completed:  true,
		}),
		mustEv(5, 5, "sess-partial", "turn-1", now.Add(8*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-final",
			Role:      protocol.RoleAssistant,
			Content:   "Page 2 final reply recovered.",
		}),
		mustEv(6, 6, "sess-partial", "turn-1", now.Add(9*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-1",
			StopReason: "end_turn",
			DurationMs: 8000,
		}),
		mustEv(7, 7, "sess-partial", "", now.Add(10*time.Second), protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID:     "wt-h",
			Patch:          strings.Repeat("x", 4096),
			TotalAdditions: 10,
			TotalDeletions: 2,
		}),
	}

	mock := &partialHydrateMockDaemon{
		hostID:   "host-h",
		hostName: "hydratebox",
		projects: []protocol.Project{
			{ID: "proj-h", HostID: "host-h", Name: "skein", RootPath: "/ws/skein", DefaultBranch: "main"},
		},
		worktrees: map[string][]protocol.WorktreeInfo{
			"proj-h": {{ID: "wt-h", ProjectID: "proj-h", Name: "main", Path: "/ws/skein", Branch: "main", IsMain: true}},
		},
		sessions: []protocol.Session{sessOther, sessPartial},
		events:   events,
	}
	mock.seq.Store(7)
	mock.failPage2.Store(true)

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          mock,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:            mock.hostID,
			Name:          mock.hostName,
			Mode:          protocol.TransportLocal,
			Address:       "mock://hydratebox",
			ZeroTelemetry: true,
		},
		Token:      "tok-h",
		InitialSeq: 7, // Skip host-level replay so HydrateHostWorkspace drives per-session pagination.
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, mock.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, mock.hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
	})
	defer app.Close()
	app.SyncFromPool()

	var partialTh *threadItem
	for _, th := range app.flatThreads {
		if th != nil && th.ID == "sess-partial" {
			partialTh = th
			break
		}
	}
	if partialTh == nil {
		t.Fatalf("expected sess-partial in desktop flatThreads")
	}
	if !partialTh.TimelineIncomplete {
		t.Fatalf("expected sess-partial TimelineIncomplete=true after Page 2 failure")
	}
	if app.isThreadRunning(partialTh) {
		t.Fatalf("expected partially hydrated idle thread NOT to report running")
	}
	if dot := app.threadStatusDot(partialTh); dot == client.SessionCardDotWorking {
		t.Fatalf("expected partially hydrated idle thread dot != working, got %q", dot)
	}

	// Allow Page 2 to succeed and click into sess-partial -> selectActiveThread must resume backfill from seq=3.
	mock.failPage2.Store(false)
	app.selectActiveThread(partialTh)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app.SyncFromPool()
		cur := app.activeThread()
		if cur != nil && cur.ID == "sess-partial" && !cur.TimelineIncomplete {
			foundFinal := false
			for _, m := range cur.Messages {
				if m != nil && strings.Contains(m.Content, "Page 2 final reply recovered.") {
					foundFinal = true
					break
				}
			}
			if foundFinal {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}

	cur := app.activeThread()
	if cur == nil || cur.ID != "sess-partial" {
		t.Fatalf("expected active thread sess-partial, got %+v", cur)
	}
	if cur.TimelineIncomplete {
		t.Fatalf("expected sess-partial TimelineIncomplete=false after selectActiveThread resume")
	}
	foundFinal := false
	for _, m := range cur.Messages {
		if m != nil && strings.Contains(m.Content, "Page 2 final reply recovered.") {
			foundFinal = true
			break
		}
	}
	if !foundFinal {
		t.Fatalf("expected Page 2 final assistant message projected after selectActiveThread resume")
	}

	// Verify the resumed replay used AfterSeq=3 (cursor resume) and ExcludeDiffs=true.
	mock.mu.Lock()
	calls := append([]protocol.ReplayEventsParams(nil), mock.replayCalls...)
	mock.mu.Unlock()
	resumedFromCursor := false
	for _, c := range calls {
		if c.SessionID == "sess-partial" && c.AfterSeq == 3 && c.ExcludeDiffs {
			resumedFromCursor = true
			break
		}
	}
	if !resumedFromCursor {
		t.Fatalf("expected resumed session replay with AfterSeq=3 and ExcludeDiffs=true, got %+v", calls)
	}
}
