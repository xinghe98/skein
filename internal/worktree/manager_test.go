package worktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	fullArgs := append([]string{"-c", "core.quotepath=false"}, args...)
	cmd := exec.Command("git", fullArgs...)
	cmd.Dir = dir
	cmd.Env = append(gitCommandEnv(), "GIT_AUTHOR_NAME=Test User", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test User", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed in %s: %v\noutput:\n%s", args, dir, err, string(out))
	}
	return string(out)
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runTestGit(t, dir, "init", "-b", "main")
	runTestGit(t, dir, "config", "user.name", "Test User")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	runTestGit(t, dir, "config", "core.autocrlf", "false")

	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("line1\nline2\nline3\nline4\nline5\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("to be deleted\nsecond line\n"), 0o644); err != nil {
		t.Fatalf("write old.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.ignored\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "chore: initial commit")
	return dir
}

func assertRPCError(t *testing.T, err error, wantCode protocol.ErrorCode) *protocol.RPCError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with ErrorCode %s, got nil", wantCode)
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
	}
	if rpcErr.ErrorCode != wantCode {
		t.Fatalf("expected ErrorCode %s, got %s (msg=%q, args=%v)", wantCode, rpcErr.ErrorCode, rpcErr.Message, rpcErr.Args)
	}
	return rpcErr
}

func TestDetectRepoCreateList(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	nonRepo := t.TempDir()
	_, _, err := mgr.DetectRepo(ctx, nonRepo)
	assertRPCError(t, err, protocol.ErrProjectNotFound)

	repo := initTestRepo(t)
	detectedRoot, defaultBranch, err := mgr.DetectRepo(ctx, repo)
	if err != nil {
		t.Fatalf("DetectRepo failed: %v", err)
	}
	if !samePath(detectedRoot, repo) {
		t.Fatalf("DetectRepo root mismatch: got %q, want %q", detectedRoot, repo)
	}
	if defaultBranch != "main" {
		t.Fatalf("DetectRepo defaultBranch = %q, want %q", defaultBranch, "main")
	}

	wtDir := filepath.Join(t.TempDir(), "wt-feat")
	created, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:    repo,
		WorktreeDir: wtDir,
		Branch:      "feat/worktree-api",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !samePath(created.Path, wtDir) {
		t.Fatalf("created.Path = %q, want %q", created.Path, wtDir)
	}
	if created.Branch != "feat/worktree-api" {
		t.Fatalf("created.Branch = %q, want feat/worktree-api", created.Branch)
	}
	if created.BaseBranch != "main" {
		t.Fatalf("created.BaseBranch = %q, want main", created.BaseBranch)
	}
	if created.IsMain {
		t.Fatalf("created worktree unexpectedly marked IsMain=true")
	}
	if created.Dirty {
		t.Fatalf("fresh worktree unexpectedly Dirty=true")
	}

	// Modify a file inside the created worktree to verify List stats.
	if err := os.WriteFile(filepath.Join(wtDir, "README.md"), []byte("line1\nline2-edited\nline3\nline4\nline5\nline6\n"), 0o644); err != nil {
		t.Fatalf("edit README in worktree: %v", err)
	}

	list, err := mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 worktrees, got %d", len(list))
	}
	if !list[0].IsMain || list[0].Branch != "main" || list[0].Dirty {
		t.Fatalf("unexpected main worktree info: %+v", list[0])
	}
	wtInfo := list[1]
	if wtInfo.IsMain || !samePath(wtInfo.Path, wtDir) || wtInfo.Branch != "feat/worktree-api" {
		t.Fatalf("unexpected linked worktree info: %+v", wtInfo)
	}
	if wtInfo.HeadCommit == "" {
		t.Fatalf("expected non-empty HeadCommit")
	}
	if !wtInfo.Dirty || wtInfo.Additions != 2 || wtInfo.Deletions != 1 || wtInfo.ChangedFiles != 1 {
		t.Fatalf("unexpected worktree diff stats: %+v", wtInfo)
	}
	if wtInfo.UpdatedAt.IsZero() {
		t.Fatalf("expected non-zero UpdatedAt")
	}

	// Creating from subdirectory should still detect main repoRoot.
	subDir := filepath.Join(wtDir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subDir: %v", err)
	}
	subRoot, subBranch, err := mgr.DetectRepo(ctx, subDir)
	if err != nil {
		t.Fatalf("DetectRepo from linked worktree subdir failed: %v", err)
	}
	if !samePath(subRoot, repo) || subBranch != "main" {
		t.Fatalf("DetectRepo from subdir got (%q, %q), want (%q, main)", subRoot, subBranch, repo)
	}
}

