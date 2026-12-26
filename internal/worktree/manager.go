package worktree

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

// ErrBranchAlreadyExists is returned by Manager.Create when RequireNewBranch is true
// and refs/heads/<Branch> already exists in the repository.
var ErrBranchAlreadyExists = errors.New("worktree: branch already exists")

// MaxWorktreeLeafLen caps the final directory name component of a worktree path
// to keep deep worktree paths safely within Windows MAX_PATH limits.
const MaxWorktreeLeafLen = 64

// MergeStrategy controls how a feature branch is linearly integrated into the target branch.
type MergeStrategy string

const (
	MergeSquash   MergeStrategy = "squash"
	MergeRebaseFF MergeStrategy = "rebase_ff"
)

// CreateOptions configures creating or checking out a worktree.
type CreateOptions struct {
	RepoRoot         string
	WorktreeDir      string
	Branch           string
	BaseRef          string
	RequireNewBranch bool
}

// ValidateBranchName validates a Git local branch name (without refs/heads/ prefix)
// using fast pure-Go rules that match git-check-ref-format and prevent git option injection.
func ValidateBranchName(name string) error {
	invalid := func(reason string) error {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid git branch name: %s", reason),
			map[string]any{"branch": name, "reason": reason},
		)
	}
	if name == "" || strings.TrimSpace(name) == "" {
		return invalid("branch name must not be empty")
	}
	if name == "@" {
		return invalid("branch name must not be '@'")
	}
	if strings.HasPrefix(name, "-") {
		return invalid("branch name must not start with '-'")
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") {
		return invalid("branch name must not start or end with '/'")
	}
	if strings.Contains(name, "//") {
		return invalid("branch name must not contain '//'")
	}
	if strings.Contains(name, "..") {
		return invalid("branch name must not contain '..'")
	}
	if strings.Contains(name, "@{") {
		return invalid("branch name must not contain '@{'")
	}
	if strings.HasSuffix(name, ".") {
		return invalid("branch name must not end with '.'")
	}
	if strings.HasSuffix(name, ".lock") {
		return invalid("branch name must not end with '.lock'")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return invalid("branch name must not contain whitespace or control characters")
		}
		switch r {
		case '~', '^', ':', '?', '*', '[', '\\':
			return invalid(fmt.Sprintf("branch name contains forbidden character %q", r))
		}
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" {
			return invalid("branch name must not contain empty path segments")
		}
		if strings.HasPrefix(seg, ".") {
			return invalid("branch name path segments must not start with '.'")
		}
		if strings.HasSuffix(seg, ".lock") {
			return invalid("branch name path segments must not end with '.lock'")
		}
	}
	return nil
}

// ValidateBaseRef validates a Git base revision reference (branch, tag, SHA, or simple rev)
// to prevent git option injection and malformed revision arguments.
func ValidateBaseRef(ref string) error {
	invalid := func(reason string) error {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid git base ref: %s", reason),
			map[string]any{"base_ref": ref, "reason": reason},
		)
	}
	if ref == "" || strings.TrimSpace(ref) == "" {
		return invalid("base ref must not be empty")
	}
	if strings.HasPrefix(ref, "-") {
		return invalid("base ref must not start with '-'")
	}
	if strings.Contains(ref, "..") {
		return invalid("base ref must not contain '..'")
	}
	if strings.Contains(ref, "@{") {
		return invalid("base ref must not contain '@{'")
	}
	for _, r := range ref {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return invalid("base ref must not contain whitespace or control characters")
		}
		switch r {
		case '\\', '?', '*', '[':
			return invalid(fmt.Sprintf("base ref contains forbidden character %q", r))
		}
	}
	return nil
}

// ClampWorktreeLeaf enforces MaxWorktreeLeafLen on a worktree directory leaf name.
// When leaf exceeds MaxWorktreeLeafLen bytes, it preserves a valid UTF-8 prefix and
// appends a deterministic 8-hex-char SHA-256 hash suffix of the full leaf name so
// distinct long branch names never collide while staying Windows MAX_PATH-safe.
func ClampWorktreeLeaf(leaf string) string {
	if len(leaf) <= MaxWorktreeLeafLen {
		return leaf
	}
	sum := sha256.Sum256([]byte(leaf))
	suffix := hex.EncodeToString(sum[:4])
	maxPrefixBytes := MaxWorktreeLeafLen - 1 - len(suffix)
	prefix := truncateUTF8Bytes(leaf, maxPrefixBytes)
	prefix = strings.TrimRight(prefix, "-_. ")
	if prefix == "" {
		return "wt-" + suffix
	}
	return prefix + "-" + suffix
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	end := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		end = i
	}
	_, rLen := utf8.DecodeRuneInString(s[end:])
	if end+rLen <= maxBytes {
		return s[:end+rLen]
	}
	return s[:end]
}

