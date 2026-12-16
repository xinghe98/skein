package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultQuotaFreshTTL           = 3 * time.Minute
	defaultQuotaManualFloor        = 15 * time.Second
	defaultQuotaTimeout            = 15 * time.Second
	defaultQuotaTransientCooldown  = 30 * time.Second
	defaultQuotaPermanentCooldown  = 60 * time.Second
	defaultQuotaFingerprintTimeout = 2 * time.Second

	quotaDiskSchemaVersion = 1
	quotaDiskFileName      = "usage-quotas.json"
)

type diskQuotaFile struct {
	Version   int                                     `json:"version"`
	Harnesses map[protocol.HarnessKind]diskQuotaEntry `json:"harnesses"`
}

type diskQuotaEntry struct {
	ContextHash string                     `json:"context_hash,omitempty"`
	FetchedAt   time.Time                  `json:"fetched_at"`
	Entries     []protocol.UsageQuotaEntry `json:"entries"`
}

type quotaCacheEntry struct {
	entries           []protocol.UsageQuotaEntry
	displayName       string
	contextHash       string
	status            string
	lastErr           string
	lastNote          string
	fetchedAt         time.Time
	lastAttempt       time.Time
	hasValidReading   bool
	lastFailed        bool
	lastFailPermanent bool
	diskChecked       bool
	diskCheckedHash   string
	inFlight          chan struct{}
	notifyOnDone      bool
}

// UsageQuotaManager caches harness-delegated subscription quota snapshots with
// per-harness singleflight subprocess deduplication, per-harness fresh TTL and
// anti-ban manual refresh floors, keepLast stale retention on transient errors,
// immediate invalidation on auth/binary/fingerprint changes, elapsed reset window
// neutralization, live session push ingestion, and atomic 0600 disk persistence.
//
// Anti-ban invariant: UsageQuotaManager NEVER starts background polling timers.
// Quota probes are spawned exclusively on explicit client `usage.quotas` requests
// outside TTL/floor/cooldown windows, or updated passively via RecordLiveSnapshot.
type UsageQuotaManager struct {
	mu                sync.Mutex
	diskMu            sync.Mutex
	homeDir           string
	entries           map[protocol.HarnessKind]*quotaCacheEntry
	onChanged         func(protocol.HarnessKind)
	nowFn             func() time.Time
	transientCooldown time.Duration
	permanentCooldown time.Duration

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
}

// NewUsageQuotaManager constructs a UsageQuotaManager rooted at homeDir
// (empty homeDir operates in memory-only mode).
func NewUsageQuotaManager(homeDir string, onChanged func(protocol.HarnessKind)) *UsageQuotaManager {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	return &UsageQuotaManager{
		homeDir:           strings.TrimSpace(homeDir),
		entries:           make(map[protocol.HarnessKind]*quotaCacheEntry),
		onChanged:         onChanged,
		nowFn:             func() time.Time { return time.Now().UTC() },
		transientCooldown: defaultQuotaTransientCooldown,
		permanentCooldown: defaultQuotaPermanentCooldown,
		bgCtx:             bgCtx,
		bgCancel:          bgCancel,
	}
}

// SetHomeDir updates the base directory used for `<homeDir>/usage-quotas.json`.
func (m *UsageQuotaManager) SetHomeDir(homeDir string) {
	m.mu.Lock()
	m.homeDir = strings.TrimSpace(homeDir)
	m.mu.Unlock()
}

// SetOnChanged installs or replaces the callback invoked when a harness's quota snapshot updates.
func (m *UsageQuotaManager) SetOnChanged(fn func(protocol.HarnessKind)) {
	m.mu.Lock()
	m.onChanged = fn
	m.mu.Unlock()
}

// SetNowFunc overrides the clock used for TTL, floor, cooldown, and elapsed-reset calculations.
func (m *UsageQuotaManager) SetNowFunc(fn func() time.Time) {
	m.mu.Lock()
	if fn == nil {
		m.nowFn = func() time.Time { return time.Now().UTC() }
	} else {
		m.nowFn = fn
	}
	m.mu.Unlock()
}

// Close cancels all in-flight quota probes and waits for background goroutines to exit cleanly.
func (m *UsageQuotaManager) Close() {
	m.bgCancel()
	m.bgWG.Wait()
}

func (m *UsageQuotaManager) now() time.Time {
	m.mu.Lock()
	fn := m.nowFn
	m.mu.Unlock()
	if fn == nil {
		return time.Now().UTC()
	}
	return fn().UTC()
}

