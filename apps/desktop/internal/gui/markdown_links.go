package gui

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/xinghe98/skein/pkg/protocol"
)

// ParsedMarkdownFileLink holds normalized path, line/column target, and
// workspace/diff match metadata resolved from a Markdown link or inline code
// file reference.
type ParsedMarkdownFileLink struct {
	RawURL              string
	DecodedPath         string
	RelativePath        string
	FileName            string
	DisplayPath         string
	LineStart           int
	LineEnd             int
	Column              int
	MatchedDiffIdx      int
	MatchedWorktreePath string
}

// LineSuffix formats the 1-based line or line-range suffix ("", ":1618", or ":2768-2776").
func (p ParsedMarkdownFileLink) LineSuffix() string {
	if p.LineStart <= 0 {
		return ""
	}
	if p.LineEnd > p.LineStart {
		return fmt.Sprintf(":%d-%d", p.LineStart, p.LineEnd)
	}
	return fmt.Sprintf(":%d", p.LineStart)
}

// CopyTarget returns the canonical copyable path + line suffix.
func (p ParsedMarkdownFileLink) CopyTarget() string {
	base := p.DisplayPath
	if base == "" {
		base = p.DecodedPath
	}
	return base + p.LineSuffix()
}

// TooltipLabel returns the compact human-readable hover label for file links.
func (p ParsedMarkdownFileLink) TooltipLabel() string {
	return p.CopyTarget()
}

var recognizedMarkdownFileExtensions = map[string]bool{
	// Source languages
	".go": true, ".kt": true, ".kts": true, ".java": true, ".swift": true,
	".rs": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true,
	".mjs": true, ".cjs": true, ".py": true, ".pyi": true, ".rb": true,
	".c": true, ".h": true, ".cc": true, ".cpp": true, ".cxx": true,
	".hpp": true, ".hh": true, ".cs": true, ".php": true, ".lua": true,
	".zig": true, ".dart": true, ".scala": true, ".ex": true, ".exs": true,
	".erl": true, ".clj": true, ".hs": true, ".ml": true, ".mli": true,
	".r": true, ".jl": true, ".nim": true, ".v": true, ".sv": true,
	".s": true, ".asm": true, ".sql": true, ".graphql": true, ".gql": true,
	".proto": true, ".thrift": true, ".fbs": true, ".m": true, ".mm": true,
	// Shell, build, and infra
	".sh": true, ".bash": true, ".zsh": true, ".fish": true,
	".ps1": true, ".psm1": true, ".bat": true, ".cmd": true,
	".mk": true, ".cmake": true, ".gradle": true, ".bazel": true, ".bzl": true,
	".nix": true, ".tf": true, ".tfvars": true, ".hcl": true, ".dockerfile": true,
	// Web, UI, and Apple/Android resources
	".html": true, ".htm": true, ".css": true, ".scss": true, ".sass": true,
	".less": true, ".vue": true, ".svelte": true, ".astro": true,
	".xml": true, ".xaml": true, ".plist": true, ".storyboard": true,
	".xib": true, ".xcstrings": true, ".svg": true,
	// Data, config, and docs
	".json": true, ".jsonc": true, ".json5": true, ".yaml": true, ".yml": true,
	".toml": true, ".ini": true, ".cfg": true, ".conf": true, ".env": true,
	".properties": true, ".md": true, ".mdx": true, ".markdown": true,
	".txt": true, ".rst": true, ".adoc": true, ".csv": true, ".tsv": true,
	".lock": true, ".mod": true, ".sum": true, ".work": true,
	".patch": true, ".diff": true, ".log": true,
	".pbxproj": true, ".xcconfig": true, ".entitlements": true,
	".podfile": true, ".podspec": true, ".gemspec": true,
	// Office, documents, presentations, PDFs, media, and archives
	".xlsx": true, ".xls": true, ".xlsm": true, ".ods": true,
	".docx": true, ".doc": true, ".odt": true, ".rtf": true,
	".pptx": true, ".ppt": true, ".odp": true,
	".pdf": true,
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true,
	".mp3": true, ".mp4": true, ".zip": true,
}

