package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultDOCXMaxChars = 16000

type docxParsed struct {
	ParagraphCount int
	TableCount     int
	MaxTableCols   int
	Headings       []string
	Markdown       string
}

// PreviewDOCX parses a .docx document using pure Go stdlib (archive/zip + encoding/xml),
// extracting paragraphs, heading styles, line/tab breaks, and tables into a clean
// Markdown TextPreview bounded by maxChars runes.
func PreviewDOCX(filePath string, maxChars int) (protocol.WorkspaceTablePreview, error) {
	if maxChars <= 0 {
		maxChars = defaultDOCXMaxChars
	}
	parsed, err := parseDOCXFile(filePath)
	if err != nil {
		return protocol.WorkspaceTablePreview{}, err
	}
	text, truncated := truncateRunes(parsed.Markdown, maxChars)
	return protocol.WorkspaceTablePreview{
		Path:        filePath,
		Format:      "docx",
		TotalRows:   parsed.ParagraphCount,
		TotalCols:   parsed.MaxTableCols,
		TextPreview: text,
		Truncated:   truncated,
	}, nil
}

// SummarizeDOCX produces a compact LLM-friendly summary of a .docx document
// (paragraph/table counts, top headings, and short opening excerpt).
func SummarizeDOCX(filePath string) string {
	parsed, err := parseDOCXFile(filePath)
	if err != nil {
		return ""
	}
	var parts []string
	parts = append(parts, fmt.Sprintf("DOCX document (%d paragraphs, %d tables)", parsed.ParagraphCount, parsed.TableCount))
	if len(parsed.Headings) > 0 {
		limit := min(6, len(parsed.Headings))
		parts = append(parts, "headings: "+strings.Join(parsed.Headings[:limit], " / "))
	}
	excerpt := strings.TrimSpace(strings.ReplaceAll(parsed.Markdown, "\n", " "))
	if excerpt != "" {
		trimmed, cut := truncateRunes(excerpt, 160)
		if cut {
			trimmed += "..."
		}
		parts = append(parts, "excerpt: "+trimmed)
	}
	return strings.Join(parts, "; ")
}

func parseDOCXFile(filePath string) (docxParsed, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return docxParsed{}, fmt.Errorf("open docx zip: %w", err)
	}
	defer zr.Close()

	entries := indexZipEntries(zr.File)
	docXML, err := readZipEntryBounded(entries, "word/document.xml", maxXLSXZipEntryBytes)
	if err != nil {
		return docxParsed{}, fmt.Errorf("read word/document.xml: %w", err)
	}
	return parseDOCXDocumentXML(docXML)
}

func parseDOCXDocumentXML(raw []byte) (docxParsed, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))

	var (
		res       docxParsed
		blocks    []string
		tableRows [][]string
		curRow    []string
		cellParas []string

		tableDepth int
		inRow      bool
		inCell     bool
		inPara     bool
		inText     bool

		paraStyle string
		paraBuf   strings.Builder
	)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return docxParsed{}, fmt.Errorf("decode word/document.xml: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				tableDepth++
				if tableDepth == 1 {
					tableRows = nil
				}
			case "tr":
				if tableDepth == 1 {
					inRow = true
					curRow = nil
				}
			case "tc":
				if tableDepth == 1 && inRow {
					inCell = true
					cellParas = nil
				}
			case "p":
				inPara = true
				paraStyle = ""
				paraBuf.Reset()
			case "pStyle":
				if inPara {
					for _, attr := range t.Attr {
						if attr.Name.Local == "val" {
							paraStyle = attr.Value
						}
					}
				}
			case "t":
				if inPara {
					inText = true
				}
			case "tab":
				if inPara {
					paraBuf.WriteByte('\t')
				}
			case "br", "cr":
				if inPara {
					paraBuf.WriteByte('\n')
				}
			}
		case xml.CharData:
			if inPara && inText {
				paraBuf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if inPara {
					text := strings.TrimSpace(paraBuf.String())
					if inCell {
						if text != "" {
							cellParas = append(cellParas, text)
						}
					} else if text != "" {
						res.ParagraphCount++
						if lvl := docxHeadingLevel(paraStyle); lvl > 0 {
							res.Headings = append(res.Headings, text)
							blocks = append(blocks, strings.Repeat("#", lvl)+" "+text)
						} else {
							blocks = append(blocks, text)
						}
					}
					inPara = false
				}
			case "tc":
				if tableDepth == 1 && inCell {
					curRow = append(curRow, strings.Join(cellParas, " "))
					inCell = false
				}
			case "tr":
				if tableDepth == 1 && inRow {
					if len(curRow) > 0 {
						if len(curRow) > res.MaxTableCols {
							res.MaxTableCols = len(curRow)
						}
						tableRows = append(tableRows, curRow)
					}
					inRow = false
				}
			case "tbl":
				if tableDepth == 1 && len(tableRows) > 0 {
					res.TableCount++
					blocks = append(blocks, formatDOCXTableMarkdown(tableRows))
					tableRows = nil
				}
				if tableDepth > 0 {
					tableDepth--
				}
			}
		}
	}

	res.Markdown = strings.Join(blocks, "\n\n")
	return res, nil
}

func docxHeadingLevel(style string) int {
	s := strings.ToLower(strings.TrimSpace(style))
	if s == "" {
		return 0
	}
	if s == "title" {
		return 1
	}
	// Handle Heading1..Heading6, "Heading 1".."Heading 6", or numeric Chinese Word style IDs "1".."6".
	if strings.HasPrefix(s, "heading") {
		numStr := strings.TrimSpace(strings.TrimPrefix(s, "heading"))
		if n, err := strconv.Atoi(numStr); err == nil && n >= 1 && n <= 6 {
			return n
		}
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '6' {
		return int(s[0] - '0')
	}
	return 0
}

func formatDOCXTableMarkdown(rows [][]string) string {
	maxCols := 0
	for _, r := range rows {
		if len(r) > maxCols {
			maxCols = len(r)
		}
	}
	if maxCols == 0 {
		return ""
	}
	var b strings.Builder
	writeRow := func(cells []string) {
		b.WriteByte('|')
		for c := 0; c < maxCols; c++ {
			val := ""
			if c < len(cells) {
				val = cells[c]
			}
			val = strings.ReplaceAll(val, "\n", " ")
			val = strings.ReplaceAll(val, "|", `\|`)
			b.WriteByte(' ')
			b.WriteString(strings.TrimSpace(val))
			b.WriteString(" |")
		}
	}
	writeRow(rows[0])
	b.WriteString("\n|")
	for c := 0; c < maxCols; c++ {
		b.WriteString(" --- |")
	}
	for _, r := range rows[1:] {
		b.WriteByte('\n')
		writeRow(r)
	}
	return b.String()
}

func truncateRunes(s string, maxRunes int) (string, bool) {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s, false
	}
	count := 0
	for idx := range s {
		if count == maxRunes {
			return s[:idx], true
		}
		count++
	}
	return s, false
}
