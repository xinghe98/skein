package relay_test

import (
	"errors"
	"testing"

	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/pkg/protocol"
)

type memPeer struct {
	inbox []protocol.RelayEnvelope
}

func (p *memPeer) SendRelayFrame(env protocol.RelayEnvelope) error {
	p.inbox = append(p.inbox, env)
	return nil
}

type closablePeer struct {
	inbox       []protocol.RelayEnvelope
	closed      bool
	closeReason string
	onSend      func(protocol.RelayEnvelope)
	onClose     func(string)
}

func (p *closablePeer) SendRelayFrame(env protocol.RelayEnvelope) error {
	p.inbox = append(p.inbox, env)
	if p.onSend != nil {
		p.onSend(env)
	}
	return nil
}

func (p *closablePeer) ClosePeer(reason string) error {
	p.closed = true
	p.closeReason = reason
	if p.onClose != nil {
		p.onClose(reason)
	}
	return nil
}

type ioCloserPeer struct {
	inbox  []protocol.RelayEnvelope
	closed bool
}

func (p *ioCloserPeer) SendRelayFrame(env protocol.RelayEnvelope) error {
	p.inbox = append(p.inbox, env)
	return nil
}

func (p *ioCloserPeer) Close() error {
	p.closed = true
	return nil
}

func TestBlindRelayBindAndCiphertextForwarding(t *testing.T) {
	hub := relay.NewHub(16)
	routeID := "rt_9f82b1c4d5e6a708192a3b4c"

	host := &memPeer{}
	client := &memPeer{}

	// Client binding before host exists must fail cleanly.
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client); err == nil {
		t.Fatal("expected error when client binds non-existent route")
	}

	if err := hub.Bind(routeID, protocol.RelayRoleHost, host); err != nil {
		t.Fatalf("bind host: %v", err)
	}
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client); err != nil {
		t.Fatalf("bind client: %v", err)
	}

	if len(host.inbox) != 1 || host.inbox[0].Type != protocol.RelayFrameReady {
		t.Fatalf("expected host to receive relay.ready, got %+v", host.inbox)
	}
	if len(client.inbox) != 1 || client.inbox[0].Type != protocol.RelayFrameReady {
		t.Fatalf("expected client to receive relay.ready, got %+v", client.inbox)
	}

	// Non-ciphertext frames must be rejected by ForwardCiphertext.
	if err := hub.ForwardCiphertext(protocol.RelayRoleClient, protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFramePing,
		RouteID:       routeID,
	}); err == nil {
		t.Fatal("expected ForwardCiphertext to reject non-ciphertext frame")
	}

	// Valid opaque AEAD ciphertext forwards blindly from client -> host.
	cipherFrame := protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Seq:           1,
		Nonce:         "a1b2c3d4e5f6g7h8",
		Ciphertext:    "Z29tYm9iaWxlLWUyZWUtb3BhcXVlLWNpcGhlcnRleHQ",
	}
	if err := hub.ForwardCiphertext(protocol.RelayRoleClient, cipherFrame); err != nil {
		t.Fatalf("forward ciphertext: %v", err)
	}
	if got := host.inbox[len(host.inbox)-1]; got.Ciphertext != cipherFrame.Ciphertext {
		t.Fatalf("host received %+v, want %+v", got, cipherFrame)
	}

	hub.Unbind(routeID, protocol.RelayRoleHost)
	if hub.ActiveRoutes() != 0 {
		t.Fatalf("expected 0 active routes after host unbind, got %d", hub.ActiveRoutes())
	}
}

func assertInboxTypes(t *testing.T, name string, inbox []protocol.RelayEnvelope, want ...protocol.RelayFrameType) {
	t.Helper()
	if len(inbox) != len(want) {
		t.Fatalf("%s inbox length=%d, want %d; got=%+v", name, len(inbox), len(want), inbox)
	}
	for i, w := range want {
		if inbox[i].Type != w {
			t.Fatalf("%s inbox[%d].Type=%q, want %q; got=%+v", name, i, inbox[i].Type, w, inbox)
		}
	}
}

func assertSupersededRPCError(t *testing.T, err error, routeID string) {
	t.Helper()
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) {
		t.Fatalf("expected *protocol.RPCError, got %T: %v", err, err)
	}
	if rpcErr.Code != protocol.CodeRelayError || rpcErr.ErrorCode != protocol.ErrRelayRouteNotFound {
		t.Fatalf("unexpected RPCError code/error_code: %+v", rpcErr)
	}
	if rpcErr.Args["route_id"] != routeID || rpcErr.Args["superseded"] != true {
		t.Fatalf("expected superseded=true for route %q, got Args=%+v", routeID, rpcErr.Args)
	}
}