var disallowedNonFileSchemes = map[string]bool{
	"http": true, "https": true, "mailto": true, "skein": true,
	"javascript": true, "data": true, "vbscript": true, "tel": true,
	"about": true, "blob": true, "ftp": true, "ftps": true,
	"ssh": true, "ws": true, "wss": true,
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func hasWindowsDrivePrefix(p string) bool {
	return len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' && (len(p) == 2 || p[2] == '/' || p[2] == '\\')
}

func isSlashAbsPath(p string) bool {
	return strings.HasPrefix(p, "/") || hasWindowsDrivePrefix(p)
}

func hasNonFileURIScheme(raw string) bool {
	colon := strings.IndexByte(raw, ':')
	if colon < 2 {
		// Single-letter prefix like "C:/..." is a Windows drive, never a URI scheme.
		return false
	}
	scheme := raw[:colon]
	if !isASCIIAlpha(scheme[0]) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		c := scheme[i]
		if !isASCIIAlpha(c) && !isASCIIDigit(c) && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	lower := strings.ToLower(scheme)
	if lower == "file" {
		return false
	}
	if disallowedNonFileSchemes[lower] {
		return true
	}
	// Reject any other explicit "scheme://..." URI.
	if strings.HasPrefix(raw[colon:], "://") {
		return true
	}
	return false
}

func safePercentDecode(raw string) string {
	if !strings.ContainsRune(raw, '%') {
		return raw
	}
	if unescaped, err := url.PathUnescape(raw); err == nil {
		return unescaped
	}
	// Fallback: decode valid %HH sequences while preserving stray '%' literals.
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '%' && i+2 < len(raw) {
			hi, ok1 := unhexByte(raw[i+1])
			lo, ok2 := unhexByte(raw[i+2])
			if ok1 && ok2 {
				out = append(out, hi<<4|lo)
				i += 2
				continue
			}
		}
		out = append(out, raw[i])
	}
	return string(out)
}

