package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	maxXLSXZipEntryBytes  = 32 << 20 // 32 MiB decompressed limit per XML entry
	maxXLSXRowCols        = 2048     // cap sparse column allocation to defeat crafted XFD bombs
	defaultPreviewMaxRows = 100
	maxPreviewMaxRows     = 1000
	defaultPreviewMaxCols = 32
	maxPreviewMaxCols     = 128
)

type xlsxSheetMeta struct {
	Name   string
	RelID  string
	Target string
}

// PreviewXLSX parses an .xlsx workbook using only Go's standard library (archive/zip +
// encoding/xml) and returns a bounded tabular preview with sheet listing and pagination.
func PreviewXLSX(filePath, sheetName string, offsetRow, maxRows, maxCols int) (protocol.WorkspaceTablePreview, error) {
	offsetRow, maxRows, maxCols = normalizeTablePreviewLimits(offsetRow, maxRows, maxCols)

	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, fmt.Errorf("open xlsx zip: %w", err)
	}
	defer zr.Close()

	entries := indexZipEntries(zr.File)
	sheets, err := loadXLSXSheets(entries)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	if len(sheets) == 0 {
		return protocol.WorkspaceTablePreview{}, fmt.Errorf("xlsx workbook contains no worksheets")
	}

	sheetNames := make([]string, len(sheets))
	activeIdx := 0
	for i, s := range sheets {
		sheetNames[i] = s.Name
		if sheetName != "" && s.Name == sheetName {
			activeIdx = i
		}
	}
	if sheetName != "" && sheets[activeIdx].Name != sheetName {
		// Case-insensitive fallback match.
		for i, s := range sheets {
			if strings.EqualFold(s.Name, sheetName) {
				activeIdx = i
				break
			}
		}
	}

	sharedStrings, err := loadXLSXSharedStrings(entries)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}

	active := sheets[activeIdx]
	sheetXML, err := readZipEntryBounded(entries, active.Target, maxXLSXZipEntryBytes)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, fmt.Errorf("read worksheet %q (%s): %w", active.Name, active.Target, err)
	}

	allRows, totalCols, err := parseXLSXSheetRows(sheetXML, sharedStrings)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, fmt.Errorf("parse worksheet %q: %w", active.Name, err)
	}

	preview := buildTablePreview(filePath, "xlsx", allRows, totalCols, offsetRow, maxRows, maxCols, false)
	preview.Sheets = sheetNames
	preview.ActiveSheet = active.Name
	return preview, nil
}

// SummarizeXLSX produces a compact LLM-friendly summary of sheet names, dimensions,
// and first-row headers for attachment staging without dumping raw binary content.
func SummarizeXLSX(filePath string) string {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return ""
	}
	defer zr.Close()

	entries := indexZipEntries(zr.File)
	sheets, err := loadXLSXSheets(entries)
	if err != nil || len(sheets) == 0 {
		return ""
	}
	sharedStrings, _ := loadXLSXSharedStrings(entries)

	const maxSheetsInSummary = 6
	const maxHeadersInSummary = 8

	var parts []string
	for i, s := range sheets {
		if i >= maxSheetsInSummary {
			parts = append(parts, fmt.Sprintf("+%d more sheet(s)", len(sheets)-maxSheetsInSummary))
			break
		}
		raw, err := readZipEntryBounded(entries, s.Target, maxXLSXZipEntryBytes)
		if err != nil {
			parts = append(parts, fmt.Sprintf("%q", s.Name))
			continue
		}
		rows, cols, err := parseXLSXSheetRows(raw, sharedStrings)
		if err != nil {
			parts = append(parts, fmt.Sprintf("%q", s.Name))
			continue
		}
		dataRows := max(0, len(rows)-1)
		headerList := formatCompactHeaders(rows, maxHeadersInSummary)
		if headerList != "" {
			parts = append(parts, fmt.Sprintf("%q (%d rows x %d cols; headers: %s)", s.Name, dataRows, cols, headerList))
		} else {
			parts = append(parts, fmt.Sprintf("%q (%d rows x %d cols)", s.Name, dataRows, cols))
		}
	}

	sheetWord := "sheets"
	if len(sheets) == 1 {
		sheetWord = "sheet"
	}
	return fmt.Sprintf("XLSX workbook (%d %s): %s", len(sheets), sheetWord, strings.Join(parts, "; "))
}

