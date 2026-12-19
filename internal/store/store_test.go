package store_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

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

func TestMigrationV2FromV1AndSessionSourceContextPersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade-v1-to-v2.db")

	// Seed a v1-only SQLite database (no source_context_json column yet) with an existing session.
	rawDB, err := sql.Open("sqlite", dbPath+"?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open raw v1 sqlite: %v", err)
	}
	v1Schema := `
CREATE TABLE schema_migrations (
	version       INTEGER PRIMARY KEY,
	applied_at_ms INTEGER NOT NULL
);
CREATE TABLE projects (
	id             TEXT PRIMARY KEY,
	host_id        TEXT NOT NULL,
	name           TEXT NOT NULL,
	root_path      TEXT NOT NULL UNIQUE,
	default_branch TEXT NOT NULL DEFAULT 'main',
	created_at_ms  INTEGER NOT NULL,
	updated_at_ms  INTEGER NOT NULL
);
CREATE TABLE worktrees (
	id            TEXT PRIMARY KEY,
	project_id    TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name          TEXT NOT NULL,
	path          TEXT NOT NULL UNIQUE,
	branch        TEXT NOT NULL,
	base_branch   TEXT NOT NULL DEFAULT '',
	head_commit   TEXT NOT NULL DEFAULT '',
	additions     INTEGER NOT NULL DEFAULT 0,
	deletions     INTEGER NOT NULL DEFAULT 0,
	changed_files INTEGER NOT NULL DEFAULT 0,
	is_main       INTEGER NOT NULL DEFAULT 0,
	dirty         INTEGER NOT NULL DEFAULT 0,
	updated_at_ms INTEGER NOT NULL
);
CREATE TABLE sessions (
	id                    TEXT PRIMARY KEY,
	project_id            TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	worktree_id           TEXT NOT NULL,
	host_id               TEXT NOT NULL,
	parent_session_id     TEXT NOT NULL DEFAULT '',
	title                 TEXT NOT NULL,
	harness               TEXT NOT NULL,
	model                 TEXT NOT NULL DEFAULT '',
	access_mode           TEXT NOT NULL DEFAULT 'ask',
	status                TEXT NOT NULL DEFAULT 'idle',
	capabilities_json     TEXT NOT NULL DEFAULT '{}',
	resume_token          TEXT NOT NULL DEFAULT '',
	last_seq              INTEGER NOT NULL DEFAULT 0,
	session_seq           INTEGER NOT NULL DEFAULT 0,
	unread_approvals      INTEGER NOT NULL DEFAULT 0,
	additions             INTEGER NOT NULL DEFAULT 0,
	deletions             INTEGER NOT NULL DEFAULT 0,
	summary               TEXT NOT NULL DEFAULT '',
	active_tool           TEXT NOT NULL DEFAULT '',
	pending_approval_json TEXT NOT NULL DEFAULT '',
	archived              INTEGER NOT NULL DEFAULT 0,
	created_at_ms         INTEGER NOT NULL,
	updated_at_ms         INTEGER NOT NULL
);
CREATE TABLE session_events (
	seq           INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	session_seq   INTEGER NOT NULL,
	turn_id       TEXT NOT NULL DEFAULT '',
	event_type    TEXT NOT NULL,
	payload_json  TEXT NOT NULL,
	created_at_ms INTEGER NOT NULL,
	UNIQUE(session_id, session_seq)
);
CREATE TABLE session_memories (
	id            TEXT PRIMARY KEY,
	project_id    TEXT NOT NULL,
	session_id    TEXT NOT NULL DEFAULT '',
	scope         TEXT NOT NULL,
	mem_key       TEXT NOT NULL,
	content       TEXT NOT NULL,
	tags_json     TEXT NOT NULL DEFAULT '[]',
	updated_at_ms INTEGER NOT NULL,
	UNIQUE(project_id, session_id, scope, mem_key)
);
CREATE TABLE paired_clients (
	id               TEXT PRIMARY KEY,
	client_name      TEXT NOT NULL,
	client_platform  TEXT NOT NULL,
	token_sha256_hex TEXT NOT NULL UNIQUE,
	issued_at_ms     INTEGER NOT NULL,
	last_seen_at_ms  INTEGER NOT NULL,
	revoked          INTEGER NOT NULL DEFAULT 0
);
INSERT INTO schema_migrations (version, applied_at_ms) VALUES (1, 1700000000000);
INSERT INTO projects (id, host_id, name, root_path, default_branch, created_at_ms, updated_at_ms)
VALUES ('proj_mig', 'local', 'skein', '/repo/skein', 'main', 1700000000000, 1700000000000);
INSERT INTO worktrees (id, project_id, name, path, branch, head_commit, is_main, updated_at_ms)
VALUES ('wt_mig', 'proj_mig', 'main', '/repo/skein', 'main', 'aaa1111', 1, 1700000000000);
INSERT INTO sessions (id, project_id, worktree_id, host_id, title, harness, created_at_ms, updated_at_ms)
VALUES ('sess_legacy', 'proj_mig', 'wt_mig', 'local', 'Legacy V1 Session', 'codex', 1700000000000, 1700000000000);
`
	if _, err := rawDB.ExecContext(ctx, v1Schema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed v1 schema: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw v1 db: %v", err)
	}

	// Open with Store -> automatically applies idempotent v2 migration.
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open v1->v2 migration failed: %v", err)
	}

	legacy, err := st.GetSession(ctx, "sess_legacy")
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession legacy: %v", err)
	}
	if legacy.SourceContext != nil {
		_ = st.Close()
		t.Fatalf("expected nil SourceContext for pre-v2 session, got %+v", legacy.SourceContext)
	}

	capturedAt := time.Now().UTC().Truncate(time.Millisecond)
	sessWithCtx := protocol.Session{
		ID:         "sess_v2",
		ProjectID:  "proj_mig",
		WorktreeID: "wt_mig",
		HostID:     "local",
		Title:      "Captured Context Session",
		Harness:    protocol.HarnessOpenCode,
		AccessMode: protocol.AccessAsk,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "/repo/skein",
			WorktreePath: "/repo/skein",
			Branch:       "feat/original-branch",
			HeadSHA:      "1111aaaa",
			CapturedAt:   capturedAt,
		},
	}
	if err := st.CreateSession(ctx, sessWithCtx); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession v2: %v", err)
	}

	// Simulate live checkout switching branches on the shared worktree row.
	if err := st.UpsertWorktree(ctx, protocol.WorktreeInfo{
		ID:         "wt_mig",
		ProjectID:  "proj_mig",
		Name:       "main",
		Path:       "/repo/skein",
		Branch:     "feat/switched-live",
		HeadCommit: "9999ffff",
		IsMain:     true,
	}); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertWorktree switched branch: %v", err)
	}

	// Verify GetSession and ListSessions preserve the captured historical branch decoupled from live checkout.
	got, err := st.GetSession(ctx, "sess_v2")
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession v2: %v", err)
	}
	if got.SourceContext == nil ||
		got.SourceContext.RepoRoot != "/repo/skein" ||
		got.SourceContext.WorktreePath != "/repo/skein" ||
		got.SourceContext.Branch != "feat/original-branch" ||
		got.SourceContext.HeadSHA != "1111aaaa" ||
		!got.SourceContext.CapturedAt.Equal(capturedAt) {
		_ = st.Close()
		t.Fatalf("GetSession SourceContext mismatch: %+v", got.SourceContext)
	}

	listed, err := st.ListSessions(ctx, "proj_mig", false)
	if err != nil {
		_ = st.Close()
		t.Fatalf("ListSessions: %v", err)
	}
	foundV2 := false
	for _, s := range listed {
		if s.ID == "sess_v2" {
			foundV2 = true
			if s.SourceContext == nil || s.SourceContext.Branch != "feat/original-branch" {
				_ = st.Close()
				t.Fatalf("ListSessions SourceContext mismatch: %+v", s.SourceContext)
			}
		}
	}
	if !foundV2 {
		_ = st.Close()
		t.Fatalf("expected sess_v2 in ListSessions")
	}

	// UpdateSession persists updated SourceContext.
	got.Title = "Renamed V2 Session"
	got.SourceContext.HeadSHA = "2222bbbb"
	if err := st.UpdateSession(ctx, got); err != nil {
		_ = st.Close()
		t.Fatalf("UpdateSession: %v", err)
	}
	gotAfterUpdate, err := st.GetSession(ctx, "sess_v2")
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession after UpdateSession: %v", err)
	}
	if gotAfterUpdate.SourceContext == nil || gotAfterUpdate.SourceContext.HeadSHA != "2222bbbb" {
		_ = st.Close()
		t.Fatalf("UpdateSession did not persist SourceContext: %+v", gotAfterUpdate.SourceContext)
	}

	// Re-open to verify migration v3 is idempotent on already-migrated database.
	if err := st.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-open migrated v3 store failed: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	gotReopened, err := reopened.GetSession(ctx, "sess_v2")
	if err != nil || gotReopened.SourceContext == nil || gotReopened.SourceContext.Branch != "feat/original-branch" {
		t.Fatalf("reopened GetSession mismatch: sess=%+v err=%v", gotReopened, err)
	}

	// Verify schema_migrations recorded versions [1..11].
	versions := readAppliedSchemaVersions(t, ctx, dbPath)
	if len(versions) != 15 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 || versions[5] != 6 || versions[6] != 7 || versions[7] != 8 || versions[8] != 9 || versions[9] != 10 || versions[10] != 11 || versions[11] != 12 || versions[12] != 13 || versions[13] != 14 || versions[14] != 15 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15]", versions)
	}
}

func readAppliedSchemaVersions(t *testing.T, ctx context.Context, dbPath string) []int {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite to inspect schema_migrations: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version ASC")
	if err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scan schema_migrations version: %v", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate schema_migrations: %v", err)
	}
	return out
}

