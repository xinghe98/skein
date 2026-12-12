package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PricingSnapshotSchemaVersion versions the compact on-disk model pricing cache.
const PricingSnapshotSchemaVersion = 1

// PricingSnapshot is a compact, immutable, concurrency-safe pricing lookup table
// compiled from one or more public online model pricing catalogs (e.g. models.dev,
// OpenRouter, LiteLLM).
type PricingSnapshot struct {
	SchemaVersion int                     `json:"schema_version"`
	SyncedAt      time.Time               `json:"synced_at"`
	Sources       []string                `json:"sources,omitempty"`
	Exact         map[string]ModelPricing `json:"exact,omitempty"`
	Canonical     map[string]ModelPricing `json:"canonical,omitempty"`
}

// PricingCatalogEntry is a normalized pricing record extracted from an external
// public model pricing feed prior to deterministic priority-ordered merging.
type PricingCatalogEntry struct {
	Provider      string
	ModelID       string
	CanonicalSlug string
	Pricing       ModelPricing
	Priority      int
	ExactOnly     bool
}

// Empty reports whether s holds no usable model pricing entries.
func (s *PricingSnapshot) Empty() bool {
	return s == nil || (len(s.Exact) == 0 && len(s.Canonical) == 0)
}

// LookupModelPricing resolves USD-per-1M-token rates for modelID against s using
// deterministic multi-tier matching (exact provider/model -> provider alias ->
// canonical bare slug with effort/version/date normalization).
func (s *PricingSnapshot) LookupModelPricing(modelID string) (ModelPricing, string, bool) {
	if s.Empty() || isLocalRuntimeModel(modelID) {
		return ModelPricing{}, "", false
	}
	raw := strings.ToLower(strings.TrimSpace(modelID))
	if raw == "" {
		return ModelPricing{}, "", false
	}
	if strings.HasSuffix(raw, ":free") {
		return ModelPricing{}, UsagePricingSourceOnline, true
	}

	// 1. Exact raw match (preserves explicit variants like ":batch" or full gateway paths).
	rawNoTilde := strings.TrimPrefix(raw, "~")
	if p, ok := s.Exact[rawNoTilde]; ok && p.Valid() {
		return p, UsagePricingSourceOnline, true
	}

	// Split off tag suffix (:latest, @20250514, etc.) for canonical resolution.
	base := rawNoTilde
	if idx := strings.IndexAny(base, ":@"); idx > 0 {
		base = base[:idx]
	}
	base = strings.TrimSpace(base)
	if base == "" {
		return ModelPricing{}, "", false
	}

	segs := splitNonEmptyPathSegments(base)
	if len(segs) == 0 {
		return ModelPricing{}, "", false
	}
	bareSlug := segs[len(segs)-1]
	slugCandidates := buildPricingSlugCandidates(bareSlug)

	// 2. Provider-qualified exact matches (most specific path prefix first).
	if len(segs) >= 2 {
		providerPrefixes := buildProviderLookupPrefixes(segs[:len(segs)-1])
		for _, pref := range providerPrefixes {
			for _, cand := range slugCandidates {
				key := pref + "/" + cand
				if p, ok := s.Exact[key]; ok && p.Valid() {
					return p, UsagePricingSourceOnline, true
				}
			}
		}
	}

	// 3. Canonical bare slug matches (first-party official rates win over resellers).
	for _, cand := range slugCandidates {
		if p, ok := s.Canonical[cand]; ok && p.Valid() {
			return p, UsagePricingSourceOnline, true
		}
		if p, ok := s.Exact[cand]; ok && p.Valid() {
			return p, UsagePricingSourceOnline, true
		}
	}

	return ModelPricing{}, "", false
}