func clampWorktreeDirLeaf(worktreeDir string) string {
	parent := filepath.Dir(worktreeDir)
	leaf := filepath.Base(worktreeDir)
	if parent == worktreeDir || leaf == "" || leaf == "." || leaf == ".." || leaf == string(filepath.Separator) {
		return worktreeDir
	}
	clamped := ClampWorktreeLeaf(leaf)
	if clamped == leaf {
		return worktreeDir
	}
	return filepath.Join(parent, clamped)
}

// MergeOptions configures linear branch integration without bare merge commits.
type MergeOptions struct {
	RepoRoot      string
	SourceBranch  string
	TargetBranch  string
	CommitMessage string
	Strategy      MergeStrategy
}

// Manager orchestrates cross-platform Git worktree, diff, patch, and linear merge operations.
type Manager struct {
	GitBinary      string
	OnBeforeRemove func(ctx context.Context, worktreePath string) error
}

// NewManager constructs a worktree Manager using gitBinary (or auto-discovering "git" if empty).
func NewManager(gitBinary string) *Manager {
	return &Manager{
		GitBinary: strings.TrimSpace(gitBinary),
	}
}

// DetectRepo resolves the main Git repository root and default branch for path.
func (m *Manager) DetectRepo(ctx context.Context, path string) (repoRoot, defaultBranch string, err error) {
	if strings.TrimSpace(path) == "" {
		return "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "repository path is empty", nil)
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		return "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "repository path not found", map[string]any{
			"path":   path,
			"reason": statErr.Error(),
		})
	}
	probeDir := path
	if !info.IsDir() {
		probeDir = filepath.Dir(path)
	}

	revOut, _, err := m.runGit(ctx, probeDir, "", "rev-parse", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "path is not inside a git repository", map[string]any{
			"path":   path,
			"reason": gitErrSummary(err),
		})
	}
	rawLines := strings.Split(strings.TrimRight(revOut, "\r\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, rawLine := range rawLines {
		if trimmed := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r")); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) == 0 {
		return "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "path is not inside a git repository", map[string]any{
			"path":   path,
			"reason": "empty rev-parse output",
		})
	}
	toplevel := normalizeOSPath(lines[0])

	// Resolve main repository root even when path is inside a linked worktree or subdirectory.
	repoRoot = toplevel
	commonDir := ""
	if len(lines) >= 2 {
		commonDir = lines[1]
	} else if commonOut, _, commonErr := m.runGit(ctx, probeDir, "", "rev-parse", "--git-common-dir"); commonErr == nil {
		commonDir = strings.TrimSpace(commonOut)
	}
	if commonDir != "" && commonDir != "--git-common-dir" {
		if !filepath.IsAbs(commonDir) {
			commonDir = filepath.Join(probeDir, commonDir)
		}
		commonDir = normalizeOSPath(commonDir)
		if strings.EqualFold(filepath.Base(commonDir), ".git") {
			repoRoot = filepath.Dir(commonDir)
		}
	}

	defaultBranch = m.detectDefaultBranch(ctx, repoRoot)
	return repoRoot, defaultBranch, nil
}

// DetectWorkspace resolves path as either a Git repository (WorkspaceKindGit) or a
// plain local folder workspace (WorkspaceKindFolder) when path is not inside a Git repo.
func (m *Manager) DetectWorkspace(ctx context.Context, path string) (rootPath, defaultBranch string, kind protocol.WorkspaceKind, err error) {
	if strings.TrimSpace(path) == "" {
		return "", "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "workspace path is empty", nil)
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		return "", "", "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "workspace path not found", map[string]any{
			"path":   path,
			"reason": statErr.Error(),
		})
	}
	probeDir := path
	if !info.IsDir() {
		probeDir = filepath.Dir(path)
	}

	if repoRoot, defBranch, repoErr := m.DetectRepo(ctx, probeDir); repoErr == nil {
		return repoRoot, defBranch, protocol.WorkspaceKindGit, nil
	}
	return normalizeOSPath(probeDir), "", protocol.WorkspaceKindFolder, nil
}

