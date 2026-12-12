package office

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const maxCSVReadBytes = 16 << 20 // 16 MiB preview/summary read cap

// PreviewCSV reads a CSV or TSV file (stripping UTF-8 BOM, supporting ragged rows,
// and capping total read bytes) and returns a bounded WorkspaceTablePreview.
func PreviewCSV(filePath string, sep rune, offsetRow, maxRows, maxCols int) (protocol.WorkspaceTablePreview, error) {
	offsetRow, maxRows, maxCols = normalizeTablePreviewLimits(offsetRow, maxRows, maxCols)
	sep = resolveCSVDelimiter(filePath, sep)
	format := "csv"
	if sep == '\t' {
		format = "tsv"
	}

	allRows, totalCols, truncated, err := readCSVRowsBounded(filePath, sep, maxCSVReadBytes)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	return buildTablePreview(filePath, format, allRows, totalCols, offsetRow, maxRows, maxCols, truncated), nil
}

// SummarizeCSV returns a concise table summary (row count, column count, headers)
// for attachment staging.
func SummarizeCSV(filePath string, sep rune) string {
	sep = resolveCSVDelimiter(filePath, sep)
	label := "CSV"
	if sep == '\t' {
		label = "TSV"
	}
	rows, cols, truncated, err := readCSVRowsBounded(filePath, sep, maxCSVReadBytes)
	if err != nil || len(rows) == 0 {
		return ""
	}
	dataRows := max(0, len(rows)-1)
	suffix := ""
	if truncated {
		suffix = "+"
	}
	headers := formatCompactHeaders(rows, 8)
	if headers != "" {
		return fmt.Sprintf("%s table (%d%s rows x %d cols; headers: %s)", label, dataRows, suffix, cols, headers)
	}
	return fmt.Sprintf("%s table (%d%s rows x %d cols)", label, dataRows, suffix, cols)
}

func resolveCSVDelimiter(filePath string, sep rune) rune {
	if sep != 0 {
		return sep
	}
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(filePath, `\`, "/")))
	if ext == ".tsv" {
		return '\t'
	}
	return ','
}

func readCSVRowsBounded(filePath string, sep rune, maxBytes int64) (rows [][]string, maxCols int, truncated bool, err error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, 0, false, fmt.Errorf("open csv: %w", err)
	}
	defer f.Close()

	lr := &io.LimitedReader{R: f, N: maxBytes + 1}
	br := bufio.NewReader(lr)

	// Strip optional UTF-8 BOM (EF BB BF).
	if bom, peekErr := br.Peek(3); peekErr == nil && len(bom) == 3 && bom[0] == 0xEF && bom[1] == 0xBB && bom[2] == 0xBF {
		_, _ = br.Discard(3)
	}

	r := csv.NewReader(br)
	r.Comma = sep
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	for {
		rec, readErr := r.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			// If we hit our read cap mid-record, treat the result as cleanly truncated.
			if lr.N <= 0 {
				truncated = true
				break
			}
			return nil, 0, false, fmt.Errorf("parse csv: %w", readErr)
		}
		if lr.N <= 0 {
			truncated = true
			break
		}
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
		rows = append(rows, rec)
	}
	return rows, maxCols, truncated, nil
}
