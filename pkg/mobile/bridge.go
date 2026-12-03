// Package mobile exposes a gomobile-compatible facade over skein's shared Go
// protocol, multi-host client pool, E2EE Relay fallback, and after_seq state
// projection for native Android (Kotlin / AAR) and iOS (Swift / XCFramework) apps.
//
// Export Rules (enforced for `gomobile bind` compatibility):
//   - Exported signatures use ONLY string, int/int64, float64, bool, []byte, error,
//     pointer structs, and callback interfaces with those primitive types.
//   - Zero dependency on github.com/egoist/mygo or any desktop UI package.
package mobile

import (
	"encoding/json"
	"errors"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

// EventListener receives canonical event envelopes and connection state changes
// pushed from Go to Kotlin (Dispatchers.Main) / Swift (@MainActor).
type EventListener interface {
	OnEventJSON(hostID string, seq int64, eventJSON string)
	OnConnectionState(hostID string, mode string, connected bool, errCode string)
}

// Bridge is the stateful multi-host client controller instantiated by Android & iOS apps.
type Bridge struct {
	mu               sync.RWMutex
	locale           string
	listener         EventListener
	hosts            map[string]protocol.HostInfo
	pairingCodes     map[string]string
	pairingExpiresMs map[string]int64
}

// NewBridge creates a new mobile client Bridge with the given EventListener.
func NewBridge(listener EventListener) *Bridge {
	return &Bridge{
		locale:           "en-US",
		listener:         listener,
		hosts:            make(map[string]protocol.HostInfo),
		pairingCodes:     make(map[string]string),
		pairingExpiresMs: make(map[string]int64),
	}
}

// SchemaVersion returns the wire protocol version compiled into this mobile SDK.
func (b *Bridge) SchemaVersion() string {
	return protocol.SchemaVersion
}

// SetLocale updates the active BCP-47 locale tag ("zh-CN" or "en-US").
func (b *Bridge) SetLocale(localeTag string) {
	b.mu.Lock()
	b.locale = localeTag
	b.mu.Unlock()
}

// Locale returns the currently configured BCP-47 locale tag.
func (b *Bridge) Locale() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.locale
}

// RegisterPairingJSON parses a scanned QR PairingBundle JSON payload (supporting
// both direct Tailscale/LAN WSS and E2EE Relay fallback) and registers the host
// in the client bridge, returning the normalized HostInfo JSON.
func (b *Bridge) RegisterPairingJSON(pairingBundleJSON string) (string, error) {
	var bundle protocol.PairingBundle
	if err := json.Unmarshal([]byte(pairingBundleJSON), &bundle); err != nil {
		return "", err
	}
	if bundle.SchemaVersion != protocol.SchemaVersion {
		return "", errors.New("mobile: unsupported pairing schema_version")
	}
	if bundle.HostName == "" || (bundle.WSSURL == "" && bundle.Relay == nil) {
		return "", errors.New("mobile: pairing bundle requires wss_url or relay endpoint")
	}

	mode := protocol.TransportWSS
	addr := bundle.WSSURL
	if addr == "" && bundle.Relay != nil {
		mode = protocol.TransportRelay
		addr = bundle.Relay.RelayURL
	}

	host := protocol.HostInfo{
		ID:                    "host-" + bundle.HostName,
		Name:                  bundle.HostName,
		Mode:                  mode,
		Address:               addr,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
		ZeroTelemetry:         true,
	}
	if bundle.Relay != nil {
		host.RelayURL = bundle.Relay.RelayURL
		host.RelayRouteID = bundle.Relay.RouteID
		host.HostPublicKeyX25519 = bundle.Relay.HostPublicKeyX25519
	}

	b.mu.Lock()
	b.hosts[host.ID] = host
	b.pairingCodes[host.ID] = bundle.OneTimeCode
	if !bundle.ExpiresAt.IsZero() {
		b.pairingExpiresMs[host.ID] = bundle.ExpiresAt.UnixMilli()
	} else {
		delete(b.pairingExpiresMs, host.ID)
	}
	listener := b.listener
	b.mu.Unlock()

	if listener != nil {
		listener.OnConnectionState(host.ID, string(host.Mode), false, "")
	}

	out, err := json.Marshal(host)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// PendingOneTimeCode returns the one-time pairing code retained from RegisterPairingJSON
// for the given hostID so mobile clients can complete the subsequent auth.pair exchange.
func (b *Bridge) PendingOneTimeCode(hostID string) string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.pairingCodes[hostID]
}

// PendingPairingExpiresAtUnixMs returns the UTC expiration timestamp in Unix milliseconds
// for the pending pairing code of hostID, or 0 if unset.
func (b *Bridge) PendingPairingExpiresAtUnixMs(hostID string) int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.pairingExpiresMs[hostID]
}

// ListHostsJSON returns a JSON array of all registered HostInfo entries.
func (b *Bridge) ListHostsJSON() (string, error) {
	b.mu.RLock()
	list := make([]protocol.HostInfo, 0, len(b.hosts))
	for _, h := range b.hosts {
		list = append(list, h)
	}
	b.mu.RUnlock()

	out, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// Close shuts down active host connections held by Bridge.
func (b *Bridge) Close() error {
	b.mu.Lock()
	clear(b.hosts)
	clear(b.pairingCodes)
	clear(b.pairingExpiresMs)
	b.mu.Unlock()
	return nil
}
