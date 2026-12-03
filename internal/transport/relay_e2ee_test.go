package transport_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestRelayE2EEFullRoundTripWrongStaticKeyAndFallbackRegistry(t *testing.T) {
	idPath := filepath.Join(t.TempDir(), "relay_identity.json")
	hostID, err := transport.EnsureRelayIdentity(idPath)
	if err != nil {
		t.Fatalf("EnsureRelayIdentity(create): %v", err)
	}
	reloadedID, err := transport.EnsureRelayIdentity(idPath)
	if err != nil || reloadedID.PublicKeyX25519 != hostID.PublicKeyX25519 || reloadedID.PrivateKeyX25519 != hostID.PrivateKeyX25519 {
		t.Fatalf("EnsureRelayIdentity(reload) mismatch: got %+v want %+v err=%v", reloadedID, hostID, err)
	}

	hub := relay.NewHub(32)
	relaySrv := httptest.NewServer(relay.NewWSHandler(hub))
	defer relaySrv.Close()
	relayWSURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// 1. Start RelayHostListener echoing JSON-RPC frames over E2EE.
	listenerCtx, stopListener := context.WithCancel(ctx)
	defer stopListener()

	listener := transport.NewRelayHostListener(relayWSURL, hostID, func(sCtx context.Context, s transport.Stream) {
		for {
			msg, rErr := s.ReadFrame(sCtx)
			if rErr != nil {
				return
			}
			if wErr := s.WriteFrame(sCtx, append([]byte("e2ee-echo:"), msg...)); wErr != nil {
				return
			}
		}
	})
	go func() { _ = listener.Serve(listenerCtx) }()

	// Wait briefly until host binds route in hub.
	deadline := time.Now().Add(2 * time.Second)
	for hub.ActiveRoutes() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hub.ActiveRoutes() != 1 {
		t.Fatalf("expected 1 active relay route, got %d", hub.ActiveRoutes())
	}

	// 2. Test NewDefaultRegistry automatic fallback from unreachable WSS -> real E2EE Relay!
	reg := transport.NewDefaultRegistry()
	if !reg.Has(protocol.TransportLocal) || !reg.Has(protocol.TransportSSH) ||
		!reg.Has(protocol.TransportWSS) || !reg.Has(protocol.TransportRelay) {
		t.Fatal("NewDefaultRegistry missing one or more transport dialers")
	}

	clientStream, err := reg.Connect(ctx, transport.EndpointConfig{
		HostID:                "home-workstation",
		PrimaryMode:           protocol.TransportWSS,
		Address:               "wss://127.0.0.1:1/ws", // Closed port -> triggers automatic E2EE Relay fallback
		CertFingerprintSHA256: "sha256:" + strings.Repeat("c", 64),
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            relayWSURL,
			RouteID:             hostID.RouteID,
			HostPublicKeyX25519: hostID.PublicKeyX25519,
		},
	})
	if err != nil {
		t.Fatalf("Registry.Connect via E2EE Relay fallback failed: %v", err)
	}

	if clientStream.Mode() != protocol.TransportRelay {
		t.Fatalf("Mode() = %q, want %q", clientStream.Mode(), protocol.TransportRelay)
	}

	for i := 0; i < 3; i++ {
		payload := []byte(`{"jsonrpc":"2.0","id":1,"method":"daemon.ping"}`)
		if err := clientStream.WriteFrame(ctx, payload); err != nil {
			t.Fatalf("WriteFrame(%d): %v", i, err)
		}
		reply, err := clientStream.ReadFrame(ctx)
		if err != nil {
			t.Fatalf("ReadFrame(%d): %v", i, err)
		}
		if string(reply) != "e2ee-echo:"+string(payload) {
			t.Fatalf("unexpected E2EE decrypted payload %q", string(reply))
		}
	}
	_ = clientStream.Close()

	// 3. Wrong HostStaticPub pinned by client -> must abort with ErrRelayE2EEAuthFailed and exact Args!
	otherHostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}
	wrongRoute := "rt_wrongstatic0123456789abcd"
	hostDone := make(chan error, 1)
	go func() {
		s, hErr := transport.AcceptRelayStream(ctx, relayWSURL, wrongRoute, hostID, nil)
		if s != nil {
			_ = s.Close()
		}
		hostDone <- hErr
	}()

	deadline = time.Now().Add(2 * time.Second)
	for hub.ActiveRoutes() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// Small wait to ensure wrongRoute is bound by AcceptRelayStream.
	time.Sleep(30 * time.Millisecond)

	relayDialer := transport.NewRelayDialer()
	_, err = relayDialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "impersonated-host",
		PrimaryMode: protocol.TransportRelay,
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            relayWSURL,
			RouteID:             wrongRoute,
			HostPublicKeyX25519: otherHostID.PublicKeyX25519,
		},
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
		t.Fatalf("expected ErrRelayE2EEAuthFailed on wrong HostStaticPub, got %v", err)
	}
	if rpcErr.Args["host"] != "impersonated-host" ||
		rpcErr.Args["expected"] != otherHostID.PublicKeyX25519 ||
		rpcErr.Args["actual"] != hostID.PublicKeyX25519 {
		t.Fatalf("unexpected ErrRelayE2EEAuthFailed Args: %+v", rpcErr.Args)
	}
	<-hostDone
}