// FolderWorktreeID returns the deterministic synthetic worktree ID for a plain folder root.
func FolderWorktreeID(rootPath string) string {
	return worktreeID(rootPath)
}

func (m *Manager) detectDefaultBranch(ctx context.Context, repoRoot string) string {
	if out, _, err := m.runGit(ctx, repoRoot, "", "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		ref := strings.TrimSpace(out)
		if trimmed, ok := strings.CutPrefix(ref, "origin/"); ok && trimmed != "" {
			return trimmed
		}
		if ref != "" {
			return ref
		}
	}

	if _, _, err := m.runGit(ctx, repoRoot, "", "show-ref", "--verify", "--quiet", "refs/heads/main"); err == nil {
		return "main"
	}
	if _, _, err := m.runGit(ctx, repoRoot, "", "show-ref", "--verify", "--quiet", "refs/heads/master"); err == nil {
		return "master"
	}

	if out, _, err := m.runGit(ctx, repoRoot, "", "symbolic-ref", "--short", "HEAD"); err == nil {
		if b := strings.TrimSpace(out); b != "" {
			return b
		}
	}

	if out, _, err := m.runGit(ctx, repoRoot, "", "for-each-ref", "--format=%(refname:short)", "refs/heads/"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if b := strings.TrimSpace(line); b != "" {
				return b
			}
		}
	}

	return "main"
}

type porcelainWorktree struct {
	path       string
	headCommit string
	branch     string
	detached   bool
	bare       bool
}

func (m *Manager) listPorcelain(ctx context.Context, repoRoot string) ([]porcelainWorktree, error) {
	out, _, err := m.runGit(ctx, repoRoot, "", "worktree", "list", "--porcelain")
	if err != nil {
		return nil, mapRepoGitErr(repoRoot, err)
	}

	var entries []porcelainWorktree
	var cur *porcelainWorktree
	flush := func() {
		if cur != nil && cur.path != "" {
			entries = append(entries, *cur)
		}
		cur = nil
	}

	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			flush()
			continue
		}
		if rest, ok := strings.CutPrefix(line, "worktree "); ok {
			flush()
			cur = &porcelainWorktree{
				path: normalizeOSPath(rest),
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "HEAD "):
			cur.headCommit = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			cur.branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "detached":
			cur.detached = true
		case line == "bare":
			cur.bare = true
		}
	}
	flush()
	return entries, nil
}

// List parses `git worktree list --porcelain` and populates status/diff statistics for each worktree.
func (m *Manager) List(ctx context.Context, repoRoot string) ([]protocol.WorktreeInfo, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "repoRoot is required", nil)
	}

	entries, err := m.listPorcelain(ctx, repoRoot)
	if err != nil {
		return nil, err
	}

	type indexedWorktree struct {
		entry  porcelainWorktree
		isMain bool
	}
	workEntries := make([]indexedWorktree, 0, len(entries))
	for i, e := range entries {
		if e.bare {
			continue
		}
		workEntries = append(workEntries, indexedWorktree{
			entry:  e,
			isMain: i == 0,
		})
	}

	result := make([]protocol.WorktreeInfo, len(workEntries))
	probeOne := func(idx int, item indexedWorktree) {
		e := item.entry
		wt := protocol.WorktreeInfo{
			ID:         worktreeID(e.path),
			Name:       filepath.Base(e.path),
			Path:       e.path,
			Branch:     e.branch,
			HeadCommit: e.headCommit,
			IsMain:     item.isMain,
			UpdatedAt:  time.Now().UTC(),
		}

		if info, statErr := os.Stat(e.path); statErr == nil && info.IsDir() {
			wt.UpdatedAt = info.ModTime().UTC()
			probeCtx, probeCancel := context.WithTimeout(ctx, 3*time.Second)
			dirty, dirtyErr := m.isWorktreeDirty(probeCtx, e.path)
			if dirtyErr == nil {
				wt.Dirty = dirty
			}
			if (dirty || dirtyErr != nil) && probeCtx.Err() == nil {
				if diffPayload, diffErr := m.diffChecked(probeCtx, e.path, true); diffErr == nil {
					wt.Additions = diffPayload.TotalAdditions
					wt.Deletions = diffPayload.TotalDeletions
					wt.ChangedFiles = len(diffPayload.Files)
				}
			}
			probeCancel()
		}

		result[idx] = wt
	}

	if len(workEntries) <= 1 {
		for idx, item := range workEntries {
			probeOne(idx, item)
		}
		return result, nil
	}

	const maxWorktreeProbeConcurrency = 4
	sem := make(chan struct{}, min(maxWorktreeProbeConcurrency, len(workEntries)))
	var wg sync.WaitGroup
	for idx, item := range workEntries {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, it indexedWorktree) {
			defer wg.Done()
			defer func() { <-sem }()
			probeOne(i, it)
		}(idx, item)
	}
	wg.Wait()
	return result, nil
}