func unhexByte(b byte) (byte, bool) {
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

func parsePositiveInt(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if !isASCIIDigit(s[i]) {
			return 0, false
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// parseLineFragment parses line/range/column anchors such as:
// L1618, L2768-L2776, L2768-2776, L1618C5, L1618C5-L1620C12, 1618, 1618-1620, 1618:5.
func parseLineFragment(frag string) (lineStart, lineEnd, col int, ok bool) {
	frag = strings.TrimSpace(frag)
	if frag == "" {
		return 0, 0, 0, false
	}
	// Handle range form: <start>-<end>
	if left, right, hasDash := strings.Cut(frag, "-"); hasDash {
		ls, lc, lok := parseSingleLineAnchor(left)
		if !lok {
			return 0, 0, 0, false
		}
		le, _, rok := parseSingleLineAnchor(right)
		if !rok || le < ls {
			return 0, 0, 0, false
		}
		return ls, le, lc, true
	}
	ls, lc, lok := parseSingleLineAnchor(frag)
	if !lok {
		return 0, 0, 0, false
	}
	return ls, 0, lc, true
}

func parseSingleLineAnchor(token string) (line, col int, ok bool) {
	if token == "" {
		return 0, 0, false
	}
	s := token
	if s[0] == 'L' || s[0] == 'l' {
		s = s[1:]
	}
	if s == "" {
		return 0, 0, false
	}
	// Check for column marker: C5 / c5 / :5
	if idx := strings.IndexAny(s, "Cc:"); idx >= 0 {
		l, lok := parsePositiveInt(s[:idx])
		c, cok := parsePositiveInt(s[idx+1:])
		if !lok || !cok {
			return 0, 0, false
		}
		return l, c, true
	}
	l, lok := parsePositiveInt(s)
	if !lok {
		return 0, 0, false
	}
	return l, 0, true
}

// stripColonLineSuffix extracts trailing :line, :start-end, or :line:col suffixes
// strictly AFTER any Windows drive prefix ("C:/") and path separators.
func stripColonLineSuffix(p string) (base string, lineStart, lineEnd, col int, ok bool) {
	minIdx := 0
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		minIdx = 2
	}
	if lastSlash := strings.LastIndexByte(p, '/'); lastSlash >= minIdx {
		minIdx = lastSlash + 1
	}
	if minIdx >= len(p) {
		return p, 0, 0, 0, false
	}
	tail := p[minIdx:]
	firstColon := strings.IndexByte(tail, ':')
	if firstColon <= 0 {
		return p, 0, 0, 0, false
	}
	suffix := tail[firstColon+1:]
	if suffix == "" {
		return p, 0, 0, 0, false
	}
	// :line:col
	if lPart, cPart, hasSecond := strings.Cut(suffix, ":"); hasSecond {
		if strings.ContainsRune(cPart, ':') {
			return p, 0, 0, 0, false
		}
		ls, lok := parsePositiveInt(lPart)
		c, cok := parsePositiveInt(cPart)
		if !lok || !cok {
			return p, 0, 0, 0, false
		}
		return p[:minIdx+firstColon], ls, 0, c, true
	}
	// :start-end
	if lPart, ePart, hasDash := strings.Cut(suffix, "-"); hasDash {
		ls, lok := parsePositiveInt(lPart)
		le, eok := parsePositiveInt(ePart)
		if !lok || !eok || le < ls {
			return p, 0, 0, 0, false
		}
		return p[:minIdx+firstColon], ls, le, 0, true
	}
	// :line
	ls, lok := parsePositiveInt(suffix)
	if !lok {
		return p, 0, 0, 0, false
	}
	return p[:minIdx+firstColon], ls, 0, 0, true
}

func cleanSlashPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if p == "" {
		return ""
	}
	// Strip leading slash before Windows drive letter (e.g. "/C:/foo" -> "C:/foo").
	if len(p) >= 3 && p[0] == '/' && isASCIIAlpha(p[1]) && p[2] == ':' && (len(p) == 3 || p[3] == '/') {
		p = p[1:]
	}
	if hasWindowsDrivePrefix(p) {
		drive := p[:2]
		rest := p[2:]
		if rest == "" || rest == "/" {
			return drive + "/"
		}
		cleaned := path.Clean(rest)
		if !strings.HasPrefix(cleaned, "/") {
			cleaned = "/" + cleaned
		}
		return drive + cleaned
	}
	cleaned := path.Clean(p)
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func stripWorkspaceRootPrefix(cleanPath, root string) (string, bool) {
	cleanRoot := cleanSlashPath(root)
	if cleanRoot == "" || cleanPath == "" {
		return "", false
	}
	cleanRoot = strings.TrimRight(cleanRoot, "/")
	if cleanRoot == "" {
		return "", false
	}
	prefix := cleanRoot + "/"
	if len(cleanPath) <= len(prefix) {
		return "", false
	}
	caseFold := hasWindowsDrivePrefix(cleanRoot) || hasWindowsDrivePrefix(cleanPath)
	if caseFold {
		if strings.EqualFold(cleanPath[:len(prefix)], prefix) {
			return cleanPath[len(prefix):], true
		}
		return "", false
	}
	if strings.HasPrefix(cleanPath, prefix) {
		return cleanPath[len(prefix):], true
	}
	return "", false
}

func normalizeCandidatePath(raw string) string {
	c := cleanSlashPath(raw)
	c = strings.TrimPrefix(c, "./")
	return c
}

func hasPathSuffix(full, suffix string, fold bool) bool {
	if full == "" || suffix == "" || len(full) <= len(suffix) {
		return false
	}
	idx := len(full) - len(suffix)
	if full[idx-1] != '/' {
		return false
	}
	if fold {
		return strings.EqualFold(full[idx:], suffix)
	}
	return full[idx:] == suffix
}

// matchWorkspacePathIndex matches a parsed link against candidate repo-relative paths
// (diffPaths or worktreePaths) using exact normalized match, suffix "/rel" match,
// or unique basename match for bare filenames.
func matchWorkspacePathIndex(decoded, rel string, candidates []string) (int, string) {
	if len(candidates) == 0 {
		return -1, ""
	}
	relNorm := strings.TrimPrefix(rel, "./")
	if relNorm == "" && !isSlashAbsPath(decoded) && !strings.HasPrefix(decoded, "../") {
		relNorm = strings.TrimPrefix(decoded, "./")
	}

	normCands := make([]string, len(candidates))
	for i, raw := range candidates {
		normCands[i] = normalizeCandidatePath(raw)
	}

	// Tier 1: exact normalized match (case-sensitive first, then fold).
	for _, fold := range []bool{false, true} {
		for i, c := range normCands {
			if c == "" {
				continue
			}
			if relNorm != "" && ((fold && strings.EqualFold(c, relNorm)) || (!fold && c == relNorm)) {
				return i, c
			}
			if (fold && strings.EqualFold(c, decoded)) || (!fold && c == decoded) {
				return i, c
			}
		}
	}

	// Tier 2A: decoded/rel ends with "/<candidate>" (pick unique longest candidate).
	for _, fold := range []bool{false, true} {
		bestIdx, bestLen, ties := -1, 0, 0
		for i, c := range normCands {
			if c == "" {
				continue
			}
			if hasPathSuffix(decoded, c, fold) || (relNorm != "" && hasPathSuffix(relNorm, c, fold)) {
				switch {
				case len(c) > bestLen:
					bestIdx, bestLen, ties = i, len(c), 1
				case len(c) == bestLen:
					ties++
				}
			}
		}
		if bestIdx >= 0 && ties == 1 {
			return bestIdx, normCands[bestIdx]
		}
	}

	// Tier 2B / Tier 3: relative path or bare basename uniquely matches suffix "/<relNorm>" of a candidate.
	if relNorm != "" && !strings.HasPrefix(relNorm, "../") {
		for _, fold := range []bool{false, true} {
			matchedIdx, count := -1, 0
			for i, c := range normCands {
				if c == "" {
					continue
				}
				if hasPathSuffix(c, relNorm, fold) {
					matchedIdx = i
					count++
				}
			}
			if count == 1 {
				return matchedIdx, normCands[matchedIdx]
			}
		}
	}

	return -1, ""
}

func hasRecognizedFileExtension(fileName string) bool {
	if fileName == "" {
		return false
	}
	ext := strings.ToLower(path.Ext(fileName))
	if ext == "" || ext == "." {
		return false
	}
	return recognizedMarkdownFileExtensions[ext]
}

// ParseMarkdownFileLink parses a Markdown link destination into a structured
// local/workspace file reference, matching against active diff and worktree files.
func ParseMarkdownFileLink(dest, worktreeRoot, projectRoot string, diffPaths, worktreePaths []string) (ParsedMarkdownFileLink, bool) {
	raw := strings.TrimSpace(dest)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return ParsedMarkdownFileLink{}, false
	}
	if strings.ContainsAny(raw, "\r\n\x00") {
		return ParsedMarkdownFileLink{}, false
	}
	if hasNonFileURIScheme(raw) {
		return ParsedMarkdownFileLink{}, false
	}

	// Split off #fragment before decoding so literal %23 stays in path while #L1618 is extracted.
	pathPart, fragment, _ := strings.Cut(raw, "#")

	hasFileScheme := false
	lowerPath := strings.ToLower(pathPart)
	if strings.HasPrefix(lowerPath, "file://") {
		hasFileScheme = true
		rest := pathPart[len("file://"):]
		if qIdx := strings.IndexByte(rest, '?'); qIdx >= 0 {
			rest = rest[:qIdx]
		}
		// Strip optional localhost authority (file://localhost/...).
		if len(rest) >= len("localhost/") && strings.EqualFold(rest[:len("localhost/")], "localhost/") {
			rest = rest[len("localhost"):]
		}
		pathPart = safePercentDecode(rest)
	} else {
		if strings.HasPrefix(lowerPath, "file:") {
			// Malformed file: without //
			return ParsedMarkdownFileLink{}, false
		}
		pathPart = safePercentDecode(pathPart)
	}

	rawSlash := strings.ReplaceAll(strings.TrimSpace(pathPart), "\\", "/")
	if rawSlash == "" || rawSlash == "/" {
		return ParsedMarkdownFileLink{}, false
	}
	if hasFileScheme && len(rawSlash) >= 3 && rawSlash[0] == '/' && isASCIIAlpha(rawSlash[1]) && rawSlash[2] == ':' && (len(rawSlash) == 3 || rawSlash[3] == '/') {
		rawSlash = rawSlash[1:]
	}

	hasExplicitPathPrefix := strings.HasPrefix(rawSlash, "./") ||
		strings.HasPrefix(rawSlash, "../") ||
		strings.HasPrefix(rawSlash, "/") ||
		hasWindowsDrivePrefix(rawSlash)

	var lineStart, lineEnd, col int
	hasExplicitLineRef := false
	if ls, le, c, ok := parseLineFragment(fragment); ok {
		lineStart, lineEnd, col = ls, le, c
		hasExplicitLineRef = true
	}
	if stripped, ls, le, c, ok := stripColonLineSuffix(rawSlash); ok {
		rawSlash = stripped
		if !hasExplicitLineRef {
			lineStart, lineEnd, col = ls, le, c
			hasExplicitLineRef = true
		}
	}

	if strings.HasSuffix(rawSlash, "/") {
		return ParsedMarkdownFileLink{}, false
	}
	decoded := cleanSlashPath(rawSlash)
	if decoded == "" || decoded == "/" || (hasWindowsDrivePrefix(decoded) && len(decoded) <= 3) {
		return ParsedMarkdownFileLink{}, false
	}

	fileName := path.Base(decoded)
	if fileName == "" || fileName == "." || fileName == ".." || fileName == "/" {
		return ParsedMarkdownFileLink{}, false
	}

	rel := ""
	if r, ok := stripWorkspaceRootPrefix(decoded, worktreeRoot); ok {
		rel = r
	} else if r, ok := stripWorkspaceRootPrefix(decoded, projectRoot); ok {
		rel = r
	}

	matchedDiffIdx, matchedDiffPath := matchWorkspacePathIndex(decoded, rel, diffPaths)
	_, matchedWTPath := matchWorkspacePathIndex(decoded, rel, worktreePaths)

	if matchedDiffPath != "" && (rel == "" || (!strings.Contains(rel, "/") && strings.Contains(matchedDiffPath, "/"))) {
		rel = matchedDiffPath
	} else if matchedWTPath != "" && (rel == "" || (!strings.Contains(rel, "/") && strings.Contains(matchedWTPath, "/"))) {
		rel = matchedWTPath
	}
	if rel == "" && !isSlashAbsPath(decoded) && !strings.HasPrefix(decoded, "../") {
		rel = strings.TrimPrefix(decoded, "./")
	}

	if !hasFileScheme {
		matchedKnown := matchedDiffIdx >= 0 || matchedWTPath != ""
		hasSlash := strings.Contains(rawSlash, "/")
		hasExt := hasRecognizedFileExtension(fileName)
		accepted := matchedKnown ||
			hasExplicitPathPrefix ||
			(hasSlash && hasExt) ||
			(hasExt && hasExplicitLineRef)
		if !accepted {
			return ParsedMarkdownFileLink{}, false
		}
	}

	displayPath := rel
	if displayPath == "" {
		displayPath = decoded
	}

	return ParsedMarkdownFileLink{
		RawURL:              raw,
		DecodedPath:         decoded,
		RelativePath:        rel,
		FileName:            fileName,
		DisplayPath:         displayPath,
		LineStart:           lineStart,
		LineEnd:             lineEnd,
		Column:              col,
		MatchedDiffIdx:      matchedDiffIdx,
		MatchedWorktreePath: matchedWTPath,
	}, true
}

// ResolveInlineCodeFileLink strictly detects workspace or source file references
// inside inline code spans (e.g. `DiffReviewPane.kt:717-757`, `apps/desktop/internal/gui/app.go:42`,
// `ThreadTimelineScreen.kt#L1618`) and returns a canonical destination string.
func ResolveInlineCodeFileLink(code, worktreeRoot, projectRoot string, diffPaths, worktreePaths []string) (string, bool) {
	s := strings.TrimSpace(code)
	if s == "" || len(s) > 512 {
		return "", false
	}
	// Reject multi-line, whitespace, @mentions, -flags, #anchors, shell/code punctuation.
	if strings.ContainsAny(s, " \t\r\n\x00'\"`()*?|;=,&!<>[]{}") {
		return "", false
	}
	if strings.HasPrefix(s, "@") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "$") {
		return "", false
	}
	if hasNonFileURIScheme(s) {
		return "", false
	}
	// Reject slash commands like "/cmd", "/review", "/plan".
	if strings.HasPrefix(s, "/") && strings.Count(s, "/") == 1 && !hasRecognizedFileExtension(path.Base(s)) {
		return "", false
	}

	parsed, ok := ParseMarkdownFileLink(s, worktreeRoot, projectRoot, diffPaths, worktreePaths)
	if !ok {
		return "", false
	}

	matchedKnown := parsed.MatchedDiffIdx >= 0 || parsed.MatchedWorktreePath != ""
	hasExt := hasRecognizedFileExtension(parsed.FileName)
	hasLine := parsed.LineStart > 0
	hasPathSep := strings.ContainsAny(s, "/\\")
	if strings.HasPrefix(s, "/") && strings.Count(s, "/") == 1 {
		// A single leading slash (e.g. "/foo.go") is ambiguous with slash-commands/routes unless matched.
		hasPathSep = false
	}

	if !matchedKnown && !(hasExt && (hasLine || hasPathSep)) {
		return "", false
	}

	base := parsed.RelativePath
	if base == "" {
		base = parsed.DecodedPath
	}
	switch {
	case parsed.LineStart > 0 && parsed.LineEnd > parsed.LineStart:
		return fmt.Sprintf("%s#L%d-L%d", base, parsed.LineStart, parsed.LineEnd), true
	case parsed.LineStart > 0 && parsed.Column > 0:
		return fmt.Sprintf("%s#L%dC%d", base, parsed.LineStart, parsed.Column), true
	case parsed.LineStart > 0:
		return fmt.Sprintf("%s#L%d", base, parsed.LineStart), true
	default:
		return base, true
	}
}

