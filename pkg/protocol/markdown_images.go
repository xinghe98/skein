package protocol

import (
	"net/url"
	"path"
	"strings"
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
// and percent-encoding, returning a clean slash-separated path.
// External non-file URI schemes (http://, https://, data:, javascript:, etc.) return ("", false).
func NormalizeImageReferenceURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return "", false
	}
	if strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") && len(s) >= 2 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" || strings.HasPrefix(s, "#") {
		return "", false
	}
	if hasDisallowedImageURIScheme(s) {
		return "", false
	}

	// Strip optional #fragment and ?query before percent-decoding.
	if idx := strings.IndexAny(s, "?#"); idx >= 0 {
		s = s[:idx]
	}

	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "file://") {
		rest := s[len("file://"):]
		if len(rest) >= len("localhost/") && strings.EqualFold(rest[:len("localhost/")], "localhost/") {
			rest = rest[len("localhost"):]
		}
		s = safePercentDecodeImagePath(rest)
	} else if strings.HasPrefix(lower, "file:") {
		return "", false
	} else {
		s = safePercentDecodeImagePath(s)
	}

	s = strings.ReplaceAll(strings.TrimSpace(s), `\`, "/")
	if s == "" || s == "/" {
		return "", false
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
// block body in document order.
func ExtractCarouselImages(body string) []MarkdownImageRef {
	if strings.TrimSpace(body) == "" || !strings.Contains(body, "![") {
		return nil
	}
	lines := splitNormalizedLines(body)
	var out []MarkdownImageRef
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "<!--") {
			continue
		}
		pos := 0
		for pos < len(trimmed) {
			idx := strings.Index(trimmed[pos:], "![")
			if idx < 0 {
				break
			}
			start := pos + idx
			label, dest, nextPos, ok := parseMarkdownLinkOrImageAt(trimmed, start+1)
			if !ok {
				pos = start + 2
				continue
			}
			norm, normOK := NormalizeImageReferenceURL(dest)
			if normOK {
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
	}
	return out
}

// ExtractMarkdownImageRefs extracts local/workspace image references from md in
// document order while skipping normal fenced code blocks (except ````carousel)
// and strictly ignoring external http(s)/data URLs.
//
// Recognized forms:
//   - Explicit Markdown images: ![alt](dest) (standalone, mixed prose, lists, quotes, tables, carousel)
//   - Clickable Markdown image links: [label](dest.png) / [label](file:///.../dest.jpg)
//   - Angle-bracket file autolinks: <file:///.../dest.png>
//   - Inline code spans referencing image files: `design/logo/a.png`
//   - Bare file:// or local absolute image paths in prose: C:\...\illus.jpg, /Users/.../illus.png
//
// Duplicates are merged by normalized path; if any occurrence is Standalone or
// Explicit, the merged record preserves those flags so message-level galleries
// never duplicate images already rendered in-place.
func ExtractMarkdownImageRefs(md string) []MarkdownImageRef {
	if !mightContainMarkdownImageRef(md) {
		return nil
	}

	lines := splitNormalizedLines(md)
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

	inFence := false
	inCarousel := false
	var fenceChar byte
	fenceLen := 0

	for _, line := range lines {
		if fc, fl, ok := parseFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				info := fenceInfoString(line, fc, fl)
				inCarousel = IsCarouselFenceInfo(info)
				continue
			}
			if fc == fenceChar && fl >= fenceLen && strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(fc))) == "" {
				inFence = false
				inCarousel = false
				fenceChar = 0
				fenceLen = 0
				continue
			}
		}

		if inFence {
			if inCarousel {
				for _, r := range ExtractCarouselImages(line) {
					addRef(r)
				}
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		// Strip optional leading blockquote markers for standalone-image detection.
		unquoted := trimmed
		for strings.HasPrefix(unquoted, ">") {
			unquoted = strings.TrimSpace(strings.TrimPrefix(unquoted, ">"))
		}
		if unquoted == "" {
			continue
		}

		// Fast check for standalone image-only lines (one or more ![alt](dest) tokens).
		if standaloneImgs, ok := parseStandaloneImageLine(unquoted); ok {
			for _, r := range standaloneImgs {
				addRef(r)
			}
			continue
		}

		scanInlineImageRefs(unquoted, addRef)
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
	if len(md) < 5 {
		return false
	}
	if strings.Contains(md, "![") {
		return true
	}
	lower := strings.ToLower(md)
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".svg"} {
		if strings.Contains(lower, ext) {
			return true
		}
	}
	return false
}

func isInlineLinkImageExt(p string) bool {
	if IsPreviewableImageExt(p) {
		return true
	}
	return normalizedFileExt(p) == ".svg"
}

func imageRefDedupKey(normPath string) string {
	cleaned := strings.TrimPrefix(normPath, "./")
	if len(cleaned) >= 2 && isImageASCIIAlpha(cleaned[0]) && cleaned[1] == ':' {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func fenceInfoString(line string, fenceChar byte, fenceLen int) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(trimmed) < fenceLen {
		return ""
	}
	return strings.TrimSpace(trimmed[fenceLen:])
}

func parseStandaloneImageLine(trimmed string) ([]MarkdownImageRef, bool) {
	if !strings.HasPrefix(trimmed, "![") {
		return nil, false
	}
	var out []MarkdownImageRef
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
	return out, len(out) > 0
}

func scanInlineImageRefs(line string, emit func(MarkdownImageRef)) {
	i := 0
	for i < len(line) {
		ch := line[i]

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
					if norm, ok := NormalizeImageReferenceURL(code); ok && isInlineLinkImageExt(norm) {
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

		// 3. Markdown link: [label](dest)
		if ch == '[' {
			if label, dest, nextPos, ok := parseMarkdownLinkOrImageAt(line, i); ok {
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
		}

		i++
	}
}

func isCandidateInlineCodeImage(code string) bool {
	if code == "" || len(code) > 512 {
		return false
	}
	if strings.HasPrefix(code, "@") || strings.HasPrefix(code, "-") || strings.HasPrefix(code, "#") || strings.HasPrefix(code, "$") {
		return false
	}
	if strings.ContainsAny(code, " \t\r\n\x00'\"`()*?|;=,&!<>[]{}") {
		return false
	}
	return true
}