func TestStoreMigrateAfterForkV2LineageIndex(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "fork-v2-first.db")

	// Simulate an existing DB where feat/native-fork-session merged first and already applied
	// version 1 (001_init.sql) and version 2 (002_lineage_index.sql), WITHOUT source_context_json.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw fork-v2 db: %v", err)
	}
	forkV2Schema := `
CREATE TABLE schema_migrations (
	version       INTEGER PRIMARY KEY,
	applied_at_ms INTEGER NOT NULL
);
CREATE TABLE projects (
	id             TEXT PRIMARY KEY,
	host_id        TEXT NOT NULL,
	name           TEXT NOT NULL,
	root_path      TEXT NOT NULL UNIQUE,
	default_branch TEXT NOT NULL DEFAULT 'main',
	created_at_ms  INTEGER NOT NULL,
	updated_at_ms  INTEGER NOT NULL
);
CREATE TABLE worktrees (
	id            TEXT PRIMARY KEY,
	project_id    TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name          TEXT NOT NULL,
	path          TEXT NOT NULL UNIQUE,
	branch        TEXT NOT NULL,
	base_branch   TEXT NOT NULL DEFAULT '',
	head_commit   TEXT NOT NULL DEFAULT '',
	additions     INTEGER NOT NULL DEFAULT 0,
	deletions     INTEGER NOT NULL DEFAULT 0,
	changed_files INTEGER NOT NULL DEFAULT 0,
	is_main       INTEGER NOT NULL DEFAULT 0,
	dirty         INTEGER NOT NULL DEFAULT 0,
	updated_at_ms INTEGER NOT NULL
);
CREATE TABLE sessions (
	id                    TEXT PRIMARY KEY,
	project_id            TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	worktree_id           TEXT NOT NULL,
	host_id               TEXT NOT NULL,
	parent_session_id     TEXT NOT NULL DEFAULT '',
	title                 TEXT NOT NULL,
	harness               TEXT NOT NULL,
	model                 TEXT NOT NULL DEFAULT '',
	access_mode           TEXT NOT NULL DEFAULT 'ask',
	status                TEXT NOT NULL DEFAULT 'idle',
	capabilities_json     TEXT NOT NULL DEFAULT '{}',
	resume_token          TEXT NOT NULL DEFAULT '',
	last_seq              INTEGER NOT NULL DEFAULT 0,
	session_seq           INTEGER NOT NULL DEFAULT 0,
	unread_approvals      INTEGER NOT NULL DEFAULT 0,
	additions             INTEGER NOT NULL DEFAULT 0,
	deletions             INTEGER NOT NULL DEFAULT 0,
	summary               TEXT NOT NULL DEFAULT '',
	active_tool           TEXT NOT NULL DEFAULT '',
	pending_approval_json TEXT NOT NULL DEFAULT '',
	archived              INTEGER NOT NULL DEFAULT 0,
	created_at_ms         INTEGER NOT NULL,
	updated_at_ms         INTEGER NOT NULL
);
CREATE INDEX idx_sessions_parent_lineage ON sessions(parent_session_id);
CREATE TABLE session_events (
	seq           INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	session_seq   INTEGER NOT NULL,
	turn_id       TEXT NOT NULL DEFAULT '',
	event_type    TEXT NOT NULL,
	payload_json  TEXT NOT NULL,
	created_at_ms INTEGER NOT NULL,
	UNIQUE(session_id, session_seq)
);
CREATE TABLE session_memories (
	id            TEXT PRIMARY KEY,
	project_id    TEXT NOT NULL,
	session_id    TEXT NOT NULL DEFAULT '',
	scope         TEXT NOT NULL,
	mem_key       TEXT NOT NULL,
	content       TEXT NOT NULL,
	tags_json     TEXT NOT NULL DEFAULT '[]',
	updated_at_ms INTEGER NOT NULL,
	UNIQUE(project_id, session_id, scope, mem_key)
);
CREATE TABLE paired_clients (
	id               TEXT PRIMARY KEY,
	client_name      TEXT NOT NULL,
	client_platform  TEXT NOT NULL,
	token_sha256_hex TEXT NOT NULL UNIQUE,
	issued_at_ms     INTEGER NOT NULL,
	last_seen_at_ms  INTEGER NOT NULL,
	revoked          INTEGER NOT NULL DEFAULT 0
);
INSERT INTO schema_migrations (version, applied_at_ms) VALUES (1, 1700000000000);
INSERT INTO schema_migrations (version, applied_at_ms) VALUES (2, 1700000001000);
INSERT INTO projects (id, host_id, name, root_path, default_branch, created_at_ms, updated_at_ms)
VALUES ('proj_fork', 'local', 'skein', '/repo/skein', 'main', 1700000000000, 1700000000000);
INSERT INTO worktrees (id, project_id, name, path, branch, head_commit, is_main, updated_at_ms)
VALUES ('wt_fork', 'proj_fork', 'main', '/repo/skein', 'main', 'aaa1111', 1, 1700000000000);
INSERT INTO sessions (id, project_id, worktree_id, host_id, parent_session_id, title, harness, created_at_ms, updated_at_ms)
VALUES ('sess_forked', 'proj_fork', 'wt_fork', 'local', 'sess_root', 'Existing Forked Session', 'codex', 1700000000000, 1700000000000);
`
	if _, err := rawDB.ExecContext(ctx, forkV2Schema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed fork-v2 schema: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw fork-v2 db: %v", err)
	}

	// Opening the DB MUST still apply 003_source_context.sql even though version 2 is already recorded.
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open on fork-v2 db failed: %v", err)
	}

	existing, err := st.GetSession(ctx, "sess_forked")
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession existing forked session: %v", err)
	}
	if existing.Title != "Existing Forked Session" || existing.SourceContext != nil {
		_ = st.Close()
		t.Fatalf("unexpected existing session after v3 migration: %+v", existing)
	}

	capturedAt := time.Now().UTC().Truncate(time.Millisecond)
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess_after_v3",
		ProjectID:  "proj_fork",
		WorktreeID: "wt_fork",
		HostID:     "local",
		Title:      "Post V3 Session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "/repo/skein",
			WorktreePath: "/repo/skein",
			Branch:       "feat/post-fork-merge",
			HeadSHA:      "3333cccc",
			CapturedAt:   capturedAt,
		},
	}); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession after v3 migration failed: %v", err)
	}
	got, err := st.GetSession(ctx, "sess_after_v3")
	if err != nil || got.SourceContext == nil || got.SourceContext.Branch != "feat/post-fork-merge" {
		_ = st.Close()
		t.Fatalf("GetSession after v3 migration mismatch: sess=%+v err=%v", got, err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}

	versions := readAppliedSchemaVersions(t, ctx, dbPath)
	if len(versions) != 15 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 || versions[5] != 6 || versions[6] != 7 || versions[7] != 8 || versions[8] != 9 || versions[9] != 10 || versions[10] != 11 || versions[11] != 12 || versions[12] != 13 || versions[13] != 14 || versions[14] != 15 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15]", versions)
	}
}

func TestStoreMigrateIdempotentWhenColumnAlreadyPresent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "already-has-column.db")

	// Simulate an existing dev DB that already had source_context_json added under version 2
	// before the migration was renumbered to 003_source_context.sql.
	stInit, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial store.Open: %v", err)
	}
	if err := stInit.Close(); err != nil {
		t.Fatalf("close initial store: %v", err)
	}

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, "DELETE FROM schema_migrations WHERE version = 3; INSERT OR IGNORE INTO schema_migrations (version, applied_at_ms) VALUES (2, 1700000001000);"); err != nil {
		_ = rawDB.Close()
		t.Fatalf("rewrite schema_migrations: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open when source_context_json already exists failed: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened store: %v", err)
	}

	versions := readAppliedSchemaVersions(t, ctx, dbPath)
	if len(versions) != 15 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 || versions[5] != 6 || versions[6] != 7 || versions[7] != 8 || versions[8] != 9 || versions[9] != 10 || versions[10] != 11 || versions[11] != 12 || versions[12] != 13 || versions[13] != 14 || versions[14] != 15 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15]", versions)
	}
}

func TestStoreReasoningEffortPersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "reasoning-effort.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	proj := protocol.Project{
		ID:            "proj_eff",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject: %v", err)
	}

	parent := protocol.Session{
		ID:              "sess_eff_parent",
		ProjectID:       proj.ID,
		WorktreeID:      "wt_1",
		HostID:          "local",
		Title:           "Parent Effort",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "high",
		AccessMode:      protocol.AccessAsk,
	}
	second := protocol.Session{
		ID:              "sess_eff_second",
		ProjectID:       proj.ID,
		WorktreeID:      "wt_1",
		HostID:          "local",
		Title:           "Second Effort",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "xhigh",
		AccessMode:      protocol.AccessAsk,
	}
	if err := st.CreateSession(ctx, parent); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession parent: %v", err)
	}
	if err := st.CreateSession(ctx, second); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession second: %v", err)
	}

	got, err := st.GetSession(ctx, parent.ID)
	if err != nil || got.ReasoningEffort != "high" {
		_ = st.Close()
		t.Fatalf("GetSession parent effort = %q (err=%v), want high", got.ReasoningEffort, err)
	}

	got.ReasoningEffort = "medium"
	if err := st.UpdateSession(ctx, got); err != nil {
		_ = st.Close()
		t.Fatalf("UpdateSession effort: %v", err)
	}

	listed, err := st.ListSessions(ctx, proj.ID, false)
	if err != nil || len(listed) != 2 {
		_ = st.Close()
		t.Fatalf("ListSessions: len=%d err=%v", len(listed), err)
	}
	efforts := map[string]string{}
	for _, s := range listed {
		efforts[s.ID] = s.ReasoningEffort
	}
	if efforts[parent.ID] != "medium" || efforts[second.ID] != "xhigh" {
		_ = st.Close()
		t.Fatalf("ListSessions reasoning_effort mismatch: %+v", efforts)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	gotReopened, err := reopened.GetSession(ctx, parent.ID)
	if err != nil || gotReopened.ReasoningEffort != "medium" {
		t.Fatalf("reopened GetSession effort = %q (err=%v), want medium", gotReopened.ReasoningEffort, err)
	}
}

