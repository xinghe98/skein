package protocol

import "time"

// DaemonEndpointFile is persisted to ~/.skein/daemon.json with 0600 permissions
// for zero-configuration local loopback discovery.
type DaemonEndpointFile struct {
	PID           int       `json:"pid"`
	ListenAddr    string    `json:"listen_addr"`
	WSURL         string    `json:"ws_url"`
	Token         string    `json:"token"` // 256-bit hex/base64url secret
	DaemonVersion string    `json:"daemon_version"`
	SchemaVersion string    `json:"schema_version"`
	StartedAt     time.Time `json:"started_at"`
}

// RelayEndpoint describes an optional zero-telemetry E2EE blind-relay path
// bundled inside PairingBundle so mobile/desktop clients can traverse dual-NAT
// cellular networks when direct WSS is unreachable.
type RelayEndpoint struct {
	RelayURL            string `json:"relay_url"`
	RouteID             string `json:"route_id"`
	HostPublicKeyX25519 string `json:"host_public_key_x25519"`
}

// PairingBundle is encoded into a short pairing string / QR code for self-hosted
// LAN/Tailscale/WireGuard wss:// endpoints and/or E2EE blind-forwarding Relay endpoints.
type PairingBundle struct {
	SchemaVersion         string         `json:"schema_version"`
	HostName              string         `json:"host_name"`
	WSSURL                string         `json:"wss_url,omitempty"`
	WSSCandidates         []string       `json:"wss_candidates,omitempty"` // Optional detected LAN/VPN wss:// choices for host QR switcher
	CertFingerprintSHA256 string         `json:"cert_fingerprint_sha256,omitempty"` // "sha256:<64-hex>"
	Relay                 *RelayEndpoint `json:"relay,omitempty"`
	OneTimeCode           string         `json:"one_time_code"`
	ExpiresAt             time.Time      `json:"expires_at"`
}

// PairExchangeRequest exchanges a one-time pairing code for a persistent bearer token.
type PairExchangeRequest struct {
	ClientName            string `json:"client_name"`
	ClientPlatform        string `json:"client_platform"`
	OneTimeCode           string `json:"one_time_code"`
	CertFingerprintSHA256 string `json:"cert_fingerprint_sha256"`
}

// PairExchangeResponse returns the issued token and host metadata on successful pairing.
type PairExchangeResponse struct {
	HostID        string    `json:"host_id"`
	HostName      string    `json:"host_name"`
	AccessToken   string    `json:"access_token"`
	DaemonVersion string    `json:"daemon_version"`
	IssuedAt      time.Time `json:"issued_at"`
}

// AuthHandshakeRequest authenticates a WS/WSS connection immediately after upgrade.
type AuthHandshakeRequest struct {
	Token          string `json:"token"`
	ClientName     string `json:"client_name"`
	ClientVersion  string `json:"client_version"`
	SchemaVersion  string `json:"schema_version"`
	AfterSeq       uint64 `json:"after_seq,omitempty"`
}

// AuthHandshakeResponse confirms authentication and returns initial server capabilities.
type AuthHandshakeResponse struct {
	HostID        string        `json:"host_id"`
	HostName      string        `json:"host_name"`
	DaemonVersion string        `json:"daemon_version"`
	SchemaVersion string        `json:"schema_version"`
	CurrentSeq    uint64        `json:"current_seq"`
	Harnesses     []HarnessInfo `json:"harnesses,omitempty"`
	WSSCandidates []string      `json:"wss_candidates,omitempty"`
	ZeroTelemetry bool          `json:"zero_telemetry"`
}
