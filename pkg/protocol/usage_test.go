package protocol

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestEffectiveTotalTokensAndCostSemantics(t *testing.T) {
	// Codex (OpenAI): InputTokens includes CachedTokens; OutputTokens includes ReasoningTokens.
	codexUsage := TokenUsage{
		InputTokens:     2100,
		OutputTokens:    450,
		ReasoningTokens: 120,
		CachedTokens:    900,
	}
	if got := EffectiveTotalTokens(HarnessCodex, codexUsage); got != 2550 {
		t.Fatalf("Codex EffectiveTotalTokens = %d, want 2550", got)
	}
	cost, src := EstimateUsageCost(HarnessCodex, "gpt-5.3-codex", codexUsage)
	if src != UsageCostSourceEstimated {
		t.Fatalf("Codex cost source = %q, want %q", src, UsageCostSourceEstimated)
	}
	// uncachedIn=1200 @ $1.75/M + cacheRead=900 @ $0.175/M + out=450 @ $14.0/M
	wantCodexCost := (1200*1.75 + 900*0.175 + 450*14.0) / 1_000_000.0
	if math.Abs(cost-wantCodexCost) > 1e-6 {
		t.Fatalf("Codex estimated cost = %.8f, want %.8f", cost, wantCodexCost)
	}

	// OMP / Anthropic: InputTokens excludes CachedTokens & CacheWriteTokens; ReasoningTokens separate.
	ompUsage := TokenUsage{
		InputTokens:      1000,
		OutputTokens:     500,
		ReasoningTokens:  200,
		CachedTokens:     4000,
		CacheWriteTokens: 1500,
	}
	if got := EffectiveTotalTokens(HarnessOMP, ompUsage); got != 7200 {
		t.Fatalf("OMP EffectiveTotalTokens = %d, want 7200", got)
	}
	ompCost, ompSrc := EstimateUsageCost(HarnessOMP, "anthropic/claude-sonnet-4.5-20250929", ompUsage)
	if ompSrc != UsageCostSourceEstimated {
		t.Fatalf("OMP estimated cost source = %q, want %q", ompSrc, UsageCostSourceEstimated)
	}
	// in=1000 @ $3 + cacheRead=4000 @ $0.30 + cacheWrite=1500 @ $3.75 + (out+reason=700) @ $15
	wantOMPCost := (1000*3.0 + 4000*0.30 + 1500*3.75 + 700*15.0) / 1_000_000.0
	if math.Abs(ompCost-wantOMPCost) > 1e-6 {
		t.Fatalf("OMP estimated cost = %.8f, want %.8f", ompCost, wantOMPCost)
	}

	// Harness-reported cost ALWAYS takes priority over offline estimates.
	reportedUsage := ompUsage
	reportedUsage.CostUSD = 0.0425
	gotRep, gotRepSrc := EstimateUsageCost(HarnessOMP, "anthropic/claude-sonnet-4-5", reportedUsage)
	if gotRepSrc != UsageCostSourceReported || math.Abs(gotRep-0.0425) > 1e-6 {
		t.Fatalf("reported cost = (%.6f, %q), want (0.0425, reported)", gotRep, gotRepSrc)
	}

	// Free tier tag resolves to $0 estimated; unrecognized model resolves to unknown.
	freeCost, freeSrc := EstimateUsageCost(HarnessOpenCode, "openrouter/deepseek/deepseek-r1:free", ompUsage)
	if freeSrc != UsageCostSourceEstimated || freeCost != 0 {
		t.Fatalf("free model cost = (%.6f, %q), want (0, estimated)", freeCost, freeSrc)
	}
	unkCost, unkSrc := EstimateUsageCost(HarnessOpenCode, "ollama/local-custom-7b", ompUsage)
	if unkSrc != UsageCostSourceUnknown || unkCost != 0 {
		t.Fatalf("unknown model cost = (%.6f, %q), want (0, unknown)", unkCost, unkSrc)
	}
}

func TestUsageSummaryJSONRoundTripAndValidation(t *testing.T) {
	if r, err := NormalizeUsageRange(""); err != nil || r != UsageRange30D {
		t.Fatalf("NormalizeUsageRange(\"\") = (%q, %v), want (%q, nil)", r, err, UsageRange30D)
	}
	if _, err := NormalizeUsageRange("99d"); err == nil {
		t.Fatal("expected error for invalid usage range")
	}

	now := time.Now().UTC().Truncate(time.Second)
	from := now.Add(-7 * 24 * time.Hour)
	in := UsageSummaryResult{
		HostID: "host-local",
		Range:  UsageRange7D,
		From:   &from,
		To:     now,
		Totals: UsageTotals{
			Turns:            12,
			Sessions:         3,
			InputTokens:      12000,
			OutputTokens:     3000,
			CachedTokens:     8000,
			TotalTokens:      23000,
			CostUSD:          0.185,
			ReportedCostUSD:  0.12,
			EstimatedCostUSD: 0.065,
			CacheHitRate:     0.4,
		},
		ByModel: []UsageModelBreakdown{{
			Model:       "gpt-5.3-codex",
			Brand:       BrandOpenAI,
			Harness:     HarnessCodex,
			Turns:       5,
			Sessions:    1,
			TotalTokens: 11000,
			CostUSD:     0.065,
			CostSource:  UsageCostSourceEstimated,
			TokenShare:  0.478,
			CostShare:   0.351,
			LastUsedAt:  now,
		}},
		ByHarness: []UsageHarnessBreakdown{{
			Harness:     HarnessCodex,
			Brand:       BrandCodex,
			Turns:       5,
			Sessions:    1,
			TotalTokens: 11000,
			CostUSD:     0.065,
		}},
		ByProject: []UsageProjectBreakdown{{
			ProjectID:   "proj-1",
			ProjectName: "skein",
			Turns:       12,
			Sessions:    3,
			TotalTokens: 23000,
			CostUSD:     0.185,
		}},
		Daily: []UsageDailyPoint{{
			Date:        "2026-12-12",
			Turns:       12,
			TotalTokens: 23000,
			CostUSD:     0.185,
		}},
		RecentSessions: []UsageRecentSession{{
			SessionID:   "sess-1",
			Title:       "Add usage stats",
			ProjectID:   "proj-1",
			ProjectName: "skein",
			Harness:     HarnessCodex,
			Model:       "gpt-5.3-codex",
			Brand:       BrandOpenAI,
			Turns:       5,
			TotalTokens: 11000,
			CostUSD:     0.065,
			CostSource:  UsageCostSourceEstimated,
			LastUsedAt:  now,
		}},
		GeneratedAt: now,
	}

	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out UsageSummaryResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if out.Range != UsageRange7D || out.Totals.Turns != 12 || len(out.ByModel) != 1 || out.ByModel[0].Model != "gpt-5.3-codex" {
		t.Fatalf("round-trip mismatch: %+v", out)
	}
}
