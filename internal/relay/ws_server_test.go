package relay_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWSHandlerBindPingForwardAndDisconnect(t *testing.T) {
	hub := relay.NewHub(16)
	srv := httptest.NewServer(relay.NewWSHandler(hub))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	routeID := "rt_0123456789abcdef01234567"

	// 1. Reject connection whose first frame is not relay.bind.
	badConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial bad client: %v", err)
	}
	nonBind, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFramePing,
		RouteID:       routeID,
	})
	_ = badConn.Write(ctx, websocket.MessageText, nonBind)
	_, errBytes, err := badConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected error frame before close, got: %v", err)
	}
	var errEnv protocol.RelayEnvelope
	if err := json.Unmarshal(errBytes, &errEnv); err != nil || errEnv.Type != protocol.RelayFrameError {
		t.Fatalf("expected RelayFrameError, got %+v (err=%v)", errEnv, err)
	}
	_ = badConn.CloseNow()

	// 2. Bind host & client, exchange ping/pong and blind ciphertext, then verify peer_gone.
	hostConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial host: %v", err)
	}
	defer func() { _ = hostConn.CloseNow() }()

	hostBind, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameBind,
		RouteID:       routeID,
		Role:          protocol.RelayRoleHost,
	})
	if err := hostConn.Write(ctx, websocket.MessageText, hostBind); err != nil {
		t.Fatalf("write host bind: %v", err)
	}

	// Host ping before client joins -> pong.
	pingFrame, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFramePing,
		RouteID:       routeID,
		Seq:           7,
	})
	if err := hostConn.Write(ctx, websocket.MessageText, pingFrame); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	_, pongBytes, err := hostConn.Read(ctx)
	if err != nil {
		t.Fatalf("read pong: %v", err)
	}
	var pongEnv protocol.RelayEnvelope
	_ = json.Unmarshal(pongBytes, &pongEnv)
	if pongEnv.Type != protocol.RelayFramePong || pongEnv.Seq != 7 {
		t.Fatalf("unexpected pong: %+v", pongEnv)
	}

	// Client binds -> both receive relay.ready.
	clientConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial client: %v", err)
	}
	clientBind, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameBind,
		RouteID:       routeID,
		Role:          protocol.RelayRoleClient,
	})
	if err := clientConn.Write(ctx, websocket.MessageText, clientBind); err != nil {
		t.Fatalf("write client bind: %v", err)
	}

	_, hostReadyBytes, err := hostConn.Read(ctx)
	if err != nil {
		t.Fatalf("read host ready: %v", err)
	}
	_, clientReadyBytes, err := clientConn.Read(ctx)
	if err != nil {
		t.Fatalf("read client ready: %v", err)
	}
	var hostReady, clientReady protocol.RelayEnvelope
	_ = json.Unmarshal(hostReadyBytes, &hostReady)
	_ = json.Unmarshal(clientReadyBytes, &clientReady)
	if hostReady.Type != protocol.RelayFrameReady || clientReady.Type != protocol.RelayFrameReady {
		t.Fatalf("expected relay.ready on both sides, got host=%+v client=%+v", hostReady, clientReady)
	}

	// Forward opaque ciphertext client -> host.
	ctFrame, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Seq:           1,
		Nonce:         "bm9uY2UxMjM0NTY3",
		Ciphertext:    "Y2lwaGVydGV4dC1ieXRlcw",
	})
	if err := clientConn.Write(ctx, websocket.MessageText, ctFrame); err != nil {
		t.Fatalf("write client ciphertext: %v", err)
	}
	_, fwdBytes, err := hostConn.Read(ctx)
	if err != nil {
		t.Fatalf("read forwarded ciphertext: %v", err)
	}
	var fwdEnv protocol.RelayEnvelope
	_ = json.Unmarshal(fwdBytes, &fwdEnv)
	if fwdEnv.Type != protocol.RelayFrameCiphertext || fwdEnv.Ciphertext != "Y2lwaGVydGV4dC1ieXRlcw" || fwdEnv.Role != protocol.RelayRoleClient {
		t.Fatalf("unexpected forwarded frame: %+v", fwdEnv)
	}

	// Disconnect client -> host receives relay.peer_gone.
	_ = clientConn.Close(websocket.StatusNormalClosure, "bye")
	_, goneBytes, err := hostConn.Read(ctx)
	if err != nil {
		t.Fatalf("read peer_gone: %v", err)
	}
	var goneEnv protocol.RelayEnvelope
	_ = json.Unmarshal(goneBytes, &goneEnv)
	if goneEnv.Type != protocol.RelayFramePeerGone {
		t.Fatalf("expected relay.peer_gone, got %+v", goneEnv)
	}
}
