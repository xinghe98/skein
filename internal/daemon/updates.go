package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultUpdatePollInterval = 3 * time.Second
	updateManifestFileName    = "manifest.json"
	maxUpdateManifestBytes    = 1 << 20 // 1 MiB cap for manifest.json
)

// UpdateProvider abstracts how skeind discovers and serves installable client updates.
// The default implementation serves local packages from <updatesDir>/manifest.json,
// while allowing future HTTPS / GitHub Release providers without changing daemon or router code.
type UpdateProvider interface {
	Kind() protocol.UpdateSourceKind
	UpdatesDir() string
	Reload(ctx context.Context) (releases []protocol.AppUpdateRelease, signature string, changed bool, err error)
	ListReleases() []protocol.AppUpdateRelease
	GetRelease(target string) (protocol.AppUpdateRelease, bool)
	ReadChunk(ctx context.Context, target, releaseID string, offset int64, maxBytes int) (protocol.AppUpdateChunkResult, error)
}

type loadedLocalRelease struct {
	release      protocol.AppUpdateRelease
	resolvedPath string
}

type localDirUpdateProvider struct {
	updatesDir string

	mu        sync.RWMutex
	loaded    bool
	signature string
	ordered   []protocol.AppUpdateRelease
	byTarget  map[string]loadedLocalRelease
}

var _ UpdateProvider = (*localDirUpdateProvider)(nil)

// NewLocalDirUpdateProvider creates an UpdateProvider backed by <updatesDir>/manifest.json.
func NewLocalDirUpdateProvider(updatesDir string) UpdateProvider {
	return newLocalDirUpdateProvider(updatesDir)
}

func newLocalDirUpdateProvider(updatesDir string) *localDirUpdateProvider {
	cleanDir := strings.TrimSpace(updatesDir)
	if cleanDir != "" {
		cleanDir = filepath.Clean(cleanDir)
	}
	return &localDirUpdateProvider{
		updatesDir: cleanDir,
		byTarget:   make(map[string]loadedLocalRelease),
	}
}

func (p *localDirUpdateProvider) Kind() protocol.UpdateSourceKind {
	return protocol.UpdateSourceDaemon
}

func (p *localDirUpdateProvider) UpdatesDir() string {
	return p.updatesDir
}

