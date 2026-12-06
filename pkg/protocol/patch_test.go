package protocol_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestParseUnifiedPatchMultiFileAndMultiHunk(t *testing.T) {
	if got := protocol.ParseUnifiedPatch(""); len(got) != 0 {
		t.Fatalf("ParseUnifiedPatch(\"\") = %+v, want empty", got)
	}

	patch := strings.Join([]string{
		"diff --git a/internal/app.go b/internal/app.go",
		"index 1111111..2222222 100644",
		"--- a/internal/app.go",
		"+++ b/internal/app.go",
		"@@ -1,4 +1,5 @@ package internal",
		" package internal",
		" ",
		"-var version = \"v1\"",
		"+var version = \"v2\"",
		"+var build = 42",
		" func main() {}",
		"@@ -20,3 +21,2 @@ func helper() {",
		" func helper() {",
		"-    oldCall()",
		" }",
		"diff --git a/docs/new.txt b/docs/new.txt",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/docs/new.txt",
		"@@ -0,0 +1,2 @@",
		"+hello",
		"+world",
		`\ No newline at end of file`,
		"diff --git a/legacy/old.txt b/legacy/old.txt",
		"deleted file mode 100644",
		"--- a/legacy/old.txt",
		"+++ /dev/null",
		"@@ -1,2 +0,0 @@",
		"-line one",
		"-line two",
		`\ No newline at end of file`,
		"",
	}, "\n")

	files := protocol.ParseUnifiedPatch(patch)
	if len(files) != 3 {
		t.Fatalf("ParseUnifiedPatch file count = %d, want 3", len(files))
	}

	// File 0: modified multi-hunk
	f0 := files[0]
	if f0.Path != "internal/app.go" || f0.OldPath != "internal/app.go" || f0.NewPath != "internal/app.go" || f0.Status != "M" {
		t.Fatalf("unexpected file[0] metadata: %+v", f0)
	}
	if f0.Additions != 2 || f0.Deletions != 2 {
		t.Fatalf("file[0] stats = +%d/-%d, want +2/-2", f0.Additions, f0.Deletions)
	}
	if len(f0.Hunks) != 2 {
		t.Fatalf("file[0] hunks = %d, want 2", len(f0.Hunks))
	}
	h0 := f0.Hunks[0]
	if h0.Index != 0 || h0.OldStart != 1 || h0.OldLines != 4 || h0.NewStart != 1 || h0.NewLines != 5 {
		t.Fatalf("unexpected hunk[0]: %+v", h0)
	}
	if len(h0.Lines) != 6 {
		t.Fatalf("hunk[0] line count = %d, want 6", len(h0.Lines))
	}
	if h0.Lines[2].Kind != "del" || h0.Lines[2].OldLine != 3 || h0.Lines[2].NewLine != 0 {
		t.Fatalf("unexpected del line: %+v", h0.Lines[2])
	}
	if h0.Lines[3].Kind != "add" || h0.Lines[3].OldLine != 0 || h0.Lines[3].NewLine != 3 {
		t.Fatalf("unexpected add line: %+v", h0.Lines[3])
	}
	if h0.Lines[5].Kind != "context" || h0.Lines[5].OldLine != 4 || h0.Lines[5].NewLine != 5 {
		t.Fatalf("unexpected trailing context line: %+v", h0.Lines[5])
	}

	h1 := f0.Hunks[1]
	if h1.Index != 1 || h1.OldStart != 20 || h1.OldLines != 3 || h1.NewStart != 21 || h1.NewLines != 2 {
		t.Fatalf("unexpected hunk[1]: %+v", h1)
	}

	// File 1: added file with trailing `\ No newline at end of file`
	f1 := files[1]
	if f1.Path != "docs/new.txt" || f1.OldPath != "" || f1.NewPath != "docs/new.txt" || f1.Status != "A" {
		t.Fatalf("unexpected added file[1]: %+v", f1)
	}
	if f1.Additions != 2 || f1.Deletions != 0 || len(f1.Hunks) != 1 {
		t.Fatalf("unexpected added file[1] hunks/stats: %+v", f1)
	}
	if last := f1.Hunks[0].Lines[len(f1.Hunks[0].Lines)-1]; last.Kind != "no_newline" || last.Text != `\ No newline at end of file` {
		t.Fatalf("expected trailing no_newline marker on added file, got %+v", last)
	}

	// File 2: deleted file with trailing `\ No newline at end of file`
	f2 := files[2]
	if f2.Path != "legacy/old.txt" || f2.OldPath != "legacy/old.txt" || f2.NewPath != "" || f2.Status != "D" {
		t.Fatalf("unexpected deleted file[2]: %+v", f2)
	}
	if f2.Additions != 0 || f2.Deletions != 2 || len(f2.Hunks) != 1 {
		t.Fatalf("unexpected deleted file[2] hunks/stats: %+v", f2)
	}
	if last := f2.Hunks[0].Lines[len(f2.Hunks[0].Lines)-1]; last.Kind != "no_newline" {
		t.Fatalf("expected trailing no_newline marker on deleted file, got %+v", last)
	}

	// FormatSingleHunkPatch for each hunk + error cases
	p0, err := protocol.FormatSingleHunkPatch(f0, 0)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(f0, 0): %v", err)
	}
	if !strings.Contains(p0, "diff --git a/internal/app.go b/internal/app.go\n") ||
		!strings.Contains(p0, "@@ -1,4 +1,5 @@ package internal\n") ||
		strings.Contains(p0, "@@ -20,3 +21,2 @@") {
		t.Fatalf("unexpected single hunk 0 patch:\n%s", p0)
	}

	p1, err := protocol.FormatSingleHunkPatch(f0, 1)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(f0, 1): %v", err)
	}
	if !strings.Contains(p1, "--- a/internal/app.go\n+++ b/internal/app.go\n") ||
		!strings.Contains(p1, "@@ -20,3 +21,2 @@ func helper() {\n") ||
		strings.Contains(p1, "var build = 42") {
		t.Fatalf("unexpected single hunk 1 patch:\n%s", p1)
	}

	pAdded, err := protocol.FormatSingleHunkPatch(f1, 0)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(f1, 0): %v", err)
	}
	if !strings.Contains(pAdded, "new file mode 100644\n--- /dev/null\n+++ b/docs/new.txt\n") ||
		!strings.Contains(pAdded, `\ No newline at end of file`+"\n") {
		t.Fatalf("unexpected added file single hunk patch:\n%s", pAdded)
	}

	pDeleted, err := protocol.FormatSingleHunkPatch(f2, 0)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(f2, 0): %v", err)
	}
	if !strings.Contains(pDeleted, "deleted file mode 100644\n--- a/legacy/old.txt\n+++ /dev/null\n") ||
		!strings.Contains(pDeleted, `\ No newline at end of file`+"\n") {
		t.Fatalf("unexpected deleted file single hunk patch:\n%s", pDeleted)
	}

	// Out-of-bounds hunkIndex errors
	for _, badIdx := range []int{-1, 2, 99} {
		if out, err := protocol.FormatSingleHunkPatch(f0, badIdx); err == nil || out != "" {
			t.Fatalf("expected error for hunkIndex=%d, got out=%q err=%v", badIdx, out, err)
		} else {
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrInvalidParams {
				t.Fatalf("expected ErrInvalidParams for hunkIndex=%d, got %v", badIdx, err)
			}
		}
	}
}