// NormalizePricingRates validates and normalizes USD-per-1M-token input/output/cache
// pricing values. When cache_read or cache_write is omitted (nil), paid models fall
// back to inputPerMTok so prompt-cache token buckets are never silently under-billed.
func NormalizePricingRates(inputPerMTok, outputPerMTok float64, cacheReadPerMTok, cacheWritePerMTok *float64) (ModelPricing, bool) {
	if !isValidRate(inputPerMTok) || !isValidRate(outputPerMTok) {
		return ModelPricing{}, false
	}
	inRate := roundRatePerMTok(inputPerMTok)
	outRate := roundRatePerMTok(outputPerMTok)

	cacheRead := inRate
	if cacheReadPerMTok != nil && isValidRate(*cacheReadPerMTok) {
		cacheRead = roundRatePerMTok(*cacheReadPerMTok)
	}
	cacheWrite := inRate
	if cacheWritePerMTok != nil && isValidRate(*cacheWritePerMTok) {
		// Some catalogs emit 0 for cache_write when no surcharge applies, while
		// non-Codex harnesses track cache_write separately from uncached input.
		if *cacheWritePerMTok > 0 || inRate == 0 {
			cacheWrite = roundRatePerMTok(*cacheWritePerMTok)
		}
	}
	if inRate == 0 && outRate == 0 {
		cacheRead = 0
		cacheWrite = 0
	}

	return ModelPricing{
		InputPerMTok:      inRate,
		OutputPerMTok:     outRate,
		CacheReadPerMTok:  cacheRead,
		CacheWritePerMTok: cacheWrite,
	}, true
}

func roundRatePerMTok(v float64) float64 {
	return math.Round(v*1_000_000) / 1_000_000
}

// BuildPricingSnapshot merges parsed catalog entries into a deterministic, compact
// PricingSnapshot. Higher-priority entries (first-party official providers > OpenRouter >
// cloud gateways > third-party aggregators) win deterministically on canonical slugs.
func BuildPricingSnapshot(syncedAt time.Time, sources []string, entries []PricingCatalogEntry) PricingSnapshot {
	if syncedAt.IsZero() {
		syncedAt = time.Now().UTC()
	} else {
		syncedAt = syncedAt.UTC()
	}

	cleanSources := make([]string, 0, len(sources))
	seenSrc := make(map[string]struct{}, len(sources))
	for _, src := range sources {
		s := strings.TrimSpace(src)
		if s == "" {
			continue
		}
		if _, dup := seenSrc[s]; dup {
			continue
		}
		seenSrc[s] = struct{}{}
		cleanSources = append(cleanSources, s)
	}
	sort.Strings(cleanSources)

	sorted := append([]PricingCatalogEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority > sorted[j].Priority
		}
		if sorted[i].Provider != sorted[j].Provider {
			return sorted[i].Provider < sorted[j].Provider
		}
		if sorted[i].ModelID != sorted[j].ModelID {
			return sorted[i].ModelID < sorted[j].ModelID
		}
		return sorted[i].CanonicalSlug < sorted[j].CanonicalSlug
	})

	exact := make(map[string]ModelPricing, len(sorted))
	canonical := make(map[string]ModelPricing, len(sorted))

	registerExact := func(key string, p ModelPricing) {
		key = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(key, "~")))
		if key == "" || isLocalRuntimeModel(key) {
			return
		}
		if existing, exists := exact[key]; !exists {
			exact[key] = p
		} else if existing.ContextWindow <= 0 && p.ContextWindow > 0 {
			existing.ContextWindow = p.ContextWindow
			exact[key] = existing
		}
	}
	registerCanonical := func(slug string, p ModelPricing) {
		slug = normalizeCatalogSlugKey(slug)
		if slug == "" || isLocalRuntimeModel(slug) {
			return
		}
		// Never let 0/0 promotional/subscription rows override or populate bare paid slugs.
		if p.InputPerMTok == 0 && p.OutputPerMTok == 0 {
			return
		}
		if existing, exists := canonical[slug]; !exists {
			canonical[slug] = p
		} else if existing.ContextWindow <= 0 && p.ContextWindow > 0 {
			existing.ContextWindow = p.ContextWindow
			canonical[slug] = existing
		}
	}

	for _, e := range sorted {
		if !e.Pricing.Valid() {
			continue
		}
		rawID := strings.ToLower(strings.TrimSpace(e.ModelID))
		if rawID == "" || isLocalRuntimeModel(rawID) {
			continue
		}
		prov := canonicalizePricingProvider(e.Provider)
		exactOnly := e.ExactOnly || strings.HasPrefix(rawID, "~") || hasNonCanonicalVariantTag(rawID)

		idNoTilde := strings.TrimPrefix(rawID, "~")
		// Register exact keys.
		if prov != "" && !strings.HasPrefix(idNoTilde, prov+"/") && !strings.Contains(idNoTilde, "/") {
			registerExact(prov+"/"+idNoTilde, e.Pricing)
			if rawProv := strings.ToLower(strings.TrimSpace(e.Provider)); rawProv != "" && rawProv != prov {
				registerExact(rawProv+"/"+idNoTilde, e.Pricing)
			}
		} else {
			registerExact(idNoTilde, e.Pricing)
			if prov != "" && !strings.HasPrefix(idNoTilde, prov+"/") {
				registerExact(prov+"/"+idNoTilde, e.Pricing)
			}
		}
		// Also register dot->dash normalized exact key for Claude models so
		// "anthropic/claude-opus-4.6" and "anthropic/claude-opus-4-6" align.
		if normExact := normalizeProviderQualifiedKey(idNoTilde); normExact != "" && normExact != idNoTilde {
			registerExact(normExact, e.Pricing)
		}
		if prov != "" && !strings.Contains(idNoTilde, "/") {
			if normSlug := normalizeCatalogSlugKey(idNoTilde); normSlug != "" && normSlug != idNoTilde {
				registerExact(prov+"/"+normSlug, e.Pricing)
			}
		}

		if e.CanonicalSlug != "" && !hasNonCanonicalVariantTag(e.CanonicalSlug) {
			normCanonFull := normalizeProviderQualifiedKey(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(e.CanonicalSlug)), "~"))
			if normCanonFull != "" {
				registerExact(normCanonFull, e.Pricing)
			}
		}

		if exactOnly {
			continue
		}

		// Register canonical bare slug(s).
		bare := extractBareModelSlug(idNoTilde)
		if bare != "" {
			registerCanonical(bare, e.Pricing)
		}
		if e.CanonicalSlug != "" && !hasNonCanonicalVariantTag(e.CanonicalSlug) {
			if canonBare := extractBareModelSlug(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(e.CanonicalSlug)), "~")); canonBare != "" {
				registerCanonical(canonBare, e.Pricing)
			}
		}
	}

	return PricingSnapshot{
		SchemaVersion: PricingSnapshotSchemaVersion,
		SyncedAt:      syncedAt,
		Sources:       cleanSources,
		Exact:         exact,
		Canonical:     canonical,
	}
}

