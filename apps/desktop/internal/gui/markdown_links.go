package gui

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"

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

var knownBareMarkdownFilenames = map[string]bool{
	"makefile": true, "gnumakefile": true, "dockerfile": true, "containerfile": true,
	"readme": true, "license": true, "licence": true, "notice": true,
	"changelog": true, "authors": true, "codeowners": true, "owners": true,
	"copying": true, "patents": true, "install": true, "todo": true,
	"justfile": true, "rakefile": true, "gemfile": true, "podfile": true,
	"procfile": true, "vagrantfile": true, "brewfile": true, "jenkinsfile": true,
	"taskfile": true, "earthfile": true, "tiltfile": true, "sconstruct": true,
	"build": true, "workspace": true,
	".gitignore": true, ".gitattributes": true, ".gitmodules": true,
	".dockerignore": true, ".editorconfig": true, ".npmrc": true,
	".prettierrc": true, ".eslintrc": true,
}

const (
	markdownCodeLinkMaxBytes = 260
	markdownCodeLinkCacheCap = 2048
)

type cachedCodeLinkResult struct {
	dest string
	ok   bool
}

type workspacePathEntry struct {
	idx  int
	norm string
}

// workspacePathLookupIndex pre-normalizes candidate repo-relative paths once so
// exact, suffix, and unique-basename lookups run in O(1) without rescanning the
// full worktree file list on every inline code span.
type workspacePathLookupIndex struct {
	normCands   []string
	exactNorm   map[string]int
	exactLower  map[string]int
	byBase      map[string][]workspacePathEntry
	byBaseLower map[string][]workspacePathEntry
}

func buildWorkspacePathLookupIndex(candidates []string) workspacePathLookupIndex {
	if len(candidates) == 0 {
		return workspacePathLookupIndex{}
	}
	ix := workspacePathLookupIndex{
		normCands:   make([]string, len(candidates)),
		exactNorm:   make(map[string]int, len(candidates)),
		exactLower:  make(map[string]int, len(candidates)),
		byBase:      make(map[string][]workspacePathEntry, len(candidates)),
		byBaseLower: make(map[string][]workspacePathEntry, len(candidates)),
	}
	for i, raw := range candidates {
		c := normalizeCandidatePath(raw)
		ix.normCands[i] = c
		if c == "" {
			continue
		}
		if _, exists := ix.exactNorm[c]; !exists {
			ix.exactNorm[c] = i
		}
		lower := strings.ToLower(c)
		if _, exists := ix.exactLower[lower]; !exists {
			ix.exactLower[lower] = i
		}
		base := path.Base(c)
		if base != "" && base != "." && base != "/" {
			entry := workspacePathEntry{idx: i, norm: c}
			ix.byBase[base] = append(ix.byBase[base], entry)
			baseLower := strings.ToLower(base)
			ix.byBaseLower[baseLower] = append(ix.byBaseLower[baseLower], entry)
		}
	}
	return ix
}

