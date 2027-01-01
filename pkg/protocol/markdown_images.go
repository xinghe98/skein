package protocol

import (
	"net/url"
	"path"
	"strings"
	"unicode/utf8"
)

// MarkdownImageRef describes an image referenced inside Markdown prose, a
// carousel block, a file link, an autolink, an inline code span, or a local
// absolute path.
type MarkdownImageRef struct {
	// RawURL is the destination text as written in the Markdown source.
	RawURL string `json:"raw_url"`
	// NormalizedPath is the cleaned slash-separated path after stripping file://,
	// localhost/, leading slashes before Windows drive letters, query/fragment,
	// and percent-decoding.
	NormalizedPath string `json:"normalized_path"`
	// Alt is the human-readable caption (image alt text, link label, or basename).
	Alt string `json:"alt,omitempty"`
	// Explicit is true for explicit Markdown image syntax ![alt](dest) (including
	// inside carousel blocks) and false for promoted links/autolinks/code/paths.
	Explicit bool `json:"explicit"`
	// Standalone is true when the reference is rendered in-place as a standalone
	// image block or carousel slide so message-level galleries can avoid duplicates.
	Standalone bool `json:"standalone"`
}

// NormalizeImageReferenceURL strips optional <...> wrappers, file:// / file://localhost/
// schemes, query/fragment suffixes, leading slashes before Windows drive letters,
// CommonMark destination escapes, and safe percent-encoding, returning a clean
// slash-separated path (preserving UNC //server/share/... prefixes).
// External non-file URI schemes (http://, https://, data:, javascript:, etc.) return ("", false).
func NormalizeImageReferenceURL(raw string) (string, bool) {
	return normalizeImageReferenceURL(raw, false)
}

func normalizeImageReferenceURL(raw string, isLiteralLocalPath bool) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return "", false
	}
	if !isLiteralLocalPath && strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") && len(s) >= 2 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" || strings.HasPrefix(s, "#") {
		return "", false
	}
	if hasDisallowedImageURIScheme(s) {
		return "", false
	}

	lower := strings.ToLower(s)
	isFileURI := strings.HasPrefix(lower, "file://")
	if !isFileURI && strings.HasPrefix(lower, "file:") {
		return "", false
	}

	// Strip optional #fragment and ?query before percent-decoding, while preserving
	// literal '#' inside local filenames such as screenshots/issue#42.png or C:\proj\c#\logo.png.
	s = stripImageQueryAndFragment(s, isFileURI)
	if s == "" {
		return "", false
	}

	if isFileURI {
		rest := s[len("file://"):]
		if !isLiteralLocalPath && !isWindowsBackslashPath(strings.TrimPrefix(rest, "/")) {
			rest = unescapeCommonMarkDest(rest)
		}
		if len(rest) >= len("localhost/") && strings.EqualFold(rest[:len("localhost/")], "localhost/") {
			rest = rest[len("localhost"):]
		} else if strings.HasPrefix(rest, "//") && len(rest) > 2 && rest[2] != '/' {
			// file:////server/share/a.png -> UNC //server/share/a.png
		} else if strings.HasPrefix(rest, "/") {
			// Standard file:///...
		} else if len(rest) >= 2 && isImageASCIIAlpha(rest[0]) && rest[1] == ':' {
			// Malformed 2-slash file://C:/... -> Windows drive path
		} else {
			// Non-localhost authority: file://server/share/a.png -> UNC //server/share/a.png
			rest = "//" + rest
		}
		s = safePercentDecodeImagePath(rest)
	} else {
		winBS := isWindowsBackslashPath(s)
		if !isLiteralLocalPath && !winBS {
			s = unescapeCommonMarkDest(s)
			s = safePercentDecodeNonFileURI(s)
		}
	}

	s = strings.ReplaceAll(strings.TrimSpace(s), `\`, "/")
	if s == "" || s == "/" {
		return "", false
	}
	// Preserve UNC prefix "//server/share/..." without collapsing leading "//".
	if len(s) >= 3 && s[0] == '/' && s[1] == '/' && s[2] != '/' {
		without := s[2:]
		slash := strings.IndexByte(without, '/')
		if slash <= 0 {
			return "", false
		}
		host := without[:slash]
		tail := without[slash:]
		cleanedTail := path.Clean(tail)
		if cleanedTail == "" || cleanedTail == "." || cleanedTail == "/" {
			return "", false
		}
		if !strings.HasPrefix(cleanedTail, "/") {
			cleanedTail = "/" + cleanedTail
		}
		return "//" + host + cleanedTail, true
	}
	// Strip leading slash before Windows drive letters: "/C:/Users/..." -> "C:/Users/...".
	if len(s) >= 3 && s[0] == '/' && isImageASCIIAlpha(s[1]) && s[2] == ':' && (len(s) == 3 || s[3] == '/') {
		s = s[1:]
	}
	// Clean path while preserving Windows drive prefix or leading slash.
	if len(s) >= 2 && isImageASCIIAlpha(s[0]) && s[1] == ':' && (len(s) == 2 || s[2] == '/') {
		drive := s[:2]
		rest := s[2:]
		if rest == "" || rest == "/" {
			return "", false
		}
		cleaned := path.Clean(rest)
		if !strings.HasPrefix(cleaned, "/") {
			cleaned = "/" + cleaned
		}
		return drive + cleaned, true
	}

	cleaned := path.Clean(s)
	if cleaned == "" || cleaned == "." || cleaned == "/" {
		return "", false
	}
	return cleaned, true
}

func stripImageQueryAndFragment(s string, isFileURI bool) string {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '?':
			if isFileURI {
				return s[:i]
			}
			prefix := s[:i]
			if isInlineLinkImageExt(prefix) || !containsImageExtSegment(s[i+1:]) {
				return prefix
			}
		case '#':
			prefix := s[:i]
			suffix := s[i+1:]
			if isInlineLinkImageExt(prefix) {
				return prefix
			}
			if isFileURI && !containsImageExtSegment(suffix) {
				return prefix
			}
		}
	}
	return s
}

func containsImageExtSegment(s string) bool {
	if s == "" {
		return false
	}
	cand := s
	if idx := strings.IndexAny(cand, "?#"); idx >= 0 {
		cand = cand[:idx]
	}
	return isInlineLinkImageExt(cand)
}

func isCommonMarkASCIIPunct(b byte) bool {
	return (b >= '!' && b <= '/') ||
		(b >= ':' && b <= '@') ||
		(b >= '[' && b <= '`') ||
		(b >= '{' && b <= '~')
}

