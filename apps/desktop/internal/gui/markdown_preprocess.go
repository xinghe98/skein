package gui

import (
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/syntax"
)

const (
	preprocessDetailsBlankSentinel = "<!--skein-details-blank-->"
	preprocessInlineLookaheadCap   = 4096
	preprocessDollarLookaheadCap   = 512
	preprocessBracketMathScanCap   = 64 * 1024
)

// preprocessMarkdownForDisplay prepares raw Markdown for native MyGo rendering
// without altering the underlying message text used for Copy Markdown / Save .md.
func preprocessMarkdownForDisplay(raw string) string {
	if raw == "" || !strings.ContainsAny(raw, "`~<\\$*>") {
		return raw
	}

	var out strings.Builder
	out.Grow(len(raw) + 48)

	var paraBuf strings.Builder
	flushPara := func() {
		if paraBuf.Len() == 0 {
			return
		}
		out.WriteString(preprocessMarkdownParagraph(paraBuf.String()))
		paraBuf.Reset()
	}

	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0
	fenceIndentCols := 0
	listIndentCols := 0

	inDollarMath := false
	dollarMathQuoteDepth := 0
	inBracketMath := false
	bracketMathQuoteDepth := 0

	canStartIndentedCode := true
	inIndentedCode := false
	prevQuoteDepth := 0

	for pos := 0; pos < len(raw); {
		lineStart := pos
		nl := strings.IndexByte(raw[pos:], '\n')
		var line, lineEnd string
		if nl < 0 {
			line = raw[pos:]
			pos = len(raw)
		} else {
			endIdx := pos + nl
			if endIdx > lineStart && raw[endIdx-1] == '\r' {
				line = raw[lineStart : endIdx-1]
				lineEnd = "\r\n"
			} else {
				line = raw[lineStart:endIdx]
				lineEnd = "\n"
			}
			pos = endIdx + 1
		}

		qDepth, quotePrefix, unquoted := splitMarkdownQuotePrefix(line)

		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
			fenceIndentCols = 0
		}
		if inDollarMath && dollarMathQuoteDepth > 0 && qDepth < dollarMathQuoteDepth {
			inDollarMath = false
			dollarMathQuoteDepth = 0
		}
		if inBracketMath && bracketMathQuoteDepth > 0 && qDepth < bracketMathQuoteDepth {
			inBracketMath = false
			bracketMathQuoteDepth = 0
		}

		if inFence {
			if isPreprocessClosingFenceLine(line, fenceQuoteDepth, fenceChar, fenceLen, fenceIndentCols) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				fenceIndentCols = 0
				canStartIndentedCode = true
				out.WriteString(line)
				out.WriteString(lineEnd)
				continue
			}
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}

		if inDollarMath {
			out.WriteString(line)
			out.WriteString(lineEnd)
			trimmedMath := strings.TrimSpace(unquoted)
			if strings.HasSuffix(trimmedMath, "$$") {
				inDollarMath = false
				dollarMathQuoteDepth = 0
				canStartIndentedCode = true
			}
			continue
		}

		if inBracketMath {
			out.WriteString(line)
			out.WriteString(lineEnd)
			trimmedMath := strings.TrimRight(unquoted, " \t")
			if strings.HasSuffix(trimmedMath, `\]`) {
				inBracketMath = false
				bracketMathQuoteDepth = 0
				canStartIndentedCode = true
			}
			continue
		}

		if qDepth != prevQuoteDepth {
			flushPara()
			inIndentedCode = false
			canStartIndentedCode = true
			listIndentCols = 0
			prevQuoteDepth = qDepth
		}

		trimmedUnquoted := strings.TrimSpace(unquoted)
		if trimmedUnquoted == "" {
			flushPara()
			canStartIndentedCode = true
			inIndentedCode = false
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}

		// Preserve 4-space / tab indented code blocks verbatim (both top-level and blockquote-nested)
		// when NOT inside a list item whose content indent reaches 4+ columns.
		uIndentCols := markdownLeadingIndentCols(unquoted)
		if listIndentCols > 0 && uIndentCols < listIndentCols {
			listIndentCols = 0
		}
		if listIndentCols == 0 && (canStartIndentedCode || inIndentedCode) && uIndentCols >= 4 {
			flushPara()
			inIndentedCode = true
			canStartIndentedCode = false
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}
		inIndentedCode = false

		// Check opening code fence (0..3 spaces at top-level/quote-level, or <= listIndentCols+3 inside lists).
		if fqd, fc, fl, finfo, prefix, fIndent, ok := parsePreprocessFenceLineWithList(line, listIndentCols); ok {
			flushPara()
			inFence = true
			fenceChar = fc
			fenceLen = fl
			fenceQuoteDepth = fqd
			fenceIndentCols = fIndent
			canStartIndentedCode = false
			inIndentedCode = false
			out.WriteString(rewriteOpeningCodeFenceLine(line, prefix, fc, fl, finfo))
			out.WriteString(lineEnd)
			continue
		}

		// Balanced multi-block <details>...</details> outside code fences:
		// replace internal blank lines with an HTML comment sentinel so MyGo's
		// CommonMark Type-6 HTML block keeps the entire <details> card together.
		if isDetailsOpenBlockLine(unquoted) && !containsClosingDetailsTag(unquoted) {
			if nextRawPos, detailsRewritten, ok := rewriteBalancedMultiBlockDetails(raw, lineStart, qDepth); ok {
				flushPara()
				canStartIndentedCode = true
				out.WriteString(detailsRewritten)
				pos = nextRawPos
				continue
			}
		}

		// Normalize GFM Alerts with same-line body text (`> [!NOTE] Same-line text`
		// and list-indented `- > [!NOTE] Same-line text`) into 2 lines so MyGo's
		// alertOf recognizes them.
		if paraBuf.Len() == 0 {
			if rewrittenAlert, ok := rewriteSameLineGFMAlert(line, lineEnd); ok {
				flushPara()
				canStartIndentedCode = false
				out.WriteString(rewrittenAlert)
				out.WriteString(lineEnd)
				continue
			}
		}

		// Display math blocks (`$$...$$` and valid closed `\[...\]`) & false-positive
		// line-start `\[` guard (`\[INFO] Server started` -> `&#91;INFO] Server started`).
		if uIndentCols <= 3 {
			trimmedLeft := strings.TrimLeft(unquoted, " \t")
			if strings.HasPrefix(trimmedLeft, "$$") {
				flushPara()
				out.WriteString(line)
				out.WriteString(lineEnd)
				restMath := trimmedLeft[2:]
				if closeIdx := strings.Index(restMath, "$$"); closeIdx >= 0 {
					canStartIndentedCode = true
				} else if hasClosingDollarMathLine(raw[pos:], qDepth) {
					inDollarMath = true
					dollarMathQuoteDepth = qDepth
					canStartIndentedCode = false
				}
				continue
			}
		}
		if escapedLine, startsBracketMath, handled := guardLineStartBracketMath(line, quotePrefix, unquoted, raw[pos:], qDepth); handled {
			if startsBracketMath {
				flushPara()
				inBracketMath = true
				bracketMathQuoteDepth = qDepth
				canStartIndentedCode = false
				out.WriteString(line)
				out.WriteString(lineEnd)
				continue
			}
			line = escapedLine
			_, quotePrefix, unquoted = splitMarkdownQuotePrefix(line)
			trimmedUnquoted = strings.TrimSpace(unquoted)
		}

		// Normalize Windows/UNC/relative-backslash destinations on link reference
		// definitions (`[id]: C:\...` or `> [id]: apps\desktop\a.go`) when not
		// interrupting a paragraph.
		if paraBuf.Len() == 0 {
			if rewrittenRef, isRef := rewriteWindowsLinkRefDefLine(unquoted); isRef {
				flushPara()
				canStartIndentedCode = true
				out.WriteString(quotePrefix)
				out.WriteString(rewrittenRef)
				out.WriteString(lineEnd)
				continue
			}
		}

		// Setext heading underline immediately following a paragraph (`===` or `---`).
		if paraBuf.Len() > 0 && isPreprocessSetextUnderline(unquoted) {
			flushPara()
			canStartIndentedCode = true
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}

		// Thematic break (`---`, `***`, `___`).
		if isPreprocessThematicBreak(unquoted) {
			flushPara()
			canStartIndentedCode = true
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}

		// ATX headings (`#` .. `######`).
		if isPreprocessHeadingBoundary(unquoted) {
			flushPara()
			canStartIndentedCode = true
			out.WriteString(preprocessMarkdownParagraph(line))
			out.WriteString(lineEnd)
			continue
		}

		// Block-level HTML openers/closers (`<!--`, `<details`, `</details>`, `<table`, `<div`, etc.).
		if isPreprocessHTMLBlockLine(unquoted) {
			flushPara()
			canStartIndentedCode = true
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}

		// GFM pipe table rows: flush per row so unmatched `~~`, `<B>`, or `$` never bleeds across rows.
		if isPreprocessTableLine(unquoted) {
			flushPara()
			canStartIndentedCode = true
			out.WriteString(preprocessMarkdownParagraph(line))
			out.WriteString(lineEnd)
			continue
		}

		// List item boundaries (`- `, `* `, `+ `, `1. `, `1) `): flush previous item's paragraph first.
		if li, isList := preprocessListItemIndent(unquoted); isList {
			flushPara()
			listIndentCols = li
			// Re-check list-indented GFM alert on the new list item (`- > [!NOTE] Same-line text`).
			if rewrittenAlert, ok := rewriteSameLineGFMAlert(line, lineEnd); ok {
				canStartIndentedCode = false
				out.WriteString(rewrittenAlert)
				out.WriteString(lineEnd)
				continue
			}
		}

		canStartIndentedCode = false
		paraBuf.WriteString(line)
		paraBuf.WriteString(lineEnd)
	}
	flushPara()
	return out.String()
}

