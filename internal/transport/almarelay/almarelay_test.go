package almarelay_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/xinghe98/skein/internal/transport/almarelay"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/internal/transport/relaybridge"
	"github.com/xinghe98/skein/pkg/protocol"
)

const testRouteToken = "rt_0123456789abcdef0123456789abcdef"

func TestProtocolPrimitives(t *testing.T) {
	t.Run("binary framing round-trip and edge cases", func(t *testing.T) {
		payload := []byte{0x00, 0xff, 0x10, 0xfe, 'a', 'b'}
		raw, err := almarelay.EncodeBinary(almarelay.BinWBin, "w42", payload)
		if err != nil {
			t.Fatalf("EncodeBinary failed: %v", err)
		}
		if raw[0] != almarelay.BinWBin || raw[1] != 3 || string(raw[2:5]) != "w42" {
			t.Fatalf("unexpected wire header: %x", raw[:5])
		}
		kind, id, got, ok := almarelay.DecodeBinary(raw)
		if !ok {
			t.Fatalf("DecodeBinary returned ok=false")
		}
		if kind != almarelay.BinWBin || id != "w42" || !bytes.Equal(got, payload) {
			t.Fatalf("DecodeBinary mismatch: kind=%d id=%q payload=%x", kind, id, got)
		}

		// Empty payload + 255-byte id.
		maxID := strings.Repeat("x", 255)
		emptyFrame, err := almarelay.EncodeBinary(almarelay.BinWText, maxID, nil)
		if err != nil {
			t.Fatalf("EncodeBinary maxID failed: %v", err)
		}
		kind, id, got, ok = almarelay.DecodeBinary(emptyFrame)
		if !ok || kind != almarelay.BinWText || id != maxID || len(got) != 0 {
			t.Fatalf("DecodeBinary maxID failed: ok=%v kind=%d idLen=%d payloadLen=%d", ok, kind, len(id), len(got))
		}

		// >255-byte id must fail.
		if _, err := almarelay.EncodeBinary(almarelay.BinHChunk, strings.Repeat("y", 256), []byte("a")); err == nil {
			t.Fatalf("expected error for 256-byte frame id")
		} else if strings.Contains(strings.ToLower(err.Error()), "alma") {
			t.Fatalf("EncodeBinary error leaked vendor name: %v", err)
		}

		// Malformed / truncated frames.
		for _, bad := range [][]byte{nil, {}, {1}, {3, 5, 'w', '1'}} {
			if _, _, _, ok := almarelay.DecodeBinary(bad); ok {
				t.Fatalf("expected DecodeBinary(%x) to return ok=false", bad)
			}
		}
	})

	t.Run("URL normalization and route construction", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{"http://127.0.0.1:8787", "ws://127.0.0.1:8787"},
			{"http://127.0.0.1:8787/", "ws://127.0.0.1:8787"},
			{"https://relay.example.com", "wss://relay.example.com"},
			{"https://relay.example.com/sub/relay///", "wss://relay.example.com/sub/relay"},
			{"ws://localhost:9000/prefix/", "ws://localhost:9000/prefix"},
			{"wss://relay.example.com:8443/v1/", "wss://relay.example.com:8443/v1"},
		}
		for _, tc := range cases {
			u, err := almarelay.NormalizeBaseWSURL(tc.in)
			if err != nil {
				t.Fatalf("NormalizeBaseWSURL(%q) error: %v", tc.in, err)
			}
			if u.String() != tc.want {
				t.Fatalf("NormalizeBaseWSURL(%q) = %q, want %q", tc.in, u.String(), tc.want)
			}
		}

		for _, bad := range []string{"", "   ", "ftp://relay.example.com", "https://", "://bad", "relay.example.com"} {
			if _, err := almarelay.NormalizeBaseWSURL(bad); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
				t.Fatalf("NormalizeBaseWSURL(%q) expected ErrInvalidParams, got %v", bad, err)
			} else if strings.Contains(strings.ToLower(err.Error()), "alma") {
				t.Fatalf("NormalizeBaseWSURL(%q) error leaked vendor name: %v", bad, err)
			}
		}

		sum := sha256.Sum256([]byte(testRouteToken))
		wantHash := hex.EncodeToString(sum[:])
		if got := almarelay.TokenHashHex(testRouteToken); got != wantHash {
			t.Fatalf("TokenHashHex = %q, want %q", got, wantHash)
		}

		agentURL, err := almarelay.AgentWSURL("https://relay.example.com/proxy/", testRouteToken)
		if err != nil {
			t.Fatalf("AgentWSURL failed: %v", err)
		}
		wantAgent := "wss://relay.example.com/proxy/agent?th=" + wantHash
		if agentURL != wantAgent {
			t.Fatalf("AgentWSURL = %q, want %q", agentURL, wantAgent)
		}

		clientURL, err := almarelay.ClientWSURL("https://relay.example.com/proxy/", testRouteToken, "")
		if err != nil {
			t.Fatalf("ClientWSURL default failed: %v", err)
		}
		wantClient := "wss://relay.example.com/proxy/c/" + testRouteToken + almarelay.DefaultTunnelPath
		if clientURL != wantClient {
			t.Fatalf("ClientWSURL = %q, want %q", clientURL, wantClient)
		}

		customClientURL, err := almarelay.ClientWSURL("http://127.0.0.1:8787/", testRouteToken, "__custom__")
		if err != nil {
			t.Fatalf("ClientWSURL custom failed: %v", err)
		}
		wantCustom := "ws://127.0.0.1:8787/c/" + testRouteToken + "/__custom__"
		if customClientURL != wantCustom {
			t.Fatalf("ClientWSURL custom = %q, want %q", customClientURL, wantCustom)
		}
	})

	t.Run("route token validation", func(t *testing.T) {
		valid := []string{
			strings.Repeat("a", 16),
			strings.Repeat("Z", 128),
			"AbCdEf_0123456789-xyz",
		}
		for _, tok := range valid {
			if err := almarelay.ValidateRouteToken(tok); err != nil {
				t.Fatalf("ValidateRouteToken(%q) unexpected error: %v", tok, err)
			}
		}
		invalid := []string{
			"",
			strings.Repeat("a", 15),
			strings.Repeat("a", 129),
			"invalid/token/with/slashes",
			"invalid token with spaces",
			"invalid.token.with.dots!",
		}
		for _, tok := range invalid {
			if err := almarelay.ValidateRouteToken(tok); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
				t.Fatalf("ValidateRouteToken(%q) expected ErrInvalidParams, got %v", tok, err)
			} else if strings.Contains(strings.ToLower(err.Error()), "alma") {
				t.Fatalf("ValidateRouteToken(%q) error leaked vendor name: %v", tok, err)
			}
		}
	})

	t.Run("close code sanitization", func(t *testing.T) {
		cases := []struct {
			in, want int
		}{
			{1000, 1000},
			{1001, 1000},
			{1006, 1000},
			{2999, 1000},
			{3000, 3000},
			{4000, 4000},
			{4999, 4999},
			{5000, 1000},
			{-1, 1000},
		}
		for _, tc := range cases {
			if got := almarelay.SanitizeCloseCode(tc.in); got != tc.want {
				t.Fatalf("SanitizeCloseCode(%d) = %d, want %d", tc.in, got, tc.want)
			}
		}
	})

	t.Run("register frame resume array wire encoding", func(t *testing.T) {
		for _, disableResume := range []bool{false, true} {
			captured := make(chan string, 1)
			spy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
				if err != nil {
					return
				}
				defer ws.CloseNow()
				_, data, err := ws.Read(r.Context())
				if err != nil {
					return
				}
				captured <- string(data)
				_ = ws.Write(r.Context(), websocket.MessageText, []byte(`{"t":"registered","proto":3,"window":1048576}`))
				_, _, _ = ws.Read(r.Context())
			}))
			defer spy.Close()

			p := almarelay.NewProvider(almarelay.Options{DisableResume: disableResume})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
				RelayURL:   spy.URL,
				RouteToken: testRouteToken,
				HostName:   "test-host",
				Version:    "1.0.0",
			})
			if err != nil {
				cancel()
				t.Fatalf("ListenRaw failed: %v", err)
			}

			select {
			case raw := <-captured:
				if disableResume {
					if strings.Contains(raw, `"resume"`) {
						t.Fatalf("DisableResume=true must omit resume field, got %s", raw)
					}
				} else {
					if !strings.Contains(raw, `"resume":[]`) {
						t.Fatalf("DisableResume=false must send \"resume\":[], got %s", raw)
					}
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for register frame")
			}

			_ = listener.Close()
			cancel()
		}
	})
}

