package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultReadFileMaxBytes      = 256 << 10 // 256 KiB default chunk size
	hardReadFileMaxBytes         = 512 << 10 // 512 KiB max chunk size per RPC
	maxReadFileHashBytes         = 64 << 20  // 64 MiB streaming SHA-256 cap
	maxTextPreviewReadBytes      = 64 << 10  // 64 KiB cap for .md/.txt preview_table
	maxTextPreviewRunes          = 16000
	officeToolchainCacheTTL      = 60 * time.Second
	maxPreTurnBackupFiles        = 20
	maxPreTurnBackupFileBytes    = 10 << 20 // 10 MiB per file for pre-turn snapshot
	maxProjectMemoryBlockRunes   = 2400
)

// officeBackupGuard coordinates SHA-256 deduplicated automatic pre-overwrite backups
// for binary office deliverables inside workspace directories.
type officeBackupGuard struct {
	enabled  atomic.Bool
	mu       sync.Mutex
	lastHash map[string]string
}

func newOfficeBackupGuard(enabled bool) *officeBackupGuard {
	g := &officeBackupGuard{
		lastHash: make(map[string]string),
	}
	g.enabled.Store(enabled)
	return g
}

func (g *officeBackupGuard) Enabled() bool {
	if g == nil {
		return false
	}
	return g.enabled.Load()
}

func (g *officeBackupGuard) SetEnabled(v bool) {
	if g == nil {
		return
	}
	g.enabled.Store(v)
}

func (g *officeBackupGuard) ClearPath(workspaceRoot, relSlash string) {
	if g == nil || strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(relSlash) == "" {
		return
	}
	key := normalizeComparePath(workspaceRoot) + "|" + filepath.ToSlash(relSlash)
	g.mu.Lock()
	delete(g.lastHash, key)
	g.mu.Unlock()
}

func (g *officeBackupGuard) BackupFileIfChanged(workspaceRoot, targetPath, reason string, allowImages bool) {
	if g == nil || !g.enabled.Load() {
		return
	}
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(targetPath) == "" {
		return
	}
	absPath, relSlash, err := office.ResolveWorkspacePath(workspaceRoot, targetPath)
	if err != nil || relSlash == "" {
		return
	}
	if allowImages {
		if !protocol.IsOfficeDeliverableExt(relSlash) || !protocol.IsSystemOpenPreferredExt(relSlash) {
			return
		}
	} else if !isBinaryOfficeDocForAutoSnapshot(relSlash) {
		return
	}

	info, err := os.Stat(absPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > office.MaxBackupFileBytes {
		return
	}
	if !allowImages && info.Size() > maxPreTurnBackupFileBytes {
		return
	}

	sumHex, err := hashFileSHA256(absPath, office.MaxBackupFileBytes)
	if err != nil || sumHex == "" {
		return
	}

	key := normalizeComparePath(workspaceRoot) + "|" + relSlash
	g.mu.Lock()
	if prev, ok := g.lastHash[key]; ok && prev == sumHex {
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()

	if _, err := office.CreateBackup(workspaceRoot, relSlash, reason); err == nil {
		g.mu.Lock()
		g.lastHash[key] = sumHex
		g.mu.Unlock()
	}
}

func (g *officeBackupGuard) SnapshotWorkspaceOfficeFiles(workspaceRoot string) {
	if g == nil || !g.enabled.Load() {
		return
	}
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		return
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return
	}

	type candidate struct {
		rel  string
		size int64
	}
	var candidates []candidate
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && shouldSkipOfficeWalkDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if strings.HasPrefix(name, "~$") || strings.HasPrefix(strings.ToLower(name), ".~lock.") {
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if !isBinaryOfficeDocForAutoSnapshot(relSlash) {
			return nil
		}
		st, stErr := d.Info()
		if stErr != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxPreTurnBackupFileBytes {
			return nil
		}
		candidates = append(candidates, candidate{rel: relSlash, size: st.Size()})
		if len(candidates) >= maxPreTurnBackupFiles {
			return filepath.SkipAll
		}
		return nil
	})

	for _, c := range candidates {
		g.BackupFileIfChanged(root, c.rel, "pre_turn", false)
	}
}

func shouldSkipOfficeWalkDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".skein", "node_modules", "vendor", ".venv", "venv", "__pycache__", ".idea", ".vscode", ".next", "dist", "build", "target":
		return true
	default:
		return false
	}
}

