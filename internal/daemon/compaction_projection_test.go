package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func replayEventsIntoPool(t *testing.T, hostID, sessionID string, events []protocol.EventEnvelope) *client.SessionTimeline {
	t.Helper()
	var maxSeq uint64
	for _, ev := range events {
		if ev.Seq > maxSeq {
			maxSeq = ev.Seq
		}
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
					HostID:        hostID,
					HostName:      "equiv-box",
					DaemonVersion: "0.2.0",
					SchemaVersion: protocol.SchemaVersion,
					CurrentSeq:    maxSeq,
					ZeroTelemetry: true,
				})
			case protocol.MethodEventsSubscribe:
				resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			case protocol.MethodEventsReplay:
				var p protocol.ReplayEventsParams
				_ = json.Unmarshal(req.Params, &p)
				var page []protocol.EventEnvelope
				hasMore := false
				for _, ev := range events {
					if p.SessionID != "" && ev.SessionID != p.SessionID {
						continue
					}
					if ev.Seq <= p.AfterSeq {
						continue
					}
					if p.Limit > 0 && len(page) >= p.Limit {
						hasMore = true
						break
					}
					page = append(page, ev)
				}
				resp, _ = protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
					Events:     page,
					CurrentSeq: maxSeq,
					HasMore:    hasMore,
					Compacted:  true,
				})
			default:
				resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}))
	defer srv.Close()

	pool := client.NewPool(client.PoolOptions{ClientName: "test-equiv", ClientPlatform: "desktop"})
	defer pool.Close()

	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
	if err := pool.RegisterHost(client.HostRegistration{
		Host:  protocol.HostInfo{ID: hostID, Name: "equiv-box", Mode: protocol.TransportLocal, Address: wsAddr},
		Token: "tok",
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	snap := pool.Snapshot()
	tl := snap.Timelines[sessionID]
	if tl == nil {
		t.Fatalf("missing timeline for %s after replay", sessionID)
	}
	return tl
}

func TestStoreCompactionPreservesExactClientProjectionEquivalence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "equiv.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	const sid = "sess_equiv"
	if err := st.UpsertProject(ctx, protocol.Project{
		ID: "proj_eq", HostID: "local", Name: "skein", RootPath: "/workspace/skein", DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID: sid, ProjectID: "proj_eq", HostID: "local", Title: "Equivalence",
		Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto, Status: protocol.SessionIdle,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	var rawEvents []protocol.EventEnvelope
	emit := func(turnID string, typ protocol.EventType, payload any) {
		t.Helper()
		ev, err := st.AppendEvent(ctx, sid, turnID, typ, payload)
		if err != nil {
			t.Fatalf("AppendEvent(%s): %v", typ, err)
		}
		rawEvents = append(rawEvents, ev)
	}

	emit("", protocol.EventSessionCreated, protocol.Session{
		ID: sid, ProjectID: "proj_eq", HostID: "local", Title: "Equivalence",
		Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto, Status: protocol.SessionIdle,
	})
	emit("t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1", Prompt: "Fix mobile freeze", Harness: protocol.HarnessCodex,
	})
	// Block 1 of thoughts (200 token deltas)
	for i := 0; i < 200; i++ {
		emit("t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th_1", Delta: fmt.Sprintf("thought-%d ", i),
		})
	}
	emit("t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_1", DurationMs: 1850, Completed: true,
	})
	// Interleaved assistant text + tool call with approval + incremental output deltas
	emit("t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m_pre", Role: protocol.RoleAssistant, Delta: "Running ",
	})
	emit("t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m_pre", Role: protocol.RoleAssistant, Delta: "tests...",
	})
	emit("t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc_1", Name: "go test", Kind: "execute", Status: "running",
	})
	emit("t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_1", Status: "running", OutputDelta: "ok pkg1\n",
	})
	emit("t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "ap_1", SessionID: sid, TurnID: "t1", ToolCallID: "tc_1",
		Kind: protocol.ApprovalCommand, Command: "go test ./...",
	})
	emit("t1", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "ap_1", SessionID: sid, Decision: protocol.DecisionApproveOnce,
	})
	emit("t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_1", Status: "running", OutputDelta: "ok pkg2\n",
		Locations: []protocol.FileLocation{{Path: "internal/store/compaction.go", StartLine: 10}},
	})
	emit("t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_1", Status: "done", OutputDelta: "PASS\n", Additions: 12, Deletions: 2,
	})
	emit("t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m_pre", Role: protocol.RoleAssistant, Content: "Running tests...",
	})
	// Second thought block reusing the same thought_id after Completed=true
	for i := 0; i < 100; i++ {
		emit("t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th_1", Delta: fmt.Sprintf("verify-%d ", i),
		})
	}
	emit("t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_1", DurationMs: 640, Completed: true,
	})
	// Final contiguous assistant answer (80 deltas + completed)
	for i := 0; i < 80; i++ {
		emit("t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m_final", Role: protocol.RoleAssistant, Delta: fmt.Sprintf("w%d ", i),
		})
	}
	emit("t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m_final", Role: protocol.RoleAssistant, Content: "All fixed and verified.",
	})
	emit("t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn", DurationMs: 3100, Harness: protocol.HarnessCodex,
		Usage: &protocol.TokenUsage{InputTokens: 1200, OutputTokens: 350},
	})

	// Reopen store to also exercise startup compaction path.
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer func() { _ = st2.Close() }()

	compactedRes, err := st2.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: sid, AfterSeq: 0, Limit: 500,
	})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	if compactedRes.HasMore {
		t.Fatalf("expected compacted events in 1 page, got HasMore=true")
	}
	if len(compactedRes.Events) >= len(rawEvents)/10 {
		t.Fatalf("expected >=10x row reduction: compacted=%d raw=%d", len(compactedRes.Events), len(rawEvents))
	}

	rawTL := replayEventsIntoPool(t, "host-raw", sid, rawEvents)
	compTL := replayEventsIntoPool(t, "host-comp", sid, compactedRes.Events)

	// Normalize internal LastSeq/UpdatedAt/Timestamp differences that only reflect deleted
	// intermediate delta rows while verifying EVERY user-visible field is 100% identical.
	if len(compTL.Messages) != len(rawTL.Messages) {
		t.Fatalf("Messages len: compacted=%d raw=%d", len(compTL.Messages), len(rawTL.Messages))
	}
	for i := range rawTL.Messages {
		a, b := rawTL.Messages[i], compTL.Messages[i]
		if a.ID != b.ID || a.Role != b.Role || a.TurnID != b.TurnID || a.Content != b.Content ||
			a.Streaming != b.Streaming || a.StopReason != b.StopReason || a.Harness != b.Harness {
			t.Fatalf("Message[%d] diverged:\n  raw:  %+v\n  comp: %+v", i, a, b)
		}
	}

	if len(compTL.Thoughts) != len(rawTL.Thoughts) {
		t.Fatalf("Thoughts len: compacted=%d raw=%d", len(compTL.Thoughts), len(rawTL.Thoughts))
	}
	for i := range rawTL.Thoughts {
		a, b := rawTL.Thoughts[i], compTL.Thoughts[i]
		if a.ThoughtID != b.ThoughtID || a.Seq != b.Seq || a.TurnID != b.TurnID ||
			a.Content != b.Content || a.DurationMs != b.DurationMs || a.Completed != b.Completed {
			t.Fatalf("Thought[%d] diverged:\n  raw:  id=%s seq=%d dur=%d done=%v len=%d\n  comp: id=%s seq=%d dur=%d done=%v len=%d",
				i, a.ThoughtID, a.Seq, a.DurationMs, a.Completed, len(a.Content),
				b.ThoughtID, b.Seq, b.DurationMs, b.Completed, len(b.Content))
		}
	}

	if len(compTL.ToolCalls) != len(rawTL.ToolCalls) {
		t.Fatalf("ToolCalls len: compacted=%d raw=%d", len(compTL.ToolCalls), len(rawTL.ToolCalls))
	}
	for i := range rawTL.ToolCalls {
		a, b := rawTL.ToolCalls[i], compTL.ToolCalls[i]
		if a.ToolCallID != b.ToolCallID || a.Seq != b.Seq || a.TurnID != b.TurnID ||
			a.Name != b.Name || a.Kind != b.Kind || a.Output != b.Output ||
			a.Status != b.Status || a.Additions != b.Additions || a.Deletions != b.Deletions ||
			a.ApprovalDecision != b.ApprovalDecision || !reflect.DeepEqual(a.Locations, b.Locations) {
			t.Fatalf("ToolCall[%d] diverged:\n  raw:  %+v\n  comp: %+v", i, a, b)
		}
	}

	// Verify interleaved timeline render order matches 1:1 (including exact entity identities
	// and pre-tool message anchor Seq preservation).
	rawOrder := client.BuildInterleavedTimeline(rawTL, protocol.HarnessCodex, nil, false)
	compOrder := client.BuildInterleavedTimeline(compTL, protocol.HarnessCodex, nil, false)
	if len(rawOrder) != len(compOrder) {
		t.Fatalf("BuildInterleavedTimeline len: compacted=%d raw=%d", len(compOrder), len(rawOrder))
	}
	for i := range rawOrder {
		if rawOrder[i].Kind != compOrder[i].Kind {
			t.Fatalf("BuildInterleavedTimeline[%d].Kind diverged: raw=%s comp=%s", i, rawOrder[i].Kind, compOrder[i].Kind)
		}
		if rawOrder[i].Message != nil || compOrder[i].Message != nil {
			if rawOrder[i].Message == nil || compOrder[i].Message == nil ||
				rawOrder[i].Message.ID != compOrder[i].Message.ID ||
				rawOrder[i].Message.Content != compOrder[i].Message.Content {
				t.Fatalf("BuildInterleavedTimeline[%d].Message diverged: raw=%+v comp=%+v", i, rawOrder[i].Message, compOrder[i].Message)
			}
			// Interleaved message before tool.started must preserve its exact earliest Seq anchor.
			if rawOrder[i].Message.ID == "m_pre" && rawOrder[i].Message.Seq != compOrder[i].Message.Seq {
				t.Fatalf("interleaved m_pre lost earliest Seq anchor: raw=%d comp=%d", rawOrder[i].Message.Seq, compOrder[i].Message.Seq)
			}
		}
		if len(rawOrder[i].Thoughts) != len(compOrder[i].Thoughts) {
			t.Fatalf("BuildInterleavedTimeline[%d].Thoughts len diverged: raw=%d comp=%d", i, len(rawOrder[i].Thoughts), len(compOrder[i].Thoughts))
		}
		for j := range rawOrder[i].Thoughts {
			if rawOrder[i].Thoughts[j].ThoughtID != compOrder[i].Thoughts[j].ThoughtID ||
				rawOrder[i].Thoughts[j].Content != compOrder[i].Thoughts[j].Content {
				t.Fatalf("BuildInterleavedTimeline[%d].Thoughts[%d] diverged", i, j)
			}
		}
	}
}
