package daemon_test

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type countingProbeDriver struct {
	kind       protocol.HarnessKind
	probeCalls atomic.Int32

	mu           sync.Mutex
	available    bool
	version      string
	probeGate    chan struct{}
	probeStarted chan struct{}
}

func newCountingProbeDriver(kind protocol.HarnessKind, version string) *countingProbeDriver {
	return &countingProbeDriver{
		kind:      kind,
		available: true,
		version:   version,
	}
}

var _ adapter.Driver = (*countingProbeDriver)(nil)

func (d *countingProbeDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *countingProbeDriver) SetProbeState(available bool, version string, gate, started chan struct{}) {
	d.mu.Lock()
	d.available = available
	d.version = version
	d.probeGate = gate
	d.probeStarted = started
	d.mu.Unlock()
}

func (d *countingProbeDriver) Probe(ctx context.Context) (protocol.HarnessInfo, error) {
	d.probeCalls.Add(1)
	d.mu.Lock()
	gate := d.probeGate
	started := d.probeStarted
	d.mu.Unlock()

	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return protocol.HarnessInfo{Kind: d.kind, Available: false}, ctx.Err()
		}
	}

	d.mu.Lock()
	avail := d.available
	ver := d.version
	d.mu.Unlock()

	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Counting " + string(d.kind),
		Available:   avail,
		Version:     ver,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *countingProbeDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	return newMockDriver(d.kind, false).StartSession(context.Background(), cfg)
}