func isCommonMarkDestEscapable(b byte) bool {
	return b == ' ' || isCommonMarkASCIIPunct(b)
}

func isUNCBackslashPath(s string) bool {
	if len(s) < 5 || s[0] != '\\' || s[1] != '\\' || s[2] == '\\' || s[2] == '/' || isWhitespaceASCII(s[2]) {
		return false
	}
	return strings.IndexAny(s[2:], `\/`) > 0
}

func isWindowsBackslashPath(s string) bool {
	if len(s) >= 3 && isImageASCIIAlpha(s[0]) && s[1] == ':' && s[2] == '\\' {
		return true
	}
	if isUNCBackslashPath(s) {
		return true
	}
	if strings.HasPrefix(s, `.\`) || strings.HasPrefix(s, `..\`) {
		return true
	}
	if !strings.ContainsRune(s, '/') {
		for i := 0; i+1 < len(s); i++ {
			if s[i] == '\\' && !isCommonMarkDestEscapable(s[i+1]) {
				return true
			}
		}
	}
	return false
}

func unescapeCommonMarkDest(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isCommonMarkDestEscapable(s[i+1]) {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// IsAgentArtifactSubpath reports whether rawPath points inside a known local
// agent artifact directory (~/.gemini/antigravity-cli/brain/ or ~/.gemini/antigravity/brain/).
func IsAgentArtifactSubpath(rawPath string) bool {
	norm, ok := NormalizeImageReferenceURL(rawPath)
	if !ok {
		return false
	}
	lower := strings.ToLower(norm)
	return strings.Contains(lower, "/.gemini/antigravity-cli/brain/") ||
		strings.Contains(lower, "/.gemini/antigravity/brain/")
}

// IsCarouselFenceInfo reports whether a fenced code block info string marks an
// Antigravity image carousel block (e.g. ````carousel).
func IsCarouselFenceInfo(info string) bool {
	return strings.EqualFold(strings.TrimSpace(info), "carousel")
}

// ExtractCarouselImages extracts all ![alt](dest) slides inside a carousel
// block body in document order, skipping nested fenced code blocks, inline
// backtick code spans, and backslash-escaped image markers.
func ExtractCarouselImages(body string) []MarkdownImageRef {
	if strings.TrimSpace(body) == "" || !strings.Contains(body, "![") {
		return nil
	}
	lines := splitNormalizedLines(body)
	var out []MarkdownImageRef

	inNestedFence := false
	var nestedChar byte
	nestedLen := 0
	nestedQuoteDepth := 0

	for _, line := range lines {
		qDepth, _ := stripBlockquotePrefix(line)
		if inNestedFence && nestedQuoteDepth > 0 && qDepth < nestedQuoteDepth {
			inNestedFence = false
			nestedChar = 0
			nestedLen = 0
			nestedQuoteDepth = 0
		}
		if fqd, fc, fl, finfo, ok := parseFlexibleFenceLine(line); ok {
			if !inNestedFence {
				inNestedFence = true
				nestedChar = fc
				nestedLen = fl
				nestedQuoteDepth = fqd
				continue
			}
			if fqd == nestedQuoteDepth && fc == nestedChar && fl >= nestedLen && finfo == "" {
				inNestedFence = false
				nestedChar = 0
				nestedLen = 0
				nestedQuoteDepth = 0
				continue
			}
		}
		if inNestedFence {
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "<!--") {
			continue
		}
		pos := 0
		for pos < len(trimmed) {
			if trimmed[pos] == '\\' && pos+1 < len(trimmed) {
				pos += 2
				continue
			}
			if trimmed[pos] == '`' {
				ticks := 0
				for pos+ticks < len(trimmed) && trimmed[pos+ticks] == '`' {
					ticks++
				}
				if closeIdx := findClosingBackticksProto(trimmed, pos+ticks, ticks); closeIdx >= 0 {
					pos = closeIdx + ticks
					continue
				}
				pos += ticks
				continue
			}
			if trimmed[pos] == '!' && pos+1 < len(trimmed) && trimmed[pos+1] == '[' {
				label, dest, nextPos, ok := parseMarkdownLinkOrImageAt(trimmed, pos+1)
				if ok {
					if norm, normOK := NormalizeImageReferenceURL(dest); normOK {
						alt := strings.TrimSpace(label)
						if alt == "" {
							alt = path.Base(norm)
						}
						out = append(out, MarkdownImageRef{
							RawURL:         strings.TrimSpace(dest),
							NormalizedPath: norm,
							Alt:            alt,
							Explicit:       true,
							Standalone:     true,
						})
					}
					pos = nextPos
					continue
				}
				pos += 2
				continue
			}
			pos++
		}
	}
	return out
}