func (m *UsageQuotaManager) notifyChanged(kind protocol.HarnessKind) {
	m.mu.Lock()
	fn := m.onChanged
	m.mu.Unlock()
	if fn != nil {
		fn(kind)
	}
}

// CachedEntries returns the current in-memory quota entries for kind without triggering
// disk I/O or subprocess probes, dynamically applying ApplyElapsedQuotaResets against now.
func (m *UsageQuotaManager) CachedEntries(kind protocol.HarnessKind) []protocol.UsageQuotaEntry {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[kind]
	if !ok {
		return nil
	}
	return m.buildReturnEntriesLocked(entry, kind, entry.displayName, entry.inFlight != nil, now)
}

// SnapshotAndTriggerAsync returns the best immediately available quota entries for kind
// (lazily hydrating a matching disk cache on first read and applying ApplyElapsedQuotaResets)
// and, when missing or stale outside anti-ban TTL/manual-floor/cooldown bounds, launches a
// singleflight background probe that notifies onChanged when finished.
func (m *UsageQuotaManager) SnapshotAndTriggerAsync(
	ctx context.Context,
	kind protocol.HarnessKind,
	displayName string,
	fetcher adapter.QuotaFetcher,
	force bool,
) (entries []protocol.UsageQuotaEntry, refreshing bool) {
	if fetcher == nil {
		return []protocol.UsageQuotaEntry{
			makeSyntheticQuotaEntry(
				kind,
				displayName,
				protocol.QuotaStatusUnsupported,
				false,
				"",
				"Harness CLI does not expose a subscription quota endpoint",
			),
		}, false
	}

	fp, fpErr := m.computeFingerprint(ctx, fetcher)
	now := m.now()

	if fpErr != nil {
		if errors.Is(fpErr, context.Canceled) && ctx != nil && ctx.Err() != nil {
			cached := m.CachedEntries(kind)
			return cached, false
		}
		m.applyFailure(kind, displayName, "", fpErr, now, nil)
		return m.CachedEntries(kind), false
	}

	freshTTL := effectiveQuotaFreshTTL(fetcher)
	manualFloor := effectiveQuotaManualFloor(fetcher)

	// Detect context fingerprint changes and lazily hydrate matching disk cache on cold start.
	fingerprintChanged := m.ensureFingerprintAndDiskCache(kind, displayName, fp, freshTTL, now)

	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		entry.displayName = trimmed
	}

	// Singleflight dedup: if a probe is already running, return current state (or loading placeholder).
	if entry.inFlight != nil {
		entry.notifyOnDone = true
		out := m.buildReturnEntriesLocked(entry, kind, displayName, true, now)
		m.mu.Unlock()
		return out, true
	}

	// Fresh cache hit when not forcing a refresh.
	if !force && len(entry.entries) > 0 && !entry.lastFailed && !entry.fetchedAt.IsZero() {
		age := now.Sub(entry.fetchedAt)
		if age >= 0 && age < freshTTL {
			out := m.buildReturnEntriesLocked(entry, kind, displayName, false, now)
			m.mu.Unlock()
			return out, false
		}
	}

	// Anti-ban manual refresh floor: even force_refresh=true respects manualFloor
	// when the context fingerprint is unchanged and we already have a valid reading.
	if force && !fingerprintChanged && entry.hasValidReading && len(entry.entries) > 0 && manualFloor > 0 {
		if !entry.lastAttempt.IsZero() {
			sinceAttempt := now.Sub(entry.lastAttempt)
			if sinceAttempt >= 0 && sinceAttempt < manualFloor {
				out := m.buildReturnEntriesLocked(entry, kind, displayName, false, now)
				m.mu.Unlock()
				return out, false
			}
		}
	}

	// Failure cooldown guard when not forcing a refresh.
	if !force && m.inCooldownLocked(entry, now) {
		out := m.buildReturnEntriesLocked(entry, kind, displayName, false, now)
		m.mu.Unlock()
		return out, false
	}

	// Shutdown guard.
	if m.bgCtx.Err() != nil {
		out := m.buildReturnEntriesLocked(entry, kind, displayName, false, now)
		m.mu.Unlock()
		return out, false
	}

	// Mark expired cached reading as stale while refreshing in the background.
	if entry.hasValidReading && len(entry.entries) > 0 && !entry.fetchedAt.IsZero() && now.Sub(entry.fetchedAt) >= freshTTL {
		entry.status = protocol.QuotaStatusStale
	} else if !entry.hasValidReading && len(entry.entries) == 0 {
		entry.status = protocol.QuotaStatusLoading
	}

	ch := make(chan struct{})
	entry.inFlight = ch
	entry.notifyOnDone = true
	out := m.buildReturnEntriesLocked(entry, kind, displayName, true, now)
	m.bgWG.Add(1)
	m.mu.Unlock()

	go m.runFetch(kind, displayName, fetcher, fp, ch)
	return out, true
}

