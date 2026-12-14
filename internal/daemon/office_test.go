package daemon_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/pkg/protocol"
)

func buildOfficeTestXLSX(t *testing.T, revenueVal string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := map[string]string{
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="季度汇总" sheetId="1" r:id="rId1"/>
    <sheet name="Details" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="5" uniqueCount="5">
  <si><t>部门</t></si>
  <si><t>营收</t></si>
  <si><t>状态</t></si>
  <si><t>华东销售部</t></si>
  <si><t>研发中心</t></si>
</sst>`,
		"xl/worksheets/sheet1.xml": fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="s"><v>2</v></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>3</v></c>
      <c r="B2"><v>%s</v></c>
      <c r="C2" t="inlineStr"><is><t>完成</t></is></c>
    </row>
    <row r="3">
      <c r="A3" t="s"><v>4</v></c>
      <c r="B3"><v>950</v></c>
      <c r="C3" t="inlineStr"><is><t>进行中</t></is></c>
    </row>
  </sheetData>
</worksheet>`, revenueVal),
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>Item</t></is></c>
      <c r="B1" t="inlineStr"><is><t>Qty</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>License</t></is></c>
      <c r="B2"><v>42</v></c>
    </row>
  </sheetData>
</worksheet>`,
	}

	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close xlsx zip: %v", err)
	}
	return buf.Bytes()
}

func buildOfficeTestDOCX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:t>季度经营复盘</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:t>本季度重点达成财务与交付目标。</w:t></w:r>
    </w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>指标</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>完成值</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>毛利率</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>42.5%</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`

	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatalf("create docx entry: %v", err)
	}
	if _, err := w.Write([]byte(docXML)); err != nil {
		t.Fatalf("write docx entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close docx zip: %v", err)
	}
	return buf.Bytes()
}

