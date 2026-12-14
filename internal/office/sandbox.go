package office

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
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

func normalizeReadablePathInput(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty target path", ErrInvalidWorkspacePath)
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", fmt.Errorf("%w: null byte in path", ErrInvalidWorkspacePath)
	}
	if norm, ok := protocol.NormalizeImageReferenceURL(trimmed); ok {
		return norm, nil
	}
	return "", fmt.Errorf("%w: unsupported path or URI %q", ErrInvalidWorkspacePath, raw)
}

func isReadableImageFileExt(p string) bool {
	if protocol.IsPreviewableImageExt(p) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")))
	return ext == ".svg"
}

func isReadableMarkdownArtifactExt(p string) bool {
	ext := strings.ToLower(filepath.Ext(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")))
	switch ext {
	case ".md", ".markdown", ".mdx", ".txt":
		return true
	default:
		return false
	}
}

func allowedAgentArtifactRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "antigravity", "brain"),
	}
}

func hasParentTraversalSegment(slashPath string) bool {
	for _, seg := range strings.Split(strings.ReplaceAll(slashPath, `\`, "/"), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isRestrictedAgentArtifactRel(relSlash string) bool {
	low := strings.ToLower(strings.TrimPrefix(relSlash, "/"))
	for _, seg := range strings.Split(low, "/") {
		if seg == ".system_generated" || seg == ".git" {
			return true
		}
	}
	return false
}

// ResolveAgentArtifactPreviewPath resolves an absolute path pointing inside a
// known local agent artifact directory (~/.gemini/antigravity-cli/brain/ or
// ~/.gemini/antigravity/brain/) for read-only image or Markdown preview.
// Non-artifact paths, traversal segments, symlinks escaping the artifact root,
// internal .system_generated paths, and non-previewable file extensions are
// strictly rejected.
func ResolveAgentArtifactPreviewPath(relOrAbs string, allowMarkdown bool) (absPath, displaySlash string, err error) {
	norm, err := normalizeReadablePathInput(relOrAbs)
	if err != nil {
		return "", "", err
	}
	if hasParentTraversalSegment(norm) {
		return "", "", fmt.Errorf("%w: parent traversal in %q", ErrPathOutsideWorkspace, relOrAbs)
	}
	if !isAbsOrRootedPath(norm) {
		return "", "", fmt.Errorf("%w: agent artifact path must be absolute: %q", ErrPathOutsideWorkspace, relOrAbs)
	}
	allowedExt := isReadableImageFileExt(norm) || (allowMarkdown && isReadableMarkdownArtifactExt(norm))
	if !allowedExt {
		return "", "", fmt.Errorf("%w: non-previewable artifact extension in %q", ErrPathOutsideWorkspace, relOrAbs)
	}

	candidate := filepath.Clean(filepath.FromSlash(norm))
	roots := allowedAgentArtifactRoots()
	for _, brainRoot := range roots {
		absBrain, absErr := filepath.Abs(brainRoot)
		if absErr != nil {
			continue
		}
		if _, ok := relWithinRoot(absBrain, candidate); !ok {
			continue
		}
		evalBrain, evalRootErr := evalSymlinksNearest(absBrain)
		if evalRootErr != nil {
			continue
		}
		resolved, evalErr := evalSymlinksNearest(candidate)
		if evalErr != nil {
			return "", "", fmt.Errorf("%w: eval artifact symlinks: %v", ErrInvalidWorkspacePath, evalErr)
		}
		relEval, ok := relWithinRoot(evalBrain, resolved)
		if !ok {
			return "", "", fmt.Errorf("%w: artifact symlink escapes allowed root", ErrPathOutsideWorkspace)
		}
		relSlash := filepath.ToSlash(relEval)
		if relSlash == "" || relSlash == "." || isRestrictedAgentArtifactRel(relSlash) {
			return "", "", fmt.Errorf("%w: restricted agent artifact path %q", ErrRestrictedWorkspacePath, relSlash)
		}
		return resolved, filepath.ToSlash(resolved), nil
	}
	return "", "", fmt.Errorf("%w: %q is outside workspace and allowed agent artifact roots", ErrPathOutsideWorkspace, relOrAbs)
}

// ResolveReadablePreviewPath resolves a path for read-only file/table/image
// preview: first strictly inside workspaceRoot via ResolveWorkspacePath (for
// any workspace file), and if the path is outside workspaceRoot, falling back
// to ResolveAgentArtifactPreviewPath (strictly inside known agent artifact
// brain roots, previewable image extensions and optionally Markdown/text).
func ResolveReadablePreviewPath(workspaceRoot, relOrAbs string, allowMarkdown bool) (absPath, displaySlash string, isWorkspace bool, err error) {
	trimmed := strings.TrimSpace(relOrAbs)
	if trimmed == "" {
		return "", "", false, fmt.Errorf("%w: empty target path", ErrInvalidWorkspacePath)
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", "", false, fmt.Errorf("%w: null byte in path", ErrInvalidWorkspacePath)
	}

	candidateInput := trimmed
	if strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		norm, ok := protocol.NormalizeImageReferenceURL(trimmed)
		if !ok {
			return "", "", false, fmt.Errorf("%w: invalid file URI %q", ErrInvalidWorkspacePath, relOrAbs)
		}
		candidateInput = filepath.FromSlash(norm)
	} else if len(trimmed) >= 3 && trimmed[0] == '/' &&
		((trimmed[1] >= 'a' && trimmed[1] <= 'z') || (trimmed[1] >= 'A' && trimmed[1] <= 'Z')) &&
		trimmed[2] == ':' && (len(trimmed) == 3 || trimmed[3] == '/' || trimmed[3] == '\\') {
		candidateInput = filepath.FromSlash(trimmed[1:])
	}

	var wsErr error
	if strings.TrimSpace(workspaceRoot) != "" {
		var relSlash string
		absPath, relSlash, wsErr = ResolveWorkspacePath(workspaceRoot, candidateInput)
		if wsErr == nil {
			if relSlash == "" {
				return "", "", false, fmt.Errorf("%w: path references workspace directory", ErrInvalidWorkspacePath)
			}
			return absPath, relSlash, true, nil
		}
		if errors.Is(wsErr, ErrRestrictedWorkspacePath) {
			return "", "", false, wsErr
		}
	}

	if wsErr == nil || errors.Is(wsErr, ErrPathOutsideWorkspace) {
		if absArt, dispArt, artErr := ResolveAgentArtifactPreviewPath(candidateInput, allowMarkdown); artErr == nil {
			return absArt, dispArt, false, nil
		}
	}
	if wsErr != nil {
		return "", "", false, wsErr
	}
	return "", "", false, fmt.Errorf("%w: %q is outside workspace root", ErrPathOutsideWorkspace, relOrAbs)
}

// ResolveReadableImagePath resolves a path for read-only image rendering:
// first strictly within workspaceRoot via ResolveWorkspacePath, and on an
// outside-workspace absolute path falling back to ResolveAgentArtifactPreviewPath
// (previewable image extensions strictly inside known agent brain roots).
func ResolveReadableImagePath(workspaceRoot, relOrAbs string) (absPath, displaySlash string, isWorkspace bool, err error) {
	norm, err := normalizeReadablePathInput(relOrAbs)
	if err != nil {
		return "", "", false, err
	}
	if hasParentTraversalSegment(norm) {
		return "", "", false, fmt.Errorf("%w: parent traversal in %q", ErrPathOutsideWorkspace, relOrAbs)
	}
	return ResolveReadablePreviewPath(workspaceRoot, filepath.FromSlash(norm), false)
}
