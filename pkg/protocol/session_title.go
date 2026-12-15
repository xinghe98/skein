package protocol

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	LocaleEnUS = "en-US"
	LocaleZhCN = "zh-CN"

	DefaultTitleEnUS = "New Thread"
	DefaultTitleZhCN = "新建会话"

	maxAutoTitleCJKRunes   = 24
	maxAutoTitleLatinRunes = 48
)

// NormalizeLocaleTag canonicalizes any BCP-47 or POSIX locale string (e.g. "zh_CN.UTF-8",
// "zh-Hans", "en_US", "en-GB") into Skein's supported title languages ("zh-CN" or "en-US").
// Returns "" for empty, "auto", "C", "POSIX", or unrecognized locale values.
func NormalizeLocaleTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip POSIX encoding/modifier suffixes such as ".UTF-8" or "@euro".
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "_", "-"))
	switch {
	case s == "" || s == "auto" || s == "c" || s == "posix":
		return ""
	case s == "zh" || strings.HasPrefix(s, "zh-"):
		return LocaleZhCN
	case s == "en" || strings.HasPrefix(s, "en-"):
		return LocaleEnUS
	default:
		return ""
	}
}

// DefaultSessionTitle returns the localized default placeholder title for a new session.
func DefaultSessionTitle(locale string) string {
	if NormalizeLocaleTag(locale) == LocaleZhCN {
		return DefaultTitleZhCN
	}
	return DefaultTitleEnUS
}

// IsPlaceholderSessionTitle reports whether title is empty or a generic untitled placeholder.
func IsPlaceholderSessionTitle(title string) bool {
	s := strings.ToLower(strings.TrimSpace(title))
	switch s {
	case "", "new thread", "new session", "untitled", "untitled session", "新建会话", "未命名会话":
		return true
	default:
		return false
	}
}

// IsCasualGreetingTitle reports whether title is a brief conversational greeting that
// should automatically upgrade once the user sends a substantive task prompt.
func IsCasualGreetingTitle(title string) bool {
	s := strings.TrimSpace(title)
	s = strings.TrimRight(s, " \t!！。.?？~～,，")
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "hi", "hello", "hey", "yo", "hola", "greetings", "greeting", "casual greeting",
		"good morning", "good afternoon", "good evening", "test", "ping",
		"你好", "您好", "哈喽", "嗨", "在吗", "在不在", "早", "早安", "早上好", "下午好", "晚上好", "测试", "日常问候":
		return true
	default:
		return false
	}
}

// TitleContainsHan reports whether title contains at least one CJK Han ideograph.
func TitleContainsHan(title string) bool {
	for _, r := range title {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// TitleMatchesLocale reports whether title is written in the requested Skein locale
// ("zh-CN" requires CJK Han characters; "en-US" requires non-Han text with ASCII alphanumeric content).
func TitleMatchesLocale(title, locale string) bool {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return false
	}
	switch NormalizeLocaleTag(locale) {
	case LocaleZhCN:
		return TitleContainsHan(trimmed)
	default:
		if TitleContainsHan(trimmed) {
			return false
		}
		for _, r := range trimmed {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				return true
			}
		}
		return false
	}
}

// DeriveSessionAutoTitle extracts a clean, concise session title from a user prompt and/or
// attachments, respecting locale for localized attachment fallbacks and truncation widths.
func DeriveSessionAutoTitle(prompt string, attachments []ContextAttachment, locale string) string {
	normLocale := NormalizeLocaleTag(locale)
	cleaned := cleanPromptForAutoTitle(prompt)
	if cleaned != "" {
		return truncateAutoTitle(cleaned)
	}

	// Attachment-only turn: generate a clean localized fallback title.
	var firstFile string
	hasSession := false
	for _, att := range attachments {
		kind := strings.ToLower(strings.TrimSpace(att.Kind))
		if kind == ContextAttachmentSession {
			hasSession = true
			continue
		}
		if kind == ContextAttachmentRole || kind == "peer_awareness" {
			continue
		}
		if p := strings.TrimSpace(att.Path); p != "" && firstFile == "" {
			norm := strings.ReplaceAll(p, "\\", "/")
			base := strings.TrimSpace(path.Base(norm))
			if base != "" && base != "." && base != "/" {
				firstFile = base
			}
		}
	}

	if firstFile != "" {
		if normLocale == LocaleZhCN {
			return truncateAutoTitle("查看 " + firstFile)
		}
		return truncateAutoTitle("Inspect " + firstFile)
	}
	if hasSession {
		if normLocale == LocaleZhCN {
			return "协同会话"
		}
		return "Peer Session"
	}
	if len(attachments) > 0 {
		if normLocale == LocaleZhCN {
			return "附件分析"
		}
		return "Attachment Analysis"
	}
	return DefaultSessionTitle(normLocale)
}

