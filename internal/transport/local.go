package transport

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/pkg/protocol"
)

// GenerateBearerToken generates a 256-bit (32-byte) cryptographically random secret
// encoded as 64 lowercase hexadecimal characters.
func GenerateBearerToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("transport: generate bearer token: %w", err)
	}
	return hex.EncodeToString(buf[:]), nil
}

// VerifyBearerToken compares expected and candidate tokens in constant time.
// Empty tokens always evaluate to false.
func VerifyBearerToken(expected, candidate string) bool {
	if expected == "" || candidate == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(candidate)) == 1
}

// ExtractBearerToken parses the bearer secret from an HTTP Authorization header.
func ExtractBearerToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(hdr) < 7 || !strings.EqualFold(hdr[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(hdr[7:])
}

// StaticBearerAuth returns an HTTP auth guard verifying Authorization: Bearer <expectedToken>
// in constant time.
func StaticBearerAuth(expectedToken string) func(*http.Request) error {
	return func(r *http.Request) error {
		candidate := ExtractBearerToken(r)
		if !VerifyBearerToken(expectedToken, candidate) {
			return protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "invalid or missing bearer token", nil)
		}
		return nil
	}
}

// LocalDialer connects to a loopback skeind WebSocket (`ws://127.0.0.1:<port>/ws`)
// authenticated with a 256-bit bearer token from ~/.skein/daemon.json.
type LocalDialer struct {
	HTTPClient *http.Client
}

// NewLocalDialer constructs a loopback WebSocket Dialer.
func NewLocalDialer() *LocalDialer {
	return &LocalDialer{}
}

// Mode returns protocol.TransportLocal.
func (d *LocalDialer) Mode() protocol.TransportMode {
	return protocol.TransportLocal
}

// Dial connects to cfg.Address over loopback WebSocket with Authorization: Bearer <cfg.Token>.
func (d *LocalDialer) Dial(ctx context.Context, cfg EndpointConfig) (Stream, error) {
	wsURL, err := normalizeLoopbackWSURL(cfg.Address)
	if err != nil {
		return nil, err
	}

	hdr := make(http.Header)
	if strings.TrimSpace(cfg.Token) != "" {
		hdr.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.Token))
	}

	conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: d.HTTPClient,
		HTTPHeader: hdr,
	})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "loopback bearer token rejected", nil)
		}
		return nil, fmt.Errorf("transport: local dial %s: %w", wsURL, err)
	}
	return NewWSStream(conn, protocol.TransportLocal, nil), nil
}

func normalizeLoopbackWSURL(rawAddr string) (string, error) {
	trimmed := strings.TrimSpace(rawAddr)
	if trimmed == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "local endpoint address is empty", nil)
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "ws://" + trimmed + "/ws"
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid local ws url %q", rawAddr), nil)
	}
	switch strings.ToLower(u.Scheme) {
	case "ws":
	case "http":
		u.Scheme = "ws"
	default:
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("local dialer requires ws:// scheme, got %q", u.Scheme), nil)
	}

	host := u.Hostname()
	if !isLoopbackHost(host) {
		return "", protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			fmt.Sprintf("local transport refuses non-loopback host %q", host),
			map[string]any{"host": host},
		)
	}
	if u.Path == "" {
		u.Path = "/ws"
	}
	return u.String(), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// NewWSServerHandler creates an HTTP WebSocket endpoint handler that runs authFn
// prior to upgrade and invokes onStream with the accepted transport.Stream.
func NewWSServerHandler(mode protocol.TransportMode, authFn func(*http.Request) error, onStream func(context.Context, Stream)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authFn != nil {
			if err := authFn(r); err != nil {
				var rpcErr *protocol.RPCError
				if !errors.As(err, &rpcErr) || rpcErr == nil {
					rpcErr = protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, err.Error(), nil)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(rpcErr)
				return
			}
		}

		acceptOpts := &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		}
		if mode == protocol.TransportWSS {
			acceptOpts.CompressionMode = websocket.CompressionContextTakeover
		}
		conn, err := websocket.Accept(w, r, acceptOpts)
		if err != nil {
			return
		}
		stream := NewWSStream(conn, mode, nil)
		defer func() { _ = stream.Close() }()

		if onStream != nil {
			onStream(r.Context(), stream)
		}
	})
}
