package transport_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type stubStream struct {
	mode protocol.TransportMode
}

func (s stubStream) Close() error                            { return nil }
func (s stubStream) Mode() protocol.TransportMode            { return s.mode }
func (s stubStream) ReadFrame(context.Context) ([]byte, error) { return nil, nil }
func (s stubStream) WriteFrame(context.Context, []byte) error  { return nil }

type stubDialer struct {
	mode  protocol.TransportMode
	err   error
	calls *atomic.Int32
	onHit func()
}

func (d stubDialer) Mode() protocol.TransportMode { return d.mode }
func (d stubDialer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	if d.calls != nil {
		d.calls.Add(1)
	}
	if d.onHit != nil {
		d.onHit()
	}
	if d.err != nil {
		return nil, d.err
	}
	return stubStream{mode: d.mode}, nil
}

func TestDirectWSSFallbackToE2EERelay(t *testing.T) {
	reg := transport.NewRegistry()
	reg.Register(stubDialer{mode: protocol.TransportWSS, err: errors.New("tailscale unreachable on cellular")})
	reg.Register(stubDialer{mode: protocol.TransportRelay})

	stream, err := reg.Connect(context.Background(), transport.EndpointConfig{
		HostID:      "devbox",
		PrimaryMode: protocol.TransportWSS,
		Address:     "wss://100.84.12.9:49280/ws",
		RelayFallback: &protocol.RelayEndpoint{
			RelayURL:            "wss://relay.example.net/v1/route",
			RouteID:             "rt_9f82b1c4d5e6a708192a3b4c",
			HostPublicKeyX25519: "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7",
		},
	})
	if err != nil {
		t.Fatalf("expected automatic fallback to TransportRelay, got error: %v", err)
	}
	defer stream.Close()

	if stream.Mode() != protocol.TransportRelay {
		t.Fatalf("expected stream mode %q, got %q", protocol.TransportRelay, stream.Mode())
	}
}

func TestRegistryConnectBlocksRelayFallbackOnSecurityErrors(t *testing.T) {
	relayEndpoint := &protocol.RelayEndpoint{
		RelayURL:            "wss://relay.example.net/v1/route",
		RouteID:             "rt_9f82b1c4d5e6a708192a3b4c",
		HostPublicKeyX25519: "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7",
	}

	securityErrors := []struct {
		name string
		err  error
	}{
		{
			name: "CertFingerprintMismatch",
			err:  protocol.NewRPCError(protocol.CodeFingerprintInvalid, protocol.ErrCertFingerprintMismatch, "pin mismatch", nil),
		},
		{
			name: "RelayE2EEAuthFailed",
			err:  protocol.NewRPCError(protocol.CodeFingerprintInvalid, protocol.ErrRelayE2EEAuthFailed, "e2ee auth failed", nil),
		},
		{
			name: "Unauthorized",
			err:  protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "bad token", nil),
		},
		{
			name: "PairingExpired",
			err:  protocol.NewRPCError(protocol.CodePairingExpired, protocol.ErrPairingExpired, "pairing expired", nil),
		},
		{
			name: "PairingInvalidCode",
			err:  protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrPairingInvalidCode, "bad pairing code", nil),
		},
		{
			name: "AntigravityPrintBlocked",
			err:  protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrAntigravityPrintBlocked, "agy -p blocked", nil),
		},
		{
			name: "WrappedSecurityError",
			err:  fmt.Errorf("tls verify: %w", protocol.NewRPCError(protocol.CodeFingerprintInvalid, protocol.ErrCertFingerprintMismatch, "wrapped mismatch", nil)),
		},
	}

	for _, tc := range securityErrors {
		t.Run(tc.name, func(t *testing.T) {
			if !transport.IsNonFallbackSecurityError(tc.err) {
				t.Fatalf("IsNonFallbackSecurityError(%v) = false, want true", tc.err)
			}

			var relayCalls atomic.Int32
			reg := transport.NewRegistry()
			reg.Register(stubDialer{mode: protocol.TransportWSS, err: tc.err})
			reg.Register(stubDialer{mode: protocol.TransportRelay, calls: &relayCalls})

			stream, err := reg.Connect(context.Background(), transport.EndpointConfig{
				HostID:        "devbox",
				PrimaryMode:   protocol.TransportWSS,
				Address:       "wss://100.84.12.9:49280/ws",
				RelayFallback: relayEndpoint,
			})
			if stream != nil {
				t.Fatalf("expected nil stream, got %+v", stream)
			}
			if err != tc.err {
				t.Fatalf("expected original error verbatim (%v), got %v", tc.err, err)
			}
			if relayCalls.Load() != 0 {
				t.Fatalf("expected 0 fallback relay calls, got %d", relayCalls.Load())
			}
		})
	}

	t.Run("ContextCanceledBlocksFallback", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var relayCalls atomic.Int32
		reg := transport.NewRegistry()
		reg.Register(stubDialer{
			mode:  protocol.TransportWSS,
			err:   context.Canceled,
			onHit: cancel,
		})
		reg.Register(stubDialer{mode: protocol.TransportRelay, calls: &relayCalls})

		stream, err := reg.Connect(ctx, transport.EndpointConfig{
			HostID:        "devbox",
			PrimaryMode:   protocol.TransportWSS,
			Address:       "wss://100.84.12.9:49280/ws",
			RelayFallback: relayEndpoint,
		})
		if stream != nil {
			t.Fatalf("expected nil stream, got %+v", stream)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled verbatim, got %v", err)
		}
		if relayCalls.Load() != 0 {
			t.Fatalf("expected 0 fallback relay calls on context.Canceled, got %d", relayCalls.Load())
		}
	})

	t.Run("UnreachableNetworkErrorStillFallsBackToRelay", func(t *testing.T) {
		netErr := errors.New("dial tcp 100.84.12.9:49280: connect: connection refused")
		if transport.IsNonFallbackSecurityError(netErr) {
			t.Fatal("IsNonFallbackSecurityError must be false for plain network error")
		}
		if transport.IsNonFallbackSecurityError(nil) {
			t.Fatal("IsNonFallbackSecurityError(nil) must be false")
		}

		var relayCalls atomic.Int32
		reg := transport.NewRegistry()
		reg.Register(stubDialer{mode: protocol.TransportWSS, err: netErr})
		reg.Register(stubDialer{mode: protocol.TransportRelay, calls: &relayCalls})

		stream, err := reg.Connect(context.Background(), transport.EndpointConfig{
			HostID:        "devbox",
			PrimaryMode:   protocol.TransportWSS,
			Address:       "wss://100.84.12.9:49280/ws",
			RelayFallback: relayEndpoint,
		})
		if err != nil {
			t.Fatalf("expected fallback to relay, got error: %v", err)
		}
		defer func() { _ = stream.Close() }()
		if stream.Mode() != protocol.TransportRelay {
			t.Fatalf("Mode() = %q, want %q", stream.Mode(), protocol.TransportRelay)
		}
		if relayCalls.Load() != 1 {
			t.Fatalf("expected 1 fallback relay call, got %d", relayCalls.Load())
		}
	})
}
