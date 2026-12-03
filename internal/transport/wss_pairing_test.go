package transport_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