// ListBranches enumerates local Git branches for repoRoot, tagging the main worktree's
// current branch, the repository default branch, and any worktree checking out each branch.
// Results are deduplicated and ordered with Current first, then Default, then Worktree
// branches, then remaining branches by committer recency.
func (m *Manager) ListBranches(ctx context.Context, repoRoot string) ([]protocol.BranchRef, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "repoRoot is required", nil)
	}

	entries, err := m.listPorcelain(ctx, repoRoot)
	if err != nil {
		return nil, err
	}

	type wtRef struct {
		id   string
		path string
	}
	wtByBranch := make(map[string]wtRef, len(entries))
	currentBranch := ""
	for i, e := range entries {
		if e.bare {
			continue
		}
		if i == 0 && !e.detached && e.branch != "" {
			currentBranch = e.branch
		}
		if e.branch != "" {
			if _, exists := wtByBranch[e.branch]; !exists {
				wtByBranch[e.branch] = wtRef{
					id:   worktreeID(e.path),
					path: e.path,
				}
			}
		}
	}

	out, _, err := m.runGit(ctx, repoRoot, "", "for-each-ref", "--sort=-committerdate", "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		return nil, mapRepoGitErr(repoRoot, err)
	}

	localSet := make(map[string]struct{})
	localBranches := make([]string, 0)
	for _, rawLine := range strings.Split(out, "\n") {
		name := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if name == "" {
			continue
		}
		if _, dup := localSet[name]; dup {
			continue
		}
		localSet[name] = struct{}{}
		localBranches = append(localBranches, name)
	}

	defaultBranch := ""
	if symOut, _, symErr := m.runGit(ctx, repoRoot, "", "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); symErr == nil {
		ref := strings.TrimSpace(symOut)
		if trimmed, ok := strings.CutPrefix(ref, "origin/"); ok && trimmed != "" {
			defaultBranch = trimmed
		} else if ref != "" {
			defaultBranch = ref
		}
	}
	if defaultBranch == "" {
		if _, hasMain := localSet["main"]; hasMain {
			defaultBranch = "main"
		} else if _, hasMaster := localSet["master"]; hasMaster {
			defaultBranch = "master"
		} else if currentBranch != "" {
			defaultBranch = currentBranch
		} else if len(localBranches) > 0 {
			defaultBranch = localBranches[0]
		} else {
			defaultBranch = "main"
		}
	}

	seen := make(map[string]struct{}, len(localBranches)+len(entries))
	branches := make([]protocol.BranchRef, 0, len(localBranches)+len(entries))
	addBranch := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, dup := seen[name]; dup {
			return
		}
		seen[name] = struct{}{}
		ref := protocol.BranchRef{
			Name:      name,
			Current:   currentBranch != "" && name == currentBranch,
			IsDefault: defaultBranch != "" && name == defaultBranch,
		}
		if wt, ok := wtByBranch[name]; ok {
			ref.WorktreeID = wt.id
			ref.WorktreePath = wt.path
		}
		branches = append(branches, ref)
	}

	for _, name := range localBranches {
		addBranch(name)
	}
	if currentBranch != "" {
		addBranch(currentBranch)
	}
	for _, e := range entries {
		if !e.bare && e.branch != "" {
			addBranch(e.branch)
		}
	}

	branchRank := func(b protocol.BranchRef) int {
		switch {
		case b.Current:
			return 0
		case b.IsDefault:
			return 1
		case b.WorktreeID != "":
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(branches, func(i, j int) bool {
		return branchRank(branches[i]) < branchRank(branches[j])
	})
	return branches, nil
}

// BranchExists reports whether local branch refs/heads/<branch> exists in repoRoot.
func (m *Manager) BranchExists(ctx context.Context, repoRoot, branch string) (bool, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return false, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "repoRoot is required", nil)
	}
	if err := ValidateBranchName(branch); err != nil {
		return false, err
	}
	_, _, err := m.runGit(ctx, repoRoot, "", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	if ctx != nil && ctx.Err() != nil {
		return false, ctx.Err()
	}
	var ge *gitExecError
	if errors.As(err, &ge) && ge.ExitCode == 1 {
		return false, nil
	}
	return false, mapRepoGitErr(repoRoot, err)
}