func TestParseUnifiedPatchBareDiffNoNewlineMidHunkAndSynthHeaders(t *testing.T) {
	// Bare diff without `diff --git` header + `\ No newline` on both old and new side.
	bare := strings.Join([]string{
		"--- a/note.txt",
		"+++ b/note.txt",
		"@@ -1,2 +1,2 @@",
		" first",
		"-old",
		`\ No newline at end of file`,
		"+new",
		`\ No newline at end of file`,
		"",
	}, "\n")

	files := protocol.ParseUnifiedPatch(bare)
	if len(files) != 1 || files[0].Path != "note.txt" || len(files[0].Hunks) != 1 {
		t.Fatalf("unexpected bare diff parse result: %+v", files)
	}
	h := files[0].Hunks[0]
	if len(h.Lines) != 5 || h.Lines[2].Kind != "no_newline" || h.Lines[4].Kind != "no_newline" {
		t.Fatalf("expected both mid-hunk and trailing no_newline lines, got %+v", h.Lines)
	}

	// Roundtrip FormatSingleHunkPatch -> ParseUnifiedPatch
	formatted, err := protocol.FormatSingleHunkPatch(files[0], 0)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(bare): %v", err)
	}
	reparsed := protocol.ParseUnifiedPatch(formatted)
	if len(reparsed) != 1 || len(reparsed[0].Hunks) != 1 || len(reparsed[0].Hunks[0].Lines) != 5 {
		t.Fatalf("roundtrip parse mismatch: %+v", reparsed)
	}

	// Synthesize headers when ParsedDiffFile.Headers is omitted
	synthFile := files[0]
	synthFile.Headers = nil
	synthPatch, err := protocol.FormatSingleHunkPatch(synthFile, 0)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(synth): %v", err)
	}
	if !strings.Contains(synthPatch, "diff --git a/note.txt b/note.txt\n--- a/note.txt\n+++ b/note.txt\n") {
		t.Fatalf("expected synthesized headers, got:\n%s", synthPatch)
	}
}

