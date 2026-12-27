package protocol

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// ImageMentionPrefix is the canonical opener for inline attached-image mentions (`[Image #1]`).
	ImageMentionPrefix = "[Image #"
)

// TextMayContainMention reports whether text could contain either an `@` mention
// or an inline `[Image #N]` attachment reference.
func TextMayContainMention(text string) bool {
	return strings.ContainsRune(text, '@') || strings.Contains(text, ImageMentionPrefix)
}

// IsImageContextAttachment reports whether att represents an image attachment.
// Session mentions (`kind == "session"`) and role mentions (`kind == "role"`)
// are never classified as images.
func IsImageContextAttachment(att ContextAttachment) bool {
	kind := strings.ToLower(strings.TrimSpace(att.Kind))
	if kind == ContextAttachmentSession || kind == ContextAttachmentRole {
		return false
	}
	if kind == "image" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(att.Content)), "data:image/") {
		return true
	}
	switch normalizedFileExt(att.Path) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".svg", ".heic", ".heif", ".avif":
		return true
	default:
		return false
	}
}

// FormatImageMentionToken formats a 1-based attached-image ordinal as `[Image #N]`.
func FormatImageMentionToken(index int) string {
	if index <= 0 {
		return ""
	}
	return fmt.Sprintf("[Image #%d]", index)
}

// ImageAttachmentOrdinals returns a slice aligned with atts where each entry holds
// the 1-based ordinal among image attachments (1, 2, ...), or 0 for non-image items.
func ImageAttachmentOrdinals(atts []ContextAttachment) []int {
	if len(atts) == 0 {
		return nil
	}
	out := make([]int, len(atts))
	next := 0
	for i, att := range atts {
		if IsImageContextAttachment(att) {
			next++
			out[i] = next
		}
	}
	return out
}

// ImageAttachmentOrdinalByPath returns the 1-based image ordinal for the image
// attachment whose trimmed Path matches pathKey, or 0 if not found or not an image.
func ImageAttachmentOrdinalByPath(atts []ContextAttachment, pathKey string) int {
	want := strings.TrimSpace(pathKey)
	if want == "" || len(atts) == 0 {
		return 0
	}
	next := 0
	for _, att := range atts {
		if !IsImageContextAttachment(att) {
			continue
		}
		next++
		if strings.TrimSpace(att.Path) == want {
			return next
		}
	}
	return 0
}

// BuildMentionImagesMap builds the 1-based MentionImageRef table for all image
// attachments in atts, preserving attachment order so `[Image #N]` maps 1:1
// to the Nth image chip and multimodal image block.
func BuildMentionImagesMap(atts []ContextAttachment) map[int]MentionImageRef {
	if len(atts) == 0 {
		return nil
	}
	var out map[int]MentionImageRef
	next := 0
	for _, att := range atts {
		if !IsImageContextAttachment(att) {
			continue
		}
		next++
		if out == nil {
			out = make(map[int]MentionImageRef)
		}
		p := strings.TrimSpace(att.Path)
		lbl := MentionPathDisplayBase(p)
		if lbl == "" {
			lbl = p
		}
		out[next] = MentionImageRef{
			Index: next,
			Path:  p,
			Label: lbl,
		}
	}
	return out
}

func parseImageMentionTokenAt(text string, start int) (ordinal int, end int, ok bool) {
	if start < 0 || !strings.HasPrefix(text[start:], ImageMentionPrefix) {
		return 0, 0, false
	}
	numStart := start + len(ImageMentionPrefix)
	if numStart >= len(text) || text[numStart] < '1' || text[numStart] > '9' {
		return 0, 0, false
	}
	i := numStart
	for i < len(text) && text[i] >= '0' && text[i] <= '9' && i-numStart < 9 {
		i++
	}
	if i >= len(text) || text[i] != ']' {
		return 0, 0, false
	}
	n, err := strconv.Atoi(text[numStart:i])
	if err != nil || n <= 0 {
		return 0, 0, false
	}
	return n, i + 1, true
}

func clampUTF8Boundary(s string, pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos >= len(s) {
		return len(s)
	}
	for pos > 0 && !utf8.RuneStart(s[pos]) {
		pos--
	}
	return pos
}

func isImageMentionNoLeadSpaceAfter(r rune) bool {
	switch r {
	case '(', '[', '{', '（', '【', '「', '『', '《', '"', '\'', '“', '‘':
		return true
	default:
		return false
	}
}

func isImageMentionAbsorbTrailSpaceAfter(r rune) bool {
	if isImageMentionNoLeadSpaceAfter(r) {
		return true
	}
	switch r {
	case '、', '，', '。', '；', '：', '！', '？':
		return true
	default:
		return false
	}
}

func isImageMentionNoTrailSpaceBefore(r rune) bool {
	switch r {
	case ')', ']', '}', ',', '.', ';', ':', '!', '?',
		'，', '。', '、', '；', '：', '！', '？',
		'）', '】', '」', '』', '》', '”', '’':
		return true
	default:
		return false
	}
}

