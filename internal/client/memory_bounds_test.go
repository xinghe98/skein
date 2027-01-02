package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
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

func TestProjectionAndCompactSnapshotForMobileEliminateOOMAmplification(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

	// Replicate the exact amplification profile observed in real state.db:
	// - 9 active sessions sharing 1 worktree with a ~512 KiB unified patch
	// - 100 oversized 32 KiB ACP read_file tool calls per active session (900 calls total)
	// - Raw base64 JPEG attachments (200 KiB each) on user turns
	// - 3 archived sessions that receive EventSessionUpdated(archived=true)
	sharedPatch := strings.Repeat("+func example() { return 42 }\n", 18000) // ~540 KiB
	hugeToolOut := strings.Repeat("source line 0123456789abcdef\n", 1100)   // ~32 KiB
	rawB64JPEG := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\xff\xd8\xff\xe0DATA", 18000)))
	var seq uint64

	nextEv := func(sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope(%s): %v", typ, err)
		}
		ps.applyEvent("host-workstation", *ev)
	}

	const wtID = "wt-shared-main"
	for s := 0; s < 9; s++ {
		sid := fmt.Sprintf("sess-active-%d", s)
		nextEv(sid, "", protocol.EventSessionCreated, protocol.Session{
			ID:         sid,
			ProjectID:  "proj-skein",
			WorktreeID: wtID,
			HostID:     "host-workstation",
			Title:      fmt.Sprintf("Active Session %d", s),
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionIdle,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		nextEv(sid, "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "turn-1",
			Prompt: "Inspect codebase",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentFile, Path: "camera.jpg", Content: rawB64JPEG},
			},
		})
		for i := 0; i < 100; i++ {
			tcID := fmt.Sprintf("tc-%d-%d", s, i)
			nextEv(sid, "turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: tcID,
				Name:       "read_file",
				Kind:       "read",
				Input:      json.RawMessage(fmt.Sprintf(`{"Path":"file_%d.go","Content":%q}`, i, strings.Repeat("x", 12000))),
				Status:     "running",
			})
			nextEv(sid, "turn-1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
				ToolCallID:  tcID,
				Status:      "done",
				OutputDelta: hugeToolOut,
			})
		}
		nextEv(sid, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID:     wtID,
			Patch:          sharedPatch,
			Files:          []protocol.DiffFileStat{{Path: "a.go", Additions: 18000}},
			TotalAdditions: 18000,
		})
	}

	// Archived session receives history then EventSessionUpdated(archived=true) -> must be evicted!
	archSID := "sess-archived-evict"
	nextEv(archSID, "", protocol.EventSessionCreated, protocol.Session{
		ID:         archSID,
		ProjectID:  "proj-skein",
		WorktreeID: wtID,
		HostID:     "host-workstation",
		Title:      "Archived",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
	})
	nextEv(archSID, "t-arch", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-arch",
		Status:      "done",
		OutputDelta: hugeToolOut,
	})
	nextEv(archSID, "", protocol.EventSessionUpdated, protocol.Session{
		ID:         archSID,
		ProjectID:  "proj-skein",
		WorktreeID: wtID,
		Archived:   true,
	})

	fullSnap := ps.snapshot(nil)
	if _, exists := fullSnap.Sessions[archSID]; exists {
		t.Fatalf("archived session %q must be evicted from Sessions", archSID)
	}
	if _, exists := fullSnap.Timelines[archSID]; exists {
		t.Fatalf("archived session %q must be evicted from Timelines", archSID)
	}
	if _, exists := fullSnap.Diffs[archSID]; exists {
		t.Fatalf("archived session %q must be evicted from Diffs", archSID)
	}

	// Verify base64 attachment stripped at projection layer while preserving filename.
	msgAtt := fullSnap.Timelines["sess-active-0"].Messages[0].Attachments[0]
	if msgAtt.Path != "camera.jpg" || msgAtt.Content != "" {
		t.Fatalf("expected camera.jpg with stripped base64 content, got path=%q contentLen=%d", msgAtt.Path, len(msgAtt.Content))
	}

	// CompactSnapshotForMobile must deduplicate worktree Diffs (10 -> 1) and ToolCall/ActivitySummary outputs.
	compact := CompactSnapshotForMobile(fullSnap)
	if len(compact.Diffs) != 1 {
		t.Fatalf("expected 1 deduplicated worktree diff key, got %d (%v)", len(compact.Diffs), compact.Diffs)
	}
	if _, ok := compact.Diffs[wtID]; !ok {
		t.Fatalf("expected canonical worktree key %q preserved in CompactSnapshotForMobile.Diffs", wtID)
	}

	tl0 := compact.Timelines["sess-active-0"]
	if tl0 == nil || tl0.ActivitySummary == nil || len(tl0.ActivitySummary.Items) != 100 {
		t.Fatalf("expected 100 ActivitySummary items preserved for sess-active-0")
	}
	// ToolCalls covered by ActivitySummary must not duplicate Output or Input on the mobile wire.
	if tl0.ToolCalls[0].Output != "" || len(tl0.ToolCalls[0].Input) != 0 {
		t.Fatalf("expected covered ToolCalls[0] Output/Input deduplicated, got outLen=%d inLen=%d",
			len(tl0.ToolCalls[0].Output), len(tl0.ToolCalls[0].Input))
	}
	// Historical items older than the latest 60 are condensed to <= mobileHistoricalOutputMaxRunes (+ ellipsis).
	if len([]rune(tl0.ActivitySummary.Items[0].Output)) > mobileHistoricalOutputMaxRunes+2 {
		t.Fatalf("expected historical item[0] output condensed <= %d runes, got %d",
			mobileHistoricalOutputMaxRunes+2, len([]rune(tl0.ActivitySummary.Items[0].Output)))
	}
	// Recent items (last 60) keep full 2,400-rune UI preview budget.
	if len([]rune(tl0.ActivitySummary.Items[99].Output)) > defaultOutputPreviewMaxRunes+2 ||
		len([]rune(tl0.ActivitySummary.Items[99].Output)) < 2000 {
		t.Fatalf("expected recent item[99] output near %d runes, got %d",
			defaultOutputPreviewMaxRunes, len([]rune(tl0.ActivitySummary.Items[99].Output)))
	}

	rawJSON, err := json.Marshal(compact)
	if err != nil {
		t.Fatalf("json.Marshal(compact): %v", err)
	}
	// Pre-fix this workload would have serialized ~65+ MiB JSON (10x 540 KiB diff + 2x 29 MiB tool outputs + 1.8 MiB JPEGs).
	// Post-fix it must stay well under 4 MiB!
	const maxAllowedBytes = 4 * 1024 * 1024
	if len(rawJSON) > maxAllowedBytes {
		t.Fatalf("CompactSnapshotForMobile JSON = %d bytes (%.2f MiB), want <= %d bytes (4 MiB)",
			len(rawJSON), float64(len(rawJSON))/(1024*1024), maxAllowedBytes)
	}
}