func TestWSSCompressionAndWildcardCandidates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		HostID:             "host-vpn-wss",
		HostName:           "vpn-host",
		WSSListen:          "0.0.0.0:0",
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{drv},
	})

	wssAddr := srv.WSSAddr()
	if wssAddr == "" {
		t.Fatal("expected WSS listener to be active")
	}
	_, wssPort, err := net.SplitHostPort(wssAddr)
	if err != nil || wssPort == "" {
		t.Fatalf("SplitHostPort(%q): port=%q err=%v", wssAddr, wssPort, err)
	}
	wantFP := srv.CertFingerprintSHA256()
	if !strings.HasPrefix(wantFP, "sha256:") {
		t.Fatalf("unexpected CertFingerprintSHA256: %q", wantFP)
	}

	// 1. TransportLocal MUST keep permessage-deflate disabled even if client offers compression.
	localConn, localResp, err := websocket.Dial(ctx, srv.LoopbackWSURL(), &websocket.DialOptions{
		HTTPHeader:      http.Header{"Authorization": {"Bearer " + srv.LocalToken()}},
		CompressionMode: websocket.CompressionContextTakeover,
	})
	if err != nil {
		t.Fatalf("websocket.Dial(local): %v", err)
	}
	if ext := localResp.Header.Get("Sec-WebSocket-Extensions"); strings.Contains(strings.ToLower(ext), "permessage-deflate") {
		_ = localConn.Close(websocket.StatusNormalClosure, "")
		t.Fatalf("expected TransportLocal to stay uncompressed, got Sec-WebSocket-Extensions=%q", ext)
	}
	localCli := newTestRPCClient(transport.NewWSStream(localConn, protocol.TransportLocal, nil))
	t.Cleanup(func() { _ = localCli.Close() })

	var localInfo protocol.HostInfo
	if err := localCli.Call(ctx, protocol.MethodDaemonInfo, nil, &localInfo); err != nil {
		t.Fatalf("daemon.info (local): %v", err)
	}
	if localInfo.Mode != protocol.TransportLocal || len(localInfo.AddressCandidates) != 0 {
		t.Fatalf("expected TransportLocal daemon.info without address_candidates, got %+v", localInfo)
	}

	// 2. TransportWSS MUST negotiate RFC 7692 permessage-deflate compression when offered,
	// return wss_candidates in auth.handshake and address_candidates in daemon.info, and
	// round-trip large payloads cleanly.
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Verified strictly via SHA-256 certificate pin below.
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return fmt.Errorf("missing peer certificate")
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			gotFP := "sha256:" + hex.EncodeToString(sum[:])
			if gotFP != wantFP {
				return fmt.Errorf("fingerprint mismatch: got %q want %q", gotFP, wantFP)
			}
			return nil
		},
	}
	httpTransport := &http.Transport{TLSClientConfig: tlsCfg}
	t.Cleanup(httpTransport.CloseIdleConnections)

	wssDialURL := fmt.Sprintf("wss://127.0.0.1:%s/ws", wssPort)
	wssConn, wssResp, err := websocket.Dial(ctx, wssDialURL, &websocket.DialOptions{
		HTTPClient:      &http.Client{Transport: httpTransport},
		CompressionMode: websocket.CompressionContextTakeover,
	})
	if err != nil {
		t.Fatalf("websocket.Dial(wss): %v", err)
	}
	if ext := wssResp.Header.Get("Sec-WebSocket-Extensions"); !strings.Contains(strings.ToLower(ext), "permessage-deflate") {
		_ = wssConn.Close(websocket.StatusNormalClosure, "")
		t.Fatalf("expected RFC 7692 permessage-deflate on TransportWSS, got Sec-WebSocket-Extensions=%q", ext)
	}
	wssCli := newTestRPCClient(transport.NewWSStream(wssConn, protocol.TransportWSS, nil))
	t.Cleanup(func() { _ = wssCli.Close() })

	var hsResp protocol.AuthHandshakeResponse
	if err := wssCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         srv.LocalToken(),
		ClientName:    "vpn-mobile",
		ClientVersion: "1.0.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hsResp); err != nil {
		t.Fatalf("auth.handshake over compressed WSS: %v", err)
	}
	if len(hsResp.WSSCandidates) == 0 {
		t.Fatalf("expected non-empty wss_candidates for wildcard 0.0.0.0 WSS listener, got %+v", hsResp)
	}
	for _, cand := range hsResp.WSSCandidates {
		if !strings.HasPrefix(cand, "wss://") ||
			!strings.HasSuffix(cand, ":"+wssPort+"/ws") ||
			strings.Contains(cand, "0.0.0.0") ||
			strings.Contains(cand, "[::]") {
			t.Fatalf("unexpected WSS candidate URL %q (port=%s)", cand, wssPort)
		}
	}

	var wssInfo protocol.HostInfo
	if err := wssCli.Call(ctx, protocol.MethodDaemonInfo, nil, &wssInfo); err != nil {
		t.Fatalf("daemon.info over compressed WSS: %v", err)
	}
	if wssInfo.Mode != protocol.TransportWSS || !slices.Equal(wssInfo.AddressCandidates, hsResp.WSSCandidates) {
		t.Fatalf("expected WSS daemon.info address_candidates=%v, got %+v", hsResp.WSSCandidates, wssInfo)
	}

	// Verify large RPC response (>128 KiB highly compressible payload) succeeds over compressed WSS.
	now := time.Now().UTC()
	proj := protocol.Project{
		ID:            "proj-vpn-big",
		HostID:        "host-vpn-wss",
		Name:          "vpn-big",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := srv.Store().UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:        "sess-vpn-big",
		ProjectID: proj.ID,
		HostID:    proj.HostID,
		Title:     "Large Compressed Payload",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := srv.Store().CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	largeContent := strings.Repeat("skein-vpn-permessage-deflate-payload-line-0123456789\n", 3000)
	if _, err := srv.Store().AppendEvent(ctx, sess.ID, "turn-big", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-big",
		Role:      protocol.RoleAssistant,
		Content:   largeContent,
	}); err != nil {
		t.Fatalf("AppendEvent large message: %v", err)
	}

	var replay protocol.ReplayEventsResult
	if err := wssCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: sess.ID,
		AfterSeq:  0,
		Limit:     10,
	}, &replay); err != nil {
		t.Fatalf("events.replay large payload over compressed WSS: %v", err)
	}
	if len(replay.Events) != 1 || !strings.Contains(string(replay.Events[0].Payload), "skein-vpn-permessage-deflate-payload-line") || len(replay.Events[0].Payload) < len(largeContent) {
		t.Fatalf("unexpected large replay payload length=%d (want >= %d)", len(replay.Events[0].Payload), len(largeContent))
	}
}

