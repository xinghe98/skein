package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultMaxWSFrameBytes = 32 << 20 // 32 MiB for large unified patches and replay pages
	defaultWSPingInterval  = 10 * time.Second
	defaultWSPingTimeout   = 5 * time.Second
	defaultWSPingMaxMiss   = 2
	defaultWSPingFastRetry = 1 * time.Second
)

type wsStream struct {
	conn          *websocket.Conn
	mode          protocol.TransportMode
	onClose       func() error
	pingFastRetry time.Duration
	pingCtx       context.Context
	pingCancel    context.CancelFunc
	pingDone      chan struct{}
	closeOnce     sync.Once
	closeErr      error
}

// NewWSStream wraps a github.com/coder/websocket connection into a message-framed
// transport.Stream with a 32 MiB read limit. Remote TransportWSS streams also run
// WebSocket Ping/Pong keepalives to detect half-open connections.
func NewWSStream(conn *websocket.Conn, mode protocol.TransportMode, onClose func() error) Stream {
	if mode == protocol.TransportWSS {
		return NewWSStreamWithKeepAlive(conn, mode, defaultWSPingInterval, defaultWSPingTimeout, defaultWSPingMaxMiss, onClose)
	}
	return NewWSStreamWithKeepAlive(conn, mode, 0, 0, 0, onClose)
}

// NewWSStreamWithKeepAlive wraps a github.com/coder/websocket connection into a
// message-framed transport.Stream with optional WebSocket Ping/Pong keepalives.
// When interval > 0, a background goroutine periodically pings the peer and force-closes
// the underlying connection after maxMiss consecutive ping failures/timeouts.
func NewWSStreamWithKeepAlive(
	conn *websocket.Conn,
	mode protocol.TransportMode,
	interval time.Duration,
	timeout time.Duration,
	maxMiss int,
	onClose func() error,
) Stream {
	return newWSStreamWithKeepAlive(conn, mode, interval, timeout, defaultWSPingFastRetry, maxMiss, onClose)
}

func newWSStreamWithKeepAlive(
	conn *websocket.Conn,
	mode protocol.TransportMode,
	interval time.Duration,
	timeout time.Duration,
	fastRetry time.Duration,
	maxMiss int,
	onClose func() error,
) Stream {
	conn.SetReadLimit(defaultMaxWSFrameBytes)
	if fastRetry <= 0 {
		fastRetry = defaultWSPingFastRetry
	}
	s := &wsStream{
		conn:          conn,
		mode:          mode,
		onClose:       onClose,
		pingFastRetry: fastRetry,
	}
	if interval > 0 {
		if timeout <= 0 {
			timeout = defaultWSPingTimeout
		}
		if maxMiss <= 0 {
			maxMiss = defaultWSPingMaxMiss
		}
		s.pingCtx, s.pingCancel = context.WithCancel(context.Background())
		s.pingDone = make(chan struct{})
		go s.runPingLoop(interval, timeout, maxMiss)
	}
	return s
}

func (s *wsStream) runPingLoop(interval, timeout time.Duration, maxMiss int) {
	defer close(s.pingDone)

	fastRetry := s.pingFastRetry
	if fastRetry <= 0 {
		fastRetry = defaultWSPingFastRetry
	}
	if interval < fastRetry {
		fastRetry = interval
	}

	timer := time.NewTimer(interval)
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()

	misses := 0
	for {
		select {
		case <-s.pingCtx.Done():
			return
		case <-timer.C:
		}

		pCtx, pCancel := context.WithTimeout(s.pingCtx, timeout)
		err := s.conn.Ping(pCtx)
		pCancel()

		if s.pingCtx.Err() != nil {
			return
		}
		if err == nil {
			misses = 0
		} else {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			misses++
			if misses >= maxMiss {
				_ = s.conn.CloseNow()
				return
			}
		}

		nextWait := interval
		if misses > 0 {
			nextWait = fastRetry
		}
		timer.Reset(nextWait)
	}
}

func (s *wsStream) Mode() protocol.TransportMode {
	return s.mode
}

func (s *wsStream) ReadFrame(ctx context.Context) ([]byte, error) {
	_, data, err := s.conn.Read(ctx)
	if err != nil {
		switch websocket.CloseStatus(err) {
		case websocket.StatusNormalClosure, websocket.StatusGoingAway:
			return nil, io.EOF
		}
		return nil, err
	}
	return data, nil
}

func (s *wsStream) WriteFrame(ctx context.Context, frame []byte) error {
	return s.conn.Write(ctx, websocket.MessageText, frame)
}

func (s *wsStream) Close() error {
	return s.closeWith(false)
}

// CloseNow immediately aborts the underlying WebSocket connection without waiting
// for a 5-10s graceful close handshake on a stalled or half-open socket.
func (s *wsStream) CloseNow() error {
	if s.pingCancel != nil {
		s.pingCancel()
	}
	// Interrupt any concurrent graceful Close() immediately; CloseNow() is thread-safe.
	_ = s.conn.CloseNow()
	return s.closeWith(true)
}

func (s *wsStream) closeWith(immediate bool) error {
	s.closeOnce.Do(func() {
		if s.pingCancel != nil {
			s.pingCancel()
		}
		var errs []error
		if immediate {
			_ = s.conn.CloseNow()
		} else if err := s.conn.Close(websocket.StatusNormalClosure, ""); err != nil {
			_ = s.conn.CloseNow()
		}
		if s.pingDone != nil {
			<-s.pingDone
		}
		if s.onClose != nil {
			if err := s.onClose(); err != nil {
				errs = append(errs, err)
			}
		}
		s.closeErr = errors.Join(errs...)
	})
	return s.closeErr
}
