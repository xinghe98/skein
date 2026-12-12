package protocol

import (
	"math"
	"strings"
)

// ModelPricing defines offline USD reference pricing per 1,000,000 tokens.
// Used solely as a local fallback when a harness reports token counts without
// an exact USD cost; Skein never queries external billing or balance APIs.
type ModelPricing struct {
	InputPerMTok      float64
	OutputPerMTok     float64
	CacheReadPerMTok  float64
	CacheWritePerMTok float64
}

type pricingRule struct {
	prefix  string
	pricing ModelPricing
}

// builtinModelPricing lists well-known model prefixes sorted from more specific
// to less specific so longest/most-specific prefix matches deterministically.
// Prices are standard public API reference rates (USD / 1M tokens).
var builtinModelPricing = []pricingRule{
	// Anthropic Claude 4 / 3.x family
	{prefix: "claude-opus-4-6", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25}},
	{prefix: "claude-opus-4-5", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25}},
	{prefix: "claude-opus-4-1", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 75.0, CacheReadPerMTok: 1.50, CacheWritePerMTok: 18.75}},
	{prefix: "claude-opus-4", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 75.0, CacheReadPerMTok: 1.50, CacheWritePerMTok: 18.75}},
	{prefix: "claude-sonnet-4-6", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75}},
	{prefix: "claude-sonnet-4-5", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75}},
	{prefix: "claude-sonnet-4", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75}},
	{prefix: "claude-haiku-4-5", pricing: ModelPricing{InputPerMTok: 1.0, OutputPerMTok: 5.0, CacheReadPerMTok: 0.10, CacheWritePerMTok: 1.25}},
	{prefix: "claude-3-7-sonnet", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75}},
	{prefix: "claude-3-5-sonnet", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75}},
	{prefix: "claude-3-5-haiku", pricing: ModelPricing{InputPerMTok: 0.80, OutputPerMTok: 4.0, CacheReadPerMTok: 0.08, CacheWritePerMTok: 1.0}},
	{prefix: "claude-3-opus", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 75.0, CacheReadPerMTok: 1.50, CacheWritePerMTok: 18.75}},

	// OpenAI GPT-5 / Codex / GPT-4 / o-series
	{prefix: "gpt-5.4-nano", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 1.25, CacheReadPerMTok: 0.02, CacheWritePerMTok: 0.20}},
	{prefix: "gpt-5.4-mini", pricing: ModelPricing{InputPerMTok: 0.75, OutputPerMTok: 4.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.75}},
	{prefix: "gpt-5.4", pricing: ModelPricing{InputPerMTok: 2.50, OutputPerMTok: 15.0, CacheReadPerMTok: 0.25, CacheWritePerMTok: 2.50}},
	{prefix: "gpt-5.3-codex", pricing: ModelPricing{InputPerMTok: 1.75, OutputPerMTok: 14.0, CacheReadPerMTok: 0.175, CacheWritePerMTok: 1.75}},
	{prefix: "gpt-5.2-codex", pricing: ModelPricing{InputPerMTok: 1.75, OutputPerMTok: 14.0, CacheReadPerMTok: 0.175, CacheWritePerMTok: 1.75}},
	{prefix: "gpt-5.2-pro", pricing: ModelPricing{InputPerMTok: 21.0, OutputPerMTok: 168.0, CacheReadPerMTok: 2.10, CacheWritePerMTok: 21.0}},
	{prefix: "gpt-5.2", pricing: ModelPricing{InputPerMTok: 1.75, OutputPerMTok: 14.0, CacheReadPerMTok: 0.175, CacheWritePerMTok: 1.75}},
	{prefix: "gpt-5.1-codex-mini", pricing: ModelPricing{InputPerMTok: 0.25, OutputPerMTok: 2.0, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.25}},
	{prefix: "gpt-5.1-codex", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25}},
	{prefix: "gpt-5.1", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25}},
	{prefix: "gpt-5-codex", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25}},
	{prefix: "gpt-5-nano", pricing: ModelPricing{InputPerMTok: 0.05, OutputPerMTok: 0.40, CacheReadPerMTok: 0.005, CacheWritePerMTok: 0.05}},
	{prefix: "gpt-5-mini", pricing: ModelPricing{InputPerMTok: 0.25, OutputPerMTok: 2.0, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.25}},
	{prefix: "gpt-5", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25}},
	{prefix: "gpt-4.1-nano", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.40, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10}},
	{prefix: "gpt-4.1-mini", pricing: ModelPricing{InputPerMTok: 0.40, OutputPerMTok: 1.60, CacheReadPerMTok: 0.10, CacheWritePerMTok: 0.40}},
	{prefix: "gpt-4.1", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 8.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 2.0}},
	{prefix: "gpt-4o-mini", pricing: ModelPricing{InputPerMTok: 0.15, OutputPerMTok: 0.60, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.15}},
	{prefix: "gpt-4o", pricing: ModelPricing{InputPerMTok: 2.50, OutputPerMTok: 10.0, CacheReadPerMTok: 1.25, CacheWritePerMTok: 2.50}},
	{prefix: "codex-mini", pricing: ModelPricing{InputPerMTok: 1.50, OutputPerMTok: 6.0, CacheReadPerMTok: 0.375, CacheWritePerMTok: 1.50}},
	{prefix: "o4-mini", pricing: ModelPricing{InputPerMTok: 1.10, OutputPerMTok: 4.40, CacheReadPerMTok: 0.275, CacheWritePerMTok: 1.10}},
	{prefix: "o3-mini", pricing: ModelPricing{InputPerMTok: 1.10, OutputPerMTok: 4.40, CacheReadPerMTok: 0.55, CacheWritePerMTok: 1.10}},
	{prefix: "o3-pro", pricing: ModelPricing{InputPerMTok: 20.0, OutputPerMTok: 80.0, CacheReadPerMTok: 5.0, CacheWritePerMTok: 20.0}},
	{prefix: "o3", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 8.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 2.0}},
	{prefix: "o1-mini", pricing: ModelPricing{InputPerMTok: 1.10, OutputPerMTok: 4.40, CacheReadPerMTok: 0.55, CacheWritePerMTok: 1.10}},
	{prefix: "o1", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 60.0, CacheReadPerMTok: 7.50, CacheWritePerMTok: 15.0}},

	// Google Gemini family
	{prefix: "gemini-3.1-pro", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 12.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.0}},
	{prefix: "gemini-3-pro", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 12.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.0}},
	{prefix: "gemini-3-flash", pricing: ModelPricing{InputPerMTok: 0.50, OutputPerMTok: 3.0, CacheReadPerMTok: 0.05, CacheWritePerMTok: 0.50}},
	{prefix: "gemini-2.5-pro", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.31, CacheWritePerMTok: 1.25}},
	{prefix: "gemini-2.5-flash-lite", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.40, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10}},
	{prefix: "gemini-2.5-flash", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 2.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.30}},
	{prefix: "gemini-2.0-flash", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.40, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10}},

	// DeepSeek
	{prefix: "deepseek-reasoner", pricing: ModelPricing{InputPerMTok: 0.55, OutputPerMTok: 2.19, CacheReadPerMTok: 0.14, CacheWritePerMTok: 0.55}},
	{prefix: "deepseek-r1", pricing: ModelPricing{InputPerMTok: 0.55, OutputPerMTok: 2.19, CacheReadPerMTok: 0.14, CacheWritePerMTok: 0.55}},
	{prefix: "deepseek-chat", pricing: ModelPricing{InputPerMTok: 0.27, OutputPerMTok: 1.10, CacheReadPerMTok: 0.07, CacheWritePerMTok: 0.27}},
	{prefix: "deepseek-v3", pricing: ModelPricing{InputPerMTok: 0.27, OutputPerMTok: 1.10, CacheReadPerMTok: 0.07, CacheWritePerMTok: 0.27}},

	// xAI Grok
	{prefix: "grok-code-fast", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 1.50, CacheReadPerMTok: 0.02, CacheWritePerMTok: 0.20}},
	{prefix: "grok-4-fast", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 0.50, CacheReadPerMTok: 0.05, CacheWritePerMTok: 0.20}},
	{prefix: "grok-4", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.75, CacheWritePerMTok: 3.0}},
	{prefix: "grok-3-mini", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 0.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.30}},
	{prefix: "grok-3", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.75, CacheWritePerMTok: 3.0}},

	// Qwen / Moonshot / Zhipu / MiniMax / Mistral
	{prefix: "qwen3-coder", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheReadPerMTok: 0.06, CacheWritePerMTok: 0.30}},
	{prefix: "qwen-max", pricing: ModelPricing{InputPerMTok: 1.60, OutputPerMTok: 6.40, CacheReadPerMTok: 0.40, CacheWritePerMTok: 1.60}},
	{prefix: "kimi-k2", pricing: ModelPricing{InputPerMTok: 0.60, OutputPerMTok: 2.50, CacheReadPerMTok: 0.15, CacheWritePerMTok: 0.60}},
	{prefix: "glm-4.7", pricing: ModelPricing{InputPerMTok: 0.60, OutputPerMTok: 2.20, CacheReadPerMTok: 0.11, CacheWritePerMTok: 0.60}},
	{prefix: "glm-4.5", pricing: ModelPricing{InputPerMTok: 0.60, OutputPerMTok: 2.20, CacheReadPerMTok: 0.11, CacheWritePerMTok: 0.60}},
	{prefix: "minimax-m2", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheReadPerMTok: 0.03, CacheWritePerMTok: 0.30}},
	{prefix: "devstral", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.30, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10}},
	{prefix: "mistral-large", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 6.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 2.0}},
}