func isBinaryOfficeDocForAutoSnapshot(relSlash string) bool {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(relSlash, `\`, "/")))
	switch ext {
	case ".xlsx", ".xls", ".xlsm", ".xlsb", ".ods",
		".docx", ".doc", ".docm", ".odt", ".rtf",
		".pptx", ".ppt", ".pptm", ".odp",
		".pdf":
		return true
	default:
		return false
	}
}

func hashFileSHA256(absPath string, maxBytes int64) (string, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	var r io.Reader = f
	if maxBytes > 0 {
		r = io.LimitReader(f, maxBytes)
	}
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func enrichDiffWithBackups(workspaceRoot string, diff *protocol.DiffUpdatedPayload) {
	if diff == nil || len(diff.Files) == 0 || strings.TrimSpace(workspaceRoot) == "" {
		return
	}
	backups, err := office.ListBackups(workspaceRoot, "")
	if err != nil || len(backups) == 0 {
		return
	}
	latest := make(map[string]string, len(backups))
	for _, b := range backups {
		if _, exists := latest[b.OriginalPath]; !exists {
			latest[b.OriginalPath] = b.ID
		}
	}
	for i := range diff.Files {
		if diff.Files[i].BackupID == "" {
			if id, ok := latest[diff.Files[i].Path]; ok {
				diff.Files[i].BackupID = id
			}
		}
	}
}

func computeDiffSignature(diff protocol.DiffUpdatedPayload) string {
	if diff.Patch == "" && len(diff.Files) == 0 {
		return ""
	}
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "P:%d\n%s\n", len(diff.Patch), diff.Patch)
	for _, f := range diff.Files {
		var mt int64
		if f.ModifiedAt != nil {
			mt = f.ModifiedAt.UnixNano()
		}
		_, _ = fmt.Fprintf(h, "F|%s|%s|%s|%d|%d|%t|%d|%d|%s\n",
			f.Path, f.OldPath, f.Status, f.Additions, f.Deletions, f.Binary, f.SizeBytes, mt, f.BackupID)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func gitRequiredRPCError(op, projectID string) error {
	args := map[string]any{
		"operation":      op,
		"workspace_kind": string(protocol.WorkspaceKindFolder),
	}
	if strings.TrimSpace(projectID) != "" {
		args["project_id"] = strings.TrimSpace(projectID)
	}
	return protocol.NewRPCError(
		protocol.CodeCapabilityUnsupported,
		protocol.ErrCapabilityUnsupported,
		fmt.Sprintf("%s requires a Git repository; this workspace is a plain folder", op),
		args,
	)
}

func mapOfficeSandboxError(err error) error {
	if err == nil {
		return nil
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) {
		return rpcErr
	}
	switch {
	case errors.Is(err, office.ErrPathOutsideWorkspace), errors.Is(err, office.ErrRestrictedWorkspacePath):
		return protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrInvalidParams, err.Error(), nil)
	case errors.Is(err, office.ErrBackupNotFound), errors.Is(err, os.ErrNotExist):
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, err.Error(), nil)
	case errors.Is(err, office.ErrInvalidWorkspacePath), errors.Is(err, office.ErrAttachmentTooLarge):
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil)
	default:
		return protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
	}
}

func isValidMemoryScope(scope string) bool {
	switch scope {
	case "project", "session", "preference", "template", "office":
		return true
	default:
		return false
	}
}

func isNonImageBase64DataURI(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < len("data:;base64,") || !strings.EqualFold(trimmed[:5], "data:") {
		return false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma < 0 {
		return false
	}
	meta := trimmed[5:comma]
	parts := strings.Split(meta, ";")
	hasBase64 := false
	for _, p := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(p), "base64") {
			hasBase64 = true
			break
		}
	}
	if !hasBase64 {
		return false
	}
	mimeType := strings.ToLower(strings.TrimSpace(parts[0]))
	switch mimeType {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif":
		return false
	default:
		return true
	}
}

// preparePersistedEventAttachments stages inline image attachments (both data:image/* URIs
// and raw base64 mobile uploads) into .skein/inbox/ (or normalizes existing workspace-relative
// paths) and strips any remaining inline binary payloads so SQLite event rows and replay streams
// never store raw base64 blobs while preserving readable workspace-relative image paths.
func preparePersistedEventAttachments(worktreePath string, raw []protocol.ContextAttachment) []protocol.ContextAttachment {
	if len(raw) == 0 {
		return nil
	}
	stagedImages := office.StagePersistedTurnImages(worktreePath, raw)
	return stripInlineBinaryAttachments(stagedImages)
}

// prepareTurnAttachments stages non-image base64 data-URI uploads into .skein/inbox/
// and enriches binary office disk attachments with compact metadata summaries for the harness.
// For non-image data-URI uploads, the persisted copy adopts the staged path + compact summary;
// for inline vision images (data:image/* URIs and raw base64 uploads), the persisted copy stages
// the image to .skein/inbox/ (or normalizes an existing workspace-relative path) with empty Content
// while forHarness keeps the full inline image payload untouched for multimodal harnesses.
func prepareTurnAttachments(worktreePath string, raw []protocol.ContextAttachment) (persisted, forHarness []protocol.ContextAttachment, modifiedForHarness bool) {
	if len(raw) == 0 {
		return nil, nil, false
	}
	staged := office.StageTurnAttachments(worktreePath, raw)
	persisted = make([]protocol.ContextAttachment, len(raw))
	for i := range raw {
		if raw[i].Kind == protocol.ContextAttachmentFile && isNonImageBase64DataURI(raw[i].Content) {
			persisted[i] = staged[i]
			continue
		}
		persisted[i] = raw[i]
	}
	persisted = preparePersistedEventAttachments(worktreePath, persisted)
	modifiedForHarness = !slices.Equal(staged, persisted)
	return persisted, staged, modifiedForHarness
}

// isInlineBinaryContent reports whether content is an inline RFC 2397 base64 data URI
// (e.g. `data:image/jpeg;base64,...`) OR a raw base64-encoded binary payload (e.g. raw
// JPEG/PNG/WebP bytes starting with `/9j/` or `iVBORw0KGgo` uploaded without a data: prefix).
func isInlineBinaryContent(content string) bool {
	trimmed := strings.TrimSpace(content)
	if len(trimmed) < 13 {
		return false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma >= 0 && strings.Contains(strings.ToLower(trimmed[5:comma]), ";base64") {
			return true
		}
	}
	// Detect raw base64 blobs (>= 512 chars consisting strictly of RFC 4648 base64 characters
	// and optional whitespace, with no spaces inside words).
	if len(trimmed) < 512 {
		return false
	}
	nonWS := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' || c == '-' || c == '_' {
			nonWS++
			continue
		}
		if c == '\r' || c == '\n' {
			continue
		}
		return false
	}
	return nonWS >= 512
}

// stripInlineBinaryAttachments strips inline base64 payloads (both `data:...;base64,`
// URIs and raw base64 image uploads such as 400 KiB+ mobile camera JPEGs) before
// persisting turn events to SQLite and broadcasting to replay/snapshot streams, while
// preserving attachment kind, path, and line metadata for timeline pills. Harnesses
// still receive the full in-memory payload via TurnRequest/SteerRequest.
func stripInlineBinaryAttachments(atts []protocol.ContextAttachment) []protocol.ContextAttachment {
	if len(atts) == 0 {
		return atts
	}
	var out []protocol.ContextAttachment
	for i := range atts {
		kind := strings.ToLower(strings.TrimSpace(atts[i].Kind))
		if kind == protocol.ContextAttachmentSession || kind == protocol.ContextAttachmentRole {
			continue
		}
		if !isInlineBinaryContent(atts[i].Content) {
			continue
		}
		if out == nil {
			out = slices.Clone(atts)
		}
		out[i].Content = ""
	}
	if out == nil {
		return atts
	}
	return out
}

func sanitizeTurnEventPayloadAttachments(typ protocol.EventType, payload any) any {
	switch typ {
	case protocol.EventTurnStarted:
		if p, ok := decodeAs[protocol.TurnStartedPayload](payload); ok {
			cleaned := stripInlineBinaryAttachments(p.Attachments)
			if len(cleaned) != len(p.Attachments) || !slices.Equal(cleaned, p.Attachments) {
				p.Attachments = cleaned
				return p
			}
		}
	case protocol.EventTurnSteered:
		if p, ok := decodeAs[protocol.TurnSteeredPayload](payload); ok {
			cleaned := stripInlineBinaryAttachments(p.Attachments)
			if len(cleaned) != len(p.Attachments) || !slices.Equal(cleaned, p.Attachments) {
				p.Attachments = cleaned
				return p
			}
		}
	}
	return payload
}

// buildProjectMemoriesXML builds a deterministic, rune-capped <skein_project_memories> XML block
// for non-internal project/preference/template/office memories (plus session-scoped user memories
// for sessionID) and returns both the rendered XML and a stable content digest.
func buildProjectMemoriesXML(projectID string, entries []store.MemoryEntry, sessionID string) (string, string) {
	if len(entries) == 0 {
		return "", ""
	}
	filtered := make([]store.MemoryEntry, 0, len(entries))
	for _, e := range entries {
		if isInternalMemoryKey(e.Key) {
			continue
		}
		if strings.TrimSpace(e.Content) == "" {
			continue
		}
		switch e.Scope {
		case "project", "preference", "template", "office":
			if e.SessionID != "" && e.SessionID != sessionID {
				continue
			}
			filtered = append(filtered, e)
		case "session":
			if sessionID != "" && e.SessionID == sessionID {
				filtered = append(filtered, e)
			}
		}
	}
	if len(filtered) == 0 {
		return "", ""
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Scope != filtered[j].Scope {
			return filtered[i].Scope < filtered[j].Scope
		}
		if filtered[i].Key != filtered[j].Key {
			return filtered[i].Key < filtered[j].Key
		}
		return filtered[i].SessionID < filtered[j].SessionID
	})

	h := sha256.New()
	for _, e := range filtered {
		_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s\n", e.Scope, e.Key, e.SessionID, e.Content, strings.Join(e.Tags, ","))
	}
	digest := hex.EncodeToString(h.Sum(nil))

	openTag := fmt.Sprintf("<skein_project_memories project=%q>\n", sanitizeXMLAttr(projectID))
	closeTag := "</skein_project_memories>"
	budget := maxProjectMemoryBlockRunes - utf8.RuneCountInString(openTag) - utf8.RuneCountInString(closeTag)
	if budget <= 32 {
		return "", digest
	}

	var body strings.Builder
	used := 0
	for i, e := range filtered {
		line := fmt.Sprintf("- [%s] %s: %s",
			compactHandoffText(e.Scope, 24),
			compactHandoffText(e.Key, 64),
			compactHandoffText(e.Content, 400),
		)
		if len(e.Tags) > 0 {
			line += " (tags: " + compactHandoffText(strings.Join(e.Tags, ", "), 80) + ")"
		}
		line += "\n"
		lineRunes := utf8.RuneCountInString(line)
		if used+lineRunes > budget {
			if used == 0 {
				trunc := truncateRunesDaemon(strings.TrimSuffix(line, "\n"), budget-2) + "\n"
				body.WriteString(trunc)
			} else {
				rem := len(filtered) - i
				note := fmt.Sprintf("- ... (+%d more)\n", rem)
				if used+utf8.RuneCountInString(note) <= budget {
					body.WriteString(note)
				}
			}
			break
		}
		body.WriteString(line)
		used += lineRunes
	}

	if body.Len() == 0 {
		return "", digest
	}
	return openTag + body.String() + closeTag, digest
}

func truncateRunesDaemon(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	count := 0
	for idx := range s {
		if count == maxRunes {
			return s[:idx]
		}
		count++
	}
	return s
}

// -----------------------------------------------------------------------------
// Server Folder Baseline & Office RPC Handlers
// -----------------------------------------------------------------------------

func (s *Server) ensureFolderBaseline(ctx context.Context, rootPath string) bool {
	if s.folderTracker == nil || strings.TrimSpace(rootPath) == "" {
		return false
	}
	key := normalizeComparePath(rootPath)
	s.folderBaseMu.Lock()
	if s.folderBaselines == nil {
		s.folderBaselines = make(map[string]bool)
	}
	if s.folderBaselines[key] {
		s.folderBaseMu.Unlock()
		return false
	}
	if s.folderBaseInFlight == nil {
		s.folderBaseInFlight = make(map[string]chan struct{})
	}
	if waitCh, busy := s.folderBaseInFlight[key]; busy {
		s.folderBaseMu.Unlock()
		if ctx != nil {
			select {
			case <-waitCh:
			case <-ctx.Done():
			}
		} else {
			<-waitCh
		}
		return false
	}
	doneCh := make(chan struct{})
	s.folderBaseInFlight[key] = doneCh
	s.folderBaseMu.Unlock()

	err := s.folderTracker.CaptureBaseline(ctx, rootPath)

	s.folderBaseMu.Lock()
	if err == nil {
		s.folderBaselines[key] = true
	}
	delete(s.folderBaseInFlight, key)
	close(doneCh)
	s.folderBaseMu.Unlock()
	return err == nil
}

func (s *Server) scheduleFolderBaselineWarmup(rootPath string) {
	if s.folderTracker == nil || strings.TrimSpace(rootPath) == "" {
		return
	}
	go func() {
		warmCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = s.ensureFolderBaseline(warmCtx, rootPath)
	}()
}

func (s *Server) clearFolderBaseline(rootPath string) {
	if strings.TrimSpace(rootPath) == "" {
		return
	}
	key := normalizeComparePath(rootPath)
	s.folderBaseMu.Lock()
	delete(s.folderBaselines, key)
	s.folderBaseMu.Unlock()
}

func (s *Server) isFolderWorkspace(ctx context.Context, wtID, wtPath string) (bool, string) {
	if strings.TrimSpace(wtID) != "" {
		if wt, err := s.store.GetWorktree(ctx, strings.TrimSpace(wtID)); err == nil {
			if proj, pErr := s.store.GetProject(ctx, wt.ProjectID); pErr == nil {
				return !proj.IsGit(), proj.ID
			}
		}
	}
	if strings.TrimSpace(wtPath) != "" {
		norm := normalizeComparePath(wtPath)
		if projs, err := s.store.ListProjects(ctx); err == nil {
			for _, p := range projs {
				if normalizeComparePath(p.RootPath) == norm {
					return !p.IsGit(), p.ID
				}
			}
		}
	}
	return false, ""
}

func (s *Server) resolveWorkspaceRoot(ctx context.Context, projectID, worktreeID string) (protocol.Project, string, string, error) {
	wtID := strings.TrimSpace(worktreeID)
	projID := strings.TrimSpace(projectID)

	if wtID != "" {
		wt, err := s.store.GetWorktree(ctx, wtID)
		if err != nil {
			return protocol.Project{}, "", "", err
		}
		proj, err := s.store.GetProject(ctx, wt.ProjectID)
		if err != nil {
			return protocol.Project{}, "", "", err
		}
		return proj, wt.ID, wt.Path, nil
	}
	if projID != "" {
		proj, err := s.store.GetProject(ctx, projID)
		if err != nil {
			return protocol.Project{}, "", "", err
		}
		resolvedWTID := ""
		if wts, wtErr := s.store.ListWorktrees(ctx, proj.ID); wtErr == nil && len(wts) > 0 {
			resolvedWTID = wts[0].ID
			for _, wt := range wts {
				if wt.IsMain {
					resolvedWTID = wt.ID
					break
				}
			}
		}
		return proj, resolvedWTID, proj.RootPath, nil
	}
	return protocol.Project{}, "", "", protocol.NewRPCError(
		protocol.CodeInvalidParams,
		protocol.ErrInvalidParams,
		"project_id or worktree_id is required",
		nil,
	)
}

func (s *Server) computeWorkspaceDiff(ctx context.Context, proj *protocol.Project, wtID, wtPath string) (protocol.DiffUpdatedPayload, error) {
	isFolder := proj != nil && !proj.IsGit()
	if proj == nil {
		isFolder, _ = s.isFolderWorkspace(ctx, wtID, wtPath)
	}

	var (
		diff protocol.DiffUpdatedPayload
		err  error
	)
	if isFolder {
		s.ensureFolderBaseline(ctx, wtPath)
		diff, err = s.folderTracker.ComputeDiff(ctx, wtPath)
		if err != nil {
			return protocol.DiffUpdatedPayload{}, mapOfficeSandboxError(err)
		}
		if wtID != "" {
			diff.WorktreeID = wtID
		} else {
			diff.WorktreeID = worktree.FolderWorktreeID(wtPath)
		}
		enrichDiffWithBackups(wtPath, &diff)
		return diff, nil
	}

	diff, err = s.worktreeMgr.Diff(ctx, wtPath)
	if err != nil {
		if _, _, kind, detErr := s.worktreeMgr.DetectWorkspace(ctx, wtPath); detErr == nil && kind == protocol.WorkspaceKindFolder {
			s.ensureFolderBaseline(ctx, wtPath)
			diff, err = s.folderTracker.ComputeDiff(ctx, wtPath)
			if err != nil {
				return protocol.DiffUpdatedPayload{}, mapOfficeSandboxError(err)
			}
			if wtID != "" {
				diff.WorktreeID = wtID
			} else {
				diff.WorktreeID = worktree.FolderWorktreeID(wtPath)
			}
			enrichDiffWithBackups(wtPath, &diff)
			return diff, nil
		}
		return protocol.DiffUpdatedPayload{}, err
	}
	if wtID != "" {
		diff.WorktreeID = wtID
	}
	enrichDiffWithBackups(wtPath, &diff)
	return diff, nil
}

func (s *Server) handleWorkspaceArtifacts(ctx context.Context, params protocol.WorkspaceArtifactsParams) (protocol.WorkspaceArtifactsResult, error) {
	proj, wtID, rootPath, err := s.resolveWorkspaceRoot(ctx, params.ProjectID, params.WorktreeID)
	if err != nil {
		return protocol.WorkspaceArtifactsResult{}, err
	}
	if !proj.IsGit() {
		s.ensureFolderBaseline(ctx, rootPath)
	}

	backups, _ := office.ListBackups(rootPath, "")
	res, err := s.folderTracker.ListArtifacts(ctx, rootPath, params.Query, params.Category, params.Limit, backups)
	if err != nil {
		return protocol.WorkspaceArtifactsResult{}, mapOfficeSandboxError(err)
	}
	res.ProjectID = proj.ID
	res.WorktreeID = wtID
	if res.Artifacts == nil {
		res.Artifacts = []protocol.ArtifactInfo{}
	}

	// Enrich changed status from current Git or Folder diff so both workspace types
	// surface live A/M badges consistently in the Artifacts panel.
	diffCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	diff, diffErr := s.computeWorkspaceDiff(diffCtx, &proj, wtID, rootPath)
	cancel()
	if diffErr == nil && len(diff.Files) > 0 {
		statusByPath := make(map[string]string, len(diff.Files))
		for _, f := range diff.Files {
			if f.Path != "" && f.Status != "" {
				statusByPath[f.Path] = f.Status
			}
		}
		for i := range res.Artifacts {
			if st, ok := statusByPath[res.Artifacts[i].Path]; ok {
				res.Artifacts[i].Status = st
			}
		}
	}

	return res, nil
}

func (s *Server) handleWorkspaceReadFile(ctx context.Context, params protocol.WorkspaceReadFileParams) (protocol.WorkspaceReadFileResult, error) {
	_, _, rootPath, err := s.resolveWorkspaceRoot(ctx, params.ProjectID, params.WorktreeID)
	if err != nil {
		return protocol.WorkspaceReadFileResult{}, err
	}
	if params.Offset < 0 {
		return protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "offset must be >= 0", nil)
	}

	absPath, relSlash, _, err := office.ResolveReadablePreviewPath(rootPath, params.Path, true)
	if err != nil {
		return protocol.WorkspaceReadFileResult{}, mapOfficeSandboxError(err)
	}
	if relSlash == "" {
		return protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path must reference a regular file", nil)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return protocol.WorkspaceReadFileResult{}, mapOfficeSandboxError(err)
	}
	if !info.Mode().IsRegular() {
		return protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path is not a regular file", map[string]any{"path": relSlash})
	}

	maxBytes := params.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultReadFileMaxBytes
	}
	if maxBytes > hardReadFileMaxBytes {
		maxBytes = hardReadFileMaxBytes
	}

	var sha256Hex string
	if info.Size() <= maxReadFileHashBytes {
		sha256Hex, _ = hashFileSHA256(absPath, maxReadFileHashBytes)
	}

	f, err := os.Open(absPath)
	if err != nil {
		return protocol.WorkspaceReadFileResult{}, mapOfficeSandboxError(err)
	}
	defer f.Close()

	size := info.Size()
	offset := params.Offset
	var chunk []byte
	if offset < size {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("seek %q: %v", relSlash, err), nil)
		}
		chunk, err = io.ReadAll(io.LimitReader(f, int64(maxBytes)))
		if err != nil {
			return protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("read %q: %v", relSlash, err), nil)
		}
	}
	eof := offset+int64(len(chunk)) >= size

	return protocol.WorkspaceReadFileResult{
		Path:       relSlash,
		Name:       filepath.Base(absPath),
		MimeType:   protocol.DetectMimeTypeByPath(relSlash),
		SizeBytes:  size,
		Offset:     offset,
		BytesRead:  len(chunk),
		DataBase64: base64.StdEncoding.EncodeToString(chunk),
		EOF:        eof,
		SHA256:     sha256Hex,
	}, nil
}

func (s *Server) handleWorkspacePreviewTable(ctx context.Context, params protocol.WorkspacePreviewTableParams) (protocol.WorkspaceTablePreview, error) {
	_, _, rootPath, err := s.resolveWorkspaceRoot(ctx, params.ProjectID, params.WorktreeID)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	absPath, relSlash, _, err := office.ResolveReadablePreviewPath(rootPath, params.Path, true)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, mapOfficeSandboxError(err)
	}
	if relSlash == "" {
		return protocol.WorkspaceTablePreview{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path must reference a regular file", nil)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, mapOfficeSandboxError(err)
	}
	if !info.Mode().IsRegular() {
		return protocol.WorkspaceTablePreview{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path is not a regular file", map[string]any{"path": relSlash})
	}

	ext := strings.ToLower(path.Ext(relSlash))
	var preview protocol.WorkspaceTablePreview
	switch ext {
	case ".xlsx", ".xlsm":
		preview, err = office.PreviewXLSX(absPath, params.Sheet, params.OffsetRow, params.MaxRows, params.MaxCols)
	case ".csv":
		preview, err = office.PreviewCSV(absPath, ',', params.OffsetRow, params.MaxRows, params.MaxCols)
	case ".tsv":
		preview, err = office.PreviewCSV(absPath, '\t', params.OffsetRow, params.MaxRows, params.MaxCols)
	case ".docx":
		preview, err = office.PreviewDOCX(absPath, 0)
	case ".md", ".markdown", ".mdx", ".txt":
		preview, err = previewTextDocument(absPath, relSlash)
	default:
		return protocol.WorkspaceTablePreview{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported preview format %q", ext),
			map[string]any{"path": relSlash, "ext": ext},
		)
	}
	if err != nil {
		return protocol.WorkspaceTablePreview{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("preview %q failed: %v", relSlash, err),
			map[string]any{"path": relSlash},
		)
	}
	preview.Path = relSlash
	return preview, nil
}

func previewTextDocument(absPath, relSlash string) (protocol.WorkspaceTablePreview, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, maxTextPreviewReadBytes+1))
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	truncated := false
	if len(raw) > maxTextPreviewReadBytes {
		raw = raw[:maxTextPreviewReadBytes]
		truncated = true
		// Trim trailing broken UTF-8 bytes after byte-cap slicing.
		for len(raw) > 0 && !utf8.Valid(raw) {
			raw = raw[:len(raw)-1]
		}
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		raw = raw[3:]
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if utf8.RuneCountInString(text) > maxTextPreviewRunes {
		text = truncateRunesDaemon(text, maxTextPreviewRunes)
		truncated = true
	}
	totalRows := 0
	if text != "" {
		totalRows = strings.Count(text, "\n") + 1
	}
	return protocol.WorkspaceTablePreview{
		Path:        relSlash,
		Format:      "text",
		TotalRows:   totalRows,
		TotalCols:   1,
		TextPreview: text,
		Truncated:   truncated,
	}, nil
}

func (s *Server) handleWorkspaceStageAttachment(ctx context.Context, params protocol.WorkspaceStageAttachmentParams) (protocol.WorkspaceStageAttachmentResult, error) {
	_, _, rootPath, err := s.resolveWorkspaceRoot(ctx, params.ProjectID, params.WorktreeID)
	if err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, err
	}
	fileName := strings.TrimSpace(params.FileName)
	if fileName == "" {
		return protocol.WorkspaceStageAttachmentResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "file_name is required", nil)
	}
	cleanedB64 := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, params.DataBase64)
	if len(cleanedB64) > (office.MaxStageFileBytes*4/3)+64 {
		return protocol.WorkspaceStageAttachmentResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, office.ErrAttachmentTooLarge.Error(), nil)
	}
	raw, err := base64.StdEncoding.DecodeString(cleanedB64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(cleanedB64)
		if err != nil {
			return protocol.WorkspaceStageAttachmentResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid data_base64: %v", err), nil)
		}
	}

	res, err := office.StageUploadedFile(rootPath, fileName, params.MimeType, raw)
	if err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, mapOfficeSandboxError(err)
	}
	return res, nil
}

func (s *Server) handleWorkspaceBackups(ctx context.Context, params protocol.WorkspaceBackupsParams) (protocol.WorkspaceBackupsResult, error) {
	_, _, rootPath, err := s.resolveWorkspaceRoot(ctx, params.ProjectID, params.WorktreeID)
	if err != nil {
		return protocol.WorkspaceBackupsResult{}, err
	}
	backups, err := office.ListBackups(rootPath, params.Path)
	if err != nil {
		return protocol.WorkspaceBackupsResult{}, mapOfficeSandboxError(err)
	}
	if backups == nil {
		backups = []protocol.WorkspaceBackupEntry{}
	}
	return protocol.WorkspaceBackupsResult{Backups: backups}, nil
}

func (s *Server) handleWorkspaceRestoreBackup(ctx context.Context, params protocol.WorkspaceRestoreBackupParams) (protocol.WorkspaceRestoreBackupResult, error) {
	proj, wtID, rootPath, err := s.resolveWorkspaceRoot(ctx, params.ProjectID, params.WorktreeID)
	if err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, err
	}
	backupID := strings.TrimSpace(params.BackupID)
	if backupID == "" {
		return protocol.WorkspaceRestoreBackupResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "backup_id is required", nil)
	}
	res, err := office.RestoreBackup(rootPath, backupID)
	if err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, mapOfficeSandboxError(err)
	}
	if s.orch != nil && s.orch.officeBackups != nil {
		s.orch.officeBackups.ClearPath(rootPath, res.RestoredPath)
	}

	// Refresh worktree diff state and notify bound sessions after restoration.
	if diff, diffErr := s.computeWorkspaceDiff(ctx, &proj, wtID, rootPath); diffErr == nil && wtID != "" {
		diff.WorktreeID = wtID
		if wt, getErr := s.store.GetWorktree(ctx, wtID); getErr == nil {
			wt.Additions = diff.TotalAdditions
			wt.Deletions = diff.TotalDeletions
			wt.ChangedFiles = len(diff.Files)
			wt.Dirty = diff.Patch != "" || len(diff.Files) > 0
			wt.UpdatedAt = time.Now().UTC()
			_ = s.store.UpsertWorktree(ctx, wt)
		}
		if s.orch != nil {
			s.orch.NotifyWorktreeMutated(ctx, wtID, diff)
		}
	}
	return res, nil
}

func (s *Server) handleMemoryDelete(ctx context.Context, params protocol.MemoryDeleteParams) (map[string]bool, error) {
	projectID := strings.TrimSpace(params.ProjectID)
	scope := strings.TrimSpace(params.Scope)
	key := strings.TrimSpace(params.Key)
	if projectID == "" || scope == "" || key == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_id, scope, and key are required", nil)
	}
	if !isValidMemoryScope(scope) {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid memory scope %q", scope), nil)
	}
	if isInternalMemoryKey(key) {
		return nil, protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			fmt.Sprintf("memory key %q is reserved for internal daemon state", key),
			map[string]any{"key": key},
		)
	}
	if err := s.store.DeleteMemoryByKey(ctx, projectID, scope, key); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

type officeToolchainParams struct {
	Force bool `json:"force,omitempty"`
}

func (s *Server) handleDaemonOfficeToolchain(ctx context.Context, params officeToolchainParams) protocol.OfficeToolchainReport {
	if !params.Force {
		s.toolchainMu.Lock()
		cached := s.toolchainCache
		cachedAt := s.toolchainCachedAt
		s.toolchainMu.Unlock()
		if !cachedAt.IsZero() && time.Since(cachedAt) < officeToolchainCacheTTL {
			return cloneOfficeToolchainReport(cached)
		}
	}

	report := office.ProbeOfficeToolchain(ctx)
	if report.Tools == nil {
		report.Tools = []protocol.OfficeToolStatus{}
	}

	s.toolchainMu.Lock()
	s.toolchainCache = cloneOfficeToolchainReport(report)
	s.toolchainCachedAt = time.Now().UTC()
	s.toolchainMu.Unlock()
	return report
}

func cloneOfficeToolchainReport(r protocol.OfficeToolchainReport) protocol.OfficeToolchainReport {
	cp := r
	if r.Tools != nil {
		cp.Tools = append([]protocol.OfficeToolStatus(nil), r.Tools...)
	} else {
		cp.Tools = []protocol.OfficeToolStatus{}
	}
	return cp
}