func TestProtocolVersionsRoundTrip(t *testing.T) {
	for _, protoVer := range []int{1, 2, 3} {
		protoVer := protoVer
		t.Run(fmt.Sprintf("proto_v%d", protoVer), func(t *testing.T) {
			srv := relaytest.New(relaytest.Options{
				MaxProtocol:  protoVer,
				StreamWindow: 128 << 10,
			})
			defer srv.Close()

			connected := make(chan relaybridge.ConnectionInfo, 2)
			p := almarelay.NewProvider(almarelay.Options{})
			if p.Name() != almarelay.ProviderName {
				t.Fatalf("Provider.Name() = %q, want %q", p.Name(), almarelay.ProviderName)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
				RelayURL:   srv.URL(),
				RouteToken: testRouteToken,
				HostName:   "skein-test-host",
				Version:    "0.1.0",
				OnConnected: func(info relaybridge.ConnectionInfo) {
					connected <- info
				},
			})
			if err != nil {
				t.Fatalf("ListenRaw failed: %v", err)
			}
			defer listener.Close()

			select {
			case info := <-connected:
				if info.Provider != almarelay.ProviderName {
					t.Fatalf("unexpected provider %q", info.Provider)
				}
				if info.ProtocolVersion != protoVer {
					t.Fatalf("negotiated proto = %d, want %d", info.ProtocolVersion, protoVer)
				}
				if protoVer == 3 && info.StreamWindow != 128<<10 {
					t.Fatalf("proto 3 window = %d, want %d", info.StreamWindow, 128<<10)
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for OnConnected")
			}

			clientConn, err := p.DialRaw(ctx, relaybridge.ClientConfig{
				RelayURL:   srv.WSURL(),
				RouteToken: testRouteToken,
			})
			if err != nil {
				t.Fatalf("DialRaw failed: %v", err)
			}
			defer clientConn.Close()

			hostConn, err := listener.AcceptRaw(ctx)
			if err != nil {
				t.Fatalf("AcceptRaw failed: %v", err)
			}
			defer hostConn.Close()

			// Exchange arbitrary binary frames (including NUL, high bytes, empty, and 32 KiB payload).
			frames := [][]byte{
				[]byte{0x00, 0x01, 0xfe, 0xff, 'h', 'i'},
				{},
				bytes.Repeat([]byte{0xab, 0xcd, 0xef, 0x01}, 8192),
			}
			for i, msg := range frames {
				if err := clientConn.WriteRaw(ctx, msg); err != nil {
					t.Fatalf("client WriteRaw[%d] failed: %v", i, err)
				}
				gotHost, err := hostConn.ReadRaw(ctx)
				if err != nil {
					t.Fatalf("host ReadRaw[%d] failed: %v", i, err)
				}
				if !bytes.Equal(gotHost, msg) {
					t.Fatalf("client->host[%d] mismatch: got len=%d want len=%d", i, len(gotHost), len(msg))
				}

				reply := append([]byte{byte(i)}, msg...)
				if err := hostConn.WriteRaw(ctx, reply); err != nil {
					t.Fatalf("host WriteRaw[%d] failed: %v", i, err)
				}
				gotClient, err := clientConn.ReadRaw(ctx)
				if err != nil {
					t.Fatalf("client ReadRaw[%d] failed: %v", i, err)
				}
				if !bytes.Equal(gotClient, reply) {
					t.Fatalf("host->client[%d] mismatch: got len=%d want len=%d", i, len(gotClient), len(reply))
				}
			}

			// Verify clean EOF on close.
			if err := clientConn.Close(); err != nil {
				t.Fatalf("client Close failed: %v", err)
			}
			if _, err := hostConn.ReadRaw(ctx); !errors.Is(err, io.EOF) {
				t.Fatalf("expected io.EOF on host after client close, got %v", err)
			}
		})
	}
}