// ParseModelsDevPricing parses the public https://models.dev/api.json catalog
// (USD per 1M tokens) resiliently so malformed individual models never fail the feed.
func ParseModelsDevPricing(raw []byte) ([]PricingCatalogEntry, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("pricing: empty models.dev payload")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("pricing: decode models.dev root: %w", err)
	}
	if len(root) == 0 {
		return nil, fmt.Errorf("pricing: models.dev payload contained no providers")
	}

	providerKeys := make([]string, 0, len(root))
	for k := range root {
		providerKeys = append(providerKeys, k)
	}
	sort.Strings(providerKeys)

	entries := make([]PricingCatalogEntry, 0, 1024)
	for _, provKey := range providerKeys {
		var prov struct {
			ID     string                     `json:"id"`
			Models map[string]json.RawMessage `json:"models"`
		}
		if err := json.Unmarshal(root[provKey], &prov); err != nil || len(prov.Models) == 0 {
			continue
		}
		provider := strings.ToLower(strings.TrimSpace(prov.ID))
		if provider == "" {
			provider = strings.ToLower(strings.TrimSpace(provKey))
		}
		if isLocalRuntimeProvider(provider) {
			continue
		}

		modelKeys := make([]string, 0, len(prov.Models))
		for mk := range prov.Models {
			modelKeys = append(modelKeys, mk)
		}
		sort.Strings(modelKeys)

		for _, mk := range modelKeys {
			var m struct {
				ID    string          `json:"id"`
				Cost  json.RawMessage `json:"cost"`
				Limit struct {
					Context json.RawMessage `json:"context"`
				} `json:"limit"`
			}
			if err := json.Unmarshal(prov.Models[mk], &m); err != nil || len(bytes.TrimSpace(m.Cost)) == 0 || bytes.Equal(bytes.TrimSpace(m.Cost), []byte("null")) {
				continue
			}
			pricing, ok := parseModelsDevCostObject(m.Cost)
			if !ok {
				continue
			}
			if ctxWin := parsePositiveInt64(m.Limit.Context); ctxWin > 0 {
				pricing.ContextWindow = ctxWin
			}
			modelID := strings.TrimSpace(m.ID)
			if modelID == "" {
				modelID = strings.TrimSpace(mk)
			}
			if modelID == "" {
				continue
			}
			bare := extractBareModelSlug(modelID)
			prio := modelsDevProviderPriority(provider, bare)
			entries = append(entries, PricingCatalogEntry{
				Provider: provider,
				ModelID:  modelID,
				Pricing:  pricing,
				Priority: prio,
			})
		}
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("pricing: models.dev payload contained no priced models")
	}
	return entries, nil
}

