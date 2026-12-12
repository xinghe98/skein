package office

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	// ErrInvalidWorkspacePath indicates an empty, malformed, or escaping path.
	ErrInvalidWorkspacePath = errors.New("invalid workspace path")
	// ErrPathOutsideWorkspace indicates a path resolves outside the workspace root
	// (either lexically via ".." or through a symlink target).
	ErrPathOutsideWorkspace = errors.New("path escapes workspace root")
	// ErrRestrictedWorkspacePath indicates access to a protected internal path
	// such as ".git/" or ".skein/backups/".
	ErrRestrictedWorkspacePath = errors.New("access to restricted internal workspace path denied")
)

// ResolveWorkspacePath resolves relOrAbs strictly within workspace root.
// It rejects ".." traversal, rejects symlinks escaping root (checking the target
// itself if it exists or its nearest existing ancestor otherwise), and blocks
// protected internal directories (.git/ and .skein/backups/).
func ResolveWorkspacePath(root, relOrAbs string) (absPath, relSlash string, err error) {
	return resolveWorkspacePathInternal(root, relOrAbs, false)
}

func resolveWorkspacePathInternal(root, relOrAbs string, allowInternalBackups bool) (absPath, relSlash string, err error) {
	rootTrim := strings.TrimSpace(root)
	rawTrim := strings.TrimSpace(relOrAbs)
	if rootTrim == "" || rawTrim == "" {
		return "", "", fmt.Errorf("%w: empty root or target path", ErrInvalidWorkspacePath)
	}
	if strings.ContainsRune(rootTrim, 0) || strings.ContainsRune(rawTrim, 0) {
		return "", "", fmt.Errorf("%w: null byte in path", ErrInvalidWorkspacePath)
	}

	absRoot, err := filepath.Abs(rootTrim)
	if err != nil {
		return "", "", fmt.Errorf("%w: resolve root: %v", ErrInvalidWorkspacePath, err)
	}
	evalRoot, err := evalSymlinksNearest(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("%w: eval root symlinks: %v", ErrInvalidWorkspacePath, err)
	}

	var candidate string
	if isAbsOrRootedPath(rawTrim) {
		candidate = filepath.Clean(rawTrim)
	} else {
		normRel := strings.ReplaceAll(rawTrim, `\`, "/")
		// Reject explicit ".." path segments before joining so subtle symlink tricks fail early.
		for _, seg := range strings.Split(normRel, "/") {
			if seg == ".." {
				return "", "", fmt.Errorf("%w: parent traversal in %q", ErrPathOutsideWorkspace, relOrAbs)
			}
		}
		candidate = filepath.Join(absRoot, filepath.FromSlash(normRel))
	}

	// 1. Lexical containment check against absRoot.
	if _, ok := relWithinRoot(absRoot, candidate); !ok {
		return "", "", fmt.Errorf("%w: %q is outside %q", ErrPathOutsideWorkspace, relOrAbs, root)
	}

	// 2. Symlink-resolved containment check against evalRoot.
	resolved, err := evalSymlinksNearest(candidate)
	if err != nil {
		return "", "", fmt.Errorf("%w: eval target symlinks: %v", ErrInvalidWorkspacePath, err)
	}
	relEval, ok := relWithinRoot(evalRoot, resolved)
	if !ok {
		return "", "", fmt.Errorf("%w: symlink target escapes %q", ErrPathOutsideWorkspace, root)
	}

	relSlash = filepath.ToSlash(relEval)
	if relSlash == "." {
		relSlash = ""
	}

	if isRestrictedPath(relSlash, allowInternalBackups) {
		return "", "", fmt.Errorf("%w: %q", ErrRestrictedWorkspacePath, relSlash)
	}

	return resolved, relSlash, nil
}

func isRestrictedPath(relSlash string, allowInternalBackups bool) bool {
	if relSlash == "" {
		return false
	}
	low := strings.ToLower(strings.TrimPrefix(relSlash, "/"))
	parts := strings.Split(low, "/")
	if len(parts) == 0 {
		return false
	}
	if parts[0] == ".git" {
		return true
	}
	if !allowInternalBackups && len(parts) >= 2 && parts[0] == ".skein" && parts[1] == "backups" {
		return true
	}
	return false
}

func evalSymlinksNearest(target string) (string, error) {
	clean := filepath.Clean(target)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		// Fall through to ancestor walk if a non-final component is missing or inaccessible.
		if _, statErr := os.Lstat(clean); statErr == nil {
			return "", err
		}
	}

	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			// Reached filesystem root without finding an existing directory.
			return clean, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolvedParent, err := filepath.EvalSymlinks(cur); err == nil {
			out := resolvedParent
			for i := len(tail) - 1; i >= 0; i-- {
				out = filepath.Join(out, tail[i])
			}
			return filepath.Clean(out), nil
		}
	}
}

func relWithinRoot(root, target string) (string, bool) {
	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	cmpRoot := cleanRoot
	cmpTarget := cleanTarget
	if runtime.GOOS == "windows" {
		cmpRoot = strings.ToLower(cmpRoot)
		cmpTarget = strings.ToLower(cmpTarget)
	}
	relCmp, err := filepath.Rel(cmpRoot, cmpTarget)
	if err != nil {
		return "", false
	}
	if relCmp == ".." || strings.HasPrefix(relCmp, ".."+string(filepath.Separator)) {
		return "", false
	}
	// Preserve original filename casing when computing the returned relative path.
	if runtime.GOOS == "windows" {
		if relOrig, err := filepath.Rel(cleanRoot, cleanTarget); err == nil &&
			relOrig != ".." && !strings.HasPrefix(relOrig, ".."+string(filepath.Separator)) {
			return relOrig, true
		}
	}
	return relCmp, true
}

func isAbsOrRootedPath(p string) bool {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return true
	}
	if len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' {
		return true
	}
	return false
}