func TestDiffUTF8UntrackedTrackedAndDeleted(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)

	// 1. Modify tracked file (unstaged)
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("line1\nline2-mod\nline3\nline4\nline5\nline6-added\n"), 0o644); err != nil {
		t.Fatalf("modify README.md: %v", err)
	}
	// 2. Delete tracked file (staged deletion)
	runTestGit(t, repo, "rm", "old.txt")

	// 3. Untracked UTF-8 Chinese filename
	cnRel := "docs/中文设计说明.md"
	cnFull := filepath.Join(repo, filepath.FromSlash(cnRel))
	if err := os.MkdirAll(filepath.Dir(cnFull), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	if err := os.WriteFile(cnFull, []byte("# 中文标题\n第一行内容\n第二行内容\n"), 0o644); err != nil {
		t.Fatalf("write chinese file: %v", err)
	}

	// 4. Untracked binary file (omitted from text Patch, but emitted in Files with Binary=true)
	if err := os.WriteFile(filepath.Join(repo, "blob.bin"), []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatalf("write binary file: %v", err)
	}
	// 5. Gitignored file (must be skipped)
	if err := os.WriteFile(filepath.Join(repo, "temp.ignored"), []byte("ignore me\n"), 0o644); err != nil {
		t.Fatalf("write ignored file: %v", err)
	}

	diff, err := mgr.Diff(ctx, repo)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}

	if strings.Contains(diff.Patch, `\344`) || strings.Contains(diff.Patch, `\346`) {
		t.Fatalf("patch contains octal-escaped UTF-8 path:\n%s", diff.Patch)
	}
	for _, want := range []string{
		"diff --git a/" + cnRel + " b/" + cnRel,
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/" + cnRel,
		"+# 中文标题",
		"diff --git a/README.md b/README.md",
		"diff --git a/old.txt b/old.txt",
	} {
		if !strings.Contains(diff.Patch, want) {
			t.Fatalf("patch missing %q\nfull patch:\n%s", want, diff.Patch)
		}
	}
	if strings.Contains(diff.Patch, "blob.bin") || strings.Contains(diff.Patch, "temp.ignored") {
		t.Fatalf("patch should skip binary text body and gitignored files:\n%s", diff.Patch)
	}

	gotStats := map[string]protocol.DiffFileStat{}
	for _, f := range diff.Files {
		if strings.Contains(f.Path, `\`) {
			t.Fatalf("DiffFileStat.Path contains backslash: %q", f.Path)
		}
		gotStats[f.Path] = f
	}
	if len(gotStats) != 4 {
		t.Fatalf("expected 4 file stats (README.md, old.txt, %s, blob.bin), got %+v", cnRel, gotStats)
	}
	checkStat := func(p, status string, adds, dels int, binary bool) {
		t.Helper()
		st, ok := gotStats[p]
		if !ok {
			t.Fatalf("missing stat for %q in %+v", p, gotStats)
		}
		if st.Status != status || st.Additions != adds || st.Deletions != dels || st.Binary != binary {
			t.Fatalf("stat[%q] = %+v, want status=%q +%d -%d binary=%v", p, st, status, adds, dels, binary)
		}
		if st.MimeType == "" || st.Category == "" {
			t.Fatalf("stat[%q] missing MimeType/Category: %+v", p, st)
		}
		if status != "D" && (st.SizeBytes <= 0 || st.ModifiedAt == nil) {
			t.Fatalf("stat[%q] missing SizeBytes/ModifiedAt: %+v", p, st)
		}
	}
	checkStat("README.md", "M", 2, 1, false)
	checkStat("old.txt", "D", 0, 2, false)
	checkStat(cnRel, "A", 3, 0, false)
	checkStat("blob.bin", "A", 0, 0, true)
	if gotStats["blob.bin"].SizeBytes != 7 {
		t.Fatalf("blob.bin SizeBytes = %d, want 7", gotStats["blob.bin"].SizeBytes)
	}
	if diff.TotalAdditions != 5 || diff.TotalDeletions != 3 {
		t.Fatalf("total stats got (+%d -%d), want (+5 -3)", diff.TotalAdditions, diff.TotalDeletions)
	}
}

func TestApplyPatchHunkRoundtrip(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)

	// Multi-hunk file so we can test reverting and re-applying a single hunk.
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "unchanged"
	}
	lines[1] = "top-orig"
	lines[28] = "bottom-orig"
	origContent := strings.Join(lines, "\n") + "\n"

	multiPath := filepath.Join(repo, "multi.txt")
	if err := os.WriteFile(multiPath, []byte(origContent), 0o644); err != nil {
		t.Fatalf("write multi.txt: %v", err)
	}
	runTestGit(t, repo, "add", "multi.txt")
	runTestGit(t, repo, "commit", "-m", "add multi.txt")

	lines[1] = "top-edited"
	lines[28] = "bottom-edited"
	editedContent := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(multiPath, []byte(editedContent), 0o644); err != nil {
		t.Fatalf("edit multi.txt: %v", err)
	}

	diff, err := mgr.Diff(ctx, repo)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}

	// Extract only the first hunk (top-orig -> top-edited) while leaving bottom-edited intact.
	firstAt := strings.Index(diff.Patch, "@@ ")
	if firstAt < 0 {
		t.Fatalf("no hunk found in patch:\n%s", diff.Patch)
	}
	secondAtRel := strings.Index(diff.Patch[firstAt+3:], "\n@@ ")
	if secondAtRel < 0 {
		t.Fatalf("expected 2 hunks in patch:\n%s", diff.Patch)
	}
	singleHunkPatch := diff.Patch[:firstAt+3+secondAtRel+1]

	// Reverse apply single hunk (reverts top-edited -> top-orig, keeps bottom-edited).
	if err := mgr.ApplyPatchHunk(ctx, repo, singleHunkPatch, true); err != nil {
		t.Fatalf("ApplyPatchHunk reverse=true failed: %v", err)
	}
	afterRevert, err := os.ReadFile(multiPath)
	if err != nil {
		t.Fatalf("read multi.txt after revert: %v", err)
	}
	lines[1] = "top-orig"
	lines[28] = "bottom-edited"
	wantPartial := strings.Join(lines, "\n") + "\n"
	if string(afterRevert) != wantPartial {
		t.Fatalf("after single-hunk revert got:\n%s\nwant:\n%s", string(afterRevert), wantPartial)
	}

	// Forward apply single hunk (restores top-edited).
	if err := mgr.ApplyPatchHunk(ctx, repo, singleHunkPatch, false); err != nil {
		t.Fatalf("ApplyPatchHunk reverse=false failed: %v", err)
	}
	afterReapply, err := os.ReadFile(multiPath)
	if err != nil {
		t.Fatalf("read multi.txt after reapply: %v", err)
	}
	if string(afterReapply) != editedContent {
		t.Fatalf("after single-hunk reapply got:\n%s\nwant:\n%s", string(afterReapply), editedContent)
	}
}

func TestMergeLinearSquashAndRebaseFF(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	t.Run("SquashGuardsAndSuccess", func(t *testing.T) {
		repo := initTestRepo(t)
		wtDir := filepath.Join(t.TempDir(), "wt-squash")
		if _, err := mgr.Create(ctx, CreateOptions{
			RepoRoot:    repo,
			WorktreeDir: wtDir,
			Branch:      "feat/squash",
		}); err != nil {
			t.Fatalf("Create failed: %v", err)
		}

		if err := os.WriteFile(filepath.Join(wtDir, "feature.txt"), []byte("one\n"), 0o644); err != nil {
			t.Fatalf("write feature.txt: %v", err)
		}
		runTestGit(t, wtDir, "add", ".")
		runTestGit(t, wtDir, "commit", "-m", "wip: part 1")
		if err := os.WriteFile(filepath.Join(wtDir, "feature.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
			t.Fatalf("update feature.txt: %v", err)
		}
		runTestGit(t, wtDir, "add", ".")
		runTestGit(t, wtDir, "commit", "-m", "wip: part 2")

		// Reject unsupported strategy.
		err := mgr.MergeLinear(ctx, MergeOptions{
			RepoRoot:      repo,
			SourceBranch:  "feat/squash",
			TargetBranch:  "main",
			Strategy:      MergeStrategy("merge"),
			CommitMessage: "feat: something",
		})
		assertRPCError(t, err, protocol.ErrInvalidParams)

		// Reject empty commit message.
		err = mgr.MergeLinear(ctx, MergeOptions{
			RepoRoot:      repo,
			SourceBranch:  "feat/squash",
			TargetBranch:  "main",
			Strategy:      MergeSquash,
			CommitMessage: "   ",
		})
		assertRPCError(t, err, protocol.ErrInvalidParams)

		// Reject bare "Merge branch ..." message (case-insensitive).
		err = mgr.MergeLinear(ctx, MergeOptions{
			RepoRoot:      repo,
			SourceBranch:  "feat/squash",
			TargetBranch:  "main",
			Strategy:      MergeSquash,
			CommitMessage: "Merge branch 'feat/squash' into main",
		})
		assertRPCError(t, err, protocol.ErrInvalidParams)

		// Reject dirty main worktree.
		dirtyFile := filepath.Join(repo, "dirty.txt")
		if err := os.WriteFile(dirtyFile, []byte("uncommitted\n"), 0o644); err != nil {
			t.Fatalf("write dirty.txt: %v", err)
		}
		err = mgr.MergeLinear(ctx, MergeOptions{
			RepoRoot:      repo,
			SourceBranch:  "feat/squash",
			TargetBranch:  "main",
			Strategy:      MergeSquash,
			CommitMessage: "feat(wt): squash feature",
		})
		dirtyRPC := assertRPCError(t, err, protocol.ErrWorktreeDirty)
		if dirtyRPC.Args["reason"] != "dirty_worktree" {
			t.Fatalf("expected reason=dirty_worktree, got %v", dirtyRPC.Args)
		}
		if err := os.Remove(dirtyFile); err != nil {
			t.Fatalf("remove dirty.txt: %v", err)
		}

		// Valid semantic squash merge succeeds.
		if err := mgr.MergeLinear(ctx, MergeOptions{
			RepoRoot:      repo,
			SourceBranch:  "feat/squash",
			TargetBranch:  "main",
			Strategy:      MergeSquash,
			CommitMessage: "feat(wt): squash feature",
		}); err != nil {
			t.Fatalf("MergeLinear squash failed: %v", err)
		}

		merges := strings.TrimSpace(runTestGit(t, repo, "log", "--merges", "--oneline"))
		if merges != "" {
			t.Fatalf("expected zero merge commits, got:\n%s", merges)
		}
		logOut := strings.TrimSpace(runTestGit(t, repo, "log", "--oneline"))
		lines := strings.Split(logOut, "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], "feat(wt): squash feature") {
			t.Fatalf("expected 2 linear commits with squash message, got:\n%s", logOut)
		}
	})

	t.Run("RebaseFFWithWorktreeAndMainAdvance", func(t *testing.T) {
		repo := initTestRepo(t)
		wtDir := filepath.Join(t.TempDir(), "wt-rebase")
		if _, err := mgr.Create(ctx, CreateOptions{
			RepoRoot:    repo,
			WorktreeDir: wtDir,
			Branch:      "feat/rebase",
		}); err != nil {
			t.Fatalf("Create failed: %v", err)
		}

		// Commit on feature branch in linked worktree.
		if err := os.WriteFile(filepath.Join(wtDir, "feat-a.txt"), []byte("alpha\n"), 0o644); err != nil {
			t.Fatalf("write feat-a.txt: %v", err)
		}
		runTestGit(t, wtDir, "add", ".")
		runTestGit(t, wtDir, "commit", "-m", "feat: add alpha")

		// Advance main with a non-conflicting commit so rebase is actually required.
		if err := os.WriteFile(filepath.Join(repo, "main-b.txt"), []byte("beta\n"), 0o644); err != nil {
			t.Fatalf("write main-b.txt: %v", err)
		}
		runTestGit(t, repo, "add", ".")
		runTestGit(t, repo, "commit", "-m", "chore: advance main")

		if err := mgr.MergeLinear(ctx, MergeOptions{
			RepoRoot:     repo,
			SourceBranch: "feat/rebase",
			TargetBranch: "main",
			Strategy:     MergeRebaseFF,
		}); err != nil {
			t.Fatalf("MergeLinear rebase_ff failed: %v", err)
		}

		merges := strings.TrimSpace(runTestGit(t, repo, "log", "--merges", "--oneline"))
		if merges != "" {
			t.Fatalf("expected zero merge commits after rebase_ff, got:\n%s", merges)
		}
		logOut := strings.TrimSpace(runTestGit(t, repo, "log", "--oneline"))
		lines := strings.Split(logOut, "\n")
		if len(lines) != 3 || !strings.Contains(lines[0], "feat: add alpha") {
			t.Fatalf("expected 3 linear commits with feat: add alpha at HEAD, got:\n%s", logOut)
		}
	})
}

func TestMergeLinearConflictAtomicRollback(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	for _, strategy := range []MergeStrategy{MergeSquash, MergeRebaseFF} {
		t.Run(string(strategy), func(t *testing.T) {
			repo := initTestRepo(t)
			wtDir := filepath.Join(t.TempDir(), "wt-conflict")
			if _, err := mgr.Create(ctx, CreateOptions{
				RepoRoot:    repo,
				WorktreeDir: wtDir,
				Branch:      "feat/conflict",
			}); err != nil {
				t.Fatalf("Create failed: %v", err)
			}

			// Edit README.md differently on feat and main.
			if err := os.WriteFile(filepath.Join(wtDir, "README.md"), []byte("feat-line1\nline2\nline3\nline4\nline5\n"), 0o644); err != nil {
				t.Fatalf("write README in wt: %v", err)
			}
			runTestGit(t, wtDir, "add", ".")
			runTestGit(t, wtDir, "commit", "-m", "feat: conflicting change")

			if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main-line1\nline2\nline3\nline4\nline5\n"), 0o644); err != nil {
				t.Fatalf("write README in main: %v", err)
			}
			runTestGit(t, repo, "add", ".")
			runTestGit(t, repo, "commit", "-m", "main: conflicting change")

			mainHeadBefore := strings.TrimSpace(runTestGit(t, repo, "rev-parse", "HEAD"))

			err := mgr.MergeLinear(ctx, MergeOptions{
				RepoRoot:      repo,
				SourceBranch:  "feat/conflict",
				TargetBranch:  "main",
				Strategy:      strategy,
				CommitMessage: "feat: attempt conflicting merge",
			})
			rpcErr := assertRPCError(t, err, protocol.ErrWorktreeConflict)
			if rpcErr.Code != protocol.CodeConflict {
				t.Fatalf("expected CodeConflict (%d), got %d", protocol.CodeConflict, rpcErr.Code)
			}
			if rpcErr.Args["strategy"] != string(strategy) {
				t.Fatalf("unexpected strategy arg: %v", rpcErr.Args["strategy"])
			}
			if rpcErr.Args["source_branch"] != "feat/conflict" || rpcErr.Args["target_branch"] != "main" {
				t.Fatalf("unexpected branch args: %v", rpcErr.Args)
			}
			conflicted, ok := rpcErr.Args["conflicted_files"].([]string)
			if !ok || len(conflicted) == 0 || conflicted[0] != "README.md" {
				t.Fatalf("expected conflicted_files=[README.md], got %#v", rpcErr.Args["conflicted_files"])
			}

			// Verify main and linked worktree are completely clean after rollback!
			if status := strings.TrimSpace(runTestGit(t, repo, "status", "--porcelain")); status != "" {
				t.Fatalf("main worktree not clean after conflict rollback:\n%s", status)
			}
			if statusWT := strings.TrimSpace(runTestGit(t, wtDir, "status", "--porcelain")); statusWT != "" {
				t.Fatalf("linked worktree not clean after conflict rollback:\n%s", statusWT)
			}
			mainHeadAfter := strings.TrimSpace(runTestGit(t, repo, "rev-parse", "HEAD"))
			if mainHeadAfter != mainHeadBefore {
				t.Fatalf("main HEAD changed on failed merge: before=%s after=%s", mainHeadBefore, mainHeadAfter)
			}
		})
	}
}

func TestRemoveTwoPhaseAndDeleteBranch(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	wtDir := filepath.Join(t.TempDir(), "wt-remove")

	var hookCalled bool
	var hookSawDir bool
	mgr := NewManager("")
	mgr.OnBeforeRemove = func(ctx context.Context, worktreePath string) error {
		hookCalled = true
		if !samePath(worktreePath, wtDir) {
			t.Fatalf("hook path = %q, want %q", worktreePath, wtDir)
		}
		if _, err := os.Stat(worktreePath); err == nil {
			hookSawDir = true
		}
		return nil
	}

	if _, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:    repo,
		WorktreeDir: wtDir,
		Branch:      "feat/cleanup",
	}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	if err := mgr.Remove(ctx, repo, wtDir, true); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if !hookCalled || !hookSawDir {
		t.Fatalf("OnBeforeRemove hook not invoked before directory deletion (called=%v sawDir=%v)", hookCalled, hookSawDir)
	}
	if _, err := os.Stat(wtDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worktree directory still exists after Remove: %v", err)
	}

	list, err := mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List after Remove failed: %v", err)
	}
	if len(list) != 1 || !list[0].IsMain {
		t.Fatalf("expected only main worktree remaining, got %+v", list)
	}

	branches := runTestGit(t, repo, "branch", "--list", "feat/cleanup")
	if strings.TrimSpace(branches) != "" {
		t.Fatalf("expected branch feat/cleanup to be deleted, got %q", branches)
	}
}

func TestRemoveWindowsFileLockReturnsDirtyWithLockedPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows sharing violation test only runs on windows")
	}

	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)
	wtDir := filepath.Join(t.TempDir(), "wt-locked")

	if _, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:    repo,
		WorktreeDir: wtDir,
		Branch:      "feat/locked",
	}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	lockedFile := filepath.Join(wtDir, "README.md")
	f, err := os.Open(lockedFile)
	if err != nil {
		t.Fatalf("open locked file: %v", err)
	}
	defer func() {
		_ = f.Close()
		_ = mgr.Remove(ctx, repo, wtDir, true)
	}()

	err = mgr.Remove(ctx, repo, wtDir, true)
	rpcErr := assertRPCError(t, err, protocol.ErrWorktreeDirty)
	if rpcErr.Args["locked_path"] == "" {
		t.Fatalf("expected locked_path in RPCError.Args, got %v", rpcErr.Args)
	}
}

func TestListBranchesMainFeatureAndLinkedWorktree(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	if _, err := mgr.ListBranches(ctx, ""); err == nil {
		t.Fatal("expected error for empty repoRoot")
	} else {
		assertRPCError(t, err, protocol.ErrInvalidParams)
	}
	if _, err := mgr.ListBranches(ctx, t.TempDir()); err == nil {
		t.Fatal("expected error for non-git directory")
	} else {
		assertRPCError(t, err, protocol.ErrProjectNotFound)
	}

	repo := initTestRepo(t)

	// Create a plain local feature branch (not checked out in any worktree).
	runTestGit(t, repo, "branch", "feat/plain-local")

	// Create a linked worktree checking out feat/linked-wt.
	wtDir := filepath.Join(t.TempDir(), "wt-linked")
	createdWT, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:    repo,
		WorktreeDir: wtDir,
		Branch:      "feat/linked-wt",
	})
	if err != nil {
		t.Fatalf("Create linked worktree: %v", err)
	}

	branches, err := mgr.ListBranches(ctx, repo)
	if err != nil {
		t.Fatalf("ListBranches failed: %v", err)
	}
	if len(branches) != 3 {
		t.Fatalf("expected 3 branches, got %d: %+v", len(branches), branches)
	}

	// Order must be: Current (main) -> Worktree (feat/linked-wt) -> Plain (feat/plain-local).
	if branches[0].Name != "main" || !branches[0].Current || !branches[0].IsDefault || branches[0].WorktreeID == "" || !samePath(branches[0].WorktreePath, repo) {
		t.Fatalf("unexpected branch[0] (main): %+v", branches[0])
	}
	if branches[1].Name != "feat/linked-wt" || branches[1].Current || branches[1].IsDefault || branches[1].WorktreeID != createdWT.ID || !samePath(branches[1].WorktreePath, wtDir) {
		t.Fatalf("unexpected branch[1] (linked worktree): %+v (want wtID=%s)", branches[1], createdWT.ID)
	}
	if branches[2].Name != "feat/plain-local" || branches[2].Current || branches[2].IsDefault || branches[2].WorktreeID != "" || branches[2].WorktreePath != "" {
		t.Fatalf("unexpected branch[2] (plain feature): %+v", branches[2])
	}

	// Switch main worktree onto a new branch so Current != Default and verify ordering:
	// Current (feat/active) -> Default (main) -> Linked Worktree (feat/linked-wt) -> Plain (feat/plain-local).
	runTestGit(t, repo, "checkout", "-b", "feat/active")
	branches2, err := mgr.ListBranches(ctx, repo)
	if err != nil {
		t.Fatalf("ListBranches after checkout failed: %v", err)
	}
	if len(branches2) != 4 {
		t.Fatalf("expected 4 branches, got %d: %+v", len(branches2), branches2)
	}
	wantOrder := []string{"feat/active", "main", "feat/linked-wt", "feat/plain-local"}
	for i, wantName := range wantOrder {
		if branches2[i].Name != wantName {
			t.Fatalf("branch[%d] = %q, want %q (all=%+v)", i, branches2[i].Name, wantName, branches2)
		}
	}
	if !branches2[0].Current || branches2[0].IsDefault || !samePath(branches2[0].WorktreePath, repo) {
		t.Fatalf("unexpected current branch metadata: %+v", branches2[0])
	}
	if branches2[1].Current || !branches2[1].IsDefault || branches2[1].WorktreeID != "" {
		t.Fatalf("unexpected default branch metadata: %+v", branches2[1])
	}
	if branches2[2].Current || branches2[2].IsDefault || branches2[2].WorktreeID != createdWT.ID {
		t.Fatalf("unexpected linked worktree branch metadata: %+v", branches2[2])
	}
}

func TestListErrorsAndMultiWorktreeConcurrentDeterministic(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	if _, err := mgr.List(ctx, ""); err == nil {
		t.Fatal("expected error for empty repoRoot")
	} else {
		assertRPCError(t, err, protocol.ErrInvalidParams)
	}
	if _, err := mgr.List(ctx, t.TempDir()); err == nil {
		t.Fatal("expected error for non-git directory")
	} else {
		assertRPCError(t, err, protocol.ErrProjectNotFound)
	}
	if _, err := mgr.List(ctx, filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected error for missing directory")
	} else {
		assertRPCError(t, err, protocol.ErrProjectNotFound)
	}

	repo := initTestRepo(t)
	wtBase := t.TempDir()
	wtDirs := make([]string, 5)
	for i := range wtDirs {
		branch := "feat/wt-" + string(rune('a'+i))
		dir := filepath.Join(wtBase, "wt-"+string(rune('a'+i)))
		wtDirs[i] = dir
		if _, err := mgr.Create(ctx, CreateOptions{
			RepoRoot:    repo,
			WorktreeDir: dir,
			Branch:      branch,
		}); err != nil {
			t.Fatalf("Create worktree %d: %v", i, err)
		}
	}

	// Dirty worktree #1 (tracked change) and worktree #3 (untracked file); leave others clean.
	if err := os.WriteFile(filepath.Join(wtDirs[1], "README.md"), []byte("line1\nline2-dirty\nline3\nline4\nline5\n"), 0o644); err != nil {
		t.Fatalf("modify README in wt[1]: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtDirs[3], "notes.txt"), []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatalf("write untracked file in wt[3]: %v", err)
	}

	list, err := mgr.List(ctx, repo)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 6 {
		t.Fatalf("expected 6 worktrees (main + 5 linked), got %d", len(list))
	}
	if !list[0].IsMain || list[0].Dirty || list[0].Additions != 0 || list[0].Deletions != 0 || list[0].ChangedFiles != 0 {
		t.Fatalf("unexpected main worktree: %+v", list[0])
	}
	for i, wantDir := range wtDirs {
		got := list[i+1]
		if got.IsMain || !samePath(got.Path, wantDir) {
			t.Fatalf("list[%d] order/path mismatch: got %q (IsMain=%v), want %q", i+1, got.Path, got.IsMain, wantDir)
		}
		switch i {
		case 1:
			if !got.Dirty || got.Additions != 1 || got.Deletions != 1 || got.ChangedFiles != 1 {
				t.Fatalf("unexpected dirty stats for wt[1]: %+v", got)
			}
		case 3:
			if !got.Dirty || got.Additions != 3 || got.Deletions != 0 || got.ChangedFiles != 1 {
				t.Fatalf("unexpected dirty stats for wt[3]: %+v", got)
			}
		default:
			if got.Dirty || got.Additions != 0 || got.Deletions != 0 || got.ChangedFiles != 0 {
				t.Fatalf("expected clean zero stats for wt[%d], got %+v", i, got)
			}
		}
	}
}

func TestDiffLargeUntrackedTextAndBinaryFiles(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)

	// Large untracked text file (> 8000 byte probe limit) must be completely preserved.
	var textBuf strings.Builder
	const totalLines = 400
	for i := 0; i < totalLines; i++ {
		textBuf.WriteString("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ\n")
	}
	textContent := textBuf.String()
	if len(textContent) <= 16000 {
		t.Fatalf("expected test text > 16000 bytes, got %d", len(textContent))
	}
	if err := os.WriteFile(filepath.Join(repo, "large.txt"), []byte(textContent), 0o644); err != nil {
		t.Fatalf("write large.txt: %v", err)
	}

	// Large untracked binary file (> 32 KiB) with NUL in first 8000 bytes must be skipped.
	binContent := make([]byte, 32*1024)
	for i := range binContent {
		binContent[i] = 'A'
	}
	binContent[1024] = 0x00
	if err := os.WriteFile(filepath.Join(repo, "archive.bin"), binContent, 0o644); err != nil {
		t.Fatalf("write archive.bin: %v", err)
	}

	diff, err := mgr.Diff(ctx, repo)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if strings.Contains(diff.Patch, "archive.bin") {
		t.Fatalf("expected binary file archive.bin body to be omitted from text patch")
	}
	byPath := make(map[string]protocol.DiffFileStat, len(diff.Files))
	for _, f := range diff.Files {
		byPath[f.Path] = f
	}
	if len(byPath) != 2 || byPath["large.txt"].Additions != totalLines || byPath["large.txt"].Binary {
		t.Fatalf("unexpected diff files for large.txt: %+v", diff.Files)
	}
	if arch, ok := byPath["archive.bin"]; !ok || !arch.Binary || arch.Status != "A" || arch.SizeBytes != int64(len(binContent)) {
		t.Fatalf("expected binary DiffFileStat for archive.bin, got %+v", byPath)
	}
	if diff.TotalAdditions != totalLines || diff.TotalDeletions != 0 {
		t.Fatalf("unexpected total stats (+%d -%d), want (+%d -0)", diff.TotalAdditions, diff.TotalDeletions, totalLines)
	}
}

func TestListBranchesFallbackDefaultResolution(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")

	t.Run("MasterFallback", func(t *testing.T) {
		dir := t.TempDir()
		runTestGit(t, dir, "init", "-b", "master")
		runTestGit(t, dir, "config", "user.name", "Test User")
		runTestGit(t, dir, "config", "user.email", "test@example.com")
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
			t.Fatalf("write a.txt: %v", err)
		}
		runTestGit(t, dir, "add", ".")
		runTestGit(t, dir, "commit", "-m", "init")
		runTestGit(t, dir, "checkout", "-b", "feat/x")

		branches, err := mgr.ListBranches(ctx, dir)
		if err != nil {
			t.Fatalf("ListBranches: %v", err)
		}
		if len(branches) != 2 || branches[0].Name != "feat/x" || !branches[0].Current || branches[1].Name != "master" || !branches[1].IsDefault {
			t.Fatalf("unexpected branches with master fallback: %+v", branches)
		}
	})

	t.Run("CurrentAndDetachedFallback", func(t *testing.T) {
		dir := t.TempDir()
		runTestGit(t, dir, "init", "-b", "trunk")
		runTestGit(t, dir, "config", "user.name", "Test User")
		runTestGit(t, dir, "config", "user.email", "test@example.com")
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
			t.Fatalf("write a.txt: %v", err)
		}
		runTestGit(t, dir, "add", ".")
		runTestGit(t, dir, "commit", "-m", "init")

		branches, err := mgr.ListBranches(ctx, dir)
		if err != nil {
			t.Fatalf("ListBranches (trunk): %v", err)
		}
		if len(branches) != 1 || branches[0].Name != "trunk" || !branches[0].Current || !branches[0].IsDefault {
			t.Fatalf("expected trunk to be Current+IsDefault, got %+v", branches)
		}

		// Detach HEAD so currentBranch is empty -> falls back to first branch in refs/heads/.
		runTestGit(t, dir, "checkout", "--detach", "HEAD")
		branchesDetached, err := mgr.ListBranches(ctx, dir)
		if err != nil {
			t.Fatalf("ListBranches (detached): %v", err)
		}
		if len(branchesDetached) != 1 || branchesDetached[0].Name != "trunk" || branchesDetached[0].Current || !branchesDetached[0].IsDefault {
			t.Fatalf("expected detached fallback IsDefault=true on trunk, got %+v", branchesDetached)
		}
	})
}

func TestValidateBranchNameAndBaseRef(t *testing.T) {
	validBranches := []string{
		"main",
		"feat/worktree-safety",
		"fix/issue_123-v1.2.3",
		"user@org/sub/branch",
		"feat/中文分支",
	}
	for _, b := range validBranches {
		if err := ValidateBranchName(b); err != nil {
			t.Errorf("ValidateBranchName(%q) unexpected error: %v", b, err)
		}
	}

	invalidBranches := []string{
		"",
		"   ",
		"@",
		"-foo",
		"-B",
		"--orphan",
		"/leading-slash",
		"trailing-slash/",
		"feat//double",
		"feat..bar",
		"..",
		"feat@{0}",
		"feat space",
		"feat\ttab",
		"feat\nline",
		"feat\x00nul",
		"feat\x7fdel",
		"feat~1",
		"feat^2",
		"feat:colon",
		"feat?q",
		"feat*star",
		"feat[0]",
		`feat\backslash`,
		"trailing-dot.",
		"feat.lock",
		"feat/bar.lock",
		"feat.lock/bar",
		".hidden",
		"feat/.hidden",
	}
	for _, b := range invalidBranches {
		err := ValidateBranchName(b)
		assertRPCError(t, err, protocol.ErrInvalidParams)
	}

	validBaseRefs := []string{
		"HEAD",
		"main",
		"origin/main",
		"refs/heads/main",
		"v1.2.3",
		"HEAD~1",
		"HEAD^",
		"0123456789abcdef",
	}
	for _, ref := range validBaseRefs {
		if err := ValidateBaseRef(ref); err != nil {
			t.Errorf("ValidateBaseRef(%q) unexpected error: %v", ref, err)
		}
	}

	invalidBaseRefs := []string{
		"",
		"   ",
		"-n",
		"--orphan",
		"--track",
		"main foo",
		"main\tfoo",
		"main\n",
		"main\x00",
		"main\x7f",
		"main..dev",
		"HEAD@{1}",
		`origin\main`,
		"main?",
		"main*",
		"main[0]",
	}
	for _, ref := range invalidBaseRefs {
		err := ValidateBaseRef(ref)
		assertRPCError(t, err, protocol.ErrInvalidParams)
	}
}

func TestCreateRejectsOptionInjectionBeforeGit(t *testing.T) {
	ctx := context.Background()
	// Use a bogus GitBinary to prove validation rejects option injection BEFORE invoking git.
	mgr := NewManager(filepath.Join(t.TempDir(), "nonexistent-git-binary"))
	nonGitDir := t.TempDir()
	wtDir := filepath.Join(t.TempDir(), "wt-inj")

	cases := []CreateOptions{
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "-foo"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "--orphan"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "-B"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "feat/good", BaseRef: "-n"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "feat/good", BaseRef: "--orphan"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "feat/good", BaseRef: "main..HEAD"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "feat/good", BaseRef: "HEAD@{0}"},
		{RepoRoot: nonGitDir, WorktreeDir: wtDir, Branch: "feat/good", BaseRef: "main -f"},
	}
	for _, opts := range cases {
		_, err := mgr.Create(ctx, opts)
		assertRPCError(t, err, protocol.ErrInvalidParams)
	}
}

func TestBranchExistsAndRequireNewBranch(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)
	runTestGit(t, repo, "branch", "feat/preexisting")

	// BranchExists unit checks.
	exists, err := mgr.BranchExists(ctx, repo, "feat/preexisting")
	if err != nil || !exists {
		t.Fatalf("BranchExists(feat/preexisting) = (%v, %v), want (true, nil)", exists, err)
	}
	exists, err = mgr.BranchExists(ctx, repo, "feat/brand-new")
	if err != nil || exists {
		t.Fatalf("BranchExists(feat/brand-new) = (%v, %v), want (false, nil)", exists, err)
	}
	if _, err := mgr.BranchExists(ctx, repo, "-foo"); err == nil {
		t.Fatal("expected BranchExists to reject invalid branch name")
	} else {
		assertRPCError(t, err, protocol.ErrInvalidParams)
	}
	if _, err := mgr.BranchExists(ctx, t.TempDir(), "main"); err == nil {
		t.Fatal("expected BranchExists on non-git dir to fail")
	} else {
		assertRPCError(t, err, protocol.ErrProjectNotFound)
	}

	// RequireNewBranch: true must reject pre-existing branch with ErrBranchAlreadyExists.
	rejectDir := filepath.Join(t.TempDir(), "wt-should-not-exist")
	_, err = mgr.Create(ctx, CreateOptions{
		RepoRoot:         repo,
		WorktreeDir:      rejectDir,
		Branch:           "feat/preexisting",
		RequireNewBranch: true,
	})
	if !errors.Is(err, ErrBranchAlreadyExists) {
		t.Fatalf("expected errors.Is(err, ErrBranchAlreadyExists), got %v", err)
	}
	assertRPCError(t, err, protocol.ErrWorktreeConflict)
	if _, statErr := os.Stat(rejectDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("worktree directory must not be created when RequireNewBranch rejects: statErr=%v", statErr)
	}

	// RequireNewBranch: true succeeds when branch is genuinely new.
	newDir := filepath.Join(t.TempDir(), "wt-brand-new")
	createdNew, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:         repo,
		WorktreeDir:      newDir,
		Branch:           "feat/brand-new",
		RequireNewBranch: true,
	})
	if err != nil {
		t.Fatalf("Create(RequireNewBranch=true, new branch) failed: %v", err)
	}
	if createdNew.Branch != "feat/brand-new" {
		t.Fatalf("createdNew.Branch = %q, want feat/brand-new", createdNew.Branch)
	}

	// Default RequireNewBranch: false remains backward-compatible and checks out pre-existing branch.
	existingDir := filepath.Join(t.TempDir(), "wt-preexisting")
	createdExisting, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:    repo,
		WorktreeDir: existingDir,
		Branch:      "feat/preexisting",
	})
	if err != nil {
		t.Fatalf("Create(RequireNewBranch=false, existing branch) failed: %v", err)
	}
	if createdExisting.Branch != "feat/preexisting" {
		t.Fatalf("createdExisting.Branch = %q, want feat/preexisting", createdExisting.Branch)
	}
}

func TestClampWorktreeLeafAndLongBranchCreate(t *testing.T) {
	// Short & exact-length leaves remain untouched.
	if got := ClampWorktreeLeaf("wt-short"); got != "wt-short" {
		t.Fatalf("ClampWorktreeLeaf(short) = %q, want wt-short", got)
	}
	exact64 := strings.Repeat("a", MaxWorktreeLeafLen)
	if got := ClampWorktreeLeaf(exact64); got != exact64 {
		t.Fatalf("ClampWorktreeLeaf(64) changed length %d -> %d", len(exact64), len(got))
	}

	// Long leaves sharing a long prefix clamp to <= 64 bytes deterministically and without collisions.
	sharedPrefix := "skein-feat-" + strings.Repeat("very-long-segment-", 5)
	longA := sharedPrefix + "alpha"
	longB := sharedPrefix + "beta"
	clampedA1 := ClampWorktreeLeaf(longA)
	clampedA2 := ClampWorktreeLeaf(longA)
	clampedB := ClampWorktreeLeaf(longB)
	if len(clampedA1) > MaxWorktreeLeafLen || len(clampedB) > MaxWorktreeLeafLen {
		t.Fatalf("clamped leaves exceed %d bytes: len(A)=%d len(B)=%d", MaxWorktreeLeafLen, len(clampedA1), len(clampedB))
	}
	if clampedA1 != clampedA2 {
		t.Fatalf("ClampWorktreeLeaf not deterministic: %q != %q", clampedA1, clampedA2)
	}
	if clampedA1 == clampedB {
		t.Fatalf("distinct long leaves collided after clamping: %q", clampedA1)
	}

	// Multi-byte UTF-8 leaf stays valid UTF-8 and <= MaxWorktreeLeafLen bytes.
	utf8Long := "wt-" + strings.Repeat("中文分支名", 10)
	clampedUTF8 := ClampWorktreeLeaf(utf8Long)
	if len(clampedUTF8) > MaxWorktreeLeafLen || !utf8.ValidString(clampedUTF8) {
		t.Fatalf("invalid UTF-8 clamped leaf: len=%d valid=%v val=%q", len(clampedUTF8), utf8.ValidString(clampedUTF8), clampedUTF8)
	}

	// End-to-end Manager.Create clamps an oversized worktree directory leaf to protect Windows MAX_PATH.
	ctx := context.Background()
	mgr := NewManager("")
	repo := initTestRepo(t)

	parentDir := t.TempDir()
	longBranch := "feat/long-worktree-branch-name-segment-one-segment-two-segment-three-end"
	longLeaf := "project-" + strings.ReplaceAll(longBranch, "/", "-")
	if len(longLeaf) <= MaxWorktreeLeafLen {
		t.Fatalf("expected test leaf > %d bytes, got %d", MaxWorktreeLeafLen, len(longLeaf))
	}

	created, err := mgr.Create(ctx, CreateOptions{
		RepoRoot:         repo,
		WorktreeDir:      filepath.Join(parentDir, longLeaf),
		Branch:           longBranch,
		RequireNewBranch: true,
	})
	if err != nil {
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) {
			t.Fatalf("Create with long branch/leaf failed: %v (args=%+v)", err, rpcErr.Args)
		}
		t.Fatalf("Create with long branch/leaf failed: %v", err)
	}
	gotLeaf := filepath.Base(created.Path)
	if len(gotLeaf) > MaxWorktreeLeafLen {
		t.Fatalf("created worktree leaf exceeds %d chars: len=%d leaf=%q", MaxWorktreeLeafLen, len(gotLeaf), gotLeaf)
	}
	if gotLeaf != ClampWorktreeLeaf(longLeaf) {
		t.Fatalf("created leaf = %q, want %q", gotLeaf, ClampWorktreeLeaf(longLeaf))
	}
	if !samePath(filepath.Dir(created.Path), parentDir) {
		t.Fatalf("created parent = %q, want %q", filepath.Dir(created.Path), parentDir)
	}
	if created.Branch != longBranch {
		t.Fatalf("created.Branch = %q, want %q", created.Branch, longBranch)
	}
	if err := mgr.Remove(ctx, repo, created.Path, true); err != nil {
		t.Fatalf("Remove clamped worktree failed: %v", err)
	}
}