func parseModelsDevCostObject(raw json.RawMessage) (ModelPricing, bool) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || len(obj) == 0 {
		return ModelPricing{}, false
	}

	// Schema v1 flat layout: {"input": 2, "output": 10, "cache_read": 0.2, "cache_write": 2.5}
	inVal, hasIn := parseFlexFloatPtr(obj["input"])
	outVal, hasOut := parseFlexFloatPtr(obj["output"])
	if hasIn && hasOut {
		crVal, _ := parseFlexFloatPtr(obj["cache_read"])
		cwVal, _ := parseCacheWriteRatePtr(obj["cache_write"])
		return NormalizePricingRates(*inVal, *outVal, crVal, cwVal)
	}

	// Schema v2 nested layout: {"text": {"input": {"price": 1.25, "cache": {"read": 0.125, "write": 1.25}}, "output": {"price": 10}}}
	if textRaw, ok := obj["text"]; ok && len(textRaw) > 0 {
		var textObj struct {
			Input struct {
				Price json.RawMessage `json:"price"`
				Cache struct {
					Read  json.RawMessage `json:"read"`
					Write json.RawMessage `json:"write"`
				} `json:"cache"`
			} `json:"input"`
			Output struct {
				Price json.RawMessage `json:"price"`
			} `json:"output"`
		}
		if err := json.Unmarshal(textRaw, &textObj); err == nil {
			inV, okIn := parseFlexFloatPtr(textObj.Input.Price)
			outV, okOut := parseFlexFloatPtr(textObj.Output.Price)
			if okIn && okOut {
				crV, _ := parseFlexFloatPtr(textObj.Input.Cache.Read)
				cwV, _ := parseCacheWriteRatePtr(textObj.Input.Cache.Write)
				return NormalizePricingRates(*inV, *outV, crV, cwV)
			}
		}
	}

	return ModelPricing{}, false
}

