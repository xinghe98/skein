package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWALEventSourcingDigestReplayAndClientMsgID(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "skein-wal.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open WAL store: %v", err)
	}
	defer func() { _ = st.Close() }()

	proj := protocol.Project{
		ID:            "proj_1",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	wt := protocol.WorktreeInfo{
		ID:        "wt_main",
		ProjectID: proj.ID,
		Name:      "main",
		Path:      "/workspace/skein",
		Branch:    "main",
		IsMain:    true,
	}
	if err := st.UpsertWorktree(ctx, wt); err != nil {
		t.Fatalf("UpsertWorktree: %v", err)
	}

	sessA := protocol.Session{
		ID:         "sess_a",
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		HostID:     "local",
		Title:      "Implement Wave 1B",
		Harness:    protocol.HarnessAntigravity,
		Model:      "gemini-3-pro",
		AccessMode: protocol.AccessAsk,
		Status:     protocol.SessionIdle,
		Capabilities: protocol.Capabilities{
			CanSteer:          true,
			SupportsThinking:  true,
			SupportsApprovals: true,
			SupportsCancel:    true,
		},
	}
	sessB := sessA
	sessB.ID = "sess_b"
	sessB.Title = "Parallel review"

	if err := st.CreateSession(ctx, sessA); err != nil {
		t.Fatalf("CreateSession A: %v", err)
	}
	if err := st.CreateSession(ctx, sessB); err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}

	// 1. Append EventTurnStarted carrying optimistic client_msg_id; ensure verbatim preservation.
	turnStartPayload := map[string]any{
		"turn_id":       "turn_1",
		"prompt":        "Build SQLite WAL store",
		"client_msg_id": "opt_msg_9912",
	}
	ev1, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventTurnStarted, turnStartPayload)
	if err != nil {
		t.Fatalf("AppendEvent TurnStarted: %v", err)
	}
	if ev1.Seq != 1 || ev1.SessionSeq != 1 {
		t.Fatalf("unexpected seqs on ev1: seq=%d session_seq=%d", ev1.Seq, ev1.SessionSeq)
	}
	var decodedStart map[string]any
	if err := json.Unmarshal(ev1.Payload, &decodedStart); err != nil {
		t.Fatalf("unmarshal ev1 payload: %v", err)
	}
	if decodedStart["client_msg_id"] != "opt_msg_9912" {
		t.Fatalf("client_msg_id was stripped! payload=%s", string(ev1.Payload))
	}

	// 2. Interleave an event on sessB to verify global seq vs per-session session_seq.
	ev2, err := st.AppendEvent(ctx, sessB.ID, "turn_b1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_b1",
		Prompt: "Audit transport",
	})
	if err != nil {
		t.Fatalf("AppendEvent sessB: %v", err)
	}
	if ev2.Seq != 2 || ev2.SessionSeq != 1 {
		t.Fatalf("expected global seq=2 and sessB session_seq=1, got seq=%d session_seq=%d", ev2.Seq, ev2.SessionSeq)
	}

	// 3. Tool started + Diff updated + Approval requested on sessA.
	if _, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc_1",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
	}); err != nil {
		t.Fatalf("AppendEvent ToolCallStarted: %v", err)
	}

	if _, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     wt.ID,
		TotalAdditions: 142,
		TotalDeletions: 19,
	}); err != nil {
		t.Fatalf("AppendEvent DiffUpdated: %v", err)
	}

	approvalReq := protocol.ApprovalRequest{
		ApprovalID: "appr_1",
		SessionID:  sessA.ID,
		TurnID:     "turn_1",
		ToolCallID: "tc_1",
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC(),
	}
	if _, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventApprovalRequested, approvalReq); err != nil {
		t.Fatalf("AppendEvent ApprovalRequested: %v", err)
	}

	digestWaiting, err := st.GetSessionDigest(ctx, sessA.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest waiting: %v", err)
	}
	if digestWaiting.Status != protocol.SessionWaitingApproval ||
		digestWaiting.ActiveTool != "edit_file" ||
		digestWaiting.Additions != 142 ||
		digestWaiting.Deletions != 19 ||
		digestWaiting.PendingApproval == nil ||
		digestWaiting.PendingApproval.ApprovalID != "appr_1" {
		t.Fatalf("unexpected waiting digest: %+v", digestWaiting)
	}

	gotSessA, err := st.GetSession(ctx, sessA.ID)
	if err != nil {
		t.Fatalf("GetSession A: %v", err)
	}
	if gotSessA.UnreadApprovals != 1 {
		t.Fatalf("expected UnreadApprovals=1, got %d", gotSessA.UnreadApprovals)
	}

	// 4. Approval resolved -> MessageCompleted -> TurnCompleted.
	if _, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "appr_1",
		SessionID:  sessA.ID,
		Decision:   protocol.DecisionApproveOnce,
		ResolvedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("AppendEvent ApprovalResolved: %v", err)
	}

	if _, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg_1",
		Role:      protocol.RoleAssistant,
		Content:   "SQLite WAL store and monotonic replay cursor verified.",
	}); err != nil {
		t.Fatalf("AppendEvent MessageCompleted: %v", err)
	}

	lastEnv, err := st.AppendEvent(ctx, sessA.ID, "turn_1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn_1",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent TurnCompleted: %v", err)
	}

	digestDone, err := st.GetSessionDigest(ctx, sessA.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest done: %v", err)
	}
	if digestDone.Status != protocol.SessionIdle ||
		digestDone.ActiveTool != "" ||
		digestDone.PendingApproval != nil ||
		digestDone.Summary != "SQLite WAL store and monotonic replay cursor verified." ||
		digestDone.LastSeq != lastEnv.Seq {
		t.Fatalf("unexpected final digest: %+v", digestDone)
	}

	// 5. Verify after_seq pagination across global event log (8 total events).
	if st.CurrentSeq() != 8 {
		t.Fatalf("CurrentSeq = %d, want 8", st.CurrentSeq())
	}

	page1, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		AfterSeq: 0,
		Limit:    3,
	})
	if err != nil {
		t.Fatalf("ReplayEvents page1: %v", err)
	}
	if len(page1.Events) != 3 || !page1.HasMore || page1.CurrentSeq != 8 {
		t.Fatalf("unexpected page1: len=%d hasMore=%v currentSeq=%d", len(page1.Events), page1.HasMore, page1.CurrentSeq)
	}
	// Verify client_msg_id survived roundtrip through SQLite readDB!
	var replayedStart map[string]any
	if err := json.Unmarshal(page1.Events[0].Payload, &replayedStart); err != nil {
		t.Fatalf("unmarshal replayed payload: %v", err)
	}
	if replayedStart["client_msg_id"] != "opt_msg_9912" {
		t.Fatalf("replayed payload lost client_msg_id: %s", string(page1.Events[0].Payload))
	}

	page2, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		AfterSeq: page1.Events[len(page1.Events)-1].Seq,
		Limit:    10,
	})
	if err != nil {
		t.Fatalf("ReplayEvents page2: %v", err)
	}
	if len(page2.Events) != 5 || page2.HasMore || page2.CurrentSeq != 8 {
		t.Fatalf("unexpected page2: len=%d hasMore=%v currentSeq=%d", len(page2.Events), page2.HasMore, page2.CurrentSeq)
	}

	// Re-open store from disk to verify persisted CurrentSeq and idempotent migration.
	if err := st.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen store: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if reopened.CurrentSeq() != 8 {
		t.Fatalf("reopened CurrentSeq = %d, want 8", reopened.CurrentSeq())
	}
}

