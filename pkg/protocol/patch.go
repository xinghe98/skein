package protocol

import (
	"fmt"
	"strconv"
	"strings"
)

// DiffLineKind values used by ParsedDiffLine.Kind.
const (
	DiffLineContext   = "context"
	DiffLineAdd       = "add"
	DiffLineDel       = "del"
	DiffLineNoNewline = "no_newline"
)

// ParsedDiffFile represents a single file section parsed from a unified git diff patch.
type ParsedDiffFile struct {
	OldPath   string           `json:"old_path,omitempty"`
	NewPath   string           `json:"new_path,omitempty"`
	Path      string           `json:"path"`
	Status    string           `json:"status"` // "M" | "A" | "D" | "R"
	Headers   []string         `json:"headers,omitempty"`
	Additions int              `json:"additions"`
	Deletions int              `json:"deletions"`
	Hunks     []ParsedDiffHunk `json:"hunks"`
}

// ParsedDiffHunk represents one unified diff hunk (`@@ -old +new @@`) within a ParsedDiffFile.
type ParsedDiffHunk struct {
	Index    int              `json:"index"`
	Header   string           `json:"header"`
	OldStart int              `json:"old_start"`
	OldLines int              `json:"old_lines"`
	NewStart int              `json:"new_start"`
	NewLines int              `json:"new_lines"`
	Lines    []ParsedDiffLine `json:"lines"`
}

// ParsedDiffLine represents a single context, added, deleted, or no-newline marker line in a hunk.
type ParsedDiffLine struct {
	Kind    string `json:"kind"` // "context" | "add" | "del" | "no_newline"
	OldLine int    `json:"old_line,omitempty"`
	NewLine int    `json:"new_line,omitempty"`
	Text    string `json:"text"`
}