// ParseOpenRouterPricing parses the public https://openrouter.ai/api/v1/models feed
// (string-encoded USD per single token -> converted to USD per 1M tokens).
func ParseOpenRouterPricing(raw []byte) ([]PricingCatalogEntry, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("pricing: empty openrouter payload")
	}
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("pricing: decode openrouter payload: %w", err)
	}
	if len(payload.Data) == 0 {
		return nil, fmt.Errorf("pricing: openrouter payload contained no models")
	}

	const perMillion = 1_000_000.0
	entries := make([]PricingCatalogEntry, 0, len(payload.Data))
	for _, itemRaw := range payload.Data {
		var item struct {
			ID            string          `json:"id"`
			CanonicalSlug string          `json:"canonical_slug"`
			ContextLength json.RawMessage `json:"context_length"`
			TopProvider   struct {
				ContextLength json.RawMessage `json:"context_length"`
			} `json:"top_provider"`
			Pricing struct {
				Prompt          json.RawMessage `json:"prompt"`
				Completion      json.RawMessage `json:"completion"`
				InputCacheRead  json.RawMessage `json:"input_cache_read"`
				InputCacheWrite json.RawMessage `json:"input_cache_write"`
			} `json:"pricing"`
		}
		if err := json.Unmarshal(itemRaw, &item); err != nil {
			continue
		}
		modelID := strings.TrimSpace(item.ID)
		if modelID == "" {
			continue
		}
		promptTok, okIn := parseFlexFloatPtr(item.Pricing.Prompt)
		compTok, okOut := parseFlexFloatPtr(item.Pricing.Completion)
		if !okIn || !okOut || *promptTok < 0 || *compTok < 0 {
			continue
		}
		var crPtr, cwPtr *float64
		if v, ok := parseFlexFloatPtr(item.Pricing.InputCacheRead); ok && *v >= 0 {
			scaled := *v * perMillion
			crPtr = &scaled
		}
		if v, ok := parseFlexFloatPtr(item.Pricing.InputCacheWrite); ok && *v >= 0 {
			scaled := *v * perMillion
			cwPtr = &scaled
		}
		pricing, ok := NormalizePricingRates(*promptTok*perMillion, *compTok*perMillion, crPtr, cwPtr)
		if !ok {
			continue
		}
		if ctxWin := parsePositiveInt64(item.ContextLength); ctxWin > 0 {
			pricing.ContextWindow = ctxWin
		} else if ctxWin := parsePositiveInt64(item.TopProvider.ContextLength); ctxWin > 0 {
			pricing.ContextWindow = ctxWin
		}

		entries = append(entries, PricingCatalogEntry{
			Provider:      "openrouter",
			ModelID:       modelID,
			CanonicalSlug: strings.TrimSpace(item.CanonicalSlug),
			Pricing:       pricing,
			Priority:      300,
			ExactOnly:     strings.HasPrefix(modelID, "~") || hasNonCanonicalVariantTag(modelID),
		})
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("pricing: openrouter payload contained no priced models")
	}
	return entries, nil
}

// ParseLiteLLMPricing parses the public LiteLLM model_prices_and_context_window.json
// catalog (float USD per single token -> converted to USD per 1M tokens).
func ParseLiteLLMPricing(raw []byte) ([]PricingCatalogEntry, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("pricing: empty litellm payload")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("pricing: decode litellm payload: %w", err)
	}
	if len(root) == 0 {
		return nil, fmt.Errorf("pricing: litellm payload contained no models")
	}

	keys := make([]string, 0, len(root))
	for k := range root {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	const perMillion = 1_000_000.0
	entries := make([]PricingCatalogEntry, 0, len(keys))
	for _, key := range keys {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey == "" || strings.EqualFold(trimmedKey, "sample_spec") {
			continue
		}
		var item struct {
			Provider       string          `json:"litellm_provider"`
			Mode           string          `json:"mode"`
			InputCost      json.RawMessage `json:"input_cost_per_token"`
			OutputCost     json.RawMessage `json:"output_cost_per_token"`
			CacheRead      json.RawMessage `json:"cache_read_input_token_cost"`
			CacheWrite     json.RawMessage `json:"cache_creation_input_token_cost"`
			MaxInputTokens json.RawMessage `json:"max_input_tokens"`
			MaxTokens      json.RawMessage `json:"max_tokens"`
		}
		if err := json.Unmarshal(root[key], &item); err != nil {
			continue
		}
		mode := strings.ToLower(strings.TrimSpace(item.Mode))
		if mode != "" && mode != "chat" && mode != "responses" && mode != "completion" {
			continue
		}
		inTok, okIn := parseFlexFloatPtr(item.InputCost)
		outTok, okOut := parseFlexFloatPtr(item.OutputCost)
		if !okIn || !okOut || *inTok < 0 || *outTok < 0 {
			continue
		}
		var crPtr, cwPtr *float64
		if v, ok := parseFlexFloatPtr(item.CacheRead); ok && *v >= 0 {
			scaled := *v * perMillion
			crPtr = &scaled
		}
		if v, ok := parseFlexFloatPtr(item.CacheWrite); ok && *v >= 0 {
			scaled := *v * perMillion
			cwPtr = &scaled
		}
		pricing, ok := NormalizePricingRates(*inTok*perMillion, *outTok*perMillion, crPtr, cwPtr)
		if !ok {
			continue
		}
		if ctxWin := parsePositiveInt64(item.MaxInputTokens); ctxWin > 0 {
			pricing.ContextWindow = ctxWin
		} else if ctxWin := parsePositiveInt64(item.MaxTokens); ctxWin > 0 {
			pricing.ContextWindow = ctxWin
		}

		provider := strings.ToLower(strings.TrimSpace(item.Provider))
		if isLocalRuntimeProvider(provider) {
			continue
		}
		bare := extractBareModelSlug(trimmedKey)
		prio := liteLLMProviderPriority(provider, bare)
		entries = append(entries, PricingCatalogEntry{
			Provider:  provider,
			ModelID:   trimmedKey,
			Pricing:   pricing,
			Priority:  prio,
			ExactOnly: hasNonCanonicalVariantTag(trimmedKey),
		})
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("pricing: litellm payload contained no priced chat models")
	}
	return entries, nil
}