// configureMarkdownOptions wires Skein Markdown theme tokens, unified code
// block framing, link styling, click handling, inline-code file linking,
// context menus, and clean hover previews for both primary chat responses
// (app.mdOpts) and expanded reasoning blocks (app.thoughtMdOpts).
func (app *App) configureMarkdownOptions() {
	if app == nil {
		return
	}
	if app.mdOpts.Reveal == nil {
		app.mdOpts.Reveal = &markdown.Reveal{Unit: markdown.ByWord}
	}
	if app.mdOpts.Theme == nil {
		app.mdOpts.Theme = &markdown.Theme{}
	}
	app.mdOpts.Theme.LinkWeight = s.Medium

	if app.thoughtMdOpts.Reveal == nil {
		app.thoughtMdOpts.Reveal = &markdown.Reveal{Unit: markdown.ByWord}
	}
	if app.thoughtMdOpts.Theme == nil {
		app.thoughtMdOpts.Theme = &markdown.Theme{}
	}
	app.thoughtMdOpts.Theme.LinkWeight = s.Medium

	app.syncMarkdownThemes()

	onLink := func(dest string) { app.handleMarkdownLink(dest) }
	codeLink := func(code string) (string, bool) { return app.resolveMarkdownCodeLink(code) }
	linkMenu := func(m *ui.Menu, dest string) { app.buildMarkdownLinkMenu(m, dest) }
	preview := func(dest string) func(tip ui.Element) { return app.buildMarkdownLinkPreview(dest) }
	codeBlock := func(b *markdown.CodeBlockView) { app.renderUnifiedCodeBlock(b) }
	loadImg := func(rawURL string) (ui.ImageSource, error) { return app.loadMarkdownImage(rawURL) }
	customBlock := func(d *parser.Document, i int) bool { return app.renderMarkdownCustomBlock(d, i) }

	app.mdOpts.OnLink = onLink
	app.mdOpts.CodeLink = codeLink
	app.mdOpts.LinkMenu = linkMenu
	app.mdOpts.Preview = preview
	app.mdOpts.CodeBlock = codeBlock
	app.mdOpts.LoadImage = loadImg
	app.mdOpts.Block = customBlock

	app.thoughtMdOpts.OnLink = onLink
	app.thoughtMdOpts.CodeLink = codeLink
	app.thoughtMdOpts.LinkMenu = linkMenu
	app.thoughtMdOpts.Preview = preview
	app.thoughtMdOpts.CodeBlock = codeBlock
	app.thoughtMdOpts.LoadImage = loadImg

	app.mdTableInnerOpts.Theme = app.mdOpts.Theme
	app.mdTableInnerOpts.OnLink = onLink
	app.mdTableInnerOpts.CodeLink = codeLink
	app.mdTableInnerOpts.LinkMenu = linkMenu
	app.mdTableInnerOpts.Preview = preview
	app.mdTableInnerOpts.LoadImage = loadImg
	app.mdTableInnerOpts.ShareSelection = true

	app.mdPreviewOpts.Theme = app.mdOpts.Theme
	app.mdPreviewOpts.OnLink = onLink
	app.mdPreviewOpts.CodeLink = codeLink
	app.mdPreviewOpts.LinkMenu = linkMenu
	app.mdPreviewOpts.Preview = preview
	app.mdPreviewOpts.CodeBlock = codeBlock
	app.mdPreviewOpts.LoadImage = loadImg
}