func TestHubHostRebindRetiresOldPeersWithoutDuplicateReady(t *testing.T) {
	hub := relay.NewHub(16)
	routeID := "rt_hostrebind0123456789abcd"

	var lockCheckHost1, lockCheckClient1 int
	host1 := &closablePeer{
		onClose: func(string) {
			// Must NOT deadlock: retirePeer runs outside Hub.mu.
			lockCheckHost1 = hub.ActiveRoutes()
		},
	}
	client1 := &closablePeer{
		onClose: func(string) {
			lockCheckClient1 = hub.ActiveRoutes()
		},
	}

	if err := hub.Bind(routeID, protocol.RelayRoleHost, host1); err != nil {
		t.Fatalf("Bind host1: %v", err)
	}
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client1); err != nil {
		t.Fatalf("Bind client1: %v", err)
	}
	assertInboxTypes(t, "host1", host1.inbox, protocol.RelayFrameReady)
	assertInboxTypes(t, "client1", client1.inbox, protocol.RelayFrameReady)

	// Re-bind host with a new peer -> retires both host1 and client1, emits NO duplicate ready.
	host2 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleHost, host2); err != nil {
		t.Fatalf("Bind host2: %v", err)
	}

	assertInboxTypes(t, "host1", host1.inbox, protocol.RelayFrameReady, protocol.RelayFramePeerGone)
	assertInboxTypes(t, "client1", client1.inbox, protocol.RelayFrameReady, protocol.RelayFramePeerGone)
	assertInboxTypes(t, "host2", host2.inbox)
	if !host1.closed || host1.closeReason != "host superseded" {
		t.Fatalf("expected host1 closed with 'host superseded', got closed=%v reason=%q", host1.closed, host1.closeReason)
	}
	if !client1.closed || client1.closeReason != "host superseded" {
		t.Fatalf("expected client1 closed with 'host superseded', got closed=%v reason=%q", client1.closed, client1.closeReason)
	}
	if lockCheckHost1 != 1 || lockCheckClient1 != 1 {
		t.Fatalf("expected ActiveRoutes()==1 inside retire callbacks, got host1=%d client1=%d", lockCheckHost1, lockCheckClient1)
	}

	// Superseded peers must be rejected by ForwardCiphertextFrom.
	env := protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Seq:           1,
		Ciphertext:    "c3VwZXJzZWRlZA",
	}
	assertSupersededRPCError(t, hub.ForwardCiphertextFrom(protocol.RelayRoleHost, host1, env), routeID)
	assertSupersededRPCError(t, hub.ForwardCiphertextFrom(protocol.RelayRoleClient, client1, env), routeID)

	// Verify io.Closer fallback works when PeerCloser is not implemented.
	ioHost := &ioCloserPeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleHost, ioHost); err != nil {
		t.Fatalf("Bind ioHost: %v", err)
	}
	host3 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleHost, host3); err != nil {
		t.Fatalf("Bind host3: %v", err)
	}
	if !ioHost.closed {
		t.Fatal("expected io.Closer fallback to close evicted host without PeerCloser")
	}
	assertInboxTypes(t, "ioHost", ioHost.inbox, protocol.RelayFramePeerGone)

	// Fresh client2 binds to host3 -> single ready on both, forwarding works cleanly.
	client2 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client2); err != nil {
		t.Fatalf("Bind client2: %v", err)
	}
	assertInboxTypes(t, "host3", host3.inbox, protocol.RelayFrameReady)
	assertInboxTypes(t, "client2", client2.inbox, protocol.RelayFrameReady)

	if err := hub.ForwardCiphertextFrom(protocol.RelayRoleClient, client2, env); err != nil {
		t.Fatalf("ForwardCiphertextFrom(client2): %v", err)
	}
	if err := hub.ForwardCiphertextFrom(protocol.RelayRoleHost, host3, env); err != nil {
		t.Fatalf("ForwardCiphertextFrom(host3): %v", err)
	}
	assertInboxTypes(t, "host3", host3.inbox, protocol.RelayFrameReady, protocol.RelayFrameCiphertext)
	assertInboxTypes(t, "client2", client2.inbox, protocol.RelayFrameReady, protocol.RelayFrameCiphertext)
}