// ShouldAcceptUpstreamAutoTitle decides whether a harness-emitted session title update
// (e.g. ACP SessionInfoUpdate, Codex thread/name/updated, OMP setTitle) should replace
// currentTitle given the session's target locale ("zh-CN" or "en-US") and whether the
// user has explicitly renamed the session.
func ShouldAcceptUpstreamAutoTitle(currentTitle, upstreamTitle, locale string, userLocked bool) bool {
	if userLocked {
		return false
	}
	cand := strings.TrimSpace(upstreamTitle)
	if cand == "" || IsPlaceholderSessionTitle(cand) {
		return false
	}
	cur := strings.TrimSpace(currentTitle)
	if strings.EqualFold(cur, cand) {
		return false
	}

	curIsPlaceholder := IsPlaceholderSessionTitle(cur)
	curIsGreeting := IsCasualGreetingTitle(cur)
	candIsGreeting := IsCasualGreetingTitle(cand)

	// Never degrade a substantive title (or even a localized greeting) into a generic
	// greeting label such as "Casual Greeting".
	if candIsGreeting && !curIsPlaceholder {
		return false
	}

	normLocale := NormalizeLocaleTag(locale)
	if normLocale == LocaleZhCN {
		if TitleContainsHan(cand) {
			return true
		}
		// Upstream emitted a non-Chinese (e.g. English) title while the system locale is zh-CN.
		// Never overwrite an existing Chinese title (or placeholder with a generic greeting).
		if TitleContainsHan(cur) {
			return false
		}
		if curIsPlaceholder {
			return false
		}
		// Current title itself has no Chinese (e.g. user wrote an English prompt): allow a
		// concise non-greeting summary.
		return !candIsGreeting
	}

	// Target locale is en-US (default).
	if !TitleContainsHan(cand) {
		if candIsGreeting && !curIsPlaceholder && !curIsGreeting {
			return false
		}
		return true
	}
	// Upstream emitted a Chinese title while system locale is en-US: never overwrite an
	// already-English title; only accept if current title is still a placeholder.
	return curIsPlaceholder
}

// ShouldAutoNameFromPrompt reports whether a session's current title should be updated from
// an incoming user prompt (when not user-locked).
func ShouldAutoNameFromPrompt(currentTitle, derivedTitle string, userLocked bool) bool {
	if userLocked {
		return false
	}
	derived := strings.TrimSpace(derivedTitle)
	if derived == "" || IsPlaceholderSessionTitle(derived) {
		return false
	}
	cur := strings.TrimSpace(currentTitle)
	if IsPlaceholderSessionTitle(cur) {
		return true
	}
	if IsCasualGreetingTitle(cur) && !IsCasualGreetingTitle(derived) {
		return true
	}
	return false
}

func cleanPromptForAutoTitle(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = stripXMLContextBlocks(s)

	// Pick the first non-empty, non-fence line.
	lines := strings.Split(s, "\n")
	var firstLine string
	inFence := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || t == "" {
			continue
		}
		firstLine = t
		break
	}
	if firstLine == "" {
		return ""
	}

	firstLine = stripMarkdownLinksToLabel(firstLine)
	// Strip leading heading/blockquote/bullet markers.
	for {
		trimmed := strings.TrimSpace(firstLine)
		switch {
		case strings.HasPrefix(trimmed, "#"):
			rest := strings.TrimLeft(trimmed, "#")
			if strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "\t") {
				firstLine = strings.TrimSpace(rest)
				continue
			}
		case strings.HasPrefix(trimmed, ">"):
			firstLine = strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			continue
		case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ "):
			firstLine = strings.TrimSpace(trimmed[2:])
			continue
		}
		firstLine = trimmed
		break
	}

	// Strip inline code backticks and bold/strikethrough delimiters cleanly.
	firstLine = strings.ReplaceAll(firstLine, "`", "")
	firstLine = strings.ReplaceAll(firstLine, "**", "")
	firstLine = strings.ReplaceAll(firstLine, "__", "")
	firstLine = strings.ReplaceAll(firstLine, "~~", "")

	// Collapse internal whitespace.
	fields := strings.Fields(firstLine)
	if len(fields) == 0 {
		return ""
	}
	joined := strings.Join(fields, " ")

	// If the line contains multiple sentences, stop cleanly after the first sentence when
	// it already carries enough substance.
	if sentence := firstMeaningfulSentence(joined); sentence != "" {
		joined = sentence
	}
	return strings.TrimSpace(joined)
}

func stripXMLContextBlocks(s string) string {
	for _, tag := range []string{"context_attachment", "skein_workspace_peers", "skein_mentioned_session"} {
		openPrefix := "<" + tag
		closeTag := "</" + tag + ">"
		for {
			start := strings.Index(s, openPrefix)
			if start < 0 {
				break
			}
			end := strings.Index(s[start:], closeTag)
			if end < 0 {
				break
			}
			s = s[:start] + " " + s[start+end+len(closeTag):]
		}
	}
	return s
}

func stripMarkdownLinksToLabel(s string) string {
	if !strings.Contains(s, "](") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == '[' {
			closeBr := strings.IndexByte(s[i+1:], ']')
			if closeBr > 0 {
				brPos := i + 1 + closeBr
				if brPos+1 < len(s) && s[brPos+1] == '(' {
					closeParen := findMatchingLinkParen(s, brPos+1)
					if closeParen > brPos+1 {
						b.WriteString(s[i+1 : brPos])
						i = closeParen + 1
						continue
					}
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func findMatchingLinkParen(s string, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func firstMeaningfulSentence(s string) string {
	runes := []rune(s)
	minRunes := 8
	if !TitleContainsHan(s) {
		minRunes = 16
	}
	for i, r := range runes {
		if i+1 < minRunes {
			continue
		}
		switch r {
		case '。', '！', '？', '；':
			return strings.TrimSpace(string(runes[:i]))
		case '.', '!', '?':
			if i+1 < len(runes) && runes[i+1] == ' ' {
				return strings.TrimSpace(string(runes[:i]))
			}
		}
	}
	return s
}

func truncateAutoTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	limit := maxAutoTitleLatinRunes
	if TitleContainsHan(s) {
		limit = maxAutoTitleCJKRunes
	}
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	cut := runes[:limit]
	// For Latin/English titles, avoid cutting mid-word when a space is nearby.
	if !TitleContainsHan(s) {
		for i := len(cut) - 1; i >= limit/2; i-- {
			if cut[i] == ' ' {
				cut = cut[:i]
				break
			}
		}
	}
	trimmed := strings.TrimRight(string(cut), " \t,，、;；:：-—")
	if trimmed == "" {
		trimmed = string(runes[:limit])
	}
	return trimmed + "…"
}
