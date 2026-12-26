package protocol

import (
	"bytes"
	"encoding/csv"
	"html"
	"mime"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Canonical artifact category values shared by DiffFileStat, ArtifactInfo,
// and WorkspaceStageAttachmentResult across desktop and mobile clients.
const (
	ArtifactCategorySpreadsheet  = "spreadsheet"
	ArtifactCategoryDocument     = "document"
	ArtifactCategoryPresentation = "presentation"
	ArtifactCategoryPDF          = "pdf"
	ArtifactCategoryImage        = "image"
	ArtifactCategoryData         = "data"
	ArtifactCategoryCode         = "code"
	ArtifactCategoryOther        = "other"
)

func normalizedFileExt(filePath string) string {
	norm := strings.TrimSpace(strings.ReplaceAll(filePath, `\`, "/"))
	if norm == "" {
		return ""
	}
	base := path.Base(norm)
	return strings.ToLower(path.Ext(base))
}

// ClassifyArtifactCategory maps a file path to a canonical artifact category.
func ClassifyArtifactCategory(filePath string) string {
	switch normalizedFileExt(filePath) {
	case ".xlsx", ".xls", ".xlsm", ".xlsb", ".ods", ".csv", ".tsv", ".numbers":
		return ArtifactCategorySpreadsheet
	case ".docx", ".doc", ".docm", ".odt", ".rtf", ".md", ".mdx", ".markdown", ".txt", ".rst", ".pages", ".tex", ".wps":
		return ArtifactCategoryDocument
	case ".pptx", ".ppt", ".pptm", ".odp", ".key", ".dps":
		return ArtifactCategoryPresentation
	case ".pdf":
		return ArtifactCategoryPDF
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".bmp", ".tif", ".tiff", ".ico", ".heic", ".avif":
		return ArtifactCategoryImage
	case ".json", ".jsonl", ".ndjson", ".yaml", ".yml", ".toml", ".xml", ".parquet", ".sqlite", ".sqlite3", ".db", ".ini", ".cfg", ".properties", ".env":
		return ArtifactCategoryData
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs", ".kt", ".kts", ".swift",
		".java", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".cs", ".rb", ".php", ".lua",
		".luau", ".zig", ".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".html", ".htm",
		".css", ".scss", ".sass", ".less", ".vue", ".svelte", ".proto", ".graphql", ".gql", ".r", ".m":
		return ArtifactCategoryCode
	default:
		return ArtifactCategoryOther
	}
}

var officeMimeByExt = map[string]string{
	".xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xlsm":     "application/vnd.ms-excel.sheet.macroEnabled.12",
	".xls":      "application/vnd.ms-excel",
	".ods":      "application/vnd.oasis.opendocument.spreadsheet",
	".csv":      "text/csv; charset=utf-8",
	".tsv":      "text/tab-separated-values; charset=utf-8",
	".docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".doc":      "application/msword",
	".odt":      "application/vnd.oasis.opendocument.text",
	".rtf":      "application/rtf",
	".pptx":     "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".ppt":      "application/vnd.ms-powerpoint",
	".odp":      "application/vnd.oasis.opendocument.presentation",
	".pdf":      "application/pdf",
	".md":       "text/markdown; charset=utf-8",
	".markdown": "text/markdown; charset=utf-8",
	".mdx":      "text/markdown; charset=utf-8",
	".txt":      "text/plain; charset=utf-8",
	".rst":      "text/plain; charset=utf-8",
	".png":      "image/png",
	".jpg":      "image/jpeg",
	".jpeg":     "image/jpeg",
	".webp":     "image/webp",
	".gif":      "image/gif",
	".svg":      "image/svg+xml",
	".bmp":      "image/bmp",
	".ico":      "image/x-icon",
	".json":     "application/json",
	".yaml":     "application/yaml",
	".yml":      "application/yaml",
	".toml":     "application/toml",
	".xml":      "application/xml",
	".html":     "text/html; charset=utf-8",
	".htm":      "text/html; charset=utf-8",
	".zip":      "application/zip",
	".mp3":      "audio/mpeg",
	".mp4":      "video/mp4",
}

// DetectMimeTypeByPath returns an accurate MIME type for common office, document,
// image, and data extensions without inspecting OS registries first.
func DetectMimeTypeByPath(filePath string) string {
	ext := normalizedFileExt(filePath)
	if ext == "" {
		return "application/octet-stream"
	}
	if m, ok := officeMimeByExt[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

// IsOfficeDeliverableExt reports whether filePath has an extension commonly produced
// as a primary office/document deliverable (spreadsheets, docs, decks, PDFs, prose, charts).
func IsOfficeDeliverableExt(filePath string) bool {
	switch normalizedFileExt(filePath) {
	case ".xlsx", ".xls", ".xlsm", ".ods", ".csv", ".tsv",
		".docx", ".doc", ".odt", ".rtf",
		".pptx", ".ppt", ".odp",
		".pdf",
		".md", ".mdx", ".markdown", ".txt",
		".png", ".jpg", ".jpeg", ".webp", ".svg":
		return true
	default:
		return false
	}
}

// IsSystemOpenPreferredExt reports whether filePath is better opened via the OS default
// application (Excel/WPS/Word/Preview/etc.) rather than a raw text/code editor.
func IsSystemOpenPreferredExt(filePath string) bool {
	switch normalizedFileExt(filePath) {
	case ".xlsx", ".xls", ".xlsm", ".ods",
		".docx", ".doc", ".odt", ".rtf",
		".pptx", ".ppt", ".odp",
		".pdf",
		".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp",
		".mp3", ".mp4", ".zip":
		return true
	default:
		return false
	}
}

// IsPreviewableTableExt reports whether Skein's built-in table previewer supports filePath.
func IsPreviewableTableExt(filePath string) bool {
	switch normalizedFileExt(filePath) {
	case ".xlsx", ".csv", ".tsv":
		return true
	default:
		return false
	}
}

// IsPreviewableDocExt reports whether Skein's built-in document previewer supports filePath.
func IsPreviewableDocExt(filePath string) bool {
	switch normalizedFileExt(filePath) {
	case ".docx", ".md", ".markdown", ".txt":
		return true
	default:
		return false
	}
}

// IsPreviewableImageExt reports whether Skein's built-in image previewer supports filePath.
func IsPreviewableImageExt(filePath string) bool {
	switch normalizedFileExt(filePath) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
		return true
	default:
		return false
	}
}

// IsPreviewableOrVectorImageExt reports whether filePath is a raster image
// supported by Skein's built-in image previewer or an SVG vector image.
func IsPreviewableOrVectorImageExt(filePath string) bool {
	if IsPreviewableImageExt(filePath) {
		return true
	}
	return normalizedFileExt(filePath) == ".svg"
}

// MarkdownTable represents a parsed GitHub Flavored Markdown pipe table.
type MarkdownTable struct {
	Index      int        `json:"index"`
	Headers    []string   `json:"headers"`
	Alignments []string   `json:"alignments,omitempty"`
	Rows       [][]string `json:"rows"`
}

// ExtractMarkdownTables extracts all GFM pipe tables from md, ignoring fenced code blocks.
func ExtractMarkdownTables(md string) []MarkdownTable {
	lines := splitNormalizedLines(md)
	var tables []MarkdownTable

	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		qDepth, _ := stripBlockquotePrefix(line)
		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
		}
		if fqd, fc, fl, finfo, ok := parseFlexibleFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceQuoteDepth = fqd
				continue
			}
			if fqd == fenceQuoteDepth && fc == fenceChar && fl >= fenceLen && finfo == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				continue
			}
		}
		if inFence {
			continue
		}

		if tbl, nextIdx, ok := parseGFMTableAt(lines, i, len(tables)); ok {
			tables = append(tables, tbl)
			i = nextIdx - 1
		}
	}

	return tables
}

func parseGFMTableAt(lines []string, start, tableIndex int) (MarkdownTable, int, bool) {
	if start+1 >= len(lines) {
		return MarkdownTable{}, start, false
	}
	line := lines[start]
	delimLine := lines[start+1]
	if !hasUnescapedPipe(line) || !hasUnescapedPipe(delimLine) {
		return MarkdownTable{}, start, false
	}
	headers, okH := splitGFMTableRow(line)
	aligns, okD := parseGFMDelimiterRow(delimLine)
	if !okH || !okD || len(headers) == 0 || len(headers) != len(aligns) {
		return MarkdownTable{}, start, false
	}

	tbl := MarkdownTable{
		Index:      tableIndex,
		Headers:    headers,
		Alignments: aligns,
		Rows:       [][]string{},
	}
	j := start + 2
	for j < len(lines) {
		bodyLine := lines[j]
		if isGFMTableTerminator(bodyLine) {
			break
		}
		cells, okRow := splitGFMTableRow(bodyLine)
		if !okRow {
			break
		}
		row := make([]string, len(headers))
		for c := 0; c < len(headers) && c < len(cells); c++ {
			row[c] = cells[c]
		}
		tbl.Rows = append(tbl.Rows, row)
		j++
	}
	return tbl, j, true
}

func isGFMTableTerminator(line string) bool {
	if strings.TrimSpace(line) == "" {
		return true
	}
	if _, _, ok := parseFenceLine(line); ok {
		return true
	}
	if _, _, ok := parseATXHeading(line); ok {
		return true
	}
	// Blockquote (0-3 leading spaces followed by '>').
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i < len(line) && line[i] == '>' {
		return true
	}
	// Horizontal rule (0-3 leading spaces).
	if i < len(line) && (i == 0 || line[i] != ' ') && isHorizontalRule(strings.TrimSpace(line[i:])) {
		return true
	}
	// Unordered or ordered list item (0-3 leading spaces).
	if isListItemLine(line) {
		return true
	}
	return false
}

// FormatTableTSV formats tbl as tab-separated text suitable for direct paste into
// Excel, WPS Spreadsheets, Google Sheets, or Feishu Sheets.
func FormatTableTSV(tbl MarkdownTable) string {
	var b strings.Builder
	writeRow := func(cells []string, first bool) {
		if !first {
			b.WriteByte('\n')
		}
		for i, raw := range cells {
			if i > 0 {
				b.WriteByte('\t')
			}
			clean := cleanTableCellForExport(raw)
			if strings.ContainsAny(clean, "\t\n\r\"") {
				b.WriteByte('"')
				b.WriteString(strings.ReplaceAll(clean, `"`, `""`))
				b.WriteByte('"')
			} else {
				b.WriteString(clean)
			}
		}
	}

	first := true
	if len(tbl.Headers) > 0 {
		writeRow(tbl.Headers, true)
		first = false
	}
	for _, row := range tbl.Rows {
		writeRow(row, first)
		first = false
	}
	return b.String()
}