func TestInMemoryStoreMemoriesAndPairedTokens(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = st.Close() }()

	// Memories upsert & scope filtering.
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: "proj_1",
		Scope:     "project",
		Key:       "build_flags",
		Content:   "CGO_ENABLED=0",
		Tags:      []string{"go", "build"},
	}); err != nil {
		t.Fatalf("UpsertMemory initial: %v", err)
	}
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: "proj_1",
		Scope:     "project",
		Key:       "build_flags",
		Content:   "CGO_ENABLED=0 GOTOOLCHAIN=auto",
		Tags:      []string{"go", "build", "ci"},
	}); err != nil {
		t.Fatalf("UpsertMemory update: %v", err)
	}
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: "proj_1",
		Scope:     "preference",
		Key:       "keymap",
		Content:   "colemak-neui",
	}); err != nil {
		t.Fatalf("UpsertMemory preference: %v", err)
	}

	projMems, err := st.ListMemories(ctx, "proj_1", "project")
	if err != nil {
		t.Fatalf("ListMemories(project): %v", err)
	}
	if len(projMems) != 1 || projMems[0].Content != "CGO_ENABLED=0 GOTOOLCHAIN=auto" || len(projMems[0].Tags) != 3 {
		t.Fatalf("unexpected project memories: %+v", projMems)
	}

	// Paired client token verification & revocation.
	rawToken := "9f8e7d6c5b4a39281706f5e4d3c2b1a09f8e7d6c5b4a39281706f5e4d3c2b1a0"
	sum := sha256.Sum256([]byte(rawToken))
	hashHex := hex.EncodeToString(sum[:])

	if err := st.RecordPairedToken(ctx, "pc_1", "Pixel 9 Pro", "android", hashHex); err != nil {
		t.Fatalf("RecordPairedToken: %v", err)
	}

	ok, err := st.VerifyPairedToken(ctx, rawToken)
	if err != nil || !ok {
		t.Fatalf("VerifyPairedToken valid failed: ok=%v err=%v", ok, err)
	}

	badOK, err := st.VerifyPairedToken(ctx, rawToken+"x")
	if err != nil || badOK {
		t.Fatalf("VerifyPairedToken wrong token expected false, got ok=%v err=%v", badOK, err)
	}

	clients, err := st.ListPairedClients(ctx)
	if err != nil || len(clients) != 1 || clients[0].Revoked {
		t.Fatalf("ListPairedClients before revoke: %+v (err=%v)", clients, err)
	}

	if err := st.RevokePairedClient(ctx, "pc_1"); err != nil {
		t.Fatalf("RevokePairedClient: %v", err)
	}

	revokedOK, err := st.VerifyPairedToken(ctx, rawToken)
	if err != nil || revokedOK {
		t.Fatalf("VerifyPairedToken after revoke expected false, got ok=%v err=%v", revokedOK, err)
	}
}

