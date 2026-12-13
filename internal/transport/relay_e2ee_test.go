package transport_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/pkg/protocol"
)

// memRawConn is a pure in-memory RawFrameConn pair used to test E2EE framing,
// tampering, replay, reflection, and custom RelayProvider decoupling without
// any network socket or concrete relay protocol dependency.
type memRawConn struct {
	rx        <-chan []byte
	tx        chan<- []byte
	selfClose func()
	peerClose func()
	closed    chan struct{}
	intercept func(payload []byte, forward func([]byte), reflect func([]byte))
	selfRx    chan<- []byte
}

func newMemRawPair(interceptC2H func(payload []byte, forward func([]byte), reflect func([]byte))) (clientRaw, hostRaw *memRawConn) {
	c2h := make(chan []byte, 32)
	h2c := make(chan []byte, 32)
	cClosed := make(chan struct{})
	hClosed := make(chan struct{})

	var cOnce, hOnce sync.Once
	closeClient := func() { cOnce.Do(func() { close(cClosed) }) }
	closeHost := func() { hOnce.Do(func() { close(hClosed) }) }

	clientRaw = &memRawConn{
		rx:        h2c,
		tx:        c2h,
		selfRx:    h2c,
		selfClose: closeClient,
		peerClose: closeHost,
		closed:    cClosed,
		intercept: interceptC2H,
	}
	hostRaw = &memRawConn{
		rx:        c2h,
		tx:        h2c,
		selfRx:    c2h,
		selfClose: closeHost,
		peerClose: closeClient,
		closed:    hClosed,
	}
	return clientRaw, hostRaw
}