func (p *localDirUpdateProvider) Reload(ctx context.Context) ([]protocol.AppUpdateRelease, string, bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, "", false, err
		}
	}

	if p.updatesDir == "" {
		return p.swapState(nil, nil, "")
	}

	manifestPath := filepath.Join(p.updatesDir, updateManifestFileName)
	if _, statErr := os.Lstat(manifestPath); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return p.swapState(nil, nil, "")
		}
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("failed to stat update manifest %q: %v", updateManifestFileName, statErr),
			nil,
		)
	}

	evalRoot, rootErr := resolveUpdateRootDir(p.updatesDir)
	if rootErr != nil {
		if errors.Is(rootErr, os.ErrNotExist) {
			return p.swapState(nil, nil, "")
		}
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("invalid updates directory: %v", rootErr),
			nil,
		)
	}

	resolvedManifest, manifestInfo, err := resolveSafeFileInRoot(evalRoot, updateManifestFileName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p.swapState(nil, nil, "")
		}
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("unsafe or unreadable update manifest: %v", err),
			nil,
		)
	}
	if manifestInfo.Size() > maxUpdateManifestBytes {
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("update manifest exceeds maximum size (%d bytes)", maxUpdateManifestBytes),
			map[string]any{"size_bytes": manifestInfo.Size()},
		)
	}

	raw, err := readBoundedFile(resolvedManifest, maxUpdateManifestBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p.swapState(nil, nil, "")
		}
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("failed to read update manifest: %v", err),
			nil,
		)
	}

	var manifest protocol.AppUpdateManifest
	if err := json.Unmarshal(trimUTF8BOM(raw), &manifest); err != nil {
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("failed to parse update manifest JSON: %v", err),
			nil,
		)
	}
	if manifest.SchemaVersion != protocol.UpdateManifestSchemaVersion {
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("unsupported update manifest schema_version %d (expected %d)",
				manifest.SchemaVersion, protocol.UpdateManifestSchemaVersion),
			map[string]any{
				"schema_version": manifest.SchemaVersion,
				"expected":       protocol.UpdateManifestSchemaVersion,
			},
		)
	}

	keys := make([]string, 0, len(manifest.Releases))
	for k := range manifest.Releases {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	byTarget := make(map[string]loadedLocalRelease, len(keys))
	ordered := make([]protocol.AppUpdateRelease, 0, len(keys))

	for _, mapKey := range keys {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, "", false, err
			}
		}

		rel := manifest.Releases[mapKey]
		normKey := protocol.NormalizeUpdateTarget(mapKey)
		normTarget := protocol.NormalizeUpdateTarget(rel.Target)
		if normTarget == "" {
			normTarget = normKey
		}
		if normTarget == "" {
			return nil, "", false, invalidManifestError("update release target must not be empty", nil)
		}
		if normKey != "" && normKey != normTarget {
			return nil, "", false, invalidManifestError(
				fmt.Sprintf("manifest release key %q does not match target %q", mapKey, rel.Target),
				map[string]any{"key": mapKey, "target": rel.Target},
			)
		}
		if _, dup := byTarget[normTarget]; dup {
			return nil, "", false, invalidManifestError(
				fmt.Sprintf("duplicate update release target %q in manifest", normTarget),
				map[string]any{"target": normTarget},
			)
		}

		rel.Target = normTarget
		if err := protocol.ValidateAppUpdateRelease(rel); err != nil {
			return nil, "", false, invalidManifestError(
				fmt.Sprintf("invalid release %q: %v", normTarget, err),
				map[string]any{"target": normTarget},
			)
		}

		rel.ReleaseID = strings.TrimSpace(rel.ReleaseID)
		rel.VersionName = strings.TrimSpace(rel.VersionName)
		rel.Channel = strings.ToLower(strings.TrimSpace(rel.Channel))
		if rel.Channel == "" {
			rel.Channel = protocol.UpdateChannelRelease
		}
		rel.GitCommit = strings.TrimSpace(rel.GitCommit)
		rel.Notes = strings.TrimSpace(rel.Notes)
		rel.ExternalURL = strings.TrimSpace(rel.ExternalURL)

		if strings.TrimSpace(rel.SigningCertSHA256) != "" {
			normCert, ok := protocol.NormalizeSHA256Hex(rel.SigningCertSHA256)
			if !ok {
				return nil, "", false, invalidManifestError(
					fmt.Sprintf("release %q has invalid signing_cert_sha256", normTarget),
					map[string]any{"target": normTarget},
				)
			}
			rel.SigningCertSHA256 = normCert
		}

		var resolvedPkgPath string
		if rel.ExternalURL == "" {
			cleanName, ok := protocol.SanitizeUpdateFileName(rel.FileName)
			if !ok {
				return nil, "", false, invalidManifestError(
					fmt.Sprintf("release %q has unsafe file_name %q", normTarget, rel.FileName),
					map[string]any{"target": normTarget, "file_name": rel.FileName},
				)
			}
			normSHA, ok := protocol.NormalizeSHA256Hex(rel.SHA256)
			if !ok {
				return nil, "", false, invalidManifestError(
					fmt.Sprintf("release %q has invalid sha256", normTarget),
					map[string]any{"target": normTarget},
				)
			}

			resolvedPath, info, pathErr := resolveSafeFileInRoot(evalRoot, cleanName)
			if pathErr != nil {
				return nil, "", false, invalidManifestError(
					fmt.Sprintf("release %q artifact %q failed verification: %v", normTarget, cleanName, pathErr),
					map[string]any{"target": normTarget, "file_name": cleanName},
				)
			}
			if info.Size() <= 0 || info.Size() > protocol.MaxUpdatePackageBytes {
				return nil, "", false, invalidManifestError(
					fmt.Sprintf("release %q artifact %q size %d is out of bounds", normTarget, cleanName, info.Size()),
					map[string]any{"target": normTarget, "size_bytes": info.Size()},
				)
			}
			if info.Size() != rel.SizeBytes {
				return nil, "", false, invalidManifestError(
					fmt.Sprintf("release %q artifact %q size mismatch: manifest declares %d bytes, file has %d bytes",
						normTarget, cleanName, rel.SizeBytes, info.Size()),
					map[string]any{
						"target":         normTarget,
						"file_name":      cleanName,
						"manifest_bytes": rel.SizeBytes,
						"actual_bytes":   info.Size(),
					},
				)
			}

			rel.FileName = cleanName
			rel.SHA256 = normSHA
			rel.Source = protocol.UpdateSourceDaemon
			resolvedPkgPath = resolvedPath
		} else {
			if strings.TrimSpace(rel.SHA256) != "" {
				normSHA, ok := protocol.NormalizeSHA256Hex(rel.SHA256)
				if !ok {
					return nil, "", false, invalidManifestError(
						fmt.Sprintf("release %q has invalid sha256", normTarget),
						map[string]any{"target": normTarget},
					)
				}
				rel.SHA256 = normSHA
			}
			if rel.Source == "" {
				rel.Source = protocol.UpdateSourceExternalManifest
			}
		}

		byTarget[normTarget] = loadedLocalRelease{
			release:      rel,
			resolvedPath: resolvedPkgPath,
		}
		ordered = append(ordered, rel)
	}

	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].Target < ordered[j].Target
	})
	sig := computeUpdateManifestSignature(ordered)
	return p.swapState(ordered, byTarget, sig)
}