// ParseUnifiedPatch parses a unified diff (supporting standard `git diff` multi-file output
// as well as bare `---`/`+++` unified patches) into structured files, hunks, and lines
// using only the Go standard library.
func ParseUnifiedPatch(patch string) []ParsedDiffFile {
	if patch == "" {
		return nil
	}
	normalized := strings.ReplaceAll(patch, "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	if normalized == "" {
		return nil
	}
	rawLines := strings.Split(normalized, "\n")

	var (
		files      []ParsedDiffFile
		cur        *ParsedDiffFile
		curHunk    *ParsedDiffHunk
		headerOld  string
		headerNew  string
		renameFrom string
		renameTo   string
		sawMinus   bool
		oldCur     int
		newCur     int
		oldRem     int
		newRem     int
	)

	flushHunk := func() {
		if cur != nil && curHunk != nil {
			cur.Hunks = append(cur.Hunks, *curHunk)
		}
		curHunk = nil
		oldRem = 0
		newRem = 0
	}

	flushFile := func() {
		flushHunk()
		if cur == nil {
			return
		}
		if cur.Status == "" {
			cur.Status = "M"
		}
		switch cur.Status {
		case "A":
			cur.OldPath = ""
			cur.NewPath = cleanPatchPath(headerNew)
			cur.Path = cur.NewPath
		case "D":
			cur.OldPath = cleanPatchPath(headerOld)
			cur.NewPath = ""
			cur.Path = cur.OldPath
		case "R":
			cur.OldPath = cleanPatchPath(firstNonEmpty(renameFrom, headerOld))
			cur.NewPath = cleanPatchPath(firstNonEmpty(renameTo, headerNew))
			cur.Path = firstNonEmpty(cur.NewPath, cur.OldPath)
		default:
			cur.OldPath = cleanPatchPath(firstNonEmpty(headerOld, headerNew))
			cur.NewPath = cleanPatchPath(firstNonEmpty(headerNew, headerOld))
			cur.Path = firstNonEmpty(cur.NewPath, cur.OldPath)
		}
		files = append(files, *cur)
		cur = nil
		headerOld, headerNew = "", ""
		renameFrom, renameTo = "", ""
		sawMinus = false
	}

	startFile := func() {
		cur = &ParsedDiffFile{
			Hunks: []ParsedDiffHunk{},
		}
		headerOld, headerNew = "", ""
		renameFrom, renameTo = "", ""
		sawMinus = false
	}

	for _, rawLine := range rawLines {
		line := strings.TrimSuffix(rawLine, "\r")

		if curHunk != nil {
			if oldRem > 0 || newRem > 0 {
				if line == "" {
					curHunk.Lines = append(curHunk.Lines, ParsedDiffLine{
						Kind:    DiffLineContext,
						OldLine: oldCur,
						NewLine: newCur,
						Text:    "",
					})
					oldCur++
					newCur++
					if oldRem > 0 {
						oldRem--
					}
					if newRem > 0 {
						newRem--
					}
					continue
				}
				switch line[0] {
				case ' ':
					curHunk.Lines = append(curHunk.Lines, ParsedDiffLine{
						Kind:    DiffLineContext,
						OldLine: oldCur,
						NewLine: newCur,
						Text:    line[1:],
					})
					oldCur++
					newCur++
					if oldRem > 0 {
						oldRem--
					}
					if newRem > 0 {
						newRem--
					}
					continue
				case '+':
					curHunk.Lines = append(curHunk.Lines, ParsedDiffLine{
						Kind:    DiffLineAdd,
						NewLine: newCur,
						Text:    line[1:],
					})
					newCur++
					if newRem > 0 {
						newRem--
					}
					cur.Additions++
					continue
				case '-':
					curHunk.Lines = append(curHunk.Lines, ParsedDiffLine{
						Kind:    DiffLineDel,
						OldLine: oldCur,
						Text:    line[1:],
					})
					oldCur++
					if oldRem > 0 {
						oldRem--
					}
					cur.Deletions++
					continue
				case '\\':
					curHunk.Lines = append(curHunk.Lines, ParsedDiffLine{
						Kind: DiffLineNoNewline,
						Text: line,
					})
					continue
				}
				// Unexpected non-hunk line terminates current hunk and falls through.
				flushHunk()
			} else {
				// Even after oldRem/newRem hit 0, a trailing `\ No newline at end of file`
				// marker belongs to the just-ended hunk.
				if len(line) > 0 && line[0] == '\\' {
					curHunk.Lines = append(curHunk.Lines, ParsedDiffLine{
						Kind: DiffLineNoNewline,
						Text: line,
					})
					continue
				}
				flushHunk()
			}
		}

		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			startFile()
			cur.Headers = append(cur.Headers, line)
			headerOld, headerNew = parsePatchDiffGitHeader(line)
			continue
		}

		if strings.HasPrefix(line, "--- ") {
			if cur == nil || sawMinus || len(cur.Hunks) > 0 {
				flushFile()
				startFile()
			}
			sawMinus = true
			cur.Headers = append(cur.Headers, line)
			p, isNull := parsePatchMarkerPath(line, "--- ")
			if isNull {
				headerOld = ""
				if cur.Status == "" {
					cur.Status = "A"
				}
			} else {
				headerOld = p
			}
			continue
		}

		if cur == nil {
			continue
		}

		if strings.HasPrefix(line, "+++ ") {
			cur.Headers = append(cur.Headers, line)
			p, isNull := parsePatchMarkerPath(line, "+++ ")
			if isNull {
				headerNew = ""
				if cur.Status == "" {
					cur.Status = "D"
				}
			} else {
				headerNew = p
			}
			continue
		}

		if strings.HasPrefix(line, "@@ ") {
			if os, ol, ns, nl, ok := parsePatchHunkHeader(line); ok {
				flushHunk()
				curHunk = &ParsedDiffHunk{
					Index:    len(cur.Hunks),
					Header:   line,
					OldStart: os,
					OldLines: ol,
					NewStart: ns,
					NewLines: nl,
					Lines:    []ParsedDiffLine{},
				}
				oldCur = os
				newCur = ns
				oldRem = ol
				newRem = nl
				continue
			}
		}

		if len(cur.Hunks) == 0 && isFileHeaderLine(line) {
			cur.Headers = append(cur.Headers, line)
			switch {
			case strings.HasPrefix(line, "new file mode "):
				cur.Status = "A"
			case strings.HasPrefix(line, "deleted file mode "):
				cur.Status = "D"
			case strings.HasPrefix(line, "rename from "):
				cur.Status = "R"
				renameFrom = unquotePatchToken(strings.TrimPrefix(line, "rename from "))
			case strings.HasPrefix(line, "rename to "):
				cur.Status = "R"
				renameTo = unquotePatchToken(strings.TrimPrefix(line, "rename to "))
			}
		}
	}

	flushFile()
	return files
}

