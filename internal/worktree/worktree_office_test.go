package worktree

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDetectWorkspaceGitAndPlainFolder(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	// 1. Plain non-git directory -> WorkspaceKindFolder with empty defaultBranch.
	plainDir := t.TempDir()
	gotRoot, gotBranch, gotKind, err := mgr.DetectWorkspace(ctx, plainDir)
	if err != nil {
		t.Fatalf("DetectWorkspace(plainDir): %v", err)
	}
	if gotKind != protocol.WorkspaceKindFolder || gotBranch != "" || !samePath(gotRoot, plainDir) {
		t.Fatalf("DetectWorkspace(plainDir) = (%q, %q, %q), want (%q, \"\", folder)", gotRoot, gotBranch, gotKind, plainDir)
	}

	// File inside a plain folder resolves its parent directory as folder workspace.
	nestedFile := filepath.Join(plainDir, "Q1报告.docx")
	if err := os.WriteFile(nestedFile, []byte("PK\x03\x04"), 0o644); err != nil {
		t.Fatalf("write nestedFile: %v", err)
	}
	gotFileRoot, gotFileBranch, gotFileKind, err := mgr.DetectWorkspace(ctx, nestedFile)
	if err != nil {
		t.Fatalf("DetectWorkspace(nestedFile): %v", err)
	}
	if gotFileKind != protocol.WorkspaceKindFolder || gotFileBranch != "" || !samePath(gotFileRoot, plainDir) {
		t.Fatalf("DetectWorkspace(nestedFile) = (%q, %q, %q), want (%q, \"\", folder)", gotFileRoot, gotFileBranch, gotFileKind, plainDir)
	}

	// 2. Git repo -> WorkspaceKindGit with defaultBranch "main".
	repo := initTestRepo(t)
	gitRoot, gitBranch, gitKind, err := mgr.DetectWorkspace(ctx, repo)
	if err != nil {
		t.Fatalf("DetectWorkspace(repo): %v", err)
	}
	if gitKind != protocol.WorkspaceKindGit || gitBranch != "main" || !samePath(gitRoot, repo) {
		t.Fatalf("DetectWorkspace(repo) = (%q, %q, %q), want (%q, main, git)", gitRoot, gitBranch, gitKind, repo)
	}

	// 3. Missing path still returns ErrProjectNotFound.
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	_, _, _, err = mgr.DetectWorkspace(ctx, missing)
	assertRPCError(t, err, protocol.ErrProjectNotFound)
}

