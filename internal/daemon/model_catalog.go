package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Catalog status constants matching protocol.HarnessInfo.CatalogStatus.
const (
	CatalogStatusReady        = "ready"
	CatalogStatusLoading      = "loading"
	CatalogStatusStale        = "stale"
	CatalogStatusAuthRequired = "auth_required"
	CatalogStatusError        = "error"
)

const (
	defaultCatalogFreshTTL          = 60 * time.Second
	defaultCatalogTransientCooldown = 10 * time.Second
	defaultCatalogPermanentCooldown = 60 * time.Second
	defaultCatalogDiscoveryTimeout  = 15 * time.Second
	defaultFingerprintTimeout       = 2 * time.Second
	catalogDiskSchemaVersion        = 1
)

// CatalogSnapshot represents a point-in-time read of a harness's model catalog state.
type CatalogSnapshot struct {
	Models    []protocol.ModelInfo
	Status    string
	Error     string
	FetchedAt *time.Time
}

type diskCatalogFile struct {
	Version     int                  `json:"version"`
	Harness     protocol.HarnessKind `json:"harness"`
	ContextHash string               `json:"context_hash"`
	FetchedAt   time.Time            `json:"fetched_at"`
	Models      []protocol.ModelInfo `json:"models"`
}

type catalogEntry struct {
	models            []protocol.ModelInfo
	contextHash       string
	status            string
	lastErr           string
	fetchedAt         time.Time
	lastAttempt       time.Time
	lastFailPermanent bool
	diskCheckedHash   string
	inFlight          chan struct{}
	notifyOnDone      bool
}

// ModelCatalogManager maintains per-harness dynamic model catalogs with in-memory TTL caching,
// singleflight subprocess deduplication, credential-race protection, stale-on-transient-error
// retention, immediate auth/missing-binary invalidation, and atomic 0600 disk persistence.
type ModelCatalogManager struct {
	mu                sync.Mutex
	homeDir           string
	entries           map[protocol.HarnessKind]*catalogEntry
	onChanged         func(protocol.HarnessKind)
	nowFn             func() time.Time
	freshTTL          time.Duration
	transientCooldown time.Duration
	permanentCooldown time.Duration

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
}

// NewModelCatalogManager constructs a ModelCatalogManager rooted at homeDir
// (empty homeDir operates in memory-only mode).
func NewModelCatalogManager(homeDir string, onChanged func(protocol.HarnessKind)) *ModelCatalogManager {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	return &ModelCatalogManager{
		homeDir:           strings.TrimSpace(homeDir),
		entries:           make(map[protocol.HarnessKind]*catalogEntry),
		onChanged:         onChanged,
		nowFn:             func() time.Time { return time.Now().UTC() },
		freshTTL:          defaultCatalogFreshTTL,
		transientCooldown: defaultCatalogTransientCooldown,
		permanentCooldown: defaultCatalogPermanentCooldown,
		bgCtx:             bgCtx,
		bgCancel:          bgCancel,
	}
}

// SetHomeDir updates the base directory used for `<homeDir>/model-catalogs/<harness>/<hash>.json`.
func (m *ModelCatalogManager) SetHomeDir(homeDir string) {
	m.mu.Lock()
	m.homeDir = strings.TrimSpace(homeDir)
	m.mu.Unlock()
}

// SetOnChanged installs or replaces the callback invoked when a harness catalog updates asynchronously.
func (m *ModelCatalogManager) SetOnChanged(fn func(protocol.HarnessKind)) {
	m.mu.Lock()
	m.onChanged = fn
	m.mu.Unlock()
}

// SetTimings overrides the cache TTL and failure cooldown durations (zero/negative values keep defaults).
func (m *ModelCatalogManager) SetTimings(freshTTL, transientCooldown, permanentCooldown time.Duration) {
	m.mu.Lock()
	if freshTTL > 0 {
		m.freshTTL = freshTTL
	}
	if transientCooldown > 0 {
		m.transientCooldown = transientCooldown
	}
	if permanentCooldown > 0 {
		m.permanentCooldown = permanentCooldown
	}
	m.mu.Unlock()
}

// SetNowFunc overrides the clock used for TTL and cooldown calculations (primarily for deterministic tests).
func (m *ModelCatalogManager) SetNowFunc(fn func() time.Time) {
	m.mu.Lock()
	if fn == nil {
		m.nowFn = func() time.Time { return time.Now().UTC() }
	} else {
		m.nowFn = fn
	}
	m.mu.Unlock()
}

