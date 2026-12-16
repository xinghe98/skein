package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

type fakeQuotaFetcher struct {
	mu          sync.Mutex
	fingerprint string
	fpErr       error
	freshTTL    time.Duration
	manualFloor time.Duration
	timeout     time.Duration
	fetchFn     func(ctx context.Context) (adapter.QuotaFetchResult, error)
	fetchCalls  atomic.Int32
}

var _ adapter.QuotaFetcher = (*fakeQuotaFetcher)(nil)

func (f *fakeQuotaFetcher) QuotaContextFingerprint(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fingerprint, f.fpErr
}

func (f *fakeQuotaFetcher) FetchQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	f.fetchCalls.Add(1)
	f.mu.Lock()
	fn := f.fetchFn
	f.mu.Unlock()
	if fn == nil {
		return adapter.QuotaFetchResult{}, errors.New("no fetchFn configured")
	}
	return fn(ctx)
}

func (f *fakeQuotaFetcher) QuotaFreshTTL() time.Duration    { return f.freshTTL }
func (f *fakeQuotaFetcher) QuotaManualFloor() time.Duration { return f.manualFloor }
func (f *fakeQuotaFetcher) QuotaTimeout() time.Duration     { return f.timeout }

func (f *fakeQuotaFetcher) setFingerprint(fp string) {
	f.mu.Lock()
	f.fingerprint = fp
	f.mu.Unlock()
}

func (f *fakeQuotaFetcher) setFetchFn(fn func(ctx context.Context) (adapter.QuotaFetchResult, error)) {
	f.mu.Lock()
	f.fetchFn = fn
	f.mu.Unlock()
}

func sampleCodexEntry(usedPct float64, fetchedAt time.Time, resetsAt *time.Time) protocol.UsageQuotaEntry {
	return protocol.UsageQuotaEntry{
		ID:           "codex",
		Harness:      protocol.HarnessCodex,
		Provider:     "openai",
		DisplayName:  "Codex CLI",
		Brand:        protocol.BrandCodex,
		AccountLabel: "alice.smith@example.com", // manager must mask to a***@example.com
		Plan:         "Plus",
		Status:       protocol.QuotaStatusReady,
		Source:       protocol.QuotaSourceCodexRPC,
		Windows: []protocol.UsageQuotaWindow{
			{
				ID:               "5h",
				Label:            "5h",
				WindowKind:       protocol.QuotaWindowKind5H,
				DurationMinutes:  300,
				UsedPercent:      usedPct,
				RemainingPercent: 100 - usedPct,
				HasPercent:       true,
				ResetsAt:         resetsAt,
				Status:           protocol.ComputeQuotaWindowStatus(usedPct, true, nil),
			},
		},
		FetchedAt: &fetchedAt,
	}
}

func waitForSignal(t *testing.T, ch <-chan protocol.HarnessKind, timeout time.Duration) protocol.HarnessKind {
	t.Helper()
	select {
	case kind := <-ch:
		return kind
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for UsageQuotaManager onChanged callback")
		return ""
	}
}