type mdImageLineKind uint8

const (
	mdLineBlank mdImageLineKind = iota
	mdLineFence
	mdLineCarousel
	mdLineIndentedCode
	mdLineBlockBoundary
	mdLineImageOnly
	mdLineProse
)

type classifiedMDLine struct {
	kind           mdImageLineKind
	quoteDepth     int
	unquoted       string
	standaloneRefs []MarkdownImageRef
	carouselBody   string
}

// ExtractMarkdownImageRefs extracts local/workspace image references from md in
// document order while skipping normal fenced code blocks (including inside
// blockquotes and indented lists), 4-space indented code blocks (except ````carousel),
// and strictly ignoring external http(s)/data URLs.
//
// Recognized forms:
//   - Explicit Markdown images: ![alt](dest) (standalone, mixed prose, lists, quotes, tables, carousel)
//   - Clickable Markdown image links: [label](dest.png) / [label](file:///.../dest.jpg) / [![alt](local.png)](url)
//   - Angle-bracket file autolinks: <file:///.../dest.png>
//   - Inline code spans referencing image files: `design/logo/a.png`
//   - Bare file:// or local absolute image paths in prose: C:\...\illus.jpg, /Users/.../illus.png, \\server\share\a.png
//
// Duplicates are merged by normalized path; if any occurrence is Standalone or
// Explicit, the merged record preserves those flags so message-level galleries
// never duplicate images already rendered in-place.
func ExtractMarkdownImageRefs(md string) []MarkdownImageRef {
	if !mightContainMarkdownImageRef(md) {
		return nil
	}

	lines := splitNormalizedLines(md)
	classified := make([]classifiedMDLine, len(lines))

	inFence := false
	inCarousel := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0
	fenceIndent := 0
	carouselStartIdx := -1
	var carouselBuf []string

	canStartIndentedCode := true
	inIndentedCode := false
	inListContext := false

	flushCarousel := func() {
		if carouselStartIdx >= 0 && len(carouselBuf) > 0 {
			classified[carouselStartIdx].carouselBody = strings.Join(carouselBuf, "\n")
		}
		carouselStartIdx = -1
		carouselBuf = carouselBuf[:0]
	}

	for i, line := range lines {
		qDepth, afterQuotes := stripBlockquotePrefix(line)

		// Exiting a blockquote automatically closes a fence opened inside that blockquote.
		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			if inCarousel {
				flushCarousel()
			}
			inFence = false
			inCarousel = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
			fenceIndent = 0
		}
		// Dedenting a non-blank line back to column 0 closes a list-indented fence.
		if inFence && fenceIndent >= 4 && strings.TrimSpace(afterQuotes) != "" && leadingIndentColumns(afterQuotes) < 2 && qDepth == fenceQuoteDepth {
			if inCarousel {
				flushCarousel()
			}
			inFence = false
			inCarousel = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
			fenceIndent = 0
		}

		// Check closing fence when inside a fence.
		if inFence {
			if fqd, fc, fl, finfo, ok := parseFlexibleFenceLine(line); ok &&
				fqd == fenceQuoteDepth && fc == fenceChar && fl >= fenceLen && finfo == "" {
				if inCarousel {
					flushCarousel()
				}
				inFence = false
				inCarousel = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				fenceIndent = 0
				canStartIndentedCode = true
				inIndentedCode = false
				classified[i] = classifiedMDLine{kind: mdLineFence, quoteDepth: qDepth}
				continue
			}
			if inCarousel {
				carouselBuf = append(carouselBuf, afterQuotes)
				classified[i] = classifiedMDLine{kind: mdLineCarousel, quoteDepth: qDepth}
			} else {
				classified[i] = classifiedMDLine{kind: mdLineFence, quoteDepth: qDepth}
			}
			continue
		}

		trimmed := strings.TrimSpace(afterQuotes)
		if trimmed == "" {
			classified[i] = classifiedMDLine{kind: mdLineBlank, quoteDepth: qDepth}
			canStartIndentedCode = true
			inIndentedCode = false
			continue
		}

		indentCols := leadingIndentColumns(afterQuotes)

		// Indented code block (4+ spaces or leading tab after blank/indented code, outside list context).
		if (canStartIndentedCode || inIndentedCode) && !inListContext && indentCols >= 4 {
			classified[i] = classifiedMDLine{kind: mdLineIndentedCode, quoteDepth: qDepth}
			inIndentedCode = true
			canStartIndentedCode = false
			continue
		}
		inIndentedCode = false

		// Check opening fence (supports top-level, blockquote, and list-indented fences).
		if fqd, fc, fl, finfo, ok := parseFlexibleFenceLine(line); ok {
			if indentCols < 4 || inListContext {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceQuoteDepth = fqd
				fenceIndent = indentCols
				inCarousel = IsCarouselFenceInfo(finfo)
				if inCarousel {
					carouselStartIdx = i
					carouselBuf = carouselBuf[:0]
				}
				canStartIndentedCode = false
				classified[i] = classifiedMDLine{kind: mdLineFence, quoteDepth: qDepth}
				continue
			}
		}

		if indentCols < 2 {
			inListContext = false
		}

		// List item marker.
		if isListItemLine(afterQuotes) {
			inListContext = true
			canStartIndentedCode = false
			classified[i] = classifiedMDLine{kind: mdLineBlockBoundary, quoteDepth: qDepth, unquoted: trimmed}
			continue
		}

		// Indented continuation of a list item with 4+ spaces can still be prose/image inside the list;
		// only treat non-list 4-space lines as indented code (handled above).
		if _, _, isATX := parseATXHeading(afterQuotes); isATX {
			canStartIndentedCode = true
			classified[i] = classifiedMDLine{kind: mdLineBlockBoundary, quoteDepth: qDepth, unquoted: trimmed}
			continue
		}
		if indentCols < 4 && isHorizontalRule(trimmed) {
			canStartIndentedCode = true
			classified[i] = classifiedMDLine{kind: mdLineBlockBoundary, quoteDepth: qDepth, unquoted: trimmed}
			continue
		}
		if strings.HasPrefix(trimmed, "<!--") {
			canStartIndentedCode = true
			classified[i] = classifiedMDLine{kind: mdLineBlockBoundary, quoteDepth: qDepth, unquoted: trimmed}
			continue
		}
		if strings.HasPrefix(trimmed, "|") {
			canStartIndentedCode = false
			classified[i] = classifiedMDLine{kind: mdLineBlockBoundary, quoteDepth: qDepth, unquoted: trimmed}
			continue
		}

		if standaloneImgs, isImgOnly := parseStandaloneImageLine(trimmed); isImgOnly {
			canStartIndentedCode = false
			classified[i] = classifiedMDLine{
				kind:           mdLineImageOnly,
				quoteDepth:     qDepth,
				unquoted:       trimmed,
				standaloneRefs: standaloneImgs,
			}
			continue
		}

		canStartIndentedCode = false
		classified[i] = classifiedMDLine{kind: mdLineProse, quoteDepth: qDepth, unquoted: trimmed}
	}
	if inCarousel {
		flushCarousel()
	}

	var refs []MarkdownImageRef
	indexByKey := make(map[string]int, 4)

	addRef := func(ref MarkdownImageRef) {
		if ref.NormalizedPath == "" {
			return
		}
		key := imageRefDedupKey(ref.NormalizedPath)
		if prevIdx, exists := indexByKey[key]; exists {
			prev := &refs[prevIdx]
			if ref.Explicit {
				prev.Explicit = true
			}
			if ref.Standalone {
				prev.Standalone = true
			}
			if prev.Alt == "" && ref.Alt != "" {
				prev.Alt = ref.Alt
			} else if ref.Explicit && ref.Alt != "" && prev.Alt == path.Base(prev.NormalizedPath) {
				prev.Alt = ref.Alt
			}
			return
		}
		if ref.Alt == "" {
			ref.Alt = path.Base(ref.NormalizedPath)
		}
		indexByKey[key] = len(refs)
		refs = append(refs, ref)
	}

	isMixedParagraphImageLine := func(idx int) bool {
		qd := classified[idx].quoteDepth
		for k := idx - 1; k >= 0; k-- {
			if classified[k].quoteDepth != qd {
				break
			}
			if classified[k].kind == mdLineProse {
				return true
			}
			if classified[k].kind != mdLineImageOnly {
				break
			}
		}
		for k := idx + 1; k < len(classified); k++ {
			if classified[k].quoteDepth != qd {
				break
			}
			if classified[k].kind == mdLineProse {
				return true
			}
			if classified[k].kind != mdLineImageOnly {
				break
			}
		}
		return false
	}

	for i, cl := range classified {
		if cl.carouselBody != "" {
			for _, r := range ExtractCarouselImages(cl.carouselBody) {
				addRef(r)
			}
		}
		switch cl.kind {
		case mdLineBlank, mdLineFence, mdLineCarousel, mdLineIndentedCode:
			continue
		case mdLineImageOnly:
			standalone := !isMixedParagraphImageLine(i)
			for _, r := range cl.standaloneRefs {
				r.Standalone = standalone
				addRef(r)
			}
		case mdLineBlockBoundary, mdLineProse:
			if cl.unquoted != "" && !strings.HasPrefix(cl.unquoted, "<!--") {
				scanInlineImageRefs(cl.unquoted, addRef)
			}
		}
	}

	return refs
}

