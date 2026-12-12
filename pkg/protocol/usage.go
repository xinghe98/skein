package protocol

import (
	"strings"
	"time"
)

// UsageRange identifies a predefined local calendar time window for Skein usage rollups.
type UsageRange string

const (
	UsageRangeToday UsageRange = "today"
	UsageRange7D    UsageRange = "7d"
	UsageRange30D   UsageRange = "30d"
	UsageRangeAll   UsageRange = "all"
)

// Canonical cost attribution provenance labels recorded on local Skein usage entries.
const (
	UsageCostSourceReported  = "reported"
	UsageCostSourceEstimated = "estimated"
	UsageCostSourceMixed     = "mixed"
	UsageCostSourceUnknown   = "unknown"
)

// Canonical model pricing catalog source labels reported on UsageSummaryResult
// and UsageModelBreakdown.
const (
	UsagePricingSourceOnline  = "online"
	UsagePricingSourceCache   = "cache"
	UsagePricingSourceBuiltin = "builtin"
)

// Valid reports whether r is a supported UsageRange.
func (r UsageRange) Valid() bool {
	switch r {
	case UsageRangeToday, UsageRange7D, UsageRange30D, UsageRangeAll:
		return true
	default:
		return false
	}
}

// NormalizeUsageRange normalizes a range value, defaulting empty values to UsageRange30D.
func NormalizeUsageRange(raw UsageRange) (UsageRange, error) {
	trimmed := UsageRange(strings.ToLower(strings.TrimSpace(string(raw))))
	if trimmed == "" {
		return UsageRange30D, nil
	}
	if !trimmed.Valid() {
		return "", NewRPCError(CodeInvalidParams, ErrInvalidParams, "invalid usage range", map[string]any{"range": string(raw)})
	}
	return trimmed, nil
}

// UsageSummaryParams filters local Skein usage statistics returned by `usage.summary`.
// Token and turn records are read strictly from skeind's local usage store with zero
// external billing or balance API calls; unreported costs are calculated automatically
// from synced public model pricing catalogs (cached locally, with offline fallback).
type UsageSummaryParams struct {
	Range                 UsageRange  `json:"range,omitempty"`
	Harness               HarnessKind `json:"harness,omitempty"`
	ProjectID             string      `json:"project_id,omitempty"`
	TimezoneOffsetMinutes int         `json:"tz_offset_minutes,omitempty"`
	RefreshPricing        bool        `json:"refresh_pricing,omitempty"`
}

// UsageTotals holds aggregated token, turn, session, and USD spend metrics.
type UsageTotals struct {
	Turns            int64   `json:"turns"`
	Sessions         int64   `json:"sessions"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens"`
	CachedTokens     int64   `json:"cached_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	ReportedCostUSD  float64 `json:"reported_cost_usd,omitempty"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd,omitempty"`
	UnpricedTurns    int64   `json:"unpriced_turns,omitempty"`
	CacheHitRate     float64 `json:"cache_hit_rate,omitempty"` // 0..1
}

// UsageModelBreakdown aggregates local Skein usage for one (Model, Harness) slice.
type UsageModelBreakdown struct {
	Model            string      `json:"model"`
	DisplayName      string      `json:"display_name,omitempty"`
	Provider         string      `json:"provider,omitempty"`
	Brand            BrandID     `json:"brand,omitempty"`
	Harness          HarnessKind `json:"harness,omitempty"`
	Turns            int64       `json:"turns"`
	Sessions         int64       `json:"sessions"`
	InputTokens      int64       `json:"input_tokens"`
	OutputTokens     int64       `json:"output_tokens"`
	ReasoningTokens  int64       `json:"reasoning_tokens"`
	CachedTokens     int64       `json:"cached_tokens"`
	CacheWriteTokens int64       `json:"cache_write_tokens"`
	TotalTokens      int64       `json:"total_tokens"`
	CostUSD                float64     `json:"cost_usd"`
	CostSource             string      `json:"cost_source,omitempty"` // "reported" | "estimated" | "mixed" | "unknown"
	InputPricePerMTok      float64     `json:"input_price_per_mtok,omitempty"`
	OutputPricePerMTok     float64     `json:"output_price_per_mtok,omitempty"`
	CacheReadPricePerMTok  float64     `json:"cache_read_price_per_mtok,omitempty"`
	CacheWritePricePerMTok float64     `json:"cache_write_price_per_mtok,omitempty"`
	PricingSource          string      `json:"pricing_source,omitempty"` // "online" | "cache" | "builtin"
	TokenShare             float64     `json:"token_share,omitempty"`    // 0..1
	CostShare              float64     `json:"cost_share,omitempty"`     // 0..1
	LastUsedAt             time.Time   `json:"last_used_at,omitempty"`
}

// UsageHarnessBreakdown aggregates local Skein usage per harness engine.
type UsageHarnessBreakdown struct {
	Harness     HarnessKind `json:"harness"`
	Brand       BrandID     `json:"brand,omitempty"`
	Turns       int64       `json:"turns"`
	Sessions    int64       `json:"sessions"`
	TotalTokens int64       `json:"total_tokens"`
	CostUSD     float64     `json:"cost_usd"`
	TokenShare  float64     `json:"token_share,omitempty"`
	CostShare   float64     `json:"cost_share,omitempty"`
}

