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

// OpenProjectJSON opens or registers a repository root path on hostID and returns
// the serialized protocol.Project JSON.
func (b *Bridge) OpenProjectJSON(hostID, rootPath string) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	proj, err := b.pool.OpenProject(ctx, hostID, rootPath, "")
	if err != nil {
		return "", err
	}
	return marshalJSONString(proj)
}

// ListWorktreesJSON returns a JSON array of protocol.WorktreeInfo records belonging
// to projectID on hostID.
func (b *Bridge) ListWorktreesJSON(hostID, projectID string) (string, error) {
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
func (b *Bridge) CreateWorktreeJSON(hostID, projectID, branch, baseBranch string) (string, error) {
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
func (b *Bridge) DiffWorktreeJSON(hostID, worktreeID string) (string, error) {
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
func (b *Bridge) MergeWorktreeJSON(hostID, projectID, worktreeID, sourceBranch, targetBranch, strategy, commitMessage string) (string, error) {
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
func (b *Bridge) RemoveWorktree(hostID, projectID, worktreeID string, force bool) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.RemoveWorktree(ctx, hostID, projectID, worktreeID, force)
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

// CreateSessionJSON creates a new orchestrated agent session on hostID (optionally
// creating an isolated worktree when createWorktree is true) and returns protocol.Session JSON.
func (b *Bridge) CreateSessionJSON(hostID, projectID, worktreeID, title, harness, model, accessMode string, createWorktree bool) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.CreateSession(ctx, hostID, protocol.CreateSessionParams{
		ProjectID:      projectID,
		WorktreeID:     worktreeID,
		CreateWorktree: createWorktree,
		Title:          title,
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
func (b *Bridge) SetSessionHarnessJSON(hostID, sessionID, harness, model string) (string, error) {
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
func (b *Bridge) MoveSessionWorktreeJSON(hostID, sessionID, worktreeID, branch, baseBranch string, createWorktree bool) (string, error) {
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
func (b *Bridge) PreviewSessionHandoffJSON(hostID, sessionID, targetHarness string) (string, error) {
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
func (b *Bridge) RenameSessionJSON(hostID, sessionID, title string) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	sess, err := b.pool.RenameSession(ctx, hostID, sessionID, title)
	if err != nil {
		return "", err
	}
	return marshalJSONString(sess)
}

// ArchiveSession archives or unarchives sessionID on hostID.
func (b *Bridge) ArchiveSession(hostID, sessionID string, archived bool) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.ArchiveSession(ctx, hostID, sessionID, archived)
}

// SetSessionModel switches the active model for sessionID on hostID.
func (b *Bridge) SetSessionModel(hostID, sessionID, model string) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SetSessionModel(ctx, hostID, sessionID, model)
}

// SetSessionAccessMode updates the autonomy AccessMode for sessionID on hostID.
func (b *Bridge) SetSessionAccessMode(hostID, sessionID, mode string) error {
	ctx, cancel := b.rpcContext()
	defer cancel()
	return b.pool.SetSessionAccessMode(ctx, hostID, sessionID, protocol.AccessMode(strings.TrimSpace(mode)))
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

// SubmitAnnotationsJSON unmarshals a protocol.SubmitAnnotationsParams JSON payload
// and submits inline Diff review annotations back into the session on hostID.
func (b *Bridge) SubmitAnnotationsJSON(hostID, paramsJSON string) error {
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
func (b *Bridge) ListMemoriesJSON(hostID, projectID, sessionID, scope string) (string, error) {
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
func (b *Bridge) UpsertMemoryJSON(hostID, paramsJSON string) error {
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
func (b *Bridge) GetPeerPolicyJSON(hostID, projectID string) (string, error) {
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
func (b *Bridge) SetPeerPolicyJSON(hostID, paramsJSON string) error {
	var params protocol.PeerPolicySetParams
	if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
		return err
	}
	ctx, cancel := b.rpcContext()
	defer cancel()
	_, err := b.pool.SetPeerPolicy(ctx, hostID, params)
	return err
}

// ListPeersJSON fetches the protocol.PeerListResult JSON (sibling peer presences,
// detected file overlaps, active claims, and policy) for projectID on hostID.
func (b *Bridge) ListPeersJSON(hostID, projectID string) (string, error) {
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
func (b *Bridge) ListPeerMessagesJSON(hostID, sessionID string, limit int) (string, error) {
	ctx, cancel := b.rpcContext()
	defer cancel()
	res, err := b.pool.ListPeerMessages(ctx, hostID, protocol.PeerMessagesParams{
		SessionID: sessionID,
		Limit:     limit,
	})
	if err != nil {
		return "", err
	}
	if res.Messages == nil {
		res.Messages = []protocol.PeerMessage{}
	}
	return marshalJSONString(res)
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
