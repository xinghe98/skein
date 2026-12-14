package transport_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWSSEd25519TLS13PinningAndMismatchArgs(t *testing.T) {
	tlsDir := t.TempDir()
	cert1, fp1, err := transport.EnsureTLSIdentity(tlsDir)
	if err != nil {
		t.Fatalf("EnsureTLSIdentity(1): %v", err)
	}
	if !strings.HasPrefix(fp1, "sha256:") || len(fp1) != len("sha256:")+64 {
		t.Fatalf("unexpected fingerprint format %q", fp1)
	}

	// Reload from disk must return the exact same Ed25519 certificate & fingerprint.
	_, fpReloaded, err := transport.EnsureTLSIdentity(tlsDir)
	if err != nil || fpReloaded != fp1 {
		t.Fatalf("EnsureTLSIdentity reload mismatch: fp=%q want=%q err=%v", fpReloaded, fp1, err)
	}

	token, _ := transport.GenerateBearerToken()
	srv := httptest.NewUnstartedServer(transport.NewWSServerHandler(
		protocol.TransportWSS,
		transport.StaticBearerAuth(token),
		func(ctx context.Context, s transport.Stream) {
			frame, rErr := s.ReadFrame(ctx)
			if rErr != nil {
				return
			}
			_ = s.WriteFrame(ctx, append([]byte("wss-ok:"), frame...))
		},
	))
	srv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert1},
	}
	srv.StartTLS()
	defer srv.Close()

	wssURL := "wss" + strings.TrimPrefix(srv.URL, "https") + "/ws"
	dialer := transport.NewWSSDialer()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Empty pin must abort handshake with ErrCertFingerprintMismatch and exact Args.
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "tailscale-box",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: "",
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected ErrCertFingerprintMismatch for empty pin, got %v", err)
	}
	if rpcErr.Args["host"] != wssURL || rpcErr.Args["expected"] != "" || rpcErr.Args["actual"] != fp1 {
		t.Fatalf("unexpected empty-pin Args: %+v", rpcErr.Args)
	}

	// 2. Wrong pin must abort handshake with ErrCertFingerprintMismatch and exact {"host","expected","actual"}.
	wrongPin := "sha256:" + strings.Repeat("a", 64)
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "tailscale-box",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: wrongPin,
	})
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected ErrCertFingerprintMismatch for wrong pin, got %v", err)
	}
	if rpcErr.Args["host"] != wssURL || rpcErr.Args["expected"] != wrongPin || rpcErr.Args["actual"] != fp1 {
		t.Fatalf("unexpected wrong-pin Args: %+v", rpcErr.Args)
	}

	// 3. Matching Ed25519 SHA-256 pin succeeds over TLS 1.3.
	stream, err := dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "tailscale-box",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: fp1,
	})
	if err != nil {
		t.Fatalf("WSSDialer.Dial valid pin: %v", err)
	}
	defer func() { _ = stream.Close() }()

	if err := stream.WriteFrame(ctx, []byte("hello-tls13")); err != nil {
		t.Fatalf("WriteFrame over WSS: %v", err)
	}
	got, err := stream.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("ReadFrame over WSS: %v", err)
	}
	if string(got) != "wss-ok:hello-tls13" {
		t.Fatalf("unexpected WSS reply %q", string(got))
	}
}

type byteCountingListener struct {
	net.Listener
	readBytes  atomic.Int64
	writeBytes atomic.Int64
}

func (l *byteCountingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &byteCountingConn{Conn: c, readBytes: &l.readBytes, writeBytes: &l.writeBytes}, nil
}

type byteCountingConn struct {
	net.Conn
	readBytes  *atomic.Int64
	writeBytes *atomic.Int64
}

func (c *byteCountingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.readBytes.Add(int64(n))
	return n, err
}

func (c *byteCountingConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.writeBytes.Add(int64(n))
	return n, err
}

