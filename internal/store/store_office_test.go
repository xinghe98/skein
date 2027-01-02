package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestStoreWorkspaceKindFolderRoundTrip(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "office-store.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	// 1. Plain folder workspace must preserve empty DefaultBranch and WorkspaceKindFolder.
	folderProj := protocol.Project{
		ID:            "proj_folder",
		HostID:        "local",
		Name:          "Q1财务文档",
		RootPath:      "/docs/q1-finance",
		DefaultBranch: "",
		WorkspaceKind: protocol.WorkspaceKindFolder,
		CreatedAt:     t0,
		UpdatedAt:     t0,
	}
	if err := st.UpsertProject(ctx, folderProj); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject(folder): %v", err)
	}

	gotFolder, err := st.GetProject(ctx, folderProj.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetProject(folder): %v", err)
	}
	if gotFolder.WorkspaceKind != protocol.WorkspaceKindFolder {
		_ = st.Close()
		t.Fatalf("WorkspaceKind = %q, want %q", gotFolder.WorkspaceKind, protocol.WorkspaceKindFolder)
	}
	if gotFolder.DefaultBranch != "" {
		_ = st.Close()
		t.Fatalf("folder DefaultBranch = %q, want empty (must not force main)", gotFolder.DefaultBranch)
	}
	if gotFolder.IsGit() {
		_ = st.Close()
		t.Fatalf("expected folder project IsGit() == false")
	}
	if gotFolder.EffectiveWorkspaceKind() != protocol.WorkspaceKindFolder {
		_ = st.Close()
		t.Fatalf("EffectiveWorkspaceKind() = %q, want folder", gotFolder.EffectiveWorkspaceKind())
	}

	// 2. Git project with empty WorkspaceKind/DefaultBranch still defaults to git + main.
	gitProj := protocol.Project{
		ID:        "proj_git",
		HostID:    "local",
		Name:      "skein",
		RootPath:  "/repo/skein",
		CreatedAt: t0,
		UpdatedAt: t0.Add(time.Minute),
	}
	if err := st.UpsertProject(ctx, gitProj); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject(git): %v", err)
	}
	gotGit, err := st.GetProject(ctx, gitProj.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetProject(git): %v", err)
	}
	if gotGit.WorkspaceKind != protocol.WorkspaceKindGit || gotGit.DefaultBranch != "main" || !gotGit.IsGit() {
		_ = st.Close()
		t.Fatalf("unexpected git project defaults: %+v", gotGit)
	}

	// 3. UpsertProject conflict updates name while preserving WorkspaceKindFolder and clearing DefaultBranch even if supplied.
	reopenFolder := folderProj
	reopenFolder.Name = "Q1财务文档-重命名"
	reopenFolder.DefaultBranch = "main"
	if err := st.UpsertProject(ctx, reopenFolder); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject reopen: %v", err)
	}
	afterReopen, err := st.GetProject(ctx, folderProj.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("GetProject after reopen: %v", err)
	}
	if afterReopen.Name != "Q1财务文档-重命名" || afterReopen.WorkspaceKind != protocol.WorkspaceKindFolder || afterReopen.DefaultBranch != "" {
		_ = st.Close()
		t.Fatalf("reopen failed to preserve WorkspaceKindFolder / empty DefaultBranch: %+v", afterReopen)
	}

	// 4. ListProjects and reopen from disk preserve workspace_kind fields.
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	list, err := reopened.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(list))
	}
	byID := make(map[string]protocol.Project, len(list))
	for _, p := range list {
		byID[p.ID] = p
	}
	pFolder := byID[folderProj.ID]
	if pFolder.WorkspaceKind != protocol.WorkspaceKindFolder || pFolder.DefaultBranch != "" {
		t.Fatalf("reopened folder project mismatch: %+v", pFolder)
	}
	pGit := byID[gitProj.ID]
	if pGit.WorkspaceKind != protocol.WorkspaceKindGit || pGit.DefaultBranch != "main" {
		t.Fatalf("reopened git project mismatch: %+v", pGit)
	}
}

func TestStoreDeleteMemoryAndOfficeScopes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	entries := []store.MemoryEntry{
		{ProjectID: "proj_o", Scope: "project", Key: "currency", Content: "CNY (万元)"},
		{ProjectID: "proj_o", Scope: "template", Key: "weekly_report", Content: "Summary + KPI Table + Next Week"},
		{ProjectID: "proj_o", Scope: "office", Key: "font_style", Content: "Microsoft YaHei 10.5pt"},
		{ProjectID: "proj_o", SessionID: "sess_1", Scope: "session", Key: "draft_note", Content: "Check Q1 sheet"},
	}
	for _, e := range entries {
		if err := st.UpsertMemory(ctx, e); err != nil {
			t.Fatalf("UpsertMemory(%s/%s): %v", e.Scope, e.Key, err)
		}
	}

	if err := st.DeleteMemoryByKey(ctx, "proj_o", "template", "weekly_report"); err != nil {
		t.Fatalf("DeleteMemoryByKey(template): %v", err)
	}
	if err := st.DeleteMemoryByKey(ctx, "proj_o", "session", "draft_note"); err != nil {
		t.Fatalf("DeleteMemoryByKey(session): %v", err)
	}
	if err := st.DeleteMemory(ctx, "proj_o", "", "project", "currency"); err != nil {
		t.Fatalf("DeleteMemory(project): %v", err)
	}
	// Missing parameters rejected.
	if err := st.DeleteMemoryByKey(ctx, "", "office", "font_style"); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for blank project_id, got %v", err)
	}

	rem, err := st.ListMemories(ctx, "proj_o", "")
	if err != nil {
		t.Fatalf("ListMemories: %v", err)
	}
	if len(rem) != 1 || rem[0].Scope != "office" || rem[0].Key != "font_style" {
		t.Fatalf("expected only office/font_style remaining, got %+v", rem)
	}
}