// FormatTableCSV formats tbl as RFC 4180 CSV with an optional UTF-8 BOM (\xEF\xBB\xBF)
// so Windows Excel opens CJK content with zero mojibake.
func FormatTableCSV(tbl MarkdownTable, withUTF8BOM bool) string {
	var buf bytes.Buffer
	if withUTF8BOM {
		buf.WriteString("\xEF\xBB\xBF")
	}
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	cleanRow := func(cells []string) []string {
		out := make([]string, len(cells))
		for i, c := range cells {
			out[i] = cleanTableCellForExport(c)
		}
		return out
	}
	if len(tbl.Headers) > 0 {
		_ = w.Write(cleanRow(tbl.Headers))
	}
	for _, row := range tbl.Rows {
		_ = w.Write(cleanRow(row))
	}
	w.Flush()
	return buf.String()
}

// StripMarkdownToPlainText converts Markdown into clean, readable plain text suitable
// for pasting into Word, Email, WeChat, or Feishu: headings and lists are normalized,
// GFM tables become TSV rows, inline emphasis/links are unwrapped, and code fences are
// stripped while keeping the code block content intact.
func StripMarkdownToPlainText(md string) string {
	lines := splitNormalizedLines(md)
	var out []string

	inFence := false
	var fenceChar byte
	fenceLen := 0

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if fc, fl, ok := parseFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				continue
			}
			if fc == fenceChar && fl >= fenceLen && strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(fc))) == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				continue
			}
		}
		if inFence {
			out = append(out, line)
			continue
		}

		// Convert GFM tables to TSV lines.
		if tbl, nextIdx, ok := parseGFMTableAt(lines, i, 0); ok {
			out = append(out, strings.Split(FormatTableTSV(tbl), "\n")...)
			i = nextIdx - 1
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}

		// Skip thematic horizontal rules (---, ***, ___) and Setext underlines (===).
		if isHorizontalRule(trimmed) {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		if _, isSetext := parseSetextUnderline(line); isSetext && len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			continue
		}

		// ATX heading.
		if _, title, ok := parseATXHeading(line); ok {
			out = append(out, stripInlineMarkdown(title))
			continue
		}

		// Blockquote prefix.
		work := line
		for {
			ltrim := strings.TrimLeft(work, " \t")
			if strings.HasPrefix(ltrim, ">") {
				work = strings.TrimPrefix(strings.TrimPrefix(ltrim, ">"), " ")
				continue
			}
			break
		}

		// Unordered / task list items.
		indentLen := len(work) - len(strings.TrimLeft(work, " \t"))
		indent := work[:indentLen]
		rest := work[indentLen:]
		switch {
		case strings.HasPrefix(rest, "- [x] ") || strings.HasPrefix(rest, "- [X] ") ||
			strings.HasPrefix(rest, "* [x] ") || strings.HasPrefix(rest, "* [X] "):
			out = append(out, indent+"[x] "+stripInlineMarkdown(rest[6:]))
		case strings.HasPrefix(rest, "- [ ] ") || strings.HasPrefix(rest, "* [ ] "):
			out = append(out, indent+"[ ] "+stripInlineMarkdown(rest[6:]))
		case strings.HasPrefix(rest, "- ") || strings.HasPrefix(rest, "* ") || strings.HasPrefix(rest, "+ "):
			out = append(out, indent+"• "+stripInlineMarkdown(rest[2:]))
		default:
			out = append(out, stripInlineMarkdown(work))
		}
	}

	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	for len(out) > 0 && strings.TrimSpace(out[0]) == "" {
		out = out[1:]
	}
	return strings.Join(out, "\n")
}