func parsePositiveInt64(raw json.RawMessage) int64 {
	v, ok := parseFlexFloatPtr(raw)
	if !ok || v == nil || *v <= 0 {
		return 0
	}
	return int64(math.Round(*v))
}

func parseFlexFloatPtr(raw json.RawMessage) (*float64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false
	}
	var num float64
	if err := json.Unmarshal(trimmed, &num); err == nil {
		if math.IsNaN(num) || math.IsInf(num, 0) {
			return nil, false
		}
		return &num, true
	}
	var str string
	if err := json.Unmarshal(trimmed, &str); err == nil {
		str = strings.TrimSpace(str)
		if str == "" {
			return nil, false
		}
		parsed, err := strconv.ParseFloat(str, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return nil, false
		}
		return &parsed, true
	}
	return nil, false
}

func parseCacheWriteRatePtr(raw json.RawMessage) (*float64, bool) {
	if v, ok := parseFlexFloatPtr(raw); ok {
		return v, true
	}
	// Support Schema v2 TTL map e.g. {"5m": 6.25, "1h": 10} (prefer standard 5m tier).
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var tiers map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &tiers); err != nil {
		return nil, false
	}
	for _, pref := range []string{"5m", "default", "standard", "1h"} {
		if v, ok := parseFlexFloatPtr(tiers[pref]); ok && *v >= 0 {
			return v, true
		}
	}
	return nil, false
}

func modelsDevProviderPriority(provider, bareSlug string) int {
	canon := canonicalizePricingProvider(provider)
	if canon != "" && providerMatchesModelBrand(canon, bareSlug) {
		return 500
	}
	switch canon {
	case "openai", "anthropic", "google", "deepseek", "xai", "zhipuai", "alibaba", "moonshotai", "minimax", "mistral", "meta", "cohere", "perplexity":
		return 400
	case "openrouter":
		return 300
	case "azure", "azure-cognitive-services", "amazon-bedrock", "google-vertex", "google-vertex-anthropic", "vercel", "fireworks-ai", "togetherai", "groq":
		return 200
	default:
		return 100
	}
}

func liteLLMProviderPriority(provider, bareSlug string) int {
	canon := canonicalizePricingProvider(provider)
	if canon != "" && providerMatchesModelBrand(canon, bareSlug) {
		return 280
	}
	switch canon {
	case "openai", "anthropic", "google", "deepseek", "xai", "zhipuai", "alibaba", "moonshotai", "minimax", "mistral":
		return 250
	case "openrouter":
		return 220
	case "azure", "amazon-bedrock", "google-vertex", "google-vertex-anthropic":
		return 180
	default:
		return 120
	}
}

func canonicalizePricingProvider(raw string) string {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case "openai", "openai-compatible":
		if p == "openai" {
			return "openai"
		}
		return p
	case "anthropic":
		return "anthropic"
	case "google", "gemini", "google-ai-studio":
		return "google"
	case "deepseek":
		return "deepseek"
	case "xai", "x-ai", "x.ai":
		return "xai"
	case "zhipuai", "zhipu", "z-ai", "zai", "zhipuai-coding-plan":
		return "zhipuai"
	case "alibaba", "alibaba-cn", "dashscope", "qwen":
		return "alibaba"
	case "moonshotai", "moonshotai-cn", "moonshot":
		return "moonshotai"
	case "minimax", "minimax-cn":
		return "minimax"
	case "mistral", "mistralai":
		return "mistral"
	case "meta", "meta-llama":
		return "meta"
	case "bedrock", "bedrock_converse", "amazon-bedrock":
		return "amazon-bedrock"
	case "vertex", "vertex_ai", "vertex_ai-language-models", "google-vertex":
		return "google-vertex"
	case "vertex_ai-anthropic_models", "google-vertex-anthropic":
		return "google-vertex-anthropic"
	default:
		return p
	}
}