func splitMarkdownQuotePrefix(line string) (depth int, prefix string, rest string) {
	pos := 0
	var expandedTab bool
	var prefixBuilder strings.Builder
	for {
		i := pos
		for i < len(line) && i-pos < 3 && line[i] == ' ' {
			i++
		}
		if i < len(line) && line[i] == '>' {
			depth++
			if expandedTab {
				prefixBuilder.WriteString(line[pos : i+1])
			}
			pos = i + 1
			if pos < len(line) && line[pos] == ' ' {
				if expandedTab {
					prefixBuilder.WriteByte(' ')
				}
				pos++
			} else if pos < len(line) && line[pos] == '\t' {
				if !expandedTab {
					expandedTab = true
					prefixBuilder.WriteString(line[:pos])
				}
				prefixBuilder.WriteByte(' ')
				// Remaining 3 columns of tab belong to rest, or next quote level if followed by >
				restAfterTab := "   " + line[pos+1:]
				subDepth, subPrefix, subRest := splitMarkdownQuotePrefix(restAfterTab)
				depth += subDepth
				prefixBuilder.WriteString(subPrefix)
				return depth, prefixBuilder.String(), subRest
			}
			continue
		}
		break
	}
	if expandedTab {
		return depth, prefixBuilder.String(), line[pos:]
	}
	return depth, line[:pos], line[pos:]
}

func stripMarkdownQuotePrefixes(line string) (depth int, rest string) {
	d, _, r := splitMarkdownQuotePrefix(line)
	return d, r
}

func markdownLeadingIndentCols(line string) int {
	cols := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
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

func isPreprocessHeadingBoundary(unquoted string) bool {
	i := 0
	for i < len(unquoted) && i < 3 && unquoted[i] == ' ' {
		i++
	}
	if i < len(unquoted) && (unquoted[i] == ' ' || unquoted[i] == '\t') {
		return false
	}
	j := i
	for j < len(unquoted) && unquoted[j] == '#' {
		j++
	}
	n := j - i
	if n < 1 || n > 6 {
		return false
	}
	return j == len(unquoted) || unquoted[j] == ' ' || unquoted[j] == '\t'
}

func isPreprocessSetextUnderline(unquoted string) bool {
	i := 0
	for i < len(unquoted) && i < 3 && unquoted[i] == ' ' {
		i++
	}
	if i >= len(unquoted) || (unquoted[i] != '=' && unquoted[i] != '-') {
		return false
	}
	marker := unquoted[i]
	count := 0
	for i < len(unquoted) && unquoted[i] == marker {
		count++
		i++
	}
	if count == 0 {
		return false
	}
	for i < len(unquoted) {
		if unquoted[i] != ' ' && unquoted[i] != '\t' {
			return false
		}
		i++
	}
	return true
}

func isPreprocessThematicBreak(unquoted string) bool {
	i := 0
	for i < len(unquoted) && i < 3 && unquoted[i] == ' ' {
		i++
	}
	if i >= len(unquoted) {
		return false
	}
	marker := unquoted[i]
	if marker != '-' && marker != '*' && marker != '_' {
		return false
	}
	count := 0
	for ; i < len(unquoted); i++ {
		c := unquoted[i]
		if c == ' ' || c == '\t' {
			continue
		}
		if c != marker {
			return false
		}
		count++
	}
	return count >= 3
}

func isPreprocessHTMLBlockLine(unquoted string) bool {
	if markdownLeadingIndentCols(unquoted) > 3 {
		return false
	}
	s := strings.TrimLeft(unquoted, " ")
	if !strings.HasPrefix(s, "<") || len(s) < 2 {
		return false
	}
	if strings.HasPrefix(s, "<!--") || strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?") {
		return true
	}
	j := 1
	if s[j] == '/' {
		j++
	}
	nameStart := j
	for j < len(s) && (isASCIIAlpha(s[j]) || (j > nameStart && isASCIIDigit(s[j]))) {
		j++
	}
	if j == nameStart {
		return false
	}
	if j < len(s) {
		next := s[j]
		if next != '>' && next != '/' && next != ' ' && next != '\t' {
			return false
		}
	}
	switch strings.ToLower(s[nameStart:j]) {
	case "details", "summary", "table", "thead", "tbody", "tfoot", "tr", "td", "th",
		"div", "p", "pre", "script", "style", "blockquote", "ul", "ol", "li", "dl", "dt", "dd",
		"hr", "h1", "h2", "h3", "h4", "h5", "h6", "figure", "figcaption", "section", "article",
		"header", "footer", "nav", "aside", "main", "form", "fieldset", "iframe", "svg":
		return true
	default:
		return false
	}
}

