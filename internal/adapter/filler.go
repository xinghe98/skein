package adapter

import "strings"

// IsDegenerateToolFiller reports whether s is empty/whitespace-only or consists
// solely of 1–3 standalone placeholder dot/ellipsis runes (".", "..", "...",
// "…", "。", "·", "•"). Certain reasoning models and OpenAI/Anthropic
// compatibility gateways (e.g. kimi-k3.2-flash, deepseek-flash, grok-4.7) emit
// these filler tokens immediately before tool calls; adapters hold them while
// streaming and drop them when the message finishes as a tool-use step (or is
// whitespace-only), while flushing them losslessly if real prose follows (e.g.
// ".gitignore" or "\n\nDone").
func IsDegenerateToolFiller(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	count := 0
	for _, r := range trimmed {
		switch r {
		case '.', '。', '…', '·', '•':
			count++
			if count > 3 {
				return false
			}
		default:
			return false
		}
	}
	return count > 0
}