func providerMatchesModelBrand(canonProvider, bareSlug string) bool {
	brand := matchModelBrandText(bareSlug)
	switch canonProvider {
	case "openai":
		return brand == BrandOpenAI
	case "anthropic":
		return brand == BrandAnthropic
	case "google":
		return brand == BrandGoogle
	case "deepseek":
		return brand == BrandDeepSeek
	case "xai":
		return brand == BrandXAI
	case "zhipuai":
		return brand == BrandZhipu
	case "alibaba":
		return brand == BrandQwen
	case "moonshotai":
		return brand == BrandMoonshot
	case "minimax":
		return brand == BrandMiniMax
	case "mistral":
		return brand == BrandMistral
	case "meta":
		return brand == BrandMeta
	default:
		return false
	}
}

func isLocalRuntimeModel(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "ollama:") {
		return true
	}
	first, _, hasSlash := strings.Cut(s, "/")
	if !hasSlash {
		return false
	}
	return isLocalRuntimeProvider(first)
}

func isLocalRuntimeProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "ollama", "ollama-cloud", "lmstudio", "lm-studio", "local", "llamacpp", "llama.cpp", "vllm", "mlx", "koboldcpp", "jan":
		return true
	default:
		return false
	}
}

func hasNonCanonicalVariantTag(modelID string) bool {
	s := strings.ToLower(strings.TrimSpace(modelID))
	if idx := strings.IndexByte(s, ':'); idx > 0 {
		tag := s[idx+1:]
		switch tag {
		case "free", "batch", "extended", "nitro", "floor", "online", "exacto", "tee", "beta":
			return true
		}
	}
	if strings.HasSuffix(s, "-batch") || strings.HasSuffix(s, ":batch") {
		return true
	}
	return false
}

func splitNonEmptyPathSegments(s string) []string {
	parts := strings.Split(s, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func extractBareModelSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexAny(s, ":@"); idx > 0 {
		s = s[:idx]
	}
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	return strings.TrimSpace(s)
}

func normalizeCatalogSlugKey(slug string) string {
	s := strings.ToLower(strings.TrimSpace(slug))
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "claude-") {
		s = strings.ReplaceAll(s, ".", "-")
	}
	return s
}

func normalizeProviderQualifiedKey(key string) string {
	segs := splitNonEmptyPathSegments(strings.ToLower(strings.TrimSpace(key)))
	if len(segs) == 0 {
		return ""
	}
	segs[len(segs)-1] = normalizeCatalogSlugKey(segs[len(segs)-1])
	if len(segs) >= 2 {
		segs[len(segs)-2] = canonicalizePricingProvider(segs[len(segs)-2])
	}
	return strings.Join(segs, "/")
}

func buildProviderLookupPrefixes(prefixSegs []string) []string {
	out := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}

	full := strings.Join(prefixSegs, "/")
	add(full)
	if len(prefixSegs) >= 2 {
		last := prefixSegs[len(prefixSegs)-1]
		add(last)
		add(canonicalizePricingProvider(last))
		// Also try canonicalizing intermediate segment: e.g. openrouter/z-ai -> openrouter/zhipuai
		canonSegs := append([]string(nil), prefixSegs...)
		canonSegs[len(canonSegs)-1] = canonicalizePricingProvider(last)
		add(strings.Join(canonSegs, "/"))
	} else if len(prefixSegs) == 1 {
		add(canonicalizePricingProvider(prefixSegs[0]))
	}
	return out
}