func TestWSSDialerTLS13SessionResumptionPinningAndCompression(t *testing.T) {
	cert1, fp1, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity(1): %v", err)
	}
	cert2, fp2, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity(2): %v", err)
	}
	if fp1 == fp2 {
		t.Fatal("expected distinct fingerprints for rotated certificates")
	}

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	cfg1 := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert1},
	}
	cfg2 := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert2},
	}
	var activeTLS atomic.Pointer[tls.Config]
	activeTLS.Store(cfg1)

	var lastDidResume atomic.Bool
	var lastTLSVersion atomic.Uint32
	var lastClientExt atomic.Value

	wsHandler := transport.NewWSServerHandler(
		protocol.TransportWSS,
		transport.StaticBearerAuth(token),
		func(ctx context.Context, s transport.Stream) {
			for {
				frame, rErr := s.ReadFrame(ctx)
				if rErr != nil {
					return
				}
				if wErr := s.WriteFrame(ctx, frame); wErr != nil {
					return
				}
			}
		},
	)

	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	countingLn := &byteCountingListener{Listener: rawLn}
	tlsLn := tls.NewListener(countingLn, &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return activeTLS.Load(), nil
		},
	})

	httpSrv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS != nil {
				lastDidResume.Store(r.TLS.DidResume)
				lastTLSVersion.Store(uint32(r.TLS.Version))
			}
			lastClientExt.Store(r.Header.Get("Sec-WebSocket-Extensions"))
			wsHandler.ServeHTTP(w, r)
		}),
	}
	go func() { _ = httpSrv.Serve(tlsLn) }()
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutCancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	wssURL := "wss://" + rawLn.Addr().String() + "/ws"

	// Ensure Proxy: nil ignores broken system HTTP/HTTPS proxy env vars for private VPN/intranet dials.
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	dialer := transport.NewWSSDialer()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Initial full TLS 1.3 handshake + RFC 7692 permessage-deflate compression verification.
	stream1, err := dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "vpn-host",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: fp1,
	})
	if err != nil {
		t.Fatalf("Dial #1 failed: %v", err)
	}
	if lastTLSVersion.Load() != tls.VersionTLS13 {
		t.Fatalf("Dial #1 TLS version = %x, want TLS 1.3 (%x)", lastTLSVersion.Load(), tls.VersionTLS13)
	}
	if lastDidResume.Load() {
		t.Fatal("Dial #1 unexpectedly resumed on empty session cache")
	}
	if ext, _ := lastClientExt.Load().(string); !strings.Contains(ext, "permessage-deflate") {
		t.Fatalf("expected Sec-WebSocket-Extensions to offer permessage-deflate, got %q", ext)
	}

	// Send a large repetitive JSON-RPC-like payload and verify actual wire bytes are heavily compressed.
	wireBeforeRead := countingLn.readBytes.Load()
	wireBeforeWrite := countingLn.writeBytes.Load()
	repetitive := bytes.Repeat([]byte(`{"jsonrpc":"2.0","method":"session.delta","params":{"text":"diff --git a/main.go b/main.go\n"}}`), 1500) // ~147 KiB
	if err := stream1.WriteFrame(ctx, repetitive); err != nil {
		t.Fatalf("WriteFrame #1 failed: %v", err)
	}
	echo1, err := stream1.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("ReadFrame #1 failed: %v", err)
	}
	if !bytes.Equal(echo1, repetitive) {
		t.Fatalf("echo1 mismatch: got len=%d want len=%d", len(echo1), len(repetitive))
	}
	wireReadDelta := countingLn.readBytes.Load() - wireBeforeRead
	wireWriteDelta := countingLn.writeBytes.Load() - wireBeforeWrite
	if wireReadDelta >= int64(len(repetitive))/4 || wireWriteDelta >= int64(len(repetitive))/4 {
		t.Fatalf("expected RFC 7692 permessage-deflate wire compression for %d-byte payload, got read=%d write=%d",
			len(repetitive), wireReadDelta, wireWriteDelta)
	}
	if err := stream1.Close(); err != nil {
		t.Fatalf("Close stream1: %v", err)
	}

	// 2. Second dial with same dialer & pin must resume TLS 1.3 session (1-RTT) and still pass pinning.
	stream2, err := dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "vpn-host",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: fp1,
	})
	if err != nil {
		t.Fatalf("Dial #2 (resumed) failed: %v", err)
	}
	if !lastDidResume.Load() {
		t.Fatal("expected Dial #2 to resume cached TLS 1.3 session (DidResume=true)")
	}
	if err := stream2.WriteFrame(ctx, []byte("resumed-ok")); err != nil {
		t.Fatalf("WriteFrame #2 failed: %v", err)
	}
	echo2, err := stream2.ReadFrame(ctx)
	if err != nil || string(echo2) != "resumed-ok" {
		t.Fatalf("ReadFrame #2 = (%q, %v), want resumed-ok", string(echo2), err)
	}
	_ = stream2.Close()

	// 3. Cached session MUST still enforce VerifyConnection when expected pin mismatches.
	wrongPin := "sha256:" + strings.Repeat("c", 64)
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "vpn-host",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: wrongPin,
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected ErrCertFingerprintMismatch on resumed dial with wrong pin, got %v", err)
	}
	if rpcErr.Args["actual"] != fp1 {
		t.Fatalf("expected actual=%q on resumed pin mismatch, got %+v", fp1, rpcErr.Args)
	}

	// 4. Server rotates certificate on the exact same address: cached session MUST NOT bypass pinning!
	activeTLS.Store(cfg2)
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "vpn-host",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: fp1,
	})
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected ErrCertFingerprintMismatch after server cert rotation, got %v", err)
	}
	if rpcErr.Args["expected"] != fp1 || rpcErr.Args["actual"] != fp2 {
		t.Fatalf("unexpected rotated-cert Args: %+v (want expected=%q actual=%q)", rpcErr.Args, fp1, fp2)
	}

	// 5. Dialing with the rotated pin succeeds cleanly.
	streamRotated, err := dialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "vpn-host",
		PrimaryMode:           protocol.TransportWSS,
		Address:               wssURL,
		Token:                 token,
		CertFingerprintSHA256: fp2,
	})
	if err != nil {
		t.Fatalf("Dial with rotated pin fp2 failed: %v", err)
	}
	_ = streamRotated.Close()

	// 6. Zero-value &WSSDialer{} and nil (*WSSDialer)(nil) must handle nil sessionCache safely.
	for name, d := range map[string]*transport.WSSDialer{
		"zero_value":   {},
		"nil_receiver": nil,
	} {
		s, dErr := d.Dial(ctx, transport.EndpointConfig{
			HostID:                "vpn-host",
			PrimaryMode:           protocol.TransportWSS,
			Address:               wssURL,
			Token:                 token,
			CertFingerprintSHA256: fp2,
		})
		if dErr != nil {
			t.Fatalf("%s dial failed: %v", name, dErr)
		}
		_ = s.Close()
	}
}

