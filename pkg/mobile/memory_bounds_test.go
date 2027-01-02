package mobile_test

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
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/mobile"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestMobileBridgeEventStreamDisableAndSyncingProgressSuppression(t *testing.T) {
	// Build a multi-page local WS mock daemon returning 3 replay pages (60 events total)
	// including shared-worktree diffs across 4 sessions and large tool outputs.
	now := time.Now().UTC().Truncate(time.Millisecond)
	var events []protocol.EventEnvelope
	var seq uint64
	addEv := func(sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		events = append(events, *ev)
	}

	sharedPatch := strings.Repeat("+line\n", 4000)
	for i := 0; i < 4; i++ {
		sid := fmt.Sprintf("sess-m-%d", i)
		addEv(sid, "", protocol.EventSessionCreated, protocol.Session{
			ID:         sid,
			ProjectID:  "proj-m",
			WorktreeID: "wt-m-shared",
			Title:      fmt.Sprintf("Session %d", i),
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionIdle,
		})
		for j := 0; j < 10; j++ {
			tcID := fmt.Sprintf("tc-%d-%d", i, j)
			addEv(sid, "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: tcID,
				Name:       "read_file",
				Kind:       "read",
				Status:     "running",
			})
			addEv(sid, "t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
				ToolCallID:  tcID,
				Status:      "done",
				OutputDelta: strings.Repeat("read_file_chunk_", 1000),
			})
		}
		addEv(sid, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID:     "wt-m-shared",
			Patch:          sharedPatch,
			Files:          []protocol.DiffFileStat{{Path: "main.go", Additions: 4000}},
			TotalAdditions: 4000,
		})
	}

	var replayPagesServed atomic.Int32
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
					HostID:        "host-replay-test",
					HostName:      "replay-box",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    seq,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				// Force small 20-event pages so ConnectHost runs multiple PhaseSyncingSeq iterations.
				var page []protocol.EventEnvelope
				hasMore := false
				for _, ev := range events {
					if ev.Seq <= p.AfterSeq {
						continue
					}
					if len(page) >= 20 {
						hasMore = true
						break
					}
					page = append(page, ev)
				}
				replayPagesServed.Add(1)
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     page,
					CurrentSeq: seq,
					HasMore:    hasMore,
					Compacted:  true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}))
	defer srv.Close()

	listener := &captureListener{}
	snapListener := &captureSnapshotListener{}
	bridge := mobile.NewBridge(listener)
	bridge.SetEventStreamEnabled(false)
	bridge.SetPhaseListener(listener)
	bridge.SetSyncProgressListener(listener)
	bridge.SetSnapshotListener(snapListener)
	defer bridge.Close()

	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
	hostBytes, _ := json.Marshal(protocol.HostInfo{
		ID:      "host-replay-test",
		Name:    "replay-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	snapListener.reset()

	if err := bridge.ConnectHost("host-replay-test"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	time.Sleep(100 * time.Millisecond)

	if replayPagesServed.Load() < 3 {
		t.Fatalf("expected >= 3 replay pages served, got %d", replayPagesServed.Load())
	}

	// 1. SetEventStreamEnabled(false) must allocate/deliver 0 OnEventJSON callbacks across all replayed events.
	listener.mu.Lock()
	evCount := len(listener.events)
	listener.mu.Unlock()
	if evCount != 0 {
		t.Fatalf("expected 0 OnEventJSON callbacks when event stream disabled, got %d", evCount)
	}

	// 2. SnapshotListener must NOT be flooded per replayed event (at most a handful of phase transitions, not 88+).
	updates := snapListener.snapshot()
	if len(updates) == 0 {
		t.Fatalf("expected SnapshotListener to fire on phase transitions")
	}
	if len(updates) > 6 {
		t.Fatalf("expected syncing_seq replay to avoid snapshot flood (<=6 updates), got %d updates", len(updates))
	}

	// 3. SnapshotJSON must return deduplicated worktree diff (1 key instead of 5) and bounded tool outputs.
	snapJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	var snap client.StateSnapshot
	if err := json.Unmarshal([]byte(snapJSON), &snap); err != nil {
		t.Fatalf("unmarshal SnapshotJSON: %v", err)
	}
	if len(snap.Diffs) != 1 {
		t.Fatalf("expected 1 deduplicated worktree diff in mobile SnapshotJSON, got %d", len(snap.Diffs))
	}
	if _, ok := snap.Diffs["wt-m-shared"]; !ok {
		t.Fatalf("expected wt-m-shared diff present in mobile SnapshotJSON")
	}
	tl := snap.Timelines["sess-m-0"]
	if tl == nil || tl.ActivitySummary == nil || len(tl.ActivitySummary.Items) != 10 {
		t.Fatalf("expected 10 ActivitySummary items in sess-m-0, got %+v", tl)
	}
	if tl.ToolCalls[0].Output != "" {
		t.Fatalf("expected ToolCalls[0].Output deduplicated when covered by ActivitySummary, got len=%d", len(tl.ToolCalls[0].Output))
	}

	// Concurrent SnapshotJSON calls under -race must remain safe.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := bridge.SnapshotJSON(); err != nil {
				t.Errorf("concurrent SnapshotJSON: %v", err)
			}
		}()
	}
	wg.Wait()
}