func TestStoreMemoryHelpers(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	proj := protocol.Project{ID: "proj_mem", HostID: "h1", Name: "mem", RootPath: "/tmp/mem", CreatedAt: now, UpdatedAt: now}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sess := protocol.Session{ID: "sess_mem", ProjectID: proj.ID, WorktreeID: "wt_1", HostID: "h1", Title: "Memory Session", Harness: protocol.HarnessOMP, AccessMode: protocol.AccessAsk, Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// GetMemory & DeleteMemory
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: proj.ID,
		SessionID: sess.ID,
		Scope:     "session",
		Key:       "handoff_cursor",
		Content:   "42",
	}); err != nil {
		t.Fatalf("UpsertMemory: %v", err)
	}
	got, ok, err := st.GetMemory(ctx, proj.ID, sess.ID, "session", "handoff_cursor")
	if err != nil || !ok || got.Content != "42" {
		t.Fatalf("GetMemory got (%+v, %v, %v)", got, ok, err)
	}
	if err := st.DeleteMemory(ctx, proj.ID, sess.ID, "session", "handoff_cursor"); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	if _, ok, err := st.GetMemory(ctx, proj.ID, sess.ID, "session", "handoff_cursor"); err != nil || ok {
		t.Fatalf("expected memory deleted, got ok=%v err=%v", ok, err)
	}
}

func TestUpdateSessionPrefsAndPreservingEventKeepUpdatedAtAndOrder(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "prefs-order.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	tOlder := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	tNewer := tOlder.Add(10 * time.Minute)

	proj := protocol.Project{
		ID:            "proj_prefs",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
		CreatedAt:     tOlder,
		UpdatedAt:     tNewer,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sessOld := protocol.Session{
		ID:         "sess_old",
		ProjectID:  proj.ID,
		HostID:     "local",
		Title:      "Older Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  tOlder,
		UpdatedAt:  tOlder,
	}
	sessNew := protocol.Session{
		ID:         "sess_new",
		ProjectID:  proj.ID,
		HostID:     "local",
		Title:      "Newer Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  tNewer,
		UpdatedAt:  tNewer,
	}
	if err := st.CreateSession(ctx, sessOld); err != nil {
		t.Fatalf("CreateSession old: %v", err)
	}
	if err := st.CreateSession(ctx, sessNew); err != nil {
		t.Fatalf("CreateSession new: %v", err)
	}

	tVal := true
	updated, err := st.UpdateSessionPrefs(ctx, sessOld.ID, &tVal, &tVal, nil)
	if err != nil {
		t.Fatalf("UpdateSessionPrefs: %v", err)
	}
	if !updated.UpdatedAt.Equal(tOlder) {
		t.Fatalf("UpdateSessionPrefs bumped UpdatedAt: got %v, want %v", updated.UpdatedAt, tOlder)
	}
	env, err := st.AppendEventPreservingUpdatedAt(ctx, sessOld.ID, "", protocol.EventSessionUpdated, updated)
	if err != nil {
		t.Fatalf("AppendEventPreservingUpdatedAt: %v", err)
	}
	if env.Seq == 0 {
		t.Fatal("expected monotonic seq allocated for EventSessionUpdated")
	}

	assertOrder := func(label string, s *store.Store) {
		t.Helper()
		list, err := s.ListSessions(ctx, proj.ID, false)
		if err != nil {
			t.Fatalf("%s: ListSessions: %v", label, err)
		}
		if len(list) != 2 {
			t.Fatalf("%s: expected 2 sessions, got %d", label, len(list))
		}
		if list[0].ID != sessNew.ID || list[1].ID != sessOld.ID {
			t.Fatalf("%s: order mutated after prefs update: got [%s, %s], want [%s, %s]",
				label, list[0].ID, list[1].ID, sessNew.ID, sessOld.ID)
		}
		if !list[1].UpdatedAt.Equal(tOlder) {
			t.Fatalf("%s: sess_old UpdatedAt = %v, want %v", label, list[1].UpdatedAt, tOlder)
		}
		if !list[1].Unread || !list[1].Muted {
			t.Fatalf("%s: expected sess_old unread=true muted=true, got %+v", label, list[1])
		}
	}

	assertOrder("before reopen", st)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	assertOrder("after reopen", reopened)

	// Confirm regular activity events still advance updated_at_ms normally.
	if _, err := reopened.AppendEvent(ctx, sessOld.ID, "turn-active", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-active",
		Prompt: "Resume work",
	}); err != nil {
		t.Fatalf("AppendEvent EventTurnStarted: %v", err)
	}
	afterTurn, err := reopened.GetSession(ctx, sessOld.ID)
	if err != nil {
		t.Fatalf("GetSession after turn: %v", err)
	}
	if !afterTurn.UpdatedAt.After(tNewer) {
		t.Fatalf("expected EventTurnStarted to advance UpdatedAt past %v, got %v", tNewer, afterTurn.UpdatedAt)
	}
}

func TestSessionPinPersistenceAndArchiveClear(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pin-prefs.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	tOld := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	tNew := tOld.Add(15 * time.Minute)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID: "proj_pin", HostID: "local", Name: "skein", RootPath: "/workspace/skein", DefaultBranch: "main",
		CreatedAt: tOld, UpdatedAt: tNew,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	for _, s := range []protocol.Session{
		{ID: "sess_old", ProjectID: "proj_pin", HostID: "local", Title: "Old", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto, Status: protocol.SessionIdle, CreatedAt: tOld, UpdatedAt: tOld},
		{ID: "sess_new", ProjectID: "proj_pin", HostID: "local", Title: "New", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto, Status: protocol.SessionIdle, CreatedAt: tNew, UpdatedAt: tNew},
	} {
		if err := st.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession %s: %v", s.ID, err)
		}
	}

	pinTrue := true
	pinned, err := st.UpdateSessionPrefs(ctx, "sess_old", nil, nil, &pinTrue)
	if err != nil {
		t.Fatalf("UpdateSessionPrefs(pinned=true): %v", err)
	}
	if !pinned.Pinned || !pinned.UpdatedAt.Equal(tOld) {
		t.Fatalf("expected pinned=true with UpdatedAt=%v, got pinned=%v updated=%v", tOld, pinned.Pinned, pinned.UpdatedAt)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	list, err := reopened.ListSessions(ctx, "proj_pin", false)
	if err != nil || len(list) != 2 || list[0].ID != "sess_old" || !list[0].Pinned {
		t.Fatalf("expected pinned sess_old first after reopen, got %+v err=%v", list, err)
	}
	if !list[0].UpdatedAt.Equal(tOld) {
		t.Fatalf("expected sess_old UpdatedAt preserved as %v, got %v", tOld, list[0].UpdatedAt)
	}

	// Unpin restores chronological UpdatedAt order.
	pinFalse := false
	unpinned, err := reopened.UpdateSessionPrefs(ctx, "sess_old", nil, nil, &pinFalse)
	if err != nil || unpinned.Pinned || !unpinned.UpdatedAt.Equal(tOld) {
		t.Fatalf("UpdateSessionPrefs(pinned=false): pinned=%v updated=%v err=%v", unpinned.Pinned, unpinned.UpdatedAt, err)
	}
	list, err = reopened.ListSessions(ctx, "proj_pin", false)
	if err != nil || len(list) != 2 || list[0].ID != "sess_new" {
		t.Fatalf("expected sess_new first after unpin, got %+v err=%v", list, err)
	}

	// Archiving clears pinned.
	if _, err := reopened.UpdateSessionPrefs(ctx, "sess_old", nil, nil, &pinTrue); err != nil {
		t.Fatalf("re-pin before archive: %v", err)
	}
	if err := reopened.ArchiveSession(ctx, "sess_old", true); err != nil {
		t.Fatalf("ArchiveSession(true): %v", err)
	}
	got, err := reopened.GetSession(ctx, "sess_old")
	if err != nil || !got.Archived || got.Pinned {
		t.Fatalf("expected archived=true pinned=false, got archived=%v pinned=%v err=%v", got.Archived, got.Pinned, err)
	}
}

func TestApprovalResolvedDoesNotReviveStoppedOrCancelledSession(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:        "proj_appr",
		HostID:    "local",
		Name:      "skein",
		RootPath:  "/workspace/skein",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	createSess := func(id string, status protocol.SessionStatus) protocol.Session {
		t.Helper()
		sess := protocol.Session{
			ID:         id,
			ProjectID:  "proj_appr",
			HostID:     "local",
			Title:      id,
			Harness:    protocol.HarnessCodex,
			AccessMode: protocol.AccessAsk,
			Status:     status,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if err := st.CreateSession(ctx, sess); err != nil {
			t.Fatalf("CreateSession(%s): %v", id, err)
		}
		return sess
	}

	// 1. Stopped session must NEVER flip back to running on late EventApprovalResolved.
	stoppedSess := createSess("sess_stopped", protocol.SessionWaitingApproval)
	if _, err := st.AppendEvent(ctx, stoppedSess.ID, "t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr_stop_1",
		SessionID:  stoppedSess.ID,
		TurnID:     "t1",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf /tmp/demo",
	}); err != nil {
		t.Fatalf("AppendEvent requested: %v", err)
	}
	stoppedSess.Status = protocol.SessionStopped
	stoppedSess.UnreadApprovals = 0
	if err := st.UpdateSession(ctx, stoppedSess); err != nil {
		t.Fatalf("UpdateSession stopped: %v", err)
	}
	if _, err := st.AppendEvent(ctx, stoppedSess.ID, "t1", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "apr_stop_1",
		SessionID:  stoppedSess.ID,
		Decision:   protocol.DecisionDeny,
		Note:       "cancelled",
		ResolvedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("AppendEvent late cancelled resolved: %v", err)
	}
	gotStopped, err := st.GetSession(ctx, stoppedSess.ID)
	if err != nil {
		t.Fatalf("GetSession stopped: %v", err)
	}
	if gotStopped.Status != protocol.SessionStopped {
		t.Fatalf("expected stopped session to remain stopped after late EventApprovalResolved, got %q", gotStopped.Status)
	}

	// 2. Normal user approval & normal user deny still restore waiting_approval -> running.
	for _, tc := range []struct {
		id       string
		decision protocol.ApprovalDecision
		note     string
	}{
		{id: "sess_user_approve", decision: protocol.DecisionApproveOnce, note: ""},
		{id: "sess_user_deny", decision: protocol.DecisionDeny, note: "user declined"},
	} {
		s := createSess(tc.id, protocol.SessionRunning)
		if _, err := st.AppendEvent(ctx, s.ID, "t2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
			ApprovalID: "apr_" + tc.id,
			SessionID:  s.ID,
			TurnID:     "t2",
			Kind:       protocol.ApprovalCommand,
			Command:    "go test ./...",
		}); err != nil {
			t.Fatalf("%s: AppendEvent requested: %v", tc.id, err)
		}
		if _, err := st.AppendEvent(ctx, s.ID, "t2", protocol.EventApprovalResolved, protocol.ApprovalResolution{
			ApprovalID: "apr_" + tc.id,
			SessionID:  s.ID,
			Decision:   tc.decision,
			Note:       tc.note,
			ResolvedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("%s: AppendEvent resolved: %v", tc.id, err)
		}
		got, err := st.GetSession(ctx, s.ID)
		if err != nil {
			t.Fatalf("%s: GetSession: %v", tc.id, err)
		}
		if got.Status != protocol.SessionRunning {
			t.Fatalf("%s: expected status=running after normal %q resolution, got %q", tc.id, tc.decision, got.Status)
		}
	}
}

