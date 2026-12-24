// Package transport defines the UI-independent, four-mode connection abstraction
// shared across desktop and mobile clients:
//  1. local — loopback WebSocket + 0600 bearer token
//  2. ssh   — in-process SSH tunnel forwarding to remote loopback
//  3. wss   — direct Tailscale/WireGuard WSS with Ed25519 SHA-256 cert pinning
//  4. relay — zero-telemetry E2EE blind-forwarding relay traversal (dual-NAT / 5G)
package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

// Stream represents a bidirectional message-framed transport connection
// carrying JSON-RPC 2.0 frames (already decrypted when running over E2EE Relay).
type Stream interface {
	io.Closer
	Mode() protocol.TransportMode
	ReadFrame(ctx context.Context) ([]byte, error)
	WriteFrame(ctx context.Context, frame []byte) error
}

// FastCloser is optionally implemented by streams and raw relay connections that
// support immediate, non-blocking socket teardown without waiting for a graceful
// WebSocket close handshake (critical for half-open sockets after mobile sleep).
type FastCloser interface {
	CloseNow() error
}

// CloseStreamNow immediately tears down s via FastCloser.CloseNow when supported,
// falling back to s.Close(). Safe to call on nil streams.
func CloseStreamNow(s Stream) error {
	if s == nil {
		return nil
	}
	if fc, ok := s.(FastCloser); ok {
		return fc.CloseNow()
	}
	return s.Close()
}

// EndpointConfig describes how to reach a local or remote skeind host,
// including optional automatic fallback from direct WSS to E2EE Relay.
type EndpointConfig struct {
	HostID                string
	PrimaryMode           protocol.TransportMode
	Address               string // ws://127.0.0.1:..., ssh://user@host, or wss://100.x.y.z:...
	Token                 string
	CertFingerprintSHA256 string
	RelayFallback         *protocol.RelayEndpoint
}

// Dialer establishes a Stream for a single TransportMode.
type Dialer interface {
	Mode() protocol.TransportMode
	Dial(ctx context.Context, cfg EndpointConfig) (Stream, error)
}

// Registry dispatches connection attempts across registered TransportMode dialers
// and implements direct-first, E2EE-relay-fallback routing for mobile/remote hosts.
type Registry struct {
	mu      sync.RWMutex
	dialers map[protocol.TransportMode]Dialer
}

// NewRegistry constructs an empty transport dialer Registry.
func NewRegistry() *Registry {
	return &Registry{
		dialers: make(map[protocol.TransportMode]Dialer, 4),
	}
}

// Register installs d for d.Mode().
func (r *Registry) Register(d Dialer) {
	if d == nil {
		return
	}
	r.mu.Lock()
	r.dialers[d.Mode()] = d
	r.mu.Unlock()
}

// Has reports whether a dialer for mode is registered.
func (r *Registry) Has(mode protocol.TransportMode) bool {
	r.mu.RLock()
	_, ok := r.dialers[mode]
	r.mu.RUnlock()
	return ok
}

// IsNonFallbackSecurityError reports whether err is a security, authentication,
// certificate-pinning, pairing, or policy violation error that must never fall
// back to TransportRelay.
func IsNonFallbackSecurityError(err error) bool {
	if err == nil {
		return false
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		return false
	}
	switch rpcErr.ErrorCode {
	case protocol.ErrCertFingerprintMismatch,
		protocol.ErrRelayE2EEAuthFailed,
		protocol.ErrUnauthorized,
		protocol.ErrPairingExpired,
		protocol.ErrPairingInvalidCode,
		protocol.ErrAntigravityPrintBlocked:
		return true
	default:
		return false
	}
}

// Connect dials cfg.PrimaryMode first; if that fails and cfg.RelayFallback is
// configured (and PrimaryMode != TransportRelay), it automatically falls back
// to TransportRelay so mobile/roaming clients seamlessly traverse NAT, unless
// the failure is a security error or context cancellation.
func (r *Registry) Connect(ctx context.Context, cfg EndpointConfig) (Stream, error) {
	if !cfg.PrimaryMode.Valid() {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported transport mode %q", cfg.PrimaryMode),
			map[string]any{"mode": string(cfg.PrimaryMode)},
		)
	}

	primary, ok := r.lookup(cfg.PrimaryMode)
	if ok {
		stream, err := primary.Dial(ctx, cfg)
		if err == nil {
			return stream, nil
		}
		if IsNonFallbackSecurityError(err) || ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil, err
		}
		if cfg.RelayFallback != nil && cfg.PrimaryMode != protocol.TransportRelay {
			if relayDialer, hasRelay := r.lookup(protocol.TransportRelay); hasRelay {
				relayCfg := cfg
				relayCfg.PrimaryMode = protocol.TransportRelay
				return relayDialer.Dial(ctx, relayCfg)
			}
		}
		return nil, err
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if cfg.RelayFallback != nil && cfg.PrimaryMode != protocol.TransportRelay {
		if relayDialer, hasRelay := r.lookup(protocol.TransportRelay); hasRelay {
			relayCfg := cfg
			relayCfg.PrimaryMode = protocol.TransportRelay
			return relayDialer.Dial(ctx, relayCfg)
		}
	}

	return nil, protocol.NewRPCError(
		protocol.CodeRelayError,
		protocol.ErrRelayUnreachable,
		fmt.Sprintf("no dialer registered for transport mode %q", cfg.PrimaryMode),
		map[string]any{"mode": string(cfg.PrimaryMode)},
	)
}

func (r *Registry) lookup(mode protocol.TransportMode) (Dialer, bool) {
	r.mu.RLock()
	d, ok := r.dialers[mode]
	r.mu.RUnlock()
	return d, ok
}
