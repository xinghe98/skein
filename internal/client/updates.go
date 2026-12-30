package client

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/pkg/protocol"
)

// AppUpdateCandidate represents the best newer client release discovered across
// all registered/connected hosts for a specific target platform.
type AppUpdateCandidate struct {
	HostID     string                    `json:"host_id"`
	HostName   string                    `json:"host_name,omitempty"`
	UpdatesDir string                    `json:"updates_dir,omitempty"`
	UpdatesURL string                    `json:"updates_url,omitempty"`
	Release    protocol.AppUpdateRelease `json:"release"`
}

// SelectBestAppUpdate inspects every host snapshot in hosts and chooses the best
// strictly newer release matching target for (currentVersionCode, currentVersionName).
// Ranking matches mobile client parity: higher version_code > higher semver > live/connected host > newer built_at > deterministic host_id.
func SelectBestAppUpdate(
	hosts []HostState,
	target string,
	currentVersionCode int64,
	currentVersionName string,
) (AppUpdateCandidate, bool) {
	wantTarget := protocol.NormalizeUpdateTarget(target)
	if wantTarget == "" {
		return AppUpdateCandidate{}, false
	}

	var (
		found    bool
		bestHost HostState
		bestRel  protocol.AppUpdateRelease
	)
	for _, hs := range hosts {
		for _, rel := range hs.HostedUpdates {
			if protocol.NormalizeUpdateTarget(rel.Target) != wantTarget {
				continue
			}
			if !protocol.IsNewerAppUpdate(currentVersionCode, currentVersionName, rel) {
				continue
			}
			if !found || isAppUpdateCandidateBetter(hs, rel, bestHost, bestRel) {
				found = true
				bestHost = hs
				bestRel = rel
			}
		}
	}
	if !found {
		return AppUpdateCandidate{}, false
	}
	return AppUpdateCandidate{
		HostID:     bestHost.Host.ID,
		HostName:   bestHost.Host.Name,
		UpdatesDir: strings.TrimSpace(bestHost.UpdatesDir),
		UpdatesURL: strings.TrimSpace(bestHost.UpdatesURL),
		Release:    bestRel,
	}, true
}

func isAppUpdateCandidateBetter(
	hostA HostState,
	relA protocol.AppUpdateRelease,
	hostB HostState,
	relB protocol.AppUpdateRelease,
) bool {
	if relA.VersionCode != relB.VersionCode {
		return relA.VersionCode > relB.VersionCode
	}
	if cmp := protocol.CompareUpdateSemver(relA.VersionName, relB.VersionName); cmp != 0 {
		return cmp > 0
	}
	aLive := hostA.Phase == PhaseLive || hostA.Host.Connected
	bLive := hostB.Phase == PhaseLive || hostB.Host.Connected
	if aLive != bLive {
		return aLive
	}
	if !relA.BuiltAt.Equal(relB.BuiltAt) {
		return relA.BuiltAt.After(relB.BuiltAt)
	}
	return hostA.Host.ID < hostB.Host.ID
}

