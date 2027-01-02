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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func init() {
	initMobileMemoryPolicy()
}

const (
	// defaultMobileGoMemLimitBytes is a soft Go heap limit (192 MiB, up from 96 MiB). During 50ms
	// streaming snapshots Go deep-clones timelines and serializes multi-megabyte JSON before JNI
	// transfer; a 96 MiB ceiling forced constant GC backpressure on RPC and projection goroutines.
	defaultMobileGoMemLimitBytes = 192 << 20
	// defaultMobileGoGCPercent restores the standard Go GC target (100, up from 50) so transient
	// snapshot JSON churn does not double GC frequency on mobile devices.
	defaultMobileGoGCPercent = 100
	// mobileFreeOSMemoryCooldown rate-limits debug.FreeOSMemory() calls inside TrimMemory()
	// so rapid OS memory-trim/background callbacks cannot trigger back-to-back STW GC stalls.
	mobileFreeOSMemoryCooldown = 3 * time.Second
)

func mobileMemoryPolicyForOS(goos string) (memLimitBytes int64, gcPercent int, enabled bool) {
	if goos != "android" && goos != "ios" {
		return 0, 0, false
	}
	return defaultMobileGoMemLimitBytes, defaultMobileGoGCPercent, true
}

func initMobileMemoryPolicy() {
	applyMobileMemoryPolicyForOS(runtime.GOOS, os.Getenv("GOMEMLIMIT"), os.Getenv("GOGC"))
}

func applyMobileMemoryPolicyForOS(goos, envLimit, envGC string) {
	limit, gcPercent, enabled := mobileMemoryPolicyForOS(goos)
	if !enabled {
		return
	}
	if envLimit == "" {
		debug.SetMemoryLimit(limit)
	}
	if envGC == "" {
		debug.SetGCPercent(gcPercent)
	}
}

const (
	defaultMobileRPCTimeout = 30 * time.Second
	// connectHostRPCTimeout accommodates initial pairing exchange + auth.handshake +
	// cold-start paginated after_seq catch-up over VPN/cellular/Relay links so first-time
	// pairing never aborts mid-replay after consuming the single-use pairing code.
	connectHostRPCTimeout = 90 * time.Second
	// hydrateHostRPCTimeout accommodates multi-project workspace hydration and paginated
	// session timeline replays over higher-latency cellular/WSS/E2EE Relay links.
	hydrateHostRPCTimeout = 90 * time.Second
	// refreshModelsRPCTimeout exceeds Antigravity's 90s ACP model discovery timeout plus
	// driver probe and network RTT headroom so live catalog refreshes never abort prematurely.
	refreshModelsRPCTimeout = 100 * time.Second
	// openGitProjectRPCTimeout accommodates cloning a remote Git repository on the target host
	// when project.open receives a remote Git URL instead of a local filesystem path.
	openGitProjectRPCTimeout = 180 * time.Second
)

// EventListener receives canonical event envelopes and connection state changes
// pushed from Go to Kotlin (Dispatchers.Main) / Swift (@MainActor).
type EventListener interface {
	OnEventJSON(hostID string, seq int64, eventJSON string)
	OnConnectionState(hostID string, mode string, connected bool, errCode string)
}

// PhaseEventListener receives fine-grained transport & catch-up phases
// (`connecting_wss` | `fallback_relay` | `syncing_seq` | `live` | `disconnected`)
// along with structured security error arguments JSON (`{"host","expected","actual"}`).
type PhaseEventListener interface {
	OnConnectionPhase(hostID string, mode string, phase string, connected bool, errCode string, errArgsJSON string)
}

// TokenListener receives newly issued persistent 256-bit bearer access tokens
// after a successful one-time pairing exchange (auth.pair) so native mobile apps
// can persist credentials securely in Android Keystore / iOS Keychain.
type TokenListener interface {
	OnTokenIssued(hostID string, accessToken string)
}

// SyncProgressListener receives gapless after_seq replay cursor progress updates
// (`localSeq`, `targetSeq`) so mobile UIs can render smooth catch-up progress bars.
type SyncProgressListener interface {
	OnSyncProgress(hostID string, localSeq int64, targetSeq int64)
}

// Bridge is the stateful multi-host client controller instantiated by Android & iOS apps.
type Bridge struct {
	mu                 sync.RWMutex
	locale             string
	listener           EventListener
	phaseListener      PhaseEventListener
	tokenListener      TokenListener
	syncListener       SyncProgressListener
	ptyListener        PTYListener
	lastPhaseByHost    map[string]client.ConnectionPhase
	syncingHosts       map[string]bool
	eventStreamEnabled atomic.Bool
	pool               *client.Pool
	coalescer          *snapshotCoalescer
	unsubPool          func()
	ctx                context.Context
	cancel             context.CancelFunc

	ptyMu      sync.Mutex
	ptysClosed bool
	ptys       map[string]*client.PTYConn
	ptyWG      sync.WaitGroup

	updateMu     sync.Mutex
	updateClosed bool
	updateGen    uint64
	updateState  protocol.AppUpdateDownloadState
	updateCancel context.CancelFunc
	updateDone   chan struct{}
	updateWG     sync.WaitGroup

	snapDeltaMu       sync.Mutex
	deltaTracker      map[string]*sessionDeltaTrack
	lastFreeOSMemNano atomic.Int64
}

// NewBridge creates a new mobile client Bridge with the given EventListener.
func NewBridge(listener EventListener) *Bridge {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bridge{
		locale:          "en-US",
		listener:        listener,
		lastPhaseByHost: make(map[string]client.ConnectionPhase),
		syncingHosts:    make(map[string]bool),
		coalescer:       newSnapshotCoalescer(snapshotCoalesceWindow),
		ctx:             ctx,
		cancel:          cancel,
		ptys:            make(map[string]*client.PTYConn),
		updateState:     protocol.AppUpdateDownloadState{Phase: protocol.UpdateDownloadPhaseIdle},
	}
	b.eventStreamEnabled.Store(true)
	b.pool = client.NewPool(client.PoolOptions{
		ClientName:     "skein-mobile",
		ClientPlatform: "mobile",
		OnEvent:        b.handlePoolEvent,
		OnPhaseChange:  b.handlePoolPhase,
		OnTokenIssued:  b.handleTokenIssued,
	})
	b.unsubPool = b.pool.SubscribeWithSource(b.coalescer.OnPoolUpdatedForSource)
	return b
}

// SetEventListener replaces or clears the EventListener on Bridge.
func (b *Bridge) SetEventListener(listener EventListener) {
	defer recoverSilent("Bridge.SetEventListener")
	b.mu.Lock()
	b.listener = listener
	b.mu.Unlock()
}

// TrimMemory evicts non-essential mobile caches (archived timelines, excess idle
// timelines beyond the 2 most recent, activity summary caches, idle delta buffers,
// and evicted/incomplete delta trackers) and rate-limits returning unused Go heap
// pages to the OS.
func (b *Bridge) TrimMemory() {
	defer recoverSilent("Bridge.TrimMemory")
	if b == nil {
		return
	}
	if b.pool != nil {
		b.pool.TrimMobileMemory()
		b.pruneEvictedDeltaTrackers()
	}
	nowNano := time.Now().UnixNano()
	prevNano := b.lastFreeOSMemNano.Load()
	if prevNano == 0 || nowNano-prevNano >= int64(mobileFreeOSMemoryCooldown) {
		if b.lastFreeOSMemNano.CompareAndSwap(prevNano, nowNano) {
			debug.FreeOSMemory()
		}
	}
}

// SetPhaseListener installs or clears an optional PhaseEventListener on Bridge.
func (b *Bridge) SetPhaseListener(listener PhaseEventListener) {
	defer recoverSilent("Bridge.SetPhaseListener")
	b.mu.Lock()
	b.phaseListener = listener
	b.mu.Unlock()
}

// SetTokenListener installs or clears an optional TokenListener on Bridge.
func (b *Bridge) SetTokenListener(listener TokenListener) {
	defer recoverSilent("Bridge.SetTokenListener")
	b.mu.Lock()
	b.tokenListener = listener
	b.mu.Unlock()
}

// SetSyncProgressListener installs or clears an optional SyncProgressListener on Bridge.
func (b *Bridge) SetSyncProgressListener(listener SyncProgressListener) {
	defer recoverSilent("Bridge.SetSyncProgressListener")
	b.mu.Lock()
	b.syncListener = listener
	b.mu.Unlock()
}

// SetEventStreamEnabled controls whether per-event JSON payloads are marshaled and
// pushed to EventListener.OnEventJSON. Mobile runtimes that consume coalesced
// SnapshotListener + SnapshotJSON projections should disable it to avoid allocating
// tens of thousands of throwaway JNI/Bridge strings during bulk event replay.
func (b *Bridge) SetEventStreamEnabled(enabled bool) {
	defer recoverSilent("Bridge.SetEventStreamEnabled")
	b.eventStreamEnabled.Store(enabled)
}

