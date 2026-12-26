package worktree

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultListFilesLimit = 200
	maxListFilesLimit     = 2000
	maxWalkVisitedFiles   = 5000
)

var skipWalkDirs = map[string]bool{
	".git":                 true,
	".skein":               true,
	".gradle":              true,
	".kotlin":              true,
	".idea":                true,
	".vscode":              true,
	"node_modules":         true,
	"vendor":               true,
	".next":                true,
	".nuxt":                true,
	".svelte-kit":          true,
	".turbo":               true,
	"dist":                 true,
	"build":                true,
	"out":                  true,
	"target":               true,
	".venv":                true,
	"venv":                 true,
	"__pycache__":          true,
	".pytest_cache":        true,
	".mypy_cache":          true,
	".tox":                 true,
	".cache":               true,
	"coverage":             true,
	"pods":                 true,
	"deriveddata":          true,
	"cmakefiles":           true,
	".externalnativebuild": true,
	".cxx":                 true,
}

func isSkippedWalkDir(name string) bool {
	return skipWalkDirs[strings.ToLower(strings.TrimSpace(name))]
}

func isSkippedWorkspaceFileName(name string) bool {
	if strings.HasPrefix(name, "~$") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(name), ".~lock.")
}

func isSkippedWorkspaceRelPath(normSlash string) bool {
	trimmed := strings.TrimPrefix(normSlash, "/")
	if trimmed == "" {
		return false
	}
	firstSeg, _, _ := strings.Cut(trimmed, "/")
	if strings.EqualFold(firstSeg, ".skein") || strings.EqualFold(firstSeg, ".git") {
		return true
	}
	return isSkippedWorkspaceFileName(path.Base(trimmed))
}

const (
	matchRankBasenamePrefix = 0
	matchRankSegmentStart   = 1
	matchRankSubstring      = 2
	matchRankSubsequence    = 3
)

type rankedFile struct {
	path string
	rank int
}

// ListFiles enumerates relative slash-normalized file paths under dir for @ file-mention
// autocomplete, using `git ls-files` as the primary source and falling back to a bounded
// filesystem walk for non-git directories.
func (m *Manager) ListFiles(ctx context.Context, dir, query string, limit int) (files []string, truncated bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(dir) == "" {
		return nil, false, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "dir is required", nil)
	}
	info, statErr := os.Stat(dir)
	if statErr != nil {
		return nil, false, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "working directory does not exist", map[string]any{
			"path":   dir,
			"reason": statErr.Error(),
		})
	}
	if !info.IsDir() {
		return nil, false, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path is not a directory", map[string]any{
			"path": dir,
		})
	}

	if limit <= 0 {
		limit = defaultListFilesLimit
	} else if limit > maxListFilesLimit {
		limit = maxListFilesLimit
	}

	candidates, walkTruncated, listErr := m.collectWorkspaceFiles(ctx, dir)
	if listErr != nil {
		return nil, false, listErr
	}

	trimmedQuery := strings.TrimSpace(query)
	if trimmedQuery == "" {
		truncated = len(candidates) > limit || walkTruncated
		if len(candidates) > limit {
			// Prioritize non-hidden shallow workspace files when truncating full index fetches
			// so hidden dot-directories cannot starve root and shallow project sources.
			sort.Slice(candidates, func(i, j int) bool {
				hi := hasHiddenDirSegment(candidates[i])
				hj := hasHiddenDirSegment(candidates[j])
				if hi != hj {
					return !hi
				}
				di := strings.Count(candidates[i], "/")
				dj := strings.Count(candidates[j], "/")
				if di != dj {
					return di < dj
				}
				return candidates[i] < candidates[j]
			})
			candidates = candidates[:limit]
		}
		sort.Strings(candidates)
		if candidates == nil {
			candidates = []string{}
		}
		return candidates, truncated, nil
	}

	normQuery := strings.ReplaceAll(trimmedQuery, "\\", "/")
	if stripped := strings.TrimPrefix(normQuery, "./"); stripped != "" {
		normQuery = stripped
	}
	lowerQuery := strings.ToLower(normQuery)

	ranked := make([]rankedFile, 0, min(len(candidates), limit))
	for _, p := range candidates {
		if rank, ok := rankFileMatch(p, lowerQuery); ok {
			ranked = append(ranked, rankedFile{path: p, rank: rank})
		}
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].rank != ranked[j].rank {
			return ranked[i].rank < ranked[j].rank
		}
		if len(ranked[i].path) != len(ranked[j].path) {
			return len(ranked[i].path) < len(ranked[j].path)
		}
		return ranked[i].path < ranked[j].path
	})

	truncated = len(ranked) > limit || walkTruncated
	n := len(ranked)
	if n > limit {
		n = limit
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = ranked[i].path
	}
	return out, truncated, nil
}