func (ix *workspacePathLookupIndex) match(decoded, rel string) (int, string) {
	if ix == nil || len(ix.normCands) == 0 {
		return -1, ""
	}
	relNorm := strings.TrimPrefix(rel, "./")
	if relNorm == "" && !isSlashAbsPath(decoded) && !strings.HasPrefix(decoded, "../") {
		relNorm = strings.TrimPrefix(decoded, "./")
	}

	// Tier 1: exact normalized match (case-sensitive first, then case-folded).
	bestExact := -1
	if relNorm != "" {
		if idx, ok := ix.exactNorm[relNorm]; ok {
			bestExact = idx
		}
	}
	if idx, ok := ix.exactNorm[decoded]; ok && (bestExact < 0 || idx < bestExact) {
		bestExact = idx
	}
	if bestExact >= 0 {
		return bestExact, ix.normCands[bestExact]
	}

	bestFold := -1
	if relNorm != "" {
		if idx, ok := ix.exactLower[strings.ToLower(relNorm)]; ok {
			bestFold = idx
		}
	}
	if idx, ok := ix.exactLower[strings.ToLower(decoded)]; ok && (bestFold < 0 || idx < bestFold) {
		bestFold = idx
	}
	if bestFold >= 0 {
		return bestFold, ix.normCands[bestFold]
	}

	// Tier 2A: decoded/rel ends with "/<candidate>" (pick unique longest candidate).
	// Since decoded/rel ends with "/<c>", path.Base(c) must match path.Base(decoded) or path.Base(relNorm).
	decBase := path.Base(decoded)
	relBase := ""
	if relNorm != "" {
		relBase = path.Base(relNorm)
	}
	checkTier2A := func(fold bool) (int, string, bool) {
		var lists [2][]workspacePathEntry
		listCount := 0
		if fold {
			dl := strings.ToLower(decBase)
			if e := ix.byBaseLower[dl]; len(e) > 0 {
				lists[listCount] = e
				listCount++
			}
			if relBase != "" {
				rl := strings.ToLower(relBase)
				if rl != dl {
					if e := ix.byBaseLower[rl]; len(e) > 0 {
						lists[listCount] = e
						listCount++
					}
				}
			}
		} else {
			if e := ix.byBase[decBase]; len(e) > 0 {
				lists[listCount] = e
				listCount++
			}
			if relBase != "" && relBase != decBase {
				if e := ix.byBase[relBase]; len(e) > 0 {
					lists[listCount] = e
					listCount++
				}
			}
		}
		bestIdx, bestLen, ties := -1, 0, 0
		for li := 0; li < listCount; li++ {
			for _, e := range lists[li] {
				if hasPathSuffix(decoded, e.norm, fold) || (relNorm != "" && hasPathSuffix(relNorm, e.norm, fold)) {
					switch {
					case len(e.norm) > bestLen:
						bestIdx, bestLen, ties = e.idx, len(e.norm), 1
					case len(e.norm) == bestLen && e.idx != bestIdx:
						ties++
					}
				}
			}
		}
		if bestIdx >= 0 && ties == 1 {
			return bestIdx, ix.normCands[bestIdx], true
		}
		return -1, "", false
	}
	if idx, norm, ok := checkTier2A(false); ok {
		return idx, norm
	}
	if idx, norm, ok := checkTier2A(true); ok {
		return idx, norm
	}

	// Tier 2B / Tier 3: relative path or bare basename uniquely matches suffix "/<relNorm>" of a candidate.
	// Since candidate ends with "/<relNorm>", path.Base(candidate) must match path.Base(relNorm).
	if relNorm != "" && !strings.HasPrefix(relNorm, "../") && relBase != "" && relBase != "." && relBase != "/" {
		if entries := ix.byBase[relBase]; len(entries) > 0 {
			matchedIdx, count := -1, 0
			for _, e := range entries {
				if hasPathSuffix(e.norm, relNorm, false) {
					matchedIdx = e.idx
					count++
				}
			}
			if count == 1 {
				return matchedIdx, ix.normCands[matchedIdx]
			}
		}
		if entries := ix.byBaseLower[strings.ToLower(relBase)]; len(entries) > 0 {
			matchedIdx, count := -1, 0
			for _, e := range entries {
				if hasPathSuffix(e.norm, relNorm, true) {
					matchedIdx = e.idx
					count++
				}
			}
			if count == 1 {
				return matchedIdx, ix.normCands[matchedIdx]
			}
		}
	}

	return -1, ""
}

// markdownLinkIndex caches normalized workspace/diff lookup tables and memoized
// inline-code link resolutions for the active thread scope.
type markdownLinkIndex struct {
	isGit            bool
	worktreeRoot     string
	projectRoot      string
	cacheKey         string
	projID           string
	diffFilesRev     uint64
	worktreeFilesRev uint64
	diffFilesLen     int
	diffFirstPath    string
	diffLastPath     string

	diffPaths     []string
	worktreePaths []string
	diffIdx       workspacePathLookupIndex
	wtIdx         workspacePathLookupIndex
	codeCache     map[string]cachedCodeLinkResult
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
	return parseMarkdownFileLinkCore(
		dest,
		worktreeRoot,
		projectRoot,
		func(decoded, rel string) (int, string) {
			return matchWorkspacePathIndex(decoded, rel, diffPaths)
		},
		func(decoded, rel string) (int, string) {
			return matchWorkspacePathIndex(decoded, rel, worktreePaths)
		},
	)
}