// SchemaVersion returns the wire protocol version compiled into this mobile SDK.
func (b *Bridge) SchemaVersion() string {
	defer recoverSilent("Bridge.SchemaVersion")
	return protocol.SchemaVersion
}

// SetLocale updates the active BCP-47 locale tag ("zh-CN" or "en-US").
func (b *Bridge) SetLocale(localeTag string) {
	defer recoverSilent("Bridge.SetLocale")
	b.mu.Lock()
	b.locale = localeTag
	b.mu.Unlock()
}

// Locale returns the currently configured BCP-47 locale tag.
func (b *Bridge) Locale() string {
	defer recoverSilent("Bridge.Locale")
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.locale
}

// RegisterPairingJSON parses a scanned QR PairingBundle JSON payload (supporting
// both direct Tailscale/LAN WSS and E2EE Relay fallback) and registers the host
// in the client bridge, returning the normalized HostInfo JSON.
func (b *Bridge) RegisterPairingJSON(pairingBundleJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RegisterPairingJSON")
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

	host, err := b.pool.RegisterPairingBundle(bundle)
	if err != nil {
		return "", err
	}

	b.mu.RLock()
	listener := b.listener
	phaseListener := b.phaseListener
	b.mu.RUnlock()

	if phaseListener != nil {
		callRecoverSilent("PhaseEventListener.OnConnectionPhase", func() {
			phaseListener.OnConnectionPhase(host.ID, string(host.Mode), string(client.PhaseDisconnected), false, "", "")
		})
	}
	if listener != nil {
		callRecoverSilent("EventListener.OnConnectionState", func() {
			listener.OnConnectionState(host.ID, string(host.Mode), false, "")
		})
	}

	out, err := json.Marshal(host)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

type pairingPreview struct {
	HostName              string `json:"host_name"`
	WSSURL                string `json:"wss_url"`
	CertFingerprintSHA256 string `json:"cert_fingerprint_sha256"`
	HasDirectWSS          bool   `json:"has_direct_wss"`
	HasRelayFallback      bool   `json:"has_relay_fallback"`
	RelayURL              string `json:"relay_url"`
	RelayRouteID          string `json:"relay_route_id"`
	OneTimeCode           string `json:"one_time_code"`
	ExpiresAtUnixMs       int64  `json:"expires_at_unix_ms"`
	Expired               bool   `json:"expired"`
}

// ParsePairingPreviewJSON parses and validates a PairingBundle JSON payload offline
// without mutating Pool state, returning a normalized JSON preview object.
func (b *Bridge) ParsePairingPreviewJSON(pairingBundleJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ParsePairingPreviewJSON")
	trimmed := strings.TrimSpace(pairingBundleJSON)
	if strings.HasPrefix(strings.ToUpper(trimmed), "SKN-") {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"mobile: pairing bundle JSON required; bare short code cannot resolve host endpoint offline",
			map[string]any{"short_code_only": true},
		)
	}

	var bundle protocol.PairingBundle
	if err := json.Unmarshal([]byte(trimmed), &bundle); err != nil {
		return "", err
	}
	if strings.TrimSpace(bundle.SchemaVersion) != protocol.SchemaVersion {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"mobile: unsupported pairing schema_version",
			map[string]any{"schema_version": bundle.SchemaVersion},
		)
	}

	hostName := strings.TrimSpace(bundle.HostName)
	wssURL := strings.TrimSpace(bundle.WSSURL)
	var relayURL, relayRouteID string
	if bundle.Relay != nil {
		relayURL = strings.TrimSpace(bundle.Relay.RelayURL)
		relayRouteID = strings.TrimSpace(bundle.Relay.RouteID)
	}
	hasRelayFallback := bundle.Relay != nil && relayURL != "" && relayRouteID != ""
	if hostName == "" || (wssURL == "" && !hasRelayFallback) {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"mobile: pairing bundle requires wss_url or relay endpoint",
			nil,
		)
	}

	var expiresAtUnixMs int64
	if !bundle.ExpiresAt.IsZero() {
		expiresAtUnixMs = bundle.ExpiresAt.UnixMilli()
	}

	preview := pairingPreview{
		HostName:              hostName,
		WSSURL:                wssURL,
		CertFingerprintSHA256: strings.TrimSpace(bundle.CertFingerprintSHA256),
		HasDirectWSS:          wssURL != "",
		HasRelayFallback:      hasRelayFallback,
		RelayURL:              relayURL,
		RelayRouteID:          relayRouteID,
		OneTimeCode:           strings.TrimSpace(bundle.OneTimeCode),
		ExpiresAtUnixMs:       expiresAtUnixMs,
		Expired:               !bundle.ExpiresAt.IsZero() && time.Now().UTC().After(bundle.ExpiresAt),
	}
	return marshalJSONString(preview)
}

// PendingOneTimeCode returns the one-time pairing code retained from RegisterPairingJSON
// for the given hostID so mobile clients can complete the subsequent auth.pair exchange.
func (b *Bridge) PendingOneTimeCode(hostID string) string {
	defer recoverSilent("Bridge.PendingOneTimeCode")
	return b.pool.PendingOneTimeCode(hostID)
}

// PendingPairingExpiresAtUnixMs returns the UTC expiration timestamp in Unix milliseconds
// for the pending pairing code of hostID, or 0 if unset.
func (b *Bridge) PendingPairingExpiresAtUnixMs(hostID string) int64 {
	defer recoverSilent("Bridge.PendingPairingExpiresAtUnixMs")
	exp := b.pool.PendingPairingExpiresAt(hostID)
	if exp.IsZero() {
		return 0
	}
	return exp.UnixMilli()
}

// AddLocalOrSSHHostJSON registers a HostInfo JSON payload (e.g. local loopback, SSH tunnel,
// direct WSS, or E2EE Relay) together with its bearer token in the underlying Pool.
func (b *Bridge) AddLocalOrSSHHostJSON(hostJSON string, token string) (err error) {
	defer recoverErr(&err, "Bridge.AddLocalOrSSHHostJSON")
	var host protocol.HostInfo
	if err := json.Unmarshal([]byte(hostJSON), &host); err != nil {
		return err
	}
	if host.Mode == "" {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(host.Address)), "ssh://") {
			host.Mode = protocol.TransportSSH
		} else {
			host.Mode = protocol.TransportLocal
		}
	}
	return b.pool.AddHost(host, token)
}

type registerHostSpec struct {
	Host                   protocol.HostInfo `json:"host"`
	Token                  string            `json:"token,omitempty"`
	InitialSeq             uint64            `json:"initial_seq,omitempty"`
	PendingOneTimeCode     string            `json:"pending_one_time_code,omitempty"`
	PairingExpiresAt       time.Time         `json:"pairing_expires_at,omitempty"`
	PairingExpiresAtUnixMs int64             `json:"pairing_expires_at_unix_ms,omitempty"`
}

// RegisterHostJSON unmarshals a host registration spec JSON (`host`, `token`, `initial_seq`,
// optional pairing fields), registers it in the underlying Pool, and returns the normalized
// protocol.HostInfo JSON.
func (b *Bridge) RegisterHostJSON(specJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RegisterHostJSON")
	var spec registerHostSpec
	if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
		return "", err
	}
	host := spec.Host
	if host.Mode == "" {
		addrLower := strings.ToLower(strings.TrimSpace(host.Address))
		switch {
		case strings.HasPrefix(addrLower, "ssh://"):
			host.Mode = protocol.TransportSSH
		case strings.HasPrefix(addrLower, "wss://"):
			host.Mode = protocol.TransportWSS
		case addrLower == "" && strings.TrimSpace(host.RelayURL) != "" && strings.TrimSpace(host.RelayRouteID) != "":
			host.Mode = protocol.TransportRelay
			host.Address = strings.TrimSpace(host.RelayURL)
		case addrLower != "":
			host.Mode = protocol.TransportLocal
		}
	}
	exp := spec.PairingExpiresAt
	if exp.IsZero() && spec.PairingExpiresAtUnixMs > 0 {
		exp = time.UnixMilli(spec.PairingExpiresAtUnixMs).UTC()
	}
	if err := b.pool.RegisterHost(client.HostRegistration{
		Host:               host,
		Token:              spec.Token,
		PendingOneTimeCode: spec.PendingOneTimeCode,
		PairingExpiresAt:   exp,
		InitialSeq:         spec.InitialSeq,
	}); err != nil {
		return "", err
	}
	st, ok := b.pool.HostState(strings.TrimSpace(host.ID))
	if !ok {
		return marshalJSONString(host)
	}
	return marshalJSONString(st.Host)
}

// HydrateHostWorkspace concurrently hydrates projects, worktrees, branches, diffs,
// active sessions, pending approvals, peer collaboration state, and session timelines
// for hostID without marshaling SnapshotJSON (subscribers are notified automatically).
func (b *Bridge) HydrateHostWorkspace(hostID string) (err error) {
	defer recoverErr(&err, "Bridge.HydrateHostWorkspace")
	ctx, cancel := b.rpcContextWithTimeout(hydrateHostRPCTimeout)
	defer cancel()
	return b.pool.HydrateHostWorkspace(ctx, hostID)
}

