package pricing_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/pricing"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestManagerFetchMergeDiskCacheAndSingleflight(t *testing.T) {
	var modelsDevHits atomic.Int32
	var openRouterHits atomic.Int32
	var liteLLMHits atomic.Int32

	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models.dev":
			modelsDevHits.Add(1)
			<-gate
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"anthropic": {
					"id": "anthropic",
					"models": {
						"claude-opus-5-5": {
							"id": "claude-opus-5-5",
							"cost": {"input": 4.0, "output": 20.0, "cache_read": 0.2, "cache_write": 5.0}
						}
					}
				}
			}`))
		case "/openrouter":
			openRouterHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"data": [
					{
						"id": "acme/cloud-coder-x",
						"pricing": {"prompt": "0.000003", "completion": "0.000015", "input_cache_read": "0.0000003"}
					}
				]
			}`))
		case "/litellm":
			liteLLMHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	homeDir := t.TempDir()
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	mgr := pricing.NewManager(pricing.Config{
		HomeDir:       homeDir,
		ModelsDevURL:  srv.URL + "/models.dev",
		OpenRouterURL: srv.URL + "/openrouter",
		LiteLLMURL:    srv.URL + "/litellm",
		HTTPClient:    srv.Client(),
		NowFunc:       func() time.Time { return now },
	})
	defer mgr.Close()

	// Before sync, metadata reports builtin and LookupModelPricing returns miss.
	if src, ts, _ := mgr.Metadata(); src != protocol.UsagePricingSourceBuiltin || ts != nil {
		t.Fatalf("initial metadata = (%q, %v), want (builtin, nil)", src, ts)
	}

	// Trigger concurrent EnsureReady calls -> must coalesce into a single HTTP fetch.
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = mgr.EnsureReady(context.Background(), false)
		}(i)
	}
	time.Sleep(40 * time.Millisecond)
	close(gate)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("EnsureReady[%d]: %v", i, err)
		}
	}
	if modelsDevHits.Load() != 1 || openRouterHits.Load() != 1 {
		t.Fatalf("expected singleflight 1 hit each, got models.dev=%d openrouter=%d", modelsDevHits.Load(), openRouterHits.Load())
	}
	if liteLLMHits.Load() != 0 {
		t.Fatalf("litellm fallback should not be called when primary feeds succeed, got %d hits", liteLLMHits.Load())
	}

	// Verify merged lookups across both feeds.
	pClaude, srcClaude, okClaude := mgr.LookupModelPricing("anthropic/claude-opus-5.5-xhigh")
	if !okClaude || srcClaude != protocol.UsagePricingSourceOnline || pClaude.InputPerMTok != 4.0 || pClaude.OutputPerMTok != 20.0 {
		t.Fatalf("claude lookup = (%+v, %q, %v)", pClaude, srcClaude, okClaude)
	}
	pAcme, srcAcme, okAcme := mgr.LookupModelPricing("acme/cloud-coder-x")
	if !okAcme || srcAcme != protocol.UsagePricingSourceOnline || pAcme.InputPerMTok != 3.0 || pAcme.OutputPerMTok != 15.0 {
		t.Fatalf("acme lookup = (%+v, %q, %v)", pAcme, srcAcme, okAcme)
	}

	// Verify atomic disk cache was written and hydrates a fresh Manager offline.
	cacheFile := filepath.Join(homeDir, "model-pricing.json")
	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("expected disk cache %q: %v", cacheFile, err)
	}

	offlineMgr := pricing.NewManager(pricing.Config{
		HomeDir:       homeDir,
		ModelsDevURL:  "http://127.0.0.1:1/unreachable",
		OpenRouterURL: "http://127.0.0.1:1/unreachable",
		LiteLLMURL:    "http://127.0.0.1:1/unreachable",
		NowFunc:       func() time.Time { return now.Add(time.Hour) },
	})
	defer offlineMgr.Close()

	if src, ts, _ := offlineMgr.Metadata(); src != protocol.UsagePricingSourceCache || ts == nil || !ts.Equal(now) {
		t.Fatalf("hydrated metadata = (%q, %v), want (cache, %v)", src, ts, now)
	}
	pCached, srcCached, okCached := offlineMgr.LookupModelPricing("acme/cloud-coder-x")
	if !okCached || srcCached != protocol.UsagePricingSourceCache || pCached.InputPerMTok != 3.0 || pCached.OutputPerMTok != 15.0 {
		t.Fatalf("cached lookup = (%+v, %q, %v)", pCached, srcCached, okCached)
	}
}