func TestDaemonOfficeFolderWorkspaceLifecycleDiffAndArtifacts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	// Plain non-Git folder containing initial notes.
	folder := t.TempDir()
	notesPath := filepath.Join(folder, "notes.md")
	if err := os.WriteFile(notesPath, []byte("# Meeting Notes\n\nInitial draft.\n"), 0o644); err != nil {
		t.Fatalf("write notes.md: %v", err)
	}

	var opened daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: folder,
		Name: "Q4 经营资料",
	}, &opened); err != nil {
		t.Fatalf("project.open on plain folder: %v", err)
	}
	if opened.WorkspaceKind != protocol.WorkspaceKindFolder {
		t.Fatalf("WorkspaceKind = %q, want %q", opened.WorkspaceKind, protocol.WorkspaceKindFolder)
	}
	if opened.DefaultBranch != "" {
		t.Fatalf("DefaultBranch = %q, want empty for folder workspace", opened.DefaultBranch)
	}
	if opened.IsGit() {
		t.Fatalf("opened.IsGit() = true, want false for folder workspace")
	}
	if opened.EffectiveWorkspaceKind() != protocol.WorkspaceKindFolder {
		t.Fatalf("EffectiveWorkspaceKind() = %q, want %q", opened.EffectiveWorkspaceKind(), protocol.WorkspaceKindFolder)
	}
	if len(opened.Worktrees) != 1 || !opened.Worktrees[0].IsMain || opened.Worktrees[0].Branch != "" {
		t.Fatalf("unexpected synthetic main worktree: %+v", opened.Worktrees)
	}
	wt := opened.Worktrees[0]

	// Re-opening must preserve WorkspaceKindFolder.
	var reopened daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: folder}, &reopened); err != nil {
		t.Fatalf("reopen project.open: %v", err)
	}
	if reopened.WorkspaceKind != protocol.WorkspaceKindFolder || reopened.IsGit() {
		t.Fatalf("reopened WorkspaceKind = %q, want %q", reopened.WorkspaceKind, protocol.WorkspaceKindFolder)
	}

	// worktree.list returns synthetic main worktree; worktree.branches returns empty cleanly.
	var wtList []protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: opened.ID}, &wtList); err != nil {
		t.Fatalf("worktree.list: %v", err)
	}
	if len(wtList) != 1 || wtList[0].ID != wt.ID || wtList[0].Dirty {
		t.Fatalf("unexpected initial worktree.list: %+v", wtList)
	}

	var branches []protocol.BranchRef
	if err := cli.Call(ctx, protocol.MethodWorktreeBranches, daemon.ProjectIDParams{ProjectID: opened.ID}, &branches); err != nil {
		t.Fatalf("worktree.branches on folder project should succeed cleanly, got: %v", err)
	}
	if len(branches) != 0 {
		t.Fatalf("expected empty branches slice on folder project, got %+v", branches)
	}

	// Git-only worktree/merge/hunk/remove/CreateWorktree operations reject cleanly with ErrCapabilityUnsupported.
	err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{ProjectID: opened.ID, Branch: "feat/x"}, nil)
	assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

	err = cli.Call(ctx, protocol.MethodWorktreeMerge, daemon.WorktreeMergeParams{ProjectID: opened.ID, SourceBranch: "a", TargetBranch: "b", Strategy: "squash"}, nil)
	assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

	err = cli.Call(ctx, protocol.MethodWorktreeRemove, daemon.WorktreeRemoveParams{ProjectID: opened.ID, WorktreeID: wt.ID}, nil)
	assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

	err = cli.Call(ctx, protocol.MethodWorktreeApplyHunk, daemon.WorktreeHunkParams{WorktreeID: wt.ID, Patch: "@@ -1 +1 @@\n"}, nil)
	assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

	err = cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:      opened.ID,
		Title:          "Bad Git Worktree Session",
		Harness:        protocol.HarnessCodex,
		CreateWorktree: true,
		WorktreeBranch: "feat/no-git",
	}, nil)
	assertRPCError(t, err, protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported)

	// Subscribe to events before starting a session on the folder project.
	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	// Creating a normal session (CreateWorktree: false) works cleanly.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: opened.ID,
		Title:     "Q4 财报整理",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create on folder project: %v", err)
	}
	if sess.WorktreeID != wt.ID {
		t.Fatalf("unexpected folder session worktree: wt=%q want=%q", sess.WorktreeID, wt.ID)
	}

	// During the turn, modify notes.md and create a new binary .xlsx deliverable.
	xlsxBytes := buildOfficeTestXLSX(t, "1280.5")
	h := drv.HandleForSession(sess.ID)
	h.onTurnStart = func(_ *peerTestHandle, _ adapter.TurnRequest) {
		_ = os.WriteFile(notesPath, []byte("# Meeting Notes\n\nInitial draft.\nAdded Q4 revenue table.\n"), 0o644)
		_ = os.WriteFile(filepath.Join(folder, "Q4财务汇总.xlsx"), xlsxBytes, 0o644)
	}

	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "生成 Q4 财务汇总表并更新会议纪要",
		},
	}, &turnRes); err != nil {
		t.Fatalf("turn.start: %v", err)
	}

	// Post-turn diff reconciliation MUST emit EventDiffUpdated for non-Git folder workspaces too!
	diffEnv := cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sess.ID && env.Type == protocol.EventDiffUpdated
	})
	var evDiff protocol.DiffUpdatedPayload
	if err := json.Unmarshal(diffEnv.Payload, &evDiff); err != nil {
		t.Fatalf("unmarshal EventDiffUpdated: %v", err)
	}
	if len(evDiff.Files) < 2 {
		t.Fatalf("expected >= 2 changed files in EventDiffUpdated, got %+v", evDiff.Files)
	}

	// Verify worktree.diff returns both text patch and binary .xlsx metadata.
	var diff protocol.DiffUpdatedPayload
	if err := cli.Call(ctx, protocol.MethodWorktreeDiff, daemon.WorktreeDiffParams{WorktreeID: wt.ID}, &diff); err != nil {
		t.Fatalf("worktree.diff on folder: %v", err)
	}
	if !strings.Contains(diff.Patch, "+Added Q4 revenue table.") {
		t.Fatalf("expected unified patch for notes.md, got:\n%s", diff.Patch)
	}
	var foundXLSX, foundNotes bool
	for _, f := range diff.Files {
		switch f.Path {
		case "Q4财务汇总.xlsx":
			foundXLSX = true
			if !f.Binary || f.Status != "A" || f.Category != protocol.ArtifactCategorySpreadsheet || f.SizeBytes != int64(len(xlsxBytes)) || f.MimeType == "" {
				t.Fatalf("unexpected xlsx DiffFileStat: %+v", f)
			}
		case "notes.md":
			foundNotes = true
			if f.Binary || f.Status != "M" || f.Additions < 1 {
				t.Fatalf("unexpected notes.md DiffFileStat: %+v", f)
			}
		}
	}
	if !foundXLSX || !foundNotes {
		t.Fatalf("missing expected diff files (xlsx=%v notes=%v): %+v", foundXLSX, foundNotes, diff.Files)
	}

	// Verify workspace.artifacts lists both files with live Status badges and previewable flags.
	var artifacts protocol.WorkspaceArtifactsResult
	if err := cli.Call(ctx, protocol.MethodWorkspaceArtifacts, protocol.WorkspaceArtifactsParams{
		ProjectID: opened.ID,
	}, &artifacts); err != nil {
		t.Fatalf("workspace.artifacts: %v", err)
	}
	if artifacts.ProjectID != opened.ID || artifacts.WorktreeID != wt.ID {
		t.Fatalf("unexpected workspace.artifacts header: %+v", artifacts)
	}
	var artXLSX, artNotes *protocol.ArtifactInfo
	for i := range artifacts.Artifacts {
		switch artifacts.Artifacts[i].Path {
		case "Q4财务汇总.xlsx":
			artXLSX = &artifacts.Artifacts[i]
		case "notes.md":
			artNotes = &artifacts.Artifacts[i]
		}
	}
	if artXLSX == nil || artXLSX.Category != protocol.ArtifactCategorySpreadsheet || artXLSX.Status != "A" || !artXLSX.Previewable {
		t.Fatalf("unexpected xlsx artifact: %+v", artXLSX)
	}
	if artNotes == nil || artNotes.Status != "M" {
		t.Fatalf("unexpected notes artifact: %+v", artNotes)
	}

	// Verify worktree.list reflects updated Dirty & ChangedFiles counts.
	if err := cli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: opened.ID}, &wtList); err != nil {
		t.Fatalf("worktree.list after edits: %v", err)
	}
	if len(wtList) != 1 || !wtList[0].Dirty || wtList[0].ChangedFiles < 2 {
		t.Fatalf("expected dirty synthetic worktree with >=2 changed files, got %+v", wtList)
	}
}