func TestBridgeTrimMemorySetEventListenerCloseAndHydrationCoalescing(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	var (
		subMu     sync.Mutex
		subStr    transport.Stream
		writeMu   sync.Mutex
		ptyClosed atomic.Bool
	)
	writeFrame := func(ctx context.Context, s transport.Stream, payload []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = s.WriteFrame(ctx, payload)
	}
	pushNotif := func(method string, params any) {
		subMu.Lock()
		s := subStr
		subMu.Unlock()
		if s == nil {
			return
		}
		n, _ := protocol.NewNotification(method, params)
		b, _ := json.Marshal(n)
		writeFrame(context.Background(), s, b)
	}

	projects := []protocol.Project{
		{ID: "proj-1", HostID: "host-trim", Name: "P1"},
		{ID: "proj-2", HostID: "host-trim", Name: "P2"},
		{ID: "proj-3", HostID: "host-trim", Name: "P3"},
	}
	activeSessions := []protocol.Session{
		{ID: "sess-active-1", HostID: "host-trim", ProjectID: "proj-1", WorktreeID: "wt-1", Status: protocol.SessionIdle, LastSeq: 5},
		{ID: "sess-active-2", HostID: "host-trim", ProjectID: "proj-2", WorktreeID: "wt-2", Status: protocol.SessionIdle, LastSeq: 5},
	}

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
					HostID: "host-trim", HostName: "trim-box", DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion, CurrentSeq: 5, ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				subMu.Lock()
				subStr = stream
				subMu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodProjectList:
				resp, _ = protocol.NewResponse(*req.ID, projects)
			case protocol.MethodSessionList:
				resp, _ = protocol.NewResponse(*req.ID, activeSessions)
			case protocol.MethodSessionGet:
				var p struct {
					SessionID string `json:"session_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.Session{
					ID: p.SessionID, HostID: "host-trim", ProjectID: "proj-1",
					Archived: strings.HasPrefix(p.SessionID, "arch-"), Status: protocol.SessionStopped,
				})
			case protocol.MethodWorktreeList:
				var p struct {
					ProjectID string `json:"project_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, []protocol.WorktreeInfo{
					{ID: "wt-" + p.ProjectID + "-a", ProjectID: p.ProjectID, Branch: "main", IsMain: true},
					{ID: "wt-" + p.ProjectID + "-b", ProjectID: p.ProjectID, Branch: "feat"},
				})
			case protocol.MethodWorktreeBranches:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.BranchRef{{Name: "main", Current: true}})
			case protocol.MethodWorktreeDiff:
				var p struct {
					WorktreeID string `json:"worktree_id"`
				}
				_ = json.Unmarshal(req.Params, &p)
				resp, _ = protocol.NewResponse(*req.ID, protocol.DiffUpdatedPayload{
					WorktreeID: p.WorktreeID, Patch: "+ok\n",
					Files: []protocol.DiffFileStat{{Path: "a.go", Additions: 1}}, TotalAdditions: 1,
				})
			case protocol.MethodApprovalList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ApprovalRequest{})
			case protocol.MethodRolesList:
				resp, _ = protocol.NewResponse(*req.ID, []protocol.ResolvedModelRole{})
			case protocol.MethodPeerPolicyGet:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerPolicyGetResult{Policy: protocol.DefaultPeerPolicy()})
			case protocol.MethodPeerList:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerListResult{})
			case protocol.MethodPeerMessages:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PeerMessagesResult{})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				if p.SessionID == "" {
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 5})
				} else {
					ev, _ := protocol.NewEventEnvelope(1, 1, p.SessionID, "t1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
						MessageID: "m-" + p.SessionID, Role: protocol.RoleAssistant, Content: "Msg " + p.SessionID,
					})
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
						Events: []protocol.EventEnvelope{*ev}, CurrentSeq: 5, HasMore: false,
					})
				}
			case protocol.MethodPTYOpen:
				resp, _ = protocol.NewResponse(*req.ID, protocol.PTYOpenResult{PTYID: "pty-nat-1"})
			case protocol.MethodPTYClose:
				ptyClosed.Store(true)
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			writeFrame(ctx, stream, out)
		}
	}))
	defer srv.Close()

	listener1 := &captureListener{}
	listener2 := &captureListener{}
	snapListener := &captureSnapshotListener{}
	ptyListener := newCapturePTYListener()

	bridge := mobile.NewBridge(listener1)
	bridge.SetPhaseListener(listener1)
	bridge.SetSyncProgressListener(listener1)
	bridge.SetSnapshotListener(snapListener)
	bridge.SetPTYListener(ptyListener)

	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
	hostBytes, _ := json.Marshal(protocol.HostInfo{
		ID: "host-trim", Name: "trim-box", Mode: protocol.TransportLocal, Address: wsAddr,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-trim"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. HydrateHostWorkspace coalesces ~25 sub-RPC notifications instead of flooding SnapshotListener.
	time.Sleep(70 * time.Millisecond)
	snapListener.reset()
	if err := bridge.HydrateHostWorkspace("host-trim"); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	hydUpdates := snapListener.snapshot()
	if len(hydUpdates) == 0 {
		t.Fatal("expected SnapshotListener to fire on HydrateHostWorkspace completion")
	}
	if len(hydUpdates) > 8 {
		t.Fatalf("expected HydrateHostWorkspace sub-RPCs coalesced (<=8 updates), got %d updates", len(hydUpdates))
	}
	if !hydUpdates[len(hydUpdates)-1].Immediate {
		t.Fatalf("expected final HydrateHostWorkspace completion flush to be immediate, got %+v", hydUpdates)
	}

	// 2. Hydrate an archived session, then call TrimMemory() -> archived timeline evicted, active preserved.
	if err := bridge.HydrateSessionTimeline("host-trim", "arch-1"); err != nil {
		t.Fatalf("HydrateSessionTimeline(arch-1): %v", err)
	}
	snapBeforeTrimJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON(before trim): %v", err)
	}
	var snapBefore client.StateSnapshot
	if err := json.Unmarshal([]byte(snapBeforeTrimJSON), &snapBefore); err != nil {
		t.Fatalf("unmarshal snapBefore: %v", err)
	}
	if _, ok := snapBefore.Timelines["arch-1"]; !ok {
		t.Fatal("expected arch-1 timeline present before TrimMemory")
	}
	if snapBefore.WorktreeFiles != nil {
		t.Fatalf("expected mobile SnapshotJSON to omit WorktreeFiles, got %+v", snapBefore.WorktreeFiles)
	}

	bridge.TrimMemory()
	snapAfterTrimJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON(after trim): %v", err)
	}
	var snapAfter client.StateSnapshot
	if err := json.Unmarshal([]byte(snapAfterTrimJSON), &snapAfter); err != nil {
		t.Fatalf("unmarshal snapAfter: %v", err)
	}
	if _, ok := snapAfter.Timelines["arch-1"]; ok {
		t.Fatal("expected TrimMemory to evict archived-only timeline arch-1")
	}
	if _, ok := snapAfter.Timelines["sess-active-1"]; !ok {
		t.Fatal("expected TrimMemory to preserve active session timeline sess-active-1")
	}

	// 3. SetEventListener(nil) clears listener1; SetEventListener(listener2) routes events to listener2.
	bridge.SetEventStreamEnabled(true)
	listener1.mu.Lock()
	beforeClearCount := len(listener1.events)
	listener1.mu.Unlock()

	bridge.SetEventListener(nil)
	ev6, _ := protocol.NewEventEnvelope(6, 6, "sess-active-1", "t2", now, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-live", Role: protocol.RoleAssistant, Delta: "ignored",
	})
	pushNotif(protocol.NotifyEvent, ev6)
	time.Sleep(60 * time.Millisecond)

	listener1.mu.Lock()
	afterClearCount := len(listener1.events)
	listener1.mu.Unlock()
	if afterClearCount != beforeClearCount {
		t.Fatalf("expected cleared listener1 to receive 0 new events, got %d", afterClearCount-beforeClearCount)
	}

	bridge.SetEventListener(listener2)
	ev7, _ := protocol.NewEventEnvelope(7, 7, "sess-active-1", "t2", now, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-live", Role: protocol.RoleAssistant, Delta: "delivered",
	})
	pushNotif(protocol.NotifyEvent, ev7)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		listener2.mu.Lock()
		n := len(listener2.events)
		listener2.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	listener2.mu.Lock()
	l2Count := len(listener2.events)
	listener2.mu.Unlock()
	if l2Count == 0 {
		t.Fatal("expected replacement listener2 to receive live event after SetEventListener")
	}

	// 4. Natural PTY exit closes PTYConn and invokes MethodPTYClose on daemon.
	if _, err := bridge.OpenPTYJSON("host-trim", `{"cols":80,"rows":24}`); err != nil {
		t.Fatalf("OpenPTYJSON: %v", err)
	}
	pushNotif(protocol.NotifyPTYExit, map[string]any{"pty_id": "pty-nat-1", "exit_code": 0})
	select {
	case closedID := <-ptyListener.exitCh:
		if closedID != "pty-nat-1" {
			t.Fatalf("OnPTYClosed = %q, want pty-nat-1", closedID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnPTYClosed on natural pty.exit")
	}
	if !ptyClosed.Load() {
		t.Fatal("expected readPTYLoop to close PTYConn and invoke MethodPTYClose on natural exit")
	}

	// 5. Bridge.Close() cleanly releases all listeners & host projections without panic.
	if err := bridge.Close(); err != nil {
		t.Fatalf("Bridge.Close: %v", err)
	}
	closedSnapJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON(after Close): %v", err)
	}
	var closedSnap client.StateSnapshot
	if err := json.Unmarshal([]byte(closedSnapJSON), &closedSnap); err != nil {
		t.Fatalf("unmarshal closedSnap: %v", err)
	}
	if len(closedSnap.Hosts) != 0 || len(closedSnap.Sessions) != 0 || len(closedSnap.Timelines) != 0 {
		t.Fatalf("expected Bridge.Close to evict all hosts/sessions/timelines, got hosts=%d sessions=%d timelines=%d",
			len(closedSnap.Hosts), len(closedSnap.Sessions), len(closedSnap.Timelines))
	}
	// Defensive post-close calls must not panic.
	bridge.SetEventListener(nil)
	bridge.TrimMemory()
}

