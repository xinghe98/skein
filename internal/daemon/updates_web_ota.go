package daemon

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultWebOTAManifestTimeout  = 5 * time.Second
	defaultWebOTAArtifactTimeout  = 5 * time.Minute
	defaultWebOTARemotePollEvery  = 60 * time.Second
	defaultWebOTAMaxRedirects     = 3
	defaultWebOTACacheKeepPerArch = 2
	webOTAMaxBackoff              = 2 * time.Minute
	webOTABaseBackoff             = 15 * time.Second
)

// updatesURLAwareProvider is an optional interface implemented by UpdateProvider
// backends that also serve releases from a self-hosted HTTP/HTTPS OTA URL.
type updatesURLAwareProvider interface {
	UpdatesURL() string
}

// watcherPollProvider allows providers with remote HTTP manifests to distinguish
// periodic background watcher ticks (which respect remote poll interval & backoff)
// from explicit user-initiated Check/Refresh requests (which always probe immediately).
type watcherPollProvider interface {
	ReloadForWatcher(ctx context.Context) ([]protocol.AppUpdateRelease, string, bool, error)
	NeedsPeriodicWatcherPoll() bool
}

// webOTAManifestDoc supports both Skein's LAN Web OTA portal schema (version.json
// with "platforms") and direct static mirrors of updates/manifest.json ("releases").
type webOTAManifestDoc struct {
	SchemaVersion int                             `json:"schema_version"`
	UpdatedAt     string                          `json:"updated_at,omitempty"`
	BaseURL       string                          `json:"base_url,omitempty"`
	Platforms     map[string]webOTAReleaseEntry   `json:"platforms,omitempty"`
	Releases      map[string]webOTAReleaseEntry   `json:"releases,omitempty"`
}

type webOTAReleaseEntry struct {
	Target            string `json:"target"`
	Channel           string `json:"channel,omitempty"`
	ReleaseID         string `json:"release_id"`
	VersionName       string `json:"version_name"`
	VersionCode       int64  `json:"version_code"`
	MinAndroidSDK     int    `json:"min_android_sdk,omitempty"`
	FileName          string `json:"file_name,omitempty"`
	RelPath           string `json:"rel_path,omitempty"`
	ExternalURL       string `json:"external_url,omitempty"`
	SizeBytes         int64  `json:"size_bytes"`
	SHA256            string `json:"sha256,omitempty"`
	SigningCertSHA256 string `json:"signing_cert_sha256,omitempty"`
	GitCommit         string `json:"git_commit,omitempty"`
	BuiltAt           string `json:"built_at,omitempty"`
	Notes             string `json:"notes,omitempty"`
}

type loadedWebOTARelease struct {
	release     protocol.AppUpdateRelease
	artifactURL string
}

type otaDownloadCall struct {
	done chan struct{}
	path string
	err  error
}

// webOTAUpdateProvider fetches self-hosted LAN/HTTPS OTA manifests (e.g.
// http://192.168.31.9:8091/version.json) and lazily downloads & SHA-256-verifies
// requested release packages into a local disk cache so desktop & mobile clients
// can stream them via existing app.update_check / app.update_chunk RPCs (including
// over E2EE Relay and SSH/WSS tunnels).
type webOTAUpdateProvider struct {
	updatesURL  string
	manifestURL string
	baseURL     *url.URL
	cacheDir    string

	manifestClient *http.Client
	artifactClient *http.Client

	mu           sync.RWMutex
	loaded       bool
	etag         string
	lastModified string
	signature    string
	ordered      []protocol.AppUpdateRelease
	byTarget     map[string]loadedWebOTARelease

	dlMu     sync.Mutex
	inFlight map[string]*otaDownloadCall
}