func TestReplayEventsByteBudgetPagination(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.UpsertProject(ctx, protocol.Project{
		ID:       "proj_budget",
		HostID:   "local",
		Name:     "skein",
		RootPath: "/workspace/skein",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sessA := protocol.Session{
		ID:         "sess_budget_a",
		ProjectID:  "proj_budget",
		HostID:     "local",
		Title:      "Budget A",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	}
	sessB := sessA
	sessB.ID = "sess_budget_b"
	sessB.Title = "Budget B"
	if err := st.CreateSession(ctx, sessA); err != nil {
		t.Fatalf("CreateSession A: %v", err)
	}
	if err := st.CreateSession(ctx, sessB); err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}

	// Append 5 medium events (~450B JSON each -> ~700B with 256B overhead),
	// 1 oversized event (~2500B JSON, exceeding the 1600B test budget on its own),
	// 1 event on sessB, and 1 trailing medium event on sessA.
	var allSeqs []uint64
	var sessASeqs []uint64
	appendDelta := func(sessionID, msgID string, size int) uint64 {
		t.Helper()
		env, err := st.AppendEvent(ctx, sessionID, "turn_1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: msgID,
			Role:      protocol.RoleAssistant,
			Delta:     strings.Repeat("a", size),
		})
		if err != nil {
			t.Fatalf("AppendEvent(%s, %s): %v", sessionID, msgID, err)
		}
		allSeqs = append(allSeqs, env.Seq)
		if sessionID == sessA.ID {
			sessASeqs = append(sessASeqs, env.Seq)
		}
		return env.Seq
	}

	for i := 0; i < 5; i++ {
		appendDelta(sessA.ID, "m_med", 400)
	}
	oversizedSeq := appendDelta(sessA.ID, "m_huge", 2500)
	appendDelta(sessB.ID, "m_other_sess", 400)
	appendDelta(sessA.ID, "m_tail", 400)

	// Budget of 1600 bytes fits 2 medium events (~720B each) per page,
	// and forces the oversized event (~2800B) into its own 1-event page.
	st.SetReplayMaxBytesForTest(1600)

	// 1. Global replay across all sessions with large row Limit (so only byte budget paginates).
	var gotAll []uint64
	pages := 0
	oversizedSoloPage := false
	afterSeq := uint64(0)
	for {
		res, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			AfterSeq: afterSeq,
			Limit:    100,
		})
		if err != nil {
			t.Fatalf("ReplayEvents page %d (after=%d): %v", pages+1, afterSeq, err)
		}
		pages++
		if !res.Compacted {
			t.Fatalf("page %d: expected Compacted=true", pages)
		}
		if res.CurrentSeq != st.CurrentSeq() {
			t.Fatalf("page %d: CurrentSeq=%d, want %d", pages, res.CurrentSeq, st.CurrentSeq())
		}
		if len(res.Events) == 0 {
			t.Fatalf("page %d: returned 0 events before HasMore=false", pages)
		}
		if len(res.Events) == 1 && res.Events[0].Seq == oversizedSeq {
			oversizedSoloPage = true
		}
		for _, ev := range res.Events {
			if ev.Seq <= afterSeq {
				t.Fatalf("non-monotonic seq %d after cursor %d", ev.Seq, afterSeq)
			}
			gotAll = append(gotAll, ev.Seq)
			afterSeq = ev.Seq
		}
		if !res.HasMore {
			break
		}
		if pages > 20 {
			t.Fatalf("pagination did not converge after %d pages (possible infinite loop)", pages)
		}
	}

	if pages < 4 {
		t.Fatalf("expected byte budget to split into >=4 pages, got %d", pages)
	}
	if !oversizedSoloPage {
		t.Fatalf("expected oversized event seq=%d to be delivered as a 1-event page", oversizedSeq)
	}
	if len(gotAll) != len(allSeqs) {
		t.Fatalf("replayed %d events, want %d (got=%v want=%v)", len(gotAll), len(allSeqs), gotAll, allSeqs)
	}
	for i := range allSeqs {
		if gotAll[i] != allSeqs[i] {
			t.Fatalf("replayed seq[%d]=%d, want %d (got=%v want=%v)", i, gotAll[i], allSeqs[i], gotAll, allSeqs)
		}
	}

	// 2. SessionID-filtered replay with the same byte budget.
	var gotSessA []uint64
	afterSeq = 0
	sessPages := 0
	for {
		res, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID: sessA.ID,
			AfterSeq:  afterSeq,
			Limit:     100,
		})
		if err != nil {
			t.Fatalf("ReplayEvents(sessA) page %d: %v", sessPages+1, err)
		}
		sessPages++
		for _, ev := range res.Events {
			if ev.SessionID != sessA.ID {
				t.Fatalf("SessionID filter leaked event for %q", ev.SessionID)
			}
			gotSessA = append(gotSessA, ev.Seq)
			afterSeq = ev.Seq
		}
		if !res.HasMore {
			break
		}
		if sessPages > 20 {
			t.Fatalf("sessA pagination did not converge after %d pages", sessPages)
		}
	}
	if sessPages < 4 {
		t.Fatalf("expected sessA byte-budget replay to span >=4 pages, got %d", sessPages)
	}
	if len(gotSessA) != len(sessASeqs) {
		t.Fatalf("replayed %d sessA events, want %d (got=%v want=%v)", len(gotSessA), len(sessASeqs), gotSessA, sessASeqs)
	}
	for i := range sessASeqs {
		if gotSessA[i] != sessASeqs[i] {
			t.Fatalf("sessA seq[%d]=%d, want %d", i, gotSessA[i], sessASeqs[i])
		}
	}
}

