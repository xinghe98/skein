package relay_test

import (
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
