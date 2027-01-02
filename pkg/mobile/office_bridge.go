package mobile

import (
	"encoding/json"
	"strings"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

// ListWorkspaceArtifactsJSON lists and filters workspace files and office/document deliverables
// on hostID, returning the serialized protocol.WorkspaceArtifactsResult JSON.
func (b *Bridge) ListWorkspaceArtifactsJSON(
	hostID, projectID, worktreeID, query, category string,
	limit int,
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListWorkspaceArtifactsJSON")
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
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ReadWorkspaceFileChunkJSON")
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
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.PreviewWorkspaceTableJSON")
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
// Payloads larger than the 25 MiB staging cap (internal/office.MaxStageFileBytes) are rejected
// locally so the oversized base64 body never enters an RPC frame.
func (b *Bridge) StageWorkspaceAttachmentJSON(
	hostID, projectID, worktreeID, fileName, mimeType, dataBase64 string,
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.StageWorkspaceAttachmentJSON")
	const maxStageFileBytes = 25 << 20 // internal/office.MaxStageFileBytes
	maxB64 := maxStageFileBytes*4/3 + 16
	if len(dataBase64) > maxB64 {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "attachment exceeds 25 MiB staging limit", map[string]any{
			"max_bytes": maxStageFileBytes,
			"b64_len":   len(dataBase64),
		})
	}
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
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListWorkspaceBackupsJSON")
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
) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RestoreWorkspaceBackupJSON")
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
func (b *Bridge) DeleteMemory(hostID, projectID, scope, key string) (err error) {
	defer recoverErr(&err, "Bridge.DeleteMemory")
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
func (b *Bridge) ProbeOfficeToolchainJSON(hostID string, force bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ProbeOfficeToolchainJSON")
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

// OrderDiffFilesForWorkspaceJSON orders a JSON array of protocol.DiffFileStat using
// client.OrderDiffFilesForWorkspace (`mode`: "smart"|"alpha", `workspaceKind`: "git"|"folder")
// and returns a JSON array of protocol.OrderedDiffFile.
func (b *Bridge) OrderDiffFilesForWorkspaceJSON(filesJSON, mode, workspaceKind string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.OrderDiffFilesForWorkspaceJSON")
	var files []protocol.DiffFileStat
	if strings.TrimSpace(filesJSON) != "" {
		if err := json.Unmarshal([]byte(filesJSON), &files); err != nil {
			return "", err
		}
	}
	ordered := client.OrderDiffFilesForWorkspace(
		files,
		mode,
		protocol.WorkspaceKind(strings.ToLower(strings.TrimSpace(workspaceKind))),
	)
	if ordered == nil {
		ordered = []protocol.OrderedDiffFile{}
	}
	return marshalJSONString(ordered)
}

// ExtractMarkdownTablesJSON extracts all GFM pipe tables outside fenced code blocks
// and returns a JSON array of protocol.MarkdownTable.
func (b *Bridge) ExtractMarkdownTablesJSON(markdown string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ExtractMarkdownTablesJSON")
	tables := client.ExtractMarkdownTables(markdown)
	if tables == nil {
		tables = []protocol.MarkdownTable{}
	}
	return marshalJSONString(tables)
}

// FormatMarkdownTableTSV unmarshals a protocol.MarkdownTable JSON object and formats it as
// tab-separated text ready for direct paste into Excel, WPS, or Sheets.
func (b *Bridge) FormatMarkdownTableTSV(tableJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.FormatMarkdownTableTSV")
	var tbl protocol.MarkdownTable
	if err := json.Unmarshal([]byte(tableJSON), &tbl); err != nil {
		return "", err
	}
	return strings.ToValidUTF8(client.FormatMarkdownTableTSV(tbl), "\uFFFD"), nil
}

// FormatMarkdownTableCSV unmarshals a protocol.MarkdownTable JSON object and formats it as
// RFC 4180 CSV with an optional UTF-8 BOM for CJK compatibility in Windows Excel.
func (b *Bridge) FormatMarkdownTableCSV(tableJSON string, withBOM bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.FormatMarkdownTableCSV")
	var tbl protocol.MarkdownTable
	if err := json.Unmarshal([]byte(tableJSON), &tbl); err != nil {
		return "", err
	}
	return strings.ToValidUTF8(client.FormatMarkdownTableCSV(tbl, withBOM), "\uFFFD"), nil
}

// StripMarkdownToPlainText converts Markdown into clean plain text suitable for pasting
// into Word, Email, WeChat, or Feishu.
func (b *Bridge) StripMarkdownToPlainText(markdown string) (_ string) {
	defer recoverSilent("Bridge.StripMarkdownToPlainText")
	return strings.ToValidUTF8(client.StripMarkdownToPlainText(markdown), "\uFFFD")
}

// ExtractMarkdownOutlineJSON extracts H1–H6 headings outside code fences and returns a
// JSON array of protocol.OutlineHeading.
func (b *Bridge) ExtractMarkdownOutlineJSON(markdown string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ExtractMarkdownOutlineJSON")
	headings := client.ExtractMarkdownOutline(markdown)
	if headings == nil {
		headings = []protocol.OutlineHeading{}
	}
	return marshalJSONString(headings)
}