func (p *localDirUpdateProvider) swapState(
	ordered []protocol.AppUpdateRelease,
	byTarget map[string]loadedLocalRelease,
	sig string,
) ([]protocol.AppUpdateRelease, string, bool, error) {
	if byTarget == nil {
		byTarget = make(map[string]loadedLocalRelease)
	}
	stored := make([]protocol.AppUpdateRelease, len(ordered))
	copy(stored, ordered)

	p.mu.Lock()
	changed := !p.loaded || p.signature != sig
	// Avoid reporting a spurious change on the very first empty load.
	if !p.loaded && sig == "" {
		changed = false
	}
	p.loaded = true
	p.signature = sig
	p.ordered = stored
	p.byTarget = byTarget
	p.mu.Unlock()

	return slices.Clone(stored), sig, changed, nil
}

func (p *localDirUpdateProvider) ListReleases() []protocol.AppUpdateRelease {
	p.mu.RLock()
	out := slices.Clone(p.ordered)
	p.mu.RUnlock()
	if out == nil {
		return []protocol.AppUpdateRelease{}
	}
	return out
}

func (p *localDirUpdateProvider) GetRelease(target string) (protocol.AppUpdateRelease, bool) {
	norm := protocol.NormalizeUpdateTarget(target)
	if norm == "" {
		return protocol.AppUpdateRelease{}, false
	}
	p.mu.RLock()
	entry, ok := p.byTarget[norm]
	p.mu.RUnlock()
	if !ok {
		return protocol.AppUpdateRelease{}, false
	}
	return entry.release, true
}