func newWebOTAUpdateProvider(rawURL, cacheDir string) (*webOTAUpdateProvider, error) {
	normURL, err := protocol.NormalizeUpdatesURL(rawURL)
	if err != nil {
		return nil, err
	}
	if normURL == "" {
		return nil, errors.New("updates_url must not be empty")
	}
	manifestURL, baseURL, err := deriveWebOTAManifestAndBaseURL(normURL)
	if err != nil {
		return nil, err
	}
	cleanCacheDir := strings.TrimSpace(cacheDir)
	if cleanCacheDir != "" {
		cleanCacheDir = filepath.Clean(cleanCacheDir)
	}

	checkRedirect := func(req *http.Request, via []*http.Request) error {
		if len(via) >= defaultWebOTAMaxRedirects {
			return fmt.Errorf("too many redirects (%d)", len(via))
		}
		if len(via) == 0 || via[0].URL == nil || req.URL == nil {
			return errors.New("invalid redirect chain")
		}
		orig := via[0].URL
		if !strings.EqualFold(req.URL.Host, orig.Host) {
			return fmt.Errorf("refusing cross-host redirect from %q to %q", orig.Host, req.URL.Host)
		}
		origScheme := strings.ToLower(orig.Scheme)
		nextScheme := strings.ToLower(req.URL.Scheme)
		if nextScheme != "http" && nextScheme != "https" {
			return fmt.Errorf("refusing redirect to unsupported scheme %q", nextScheme)
		}
		if origScheme == "https" && nextScheme != "https" {
			return errors.New("refusing HTTPS to HTTP downgrade redirect")
		}
		return nil
	}

	return &webOTAUpdateProvider{
		updatesURL:  normURL,
		manifestURL: manifestURL,
		baseURL:     baseURL,
		cacheDir:    cleanCacheDir,
		manifestClient: &http.Client{
			Timeout:       defaultWebOTAManifestTimeout,
			CheckRedirect: checkRedirect,
		},
		artifactClient: &http.Client{
			Timeout:       defaultWebOTAArtifactTimeout,
			CheckRedirect: checkRedirect,
		},
		byTarget: make(map[string]loadedWebOTARelease),
		inFlight: make(map[string]*otaDownloadCall),
	}, nil
}

func deriveWebOTAManifestAndBaseURL(normURL string) (string, *url.URL, error) {
	u, err := url.Parse(normURL)
	if err != nil {
		return "", nil, err
	}
	manifestU := *u
	baseU := *u
	baseU.RawQuery = ""
	baseU.Fragment = ""

	if strings.HasSuffix(strings.ToLower(u.Path), ".json") {
		dir := path.Dir(u.Path)
		if dir == "." || dir == "/" {
			baseU.Path = "/"
		} else {
			baseU.Path = strings.TrimRight(dir, "/") + "/"
		}
	} else {
		trimmedPath := strings.TrimRight(u.Path, "/")
		manifestU.Path = trimmedPath + "/version.json"
		if trimmedPath == "" {
			baseU.Path = "/"
		} else {
			baseU.Path = trimmedPath + "/"
		}
	}
	return manifestU.String(), &baseU, nil
}

func (p *webOTAUpdateProvider) Kind() protocol.UpdateSourceKind {
	return protocol.UpdateSourceExternalManifest
}

func (p *webOTAUpdateProvider) UpdatesDir() string { return "" }

func (p *webOTAUpdateProvider) UpdatesURL() string { return p.updatesURL }

