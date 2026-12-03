package protocol

// RelayRole distinguishes the outbound daemon host from an attaching client
// on a blind-forwarding skein-relay route.
type RelayRole string

const (
	RelayRoleHost   RelayRole = "host"
	RelayRoleClient RelayRole = "client"
)

// RelayFrameType identifies control and blind-forwarded E2EE frames on skein-relay.
// The relay server inspects ONLY RouteID and Type; all application RPC/event/PTY
// bytes travel inside AEAD Ciphertext opaque to the relay node.
type RelayFrameType string

const (
	RelayFrameBind       RelayFrameType = "relay.bind"
	RelayFrameReady      RelayFrameType = "relay.ready"
	RelayFrameCiphertext RelayFrameType = "relay.ciphertext"
	RelayFramePing       RelayFrameType = "relay.ping"
	RelayFramePong       RelayFrameType = "relay.pong"
	RelayFramePeerGone   RelayFrameType = "relay.peer_gone"
	RelayFrameError      RelayFrameType = "relay.error"
)

// RelayCipherSuite names the canonical AEAD suite used for E2EE relay streams.
const RelayCipherSuiteX25519ChaCha20Poly1305 = "X25519-ChaCha20Poly1305"

// RelayEnvelope is the outer wire frame exchanged with skein-relay.
type RelayEnvelope struct {
	SchemaVersion      string         `json:"schema_version"`
	Type               RelayFrameType `json:"type"`
	RouteID            string         `json:"route_id"`
	Role               RelayRole      `json:"role,omitempty"`
	CipherSuite        string         `json:"cipher_suite,omitempty"`
	EphemeralPubX25519 string         `json:"ephemeral_pub_x25519,omitempty"` // base64url 32-byte key
	Seq                uint64         `json:"seq,omitempty"`                  // anti-replay AEAD counter
	Nonce              string         `json:"nonce,omitempty"`                // base64url 12-byte AEAD nonce
	Ciphertext         string         `json:"ciphertext,omitempty"`           // base64url AEAD ciphertext
	Error              *RPCError      `json:"error,omitempty"`
}
