package acp

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/pkg/protocol"
)

const maxLCSMatrixCells = 250_000

// diffTracker accumulates per-file unified patches and line statistics for a session/turn.
type diffTracker struct {
	worktreePath string
	order        []string
	entries      map[string]trackedFileDiff
}

type trackedFileDiff struct {
	stat  protocol.DiffFileStat
	patch string
}

func newDiffTracker(worktreePath string) *diffTracker {
	return &diffTracker{
		worktreePath: worktreePath,
		entries:      make(map[string]trackedFileDiff),
	}
}

// record applies one or more ToolCallContentDiff blocks and returns a canonical DiffUpdatedPayload
// when at least one valid file diff was processed.
func (dt *diffTracker) record(worktreeID string, diffs []acp.ToolCallContentDiff) (protocol.DiffUpdatedPayload, bool) {
	updated := false
	for _, d := range diffs {
		if strings.TrimSpace(d.Path) == "" {
			continue
		}
		rel := normalizeDiffPath(dt.worktreePath, d.Path)
		patch, additions, deletions, status := buildUnifiedFilePatch(rel, d.OldText, d.NewText)
		if _, exists := dt.entries[rel]; !exists {
			dt.order = append(dt.order, rel)
		}
		dt.entries[rel] = trackedFileDiff{
			stat: protocol.DiffFileStat{
				Path:      rel,
				Status:    status,
				Additions: additions,
				Deletions: deletions,
			},
			patch: patch,
		}
		updated = true
	}
	if !updated {
		return protocol.DiffUpdatedPayload{}, false
	}

	var patches []string
	files := make([]protocol.DiffFileStat, 0, len(dt.order))
	totalAdd := 0
	totalDel := 0
	for _, key := range dt.order {
		entry := dt.entries[key]
		files = append(files, entry.stat)
		patches = append(patches, entry.patch)
		totalAdd += entry.stat.Additions
		totalDel += entry.stat.Deletions
	}
	return protocol.DiffUpdatedPayload{
		WorktreeID:     worktreeID,
		Patch:          strings.Join(patches, "\n"),
		Files:          files,
		TotalAdditions: totalAdd,
		TotalDeletions: totalDel,
	}, true
}

func normalizeDiffPath(worktreePath, targetPath string) string {
	cleanTarget := filepath.Clean(targetPath)
	if strings.TrimSpace(worktreePath) != "" {
		cleanRoot := filepath.Clean(worktreePath)
		if rel, err := filepath.Rel(cleanRoot, cleanTarget); err == nil {
			slashed := filepath.ToSlash(rel)
			if slashed != "." && slashed != ".." && !strings.HasPrefix(slashed, "../") {
				return slashed
			}
		}
	}
	slashed := filepath.ToSlash(cleanTarget)
	if vol := filepath.VolumeName(cleanTarget); vol != "" {
		slashed = strings.TrimPrefix(slashed, filepath.ToSlash(vol))
	}
	slashed = strings.TrimLeft(slashed, "/")
	if slashed == "" {
		return filepath.Base(cleanTarget)
	}
	return slashed
}

// isWithinWorktree reports whether targetPath resolves inside worktreePath (or is relative without escaping).
func isWithinWorktree(worktreePath, targetPath string) bool {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return false
	}
	worktreePath = strings.TrimSpace(worktreePath)
	if worktreePath == "" {
		return false
	}
	absRoot, err := filepath.Abs(worktreePath)
	if err != nil {
		return false
	}
	cand := targetPath
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(absRoot, cand)
	}
	absCand, err := filepath.Abs(cand)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		absRoot = strings.ToLower(absRoot)
		absCand = strings.ToLower(absCand)
	}
	rel, err := filepath.Rel(absRoot, absCand)
	if err != nil {
		return false
	}
	slashed := filepath.ToSlash(rel)
	return slashed == "." || (slashed != ".." && !strings.HasPrefix(slashed, "../"))
}

type diffOpKind uint8

const (
	opContext diffOpKind = iota
	opDelete
	opInsert
)

type diffOp struct {
	kind diffOpKind
	line string
}

func buildUnifiedFilePatch(relPath string, oldText *string, newText string) (patch string, additions, deletions int, status string) {
	isNewFile := oldText == nil
	var oldLines []string
	if !isNewFile {
		oldLines = splitDiffLines(*oldText)
	}
	newLines := splitDiffLines(newText)

	status = "M"
	if isNewFile {
		status = "A"
	}

	ops := computeLineDiff(oldLines, newLines)
	for _, op := range ops {
		switch op.kind {
		case opInsert:
			additions++
		case opDelete:
			deletions++
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	if isNewFile {
		b.WriteString("--- /dev/null\n")
	} else {
		fmt.Fprintf(&b, "--- a/%s\n", relPath)
	}
	fmt.Fprintf(&b, "+++ b/%s\n", relPath)

	oldStart := 1
	if len(oldLines) == 0 {
		oldStart = 0
	}
	newStart := 1
	if len(newLines) == 0 {
		newStart = 0
	}
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, len(oldLines), newStart, len(newLines))
	for _, op := range ops {
		switch op.kind {
		case opContext:
			b.WriteByte(' ')
		case opDelete:
			b.WriteByte('-')
		case opInsert:
			b.WriteByte('+')
		}
		b.WriteString(op.line)
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n"), additions, deletions, status
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	normalized := strings.ReplaceAll(s, "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	if normalized == "" {
		return []string{""}
	}
	return strings.Split(normalized, "\n")
}

func computeLineDiff(oldLines, newLines []string) []diffOp {
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}

	var ops []diffOp
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{kind: opContext, line: oldLines[i]})
	}

	midOld := oldLines[prefix:oldEnd]
	midNew := newLines[prefix:newEnd]
	if len(midOld) > 0 || len(midNew) > 0 {
		if int64(len(midOld))*int64(len(midNew)) <= maxLCSMatrixCells {
			ops = append(ops, lcsDiffOps(midOld, midNew)...)
		} else {
			for _, l := range midOld {
				ops = append(ops, diffOp{kind: opDelete, line: l})
			}
			for _, l := range midNew {
				ops = append(ops, diffOp{kind: opInsert, line: l})
			}
		}
	}

	for i := oldEnd; i < len(oldLines); i++ {
		ops = append(ops, diffOp{kind: opContext, line: oldLines[i]})
	}
	return ops
}

func lcsDiffOps(a, b []string) []diffOp {
	m, n := len(a), len(b)
	cols := n + 1
	dp := make([]int, (m+1)*cols)
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i*cols+j] = dp[(i+1)*cols+(j+1)] + 1
			} else {
				down := dp[(i+1)*cols+j]
				right := dp[i*cols+(j+1)]
				if down >= right {
					dp[i*cols+j] = down
				} else {
					dp[i*cols+j] = right
				}
			}
		}
	}
	ops := make([]diffOp, 0, m+n)
	i, j := 0, 0
	for i < m && j < n {
		if a[i] == b[j] {
			ops = append(ops, diffOp{kind: opContext, line: a[i]})
			i++
			j++
		} else if dp[(i+1)*cols+j] >= dp[i*cols+(j+1)] {
			ops = append(ops, diffOp{kind: opDelete, line: a[i]})
			i++
		} else {
			ops = append(ops, diffOp{kind: opInsert, line: b[j]})
			j++
		}
	}
	for ; i < m; i++ {
		ops = append(ops, diffOp{kind: opDelete, line: a[i]})
	}
	for ; j < n; j++ {
		ops = append(ops, diffOp{kind: opInsert, line: b[j]})
	}
	return ops
}