// Close cancels all in-flight background model discoveries and waits for them to exit cleanly.
func (m *ModelCatalogManager) Close() {
	m.bgCancel()
	m.bgWG.Wait()
}

func (m *ModelCatalogManager) now() time.Time {
	m.mu.Lock()
	fn := m.nowFn
	m.mu.Unlock()
	if fn == nil {
		return time.Now().UTC()
	}
	return fn().UTC()
}

func (m *ModelCatalogManager) notifyChanged(kind protocol.HarnessKind) {
	m.mu.Lock()
	fn := m.onChanged
	m.mu.Unlock()
	if fn != nil {
		fn(kind)
	}
}

// CachedSnapshot returns the current in-memory catalog state for kind without triggering I/O or subprocesses.
func (m *ModelCatalogManager) CachedSnapshot(kind protocol.HarnessKind) (CatalogSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[kind]
	if !ok {
		return CatalogSnapshot{}, false
	}
	return m.snapshotEntryLocked(entry), true
}

// SnapshotAndTriggerAsync returns the best immediately available catalog state (checking memory and
// matching atomic disk cache synchronously) and, when missing or expired outside cooldown, launches a
// singleflight background discovery goroutine that notifies onChanged upon completion.
func (m *ModelCatalogManager) SnapshotAndTriggerAsync(
	ctx context.Context,
	kind protocol.HarnessKind,
	disc adapter.ModelDiscoverer,
) CatalogSnapshot {
	if disc == nil {
		if snap, ok := m.CachedSnapshot(kind); ok {
			return snap
		}
		return CatalogSnapshot{}
	}

	fp, fpErr := m.computeFingerprint(ctx, disc)
	now := m.now()

	if fpErr != nil {
		// Context cancellation on caller shouldn't corrupt existing cached state.
		if errors.Is(fpErr, context.Canceled) && ctx.Err() != nil {
			if snap, ok := m.CachedSnapshot(kind); ok {
				return snap
			}
			return CatalogSnapshot{}
		}
		m.applyFailureLockedOrDirect(kind, fp, fpErr, now, nil)
		if snap, ok := m.CachedSnapshot(kind); ok {
			return snap
		}
		return CatalogSnapshot{Status: CatalogStatusError, Error: fpErr.Error()}
	}

	// Best-effort cold-start disk cache hydration before deciding whether to launch async discovery.
	m.ensureFingerprintAndDiskCache(kind, fp, now)

	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)

	// Already discovering: return current cached/loading state without spawning a duplicate subprocess.
	// Ensure onChanged fires when the in-flight discovery completes so async callers receive NotifyHarnessesUpdated.
	if entry.inFlight != nil {
		entry.notifyOnDone = true
		if len(entry.models) > 0 {
			entry.status = CatalogStatusStale
		} else if entry.status == "" {
			entry.status = CatalogStatusLoading
		}
		snap := m.snapshotEntryLocked(entry)
		m.mu.Unlock()
		return snap
	}

	// Fresh cache hit.
	if entry.status == CatalogStatusReady && !entry.fetchedAt.IsZero() && now.Sub(entry.fetchedAt) < m.freshTTL {
		snap := m.snapshotEntryLocked(entry)
		m.mu.Unlock()
		return snap
	}

	// Failure cooldown check (avoid spamming failing subprocesses).
	if !entry.lastAttempt.IsZero() && m.inCooldownLocked(entry, now) {
		snap := m.snapshotEntryLocked(entry)
		m.mu.Unlock()
		return snap
	}

	// Shutdown guard.
	if m.bgCtx.Err() != nil {
		snap := m.snapshotEntryLocked(entry)
		m.mu.Unlock()
		return snap
	}

	ch := make(chan struct{})
	entry.inFlight = ch
	entry.notifyOnDone = true
	if len(entry.models) > 0 {
		entry.status = CatalogStatusStale
	} else {
		entry.status = CatalogStatusLoading
	}
	snap := m.snapshotEntryLocked(entry)
	m.bgWG.Add(1)
	m.mu.Unlock()

	go m.runDiscovery(kind, disc, fp, ch, true)
	return snap
}