func TestDiffIncludesUntrackedAndTrackedBinaryOfficeFiles(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)

	// Commit a tracked binary .docx file first, then modify it to test `Binary files ... differ`.
	trackedDocx := filepath.Join(repo, "brief.docx")
	if err := os.WriteFile(trackedDocx, []byte{'P', 'K', 0x03, 0x04, 0x00, 0x01, 'v', '1'}, 0o644); err != nil {
		t.Fatalf("write brief.docx v1: %v", err)
	}
	runTestGit(t, repo, "add", "brief.docx")
	runTestGit(t, repo, "commit", "-m", "chore: add brief.docx")
	if err := os.WriteFile(trackedDocx, []byte{'P', 'K', 0x03, 0x04, 0x00, 0x02, 'v', '2', '!', '!'}, 0o644); err != nil {
		t.Fatalf("write brief.docx v2: %v", err)
	}

	// Untracked binary .xlsx and .pdf deliverables.
	xlsxBytes := []byte{'P', 'K', 0x03, 0x04, 0x00, 0x14, 0x00, 0x00, 'x', 'l', 's', 'x'}
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	if err := os.WriteFile(filepath.Join(repo, "Q1报表.xlsx"), xlsxBytes, 0o644); err != nil {
		t.Fatalf("write Q1报表.xlsx: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "summary.pdf"), pdfBytes, 0o644); err != nil {
		t.Fatalf("write summary.pdf: %v", err)
	}

	// Internal .skein files and Office lock temp files MUST be skipped from Diff.
	writeTestFile(t, repo, ".skein/backups/snap.xlsx", "PK\x03\x04\x00backup")
	writeTestFile(t, repo, ".skein/inbox/upload.xlsx", "PK\x03\x04\x00inbox")
	writeTestFile(t, repo, "~$Q1报表.xlsx", "PK\x03\x04\x00lock")

	diff, err := mgr.Diff(ctx, repo)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}

	byPath := make(map[string]protocol.DiffFileStat, len(diff.Files))
	for _, f := range diff.Files {
		byPath[f.Path] = f
	}

	if _, bad := byPath[".skein/backups/snap.xlsx"]; bad {
		t.Fatalf("expected .skein/backups skipped from diff: %+v", diff.Files)
	}
	if _, bad := byPath[".skein/inbox/upload.xlsx"]; bad {
		t.Fatalf("expected .skein/inbox skipped from diff: %+v", diff.Files)
	}
	if _, bad := byPath["~$Q1报表.xlsx"]; bad {
		t.Fatalf("expected Office lock file ~$Q1报表.xlsx skipped from diff: %+v", diff.Files)
	}

	xlsxStat, ok := byPath["Q1报表.xlsx"]
	if !ok {
		t.Fatalf("missing Q1报表.xlsx in diff.Files: %+v", diff.Files)
	}
	if xlsxStat.Status != "A" || !xlsxStat.Binary || xlsxStat.Category != protocol.ArtifactCategorySpreadsheet ||
		xlsxStat.SizeBytes != int64(len(xlsxBytes)) || xlsxStat.MimeType == "" || xlsxStat.ModifiedAt == nil {
		t.Fatalf("unexpected xlsx DiffFileStat: %+v", xlsxStat)
	}

	pdfStat, ok := byPath["summary.pdf"]
	if !ok {
		t.Fatalf("missing summary.pdf in diff.Files: %+v", diff.Files)
	}
	if pdfStat.Status != "A" || !pdfStat.Binary || pdfStat.Category != protocol.ArtifactCategoryPDF ||
		pdfStat.SizeBytes != int64(len(pdfBytes)) || pdfStat.MimeType != "application/pdf" || pdfStat.ModifiedAt == nil {
		t.Fatalf("unexpected pdf DiffFileStat: %+v", pdfStat)
	}

	docxStat, ok := byPath["brief.docx"]
	if !ok {
		t.Fatalf("missing tracked brief.docx in diff.Files: %+v", diff.Files)
	}
	if docxStat.Status != "M" || !docxStat.Binary || docxStat.Category != protocol.ArtifactCategoryDocument ||
		docxStat.SizeBytes != 10 || docxStat.ModifiedAt == nil {
		t.Fatalf("unexpected tracked brief.docx DiffFileStat: %+v", docxStat)
	}
}

func TestListFilesSkipsSkeinInternalAndOfficeLockFiles(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	// 1. Plain non-git directory
	plainDir := t.TempDir()
	writeTestFile(t, plainDir, "Q1报表.xlsx", "data")
	writeTestFile(t, plainDir, "notes/plan.md", "# plan")
	writeTestFile(t, plainDir, "~$Q1报表.xlsx", "lock")
	writeTestFile(t, plainDir, ".~lock.plan.docx#", "lo-lock")
	writeTestFile(t, plainDir, ".skein/backups/old.xlsx", "bak")
	writeTestFile(t, plainDir, ".skein/inbox/staged.xlsx", "staged")

	files, _, err := mgr.ListFiles(ctx, plainDir, "", 100)
	if err != nil {
		t.Fatalf("ListFiles(plainDir): %v", err)
	}
	if !slices.Contains(files, "Q1报表.xlsx") || !slices.Contains(files, "notes/plan.md") {
		t.Fatalf("expected user files present, got %v", files)
	}
	for _, banned := range []string{"~$Q1报表.xlsx", ".~lock.plan.docx#", ".skein/backups/old.xlsx", ".skein/inbox/staged.xlsx"} {
		if slices.Contains(files, banned) {
			t.Fatalf("expected %q excluded from ListFiles(plainDir), got %v", banned, files)
		}
	}

	// 2. Git directory
	repo := initTestRepo(t)
	writeTestFile(t, repo, "budget.xlsx", "data")
	writeTestFile(t, repo, "~$budget.xlsx", "lock")
	writeTestFile(t, repo, ".skein/backups/old.xlsx", "bak")

	gitFiles, _, err := mgr.ListFiles(ctx, repo, "", 100)
	if err != nil {
		t.Fatalf("ListFiles(repo): %v", err)
	}
	if !slices.Contains(gitFiles, "budget.xlsx") {
		t.Fatalf("expected budget.xlsx in git ListFiles, got %v", gitFiles)
	}
	for _, banned := range []string{"~$budget.xlsx", ".skein/backups/old.xlsx"} {
		if slices.Contains(gitFiles, banned) {
			t.Fatalf("expected %q excluded from git ListFiles, got %v", banned, gitFiles)
		}
	}
}
