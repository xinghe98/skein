// Package relaybridge defines the zero-coupling transport boundary between
// skein's end-to-end encrypted relay layer (internal/transport) and concrete
// pluggable relay wire adapters (such as internal/transport/almarelay for
// https://github.com/yetone/alma-relay).
//
// Invariants:
//   - Zero knowledge of E2EE cryptography, JSON-RPC, GUI, Vim, or Lua plugins.
//   - Zero dependency on any specific relay server implementation.
package relaybridge

import (
	"context"
	"io"
	"net/http"
)

// RawFrameConn represents a bidirectional, message-framed raw byte channel
// bridged through an untrusted blind-forwarding relay backend.
//
// skein's E2EE layer (X25519 + HKDF-SHA256 + ChaCha20-Poly1305) operates
// directly over RawFrameConn without knowing anything about the underlying
// relay's URL layout, registration handshake, multiplexing, or flow control.
type RawFrameConn interface {
	io.Closer
	ReadRaw(ctx context.Context) ([]byte, error)
	WriteRaw(ctx context.Context, payload []byte) error
}

// ClientConfig configures a client-side dial through a RelayProvider.
type ClientConfig struct {
	RelayURL   string
	RouteToken string
	HTTPClient *http.Client
}

// HostConfig configures an outbound host-side listener on a RelayProvider.
type HostConfig struct {
	RelayURL   string
	RouteToken string
	HostName   string
	Version    string
	AuthKey    string // Optional registration key or signed JWT (e.g. RELAY_REGISTRATION_KEY)
	HTTPClient *http.Client
	// OnConnected is optionally invoked whenever the host completes
	// registration (or resume re-registration) with the relay backend.
	OnConnected func(info ConnectionInfo)
}

// ConnectionInfo carries non-secret metadata negotiated with the relay backend.
type ConnectionInfo struct {
	Provider        string
	ProtocolVersion int
	StreamWindow    int
	ResumedStreams  []string
}

// RawListener accepts multiplexed incoming client raw channels over an
// outbound host connection maintained by a RelayProvider.
type RawListener interface {
	io.Closer
	AcceptRaw(ctx context.Context) (RawFrameConn, error)
}

// ClientDialer establishes a client-side RawFrameConn to a hosted route.
type ClientDialer interface {
	DialRaw(ctx context.Context, cfg ClientConfig) (RawFrameConn, error)
}

// HostBinder opens an outbound host-side RawListener on a relay backend.
type HostBinder interface {
	ListenRaw(ctx context.Context, cfg HostConfig) (RawListener, error)
}

// Provider bundles both client-side dialing and host-side listening for a
// pluggable relay transport backend (default: yetone/alma-relay).
type Provider interface {
	Name() string
	ClientDialer
	HostBinder
}

// PushNotification describes a provider-agnostic push delivery request
// that relay backends with push gateway support (such as yetone/alma-relay
// APNs/FCM) can optionally dispatch over an active host tunnel.
type PushNotification struct {
	Platform    string         `json:"platform,omitempty"` // "apns" | "fcm"
	Token       string         `json:"token"`
	Environment string         `json:"environment,omitempty"` // "production" | "sandbox"
	PushType    string         `json:"pushType,omitempty"`    // "alert" | "liveactivity" | "background"
	Topic       string         `json:"topic,omitempty"`
	CollapseID  string         `json:"collapseId,omitempty"`
	Priority    int            `json:"priority,omitempty"`
	Payload     map[string]any `json:"payload"`
}

// PushResult reports the per-notification delivery outcome returned by a relay.
type PushResult struct {
	Token  string `json:"token"`
	Status int    `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// PushSender is an optional capability interface that a RawListener may
// implement when the underlying relay backend supports push forwarding.
type PushSender interface {
	SendPush(ctx context.Context, notifications []PushNotification) ([]PushResult, bool, error)
}