func TestFormatSingleHunkPatchGitApplyRoundtrip(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not in PATH")
	}

	dir := t.TempDir()
	runGit := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(gitPath, args...)
		cmd.Dir = dir
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return string(out)
	}

	runGit("", "init")
	runGit("", "config", "core.autocrlf", "false")
	runGit("", "config", "user.email", "test@skein.local")
	runGit("", "config", "user.name", "Skein Test")

	target := filepath.Join(dir, "sample.txt")
	orig := "line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10"
	if err := os.WriteFile(target, []byte(orig), 0o644); err != nil {
		t.Fatalf("write orig: %v", err)
	}
	runGit("", "add", "sample.txt")
	runGit("", "commit", "-m", "init")

	modified := "line1-mod\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10-mod"
	if err := os.WriteFile(target, []byte(modified), 0o644); err != nil {
		t.Fatalf("write modified: %v", err)
	}

	diffOut := runGit("", "diff", "HEAD", "--no-ext-diff", "--unified=3")
	parsed := protocol.ParseUnifiedPatch(diffOut)
	if len(parsed) != 1 || len(parsed[0].Hunks) != 2 {
		t.Fatalf("expected 1 file with 2 hunks from real git diff, got %+v", parsed)
	}

	// Revert ONLY hunk 1 (the last line without trailing newline), keeping hunk 0!
	hunk1Patch, err := protocol.FormatSingleHunkPatch(parsed[0], 1)
	if err != nil {
		t.Fatalf("FormatSingleHunkPatch(1): %v", err)
	}
	runGit(hunk1Patch, "apply", "--recount", "--unidiff-zero", "-R")

	afterRevert, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read after revert: %v", err)
	}
	wantAfterRevert := "line1-mod\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10"
	if string(afterRevert) != wantAfterRevert {
		t.Fatalf("after reverting hunk 1:\ngot:  %q\nwant: %q", string(afterRevert), wantAfterRevert)
	}

	// Re-apply hunk 1 forward and verify exact restoration!
	runGit(hunk1Patch, "apply", "--recount", "--unidiff-zero")
	afterReapply, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read after reapply: %v", err)
	}
	if string(afterReapply) != modified {
		t.Fatalf("after re-applying hunk 1:\ngot:  %q\nwant: %q", string(afterReapply), modified)
	}
}
