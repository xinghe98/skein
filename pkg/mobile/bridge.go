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
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultMobileRPCTimeout = 30 * time.Second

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
	mu            sync.RWMutex
	locale        string
	listener      EventListener
	phaseListener PhaseEventListener
	tokenListener TokenListener
	syncListener  SyncProgressListener
	pool          *client.Pool
	ctx           context.Context
	cancel        context.CancelFunc
}

// NewBridge creates a new mobile client Bridge with the given EventListener.
func NewBridge(listener EventListener) *Bridge {
	ctx, cancel := context.WithCancel(context.Background())
	b := &Bridge{
		locale:   "en-US",
		listener: listener,
		ctx:      ctx,
		cancel:   cancel,
	}
	b.pool = client.NewPool(client.PoolOptions{
		ClientName:     "skein-mobile",
		ClientPlatform: "mobile",
		OnEvent:        b.handlePoolEvent,
		OnPhaseChange:  b.handlePoolPhase,
		OnTokenIssued:  b.handleTokenIssued,
	})
	return b
}

// SetPhaseListener installs or clears an optional PhaseEventListener on Bridge.
func (b *Bridge) SetPhaseListener(listener PhaseEventListener) {
	b.mu.Lock()
	b.phaseListener = listener
	b.mu.Unlock()
}

// SetTokenListener installs or clears an optional TokenListener on Bridge.
func (b *Bridge) SetTokenListener(listener TokenListener) {
	b.mu.Lock()
	b.tokenListener = listener
	b.mu.Unlock()
}