func TestDaemonOfficeReadFilePreviewAndStageAttachment(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	parentDir := t.TempDir()
	outsideFile := filepath.Join(parentDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret-outside"), 0o644); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}
	folder := filepath.Join(parentDir, "workspace")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}

	xlsxBytes := buildOfficeTestXLSX(t, "1280.5")
	docxBytes := buildOfficeTestDOCX(t)
	csvContent := "Dept,Amount\nSales,1280.5\nR&D,950\n"
	mdContent := "# 交付摘要\n\n所有数据已核对完毕。\n"
	bigPayload := bytes.Repeat([]byte("SKEIN-OFFICE-CHUNK-0123456789\n"), 200) // ~6000 bytes

	for name, data := range map[string][]byte{
		"report.xlsx": xlsxBytes,
		"review.docx": docxBytes,
		"metrics.csv": []byte(csvContent),
		"summary.md":  []byte(mdContent),
		"blob.bin":    bigPayload,
	} {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	var proj daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: folder}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// 1. workspace.read_file multi-chunk streaming + SHA-256 verification.
	var assembled []byte
	var offset int64
	var expectedHash string
	chunks := 0
	for {
		var chunk protocol.WorkspaceReadFileResult
		if err := cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
			ProjectID: proj.ID,
			Path:      "blob.bin",
			Offset:    offset,
			MaxBytes:  2048,
		}, &chunk); err != nil {
			t.Fatalf("workspace.read_file offset=%d: %v", offset, err)
		}
		raw, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
		if err != nil {
			t.Fatalf("decode base64 chunk: %v", err)
		}
		if len(raw) != chunk.BytesRead {
			t.Fatalf("BytesRead=%d, decoded=%d", chunk.BytesRead, len(raw))
		}
		assembled = append(assembled, raw...)
		offset += int64(len(raw))
		expectedHash = chunk.SHA256
		chunks++
		if chunk.EOF {
			break
		}
		if chunks > 20 {
			t.Fatal("infinite read loop detected")
		}
	}
	if chunks < 3 {
		t.Fatalf("expected multi-chunk read (>=3 chunks), got %d", chunks)
	}
	if !bytes.Equal(assembled, bigPayload) {
		t.Fatalf("reassembled file mismatch: got %d bytes, want %d bytes", len(assembled), len(bigPayload))
	}
	sum := sha256.Sum256(bigPayload)
	if expectedHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("SHA256 = %q, want %q", expectedHash, hex.EncodeToString(sum[:]))
	}

	// Path traversal and restricted internal paths MUST be blocked!
	err := cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
		ProjectID: proj.ID,
		Path:      "../secret.txt",
	}, nil)
	assertRPCError(t, err, protocol.CodePolicyViolation, protocol.ErrInvalidParams)

	if _, err := office.CreateBackup(folder, "report.xlsx", "test"); err != nil {
		t.Fatalf("seed backup: %v", err)
	}
	err = cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
		ProjectID: proj.ID,
		Path:      ".skein/backups/manifest.json",
	}, nil)
	assertRPCError(t, err, protocol.CodePolicyViolation, protocol.ErrInvalidParams)

	// 2. workspace.preview_table for XLSX, CSV, DOCX, MD, and unsupported format.
	var xlsxPrev protocol.WorkspaceTablePreview
	if err := cli.Call(ctx, protocol.MethodWorkspacePreviewTable, protocol.WorkspacePreviewTableParams{
		ProjectID: proj.ID,
		Path:      "report.xlsx",
		MaxRows:   10,
	}, &xlsxPrev); err != nil {
		t.Fatalf("preview xlsx: %v", err)
	}
	if xlsxPrev.Path != "report.xlsx" || xlsxPrev.Format != "xlsx" || xlsxPrev.ActiveSheet != "季度汇总" || len(xlsxPrev.Sheets) != 2 {
		t.Fatalf("unexpected xlsx preview: %+v", xlsxPrev)
	}
	if len(xlsxPrev.Headers) != 3 || xlsxPrev.Headers[0] != "部门" || len(xlsxPrev.Rows) != 2 || xlsxPrev.Rows[0][1] != "1280.5" {
		t.Fatalf("unexpected xlsx rows/headers: headers=%+v rows=%+v", xlsxPrev.Headers, xlsxPrev.Rows)
	}

	var csvPrev protocol.WorkspaceTablePreview
	if err := cli.Call(ctx, protocol.MethodWorkspacePreviewTable, protocol.WorkspacePreviewTableParams{
		ProjectID: proj.ID,
		Path:      "metrics.csv",
	}, &csvPrev); err != nil {
		t.Fatalf("preview csv: %v", err)
	}
	if csvPrev.Path != "metrics.csv" || csvPrev.Format != "csv" || len(csvPrev.Headers) != 2 || len(csvPrev.Rows) != 2 || csvPrev.Rows[0][0] != "Sales" {
		t.Fatalf("unexpected csv preview: %+v", csvPrev)
	}

	var docxPrev protocol.WorkspaceTablePreview
	if err := cli.Call(ctx, protocol.MethodWorkspacePreviewTable, protocol.WorkspacePreviewTableParams{
		ProjectID: proj.ID,
		Path:      "review.docx",
	}, &docxPrev); err != nil {
		t.Fatalf("preview docx: %v", err)
	}
	if docxPrev.Path != "review.docx" || docxPrev.Format != "docx" || !strings.Contains(docxPrev.TextPreview, "季度经营复盘") || !strings.Contains(docxPrev.TextPreview, "42.5%") {
		t.Fatalf("unexpected docx preview: %+v", docxPrev)
	}

	var mdPrev protocol.WorkspaceTablePreview
	if err := cli.Call(ctx, protocol.MethodWorkspacePreviewTable, protocol.WorkspacePreviewTableParams{
		ProjectID: proj.ID,
		Path:      "summary.md",
	}, &mdPrev); err != nil {
		t.Fatalf("preview md: %v", err)
	}
	if mdPrev.Path != "summary.md" || mdPrev.Format != "text" || !strings.Contains(mdPrev.TextPreview, "交付摘要") {
		t.Fatalf("unexpected md preview: %+v", mdPrev)
	}

	err = cli.Call(ctx, protocol.MethodWorkspacePreviewTable, protocol.WorkspacePreviewTableParams{
		ProjectID: proj.ID,
		Path:      "blob.bin",
	}, nil)
	assertRPCErrorCode(t, err, protocol.ErrInvalidParams)

	// 3. workspace.stage_attachment writes into .skein/inbox/ and returns XLSX sheet summary.
	var staged protocol.WorkspaceStageAttachmentResult
	if err := cli.Call(ctx, protocol.MethodWorkspaceStageAttachment, protocol.WorkspaceStageAttachmentParams{
		ProjectID:  proj.ID,
		FileName:   "上传报表.xlsx",
		MimeType:   "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		DataBase64: base64.StdEncoding.EncodeToString(xlsxBytes),
	}, &staged); err != nil {
		t.Fatalf("workspace.stage_attachment: %v", err)
	}
	if !strings.HasPrefix(staged.RelativePath, ".skein/inbox/") || staged.Category != protocol.ArtifactCategorySpreadsheet || staged.SizeBytes != int64(len(xlsxBytes)) {
		t.Fatalf("unexpected stage result: %+v", staged)
	}
	if !strings.Contains(staged.Summary, "季度汇总") {
		t.Fatalf("expected XLSX sheet summary mentioning 季度汇总, got %q", staged.Summary)
	}
	if _, err := os.Stat(filepath.Join(folder, filepath.FromSlash(staged.RelativePath))); err != nil {
		t.Fatalf("staged file missing on disk: %v", err)
	}

	// 4. turn.start with a non-image base64 data URI stages it into .skein/inbox/
	//    and ensures neither harness nor persisted EventTurnStarted stores raw base64!
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "附件暂存测试",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	dataURI := "data:application/vnd.openxmlformats-officedocument.spreadsheetml.sheet;base64," + base64.StdEncoding.EncodeToString(xlsxBytes)
	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "请分析这个表格",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentFile, Path: "raw_upload.xlsx", Content: dataURI},
			},
		},
	}, &turnRes); err != nil {
		t.Fatalf("turn.start with data URI attachment: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, turnRes.TurnID)

	h := drv.HandleForSession(sess.ID)
	reqs := h.TurnRequests()
	if len(reqs) != 1 || len(reqs[0].Attachments) == 0 {
		t.Fatalf("expected staged attachment on harness turn request, got %+v", reqs)
	}
	var att *protocol.ContextAttachment
	for i := range reqs[0].Attachments {
		if reqs[0].Attachments[i].Kind == protocol.ContextAttachmentFile {
			att = &reqs[0].Attachments[i]
			break
		}
	}
	if att == nil || !strings.HasPrefix(att.Path, ".skein/inbox/") || strings.Contains(att.Content, "base64,") || !strings.Contains(att.Content, "季度汇总") {
		t.Fatalf("unexpected harness staged attachment: %+v (all=%+v)", att, reqs[0].Attachments)
	}

	var replay protocol.ReplayEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: sess.ID,
		AfterSeq:  0,
		Limit:     50,
	}, &replay); err != nil {
		t.Fatalf("events.replay: %v", err)
	}
	var sawTurnStarted bool
	for _, ev := range replay.Events {
		if ev.Type != protocol.EventTurnStarted {
			continue
		}
		sawTurnStarted = true
		if strings.Contains(string(ev.Payload), "base64,") {
			t.Fatalf("persisted EventTurnStarted must not contain raw base64 data URI: %s", string(ev.Payload))
		}
		if !strings.Contains(string(ev.Payload), ".skein/inbox/") {
			t.Fatalf("expected persisted EventTurnStarted to reference staged .skein/inbox/ path: %s", string(ev.Payload))
		}
	}
	if !sawTurnStarted {
		t.Fatal("did not find EventTurnStarted in store")
	}
}

