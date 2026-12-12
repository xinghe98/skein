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

func TestBuiltinPricingMatchesDottedMinorVersions(t *testing.T) {
	flash := TokenUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}
	cost, src := EstimateUsageCost(HarnessOpenCode, "opencode-go/deepseek-v4.1-flash", flash)
	if src != UsageCostSourceEstimated {
		t.Fatalf("deepseek-v4.1-flash source = %q, want estimated", src)
	}
	// flash row: $0.15 in + $0.60 out per 1M. Must not fall through to unknown ($0)
	// and must not bill the v4-pro row ($0.66 / $1.98).
	if math.Abs(cost-0.75) > 1e-6 {
		t.Fatalf("deepseek-v4.1-flash cost = %.4f, want 0.75", cost)
	}

	proCost, proSrc := EstimateUsageCost(HarnessOpenCode, "deepseek/deepseek-v4.1-pro", flash)
	if proSrc != UsageCostSourceEstimated || math.Abs(proCost-(0.66+1.98)) > 1e-6 {
		t.Fatalf("deepseek-v4.1-pro = (%.4f, %q), want (2.64, estimated)", proCost, proSrc)
	}

	// A dotted minor with no own row still matches the shorter family prefix,
	// and must not be rewritten into a different family's price.
	grok, grokSrc := EstimateUsageCost(HarnessOMP, "xai/grok-4.7", flash)
	if grokSrc != UsageCostSourceEstimated || math.Abs(grok-(3.0+15.0)) > 1e-6 {
		t.Fatalf("grok-4.7 = (%.4f, %q), want grok-4 rate 18.00", grok, grokSrc)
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

func TestPricingCatalogParsersPriorityAndNormalization(t *testing.T) {
	modelsDevRaw := []byte(`{
		"bumo": {
			"id": "bumo",
			"models": {
				"claude-opus-5-5": {
					"id": "claude-opus-5-5",
					"cost": {"input": 9.9, "output": 99.0, "cache_read": 1.0, "cache_write": 12.0}
				}
			}
		},
		"anthropic": {
			"id": "anthropic",
			"models": {
				"claude-opus-5-5": {
					"id": "claude-opus-5-5",
					"cost": {"input": 4.0, "output": 20.0, "cache_read": 0.20, "cache_write": {"5m": 5.0, "1h": 8.0}}
				},
				"malformed-entry": {
					"id": "malformed-entry",
					"cost": "invalid"
				}
			}
		},
		"google": {
			"id": "google",
			"models": {
				"gemini-4-neon": {
					"id": "gemini-4-neon",
					"cost": {"input": 3.0, "output": 15.0, "cache_read": 0.15}
				}
			}
		},
		"xai": {
			"id": "xai",
			"models": {
				"grok-4.20-0309-reasoning": {
					"id": "grok-4.20-0309-reasoning",
					"cost": {"input": 1.25, "output": 2.50, "cache_read": 0.20}
				}
			}
		},
		"zhipuai": {
			"id": "zhipuai",
			"models": {
				"glm-5.3": {
					"id": "glm-5.3",
					"cost": {"input": 1.20, "output": 4.18, "cache_read": 0.30, "cache_write": 0}
				}
			}
		},
		"ollama": {
			"id": "ollama",
			"models": {
				"local-model": {
					"id": "local-model",
					"cost": {"input": 1.0, "output": 2.0}
				}
			}
		},
		"v2provider": {
			"id": "openai",
			"models": {
				"gpt-9-future": {
					"id": "gpt-9-future",
					"cost": {"text": {"input": {"price": 6.0, "cache": {"read": 0.6, "write": 7.5}}, "output": {"price": 30.0}}}
				}
			}
		}
	}`)

	openRouterRaw := []byte(`{
		"data": [
			{
				"id": "openai/gpt-6.3-astra",
				"canonical_slug": "openai/gpt-6.3-astra-20261211",
				"pricing": {
					"prompt": "0.000008",
					"completion": "0.00004",
					"input_cache_read": "0.0000004",
					"input_cache_write": "0.00001"
				}
			},
			{
				"id": "openai/gpt-6.3-astra:batch",
				"canonical_slug": "openai/gpt-6.3-astra-20261211",
				"pricing": {
					"prompt": "0.000004",
					"completion": "0.00002"
				}
			},
			{
				"id": "openrouter/auto",
				"pricing": {
					"prompt": "-1",
					"completion": "-1"
				}
			},
			{
				"id": "brandnew/hyper-coder-1",
				"pricing": {
					"prompt": "0.0000025",
					"completion": "0.0000125",
					"input_cache_read": "0.00000025"
				}
			}
		]
	}`)

	liteLLMRaw := []byte(`{
		"sample_spec": {"input_cost_per_token": 0.01, "output_cost_per_token": 0.02},
		"embed-model": {"mode": "embedding", "input_cost_per_token": 0.000001, "output_cost_per_token": 0},
		"custom-litellm-chat": {
			"litellm_provider": "openai",
			"mode": "chat",
			"input_cost_per_token": 0.000004,
			"output_cost_per_token": 0.000016,
			"cache_read_input_token_cost": 0.0000004
		}
	}`)

	mdEntries, err := ParseModelsDevPricing(modelsDevRaw)
	if err != nil {
		t.Fatalf("ParseModelsDevPricing: %v", err)
	}
	orEntries, err := ParseOpenRouterPricing(openRouterRaw)
	if err != nil {
		t.Fatalf("ParseOpenRouterPricing: %v", err)
	}
	llEntries, err := ParseLiteLLMPricing(liteLLMRaw)
	if err != nil {
		t.Fatalf("ParseLiteLLMPricing: %v", err)
	}

	allEntries := append(append(mdEntries, orEntries...), llEntries...)
	snap := BuildPricingSnapshot(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC), []string{"models.dev", "openrouter", "litellm"}, allEntries)

	// 1. First-party Anthropic MUST beat third-party reseller "bumo" on canonical slug,
	//    and support dot/dash + effort + date normalization.
	for _, query := range []string{
		"claude-opus-5-5",
		"claude-opus-5.5",
		"anthropic/claude-opus-5-5",
		"anthropic/claude-opus-5.5-high",
		"openrouter/anthropic/claude-opus-5.5-20261201",
	} {
		p, src, ok := LookupModelPricingWithResolver(query, &snap)
		if !ok || src != UsagePricingSourceOnline {
			t.Fatalf("Lookup(%q) = (%+v, %q, %v), want online hit", query, p, src, ok)
		}
		if p.InputPerMTok != 4.0 || p.OutputPerMTok != 20.0 || p.CacheReadPerMTok != 0.20 || p.CacheWritePerMTok != 5.0 {
			t.Fatalf("Lookup(%q) = %+v, want Anthropic first-party rates (4/20/0.2/5)", query, p)
		}
	}

	// 2. Antigravity effort-suffixed model IDs resolve to canonical online model rates,
	//    and omitted cache_write defaults to input rate ($3.00).
	pNeon, srcNeon, okNeon := LookupModelPricingWithResolver("gemini-4-neon-xhigh", &snap)
	if !okNeon || srcNeon != UsagePricingSourceOnline || pNeon.InputPerMTok != 3.0 || pNeon.OutputPerMTok != 15.0 || pNeon.CacheReadPerMTok != 0.15 || pNeon.CacheWritePerMTok != 3.0 {
		t.Fatalf("Lookup(gemini-4-neon-xhigh) = (%+v, %q, %v)", pNeon, srcNeon, okNeon)
	}

	// 3. OpenRouter :batch variant MUST NOT overwrite canonical openai/gpt-6.3-astra price.
	pAstra, _, okAstra := LookupModelPricingWithResolver("gpt-6.3-astra", &snap)
	if !okAstra || pAstra.InputPerMTok != 8.0 || pAstra.OutputPerMTok != 40.0 || pAstra.CacheReadPerMTok != 0.40 || pAstra.CacheWritePerMTok != 10.0 {
		t.Fatalf("Lookup(gpt-6.3-astra) = (%+v, %v), want 8/40/0.4/10 (not :batch half-price)", pAstra, okAstra)
	}
	// Exact dated canonical_slug also hits.
	pAstraDated, _, okDated := LookupModelPricingWithResolver("openai/gpt-6.3-astra-20261211", &snap)
	if !okDated || pAstraDated.InputPerMTok != 8.0 || pAstraDated.OutputPerMTok != 40.0 {
		t.Fatalf("Lookup(dated astra) = (%+v, %v)", pAstraDated, okDated)
	}

	// 4. OpenRouter brand-new model not in built-in table automatically prices turns!
	cost, costSrc := EstimateUsageCostWithResolver(HarnessOpenCode, "brandnew/hyper-coder-1", TokenUsage{
		InputTokens:  100_000,
		OutputTokens: 20_000,
		CachedTokens: 40_000,
	}, &snap)
	// 100K @ $2.50/M = $0.25 + 40K @ $0.25/M = $0.01 + 20K @ $12.50/M = $0.25 => $0.51
	if costSrc != UsageCostSourceEstimated || math.Abs(cost-0.51) > 1e-6 {
		t.Fatalf("EstimateUsageCostWithResolver(hyper-coder-1) = (%.6f, %q), want (0.51, estimated)", cost, costSrc)
	}

	// 5. Provider alias (z-ai -> zhipuai) + zero cache_write defaults to input rate ($1.20).
	pGLM, _, okGLM := LookupModelPricingWithResolver("z-ai/glm-5.3", &snap)
	if !okGLM || pGLM.InputPerMTok != 1.20 || pGLM.OutputPerMTok != 4.18 || pGLM.CacheWritePerMTok != 1.20 {
		t.Fatalf("Lookup(z-ai/glm-5.3) = (%+v, %v)", pGLM, okGLM)
	}

	// 6. Model whose canonical ID literally ends with "-reasoning" matches exact entry.
	pGrok, _, okGrok := LookupModelPricingWithResolver("x-ai/grok-4.20-0309-reasoning", &snap)
	if !okGrok || pGrok.InputPerMTok != 1.25 || pGrok.OutputPerMTok != 2.50 {
		t.Fatalf("Lookup(grok-4.20-0309-reasoning) = (%+v, %v)", pGrok, okGrok)
	}

	// 7. Schema v2 nested models.dev entry and LiteLLM chat entry both resolve; embedding & local models do not.
	pFuture, _, okFuture := LookupModelPricingWithResolver("gpt-9-future", &snap)
	if !okFuture || pFuture.InputPerMTok != 6.0 || pFuture.OutputPerMTok != 30.0 || pFuture.CacheWritePerMTok != 7.5 {
		t.Fatalf("Lookup(gpt-9-future) = (%+v, %v)", pFuture, okFuture)
	}
	pLL, _, okLL := LookupModelPricingWithResolver("custom-litellm-chat", &snap)
	if !okLL || pLL.InputPerMTok != 4.0 || pLL.OutputPerMTok != 16.0 {
		t.Fatalf("Lookup(custom-litellm-chat) = (%+v, %v)", pLL, okLL)
	}
	if _, _, ok := LookupModelPricingWithResolver("embed-model", &snap); ok {
		t.Fatalf("embedding model should not be priced as chat model")
	}
	if _, _, ok := LookupModelPricingWithResolver("openrouter/auto", &snap); ok {
		t.Fatalf("negative sentinel router price must be ignored")
	}
	if _, _, ok := LookupModelPricingWithResolver("ollama/local-model", &snap); ok {
		t.Fatalf("local runtime model must never be billed at cloud rates")
	}
	if _, _, ok := LookupModelPricingWithResolver("ollama/claude-opus-5-5", &snap); ok {
		t.Fatalf("local ollama-prefixed model must never match cloud pricing")
	}
}
