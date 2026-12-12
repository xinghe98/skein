// Package pricing synchronizes public online LLM token pricing catalogs
// (models.dev, OpenRouter, with LiteLLM fallback) into a compact atomic 0600
// local cache for automatic Skein usage cost calculation.
//
// Privacy & architecture invariants:
//   - Zero user data, zero credentials, zero API keys, and zero telemetry are
//     ever transmitted: requests are plain anonymous HTTP GET fetches of static
//     public model price catalogs.
//   - Zero GUI or storage dependencies; pure stdlib + pkg/protocol.
package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	DefaultModelsDevURL  = "https://models.dev/api.json"
	DefaultOpenRouterURL = "https://openrouter.ai/api/v1/models"
	DefaultLiteLLMURL    = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"

	cacheFileName        = "model-pricing.json"
	defaultFreshTTL      = 24 * time.Hour
	defaultRetryCooldown = 5 * time.Minute
	defaultFetchTimeout  = 12 * time.Second
	maxFeedResponseBytes = 24 << 20 // 24 MiB safety cap per catalog feed
	pricingUserAgent     = "skein-pricing/1"
)

// Config configures a Manager instance.
type Config struct {
	HomeDir       string
	ModelsDevURL  string
	OpenRouterURL string
	LiteLLMURL    string
	HTTPClient    *http.Client
	FreshTTL      time.Duration
	RetryCooldown time.Duration
	FetchTimeout  time.Duration
	NowFunc       func() time.Time
}

// Manager maintains an in-memory and atomic 0600 on-disk snapshot of public
// online model token pricing with singleflight deduplication and graceful
// offline fallback.
type Manager struct {
	homeDir       string
	modelsDevURL  string
	openRouterURL string
	liteLLMURL    string
	httpClient    *http.Client
	freshTTL      time.Duration
	retryCooldown time.Duration
	fetchTimeout  time.Duration
	nowFn         func() time.Time

	mu          sync.RWMutex
	snapshot    *protocol.PricingSnapshot
	origin      string // "" | "online" | "cache"
	lastAttempt time.Time
	lastErr     error
	inFlight    chan struct{}

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
}

var _ protocol.PricingResolver = (*Manager)(nil)

// NewManager initializes a pricing Manager and eagerly hydrates any valid
// on-disk cache (<homeDir>/model-pricing.json) so lookups work immediately on
// startup without blocking on the network.
func NewManager(cfg Config) *Manager {
	freshTTL := cfg.FreshTTL
	if freshTTL <= 0 {
		freshTTL = defaultFreshTTL
	}
	retryCooldown := cfg.RetryCooldown
	if retryCooldown <= 0 {
		retryCooldown = defaultRetryCooldown
	}
	fetchTimeout := cfg.FetchTimeout
	if fetchTimeout <= 0 {
		fetchTimeout = defaultFetchTimeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: fetchTimeout,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
			},
		}
	}
	nowFn := cfg.NowFunc
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}

	modelsDevURL := strings.TrimSpace(cfg.ModelsDevURL)
	openRouterURL := strings.TrimSpace(cfg.OpenRouterURL)
	liteLLMURL := strings.TrimSpace(cfg.LiteLLMURL)
	if modelsDevURL == "" && openRouterURL == "" && liteLLMURL == "" {
		modelsDevURL = DefaultModelsDevURL
		openRouterURL = DefaultOpenRouterURL
		liteLLMURL = DefaultLiteLLMURL
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())
	m := &Manager{
		homeDir:       strings.TrimSpace(cfg.HomeDir),
		modelsDevURL:  modelsDevURL,
		openRouterURL: openRouterURL,
		liteLLMURL:    liteLLMURL,
		httpClient:    httpClient,
		freshTTL:      freshTTL,
		retryCooldown: retryCooldown,
		fetchTimeout:  fetchTimeout,
		nowFn:         nowFn,
		bgCtx:         bgCtx,
		bgCancel:      bgCancel,
	}

	if m.homeDir != "" {
		if snap, ok := readDiskPricingCache(m.homeDir); ok {
			m.snapshot = &snap
			m.origin = protocol.UsagePricingSourceCache
		}
	}
	return m
}

// Close cancels any in-flight background pricing fetch and waits for exit.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.bgCancel()
	m.bgWG.Wait()
}

// LookupModelPricing resolves modelID against the active synced/cached online
// pricing snapshot. Returns (zero, "", false) if no online/cached snapshot is
// loaded or modelID is unmatched so callers can fall back to built-in rates.
func (m *Manager) LookupModelPricing(modelID string) (protocol.ModelPricing, string, bool) {
	if m == nil {
		return protocol.ModelPricing{}, "", false
	}
	m.mu.RLock()
	snap := m.snapshot
	origin := m.origin
	m.mu.RUnlock()
	if snap.Empty() {
		return protocol.ModelPricing{}, "", false
	}
	p, _, ok := snap.LookupModelPricing(modelID)
	if !ok {
		return protocol.ModelPricing{}, "", false
	}
	if origin == "" {
		origin = protocol.UsagePricingSourceOnline
	}
	return p, origin, true
}