// RecordLiveSnapshot merges live quota entries pushed by an active session
// (e.g. Codex `account/rateLimits/updated`) into the cache, persists atomically
// to disk, and fires onChanged so connected clients update in real time with zero polling.
func (m *UsageQuotaManager) RecordLiveSnapshot(
	kind protocol.HarnessKind,
	entries []protocol.UsageQuotaEntry,
	fetchedAt time.Time,
) {
	m.RecordLiveSnapshotWithHash(kind, "", entries, fetchedAt)
}

// RecordLiveSnapshotWithHash behaves like RecordLiveSnapshot while recording an
// explicit context fingerprint hash alongside the live reading.
func (m *UsageQuotaManager) RecordLiveSnapshotWithHash(
	kind protocol.HarnessKind,
	contextHash string,
	entries []protocol.UsageQuotaEntry,
	fetchedAt time.Time,
) {
	if kind == "" || len(entries) == 0 {
		return
	}
	if fetchedAt.IsZero() {
		fetchedAt = m.now()
	} else {
		fetchedAt = fetchedAt.UTC()
	}
	trimmedHash := strings.TrimSpace(contextHash)

	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if trimmedHash != "" {
		entry.contextHash = trimmedHash
	}
	effectiveHash := entry.contextHash
	sanitized := sanitizeQuotaEntries(entries, kind, entry.displayName, fetchedAt)
	merged := mergeLiveQuotaEntries(entry.entries, sanitized)

	entry.entries = merged
	entry.status = protocol.QuotaStatusReady
	entry.hasValidReading = hasUsableQuotaEntries(merged)
	entry.lastErr = ""
	entry.lastNote = ""
	entry.lastFailed = false
	entry.lastFailPermanent = false
	entry.fetchedAt = fetchedAt
	if effectiveHash != "" {
		entry.diskChecked = true
		entry.diskCheckedHash = effectiveHash
	}
	homeDir := m.homeDir
	diskCopy := protocol.CloneUsageQuotaEntries(merged)
	persistable := entry.hasValidReading
	m.mu.Unlock()

	if homeDir != "" && persistable {
		_ = m.saveDiskEntry(homeDir, kind, diskQuotaEntry{
			ContextHash: effectiveHash,
			FetchedAt:   fetchedAt,
			Entries:     diskCopy,
		})
	}

	m.notifyChanged(kind)
}

func (m *UsageQuotaManager) computeFingerprint(ctx context.Context, fetcher adapter.QuotaFetcher) (string, error) {
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = m.bgCtx
	}
	fpCtx, cancel := context.WithTimeout(baseCtx, defaultQuotaFingerprintTimeout)
	defer cancel()
	fp, err := fetcher.QuotaContextFingerprint(fpCtx)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(fp), nil
}