// ShutdownLocalDaemon sends an authenticated loopback-only graceful shutdown request
// to the local skeind recorded in <homeDir>/daemon.json and waits briefly for it to exit.
// Returns nil when no local daemon is running or shutdown completes cleanly.
func ShutdownLocalDaemon(ctx context.Context, homeDir string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	resolvedHome, err := resolveClientHomeDir(homeDir)
	if err != nil {
		return err
	}
	ep, err := config.ReadDaemonEndpoint(resolvedHome)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	healthURL, err := daemonHealthzURL(ep)
	if err != nil {
		return err
	}
	u, err := url.Parse(healthURL)
	if err != nil || !isLoopbackHost(u.Hostname()) {
		return fmt.Errorf("client: refusing shutdown request for non-loopback endpoint %q", healthURL)
	}
	shutdownURL := u.Scheme + "://" + u.Host + "/internal/shutdown"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, shutdownURL, nil)
	if err != nil {
		return err
	}
	if tok := strings.TrimSpace(ep.Token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	httpClient := &http.Client{Timeout: 3 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		// Daemon may already be down; verify via healthz probe.
		if _, probeErr := ProbeLocalDaemon(ctx, resolvedHome); probeErr != nil {
			return nil
		}
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("client: local daemon shutdown returned HTTP %d", resp.StatusCode)
	}

	waitDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(waitDeadline) {
		if _, probeErr := ProbeLocalDaemon(ctx, resolvedHome); probeErr != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(60 * time.Millisecond):
		}
	}
	return nil
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// CheckAppUpdate queries available hosted client builds from hostID, updates
// projected HostState.HostedUpdates and HostState.UpdatesDir, and notifies subscribers.
func (p *Pool) CheckAppUpdate(
	ctx context.Context,
	hostID string,
	params protocol.AppUpdateCheckParams,
) (protocol.AppUpdateCheckResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.AppUpdateCheckResult{}, err
	}

	params.Target = protocol.NormalizeUpdateTarget(params.Target)
	params.Channel = strings.TrimSpace(params.Channel)
	params.CurrentVersionName = strings.TrimSpace(params.CurrentVersionName)

	var res protocol.AppUpdateCheckResult
	if err := conn.Call(ctx, protocol.MethodAppUpdateCheck, params, &res); err != nil {
		return protocol.AppUpdateCheckResult{}, err
	}
	if trimmedHostID != "" {
		res.HostID = trimmedHostID
	}

	updated := false
	p.mu.Lock()
	if e, ok := p.hosts[trimmedHostID]; ok && e.conn == conn {
		if strings.TrimSpace(res.HostName) == "" {
			res.HostName = e.state.Host.Name
		}
		switch {
		case len(res.Releases) > 0:
			e.state.HostedUpdates = cloneAppUpdateReleases(res.Releases)
		case res.Release != nil:
			e.state.HostedUpdates = upsertHostedUpdateRelease(e.state.HostedUpdates, *res.Release)
		case params.Target == "":
			e.state.HostedUpdates = nil
		}
		if dir := strings.TrimSpace(res.UpdatesDir); dir != "" {
			e.state.UpdatesDir = dir
		} else if params.Target == "" {
			e.state.UpdatesDir = ""
		}
		if rawURL := strings.TrimSpace(res.UpdatesURL); rawURL != "" {
			e.state.UpdatesURL = rawURL
		} else if params.Target == "" {
			e.state.UpdatesURL = ""
		}
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
	return res, nil
}

// RefreshAppUpdates forces hostID to rescan its updates manifest directory, updates
// projected HostState.HostedUpdates and HostState.UpdatesDir, and notifies subscribers.
func (p *Pool) RefreshAppUpdates(
	ctx context.Context,
	hostID string,
) (protocol.AppUpdateCheckResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.AppUpdateCheckResult{}, err
	}

	var res protocol.AppUpdateCheckResult
	if err := conn.Call(ctx, protocol.MethodAppUpdateRefresh, map[string]any{}, &res); err != nil {
		return protocol.AppUpdateCheckResult{}, err
	}
	if trimmedHostID != "" {
		res.HostID = trimmedHostID
	}

	updated := false
	p.mu.Lock()
	if e, ok := p.hosts[trimmedHostID]; ok && e.conn == conn {
		if strings.TrimSpace(res.HostName) == "" {
			res.HostName = e.state.Host.Name
		}
		if len(res.Releases) > 0 {
			e.state.HostedUpdates = cloneAppUpdateReleases(res.Releases)
		} else if res.Release != nil {
			e.state.HostedUpdates = []protocol.AppUpdateRelease{*res.Release}
		} else {
			e.state.HostedUpdates = nil
		}
		e.state.UpdatesDir = strings.TrimSpace(res.UpdatesDir)
		e.state.UpdatesURL = strings.TrimSpace(res.UpdatesURL)
		updated = true
	}
	p.mu.Unlock()
	if updated {
		p.notifySubscribers()
	}
	return res, nil
}

