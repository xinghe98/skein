package protocol

import (
	"math"
	"strings"
)

// ModelPricing defines USD reference pricing per 1,000,000 tokens and optional
// maximum context window size (in tokens).
// Used to automatically calculate spend from token counts whenever a harness
// does not report an exact USD cost (sourced from synced public online model
// pricing catalogs, with built-in offline rates as fallback).
type ModelPricing struct {
	InputPerMTok      float64 `json:"input_per_mtok"`
	OutputPerMTok     float64 `json:"output_per_mtok"`
	CacheReadPerMTok  float64 `json:"cache_read_per_mtok"`
	CacheWritePerMTok float64 `json:"cache_write_per_mtok"`
	ContextWindow     int64   `json:"context_window,omitempty"`
}

// PricingResolver resolves USD-per-1M-token rates for a model identifier,
// returning the matched ModelPricing, its provenance ("online" | "cache" | "builtin"),
// and whether a matching rate exists.
type PricingResolver interface {
	LookupModelPricing(modelID string) (ModelPricing, string, bool)
}

// Valid reports whether all price rates are finite and non-negative.
func (p ModelPricing) Valid() bool {
	return isValidRate(p.InputPerMTok) &&
		isValidRate(p.OutputPerMTok) &&
		isValidRate(p.CacheReadPerMTok) &&
		isValidRate(p.CacheWritePerMTok)
}