// Create creates or checks out a branch into opts.WorktreeDir based on opts.BaseRef.
func (m *Manager) Create(ctx context.Context, opts CreateOptions) (protocol.WorktreeInfo, error) {
	if strings.TrimSpace(opts.RepoRoot) == "" || strings.TrimSpace(opts.WorktreeDir) == "" || strings.TrimSpace(opts.Branch) == "" {
		return protocol.WorktreeInfo{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "RepoRoot, WorktreeDir, and Branch are required", nil)
	}
	if err := ValidateBranchName(opts.Branch); err != nil {
		return protocol.WorktreeInfo{}, err
	}
	if opts.BaseRef != "" {
		if err := ValidateBaseRef(opts.BaseRef); err != nil {
			return protocol.WorktreeInfo{}, err
		}
	}

	repoRoot, defaultBranch, err := m.DetectRepo(ctx, opts.RepoRoot)
	if err != nil {
		return protocol.WorktreeInfo{}, err
	}

	baseRef := strings.TrimSpace(opts.BaseRef)
	if baseRef == "" {
		if defaultBranch != "" {
			if _, _, refErr := m.runGit(ctx, repoRoot, "", "rev-parse", "--verify", "--quiet", defaultBranch); refErr == nil {
				baseRef = defaultBranch
			}
		}
		if baseRef == "" {
			if _, _, headErr := m.runGit(ctx, repoRoot, "", "rev-parse", "--verify", "--quiet", "HEAD"); headErr == nil {
				baseRef = "HEAD"
			}
		}
	}

	branchExists, err := m.BranchExists(ctx, repoRoot, opts.Branch)
	if err != nil {
		return protocol.WorktreeInfo{}, err
	}
	if branchExists && opts.RequireNewBranch {
		rpcErr := protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrWorktreeConflict,
			fmt.Sprintf("branch %q already exists", opts.Branch),
			map[string]any{
				"branch": opts.Branch,
				"reason": ErrBranchAlreadyExists.Error(),
			},
		)
		return protocol.WorktreeInfo{}, fmt.Errorf("%w: %w", ErrBranchAlreadyExists, rpcErr)
	}

	worktreeDir := clampWorktreeDirLeaf(normalizeOSPath(opts.WorktreeDir))
	if mkErr := os.MkdirAll(filepath.Dir(worktreeDir), 0o755); mkErr != nil {
		return protocol.WorktreeInfo{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "failed to create parent directory for worktree", map[string]any{
			"worktree_dir": worktreeDir,
			"reason":       mkErr.Error(),
		})
	}

	var args []string
	if branchExists {
		args = []string{"worktree", "add", worktreeDir, opts.Branch}
	} else if baseRef != "" {
		args = []string{"worktree", "add", "-b", opts.Branch, worktreeDir, baseRef}
	} else {
		args = []string{"worktree", "add", "-b", opts.Branch, worktreeDir}
	}

	if _, _, addErr := m.runGit(ctx, repoRoot, "", args...); addErr != nil {
		return protocol.WorktreeInfo{}, protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "failed to create git worktree", map[string]any{
			"worktree_dir": worktreeDir,
			"branch":       opts.Branch,
			"base_ref":     baseRef,
			"reason":       gitErrSummary(addErr),
		})
	}

	list, listErr := m.List(ctx, repoRoot)
	if listErr != nil {
		return protocol.WorktreeInfo{}, listErr
	}
	for _, wt := range list {
		if samePath(wt.Path, worktreeDir) {
			wt.BaseBranch = baseRef
			return wt, nil
		}
	}

	return protocol.WorktreeInfo{
		ID:         worktreeID(worktreeDir),
		Name:       filepath.Base(worktreeDir),
		Path:       worktreeDir,
		Branch:     opts.Branch,
		BaseBranch: baseRef,
		UpdatedAt:  time.Now().UTC(),
	}, nil
}

