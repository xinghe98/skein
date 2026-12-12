package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultReadWorkspaceChunkBytes    = 256 * 1024
	defaultReadWorkspaceMaxTotalBytes = 10 * 1024 * 1024
)

// SetProjectProfile updates a project's workspace UX profile ("auto", "code", or "office")
// on hostID, synchronizes the updated Project into projected Pool state, and notifies subscribers.
func (p *Pool) SetProjectProfile(
	ctx context.Context,
	hostID, projectID string,
	profile protocol.WorkspaceProfile,
) (protocol.Project, error) {
	trimmedProjectID := strings.TrimSpace(projectID)
	if trimmedProjectID == "" {
		return protocol.Project{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"project_id must not be empty",
			nil,
		)
	}
	normalizedProfile := protocol.WorkspaceProfile(strings.ToLower(strings.TrimSpace(string(profile))))
	if !normalizedProfile.Valid() {
		return protocol.Project{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported workspace_profile %q", profile),
			map[string]any{"workspace_profile": string(profile)},
		)
	}

	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.Project{}, err
	}

	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodProjectSetProfile, protocol.ProjectSetProfileParams{
		ProjectID:        trimmedProjectID,
		WorkspaceProfile: normalizedProfile,
	}, &raw); err != nil {
		return protocol.Project{}, err
	}

	var proj protocol.Project
	if err := decodeSingleOrWrapped(raw, "project", &proj); err != nil {
		return protocol.Project{}, err
	}

	trimmedHostID := strings.TrimSpace(hostID)
	updated := false

	p.mu.Lock()
	if proj.ID != "" {
		if trimmedHostID != "" {
			proj.HostID = trimmedHostID
		}
		if proj.WorkspaceProfile == "" {
			proj.WorkspaceProfile = normalizedProfile
		}
		if existing, exists := p.proj.projects[proj.ID]; exists && proj.WorkspaceKind == "" {
			proj.WorkspaceKind = existing.WorkspaceKind
		}
		p.proj.projects[proj.ID] = proj
		p.proj.projectHosts[proj.ID] = trimmedHostID
		updated = true
	} else if existing, exists := p.proj.projects[trimmedProjectID]; exists {
		existing.WorkspaceProfile = normalizedProfile
		if trimmedHostID != "" {
			existing.HostID = trimmedHostID
		}
		p.proj.projects[trimmedProjectID] = existing
		p.proj.projectHosts[trimmedProjectID] = trimmedHostID
		proj = existing
		updated = true
	}
	p.mu.Unlock()

	if updated {
		p.notifySubscribers()
	}
	return proj, nil
}

// ListWorkspaceArtifacts fetches ranked files and office/document deliverables for a project or worktree.
func (p *Pool) ListWorkspaceArtifacts(
	ctx context.Context,
	hostID string,
	params protocol.WorkspaceArtifactsParams,
) (protocol.WorkspaceArtifactsResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorkspaceArtifactsResult{}, err
	}
	var res protocol.WorkspaceArtifactsResult
	if err := conn.Call(ctx, protocol.MethodWorkspaceArtifacts, params, &res); err != nil {
		return protocol.WorkspaceArtifactsResult{}, err
	}
	if res.Artifacts == nil {
		res.Artifacts = []protocol.ArtifactInfo{}
	}
	return res, nil
}

// ReadWorkspaceFileChunk reads a single bounded byte chunk of a workspace file on hostID.
func (p *Pool) ReadWorkspaceFileChunk(
	ctx context.Context,
	hostID string,
	params protocol.WorkspaceReadFileParams,
) (protocol.WorkspaceReadFileResult, error) {
	if strings.TrimSpace(params.Path) == "" {
		return protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"path must not be empty",
			nil,
		)
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorkspaceReadFileResult{}, err
	}
	var res protocol.WorkspaceReadFileResult
	if err := conn.Call(ctx, protocol.MethodWorkspaceReadFile, params, &res); err != nil {
		return protocol.WorkspaceReadFileResult{}, err
	}
	return res, nil
}