func (app *App) markdownLinkContext() (worktreeRoot, projectRoot string, diffPaths, worktreePaths []string) {
	th := app.activeThread()
	if th != nil {
		worktreeRoot = strings.TrimSpace(th.WorktreePath)
		if worktreeRoot == "" && th.SourceContext != nil {
			worktreeRoot = strings.TrimSpace(th.SourceContext.WorktreePath)
		}
		if th.SourceContext != nil {
			projectRoot = strings.TrimSpace(th.SourceContext.RepoRoot)
		}
	}
	if pg := app.activeProject(); pg != nil && strings.TrimSpace(pg.RootPath) != "" {
		projectRoot = strings.TrimSpace(pg.RootPath)
	}
	if len(app.diffFiles) > 0 {
		diffPaths = make([]string, len(app.diffFiles))
		for i, df := range app.diffFiles {
			diffPaths[i] = df.Path
		}
	}
	if app.pool != nil {
		if _, projID, _, cacheKey, ok := app.composerFileScope(th); ok {
			snap := app.pool.Snapshot()
			seen := make(map[string]bool)
			appendUnique := func(list []string) {
				for _, fp := range list {
					if fp == "" || seen[fp] {
						continue
					}
					seen[fp] = true
					worktreePaths = append(worktreePaths, fp)
				}
			}
			appendUnique(snap.WorktreeFiles[cacheKey])
			if projID != "" && cacheKey != "project:"+projID {
				appendUnique(snap.WorktreeFiles["project:"+projID])
			}
		}
	}
	return worktreeRoot, projectRoot, diffPaths, worktreePaths
}

