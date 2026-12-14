package acp

import (
	"fmt"
	"net/url"
	"path"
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
		normPath := normalizeACPPath(d.Path)
		if normPath == "" {
			continue
		}
		rel := normalizeDiffPath(dt.worktreePath, normPath)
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

// normalizeACPPath canonicalizes ACP-emitted file paths without altering valid Unix paths:
//   - trims surrounding whitespace
//   - decodes file:// URIs (preserving Unix leading "/" while removing the extra leading "/" before Windows drives)
//   - strips a stray leading "/" or "\" immediately preceding a Windows drive letter + ":" (e.g. "/C:/foo" -> "C:/foo")
func normalizeACPPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if len(p) >= 7 && strings.EqualFold(p[:7], "file://") {
		if u, err := url.Parse(p); err == nil && strings.EqualFold(u.Scheme, "file") {
			switch {
			case u.Host == "" || strings.EqualFold(u.Host, "localhost"):
				p = u.Path
			case len(u.Host) == 2 && isASCIIAlpha(u.Host[0]) && u.Host[1] == ':':
				p = u.Host + u.Path
			default:
				p = "//" + u.Host + u.Path
			}
		} else {
			rest := p[7:]
			if len(rest) >= 10 && strings.EqualFold(rest[:10], "localhost/") {
				rest = rest[9:]
			}
			if unescaped, err := url.PathUnescape(rest); err == nil {
				rest = unescaped
			}
			p = rest
		}
		p = strings.TrimSpace(p)
		if p == "" {
			return ""
		}
	}
	if hasLeadingSlashWindowsDrive(p) {
		p = p[1:]
	}
	return p
}

