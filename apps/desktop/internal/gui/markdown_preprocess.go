package gui

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// preprocessMarkdownForDisplay prepares raw Markdown for native MyGo rendering
// without altering the underlying message text used for Copy Markdown / Save .md.
func preprocessMarkdownForDisplay(raw string) string {
	if raw == "" || !strings.ContainsAny(raw, "`~<\\") {
		return raw
	}

	var out strings.Builder
	out.Grow(len(raw) + 32)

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
	canStartIndentedCode := true
	inIndentedCode := false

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

		qDepth, unquoted := stripMarkdownQuotePrefixes(line)
		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
		}

		if fqd, fc, fl, finfo, prefix, ok := parsePreprocessFenceLine(line); ok {
			if !inFence {
				flushPara()
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceQuoteDepth = fqd
				canStartIndentedCode = false
				inIndentedCode = false
				out.WriteString(rewriteOpeningCodeFenceLine(line, prefix, fc, fl, finfo))
				out.WriteString(lineEnd)
				continue
			}
			if fqd == fenceQuoteDepth && fc == fenceChar && fl >= fenceLen && strings.TrimSpace(finfo) == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				canStartIndentedCode = true
				out.WriteString(line)
				out.WriteString(lineEnd)
				continue
			}
		}

		if inFence {
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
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

		// Preserve 4-space / tab indented code blocks verbatim.
		if qDepth == 0 && (canStartIndentedCode || inIndentedCode) && markdownLeadingIndentCols(line) >= 4 {
			flushPara()
			inIndentedCode = true
			canStartIndentedCode = false
			out.WriteString(line)
			out.WriteString(lineEnd)
			continue
		}
		inIndentedCode = false

		// Normalize Windows/UNC destinations on link reference definitions (`[id]: C:\...`)
		// and isolate them from surrounding paragraph state.
		if qDepth == 0 {
			if rewrittenRef, isRef := rewriteWindowsLinkRefDefLine(line); isRef {
				flushPara()
				canStartIndentedCode = false
				out.WriteString(rewrittenRef)
				out.WriteString(lineEnd)
				continue
			}
		}

		// ATX headings break paragraph boundaries so unmatched generics don't cross into prose.
		if isPreprocessHeadingBoundary(unquoted) {
			flushPara()
			canStartIndentedCode = true
			out.WriteString(preprocessMarkdownParagraph(line))
			out.WriteString(lineEnd)
			continue
		}

		canStartIndentedCode = false
		paraBuf.WriteString(line)
		paraBuf.WriteString(lineEnd)
	}
	flushPara()
	return out.String()
}