// HydrateHostWorkspaceJSON concurrently hydrates projects, worktrees, branches, diffs,
// active sessions, pending approvals, and peer collaboration state for hostID and
// returns the latest immutable StateSnapshot JSON.
func (b *Bridge) HydrateHostWorkspaceJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.HydrateHostWorkspaceJSON")
	if err := b.HydrateHostWorkspace(hostID); err != nil {
		return "", err
	}
	return b.SnapshotJSON()
}

// HydrateSessionTimeline backfills historical or incremental timeline events for sessionID
// on hostID via paginated events.replay (excluding redundant diffs) without marshaling
// SnapshotJSON (subscribers are notified automatically when timeline state updates).
func (b *Bridge) HydrateSessionTimeline(hostID, sessionID string) (err error) {
	defer recoverErr(&err, "Bridge.HydrateSessionTimeline")
	ctx, cancel := b.rpcContextWithTimeout(defaultMobileRPCTimeout)
	defer cancel()
	return b.pool.HydrateSessionTimeline(ctx, hostID, sessionID)
}

// HydrateSessionTimelineJSON backfills historical or incremental timeline events for
// sessionID on hostID and returns the latest immutable StateSnapshot JSON.
func (b *Bridge) HydrateSessionTimelineJSON(hostID, sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.HydrateSessionTimelineJSON")
	if err := b.HydrateSessionTimeline(hostID, sessionID); err != nil {
		return "", err
	}
	return b.SnapshotJSON()
}

// ConnectHost connects hostID through the underlying Pool (handling pairing code exchange,
// direct WSS -> E2EE Relay fallback with security gates, and after_seq catch-up).
func (b *Bridge) ConnectHost(hostID string) (err error) {
	defer recoverErr(&err, "Bridge.ConnectHost")
	ctx, cancel := b.rpcContextWithTimeout(connectHostRPCTimeout)
	defer cancel()
	return b.pool.ConnectHost(ctx, hostID)
}

// DisconnectHost closes the active connection for hostID without removing its registration.
func (b *Bridge) DisconnectHost(hostID string) (err error) {
	defer recoverErr(&err, "Bridge.DisconnectHost")
	return b.pool.DisconnectHost(hostID)
}

// ResumeConnections wakes up sleeping reconnect backoffs for disconnected hosts and
// runs a fast liveness ping on live hosts so stale half-open sockets recover promptly
// after mobile background/foreground transitions or Wi-Fi/cellular switches.
func (b *Bridge) ResumeConnections() {
	defer recoverSilent("Bridge.ResumeConnections")
	b.pool.ResumeConnections(b.ctx)
}

// RemoveHost disconnects and removes hostID from the bridge pool.
func (b *Bridge) RemoveHost(hostID string) (err error) {
	defer recoverErr(&err, "Bridge.RemoveHost")
	b.mu.Lock()
	delete(b.lastPhaseByHost, hostID)
	delete(b.syncingHosts, hostID)
	b.mu.Unlock()
	b.coalescer.ClearHost(hostID)
	return b.pool.RemoveHost(hostID)
}

// HostStateJSON returns the serialized client.HostState JSON for hostID.
func (b *Bridge) HostStateJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.HostStateJSON")
	st, ok := b.pool.HostState(hostID)
	if !ok {
		return "", errors.New("mobile: unknown host")
	}
	out, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ListHostsJSON returns a JSON array of all registered HostInfo entries.
func (b *Bridge) ListHostsJSON() (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListHostsJSON")
	states := b.pool.Hosts()
	list := make([]protocol.HostInfo, 0, len(states))
	for _, st := range states {
		list = append(list, st.Host)
	}
	out, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ListProjectsJSON returns a JSON array of protocol.Project records tracked on hostID.
func (b *Bridge) ListProjectsJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListProjectsJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListProjects(ctx, hostID)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.Project{}
	}
	return marshalJSONString(list)
}

// OpenProjectJSON opens or registers a repository root path or remote Git URL on hostID
// and returns the serialized protocol.Project JSON.
func (b *Bridge) OpenProjectJSON(hostID, rootPath string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.OpenProjectJSON")
	timeout := defaultMobileRPCTimeout
	if protocol.IsGitCloneURL(rootPath) {
		timeout = openGitProjectRPCTimeout
	}
	ctx, cancel := b.rpcContextWithTimeout(timeout)
	defer cancel()
	proj, err := b.pool.OpenProject(ctx, hostID, rootPath, "")
	if err != nil {
		return "", err
	}
	return marshalJSONString(proj)
}

// OpenProjectParamsJSON opens or registers a repository on hostID from a JSON object
// (`{"root_path":"...","name":"..."}`) and returns the serialized protocol.Project JSON.
func (b *Bridge) OpenProjectParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.OpenProjectParamsJSON")
	var p struct {
		RootPath string `json:"root_path"`
		Path     string `json:"path,omitempty"`
		Name     string `json:"name,omitempty"`
	}
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return "", err
	}
	rootPath := p.RootPath
	if strings.TrimSpace(rootPath) == "" {
		rootPath = p.Path
	}
	timeout := defaultMobileRPCTimeout
	if protocol.IsGitCloneURL(rootPath) {
		timeout = openGitProjectRPCTimeout
	}
	ctx, cancel := b.rpcContextWithTimeout(timeout)
	defer cancel()
	proj, err := b.pool.OpenProject(ctx, hostID, rootPath, p.Name)
	if err != nil {
		return "", err
	}
	return marshalJSONString(proj)
}

// RemoveProject removes projectID from hostID.
func (b *Bridge) RemoveProject(hostID, projectID string) (err error) {
	defer recoverErr(&err, "Bridge.RemoveProject")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RemoveProject(ctx, hostID, projectID)
}

// ReorderProjectsJSON persists manual project ordering for hostID.
// projectIDsJSON accepts either a JSON string array (`["proj-2","proj-1"]`) or a
// JSON object (`{"project_ids":["proj-2","proj-1"]}`) and returns the serialized
// ordered []protocol.Project JSON array.
func (b *Bridge) ReorderProjectsJSON(hostID, projectIDsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ReorderProjectsJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	raw := strings.TrimSpace(projectIDsJSON)
	if raw == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_ids is required", nil)
	}
	var ids []string
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &ids); err != nil {
			return "", err
		}
	} else {
		var p protocol.ProjectReorderParams
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return "", err
		}
		ids = p.ProjectIDs
	}
	list, err := b.pool.ReorderProjects(ctx, hostID, ids)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.Project{}
	}
	return marshalJSONString(list)
}

// BrowseProjectDirsJSON lists direct subdirectories on hostID from a JSON object
// (`{"path":"...","include_hidden":false,"query":"...","limit":300}`) and returns
// the serialized protocol.BrowseProjectDirsResult JSON.
func (b *Bridge) BrowseProjectDirsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.BrowseProjectDirsJSON")
	var p protocol.BrowseProjectDirsParams
	if strings.TrimSpace(paramsJSON) != "" {
		if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
			return "", err
		}
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.BrowseProjectDirs(ctx, hostID, p)
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// ListBranchesJSON returns a JSON array of protocol.BranchRef entries for projectID on hostID.
func (b *Bridge) ListBranchesJSON(hostID, projectID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListBranchesJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListBranches(ctx, hostID, projectID)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.BranchRef{}
	}
	return marshalJSONString(list)
}

// ListWorktreeFilesJSON returns the protocol.ListWorktreeFilesResult JSON for worktreeID
// filtered by query/limit (for @ file-mention autocomplete).
func (b *Bridge) ListWorktreeFilesJSON(hostID, worktreeID, query string, limit int) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListWorktreeFilesJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListWorktreeFiles(ctx, hostID, protocol.ListWorktreeFilesParams{
		WorktreeID: worktreeID,
		Query:      query,
		Limit:      limit,
	})
	if err != nil {
		return "", err
	}
	if res.Files == nil {
		res.Files = []string{}
	}
	return marshalJSONString(res)
}

// ApplyHunk applies a unified patch hunk forward to worktreeID on hostID.
func (b *Bridge) ApplyHunk(hostID, worktreeID, patch string) (err error) {
	defer recoverErr(&err, "Bridge.ApplyHunk")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.ApplyHunk(ctx, hostID, worktreeID, patch)
}

// RevertHunk reverse-applies (reverts) a unified patch hunk on worktreeID on hostID.
func (b *Bridge) RevertHunk(hostID, worktreeID, patch string) (err error) {
	defer recoverErr(&err, "Bridge.RevertHunk")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RevertHunk(ctx, hostID, worktreeID, patch)
}

// ListWorktreesJSON returns a JSON array of protocol.WorktreeInfo records belonging
// to projectID on hostID.
func (b *Bridge) ListWorktreesJSON(hostID, projectID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListWorktreesJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListWorktrees(ctx, hostID, projectID)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.WorktreeInfo{}
	}
	return marshalJSONString(list)
}

