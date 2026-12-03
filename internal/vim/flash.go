package vim

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	flashPoolQwerty  = "asdfghjklqwertyuiopzxcvbnm"
	flashPoolColemak = "arstdhneioqwfpgjluyzxcvbkm"
)

// FlashSource represents a visible text block eligible for Flash jump search.
type FlashSource struct {
	ID   string
	Text string
}

// ComputeFlashTargets searches sources for non-overlapping smartcase matches of
// query and assigns conflict-free single-character jump labels from the active
// preset's home-row pool, excluding any character that immediately follows a
// match in source text (folke/flash.nvim continuation invariant).
func ComputeFlashTargets(sources []FlashSource, query string, preset Preset) []FlashTarget {
	if query == "" || len(sources) == 0 {
		return nil
	}

	caseSensitive := false
	qRunes := []rune(query)
	for _, r := range qRunes {
		if unicode.IsUpper(r) {
			caseSensitive = true
			break
		}
	}
	if !caseSensitive {
		for i, r := range qRunes {
			qRunes[i] = unicode.ToLower(r)
		}
	}

	var targets []FlashTarget
	forbidden := make(map[rune]bool, 16)
	qLen := len(qRunes)

	for _, src := range sources {
		if src.Text == "" {
			continue
		}
		tRunes, offsets := decodeRunesWithOffsets(src.Text)
		if len(tRunes) < qLen {
			continue
		}

		for i := 0; i <= len(tRunes)-qLen; {
			matched := true
			for k := 0; k < qLen; k++ {
				tr := tRunes[i+k]
				if !caseSensitive {
					tr = unicode.ToLower(tr)
				}
				if tr != qRunes[k] {
					matched = false
					break
				}
			}
			if !matched {
				i++
				continue
			}

			byteStart := offsets[i]
			endIdx := i + qLen
			byteLen := offsets[endIdx] - byteStart

			targets = append(targets, FlashTarget{
				SourceID:   src.ID,
				ByteOffset: byteStart,
				MatchLen:   byteLen,
			})

			if endIdx < len(tRunes) {
				nextR := tRunes[endIdx]
				forbidden[nextR] = true
				forbidden[unicode.ToLower(nextR)] = true
			}

			i = endIdx
		}
	}

	if len(targets) == 0 {
		return nil
	}

	pool := flashPoolQwerty
	if preset == PresetColemakNEUI {
		pool = flashPoolColemak
	}
	poolRunes := []rune(pool)
	poolIdx := 0

	for i := range targets {
		for poolIdx < len(poolRunes) && forbidden[poolRunes[poolIdx]] {
			poolIdx++
		}
		if poolIdx >= len(poolRunes) {
			break
		}
		targets[i].Label = string(poolRunes[poolIdx])
		poolIdx++
	}

	return targets
}

func decodeRunesWithOffsets(s string) ([]rune, []int) {
	runes := make([]rune, 0, len(s))
	offsets := make([]int, 0, len(s)+1)
	for idx, r := range s {
		runes = append(runes, r)
		offsets = append(offsets, idx)
	}
	offsets = append(offsets, len(s))
	return runes, offsets
}

// FlashQuery returns the active Flash jump search query.
func (e *Engine) FlashQuery() string {
	return e.flashQuery
}

// FlashTargets returns a copy of the active Flash jump targets and labels.
func (e *Engine) FlashTargets() []FlashTarget {
	if len(e.flashTargets) == 0 {
		return nil
	}
	out := make([]FlashTarget, len(e.flashTargets))
	copy(out, e.flashTargets)
	return out
}

// SetFlashState updates the current Flash search query and computed targets.
func (e *Engine) SetFlashState(query string, targets []FlashTarget) {
	e.flashQuery = query
	if len(targets) == 0 {
		e.flashTargets = nil
		return
	}
	e.flashTargets = make([]FlashTarget, len(targets))
	copy(e.flashTargets, targets)
}

// StartFlash enters ModeOverlay, snapshots visible text sources, resets any
// prior Flash query/targets, and stores the jump callback.
func (e *Engine) StartFlash(sources []FlashSource, onJump func(FlashTarget)) {
	if len(sources) == 0 {
		e.flashSources = nil
	} else {
		e.flashSources = make([]FlashSource, len(sources))
		copy(e.flashSources, sources)
	}
	e.flashOnJump = onJump
	e.SetFlashState("", nil)
	e.SetMode(ModeOverlay)
}

// HandleFlashKey processes a key chord during an interactive Flash jump session:
//   - <Esc> cancels Flash and returns to ModeNormal (active=false)
//   - <Backspace> deletes the last rune of the search query and recomputes targets
//   - A chord matching an assigned target Label invokes onJump and returns to ModeNormal
//   - Printable characters append to the search query and recompute targets
func (e *Engine) HandleFlashKey(chord KeyChord) (jumped *FlashTarget, active bool) {
	if e.mode != ModeOverlay {
		return nil, false
	}
	if chord == "" {
		return nil, true
	}

	raw := canonicalizeSpecialToken(string(chord))

	if raw == "<Esc>" {
		e.clearFlashSession()
		e.SetMode(ModeNormal)
		return nil, false
	}

	if raw == "<Backspace>" {
		if e.flashQuery != "" {
			runes := []rune(e.flashQuery)
			nextQuery := string(runes[:len(runes)-1])
			targets := ComputeFlashTargets(e.flashSources, nextQuery, e.preset)
			e.SetFlashState(nextQuery, targets)
		}
		return nil, true
	}

	if e.flashQuery != "" && len(e.flashTargets) > 0 {
		for _, t := range e.flashTargets {
			if t.Label != "" && t.Label == raw {
				hit := t
				cb := e.flashOnJump
				e.clearFlashSession()
				e.SetMode(ModeNormal)
				if cb != nil {
					cb(hit)
				}
				return &hit, false
			}
		}
	}

	if ch, ok := printableFlashChar(raw); ok {
		nextQuery := e.flashQuery + ch
		targets := ComputeFlashTargets(e.flashSources, nextQuery, e.preset)
		e.SetFlashState(nextQuery, targets)
	}

	return nil, true
}

func (e *Engine) clearFlashSession() {
	e.SetFlashState("", nil)
	e.flashSources = nil
	e.flashOnJump = nil
}

func printableFlashChar(chord string) (string, bool) {
	if chord == "<Space>" {
		return " ", true
	}
	if len(chord) > 1 && strings.HasPrefix(chord, "<") && strings.HasSuffix(chord, ">") {
		return "", false
	}
	r, size := utf8.DecodeRuneInString(chord)
	if r == utf8.RuneError || size != len(chord) || !unicode.IsPrint(r) {
		return "", false
	}
	return chord, true
}
