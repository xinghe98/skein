// Package almarelay implements the wire-protocol adapter for yetone/alma-relay
// (Protocol v1/v2/v3 + resume + push) behind internal/transport/relaybridge.
//
// Invariants:
//   - Zero knowledge of E2EE cryptography (X25519 / ChaCha20-Poly1305) or JSON-RPC.
//   - Zero GUI, Vim, or Lua dependencies; pure Go (CGO_ENABLED=0) across all platforms.
//   - Strictly enforces E2EE-only WebSocket tunnel access on the host side:
//     all plaintext HTTP (hreq) is rejected with 403 and all non-tunnel wopen
//     paths are rejected with werr.
package almarelay

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/transport/relaybridge"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// ProviderName identifies this relay transport backend.
	ProviderName = "alma-relay"

	// DefaultTunnelPath is the sole WebSocket tunnel path accepted by the host
	// listener when enforcing E2EE-only access.
	DefaultTunnelPath = "/__skein_e2e__"

	// MaxProtocolVersion is the highest yetone/alma-relay protocol version supported.
	MaxProtocolVersion = 3

	// DefaultStreamWindow is the default Protocol 3 per-stream credit window (1 MiB).
	DefaultStreamWindow = 1 << 20

	// MinStreamWindow is the minimum Protocol 3 per-stream credit window (64 KiB).
	MinStreamWindow = 64 << 10

	// MaxAgentFrameBytes is the maximum agent WebSocket frame size (32 MiB).
	MaxAgentFrameBytes = 32 << 20

	// MaxClientMessageBytes is the maximum client WebSocket message size (24 MiB).
	MaxClientMessageBytes = 24 << 20

	// Binary frame kinds (Protocol >= 2), byte-for-byte identical to shared.mjs.
	BinHChunk byte = 1 // agent -> relay: response body bytes
	BinHBody  byte = 2 // relay -> agent: request body bytes
	BinWBin   byte = 3 // both: binary WebSocket message
	BinWText  byte = 4 // both: text WebSocket message (UTF-8)

	// Terminal WebSocket close codes defined by yetone/alma-relay.
	CloseSuperseded             = 4000
	CloseInvalidTokenHash       = 4002
	CloseInvalidRegistrationKey = 4003
	CloseInvalidRelayToken      = 4401
)

const (
	defaultRegisterTimeout      = 10 * time.Second
	defaultInitialBackoff       = 50 * time.Millisecond
	defaultMaxBackoff           = 5 * time.Second
	defaultMaxConcurrentStreams = 256
	defaultPushTimeout          = 15 * time.Second
	defaultPingInterval         = 15 * time.Second
	defaultPingTimeout          = 6 * time.Second
	defaultPingMaxMiss          = 2
	defaultPingFastRetry        = 1 * time.Second
)

// Options configures a Provider speaking the yetone/alma-relay wire protocol.
type Options struct {
	TunnelPath           string
	MaxProtocol          int
	DisableResume        bool
	RegisterTimeout      time.Duration
	InitialBackoff       time.Duration
	MaxBackoff           time.Duration
	MaxConcurrentStreams int
	PushTimeout          time.Duration
	PingInterval         time.Duration // 0 uses default (15s); negative disables WS ping keepalive
	PingTimeout          time.Duration // <= 0 uses default (6s)
	PingMaxMiss          int           // <= 0 uses default (2)
}

// Provider implements relaybridge.Provider for yetone/alma-relay servers.
type Provider struct {
	opts Options
}

var _ relaybridge.Provider = (*Provider)(nil)

