package daemon

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultBrowseProjectDirsLimit = 300
	maxBrowseProjectDirsLimit     = 1000
)

var commonProjectShortcutNames = []string{
	"Desktop",
	"Documents",
	"Projects",
	"Developer",
	"Code",
	"repos",
}

func (s *Server) handleProjectBrowseDirs(
	ctx context.Context,
	params protocol.BrowseProjectDirsParams,
) (protocol.BrowseProjectDirsResult, error) {
	if ctx != nil && ctx.Err() != nil {
		return protocol.BrowseProjectDirsResult{}, ctx.Err()
	}

	limit := params.Limit
	if limit <= 0 {
		limit = defaultBrowseProjectDirsLimit
	} else if limit > maxBrowseProjectDirsLimit {
		limit = maxBrowseProjectDirsLimit
	}

	homePath := ""
	if h, err := os.UserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
		homePath = filepath.Clean(strings.TrimSpace(h))
	}

	roots := buildProjectBrowseRoots(homePath)

	rawTarget := strings.TrimSpace(params.Path)
	target := rawTarget
	if target == "" {
		switch {
		case homePath != "":
			target = homePath
		default:
			if wd, err := os.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
				target = wd
			} else if len(roots) > 0 {
				target = roots[0].Path
			} else {
				target = string(filepath.Separator)
			}
		}
	} else {
		target = expandBrowseHomePrefix(target, homePath)
	}

	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	target = filepath.Clean(target)

	info, err := os.Stat(target)
	if err != nil {
		return protocol.BrowseProjectDirsResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrProjectNotFound,
			"directory not found",
			map[string]any{
				"path":   target,
				"reason": err.Error(),
			},
		)
	}
	if !info.IsDir() {
		return protocol.BrowseProjectDirsResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"path is not a directory",
			map[string]any{
				"path": target,
			},
		)
	}

	dirEntries, err := os.ReadDir(target)
	if err != nil {
		code := protocol.CodeInvalidParams
		if os.IsPermission(err) {
			code = protocol.CodePolicyViolation
		}
		return protocol.BrowseProjectDirsResult{}, protocol.NewRPCError(
			code,
			protocol.ErrInvalidParams,
			"directory is not readable",
			map[string]any{
				"path":   target,
				"reason": err.Error(),
			},
		)
	}

	queryLower := strings.ToLower(strings.TrimSpace(params.Query))
	type candidate struct {
		name     string
		lower    string
		fullPath string
		isHidden bool
	}
	candidates := make([]candidate, 0, len(dirEntries))
	for _, de := range dirEntries {
		if ctx != nil && ctx.Err() != nil {
			return protocol.BrowseProjectDirsResult{}, ctx.Err()
		}
		name := de.Name()
		if name == "" || name == "." || name == ".." {
			continue
		}
		fullPath := filepath.Join(target, name)
		isDir := de.IsDir()
		if !isDir && de.Type()&os.ModeSymlink != 0 {
			if targetInfo, statErr := os.Stat(fullPath); statErr == nil && targetInfo.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		hidden := isBrowseDirHidden(fullPath, name)
		if hidden && !params.IncludeHidden {
			continue
		}
		lower := strings.ToLower(name)
		if queryLower != "" && !strings.Contains(lower, queryLower) {
			continue
		}
		candidates = append(candidates, candidate{
			name:     name,
			lower:    lower,
			fullPath: fullPath,
			isHidden: hidden,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].isHidden != candidates[j].isHidden {
			return !candidates[i].isHidden
		}
		if candidates[i].lower != candidates[j].lower {
			return candidates[i].lower < candidates[j].lower
		}
		return candidates[i].name < candidates[j].name
	})

	truncated := false
	if len(candidates) > limit {
		candidates = candidates[:limit]
		truncated = true
	}

	entries := make([]protocol.ProjectDirEntry, len(candidates))
	for i, c := range candidates {
		isGit := false
		if _, statErr := os.Stat(filepath.Join(c.fullPath, ".git")); statErr == nil {
			isGit = true
		}
		entries[i] = protocol.ProjectDirEntry{
			Name:     c.name,
			Path:     c.fullPath,
			IsGit:    isGit,
			IsHidden: c.isHidden,
		}
	}

	parent := filepath.Dir(target)
	if parent == target {
		parent = ""
	}
	if roots == nil {
		roots = []protocol.ProjectBrowseRoot{}
	}

	return protocol.BrowseProjectDirsResult{
		Path:       target,
		ParentPath: parent,
		PathSep:    string(filepath.Separator),
		HomePath:   homePath,
		Roots:      roots,
		Entries:    entries,
		Truncated:  truncated,
	}, nil
}

func expandBrowseHomePrefix(raw, homePath string) string {
	if homePath == "" {
		return raw
	}
	if raw == "~" {
		return homePath
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		return filepath.Join(homePath, raw[2:])
	}
	return raw
}

func buildProjectBrowseRoots(homePath string) []protocol.ProjectBrowseRoot {
	roots := make([]protocol.ProjectBrowseRoot, 0, 12)
	seen := make(map[string]bool, 12)
	addRoot := func(label, p, kind string) {
		clean := filepath.Clean(p)
		key := normalizeComparePath(clean)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, protocol.ProjectBrowseRoot{
			Label: label,
			Path:  clean,
			Kind:  kind,
		})
	}

	if homePath != "" {
		if info, err := os.Stat(homePath); err == nil && info.IsDir() {
			addRoot("Home", homePath, protocol.ProjectBrowseRootHome)
			for _, sub := range commonProjectShortcutNames {
				p := filepath.Join(homePath, sub)
				if subInfo, subErr := os.Stat(p); subErr == nil && subInfo.IsDir() {
					addRoot(sub, p, protocol.ProjectBrowseRootShortcut)
				}
			}
		}
	}

	for _, r := range platformProjectBrowseRoots() {
		addRoot(r.Label, r.Path, r.Kind)
	}
	return roots
}
