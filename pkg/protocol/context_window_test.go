package protocol

import (
	"testing"
	"time"
)

func TestParseCatalogContextWindowsAndLookup(t *testing.T) {
	modelsDevRaw := []byte(`{
		"anthropic": {
			"id": "anthropic",
			"models": {
				"claude-opus-4-6": {
					"id": "claude-opus-4-6",
					"cost": {"input": 5.0, "output": 25.0, "cache_read": 0.5, "cache_write": 6.25},
					"limit": {"context": 1000000, "output": 128000}
				}
			}
		}
	}`)
	mdEntries, err := ParseModelsDevPricing(modelsDevRaw)
	if err != nil {
		t.Fatalf("ParseModelsDevPricing: %v", err)
	}
	if len(mdEntries) != 1 || mdEntries[0].Pricing.ContextWindow != 1_000_000 {
		t.Fatalf("models.dev context window = %+v, want 1000000", mdEntries)
	}

	openRouterRaw := []byte(`{
		"data": [{
			"id": "openai/gpt-5.3-codex",
			"context_length": 400000,
			"pricing": {"prompt": "0.00000175", "completion": "0.000014"}
		}]
	}`)
	orEntries, err := ParseOpenRouterPricing(openRouterRaw)
	if err != nil {
		t.Fatalf("ParseOpenRouterPricing: %v", err)
	}
	if len(orEntries) != 1 || orEntries[0].Pricing.ContextWindow != 400_000 {
		t.Fatalf("openrouter context window = %+v, want 400000", orEntries)
	}

	liteLLMRaw := []byte(`{
		"deepseek/deepseek-v4-pro": {
			"litellm_provider": "deepseek",
			"mode": "chat",
			"input_cost_per_token": 0.00000066,
			"output_cost_per_token": 0.00000198,
			"max_input_tokens": 262144
		}
	}`)
	llEntries, err := ParseLiteLLMPricing(liteLLMRaw)
	if err != nil {
		t.Fatalf("ParseLiteLLMPricing: %v", err)
	}
	if len(llEntries) != 1 || llEntries[0].Pricing.ContextWindow != 262_144 {
		t.Fatalf("litellm context window = %+v, want 262144", llEntries)
	}

	all := append(append(mdEntries, orEntries...), llEntries...)
	snap := BuildPricingSnapshot(time.Now().UTC(), []string{"models.dev", "openrouter", "litellm"}, all)

	if got := LookupModelContextWindowWithResolver("anthropic/claude-opus-4-6", &snap); got != 1_000_000 {
		t.Fatalf("resolver context window for claude-opus-4-6 = %d, want 1000000", got)
	}
	if got := LookupModelContextWindowWithResolver("gpt-5.3-codex", &snap); got != 400_000 {
		t.Fatalf("resolver context window for gpt-5.3-codex = %d, want 400000", got)
	}
	if got := LookupModelContextWindowWithResolver("deepseek-v4-pro", &snap); got != 262_144 {
		t.Fatalf("resolver context window for deepseek-v4-pro = %d, want 262144", got)
	}

	// Built-in fallback when offline (nil resolver) or unrecognized in snapshot.
	if got := LookupModelContextWindow("anthropic/claude-sonnet-4-5"); got != 200_000 {
		t.Fatalf("builtin context window for claude-sonnet-4-5 = %d, want 200000", got)
	}
	if got := LookupModelContextWindow("gemini-4-neon"); got != 1_000_000 {
		t.Fatalf("builtin context window for gemini-4-neon = %d, want 1000000", got)
	}
	if got := LookupModelContextWindow("unknown-custom-model-xyz"); got != 0 {
		t.Fatalf("builtin context window for unknown model = %d, want 0", got)
	}
}