// NewProvider returns a Provider with defaults applied and options normalized.
func NewProvider(opts Options) *Provider {
	opts.TunnelPath = normalizeTunnelPath(opts.TunnelPath)
	if opts.MaxProtocol == 0 {
		opts.MaxProtocol = MaxProtocolVersion
	} else if opts.MaxProtocol < 1 {
		opts.MaxProtocol = 1
	} else if opts.MaxProtocol > MaxProtocolVersion {
		opts.MaxProtocol = MaxProtocolVersion
	}
	if opts.RegisterTimeout <= 0 {
		opts.RegisterTimeout = defaultRegisterTimeout
	}
	if opts.InitialBackoff <= 0 {
		opts.InitialBackoff = defaultInitialBackoff
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = defaultMaxBackoff
	}
	if opts.MaxBackoff < opts.InitialBackoff {
		opts.MaxBackoff = opts.InitialBackoff
	}
	if opts.MaxConcurrentStreams <= 0 {
		opts.MaxConcurrentStreams = defaultMaxConcurrentStreams
	}
	if opts.PushTimeout <= 0 {
		opts.PushTimeout = defaultPushTimeout
	}
	if opts.PingInterval == 0 {
		opts.PingInterval = defaultPingInterval
	}
	if opts.PingTimeout <= 0 {
		opts.PingTimeout = defaultPingTimeout
	}
	if opts.PingMaxMiss <= 0 {
		opts.PingMaxMiss = defaultPingMaxMiss
	}
	return &Provider{opts: opts}
}

// Name returns the canonical relay provider identifier ("alma-relay").
func (p *Provider) Name() string {
	return ProviderName
}

// ValidateRouteToken checks that token matches ^[A-Za-z0-9_-]{16,128}$.
func ValidateRouteToken(token string) error {
	if len(token) < 16 || len(token) > 128 {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid relay route token: length must be between 16 and 128",
			map[string]any{"field": "route_token"},
		)
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '-' {
			continue
		}
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid relay route token: contains disallowed characters",
			map[string]any{"field": "route_token"},
		)
	}
	return nil
}

// TokenHashHex returns the lowercase 64-character hex SHA-256 digest of routeToken.
func TokenHashHex(routeToken string) string {
	sum := sha256.Sum256([]byte(routeToken))
	return hex.EncodeToString(sum[:])
}

// IsTokenHashHex reports whether s matches ^[a-f0-9]{64}$.
func IsTokenHashHex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			continue
		}
		return false
	}
	return true
}

// NormalizeBaseWSURL validates rawURL (http, https, ws, or wss), converts http->ws
// and https->wss, strips trailing slashes from the path, and rejects empty hosts
// or unsupported schemes.
func NormalizeBaseWSURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"relay URL must not be empty",
			map[string]any{"field": "relay_url"},
		)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid relay URL: %v", err),
			map[string]any{"field": "relay_url"},
		)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "ws":
		u.Scheme = "ws"
	case "https", "wss":
		u.Scheme = "wss"
	default:
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported relay URL scheme %q", u.Scheme),
			map[string]any{"field": "relay_url", "scheme": u.Scheme},
		)
	}
	if u.Host == "" {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"relay URL must include a host",
			map[string]any{"field": "relay_url"},
		)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u, nil
}

