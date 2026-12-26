package protocol_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWorkspaceKindAndProjectHelpers(t *testing.T) {
	for _, k := range []protocol.WorkspaceKind{protocol.WorkspaceKindGit, protocol.WorkspaceKindFolder} {
		if !k.Valid() {
			t.Fatalf("expected WorkspaceKind %q to be valid", k)
		}
	}
	if protocol.WorkspaceKind("svn").Valid() || protocol.WorkspaceKind("").Valid() {
		t.Fatal("expected unknown/empty WorkspaceKind to be invalid")
	}

	cases := []struct {
		name     string
		proj     protocol.Project
		wantGit  bool
		wantKind protocol.WorkspaceKind
	}{
		{
			name:     "legacy empty defaults to git",
			proj:     protocol.Project{ID: "p1"},
			wantGit:  true,
			wantKind: protocol.WorkspaceKindGit,
		},
		{
			name:     "explicit git workspace",
			proj:     protocol.Project{ID: "p2", WorkspaceKind: protocol.WorkspaceKindGit},
			wantGit:  true,
			wantKind: protocol.WorkspaceKindGit,
		},
		{
			name:     "plain folder workspace",
			proj:     protocol.Project{ID: "p3", WorkspaceKind: protocol.WorkspaceKindFolder},
			wantGit:  false,
			wantKind: protocol.WorkspaceKindFolder,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.proj.IsGit(); got != tc.wantGit {
				t.Fatalf("IsGit() = %v, want %v", got, tc.wantGit)
			}
			if got := tc.proj.EffectiveWorkspaceKind(); got != tc.wantKind {
				t.Fatalf("EffectiveWorkspaceKind() = %q, want %q", got, tc.wantKind)
			}
		})
	}

	// Verify omitempty backward compatibility on Project and DiffFileStat.
	plainProj := protocol.Project{ID: "p_legacy", Name: "Legacy"}
	rawProj, err := json.Marshal(plainProj)
	if err != nil {
		t.Fatalf("marshal legacy Project: %v", err)
	}
	if strings.Contains(string(rawProj), "workspace_kind") {
		t.Fatalf("expected workspace_kind omitted when empty: %s", rawProj)
	}

	plainStat := protocol.DiffFileStat{Path: "a.go", Status: "M", Additions: 1, Deletions: 0}
	rawStat, err := json.Marshal(plainStat)
	if err != nil {
		t.Fatalf("marshal legacy DiffFileStat: %v", err)
	}
	for _, key := range []string{"binary", "size_bytes", "mime_type", "modified_at", "category", "backup_id"} {
		if strings.Contains(string(rawStat), key) {
			t.Fatalf("expected %q omitted from legacy DiffFileStat JSON: %s", key, rawStat)
		}
	}

	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	richStat := protocol.DiffFileStat{
		Path:       "reports/Q4预算.xlsx",
		Status:     "M",
		Binary:     true,
		SizeBytes:  18432,
		MimeType:   protocol.DetectMimeTypeByPath("reports/Q4预算.xlsx"),
		ModifiedAt: &now,
		Category:   protocol.ArtifactCategorySpreadsheet,
		BackupID:   "bak_123",
	}
	rawRich, err := json.Marshal(richStat)
	if err != nil {
		t.Fatalf("marshal rich DiffFileStat: %v", err)
	}
	var decRich protocol.DiffFileStat
	if err := json.Unmarshal(rawRich, &decRich); err != nil {
		t.Fatalf("unmarshal rich DiffFileStat: %v", err)
	}
	if !decRich.Binary || decRich.SizeBytes != 18432 || decRich.Category != protocol.ArtifactCategorySpreadsheet ||
		decRich.BackupID != "bak_123" || decRich.ModifiedAt == nil || !decRich.ModifiedAt.Equal(now) {
		t.Fatalf("rich DiffFileStat roundtrip mismatch: %+v", decRich)
	}
}