func (m *Manager) collectWorkspaceFiles(ctx context.Context, dir string) ([]string, bool, error) {
	out, _, gitErr := m.runGit(ctx, dir, "", "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if gitErr == nil {
		parts := strings.Split(out, "\x00")
		seen := make(map[string]struct{}, len(parts))
		files := make([]string, 0, len(parts))
		for _, raw := range parts {
			if raw == "" {
				continue
			}
			norm := normalizeSlash(raw)
			if norm == "" || norm == "." || isSkippedWorkspaceRelPath(norm) {
				continue
			}
			if _, dup := seen[norm]; dup {
				continue
			}
			seen[norm] = struct{}{}
			files = append(files, norm)
		}
		return files, false, nil
	}

	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	return walkWorkspaceFiles(ctx, dir)
}

func hasHiddenDirSegment(normSlash string) bool {
	for {
		seg, rest, hasSlash := strings.Cut(normSlash, "/")
		if !hasSlash {
			return false
		}
		if strings.HasPrefix(seg, ".") && seg != "." {
			return true
		}
		normSlash = rest
	}
}

func walkWorkspaceFiles(ctx context.Context, dir string) ([]string, bool, error) {
	seen := make(map[string]struct{})
	files := make([]string, 0)
	visited := 0
	walkTruncated := false

	// Breadth-first directory traversal ensures root and shallow workspace files are
	// always indexed before any deep third-party subdirectory can exhaust maxWalkVisitedFiles.
	queue := []string{dir}
	for len(queue) > 0 {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, false, ctxErr
		}
		curDir := queue[0]
		queue = queue[1:]

		entries, err := os.ReadDir(curDir)
		if err != nil {
			if curDir == dir {
				return nil, false, err
			}
			continue
		}

		for _, d := range entries {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, false, ctxErr
			}
			name := d.Name()
			fullPath := filepath.Join(curDir, name)
			if d.IsDir() {
				if !isSkippedWalkDir(name) {
					queue = append(queue, fullPath)
				}
				continue
			}
			if isSkippedWorkspaceFileName(name) {
				continue
			}
			visited++
			if visited > maxWalkVisitedFiles {
				walkTruncated = true
				return files, walkTruncated, nil
			}
			rel, relErr := filepath.Rel(dir, fullPath)
			if relErr != nil {
				continue
			}
			norm := normalizeSlash(rel)
			if norm == "" || norm == "." {
				continue
			}
			if _, dup := seen[norm]; dup {
				continue
			}
			seen[norm] = struct{}{}
			files = append(files, norm)
		}
	}
	return files, walkTruncated, nil
}

func rankFileMatch(normPath, lowerQuery string) (int, bool) {
	lowerPath := strings.ToLower(normPath)
	base := path.Base(lowerPath)
	if strings.HasPrefix(base, lowerQuery) {
		return matchRankBasenamePrefix, true
	}
	if strings.Contains(lowerPath, lowerQuery) {
		if hasSegmentOrWordStartMatch(normPath, lowerPath, lowerQuery) {
			return matchRankSegmentStart, true
		}
		return matchRankSubstring, true
	}
	if isSubsequence(lowerPath, lowerQuery) {
		return matchRankSubsequence, true
	}
	return 0, false
}

func hasSegmentOrWordStartMatch(origPath, lowerPath, lowerQuery string) bool {
	if lowerQuery == "" {
		return true
	}
	searchFrom := 0
	for searchFrom <= len(lowerPath)-len(lowerQuery) {
		idx := strings.Index(lowerPath[searchFrom:], lowerQuery)
		if idx < 0 {
			break
		}
		pos := searchFrom + idx
		if pos == 0 {
			return true
		}
		prev, _ := utf8.DecodeLastRuneInString(lowerPath[:pos])
		if isPathWordSeparator(prev) {
			return true
		}
		_, sz := utf8.DecodeRuneInString(lowerPath[pos:])
		if sz <= 0 {
			sz = 1
		}
		searchFrom = pos + sz
	}

	// Also match CamelCase word boundaries (e.g. "MyBuffer.go" for query "buf").
	origRunes := []rune(origPath)
	qRunes := []rune(lowerQuery)
	if len(qRunes) > len(origRunes) {
		return false
	}
	for i := 1; i <= len(origRunes)-len(qRunes); i++ {
		if unicode.IsUpper(origRunes[i]) && unicode.IsLower(origRunes[i-1]) {
			matched := true
			for j, qr := range qRunes {
				if unicode.ToLower(origRunes[i+j]) != qr {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
	}
	return false
}

func isPathWordSeparator(r rune) bool {
	return r == '/' || r == '_' || r == '-' || r == '.' || unicode.IsSpace(r)
}

func isSubsequence(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	nr, nsz := utf8.DecodeRuneInString(needle)
	nIdx := nsz
	for _, hr := range haystack {
		if hr == nr {
			if nIdx >= len(needle) {
				return true
			}
			nr, nsz = utf8.DecodeRuneInString(needle[nIdx:])
			nIdx += nsz
		}
	}
	return false
}