func TestPairingManagerLockoutTTLExpiryAndSQLiteStoreIntegration(t *testing.T) {
	ctx := context.Background()
	sqlStore, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = sqlStore.Close() }()

	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	certFP := "sha256:" + strings.Repeat("b", 64)

	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:                "host_devbox",
		HostName:              "devbox",
		WSSURL:                "wss://100.84.12.9:49280/ws",
		CertFingerprintSHA256: certFP,
		DaemonVersion:         "0.1.0-wave1",
		Now:                   func() time.Time { return now },
	}, sqlStore)

	// 1. Verify 5-failed-attempt brute-force lockout immediately invalidates the code.
	bundle1, err := pm.CreateBundle(ctx)
	if err != nil {
		t.Fatalf("CreateBundle(1): %v", err)
	}
	if !strings.HasPrefix(bundle1.OneTimeCode, "SKN-") || len(bundle1.OneTimeCode) != 13 {
		t.Fatalf("unexpected OneTimeCode format %q", bundle1.OneTimeCode)
	}
	if strings.ContainsAny(bundle1.OneTimeCode[4:], "0O1IL") {
		t.Fatalf("OneTimeCode contains ambiguous characters: %q", bundle1.OneTimeCode)
	}

	for attempt := 1; attempt <= 5; attempt++ {
		_, exErr := pm.Exchange(ctx, protocol.PairExchangeRequest{
			ClientName:            "Attacker",
			ClientPlatform:        "ios",
			OneTimeCode:           "SKN-ZZZZ-ZZZZ",
			CertFingerprintSHA256: certFP,
		})
		var rpcErr *protocol.RPCError
		if !errors.As(exErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrPairingInvalidCode {
			t.Fatalf("attempt %d: expected ErrPairingInvalidCode, got %v", attempt, exErr)
		}
	}

	// 6th attempt WITH THE REAL CODE must now fail with ErrPairingExpired (invalidated).
	_, err = pm.Exchange(ctx, protocol.PairExchangeRequest{
		ClientName:            "Legit After Lockout",
		ClientPlatform:        "ios",
		OneTimeCode:           bundle1.OneTimeCode,
		CertFingerprintSHA256: certFP,
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrPairingExpired {
		t.Fatalf("expected ErrPairingExpired after 5 failed attempts, got %v", err)
	}

	// 2. Verify 5-minute TTL expiry.
	bundle2, err := pm.CreateBundle(ctx)
	if err != nil {
		t.Fatalf("CreateBundle(2): %v", err)
	}
	now = now.Add(5*time.Minute + time.Second)
	_, err = pm.Exchange(ctx, protocol.PairExchangeRequest{
		ClientName:            "Late Client",
		ClientPlatform:        "android",
		OneTimeCode:           bundle2.OneTimeCode,
		CertFingerprintSHA256: certFP,
	})
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrPairingExpired {
		t.Fatalf("expected ErrPairingExpired after 5m TTL, got %v", err)
	}

	// 3. Valid pairing exchange + single-use consumption + token auth + revocation.
	bundle3, err := pm.CreateBundle(ctx)
	if err != nil {
		t.Fatalf("CreateBundle(3): %v", err)
	}
	resp, err := pm.Exchange(ctx, protocol.PairExchangeRequest{
		ClientName:            "iPhone 17 Pro",
		ClientPlatform:        "ios",
		OneTimeCode:           strings.ToLower(bundle3.OneTimeCode), // case-insensitive code entry
		CertFingerprintSHA256: certFP,
	})
	if err != nil {
		t.Fatalf("Exchange valid: %v", err)
	}
	if len(resp.AccessToken) != 64 {
		t.Fatalf("expected 64-hex AccessToken, got len=%d", len(resp.AccessToken))
	}

	// Reusing the same one-time code must fail immediately.
	if _, replayErr := pm.Exchange(ctx, protocol.PairExchangeRequest{
		ClientName:            "Replay",
		ClientPlatform:        "ios",
		OneTimeCode:           bundle3.OneTimeCode,
		CertFingerprintSHA256: certFP,
	}); !errors.As(replayErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrPairingExpired {
		t.Fatalf("expected single-use code to be invalidated after exchange, got %v", replayErr)
	}

	// Verify token via PairingManager / SQLite store, and wire into NewWSServerHandler authFn.
	ok, err := pm.VerifyToken(ctx, resp.AccessToken)
	if err != nil || !ok {
		t.Fatalf("VerifyToken failed: ok=%v err=%v", ok, err)
	}

	authGuard := func(r *http.Request) error {
		tok := transport.ExtractBearerToken(r)
		valid, vErr := pm.VerifyToken(r.Context(), tok)
		if vErr != nil || !valid {
			return protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "revoked or unknown paired token", nil)
		}
		return nil
	}
	req, _ := http.NewRequest(http.MethodGet, "https://100.84.12.9/ws", nil)
	req.Header.Set("Authorization", "Bearer "+resp.AccessToken)
	if err := authGuard(req); err != nil {
		t.Fatalf("authGuard rejected valid paired token: %v", err)
	}

	clients, err := pm.ListPairedClients(ctx)
	if err != nil || len(clients) != 1 || clients[0].ClientName != "iPhone 17 Pro" {
		t.Fatalf("unexpected paired clients list: %+v (err=%v)", clients, err)
	}

	if err := pm.RevokePairedClient(ctx, clients[0].ID); err != nil {
		t.Fatalf("RevokePairedClient: %v", err)
	}
	if err := authGuard(req); err == nil {
		t.Fatal("expected authGuard to reject token after RevokePairedClient")
	}
}