func TestOfficeMethodConstantsAndDTOsRoundTrip(t *testing.T) {
	checks := map[string]string{
		"workspace.artifacts":        protocol.MethodWorkspaceArtifacts,
		"workspace.read_file":        protocol.MethodWorkspaceReadFile,
		"workspace.preview_table":    protocol.MethodWorkspacePreviewTable,
		"workspace.stage_attachment": protocol.MethodWorkspaceStageAttachment,
		"workspace.backups":          protocol.MethodWorkspaceBackups,
		"workspace.restore_backup":   protocol.MethodWorkspaceRestoreBackup,
		"memory.delete":              protocol.MethodMemoryDelete,
		"daemon.office_toolchain":    protocol.MethodDaemonOfficeToolchain,
	}
	for want, got := range checks {
		if got != want {
			t.Fatalf("method constant = %q, want %q", got, want)
		}
	}

	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)

	assertJSONRoundTrip(t, protocol.MemoryDeleteParams{
		ProjectID: "proj_1",
		Scope:     "project",
		Key:       "tone",
	})
	assertJSONRoundTrip(t, protocol.WorkspaceArtifactsResult{
		ProjectID: "proj_1",
		RootPath:  "/docs/q4",
		Artifacts: []protocol.ArtifactInfo{{
			Path:           "budget.xlsx",
			Name:           "budget.xlsx",
			Category:       protocol.ArtifactCategorySpreadsheet,
			MimeType:       protocol.DetectMimeTypeByPath("budget.xlsx"),
			SizeBytes:      4096,
			Binary:         true,
			ModifiedAt:     now,
			Status:         "M",
			HasBackup:      true,
			LatestBackupID: "bak_1",
			Previewable:    true,
		}},
		Truncated: true,
	})
	assertJSONRoundTrip(t, protocol.WorkspaceReadFileResult{
		Path:       "budget.xlsx",
		Name:       "budget.xlsx",
		MimeType:   protocol.DetectMimeTypeByPath("budget.xlsx"),
		SizeBytes:  1024,
		Offset:     0,
		BytesRead:  1024,
		DataBase64: "AQID",
		EOF:        true,
		SHA256:     "abc123",
	})
	assertJSONRoundTrip(t, protocol.WorkspaceTablePreview{
		Path:        "budget.xlsx",
		Format:      "xlsx",
		Sheets:      []string{"Summary", "Details"},
		ActiveSheet: "Summary",
		TotalRows:   10,
		TotalCols:   3,
		OffsetRow:   0,
		Headers:     []string{"Dept", "Q3", "Q4"},
		Rows:        [][]string{{"Sales", "100", "120"}},
		Truncated:   true,
	})
	assertJSONRoundTrip(t, protocol.WorkspaceStageAttachmentResult{
		Path:         "/docs/.skein/inbox/20261212_budget.xlsx",
		RelativePath: ".skein/inbox/20261212_budget.xlsx",
		SizeBytes:    2048,
		MimeType:     protocol.DetectMimeTypeByPath("budget.xlsx"),
		Category:     protocol.ArtifactCategorySpreadsheet,
		Summary:      "XLSX workbook (1 sheet)",
	})
	assertJSONRoundTrip(t, protocol.WorkspaceBackupsResult{
		Backups: []protocol.WorkspaceBackupEntry{{
			ID:           "bak_1",
			OriginalPath: "budget.xlsx",
			BackupPath:   ".skein/backups/aa/123_budget.xlsx",
			SizeBytes:    2048,
			CreatedAt:    now,
			Reason:       "pre_edit",
		}},
	})
	assertJSONRoundTrip(t, protocol.WorkspaceRestoreBackupResult{
		RestoredPath: "budget.xlsx",
		BackupID:     "bak_1",
	})
	assertJSONRoundTrip(t, protocol.OfficeToolchainReport{
		CheckedAt:       now,
		PythonAvailable: true,
		PythonBinary:    "/usr/bin/python3",
		PythonVersion:   "3.12.4",
		Tools: []protocol.OfficeToolStatus{{
			Name:        "openpyxl",
			Kind:        "python_package",
			Available:   true,
			Version:     "3.1.5",
			InstallHint: "pip install openpyxl",
		}},
	})
}