func isPreprocessTableLine(unquoted string) bool {
	if !strings.ContainsRune(unquoted, '|') {
		return false
	}
	if markdownLeadingIndentCols(unquoted) > 3 {
		return false
	}
	var bt preprocessBacktickScanner
	for i := 0; i < len(unquoted); {
		if unquoted[i] == '\\' && i+1 < len(unquoted) {
			i += 2
			continue
		}
		if unquoted[i] == '`' {
			ticks := 0
			for i+ticks < len(unquoted) && unquoted[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := bt.findClosing(unquoted, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if unquoted[i] == '|' {
			return true
		}
		i++
	}
	return false
}

func preprocessListItemIndent(unquoted string) (int, bool) {
	i := 0
	cols := 0
	for i < len(unquoted) {
		if unquoted[i] == ' ' {
			cols++
			i++
		} else if unquoted[i] == '\t' {
			cols += 4 - (cols % 4)
			i++
		} else {
			break
		}
	}
	if i >= len(unquoted) {
		return 0, false
	}
	ch := unquoted[i]
	if ch == '-' || ch == '*' || ch == '+' {
		if isPreprocessThematicBreak(unquoted) {
			return 0, false
		}
		if i+1 < len(unquoted) && (unquoted[i+1] == ' ' || unquoted[i+1] == '\t') {
			return cols + 2, true
		}
		return 0, false
	}
	digits := 0
	for i < len(unquoted) && digits <= 9 && unquoted[i] >= '0' && unquoted[i] <= '9' {
		digits++
		i++
	}
	if digits > 0 && digits <= 9 && i < len(unquoted) && (unquoted[i] == '.' || unquoted[i] == ')') {
		if i+1 < len(unquoted) && (unquoted[i+1] == ' ' || unquoted[i+1] == '\t') {
			return cols + digits + 2, true
		}
	}
	return 0, false
}

func parsePreprocessFenceLine(line string) (quoteDepth int, fenceChar byte, fenceLen int, info string, prefix string, ok bool) {
	qd, fc, fl, inf, pref, _, ok := parsePreprocessFenceLineWithList(line, 0)
	return qd, fc, fl, inf, pref, ok
}

func parsePreprocessFenceLineWithList(line string, listIndentCols int) (quoteDepth int, fenceChar byte, fenceLen int, info string, prefix string, indentCols int, ok bool) {
	pos := 0
	for {
		i := pos
		for i < len(line) && i-pos < 3 && line[i] == ' ' {
			i++
		}
		if i < len(line) && line[i] == '>' {
			quoteDepth++
			pos = i + 1
			if pos < len(line) && line[pos] == ' ' {
				pos++
			}
			continue
		}
		break
	}
	indentStart := pos
	cols := 0
	for pos < len(line) && (line[pos] == ' ' || line[pos] == '\t') {
		if line[pos] == '\t' {
			cols += 4 - (cols % 4)
		} else {
			cols++
		}
		pos++
	}
	maxIndent := 3 + listIndentCols
	if cols > maxIndent && !(quoteDepth > 0 && pos-indentStart <= 3) {
		return 0, 0, 0, "", "", 0, false
	}
	if pos >= len(line) {
		return 0, 0, 0, "", "", 0, false
	}
	ch := line[pos]
	if ch != '`' && ch != '~' {
		return 0, 0, 0, "", "", 0, false
	}
	j := pos
	for j < len(line) && line[j] == ch {
		j++
	}
	n := j - pos
	if n < 3 {
		return 0, 0, 0, "", "", 0, false
	}
	tail := line[j:]
	if ch == '`' && strings.ContainsRune(tail, '`') {
		return 0, 0, 0, "", "", 0, false
	}
	return quoteDepth, ch, n, tail, line[:pos], cols, true
}

func isPreprocessClosingFenceLine(line string, wantQuoteDepth int, wantChar byte, minLen int, openIndentCols int) bool {
	qd, _, unquoted := splitMarkdownQuotePrefix(line)
	if qd != wantQuoteDepth {
		return false
	}
	cols := markdownLeadingIndentCols(unquoted)
	if cols > max(3, openIndentCols) {
		return false
	}
	trimmed := strings.TrimLeft(unquoted, " \t")
	if len(trimmed) < minLen || trimmed[0] != wantChar {
		return false
	}
	j := 0
	for j < len(trimmed) && trimmed[j] == wantChar {
		j++
	}
	if j < minLen {
		return false
	}
	return strings.TrimSpace(trimmed[j:]) == ""
}

func isDetailsOpenBlockLine(unquoted string) bool {
	if markdownLeadingIndentCols(unquoted) > 3 {
		return false
	}
	s := strings.TrimLeft(unquoted, " ")
	if len(s) < len("<details") || !strings.EqualFold(s[:len("<details")], "<details") {
		return false
	}
	if len(s) == len("<details") {
		return true
	}
	next := s[len("<details")]
	return next == '>' || next == ' ' || next == '\t'
}

func containsClosingDetailsTag(s string) bool {
	const needle = "</details>"
	if len(s) < len(needle) {
		return false
	}
	for i := 0; i+len(needle) <= len(s); i++ {
		if s[i] == '<' && strings.EqualFold(s[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

func rewriteBalancedMultiBlockDetails(raw string, startPos int, outerQuoteDepth int) (nextPos int, rewritten string, ok bool) {
	depth := 0
	inInnerFence := false
	var innerFenceChar byte
	innerFenceLen := 0
	innerFenceIndent := 0
	hasBlank := false

	type spanLine struct {
		line        string
		lineEnd     string
		quotePrefix string
		isBlank     bool
	}
	var lines []spanLine

	pos := startPos
	for pos < len(raw) {
		ls := pos
		nl := strings.IndexByte(raw[pos:], '\n')
		var ln, le string
		if nl < 0 {
			ln = raw[pos:]
			pos = len(raw)
		} else {
			endIdx := pos + nl
			if endIdx > ls && raw[endIdx-1] == '\r' {
				ln = raw[ls : endIdx-1]
				le = "\r\n"
			} else {
				ln = raw[ls:endIdx]
				le = "\n"
			}
			pos = endIdx + 1
		}

		qd, qp, uq := splitMarkdownQuotePrefix(ln)
		if qd < outerQuoteDepth {
			return 0, "", false
		}
		if outerQuoteDepth > 0 && qd > outerQuoteDepth {
			// Nested blockquote line inside <details>: obtain unquoted body relative to outerQuoteDepth.
			uq = stripNBlockquotePrefixes(ln, outerQuoteDepth)
			_, qp, _ = splitNMarkdownQuotePrefix(ln, outerQuoteDepth)
		}

		isBlank := strings.TrimSpace(uq) == ""
		if isBlank && depth > 0 {
			hasBlank = true
		}
		lines = append(lines, spanLine{line: ln, lineEnd: le, quotePrefix: qp, isBlank: isBlank})

		if inInnerFence {
			if isPreprocessClosingFenceLine(uq, 0, innerFenceChar, innerFenceLen, innerFenceIndent) {
				inInnerFence = false
				innerFenceChar = 0
				innerFenceLen = 0
				innerFenceIndent = 0
			}
			continue
		}
		if _, fc, fl, _, _, fInd, fOK := parsePreprocessFenceLineWithList(uq, 16); fOK {
			inInnerFence = true
			innerFenceChar = fc
			innerFenceLen = fl
			innerFenceIndent = fInd
			continue
		}

		if strings.ContainsRune(uq, '<') {
			prevDepth := depth
			depth = updateDetailsDepth(depth, uq)
			if prevDepth == 0 && depth == 0 {
				return 0, "", false
			}
			if depth == 0 {
				// Balanced closing </details> reached!
				needsTrailingBlank := false
				if pos < len(raw) {
					nextNL := strings.IndexByte(raw[pos:], '\n')
					var nextLn string
					if nextNL < 0 {
						nextLn = raw[pos:]
					} else {
						nextLn = strings.TrimSuffix(raw[pos:pos+nextNL], "\r")
					}
					nextQD, _, nextUQ := splitMarkdownQuotePrefix(nextLn)
					if nextQD == outerQuoteDepth && strings.TrimSpace(nextUQ) != "" {
						needsTrailingBlank = true
					}
				}
				if !hasBlank && !needsTrailingBlank {
					return 0, "", false
				}
				var sb strings.Builder
				sb.Grow((pos - startPos) + 64)
				for _, sl := range lines {
					if sl.isBlank {
						sb.WriteString(sl.quotePrefix)
						sb.WriteString(preprocessDetailsBlankSentinel)
						sb.WriteString(sl.lineEnd)
					} else {
						sb.WriteString(sl.line)
						sb.WriteString(sl.lineEnd)
					}
				}
				if needsTrailingBlank {
					last := lines[len(lines)-1]
					le := last.lineEnd
					if le == "" {
						le = "\n"
					}
					sb.WriteString(strings.TrimRight(last.quotePrefix, " \t"))
					sb.WriteString(le)
				}
				return pos, sb.String(), true
			}
		}
	}
	return 0, "", false
}

func splitNMarkdownQuotePrefix(line string, targetDepth int) (depth int, prefix string, rest string) {
	pos := 0
	for depth < targetDepth {
		i := pos
		for i < len(line) && i-pos < 3 && line[i] == ' ' {
			i++
		}
		if i < len(line) && line[i] == '>' {
			depth++
			pos = i + 1
			if pos < len(line) && line[pos] == ' ' {
				pos++
			}
			continue
		}
		break
	}
	return depth, line[:pos], line[pos:]
}

func matchGFMAlertMarkerAtStart(s string) (marker string, body string, ok bool) {
	trimmed := strings.TrimLeft(s, " \t")
	if len(trimmed) < 6 || trimmed[0] != '[' || trimmed[1] != '!' {
		return "", "", false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx < 5 || closeIdx > 12 {
		return "", "", false
	}
	name := trimmed[2:closeIdx]
	switch {
	case strings.EqualFold(name, "NOTE"),
		strings.EqualFold(name, "TIP"),
		strings.EqualFold(name, "IMPORTANT"),
		strings.EqualFold(name, "WARNING"),
		strings.EqualFold(name, "CAUTION"):
	default:
		return "", "", false
	}
	after := trimmed[closeIdx+1:]
	if after == "" {
		return "", "", false
	}
	// Require space or tab separating `[!NOTE]` from same-line alert text.
	if after[0] != ' ' && after[0] != '\t' {
		return "", "", false
	}
	body = strings.TrimSpace(after)
	if body == "" {
		return "", "", false
	}
	return trimmed[:closeIdx+1], body, true
}

func ensureQuotePrefixSpace(qp string) string {
	if qp == "" || strings.HasSuffix(qp, " ") || strings.HasSuffix(qp, "\t") {
		return qp
	}
	return qp + " "
}

func rewriteSameLineGFMAlert(line, lineEnd string) (string, bool) {
	if lineEnd == "" {
		lineEnd = "\n"
	}
	qDepth, quotePrefix, unquoted := splitMarkdownQuotePrefix(line)
	if qDepth > 0 {
		if marker, body, ok := matchGFMAlertMarkerAtStart(unquoted); ok {
			qp := ensureQuotePrefixSpace(quotePrefix)
			return qp + marker + lineEnd + qp + body, true
		}
	}

	// Also support list-indented GFM alerts (`- > [!NOTE] Same-line text`, `1. > [!WARNING] Text`).
	i := 0
	cols := 0
	for i < len(unquoted) {
		if unquoted[i] == ' ' {
			cols++
			i++
		} else if unquoted[i] == '\t' {
			cols += 4 - (cols % 4)
			i++
		} else {
			break
		}
	}
	if i >= len(unquoted) {
		return "", false
	}
	markerStart := i
	ch := unquoted[i]
	isList := false
	if ch == '-' || ch == '*' || ch == '+' {
		if !isPreprocessThematicBreak(unquoted) && i+1 < len(unquoted) && (unquoted[i+1] == ' ' || unquoted[i+1] == '\t') {
			i++
			isList = true
		}
	} else if ch >= '0' && ch <= '9' {
		digits := 0
		for i < len(unquoted) && digits <= 9 && unquoted[i] >= '0' && unquoted[i] <= '9' {
			digits++
			i++
		}
		if digits > 0 && digits <= 9 && i < len(unquoted) && (unquoted[i] == '.' || unquoted[i] == ')') &&
			i+1 < len(unquoted) && (unquoted[i+1] == ' ' || unquoted[i+1] == '\t') {
			i++
			isList = true
		}
	}
	if !isList {
		return "", false
	}
	_ = markerStart
	for i < len(unquoted) && (unquoted[i] == ' ' || unquoted[i] == '\t') {
		if unquoted[i] == '\t' {
			cols += 4 - (cols % 4)
		} else {
			cols++
		}
		i++
	}
	// Compute exact column offset of the content after the list marker.
	listContentCols := markdownLeadingIndentCols(unquoted[:i])
	if listContentCols == 0 {
		// Count printable ASCII marker width (`- `, `1. `).
		listContentCols = 0
		for k := 0; k < i; k++ {
			if unquoted[k] == '\t' {
				listContentCols += 4 - (listContentCols % 4)
			} else {
				listContentCols++
			}
		}
	}
	afterList := unquoted[i:]
	subQD, subQP, subUQ := splitMarkdownQuotePrefix(afterList)
	if subQD == 0 {
		return "", false
	}
	alertMarker, alertBody, ok := matchGFMAlertMarkerAtStart(subUQ)
	if !ok {
		return "", false
	}
	qpFirst := ensureQuotePrefixSpace(subQP)
	contPrefix := ensureQuotePrefixSpace(quotePrefix) + strings.Repeat(" ", listContentCols) + qpFirst
	firstPrefix := quotePrefix + unquoted[:i] + qpFirst
	return firstPrefix + alertMarker + lineEnd + contPrefix + alertBody, true
}

func hasClosingDollarMathLine(rest string, wantQuoteDepth int) bool {
	limit := min(len(rest), preprocessBracketMathScanCap)
	inFence := false
	var fc byte
	fl := 0
	fIndent := 0
	for pos := 0; pos < limit; {
		nl := strings.IndexByte(rest[pos:], '\n')
		var ln string
		if nl < 0 {
			ln = rest[pos:]
			pos = len(rest)
		} else {
			ln = strings.TrimSuffix(rest[pos:pos+nl], "\r")
			pos += nl + 1
		}
		qd, _, uq := splitMarkdownQuotePrefix(ln)
		if qd < wantQuoteDepth {
			return false
		}
		if inFence {
			if isPreprocessClosingFenceLine(ln, qd, fc, fl, fIndent) {
				inFence = false
			}
			continue
		}
		if _, c, l, _, _, ind, ok := parsePreprocessFenceLineWithList(ln, 0); ok {
			inFence = true
			fc, fl, fIndent = c, l, ind
			continue
		}
		if qd == wantQuoteDepth {
			trimmed := strings.TrimSpace(uq)
			if strings.HasSuffix(trimmed, "$$") {
				return true
			}
		}
	}
	return false
}

func hasClosingBracketMathLine(rest string, wantQuoteDepth int) bool {
	limit := min(len(rest), preprocessBracketMathScanCap)
	inFence := false
	var fc byte
	fl := 0
	fIndent := 0
	for pos := 0; pos < limit; {
		nl := strings.IndexByte(rest[pos:], '\n')
		var ln string
		if nl < 0 {
			ln = rest[pos:]
			pos = len(rest)
		} else {
			ln = strings.TrimSuffix(rest[pos:pos+nl], "\r")
			pos += nl + 1
		}
		qd, _, uq := splitMarkdownQuotePrefix(ln)
		if qd < wantQuoteDepth {
			return false
		}
		if inFence {
			if isPreprocessClosingFenceLine(ln, qd, fc, fl, fIndent) {
				inFence = false
			}
			continue
		}
		if _, _, _, _, _, _, ok := parsePreprocessFenceLineWithList(ln, 0); ok {
			return false
		}
		if qd == wantQuoteDepth {
			trimmed := strings.TrimRight(uq, " \t")
			if strings.HasSuffix(trimmed, `\]`) {
				return true
			}
			if strings.HasPrefix(strings.TrimLeft(uq, " \t"), `\[`) {
				return false
			}
		}
	}
	return false
}

func hasUnmatchedCloseBracketOnLine(afterBracketOpen string) bool {
	depth := 0
	for i := 0; i < len(afterBracketOpen); i++ {
		if afterBracketOpen[i] == '\\' && i+1 < len(afterBracketOpen) {
			i++
			continue
		}
		switch afterBracketOpen[i] {
		case '[':
			depth++
		case ']':
			if depth == 0 {
				return true
			}
			depth--
		}
	}
	return false
}

func guardLineStartBracketMath(line, quotePrefix, unquoted, restRaw string, qDepth int) (rewritten string, startsBracketMath bool, handled bool) {
	// Check at start of unquoted (0..3 leading spaces) or immediately after a list marker (`- \[INFO]`).
	checkOffset := -1
	if markdownLeadingIndentCols(unquoted) <= 3 {
		trimmed := strings.TrimLeft(unquoted, " ")
		if strings.HasPrefix(trimmed, `\[`) {
			checkOffset = len(unquoted) - len(trimmed)
		}
	}
	if checkOffset < 0 {
		if _, isList := preprocessListItemIndent(unquoted); isList {
			// Find first non-space after list marker.
			i := 0
			for i < len(unquoted) && (unquoted[i] == ' ' || unquoted[i] == '\t') {
				i++
			}
			if i < len(unquoted) && (unquoted[i] == '-' || unquoted[i] == '*' || unquoted[i] == '+') {
				i++
			} else {
				for i < len(unquoted) && unquoted[i] >= '0' && unquoted[i] <= '9' {
					i++
				}
				if i < len(unquoted) && (unquoted[i] == '.' || unquoted[i] == ')') {
					i++
				}
			}
			for i < len(unquoted) && (unquoted[i] == ' ' || unquoted[i] == '\t') {
				i++
			}
			if strings.HasPrefix(unquoted[i:], `\[`) {
				checkOffset = i
			}
		}
	}
	if checkOffset < 0 {
		return line, false, false
	}

	afterOpen := unquoted[checkOffset+2:]
	if strings.Contains(afterOpen, `\]`) {
		// Closed on the same line (display or inline `\[...\]`).
		return line, false, false
	}
	if !hasUnmatchedCloseBracketOnLine(afterOpen) && hasClosingBracketMathLine(restRaw, qDepth) {
		return line, true, true
	}
	// False-positive line-start `\[` (e.g. `\[INFO] Server started` or unclosed `\[`):
	// replace `\[` with `&#91;` so MyGo renders literal `[` without opening an unclosed MathBlock.
	newUnquoted := unquoted[:checkOffset] + "&#91;" + afterOpen
	return quotePrefix + newUnquoted, false, true
}

func mapFenceLanguageAlias(lang string) (canonical string, mapped bool) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "pwsh", "powershell", "ps1", "psm1", "psd1",
		"zsh", "fish", "console", "terminal", "shell-session", "sh-session",
		"bat", "cmd", "batch", "dosbatch":
		return "bash", true
	case "cjs", "mjs", "javascriptreact":
		return "js", true
	case "mts", "cts", "typescriptreact":
		return "ts", true
	case "jsonc", "json5", "jsonl", "ndjson":
		return "json", true
	case "gradle", "groovy":
		return "java", true
	case "conf", "cfg", "ini", "dotenv", "env":
		return "toml", true
	case "gnumake", "just", "justfile":
		return "makefile", true
	case "containerfile":
		return "dockerfile", true
	case "py3", "cython":
		return "python", true
	default:
		return "", false
	}
}

func isWindowsDriveCodeFenceToken(tok string) bool {
	return len(tok) >= 3 && isASCIIAlpha(tok[0]) && tok[1] == ':' && (tok[2] == '\\' || tok[2] == '/')
}

func inferFenceLangFromFilePath(filePath string) string {
	slash := strings.ReplaceAll(strings.TrimSpace(filePath), "\\", "/")
	if slash == "" {
		return ""
	}
	base := path.Base(slash)
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(base)), ".")
	if ext != "" {
		switch ext {
		case "txt", "log", "text", "csv", "tsv":
			return ""
		case "go":
			return "go"
		case "json":
			return "json"
		case "js":
			return "js"
		case "ts":
			return "ts"
		case "py":
			return "python"
		case "rs":
			return "rust"
		case "sh", "bash":
			return "bash"
		case "yml", "yaml":
			return "yaml"
		case "toml":
			return "toml"
		case "md", "mdx", "markdown":
			return "markdown"
		}
		if mapped, ok := mapFenceLanguageAlias(ext); ok {
			return mapped
		}
		if syntax.LanguageNamed(ext) != nil {
			return ext
		}
	}
	if l := syntax.LanguageFor(base); l != nil {
		return strings.ToLower(l.Name)
	}
	return ""
}

func escapeFenceTitleAttr(val string) string {
	val = strings.ReplaceAll(val, `\`, `\\`)
	val = strings.ReplaceAll(val, `"`, `\"`)
	return val
}

func rewriteOpeningCodeFenceLine(origLine, prefix string, fenceChar byte, fenceLen int, rawTail string) string {
	trimmed := strings.TrimSpace(rawTail)
	if trimmed == "" || strings.EqualFold(trimmed, "carousel") {
		return origLine
	}
	leadWS := rawTail[:len(rawTail)-len(strings.TrimLeft(rawTail, " \t"))]
	afterLead := rawTail[len(leadWS):]
	tokEnd := strings.IndexAny(afterLead, " \t")
	var firstTok, rest string
	if tokEnd < 0 {
		firstTok = afterLead
		rest = ""
	} else {
		firstTok = afterLead[:tokEnd]
		rest = afterLead[tokEnd:]
	}
	if firstTok == "" {
		return origLine
	}

	hasExplicitTitle := extractFenceMetaAttr(rest, "title", "filename", "file") != ""
	fenceStr := strings.Repeat(string(fenceChar), fenceLen)

	// 1. Windows drive path directly on fence (e.g. ```C:\Users\alice\config.json or ```D:/notes/out.txt)
	if isWindowsDriveCodeFenceToken(firstTok) {
		lang := inferFenceLangFromFilePath(firstTok)
		langTok := lang
		if langTok == "" {
			langTok = "text"
		}
		if hasExplicitTitle {
			return prefix + fenceStr + leadWS + langTok + rest
		}
		return prefix + fenceStr + leadWS + langTok + ` title="` + escapeFenceTitleAttr(firstTok) + `"` + rest
	}

	// 2. lang:path (e.g. ```go:internal/router.go or ```pwsh:scripts/check.ps1 or ```zsh:scripts/run.zsh)
	if pathPart, ok := splitFenceLangPath(firstTok); ok {
		colon := strings.IndexByte(firstTok, ':')
		langPart := firstTok[:colon]
		effectiveLang := langPart
		if mapped, mOK := mapFenceLanguageAlias(langPart); mOK {
			effectiveLang = mapped
		} else if syntax.LanguageNamed(effectiveLang) == nil {
			if inferred := inferFenceLangFromFilePath(pathPart); inferred != "" {
				effectiveLang = inferred
			}
		}
		if hasExplicitTitle {
			return prefix + fenceStr + leadWS + effectiveLang + rest
		}
		return prefix + fenceStr + leadWS + effectiveLang + ` title="` + escapeFenceTitleAttr(pathPart) + `"` + rest
	}

	// 3. Expanded fence language aliases (pwsh/powershell/ps1/zsh/fish/console/terminal -> bash,
	// cjs/mjs -> js, mts/cts -> ts, jsonc/json5 -> json, gradle/groovy -> java, bat/cmd -> bash, conf/cfg/ini -> toml)
	if mapped, ok := mapFenceLanguageAlias(firstTok); ok {
		if hasExplicitTitle {
			return prefix + fenceStr + leadWS + mapped + rest
		}
		return prefix + fenceStr + leadWS + mapped + ` title="` + escapeFenceTitleAttr(firstTok) + `"` + rest
	}

	return origLine
}

func rewriteWindowsLinkRefDefLine(line string) (string, bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != '[' {
		return "", false
	}
	closeBracket := -1
	hasNonSpaceLabel := false
	for j := i + 1; j < len(line); j++ {
		if line[j] == '\\' && j+1 < len(line) {
			hasNonSpaceLabel = true
			j++
			continue
		}
		if line[j] == '[' {
			return "", false
		}
		if line[j] == ']' {
			closeBracket = j
			break
		}
		if line[j] != ' ' && line[j] != '\t' {
			hasNonSpaceLabel = true
		}
	}
	if !hasNonSpaceLabel || closeBracket <= i+1 || closeBracket+1 >= len(line) || line[closeBracket+1] != ':' {
		return "", false
	}
	// Do not touch footnote definitions `[^label]: ...`.
	if line[i+1] == '^' {
		return "", false
	}
	pos := closeBracket + 2
	for pos < len(line) && (line[pos] == ' ' || line[pos] == '\t') {
		pos++
	}
	if pos >= len(line) {
		return "", false
	}
	destStart := pos
	if line[pos] == '<' {
		gt := strings.IndexByte(line[pos+1:], '>')
		if gt < 0 {
			return "", false
		}
		innerStart := pos + 1
		innerEnd := pos + 1 + gt
		if !isValidLinkRefTitleTail(line[innerEnd+1:]) {
			return "", false
		}
		inner := line[innerStart:innerEnd]
		if !shouldNormalizeBackslashLinkDest(inner) {
			return line, true
		}
		return line[:innerStart] + strings.ReplaceAll(inner, `\`, "/") + line[innerEnd:], true
	}
	destEnd := pos
	for destEnd < len(line) && line[destEnd] != ' ' && line[destEnd] != '\t' {
		destEnd++
	}
	dest := line[destStart:destEnd]
	if !looksLikeCommonMarkRefDestination(dest) || !isValidLinkRefTitleTail(line[destEnd:]) {
		return "", false
	}
	if !shouldNormalizeBackslashLinkDest(dest) {
		return line, true
	}
	return line[:destStart] + strings.ReplaceAll(dest, `\`, "/") + line[destEnd:], true
}

func looksLikeCommonMarkRefDestination(dest string) bool {
	if dest == "" {
		return false
	}
	return strings.ContainsAny(dest, ":/\\.#")
}

func isValidLinkRefTitleTail(tail string) bool {
	t := strings.TrimSpace(tail)
	if t == "" {
		return true
	}
	if len(t) < 2 {
		return false
	}
	open := t[0]
	var wantClose byte
	switch open {
	case '"':
		wantClose = '"'
	case '\'':
		wantClose = '\''
	case '(':
		wantClose = ')'
	default:
		return false
	}
	if t[len(t)-1] != wantClose {
		return false
	}
	for i := 1; i < len(t)-1; i++ {
		if t[i] == '\\' && i+1 < len(t)-1 {
			i++
			continue
		}
		if open == '(' && (t[i] == '(' || t[i] == ')') {
			return false
		}
		if open != '(' && t[i] == wantClose {
			return false
		}
	}
	return true
}

func isWindowsOrUNCBackslashDest(dest string) bool {
	if len(dest) >= 3 && isASCIIAlpha(dest[0]) && dest[1] == ':' && dest[2] == '\\' {
		return true
	}
	if len(dest) >= 5 && dest[0] == '\\' && dest[1] == '\\' && dest[2] != '\\' && dest[2] != '/' && dest[2] != ' ' && dest[2] != '\t' {
		return strings.IndexAny(dest[2:], `\/`) > 0
	}
	return false
}

func isRelativeFileBackslashDest(dest string) bool {
	if dest == "" || !strings.ContainsRune(dest, '\\') {
		return false
	}
	if hasNonFileURIScheme(dest) {
		return false
	}
	// Reject CommonMark punctuation escapes like `\(foo\)`, `\*`, `\[`, `\ `, `\"`.
	for i := 0; i < len(dest); i++ {
		if dest[i] != '\\' {
			continue
		}
		if i+1 >= len(dest) {
			return false
		}
		next := dest[i+1]
		if !isASCIIAlpha(next) && !isASCIIDigit(next) && next != '_' && next != '.' && next != '-' && next != '\\' {
			return false
		}
	}
	if strings.HasPrefix(dest, `.\`) || strings.HasPrefix(dest, `..\`) {
		return true
	}
	// Require path-like structure `dir\file...` starting with a clean path char.
	first := dest[0]
	if !isASCIIAlpha(first) && !isASCIIDigit(first) && first != '_' && first != '.' {
		return false
	}
	slash := strings.ReplaceAll(dest, `\`, "/")
	pathPart, _, _ := strings.Cut(slash, "#")
	if stripped, _, _, _, ok := stripColonLineSuffix(pathPart); ok {
		pathPart = stripped
	}
	if !strings.ContainsRune(pathPart, '/') || strings.HasSuffix(pathPart, "/") {
		return false
	}
	base := path.Base(pathPart)
	return hasRecognizedExtOrKnownFilename(base) || strings.ContainsRune(base, '.')
}

func shouldNormalizeBackslashLinkDest(dest string) bool {
	return isWindowsOrUNCBackslashDest(dest) || isRelativeFileBackslashDest(dest)
}

func isPreprocessASCIIIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// preprocessBacktickScanner bounds unmatched backtick lookaheads to strictly O(N)
// across a paragraph: once a forward scan for a run of `ticks` backticks reaches
// the end of `s` without finding a match, no later position in `s` can match `ticks` either.
type preprocessBacktickScanner struct {
	failedMask uint64
	failedBig  map[int]bool
}

func (bs *preprocessBacktickScanner) findClosing(s string, from, ticks int) int {
	if ticks <= 0 || from >= len(s) {
		return -1
	}
	if ticks <= 64 {
		bit := uint64(1) << uint(ticks-1)
		if bs.failedMask&bit != 0 {
			return -1
		}
		idx := findPreprocessClosingBackticks(s, from, ticks)
		if idx < 0 {
			bs.failedMask |= bit
		}
		return idx
	}
	if bs.failedBig != nil && bs.failedBig[ticks] {
		return -1
	}
	idx := findPreprocessClosingBackticks(s, from, ticks)
	if idx < 0 {
		if bs.failedBig == nil {
			bs.failedBig = make(map[int]bool, 2)
		}
		bs.failedBig[ticks] = true
	}
	return idx
}

func findPreprocessClosingBackticks(s string, from, ticks int) int {
	for i := from; i < len(s); {
		rel := strings.IndexByte(s[i:], '`')
		if rel < 0 {
			return -1
		}
		i += rel
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == ticks {
			return i
		}
		i = j
	}
	return -1
}

// preprocessMarkdownParagraph applies inline MyGo display workarounds to one
// paragraph outside inline backtick code spans and backslash escapes:
//   - Normalizes Windows drive / UNC / relative file backslashes to '/' inside
//     [...](...) and ![...](...) destinations so CommonMark never unescapes \. or \_.
//   - Escapes path glob `**` tokens (`src/**`, `**/*.go`) adjacent to CJK or paths
//     so MyGo's CJK emphasis rule does not pair `src/**` with `**核心**`.
//   - Escapes false-positive `$` tokens (`$FOO`, `$HOME/$USER`, `${VAR}`, `$50 + $100`)
//     while preserving valid `$x_i$`, `$\alpha + \beta$`, and `$$...$$` math.
//   - Escapes lone single '~' inside ~~...~~ strikethrough spans so MyGo's
//     emphasis matcher does not pair closing '~~' with an inner '~'.
//   - Escapes generic type parameters (`Vec<S>`, `Vec<u>`, `Node<sub>`, `Diff<del>`)
//     and unmatched HTML comparison tags (`a<b and c>d`).
func preprocessMarkdownParagraph(para string) string {
	if para == "" || !strings.ContainsAny(para, "~<\\$*") {
		return para
	}

	// Step 1: normalize Windows/UNC/relative destinations inside [...](...) / ![...](...)
	// outside inline code spans.
	if strings.ContainsRune(para, '\\') && strings.Contains(para, "](") {
		para = normalizeWindowsLinkDestsInParagraph(para)
	}

	// Step 2: escape glob `**` tokens (`src/**`, `**/*.go`) outside inline code spans.
	if strings.Contains(para, "**") && strings.ContainsAny(para, `/\`) {
		para = escapeGlobDoubleStarsInParagraph(para)
	}

	// Step 3: escape false-positive `$` variables & currency pairs outside inline code spans.
	if strings.ContainsRune(para, '$') {
		para = escapeFalsePositiveDollarMath(para)
	}

	// Step 4: escape lone '~' inside ~~...~~ strikethrough spans outside code spans.
	if strings.Contains(para, "~~") {
		para = escapeInnerSingleTildesInStrike(para)
	}

	// Step 5: escape generic type parameters & unmatched formatting HTML tags outside code spans.
	if strings.ContainsRune(para, '<') {
		para = escapeUppercaseGenericTags(para)
	}

	return para
}

func normalizeWindowsLinkDestsInParagraph(s string) string {
	var b strings.Builder
	changed := false
	lastFlush := 0
	var bt preprocessBacktickScanner

	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := bt.findClosing(s, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if s[i] == ']' && i+1 < len(s) && s[i+1] == '(' {
			pos := i + 2
			for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
				pos++
			}
			if pos < len(s) && s[pos] == '<' {
				gt := -1
				for j := pos + 1; j < len(s); j++ {
					if s[j] == '\n' || s[j] == '\r' {
						break
					}
					if s[j] == '>' {
						gt = j
						break
					}
				}
				if gt > pos+1 {
					inner := s[pos+1 : gt]
					if shouldNormalizeBackslashLinkDest(inner) {
						if !changed {
							b.Grow(len(s))
						}
						b.WriteString(s[lastFlush : pos+1])
						b.WriteString(strings.ReplaceAll(inner, `\`, "/"))
						lastFlush = gt
						changed = true
					}
					i = gt + 1
					continue
				}
			} else if pos < len(s) {
				destStart := pos
				parenDepth := 0
				destEnd := pos
				for destEnd < len(s) {
					ch := s[destEnd]
					if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
						break
					}
					if ch == '\\' && destEnd+1 < len(s) && (s[destEnd+1] == '(' || s[destEnd+1] == ')') {
						destEnd += 2
						continue
					}
					if ch == '(' {
						parenDepth++
						destEnd++
						continue
					}
					if ch == ')' {
						if parenDepth == 0 {
							break
						}
						parenDepth--
						destEnd++
						continue
					}
					destEnd++
				}
				if destEnd > destStart {
					dest := s[destStart:destEnd]
					if shouldNormalizeBackslashLinkDest(dest) {
						if !changed {
							b.Grow(len(s))
						}
						b.WriteString(s[lastFlush:destStart])
						b.WriteString(strings.ReplaceAll(dest, `\`, "/"))
						lastFlush = destEnd
						changed = true
					}
					i = destEnd
					continue
				}
			}
		}
		i++
	}
	if !changed {
		return s
	}
	b.WriteString(s[lastFlush:])
	return b.String()
}

func isGlobBoundaryRuneAfterStars(r rune) bool {
	if r == '/' || r == '\\' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
		return true
	}
	switch r {
	case ',', '.', ';', ':', ')', ']', '}', '!', '?', '"', '\'',
		'，', '。', '、', '；', '：', '）', '】', '》', '”', '’', '！', '？':
		return true
	}
	return r >= 0x2E80
}

func escapeGlobDoubleStarsInParagraph(s string) string {
	var b strings.Builder
	changed := false
	lastFlush := 0
	var bt preprocessBacktickScanner

	emitEscaped := func(from, to int, repl string) {
		if !changed {
			b.Grow(len(s) + 16)
		}
		b.WriteString(s[lastFlush:from])
		b.WriteString(repl)
		lastFlush = to
		changed = true
	}

	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := bt.findClosing(s, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if s[i] == '*' {
			run := 0
			for i+run < len(s) && s[i+run] == '*' {
				run++
			}
			if run == 2 {
				prevSlash := i > 0 && (s[i-1] == '/' || s[i-1] == '\\')
				nextSlash := i+2 < len(s) && (s[i+2] == '/' || s[i+2] == '\\')

				isGlob := false
				if prevSlash {
					if i+2 >= len(s) {
						isGlob = true
					} else {
						afterRune, _ := utf8.DecodeRuneInString(s[i+2:])
						if isGlobBoundaryRuneAfterStars(afterRune) {
							isGlob = true
						}
					}
				} else if nextSlash {
					// Leading `**/...` glob (e.g. `**/*.go`): verify no closing `**` inside the same path token.
					k := i + 3
					hasCloseInPath := false
					for k < len(s) {
						r, w := utf8.DecodeRuneInString(s[k:])
						if r == ' ' || r == '\t' || r == '\n' || r == '\r' ||
							r == '，' || r == '。' || r == '、' || r == '；' || r == '：' || r >= 0x2E80 {
							break
						}
						if s[k] == '*' && k+1 < len(s) && s[k+1] == '*' {
							// `**/**` is still a glob; `**/foo**` is bold `/foo`.
							if k > 0 && (s[k-1] == '/' || s[k-1] == '\\') {
								k += 2
								continue
							}
							hasCloseInPath = true
							break
						}
						k += w
					}
					if !hasCloseInPath {
						isGlob = true
					}
				}

				if isGlob {
					emitEscaped(i, i+2, `\*\*`)
					i += 2
					// If immediately followed by `/*.ext` (e.g. `**/*.go`), also escape the single `*`
					// so `/*.go` cannot pair with `*italic*` later in the paragraph.
					if i+2 < len(s) && (s[i] == '/' || s[i] == '\\') && s[i+1] == '*' && s[i+2] == '.' {
						emitEscaped(i+1, i+2, `\*`)
						i += 2
					}
					continue
				}
			}
			i += run
			continue
		}
		i++
	}
	if !changed {
		return s
	}
	b.WriteString(s[lastFlush:])
	return b.String()
}

func isInvalidInlineMathCloserPrevByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '/', '(', '[', '{', '"', '\'', '=', ':', ',', '-':
		return true
	default:
		return false
	}
}

func isInvalidInlineMathCloserNextByte(c byte) bool {
	return isASCIIDigit(c) || isASCIIAlpha(c) || c == '_' || c == '{'
}

func looksLikeShellOrProseFalseMath(inner string, startsWithDigit bool) bool {
	if inner == "" {
		return true
	}
	if strings.Contains(inner, "://") {
		return true
	}
	// `${VAR}` parameter expansion without trailing math operators (`${VAR}` alone or `${VAR}/path`).
	if strings.HasPrefix(inner, "{") {
		if closeBrace := strings.IndexByte(inner, '}'); closeBrace > 1 {
			ident := inner[1:closeBrace]
			allVar := true
			for k := 0; k < len(ident); k++ {
				c := ident[k]
				if !isASCIIAlpha(c) && !isASCIIDigit(c) && c != '_' && c != ':' && c != '-' {
					allVar = false
					break
				}
			}
			afterBrace := inner[closeBrace+1:]
			if allVar && (afterBrace == "" || strings.HasPrefix(afterBrace, "/") || strings.HasPrefix(afterBrace, " ")) {
				return true
			}
		}
	}
	if startsWithDigit {
		// Valid digit-led math like `$1+z$`, `$4$`, `$2^n$`, `$10^{-3}$`, `$0 \le x$` has either
		// pure digits or math operators (`+`, `-`, `*`, `/`, `^`, `_`, `=`, `<`, `>`, `\`).
		// Currency prose like `$50 for item` has space followed by plain multi-letter word without `\`.
		i := 0
		for i < len(inner) && (isASCIIDigit(inner[i]) || inner[i] == '.' || inner[i] == ',') {
			i++
		}
		rest := strings.TrimSpace(inner[i:])
		if rest != "" && !strings.ContainsAny(rest, `+-*/^_=<>()\`) {
			// e.g. `$50 USD and `
			return true
		}
		return false
	}
	// Check `$UPPER_VAR` followed by whitespace + prose words or multi-segment file path (`/usr/bin`),
	// with zero LaTeX commands (`\alpha`) or math operators (`=`, `+`, `^`, `_`).
	if isASCIIUpperOrUnderscore(inner[0]) {
		idEnd := 1
		for idEnd < len(inner) && (isASCIIUpperOrUnderscore(inner[idEnd]) || isASCIIDigit(inner[idEnd])) {
			idEnd++
		}
		if idEnd >= 2 && idEnd < len(inner) {
			next := inner[idEnd]
			if next == '/' {
				// `$HOME/bin` vs `$A/B$`: if path segment after `/` has 2+ lowercase letters, it's a file path!
				seg := inner[idEnd+1:]
				lc := 0
				for k := 0; k < len(seg) && (isASCIIAlpha(seg[k]) || isASCIIDigit(seg[k]) || seg[k] == '_' || seg[k] == '.'); k++ {
					if seg[k] >= 'a' && seg[k] <= 'z' {
						lc++
					}
				}
				if lc >= 2 {
					return true
				}
			}
			if (next == ' ' || next == '\t' || next == ':' || next == '.') && !strings.ContainsAny(inner[idEnd:], `\^_=+<>`) {
				return true
			}
		}
	}
	return false
}

func isASCIIUpperOrUnderscore(b byte) bool {
	return (b >= 'A' && b <= 'Z') || b == '_'
}

func escapeFalsePositiveDollarMath(s string) string {
	var b strings.Builder
	changed := false
	lastFlush := 0
	var bt preprocessBacktickScanner

	escapeAt := func(pos int) {
		if !changed {
			b.Grow(len(s) + 16)
		}
		b.WriteString(s[lastFlush:pos])
		b.WriteString(`\$`)
		lastFlush = pos + 1
		changed = true
	}

	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := bt.findClosing(s, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if s[i] == '$' {
			// Preserve `$$...$$` display/inline math spans untouched.
			if i+1 < len(s) && s[i+1] == '$' {
				if closeDD := strings.Index(s[i+2:], "$$"); closeDD >= 0 {
					i = i + 2 + closeDD + 2
					continue
				}
				// Unclosed `$$`: skip all consecutive `$`.
				for i < len(s) && s[i] == '$' {
					i++
				}
				continue
			}
			// `$ ` followed by whitespace or EOF is already literal money in MyGo.
			if i+1 >= len(s) || s[i+1] == ' ' || s[i+1] == '\t' || s[i+1] == '\n' || s[i+1] == '\r' {
				i++
				continue
			}

			startsWithDigit := isASCIIDigit(s[i+1])
			limit := min(len(s), i+1+preprocessDollarLookaheadCap)

			// Find the VERY NEXT unescaped `$` outside code spans (TeX `$math$` cannot nest unescaped `$`).
			closePos := -1
			hitDoubleDollar := false
			for j := i + 1; j < limit; {
				if s[j] == '\\' && j+1 < len(s) {
					j += 2
					continue
				}
				if s[j] == '\n' && j+1 < len(s) && s[j+1] == '\n' {
					break
				}
				if s[j] == '$' {
					if j+1 < len(s) && s[j+1] == '$' {
						hitDoubleDollar = true
					} else {
						closePos = j
					}
					break
				}
				j++
			}

			if hitDoubleDollar || closePos < 0 {
				// Unclosed single `$` (e.g. standalone `$FOO`, `${VAR}`, `$100`):
				// escape so streaming `SetStreaming(true)` never heals the paragraph tail as italic math!
				escapeAt(i)
				i++
				continue
			}

			// Validate whether `closePos` is a genuine closing `$` vs the start of another `$VAR` / `$100`.
			validCloser := !isInvalidInlineMathCloserPrevByte(s[closePos-1])
			if validCloser && closePos+1 < len(s) && isInvalidInlineMathCloserNextByte(s[closePos+1]) {
				validCloser = false
			}
			if validCloser && looksLikeShellOrProseFalseMath(s[i+1:closePos], startsWithDigit) {
				validCloser = false
			}

			if !validCloser {
				escapeAt(i)
				i++
				continue
			}

			// Valid `$math$` span `[i .. closePos]`: keep intact and jump past closing `$`!
			i = closePos + 1
			continue
		}
		i++
	}
	if !changed {
		return s
	}
	b.WriteString(s[lastFlush:])
	return b.String()
}

func isTildeSpaceOrEdge(s string, idx int) bool {
	if idx < 0 || idx >= len(s) {
		return true
	}
	c := s[idx]
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func escapeInnerSingleTildesInStrike(s string) string {
	var b strings.Builder
	changed := false
	lastFlush := 0
	var bt preprocessBacktickScanner

	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := bt.findClosing(s, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if s[i] == '~' {
			run := 0
			for i+run < len(s) && s[i+run] == '~' {
				run++
			}
			if run == 2 && !isTildeSpaceOrEdge(s, i+2) {
				// Find matching closing ~~ within bounded lookahead outside code spans.
				closePos := -1
				limit := min(len(s), i+2+preprocessInlineLookaheadCap)
				for j := i + 2; j < limit; {
					if s[j] == '\\' && j+1 < len(s) {
						j += 2
						continue
					}
					if s[j] == '`' {
						ticks := 0
						for j+ticks < len(s) && s[j+ticks] == '`' {
							ticks++
						}
						if endTick := bt.findClosing(s, j+ticks, ticks); endTick >= 0 {
							j = endTick + ticks
							continue
						}
						j += ticks
						continue
					}
					if s[j] == '~' {
						cRun := 0
						for j+cRun < len(s) && s[j+cRun] == '~' {
							cRun++
						}
						if cRun == 2 && !isTildeSpaceOrEdge(s, j-1) {
							closePos = j
							break
						}
						j += cRun
						continue
					}
					j++
				}
				if closePos > i+2 {
					// Escape every lone single '~' inside [i+2, closePos) outside code spans.
					for k := i + 2; k < closePos; {
						if s[k] == '\\' && k+1 < closePos {
							k += 2
							continue
						}
						if s[k] == '`' {
							ticks := 0
							for k+ticks < closePos && s[k+ticks] == '`' {
								ticks++
							}
							if endTick := bt.findClosing(s, k+ticks, ticks); endTick >= 0 && endTick+ticks <= closePos {
								k = endTick + ticks
								continue
							}
							k += ticks
							continue
						}
						if s[k] == '~' {
							kRun := 0
							for k+kRun < closePos && s[k+kRun] == '~' {
								kRun++
							}
							if kRun == 1 {
								if !changed {
									b.Grow(len(s) + 8)
								}
								b.WriteString(s[lastFlush:k])
								b.WriteString(`\~`)
								lastFlush = k + 1
								changed = true
							}
							k += kRun
							continue
						}
						k++
					}
					i = closePos + 2
					continue
				}
			}
			i += run
			continue
		}
		i++
	}
	if !changed {
		return s
	}
	b.WriteString(s[lastFlush:])
	return b.String()
}

func isPairedInlineFormattingTagName(lowerName string) bool {
	switch lowerName {
	case "b", "strong", "i", "em", "u", "ins", "s", "del", "strike",
		"code", "kbd", "samp", "mark", "sub", "sup", "small", "a":
		return true
	default:
		return false
	}
}

func parseCandidateInlineOpenHTMLTag(s string, pos int) (rawName, lowerName string, hasAttrs, selfClosing bool, closeAngle int, ok bool) {
	if pos+2 >= len(s) || s[pos] != '<' || !isASCIIAlpha(s[pos+1]) {
		return "", "", false, false, -1, false
	}
	nameEnd := pos + 1
	for nameEnd < len(s) && nameEnd-(pos+1) < 12 && isASCIIAlpha(s[nameEnd]) {
		nameEnd++
	}
	if nameEnd >= len(s) {
		return "", "", false, false, -1, false
	}
	// Reject `<https://...>` or `<mailto:...>` autolinks immediately (`:` follows scheme letters).
	next := s[nameEnd]
	if next != '>' && next != '/' && next != ' ' && next != '\t' && next != '\n' && next != '\r' {
		return "", "", false, false, -1, false
	}
	rawName = s[pos+1 : nameEnd]
	lowerName = strings.ToLower(rawName)
	if !isPairedInlineFormattingTagName(lowerName) {
		return "", "", false, false, -1, false
	}
	if next == '>' {
		return rawName, lowerName, false, false, nameEnd, true
	}
	// Scan up to closing `>` within a single tag bound (<= 256 bytes, no nested `<`).
	limit := min(len(s), nameEnd+256)
	inQuote := byte(0)
	for j := nameEnd; j < limit; j++ {
		ch := s[j]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			continue
		}
		if ch == '<' {
			return "", "", false, false, -1, false
		}
		if ch == '>' {
			sc := j > nameEnd && s[j-1] == '/'
			ha := strings.TrimSpace(s[nameEnd:j]) != "" && !(sc && strings.TrimSpace(s[nameEnd:j-1]) == "")
			return rawName, lowerName, ha, sc, j, true
		}
	}
	return "", "", false, false, -1, false
}

func hasMatchingCloseTagInParagraph(s string, afterPos int, lowerTagName string, bt *preprocessBacktickScanner) bool {
	tagLen := len(lowerTagName)
	limit := min(len(s), afterPos+preprocessInlineLookaheadCap)
	for j := afterPos; j < limit; {
		if s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		if s[j] == '`' {
			ticks := 0
			for j+ticks < len(s) && s[j+ticks] == '`' {
				ticks++
			}
			var endTick int
			if bt != nil {
				endTick = bt.findClosing(s, j+ticks, ticks)
			} else {
				endTick = findPreprocessClosingBackticks(s, j+ticks, ticks)
			}
			if endTick >= 0 {
				j = endTick + ticks
				continue
			}
			j += ticks
			continue
		}
		if s[j] == '<' && j+2+tagLen < len(s) && s[j+1] == '/' && strings.EqualFold(s[j+2:j+2+tagLen], lowerTagName) {
			k := j + 2 + tagLen
			for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
				k++
			}
			if k < len(s) && s[k] == '>' {
				return true
			}
		}
		j++
	}
	return false
}

func isPostGenericTypeDelimiter(s string, afterAngle int) bool {
	if afterAngle >= len(s) {
		return true
	}
	switch s[afterAngle] {
	case ' ', '\t', '\n', '\r', ',', ')', '>', ']', '}', ';', ':', '.', '(':
		return true
	default:
		return false
	}
}

func escapeUppercaseGenericTags(s string) string {
	var b strings.Builder
	changed := false
	lastFlush := 0
	var bt preprocessBacktickScanner

	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := bt.findClosing(s, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if s[i] == '<' {
			if rawName, lowerName, hasAttrs, selfClosing, closeAngle, ok := parseCandidateInlineOpenHTMLTag(s, i); ok && !selfClosing {
				adjacentToIdent := i > 0 && isPreprocessASCIIIdentByte(s[i-1])
				isAllUpperSingle := len(rawName) == 1 && rawName[0] >= 'A' && rawName[0] <= 'Z'
				shouldEscape := false
				if !hasAttrs && adjacentToIdent && (isAllUpperSingle || isPostGenericTypeDelimiter(s, closeAngle+1)) {
					// `Vec<S>`, `Option<B>`, `Vec<u>,`, `Option<s>)`, `Node<sub> `, `Diff<del>.`
					// while keeping `H<sub>2</sub>O` and `x<sup>2</sup>` intact!
					shouldEscape = true
				} else if !hasMatchingCloseTagInParagraph(s, closeAngle+1, lowerName, &bt) {
					// Unmatched `<S>`, `Vec<u>`, `a<b and c>d`, `x<a && y>z`.
					shouldEscape = true
				}
				if shouldEscape {
					if !changed {
						b.Grow(len(s) + 8)
					}
					b.WriteString(s[lastFlush:i])
					b.WriteString(`\<`)
					lastFlush = i + 1
					changed = true
					i = closeAngle + 1
					continue
				}
			}
		}
		i++
	}
	if !changed {
		return s
	}
	b.WriteString(s[lastFlush:])
	return b.String()
}

// cloneMarkdownOptsForContainer constructs a fresh markdown.Options without
// copying markdown.Options' embedded sync.Map by value, scoped to an optional
// container max width (in DIPs; <= 0 uses the primary timeline reading width).
func (app *App) cloneMarkdownOptsForContainer(theme *markdown.Theme, withBlock bool, maxWidth float32) *markdown.Options {
	if app.mdOpts.Theme == nil || app.mdPlainOpts.Theme == nil {
		app.configureMarkdownOptions()
	}
	if theme == nil {
		theme = app.mdOpts.Theme
	}
	opts := &markdown.Options{
		Theme:       theme,
		Extensions:  parser.Default | parser.ExtDollarMath | parser.ExtFrontmatter,
		OnLink:      app.mdOpts.OnLink,
		CodeLink:    app.mdOpts.CodeLink,
		LinkMenu:    app.mdOpts.LinkMenu,
		Preview:     app.mdOpts.Preview,
		CodeBlock:   app.mdOpts.CodeBlock,
		LoadImage:   app.mdOpts.LoadImage,
		AnchorBlock: app.mdOpts.AnchorBlock,
		HTML:        app.mdOpts.HTML,
	}
	opts.EnableFrontmatter()
	if withBlock {
		mw := maxWidth
		opts.Block = func(d *parser.Document, i int) bool {
			return app.renderMarkdownCustomBlockWithLayout(d, i, mw, 0, nil, "")
		}
	}
	return opts
}

func (app *App) isInlineImageStripExpanded(key string) bool {
	if app == nil || key == "" || app.inlineImageStripExpanded == nil {
		return false
	}
	return app.inlineImageStripExpanded[key]
}

func (app *App) setInlineImageStripExpanded(key string, expanded bool) {
	if app == nil || key == "" {
		return
	}
	if app.inlineImageStripExpanded == nil {
		app.inlineImageStripExpanded = make(map[string]bool)
	}
	if expanded {
		app.inlineImageStripExpanded[key] = true
	} else {
		delete(app.inlineImageStripExpanded, key)
	}
}

func (app *App) registerMarkdownView(msgID, chunkIdx int, mv *markdown.ViewElement) {
	if app == nil || mv == nil {
		return
	}
	if chunkIdx == 0 {
		if app.activeMarkdownViews == nil {
			app.activeMarkdownViews = make(map[int]*markdown.ViewElement)
		}
		app.activeMarkdownViews[msgID] = mv
	}
	if app.activeMarkdownChunkViews == nil {
		app.activeMarkdownChunkViews = make(map[int]map[int]*markdown.ViewElement)
	}
	if app.activeMarkdownChunkViews[msgID] == nil {
		app.activeMarkdownChunkViews[msgID] = make(map[int]*markdown.ViewElement)
	}
	app.activeMarkdownChunkViews[msgID][chunkIdx] = mv
}

func (app *App) unregisterMarkdownView(msgID, chunkIdx int, mv *markdown.ViewElement) {
	if app == nil || mv == nil {
		return
	}
	if chunkIdx == 0 && app.activeMarkdownViews != nil && app.activeMarkdownViews[msgID] == mv {
		delete(app.activeMarkdownViews, msgID)
	}
	if chunks := app.activeMarkdownChunkViews[msgID]; chunks != nil && chunks[chunkIdx] == mv {
		delete(chunks, chunkIdx)
		if len(chunks) == 0 {
			delete(app.activeMarkdownChunkViews, msgID)
		}
	}
}

func scrollChunkViewsInOrder(chunks map[int]*markdown.ViewElement, slug string) bool {
	if len(chunks) == 0 {
		return false
	}
	indices := make([]int, 0, len(chunks))
	for ci := range chunks {
		indices = append(indices, ci)
	}
	sort.Ints(indices)
	for _, ci := range indices {
		if mv := chunks[ci]; mv != nil && mv.ScrollToAnchor(slug) {
			return true
		}
	}
	return false
}

func (app *App) scrollActiveMarkdownAnchor(msgID int, slug string) bool {
	if app == nil {
		return false
	}
	slug = strings.TrimSpace(slug)
	if slug == "" || slug == "#" {
		return false
	}
	if msgID != 0 {
		if chunks := app.activeMarkdownChunkViews[msgID]; len(chunks) > 0 {
			if scrollChunkViewsInOrder(chunks, slug) {
				return true
			}
		}
		if mv := app.activeMarkdownViews[msgID]; mv != nil {
			return mv.ScrollToAnchor(slug)
		}
		return false
	}

	// Prefer the currently focused message in the active thread when msgID == 0.
	if th := app.activeThread(); th != nil && app.focusedMsgIdx >= 0 && app.focusedMsgIdx < len(th.Messages) {
		if focused := th.Messages[app.focusedMsgIdx]; focused != nil && focused.ID > 0 {
			if scrollChunkViewsInOrder(app.activeMarkdownChunkViews[focused.ID], slug) {
				return true
			}
			if mv := app.activeMarkdownViews[focused.ID]; mv != nil && mv.ScrollToAnchor(slug) {
				return true
			}
		}
	}

	// Deterministic traversal across remaining registered messages (positive IDs first, then preview -1).
	ids := make([]int, 0, len(app.activeMarkdownChunkViews))
	for id := range app.activeMarkdownChunkViews {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if (ids[i] < 0) != (ids[j] < 0) {
			return ids[i] > 0
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		if scrollChunkViewsInOrder(app.activeMarkdownChunkViews[id], slug) {
			return true
		}
	}
	viewIDs := make([]int, 0, len(app.activeMarkdownViews))
	for id := range app.activeMarkdownViews {
		viewIDs = append(viewIDs, id)
	}
	sort.Slice(viewIDs, func(i, j int) bool {
		if (viewIDs[i] < 0) != (viewIDs[j] < 0) {
			return viewIDs[i] > 0
		}
		return viewIDs[i] < viewIDs[j]
	})
	for _, id := range viewIDs {
		if mv := app.activeMarkdownViews[id]; mv != nil && mv.ScrollToAnchor(slug) {
			return true
		}
	}
	return false
}
