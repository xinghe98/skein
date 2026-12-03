package vim

import (
	"sort"
	"time"
)

// KeyHint represents a single immediate next-key candidate under PendingHints()
// for rendering a Neovim-style which-key popup.
type KeyHint struct {
	Key      string
	Label    string
	ActionID string
	IsGroup  bool
}

// WhichKeyDelay returns the duration after an incomplete prefix key before
// ShouldShowWhichKey becomes true (default 250ms).
func (e *Engine) WhichKeyDelay() time.Duration {
	return e.whichKeyDelay
}

// SetWhichKeyDelay updates the delay before which-key hints activate.
func (e *Engine) SetWhichKeyDelay(d time.Duration) {
	if d < 0 {
		d = 0
	}
	e.whichKeyDelay = d
}

// ShouldShowWhichKey reports whether an incomplete chord sequence is buffered
// and has waited at least WhichKeyDelay since the last prefix key press.
func (e *Engine) ShouldShowWhichKey(now time.Time) bool {
	if e.mode == ModeTerminal || e.pendingSeq == "" || e.pendingSince.IsZero() {
		return false
	}
	if now.Sub(e.pendingSince) < e.whichKeyDelay {
		return false
	}
	return len(e.PendingHints()) > 0
}

// PendingHints inspects the active (Mode, Context) layered over (Mode, CtxGlobal)
// for all active (non-unbound) bindings starting with e.pendingSeq, returning
// deduplicated immediate next tokens sorted lexicographically by Key.
func (e *Engine) PendingHints() []KeyHint {
	if e.pendingSeq == "" || e.activeTable == nil {
		return nil
	}
	prefixTokens := splitChordSequence(e.pendingSeq)
	if len(prefixTokens) == 0 {
		return nil
	}

	byNextKey := make(map[string]*KeyHint)
	seenSeq := make(map[string]struct{}, 32)

	for _, k := range e.activeTable.byMode[e.mode] {
		if k.context != e.context && k.context != CtxGlobal {
			continue
		}
		if _, dup := seenSeq[k.seq]; dup {
			continue
		}
		seenSeq[k.seq] = struct{}{}

		entry, ok := e.activeTable.lookup(e.mode, e.context, k.seq)
		if !ok {
			continue
		}
		if len(entry.tokens) <= len(prefixTokens) || !tokensHavePrefix(entry.tokens, prefixTokens) {
			continue
		}

		nextKey := entry.tokens[len(prefixTokens)]
		hint, exists := byNextKey[nextKey]
		if !exists {
			hint = &KeyHint{Key: nextKey}
			byNextKey[nextKey] = hint
		}

		if len(entry.tokens) == len(prefixTokens)+1 {
			actID := entry.primaryActionID()
			hint.ActionID = actID
			label := e.resolveEntryLabel(entry, actID)
			if label != "" {
				hint.Label = label
			}
		} else {
			hint.IsGroup = true
			if hint.Label == "" {
				hint.Label = "+" + nextKey
			}
		}
	}

	if len(byNextKey) == 0 {
		return nil
	}

	out := make([]KeyHint, 0, len(byNextKey))
	for _, h := range byNextKey {
		if h.Label == "" {
			if h.ActionID != "" {
				h.Label = h.ActionID
			} else {
				h.Label = "+" + h.Key
			}
		}
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

func (e *Engine) resolveEntryLabel(entry compiledBinding, actID string) string {
	if entry.description != "" {
		return entry.description
	}
	if actID != "" && e.registry != nil {
		if desc := e.registry.Description(actID); desc != "" {
			return desc
		}
	}
	if actID != "" {
		return actID
	}
	if entry.rhs != "" {
		return "→ " + entry.rhs
	}
	return ""
}
