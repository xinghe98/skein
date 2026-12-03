package relay_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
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

func dialAndBindWS(t *testing.T, ctx context.Context, wsURL, routeID string, role protocol.RelayRole) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", role, err)
	}
	bindBytes, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameBind,
		RouteID:       routeID,
		Role:          role,
	})
	if err := conn.Write(ctx, websocket.MessageText, bindBytes); err != nil {
		_ = conn.CloseNow()
		t.Fatalf("write %s bind: %v", role, err)
	}
	return conn
}

func readRelayEnv(t *testing.T, ctx context.Context, conn *websocket.Conn, label string) protocol.RelayEnvelope {
	t.Helper()
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read %s envelope: %v", label, err)
	}
	var env protocol.RelayEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal %s envelope: %v", label, err)
	}
	return env
}

func expectPeerGoneAndGoingAway(ctx context.Context, conn *websocket.Conn) error {
	_, raw, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	var env protocol.RelayEnvelope
	if uErr := json.Unmarshal(raw, &env); uErr != nil {
		return uErr
	}
	if env.Type != protocol.RelayFramePeerGone {
		return errors.New("expected relay.peer_gone, got " + string(env.Type))
	}
	_, _, closeErr := conn.Read(ctx)
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusGoingAway {
		return errors.New("expected websocket StatusGoingAway close, got " + closeErr.Error())
	}
	return nil
}

func TestWSHandlerHostRebindRetiresOldPeersNoDuplicateReady(t *testing.T) {
	hub := relay.NewHub(16)
	srv := httptest.NewServer(relay.NewWSHandler(hub))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	routeID := "rt_wshostrebind0123456789ab"
	host1 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleHost)
	defer func() { _ = host1.CloseNow() }()
	client1 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleClient)
	defer func() { _ = client1.CloseNow() }()

	if r := readRelayEnv(t, ctx, host1, "host1 ready"); r.Type != protocol.RelayFrameReady {
		t.Fatalf("expected host1 ready, got %+v", r)
	}
	if r := readRelayEnv(t, ctx, client1, "client1 ready"); r.Type != protocol.RelayFrameReady {
		t.Fatalf("expected client1 ready, got %+v", r)
	}

	// Drain host1 & client1 concurrently while host2 binds so ClosePeer handshakes complete immediately.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, conn := range []*websocket.Conn{host1, client1} {
		c := conn
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- expectPeerGoneAndGoingAway(ctx, c)
		}()
	}

	host2 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleHost)
	defer func() { _ = host2.CloseNow() }()

	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("evicted peer check failed: %v", err)
		}
	}

	// host2 must NOT receive a duplicate relay.ready; ping must yield pong immediately.
	ping, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFramePing,
		RouteID:       routeID,
		Seq:           99,
	})
	if err := host2.Write(ctx, websocket.MessageText, ping); err != nil {
		t.Fatalf("write host2 ping: %v", err)
	}
	if pong := readRelayEnv(t, ctx, host2, "host2 pong"); pong.Type != protocol.RelayFramePong || pong.Seq != 99 {
		t.Fatalf("expected pong seq=99 (no duplicate ready), got %+v", pong)
	}

	// Fresh client2 binds -> both receive relay.ready and exchange ciphertext.
	client2 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleClient)
	defer func() { _ = client2.CloseNow() }()
	if r := readRelayEnv(t, ctx, host2, "host2 ready"); r.Type != protocol.RelayFrameReady {
		t.Fatalf("expected host2 ready, got %+v", r)
	}
	if r := readRelayEnv(t, ctx, client2, "client2 ready"); r.Type != protocol.RelayFrameReady {
		t.Fatalf("expected client2 ready, got %+v", r)
	}

	ct, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Seq:           1,
		Ciphertext:    "bmV3LXBhaXItY2lwaGVydGV4dA",
	})
	if err := client2.Write(ctx, websocket.MessageText, ct); err != nil {
		t.Fatalf("write client2 ciphertext: %v", err)
	}
	if fwd := readRelayEnv(t, ctx, host2, "host2 ciphertext"); fwd.Type != protocol.RelayFrameCiphertext || fwd.Ciphertext != "bmV3LXBhaXItY2lwaGVydGV4dA" {
		t.Fatalf("unexpected forwarded frame on host2: %+v", fwd)
	}
}