func buildPricingSlugCandidates(bareSlug string) []string {
	out := make([]string, 0, 12)
	seen := make(map[string]struct{}, 12)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, dup := seen[s]; dup {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	addWithVersionSwaps := func(s string) {
		add(s)
		if norm := normalizeCatalogSlugKey(s); norm != s {
			add(norm)
		}
		if swapped := swapVersionDotAndDash(s, '.', '-'); swapped != s {
			add(swapped)
		}
		if swapped := swapVersionDotAndDash(s, '-', '.'); swapped != s {
			add(swapped)
		}
	}

	// 1. Exact slug & version separator variants.
	addWithVersionSwaps(bareSlug)

	// 2. Strip trailing reasoning-effort suffixes (e.g. gemini-4-neon-xhigh -> gemini-4-neon).
	noEffort := stripTrailingEffortSuffixes(bareSlug)
	if noEffort != bareSlug {
		addWithVersionSwaps(noEffort)
	}

	// 3. Strip trailing date / preview / snapshot suffixes (e.g. claude-sonnet-4.5-20250929 -> claude-sonnet-4-5).
	noDate := stripTrailingDateAndReleaseSuffixes(bareSlug)
	if noDate != bareSlug {
		addWithVersionSwaps(noDate)
	}

	// 4. Combined effort + date stripping.
	if combined := stripTrailingDateAndReleaseSuffixes(noEffort); combined != noEffort && combined != noDate {
		addWithVersionSwaps(combined)
	}
	if combined2 := stripTrailingEffortSuffixes(noDate); combined2 != noDate && combined2 != noEffort {
		addWithVersionSwaps(combined2)
	}

	return out
}

var effortSuffixes = []string{
	"-xhigh", "-high", "-medium", "-low", "-minimal", "-max", "-none",
	"-thinking", "-reasoning", "-default",
}

func stripTrailingEffortSuffixes(slug string) string {
	cur := slug
	for {
		changed := false
		for _, suf := range effortSuffixes {
			if strings.HasSuffix(cur, suf) && len(cur)-len(suf) >= 3 {
				cur = cur[:len(cur)-len(suf)]
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	return cur
}

func stripTrailingDateAndReleaseSuffixes(slug string) string {
	cur := slug
	for {
		next := stripOneReleaseSuffix(cur)
		if next == cur || len(next) < 3 {
			break
		}
		cur = next
	}
	return cur
}

func stripOneReleaseSuffix(slug string) string {
	// -YYYY-MM-DD (11 bytes)
	if len(slug) > 11 && slug[len(slug)-11] == '-' {
		tail := slug[len(slug)-10:]
		if tail[4] == '-' && tail[7] == '-' && isDigits(tail[0:4]) && isDigits(tail[5:7]) && isDigits(tail[8:10]) {
			return slug[:len(slug)-11]
		}
	}
	// -YYYYMMDD (9 bytes)
	if len(slug) > 9 && slug[len(slug)-9] == '-' && isDigits(slug[len(slug)-8:]) {
		return slug[:len(slug)-9]
	}
	// -MM-YYYY (8 bytes, e.g. -04-2026)
	if len(slug) > 8 && slug[len(slug)-8] == '-' {
		tail := slug[len(slug)-7:]
		if tail[2] == '-' && isDigits(tail[0:2]) && isDigits(tail[3:7]) {
			return slug[:len(slug)-8]
		}
	}
	// -MMDD (5 bytes, e.g. -0813, -1017, -0309)
	if len(slug) > 5 && slug[len(slug)-5] == '-' && isDigits(slug[len(slug)-4:]) {
		return slug[:len(slug)-5]
	}
	for _, suf := range []string{"-latest", "-preview", "-exp", "-beta", "-alpha"} {
		if strings.HasSuffix(slug, suf) && len(slug)-len(suf) >= 3 {
			return slug[:len(slug)-len(suf)]
		}
	}
	return slug
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// swapVersionDotAndDash converts digit<from>digit version tokens (e.g. "4.5" <-> "4-5")
// without disturbing non-numeric hyphens like "claude-opus".
func swapVersionDotAndDash(s string, from, to byte) string {
	if len(s) < 3 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	changed := false
	for i := 0; i < len(s); i++ {
		if s[i] == from && i > 0 && i+1 < len(s) && isASCIIDigit(s[i-1]) && isASCIIDigit(s[i+1]) {
			b.WriteByte(to)
			changed = true
		} else {
			b.WriteByte(s[i])
		}
	}
	if !changed {
		return s
	}
	return b.String()
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