// Refresh refreshes kind's model catalog synchronously (coalescing with any in-flight discovery).
// When force is true, both fresh cache TTL and failure cooldowns are bypassed.
func (m *ModelCatalogManager) Refresh(
	ctx context.Context,
	kind protocol.HarnessKind,
	disc adapter.ModelDiscoverer,
	force bool,
) (CatalogSnapshot, error) {
	if ctx.Err() != nil {
		return CatalogSnapshot{}, ctx.Err()
	}
	if disc == nil {
		snap, _ := m.CachedSnapshot(kind)
		return snap, nil
	}

	for retry := 0; retry < 2; retry++ {
		if ctx.Err() != nil {
			return CatalogSnapshot{}, ctx.Err()
		}

		fp, fpErr := m.computeFingerprint(ctx, disc)
		now := m.now()
		if fpErr != nil {
			if ctx.Err() != nil {
				return CatalogSnapshot{}, ctx.Err()
			}
			m.applyFailureLockedOrDirect(kind, fp, fpErr, now, nil)
			snap, _ := m.CachedSnapshot(kind)
			return snap, nil
		}

		m.ensureFingerprintAndDiskCache(kind, fp, now)

		m.mu.Lock()
		entry := m.getOrCreateEntryLocked(kind)

		// Singleflight coalescing: wait on existing in-flight discovery.
		if entry.inFlight != nil {
			waitCh := entry.inFlight
			m.mu.Unlock()
			select {
			case <-waitCh:
			case <-ctx.Done():
				return CatalogSnapshot{}, ctx.Err()
			}
			if m.bgCtx.Err() != nil {
				return CatalogSnapshot{}, m.bgCtx.Err()
			}
			m.mu.Lock()
			entry = m.getOrCreateEntryLocked(kind)
			// If fingerprint matches what we wanted (or this is already our retry), return coalesced result.
			if fp == "" || entry.contextHash == fp || retry > 0 {
				snap := m.snapshotEntryLocked(entry)
				m.mu.Unlock()
				return snap, nil
			}
			m.mu.Unlock()
			continue
		}

		if !force {
			if entry.status == CatalogStatusReady && !entry.fetchedAt.IsZero() && now.Sub(entry.fetchedAt) < m.freshTTL {
				snap := m.snapshotEntryLocked(entry)
				m.mu.Unlock()
				return snap, nil
			}
			if !entry.lastAttempt.IsZero() && m.inCooldownLocked(entry, now) {
				snap := m.snapshotEntryLocked(entry)
				m.mu.Unlock()
				return snap, nil
			}
		}

		if m.bgCtx.Err() != nil {
			m.mu.Unlock()
			return CatalogSnapshot{}, m.bgCtx.Err()
		}

		ch := make(chan struct{})
		entry.inFlight = ch
		entry.notifyOnDone = false
		if len(entry.models) > 0 {
			entry.status = CatalogStatusStale
		} else {
			entry.status = CatalogStatusLoading
		}
		m.bgWG.Add(1)
		m.mu.Unlock()

		go m.runDiscovery(kind, disc, fp, ch, false)

		select {
		case <-ch:
		case <-ctx.Done():
			m.mu.Lock()
			if cur, ok := m.entries[kind]; ok && cur.inFlight == ch {
				cur.notifyOnDone = true
			}
			m.mu.Unlock()
			return CatalogSnapshot{}, ctx.Err()
		}
		if m.bgCtx.Err() != nil {
			return CatalogSnapshot{}, m.bgCtx.Err()
		}
		snap, _ := m.CachedSnapshot(kind)
		return snap, nil
	}

	snap, _ := m.CachedSnapshot(kind)
	return snap, nil
}

// ObserveLiveModels harvests models reported directly by a live adapter.SessionHandle
// (via adapter.ModelCatalogObserver), persists them when a context hash is known, and
// notifies subscribers when the catalog changed.
func (m *ModelCatalogManager) ObserveLiveModels(kind protocol.HarnessKind, models []protocol.ModelInfo) {
	m.ObserveLiveModelsWithHash(kind, "", models)
}