func (p *webOTAUpdateProvider) Reload(ctx context.Context) ([]protocol.AppUpdateRelease, string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, "", false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.manifestURL, nil)
	if err != nil {
		return nil, "", false, fmt.Errorf("build OTA manifest request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	p.mu.RLock()
	etag := p.etag
	lastMod := p.lastModified
	p.mu.RUnlock()
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastMod != "" {
		req.Header.Set("If-Modified-Since", lastMod)
	}

	resp, err := p.manifestClient.Do(req)
	if err != nil {
		return nil, "", false, fmt.Errorf("fetch OTA manifest %s: %w", p.manifestURL, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusNotModified {
		p.mu.RLock()
		ordered := slices.Clone(p.ordered)
		sig := p.signature
		p.mu.RUnlock()
		return ordered, sig, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", false, fmt.Errorf("fetch OTA manifest %s: HTTP %d", p.manifestURL, resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxUpdateManifestBytes+1))
	if err != nil {
		return nil, "", false, fmt.Errorf("read OTA manifest %s: %w", p.manifestURL, err)
	}
	if int64(len(raw)) > maxUpdateManifestBytes {
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("OTA manifest %s exceeds maximum size (%d bytes)", p.manifestURL, maxUpdateManifestBytes),
			map[string]any{"url": p.manifestURL},
		)
	}

	var doc webOTAManifestDoc
	if err := json.Unmarshal(trimUTF8BOM(raw), &doc); err != nil {
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("parse OTA manifest JSON from %s: %v", p.manifestURL, err),
			map[string]any{"url": p.manifestURL},
		)
	}
	if doc.SchemaVersion != 0 && doc.SchemaVersion != protocol.UpdateManifestSchemaVersion {
		return nil, "", false, invalidManifestError(
			fmt.Sprintf("unsupported OTA manifest schema_version %d (expected %d)", doc.SchemaVersion, protocol.UpdateManifestSchemaVersion),
			map[string]any{"schema_version": doc.SchemaVersion, "url": p.manifestURL},
		)
	}

	sourceMap := doc.Platforms
	if len(sourceMap) == 0 {
		sourceMap = doc.Releases
	}

	keys := make([]string, 0, len(sourceMap))
	for k := range sourceMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	byTarget := make(map[string]loadedWebOTARelease, len(keys))
	ordered := make([]protocol.AppUpdateRelease, 0, len(keys))

	for _, mapKey := range keys {
		rawEntry := sourceMap[mapKey]
		normTarget := protocol.NormalizeUpdateTarget(rawEntry.Target)
		if normTarget == "" {
			normTarget = protocol.NormalizeUpdateTarget(mapKey)
		}
		// Skip non-canonical web-portal-only installer targets (e.g. windows-setup-amd64, macos-dmg-arm64).
		if !protocol.IsCanonicalUpdateTarget(normTarget) {
			continue
		}
		if _, dup := byTarget[normTarget]; dup {
			continue
		}

		rel := protocol.AppUpdateRelease{
			Target:            normTarget,
			Channel:           strings.ToLower(strings.TrimSpace(rawEntry.Channel)),
			ReleaseID:         strings.TrimSpace(rawEntry.ReleaseID),
			VersionName:       strings.TrimSpace(rawEntry.VersionName),
			VersionCode:       rawEntry.VersionCode,
			MinAndroidSDK:     rawEntry.MinAndroidSDK,
			FileName:          strings.TrimSpace(rawEntry.FileName),
			SizeBytes:         rawEntry.SizeBytes,
			SHA256:            strings.TrimSpace(rawEntry.SHA256),
			SigningCertSHA256: strings.TrimSpace(rawEntry.SigningCertSHA256),
			GitCommit:         strings.TrimSpace(rawEntry.GitCommit),
			Notes:             strings.TrimSpace(rawEntry.Notes),
			Source:            protocol.UpdateSourceExternalManifest,
			ExternalURL:       strings.TrimSpace(rawEntry.ExternalURL),
		}
		if rel.Channel == "" {
			rel.Channel = protocol.UpdateChannelRelease
		}
		if rawBuilt := strings.TrimSpace(rawEntry.BuiltAt); rawBuilt != "" {
			if ts, parseErr := time.Parse(time.RFC3339, rawBuilt); parseErr == nil {
				rel.BuiltAt = ts.UTC()
			}
		}

		if rel.SigningCertSHA256 != "" {
			normCert, ok := protocol.NormalizeSHA256Hex(rel.SigningCertSHA256)
			if !ok {
				slog.Warn("skipping OTA release with invalid signing_cert_sha256", "target", normTarget, "url", p.manifestURL)
				continue
			}
			rel.SigningCertSHA256 = normCert
		}

		var artifactURL string
		if rel.ExternalURL == "" {
			cleanName, ok := protocol.SanitizeUpdateFileName(rel.FileName)
			if !ok {
				slog.Warn("skipping OTA release with unsafe file_name", "target", normTarget, "file_name", rel.FileName)
				continue
			}
			normSHA, ok := protocol.NormalizeSHA256Hex(rel.SHA256)
			if !ok {
				slog.Warn("skipping OTA release with invalid sha256", "target", normTarget, "url", p.manifestURL)
				continue
			}
			relPath := strings.TrimSpace(rawEntry.RelPath)
			if relPath == "" {
				relPath = cleanName
			}
			resolvedURL, resolveErr := p.resolveSafeArtifactURL(relPath)
			if resolveErr != nil {
				slog.Warn("skipping OTA release with unsafe rel_path", "target", normTarget, "rel_path", relPath, "err", resolveErr)
				continue
			}
			rel.FileName = cleanName
			rel.SHA256 = normSHA
			artifactURL = resolvedURL
		} else if rel.SHA256 != "" {
			if normSHA, ok := protocol.NormalizeSHA256Hex(rel.SHA256); ok {
				rel.SHA256 = normSHA
			} else {
				rel.SHA256 = ""
			}
		}

		if err := protocol.ValidateAppUpdateRelease(rel); err != nil {
			slog.Warn("skipping invalid OTA release entry", "target", normTarget, "err", err)
			continue
		}

		byTarget[normTarget] = loadedWebOTARelease{
			release:     rel,
			artifactURL: artifactURL,
		}
		ordered = append(ordered, rel)
	}

	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].Target < ordered[j].Target
	})
	sig := computeUpdateManifestSignature(ordered)

	p.mu.Lock()
	changed := !p.loaded || p.signature != sig
	if !p.loaded && sig == "" {
		changed = false
	}
	p.loaded = true
	p.etag = strings.TrimSpace(resp.Header.Get("ETag"))
	p.lastModified = strings.TrimSpace(resp.Header.Get("Last-Modified"))
	p.signature = sig
	p.ordered = slices.Clone(ordered)
	p.byTarget = byTarget
	p.mu.Unlock()

	return ordered, sig, changed, nil
}