func assertJSONRoundTrip[T any](t *testing.T, v T) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	var dec T
	if err := json.Unmarshal(raw, &dec); err != nil {
		t.Fatalf("unmarshal %T: %v", v, err)
	}
	raw2, err := json.Marshal(dec)
	if err != nil {
		t.Fatalf("remarshal %T: %v", v, err)
	}
	if string(raw) != string(raw2) {
		t.Fatalf("%T roundtrip mismatch:\n got: %s\nwant: %s", v, raw2, raw)
	}
}

func TestClassifyArtifactCategoryMimeAndExtPredicates(t *testing.T) {
	cases := []struct {
		path      string
		wantCat   string
		wantMime  string
		wantDeliv bool
		wantOpen  bool
		wantTable bool
		wantDoc   bool
		wantImage bool
	}{
		{"reports/Q4财务.xlsx", protocol.ArtifactCategorySpreadsheet, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", true, true, true, false, false},
		{`C:\docs\sales.CSV`, protocol.ArtifactCategorySpreadsheet, "text/csv; charset=utf-8", true, false, true, false, false},
		{"data.tsv", protocol.ArtifactCategorySpreadsheet, "text/tab-separated-values; charset=utf-8", true, false, true, false, false},
		{"proposal.docx", protocol.ArtifactCategoryDocument, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", true, true, false, true, false},
		{"README.md", protocol.ArtifactCategoryDocument, "text/markdown; charset=utf-8", true, false, false, true, false},
		{"notes.txt", protocol.ArtifactCategoryDocument, "text/plain; charset=utf-8", true, false, false, true, false},
		{"deck.pptx", protocol.ArtifactCategoryPresentation, "application/vnd.openxmlformats-officedocument.presentationml.presentation", true, true, false, false, false},
		{"contract.pdf", protocol.ArtifactCategoryPDF, "application/pdf", true, true, false, false, false},
		{"chart.png", protocol.ArtifactCategoryImage, "image/png", true, true, false, false, true},
		{"logo.svg", protocol.ArtifactCategoryImage, "image/svg+xml", true, false, false, false, false},
		{"config.json", protocol.ArtifactCategoryData, "application/json", false, false, false, false, false},
		{"script.py", protocol.ArtifactCategoryCode, "", false, false, false, false, false},
		{"archive.zip", protocol.ArtifactCategoryOther, "application/zip", false, true, false, false, false},
	}

	for _, tc := range cases {
		if got := protocol.ClassifyArtifactCategory(tc.path); got != tc.wantCat {
			t.Errorf("ClassifyArtifactCategory(%q) = %q, want %q", tc.path, got, tc.wantCat)
		}
		if tc.wantMime != "" {
			if got := protocol.DetectMimeTypeByPath(tc.path); got != tc.wantMime {
				t.Errorf("DetectMimeTypeByPath(%q) = %q, want %q", tc.path, got, tc.wantMime)
			}
		}
		if got := protocol.IsOfficeDeliverableExt(tc.path); got != tc.wantDeliv {
			t.Errorf("IsOfficeDeliverableExt(%q) = %v, want %v", tc.path, got, tc.wantDeliv)
		}
		if got := protocol.IsSystemOpenPreferredExt(tc.path); got != tc.wantOpen {
			t.Errorf("IsSystemOpenPreferredExt(%q) = %v, want %v", tc.path, got, tc.wantOpen)
		}
		if got := protocol.IsPreviewableTableExt(tc.path); got != tc.wantTable {
			t.Errorf("IsPreviewableTableExt(%q) = %v, want %v", tc.path, got, tc.wantTable)
		}
		if got := protocol.IsPreviewableDocExt(tc.path); got != tc.wantDoc {
			t.Errorf("IsPreviewableDocExt(%q) = %v, want %v", tc.path, got, tc.wantDoc)
		}
		if got := protocol.IsPreviewableImageExt(tc.path); got != tc.wantImage {
			t.Errorf("IsPreviewableImageExt(%q) = %v, want %v", tc.path, got, tc.wantImage)
		}
	}
}

func TestExtractMarkdownTablesAndExports(t *testing.T) {
	md := strings.Join([]string{
		"# Quarterly Report",
		"",
		"```markdown",
		"| Ignored | Table |",
		"| --- | --- |",
		"| inside | codefence |",
		"```",
		"",
		"| **部门** | 收入 (万元) | 备注 |",
		"| :--- | ---: | :---: |",
		"| 销售部 | `1,250` | A \\| B |",
		"| 研发部 | **860** | [详情](https://example.com) |",
		"",
		"~~~",
		"| Also | Ignored |",
		"| --- | --- |",
		"| 1 | 2 |",
		"~~~",
		"",
		"Item | Qty",
		"---|---",
		"Apple | 3",
	}, "\n")

	tables := protocol.ExtractMarkdownTables(md)
	if len(tables) != 2 {
		t.Fatalf("ExtractMarkdownTables len = %d, want 2: %+v", len(tables), tables)
	}

	t0 := tables[0]
	if t0.Index != 0 || len(t0.Headers) != 3 || t0.Headers[0] != "**部门**" {
		t.Fatalf("unexpected table 0 headers: %+v", t0)
	}
	wantAligns := []string{"left", "right", "center"}
	for i, wa := range wantAligns {
		if t0.Alignments[i] != wa {
			t.Fatalf("table 0 alignment[%d] = %q, want %q", i, t0.Alignments[i], wa)
		}
	}
	if len(t0.Rows) != 2 || t0.Rows[0][2] != "A | B" {
		t.Fatalf("unexpected table 0 rows (escaped pipe check): %+v", t0.Rows)
	}

	tsv := protocol.FormatTableTSV(t0)
	wantTSV := "部门\t收入 (万元)\t备注\n销售部\t1,250\tA | B\n研发部\t860\t详情"
	if tsv != wantTSV {
		t.Fatalf("FormatTableTSV:\n got: %q\nwant: %q", tsv, wantTSV)
	}

	// Test TSV quoting for cells with tabs/quotes/newlines.
	quotedTSV := protocol.FormatTableTSV(protocol.MarkdownTable{
		Headers: []string{"Name", "Note"},
		Rows:    [][]string{{"Row 1", `say "hi"<br>next`}},
	})
	if !strings.Contains(quotedTSV, "\"say \"\"hi\"\"\nnext\"") {
		t.Fatalf("expected TSV cell quoting for quote+newline, got %q", quotedTSV)
	}

	csvWithBOM := protocol.FormatTableCSV(t0, true)
	if !strings.HasPrefix(csvWithBOM, "\xEF\xBB\xBF") {
		t.Fatalf("expected UTF-8 BOM prefix on CSV, got %q", csvWithBOM[:min(12, len(csvWithBOM))])
	}
	if !strings.Contains(csvWithBOM, `"1,250"`) || !strings.Contains(csvWithBOM, "部门") {
		t.Fatalf("expected RFC 4180 quoted comma value and clean headers in CSV, got %q", csvWithBOM)
	}

	csvNoBOM := protocol.FormatTableCSV(t0, false)
	if strings.HasPrefix(csvNoBOM, "\xEF\xBB\xBF") {
		t.Fatal("did not expect UTF-8 BOM when withUTF8BOM=false")
	}

	t1 := tables[1]
	if t1.Index != 1 || len(t1.Headers) != 2 || t1.Rows[0][0] != "Apple" || t1.Rows[0][1] != "3" {
		t.Fatalf("unexpected table 1 without outer pipes: %+v", t1)
	}
}

func TestStripMarkdownToPlainText(t *testing.T) {
	md := strings.Join([]string{
		"# **Q4 总结**",
		"",
		"- 完成 [合同审核](https://example.com/doc) 与 `budget_v2.xlsx` 核对",
		"- [x] ~~旧指标~~ 已归档",
		"",
		"| 指标 | 数值 |",
		"| --- | --- |",
		"| **营收** | 1200 |",
		"",
		"```python",
		"total = 1200 * 2",
		"```",
	}, "\n")

	plain := protocol.StripMarkdownToPlainText(md)
	for _, mustContain := range []string{
		"Q4 总结",
		"• 完成 合同审核 与 budget_v2.xlsx 核对",
		"[x] 旧指标 已归档",
		"指标\t数值",
		"营收\t1200",
		"total = 1200 * 2",
	} {
		if !strings.Contains(plain, mustContain) {
			t.Fatalf("StripMarkdownToPlainText missing %q in:\n%s", mustContain, plain)
		}
	}
	for _, mustNotContain := range []string{"```", "**", "~~", "https://example.com"} {
		if strings.Contains(plain, mustNotContain) {
			t.Fatalf("StripMarkdownToPlainText should not contain %q in:\n%s", mustNotContain, plain)
		}
	}
}

func TestExtractMarkdownOutline(t *testing.T) {
	md := strings.Join([]string{
		"# 第一章 季度复盘",
		"```bash",
		"# not a heading",
		"```",
		"## **1. 核心指标**",
		"### Summary",
		"### Summary",
		"###### Deep Note ###",
	}, "\n")

	outline := protocol.ExtractMarkdownOutline(md)
	if len(outline) != 5 {
		t.Fatalf("ExtractMarkdownOutline len = %d, want 5: %+v", len(outline), outline)
	}

	want := []protocol.OutlineHeading{
		{Level: 1, Title: "第一章 季度复盘", Slug: "第一章-季度复盘", Line: 1},
		{Level: 2, Title: "1. 核心指标", Slug: "1-核心指标", Line: 5},
		{Level: 3, Title: "Summary", Slug: "summary", Line: 6},
		{Level: 3, Title: "Summary", Slug: "summary-1", Line: 7},
		{Level: 6, Title: "Deep Note", Slug: "deep-note", Line: 8},
	}
	for i, w := range want {
		if outline[i] != w {
			t.Fatalf("outline[%d] = %+v, want %+v", i, outline[i], w)
		}
	}
}

func TestHTMLTableAndTSVToMarkdown(t *testing.T) {
	htmlClip := `<html><body><style>td{color:red}</style><table>
		<tr><th>部门</th><th>Q3 &amp; Q4</th></tr>
		<tr><td>产品</td><td>120 | 150</td></tr>
		<tr><td colspan="2">合计</td></tr>
	</table></body></html>`

	md, ok := protocol.HTMLTableToMarkdown(htmlClip)
	if !ok {
		t.Fatal("expected HTMLTableToMarkdown to succeed")
	}
	wantHTMLMD := "| 部门 | Q3 & Q4 |\n| --- | --- |\n| 产品 | 120 \\| 150 |\n| 合计 |  |"
	if md != wantHTMLMD {
		t.Fatalf("HTMLTableToMarkdown:\n got:\n%s\nwant:\n%s", md, wantHTMLMD)
	}

	if _, ok := protocol.HTMLTableToMarkdown("<p>no table here</p>"); ok {
		t.Fatal("expected HTMLTableToMarkdown to return false when no <table> present")
	}

	tsvClip := "月份\t收入\t利润\r\n1月\t100\t20\r\n2月\t\"120\n(含税)\"\t35\r\n"
	tsvMD, ok := protocol.TSVToMarkdownTable(tsvClip)
	if !ok {
		t.Fatal("expected TSVToMarkdownTable to succeed")
	}
	wantTSVMD := "| 月份 | 收入 | 利润 |\n| --- | --- | --- |\n| 1月 | 100 | 20 |\n| 2月 | 120<br>(含税) | 35 |"
	if tsvMD != wantTSVMD {
		t.Fatalf("TSVToMarkdownTable:\n got:\n%s\nwant:\n%s", tsvMD, wantTSVMD)
	}

	// Single row or inconsistent column counts must return false.
	if _, ok := protocol.TSVToMarkdownTable("only\tone\trow"); ok {
		t.Fatal("expected single-row TSV to return false")
	}
	if _, ok := protocol.TSVToMarkdownTable("a\tb\nc\td\te"); ok {
		t.Fatal("expected inconsistent-column TSV to return false")
	}
	if _, ok := protocol.TSVToMarkdownTable("plain text\nno tabs"); ok {
		t.Fatal("expected non-tab text to return false")
	}
}

func TestUTF8CaseFoldingByteLengthSafetyInOfficeHelpers(t *testing.T) {
	// Runes whose Unicode strings.ToLower changes UTF-8 byte length:
	//   Ω (U+2126, 3B -> ω 2B)
	//   K (U+212A, 3B -> k 1B)
	//   İ (U+0130, 2B -> i 1B)
	//   ẞ (U+1E9E, 3B -> ß 2B)
	//   Ⱥ (U+023A, 2B -> ⱥ 3B)
	//   Ⱦ (U+023E, 2B -> ⱦ 3B)
	hazardPrefix := "10 kΩ 300 K İstanbul GROẞ Ⱥ Ⱦ"

	tbl := protocol.MarkdownTable{
		Headers: []string{
			hazardPrefix + "<BR>Header",
			"Unit<br/>Check<BR />Done",
		},
		Rows: [][]string{
			{
				"ΩKİẞ<BR>row1<br/>" + hazardPrefix,
				"ȺȾȺȾ<Br/>expanded<BR>" + strings.Repeat("KΩİẞ", 8),
			},
			{
				strings.Repeat("ȺȾ", 12) + "<BR />tail",
				"unclosed<br attr=\"ΩKİẞ\">" + hazardPrefix,
			},
		},
	}

	tsv := protocol.FormatTableTSV(tbl)
	if !strings.Contains(tsv, "10 kΩ 300 K İstanbul GROẞ Ⱥ Ⱦ\nHeader") {
		t.Fatalf("FormatTableTSV lost UTF-8 hazard runes or failed <BR> replacement:\n%s", tsv)
	}
	if !strings.Contains(tsv, "ΩKİẞ\nrow1\n"+hazardPrefix) {
		t.Fatalf("FormatTableTSV corrupted row 0 col 0:\n%s", tsv)
	}
	if !strings.Contains(tsv, "ȺȾȺȾ\nexpanded\n") {
		t.Fatalf("FormatTableTSV corrupted expanding runes:\n%s", tsv)
	}

	csvOut := protocol.FormatTableCSV(tbl, true)
	if !strings.HasPrefix(csvOut, "\xEF\xBB\xBF") || !strings.Contains(csvOut, "İstanbul GROẞ Ⱥ Ⱦ") {
		t.Fatalf("FormatTableCSV corrupted UTF-8 hazard runes:\n%s", csvOut)
	}

	mdDoc := strings.Join([]string{
		"# " + hazardPrefix,
		"",
		"| 传感器 (" + hazardPrefix + ") | 读数 |",
		"| --- | --- |",
		"| **R1** | 10 kΩ<BR>300 K<br/>İstanbul<BR />GROẞ Ⱥ Ⱦ |",
		"| **R2** | " + strings.Repeat("ȺȾ", 10) + "<BR>ok |",
	}, "\n")
	plain := protocol.StripMarkdownToPlainText(mdDoc)
	for _, want := range []string{
		hazardPrefix,
		"10 kΩ",
		"300 K",
		"İstanbul",
		"GROẞ Ⱥ Ⱦ",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("StripMarkdownToPlainText missing %q in:\n%s", want, plain)
		}
	}

	rawHTML := `<div>` + hazardPrefix + strings.Repeat("ΩKİẞȺȾ", 6) +
		`<STYLE>/* ` + hazardPrefix + ` */ td { color: red; }</STYLE>` +
		`<TABLE CLASS="GRID" DATA-LABEL="` + hazardPrefix + `">` +
		`<STYLE>/* inner ` + strings.Repeat("KΩ", 10) + ` */</STYLE>` +
		`<SCRIPT>var s = "` + strings.Repeat("ȺȾ", 10) + `";</SCRIPT>` +
		`<TR><TH>` + hazardPrefix + `</TH><TH>Value<BR/>Unit</TH></TR>` +
		`<TR><TD COLSPAN="1">10 kΩ<BR>300 K</TD><TD>İstanbul<br/>GROẞ Ⱥ Ⱦ</TD></TR>` +
		`</TABLE>` + hazardPrefix + `</div>`

	htmlMD, ok := protocol.HTMLTableToMarkdown(rawHTML)
	if !ok {
		t.Fatal("expected HTMLTableToMarkdown to succeed with UTF-8 case-folding hazard runes")
	}
	for _, want := range []string{
		hazardPrefix,
		"Value Unit",
		"10 kΩ 300 K",
		"İstanbul GROẞ Ⱥ Ⱦ",
	} {
		if !strings.Contains(htmlMD, want) {
			t.Fatalf("HTMLTableToMarkdown missing %q in:\n%s", want, htmlMD)
		}
	}
	if strings.Contains(htmlMD, "color: red") || strings.Contains(htmlMD, "var s =") {
		t.Fatalf("HTMLTableToMarkdown leaked <STYLE> or <SCRIPT> content:\n%s", htmlMD)
	}

	// Also verify unclosed tags/tables with UTF-8 hazard runes never panic.
	unclosedHTML := hazardPrefix + `<TABLE><TR><TD>` + hazardPrefix + `<STYLE>body{}`
	if mdUnclosed, ok := protocol.HTMLTableToMarkdown(unclosedHTML); !ok || !strings.Contains(mdUnclosed, hazardPrefix) {
		t.Fatalf("unexpected unclosed HTMLTableToMarkdown result: ok=%v md=%q", ok, mdUnclosed)
	}
}

func TestIsPreviewableOrVectorImageExt(t *testing.T) {
	if protocol.IsPreviewableImageExt("logo.svg") {
		t.Fatal("IsPreviewableImageExt must remain false for .svg")
	}
	if !protocol.IsPreviewableOrVectorImageExt("logo.svg") {
		t.Fatal("IsPreviewableOrVectorImageExt must return true for .svg")
	}
	if !protocol.IsPreviewableOrVectorImageExt("chart.png") {
		t.Fatal("IsPreviewableOrVectorImageExt must return true for .png")
	}
	if protocol.IsPreviewableOrVectorImageExt("report.pdf") {
		t.Fatal("IsPreviewableOrVectorImageExt must return false for .pdf")
	}
}

func TestExtractMarkdownTables_BackslashPipesAndPipelessBodyRows(t *testing.T) {
	md := strings.Join([]string{
		"| Col A | Col B |",
		"| --- | --- |",
		`| foo\\| bar |`,
		`| a \| b | c \\\| d |`,
		`| end | trail\\|`,
		`only first col`,
		"## Next Section",
		"",
		"| X | Y |",
		"| --- | --- |",
		"| 1 | 2 |",
		"still row",
		"- list stops table",
		"",
		"| P | Q |",
		"| --- | --- |",
		"row1",
		"> quote stops table",
		"",
		"| M | N |",
		"| --- | --- |",
		"row2",
		"---",
	}, "\n")

	tables := protocol.ExtractMarkdownTables(md)
	if len(tables) != 4 {
		t.Fatalf("expected 4 tables, got %d: %+v", len(tables), tables)
	}

	t0 := tables[0]
	if len(t0.Rows) != 4 {
		t.Fatalf("table 0 expected 4 rows, got %d: %+v", len(t0.Rows), t0.Rows)
	}
	if t0.Rows[0][0] != `foo\` || t0.Rows[0][1] != "bar" {
		t.Fatalf("even backslashes before pipe should split & unescape: got %+v", t0.Rows[0])
	}
	if t0.Rows[1][0] != "a | b" || t0.Rows[1][1] != `c \| d` {
		t.Fatalf("odd backslashes before pipe should keep literal pipe: got %+v", t0.Rows[1])
	}
	if t0.Rows[2][0] != "end" || t0.Rows[2][1] != `trail\` {
		t.Fatalf("trailing even backslashes before closing pipe should unescape: got %+v", t0.Rows[2])
	}
	if t0.Rows[3][0] != "only first col" || t0.Rows[3][1] != "" {
		t.Fatalf("pipe-less body row should continue table: got %+v", t0.Rows[3])
	}

	if len(tables[1].Rows) != 2 || tables[1].Rows[1][0] != "still row" {
		t.Fatalf("table 1 mismatch (list terminator): %+v", tables[1].Rows)
	}
	if len(tables[2].Rows) != 1 || tables[2].Rows[0][0] != "row1" {
		t.Fatalf("table 2 mismatch (blockquote terminator): %+v", tables[2].Rows)
	}
	if len(tables[3].Rows) != 1 || tables[3].Rows[0][0] != "row2" {
		t.Fatalf("table 3 mismatch (HR terminator): %+v", tables[3].Rows)
	}
}

func TestExtractMarkdownOutline_SetextHeadingsAndGuards(t *testing.T) {
	md := strings.Join([]string{
		"Main Title",
		"==========",
		"",
		"Sub Section",
		"---",
		"",
		"---",
		"",
		"- list item",
		"---",
		"",
		"> quoted line",
		"---",
		"",
		"| A | B |",
		"| --- | --- |",
		"| 1 | 2 |",
		"---",
		"",
		"```",
		"Code Heading",
		"===",
		"```",
		"",
		"    Indented Code",
		"    ===",
		"",
		"## ATX After Setext",
	}, "\n")

	outline := protocol.ExtractMarkdownOutline(md)
	want := []protocol.OutlineHeading{
		{Level: 1, Title: "Main Title", Slug: "main-title", Line: 1},
		{Level: 2, Title: "Sub Section", Slug: "sub-section", Line: 4},
		{Level: 2, Title: "ATX After Setext", Slug: "atx-after-setext", Line: 28},
	}
	if len(outline) != len(want) {
		t.Fatalf("ExtractMarkdownOutline len = %d, want %d: %+v", len(outline), len(want), outline)
	}
	for i, w := range want {
		if outline[i] != w {
			t.Errorf("outline[%d] = %+v, want %+v", i, outline[i], w)
		}
	}
}