// MergeLinear integrates SourceBranch into TargetBranch using only linear strategies
// (MergeSquash or MergeRebaseFF), rolling back atomically on any failure or conflict.
func (m *Manager) MergeLinear(ctx context.Context, opts MergeOptions) error {
	if opts.Strategy != MergeSquash && opts.Strategy != MergeRebaseFF {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "unsupported merge strategy; only squash and rebase_ff are allowed", map[string]any{
			"strategy": string(opts.Strategy),
		})
	}
	if strings.TrimSpace(opts.RepoRoot) == "" || strings.TrimSpace(opts.SourceBranch) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "RepoRoot and SourceBranch are required", nil)
	}

	if opts.Strategy == MergeSquash {
		if err := validateSquashCommitMessage(opts.CommitMessage); err != nil {
			return err
		}
	}

	repoRoot, defaultBranch, err := m.DetectRepo(ctx, opts.RepoRoot)
	if err != nil {
		return err
	}

	targetBranch := strings.TrimSpace(opts.TargetBranch)
	if targetBranch == "" {
		if _, _, mainErr := m.runGit(ctx, repoRoot, "", "show-ref", "--verify", "--quiet", "refs/heads/main"); mainErr == nil {
			targetBranch = "main"
		} else if defaultBranch != "" {
			targetBranch = defaultBranch
		} else {
			targetBranch = "main"
		}
	}

	// Verify both branches exist before modifying state.
	if _, _, srcErr := m.runGit(ctx, repoRoot, "", "rev-parse", "--verify", "--quiet", "refs/heads/"+opts.SourceBranch); srcErr != nil {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "source branch not found", map[string]any{
			"strategy":      string(opts.Strategy),
			"source_branch": opts.SourceBranch,
			"target_branch": targetBranch,
			"reason":        gitErrSummary(srcErr),
		})
	}
	targetHeadOut, _, tgtErr := m.runGit(ctx, repoRoot, "", "rev-parse", "--verify", "--quiet", "refs/heads/"+targetBranch)
	if tgtErr != nil {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "target branch not found", map[string]any{
			"strategy":      string(opts.Strategy),
			"source_branch": opts.SourceBranch,
			"target_branch": targetBranch,
			"reason":        gitErrSummary(tgtErr),
		})
	}
	targetHEAD := strings.TrimSpace(targetHeadOut)

	dirty, err := m.isWorktreeDirty(ctx, repoRoot)
	if err != nil {
		return err
	}
	if dirty {
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "target worktree has uncommitted changes", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, nil, "dirty_worktree"))
	}

	origBranch, origHEAD := m.currentBranchAndHead(ctx, repoRoot)

	switch opts.Strategy {
	case MergeSquash:
		return m.mergeSquashAtomic(ctx, repoRoot, opts, targetBranch, targetHEAD, origBranch, origHEAD)
	case MergeRebaseFF:
		return m.mergeRebaseFFAtomic(ctx, repoRoot, opts, targetBranch, targetHEAD, origBranch, origHEAD)
	default:
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "unsupported merge strategy", nil)
	}
}

func validateSquashCommitMessage(msg string) error {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "commit_message is required for squash merge", nil)
	}
	firstLine := trimmed
	if idx := strings.IndexAny(firstLine, "\r\n"); idx >= 0 {
		firstLine = firstLine[:idx]
	}
	firstLine = strings.TrimSpace(firstLine)
	if strings.HasPrefix(strings.ToLower(firstLine), "merge branch") {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "bare 'Merge branch' commit messages are prohibited", nil)
	}
	return nil
}

func (m *Manager) mergeSquashAtomic(ctx context.Context, repoRoot string, opts MergeOptions, targetBranch, targetHEAD, origBranch, origHEAD string) error {
	if origBranch != targetBranch {
		if _, _, err := m.runGit(ctx, repoRoot, "", "checkout", targetBranch); err != nil {
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "failed to checkout target branch", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, nil, gitErrSummary(err)))
		}
	}

	rollback := func() {
		_, _, _ = m.runGit(ctx, repoRoot, "", "merge", "--abort")
		_, _, _ = m.runGit(ctx, repoRoot, "", "reset", "--hard", targetHEAD)
		_, _, _ = m.runGit(ctx, repoRoot, "", "clean", "-fd")
		m.restoreHead(ctx, repoRoot, targetBranch, origBranch, origHEAD)
	}

	if _, _, err := m.runGit(ctx, repoRoot, "", "merge", "--squash", opts.SourceBranch); err != nil {
		conflicted := m.collectConflictedFiles(ctx, repoRoot)
		rollback()
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "squash merge failed with conflicts", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, conflicted, gitErrSummary(err)))
	}

	if _, _, err := m.runGit(ctx, repoRoot, "", "commit", "-m", opts.CommitMessage); err != nil {
		conflicted := m.collectConflictedFiles(ctx, repoRoot)
		rollback()
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "squash commit failed", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, conflicted, gitErrSummary(err)))
	}

	return nil
}

