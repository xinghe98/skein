package protocol

import "testing"

func TestBrandIDValid(t *testing.T) {
	all := []BrandID{
		BrandCodex, BrandOMP, BrandOpenCode, BrandAntigravity, BrandDroid,
		BrandOpenAI, BrandAnthropic, BrandGoogle, BrandXAI,
		BrandDeepSeek, BrandZhipu, BrandQwen, BrandMoonshot,
		BrandMeta, BrandMistral, BrandMiniMax, BrandOpenRouter,
	}
	seen := make(map[BrandID]bool, len(all))
	for _, b := range all {
		if !b.Valid() {
			t.Errorf("BrandID(%q).Valid() = false, want true", b)
		}
		if seen[b] {
			t.Errorf("duplicate BrandID constant %q", b)
		}
		seen[b] = true
	}
	for _, bad := range []BrandID{"", "unknown", "OPENAI", "pty"} {
		if bad.Valid() {
			t.Errorf("BrandID(%q).Valid() = true, want false", bad)
		}
	}
}

func TestResolveHarnessBrand(t *testing.T) {
	cases := []struct {
		kind HarnessKind
		want BrandID
	}{
		{HarnessCodex, BrandCodex},
		{HarnessOMP, BrandOMP},
		{HarnessOpenCode, BrandOpenCode},
		{HarnessAntigravity, BrandAntigravity},
		{HarnessKind("antigravity"), BrandAntigravity},
		{HarnessDroid, BrandDroid},
		{HarnessKind("factory"), BrandDroid},
		{HarnessKind(" CODEX "), BrandCodex},
		{HarnessPTY, ""},
		{HarnessKind(""), ""},
		{HarnessKind("custom"), ""},
	}
	for _, tc := range cases {
		if got := ResolveHarnessBrand(tc.kind); got != tc.want {
			t.Errorf("ResolveHarnessBrand(%q) = %q, want %q", tc.kind, got, tc.want)
		}
	}
}