func (p *webOTAUpdateProvider) resolveSafeArtifactURL(rawRelPath string) (string, error) {
	rel := strings.TrimSpace(rawRelPath)
	if rel == "" {
		return "", errors.New("rel_path is empty")
	}
	if strings.ContainsAny(rel, "\\\x00") {
		return "", fmt.Errorf("rel_path %q contains disallowed characters", rawRelPath)
	}
	for i := 0; i < len(rel); i++ {
		if rel[i] < 0x20 || rel[i] == 0x7f {
			return "", fmt.Errorf("rel_path %q contains control characters", rawRelPath)
		}
	}
	parsedRel, err := url.Parse(rel)
	if err != nil {
		return "", fmt.Errorf("parse rel_path %q: %w", rawRelPath, err)
	}
	if parsedRel.IsAbs() || parsedRel.Host != "" || strings.HasPrefix(rel, "//") {
		return "", fmt.Errorf("rel_path %q must be relative", rawRelPath)
	}
	for _, seg := range strings.Split(parsedRel.Path, "/") {
		if seg == ".." {
			return "", fmt.Errorf("rel_path %q contains parent traversal", rawRelPath)
		}
	}
	relClean := strings.TrimPrefix(parsedRel.Path, "/")
	if relClean == "" || relClean == "." {
		return "", fmt.Errorf("rel_path %q resolves to empty path", rawRelPath)
	}

	resolved := p.baseURL.ResolveReference(&url.URL{Path: relClean})
	if !strings.EqualFold(resolved.Scheme, p.baseURL.Scheme) || !strings.EqualFold(resolved.Host, p.baseURL.Host) {
		return "", fmt.Errorf("resolved artifact URL %q escapes manifest origin %q", resolved.String(), p.baseURL.Host)
	}
	return resolved.String(), nil
}

func (p *webOTAUpdateProvider) ListReleases() []protocol.AppUpdateRelease {
	p.mu.RLock()
	out := slices.Clone(p.ordered)
	p.mu.RUnlock()
	if out == nil {
		return []protocol.AppUpdateRelease{}
	}
	return out
}

func (p *webOTAUpdateProvider) GetRelease(target string) (protocol.AppUpdateRelease, bool) {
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

func (p *webOTAUpdateProvider) ReadChunk(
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
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "target is required", nil)
	}
	releaseID = strings.TrimSpace(releaseID)
	if releaseID == "" {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "release_id is required", nil)
	}
	if offset < 0 {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "offset must be >= 0", map[string]any{"offset": offset})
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
			fmt.Sprintf("OTA update release %q for target %q is not available", releaseID, normTarget),
			map[string]any{"target": normTarget, "release_id": releaseID},
		)
	}

	rel := entry.release
	if rel.ExternalURL != "" || entry.artifactURL == "" {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("OTA release %q for target %q has no downloadable binary artifact", releaseID, normTarget),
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

	cachedPath, err := p.ensureCachedArtifact(ctx, entry)
	if err != nil {
		return protocol.AppUpdateChunkResult{}, err
	}

	info, err := os.Stat(cachedPath)
	if err != nil {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("cached OTA artifact unavailable: %v", err),
			map[string]any{"target": normTarget, "release_id": releaseID},
		)
	}
	if info.Size() != rel.SizeBytes {
		_ = os.Remove(cachedPath)
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrUpdateChecksumMismatch,
			fmt.Sprintf("cached OTA artifact size mismatch (expected %d, got %d)", rel.SizeBytes, info.Size()),
			map[string]any{"target": normTarget, "release_id": releaseID},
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
		f, openErr := os.Open(cachedPath)
		if openErr != nil {
			return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				fmt.Sprintf("open cached OTA artifact: %v", openErr),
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
				fmt.Sprintf("read cached OTA artifact at offset %d: %v", offset, readErr),
				nil,
			)
		}
		if n < int(toRead) {
			return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
				protocol.CodeConflict,
				protocol.ErrUpdateChecksumMismatch,
				fmt.Sprintf("cached OTA artifact truncated during read at offset %d", offset),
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

func (p *webOTAUpdateProvider) artifactCachePath(rel protocol.AppUpdateRelease) string {
	dir := p.cacheDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "skein-updates-ota-cache")
	}
	shaPrefix := rel.SHA256
	if len(shaPrefix) > 16 {
		shaPrefix = shaPrefix[:16]
	}
	safeTarget := sanitizeCacheSegment(rel.Target)
	safeID := sanitizeCacheSegment(rel.ReleaseID)
	return filepath.Join(dir, fmt.Sprintf("%s__%s__%s.pkg", safeTarget, safeID, shaPrefix))
}

func sanitizeCacheSegment(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "pkg"
	}
	return out
}