func (m *Manager) mergeRebaseFFAtomic(ctx context.Context, repoRoot string, opts MergeOptions, targetBranch, targetHEAD, origBranch, origHEAD string) error {
	sourceWT := m.findBranchWorktree(ctx, repoRoot, opts.SourceBranch)

	if sourceWT != "" && !samePath(sourceWT, repoRoot) {
		dirty, err := m.isWorktreeDirty(ctx, sourceWT)
		if err != nil {
			return err
		}
		if dirty {
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "source worktree has uncommitted changes", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, nil, "dirty_worktree"))
		}

		if _, _, err := m.runGit(ctx, sourceWT, "", "rebase", targetBranch); err != nil {
			conflicted := m.collectConflictedFiles(ctx, sourceWT)
			_, _, _ = m.runGit(ctx, sourceWT, "", "rebase", "--abort")
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "rebase failed with conflicts", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, conflicted, gitErrSummary(err)))
		}
	} else {
		if origBranch != opts.SourceBranch {
			if _, _, err := m.runGit(ctx, repoRoot, "", "checkout", opts.SourceBranch); err != nil {
				m.restoreHead(ctx, repoRoot, origBranch, origBranch, origHEAD)
				return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "failed to checkout source branch for rebase", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, nil, gitErrSummary(err)))
			}
		}

		if _, _, err := m.runGit(ctx, repoRoot, "", "rebase", targetBranch); err != nil {
			conflicted := m.collectConflictedFiles(ctx, repoRoot)
			_, _, _ = m.runGit(ctx, repoRoot, "", "rebase", "--abort")
			_, _, _ = m.runGit(ctx, repoRoot, "", "clean", "-fd")
			m.restoreHead(ctx, repoRoot, opts.SourceBranch, origBranch, origHEAD)
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "rebase failed with conflicts", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, conflicted, gitErrSummary(err)))
		}
	}

	if curBranch, _ := m.currentBranchAndHead(ctx, repoRoot); curBranch != targetBranch {
		if _, _, err := m.runGit(ctx, repoRoot, "", "checkout", targetBranch); err != nil {
			m.restoreHead(ctx, repoRoot, curBranch, origBranch, origHEAD)
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "failed to checkout target branch for fast-forward", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, nil, gitErrSummary(err)))
		}
	}

	if _, _, err := m.runGit(ctx, repoRoot, "", "merge", "--ff-only", opts.SourceBranch); err != nil {
		conflicted := m.collectConflictedFiles(ctx, repoRoot)
		_, _, _ = m.runGit(ctx, repoRoot, "", "reset", "--hard", targetHEAD)
		_, _, _ = m.runGit(ctx, repoRoot, "", "clean", "-fd")
		m.restoreHead(ctx, repoRoot, targetBranch, origBranch, origHEAD)
		return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "fast-forward merge failed", mergeErrArgs(opts.Strategy, opts.SourceBranch, targetBranch, conflicted, gitErrSummary(err)))
	}

	return nil
}

func (m *Manager) restoreHead(ctx context.Context, repoRoot, currentBranch, origBranch, origHEAD string) {
	if origBranch != "" && origBranch != currentBranch {
		_, _, _ = m.runGit(ctx, repoRoot, "", "checkout", origBranch)
		return
	}
	if origBranch == "" && origHEAD != "" {
		_, _, _ = m.runGit(ctx, repoRoot, "", "checkout", "--detach", origHEAD)
	}
}

func (m *Manager) currentBranchAndHead(ctx context.Context, repoRoot string) (branch, head string) {
	if out, _, err := m.runGit(ctx, repoRoot, "", "symbolic-ref", "--short", "HEAD"); err == nil {
		branch = strings.TrimSpace(out)
	}
	if out, _, err := m.runGit(ctx, repoRoot, "", "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		head = strings.TrimSpace(out)
	}
	return branch, head
}

func (m *Manager) findBranchWorktree(ctx context.Context, repoRoot, branch string) string {
	entries, err := m.listPorcelain(ctx, repoRoot)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.bare && e.branch == branch {
			return e.path
		}
	}
	return ""
}

func (m *Manager) collectConflictedFiles(ctx context.Context, dir string) []string {
	out, _, err := m.runGit(ctx, dir, "", "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil || out == "" {
		return []string{}
	}
	files := make([]string, 0)
	for _, part := range strings.Split(out, "\x00") {
		if part == "" {
			continue
		}
		files = append(files, normalizeSlash(part))
	}
	return files
}

