package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	binaryProbeLimit          = 8000
	maxUntrackedTextDiffBytes = 512 * 1024      // 512 KiB max untracked file read for inline diff
	maxWorktreePatchBytes     = 2 * 1024 * 1024 // 2 MiB max unified patch payload per worktree diff
)

// Diff produces a complete unified git patch covering staged + unstaged tracked changes
// and non-binary, non-ignored untracked files in worktreePath.
func (m *Manager) Diff(ctx context.Context, worktreePath string) (protocol.DiffUpdatedPayload, error) {
	return m.diffChecked(ctx, worktreePath, false)
}

func (m *Manager) diffChecked(ctx context.Context, worktreePath string, skipTopLevelCheck bool) (protocol.DiffUpdatedPayload, error) {
	if strings.TrimSpace(worktreePath) == "" {
		return protocol.DiffUpdatedPayload{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "worktreePath is required", nil)
	}
	if !skipTopLevelCheck {
		if _, _, err := m.runGit(ctx, worktreePath, "", "rev-parse", "--show-toplevel"); err != nil {
			return protocol.DiffUpdatedPayload{}, mapWorktreeGitErr(worktreePath, err)
		}
	}

	var patchBuf strings.Builder
	var files []protocol.DiffFileStat

	hasHead := true
	if _, _, err := m.runGit(ctx, worktreePath, "", "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		hasHead = false
	}

	var trackedPatch string
	var err error
	if hasHead {
		trackedPatch, _, err = m.runGit(ctx, worktreePath, "", "diff", "HEAD", "--no-ext-diff", "--no-textconv", "--unified=3", "-M")
	} else {
		trackedPatch, _, err = m.runGit(ctx, worktreePath, "", "diff", "--cached", "--no-ext-diff", "--no-textconv", "--unified=3", "-M")
	}
	if err != nil {
		return protocol.DiffUpdatedPayload{}, mapWorktreeGitErr(worktreePath, err)
	}

	if trackedPatch != "" {
		patchBuf.WriteString(trackedPatch)
		if !strings.HasSuffix(trackedPatch, "\n") {
			patchBuf.WriteByte('\n')
		}
		files = append(files, parseUnifiedPatchStats(trackedPatch)...)
	}

	untrackedOut, _, err := m.runGit(ctx, worktreePath, "", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return protocol.DiffUpdatedPayload{}, mapWorktreeGitErr(worktreePath, err)
	}

	var untrackedPaths []string
	for _, p := range strings.Split(untrackedOut, "\x00") {
		if p == "" {
			continue
		}
		untrackedPaths = append(untrackedPaths, p)
	}
	sort.Strings(untrackedPaths)

	for _, rel := range untrackedPaths {
		slashPath := normalizeSlash(rel)
		if isSkippedWorkspaceRelPath(slashPath) {
			continue
		}
		fullPath := filepath.Join(worktreePath, filepath.FromSlash(slashPath))
		info, lstatErr := os.Lstat(fullPath)
		if lstatErr != nil || info.IsDir() {
			continue
		}

		modTime := info.ModTime().UTC()
		var data []byte
		if info.Mode()&os.ModeSymlink != 0 {
			target, linkErr := os.Readlink(fullPath)
			if linkErr != nil {
				continue
			}
			data = []byte(target)
			if isBinaryData(data) {
				files = append(files, protocol.DiffFileStat{
					Path:       slashPath,
					Status:     "A",
					Binary:     true,
					SizeBytes:  info.Size(),
					MimeType:   protocol.DetectMimeTypeByPath(slashPath),
					ModifiedAt: &modTime,
					Category:   protocol.ClassifyArtifactCategory(slashPath),
				})
				continue
			}
		} else {
			if protocol.IsSystemOpenPreferredExt(slashPath) || info.Size() > maxUntrackedTextDiffBytes {
				files = append(files, protocol.DiffFileStat{
					Path:       slashPath,
					Status:     "A",
					Binary:     true,
					SizeBytes:  info.Size(),
					MimeType:   protocol.DetectMimeTypeByPath(slashPath),
					ModifiedAt: &modTime,
					Category:   protocol.ClassifyArtifactCategory(slashPath),
				})
				continue
			}
			var binary bool
			data, binary, err = readUntrackedTextFile(fullPath)
			if err != nil {
				continue
			}
			if binary {
				files = append(files, protocol.DiffFileStat{
					Path:       slashPath,
					Status:     "A",
					Binary:     true,
					SizeBytes:  info.Size(),
					MimeType:   protocol.DetectMimeTypeByPath(slashPath),
					ModifiedAt: &modTime,
					Category:   protocol.ClassifyArtifactCategory(slashPath),
				})
				continue
			}
		}

		section, stat := formatUntrackedPatch(slashPath, data)
		stat.SizeBytes = info.Size()
		stat.MimeType = protocol.DetectMimeTypeByPath(slashPath)
		stat.ModifiedAt = &modTime
		stat.Category = protocol.ClassifyArtifactCategory(slashPath)
		patchBuf.WriteString(section)
		files = append(files, stat)
	}

	// Enrich tracked and untracked files with MIME, category, disk size, and modification time.
	for i := range files {
		if !files[i].Binary && protocol.IsSystemOpenPreferredExt(files[i].Path) {
			files[i].Binary = true
		}
		if files[i].MimeType == "" {
			files[i].MimeType = protocol.DetectMimeTypeByPath(files[i].Path)
		}
		if files[i].Category == "" {
			files[i].Category = protocol.ClassifyArtifactCategory(files[i].Path)
		}
		if files[i].Status != "D" && files[i].ModifiedAt == nil {
			fullPath := filepath.Join(worktreePath, filepath.FromSlash(files[i].Path))
			if st, statErr := os.Stat(fullPath); statErr == nil && !st.IsDir() {
				files[i].SizeBytes = st.Size()
				mt := st.ModTime().UTC()
				files[i].ModifiedAt = &mt
			}
		}
	}

	var totalAdd, totalDel int
	for _, f := range files {
		totalAdd += f.Additions
		totalDel += f.Deletions
	}

	return protocol.DiffUpdatedPayload{
		WorktreeID:     worktreeID(worktreePath),
		Patch:          boundWorktreePatch(patchBuf.String(), maxWorktreePatchBytes),
		Files:          files,
		TotalAdditions: totalAdd,
		TotalDeletions: totalDel,
	}, nil
}