func (p *webOTAUpdateProvider) ensureCachedArtifact(ctx context.Context, entry loadedWebOTARelease) (string, error) {
	finalPath := p.artifactCachePath(entry.release)
	if info, err := os.Stat(finalPath); err == nil && info.Mode().IsRegular() && info.Size() == entry.release.SizeBytes {
		return finalPath, nil
	}

	callKey := entry.release.Target + "|" + entry.release.ReleaseID + "|" + entry.release.SHA256

	p.dlMu.Lock()
	if existing, ok := p.inFlight[callKey]; ok {
		p.dlMu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-existing.done:
			return existing.path, existing.err
		}
	}
	call := &otaDownloadCall{done: make(chan struct{})}
	p.inFlight[callKey] = call
	p.dlMu.Unlock()

	// Run download with a detached bounded context so one caller timing out doesn't
	// abort a valid LAN download shared with other chunks/clients, while still
	// bounding total duration strictly.
	dlCtx, dlCancel := context.WithTimeout(context.Background(), defaultWebOTAArtifactTimeout)
	go func() {
		defer dlCancel()
		pathOnDisk, err := p.downloadAndVerifyArtifact(dlCtx, entry, finalPath)
		call.path = pathOnDisk
		call.err = err
		close(call.done)

		p.dlMu.Lock()
		delete(p.inFlight, callKey)
		p.dlMu.Unlock()
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-call.done:
		return call.path, call.err
	}
}

func (p *webOTAUpdateProvider) downloadAndVerifyArtifact(
	ctx context.Context,
	entry loadedWebOTARelease,
	finalPath string,
) (string, error) {
	rel := entry.release
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("create OTA cache dir: %v", err), nil)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, entry.artifactURL, nil)
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("build OTA artifact request: %v", err), nil)
	}

	resp, err := p.artifactClient.Do(req)
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, fmt.Sprintf("download OTA artifact %s: %v", entry.artifactURL, err), nil)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, fmt.Sprintf("download OTA artifact %s: HTTP %d", entry.artifactURL, resp.StatusCode), nil)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(finalPath), ".ota-dl-*.tmp")
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("create OTA temp file: %v", err), nil)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limit := int64(protocol.MaxUpdatePackageBytes)
	if rel.SizeBytes > 0 && rel.SizeBytes < limit {
		limit = rel.SizeBytes
	}
	written, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(resp.Body, limit+1))
	closeErr := tmpFile.Close()
	if copyErr != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("stream OTA artifact %s: %v", entry.artifactURL, copyErr), nil)
	}
	if closeErr != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("close OTA temp file: %v", closeErr), nil)
	}
	if written != rel.SizeBytes || written <= 0 || written > protocol.MaxUpdatePackageBytes {
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrUpdateChecksumMismatch,
			fmt.Sprintf("OTA artifact %q size mismatch (expected %d bytes, downloaded %d bytes)", rel.FileName, rel.SizeBytes, written),
			map[string]any{"target": rel.Target, "release_id": rel.ReleaseID, "expected": rel.SizeBytes, "actual": written},
		)
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(actualSHA), []byte(rel.SHA256)) != 1 {
		return "", protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrUpdateChecksumMismatch,
			fmt.Sprintf("OTA artifact %q failed SHA-256 verification (expected %s, got %s)", rel.FileName, rel.SHA256, actualSHA),
			map[string]any{"target": rel.Target, "release_id": rel.ReleaseID},
		)
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, fmt.Sprintf("commit cached OTA artifact: %v", err), nil)
	}
	cleanupTmp = false

	p.pruneTargetCache(filepath.Dir(finalPath), rel.Target, finalPath)
	return finalPath, nil
}

func (p *webOTAUpdateProvider) pruneTargetCache(dir, target, keepPath string) {
	prefix := sanitizeCacheSegment(target) + "__"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cachedFile struct {
		path    string
		modTime time.Time
	}
	var matching []cachedFile
	for _, de := range entries {
		if de.IsDir() || !strings.HasPrefix(de.Name(), prefix) || !strings.HasSuffix(de.Name(), ".pkg") {
			continue
		}
		full := filepath.Join(dir, de.Name())
		info, statErr := de.Info()
		if statErr != nil {
			continue
		}
		matching = append(matching, cachedFile{path: full, modTime: info.ModTime()})
	}
	if len(matching) <= defaultWebOTACacheKeepPerArch {
		return
	}
	sort.Slice(matching, func(i, j int) bool {
		return matching[i].modTime.After(matching[j].modTime)
	})
	for i := defaultWebOTACacheKeepPerArch; i < len(matching); i++ {
		if matching[i].path == keepPath {
			continue
		}
		_ = os.Remove(matching[i].path)
	}
}

// -----------------------------------------------------------------------------
// Composite UpdateProvider: Local updates/ Directory + Self-Hosted LAN Web OTA
// -----------------------------------------------------------------------------

type compositeUpdateOwner uint8

const (
	ownerLocal compositeUpdateOwner = iota + 1
	ownerRemote
)

