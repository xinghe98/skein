package transport

import (
	"github.com/xinghe98/skein/internal/transport/almarelay"
	"github.com/xinghe98/skein/internal/transport/relaybridge"
)

// Provider-agnostic relay transport types re-exported from relaybridge so
// callers only depend on internal/transport without coupling to any concrete
// relay backend implementation.
type (
	RawFrameConn          = relaybridge.RawFrameConn
	RelayClientConfig     = relaybridge.ClientConfig
	RelayHostConfig       = relaybridge.HostConfig
	RelayConnectionInfo   = relaybridge.ConnectionInfo
	RelayRawListener      = relaybridge.RawListener
	RelayClientDialer     = relaybridge.ClientDialer
	RelayHostBinder       = relaybridge.HostBinder
	RelayProvider         = relaybridge.Provider
	RelayPushNotification = relaybridge.PushNotification
	RelayPushResult       = relaybridge.PushResult
	RelayPushSender       = relaybridge.PushSender
)

// DefaultRelayProvider returns the default decoupled relay transport provider
// adapting https://github.com/yetone/alma-relay (Protocol v1/v2/v3).
func DefaultRelayProvider() RelayProvider {
	return almarelay.NewProvider(almarelay.Options{})
}