// Metadata reports the current pricing provenance ("online" | "cache" | "builtin")
// and last successful sync timestamp (nil if only built-in rates are available).
func (m *Manager) Metadata() (source string, syncedAt *time.Time, sources []string) {
	if m == nil {
		return protocol.UsagePricingSourceBuiltin, nil, nil
	}
	m.mu.RLock()
	snap := m.snapshot
	origin := m.origin
	m.mu.RUnlock()
	if snap.Empty() {
		return protocol.UsagePricingSourceBuiltin, nil, nil
	}
	if origin == "" {
		origin = protocol.UsagePricingSourceOnline
	}
	var tsPtr *time.Time
	if !snap.SyncedAt.IsZero() {
		ts := snap.SyncedAt.UTC()
		tsPtr = &ts
	}
	srcs := append([]string(nil), snap.Sources...)
	return origin, tsPtr, srcs
}

// Prewarm starts a non-blocking singleflight background refresh when the catalog
// is missing or older than FreshTTL.
func (m *Manager) Prewarm() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bgCtx.Err() != nil || m.inFlight != nil {
		return
	}
	now := m.nowFn().UTC()
	if m.isFreshLocked(now) {
		return
	}
	if !m.lastAttempt.IsZero() && now.Sub(m.lastAttempt) < m.retryCooldown {
		return
	}
	m.startFetchLocked()
}

// EnsureReady ensures online model pricing is available for usage aggregation:
//   - force == true: waits (bounded by ctx) for a fresh singleflight network fetch.
//   - force == false and fresh snapshot loaded: returns immediately.
//   - force == false and stale snapshot loaded: returns immediately and triggers
//     a background singleflight refresh.
//   - force == false and no snapshot loaded yet (outside cooldown): waits
//     (bounded by ctx) for the initial singleflight fetch so the first Usage view
//     shows accurate online prices immediately.
func (m *Manager) EnsureReady(ctx context.Context, force bool) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	if m.bgCtx.Err() != nil {
		m.mu.Unlock()
		return m.bgCtx.Err()
	}
	now := m.nowFn().UTC()

	if !force {
		if m.isFreshLocked(now) {
			m.mu.Unlock()
			return nil
		}
		if !m.snapshot.Empty() {
			// Stale cached snapshot exists: serve immediately without blocking,
			// and refresh asynchronously in the background if outside cooldown.
			if m.inFlight == nil && (m.lastAttempt.IsZero() || now.Sub(m.lastAttempt) >= m.retryCooldown) {
				m.startFetchLocked()
			}
			m.mu.Unlock()
			return nil
		}
		// Cold start with no snapshot: respect failure cooldown unless forced.
		if m.inFlight == nil && !m.lastAttempt.IsZero() && now.Sub(m.lastAttempt) < m.retryCooldown {
			err := m.lastErr
			m.mu.Unlock()
			return err
		}
	}

	ch := m.inFlight
	if ch == nil {
		ch = m.startFetchLocked()
	}
	m.mu.Unlock()

	select {
	case <-ch:
		m.mu.RLock()
		err := m.lastErr
		m.mu.RUnlock()
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-m.bgCtx.Done():
		return m.bgCtx.Err()
	}
}

func (m *Manager) isFreshLocked(now time.Time) bool {
	if m.snapshot.Empty() || m.snapshot.SyncedAt.IsZero() {
		return false
	}
	return now.Sub(m.snapshot.SyncedAt) < m.freshTTL
}

func (m *Manager) startFetchLocked() chan struct{} {
	ch := make(chan struct{})
	m.inFlight = ch
	m.bgWG.Add(1)
	go m.runFetch(ch)
	return ch
}

func (m *Manager) runFetch(doneCh chan struct{}) {
	defer m.bgWG.Done()

	fetchCtx, cancel := context.WithTimeout(m.bgCtx, m.fetchTimeout)
	snap, fetchErr := m.fetchMergedSnapshot(fetchCtx)
	cancel()

	now := m.nowFn().UTC()
	if fetchErr == nil && !snap.Empty() {
		if m.homeDir != "" {
			_ = writeDiskPricingCache(m.homeDir, snap)
		}
	}

	m.mu.Lock()
	m.lastAttempt = now
	if fetchErr == nil && !snap.Empty() {
		cp := snap
		m.snapshot = &cp
		m.origin = protocol.UsagePricingSourceOnline
		m.lastErr = nil
	} else {
		if fetchErr == nil {
			fetchErr = errors.New("pricing: online catalogs returned zero priced models")
		}
		m.lastErr = fetchErr
	}
	if m.inFlight == doneCh {
		m.inFlight = nil
	}
	m.mu.Unlock()
	close(doneCh)
}

