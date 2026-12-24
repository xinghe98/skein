package almarelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/xinghe98/skein/internal/transport/relaybridge"
	"github.com/xinghe98/skein/pkg/protocol"
)

func newIsolatedHTTPClient() (*http.Client, func()) {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
	}
	return &http.Client{Transport: tr}, tr.CloseIdleConnections
}

// DialRaw dials a client-side raw frame channel through a yetone/alma-relay
// server at /c/<routeToken><tunnelPath>.
func (p *Provider) DialRaw(ctx context.Context, cfg relaybridge.ClientConfig) (relaybridge.RawFrameConn, error) {
	targetURL, err := ClientWSURL(cfg.RelayURL, cfg.RouteToken, p.opts.TunnelPath)
	if err != nil {
		return nil, err
	}

	httpClient := cfg.HTTPClient
	var closeIdle func()
	if httpClient == nil {
		httpClient, closeIdle = newIsolatedHTTPClient()
	}
	dialOpts := &websocket.DialOptions{HTTPClient: httpClient}

	conn, resp, err := websocket.Dial(ctx, targetURL, dialOpts)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}
		if closeIdle != nil {
			closeIdle()
		}
		if resp != nil && resp.StatusCode == http.StatusBadGateway {
			return nil, protocol.NewRPCError(
				protocol.CodeRelayError,
				protocol.ErrRelayRouteNotFound,
				fmt.Sprintf("relay route not found or host offline (HTTP 502): %v", err),
				map[string]any{
					"relay_url": cfg.RelayURL,
					"route_id":  cfg.RouteToken,
				},
			)
		}
		return nil, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			fmt.Sprintf("relay dial failed: %v", err),
			map[string]any{
				"relay_url": cfg.RelayURL,
			},
		)
	}

	conn.SetReadLimit(MaxClientMessageBytes)
	return newClientRawConn(conn, p.opts, closeIdle), nil
}

type clientRawConn struct {
	conn       *websocket.Conn
	writeMu    sync.Mutex
	onClose    func()
	pingCancel context.CancelFunc
	pingDone   chan struct{}
	closeOnce  sync.Once
	closeErr   error
}

var _ relaybridge.RawFrameConn = (*clientRawConn)(nil)

func newClientRawConn(conn *websocket.Conn, opts Options, onClose func()) *clientRawConn {
	c := &clientRawConn{
		conn:    conn,
		onClose: onClose,
	}
	if opts.PingInterval > 0 {
		pingCtx, pingCancel := context.WithCancel(context.Background())
		c.pingCancel = pingCancel
		c.pingDone = make(chan struct{})
		go func() {
			defer close(c.pingDone)
			runWSPingLoop(pingCtx, conn, opts.PingInterval, opts.PingTimeout, opts.PingMaxMiss, func() {
				_ = conn.CloseNow()
			})
		}()
	}
	return c
}

func (c *clientRawConn) ReadRaw(ctx context.Context) ([]byte, error) {
	_, data, err := c.conn.Read(ctx)
	if err != nil {
		switch websocket.CloseStatus(err) {
		case websocket.StatusNormalClosure, websocket.StatusGoingAway:
			return nil, io.EOF
		}
		if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
			return nil, io.EOF
		}
		return nil, err
	}
	return data, nil
}

func (c *clientRawConn) WriteRaw(ctx context.Context, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.conn.Write(ctx, websocket.MessageBinary, payload)
}

func (c *clientRawConn) Close() error {
	return c.closeWith(false)
}

// CloseNow immediately tears down the relay client WebSocket without waiting
// for a 5-10s graceful close handshake on half-open mobile connections.
func (c *clientRawConn) CloseNow() error {
	if c.pingCancel != nil {
		c.pingCancel()
	}
	_ = c.conn.CloseNow()
	return c.closeWith(true)
}

func (c *clientRawConn) closeWith(immediate bool) error {
	c.closeOnce.Do(func() {
		if c.pingCancel != nil {
			c.pingCancel()
		}
		if immediate {
			_ = c.conn.CloseNow()
		} else if err := c.conn.Close(websocket.StatusNormalClosure, ""); err != nil {
			_ = c.conn.CloseNow()
		}
		if c.pingDone != nil {
			<-c.pingDone
		}
		if c.onClose != nil {
			c.onClose()
		}
	})
	return c.closeErr
}