// OutlineHeading represents a Markdown heading extracted for document outline navigation.
type OutlineHeading struct {
	Level int    `json:"level"`
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Line  int    `json:"line"`
}

// ExtractMarkdownOutline extracts H1–H6 ATX headings and H1–H2 Setext headings
// outside fenced code blocks with stable GitHub/MyGo-compatible CJK-friendly anchor slugs.
func ExtractMarkdownOutline(md string) []OutlineHeading {
	lines := splitNormalizedLines(md)
	var headings []OutlineHeading
	slugCounts := make(map[string]int)

	addHeading := func(level int, rawTitle string, lineNum int) {
		title := strings.TrimSpace(stripInlineMarkdown(rawTitle))
		if title == "" {
			return
		}
		baseSlug := generateHeadingSlug(title)
		slug := baseSlug
		if n := slugCounts[baseSlug]; n > 0 {
			slug = baseSlug + "-" + strconv.Itoa(n)
		}
		slugCounts[baseSlug]++

		headings = append(headings, OutlineHeading{
			Level: level,
			Title: title,
			Slug:  slug,
			Line:  lineNum,
		})
	}

	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0
	canStartIndentedCode := true
	inIndentedCode := false

	var paraLines []string
	paraStartLine := 0

	clearPara := func() {
		paraLines = paraLines[:0]
		paraStartLine = 0
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		qDepth, _ := stripBlockquotePrefix(line)
		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
		}
		if fqd, fc, fl, finfo, ok := parseFlexibleFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceQuoteDepth = fqd
				clearPara()
				canStartIndentedCode = false
				inIndentedCode = false
				continue
			}
			if fqd == fenceQuoteDepth && fc == fenceChar && fl >= fenceLen && finfo == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				canStartIndentedCode = true
				continue
			}
		}
		if inFence {
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			clearPara()
			canStartIndentedCode = true
			inIndentedCode = false
			continue
		}

		// Indented code block (4 spaces / leading tab when preceded by blank or indented code).
		if (canStartIndentedCode || inIndentedCode) && leadingIndentColumns(line) >= 4 {
			clearPara()
			inIndentedCode = true
			canStartIndentedCode = false
			continue
		}
		inIndentedCode = false

		// Check Setext heading underline when preceded by a paragraph.
		if len(paraLines) > 0 {
			if level, ok := parseSetextUnderline(line); ok {
				addHeading(level, strings.Join(paraLines, " "), paraStartLine)
				clearPara()
				canStartIndentedCode = true
				continue
			}
		}

		// Skip GFM tables so table rows cannot become Setext headings.
		if _, nextIdx, ok := parseGFMTableAt(lines, i, 0); ok {
			clearPara()
			canStartIndentedCode = false
			i = nextIdx - 1
			continue
		}

		// ATX heading.
		if level, rawTitle, ok := parseATXHeading(line); ok {
			clearPara()
			canStartIndentedCode = true
			addHeading(level, rawTitle, i+1)
			continue
		}

		// Blockquote, list item, or horizontal rule breaks paragraph context.
		if qDepth > 0 || isListItemLine(line) || (leadingIndentColumns(line) < 4 && isHorizontalRule(trimmed)) {
			clearPara()
			canStartIndentedCode = false
			continue
		}

		// Regular paragraph line (candidate for a following Setext underline).
		if len(paraLines) == 0 {
			paraStartLine = i + 1
		}
		paraLines = append(paraLines, trimmed)
		canStartIndentedCode = false
	}
	return headings
}

