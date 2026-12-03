package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/adapter/pty"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

const maxPTYWSReadBytes = 1 << 20 // 1 MiB per terminal input frame

// PTYExitPayload is pushed via protocol.NotifyPTYExit when a PTY process terminates.
type PTYExitPayload struct {
	PTYID    string `json:"pty_id"`
	ExitCode int    `json:"exit_code"`
}

func (s *Server) handlePTYWebSocket(w http.ResponseWriter, r *http.Request) {
	token := transport.ExtractBearerToken(r)
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if err := s.verifyBearerOrPairedToken(r.Context(), token); err != nil {
		writeHTTPJSONError(w, http.StatusUnauthorized, err)
		return
	}

	ptyID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/ws/pty/"), "/")
	if ptyID == "" {
		writeHTTPJSONError(w, http.StatusBadRequest, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"pty_id path segment is required",
			nil,
		))
		return
	}

	sess, ok := s.ptyMgr.Get(ptyID)
	if !ok {
		writeHTTPJSONError(w, http.StatusNotFound, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrInvalidParams,
			"pty session not found",
			map[string]any{"pty_id": ptyID},
		))
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxPTYWSReadBytes)
	defer func() { _ = conn.CloseNow() }()

	bridgeCtx, cancelBridge := context.WithCancel(r.Context())
	defer cancelBridge()

	ptyEOFCh := make(chan struct{})
	go func() {
		defer close(ptyEOFCh)
		buf := make([]byte, 32*1024)
		for {
			n, rErr := sess.Read(buf)
			if n > 0 {
				writeCtx, cancelWrite := context.WithTimeout(bridgeCtx, 10*time.Second)
				wErr := conn.Write(writeCtx, websocket.MessageBinary, buf[:n])
				cancelWrite()
				if wErr != nil {
					return
				}
			}
			if rErr != nil {
				if errors.Is(rErr, io.EOF) {
					_ = conn.Close(websocket.StatusNormalClosure, "pty exited")
				} else {
					_ = conn.Close(websocket.StatusNormalClosure, "pty closed")
				}
				cancelBridge()
				return
			}
		}
	}()

	for {
		_, data, rErr := conn.Read(bridgeCtx)
		if rErr != nil {
			break
		}
		if len(data) > 0 {
			if _, wErr := sess.Write(data); wErr != nil {
				break
			}
		}
	}

	cancelBridge()
	select {
	case <-sess.Done():
		// Wait briefly for trailing output pump to finish before removing exited session.
		select {
		case <-ptyEOFCh:
		case <-time.After(250 * time.Millisecond):
		}
		_ = s.ptyMgr.Close(ptyID)
	default:
	}
}

func (s *Server) watchPTYExit(sess pty.Session) {
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		select {
		case <-sess.Done():
		case <-s.shutdownCh:
			return
		}
		exitCode, _ := sess.Wait()
		notif, err := protocol.NewNotification(protocol.NotifyPTYExit, PTYExitPayload{
			PTYID:    sess.ID(),
			ExitCode: exitCode,
		})
		if err != nil {
			return
		}
		raw, err := json.Marshal(notif)
		if err != nil {
			return
		}
		s.broadcastNotification(raw)
	}()
}

func writeHTTPJSONError(w http.ResponseWriter, status int, err error) {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		rpcErr = protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, err.Error(), nil)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(rpcErr)
}