// canonicalACPPathKey produces a slash-cleaned deduplication key for an already-normalized ACP path.
// Windows drive paths (and paths evaluated on Windows) are case-folded so "C:\repo\a.go" and "/C:/repo/a.go"
// collapse to the same key across all platforms.
func canonicalACPPathKey(normPath string) string {
	if normPath == "" {
		return ""
	}
	slashed := strings.ReplaceAll(normPath, `\`, "/")
	isUNC := strings.HasPrefix(slashed, "//")
	cleaned := path.Clean(slashed)
	if isUNC {
		cleaned = "//" + strings.TrimLeft(cleaned, "/")
	}
	if hasWindowsDrivePrefix(cleaned) || isUNC || runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	return cleaned
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func hasLeadingSlashWindowsDrive(p string) bool {
	return len(p) >= 3 &&
		(p[0] == '/' || p[0] == '\\') &&
		isASCIIAlpha(p[1]) &&
		p[2] == ':' &&
		(len(p) == 3 || p[3] == '/' || p[3] == '\\')
}

func hasWindowsDrivePrefix(p string) bool {
	return len(p) >= 2 &&
		isASCIIAlpha(p[0]) &&
		p[1] == ':' &&
		(len(p) == 2 || p[2] == '/' || p[2] == '\\')
}

func splitWindowsDrive(p string) (drive byte, rest string, ok bool) {
	if !hasWindowsDrivePrefix(p) {
		return 0, "", false
	}
	drive = p[0]
	if drive >= 'A' && drive <= 'Z' {
		drive += 'a' - 'A'
	}
	slashed := strings.ReplaceAll(p[2:], `\`, "/")
	if slashed == "" {
		return drive, "/", true
	}
	return drive, path.Clean(slashed), true
}

func splitCleanSlashSegments(p string) []string {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func trimSlashPrefix(rootRest, targRest string, caseInsensitive bool) (string, bool) {
	rootSegs := splitCleanSlashSegments(rootRest)
	targSegs := splitCleanSlashSegments(targRest)
	if len(targSegs) <= len(rootSegs) {
		return "", false
	}
	for i, rs := range rootSegs {
		if caseInsensitive {
			if !strings.EqualFold(targSegs[i], rs) {
				return "", false
			}
		} else if targSegs[i] != rs {
			return "", false
		}
	}
	return strings.Join(targSegs[len(rootSegs):], "/"), true
}

func isWithinSlashRoot(rootRest, targRest string, caseInsensitive bool) bool {
	rootSegs := splitCleanSlashSegments(rootRest)
	targSegs := splitCleanSlashSegments(targRest)
	if len(targSegs) < len(rootSegs) {
		return false
	}
	for i, rs := range rootSegs {
		if caseInsensitive {
			if !strings.EqualFold(targSegs[i], rs) {
				return false
			}
		} else if targSegs[i] != rs {
			return false
		}
	}
	return true
}

func normalizeDiffPath(worktreePath, targetPath string) string {
	normTarget := normalizeACPPath(targetPath)
	if normTarget == "" {
		return ""
	}
	normRoot := normalizeACPPath(worktreePath)

	rootDrive, rootRest, rootHasDrive := splitWindowsDrive(normRoot)
	targDrive, targRest, targHasDrive := splitWindowsDrive(normTarget)

	if rootHasDrive || targHasDrive {
		if rootHasDrive && targHasDrive && rootDrive == targDrive {
			if rel, ok := trimSlashPrefix(rootRest, targRest, true); ok {
				return rel
			}
		}
		if targHasDrive {
			trimmed := strings.TrimLeft(targRest, "/")
			if trimmed == "" {
				return path.Base(targRest)
			}
			return trimmed
		}
		slashed := path.Clean(strings.ReplaceAll(normTarget, `\`, "/"))
		trimmed := strings.TrimLeft(slashed, "/")
		if trimmed == "" {
			return path.Base(slashed)
		}
		return trimmed
	}

	if strings.HasPrefix(normRoot, "/") && strings.HasPrefix(normTarget, "/") {
		cleanRoot := path.Clean(normRoot)
		cleanTarg := path.Clean(normTarget)
		if rel, ok := trimSlashPrefix(cleanRoot, cleanTarg, false); ok {
			return rel
		}
		trimmed := strings.TrimLeft(cleanTarg, "/")
		if trimmed == "" {
			return path.Base(cleanTarg)
		}
		return trimmed
	}

	cleanTarget := filepath.Clean(normTarget)
	if normRoot != "" {
		cleanRoot := filepath.Clean(normRoot)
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
	targetPath = normalizeACPPath(targetPath)
	if targetPath == "" {
		return false
	}
	worktreePath = normalizeACPPath(worktreePath)
	if worktreePath == "" {
		return false
	}

	rootDrive, rootRest, rootHasDrive := splitWindowsDrive(worktreePath)
	targDrive, targRest, targHasDrive := splitWindowsDrive(targetPath)

	if runtime.GOOS == "windows" && !rootHasDrive && targHasDrive &&
		!strings.HasPrefix(worktreePath, "/") && !strings.HasPrefix(worktreePath, `\`) {
		if absRoot, err := filepath.Abs(worktreePath); err == nil {
			rootDrive, rootRest, rootHasDrive = splitWindowsDrive(absRoot)
		}
	}

	if rootHasDrive {
		if targHasDrive {
			if rootDrive != targDrive {
				return false
			}
			return isWithinSlashRoot(rootRest, targRest, true)
		}
		slashed := strings.ReplaceAll(targetPath, `\`, "/")
		if strings.HasPrefix(slashed, "/") {
			return false
		}
		joined := path.Clean(rootRest + "/" + slashed)
		return isWithinSlashRoot(rootRest, joined, true)
	}
	if targHasDrive {
		return false
	}

	if strings.HasPrefix(worktreePath, "/") && !strings.HasPrefix(worktreePath, "//") {
		slashed := strings.ReplaceAll(targetPath, `\`, "/")
		if strings.HasPrefix(slashed, "//") {
			return false
		}
		cleanRoot := path.Clean(worktreePath)
		var cleanCand string
		if strings.HasPrefix(slashed, "/") {
			cleanCand = path.Clean(slashed)
		} else {
			cleanCand = path.Clean(cleanRoot + "/" + slashed)
		}
		return isWithinSlashRoot(cleanRoot, cleanCand, false)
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