func TestBridgeSnapshotDeltaJSONOmitsUnchangedTimelines(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	var (
		subMu   sync.Mutex
		subStr  transport.Stream
		writeMu sync.Mutex
	)
	writeFrame := func(ctx context.Context, s transport.Stream, payload []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = s.WriteFrame(ctx, payload)
	}
	pushNotif := func(method string, params any) {
		subMu.Lock()
		s := subStr
		subMu.Unlock()
		if s == nil {
			return
		}
		n, _ := protocol.NewNotification(method, params)
		b, _ := json.Marshal(n)
		writeFrame(context.Background(), s, b)
	}

	var seq uint64
	var seedEvents []protocol.EventEnvelope
	addSeed := func(sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		seedEvents = append(seedEvents, *ev)
	}
	for _, sid := range []string{"sess-d1", "sess-d2"} {
		addSeed(sid, "", protocol.EventSessionCreated, protocol.Session{
			ID:        sid,
			HostID:    "host-delta",
			ProjectID: "proj-delta",
			Title:     "Session " + sid,
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
		})
		addSeed(sid, "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "m-" + sid,
			Role:      protocol.RoleAssistant,
			Content:   "Initial message for " + sid,
		})
	}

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
					HostID: "host-delta", HostName: "delta-box", DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion, CurrentSeq: seq, ZeroTelemetry: true,
				})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				var page []protocol.EventEnvelope
				for _, ev := range seedEvents {
					if ev.Seq > p.AfterSeq {
						page = append(page, ev)
					}
				}
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events: page, CurrentSeq: seq, HasMore: false,
				})
			case protocol.MethodEventsSubscribe:
				subMu.Lock()
				subStr = stream
				subMu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			writeFrame(ctx, stream, out)
		}
	}))
	defer srv.Close()

	bridge := mobile.NewBridge(&captureListener{})
	bridge.SetEventStreamEnabled(false)
	defer bridge.Close()

	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
	hostBytes, _ := json.Marshal(protocol.HostInfo{
		ID: "host-delta", Name: "delta-box", Mode: protocol.TransportLocal, Address: wsAddr,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-delta"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	type deltaEnvelope struct {
		Partial  bool                 `json:"partial"`
		Revs     map[string]uint64    `json:"revs"`
		Changed  []string             `json:"changed"`
		Snapshot client.StateSnapshot `json:"snapshot"`
	}

	// 1. Empty / "{}" / "null" returns partial=false and matches SnapshotJSON() exactly.
	fullJSON, err := bridge.SnapshotJSON()
	if err != nil {
		t.Fatalf("SnapshotJSON: %v", err)
	}
	var env0 deltaEnvelope
	for _, emptyInput := range []string{"", "{}", "null"} {
		raw, err := bridge.SnapshotDeltaJSON(emptyInput)
		if err != nil {
			t.Fatalf("SnapshotDeltaJSON(%q): %v", emptyInput, err)
		}
		var env deltaEnvelope
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			t.Fatalf("unmarshal SnapshotDeltaJSON(%q): %v", emptyInput, err)
		}
		if env.Partial {
			t.Fatalf("SnapshotDeltaJSON(%q): expected partial=false, got true", emptyInput)
		}
		if len(env.Snapshot.Timelines) != 2 {
			t.Fatalf("SnapshotDeltaJSON(%q): expected 2 timelines, got %d", emptyInput, len(env.Snapshot.Timelines))
		}
		if len(env.Revs) != 2 || env.Revs["sess-d1"] == 0 || env.Revs["sess-d2"] == 0 {
			t.Fatalf("SnapshotDeltaJSON(%q): unexpected revs %+v", emptyInput, env.Revs)
		}
		snapBytes, _ := json.Marshal(env.Snapshot)
		if string(snapBytes) != fullJSON {
			t.Fatalf("SnapshotDeltaJSON(%q).snapshot must match SnapshotJSON() exactly", emptyInput)
		}
		env0 = env
	}

	// 2. Invalid JSON returns an error.
	if _, err := bridge.SnapshotDeltaJSON("{not-json"); err == nil {
		t.Fatal("expected error for invalid knownRevsJSON")
	}

	// 3. Stream a message delta on sess-d1 only -> second SnapshotDeltaJSON returns partial=true,
	// includes sess-d1 with the full streamed text, and omits unchanged sess-d2.
	revsBytes, _ := json.Marshal(env0.Revs)
	evNext, _ := protocol.NewEventEnvelope(seq+1, seq+1, "sess-d1", "t2", now.Add(time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-stream-1",
		Role:      protocol.RoleAssistant,
		Delta:     "streaming chunk payload",
	})
	pushNotif(protocol.NotifyEvent, evNext)

	var env1 deltaEnvelope
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := bridge.SnapshotDeltaJSON(string(revsBytes))
		if err != nil {
			t.Fatalf("SnapshotDeltaJSON(delta): %v", err)
		}
		if err := json.Unmarshal([]byte(raw), &env1); err != nil {
			t.Fatalf("unmarshal delta env1: %v", err)
		}
		if len(env1.Snapshot.Timelines) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !env1.Partial {
		t.Fatal("expected partial=true for non-empty knownRevsJSON")
	}
	if env1.Snapshot.Timelines["sess-d1"] == nil {
		t.Fatalf("expected mutated sess-d1 timeline present in delta, got keys=%v", env1.Snapshot.Timelines)
	}
	if _, leaked := env1.Snapshot.Timelines["sess-d2"]; leaked {
		t.Fatalf("expected unchanged sess-d2 timeline omitted from delta")
	}
	if env1.Revs["sess-d1"] <= env0.Revs["sess-d1"] || env1.Revs["sess-d2"] != env0.Revs["sess-d2"] {
		t.Fatalf("unexpected rev progression: prev=%+v next=%+v", env0.Revs, env1.Revs)
	}
	if len(env1.Changed) != 1 || env1.Changed[0] != "sess-d1" {
		t.Fatalf("expected changed=[sess-d1], got %v", env1.Changed)
	}
	if len(env1.Snapshot.Sessions) != 2 {
		t.Fatalf("expected complete sessions map (2) on delta, got %d", len(env1.Snapshot.Sessions))
	}
	var sawChunk bool
	for _, m := range env1.Snapshot.Timelines["sess-d1"].Messages {
		if m.ID == "m-stream-1" && m.Content == "streaming chunk payload" {
			sawChunk = true
		}
	}
	if !sawChunk {
		t.Fatalf("expected streamed chunk intact in sess-d1, got messages=%+v", env1.Snapshot.Timelines["sess-d1"].Messages)
	}

	// 4. Subsequent delta with updated revs and no new mutations returns partial=true and 0 timelines.
	revs1Bytes, _ := json.Marshal(env1.Revs)
	idleRaw, err := bridge.SnapshotDeltaJSON(string(revs1Bytes))
	if err != nil {
		t.Fatalf("SnapshotDeltaJSON(idle): %v", err)
	}
	var envIdle deltaEnvelope
	if err := json.Unmarshal([]byte(idleRaw), &envIdle); err != nil {
		t.Fatalf("unmarshal envIdle: %v", err)
	}
	if !envIdle.Partial {
		t.Fatal("expected partial=true for idle delta")
	}
	if len(envIdle.Snapshot.Timelines) != 0 {
		t.Fatalf("expected 0 timelines when nothing changed, got %d", len(envIdle.Snapshot.Timelines))
	}
	if len(envIdle.Changed) != 0 {
		t.Fatalf("expected no changed sessions on idle delta, got %v", envIdle.Changed)
	}
}