func isValidRate(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

type pricingRule struct {
	prefix  string
	pricing ModelPricing
}

// builtinModelPricing lists well-known model prefixes sorted from more specific
// to less specific so longest/most-specific prefix matches deterministically.
// Prices are standard public API reference rates (USD / 1M tokens) used as an
// offline fallback when synced online pricing is unavailable or unmatched.
var builtinModelPricing = []pricingRule{
	// Anthropic Claude 5 / 4 / 3.x family
	{prefix: "claude-fable-5-2", pricing: ModelPricing{InputPerMTok: 8.0, OutputPerMTok: 40.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 10.0, ContextWindow: 1_000_000}},
	{prefix: "claude-fable-5-1", pricing: ModelPricing{InputPerMTok: 10.0, OutputPerMTok: 50.0, CacheReadPerMTok: 0.25, CacheWritePerMTok: 12.5, ContextWindow: 1_000_000}},
	{prefix: "claude-mythos-5-2", pricing: ModelPricing{InputPerMTok: 8.0, OutputPerMTok: 40.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 10.0, ContextWindow: 1_000_000}},
	{prefix: "claude-mythos-5-1", pricing: ModelPricing{InputPerMTok: 10.0, OutputPerMTok: 50.0, CacheReadPerMTok: 0.25, CacheWritePerMTok: 12.5, ContextWindow: 1_000_000}},
	{prefix: "claude-mythos-5", pricing: ModelPricing{InputPerMTok: 10.0, OutputPerMTok: 50.0, CacheReadPerMTok: 1.0, CacheWritePerMTok: 12.5, ContextWindow: 1_000_000}},
	{prefix: "claude-opus-5-5", pricing: ModelPricing{InputPerMTok: 4.0, OutputPerMTok: 20.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 5.0, ContextWindow: 1_000_000}},
	{prefix: "claude-opus-5", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25, ContextWindow: 1_000_000}},
	{prefix: "claude-sonnet-5-5", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 10.0, CacheReadPerMTok: 0.10, CacheWritePerMTok: 2.50, ContextWindow: 1_000_000}},
	{prefix: "claude-sonnet-5", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 10.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.50, ContextWindow: 1_000_000}},
	{prefix: "claude-opus-4-8", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25, ContextWindow: 1_000_000}},
	{prefix: "claude-opus-4-7", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25, ContextWindow: 1_000_000}},
	{prefix: "claude-opus-4-6", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25, ContextWindow: 200_000}},
	{prefix: "claude-opus-4-5", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 25.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 6.25, ContextWindow: 200_000}},
	{prefix: "claude-opus-4-1", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 75.0, CacheReadPerMTok: 1.50, CacheWritePerMTok: 18.75, ContextWindow: 200_000}},
	{prefix: "claude-opus-4", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 75.0, CacheReadPerMTok: 1.50, CacheWritePerMTok: 18.75, ContextWindow: 200_000}},
	{prefix: "claude-sonnet-4-6", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75, ContextWindow: 200_000}},
	{prefix: "claude-sonnet-4-5", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75, ContextWindow: 200_000}},
	{prefix: "claude-sonnet-4", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75, ContextWindow: 200_000}},
	{prefix: "claude-haiku-4-5", pricing: ModelPricing{InputPerMTok: 1.0, OutputPerMTok: 5.0, CacheReadPerMTok: 0.10, CacheWritePerMTok: 1.25, ContextWindow: 200_000}},
	{prefix: "claude-3-7-sonnet", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75, ContextWindow: 200_000}},
	{prefix: "claude-3-5-sonnet", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.75, ContextWindow: 200_000}},
	{prefix: "claude-3-5-haiku", pricing: ModelPricing{InputPerMTok: 0.80, OutputPerMTok: 4.0, CacheReadPerMTok: 0.08, CacheWritePerMTok: 1.0, ContextWindow: 200_000}},
	{prefix: "claude-3-opus", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 75.0, CacheReadPerMTok: 1.50, CacheWritePerMTok: 18.75, ContextWindow: 200_000}},

	// OpenAI GPT-6 / GPT-5 / Codex / GPT-4 / o-series
	{prefix: "gpt-6.3-astra", pricing: ModelPricing{InputPerMTok: 8.0, OutputPerMTok: 40.0, CacheReadPerMTok: 0.40, CacheWritePerMTok: 10.0, ContextWindow: 1_000_000}},
	{prefix: "gpt-6.2-astra", pricing: ModelPricing{InputPerMTok: 8.0, OutputPerMTok: 40.0, CacheReadPerMTok: 0.40, CacheWritePerMTok: 10.0, ContextWindow: 1_000_000}},
	{prefix: "gpt-6.2-sol", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 10.0, CacheReadPerMTok: 0.10, CacheWritePerMTok: 2.50, ContextWindow: 1_000_000}},
	{prefix: "gpt-6.1-terra", pricing: ModelPricing{InputPerMTok: 1.0, OutputPerMTok: 5.0, CacheReadPerMTok: 0.05, CacheWritePerMTok: 1.25, ContextWindow: 1_000_000}},
	{prefix: "gpt-6-astra", pricing: ModelPricing{InputPerMTok: 10.0, OutputPerMTok: 50.0, CacheReadPerMTok: 1.0, CacheWritePerMTok: 12.5, ContextWindow: 1_000_000}},
	{prefix: "gpt-5.6-cyber", pricing: ModelPricing{InputPerMTok: 12.5, OutputPerMTok: 75.0, CacheReadPerMTok: 1.25, CacheWritePerMTok: 15.625, ContextWindow: 1_000_000}},
	{prefix: "gpt-5.6-terra", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 12.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.50, ContextWindow: 1_000_000}},
	{prefix: "gpt-5.6-luna", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 1.20, CacheReadPerMTok: 0.02, CacheWritePerMTok: 0.25, ContextWindow: 1_000_000}},
	{prefix: "gpt-5.5", pricing: ModelPricing{InputPerMTok: 5.0, OutputPerMTok: 30.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 5.0, ContextWindow: 1_000_000}},
	{prefix: "gpt-5.4-pro", pricing: ModelPricing{InputPerMTok: 30.0, OutputPerMTok: 180.0, CacheReadPerMTok: 30.0, CacheWritePerMTok: 30.0, ContextWindow: 1_050_000}},
	{prefix: "gpt-5.4-nano", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 1.25, CacheReadPerMTok: 0.02, CacheWritePerMTok: 0.20, ContextWindow: 400_000}},
	{prefix: "gpt-5.4-mini", pricing: ModelPricing{InputPerMTok: 0.75, OutputPerMTok: 4.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.75, ContextWindow: 400_000}},
	{prefix: "gpt-5.4", pricing: ModelPricing{InputPerMTok: 2.50, OutputPerMTok: 15.0, CacheReadPerMTok: 0.25, CacheWritePerMTok: 2.50, ContextWindow: 1_050_000}},
	{prefix: "gpt-5.3-codex", pricing: ModelPricing{InputPerMTok: 1.75, OutputPerMTok: 14.0, CacheReadPerMTok: 0.175, CacheWritePerMTok: 1.75, ContextWindow: 400_000}},
	{prefix: "gpt-5.2-codex", pricing: ModelPricing{InputPerMTok: 1.75, OutputPerMTok: 14.0, CacheReadPerMTok: 0.175, CacheWritePerMTok: 1.75, ContextWindow: 400_000}},
	{prefix: "gpt-5.2-pro", pricing: ModelPricing{InputPerMTok: 21.0, OutputPerMTok: 168.0, CacheReadPerMTok: 2.10, CacheWritePerMTok: 21.0, ContextWindow: 400_000}},
	{prefix: "gpt-5.2", pricing: ModelPricing{InputPerMTok: 1.75, OutputPerMTok: 14.0, CacheReadPerMTok: 0.175, CacheWritePerMTok: 1.75, ContextWindow: 400_000}},
	{prefix: "gpt-5.1-codex-mini", pricing: ModelPricing{InputPerMTok: 0.25, OutputPerMTok: 2.0, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.25, ContextWindow: 400_000}},
	{prefix: "gpt-5.1-codex", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25, ContextWindow: 400_000}},
	{prefix: "gpt-5.1", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25, ContextWindow: 400_000}},
	{prefix: "gpt-5-codex", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25, ContextWindow: 400_000}},
	{prefix: "gpt-5-nano", pricing: ModelPricing{InputPerMTok: 0.05, OutputPerMTok: 0.40, CacheReadPerMTok: 0.005, CacheWritePerMTok: 0.05, ContextWindow: 400_000}},
	{prefix: "gpt-5-mini", pricing: ModelPricing{InputPerMTok: 0.25, OutputPerMTok: 2.0, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.25, ContextWindow: 400_000}},
	{prefix: "gpt-5", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.125, CacheWritePerMTok: 1.25, ContextWindow: 400_000}},
	{prefix: "gpt-4.1-nano", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.40, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10, ContextWindow: 1_047_576}},
	{prefix: "gpt-4.1-mini", pricing: ModelPricing{InputPerMTok: 0.40, OutputPerMTok: 1.60, CacheReadPerMTok: 0.10, CacheWritePerMTok: 0.40, ContextWindow: 1_047_576}},
	{prefix: "gpt-4.1", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 8.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 2.0, ContextWindow: 1_047_576}},
	{prefix: "gpt-4o-mini", pricing: ModelPricing{InputPerMTok: 0.15, OutputPerMTok: 0.60, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.15, ContextWindow: 128_000}},
	{prefix: "gpt-4o", pricing: ModelPricing{InputPerMTok: 2.50, OutputPerMTok: 10.0, CacheReadPerMTok: 1.25, CacheWritePerMTok: 2.50, ContextWindow: 128_000}},
	{prefix: "codex-mini", pricing: ModelPricing{InputPerMTok: 1.50, OutputPerMTok: 6.0, CacheReadPerMTok: 0.375, CacheWritePerMTok: 1.50, ContextWindow: 200_000}},
	{prefix: "o4-mini", pricing: ModelPricing{InputPerMTok: 1.10, OutputPerMTok: 4.40, CacheReadPerMTok: 0.275, CacheWritePerMTok: 1.10, ContextWindow: 200_000}},
	{prefix: "o3-mini", pricing: ModelPricing{InputPerMTok: 1.10, OutputPerMTok: 4.40, CacheReadPerMTok: 0.55, CacheWritePerMTok: 1.10, ContextWindow: 200_000}},
	{prefix: "o3-pro", pricing: ModelPricing{InputPerMTok: 20.0, OutputPerMTok: 80.0, CacheReadPerMTok: 5.0, CacheWritePerMTok: 20.0, ContextWindow: 200_000}},
	{prefix: "o3", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 8.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 2.0, ContextWindow: 200_000}},
	{prefix: "o1-mini", pricing: ModelPricing{InputPerMTok: 1.10, OutputPerMTok: 4.40, CacheReadPerMTok: 0.55, CacheWritePerMTok: 1.10, ContextWindow: 128_000}},
	{prefix: "o1", pricing: ModelPricing{InputPerMTok: 15.0, OutputPerMTok: 60.0, CacheReadPerMTok: 7.50, CacheWritePerMTok: 15.0, ContextWindow: 200_000}},

	// Google Gemini family
	{prefix: "gemini-4-carbon", pricing: ModelPricing{InputPerMTok: 4.0, OutputPerMTok: 20.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 4.0, ContextWindow: 1_000_000}},
	{prefix: "gemini-4-neon", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.15, CacheWritePerMTok: 3.0, ContextWindow: 1_000_000}},
	{prefix: "gemini-4-hydrogen", pricing: ModelPricing{InputPerMTok: 1.50, OutputPerMTok: 7.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 1.50, ContextWindow: 1_000_000}},
	{prefix: "gemini-3.6-flash", pricing: ModelPricing{InputPerMTok: 0.75, OutputPerMTok: 3.75, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.75, ContextWindow: 1_000_000}},
	{prefix: "gemini-3.1-pro", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 12.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.0, ContextWindow: 1_048_576}},
	{prefix: "gemini-3-pro", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 12.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.0, ContextWindow: 1_048_576}},
	{prefix: "gemini-3-flash", pricing: ModelPricing{InputPerMTok: 0.50, OutputPerMTok: 3.0, CacheReadPerMTok: 0.05, CacheWritePerMTok: 0.50, ContextWindow: 1_048_576}},
	{prefix: "gemini-2.5-pro", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 10.0, CacheReadPerMTok: 0.31, CacheWritePerMTok: 1.25, ContextWindow: 1_048_576}},
	{prefix: "gemini-2.5-flash-lite", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.40, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10, ContextWindow: 1_048_576}},
	{prefix: "gemini-2.5-flash", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 2.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.30, ContextWindow: 1_048_576}},
	{prefix: "gemini-2.0-flash", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.40, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10, ContextWindow: 1_048_576}},

	// DeepSeek
	{prefix: "deepseek-v4-pro", pricing: ModelPricing{InputPerMTok: 0.66, OutputPerMTok: 1.98, CacheReadPerMTok: 0.022, CacheWritePerMTok: 0.66, ContextWindow: 256_000}},
	{prefix: "deepseek-v4-flash", pricing: ModelPricing{InputPerMTok: 0.15, OutputPerMTok: 0.60, CacheReadPerMTok: 0.003, CacheWritePerMTok: 0.15, ContextWindow: 256_000}},
	{prefix: "deepseek-flash", pricing: ModelPricing{InputPerMTok: 0.15, OutputPerMTok: 0.60, CacheReadPerMTok: 0.003, CacheWritePerMTok: 0.15, ContextWindow: 128_000}},
	{prefix: "deepseek-reasoner", pricing: ModelPricing{InputPerMTok: 0.55, OutputPerMTok: 2.19, CacheReadPerMTok: 0.14, CacheWritePerMTok: 0.55, ContextWindow: 128_000}},
	{prefix: "deepseek-r1", pricing: ModelPricing{InputPerMTok: 0.55, OutputPerMTok: 2.19, CacheReadPerMTok: 0.14, CacheWritePerMTok: 0.55, ContextWindow: 128_000}},
	{prefix: "deepseek-chat", pricing: ModelPricing{InputPerMTok: 0.27, OutputPerMTok: 1.10, CacheReadPerMTok: 0.07, CacheWritePerMTok: 0.27, ContextWindow: 128_000}},
	{prefix: "deepseek-v3", pricing: ModelPricing{InputPerMTok: 0.27, OutputPerMTok: 1.10, CacheReadPerMTok: 0.07, CacheWritePerMTok: 0.27, ContextWindow: 128_000}},

	// xAI Grok
	{prefix: "grok-4.20", pricing: ModelPricing{InputPerMTok: 1.25, OutputPerMTok: 2.50, CacheReadPerMTok: 0.20, CacheWritePerMTok: 1.25, ContextWindow: 2_000_000}},
	{prefix: "grok-code-fast", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 1.50, CacheReadPerMTok: 0.02, CacheWritePerMTok: 0.20, ContextWindow: 256_000}},
	{prefix: "grok-4-fast", pricing: ModelPricing{InputPerMTok: 0.20, OutputPerMTok: 0.50, CacheReadPerMTok: 0.05, CacheWritePerMTok: 0.20, ContextWindow: 2_000_000}},
	{prefix: "grok-4", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.75, CacheWritePerMTok: 3.0, ContextWindow: 256_000}},
	{prefix: "grok-3-mini", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 0.50, CacheReadPerMTok: 0.075, CacheWritePerMTok: 0.30, ContextWindow: 131_072}},
	{prefix: "grok-3", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.75, CacheWritePerMTok: 3.0, ContextWindow: 131_072}},

	// Qwen / Moonshot / Zhipu / MiniMax / Mistral
	{prefix: "qwen4-max", pricing: ModelPricing{InputPerMTok: 1.425, OutputPerMTok: 4.275, CacheReadPerMTok: 0.07125, CacheWritePerMTok: 1.78125, ContextWindow: 262_144}},
	{prefix: "qwen3.6-plus", pricing: ModelPricing{InputPerMTok: 0.50, OutputPerMTok: 3.0, CacheReadPerMTok: 0.05, CacheWritePerMTok: 0.625, ContextWindow: 1_000_000}},
	{prefix: "qwen3-coder", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheReadPerMTok: 0.06, CacheWritePerMTok: 0.30, ContextWindow: 262_144}},
	{prefix: "qwen-max", pricing: ModelPricing{InputPerMTok: 1.60, OutputPerMTok: 6.40, CacheReadPerMTok: 0.40, CacheWritePerMTok: 1.60, ContextWindow: 131_072}},
	{prefix: "kimi-k3.1-pro", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 10.0, CacheReadPerMTok: 0.20, CacheWritePerMTok: 2.0, ContextWindow: 262_144}},
	{prefix: "kimi-k3", pricing: ModelPricing{InputPerMTok: 3.0, OutputPerMTok: 15.0, CacheReadPerMTok: 0.30, CacheWritePerMTok: 3.0, ContextWindow: 262_144}},
	{prefix: "kimi-k2.7-code", pricing: ModelPricing{InputPerMTok: 0.95, OutputPerMTok: 4.0, CacheReadPerMTok: 0.19, CacheWritePerMTok: 0.95, ContextWindow: 262_144}},
	{prefix: "kimi-k2", pricing: ModelPricing{InputPerMTok: 0.60, OutputPerMTok: 2.50, CacheReadPerMTok: 0.15, CacheWritePerMTok: 0.60, ContextWindow: 262_144}},
	{prefix: "glm-5.4", pricing: ModelPricing{InputPerMTok: 1.40, OutputPerMTok: 4.40, CacheReadPerMTok: 0.26, CacheWritePerMTok: 1.40, ContextWindow: 200_000}},
	{prefix: "glm-5.3", pricing: ModelPricing{InputPerMTok: 1.20, OutputPerMTok: 4.18, CacheReadPerMTok: 0.30, CacheWritePerMTok: 1.20, ContextWindow: 200_000}},
	{prefix: "glm-4.7", pricing: ModelPricing{InputPerMTok: 0.60, OutputPerMTok: 2.20, CacheReadPerMTok: 0.11, CacheWritePerMTok: 0.60, ContextWindow: 200_000}},
	{prefix: "glm-4.5", pricing: ModelPricing{InputPerMTok: 0.60, OutputPerMTok: 2.20, CacheReadPerMTok: 0.11, CacheWritePerMTok: 0.60, ContextWindow: 131_072}},
	{prefix: "minimax-m4", pricing: ModelPricing{InputPerMTok: 0.80, OutputPerMTok: 3.10, CacheReadPerMTok: 0.05, CacheWritePerMTok: 0.80, ContextWindow: 204_800}},
	{prefix: "minimax-m2.7", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheReadPerMTok: 0.06, CacheWritePerMTok: 0.375, ContextWindow: 204_800}},
	{prefix: "minimax-m2.5", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheReadPerMTok: 0.03, CacheWritePerMTok: 0.375, ContextWindow: 204_800}},
	{prefix: "minimax-m2", pricing: ModelPricing{InputPerMTok: 0.30, OutputPerMTok: 1.20, CacheReadPerMTok: 0.03, CacheWritePerMTok: 0.30, ContextWindow: 204_800}},
	{prefix: "devstral", pricing: ModelPricing{InputPerMTok: 0.10, OutputPerMTok: 0.30, CacheReadPerMTok: 0.025, CacheWritePerMTok: 0.10, ContextWindow: 256_000}},
	{prefix: "mistral-large", pricing: ModelPricing{InputPerMTok: 2.0, OutputPerMTok: 6.0, CacheReadPerMTok: 0.50, CacheWritePerMTok: 2.0, ContextWindow: 128_000}},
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
	if isLocalRuntimeModel(modelID) {
		return ModelPricing{}, false
	}
	slug, isFree := normalizeModelForPricing(modelID)
	if slug == "" {
		return ModelPricing{}, false
	}
	if isFree {
		return ModelPricing{}, true
	}

	bestLen := -1
	var best ModelPricing
	for _, candidate := range pricingSlugVariants(slug) {
		for _, rule := range builtinModelPricing {
			if matchesModelPrefix(candidate, rule.prefix) && len(rule.prefix) > bestLen {
				bestLen = len(rule.prefix)
				best = rule.pricing
			}
		}
	}
	if bestLen > 0 {
		return best, true
	}
	return ModelPricing{}, false
}

