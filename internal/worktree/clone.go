package worktree

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

var urlCredentialRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s@]+)@`)

// MatchesRemoteOrigin reports whether repoDir is a valid Git repository whose
// "origin" remote URL canonicalizes to expectedCanonicalKey.
func (m *Manager) MatchesRemoteOrigin(ctx context.Context, repoDir, expectedCanonicalKey string) bool {
	if strings.TrimSpace(repoDir) == "" || strings.TrimSpace(expectedCanonicalKey) == "" {
		return false
	}
	info, err := os.Stat(repoDir)
	if err != nil || !info.IsDir() {
		return false
	}
	probeCtx := ctx
	var cancel context.CancelFunc
	if probeCtx == nil {
		probeCtx = context.Background()
	}
	probeCtx, cancel = context.WithTimeout(probeCtx, 3*time.Second)
	defer cancel()

	// Check raw configured remote.origin.url first (unaffected by user url.*.insteadOf
	// rewrites), then fall back to `git remote get-url origin` so both raw and effective
	// origin URLs match cleanly.
	if rawOut, _, rawErr := m.runGit(probeCtx, repoDir, "", "config", "--get", "remote.origin.url"); rawErr == nil {
		if parsed, ok := protocol.ParseGitCloneURL(strings.TrimSpace(rawOut)); ok && parsed.CanonicalKey == expectedCanonicalKey {
			return true
		}
	}
	out, _, err := m.runGit(probeCtx, repoDir, "", "remote", "get-url", "origin")
	if err != nil {
		return false
	}
	parsed, ok := protocol.ParseGitCloneURL(strings.TrimSpace(out))
	if !ok {
		return false
	}
	return parsed.CanonicalKey == expectedCanonicalKey
}

// Clone atomically clones rawURL into destDir and returns the normalized repository root.
//
// If destDir already exists and is a valid Git repository whose "origin" remote matches
// rawURL's canonical key, Clone succeeds idempotently without re-cloning.
// On error or cancellation, any partial temporary clone directory is removed.
func (m *Manager) Clone(ctx context.Context, rawURL, destDir string) (string, error) {
	urlInfo, ok := protocol.ParseGitCloneURL(rawURL)
	if !ok {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid git repository URL",
			map[string]any{"url": sanitizeURLCredentials(strings.TrimSpace(rawURL))},
		)
	}
	if strings.TrimSpace(destDir) == "" {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"clone destination directory is required",
			nil,
		)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	absDest := normalizeOSPath(destDir)
	parentDir := filepath.Dir(absDest)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return "", protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrGitCloneFailed,
			fmt.Sprintf("failed to create clone parent directory: %v", err),
			map[string]any{
				"url":    urlInfo.SanitizedDisplayURL(),
				"reason": err.Error(),
			},
		)
	}

	// Idempotent reuse when destination already holds the same repository.
	if _, statErr := os.Stat(absDest); statErr == nil {
		if m.MatchesRemoteOrigin(ctx, absDest, urlInfo.CanonicalKey) {
			if repoRoot, _, detectErr := m.DetectRepo(ctx, absDest); detectErr == nil {
				return repoRoot, nil
			}
		}
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrGitCloneFailed,
			"clone destination already exists",
			map[string]any{
				"url":    urlInfo.SanitizedDisplayURL(),
				"reason": "destination directory already exists",
			},
		)
	}

	tmpDir := filepath.Join(parentDir, fmt.Sprintf(".clone-%s-%s", sanitizeCloneLeaf(urlInfo.RepoName), randCloneSuffix()))
	committed := false
	defer func() {
		if !committed {
			_ = removeResidualDir(tmpDir)
		}
	}()

	_, _, err := m.runGit(
		ctx,
		parentDir,
		"",
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.fd.allow=never",
		"clone",
		"--",
		urlInfo.CloneURL,
		tmpDir,
	)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", ctx.Err()
		}
		reason := conciseGitCloneReason(ctx, err, urlInfo)
		return "", protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrGitCloneFailed,
			fmt.Sprintf("git clone failed: %s", reason),
			map[string]any{
				"url":    urlInfo.SanitizedDisplayURL(),
				"reason": reason,
			},
		)
	}

	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpDir, absDest)
		if renameErr == nil {
			break
		}
		if !isSharingViolationErr(renameErr) {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 50 * time.Millisecond):
		}
	}
	if renameErr != nil {
		// Handle concurrent creation of the exact same repo cleanly.
		if m.MatchesRemoteOrigin(ctx, absDest, urlInfo.CanonicalKey) {
			if repoRoot, _, detectErr := m.DetectRepo(ctx, absDest); detectErr == nil {
				return repoRoot, nil
			}
		}
		return "", protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrGitCloneFailed,
			fmt.Sprintf("failed to finalize cloned repository: %v", renameErr),
			map[string]any{
				"url":    urlInfo.SanitizedDisplayURL(),
				"reason": renameErr.Error(),
			},
		)
	}
	committed = true

	repoRoot, _, detectErr := m.DetectRepo(ctx, absDest)
	if detectErr != nil {
		return "", protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrGitCloneFailed,
			fmt.Sprintf("cloned repository validation failed: %v", detectErr),
			map[string]any{
				"url":    urlInfo.SanitizedDisplayURL(),
				"reason": detectErr.Error(),
			},
		)
	}
	return repoRoot, nil
}

func sanitizeCloneLeaf(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "repo"
	}
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}

func randCloneSuffix() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%x", time.Now().UnixNano())
}

func sanitizeURLCredentials(s string) string {
	return urlCredentialRe.ReplaceAllString(s, "${1}")
}

func conciseGitCloneReason(ctx context.Context, err error, info protocol.GitCloneURLInfo) string {
	if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timed out while cloning repository"
	}
	raw := ""
	var ge *gitExecError
	if errors.As(err, &ge) && ge != nil {
		raw = ge.summary()
	} else if err != nil {
		raw = err.Error()
	}
	raw = sanitizeURLCredentials(raw)
	if info.CloneURL != "" {
		if sanitized := info.SanitizedDisplayURL(); sanitized != "" && sanitized != info.CloneURL {
			raw = strings.ReplaceAll(raw, info.CloneURL, sanitized)
		}
	}

	var best string
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if l == "" || strings.HasPrefix(strings.ToLower(l), "cloning into ") {
			continue
		}
		lower := strings.ToLower(l)
		if strings.HasPrefix(lower, "fatal:") || strings.HasPrefix(lower, "error:") {
			best = strings.TrimSpace(l[strings.IndexByte(l, ':')+1:])
			if best != "" {
				break
			}
		}
		if best == "" {
			best = l
		}
	}
	if best == "" {
		best = "git clone failed"
	}
	if len(best) > 240 {
		best = best[:237] + "..."
	}
	return best
}
