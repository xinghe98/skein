package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Pairing management extension methods for desktop Remote Hosts / Pairing UI.
const (
	MethodAuthPairInvite    = "auth.pair_invite"
	MethodAuthPairedList    = "auth.paired_list"
	MethodAuthPairedRevoke  = "auth.paired_revoke"
	MethodAuthPairedClients = "auth.paired_clients"
	MethodAuthRevokeClient  = "auth.revoke_client"
)

// ProjectOpenParams opens or refreshes a local folder, Git repository, or remote Git URL on skeind.
type ProjectOpenParams struct {
	Path     string `json:"path"`
	RootPath string `json:"root_path,omitempty"`
	Name     string `json:"name,omitempty"`
}

// ProjectOpenResult embeds protocol.Project for direct unmarshaling compatibility
// while also returning the discovered Git worktrees and, when a brand-new project
// is prepended to the top of the project list, the updated ordered project slice.
type ProjectOpenResult struct {
	protocol.Project
	Worktrees []protocol.WorktreeInfo `json:"worktrees"`
	Projects  []protocol.Project      `json:"projects,omitempty"`
}

// ProjectIDParams identifies a target project.
type ProjectIDParams struct {
	ProjectID string `json:"project_id"`
}

// WorktreeCreateParams creates or checks out an isolated Git worktree.
type WorktreeCreateParams struct {
	ProjectID   string `json:"project_id"`
	WorktreeDir string `json:"worktree_dir,omitempty"`
	Path        string `json:"path,omitempty"`
	Name        string `json:"name,omitempty"`
	Branch      string `json:"branch"`
	BaseRef     string `json:"base_ref,omitempty"`
	BaseBranch  string `json:"base_branch,omitempty"`
}

// WorktreeDiffParams requests unified patch diff statistics for a worktree.
type WorktreeDiffParams struct {
	WorktreeID string `json:"worktree_id,omitempty"`
	Path       string `json:"path,omitempty"`
}

// WorktreeHunkParams applies or reverts a single unified patch hunk.
type WorktreeHunkParams struct {
	WorktreeID string `json:"worktree_id,omitempty"`
	Path       string `json:"path,omitempty"`
	Patch      string `json:"patch"`
}

// WorktreeMergeParams linearly merges a feature branch into a target branch.
type WorktreeMergeParams struct {
	ProjectID     string `json:"project_id,omitempty"`
	WorktreeID    string `json:"worktree_id,omitempty"`
	SourceBranch  string `json:"source_branch,omitempty"`
	TargetBranch  string `json:"target_branch,omitempty"`
	Strategy      string `json:"strategy"`
	CommitMessage string `json:"commit_message,omitempty"`
}

// WorktreeRemoveParams removes a linked Git worktree (closing bound sessions and PTYs first).
type WorktreeRemoveParams struct {
	ProjectID    string `json:"project_id,omitempty"`
	WorktreeID   string `json:"worktree_id,omitempty"`
	Path         string `json:"path,omitempty"`
	DeleteBranch bool   `json:"delete_branch,omitempty"`
}

// SessionListParams lists sessions optionally scoped to ProjectID.
type SessionListParams struct {
	ProjectID       string `json:"project_id,omitempty"`
	IncludeArchived bool   `json:"include_archived,omitempty"`
}

// SessionIDParams identifies a target session.
type SessionIDParams struct {
	SessionID string `json:"session_id"`
}

// SessionRenameParams renames an existing session.
type SessionRenameParams struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
}

// SessionArchiveParams archives or unarchives a session (Archived defaults to true when nil).
type SessionArchiveParams struct {
	SessionID string `json:"session_id"`
	Archived  *bool  `json:"archived,omitempty"`
}

