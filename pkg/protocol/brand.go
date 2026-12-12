package protocol

import "strings"

// BrandID identifies a harness or upstream model provider logo rendered in the UI.
type BrandID string

const (
	// Harnesses
	BrandCodex       BrandID = "codex"
	BrandOMP         BrandID = "omp"
	BrandOpenCode    BrandID = "opencode"
	BrandAntigravity BrandID = "antigravity"
	BrandDroid       BrandID = "droid"

	// Model providers
	BrandOpenAI     BrandID = "openai"
	BrandAnthropic  BrandID = "anthropic"
	BrandGoogle     BrandID = "google"
	BrandXAI        BrandID = "xai"
	BrandDeepSeek   BrandID = "deepseek"
	BrandZhipu      BrandID = "zhipu"
	BrandQwen       BrandID = "qwen"
	BrandMoonshot   BrandID = "moonshot"
	BrandMeta       BrandID = "meta"
	BrandMistral    BrandID = "mistral"
	BrandMiniMax    BrandID = "minimax"
	BrandOpenRouter BrandID = "openrouter"
)

// Valid reports whether b is a canonical BrandID.
func (b BrandID) Valid() bool {
	switch b {
	case BrandCodex, BrandOMP, BrandOpenCode, BrandAntigravity, BrandDroid,
		BrandOpenAI, BrandAnthropic, BrandGoogle, BrandXAI,
		BrandDeepSeek, BrandZhipu, BrandQwen, BrandMoonshot,
		BrandMeta, BrandMistral, BrandMiniMax, BrandOpenRouter:
		return true
	default:
		return false
	}
}

// ResolveHarnessBrand maps a HarnessKind to its canonical BrandID.
// Returns "" for unknown, empty, or PTY harness kinds.
func ResolveHarnessBrand(kind HarnessKind) BrandID {
	switch HarnessKind(strings.ToLower(strings.TrimSpace(string(kind)))) {
	case HarnessCodex:
		return BrandCodex
	case HarnessOMP:
		return BrandOMP
	case HarnessOpenCode:
		return BrandOpenCode
	case HarnessAntigravity, "antigravity":
		return BrandAntigravity
	case HarnessDroid, "factory":
		return BrandDroid
	default:
		return ""
	}
}

// ResolveModelBrand infers the upstream model-provider brand from a model's ID,
// display name, declared provider string, and hosting harness.
//
// Resolution priority:
//  1. Model slug (basename after last '/' in modelID), displayName, and earlier
//     path segments in modelID — so aggregator/routing-group models such as
//     "routing-group/grok-4.7" or "openrouter/deepseek/v4-pro" resolve to their
//     true upstream brand rather than the aggregator.
//  2. Declared provider string.
//  3. Hosting harness brand via ResolveHarnessBrand, falling back to BrandOpenRouter.
func ResolveModelBrand(modelID, displayName, provider string, harness HarnessKind) BrandID {
	id := strings.TrimSpace(modelID)
	name := strings.TrimSpace(displayName)

	var segs []string
	if id != "" {
		for _, raw := range strings.Split(id, "/") {
			if s := strings.TrimSpace(raw); s != "" {
				segs = append(segs, s)
			}
		}
	}

	// 1a. Basename after last '/'.
	if len(segs) > 0 {
		if b := matchModelBrandText(segs[len(segs)-1]); b != "" {
			return b
		}
	}

	// 1b. Display name.
	if name != "" {
		if b := matchModelBrandText(name); b != "" {
			return b
		}
	}

	// 1c. Middle and prefix path segments (closest to basename first).
	for i := len(segs) - 2; i >= 0; i-- {
		if b := matchModelBrandText(segs[i]); b != "" {
			return b
		}
		if b := matchSpecificProviderSegment(segs[i]); b != "" {
			return b
		}
	}

	// 2. Declared provider string.
	if b := matchProviderBrand(provider); b != "" {
		return b
	}

	// 3. Fallback to harness brand, else OpenRouter.
	if b := ResolveHarnessBrand(harness); b != "" {
		return b
	}
	return BrandOpenRouter
}

func matchModelBrandText(raw string) BrandID {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	switch {
	case strings.Contains(s, "grok"):
		return BrandXAI
	case strings.Contains(s, "deepseek"):
		return BrandDeepSeek
	case strings.Contains(s, "glm") ||
		strings.Contains(s, "chatglm") ||
		strings.Contains(s, "codegeex") ||
		strings.Contains(s, "zhipu") ||
		strings.Contains(s, "z-ai"):
		return BrandZhipu
	case strings.Contains(s, "claude"):
		return BrandAnthropic
	case strings.Contains(s, "gpt") ||
		strings.Contains(s, "chatgpt") ||
		strings.Contains(s, "codex") ||
		hasBoundedToken(s, "o1") ||
		hasBoundedToken(s, "o3") ||
		hasBoundedToken(s, "o4"):
		return BrandOpenAI
	case strings.Contains(s, "gemini") ||
		strings.Contains(s, "gemma") ||
		hasTokenPrefix(s, "palm") ||
		strings.Contains(s, "antigravity"):
		return BrandGoogle
	case strings.Contains(s, "qwen") ||
		hasTokenPrefix(s, "qwq") ||
		hasTokenPrefix(s, "qvq"):
		return BrandQwen
	case strings.Contains(s, "kimi") ||
		strings.Contains(s, "moonshot"):
		return BrandMoonshot
	case strings.Contains(s, "llama"):
		return BrandMeta
	case strings.Contains(s, "mistral") ||
		strings.Contains(s, "mixtral") ||
		strings.Contains(s, "codestral") ||
		strings.Contains(s, "devstral") ||
		strings.Contains(s, "pixtral") ||
		strings.Contains(s, "ministral"):
		return BrandMistral
	case strings.Contains(s, "minimax") ||
		hasTokenPrefix(s, "abab"):
		return BrandMiniMax
	default:
		return ""
	}
}