func (m *UsageQuotaManager) ensureFingerprintAndDiskCache(
	kind protocol.HarnessKind,
	displayName string,
	fp string,
	freshTTL time.Duration,
	now time.Time,
) bool {
	fingerprintChanged := false
	needDiskDelete := false

	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		entry.displayName = trimmed
	}

	// Context fingerprint changed (account switch, logout/login, binary upgrade):
	// immediately invalidate in-memory and on-disk readings.
	if fp != "" && entry.contextHash != "" && entry.contextHash != fp && entry.inFlight == nil {
		entry.entries = nil
		entry.hasValidReading = false
		entry.status = ""
		entry.lastErr = ""
		entry.lastNote = ""
		entry.fetchedAt = time.Time{}
		entry.lastAttempt = time.Time{}
		entry.lastFailed = false
		entry.lastFailPermanent = false
		entry.diskChecked = false
		entry.diskCheckedHash = ""
		entry.contextHash = fp
		fingerprintChanged = true
		needDiskDelete = m.homeDir != ""
	} else if fp != "" && entry.contextHash == "" {
		entry.contextHash = fp
	}

	homeDir := m.homeDir
	needDiskLoad := homeDir != "" &&
		!needDiskDelete &&
		!entry.hasValidReading &&
		len(entry.entries) == 0 &&
		entry.inFlight == nil &&
		!entry.lastFailPermanent &&
		(!entry.diskChecked || (fp != "" && entry.diskCheckedHash != fp))
	m.mu.Unlock()

	if needDiskDelete {
		_ = m.deleteDiskEntry(homeDir, kind)
		return fingerprintChanged
	}
	if !needDiskLoad {
		return fingerprintChanged
	}

	diskEntry, ok := m.readDiskEntry(homeDir, kind)

	staleDiskMismatch := false
	m.mu.Lock()
	entry = m.getOrCreateEntryLocked(kind)
	if entry.inFlight != nil || entry.hasValidReading || len(entry.entries) > 0 || entry.lastFailPermanent {
		m.mu.Unlock()
		return fingerprintChanged
	}
	if fp != "" && entry.contextHash != fp {
		m.mu.Unlock()
		return fingerprintChanged
	}
	entry.diskChecked = true
	entry.diskCheckedHash = fp

	if ok && len(diskEntry.Entries) > 0 {
		if fp != "" && diskEntry.ContextHash != "" && diskEntry.ContextHash != fp {
			staleDiskMismatch = true
			fingerprintChanged = true
		} else {
			fetchedAt := diskEntry.FetchedAt.UTC()
			sanitized := sanitizeQuotaEntries(diskEntry.Entries, kind, entry.displayName, fetchedAt)
			if len(sanitized) > 0 {
				entry.entries = sanitized
				entry.fetchedAt = fetchedAt
				entry.lastAttempt = fetchedAt
				entry.hasValidReading = hasUsableQuotaEntries(sanitized)
				entry.lastErr = ""
				entry.lastNote = ""
				entry.lastFailed = false
				entry.lastFailPermanent = false
				if !fetchedAt.IsZero() && now.Sub(fetchedAt) >= 0 && now.Sub(fetchedAt) < freshTTL {
					entry.status = protocol.QuotaStatusReady
				} else {
					entry.status = protocol.QuotaStatusStale
				}
			}
		}
	}
	m.mu.Unlock()

	if staleDiskMismatch {
		_ = m.deleteDiskEntry(homeDir, kind)
	}
	return fingerprintChanged
}

func (m *UsageQuotaManager) runFetch(
	kind protocol.HarnessKind,
	displayName string,
	fetcher adapter.QuotaFetcher,
	initialFP string,
	doneCh chan struct{},
) {
	defer m.bgWG.Done()

	timeout := fetcher.QuotaTimeout()
	if timeout <= 0 {
		timeout = defaultQuotaTimeout
	}

	fpBefore := strings.TrimSpace(initialFP)
	var (
		res        adapter.QuotaFetchResult
		fetchErr   error
		finalFP    string
		raceFailed bool
	)

	for attempt := 0; attempt < 2; attempt++ {
		if m.bgCtx.Err() != nil {
			m.clearInFlight(kind, doneCh)
			return
		}

		fetchCtx, cancel := context.WithTimeout(m.bgCtx, timeout)
		if attempt > 0 || fpBefore == "" {
			if fp, fpErr := fetcher.QuotaContextFingerprint(fetchCtx); fpErr == nil {
				fpBefore = strings.TrimSpace(fp)
			} else if attempt > 0 {
				cancel()
				fetchErr = fpErr
				break
			}
		}

		res, fetchErr = fetcher.FetchQuotas(fetchCtx)
		if fetchErr != nil {
			cancel()
			break
		}

		// Context/credential race guard: re-verify fingerprint before committing.
		fpCheckCtx, fpCancel := context.WithTimeout(m.bgCtx, defaultQuotaFingerprintTimeout)
		fpAfter, fpAfterErr := fetcher.QuotaContextFingerprint(fpCheckCtx)
		fpCancel()
		cancel()

		if fpAfterErr != nil {
			fetchErr = fpAfterErr
			break
		}
		fpAfter = strings.TrimSpace(fpAfter)
		if fpBefore != "" && fpAfter != "" && fpAfter != fpBefore {
			fpBefore = fpAfter
			if attempt == 0 {
				continue
			}
			raceFailed = true
			break
		}

		finalFP = fpAfter
		if finalFP == "" {
			finalFP = strings.TrimSpace(res.ContextHash)
		}
		if finalFP == "" {
			finalFP = fpBefore
		}
		break
	}

	if m.bgCtx.Err() != nil {
		m.clearInFlight(kind, doneCh)
		return
	}

	now := m.now()
	var shouldNotify bool
	if raceFailed {
		shouldNotify = m.applyFailure(kind, displayName, fpBefore, &adapter.QuotaError{
			Code: adapter.QuotaFailTransient,
			Err:  errors.New("harness context changed during quota fetch"),
		}, now, doneCh)
	} else if fetchErr != nil {
		shouldNotify = m.applyFailure(kind, displayName, fpBefore, fetchErr, now, doneCh)
	} else {
		fetchedAt := res.FetchedAt.UTC()
		if fetchedAt.IsZero() {
			fetchedAt = now
		}
		shouldNotify = m.commitSuccess(kind, displayName, finalFP, res.Entries, fetchedAt, now, doneCh)
	}

	if shouldNotify {
		m.notifyChanged(kind)
	}
}