func TestDeleteSessionRemovesRowEventsAndMemories(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "delete-session.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	proj := protocol.Project{
		ID:       "proj_del",
		HostID:   "local",
		Name:     "skein",
		RootPath: "/workspace/skein",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sess1 := protocol.Session{
		ID:        "sess_del_1",
		ProjectID: proj.ID,
		HostID:    "local",
		Title:     "Doomed Session",
		Harness:   protocol.HarnessCodex,
	}
	sess2 := protocol.Session{
		ID:        "sess_keep_2",
		ProjectID: proj.ID,
		HostID:    "local",
		Title:     "Kept Session",
		Harness:   protocol.HarnessCodex,
	}
	if err := st.CreateSession(ctx, sess1); err != nil {
		t.Fatalf("CreateSession 1: %v", err)
	}
	if err := st.CreateSession(ctx, sess2); err != nil {
		t.Fatalf("CreateSession 2: %v", err)
	}

	if _, err := st.AppendEvent(ctx, sess1.ID, "", protocol.EventSessionCreated, sess1); err != nil {
		t.Fatalf("AppendEvent sess1: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sess2.ID, "", protocol.EventSessionCreated, sess2); err != nil {
		t.Fatalf("AppendEvent sess2: %v", err)
	}

	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: proj.ID,
		Scope:     "project",
		Key:       "proj_note",
		Content:   "keep project memory",
	}); err != nil {
		t.Fatalf("UpsertMemory project: %v", err)
	}
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: proj.ID,
		SessionID: sess1.ID,
		Scope:     "session",
		Key:       "resume_token",
		Content:   "rtok_1",
	}); err != nil {
		t.Fatalf("UpsertMemory sess1: %v", err)
	}
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: proj.ID,
		SessionID: sess2.ID,
		Scope:     "session",
		Key:       "resume_token",
		Content:   "rtok_2",
	}); err != nil {
		t.Fatalf("UpsertMemory sess2: %v", err)
	}

	// Empty sessionID must be rejected so project/preference memories with session_id='' are never wiped.
	if err := st.DeleteSession(ctx, "  "); err == nil {
		t.Fatal("expected error when deleting blank session_id")
	}

	if err := st.DeleteSession(ctx, sess1.ID); err != nil {
		t.Fatalf("DeleteSession(sess1): %v", err)
	}

	_, err = st.GetSession(ctx, sess1.ID)
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrSessionNotFound {
		t.Fatalf("expected ErrSessionNotFound for deleted session, got %v", err)
	}

	ev1, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess1.ID})
	if err != nil {
		t.Fatalf("ReplayEvents sess1: %v", err)
	}
	if len(ev1.Events) != 0 {
		t.Fatalf("expected cascaded deletion of sess1 events, got %d", len(ev1.Events))
	}

	// Idempotent re-delete succeeds cleanly.
	if err := st.DeleteSession(ctx, sess1.ID); err != nil {
		t.Fatalf("idempotent DeleteSession(sess1): %v", err)
	}

	// Sibling session, its events, its session memory, and project memory remain intact.
	if _, err := st.GetSession(ctx, sess2.ID); err != nil {
		t.Fatalf("expected sess2 intact, got %v", err)
	}
	ev2, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess2.ID})
	if err != nil || len(ev2.Events) != 1 {
		t.Fatalf("expected 1 event for sess2, got len=%d err=%v", len(ev2.Events), err)
	}
	sessMems, err := st.ListMemories(ctx, proj.ID, "session")
	if err != nil || len(sessMems) != 1 || sessMems[0].SessionID != sess2.ID {
		t.Fatalf("expected only sess2 session memory left, got %+v (err=%v)", sessMems, err)
	}
	projMems, err := st.ListMemories(ctx, proj.ID, "project")
	if err != nil || len(projMems) != 1 {
		t.Fatalf("expected project memory intact, got %+v (err=%v)", projMems, err)
	}
}