func (p *localDirUpdateProvider) ReadChunk(
	ctx context.Context,
	target string,
	releaseID string,
	offset int64,
	maxBytes int,
) (protocol.AppUpdateChunkResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return protocol.AppUpdateChunkResult{}, err
		}
	}

	normTarget := protocol.NormalizeUpdateTarget(target)
	if normTarget == "" {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"target is required",
			nil,
		)
	}
	releaseID = strings.TrimSpace(releaseID)
	if releaseID == "" {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"release_id is required",
			nil,
		)
	}
	if offset < 0 {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"offset must be >= 0",
			map[string]any{"offset": offset},
		)
	}

	p.mu.RLock()
	loaded := p.loaded
	entry, ok := p.byTarget[normTarget]
	p.mu.RUnlock()

	if !loaded {
		if _, _, _, err := p.Reload(ctx); err != nil {
			return protocol.AppUpdateChunkResult{}, err
		}
		p.mu.RLock()
		entry, ok = p.byTarget[normTarget]
		p.mu.RUnlock()
	}

	if !ok || entry.release.ReleaseID != releaseID {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("update release %q for target %q is not available", releaseID, normTarget),
			map[string]any{"target": normTarget, "release_id": releaseID},
		)
	}

	rel := entry.release
	if rel.ExternalURL != "" || rel.FileName == "" {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("update release %q for target %q has no daemon-hosted binary artifact", releaseID, normTarget),
			map[string]any{"target": normTarget, "release_id": releaseID},
		)
	}

	if offset > rel.SizeBytes {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("offset %d exceeds release size %d", offset, rel.SizeBytes),
			map[string]any{"offset": offset, "total_bytes": rel.SizeBytes},
		)
	}

	// Re-verify safe containment and size on every open to defend against symlink swaps or truncation.
	evalRoot, err := resolveUpdateRootDir(p.updatesDir)
	if err != nil {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("updates directory unavailable: %v", err),
			map[string]any{"target": normTarget, "release_id": releaseID},
		)
	}
	resolvedPath, info, err := resolveSafeFileInRoot(evalRoot, rel.FileName)
	if err != nil {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("update artifact %q is unavailable: %v", rel.FileName, err),
			map[string]any{"target": normTarget, "release_id": releaseID},
		)
	}
	if info.Size() != rel.SizeBytes {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrUpdateChecksumMismatch,
			fmt.Sprintf("update artifact %q size changed on disk (expected %d, got %d)", rel.FileName, rel.SizeBytes, info.Size()),
			map[string]any{
				"target":       normTarget,
				"release_id":   releaseID,
				"expected":     rel.SizeBytes,
				"actual_bytes": info.Size(),
			},
		)
	}

	chunkSize := protocol.ClampUpdateChunkSize(maxBytes)
	remaining := rel.SizeBytes - offset
	toRead := int64(chunkSize)
	if remaining < toRead {
		toRead = remaining
	}

	var buf []byte
	if toRead > 0 {
		f, openErr := os.Open(resolvedPath)
		if openErr != nil {
			return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				fmt.Sprintf("open update artifact %q: %v", rel.FileName, openErr),
				nil,
			)
		}
		defer f.Close()

		buf = make([]byte, int(toRead))
		n, readErr := f.ReadAt(buf, offset)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				fmt.Sprintf("read update artifact %q at offset %d: %v", rel.FileName, offset, readErr),
				nil,
			)
		}
		if n < int(toRead) {
			return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrUpdateChecksumMismatch,
				fmt.Sprintf("update artifact %q was truncated during read at offset %d", rel.FileName, offset),
				map[string]any{"target": normTarget, "release_id": releaseID, "offset": offset},
			)
		}
		buf = buf[:n]
	}

	eof := offset+int64(len(buf)) >= rel.SizeBytes
	return protocol.AppUpdateChunkResult{
		Target:     rel.Target,
		ReleaseID:  rel.ReleaseID,
		Offset:     offset,
		TotalBytes: rel.SizeBytes,
		DataBase64: base64.StdEncoding.EncodeToString(buf),
		EOF:        eof,
		SHA256:     rel.SHA256,
	}, nil
}

// -----------------------------------------------------------------------------
// Thread-Safe UpdateManager & Background Manifest Watcher
// -----------------------------------------------------------------------------

type manifestStatSnapshot struct {
	exists  bool
	modNano int64
	size    int64
}

type updateManager struct {
	provider     UpdateProvider
	pollInterval time.Duration

	reloadMu sync.Mutex

	mu               sync.RWMutex
	initialized      bool
	lastStat         manifestStatSnapshot
	lastLoadErr      bool
	lastSig          string
	lastAnnouncedSig string
}

func newUpdateManager(provider UpdateProvider, updatesDir string, pollInterval time.Duration) *updateManager {
	if provider == nil {
		provider = newLocalDirUpdateProvider(updatesDir)
	}
	if pollInterval <= 0 {
		pollInterval = defaultUpdatePollInterval
	}
	return &updateManager{
		provider:     provider,
		pollInterval: pollInterval,
	}
}

func (m *updateManager) Kind() protocol.UpdateSourceKind {
	if m == nil || m.provider == nil {
		return protocol.UpdateSourceDaemon
	}
	return m.provider.Kind()
}

func (m *updateManager) UpdatesDir() string {
	if m == nil || m.provider == nil {
		return ""
	}
	return m.provider.UpdatesDir()
}

func (m *updateManager) UpdatesURL() string {
	if m == nil || m.provider == nil {
		return ""
	}
	if up, ok := m.provider.(updatesURLAwareProvider); ok {
		return strings.TrimSpace(up.UpdatesURL())
	}
	return ""
}

func (m *updateManager) needsPeriodicWatcherPoll() bool {
	if m == nil || m.provider == nil {
		return false
	}
	if wp, ok := m.provider.(watcherPollProvider); ok {
		return wp.NeedsPeriodicWatcherPoll()
	}
	return false
}