// UsageProjectBreakdown aggregates local Skein usage per workspace project.
type UsageProjectBreakdown struct {
	ProjectID   string  `json:"project_id"`
	ProjectName string  `json:"project_name"`
	Turns       int64   `json:"turns"`
	Sessions    int64   `json:"sessions"`
	TotalTokens int64   `json:"total_tokens"`
	CostUSD     float64 `json:"cost_usd"`
	TokenShare  float64 `json:"token_share,omitempty"`
}

// UsageDailyPoint holds one local calendar day's usage rollup for trend visualization.
type UsageDailyPoint struct {
	Date         string  `json:"date"` // "YYYY-MM-DD" in requested local timezone
	Turns        int64   `json:"turns"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CachedTokens int64   `json:"cached_tokens"`
	TotalTokens  int64   `json:"total_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// UsageRecentSession summarizes a top/recent session's local usage in the selected window.
type UsageRecentSession struct {
	SessionID   string      `json:"session_id"`
	HostID      string      `json:"host_id,omitempty"`
	Title       string      `json:"title"`
	ProjectID   string      `json:"project_id,omitempty"`
	ProjectName string      `json:"project_name,omitempty"`
	Harness     HarnessKind `json:"harness"`
	Model       string      `json:"model"`
	Brand       BrandID     `json:"brand,omitempty"`
	Turns       int64       `json:"turns"`
	TotalTokens int64       `json:"total_tokens"`
	CostUSD     float64     `json:"cost_usd"`
	CostSource  string      `json:"cost_source,omitempty"`
	LastUsedAt  time.Time   `json:"last_used_at"`
}

// UsageSummaryResult is returned by `usage.summary` and aggregated across hosts by Layer 1 client helpers.
type UsageSummaryResult struct {
	HostID         string                  `json:"host_id,omitempty"`
	Range          UsageRange              `json:"range"`
	From           *time.Time              `json:"from,omitempty"`
	To             time.Time               `json:"to"`
	Totals         UsageTotals             `json:"totals"`
	ByModel        []UsageModelBreakdown   `json:"by_model"`
	ByHarness      []UsageHarnessBreakdown `json:"by_harness"`
	ByProject      []UsageProjectBreakdown `json:"by_project"`
	Daily          []UsageDailyPoint       `json:"daily"`
	RecentSessions  []UsageRecentSession    `json:"recent_sessions"`
	PricingSource   string                  `json:"pricing_source,omitempty"` // "online" | "cache" | "builtin"
	PricingSyncedAt *time.Time              `json:"pricing_synced_at,omitempty"`
	GeneratedAt     time.Time               `json:"generated_at"`
}

// EffectiveTokenComponents splits a TokenUsage into non-overlapping billable components
// taking harness accounting conventions into account:
//   - Codex (OpenAI Responses API): InputTokens includes CachedTokens; OutputTokens includes ReasoningTokens.
//   - OMP / OpenCode / Antigravity / Droid (Anthropic/ACP): InputTokens is uncached input; CachedTokens and
//     CacheWriteTokens are distinct buckets; ReasoningTokens is separate from OutputTokens.
func EffectiveTokenComponents(harness HarnessKind, u TokenUsage) (uncachedInput, cachedRead, cacheWrite, output, reasoning int64) {
	inTok := max(int64(0), u.InputTokens)
	outTok := max(int64(0), u.OutputTokens)
	reasonTok := max(int64(0), u.ReasoningTokens)
	cacheRead := max(int64(0), u.CachedTokens)
	cWrite := max(int64(0), u.CacheWriteTokens)

	if harness == HarnessCodex {
		uncached := inTok - cacheRead
		if uncached < 0 {
			uncached = 0
		}
		// OpenAI outputTokens already contains reasoningOutputTokens; keep reasoning
		// reported separately only for display, not added on top of output for total/cost.
		return uncached, cacheRead, cWrite, outTok, 0
	}
	return inTok, cacheRead, cWrite, outTok, reasonTok
}

// EffectiveTotalTokens computes total non-overlapping tokens for a turn across harnesses.
func EffectiveTotalTokens(harness HarnessKind, u TokenUsage) int64 {
	uncachedIn, cacheRead, cacheWrite, outTok, reasonTok := EffectiveTokenComponents(harness, u)
	return uncachedIn + cacheRead + cacheWrite + outTok + reasonTok
}

// EffectiveCacheHitRate returns cached_read / total_input_context in [0, 1].
func EffectiveCacheHitRate(harness HarnessKind, input, cachedRead, cacheWrite int64) float64 {
	if cachedRead <= 0 {
		return 0
	}
	var denom int64
	if harness == HarnessCodex {
		denom = max(input, cachedRead) + max(int64(0), cacheWrite)
	} else {
		denom = max(int64(0), input) + cachedRead + max(int64(0), cacheWrite)
	}
	if denom <= 0 {
		return 0
	}
	rate := float64(cachedRead) / float64(denom)
	if rate > 1 {
		return 1
	}
	return rate
}

// CombineCostSources merges two cost provenance strings into a rollup status.
func CombineCostSources(a, b string) string {
	a = normalizeCostSource(a)
	b = normalizeCostSource(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if a == b {
		return a
	}
	if a == UsageCostSourceUnknown {
		return b
	}
	if b == UsageCostSourceUnknown {
		return a
	}
	return UsageCostSourceMixed
}

func normalizeCostSource(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case UsageCostSourceReported:
		return UsageCostSourceReported
	case UsageCostSourceEstimated:
		return UsageCostSourceEstimated
	case UsageCostSourceMixed:
		return UsageCostSourceMixed
	case UsageCostSourceUnknown:
		return UsageCostSourceUnknown
	default:
		return ""
	}
}