func TestDaemonOfficeAutoBackupAndRestore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	folder := t.TempDir()
	xlsxV1 := buildOfficeTestXLSX(t, "1000")
	xlsxV2 := buildOfficeTestXLSX(t, "2500")
	targetPath := filepath.Join(folder, "Q1报表.xlsx")
	if err := os.WriteFile(targetPath, xlsxV1, 0o644); err != nil {
		t.Fatalf("write initial xlsx: %v", err)
	}

	var proj daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: folder}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "报表覆盖恢复测试",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Simulate an agent script overwriting Q1报表.xlsx directly during a turn (no ApprovalFileEdit).
	// The orchestrator's pre-turn snapshot must have already backed up V1!
	h := drv.HandleForSession(sess.ID)
	h.onTurnStart = func(_ *peerTestHandle, _ adapter.TurnRequest) {
		_ = os.WriteFile(targetPath, xlsxV2, 0o644)
	}

	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "用 Python 更新 Q1报表.xlsx 的营收数字",
		},
	}, &turnRes); err != nil {
		t.Fatalf("turn.start: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, turnRes.TurnID)

	// Confirm file on disk is V2.
	gotAfterTurn, err := os.ReadFile(targetPath)
	if err != nil || !bytes.Equal(gotAfterTurn, xlsxV2) {
		t.Fatalf("expected overwritten V2 bytes on disk (err=%v len=%d)", err, len(gotAfterTurn))
	}

	// workspace.backups must list the automatic pre_turn backup of V1.
	var backups protocol.WorkspaceBackupsResult
	if err := cli.Call(ctx, protocol.MethodWorkspaceBackups, protocol.WorkspaceBackupsParams{
		ProjectID: proj.ID,
		Path:      "Q1报表.xlsx",
	}, &backups); err != nil {
		t.Fatalf("workspace.backups: %v", err)
	}
	if len(backups.Backups) != 1 || backups.Backups[0].OriginalPath != "Q1报表.xlsx" || backups.Backups[0].SizeBytes != int64(len(xlsxV1)) {
		t.Fatalf("unexpected backups list: %+v", backups.Backups)
	}
	backupID := backups.Backups[0].ID

	// worktree.diff and workspace.artifacts must carry the backup ID for one-click restore UI.
	var diff protocol.DiffUpdatedPayload
	if err := cli.Call(ctx, protocol.MethodWorktreeDiff, daemon.WorktreeDiffParams{WorktreeID: sess.WorktreeID}, &diff); err != nil {
		t.Fatalf("worktree.diff: %v", err)
	}
	var foundBackupInDiff bool
	for _, f := range diff.Files {
		if f.Path == "Q1报表.xlsx" && f.BackupID == backupID {
			foundBackupInDiff = true
		}
	}
	if !foundBackupInDiff {
		t.Fatalf("expected Q1报表.xlsx in worktree.diff with BackupID=%q, got %+v", backupID, diff.Files)
	}

	var arts protocol.WorkspaceArtifactsResult
	if err := cli.Call(ctx, protocol.MethodWorkspaceArtifacts, protocol.WorkspaceArtifactsParams{ProjectID: proj.ID}, &arts); err != nil {
		t.Fatalf("workspace.artifacts: %v", err)
	}
	var foundBackupInArt bool
	for _, a := range arts.Artifacts {
		if a.Path == "Q1报表.xlsx" && a.HasBackup && a.LatestBackupID == backupID {
			foundBackupInArt = true
		}
	}
	if !foundBackupInArt {
		t.Fatalf("expected Q1报表.xlsx artifact with LatestBackupID=%q, got %+v", backupID, arts.Artifacts)
	}

	// Restore backup -> V1 bytes must return on disk!
	var restoreRes protocol.WorkspaceRestoreBackupResult
	if err := cli.Call(ctx, protocol.MethodWorkspaceRestoreBackup, protocol.WorkspaceRestoreBackupParams{
		ProjectID: proj.ID,
		BackupID:  backupID,
	}, &restoreRes); err != nil {
		t.Fatalf("workspace.restore_backup: %v", err)
	}
	if restoreRes.RestoredPath != "Q1报表.xlsx" || restoreRes.BackupID != backupID {
		t.Fatalf("unexpected restore result: %+v", restoreRes)
	}
	restoredBytes, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("read restored xlsx: %v", err)
	}
	if !bytes.Equal(restoredBytes, xlsxV1) {
		t.Fatalf("restored bytes do not match original V1 (got %d, want %d)", len(restoredBytes), len(xlsxV1))
	}
}