func (m *updateManager) Check(
	ctx context.Context,
	hostID string,
	hostName string,
	params protocol.AppUpdateCheckParams,
) (protocol.AppUpdateCheckResult, error) {
	releases, _, _, err := m.reload(ctx, true, false, false)
	if err != nil {
		return protocol.AppUpdateCheckResult{}, err
	}
	return buildUpdateCheckResult(
		hostID,
		hostName,
		m.Kind(),
		m.UpdatesDir(),
		m.UpdatesURL(),
		releases,
		params,
		time.Now().UTC(),
	), nil
}

func (m *updateManager) Refresh(
	ctx context.Context,
	hostID string,
	hostName string,
) (protocol.AppUpdateCheckResult, bool, error) {
	releases, _, changed, err := m.reload(ctx, true, true, false)
	if err != nil {
		return protocol.AppUpdateCheckResult{}, false, err
	}
	res := buildUpdateCheckResult(
		hostID,
		hostName,
		m.Kind(),
		m.UpdatesDir(),
		m.UpdatesURL(),
		releases,
		protocol.AppUpdateCheckParams{},
		time.Now().UTC(),
	)
	return res, changed, nil
}

func (m *updateManager) ReadChunk(
	ctx context.Context,
	target string,
	releaseID string,
	offset int64,
	maxBytes int,
) (protocol.AppUpdateChunkResult, error) {
	m.mu.RLock()
	initialized := m.initialized
	m.mu.RUnlock()
	if !initialized {
		if _, _, _, err := m.reload(ctx, false, false, false); err != nil {
			return protocol.AppUpdateChunkResult{}, err
		}
	}
	return m.provider.ReadChunk(ctx, target, releaseID, offset, maxBytes)
}

// StartWatcher initializes the baseline manifest state and launches a background
// polling loop that invokes onChanged whenever the update manifest changes on disk.
func (m *updateManager) StartWatcher(
	shutdownCh <-chan struct{},
	wg *sync.WaitGroup,
	onChanged func([]protocol.AppUpdateRelease, string),
) {
	if m == nil || m.provider == nil {
		return
	}
	if shutdownCh != nil {
		select {
		case <-shutdownCh:
			return
		default:
		}
	}

	// Capture initial baseline synchronously before spawning the ticker loop so
	// immediate post-Start writes are always detected as changes.
	initCtx, initCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if _, _, _, err := m.reload(initCtx, true, true, true); err != nil {
		slog.Warn("skeind initial update manifest load failed", "updates_dir", m.UpdatesDir(), "updates_url", m.UpdatesURL(), "err", err)
	}
	initCancel()

	interval := m.pollInterval
	if interval <= 0 {
		interval = defaultUpdatePollInterval
	}

	if wg != nil {
		wg.Add(1)
	}
	go func() {
		if wg != nil {
			defer wg.Done()
		}

		watchCtx, watchCancel := context.WithCancel(context.Background())
		defer watchCancel()

		var stopBridge chan struct{}
		var bridgeDone chan struct{}
		if shutdownCh != nil {
			stopBridge = make(chan struct{})
			bridgeDone = make(chan struct{})
			go func() {
				defer close(bridgeDone)
				select {
				case <-shutdownCh:
					watchCancel()
				case <-stopBridge:
				}
			}()
			defer func() {
				close(stopBridge)
				<-bridgeDone
			}()
		}

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
			}

			pollCtx, cancel := context.WithTimeout(watchCtx, 5*time.Second)
			releases, updatesDir, changed, err := m.pollForChanges(pollCtx)
			cancel()
			if err != nil {
				if watchCtx.Err() != nil {
					return
				}
				slog.Warn("skeind update manifest poll failed", "updates_dir", updatesDir, "err", err)
				continue
			}
			if changed && onChanged != nil && watchCtx.Err() == nil {
				onChanged(releases, updatesDir)
			}
		}
	}()
}