func (m *UsageQuotaManager) commitSuccess(
	kind protocol.HarnessKind,
	displayName string,
	contextHash string,
	entries []protocol.UsageQuotaEntry,
	fetchedAt time.Time,
	now time.Time,
	doneCh chan struct{},
) bool {
	sanitized := sanitizeQuotaEntries(entries, kind, displayName, fetchedAt)
	if len(sanitized) == 0 {
		sanitized = []protocol.UsageQuotaEntry{
			makeSyntheticQuotaEntry(kind, displayName, protocol.QuotaStatusUnavailable, false, "", ""),
		}
	}
	usable := hasUsableQuotaEntries(sanitized)

	m.mu.Lock()
	homeDir := m.homeDir
	m.mu.Unlock()

	if homeDir != "" && usable {
		_ = m.saveDiskEntry(homeDir, kind, diskQuotaEntry{
			ContextHash: contextHash,
			FetchedAt:   fetchedAt,
			Entries:     protocol.CloneUsageQuotaEntries(sanitized),
		})
	} else if homeDir != "" && !usable {
		_ = m.deleteDiskEntry(homeDir, kind)
	}

	var shouldNotify bool
	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		entry.displayName = trimmed
	}
	entry.entries = sanitized
	if contextHash != "" {
		entry.contextHash = contextHash
		entry.diskChecked = true
		entry.diskCheckedHash = contextHash
	}
	if usable {
		entry.status = protocol.QuotaStatusReady
	} else {
		entry.status = sanitized[0].Status
	}
	entry.hasValidReading = usable
	entry.lastErr = ""
	entry.lastNote = ""
	entry.lastFailed = false
	entry.lastFailPermanent = false
	entry.fetchedAt = fetchedAt
	entry.lastAttempt = now
	if doneCh != nil && entry.inFlight == doneCh {
		entry.inFlight = nil
		shouldNotify = entry.notifyOnDone
		entry.notifyOnDone = false
	}
	m.mu.Unlock()

	if doneCh != nil {
		close(doneCh)
	}
	return shouldNotify
}

func (m *UsageQuotaManager) applyFailure(
	kind protocol.HarnessKind,
	displayName string,
	contextHash string,
	err error,
	now time.Time,
	doneCh chan struct{},
) bool {
	allowsStale := true
	permanent := false
	statusOnEmpty := protocol.QuotaStatusError
	note := ""

	var qErr *adapter.QuotaError
	if errors.As(err, &qErr) && qErr != nil {
		allowsStale = qErr.AllowsStale()
		switch qErr.Code {
		case adapter.QuotaFailAuthRequired:
			statusOnEmpty = protocol.QuotaStatusAuthRequired
			note = "Sign in via the harness CLI to view subscription quota"
			permanent = true
		case adapter.QuotaFailMissingExecutable:
			statusOnEmpty = protocol.QuotaStatusUnavailable
			note = "Harness CLI executable not found on host"
			permanent = true
		case adapter.QuotaFailUnsupported:
			statusOnEmpty = protocol.QuotaStatusUnsupported
			note = "Harness CLI does not expose a subscription quota endpoint"
			permanent = true
		}
	}

	m.mu.Lock()
	homeDir := m.homeDir
	m.mu.Unlock()

	if !allowsStale && homeDir != "" {
		_ = m.deleteDiskEntry(homeDir, kind)
	}

	var shouldNotify bool
	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if trimmed := strings.TrimSpace(displayName); trimmed != "" {
		entry.displayName = trimmed
	}
	if contextHash != "" {
		entry.contextHash = contextHash
		entry.diskChecked = true
		entry.diskCheckedHash = contextHash
	}
	entry.lastErr = err.Error()
	entry.lastNote = note
	entry.lastAttempt = now
	entry.lastFailed = true
	entry.lastFailPermanent = permanent

	if !allowsStale {
		// Auth required, missing binary, or unsupported: immediately invalidate stale readings.
		entry.entries = nil
		entry.hasValidReading = false
		entry.fetchedAt = time.Time{}
		entry.status = statusOnEmpty
	} else if entry.hasValidReading && len(entry.entries) > 0 {
		// Transient/timeout/failed error: keepLast stale retention.
		entry.status = protocol.QuotaStatusStale
	} else {
		entry.status = statusOnEmpty
	}

	if doneCh != nil && entry.inFlight == doneCh {
		entry.inFlight = nil
		shouldNotify = entry.notifyOnDone
		entry.notifyOnDone = false
	}
	m.mu.Unlock()

	if doneCh != nil {
		close(doneCh)
	}
	return shouldNotify
}