func mergeErrArgs(strategy MergeStrategy, sourceBranch, targetBranch string, conflicted []string, reason string) map[string]any {
	if conflicted == nil {
		conflicted = []string{}
	}
	return map[string]any{
		"strategy":         string(strategy),
		"source_branch":    sourceBranch,
		"target_branch":    targetBranch,
		"conflicted_files": conflicted,
		"reason":           reason,
	}
}

// Remove executes a two-phase worktree cleanup: invoking OnBeforeRemove first, then
// removing the worktree (with Windows MAX_PATH and file-lock handling), pruning, and optionally deleting the branch.
func (m *Manager) Remove(ctx context.Context, repoRoot, worktreePath string, deleteBranch bool) error {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(worktreePath) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "repoRoot and worktreePath are required", nil)
	}

	detectedRoot, defaultBranch, err := m.DetectRepo(ctx, repoRoot)
	if err != nil {
		return err
	}

	entries, err := m.listPorcelain(ctx, detectedRoot)
	if err != nil {
		return err
	}

	normTarget := normalizeOSPath(worktreePath)
	var matched *porcelainWorktree
	for i := range entries {
		if samePath(entries[i].path, normTarget) {
			if i == 0 {
				return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "cannot remove the main worktree", map[string]any{
					"worktree_path": normTarget,
				})
			}
			matched = &entries[i]
			break
		}
	}

	if matched == nil {
		if _, statErr := os.Stat(normTarget); errors.Is(statErr, os.ErrNotExist) {
			return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "worktree not found", map[string]any{
				"worktree_path": normTarget,
			})
		}
	}

	// Phase 1: allow caller/daemon to release sessions and PTY handles bound to this worktree.
	if m.OnBeforeRemove != nil {
		if hookErr := m.OnBeforeRemove(ctx, normTarget); hookErr != nil {
			return hookErr
		}
	}

	// Phase 2: remove worktree via git, falling back to OS-specific cleanup on residual directories.
	if _, _, rmErr := m.runGit(ctx, detectedRoot, "", "worktree", "remove", "--force", normTarget); rmErr != nil {
		if _, lstatErr := os.Lstat(normTarget); !errors.Is(lstatErr, os.ErrNotExist) {
			if resErr := removeResidualDir(normTarget); resErr != nil {
				return resErr
			}
		} else if isWindowsLockStderr(gitErrSummary(rmErr)) {
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeDirty, "worktree directory is locked", map[string]any{
				"locked_path": normTarget,
				"reason":      gitErrSummary(rmErr),
			})
		}
	}

	if _, _, pruneErr := m.runGit(ctx, detectedRoot, "", "worktree", "prune"); pruneErr != nil {
		return protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "failed to prune worktree metadata", map[string]any{
			"worktree_path": normTarget,
			"reason":        gitErrSummary(pruneErr),
		})
	}

	if deleteBranch && matched != nil && matched.branch != "" && matched.branch != defaultBranch {
		if _, _, brErr := m.runGit(ctx, detectedRoot, "", "branch", "-D", "--", matched.branch); brErr != nil {
			return protocol.NewRPCError(protocol.CodeConflict, protocol.ErrWorktreeConflict, "worktree removed but failed to delete branch", map[string]any{
				"branch": matched.branch,
				"reason": gitErrSummary(brErr),
			})
		}
	}

	return nil
}

func (m *Manager) isWorktreeDirty(ctx context.Context, worktreePath string) (bool, error) {
	out, _, err := m.runGit(ctx, worktreePath, "", "status", "--porcelain=v1", "-z")
	if err != nil {
		return false, mapWorktreeGitErr(worktreePath, err)
	}
	return len(out) > 0, nil
}

func gitErrSummary(err error) string {
	var ge *gitExecError
	if errors.As(err, &ge) {
		return ge.summary()
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func mapRepoGitErr(repoRoot string, err error) error {
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) {
		if rpcErr.ErrorCode == protocol.ErrWorktreeNotFound {
			return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, rpcErr.Message, rpcErr.Args)
		}
		return rpcErr
	}
	return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "not a git repository", map[string]any{
		"path":   repoRoot,
		"reason": gitErrSummary(err),
	})
}

func mapWorktreeGitErr(worktreePath string, err error) error {
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) {
		return rpcErr
	}
	return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "invalid git worktree", map[string]any{
		"path":   worktreePath,
		"reason": gitErrSummary(err),
	})
}
