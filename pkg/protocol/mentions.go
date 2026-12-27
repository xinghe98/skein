package protocol

import (
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MentionKind identifies the semantic category of an inline `@` mention token.
type MentionKind string

const (
	MentionKindSession MentionKind = "session"
	MentionKindRole    MentionKind = "role"
	MentionKindFile    MentionKind = "file"
	MentionKindImage   MentionKind = "image"
)

// MentionSpan represents a resolved, non-overlapping mention token in text
// (`@[session]`, `@role`, `@file`, or `[Image #N]`) using UTF-8 byte offsets [Start, End).
type MentionSpan struct {
	Start     int
	End       int
	Kind      MentionKind
	Target    string // resolved session ID, canonical role slug, normalized file path, or image attachment path
	Label     string // optional display title (session), target summary (role), or basename (file/image)
	StartLine int    // optional 1-based line number from :L<n> or :<n>
}

// MentionSessionRef describes a resolvable sibling session for `@[...]` / `@id` mentions.
type MentionSessionRef struct {
	ID    string
	Title string
}

// MentionRoleRef describes a resolvable delegatable role for `@role` mentions.
type MentionRoleRef struct {
	Name          string
	TargetSummary string
}

// MentionImageRef describes a 1-based attached image referenced inline as `[Image #N]`.
type MentionImageRef struct {
	Index int
	Path  string
	Label string
}

// MentionLookup supplies the candidate sessions, roles, files, and attached images
// against which inline mentions are resolved. Both composer live-highlighting and
// timeline user-bubble highlighting share this single deterministic matcher.
type MentionLookup struct {
	PickedSessions    map[string]MentionSessionRef // exact "@[...]" token -> ref
	SessionByID       map[string]MentionSessionRef // lower(id) -> ref
	SessionByLabel    map[string]MentionSessionRef // lower(sanitized disambiguated label) -> ref
	SessionByTitle    map[string]MentionSessionRef // lower(unique sanitized title) -> ref
	SessionByRawTitle map[string]MentionSessionRef // lower(unique raw title) -> ref
	Roles             map[string]MentionRoleRef    // CanonicalRoleName(name) -> ref
	ExactFiles        map[string]string            // clean slash path -> canonical path
	UniqueFileBase    map[string]string            // unique basename -> canonical path
	Images            map[int]MentionImageRef      // 1-based attached image ordinal -> ref
	// AllowQuotedExtFallback, when set, allows quoted @"..." file mentions whose
	// basename satisfies this predicate even if the path is not yet in ExactFiles.
	AllowQuotedExtFallback func(base string) bool
}

// SanitizeSessionMentionLabel normalizes a session title for use inside `@[...]`.
func SanitizeSessionMentionLabel(raw, fallbackID string) string {
	replacer := strings.NewReplacer("\r", " ", "\n", " ", "[", " ", "]", " ")
	fields := strings.Fields(replacer.Replace(raw))
	if len(fields) > 0 {
		return strings.Join(fields, " ")
	}
	return strings.TrimSpace(fallbackID)
}

// ShortSessionMentionID returns the trailing 6-rune disambiguator suffix used when
// sibling sessions share the same title.
func ShortSessionMentionID(sessionID string) string {
	id := strings.TrimSpace(sessionID)
	runes := []rune(id)
	if len(runes) <= 8 {
		return id
	}
	return string(runes[len(runes)-6:])
}

// IsCJKWordRune reports whether r is a CJK / East-Asian script character that acts
// as a natural word boundary around ASCII `@role`, `@file`, and `@[session]` mentions
// (e.g. "邀请@task一起做商议" or "请看@app.go这个文件").
func IsCJKWordRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// IsMentionPrefixBoundary reports whether r may legally precede `@` for a mention.
// Rejects email/path/bracket prefixes (e.g. a@task.com, dev@review, dir/@task, [@task])
// while permitting whitespace, punctuation/symbols, and CJK characters.
func IsMentionPrefixBoundary(r rune) bool {
	if unicode.IsSpace(r) || IsCJKWordRune(r) {
		return true
	}
	switch r {
	case '[', '_', '-', '/', '\\', '.', '@':
		return false
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

// IsRoleMentionSlugByte reports whether ch is a valid ASCII role slug byte.
func IsRoleMentionSlugByte(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-'
}

// IsRoleMentionSuffixBoundary reports whether r may immediately follow `@<role>`.
// Rejects path/extension continuations (`@task/foo.go`, `@task.go`, `@task.com`)
// and ASCII word continuations while permitting whitespace, punctuation, and CJK.
func IsRoleMentionSuffixBoundary(r rune) bool {
	if unicode.IsSpace(r) || IsCJKWordRune(r) {
		return true
	}
	switch r {
	case '/', '\\', '.', '@', '_', '-':
		return false
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

// IsBracketMentionPrefixBoundary reports whether r may precede `@[` or `@"`.
func IsBracketMentionPrefixBoundary(r rune) bool {
	if unicode.IsSpace(r) || IsCJKWordRune(r) {
		return true
	}
	switch r {
	case '(', '[', '{', ',', ';', ':':
		return true
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

func isFileMentionStopRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '"', '\'', '`', '[', ']', '(', ')', '{', '}', '<', '>',
		'，', '。', '、', '；', '：', '！', '？',
		'（', '）', '【', '】', '《', '》', '「', '」', '『', '』',
		'“', '”', '‘', '’':
		return true
	}
	return false
}

func normalizeMentionFilePath(raw string) string {
	return strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"), "./")
}

// IsMentionDirPath reports whether raw represents a normalized workspace directory path
// (identified by a trailing '/').
func IsMentionDirPath(raw string) bool {
	return strings.HasSuffix(normalizeMentionFilePath(raw), "/")
}

// MentionPathDisplayBase returns the short display basename for a workspace file or
// directory path, preserving a trailing '/' for directories (e.g. "apps/desktop/" -> "desktop/").
func MentionPathDisplayBase(raw string) string {
	clean := normalizeMentionFilePath(raw)
	if clean == "" {
		return ""
	}
	if strings.HasSuffix(clean, "/") {
		trimmed := strings.TrimRight(clean, "/")
		if trimmed == "" {
			return "/"
		}
		b := path.Base(trimmed)
		if b == "" || b == "." || b == "/" {
			return clean
		}
		return b + "/"
	}
	b := path.Base(clean)
	if b == "" || b == "." || b == "/" {
		return clean
	}
	return b
}

// ExtractWorkspaceDirectories derives every unique ancestor directory path (normalized
// with a trailing '/', e.g. "apps/", "apps/desktop/") from a slice of workspace file paths.
func ExtractWorkspaceDirectories(files []string) []string {
	if len(files) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	dirs := make([]string, 0)
	for _, raw := range files {
		clean := normalizeMentionFilePath(raw)
		if clean == "" || clean == "." || clean == ".." {
			continue
		}
		cur := strings.TrimRight(clean, "/")
		if strings.HasSuffix(clean, "/") && cur != "" && cur != "." && cur != ".." {
			dirPath := cur + "/"
			if _, ok := seen[dirPath]; !ok {
				seen[dirPath] = struct{}{}
				dirs = append(dirs, dirPath)
			}
		}
		for {
			idx := strings.LastIndexByte(cur, '/')
			if idx <= 0 {
				break
			}
			cur = cur[:idx]
			if cur == "" || cur == "." || cur == ".." {
				break
			}
			dirPath := cur + "/"
			if _, ok := seen[dirPath]; !ok {
				seen[dirPath] = struct{}{}
				dirs = append(dirs, dirPath)
			}
		}
	}
	sort.Strings(dirs)
	return dirs
}

// parseOptionalMentionLineSuffix splits a trailing `:L<n>` or `:<n>` line suffix
// off a file mention token candidate.
func parseOptionalMentionLineSuffix(cand string) (basePath string, startLine int, suffixLen int) {
	colon := strings.LastIndexByte(cand, ':')
	if colon <= 0 || colon >= len(cand)-1 {
		return cand, 0, 0
	}
	tail := cand[colon+1:]
	if len(tail) > 1 && (tail[0] == 'L' || tail[0] == 'l') {
		tail = tail[1:]
	}
	if tail == "" {
		return cand, 0, 0
	}
	for i := 0; i < len(tail); i++ {
		if tail[i] < '0' || tail[i] > '9' {
			return cand, 0, 0
		}
	}
	n, err := strconv.Atoi(tail)
	if err != nil || n <= 0 {
		return cand, 0, 0
	}
	return cand[:colon], n, len(cand) - colon
}

// computeMentionCodeMask returns a per-byte mask marking bytes inside fenced
// code blocks (``` / ~~~) and inline backtick code spans so decorators or code
// examples like `@task` or `` `@review` `` do not produce spurious mention spans.
func computeMentionCodeMask(text string) []bool {
	if !strings.ContainsAny(text, "`~") {
		return nil
	}
	mask := make([]bool, len(text))

	// Pass 1: mask fenced code blocks (``` / ~~~), including inside blockquotes/lists.
	inFence := false
	var fenceChar byte
	fenceLen := 0
	fenceQuoteDepth := 0

	lineStart := 0
	for lineStart <= len(text) {
		nlRel := strings.IndexByte(text[lineStart:], '\n')
		lineEnd := len(text)
		nextStart := len(text) + 1
		if nlRel >= 0 {
			lineEnd = lineStart + nlRel
			nextStart = lineEnd + 1
		}
		line := strings.TrimSuffix(text[lineStart:lineEnd], "\r")

		qDepth, _ := stripBlockquotePrefix(line)
		if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceQuoteDepth = 0
		}

		if fqd, fc, fl, finfo, ok := parseFlexibleFenceLine(line); ok {
			if !inFence {
				inFence = true
				fenceChar = fc
				fenceLen = fl
				fenceQuoteDepth = fqd
				for k := lineStart; k < lineEnd; k++ {
					mask[k] = true
				}
				lineStart = nextStart
				continue
			}
			if fqd == fenceQuoteDepth && fc == fenceChar && fl >= fenceLen && finfo == "" {
				for k := lineStart; k < lineEnd; k++ {
					mask[k] = true
				}
				inFence = false
				fenceChar = 0
				fenceLen = 0
				fenceQuoteDepth = 0
				lineStart = nextStart
				continue
			}
		}

		if inFence {
			for k := lineStart; k < lineEnd; k++ {
				mask[k] = true
			}
		}
		lineStart = nextStart
	}

	// Pass 2: mask inline backtick code spans outside fenced code blocks,
	// terminating span search at blank lines (paragraph boundaries) or fenced blocks.
	i := 0
	for i < len(text) {
		if mask[i] {
			i++
			continue
		}
		if text[i] == '\\' && i+1 < len(text) && text[i+1] == '`' {
			i += 2
			continue
		}
		if text[i] == '`' {
			ticks := 0
			for i+ticks < len(text) && !mask[i+ticks] && text[i+ticks] == '`' {
				ticks++
			}
			closeIdx := findClosingMentionBackticks(text, mask, i+ticks, ticks)
			if closeIdx >= 0 {
				for k := i; k < closeIdx+ticks; k++ {
					mask[k] = true
				}
				i = closeIdx + ticks
				continue
			}
			i += ticks
			continue
		}
		i++
	}

	return mask
}

func findClosingMentionBackticks(text string, mask []bool, fromIndex, tickCount int) int {
	pos := fromIndex
	for pos < len(text) {
		if mask[pos] {
			return -1
		}
		// Blank line ends the paragraph so an unclosed backtick cannot pair across paragraphs.
		if text[pos] == '\n' {
			j := pos + 1
			for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r') {
				j++
			}
			if j < len(text) && text[j] == '\n' {
				return -1
			}
		}
		if text[pos] == '`' {
			count := 0
			for pos+count < len(text) && !mask[pos+count] && text[pos+count] == '`' {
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

// FindMentionSpans resolves all `[Image #N]`, `@[session]`, `@"file"`, `@role`,
// `@sessionID`, and `@file` mentions in text against lookup. It returns:
//   - spans: non-overlapping byte ranges sorted by Start ascending (for highlighting);
//   - attachments: deduplicated ContextAttachments in canonical extraction precedence
//     (bracketed sessions -> quoted files -> roles -> unbracketed sessions -> unquoted files;
//     `[Image #N]` spans reference already-attached images and never synthesize new attachments).
func FindMentionSpans(text string, lookup MentionLookup) (spans []MentionSpan, attachments []ContextAttachment) {
	hasAt := strings.ContainsRune(text, '@')
	hasImages := len(lookup.Images) > 0 && strings.Contains(text, ImageMentionPrefix)
	if text == "" || (!hasAt && !hasImages) {
		return nil, nil
	}

	codeMask := computeMentionCodeMask(text)
	isInCode := func(idx int) bool {
		return codeMask != nil && idx >= 0 && idx < len(codeMask) && codeMask[idx]
	}

	remaining := []byte(text)
	maskRange := func(start, end int) {
		for i := start; i < end && i < len(remaining); i++ {
			if remaining[i] != '\n' && remaining[i] != '\r' {
				remaining[i] = ' '
			}
		}
	}

	// 0.5. Resolve `[Image #N]` inline references against attached images (1..N)
	// outside fenced/inline code blocks and mask matched spans.
	if hasImages {
		for pos := 0; pos < len(text); {
			rel := strings.Index(text[pos:], ImageMentionPrefix)
			if rel < 0 {
				break
			}
			start := pos + rel
			if isInCode(start) {
				pos = start + len(ImageMentionPrefix)
				continue
			}
			ord, end, ok := parseImageMentionTokenAt(text, start)
			if !ok {
				pos = start + len(ImageMentionPrefix)
				continue
			}
			if ref, exists := lookup.Images[ord]; exists {
				spans = append(spans, MentionSpan{
					Start:  start,
					End:    end,
					Kind:   MentionKindImage,
					Target: ref.Path,
					Label:  ref.Label,
				})
				maskRange(start, end)
				pos = end
				continue
			}
			pos = end
		}
		if !hasAt {
			return spans, nil
		}
	}

	seenSessions := make(map[string]bool)
	addSession := func(start, end int, ref MentionSessionRef) {
		id := strings.TrimSpace(ref.ID)
		if id == "" {
			return
		}
		title := strings.TrimSpace(ref.Title)
		if title == "" {
			if byID, ok := lookup.SessionByID[strings.ToLower(id)]; ok {
				title = strings.TrimSpace(byID.Title)
			}
		}
		if title == "" {
			title = id
		}
		spans = append(spans, MentionSpan{
			Start:  start,
			End:    end,
			Kind:   MentionKindSession,
			Target: id,
			Label:  title,
		})
		if !seenSessions[id] {
			seenSessions[id] = true
			attachments = append(attachments, ContextAttachment{
				Kind:    ContextAttachmentSession,
				Path:    id,
				Content: title,
			})
		}
	}

	seenFiles := make(map[string]bool)
	addFile := func(start, end int, matchedPath string, startLine int) {
		matchedPath = strings.TrimSpace(matchedPath)
		if matchedPath == "" {
			return
		}
		spans = append(spans, MentionSpan{
			Start:     start,
			End:       end,
			Kind:      MentionKindFile,
			Target:    matchedPath,
			Label:     MentionPathDisplayBase(matchedPath),
			StartLine: startLine,
		})
		if !seenFiles[matchedPath] {
			seenFiles[matchedPath] = true
			attachments = append(attachments, ContextAttachment{
				Kind:      ContextAttachmentFile,
				Path:      matchedPath,
				StartLine: startLine,
			})
		}
	}

	seenRoles := make(map[string]bool)
	addRole := func(start, end int, ref MentionRoleRef) {
		name := CanonicalRoleName(ref.Name)
		if name == "" {
			return
		}
		spans = append(spans, MentionSpan{
			Start:  start,
			End:    end,
			Kind:   MentionKindRole,
			Target: name,
			Label:  strings.TrimSpace(ref.TargetSummary),
		})
		if !seenRoles[name] {
			seenRoles[name] = true
			attachments = append(attachments, ContextAttachment{
				Kind:    ContextAttachmentRole,
				Path:    name,
				Content: strings.TrimSpace(ref.TargetSummary),
			})
		}
	}

	// 1. Resolve bracketed @[...] session mentions and mask matched spans so inner words
	// cannot falsely match @role or @file mentions.
	for pos := 0; pos < len(text); {
		rel := strings.Index(text[pos:], "@[")
		if rel < 0 {
			break
		}
		start := pos + rel
		if isInCode(start) {
			pos = start + 2
			continue
		}
		if start > 0 {
			prevRune, _ := utf8.DecodeLastRuneInString(text[:start])
			if !IsBracketMentionPrefixBoundary(prevRune) {
				pos = start + 2
				continue
			}
		}
		searchEnd := len(text)
		if nlRel := strings.IndexAny(text[start+2:], "\r\n"); nlRel >= 0 {
			searchEnd = start + 2 + nlRel
		}
		closeRel := strings.IndexByte(text[start+2:searchEnd], ']')
		if closeRel < 0 {
			// Unclosed @[ on this line: terminate at opener so later lines are not swallowed.
			pos = start + 2
			continue
		}
		end := start + 2 + closeRel + 1
		inner := text[start+2 : end-1]
		tok := text[start:end]
		matched := false
		if picked, ok := lookup.PickedSessions[tok]; ok && strings.TrimSpace(picked.ID) != "" {
			addSession(start, end, picked)
			matched = true
		} else {
			innerSanLower := strings.ToLower(SanitizeSessionMentionLabel(inner, ""))
			innerRawLower := strings.ToLower(strings.TrimSpace(inner))
			switch {
			case innerSanLower != "" && lookup.SessionByLabel[innerSanLower].ID != "":
				addSession(start, end, lookup.SessionByLabel[innerSanLower])
				matched = true
			case innerSanLower != "" && lookup.SessionByTitle[innerSanLower].ID != "":
				addSession(start, end, lookup.SessionByTitle[innerSanLower])
				matched = true
			case innerRawLower != "" && lookup.SessionByRawTitle[innerRawLower].ID != "":
				addSession(start, end, lookup.SessionByRawTitle[innerRawLower])
				matched = true
			case innerRawLower != "" && lookup.SessionByID[innerRawLower].ID != "":
				addSession(start, end, lookup.SessionByID[innerRawLower])
				matched = true
			}
		}
		if matched {
			maskRange(start, end)
		}
		pos = end
	}

	// 1.5. Resolve quoted @"..." file mentions (supporting filenames with spaces and CJK)
	// before role and unquoted file scanning, masking matched spans.
	remStr := string(remaining)
	for pos := 0; pos < len(remStr); {
		rel := strings.Index(remStr[pos:], "@\"")
		if rel < 0 {
			break
		}
		start := pos + rel
		if isInCode(start) {
			pos = start + 2
			continue
		}
		if start > 0 {
			prevRune, _ := utf8.DecodeLastRuneInString(remStr[:start])
			if !IsBracketMentionPrefixBoundary(prevRune) {
				pos = start + 2
				continue
			}
		}
		searchEnd := len(remStr)
		if nlRel := strings.IndexAny(remStr[start+2:], "\r\n"); nlRel >= 0 {
			searchEnd = start + 2 + nlRel
		}
		closeRel := strings.IndexByte(remStr[start+2:searchEnd], '"')
		if closeRel < 0 {
			// Unclosed @" on this line: terminate at opener so later lines are not swallowed.
			pos = start + 2
			continue
		}
		end := start + 2 + closeRel + 1
		inner := remStr[start+2 : end-1]
		clean := normalizeMentionFilePath(inner)
		matched := ""
		if clean != "" {
			if exact, ok := lookup.ExactFiles[clean]; ok {
				matched = exact
			} else if uniq, ok := lookup.UniqueFileBase[clean]; ok {
				matched = uniq
			} else if lookup.AllowQuotedExtFallback != nil &&
				!strings.HasPrefix(clean, "../") && clean != ".." &&
				lookup.AllowQuotedExtFallback(path.Base(clean)) {
				matched = clean
			}
		}
		if matched != "" {
			addFile(start, end, matched, 0)
			maskRange(start, end)
		}
		pos = end
	}

	// Mask all fenced code blocks and inline backtick code spans before scanning
	// unbracketed @role, @sessionID, and @file mentions.
	if codeMask != nil {
		for idx, inCode := range codeMask {
			if inCode && remaining[idx] != '\n' && remaining[idx] != '\r' {
				remaining[idx] = ' '
			}
		}
	}

	// 1.75. Resolve standalone @<role> mentions against configured & available non-default
	// host roles after masking @[session], @"...", and code spans and before parsing @file mentions.
	if len(lookup.Roles) > 0 {
		roleScan := string(remaining)
		for pos := 0; pos < len(roleScan); {
			rel := strings.IndexByte(roleScan[pos:], '@')
			if rel < 0 {
				break
			}
			atIdx := pos + rel
			// Skip any unmatched single-line @[...] or @"..." spans so inner text cannot match @role.
			if atIdx+1 < len(roleScan) && (roleScan[atIdx+1] == '[' || roleScan[atIdx+1] == '"') {
				closeCh := byte(']')
				if roleScan[atIdx+1] == '"' {
					closeCh = '"'
				}
				searchEnd := len(roleScan)
				if nlRel := strings.IndexAny(roleScan[atIdx+2:], "\r\n"); nlRel >= 0 {
					searchEnd = atIdx + 2 + nlRel
				}
				if closeRel := strings.IndexByte(roleScan[atIdx+2:searchEnd], closeCh); closeRel >= 0 {
					pos = atIdx + 2 + closeRel + 1
					continue
				}
			}
			if atIdx > 0 {
				prevRune, _ := utf8.DecodeLastRuneInString(roleScan[:atIdx])
				if !IsMentionPrefixBoundary(prevRune) {
					pos = atIdx + 1
					continue
				}
			}
			slugStart := atIdx + 1
			slugEnd := slugStart
			for slugEnd < len(roleScan) && IsRoleMentionSlugByte(roleScan[slugEnd]) {
				slugEnd++
			}
			if slugEnd == slugStart {
				pos = atIdx + 1
				continue
			}
			if slugEnd < len(roleScan) {
				nextRune, _ := utf8.DecodeRuneInString(roleScan[slugEnd:])
				if !IsRoleMentionSuffixBoundary(nextRune) {
					pos = slugEnd
					continue
				}
			}
			candSlug := CanonicalRoleName(roleScan[slugStart:slugEnd])
			if role, ok := lookup.Roles[candSlug]; ok {
				addRole(atIdx, slugEnd, role)
				maskRange(atIdx, slugEnd)
			}
			pos = slugEnd
		}
	}

	// Helper to resolve an unquoted `@token` candidate (supporting optional :L<n> suffix,
	// trailing ASCII punctuation stripping, and trailing CJK prose boundary trimming
	// while still matching exact CJK filenames like `docs/方案.md`).
	matchUnquotedFile := func(rawToken string) (matchedPath string, startLine int, consumedLen int) {
		tryCand := func(slice string) (string, int, int, bool) {
			if slice == "" {
				return "", 0, 0, false
			}
			clean := normalizeMentionFilePath(slice)
			if clean != "" {
				if exact, ok := lookup.ExactFiles[clean]; ok {
					return exact, 0, len(slice), true
				}
				if uniq, ok := lookup.UniqueFileBase[clean]; ok {
					return uniq, 0, len(slice), true
				}
			}
			basePath, lineNum, suffixLen := parseOptionalMentionLineSuffix(slice)
			if suffixLen > 0 {
				cleanBase := normalizeMentionFilePath(basePath)
				if cleanBase != "" {
					if exact, ok := lookup.ExactFiles[cleanBase]; ok {
						return exact, lineNum, len(slice), true
					}
					if uniq, ok := lookup.UniqueFileBase[cleanBase]; ok {
						return uniq, lineNum, len(slice), true
					}
				}
			}
			return "", 0, 0, false
		}

		// 1) Try full token and ASCII trailing-punctuation stripped variant first
		// so exact CJK filenames (e.g. "docs/方案.md") win over shorter prefixes.
		if p, ln, n, ok := tryCand(rawToken); ok {
			return p, ln, n
		}
		trimmed := strings.TrimRight(rawToken, ",.;:!?)]}")
		if trimmed != rawToken {
			if p, ln, n, ok := tryCand(trimmed); ok {
				return p, ln, n
			}
		}

		// 2) If token contains CJK runes glued after a file path (e.g. "app.go这个文件"),
		// scan backward across CJK rune boundaries to find the longest matching prefix.
		for end := len(trimmed); end > 0; {
			r, sz := utf8.DecodeLastRuneInString(trimmed[:end])
			if !IsCJKWordRune(r) {
				break
			}
			end -= sz
			prefix := strings.TrimRight(trimmed[:end], ",.;:!?)]}")
			if p, ln, n, ok := tryCand(prefix); ok {
				return p, ln, n
			}
		}
		return "", 0, 0
	}

	// 2. Resolve unbracketed @<sessionID> mentions against SessionByID.
	if len(lookup.SessionByID) > 0 {
		sessScan := string(remaining)
		for pos := 0; pos < len(sessScan); {
			rel := strings.IndexByte(sessScan[pos:], '@')
			if rel < 0 {
				break
			}
			atIdx := pos + rel
			if atIdx+1 < len(sessScan) && (sessScan[atIdx+1] == '[' || sessScan[atIdx+1] == '"') {
				closeCh := byte(']')
				if sessScan[atIdx+1] == '"' {
					closeCh = '"'
				}
				searchEnd := len(sessScan)
				if nlRel := strings.IndexAny(sessScan[atIdx+2:], "\r\n"); nlRel >= 0 {
					searchEnd = atIdx + 2 + nlRel
				}
				if closeRel := strings.IndexByte(sessScan[atIdx+2:searchEnd], closeCh); closeRel >= 0 {
					pos = atIdx + 2 + closeRel + 1
					continue
				}
			}
			if atIdx > 0 {
				prevRune, _ := utf8.DecodeLastRuneInString(sessScan[:atIdx])
				if !IsMentionPrefixBoundary(prevRune) {
					pos = atIdx + 1
					continue
				}
			}
			tokEnd := atIdx + 1
			for tokEnd < len(sessScan) {
				r, sz := utf8.DecodeRuneInString(sessScan[tokEnd:])
				if isFileMentionStopRune(r) || IsCJKWordRune(r) {
					break
				}
				tokEnd += sz
			}
			raw := sessScan[atIdx+1 : tokEnd]
			trimmed := strings.TrimRight(raw, ",.;:!?)]}")
			matched := false
			for _, cand := range []string{raw, trimmed} {
				if cand == "" {
					continue
				}
				if ref, ok := lookup.SessionByID[strings.ToLower(cand)]; ok {
					end := atIdx + 1 + len(cand)
					addSession(atIdx, end, ref)
					maskRange(atIdx, end)
					matched = true
					break
				}
			}
			if matched {
				pos = tokEnd
			} else {
				pos = max(atIdx+1, tokEnd)
			}
		}
	}

	// 3. Resolve unquoted @file mentions against ExactFiles and UniqueFileBase.
	if len(lookup.ExactFiles) > 0 || len(lookup.UniqueFileBase) > 0 {
		fileScan := string(remaining)
		for pos := 0; pos < len(fileScan); {
			rel := strings.IndexByte(fileScan[pos:], '@')
			if rel < 0 {
				break
			}
			atIdx := pos + rel
			// Skip unmatched @[...] or @"..." spans so inner text cannot match @file.
			if atIdx+1 < len(fileScan) && (fileScan[atIdx+1] == '[' || fileScan[atIdx+1] == '"') {
				closeCh := byte(']')
				if fileScan[atIdx+1] == '"' {
					closeCh = '"'
				}
				searchEnd := len(fileScan)
				if nlRel := strings.IndexAny(fileScan[atIdx+2:], "\r\n"); nlRel >= 0 {
					searchEnd = atIdx + 2 + nlRel
				}
				if closeRel := strings.IndexByte(fileScan[atIdx+2:searchEnd], closeCh); closeRel >= 0 {
					pos = atIdx + 2 + closeRel + 1
					continue
				}
			}
			if atIdx > 0 {
				prevRune, _ := utf8.DecodeLastRuneInString(fileScan[:atIdx])
				if !IsMentionPrefixBoundary(prevRune) {
					pos = atIdx + 1
					continue
				}
			}
			tokEnd := atIdx + 1
			for tokEnd < len(fileScan) {
				r, sz := utf8.DecodeRuneInString(fileScan[tokEnd:])
				if isFileMentionStopRune(r) {
					break
				}
				tokEnd += sz
			}
			raw := fileScan[atIdx+1 : tokEnd]
			if raw != "" {
				if matchedPath, lineNum, consumedLen := matchUnquotedFile(raw); matchedPath != "" && consumedLen > 0 {
					end := atIdx + 1 + consumedLen
					addFile(atIdx, end, matchedPath, lineNum)
					maskRange(atIdx, end)
					pos = end
					continue
				}
			}
			pos = max(atIdx+1, tokEnd)
		}
	}

	if len(spans) > 1 {
		sort.Slice(spans, func(i, j int) bool {
			if spans[i].Start != spans[j].Start {
				return spans[i].Start < spans[j].Start
			}
			return spans[i].End < spans[j].End
		})
	}
	return spans, attachments
}

// BuildBubbleMentionLookup builds a MentionLookup scoped strictly to the attachments
// (and optional inline annotations / fallback chip labels) present on a persisted user
// message, so timeline highlighting never produces false positives on unrelated `@text`.
func BuildBubbleMentionLookup(rawAtts []ContextAttachment, annotations []InlineAnnotation, fallbackChips []string) MentionLookup {
	lookup := MentionLookup{
		SessionByID:       make(map[string]MentionSessionRef),
		SessionByLabel:    make(map[string]MentionSessionRef),
		SessionByTitle:    make(map[string]MentionSessionRef),
		SessionByRawTitle: make(map[string]MentionSessionRef),
		Roles:             make(map[string]MentionRoleRef),
		ExactFiles:        make(map[string]string),
		UniqueFileBase:    make(map[string]string),
		Images:            BuildMentionImagesMap(rawAtts),
	}

	baseCount := make(map[string]int)
	registerFile := func(fp string) {
		clean := normalizeMentionFilePath(fp)
		if clean == "" {
			return
		}
		lookup.ExactFiles[clean] = clean
		if strings.HasSuffix(clean, "/") {
			trimmed := strings.TrimRight(clean, "/")
			if trimmed != "" && strings.ContainsRune(trimmed, '/') {
				if _, exists := lookup.ExactFiles[trimmed]; !exists {
					lookup.ExactFiles[trimmed] = clean
				}
			}
			b := MentionPathDisplayBase(clean)
			if b != "" && b != "/" {
				baseCount[b]++
				if baseCount[b] == 1 {
					lookup.UniqueFileBase[b] = clean
				} else {
					delete(lookup.UniqueFileBase, b)
				}
			}
			return
		}
		b := path.Base(clean)
		if b != "" && b != "." && b != "/" {
			baseCount[b]++
			if baseCount[b] == 1 {
				lookup.UniqueFileBase[b] = clean
			} else {
				delete(lookup.UniqueFileBase, b)
			}
		}
	}

	registerSession := func(id, title string) {
		id = strings.TrimSpace(id)
		title = strings.TrimSpace(title)
		if id == "" && title == "" {
			return
		}
		if id == "" {
			id = title
		}
		if title == "" {
			title = id
		}
		ref := MentionSessionRef{ID: id, Title: title}
		lookup.SessionByID[strings.ToLower(id)] = ref
		san := SanitizeSessionMentionLabel(title, id)
		if san != "" {
			lookup.SessionByTitle[strings.ToLower(san)] = ref
			if shortID := ShortSessionMentionID(id); shortID != "" {
				lookup.SessionByLabel[strings.ToLower(san+" ("+shortID+")")] = ref
			}
		}
		lookup.SessionByRawTitle[strings.ToLower(title)] = ref
	}

	for _, att := range rawAtts {
		kind := strings.ToLower(strings.TrimSpace(att.Kind))
		switch kind {
		case ContextAttachmentSession:
			registerSession(att.Path, att.Content)
		case ContextAttachmentRole:
			name := CanonicalRoleName(att.Path)
			if name != "" {
				lookup.Roles[name] = MentionRoleRef{
					Name:          name,
					TargetSummary: strings.TrimSpace(att.Content),
				}
			}
		case "", ContextAttachmentFile, "image", "diff", "symbol":
			registerFile(att.Path)
		}
	}
	for _, ann := range annotations {
		registerFile(ann.FilePath)
	}

	// Legacy/offline fallback when only formatted chip labels are present.
	if len(rawAtts) == 0 && len(fallbackChips) > 0 {
		for _, chip := range fallbackChips {
			c := strings.TrimSpace(chip)
			if strings.HasPrefix(c, "◈ @") {
				title := strings.TrimSpace(strings.TrimPrefix(c, "◈ @"))
				registerSession(title, title)
				continue
			}
			if strings.HasPrefix(c, "@") {
				body := strings.TrimSpace(strings.TrimPrefix(c, "@"))
				basePath, _, _ := parseOptionalMentionLineSuffix(body)
				registerFile(basePath)
			}
		}
	}

	return lookup
}