func (m *UsageQuotaManager) clearInFlight(kind protocol.HarnessKind, doneCh chan struct{}) {
	m.mu.Lock()
	if entry, ok := m.entries[kind]; ok && entry.inFlight == doneCh {
		entry.inFlight = nil
		entry.notifyOnDone = false
	}
	m.mu.Unlock()
	if doneCh != nil {
		close(doneCh)
	}
}

func (m *UsageQuotaManager) getOrCreateEntryLocked(kind protocol.HarnessKind) *quotaCacheEntry {
	entry, ok := m.entries[kind]
	if !ok {
		entry = &quotaCacheEntry{}
		m.entries[kind] = entry
	}
	return entry
}

func (m *UsageQuotaManager) inCooldownLocked(entry *quotaCacheEntry, now time.Time) bool {
	if !entry.lastFailed || entry.lastAttempt.IsZero() {
		return false
	}
	cooldown := m.transientCooldown
	if entry.lastFailPermanent {
		cooldown = m.permanentCooldown
	}
	elapsed := now.Sub(entry.lastAttempt)
	return elapsed >= 0 && elapsed < cooldown
}

func (m *UsageQuotaManager) buildReturnEntriesLocked(
	entry *quotaCacheEntry,
	kind protocol.HarnessKind,
	displayName string,
	refreshing bool,
	now time.Time,
) []protocol.UsageQuotaEntry {
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = entry.displayName
	}

	if len(entry.entries) > 0 {
		out := protocol.CloneUsageQuotaEntries(entry.entries)
		for i := range out {
			e := &out[i]
			e.Refreshing = refreshing
			e.AccountLabel = protocol.MaskAccountLabel(e.AccountLabel)
			e.Windows = protocol.ApplyElapsedQuotaResets(e.Windows, e.FetchedAt, now)
			if entry.status == protocol.QuotaStatusStale {
				if e.Status == "" || e.Status == protocol.QuotaStatusReady || e.Status == protocol.QuotaStatusStale {
					e.Status = protocol.QuotaStatusStale
				}
				e.Stale = true
				if entry.lastErr != "" {
					e.ReadError = entry.lastErr
				}
			} else if entry.status == protocol.QuotaStatusReady {
				e.Stale = false
				e.ReadError = ""
			}
		}
		return out
	}

	if refreshing {
		return []protocol.UsageQuotaEntry{
			makeSyntheticQuotaEntry(kind, name, protocol.QuotaStatusLoading, true, "", ""),
		}
	}
	if entry.status != "" {
		return []protocol.UsageQuotaEntry{
			makeSyntheticQuotaEntry(kind, name, entry.status, false, entry.lastErr, entry.lastNote),
		}
	}
	return nil
}

func (m *UsageQuotaManager) readDiskEntry(homeDir string, kind protocol.HarnessKind) (diskQuotaEntry, bool) {
	if strings.TrimSpace(homeDir) == "" {
		return diskQuotaEntry{}, false
	}
	m.diskMu.Lock()
	defer m.diskMu.Unlock()

	disk, ok := readDiskQuotaFileLocked(homeDir)
	if !ok {
		return diskQuotaEntry{}, false
	}
	entry, exists := disk.Harnesses[kind]
	if !exists || len(entry.Entries) == 0 {
		return diskQuotaEntry{}, false
	}
	return entry, true
}

