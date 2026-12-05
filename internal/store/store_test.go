package store_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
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

	// Verify schema_migrations recorded versions [1, 2, 3, 4].
	versions := readAppliedSchemaVersions(t, ctx, dbPath)
	if len(versions) != 4 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4]", versions)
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
	if existing.ParentSessionID != "sess_root" || existing.SourceContext != nil {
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
	if len(versions) != 4 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4]", versions)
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
	if len(versions) != 4 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4]", versions)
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
	child := protocol.Session{
		ID:              "sess_eff_child",
		ProjectID:       proj.ID,
		WorktreeID:      "wt_1",
		HostID:          "local",
		ParentSessionID: parent.ID,
		Title:           "Child Effort",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "xhigh",
		AccessMode:      protocol.AccessAsk,
	}
	if err := st.CreateSession(ctx, parent); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession parent: %v", err)
	}
	if err := st.CreateSession(ctx, child); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession child: %v", err)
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
	if efforts[parent.ID] != "medium" || efforts[child.ID] != "xhigh" {
		_ = st.Close()
		t.Fatalf("ListSessions reasoning_effort mismatch: %+v", efforts)
	}

	children, err := st.ListChildSessions(ctx, parent.ID, false)
	if err != nil || len(children) != 1 || children[0].ReasoningEffort != "xhigh" {
		_ = st.Close()
		t.Fatalf("ListChildSessions reasoning_effort mismatch: %+v err=%v", children, err)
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

func TestStoreChildLineageCloneEventsAndMemoryHelpers(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	proj := protocol.Project{ID: "proj_lin", HostID: "h1", Name: "lin", RootPath: "/tmp/lin", CreatedAt: now, UpdatedAt: now}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	parent := protocol.Session{ID: "sess_parent", ProjectID: proj.ID, WorktreeID: "wt_1", HostID: "h1", Title: "Parent", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessAsk, Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now}
	child := protocol.Session{ID: "sess_child", ProjectID: proj.ID, WorktreeID: "wt_2", HostID: "h1", ParentSessionID: parent.ID, Title: "Child", Harness: protocol.HarnessOMP, AccessMode: protocol.AccessAsk, Status: protocol.SessionIdle, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateSession(ctx, parent); err != nil {
		t.Fatalf("CreateSession(parent): %v", err)
	}
	if err := st.CreateSession(ctx, child); err != nil {
		t.Fatalf("CreateSession(child): %v", err)
	}

	// Append mixed event types to parent (including non-cloneable deltas/approvals/errors).
	_, _ = st.AppendEvent(ctx, parent.ID, "", protocol.EventSessionCreated, parent)
	_, _ = st.AppendEvent(ctx, parent.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "Fix auth"})
	_, _ = st.AppendEvent(ctx, parent.ID, "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th1", Delta: "private thought"})
	_, _ = st.AppendEvent(ctx, parent.ID, "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Role: protocol.RoleAssistant, Delta: "Done"})
	_, _ = st.AppendEvent(ctx, parent.ID, "t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{ApprovalID: "a1", SessionID: parent.ID, Kind: protocol.ApprovalCommand, Command: "go test"})
	_, _ = st.AppendEvent(ctx, parent.ID, "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{MessageID: "m1", Role: protocol.RoleAssistant, Content: "Auth fixed cleanly."})
	_, _ = st.AppendEvent(ctx, parent.ID, "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{WorktreeID: "wt_1", Patch: "+ok", TotalAdditions: 5, TotalDeletions: 2})
	envDone, err := st.AppendEvent(ctx, parent.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: "t1", StopReason: "end_turn"})
	if err != nil {
		t.Fatalf("AppendEvent turn completed: %v", err)
	}

	cloned, lastSeq, err := st.CloneSessionEvents(ctx, parent.ID, child.ID, envDone.Seq)
	if err != nil {
		t.Fatalf("CloneSessionEvents: %v", err)
	}
	// Should copy only turn.started, message.completed, diff.updated, turn.completed (4 events).
	if len(cloned) != 4 || lastSeq == 0 {
		t.Fatalf("expected 4 cloned events with non-zero lastSeq, got len=%d lastSeq=%d", len(cloned), lastSeq)
	}
	for _, ev := range cloned {
		if ev.SessionID != child.ID {
			t.Fatalf("cloned event has wrong session_id %q", ev.SessionID)
		}
		if ev.Type == protocol.EventThoughtDelta || ev.Type == protocol.EventMessageDelta || ev.Type == protocol.EventApprovalRequested || ev.Type == protocol.EventSessionCreated {
			t.Fatalf("unexpected non-cloneable event copied: %s", ev.Type)
		}
	}

	childLoaded, err := st.GetSession(ctx, child.ID)
	if err != nil {
		t.Fatalf("GetSession(child): %v", err)
	}
	if childLoaded.Status != protocol.SessionIdle || childLoaded.UnreadApprovals != 0 || childLoaded.Additions != 5 || childLoaded.Deletions != 2 {
		t.Fatalf("unexpected child digest after clone: %+v", childLoaded)
	}

	children, err := st.ListChildSessions(ctx, parent.ID, false)
	if err != nil || len(children) != 1 || children[0].ID != child.ID {
		t.Fatalf("ListChildSessions got %+v, err=%v", children, err)
	}

	// GetMemory & DeleteMemory
	if err := st.UpsertMemory(ctx, store.MemoryEntry{
		ProjectID: proj.ID,
		SessionID: child.ID,
		Scope:     "session",
		Key:       "fork_base_seq",
		Content:   "42",
	}); err != nil {
		t.Fatalf("UpsertMemory: %v", err)
	}
	got, ok, err := st.GetMemory(ctx, proj.ID, child.ID, "session", "fork_base_seq")
	if err != nil || !ok || got.Content != "42" {
		t.Fatalf("GetMemory got (%+v, %v, %v)", got, ok, err)
	}
	if err := st.DeleteMemory(ctx, proj.ID, child.ID, "session", "fork_base_seq"); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	if _, ok, err := st.GetMemory(ctx, proj.ID, child.ID, "session", "fork_base_seq"); err != nil || ok {
		t.Fatalf("expected memory deleted, got ok=%v err=%v", ok, err)
	}
}