// TestRelayE2EETamperReplayAndReflectionRejection spins up an adversarial relay
// that records post-handshake ciphertext frames and injects replayed seq, tampered
// ciphertext, or reflected sender role frames to verify cryptographic rejection.
func TestRelayE2EETamperReplayAndReflectionRejection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	hostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

	type attackKind int
	const (
		attackTamperCiphertext attackKind = iota
		attackReplaySeq
		attackReflectToSender
	)

	runAttack := func(t *testing.T, kind attackKind) {
		t.Helper()
		var (
			mu         sync.Mutex
			hostConn   *websocket.Conn
			clientConn *websocket.Conn
		)

		advRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, aErr := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if aErr != nil {
				return
			}
			defer func() { _ = c.CloseNow() }()

			_, bindRaw, rErr := c.Read(r.Context())
			if rErr != nil {
				return
			}
			var bind protocol.RelayEnvelope
			_ = json.Unmarshal(bindRaw, &bind)

			mu.Lock()
			if bind.Role == protocol.RelayRoleHost {
				hostConn = c
			} else {
				clientConn = c
			}
			hc, cc := hostConn, clientConn
			mu.Unlock()

			if hc != nil && cc != nil {
				ready, _ := json.Marshal(protocol.RelayEnvelope{
					SchemaVersion: protocol.SchemaVersion,
					Type:          protocol.RelayFrameReady,
					RouteID:       bind.RouteID,
				})
				_ = hc.Write(r.Context(), websocket.MessageText, ready)
				_ = cc.Write(r.Context(), websocket.MessageText, ready)
			}

			for {
				_, raw, loopErr := c.Read(r.Context())
				if loopErr != nil {
					return
				}
				var env protocol.RelayEnvelope
				_ = json.Unmarshal(raw, &env)

				mu.Lock()
				dst := hostConn
				if bind.Role == protocol.RelayRoleHost {
					dst = clientConn
				}
				mu.Unlock()
				if dst == nil {
					continue
				}

				// Handshake envelopes have Seq == 0; forward untouched so handshake completes.
				if env.Seq == 0 {
					_ = dst.Write(r.Context(), websocket.MessageText, raw)
					continue
				}

				switch kind {
				case attackTamperCiphertext:
					ct, _ := base64.RawURLEncoding.DecodeString(env.Ciphertext)
					ct[0] ^= 0xff
					env.Ciphertext = base64.RawURLEncoding.EncodeToString(ct)
					tamperedRaw, _ := json.Marshal(env)
					_ = dst.Write(r.Context(), websocket.MessageText, tamperedRaw)

				case attackReplaySeq:
					// Deliver seq=1 once, then immediately replay the exact same seq=1 frame!
					_ = dst.Write(r.Context(), websocket.MessageText, raw)
					_ = dst.Write(r.Context(), websocket.MessageText, raw)

				case attackReflectToSender:
					// Reflect client's own ciphertext frame back to client!
					_ = c.Write(r.Context(), websocket.MessageText, raw)
				}
			}
		}))
		defer advRelay.Close()

		wsURL := "ws" + strings.TrimPrefix(advRelay.URL, "http")
		hostStreamCh := make(chan transport.Stream, 1)
		hostErrCh := make(chan error, 1)
		go func() {
			s, hErr := transport.AcceptRelayStream(ctx, wsURL, hostID.RouteID, hostID, nil)
			if hErr != nil {
				hostErrCh <- hErr
				return
			}
			hostStreamCh <- s
		}()

		time.Sleep(25 * time.Millisecond)

		clientStream, dErr := transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
			HostID:      "devbox",
			PrimaryMode: protocol.TransportRelay,
			RelayFallback: &protocol.RelayEndpoint{
				RelayURL:            wsURL,
				RouteID:             hostID.RouteID,
				HostPublicKeyX25519: hostID.PublicKeyX25519,
			},
		})
		if dErr != nil {
			t.Fatalf("client Dial failed before data attack: %v", dErr)
		}
		defer func() { _ = clientStream.Close() }()

		var hostStream transport.Stream
		select {
		case hostStream = <-hostStreamCh:
			defer func() { _ = hostStream.Close() }()
		case hErr := <-hostErrCh:
			t.Fatalf("host handshake failed: %v", hErr)
		}

		if err := clientStream.WriteFrame(ctx, []byte("secret-rpc-frame")); err != nil {
			t.Fatalf("client WriteFrame: %v", err)
		}

		switch kind {
		case attackTamperCiphertext:
			_, rErr := hostStream.ReadFrame(ctx)
			var rpcErr *protocol.RPCError
			if !errors.As(rErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
				t.Fatalf("expected ErrRelayE2EEAuthFailed on tampered ciphertext, got %v", rErr)
			}

		case attackReplaySeq:
			first, rErr := hostStream.ReadFrame(ctx)
			if rErr != nil || string(first) != "secret-rpc-frame" {
				t.Fatalf("expected first seq=1 frame to decrypt cleanly, got %q (err=%v)", string(first), rErr)
			}
			_, replayErr := hostStream.ReadFrame(ctx)
			var rpcErr *protocol.RPCError
			if !errors.As(replayErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
				t.Fatalf("expected ErrRelayE2EEAuthFailed on replayed seq=1, got %v", replayErr)
			}

		case attackReflectToSender:
			_, reflectErr := clientStream.ReadFrame(ctx)
			var rpcErr *protocol.RPCError
			if !errors.As(reflectErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
				t.Fatalf("expected ErrRelayE2EEAuthFailed on reflected frame, got %v", reflectErr)
			}
		}
	}

	t.Run("TamperedCiphertextRejected", func(t *testing.T) {
		runAttack(t, attackTamperCiphertext)
	})
	t.Run("ReplaySeqRejected", func(t *testing.T) {
		runAttack(t, attackReplaySeq)
	})
	t.Run("ReflectedDirectionRejected", func(t *testing.T) {
		runAttack(t, attackReflectToSender)
	})
}

