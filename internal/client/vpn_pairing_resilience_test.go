package client_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type funcDialer struct {
	mode protocol.TransportMode
	fn   func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error)
}

func (d *funcDialer) Mode() protocol.TransportMode { return d.mode }
func (d *funcDialer) Dial(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
	return d.fn(ctx, cfg)
}

func startPinnedWSSMock(t *testing.T, mock *mockDaemonServer, preAuthVerify func(token string) bool) (string, string) {
	t.Helper()
	cert, fp, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity: %v", err)
	}
	wsHandler := transport.NewWSServerHandler(protocol.TransportWSS, nil, mock.serveStream)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if preAuthVerify != nil {
			if tok := transport.ExtractBearerToken(r); tok != "" && !preAuthVerify(tok) {
				http.Error(w, "invalid bearer token", http.StatusUnauthorized)
				return
			}
		}
		wsHandler.ServeHTTP(w, r)
	})
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return "wss://" + strings.TrimPrefix(srv.URL, "https://") + "/ws", fp
}

// Regression test for first-pairing / re-pairing failure when the host already
// had a stale/revoked bearer token in Pool: WSS Upgrade MUST omit the stale
// Authorization header while PendingOneTimeCode is present so skeind does not
// reject the HTTP Upgrade with 401 before auth.pair runs.
func TestFirstPairingOmitsStaleTokenOnWSSUpgrade(t *testing.T) {
	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:   "host-vpnbox",
		HostName: "vpnbox",
	}, nil)
	mock := newMockDaemonServer("host-vpnbox", "vpnbox", "", pm)

	var seenUpgradeAuth atomic.Value
	wssURL, fp := startPinnedWSSMock(t, mock, func(tok string) bool {
		seenUpgradeAuth.Store(tok)
		ok, err := pm.VerifyToken(context.Background(), tok)
		return err == nil && ok
	})
	pm.UpdateEndpoint(wssURL, fp, nil, nil)

	bundle, err := pm.CreateBundle(context.Background())
	if err != nil {
		t.Fatalf("CreateBundle: %v", err)
	}

	var issuedToken atomic.Value
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnTokenIssued: func(hostID, accessToken string) {
			issuedToken.Store(accessToken)
		},
	})
	defer pool.Close()

	// Pre-register the host with a stale/revoked token (e.g. from a prior installation or revoked client).
	if err := pool.AddHost(protocol.HostInfo{
		ID:                    "host-vpnbox",
		Name:                  "vpnbox",
		Mode:                  protocol.TransportWSS,
		Address:               wssURL,
		CertFingerprintSHA256: fp,
	}, "stale-revoked-token"); err != nil {
		t.Fatalf("AddHost stale: %v", err)
	}

	host, err := pool.RegisterPairingBundle(bundle)
	if err != nil {
		t.Fatalf("RegisterPairingBundle: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, host.ID); err != nil {
		t.Fatalf("ConnectHost with stale pre-existing token failed: %v", err)
	}

	if gotAuth := seenUpgradeAuth.Load(); gotAuth != nil {
		t.Fatalf("expected no stale Authorization header during pairing Upgrade, got %q", gotAuth)
	}
	if tok, _ := issuedToken.Load().(string); tok == "" {
		t.Fatal("expected OnTokenIssued to fire with new persistent bearer token")
	}
	st, ok := pool.HostState(host.ID)
	if !ok || st.Phase != client.PhaseLive || !st.Host.Connected {
		t.Fatalf("expected PhaseLive after pairing, got ok=%v state=%+v", ok, st)
	}
}

