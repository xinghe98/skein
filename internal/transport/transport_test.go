package transport_test

import (
	"context"
	"errors"
	"testing"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type stubStream struct {
	mode protocol.TransportMode
}

func (s stubStream) Close() error                           { return nil }
func (s stubStream) Mode() protocol.TransportMode           { return s.mode }
func (s stubStream) ReadFrame(context.Context) ([]byte, error) { return nil, nil }
func (s stubStream) WriteFrame(context.Context, []byte) error  { return nil }

type stubDialer struct {
	mode protocol.TransportMode
	err  error
}

func (d stubDialer) Mode() protocol.TransportMode { return d.mode }
func (d stubDialer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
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