// matchSpecificProviderSegment identifies upstream model-provider namespaces in
// non-basename model ID path segments (e.g. "openrouter/anthropic/sonnet-4")
// without capturing generic aggregators like "openrouter" or "routing-group".
func matchSpecificProviderSegment(raw string) BrandID {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	switch {
	case strings.Contains(s, "openai"):
		return BrandOpenAI
	case strings.Contains(s, "anthropic"):
		return BrandAnthropic
	case strings.Contains(s, "google") || strings.Contains(s, "vertex"):
		return BrandGoogle
	case hasBoundedToken(s, "xai") || strings.Contains(s, "x-ai") || strings.Contains(s, "x.ai"):
		return BrandXAI
	case strings.Contains(s, "deepseek"):
		return BrandDeepSeek
	case strings.Contains(s, "zhipu") || hasBoundedToken(s, "zai") || strings.Contains(s, "z-ai"):
		return BrandZhipu
	case strings.Contains(s, "alibaba") || strings.Contains(s, "dashscope"):
		return BrandQwen
	case strings.Contains(s, "moonshot"):
		return BrandMoonshot
	case hasBoundedToken(s, "meta"):
		return BrandMeta
	case strings.Contains(s, "mistral"):
		return BrandMistral
	case strings.Contains(s, "minimax"):
		return BrandMiniMax
	default:
		return ""
	}
}

func matchProviderBrand(raw string) BrandID {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		return ""
	}
	switch {
	case strings.Contains(p, "openai"):
		return BrandOpenAI
	case strings.Contains(p, "anthropic") || strings.Contains(p, "claude"):
		return BrandAnthropic
	case strings.Contains(p, "google") || strings.Contains(p, "gemini") || strings.Contains(p, "vertex"):
		return BrandGoogle
	case hasBoundedToken(p, "xai") || strings.Contains(p, "x-ai") || strings.Contains(p, "x.ai") || strings.Contains(p, "grok"):
		return BrandXAI
	case strings.Contains(p, "deepseek"):
		return BrandDeepSeek
	case strings.Contains(p, "zhipu") || strings.Contains(p, "glm") || hasBoundedToken(p, "zai") || strings.Contains(p, "z-ai"):
		return BrandZhipu
	case strings.Contains(p, "qwen") || strings.Contains(p, "alibaba") || strings.Contains(p, "dashscope"):
		return BrandQwen
	case strings.Contains(p, "moonshot") || strings.Contains(p, "kimi"):
		return BrandMoonshot
	case hasBoundedToken(p, "meta"):
		return BrandMeta
	case strings.Contains(p, "mistral"):
		return BrandMistral
	case strings.Contains(p, "minimax"):
		return BrandMiniMax
	case strings.Contains(p, "opencode"):
		return BrandOpenCode
	case hasBoundedToken(p, "omp"):
		return BrandOMP
	case strings.Contains(p, "antigravity"):
		return BrandAntigravity
	case strings.Contains(p, "droid") || strings.Contains(p, "factory"):
		return BrandDroid
	case strings.Contains(p, "openrouter") || strings.Contains(p, "routing"):
		return BrandOpenRouter
	default:
		return ""
	}
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// hasBoundedToken reports whether lower-cased s contains tok delimited on both
// sides by string boundaries or non-alphanumeric characters (such as '-', '/',
// '_', ' ', '.', ':'). This ensures short model IDs like "o1"/"o3"/"o4" match
// "o3-mini" and "OpenAI o3" without false-matching "pro" or "iso3".
func hasBoundedToken(s, tok string) bool {
	if tok == "" || len(s) < len(tok) {
		return false
	}
	for i := 0; i <= len(s)-len(tok); {
		idx := strings.Index(s[i:], tok)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(tok)
		beforeOK := start == 0 || !isASCIIAlnum(s[start-1])
		afterOK := end == len(s) || !isASCIIAlnum(s[end])
		if beforeOK && afterOK {
			return true
		}
		i = start + 1
	}
	return false
}

// hasTokenPrefix reports whether lower-cased s contains tok starting at the
// beginning of s or immediately after a non-alphanumeric delimiter.
func hasTokenPrefix(s, tok string) bool {
	if tok == "" || len(s) < len(tok) {
		return false
	}
	for i := 0; i <= len(s)-len(tok); {
		idx := strings.Index(s[i:], tok)
		if idx < 0 {
			return false
		}
		start := i + idx
		if start == 0 || !isASCIIAlnum(s[start-1]) {
			return true
		}
		i = start + 1
	}
	return false
}