// Regression test for first-pairing retry when a transient error occurs AFTER
// auth.pair already succeeded and consumed the single-use SKN-XXXX-XXXX code:
// re-registering the same bundle and calling ConnectHost MUST reuse the
// already-issued token instead of re-sending the consumed code (ERR_PAIRING_EXPIRED).
func TestFirstPairingConsumedCodeRetryReusesIssuedToken(t *testing.T) {
	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:   "host-retrybox",
		HostName: "retrybox",
	}, nil)
	mock := newMockDaemonServer("host-retrybox", "retrybox", "", pm)
	mock.appendEvent("sess-1", "t1", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-1",
		HostID: "host-retrybox",
		Title:  "First Pairing Session",
		Status: protocol.SessionIdle,
	})

	var replayCalls atomic.Int32
	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if replayCalls.Add(1) == 1 {
			// Simulate transient VPN failure mid-replay right after auth.pair succeeded.
			return protocol.ReplayEventsResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "simulated transient vpn reset", nil), false
		}
		return protocol.ReplayEventsResult{}, nil, false
	}

	wssURL, fp := startPinnedWSSMock(t, mock, func(tok string) bool {
		ok, err := pm.VerifyToken(context.Background(), tok)
		return err == nil && ok
	})
	pm.UpdateEndpoint(wssURL, fp, nil, nil)

	bundle, err := pm.CreateBundle(context.Background())
	if err != nil {
		t.Fatalf("CreateBundle: %v", err)
	}

	var tokenIssuedCount atomic.Int32
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnTokenIssued: func(hostID, accessToken string) {
			tokenIssuedCount.Add(1)
		},
	})
	defer pool.Close()

	host, err := pool.RegisterPairingBundle(bundle)
	if err != nil {
		t.Fatalf("RegisterPairingBundle attempt 1: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Attempt #1: auth.pair succeeds (consumes one-time code), then replay fails transiently.
	if err := pool.ConnectHost(ctx, host.ID); err == nil {
		t.Fatal("expected attempt #1 to fail on simulated transient replay error")
	}
	if got := tokenIssuedCount.Load(); got != 1 {
		t.Fatalf("expected OnTokenIssued called once during attempt #1, got %d", got)
	}

	// Attempt #2: user taps Retry with the SAME pairing bundle JSON (whose one-time code is
	// now invalidated on the daemon). Pool must NOT re-arm the consumed code and must succeed
	// directly with the issued bearer token!
	if _, err := pool.RegisterPairingBundle(bundle); err != nil {
		t.Fatalf("RegisterPairingBundle attempt 2: %v", err)
	}
	if gotPending := pool.PendingOneTimeCode(host.ID); gotPending != "" {
		t.Fatalf("expected consumed pairing code not to be re-armed, got %q", gotPending)
	}
	if err := pool.ConnectHost(ctx, host.ID); err != nil {
		t.Fatalf("attempt #2 retry with already-issued token failed: %v", err)
	}

	st, ok := pool.HostState(host.ID)
	if !ok || st.Phase != client.PhaseLive || !st.Host.Connected {
		t.Fatalf("expected PhaseLive on retry, got ok=%v state=%+v", ok, st)
	}
}

// Verify Happy Eyeballs multi-candidate WSS racing: when the primary LAN IP is
// blackholed (dead while away on VPN) and a VPN candidate IP is reachable, Pool
// races candidates staggered by 150ms, connects via the working VPN IP quickly,
// and remembers it as lastGoodWSSAddr so subsequent reconnects try VPN first.
func TestHappyEyeballsMultiCandidateWSSPrefersWorkingVPNAndRemembersLastGood(t *testing.T) {
	mock := newMockDaemonServer("host-multi", "multi-box", "tok-multi", nil)
	realVPNURL, fp := startPinnedWSSMock(t, mock, nil)
	deadLANURL := "wss://192.0.2.50:49280/ws"

	realDialer := transport.NewWSSDialer()
	var (
		mu          sync.Mutex
		dialOrder   []string
		dialAttempt int
	)
	customWSS := &funcDialer{
		mode: protocol.TransportWSS,
		fn: func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
			mu.Lock()
			dialOrder = append(dialOrder, cfg.Address)
			dialAttempt++
			mu.Unlock()
			if cfg.Address == deadLANURL {
				// Simulate silent blackhole on unreachable LAN IP until cancelled.
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return realDialer.Dial(ctx, cfg)
		},
	}

	pool := client.NewPool(client.PoolOptions{
		WSSDialer:            customWSS,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:                    "host-multi",
		Name:                  "multi-box",
		Mode:                  protocol.TransportWSS,
		Address:               deadLANURL,
		AddressCandidates:     []string{deadLANURL, realVPNURL},
		CertFingerprintSHA256: fp,
	}, "tok-multi"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	if err := pool.ConnectHost(ctx, "host-multi"); err != nil {
		t.Fatalf("ConnectHost multi-candidate: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Fatalf("expected Happy Eyeballs candidate racing to succeed well under 2s, took %v", elapsed)
	}

	// Disconnect and reconnect: lastGoodWSSAddr (realVPNURL) must now be dialed FIRST!
	if err := pool.DisconnectHost("host-multi"); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	mu.Lock()
	dialOrder = nil
	mu.Unlock()

	if err := pool.ConnectHost(ctx, "host-multi"); err != nil {
		t.Fatalf("ConnectHost #2: %v", err)
	}
	mu.Lock()
	gotSecondOrder := append([]string(nil), dialOrder...)
	mu.Unlock()
	if len(gotSecondOrder) == 0 || gotSecondOrder[0] != realVPNURL {
		t.Fatalf("expected second connect to prioritize lastGoodWSSAddr %q first, got %v", realVPNURL, gotSecondOrder)
	}
}

// Verify staggered WSS -> Relay racing starts Relay concurrently after the direct
// WSS head start (well before full WSSDialTimeout) while strictly honoring the
// security gate (cert fingerprint mismatch NEVER contacts Relay).
func TestStaggeredWSSRelayRacingAndSecurityGate(t *testing.T) {
	t.Run("staggered_relay_wins_before_full_wss_timeout_and_warms_headstart", func(t *testing.T) {
		mock := newMockDaemonServer("host-stagger", "stagger-box", "tok-stagger", nil)
		realWSSURL, fp := startPinnedWSSMock(t, mock, nil)
		realWSSDialer := transport.NewWSSDialer()

		var wssCancelled atomic.Bool
		hangingWSS := &funcDialer{
			mode: protocol.TransportWSS,
			fn: func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
				<-ctx.Done()
				wssCancelled.Store(true)
				return nil, ctx.Err()
			},
		}
		fastRelay := &funcDialer{
			mode: protocol.TransportRelay,
			fn: func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
				// Reuse local TLS mock stream to simulate a fast E2EE Relay connection.
				c := cfg
				c.Address = realWSSURL
				c.CertFingerprintSHA256 = fp
				return realWSSDialer.Dial(ctx, c)
			},
		}

		pool := client.NewPool(client.PoolOptions{
			WSSDialer:            hangingWSS,
			RelayDialer:          fastRelay,
			WSSDialTimeout:       5 * time.Second,
			DisableAutoReconnect: true,
		})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:                    "host-stagger",
			Name:                  "stagger-box",
			Mode:                  protocol.TransportWSS,
			Address:               "wss://192.0.2.99:49280/ws",
			CertFingerprintSHA256: fp,
			RelayURL:              "https://relay.example.test",
			RelayRouteID:          "rt-stagger-0123456789",
			HostPublicKeyX25519:   "dummy-pub",
		}, "tok-stagger"); err != nil {
			t.Fatalf("AddHost: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()

		// Cold connect: normal head start (~1.2s) instead of full 5s WSSDialTimeout.
		t0 := time.Now()
		if err := pool.ConnectHost(ctx, "host-stagger"); err != nil {
			t.Fatalf("ConnectHost cold relay race: %v", err)
		}
		coldDur := time.Since(t0)
		if coldDur > 3*time.Second {
			t.Fatalf("expected staggered Relay win well before 5s WSSDialTimeout, took %v", coldDur)
		}
		st, _ := pool.HostState("host-stagger")
		if st.ActiveMode != protocol.TransportRelay || st.Phase != client.PhaseLive {
			t.Fatalf("expected PhaseLive on TransportRelay, got %+v", st)
		}

		// Warm reconnect after lastLiveMode == TransportRelay: shorter ~400ms head start.
		if err := pool.DisconnectHost("host-stagger"); err != nil {
			t.Fatalf("DisconnectHost: %v", err)
		}
		t1 := time.Now()
		if err := pool.ConnectHost(ctx, "host-stagger"); err != nil {
			t.Fatalf("ConnectHost warm relay race: %v", err)
		}
		warmDur := time.Since(t1)
		if warmDur > 1500*time.Millisecond {
			t.Fatalf("expected warm Relay head start to reconnect quickly (<1.5s), took %v", warmDur)
		}
	})

	t.Run("cert_mismatch_never_contacts_relay", func(t *testing.T) {
		var relayDialCount atomic.Int32
		pinErr := protocol.NewRPCError(
			protocol.CodeFingerprintInvalid,
			protocol.ErrCertFingerprintMismatch,
			"TLS 1.3 leaf certificate fingerprint mismatch",
			map[string]any{"host": "wss://mitm.local:49280/ws", "expected": "sha256:aaa", "actual": "sha256:bbb"},
		)
		mitmWSS := &funcDialer{
			mode: protocol.TransportWSS,
			fn: func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
				time.Sleep(25 * time.Millisecond)
				return nil, pinErr
			},
		}
		spyRelay := &funcDialer{
			mode: protocol.TransportRelay,
			fn: func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
				relayDialCount.Add(1)
				return nil, errors.New("relay should never be dialed on cert mismatch")
			},
		}

		var (
			mu     sync.Mutex
			phases []client.ConnectionPhase
		)
		pool := client.NewPool(client.PoolOptions{
			WSSDialer:            mitmWSS,
			RelayDialer:          spyRelay,
			WSSDialTimeout:       4 * time.Second,
			DisableAutoReconnect: true,
			OnPhaseChange: func(st client.HostState) {
				mu.Lock()
				phases = append(phases, st.Phase)
				mu.Unlock()
			},
		})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:                    "host-sec",
			Name:                  "sec-box",
			Mode:                  protocol.TransportWSS,
			Address:               "wss://mitm.local:49280/ws",
			CertFingerprintSHA256: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			RelayURL:              "https://relay.example.test",
			RelayRouteID:          "rt-sec-0123456789abcd",
			HostPublicKeyX25519:   "dummy-pub",
		}, "tok-sec"); err != nil {
			t.Fatalf("AddHost: %v", err)
		}

		err := pool.ConnectHost(context.Background(), "host-sec")
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
			t.Fatalf("expected ErrCertFingerprintMismatch, got %v", err)
		}
		if relayDialCount.Load() != 0 {
			t.Fatalf("SECURITY VIOLATION: relay dialer called %d times after cert mismatch", relayDialCount.Load())
		}
		mu.Lock()
		defer mu.Unlock()
		if slices.Contains(phases, client.PhaseFallbackRelay) {
			t.Fatalf("SECURITY VIOLATION: emitted PhaseFallbackRelay on cert mismatch: %v", phases)
		}
	})
}