// HTMLTableToMarkdown converts the first HTML <table>...</table> block (for example
// pasted from Excel, WPS, Google Sheets, or a browser) into a clean GFM Markdown table.
func HTMLTableToMarkdown(rawHTML string) (string, bool) {
	start := asciiIndexFold(rawHTML, "<table")
	if start < 0 {
		return "", false
	}
	openEnd := strings.IndexByte(rawHTML[start:], '>')
	if openEnd < 0 {
		return "", false
	}
	bodyStart := start + openEnd + 1
	endRel := asciiIndexFold(rawHTML[bodyStart:], "</table>")
	var tableContent string
	if endRel >= 0 {
		tableContent = rawHTML[bodyStart : bodyStart+endRel]
	} else {
		tableContent = rawHTML[bodyStart:]
	}

	rows := parseHTMLTableRows(tableContent)
	if len(rows) == 0 {
		return "", false
	}
	maxCols := 0
	for _, r := range rows {
		if len(r) > maxCols {
			maxCols = len(r)
		}
	}
	if maxCols == 0 {
		return "", false
	}
	return renderGFMTable(rows, maxCols), true
}

// TSVToMarkdownTable converts tab-separated clipboard text (e.g. copied from Excel or WPS)
// into a GFM Markdown table when it has at least 2 rows and 2 columns with consistent tabs.
func TSVToMarkdownTable(tsv string) (string, bool) {
	normalized := strings.ReplaceAll(tsv, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	normalized = strings.TrimRight(normalized, "\n")
	if strings.TrimSpace(normalized) == "" || !strings.ContainsRune(normalized, '\t') {
		return "", false
	}

	rows := parseTSVRecords(normalized)
	if len(rows) < 2 {
		return "", false
	}
	cols := len(rows[0])
	if cols < 2 {
		return "", false
	}
	for _, r := range rows[1:] {
		if len(r) != cols {
			return "", false
		}
	}
	return renderGFMTable(rows, cols), true
}

func splitNormalizedLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Split(s, "\n")
}

func parseFenceLine(line string) (fenceChar byte, fenceLen int, ok bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) {
		return 0, 0, false
	}
	ch := line[i]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	n := j - i
	if n < 3 {
		return 0, 0, false
	}
	// Backtick info strings cannot contain backticks in CommonMark.
	if ch == '`' && strings.ContainsRune(line[j:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func stripBlockquotePrefix(line string) (depth int, rest string) {
	s := line
	for {
		i := 0
		for i < len(s) && i < 3 && s[i] == ' ' {
			i++
		}
		if i < len(s) && s[i] == '>' {
			depth++
			s = s[i+1:]
			if len(s) > 0 && s[0] == ' ' {
				s = s[1:]
			} else if len(s) > 0 && s[0] == '\t' {
				s = "   " + s[1:]
			}
			continue
		}
		break
	}
	return depth, s
}

func leadingIndentColumns(s string) int {
	cols := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			cols++
		case '\t':
			cols += 4 - (cols % 4)
		default:
			return cols
		}
	}
	return cols
}

// parseFlexibleFenceLine recognizes fenced code block delimiters inside
// blockquotes (`> ``` `) and indented containers (e.g. list items).
func parseFlexibleFenceLine(line string) (quoteDepth int, fenceChar byte, fenceLen int, info string, ok bool) {
	quoteDepth, rest := stripBlockquotePrefix(line)
	i := 0
	for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t') {
		i++
	}
	if i >= len(rest) {
		return 0, 0, 0, "", false
	}
	ch := rest[i]
	if ch != '`' && ch != '~' {
		return 0, 0, 0, "", false
	}
	j := i
	for j < len(rest) && rest[j] == ch {
		j++
	}
	n := j - i
	if n < 3 {
		return 0, 0, 0, "", false
	}
	tail := rest[j:]
	if ch == '`' && strings.ContainsRune(tail, '`') {
		return 0, 0, 0, "", false
	}
	return quoteDepth, ch, n, strings.TrimSpace(tail), true
}

func parseSetextUnderline(line string) (level int, ok bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) {
		return 0, false
	}
	ch := line[i]
	if ch != '=' && ch != '-' {
		return 0, false
	}
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	if j == i {
		return 0, false
	}
	for k := j; k < len(line); k++ {
		if line[k] != ' ' && line[k] != '\t' {
			return 0, false
		}
	}
	if ch == '=' {
		return 1, true
	}
	return 2, true
}

func isListItemLine(line string) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) {
		return false
	}
	ch := line[i]
	if ch == '-' || ch == '*' || ch == '+' {
		return i+1 < len(line) && (line[i+1] == ' ' || line[i+1] == '\t')
	}
	if ch >= '0' && ch <= '9' {
		j := i
		for j < len(line) && j-i < 9 && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j < len(line) && (line[j] == '.' || line[j] == ')') {
			return j+1 < len(line) && (line[j+1] == ' ' || line[j+1] == '\t')
		}
	}
	return false
}

func parseATXHeading(line string) (level int, title string, ok bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	j := i
	for j < len(line) && line[j] == '#' {
		j++
	}
	level = j - i
	if level < 1 || level > 6 {
		return 0, "", false
	}
	if j < len(line) && line[j] != ' ' && line[j] != '\t' {
		return 0, "", false
	}
	rest := strings.TrimSpace(line[j:])
	// Strip optional closing sequence of '#' preceded by whitespace.
	trimmedRight := strings.TrimRight(rest, "#")
	if len(trimmedRight) < len(rest) {
		if trimmedRight == "" || strings.HasSuffix(trimmedRight, " ") || strings.HasSuffix(trimmedRight, "\t") {
			rest = strings.TrimSpace(trimmedRight)
		}
	}
	return level, rest, true
}

