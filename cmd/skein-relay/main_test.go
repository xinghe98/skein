package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSkeinRelayZeroMyGoDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/cmd/skein-relay")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		pkg = strings.TrimSpace(pkg)
		if strings.Contains(pkg, "github.com/egoist/mygo") {
			t.Fatalf("architecture boundary violation: cmd/skein-relay must not depend on mygo, found %q", pkg)
		}
	}
}

func TestSkeinRelayVersionBanner(t *testing.T) {
	var buf bytes.Buffer
	writeVersion(&buf)
	out := buf.String()
	if !strings.Contains(out, "skein-relay "+relayVersion) ||
		!strings.Contains(out, protocol.SchemaVersion) ||
		!strings.Contains(out, "e2ee-blind-relay") ||
		!strings.Contains(out, "zero-telemetry") {
		t.Fatalf("unexpected version output: %q", out)
	}
}

func TestSkeinRelayHealthzAndBlindForwardingRoutes(t *testing.T) {
	rs, err := startRelayServer("127.0.0.1:0", 16)
	if err != nil {
		t.Fatalf("startRelayServer: %v", err)
	}
	defer func() {
		shCtx, shCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shCancel()
		if shErr := rs.Shutdown(shCtx); shErr != nil {
			t.Errorf("Shutdown: %v", shErr)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Verify /healthz reports E2EE blind-relay metadata.
	resp, err := http.Get("http://" + rs.Addr() + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	var health map[string]any
	decErr := json.NewDecoder(resp.Body).Decode(&health)
	_ = resp.Body.Close()
	if decErr != nil {
		t.Fatalf("decode /healthz: %v", decErr)
	}
	if resp.StatusCode != http.StatusOK ||
		health["service"] != "skein-relay" ||
		health["e2ee_blind_relay"] != true ||
		health["zero_telemetry"] != true ||
		health["cipher_suite"] != protocol.RelayCipherSuiteX25519ChaCha20Poly1305 {
		t.Fatalf("unexpected /healthz payload: %+v", health)
	}

	// 2. Verify BOTH /v1/route and /ws bind host & client, emit relay.ready,
	// and blind-forward opaque ciphertext without inspecting or decrypting payloads.
	for _, routePath := range []string{"/v1/route", "/ws"} {
		t.Run("route"+routePath, func(t *testing.T) {
			wsURL := "ws://" + rs.Addr() + routePath
			routeID := "rt_0123456789abcdef_" + strings.Trim(strings.ReplaceAll(routePath, "/", "_"), "_")

			hostConn, _, err := websocket.Dial(ctx, wsURL, nil)
			if err != nil {
				t.Fatalf("dial host %s: %v", wsURL, err)
			}
			defer func() { _ = hostConn.CloseNow() }()

			hostBind, _ := json.Marshal(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameBind,
				RouteID:       routeID,
				Role:          protocol.RelayRoleHost,
			})
			if err := hostConn.Write(ctx, websocket.MessageText, hostBind); err != nil {
				t.Fatalf("host bind write: %v", err)
			}

			clientConn, _, err := websocket.Dial(ctx, wsURL, nil)
			if err != nil {
				t.Fatalf("dial client %s: %v", wsURL, err)
			}
			defer func() { _ = clientConn.CloseNow() }()

			clientBind, _ := json.Marshal(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameBind,
				RouteID:       routeID,
				Role:          protocol.RelayRoleClient,
			})
			if err := clientConn.Write(ctx, websocket.MessageText, clientBind); err != nil {
				t.Fatalf("client bind write: %v", err)
			}

			var hostReady, clientReady protocol.RelayEnvelope
			if _, b, err := hostConn.Read(ctx); err != nil {
				t.Fatalf("host read ready: %v", err)
			} else if err := json.Unmarshal(b, &hostReady); err != nil || hostReady.Type != protocol.RelayFrameReady {
				t.Fatalf("expected host relay.ready, got %+v (err=%v)", hostReady, err)
			}
			if _, b, err := clientConn.Read(ctx); err != nil {
				t.Fatalf("client read ready: %v", err)
			} else if err := json.Unmarshal(b, &clientReady); err != nil || clientReady.Type != protocol.RelayFrameReady {
				t.Fatalf("expected client relay.ready, got %+v (err=%v)", clientReady, err)
			}

			// Opaque arbitrary ciphertext blob (relay must forward verbatim with zero decryption/inspection).
			const opaqueCiphertext = "opaque-aead-ciphertext-blob-not-json-998877"
			ctFrame, _ := json.Marshal(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameCiphertext,
				RouteID:       routeID,
				Seq:           1,
				Nonce:         "AQAAAAAAAAAB",
				Ciphertext:    opaqueCiphertext,
			})
			if err := clientConn.Write(ctx, websocket.MessageText, ctFrame); err != nil {
				t.Fatalf("client write ciphertext: %v", err)
			}

			_, fwdBytes, err := hostConn.Read(ctx)
			if err != nil {
				t.Fatalf("host read forwarded ciphertext: %v", err)
			}
			var fwdEnv protocol.RelayEnvelope
			if err := json.Unmarshal(fwdBytes, &fwdEnv); err != nil {
				t.Fatalf("unmarshal forwarded frame: %v", err)
			}
			if fwdEnv.Type != protocol.RelayFrameCiphertext ||
				fwdEnv.Ciphertext != opaqueCiphertext ||
				fwdEnv.Role != protocol.RelayRoleClient {
				t.Fatalf("unexpected forwarded frame: %+v", fwdEnv)
			}

			// Relay must reject non-ciphertext / non-ping frames after bind.
			badFrame, _ := json.Marshal(protocol.RelayEnvelope{
				SchemaVersion: protocol.SchemaVersion,
				Type:          protocol.RelayFrameReady,
				RouteID:       routeID,
			})
			_ = clientConn.Write(ctx, websocket.MessageText, badFrame)
			_, errBytes, err := clientConn.Read(ctx)
			if err != nil {
				t.Fatalf("expected relay.error on unsupported post-bind frame, got %v", err)
			}
			var errEnv protocol.RelayEnvelope
			if err := json.Unmarshal(errBytes, &errEnv); err != nil || errEnv.Type != protocol.RelayFrameError {
				t.Fatalf("expected RelayFrameError, got %+v (err=%v)", errEnv, err)
			}
		})
	}

	// 3. Full E2EE X25519 + ChaCha20-Poly1305 end-to-end stream through /v1/route,
	// proving relay holds zero keys and plaintext is never exposed to the relay layer.
	id, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}
	relayEndpointURL := "ws://" + rs.Addr() + "/v1/route"

	var (
		hostStream   transport.Stream
		clientStream transport.Stream
		hostErr      error
		clientErr    error
		wg           sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		hostStream, hostErr = transport.AcceptRelayStream(ctx, relayEndpointURL, id.RouteID, id, nil)
	}()
	go func() {
		defer wg.Done()
		// Wait briefly for host to bind route before client binds.
		deadline := time.Now().Add(3 * time.Second)
		for {
			clientStream, clientErr = transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
				HostID:      "host-relay-e2ee",
				PrimaryMode: protocol.TransportRelay,
				RelayFallback: &protocol.RelayEndpoint{
					RelayURL:            relayEndpointURL,
					RouteID:             id.RouteID,
					HostPublicKeyX25519: id.PublicKeyX25519,
				},
			})
			if clientErr == nil || time.Now().After(deadline) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
	}()
	wg.Wait()
	if hostErr != nil || clientErr != nil {
		t.Fatalf("E2EE relay handshake failed: hostErr=%v clientErr=%v", hostErr, clientErr)
	}
	defer func() {
		_ = hostStream.Close()
		_ = clientStream.Close()
	}()

	secretMsg := []byte(`{"jsonrpc":"2.0","id":1,"method":"daemon.ping","secret":"SKEIN_ZERO_PLAINTEXT_RELAY"}`)
	if err := clientStream.WriteFrame(ctx, secretMsg); err != nil {
		t.Fatalf("clientStream.WriteFrame: %v", err)
	}
	gotMsg, err := hostStream.ReadFrame(ctx)
	if err != nil {
		t.Fatalf("hostStream.ReadFrame: %v", err)
	}
	if !bytes.Equal(gotMsg, secretMsg) {
		t.Fatalf("decrypted frame mismatch: got %q, want %q", string(gotMsg), string(secretMsg))
	}
}
