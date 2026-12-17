package client_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type updateMockServer struct {
	mu          sync.Mutex
	token       string
	updatesDir  string
	releases    []protocol.AppUpdateRelease
	packages    map[string][]byte // releaseID -> raw bytes
	chunkLimit  int
	checkErr    *protocol.RPCError
	checkOmitAll bool // when targeted check runs, only return Release (empty Releases)
	corruptChunk int  // 1-based chunk index to flip a byte in
	emptyNonEOF  bool
	oversizeResp bool

	chunkHook func(callIdx int, p protocol.AppUpdateChunkParams)

	chunkCalls   atomic.Int64
	checkCalls   atomic.Int64
	refreshCalls atomic.Int64

	subsMu      sync.Mutex
	subscribers []transport.Stream
}

func newUpdateMockServer(token, updatesDir string) *updateMockServer {
	return &updateMockServer{
		token:      token,
		updatesDir: updatesDir,
		packages:   make(map[string][]byte),
	}
}

func (m *updateMockServer) setRelease(rel protocol.AppUpdateRelease, payload []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	replaced := false
	for i := range m.releases {
		if protocol.NormalizeUpdateTarget(m.releases[i].Target) == protocol.NormalizeUpdateTarget(rel.Target) {
			m.releases[i] = rel
			replaced = true
			break
		}
	}
	if !replaced {
		m.releases = append(m.releases, rel)
	}
	if payload != nil {
		m.packages[rel.ReleaseID] = payload
	}
}

func (m *updateMockServer) broadcastNotification(method string, params any) {
	notif, err := protocol.NewNotification(method, params)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	m.subsMu.Lock()
	subs := append([]transport.Stream(nil), m.subscribers...)
	m.subsMu.Unlock()
	for _, s := range subs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.WriteFrame(ctx, raw)
		cancel()
	}
}