func (m *UsageQuotaManager) saveDiskEntry(homeDir string, kind protocol.HarnessKind, item diskQuotaEntry) error {
	if strings.TrimSpace(homeDir) == "" || kind == "" {
		return nil
	}
	m.diskMu.Lock()
	defer m.diskMu.Unlock()

	disk, ok := readDiskQuotaFileLocked(homeDir)
	if !ok || disk.Harnesses == nil {
		disk = diskQuotaFile{
			Version:   quotaDiskSchemaVersion,
			Harnesses: make(map[protocol.HarnessKind]diskQuotaEntry),
		}
	}
	item.Entries = protocol.CloneUsageQuotaEntries(item.Entries)
	for i := range item.Entries {
		item.Entries[i].AccountLabel = protocol.MaskAccountLabel(item.Entries[i].AccountLabel)
		item.Entries[i].Refreshing = false
	}
	disk.Harnesses[kind] = item
	return writeDiskQuotaFileLocked(homeDir, disk)
}

func (m *UsageQuotaManager) deleteDiskEntry(homeDir string, kind protocol.HarnessKind) error {
	if strings.TrimSpace(homeDir) == "" || kind == "" {
		return nil
	}
	m.diskMu.Lock()
	defer m.diskMu.Unlock()

	disk, ok := readDiskQuotaFileLocked(homeDir)
	if !ok || disk.Harnesses == nil {
		return nil
	}
	if _, exists := disk.Harnesses[kind]; !exists {
		return nil
	}
	delete(disk.Harnesses, kind)
	return writeDiskQuotaFileLocked(homeDir, disk)
}

func readDiskQuotaFileLocked(homeDir string) (diskQuotaFile, bool) {
	path := filepath.Join(homeDir, quotaDiskFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		return diskQuotaFile{}, false
	}
	var disk diskQuotaFile
	if err := json.Unmarshal(raw, &disk); err != nil {
		return diskQuotaFile{}, false
	}
	if disk.Version != quotaDiskSchemaVersion || disk.Harnesses == nil {
		return diskQuotaFile{}, false
	}
	return disk, true
}

func writeDiskQuotaFileLocked(homeDir string, disk diskQuotaFile) error {
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return err
	}
	disk.Version = quotaDiskSchemaVersion
	if disk.Harnesses == nil {
		disk.Harnesses = make(map[protocol.HarnessKind]diskQuotaEntry)
	}
	payload, err := json.Marshal(disk)
	if err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(homeDir, ".usage-quotas-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	_ = tmpFile.Chmod(0o600)
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	targetPath := filepath.Join(homeDir, quotaDiskFileName)
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanupTmp = false
	_ = os.Chmod(targetPath, 0o600)
	return nil
}

func effectiveQuotaFreshTTL(fetcher adapter.QuotaFetcher) time.Duration {
	if fetcher != nil {
		if d := fetcher.QuotaFreshTTL(); d > 0 {
			return d
		}
	}
	return defaultQuotaFreshTTL
}

func effectiveQuotaManualFloor(fetcher adapter.QuotaFetcher) time.Duration {
	if fetcher != nil {
		if d := fetcher.QuotaManualFloor(); d > 0 {
			return d
		}
	}
	return defaultQuotaManualFloor
}

func defaultHarnessDisplayName(kind protocol.HarnessKind) string {
	switch kind {
	case protocol.HarnessCodex:
		return "Codex"
	case protocol.HarnessAntigravity:
		return "Antigravity"
	case protocol.HarnessOMP:
		return "OMP"
	case protocol.HarnessDroid:
		return "Factory Droid"
	case protocol.HarnessOpenCode:
		return "OpenCode"
	default:
		return string(kind)
	}
}

func makeSyntheticQuotaEntry(
	kind protocol.HarnessKind,
	displayName string,
	status string,
	refreshing bool,
	errMsg string,
	note string,
) protocol.UsageQuotaEntry {
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = defaultHarnessDisplayName(kind)
	}
	return protocol.UsageQuotaEntry{
		ID:          string(kind),
		Harness:     kind,
		DisplayName: name,
		Brand:       protocol.ResolveHarnessBrand(kind),
		Status:      status,
		Refreshing:  refreshing,
		Source:      protocol.QuotaSourceNone,
		Windows:     []protocol.UsageQuotaWindow{},
		Error:       errMsg,
		Note:        note,
	}
}