// InsertImageMentionsAtRange inserts one or more `[Image #N]` tokens into text at
// UTF-8 byte selection [selStart, selEnd) with natural spacing (no double spaces,
// trailing space added when followed by prose or end-of-text so the user can keep
// typing immediately). Returns the updated text and new cursor byte offset.
func InsertImageMentionsAtRange(text string, selStart, selEnd int, ordinals []int) (string, int) {
	start := clampUTF8Boundary(text, selStart)
	end := clampUTF8Boundary(text, selEnd)
	if start > end {
		start, end = end, start
	}

	tokens := make([]string, 0, len(ordinals))
	for _, ord := range ordinals {
		if tok := FormatImageMentionToken(ord); tok != "" {
			tokens = append(tokens, tok)
		}
	}
	if len(tokens) == 0 {
		return text, end
	}

	before := text[:start]
	after := text[end:]

	needsLead := false
	if before != "" {
		prevR, _ := utf8.DecodeLastRuneInString(before)
		needsLead = !unicode.IsSpace(prevR) && !isImageMentionNoLeadSpaceAfter(prevR)
	}

	needsTrail := true
	if after != "" {
		nextR, _ := utf8.DecodeRuneInString(after)
		needsTrail = !unicode.IsSpace(nextR) && !isImageMentionNoTrailSpaceBefore(nextR)
	}

	var b strings.Builder
	if needsLead {
		b.WriteByte(' ')
	}
	for i, tok := range tokens {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(tok)
	}
	if needsTrail {
		b.WriteByte(' ')
	}
	insertion := b.String()
	return before + insertion + after, start + len(insertion)
}

// RemoveImageMentionAndRenumber deletes all `[Image #<removedOrdinal>]` tokens
// outside fenced/inline code blocks (cleaning up redundant adjacent spaces) and
// shifts `[Image #k]` -> `[Image #(k-1)]` for every k > removedOrdinal so inline
// indices remain 1:1 with the remaining image attachments. Returns the updated
// text and adjusted UTF-8 cursor byte offset.
func RemoveImageMentionAndRenumber(text string, cursor int, removedOrdinal int) (string, int) {
	cur := clampUTF8Boundary(text, cursor)
	if text == "" || removedOrdinal <= 0 || !strings.Contains(text, ImageMentionPrefix) {
		return text, cur
	}

	codeMask := computeMentionCodeMask(text)
	isInCode := func(idx int) bool {
		return codeMask != nil && idx >= 0 && idx < len(codeMask) && codeMask[idx]
	}

	out := make([]byte, 0, len(text))
	outCursor := -1

	appendLiteral := func(segStart, segEnd int) {
		if segEnd <= segStart {
			if outCursor < 0 && cur == segStart {
				outCursor = len(out)
			}
			return
		}
		if outCursor < 0 && cur >= segStart && cur <= segEnd {
			outCursor = len(out) + (cur - segStart)
		}
		out = append(out, text[segStart:segEnd]...)
	}

	pos := 0
	for pos < len(text) {
		rel := strings.Index(text[pos:], ImageMentionPrefix)
		if rel < 0 {
			appendLiteral(pos, len(text))
			break
		}
		tokStart := pos + rel
		if isInCode(tokStart) {
			nextPos := tokStart + len(ImageMentionPrefix)
			appendLiteral(pos, nextPos)
			pos = nextPos
			continue
		}
		ord, tokEnd, ok := parseImageMentionTokenAt(text, tokStart)
		if !ok || ord < removedOrdinal {
			nextPos := tokStart + len(ImageMentionPrefix)
			appendLiteral(pos, nextPos)
			pos = nextPos
			continue
		}

		if tokStart > pos {
			appendLiteral(pos, tokStart)
		}

		if ord == removedOrdinal {
			prevIsSpace := len(out) > 0 && out[len(out)-1] == ' '
			atLineStart := len(out) == 0 || out[len(out)-1] == '\n'
			prevAbsorbsTrailSpace := atLineStart
			if !prevAbsorbsTrailSpace && !prevIsSpace && len(out) > 0 {
				prevR, _ := utf8.DecodeLastRune(out)
				prevAbsorbsTrailSpace = isImageMentionAbsorbTrailSpaceAfter(prevR)
			}

			nextIsSpace := tokEnd < len(text) && text[tokEnd] == ' '
			atLineEnd := tokEnd == len(text) || text[tokEnd] == '\n' || text[tokEnd] == '\r'
			nextAbsorbsLeadSpace := atLineEnd
			if !nextAbsorbsLeadSpace && !nextIsSpace && tokEnd < len(text) {
				nextR, _ := utf8.DecodeRuneInString(text[tokEnd:])
				nextAbsorbsLeadSpace = isImageMentionNoTrailSpaceBefore(nextR)
			}

			delEnd := tokEnd
			if (prevIsSpace && nextIsSpace) || (prevAbsorbsTrailSpace && nextIsSpace) {
				delEnd++
			} else if nextAbsorbsLeadSpace && prevIsSpace {
				out = out[:len(out)-1]
				if outCursor > len(out) {
					outCursor = len(out)
				}
			}
			if outCursor < 0 && cur >= tokStart && cur <= delEnd {
				outCursor = len(out)
			}
			pos = delEnd
			continue
		}

		// ord > removedOrdinal -> decrement by 1.
		rep := FormatImageMentionToken(ord - 1)
		repStart := len(out)
		out = append(out, rep...)
		if outCursor < 0 && cur >= tokStart && cur <= tokEnd {
			if cur == tokStart {
				outCursor = repStart
			} else {
				outCursor = len(out)
			}
		}
		pos = tokEnd
	}

	if outCursor < 0 {
		outCursor = len(out)
	}
	res := string(out)
	return res, clampUTF8Boundary(res, outCursor)
}