func TestUsageQuotaManagerSingleflightTTLAndManualFloor(t *testing.T) {
	baseNow := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	curNow := baseNow
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	changedCh := make(chan protocol.HarnessKind, 8)
	mgr := daemon.NewUsageQuotaManager("", func(kind protocol.HarnessKind) {
		changedCh <- kind
	})
	defer mgr.Close()
	mgr.SetNowFunc(nowFn)

	startedCh := make(chan struct{}, 2)
	releaseCh := make(chan struct{})
	resetsAt := baseNow.Add(4 * time.Hour)

	fetcher := &fakeQuotaFetcher{
		fingerprint: "fp-1",
		freshTTL:    3 * time.Minute,
		manualFloor: 20 * time.Second,
		timeout:     5 * time.Second,
		fetchFn: func(ctx context.Context) (adapter.QuotaFetchResult, error) {
			startedCh <- struct{}{}
			select {
			case <-releaseCh:
			case <-ctx.Done():
				return adapter.QuotaFetchResult{}, ctx.Err()
			}
			ts := nowFn()
			return adapter.QuotaFetchResult{
				Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(30, ts, &resetsAt)},
				ContextHash: "fp-1",
				FetchedAt:   ts,
			}, nil
		},
	}

	// 1. Concurrent SnapshotAndTriggerAsync calls coalesce into a single FetchQuotas invocation.
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entries, refreshing := mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, false)
			if !refreshing || len(entries) != 1 || entries[0].Status != protocol.QuotaStatusLoading || !entries[0].Refreshing {
				t.Errorf("expected single loading placeholder while in-flight, got refreshing=%v entries=%+v", refreshing, entries)
			}
		}()
	}
	wg.Wait()

	<-startedCh
	close(releaseCh)

	if kind := waitForSignal(t, changedCh, 2*time.Second); kind != protocol.HarnessCodex {
		t.Fatalf("onChanged kind = %q, want codex", kind)
	}
	if calls := fetcher.fetchCalls.Load(); calls != 1 {
		t.Fatalf("singleflight broken: fetchCalls = %d, want 1", calls)
	}

	// 2. Fresh cache hit within TTL: no subprocess spawned, account label masked.
	advance(10 * time.Second)
	entries, refreshing := mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, false)
	if refreshing || len(entries) != 1 || entries[0].Status != protocol.QuotaStatusReady {
		t.Fatalf("expected fresh ready cache hit, got refreshing=%v entries=%+v", refreshing, entries)
	}
	if entries[0].AccountLabel != "a***@example.com" {
		t.Fatalf("expected masked AccountLabel a***@example.com, got %q", entries[0].AccountLabel)
	}
	if calls := fetcher.fetchCalls.Load(); calls != 1 {
		t.Fatalf("fresh cache hit should not spawn probe, fetchCalls = %d", calls)
	}

	// 3. Anti-ban manual refresh floor: force=true inside manualFloor (10s < 20s) MUST NOT respawn!
	entries, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if refreshing || len(entries) != 1 || entries[0].Status != protocol.QuotaStatusReady {
		t.Fatalf("expected manualFloor to throttle force refresh, got refreshing=%v entries=%+v", refreshing, entries)
	}
	if calls := fetcher.fetchCalls.Load(); calls != 1 {
		t.Fatalf("manualFloor violated: fetchCalls = %d, want 1", calls)
	}

	// 4. Advance past manualFloor (25s > 20s) while still inside freshTTL (3m): force=true now refreshes!
	advance(15 * time.Second)
	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		ts := nowFn()
		return adapter.QuotaFetchResult{
			Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(45, ts, &resetsAt)},
			ContextHash: "fp-1",
			FetchedAt:   ts,
		}, nil
	})
	entries, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if !refreshing || len(entries) != 1 || !entries[0].Refreshing {
		t.Fatalf("expected background refresh after manualFloor, got refreshing=%v entries=%+v", refreshing, entries)
	}
	waitForSignal(t, changedCh, 2*time.Second)
	if calls := fetcher.fetchCalls.Load(); calls != 2 {
		t.Fatalf("expected 2nd fetch after manualFloor, fetchCalls = %d", calls)
	}
	cached := mgr.CachedEntries(protocol.HarnessCodex)
	if len(cached) != 1 || cached[0].Windows[0].UsedPercent != 45 {
		t.Fatalf("unexpected refreshed cached entry: %+v", cached)
	}

	// 5. Nil fetcher returns clean unsupported entry.
	unsup, unsupRef := mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessDroid, "Factory Droid", nil, false)
	if unsupRef || len(unsup) != 1 || unsup[0].Status != protocol.QuotaStatusUnsupported || unsup[0].DisplayName != "Factory Droid" {
		t.Fatalf("unexpected nil-fetcher result: refreshing=%v entries=%+v", unsupRef, unsup)
	}
}