func parseMarkdownFileLinkCore(
	dest, worktreeRoot, projectRoot string,
	matchDiff, matchWT func(decoded, rel string) (int, string),
) (ParsedMarkdownFileLink, bool) {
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

	matchedDiffIdx, matchedDiffPath := -1, ""
	if matchDiff != nil {
		matchedDiffIdx, matchedDiffPath = matchDiff(decoded, rel)
	}
	matchedWTPath := ""
	if matchWT != nil {
		_, matchedWTPath = matchWT(decoded, rel)
	}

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

func stripLeadingAtFileCandidate(s string) (stripped string, hadAt bool, ok bool) {
	if s == "" {
		return "", false, false
	}
	if s[0] != '@' {
		return s, false, true
	}
	if len(s) <= 1 || s[1] == '@' || s[1] == '/' || s[1] == '\\' {
		return "", true, false
	}
	return s[1:], true, true
}

func hasRecognizedExtOrKnownFilename(pathOrName string) bool {
	if pathOrName == "" {
		return false
	}
	base := path.Base(strings.ReplaceAll(pathOrName, "\\", "/"))
	if base == "" || base == "." || base == "/" {
		return false
	}
	return hasRecognizedFileExtension(base) || knownBareMarkdownFilenames[strings.ToLower(base)]
}

// looksLikeInlineCodeFileCandidate runs an allocation-free syntactic pre-filter
// to reject obvious non-path inline code tokens (`nil`, `true`, `ctx`, `x = 1`,
// `colors.accent`, flags, URLs, etc.) before touching the link index or pool locks.
func looksLikeInlineCodeFileCandidate(raw string, maxBytes int) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || (maxBytes > 0 && len(s) > maxBytes) {
		return "", false
	}
	s, hadAt, ok := stripLeadingAtFileCandidate(s)
	if !ok || s == "" {
		return "", false
	}
	first := s[0]
	if first == '-' || first == '#' || first == '$' {
		return "", false
	}
	var hasSlash, hasDot, hasColon, hasHash bool
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= 0x20 || b == 0x7f {
			return "", false
		}
		switch b {
		case '\'', '"', '`', '(', ')', '*', '?', '|', ';', '=', ',', '&', '!', '<', '>', '[', ']', '{', '}':
			return "", false
		case '/', '\\':
			hasSlash = true
		case '.':
			hasDot = true
		case ':':
			hasColon = true
		case '#':
			hasHash = true
		}
	}
	if hasColon && hasNonFileURIScheme(s) {
		return "", false
	}

	namePart := s
	if hasHash {
		namePart, _, _ = strings.Cut(namePart, "#")
	}
	if hasColon {
		if base, _, _, _, ok := stripColonLineSuffix(strings.ReplaceAll(namePart, "\\", "/")); ok {
			namePart = base
		}
	}
	if namePart == "" {
		return "", false
	}
	if hadAt && !hasRecognizedExtOrKnownFilename(namePart) {
		return "", false
	}

	if hasSlash {
		if first == '/' && strings.Count(s, "/") == 1 && !hasRecognizedFileExtension(path.Base(s)) {
			return "", false
		}
		return s, true
	}

	// Bare token without path separators: require a recognized extension or known bare filename.
	if hasDot && hasRecognizedFileExtension(namePart) {
		return s, true
	}
	if knownBareMarkdownFilenames[strings.ToLower(namePart)] {
		return s, true
	}
	return "", false
}

// ResolveInlineCodeFileLink strictly detects workspace or source file references
// inside inline code spans (e.g. `DiffReviewPane.kt:717-757`, `apps/desktop/internal/gui/app.go:42`,
// `@apps/desktop/internal/gui/app.go`, `ThreadTimelineScreen.kt#L1618`) and returns a canonical destination string.
func ResolveInlineCodeFileLink(code, worktreeRoot, projectRoot string, diffPaths, worktreePaths []string) (string, bool) {
	s := strings.TrimSpace(code)
	if s == "" || len(s) > 512 {
		return "", false
	}
	// Reject multi-line, whitespace, -flags, #anchors, shell/code punctuation.
	if strings.ContainsAny(s, " \t\r\n\x00'\"`()*?|;=,&!<>[]{}") {
		return "", false
	}
	var hadAt bool
	var ok bool
	s, hadAt, ok = stripLeadingAtFileCandidate(s)
	if !ok || s == "" {
		return "", false
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "$") {
		return "", false
	}
	if hasNonFileURIScheme(s) {
		return "", false
	}
	if hadAt {
		namePart, _, _ := strings.Cut(s, "#")
		if base, _, _, _, strippedOK := stripColonLineSuffix(strings.ReplaceAll(namePart, "\\", "/")); strippedOK {
			namePart = base
		}
		if !hasRecognizedExtOrKnownFilename(namePart) {
			return "", false
		}
	}
	// Reject slash commands like "/cmd", "/review", "/plan".
	if strings.HasPrefix(s, "/") && strings.Count(s, "/") == 1 && !hasRecognizedFileExtension(path.Base(s)) {
		return "", false
	}
	return resolveInlineCodeFileLinkCore(
		s,
		worktreeRoot,
		projectRoot,
		func(decoded, rel string) (int, string) {
			return matchWorkspacePathIndex(decoded, rel, diffPaths)
		},
		func(decoded, rel string) (int, string) {
			return matchWorkspacePathIndex(decoded, rel, worktreePaths)
		},
	)
}