// AgentWSURL constructs <wsBase><basePath>/agent?th=<sha256_hex>.
func AgentWSURL(baseURL, routeToken string) (string, error) {
	if err := ValidateRouteToken(routeToken); err != nil {
		return "", err
	}
	u, err := NormalizeBaseWSURL(baseURL)
	if err != nil {
		return "", err
	}
	u.Path += "/agent"
	q := url.Values{}
	q.Set("th", TokenHashHex(routeToken))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ClientWSURL constructs <wsBase><basePath>/c/<routeToken><tunnelPath>,
// defaulting tunnelPath to DefaultTunnelPath and ensuring a leading "/".
func ClientWSURL(baseURL, routeToken, tunnelPath string) (string, error) {
	if err := ValidateRouteToken(routeToken); err != nil {
		return "", err
	}
	u, err := NormalizeBaseWSURL(baseURL)
	if err != nil {
		return "", err
	}
	tp := normalizeTunnelPath(tunnelPath)
	pathPart := tp
	queryPart := ""
	if idx := strings.IndexByte(tp, '?'); idx >= 0 {
		pathPart = tp[:idx]
		queryPart = tp[idx+1:]
	}
	u.Path += "/c/" + routeToken + pathPart
	u.RawQuery = queryPart
	return u.String(), nil
}

func normalizeTunnelPath(tunnelPath string) string {
	tp := strings.TrimSpace(tunnelPath)
	if tp == "" {
		return DefaultTunnelPath
	}
	if !strings.HasPrefix(tp, "/") {
		return "/" + tp
	}
	return tp
}

// EncodeBinary encodes a Protocol >= 2 binary frame:
// [kind: u8][idLen: u8][id UTF-8 bytes][payload...].
func EncodeBinary(kind byte, id string, payload []byte) ([]byte, error) {
	if len(id) > 255 {
		return nil, fmt.Errorf("relay: binary frame id length %d exceeds 255", len(id))
	}
	out := make([]byte, 2+len(id)+len(payload))
	out[0] = kind
	out[1] = byte(len(id))
	copy(out[2:], id)
	copy(out[2+len(id):], payload)
	return out, nil
}

// DecodeBinary decodes a Protocol >= 2 binary frame:
// [kind: u8][idLen: u8][id UTF-8 bytes][payload...].
func DecodeBinary(raw []byte) (kind byte, id string, payload []byte, ok bool) {
	if len(raw) < 2 {
		return 0, "", nil, false
	}
	idLen := int(raw[1])
	if len(raw) < 2+idLen {
		return 0, "", nil, false
	}
	return raw[0], string(raw[2 : 2+idLen]), raw[2+idLen:], true
}

// SanitizeCloseCode returns code if it is 1000 or in 3000..4999, else 1000.
func SanitizeCloseCode(code int) int {
	if code == 1000 || (code >= 3000 && code <= 4999) {
		return code
	}
	return 1000
}

func truncateReason(reason string) string {
	const maxReasonBytes = 120
	if len(reason) <= maxReasonBytes {
		return reason
	}
	// Truncate on UTF-8 rune boundary.
	n := maxReasonBytes
	for n > 0 && (reason[n]&0xc0) == 0x80 {
		n--
	}
	return reason[:n]
}

// Wire JSON frames exchanged on the /agent WebSocket.

type registerFrame struct {
	Type      string    `json:"t"`
	TokenHash string    `json:"tokenHash"`
	Name      string    `json:"name,omitempty"`
	Ver       string    `json:"ver,omitempty"`
	Key       string    `json:"key,omitempty"`
	Proto     int       `json:"proto,omitempty"`
	Resume    *[]string `json:"resume,omitempty"`
}

type inboundAgentFrame struct {
	Type        string                   `json:"t"`
	Proto       int                      `json:"proto,omitempty"`
	Window      int                      `json:"window,omitempty"`
	Resumed     *[]string                `json:"resumed,omitempty"`
	Message     string                   `json:"message,omitempty"`
	ID          string                   `json:"id,omitempty"`
	Method      string                   `json:"method,omitempty"`
	Path        string                   `json:"path,omitempty"`
	Headers     map[string]any           `json:"headers,omitempty"`
	Stream      bool                     `json:"stream,omitempty"`
	S           *string                  `json:"s,omitempty"`
	B           *string                  `json:"b,omitempty"`
	N           int                      `json:"n,omitempty"`
	Code        int                      `json:"code,omitempty"`
	Reason      string                   `json:"reason,omitempty"`
	Results     []relaybridge.PushResult `json:"results,omitempty"`
	Unsupported bool                     `json:"unsupported,omitempty"`
}

type outboundHResFrame struct {
	Type    string            `json:"t"`
	ID      string            `json:"id"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
}

type outboundHChunkFrame struct {
	Type string `json:"t"`
	ID   string `json:"id"`
	B    string `json:"b"`
}

type outboundHEndFrame struct {
	Type string `json:"t"`
	ID   string `json:"id"`
}

type outboundWOpenedFrame struct {
	Type string `json:"t"`
	ID   string `json:"id"`
}

type outboundWErrFrame struct {
	Type    string `json:"t"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

type outboundWMsgBinFrame struct {
	Type string `json:"t"`
	ID   string `json:"id"`
	B    string `json:"b"`
}

type outboundWCloseFrame struct {
	Type   string `json:"t"`
	ID     string `json:"id"`
	Code   int    `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type outboundPushFrame struct {
	Type          string                         `json:"t"`
	ID            string                         `json:"id"`
	Notifications []relaybridge.PushNotification `json:"notifications"`
}