func TestSnapshotEventCompactionOnAppendAndReopen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "snapshot-compaction.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	if err := st.UpsertProject(ctx, protocol.Project{
		ID:       "proj_snap",
		HostID:   "local",
		Name:     "skein",
		RootPath: "/workspace/skein",
	}); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject: %v", err)
	}

	sessA := protocol.Session{
		ID:         "sess_snap_a",
		ProjectID:  "proj_snap",
		HostID:     "local",
		Title:      "Snapshot A",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	}
	sessB := sessA
	sessB.ID = "sess_snap_b"
	sessB.Title = "Snapshot B"
	if err := st.CreateSession(ctx, sessA); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession A: %v", err)
	}
	if err := st.CreateSession(ctx, sessB); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession B: %v", err)
	}

	// Non-snapshot events must all be retained.
	msg1, err := st.AppendEvent(ctx, sessA.ID, "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Delta: "hello ",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent msg1: %v", err)
	}
	tool1, err := st.AppendEvent(ctx, sessA.ID, "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc1", Name: "read_file", Kind: "read", Status: "running",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent tool1: %v", err)
	}

	// Multiple snapshots on sessA -> only latest per event_type should survive.
	if _, err := st.AppendEvent(ctx, sessA.ID, "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID: "wt1", TotalAdditions: 10, TotalDeletions: 2, Patch: "old diff 1",
	}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent diff1: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sessA.ID, "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID: "wt1", TotalAdditions: 25, TotalDeletions: 5, Patch: "old diff 2",
	}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent diff2: %v", err)
	}
	diffLatestA, err := st.AppendEvent(ctx, sessA.ID, "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID: "wt1", TotalAdditions: 42, TotalDeletions: 7, Patch: "latest diff A",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent diffLatestA: %v", err)
	}

	if _, err := st.AppendEvent(ctx, sessA.ID, "", protocol.EventPeerPresenceUpdated, map[string]any{"v": 1}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent presence1: %v", err)
	}
	presenceLatestA, err := st.AppendEvent(ctx, sessA.ID, "", protocol.EventPeerPresenceUpdated, map[string]any{"v": 2})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent presenceLatestA: %v", err)
	}

	if _, err := st.AppendEvent(ctx, sessA.ID, "", protocol.EventPeerOverlapUpdated, map[string]any{"overlaps": 1}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent overlap1: %v", err)
	}
	overlapLatestA, err := st.AppendEvent(ctx, sessA.ID, "", protocol.EventPeerOverlapUpdated, map[string]any{"overlaps": 0})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent overlapLatestA: %v", err)
	}

	// Sibling session's snapshot must remain independent.
	diffLatestB, err := st.AppendEvent(ctx, sessB.ID, "tb1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID: "wt2", TotalAdditions: 9, TotalDeletions: 1, Patch: "latest diff B",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent diffLatestB: %v", err)
	}

	msg2, err := st.AppendEvent(ctx, sessA.ID, "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Delta: "world",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent msg2: %v", err)
	}

	res, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{AfterSeq: 0, Limit: 100})
	if err != nil {
		_ = st.Close()
		t.Fatalf("ReplayEvents after append compaction: %v", err)
	}

	wantSeqs := []uint64{
		msg1.Seq,
		tool1.Seq,
		diffLatestA.Seq,
		presenceLatestA.Seq,
		overlapLatestA.Seq,
		diffLatestB.Seq,
		msg2.Seq,
	}
	if len(res.Events) != len(wantSeqs) {
		var gotSeqs []uint64
		for _, ev := range res.Events {
			gotSeqs = append(gotSeqs, ev.Seq)
		}
		_ = st.Close()
		t.Fatalf("replayed seqs = %v, want %v", gotSeqs, wantSeqs)
	}
	for i, want := range wantSeqs {
		if res.Events[i].Seq != want {
			_ = st.Close()
			t.Fatalf("event[%d].Seq = %d, want %d", i, res.Events[i].Seq, want)
		}
	}

	digestA, err := st.GetSessionDigest(ctx, sessA.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSessionDigest A: %v", err)
	}
	if digestA.Additions != 42 || digestA.Deletions != 7 {
		_ = st.Close()
		t.Fatalf("digestA diff stats = (+%d/-%d), want (+42/-7)", digestA.Additions, digestA.Deletions)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close before raw insert: %v", err)
	}

	// Simulate a pre-existing uncompacted DB containing duplicate snapshot rows
	// by inserting directly via SQLite, then reopening through store.Open.
	rawDB, err := sql.Open("sqlite", dbPath+"?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	insertRaw := func(sessionID string, sessionSeq uint64, typ protocol.EventType, payload string) uint64 {
		t.Helper()
		r, err := rawDB.ExecContext(ctx, `
			INSERT INTO session_events (session_id, session_seq, turn_id, event_type, payload_json, created_at_ms)
			VALUES (?, ?, '', ?, ?, ?)
		`, sessionID, sessionSeq, string(typ), payload, time.Now().UTC().UnixMilli())
		if err != nil {
			_ = rawDB.Close()
			t.Fatalf("raw insert (%s, %s): %v", sessionID, typ, err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			_ = rawDB.Close()
			t.Fatalf("raw LastInsertId: %v", err)
		}
		return uint64(id)
	}

	_ = insertRaw(sessA.ID, 100, protocol.EventDiffUpdated, `{"worktree_id":"wt1","patch":"legacy-1"}`)
	_ = insertRaw(sessA.ID, 101, protocol.EventDiffUpdated, `{"worktree_id":"wt1","patch":"legacy-2"}`)
	rawDiffLatestA := insertRaw(sessA.ID, 102, protocol.EventDiffUpdated, `{"worktree_id":"wt1","patch":"legacy-3"}`)
	_ = insertRaw(sessA.ID, 103, protocol.EventPeerPresenceUpdated, `{"v":10}`)
	rawPresenceLatestA := insertRaw(sessA.ID, 104, protocol.EventPeerPresenceUpdated, `{"v":11}`)
	_ = insertRaw(sessA.ID, 105, protocol.EventPeerOverlapUpdated, `{"overlaps":3}`)
	rawOverlapLatestA := insertRaw(sessA.ID, 106, protocol.EventPeerOverlapUpdated, `{"overlaps":4}`)
	rawMsgA := insertRaw(sessA.ID, 107, protocol.EventMessageDelta, `{"message_id":"m2","role":"assistant","delta":"preserved"}`)
	_ = insertRaw(sessB.ID, 100, protocol.EventDiffUpdated, `{"worktree_id":"wt2","patch":"legacy-b1"}`)
	rawDiffLatestB := insertRaw(sessB.ID, 101, protocol.EventDiffUpdated, `{"worktree_id":"wt2","patch":"legacy-b2"}`)

	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw sqlite: %v", err)
	}

	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store for startup compaction: %v", err)
	}
	if reopened.CurrentSeq() != rawDiffLatestB {
		_ = reopened.Close()
		t.Fatalf("reopened CurrentSeq = %d, want %d", reopened.CurrentSeq(), rawDiffLatestB)
	}

	replayed, err := reopened.ReplayEvents(ctx, protocol.ReplayEventsParams{AfterSeq: 0, Limit: 100})
	if err != nil {
		_ = reopened.Close()
		t.Fatalf("ReplayEvents after startup compaction: %v", err)
	}

	wantAfterOpen := []uint64{
		msg1.Seq,
		tool1.Seq,
		msg2.Seq,
		rawDiffLatestA,
		rawPresenceLatestA,
		rawOverlapLatestA,
		rawMsgA,
		rawDiffLatestB,
	}
	if len(replayed.Events) != len(wantAfterOpen) {
		var gotSeqs []uint64
		for _, ev := range replayed.Events {
			gotSeqs = append(gotSeqs, ev.Seq)
		}
		_ = reopened.Close()
		t.Fatalf("after startup compaction seqs = %v, want %v", gotSeqs, wantAfterOpen)
	}
	for i, want := range wantAfterOpen {
		if replayed.Events[i].Seq != want {
			_ = reopened.Close()
			t.Fatalf("after startup compaction event[%d].Seq = %d, want %d", i, replayed.Events[i].Seq, want)
		}
	}

	// Verify startup compaction is idempotent on subsequent reopen.
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened store: %v", err)
	}
	reopened2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("second reopen failed: %v", err)
	}
	defer func() { _ = reopened2.Close() }()
	if reopened2.CurrentSeq() != rawDiffLatestB {
		t.Fatalf("second reopen CurrentSeq = %d, want %d", reopened2.CurrentSeq(), rawDiffLatestB)
	}
	replayed2, err := reopened2.ReplayEvents(ctx, protocol.ReplayEventsParams{AfterSeq: 0, Limit: 100})
	if err != nil || len(replayed2.Events) != len(wantAfterOpen) {
		t.Fatalf("second reopen replay len=%d err=%v, want %d", len(replayed2.Events), err, len(wantAfterOpen))
	}
}

func TestSessionParentSessionIDPersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "session-lineage.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}

	proj := protocol.Project{
		ID:            "proj_lineage",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject: %v", err)
	}

	wt := protocol.WorktreeInfo{
		ID:        "wt_lineage",
		ProjectID: proj.ID,
		Name:      "main",
		Path:      "/workspace/skein",
		Branch:    "main",
		IsMain:    true,
	}
	if err := st.UpsertWorktree(ctx, wt); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertWorktree: %v", err)
	}

	parent := protocol.Session{
		ID:         "sess_parent",
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		HostID:     "local",
		Title:      "Parent Coordinator",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionRunning,
	}
	child := protocol.Session{
		ID:              "sess_child",
		ProjectID:       proj.ID,
		WorktreeID:      wt.ID,
		HostID:          "local",
		ParentSessionID: parent.ID,
		Title:           "Spawned Worker",
		Harness:         protocol.HarnessAntigravity,
		Model:           "gemini-3-pro",
		AccessMode:      protocol.AccessAutoEdit,
		Status:          protocol.SessionIdle,
	}
	laterAdopted := protocol.Session{
		ID:         "sess_adopt",
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		HostID:     "local",
		Title:      "Initially Unparented",
		Harness:    protocol.HarnessOpenCode,
		Status:     protocol.SessionIdle,
	}

	for _, s := range []protocol.Session{parent, child, laterAdopted} {
		if err := st.CreateSession(ctx, s); err != nil {
			_ = st.Close()
			t.Fatalf("CreateSession(%s): %v", s.ID, err)
		}
	}

	// 1. GetSession returns exact ParentSessionID values.
	gotParent, err := st.GetSession(ctx, parent.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession parent: %v", err)
	}
	if gotParent.ParentSessionID != "" {
		_ = st.Close()
		t.Fatalf("parent.ParentSessionID = %q, want empty", gotParent.ParentSessionID)
	}
	gotChild, err := st.GetSession(ctx, child.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession child: %v", err)
	}
	if gotChild.ParentSessionID != parent.ID {
		_ = st.Close()
		t.Fatalf("child.ParentSessionID = %q, want %q", gotChild.ParentSessionID, parent.ID)
	}

	// 2. ListSessions populates ParentSessionID for all returned rows.
	listed, err := st.ListSessions(ctx, proj.ID, false)
	if err != nil {
		_ = st.Close()
		t.Fatalf("ListSessions: %v", err)
	}
	byID := make(map[string]protocol.Session, len(listed))
	for _, s := range listed {
		byID[s.ID] = s
	}
	if byID[parent.ID].ParentSessionID != "" || byID[child.ID].ParentSessionID != parent.ID {
		_ = st.Close()
		t.Fatalf("ListSessions ParentSessionID mismatch: parent=%q child=%q",
			byID[parent.ID].ParentSessionID, byID[child.ID].ParentSessionID)
	}

	// 3. UpdateSession preserves non-empty ParentSessionID when updated with matching value OR empty value.
	gotChild.Title = "Spawned Worker (Updated)"
	gotChild.Status = protocol.SessionRunning
	if err := st.UpdateSession(ctx, gotChild); err != nil {
		_ = st.Close()
		t.Fatalf("UpdateSession child (with ParentSessionID): %v", err)
	}
	afterFullUpdate, err := st.GetSession(ctx, child.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession child after full update: %v", err)
	}
	if afterFullUpdate.Title != "Spawned Worker (Updated)" || afterFullUpdate.ParentSessionID != parent.ID {
		_ = st.Close()
		t.Fatalf("after full UpdateSession: title=%q parent=%q", afterFullUpdate.Title, afterFullUpdate.ParentSessionID)
	}

	partialChild := afterFullUpdate
	partialChild.ParentSessionID = ""
	partialChild.Title = "Spawned Worker (Partial Update)"
	if err := st.UpdateSession(ctx, partialChild); err != nil {
		_ = st.Close()
		t.Fatalf("UpdateSession child (empty ParentSessionID): %v", err)
	}
	afterPartialUpdate, err := st.GetSession(ctx, child.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession child after partial update: %v", err)
	}
	if afterPartialUpdate.Title != "Spawned Worker (Partial Update)" || afterPartialUpdate.ParentSessionID != parent.ID {
		_ = st.Close()
		t.Fatalf("partial UpdateSession must preserve non-empty ParentSessionID: got title=%q parent=%q",
			afterPartialUpdate.Title, afterPartialUpdate.ParentSessionID)
	}

	// 4. UpdateSession also persists a newly assigned non-empty ParentSessionID.
	gotAdopt, err := st.GetSession(ctx, laterAdopted.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetSession adopt: %v", err)
	}
	gotAdopt.ParentSessionID = parent.ID
	if err := st.UpdateSession(ctx, gotAdopt); err != nil {
		_ = st.Close()
		t.Fatalf("UpdateSession adopt: %v", err)
	}

	// 5. Reopen from disk to confirm durable persistence across both GetSession and ListSessions.
	if err := st.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	reChild, err := reopened.GetSession(ctx, child.ID)
	if err != nil || reChild.ParentSessionID != parent.ID {
		t.Fatalf("reopened GetSession child: sess=%+v err=%v", reChild, err)
	}
	reAdopt, err := reopened.GetSession(ctx, laterAdopted.ID)
	if err != nil || reAdopt.ParentSessionID != parent.ID {
		t.Fatalf("reopened GetSession adopt: sess=%+v err=%v", reAdopt, err)
	}
	reListed, err := reopened.ListSessions(ctx, proj.ID, false)
	if err != nil {
		t.Fatalf("reopened ListSessions: %v", err)
	}
	foundChild := false
	for _, s := range reListed {
		if s.ID == child.ID {
			foundChild = true
			if s.ParentSessionID != parent.ID {
				t.Fatalf("reopened ListSessions child ParentSessionID = %q, want %q", s.ParentSessionID, parent.ID)
			}
		}
	}
	if !foundChild {
		t.Fatalf("reopened ListSessions missing %s", child.ID)
	}
}