func (m *memRawConn) ReadRaw(ctx context.Context) ([]byte, error) {
	select {
	case msg := <-m.rx:
		return bytes.Clone(msg), nil
	case <-m.closed:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *memRawConn) WriteRaw(ctx context.Context, payload []byte) error {
	select {
	case <-m.closed:
		return io.EOF
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	cp := bytes.Clone(payload)
	sendTo := func(ch chan<- []byte, data []byte) {
		select {
		case ch <- bytes.Clone(data):
		case <-m.closed:
		case <-ctx.Done():
		}
	}
	if m.intercept != nil {
		m.intercept(cp, func(b []byte) { sendTo(m.tx, b) }, func(b []byte) { sendTo(m.selfRx, b) })
		return nil
	}
	sendTo(m.tx, cp)
	return nil
}

func (m *memRawConn) Close() error {
	if m.selfClose != nil {
		m.selfClose()
	}
	if m.peerClose != nil {
		m.peerClose()
	}
	return nil
}

// stubMemoryRelayProvider proves complete decoupling: transport.RelayDialer and
// transport.RelayHostListener work over ANY RelayProvider without alma-relay.
type stubMemoryRelayProvider struct {
	mu       sync.Mutex
	acceptCh chan transport.RawFrameConn
	dialed   atomic.Int32
}

func newStubMemoryRelayProvider() *stubMemoryRelayProvider {
	return &stubMemoryRelayProvider{acceptCh: make(chan transport.RawFrameConn, 16)}
}

func (p *stubMemoryRelayProvider) Name() string { return "mem-stub" }

func (p *stubMemoryRelayProvider) DialRaw(_ context.Context, _ transport.RelayClientConfig) (transport.RawFrameConn, error) {
	p.dialed.Add(1)
	c, h := newMemRawPair(nil)
	p.acceptCh <- h
	return c, nil
}

func (p *stubMemoryRelayProvider) ListenRaw(_ context.Context, _ transport.RelayHostConfig) (transport.RelayRawListener, error) {
	return &stubMemoryListener{acceptCh: p.acceptCh, closed: make(chan struct{})}, nil
}

type stubMemoryListener struct {
	acceptCh  chan transport.RawFrameConn
	closed    chan struct{}
	closeOnce sync.Once
}

func (l *stubMemoryListener) AcceptRaw(ctx context.Context) (transport.RawFrameConn, error) {
	select {
	case c := <-l.acceptCh:
		return c, nil
	case <-l.closed:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *stubMemoryListener) Close() error {
	l.closeOnce.Do(func() { close(l.closed) })
	return nil
}

func TestRelayE2EEFullRoundTripMultiplexingWrongStaticKeyAndFallbackRegistry(t *testing.T) {
	idPath := filepath.Join(t.TempDir(), "relay_identity.json")
	hostID, err := transport.EnsureRelayIdentity(idPath)
	if err != nil {
		t.Fatalf("EnsureRelayIdentity(create): %v", err)
	}
	reloadedID, err := transport.EnsureRelayIdentity(idPath)
	if err != nil || reloadedID.PublicKeyX25519 != hostID.PublicKeyX25519 || reloadedID.PrivateKeyX25519 != hostID.PrivateKeyX25519 {
		t.Fatalf("EnsureRelayIdentity(reload) mismatch: got %+v want %+v err=%v", reloadedID, hostID, err)
	}

	relaySrv := relaytest.New(relaytest.Options{
		RegistrationKey: "test-secret-key",
	})
	defer relaySrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Start RelayHostListener echoing JSON-RPC frames over yetone/alma-relay + E2EE.
	listenerCtx, stopListener := context.WithCancel(ctx)
	defer stopListener()

	var connectedInfo atomic.Value
	listener := transport.NewRelayHostListener(relaySrv.URL(), hostID, func(sCtx context.Context, s transport.Stream) {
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
	listener.HostName = "home-workstation"
	listener.Version = "0.1.0-test"
	listener.AuthKey = "test-secret-key"
	listener.OnConnected = func(info transport.RelayConnectionInfo) {
		connectedInfo.Store(info)
	}

	serveErrCh := make(chan error, 1)
	go func() { serveErrCh <- listener.Serve(listenerCtx) }()

	if !relaySrv.WaitForAgent(3 * time.Second) {
		t.Fatal("timed out waiting for alma-relay host registration")
	}

	// Verify plaintext HTTP probing through alma-relay is strictly rejected with 403!
	httpResp, err := http.Get(relaySrv.URL() + "/c/" + hostID.RouteID + "/api/secret")
	if err != nil {
		t.Fatalf("GET plaintext relay path: %v", err)
	}
	_ = httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on plaintext HTTP probe, got %d", httpResp.StatusCode)
	}

	// 2. Test NewDefaultRegistry automatic fallback from unreachable WSS -> real E2EE Relay!
	reg := transport.NewDefaultRegistry()
	if !reg.Has(protocol.TransportLocal) || !reg.Has(protocol.TransportSSH) ||
		!reg.Has(protocol.TransportWSS) || !reg.Has(protocol.TransportRelay) {
		t.Fatal("NewDefaultRegistry missing one or more transport dialers")
	}

	// 3. Test 3 concurrent multiplexed E2EE clients sharing ONE outbound host tunnel!
	var wg sync.WaitGroup
	errCh := make(chan error, 3)
	for cIdx := 0; cIdx < 3; cIdx++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cs, dErr := reg.Connect(ctx, transport.EndpointConfig{
				HostID:                "home-workstation",
				PrimaryMode:           protocol.TransportWSS,
				Address:               "wss://127.0.0.1:1/ws", // Closed port -> triggers automatic E2EE Relay fallback
				CertFingerprintSHA256: "sha256:" + strings.Repeat("c", 64),
				RelayFallback: &protocol.RelayEndpoint{
					RelayURL:            relaySrv.URL(),
					RouteID:             hostID.RouteID,
					HostPublicKeyX25519: hostID.PublicKeyX25519,
				},
			})
			if dErr != nil {
				errCh <- fmt.Errorf("client %d Connect: %w", idx, dErr)
				return
			}
			defer func() { _ = cs.Close() }()
			if cs.Mode() != protocol.TransportRelay {
				errCh <- fmt.Errorf("client %d Mode()=%q, want relay", idx, cs.Mode())
				return
			}
			for j := 0; j < 3; j++ {
				payload := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"client":%d,"method":"daemon.ping"}`, j, idx))
				if wErr := cs.WriteFrame(ctx, payload); wErr != nil {
					errCh <- fmt.Errorf("client %d WriteFrame(%d): %w", idx, j, wErr)
					return
				}
				reply, rErr := cs.ReadFrame(ctx)
				if rErr != nil {
					errCh <- fmt.Errorf("client %d ReadFrame(%d): %w", idx, j, rErr)
					return
				}
				if string(reply) != "e2ee-echo:"+string(payload) {
					errCh <- fmt.Errorf("client %d unexpected E2EE payload %q", idx, string(reply))
					return
				}
			}
		}(cIdx)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatal(e)
	}

	// 4. Wrong HostStaticPub pinned by client -> must abort with ErrRelayE2EEAuthFailed and exact Args,
	// while the host listener stays healthy and serves the next valid client immediately!
	otherHostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}
	relayDialer := transport.NewRelayDialer()
	_, err = relayDialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "impersonated-host",
		PrimaryMode: protocol.TransportRelay,
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            relaySrv.URL(),
			RouteID:             hostID.RouteID,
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

	// Subsequent valid client still connects immediately over the same outbound host tunnel.
	validStream, err := relayDialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "home-workstation",
		PrimaryMode: protocol.TransportRelay,
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            relaySrv.URL(),
			RouteID:             hostID.RouteID,
			HostPublicKeyX25519: hostID.PublicKeyX25519,
		},
	})
	if err != nil {
		t.Fatalf("valid Dial after failed handshake: %v", err)
	}
	if err := validStream.WriteFrame(ctx, []byte("still-alive")); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	got, err := validStream.ReadFrame(ctx)
	if err != nil || string(got) != "e2ee-echo:still-alive" {
		t.Fatalf("ReadFrame after recovery: got %q err=%v", string(got), err)
	}
	_ = validStream.Close()

	stopListener()
	select {
	case sErr := <-serveErrCh:
		if sErr != nil {
			t.Fatalf("expected nil from Serve on ctx cancel, got %v", sErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for RelayHostListener.Serve to exit on ctx cancel")
	}
}

// TestRelayE2EETamperReplayAndReflectionRejection verifies cryptographic rejection
// directly over an adversarial in-memory RawFrameConn (zero relay server coupling).
func TestRelayE2EETamperReplayAndReflectionRejection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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

		intercept := func(payload []byte, forward func([]byte), reflect func([]byte)) {
			// Pass handshake frames (0x01, 0x02, 0x03) untouched; attack only 0x10 data frames.
			if len(payload) == 0 || payload[0] != 0x10 {
				forward(payload)
				return
			}
			switch kind {
			case attackTamperCiphertext:
				tampered := bytes.Clone(payload)
				tampered[len(tampered)-1] ^= 0xff
				forward(tampered)
			case attackReplaySeq:
				forward(payload)
				forward(payload)
			case attackReflectToSender:
				reflect(payload)
			}
		}

		clientRaw, hostRaw := newMemRawPair(intercept)
		defer func() {
			_ = clientRaw.Close()
			_ = hostRaw.Close()
		}()

		hostStreamCh := make(chan transport.Stream, 1)
		hostErrCh := make(chan error, 1)
		go func() {
			s, hErr := transport.UpgradeHostE2EE(ctx, hostRaw, hostID.RouteID, hostID)
			if hErr != nil {
				hostErrCh <- hErr
				return
			}
			hostStreamCh <- s
		}()

		clientStream, dErr := transport.UpgradeClientE2EE(ctx, clientRaw, hostID.RouteID, "devbox", hostID.PublicKeyX25519)
		if dErr != nil {
			t.Fatalf("UpgradeClientE2EE: %v", dErr)
		}
		defer func() { _ = clientStream.Close() }()

		var hostStream transport.Stream
		select {
		case hostStream = <-hostStreamCh:
			defer func() { _ = hostStream.Close() }()
		case hErr := <-hostErrCh:
			t.Fatalf("UpgradeHostE2EE: %v", hErr)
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

func TestRelayDecoupledCustomProviderAndInvalidConfig(t *testing.T) {
	hostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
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

	// Verify swapping in a non-alma-relay custom RelayProvider works seamlessly
	// with zero changes to E2EE, RelayDialer, RelayHostListener, or Registry!
	customProvider := newStubMemoryRelayProvider()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listenerCtx, stopListener := context.WithCancel(ctx)
	defer stopListener()

	listener := transport.NewRelayHostListener("https://custom.relay.invalid", hostID, func(sCtx context.Context, s transport.Stream) {
		msg, rErr := s.ReadFrame(sCtx)
		if rErr == nil {
			_ = s.WriteFrame(sCtx, append([]byte("custom:"), msg...))
		}
	})
	listener.Provider = customProvider
	serveDone := make(chan error, 1)
	go func() { serveDone <- listener.Serve(listenerCtx) }()

	reg := transport.NewDefaultRegistry(transport.WithRelayProvider(customProvider))
	stream, err := reg.Connect(ctx, transport.EndpointConfig{
		HostID:      "custom-box",
		PrimaryMode: protocol.TransportRelay,
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            "https://custom.relay.invalid",
			RouteID:             hostID.RouteID,
			HostPublicKeyX25519: hostID.PublicKeyX25519,
		},
	})
	if err != nil {
		t.Fatalf("Connect over custom RelayProvider: %v", err)
	}
	if err := stream.WriteFrame(ctx, []byte("hello-decoupled")); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	reply, err := stream.ReadFrame(ctx)
	if err != nil || string(reply) != "custom:hello-decoupled" {
		t.Fatalf("unexpected reply %q (err=%v)", string(reply), err)
	}
	_ = stream.Close()

	if customProvider.dialed.Load() != 1 {
		t.Fatalf("expected custom RelayProvider DialRaw called once, got %d", customProvider.dialed.Load())
	}

	stopListener()
	if sErr := <-serveDone; sErr != nil {
		t.Fatalf("expected nil on listener cancel, got %v", sErr)
	}
}

func TestRelayHostListenerSendPushEndToEndAndUnsupported(t *testing.T) {
	hostID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

	// 1. Disconnected listener returns ERR_RELAY_UNREACHABLE and HasActiveRaw() == false.
	unstarted := transport.NewRelayHostListener("https://relay.example.invalid", hostID, nil)
	if unstarted.HasActiveRaw() {
		t.Fatal("expected unstarted RelayHostListener.HasActiveRaw() == false")
	}
	_, _, err = unstarted.SendPush(context.Background(), []transport.RelayPushNotification{{Token: "tok-1"}})
	if !protocol.IsErrorCode(err, protocol.ErrRelayUnreachable) {
		t.Fatalf("expected ErrRelayUnreachable on disconnected listener, got %v", err)
	}

	// 2. End-to-end SendPush through yetone/alma-relay (relaytest) with PushHandler.
	var (
		mu       sync.Mutex
		received []transport.RelayPushNotification
	)
	relaySrv := relaytest.New(relaytest.Options{
		PushHandler: func(notifications []transport.RelayPushNotification) ([]transport.RelayPushResult, bool) {
			mu.Lock()
			received = append(received, notifications...)
			mu.Unlock()
			out := make([]transport.RelayPushResult, 0, len(notifications))
			for _, n := range notifications {
				out = append(out, transport.RelayPushResult{
					Token:  n.Token,
					Status: 200,
				})
			}
			return out, false
		},
	})
	defer relaySrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	listenerCtx, stopListener := context.WithCancel(ctx)
	listener := transport.NewRelayHostListener(relaySrv.URL(), hostID, nil)
	serveDone := make(chan error, 1)
	go func() { serveDone <- listener.Serve(listenerCtx) }()

	if !relaySrv.WaitForAgent(3 * time.Second) {
		t.Fatal("timed out waiting for relay host registration")
	}
	if !listener.HasActiveRaw() {
		t.Fatal("expected HasActiveRaw() == true while Serve is active")
	}

	results, unsupported, err := listener.SendPush(ctx, []transport.RelayPushNotification{
		{
			Platform:    "apns",
			Token:       "apns-tok-e2e",
			Environment: "production",
			PushType:    "alert",
			Topic:       "dev.skein.mobile",
			Payload:     map[string]any{"aps": map[string]any{"alert": map[string]any{"title": "Skein"}}},
		},
	})
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}
	if unsupported {
		t.Fatal("expected unsupported=false when relay PushHandler supports push")
	}
	if len(results) != 1 || results[0].Token != "apns-tok-e2e" || results[0].Status != 200 {
		t.Fatalf("unexpected SendPush results: %+v", results)
	}
	mu.Lock()
	recLen := len(received)
	mu.Unlock()
	if recLen != 1 {
		t.Fatalf("expected 1 push delivered to relaytest, got %d", recLen)
	}

	stopListener()
	if sErr := <-serveDone; sErr != nil {
		t.Fatalf("Serve exit err: %v", sErr)
	}
	if listener.HasActiveRaw() {
		t.Fatal("expected HasActiveRaw() == false after Serve exits")
	}
	_, _, err = listener.SendPush(ctx, []transport.RelayPushNotification{{Token: "tok-after-stop"}})
	if !protocol.IsErrorCode(err, protocol.ErrRelayUnreachable) {
		t.Fatalf("expected ErrRelayUnreachable after stop, got %v", err)
	}

	// 3. Active RawListener that does not implement RelayPushSender returns (nil, true, nil).
	customProvider := newStubMemoryRelayProvider()
	customCtx, stopCustom := context.WithCancel(ctx)
	customListener := transport.NewRelayHostListener("https://custom.relay.invalid", hostID, nil)
	customListener.Provider = customProvider
	customDone := make(chan error, 1)
	go func() { customDone <- customListener.Serve(customCtx) }()

	deadline := time.Now().Add(2 * time.Second)
	for !customListener.HasActiveRaw() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !customListener.HasActiveRaw() {
		t.Fatal("timed out waiting for custom RelayHostListener.HasActiveRaw()")
	}
	customRes, customUnsupported, customErr := customListener.SendPush(ctx, []transport.RelayPushNotification{{Token: "tok-custom"}})
	if customErr != nil || !customUnsupported || customRes != nil {
		t.Fatalf("expected (nil, true, nil) for non-PushSender RawListener, got (%+v, %v, %v)", customRes, customUnsupported, customErr)
	}
	stopCustom()
	if sErr := <-customDone; sErr != nil {
		t.Fatalf("custom Serve exit err: %v", sErr)
	}
}