func isHorizontalRule(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var marker rune
	count := 0
	for _, r := range trimmed {
		if r == ' ' || r == '\t' {
			continue
		}
		if r != '-' && r != '*' && r != '_' {
			return false
		}
		if marker == 0 {
			marker = r
		} else if r != marker {
			return false
		}
		count++
	}
	return count >= 3
}

func hasUnescapedPipe(line string) bool {
	i := 0
	for i < len(line) {
		if line[i] == '\\' {
			bs := 0
			for i+bs < len(line) && line[i+bs] == '\\' {
				bs++
			}
			if i+bs < len(line) && line[i+bs] == '|' {
				if bs%2 == 0 {
					return true
				}
				i += bs + 1
				continue
			}
			i += bs
			continue
		}
		if line[i] == '|' {
			return true
		}
		i++
	}
	return false
}

func splitGFMTableRow(line string) ([]string, bool) {
	s := strings.TrimSpace(line)
	if s == "" {
		return nil, false
	}
	if strings.HasPrefix(s, "|") {
		s = s[1:]
	}
	// Strip trailing unescaped '|'. An even run of backslashes before the closing '|'
	// escapes pairs of backslashes rather than the pipe itself, so unescape them too.
	if strings.HasSuffix(s, "|") {
		bs := 0
		for i := len(s) - 2; i >= 0 && s[i] == '\\'; i-- {
			bs++
		}
		if bs%2 == 0 {
			s = s[:len(s)-1-bs] + strings.Repeat(`\`, bs/2)
		}
	}

	var cells []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			bs := 0
			for i+bs < len(s) && s[i+bs] == '\\' {
				bs++
			}
			if i+bs < len(s) && s[i+bs] == '|' {
				for k := 0; k < bs/2; k++ {
					cur.WriteByte('\\')
				}
				if bs%2 == 1 {
					// Odd backslashes escape the pipe as a literal character inside the cell.
					cur.WriteByte('|')
					i += bs
					continue
				}
				// Even backslashes leave the pipe unescaped so it splits the cell.
				cells = append(cells, strings.TrimSpace(cur.String()))
				cur.Reset()
				i += bs
				continue
			}
			for k := 0; k < bs; k++ {
				cur.WriteByte('\\')
			}
			i += bs - 1
			continue
		}
		if s[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(s[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells, len(cells) > 0
}

func parseGFMDelimiterRow(line string) ([]string, bool) {
	cells, ok := splitGFMTableRow(line)
	if !ok || len(cells) == 0 {
		return nil, false
	}
	aligns := make([]string, len(cells))
	for i, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" {
			return nil, false
		}
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		inner := strings.TrimPrefix(c, ":")
		inner = strings.TrimSuffix(inner, ":")
		if len(inner) == 0 {
			return nil, false
		}
		for k := 0; k < len(inner); k++ {
			if inner[k] != '-' {
				return nil, false
			}
		}
		switch {
		case left && right:
			aligns[i] = "center"
		case left:
			aligns[i] = "left"
		case right:
			aligns[i] = "right"
		default:
			aligns[i] = ""
		}
	}
	return aligns, true
}

func cleanTableCellForExport(cell string) string {
	s := replaceHTMLBreaks(cell, "\n")
	s = stripInlineMarkdown(s)
	return strings.TrimSpace(s)
}

func replaceHTMLBreaks(s, repl string) string {
	if strings.IndexByte(s, '<') < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '<' && asciiHasPrefixFold(s[i:], "<br") {
			end := strings.IndexByte(s[i:], '>')
			if end >= 0 {
				inner := strings.TrimSpace(s[i+3 : i+end])
				if inner == "" || inner == "/" {
					b.WriteString(repl)
					i += end + 1
					continue
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func asciiLowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			buf := make([]byte, len(s))
			copy(buf, s[:i])
			for j := i; j < len(s); j++ {
				buf[j] = asciiLowerByte(s[j])
			}
			return string(buf)
		}
	}
	return s
}

func asciiHasPrefixFold(s, prefixLower string) bool {
	if len(s) < len(prefixLower) {
		return false
	}
	for i := 0; i < len(prefixLower); i++ {
		if asciiLowerByte(s[i]) != prefixLower[i] {
			return false
		}
	}
	return true
}

func asciiIndexFold(s, needleLower string) int {
	n := len(needleLower)
	if n == 0 {
		return 0
	}
	if len(s) < n {
		return -1
	}
	first := needleLower[0]
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		if asciiLowerByte(s[i]) != first {
			continue
		}
		if asciiHasPrefixFold(s[i:], needleLower) {
			return i
		}
	}
	return -1
}

func stripInlineMarkdown(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) && isMarkdownEscapable(s[i+1]) {
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		// Inline code span: match exact backtick run count and strip single symmetric outer spaces.
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := findClosingBackticksProto(s, i+ticks, ticks); closeIdx >= 0 {
				content := s[i+ticks : closeIdx]
				if len(content) >= 2 && content[0] == ' ' && content[len(content)-1] == ' ' && strings.Trim(content, " ") != "" {
					content = content[1 : len(content)-1]
				}
				b.WriteString(content)
				i = closeIdx + ticks
				continue
			}
			// Unmatched backtick run: emit literally so trailing sub-runs cannot mismatch later.
			b.WriteString(s[i : i+ticks])
			i += ticks
			continue
		}
		// Inline HTML tags (<br>, <b>, <i>, <code>, <span>, <sub>, <sup>, <mark>, etc.)
		// while preserving programming generics like List<String> and Vec<S>.
		if s[i] == '<' {
			if repl, nextIdx, ok := matchInlineFormattingHTMLTag(s, i); ok {
				b.WriteString(repl)
				i = nextIdx
				continue
			}
		}
		// HTML entities (&amp;, &lt;, &#39;, etc.) outside code spans.
		if s[i] == '&' {
			if decoded, nextIdx, ok := decodeHTMLEntityAt(s, i); ok {
				b.WriteString(decoded)
				i = nextIdx
				continue
			}
		}
		// Image ![alt](url) or link [label](url).
		if s[i] == '!' && i+1 < len(s) && s[i+1] == '[' {
			if label, nextIdx, ok := parseMarkdownLink(s, i+1); ok {
				b.WriteString(stripInlineMarkdown(label))
				i = nextIdx
				continue
			}
		}
		if s[i] == '[' {
			if label, nextIdx, ok := parseMarkdownLink(s, i); ok {
				b.WriteString(stripInlineMarkdown(label))
				i = nextIdx
				continue
			}
		}
		// Strikethrough ~~text~~.
		if strings.HasPrefix(s[i:], "~~") {
			if end := strings.Index(s[i+2:], "~~"); end > 0 {
				b.WriteString(stripInlineMarkdown(s[i+2 : i+2+end]))
				i = i + 2 + end + 2
				continue
			}
		}
		// Bold italic ***text*** or ___text___ (also handles ***bold** and italic*).
		if strings.HasPrefix(s[i:], "***") {
			if end := strings.Index(s[i+3:], "***"); end > 0 {
				b.WriteString(stripInlineMarkdown(s[i+3 : i+3+end]))
				i = i + 3 + end + 3
				continue
			}
			if innerBoldEnd := strings.Index(s[i+3:], "**"); innerBoldEnd > 0 {
				afterBold := i + 3 + innerBoldEnd + 2
				if closeStar := strings.IndexByte(s[afterBold:], '*'); closeStar >= 0 && afterBold+closeStar > i+1 && s[afterBold+closeStar-1] != ' ' {
					b.WriteString(stripInlineMarkdown(s[i+1 : afterBold+closeStar]))
					i = afterBold + closeStar + 1
					continue
				}
			}
		}
		if strings.HasPrefix(s[i:], "___") && isDelimiterWordBoundaryBefore(s, i) {
			if end := strings.Index(s[i+3:], "___"); end > 0 && isDelimiterWordBoundaryAfter(s, i+3+end+3) {
				b.WriteString(stripInlineMarkdown(s[i+3 : i+3+end]))
				i = i + 3 + end + 3
				continue
			}
		}
		// Bold **text** or __text__.
		if strings.HasPrefix(s[i:], "**") {
			if end := strings.Index(s[i+2:], "**"); end > 0 {
				// Handle nested italic ending together with bold: **bold *italic***.
				if i+2+end+2 < len(s) && s[i+2+end+2] == '*' && strings.ContainsRune(s[i+2:i+2+end], '*') {
					end++
				}
				b.WriteString(stripInlineMarkdown(s[i+2 : i+2+end]))
				i = i + 2 + end + 2
				continue
			}
		}
		if strings.HasPrefix(s[i:], "__") && isDelimiterWordBoundaryBefore(s, i) {
			if end := strings.Index(s[i+2:], "__"); end > 0 {
				if i+2+end+2 < len(s) && s[i+2+end+2] == '_' && strings.ContainsRune(s[i+2:i+2+end], '_') {
					end++
				}
				if isDelimiterWordBoundaryAfter(s, i+2+end+2) {
					b.WriteString(stripInlineMarkdown(s[i+2 : i+2+end]))
					i = i + 2 + end + 2
					continue
				}
			}
		}
		// Italic *text* or _text_.
		if s[i] == '*' && i+1 < len(s) && s[i+1] != ' ' && s[i+1] != '*' {
			if closeIdx := findClosingSingleEmphasis(s, i+1, '*'); closeIdx > i+1 {
				b.WriteString(stripInlineMarkdown(s[i+1 : closeIdx]))
				i = closeIdx + 1
				continue
			}
		}
		if s[i] == '_' && i+1 < len(s) && s[i+1] != ' ' && s[i+1] != '_' && isDelimiterWordBoundaryBefore(s, i) {
			if closeIdx := findClosingSingleEmphasis(s, i+1, '_'); closeIdx > i+1 && isDelimiterWordBoundaryAfter(s, closeIdx+1) {
				b.WriteString(stripInlineMarkdown(s[i+1 : closeIdx]))
				i = closeIdx + 1
				continue
			}
		}

		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isMarkdownEscapable(b byte) bool {
	switch b {
	case '\\', '`', '*', '_', '{', '}', '[', ']', '(', ')', '#', '+', '-', '.', '!', '|', '~', '<', '>', '&':
		return true
	default:
		return false
	}
}

func isDelimiterWordBoundaryBefore(s string, idx int) bool {
	if idx <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:idx])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

func isDelimiterWordBoundaryAfter(s string, idx int) bool {
	if idx >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[idx:])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

func findClosingSingleEmphasis(s string, from int, ch byte) int {
	for j := from; j < len(s); j++ {
		if s[j] == '\\' && j+1 < len(s) {
			j++
			continue
		}
		if s[j] == ch {
			// Skip nested double delimiter **...** / __...__ inside single emphasis (e.g. *italic **bold***).
			if j+1 < len(s) && s[j+1] == ch && (j == from || s[j-1] == ' ' || s[j-1] == '\t') {
				delim := string([]byte{ch, ch})
				if endRel := strings.Index(s[j+2:], delim); endRel > 0 {
					j = j + 2 + endRel + 1
					continue
				}
			}
			if j > from && s[j-1] != ' ' {
				return j
			}
		}
	}
	return -1
}

func decodeHTMLEntityAt(s string, start int) (string, int, bool) {
	if start >= len(s) || s[start] != '&' {
		return "", 0, false
	}
	limit := min(len(s), start+32)
	semi := -1
	for j := start + 1; j < limit; j++ {
		c := s[j]
		if c == ';' {
			semi = j
			break
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '<' || c == '>' || c == '&' {
			break
		}
	}
	if semi <= start+1 {
		return "", 0, false
	}
	cand := s[start : semi+1]
	decoded := html.UnescapeString(cand)
	if decoded == cand {
		return "", 0, false
	}
	return decoded, semi + 1, true
}

func isInlineFormattingHTMLTagName(lowerName string) bool {
	switch lowerName {
	case "b", "strong", "i", "em", "u", "s", "del", "ins",
		"code", "kbd", "samp", "var", "mark", "small", "sub", "sup",
		"span", "a", "abbr", "cite", "q", "time", "font", "tt", "big",
		"strike", "bdi", "bdo", "wbr", "ruby", "rt", "rp", "br":
		return true
	default:
		return false
	}
}

func isASCIIIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func matchInlineFormattingHTMLTag(s string, start int) (repl string, nextIdx int, ok bool) {
	if start >= len(s) || s[start] != '<' {
		return "", 0, false
	}
	pos := start + 1
	if pos >= len(s) {
		return "", 0, false
	}
	closing := false
	if s[pos] == '/' {
		closing = true
		pos++
	}
	nameStart := pos
	for pos < len(s) && ((s[pos] >= 'a' && s[pos] <= 'z') || (s[pos] >= 'A' && s[pos] <= 'Z')) {
		pos++
	}
	if pos == nameStart {
		return "", 0, false
	}
	rawName := s[nameStart:pos]
	lowerName := asciiLower(rawName)
	if !isInlineFormattingHTMLTagName(lowerName) {
		return "", 0, false
	}

	// Next byte after tag name must terminate the name (whitespace, '/', or '>').
	if pos >= len(s) {
		return "", 0, false
	}
	if s[pos] != '>' && s[pos] != '/' && s[pos] != ' ' && s[pos] != '\t' && s[pos] != '\n' && s[pos] != '\r' {
		return "", 0, false
	}

	// Find closing '>' while respecting quoted attributes and rejecting nested '<'.
	end := -1
	var quote byte
	for j := pos; j < len(s); j++ {
		c := s[j]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if closing {
			if c == '>' {
				end = j
				break
			}
			if c != ' ' && c != '\t' {
				return "", 0, false
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '<' {
			return "", 0, false
		}
		if c == '>' {
			end = j
			break
		}
	}
	if end < 0 {
		return "", 0, false
	}
	innerAttrs := strings.TrimSpace(s[pos:end])
	if !closing && innerAttrs != "" && innerAttrs != "/" {
		// Reject generic comma-separated parameter lists like Result<A, B>.
		if !strings.ContainsRune(innerAttrs, '=') && strings.ContainsRune(innerAttrs, ',') {
			return "", 0, false
		}
	}

	// Guard single-letter tags against programming generics like Vec<S>, Option<I>, Box<U>, List<A>.
	if !closing && len(rawName) == 1 && innerAttrs == "" && start > 0 && isASCIIIdentByte(s[start-1]) {
		// Uppercase single-letter type parameter immediately after an identifier (e.g. Vec<S>)
		// is a generic, never an HTML tag, even if <s>...</s> appears later in the sentence.
		if rawName[0] >= 'A' && rawName[0] <= 'Z' {
			return "", 0, false
		}
		closeNeedle := "</" + lowerName
		closeRel := asciiIndexFold(s[end+1:], closeNeedle)
		if closeRel < 0 {
			return "", 0, false
		}
		openNeedle := "<" + lowerName
		if openRel := asciiIndexFold(s[end+1:end+1+closeRel], openNeedle); openRel >= 0 {
			return "", 0, false
		}
	}

	if lowerName == "br" {
		if closing {
			return "", end + 1, true
		}
		return "\n", end + 1, true
	}

	// Preserve literal content (with HTML entity decoding, without Markdown emphasis stripping)
	// inside paired <code>...</code> tags.
	if lowerName == "code" && !closing && !strings.HasSuffix(innerAttrs, "/") {
		if closeRel := asciiIndexFold(s[end+1:], "</code"); closeRel >= 0 {
			closeStart := end + 1 + closeRel
			if closeGt := strings.IndexByte(s[closeStart:], '>'); closeGt >= 0 {
				closeTagInner := strings.TrimSpace(s[closeStart+len("</code") : closeStart+closeGt])
				if closeTagInner == "" {
					codeBody := html.UnescapeString(s[end+1 : closeStart])
					return codeBody, closeStart + closeGt + 1, true
				}
			}
		}
	}

	return "", end + 1, true
}

func parseMarkdownLink(s string, openBracket int) (label string, nextIdx int, ok bool) {
	if openBracket >= len(s) || s[openBracket] != '[' {
		return "", 0, false
	}
	depth := 0
	closeBracket := -1
	for i := openBracket; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '[' {
			depth++
		} else if s[i] == ']' {
			depth--
			if depth == 0 {
				closeBracket = i
				break
			}
		}
	}
	if closeBracket < 0 || closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return "", 0, false
	}
	pDepth := 0
	closeParen := -1
	for i := closeBracket + 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '(' {
			pDepth++
		} else if s[i] == ')' {
			pDepth--
			if pDepth == 0 {
				closeParen = i
				break
			}
		}
	}
	if closeParen < 0 {
		return "", 0, false
	}
	return s[openBracket+1 : closeBracket], closeParen + 1, true
}

func generateHeadingSlug(title string) string {
	var b strings.Builder
	prevHyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevHyphen = false
		case r == '-' || r == '_':
			if r == '-' {
				b.WriteRune('-')
				prevHyphen = true
			} else {
				b.WriteRune('_')
				prevHyphen = false
			}
		case unicode.IsSpace(r):
			if b.Len() > 0 && !prevHyphen {
				b.WriteRune('-')
				prevHyphen = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "section"
	}
	return slug
}

func parseHTMLTableRows(content string) [][]string {
	var rows [][]string
	var curRow []string
	inRow := false
	inCell := false
	cellColspan := 1
	var cellBuf strings.Builder

	i := 0
	for i < len(content) {
		if content[i] == '<' {
			end := strings.IndexByte(content[i:], '>')
			if end < 0 {
				if inCell {
					cellBuf.WriteString(content[i:])
				}
				break
			}
			tagRaw := content[i+1 : i+end]
			tagLow := strings.TrimSpace(asciiLower(tagRaw))
			i += end + 1

			if strings.HasPrefix(tagLow, "!--") {
				continue
			}
			closing := strings.HasPrefix(tagLow, "/")
			name := strings.TrimPrefix(tagLow, "/")
			if idx := strings.IndexAny(name, " \t\r\n/"); idx >= 0 {
				name = name[:idx]
			}

			switch name {
			case "tr":
				if !closing {
					if inCell {
						curRow = appendHTMLCell(curRow, cellBuf.String(), cellColspan)
						cellBuf.Reset()
						inCell = false
					}
					if inRow && len(curRow) > 0 {
						rows = append(rows, curRow)
					}
					curRow = nil
					inRow = true
				} else {
					if inCell {
						curRow = appendHTMLCell(curRow, cellBuf.String(), cellColspan)
						cellBuf.Reset()
						inCell = false
					}
					if inRow && len(curRow) > 0 {
						rows = append(rows, curRow)
					}
					curRow = nil
					inRow = false
				}
			case "td", "th":
				if !closing {
					if !inRow {
						inRow = true
						curRow = nil
					}
					if inCell {
						curRow = appendHTMLCell(curRow, cellBuf.String(), cellColspan)
						cellBuf.Reset()
					}
					inCell = true
					cellColspan = parseHTMLColspan(tagRaw)
				} else if inCell {
					curRow = appendHTMLCell(curRow, cellBuf.String(), cellColspan)
					cellBuf.Reset()
					inCell = false
					cellColspan = 1
				}
			case "br", "p", "div", "li":
				if inCell {
					cellBuf.WriteByte(' ')
				}
			case "style", "script":
				if !closing {
					closeTag := "</" + name
					if cIdx := asciiIndexFold(content[i:], closeTag); cIdx >= 0 {
						i += cIdx
						if closeEnd := strings.IndexByte(content[i:], '>'); closeEnd >= 0 {
							i += closeEnd + 1
						}
					}
				}
			}
			continue
		}

		nextTag := strings.IndexByte(content[i:], '<')
		if nextTag < 0 {
			if inCell {
				cellBuf.WriteString(content[i:])
			}
			break
		}
		if inCell {
			cellBuf.WriteString(content[i : i+nextTag])
		}
		i += nextTag
	}

	if inCell {
		curRow = appendHTMLCell(curRow, cellBuf.String(), cellColspan)
	}
	if inRow && len(curRow) > 0 {
		rows = append(rows, curRow)
	}
	return rows
}

func appendHTMLCell(row []string, raw string, colspan int) []string {
	text := html.UnescapeString(raw)
	text = collapseWhitespace(text)
	row = append(row, text)
	for c := 1; c < colspan && c < 64; c++ {
		row = append(row, "")
	}
	return row
}

func parseHTMLColspan(tagRaw string) int {
	low := asciiLower(tagRaw)
	idx := strings.Index(low, "colspan")
	if idx < 0 {
		return 1
	}
	rest := strings.TrimSpace(low[idx+len("colspan"):])
	if !strings.HasPrefix(rest, "=") {
		return 1
	}
	rest = strings.TrimSpace(rest[1:])
	rest = strings.TrimLeft(rest, `"'`)
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 1
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil || n < 1 {
		return 1
	}
	if n > 64 {
		return 64
	}
	return n
}

func collapseWhitespace(s string) string {
	fields := strings.Fields(strings.ReplaceAll(s, "\u00a0", " "))
	return strings.Join(fields, " ")
}

func parseTSVRecords(input string) [][]string {
	var rows [][]string
	var curRow []string
	var curCell strings.Builder
	inQuotes := false

	for i := 0; i < len(input); i++ {
		ch := input[i]
		if inQuotes {
			if ch == '"' {
				if i+1 < len(input) && input[i+1] == '"' {
					curCell.WriteByte('"')
					i++
				} else {
					inQuotes = false
				}
			} else {
				curCell.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case '"':
			if curCell.Len() == 0 {
				inQuotes = true
			} else {
				curCell.WriteByte(ch)
			}
		case '\t':
			curRow = append(curRow, strings.TrimSpace(curCell.String()))
			curCell.Reset()
		case '\n':
			curRow = append(curRow, strings.TrimSpace(curCell.String()))
			curCell.Reset()
			rows = append(rows, curRow)
			curRow = nil
		default:
			curCell.WriteByte(ch)
		}
	}
	if curCell.Len() > 0 || len(curRow) > 0 {
		curRow = append(curRow, strings.TrimSpace(curCell.String()))
		rows = append(rows, curRow)
	}
	return rows
}

func renderGFMTable(rows [][]string, cols int) string {
	var b strings.Builder
	writeRow := func(cells []string) {
		b.WriteByte('|')
		for c := 0; c < cols; c++ {
			val := ""
			if c < len(cells) {
				val = cells[c]
			}
			val = strings.ReplaceAll(val, "\r\n", "<br>")
			val = strings.ReplaceAll(val, "\n", "<br>")
			val = strings.ReplaceAll(val, "|", `\|`)
			b.WriteByte(' ')
			b.WriteString(strings.TrimSpace(val))
			b.WriteString(" |")
		}
	}

	writeRow(rows[0])
	b.WriteString("\n|")
	for c := 0; c < cols; c++ {
		b.WriteString(" --- |")
	}
	for _, r := range rows[1:] {
		b.WriteByte('\n')
		writeRow(r)
	}
	return b.String()
}
