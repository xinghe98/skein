package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestStoreSessionArchivedRoundTrip(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "archive.sqlite")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	proj := protocol.Project{
		ID:            "proj-arch",
		HostID:        "host-local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:        "sess-arch-1",
		ProjectID: proj.ID,
		HostID:    "host-local",
		Title:     "Archive Me",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	got, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession initial: %v", err)
	}
	if got.Archived {
		t.Fatalf("expected initial session Archived=false")
	}

	if err := st.ArchiveSession(ctx, sess.ID, true); err != nil {
		t.Fatalf("ArchiveSession(true): %v", err)
	}
	gotArch, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession archived: %v", err)
	}
	if !gotArch.Archived {
		t.Fatalf("expected Archived=true after ArchiveSession(true)")
	}

	activeOnly, err := st.ListSessions(ctx, proj.ID, false)
	if err != nil {
		t.Fatalf("ListSessions(includeArchived=false): %v", err)
	}
	if len(activeOnly) != 0 {
		t.Fatalf("expected 0 active sessions, got %+v", activeOnly)
	}

	withArchived, err := st.ListSessions(ctx, proj.ID, true)
	if err != nil {
		t.Fatalf("ListSessions(includeArchived=true): %v", err)
	}
	if len(withArchived) != 1 || !withArchived[0].Archived {
		t.Fatalf("expected 1 archived session with Archived=true, got %+v", withArchived)
	}

	if err := st.ArchiveSession(ctx, sess.ID, false); err != nil {
		t.Fatalf("ArchiveSession(false): %v", err)
	}
	gotRestored, err := st.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession restored: %v", err)
	}
	if gotRestored.Archived {
		t.Fatalf("expected Archived=false after ArchiveSession(false)")
	}
	activeAgain, err := st.ListSessions(ctx, proj.ID, false)
	if err != nil {
		t.Fatalf("ListSessions after restore: %v", err)
	}
	if len(activeAgain) != 1 || activeAgain[0].Archived {
		t.Fatalf("expected 1 restored active session, got %+v", activeAgain)
	}

	// UnarchiveSessionIfArchived is atomic: returns false when already active or missing,
	// and true only on the first archived -> active transition.
	changed, err := st.UnarchiveSessionIfArchived(ctx, sess.ID)
	if err != nil {
		t.Fatalf("UnarchiveSessionIfArchived(active): %v", err)
	}
	if changed {
		t.Fatal("expected UnarchiveSessionIfArchived to return false on already-active session")
	}

	if err := st.ArchiveSession(ctx, sess.ID, true); err != nil {
		t.Fatalf("ArchiveSession(true) second: %v", err)
	}
	changed, err = st.UnarchiveSessionIfArchived(ctx, sess.ID)
	if err != nil {
		t.Fatalf("UnarchiveSessionIfArchived(archived): %v", err)
	}
	if !changed {
		t.Fatal("expected UnarchiveSessionIfArchived to return true on archived session")
	}
	gotAuto, err := st.GetSession(ctx, sess.ID)
	if err != nil || gotAuto.Archived {
		t.Fatalf("expected Archived=false after UnarchiveSessionIfArchived, got %+v err=%v", gotAuto, err)
	}
	changedAgain, err := st.UnarchiveSessionIfArchived(ctx, sess.ID)
	if err != nil || changedAgain {
		t.Fatalf("expected second UnarchiveSessionIfArchived to return (false, nil), got (%v, %v)", changedAgain, err)
	}
	changedMissing, err := st.UnarchiveSessionIfArchived(ctx, "sess-does-not-exist")
	if err != nil || changedMissing {
		t.Fatalf("expected missing UnarchiveSessionIfArchived to return (false, nil), got (%v, %v)", changedMissing, err)
	}
}