func TestUsageQuotaManagerStaleRetentionInvalidationAndElapsedResets(t *testing.T) {
	baseNow := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	curNow := baseNow
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	changedCh := make(chan protocol.HarnessKind, 16)
	homeDir := t.TempDir()
	mgr := daemon.NewUsageQuotaManager(homeDir, func(kind protocol.HarnessKind) {
		changedCh <- kind
	})
	defer mgr.Close()
	mgr.SetNowFunc(nowFn)

	resetSoon := baseNow.Add(2 * time.Hour)
	fetcher := &fakeQuotaFetcher{
		fingerprint: "fp-a",
		freshTTL:    1 * time.Minute,
		manualFloor: 10 * time.Second,
		timeout:     5 * time.Second,
		fetchFn: func(context.Context) (adapter.QuotaFetchResult, error) {
			ts := nowFn()
			return adapter.QuotaFetchResult{
				Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(60, ts, &resetSoon)},
				ContextHash: "fp-a",
				FetchedAt:   ts,
			}, nil
		},
	}

	// Initial valid fetch.
	_, refreshing := mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, false)
	if !refreshing {
		t.Fatalf("expected initial fetch to run asynchronously")
	}
	waitForSignal(t, changedCh, 2*time.Second)

	// 1. Transient error after TTL keeps last valid entries with Stale=true, Status=stale, ReadError set.
	advance(2 * time.Minute)
	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailTimeout,
			Err:  errors.New("probe timed out"),
		}
	})
	_, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, false)
	if !refreshing {
		t.Fatalf("expected refresh after TTL expiry")
	}
	waitForSignal(t, changedCh, 2*time.Second)

	stale := mgr.CachedEntries(protocol.HarnessCodex)
	if len(stale) != 1 || !stale[0].Stale || stale[0].Status != protocol.QuotaStatusStale || !strings.Contains(stale[0].ReadError, "probe timed out") {
		t.Fatalf("expected keepLast stale entry with ReadError, got %+v", stale)
	}
	if len(stale[0].Windows) != 1 || stale[0].Windows[0].RemainingPercent != 40 {
		t.Fatalf("expected prior reading preserved in stale entry, got %+v", stale[0].Windows)
	}

	// Inside 30s transient failure cooldown: force=false must NOT respawn!
	prevCalls := fetcher.fetchCalls.Load()
	advance(10 * time.Second)
	_, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, false)
	if refreshing || fetcher.fetchCalls.Load() != prevCalls {
		t.Fatalf("transient failure cooldown violated: refreshing=%v calls=%d want=%d", refreshing, fetcher.fetchCalls.Load(), prevCalls)
	}

	// 2. ApplyElapsedQuotaResets marks elapsed window reset_pending + NotReadSince instead of 100% left!
	advance(3 * time.Hour)
	elapsedEntries := mgr.CachedEntries(protocol.HarnessCodex)
	if len(elapsedEntries) != 1 || len(elapsedEntries[0].Windows) != 1 {
		t.Fatalf("unexpected elapsed entries: %+v", elapsedEntries)
	}
	w := elapsedEntries[0].Windows[0]
	if w.Status != protocol.QuotaWindowResetPending || w.HasPercent || w.NotReadSince == nil || !w.NotReadSince.Equal(resetSoon) {
		t.Fatalf("expected reset_pending window with NotReadSince=%v, got %+v", resetSoon, w)
	}

	// 3. auth_required error (AllowsStale() == false) immediately invalidates memory & disk cache.
	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailAuthRequired,
			Err:  errors.New("not signed in"),
		}
	})
	_, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if !refreshing {
		t.Fatalf("expected force refresh after manualFloor")
	}
	waitForSignal(t, changedCh, 2*time.Second)

	authEntries := mgr.CachedEntries(protocol.HarnessCodex)
	if len(authEntries) != 1 || authEntries[0].Status != protocol.QuotaStatusAuthRequired || len(authEntries[0].Windows) != 0 {
		t.Fatalf("expected invalidated auth_required entry, got %+v", authEntries)
	}
	if !strings.Contains(authEntries[0].Error, "not signed in") || authEntries[0].Note == "" {
		t.Fatalf("expected descriptive error and note on auth_required entry, got %+v", authEntries[0])
	}

	// 4. Re-populate a valid reading, then change fingerprint inside manualFloor -> immediate invalidation & refresh!
	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		ts := nowFn()
		future := ts.Add(3 * time.Hour)
		return adapter.QuotaFetchResult{
			Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(20, ts, &future)},
			ContextHash: "fp-a",
			FetchedAt:   ts,
		}, nil
	})
	// No prior valid reading -> force=true bypasses permanent cooldown & manualFloor.
	_, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if !refreshing {
		t.Fatalf("expected force refresh to recover from auth_required immediately")
	}
	waitForSignal(t, changedCh, 2*time.Second)

	// Switch account fingerprint 1 second later (well inside manualFloor=10s).
	advance(1 * time.Second)
	fetcher.setFingerprint("fp-b")
	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		ts := nowFn()
		future := ts.Add(5 * time.Hour)
		return adapter.QuotaFetchResult{
			Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(5, ts, &future)},
			ContextHash: "fp-b",
			FetchedAt:   ts,
		}, nil
	})
	entries, refreshing := mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if !refreshing || len(entries) != 1 || entries[0].Status != protocol.QuotaStatusLoading {
		t.Fatalf("expected fingerprint change to invalidate immediately and start loading, got refreshing=%v entries=%+v", refreshing, entries)
	}
	waitForSignal(t, changedCh, 2*time.Second)
	reloaded := mgr.CachedEntries(protocol.HarnessCodex)
	if len(reloaded) != 1 || reloaded[0].Windows[0].UsedPercent != 5 {
		t.Fatalf("expected new account reading after fingerprint change, got %+v", reloaded)
	}

	// 5. missing_executable and unsupported errors invalidate prior readings and map to unavailable / unsupported.
	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailMissingExecutable,
			Err:  errors.New("codex binary not in PATH"),
		}
	})
	advance(15 * time.Second)
	_, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if !refreshing {
		t.Fatalf("expected refresh for missing_executable check")
	}
	waitForSignal(t, changedCh, 2*time.Second)
	missingEntries := mgr.CachedEntries(protocol.HarnessCodex)
	if len(missingEntries) != 1 || missingEntries[0].Status != protocol.QuotaStatusUnavailable || len(missingEntries[0].Windows) != 0 {
		t.Fatalf("expected unavailable status after QuotaFailMissingExecutable, got %+v", missingEntries)
	}

	fetcher.setFetchFn(func(context.Context) (adapter.QuotaFetchResult, error) {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailUnsupported,
			Err:  errors.New("agy < 1.5.22 lacks usage --json"),
		}
	})
	_, refreshing = mgr.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher, true)
	if !refreshing {
		t.Fatalf("expected force refresh from unavailable state")
	}
	waitForSignal(t, changedCh, 2*time.Second)
	unsupEntries := mgr.CachedEntries(protocol.HarnessCodex)
	if len(unsupEntries) != 1 || unsupEntries[0].Status != protocol.QuotaStatusUnsupported || len(unsupEntries[0].Windows) != 0 {
		t.Fatalf("expected unsupported status after QuotaFailUnsupported, got %+v", unsupEntries)
	}
}

