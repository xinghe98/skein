package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestCompactSnapshotForMobileBoundsLargeAndMultiWorktreeDiffPatches(t *testing.T) {
	smallPatch := strings.Repeat("+small\n", 100)               // ~700 B (< 64 KiB)
	mediumPatch := strings.Repeat("+medium_line_payload\n", 2500) // ~52.5 KiB (< 64 KiB each; 6 of them exceed 256 KiB total)
	hugePatch := strings.Repeat("+huge_line_payload\n", 5000)     // ~95 KiB (> 64 KiB)

	diffs := map[string]protocol.DiffUpdatedPayload{
		"wt-small": {
			WorktreeID:     "wt-small",
			Patch:          smallPatch,
			Files:          []protocol.DiffFileStat{{Path: "small.go", Additions: 100}},
			TotalAdditions: 100,
		},
		"wt-huge": {
			WorktreeID:     "wt-huge",
			Patch:          hugePatch,
			Files:          []protocol.DiffFileStat{{Path: "huge.go", Additions: 5000}},
			TotalAdditions: 5000,
		},
		"wt-no-files": {
			WorktreeID:     "wt-no-files",
			Patch:          hugePatch,
			Files:          nil,
			TotalAdditions: 5000,
		},
	}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("wt-med-%d", i)
		diffs[id] = protocol.DiffUpdatedPayload{
			WorktreeID:     id,
			Patch:          mediumPatch,
			Files:          []protocol.DiffFileStat{{Path: fmt.Sprintf("med_%d.go", i), Additions: 2500}},
			TotalAdditions: 2500,
		}
	}

	compacted := CompactSnapshotForMobile(StateSnapshot{Diffs: diffs})

	if got := compacted.Diffs["wt-small"]; got.Patch != smallPatch {
		t.Fatalf("expected small patch preserved inline, got len=%d", len(got.Patch))
	}
	if got := compacted.Diffs["wt-huge"]; got.Patch != "" || len(got.Files) != 1 || got.TotalAdditions != 5000 {
		t.Fatalf("expected huge patch omitted while keeping stats/files, got patchLen=%d files=%d add=%d", len(got.Patch), len(got.Files), got.TotalAdditions)
	}
	if got := compacted.Diffs["wt-no-files"]; got.Patch != hugePatch {
		t.Fatalf("expected patch preserved when Files slice is empty")
	}

	totalInlineWithFiles := 0
	for key, d := range compacted.Diffs {
		if key == "wt-no-files" {
			continue
		}
		totalInlineWithFiles += len(d.Patch)
	}
	if totalInlineWithFiles > mobileInlineDiffPatchTotalBudgetBytes {
		t.Fatalf("inline patch total %d exceeded budget %d", totalInlineWithFiles, mobileInlineDiffPatchTotalBudgetBytes)
	}
}

func TestRPCConnNotifyWorkerRecoversFromHandlerPanic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(ws, protocol.TransportLocal, nil)
		defer stream.Close()

		for i := 1; i <= 2; i++ {
			n, _ := protocol.NewNotification("test.tick", map[string]int{"seq": i})
			b, _ := json.Marshal(n)
			_ = stream.WriteFrame(r.Context(), b)
		}
		time.Sleep(150 * time.Millisecond)
	}))
	defer srv.Close()

	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	stream := transport.NewWSStream(ws, protocol.TransportLocal, nil)

	var handled atomic.Int32
	done := make(chan struct{})
	conn := NewRPCConn(stream, func(method string, params json.RawMessage) {
		n := handled.Add(1)
		if n == 1 {
			panic("simulated notification handler panic")
		}
		close(done)
	}, nil)
	defer conn.Close()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected second notification after panic recovery, handled=%d", handled.Load())
	}
}

func TestPoolWorktreeSliceIsolationAndHostsSnapshotUnderRace(t *testing.T) {
	p := NewPool(PoolOptions{})
	defer p.Close()

	p.mu.Lock()
	p.proj.worktrees["proj-race"] = []protocol.WorktreeInfo{
		{ID: "wt-1", ProjectID: "proj-race", Branch: "main"},
		{ID: "wt-2", ProjectID: "proj-race", Branch: "feat"},
	}
	p.hosts["h1"] = &hostEntry{
		state: HostState{
			Host:      protocol.HostInfo{ID: "h1", Name: "box"},
			Phase:     PhaseLive,
			LastError: protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "err", map[string]any{"k": "v"}),
		},
	}
	p.hostOrder = []string{"h1"}
	p.mu.Unlock()

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			hs := p.Hosts()
			if len(hs) != 1 {
				t.Errorf("unexpected hosts len=%d", len(hs))
				return
			}
			_ = hs[0].LastError
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			p.mu.Lock()
			p.hosts["h1"].state.LastError = protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"err2",
				map[string]any{"k": fmt.Sprintf("v-%d", i)},
			)
			p.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			snap := p.Snapshot()
			for _, wt := range snap.Worktrees["proj-race"] {
				_ = wt.Additions
			}
		}
	}()
	wg.Wait()
}