func TestDaemonMemoryCRUDAndAutoInjection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	folder := t.TempDir()
	var proj daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: folder}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// Upsert project, template, and office scoped memories.
	for _, req := range []protocol.MemoryUpsertParams{
		{ProjectID: proj.ID, Scope: "project", Key: "currency_unit", Content: "财务金额统一使用万元并保留两位小数"},
		{ProjectID: proj.ID, Scope: "template", Key: "weekly_report", Content: "周报按【核心进展/风险/下周计划】三段输出"},
		{ProjectID: proj.ID, Scope: "office", Key: "excel_font", Content: "Excel 标题统一使用微软雅黑 11pt 加粗"},
	} {
		var rec protocol.MemoryRecord
		if err := cli.Call(ctx, protocol.MethodMemoryUpsert, req, &rec); err != nil {
			t.Fatalf("memory.upsert(%s/%s): %v", req.Scope, req.Key, err)
		}
		if rec.Key != req.Key || rec.Scope != req.Scope {
			t.Fatalf("unexpected memory.upsert response: %+v", rec)
		}
	}

	var listed []protocol.MemoryRecord
	if err := cli.Call(ctx, protocol.MethodMemoryList, protocol.MemoryListParams{ProjectID: proj.ID}, &listed); err != nil {
		t.Fatalf("memory.list: %v", err)
	}
	if len(listed) != 3 {
		t.Fatalf("expected 3 memories, got %d (%+v)", len(listed), listed)
	}

	// Reserved internal keys must be rejected by memory.delete.
	err := cli.Call(ctx, protocol.MethodMemoryDelete, protocol.MemoryDeleteParams{
		ProjectID: proj.ID,
		Scope:     "session",
		Key:       "resume_token:codex",
	}, nil)
	assertRPCError(t, err, protocol.CodePolicyViolation, protocol.ErrInvalidParams)

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "项目记忆注入测试",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Turn 1: harness receives <skein_project_memories> as Kind="memory",
	// while persisted EventTurnStarted stays clean (no memory XML even though peerTestHandle echoes attachments).
	var t1 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "开始整理周报"},
	}, &t1); err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t1.TurnID)

	h := drv.HandleForSession(sess.ID)
	reqs := h.TurnRequests()
	if len(reqs) != 1 {
		t.Fatalf("expected 1 turn request, got %d", len(reqs))
	}
	findMemAtt := func(atts []protocol.ContextAttachment) string {
		for _, a := range atts {
			if a.Kind == "memory" {
				return a.Content
			}
		}
		return ""
	}
	mem1 := findMemAtt(reqs[0].Attachments)
	if !strings.Contains(mem1, "<skein_project_memories") ||
		!strings.Contains(mem1, "财务金额统一使用万元") ||
		!strings.Contains(mem1, "周报按【核心进展/风险/下周计划】") ||
		!strings.Contains(mem1, "微软雅黑") {
		t.Fatalf("expected injected project memories on turn 1, got:\n%s", mem1)
	}

	// Verify persisted EventTurnStarted does NOT contain <skein_project_memories>.
	var replay protocol.ReplayEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: sess.ID,
		AfterSeq:  0,
		Limit:     50,
	}, &replay); err != nil {
		t.Fatalf("events.replay: %v", err)
	}
	for _, ev := range replay.Events {
		if ev.Type == protocol.EventTurnStarted && strings.Contains(string(ev.Payload), "skein_project_memories") {
			t.Fatalf("persisted EventTurnStarted must not include injected memory XML: %s", string(ev.Payload))
		}
	}

	// Turn 2 (unchanged memories): MUST NOT re-inject duplicate memory XML.
	var t2 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "继续补充第二部分"},
	}, &t2); err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t2.TurnID)
	reqs = h.TurnRequests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 turn requests, got %d", len(reqs))
	}
	if mem2 := findMemAtt(reqs[1].Attachments); mem2 != "" {
		t.Fatalf("expected no duplicate memory injection on unchanged turn 2, got:\n%s", mem2)
	}

	// Delete one memory -> Turn 3 MUST re-inject updated memory set without the deleted entry.
	var delRes map[string]bool
	if err := cli.Call(ctx, protocol.MethodMemoryDelete, protocol.MemoryDeleteParams{
		ProjectID: proj.ID,
		Scope:     "office",
		Key:       "excel_font",
	}, &delRes); err != nil {
		t.Fatalf("memory.delete: %v", err)
	}
	if !delRes["ok"] {
		t.Fatalf("unexpected memory.delete response: %+v", delRes)
	}

	if err := cli.Call(ctx, protocol.MethodMemoryList, protocol.MemoryListParams{ProjectID: proj.ID}, &listed); err != nil {
		t.Fatalf("memory.list after delete: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("expected 2 memories after delete, got %d", len(listed))
	}

	var t3 daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sess.ID, Prompt: "输出最终版"},
	}, &t3); err != nil {
		t.Fatalf("turn 3: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, t3.TurnID)
	reqs = h.TurnRequests()
	if len(reqs) != 3 {
		t.Fatalf("expected 3 turn requests, got %d", len(reqs))
	}
	mem3 := findMemAtt(reqs[2].Attachments)
	if !strings.Contains(mem3, "财务金额统一使用万元") || strings.Contains(mem3, "微软雅黑") {
		t.Fatalf("expected refreshed memory XML without deleted excel_font on turn 3, got:\n%s", mem3)
	}
}

func TestDaemonOfficeSafeCommandAutoApprovalAndToolchain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
		ApprovalPolicy: daemon.ApprovalBoundaryPolicy{
			AutoApproveWorkspaceWrites:    false,
			AutoApproveSafeOfficeCommands: true,
			BackupBeforeOfficeOverwrite:   true,
		},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	// 1. daemon.office_toolchain returns valid report quickly and caches across calls.
	var report1 protocol.OfficeToolchainReport
	if err := cli.Call(ctx, protocol.MethodDaemonOfficeToolchain, nil, &report1); err != nil {
		t.Fatalf("daemon.office_toolchain: %v", err)
	}
	if report1.CheckedAt.IsZero() || len(report1.Tools) == 0 {
		t.Fatalf("unexpected toolchain report: %+v", report1)
	}
	var report2 protocol.OfficeToolchainReport
	if err := cli.Call(ctx, protocol.MethodDaemonOfficeToolchain, nil, &report2); err != nil {
		t.Fatalf("daemon.office_toolchain cached: %v", err)
	}
	if !report2.CheckedAt.Equal(report1.CheckedAt) {
		t.Fatalf("expected cached toolchain report CheckedAt=%v, got %v", report1.CheckedAt, report2.CheckedAt)
	}

	// 2. Safe office command auto-approval vs network command escalation & plan-mode escalation.
	folder := t.TempDir()
	var proj daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: folder}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var sessFullAuto, sessPlan protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "FullAuto Office",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	}, &sessFullAuto); err != nil {
		t.Fatalf("create full_auto session: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "Plan Office",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessPlan,
	}, &sessPlan); err != nil {
		t.Fatalf("create plan session: %v", err)
	}

	hFullAuto := drv.HandleForSession(sessFullAuto.ID)
	hPlan := drv.HandleForSession(sessPlan.ID)

	// Safe openpyxl command in AccessFullAuto -> auto-approved with safe_office_command note!
	res, err := hFullAuto.cfg.Approvals.RequestApproval(ctx, protocol.ApprovalRequest{
		ApprovalID: "apr_office_safe",
		SessionID:  sessFullAuto.ID,
		TurnID:     "turn_office_1",
		Kind:       protocol.ApprovalCommand,
		Command:    `python3 -c "import openpyxl; wb = openpyxl.Workbook(); wb.save('out.xlsx')"`,
		Cwd:        folder,
	})
	if err != nil {
		t.Fatalf("RequestApproval(safe office): %v", err)
	}
	if res.Decision != protocol.DecisionApproveOnce || res.Note != "auto_approved:safe_office_command" {
		t.Fatalf("unexpected auto-approval resolution: %+v", res)
	}

	// Network-accessing python command -> MUST escalate (wait for user, not auto-approve).
	netCtx, netCancel := context.WithTimeout(ctx, 180*time.Millisecond)
	defer netCancel()
	_, netErr := hFullAuto.cfg.Approvals.RequestApproval(netCtx, protocol.ApprovalRequest{
		ApprovalID: "apr_office_net",
		SessionID:  sessFullAuto.ID,
		TurnID:     "turn_office_2",
		Kind:       protocol.ApprovalCommand,
		Command:    `python3 -c "import urllib.request; urllib.request.urlopen('https://example.com')"`,
		Cwd:        folder,
	})
	if netErr == nil {
		t.Fatal("expected network python command NOT to auto-approve")
	}

	// Same safe openpyxl command in AccessPlan -> MUST escalate (never auto-approve in plan mode!).
	planCtx, planCancel := context.WithTimeout(ctx, 180*time.Millisecond)
	defer planCancel()
	_, planErr := hPlan.cfg.Approvals.RequestApproval(planCtx, protocol.ApprovalRequest{
		ApprovalID: "apr_office_plan",
		SessionID:  sessPlan.ID,
		TurnID:     "turn_office_3",
		Kind:       protocol.ApprovalCommand,
		Command:    `python3 -c "import openpyxl; wb = openpyxl.Workbook(); wb.save('out.xlsx')"`,
		Cwd:        folder,
	})
	if planErr == nil {
		t.Fatal("expected safe office command NOT to auto-approve in AccessPlan mode")
	}
}

