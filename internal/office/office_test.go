package office_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/pkg/protocol"
)

func buildSyntheticXLSX(t *testing.T) []byte {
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
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="6" uniqueCount="6">
  <si><t>部门</t></si>
  <si><t>营收</t></si>
  <si><t>状态</t></si>
  <si><r><t>华东</t></r><r><t>销售部</t></r></si>
  <si><t>研发中心</t></si>
  <si><t>市场部</t></si>
</sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="s"><v>2</v></c>
      <c r="D1" t="inlineStr"><is><t>达标</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>3</v></c>
      <c r="B2"><v>1280.5</v></c>
      <c r="C2" t="inlineStr"><is><t>完成</t></is></c>
      <c r="D2" t="b"><v>1</v></c>
    </row>
    <row r="3">
      <c r="A3" t="s"><v>4</v></c>
      <c r="B3"><f>SUM(B2:B2)</f><v>950</v></c>
      <c r="C3" t="str"><v>进行中</v></c>
      <c r="D3" t="b"><v>0</v></c>
    </row>
    <row r="4">
      <c r="A4" t="s"><v>5</v></c>
      <c r="B4"><v>640</v></c>
      <c r="C4" t="inlineStr"><is><t>待确认</t></is></c>
      <c r="D4" t="b"><v>1</v></c>
    </row>
  </sheetData>
</worksheet>`,
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>Item</t></is></c>
      <c r="AA1" t="inlineStr"><is><t>Col27</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>Widget</t></is></c>
      <c r="AA2"><v>42</v></c>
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

func buildSyntheticDOCX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:t>项目合作方案</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:t>第一段：核心目标</w:t><w:tab/><w:t>Q4交付</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading2"/></w:pPr>
      <w:r><w:t>预算明细</w:t></w:r>
    </w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>科目</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>金额</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>人力</w:t></w:r></w:p></w:tc>
        <w:tc><w:r><w:t>50万</w:t></w:r><w:p><w:r><w:t>50万</w:t></w:r></w:p></w:tc>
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

func TestPreviewAndSummarizeXLSX(t *testing.T) {
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "Q4财务汇总.xlsx")
	if err := os.WriteFile(xlsxPath, buildSyntheticXLSX(t), 0o644); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	// Page 1 of default first sheet (2 rows per page).
	p1, err := office.PreviewXLSX(xlsxPath, "", 0, 2, 10)
	if err != nil {
		t.Fatalf("PreviewXLSX page 1: %v", err)
	}
	if p1.Format != "xlsx" || p1.ActiveSheet != "季度汇总" || len(p1.Sheets) != 2 {
		t.Fatalf("unexpected sheet metadata: %+v", p1)
	}
	if p1.TotalRows != 3 || p1.TotalCols != 4 || !p1.Truncated || len(p1.Rows) != 2 {
		t.Fatalf("unexpected pagination state on page 1: %+v", p1)
	}
	if p1.Headers[0] != "部门" || p1.Headers[3] != "达标" {
		t.Fatalf("unexpected headers: %+v", p1.Headers)
	}
	if p1.Rows[0][0] != "华东销售部" || p1.Rows[0][1] != "1280.5" || p1.Rows[0][2] != "完成" || p1.Rows[0][3] != "TRUE" {
		t.Fatalf("unexpected row 0: %+v", p1.Rows[0])
	}
	if p1.Rows[1][0] != "研发中心" || p1.Rows[1][1] != "950" || p1.Rows[1][2] != "进行中" || p1.Rows[1][3] != "FALSE" {
		t.Fatalf("unexpected row 1: %+v", p1.Rows[1])
	}

	// Page 2 (offset=2, limit=2) -> remaining 1 row, Truncated == false.
	p2, err := office.PreviewXLSX(xlsxPath, "季度汇总", 2, 2, 10)
	if err != nil {
		t.Fatalf("PreviewXLSX page 2: %v", err)
	}
	if p2.OffsetRow != 2 || len(p2.Rows) != 1 || p2.Truncated || p2.Rows[0][0] != "市场部" {
		t.Fatalf("unexpected page 2: %+v", p2)
	}

	// Second sheet with sparse column AA (col index 26 -> TotalCols 27).
	pDetails, err := office.PreviewXLSX(xlsxPath, "Details", 0, 10, 30)
	if err != nil {
		t.Fatalf("PreviewXLSX Details: %v", err)
	}
	if pDetails.ActiveSheet != "Details" || pDetails.TotalCols != 27 || pDetails.Headers[26] != "Col27" || pDetails.Rows[0][26] != "42" {
		t.Fatalf("unexpected Details sheet AA column decoding: %+v", pDetails)
	}

	summary := office.SummarizeXLSX(xlsxPath)
	for _, want := range []string{"2 sheets", "季度汇总", "3 rows x 4 cols", "部门", "Details"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("SummarizeXLSX missing %q in: %s", want, summary)
		}
	}
}

func TestPreviewAndSummarizeCSVAndTSV(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "sales.csv")
	csvContent := "\xEF\xBB\xBF地区,销售额,备注\r\n华北,100,\"含税,已结算\"\r\n华南,200\r\n西南,150,正常\r\n"
	if err := os.WriteFile(csvPath, []byte(csvContent), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	p, err := office.PreviewCSV(csvPath, 0, 1, 2, 10)
	if err != nil {
		t.Fatalf("PreviewCSV: %v", err)
	}
	if p.Format != "csv" || p.TotalRows != 3 || p.TotalCols != 3 || p.Truncated {
		t.Fatalf("unexpected csv preview meta: %+v", p)
	}
	if p.Headers[0] != "地区" || len(p.Rows) != 2 || p.Rows[0][0] != "华南" || p.Rows[0][2] != "" || p.Rows[1][0] != "西南" {
		t.Fatalf("unexpected csv preview rows (BOM/ragged check): %+v", p)
	}
	if s := office.SummarizeCSV(csvPath, 0); !strings.Contains(s, "CSV table (3 rows x 3 cols; headers: 地区, 销售额, 备注)") {
		t.Fatalf("unexpected SummarizeCSV: %q", s)
	}

	tsvPath := filepath.Join(dir, "metrics.tsv")
	if err := os.WriteFile(tsvPath, []byte("Key\tValue\nQ1\t10\nQ2\t20\n"), 0o644); err != nil {
		t.Fatalf("write tsv: %v", err)
	}
	pt, err := office.PreviewCSV(tsvPath, 0, 0, 1, 10)
	if err != nil {
		t.Fatalf("PreviewCSV(tsv): %v", err)
	}
	if pt.Format != "tsv" || !pt.Truncated || len(pt.Rows) != 1 || pt.Rows[0][1] != "10" {
		t.Fatalf("unexpected tsv preview: %+v", pt)
	}
}

func TestPreviewAndSummarizeDOCX(t *testing.T) {
	dir := t.TempDir()
	docxPath := filepath.Join(dir, "方案.docx")
	if err := os.WriteFile(docxPath, buildSyntheticDOCX(t), 0o644); err != nil {
		t.Fatalf("write docx: %v", err)
	}

	preview, err := office.PreviewDOCX(docxPath, 5000)
	if err != nil {
		t.Fatalf("PreviewDOCX: %v", err)
	}
	if preview.Format != "docx" || preview.Truncated || preview.TotalRows != 3 {
		t.Fatalf("unexpected docx preview meta: %+v", preview)
	}
	for _, want := range []string{"# 项目合作方案", "第一段：核心目标\tQ4交付", "## 预算明细", "| 科目 | 金额 |", "| 人力 | 50万 |"} {
		if !strings.Contains(preview.TextPreview, want) {
			t.Fatalf("PreviewDOCX missing %q in:\n%s", want, preview.TextPreview)
		}
	}

	// Verify truncation cap works cleanly.
	shortPreview, err := office.PreviewDOCX(docxPath, 10)
	if err != nil {
		t.Fatalf("PreviewDOCX truncated: %v", err)
	}
	if !shortPreview.Truncated {
		t.Fatalf("expected Truncated=true when maxChars=10, got %+v", shortPreview)
	}

	summary := office.SummarizeDOCX(docxPath)
	for _, want := range []string{"3 paragraphs, 1 tables", "项目合作方案", "预算明细"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("SummarizeDOCX missing %q in: %s", want, summary)
		}
	}
}

func TestStageTurnAttachments(t *testing.T) {
	wsRoot := t.TempDir()
	xlsxBytes := buildSyntheticXLSX(t)

	// Write an on-disk binary xlsx file in workspace.
	diskRel := "reports/预算.xlsx"
	diskAbs := filepath.Join(wsRoot, "reports", "预算.xlsx")
	if err := os.MkdirAll(filepath.Dir(diskAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskAbs, xlsxBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Create an outside file that traversal MUST NOT read.
	outsideFile := filepath.Join(filepath.Dir(wsRoot), "secret_outside.xlsx")
	if err := os.WriteFile(outsideFile, xlsxBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	b64XLSX := base64.StdEncoding.EncodeToString(xlsxBytes)
	imgDataURI := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

	atts := []protocol.ContextAttachment{
		// 1. Mobile base64 .xlsx upload -> staged to .skein/inbox/ with compact summary.
		{
			Kind:    protocol.ContextAttachmentFile,
			Path:    "../../恶意路径/季度汇总.xlsx",
			Content: "data:application/vnd.openxmlformats-officedocument.spreadsheetml.sheet;base64," + b64XLSX,
		},
		// 2. Existing binary .xlsx on disk with empty content -> populated with summary.
		{
			Kind: protocol.ContextAttachmentFile,
			Path: diskRel,
		},
		// 3. Multimodal vision image -> preserved verbatim.
		{
			Kind:    protocol.ContextAttachmentFile,
			Path:    "chart.png",
			Content: imgDataURI,
		},
		// 4. Non-file attachment -> preserved verbatim.
		{
			Kind:    protocol.ContextAttachmentSession,
			Path:    "sess_sibling",
			Content: "Sibling Session",
		},
		// 5. Path traversal targeting outside file -> NOT summarized or read.
		{
			Kind: protocol.ContextAttachmentFile,
			Path: "../secret_outside.xlsx",
		},
	}

	staged := office.StageTurnAttachments(wsRoot, atts)
	if len(staged) != len(atts) {
		t.Fatalf("staged len = %d, want %d", len(staged), len(atts))
	}

	// Check 1: mobile upload staged to .skein/inbox/ and base64 stripped.
	if !strings.HasPrefix(staged[0].Path, ".skein/inbox/") || !strings.HasSuffix(staged[0].Path, "_季度汇总.xlsx") {
		t.Fatalf("unexpected staged mobile path: %q", staged[0].Path)
	}
	if strings.Contains(staged[0].Content, "base64,") || !strings.Contains(staged[0].Content, "季度汇总") {
		t.Fatalf("expected compact metadata summary without base64, got: %q", staged[0].Content)
	}
	stagedAbs := filepath.Join(wsRoot, filepath.FromSlash(staged[0].Path))
	if _, err := os.Stat(stagedAbs); err != nil {
		t.Fatalf("expected staged file to exist at %s: %v", stagedAbs, err)
	}

	// Check 2: on-disk binary .xlsx summarized.
	if staged[1].Path != diskRel || !strings.Contains(staged[1].Content, "XLSX workbook") || !strings.Contains(staged[1].Content, "季度汇总") {
		t.Fatalf("expected on-disk xlsx summary, got: %+v", staged[1])
	}

	// Check 3: image data URI untouched.
	if staged[2] != atts[2] {
		t.Fatalf("expected vision image attachment untouched: got %+v", staged[2])
	}

	// Check 4: session attachment untouched.
	if staged[3] != atts[3] {
		t.Fatalf("expected non-file attachment untouched: got %+v", staged[3])
	}

	// Check 5: traversal rejected (Content remains empty).
	if staged[4].Content != "" {
		t.Fatalf("traversal attachment MUST NOT read outside workspace, got content: %q", staged[4].Content)
	}
}

func TestStagePersistedTurnImages(t *testing.T) {
	if got := office.StagePersistedTurnImages(t.TempDir(), nil); got != nil {
		t.Fatalf("expected nil for empty attachments, got %+v", got)
	}

	wsRoot := t.TempDir()

	// Create an existing image inside the workspace that MUST NOT be duplicated into .skein/inbox/.
	existingPNGBytes := []byte("\x89PNG\r\n\x1a\nEXISTING-WORKSPACE-PNG")
	existingAbs := filepath.Join(wsRoot, "docs", "arch.png")
	if err := os.MkdirAll(filepath.Dir(existingAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existingAbs, existingPNGBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	pngBytes := []byte("\x89PNG\r\n\x1a\nCLIPBOARD-SCREENSHOT-PAYLOAD")
	jpegBytes := []byte(strings.Repeat("\xff\xd8\xff\xe0MOBILE-JPEG", 16))

	pngDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	rawB64JPEG := base64.StdEncoding.EncodeToString(jpegBytes)
	existingDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(existingPNGBytes)

	atts := []protocol.ContextAttachment{
		// (a) data:image/png;base64,... -> staged into .skein/inbox/
		{
			Kind:    protocol.ContextAttachmentFile,
			Path:    "screen.png",
			Content: pngDataURI,
		},
		// (b) raw base64 JPEG (no data: prefix) -> staged into .skein/inbox/
		{
			Kind:    protocol.ContextAttachmentFile,
			Path:    "1000006830.jpg",
			Content: rawB64JPEG,
		},
		// (c) image already existing inside workspace -> keeps workspace-relative path, no inbox duplicate
		{
			Kind:    protocol.ContextAttachmentFile,
			Path:    "docs/arch.png",
			Content: existingDataURI,
		},
		// (d) non-image text attachment -> left untouched
		{
			Kind:    protocol.ContextAttachmentFile,
			Path:    "README.md",
			Content: "# Project Notes",
		},
		// (e) non-file session attachment -> left untouched
		{
			Kind:    protocol.ContextAttachmentSession,
			Path:    "sess_peer",
			Content: "Peer Summary",
		},
	}

	got := office.StagePersistedTurnImages(wsRoot, atts)
	if len(got) != len(atts) {
		t.Fatalf("len = %d, want %d", len(got), len(atts))
	}

	// (a) PNG data URI staged into .skein/inbox/ with empty Content and exact bytes.
	if !strings.HasPrefix(got[0].Path, ".skein/inbox/") || !strings.HasSuffix(got[0].Path, "_screen.png") {
		t.Fatalf("unexpected staged PNG path: %q", got[0].Path)
	}
	if got[0].Content != "" {
		t.Fatalf("expected empty Content for staged PNG, got len=%d", len(got[0].Content))
	}
	if diskPNG, err := os.ReadFile(filepath.Join(wsRoot, filepath.FromSlash(got[0].Path))); err != nil || !bytes.Equal(diskPNG, pngBytes) {
		t.Fatalf("staged PNG bytes mismatch: err=%v got=%q want=%q", err, diskPNG, pngBytes)
	}

	// (b) Raw base64 JPEG staged into .skein/inbox/ with empty Content and exact bytes.
	if !strings.HasPrefix(got[1].Path, ".skein/inbox/") || !strings.HasSuffix(got[1].Path, "_1000006830.jpg") {
		t.Fatalf("unexpected staged JPEG path: %q", got[1].Path)
	}
	if got[1].Content != "" {
		t.Fatalf("expected empty Content for staged JPEG, got len=%d", len(got[1].Content))
	}
	if diskJPEG, err := os.ReadFile(filepath.Join(wsRoot, filepath.FromSlash(got[1].Path))); err != nil || !bytes.Equal(diskJPEG, jpegBytes) {
		t.Fatalf("staged JPEG bytes mismatch: err=%v len=%d want=%d", err, len(diskJPEG), len(jpegBytes))
	}

	// (c) Existing workspace image keeps "docs/arch.png" and does NOT duplicate into .skein/inbox/.
	if got[2].Path != "docs/arch.png" || got[2].Content != "" {
		t.Fatalf("existing workspace image should normalize to docs/arch.png with empty Content, got %+v", got[2])
	}
	entries, err := os.ReadDir(filepath.Join(wsRoot, ".skein", "inbox"))
	if err != nil {
		t.Fatalf("ReadDir .skein/inbox: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly 2 staged files in .skein/inbox (no duplicate for docs/arch.png), got %d", len(entries))
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), "arch.png") {
			t.Fatalf("docs/arch.png must not be duplicated into .skein/inbox/, found %q", entry.Name())
		}
	}

	// (d) & (e) Non-image attachments left untouched.
	if got[3] != atts[3] {
		t.Fatalf("expected text attachment untouched: got %+v, want %+v", got[3], atts[3])
	}
	if got[4] != atts[4] {
		t.Fatalf("expected session attachment untouched: got %+v, want %+v", got[4], atts[4])
	}
}

func TestBackupCreateListRestoreAndPrune(t *testing.T) {
	wsRoot := t.TempDir()
	rel := "docs/report.txt"
	abs := filepath.Join(wsRoot, "docs", "report.txt")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte("version-1"), 0o644); err != nil {
		t.Fatal(err)
	}

	bak1, err := office.CreateBackup(wsRoot, rel, "before_edit")
	if err != nil {
		t.Fatalf("CreateBackup v1: %v", err)
	}
	if bak1.OriginalPath != rel || bak1.Reason != "before_edit" || bak1.SizeBytes != int64(len("version-1")) {
		t.Fatalf("unexpected backup entry: %+v", bak1)
	}

	// Overwrite with version-2 and verify RestoreBackup restores version-1 while capturing pre_restore backup.
	if err := os.WriteFile(abs, []byte("version-2-modified"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := office.RestoreBackup(wsRoot, bak1.ID)
	if err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if res.RestoredPath != rel || res.BackupID != bak1.ID {
		t.Fatalf("unexpected RestoreBackupResult: %+v", res)
	}
	restoredData, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	if string(restoredData) != "version-1" {
		t.Fatalf("restored content = %q, want %q", string(restoredData), "version-1")
	}

	listed, err := office.ListBackups(wsRoot, rel)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(listed) != 2 || listed[0].Reason != "pre_restore" {
		t.Fatalf("expected safety pre_restore backup + original backup, got: %+v", listed)
	}

	// Verify pruning caps backups per file at MaxBackupsPerFile (10).
	for i := 0; i < 12; i++ {
		if err := os.WriteFile(abs, []byte(fmt.Sprintf("iter-%d", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := office.CreateBackup(wsRoot, rel, "loop"); err != nil {
			t.Fatalf("CreateBackup iter %d: %v", i, err)
		}
	}
	afterPrune, err := office.ListBackups(wsRoot, rel)
	if err != nil {
		t.Fatalf("ListBackups after prune: %v", err)
	}
	if len(afterPrune) != office.MaxBackupsPerFile {
		t.Fatalf("backup count after prune = %d, want %d", len(afterPrune), office.MaxBackupsPerFile)
	}
}

func TestFolderTrackerDiffAndListArtifacts(t *testing.T) {
	ctx := context.Background()
	wsRoot := t.TempDir()

	// Initial workspace files.
	if err := os.WriteFile(filepath.Join(wsRoot, "notes.md"), []byte("# Plan\nline 1\nline 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, "obsolete.txt"), []byte("remove me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, "helper.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Ignored temp/office lock file and .git directory.
	if err := os.WriteFile(filepath.Join(wsRoot, "~$budget.xlsx"), []byte("lock"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsRoot, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tracker := office.NewFolderTracker()
	// First ComputeDiff captures baseline lazily and reports no diff.
	firstDiff, err := tracker.ComputeDiff(ctx, wsRoot)
	if err != nil {
		t.Fatalf("initial ComputeDiff: %v", err)
	}
	if len(firstDiff.Files) != 0 || firstDiff.Patch != "" {
		t.Fatalf("expected empty initial diff after baseline capture, got %+v", firstDiff)
	}

	// Create backup before modifying notes.md.
	bak, err := office.CreateBackup(wsRoot, "notes.md", "pre_edit")
	if err != nil {
		t.Fatalf("CreateBackup notes.md: %v", err)
	}

	// Mutate workspace: modify text, delete text, add text, add binary .xlsx.
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(wsRoot, "notes.md"), []byte("# Plan\nline 1 updated\nline 2\nline 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(wsRoot, "obsolete.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, "added.txt"), []byte("brand new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, "budget.xlsx"), buildSyntheticXLSX(t), 0o644); err != nil {
		t.Fatal(err)
	}

	diff, err := tracker.ComputeDiff(ctx, wsRoot)
	if err != nil {
		t.Fatalf("ComputeDiff after mutations: %v", err)
	}
	if len(diff.Files) != 4 {
		t.Fatalf("expected 4 changed files (added.txt, budget.xlsx, notes.md, obsolete.txt), got %d: %+v", len(diff.Files), diff.Files)
	}

	byPath := make(map[string]protocol.DiffFileStat, len(diff.Files))
	for _, f := range diff.Files {
		byPath[f.Path] = f
	}

	if st := byPath["notes.md"]; st.Status != "M" || st.Binary || st.Additions != 2 || st.Deletions != 1 || st.BackupID != bak.ID {
		t.Fatalf("unexpected notes.md diff stat: %+v", st)
	}
	if st := byPath["added.txt"]; st.Status != "A" || st.Binary || st.Additions != 1 {
		t.Fatalf("unexpected added.txt diff stat: %+v", st)
	}
	if st := byPath["obsolete.txt"]; st.Status != "D" || st.Binary || st.Deletions != 1 {
		t.Fatalf("unexpected obsolete.txt diff stat: %+v", st)
	}
	if st := byPath["budget.xlsx"]; st.Status != "A" || !st.Binary || st.Category != protocol.ArtifactCategorySpreadsheet || st.SizeBytes == 0 || st.ModifiedAt == nil {
		t.Fatalf("unexpected binary budget.xlsx diff stat: %+v", st)
	}

	// Verify the emitted unified patch parses cleanly with protocol.ParseUnifiedPatch.
	parsed := protocol.ParseUnifiedPatch(diff.Patch)
	if len(parsed) != 4 {
		t.Fatalf("ParseUnifiedPatch returned %d files, want 4; patch:\n%s", len(parsed), diff.Patch)
	}

	// Verify ListArtifacts ranks office deliverables ahead of helper.py and ignores ~$* / .git.
	artifactsRes, err := tracker.ListArtifacts(ctx, wsRoot, "", "", 50, nil)
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(artifactsRes.Artifacts) != 4 {
		t.Fatalf("expected 4 artifacts (excluding ~$* and .git), got %d: %+v", len(artifactsRes.Artifacts), artifactsRes.Artifacts)
	}
	// helper.py is NOT an office deliverable, so it must rank last behind budget.xlsx, notes.md, added.txt.
	if artifactsRes.Artifacts[len(artifactsRes.Artifacts)-1].Path != "helper.py" {
		t.Fatalf("expected non-deliverable helper.py ranked last, got: %+v", artifactsRes.Artifacts)
	}

	// Category filter check.
	sheetsOnly, err := tracker.ListArtifacts(ctx, wsRoot, "", protocol.ArtifactCategorySpreadsheet, 50, nil)
	if err != nil {
		t.Fatalf("ListArtifacts spreadsheet filter: %v", err)
	}
	if len(sheetsOnly.Artifacts) != 1 || sheetsOnly.Artifacts[0].Path != "budget.xlsx" || !sheetsOnly.Artifacts[0].Previewable {
		t.Fatalf("unexpected spreadsheet filter result: %+v", sheetsOnly.Artifacts)
	}
}

func TestResolveWorkspacePathSecurity(t *testing.T) {
	parent := t.TempDir()
	wsRoot := filepath.Join(parent, "ws")
	outsideDir := filepath.Join(parent, "outside")
	if err := os.MkdirAll(filepath.Join(wsRoot, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid inside paths (existing and not-yet-existing).
	abs, rel, err := office.ResolveWorkspacePath(wsRoot, "docs/new_report.xlsx")
	if err != nil || rel != "docs/new_report.xlsx" || !strings.HasSuffix(filepath.ToSlash(abs), "/docs/new_report.xlsx") {
		t.Fatalf("expected valid inside path, got abs=%q rel=%q err=%v", abs, rel, err)
	}

	// Reject ".." traversal, absolute escape, .git/, and .skein/backups/.
	rejected := []struct {
		name string
		path string
		want error
	}{
		{"parent traversal", "../outside/secret.txt", office.ErrPathOutsideWorkspace},
		{"nested traversal", "docs/../../outside/secret.txt", office.ErrPathOutsideWorkspace},
		{"absolute outside", outsideFile, office.ErrPathOutsideWorkspace},
		{"git config", ".git/config", office.ErrRestrictedWorkspacePath},
		{"backups index", ".skein/backups/index.json", office.ErrRestrictedWorkspacePath},
		{"null byte", "docs/a\x00.txt", office.ErrInvalidWorkspacePath},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := office.ResolveWorkspacePath(wsRoot, tc.path); !errors.Is(err, tc.want) {
				t.Fatalf("ResolveWorkspacePath(%q) err = %v, want %v", tc.path, err, tc.want)
			}
		})
	}

	// .skein/inbox/ MUST remain readable so staged uploads can be previewed.
	if _, relInbox, err := office.ResolveWorkspacePath(wsRoot, ".skein/inbox/demo.xlsx"); err != nil || relInbox != ".skein/inbox/demo.xlsx" {
		t.Fatalf("expected .skein/inbox/ allowed, got rel=%q err=%v", relInbox, err)
	}

	// Symlink escape check (skip cleanly if OS blocks symlink creation without privileges).
	linkPath := filepath.Join(wsRoot, "docs", "escape_link")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Skipf("os.Symlink unavailable in test environment: %v", err)
	}
	if _, _, err := office.ResolveWorkspacePath(wsRoot, "docs/escape_link/secret.txt"); !errors.Is(err, office.ErrPathOutsideWorkspace) {
		t.Fatalf("expected symlink escape to existing outside file rejected, got err=%v", err)
	}
	if _, _, err := office.ResolveWorkspacePath(wsRoot, "docs/escape_link/nonexistent.xlsx"); !errors.Is(err, office.ErrPathOutsideWorkspace) {
		t.Fatalf("expected symlink escape via existing parent dir rejected, got err=%v", err)
	}
}

func TestResolveReadablePreviewAndAgentArtifactSecurity(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)

	wsRoot := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(filepath.Join(wsRoot, "design"), 0o755); err != nil {
		t.Fatal(err)
	}
	wsImg := filepath.Join(wsRoot, "design", "logo.png")
	if err := os.WriteFile(wsImg, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}

	brainConv := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "brain", "conv-123")
	if err := os.MkdirAll(filepath.Join(brainConv, ".system_generated", "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	brainImg := filepath.Join(brainConv, "illus_a.jpg")
	brainMD := filepath.Join(brainConv, "illustration_options.md")
	brainEnv := filepath.Join(brainConv, "secret.env")
	brainInternalLog := filepath.Join(brainConv, ".system_generated", "logs", "snap.png")
	for _, f := range []string{brainImg, brainMD, brainEnv, brainInternalLog} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	outsideImg := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outsideImg, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Workspace image resolves cleanly as isWorkspace=true.
	if abs, rel, isWS, err := office.ResolveReadableImagePath(wsRoot, "design/logo.png"); err != nil || !isWS || rel != "design/logo.png" || abs == "" {
		t.Fatalf("expected workspace image allowed, got abs=%q rel=%q isWS=%v err=%v", abs, rel, isWS, err)
	}

	// 2. Agent brain image (both native path and file:// URI) resolves cleanly as isWorkspace=false.
	if abs, _, isWS, err := office.ResolveReadableImagePath(wsRoot, brainImg); err != nil || isWS || abs == "" {
		t.Fatalf("expected agent brain image allowed, got abs=%q isWS=%v err=%v", abs, isWS, err)
	}
	fileURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(brainImg), "/")
	if abs, _, isWS, err := office.ResolveReadablePreviewPath(wsRoot, fileURI, true); err != nil || isWS || abs == "" {
		t.Fatalf("expected file:// agent brain image allowed, got abs=%q isWS=%v err=%v", abs, isWS, err)
	}

	// 3. Agent brain Markdown allowed when allowMarkdown=true, blocked when allowMarkdown=false.
	if abs, _, isWS, err := office.ResolveReadablePreviewPath(wsRoot, brainMD, true); err != nil || isWS || abs == "" {
		t.Fatalf("expected agent brain md allowed when allowMarkdown=true, got err=%v", err)
	}
	if _, _, _, err := office.ResolveReadableImagePath(wsRoot, brainMD); err == nil {
		t.Fatal("expected brain .md rejected by ResolveReadableImagePath")
	}

	// 4. Security boundaries: arbitrary outside image, non-previewable brain file, .system_generated, traversal all rejected.
	for _, bad := range []string{outsideImg, brainEnv, brainInternalLog, "../secret.png"} {
		if _, _, _, err := office.ResolveReadablePreviewPath(wsRoot, bad, true); err == nil {
			t.Fatalf("expected %q rejected by ResolveReadablePreviewPath", bad)
		}
	}
}

func TestProbeOfficeToolchain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	report := office.ProbeOfficeToolchain(ctx)
	if report.CheckedAt.IsZero() {
		t.Fatal("expected non-zero CheckedAt timestamp")
	}
	wantTools := map[string]bool{
		"openpyxl":    false,
		"pandas":      false,
		"python-docx": false,
		"python-pptx": false,
		"reportlab":   false,
		"weasyprint":  false,
		"pandoc":      false,
		"libreoffice": false,
		"node":        false,
	}
	for _, tool := range report.Tools {
		if _, expected := wantTools[tool.Name]; expected {
			wantTools[tool.Name] = true
		}
		if tool.InstallHint == "" {
			t.Errorf("expected non-empty InstallHint for tool %q", tool.Name)
		}
	}
	for name, seen := range wantTools {
		if !seen {
			t.Errorf("OfficeToolchainReport missing expected tool %q", name)
		}
	}
}

func TestFolderTrackerSkipsBuildCachesAndFastFingerprintsLargeBinaries(t *testing.T) {
	ctx := context.Background()
	wsRoot := t.TempDir()

	// Populate ignored build/cache directories so FolderTracker never walks them.
	for _, ignored := range []string{"build", "app/build", ".gradle", ".kotlin", "target", "dist", "out", "vendor"} {
		dir := filepath.Join(wsRoot, filepath.FromSlash(ignored))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "artifact.class"), []byte("compiled-cache"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Create a multi-megabyte binary .apk file + real source file.
	if err := os.WriteFile(filepath.Join(wsRoot, "README.md"), []byte("# bfdX\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	apkPath := filepath.Join(wsRoot, "新百福钉.apk")
	apkPayload := bytes.Repeat([]byte{0x50, 0x4b, 0x03, 0x04, 0x00, 0x7f, 0x11, 0x22}, 512*1024) // 4 MiB binary
	if err := os.WriteFile(apkPath, apkPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	tracker := office.NewFolderTracker()
	start := time.Now()
	if err := tracker.CaptureBaseline(ctx, wsRoot); err != nil {
		t.Fatalf("CaptureBaseline: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("CaptureBaseline took too long (%v), expected fast sampled binary fingerprint", elapsed)
	}

	// Mutate ignored build directories: diff MUST remain empty.
	if err := os.WriteFile(filepath.Join(wsRoot, "build", "new.dex"), []byte("ignored-dex"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, "app", "build", "gen.kt"), []byte("ignored-gen"), 0o644); err != nil {
		t.Fatal(err)
	}
	diffClean, err := tracker.ComputeDiff(ctx, wsRoot)
	if err != nil {
		t.Fatalf("ComputeDiff after build cache writes: %v", err)
	}
	if len(diffClean.Files) != 0 {
		t.Fatalf("expected 0 changed files from ignored build caches, got: %+v", diffClean.Files)
	}

	// Mutate tail bytes of the 4 MiB binary APK in-place (same size, newer mtime): sampled hash must detect 'M'.
	time.Sleep(15 * time.Millisecond)
	apkPayload[len(apkPayload)-1] ^= 0xff
	if err := os.WriteFile(apkPath, apkPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	diffMod, err := tracker.ComputeDiff(ctx, wsRoot)
	if err != nil {
		t.Fatalf("ComputeDiff after APK modification: %v", err)
	}
	if len(diffMod.Files) != 1 || diffMod.Files[0].Path != "新百福钉.apk" || diffMod.Files[0].Status != "M" || !diffMod.Files[0].Binary {
		t.Fatalf("expected binary modification on 新百福钉.apk, got: %+v", diffMod.Files)
	}
}