// LookupModelPricingWithResolver resolves USD-per-1M-token rates for modelID,
// preferring an active PricingResolver (typically backed by synced public online
// model pricing catalogs) and falling back to built-in offline rates.
func LookupModelPricingWithResolver(modelID string, resolver PricingResolver) (ModelPricing, string, bool) {
	if isLocalRuntimeModel(modelID) {
		return ModelPricing{}, "", false
	}
	slug, isFree := normalizeModelForPricing(modelID)
	if slug == "" {
		return ModelPricing{}, "", false
	}
	if isFree {
		return ModelPricing{}, UsagePricingSourceBuiltin, true
	}
	if resolver != nil {
		if pricing, src, ok := resolver.LookupModelPricing(modelID); ok && pricing.Valid() {
			return pricing, normalizePricingSource(src), true
		}
	}
	if pricing, ok := LookupModelPricing(modelID); ok {
		return pricing, UsagePricingSourceBuiltin, true
	}
	return ModelPricing{}, "", false
}

// LookupModelContextWindow resolves the built-in offline maximum context window
// (in tokens) for modelID. Returns 0 when unknown.
func LookupModelContextWindow(modelID string) int64 {
	slug, _ := normalizeModelForPricing(modelID)
	if slug == "" {
		return 0
	}
	bestLen := -1
	var best int64
	for _, candidate := range pricingSlugVariants(slug) {
		for _, rule := range builtinModelPricing {
			if rule.pricing.ContextWindow > 0 && matchesModelPrefix(candidate, rule.prefix) && len(rule.prefix) > bestLen {
				bestLen = len(rule.prefix)
				best = rule.pricing.ContextWindow
			}
		}
	}
	return best
}