func TestResolveModelBrand(t *testing.T) {
	cases := []struct {
		name        string
		modelID     string
		displayName string
		provider    string
		harness     HarnessKind
		want        BrandID
	}{
		// Routing-group aggregator models (must resolve to true upstream model brand).
		{
			name:        "routing group Grok 4.7",
			modelID:     "routing-group/grok-4.7",
			displayName: "Grok 4.7",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandXAI,
		},
		{
			name:        "routing group DeepSeek V4.1 Flash 1017 by displayName",
			modelID:     "routing-group/ds-1017",
			displayName: "DeepSeek V4.1 Flash 1017",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandDeepSeek,
		},
		{
			name:        "routing group DeepSeek V4.1 Flash by slug",
			modelID:     "routing-group/deepseek-v4.1-flash-1017",
			displayName: "DeepSeek V4.1 Flash 1017",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandDeepSeek,
		},
		{
			name:        "routing group GLM-5.3",
			modelID:     "routing-group/glm-5.3",
			displayName: "GLM-5.3",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandZhipu,
		},
		{
			name:        "routing group unknown model falls back to OpenRouter provider",
			modelID:     "routing-group/custom-1",
			displayName: "Custom Route 1",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandOpenRouter,
		},

		// OpenRouter multi-segment paths.
		{
			name:        "openrouter middle segment deepseek",
			modelID:     "openrouter/deepseek/v4-pro",
			displayName: "V4 Pro",
			provider:    "OpenRouter",
			harness:     HarnessOpenCode,
			want:        BrandDeepSeek,
		},
		{
			name:        "openrouter middle segment anthropic",
			modelID:     "openrouter/anthropic/sonnet-4",
			displayName: "Sonnet 4",
			provider:    "OpenRouter",
			harness:     HarnessOpenCode,
			want:        BrandAnthropic,
		},
		{
			name:        "openrouter middle segment z-ai",
			modelID:     "openrouter/z-ai/v5-preview",
			displayName: "V5 Preview",
			provider:    "OpenRouter",
			harness:     HarnessOpenCode,
			want:        BrandZhipu,
		},
		{
			name:        "openrouter middle segment x-ai",
			modelID:     "openrouter/x-ai/grok-3-beta",
			displayName: "Grok 3 Beta",
			provider:    "OpenRouter",
			harness:     HarnessOpenCode,
			want:        BrandXAI,
		},
		{
			name:        "openrouter unknown falls back to OpenRouter",
			modelID:     "openrouter/auto",
			displayName: "Auto",
			provider:    "OpenRouter",
			harness:     HarnessOpenCode,
			want:        BrandOpenRouter,
		},

		// Major model families.
		{
			name:        "Claude on Anthropic",
			modelID:     "anthropic/claude-opus-4-6",
			displayName: "Claude Opus 4.6",
			provider:    "Anthropic",
			harness:     HarnessOMP,
			want:        BrandAnthropic,
		},
		{
			name:        "Claude hosted on Google Vertex prioritizes model slug over provider",
			modelID:     "vertex/claude-3-7-sonnet",
			displayName: "Claude 3.7 Sonnet",
			provider:    "Google Vertex",
			harness:     HarnessOMP,
			want:        BrandAnthropic,
		},
		{
			name:        "GPT-5.3 Codex",
			modelID:     "gpt-5.3-codex",
			displayName: "GPT-5.3 Codex",
			provider:    "OpenAI",
			harness:     HarnessCodex,
			want:        BrandOpenAI,
		},
		{
			name:        "ChatGPT slug",
			modelID:     "chatgpt-4o-latest",
			displayName: "ChatGPT 4o",
			provider:    "",
			harness:     HarnessCodex,
			want:        BrandOpenAI,
		},
		{
			name:        "OpenAI o1 preview",
			modelID:     "o1-preview",
			displayName: "o1 Preview",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandOpenAI,
		},
		{
			name:        "OpenAI o3 mini",
			modelID:     "openai/o3-mini",
			displayName: "o3-mini",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandOpenAI,
		},
		{
			name:        "OpenAI o4 mini high",
			modelID:     "o4-mini-high",
			displayName: "o4-mini High",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandOpenAI,
		},
		{
			name:        "OpenAI o3 in display name with spaces",
			modelID:     "custom/reasoning",
			displayName: "OpenAI o3 Pro",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandOpenAI,
		},
		{
			name:        "pro must NOT false-match o1/o3/o4",
			modelID:     "custom-pro-3",
			displayName: "Custom Pro 3",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandOMP,
		},
		{
			name:        "iso3 and video1 and o300 must NOT false-match o1/o3/o4",
			modelID:     "iso3-video1-o300",
			displayName: "Studio Pro",
			provider:    "",
			harness:     HarnessOpenCode,
			want:        BrandOpenCode,
		},
		{
			name:        "Gemini 2.5 Pro stays Google despite pro",
			modelID:     "gemini-2.5-pro",
			displayName: "Gemini 2.5 Pro",
			provider:    "Google",
			harness:     HarnessAntigravity,
			want:        BrandGoogle,
		},
		{
			name:        "Gemma model",
			modelID:     "gemma-3-27b",
			displayName: "Gemma 3 27B",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandGoogle,
		},
		{
			name:        "PaLM model",
			modelID:     "palm-2-codechat",
			displayName: "PaLM 2",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandGoogle,
		},
		{
			name:        "Antigravity named model",
			modelID:     "antigravity-alpha",
			displayName: "Antigravity Alpha",
			provider:    "",
			harness:     HarnessAntigravity,
			want:        BrandGoogle,
		},
		{
			name:        "Qwen 3",
			modelID:     "qwen3-coder-480b",
			displayName: "Qwen3 Coder",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandQwen,
		},
		{
			name:        "QwQ reasoning",
			modelID:     "qwq-32b",
			displayName: "QwQ 32B",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandQwen,
		},
		{
			name:        "QVQ vision",
			modelID:     "qvq-72b-preview",
			displayName: "QVQ 72B",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandQwen,
		},
		{
			name:        "Kimi K2",
			modelID:     "moonshotai/kimi-k2",
			displayName: "Kimi K2",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandMoonshot,
		},
		{
			name:        "Moonshot v1",
			modelID:     "moonshot-v1-128k",
			displayName: "Moonshot 128K",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandMoonshot,
		},
		{
			name:        "Llama 4",
			modelID:     "meta-llama/llama-4-maverick",
			displayName: "Llama 4 Maverick",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandMeta,
		},
		{
			name:        "Mistral Devstral",
			modelID:     "devstral-small-2505",
			displayName: "Devstral Small",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandMistral,
		},
		{
			name:        "Mistral Codestral",
			modelID:     "codestral-latest",
			displayName: "Codestral",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandMistral,
		},
		{
			name:        "Mistral Mixtral",
			modelID:     "mixtral-8x22b",
			displayName: "Mixtral 8x22B",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandMistral,
		},
		{
			name:        "Mistral Pixtral",
			modelID:     "pixtral-large",
			displayName: "Pixtral Large",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandMistral,
		},
		{
			name:        "Mistral Ministral",
			modelID:     "ministral-8b",
			displayName: "Ministral 8B",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandMistral,
		},
		{
			name:        "MiniMax M1",
			modelID:     "minimax-m1",
			displayName: "MiniMax M1",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandMiniMax,
		},
		{
			name:        "MiniMax abab",
			modelID:     "abab6.5s-chat",
			displayName: "ABAB 6.5s",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandMiniMax,
		},
		{
			name:        "Zhipu ChatGLM and CodeGeeX",
			modelID:     "codegeex-4",
			displayName: "CodeGeeX 4",
			provider:    "",
			harness:     HarnessOMP,
			want:        BrandZhipu,
		},
		{
			name:        "DeepSeek distill Qwen stays DeepSeek",
			modelID:     "deepseek-r1-distill-qwen-32b",
			displayName: "DeepSeek R1 Distill Qwen 32B",
			provider:    "routing group",
			harness:     HarnessOMP,
			want:        BrandDeepSeek,
		},

		// Provider-based resolution when slug/name are generic.
		{
			name:        "Orchestrator on Google provider",
			modelID:     "orchestrator-neon",
			displayName: "Orchestrator (Neon)",
			provider:    "Google",
			harness:     HarnessAntigravity,
			want:        BrandGoogle,
		},
		{
			name:        "Big Pickle on OpenCode provider",
			modelID:     "opencode/big-pickle",
			displayName: "Big Pickle",
			provider:    "OpenCode",
			harness:     HarnessOpenCode,
			want:        BrandOpenCode,
		},
		{
			name:        "Provider DashScope resolves Qwen",
			modelID:     "custom-coder",
			displayName: "Custom Coder",
			provider:    "Alibaba DashScope",
			harness:     HarnessOMP,
			want:        BrandQwen,
		},
		{
			name:        "Provider ZAI resolves Zhipu",
			modelID:     "custom-chat",
			displayName: "Custom Chat",
			provider:    "ZAI",
			harness:     HarnessOMP,
			want:        BrandZhipu,
		},
		{
			name:        "Provider Antigravity resolves BrandAntigravity",
			modelID:     "custom-agent",
			displayName: "Custom Agent",
			provider:    "Antigravity",
			harness:     HarnessAntigravity,
			want:        BrandAntigravity,
		},
		{
			name:        "Factory Auto Model resolves BrandDroid",
			modelID:     "auto",
			displayName: "Auto Model",
			provider:    "Factory",
			harness:     HarnessDroid,
			want:        BrandDroid,
		},
		{
			name:        "Droid hosted Claude resolves BrandAnthropic",
			modelID:     "claude-opus-5-5",
			displayName: "Opus 5.5",
			provider:    "Anthropic",
			harness:     HarnessDroid,
			want:        BrandAnthropic,
		},
		{
			name:        "Droid unknown model falls back to BrandDroid",
			modelID:     "beam-1.0",
			displayName: "Beam 1.0",
			provider:    "",
			harness:     HarnessDroid,
			want:        BrandDroid,
		},
		{
			name:        "Provider company must NOT false-match OMP",
			modelID:     "internal-model",
			displayName: "Internal Model",
			provider:    "My Company",
			harness:     HarnessCodex,
			want:        BrandCodex,
		},
		{
			name:        "Provider metadata must NOT false-match Meta",
			modelID:     "internal-model",
			displayName: "Internal Model",
			provider:    "Metadata Lab",
			harness:     HarnessAntigravity,
			want:        BrandAntigravity,
		},

		// Harness fallback and final OpenRouter fallback.
		{
			name:        "Unknown model falls back to Codex harness",
			modelID:     "opaque-1",
			displayName: "Opaque 1",
			provider:    "",
			harness:     HarnessCodex,
			want:        BrandCodex,
		},
		{
			name:        "Unknown model falls back to Antigravity harness",
			modelID:     "opaque-2",
			displayName: "Opaque 2",
			provider:    "",
			harness:     HarnessAntigravity,
			want:        BrandAntigravity,
		},
		{
			name:        "Completely unknown with empty harness falls back to OpenRouter",
			modelID:     "",
			displayName: "",
			provider:    "",
			harness:     "",
			want:        BrandOpenRouter,
		},
		{
			name:        "Completely unknown with PTY harness falls back to OpenRouter",
			modelID:     "shell",
			displayName: "Shell",
			provider:    "",
			harness:     HarnessPTY,
			want:        BrandOpenRouter,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveModelBrand(tc.modelID, tc.displayName, tc.provider, tc.harness)
			if got != tc.want {
				t.Errorf("ResolveModelBrand(%q, %q, %q, %q) = %q, want %q",
					tc.modelID, tc.displayName, tc.provider, tc.harness, got, tc.want)
			}
		})
	}
}