func TestMultiClientConcurrentMultiplexing(t *testing.T) {
	srv := relaytest.New(relaytest.Options{MaxProtocol: 3})
	defer srv.Close()

	p := almarelay.NewProvider(almarelay.Options{})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
		RelayURL:   srv.URL(),
		RouteToken: testRouteToken,
	})
	if err != nil {
		t.Fatalf("ListenRaw failed: %v", err)
	}
	defer listener.Close()

	if !srv.WaitForAgent(5 * time.Second) {
		t.Fatalf("timed out waiting for agent registration")
	}

	const (
		numClients = 5
		numMsgs    = 10
	)

	// Host echo loop handling each accepted stream concurrently.
	var hostWG sync.WaitGroup
	hostErrCh := make(chan error, numClients)
	hostWG.Add(1)
	go func() {
		defer hostWG.Done()
		for i := 0; i < numClients; i++ {
			conn, err := listener.AcceptRaw(ctx)
			if err != nil {
				hostErrCh <- fmt.Errorf("AcceptRaw[%d]: %w", i, err)
				return
			}
			hostWG.Add(1)
			go func(c relaybridge.RawFrameConn) {
				defer hostWG.Done()
				defer c.Close()
				for m := 0; m < numMsgs; m++ {
					data, err := c.ReadRaw(ctx)
					if err != nil {
						hostErrCh <- fmt.Errorf("host ReadRaw: %w", err)
						return
					}
					resp := append([]byte("echo:"), data...)
					if err := c.WriteRaw(ctx, resp); err != nil {
						hostErrCh <- fmt.Errorf("host WriteRaw: %w", err)
						return
					}
				}
			}(conn)
		}
	}()

	// Launch 5 concurrent clients.
	var clientWG sync.WaitGroup
	clientErrCh := make(chan error, numClients)
	for cid := 0; cid < numClients; cid++ {
		clientWG.Add(1)
		go func(id int) {
			defer clientWG.Done()
			c, err := p.DialRaw(ctx, relaybridge.ClientConfig{
				RelayURL:   srv.URL(),
				RouteToken: testRouteToken,
			})
			if err != nil {
				clientErrCh <- fmt.Errorf("client[%d] DialRaw: %w", id, err)
				return
			}
			defer c.Close()

			for m := 0; m < numMsgs; m++ {
				payload := []byte(fmt.Sprintf("client-%d-msg-%d", id, m))
				if err := c.WriteRaw(ctx, payload); err != nil {
					clientErrCh <- fmt.Errorf("client[%d] WriteRaw[%d]: %w", id, m, err)
					return
				}
				got, err := c.ReadRaw(ctx)
				if err != nil {
					clientErrCh <- fmt.Errorf("client[%d] ReadRaw[%d]: %w", id, m, err)
					return
				}
				want := append([]byte("echo:"), payload...)
				if !bytes.Equal(got, want) {
					clientErrCh <- fmt.Errorf("client[%d] cross-talk: got %q, want %q", id, got, want)
					return
				}
			}
		}(cid)
	}

	clientWG.Wait()
	hostWG.Wait()
	close(clientErrCh)
	close(hostErrCh)

	for err := range clientErrCh {
		t.Fatal(err)
	}
	for err := range hostErrCh {
		t.Fatal(err)
	}
}