func (m *updateManager) pollForChanges(ctx context.Context) ([]protocol.AppUpdateRelease, string, bool, error) {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	updatesDir := strings.TrimSpace(m.provider.UpdatesDir())
	var curStat manifestStatSnapshot
	if updatesDir != "" {
		curStat = statManifestFile(filepath.Join(updatesDir, updateManifestFileName))
	}

	m.mu.RLock()
	initialized := m.initialized
	lastStat := m.lastStat
	lastLoadErr := m.lastLoadErr
	lastSig := m.lastSig
	lastAnnounced := m.lastAnnouncedSig
	m.mu.RUnlock()

	needReload := !initialized || lastLoadErr || updatesDir == "" || curStat != lastStat || m.needsPeriodicWatcherPoll()
	if !needReload {
		// Handle the case where an explicit app.update_check reloaded a newer manifest
		// before the watcher ticked and hasn't broadcast it yet.
		if lastSig != lastAnnounced {
			m.mu.Lock()
			m.lastAnnouncedSig = lastSig
			m.mu.Unlock()
			return m.provider.ListReleases(), updatesDir, true, nil
		}
		return nil, updatesDir, false, nil
	}

	var (
		releases        []protocol.AppUpdateRelease
		sig             string
		providerChanged bool
		err             error
	)
	if wp, ok := m.provider.(watcherPollProvider); ok {
		releases, sig, providerChanged, err = wp.ReloadForWatcher(ctx)
	} else {
		releases, sig, providerChanged, err = m.provider.Reload(ctx)
	}
	m.mu.Lock()
	m.initialized = true
	if err != nil {
		m.lastLoadErr = true
		if updatesDir != "" {
			m.lastStat = curStat
		}
		m.mu.Unlock()
		return nil, updatesDir, false, err
	}
	m.lastLoadErr = false
	if updatesDir != "" {
		m.lastStat = curStat
	}
	m.lastSig = sig
	changed := providerChanged || sig != m.lastAnnouncedSig
	if changed {
		m.lastAnnouncedSig = sig
	}
	m.mu.Unlock()

	return releases, updatesDir, changed, nil
}

func (m *updateManager) reload(
	ctx context.Context,
	force bool,
	markAnnounced bool,
	watcherMode bool,
) ([]protocol.AppUpdateRelease, string, bool, error) {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()

	updatesDir := strings.TrimSpace(m.provider.UpdatesDir())
	var curStat manifestStatSnapshot
	if updatesDir != "" {
		curStat = statManifestFile(filepath.Join(updatesDir, updateManifestFileName))
	}

	if !force {
		m.mu.RLock()
		if m.initialized && !m.lastLoadErr && updatesDir != "" && curStat == m.lastStat && !m.needsPeriodicWatcherPoll() {
			sig := m.lastSig
			if markAnnounced {
				m.mu.RUnlock()
				m.mu.Lock()
				changed := sig != m.lastAnnouncedSig
				m.lastAnnouncedSig = sig
				m.mu.Unlock()
				return m.provider.ListReleases(), sig, changed, nil
			}
			m.mu.RUnlock()
			return m.provider.ListReleases(), sig, false, nil
		}
		m.mu.RUnlock()
	}

	var (
		releases        []protocol.AppUpdateRelease
		sig             string
		providerChanged bool
		err             error
	)
	if watcherMode {
		if wp, ok := m.provider.(watcherPollProvider); ok {
			releases, sig, providerChanged, err = wp.ReloadForWatcher(ctx)
		} else {
			releases, sig, providerChanged, err = m.provider.Reload(ctx)
		}
	} else {
		releases, sig, providerChanged, err = m.provider.Reload(ctx)
	}
	m.mu.Lock()
	wasInitialized := m.initialized
	prevAnnounced := m.lastAnnouncedSig
	m.initialized = true
	if err != nil {
		m.lastLoadErr = true
		if updatesDir != "" {
			m.lastStat = curStat
		}
		m.mu.Unlock()
		return nil, "", false, err
	}
	m.lastLoadErr = false
	if updatesDir != "" {
		m.lastStat = curStat
	}
	m.lastSig = sig
	changed := providerChanged
	if markAnnounced {
		if wasInitialized && sig != prevAnnounced {
			changed = true
		}
		m.lastAnnouncedSig = sig
	}
	m.mu.Unlock()

	return releases, sig, changed, nil
}

// -----------------------------------------------------------------------------
// Pure Helpers: Check Result, Signature, and Safe Path Containment
// -----------------------------------------------------------------------------