func TestRecoverInterruptedSessionsOnStartup(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "startup-recover.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	proj := protocol.Project{
		ID:            "proj_rec",
		HostID:        "local",
		Name:          "recover-test",
		RootPath:      "/workspace/recover-test",
		DefaultBranch: "main",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	wt := protocol.WorktreeInfo{
		ID:        "wt_rec",
		ProjectID: proj.ID,
		Name:      "main",
		Path:      proj.RootPath,
		Branch:    "main",
		IsMain:    true,
	}
	if err := st.UpsertWorktree(ctx, wt); err != nil {
		t.Fatalf("UpsertWorktree: %v", err)
	}

	makeSess := func(id, title string) {
		t.Helper()
		if err := st.CreateSession(ctx, protocol.Session{
			ID:         id,
			ProjectID:  proj.ID,
			WorktreeID: wt.ID,
			HostID:     "local",
			Title:      title,
			Harness:    protocol.HarnessCodex,
			AccessMode: protocol.AccessAsk,
			Status:     protocol.SessionIdle,
		}); err != nil {
			t.Fatalf("CreateSession %s: %v", id, err)
		}
	}

	makeSess("sess_running", "Orphan Running")
	makeSess("sess_waiting", "Orphan Waiting Approval")
	makeSess("sess_idle_disconnect", "Idle Disconnect Error")
	makeSess("sess_midturn_err", "Real Mid-Turn Error")
	makeSess("sess_non_harness_err", "Non-Harness Error")
	makeSess("sess_idle_ok", "Healthy Idle")

	// 1. Orphan running session with active tool.
	if _, err := st.AppendEvent(ctx, "sess_running", "turn_r1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_r1",
		Prompt: "run build",
	}); err != nil {
		t.Fatalf("append running turn.started: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess_running", "turn_r1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc_1",
		Name:       "shell",
		Kind:       "execute",
		Status:     "running",
	}); err != nil {
		t.Fatalf("append running tool.started: %v", err)
	}

	// 2. Orphan waiting_approval session with pending approval.
	if _, err := st.AppendEvent(ctx, "sess_waiting", "turn_w1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_w1",
		Prompt: "edit file",
	}); err != nil {
		t.Fatalf("append waiting turn.started: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess_waiting", "turn_w1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr_w1",
		SessionID:  "sess_waiting",
		TurnID:     "turn_w1",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf tmp",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	}); err != nil {
		t.Fatalf("append waiting approval.requested: %v", err)
	}

	// 3. Spurious idle subprocess disconnect error (turn_id == "" + ERR_HARNESS_UNAVAILABLE).
	if _, err := st.AppendEvent(ctx, "sess_idle_disconnect", "", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "subprocess exited", nil),
		Recoverable: true,
	}); err != nil {
		t.Fatalf("append idle disconnect error: %v", err)
	}

	// 4. Genuine mid-turn error (turn_id != "") — must remain error untouched.
	if _, err := st.AppendEvent(ctx, "sess_midturn_err", "turn_e1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_e1",
		Prompt: "mid-turn crash",
	}); err != nil {
		t.Fatalf("append midturn start: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess_midturn_err", "turn_e1", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "crashed mid-turn", nil),
		Recoverable: true,
	}); err != nil {
		t.Fatalf("append midturn error: %v", err)
	}

	// 5. Non-harness error (turn_id == "" but ERR_INTERNAL) — must remain error untouched.
	if _, err := st.AppendEvent(ctx, "sess_non_harness_err", "", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "internal failure", nil),
		Recoverable: false,
	}); err != nil {
		t.Fatalf("append non-harness error: %v", err)
	}

	// Snapshot pre-recovery states & timestamps.
	before := make(map[string]protocol.Session)
	for _, id := range []string{
		"sess_running", "sess_waiting", "sess_idle_disconnect",
		"sess_midturn_err", "sess_non_harness_err", "sess_idle_ok",
	} {
		s, err := st.GetSession(ctx, id)
		if err != nil {
			t.Fatalf("GetSession(%s) before: %v", id, err)
		}
		before[id] = s
	}

	// Sleep briefly so any unwanted updated_at_ms bump would be detectable.
	time.Sleep(20 * time.Millisecond)

	recovered, err := st.RecoverInterruptedSessionsOnStartup(ctx)
	if err != nil {
		t.Fatalf("RecoverInterruptedSessionsOnStartup: %v", err)
	}
	if recovered != 3 {
		t.Fatalf("recovered = %d, want 3", recovered)
	}

	// Verify (a) orphan running & waiting_approval and (b) idle disconnect recovered to stopped preserving UpdatedAt.
	for _, id := range []string{"sess_running", "sess_waiting", "sess_idle_disconnect"} {
		got, err := st.GetSession(ctx, id)
		if err != nil {
			t.Fatalf("GetSession(%s) after: %v", id, err)
		}
		if got.Status != protocol.SessionStopped {
			t.Fatalf("%s status = %q, want %q", id, got.Status, protocol.SessionStopped)
		}
		if got.UnreadApprovals != 0 {
			t.Fatalf("%s unread_approvals = %d, want 0", id, got.UnreadApprovals)
		}
		if !got.UpdatedAt.Equal(before[id].UpdatedAt) {
			t.Fatalf("%s updated_at bumped: before=%v after=%v", id, before[id].UpdatedAt, got.UpdatedAt)
		}
		if got.LastSeq <= before[id].LastSeq {
			t.Fatalf("%s expected new session.updated event seq > %d, got %d", id, before[id].LastSeq, got.LastSeq)
		}

		dig, err := st.GetSessionDigest(ctx, id)
		if err != nil {
			t.Fatalf("GetSessionDigest(%s): %v", id, err)
		}
		if dig.Status != protocol.SessionStopped || dig.ActiveTool != "" || dig.PendingApproval != nil {
			t.Fatalf("%s digest not converged: %+v", id, dig)
		}
		if !dig.UpdatedAt.Equal(before[id].UpdatedAt) {
			t.Fatalf("%s digest updated_at bumped: before=%v after=%v", id, before[id].UpdatedAt, dig.UpdatedAt)
		}

		replayed, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID: id,
			AfterSeq:  before[id].LastSeq,
		})
		if err != nil {
			t.Fatalf("ReplayEvents(%s): %v", id, err)
		}
		if len(replayed.Events) != 1 || replayed.Events[0].Type != protocol.EventSessionUpdated {
			t.Fatalf("%s expected 1 EventSessionUpdated recovery event, got %+v", id, replayed.Events)
		}
	}

	// Verify (c) genuine mid-turn error, non-harness error, and healthy idle remain untouched.
	for _, tc := range []struct {
		id         string
		wantStatus protocol.SessionStatus
	}{
		{"sess_midturn_err", protocol.SessionError},
		{"sess_non_harness_err", protocol.SessionError},
		{"sess_idle_ok", protocol.SessionIdle},
	} {
		got, err := st.GetSession(ctx, tc.id)
		if err != nil {
			t.Fatalf("GetSession(%s) after: %v", tc.id, err)
		}
		if got.Status != tc.wantStatus {
			t.Fatalf("%s status = %q, want %q", tc.id, got.Status, tc.wantStatus)
		}
		if got.LastSeq != before[tc.id].LastSeq {
			t.Fatalf("%s last_seq changed: before=%d after=%d", tc.id, before[tc.id].LastSeq, got.LastSeq)
		}
		if !got.UpdatedAt.Equal(before[tc.id].UpdatedAt) {
			t.Fatalf("%s updated_at changed: before=%v after=%v", tc.id, before[tc.id].UpdatedAt, got.UpdatedAt)
		}
	}

	// Idempotent on second call.
	recoveredAgain, err := st.RecoverInterruptedSessionsOnStartup(ctx)
	if err != nil {
		t.Fatalf("second RecoverInterruptedSessionsOnStartup: %v", err)
	}
	if recoveredAgain != 0 {
		t.Fatalf("second recovered = %d, want 0", recoveredAgain)
	}
}

