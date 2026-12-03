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
	"io"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

// PeerSink delivers blind-forwarded RelayEnvelope frames to a connected peer.
type PeerSink interface {
	SendRelayFrame(env protocol.RelayEnvelope) error
}

// PeerCloser is an optional interface implemented by PeerSink instances that
// support closing their underlying connection when evicted or superseded.
type PeerCloser interface {
	ClosePeer(reason string) error
}

type routeSlot struct {
	host   PeerSink
	client PeerSink
	paired bool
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

// retirePeer notifies peer with RelayFramePeerGone and closes it.
// Callers MUST invoke retirePeer outside Hub.mu.
func retirePeer(peer PeerSink, routeID, reason string) {
	if peer == nil {
		return
	}
	_ = peer.SendRelayFrame(protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFramePeerGone,
		RouteID:       routeID,
	})
	if closer, ok := peer.(PeerCloser); ok {
		_ = closer.ClosePeer(reason)
		return
	}
	if closer, ok := peer.(io.Closer); ok {
		_ = closer.Close()
	}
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
	if role != protocol.RelayRoleHost && role != protocol.RelayRoleClient {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"unknown relay role",
			nil,
		)
	}

	h.mu.Lock()
	slot, exists := h.routes[routeID]

	if role == protocol.RelayRoleHost {
		if !exists {
			if len(h.routes) >= h.maxRoutes {
				h.mu.Unlock()
				return errors.New("relay: max active routes reached")
			}
			h.routes[routeID] = &routeSlot{host: peer}
			h.mu.Unlock()
			return nil
		}
		if slot.host == peer {
			h.mu.Unlock()
			return nil
		}
		oldHost := slot.host
		oldClient := slot.client
		slot.host = peer
		slot.client = nil
		slot.paired = false
		h.mu.Unlock()

		retirePeer(oldHost, routeID, "host superseded")
		retirePeer(oldClient, routeID, "host superseded")
		return nil
	}

	if !exists || slot.host == nil {
		h.mu.Unlock()
		return protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayRouteNotFound,
			"relay route does not have an active host",
			map[string]any{"route_id": routeID},
		)
	}
	if slot.client == peer {
		h.mu.Unlock()
		return nil
	}
	if slot.client != nil || slot.paired {
		oldClient := slot.client
		oldHost := slot.host
		slot.client = nil
		slot.host = nil
		slot.paired = false
		delete(h.routes, routeID)
		h.mu.Unlock()

		retirePeer(oldClient, routeID, "client superseded")
		retirePeer(oldHost, routeID, "client superseded")
		return protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayRouteNotFound,
			"relay session superseded; awaiting fresh host bind",
			map[string]any{"route_id": routeID},
		)
	}

	slot.client = peer
	slot.paired = true
	readyHost, readyClient := slot.host, slot.client
	h.mu.Unlock()

	ready := protocol.RelayEnvelope{
		SchemaVersion: protocol.SchemaVersion,
		Type:          protocol.RelayFrameReady,
		RouteID:       routeID,
	}
	_ = readyHost.SendRelayFrame(ready)
	_ = readyClient.SendRelayFrame(ready)
	return nil
}

// ForwardCiphertext blindly forwards an AEAD ciphertext frame from senderRole to its peer.
func (h *Hub) ForwardCiphertext(senderRole protocol.RelayRole, env protocol.RelayEnvelope) error {
	return h.ForwardCiphertextFrom(senderRole, nil, env)
}

// ForwardCiphertextFrom blindly forwards an AEAD ciphertext frame from senderRole
// to its peer after verifying (when sender != nil) that sender is still the active
// binding for senderRole on env.RouteID.
func (h *Hub) ForwardCiphertextFrom(senderRole protocol.RelayRole, sender PeerSink, env protocol.RelayEnvelope) error {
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
	superseded := false
	if slot != nil {
		if sender != nil {
			switch senderRole {
			case protocol.RelayRoleHost:
				if slot.host != sender {
					superseded = true
				}
			case protocol.RelayRoleClient:
				if slot.client != sender {
					superseded = true
				}
			default:
				superseded = true
			}
		}
		if !superseded {
			if senderRole == protocol.RelayRoleHost {
				dst = slot.client
			} else if senderRole == protocol.RelayRoleClient {
				dst = slot.host
			}
		}
	} else if sender != nil {
		superseded = true
	}
	h.mu.RUnlock()

	if superseded {
		return protocol.NewRPCError(
			protocol.CodeRelayError,
			protocol.ErrRelayRouteNotFound,
			"relay peer binding superseded",
			map[string]any{
				"route_id":   env.RouteID,
				"superseded": true,
			},
		)
	}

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
		slot.client = nil
		slot.paired = false
		delete(h.routes, routeID)
	} else {
		if expected != nil && slot.client != expected {
			h.mu.Unlock()
			return
		}
		slot.client = nil
		survivor = slot.host
		if slot.paired {
			slot.host = nil
			slot.paired = false
			delete(h.routes, routeID)
		}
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
