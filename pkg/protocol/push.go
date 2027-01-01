package protocol

import "time"

// PushPlatform identifies the target remote push delivery platform.
type PushPlatform string

const (
	PushPlatformAPNs PushPlatform = "apns"
	PushPlatformFCM  PushPlatform = "fcm"
)

// Valid reports whether p is a supported PushPlatform.
func (p PushPlatform) Valid() bool {
	switch p {
	case PushPlatformAPNs, PushPlatformFCM:
		return true
	default:
		return false
	}
}

// PushEnvironment selects production vs sandbox APNs gateway routing.
type PushEnvironment string

const (
	PushEnvProduction PushEnvironment = "production"
	PushEnvSandbox    PushEnvironment = "sandbox"
)

// Valid reports whether e is a supported PushEnvironment.
func (e PushEnvironment) Valid() bool {
	switch e {
	case PushEnvProduction, PushEnvSandbox:
		return true
	default:
		return false
	}
}

// PushEventKind categorizes remote push alerts dispatched by skeind over the
// outbound relay tunnel.
type PushEventKind string

const (
	PushEventApproval  PushEventKind = "approval"
	PushEventInput     PushEventKind = "input"
	PushEventDone      PushEventKind = "done"
	PushEventError     PushEventKind = "error"
	PushEventPeerAlert PushEventKind = "peer_alert"
)

// Valid reports whether k is a supported PushEventKind.
func (k PushEventKind) Valid() bool {
	switch k {
	case PushEventApproval, PushEventInput, PushEventDone, PushEventError, PushEventPeerAlert:
		return true
	default:
		return false
	}
}

// PushPreferences controls per-device remote push and Live Activity delivery toggles.
type PushPreferences struct {
	Enabled             bool `json:"enabled"`
	OnApproval          bool `json:"on_approval"`
	OnInput             bool `json:"on_input"`
	OnDone              bool `json:"on_done"`
	OnError             bool `json:"on_error"`
	OnPeerAlert         bool `json:"on_peer_alert"`
	LiveActivityEnabled bool `json:"live_activity_enabled"`
}

// DefaultPushPreferences returns the default PushPreferences with all notification
// categories and Live Activity remote updates enabled.
func DefaultPushPreferences() PushPreferences {
	return PushPreferences{
		Enabled:             true,
		OnApproval:          true,
		OnInput:             true,
		OnDone:              true,
		OnError:             true,
		OnPeerAlert:         true,
		LiveActivityEnabled: true,
	}
}

// AllowsEvent reports whether remote alert pushes are enabled for kind.
func (p PushPreferences) AllowsEvent(kind PushEventKind) bool {
	if !p.Enabled {
		return false
	}
	switch kind {
	case PushEventApproval:
		return p.OnApproval
	case PushEventInput:
		return p.OnInput
	case PushEventDone:
		return p.OnDone
	case PushEventError:
		return p.OnError
	case PushEventPeerAlert:
		return p.OnPeerAlert
	default:
		return false
	}
}

// RegisterPushDeviceParams registers or updates a mobile device's remote push tokens
// and delivery preferences via MethodPushRegister (`push.register`).
type RegisterPushDeviceParams struct {
	DeviceID               string           `json:"device_id"`
	Platform               PushPlatform     `json:"platform"`
	Token                  string           `json:"token,omitempty"`
	LiveActivityToken      string           `json:"live_activity_token,omitempty"`
	LiveActivityStartToken string           `json:"live_activity_start_token,omitempty"`
	Environment            PushEnvironment  `json:"environment,omitempty"`
	Topic                  string           `json:"topic,omitempty"`
	Locale                 string           `json:"locale,omitempty"`
	Prefs                  *PushPreferences `json:"prefs,omitempty"`
}

// UnregisterPushDeviceParams removes a registered mobile device via MethodPushUnregister.
type UnregisterPushDeviceParams struct {
	DeviceID string `json:"device_id"`
}

// PushDeviceRecord summarizes a registered push device without ever exposing raw
// APNs/FCM push tokens over RPC.
type PushDeviceRecord struct {
	DeviceID                  string          `json:"device_id"`
	PairedClientID            string          `json:"paired_client_id,omitempty"`
	Platform                  PushPlatform    `json:"platform"`
	Environment               PushEnvironment `json:"environment,omitempty"`
	Topic                     string          `json:"topic,omitempty"`
	Locale                    string          `json:"locale,omitempty"`
	Prefs                     PushPreferences `json:"prefs"`
	HasAlertToken             bool            `json:"has_alert_token"`
	HasLiveActivityToken      bool            `json:"has_live_activity_token"`
	HasLiveActivityStartToken bool            `json:"has_live_activity_start_token"`
	UpdatedAt                 time.Time       `json:"updated_at"`
	LastPushAt                *time.Time      `json:"last_push_at,omitempty"`
	LastError                 string          `json:"last_error,omitempty"`
}

// PushStatusResult reports daemon remote push capability (direct APNs and/or
// E2EE relay push) and sanitized device registrations returned by MethodPushStatus (`push.status`).
type PushStatusResult struct {
	RelayConnected       bool               `json:"relay_connected"`
	PushSupported        bool               `json:"push_supported"`
	DirectAPNSConfigured bool               `json:"direct_apns_configured,omitempty"`
	DirectAPNSError      string             `json:"direct_apns_error,omitempty"`
	PushTransport        string             `json:"push_transport,omitempty"`
	RegisteredDevices    int                `json:"registered_devices"`
	UnsupportedReason    string             `json:"unsupported_reason,omitempty"`
	Devices              []PushDeviceRecord `json:"devices,omitempty"`
}