type compositeUpdateProvider struct {
	local            *localDirUpdateProvider
	homeDir          string
	cacheDir         string
	updatesURLPinned bool
	remotePollEvery  time.Duration

	mu              sync.RWMutex
	remote          *webOTAUpdateProvider
	lastCfgStat     manifestStatSnapshot
	loaded          bool
	signature       string
	ordered         []protocol.AppUpdateRelease
	byTarget        map[string]protocol.AppUpdateRelease
	releaseOwner    map[string]compositeUpdateOwner // key: target + "|" + releaseID
	lastRemotePoll  time.Time
	remoteFailCount int
	remoteNextRetry time.Time
}

func newCompositeUpdateProvider(
	updatesDir string,
	updatesURL string,
	updatesURLPinned bool,
	homeDir string,
	pollInterval time.Duration,
) *compositeUpdateProvider {
	local := newLocalDirUpdateProvider(updatesDir)
	cacheDir := ""
	if trimmedHome := strings.TrimSpace(homeDir); trimmedHome != "" {
		cacheDir = filepath.Join(filepath.Clean(trimmedHome), "updates-ota-cache")
	}
	remoteEvery := defaultWebOTARemotePollEvery
	if pollInterval > 0 && pollInterval < defaultUpdatePollInterval {
		// In unit tests with short UpdatePollInterval, allow faster remote polling too.
		remoteEvery = pollInterval
	}

	var cfgStat manifestStatSnapshot
	if trimmedHome := strings.TrimSpace(homeDir); trimmedHome != "" {
		cfgStat = statManifestFile(filepath.Join(filepath.Clean(trimmedHome), config.ConfigFileName))
	}

	var remote *webOTAUpdateProvider
	if trimmedURL := strings.TrimSpace(updatesURL); trimmedURL != "" {
		prov, err := newWebOTAUpdateProvider(trimmedURL, cacheDir)
		if err != nil {
			slog.Warn("ignoring invalid updates_url", "updates_url", trimmedURL, "err", err)
		} else {
			remote = prov
		}
	}

	return &compositeUpdateProvider{
		local:            local,
		homeDir:          strings.TrimSpace(homeDir),
		cacheDir:         cacheDir,
		updatesURLPinned: updatesURLPinned,
		remotePollEvery:  remoteEvery,
		remote:           remote,
		lastCfgStat:      cfgStat,
		byTarget:         make(map[string]protocol.AppUpdateRelease),
		releaseOwner:     make(map[string]compositeUpdateOwner),
	}
}

func (p *compositeUpdateProvider) Kind() protocol.UpdateSourceKind {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.remote != nil && len(p.ordered) > 0 {
		allRemote := true
		for _, rel := range p.ordered {
			if rel.Source != protocol.UpdateSourceExternalManifest {
				allRemote = false
				break
			}
		}
		if allRemote {
			return protocol.UpdateSourceExternalManifest
		}
	}
	return protocol.UpdateSourceDaemon
}

func (p *compositeUpdateProvider) UpdatesDir() string {
	if p.local == nil {
		return ""
	}
	return p.local.UpdatesDir()
}

func (p *compositeUpdateProvider) UpdatesURL() string {
	p.syncConfigUpdatesURLIfChanged()
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.remote == nil {
		return ""
	}
	return p.remote.UpdatesURL()
}

func (p *compositeUpdateProvider) NeedsPeriodicWatcherPoll() bool {
	if p.syncConfigUpdatesURLIfChanged() {
		return true
	}
	p.mu.RLock()
	hasRemote := p.remote != nil
	p.mu.RUnlock()
	return hasRemote
}

// syncConfigUpdatesURLIfChanged hot-reloads daemon.updates_url from <homeDir>/config.toml
// whenever config.toml changes on disk and the URL was not pinned via CLI flag / env var.
// Returns true if the active updates_url changed.
func (p *compositeUpdateProvider) syncConfigUpdatesURLIfChanged() bool {
	if p.updatesURLPinned || p.homeDir == "" {
		return false
	}
	cfgPath := filepath.Join(filepath.Clean(p.homeDir), config.ConfigFileName)
	curStat := statManifestFile(cfgPath)

	p.mu.RLock()
	prevStat := p.lastCfgStat
	p.mu.RUnlock()
	if curStat == prevStat {
		return false
	}

	var nextURL string
	if curStat.exists {
		mgr, _, err := config.NewManager(p.homeDir)
		if mgr == nil || err != nil {
			// Retain last known-good remote URL when config.toml has a syntax/validation error.
			p.mu.Lock()
			p.lastCfgStat = curStat
			p.mu.Unlock()
			return false
		}
		nextURL = strings.TrimSpace(mgr.Current().Config.Daemon.UpdatesURL)
	}

	p.mu.Lock()
	p.lastCfgStat = curStat
	curURL := ""
	if p.remote != nil {
		curURL = p.remote.UpdatesURL()
	}
	if nextURL == curURL {
		p.mu.Unlock()
		return false
	}
	if nextURL == "" {
		p.remote = nil
		p.lastRemotePoll = time.Time{}
		p.remoteFailCount = 0
		p.remoteNextRetry = time.Time{}
		p.mu.Unlock()
		return true
	}
	nextProv, err := newWebOTAUpdateProvider(nextURL, p.cacheDir)
	if err != nil {
		slog.Warn("hot-reload ignoring invalid daemon.updates_url", "updates_url", nextURL, "err", err)
		p.mu.Unlock()
		return false
	}
	p.remote = nextProv
	p.lastRemotePoll = time.Time{}
	p.remoteFailCount = 0
	p.remoteNextRetry = time.Time{}
	p.mu.Unlock()
	return true
}

