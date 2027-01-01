package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultGitCloneTimeout = 3 * time.Minute

func (s *Server) resolveOrCloneGitProject(ctx context.Context, urlInfo protocol.GitCloneURLInfo) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	for {
		s.gitCloneMu.Lock()
		if s.gitCloneInFlight == nil {
			s.gitCloneInFlight = make(map[string]chan struct{})
		}
		if waitCh, busy := s.gitCloneInFlight[urlInfo.CanonicalKey]; busy {
			s.gitCloneMu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		doneCh := make(chan struct{})
		s.gitCloneInFlight[urlInfo.CanonicalKey] = doneCh
		s.gitCloneMu.Unlock()

		defer func() {
			s.gitCloneMu.Lock()
			delete(s.gitCloneInFlight, urlInfo.CanonicalKey)
			s.gitCloneMu.Unlock()
			close(doneCh)
		}()
		break
	}

	// 1. Reuse an already-registered Git project on this host whose origin matches.
	if s.store != nil {
		if existingList, err := s.store.ListProjects(ctx); err == nil {
			for _, p := range existingList {
				if p.RootPath != "" && p.IsGit() && s.worktreeMgr.MatchesRemoteOrigin(ctx, p.RootPath, urlInfo.CanonicalKey) {
					return p.RootPath, nil
				}
			}
		}
	}

	// 2. Resolve deterministic managed destination under <homeDir>/repos/<repoName>
	// (disambiguating with -<hash8> only when another repo already occupies <repoName>).
	baseHome := strings.TrimSpace(s.homeDir)
	if baseHome == "" {
		baseHome = os.TempDir()
	}
	reposRoot := filepath.Join(baseHome, "repos")
	leaf := sanitizeWorktreeDirName(urlInfo.RepoName)
	if leaf == "" {
		leaf = "repo"
	}
	primaryDest := filepath.Join(reposRoot, leaf)
	destDir := primaryDest

	if _, statErr := os.Stat(primaryDest); statErr == nil {
		if s.worktreeMgr.MatchesRemoteOrigin(ctx, primaryDest, urlInfo.CanonicalKey) {
			return primaryDest, nil
		}
		sum := sha256.Sum256([]byte(urlInfo.CanonicalKey))
		destDir = filepath.Join(reposRoot, leaf+"-"+hex.EncodeToString(sum[:4]))
		if _, altStatErr := os.Stat(destDir); altStatErr == nil {
			if s.worktreeMgr.MatchesRemoteOrigin(ctx, destDir, urlInfo.CanonicalKey) {
				return destDir, nil
			}
		}
	}

	cloneCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		cloneCtx, cancel = context.WithTimeout(ctx, defaultGitCloneTimeout)
		defer cancel()
	}
	return s.worktreeMgr.Clone(cloneCtx, urlInfo.CloneURL, destDir)
}