func TestCompactSnapshotForMobileBoundsThoughtBlocks(t *testing.T) {
	now := time.Now().UTC()
	hugeThought := strings.Repeat("reasoning step detail 0123456789 ", 1000) // ~33,000 runes
	thoughts := make([]ThoughtBlock, 0, 15)
	for i := 0; i < 14; i++ {
		thoughts = append(thoughts, ThoughtBlock{
			ThoughtID:  fmt.Sprintf("th-%02d", i),
			Seq:        uint64(i + 1),
			TurnID:     fmt.Sprintf("t-%d", i),
			Content:    hugeThought,
			DurationMs: 1200,
			Completed:  true,
			Timestamp:  now.Add(time.Duration(i) * time.Second),
		})
	}
	// Latest thought is still actively streaming (Completed=false).
	thoughts = append(thoughts, ThoughtBlock{
		ThoughtID: "th-active",
		Seq:       15,
		TurnID:    "t-14",
		Content:   hugeThought,
		Completed: false,
		Timestamp: now.Add(15 * time.Second),
	})

	orig := StateSnapshot{
		Timelines: map[string]*SessionTimeline{
			"sess-thoughts": {
				SessionID: "sess-thoughts",
				Thoughts:  thoughts,
			},
		},
	}

	compacted := CompactSnapshotForMobile(orig)
	tl := compacted.Timelines["sess-thoughts"]
	if tl == nil || len(tl.Thoughts) != 15 {
		t.Fatalf("expected 15 thoughts preserved, got %+v", tl)
	}

	// Original snapshot must remain untouched (no aliasing mutation).
	if utf8.RuneCountInString(orig.Timelines["sess-thoughts"].Thoughts[0].Content) < 30000 {
		t.Fatal("CompactSnapshotForMobile mutated original ThoughtBlock slice")
	}

	// Historical completed thoughts (index 0..6, before last 8) condensed to <= mobileHistoricalThoughtMaxRunes + ellipsis.
	for i := 0; i < 15-mobileRecentFullThoughtBlocks; i++ {
		rc := utf8.RuneCountInString(tl.Thoughts[i].Content)
		if rc > mobileHistoricalThoughtMaxRunes+2 {
			t.Fatalf("historical thought[%d] runes = %d, want <= %d", i, rc, mobileHistoricalThoughtMaxRunes+2)
		}
	}
	// Recent completed thoughts (index 7..13) capped at <= mobileRecentThoughtMaxRunes + ellipsis.
	for i := 15 - mobileRecentFullThoughtBlocks; i < 14; i++ {
		rc := utf8.RuneCountInString(tl.Thoughts[i].Content)
		if rc > mobileRecentThoughtMaxRunes+2 || rc < mobileRecentThoughtMaxRunes-100 {
			t.Fatalf("recent completed thought[%d] runes = %d, want near %d", i, rc, mobileRecentThoughtMaxRunes)
		}
	}
	// Active streaming thought (index 14) keeps a generous budget up to mobileActiveThoughtMaxRunes + ellipsis.
	activeRunes := utf8.RuneCountInString(tl.Thoughts[14].Content)
	if activeRunes > mobileActiveThoughtMaxRunes+2 || activeRunes < mobileActiveThoughtMaxRunes-200 {
		t.Fatalf("active thought runes = %d, want near %d", activeRunes, mobileActiveThoughtMaxRunes)
	}

	rawJSON, err := json.Marshal(compacted)
	if err != nil {
		t.Fatalf("marshal compacted: %v", err)
	}
	if len(rawJSON) > 128*1024 {
		t.Fatalf("compacted thought snapshot JSON = %d bytes, want <= 128 KiB", len(rawJSON))
	}
}