// ReadAppUpdateChunk fetches one bounded base64-encoded chunk of a hosted update artifact.
func (p *Pool) ReadAppUpdateChunk(
	ctx context.Context,
	hostID string,
	params protocol.AppUpdateChunkParams,
) (protocol.AppUpdateChunkResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	params.Target = protocol.NormalizeUpdateTarget(params.Target)
	params.ReleaseID = strings.TrimSpace(params.ReleaseID)
	if params.Target == "" || params.ReleaseID == "" {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"target and release_id must not be empty",
			nil,
		)
	}
	if params.Offset < 0 {
		return protocol.AppUpdateChunkResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"offset must be non-negative",
			map[string]any{"offset": params.Offset},
		)
	}
	params.MaxBytes = protocol.ClampUpdateChunkSize(params.MaxBytes)

	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.AppUpdateChunkResult{}, err
	}

	var res protocol.AppUpdateChunkResult
	if err := conn.Call(ctx, protocol.MethodAppUpdateChunk, params, &res); err != nil {
		return protocol.AppUpdateChunkResult{}, err
	}
	return res, nil
}

// DownloadAppUpdate streams a hosted update package directly to disk in 512 KiB chunks,
// verifying exact byte length and SHA-256 digest before atomically promoting `.part` into
// the final destination file and pruning stale `.apk`/`.part` artifacts in the same folder.
func (p *Pool) DownloadAppUpdate(
	ctx context.Context,
	hostID, target, releaseID, destPath string,
	onProgress func(protocol.AppUpdateDownloadState),
) (protocol.AppUpdateDownloadState, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	trimmedHostID := strings.TrimSpace(hostID)
	normTarget := protocol.NormalizeUpdateTarget(target)
	wantReleaseID := strings.TrimSpace(releaseID)
	rawDest := strings.TrimSpace(destPath)

	state := protocol.AppUpdateDownloadState{
		HostID:    trimmedHostID,
		Target:    normTarget,
		ReleaseID: wantReleaseID,
		Phase:     protocol.UpdateDownloadPhaseDownloading,
		UpdatedAt: time.Now().UTC(),
	}

	emit := func(st protocol.AppUpdateDownloadState) {
		if onProgress != nil {
			onProgress(st)
		}
	}

	failState := func(err error) (protocol.AppUpdateDownloadState, error) {
		state.Phase = protocol.UpdateDownloadPhaseFailed
		state.ErrorCode = extractUpdateErrorCode(err)
		state.ErrorMessage = err.Error()
		state.UpdatedAt = time.Now().UTC()
		emit(state)
		return state, err
	}

	cancelState := func(err error) (protocol.AppUpdateDownloadState, error) {
		if err == nil {
			err = context.Canceled
		}
		state.Phase = protocol.UpdateDownloadPhaseCancelled
		state.ErrorCode = ""
		state.ErrorMessage = ""
		state.UpdatedAt = time.Now().UTC()
		emit(state)
		return state, err
	}

	if trimmedHostID == "" || normTarget == "" || rawDest == "" {
		return failState(protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"host_id, target, and dest_path must not be empty",
			nil,
		))
	}
	if err := ctx.Err(); err != nil {
		return cancelState(err)
	}

	// Step 1: Resolve target release metadata via app.update_check.
	checkRes, err := p.CheckAppUpdate(ctx, trimmedHostID, protocol.AppUpdateCheckParams{
		Target: normTarget,
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return cancelState(ctxOrErr(ctx, err))
		}
		return failState(err)
	}
	if checkRes.Release == nil {
		return failState(protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("no update release available for target %q", normTarget),
			map[string]any{"target": normTarget},
		))
	}

	rel := *checkRes.Release
	resolvedReleaseID := strings.TrimSpace(rel.ReleaseID)
	if resolvedReleaseID == "" {
		return failState(protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrUpdateInvalidManifest,
			"update release_id must not be empty",
			map[string]any{"target": normTarget},
		))
	}
	if wantReleaseID != "" && resolvedReleaseID != wantReleaseID {
		return failState(protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrUpdateNotAvailable,
			fmt.Sprintf("requested release_id %q does not match hosted release %q", wantReleaseID, resolvedReleaseID),
			map[string]any{
				"target":               normTarget,
				"requested_release_id": wantReleaseID,
				"hosted_release_id":    resolvedReleaseID,
			},
		))
	}
	if rel.SizeBytes <= 0 || rel.SizeBytes > protocol.MaxUpdatePackageBytes {
		return failState(protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrUpdateInvalidManifest,
			fmt.Sprintf("update size_bytes %d is out of bounds", rel.SizeBytes),
			map[string]any{"size_bytes": rel.SizeBytes},
		))
	}
	expectedSHA256, ok := protocol.NormalizeSHA256Hex(rel.SHA256)
	if !ok {
		return failState(protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrUpdateInvalidManifest,
			"update release sha256 must be a valid 64-hex digest",
			map[string]any{"release_id": resolvedReleaseID},
		))
	}

	state.ReleaseID = resolvedReleaseID
	state.VersionName = rel.VersionName
	state.VersionCode = rel.VersionCode
	state.TotalBytes = rel.SizeBytes
	state.SHA256 = expectedSHA256

	// Step 2: Resolve final destination file path and ensure parent directory exists.
	finalPath, err := resolveUpdateDestPath(rawDest, rel.FileName)
	if err != nil {
		return failState(err)
	}

	// Step 3: Cache hit check — skip transfer if verified package is already on disk.
	if info, statErr := os.Stat(finalPath); statErr == nil && !info.IsDir() && info.Size() == rel.SizeBytes {
		if existingDigest, hashErr := hashFileSHA256(finalPath); hashErr == nil && existingDigest == expectedSHA256 {
			state.Phase = protocol.UpdateDownloadPhaseReady
			state.DownloadedBytes = rel.SizeBytes
			state.TotalBytes = rel.SizeBytes
			state.LocalPath = finalPath
			state.SHA256 = expectedSHA256
			state.ErrorCode = ""
			state.ErrorMessage = ""
			state.UpdatedAt = time.Now().UTC()
			emit(state)
			return state, nil
		}
	}

	// Step 4: Stream chunks directly into `<finalPath>.part` + incremental SHA-256.
	partPath := finalPath + ".part"
	partFile, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return failState(err)
	}
	defer func() {
		if partFile != nil {
			_ = partFile.Close()
		}
	}()
	cleanupPart := func() {
		if partFile != nil {
			_ = partFile.Close()
			partFile = nil
		}
		_ = os.Remove(partPath)
	}

	state.Phase = protocol.UpdateDownloadPhaseDownloading
	state.DownloadedBytes = 0
	state.UpdatedAt = time.Now().UTC()
	emit(state)

	hasher := sha256.New()
	var written int64

	for {
		if err := ctx.Err(); err != nil {
			cleanupPart()
			return cancelState(err)
		}

		chunk, err := p.ReadAppUpdateChunk(ctx, trimmedHostID, protocol.AppUpdateChunkParams{
			Target:    normTarget,
			ReleaseID: resolvedReleaseID,
			Offset:    written,
			MaxBytes:  protocol.DefaultUpdateChunkBytes,
		})
		if err != nil {
			cleanupPart()
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return cancelState(ctxOrErr(ctx, err))
			}
			return failState(err)
		}
		if err := ctx.Err(); err != nil {
			cleanupPart()
			return cancelState(err)
		}

		var decoded []byte
		if chunk.DataBase64 != "" {
			decoded, err = base64.StdEncoding.DecodeString(chunk.DataBase64)
			if err != nil {
				cleanupPart()
				return failState(protocol.NewRPCError(
					protocol.CodeInternalError,
					protocol.ErrInternal,
					fmt.Sprintf("decode update chunk at offset %d: %v", written, err),
					map[string]any{"offset": written},
				))
			}
		}

		if len(decoded) == 0 {
			if chunk.EOF {
				break
			}
			cleanupPart()
			return failState(protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				fmt.Sprintf("server returned empty non-EOF update chunk at offset %d", written),
				map[string]any{"offset": written},
			))
		}

		if written+int64(len(decoded)) > rel.SizeBytes {
			cleanupPart()
			return failState(protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrUpdateChecksumMismatch,
				fmt.Sprintf("update stream exceeded declared size %d bytes", rel.SizeBytes),
				map[string]any{
					"expected_bytes": rel.SizeBytes,
					"received_bytes": written + int64(len(decoded)),
				},
			))
		}

		if _, err := partFile.Write(decoded); err != nil {
			cleanupPart()
			return failState(err)
		}
		_, _ = hasher.Write(decoded)
		written += int64(len(decoded))

		state.Phase = protocol.UpdateDownloadPhaseDownloading
		state.DownloadedBytes = written
		state.UpdatedAt = time.Now().UTC()
		emit(state)

		if chunk.EOF {
			break
		}
	}

	// Step 5: Sync, close, and verify exact byte count and SHA-256 digest.
	state.Phase = protocol.UpdateDownloadPhaseVerifying
	state.DownloadedBytes = written
	state.UpdatedAt = time.Now().UTC()
	emit(state)

	if err := partFile.Sync(); err != nil {
		cleanupPart()
		return failState(err)
	}
	if err := partFile.Close(); err != nil {
		partFile = nil
		_ = os.Remove(partPath)
		return failState(err)
	}
	partFile = nil

	if err := ctx.Err(); err != nil {
		_ = os.Remove(partPath)
		return cancelState(err)
	}

	gotSHA256 := hex.EncodeToString(hasher.Sum(nil))
	if written != rel.SizeBytes || gotSHA256 != expectedSHA256 {
		_ = os.Remove(partPath)
		return failState(protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrUpdateChecksumMismatch,
			fmt.Sprintf("update package verification failed (size=%d/%d, sha256=%s, expected=%s)", written, rel.SizeBytes, gotSHA256, expectedSHA256),
			map[string]any{
				"expected_bytes":  rel.SizeBytes,
				"actual_bytes":    written,
				"expected_sha256": expectedSHA256,
				"actual_sha256":   gotSHA256,
			},
		))
	}

	// Step 6: Atomically promote `.part` to final destination path and prune stale artifacts.
	if err := os.Rename(partPath, finalPath); err != nil {
		if removeErr := os.Remove(finalPath); removeErr == nil || os.IsNotExist(removeErr) {
			err = os.Rename(partPath, finalPath)
		}
		if err != nil {
			_ = os.Remove(partPath)
			return failState(err)
		}
	}
	cleanupStaleUpdateFiles(filepath.Dir(finalPath), filepath.Base(finalPath))

	// Step 7: Emit ready state and return.
	state.Phase = protocol.UpdateDownloadPhaseReady
	state.DownloadedBytes = rel.SizeBytes
	state.TotalBytes = rel.SizeBytes
	state.LocalPath = finalPath
	state.SHA256 = expectedSHA256
	state.ErrorCode = ""
	state.ErrorMessage = ""
	state.UpdatedAt = time.Now().UTC()
	emit(state)
	return state, nil
}