// SessionSetModelParams switches the model and/or reasoning effort on a session.
type SessionSetModelParams struct {
	SessionID       string `json:"session_id"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// SessionSetAccessModeParams updates tool autonomy policy on a session.
type SessionSetAccessModeParams struct {
	SessionID  string              `json:"session_id"`
	AccessMode protocol.AccessMode `json:"access_mode"`
}

// StartTurnRPCParams extends protocol.StartTurnParams with optimistic deduplication ID.
type StartTurnRPCParams struct {
	protocol.StartTurnParams
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// StartTurnRPCResult confirms turn creation.
type StartTurnRPCResult struct {
	TurnID      string `json:"turn_id"`
	SessionID   string `json:"session_id"`
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// SteerTurnRPCParams extends protocol.SteerTurnParams with optimistic deduplication ID.
type SteerTurnRPCParams struct {
	protocol.SteerTurnParams
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// SteerTurnRPCResult confirms mid-turn steering.
type SteerTurnRPCResult struct {
	TurnID      string `json:"turn_id"`
	SessionID   string `json:"session_id"`
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// CancelTurnParams cancels an active turn.
type CancelTurnParams struct {
	SessionID string `json:"session_id"`
	TurnID    string `json:"turn_id,omitempty"`
}

// SubmitAnnotationsRPCParams extends protocol.SubmitAnnotationsParams with client_msg_id.
type SubmitAnnotationsRPCParams struct {
	protocol.SubmitAnnotationsParams
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// SubmitAnnotationsRPCResult reports whether inline annotations steered an active turn, started a new turn, or were queued.
type SubmitAnnotationsRPCResult struct {
	TurnID    string `json:"turn_id"`
	SessionID string `json:"session_id"`
	Mode      string `json:"mode"` // "steered" | "started" | "queued"
}

// ApprovalListParams lists pending approval requests optionally scoped to SessionID.
type ApprovalListParams struct {
	SessionID string `json:"session_id,omitempty"`
}

// SubscribeEventsResult confirms event subscription on the active stream.
type SubscribeEventsResult struct {
	Subscribed bool   `json:"subscribed"`
	CurrentSeq uint64 `json:"current_seq"`
}

// PTYCloseParams closes an active PTY session.
type PTYCloseParams struct {
	PTYID string `json:"pty_id"`
}

// PairedRevokeParams revokes a paired remote client credential.
type PairedRevokeParams struct {
	ClientID string `json:"client_id,omitempty"`
	ID       string `json:"id,omitempty"`
}

type authRole uint8

const (
	authRoleNone authRole = iota
	authRoleAdmin
	authRolePeer
)

type authPrincipal struct {
	role           authRole
	sessionID      string
	projectID      string
	token          string
	pairedClientID string
}

func (p authPrincipal) isAuthenticated() bool { return p.role != authRoleNone }
func (p authPrincipal) isAdmin() bool         { return p.role == authRoleAdmin }
func (p authPrincipal) isPeer() bool          { return p.role == authRolePeer }

func (p authPrincipal) peerCaller() PeerCaller {
	return PeerCaller{
		IsAdmin:   p.role == authRoleAdmin,
		SessionID: p.sessionID,
		ProjectID: p.projectID,
	}
}

type rpcConn struct {
	srv    *Server
	stream transport.Stream

	writeMu sync.Mutex

	authMu    sync.RWMutex
	principal authPrincipal

	subMu       sync.Mutex
	subCancel   func()
	subDone     chan struct{}
	lastSentSeq uint64
}

func newRPCConn(srv *Server, stream transport.Stream, initial authPrincipal) *rpcConn {
	return &rpcConn{
		srv:       srv,
		stream:    stream,
		principal: initial,
	}
}

func (c *rpcConn) getPrincipal() authPrincipal {
	c.authMu.RLock()
	p := c.principal
	c.authMu.RUnlock()
	return p
}

func (c *rpcConn) setPrincipal(p authPrincipal) {
	c.authMu.Lock()
	c.principal = p
	c.authMu.Unlock()
}

func (c *rpcConn) isAuthenticated() bool {
	return c.getPrincipal().isAuthenticated()
}

func (c *rpcConn) isAdmin() bool {
	return c.getPrincipal().isAdmin()
}

func (c *rpcConn) isPeer() bool {
	return c.getPrincipal().isPeer()
}

func isPeerAllowedMethod(method string) bool {
	switch method {
	case protocol.MethodDaemonPing,
		protocol.MethodAuthHandshake,
		protocol.MethodPeerList,
		protocol.MethodPeerDigest,
		protocol.MethodPeerDiff,
		protocol.MethodPeerSend,
		protocol.MethodPeerMessages,
		protocol.MethodPeerWait,
		protocol.MethodPeerWatch,
		protocol.MethodPeerClaim,
		protocol.MethodPeerHarnesses,
		protocol.MethodPeerRoles,
		protocol.MethodPeerSpawn,
		protocol.MethodPeerPolicyGet:
		return true
	default:
		return false
	}
}

// defaultDaemonHeartbeatInterval controls how often skeind emits daemon.heartbeat
// notifications on authenticated remote (WSS / Relay) RPC streams.
var defaultDaemonHeartbeatInterval = 25 * time.Second

func (c *rpcConn) writeRaw(ctx context.Context, frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	writeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.stream.WriteFrame(writeCtx, frame)
}

func (c *rpcConn) writeResponse(ctx context.Context, resp *protocol.Response) error {
	raw, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return c.writeRaw(ctx, raw)
}

func (c *rpcConn) closeSubscription() {
	c.subMu.Lock()
	cancel := c.subCancel
	done := c.subDone
	c.subCancel = nil
	c.subDone = nil
	c.subMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

const maxLiveDrainBatch = 64

// sortLiveEventBatch orders seq > 0 events in ascending Seq order in-place among
// the seq > 0 slots while keeping seq == 0 ephemeral events in their original
// positions and preserving arrival order for equal seq values.
func sortLiveEventBatch(batch []protocol.EventEnvelope) {
	if len(batch) <= 1 {
		return
	}
	var prevSeq uint64
	outOfOrder := false
	var idxBuf [maxLiveDrainBatch]int
	pos := idxBuf[:0]
	if len(batch) > len(idxBuf) {
		pos = make([]int, 0, len(batch))
	}
	for i := range batch {
		if seq := batch[i].Seq; seq > 0 {
			if seq < prevSeq {
				outOfOrder = true
			}
			prevSeq = seq
			pos = append(pos, i)
		}
	}
	if !outOfOrder || len(pos) <= 1 {
		return
	}
	for k := 1; k < len(pos); k++ {
		cur := batch[pos[k]]
		j := k
		for j > 0 && batch[pos[j-1]].Seq > cur.Seq {
			batch[pos[j]] = batch[pos[j-1]]
			j--
		}
		batch[pos[j]] = cur
	}
}

func (c *rpcConn) subscribeEvents(ctx context.Context, params protocol.SubscribeEventsParams) (SubscribeEventsResult, error) {
	c.closeSubscription()

	sub, cancel := c.srv.hub.Subscribe(params.SessionIDs)
	lastDropped := sub.Dropped()
	curSeq := c.srv.store.CurrentSeq()
	done := make(chan struct{})

	c.subMu.Lock()
	c.subCancel = cancel
	c.subDone = done
	prevLastSentSeq := c.lastSentSeq
	if params.AfterSeq > c.lastSentSeq {
		c.lastSentSeq = params.AfterSeq
	}
	c.subMu.Unlock()

	// Catch up any gap (AfterSeq, curSeq] when caller specified a positive AfterSeq cursor,
	// then seamlessly transition to live EventHub delivery without duplicates or gaps.
	var backlog []protocol.EventEnvelope
	if params.AfterSeq > 0 && params.AfterSeq < curSeq {
		sessionFilter := buildSessionFilter(params.SessionIDs)
		after := params.AfterSeq
		for {
			page, err := c.srv.store.ReplayEvents(ctx, protocol.ReplayEventsParams{
				AfterSeq: after,
				Limit:    500,
			})
			if err != nil {
				cancel()
				close(done)
				return SubscribeEventsResult{}, err
			}
			reachedCurSeq := false
			for _, ev := range page.Events {
				if ev.Seq > curSeq {
					reachedCurSeq = true
					break
				}
				if len(sessionFilter) > 0 {
					if _, ok := sessionFilter[ev.SessionID]; !ok {
						after = ev.Seq
						continue
					}
				}
				backlog = append(backlog, ev)
				after = ev.Seq
			}
			if reachedCurSeq || !page.HasMore || len(page.Events) == 0 || after >= curSeq {
				break
			}
		}
	}

	backlogCutoff := prevLastSentSeq
	liveFloor := max(prevLastSentSeq, params.AfterSeq)
	if (params.AfterSeq > 0 && params.AfterSeq < curSeq) || len(backlog) > 0 {
		if curSeq > liveFloor {
			liveFloor = curSeq
		}
		for _, ev := range backlog {
			if ev.Seq > liveFloor {
				liveFloor = ev.Seq
			}
		}
	}

	go func() {
		defer close(done)
		writeEnv := func(env protocol.EventEnvelope) bool {
			if env.Seq > 0 {
				c.subMu.Lock()
				if env.Seq > c.lastSentSeq {
					c.lastSentSeq = env.Seq
				}
				c.subMu.Unlock()
			}

			notif, err := protocol.NewNotification(protocol.NotifyEvent, env)
			if err != nil {
				return true
			}
			raw, err := json.Marshal(notif)
			if err != nil {
				return true
			}
			if err := c.writeRaw(ctx, raw); err != nil {
				_ = c.stream.Close()
				return false
			}
			return true
		}

		writeDroppedHeartbeat := func() bool {
			notif, err := protocol.NewNotification(protocol.NotifyHeartbeat, map[string]any{
				"ts":          time.Now().UTC(),
				"current_seq": c.srv.store.CurrentSeq(),
				"reason":      "dropped",
			})
			if err != nil {
				return true
			}
			raw, err := json.Marshal(notif)
			if err != nil {
				return true
			}
			if err := c.writeRaw(ctx, raw); err != nil {
				_ = c.stream.Close()
				return false
			}
			return true
		}

		for _, ev := range backlog {
			if ev.Seq > 0 && ev.Seq <= backlogCutoff {
				continue
			}
			if !writeEnv(ev) {
				return
			}
		}
		// Live EventHub events may arrive slightly out of commit seq order across
		// concurrent sessions. Drain currently-ready queued events into a bounded
		// batch and sort seq > 0 entries into ascending Seq order (preserving
		// seq == 0 positions and equal-seq arrival order) before writing each
		// EventEnvelope individually. Only suppress events already covered by
		// <= liveFloor so out-of-order live events > liveFloor are never silently dropped.
		// When EventHub sheds events on a slow subscriber and the bounded channel
		// subsequently drains, emit a daemon.heartbeat carrying current_seq and
		// reason="dropped" so the client immediately backfills any dropped tail
		// rather than waiting for the next periodic heartbeat or future event.
		ch := sub.Events()
		batch := make([]protocol.EventEnvelope, 0, maxLiveDrainBatch)
		for {
			env, ok := <-ch
			if !ok {
				return
			}
			batch = append(batch[:0], env)
			closed := false
		drain:
			for len(batch) < maxLiveDrainBatch {
				select {
				case next, ok := <-ch:
					if !ok {
						closed = true
						break drain
					}
					batch = append(batch, next)
				default:
					break drain
				}
			}
			if len(batch) > 1 {
				sortLiveEventBatch(batch)
			}
			for _, item := range batch {
				if item.Seq > 0 && item.Seq <= liveFloor {
					continue
				}
				if !writeEnv(item) {
					return
				}
			}
			clear(batch)
			if len(ch) == 0 {
				if curDropped := sub.Dropped(); curDropped > lastDropped {
					lastDropped = curDropped
					if !writeDroppedHeartbeat() {
						return
					}
				}
			}
			if closed {
				return
			}
		}
	}()

	return SubscribeEventsResult{
		Subscribed: true,
		CurrentSeq: curSeq,
	}, nil
}

func (s *Server) serveRPCStream(parentCtx context.Context, stream transport.Stream, prePrincipal authPrincipal) {
	connCtx, cancelConn := context.WithCancel(parentCtx)
	defer cancelConn()

	conn := newRPCConn(s, stream, prePrincipal)
	s.registerConn(conn)
	defer func() {
		conn.closeSubscription()
		s.unregisterConn(conn)
	}()

	var reqWG sync.WaitGroup
	defer reqWG.Wait()

	if mode := stream.Mode(); (mode == protocol.TransportWSS || mode == protocol.TransportRelay) && defaultDaemonHeartbeatInterval > 0 {
		interval := defaultDaemonHeartbeatInterval
		hbCtx, cancelHB := context.WithCancel(connCtx)
		hbDone := make(chan struct{})
		defer func() {
			cancelHB()
			<-hbDone
		}()
		go func() {
			defer close(hbDone)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-hbCtx.Done():
					return
				case <-ticker.C:
				}
				if !conn.isAuthenticated() {
					continue
				}
				notif, err := protocol.NewNotification(protocol.NotifyHeartbeat, map[string]any{
					"ts":          time.Now().UTC(),
					"current_seq": s.store.CurrentSeq(),
				})
				if err != nil {
					continue
				}
				raw, err := json.Marshal(notif)
				if err != nil {
					continue
				}
				if err := conn.writeRaw(hbCtx, raw); err != nil {
					if hbCtx.Err() == nil {
						_ = stream.Close()
					}
					return
				}
			}
		}()
	}

	for {
		rawFrame, err := stream.ReadFrame(connCtx)
		if err != nil {
			return
		}
		trimmed := bytes.TrimSpace(rawFrame)
		if len(trimmed) == 0 {
			continue
		}

		var req protocol.Request
		if err := json.Unmarshal(trimmed, &req); err != nil {
			errResp := protocol.NewErrorResponse(protocol.ID{}, protocol.NewRPCError(
				protocol.CodeParseError,
				protocol.ErrParseError,
				"invalid JSON-RPC 2.0 frame",
				nil,
			))
			_ = conn.writeResponse(connCtx, errResp)
			continue
		}

		if err := req.Validate(); err != nil {
			id := derefID(req.ID)
			errResp := protocol.NewErrorResponse(id, protocol.NewRPCError(
				protocol.CodeInvalidRequest,
				protocol.ErrInvalidRequest,
				err.Error(),
				nil,
			))
			_ = conn.writeResponse(connCtx, errResp)
			continue
		}

		// Handle unauthenticated frames synchronously so auth state establishes cleanly
		// before enabling concurrent in-flight request dispatch on this connection.
		if !conn.isAuthenticated() {
			s.dispatchAndRespond(connCtx, conn, req)
			continue
		}

		reqWG.Add(1)
		go func(r protocol.Request) {
			defer reqWG.Done()
			s.dispatchAndRespond(connCtx, conn, r)
		}(req)
	}
}

func (s *Server) dispatchAndRespond(ctx context.Context, conn *rpcConn, req protocol.Request) {
	result, err := s.routeMethod(ctx, conn, req.Method, req.Params)
	// JSON-RPC 2.0 notifications (ID == nil) do not receive a response frame.
	if req.ID == nil {
		return
	}
	if err != nil {
		rpcErr := asRPCError(err)
		_ = conn.writeResponse(ctx, protocol.NewErrorResponse(*req.ID, rpcErr))
		return
	}
	resp, mErr := protocol.NewResponse(*req.ID, result)
	if mErr != nil {
		rpcErr := protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, mErr.Error(), nil)
		_ = conn.writeResponse(ctx, protocol.NewErrorResponse(*req.ID, rpcErr))
		return
	}
	_ = conn.writeResponse(ctx, resp)
}

func (s *Server) routeMethod(ctx context.Context, conn *rpcConn, method string, rawParams json.RawMessage) (any, error) {
	principal := conn.getPrincipal()
	if !principal.isAuthenticated() {
		switch method {
		case protocol.MethodAuthHandshake, protocol.MethodAuthPair:
		default:
			return nil, protocol.NewRPCError(
				protocol.CodeUnauthorized,
				protocol.ErrUnauthorized,
				"connection must authenticate via auth.handshake or auth.pair first",
				nil,
			)
		}
	} else if principal.isPeer() {
		if s.peerAuth == nil || !s.peerAuth.IsTokenValidForSession(principal.token, principal.sessionID) {
			return nil, protocol.NewRPCError(
				protocol.CodeUnauthorized,
				protocol.ErrUnauthorized,
				"peer token has been revoked",
				nil,
			)
		}
		if !isPeerAllowedMethod(method) {
			return nil, protocol.NewRPCError(
				protocol.CodeUnauthorized,
				protocol.ErrUnauthorized,
				fmt.Sprintf("peer connection is not permitted to invoke %q", method),
				map[string]any{"method": method},
			)
		}
	}

	switch method {
	case protocol.MethodDaemonPing:
		return map[string]any{
			"pong":        true,
			"timestamp":   time.Now().UTC(),
			"current_seq": s.store.CurrentSeq(),
		}, nil

	case protocol.MethodDaemonInfo:
		return s.hostInfoSnapshot(conn.stream.Mode()), nil

	case protocol.MethodDaemonOfficeToolchain:
		var params officeToolchainParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.handleDaemonOfficeToolchain(ctx, params), nil

	case protocol.MethodAppUpdateCheck:
		if s.updateMgr == nil {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, "app update manager is unavailable", nil)
		}
		var params protocol.AppUpdateCheckParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.updateMgr.Check(ctx, s.hostID, s.hostName, params)

	case protocol.MethodAppUpdateChunk:
		if s.updateMgr == nil {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, "app update manager is unavailable", nil)
		}
		var params protocol.AppUpdateChunkParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.updateMgr.ReadChunk(ctx, params.Target, params.ReleaseID, params.Offset, params.MaxBytes)

	case protocol.MethodAppUpdateRefresh:
		if s.updateMgr == nil {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrUpdateNotAvailable, "app update manager is unavailable", nil)
		}
		var params struct{}
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		res, _, err := s.updateMgr.Refresh(ctx, s.hostID, s.hostName)
		if err != nil {
			return nil, err
		}
		s.broadcastAppUpdateAvailable(res.Releases, res.UpdatesDir)
		return res, nil

	case protocol.MethodAuthHandshake:
		var params protocol.AuthHandshakeRequest
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		if strings.TrimSpace(params.Token) != "" {
			p, err := s.verifyConnectionToken(ctx, conn.stream.Mode(), params.Token)
			if err != nil {
				return nil, err
			}
			conn.setPrincipal(p)
			principal = p
		} else if !principal.isAuthenticated() {
			return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "missing bearer token in auth.handshake", nil)
		}
		var (
			harnesses     []protocol.HarnessInfo
			wssCandidates []string
		)
		if principal.isAdmin() {
			harnesses = s.orch.ProbeAllFast(ctx)
			wssCandidates = s.currentWSSCandidates()
		}
		return protocol.AuthHandshakeResponse{
			HostID:        s.hostID,
			HostName:      s.hostName,
			DaemonVersion: s.daemonVersion,
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    s.store.CurrentSeq(),
			Harnesses:     harnesses,
			WSSCandidates: wssCandidates,
			ZeroTelemetry: true,
		}, nil

	case protocol.MethodAuthPair:
		var params protocol.PairExchangeRequest
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		resp, err := s.pairingMgr.Exchange(ctx, params)
		if err != nil {
			return nil, err
		}
		pairedClientID := ""
		if s.store != nil && strings.TrimSpace(resp.AccessToken) != "" {
			if cid, lookupErr := s.store.LookupPairedClientID(ctx, resp.AccessToken); lookupErr == nil {
				pairedClientID = cid
			}
		}
		conn.setPrincipal(authPrincipal{role: authRoleAdmin, pairedClientID: pairedClientID})
		return resp, nil

	case MethodAuthPairInvite:
		return s.CreatePairInvite(ctx)

	case MethodAuthPairedList, MethodAuthPairedClients, "auth.pair_list":
		return s.pairingMgr.ListPairedClients(ctx)

	case MethodAuthPairedRevoke, MethodAuthRevokeClient, "auth.pair_revoke":
		var params PairedRevokeParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		clientID := strings.TrimSpace(params.ClientID)
		if clientID == "" {
			clientID = strings.TrimSpace(params.ID)
		}
		if clientID == "" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "client_id is required", nil)
		}
		if err := s.pairingMgr.RevokePairedClient(ctx, clientID); err != nil {
			return nil, err
		}
		if s.store != nil {
			_ = s.store.DeletePushDevicesByPairedClient(ctx, clientID)
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodProjectList:
		return s.store.ListProjects(ctx)

	case protocol.MethodProjectOpen:
		var params ProjectOpenParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleProjectOpen(ctx, params)

	case protocol.MethodProjectRemove:
		var params ProjectIDParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleProjectRemove(ctx, params.ProjectID)

	case protocol.MethodProjectReorder:
		var params protocol.ProjectReorderParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleProjectReorder(ctx, params)

	case protocol.MethodProjectBrowseDirs:
		var params protocol.BrowseProjectDirsParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.handleProjectBrowseDirs(ctx, params)

	case protocol.MethodWorkspaceArtifacts:
		var params protocol.WorkspaceArtifactsParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorkspaceArtifacts(ctx, params)

	case protocol.MethodWorkspaceReadFile:
		var params protocol.WorkspaceReadFileParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorkspaceReadFile(ctx, params)

	case protocol.MethodWorkspacePreviewTable:
		var params protocol.WorkspacePreviewTableParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorkspacePreviewTable(ctx, params)

	case protocol.MethodWorkspaceStageAttachment:
		var params protocol.WorkspaceStageAttachmentParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorkspaceStageAttachment(ctx, params)

	case protocol.MethodWorkspaceBackups:
		var params protocol.WorkspaceBackupsParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorkspaceBackups(ctx, params)

	case protocol.MethodWorkspaceRestoreBackup:
		var params protocol.WorkspaceRestoreBackupParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorkspaceRestoreBackup(ctx, params)

	case protocol.MethodWorktreeList:
		var params ProjectIDParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeList(ctx, params.ProjectID)

	case protocol.MethodWorktreeBranches:
		var params ProjectIDParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeBranches(ctx, params.ProjectID)

	case protocol.MethodWorktreeFiles:
		var params protocol.ListWorktreeFilesParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeFiles(ctx, params)

	case protocol.MethodWorktreeCreate:
		var params WorktreeCreateParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeCreate(ctx, params)

	case protocol.MethodWorktreeDiff:
		var params WorktreeDiffParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeDiff(ctx, params)

	case protocol.MethodWorktreeApplyHunk:
		var params WorktreeHunkParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeHunk(ctx, params, false)

	case protocol.MethodWorktreeRevertHunk:
		var params WorktreeHunkParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeHunk(ctx, params, true)

	case protocol.MethodWorktreeMerge:
		var params WorktreeMergeParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeMerge(ctx, params)

	case protocol.MethodWorktreeRemove:
		var params WorktreeRemoveParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleWorktreeRemove(ctx, params)

	case protocol.MethodSessionList:
		var params SessionListParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		sessions, err := s.store.ListSessions(ctx, params.ProjectID, params.IncludeArchived)
		if err != nil {
			return nil, err
		}
		if s.orch != nil {
			s.orch.EnrichSessions(sessions)
		}
		return sessions, nil

	case protocol.MethodSessionCreate:
		var params protocol.CreateSessionParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.CreateSession(ctx, params)

	case protocol.MethodSessionGet:
		var params SessionIDParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		sess, err := s.store.GetSession(ctx, params.SessionID)
		if err != nil {
			return nil, err
		}
		if s.orch != nil {
			s.orch.EnrichSession(&sess)
		}
		return sess, nil

	case protocol.MethodSessionDigest:
		var params SessionIDParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		digest, err := s.store.GetSessionDigest(ctx, params.SessionID)
		if err != nil {
			return nil, err
		}
		if s.peerPresence != nil {
			s.peerPresence.EnrichSessionDigest(&digest)
		}
		if s.orch != nil {
			s.orch.EnrichSessionDigest(&digest)
		}
		return digest, nil

	case protocol.MethodSessionRename:
		var params SessionRenameParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.RenameSession(ctx, params.SessionID, params.Title)

	case protocol.MethodSessionArchive:
		var params SessionArchiveParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		archived := true
		if params.Archived != nil {
			archived = *params.Archived
		}
		sessionID := strings.TrimSpace(params.SessionID)
		if archived && sessionID != "" {
			if s.peerAuth != nil {
				s.peerAuth.RevokeSession(sessionID)
			}
			s.closePeerConnsForSession(sessionID)
			if s.peerCoord != nil {
				s.peerCoord.ClearSessionState(sessionID)
			}
		}
		if _, err := s.orch.ArchiveSession(ctx, sessionID, archived); err != nil {
			return nil, err
		}
		if s.peerPresence != nil {
			if archived {
				s.peerPresence.NotifySessionRemoved(sessionID)
			} else {
				s.peerPresence.RefreshSession(ctx, sessionID)
			}
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodSessionSleep:
		var params protocol.SessionSleepParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.SleepSession(ctx, params.SessionID)

	case protocol.MethodSessionSetState:
		var params protocol.SetSessionStateParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.SetSessionState(ctx, params)

	case protocol.MethodSessionDelete:
		var params protocol.SessionDeleteParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		if s.peerAuth != nil {
			s.peerAuth.RevokeSession(params.SessionID)
		}
		s.closePeerConnsForSession(params.SessionID)
		if s.peerCoord != nil {
			s.peerCoord.ClearSessionState(params.SessionID)
		}
		if err := s.orch.DeleteSession(ctx, params.SessionID); err != nil {
			return nil, err
		}
		if s.peerPresence != nil {
			s.peerPresence.NotifySessionRemoved(params.SessionID)
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodSessionSetModel:
		var params SessionSetModelParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.SetModelWithEffort(ctx, params.SessionID, params.Model, params.ReasoningEffort)

	case protocol.MethodSessionSetAccessMode:
		var params SessionSetAccessModeParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.SetAccessMode(ctx, params.SessionID, params.AccessMode)

	case protocol.MethodSessionSetHarness:
		var params protocol.SetSessionHarnessParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.SetHarness(ctx, params)

	case protocol.MethodSessionMoveWorktree:
		var params protocol.MoveSessionWorktreeParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.MoveWorktree(ctx, params)

	case protocol.MethodSessionHandoffPreview:
		var params protocol.HandoffPreviewParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.PreviewHandoff(ctx, params)

	case protocol.MethodSessionCommands:
		var params protocol.ListSessionCommandsParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		sessionID := strings.TrimSpace(params.SessionID)
		if sessionID == "" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
		}
		return s.orch.ListSessionCommands(ctx, sessionID)

	case protocol.MethodHarnessRefreshModels:
		var params protocol.RefreshHarnessModelsParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.orch.RefreshHarnessModels(ctx, params.Harness, params.Force)

	case protocol.MethodHarnessUpgradeStatus:
		var params protocol.HarnessUpgradeStatusParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		if s.harnessUpgradeMgr == nil {
			return protocol.HarnessUpgradeResult{
				HostID:    s.hostID,
				States:    []protocol.HarnessUpgradeState{},
				UpdatedAt: time.Now().UTC(),
			}, nil
		}
		return s.harnessUpgradeMgr.Status(ctx, params.Harness)

	case protocol.MethodHarnessCheckUpdates:
		var params protocol.HarnessCheckUpdatesParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		if s.harnessUpgradeMgr == nil {
			return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "harness upgrade manager unavailable", nil)
		}
		return s.harnessUpgradeMgr.CheckUpdates(ctx, params.Harness, params.Force)

	case protocol.MethodHarnessUpgrade:
		var params protocol.HarnessUpgradeParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		if s.harnessUpgradeMgr == nil {
			return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "harness upgrade manager unavailable", nil)
		}
		return s.harnessUpgradeMgr.StartUpgrade(ctx, params.Harness, params.Force)

	case protocol.MethodHarnessCancelUpgrade:
		var params protocol.HarnessCancelUpgradeParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		if s.harnessUpgradeMgr == nil {
			return protocol.HarnessUpgradeResult{
				HostID:    s.hostID,
				States:    []protocol.HarnessUpgradeState{},
				UpdatedAt: time.Now().UTC(),
			}, nil
		}
		return s.harnessUpgradeMgr.CancelUpgrade(ctx, params.Harness)

	case protocol.MethodRolesList:
		if s.roleMgr == nil {
			return protocol.RolesListResult{Roles: []protocol.ResolvedModelRole{}}, nil
		}
		var params protocol.RolesListParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		roles, err := s.roleMgr.ListResolvedRoles(ctx, params.Refresh)
		if err != nil {
			return nil, err
		}
		return protocol.RolesListResult{Roles: roles}, nil

	case protocol.MethodRolesSet:
		if s.roleMgr == nil {
			return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "role manager is unavailable", nil)
		}
		var params protocol.RolesSetParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		roles, err := s.roleMgr.SetRoles(ctx, params.Roles)
		if err != nil {
			return nil, err
		}
		return protocol.RolesSetResult{Roles: roles}, nil

	case protocol.MethodUsageSummary:
		var params protocol.UsageSummaryParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		if s.pricingMgr != nil {
			syncCtx, syncCancel := context.WithTimeout(ctx, 5*time.Second)
			_ = s.pricingMgr.EnsureReady(syncCtx, params.RefreshPricing)
			syncCancel()
		}
		res, err := s.store.QueryUsageSummary(ctx, params, time.Now().UTC())
		if err != nil {
			return nil, err
		}
		res.HostID = s.hostID
		if s.pricingMgr != nil {
			src, syncedAt, _ := s.pricingMgr.Metadata()
			res.PricingSource = src
			res.PricingSyncedAt = syncedAt
		}
		for i := range res.RecentSessions {
			if strings.TrimSpace(res.RecentSessions[i].HostID) == "" {
				res.RecentSessions[i].HostID = s.hostID
			}
		}
		return res, nil

	case protocol.MethodUsageQuotas:
		var params protocol.UsageQuotasParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		res, err := s.orch.GetUsageQuotas(ctx, params)
		if err != nil {
			return nil, err
		}
		res.HostID = s.hostID
		for i := range res.Entries {
			if strings.TrimSpace(res.Entries[i].HostID) == "" {
				res.Entries[i].HostID = s.hostID
			}
			if strings.TrimSpace(res.Entries[i].HostName) == "" {
				res.Entries[i].HostName = s.hostName
			}
		}
		return res, nil

	case protocol.MethodMemoryList:
		var params protocol.MemoryListParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleMemoryList(ctx, params)

	case protocol.MethodMemoryUpsert:
		var params protocol.MemoryUpsertParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleMemoryUpsert(ctx, params)

	case protocol.MethodMemoryDelete:
		var params protocol.MemoryDeleteParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.handleMemoryDelete(ctx, params)

	case protocol.MethodPeerList:
		var params protocol.PeerListParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.peerCoord.ListPeers(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerDigest:
		var params protocol.PeerDigestParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.ReadPeerDigest(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerDiff:
		var params protocol.PeerDiffParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.ReadPeerDiff(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerSend:
		var params protocol.PeerSendParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.SendPeerMessage(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerMessages:
		var params protocol.PeerMessagesParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.peerCoord.ListPeerMessages(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerWait:
		var params protocol.PeerWaitParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.WaitForPeer(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerWatch:
		var params protocol.PeerWatchParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.WatchPeer(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerClaim:
		var params protocol.PeerClaimParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.UpdatePeerClaim(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerHarnesses:
		var params protocol.PeerHarnessesParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.peerCoord.ListPeerHarnesses(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerRoles:
		var params protocol.PeerRolesParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.peerCoord.ListPeerRoles(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerSpawn:
		var params protocol.PeerSpawnParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.SpawnPeerSession(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerPolicyGet:
		var params protocol.PeerPolicyGetParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.peerCoord.GetPeerPolicy(ctx, principal.peerCaller(), params)

	case protocol.MethodPeerPolicySet:
		var params protocol.PeerPolicySetParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.peerCoord.SetPeerPolicy(ctx, principal.peerCaller(), params)

	case protocol.MethodTurnStart:
		var params StartTurnRPCParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		turnID, err := s.orch.StartTurn(ctx, params.StartTurnParams, params.ClientMsgID)
		if err != nil {
			return nil, err
		}
		return StartTurnRPCResult{
			TurnID:      turnID,
			SessionID:   params.SessionID,
			ClientMsgID: params.ClientMsgID,
		}, nil

	case protocol.MethodTurnSteer:
		var params SteerTurnRPCParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		turnID, err := s.orch.SteerTurn(ctx, params.SteerTurnParams, params.ClientMsgID)
		if err != nil {
			return nil, err
		}
		return SteerTurnRPCResult{
			TurnID:      turnID,
			SessionID:   params.SessionID,
			ClientMsgID: params.ClientMsgID,
		}, nil

	case protocol.MethodTurnQueue:
		var params protocol.QueueTurnParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.QueueTurn(ctx, params)

	case protocol.MethodTurnDequeue:
		var params protocol.DequeueTurnParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		if err := s.orch.DequeueTurn(ctx, params.SessionID, params.QueueID); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodTurnSend:
		var params protocol.SendTurnParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.SendTurn(ctx, params, params.ClientMsgID)

	case protocol.MethodTurnPromote:
		var params protocol.PromoteQueuedTurnParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.PromoteQueuedTurn(ctx, params)

	case protocol.MethodPlanUpdate:
		var params protocol.UpdatePlanParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.orch.UpdatePlan(ctx, params)

	case protocol.MethodTurnCancel:
		var params CancelTurnParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		if err := s.orch.CancelTurn(ctx, params.SessionID, params.TurnID); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodTurnSubmitAnnotations:
		var params SubmitAnnotationsRPCParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		turnID, mode, err := s.orch.SubmitAnnotations(ctx, params.SubmitAnnotationsParams, params.ClientMsgID)
		if err != nil {
			return nil, err
		}
		return SubmitAnnotationsRPCResult{
			TurnID:    turnID,
			SessionID: params.SessionID,
			Mode:      mode,
		}, nil

	case protocol.MethodApprovalList:
		var params ApprovalListParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.approvals.ListPending(params.SessionID), nil

	case protocol.MethodApprovalRespond:
		var params protocol.RespondApprovalParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.approvals.Resolve(ctx, params)

	case protocol.MethodEventsSubscribe:
		var params protocol.SubscribeEventsParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return conn.subscribeEvents(ctx, params)

	case protocol.MethodEventsReplay:
		var params protocol.ReplayEventsParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.store.ReplayEvents(ctx, params)

	case protocol.MethodPTYOpen:
		var params protocol.PTYOpenParams
		if err := decodeParams(rawParams, &params, false); err != nil {
			return nil, err
		}
		return s.handlePTYOpen(ctx, params)

	case protocol.MethodPTYResize:
		var params protocol.PTYResizeParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		if err := s.ptyMgr.Resize(params.PTYID, params.Cols, params.Rows); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodPTYClose:
		var params PTYCloseParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		if strings.TrimSpace(params.PTYID) == "" {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "pty_id is required", nil)
		}
		if err := s.ptyMgr.Close(params.PTYID); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodPushRegister:
		var params protocol.RegisterPushDeviceParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		return s.store.UpsertPushDevice(ctx, principal.pairedClientID, params)

	case protocol.MethodPushUnregister:
		var params protocol.UnregisterPushDeviceParams
		if err := decodeParams(rawParams, &params, true); err != nil {
			return nil, err
		}
		if err := s.store.DeletePushDevice(ctx, params.DeviceID); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil

	case protocol.MethodPushStatus:
		if s.pushDispatcher == nil {
			return protocol.PushStatusResult{}, nil
		}
		return s.pushDispatcher.Status(ctx)

	default:
		return nil, protocol.NewRPCError(
			protocol.CodeMethodNotFound,
			protocol.ErrMethodNotFound,
			fmt.Sprintf("unknown RPC method %q", method),
			map[string]any{"method": method},
		)
	}
}

func (s *Server) handleProjectOpen(ctx context.Context, params ProjectOpenParams) (ProjectOpenResult, error) {
	rawPath := strings.TrimSpace(params.Path)
	if rawPath == "" {
		rawPath = strings.TrimSpace(params.RootPath)
	}
	targetPath := rawPath
	defaultName := ""
	if urlInfo, isGitURL := protocol.ParseGitCloneURL(rawPath); isGitURL {
		clonedPath, err := s.resolveOrCloneGitProject(ctx, urlInfo)
		if err != nil {
			return ProjectOpenResult{}, err
		}
		targetPath = clonedPath
		defaultName = urlInfo.RepoName
	} else if strings.HasPrefix(targetPath, "~") {
		if homePath, err := os.UserHomeDir(); err == nil && strings.TrimSpace(homePath) != "" {
			targetPath = expandBrowseHomePrefix(targetPath, filepath.Clean(strings.TrimSpace(homePath)))
		}
	}

	rootPath, defaultBranch, wsKind, err := s.worktreeMgr.DetectWorkspace(ctx, targetPath)
	if err != nil {
		return ProjectOpenResult{}, err
	}

	projID := deterministicProjectID(rootPath)
	var createdAt time.Time
	var iconPNGBase64, iconHash, iconSource string
	var sortOrder int
	foundExisting := false
	existingList, err := s.store.ListProjects(ctx)
	if err == nil {
		for _, p := range existingList {
			if normalizeComparePath(p.RootPath) == normalizeComparePath(rootPath) {
				projID = p.ID
				createdAt = p.CreatedAt
				iconPNGBase64 = p.IconPNGBase64
				iconHash = p.IconHash
				iconSource = p.IconSource
				sortOrder = p.SortOrder
				foundExisting = true
				break
			}
		}
	}

	now := time.Now().UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		name = defaultName
	}
	if name == "" {
		name = filepath.Base(rootPath)
	}

	proj := protocol.Project{
		ID:            projID,
		HostID:        s.hostID,
		Name:          name,
		RootPath:      rootPath,
		DefaultBranch: defaultBranch,
		WorkspaceKind: wsKind,
		IconPNGBase64: iconPNGBase64,
		IconHash:      iconHash,
		IconSource:    iconSource,
		SortOrder:     sortOrder,
		CreatedAt:     createdAt,
		UpdatedAt:     now,
	}
	if err := s.store.UpsertProject(ctx, proj); err != nil {
		return ProjectOpenResult{}, err
	}

	var reorderedProjects []protocol.Project
	if !foundExisting {
		reordered, reorderErr := s.store.ReorderProjects(ctx, []string{proj.ID})
		if reorderErr != nil {
			return ProjectOpenResult{}, reorderErr
		}
		reorderedProjects = reordered
		for _, p := range reordered {
			if p.ID == proj.ID {
				proj = p
				break
			}
		}
	}

	if wsKind == protocol.WorkspaceKindFolder {
		probeCtx, probeCancel := context.WithTimeout(ctx, 4*time.Second)
		newlyCaptured := s.ensureFolderBaseline(probeCtx, rootPath)
		timedOut := probeCtx.Err() != nil
		wt := protocol.WorktreeInfo{
			ID:         worktree.FolderWorktreeID(rootPath),
			ProjectID:  proj.ID,
			Name:       proj.Name,
			Path:       rootPath,
			Branch:     "",
			BaseBranch: "",
			IsMain:     true,
			UpdatedAt:  now,
		}
		if !newlyCaptured && !timedOut && s.folderTracker != nil {
			if diff, diffErr := s.folderTracker.ComputeDiff(probeCtx, rootPath); diffErr == nil {
				wt.Additions = diff.TotalAdditions
				wt.Deletions = diff.TotalDeletions
				wt.ChangedFiles = len(diff.Files)
				wt.Dirty = diff.Patch != "" || len(diff.Files) > 0
			}
		}
		probeCancel()
		if timedOut {
			s.scheduleFolderBaselineWarmup(rootPath)
		}
		if err := s.store.UpsertWorktree(ctx, wt); err != nil {
			return ProjectOpenResult{}, err
		}
		if s.peerPresence != nil && !wt.Dirty {
			s.peerPresence.MarkWorktreeCleanBaseline(wt.ID)
		}
		if len(reorderedProjects) > 0 {
			s.broadcastProjectsReordered(reorderedProjects)
		}
		return ProjectOpenResult{
			Project:   proj,
			Worktrees: []protocol.WorktreeInfo{wt},
			Projects:  reorderedProjects,
		}, nil
	}

	discovered, err := s.worktreeMgr.List(ctx, rootPath)
	if err != nil {
		return ProjectOpenResult{}, err
	}
	for i := range discovered {
		discovered[i].ProjectID = proj.ID
		if !discovered[i].IsMain && discovered[i].BaseBranch == "" {
			discovered[i].BaseBranch = defaultBranch
		}
		if err := s.store.UpsertWorktree(ctx, discovered[i]); err != nil {
			return ProjectOpenResult{}, err
		}
		if s.peerPresence != nil && !discovered[i].Dirty && discovered[i].ChangedFiles == 0 {
			s.peerPresence.MarkWorktreeCleanBaseline(discovered[i].ID)
		}
	}

	if len(reorderedProjects) > 0 {
		s.broadcastProjectsReordered(reorderedProjects)
	}
	return ProjectOpenResult{
		Project:   proj,
		Worktrees: discovered,
		Projects:  reorderedProjects,
	}, nil
}

func (s *Server) handleProjectRemove(ctx context.Context, projectID string) (any, error) {
	proj, err := s.store.GetProject(ctx, strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	sessions, _ := s.store.ListSessions(ctx, proj.ID, true)
	wts, _ := s.store.ListWorktrees(ctx, proj.ID)
	for _, wt := range wts {
		_ = s.orch.CloseSessionsInWorktree(ctx, wt.Path)
		_ = s.ptyMgr.CloseByPathPrefix(wt.Path)
	}
	_ = s.orch.CloseSessionsInWorktree(ctx, proj.RootPath)
	_ = s.ptyMgr.CloseByPathPrefix(proj.RootPath)

	for _, sess := range sessions {
		if s.peerAuth != nil {
			s.peerAuth.RevokeSession(sess.ID)
		}
		s.closePeerConnsForSession(sess.ID)
		if s.peerCoord != nil {
			s.peerCoord.ClearSessionState(sess.ID)
		}
		if s.peerPresence != nil {
			s.peerPresence.NotifySessionRemoved(sess.ID)
		}
	}

	if err := s.store.DeleteProject(ctx, proj.ID); err != nil {
		return nil, err
	}
	s.clearFolderBaseline(proj.RootPath)
	return map[string]bool{"ok": true}, nil
}

func (s *Server) handleProjectReorder(ctx context.Context, params protocol.ProjectReorderParams) ([]protocol.Project, error) {
	if len(params.ProjectIDs) == 0 {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_ids is required", nil)
	}
	projects, err := s.store.ReorderProjects(ctx, params.ProjectIDs)
	if err != nil {
		return nil, err
	}
	s.broadcastProjectsReordered(projects)
	return projects, nil
}

func (s *Server) handleWorktreeList(ctx context.Context, projectID string) ([]protocol.WorktreeInfo, error) {
	proj, err := s.store.GetProject(ctx, strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	if !proj.IsGit() {
		probeCtx, probeCancel := context.WithTimeout(ctx, 4*time.Second)
		newlyCaptured := s.ensureFolderBaseline(probeCtx, proj.RootPath)
		timedOut := probeCtx.Err() != nil
		existing, _ := s.store.ListWorktrees(ctx, proj.ID)
		var wt protocol.WorktreeInfo
		if len(existing) > 0 {
			wt = existing[0]
			wt.Branch = ""
			wt.BaseBranch = ""
			wt.HeadCommit = ""
			wt.IsMain = true
		} else {
			wt = protocol.WorktreeInfo{
				ID:        worktree.FolderWorktreeID(proj.RootPath),
				ProjectID: proj.ID,
				Name:      proj.Name,
				Path:      proj.RootPath,
				IsMain:    true,
				UpdatedAt: time.Now().UTC(),
			}
		}
		if !newlyCaptured && !timedOut && s.folderTracker != nil {
			if diff, diffErr := s.folderTracker.ComputeDiff(probeCtx, wt.Path); diffErr == nil {
				wt.Additions = diff.TotalAdditions
				wt.Deletions = diff.TotalDeletions
				wt.ChangedFiles = len(diff.Files)
				wt.Dirty = diff.Patch != "" || len(diff.Files) > 0
				wt.UpdatedAt = time.Now().UTC()
			}
		}
		probeCancel()
		if timedOut {
			s.scheduleFolderBaselineWarmup(proj.RootPath)
		}
		_ = s.store.UpsertWorktree(ctx, wt)
		if s.orch != nil && !wt.Dirty && wt.Additions == 0 && wt.Deletions == 0 {
			s.orch.ReconcileWorktreeDiff(ctx, wt.ID, protocol.DiffUpdatedPayload{WorktreeID: wt.ID})
		}
		return []protocol.WorktreeInfo{wt}, nil
	}
	liveList, err := s.worktreeMgr.List(ctx, proj.RootPath)
	if err != nil {
		return s.store.ListWorktrees(ctx, proj.ID)
	}
	existingByID := make(map[string]protocol.WorktreeInfo)
	if existing, listErr := s.store.ListWorktrees(ctx, proj.ID); listErr == nil {
		for _, st := range existing {
			existingByID[st.ID] = st
		}
	}
	liveIDs := make(map[string]struct{}, len(liveList))
	for i := range liveList {
		liveList[i].ProjectID = proj.ID
		if !liveList[i].IsMain && liveList[i].BaseBranch == "" {
			liveList[i].BaseBranch = proj.DefaultBranch
		}
		if prev, ok := existingByID[liveList[i].ID]; ok {
			prevName := strings.TrimSpace(prev.Name)
			if prevName != "" && prevName != filepath.Base(prev.Path) {
				liveList[i].Name = prevName
			}
		}
		liveIDs[liveList[i].ID] = struct{}{}
		_ = s.store.UpsertWorktree(ctx, liveList[i])
		if s.peerPresence != nil && !liveList[i].Dirty && liveList[i].ChangedFiles == 0 {
			s.peerPresence.MarkWorktreeCleanBaseline(liveList[i].ID)
		}
	}
	for _, st := range existingByID {
		if _, ok := liveIDs[st.ID]; !ok {
			_ = s.store.DeleteWorktree(ctx, st.ID)
		}
	}
	if s.orch != nil {
		for _, wt := range liveList {
			if !wt.Dirty && wt.Additions == 0 && wt.Deletions == 0 {
				s.orch.ReconcileWorktreeDiff(ctx, wt.ID, protocol.DiffUpdatedPayload{WorktreeID: wt.ID})
			}
		}
	}
	return s.store.ListWorktrees(ctx, proj.ID)
}

func (s *Server) handleWorktreeBranches(ctx context.Context, projectID string) ([]protocol.BranchRef, error) {
	proj, err := s.store.GetProject(ctx, strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	if !proj.IsGit() {
		return []protocol.BranchRef{}, nil
	}
	return s.worktreeMgr.ListBranches(ctx, proj.RootPath)
}

func (s *Server) handleWorktreeFiles(ctx context.Context, params protocol.ListWorktreeFilesParams) (protocol.ListWorktreeFilesResult, error) {
	if s.worktreeMgr == nil {
		return protocol.ListWorktreeFilesResult{}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"worktree manager is unavailable",
			nil,
		)
	}

	wtID := strings.TrimSpace(params.WorktreeID)
	projID := strings.TrimSpace(params.ProjectID)

	var targetDir string
	if wtID != "" {
		wt, err := s.store.GetWorktree(ctx, wtID)
		if err != nil {
			return protocol.ListWorktreeFilesResult{}, err
		}
		targetDir = wt.Path
	} else if projID != "" {
		proj, err := s.store.GetProject(ctx, projID)
		if err != nil {
			return protocol.ListWorktreeFilesResult{}, err
		}
		targetDir = proj.RootPath
	} else {
		return protocol.ListWorktreeFilesResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"project_id or worktree_id is required",
			nil,
		)
	}

	files, truncated, err := s.worktreeMgr.ListFiles(ctx, targetDir, params.Query, params.Limit)
	if err != nil {
		return protocol.ListWorktreeFilesResult{}, err
	}
	if files == nil {
		files = []string{}
	}
	return protocol.ListWorktreeFilesResult{
		WorktreeID: wtID,
		Files:      files,
		Truncated:  truncated,
	}, nil
}

func (s *Server) handleWorktreeCreate(ctx context.Context, params WorktreeCreateParams) (protocol.WorktreeInfo, error) {
	proj, err := s.store.GetProject(ctx, strings.TrimSpace(params.ProjectID))
	if err != nil {
		return protocol.WorktreeInfo{}, err
	}
	if !proj.IsGit() {
		return protocol.WorktreeInfo{}, gitRequiredRPCError("worktree.create", proj.ID)
	}
	branch := strings.TrimSpace(params.Branch)
	if branch == "" {
		var genErr error
		branch, genErr = generateAutoWorktreeBranch()
		if genErr != nil {
			return protocol.WorktreeInfo{}, genErr
		}
	}

	wtDir := strings.TrimSpace(params.WorktreeDir)
	if wtDir == "" {
		wtDir = strings.TrimSpace(params.Path)
	}
	if wtDir == "" {
		dirLeaf := strings.TrimSpace(params.Name)
		if dirLeaf == "" {
			dirLeaf = sanitizeWorktreeDirName(branch)
		}
		wtDir = filepath.Join(s.homeDir, "worktrees", sanitizeWorktreeDirName(proj.Name)+"-"+proj.ID[len(proj.ID)-6:], dirLeaf)
	}

	baseRef := strings.TrimSpace(params.BaseRef)
	if baseRef == "" {
		baseRef = strings.TrimSpace(params.BaseBranch)
	}

	wt, err := s.worktreeMgr.Create(ctx, worktree.CreateOptions{
		RepoRoot:    proj.RootPath,
		WorktreeDir: wtDir,
		Branch:      branch,
		BaseRef:     baseRef,
	})
	if err != nil {
		return protocol.WorktreeInfo{}, err
	}
	wt.ProjectID = proj.ID
	if params.Name != "" {
		wt.Name = strings.TrimSpace(params.Name)
	}
	if err := s.store.UpsertWorktree(ctx, wt); err != nil {
		return protocol.WorktreeInfo{}, err
	}
	if s.peerPresence != nil && !wt.Dirty && wt.ChangedFiles == 0 {
		s.peerPresence.MarkWorktreeCleanBaseline(wt.ID)
	}
	return wt, nil
}

func (s *Server) handleWorktreeDiff(ctx context.Context, params WorktreeDiffParams) (protocol.DiffUpdatedPayload, error) {
	wtID, wtPath, err := s.resolveWorktreeTarget(ctx, params.WorktreeID, params.Path)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	diff, err := s.computeWorkspaceDiff(ctx, nil, wtID, wtPath)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	if wtID != "" {
		diff.WorktreeID = wtID
		dirty := diff.Patch != "" || len(diff.Files) > 0
		if wt, getErr := s.store.GetWorktree(ctx, wtID); getErr == nil {
			if wt.Additions != diff.TotalAdditions || wt.Deletions != diff.TotalDeletions || wt.ChangedFiles != len(diff.Files) || wt.Dirty != dirty {
				wt.Additions = diff.TotalAdditions
				wt.Deletions = diff.TotalDeletions
				wt.ChangedFiles = len(diff.Files)
				wt.Dirty = dirty
				wt.UpdatedAt = time.Now().UTC()
				_ = s.store.UpsertWorktree(ctx, wt)
			}
		}
		if s.orch != nil {
			s.orch.ReconcileWorktreeDiff(ctx, wtID, diff)
		}
	}
	return diff, nil
}

func (s *Server) handleWorktreeHunk(ctx context.Context, params WorktreeHunkParams, reverse bool) (protocol.DiffUpdatedPayload, error) {
	wtID, wtPath, err := s.resolveWorktreeTarget(ctx, params.WorktreeID, params.Path)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	if isFolder, projID := s.isFolderWorkspace(ctx, wtID, wtPath); isFolder {
		return protocol.DiffUpdatedPayload{}, gitRequiredRPCError("worktree.hunk", projID)
	}
	if _, _, kind, detErr := s.worktreeMgr.DetectWorkspace(ctx, wtPath); detErr == nil && kind == protocol.WorkspaceKindFolder {
		return protocol.DiffUpdatedPayload{}, gitRequiredRPCError("worktree.hunk", "")
	}
	if err := s.worktreeMgr.ApplyPatchHunk(ctx, wtPath, params.Patch, reverse); err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	diff, err := s.worktreeMgr.Diff(ctx, wtPath)
	if err != nil {
		return protocol.DiffUpdatedPayload{}, err
	}
	enrichDiffWithBackups(wtPath, &diff)
	if wtID != "" {
		diff.WorktreeID = wtID
		if wt, getErr := s.store.GetWorktree(ctx, wtID); getErr == nil {
			wt.Additions = diff.TotalAdditions
			wt.Deletions = diff.TotalDeletions
			wt.ChangedFiles = len(diff.Files)
			wt.Dirty = diff.Patch != "" || len(diff.Files) > 0
			wt.UpdatedAt = time.Now().UTC()
			_ = s.store.UpsertWorktree(ctx, wt)
		}
		s.orch.NotifyWorktreeMutated(ctx, wtID, diff)
	}
	return diff, nil
}

func (s *Server) handleWorktreeMerge(ctx context.Context, params WorktreeMergeParams) (any, error) {
	var repoRoot, sourceBranch, targetBranch, projID string
	sourceBranch = strings.TrimSpace(params.SourceBranch)
	targetBranch = strings.TrimSpace(params.TargetBranch)
	projID = strings.TrimSpace(params.ProjectID)

	if strings.TrimSpace(params.WorktreeID) != "" {
		wt, err := s.store.GetWorktree(ctx, params.WorktreeID)
		if err != nil {
			return nil, err
		}
		if projID == "" {
			projID = wt.ProjectID
		}
		if sourceBranch == "" {
			sourceBranch = wt.Branch
		}
		if targetBranch == "" && wt.BaseBranch != "" {
			targetBranch = wt.BaseBranch
		}
	}
	if projID == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_id or worktree_id is required", nil)
	}
	proj, err := s.store.GetProject(ctx, projID)
	if err != nil {
		return nil, err
	}
	if !proj.IsGit() {
		return nil, gitRequiredRPCError("worktree.merge", proj.ID)
	}
	repoRoot = proj.RootPath
	if targetBranch == "" {
		targetBranch = proj.DefaultBranch
	}

	if err := s.worktreeMgr.MergeLinear(ctx, worktree.MergeOptions{
		RepoRoot:      repoRoot,
		SourceBranch:  sourceBranch,
		TargetBranch:  targetBranch,
		Strategy:      worktree.MergeStrategy(strings.TrimSpace(params.Strategy)),
		CommitMessage: params.CommitMessage,
	}); err != nil {
		return nil, err
	}

	_, _ = s.handleWorktreeList(ctx, proj.ID)
	return map[string]any{
		"merged":        true,
		"source_branch": sourceBranch,
		"target_branch": targetBranch,
		"strategy":      params.Strategy,
	}, nil
}

func (s *Server) handleWorktreeRemove(ctx context.Context, params WorktreeRemoveParams) (any, error) {
	var projID, wtID, wtPath string
	projID = strings.TrimSpace(params.ProjectID)
	wtID = strings.TrimSpace(params.WorktreeID)
	wtPath = strings.TrimSpace(params.Path)

	if wtID != "" {
		wt, err := s.store.GetWorktree(ctx, wtID)
		if err != nil {
			return nil, err
		}
		if projID == "" {
			projID = wt.ProjectID
		}
		if wtPath == "" {
			wtPath = wt.Path
		}
	}
	if projID == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_id or worktree_id is required", nil)
	}
	proj, err := s.store.GetProject(ctx, projID)
	if err != nil {
		return nil, err
	}
	if !proj.IsGit() {
		return nil, gitRequiredRPCError("worktree.remove", proj.ID)
	}

	if err := s.worktreeMgr.Remove(ctx, proj.RootPath, wtPath, params.DeleteBranch); err != nil {
		return nil, err
	}
	if wtID != "" {
		_ = s.store.DeleteWorktree(ctx, wtID)
	}
	return map[string]bool{"ok": true}, nil
}

func (s *Server) handlePTYOpen(ctx context.Context, params protocol.PTYOpenParams) (protocol.PTYOpenResult, error) {
	if strings.TrimSpace(params.Cwd) == "" {
		if strings.TrimSpace(params.WorktreeID) != "" {
			wt, err := s.store.GetWorktree(ctx, params.WorktreeID)
			if err != nil {
				return protocol.PTYOpenResult{}, err
			}
			params.Cwd = wt.Path
		} else if strings.TrimSpace(params.ProjectID) != "" {
			proj, err := s.store.GetProject(ctx, params.ProjectID)
			if err != nil {
				return protocol.PTYOpenResult{}, err
			}
			params.Cwd = proj.RootPath
		}
	}

	sess, err := s.ptyMgr.Open(ctx, params)
	if err != nil {
		return protocol.PTYOpenResult{}, err
	}
	s.watchPTYExit(sess)

	return protocol.PTYOpenResult{
		PTYID:  sess.ID(),
		WSPath: "/ws/pty/" + sess.ID(),
	}, nil
}

func (s *Server) handleMemoryList(ctx context.Context, params protocol.MemoryListParams) ([]protocol.MemoryRecord, error) {
	projectID := strings.TrimSpace(params.ProjectID)
	if projectID == "" {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_id is required", nil)
	}
	scope := strings.TrimSpace(params.Scope)
	if scope != "" && !isValidMemoryScope(scope) {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid memory scope %q", scope), nil)
	}
	entries, err := s.store.ListMemories(ctx, projectID, scope)
	if err != nil {
		return nil, err
	}
	sessionFilter := strings.TrimSpace(params.SessionID)
	out := make([]protocol.MemoryRecord, 0, len(entries))
	for _, entry := range entries {
		if isInternalMemoryKey(entry.Key) {
			continue
		}
		if sessionFilter != "" && entry.SessionID != sessionFilter {
			continue
		}
		out = append(out, protocol.MemoryRecord{
			ID:        entry.ID,
			ProjectID: entry.ProjectID,
			SessionID: entry.SessionID,
			Scope:     entry.Scope,
			Key:       entry.Key,
			Content:   entry.Content,
			Tags:      entry.Tags,
			UpdatedAt: entry.UpdatedAt,
		})
	}
	return out, nil
}

func (s *Server) handleMemoryUpsert(ctx context.Context, params protocol.MemoryUpsertParams) (protocol.MemoryRecord, error) {
	projectID := strings.TrimSpace(params.ProjectID)
	sessionID := strings.TrimSpace(params.SessionID)
	scope := strings.TrimSpace(params.Scope)
	key := strings.TrimSpace(params.Key)
	if projectID == "" || scope == "" || key == "" {
		return protocol.MemoryRecord{}, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_id, scope, and key are required", nil)
	}
	if isInternalMemoryKey(key) {
		return protocol.MemoryRecord{}, protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			fmt.Sprintf("memory key %q is reserved for internal daemon state", key),
			map[string]any{"key": key},
		)
	}
	now := time.Now().UTC()
	entry := store.MemoryEntry{
		ProjectID: projectID,
		SessionID: sessionID,
		Scope:     scope,
		Key:       key,
		Content:   params.Content,
		Tags:      params.Tags,
		UpdatedAt: now,
	}
	if err := s.store.UpsertMemory(ctx, entry); err != nil {
		return protocol.MemoryRecord{}, err
	}
	stored, ok, err := s.store.GetMemory(ctx, projectID, sessionID, scope, key)
	if err != nil {
		return protocol.MemoryRecord{}, err
	}
	if !ok {
		return protocol.MemoryRecord{
			ProjectID: projectID,
			SessionID: sessionID,
			Scope:     scope,
			Key:       key,
			Content:   params.Content,
			Tags:      params.Tags,
			UpdatedAt: now,
		}, nil
	}
	return protocol.MemoryRecord{
		ID:        stored.ID,
		ProjectID: stored.ProjectID,
		SessionID: stored.SessionID,
		Scope:     stored.Scope,
		Key:       stored.Key,
		Content:   stored.Content,
		Tags:      stored.Tags,
		UpdatedAt: stored.UpdatedAt,
	}, nil
}

func (s *Server) resolveWorktreeTarget(ctx context.Context, worktreeID, rawPath string) (string, string, error) {
	if strings.TrimSpace(worktreeID) != "" {
		wt, err := s.store.GetWorktree(ctx, strings.TrimSpace(worktreeID))
		if err != nil {
			return "", "", err
		}
		return wt.ID, wt.Path, nil
	}
	if strings.TrimSpace(rawPath) != "" {
		return "", strings.TrimSpace(rawPath), nil
	}
	return "", "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "worktree_id or path is required", nil)
}

func decodeParams(raw json.RawMessage, dst any, required bool) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		if required {
			return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "method requires non-empty params object", nil)
		}
		return nil
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid params: %v", err), nil)
	}
	return nil
}

func derefID(id *protocol.ID) protocol.ID {
	if id == nil {
		return protocol.ID{}
	}
	return *id
}

func asRPCError(err error) *protocol.RPCError {
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return rpcErr
	}
	return protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
}

func deterministicProjectID(repoRoot string) string {
	norm := normalizeComparePath(repoRoot)
	sum := sha256.Sum256([]byte(norm))
	return "proj_" + hex.EncodeToString(sum[:8])
}

func sanitizeWorktreeDirName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "wt"
	}
	return out
}