func TestStripMarkdownToPlainText_InlineEmphasisCodeSpansHTMLAndGenerics(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "bold italic stars and underscores",
			in:   "***bold italic*** and ___under bold italic___ and **bold *inner*** and *outer **inner***",
			want: "bold italic and under bold italic and bold inner and outer inner",
		},
		{
			name: "utf8 rune word boundary with CJK punctuation and identifiers",
			in:   "这是 _重点_，以及（__重要__），保留 snake_case、café_bar_baz 与 中文_变量_名。",
			want: "这是 重点，以及（重要），保留 snake_case、café_bar_baz 与 中文_变量_名。",
		},
		{
			name: "multi-backtick exact count and symmetric outer spaces",
			in:   "Use `` `foo` `` and `a``b` and ``foo ```bar``` baz`` and `   `.",
			want: "Use `foo` and a``b and foo ```bar``` baz and    .",
		},
		{
			name: "html entities and inline formatting tags",
			in:   `<b>Bold</b>, <i>Italic</i>, <span class="hl">A &amp; B</span>, H<sub>2</sub>O, x<sup>2</sup>, <mark>hi</mark>, <code>*lit* &lt;T&gt;</code>, line1<br/>line2`,
			want: "Bold, Italic, A & B, H2O, x2, hi, *lit* <T>, line1\nline2",
		},
		{
			name: "html entities inside code span remain literal and escaped html tags survive",
			in:   "`&amp;` and &lt;b&gt;literal&lt;/b&gt;",
			want: "&amp; and <b>literal</b>",
		},
		{
			name: "programming generics preserved alongside real html tags",
			in:   "Use List<String>, Vec<S>, Option<I>, Box<U>, Result<A, B>, and <s>old</s> items",
			want: "Use List<String>, Vec<S>, Option<I>, Box<U>, Result<A, B>, and old items",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := protocol.StripMarkdownToPlainText(tc.in)
			if got != tc.want {
				t.Fatalf("StripMarkdownToPlainText(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}
}
