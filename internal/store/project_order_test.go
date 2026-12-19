package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestStoreProjectManualSortOrder(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "project-order.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	baseTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i, id := range []string{"proj-a", "proj-b", "proj-c"} {
		err := st.UpsertProject(ctx, protocol.Project{
			ID:        id,
			HostID:    "host-local",
			Name:      id,
			RootPath:  filepath.Join("/repo", id),
			CreatedAt: baseTime.Add(time.Duration(i) * time.Minute),
			UpdatedAt: baseTime.Add(time.Duration(i) * time.Minute),
		})
		if err != nil {
			t.Fatalf("UpsertProject(%s): %v", id, err)
		}
	}

	// Reorder with partial list + duplicate + unknown ID:
	// explicit IDs lead in order; omitted existing projects append deterministically.
	reordered, err := st.ReorderProjects(ctx, []string{"proj-c", "unknown-id", "proj-a", "proj-c"})
	if err != nil {
		t.Fatalf("ReorderProjects: %v", err)
	}
	wantIDs := []string{"proj-c", "proj-a", "proj-b"}
	if len(reordered) != len(wantIDs) {
		t.Fatalf("len(reordered) = %d, want %d", len(reordered), len(wantIDs))
	}
	for i, wantID := range wantIDs {
		if reordered[i].ID != wantID || reordered[i].SortOrder != i+1 {
			t.Fatalf("reordered[%d] = (%s, sort=%d), want (%s, sort=%d)",
				i, reordered[i].ID, reordered[i].SortOrder, wantID, i+1)
		}
	}

	// Re-upserting proj-a with SortOrder=0 (e.g. project.open reopen) must preserve SortOrder=2.
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:        "proj-a",
		HostID:    "host-local",
		Name:      "proj-a-renamed",
		RootPath:  filepath.Join("/repo", "proj-a"),
		UpdatedAt: baseTime.Add(30 * time.Minute),
	}); err != nil {
		t.Fatalf("UpsertProject(reopen proj-a): %v", err)
	}
	gotA, err := st.GetProject(ctx, "proj-a")
	if err != nil {
		t.Fatalf("GetProject(proj-a): %v", err)
	}
	if gotA.SortOrder != 2 || gotA.Name != "proj-a-renamed" {
		t.Fatalf("reopen clobbered sort_order: got (%s, sort=%d), want (proj-a-renamed, sort=2)", gotA.Name, gotA.SortOrder)
	}

	// Verify persistence across store close & reopen.
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	listed, err := reopened.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects after reopen: %v", err)
	}
	for i, wantID := range wantIDs {
		if listed[i].ID != wantID || listed[i].SortOrder != i+1 {
			t.Fatalf("listed[%d] = (%s, sort=%d), want (%s, sort=%d)",
				i, listed[i].ID, listed[i].SortOrder, wantID, i+1)
		}
	}
}