func (app *App) parseMarkdownFileLinkForActiveContext(dest string) (ParsedMarkdownFileLink, bool) {
	wtRoot, projRoot, diffPaths, wtPaths := app.markdownLinkContext()
	return ParseMarkdownFileLink(dest, wtRoot, projRoot, diffPaths, wtPaths)
}

func (app *App) resolveMarkdownCodeLink(code string) (string, bool) {
	wtRoot, projRoot, diffPaths, wtPaths := app.markdownLinkContext()
	return ResolveInlineCodeFileLink(code, wtRoot, projRoot, diffPaths, wtPaths)
}

func (app *App) openExternalURL(dest string) {
	if !ui.SafeToOpen(dest) {
		return
	}
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		c.OpenURL(dest)
	}
}

func (app *App) openDiffFileFromMarkdownLink(idx int) {
	if idx < 0 || idx >= len(app.diffFiles) {
		return
	}
	app.rightPanelOpen = true
	app.rightTab = rightTabDiff
	app.activeHunkIdx = 0
	app.ensureActiveDiffPatchParsedOnly()
	if len(app.parsedPatches) > 0 {
		app.selectDiffFile(idx)
	} else {
		app.activeFileIdx = idx
	}
	app.notifyDiff()
	app.notifyShell()
}

func (app *App) canOpenLocalFile(parsed ParsedMarkdownFileLink) (string, bool) {
	wtRoot, projRoot, _, _ := app.markdownLinkContext()

	var candidate string
	switch {
	case isSlashAbsPath(parsed.DecodedPath):
		candidate = filepath.FromSlash(parsed.DecodedPath)
	case parsed.RelativePath != "":
		relNative := filepath.FromSlash(parsed.RelativePath)
		switch {
		case wtRoot != "":
			candidate = filepath.Join(filepath.FromSlash(wtRoot), relNative)
		case projRoot != "":
			candidate = filepath.Join(filepath.FromSlash(projRoot), relNative)
		default:
			candidate = relNative
		}
	default:
		candidate = filepath.FromSlash(parsed.DecodedPath)
	}
	if strings.TrimSpace(candidate) == "" {
		return "", false
	}

	// Explicit host state wins: remote SSH/WSS/Relay hosts cannot launch a local editor on remote paths.
	if hs, ok := app.activeHostState(); ok {
		if !isLocalHostState(hs) {
			return "", false
		}
		return candidate, true
	}

	th := app.activeThread()
	if th == nil || th.HostID == "" || th.HostID == "host-local" || strings.EqualFold(th.HostCapsule, "local") {
		return candidate, true
	}

	// Offline/smoke thread without hostMap entry: allow opening when the resolved path exists locally
	// or an explicit test editor launcher is wired with a native absolute path.
	if _, err := os.Stat(candidate); err == nil {
		return candidate, true
	}
	if app.editorLauncher != nil && filepath.IsAbs(candidate) {
		return candidate, true
	}
	return "", false
}