// FormatSingleHunkPatch builds a standalone unified diff patch containing the file's
// headers and only the hunk at hunkIndex, suitable for direct use with `git apply`,
// `worktree.apply_hunk`, and `worktree.revert_hunk`.
func FormatSingleHunkPatch(file ParsedDiffFile, hunkIndex int) (string, error) {
	if hunkIndex < 0 || hunkIndex >= len(file.Hunks) {
		return "", NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("invalid hunk index %d (file has %d hunks)", hunkIndex, len(file.Hunks)),
			map[string]any{
				"hunk_index": hunkIndex,
				"hunk_count": len(file.Hunks),
			},
		)
	}

	hunk := file.Hunks[hunkIndex]
	var buf strings.Builder

	hasMinus := false
	hasPlus := false
	for _, h := range file.Headers {
		if strings.HasPrefix(h, "--- ") {
			hasMinus = true
		} else if strings.HasPrefix(h, "+++ ") {
			hasPlus = true
		}
		buf.WriteString(h)
		buf.WriteByte('\n')
	}

	if len(file.Headers) == 0 || !hasMinus || !hasPlus {
		oldPath := cleanPatchPath(firstNonEmpty(file.OldPath, file.Path))
		newPath := cleanPatchPath(firstNonEmpty(file.NewPath, file.Path))
		if len(file.Headers) == 0 {
			diffOld := firstNonEmpty(oldPath, newPath)
			diffNew := firstNonEmpty(newPath, oldPath)
			if diffOld != "" && diffNew != "" {
				fmt.Fprintf(&buf, "diff --git a/%s b/%s\n", diffOld, diffNew)
			}
			switch file.Status {
			case "A":
				buf.WriteString("new file mode 100644\n")
			case "D":
				buf.WriteString("deleted file mode 100644\n")
			}
		}
		if !hasMinus {
			if file.Status == "A" {
				buf.WriteString("--- /dev/null\n")
			} else if oldPath != "" {
				fmt.Fprintf(&buf, "--- a/%s\n", oldPath)
			}
		}
		if !hasPlus {
			if file.Status == "D" {
				buf.WriteString("+++ /dev/null\n")
			} else if newPath != "" {
				fmt.Fprintf(&buf, "+++ b/%s\n", newPath)
			}
		}
	}

	header := strings.TrimSpace(hunk.Header)
	if header == "" {
		header = fmt.Sprintf("@@ -%d,%d +%d,%d @@", hunk.OldStart, hunk.OldLines, hunk.NewStart, hunk.NewLines)
	}
	buf.WriteString(header)
	buf.WriteByte('\n')

	for _, line := range hunk.Lines {
		switch line.Kind {
		case DiffLineContext:
			buf.WriteByte(' ')
			buf.WriteString(line.Text)
			buf.WriteByte('\n')
		case DiffLineAdd:
			buf.WriteByte('+')
			buf.WriteString(line.Text)
			buf.WriteByte('\n')
		case DiffLineDel:
			buf.WriteByte('-')
			buf.WriteString(line.Text)
			buf.WriteByte('\n')
		case DiffLineNoNewline:
			switch {
			case strings.HasPrefix(line.Text, `\`):
				buf.WriteString(line.Text)
			case line.Text == "":
				buf.WriteString(`\ No newline at end of file`)
			default:
				buf.WriteString(`\ `)
				buf.WriteString(line.Text)
			}
			buf.WriteByte('\n')
		default:
			return "", NewRPCError(
				CodeInvalidParams,
				ErrInvalidParams,
				fmt.Sprintf("unsupported diff line kind %q", line.Kind),
				map[string]any{"kind": line.Kind},
			)
		}
	}

	return buf.String(), nil
}

func isFileHeaderLine(line string) bool {
	prefixes := []string{
		"index ",
		"old mode ",
		"new mode ",
		"deleted file mode ",
		"new file mode ",
		"copy from ",
		"copy to ",
		"rename from ",
		"rename to ",
		"similarity index ",
		"dissimilarity index ",
		"Binary files ",
		"GIT binary patch",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

func parsePatchDiffGitHeader(line string) (oldPath, newPath string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	// Handle quoted tokens (e.g. `diff --git "a/foo bar.go" "b/foo bar.go"`).
	if strings.HasPrefix(rest, `"`) {
		p1, rem, ok := splitQuotedToken(rest)
		if ok {
			rem = strings.TrimSpace(rem)
			p2 := unquotePatchToken(rem)
			return stripPatchABPrefix(p1, "a/"), stripPatchABPrefix(p2, "b/")
		}
	}
	if strings.HasPrefix(rest, "a/") {
		body := rest[2:]
		if len(body) >= 3 && (len(body)-3)%2 == 0 {
			half := (len(body) - 3) / 2
			if body[half:half+3] == " b/" && body[:half] == body[half+3:] {
				p := body[:half]
				return p, p
			}
		}
	}
	if idx := strings.Index(rest, " b/"); idx > 0 {
		p1 := stripPatchABPrefix(rest[:idx], "a/")
		p2 := stripPatchABPrefix(rest[idx+1:], "b/")
		return p1, p2
	}
	return "", ""
}

func parsePatchMarkerPath(line, marker string) (path string, isDevNull bool) {
	rest := strings.TrimPrefix(line, marker)
	if idx := strings.IndexByte(rest, '\t'); idx >= 0 {
		rest = rest[:idx]
	}
	rest = strings.TrimSpace(rest)
	if rest == "/dev/null" {
		return "", true
	}
	unquoted := unquotePatchToken(rest)
	if unquoted == "/dev/null" {
		return "", true
	}
	if marker == "--- " {
		return stripPatchABPrefix(unquoted, "a/"), false
	}
	return stripPatchABPrefix(unquoted, "b/"), false
}

func parsePatchHunkHeader(line string) (oldStart, oldLines, newStart, newLines int, ok bool) {
	rest, found := strings.CutPrefix(line, "@@ ")
	if !found {
		return 0, 0, 0, 0, false
	}
	header, _, found := strings.Cut(rest, " @@")
	if !found {
		return 0, 0, 0, 0, false
	}
	parts := strings.Fields(header)
	if len(parts) < 2 {
		return 0, 0, 0, 0, false
	}
	os, ol, ok1 := parsePatchRange(parts[0], '-')
	ns, nl, ok2 := parsePatchRange(parts[1], '+')
	if !ok1 || !ok2 {
		return 0, 0, 0, 0, false
	}
	return os, ol, ns, nl, true
}

func parsePatchRange(token string, prefix byte) (start, count int, ok bool) {
	if len(token) < 2 || token[0] != prefix {
		return 0, 0, false
	}
	body := token[1:]
	if before, after, hasComma := strings.Cut(body, ","); hasComma {
		s, err1 := strconv.Atoi(before)
		c, err2 := strconv.Atoi(after)
		if err1 != nil || err2 != nil || s < 0 || c < 0 {
			return 0, 0, false
		}
		return s, c, true
	}
	s, err := strconv.Atoi(body)
	if err != nil || s < 0 {
		return 0, 0, false
	}
	return s, 1, true
}

func splitQuotedToken(s string) (token, rest string, ok bool) {
	if !strings.HasPrefix(s, `"`) {
		return "", "", false
	}
	escaped := false
	for i := 1; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			raw := s[:i+1]
			unquoted := unquotePatchToken(raw)
			return unquoted, s[i+1:], true
		}
	}
	return "", "", false
}

func unquotePatchToken(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		if u, err := strconv.Unquote(trimmed); err == nil {
			return u
		}
	}
	return trimmed
}

func stripPatchABPrefix(p, prefix string) string {
	return strings.TrimPrefix(p, prefix)
}

func cleanPatchPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return strings.ReplaceAll(p, `\`, "/")
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