func indexZipEntries(files []*zip.File) map[string]*zip.File {
	entries := make(map[string]*zip.File, len(files)*2)
	for _, f := range files {
		norm := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, `\`, "/")), "/")
		entries[norm] = f
		low := strings.ToLower(norm)
		if _, exists := entries[low]; !exists {
			entries[low] = f
		}
	}
	return entries
}

func readZipEntryBounded(entries map[string]*zip.File, entryPath string, limit int64) ([]byte, error) {
	norm := strings.TrimPrefix(path.Clean(strings.ReplaceAll(entryPath, `\`, "/")), "/")
	f, ok := entries[norm]
	if !ok {
		f, ok = entries[strings.ToLower(norm)]
	}
	if !ok {
		return nil, fmt.Errorf("missing archive entry %q", entryPath)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("archive entry %q exceeds safety limit of %d bytes", entryPath, limit)
	}
	return data, nil
}

func loadXLSXSheets(entries map[string]*zip.File) ([]xlsxSheetMeta, error) {
	wbXML, err := readZipEntryBounded(entries, "xl/workbook.xml", maxXLSXZipEntryBytes)
	if err != nil {
		return nil, fmt.Errorf("read xl/workbook.xml: %w", err)
	}

	rels := map[string]string{}
	if relsXML, err := readZipEntryBounded(entries, "xl/_rels/workbook.xml.rels", maxXLSXZipEntryBytes); err == nil {
		rels = parseWorkbookRels(relsXML)
	}

	dec := xml.NewDecoder(bytes.NewReader(wbXML))
	var sheets []xlsxSheetMeta
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode xl/workbook.xml: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sheet" {
			continue
		}
		var meta xlsxSheetMeta
		for _, attr := range se.Attr {
			switch attr.Name.Local {
			case "name":
				meta.Name = attr.Value
			case "id":
				// Prefer relationships namespace r:id when present, or plain id attribute.
				if meta.RelID == "" || strings.Contains(strings.ToLower(attr.Name.Space), "relationship") {
					meta.RelID = attr.Value
				}
			}
		}
		if meta.Name == "" {
			meta.Name = fmt.Sprintf("Sheet%d", len(sheets)+1)
		}
		if target, ok := rels[meta.RelID]; ok && target != "" {
			meta.Target = normalizeXLSXRelTarget(target)
		} else {
			meta.Target = fmt.Sprintf("xl/worksheets/sheet%d.xml", len(sheets)+1)
		}
		sheets = append(sheets, meta)
	}
	return sheets, nil
}

func parseWorkbookRels(raw []byte) map[string]string {
	rels := make(map[string]string)
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		var id, target string
		for _, attr := range se.Attr {
			switch attr.Name.Local {
			case "Id":
				id = attr.Value
			case "Target":
				target = attr.Value
			}
		}
		if id != "" && target != "" {
			rels[id] = target
		}
	}
	return rels
}

func normalizeXLSXRelTarget(target string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(target), `\`, "/")
	if strings.HasPrefix(clean, "/") {
		return strings.TrimPrefix(path.Clean(clean), "/")
	}
	return strings.TrimPrefix(path.Clean("xl/"+clean), "/")
}

func loadXLSXSharedStrings(entries map[string]*zip.File) ([]string, error) {
	raw, err := readZipEntryBounded(entries, "xl/sharedStrings.xml", maxXLSXZipEntryBytes)
	if err != nil {
		// sharedStrings.xml is optional in valid .xlsx workbooks.
		return nil, nil
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	inSI := false
	inT := false
	var cur strings.Builder

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode xl/sharedStrings.xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				if inSI {
					inT = true
				}
			}
		case xml.CharData:
			if inSI && inT {
				cur.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "si":
				if inSI {
					out = append(out, cur.String())
					inSI = false
				}
			}
		}
	}
	return out, nil
}

func parseXLSXSheetRows(raw []byte, sharedStrings []string) ([][]string, int, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))

	var rows [][]string
	maxCols := 0

	inRow := false
	inCell := false
	inValue := false
	inFormula := false
	inInlineStr := false
	inInlineT := false

	var curRow []string
	nextCol := 0
	curCol := 0
	cellType := ""
	var valBuf strings.Builder
	var formulaBuf strings.Builder
	var inlineBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow = true
				curRow = nil
				nextCol = 0
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = ""
				valBuf.Reset()
				formulaBuf.Reset()
				inlineBuf.Reset()
				curCol = nextCol
				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "r":
						if idx, ok := parseXLSXColIndex(attr.Value); ok {
							curCol = idx
						}
					case "t":
						cellType = attr.Value
					}
				}
				nextCol = curCol + 1
			case "v":
				if inCell {
					inValue = true
				}
			case "f":
				if inCell {
					inFormula = true
				}
			case "is":
				if inCell {
					inInlineStr = true
				}
			case "t":
				if inCell && inInlineStr {
					inInlineT = true
				}
			}
		case xml.CharData:
			if inValue {
				valBuf.Write(t)
			} else if inFormula {
				formulaBuf.Write(t)
			} else if inInlineT {
				inlineBuf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inValue = false
			case "f":
				inFormula = false
			case "t":
				inInlineT = false
			case "is":
				inInlineStr = false
			case "c":
				if inCell {
					cellVal := resolveXLSXCellValue(cellType, valBuf.String(), formulaBuf.String(), inlineBuf.String(), sharedStrings)
					if curCol >= 0 && curCol < maxXLSXRowCols {
						if curCol >= len(curRow) {
							grown := make([]string, curCol+1)
							copy(grown, curRow)
							curRow = grown
						}
						curRow[curCol] = cellVal
					}
					inCell = false
				}
			case "row":
				if inRow {
					// Trim trailing empty cells on each row.
					end := len(curRow)
					for end > 0 && curRow[end-1] == "" {
						end--
					}
					curRow = curRow[:end]
					if len(curRow) > 0 {
						if len(curRow) > maxCols {
							maxCols = len(curRow)
						}
						rows = append(rows, curRow)
					}
					inRow = false
				}
			}
		}
	}
	return rows, maxCols, nil
}

func resolveXLSXCellValue(cellType, val, formula, inlineStr string, sharedStrings []string) string {
	switch cellType {
	case "s":
		idx, err := strconv.Atoi(strings.TrimSpace(val))
		if err == nil && idx >= 0 && idx < len(sharedStrings) {
			return sharedStrings[idx]
		}
		return val
	case "inlineStr":
		return inlineStr
	case "b":
		switch strings.TrimSpace(val) {
		case "1", "true", "TRUE":
			return "TRUE"
		case "0", "false", "FALSE":
			return "FALSE"
		default:
			return val
		}
	case "str", "e":
		return val
	default:
		if val != "" {
			return val
		}
		if formula != "" {
			return "=" + formula
		}
		return ""
	}
}

// parseXLSXColIndex decodes an Excel cell reference such as "A1" -> 0, "Z5" -> 25, "AA12" -> 26.
func parseXLSXColIndex(ref string) (int, bool) {
	col := 0
	seen := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			seen = true
			continue
		}
		break
	}
	if !seen || col <= 0 {
		return 0, false
	}
	return col - 1, true
}

func normalizeTablePreviewLimits(offsetRow, maxRows, maxCols int) (int, int, int) {
	if offsetRow < 0 {
		offsetRow = 0
	}
	if maxRows <= 0 {
		maxRows = defaultPreviewMaxRows
	} else if maxRows > maxPreviewMaxRows {
		maxRows = maxPreviewMaxRows
	}
	if maxCols <= 0 {
		maxCols = defaultPreviewMaxCols
	} else if maxCols > maxPreviewMaxCols {
		maxCols = maxPreviewMaxCols
	}
	return offsetRow, maxRows, maxCols
}

func buildTablePreview(
	filePath, format string,
	allRows [][]string,
	totalCols int,
	offsetRow, maxRows, maxCols int,
	inputTruncated bool,
) protocol.WorkspaceTablePreview {
	displayCols := totalCols
	colTruncated := false
	if displayCols > maxCols {
		displayCols = maxCols
		colTruncated = true
	}

	preview := protocol.WorkspaceTablePreview{
		Path:      filePath,
		Format:    format,
		TotalCols: totalCols,
		OffsetRow: offsetRow,
	}
	if len(allRows) == 0 {
		preview.Truncated = inputTruncated
		return preview
	}

	preview.Headers = fitRowToCols(allRows[0], displayCols)
	dataRows := allRows[1:]
	preview.TotalRows = len(dataRows)

	if offsetRow >= len(dataRows) {
		preview.Rows = [][]string{}
		preview.Truncated = inputTruncated || colTruncated
		return preview
	}

	end := offsetRow + maxRows
	rowTruncated := false
	if end < len(dataRows) {
		rowTruncated = true
	} else {
		end = len(dataRows)
	}

	outRows := make([][]string, 0, end-offsetRow)
	for _, r := range dataRows[offsetRow:end] {
		outRows = append(outRows, fitRowToCols(r, displayCols))
	}
	preview.Rows = outRows
	preview.Truncated = inputTruncated || colTruncated || rowTruncated
	return preview
}

func fitRowToCols(row []string, cols int) []string {
	if cols <= 0 {
		return nil
	}
	out := make([]string, cols)
	for i := 0; i < cols && i < len(row); i++ {
		out[i] = row[i]
	}
	return out
}

func formatCompactHeaders(rows [][]string, maxHeaders int) string {
	if len(rows) == 0 || len(rows[0]) == 0 {
		return ""
	}
	var out []string
	for _, h := range rows[0] {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		out = append(out, h)
		if len(out) >= maxHeaders {
			break
		}
	}
	return strings.Join(out, ", ")
}