func (app *App) openMarkdownFileInEditor(parsed ParsedMarkdownFileLink, targetPath string) {
	if err := app.OpenInEditor(targetPath, max(1, parsed.LineStart)); err != nil {
		app.showToastError(app.msgs().MarkdownLinkOpenEditorFailed(parsed.DisplayPath, err.Error()))
	}
}

func (app *App) copyMarkdownLinkTarget(target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	app.writeClipboardText(target)
	app.showToast(app.msgs().MarkdownLinkCopiedToast(target), false)
}

func (app *App) handleMarkdownLink(dest string) {
	dest = strings.TrimSpace(dest)
	if dest == "" || strings.HasPrefix(dest, "#") {
		return
	}
	if strings.HasPrefix(strings.ToLower(dest), "skein://") {
		u, err := url.Parse(dest)
		if err == nil && strings.EqualFold(u.Host, "session") {
			sessionID := strings.TrimPrefix(u.Path, "/")
			if id, _, _ := strings.Cut(sessionID, "/"); id != "" {
				sessionID = id
			}
			sessionID = strings.TrimSpace(sessionID)
			for _, th := range app.flatThreads {
				if th != nil && th.ID == sessionID {
					app.selectActiveThread(th)
					return
				}
			}
		}
		return
	}
	if ui.SafeToOpen(dest) {
		app.openExternalURL(dest)
		return
	}
	parsed, ok := app.parseMarkdownFileLinkForActiveContext(dest)
	if !ok {
		return
	}
	targetRel := parsed.RelativePath
	if targetRel == "" {
		targetRel = parsed.DecodedPath
	}
	isPreviewableOffice := protocol.IsPreviewableTableExt(targetRel) ||
		protocol.IsPreviewableImageExt(targetRel) ||
		(protocol.IsPreviewableDocExt(targetRel) && protocol.IsSystemOpenPreferredExt(targetRel))
	if isPreviewableOffice {
		app.openArtifactPreview(targetRel, protocol.ClassifyArtifactCategory(targetRel))
		return
	}
	if protocol.IsSystemOpenPreferredExt(targetRel) {
		if localPath, canOpen := app.canOpenLocalFile(parsed); canOpen {
			if err := app.openPathWithSystemApp(localPath); err != nil {
				app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(parsed.DisplayPath, err.Error()))
			}
			return
		}
		if app.pool != nil {
			app.openWorkspaceFileWithSystemApp(targetRel)
			return
		}
	}
	if parsed.MatchedDiffIdx >= 0 && parsed.MatchedDiffIdx < len(app.diffFiles) {
		app.openDiffFileFromMarkdownLink(parsed.MatchedDiffIdx)
		return
	}
	if localPath, canOpen := app.canOpenLocalFile(parsed); canOpen {
		app.openMarkdownFileInEditor(parsed, localPath)
		return
	}
	app.copyMarkdownLinkTarget(parsed.CopyTarget())
}