func (p *compositeUpdateProvider) Reload(ctx context.Context) ([]protocol.AppUpdateRelease, string, bool, error) {
	return p.reloadInternal(ctx, true)
}

func (p *compositeUpdateProvider) ReloadForWatcher(ctx context.Context) ([]protocol.AppUpdateRelease, string, bool, error) {
	return p.reloadInternal(ctx, false)
}

func (p *compositeUpdateProvider) reloadInternal(
	ctx context.Context,
	forceRemote bool,
) ([]protocol.AppUpdateRelease, string, bool, error) {
	p.syncConfigUpdatesURLIfChanged()

	var localRels []protocol.AppUpdateRelease
	var localErr error
	if p.local != nil {
		localRels, _, _, localErr = p.local.Reload(ctx)
	}

	p.mu.RLock()
	remote := p.remote
	lastPoll := p.lastRemotePoll
	nextRetry := p.remoteNextRetry
	p.mu.RUnlock()

	var remoteRels []protocol.AppUpdateRelease
	var remoteErr error
	if remote != nil {
		now := time.Now()
		shouldFetch := forceRemote
		if !shouldFetch {
			if !nextRetry.IsZero() && now.Before(nextRetry) {
				shouldFetch = false
			} else if lastPoll.IsZero() || now.Sub(lastPoll) >= p.remotePollEvery {
				shouldFetch = true
			}
		}

		if shouldFetch {
			remoteRels, _, _, remoteErr = remote.Reload(ctx)
			p.mu.Lock()
			if p.remote == remote {
				p.lastRemotePoll = now
				if remoteErr != nil {
					p.remoteFailCount++
					backoff := webOTABaseBackoff << min(p.remoteFailCount-1, 4)
					if backoff > webOTAMaxBackoff {
						backoff = webOTAMaxBackoff
					}
					p.remoteNextRetry = now.Add(backoff)
				} else {
					p.remoteFailCount = 0
					p.remoteNextRetry = time.Time{}
				}
			}
			p.mu.Unlock()
			if remoteErr != nil {
				slog.Warn("skeind LAN Web OTA manifest reload failed", "updates_url", remote.UpdatesURL(), "err", remoteErr)
				// Preserve previously cached remote releases during transient background glitches.
				if !forceRemote {
					remoteRels = remote.ListReleases()
				}
			}
		} else {
			remoteRels = remote.ListReleases()
		}
	}

	// Error handling policy:
	// - If local failed and no remote source is configured, return localErr (preserving existing behavior).
	// - On explicit Check/Refresh (forceRemote=true), if local has no releases and remote failed, return remoteErr
	//   so the user sees why the configured LAN OTA server couldn't be reached.
	// - If local succeeded with >=1 release (or on background watcher poll), stay resilient and merge available releases.
	if localErr != nil && remote == nil {
		return nil, "", false, localErr
	}
	if localErr != nil && remoteErr != nil {
		return nil, "", false, localErr
	}
	if forceRemote && remoteErr != nil && len(localRels) == 0 {
		return nil, "", false, remoteErr
	}

	merged, byTarget, owners := mergeUpdateReleases(localRels, remoteRels)
	sig := computeUpdateManifestSignature(merged)

	p.mu.Lock()
	changed := !p.loaded || p.signature != sig
	if !p.loaded && sig == "" {
		changed = false
	}
	p.loaded = true
	p.signature = sig
	p.ordered = slices.Clone(merged)
	p.byTarget = byTarget
	p.releaseOwner = owners
	p.mu.Unlock()

	return merged, sig, changed, nil
}

