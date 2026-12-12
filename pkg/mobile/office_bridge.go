package mobile

import (
	"encoding/json"
	"strings"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

// SetProjectProfileJSON updates projectID's workspace UX profile ("auto", "code", or "office")
// on hostID and returns the updated protocol.Project JSON.
func (b *Bridge) SetProjectProfileJSON(hostID, projectID, workspaceProfile string) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	proj, err := b.pool.SetProjectProfile(
		ctx,
		hostID,
		projectID,
		protocol.WorkspaceProfile(strings.TrimSpace(workspaceProfile)),
	)
	if err != nil {
		return "", err
	}
	return marshalJSONString(proj)
}

// ListWorkspaceArtifactsJSON lists and filters workspace files and office/document deliverables
// on hostID, returning the serialized protocol.WorkspaceArtifactsResult JSON.
func (b *Bridge) ListWorkspaceArtifactsJSON(
	hostID, projectID, worktreeID, query, category string,
	limit int,
) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListWorkspaceArtifacts(ctx, hostID, protocol.WorkspaceArtifactsParams{
		ProjectID:  projectID,
		WorktreeID: worktreeID,
		Query:      query,
		Category:   category,
		Limit:      limit,
	})
	if err != nil {
		return "", err
	}
	if res.Artifacts == nil {
		res.Artifacts = []protocol.ArtifactInfo{}
	}
	return marshalJSONString(res)
}