// ReadWorkspaceFileAll fetches sequential chunks of a workspace file until EOF or maxTotalBytes.
// When maxTotalBytes <= 0, defaultReadWorkspaceMaxTotalBytes (10 MiB) is applied.
func (p *Pool) ReadWorkspaceFileAll(
	ctx context.Context,
	hostID, projectID, worktreeID, filePath string,
	maxTotalBytes int64,
) ([]byte, protocol.WorkspaceReadFileResult, error) {
	trimmedPath := strings.TrimSpace(filePath)
	if trimmedPath == "" {
		return nil, protocol.WorkspaceReadFileResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"path must not be empty",
			nil,
		)
	}
	if maxTotalBytes <= 0 {
		maxTotalBytes = defaultReadWorkspaceMaxTotalBytes
	}

	var (
		buf        []byte
		meta       protocol.WorkspaceReadFileResult
		offset     int64
		reachedEOF bool
	)

	for {
		if ctx != nil && ctx.Err() != nil {
			return nil, protocol.WorkspaceReadFileResult{}, ctx.Err()
		}
		remaining := maxTotalBytes - int64(len(buf))
		if remaining <= 0 {
			break
		}
		reqMax := int64(defaultReadWorkspaceChunkBytes)
		if remaining < reqMax {
			reqMax = remaining
		}

		chunk, err := p.ReadWorkspaceFileChunk(ctx, hostID, protocol.WorkspaceReadFileParams{
			ProjectID:  projectID,
			WorktreeID: worktreeID,
			Path:       trimmedPath,
			Offset:     offset,
			MaxBytes:   int(reqMax),
		})
		if err != nil {
			return nil, protocol.WorkspaceReadFileResult{}, err
		}

		if meta.Path == "" {
			meta.Path = chunk.Path
		}
		if meta.Name == "" {
			meta.Name = chunk.Name
		}
		if meta.MimeType == "" {
			meta.MimeType = chunk.MimeType
		}
		if chunk.SizeBytes > meta.SizeBytes {
			meta.SizeBytes = chunk.SizeBytes
		}
		if meta.SHA256 == "" && chunk.SHA256 != "" {
			meta.SHA256 = chunk.SHA256
		}

		var decoded []byte
		if chunk.DataBase64 != "" {
			decoded, err = base64.StdEncoding.DecodeString(chunk.DataBase64)
			if err != nil {
				return nil, protocol.WorkspaceReadFileResult{}, fmt.Errorf("client: decode workspace file chunk: %w", err)
			}
		}

		clipped := false
		if int64(len(decoded)) > remaining {
			decoded = decoded[:remaining]
			clipped = true
		}
		buf = append(buf, decoded...)
		offset += int64(len(decoded))

		if chunk.EOF && !clipped {
			reachedEOF = true
			break
		}
		if clipped || int64(len(buf)) >= maxTotalBytes {
			reachedEOF = false
			break
		}
		if len(decoded) == 0 {
			reachedEOF = chunk.EOF
			break
		}
	}

	if meta.Path == "" {
		meta.Path = trimmedPath
	}
	meta.Offset = 0
	meta.BytesRead = len(buf)
	meta.DataBase64 = ""
	meta.EOF = reachedEOF
	if buf == nil {
		buf = []byte{}
	}
	return buf, meta, nil
}

// PreviewWorkspaceTable fetches a bounded spreadsheet grid or document text preview on hostID.
func (p *Pool) PreviewWorkspaceTable(
	ctx context.Context,
	hostID string,
	params protocol.WorkspacePreviewTableParams,
) (protocol.WorkspaceTablePreview, error) {
	if strings.TrimSpace(params.Path) == "" {
		return protocol.WorkspaceTablePreview{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"path must not be empty",
			nil,
		)
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	var res protocol.WorkspaceTablePreview
	if err := conn.Call(ctx, protocol.MethodWorkspacePreviewTable, params, &res); err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	return res, nil
}

// StageWorkspaceAttachment uploads a base64-encoded client file into the workspace staging inbox.
func (p *Pool) StageWorkspaceAttachment(
	ctx context.Context,
	hostID string,
	params protocol.WorkspaceStageAttachmentParams,
) (protocol.WorkspaceStageAttachmentResult, error) {
	if strings.TrimSpace(params.FileName) == "" {
		return protocol.WorkspaceStageAttachmentResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"file_name must not be empty",
			nil,
		)
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, err
	}
	var res protocol.WorkspaceStageAttachmentResult
	if err := conn.Call(ctx, protocol.MethodWorkspaceStageAttachment, params, &res); err != nil {
		return protocol.WorkspaceStageAttachmentResult{}, err
	}
	return res, nil
}

// ListWorkspaceBackups fetches available automatic or manual file backups in a workspace.
func (p *Pool) ListWorkspaceBackups(
	ctx context.Context,
	hostID string,
	params protocol.WorkspaceBackupsParams,
) (protocol.WorkspaceBackupsResult, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorkspaceBackupsResult{}, err
	}
	var res protocol.WorkspaceBackupsResult
	if err := conn.Call(ctx, protocol.MethodWorkspaceBackups, params, &res); err != nil {
		return protocol.WorkspaceBackupsResult{}, err
	}
	if res.Backups == nil {
		res.Backups = []protocol.WorkspaceBackupEntry{}
	}
	return res, nil
}

