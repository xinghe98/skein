package transport_test

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestLocalLoopbackWSAuthAndLargeFrameRoundTrip(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	if len(token) != 64 {
		t.Fatalf("expected 64-char hex bearer token, got len=%d (%q)", len(token), token)
	}
	if !transport.VerifyBearerToken(token, token) {
		t.Fatal("VerifyBearerToken failed on identical token")
	}
	if transport.VerifyBearerToken(token, "") || transport.VerifyBearerToken("", token) {
		t.Fatal("VerifyBearerToken must reject empty tokens")
	}

	handler := transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(token),
		func(ctx context.Context, s transport.Stream) {
			for {
				frame, rErr := s.ReadFrame(ctx)
				if rErr != nil {
					return
				}
				if wErr := s.WriteFrame(ctx, frame); wErr != nil {
					return
				}
			}
		},
	)
	srv := httptest.NewServer(handler)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	dialer := transport.NewLocalDialer()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Wrong token must fail with ErrUnauthorized.
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     wsURL,
		Token:       strings.Repeat("0", 64),
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized on bad token, got %v", err)
	}

	// 2. Non-loopback host must be refused by LocalDialer.
	_, err = dialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "remote",
		PrimaryMode: protocol.TransportLocal,
		Address:     "ws://198.51.100.42:18971/ws",
		Token:       token,
	})
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected ErrInvalidParams on non-loopback local dial, got %v", err)
	}

	// 3. Valid loopback token + 2 MiB diff payload echo.
	stream, err := dialer.Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     wsURL,
		Token:       token,
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial valid: %v", err)
	}
	defer func() { _ = stream.Close() }()

	if stream.Mode() != protocol.TransportLocal {
		t.Fatalf("Mode() = %q, want %q", stream.Mode(), protocol.TransportLocal)
	}

	largePayload := bytes.Repeat([]byte("diff --git a/a.go b/a.go\n"), 80_000) // ~2 MiB
	if err := stream.WriteFrame(ctx, largePayload); err != nil {
		t.Fatalf("WriteFrame(2MiB): %v", err)
	}
	echo, err := stream.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("ReadFrame(2MiB): %v", err)
	}
	if !bytes.Equal(echo, largePayload) {
		t.Fatalf("echoed frame length=%d, want %d", len(echo), len(largePayload))
	}
}