func TestBridgeTrimMemoryPrunesDeltaTrackerAndEvictsIdleTimelines(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	var (
		subMu   sync.Mutex
		subStr  transport.Stream
		writeMu sync.Mutex
	)
	writeFrame := func(ctx context.Context, s transport.Stream, payload []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = s.WriteFrame(ctx, payload)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer ws.CloseNow()
		stream := transport.NewWSStream(ws, protocol.TransportLocal, nil)
		ctx := r.Context()
		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if json.Unmarshal(raw, &req) != nil || req.ID == nil {
				continue
			}
			var resp *protocol.Response
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID: "host-bt", HostName: "bt-box", DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion, CurrentSeq: 1, ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				subMu.Lock()
				subStr = stream
				subMu.Unlock()
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodSessionList:
				var list []protocol.Session
				for i := 1; i <= 4; i++ {
					list = append(list, protocol.Session{
						ID: fmt.Sprintf("sess-bt-%d", i), ProjectID: "p1", HostID: "host-bt",
						Status: protocol.SessionIdle, LastSeq: 1,
						UpdatedAt: now.Add(time.Duration(i) * time.Second),
					})
				}
				resp, _ = protocol.NewResponse(*req.ID, list)
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				if p.SessionID == "" {
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 1})
				} else {
					ev, _ := protocol.NewEventEnvelope(1, 1, p.SessionID, "t1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
						MessageID: "m-" + p.SessionID, Role: protocol.RoleAssistant, Content: "msg " + p.SessionID,
					})
					resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
						Events: []protocol.EventEnvelope{*ev}, CurrentSeq: 1, HasMore: false,
					})
				}
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			writeFrame(ctx, stream, out)
		}
	}))
	defer srv.Close()
	_ = subStr

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
	hostBytes, _ := json.Marshal(protocol.HostInfo{
		ID: "host-bt", Name: "bt-box", Mode: protocol.TransportLocal, Address: wsAddr,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostBytes), "tok"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost("host-bt"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := bridge.ListSessionsJSON("host-bt", ""); err != nil {
		t.Fatalf("ListSessionsJSON: %v", err)
	}
	for i := 1; i <= 4; i++ {
		if err := bridge.HydrateSessionTimeline("host-bt", fmt.Sprintf("sess-bt-%d", i)); err != nil {
			t.Fatalf("HydrateSessionTimeline(%d): %v", i, err)
		}
	}

	type deltaEnvelope struct {
		Snapshot client.StateSnapshot `json:"snapshot"`
		Revs     map[string]uint64    `json:"revs"`
		Partial  bool                 `json:"partial"`
	}
	fullRaw, err := bridge.SnapshotDeltaJSON("")
	if err != nil {
		t.Fatalf("SnapshotDeltaJSON(full): %v", err)
	}
	var env0 deltaEnvelope
	if err := json.Unmarshal([]byte(fullRaw), &env0); err != nil {
		t.Fatalf("unmarshal env0: %v", err)
	}
	revs0Bytes, _ := json.Marshal(env0.Revs)

	// Rapid double TrimMemory must evict sess-bt-1 and sess-bt-2 while preserving sess-bt-3 and sess-bt-4.
	bridge.TrimMemory()
	bridge.TrimMemory()

	afterRaw, err := bridge.SnapshotDeltaJSON(string(revs0Bytes))
	if err != nil {
		t.Fatalf("SnapshotDeltaJSON(after trim): %v", err)
	}
	var envAfter deltaEnvelope
	if err := json.Unmarshal([]byte(afterRaw), &envAfter); err != nil {
		t.Fatalf("unmarshal envAfter: %v", err)
	}
	for _, evicted := range []string{"sess-bt-1", "sess-bt-2"} {
		tl := envAfter.Snapshot.Timelines[evicted]
		if tl == nil || !tl.TimelineIncomplete || len(tl.Messages) != 0 || tl.MessagesDeltaOnly {
			t.Fatalf("expected evicted %s returned as full incomplete stub after TrimMemory, got %+v", evicted, tl)
		}
	}
	if tl := envAfter.Snapshot.Timelines["sess-bt-3"]; tl != nil {
		t.Fatalf("expected untouched retained sess-bt-3 omitted from partial delta, got %+v", tl)
	}
}

func TestBridgeSanitizesInvalidUTF8Returns(t *testing.T) {
	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// Raw invalid UTF-8 bytes passed directly across FFI string boundary.
	rawInvalidMD := "\xff\xfe# Title \x80 body"
	plain := bridge.StripMarkdownToPlainText(rawInvalidMD)
	if !utf8.ValidString(plain) {
		t.Fatalf("StripMarkdownToPlainText returned invalid UTF-8: %q", plain)
	}
	if !strings.Contains(plain, "\uFFFD") || !strings.Contains(plain, "Title") {
		t.Fatalf("expected replacement rune and preserved content, got %q", plain)
	}

	patchFile := protocol.ParsedDiffFile{
		Path: "a.txt",
		Hunks: []protocol.ParsedDiffHunk{{
			Header:   "@@ -1 +1 @@",
			OldStart: 1,
			OldLines: 1,
			NewStart: 1,
			NewLines: 1,
			Lines: []protocol.ParsedDiffLine{
				{Kind: protocol.DiffLineDel, Text: "old\x80line"},
				{Kind: protocol.DiffLineAdd, Text: "new\xffline"},
			},
		}},
	}
	patchJSON, err := json.Marshal(patchFile)
	if err != nil {
		t.Fatalf("marshal patchFile: %v", err)
	}
	singlePatch, err := bridge.FormatSingleHunkPatchJSON(string(patchJSON), 0)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatchJSON: %v", err)
	}
	if !utf8.ValidString(singlePatch) {
		t.Fatalf("FormatSingleHunkPatchJSON returned invalid UTF-8: %q", singlePatch)
	}

	tblJSON, err := json.Marshal(protocol.MarkdownTable{
		Headers: []string{"H\xff"},
		Rows:    [][]string{{"V\x80"}},
	})
	if err != nil {
		t.Fatalf("marshal table: %v", err)
	}
	if tsv, err := bridge.FormatMarkdownTableTSV(string(tblJSON)); err != nil || !utf8.ValidString(tsv) {
		t.Fatalf("FormatMarkdownTableTSV invalid UTF-8 or err: %q err=%v", tsv, err)
	}
	if csvOut, err := bridge.FormatMarkdownTableCSV(string(tblJSON), true); err != nil || !utf8.ValidString(csvOut) {
		t.Fatalf("FormatMarkdownTableCSV invalid UTF-8 or err: %q err=%v", csvOut, err)
	}
}