// ApplyPatchHunk applies (or reverses when reverse=true) a unified patch hunk in worktreePath.
func (m *Manager) ApplyPatchHunk(ctx context.Context, worktreePath, unifiedPatch string, reverse bool) error {
	if strings.TrimSpace(worktreePath) == "" || strings.TrimSpace(unifiedPatch) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "worktreePath and unifiedPatch are required", nil)
	}
	if _, _, err := m.runGit(ctx, worktreePath, "", "rev-parse", "--show-toplevel"); err != nil {
		return mapWorktreeGitErr(worktreePath, err)
	}

	if !strings.HasSuffix(unifiedPatch, "\n") {
		unifiedPatch += "\n"
	}

	args := []string{"apply", "--recount", "--unidiff-zero"}
	if reverse {
		args = append(args, "-R")
	}
	if _, stderr, err := m.runGit(ctx, worktreePath, unifiedPatch, args...); err != nil {
		reason := strings.TrimSpace(stderr)
		if reason == "" {
			reason = err.Error()
		}
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "failed to apply patch hunk", map[string]any{
			"worktree_path": worktreePath,
			"reverse":       reverse,
			"reason":        reason,
		})
	}
	return nil
}

func readUntrackedTextFile(fullPath string) ([]byte, bool, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	var probe [binaryProbeLimit]byte
	n, readErr := io.ReadFull(f, probe[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return nil, false, readErr
	}
	prefix := probe[:n]
	if isBinaryData(prefix) {
		return nil, true, nil
	}
	if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
		out := make([]byte, n)
		copy(out, prefix)
		return out, false, nil
	}

	remainingBudget := int64(maxUntrackedTextDiffBytes - n)
	if remainingBudget < 0 {
		remainingBudget = 0
	}
	rest, err := io.ReadAll(io.LimitReader(f, remainingBudget+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(rest)) > remainingBudget {
		// Oversized untracked file: surface in changed-files list as binary/large without slurping into patch.
		return nil, true, nil
	}
	data := make([]byte, n+len(rest))
	copy(data, prefix)
	copy(data[n:], rest)
	return data, false, nil
}

func boundWorktreePatch(patch string, maxBytes int) string {
	if maxBytes <= 0 || len(patch) <= maxBytes {
		return patch
	}
	cut := maxBytes
	for cut > 0 && (patch[cut]&0xC0) == 0x80 {
		cut--
	}
	if nl := strings.LastIndexByte(patch[:cut], '\n'); nl > 0 {
		cut = nl + 1
	}
	omitted := len(patch) - cut
	return patch[:cut] + fmt.Sprintf("... (diff patch truncated; %d bytes omitted)\n", omitted)
}

func isBinaryData(data []byte) bool {
	limit := len(data)
	if limit > binaryProbeLimit {
		limit = binaryProbeLimit
	}
	return bytes.IndexByte(data[:limit], 0) >= 0
}

func formatUntrackedPatch(slashPath string, data []byte) (string, protocol.DiffFileStat) {
	var buf strings.Builder
	fmt.Fprintf(&buf, "diff --git a/%s b/%s\n", slashPath, slashPath)
	buf.WriteString("new file mode 100644\n")
	buf.WriteString("--- /dev/null\n")
	fmt.Fprintf(&buf, "+++ b/%s\n", slashPath)

	stat := protocol.DiffFileStat{
		Path:   slashPath,
		Status: "A",
	}
	if len(data) == 0 {
		return buf.String(), stat
	}

	hasTrailingNewline := data[len(data)-1] == '\n'
	content := string(data)
	if hasTrailingNewline {
		content = content[:len(content)-1]
	}
	lines := strings.Split(content, "\n")
	lineCount := len(lines)

	fmt.Fprintf(&buf, "@@ -0,0 +1,%d @@\n", lineCount)
	for _, line := range lines {
		buf.WriteByte('+')
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	if !hasTrailingNewline {
		buf.WriteString("\\ No newline at end of file\n")
	}

	stat.Additions = lineCount
	return buf.String(), stat
}

func parseUnifiedPatchStats(patch string) []protocol.DiffFileStat {
	if patch == "" {
		return nil
	}
	lines := strings.Split(patch, "\n")

	var stats []protocol.DiffFileStat
	var cur *protocol.DiffFileStat
	var headerOld, headerNew string
	inHunk := false
	oldRem, newRem := 0, 0

	flush := func() {
		if cur == nil {
			return
		}
		if cur.Status == "" {
			cur.Status = "M"
		}
		switch cur.Status {
		case "D":
			if cur.Path == "" {
				cur.Path = headerOld
			}
			cur.OldPath = ""
		case "R":
			if cur.OldPath == "" {
				cur.OldPath = headerOld
			}
			if cur.Path == "" {
				cur.Path = headerNew
			}
		case "A":
			if cur.Path == "" {
				cur.Path = headerNew
			}
			cur.OldPath = ""
		default:
			if cur.Path == "" {
				cur.Path = headerNew
			}
			if cur.Path == "" {
				cur.Path = headerOld
			}
			cur.OldPath = ""
		}
		cur.Path = normalizeSlash(cur.Path)
		if cur.OldPath != "" {
			cur.OldPath = normalizeSlash(cur.OldPath)
		}
		stats = append(stats, *cur)
		cur = nil
		headerOld, headerNew = "", ""
		inHunk = false
		oldRem, newRem = 0, 0
	}

	for _, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")

		if inHunk && (oldRem > 0 || newRem > 0) {
			if len(line) > 0 {
				switch line[0] {
				case '+':
					cur.Additions++
					if newRem > 0 {
						newRem--
					}
					continue
				case '-':
					cur.Deletions++
					if oldRem > 0 {
						oldRem--
					}
					continue
				case ' ':
					if oldRem > 0 {
						oldRem--
					}
					if newRem > 0 {
						newRem--
					}
					continue
				case '\\':
					continue
				}
			} else {
				// Empty line inside hunk corresponds to blank context line when trailing space was stripped.
				if oldRem > 0 {
					oldRem--
				}
				if newRem > 0 {
					newRem--
				}
				continue
			}
			inHunk = false
		}

		if strings.HasPrefix(line, "diff --git ") {
			flush()
			cur = &protocol.DiffFileStat{}
			headerOld, headerNew = parseDiffGitHeader(line)
			continue
		}

		if cur == nil {
			continue
		}

		if strings.HasPrefix(line, "@@ ") {
			if oc, nc, ok := parseHunkHeader(line); ok {
				oldRem = oc
				newRem = nc
				inHunk = oldRem > 0 || newRem > 0
			}
			continue
		}

		switch {
		case strings.HasPrefix(line, "new file mode "):
			cur.Status = "A"
		case strings.HasPrefix(line, "deleted file mode "):
			cur.Status = "D"
		case strings.HasPrefix(line, "rename from "):
			cur.Status = "R"
			cur.OldPath = strings.TrimPrefix(line, "rename from ")
		case strings.HasPrefix(line, "rename to "):
			cur.Status = "R"
			cur.Path = strings.TrimPrefix(line, "rename to ")
		case strings.HasPrefix(line, "Binary files ") && strings.HasSuffix(line, " differ"):
			cur.Binary = true
		case line == "GIT binary patch":
			cur.Binary = true
		case strings.HasPrefix(line, "--- a/"):
			headerOld = strings.TrimPrefix(line, "--- a/")
		case strings.HasPrefix(line, "+++ b/"):
			headerNew = strings.TrimPrefix(line, "+++ b/")
		}
	}
	flush()
	return stats
}

func parseDiffGitHeader(line string) (oldPath, newPath string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	if strings.HasPrefix(rest, "a/") {
		body := rest[2:]
		if len(body) >= 3 && (len(body)-3)%2 == 0 {
			half := (len(body) - 3) / 2
			if body[half:half+3] == " b/" && body[:half] == body[half+3:] {
				p := body[:half]
				return p, p
			}
		}
	}
	if idx := strings.Index(rest, " b/"); idx > 0 {
		p1 := strings.TrimPrefix(rest[:idx], "a/")
		p2 := rest[idx+3:]
		return p1, p2
	}
	return "", ""
}

func parseHunkHeader(line string) (oldCount, newCount int, ok bool) {
	rest, found := strings.CutPrefix(line, "@@ ")
	if !found {
		return 0, 0, false
	}
	header, _, found := strings.Cut(rest, " @@")
	if !found {
		return 0, 0, false
	}
	parts := strings.Fields(header)
	if len(parts) < 2 {
		return 0, 0, false
	}
	oc, ok1 := parseHunkRangeCount(parts[0], '-')
	nc, ok2 := parseHunkRangeCount(parts[1], '+')
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return oc, nc, true
}

func parseHunkRangeCount(token string, prefix byte) (int, bool) {
	if len(token) == 0 || token[0] != prefix {
		return 0, false
	}
	body := token[1:]
	if _, after, hasComma := strings.Cut(body, ","); hasComma {
		n, err := strconv.Atoi(after)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 1, true
}
