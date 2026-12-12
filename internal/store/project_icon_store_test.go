package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestStoreProjectIconPersistenceAndUpsertPreservation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "project-icon.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	createdAt := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	proj := protocol.Project{
		ID:            "proj_icon_1",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject initial: %v", err)
	}

	// Initially empty icon state.
	gotInit, err := st.GetProjectIconState(ctx, proj.ID)
	if err != nil {
		t.Fatalf("GetProjectIconState initial: %v", err)
	}
	if gotInit.IconHash != "" || gotInit.IconPNGBase64 != "" || gotInit.IconProbedAtMs != 0 {
		t.Fatalf("unexpected initial icon state: %+v", gotInit)
	}

	// UpdateProjectIcon stores normalized icon without modifying project UpdatedAt.
	wantState := store.ProjectIconState{
		IconPNGBase64:     "iVBORw0KGgo=",
		IconHash:          "0123456789abcdef",
		IconSource:        "apps/desktop/resources/icon.png",
		IconSourceMtimeMs: 1733999000123,
		IconProbedAtMs:    1733999100456,
	}
	if err := st.UpdateProjectIcon(ctx, proj.ID, wantState); err != nil {
		t.Fatalf("UpdateProjectIcon: %v", err)
	}

	gotState, err := st.GetProjectIconState(ctx, proj.ID)
	if err != nil {
		t.Fatalf("GetProjectIconState after update: %v", err)
	}
	if gotState != wantState {
		t.Fatalf("GetProjectIconState = %+v, want %+v", gotState, wantState)
	}

	gotProj, err := st.GetProject(ctx, proj.ID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if gotProj.IconPNGBase64 != wantState.IconPNGBase64 || gotProj.IconHash != wantState.IconHash || gotProj.IconSource != wantState.IconSource {
		t.Fatalf("GetProject icon mismatch: %+v", gotProj)
	}
	if !gotProj.UpdatedAt.Equal(createdAt) {
		t.Fatalf("UpdateProjectIcon mutated UpdatedAt: got %v, want %v", gotProj.UpdatedAt, createdAt)
	}

	// Re-upserting the project without icon fields (e.g. project.open) must preserve cached icon.
	reopenProj := proj
	reopenProj.Name = "skein-renamed"
	reopenProj.UpdatedAt = createdAt.Add(time.Minute)
	if err := st.UpsertProject(ctx, reopenProj); err != nil {
		t.Fatalf("UpsertProject reopen: %v", err)
	}
	list, err := st.ListProjects(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListProjects: len=%d err=%v", len(list), err)
	}
	if list[0].Name != "skein-renamed" || list[0].IconHash != wantState.IconHash || list[0].IconPNGBase64 != wantState.IconPNGBase64 {
		t.Fatalf("UpsertProject clobbered cached icon: %+v", list[0])
	}

	// Clearing icon explicitly via UpdateProjectIcon works (e.g. source file removed).
	cleared := store.ProjectIconState{
		IconProbedAtMs: 1733999200000,
	}
	if err := st.UpdateProjectIcon(ctx, proj.ID, cleared); err != nil {
		t.Fatalf("UpdateProjectIcon clear: %v", err)
	}
	gotCleared, err := st.GetProject(ctx, proj.ID)
	if err != nil {
		t.Fatalf("GetProject cleared: %v", err)
	}
	if gotCleared.IconHash != "" || gotCleared.IconPNGBase64 != "" || gotCleared.IconSource != "" {
		t.Fatalf("expected cleared icon fields, got %+v", gotCleared)
	}
}