// ExtractMarkdownGalleryImageRefs returns only the non-standalone image
// references from md (i.e. linked images, inline-code image paths, inline
// ![alt](url) inside lists/tables/prose, and bare local image paths that were
// not already rendered in-place as standalone blocks or carousel slides).
func ExtractMarkdownGalleryImageRefs(md string) []MarkdownImageRef {
	all := ExtractMarkdownImageRefs(md)
	if len(all) == 0 {
		return nil
	}
	var gallery []MarkdownImageRef
	for _, r := range all {
		if !r.Standalone {
			gallery = append(gallery, r)
		}
	}
	return gallery
}

func mightContainMarkdownImageRef(md string) bool {
	n := len(md)
	if n < 5 {
		return false
	}
	for i := 0; i < n-1; i++ {
		ch := md[i]
		if ch == '!' && md[i+1] == '[' {
			return true
		}
		if ch != '.' || i+4 > n {
			continue
		}
		c1 := md[i+1] | 0x20
		c2 := md[i+2] | 0x20
		c3 := md[i+3] | 0x20
		switch {
		case c1 == 'p' && c2 == 'n' && c3 == 'g':
			return true
		case c1 == 'j' && c2 == 'p' && c3 == 'g':
			return true
		case c1 == 'g' && c2 == 'i' && c3 == 'f':
			return true
		case c1 == 'b' && c2 == 'm' && c3 == 'p':
			return true
		case c1 == 's' && c2 == 'v' && c3 == 'g':
			return true
		case i+5 <= n && c1 == 'j' && c2 == 'p' && c3 == 'e' && (md[i+4]|0x20) == 'g':
			return true
		case i+5 <= n && c1 == 'w' && c2 == 'e' && c3 == 'b' && (md[i+4]|0x20) == 'p':
			return true
		}
	}
	return false
}