// CreateWorktreeJSON creates a new isolated Git worktree on hostID (allowing an empty
// branch so skeind auto-generates skein/<hex>) and returns the serialized protocol.WorktreeInfo JSON.
func (b *Bridge) CreateWorktreeJSON(hostID, projectID, branch, baseBranch string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CreateWorktreeJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	wt, err := b.pool.CreateWorktree(ctx, hostID, client.CreateWorktreeParams{
		ProjectID:  projectID,
		Branch:     branch,
		BaseBranch: baseBranch,
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(wt)
}

// DiffWorktreeJSON fetches the unified patch diff for worktreeID on hostID and returns
// the serialized protocol.DiffUpdatedPayload JSON.
func (b *Bridge) DiffWorktreeJSON(hostID, worktreeID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.DiffWorktreeJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	diff, err := b.pool.DiffWorktree(ctx, hostID, worktreeID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(diff)
}

// MergeWorktreeJSON performs a linear squash or rebase+fast-forward merge on hostID
// and returns the JSON merge result payload reported by skeind.
func (b *Bridge) MergeWorktreeJSON(hostID, projectID, worktreeID, sourceBranch, targetBranch, strategy, commitMessage string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.MergeWorktreeJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	raw, err := b.pool.MergeWorktreeRaw(ctx, hostID, client.MergeWorktreeParams{
		ProjectID:     projectID,
		WorktreeID:    worktreeID,
		SourceBranch:  sourceBranch,
		TargetBranch:  targetBranch,
		Strategy:      strategy,
		CommitMessage: commitMessage,
	})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// RemoveWorktree removes worktreeID on hostID (deleting its branch when force is true).
func (b *Bridge) RemoveWorktree(hostID, projectID, worktreeID string, force bool) (err error) {
	defer recoverErr(&err, "Bridge.RemoveWorktree")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RemoveWorktree(ctx, hostID, projectID, worktreeID, force)
}

// ListSessionsJSON returns a JSON array of protocol.Session records on hostID.
func (b *Bridge) ListSessionsJSON(hostID, projectID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListSessionsJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListSessions(ctx, hostID, projectID, false)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.Session{}
	}
	return marshalJSONString(list)
}

// ListSessionsParamsJSON lists sessions on hostID using JSON parameters
// (`{"project_id":"...","include_archived":true}`) and returns a JSON array of protocol.Session.
func (b *Bridge) ListSessionsParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListSessionsParamsJSON")
	var p struct {
		ProjectID       string `json:"project_id,omitempty"`
		IncludeArchived bool   `json:"include_archived,omitempty"`
	}
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListSessions(ctx, hostID, p.ProjectID, p.IncludeArchived)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.Session{}
	}
	return marshalJSONString(list)
}

// GetSessionJSON fetches a single protocol.Session record by sessionID on hostID.
func (b *Bridge) GetSessionJSON(hostID, sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GetSessionJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.GetSession(ctx, hostID, sessionID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// CreateSessionParamsJSON unmarshals a protocol.CreateSessionParams JSON payload
// (supporting worktree_branch, base_branch, reasoning_effort, create_worktree, etc.)
// and returns the created protocol.Session JSON.
func (b *Bridge) CreateSessionParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CreateSessionParamsJSON")
	var params protocol.CreateSessionParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	params.Harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	params.AccessMode = protocol.AccessMode(strings.TrimSpace(string(params.AccessMode)))
	if strings.TrimSpace(params.Locale) == "" {
		params.Locale = b.Locale()
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.CreateSession(ctx, hostID, params)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// SetSessionHarnessParamsJSON unmarshals a protocol.SetSessionHarnessParams JSON payload
// (`session_id`, `harness`, `model`, `reasoning_effort`), switches harness in-place,
// and returns the updated protocol.Session JSON.
func (b *Bridge) SetSessionHarnessParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SetSessionHarnessParamsJSON")
	var params protocol.SetSessionHarnessParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.SetSessionHarnessWithEffort(
		ctx,
		hostID,
		params.SessionID,
		protocol.HarnessKind(strings.TrimSpace(string(params.Harness))),
		params.Model,
		params.ReasoningEffort,
	)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// SetSessionModelParamsJSON unmarshals `{"session_id","model","reasoning_effort"}`
// and updates the active model and/or reasoning effort for the session on hostID.
func (b *Bridge) SetSessionModelParamsJSON(hostID, paramsJSON string) (err error) {
	defer recoverErr(&err, "Bridge.SetSessionModelParamsJSON")
	var p struct {
		SessionID       string `json:"session_id"`
		Model           string `json:"model,omitempty"`
		ReasoningEffort string `json:"reasoning_effort,omitempty"`
	}
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SetSessionModelWithEffort(ctx, hostID, p.SessionID, p.Model, p.ReasoningEffort)
}

// ListSessionCommandsJSON fetches available agent slash commands and workspace skills
// for sessionID on hostID and returns a JSON array of protocol.SlashCommand.
func (b *Bridge) ListSessionCommandsJSON(hostID, sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListSessionCommandsJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListSessionCommands(ctx, hostID, sessionID)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.SlashCommand{}
	}
	return marshalJSONString(list)
}

// RefreshHarnessModelsJSON triggers a live model catalog refresh on hostID for one
// harness (or all harnesses when harness is empty) and returns a JSON array of protocol.HarnessInfo.
func (b *Bridge) RefreshHarnessModelsJSON(hostID, harness string, force bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RefreshHarnessModelsJSON")
	ctx, cancel := b.rpcContextWithTimeout(refreshModelsRPCTimeout)
	defer cancel()
	list, err := b.pool.RefreshHarnessModels(ctx, hostID, protocol.HarnessKind(strings.TrimSpace(harness)), force)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.HarnessInfo{}
	}
	return marshalJSONString(list)
}

// ListRoles fetches resolved host model roles on hostID via `roles.list` and
// returns the serialized protocol.RolesListResult JSON.
func (b *Bridge) ListRoles(hostID string, refresh bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListRoles")
	timeout := defaultMobileRPCTimeout
	if refresh {
		timeout = refreshModelsRPCTimeout
	}
	ctx, cancel := b.rpcContextWithTimeout(timeout)
	defer cancel()
	roles, err := b.pool.ListRoles(ctx, hostID, refresh)
	if err != nil {
		return "", err
	}
	if roles == nil {
		roles = []protocol.ResolvedModelRole{}
	}
	return marshalJSONString(protocol.RolesListResult{Roles: roles})
}

// SetRoles parses either a bare map[string]protocol.ModelRoleConfig or a wrapped
// protocol.RolesSetParams JSON payload, replaces hostID's model role map via
// `roles.set`, and returns the serialized protocol.RolesSetResult JSON.
func (b *Bridge) SetRoles(hostID string, rolesJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SetRoles")
	rolesMap, err := decodeRolesSetInput(rolesJSON)
	if err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	roles, err := b.pool.SetRoles(ctx, hostID, rolesMap)
	if err != nil {
		return "", err
	}
	if roles == nil {
		roles = []protocol.ResolvedModelRole{}
	}
	return marshalJSONString(protocol.RolesSetResult{Roles: roles})
}

func decodeRolesSetInput(rolesJSON string) (map[string]protocol.ModelRoleConfig, error) {
	trimmed := bytes.TrimSpace([]byte(rolesJSON))
	if len(trimmed) == 0 {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "roles JSON must not be empty", nil)
	}
	var rawObj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawObj); err != nil {
		return nil, err
	}
	if len(rawObj) == 1 {
		if inner, hasRolesKey := rawObj["roles"]; hasRolesKey {
			innerTrim := bytes.TrimSpace(inner)
			if bytes.Equal(innerTrim, []byte("null")) {
				return map[string]protocol.ModelRoleConfig{}, nil
			}
			var innerMap map[string]json.RawMessage
			if json.Unmarshal(innerTrim, &innerMap) == nil {
				allObjects := true
				for _, v := range innerMap {
					vt := bytes.TrimSpace(v)
					if len(vt) == 0 || vt[0] != '{' {
						allObjects = false
						break
					}
				}
				if allObjects {
					var wrapped protocol.RolesSetParams
					if err := json.Unmarshal(trimmed, &wrapped); err != nil {
						return nil, err
					}
					if wrapped.Roles == nil {
						wrapped.Roles = map[string]protocol.ModelRoleConfig{}
					}
					return wrapped.Roles, nil
				}
			}
		}
	}
	var bare map[string]protocol.ModelRoleConfig
	if err := json.Unmarshal(trimmed, &bare); err != nil {
		return nil, err
	}
	if bare == nil {
		bare = map[string]protocol.ModelRoleConfig{}
	}
	return bare, nil
}