// VPN activation is a route-generation change. ResumeConnectionsForRouteChange
// cancels an in-flight dial that started before the new route and re-dials immediately.
// Ordinary ResumeConnections must not do this; see TestResumeConnectionsKeepsYoungDial.
func TestResumeConnectionsCancelsStaleInFlightDialOnVPNActivation(t *testing.T) {
	mock := newMockDaemonServer("host-vpn-resume", "vpn-resume", "tok-resume", nil)
	liveURL, fp := startPinnedWSSMock(t, mock, nil)
	realWSSDialer := transport.NewWSSDialer()

	var attempt atomic.Int32
	firstDialEntered := make(chan struct{})
	firstDialCancelled := make(chan struct{})

	flakyWSS := &funcDialer{
		mode: protocol.TransportWSS,
		fn: func(ctx context.Context, cfg transport.EndpointConfig) (transport.Stream, error) {
			n := attempt.Add(1)
			if n == 1 {
				close(firstDialEntered)
				<-ctx.Done()
				close(firstDialCancelled)
				return nil, ctx.Err()
			}
			c := cfg
			c.Address = liveURL
			return realWSSDialer.Dial(ctx, c)
		},
	}

	liveCh := make(chan struct{}, 1)
	pool := client.NewPool(client.PoolOptions{
		WSSDialer:         flakyWSS,
		ReconnectSchedule: []time.Duration{5 * time.Second},
		OnPhaseChange: func(st client.HostState) {
			if st.Host.ID == "host-vpn-resume" && st.Phase == client.PhaseLive {
				select {
				case liveCh <- struct{}{}:
				default:
				}
			}
		},
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:                    "host-vpn-resume",
		Name:                  "vpn-resume",
		Mode:                  protocol.TransportWSS,
		Address:               "wss://192.0.2.77:49280/ws",
		CertFingerprintSHA256: fp,
	}, "tok-resume"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	connectDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		connectDone <- pool.ConnectHost(ctx, "host-vpn-resume")
	}()

	select {
	case <-firstDialEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first pre-VPN dial to start")
	}

	// The pre-VPN dial is older than this route change, so it must be cancelled.
	time.Sleep(320 * time.Millisecond)
	pool.ResumeConnectionsForRouteChange(context.Background(), time.Now())

	select {
	case <-firstDialCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected ResumeConnections to cancel stale pre-VPN dial promptly")
	}

	select {
	case <-liveCh:
	case <-time.After(3 * time.Second):
		t.Fatal("expected immediate reconnect after ResumeConnections to reach PhaseLive")
	}

	select {
	case err := <-connectDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected superseded first ConnectHost to return context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for superseded first ConnectHost to exit")
	}

	st, ok := pool.HostState("host-vpn-resume")
	if !ok || st.Phase != client.PhaseLive || !st.Host.Connected {
		t.Fatalf("expected PhaseLive after VPN resume, got ok=%v state=%+v", ok, st)
	}
}

