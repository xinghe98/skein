package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSessionLastCompletedAtPersistenceAndMetadataPreservation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "last-completed.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:        "proj_lc",
		HostID:    "host-local",
		Name:      "skein",
		RootPath:  "/repo/skein",
		CreatedAt: base,
		UpdatedAt: base,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sess := protocol.Session{
		ID:         "sess_lc",
		ProjectID:  "proj_lc",
		HostID:     "host-local",
		Title:      "Initial Title",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  base,
		UpdatedAt:  base,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Brand-new session has nil LastCompletedAt until a turn completes.
	gotNew, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession initial: %v", err)
	}
	if gotNew.LastCompletedAt != nil {
		t.Fatalf("expected nil LastCompletedAt on brand-new session, got %v", *gotNew.LastCompletedAt)
	}

	// Completing a turn stamps LastCompletedAt.
	evDone, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent turn.completed: %v", err)
	}
	gotDone, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after turn.completed: %v", err)
	}
	if gotDone.LastCompletedAt == nil || !gotDone.LastCompletedAt.Equal(evDone.Timestamp) {
		t.Fatalf("LastCompletedAt = %v, want %v", gotDone.LastCompletedAt, evDone.Timestamp)
	}
	digestDone, err := st.GetSessionDigest(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSessionDigest: %v", err)
	}
	if digestDone.LastCompletedAt == nil || !digestDone.LastCompletedAt.Equal(evDone.Timestamp) {
		t.Fatalf("digest LastCompletedAt = %v, want %v", digestDone.LastCompletedAt, evDone.Timestamp)
	}

	// Sleep slightly, then perform metadata edits (UpdateSession rename/model without LastCompletedAt,
	// UpdateSessionPrefs marking read) and an error turn.completed — none may overwrite LastCompletedAt!
	time.Sleep(5 * time.Millisecond)

	renamed := gotDone
	renamed.Title = "Renamed Title"
	renamed.Model = "gpt-5.4"
	renamed.UpdatedAt = time.Now().UTC()
	renamed.LastCompletedAt = nil // simulate caller omitting LastCompletedAt on metadata update
	if err := st.UpdateSession(ctx, renamed); err != nil {
		t.Fatalf("UpdateSession rename: %v", err)
	}
	if _, err := st.UpdateSessionPrefs(ctx, sess.ID, boolPtr(false), nil, nil); err != nil {
		t.Fatalf("UpdateSessionPrefs read: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sess.ID, "turn-err", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-err",
		StopReason: "error",
	}); err != nil {
		t.Fatalf("AppendEvent error turn.completed: %v", err)
	}

	gotAfterMeta, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after metadata + error turn: %v", err)
	}
	if gotAfterMeta.LastCompletedAt == nil || !gotAfterMeta.LastCompletedAt.Equal(evDone.Timestamp) {
		t.Fatalf("LastCompletedAt was polluted: got %v, want preserved %v", gotAfterMeta.LastCompletedAt, evDone.Timestamp)
	}
	if !gotAfterMeta.UpdatedAt.After(*gotAfterMeta.LastCompletedAt) {
		t.Fatalf("expected UpdatedAt (%v) > preserved LastCompletedAt (%v)", gotAfterMeta.UpdatedAt, *gotAfterMeta.LastCompletedAt)
	}

	// ListSessions must also project LastCompletedAt faithfully.
	list, err := st.ListSessions(ctx, "proj_lc", false)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListSessions = (%d, %v), want 1", len(list), err)
	}
	if list[0].LastCompletedAt == nil || !list[0].LastCompletedAt.Equal(evDone.Timestamp) {
		t.Fatalf("ListSessions[0].LastCompletedAt = %v, want %v", list[0].LastCompletedAt, evDone.Timestamp)
	}
}

func TestBackfillLastCompletedAtFromHistoricalTurnCompletedEvents(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "backfill-completed.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial Open: %v", err)
	}
	base := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID: "proj_bf", HostID: "host-local", Name: "bf", RootPath: "/repo/bf", CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID: "sess_bf", ProjectID: "proj_bf", HostID: "host-local", Title: "Backfill Target",
		Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	evGood, err := st.AppendEvent(ctx, "sess_bf", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent good turn: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := st.AppendEvent(ctx, "sess_bf", "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t2", StopReason: "error",
	}); err != nil {
		t.Fatalf("AppendEvent error turn: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Simulate pre-v15 upgrade state by resetting last_completed_at_ms = 0 in raw SQLite.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `UPDATE sessions SET last_completed_at_ms = 0 WHERE id = 'sess_bf'`); err != nil {
		_ = rawDB.Close()
		t.Fatalf("reset last_completed_at_ms: %v", err)
	}
	_ = rawDB.Close()

	// Reopening must backfill last_completed_at_ms to evGood.Timestamp (ignoring the later error turn).
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen Open: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	got, err := reopened.GetSession(ctx, "sess_bf")
	if err != nil {
		t.Fatalf("GetSession after backfill: %v", err)
	}
	if got.LastCompletedAt == nil || !got.LastCompletedAt.Equal(evGood.Timestamp) {
		t.Fatalf("backfilled LastCompletedAt = %v, want %v (skipping error turn)", got.LastCompletedAt, evGood.Timestamp)
	}
}

func boolPtr(v bool) *bool { return &v }