func cleanImageLinkLabel(rawLabel, normPath string) string {
	trimmed := strings.TrimSpace(rawLabel)
	if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		return path.Base(normPath)
	}
	if strings.HasPrefix(trimmed, "`") && strings.HasSuffix(trimmed, "`") && len(trimmed) >= 2 {
		trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	if trimmed == "" {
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
	for pos < len(input) && (input[pos] == ' ' || input[pos] == '\t') {
		pos++
	}
	if pos < len(input) && input[pos] == ')' {
		return pos + 1
	}
	if pos < len(input) && (input[pos] == '"' || input[pos] == '\'') {
		quote := input[pos]
		pos++
		for pos < len(input) {
			if input[pos] == '\\' && pos+1 < len(input) {
				pos += 2
				continue
			}
			if input[pos] == quote {
				pos++
				break
			}
			pos++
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

func extractBareImageToken(line string, start int) (string, int) {
	p := start
	for p < len(line) {
		b := line[p]
		if isWhitespaceASCII(b) {
			break
		}
		if b == '"' || b == '\'' || b == '`' || b == '<' || b == '>' || b == '[' || b == ']' || b == '(' || b == ')' || b == '|' || b == ';' {
			break
		}
		// Stop at common CJK punctuation UTF-8 lead bytes (e.g. ，。；：！？（）【】、).
		if b >= 0x80 {
			rest := line[p:]
			if strings.HasPrefix(rest, "，") || strings.HasPrefix(rest, "。") ||
				strings.HasPrefix(rest, "；") || strings.HasPrefix(rest, "：") ||
				strings.HasPrefix(rest, "！") || strings.HasPrefix(rest, "？") ||
				strings.HasPrefix(rest, "（") || strings.HasPrefix(rest, "）") ||
				strings.HasPrefix(rest, "【") || strings.HasPrefix(rest, "】") ||
				strings.HasPrefix(rest, "、") || strings.HasPrefix(rest, "“") ||
				strings.HasPrefix(rest, "”") {
				break
			}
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