func (m *Manager) fetchMergedSnapshot(ctx context.Context) (protocol.PricingSnapshot, error) {
	type feedResult struct {
		name    string
		entries []protocol.PricingCatalogEntry
		err     error
	}

	primarySpecs := make([]struct {
		name  string
		url   string
		parse func([]byte) ([]protocol.PricingCatalogEntry, error)
	}, 0, 2)
	if m.modelsDevURL != "" {
		primarySpecs = append(primarySpecs, struct {
			name  string
			url   string
			parse func([]byte) ([]protocol.PricingCatalogEntry, error)
		}{name: "models.dev", url: m.modelsDevURL, parse: protocol.ParseModelsDevPricing})
	}
	if m.openRouterURL != "" {
		primarySpecs = append(primarySpecs, struct {
			name  string
			url   string
			parse func([]byte) ([]protocol.PricingCatalogEntry, error)
		}{name: "openrouter", url: m.openRouterURL, parse: protocol.ParseOpenRouterPricing})
	}

	results := make([]feedResult, len(primarySpecs))
	var wg sync.WaitGroup
	for i, spec := range primarySpecs {
		wg.Add(1)
		go func(idx int, name, url string, parse func([]byte) ([]protocol.PricingCatalogEntry, error)) {
			defer wg.Done()
			raw, err := m.httpGetBytes(ctx, url)
			if err != nil {
				results[idx] = feedResult{name: name, err: err}
				return
			}
			entries, err := parse(raw)
			results[idx] = feedResult{name: name, entries: entries, err: err}
		}(i, spec.name, spec.url, spec.parse)
	}
	wg.Wait()

	var (
		allEntries []protocol.PricingCatalogEntry
		sources    []string
		errs       []error
	)
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.name, r.err))
			continue
		}
		if len(r.entries) > 0 {
			allEntries = append(allEntries, r.entries...)
			sources = append(sources, r.name)
		}
	}

	// Only download the LiteLLM fallback feed if all primary feeds failed.
	if len(allEntries) == 0 && m.liteLLMURL != "" && ctx.Err() == nil {
		raw, err := m.httpGetBytes(ctx, m.liteLLMURL)
		if err != nil {
			errs = append(errs, fmt.Errorf("litellm: %w", err))
		} else {
			entries, parseErr := protocol.ParseLiteLLMPricing(raw)
			if parseErr != nil {
				errs = append(errs, fmt.Errorf("litellm: %w", parseErr))
			} else if len(entries) > 0 {
				allEntries = append(allEntries, entries...)
				sources = append(sources, "litellm")
			}
		}
	}

	if len(allEntries) == 0 {
		if len(errs) == 0 {
			return protocol.PricingSnapshot{}, errors.New("pricing: no online pricing sources configured")
		}
		return protocol.PricingSnapshot{}, errors.Join(errs...)
	}

	return protocol.BuildPricingSnapshot(m.nowFn().UTC(), sources, allEntries), nil
}

func (m *Manager) httpGetBytes(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", pricingUserAgent)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxFeedResponseBytes {
		return nil, fmt.Errorf("response exceeded %d bytes", maxFeedResponseBytes)
	}
	return body, nil
}

func pricingCachePath(homeDir string) string {
	trimmed := strings.TrimSpace(homeDir)
	if trimmed == "" {
		return ""
	}
	return filepath.Join(trimmed, cacheFileName)
}

func readDiskPricingCache(homeDir string) (protocol.PricingSnapshot, bool) {
	path := pricingCachePath(homeDir)
	if path == "" {
		return protocol.PricingSnapshot{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return protocol.PricingSnapshot{}, false
	}
	var snap protocol.PricingSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return protocol.PricingSnapshot{}, false
	}
	if snap.SchemaVersion != protocol.PricingSnapshotSchemaVersion || snap.Empty() {
		return protocol.PricingSnapshot{}, false
	}
	snap.SyncedAt = snap.SyncedAt.UTC()
	return snap, true
}

func writeDiskPricingCache(homeDir string, snap protocol.PricingSnapshot) error {
	path := pricingCachePath(homeDir)
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	snap.SchemaVersion = protocol.PricingSnapshotSchemaVersion
	snap.SyncedAt = snap.SyncedAt.UTC()
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".model-pricing-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		// Windows os.Rename may fail if destination exists on older filesystems; replace safely.
		_ = os.Remove(path)
		if err2 := os.Rename(tmpPath, path); err2 != nil {
			return err2
		}
	}
	ok = true
	return nil
}