func TestManagerLiteLLMFallbackAndForceRefresh(t *testing.T) {
	var priceVersion atomic.Int32
	priceVersion.Store(1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models.dev", "/openrouter":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/litellm":
			w.Header().Set("Content-Type", "application/json")
			if priceVersion.Load() == 1 {
				_, _ = w.Write([]byte(`{
					"nova-pro-online": {
						"litellm_provider": "openai",
						"mode": "chat",
						"input_cost_per_token": 0.000002,
						"output_cost_per_token": 0.000008
					}
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"nova-pro-online": {
						"litellm_provider": "openai",
						"mode": "chat",
						"input_cost_per_token": 0.000005,
						"output_cost_per_token": 0.000020
					}
				}`))
			}
		}
	}))
	defer srv.Close()

	mgr := pricing.NewManager(pricing.Config{
		HomeDir:       t.TempDir(),
		ModelsDevURL:  srv.URL + "/models.dev",
		OpenRouterURL: srv.URL + "/openrouter",
		LiteLLMURL:    srv.URL + "/litellm",
		HTTPClient:    srv.Client(),
	})
	defer mgr.Close()

	if err := mgr.EnsureReady(context.Background(), false); err != nil {
		t.Fatalf("EnsureReady fallback: %v", err)
	}
	p1, _, ok1 := mgr.LookupModelPricing("nova-pro-online")
	if !ok1 || p1.InputPerMTok != 2.0 || p1.OutputPerMTok != 8.0 {
		t.Fatalf("v1 fallback pricing = (%+v, %v), want 2/8", p1, ok1)
	}

	// Update upstream price and force refresh -> must bypass FreshTTL and pick up new rate.
	priceVersion.Store(2)
	if err := mgr.EnsureReady(context.Background(), true); err != nil {
		t.Fatalf("EnsureReady force refresh: %v", err)
	}
	p2, _, ok2 := mgr.LookupModelPricing("nova-pro-online")
	if !ok2 || p2.InputPerMTok != 5.0 || p2.OutputPerMTok != 20.0 {
		t.Fatalf("v2 forced pricing = (%+v, %v), want 5/20", p2, ok2)
	}
}

func TestManagerLiveInternetCatalogSmoke(t *testing.T) {
	if os.Getenv("SKEIN_TEST_LIVE_PRICING") != "1" {
		t.Skip("set SKEIN_TEST_LIVE_PRICING=1 to run live internet pricing catalog smoke test")
	}

	homeDir := t.TempDir()
	mgr := pricing.NewManager(pricing.Config{HomeDir: homeDir})
	defer mgr.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := mgr.EnsureReady(ctx, true); err != nil {
		t.Fatalf("live EnsureReady failed: %v", err)
	}

	origin, syncedAt, sources := mgr.Metadata()
	if origin != protocol.UsagePricingSourceOnline || syncedAt == nil || len(sources) == 0 {
		t.Fatalf("unexpected live metadata: origin=%q syncedAt=%v sources=%v", origin, syncedAt, sources)
	}
	info, err := os.Stat(filepath.Join(homeDir, "model-pricing.json"))
	if err != nil {
		t.Fatalf("expected live disk cache: %v", err)
	}
	t.Logf("live sync OK: origin=%s sources=%v syncedAt=%s cacheBytes=%d", origin, sources, syncedAt.Format(time.RFC3339), info.Size())

	for _, modelID := range []string{
		"gemini-4-neon-xhigh",
		"gemini-4-carbon",
		"anthropic/claude-opus-5-5",
		"claude-opus-5.5-high",
		"anthropic/claude-opus-4-6",
		"gpt-5.3-codex",
		"gpt-5.4",
		"openai/gpt-6.3-astra",
		"deepseek-v4-pro",
		"z-ai/glm-5.3",
		"moonshotai/kimi-k3.1-pro",
		"minimax/minimax-m4",
	} {
		p, src, ok := protocol.LookupModelPricingWithResolver(modelID, mgr)
		if !ok || src != protocol.UsagePricingSourceOnline || p.InputPerMTok <= 0 || p.OutputPerMTok <= 0 {
			t.Errorf("live lookup(%q) = (%+v, %q, %v), want positive online pricing", modelID, p, src, ok)
		} else {
			t.Logf("  %-28s -> in=$%.3f out=$%.3f cr=$%.4f cw=$%.3f (%s)", modelID, p.InputPerMTok, p.OutputPerMTok, p.CacheReadPerMTok, p.CacheWritePerMTok, src)
		}
	}
	if _, _, ok := protocol.LookupModelPricingWithResolver("ollama/local-custom-7b", mgr); ok {
		t.Errorf("local ollama model should remain unpriced even with live online catalog")
	}
}