func TestAppendEventTurnCompletedAutoMarksUnreadAndTurnStartedClears(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC().Truncate(time.Millisecond)
	proj := protocol.Project{
		ID: "proj_unread", HostID: "host-local", Name: "unread-lab",
		RootPath: "/ws/unread-lab", DefaultBranch: "main",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	wt := protocol.WorktreeInfo{
		ID: "wt_unread", ProjectID: proj.ID, Name: "main",
		Path: "/ws/unread-lab", Branch: "main", IsMain: true,
	}
	if err := st.UpsertWorktree(ctx, wt); err != nil {
		t.Fatalf("UpsertWorktree: %v", err)
	}
	sess := protocol.Session{
		ID: "sess_unread", ProjectID: proj.ID, WorktreeID: wt.ID, HostID: "host-local",
		Title: "Completion unread", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// 1. Freshly created session starts read.
	got, err := st.GetSession(ctx, sess.ID)
	if err != nil || got.Unread {
		t.Fatalf("fresh session unread=%v err=%v, want false", got.Unread, err)
	}

	// 2. Turn starts -> running, unread=false.
	if _, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1", Prompt: "hello",
	}); err != nil {
		t.Fatalf("AppendEvent turn.started: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Status != protocol.SessionRunning || got.Unread {
		t.Fatalf("after turn.started: status=%q unread=%v, want running/false", got.Status, got.Unread)
	}

	// 3. Normal TurnCompleted -> idle, unread=true.
	if _, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	}); err != nil {
		t.Fatalf("AppendEvent turn.completed: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Status != protocol.SessionIdle || !got.Unread {
		t.Fatalf("after end_turn: status=%q unread=%v, want idle/true", got.Status, got.Unread)
	}

	// 4. Subsequent TurnStarted clears unread back to false.
	if _, err := st.AppendEvent(ctx, sess.ID, "t2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t2", Prompt: "follow-up",
	}); err != nil {
		t.Fatalf("AppendEvent t2 turn.started: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Status != protocol.SessionRunning || got.Unread {
		t.Fatalf("after t2 turn.started: status=%q unread=%v, want running/false", got.Status, got.Unread)
	}

	// 5. Cancelled TurnCompleted does NOT set unread=true.
	if _, err := st.AppendEvent(ctx, sess.ID, "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t2", StopReason: "cancelled",
	}); err != nil {
		t.Fatalf("AppendEvent t2 cancelled: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Status != protocol.SessionIdle || got.Unread {
		t.Fatalf("after cancelled: status=%q unread=%v, want idle/false", got.Status, got.Unread)
	}

	// 6. Error TurnCompleted sets SessionError and does NOT set unread=true.
	if _, err := st.AppendEvent(ctx, sess.ID, "t3", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t3", Prompt: "error turn",
	}); err != nil {
		t.Fatalf("AppendEvent t3 start: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sess.ID, "t3", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t3", StopReason: "error",
	}); err != nil {
		t.Fatalf("AppendEvent t3 error: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Status != protocol.SessionError || got.Unread {
		t.Fatalf("after error turn.completed: status=%q unread=%v, want error/false", got.Status, got.Unread)
	}

	// 7. Complete again -> unread=true, then UpdateSessionPrefs(unread=false) + EventSessionUpdated keeps unread=false.
	if _, err := st.AppendEvent(ctx, sess.ID, "t4", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t4", StopReason: "max_tokens",
	}); err != nil {
		t.Fatalf("AppendEvent t4 max_tokens: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Status != protocol.SessionIdle || !got.Unread {
		t.Fatalf("after max_tokens: status=%q unread=%v, want idle/true", got.Status, got.Unread)
	}
	fVal := false
	updated, err := st.UpdateSessionPrefs(ctx, sess.ID, &fVal, nil, nil)
	if err != nil || updated.Unread {
		t.Fatalf("UpdateSessionPrefs(unread=false): unread=%v err=%v", updated.Unread, err)
	}
	if _, err := st.AppendEventPreservingUpdatedAt(ctx, sess.ID, "", protocol.EventSessionUpdated, updated); err != nil {
		t.Fatalf("AppendEventPreservingUpdatedAt session.updated: %v", err)
	}
	got, _ = st.GetSession(ctx, sess.ID)
	if got.Unread {
		t.Fatalf("expected unread=false preserved after EventSessionUpdated, got true")
	}
}

func TestReplayEventsConsistentSnapshotUnderConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "replay-snap.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open WAL store: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj_snap_race",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sessA := protocol.Session{
		ID:         "sess_snap_race_a",
		ProjectID:  "proj_snap_race",
		HostID:     "local",
		Title:      "Concurrent Replay A",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	}
	sessB := sessA
	sessB.ID = "sess_snap_race_b"
	sessB.Title = "Concurrent Replay B"
	if err := st.CreateSession(ctx, sessA); err != nil {
		t.Fatalf("CreateSession A: %v", err)
	}
	if err := st.CreateSession(ctx, sessB); err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}

	var (
		nonCompactedMu sync.Mutex
		nonCompacted   = make(map[uint64]bool)
	)
	recordNonCompacted := func(seq uint64) {
		nonCompactedMu.Lock()
		nonCompacted[seq] = true
		nonCompactedMu.Unlock()
	}

	// Seed a baseline of non-compacted events so readers always have rows to scan.
	payloadPad := strings.Repeat("x", 1024)
	for i := 0; i < 20; i++ {
		env, err := st.AppendEvent(ctx, sessA.ID, "turn_seed", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m_seed",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("seed-%d-%s", i, payloadPad),
		})
		if err != nil {
			t.Fatalf("seed AppendEvent %d: %v", i, err)
		}
		recordNonCompacted(env.Seq)
	}

	type replaySample struct {
		afterSeq uint64
		res      protocol.ReplayEventsResult
	}
	var (
		samplesMu sync.Mutex
		samples   []replaySample
		writerErr atomic.Value
		readerErr atomic.Value
		stopRead  atomic.Bool
	)

	var readerWG sync.WaitGroup
	const numReaders = 4
	for r := 0; r < numReaders; r++ {
		readerWG.Add(1)
		go func(workerID int) {
			defer readerWG.Done()
			var local []replaySample
			iter := 0
			for !stopRead.Load() {
				cur := st.CurrentSeq()
				var afterSeq uint64
				switch (iter + workerID) % 4 {
				case 0:
					afterSeq = 0
				case 1:
					afterSeq = cur / 2
				case 2:
					if cur > 5 {
						afterSeq = cur - 5
					}
				case 3:
					afterSeq = cur
				}
				iter++

				res, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
					AfterSeq: afterSeq,
					Limit:    500,
				})
				if err != nil {
					readerErr.CompareAndSwap(nil, fmt.Errorf("reader %d ReplayEvents(after=%d): %w", workerID, afterSeq, err))
					return
				}
				if res.CurrentSeq < afterSeq {
					readerErr.CompareAndSwap(nil, fmt.Errorf("reader %d ReplayEvents(after=%d): CurrentSeq=%d regressed below afterSeq", workerID, afterSeq, res.CurrentSeq))
					return
				}
				var prev uint64 = afterSeq
				for _, ev := range res.Events {
					if ev.Seq <= prev {
						readerErr.CompareAndSwap(nil, fmt.Errorf("reader %d non-monotonic seq %d after %d", workerID, ev.Seq, prev))
						return
					}
					if ev.Seq > res.CurrentSeq {
						readerErr.CompareAndSwap(nil, fmt.Errorf("reader %d returned event seq=%d > snapshot CurrentSeq=%d", workerID, ev.Seq, res.CurrentSeq))
						return
					}
					prev = ev.Seq
				}
				if !res.HasMore {
					local = append(local, replaySample{afterSeq: afterSeq, res: res})
				}
			}
			samplesMu.Lock()
			samples = append(samples, local...)
			samplesMu.Unlock()
		}(r)
	}

	// Concurrently write non-compacted events (interleaved with compacted diff snapshots) on writeDB.
	const totalWrites = 180
	for i := 0; i < totalWrites; i++ {
		if i%9 == 0 {
			if _, err := st.AppendEvent(ctx, sessB.ID, "turn_diff", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
				WorktreeID:     "wt_1",
				TotalAdditions: i,
				TotalDeletions: 1,
				Patch:          fmt.Sprintf("diff-%d", i),
			}); err != nil {
				writerErr.CompareAndSwap(nil, fmt.Errorf("AppendEvent diff %d: %w", i, err))
				break
			}
			continue
		}
		env, err := st.AppendEvent(ctx, sessA.ID, "turn_live", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
			ToolCallID:  fmt.Sprintf("tc_%d", i),
			Status:      "done",
			OutputDelta: payloadPad,
		})
		if err != nil {
			writerErr.CompareAndSwap(nil, fmt.Errorf("AppendEvent live %d: %w", i, err))
			break
		}
		recordNonCompacted(env.Seq)
	}

	stopRead.Store(true)
	readerWG.Wait()

	if errVal := writerErr.Load(); errVal != nil {
		t.Fatal(errVal)
	}
	if errVal := readerErr.Load(); errVal != nil {
		t.Fatal(errVal)
	}
	if len(samples) == 0 {
		t.Fatal("expected concurrent readers to collect at least one ReplayEvents sample")
	}

	// Every non-truncated ReplayEvents snapshot (HasMore == false) MUST contain every
	// non-compacted event with afterSeq < seq <= res.CurrentSeq. If CurrentSeq had been
	// read outside the SQLite read transaction, concurrent writeDB commits would advance
	// CurrentSeq past the read snapshot and leave missing non-compacted events in (maxReturnedSeq, CurrentSeq].
	for idx, sample := range samples {
		returned := make(map[uint64]bool, len(sample.res.Events))
		var maxReturnedSeq uint64 = sample.afterSeq
		for _, ev := range sample.res.Events {
			returned[ev.Seq] = true
			if ev.Seq > maxReturnedSeq {
				maxReturnedSeq = ev.Seq
			}
		}
		for seq := range nonCompacted {
			if seq > sample.afterSeq && seq <= sample.res.CurrentSeq && !returned[seq] {
				t.Fatalf("sample[%d] WAL snapshot race: afterSeq=%d CurrentSeq=%d maxReturnedSeq=%d missing non-compacted seq=%d (returned=%d events)",
					idx, sample.afterSeq, sample.res.CurrentSeq, maxReturnedSeq, seq, len(sample.res.Events))
			}
		}
	}

	// Verify CurrentSeq watermark survives cascading deletion of the newest session/events
	// via sqlite_sequence inside the ReplayEvents read snapshot.
	sessDoomed := protocol.Session{
		ID:         "sess_snap_doomed",
		ProjectID:  "proj_snap_race",
		HostID:     "local",
		Title:      "Doomed Tail Session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	}
	if err := st.CreateSession(ctx, sessDoomed); err != nil {
		t.Fatalf("CreateSession doomed: %v", err)
	}
	tailEv, err := st.AppendEvent(ctx, sessDoomed.ID, "turn_tail", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_tail",
		Prompt: "tail watermark",
	})
	if err != nil {
		t.Fatalf("AppendEvent tail: %v", err)
	}
	watermark := tailEv.Seq
	if st.CurrentSeq() != watermark {
		t.Fatalf("store.CurrentSeq() = %d, want %d", st.CurrentSeq(), watermark)
	}

	if err := st.DeleteSession(ctx, sessDoomed.ID); err != nil {
		t.Fatalf("DeleteSession doomed: %v", err)
	}

	afterDel, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		AfterSeq: 0,
		Limit:    500,
	})
	if err != nil {
		t.Fatalf("ReplayEvents after DeleteSession: %v", err)
	}
	if afterDel.CurrentSeq != watermark {
		t.Fatalf("ReplayEvents CurrentSeq after deleting latest session = %d, want sqlite_sequence watermark %d", afterDel.CurrentSeq, watermark)
	}
	if afterDel.HasMore {
		t.Fatalf("expected HasMore=false after deleting latest session, got true")
	}

	// Even when ALL sessions/events are deleted (MAX(seq)==0), sqlite_sequence still holds watermark.
	if err := st.DeleteSession(ctx, sessA.ID); err != nil {
		t.Fatalf("DeleteSession A: %v", err)
	}
	if err := st.DeleteSession(ctx, sessB.ID); err != nil {
		t.Fatalf("DeleteSession B: %v", err)
	}
	emptyRes, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		AfterSeq: 0,
		Limit:    500,
	})
	if err != nil {
		t.Fatalf("ReplayEvents on emptied session_events: %v", err)
	}
	if len(emptyRes.Events) != 0 || emptyRes.HasMore || emptyRes.CurrentSeq != watermark {
		t.Fatalf("emptied ReplayEvents = (len=%d, hasMore=%v, currentSeq=%d), want (0, false, %d)",
			len(emptyRes.Events), emptyRes.HasMore, emptyRes.CurrentSeq, watermark)
	}
}

