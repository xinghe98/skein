// Package relay implements the zero-telemetry, blind-forwarding route table
// for skein-relay.
//
// Security Invariants:
//   - Zero telemetry, zero persistent logs of client/host metadata, zero accounts.
//   - Blind forwarding: payload frames MUST be RelayFrameCiphertext carrying
//     opaque AEAD ciphertext; the relay holds zero private keys and never decrypts.
package relay

import (
	"errors"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

// PeerSink delivers blind-forwarded RelayEnvelope frames to a connected peer.
type PeerSink interface {
	SendRelayFrame(env protocol.RelayEnvelope) error
}

type routeSlot struct {
	host   PeerSink
	client PeerSink
}

// Hub manages ephemeral in-memory route bindings between outbound skeind hosts
// and outbound desktop/mobile clients.
type Hub struct {
	mu        sync.RWMutex
	maxRoutes int
	routes    map[string]*routeSlot
}

// NewHub constructs an in-memory blind-forwarding Hub capped at maxRoutes.
func NewHub(maxRoutes int) *Hub {
	if maxRoutes <= 0 {
		maxRoutes = 1024
	}
	return &Hub{
		maxRoutes: maxRoutes,
		routes:    make(map[string]*routeSlot),
	}
}

// ActiveRoutes returns the current number of active route slots in memory.
func (h *Hub) ActiveRoutes() int {
	h.mu.RLock()
	n := len(h.routes)
	h.mu.RUnlock()
	return n
}

// Bind attaches peer to routeID under role (host or client). When both sides
// are present, both receive a RelayFrameReady notification to start E2EE key agreement.
func (h *Hub) Bind(routeID string, role protocol.RelayRole, peer PeerSink) error {
	if len(routeID) < 16 || peer == nil {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid relay route_id or nil peer",
			nil,
		)
	}

	h.mu.Lock()
	slot, exists := h.routes[routeID]
	if !exists {
		if role != protocol.RelayRoleHost {
			h.mu.Unlock()
			return protocol.NewRPCError(
				protocol.CodeRelayError,
				protocol.ErrRelayRouteNotFound,
				"relay route does not have an active host",
				map[string]any{"route_id": routeID},
			)
		}
		if len(h.routes) >= h.maxRoutes {
			h.mu.Unlock()
			return errors.New("relay: max active routes reached")
		}
		slot = &routeSlot{}
		h.routes[routeID] = slot
	}

	switch role {
	case protocol.RelayRoleHost:
		slot.host = peer
	case protocol.RelayRoleClient:
		slot.client = peer
	default:
		h.mu.Unlock()
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "unknown relay role", nil)
	}

	readyHost, readyClient := slot.host, slot.client
	h.mu.Unlock()

	if readyHost != nil && readyClient != nil {
		ready := protocol.RelayEnvelope{
			SchemaVersion: protocol.SchemaVersion,
			Type:          protocol.RelayFrameReady,
			RouteID:       routeID,
		}
		_ = readyHost.SendRelayFrame(ready)
		_ = readyClient.SendRelayFrame(ready)
	}
	return nil
}

// ForwardCiphertext blindly forwards an AEAD ciphertext frame from senderRole to its peer.
func (h *Hub) ForwardCiphertext(senderRole protocol.RelayRole, env protocol.RelayEnvelope) error {
	if env.Type != protocol.RelayFrameCiphertext || env.Ciphertext == "" {
		return protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidRequest,
			"relay only forwards non-empty relay.ciphertext frames",
			nil,
		)
	}

	h.mu.RLock()
	slot := h.routes[env.RouteID]
	var dst PeerSink
	if slot != nil {
		if senderRole == protocol.RelayRoleHost {
			dst = slot.client
		} else {
			dst = slot.host
		}
	}
	h.mu.RUnlock()

	if dst == nil {
		return protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayRouteNotFound,
			"relay peer is not connected",
			map[string]any{"route_id": env.RouteID},
		)
	}
	return dst.SendRelayFrame(env)
}

// Unbind removes a disconnected role from routeID and notifies the remaining peer.
func (h *Hub) Unbind(routeID string, role protocol.RelayRole) {
	h.unbindPeer(routeID, role, nil)
}

func (h *Hub) unbindPeer(routeID string, role protocol.RelayRole, expected PeerSink) {
	h.mu.Lock()
	slot, ok := h.routes[routeID]
	if !ok {
		h.mu.Unlock()
		return
	}
	var survivor PeerSink
	if role == protocol.RelayRoleHost {
		if expected != nil && slot.host != expected {
			h.mu.Unlock()
			return
		}
		slot.host = nil
		survivor = slot.client
		delete(h.routes, routeID)
	} else {
		if expected != nil && slot.client != expected {
			h.mu.Unlock()
			return
		}
		slot.client = nil
		survivor = slot.host
	}
	h.mu.Unlock()

	if survivor != nil {
		_ = survivor.SendRelayFrame(protocol.RelayEnvelope{
			SchemaVersion: protocol.SchemaVersion,
			Type:          protocol.RelayFramePeerGone,
			RouteID:       routeID,
		})
	}
}