func sanitizeQuotaEntries(
	entries []protocol.UsageQuotaEntry,
	kind protocol.HarnessKind,
	displayName string,
	fetchedAt time.Time,
) []protocol.UsageQuotaEntry {
	if len(entries) == 0 {
		return nil
	}
	out := protocol.CloneUsageQuotaEntries(entries)
	fallbackName := strings.TrimSpace(displayName)
	if fallbackName == "" {
		fallbackName = defaultHarnessDisplayName(kind)
	}
	for i := range out {
		e := &out[i]
		if e.Harness == "" {
			e.Harness = kind
		}
		if strings.TrimSpace(e.DisplayName) == "" {
			e.DisplayName = fallbackName
		}
		if e.Brand == "" {
			e.Brand = protocol.ResolveHarnessBrand(e.Harness)
		}
		if strings.TrimSpace(e.ID) == "" {
			if len(out) == 1 {
				e.ID = string(e.Harness)
			} else {
				e.ID = fmt.Sprintf("%s:%d", e.Harness, i)
			}
		}
		e.AccountLabel = protocol.MaskAccountLabel(e.AccountLabel)
		e.Plan = strings.TrimSpace(e.Plan)
		if strings.TrimSpace(e.Status) == "" {
			e.Status = protocol.QuotaStatusReady
		}
		e.Refreshing = false
		e.Stale = false
		e.ReadError = ""
		if e.Windows == nil {
			e.Windows = []protocol.UsageQuotaWindow{}
		}
		if (e.FetchedAt == nil || e.FetchedAt.IsZero()) && !fetchedAt.IsZero() {
			ts := fetchedAt.UTC()
			e.FetchedAt = &ts
		}
	}
	return out
}

func hasUsableQuotaEntries(entries []protocol.UsageQuotaEntry) bool {
	for _, e := range entries {
		switch e.Status {
		case protocol.QuotaStatusReady, protocol.QuotaStatusStale:
			return true
		}
	}
	return false
}

func mergeLiveQuotaEntries(existing, incoming []protocol.UsageQuotaEntry) []protocol.UsageQuotaEntry {
	if len(existing) == 0 {
		return protocol.CloneUsageQuotaEntries(incoming)
	}
	if len(incoming) == 0 {
		return protocol.CloneUsageQuotaEntries(existing)
	}

	// Single-account harness fast path (e.g. Codex `account/rateLimits/updated`
	// pushing updated windows while preserving AccountLabel/Plan from earlier read).
	if len(existing) == 1 && len(incoming) == 1 && existing[0].Harness == incoming[0].Harness &&
		(incoming[0].Provider == "" || existing[0].Provider == "" || incoming[0].Provider == existing[0].Provider) {
		merged := overlayLiveQuotaEntry(existing[0], incoming[0])
		return []protocol.UsageQuotaEntry{merged}
	}

	out := protocol.CloneUsageQuotaEntries(existing)
	indexByID := make(map[string]int, len(out))
	for i, e := range out {
		indexByID[e.ID] = i
	}
	for _, inc := range incoming {
		if idx, exists := indexByID[inc.ID]; exists {
			out[idx] = overlayLiveQuotaEntry(out[idx], inc)
		} else {
			indexByID[inc.ID] = len(out)
			out = append(out, protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{inc})[0])
		}
	}
	return out
}

func overlayLiveQuotaEntry(base, incoming protocol.UsageQuotaEntry) protocol.UsageQuotaEntry {
	cp := protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{incoming})[0]
	if cp.ID == "" {
		cp.ID = base.ID
	}
	if cp.HostID == "" {
		cp.HostID = base.HostID
	}
	if cp.HostName == "" {
		cp.HostName = base.HostName
	}
	if cp.Harness == "" {
		cp.Harness = base.Harness
	}
	if cp.Provider == "" {
		cp.Provider = base.Provider
	}
	if cp.DisplayName == "" {
		cp.DisplayName = base.DisplayName
	}
	if cp.Brand == "" {
		cp.Brand = base.Brand
	}
	if cp.AccountLabel == "" {
		cp.AccountLabel = base.AccountLabel
	}
	if cp.Plan == "" {
		cp.Plan = base.Plan
	}
	if cp.CreditsBalance == "" && !cp.CreditsUnlimited && base.CreditsBalance != "" {
		cp.CreditsBalance = base.CreditsBalance
		cp.CreditsUnlimited = base.CreditsUnlimited
	}
	if cp.ResetCreditsAvail == 0 && base.ResetCreditsAvail > 0 {
		cp.ResetCreditsAvail = base.ResetCreditsAvail
	}
	if len(cp.Windows) == 0 && len(base.Windows) > 0 {
		cp.Windows = protocol.CloneUsageQuotaWindows(base.Windows)
	}
	return cp
}