// normalizeModelForPricing extracts the canonical lowercase model slug for
// pricing lookup (stripping provider/routing prefixes, tags, and dotted
// minor version variations like claude-sonnet-4.5 -> claude-sonnet-4-5).
func normalizeModelForPricing(raw string) (slug string, isFree bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}
	if strings.HasSuffix(s, ":free") {
		isFree = true
		s = strings.TrimSuffix(s, ":free")
	}
	// Strip tag suffixes like ":latest" or "@20250514".
	if idx := strings.IndexAny(s, ":@"); idx > 0 {
		s = s[:idx]
	}
	// Use basename after last '/' so "anthropic/claude-sonnet-4-5" or
	// "openrouter/openai/gpt-5.3-codex" matches its upstream model slug.
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	s = strings.TrimSpace(s)
	// Normalize "claude-sonnet-4.5" -> "claude-sonnet-4-5" (Claude models often use dots or dashes).
	if strings.HasPrefix(s, "claude-") {
		s = strings.ReplaceAll(s, ".", "-")
	}
	return s, isFree
}

// LookupModelPricing resolves built-in offline USD pricing per 1M tokens for modelID.
// Returns (zero, false) for unrecognized/local models so callers never fabricate spend.
func LookupModelPricing(modelID string) (ModelPricing, bool) {
	slug, isFree := normalizeModelForPricing(modelID)
	if slug == "" {
		return ModelPricing{}, false
	}
	if isFree {
		return ModelPricing{}, true
	}

	bestLen := -1
	var best ModelPricing
	for _, rule := range builtinModelPricing {
		if matchesModelPrefix(slug, rule.prefix) && len(rule.prefix) > bestLen {
			bestLen = len(rule.prefix)
			best = rule.pricing
		}
	}
	if bestLen > 0 {
		return best, true
	}
	return ModelPricing{}, false
}