func (m *updateMockServer) startHTTP(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(c, protocol.TransportLocal, nil)
		defer stream.Close()
		m.serveStream(r.Context(), stream)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func (m *updateMockServer) serveStream(ctx context.Context, stream transport.Stream) {
	defer func() {
		m.subsMu.Lock()
		for i, s := range m.subscribers {
			if s == stream {
				m.subscribers = append(m.subscribers[:i], m.subscribers[i+1:]...)
				break
			}
		}
		m.subsMu.Unlock()
	}()

	for {
		raw, err := stream.ReadFrame(ctx)
		if err != nil {
			return
		}
		var req protocol.Request
		if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil || req.ID.IsZero() {
			continue
		}
		res, rpcErr := m.dispatch(stream, req.Method, req.Params)
		var resp *protocol.Response
		if rpcErr != nil {
			resp = protocol.NewErrorResponse(*req.ID, rpcErr)
		} else {
			resp, _ = protocol.NewResponse(*req.ID, res)
		}
		out, _ := json.Marshal(resp)
		if err := stream.WriteFrame(ctx, out); err != nil {
			return
		}
	}
}

func (m *updateMockServer) dispatch(stream transport.Stream, method string, params json.RawMessage) (any, *protocol.RPCError) {
	switch method {
	case protocol.MethodAuthHandshake:
		return protocol.AuthHandshakeResponse{
			HostID:        "local",
			HostName:      "update-host",
			DaemonVersion: "0.3.0",
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    0,
			ZeroTelemetry: true,
		}, nil
	case protocol.MethodEventsReplay:
		return protocol.ReplayEventsResult{CurrentSeq: 0}, nil
	case protocol.MethodEventsSubscribe:
		m.subsMu.Lock()
		m.subscribers = append(m.subscribers, stream)
		m.subsMu.Unlock()
		return map[string]any{"ok": true}, nil
	case protocol.MethodProjectList:
		return map[string]any{"projects": []protocol.Project{}}, nil
	case protocol.MethodSessionList:
		return map[string]any{"sessions": []protocol.Session{}}, nil
	case protocol.MethodApprovalList:
		return map[string]any{"approvals": []protocol.ApprovalRequest{}}, nil

	case protocol.MethodAppUpdateCheck:
		m.checkCalls.Add(1)
		var p protocol.AppUpdateCheckParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		errOverride := m.checkErr
		releases := append([]protocol.AppUpdateRelease(nil), m.releases...)
		dir := m.updatesDir
		omitAll := m.checkOmitAll
		m.mu.Unlock()
		if errOverride != nil {
			return nil, errOverride
		}
		res := protocol.AppUpdateCheckResult{
			HostID:     "local",
			HostName:   "update-host",
			Source:     protocol.UpdateSourceDaemon,
			UpdatesDir: dir,
			CheckedAt:  time.Now().UTC(),
		}
		target := protocol.NormalizeUpdateTarget(p.Target)
		if target == "" {
			res.Releases = releases
			res.Available = len(releases) > 0
			return res, nil
		}
		if !omitAll {
			res.Releases = releases
		}
		for i := range releases {
			if protocol.NormalizeUpdateTarget(releases[i].Target) == target {
				relCopy := releases[i]
				res.Release = &relCopy
				res.Available = protocol.IsNewerAppUpdate(p.CurrentVersionCode, p.CurrentVersionName, relCopy)
				break
			}
		}
		return res, nil

	case protocol.MethodAppUpdateRefresh:
		m.refreshCalls.Add(1)
		m.mu.Lock()
		releases := append([]protocol.AppUpdateRelease(nil), m.releases...)
		dir := m.updatesDir
		m.mu.Unlock()
		return protocol.AppUpdateCheckResult{
			HostID:     "local",
			HostName:   "update-host",
			Source:     protocol.UpdateSourceDaemon,
			Available:  len(releases) > 0,
			Releases:   releases,
			UpdatesDir: dir,
			CheckedAt:  time.Now().UTC(),
		}, nil

	case protocol.MethodAppUpdateChunk:
		callIdx := int(m.chunkCalls.Add(1))
		var p protocol.AppUpdateChunkParams
		_ = json.Unmarshal(params, &p)

		m.mu.Lock()
		hook := m.chunkHook
		data, ok := m.packages[p.ReleaseID]
		chunkLimit := m.chunkLimit
		corruptIdx := m.corruptChunk
		emptyNonEOF := m.emptyNonEOF
		oversize := m.oversizeResp
		m.mu.Unlock()

		if hook != nil {
			hook(callIdx, p)
		}
		if !ok {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, "release not found", nil)
		}
		if emptyNonEOF {
			return protocol.AppUpdateChunkResult{
				Target:     p.Target,
				ReleaseID:  p.ReleaseID,
				Offset:     p.Offset,
				TotalBytes: int64(len(data)),
				DataBase64: "",
				EOF:        false,
			}, nil
		}

		total := int64(len(data))
		start := p.Offset
		if start < 0 {
			start = 0
		}
		if start > total {
			start = total
		}
		limit := int64(p.MaxBytes)
		if limit <= 0 {
			limit = protocol.DefaultUpdateChunkBytes
		}
		if chunkLimit > 0 && int64(chunkLimit) < limit {
			limit = int64(chunkLimit)
		}
		end := start + limit
		if end > total {
			end = total
		}
		slice := append([]byte(nil), data[start:end]...)
		if oversize {
			slice = append(slice, bytes.Repeat([]byte("X"), 64)...)
		}
		if corruptIdx > 0 && callIdx == corruptIdx && len(slice) > 0 {
			slice[0] ^= 0xff
		}
		sum := sha256.Sum256(data)
		return protocol.AppUpdateChunkResult{
			Target:     p.Target,
			ReleaseID:  p.ReleaseID,
			Offset:     start,
			TotalBytes: total,
			DataBase64: base64.StdEncoding.EncodeToString(slice),
			EOF:        end >= total,
			SHA256:     hex.EncodeToString(sum[:]),
		}, nil

	default:
		return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, method, nil)
	}
}