func TestRelayHostListenerContinuesAfterHandshakeFailure(t *testing.T) {
	hostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity(host): %v", err)
	}
	wrongHostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity(wrong): %v", err)
	}

	// Invalid static config must return immediately without looping.
	badListener := transport.NewRelayHostListener("", hostID, nil)
	if err := badListener.Serve(context.Background()); err == nil {
		t.Fatal("expected Serve to reject empty relay URL immediately")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrInvalidParams {
			t.Fatalf("expected ErrInvalidParams for bad config, got %v", err)
		}
	}

	hub := relay.NewHub(32)
	relaySrv := httptest.NewServer(relay.NewWSHandler(hub))
	defer relaySrv.Close()
	relayWSURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	listenerCtx, stopListener := context.WithCancel(ctx)
	defer stopListener()

	listener := transport.NewRelayHostListener(relayWSURL, hostID, func(sCtx context.Context, s transport.Stream) {
		for {
			msg, rErr := s.ReadFrame(sCtx)
			if rErr != nil {
				return
			}
			if wErr := s.WriteFrame(sCtx, append([]byte("recovered:"), msg...)); wErr != nil {
				return
			}
		}
	})

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- listener.Serve(listenerCtx)
	}()

	waitForActiveRoutes := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for hub.ActiveRoutes() != want && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if hub.ActiveRoutes() != want {
			t.Fatalf("expected %d active route(s), got %d", want, hub.ActiveRoutes())
		}
	}

	waitForActiveRoutes(1)

	// 1. First client presents wrong pinned host key -> handshake fails on both sides.
	dialer := transport.NewRelayDialer()
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "devbox",
		PrimaryMode: protocol.TransportRelay,
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            relayWSURL,
			RouteID:             hostID.RouteID,
			HostPublicKeyX25519: wrongHostID.PublicKeyX25519,
		},
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
		t.Fatalf("expected ErrRelayE2EEAuthFailed on first attempt, got %v", err)
	}

	// Ensure listener did NOT exit after handshake failure and let Serve complete
	// its backoff + fresh host bind before dialing the second valid client.
	select {
	case serveErr := <-serveErrCh:
		t.Fatalf("RelayHostListener.Serve exited unexpectedly after handshake failure: %v", serveErr)
	default:
	}

	// 2. Second attempt with valid host public key connects and exchanges RPC frames cleanly.
	var stream transport.Stream
	rebindDeadline := time.Now().Add(2 * time.Second)
	for {
		select {
		case serveErr := <-serveErrCh:
			t.Fatalf("RelayHostListener.Serve exited unexpectedly while rebinding: %v", serveErr)
		default:
		}
		stream, err = dialer.Dial(ctx, transport.EndpointConfig{
			HostID:      "devbox",
			PrimaryMode: protocol.TransportRelay,
			RelayFallback: &protocol.RelayEndpoint{
				RelayURL:            relayWSURL,
				RouteID:             hostID.RouteID,
				HostPublicKeyX25519: hostID.PublicKeyX25519,
			},
		})
		if err == nil {
			break
		}
		var dialRPCErr *protocol.RPCError
		if errors.As(err, &dialRPCErr) && dialRPCErr.ErrorCode == protocol.ErrRelayRouteNotFound && time.Now().Before(rebindDeadline) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		t.Fatalf("second valid Dial after failed handshake failed: %v", err)
	}

	payload := []byte(`{"jsonrpc":"2.0","id":42,"method":"daemon.ping"}`)
	if err := stream.WriteFrame(ctx, payload); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	reply, err := stream.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if string(reply) != "recovered:"+string(payload) {
		t.Fatalf("unexpected reply %q", string(reply))
	}
	_ = stream.Close()

	// Cancel listener context -> Serve must return nil.
	stopListener()
	select {
	case serveErr := <-serveErrCh:
		if serveErr != nil {
			t.Fatalf("expected nil from Serve on ctx cancel, got %v", serveErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RelayHostListener.Serve to exit on ctx cancel")
	}
}
