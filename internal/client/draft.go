package client

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultDraftSnippetMaxRunes = 120

// ComposerDraft represents unsent local composer content (text and/or attachments)
// retained per session or per unsent new-session draft.
type ComposerDraft struct {
	Text        string                       `json:"text,omitempty"`
	Attachments []protocol.ContextAttachment `json:"attachments,omitempty"`
	UpdatedAtMs int64                        `json:"updated_at_ms,omitempty"`
}

// HasComposerDraftContent reports whether the composer holds any meaningful unsent
// text (non-whitespace) or at least one staged attachment.
func HasComposerDraftContent(text string, attachments []protocol.ContextAttachment) bool {
	return strings.TrimSpace(text) != "" || len(attachments) > 0
}

// NormalizeComposerDraftText collapses whitespace (including newlines and tabs)
// into single spaces, trims outer whitespace, and truncates cleanly at maxRunes.
func NormalizeComposerDraftText(text string, maxRunes int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = defaultDraftSnippetMaxRunes
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	inSpace := false
	runesWritten := 0
	truncated := false
	for _, r := range trimmed {
		if unicode.IsSpace(r) {
			if !inSpace && runesWritten > 0 {
				if runesWritten >= maxRunes {
					truncated = true
					break
				}
				b.WriteByte(' ')
				runesWritten++
				inSpace = true
			}
			continue
		}
		inSpace = false
		if runesWritten >= maxRunes {
			truncated = true
			break
		}
		b.WriteRune(r)
		runesWritten++
	}
	out := strings.TrimRight(b.String(), " ")
	if truncated {
		return out + "…"
	}
	return out
}

// FormatComposerDraftSnippet builds a single-line preview snippet for sidebar /
// session-list display alongside the localized "[Draft]" / "[草稿]" prefix.
// Returns (false, "") when neither non-whitespace text nor attachments exist.
func FormatComposerDraftSnippet(text string, attachments []protocol.ContextAttachment, locale string) (bool, string) {
	if !HasComposerDraftContent(text, attachments) {
		return false, ""
	}
	if normalized := NormalizeComposerDraftText(text, defaultDraftSnippetMaxRunes); normalized != "" {
		return true, normalized
	}
	zh := isDraftChineseLocale(locale)
	if len(attachments) == 1 {
		label := draftAttachmentLabel(attachments[0], zh)
		return true, label
	}
	if zh {
		return true, fmt.Sprintf("[%d 个附件]", len(attachments))
	}
	return true, fmt.Sprintf("[%d attachments]", len(attachments))
}

func isDraftChineseLocale(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
}

func isDraftImageAttachment(att protocol.ContextAttachment) bool {
	kind := strings.ToLower(strings.TrimSpace(att.Kind))
	if kind == "image" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(att.Content)), "data:image/") {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(strings.TrimSpace(att.Path), "\\", "/")))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".heic", ".avif":
		return true
	default:
		return false
	}
}

func draftAttachmentLabel(att protocol.ContextAttachment, zh bool) string {
	kind := strings.ToLower(strings.TrimSpace(att.Kind))
	if kind == protocol.ContextAttachmentSession || kind == protocol.ContextAttachmentRole {
		if label := strings.TrimSpace(att.Content); label != "" {
			return "[" + NormalizeComposerDraftText(label, 48) + "]"
		}
	}
	if rawPath := strings.TrimSpace(att.Path); rawPath != "" {
		norm := strings.ReplaceAll(rawPath, "\\", "/")
		if base := strings.TrimSpace(path.Base(norm)); base != "" && base != "." && base != "/" {
			return "[" + NormalizeComposerDraftText(base, 48) + "]"
		}
	}
	if isDraftImageAttachment(att) {
		if zh {
			return "[图片]"
		}
		return "[Image]"
	}
	if zh {
		return "[附件]"
	}
	return "[Attachment]"
}