// ObserveLiveModelsWithHash harvests live session models under an explicit contextHash
// (falling back to the harness's previously known contextHash when empty).
func (m *ModelCatalogManager) ObserveLiveModelsWithHash(
	kind protocol.HarnessKind,
	contextHash string,
	models []protocol.ModelInfo,
) {
	if kind == "" || len(models) == 0 {
		return
	}

	cloned := cloneModelInfos(models)
	now := m.now()
	trimmedHash := strings.TrimSpace(contextHash)

	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if trimmedHash != "" {
		entry.contextHash = trimmedHash
	}
	effectiveHash := entry.contextHash

	changed := entry.status != CatalogStatusReady ||
		entry.lastErr != "" ||
		!equalModelInfos(entry.models, cloned)

	entry.models = cloned
	entry.status = CatalogStatusReady
	entry.lastErr = ""
	entry.fetchedAt = now
	entry.lastAttempt = now
	entry.lastFailPermanent = false
	if effectiveHash != "" {
		entry.diskCheckedHash = effectiveHash
	}
	homeDir := m.homeDir
	m.mu.Unlock()

	if homeDir != "" && effectiveHash != "" {
		_ = writeDiskCatalog(homeDir, kind, diskCatalogFile{
			Version:     catalogDiskSchemaVersion,
			Harness:     kind,
			ContextHash: effectiveHash,
			FetchedAt:   now,
			Models:      cloned,
		})
	}

	if changed {
		m.notifyChanged(kind)
	}
}

func (m *ModelCatalogManager) computeFingerprint(ctx context.Context, disc adapter.ModelDiscoverer) (string, error) {
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = m.bgCtx
	}
	fpCtx, cancel := context.WithTimeout(baseCtx, defaultFingerprintTimeout)
	defer cancel()
	fp, err := disc.ContextFingerprint(fpCtx)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(fp), nil
}

func (m *ModelCatalogManager) ensureFingerprintAndDiskCache(kind protocol.HarnessKind, fp string, now time.Time) {
	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)

	// Detect credential / config / binary change when no discovery is currently running.
	if fp != "" && entry.contextHash != "" && entry.contextHash != fp && entry.inFlight == nil {
		entry.models = nil
		entry.status = ""
		entry.lastErr = ""
		entry.fetchedAt = time.Time{}
		entry.lastAttempt = time.Time{}
		entry.lastFailPermanent = false
		entry.diskCheckedHash = ""
		entry.contextHash = fp
	} else if fp != "" && entry.contextHash == "" {
		entry.contextHash = fp
	}

	needDiskLoad := m.homeDir != "" &&
		fp != "" &&
		len(entry.models) == 0 &&
		entry.inFlight == nil &&
		entry.diskCheckedHash != fp &&
		!entry.lastFailPermanent
	homeDir := m.homeDir
	m.mu.Unlock()

	if !needDiskLoad {
		return
	}

	disk, ok := readDiskCatalog(homeDir, kind, fp)

	m.mu.Lock()
	defer m.mu.Unlock()
	entry = m.getOrCreateEntryLocked(kind)
	if entry.contextHash != fp || len(entry.models) > 0 || entry.inFlight != nil || entry.lastFailPermanent {
		return
	}
	entry.diskCheckedHash = fp
	if !ok || len(disk.Models) == 0 {
		return
	}
	entry.models = cloneModelInfos(disk.Models)
	entry.fetchedAt = disk.FetchedAt.UTC()
	entry.lastErr = ""
	if !entry.fetchedAt.IsZero() && now.Sub(entry.fetchedAt) < m.freshTTL {
		entry.status = CatalogStatusReady
	} else {
		entry.status = CatalogStatusStale
	}
}