func makeSyntheticRelease(target, releaseID, versionName string, versionCode int64, fileName string, payload []byte) protocol.AppUpdateRelease {
	sum := sha256.Sum256(payload)
	return protocol.AppUpdateRelease{
		Target:      target,
		Channel:     protocol.UpdateChannelRelease,
		ReleaseID:   releaseID,
		VersionName: versionName,
		VersionCode: versionCode,
		FileName:    fileName,
		SizeBytes:   int64(len(payload)),
		SHA256:      hex.EncodeToString(sum[:]),
		Source:      protocol.UpdateSourceDaemon,
		BuiltAt:     time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC),
	}
}

func TestPoolUpdatesNotificationHydrationAndRPCs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const (
		hostID = "host-upd"
		token  = "upd-token"
	)

	apkBytes := bytes.Repeat([]byte("ANDROID-APK-DATA"), 128)
	relV1 := makeSyntheticRelease(protocol.UpdateTargetAndroid, "rel-v1", "0.2.0", 20, "skein-0.2.0.apk", apkBytes)
	relIOS := makeSyntheticRelease(protocol.UpdateTargetIOS, "rel-ios-1", "0.2.0", 20, "skein-0.2.0.ipa", []byte("ios-ipa"))

	mock := newUpdateMockServer(token, "/srv/skein/updates")
	mock.setRelease(relV1, apkBytes)
	mock.setRelease(relIOS, []byte("ios-ipa"))
	wsURL := mock.startHTTP(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "update-host",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. HydrateHostWorkspace populates HostedUpdates & UpdatesDir automatically.
	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}
	hs, ok := pool.Snapshot().HostByID(hostID)
	if !ok {
		t.Fatal("expected host in snapshot")
	}
	if hs.UpdatesDir != "/srv/skein/updates" || len(hs.HostedUpdates) != 2 {
		t.Fatalf("unexpected hydrated host updates: dir=%q releases=%+v", hs.UpdatesDir, hs.HostedUpdates)
	}

	// Verify deep copy isolation on Snapshot().Hosts[].HostedUpdates.
	hs.HostedUpdates[0].VersionName = "mutated"
	hs2, _ := pool.Snapshot().HostByID(hostID)
	if hs2.HostedUpdates[0].VersionName == "mutated" {
		t.Fatal("HostedUpdates slice was aliased across snapshots")
	}

	// 2. Older daemon returning MethodNotFound during HydrateHostWorkspace degrades gracefully.
	mock.mu.Lock()
	mock.checkErr = protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, protocol.MethodAppUpdateCheck, nil)
	mock.mu.Unlock()
	if err := pool.HydrateHostWorkspace(ctx, hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace must ignore MethodNotFound on app.update_check, got: %v", err)
	}
	mock.mu.Lock()
	mock.checkErr = nil
	mock.mu.Unlock()

	// 3. Targeted CheckAppUpdate with release-only payload updates matching target while preserving other targets.
	relV2 := makeSyntheticRelease(protocol.UpdateTargetAndroid, "rel-v2", "0.3.0", 30, "skein-0.3.0.apk", apkBytes)
	mock.mu.Lock()
	mock.checkOmitAll = true
	mock.mu.Unlock()
	mock.setRelease(relV2, apkBytes)

	checkRes, err := pool.CheckAppUpdate(ctx, hostID, protocol.AppUpdateCheckParams{
		Target:             protocol.UpdateTargetAndroid,
		CurrentVersionCode: 20,
		CurrentVersionName: "0.2.0",
	})
	if err != nil {
		t.Fatalf("CheckAppUpdate(targeted): %v", err)
	}
	if !checkRes.Available || checkRes.Release == nil || checkRes.Release.ReleaseID != "rel-v2" || checkRes.HostID != hostID {
		t.Fatalf("unexpected targeted check result: %+v", checkRes)
	}
	hs3, _ := pool.HostState(hostID)
	if len(hs3.HostedUpdates) != 2 {
		t.Fatalf("expected both android & ios releases preserved, got %+v", hs3.HostedUpdates)
	}
	foundV2 := false
	for _, r := range hs3.HostedUpdates {
		if r.Target == protocol.UpdateTargetAndroid && r.ReleaseID == "rel-v2" {
			foundV2 = true
		}
	}
	if !foundV2 {
		t.Fatalf("expected android release updated to rel-v2, got %+v", hs3.HostedUpdates)
	}

	// 4. NotifyAppUpdateAvailable updates HostedUpdates + UpdatesDir and triggers subscribers immediately.
	subCh := make(chan struct{}, 8)
	unsub := pool.Subscribe(func() {
		select {
		case subCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	relV3 := makeSyntheticRelease(protocol.UpdateTargetAndroid, "rel-v3", "0.4.0", 40, "skein-0.4.0.apk", apkBytes)
	mock.broadcastNotification(protocol.NotifyAppUpdateAvailable, protocol.AppUpdateAvailablePayload{
		HostID:     "local",
		HostName:   "update-host",
		Source:     protocol.UpdateSourceDaemon,
		Releases:   []protocol.AppUpdateRelease{relV3},
		UpdatesDir: "/srv/skein/updates-v3",
		UpdatedAt:  time.Now().UTC(),
	})

	deadline := time.After(3 * time.Second)
	for {
		snap := pool.Snapshot()
		cur, _ := snap.HostByID(hostID)
		if cur.UpdatesDir == "/srv/skein/updates-v3" && len(cur.HostedUpdates) == 1 && cur.HostedUpdates[0].ReleaseID == "rel-v3" {
			break
		}
		select {
		case <-subCh:
		case <-deadline:
			t.Fatalf("timed out waiting for NotifyAppUpdateAvailable; got dir=%q releases=%+v", cur.UpdatesDir, cur.HostedUpdates)
		}
	}

	// 5. RefreshAppUpdates pulls fresh list and updates HostState.
	mock.mu.Lock()
	mock.updatesDir = "/srv/skein/updates-refreshed"
	mock.releases = []protocol.AppUpdateRelease{relV2}
	mock.mu.Unlock()
	refRes, err := pool.RefreshAppUpdates(ctx, hostID)
	if err != nil {
		t.Fatalf("RefreshAppUpdates: %v", err)
	}
	if refRes.UpdatesDir != "/srv/skein/updates-refreshed" || len(refRes.Releases) != 1 || refRes.Releases[0].ReleaseID != "rel-v2" {
		t.Fatalf("unexpected RefreshAppUpdates result: %+v", refRes)
	}
	hs4, _ := pool.HostState(hostID)
	if hs4.UpdatesDir != "/srv/skein/updates-refreshed" || len(hs4.HostedUpdates) != 1 || hs4.HostedUpdates[0].ReleaseID != "rel-v2" {
		t.Fatalf("HostState not updated by RefreshAppUpdates: %+v", hs4)
	}

	// 6. Full CheckAppUpdate returning empty releases clears HostedUpdates.
	mock.mu.Lock()
	mock.releases = nil
	mock.updatesDir = ""
	mock.mu.Unlock()
	if _, err := pool.CheckAppUpdate(ctx, hostID, protocol.AppUpdateCheckParams{}); err != nil {
		t.Fatalf("CheckAppUpdate(empty): %v", err)
	}
	hs5, _ := pool.HostState(hostID)
	if len(hs5.HostedUpdates) != 0 || hs5.UpdatesDir != "" {
		t.Fatalf("expected HostedUpdates and UpdatesDir cleared on empty full check, got %+v", hs5)
	}
}

func TestDownloadAppUpdateStreamingCacheVerifyCancelAndCleanup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	const (
		hostID = "host-dl"
		token  = "dl-token"
	)

	// Build a multi-chunk payload spanning 3 real 512 KiB chunks (> 1 MiB).
	payloadLen := 2*protocol.DefaultUpdateChunkBytes + 12345
	payload := make([]byte, payloadLen)
	for i := range payload {
		payload[i] = byte((i*31 + 17) & 0xff)
	}
	rel := makeSyntheticRelease(protocol.UpdateTargetAndroid, "rel-apk-100", "1.2.3", 10203, "skein-1.2.3.apk", payload)

	mock := newUpdateMockServer(token, "/srv/updates")
	mock.setRelease(rel, payload)
	wsURL := mock.startHTTP(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "dl-host",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Seed stale `.apk`, stale `.part`, and an unrelated non-update file in destDir.
	destDir := t.TempDir()
	staleAPK := filepath.Join(destDir, "skein-old.apk")
	stalePart := filepath.Join(destDir, "skein-aborted.apk.part")
	keepNote := filepath.Join(destDir, "readme.txt")
	if err := os.WriteFile(staleAPK, []byte("old-apk"), 0o600); err != nil {
		t.Fatalf("seed stale apk: %v", err)
	}
	if err := os.WriteFile(stalePart, []byte("old-part"), 0o600); err != nil {
		t.Fatalf("seed stale part: %v", err)
	}
	if err := os.WriteFile(keepNote, []byte("keep-me"), 0o600); err != nil {
		t.Fatalf("seed keep note: %v", err)
	}

	// 1. Multi-chunk streaming download to directory target.
	var states []protocol.AppUpdateDownloadState
	st, err := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetAndroid, "", destDir, func(s protocol.AppUpdateDownloadState) {
		states = append(states, s)
	})
	if err != nil {
		t.Fatalf("DownloadAppUpdate: %v", err)
	}
	expectedFinalPath := filepath.Join(destDir, "skein-1.2.3.apk")
	if st.Phase != protocol.UpdateDownloadPhaseReady ||
		st.LocalPath != expectedFinalPath ||
		st.DownloadedBytes != int64(payloadLen) ||
		st.TotalBytes != int64(payloadLen) ||
		st.SHA256 != rel.SHA256 ||
		st.ReleaseID != rel.ReleaseID {
		t.Fatalf("unexpected final download state: %+v", st)
	}
	if gotCalls := mock.chunkCalls.Load(); gotCalls != 3 {
		t.Fatalf("expected 3 chunk RPCs for %d bytes, got %d", payloadLen, gotCalls)
	}

	// Verify progress phases: downloading (monotonically increasing) -> verifying -> ready.
	var sawDownloading, sawVerifying, sawReady bool
	var prevBytes int64
	for _, s := range states {
		if s.DownloadedBytes < prevBytes {
			t.Fatalf("downloaded_bytes regressed from %d to %d", prevBytes, s.DownloadedBytes)
		}
		prevBytes = s.DownloadedBytes
		switch s.Phase {
		case protocol.UpdateDownloadPhaseDownloading:
			sawDownloading = true
		case protocol.UpdateDownloadPhaseVerifying:
			sawVerifying = true
		case protocol.UpdateDownloadPhaseReady:
			sawReady = true
		}
	}
	if !sawDownloading || !sawVerifying || !sawReady {
		t.Fatalf("expected downloading/verifying/ready transitions, saw dl=%v verify=%v ready=%v", sawDownloading, sawVerifying, sawReady)
	}

	// Verify exact file bytes on disk.
	gotBytes, err := os.ReadFile(expectedFinalPath)
	if err != nil {
		t.Fatalf("ReadFile final apk: %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("downloaded APK bytes mismatch (got %d bytes, want %d)", len(gotBytes), len(payload))
	}

	// Verify stale `.apk` and `.part` were cleaned up, while unrelated file remained.
	if _, err := os.Stat(staleAPK); !os.IsNotExist(err) {
		t.Fatalf("expected stale APK %s removed, stat err=%v", staleAPK, err)
	}
	if _, err := os.Stat(stalePart); !os.IsNotExist(err) {
		t.Fatalf("expected stale part %s removed, stat err=%v", stalePart, err)
	}
	if _, err := os.Stat(expectedFinalPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected active .part removed after rename, stat err=%v", err)
	}
	if _, err := os.Stat(keepNote); err != nil {
		t.Fatalf("expected unrelated file %s preserved, err=%v", keepNote, err)
	}

	// 2. Cache hit on second call skips all chunk RPCs and returns Ready immediately.
	chunksBefore := mock.chunkCalls.Load()
	var cacheStates []protocol.AppUpdateDownloadState
	cachedSt, err := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, destDir, func(s protocol.AppUpdateDownloadState) {
		cacheStates = append(cacheStates, s)
	})
	if err != nil {
		t.Fatalf("DownloadAppUpdate(cache hit): %v", err)
	}
	if cachedSt.Phase != protocol.UpdateDownloadPhaseReady || cachedSt.LocalPath != expectedFinalPath {
		t.Fatalf("unexpected cache-hit state: %+v", cachedSt)
	}
	if mock.chunkCalls.Load() != chunksBefore {
		t.Fatalf("expected 0 chunk RPCs on cache hit, got delta %d", mock.chunkCalls.Load()-chunksBefore)
	}
	if len(cacheStates) != 1 || cacheStates[0].Phase != protocol.UpdateDownloadPhaseReady {
		t.Fatalf("expected single ready callback on cache hit, got %+v", cacheStates)
	}

	// 3. Checksum mismatch deletes `.part` and returns ErrUpdateChecksumMismatch.
	mismatchPath := filepath.Join(t.TempDir(), "corrupt.apk")
	mock.mu.Lock()
	mock.corruptChunk = int(mock.chunkCalls.Load()) + 2 // corrupt second chunk of this download
	mock.mu.Unlock()
	badSt, badErr := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, mismatchPath, nil)
	mock.mu.Lock()
	mock.corruptChunk = 0
	mock.mu.Unlock()
	if !protocol.IsErrorCode(badErr, protocol.ErrUpdateChecksumMismatch) {
		t.Fatalf("expected ErrUpdateChecksumMismatch, got err=%v state=%+v", badErr, badSt)
	}
	if badSt.Phase != protocol.UpdateDownloadPhaseFailed || badSt.ErrorCode != string(protocol.ErrUpdateChecksumMismatch) {
		t.Fatalf("unexpected failed state on checksum mismatch: %+v", badSt)
	}
	if _, err := os.Stat(mismatchPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part deleted after checksum mismatch, stat err=%v", err)
	}
	if _, err := os.Stat(mismatchPath); !os.IsNotExist(err) {
		t.Fatalf("expected final file absent after checksum mismatch, stat err=%v", err)
	}

	// 4. Cancellation mid-download deletes `.part`, emits cancelled, and returns context.Canceled.
	cancelPath := filepath.Join(t.TempDir(), "cancelled.apk")
	dlCtx, dlCancel := context.WithCancel(ctx)
	var cancelCount atomic.Int32
	mock.mu.Lock()
	mock.chunkLimit = 64 * 1024
	mock.chunkHook = func(_ int, _ protocol.AppUpdateChunkParams) {
		if cancelCount.Add(1) == 2 {
			dlCancel()
		}
	}
	mock.mu.Unlock()
	cancelSt, cancelErr := pool.DownloadAppUpdate(dlCtx, hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, cancelPath, nil)
	mock.mu.Lock()
	mock.chunkHook = nil
	mock.chunkLimit = 0
	mock.mu.Unlock()
	if !errors.Is(cancelErr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", cancelErr)
	}
	if cancelSt.Phase != protocol.UpdateDownloadPhaseCancelled {
		t.Fatalf("expected cancelled download phase, got %+v", cancelSt)
	}
	if _, err := os.Stat(cancelPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part removed after cancellation, stat err=%v", err)
	}

	// 5. Empty non-EOF chunk fails fast and deletes `.part`.
	emptyPath := filepath.Join(t.TempDir(), "empty-non-eof.apk")
	mock.mu.Lock()
	mock.emptyNonEOF = true
	mock.mu.Unlock()
	emptySt, emptyErr := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, emptyPath, nil)
	mock.mu.Lock()
	mock.emptyNonEOF = false
	mock.mu.Unlock()
	if emptyErr == nil || emptySt.Phase != protocol.UpdateDownloadPhaseFailed {
		t.Fatalf("expected failure on empty non-EOF chunk, got err=%v state=%+v", emptyErr, emptySt)
	}
	if _, err := os.Stat(emptyPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part deleted after empty non-EOF failure, stat err=%v", err)
	}

	// 6. Oversized chunk exceeding declared SizeBytes fails fast with ErrUpdateChecksumMismatch.
	overPath := filepath.Join(t.TempDir(), "oversize.apk")
	mock.mu.Lock()
	mock.oversizeResp = true
	mock.mu.Unlock()
	overSt, overErr := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, overPath, nil)
	mock.mu.Lock()
	mock.oversizeResp = false
	mock.mu.Unlock()
	if !protocol.IsErrorCode(overErr, protocol.ErrUpdateChecksumMismatch) || overSt.Phase != protocol.UpdateDownloadPhaseFailed {
		t.Fatalf("expected ErrUpdateChecksumMismatch on oversized stream, got err=%v state=%+v", overErr, overSt)
	}
	if _, err := os.Stat(overPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part deleted after oversize failure, stat err=%v", err)
	}

	// 7. Mismatched releaseID fails with ErrUpdateNotAvailable before any chunk transfer.
	chunksBefore = mock.chunkCalls.Load()
	missingSt, missingErr := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetAndroid, "rel-nonexistent", filepath.Join(t.TempDir(), "x.apk"), nil)
	if !protocol.IsErrorCode(missingErr, protocol.ErrUpdateNotAvailable) || missingSt.Phase != protocol.UpdateDownloadPhaseFailed {
		t.Fatalf("expected ErrUpdateNotAvailable for mismatched releaseID, got err=%v state=%+v", missingErr, missingSt)
	}
	if mock.chunkCalls.Load() != chunksBefore {
		t.Fatal("expected zero chunk calls on mismatched releaseID")
	}
}