func TestHubClientRebindOnPairedRouteRetiresBothAndDeletesRoute(t *testing.T) {
	hub := relay.NewHub(16)
	routeID := "rt_clientrebind0123456789ab"

	host1 := &closablePeer{}
	client1 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleHost, host1); err != nil {
		t.Fatalf("Bind host1: %v", err)
	}
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client1); err != nil {
		t.Fatalf("Bind client1: %v", err)
	}

	client2 := &closablePeer{}
	err := hub.Bind(routeID, protocol.RelayRoleClient, client2)
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayRouteNotFound {
		t.Fatalf("expected ErrRelayRouteNotFound on second client bind, got %v", err)
	}

	assertInboxTypes(t, "host1", host1.inbox, protocol.RelayFrameReady, protocol.RelayFramePeerGone)
	assertInboxTypes(t, "client1", client1.inbox, protocol.RelayFrameReady, protocol.RelayFramePeerGone)
	assertInboxTypes(t, "client2", client2.inbox)
	if !host1.closed || !client1.closed {
		t.Fatalf("expected both host1 and client1 closed, got host=%v client=%v", host1.closed, client1.closed)
	}
	if hub.ActiveRoutes() != 0 {
		t.Fatalf("expected route deleted after client re-bind, got ActiveRoutes=%d", hub.ActiveRoutes())
	}

	env := protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Ciphertext:    "YWZ0ZXItZGVsZXRl",
	}
	assertSupersededRPCError(t, hub.ForwardCiphertextFrom(protocol.RelayRoleHost, host1, env), routeID)
	assertSupersededRPCError(t, hub.ForwardCiphertextFrom(protocol.RelayRoleClient, client1, env), routeID)
}

func TestHubClientUnbindDeletesPairedRouteAndIdempotentSamePeer(t *testing.T) {
	hub := relay.NewHub(16)
	routeID := "rt_clientunbind0123456789ab"

	host1 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleHost, host1); err != nil {
		t.Fatalf("Bind host1: %v", err)
	}
	// Idempotent host re-bind with same peer pointer must succeed without retiring.
	if err := hub.Bind(routeID, protocol.RelayRoleHost, host1); err != nil {
		t.Fatalf("idempotent Bind host1: %v", err)
	}
	if host1.closed || len(host1.inbox) != 0 {
		t.Fatalf("idempotent host bind altered peer state: closed=%v inbox=%+v", host1.closed, host1.inbox)
	}

	// Active unpaired host sending ciphertext gets ErrRelayRouteNotFound WITHOUT superseded=true.
	fwdErr := hub.ForwardCiphertextFrom(protocol.RelayRoleHost, host1, protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameCiphertext,
		RouteID:       routeID,
		Ciphertext:    "dW5wYWlyZWQ",
	})
	var rpcErr *protocol.RPCError
	if !errors.As(fwdErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayRouteNotFound {
		t.Fatalf("expected ErrRelayRouteNotFound for unpaired host, got %v", fwdErr)
	}
	if _, hasSuperseded := rpcErr.Args["superseded"]; hasSuperseded {
		t.Fatalf("active unpaired host must not be marked superseded: %+v", rpcErr.Args)
	}

	client1 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client1); err != nil {
		t.Fatalf("Bind client1: %v", err)
	}
	// Idempotent client re-bind with same peer pointer returns nil and emits NO duplicate ready.
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client1); err != nil {
		t.Fatalf("idempotent Bind client1: %v", err)
	}
	assertInboxTypes(t, "host1", host1.inbox, protocol.RelayFrameReady)
	assertInboxTypes(t, "client1", client1.inbox, protocol.RelayFrameReady)

	// Client unbind on a paired route must notify host with peer_gone AND delete route.
	hub.Unbind(routeID, protocol.RelayRoleClient)
	assertInboxTypes(t, "host1", host1.inbox, protocol.RelayFrameReady, protocol.RelayFramePeerGone)
	if hub.ActiveRoutes() != 0 {
		t.Fatalf("expected route deleted after paired client unbind, got %d", hub.ActiveRoutes())
	}

	// A fresh client cannot bind to the dying single-shot host.
	client2 := &closablePeer{}
	if err := hub.Bind(routeID, protocol.RelayRoleClient, client2); !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayRouteNotFound {
		t.Fatalf("expected ErrRelayRouteNotFound for fresh client after paired unbind, got %v", err)
	}
}