// RestoreWorkspaceBackup restores a workspace file from a recorded backup snapshot on hostID.
func (p *Pool) RestoreWorkspaceBackup(
	ctx context.Context,
	hostID string,
	params protocol.WorkspaceRestoreBackupParams,
) (protocol.WorkspaceRestoreBackupResult, error) {
	if strings.TrimSpace(params.BackupID) == "" {
		return protocol.WorkspaceRestoreBackupResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"backup_id must not be empty",
			nil,
		)
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, err
	}
	var res protocol.WorkspaceRestoreBackupResult
	if err := conn.Call(ctx, protocol.MethodWorkspaceRestoreBackup, params, &res); err != nil {
		return protocol.WorkspaceRestoreBackupResult{}, err
	}
	return res, nil
}

// DeleteMemory deletes a backend-persisted structured memory entry by project, scope, and key.
func (p *Pool) DeleteMemory(
	ctx context.Context,
	hostID string,
	params protocol.MemoryDeleteParams,
) error {
	if strings.TrimSpace(params.ProjectID) == "" || strings.TrimSpace(params.Key) == "" {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"project_id and key must not be empty",
			nil,
		)
	}
	conn, err := p.activeConn(hostID)
	if err != nil {
		return err
	}
	return conn.Call(ctx, protocol.MethodMemoryDelete, params, nil)
}

// ProbeOfficeToolchain queries host Python and office/document toolchain availability via daemon.office_toolchain.
func (p *Pool) ProbeOfficeToolchain(
	ctx context.Context,
	hostID string,
	force bool,
) (protocol.OfficeToolchainReport, error) {
	conn, err := p.activeConn(hostID)
	if err != nil {
		return protocol.OfficeToolchainReport{}, err
	}
	var res protocol.OfficeToolchainReport
	if err := conn.Call(ctx, protocol.MethodDaemonOfficeToolchain, map[string]any{
		"force": force,
	}, &res); err != nil {
		return protocol.OfficeToolchainReport{}, err
	}
	if res.Tools == nil {
		res.Tools = []protocol.OfficeToolStatus{}
	}
	return res, nil
}

// -----------------------------------------------------------------------------
// Layer 1 Shared Office / Document Presenter Helpers
// -----------------------------------------------------------------------------

// OrderDiffFilesForProfile orders changed files using profile-aware importance rules
// shared identically across desktop and mobile clients.
func OrderDiffFilesForProfile(
	files []protocol.DiffFileStat,
	mode string,
	profile protocol.WorkspaceProfile,
) []protocol.OrderedDiffFile {
	ordered := protocol.OrderDiffFilesForProfile(files, mode, profile)
	if ordered == nil {
		return []protocol.OrderedDiffFile{}
	}
	return ordered
}

// ExtractMarkdownTables parses all GFM pipe tables outside fenced code blocks.
func ExtractMarkdownTables(markdown string) []protocol.MarkdownTable {
	tables := protocol.ExtractMarkdownTables(markdown)
	if tables == nil {
		return []protocol.MarkdownTable{}
	}
	return tables
}

// FormatMarkdownTableTSV formats a parsed Markdown table as Excel/WPS/Sheets-ready TSV text.
func FormatMarkdownTableTSV(tbl protocol.MarkdownTable) string {
	return protocol.FormatTableTSV(tbl)
}

// FormatMarkdownTableCSV formats a parsed Markdown table as RFC 4180 CSV with optional UTF-8 BOM.
func FormatMarkdownTableCSV(tbl protocol.MarkdownTable, withUTF8BOM bool) string {
	return protocol.FormatTableCSV(tbl, withUTF8BOM)
}

// StripMarkdownToPlainText converts Markdown into clean plain text suitable for Word/Email/Chat paste.
func StripMarkdownToPlainText(markdown string) string {
	return protocol.StripMarkdownToPlainText(markdown)
}

// ExtractMarkdownOutline extracts H1–H6 headings outside code fences with stable CJK-friendly slugs.
func ExtractMarkdownOutline(markdown string) []protocol.OutlineHeading {
	headings := protocol.ExtractMarkdownOutline(markdown)
	if headings == nil {
		return []protocol.OutlineHeading{}
	}
	return headings
}