func TestWSHandlerClientRebindRejectsSecondClientAndRetiresSession(t *testing.T) {
	hub := relay.NewHub(16)
	srv := httptest.NewServer(relay.NewWSHandler(hub))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	routeID := "rt_wsclientrebind0123456789"
	host1 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleHost)
	defer func() { _ = host1.CloseNow() }()
	client1 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleClient)
	defer func() { _ = client1.CloseNow() }()

	_ = readRelayEnv(t, ctx, host1, "host1 ready")
	_ = readRelayEnv(t, ctx, client1, "client1 ready")

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, conn := range []*websocket.Conn{host1, client1} {
		c := conn
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- expectPeerGoneAndGoingAway(ctx, c)
		}()
	}

	client2 := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleClient)
	defer func() { _ = client2.CloseNow() }()

	errEnv := readRelayEnv(t, ctx, client2, "client2 error")
	if errEnv.Type != protocol.RelayFrameError || errEnv.Error == nil || errEnv.Error.ErrorCode != protocol.ErrRelayRouteNotFound {
		t.Fatalf("expected ErrRelayRouteNotFound for second client bind, got %+v", errEnv)
	}
	_, _, c2CloseErr := client2.Read(ctx)
	if status := websocket.CloseStatus(c2CloseErr); status != websocket.StatusPolicyViolation {
		t.Fatalf("expected client2 closed with StatusPolicyViolation, got %v", c2CloseErr)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("evicted peer check failed: %v", err)
		}
	}
	if hub.ActiveRoutes() != 0 {
		t.Fatalf("expected 0 active routes after client re-bind, got %d", hub.ActiveRoutes())
	}
}

type blockingPeerGoneSink struct {
	enteredOnce sync.Once
	entered     chan struct{}
	release     chan struct{}
}

func (p *blockingPeerGoneSink) SendRelayFrame(env protocol.RelayEnvelope) error {
	if env.Type == protocol.RelayFramePeerGone {
		p.enteredOnce.Do(func() { close(p.entered) })
		<-p.release
	}
	return nil
}

func TestWSHandlerRejectsSupersededSenderInReadLoop(t *testing.T) {
	hub := relay.NewHub(16)
	srv := httptest.NewServer(relay.NewWSHandler(hub))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	routeID := "rt_wssuperseded0123456789a"
	host1 := &blockingPeerGoneSink{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	if err := hub.Bind(routeID, protocol.RelayRoleHost, host1); err != nil {
		t.Fatalf("Bind host1: %v", err)
	}

	wsClient := dialAndBindWS(t, ctx, wsURL, routeID, protocol.RelayRoleClient)
	defer func() { _ = wsClient.CloseNow() }()
	if r := readRelayEnv(t, ctx, wsClient, "wsClient ready"); r.Type != protocol.RelayFrameReady {
		t.Fatalf("expected relay.ready, got %+v", r)
	}

	// Replace host1 -> hub clears slot.client and pauses in retirePeer(host1) before retiring wsClient.
	host2 := &memPeer{}
	rebindDone := make(chan error, 1)
	go func() {
		rebindDone <- hub.Bind(routeID, protocol.RelayRoleHost, host2)
	}()

	select {
	case <-host1.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for host1 retirePeer")
	}

	// Superseded wsClient sends ciphertext -> WS read loop calls ForwardCiphertextFrom,
	// sends superseded error frame, closes conn, and exits cleanly.
	ct, _ := json.Marshal(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Seq:           1,
		Ciphertext:    "c3RhbGUtc2VuZGVy",
	})
	if err := wsClient.Write(ctx, websocket.MessageText, ct); err != nil {
		t.Fatalf("write superseded ciphertext: %v", err)
	}

	errEnv := readRelayEnv(t, ctx, wsClient, "wsClient superseded error")
	if errEnv.Type != protocol.RelayFrameError || errEnv.Error == nil {
		t.Fatalf("expected RelayFrameError, got %+v", errEnv)
	}
	if errEnv.Error.ErrorCode != protocol.ErrRelayRouteNotFound || errEnv.Error.Args["superseded"] != true {
		t.Fatalf("expected ErrRelayRouteNotFound with superseded=true, got %+v", errEnv.Error)
	}

	_, _, closeErr := wsClient.Read(ctx)
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusGoingAway {
		t.Fatalf("expected StatusGoingAway close after superseded error, got %v", closeErr)
	}

	close(host1.release)
	if err := <-rebindDone; err != nil {
		t.Fatalf("host2 Bind failed: %v", err)
	}
}
