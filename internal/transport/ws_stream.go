package transport

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultMaxWSFrameBytes = 16 << 20 // 16 MiB for large unified patches and replay pages

type wsStream struct {
	conn      *websocket.Conn
	mode      protocol.TransportMode
	onClose   func() error
	closeOnce sync.Once
	closeErr  error
}

// NewWSStream wraps a github.com/coder/websocket connection into a message-framed
// transport.Stream with a 16 MiB read limit.
func NewWSStream(conn *websocket.Conn, mode protocol.TransportMode, onClose func() error) Stream {
	conn.SetReadLimit(defaultMaxWSFrameBytes)
	return &wsStream{
		conn:    conn,
		mode:    mode,
		onClose: onClose,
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
	s.closeOnce.Do(func() {
		var errs []error
		if err := s.conn.Close(websocket.StatusNormalClosure, ""); err != nil {
			_ = s.conn.CloseNow()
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