func TestDaemonOfficeNonGitPeerOverlapAndPeerDiff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	folder := t.TempDir()
	xlsxPath := filepath.Join(folder, "Q1报表.xlsx")
	if err := os.WriteFile(xlsxPath, buildOfficeTestXLSX(t, "500"), 0o644); err != nil {
		t.Fatalf("write initial xlsx: %v", err)
	}

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: folder,
		Name: "非Git协作目录",
	}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	if proj.WorkspaceKind != protocol.WorkspaceKindFolder {
		t.Fatalf("expected folder workspace, got %q", proj.WorkspaceKind)
	}

	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "表格汇总助手", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "财务复核助手", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	hA.SetHoldTurns(true)
	hB.SetHoldTurns(true)
	t.Cleanup(func() {
		hA.SetHoldTurns(false)
		hB.SetHoldTurns(false)
		hA.ReleaseAllTurns()
		hB.ReleaseAllTurns()
	})

	var tA, tB daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "更新 Q1报表.xlsx 收入列"},
	}, &tA); err != nil {
		t.Fatalf("start turn A: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "复核并修正 Q1报表.xlsx 利润列"},
	}, &tB); err != nil {
		t.Fatalf("start turn B: %v", err)
	}

	// Both sibling sessions touch the same binary spreadsheet in the non-Git folder.
	if err := os.WriteFile(xlsxPath, buildOfficeTestXLSX(t, "888"), 0o644); err != nil {
		t.Fatalf("modify xlsx: %v", err)
	}
	if err := hA.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tA.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_xlsx_a",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "Q1报表.xlsx"}},
		Status:     "running",
	}); err != nil {
		t.Fatalf("emit tool call A: %v", err)
	}
	if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tB.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_xlsx_b",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "Q1报表.xlsx"}},
		Status:     "running",
	}); err != nil {
		t.Fatalf("emit tool call B: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// peer.list from session A's peer token must detect sibling B and FileOverlap for Q1报表.xlsx with SameWorktree=true.
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	var listRes protocol.PeerListResult
	if err := peerA.Call(ctx, protocol.MethodPeerList, protocol.PeerListParams{}, &listRes); err != nil {
		t.Fatalf("peer.list: %v", err)
	}
	var peerB *protocol.PeerPresence
	for i := range listRes.Peers {
		if listRes.Peers[i].SessionID == sessB.ID {
			peerB = &listRes.Peers[i]
			break
		}
	}
	if peerB == nil {
		t.Fatalf("expected sibling session B in peer.list, got %+v", listRes.Peers)
	}
	if peerB.Branch != "" {
		t.Fatalf("expected empty Branch for folder peer, got %+v", peerB)
	}
	var hasOverlap bool
	for _, ov := range listRes.Overlaps {
		if ov.FilePath == "Q1报表.xlsx" && ov.SameWorktree && len(ov.SessionIDs) == 2 {
			hasOverlap = true
		}
	}
	if !hasOverlap {
		t.Fatalf("expected FileOverlap for Q1报表.xlsx with SameWorktree=true, got overlaps=%+v peers=%+v", listRes.Overlaps, listRes.Peers)
	}

	// peer.diff on non-Git folder project must work cleanly via FolderTracker!
	var peerDiff protocol.PeerDiffResult
	if err := peerA.Call(ctx, protocol.MethodPeerDiff, protocol.PeerDiffParams{
		TargetSessionID: sessB.ID,
	}, &peerDiff); err != nil {
		t.Fatalf("peer.diff on folder project: %v", err)
	}
	var sawXLSXInPeerDiff bool
	for _, f := range peerDiff.Files {
		if f.Path == "Q1报表.xlsx" && f.Binary && f.Status == "M" {
			sawXLSXInPeerDiff = true
		}
	}
	if !sawXLSXInPeerDiff {
		t.Fatalf("expected Q1报表.xlsx in peer.diff for folder workspace, got %+v", peerDiff.Files)
	}
}

func TestDaemonOfficeReadFileAndPreviewAgentBrainArtifacts(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	folder := t.TempDir()
	var proj daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: folder}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	brainConv := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "brain", "5ff9d391-test")
	if err := os.MkdirAll(brainConv, 0o755); err != nil {
		t.Fatal(err)
	}
	imgBytes := []byte("\x89PNG\r\n\x1a\nFAKEPNGDATA")
	brainImg := filepath.Join(brainConv, "illus_b.png")
	brainMD := filepath.Join(brainConv, "illustration_options.md")
	brainSecret := filepath.Join(brainConv, "secret.env")
	if err := os.WriteFile(brainImg, imgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brainMD, []byte("# Options\n\n````carousel\n![B]("+filepath.ToSlash(brainImg)+")\n````\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brainSecret, []byte("TOKEN=123"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideImg := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outsideImg, imgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. workspace.read_file serves agent brain image cleanly (including file:// URI).
	fileURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(brainImg), "/")
	var imgChunk protocol.WorkspaceReadFileResult
	if err := cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
		ProjectID: proj.ID,
		Path:      fileURI,
		MaxBytes:  64 << 10,
	}, &imgChunk); err != nil {
		t.Fatalf("workspace.read_file brain image: %v", err)
	}
	gotBytes, err := base64.StdEncoding.DecodeString(imgChunk.DataBase64)
	if err != nil || !bytes.Equal(gotBytes, imgBytes) {
		t.Fatalf("brain image payload mismatch: got=%q err=%v", gotBytes, err)
	}

	// 2. workspace.preview_table serves agent brain markdown artifact cleanly.
	var mdPrev protocol.WorkspaceTablePreview
	if err := cli.Call(ctx, protocol.MethodWorkspacePreviewTable, protocol.WorkspacePreviewTableParams{
		ProjectID: proj.ID,
		Path:      filepath.ToSlash(brainMD),
	}, &mdPrev); err != nil {
		t.Fatalf("workspace.preview_table brain md: %v", err)
	}
	if !strings.Contains(mdPrev.TextPreview, "````carousel") {
		t.Fatalf("expected carousel content in brain md preview, got %q", mdPrev.TextPreview)
	}

	// 3. Non-previewable brain files and arbitrary outside-workspace images remain strictly blocked.
	if err := cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
		ProjectID: proj.ID,
		Path:      filepath.ToSlash(brainSecret),
	}, nil); err == nil {
		t.Fatal("expected brain secret.env rejected")
	}
	if err := cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
		ProjectID: proj.ID,
		Path:      filepath.ToSlash(outsideImg),
	}, nil); err == nil {
		t.Fatal("expected arbitrary outside-workspace image rejected")
	}
}