func (app *App) buildMarkdownLinkMenu(menu *ui.Menu, dest string) {
	if menu == nil {
		return
	}
	dest = strings.TrimSpace(dest)
	if dest == "" || strings.HasPrefix(dest, "#") {
		return
	}
	m := app.msgs()

	if parsed, ok := app.parseMarkdownFileLinkForActiveContext(dest); ok {
		targetRel := parsed.RelativePath
		if targetRel == "" {
			targetRel = parsed.DecodedPath
		}
		canPreview := protocol.IsPreviewableTableExt(targetRel) ||
			protocol.IsPreviewableDocExt(targetRel) ||
			protocol.IsPreviewableImageExt(targetRel)
		if canPreview {
			cat := protocol.ClassifyArtifactCategory(targetRel)
			menu.Item(m.MarkdownLinkPreviewInSkein()).OnClick(func() {
				app.openArtifactPreview(targetRel, cat)
			})
		}
		if parsed.MatchedDiffIdx >= 0 && parsed.MatchedDiffIdx < len(app.diffFiles) {
			diffIdx := parsed.MatchedDiffIdx
			menu.Item(m.MarkdownLinkOpenDiff()).OnClick(func() {
				app.openDiffFileFromMarkdownLink(diffIdx)
			})
		}
		localPath, canOpen := app.canOpenLocalFile(parsed)
		if canOpen {
			menu.Item(m.MarkdownLinkOpenSystemApp()).OnClick(func() {
				if err := app.openPathWithSystemApp(localPath); err != nil {
					app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(parsed.DisplayPath, err.Error()))
				}
			})
			menu.Item(m.MarkdownLinkRevealInFolder()).OnClick(func() {
				if err := app.revealPathInFileManager(localPath); err != nil {
					app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(parsed.DisplayPath, err.Error()))
				}
			})
			menu.Item(m.MarkdownLinkOpenEditor(app.EditorDisplayName())).OnClick(func() {
				app.openMarkdownFileInEditor(parsed, localPath)
			})
		} else if app.pool != nil {
			menu.Item(m.MarkdownLinkOpenSystemApp()).OnClick(func() {
				app.openWorkspaceFileWithSystemApp(targetRel)
			})
		}
		if canOpen || app.pool != nil {
			menu.Item(m.MarkdownLinkSaveCopy()).OnClick(func() {
				app.saveWorkspaceFileCopy(targetRel)
			})
		}
		copyTarget := parsed.CopyTarget()
		menu.Item(m.MarkdownLinkCopyPath()).OnClick(func() {
			app.copyMarkdownLinkTarget(copyTarget)
		})
		menu.Separator()
		menu.EditItems()
		return
	}

	if ui.SafeToOpen(dest) {
		menu.Item(m.MarkdownLinkOpenBrowser()).OnClick(func() {
			app.openExternalURL(dest)
		})
		menu.Item(m.MarkdownLinkCopyUrl()).OnClick(func() {
			app.copyMarkdownLinkTarget(dest)
		})
		menu.Separator()
		menu.EditItems()
	}
}

func (app *App) buildMarkdownLinkPreview(dest string) func(tip ui.Element) {
	parsed, ok := app.parseMarkdownFileLinkForActiveContext(dest)
	if !ok {
		return nil
	}
	label := parsed.TooltipLabel()
	if label == "" {
		return nil
	}
	return func(tip ui.Element) {
		spec := app.currentTheme()
		tip.Style(
			s.MaxWidth(440),
			s.Padding(Space1, Space2),
			s.Radius(RadiusMD),
			s.Background(spec.Tokens.PopoverBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
			s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: spec.Tokens.ComposerShadow}),
		)
		ui.Text(label).Style(
			s.Font("monospace"),
			s.FontSize(11),
			s.TextColor(s.Palette.TextMuted),
		)
	}
}