func TestProbeAllFastCachesAcrossRepeatedHandshakesAndBackgroundRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := newCountingProbeDriver(protocol.HarnessCodex, "v1.0.0")
	srv, _ := startTestServer(t, daemon.Config{
		HostID:             "host-probe-fast",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{drv},
	})

	// 1. First auth.handshake performs the initial probe (probeCalls == 1).
	watcher, hs1 := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	if got := drv.probeCalls.Load(); got != 1 {
		t.Fatalf("expected 1 probe call on initial handshake, got %d", got)
	}
	hi1, ok := findHarnessInfo(hs1.Harnesses, protocol.HarnessCodex)
	if !ok || !hi1.Available || hi1.Version != "v1.0.0" {
		t.Fatalf("unexpected initial harness info: %+v", hs1.Harnesses)
	}

	// 2. Repeated sequential & concurrent handshakes hit the fast cache with 0 extra Probe calls.
	for i := 0; i < 3; i++ {
		_, hs := dialAndHandshake(t, ctx, srv, srv.LocalToken())
		hi, ok := findHarnessInfo(hs.Harnesses, protocol.HarnessCodex)
		if !ok || !hi.Available || hi.Version != "v1.0.0" {
			t.Fatalf("sequential handshake %d returned unexpected harness info: %+v", i, hs.Harnesses)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, hs := dialAndHandshake(t, ctx, srv, srv.LocalToken())
			hi, ok := findHarnessInfo(hs.Harnesses, protocol.HarnessCodex)
			if !ok || !hi.Available || hi.Version != "v1.0.0" {
				t.Errorf("concurrent handshake returned unexpected harness info: %+v", hs.Harnesses)
			}
		}()
	}
	wg.Wait()
	if got := drv.probeCalls.Load(); got != 1 {
		t.Fatalf("expected probe call count to stay 1 across repeated handshakes, got %d", got)
	}

	// 3. After TTL expires, auth.handshake returns immediately from cache (non-blocking)
	// and launches a single-flight background ProbeAll that broadcasts harnesses.updated on change.
	probeGate := make(chan struct{})
	probeStarted := make(chan struct{}, 4)
	drv.SetProbeState(true, "v2.0.0", probeGate, probeStarted)
	srv.Orchestrator().SetLastProbedAtForTest(time.Now().Add(-2 * time.Minute))

	start := time.Now()
	_, hsStale1 := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	_, hsStale2 := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("expected non-blocking stale-cache handshakes, took %s", elapsed)
	}
	for idx, hs := range []protocol.AuthHandshakeResponse{hsStale1, hsStale2} {
		hi, ok := findHarnessInfo(hs.Harnesses, protocol.HarnessCodex)
		if !ok || hi.Version != "v1.0.0" {
			t.Fatalf("stale handshake %d expected immediate cached v1.0.0, got %+v", idx+1, hi)
		}
	}

	select {
	case <-probeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for single-flight background ProbeAll to start")
	}
	if got := drv.probeCalls.Load(); got != 2 {
		t.Fatalf("expected single-flight background refresh (2 total probe calls), got %d", got)
	}

	// Unblock background ProbeAll and confirm connected client receives harnesses.updated with v2.0.0.
	close(probeGate)
	updated := watcher.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
		hi, ok := findHarnessInfo(list, protocol.HarnessCodex)
		return ok && hi.Version == "v2.0.0"
	})
	if hi, _ := findHarnessInfo(updated, protocol.HarnessCodex); hi.Version != "v2.0.0" {
		t.Fatalf("expected updated harness version v2.0.0, got %+v", hi)
	}

	// Subsequent handshake serves the newly cached v2.0.0 without spawning another Probe.
	_, hsAfter := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	hiAfter, ok := findHarnessInfo(hsAfter.Harnesses, protocol.HarnessCodex)
	if !ok || hiAfter.Version != "v2.0.0" {
		t.Fatalf("expected v2.0.0 after background refresh, got %+v", hiAfter)
	}
	if got := drv.probeCalls.Load(); got != 2 {
		t.Fatalf("expected probeCalls to remain 2 after refresh, got %d", got)
	}
}