func mergeUpdateReleases(
	localRels []protocol.AppUpdateRelease,
	remoteRels []protocol.AppUpdateRelease,
) ([]protocol.AppUpdateRelease, map[string]protocol.AppUpdateRelease, map[string]compositeUpdateOwner) {
	byTarget := make(map[string]protocol.AppUpdateRelease, len(localRels)+len(remoteRels))
	owners := make(map[string]compositeUpdateOwner, len(localRels)+len(remoteRels))

	for _, rel := range localRels {
		t := protocol.NormalizeUpdateTarget(rel.Target)
		if t == "" {
			continue
		}
		byTarget[t] = rel
		owners[releaseOwnerKey(t, rel.ReleaseID)] = ownerLocal
	}

	for _, rel := range remoteRels {
		t := protocol.NormalizeUpdateTarget(rel.Target)
		if t == "" {
			continue
		}
		if existing, ok := byTarget[t]; ok {
			if isRemoteReleaseNewerThanLocal(rel, existing) {
				byTarget[t] = rel
				owners[releaseOwnerKey(t, rel.ReleaseID)] = ownerRemote
			}
			continue
		}
		byTarget[t] = rel
		owners[releaseOwnerKey(t, rel.ReleaseID)] = ownerRemote
	}

	ordered := make([]protocol.AppUpdateRelease, 0, len(byTarget))
	for _, rel := range byTarget {
		ordered = append(ordered, rel)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].Target < ordered[j].Target
	})
	return ordered, byTarget, owners
}

func isRemoteReleaseNewerThanLocal(remote, local protocol.AppUpdateRelease) bool {
	if remote.VersionCode != local.VersionCode {
		if remote.VersionCode > 0 && local.VersionCode > 0 {
			return remote.VersionCode > local.VersionCode
		}
	}
	if cmp := protocol.CompareUpdateSemver(remote.VersionName, local.VersionName); cmp != 0 {
		return cmp > 0
	}
	if !remote.BuiltAt.IsZero() && !local.BuiltAt.IsZero() && !remote.BuiltAt.Equal(local.BuiltAt) {
		return remote.BuiltAt.After(local.BuiltAt)
	}
	// Tie goes to local daemon directory.
	return false
}

func releaseOwnerKey(target, releaseID string) string {
	return protocol.NormalizeUpdateTarget(target) + "|" + strings.TrimSpace(releaseID)
}

func (p *compositeUpdateProvider) ListReleases() []protocol.AppUpdateRelease {
	p.mu.RLock()
	out := slices.Clone(p.ordered)
	p.mu.RUnlock()
	if out == nil {
		return []protocol.AppUpdateRelease{}
	}
	return out
}

func (p *compositeUpdateProvider) GetRelease(target string) (protocol.AppUpdateRelease, bool) {
	norm := protocol.NormalizeUpdateTarget(target)
	if norm == "" {
		return protocol.AppUpdateRelease{}, false
	}
	p.mu.RLock()
	rel, ok := p.byTarget[norm]
	p.mu.RUnlock()
	return rel, ok
}

func (p *compositeUpdateProvider) ReadChunk(
	ctx context.Context,
	target string,
	releaseID string,
	offset int64,
	maxBytes int,
) (protocol.AppUpdateChunkResult, error) {
	p.mu.RLock()
	loaded := p.loaded
	owner := p.releaseOwner[releaseOwnerKey(target, releaseID)]
	remote := p.remote
	p.mu.RUnlock()

	if !loaded {
		if _, _, _, err := p.Reload(ctx); err != nil {
			return protocol.AppUpdateChunkResult{}, err
		}
		p.mu.RLock()
		owner = p.releaseOwner[releaseOwnerKey(target, releaseID)]
		remote = p.remote
		p.mu.RUnlock()
	}

	switch owner {
	case ownerRemote:
		if remote != nil {
			return remote.ReadChunk(ctx, target, releaseID, offset, maxBytes)
		}
	case ownerLocal:
		if p.local != nil {
			return p.local.ReadChunk(ctx, target, releaseID, offset, maxBytes)
		}
	}

	// Fallback if release was served by one of the sub-providers directly.
	if p.local != nil {
		if rel, ok := p.local.GetRelease(target); ok && rel.ReleaseID == strings.TrimSpace(releaseID) {
			return p.local.ReadChunk(ctx, target, releaseID, offset, maxBytes)
		}
	}
	if remote != nil {
		if rel, ok := remote.GetRelease(target); ok && rel.ReleaseID == strings.TrimSpace(releaseID) {
			return remote.ReadChunk(ctx, target, releaseID, offset, maxBytes)
		}
	}
	return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
		protocol.CodeNotFound,
		protocol.ErrUpdateNotAvailable,
		fmt.Sprintf("update release %q for target %q is not available", strings.TrimSpace(releaseID), protocol.NormalizeUpdateTarget(target)),
		map[string]any{"target": protocol.NormalizeUpdateTarget(target), "release_id": strings.TrimSpace(releaseID)},
	)
}
