package relay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	maxRelayFrameBytes = 24 << 20 // 24 MiB to accommodate base64url-encoded 16 MiB AEAD frames
	bindReadTimeout    = 15 * time.Second
	frameWriteTimeout  = 10 * time.Second
)

type wsPeerSink struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (s *wsPeerSink) SendRelayFrame(env protocol.RelayEnvelope) error {
	if env.SchemaVersion == "" {
		env.SchemaVersion = protocol.SchemaVersion
	}
	data, err := json.Marshal(env)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), frameWriteTimeout)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageText, data)
}

func (s *wsPeerSink) ClosePeer(reason string) error {
	if s == nil || s.conn == nil {
		return nil
	}
	if len(reason) > 123 {
		reason = reason[:123]
	}
	if err := s.conn.Close(websocket.StatusGoingAway, reason); err != nil {
		_ = s.conn.CloseNow()
		return err
	}
	return nil
}

// NewWSHandler returns a zero-telemetry WebSocket HTTP handler backed by hub.
// First frame MUST be `RelayEnvelope{Type: RelayFrameBind, RouteID, Role}`;
// subsequent frames may only be `RelayFrameCiphertext` (blind-forwarded) or `RelayFramePing`.
func NewWSHandler(hub *Hub) http.Handler {
	if hub == nil {
		hub = NewHub(1024)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true, // Allow native desktop/mobile/daemon clients without browser Origin headers.
		})
		if err != nil {
			return
		}
		conn.SetReadLimit(maxRelayFrameBytes)
		defer func() { _ = conn.CloseNow() }()

		sink := &wsPeerSink{conn: conn}

		bindCtx, cancelBind := context.WithTimeout(r.Context(), bindReadTimeout)
		_, firstPayload, err := conn.Read(bindCtx)
		cancelBind()
		if err != nil {
			return
		}

		var bindEnv protocol.RelayEnvelope
		if err := json.Unmarshal(firstPayload, &bindEnv); err != nil {
			_ = sink.SendRelayFrame(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameError,
				Error:         protocol.NewRPCError(protocol.CodeParseError, protocol.ErrParseError, "invalid relay envelope JSON", nil),
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "invalid json")
			return
		}

		if bindEnv.Type != protocol.RelayFrameBind || bindEnv.RouteID == "" ||
			(bindEnv.Role != protocol.RelayRoleHost && bindEnv.Role != protocol.RelayRoleClient) {
			_ = sink.SendRelayFrame(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameError,
				RouteID:       bindEnv.RouteID,
				Error:         protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrInvalidRequest, "first frame must be relay.bind with valid route_id and role", nil),
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "expected relay.bind")
			return
		}

		if err := hub.Bind(bindEnv.RouteID, bindEnv.Role, sink); err != nil {
			_ = sink.SendRelayFrame(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameError,
				RouteID:       bindEnv.RouteID,
				Error:         toRelayRPCError(err),
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "bind rejected")
			return
		}

		boundRouteID := bindEnv.RouteID
		boundRole := bindEnv.Role
		defer hub.unbindPeer(boundRouteID, boundRole, sink)

		for {
			_, rawFrame, readErr := conn.Read(r.Context())
			if readErr != nil {
				return
			}

			var env protocol.RelayEnvelope
			if err := json.Unmarshal(rawFrame, &env); err != nil {
				_ = sink.SendRelayFrame(protocol.RelayEnvelope{
					SchemaVersion: protocol.SchemaVersion,
					Type:          protocol.RelayFrameError,
					RouteID:       boundRouteID,
					Error:         protocol.NewRPCError(protocol.CodeParseError, protocol.ErrParseError, "invalid relay frame JSON", nil),
				})
				_ = conn.Close(websocket.StatusPolicyViolation, "invalid json")
				return
			}

			switch env.Type {
			case protocol.RelayFrameCiphertext:
				if env.RouteID != "" && env.RouteID != boundRouteID {
					_ = sink.SendRelayFrame(protocol.RelayEnvelope{
						SchemaVersion: protocol.SchemaVersion,
						Type:          protocol.RelayFrameError,
						RouteID:       boundRouteID,
						Error:         protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrInvalidRequest, "cross-route frame rejected", nil),
					})
					_ = conn.Close(websocket.StatusPolicyViolation, "route mismatch")
					return
				}
				if env.Role != "" && env.Role != boundRole {
					_ = sink.SendRelayFrame(protocol.RelayEnvelope{
						SchemaVersion: protocol.SchemaVersion,
						Type:          protocol.RelayFrameError,
						RouteID:       boundRouteID,
						Error:         protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrInvalidRequest, "spoofed sender role rejected", nil),
					})
					_ = conn.Close(websocket.StatusPolicyViolation, "role mismatch")
					return
				}
				env.RouteID = boundRouteID
				env.Role = boundRole
				if fwdErr := hub.ForwardCiphertextFrom(boundRole, sink, env); fwdErr != nil {
					rpcErr := toRelayRPCError(fwdErr)
					_ = sink.SendRelayFrame(protocol.RelayEnvelope{
						SchemaVersion: protocol.SchemaVersion,
						Type:          protocol.RelayFrameError,
						RouteID:       boundRouteID,
						Error:         rpcErr,
					})
					if isSupersededRelayError(rpcErr) {
						_ = sink.ClosePeer("relay peer superseded")
						return
					}
				}

			case protocol.RelayFramePing:
				_ = sink.SendRelayFrame(protocol.RelayEnvelope{
					SchemaVersion: protocol.SchemaVersion,
					Type:          protocol.RelayFramePong,
					RouteID:       boundRouteID,
					Seq:           env.Seq,
				})

			default:
				_ = sink.SendRelayFrame(protocol.RelayEnvelope{
					SchemaVersion: protocol.SchemaVersion,
					Type:          protocol.RelayFrameError,
					RouteID:       boundRouteID,
					Error:         protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrInvalidRequest, "unsupported relay frame type after bind", nil),
				})
				_ = conn.Close(websocket.StatusPolicyViolation, "unsupported frame")
				return
			}
		}
	})
}

func toRelayRPCError(err error) *protocol.RPCError {
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return rpcErr
	}
	return protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, err.Error(), nil)
}

func isSupersededRelayError(rpcErr *protocol.RPCError) bool {
	if rpcErr == nil || rpcErr.Args == nil {
		return false
	}
	superseded, ok := rpcErr.Args["superseded"].(bool)
	return ok && superseded
}