func TestSelectBestAppUpdateMultiHostAndTargetFiltering(t *testing.T) {
	t1 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(10 * time.Minute)

	hosts := []client.HostState{
		{
			Host:       protocol.HostInfo{ID: "local", Name: "Workstation", Connected: true},
			Phase:      client.PhaseLive,
			UpdatesDir: `C:\Users\dev\.skein\updates`,
			HostedUpdates: []protocol.AppUpdateRelease{
				{
					Target:      protocol.UpdateTargetAndroid,
					ReleaseID:   "android-999",
					VersionName: "9.9.9",
					VersionCode: 999,
					BuiltAt:     t2,
				},
				{
					Target:      protocol.UpdateTargetDesktopWindowsAMD64,
					ReleaseID:   "win-0.1.4-100",
					VersionName: "0.1.4",
					VersionCode: 100,
					BuiltAt:     t1,
				},
			},
		},
		{
			Host:       protocol.HostInfo{ID: "host-lan", Name: "home-server", Connected: true},
			Phase:      client.PhaseLive,
			UpdatesDir: "/home/lcg/.skein/updates",
			HostedUpdates: []protocol.AppUpdateRelease{
				{
					Target:      protocol.UpdateTargetDesktopDarwinARM64,
					ReleaseID:   "mac-0.2.0-500",
					VersionName: "0.2.0",
					VersionCode: 500,
					BuiltAt:     t2,
				},
				{
					Target:      protocol.UpdateTargetDesktopWindowsAMD64,
					ReleaseID:   "win-0.1.5-200",
					VersionName: "0.1.5",
					VersionCode: 200,
					BuiltAt:     t2,
				},
			},
		},
	}

	cand, ok := client.SelectBestAppUpdate(hosts, protocol.UpdateTargetDesktopWindowsAMD64, 50, "0.1.3")
	if !ok {
		t.Fatal("expected desktop-windows-amd64 update candidate")
	}
	if cand.HostID != "host-lan" || cand.HostName != "home-server" || cand.Release.ReleaseID != "win-0.1.5-200" {
		t.Fatalf("unexpected best desktop candidate: %+v", cand)
	}

	// Same versionCode -> not newer.
	if _, ok := client.SelectBestAppUpdate(hosts, protocol.UpdateTargetDesktopWindowsAMD64, 200, "0.1.5"); ok {
		t.Fatal("expected up-to-date desktop build to have no update")
	}

	// Build with currentVersionCode == 0 falls back to semver comparison.
	candSemver, ok := client.SelectBestAppUpdate(hosts, protocol.UpdateTargetDesktopDarwinARM64, 0, "0.1.3")
	if !ok || candSemver.Release.ReleaseID != "mac-0.2.0-500" {
		t.Fatalf("expected semver fallback candidate for darwin/arm64, got ok=%v cand=%+v", ok, candSemver)
	}
	if _, ok := client.SelectBestAppUpdate(hosts, protocol.UpdateTargetDesktopDarwinARM64, 0, "0.2.0"); ok {
		t.Fatal("expected equal semver not to be newer")
	}
}

