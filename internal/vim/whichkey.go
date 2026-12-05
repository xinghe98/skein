package vim

import (
	"sort"
	"time"
)

// KeyHint represents a single immediate next-key candidate under PendingHints()
// for rendering a Neovim-style which-key popup.
type KeyHint struct {
	Key        string
	Label      string
	ActionID   string
	GroupID    string
	IsGroup    bool
	CustomDesc bool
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
		if !contextInScope(k.context, e.context) {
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
			hint.CustomDesc = entry.description != "" && (entry.source == SourceTOML || entry.source == SourcePlugin)
			if actID != "" {
				hint.GroupID = ""
			}
			label := e.resolveEntryLabel(entry, actID)
			if label != "" {
				hint.Label = label
			}
		} else {
			hint.IsGroup = true
			if hint.ActionID == "" {
				groupID, groupLabel := inferWhichKeyGroup(string(e.leader), prefixTokens, nextKey)
				hint.GroupID = groupID
				if hint.Label == "" {
					hint.Label = groupLabel
				}
			}
		}
	}

	if len(byNextKey) == 0 {
		return nil
	}

	out := make([]KeyHint, 0, len(byNextKey))
	for _, h := range byNextKey {
		if h.IsGroup && h.ActionID != "" {
			h.GroupID = ""
		}
		if h.Label == "" {
			if h.ActionID != "" {
				h.Label = h.ActionID
			} else {
				_, h.Label = inferWhichKeyGroup(string(e.leader), prefixTokens, h.Key)
			}
		}
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

func inferWhichKeyGroup(leader string, prefixTokens []string, nextKey string) (groupID string, defaultLabel string) {
	if len(prefixTokens) == 1 && leader != "" && prefixTokens[0] == leader {
		switch nextKey {
		case "a":
			return "approval", "+approval"
		case "g":
			return "diff", "+diff"
		case "o":
			return "open", "+open"
		case "p":
			return "picker", "+picker"
		}
	}
	switch nextKey {
	case "[":
		return "prev", "+prev"
	case "]":
		return "next", "+next"
	case "z":
		return "fold_view", "+fold/view"
	case "y":
		return "yank", "+yank"
	case "<C-w>":
		return "window", "+window"
	default:
		return "", "+" + nextKey
	}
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