func TestProtocol3PerStreamFlowControlNoHOLBlocking(t *testing.T) {
	const window = 64 << 10 // 64 KiB minimum window

	srv := relaytest.New(relaytest.Options{
		MaxProtocol:  3,
		StreamWindow: window,
		ManualAck:    true,
	})
	defer srv.Close()

	connected := make(chan relaybridge.ConnectionInfo, 1)
	p := almarelay.NewProvider(almarelay.Options{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
		RelayURL:   srv.URL(),
		RouteToken: testRouteToken,
		OnConnected: func(info relaybridge.ConnectionInfo) {
			connected <- info
		},
	})
	if err != nil {
		t.Fatalf("ListenRaw failed: %v", err)
	}
	defer listener.Close()

	info := <-connected
	if info.ProtocolVersion != 3 || info.StreamWindow != window {
		t.Fatalf("expected proto=3 window=%d, got proto=%d window=%d", window, info.ProtocolVersion, info.StreamWindow)
	}

	// Open Stream A first so its deterministic ID is "w1".
	clientA, err := p.DialRaw(ctx, relaybridge.ClientConfig{RelayURL: srv.URL(), RouteToken: testRouteToken})
	if err != nil {
		t.Fatalf("clientA DialRaw failed: %v", err)
	}
	defer clientA.Close()
	hostA, err := listener.AcceptRaw(ctx)
	if err != nil {
		t.Fatalf("AcceptRaw A failed: %v", err)
	}
	defer hostA.Close()

	// Open Stream B second ("w2").
	clientB, err := p.DialRaw(ctx, relaybridge.ClientConfig{RelayURL: srv.URL(), RouteToken: testRouteToken})
	if err != nil {
		t.Fatalf("clientB DialRaw failed: %v", err)
	}
	defer clientB.Close()
	hostB, err := listener.AcceptRaw(ctx)
	if err != nil {
		t.Fatalf("AcceptRaw B failed: %v", err)
	}
	defer hostB.Close()

	streamIDs := srv.StreamIDs(testRouteToken)
	if len(streamIDs) != 2 {
		t.Fatalf("expected 2 active streams, got %v", streamIDs)
	}
	streamIDA := streamIDs[0] // "w1"

	// Fill Stream A's exact 64 KiB window with a single frame (never split).
	chunkA1 := bytes.Repeat([]byte{'A'}, window)
	if err := hostA.WriteRaw(ctx, chunkA1); err != nil {
		t.Fatalf("hostA first WriteRaw failed: %v", err)
	}
	gotA1, err := clientA.ReadRaw(ctx)
	if err != nil || !bytes.Equal(gotA1, chunkA1) {
		t.Fatalf("clientA ReadRaw first chunk failed: err=%v len=%d", err, len(gotA1))
	}

	// Second write on Stream A MUST block because unacked (64 KiB) >= window (64 KiB)
	// and ManualAck=true has not sent any ack yet.
	chunkA2 := []byte("unblocked-after-ack")
	writeA2Done := make(chan error, 1)
	go func() {
		writeA2Done <- hostA.WriteRaw(ctx, chunkA2)
	}()

	// While Stream A is paused, Stream B MUST continue completely unobstructed!
	for i := 0; i < 3; i++ {
		msgB := []byte(fmt.Sprintf("fast-stream-B-%d", i))
		if err := hostB.WriteRaw(ctx, msgB); err != nil {
			t.Fatalf("hostB WriteRaw[%d] blocked or failed: %v", i, err)
		}
		gotB, err := clientB.ReadRaw(ctx)
		if err != nil || !bytes.Equal(gotB, msgB) {
			t.Fatalf("clientB ReadRaw[%d] failed: err=%v got=%q", i, err, gotB)
		}
	}

	// Verify Stream A is STILL paused before FlushAck.
	select {
	case err := <-writeA2Done:
		t.Fatalf("Stream A write should still be paused before ack, but completed early with err=%v", err)
	case <-time.After(80 * time.Millisecond):
	}

	// Now grant credit to Stream A via FlushAck -> Stream A must unblock immediately!
	srv.FlushAck(testRouteToken, streamIDA, window)

	select {
	case err := <-writeA2Done:
		if err != nil {
			t.Fatalf("hostA second WriteRaw failed after FlushAck: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("hostA second WriteRaw did not unblock after FlushAck")
	}

	gotA2, err := clientA.ReadRaw(ctx)
	if err != nil || !bytes.Equal(gotA2, chunkA2) {
		t.Fatalf("clientA ReadRaw second chunk failed: err=%v got=%q", err, gotA2)
	}
}

func TestStrictE2EEOnlyEnforcement(t *testing.T) {
	for _, protoVer := range []int{1, 3} {
		protoVer := protoVer
		t.Run(fmt.Sprintf("proto_v%d", protoVer), func(t *testing.T) {
			srv := relaytest.New(relaytest.Options{MaxProtocol: protoVer})
			defer srv.Close()

			p := almarelay.NewProvider(almarelay.Options{})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
				RelayURL:   srv.URL(),
				RouteToken: testRouteToken,
			})
			if err != nil {
				t.Fatalf("ListenRaw failed: %v", err)
			}
			defer listener.Close()

			if !srv.WaitForAgent(5 * time.Second) {
				t.Fatalf("timed out waiting for agent")
			}

			// 1. Plaintext HTTP GET -> MUST return 403 Forbidden.
			resp, err := http.Get(srv.URL() + "/c/" + testRouteToken + "/api/sessions")
			if err != nil {
				t.Fatalf("http.Get failed: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("plaintext HTTP status = %d, want 403 Forbidden (body=%q)", resp.StatusCode, string(body))
			}
			if !strings.Contains(string(body), "e2ee websocket tunnel required") {
				t.Fatalf("unexpected 403 body: %q", string(body))
			}

			// 2. Wrong WebSocket tunnel paths -> rejected with werr (close 1011), NEVER accepted.
			badPaths := []string{
				"/ws",
				almarelay.DefaultTunnelPath + "/extra",
				almarelay.DefaultTunnelPath + "?x=1",
			}
			for _, badPath := range badPaths {
				badProvider := almarelay.NewProvider(almarelay.Options{TunnelPath: badPath})
				c, err := badProvider.DialRaw(ctx, relaybridge.ClientConfig{
					RelayURL:   srv.URL(),
					RouteToken: testRouteToken,
				})
				if err != nil {
					t.Fatalf("dial badPath %q unexpectedly failed during HTTP upgrade: %v", badPath, err)
				}
				_, readErr := c.ReadRaw(ctx)
				_ = c.Close()
				if readErr == nil {
					t.Fatalf("expected badPath %q to be rejected and closed", badPath)
				}
				if code := websocket.CloseStatus(readErr); code != websocket.StatusInternalError {
					t.Fatalf("badPath %q close status = %d, want 1011 (err=%v)", badPath, code, readErr)
				}
			}

			// 3. Valid tunnel path still works AND is the ONLY stream accepted!
			validClient, err := p.DialRaw(ctx, relaybridge.ClientConfig{
				RelayURL:   srv.URL(),
				RouteToken: testRouteToken,
			})
			if err != nil {
				t.Fatalf("valid DialRaw failed: %v", err)
			}
			defer validClient.Close()

			if err := validClient.WriteRaw(ctx, []byte("legit-e2ee")); err != nil {
				t.Fatalf("valid WriteRaw failed: %v", err)
			}

			accepted, err := listener.AcceptRaw(ctx)
			if err != nil {
				t.Fatalf("AcceptRaw failed: %v", err)
			}
			defer accepted.Close()

			got, err := accepted.ReadRaw(ctx)
			if err != nil || string(got) != "legit-e2ee" {
				t.Fatalf("accepted stream did not belong to valid client: err=%v got=%q", err, got)
			}
		})
	}
}

func TestAuthAndTerminalCloseCodes(t *testing.T) {
	t.Run("wrong registration key closes 4003 with ErrUnauthorized and no retry loop", func(t *testing.T) {
		srv := relaytest.New(relaytest.Options{RegistrationKey: "super-secret-key"})
		defer srv.Close()

		p := almarelay.NewProvider(almarelay.Options{InitialBackoff: 10 * time.Millisecond})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
			AuthKey:    "wrong-key",
		})
		if err != nil {
			t.Fatalf("ListenRaw failed: %v", err)
		}
		defer listener.Close()

		_, err = listener.AcceptRaw(ctx)
		if !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
			t.Fatalf("AcceptRaw expected ErrUnauthorized on 4003, got %v", err)
		}
	})

	t.Run("valid registration key succeeds", func(t *testing.T) {
		srv := relaytest.New(relaytest.Options{RegistrationKey: "super-secret-key"})
		defer srv.Close()

		p := almarelay.NewProvider(almarelay.Options{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
			AuthKey:    "super-secret-key",
		})
		if err != nil {
			t.Fatalf("ListenRaw failed: %v", err)
		}
		defer listener.Close()

		if !srv.WaitForAgent(3 * time.Second) {
			t.Fatalf("expected agent with valid key to register")
		}
		if srv.ActiveAgents() != 1 {
			t.Fatalf("ActiveAgents = %d, want 1", srv.ActiveAgents())
		}
	})

	t.Run("4401 relay token and 4002 token hash terminal close codes", func(t *testing.T) {
		cases := []struct {
			name     string
			code     int
			wantCode protocol.ErrorCode
		}{
			{"invalid_relay_token_4401", almarelay.CloseInvalidRelayToken, protocol.ErrUnauthorized},
			{"invalid_token_hash_4002", almarelay.CloseInvalidTokenHash, protocol.ErrInvalidParams},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var attempts atomic.Int32
				stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
					if err != nil {
						return
					}
					attempts.Add(1)
					_, _, _ = ws.Read(r.Context())
					_ = ws.Write(r.Context(), websocket.MessageText, []byte(`{"t":"error","message":"rejected"}`))
					_ = ws.Close(websocket.StatusCode(tc.code), "rejected")
				}))
				defer stub.Close()

				p := almarelay.NewProvider(almarelay.Options{InitialBackoff: 10 * time.Millisecond})
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
					RelayURL:   stub.URL,
					RouteToken: testRouteToken,
				})
				if err != nil {
					t.Fatalf("ListenRaw failed: %v", err)
				}
				defer listener.Close()

				_, err = listener.AcceptRaw(ctx)
				if !protocol.IsErrorCode(err, tc.wantCode) {
					t.Fatalf("AcceptRaw expected %s, got %v", tc.wantCode, err)
				}
				if got := attempts.Load(); got != 1 {
					t.Fatalf("expected exactly 1 connection attempt without retry loop, got %d", got)
				}
			})
		}
	})

	t.Run("offline route returns ErrRelayRouteNotFound from HTTP 502", func(t *testing.T) {
		srv := relaytest.New(relaytest.Options{})
		defer srv.Close()

		p := almarelay.NewProvider(almarelay.Options{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, err := p.DialRaw(ctx, relaybridge.ClientConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
		})
		if !protocol.IsErrorCode(err, protocol.ErrRelayRouteNotFound) {
			t.Fatalf("DialRaw on offline route expected ErrRelayRouteNotFound, got %v", err)
		}
		if strings.Contains(strings.ToLower(err.Error()), "alma") {
			t.Fatalf("DialRaw offline route error leaked vendor name: %v", err)
		}
	})

	t.Run("unreachable relay returns ErrRelayUnreachable", func(t *testing.T) {
		srv := relaytest.New(relaytest.Options{})
		deadURL := srv.URL()
		srv.Close()

		p := almarelay.NewProvider(almarelay.Options{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, err := p.DialRaw(ctx, relaybridge.ClientConfig{
			RelayURL:   deadURL,
			RouteToken: testRouteToken,
		})
		if !protocol.IsErrorCode(err, protocol.ErrRelayUnreachable) {
			t.Fatalf("DialRaw on closed relay expected ErrRelayUnreachable, got %v", err)
		}
		if strings.Contains(strings.ToLower(err.Error()), "alma") {
			t.Fatalf("DialRaw unreachable error leaked vendor name: %v", err)
		}
	})

	t.Run("superseded agent 4000 exits cleanly without fighting second host", func(t *testing.T) {
		srv := relaytest.New(relaytest.Options{})
		defer srv.Close()

		p := almarelay.NewProvider(almarelay.Options{InitialBackoff: 15 * time.Millisecond})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		h1Connected := make(chan struct{}, 2)
		h1, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
			HostName:   "host-1",
			OnConnected: func(relaybridge.ConnectionInfo) {
				h1Connected <- struct{}{}
			},
		})
		if err != nil {
			t.Fatalf("ListenRaw host-1 failed: %v", err)
		}
		defer h1.Close()

		<-h1Connected

		h1AcceptErr := make(chan error, 1)
		go func() {
			_, err := h1.AcceptRaw(ctx)
			h1AcceptErr <- err
		}()

		// Second host registers with same routeToken -> supersedes host-1 with close 4000.
		h2Connected := make(chan struct{}, 2)
		h2, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
			HostName:   "host-2",
			OnConnected: func(relaybridge.ConnectionInfo) {
				h2Connected <- struct{}{}
			},
		})
		if err != nil {
			t.Fatalf("ListenRaw host-2 failed: %v", err)
		}
		defer h2.Close()

		<-h2Connected

		select {
		case err := <-h1AcceptErr:
			if !protocol.IsErrorCode(err, protocol.ErrRelayUnreachable) {
				t.Fatalf("host-1 AcceptRaw expected ErrRelayUnreachable on 4000, got %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("host-1 AcceptRaw did not exit promptly after being superseded")
		}

		// Verify host-1 did not reconnect and host-2 serves clients cleanly.
		select {
		case <-h1Connected:
			t.Fatalf("superseded host-1 must not redial and fight host-2")
		case <-time.After(100 * time.Millisecond):
		}

		c, err := p.DialRaw(ctx, relaybridge.ClientConfig{RelayURL: srv.URL(), RouteToken: testRouteToken})
		if err != nil {
			t.Fatalf("client DialRaw to host-2 failed: %v", err)
		}
		defer c.Close()

		h2Conn, err := h2.AcceptRaw(ctx)
		if err != nil {
			t.Fatalf("host-2 AcceptRaw failed: %v", err)
		}
		defer h2Conn.Close()

		if err := c.WriteRaw(ctx, []byte("to-host-2")); err != nil {
			t.Fatalf("client WriteRaw failed: %v", err)
		}
		got, err := h2Conn.ReadRaw(ctx)
		if err != nil || string(got) != "to-host-2" {
			t.Fatalf("host-2 ReadRaw = %q, %v", got, err)
		}
	})
}

