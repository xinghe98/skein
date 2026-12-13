package mobile_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