func upsertHostedUpdateRelease(existing []protocol.AppUpdateRelease, incoming protocol.AppUpdateRelease) []protocol.AppUpdateRelease {
	targetKey := protocol.NormalizeUpdateTarget(incoming.Target)
	out := make([]protocol.AppUpdateRelease, len(existing))
	copy(out, existing)
	for i := range out {
		if protocol.NormalizeUpdateTarget(out[i].Target) == targetKey {
			out[i] = incoming
			return out
		}
	}
	return append(out, incoming)
}

func resolveUpdateDestPath(rawDest, relFileName string) (string, error) {
	isDir := strings.HasSuffix(rawDest, "/") || strings.HasSuffix(rawDest, `\`)
	if !isDir {
		if info, err := os.Stat(rawDest); err == nil && info.IsDir() {
			isDir = true
		}
	}
	if isDir {
		safeName, ok := protocol.SanitizeUpdateFileName(relFileName)
		if !ok {
			return "", protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrUpdateInvalidManifest,
				fmt.Sprintf("unsafe update file_name %q", relFileName),
				map[string]any{"file_name": relFileName},
			)
		}
		dir := filepath.Clean(rawDest)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		return filepath.Join(dir, safeName), nil
	}

	finalPath := filepath.Clean(rawDest)
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		return "", err
	}
	return finalPath, nil
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cleanupStaleUpdateFiles(dir, keepName string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == keepName || (runtime.GOOS == "windows" && strings.EqualFold(name, keepName)) {
			continue
		}
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, ".apk") ||
			strings.HasSuffix(lower, ".zip") ||
			strings.HasSuffix(lower, ".tar.gz") ||
			strings.HasSuffix(lower, ".tgz") ||
			strings.HasSuffix(lower, ".part") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func extractUpdateErrorCode(err error) string {
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.ErrorCode != "" {
		return string(rpcErr.ErrorCode)
	}
	return string(protocol.ErrInternal)
}

func ctxOrErr(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
