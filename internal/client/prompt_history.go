package client

import (
	"slices"
	"strings"
)

// NormalizePromptHistory builds an ordered (oldest -> newest) list of user
// prompts from one or more ordered slices (for example: timeline user messages,
// queued turns, and optimistically submitted prompts). Outer whitespace is
// trimmed, blank entries are skipped, and consecutive duplicates are collapsed
// while retaining earlier occurrences if a prompt is reused later.
func NormalizePromptHistory(groups ...[]string) []string {
	total := 0
	for _, g := range groups {
		total += len(g)
	}
	if total == 0 {
		return nil
	}
	out := make([]string, 0, total)
	for _, g := range groups {
		for _, raw := range g {
			s := strings.TrimSpace(raw)
			if s == "" {
				continue
			}
			if len(out) > 0 && out[len(out)-1] == s {
				continue
			}
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CursorOnFirstLine reports whether cursorOffset (clamped to [0, len(text)])
// lies on the first line of text.
func CursorOnFirstLine(text string, cursorOffset int) bool {
	if cursorOffset < 0 {
		cursorOffset = 0
	}
	if cursorOffset > len(text) {
		cursorOffset = len(text)
	}
	return !strings.ContainsRune(text[:cursorOffset], '\n')
}

// CursorOnLastLine reports whether cursorOffset (clamped to [0, len(text)])
// lies on the last line of text.
func CursorOnLastLine(text string, cursorOffset int) bool {
	if cursorOffset < 0 {
		cursorOffset = 0
	}
	if cursorOffset > len(text) {
		cursorOffset = len(text)
	}
	return !strings.ContainsRune(text[cursorOffset:], '\n')
}

// PromptHistoryState tracks OMP/readline-style Up/Down prompt history browsing
// inside a single session composer. The zero value is ready to use (not browsing).
type PromptHistoryState struct {
	browsing        bool
	index           int
	savedDraft      string
	cursorUntouched bool
	snapshot        []string
}

// IsBrowsing reports whether the composer is currently displaying a recalled
// historical prompt.
func (s *PromptHistoryState) IsBrowsing() bool {
	return s != nil && s.browsing
}

// Reset exits history browsing and discards any saved draft snapshot.
func (s *PromptHistoryState) Reset() {
	if s == nil {
		return
	}
	s.browsing = false
	s.index = 0
	s.savedDraft = ""
	s.cursorUntouched = false
	s.snapshot = nil
}

// MarkCursorMoved records that the user explicitly moved the cursor inside a
// recalled prompt (via pointer click or horizontal navigation) so subsequent
// Up/Down keys traverse lines inside a multiline prompt before stepping to
// neighboring history entries.
func (s *PromptHistoryState) MarkCursorMoved() {
	if s == nil || !s.browsing {
		return
	}
	s.cursorUntouched = false
}

// StepUp handles a plain Up-arrow press in the composer.
// entries must be ordered oldest -> newest (e.g. from NormalizePromptHistory).
// selStart and selEnd are offsets in currentText (bytes in Go; code units in KMP).
func (s *PromptHistoryState) StepUp(entries []string, currentText string, selStart, selEnd int) (nextText string, handled bool) {
	if s == nil || selStart != selEnd {
		return currentText, false
	}
	if s.browsing {
		if s.index < 0 || s.index >= len(s.snapshot) || currentText != s.snapshot[s.index] {
			// Buffer was modified outside history stepping; treat as a live draft.
			s.Reset()
		}
	}

	cursor := selEnd
	if !s.browsing {
		if len(entries) == 0 {
			return currentText, false
		}
		if currentText != "" && !CursorOnFirstLine(currentText, cursor) {
			return currentText, false
		}
		s.snapshot = slices.Clone(entries)
		s.savedDraft = currentText
		s.browsing = true
		s.index = len(s.snapshot) - 1
		s.cursorUntouched = true
		return s.snapshot[s.index], true
	}

	if !s.cursorUntouched && !CursorOnFirstLine(currentText, cursor) {
		return currentText, false
	}
	if s.index > 0 {
		s.index--
		s.cursorUntouched = true
		return s.snapshot[s.index], true
	}
	return s.snapshot[0], true
}

// StepDown handles a plain Down-arrow press in the composer.
func (s *PromptHistoryState) StepDown(currentText string, selStart, selEnd int) (nextText string, handled bool) {
	if s == nil || !s.browsing || selStart != selEnd {
		return currentText, false
	}
	if s.index < 0 || s.index >= len(s.snapshot) || currentText != s.snapshot[s.index] {
		s.Reset()
		return currentText, false
	}
	cursor := selEnd
	if !s.cursorUntouched && !CursorOnLastLine(currentText, cursor) {
		return currentText, false
	}
	if s.index < len(s.snapshot)-1 {
		s.index++
		s.cursorUntouched = true
		return s.snapshot[s.index], true
	}
	restored := s.savedDraft
	s.Reset()
	return restored, true
}