// ReadWorkspaceFileChunkJSON fetches a bounded base64-encoded chunk of filePath on hostID
// and returns the serialized protocol.WorkspaceReadFileResult JSON.
func (b *Bridge) ReadWorkspaceFileChunkJSON(
	hostID, projectID, worktreeID, filePath string,
	offset int64,
	maxBytes int,
) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ReadWorkspaceFileChunk(ctx, hostID, protocol.WorkspaceReadFileParams{
		ProjectID:  projectID,
		WorktreeID: worktreeID,
		Path:       filePath,
		Offset:     offset,
		MaxBytes:   maxBytes,
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// PreviewWorkspaceTableJSON fetches a bounded spreadsheet grid or document text preview for
// filePath on hostID and returns the serialized protocol.WorkspaceTablePreview JSON.
func (b *Bridge) PreviewWorkspaceTableJSON(
	hostID, projectID, worktreeID, filePath, sheet string,
	offsetRow, maxRows, maxCols int,
) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.PreviewWorkspaceTable(ctx, hostID, protocol.WorkspacePreviewTableParams{
		ProjectID:  projectID,
		WorktreeID: worktreeID,
		Path:       filePath,
		Sheet:      sheet,
		OffsetRow:  offsetRow,
		MaxRows:    maxRows,
		MaxCols:    maxCols,
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// StageWorkspaceAttachmentJSON uploads a base64-encoded file into the workspace staging inbox
// on hostID and returns the serialized protocol.WorkspaceStageAttachmentResult JSON.
func (b *Bridge) StageWorkspaceAttachmentJSON(
	hostID, projectID, worktreeID, fileName, mimeType, dataBase64 string,
) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.StageWorkspaceAttachment(ctx, hostID, protocol.WorkspaceStageAttachmentParams{
		ProjectID:  projectID,
		WorktreeID: worktreeID,
		FileName:   fileName,
		MimeType:   mimeType,
		DataBase64: dataBase64,
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// ListWorkspaceBackupsJSON lists available automatic or manual file backups in a workspace
// on hostID and returns the serialized protocol.WorkspaceBackupsResult JSON.
func (b *Bridge) ListWorkspaceBackupsJSON(
	hostID, projectID, worktreeID, filePath string,
) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListWorkspaceBackups(ctx, hostID, protocol.WorkspaceBackupsParams{
		ProjectID:  projectID,
		WorktreeID: worktreeID,
		Path:       filePath,
	})
	if err != nil {
		return "", err
	}
	if res.Backups == nil {
		res.Backups = []protocol.WorkspaceBackupEntry{}
	}
	return marshalJSONString(res)
}

// RestoreWorkspaceBackupJSON restores a workspace file from backupID on hostID and returns
// the serialized protocol.WorkspaceRestoreBackupResult JSON.
func (b *Bridge) RestoreWorkspaceBackupJSON(
	hostID, projectID, worktreeID, backupID string,
) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.RestoreWorkspaceBackup(ctx, hostID, protocol.WorkspaceRestoreBackupParams{
		ProjectID:  projectID,
		WorktreeID: worktreeID,
		BackupID:   backupID,
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// DeleteMemory deletes a persisted structured memory entry by project, scope, and key on hostID.
func (b *Bridge) DeleteMemory(hostID, projectID, scope, key string) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.DeleteMemory(ctx, hostID, protocol.MemoryDeleteParams{
		ProjectID: projectID,
		Scope:     scope,
		Key:       key,
	})
}

// ProbeOfficeToolchainJSON probes host Python and office/document processing tools on hostID
// and returns the serialized protocol.OfficeToolchainReport JSON.
func (b *Bridge) ProbeOfficeToolchainJSON(hostID string, force bool) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ProbeOfficeToolchain(ctx, hostID, force)
	if err != nil {
		return "", err
	}
	if res.Tools == nil {
		res.Tools = []protocol.OfficeToolStatus{}
	}
	return marshalJSONString(res)
}

// -----------------------------------------------------------------------------
// Layer 1 Stateless Office / Document Presenter Helpers
// -----------------------------------------------------------------------------

// OrderDiffFilesForProfileJSON orders a JSON array of protocol.DiffFileStat using
// client.OrderDiffFilesForProfile (`mode`: "smart"|"alpha", `profile`: "auto"|"code"|"office")
// and returns a JSON array of protocol.OrderedDiffFile.
func (b *Bridge) OrderDiffFilesForProfileJSON(filesJSON, mode, profile string) (string, error) {
	var files []protocol.DiffFileStat
	if strings.TrimSpace(filesJSON) != "" {
		if err := json.Unmarshal([]byte(filesJSON), &files); err != nil {
			return "", err
		}
	}
	ordered := client.OrderDiffFilesForProfile(
		files,
		mode,
		protocol.WorkspaceProfile(strings.TrimSpace(profile)),
	)
	if ordered == nil {
		ordered = []protocol.OrderedDiffFile{}
	}
	return marshalJSONString(ordered)
}

// ExtractMarkdownTablesJSON extracts all GFM pipe tables outside fenced code blocks
// and returns a JSON array of protocol.MarkdownTable.
func (b *Bridge) ExtractMarkdownTablesJSON(markdown string) (string, error) {
	tables := client.ExtractMarkdownTables(markdown)
	if tables == nil {
		tables = []protocol.MarkdownTable{}
	}
	return marshalJSONString(tables)
}

// FormatMarkdownTableTSV unmarshals a protocol.MarkdownTable JSON object and formats it as
// tab-separated text ready for direct paste into Excel, WPS, or Sheets.
func (b *Bridge) FormatMarkdownTableTSV(tableJSON string) (string, error) {
	var tbl protocol.MarkdownTable
	if err := json.Unmarshal([]byte(tableJSON), &tbl); err != nil {
		return "", err
	}
	return client.FormatMarkdownTableTSV(tbl), nil
}

// FormatMarkdownTableCSV unmarshals a protocol.MarkdownTable JSON object and formats it as
// RFC 4180 CSV with an optional UTF-8 BOM for CJK compatibility in Windows Excel.
func (b *Bridge) FormatMarkdownTableCSV(tableJSON string, withBOM bool) (string, error) {
	var tbl protocol.MarkdownTable
	if err := json.Unmarshal([]byte(tableJSON), &tbl); err != nil {
		return "", err
	}
	return client.FormatMarkdownTableCSV(tbl, withBOM), nil
}

// StripMarkdownToPlainText converts Markdown into clean plain text suitable for pasting
// into Word, Email, WeChat, or Feishu.
func (b *Bridge) StripMarkdownToPlainText(markdown string) string {
	return client.StripMarkdownToPlainText(markdown)
}

// ExtractMarkdownOutlineJSON extracts H1–H6 headings outside code fences and returns a
// JSON array of protocol.OutlineHeading.
func (b *Bridge) ExtractMarkdownOutlineJSON(markdown string) (string, error) {
	headings := client.ExtractMarkdownOutline(markdown)
	if headings == nil {
		headings = []protocol.OutlineHeading{}
	}
	return marshalJSONString(headings)
}