func TestSessionAppliedSeqsStaysBoundedAndStillDetectsDuplicatesAndResets(t *testing.T) {
	ps := newProjectionStore()
	now := time.Now().UTC()
	const sid = "sess-seq-bound"

	var firstEv protocol.EventEnvelope
	for i := uint64(1); i <= 2500; i++ {
		ev, err := protocol.NewEventEnvelope(i, i, sid, "t1", now.Add(time.Duration(i)*time.Millisecond), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m1",
			Role:      protocol.RoleAssistant,
			Delta:     "a",
		})
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		if i == 1 {
			firstEv = *ev
		}
		if ps.checkAndRecordSessionSeq(sid, *ev) {
			t.Fatalf("unexpected duplicate for fresh seq %d", i)
		}
	}

	if got := len(ps.sessionAppliedSeqs[sid]); got > maxSessionAppliedSeqWindow {
		t.Fatalf("sessionAppliedSeqs map size = %d, want <= %d", got, maxSessionAppliedSeqWindow)
	}
	// Exact duplicate of seq=1 (below floor) and seq=2500 (inside window) must both be rejected.
	if !ps.checkAndRecordSessionSeq(sid, firstEv) {
		t.Fatal("expected exact duplicate of seq=1 rejected")
	}
	// Reused seq=1 with a DIFFERENT payload (remote store wiped/rebuilt) must trigger reset, not be silently dropped!
	rebuiltEv, _ := protocol.NewEventEnvelope(1, 1, sid, "t-new", now.Add(time.Hour), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-new",
		Role:      protocol.RoleAssistant,
		Delta:     "rebuilt store",
	})
	if ps.checkAndRecordSessionSeq(sid, *rebuiltEv) {
		t.Fatal("expected distinct seq=1 envelope after store wipe to reset and NOT be dropped as duplicate")
	}
}

func startMemoryTestWSServer(
	t *testing.T,
	handler func(ctx context.Context, stream transport.Stream, req protocol.Request) *protocol.Response,
) string {
	t.Helper()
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
			resp := handler(ctx, stream, req)
			if resp == nil {
				continue
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}
	}))
	t.Cleanup(srv.Close)
	return "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
}

func TestPoolRemoveHostRemoveProjectAndListWorktreesEvictAllState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var wtListMu sync.Mutex
	wtList := []protocol.WorktreeInfo{
		{ID: "wt-a1", ProjectID: "proj-a1", Name: "main", Branch: "main", IsMain: true},
		{ID: "wt-a2", ProjectID: "proj-a1", Name: "feat", Branch: "feat"},
	}

	wsURL := startMemoryTestWSServer(t, func(_ context.Context, _ transport.Stream, req protocol.Request) *protocol.Response {
		switch req.Method {
		case protocol.MethodAuthHandshake:
			resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
				HostID:        "host-a",
				HostName:      "box-a",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    0,
				ZeroTelemetry: true,
			})
			return resp
		case protocol.MethodEventsSubscribe:
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			return resp
		case protocol.MethodWorktreeList:
			wtListMu.Lock()
			out := append([]protocol.WorktreeInfo(nil), wtList...)
			wtListMu.Unlock()
			resp, _ := protocol.NewResponse(*req.ID, out)
			return resp
		case protocol.MethodWorktreeBranches:
			resp, _ := protocol.NewResponse(*req.ID, []protocol.BranchRef{{Name: "main", Current: true}})
			return resp
		case protocol.MethodProjectRemove:
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			return resp
		default:
			return protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
		}
	})

	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-a",
		Name:    "box-a",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-a"); err != nil {
		t.Fatalf("AddHost(host-a): %v", err)
	}
	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-b",
		Name:    "box-b",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, "tok-b"); err != nil {
		t.Fatalf("AddHost(host-b): %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-a"); err != nil {
		t.Fatalf("ConnectHost(host-a): %v", err)
	}

	// Seed rich projected state across host-a (2 projects) and host-b (1 project).
	pool.mu.Lock()
	pool.proj.projects["proj-a1"] = protocol.Project{ID: "proj-a1", HostID: "host-a", Name: "A1"}
	pool.proj.projectHosts["proj-a1"] = "host-a"
	pool.proj.worktrees["proj-a1"] = []protocol.WorktreeInfo{
		{ID: "wt-a1", ProjectID: "proj-a1", Branch: "main"},
		{ID: "wt-a2", ProjectID: "proj-a1", Branch: "feat"},
	}
	pool.proj.branches["proj-a1"] = []protocol.BranchRef{{Name: "main"}}
	pool.proj.worktreeFiles["project:proj-a1"] = []string{"README.md"}
	pool.proj.worktreeFiles["wt-a1"] = []string{"a1.go"}
	pool.proj.worktreeFiles["wt-a2"] = []string{"a2.go"}
	pool.proj.diffs["wt-a1"] = protocol.DiffUpdatedPayload{WorktreeID: "wt-a1", Patch: "+a1"}
	pool.proj.diffs["wt-a2"] = protocol.DiffUpdatedPayload{WorktreeID: "wt-a2", Patch: "+a2"}
	pool.proj.sessions["sess-a1"] = protocol.Session{ID: "sess-a1", HostID: "host-a", ProjectID: "proj-a1", WorktreeID: "wt-a1"}
	pool.proj.ensureTimeline("sess-a1")
	pool.proj.putOptimistic(&optimisticRecord{
		hostID: "host-a",
		msg:    OptimisticMessage{ClientMsgID: "cmsg-a1", SessionID: "sess-a1", Text: "pending"},
	})
	pool.proj.ensureTimeline("sess-a-arch")
	pool.proj.recordArchivedTimelineAccess("sess-a-arch", "host-a")

	pool.proj.projects["proj-a2"] = protocol.Project{ID: "proj-a2", HostID: "host-a", Name: "A2"}
	pool.proj.projectHosts["proj-a2"] = "host-a"
	pool.proj.worktrees["proj-a2"] = []protocol.WorktreeInfo{{ID: "wt-a2p", ProjectID: "proj-a2", Branch: "main"}}
	pool.proj.worktreeFiles["wt-a2p"] = []string{"a2p.go"}
	pool.proj.diffs["wt-a2p"] = protocol.DiffUpdatedPayload{WorktreeID: "wt-a2p", Patch: "+a2p"}
	pool.proj.sessions["sess-a2"] = protocol.Session{ID: "sess-a2", HostID: "host-a", ProjectID: "proj-a2", WorktreeID: "wt-a2p"}
	pool.proj.ensureTimeline("sess-a2")
	pool.proj.putOptimistic(&optimisticRecord{
		hostID: "host-a",
		msg:    OptimisticMessage{ClientMsgID: "cmsg-a2", SessionID: "sess-a2", Text: "pending-a2"},
	})

	pool.proj.projects["proj-b1"] = protocol.Project{ID: "proj-b1", HostID: "host-b", Name: "B1"}
	pool.proj.projectHosts["proj-b1"] = "host-b"
	pool.proj.worktrees["proj-b1"] = []protocol.WorktreeInfo{{ID: "wt-b1", ProjectID: "proj-b1", Branch: "main"}}
	pool.proj.worktreeFiles["wt-b1"] = []string{"b1.go"}
	pool.proj.diffs["wt-b1"] = protocol.DiffUpdatedPayload{WorktreeID: "wt-b1", Patch: "+b1"}
	pool.proj.sessions["sess-b1"] = protocol.Session{ID: "sess-b1", HostID: "host-b", ProjectID: "proj-b1", WorktreeID: "wt-b1"}
	pool.proj.ensureTimeline("sess-b1")
	pool.mu.Unlock()

	// 1. ListWorktrees prunes diffs and worktreeFiles for removed worktree wt-a2.
	wtListMu.Lock()
	wtList = []protocol.WorktreeInfo{{ID: "wt-a1", ProjectID: "proj-a1", Name: "main", Branch: "main", IsMain: true}}
	wtListMu.Unlock()
	if _, err := pool.ListWorktrees(ctx, "host-a", "proj-a1"); err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	pool.mu.RLock()
	if _, ok := pool.proj.diffs["wt-a2"]; ok {
		t.Fatal("ListWorktrees must evict diffs for removed worktree wt-a2")
	}
	if _, ok := pool.proj.worktreeFiles["wt-a2"]; ok {
		t.Fatal("ListWorktrees must evict worktreeFiles for removed worktree wt-a2")
	}
	if _, ok := pool.proj.diffs["wt-a1"]; !ok {
		t.Fatal("ListWorktrees must keep diffs for retained worktree wt-a1")
	}
	pool.mu.RUnlock()

	// 2. RemoveProject evicts worktree diffs and all sessions/timelines/optimistic for proj-a2.
	if err := pool.RemoveProject(ctx, "host-a", "proj-a2"); err != nil {
		t.Fatalf("RemoveProject(proj-a2): %v", err)
	}
	pool.mu.RLock()
	if _, ok := pool.proj.diffs["wt-a2p"]; ok {
		t.Fatal("RemoveProject must evict diffs for project worktrees")
	}
	if _, ok := pool.proj.sessions["sess-a2"]; ok {
		t.Fatal("RemoveProject must evict sessions belonging to project")
	}
	if _, ok := pool.proj.timelines["sess-a2"]; ok {
		t.Fatal("RemoveProject must evict timelines belonging to project")
	}
	if _, ok := pool.proj.optimistic["cmsg-a2"]; ok {
		t.Fatal("RemoveProject must evict optimistic records belonging to project sessions")
	}
	pool.mu.RUnlock()

	// 3. RemoveHost evicts ALL projects, worktrees, branches, worktreeFiles, diffs,
	//    sessions, timelines, archived timelines, and optimistic entries for host-a
	//    while leaving host-b untouched.
	if err := pool.RemoveHost("host-a"); err != nil {
		t.Fatalf("RemoveHost(host-a): %v", err)
	}
	pool.mu.RLock()
	defer pool.mu.RUnlock()
	for _, check := range []struct {
		name   string
		exists bool
	}{
		{"projects[proj-a1]", func() bool { _, ok := pool.proj.projects["proj-a1"]; return ok }()},
		{"projectHosts[proj-a1]", func() bool { _, ok := pool.proj.projectHosts["proj-a1"]; return ok }()},
		{"worktrees[proj-a1]", func() bool { _, ok := pool.proj.worktrees["proj-a1"]; return ok }()},
		{"branches[proj-a1]", func() bool { _, ok := pool.proj.branches["proj-a1"]; return ok }()},
		{"worktreeFiles[project:proj-a1]", func() bool { _, ok := pool.proj.worktreeFiles["project:proj-a1"]; return ok }()},
		{"worktreeFiles[wt-a1]", func() bool { _, ok := pool.proj.worktreeFiles["wt-a1"]; return ok }()},
		{"diffs[wt-a1]", func() bool { _, ok := pool.proj.diffs["wt-a1"]; return ok }()},
		{"sessions[sess-a1]", func() bool { _, ok := pool.proj.sessions["sess-a1"]; return ok }()},
		{"timelines[sess-a1]", func() bool { _, ok := pool.proj.timelines["sess-a1"]; return ok }()},
		{"timelines[sess-a-arch]", func() bool { _, ok := pool.proj.timelines["sess-a-arch"]; return ok }()},
		{"optimistic[cmsg-a1]", func() bool { _, ok := pool.proj.optimistic["cmsg-a1"]; return ok }()},
	} {
		if check.exists {
			t.Fatalf("RemoveHost(host-a) leaked %s", check.name)
		}
	}
	if len(pool.proj.archivedTimelineOrder) != 0 {
		t.Fatalf("RemoveHost(host-a) left archivedTimelineOrder=%v", pool.proj.archivedTimelineOrder)
	}
	// Verify host-b state remained completely intact.
	if _, ok := pool.proj.projects["proj-b1"]; !ok {
		t.Fatal("RemoveHost(host-a) must not delete host-b projects")
	}
	if _, ok := pool.proj.sessions["sess-b1"]; !ok {
		t.Fatal("RemoveHost(host-a) must not delete host-b sessions")
	}
	if _, ok := pool.proj.diffs["wt-b1"]; !ok {
		t.Fatal("RemoveHost(host-a) must not delete host-b diffs")
	}
}