func matchesModelPrefix(slug, prefix string) bool {
	if !strings.HasPrefix(slug, prefix) {
		return false
	}
	if len(slug) == len(prefix) {
		return true
	}
	next := slug[len(prefix)]
	return next == '-' || next == '_' || next == '.' || next == ' '
}

// EstimateUsageCost resolves the USD cost and provenance ("reported" | "estimated" | "unknown")
// for a completed turn's TokenUsage using ONLY harness-reported cost or built-in offline rates.
func EstimateUsageCost(harness HarnessKind, modelID string, u TokenUsage) (float64, string) {
	if u.CostUSD > 0 && !math.IsNaN(u.CostUSD) && !math.IsInf(u.CostUSD, 0) {
		src := normalizeCostSource(u.CostSource)
		if src == "" {
			src = UsageCostSourceReported
		}
		return roundCostUSD(u.CostUSD), src
	}

	pricing, ok := LookupModelPricing(modelID)
	if !ok {
		return 0, UsageCostSourceUnknown
	}

	uncachedIn, cacheRead, cacheWrite, outTok, reasonTok := EffectiveTokenComponents(harness, u)
	billedOut := outTok + reasonTok
	const million = 1_000_000.0
	cost := (float64(uncachedIn)*pricing.InputPerMTok +
		float64(cacheRead)*pricing.CacheReadPerMTok +
		float64(cacheWrite)*pricing.CacheWritePerMTok +
		float64(billedOut)*pricing.OutputPerMTok) / million
	if cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
		cost = 0
	}
	return roundCostUSD(cost), UsageCostSourceEstimated
}

func roundCostUSD(v float64) float64 {
	return math.Round(v*1_000_000) / 1_000_000
}