func TestResumeGraceRecovery(t *testing.T) {
	srv := relaytest.New(relaytest.Options{
		MaxProtocol: 3,
		ResumeGrace: 5 * time.Second,
	})
	defer srv.Close()

	connected := make(chan relaybridge.ConnectionInfo, 4)
	p := almarelay.NewProvider(almarelay.Options{
		InitialBackoff: 20 * time.Millisecond,
		MaxBackoff:     200 * time.Millisecond,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
		RelayURL:   srv.URL(),
		RouteToken: testRouteToken,
		OnConnected: func(info relaybridge.ConnectionInfo) {
			connected <- info
		},
	})
	if err != nil {
		t.Fatalf("ListenRaw failed: %v", err)
	}
	defer listener.Close()

	firstInfo := <-connected
	if len(firstInfo.ResumedStreams) != 0 {
		t.Fatalf("first connect should have no resumed streams, got %v", firstInfo.ResumedStreams)
	}

	clientConn, err := p.DialRaw(ctx, relaybridge.ClientConfig{
		RelayURL:   srv.URL(),
		RouteToken: testRouteToken,
	})
	if err != nil {
		t.Fatalf("DialRaw failed: %v", err)
	}
	defer clientConn.Close()

	hostConn, err := listener.AcceptRaw(ctx)
	if err != nil {
		t.Fatalf("AcceptRaw failed: %v", err)
	}
	defer hostConn.Close()

	// Exchange an initial round-trip so stream is opened and Protocol 3 ack has
	// arrived (host writes -> client reads -> client sends sync -> host reads,
	// guaranteeing the prior ack was processed on the agent WS before DropAgentConn).
	if err := hostConn.WriteRaw(ctx, []byte("before-drop")); err != nil {
		t.Fatalf("host WriteRaw before drop failed: %v", err)
	}
	if got, err := clientConn.ReadRaw(ctx); err != nil || string(got) != "before-drop" {
		t.Fatalf("client ReadRaw before drop = %q, %v", got, err)
	}
	if err := clientConn.WriteRaw(ctx, []byte("ack-barrier")); err != nil {
		t.Fatalf("client WriteRaw barrier failed: %v", err)
	}
	if got, err := hostConn.ReadRaw(ctx); err != nil || string(got) != "ack-barrier" {
		t.Fatalf("host ReadRaw barrier = %q, %v", got, err)
	}

	// Abruptly kill the agent WS. The mock server enters goAway grace immediately.
	srv.DropAgentConn(testRouteToken)

	// Send a client message while the agent socket is dropped (parked by relay).
	if err := clientConn.WriteRaw(ctx, []byte("parked-during-drop")); err != nil {
		t.Fatalf("client WriteRaw during drop failed: %v", err)
	}

	// Wait for host automatic reconnect + resume.
	var secondInfo relaybridge.ConnectionInfo
	select {
	case secondInfo = <-connected:
	case <-time.After(4 * time.Second):
		t.Fatalf("timed out waiting for host reconnect and resume")
	}
	if len(secondInfo.ResumedStreams) != 1 || secondInfo.ResumedStreams[0] != "w1" {
		t.Fatalf("expected ResumedStreams=[\"w1\"], got %v", secondInfo.ResumedStreams)
	}

	// The parked message MUST arrive intact on the EXISTING hostConn!
	gotParked, err := hostConn.ReadRaw(ctx)
	if err != nil || string(gotParked) != "parked-during-drop" {
		t.Fatalf("host ReadRaw parked message = %q, %v", gotParked, err)
	}

	// Bidirectional traffic MUST continue seamlessly on the resumed stream!
	if err := hostConn.WriteRaw(ctx, []byte("reply-after-resume")); err != nil {
		t.Fatalf("host WriteRaw after resume failed: %v", err)
	}
	gotAfter, err := clientConn.ReadRaw(ctx)
	if err != nil || string(gotAfter) != "reply-after-resume" {
		t.Fatalf("client ReadRaw after resume = %q, %v", gotAfter, err)
	}
}