func TestEvictSessionProjectionOptimisticTurnTrackersPeerGhostsAndDeltaBufBounds(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)

	// 1. evictSessionProjection sweeps optimistic records for target session only.
	ps.sessions["sess-1"] = protocol.Session{ID: "sess-1", HostID: "h1", ProjectID: "proj-1", Status: protocol.SessionRunning}
	ps.sessions["sess-2"] = protocol.Session{ID: "sess-2", HostID: "h1", ProjectID: "proj-1", Status: protocol.SessionRunning}
	ps.putOptimistic(&optimisticRecord{hostID: "h1", msg: OptimisticMessage{ClientMsgID: "opt-1a", SessionID: "sess-1", Text: "a"}})
	ps.putOptimistic(&optimisticRecord{hostID: "h1", msg: OptimisticMessage{ClientMsgID: "opt-1b", SessionID: "sess-1", Text: "b"}})
	ps.putOptimistic(&optimisticRecord{hostID: "h1", msg: OptimisticMessage{ClientMsgID: "opt-2", SessionID: "sess-2", Text: "keep"}})

	ps.evictSessionProjection("sess-1")
	if _, exists := ps.optimistic["opt-1a"]; exists {
		t.Fatal("evictSessionProjection must delete opt-1a")
	}
	if _, exists := ps.optimistic["opt-1b"]; exists {
		t.Fatal("evictSessionProjection must delete opt-1b")
	}
	if _, exists := ps.optimistic["opt-2"]; !exists {
		t.Fatal("evictSessionProjection must retain opt-2 for other session")
	}

	// 2. projectPeerMessageCore must NOT create ghost timelines for archived/deleted siblings.
	ps.projectPeerMessagesBatch("", []protocol.PeerMessage{{
		ID:            "pm-ghost-check",
		ProjectID:     "proj-1",
		FromSessionID: "sess-archived-sibling",
		ToSessionID:   "sess-2",
		Kind:          protocol.PeerMsgInfo,
		Body:          "hello active sibling",
		CreatedAt:     now,
	}})
	if _, ghost := ps.timelines["sess-archived-sibling"]; ghost {
		t.Fatal("projectPeerMessageCore created ghost timeline for archived/deleted sibling")
	}
	if tl2 := ps.timelines["sess-2"]; tl2 == nil || len(tl2.PeerMessages) != 1 {
		t.Fatalf("expected peer message projected on active sess-2, got %+v", tl2)
	}

	// 3. turnStreamTrack cleanup on EventSessionError and EventSessionUpdated (idle & stopped).
	var seq uint64
	emit := func(sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now.Add(time.Duration(seq)*time.Second), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		ps.applyEvent("h1", *ev)
	}
	emit("sess-err", "t-err", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t-err", Prompt: "run"})
	emit("sess-err", "t-err", protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Delta: "streaming"})
	if ps.turnStreamTrack[turnTrackKey("sess-err", "t-err")] == nil {
		t.Fatal("expected turnStreamTrack entry during active stream")
	}
	emit("sess-err", "t-err", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       protocol.RPCError{Code: protocol.CodeInternalError, Message: "boom"},
		Recoverable: false,
	})
	if ps.turnStreamTrack[turnTrackKey("sess-err", "t-err")] != nil {
		t.Fatal("expected turnStreamTrack entry cleaned up on non-recoverable EventSessionError")
	}

	emit("sess-idle", "t-idle", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t-idle", Prompt: "run"})
	emit("sess-idle", "t-idle", protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m2", Delta: "streaming"})
	if ps.turnStreamTrack[turnTrackKey("sess-idle", "t-idle")] == nil {
		t.Fatal("expected turnStreamTrack entry before idle update")
	}
	emit("sess-idle", "", protocol.EventSessionUpdated, protocol.Session{ID: "sess-idle", ProjectID: "proj-1", Status: protocol.SessionIdle})
	if ps.turnStreamTrack[turnTrackKey("sess-idle", "t-idle")] != nil {
		t.Fatal("expected turnStreamTrack entry cleaned up on EventSessionUpdated(idle)")
	}

	// 4. Out-of-order deltaBufs evict completed toolOut & thought even when !sessionBackfilled,
	//    and deltaBufEntry.appendSeq compacts chunks when > maxDeltaBufChunks (256).
	const oooSID = "sess-ooo-evict"
	ps.applyEvent("h1", protocol.EventEnvelope{
		Seq: 200, SessionID: oooSID, TurnID: "t1", Timestamp: now, Type: protocol.EventToolCallUpdated,
		Payload: mustMarshalJSON(t, protocol.ToolCallUpdatePayload{ToolCallID: "tc1", Status: "running", OutputDelta: "tail"}),
	})
	ps.applyEvent("h1", protocol.EventEnvelope{
		Seq: 199, SessionID: oooSID, TurnID: "t1", Timestamp: now, Type: protocol.EventToolCallUpdated,
		Payload: mustMarshalJSON(t, protocol.ToolCallUpdatePayload{ToolCallID: "tc1", Status: "running", OutputDelta: "head-"}),
	})
	if ps.deltaBufs[oooSID] == nil || len(ps.deltaBufs[oooSID].toolOut) != 1 {
		t.Fatalf("expected active out-of-order toolOut buffer before completion, got %+v", ps.deltaBufs[oooSID])
	}
	ps.applyEvent("h1", protocol.EventEnvelope{
		Seq: 201, SessionID: oooSID, TurnID: "t1", Timestamp: now, Type: protocol.EventToolCallUpdated,
		Payload: mustMarshalJSON(t, protocol.ToolCallUpdatePayload{ToolCallID: "tc1", Status: "done", OutputDelta: "!"}),
	})
	if ps.deltaBufs[oooSID] != nil && len(ps.deltaBufs[oooSID].toolOut) != 0 {
		t.Fatalf("expected completed toolOut buffer evicted even when !sessionBackfilled, got %+v", ps.deltaBufs[oooSID].toolOut)
	}

	ps.applyEvent("h1", protocol.EventEnvelope{
		Seq: 300, SessionID: oooSID, TurnID: "t1", Timestamp: now, Type: protocol.EventThoughtDelta,
		Payload: mustMarshalJSON(t, protocol.ThoughtDeltaPayload{ThoughtID: "th1", Delta: "part2", Completed: false}),
	})
	ps.applyEvent("h1", protocol.EventEnvelope{
		Seq: 299, SessionID: oooSID, TurnID: "t1", Timestamp: now, Type: protocol.EventThoughtDelta,
		Payload: mustMarshalJSON(t, protocol.ThoughtDeltaPayload{ThoughtID: "th1", Delta: "part1-", Completed: false}),
	})
	ps.applyEvent("h1", protocol.EventEnvelope{
		Seq: 301, SessionID: oooSID, TurnID: "t1", Timestamp: now, Type: protocol.EventThoughtDelta,
		Payload: mustMarshalJSON(t, protocol.ThoughtDeltaPayload{ThoughtID: "th1", Delta: "-end", Completed: true}),
	})
	if ps.deltaBufs[oooSID] != nil && len(ps.deltaBufs[oooSID].thought) != 0 {
		t.Fatalf("expected completed thought buffer evicted even when !sessionBackfilled, got %+v", ps.deltaBufs[oooSID].thought)
	}

	var entry deltaBufEntry
	// Feed 600 non-contiguous out-of-order chunks (seqs 1200, 1198, ..., 2) to trigger compaction.
	for i := 600; i >= 1; i-- {
		entry.appendSeq(uint64(i*2), "x")
		if len(entry.chunks) > maxDeltaBufChunks {
			t.Fatalf("deltaBufEntry.chunks grew to %d > %d at step %d", len(entry.chunks), maxDeltaBufChunks, i)
		}
	}
	if rendered := entry.renderString(); len(rendered) != 600 {
		t.Fatalf("compacted deltaBufEntry lost content: got len=%d, want 600", len(rendered))
	}
}

func TestArchivedTimelineLRUCapAndPoolTrimMobileMemory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	now := time.Now().UTC().Truncate(time.Millisecond)
	archivedIDs := map[string]bool{"arch-1": true, "arch-2": true, "arch-3": true}

	wsURL := startMemoryTestWSServer(t, func(_ context.Context, _ transport.Stream, req protocol.Request) *protocol.Response {
		switch req.Method {
		case protocol.MethodAuthHandshake:
			resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
				HostID: "host-lru", HostName: "lru-box", DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion, CurrentSeq: 10, ZeroTelemetry: true,
			})
			return resp
		case protocol.MethodEventsSubscribe:
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			return resp
		case protocol.MethodSessionGet:
			var p struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			resp, _ := protocol.NewResponse(*req.ID, protocol.Session{
				ID: p.SessionID, ProjectID: "proj-1", HostID: "host-lru",
				Archived: archivedIDs[p.SessionID], Status: protocol.SessionStopped,
			})
			return resp
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID == "" {
				resp, _ := protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 10})
				return resp
			}
			ev, _ := protocol.NewEventEnvelope(1, 1, p.SessionID, "t1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "m-" + p.SessionID, Role: protocol.RoleAssistant, Content: "History for " + p.SessionID,
			})
			resp, _ := protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
				Events: []protocol.EventEnvelope{*ev}, CurrentSeq: 10, HasMore: false,
			})
			return resp
		default:
			return protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
		}
	})

	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()
	if err := pool.AddHost(protocol.HostInfo{
		ID: "host-lru", Name: "lru-box", Mode: protocol.TransportLocal, Address: wsURL,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-lru"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Seed 1 active session with tool call + cached ActivitySummary + idle deltaBuf.
	pool.mu.Lock()
	pool.proj.sessions["active-1"] = protocol.Session{
		ID: "active-1", HostID: "host-lru", ProjectID: "proj-1", Status: protocol.SessionIdle,
	}
	tlActive := pool.proj.ensureTimeline("active-1")
	tlActive.ToolCalls = []ToolCallState{{ToolCallID: "tc-a", Name: "read_file", Kind: "read", Status: "done", Output: "ok"}}
	pool.proj.bumpActivityRev("active-1")
	pool.proj.ensureDeltaBufs("active-1").msg = map[string]*deltaBufEntry{"m-stale": {idx: -1}}
	pool.mu.Unlock()
	_ = pool.SessionActivitySummary("active-1")

	// Hydrate arch-1, then arch-2 -> both retained (LRU cap = 2).
	if err := pool.HydrateSessionTimeline(ctx, "host-lru", "arch-1"); err != nil {
		t.Fatalf("HydrateSessionTimeline(arch-1): %v", err)
	}
	if err := pool.HydrateSessionTimeline(ctx, "host-lru", "arch-2"); err != nil {
		t.Fatalf("HydrateSessionTimeline(arch-2): %v", err)
	}
	// Re-inspect arch-1 so LRU order becomes [arch-2, arch-1].
	if err := pool.HydrateSessionTimeline(ctx, "host-lru", "arch-1"); err != nil {
		t.Fatalf("HydrateSessionTimeline(arch-1 refresh): %v", err)
	}
	// Hydrate arch-3 -> must evict oldest (arch-2) and retain arch-1 & arch-3.
	if err := pool.HydrateSessionTimeline(ctx, "host-lru", "arch-3"); err != nil {
		t.Fatalf("HydrateSessionTimeline(arch-3): %v", err)
	}

	snap := pool.Snapshot()
	if _, ok := snap.Timelines["arch-2"]; ok {
		t.Fatal("expected oldest archived timeline arch-2 evicted after 3rd archived hydration")
	}
	if _, ok := snap.Timelines["arch-1"]; !ok {
		t.Fatal("expected recently re-accessed arch-1 retained")
	}
	if _, ok := snap.Timelines["arch-3"]; !ok {
		t.Fatal("expected newly hydrated arch-3 retained")
	}

	// TrimMobileMemory evicts all archived-only timelines, clears activityCache, and drops idle deltaBufs.
	pool.TrimMobileMemory()

	pool.mu.RLock()
	if _, ok := pool.proj.timelines["arch-1"]; ok {
		t.Fatal("TrimMobileMemory must evict archived-only timeline arch-1")
	}
	if _, ok := pool.proj.timelines["arch-3"]; ok {
		t.Fatal("TrimMobileMemory must evict archived-only timeline arch-3")
	}
	if _, ok := pool.proj.timelines["active-1"]; !ok {
		t.Fatal("TrimMobileMemory must preserve active session timeline active-1")
	}
	pool.proj.activityCacheMu.Lock()
	cacheLen := len(pool.proj.activityCache)
	pool.proj.activityCacheMu.Unlock()
	if cacheLen != 0 {
		t.Fatalf("TrimMobileMemory must clear activityCache, got len=%d", cacheLen)
	}
	if len(pool.proj.deltaBufs) != 0 {
		t.Fatalf("TrimMobileMemory must drop idle deltaBufs, got %+v", pool.proj.deltaBufs)
	}
	pool.mu.RUnlock()
}

func TestPTYConnNaturalEOFNoGoroutineLeakAndFullChunkChNonBlocking(t *testing.T) {
	// Part A: Natural WebSocket EOF must not leak the wsReadLoop cancellation goroutine.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		_ = ws.Write(r.Context(), websocket.MessageBinary, []byte("hello-pty"))
		_ = ws.Close(websocket.StatusNormalClosure, "shell exited")
	}))
	defer srv.Close()

	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Warm up runtime and record baseline goroutines.
	time.Sleep(20 * time.Millisecond)
	runtime.GC()
	baseline := runtime.NumGoroutine()

	var cleanupCalls atomic.Int32
	for i := 0; i < 8; i++ {
		wsConn, _, err := dialPTYWebSocket(ctx, protocol.HostInfo{Address: wsAddr}, protocol.TransportLocal, "", "/pty")
		if err != nil {
			t.Fatalf("dialPTYWebSocket(%d): %v", i, err)
		}
		ptyConn := newPTYConn(fmt.Sprintf("pty-%d", i), nil, wsConn, func() {
			cleanupCalls.Add(1)
		}, nil)

		data, readErr := io.ReadAll(ptyConn)
		if readErr != nil {
			t.Fatalf("ReadAll(%d): %v", i, readErr)
		}
		if string(data) != "hello-pty" {
			t.Fatalf("PTY output = %q, want hello-pty", string(data))
		}
		// Intentionally do NOT call ptyConn.Close() yet to verify natural EOF exits both goroutines!
		_ = ptyConn
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline+4 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > baseline+4 {
		t.Fatalf("suspected goroutine leak after 8 natural PTY EOFs: baseline=%d after=%d", baseline, after)
	}

	// Verify Close invokes cleanupTransport once.
	wsConn, _, err := dialPTYWebSocket(ctx, protocol.HostInfo{Address: wsAddr}, protocol.TransportLocal, "", "/pty")
	if err != nil {
		t.Fatalf("dialPTYWebSocket(close): %v", err)
	}
	ptyClose := newPTYConn("pty-close", nil, wsConn, func() { cleanupCalls.Add(1) }, nil)
	_ = ptyClose.Close()
	_ = ptyClose.Close()
	if got := cleanupCalls.Load(); got != 1 {
		t.Fatalf("expected cleanupTransport called exactly once, got %d", got)
	}

	// Part B: RPC deliverOutput must NEVER block. Within the 8MiB overflow budget
	// every chunk is readable, in order. Past that budget the stream is marked
	// overflow and the caller still is not blocked.
	rpcPTY := newPTYConn("pty-full", nil, nil, nil, nil)
	const rpcN = 512
	done := make(chan struct{})
	go func() {
		for i := range rpcN {
			rpcPTY.deliverOutput([]byte(fmt.Sprintf("chunk-%03d\n", i)))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("deliverOutput blocked indefinitely on full chunkCh")
	}
	rpcPTY.markEOF()
	out, err := io.ReadAll(rpcPTY)
	if err != nil {
		t.Fatalf("ReadAll(rpcPTY): %v", err)
	}
	var want strings.Builder
	for i := range rpcN {
		fmt.Fprintf(&want, "chunk-%03d\n", i)
	}
	if string(out) != want.String() {
		t.Fatalf("RPC PTY dropped or reordered output: got %d bytes, want %d", len(out), want.Len())
	}

	// Part C: dedicated websocket delivery blocks instead of dropping.
	wsPTY := newPTYConn("pty-ws-bp", nil, nil, nil, nil)
	const wsN = 200
	wsDone := make(chan struct{})
	go func() {
		for i := range wsN {
			wsPTY.deliverOutputWs([]byte{byte(i)})
		}
		wsPTY.markEOF()
		close(wsDone)
	}()
	wsOut, err := io.ReadAll(wsPTY)
	if err != nil {
		t.Fatalf("ReadAll(wsPTY): %v", err)
	}
	select {
	case <-wsDone:
	case <-time.After(2 * time.Second):
		t.Fatal("deliverOutputWs did not finish once the reader caught up")
	}
	if len(wsOut) != wsN {
		t.Fatalf("websocket PTY lost bytes: got %d, want %d", len(wsOut), wsN)
	}
	for i := range wsN {
		if wsOut[i] != byte(i) {
			t.Fatalf("websocket PTY reordered at %d: got %d", i, wsOut[i])
		}
	}

	// Part D: RPC overflow past 8MiB still does not block, and the retained prefix
	// is delivered in order before the reset error.
	overPTY := newPTYConn("pty-over", nil, nil, nil, nil)
	const overChunk = 64 << 10
	payload := bytes.Repeat([]byte{'Z'}, overChunk)
	overDone := make(chan int, 1)
	go func() {
		n := 0
		for range 300 {
			overPTY.deliverOutput(payload)
			n++
		}
		overDone <- n
	}()
	var gotOver []byte
	buf := make([]byte, 32<<10)
	var readErr error
	overDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(overDeadline) {
		n, rerr := overPTY.Read(buf)
		if n > 0 {
			gotOver = append(gotOver, buf[:n]...)
		}
		if rerr != nil {
			readErr = rerr
			break
		}
	}
	select {
	case sent := <-overDone:
		if sent != 300 {
			t.Fatalf("overflow producer sent %d, want 300", sent)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deliverOutput blocked once the overflow budget was exhausted")
	}
	if !errors.Is(readErr, errPTYOutputOverflow) {
		t.Fatalf("expected overflow reset after drain, got %v (read %d bytes)", readErr, len(gotOver))
	}
	if !overPTY.ConsumeOverflow() {
		t.Fatal("expected ConsumeOverflow after the retained prefix was drained")
	}
	if len(gotOver) == 0 || len(gotOver)%overChunk != 0 || len(gotOver) >= 300*overChunk {
		t.Fatalf("retained overflow prefix = %d bytes, want a positive multiple of %d below %d", len(gotOver), overChunk, 300*overChunk)
	}
	for i, b := range gotOver {
		if b != 'Z' {
			t.Fatalf("retained prefix corrupted at %d", i)
		}
	}
}

func TestRPCConnNotifyBufCapPreservesSyncFences(t *testing.T) {
	c := &RPCConn{
		onNotify: func(string, json.RawMessage) {},
	}
	c.notifyCond = sync.NewCond(&c.notifyMu)

	fence := make(chan struct{})
	c.notifyMu.Lock()
	c.notifyBuf = append(c.notifyBuf, queuedNotification{fence: fence})
	c.notifyMu.Unlock()

	for i := 0; i < maxNotifyBufLen+250; i++ {
		c.enqueueNotification("events.push", json.RawMessage(`{"i":1}`))
	}

	c.notifyMu.Lock()
	bufLen := len(c.notifyBuf)
	hasFence := false
	for _, item := range c.notifyBuf {
		if item.fence == fence {
			hasFence = true
			break
		}
	}
	c.notifyMu.Unlock()

	if bufLen > maxNotifyBufLen {
		t.Fatalf("notifyBuf exceeded cap: len=%d > %d", bufLen, maxNotifyBufLen)
	}
	if !hasFence {
		t.Fatal("enqueueNotification dropped a SyncNotifications fence while enforcing cap")
	}
}

func TestCompactSnapshotForMobileOmitsWorktreeFilesAndCompactsCoveredWorkLog(t *testing.T) {
	hugePrompt := strings.Repeat("detailed subagent prompt context ", 400)
	hugeReply := strings.Repeat("detailed subagent final reply text ", 400)
	longSummary := strings.Repeat("工作摘要内容测试", 80)                                 // 640 runes > 200
	giantNoFilesPatch := strings.Repeat("+raw_patch_line_without_files\n", 10000) // ~300 KiB > 256 KiB

	wl := protocol.WorkLogPayload{
		EntryID: "sub-1",
		TurnID:  "turn-1",
		Seq:     42,
		Kind:    "subagent",
		Title:   "Review Worker",
		Summary: longSummary,
		Status:  "done",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID:  "sess-child-1",
			Role:            "review",
			Harness:         protocol.HarnessCodex,
			Model:           "gpt-5.4",
			ReasoningEffort: "high",
			Ephemeral:       true,
			Prompt:          hugePrompt,
			FinalReply:      hugeReply,
			DurationMs:      3200,
		},
	}
	sum := SummarizeActivity(nil, []protocol.WorkLogPayload{wl})
	snap := StateSnapshot{
		WorktreeFiles: map[string][]string{
			"wt-1":           {"a.go", "b.go"},
			"project:proj-1": {"README.md"},
		},
		Diffs: map[string]protocol.DiffUpdatedPayload{
			"wt-giant-nofiles": {
				WorktreeID:     "wt-giant-nofiles",
				Patch:          giantNoFilesPatch,
				Files:          nil,
				TotalAdditions: 10000,
			},
		},
		Timelines: map[string]*SessionTimeline{
			"sess-1": {
				SessionID:       "sess-1",
				WorkLog:         []protocol.WorkLogPayload{wl},
				ActivitySummary: &sum,
			},
		},
	}

	compact := CompactSnapshotForMobile(snap)
	if compact.WorktreeFiles != nil {
		t.Fatalf("expected CompactSnapshotForMobile to omit WorktreeFiles (nil), got %+v", compact.WorktreeFiles)
	}
	if compact.Diffs["wt-giant-nofiles"].Patch != "" {
		t.Fatalf("expected >256KiB raw patch without Files cleared, got len=%d", len(compact.Diffs["wt-giant-nofiles"].Patch))
	}
	gotWL := compact.Timelines["sess-1"].WorkLog[0]
	if gotWL.EntryID != "sub-1" || gotWL.TurnID != "turn-1" || gotWL.Seq != 42 || gotWL.Kind != "subagent" || gotWL.Status != "done" {
		t.Fatalf("covered WorkLog identity/status fields altered: %+v", gotWL)
	}
	if utf8.RuneCountInString(gotWL.Summary) > mobileCoveredWorkLogSummaryMaxRunes {
		t.Fatalf("expected covered WorkLog.Summary <= %d runes, got %d", mobileCoveredWorkLogSummaryMaxRunes, utf8.RuneCountInString(gotWL.Summary))
	}
	if gotWL.Subagent == nil {
		t.Fatal("expected covered WorkLog.Subagent struct preserved")
	}
	if gotWL.Subagent.Prompt != "" || gotWL.Subagent.FinalReply != "" {
		t.Fatalf("expected covered WorkLog.Subagent Prompt/FinalReply stripped, got prompt=%d reply=%d",
			len(gotWL.Subagent.Prompt), len(gotWL.Subagent.FinalReply))
	}
	if gotWL.Subagent.ChildSessionID != "sess-child-1" || gotWL.Subagent.Role != "review" ||
		gotWL.Subagent.Harness != protocol.HarnessCodex || gotWL.Subagent.Model != "gpt-5.4" {
		t.Fatalf("expected covered WorkLog.Subagent metadata preserved, got %+v", gotWL.Subagent)
	}
	// Verify input snapshot was not mutated.
	if snap.Timelines["sess-1"].WorkLog[0].Subagent.Prompt != hugePrompt ||
		snap.Timelines["sess-1"].WorkLog[0].Subagent.FinalReply != hugeReply {
		t.Fatal("CompactSnapshotForMobile mutated input snapshot WorkLog.Subagent")
	}
}

func TestResumeConnectionsDeduplicatesConcurrentProbes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var pingCount atomic.Int32
	pingEntered := make(chan struct{}, 8)
	releasePing := make(chan struct{})
	var releaseOnce sync.Once

	wsURL := startMemoryTestWSServer(t, func(_ context.Context, _ transport.Stream, req protocol.Request) *protocol.Response {
		switch req.Method {
		case protocol.MethodAuthHandshake:
			resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
				HostID: "host-probe", HostName: "probe-box", DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion, CurrentSeq: 0, ZeroTelemetry: true,
			})
			return resp
		case protocol.MethodEventsSubscribe:
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			return resp
		case protocol.MethodDaemonPing:
			pingCount.Add(1)
			select {
			case pingEntered <- struct{}{}:
			default:
			}
			<-releasePing
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"current_seq": 0})
			return resp
		default:
			return protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
		}
	})

	pool := NewPool(PoolOptions{
		DisableAutoReconnect: true,
		ResumePingTimeout:    2 * time.Second,
	})
	defer func() {
		releaseOnce.Do(func() { close(releasePing) })
		_ = pool.Close()
	}()

	if err := pool.AddHost(protocol.HostInfo{
		ID: "host-probe", Name: "probe-box", Mode: protocol.TransportLocal, Address: wsURL,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-probe"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Trigger 5 rapid ResumeConnections calls while the first DaemonPing is in-flight.
	for i := 0; i < 5; i++ {
		pool.ResumeConnections(ctx)
	}
	select {
	case <-pingEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first DaemonPing")
	}
	time.Sleep(40 * time.Millisecond)
	if got := pingCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 deduplicated in-flight DaemonPing, got %d", got)
	}

	// Release ping, wait for completion, and verify subsequent ResumeConnections can probe again.
	releaseOnce.Do(func() { close(releasePing) })
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pool.mu.RLock()
		inFlight := pool.hosts["host-probe"].probeInFlight
		pool.mu.RUnlock()
		if !inFlight {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	pool.ResumeConnections(ctx)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && pingCount.Load() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := pingCount.Load(); got != 2 {
		t.Fatalf("expected second DaemonPing after first probe completed, got %d", got)
	}
}

func TestMobileHydratedTimelineLRUCapAndTrimPreservesActiveAndRecent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	now := time.Now().UTC().Truncate(time.Millisecond)
	var replayCalls atomic.Int32

	wsURL := startMemoryTestWSServer(t, func(_ context.Context, _ transport.Stream, req protocol.Request) *protocol.Response {
		switch req.Method {
		case protocol.MethodAuthHandshake:
			resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
				HostID: "host-mob-lru", HostName: "mob-box", DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion, CurrentSeq: 10, ZeroTelemetry: true,
			})
			return resp
		case protocol.MethodEventsSubscribe:
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			return resp
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID == "" {
				resp, _ := protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 10})
				return resp
			}
			replayCalls.Add(1)
			ev, _ := protocol.NewEventEnvelope(1, 1, p.SessionID, "t1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "m-" + p.SessionID, Role: protocol.RoleAssistant, Content: "History for " + p.SessionID,
			})
			resp, _ := protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
				Events: []protocol.EventEnvelope{*ev}, CurrentSeq: 1, HasMore: false,
			})
			return resp
		default:
			return protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
		}
	})

	pool := NewPool(PoolOptions{
		ClientName:           "skein-mobile",
		ClientPlatform:       "mobile",
		DisableAutoReconnect: true,
	})
	defer func() { _ = pool.Close() }()
	if err := pool.AddHost(protocol.HostInfo{
		ID: "host-mob-lru", Name: "mob-box", Mode: protocol.TransportLocal, Address: wsURL,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-mob-lru"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Seed 3 protected sessions + 15 idle sessions.
	pool.mu.Lock()
	pool.proj.sessions["s-run"] = protocol.Session{ID: "s-run", HostID: "host-mob-lru", ProjectID: "p1", Status: protocol.SessionRunning, LastSeq: 1}
	pool.proj.sessions["s-wait"] = protocol.Session{ID: "s-wait", HostID: "host-mob-lru", ProjectID: "p1", Status: protocol.SessionWaitingApproval, LastSeq: 1}
	pool.proj.sessions["s-bg"] = protocol.Session{
		ID: "s-bg", HostID: "host-mob-lru", ProjectID: "p1", Status: protocol.SessionIdle, LastSeq: 1,
		BackgroundSubagents:  1,
		BackgroundActivities: []protocol.BackgroundActivity{{ID: "bg-1", Kind: protocol.BackgroundActivitySubagent, Title: "worker"}},
	}
	for i := 1; i <= 15; i++ {
		sid := fmt.Sprintf("s-idle-%02d", i)
		pool.proj.sessions[sid] = protocol.Session{ID: sid, HostID: "host-mob-lru", ProjectID: "p1", Status: protocol.SessionIdle, LastSeq: 1}
	}
	pool.mu.Unlock()

	// Hydrate protected sessions first.
	for _, sid := range []string{"s-run", "s-wait", "s-bg"} {
		if err := pool.HydrateSessionTimeline(ctx, "host-mob-lru", sid); err != nil {
			t.Fatalf("HydrateSessionTimeline(%s): %v", sid, err)
		}
	}
	// Hydrate 15 idle sessions; mobile cap = 12 must evict oldest 3 (s-idle-01..03).
	for i := 1; i <= 15; i++ {
		sid := fmt.Sprintf("s-idle-%02d", i)
		if i == 1 {
			pool.mu.Lock()
			tl := pool.proj.ensureTimeline(sid)
			tl.Optimistic = []OptimisticMessage{{ClientMsgID: "opt-1", SessionID: sid, Kind: OptimisticKindTurnStart, Text: "pending"}}
			tl.QueuedTurns = []QueuedTurn{{QueueID: "q-1", SessionID: sid, Prompt: "queued"}}
			pool.mu.Unlock()
		}
		if err := pool.HydrateSessionTimeline(ctx, "host-mob-lru", sid); err != nil {
			t.Fatalf("HydrateSessionTimeline(%s): %v", sid, err)
		}
	}

	pool.mu.RLock()
	for _, sid := range []string{"s-run", "s-wait", "s-bg"} {
		if tl := pool.proj.timelines[sid]; tl == nil || len(tl.Messages) != 1 || tl.TimelineIncomplete {
			t.Fatalf("expected protected session %s retained intact, got %+v", sid, tl)
		}
	}
	for i := 1; i <= 3; i++ {
		sid := fmt.Sprintf("s-idle-%02d", i)
		if _, exists := pool.proj.sessions[sid]; !exists {
			t.Fatalf("expected evicted idle session %s kept in sessions map", sid)
		}
		tl := pool.proj.timelines[sid]
		if tl == nil || !tl.TimelineIncomplete || len(tl.Messages) != 0 || len(tl.Turns) != 0 {
			t.Fatalf("expected evicted idle session %s stubbed with TimelineIncomplete=true, got %+v", sid, tl)
		}
		if pool.proj.sessionBackfilled[sid] {
			t.Fatalf("expected evicted idle session %s removed from sessionBackfilled", sid)
		}
	}
	// Optimistic and QueuedTurns must survive eviction on s-idle-01.
	if tl1 := pool.proj.timelines["s-idle-01"]; len(tl1.Optimistic) != 1 || len(tl1.QueuedTurns) != 1 {
		t.Fatalf("expected Optimistic & QueuedTurns preserved on evicted s-idle-01, got %+v", tl1)
	}
	for i := 4; i <= 15; i++ {
		sid := fmt.Sprintf("s-idle-%02d", i)
		tl := pool.proj.timelines[sid]
		if tl == nil || len(tl.Messages) != 1 || tl.TimelineIncomplete {
			t.Fatalf("expected recent idle session %s retained intact, got %+v", sid, tl)
		}
	}
	pool.mu.RUnlock()

	// Touch s-idle-04 so the 2 most recent idle sessions become [s-idle-15, s-idle-04].
	if err := pool.HydrateSessionTimeline(ctx, "host-mob-lru", "s-idle-04"); err != nil {
		t.Fatalf("HydrateSessionTimeline(s-idle-04 refresh): %v", err)
	}

	pool.TrimMobileMemory()

	pool.mu.RLock()
	for _, sid := range []string{"s-run", "s-wait", "s-bg", "s-idle-15", "s-idle-04"} {
		tl := pool.proj.timelines[sid]
		if tl == nil || len(tl.Messages) != 1 || tl.TimelineIncomplete {
			t.Fatalf("expected TrimMobileMemory to preserve %s, got %+v", sid, tl)
		}
	}
	for i := 1; i <= 14; i++ {
		if i == 4 {
			continue
		}
		sid := fmt.Sprintf("s-idle-%02d", i)
		tl := pool.proj.timelines[sid]
		if tl == nil || !tl.TimelineIncomplete || len(tl.Messages) != 0 {
			t.Fatalf("expected TrimMobileMemory to evict idle session %s to stub, got %+v", sid, tl)
		}
		if pool.proj.sessionBackfilled[sid] {
			t.Fatalf("expected TrimMobileMemory to clear sessionBackfilled[%s]", sid)
		}
	}
	pool.mu.RUnlock()

	// Evicted session cleanly re-hydrates when clicked again.
	beforeReplay := replayCalls.Load()
	if err := pool.HydrateSessionTimeline(ctx, "host-mob-lru", "s-idle-01"); err != nil {
		t.Fatalf("re-hydrate s-idle-01: %v", err)
	}
	if replayCalls.Load() <= beforeReplay {
		t.Fatal("expected re-hydration of evicted s-idle-01 to issue events.replay")
	}
	snap := pool.Snapshot()
	if tl := snap.Timelines["s-idle-01"]; tl == nil || tl.TimelineIncomplete || len(tl.Messages) != 1 {
		t.Fatalf("expected re-hydrated s-idle-01 complete with 1 message, got %+v", tl)
	}
}

func TestCloneSessionDeepClonesBackgroundActivities(t *testing.T) {
	orig := protocol.Session{
		ID:                   "sess-bg",
		BackgroundSubagents:  1,
		BackgroundActivities: []protocol.BackgroundActivity{{ID: "bg-1", Kind: protocol.BackgroundActivitySubagent, Title: "original"}},
	}
	cloned := cloneSession(orig)
	cloned.BackgroundActivities[0].Title = "mutated"
	if orig.BackgroundActivities[0].Title != "original" {
		t.Fatalf("cloneSession aliased BackgroundActivities slice: orig=%q", orig.BackgroundActivities[0].Title)
	}
}

func TestHydrateSessionTimelineCoalescesMultiPageNotifications(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	now := time.Now().UTC().Truncate(time.Millisecond)
	wsURL := startMemoryTestWSServer(t, func(_ context.Context, _ transport.Stream, req protocol.Request) *protocol.Response {
		switch req.Method {
		case protocol.MethodAuthHandshake:
			resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
				HostID: "host-coal", HostName: "coal-box", DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion, CurrentSeq: 4, ZeroTelemetry: true,
			})
			return resp
		case protocol.MethodEventsSubscribe:
			resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true})
			return resp
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID == "" {
				resp, _ := protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{CurrentSeq: 4})
				return resp
			}
			nextSeq := p.AfterSeq + 1
			ev, _ := protocol.NewEventEnvelope(nextSeq, nextSeq, p.SessionID, "t1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: fmt.Sprintf("m-%d", nextSeq), Role: protocol.RoleAssistant, Content: fmt.Sprintf("page %d", nextSeq),
			})
			resp, _ := protocol.NewResponse(*req.ID, protocol.ReplayEventsResult{
				Events: []protocol.EventEnvelope{*ev}, CurrentSeq: 4, HasMore: nextSeq < 4,
			})
			return resp
		default:
			return protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
		}
	})

	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()
	if err := pool.AddHost(protocol.HostInfo{
		ID: "host-coal", Name: "coal-box", Mode: protocol.TransportLocal, Address: wsURL,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-coal"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	pool.mu.Lock()
	pool.proj.sessions["s-4pages"] = protocol.Session{ID: "s-4pages", HostID: "host-coal", ProjectID: "p1", Status: protocol.SessionIdle, LastSeq: 4}
	pool.mu.Unlock()

	var notifyMu sync.Mutex
	var sources []PoolUpdateSource
	unsub := pool.SubscribeWithSource(func(_ string, src PoolUpdateSource) {
		notifyMu.Lock()
		sources = append(sources, src)
		notifyMu.Unlock()
	})
	defer unsub()

	if err := pool.HydrateSessionTimeline(ctx, "host-coal", "s-4pages"); err != nil {
		t.Fatalf("HydrateSessionTimeline: %v", err)
	}

	notifyMu.Lock()
	got := slices.Clone(sources)
	notifyMu.Unlock()
	if len(got) != 2 {
		t.Fatalf("expected 2 coalesced notifications across 4 replay pages (first page + completion), got %d: %v", len(got), got)
	}
	if got[0] != PoolUpdateHydration {
		t.Fatalf("expected first-page notification source PoolUpdateHydration, got %v", got[0])
	}
	snap := pool.Snapshot()
	if tl := snap.Timelines["s-4pages"]; tl == nil || len(tl.Messages) != 4 || tl.TimelineIncomplete {
		t.Fatalf("expected all 4 messages hydrated and complete, got %+v", tl)
	}
}

func mustMarshalJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return b
}
