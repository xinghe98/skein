package mobile_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/mobile"
	"github.com/xinghe98/skein/pkg/protocol"
)

type mobileUpdateMockServer struct {
	mu           sync.Mutex
	updatesDir   string
	releases     []protocol.AppUpdateRelease
	packages     map[string][]byte
	chunkLimit   int
	lastCheck    protocol.AppUpdateCheckParams
	blockChunkCh chan struct{}
	chunkEntered chan struct{}

	subsMu      sync.Mutex
	subscribers []transport.Stream
}

func newMobileUpdateMockServer(updatesDir string) *mobileUpdateMockServer {
	return &mobileUpdateMockServer{
		updatesDir: updatesDir,
		packages:   make(map[string][]byte),
	}
}

func (m *mobileUpdateMockServer) startHTTP(t *testing.T) string {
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

func (m *mobileUpdateMockServer) broadcastNotification(method string, params any) {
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

func (m *mobileUpdateMockServer) serveStream(ctx context.Context, stream transport.Stream) {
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
		res, rpcErr := m.dispatch(ctx, stream, req.Method, req.Params)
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

func (m *mobileUpdateMockServer) dispatch(ctx context.Context, stream transport.Stream, method string, params json.RawMessage) (any, *protocol.RPCError) {
	switch method {
	case protocol.MethodAuthHandshake:
		return protocol.AuthHandshakeResponse{
			HostID:        "local",
			HostName:      "mob-upd-host",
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
	case protocol.MethodAppUpdateCheck:
		var p protocol.AppUpdateCheckParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastCheck = p
		releases := append([]protocol.AppUpdateRelease(nil), m.releases...)
		dir := m.updatesDir
		m.mu.Unlock()
		res := protocol.AppUpdateCheckResult{
			HostID:     "local",
			HostName:   "mob-upd-host",
			Source:     protocol.UpdateSourceDaemon,
			Releases:   releases,
			UpdatesDir: dir,
			CheckedAt:  time.Now().UTC(),
		}
		target := protocol.NormalizeUpdateTarget(p.Target)
		if target == "" {
			res.Available = len(releases) > 0
			return res, nil
		}
		for i := range releases {
			if protocol.NormalizeUpdateTarget(releases[i].Target) == target {
				cp := releases[i]
				res.Release = &cp
				res.Available = protocol.IsNewerAppUpdate(p.CurrentVersionCode, p.CurrentVersionName, cp)
				break
			}
		}
		return res, nil
	case protocol.MethodAppUpdateRefresh:
		m.mu.Lock()
		releases := append([]protocol.AppUpdateRelease(nil), m.releases...)
		dir := m.updatesDir
		m.mu.Unlock()
		return protocol.AppUpdateCheckResult{
			HostID:     "local",
			HostName:   "mob-upd-host",
			Source:     protocol.UpdateSourceDaemon,
			Available:  len(releases) > 0,
			Releases:   releases,
			UpdatesDir: dir,
			CheckedAt:  time.Now().UTC(),
		}, nil
	case protocol.MethodAppUpdateChunk:
		var p protocol.AppUpdateChunkParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		data, ok := m.packages[p.ReleaseID]
		chunkLimit := m.chunkLimit
		blockCh := m.blockChunkCh
		enteredCh := m.chunkEntered
		m.mu.Unlock()
		if !ok {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, "release not found", nil)
		}
		if enteredCh != nil {
			select {
			case enteredCh <- struct{}{}:
			default:
			}
		}
		if blockCh != nil {
			select {
			case <-blockCh:
			case <-ctx.Done():
				return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, ctx.Err().Error(), nil)
			}
		}
		total := int64(len(data))
		start := p.Offset
		if start > total {
			start = total
		}
		limit := int64(p.MaxBytes)
		if chunkLimit > 0 && int64(chunkLimit) < limit {
			limit = int64(chunkLimit)
		}
		end := start + limit
		if end > total {
			end = total
		}
		sum := sha256.Sum256(data)
		return protocol.AppUpdateChunkResult{
			Target:     p.Target,
			ReleaseID:  p.ReleaseID,
			Offset:     start,
			TotalBytes: total,
			DataBase64: base64.StdEncoding.EncodeToString(data[start:end]),
			EOF:        end >= total,
			SHA256:     hex.EncodeToString(sum[:]),
		}, nil
	default:
		return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, method, nil)
	}
}

func waitForDownloadPhase(t *testing.T, bridge *mobile.Bridge, wantPhase string, timeout time.Duration) protocol.AppUpdateDownloadState {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		raw := bridge.AppUpdateDownloadStateJSON()
		var st protocol.AppUpdateDownloadState
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			t.Fatalf("unmarshal AppUpdateDownloadStateJSON(%q): %v", raw, err)
		}
		if st.Phase == wantPhase {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for download phase %q; last state=%+v", wantPhase, st)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestMobileBridgeAppUpdatesLifecycleAndClose(t *testing.T) {
	const (
		hostID = "host-mob-upd"
		token  = "mob-upd-token"
	)

	payload := bytes.Repeat([]byte("SKEIN-MOBILE-APK-"), 12000) // ~204 KiB
	sum := sha256.Sum256(payload)
	rel := protocol.AppUpdateRelease{
		Target:      protocol.UpdateTargetAndroid,
		Channel:     protocol.UpdateChannelRelease,
		ReleaseID:   "rel-mob-50",
		VersionName: "0.5.0",
		VersionCode: 50,
		FileName:    "skein-0.5.0.apk",
		SizeBytes:   int64(len(payload)),
		SHA256:      hex.EncodeToString(sum[:]),
		Source:      protocol.UpdateSourceDaemon,
	}

	mock := newMobileUpdateMockServer("/srv/mob/updates")
	mock.releases = []protocol.AppUpdateRelease{rel}
	mock.packages[rel.ReleaseID] = payload
	mock.chunkLimit = 64 * 1024
	wsURL := mock.startHTTP(t)

	bridge := mobile.NewBridge(&captureListener{})
	defer bridge.Close()

	// 1. Initial download state defaults to idle.
	var initSt protocol.AppUpdateDownloadState
	if err := json.Unmarshal([]byte(bridge.AppUpdateDownloadStateJSON()), &initSt); err != nil {
		t.Fatalf("unmarshal initial AppUpdateDownloadStateJSON: %v", err)
	}
	if initSt.Phase != protocol.UpdateDownloadPhaseIdle {
		t.Fatalf("expected initial phase=idle, got %+v", initSt)
	}

	hostJSON, _ := json.Marshal(protocol.HostInfo{
		ID:      hostID,
		Name:    "mob-upd-host",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	})
	if err := bridge.AddLocalOrSSHHostJSON(string(hostJSON), token); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 2. CheckAppUpdateJSON forwards version params & updates HostStateJSON.
	checkRaw, err := bridge.CheckAppUpdateJSON(hostID, protocol.UpdateTargetAndroid, 40, "0.4.0")
	if err != nil {
		t.Fatalf("CheckAppUpdateJSON: %v", err)
	}
	var checkRes protocol.AppUpdateCheckResult
	if err := json.Unmarshal([]byte(checkRaw), &checkRes); err != nil {
		t.Fatalf("unmarshal CheckAppUpdateJSON: %v", err)
	}
	if !checkRes.Available || checkRes.Release == nil || checkRes.Release.ReleaseID != rel.ReleaseID {
		t.Fatalf("unexpected CheckAppUpdateJSON result: %+v", checkRes)
	}
	mock.mu.Lock()
	gotLastCheck := mock.lastCheck
	mock.mu.Unlock()
	if gotLastCheck.CurrentVersionCode != 40 || gotLastCheck.CurrentVersionName != "0.4.0" || gotLastCheck.Target != protocol.UpdateTargetAndroid {
		t.Fatalf("CheckAppUpdateJSON did not forward params: %+v", gotLastCheck)
	}

	hsRaw, err := bridge.HostStateJSON(hostID)
	if err != nil {
		t.Fatalf("HostStateJSON: %v", err)
	}
	var hs client.HostState
	if err := json.Unmarshal([]byte(hsRaw), &hs); err != nil {
		t.Fatalf("unmarshal HostStateJSON: %v", err)
	}
	if hs.UpdatesDir != "/srv/mob/updates" || len(hs.HostedUpdates) != 1 || hs.HostedUpdates[0].ReleaseID != rel.ReleaseID {
		t.Fatalf("HostStateJSON missing hosted updates: %+v", hs)
	}

	// 3. RefreshAppUpdatesJSON updates HostStateJSON and SnapshotJSON.
	mock.mu.Lock()
	mock.updatesDir = "/srv/mob/updates-2"
	mock.mu.Unlock()
	refRaw, err := bridge.RefreshAppUpdatesJSON(hostID)
	if err != nil {
		t.Fatalf("RefreshAppUpdatesJSON: %v", err)
	}
	var refRes protocol.AppUpdateCheckResult
	if err := json.Unmarshal([]byte(refRaw), &refRes); err != nil {
		t.Fatalf("unmarshal RefreshAppUpdatesJSON: %v", err)
	}
	if refRes.UpdatesDir != "/srv/mob/updates-2" || len(refRes.Releases) != 1 {
		t.Fatalf("unexpected RefreshAppUpdatesJSON: %+v", refRes)
	}

	// 4. StartAppUpdateDownloadJSON returns initial downloading state immediately and completes to ready.
	destDir := t.TempDir()
	startRaw, err := bridge.StartAppUpdateDownloadJSON(hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, destDir)
	if err != nil {
		t.Fatalf("StartAppUpdateDownloadJSON: %v", err)
	}
	var startSt protocol.AppUpdateDownloadState
	if err := json.Unmarshal([]byte(startRaw), &startSt); err != nil {
		t.Fatalf("unmarshal StartAppUpdateDownloadJSON: %v", err)
	}
	if startSt.Phase != protocol.UpdateDownloadPhaseDownloading || startSt.HostID != hostID || startSt.ReleaseID != rel.ReleaseID {
		t.Fatalf("unexpected initial StartAppUpdateDownloadJSON state: %+v", startSt)
	}

	readySt := waitForDownloadPhase(t, bridge, protocol.UpdateDownloadPhaseReady, 5*time.Second)
	wantPath := filepath.Join(destDir, rel.FileName)
	if readySt.LocalPath != wantPath || readySt.DownloadedBytes != int64(len(payload)) || readySt.SHA256 != rel.SHA256 {
		t.Fatalf("unexpected ready state: %+v", readySt)
	}
	gotDisk, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("ReadFile downloaded apk: %v", err)
	}
	if !bytes.Equal(gotDisk, payload) {
		t.Fatal("downloaded APK bytes on disk do not match payload")
	}

	// Calling CancelAppUpdateDownload after completion must NOT clobber ready state.
	bridge.CancelAppUpdateDownload()
	var afterCancelReady protocol.AppUpdateDownloadState
	_ = json.Unmarshal([]byte(bridge.AppUpdateDownloadStateJSON()), &afterCancelReady)
	if afterCancelReady.Phase != protocol.UpdateDownloadPhaseReady {
		t.Fatalf("CancelAppUpdateDownload clobbered already-ready state: %+v", afterCancelReady)
	}

	// 5. CancelAppUpdateDownload cancels an active blocked download cleanly and removes `.part`.
	cancelDir := t.TempDir()
	blockCh := make(chan struct{})
	enteredCh := make(chan struct{}, 2)
	mock.mu.Lock()
	mock.blockChunkCh = blockCh
	mock.chunkEntered = enteredCh
	mock.mu.Unlock()

	if _, err := bridge.StartAppUpdateDownloadJSON(hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, cancelDir); err != nil {
		t.Fatalf("StartAppUpdateDownloadJSON(cancel test): %v", err)
	}
	select {
	case <-enteredCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for chunk RPC to enter")
	}

	bridge.CancelAppUpdateDownload()
	var cancelSt protocol.AppUpdateDownloadState
	_ = json.Unmarshal([]byte(bridge.AppUpdateDownloadStateJSON()), &cancelSt)
	if cancelSt.Phase != protocol.UpdateDownloadPhaseCancelled {
		t.Fatalf("expected immediate cancelled phase after CancelAppUpdateDownload, got %+v", cancelSt)
	}
	close(blockCh)

	// Wait briefly to confirm `.part` is cleaned up and state remains cancelled.
	deadline := time.Now().Add(3 * time.Second)
	partFile := filepath.Join(cancelDir, rel.FileName+".part")
	for {
		if _, err := os.Stat(partFile); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected .part file %s removed after CancelAppUpdateDownload", partFile)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 5b. Starting a second download while an earlier one is blocked cancels the first cleanly and completes the second.
	supersedeDir := t.TempDir()
	blockSupCh := make(chan struct{})
	enteredSupCh := make(chan struct{}, 2)
	mock.mu.Lock()
	mock.blockChunkCh = blockSupCh
	mock.chunkEntered = enteredSupCh
	mock.mu.Unlock()

	if _, err := bridge.StartAppUpdateDownloadJSON(hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, supersedeDir); err != nil {
		t.Fatalf("StartAppUpdateDownloadJSON(first supersede): %v", err)
	}
	select {
	case <-enteredSupCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first download chunk to enter")
	}
	// Unblock future chunks before starting the superseding download.
	mock.mu.Lock()
	mock.blockChunkCh = nil
	mock.chunkEntered = nil
	mock.mu.Unlock()

	if _, err := bridge.StartAppUpdateDownloadJSON(hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, supersedeDir); err != nil {
		close(blockSupCh)
		t.Fatalf("StartAppUpdateDownloadJSON(second supersede): %v", err)
	}
	close(blockSupCh)
	supReady := waitForDownloadPhase(t, bridge, protocol.UpdateDownloadPhaseReady, 5*time.Second)
	if supReady.LocalPath != filepath.Join(supersedeDir, rel.FileName) {
		t.Fatalf("unexpected superseded download ready state: %+v", supReady)
	}

	// 5c. NotifyAppUpdateAvailable propagates into Bridge.SnapshotJSON.
	relV2 := rel
	relV2.ReleaseID = "rel-mob-60"
	relV2.VersionName = "0.6.0"
	relV2.VersionCode = 60
	mock.broadcastNotification(protocol.NotifyAppUpdateAvailable, protocol.AppUpdateAvailablePayload{
		HostID:     "local",
		HostName:   "mob-upd-host",
		Source:     protocol.UpdateSourceDaemon,
		Releases:   []protocol.AppUpdateRelease{relV2},
		UpdatesDir: "/srv/mob/updates-pushed",
		UpdatedAt:  time.Now().UTC(),
	})
	deadline = time.Now().Add(3 * time.Second)
	for {
		snapRaw, err := bridge.SnapshotJSON()
		if err != nil {
			t.Fatalf("SnapshotJSON: %v", err)
		}
		if strings.Contains(snapRaw, "rel-mob-60") && strings.Contains(snapRaw, "/srv/mob/updates-pushed") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for NotifyAppUpdateAvailable in SnapshotJSON: %s", snapRaw)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 6. Bridge.Close() cleanly cancels an active download without hanging.
	closeDir := t.TempDir()
	blockCloseCh := make(chan struct{})
	enteredCloseCh := make(chan struct{}, 2)
	mock.mu.Lock()
	mock.blockChunkCh = blockCloseCh
	mock.chunkEntered = enteredCloseCh
	mock.mu.Unlock()

	if _, err := bridge.StartAppUpdateDownloadJSON(hostID, protocol.UpdateTargetAndroid, rel.ReleaseID, closeDir); err != nil {
		t.Fatalf("StartAppUpdateDownloadJSON(close test): %v", err)
	}
	select {
	case <-enteredCloseCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for chunk RPC before Bridge.Close")
	}

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- bridge.Close()
	}()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("Bridge.Close: %v", err)
		}
	case <-time.After(5 * time.Second):
		close(blockCloseCh)
		t.Fatal("Bridge.Close hung waiting for active update download")
	}
	close(blockCloseCh)

	var postCloseSt protocol.AppUpdateDownloadState
	_ = json.Unmarshal([]byte(bridge.AppUpdateDownloadStateJSON()), &postCloseSt)
	if postCloseSt.Phase != protocol.UpdateDownloadPhaseCancelled {
		t.Fatalf("expected cancelled state after Bridge.Close, got %+v", postCloseSt)
	}
	if _, err := os.Stat(filepath.Join(closeDir, rel.FileName+".part")); !os.IsNotExist(err) {
		t.Fatalf("expected .part cleaned up on Bridge.Close, stat err=%v", err)
	}
}