func TestDisableResumeClosesStreamsOnAgentDrop(t *testing.T) {
	srv := relaytest.New(relaytest.Options{
		MaxProtocol: 3,
		ResumeGrace: 5 * time.Second,
	})
	defer srv.Close()

	connected := make(chan relaybridge.ConnectionInfo, 4)
	p := almarelay.NewProvider(almarelay.Options{
		DisableResume:  true,
		InitialBackoff: 20 * time.Millisecond,
		MaxBackoff:     200 * time.Millisecond,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
		RelayURL:   srv.URL(),
		RouteToken: testRouteToken,
		OnConnected: func(info relaybridge.ConnectionInfo) {
			connected <- info
		},
	})
	if err != nil {
		t.Fatalf("ListenRaw failed: %v", err)
	}
	defer listener.Close()

	<-connected

	clientConn, err := p.DialRaw(ctx, relaybridge.ClientConfig{RelayURL: srv.URL(), RouteToken: testRouteToken})
	if err != nil {
		t.Fatalf("DialRaw failed: %v", err)
	}
	defer clientConn.Close()

	hostConn, err := listener.AcceptRaw(ctx)
	if err != nil {
		t.Fatalf("AcceptRaw failed: %v", err)
	}
	defer hostConn.Close()

	srv.DropAgentConn(testRouteToken)

	// Without resume, existing hostConn and clientConn MUST close cleanly.
	if _, err := hostConn.ReadRaw(ctx); err == nil {
		t.Fatalf("expected hostConn to close when DisableResume=true")
	}
	if _, err := clientConn.ReadRaw(ctx); err == nil {
		t.Fatalf("expected clientConn to close when DisableResume=true")
	}

	// Host still reconnects cleanly and accepts new clients.
	select {
	case info := <-connected:
		if len(info.ResumedStreams) != 0 {
			t.Fatalf("expected no resumed streams when DisableResume=true, got %v", info.ResumedStreams)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for reconnect")
	}
}

func TestListenRawValidatesConfigSynchronously(t *testing.T) {
	p := almarelay.NewProvider(almarelay.Options{})
	ctx := context.Background()

	if _, err := p.ListenRaw(ctx, relaybridge.HostConfig{RelayURL: "ftp://bad", RouteToken: testRouteToken}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for bad RelayURL, got %v", err)
	}
	if _, err := p.ListenRaw(ctx, relaybridge.HostConfig{RelayURL: "https://relay.example.com", RouteToken: "short"}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for bad RouteToken, got %v", err)
	}
}

func TestSendPush(t *testing.T) {
	t.Run("supported relay returns push results", func(t *testing.T) {
		var received []relaybridge.PushNotification
		var mu sync.Mutex
		srv := relaytest.New(relaytest.Options{
			PushHandler: func(notes []relaybridge.PushNotification) ([]relaybridge.PushResult, bool) {
				mu.Lock()
				received = append([]relaybridge.PushNotification(nil), notes...)
				mu.Unlock()
				out := make([]relaybridge.PushResult, len(notes))
				for i, n := range notes {
					out[i] = relaybridge.PushResult{Token: n.Token, Status: 200}
				}
				return out, false
			},
		})
		defer srv.Close()

		p := almarelay.NewProvider(almarelay.Options{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
		})
		if err != nil {
			t.Fatalf("ListenRaw failed: %v", err)
		}
		defer listener.Close()

		if !srv.WaitForAgent(3 * time.Second) {
			t.Fatalf("timed out waiting for agent")
		}

		ps, ok := listener.(relaybridge.PushSender)
		if !ok {
			t.Fatalf("host listener does not implement relaybridge.PushSender")
		}

		notes := []relaybridge.PushNotification{
			{
				Platform:    "apns",
				Token:       "apns-token-1",
				Environment: "production",
				PushType:    "liveactivity",
				Priority:    5,
				Payload:     map[string]any{"aps": map[string]any{"event": "update"}},
			},
			{
				Platform: "fcm",
				Token:    "fcm-token-2",
				Payload:  map[string]any{"data": map[string]any{"kind": "approval"}},
			},
		}

		results, unsupported, err := ps.SendPush(ctx, notes)
		if err != nil {
			t.Fatalf("SendPush failed: %v", err)
		}
		if unsupported {
			t.Fatalf("expected unsupported=false")
		}
		if len(results) != 2 || results[0].Token != "apns-token-1" || results[0].Status != 200 || results[1].Token != "fcm-token-2" || results[1].Status != 200 {
			t.Fatalf("unexpected push results: %+v", results)
		}

		mu.Lock()
		defer mu.Unlock()
		if len(received) != 2 || received[0].PushType != "liveactivity" || received[1].Platform != "fcm" {
			t.Fatalf("unexpected notifications received by relay: %+v", received)
		}
	})

	t.Run("unsupported relay reports unsupported=true", func(t *testing.T) {
		srv := relaytest.New(relaytest.Options{PushHandler: nil})
		defer srv.Close()

		p := almarelay.NewProvider(almarelay.Options{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   srv.URL(),
			RouteToken: testRouteToken,
		})
		if err != nil {
			t.Fatalf("ListenRaw failed: %v", err)
		}
		defer listener.Close()

		if !srv.WaitForAgent(3 * time.Second) {
			t.Fatalf("timed out waiting for agent")
		}

		ps := listener.(relaybridge.PushSender)
		results, unsupported, err := ps.SendPush(ctx, []relaybridge.PushNotification{
			{Platform: "apns", Token: "tok-1", Payload: map[string]any{"aps": map[string]any{}}},
		})
		if err != nil {
			t.Fatalf("SendPush failed: %v", err)
		}
		if !unsupported {
			t.Fatalf("expected unsupported=true, got false (results=%+v)", results)
		}
	})
}

func TestHealthzEndpoint(t *testing.T) {
	srv := relaytest.New(relaytest.Options{MaxProtocol: 3})
	defer srv.Close()

	resp, err := http.Get(srv.URL() + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}
	var payload struct {
		OK       bool   `json:"ok"`
		Edition  string `json:"edition"`
		Protocol int    `json:"protocol"`
		Agents   int    `json:"agents"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode /healthz failed: %v", err)
	}
	if !payload.OK || payload.Edition != "test" || payload.Protocol != 3 || payload.Agents != 0 {
		t.Fatalf("unexpected /healthz payload: %+v", payload)
	}
}

func TestWebSocketPingKeepAlive(t *testing.T) {
	t.Run("host reconnects after stalled relay misses pings", func(t *testing.T) {
		var attempts atomic.Int32
		releaseStalled := make(chan struct{})
		defer close(releaseStalled)

		spy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer ws.CloseNow()

			if _, _, err := ws.Read(r.Context()); err != nil {
				return
			}
			if err := ws.Write(r.Context(), websocket.MessageText, []byte(`{"t":"registered","proto":3,"window":1048576}`)); err != nil {
				return
			}

			if attempts.Add(1) == 1 {
				// First connection stalls without reading, so Pong is never sent.
				<-releaseStalled
				return
			}

			// Subsequent connection reads continuously so Ping/Pong succeeds.
			for {
				if _, _, err := ws.Read(r.Context()); err != nil {
					return
				}
			}
		}))
		defer spy.Close()

		connected := make(chan relaybridge.ConnectionInfo, 4)
		p := almarelay.NewProvider(almarelay.Options{
			InitialBackoff: 10 * time.Millisecond,
			MaxBackoff:     30 * time.Millisecond,
			PingInterval:   15 * time.Millisecond,
			PingTimeout:    25 * time.Millisecond,
			PingMaxMiss:    2,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		listener, err := p.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   spy.URL,
			RouteToken: testRouteToken,
			HostName:   "keepalive-host",
			Version:    "1.0.0",
			OnConnected: func(info relaybridge.ConnectionInfo) {
				connected <- info
			},
		})
		if err != nil {
			t.Fatalf("ListenRaw failed: %v", err)
		}
		defer listener.Close()

		// Connection #1 establishes.
		select {
		case <-connected:
		case <-ctx.Done():
			t.Fatal("timed out waiting for initial host connection")
		}

		// Stalled connection #1 should miss pings, force-close, and automatically reconnect as #2.
		select {
		case <-connected:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for host reconnect after missed pings")
		}

		// Connection #2 is healthy; it must stay connected across multiple ping intervals.
		select {
		case <-connected:
			t.Fatal("unexpected reconnect on healthy host connection")
		case <-time.After(120 * time.Millisecond):
		}

		if got := attempts.Load(); got != 2 {
			t.Fatalf("agent connect attempts = %d, want 2", got)
		}
	})

	t.Run("client closes promptly when relay stalls and stays alive when healthy", func(t *testing.T) {
		releaseStalled := make(chan struct{})
		defer close(releaseStalled)

		stalledSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer ws.CloseNow()
			_ = ws.Write(r.Context(), websocket.MessageBinary, []byte("initial-frame"))
			// Stall without calling ws.Read so Pong is never returned.
			<-releaseStalled
		}))
		defer stalledSrv.Close()

		p := almarelay.NewProvider(almarelay.Options{
			PingInterval: 15 * time.Millisecond,
			PingTimeout:  25 * time.Millisecond,
			PingMaxMiss:  2,
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		rawConn, err := p.DialRaw(ctx, relaybridge.ClientConfig{
			RelayURL:   stalledSrv.URL,
			RouteToken: testRouteToken,
		})
		if err != nil {
			t.Fatalf("DialRaw failed: %v", err)
		}
		defer rawConn.Close()

		first, err := rawConn.ReadRaw(ctx)
		if err != nil {
			t.Fatalf("initial ReadRaw failed: %v", err)
		}
		if string(first) != "initial-frame" {
			t.Fatalf("initial frame = %q, want %q", string(first), "initial-frame")
		}

		readDone := make(chan error, 1)
		go func() {
			_, rErr := rawConn.ReadRaw(ctx)
			readDone <- rErr
		}()

		select {
		case rErr := <-readDone:
			if rErr == nil {
				t.Fatal("expected ReadRaw error after stalled client pings")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for stalled clientRawConn to close after missed pings")
		}

		// Healthy relay keeps clientRawConn alive across multiple ping intervals.
		healthySrv := relaytest.New(relaytest.Options{MaxProtocol: 3})
		defer healthySrv.Close()

		healthyProvider := almarelay.NewProvider(almarelay.Options{
			PingInterval: 15 * time.Millisecond,
			PingTimeout:  80 * time.Millisecond,
			PingMaxMiss:  2,
		})
		listener, err := healthyProvider.ListenRaw(ctx, relaybridge.HostConfig{
			RelayURL:   healthySrv.URL(),
			RouteToken: testRouteToken,
		})
		if err != nil {
			t.Fatalf("healthy ListenRaw failed: %v", err)
		}
		defer listener.Close()
		if !healthySrv.WaitForAgent(3 * time.Second) {
			t.Fatal("timed out waiting for healthy relay agent")
		}

		cliConn, err := healthyProvider.DialRaw(ctx, relaybridge.ClientConfig{
			RelayURL:   healthySrv.URL(),
			RouteToken: testRouteToken,
		})
		if err != nil {
			t.Fatalf("healthy DialRaw failed: %v", err)
		}
		defer cliConn.Close()

		hostConn, err := listener.AcceptRaw(ctx)
		if err != nil {
			t.Fatalf("healthy AcceptRaw failed: %v", err)
		}
		defer hostConn.Close()

		// Keep client reader running to process Pong frames while echoing across multiple ping intervals.
		cliRecv := make(chan string, 8)
		cliErr := make(chan error, 1)
		go func() {
			for {
				b, rErr := cliConn.ReadRaw(ctx)
				if rErr != nil {
					cliErr <- rErr
					return
				}
				cliRecv <- string(b)
			}
		}()
		go func() {
			for {
				b, rErr := hostConn.ReadRaw(ctx)
				if rErr != nil {
					return
				}
				if wErr := hostConn.WriteRaw(ctx, b); wErr != nil {
					return
				}
			}
		}()

		for i := 0; i < 3; i++ {
			time.Sleep(25 * time.Millisecond)
			msg := fmt.Sprintf("alive-%d", i)
			if err := cliConn.WriteRaw(ctx, []byte(msg)); err != nil {
				t.Fatalf("healthy WriteRaw #%d failed: %v", i, err)
			}
			select {
			case got := <-cliRecv:
				if got != msg {
					t.Fatalf("healthy echo #%d = %q, want %q", i, got, msg)
				}
			case rErr := <-cliErr:
				t.Fatalf("healthy client ReadRaw failed unexpectedly: %v", rErr)
			case <-time.After(time.Second):
				t.Fatalf("timed out waiting for healthy echo #%d", i)
			}
		}
	})
}