// GetUsageSummaryJSON fetches local Skein usage statistics from a specific host
// (when hostID is non-empty) or aggregated across all connected hosts (when hostID is empty).
// paramsJSON is an optional JSON-encoded protocol.UsageSummaryParams.
func (b *Bridge) GetUsageSummaryJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GetUsageSummaryJSON")
	var params protocol.UsageSummaryParams
	if trimmed := strings.TrimSpace(paramsJSON); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &params); err != nil {
			return "", err
		}
	}
	ctx, cancel := b.rpcContext()
	defer cancel()

	var res protocol.UsageSummaryResult
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID == "" {
		res, err = b.pool.GetAllHostsUsageSummary(ctx, params)
	} else {
		res, err = b.pool.GetUsageSummary(ctx, trimmedHostID, params)
	}
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// GetUsageQuotasJSON fetches harness-delegated subscription quota readings from a specific host
// (when hostID is non-empty) or aggregated across all connected hosts (when hostID is empty).
// paramsJSON is an optional JSON-encoded protocol.UsageQuotasParams.
func (b *Bridge) GetUsageQuotasJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GetUsageQuotasJSON")
	var params protocol.UsageQuotasParams
	if trimmed := strings.TrimSpace(paramsJSON); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &params); err != nil {
			return "", err
		}
	}
	ctx, cancel := b.rpcContext()
	defer cancel()

	var res protocol.UsageQuotasResult
	if trimmedHostID := strings.TrimSpace(hostID); trimmedHostID == "" {
		res, err = b.pool.GetAllHostsUsageQuotas(ctx, params)
	} else {
		res, err = b.pool.GetUsageQuotas(ctx, trimmedHostID, params)
	}
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// CreateSessionJSON creates a new orchestrated agent session on hostID (optionally
// creating an isolated worktree when createWorktree is true) and returns protocol.Session JSON.
func (b *Bridge) CreateSessionJSON(hostID, projectID, worktreeID, title, harness, model, accessMode string, createWorktree bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CreateSessionJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.CreateSession(ctx, hostID, protocol.CreateSessionParams{
		ProjectID:      projectID,
		WorktreeID:     worktreeID,
		CreateWorktree: createWorktree,
		Title:          title,
		Locale:         b.Locale(),
		Harness:        protocol.HarnessKind(strings.TrimSpace(harness)),
		Model:          model,
		AccessMode:     protocol.AccessMode(strings.TrimSpace(accessMode)),
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// SetSessionHarnessJSON switches sessionID's active harness in-place with portable
// context handoff and returns the updated protocol.Session JSON.
func (b *Bridge) SetSessionHarnessJSON(hostID, sessionID, harness, model string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SetSessionHarnessJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.SetSessionHarness(ctx, hostID, sessionID, protocol.HarnessKind(strings.TrimSpace(harness)), model)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// MoveSessionWorktreeJSON moves an idle session to an existing or newly created worktree
// and returns the updated protocol.Session JSON.
func (b *Bridge) MoveSessionWorktreeJSON(hostID, sessionID, worktreeID, branch, baseBranch string, createWorktree bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.MoveSessionWorktreeJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.MoveSessionWorktree(ctx, hostID, protocol.MoveSessionWorktreeParams{
		SessionID:      sessionID,
		WorktreeID:     worktreeID,
		CreateWorktree: createWorktree,
		Branch:         branch,
		BaseBranch:     baseBranch,
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// PreviewSessionHandoffJSON requests a budgeted portable context handoff preview for
// sessionID and returns the serialized protocol.ContextHandoffPacket JSON.
func (b *Bridge) PreviewSessionHandoffJSON(hostID, sessionID, targetHarness string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.PreviewSessionHandoffJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	pkt, err := b.pool.PreviewSessionHandoff(ctx, hostID, protocol.HandoffPreviewParams{
		SessionID:     sessionID,
		TargetHarness: protocol.HarnessKind(strings.TrimSpace(targetHarness)),
	})
	if err != nil {
		return "", err
	}
	return marshalJSONString(pkt)
}

// RenameSessionJSON updates sessionID's display title on hostID and returns the updated protocol.Session JSON.
func (b *Bridge) RenameSessionJSON(hostID, sessionID, title string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RenameSessionJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.RenameSession(ctx, hostID, sessionID, title)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// ArchiveSession archives or unarchives sessionID on hostID.
func (b *Bridge) ArchiveSession(hostID, sessionID string, archived bool) (err error) {
	defer recoverErr(&err, "Bridge.ArchiveSession")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.ArchiveSession(ctx, hostID, sessionID, archived)
}

// SleepSessionJSON hibernates sessionID's active harness subprocess on hostID and returns protocol.Session JSON.
func (b *Bridge) SleepSessionJSON(hostID, sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SleepSessionJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.SleepSession(ctx, hostID, sessionID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// SetSessionStateParamsJSON unmarshals protocol.SetSessionStateParams JSON (`session_id`, `unread`, `muted`, `pinned`),
// persists the preferences on hostID, and returns the updated protocol.Session JSON.
func (b *Bridge) SetSessionStateParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SetSessionStateParamsJSON")
	var params protocol.SetSessionStateParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.SetSessionState(ctx, hostID, params)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// DeleteSession permanently deletes sessionID on hostID.
func (b *Bridge) DeleteSession(hostID, sessionID string) (err error) {
	defer recoverErr(&err, "Bridge.DeleteSession")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.DeleteSession(ctx, hostID, sessionID)
}

// SetSessionModel switches the active model for sessionID on hostID.
func (b *Bridge) SetSessionModel(hostID, sessionID, model string) (err error) {
	defer recoverErr(&err, "Bridge.SetSessionModel")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SetSessionModel(ctx, hostID, sessionID, model)
}

// SetSessionAccessMode updates the autonomy AccessMode for sessionID on hostID.
func (b *Bridge) SetSessionAccessMode(hostID, sessionID, mode string) (err error) {
	defer recoverErr(&err, "Bridge.SetSessionAccessMode")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SetSessionAccessMode(ctx, hostID, sessionID, protocol.AccessMode(strings.TrimSpace(mode)))
}

// GetSessionDigestJSON fetches the compact protocol.SessionDigest JSON for sessionID.
func (b *Bridge) GetSessionDigestJSON(hostID, sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GetSessionDigestJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	digest, err := b.pool.GetSessionDigest(ctx, hostID, sessionID)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(digest)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// IsSyncing reports whether hostID is currently replaying missed events (`syncing_seq`).
func (b *Bridge) IsSyncing(hostID string) bool {
	defer recoverSilent("Bridge.IsSyncing")
	return b.pool.IsSyncing(hostID)
}

// SnapshotJSON returns the serialized mobile-compacted immutable StateSnapshot JSON
// across all hosts and sessions.
func (b *Bridge) SnapshotJSON() (_ string, err error) {
	defer recoverErr(&err, "Bridge.SnapshotJSON")
	snap := client.CompactSnapshotForMobile(b.pool.Snapshot())
	out, err := json.Marshal(snap)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

type snapshotDeltaEnvelope struct {
	Partial  bool                 `json:"partial"`
	Revs     map[string]uint64    `json:"revs"`
	Changed  []string             `json:"changed,omitempty"`
	Snapshot client.StateSnapshot `json:"snapshot"`
}

// SnapshotDeltaJSON returns a serialized mobile-compacted snapshot delta envelope
// `{"partial":bool,"revs":{...},"changed":[...],"snapshot":{...}}`.
// When knownRevsJSON is empty, null, or `{}`, it performs a full SnapshotDelta(nil)
// matching SnapshotJSON() with partial=false and no changed set. Otherwise it passes
// the parsed sessionID -> uint64 revision map to Pool.SnapshotDelta, compacts only the
// timelines present in the resulting partial snapshot with partial=true, and lists the
// session IDs whose revision appeared, disappeared, or changed so the client can drop
// deleted timelines and diffs instead of retaining the previous copy.
func (b *Bridge) SnapshotDeltaJSON(knownRevsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SnapshotDeltaJSON")
	var (
		knownRevs map[string]uint64
		partial   bool
	)
	trimmed := strings.TrimSpace(knownRevsJSON)
	if trimmed != "" && trimmed != "null" {
		if err := json.Unmarshal([]byte(trimmed), &knownRevs); err != nil {
			return "", err
		}
		if len(knownRevs) > 0 {
			partial = true
		} else {
			knownRevs = nil
		}
	}
	snap, currentRevs := b.pool.SnapshotDelta(knownRevs)
	if currentRevs == nil {
		currentRevs = map[string]uint64{}
	}
	compacted := client.CompactSnapshotForMobile(snap)
	b.finishMobileSnapshotDelta(&compacted, partial, knownRevs, currentRevs)
	env := snapshotDeltaEnvelope{
		Partial:  partial,
		Revs:     currentRevs,
		Changed:  changedSessionIDs(partial, knownRevs, currentRevs),
		Snapshot: compacted,
	}
	out, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func changedSessionIDs(partial bool, known, current map[string]uint64) []string {
	if !partial || len(known) == 0 {
		return nil
	}
	changed := make([]string, 0)
	for sid, rev := range current {
		if known[sid] != rev {
			changed = append(changed, sid)
		}
	}
	for sid := range known {
		if _, ok := current[sid]; !ok {
			changed = append(changed, sid)
		}
	}
	sort.Strings(changed)
	return changed
}

// SessionActivitySummaryJSON returns the serialized client.ActivitySummary JSON
// for sessionID, merging and deduplicating its projected tool calls and worklog
// entries into categorized command/tool/edited-file counts and detail items.
func (b *Bridge) SessionActivitySummaryJSON(sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SessionActivitySummaryJSON")
	return marshalJSONString(b.pool.SessionActivitySummary(sessionID))
}

// GroupedSessionsJSON returns a serialized JSON array of client.SidebarGroup
// entries classifying all projected sessions by groupMode ("projects" default,
// "attention", "status", "host", "harness", "recent") and sortOrder ("updated"
// default, "created", "manual"), optionally filtered by query.
func (b *Bridge) GroupedSessionsJSON(groupMode, sortOrder, query string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GroupedSessionsJSON")
	groups := b.pool.GroupedSessions(
		client.NormalizeSidebarGroupMode(groupMode),
		client.NormalizeSidebarSortOrder(sortOrder),
		query,
	)
	return marshalJSONString(groups)
}

// ListApprovalsJSON returns a JSON array of pending protocol.ApprovalRequest records
// on hostID (optionally filtered by sessionID).
func (b *Bridge) ListApprovalsJSON(hostID, sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListApprovalsJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListApprovals(ctx, hostID, sessionID)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.ApprovalRequest{}
	}
	return marshalJSONString(list)
}

// AllApprovalsJSON returns a JSON array of all pending ApprovalRequests sorted chronologically.
func (b *Bridge) AllApprovalsJSON() (_ string, err error) {
	defer recoverErr(&err, "Bridge.AllApprovalsJSON")
	list := b.pool.AllApprovals()
	if list == nil {
		list = []protocol.ApprovalRequest{}
	}
	return marshalJSONString(list)
}

// StartTurn starts a user turn on sessionID with optimistic client_msg_id reconciliation.
func (b *Bridge) StartTurn(hostID, sessionID, prompt, clientMsgID string) (err error) {
	defer recoverErr(&err, "Bridge.StartTurn")
	_, err = b.StartTurnWithID(hostID, sessionID, prompt, clientMsgID)
	return err
}

// StartTurnWithID starts a user turn and returns the resolved client_msg_id used for optimistic tracking.
func (b *Bridge) StartTurnWithID(hostID, sessionID, prompt, clientMsgID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.StartTurnWithID")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
		SessionID: sessionID,
		Prompt:    prompt,
	}, clientMsgID)
}

// SteerTurn injects mid-turn steering guidance on sessionID with optimistic client_msg_id reconciliation.
func (b *Bridge) SteerTurn(hostID, sessionID, turnID, instruction, clientMsgID string) (err error) {
	defer recoverErr(&err, "Bridge.SteerTurn")
	_, err = b.SteerTurnWithID(hostID, sessionID, turnID, instruction, clientMsgID)
	return err
}

// SteerTurnWithID injects mid-turn steering guidance and returns the resolved client_msg_id.
func (b *Bridge) SteerTurnWithID(hostID, sessionID, turnID, instruction, clientMsgID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SteerTurnWithID")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SteerTurn(ctx, hostID, protocol.SteerTurnParams{
		SessionID:   sessionID,
		TurnID:      turnID,
		Instruction: instruction,
	}, clientMsgID)
}

// StartTurnParamsJSON unmarshals `{"session_id","prompt","attachments","client_msg_id"}`,
// starts a user turn with optimistic reconciliation, and returns the resolved client_msg_id.
func (b *Bridge) StartTurnParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.StartTurnParamsJSON")
	var p struct {
		protocol.StartTurnParams
		ClientMsgID string `json:"client_msg_id,omitempty"`
	}
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.StartTurn(ctx, hostID, p.StartTurnParams, p.ClientMsgID)
}

// SteerTurnParamsJSON unmarshals `{"session_id","turn_id","instruction","annotations","client_msg_id"}`,
// steers an active turn with optimistic reconciliation, and returns the resolved client_msg_id.
func (b *Bridge) SteerTurnParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SteerTurnParamsJSON")
	var p struct {
		protocol.SteerTurnParams
		ClientMsgID string `json:"client_msg_id,omitempty"`
	}
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SteerTurn(ctx, hostID, p.SteerTurnParams, p.ClientMsgID)
}

// QueueTurnJSON unmarshals a protocol.QueueTurnParams JSON payload, enqueues a follow-up
// prompt into the session's FIFO queue, and returns protocol.QueueTurnResult JSON.
func (b *Bridge) QueueTurnJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.QueueTurnJSON")
	var params protocol.QueueTurnParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.QueueTurn(ctx, hostID, params)
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// DequeueTurn removes a queued follow-up prompt by queueID from sessionID on hostID.
func (b *Bridge) DequeueTurn(hostID, sessionID, queueID string) (err error) {
	defer recoverErr(&err, "Bridge.DequeueTurn")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.DequeueTurn(ctx, hostID, sessionID, queueID)
}

// SendMessageJSON unmarshals protocol.SendTurnParams JSON, atomically delivers the message
// via `turn.send` (start/steer/queue/interrupt_queued with optimistic reconciliation), and
// returns protocol.SendTurnResult JSON.
func (b *Bridge) SendMessageJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.SendMessageJSON")
	var params protocol.SendTurnParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.SendMessage(ctx, hostID, params, params.ClientMsgID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// PromoteQueuedTurnJSON atomically promotes a queued turn (via steer, immediate start, or
// interrupt-and-send) and returns protocol.SendTurnResult JSON.
func (b *Bridge) PromoteQueuedTurnJSON(hostID, sessionID, queueID string, interrupt bool) (_ string, err error) {
	defer recoverErr(&err, "Bridge.PromoteQueuedTurnJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.PromoteQueuedTurn(ctx, hostID, sessionID, queueID, interrupt)
	if err != nil {
		return "", err
	}
	return marshalJSONString(res)
}

// UpdatePlanJSON unmarshals a protocol.UpdatePlanParams JSON payload and persists
// human-edited plan steps on hostID.
func (b *Bridge) UpdatePlanJSON(hostID, paramsJSON string) (err error) {
	defer recoverErr(&err, "Bridge.UpdatePlanJSON")
	var params protocol.UpdatePlanParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.UpdatePlan(ctx, hostID, params)
}

// RetryOptimistic re-sends an unconfirmed or failed optimistic message using its original client_msg_id.
func (b *Bridge) RetryOptimistic(clientMsgID string) (err error) {
	defer recoverErr(&err, "Bridge.RetryOptimistic")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RetryOptimistic(ctx, clientMsgID)
}

// DismissOptimistic removes a failed or unconfirmed optimistic message from projected timeline state.
func (b *Bridge) DismissOptimistic(clientMsgID string) bool {
	defer recoverSilent("Bridge.DismissOptimistic")
	return b.pool.DismissOptimistic(clientMsgID)
}

// CancelTurn cancels an active turn on sessionID.
func (b *Bridge) CancelTurn(hostID, sessionID, turnID string) (err error) {
	defer recoverErr(&err, "Bridge.CancelTurn")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.CancelTurn(ctx, hostID, sessionID, turnID)
}

// SubmitAnnotationsJSON unmarshals a protocol.SubmitAnnotationsParams JSON payload
// and submits inline Diff review annotations back into the session on hostID.
func (b *Bridge) SubmitAnnotationsJSON(hostID, paramsJSON string) (err error) {
	defer recoverErr(&err, "Bridge.SubmitAnnotationsJSON")
	var params protocol.SubmitAnnotationsParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SubmitAnnotations(ctx, hostID, params)
}

// ListMemoriesJSON returns a JSON array of backend-persisted protocol.MemoryRecord
// entries for a project/session on hostID.
func (b *Bridge) ListMemoriesJSON(hostID, projectID, sessionID, scope string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListMemoriesJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListMemories(ctx, hostID, projectID, sessionID, scope)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []protocol.MemoryRecord{}
	}
	return marshalJSONString(list)
}

// UpsertMemoryJSON unmarshals a protocol.MemoryUpsertParams JSON payload and creates
// or updates a structured memory record on hostID.
func (b *Bridge) UpsertMemoryJSON(hostID, paramsJSON string) (err error) {
	defer recoverErr(&err, "Bridge.UpsertMemoryJSON")
	var params protocol.MemoryUpsertParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.UpsertMemory(ctx, hostID, params)
}

// GetPeerPolicyJSON fetches the effective protocol.PeerPolicy JSON for projectID
// (or the host-level default when projectID is empty) on hostID.
func (b *Bridge) GetPeerPolicyJSON(hostID, projectID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.GetPeerPolicyJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	policy, err := b.pool.GetPeerPolicy(ctx, hostID, projectID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(policy)
}

// SetPeerPolicyJSON unmarshals a protocol.PeerPolicySetParams JSON payload and updates
// the host-level or project-level peer collaboration policy on hostID.
func (b *Bridge) SetPeerPolicyJSON(hostID, paramsJSON string) (err error) {
	defer recoverErr(&err, "Bridge.SetPeerPolicyJSON")
	var params protocol.PeerPolicySetParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	_, err = b.pool.SetPeerPolicy(ctx, hostID, params)
	return err
}

// ListPeersJSON fetches the protocol.PeerListResult JSON (sibling peer presences,
// detected file overlaps, active claims, and policy) for projectID on hostID.
func (b *Bridge) ListPeersJSON(hostID, projectID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListPeersJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListPeers(ctx, hostID, protocol.PeerListParams{
		ProjectID:   projectID,
		IncludeSelf: true,
	})
	if err != nil {
		return "", err
	}
	if res.Peers == nil {
		res.Peers = []protocol.PeerPresence{}
	}
	return marshalJSONString(res)
}

// ListPeerMessagesJSON fetches the protocol.PeerMessagesResult JSON for sessionID on hostID.
func (b *Bridge) ListPeerMessagesJSON(hostID, sessionID string, limit int) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListPeerMessagesJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListPeerMessages(ctx, hostID, protocol.PeerMessagesParams{
		SessionID:   sessionID,
		Limit:       limit,
		IncludeSent: true,
	})
	if err != nil {
		return "", err
	}
	if res.Messages == nil {
		res.Messages = []protocol.PeerMessage{}
	}
	return marshalJSONString(res)
}

// ListPeerMessagesParamsJSON unmarshals a protocol.PeerMessagesParams JSON payload
// (supporting project_id, session_id, unread_only, mark_read, message_ids, limit)
// and returns the protocol.PeerMessagesResult JSON.
func (b *Bridge) ListPeerMessagesParamsJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListPeerMessagesParamsJSON")
	var params protocol.PeerMessagesParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListPeerMessages(ctx, hostID, params)
	if err != nil {
		return "", err
	}
	if res.Messages == nil {
		res.Messages = []protocol.PeerMessage{}
	}
	return marshalJSONString(res)
}

// RefreshHostPeers opportunistically refreshes host-level peer policy and per-project
// peer presences/overlaps for hostID.
func (b *Bridge) RefreshHostPeers(hostID string) (err error) {
	defer recoverErr(&err, "Bridge.RefreshHostPeers")
	trimmed := strings.TrimSpace(hostID)
	if trimmed == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "host_id must not be empty", nil)
	}
	if _, ok := b.pool.HostState(trimmed); !ok {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "unknown host", map[string]any{"host_id": trimmed})
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	b.pool.RefreshHostPeers(ctx, trimmed)
	return nil
}

// CreatePairInviteJSON requests a new 5-minute protocol.PairingBundle JSON from hostID.
func (b *Bridge) CreatePairInviteJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.CreatePairInviteJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	bundle, err := b.pool.CreatePairInvite(ctx, hostID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(bundle)
}

// ListPairedClientsJSON returns a JSON array of paired remote client credentials on hostID.
func (b *Bridge) ListPairedClientsJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ListPairedClientsJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	list, err := b.pool.ListPairedClients(ctx, hostID)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "[]", nil
	}
	return marshalJSONString(list)
}

// RevokePairedClient revokes a paired device credential by clientID on hostID.
func (b *Bridge) RevokePairedClient(hostID, clientID string) (err error) {
	defer recoverErr(&err, "Bridge.RevokePairedClient")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RevokePairedClient(ctx, hostID, clientID)
}

// RegisterPushDeviceJSON registers or updates a mobile push device on hostID from a
// JSON-encoded protocol.RegisterPushDeviceParams payload and returns the sanitized
// protocol.PushDeviceRecord JSON.
func (b *Bridge) RegisterPushDeviceJSON(hostID, paramsJSON string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RegisterPushDeviceJSON")
	var params protocol.RegisterPushDeviceParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return "", err
	}
	if strings.TrimSpace(params.Locale) == "" {
		params.Locale = b.Locale()
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	rec, err := b.pool.RegisterPushDevice(ctx, hostID, params)
	if err != nil {
		return "", err
	}
	return marshalJSONString(rec)
}

// UnregisterPushDevice removes a registered push device by deviceID on hostID.
func (b *Bridge) UnregisterPushDevice(hostID, deviceID string) (err error) {
	defer recoverErr(&err, "Bridge.UnregisterPushDevice")
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.UnregisterPushDevice(ctx, hostID, deviceID)
}

// PushStatusJSON queries hostID's remote push relay status and sanitized registered
// devices, returning a JSON-encoded protocol.PushStatusResult.
func (b *Bridge) PushStatusJSON(hostID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.PushStatusJSON")
	ctx, cancel := b.rpcContext()
	defer cancel()
	status, err := b.pool.GetPushStatus(ctx, hostID)
	if err != nil {
		return "", err
	}
	return marshalJSONString(status)
}

// ClassifyApprovalBoundaryJSON classifies a protocol.ApprovalRequest JSON against
// workspaceRoot using the shared protocol rule engine and returns `{"boundary":"..."}`.
func (b *Bridge) ClassifyApprovalBoundaryJSON(reqJSON, workspaceRoot string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ClassifyApprovalBoundaryJSON")
	var req protocol.ApprovalRequest
	if err := json.Unmarshal([]byte(reqJSON), &req); err != nil {
		return "", err
	}
	boundary := protocol.ClassifyApprovalBoundary(req, workspaceRoot)
	return marshalJSONString(map[string]string{"boundary": string(boundary)})
}

// OrderDiffFilesJSON orders a JSON array of protocol.DiffFileStat using protocol.OrderDiffFiles
// (`"smart"` or `"alpha"`) and returns a JSON array of protocol.OrderedDiffFile.
func (b *Bridge) OrderDiffFilesJSON(filesJSON, mode string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.OrderDiffFilesJSON")
	var files []protocol.DiffFileStat
	if err := json.Unmarshal([]byte(filesJSON), &files); err != nil {
		return "", err
	}
	ordered := protocol.OrderDiffFiles(files, mode)
	if ordered == nil {
		ordered = []protocol.OrderedDiffFile{}
	}
	return marshalJSONString(ordered)
}

// ParseUnifiedPatchJSON parses a unified diff string via protocol.ParseUnifiedPatch
// and returns a JSON array of protocol.ParsedDiffFile.
func (b *Bridge) ParseUnifiedPatchJSON(patch string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ParseUnifiedPatchJSON")
	parsed := protocol.ParseUnifiedPatch(patch)
	if parsed == nil {
		parsed = []protocol.ParsedDiffFile{}
	}
	return marshalJSONString(parsed)
}

// FormatSingleHunkPatchJSON unmarshals a protocol.ParsedDiffFile JSON object and formats
// the standalone unified diff patch for hunkIndex via protocol.FormatSingleHunkPatch,
// returning the raw unified patch string ready for ApplyHunk or RevertHunk.
func (b *Bridge) FormatSingleHunkPatchJSON(filePatchJSON string, hunkIndex int) (_ string, err error) {
	defer recoverErr(&err, "Bridge.FormatSingleHunkPatchJSON")
	var file protocol.ParsedDiffFile
	if err := json.Unmarshal([]byte(filePatchJSON), &file); err != nil {
		return "", err
	}
	patch, err := protocol.FormatSingleHunkPatch(file, hunkIndex)
	if err != nil {
		return "", err
	}
	return strings.ToValidUTF8(patch, "\uFFFD"), nil
}

// BuildInterleavedTimelineJSON reads sessionID's projected timeline, session metadata,
// and diff from the Bridge pool, runs client.BuildInterleavedTimeline, and
// returns the serialized JSON array of client.TimelineRenderItem.
func (b *Bridge) BuildInterleavedTimelineJSON(sessionID string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.BuildInterleavedTimelineJSON")
	items := b.pool.BuildInterleavedTimeline(sessionID)
	if items == nil {
		items = []client.TimelineRenderItem{}
	}
	return marshalJSONString(items)
}

// BuildAttentionBucketsJSON classifies active sessions in the current Bridge pool
// into prioritized AttentionBuckets JSON (needs_you, working, ready, settled).
func (b *Bridge) BuildAttentionBucketsJSON() (_ string, err error) {
	defer recoverErr(&err, "Bridge.BuildAttentionBucketsJSON")
	buckets := b.pool.BuildAttentionBuckets()
	return marshalJSONString(buckets)
}

// ValidateLinearMergeJSON validates linear merge commit-message guardrails and returns
// client.MergeValidationResult JSON containing valid, error_code, and default_title.
func (b *Bridge) ValidateLinearMergeJSON(strategy, commitMessage, projectName, sessionTitle string) (_ string, err error) {
	defer recoverErr(&err, "Bridge.ValidateLinearMergeJSON")
	res := client.ValidateLinearMerge(strategy, commitMessage, projectName, sessionTitle)
	return marshalJSONString(res)
}

// RankWorktreeFilesJSON unmarshals filesJSON and modifiedJSON arrays, ranks candidates
// via client.RankWorktreeFiles, and returns a JSON array of client.RankedFileCandidate.
func (b *Bridge) RankWorktreeFilesJSON(filesJSON, modifiedJSON, query string, limit int) (_ string, err error) {
	defer recoverErr(&err, "Bridge.RankWorktreeFilesJSON")
	var files []string
	if strings.TrimSpace(filesJSON) != "" {
		if err := json.Unmarshal([]byte(filesJSON), &files); err != nil {
			return "", err
		}
	}
	var modified []string
	if strings.TrimSpace(modifiedJSON) != "" {
		if err := json.Unmarshal([]byte(modifiedJSON), &modified); err != nil {
			return "", err
		}
	}
	ranked := client.RankWorktreeFiles(files, modified, query, limit)
	if ranked == nil {
		ranked = []client.RankedFileCandidate{}
	}
	return marshalJSONString(ranked)
}

// WindowPlanStepsJSON unmarshals a protocol.PlanStep JSON array and returns the compact
// centered window JSON produced by client.WindowPlanSteps.
func (b *Bridge) WindowPlanStepsJSON(stepsJSON string, maxUnwindowed, windowSize int) (_ string, err error) {
	defer recoverErr(&err, "Bridge.WindowPlanStepsJSON")
	var steps []protocol.PlanStep
	if strings.TrimSpace(stepsJSON) != "" {
		if err := json.Unmarshal([]byte(stepsJSON), &steps); err != nil {
			return "", err
		}
	}
	windowed := client.WindowPlanSteps(steps, maxUnwindowed, windowSize)
	if windowed == nil {
		windowed = []protocol.PlanStep{}
	}
	return marshalJSONString(windowed)
}

// ComputeLiveActivityStateJSON computes the unified iOS ActivityKit / Android Live Updates
// snapshot JSON from the current Bridge pool.
func (b *Bridge) ComputeLiveActivityStateJSON() (_ string, err error) {
	defer recoverErr(&err, "Bridge.ComputeLiveActivityStateJSON")
	state := b.pool.ComputeLiveActivityState()
	return marshalJSONString(state)
}

// RespondApproval submits an approval decision ("approve_once", "approve_session", or "deny").
func (b *Bridge) RespondApproval(hostID, sessionID, approvalID, decision, note string) (err error) {
	defer recoverErr(&err, "Bridge.RespondApproval")
	dec := protocol.ApprovalDecision(strings.TrimSpace(decision))
	switch dec {
	case protocol.DecisionApproveOnce, protocol.DecisionApproveSession, protocol.DecisionDeny:
	default:
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid approval decision",
			map[string]any{"decision": decision},
		)
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RespondApproval(ctx, hostID, protocol.RespondApprovalParams{
		ApprovalID: approvalID,
		SessionID:  sessionID,
		Decision:   dec,
		Note:       note,
	})
}

// RespondQuestionJSON submits structured answers JSON (`[]protocol.QuestionAnswer`)
// or cancellation to a pending interactive question prompt on hostID.
func (b *Bridge) RespondQuestionJSON(hostID, sessionID, approvalID, answersJSON string, cancelled bool) (err error) {
	defer recoverErr(&err, "Bridge.RespondQuestionJSON")
	var answers []protocol.QuestionAnswer
	if !cancelled && strings.TrimSpace(answersJSON) != "" {
		if err := json.Unmarshal([]byte(answersJSON), &answers); err != nil {
			return err
		}
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RespondQuestion(ctx, hostID, sessionID, approvalID, answers, cancelled)
}

// Close shuts down active host connections, PTY streams, and the snapshot coalescer held by Bridge.
func (b *Bridge) Close() (err error) {
	defer recoverErr(&err, "Bridge.Close")
	_ = b.closeAllPTYs()
	b.closeAppUpdateDownload()
	b.cancel()
	if b.unsubPool != nil {
		b.unsubPool()
	}
	err = b.pool.Close()
	for _, st := range b.pool.Hosts() {
		_ = b.pool.RemoveHost(st.Host.ID)
	}
	b.mu.Lock()
	b.listener = nil
	b.phaseListener = nil
	b.tokenListener = nil
	b.syncListener = nil
	b.ptyListener = nil
	clear(b.lastPhaseByHost)
	clear(b.syncingHosts)
	b.mu.Unlock()
	b.coalescer.SetListener(nil)
	b.coalescer.Close()
	return err
}

func recoverErr(errp *error, where string) {
	if r := recover(); r != nil {
		if errp != nil {
			*errp = protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				fmt.Sprintf("mobile: panic in %s: %v", where, r),
				nil,
			)
		}
	}
}

func recoverSilent(where string) {
	_ = where
	_ = recover()
}

func callRecoverSilent(where string, fn func()) {
	defer recoverSilent(where)
	fn()
}

func (b *Bridge) rpcContext() (context.Context, context.CancelFunc) {
	return b.rpcContextWithTimeout(defaultMobileRPCTimeout)
}

func (b *Bridge) rpcContextWithTimeout(timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = defaultMobileRPCTimeout
	}
	return context.WithTimeout(b.ctx, timeout)
}

func marshalJSONString(v any) (string, error) {
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(out) {
		return strings.ToValidUTF8(string(out), "\uFFFD"), nil
	}
	return string(out), nil
}

func (b *Bridge) handlePoolEvent(hostID string, env protocol.EventEnvelope) {
	defer recoverSilent("Bridge.handlePoolEvent")
	b.mu.RLock()
	isSyncing := b.syncingHosts[hostID]
	listener := b.listener
	b.mu.RUnlock()

	// Suppress per-event snapshot flushes during bulk syncing_seq replay; the
	// transition to PhaseLive triggers a single immediate snapshot flush.
	if !isSyncing {
		b.coalescer.OnEventForHost(hostID, env.Type)
	}
	if listener == nil || !b.eventStreamEnabled.Load() {
		return
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return
	}
	listener.OnEventJSON(hostID, int64(env.Seq), string(raw))
}

func (b *Bridge) handleTokenIssued(hostID, accessToken string) {
	defer recoverSilent("Bridge.handleTokenIssued")
	b.mu.RLock()
	tokenListener := b.tokenListener
	b.mu.RUnlock()
	if tokenListener != nil && strings.TrimSpace(accessToken) != "" {
		tokenListener.OnTokenIssued(hostID, accessToken)
	}
}

func (b *Bridge) handlePoolPhase(st client.HostState) {
	defer recoverSilent("Bridge.handlePoolPhase")

	b.mu.Lock()
	prevPhase, hadPrev := b.lastPhaseByHost[st.Host.ID]
	b.lastPhaseByHost[st.Host.ID] = st.Phase
	if st.Phase == client.PhaseSyncingSeq {
		b.syncingHosts[st.Host.ID] = true
	} else {
		delete(b.syncingHosts, st.Host.ID)
	}
	listener := b.listener
	phaseListener := b.phaseListener
	syncListener := b.syncListener
	b.mu.Unlock()

	// Only trigger an immediate SnapshotListener refresh when the connection phase
	// actually transitions (e.g. syncing_seq -> live), NOT on every intermediate
	// syncing_seq progress tick (SyncProgressListener delivers progress cheaply).
	if !hadPrev || st.Phase != prevPhase {
		b.coalescer.OnPhaseChangeForHost(st.Host.ID)
	} else if st.Phase == client.PhaseSyncingSeq {
		b.coalescer.SuppressNextPoolUpdateForHost(st.Host.ID)
	}

	if listener == nil && phaseListener == nil && syncListener == nil {
		return
	}

	modeStr := string(st.ActiveMode)
	if modeStr == "" {
		modeStr = string(st.Host.Mode)
	}
	connected := st.Phase == client.PhaseLive
	errCode := ""
	errArgsJSON := ""
	if st.LastError != nil {
		errCode = string(st.LastError.ErrorCode)
		if len(st.LastError.Args) > 0 {
			if raw, err := json.Marshal(st.LastError.Args); err == nil {
				errArgsJSON = string(raw)
			}
		}
	}

	if phaseListener != nil {
		callRecoverSilent("PhaseEventListener.OnConnectionPhase", func() {
			phaseListener.OnConnectionPhase(st.Host.ID, modeStr, string(st.Phase), connected, errCode, errArgsJSON)
		})
	}
	if syncListener != nil && (st.Phase == client.PhaseSyncingSeq || st.Phase == client.PhaseLive) {
		callRecoverSilent("SyncProgressListener.OnSyncProgress", func() {
			syncListener.OnSyncProgress(st.Host.ID, int64(st.SyncLocalSeq), int64(st.SyncTargetSeq))
		})
	}
	if listener != nil && (st.Phase == client.PhaseLive || st.Phase == client.PhaseDisconnected) {
		callRecoverSilent("EventListener.OnConnectionState", func() {
			listener.OnConnectionState(st.Host.ID, modeStr, connected, errCode)
		})
	}
}