func buildUpdateCheckResult(
	hostID string,
	hostName string,
	source protocol.UpdateSourceKind,
	updatesDir string,
	updatesURL string,
	allReleases []protocol.AppUpdateRelease,
	params protocol.AppUpdateCheckParams,
	now time.Time,
) protocol.AppUpdateCheckResult {
	target := protocol.NormalizeUpdateTarget(params.Target)
	channel := strings.ToLower(strings.TrimSpace(params.Channel))

	filtered := make([]protocol.AppUpdateRelease, 0, len(allReleases))
	for _, rel := range allReleases {
		if channel != "" && !strings.EqualFold(strings.TrimSpace(rel.Channel), channel) {
			continue
		}
		filtered = append(filtered, rel)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Target < filtered[j].Target
	})

	res := protocol.AppUpdateCheckResult{
		HostID:     hostID,
		HostName:   hostName,
		Source:     source,
		Releases:   filtered,
		UpdatesDir: updatesDir,
		UpdatesURL: strings.TrimSpace(updatesURL),
		CheckedAt:  now.UTC(),
	}

	if target == "" {
		res.Available = len(filtered) > 0
		return res
	}

	for i := range filtered {
		if filtered[i].Target == target {
			matched := filtered[i]
			res.Release = &matched
			res.Available = protocol.IsNewerAppUpdate(params.CurrentVersionCode, params.CurrentVersionName, matched)
			break
		}
	}
	return res
}

func computeUpdateManifestSignature(sortedReleases []protocol.AppUpdateRelease) string {
	if len(sortedReleases) == 0 {
		return ""
	}
	h := sha256.New()
	for _, rel := range sortedReleases {
		var builtNano int64
		if !rel.BuiltAt.IsZero() {
			builtNano = rel.BuiltAt.UTC().UnixNano()
		}
		_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%d|%d|%s|%d|%s|%s|%s|%d|%s|%s|%s\n",
			rel.Target,
			rel.Channel,
			rel.ReleaseID,
			rel.VersionName,
			rel.VersionCode,
			rel.MinAndroidSDK,
			rel.FileName,
			rel.SizeBytes,
			rel.SHA256,
			rel.SigningCertSHA256,
			rel.GitCommit,
			builtNano,
			rel.Notes,
			rel.Source,
			rel.ExternalURL,
		)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func statManifestFile(path string) manifestStatSnapshot {
	info, err := os.Stat(path)
	if err != nil {
		return manifestStatSnapshot{exists: false}
	}
	return manifestStatSnapshot{
		exists:  true,
		modNano: info.ModTime().UTC().UnixNano(),
		size:    info.Size(),
	}
}

func resolveUpdateRootDir(updatesDir string) (string, error) {
	trimmed := strings.TrimSpace(updatesDir)
	if trimmed == "" {
		return "", errors.New("updates directory is empty")
	}
	clean := filepath.Clean(trimmed)
	absRoot, err := filepath.Abs(clean)
	if err != nil {
		return "", err
	}
	evalRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	evalRoot, err = filepath.Abs(evalRoot)
	if err != nil {
		return "", err
	}
	evalRoot = normalizeWindowsDriveLetter(filepath.Clean(evalRoot))
	info, err := os.Stat(evalRoot)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", evalRoot)
	}
	return evalRoot, nil
}

func resolveSafeFileInRoot(evalRoot, fileName string) (string, os.FileInfo, error) {
	cleanName, ok := protocol.SanitizeUpdateFileName(fileName)
	if !ok {
		return "", nil, fmt.Errorf("invalid filename %q", fileName)
	}
	candidate := filepath.Join(evalRoot, cleanName)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", nil, err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", nil, err
	}
	resolved = normalizeWindowsDriveLetter(filepath.Clean(resolved))

	rel, err := filepath.Rel(evalRoot, resolved)
	if err != nil || rel == "" || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", nil, fmt.Errorf("file %q escapes updates directory", fileName)
	}

	normRoot := normalizeComparePath(evalRoot)
	normResolved := normalizeComparePath(resolved)
	if normResolved == normRoot || !isSubpathOrEqual(normResolved, normRoot) {
		return "", nil, fmt.Errorf("file %q escapes updates directory", fileName)
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("file %q is not a regular file", fileName)
	}
	return resolved, info, nil
}

func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d byte limit", maxBytes)
	}
	return data, nil
}

func invalidManifestError(msg string, args map[string]any) *protocol.RPCError {
	return protocol.NewRPCError(
		protocol.CodeInvalidParams,
		protocol.ErrUpdateInvalidManifest,
		msg,
		args,
	)
}