func stripMarkdownQuotePrefixes(line string) (depth int, rest string) {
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

func parsePreprocessFenceLine(line string) (quoteDepth int, fenceChar byte, fenceLen int, info string, prefix string, ok bool) {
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
	for pos < len(line) && (line[pos] == ' ' || line[pos] == '\t') {
		pos++
	}
	// Top-level code fence can have at most 3 leading spaces; inside lists/quotes allow indented fences.
	if quoteDepth == 0 && pos-indentStart > 3 && !strings.ContainsAny(line[:indentStart], ">") {
		// 4+ leading spaces at top level is an indented code block, not a fence.
		return 0, 0, 0, "", "", false
	}
	if pos >= len(line) {
		return 0, 0, 0, "", "", false
	}
	ch := line[pos]
	if ch != '`' && ch != '~' {
		return 0, 0, 0, "", "", false
	}
	j := pos
	for j < len(line) && line[j] == ch {
		j++
	}
	n := j - pos
	if n < 3 {
		return 0, 0, 0, "", "", false
	}
	tail := line[j:]
	if ch == '`' && strings.ContainsRune(tail, '`') {
		return 0, 0, 0, "", "", false
	}
	return quoteDepth, ch, n, tail, line[:pos], true
}

func isPowerShellFenceLang(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "pwsh", "powershell", "ps1":
		return true
	default:
		return false
	}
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

	// 1. lang:path (e.g. ```go:internal/router.go or ```pwsh:scripts/check.ps1)
	if pathPart, ok := splitFenceLangPath(firstTok); ok {
		colon := strings.IndexByte(firstTok, ':')
		langPart := firstTok[:colon]
		effectiveLang := langPart
		if isPowerShellFenceLang(langPart) {
			effectiveLang = "bash"
		}
		if hasExplicitTitle {
			return prefix + fenceStr + leadWS + effectiveLang + rest
		}
		return prefix + fenceStr + leadWS + effectiveLang + ` title="` + escapeFenceTitleAttr(pathPart) + `"` + rest
	}

	// 2. PowerShell fence languages (pwsh / powershell / ps1) -> bash tokenizer + preserved title
	if isPowerShellFenceLang(firstTok) {
		if hasExplicitTitle {
			return prefix + fenceStr + leadWS + "bash" + rest
		}
		return prefix + fenceStr + leadWS + `bash title="` + escapeFenceTitleAttr(firstTok) + `"` + rest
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
	for j := i + 1; j < len(line); j++ {
		if line[j] == '\\' && j+1 < len(line) {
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
	}
	if closeBracket <= i+1 || closeBracket+1 >= len(line) || line[closeBracket+1] != ':' {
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
	var destEnd int
	if line[pos] == '<' {
		gt := strings.IndexByte(line[pos+1:], '>')
		if gt < 0 {
			return "", false
		}
		innerStart := pos + 1
		innerEnd := pos + 1 + gt
		inner := line[innerStart:innerEnd]
		if !isWindowsOrUNCBackslashDest(inner) {
			return line, true
		}
		return line[:innerStart] + strings.ReplaceAll(inner, `\`, "/") + line[innerEnd:], true
	}
	destEnd = pos
	for destEnd < len(line) && line[destEnd] != ' ' && line[destEnd] != '\t' {
		destEnd++
	}
	dest := line[destStart:destEnd]
	if !isWindowsOrUNCBackslashDest(dest) {
		return line, true
	}
	return line[:destStart] + strings.ReplaceAll(dest, `\`, "/") + line[destEnd:], true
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

func isPreprocessASCIIIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func findPreprocessClosingBackticks(s string, from, ticks int) int {
	for i := from; i < len(s); i++ {
		if s[i] == '`' {
			j := i
			for j < len(s) && s[j] == '`' {
				j++
			}
			if j-i == ticks {
				return i
			}
			i = j - 1
		}
	}
	return -1
}

// preprocessMarkdownParagraph applies inline MyGo display workarounds to one
// paragraph outside inline backtick code spans and backslash escapes:
//   - Escapes uppercase generic type parameters <S>, <B>, <I>, <U> adjacent to
//     identifiers or unmatched by a closing tag in the same paragraph.
//   - Escapes lone single '~' inside ~~...~~ strikethrough spans so MyGo's
//     emphasis matcher does not pair closing '~~' with an inner '~'.
//   - Normalizes Windows drive / UNC backslashes to '/' inside [...](...) and
//     ![...](...) destinations so CommonMark never unescapes \. or \_.
func preprocessMarkdownParagraph(para string) string {
	if para == "" || !strings.ContainsAny(para, "~<\\") {
		return para
	}

	// Step 1: normalize Windows/UNC destinations inside [...](...) / ![...](...)
	// outside inline code spans.
	if strings.ContainsRune(para, '\\') && strings.Contains(para, "](") {
		para = normalizeWindowsLinkDestsInParagraph(para)
	}

	// Step 2: escape lone '~' inside ~~...~~ strikethrough spans outside code spans.
	if strings.Contains(para, "~~") {
		para = escapeInnerSingleTildesInStrike(para)
	}

	// Step 3: escape uppercase <S>, <B>, <I>, <U> generics outside code spans.
	if strings.ContainsRune(para, '<') {
		para = escapeUppercaseGenericTags(para)
	}

	return para
}

func normalizeWindowsLinkDestsInParagraph(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	changed := false
	lastFlush := 0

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
			if closeIdx := findPreprocessClosingBackticks(s, i+ticks, ticks); closeIdx >= 0 {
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
					if isWindowsOrUNCBackslashDest(inner) {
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
					if isWindowsOrUNCBackslashDest(dest) {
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
			if closeIdx := findPreprocessClosingBackticks(s, i+ticks, ticks); closeIdx >= 0 {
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
				// Find matching closing ~~ in this paragraph outside code spans.
				closePos := -1
				for j := i + 2; j < len(s); {
					if s[j] == '\\' && j+1 < len(s) {
						j += 2
						continue
					}
					if s[j] == '`' {
						ticks := 0
						for j+ticks < len(s) && s[j+ticks] == '`' {
							ticks++
						}
						if endTick := findPreprocessClosingBackticks(s, j+ticks, ticks); endTick >= 0 {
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
							if endTick := findPreprocessClosingBackticks(s, k+ticks, ticks); endTick >= 0 && endTick+ticks <= closePos {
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

func isUppercaseSingleFormattingTagLetter(c byte) bool {
	return c == 'S' || c == 'B' || c == 'I' || c == 'U'
}

func hasMatchingCloseTagInParagraph(s string, afterPos int, letter byte) bool {
	lowerLetter := letter + ('a' - 'A')
	for j := afterPos; j < len(s); {
		if s[j] == '\\' && j+1 < len(s) {
			j += 2
			continue
		}
		if s[j] == '`' {
			ticks := 0
			for j+ticks < len(s) && s[j+ticks] == '`' {
				ticks++
			}
			if endTick := findPreprocessClosingBackticks(s, j+ticks, ticks); endTick >= 0 {
				j = endTick + ticks
				continue
			}
			j += ticks
			continue
		}
		if s[j] == '<' && j+3 < len(s) && s[j+1] == '/' && (s[j+2] == letter || s[j+2] == lowerLetter) {
			k := j + 3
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

func escapeUppercaseGenericTags(s string) string {
	var b strings.Builder
	changed := false
	lastFlush := 0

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
			if closeIdx := findPreprocessClosingBackticks(s, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if s[i] == '<' && i+2 < len(s) && isUppercaseSingleFormattingTagLetter(s[i+1]) && s[i+2] == '>' {
			adjacentToIdent := i > 0 && isPreprocessASCIIIdentByte(s[i-1])
			if adjacentToIdent || !hasMatchingCloseTagInParagraph(s, i+3, s[i+1]) {
				if !changed {
					b.Grow(len(s) + 8)
				}
				b.WriteString(s[lastFlush:i])
				b.WriteString(`\<`)
				lastFlush = i + 1
				changed = true
				i += 3
				continue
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
		Extensions:  parser.Default | parser.ExtDollarMath,
		OnLink:      app.mdOpts.OnLink,
		CodeLink:    app.mdOpts.CodeLink,
		LinkMenu:    app.mdOpts.LinkMenu,
		Preview:     app.mdOpts.Preview,
		CodeBlock:   app.mdOpts.CodeBlock,
		LoadImage:   app.mdOpts.LoadImage,
		AnchorBlock: app.mdOpts.AnchorBlock,
		HTML:        app.mdOpts.HTML,
	}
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