func TestDownloadAppUpdateCleansStaleDesktopArchives(t *testing.T) {
	payload := []byte("PK\x03\x04fake-desktop-zip-payload-for-cleanup-test")
	rel := makeSyntheticRelease(
		protocol.UpdateTargetDesktopWindowsAMD64,
		"desktop-windows-amd64-release-200",
		"0.1.4",
		200,
		"skein-desktop-windows-amd64-0.1.4-200.zip",
		payload,
	)

	const (
		hostID = "host-desktop-upd"
		token  = "desktop-upd-token"
	)
	mock := newUpdateMockServer(token, "/srv/skein/updates")
	mock.setRelease(rel, payload)
	wsURL := mock.startHTTP(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "home-server",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	dir := t.TempDir()
	staleFiles := []string{
		"skein-desktop-windows-amd64-0.1.3-100.zip",
		"skein-desktop-linux-amd64-0.1.3-100.tar.gz",
		"skein-android-release-0.1.3-100.apk",
		"old-download.part",
	}
	unrelated := "notes.txt"
	for _, name := range append([]string{unrelated}, staleFiles...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	st, err := pool.DownloadAppUpdate(ctx, hostID, protocol.UpdateTargetDesktopWindowsAMD64, rel.ReleaseID, dir, nil)
	if err != nil {
		t.Fatalf("DownloadAppUpdate: %v", err)
	}
	if st.Phase != protocol.UpdateDownloadPhaseReady {
		t.Fatalf("expected ready phase, got %+v", st)
	}
	if _, err := os.Stat(st.LocalPath); err != nil {
		t.Fatalf("expected downloaded archive to remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, unrelated)); err != nil {
		t.Fatalf("expected unrelated file to remain: %v", err)
	}
	for _, stale := range staleFiles {
		if _, err := os.Stat(filepath.Join(dir, stale)); !os.IsNotExist(err) {
			t.Fatalf("expected stale archive %q removed, stat err=%v", stale, err)
		}
	}
}