func resolveInlineCodeFileLinkCore(
	s, worktreeRoot, projectRoot string,
	matchDiff, matchWT func(decoded, rel string) (int, string),
) (string, bool) {
	parsed, ok := parseMarkdownFileLinkCore(s, worktreeRoot, projectRoot, matchDiff, matchWT)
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

const (
	localFileBlockedNone             = ""
	localFileBlockedOutsideWorkspace = "outside_workspace"
)

var blockedSystemOpenExecutableExts = map[string]bool{
	".exe": true, ".bat": true, ".cmd": true, ".com": true, ".msi": true,
	".ps1": true, ".psm1": true, ".vbs": true, ".vbe": true,
	".js": true, ".jse": true, ".wsf": true, ".wsh": true,
	".scr": true, ".pif": true, ".lnk": true, ".hta": true,
	".cpl": true, ".reg": true, ".sh": true, ".command": true,
	".app": true, ".dmg": true, ".pkg": true,
}

func isBlockedSystemOpenExecutable(filePath string) bool {
	cleaned := strings.ReplaceAll(strings.TrimSpace(filePath), `\`, "/")
	if cleaned == "" {
		return false
	}
	ext := strings.ToLower(path.Ext(path.Base(cleaned)))
	return blockedSystemOpenExecutableExts[ext]
}

func isDesktopPreviewableDocExt(filePath string) bool {
	if protocol.IsPreviewableDocExt(filePath) {
		return true
	}
	cleaned := strings.ReplaceAll(strings.TrimSpace(filePath), `\`, "/")
	return strings.EqualFold(path.Ext(path.Base(cleaned)), ".mdx")
}

// skeinHeadingSlug matches protocol.ExtractMarkdownOutline's slug generation
// (collapsing spaces and adjacent hyphens, CJK-friendly, "section" fallback).
func skeinHeadingSlug(title string) string {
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

func collapseSlugHyphens(slug string) string {
	var b strings.Builder
	b.Grow(len(slug))
	prevHyphen := false
	for i := 0; i < len(slug); i++ {
		if slug[i] == '-' {
			if !prevHyphen {
				b.WriteByte('-')
				prevHyphen = true
			}
			continue
		}
		b.WriteByte(slug[i])
		prevHyphen = false
	}
	return strings.Trim(b.String(), "-")
}

// matchMarkdownAnchorBlock resolves #heading anchors against BOTH MyGo's
// markdown.Slug (e.g. "build--test") and Skein's collapsed-hyphen Outline slugs
// with duplicate "-1", "-2" suffixes (e.g. "build-test", "summary-1"), as well
// as percent-encoded CJK anchors and Setext headings.
func matchMarkdownAnchorBlock(d *parser.Document, name string) int {
	if d == nil {
		return -1
	}
	want := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "#")))
	if want == "" {
		return -1
	}
	wantDecoded := strings.ToLower(strings.TrimSpace(safePercentDecode(want)))
	wantCollapsed := collapseSlugHyphens(wantDecoded)

	skeinCounts := make(map[string]int, 8)
	mygoCounts := make(map[string]int, 8)
	fallbackIdx := -1

	for i := 1; i < d.Len(); i++ {
		b := d.Block(i)
		if b == nil || b.Kind != parser.Heading {
			continue
		}
		inlines := d.Inlines(i)
		plain := strings.TrimSpace(plainTextWithoutInlineFormattingHTML(inlines))
		if plain == "" {
			plain = strings.TrimSpace(parser.PlainText(inlines))
		}
		if plain == "" {
			continue
		}

		skeinBase := skeinHeadingSlug(plain)
		skeinSlug := skeinBase
		if n := skeinCounts[skeinBase]; n > 0 {
			skeinSlug = fmt.Sprintf("%s-%d", skeinBase, n)
		}
		skeinCounts[skeinBase]++

		mygoBase := markdown.Slug(plain)
		mygoSlug := mygoBase
		if n := mygoCounts[mygoBase]; n > 0 {
			mygoSlug = fmt.Sprintf("%s-%d", mygoBase, n)
		}
		mygoCounts[mygoBase]++

		if skeinSlug == want || skeinSlug == wantDecoded || mygoSlug == want || mygoSlug == wantDecoded {
			return i
		}
		if fallbackIdx < 0 && wantCollapsed != "" && (skeinSlug == wantCollapsed || collapseSlugHyphens(mygoSlug) == wantCollapsed) {
			fallbackIdx = i
		}
	}
	return fallbackIdx
}

func evalSymlinksNearestLocal(target string) string {
	clean := filepath.Clean(target)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolvedParent, err := filepath.EvalSymlinks(cur); err == nil {
			out := resolvedParent
			for i := len(tail) - 1; i >= 0; i-- {
				out = filepath.Join(out, tail[i])
			}
			return filepath.Clean(out)
		}
	}
}

func relPathWithinRoot(root, target string) bool {
	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	if runtime.GOOS == "windows" {
		cleanRoot = strings.ToLower(cleanRoot)
		cleanTarget = strings.ToLower(cleanTarget)
	}
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isPathContainedInRoot(root, candidate string) bool {
	root = strings.TrimSpace(root)
	candidate = strings.TrimSpace(candidate)
	if root == "" || candidate == "" {
		return false
	}
	rootNative := filepath.Clean(filepath.FromSlash(root))
	candNative := filepath.Clean(candidate)
	if !relPathWithinRoot(rootNative, candNative) {
		return false
	}
	evalRoot := evalSymlinksNearestLocal(rootNative)
	evalCand := evalSymlinksNearestLocal(candNative)
	return relPathWithinRoot(evalRoot, evalCand)
}

func (app *App) isAllowedAgentArtifactPath(candidate string) bool {
	if strings.TrimSpace(candidate) == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(candidate))
	if !protocol.IsAgentArtifactSubpath(slash) {
		return false
	}
	var homes []string
	if h, err := os.UserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
		homes = append(homes, h)
	}
	if app != nil && strings.TrimSpace(app.homeDir) != "" {
		homes = append(homes, app.homeDir)
	}
	for _, h := range homes {
		for _, sub := range []string{
			filepath.Join(h, ".gemini", "antigravity-cli", "brain"),
			filepath.Join(h, ".gemini", "antigravity", "brain"),
		} {
			if isPathContainedInRoot(sub, candidate) {
				evalRoot := evalSymlinksNearestLocal(sub)
				evalCand := evalSymlinksNearestLocal(candidate)
				rel, err := filepath.Rel(evalRoot, evalCand)
				if err != nil {
					continue
				}
				relSlash := strings.ToLower(filepath.ToSlash(rel))
				restricted := false
				for _, seg := range strings.Split(relSlash, "/") {
					if seg == ".system_generated" || seg == ".git" {
						restricted = true
						break
					}
				}
				if !restricted {
					return true
				}
			}
		}
	}
	return false
}

// configureMarkdownOptions wires Skein Markdown theme tokens, unified code
// block framing, link styling, click handling, inline-code file linking,
// context menus, anchor matching, raw HTML block rendering, and clean hover
// previews for primary chat responses, expanded reasoning, tables, and preview.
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

	mdExt := parser.Default | parser.ExtDollarMath | parser.ExtFrontmatter
	onLink := func(dest string) bool {
		app.handleMarkdownLink(dest)
		return true
	}
	codeLink := func(code string) (string, bool) { return app.resolveMarkdownCodeLink(code) }
	linkMenu := func(m *ui.Menu, dest string) { app.buildMarkdownLinkMenu(m, dest) }
	preview := func(dest string) func(tip ui.Element) { return app.buildMarkdownLinkPreview(dest) }
	codeBlock := func(b *markdown.CodeBlockView) { app.renderUnifiedCodeBlock(b) }
	loadImg := func(rawURL string) (ui.ImageSource, error) { return app.loadMarkdownImageAsyncSafe(rawURL) }
	customBlock := func(d *parser.Document, i int) bool { return app.renderMarkdownCustomBlock(d, i) }
	anchorBlock := func(d *parser.Document, name string) int { return matchMarkdownAnchorBlock(d, name) }
	htmlBlock := func(rawHTML string) { app.renderMarkdownHTMLBlock(rawHTML, "") }

	previewContainerW := func() float32 {
		if app.rightPanelWidthSig != nil {
			if w := app.rightPanelWidthSig.Get(); w > 0 {
				return max(float32(180), w-48)
			}
		}
		if app.rightPanelWidth > 0 {
			return max(float32(180), app.rightPanelWidth-48)
		}
		return 340
	}
	previewBlock := func(d *parser.Document, i int) bool {
		return app.renderMarkdownCustomBlockWithLayout(d, i, 0, 0, previewContainerW, previewMarkdownBaseDir(app.previewPath))
	}
	previewHTMLBlock := func(rawHTML string) {
		app.renderMarkdownHTMLBlock(rawHTML, previewMarkdownBaseDir(app.previewPath))
	}
	previewLoadImg := func(rawURL string) (ui.ImageSource, error) {
		return app.loadMarkdownImageAsyncSafeWithBaseDir(rawURL, previewMarkdownBaseDir(app.previewPath))
	}

	app.mdOpts.Extensions = mdExt
	app.mdOpts.EnableFrontmatter()
	app.mdOpts.OnLink = onLink
	app.mdOpts.CodeLink = codeLink
	app.mdOpts.LinkMenu = linkMenu
	app.mdOpts.Preview = preview
	app.mdOpts.CodeBlock = codeBlock
	app.mdOpts.LoadImage = loadImg
	app.mdOpts.Block = customBlock
	app.mdOpts.AnchorBlock = anchorBlock
	app.mdOpts.HTML = htmlBlock

	// mdPlainOpts mirrors mdOpts for table-free messages/chunks so MyGo skips
	// per-block Dynamic+Show+Signal custom block hook overhead.
	app.mdPlainOpts.Extensions = mdExt
	app.mdPlainOpts.EnableFrontmatter()
	app.mdPlainOpts.Reveal = app.mdOpts.Reveal
	app.mdPlainOpts.Theme = app.mdOpts.Theme
	app.mdPlainOpts.OnLink = onLink
	app.mdPlainOpts.CodeLink = codeLink
	app.mdPlainOpts.LinkMenu = linkMenu
	app.mdPlainOpts.Preview = preview
	app.mdPlainOpts.CodeBlock = codeBlock
	app.mdPlainOpts.LoadImage = loadImg
	app.mdPlainOpts.Block = nil
	app.mdPlainOpts.AnchorBlock = anchorBlock
	app.mdPlainOpts.HTML = htmlBlock

	app.thoughtMdOpts.Extensions = mdExt
	app.thoughtMdOpts.EnableFrontmatter()
	app.thoughtMdOpts.OnLink = onLink
	app.thoughtMdOpts.CodeLink = codeLink
	app.thoughtMdOpts.LinkMenu = linkMenu
	app.thoughtMdOpts.Preview = preview
	app.thoughtMdOpts.CodeBlock = codeBlock
	app.thoughtMdOpts.LoadImage = loadImg
	app.thoughtMdOpts.Block = customBlock
	app.thoughtMdOpts.AnchorBlock = anchorBlock
	app.thoughtMdOpts.HTML = htmlBlock

	app.mdTableInnerOpts.Extensions = mdExt
	app.mdTableInnerOpts.Theme = app.mdOpts.Theme
	app.mdTableInnerOpts.OnLink = onLink
	app.mdTableInnerOpts.CodeLink = codeLink
	app.mdTableInnerOpts.LinkMenu = linkMenu
	app.mdTableInnerOpts.Preview = preview
	app.mdTableInnerOpts.LoadImage = loadImg
	app.mdTableInnerOpts.AnchorBlock = anchorBlock
	app.mdTableInnerOpts.HTML = htmlBlock
	app.mdTableInnerOpts.ShareSelection = true

	app.mdPreviewOpts.Extensions = mdExt
	app.mdPreviewOpts.EnableFrontmatter()
	app.mdPreviewOpts.Theme = app.mdOpts.Theme
	app.mdPreviewOpts.OnLink = onLink
	app.mdPreviewOpts.CodeLink = codeLink
	app.mdPreviewOpts.LinkMenu = linkMenu
	app.mdPreviewOpts.Preview = preview
	app.mdPreviewOpts.CodeBlock = codeBlock
	app.mdPreviewOpts.LoadImage = previewLoadImg
	app.mdPreviewOpts.Block = previewBlock
	app.mdPreviewOpts.AnchorBlock = anchorBlock
	app.mdPreviewOpts.HTML = previewHTMLBlock

	app.captureMarkdownImageScopeSnapshot()
}

func (app *App) ensureMarkdownLinkIndex() *markdownLinkIndex {
	if app == nil {
		return nil
	}
	var wtRoot, projRoot, projID, cacheKey string
	th := app.activeThread()
	if th != nil {
		wtRoot = strings.TrimSpace(th.WorktreePath)
		if wtRoot == "" && th.SourceContext != nil {
			wtRoot = strings.TrimSpace(th.SourceContext.WorktreePath)
		}
		if th.SourceContext != nil {
			projRoot = strings.TrimSpace(th.SourceContext.RepoRoot)
		}
	}
	if pg := app.activeProject(); pg != nil && strings.TrimSpace(pg.RootPath) != "" {
		projRoot = strings.TrimSpace(pg.RootPath)
	}
	var wtRev uint64
	if app.pool != nil {
		wtRev = app.pool.WorktreeFilesVersion()
		if _, pid, _, ck, ok := app.composerFileScope(th); ok {
			projID = pid
			cacheKey = ck
		}
	}

	isGit := app.activeProjectIsGit()
	diffLen := 0
	var diffFirst, diffLast string
	if isGit {
		diffLen = len(app.diffFiles)
		if diffLen > 0 {
			diffFirst = app.diffFiles[0].Path
			diffLast = app.diffFiles[diffLen-1].Path
		}
	}

	if cur := app.mdLinkIdx; cur != nil &&
		cur.isGit == isGit &&
		cur.worktreeRoot == wtRoot &&
		cur.projectRoot == projRoot &&
		cur.cacheKey == cacheKey &&
		cur.projID == projID &&
		cur.diffFilesRev == app.diffFilesRev &&
		cur.worktreeFilesRev == wtRev &&
		cur.diffFilesLen == diffLen &&
		cur.diffFirstPath == diffFirst &&
		cur.diffLastPath == diffLast {
		return cur
	}

	var diffPaths []string
	if isGit && diffLen > 0 {
		diffPaths = make([]string, diffLen)
		for i, df := range app.diffFiles {
			diffPaths[i] = df.Path
		}
	}

	var worktreePaths []string
	if app.pool != nil && (cacheKey != "" || projID != "") {
		var keys [2]string
		keyCount := 0
		if cacheKey != "" {
			keys[keyCount] = cacheKey
			keyCount++
		}
		if projID != "" {
			projKey := "project:" + projID
			if projKey != cacheKey {
				keys[keyCount] = projKey
				keyCount++
			}
		}
		if keyCount > 0 {
			worktreePaths = app.pool.WorktreeFilesForKeys(keys[:keyCount]...)
		}
	}

	next := &markdownLinkIndex{
		isGit:            isGit,
		worktreeRoot:     wtRoot,
		projectRoot:      projRoot,
		cacheKey:         cacheKey,
		projID:           projID,
		diffFilesRev:     app.diffFilesRev,
		worktreeFilesRev: wtRev,
		diffFilesLen:     diffLen,
		diffFirstPath:    diffFirst,
		diffLastPath:     diffLast,
		diffPaths:        diffPaths,
		worktreePaths:    worktreePaths,
		diffIdx:          buildWorkspacePathLookupIndex(diffPaths),
		wtIdx:            buildWorkspacePathLookupIndex(worktreePaths),
		codeCache:        make(map[string]cachedCodeLinkResult, 64),
	}
	app.mdLinkIdx = next
	return next
}

func (app *App) markdownLinkContext() (worktreeRoot, projectRoot string, diffPaths, worktreePaths []string) {
	idx := app.ensureMarkdownLinkIndex()
	if idx == nil {
		return "", "", nil, nil
	}
	return idx.worktreeRoot, idx.projectRoot, idx.diffPaths, idx.worktreePaths
}

func (app *App) parseMarkdownFileLinkForActiveContext(dest string) (ParsedMarkdownFileLink, bool) {
	idx := app.ensureMarkdownLinkIndex()
	if idx == nil {
		return ParseMarkdownFileLink(dest, "", "", nil, nil)
	}
	return parseMarkdownFileLinkCore(dest, idx.worktreeRoot, idx.projectRoot, idx.diffIdx.match, idx.wtIdx.match)
}

func (app *App) resolveMarkdownCodeLink(code string) (string, bool) {
	trimmed, candidate := looksLikeInlineCodeFileCandidate(code, markdownCodeLinkMaxBytes)
	if !candidate {
		return "", false
	}
	idx := app.ensureMarkdownLinkIndex()
	if idx == nil {
		return ResolveInlineCodeFileLink(trimmed, "", "", nil, nil)
	}
	if cached, hit := idx.codeCache[trimmed]; hit {
		return cached.dest, cached.ok
	}
	dest, ok := resolveInlineCodeFileLinkCore(trimmed, idx.worktreeRoot, idx.projectRoot, idx.diffIdx.match, idx.wtIdx.match)
	if len(idx.codeCache) < markdownCodeLinkCacheCap {
		idx.codeCache[trimmed] = cachedCodeLinkResult{dest: dest, ok: ok}
	}
	return dest, ok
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
	if !app.activeProjectIsGit() {
		return
	}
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

func (app *App) resolveLocalMarkdownFile(parsed ParsedMarkdownFileLink) (localPath string, allowed bool, blockedReason string) {
	wtRoot, projRoot, _, _ := app.markdownLinkContext()
	_, _, _, scopeRoot, _ := app.resolveWorkspaceScope()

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
		case scopeRoot != "":
			candidate = filepath.Join(filepath.FromSlash(scopeRoot), relNative)
		default:
			candidate = relNative
		}
	default:
		relNative := filepath.FromSlash(parsed.DecodedPath)
		switch {
		case wtRoot != "":
			candidate = filepath.Join(filepath.FromSlash(wtRoot), relNative)
		case projRoot != "":
			candidate = filepath.Join(filepath.FromSlash(projRoot), relNative)
		case scopeRoot != "":
			candidate = filepath.Join(filepath.FromSlash(scopeRoot), relNative)
		default:
			candidate = relNative
		}
	}
	if strings.TrimSpace(candidate) == "" {
		return "", false, localFileBlockedNone
	}

	// Explicit host state wins: remote SSH/WSS/Relay hosts cannot launch a local editor on remote paths.
	localHost := false
	if hs, ok := app.activeHostState(); ok {
		if !isLocalHostState(hs) {
			return "", false, localFileBlockedNone
		}
		localHost = true
	} else {
		th := app.activeThread()
		if th == nil || th.HostID == "" || th.HostID == "host-local" || strings.EqualFold(th.HostCapsule, "local") {
			localHost = true
		} else if _, err := os.Stat(candidate); err == nil {
			localHost = true
		} else if app.editorLauncher != nil && filepath.IsAbs(candidate) {
			localHost = true
		}
	}
	if !localHost {
		return "", false, localFileBlockedNone
	}

	// Enforce workspace / allowed agent-artifact containment before allowing any
	// local OS launch, reveal, or editor open.
	roots := make([]string, 0, 3)
	for _, r := range []string{wtRoot, projRoot, scopeRoot} {
		r = strings.TrimSpace(r)
		if r != "" {
			roots = append(roots, r)
		}
	}
	contained := false
	for _, r := range roots {
		if isPathContainedInRoot(r, candidate) {
			contained = true
			break
		}
	}
	if !contained && app.isAllowedAgentArtifactPath(candidate) {
		contained = true
	}
	if !contained && len(roots) == 0 && !isSlashAbsPath(parsed.DecodedPath) && !filepath.IsAbs(candidate) && !hasDotDotSegment(parsed.DecodedPath) {
		contained = true
	}
	if !contained {
		return "", false, localFileBlockedOutsideWorkspace
	}
	return candidate, true, localFileBlockedNone
}

func (app *App) canOpenLocalFile(parsed ParsedMarkdownFileLink) (string, bool) {
	localPath, ok, _ := app.resolveLocalMarkdownFile(parsed)
	return localPath, ok
}

func (app *App) openMarkdownLocalFileWithSystemApp(parsed ParsedMarkdownFileLink, localPath string) {
	if isBlockedSystemOpenExecutable(localPath) || isBlockedSystemOpenExecutable(parsed.DecodedPath) || isBlockedSystemOpenExecutable(parsed.RelativePath) {
		app.showToastError(app.msgs().MarkdownLinkBlockedExecutable(parsed.DisplayPath))
		return
	}
	resolved, allowed, blockedReason := app.resolveLocalMarkdownFile(parsed)
	if !allowed {
		if blockedReason == localFileBlockedOutsideWorkspace {
			app.showToastError(app.msgs().MarkdownLinkBlockedOutsideWorkspace(parsed.DisplayPath))
		}
		return
	}
	if localPath == "" {
		localPath = resolved
	}
	if err := app.openPathWithSystemApp(localPath); err != nil {
		app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(parsed.DisplayPath, err.Error()))
	}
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
	app.showToastSuccess(app.msgs().MarkdownLinkCopiedToast(target))
}

func (app *App) handleMarkdownLink(dest string) {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return
	}
	if strings.HasPrefix(dest, "#") {
		app.scrollActiveMarkdownAnchor(0, dest)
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

	localPath, canOpen, blockedReason := app.resolveLocalMarkdownFile(parsed)
	if blockedReason == localFileBlockedOutsideWorkspace {
		if app.activeProjectIsGit() && parsed.MatchedDiffIdx >= 0 && parsed.MatchedDiffIdx < len(app.diffFiles) {
			app.openDiffFileFromMarkdownLink(parsed.MatchedDiffIdx)
			return
		}
		app.showToastError(app.msgs().MarkdownLinkBlockedOutsideWorkspace(parsed.DisplayPath))
		return
	}

	isPreviewableOffice := protocol.IsPreviewableTableExt(targetRel) ||
		protocol.IsPreviewableOrVectorImageExt(targetRel) ||
		(protocol.IsPreviewableDocExt(targetRel) && protocol.IsSystemOpenPreferredExt(targetRel))
	if isPreviewableOffice {
		app.openArtifactPreview(targetRel, protocol.ClassifyArtifactCategory(targetRel))
		return
	}
	if protocol.IsSystemOpenPreferredExt(targetRel) {
		if isBlockedSystemOpenExecutable(targetRel) || isBlockedSystemOpenExecutable(localPath) {
			app.showToastError(app.msgs().MarkdownLinkBlockedExecutable(parsed.DisplayPath))
			return
		}
		if canOpen {
			app.openMarkdownLocalFileWithSystemApp(parsed, localPath)
			return
		}
		if app.pool != nil {
			app.openWorkspaceFileWithSystemApp(targetRel)
			return
		}
	}
	if app.activeProjectIsGit() && parsed.MatchedDiffIdx >= 0 && parsed.MatchedDiffIdx < len(app.diffFiles) {
		app.openDiffFileFromMarkdownLink(parsed.MatchedDiffIdx)
		return
	}
	if isBlockedSystemOpenExecutable(targetRel) && !hasRecognizedFileExtension(parsed.FileName) {
		app.showToastError(app.msgs().MarkdownLinkBlockedExecutable(parsed.DisplayPath))
		return
	}
	if canOpen {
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
		localPath, canOpen, blockedReason := app.resolveLocalMarkdownFile(parsed)
		isBlockedOutside := blockedReason == localFileBlockedOutsideWorkspace
		isExec := isBlockedSystemOpenExecutable(targetRel) || isBlockedSystemOpenExecutable(localPath)

		canPreview := !isBlockedOutside && (protocol.IsPreviewableTableExt(targetRel) ||
			isDesktopPreviewableDocExt(targetRel) ||
			protocol.IsPreviewableOrVectorImageExt(targetRel))
		if canPreview {
			cat := protocol.ClassifyArtifactCategory(targetRel)
			menu.Item(m.MarkdownLinkPreviewInSkein()).OnClick(func() {
				app.openArtifactPreview(targetRel, cat)
			})
		}
		if app.activeProjectIsGit() && parsed.MatchedDiffIdx >= 0 && parsed.MatchedDiffIdx < len(app.diffFiles) {
			diffIdx := parsed.MatchedDiffIdx
			menu.Item(m.MarkdownLinkOpenDiff()).OnClick(func() {
				app.openDiffFileFromMarkdownLink(diffIdx)
			})
		}
		if canOpen {
			if !isExec {
				menu.Item(m.MarkdownLinkOpenSystemApp()).OnClick(func() {
					app.openMarkdownLocalFileWithSystemApp(parsed, localPath)
				})
			}
			menu.Item(m.MarkdownLinkRevealInFolder()).OnClick(func() {
				if err := app.revealPathInFileManager(localPath); err != nil {
					app.showToastError(app.msgs().MarkdownLinkSystemOpenFailed(parsed.DisplayPath, err.Error()))
				}
			})
			menu.Item(m.MarkdownLinkOpenEditor(app.EditorDisplayName())).OnClick(func() {
				app.openMarkdownFileInEditor(parsed, localPath)
			})
		} else if app.pool != nil && !isBlockedOutside && !isExec {
			menu.Item(m.MarkdownLinkOpenSystemApp()).OnClick(func() {
				app.openWorkspaceFileWithSystemApp(targetRel)
			})
		}
		if (canOpen || app.pool != nil) && !isBlockedOutside {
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
			s.Font(platformCodeFont()),
			s.FontSize(11),
			s.TextColor(s.Palette.TextMuted),
		)
	}
}