func TestPushDevicesCRUDTokenCleanupAndPairedClientRevocation(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Record a paired client and verify LookupPairedClientID.
	rawTok := "paired-secret-token-xyz"
	sum := sha256.Sum256([]byte(rawTok))
	hashHex := hex.EncodeToString(sum[:])
	if err := st.RecordPairedToken(ctx, "pc_mobile1", "iPhone 16", "ios", hashHex); err != nil {
		t.Fatalf("RecordPairedToken: %v", err)
	}
	gotClientID, err := st.LookupPairedClientID(ctx, rawTok)
	if err != nil || gotClientID != "pc_mobile1" {
		t.Fatalf("LookupPairedClientID = (%q, %v), want pc_mobile1", gotClientID, err)
	}
	if badID, err := st.LookupPairedClientID(ctx, "wrong-token"); err != nil || badID != "" {
		t.Fatalf("LookupPairedClientID(wrong) = (%q, %v), want empty", badID, err)
	}

	// Reject missing device_id, invalid platform, invalid env, or zero tokens.
	if _, err := st.UpsertPushDevice(ctx, "pc_mobile1", protocol.RegisterPushDeviceParams{
		Platform: protocol.PushPlatformAPNs,
		Token:    "tok-1",
	}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for empty device_id, got %v", err)
	}
	if _, err := st.UpsertPushDevice(ctx, "pc_mobile1", protocol.RegisterPushDeviceParams{
		DeviceID: "dev-1",
		Platform: "webpush",
		Token:    "tok-1",
	}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for invalid platform, got %v", err)
	}
	if _, err := st.UpsertPushDevice(ctx, "pc_mobile1", protocol.RegisterPushDeviceParams{
		DeviceID: "dev-1",
		Platform: protocol.PushPlatformAPNs,
	}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for zero tokens, got %v", err)
	}

	// Register iOS device with alert + live activity start token.
	rec, err := st.UpsertPushDevice(ctx, "pc_mobile1", protocol.RegisterPushDeviceParams{
		DeviceID:               "dev-ios-1",
		Platform:               protocol.PushPlatformAPNs,
		Token:                  "apns-alert-1",
		LiveActivityStartToken: "apns-start-1",
		Environment:            protocol.PushEnvSandbox,
		Topic:                  "dev.skein.mobile",
		Locale:                 "zh-CN",
	})
	if err != nil {
		t.Fatalf("UpsertPushDevice create: %v", err)
	}
	if rec.DeviceID != "dev-ios-1" || rec.PairedClientID != "pc_mobile1" ||
		!rec.HasAlertToken || rec.HasLiveActivityToken || !rec.HasLiveActivityStartToken ||
		rec.Environment != protocol.PushEnvSandbox || rec.Locale != "zh-CN" ||
		!rec.Prefs.Enabled || !rec.Prefs.LiveActivityEnabled {
		t.Fatalf("unexpected created PushDeviceRecord: %+v", rec)
	}

	// Partial update adds live_activity_token & custom prefs while preserving existing alert + start tokens.
	customPrefs := protocol.DefaultPushPreferences()
	customPrefs.OnDone = false
	rec2, err := st.UpsertPushDevice(ctx, "pc_mobile1", protocol.RegisterPushDeviceParams{
		DeviceID:          "dev-ios-1",
		Platform:          protocol.PushPlatformAPNs,
		LiveActivityToken: "apns-la-1",
		Prefs:             &customPrefs,
	})
	if err != nil {
		t.Fatalf("UpsertPushDevice partial update: %v", err)
	}
	if !rec2.HasAlertToken || !rec2.HasLiveActivityToken || !rec2.HasLiveActivityStartToken ||
		rec2.Prefs.OnDone || rec2.Topic != "dev.skein.mobile" || rec2.Locale != "zh-CN" {
		t.Fatalf("unexpected merged PushDeviceRecord: %+v", rec2)
	}

	// RecordPushDelivery success & error.
	sentAt := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	if err := st.RecordPushDelivery(ctx, "dev-ios-1", sentAt, ""); err != nil {
		t.Fatalf("RecordPushDelivery success: %v", err)
	}
	list, err := st.ListPushDevices(ctx)
	if err != nil || len(list) != 1 || list[0].LastPushAt == nil || !list[0].LastPushAt.Equal(sentAt) || list[0].LastError != "" {
		t.Fatalf("ListPushDevices after success: list=%+v err=%v", list, err)
	}

	// ClearInvalidPushToken removes only the matching token; device remains enabled while other tokens exist.
	if err := st.ClearInvalidPushToken(ctx, "dev-ios-1", "apns-la-1", "410 Unregistered"); err != nil {
		t.Fatalf("ClearInvalidPushToken(la): %v", err)
	}
	list, err = st.ListPushDevices(ctx)
	if err != nil || len(list) != 1 || list[0].LiveActivityToken != "" || list[0].AlertToken != "apns-alert-1" ||
		list[0].Disabled || list[0].LastError != "410 Unregistered" {
		t.Fatalf("unexpected state after clearing live_activity_token: %+v (err=%v)", list, err)
	}

	// Clearing all remaining tokens marks device disabled.
	if err := st.ClearInvalidPushToken(ctx, "dev-ios-1", "apns-alert-1", "410 Unregistered"); err != nil {
		t.Fatalf("ClearInvalidPushToken(alert): %v", err)
	}
	if err := st.ClearInvalidPushToken(ctx, "dev-ios-1", "apns-start-1", "410 Unregistered"); err != nil {
		t.Fatalf("ClearInvalidPushToken(start): %v", err)
	}
	list, err = st.ListPushDevices(ctx)
	if err != nil || len(list) != 1 || !list[0].Disabled || list[0].AlertToken != "" || list[0].LiveActivityStartToken != "" {
		t.Fatalf("expected device disabled when all tokens cleared: %+v (err=%v)", list, err)
	}

	// Add second device bound to another client (or local), then revoke pc_mobile1 -> deletes only pc_mobile1's devices.
	if _, err := st.UpsertPushDevice(ctx, "", protocol.RegisterPushDeviceParams{
		DeviceID: "dev-android-local",
		Platform: protocol.PushPlatformFCM,
		Token:    "fcm-tok-1",
	}); err != nil {
		t.Fatalf("UpsertPushDevice android: %v", err)
	}
	if err := st.RevokePairedClient(ctx, "pc_mobile1"); err != nil {
		t.Fatalf("RevokePairedClient: %v", err)
	}
	if revokedID, err := st.LookupPairedClientID(ctx, rawTok); err != nil || revokedID != "" {
		t.Fatalf("expected revoked paired token lookup to return empty, got (%q, %v)", revokedID, err)
	}
	listAfterRevoke, err := st.ListPushDevices(ctx)
	if err != nil || len(listAfterRevoke) != 1 || listAfterRevoke[0].DeviceID != "dev-android-local" {
		t.Fatalf("expected RevokePairedClient to delete pc_mobile1 devices only, got %+v (err=%v)", listAfterRevoke, err)
	}

	// DeletePushDevice removes remaining device cleanly.
	if err := st.DeletePushDevice(ctx, "dev-android-local"); err != nil {
		t.Fatalf("DeletePushDevice: %v", err)
	}
	listEmpty, err := st.ListPushDevices(ctx)
	if err != nil || len(listEmpty) != 0 {
		t.Fatalf("expected 0 push devices after DeletePushDevice, got %+v (err=%v)", listEmpty, err)
	}
}
