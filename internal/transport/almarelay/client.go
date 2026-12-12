package almarelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"

	"github.com/coder/websocket"

	"github.com/xinghe98/skein/internal/transport/relaybridge"
	"github.com/xinghe98/skein/pkg/protocol"
)

// DialRaw dials a client-side raw frame channel through a yetone/alma-relay
// server at /c/<routeToken><tunnelPath>.
func (p *Provider) DialRaw(ctx context.Context, cfg relaybridge.ClientConfig) (relaybridge.RawFrameConn, error) {
	targetURL, err := ClientWSURL(cfg.RelayURL, cfg.RouteToken, p.opts.TunnelPath)
	if err != nil {
		return nil, err
	}

	var dialOpts *websocket.DialOptions
	if cfg.HTTPClient != nil {
		dialOpts = &websocket.DialOptions{HTTPClient: cfg.HTTPClient}
	}

	conn, resp, err := websocket.Dial(ctx, targetURL, dialOpts)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
		}
		if resp != nil && resp.StatusCode == http.StatusBadGateway {
			return nil, protocol.NewRPCError(
				protocol.CodeRelayError,
				protocol.ErrRelayRouteNotFound,
				fmt.Sprintf("alma-relay route not found or host offline (HTTP 502): %v", err),
				map[string]any{
					"relay_url": cfg.RelayURL,
					"route_id":  cfg.RouteToken,
				},
			)
		}
		return nil, protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayUnreachable,
			fmt.Sprintf("alma-relay dial failed: %v", err),
			map[string]any{
				"relay_url": cfg.RelayURL,
			},
		)
	}

	conn.SetReadLimit(MaxClientMessageBytes)
	return newClientRawConn(conn, p.opts), nil
}

type clientRawConn struct {
	conn       *websocket.Conn
	writeMu    sync.Mutex
	pingCancel context.CancelFunc
	pingDone   chan struct{}
	closeOnce  sync.Once
	closeErr   error
}

var _ relaybridge.RawFrameConn = (*clientRawConn)(nil)

func newClientRawConn(conn *websocket.Conn, opts Options) *clientRawConn {
	c := &clientRawConn{conn: conn}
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
	c.closeOnce.Do(func() {
		if c.pingCancel != nil {
			c.pingCancel()
		}
		if err := c.conn.Close(websocket.StatusNormalClosure, ""); err != nil {
			_ = c.conn.CloseNow()
		}
		if c.pingDone != nil {
			<-c.pingDone
		}
	})
	return c.closeErr
}