// LookupModelContextWindowWithResolver resolves the maximum context window
// (in tokens) for modelID, preferring an active PricingResolver (synced from
// models.dev / OpenRouter / LiteLLM) and falling back to built-in limits.
func LookupModelContextWindowWithResolver(modelID string, resolver PricingResolver) int64 {
	if resolver != nil {
		if pricing, _, ok := resolver.LookupModelPricing(modelID); ok && pricing.ContextWindow > 0 {
			return pricing.ContextWindow
		}
	}
	return LookupModelContextWindow(modelID)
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

// pricingSlugVariants returns slug, the same slug with dotted numeric minors
// removed (deepseek-v4.1-flash -> deepseek-v4-flash), and the digit-bounded
// dot/dash swap. Non-numeric hyphens stay. The original slug is first so an
// exact builtin row still wins on prefix length.
func pricingSlugVariants(slug string) []string {
	out := []string{slug}
	add := func(s string) {
		if s == "" || s == slug {
			return
		}
		for _, existing := range out {
			if existing == s {
				return
			}
		}
		out = append(out, s)
	}
	add(dropDottedNumericMinors(slug))
	add(swapVersionDotAndDash(slug, '.', '-'))
	add(swapVersionDotAndDash(slug, '-', '.'))
	return out
}

// dropDottedNumericMinors removes ".<digits>" tokens so a minor revision
// matches its family row: "deepseek-v4.1-flash" -> "deepseek-v4-flash".
func dropDottedNumericMinors(slug string) string {
	var b strings.Builder
	b.Grow(len(slug))
	for i := 0; i < len(slug); i++ {
		if slug[i] == '.' && i+1 < len(slug) && isASCIIDigit(slug[i+1]) {
			i++
			for i < len(slug) && isASCIIDigit(slug[i]) {
				i++
			}
			i--
			continue
		}
		b.WriteByte(slug[i])
	}
	return b.String()
}

// CalculateTokenCost computes the rounded USD cost for a turn's TokenUsage under
// explicit USD-per-1M-token rates and harness token accounting conventions.
func CalculateTokenCost(harness HarnessKind, pricing ModelPricing, u TokenUsage) float64 {
	if !pricing.Valid() {
		return 0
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
	return roundCostUSD(cost)
}

// EstimateUsageCost resolves the USD cost and provenance ("reported" | "estimated" | "unknown")
// for a completed turn's TokenUsage using harness-reported cost or built-in offline rates.
func EstimateUsageCost(harness HarnessKind, modelID string, u TokenUsage) (float64, string) {
	return EstimateUsageCostWithResolver(harness, modelID, u, nil)
}

// EstimateUsageCostWithResolver resolves the USD cost and provenance ("reported" | "estimated" | "unknown")
// for a completed turn's TokenUsage, preferring harness-reported exact USD cost and otherwise
// calculating from resolver (online synced public model pricing) with built-in offline fallback.
func EstimateUsageCostWithResolver(harness HarnessKind, modelID string, u TokenUsage, resolver PricingResolver) (float64, string) {
	if u.CostUSD > 0 && !math.IsNaN(u.CostUSD) && !math.IsInf(u.CostUSD, 0) {
		src := normalizeCostSource(u.CostSource)
		if src == "" {
			src = UsageCostSourceReported
		}
		return roundCostUSD(u.CostUSD), src
	}

	pricing, _, ok := LookupModelPricingWithResolver(modelID, resolver)
	if !ok {
		return 0, UsageCostSourceUnknown
	}
	return CalculateTokenCost(harness, pricing, u), UsageCostSourceEstimated
}

func normalizePricingSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case UsagePricingSourceOnline:
		return UsagePricingSourceOnline
	case UsagePricingSourceCache:
		return UsagePricingSourceCache
	case UsagePricingSourceBuiltin:
		return UsagePricingSourceBuiltin
	default:
		return UsagePricingSourceOnline
	}
}

func roundCostUSD(v float64) float64 {
	return math.Round(v*1_000_000) / 1_000_000
}