func TestUsageQuotaManagerDiskPersistenceAndLiveSnapshot(t *testing.T) {
	baseNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	homeDir := t.TempDir()

	// 1. Fetch and persist atomically to <homeDir>/usage-quotas.json.
	changed1 := make(chan protocol.HarnessKind, 4)
	mgr1 := daemon.NewUsageQuotaManager(homeDir, func(kind protocol.HarnessKind) {
		changed1 <- kind
	})
	mgr1.SetNowFunc(func() time.Time { return baseNow })

	resetsAt := baseNow.Add(4 * time.Hour)
	fetcher1 := &fakeQuotaFetcher{
		fingerprint: "fp-persist",
		freshTTL:    5 * time.Minute,
		manualFloor: 15 * time.Second,
		timeout:     5 * time.Second,
		fetchFn: func(context.Context) (adapter.QuotaFetchResult, error) {
			return adapter.QuotaFetchResult{
				Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(25, baseNow, &resetsAt)},
				ContextHash: "fp-persist",
				FetchedAt:   baseNow,
			}, nil
		},
	}

	_, refreshing := mgr1.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher1, false)
	if !refreshing {
		t.Fatalf("expected initial fetch")
	}
	waitForSignal(t, changed1, 2*time.Second)

	// Verify disk file exists, schema version 1, and raw email is masked (zero PII on disk).
	diskPath := filepath.Join(homeDir, "usage-quotas.json")
	rawBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("ReadFile(usage-quotas.json): %v", err)
	}
	if strings.Contains(string(rawBytes), "alice.smith@example.com") {
		t.Fatalf("raw email leaked into usage-quotas.json: %s", string(rawBytes))
	}
	var diskCheck struct {
		Version   int                     `json:"version"`
		Harnesses map[string]json.RawMessage `json:"harnesses"`
	}
	if err := json.Unmarshal(rawBytes, &diskCheck); err != nil {
		t.Fatalf("unmarshal usage-quotas.json: %v", err)
	}
	if diskCheck.Version != 1 || len(diskCheck.Harnesses) != 1 {
		t.Fatalf("unexpected disk schema: %+v", diskCheck)
	}

	// 2. RecordLiveSnapshot merges live window push while preserving AccountLabel/Plan and notifies subscribers.
	liveAt := baseNow.Add(30 * time.Second)
	mgr1.RecordLiveSnapshot(protocol.HarnessCodex, []protocol.UsageQuotaEntry{
		{
			ID:      "codex",
			Harness: protocol.HarnessCodex,
			Status:  protocol.QuotaStatusReady,
			Source:  protocol.QuotaSourceCodexLive,
			Windows: []protocol.UsageQuotaWindow{
				{
					ID:               "5h",
					Label:            "5h",
					UsedPercent:      42,
					RemainingPercent: 58,
					HasPercent:       true,
					ResetsAt:         &resetsAt,
				},
			},
		},
	}, liveAt)
	if kind := waitForSignal(t, changed1, 2*time.Second); kind != protocol.HarnessCodex {
		t.Fatalf("expected onChanged for live snapshot, got %q", kind)
	}
	liveCached := mgr1.CachedEntries(protocol.HarnessCodex)
	if len(liveCached) != 1 || liveCached[0].Windows[0].UsedPercent != 42 || liveCached[0].AccountLabel != "a***@example.com" || liveCached[0].Plan != "Plus" {
		t.Fatalf("expected live snapshot merged with preserved account metadata, got %+v", liveCached)
	}
	mgr1.Close()

	// 3. Restart manager with same homeDir and matching fingerprint -> hydrates fresh reading with ZERO FetchQuotas calls!
	mgr2 := daemon.NewUsageQuotaManager(homeDir, nil)
	defer mgr2.Close()
	mgr2.SetNowFunc(func() time.Time { return baseNow.Add(1 * time.Minute) })

	fetcher2 := &fakeQuotaFetcher{
		fingerprint: "fp-persist",
		freshTTL:    5 * time.Minute,
		manualFloor: 15 * time.Second,
		timeout:     5 * time.Second,
	}
	hydrated, refreshing2 := mgr2.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher2, false)
	if refreshing2 || fetcher2.fetchCalls.Load() != 0 {
		t.Fatalf("expected hydrated disk cache hit with 0 fetches, refreshing=%v calls=%d", refreshing2, fetcher2.fetchCalls.Load())
	}
	if len(hydrated) != 1 || hydrated[0].Windows[0].UsedPercent != 42 || hydrated[0].Source != protocol.QuotaSourceCodexLive {
		t.Fatalf("unexpected hydrated entry after restart: %+v", hydrated)
	}

	// 4. Restart manager with mismatched fingerprint -> invalidates disk cache and spawns fresh fetch!
	changed3 := make(chan protocol.HarnessKind, 4)
	mgr3 := daemon.NewUsageQuotaManager(homeDir, func(kind protocol.HarnessKind) {
		changed3 <- kind
	})
	defer mgr3.Close()
	mgr3.SetNowFunc(func() time.Time { return baseNow.Add(1 * time.Minute) })

	fetcher3 := &fakeQuotaFetcher{
		fingerprint: "fp-different-account",
		freshTTL:    5 * time.Minute,
		manualFloor: 15 * time.Second,
		timeout:     5 * time.Second,
		fetchFn: func(context.Context) (adapter.QuotaFetchResult, error) {
			return adapter.QuotaFetchResult{
				Entries:     []protocol.UsageQuotaEntry{sampleCodexEntry(10, baseNow.Add(time.Minute), &resetsAt)},
				ContextHash: "fp-different-account",
				FetchedAt:   baseNow.Add(time.Minute),
			}, nil
		},
	}
	entries3, refreshing3 := mgr3.SnapshotAndTriggerAsync(context.Background(), protocol.HarnessCodex, "Codex", fetcher3, false)
	if !refreshing3 || len(entries3) != 1 || entries3[0].Status != protocol.QuotaStatusLoading {
		t.Fatalf("expected mismatched disk cache invalidated on restart, got refreshing=%v entries=%+v", refreshing3, entries3)
	}
	waitForSignal(t, changed3, 2*time.Second)
	if fetcher3.fetchCalls.Load() != 1 {
		t.Fatalf("expected 1 fetch after fingerprint mismatch, got %d", fetcher3.fetchCalls.Load())
	}
}
