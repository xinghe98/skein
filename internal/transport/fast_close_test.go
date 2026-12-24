package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport/almarelay"
	"github.com/xinghe98/skein/internal/transport/relaybridge"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWSStreamCloseNowAbortsBlackholedSocketImmediately(t *testing.T) {
	releasePeer := make(chan struct{})
	defer close(releasePeer)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		// Intentionally never read or reply to Close frames, simulating a half-open
		// blackholed socket after mobile screen-off.
		<-releasePeer
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURLFromHTTP(srv.URL), nil)
	if err != nil {
		t.Fatalf("websocket.Dial failed: %v", err)
	}

	var onCloseCalled atomic.Bool
	stream := NewWSStreamWithKeepAlive(conn, protocol.TransportWSS, 50*time.Millisecond, 2*time.Second, 2, func() error {
		onCloseCalled.Store(true)
		return nil
	})
	ws := stream.(*wsStream)

	start := time.Now()
	if err := CloseStreamNow(stream); err != nil {
		t.Fatalf("CloseStreamNow failed: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 1*time.Second {
		t.Fatalf("CloseStreamNow took %v; expected immediate abort (<1s), not 5-10s WS close handshake", elapsed)
	}
	if !onCloseCalled.Load() {
		t.Fatal("expected onClose callback to run on CloseStreamNow")
	}
	select {
	case <-ws.pingDone:
	case <-time.After(time.Second):
		t.Fatal("ping goroutine leaked after CloseStreamNow")
	}
}

type stalledRelayRawConn struct {
	closeNowCalled atomic.Bool
	closeCalled    atomic.Bool
	closedCh       chan struct{}
}

func (c *stalledRelayRawConn) ReadRaw(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closedCh:
		return nil, context.Canceled
	}
}

func (c *stalledRelayRawConn) WriteRaw(_ context.Context, _ []byte) error {
	return nil
}

func (c *stalledRelayRawConn) Close() error {
	c.closeCalled.Store(true)
	select {
	case <-c.closedCh:
	default:
		close(c.closedCh)
	}
	return nil
}

func (c *stalledRelayRawConn) CloseNow() error {
	c.closeNowCalled.Store(true)
	select {
	case <-c.closedCh:
	default:
		close(c.closedCh)
	}
	return nil
}

type stalledRelayProvider struct {
	raw *stalledRelayRawConn
}

func (p *stalledRelayProvider) Name() string { return "stalled-test-relay" }

func (p *stalledRelayProvider) DialRaw(_ context.Context, _ relaybridge.ClientConfig) (relaybridge.RawFrameConn, error) {
	return p.raw, nil
}

func (p *stalledRelayProvider) ListenRaw(_ context.Context, _ relaybridge.HostConfig) (relaybridge.RawListener, error) {
	return nil, context.Canceled
}

func TestRelayDialerClientHandshakeTimeoutBoundsStalledRelay(t *testing.T) {
	raw := &stalledRelayRawConn{closedCh: make(chan struct{})}
	dialer := &RelayDialer{
		Provider:         &stalledRelayProvider{raw: raw},
		HandshakeTimeout: 120 * time.Millisecond,
	}

	// Simulate a long 90s connectHost parent context while the relay host tunnel stalls.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	start := time.Now()
	_, err := dialer.Dial(ctx, EndpointConfig{
		HostID:      "host-relay-stall",
		PrimaryMode: protocol.TransportRelay,
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            "https://relay.example.test",
			RouteID:             "route-token-0123456789abcdef",
			HostPublicKeyX25519: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		},
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected RelayDialer.Dial to fail on stalled E2EE handshake")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("RelayDialer.Dial took %v; expected bounded HandshakeTimeout (~120ms)", elapsed)
	}
	if !raw.closeNowCalled.Load() {
		t.Fatal("expected stalled relay raw conn to be torn down via FastCloser.CloseNow()")
	}
}

func TestAlmarelayClientRawConnSupportsFastCloseNow(t *testing.T) {
	releasePeer := make(chan struct{})
	defer close(releasePeer)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		<-releasePeer
	}))
	defer srv.Close()

	provider := almarelay.NewProvider(almarelay.Options{
		PingInterval: 50 * time.Millisecond,
		PingTimeout:  2 * time.Second,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	raw, err := provider.DialRaw(ctx, relaybridge.ClientConfig{
		RelayURL:   srv.URL,
		RouteToken: "route-token-0123456789abcdef",
	})
	if err != nil {
		t.Fatalf("DialRaw failed: %v", err)
	}
	fc, ok := raw.(FastCloser)
	if !ok {
		t.Fatalf("expected almarelay clientRawConn to implement FastCloser, got %T", raw)
	}

	start := time.Now()
	if err := fc.CloseNow(); err != nil {
		t.Fatalf("CloseNow failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 1*time.Second {
		t.Fatalf("almarelay clientRawConn.CloseNow took %v; expected <1s", elapsed)
	}
}