// Verify auth.handshake WSSCandidates are merged into HostInfo.AddressCandidates
// and safely deep-copied in StateSnapshot.
func TestAuthHandshakePopulatesAddressCandidates(t *testing.T) {
	mock := newMockDaemonServer("host-cands", "cands-box", "tok-cands", nil)
	primaryURL, fp := startPinnedWSSMock(t, mock, nil)
	vpnURL := "wss://10.66.66.2:49280/ws"
	mock.wssCandidates = []string{primaryURL, vpnURL}

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:                    "host-cands",
		Name:                  "cands-box",
		Mode:                  protocol.TransportWSS,
		Address:               primaryURL,
		CertFingerprintSHA256: fp,
	}, "tok-cands"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, "host-cands"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	st, ok := pool.HostState("host-cands")
	if !ok {
		t.Fatal("expected HostState for host-cands")
	}
	want := []string{primaryURL, vpnURL}
	if !slices.Equal(st.Host.AddressCandidates, want) {
		t.Fatalf("AddressCandidates = %v, want %v", st.Host.AddressCandidates, want)
	}

	// Mutating snapshot slice must not alias internal Pool state.
	snap := pool.Snapshot()
	snapHost, ok := snap.HostByID("host-cands")
	if !ok || !slices.Equal(snapHost.Host.AddressCandidates, want) {
		t.Fatalf("Snapshot AddressCandidates = %v, want %v", snapHost.Host.AddressCandidates, want)
	}
	snapHost.Host.AddressCandidates[0] = "mutated"
	stAfter, _ := pool.HostState("host-cands")
	if !slices.Equal(stAfter.Host.AddressCandidates, want) {
		t.Fatalf("internal Pool AddressCandidates mutated through snapshot: %v", stAfter.Host.AddressCandidates)
	}
}