func (m *ModelCatalogManager) runDiscovery(
	kind protocol.HarnessKind,
	disc adapter.ModelDiscoverer,
	initialFP string,
	doneCh chan struct{},
	notifyOnFinish bool,
) {
	defer m.bgWG.Done()

	timeout := disc.DiscoveryTimeout()
	if timeout <= 0 {
		timeout = defaultCatalogDiscoveryTimeout
	}

	fpBefore := strings.TrimSpace(initialFP)
	var (
		res        adapter.ModelDiscoveryResult
		discErr    error
		finalFP    string
		raceFailed bool
	)

	for attempt := 0; attempt < 2; attempt++ {
		if m.bgCtx.Err() != nil {
			m.clearInFlight(kind, doneCh)
			return
		}

		discCtx, cancel := context.WithTimeout(m.bgCtx, timeout)
		if attempt > 0 || fpBefore == "" {
			if fp, fpErr := disc.ContextFingerprint(discCtx); fpErr == nil {
				fpBefore = strings.TrimSpace(fp)
			} else if attempt > 0 {
				cancel()
				discErr = fpErr
				break
			}
		}

		res, discErr = disc.DiscoverModels(discCtx)
		if discErr != nil {
			cancel()
			break
		}

		// Credential-race guard: recompute ContextFingerprint before committing.
		// If credentials/config changed mid-flight, discard and retry once.
		fpCheckCtx, fpCancel := context.WithTimeout(m.bgCtx, defaultFingerprintTimeout)
		fpAfter, fpAfterErr := disc.ContextFingerprint(fpCheckCtx)
		fpCancel()
		cancel()

		if fpAfterErr != nil {
			discErr = fpAfterErr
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
	var piggybackedNotify bool
	if raceFailed {
		piggybackedNotify = m.applyFailureLockedOrDirect(kind, fpBefore, &adapter.CatalogError{
			Code: adapter.CatalogFailFailed,
			Err:  errors.New("harness context changed during model discovery"),
		}, now, doneCh)
	} else if discErr != nil {
		piggybackedNotify = m.applyFailureLockedOrDirect(kind, fpBefore, discErr, now, doneCh)
	} else {
		fetchedAt := res.FetchedAt.UTC()
		if fetchedAt.IsZero() {
			fetchedAt = now
		}
		piggybackedNotify = m.commitSuccess(kind, finalFP, res.Models, fetchedAt, now, doneCh)
	}

	if notifyOnFinish || piggybackedNotify {
		m.notifyChanged(kind)
	}
}

func (m *ModelCatalogManager) commitSuccess(
	kind protocol.HarnessKind,
	contextHash string,
	models []protocol.ModelInfo,
	fetchedAt time.Time,
	now time.Time,
	doneCh chan struct{},
) bool {
	cloned := cloneModelInfos(models)

	m.mu.Lock()
	homeDir := m.homeDir
	m.mu.Unlock()

	if homeDir != "" && contextHash != "" {
		_ = writeDiskCatalog(homeDir, kind, diskCatalogFile{
			Version:     catalogDiskSchemaVersion,
			Harness:     kind,
			ContextHash: contextHash,
			FetchedAt:   fetchedAt,
			Models:      cloned,
		})
	}

	var shouldNotify bool
	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	entry.models = cloned
	entry.contextHash = contextHash
	entry.status = CatalogStatusReady
	entry.lastErr = ""
	entry.fetchedAt = fetchedAt
	entry.lastAttempt = now
	entry.lastFailPermanent = false
	if contextHash != "" {
		entry.diskCheckedHash = contextHash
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

func (m *ModelCatalogManager) applyFailureLockedOrDirect(
	kind protocol.HarnessKind,
	contextHash string,
	err error,
	now time.Time,
	doneCh chan struct{},
) bool {
	allowsStale := true
	statusOnEmpty := CatalogStatusError
	permanent := false

	var catErr *adapter.CatalogError
	if errors.As(err, &catErr) && catErr != nil {
		allowsStale = catErr.AllowsStale()
		switch catErr.Code {
		case adapter.CatalogFailAuthRequired:
			statusOnEmpty = CatalogStatusAuthRequired
			permanent = true
		case adapter.CatalogFailMissingExecutable:
			statusOnEmpty = CatalogStatusError
			permanent = true
		}
	}

	if !allowsStale {
		m.deleteDiskCache(kind)
	}

	var shouldNotify bool
	m.mu.Lock()
	entry := m.getOrCreateEntryLocked(kind)
	if contextHash != "" {
		entry.contextHash = contextHash
		entry.diskCheckedHash = contextHash
	}
	entry.lastErr = err.Error()
	entry.lastAttempt = now
	entry.lastFailPermanent = permanent

	if !allowsStale {
		// Auth required or missing binary: immediately clear stale models.
		entry.models = nil
		entry.fetchedAt = time.Time{}
		entry.status = statusOnEmpty
	} else if len(entry.models) > 0 {
		// Transient failure: preserve existing good models as stale.
		entry.status = CatalogStatusStale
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

func (m *ModelCatalogManager) clearInFlight(kind protocol.HarnessKind, doneCh chan struct{}) {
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

func (m *ModelCatalogManager) getOrCreateEntryLocked(kind protocol.HarnessKind) *catalogEntry {
	entry, ok := m.entries[kind]
	if !ok {
		entry = &catalogEntry{}
		m.entries[kind] = entry
	}
	return entry
}

func (m *ModelCatalogManager) inCooldownLocked(entry *catalogEntry, now time.Time) bool {
	if entry.status == CatalogStatusReady || entry.status == "" {
		return false
	}
	cooldown := m.transientCooldown
	if entry.lastFailPermanent {
		cooldown = m.permanentCooldown
	}
	return now.Sub(entry.lastAttempt) < cooldown
}

func (m *ModelCatalogManager) snapshotEntryLocked(entry *catalogEntry) CatalogSnapshot {
	snap := CatalogSnapshot{
		Models: cloneModelInfos(entry.models),
		Status: entry.status,
		Error:  entry.lastErr,
	}
	if !entry.fetchedAt.IsZero() {
		ts := entry.fetchedAt.UTC()
		snap.FetchedAt = &ts
	}
	return snap
}

func (m *ModelCatalogManager) deleteDiskCache(kind protocol.HarnessKind) {
	m.mu.Lock()
	homeDir := m.homeDir
	m.mu.Unlock()
	if homeDir == "" {
		return
	}
	dir := harnessCatalogDir(homeDir, kind)
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, de := range entries {
		if !de.IsDir() && strings.HasSuffix(de.Name(), ".json") {
			_ = os.Remove(filepath.Join(dir, de.Name()))
		}
	}
}

func harnessCatalogDir(homeDir string, kind protocol.HarnessKind) string {
	h := sanitizeCatalogPathPart(string(kind))
	if strings.TrimSpace(homeDir) == "" || h == "" {
		return ""
	}
	return filepath.Join(homeDir, "model-catalogs", h)
}

func sanitizeCatalogPathPart(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return ""
	}
	return out
}

func readDiskCatalog(homeDir string, kind protocol.HarnessKind, contextHash string) (diskCatalogFile, bool) {
	dir := harnessCatalogDir(homeDir, kind)
	hashPart := sanitizeCatalogPathPart(contextHash)
	if dir == "" || hashPart == "" {
		return diskCatalogFile{}, false
	}
	path := filepath.Join(dir, hashPart+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return diskCatalogFile{}, false
	}
	var disk diskCatalogFile
	if err := json.Unmarshal(raw, &disk); err != nil {
		return diskCatalogFile{}, false
	}
	if disk.Version != catalogDiskSchemaVersion || disk.Harness != kind || disk.ContextHash != contextHash {
		return diskCatalogFile{}, false
	}
	return disk, true
}

func writeDiskCatalog(homeDir string, kind protocol.HarnessKind, data diskCatalogFile) error {
	dir := harnessCatalogDir(homeDir, kind)
	hashPart := sanitizeCatalogPathPart(data.ContextHash)
	if dir == "" || hashPart == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(dir, ".tmp-*.json")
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

	targetName := hashPart + ".json"
	targetPath := filepath.Join(dir, targetName)
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanupTmp = false

	// Prune older cache files for this harness now that the new fingerprint file is atomically in place.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, de := range entries {
			if de.IsDir() {
				continue
			}
			name := de.Name()
			if name == targetName || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".tmp-") {
				continue
			}
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	return nil
}

func cloneModelInfos(in []protocol.ModelInfo) []protocol.ModelInfo {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.ModelInfo, len(in))
	for i, m := range in {
		cp := m
		cp.Efforts = slices.Clone(m.Efforts)
		out[i] = cp
	}
	return out
}

func cloneHarnessInfo(h protocol.HarnessInfo) protocol.HarnessInfo {
	cp := h
	cp.Models = cloneModelInfos(h.Models)
	if h.ModelsFetchedAt != nil {
		ts := h.ModelsFetchedAt.UTC()
		cp.ModelsFetchedAt = &ts
	}
	return cp
}

func equalModelInfos(a, b []protocol.ModelInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID ||
			a[i].DisplayName != b[i].DisplayName ||
			a[i].Provider != b[i].Provider ||
			a[i].ReasoningEffort != b[i].ReasoningEffort ||
			a[i].Default != b[i].Default ||
			a[i].ContextWindow != b[i].ContextWindow ||
			!slices.Equal(a[i].Efforts, b[i].Efforts) {
			return false
		}
	}
	return true
}