func TestMobileHydrateHostWorkspacePrioritizesActiveAndCapsEagerIdleBackfill(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	var sessions []protocol.Session
	// 1 running + 1 waiting_approval + 12 idle sessions = 14 total active sessions.
	sessions = append(sessions,
		protocol.Session{
			ID: "sess-running", HostID: "host-cap", ProjectID: "proj-1",
			Title: "Running", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			LastSeq: 50, UpdatedAt: now.Add(-10 * time.Hour),
		},
		protocol.Session{
			ID: "sess-approval", HostID: "host-cap", ProjectID: "proj-1",
			Title: "Needs Approval", Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
			LastSeq: 50, UpdatedAt: now.Add(-9 * time.Hour),
		},
	)
	for i := 0; i < 12; i++ {
		sessions = append(sessions, protocol.Session{
			ID:        fmt.Sprintf("sess-idle-%02d", i),
			HostID:    "host-cap",
			ProjectID: "proj-1",
			Title:     fmt.Sprintf("Idle %02d", i),
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
			LastSeq:   50,
			// Higher index = more recently updated (idle-11 is newest, idle-00 is oldest).
			UpdatedAt: now.Add(time.Duration(i) * time.Minute),
		})
	}

	var (
		replayedMu sync.Mutex
		replayed   = make(map[string]int)
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(ws, protocol.TransportLocal, nil)
		defer stream.Close()
		ctx := r.Context()
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID: "host-cap", HostName: "cap-box", DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion, CurrentSeq: 50, ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.Project{{ID: "proj-1", HostID: "host-cap", Name: "skein"}})
			case protocol.MethodSessionList:
				resp, _ = protocol.NewResponse(*req.ID, sessions)
			case protocol.MethodWorktreeList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.WorktreeInfo{})
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				if p.SessionID == "" {
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 50})
				} else {
					replayedMu.Lock()
					replayed[p.SessionID]++
					replayedMu.Unlock()
					ev, _ := protocol.NewEventEnvelope(50, 1, p.SessionID, "t1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
						MessageID: "m-" + p.SessionID, Role: protocol.RoleAssistant, Content: "Loaded " + p.SessionID,
					})
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
						Events: []protocol.EventEnvelope{*ev}, CurrentSeq: 50, HasMore: false,
					})
				}
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}))
	defer srv.Close()

	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	// 1. Mobile client eagerly hydrates both priority sessions + newest 8 idle sessions (10 total)
	// and defers the 4 oldest idle sessions until on-demand HydrateSessionTimeline.
	mobilePool := NewPool(PoolOptions{ClientName: "skein-mobile", ClientPlatform: "mobile"})
	defer mobilePool.Close()
	if err := mobilePool.RegisterHost(HostRegistration{
		Host:       protocol.HostInfo{ID: "host-cap", Name: "cap-box", Mode: protocol.TransportLocal, Address: wsAddr},
		Token:      "tok",
		InitialSeq: 50,
	}); err != nil {
		t.Fatalf("RegisterHost(mobile): %v", err)
	}
	if err := mobilePool.ConnectHost(context.Background(), "host-cap"); err != nil {
		t.Fatalf("ConnectHost(mobile): %v", err)
	}
	if err := mobilePool.HydrateHostWorkspace(context.Background(), "host-cap"); err != nil {
		t.Fatalf("HydrateHostWorkspace(mobile): %v", err)
	}

	replayedMu.Lock()
	mobileHydratedCount := len(replayed)
	hasRunning := replayed["sess-running"] > 0
	hasApproval := replayed["sess-approval"] > 0
	hasNewestIdle := replayed["sess-idle-11"] > 0
	hasOldestIdle := replayed["sess-idle-00"] > 0
	replayedMu.Unlock()

	if mobileHydratedCount != 2+mobileEagerBackfillIdleLimit {
		t.Fatalf("mobile eager hydrated sessions = %d, want %d", mobileHydratedCount, 2+mobileEagerBackfillIdleLimit)
	}
	if !hasRunning || !hasApproval || !hasNewestIdle {
		t.Fatalf("expected priority & newest idle hydrated: running=%v approval=%v newestIdle=%v", hasRunning, hasApproval, hasNewestIdle)
	}
	if hasOldestIdle {
		t.Fatal("expected oldest idle session sess-idle-00 deferred on mobile cold launch")
	}

	// On-demand HydrateSessionTimeline still loads deferred older session cleanly.
	if err := mobilePool.HydrateSessionTimeline(context.Background(), "host-cap", "sess-idle-00"); err != nil {
		t.Fatalf("HydrateSessionTimeline(sess-idle-00): %v", err)
	}
	snap := mobilePool.Snapshot()
	if tl := snap.Timelines["sess-idle-00"]; tl == nil || len(tl.Messages) != 1 || tl.TimelineIncomplete {
		t.Fatalf("expected on-demand hydrated sess-idle-00 complete with 1 message, got %+v", tl)
	}

	// 2. Desktop client continues eager backfill of all 14 active sessions.
	replayedMu.Lock()
	replayed = make(map[string]int)
	replayedMu.Unlock()

	desktopPool := NewPool(PoolOptions{ClientName: "skein-desktop", ClientPlatform: "desktop"})
	defer desktopPool.Close()
	if err := desktopPool.RegisterHost(HostRegistration{
		Host:       protocol.HostInfo{ID: "host-cap", Name: "cap-box", Mode: protocol.TransportLocal, Address: wsAddr},
		Token:      "tok",
		InitialSeq: 50,
	}); err != nil {
		t.Fatalf("RegisterHost(desktop): %v", err)
	}
	if err := desktopPool.ConnectHost(context.Background(), "host-cap"); err != nil {
		t.Fatalf("ConnectHost(desktop): %v", err)
	}
	if err := desktopPool.HydrateHostWorkspace(context.Background(), "host-cap"); err != nil {
		t.Fatalf("HydrateHostWorkspace(desktop): %v", err)
	}
	replayedMu.Lock()
	desktopHydratedCount := len(replayed)
	replayedMu.Unlock()
	if desktopHydratedCount != len(sessions) {
		t.Fatalf("desktop eager hydrated sessions = %d, want %d", desktopHydratedCount, len(sessions))
	}
}