func isInlineLinkImageExt(p string) bool {
	return IsPreviewableOrVectorImageExt(p)
}

func imageRefDedupKey(normPath string) string {
	cleaned := strings.TrimPrefix(normPath, "./")
	if len(cleaned) >= 2 && isImageASCIIAlpha(cleaned[0]) && cleaned[1] == ':' {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func parseStandaloneImageLine(trimmed string) ([]MarkdownImageRef, bool) {
	if !strings.HasPrefix(trimmed, "![") {
		return nil, false
	}
	var out []MarkdownImageRef
	parsedCount := 0
	pos := 0
	for pos < len(trimmed) {
		for pos < len(trimmed) && (trimmed[pos] == ' ' || trimmed[pos] == '\t') {
			pos++
		}
		if pos >= len(trimmed) {
			break
		}
		if pos+1 >= len(trimmed) || trimmed[pos] != '!' || trimmed[pos+1] != '[' {
			return nil, false
		}
		label, dest, nextPos, ok := parseMarkdownLinkOrImageAt(trimmed, pos+1)
		if !ok {
			return nil, false
		}
		parsedCount++
		if norm, normOK := NormalizeImageReferenceURL(dest); normOK {
			alt := strings.TrimSpace(label)
			if alt == "" {
				alt = path.Base(norm)
			}
			out = append(out, MarkdownImageRef{
				RawURL:         strings.TrimSpace(dest),
				NormalizedPath: norm,
				Alt:            alt,
				Explicit:       true,
				Standalone:     true,
			})
		}
		pos = nextPos
	}
	return out, parsedCount > 0
}

func scanExplicitImagesInLabel(label string, emit func(MarkdownImageRef)) {
	i := 0
	for i < len(label) {
		if label[i] == '\\' && i+1 < len(label) {
			i += 2
			continue
		}
		if label[i] == '`' {
			ticks := 0
			for i+ticks < len(label) && label[i+ticks] == '`' {
				ticks++
			}
			if closeIdx := findClosingBackticksProto(label, i+ticks, ticks); closeIdx >= 0 {
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		if label[i] == '!' && i+1 < len(label) && label[i+1] == '[' {
			if imgLabel, imgDest, nextPos, ok := parseMarkdownLinkOrImageAt(label, i+1); ok {
				if norm, normOK := NormalizeImageReferenceURL(imgDest); normOK {
					alt := strings.TrimSpace(imgLabel)
					if alt == "" {
						alt = path.Base(norm)
					}
					emit(MarkdownImageRef{
						RawURL:         strings.TrimSpace(imgDest),
						NormalizedPath: norm,
						Alt:            alt,
						Explicit:       true,
						Standalone:     false,
					})
				}
				i = nextPos
				continue
			}
		}
		i++
	}
}

func scanInlineImageRefs(line string, emit func(MarkdownImageRef)) {
	i := 0
	for i < len(line) {
		ch := line[i]

		// 0. Bare UNC path in prose: \\server\share\image.png (check before backslash escape).
		if ch == '\\' && i+2 < len(line) && line[i+1] == '\\' && line[i+2] != '\\' && !isWhitespaceASCII(line[i+2]) &&
			(i == 0 || isBarePathBoundaryBefore(line[i-1])) {
			token, endPos := extractBareImageToken(line, i)
			if token != "" && isUNCBackslashPath(token) {
				if norm, ok := normalizeImageReferenceURL(token, true); ok && isInlineLinkImageExt(norm) {
					emit(MarkdownImageRef{
						RawURL:         token,
						NormalizedPath: norm,
						Alt:            path.Base(norm),
						Explicit:       false,
						Standalone:     false,
					})
					i = endPos
					continue
				}
			}
		}

		// Backslash escape.
		if ch == '\\' && i+1 < len(line) {
			i += 2
			continue
		}

		// 1. Inline code span: `path/to/image.png`
		if ch == '`' {
			ticks := 0
			for i+ticks < len(line) && line[i+ticks] == '`' {
				ticks++
			}
			closeIdx := findClosingBackticksProto(line, i+ticks, ticks)
			if closeIdx >= 0 {
				rawCode := line[i+ticks : closeIdx]
				code := strings.TrimSpace(rawCode)
				if isCandidateInlineCodeImage(code) {
					isFile := strings.HasPrefix(strings.ToLower(code), "file://")
					if norm, ok := normalizeImageReferenceURL(code, !isFile); ok && isInlineLinkImageExt(norm) {
						emit(MarkdownImageRef{
							RawURL:         code,
							NormalizedPath: norm,
							Alt:            path.Base(norm),
							Explicit:       false,
							Standalone:     false,
						})
					}
				}
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}

		// 2. Inline Markdown image: ![alt](dest)
		if ch == '!' && i+1 < len(line) && line[i+1] == '[' {
			if label, dest, nextPos, ok := parseMarkdownLinkOrImageAt(line, i+1); ok {
				if norm, normOK := NormalizeImageReferenceURL(dest); normOK {
					alt := strings.TrimSpace(label)
					if alt == "" {
						alt = path.Base(norm)
					}
					emit(MarkdownImageRef{
						RawURL:         strings.TrimSpace(dest),
						NormalizedPath: norm,
						Alt:            alt,
						Explicit:       true,
						Standalone:     false,
					})
				}
				i = nextPos
				continue
			}
		}

		// 3. Markdown link: [label](dest) — also extract explicit local images inside label
		// (e.g. [![badge](local.png)](https://example.com) and [![thumb](thumb.png)](full.png)).
		if ch == '[' {
			if label, dest, nextPos, ok := parseMarkdownLinkOrImageAt(line, i); ok {
				if strings.Contains(label, "![") {
					scanExplicitImagesInLabel(label, emit)
				}
				if norm, normOK := NormalizeImageReferenceURL(dest); normOK && isInlineLinkImageExt(norm) {
					alt := cleanImageLinkLabel(label, norm)
					emit(MarkdownImageRef{
						RawURL:         strings.TrimSpace(dest),
						NormalizedPath: norm,
						Alt:            alt,
						Explicit:       false,
						Standalone:     false,
					})
				}
				i = nextPos
				continue
			}
		}

		// 4. Angle-bracket file autolink: <file:///.../image.png>
		if ch == '<' {
			if end := strings.IndexByte(line[i+1:], '>'); end > 0 {
				inner := strings.TrimSpace(line[i+1 : i+1+end])
				if strings.HasPrefix(strings.ToLower(inner), "file://") {
					if norm, ok := NormalizeImageReferenceURL(inner); ok && isInlineLinkImageExt(norm) {
						emit(MarkdownImageRef{
							RawURL:         inner,
							NormalizedPath: norm,
							Alt:            path.Base(norm),
							Explicit:       false,
							Standalone:     false,
						})
						i += end + 2
						continue
					}
				}
			}
		}

		// 5. Bare file:// URI in prose: file:///C:/Users/.../logo.png
		if (ch == 'f' || ch == 'F') && (i == 0 || isBarePathBoundaryBefore(line[i-1])) &&
			len(line)-i >= len("file://") && strings.EqualFold(line[i:i+len("file://")], "file://") {
			token, endPos := extractBareImageToken(line, i)
			if token != "" {
				if norm, ok := NormalizeImageReferenceURL(token); ok && isInlineLinkImageExt(norm) {
					emit(MarkdownImageRef{
						RawURL:         token,
						NormalizedPath: norm,
						Alt:            path.Base(norm),
						Explicit:       false,
						Standalone:     false,
					})
					i = endPos
					continue
				}
			}
		}

		// 6. Bare local absolute Windows drive path (C:\...\foo.jpg or C:/.../foo.png)
		// or absolute POSIX path (/Users/.../foo.png) in prose.
		if i == 0 || isBarePathBoundaryBefore(line[i-1]) {
			isWinAbs := isImageASCIIAlpha(ch) && i+2 < len(line) && line[i+1] == ':' && (line[i+2] == '\\' || line[i+2] == '/')
			isPosixAbs := ch == '/' && i+1 < len(line) && line[i+1] != '/' && !isWhitespaceASCII(line[i+1])
			if isWinAbs || isPosixAbs {
				token, endPos := extractBareImageToken(line, i)
				if token != "" && strings.Count(strings.ReplaceAll(token, `\`, "/"), "/") >= 2 {
					if norm, ok := normalizeImageReferenceURL(token, true); ok && isInlineLinkImageExt(norm) {
						emit(MarkdownImageRef{
							RawURL:         token,
							NormalizedPath: norm,
							Alt:            path.Base(norm),
							Explicit:       false,
							Standalone:     false,
						})
						i = endPos
						continue
					}
				}
			}
		}

		i++
	}
}

func isCandidateInlineCodeImage(code string) bool {
	if code == "" || len(code) > 512 {
		return false
	}
	if strings.HasPrefix(code, "@") || strings.HasPrefix(code, "-") || strings.HasPrefix(code, "#") || strings.HasPrefix(code, "$") || strings.HasPrefix(code, "(") || strings.HasPrefix(code, ")") {
		return false
	}
	if strings.ContainsAny(code, "\t\r\n\x00'\"`*?|=;,&!<>[]{}") {
		return false
	}
	if strings.Contains(code, "  ") || strings.Contains(code, " -") {
		return false
	}
	parenDepth := 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '(':
			parenDepth++
		case ')':
			parenDepth--
			if parenDepth < 0 {
				return false
			}
		case ' ':
			if parenDepth > 0 {
				continue
			}
			// Allow a single space right before '(' (e.g. "screenshot (1).png").
			if i+1 < len(code) && code[i+1] == '(' {
				continue
			}
			// Also allow spaces in path segments once a path root/separator was already seen
			// (e.g. "C:\Users\alice\My Docs\a.png", "assets/my photo.png"), rejecting CLI commands
			// like "open foo.png" or "./run.sh out.png".
			prefix := code[:i]
			if !strings.ContainsAny(prefix, `/\`) {
				return false
			}
			if ext := normalizedFileExt(prefix); ext != "" && !strings.HasSuffix(prefix, "/") && !strings.HasSuffix(prefix, `\`) {
				return false
			}
		}
	}
	return parenDepth == 0
}

func cleanImageLinkLabel(rawLabel, normPath string) string {
	trimmed := strings.TrimSpace(rawLabel)
	if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		return path.Base(normPath)
	}
	if strings.Contains(trimmed, "![") || strings.Contains(trimmed, "`") {
		trimmed = strings.TrimSpace(stripInlineMarkdown(trimmed))
	}
	if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		return path.Base(normPath)
	}
	return trimmed
}

func parseMarkdownLinkOrImageAt(input string, startBracket int) (label, dest string, nextIndex int, ok bool) {
	if startBracket < 0 || startBracket >= len(input) || input[startBracket] != '[' {
		return "", "", 0, false
	}
	pos := startBracket + 1
	depth := 1
	for pos < len(input) {
		ch := input[pos]
		if ch == '\\' && pos+1 < len(input) {
			pos += 2
			continue
		}
		if ch == '`' {
			ticks := 0
			for pos+ticks < len(input) && input[pos+ticks] == '`' {
				ticks++
			}
			closeTick := findClosingBackticksProto(input, pos+ticks, ticks)
			if closeTick >= 0 {
				pos = closeTick + ticks
			} else {
				pos += ticks
			}
			continue
		}
		if ch == '[' {
			depth++
		} else if ch == ']' {
			depth--
			if depth == 0 {
				break
			}
		}
		pos++
	}
	if depth != 0 || pos >= len(input) {
		return "", "", 0, false
	}
	labelEnd := pos
	if labelEnd+1 >= len(input) || input[labelEnd+1] != '(' {
		return "", "", 0, false
	}

	dStart := labelEnd + 2
	for dStart < len(input) && (input[dStart] == ' ' || input[dStart] == '\t') {
		dStart++
	}
	if dStart >= len(input) {
		return "", "", 0, false
	}

	if input[dStart] == '<' {
		closeGt := dStart + 1
		for closeGt < len(input) {
			if input[closeGt] == '\\' && closeGt+1 < len(input) {
				closeGt += 2
				continue
			}
			if input[closeGt] == '>' {
				break
			}
			if input[closeGt] == '\n' || input[closeGt] == '\r' {
				return "", "", 0, false
			}
			closeGt++
		}
		if closeGt >= len(input) || input[closeGt] != '>' {
			return "", "", 0, false
		}
		dest = strings.TrimSpace(input[dStart+1 : closeGt])
		p := skipOptionalLinkTitleAndClose(input, closeGt+1)
		if p < 0 {
			return "", "", 0, false
		}
		return input[startBracket+1 : labelEnd], dest, p, dest != ""
	}

	p := dStart
	parenDepth := 0
	for p < len(input) {
		ch := input[p]
		if ch == '\\' && p+1 < len(input) {
			p += 2
			continue
		}
		if ch == ' ' || ch == '\t' {
			break
		}
		if ch == '(' {
			parenDepth++
		} else if ch == ')' {
			if parenDepth == 0 {
				break
			}
			parenDepth--
		}
		p++
	}
	dest = strings.TrimSpace(input[dStart:p])
	if dest == "" {
		return "", "", 0, false
	}
	endPos := skipOptionalLinkTitleAndClose(input, p)
	if endPos < 0 {
		return "", "", 0, false
	}
	return input[startBracket+1 : labelEnd], dest, endPos, true
}

func skipOptionalLinkTitleAndClose(input string, pos int) int {
	wsStart := pos
	for pos < len(input) && (input[pos] == ' ' || input[pos] == '\t') {
		pos++
	}
	hadSpace := pos > wsStart
	if pos < len(input) && input[pos] == ')' {
		return pos + 1
	}
	if !hadSpace || pos >= len(input) {
		return -1
	}
	if input[pos] == '"' || input[pos] == '\'' {
		quote := input[pos]
		pos++
		closed := false
		for pos < len(input) {
			if input[pos] == '\\' && pos+1 < len(input) {
				pos += 2
				continue
			}
			if input[pos] == quote {
				pos++
				closed = true
				break
			}
			pos++
		}
		if !closed {
			return -1
		}
		for pos < len(input) && (input[pos] == ' ' || input[pos] == '\t') {
			pos++
		}
		if pos < len(input) && input[pos] == ')' {
			return pos + 1
		}
		return -1
	}
	// CommonMark paren-delimited link title: (Diagram Title)
	if input[pos] == '(' {
		pos++
		closed := false
		for pos < len(input) {
			if input[pos] == '\\' && pos+1 < len(input) {
				pos += 2
				continue
			}
			if input[pos] == '(' {
				return -1
			}
			if input[pos] == ')' {
				pos++
				closed = true
				break
			}
			pos++
		}
		if !closed {
			return -1
		}
		for pos < len(input) && (input[pos] == ' ' || input[pos] == '\t') {
			pos++
		}
		if pos < len(input) && input[pos] == ')' {
			return pos + 1
		}
	}
	return -1
}

func findClosingBackticksProto(input string, fromIndex, tickCount int) int {
	pos := fromIndex
	for pos < len(input) {
		if input[pos] == '`' {
			count := 0
			for pos+count < len(input) && input[pos+count] == '`' {
				count++
			}
			if count == tickCount {
				return pos
			}
			pos += count
			continue
		}
		pos++
	}
	return -1
}

func isBarePathBoundaryBefore(b byte) bool {
	switch b {
	case ' ', '\t', '(', '[', '{', '<', '"', '\'', ':', ',', ';', '=':
		return true
	default:
		// Non-ASCII UTF-8 bytes (e.g. CJK punctuation or characters before a path).
		return b >= 0x80
	}
}

func isWhitespaceASCII(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func isBareImageHardStopByte(b byte) bool {
	return b == '"' || b == '\'' || b == '`' || b == '<' || b == '>' || b == '[' || b == ']' || b == '|' || b == ';' || b == '\r' || b == '\n'
}

func isBareImageCJKStop(rest string) bool {
	return strings.HasPrefix(rest, "，") || strings.HasPrefix(rest, "。") ||
		strings.HasPrefix(rest, "；") || strings.HasPrefix(rest, "：") ||
		strings.HasPrefix(rest, "！") || strings.HasPrefix(rest, "？") ||
		strings.HasPrefix(rest, "（") || strings.HasPrefix(rest, "）") ||
		strings.HasPrefix(rest, "【") || strings.HasPrefix(rest, "】") ||
		strings.HasPrefix(rest, "、") || strings.HasPrefix(rest, "“") ||
		strings.HasPrefix(rest, "”")
}

// findMatchingBareParen returns the index of the ')' balancing line[openPos] == '(',
// stopping at hard path delimiters or CJK punctuation.
func findMatchingBareParen(line string, openPos int) int {
	if openPos >= len(line) || line[openPos] != '(' {
		return -1
	}
	depth := 1
	for j := openPos + 1; j < len(line); j++ {
		b := line[j]
		if isBareImageHardStopByte(b) {
			return -1
		}
		if b >= 0x80 && isBareImageCJKStop(line[j:]) {
			return -1
		}
		if b == '(' {
			depth++
		} else if b == ')' {
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func extractBareImageToken(line string, start int) (string, int) {
	p := start
	parenDepth := 0
	for p < len(line) {
		b := line[p]
		if isBareImageHardStopByte(b) {
			break
		}
		if b >= 0x80 && isBareImageCJKStop(line[p:]) {
			break
		}
		if b == ' ' {
			if parenDepth > 0 {
				p++
				continue
			}
			// Allow a space immediately before balanced "(...)" when the token does not
			// already end with an image extension and path characters continue right after ')'.
			if p+1 < len(line) && line[p+1] == '(' && !isInlineLinkImageExt(line[start:p]) {
				closeIdx := findMatchingBareParen(line, p+1)
				if closeIdx > p+1 && closeIdx+1 < len(line) {
					after := line[closeIdx+1]
					if !isWhitespaceASCII(after) && !isBareImageHardStopByte(after) && !(after >= 0x80 && isBareImageCJKStop(line[closeIdx+1:])) {
						p++
						continue
					}
				}
			}
			break
		}
		if isWhitespaceASCII(b) {
			break
		}
		if b == '(' {
			if findMatchingBareParen(line, p) < 0 {
				break
			}
			parenDepth++
			p++
			continue
		}
		if b == ')' {
			if parenDepth == 0 {
				break
			}
			parenDepth--
			p++
			continue
		}
		p++
	}
	token := strings.TrimRight(line[start:p], ".,:;!?")
	if token == "" {
		return "", p
	}
	return token, start + len(token)
}

func isImageASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isImageASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func hasDisallowedImageURIScheme(raw string) bool {
	colon := strings.IndexByte(raw, ':')
	if colon < 2 {
		return false
	}
	scheme := raw[:colon]
	if !isImageASCIIAlpha(scheme[0]) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		c := scheme[i]
		if !isImageASCIIAlpha(c) && !isImageASCIIDigit(c) && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	lower := strings.ToLower(scheme)
	if lower == "file" {
		return false
	}
	switch lower {
	case "http", "https", "mailto", "skein", "javascript", "data", "vbscript", "tel", "about", "blob", "ftp", "ftps", "ssh", "ws", "wss":
		return true
	}
	return strings.HasPrefix(raw[colon:], "://")
}

func safePercentDecodeImagePath(raw string) string {
	if !strings.ContainsRune(raw, '%') {
		return raw
	}
	if unescaped, err := url.PathUnescape(raw); err == nil {
		return unescaped
	}
	return raw
}

func fromHexByte(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

// safePercentDecodeNonFileURI decodes CommonMark URL percent-escapes commonly used in
// relative Markdown destinations (spaces %20, brackets/parens, hash, valid UTF-8 sequences)
// without mangling literal '%' filenames like sales_50%25.png or injecting path separators.
func safePercentDecodeNonFileURI(raw string) string {
	if !strings.ContainsRune(raw, '%') {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		if raw[i] == '%' && i+2 < len(raw) {
			hi, ok1 := fromHexByte(raw[i+1])
			lo, ok2 := fromHexByte(raw[i+2])
			if ok1 && ok2 {
				val := (hi << 4) | lo
				switch val {
				case ' ', '(', ')', '[', ']', '#', '+':
					b.WriteByte(val)
					i += 3
					continue
				}
				if val >= 0x80 {
					j := i
					var utf8Buf []byte
					for j+2 < len(raw) && raw[j] == '%' {
						h, okH := fromHexByte(raw[j+1])
						l, okL := fromHexByte(raw[j+2])
						if !okH || !okL {
							break
						}
						v := (h << 4) | l
						if v < 0x80 {
							break
						}
						utf8Buf = append(utf8Buf, v)
						j += 3
					}
					if len(utf8Buf) > 0 && utf8.Valid(utf8Buf) {
						b.Write(utf8Buf)
						i = j
						continue
					}
				}
			}
		}
		b.WriteByte(raw[i])
		i++
	}
	return b.String()
}