// SetSyncProgressListener installs or clears an optional SyncProgressListener on Bridge.
func (b *Bridge) SetSyncProgressListener(listener SyncProgressListener) {
	b.mu.Lock()
	b.syncListener = listener
	b.mu.Unlock()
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

	host, err := b.pool.RegisterPairingBundle(bundle)
	if err != nil {
		return "", err
	}

	b.mu.RLock()
	listener := b.listener
	phaseListener := b.phaseListener
	b.mu.RUnlock()

	if phaseListener != nil {
		phaseListener.OnConnectionPhase(host.ID, string(host.Mode), string(client.PhaseDisconnected), false, "", "")
	}
	if listener != nil {
		listener.OnConnectionState(host.ID, string(host.Mode), false, "")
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
func (b *Bridge) ParsePairingPreviewJSON(pairingBundleJSON string) (string, error) {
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
	if hostName == "" || (wssURL == "" && bundle.Relay == nil) {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"mobile: pairing bundle requires wss_url or relay endpoint",
			nil,
		)
	}

	var relayURL, relayRouteID string
	if bundle.Relay != nil {
		relayURL = strings.TrimSpace(bundle.Relay.RelayURL)
		relayRouteID = strings.TrimSpace(bundle.Relay.RouteID)
	}
	hasRelayFallback := bundle.Relay != nil && (relayURL != "" || relayRouteID != "")
	if wssURL == "" && !hasRelayFallback {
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
	return b.pool.PendingOneTimeCode(hostID)
}

// PendingPairingExpiresAtUnixMs returns the UTC expiration timestamp in Unix milliseconds
// for the pending pairing code of hostID, or 0 if unset.
func (b *Bridge) PendingPairingExpiresAtUnixMs(hostID string) int64 {
	exp := b.pool.PendingPairingExpiresAt(hostID)
	if exp.IsZero() {
		return 0
	}
	return exp.UnixMilli()
}

// AddLocalOrSSHHostJSON registers a HostInfo JSON payload (e.g. local loopback, SSH tunnel,
// direct WSS, or E2EE Relay) together with its bearer token in the underlying Pool.
func (b *Bridge) AddLocalOrSSHHostJSON(hostJSON string, token string) error {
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

// ConnectHost connects hostID through the underlying Pool (handling pairing code exchange,
// direct WSS -> E2EE Relay fallback with security gates, and after_seq catch-up).
func (b *Bridge) ConnectHost(hostID string) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.ConnectHost(ctx, hostID)
}

// DisconnectHost closes the active connection for hostID without removing its registration.
func (b *Bridge) DisconnectHost(hostID string) error {
	return b.pool.DisconnectHost(hostID)
}

// RemoveHost disconnects and removes hostID from the bridge pool.
func (b *Bridge) RemoveHost(hostID string) error {
	return b.pool.RemoveHost(hostID)
}

// HostStateJSON returns the serialized client.HostState JSON for hostID.
func (b *Bridge) HostStateJSON(hostID string) (string, error) {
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
func (b *Bridge) ListHostsJSON() (string, error) {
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
func (b *Bridge) ListProjectsJSON(hostID string) (string, error) {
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

// ListSessionsJSON returns a JSON array of protocol.Session records on hostID.
func (b *Bridge) ListSessionsJSON(hostID, projectID string) (string, error) {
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

// GetSessionDigestJSON fetches the compact protocol.SessionDigest JSON for sessionID.
func (b *Bridge) GetSessionDigestJSON(hostID, sessionID string) (string, error) {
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
	return b.pool.IsSyncing(hostID)
}

// SnapshotJSON returns the serialized immutable StateSnapshot JSON across all hosts and sessions.
func (b *Bridge) SnapshotJSON() (string, error) {
	snap := b.pool.Snapshot()
	out, err := json.Marshal(snap)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ListApprovalsJSON returns a JSON array of pending protocol.ApprovalRequest records
// on hostID (optionally filtered by sessionID).
func (b *Bridge) ListApprovalsJSON(hostID, sessionID string) (string, error) {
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
func (b *Bridge) AllApprovalsJSON() (string, error) {
	list := b.pool.Snapshot().AllApprovals()
	if list == nil {
		list = []protocol.ApprovalRequest{}
	}
	return marshalJSONString(list)
}

// StartTurn starts a user turn on sessionID with optimistic client_msg_id reconciliation.
func (b *Bridge) StartTurn(hostID, sessionID, prompt, clientMsgID string) error {
	_, err := b.StartTurnWithID(hostID, sessionID, prompt, clientMsgID)
	return err
}

// StartTurnWithID starts a user turn and returns the resolved client_msg_id used for optimistic tracking.
func (b *Bridge) StartTurnWithID(hostID, sessionID, prompt, clientMsgID string) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
		SessionID: sessionID,
		Prompt:    prompt,
	}, clientMsgID)
}

// SteerTurn injects mid-turn steering guidance on sessionID with optimistic client_msg_id reconciliation.
func (b *Bridge) SteerTurn(hostID, sessionID, turnID, instruction, clientMsgID string) error {
	_, err := b.SteerTurnWithID(hostID, sessionID, turnID, instruction, clientMsgID)
	return err
}

// SteerTurnWithID injects mid-turn steering guidance and returns the resolved client_msg_id.
func (b *Bridge) SteerTurnWithID(hostID, sessionID, turnID, instruction, clientMsgID string) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SteerTurn(ctx, hostID, protocol.SteerTurnParams{
		SessionID:   sessionID,
		TurnID:      turnID,
		Instruction: instruction,
	}, clientMsgID)
}

// RetryOptimistic re-sends an unconfirmed or failed optimistic message using its original client_msg_id.
func (b *Bridge) RetryOptimistic(clientMsgID string) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RetryOptimistic(ctx, clientMsgID)
}

// DismissOptimistic removes a failed or unconfirmed optimistic message from projected timeline state.
func (b *Bridge) DismissOptimistic(clientMsgID string) bool {
	return b.pool.DismissOptimistic(clientMsgID)
}

// CancelTurn cancels an active turn on sessionID.
func (b *Bridge) CancelTurn(hostID, sessionID, turnID string) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.CancelTurn(ctx, hostID, sessionID, turnID)
}

// RespondApproval submits an approval decision ("approve_once", "approve_session", or "deny").
func (b *Bridge) RespondApproval(hostID, sessionID, approvalID, decision, note string) error {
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

// Close shuts down active host connections held by Bridge.
func (b *Bridge) Close() error {
	b.cancel()
	err := b.pool.Close()
	for _, st := range b.pool.Hosts() {
		_ = b.pool.RemoveHost(st.Host.ID)
	}
	return err
}

func (b *Bridge) rpcContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(b.ctx, defaultMobileRPCTimeout)
}

func marshalJSONString(v any) (string, error) {
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (b *Bridge) handlePoolEvent(hostID string, env protocol.EventEnvelope) {
	b.mu.RLock()
	listener := b.listener
	b.mu.RUnlock()
	if listener == nil {
		return
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return
	}
	listener.OnEventJSON(hostID, int64(env.Seq), string(raw))
}

func (b *Bridge) handleTokenIssued(hostID, accessToken string) {
	b.mu.RLock()
	tokenListener := b.tokenListener
	b.mu.RUnlock()
	if tokenListener != nil && strings.TrimSpace(accessToken) != "" {
		tokenListener.OnTokenIssued(hostID, accessToken)
	}
}

func (b *Bridge) handlePoolPhase(st client.HostState) {
	b.mu.RLock()
	listener := b.listener
	phaseListener := b.phaseListener
	syncListener := b.syncListener
	b.mu.RUnlock()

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
		phaseListener.OnConnectionPhase(st.Host.ID, modeStr, string(st.Phase), connected, errCode, errArgsJSON)
	}
	if syncListener != nil && (st.Phase == client.PhaseSyncingSeq || st.Phase == client.PhaseLive) {
		syncListener.OnSyncProgress(st.Host.ID, int64(st.SyncLocalSeq), int64(st.SyncTargetSeq))
	}
	if listener != nil && (st.Phase == client.PhaseLive || st.Phase == client.PhaseDisconnected) {
		listener.OnConnectionState(st.Host.ID, modeStr, connected, errCode)
	}
}
