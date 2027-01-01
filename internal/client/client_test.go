package client_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/pkg/protocol"
)

var helperHomeDir = flag.String("home", "", "helper fake skeind home directory")

// -----------------------------------------------------------------------------
// Mock JSON-RPC 2.0 Server (zero internal/daemon dependency)
// -----------------------------------------------------------------------------

type mockDaemonServer struct {
	mu          sync.Mutex
	hostID      string
	hostName    string
	staticToken string
	pairing     *transport.PairingManager

	nextSeq uint64
	events  []protocol.EventEnvelope

	projects  map[string]protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	branches  map[string][]protocol.BranchRef
	sessions  map[string]protocol.Session
	archived  map[string]bool
	approvals map[string]protocol.ApprovalRequest
	memories  []protocol.MemoryRecord

	replayPageMax  int
	onReplayPage   func(afterSeq uint64)
	customReplay   func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool)
	onSubscribe    func(stream transport.Stream, p protocol.SubscribeEventsParams)
	dropTurnStarts atomic.Bool
	dropTurnSteers atomic.Bool

	subsMu      sync.Mutex
	subscribers []transport.Stream

	ptyResizeCols atomic.Uint32
	ptyResizeRows atomic.Uint32
	ptyClosed     atomic.Bool
	ptyCloseErr   *protocol.RPCError
	ptyOpenWSPath string

	lastWorktreeCreate client.CreateWorktreeParams
	lastCreateSession  protocol.CreateSessionParams
	lastMoveParams     protocol.MoveSessionWorktreeParams
	lastHandoffParams  protocol.HandoffPreviewParams
	lastSetModelParams map[string]any
	lastSetHarness     protocol.SetSessionHarnessParams
	lastRefreshModels  protocol.RefreshHarnessModelsParams
	createSessSeq      int

	harnesses       []protocol.HarnessInfo
	wssCandidates   []string
	onRefreshModels func(protocol.RefreshHarnessModelsParams) ([]protocol.HarnessInfo, *protocol.RPCError)

	onWorktreeFiles     func(protocol.ListWorktreeFilesParams) (protocol.ListWorktreeFilesResult, *protocol.RPCError)
	onWorktreeDiff      func(worktreeID string) (protocol.DiffUpdatedPayload, *protocol.RPCError)
	onSessionCommands   func(protocol.ListSessionCommandsParams) ([]protocol.SlashCommand, *protocol.RPCError)
	lastWorktreeFiles   protocol.ListWorktreeFilesParams
	lastSessionCommands protocol.ListSessionCommandsParams

	onProjectOpen   func(rootPath, name string) (any, *protocol.RPCError)
	onPeerList      func(protocol.PeerListParams) (protocol.PeerListResult, *protocol.RPCError)
	onPeerMessages  func(protocol.PeerMessagesParams) (protocol.PeerMessagesResult, *protocol.RPCError)
	onPeerPolicyGet func(protocol.PeerPolicyGetParams) (any, *protocol.RPCError)
	onPeerPolicySet func(protocol.PeerPolicySetParams) (any, *protocol.RPCError)
	onTurnStart     func(json.RawMessage) (any, *protocol.RPCError, bool)
	onDaemonPing    func(context.Context) (any, *protocol.RPCError, bool)
	handshakeCount  atomic.Int32
}

func newMockDaemonServer(hostID, hostName, token string, pairing *transport.PairingManager) *mockDaemonServer {
	return &mockDaemonServer{
		hostID:      hostID,
		hostName:    hostName,
		staticToken: token,
		pairing:     pairing,
		projects:    make(map[string]protocol.Project),
		worktrees:   make(map[string][]protocol.WorktreeInfo),
		sessions:    make(map[string]protocol.Session),
		archived:    make(map[string]bool),
		approvals:   make(map[string]protocol.ApprovalRequest),
	}
}

func (m *mockDaemonServer) appendEvent(sessionID, turnID string, typ protocol.EventType, payload any) protocol.EventEnvelope {
	m.mu.Lock()
	m.nextSeq++
	seq := m.nextSeq
	env, err := protocol.NewEventEnvelope(seq, seq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		m.mu.Unlock()
		panic(err)
	}
	stored := *env
	m.events = append(m.events, stored)
	m.mu.Unlock()

	m.broadcastEvent(stored)
	return stored
}

func (m *mockDaemonServer) broadcastNotification(method string, params any) {
	notif, err := protocol.NewNotification(method, params)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	m.subsMu.Lock()
	subs := append([]transport.Stream(nil), m.subscribers...)
	m.subsMu.Unlock()

	for _, s := range subs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.WriteFrame(ctx, raw)
		cancel()
	}
}

func (m *mockDaemonServer) broadcastEvent(ev protocol.EventEnvelope) {
	m.broadcastNotification(protocol.NotifyEvent, ev)
}

func (m *mockDaemonServer) verifyToken(ctx context.Context, candidate string) bool {
	if m.staticToken != "" && transport.VerifyBearerToken(m.staticToken, candidate) {
		return true
	}
	if m.pairing != nil {
		ok, err := m.pairing.VerifyToken(ctx, candidate)
		if err == nil && ok {
			return true
		}
	}
	return false
}

func (m *mockDaemonServer) serveStream(ctx context.Context, stream transport.Stream) {
	authenticated := false
	defer func() {
		m.subsMu.Lock()
		for i, s := range m.subscribers {
			if s == stream {
				m.subscribers = append(m.subscribers[:i], m.subscribers[i+1:]...)
				break
			}
		}
		m.subsMu.Unlock()
	}()

	for {
		raw, err := stream.ReadFrame(ctx)
		if err != nil {
			return
		}
		var req protocol.Request
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		if req.ID == nil || req.ID.IsZero() {
			continue
		}
		id := *req.ID

		result, rpcErr, dropNow := m.dispatch(ctx, stream, &authenticated, req.Method, req.Params)
		if dropNow {
			_ = stream.Close()
			return
		}

		var resp *protocol.Response
		if rpcErr != nil {
			resp = protocol.NewErrorResponse(id, rpcErr)
		} else {
			var rErr error
			resp, rErr = protocol.NewResponse(id, result)
			if rErr != nil {
				resp = protocol.NewErrorResponse(id, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, rErr.Error(), nil))
			}
		}
		out, _ := json.Marshal(resp)
		if wErr := stream.WriteFrame(ctx, out); wErr != nil {
			return
		}
	}
}

func (m *mockDaemonServer) dispatch(
	ctx context.Context,
	stream transport.Stream,
	authenticated *bool,
	method string,
	params json.RawMessage,
) (any, *protocol.RPCError, bool) {
	switch method {
	case protocol.MethodAuthPair:
		if m.pairing == nil {
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "pairing disabled", nil), false
		}
		var p protocol.PairExchangeRequest
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil), false
		}
		res, err := m.pairing.Exchange(ctx, p)
		if err != nil {
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) {
				return nil, rpcErr, false
			}
			return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil), false
		}
		return res, nil, false

	case protocol.MethodAuthHandshake:
		var p protocol.AuthHandshakeRequest
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil), false
		}
		if !m.verifyToken(ctx, p.Token) {
			return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "invalid bearer token", nil), false
		}
		*authenticated = true
		m.handshakeCount.Add(1)
		m.mu.Lock()
		curSeq := m.nextSeq
		harnesses := append([]protocol.HarnessInfo(nil), m.harnesses...)
		wssCandidates := append([]string(nil), m.wssCandidates...)
		m.mu.Unlock()
		if len(harnesses) == 0 {
			harnesses = []protocol.HarnessInfo{
				{
					Kind:        protocol.HarnessAntigravity,
					DisplayName: "Antigravity",
					Available:   true,
					Capabilities: protocol.Capabilities{
						CanSteer:          true,
						CanResume:         true,
						SupportsThinking:  true,
						SupportsApprovals: true,
						SupportsCancel:    true,
					},
				},
			}
		}
		return protocol.AuthHandshakeResponse{
			HostID:        m.hostID,
			HostName:      m.hostName,
			DaemonVersion: "0.1.0-mock",
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    curSeq,
			WSSCandidates: wssCandidates,
			ZeroTelemetry: true,
			Harnesses:     harnesses,
		}, nil, false
	}

	if !*authenticated {
		return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "unauthenticated", nil), false
	}

	switch method {
	case protocol.MethodDaemonPing:
		m.mu.Lock()
		fn := m.onDaemonPing
		m.mu.Unlock()
		if fn != nil {
			return fn(ctx)
		}
		return map[string]any{"pong": true}, nil, false

	case protocol.MethodEventsReplay:
		var p protocol.ReplayEventsParams
		_ = json.Unmarshal(params, &p)
		if m.onReplayPage != nil {
			m.onReplayPage(p.AfterSeq)
		}
		if m.customReplay != nil {
			res, rpcErr, drop := m.customReplay(p)
			return res, rpcErr, drop
		}
		limit := p.Limit
		if limit <= 0 {
			limit = 500
		}
		if m.replayPageMax > 0 && limit > m.replayPageMax {
			limit = m.replayPageMax
		}

		m.mu.Lock()
		curSeq := m.nextSeq
		var page []protocol.EventEnvelope
		hasMore := false
		for _, ev := range m.events {
			if ev.Seq <= p.AfterSeq {
				continue
			}
			if p.SessionID != "" && ev.SessionID != p.SessionID {
				continue
			}
			if p.ExcludeDiffs && ev.Type == protocol.EventDiffUpdated {
				continue
			}
			if len(page) == limit {
				hasMore = true
				break
			}
			page = append(page, ev)
		}
		m.mu.Unlock()

		return protocol.ReplayEventsResult{
			Events:     page,
			CurrentSeq: curSeq,
			HasMore:    hasMore,
		}, nil, false

	case protocol.MethodEventsSubscribe:
		var p protocol.SubscribeEventsParams
		_ = json.Unmarshal(params, &p)
		m.subsMu.Lock()
		m.subscribers = append(m.subscribers, stream)
		m.subsMu.Unlock()

		// Push one duplicate <= AfterSeq to verify client deduplication!
		m.mu.Lock()
		var dup *protocol.EventEnvelope
		for i := len(m.events) - 1; i >= 0; i-- {
			if m.events[i].Seq <= p.AfterSeq {
				cp := m.events[i]
				dup = &cp
				break
			}
		}
		m.mu.Unlock()
		if dup != nil {
			go func(ev protocol.EventEnvelope) {
				notif, _ := protocol.NewNotification(protocol.NotifyEvent, ev)
				raw, _ := json.Marshal(notif)
				_ = stream.WriteFrame(context.Background(), raw)
			}(*dup)
		}
		if m.onSubscribe != nil {
			m.onSubscribe(stream, p)
		}
		return map[string]any{"subscribed": true}, nil, false

	case protocol.MethodProjectList:
		m.mu.Lock()
		list := make([]protocol.Project, 0, len(m.projects))
		for _, pr := range m.projects {
			list = append(list, pr)
		}
		m.mu.Unlock()
		return map[string]any{"projects": list}, nil, false

	case protocol.MethodProjectOpen:
		var p struct {
			RootPath string `json:"root_path"`
			Name     string `json:"name"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		fn := m.onProjectOpen
		m.mu.Unlock()
		if fn != nil {
			res, rpcErr := fn(p.RootPath, p.Name)
			return res, rpcErr, false
		}
		proj := protocol.Project{
			ID:            "proj-1",
			HostID:        m.hostID,
			Name:          p.Name,
			RootPath:      p.RootPath,
			DefaultBranch: "main",
			CreatedAt:     time.Now().UTC(),
			UpdatedAt:     time.Now().UTC(),
		}
		m.mu.Lock()
		m.projects[proj.ID] = proj
		m.mu.Unlock()
		return proj, nil, false

	case protocol.MethodProjectRemove:
		var p struct {
			ProjectID string `json:"project_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		delete(m.projects, p.ProjectID)
		m.mu.Unlock()
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodProjectReorder:
		var p protocol.ProjectReorderParams
		_ = json.Unmarshal(params, &p)
		if len(p.ProjectIDs) == 0 {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_ids is required", nil), false
		}
		m.mu.Lock()
		seen := make(map[string]struct{}, len(p.ProjectIDs))
		ordered := make([]protocol.Project, 0, len(m.projects))
		for _, id := range p.ProjectIDs {
			if _, dup := seen[id]; dup {
				continue
			}
			if proj, ok := m.projects[id]; ok {
				seen[id] = struct{}{}
				proj.SortOrder = len(ordered) + 1
				m.projects[id] = proj
				ordered = append(ordered, proj)
			}
		}
		var rest []protocol.Project
		for id, proj := range m.projects {
			if _, ok := seen[id]; !ok {
				rest = append(rest, proj)
			}
		}
		client.SortProjectsForDisplay(rest)
		for _, proj := range rest {
			proj.SortOrder = len(ordered) + 1
			m.projects[proj.ID] = proj
			ordered = append(ordered, proj)
		}
		m.mu.Unlock()
		return ordered, nil, false

	case protocol.MethodWorktreeList:
		var p struct {
			ProjectID string `json:"project_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		list := append([]protocol.WorktreeInfo(nil), m.worktrees[p.ProjectID]...)
		m.mu.Unlock()
		return list, nil, false

	case protocol.MethodWorktreeBranches:
		var p struct {
			ProjectID string `json:"project_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		if m.branches == nil {
			m.mu.Unlock()
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "worktree.branches not configured", nil), false
		}
		list := append([]protocol.BranchRef(nil), m.branches[p.ProjectID]...)
		m.mu.Unlock()
		return list, nil, false

	case protocol.MethodWorktreeFiles:
		var p protocol.ListWorktreeFilesParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastWorktreeFiles = p
		fn := m.onWorktreeFiles
		m.mu.Unlock()
		if fn == nil {
			return protocol.ListWorktreeFilesResult{
				WorktreeID: p.WorktreeID,
				Files:      []string{},
			}, nil, false
		}
		res, rpcErr := fn(p)
		return res, rpcErr, false

	case protocol.MethodWorktreeCreate:
		var p client.CreateWorktreeParams
		_ = json.Unmarshal(params, &p)
		wtPath := p.WorktreeDir
		if wtPath == "" {
			wtPath = "/tmp/wt-1"
		}
		branch := p.Branch
		if branch == "" {
			branch = "skein/a1b2c3d4"
		}
		wtID := "wt-1"
		m.mu.Lock()
		if len(m.worktrees[p.ProjectID]) > 0 {
			wtID = fmt.Sprintf("wt-%d", len(m.worktrees[p.ProjectID])+1)
		}
		wt := protocol.WorktreeInfo{
			ID:         wtID,
			ProjectID:  p.ProjectID,
			Name:       p.Name,
			Path:       wtPath,
			Branch:     branch,
			BaseBranch: p.BaseRef,
			UpdatedAt:  time.Now().UTC(),
		}
		m.lastWorktreeCreate = p
		m.worktrees[p.ProjectID] = append(m.worktrees[p.ProjectID], wt)
		m.mu.Unlock()
		return wt, nil, false

	case protocol.MethodWorktreeDiff:
		var p struct {
			WorktreeID string `json:"worktree_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		fn := m.onWorktreeDiff
		m.mu.Unlock()
		if fn != nil {
			res, rpcErr := fn(p.WorktreeID)
			return res, rpcErr, false
		}
		return protocol.DiffUpdatedPayload{
			WorktreeID:     p.WorktreeID,
			Patch:          "--- a/main.go\n+++ b/main.go\n@@ -1 +1,2 @@\n package main\n+// ok\n",
			TotalAdditions: 1,
		}, nil, false

	case protocol.MethodWorktreeMerge:
		var p client.MergeWorktreeParams
		_ = json.Unmarshal(params, &p)
		return map[string]any{
			"merged":        true,
			"source_branch": p.SourceBranch,
			"target_branch": p.TargetBranch,
			"strategy":      p.Strategy,
		}, nil, false

	case protocol.MethodWorktreeApplyHunk, protocol.MethodWorktreeRevertHunk, protocol.MethodWorktreeRemove:
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodSessionList:
		var p struct {
			ProjectID       string `json:"project_id"`
			IncludeArchived bool   `json:"include_archived"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		list := make([]protocol.Session, 0, len(m.sessions))
		for _, s := range m.sessions {
			if p.ProjectID != "" && s.ProjectID != p.ProjectID {
				continue
			}
			if !p.IncludeArchived && (s.Archived || m.archived[s.ID]) {
				continue
			}
			if m.archived[s.ID] {
				s.Archived = true
			}
			list = append(list, s)
		}
		m.mu.Unlock()
		return list, nil, false

	case protocol.MethodSessionCreate:
		var p protocol.CreateSessionParams
		_ = json.Unmarshal(params, &p)
		wtID := p.WorktreeID
		if wtID == "" && p.CreateWorktree {
			wtID = "wt-auto-created"
		}
		m.mu.Lock()
		m.createSessSeq++
		sessID := "sess-created"
		if m.createSessSeq > 1 {
			sessID = fmt.Sprintf("sess-created-%d", m.createSessSeq)
		}
		sess := protocol.Session{
			ID:              sessID,
			ProjectID:       p.ProjectID,
			WorktreeID:      wtID,
			HostID:          m.hostID,
			Title:           p.Title,
			Harness:         p.Harness,
			Model:           p.Model,
			ReasoningEffort: p.ReasoningEffort,
			AccessMode:      p.AccessMode,
			Status:          protocol.SessionIdle,
			Capabilities: protocol.Capabilities{
				CanSteer:            p.Harness == protocol.HarnessAntigravity,
				CanResume:           true,
				SupportsThinking:    true,
				SupportsApprovals:   true,
				SupportsModelSwitch: true,
				SupportsCancel:      true,
			},
			CreatedAt: time.Now().UTC(),
			UpdatedAt: time.Now().UTC(),
		}
		m.lastCreateSession = p
		m.sessions[sess.ID] = sess
		m.mu.Unlock()
		return sess, nil, false

	case protocol.MethodSessionGet:
		var p struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		sess, ok := m.sessions[p.SessionID]
		m.mu.Unlock()
		if !ok {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "not found", nil), false
		}
		return sess, nil, false

	case protocol.MethodSessionDigest:
		var p struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		sess := m.sessions[p.SessionID]
		m.mu.Unlock()
		return protocol.SessionDigest{
			SessionID: p.SessionID,
			LastSeq:   sess.LastSeq,
			Status:    sess.Status,
			Title:     sess.Title,
			Summary:   "digest-ok",
			UpdatedAt: time.Now().UTC(),
		}, nil, false

	case protocol.MethodSessionRename:
		var p struct {
			SessionID string `json:"session_id"`
			Title     string `json:"title"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		s := m.sessions[p.SessionID]
		s.Title = p.Title
		m.sessions[p.SessionID] = s
		m.mu.Unlock()
		return s, nil, false

	case protocol.MethodTurnQueue:
		var p protocol.QueueTurnParams
		_ = json.Unmarshal(params, &p)
		qID := fmt.Sprintf("q-%d", len(p.Prompt))
		m.appendEvent(p.SessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:     qID,
			SessionID:   p.SessionID,
			Prompt:      p.Prompt,
			Attachments: p.Attachments,
			Action:      "queued",
			Position:    1,
		})
		return protocol.QueueTurnResult{
			QueueID:   qID,
			SessionID: p.SessionID,
			Position:  1,
		}, nil, false

	case protocol.MethodTurnDequeue:
		var p protocol.DequeueTurnParams
		_ = json.Unmarshal(params, &p)
		m.appendEvent(p.SessionID, "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:   p.QueueID,
			SessionID: p.SessionID,
			Action:    "dequeued",
		})
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodPlanUpdate:
		var p protocol.UpdatePlanParams
		_ = json.Unmarshal(params, &p)
		payload := protocol.PlanUpdatedPayload{Steps: p.Steps}
		m.appendEvent(p.SessionID, "", protocol.EventPlanUpdated, payload)
		return payload, nil, false

	case protocol.MethodSessionSetHarness:
		var p protocol.SetSessionHarnessParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastSetHarness = p
		sess, ok := m.sessions[p.SessionID]
		if !ok {
			m.mu.Unlock()
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", nil), false
		}
		sess.Harness = p.Harness
		if p.Model != "" {
			sess.Model = p.Model
		}
		if p.ReasoningEffort != "" {
			sess.ReasoningEffort = p.ReasoningEffort
		}
		sess.Capabilities = protocol.Capabilities{
			CanSteer:            p.Harness == protocol.HarnessAntigravity,
			CanResume:           true,
			SupportsThinking:    p.Harness != protocol.HarnessPTY,
			SupportsApprovals:   true,
			SupportsModelSwitch: p.Harness != protocol.HarnessPTY,
			SupportsCancel:      true,
		}
		sess.UpdatedAt = time.Now().UTC()
		m.sessions[sess.ID] = sess
		m.mu.Unlock()
		return sess, nil, false

	case protocol.MethodSessionMoveWorktree:
		var p protocol.MoveSessionWorktreeParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastMoveParams = p
		sess, ok := m.sessions[p.SessionID]
		if !ok {
			m.mu.Unlock()
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", nil), false
		}
		wtID := p.WorktreeID
		if wtID == "" && p.CreateWorktree {
			wtID = "wt-moved-auto"
		}
		sess.WorktreeID = wtID
		sess.UpdatedAt = time.Now().UTC()
		m.sessions[sess.ID] = sess
		m.mu.Unlock()
		return sess, nil, false

	case protocol.MethodSessionHandoffPreview:
		var p protocol.HandoffPreviewParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastHandoffParams = p
		sess := m.sessions[p.SessionID]
		m.mu.Unlock()
		capTokens := p.TokenCap
		if capTokens <= 0 {
			capTokens = 4000
		}
		return protocol.ContextHandoffPacket{
			SourceSessionID: p.SessionID,
			SourceHarness:   sess.Harness,
			TargetHarness:   p.TargetHarness,
			Mode:            "full",
			FromSeq:         p.AfterSeq,
			ToSeq:           12,
			TokenCap:        capTokens,
			EstimatedTokens: 640,
			IncludedItems:   6,
			OriginalRequest: "Implement cross-harness handoff",
			ChangedFiles:    []string{"internal/client/pool.go", "pkg/mobile/bridge.go"},
			PlanSteps:       []protocol.PlanStep{{ID: "s1", Title: "Add RPC wrappers", Status: "done"}},
			PromptText:      "Portable handoff summary for " + string(p.TargetHarness),
			GeneratedAt:     time.Now().UTC(),
		}, nil, false

	case protocol.MethodSessionCommands:
		var p protocol.ListSessionCommandsParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastSessionCommands = p
		fn := m.onSessionCommands
		m.mu.Unlock()
		if fn == nil {
			return []protocol.SlashCommand{}, nil, false
		}
		cmds, rpcErr := fn(p)
		return cmds, rpcErr, false

	case protocol.MethodHarnessRefreshModels:
		var p protocol.RefreshHarnessModelsParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastRefreshModels = p
		fn := m.onRefreshModels
		cur := append([]protocol.HarnessInfo(nil), m.harnesses...)
		m.mu.Unlock()
		if fn != nil {
			res, rpcErr := fn(p)
			if rpcErr != nil {
				return nil, rpcErr, false
			}
			m.mu.Lock()
			m.harnesses = append([]protocol.HarnessInfo(nil), res...)
			m.mu.Unlock()
			return res, nil, false
		}
		return cur, nil, false

	case protocol.MethodSessionArchive:
		var p struct {
			SessionID string `json:"session_id"`
			Archived  bool   `json:"archived"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.archived[p.SessionID] = p.Archived
		if sess, ok := m.sessions[p.SessionID]; ok {
			sess.Archived = p.Archived
			m.sessions[p.SessionID] = sess
		}
		m.mu.Unlock()
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodSessionSetModel:
		var p map[string]any
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastSetModelParams = p
		if sid, _ := p["session_id"].(string); sid != "" {
			if sess, ok := m.sessions[sid]; ok {
				if mod, _ := p["model"].(string); mod != "" {
					sess.Model = mod
				}
				if eff, _ := p["reasoning_effort"].(string); eff != "" {
					sess.ReasoningEffort = eff
				}
				m.sessions[sid] = sess
			}
		}
		m.mu.Unlock()
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodSessionSetAccessMode:
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodMemoryList:
		var p protocol.MemoryListParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		var out []protocol.MemoryRecord
		for _, rec := range m.memories {
			if p.ProjectID != "" && rec.ProjectID != p.ProjectID {
				continue
			}
			if p.SessionID != "" && rec.SessionID != p.SessionID {
				continue
			}
			if p.Scope != "" && rec.Scope != p.Scope {
				continue
			}
			out = append(out, rec)
		}
		m.mu.Unlock()
		return out, nil, false

	case protocol.MethodMemoryUpsert:
		var p protocol.MemoryUpsertParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		updated := false
		for i := range m.memories {
			if m.memories[i].ProjectID == p.ProjectID &&
				m.memories[i].SessionID == p.SessionID &&
				m.memories[i].Scope == p.Scope &&
				m.memories[i].Key == p.Key {
				m.memories[i].Content = p.Content
				m.memories[i].Tags = append([]string(nil), p.Tags...)
				m.memories[i].UpdatedAt = time.Now().UTC()
				updated = true
				break
			}
		}
		if !updated {
			m.memories = append(m.memories, protocol.MemoryRecord{
				ID:        fmt.Sprintf("mem-%d", len(m.memories)+1),
				ProjectID: p.ProjectID,
				SessionID: p.SessionID,
				Scope:     p.Scope,
				Key:       p.Key,
				Content:   p.Content,
				Tags:      append([]string(nil), p.Tags...),
				UpdatedAt: time.Now().UTC(),
			})
		}
		m.mu.Unlock()
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodTurnStart:
		if m.onTurnStart != nil {
			if res, rpcErr, handled := m.onTurnStart(params); handled {
				return res, rpcErr, false
			}
		}
		if m.dropTurnStarts.Load() {
			// Simulate abrupt TCP disconnect before server persists the turn!
			return nil, nil, true
		}
		var p struct {
			protocol.StartTurnParams
			ClientMsgID string `json:"client_msg_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.appendEvent(p.SessionID, "turn-live", protocol.EventTurnStarted, map[string]any{
			"turn_id":       "turn-live",
			"prompt":        p.Prompt,
			"attachments":   p.Attachments,
			"client_msg_id": p.ClientMsgID,
		})
		return map[string]any{"turn_id": "turn-live"}, nil, false

	case protocol.MethodTurnSteer:
		if m.dropTurnSteers.Load() {
			return nil, nil, true
		}
		var p struct {
			protocol.SteerTurnParams
			ClientMsgID string `json:"client_msg_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.appendEvent(p.SessionID, p.TurnID, protocol.EventTurnSteered, map[string]any{
			"turn_id":       p.TurnID,
			"instruction":   p.Instruction,
			"annotations":   p.Annotations,
			"client_msg_id": p.ClientMsgID,
		})
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodTurnCancel, protocol.MethodTurnSubmitAnnotations:
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodApprovalList:
		var p struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		list := make([]protocol.ApprovalRequest, 0, len(m.approvals))
		for _, a := range m.approvals {
			if p.SessionID != "" && a.SessionID != p.SessionID {
				continue
			}
			list = append(list, a)
		}
		m.mu.Unlock()
		return list, nil, false

	case protocol.MethodApprovalRespond:
		var p protocol.RespondApprovalParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		delete(m.approvals, p.ApprovalID)
		m.mu.Unlock()
		m.appendEvent(p.SessionID, "", protocol.EventApprovalResolved, protocol.ApprovalResolution{
			ApprovalID: p.ApprovalID,
			SessionID:  p.SessionID,
			Decision:   p.Decision,
			Note:       p.Note,
			ResolvedAt: time.Now().UTC(),
		})
		return map[string]any{"ok": true}, nil, false

	case client.MethodAuthPairInvite:
		if m.pairing == nil {
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "no pairing", nil), false
		}
		b, err := m.pairing.CreateBundle(ctx)
		if err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil), false
		}
		return b, nil, false

	case client.MethodAuthPairedList:
		if m.pairing == nil {
			return []transport.PairedClient{}, nil, false
		}
		clients, _ := m.pairing.ListPairedClients(ctx)
		return clients, nil, false

	case client.MethodAuthPairedRevoke:
		var p struct {
			ClientID string `json:"client_id"`
			ID       string `json:"id"`
		}
		_ = json.Unmarshal(params, &p)
		targetID := p.ClientID
		if targetID == "" {
			targetID = p.ID
		}
		if m.pairing != nil {
			if err := m.pairing.RevokePairedClient(ctx, targetID); err != nil {
				var rpcErr *protocol.RPCError
				if errors.As(err, &rpcErr) {
					return nil, rpcErr, false
				}
			}
		}
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodPTYOpen:
		wsPath := m.ptyOpenWSPath
		if wsPath == "" {
			wsPath = "/ws/pty/pty-01"
		}
		return protocol.PTYOpenResult{
			PTYID:  "pty-01",
			WSPath: wsPath,
		}, nil, false

	case protocol.MethodPTYResize:
		var p protocol.PTYResizeParams
		_ = json.Unmarshal(params, &p)
		m.ptyResizeCols.Store(uint32(p.Cols))
		m.ptyResizeRows.Store(uint32(p.Rows))
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodPTYClose:
		m.ptyClosed.Store(true)
		if m.ptyCloseErr != nil {
			return nil, m.ptyCloseErr, false
		}
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodPeerList:
		var p protocol.PeerListParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		fn := m.onPeerList
		m.mu.Unlock()
		if fn == nil {
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "peer.list unsupported", nil), false
		}
		res, rpcErr := fn(p)
		return res, rpcErr, false

	case protocol.MethodPeerMessages:
		var p protocol.PeerMessagesParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		fn := m.onPeerMessages
		m.mu.Unlock()
		if fn == nil {
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "peer.messages unsupported", nil), false
		}
		res, rpcErr := fn(p)
		return res, rpcErr, false

	case protocol.MethodPeerPolicyGet:
		var p protocol.PeerPolicyGetParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		fn := m.onPeerPolicyGet
		m.mu.Unlock()
		if fn == nil {
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "peer.policy_get unsupported", nil), false
		}
		res, rpcErr := fn(p)
		return res, rpcErr, false

	case protocol.MethodPeerPolicySet:
		var p protocol.PeerPolicySetParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		fn := m.onPeerPolicySet
		m.mu.Unlock()
		if fn == nil {
			return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "peer.policy_set unsupported", nil), false
		}
		res, rpcErr := fn(p)
		return res, rpcErr, false

	default:
		return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "unknown method: "+method, nil), false
	}
}

func startMockHTTPServer(t *testing.T, mock *mockDaemonServer) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.Handle("/ws", transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(mock.staticToken),
		mock.serveStream,
	))
	mux.HandleFunc("/ws/pty/pty-01", func(w http.ResponseWriter, r *http.Request) {
		if err := transport.StaticBearerAuth(mock.staticToken)(r); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()

		_ = c.Write(r.Context(), websocket.MessageBinary, []byte("prompt$ "))
		for {
			_, in, err := c.Read(r.Context())
			if err != nil {
				return
			}
			// Echo uppercased bytes to verify bidirectional binary framing.
			_ = c.Write(r.Context(), websocket.MessageBinary, bytes.ToUpper(in))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// -----------------------------------------------------------------------------
// Helper Child Process for EnsureLocalDaemon Auto-Spawn Test
// -----------------------------------------------------------------------------

func TestHelperFakeSkeind(t *testing.T) {
	if os.Getenv("SKEIN_TEST_HELPER_DAEMON") != "1" {
		return
	}

	homeDir := strings.TrimSpace(*helperHomeDir)
	for i := 0; homeDir == "" && i < len(os.Args); i++ {
		if os.Args[i] == "-home" && i+1 < len(os.Args) {
			homeDir = os.Args[i+1]
			break
		}
	}
	if homeDir == "" {
		os.Exit(2)
	}

	token, err := transport.GenerateBearerToken()
	if err != nil {
		os.Exit(3)
	}
	mock := newMockDaemonServer("host-local", "spawned-local", token, nil)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(4)
	}

	stopCh := make(chan struct{})
	var stopOnce sync.Once
	triggerStop := func() { stopOnce.Do(func() { close(stopCh) }) }

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/shutdown", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		triggerStop()
	})
	mux.Handle("/ws", transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(token),
		mock.serveStream,
	))

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()

	addr := ln.Addr().String()
	if err := config.WriteDaemonEndpoint(homeDir, protocol.DaemonEndpointFile{
		PID:           os.Getpid(),
		ListenAddr:    addr,
		WSURL:         "ws://" + addr + "/ws",
		Token:         token,
		DaemonVersion: "0.1.0-spawned",
		SchemaVersion: protocol.SchemaVersion,
		StartedAt:     time.Now().UTC(),
	}); err != nil {
		os.Exit(5)
	}

	select {
	case <-stopCh:
	case <-time.After(6 * time.Second):
	}
	_ = srv.Close()
	os.Exit(0)
}

// -----------------------------------------------------------------------------
// Verification 1: Local Auto-Discovery/Spawn, Multi-Page Replay, IsSyncing Gate,
// and Live Projection of all 16 EventTypes
// -----------------------------------------------------------------------------

func TestEnsureLocalDaemonAutoSpawnAndProbe(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("SKEIN_TEST_HELPER_DAEMON", "1")

	ep, err := client.EnsureLocalDaemon(context.Background(), homeDir, []string{
		os.Args[0],
		"-test.run=^TestHelperFakeSkeind$",
	})
	if err != nil {
		t.Fatalf("EnsureLocalDaemon auto-spawn failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = http.Get("http://" + ep.ListenAddr + "/shutdown")
	})

	if ep.DaemonVersion != "0.1.0-spawned" || ep.Token == "" {
		t.Fatalf("unexpected spawned DaemonEndpointFile: %+v", ep)
	}

	// Subsequent EnsureLocalDaemon call must hit /healthz fast-path without spawning again.
	ep2, err := client.EnsureLocalDaemon(context.Background(), homeDir, []string{"non-existent-binary"})
	if err != nil {
		t.Fatalf("EnsureLocalDaemon fast-path failed: %v", err)
	}
	if ep2.ListenAddr != ep.ListenAddr || ep2.Token != ep.Token {
		t.Fatalf("expected identical endpoint from fast-path, got %+v vs %+v", ep2, ep)
	}

	pool := client.NewPool(client.PoolOptions{})
	defer pool.Close()

	st, err := pool.ConnectLocal(context.Background(), homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal failed: %v", err)
	}
	if st.Phase != client.PhaseLive || !st.Host.Connected {
		t.Fatalf("expected PhaseLive + Connected, got %+v", st)
	}
}

func TestEnsureLocalDaemonFailsFastOnPrematureExit(t *testing.T) {
	homeDir := t.TempDir()
	start := time.Now()
	_, err := client.EnsureLocalDaemon(context.Background(), homeDir, []string{
		os.Args[0],
		"-test.run=^TestNonExistentHelperThatExitsImmediately$",
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected EnsureLocalDaemon to fail when spawned helper exits without writing daemon.json")
	}
	if elapsed > 4*time.Second {
		t.Fatalf("expected fast failure on premature exit, took %s (err=%v)", elapsed, err)
	}
}

func TestMultiPageReplaySyncingGateAndLiveProjection(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-local", "workstation", token, nil)
	mock.replayPageMax = 3 // Force multi-page replay across 10 pre-existing events!

	// Seed 10 historical events covering canonical EventTypes prior to client connect.
	mock.appendEvent("sess-1", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		HostID:    "host-local",
		Title:     "Initial Thread",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
	})
	mock.appendEvent("sess-1", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		HostID:    "host-local",
		Title:     "Updated Thread",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionRunning,
	})
	mock.appendEvent("sess-1", "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1",
		Prompt: "Audit transport security",
	})
	mock.appendEvent("sess-1", "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-1",
		Delta:     "Checking TLS 1.3 ",
	})
	mock.appendEvent("sess-1", "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-1",
		Delta:      "leaf fingerprint.",
		DurationMs: 850,
		Completed:  true,
	})
	mock.appendEvent("sess-1", "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "read_file",
		Kind:       "read",
		Status:     "running",
	})
	mock.appendEvent("sess-1", "t1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-1",
		Status:      "done",
		OutputDelta: "289 lines",
		Additions:   4,
	})
	mock.appendEvent("sess-1", "t1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "wl-1",
		Kind:      "edit",
		Title:     "Edited wss.go",
		FilePaths: []string{"internal/transport/wss.go"},
		Additions: 12,
		Deletions: 2,
		Status:    "done",
	})
	mock.appendEvent("sess-1", "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-1",
		Role:      protocol.RoleAssistant,
		Delta:     "Completed ",
	})
	mock.appendEvent("sess-1", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-1",
		Role:      protocol.RoleAssistant,
		Content:   "Completed Ed25519 certificate pinning check.",
	})

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var (
		phaseMu          sync.Mutex
		observedPhases   []client.ConnectionPhase
		syncingConfirmed bool
		approvalBlocked  bool
	)

	var pool *client.Pool
	pool = client.NewPool(client.PoolOptions{
		OnPhaseChange: func(st client.HostState) {
			phaseMu.Lock()
			observedPhases = append(observedPhases, st.Phase)
			phaseMu.Unlock()
		},
	})
	defer pool.Close()

	mock.onReplayPage = func(_ uint64) {
		if pool.IsSyncing("host-local") {
			phaseMu.Lock()
			syncingConfirmed = true
			phaseMu.Unlock()

			// Verify RespondApproval is strictly gated while PhaseSyncingSeq is active!
			err := pool.RespondApproval(context.Background(), "host-local", protocol.RespondApprovalParams{
				ApprovalID: "stale-appr",
				SessionID:  "sess-1",
				Decision:   protocol.DecisionApproveOnce,
			})
			if err != nil {
				phaseMu.Lock()
				approvalBlocked = true
				phaseMu.Unlock()
			}
		}
	}

	var notifyCount atomic.Int32
	unsub := pool.Subscribe(func() {
		notifyCount.Add(1)
	})
	defer unsub()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-local",
		Name:    "workstation",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	phaseMu.Lock()
	gotPhases := append([]client.ConnectionPhase(nil), observedPhases...)
	wasSyncing := syncingConfirmed
	wasBlocked := approvalBlocked
	phaseMu.Unlock()

	if !wasSyncing || !wasBlocked {
		t.Fatalf("expected IsSyncing=true and RespondApproval blocked during replay, got syncing=%v blocked=%v", wasSyncing, wasBlocked)
	}
	if pool.IsSyncing("host-local") {
		t.Fatalf("expected IsSyncing=false once PhaseLive is reached")
	}

	hasConnecting := false
	hasSyncing := false
	hasLive := false
	for _, ph := range gotPhases {
		switch ph {
		case client.PhaseConnectingLocal:
			hasConnecting = true
		case client.PhaseSyncingSeq:
			hasSyncing = true
		case client.PhaseLive:
			hasLive = true
		}
	}
	if !hasConnecting || !hasSyncing || !hasLive {
		t.Fatalf("missing expected phase transitions in %v", gotPhases)
	}

	// Now push remaining canonical EventTypes live via events.push:
	// diff.updated, plan.updated, approval.requested, approval.resolved, turn.completed, session.error
	mock.appendEvent("sess-1", "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-1",
		Patch:          "@@ -1,2 +1,3 @@",
		TotalAdditions: 12,
		TotalDeletions: 2,
	})
	mock.appendEvent("sess-1", "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "s1", Title: "Verify TLS pinning", Status: "done"},
			{ID: "s2", Title: "Verify Relay fallback", Status: "in_progress"},
		},
	})
	mock.appendEvent("sess-1", "t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-live-1",
		SessionID:  "sess-1",
		TurnID:     "t1",
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC(),
	})

	waitForCondition(t, 2*time.Second, func() bool {
		snap := pool.Snapshot()
		return len(snap.AllApprovals()) == 1 && len(snap.Plans["sess-1"]) == 2
	})

	snapMid := pool.Snapshot()
	if snapMid.Sessions["sess-1"].Status != protocol.SessionWaitingApproval {
		t.Fatalf("expected SessionWaitingApproval, got %s", snapMid.Sessions["sess-1"].Status)
	}
	if diff, ok := snapMid.DiffForWorktree("wt-1"); !ok || diff.TotalAdditions != 12 {
		t.Fatalf("unexpected diff projection: %+v (ok=%v)", diff, ok)
	}

	// Resolve approval via typed RPC wrapper (server emits EventApprovalResolved).
	if err := pool.RespondApproval(context.Background(), "host-local", protocol.RespondApprovalParams{
		ApprovalID: "appr-live-1",
		SessionID:  "sess-1",
		Decision:   protocol.DecisionApproveOnce,
	}); err != nil {
		t.Fatalf("RespondApproval in PhaseLive: %v", err)
	}

	mock.appendEvent("sess-1", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t1",
		StopReason: "end_turn",
		DurationMs: 2100,
		Usage:      &protocol.TokenUsage{InputTokens: 500, OutputTokens: 120},
	})
	mock.appendEvent("sess-1", "t1", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "transient warning", nil),
		Recoverable: true,
	})

	waitForCondition(t, 2*time.Second, func() bool {
		snap := pool.Snapshot()
		tl := snap.Timelines["sess-1"]
		return tl != nil && tl.LastError != nil && len(snap.AllApprovals()) == 0
	})

	snap := pool.Snapshot()
	tl := snap.Timelines["sess-1"]
	if len(tl.Messages) != 2 {
		t.Fatalf("expected exactly 2 deduplicated canonical messages, got %d: %+v", len(tl.Messages), tl.Messages)
	}
	if tl.Messages[1].Content != "Completed Ed25519 certificate pinning check." || tl.Messages[1].Streaming {
		t.Fatalf("unexpected assistant message state: %+v", tl.Messages[1])
	}
	if len(tl.Thoughts) != 1 || tl.Thoughts[0].Content != "Checking TLS 1.3 leaf fingerprint." || !tl.Thoughts[0].Completed {
		t.Fatalf("unexpected thought projection: %+v", tl.Thoughts)
	}
	if len(tl.WorkLog) != 1 || tl.WorkLog[0].Title != "Edited wss.go" {
		t.Fatalf("unexpected worklog projection: %+v", tl.WorkLog)
	}
	if len(tl.ToolCalls) != 1 || tl.ToolCalls[0].Status != "done" || tl.ToolCalls[0].Output != "289 lines" {
		t.Fatalf("unexpected toolcall projection: %+v", tl.ToolCalls)
	}
	if !tl.Turns["t1"].Completed || tl.Turns["t1"].Usage == nil || tl.Turns["t1"].Usage.OutputTokens != 120 {
		t.Fatalf("unexpected turn summary: %+v", tl.Turns["t1"])
	}
	if notifyCount.Load() == 0 {
		t.Fatalf("expected reactive Subscribe notifications")
	}
}

// -----------------------------------------------------------------------------
// Verification 2: Optimistic client_msg_id Deduplication + Unconfirmed DeliveryFailed
// Marking After Reconnect Catch-up + RetryOptimistic
// -----------------------------------------------------------------------------

func TestOptimisticMessageReconciliationAndDeliveryFailedRetry(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-local", "workstation", token, nil)
	mock.appendEvent("sess-opt", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-opt",
		HostID: "host-local",
		Title:  "Optimistic Test",
		Status: protocol.SessionIdle,
	})
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-local",
		Name:    "workstation",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Part A: Live optimistic turn + steer reconciliation by client_msg_id (zero duplicates).
	cmsgID, err := pool.StartTurn(context.Background(), "host-local", protocol.StartTurnParams{
		SessionID: "sess-opt",
		Prompt:    "Implement gapless replay",
	}, "cmsg-live-01")
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	if cmsgID != "cmsg-live-01" {
		t.Fatalf("expected cmsg-live-01, got %q", cmsgID)
	}

	steerID, err := pool.SteerTurn(context.Background(), "host-local", protocol.SteerTurnParams{
		SessionID:   "sess-opt",
		TurnID:      "turn-live",
		Instruction: "Keep zero mygo imports",
	}, "cmsg-steer-01")
	if err != nil {
		t.Fatalf("SteerTurn: %v", err)
	}
	if steerID != "cmsg-steer-01" {
		t.Fatalf("expected cmsg-steer-01, got %q", steerID)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		tl := pool.Snapshot().Timelines["sess-opt"]
		return tl != nil && len(tl.Optimistic) == 0 && len(tl.Messages) == 2
	})

	tl := pool.Snapshot().Timelines["sess-opt"]
	if tl.Messages[0].ClientMsgID != "cmsg-live-01" || tl.Messages[1].ClientMsgID != "cmsg-steer-01" || !tl.Messages[1].Steered {
		t.Fatalf("unexpected reconciled messages: %+v", tl.Messages)
	}

	// Part B: Drop connection mid-StartTurn BEFORE server commits EventTurnStarted.
	mock.dropTurnStarts.Store(true)
	unconfirmedID, startErr := pool.StartTurn(context.Background(), "host-local", protocol.StartTurnParams{
		SessionID: "sess-opt",
		Prompt:    "Message lost during sudden disconnect",
	}, "cmsg-lost-02")
	if startErr == nil {
		t.Fatalf("expected transport error when server drops mid-turn")
	}
	if unconfirmedID != "cmsg-lost-02" {
		t.Fatalf("expected cmsg-lost-02, got %q", unconfirmedID)
	}

	// Seed another unrelated server event while client is disconnected so reconnect runs PhaseSyncingSeq!
	mock.appendEvent("sess-opt", "turn-live", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-after-drop",
		Kind:    "command",
		Title:   "Background check",
		Status:  "done",
	})

	// Reconnect: after_seq catch-up reaches PhaseLive without seeing cmsg-lost-02 -> DeliveryFailed = true!
	mock.dropTurnStarts.Store(false)
	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("reconnect ConnectHost: %v", err)
	}

	tlAfterReconnect := pool.Snapshot().Timelines["sess-opt"]
	if len(tlAfterReconnect.Optimistic) != 1 {
		t.Fatalf("expected 1 unconfirmed optimistic message, got %+v", tlAfterReconnect.Optimistic)
	}
	if !tlAfterReconnect.Optimistic[0].DeliveryFailed || tlAfterReconnect.Optimistic[0].ClientMsgID != "cmsg-lost-02" {
		t.Fatalf("expected DeliveryFailed=true on cmsg-lost-02, got %+v", tlAfterReconnect.Optimistic[0])
	}

	// Part C: RetryOptimistic re-sends with original client_msg_id and reconciles cleanly!
	if err := pool.RetryOptimistic(context.Background(), "cmsg-lost-02"); err != nil {
		t.Fatalf("RetryOptimistic: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		cur := pool.Snapshot().Timelines["sess-opt"]
		return cur != nil && len(cur.Optimistic) == 0 && len(cur.Messages) == 3
	})
}

// -----------------------------------------------------------------------------
// Verification 3 & 4: Direct WSS -> E2EE Relay Fallback + Pairing Exchange +
// Security Gate Blocking Fallback on ErrCertFingerprintMismatch & ErrRelayE2EEAuthFailed
// -----------------------------------------------------------------------------

func TestDirectWSSUnreachableFallsBackToE2EERelayWithPairing(t *testing.T) {
	// 1. Spin up mock yetone/alma-relay blind-forwarding server.
	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayURL := relaySrv.URL()

	// 2. Generate host X25519 identity + Ed25519 TLS identity + PairingManager.
	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}
	_, certFP, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity: %v", err)
	}

	// Pick an unused closed local port so direct WSS immediately fails as unreachable!
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	unreachableWSS := fmt.Sprintf("wss://%s/ws", closedLn.Addr().String())
	_ = closedLn.Close()

	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:                "host-lab-gpu",
		HostName:              "lab-gpu",
		WSSURL:                unreachableWSS,
		CertFingerprintSHA256: certFP,
		Relay: &protocol.RelayEndpoint{
			RelayURL:            relayURL,
			RouteID:             relayID.RouteID,
			HostPublicKeyX25519: relayID.PublicKeyX25519,
		},
		DaemonVersion: "0.1.0-relay",
	}, nil)

	bundle, err := pm.CreateBundle(context.Background())
	if err != nil {
		t.Fatalf("CreateBundle: %v", err)
	}

	mock := newMockDaemonServer("host-lab-gpu", "lab-gpu", "", pm)

	// Start outbound host listener bound to alma-relay (matching skeind's serveOutboundRelayLoop).
	hostCtx, cancelHost := context.WithCancel(context.Background())
	hostDone := make(chan struct{})
	go func() {
		defer close(hostDone)
		serveRelayHostLoop(hostCtx, relayURL, relayID, mock.serveStream)
	}()
	t.Cleanup(func() {
		cancelHost()
		<-hostDone
	})

	// Wait until host agent is registered on relaySrv.
	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for outbound alma-relay agent registration")
	}

	var (
		mu     sync.Mutex
		phases []client.ConnectionPhase
	)
	pool := client.NewPool(client.PoolOptions{
		WSSDialTimeout: 500 * time.Millisecond,
		OnPhaseChange: func(st client.HostState) {
			mu.Lock()
			phases = append(phases, st.Phase)
			mu.Unlock()
		},
	})
	defer pool.Close()

	hostInfo, err := pool.RegisterPairingBundle(bundle)
	if err != nil {
		t.Fatalf("RegisterPairingBundle: %v", err)
	}
	if got := pool.PendingOneTimeCode(hostInfo.ID); got != bundle.OneTimeCode {
		t.Fatalf("expected pending code %q, got %q", bundle.OneTimeCode, got)
	}

	if err := pool.ConnectHost(context.Background(), hostInfo.ID); err != nil {
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && rpcErr != nil {
			t.Fatalf("ConnectHost via Relay fallback failed: %v (args=%+v)", err, rpcErr.Args)
		}
		t.Fatalf("ConnectHost via Relay fallback failed: %v", err)
	}

	if got := pool.PendingOneTimeCode(hostInfo.ID); got != "" {
		t.Fatalf("expected PendingOneTimeCode cleared after auth.pair, got %q", got)
	}

	st, ok := pool.HostState(hostInfo.ID)
	if !ok || st.Phase != client.PhaseLive || st.ActiveMode != protocol.TransportRelay || !st.Host.Connected {
		t.Fatalf("expected PhaseLive on TransportRelay, got %+v", st)
	}

	mu.Lock()
	gotPhases := append([]client.ConnectionPhase(nil), phases...)
	mu.Unlock()

	expectedOrder := []client.ConnectionPhase{
		client.PhaseConnectingWSS,
		client.PhaseFallbackRelay,
		client.PhaseLive,
	}
	if !containsSubsequence(gotPhases, expectedOrder) {
		t.Fatalf("expected phase progression %v, got %v", expectedOrder, gotPhases)
	}
}

func TestSecurityGateWSSCertMismatchNeverFallsBackToRelay(t *testing.T) {
	// 1. Start a live alma-relay + host listener to prove fallback WOULD succeed if attempted.
	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayURL := relaySrv.URL()

	relayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

	// 2. Start a real TLS 1.3 WSS server presenting an unexpected (MITM) Ed25519 certificate!
	actualCert, actualFP, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity actual: %v", err)
	}
	_, expectedPinnedFP, err := transport.EnsureTLSIdentity(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureTLSIdentity expected: %v", err)
	}

	mock := newMockDaemonServer("host-mitm", "mitm-box", "tok-unused", nil)
	wssSrv := httptest.NewUnstartedServer(transport.NewWSServerHandler(protocol.TransportWSS, nil, mock.serveStream))
	wssSrv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{actualCert},
	}
	wssSrv.StartTLS()
	t.Cleanup(wssSrv.Close)
	wssURL := "wss://" + strings.TrimPrefix(wssSrv.URL, "https://") + "/ws"

	hostCtx, cancelHost := context.WithCancel(context.Background())
	hostDone := make(chan struct{})
	var relayContacted atomic.Bool
	go func() {
		defer close(hostDone)
		serveRelayHostLoop(hostCtx, relayURL, relayID, func(ctx context.Context, s transport.Stream) {
			relayContacted.Store(true)
			mock.serveStream(ctx, s)
		})
	}()
	t.Cleanup(func() {
		cancelHost()
		<-hostDone
	})
	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for outbound alma-relay agent registration")
	}

	var (
		mu     sync.Mutex
		phases []client.ConnectionPhase
	)
	pool := client.NewPool(client.PoolOptions{
		OnPhaseChange: func(st client.HostState) {
			mu.Lock()
			phases = append(phases, st.Phase)
			mu.Unlock()
		},
	})
	defer pool.Close()

	hostID := "host-mitm"
	if err := pool.AddHost(protocol.HostInfo{
		ID:                    hostID,
		Name:                  "mitm-box",
		Mode:                  protocol.TransportWSS,
		Address:               wssURL,
		CertFingerprintSHA256: expectedPinnedFP,
		RelayURL:              relayURL,
		RelayRouteID:          relayID.RouteID,
		HostPublicKeyX25519:   relayID.PublicKeyX25519,
	}, "tok-unused"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	connErr := pool.ConnectHost(context.Background(), hostID)
	if connErr == nil {
		t.Fatalf("expected ErrCertFingerprintMismatch, got nil")
	}

	var rpcErr *protocol.RPCError
	if !errors.As(connErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected ErrCertFingerprintMismatch, got %v", connErr)
	}
	if relayContacted.Load() {
		t.Fatalf("CRITICAL SECURITY VIOLATION: Relay fallback was contacted after WSS certificate mismatch!")
	}

	mu.Lock()
	for _, ph := range phases {
		if ph == client.PhaseFallbackRelay {
			mu.Unlock()
			t.Fatalf("CRITICAL SECURITY VIOLATION: emitted PhaseFallbackRelay on certificate mismatch: %v", phases)
		}
	}
	mu.Unlock()

	st, ok := pool.HostState(hostID)
	if !ok || st.Phase != client.PhaseDisconnected || st.LastError == nil {
		t.Fatalf("expected PhaseDisconnected with LastError, got %+v", st)
	}
	if st.LastError.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected LastError %s, got %+v", protocol.ErrCertFingerprintMismatch, st.LastError)
	}
	if st.LastError.Args["expected"] != expectedPinnedFP || st.LastError.Args["actual"] != actualFP || st.LastError.Args["host"] == "" {
		t.Fatalf("expected LastError.Args {host, expected, actual}, got %+v", st.LastError.Args)
	}
}

func TestRelayE2EEAuthFailedSurfacesStructuredErrorWithoutLooping(t *testing.T) {
	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayURL := relaySrv.URL()

	actualRelayID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity actual: %v", err)
	}
	wrongPinnedID, err := transport.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity wrong: %v", err)
	}

	mock := newMockDaemonServer("host-relay-spoof", "relay-spoof", "tok", nil)
	hostCtx, cancelHost := context.WithCancel(context.Background())
	hostDone := make(chan struct{})
	go func() {
		defer close(hostDone)
		serveRelayHostLoop(hostCtx, relayURL, actualRelayID, mock.serveStream)
	}()
	t.Cleanup(func() {
		cancelHost()
		<-hostDone
	})
	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for outbound alma-relay agent registration")
	}

	pool := client.NewPool(client.PoolOptions{})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:                  "host-relay-spoof",
		Name:                "relay-spoof",
		Mode:                protocol.TransportRelay,
		Address:             relayURL,
		RelayURL:            relayURL,
		RelayRouteID:        actualRelayID.RouteID,
		HostPublicKeyX25519: wrongPinnedID.PublicKeyX25519,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	err = pool.ConnectHost(context.Background(), "host-relay-spoof")
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
		t.Fatalf("expected ErrRelayE2EEAuthFailed, got %v", err)
	}

	st, _ := pool.HostState("host-relay-spoof")
	if st.Phase != client.PhaseDisconnected || st.LastError == nil || st.LastError.ErrorCode != protocol.ErrRelayE2EEAuthFailed {
		t.Fatalf("unexpected HostState after E2EE auth failure: %+v", st)
	}
	if st.LastError.Args["expected"] != wrongPinnedID.PublicKeyX25519 || st.LastError.Args["actual"] != actualRelayID.PublicKeyX25519 {
		t.Fatalf("unexpected E2EE error Args: %+v", st.LastError.Args)
	}
}

// -----------------------------------------------------------------------------
// Verification 5: Typed RPC Wrappers & PTYConn (io.ReadWriteCloser + Resize)
// -----------------------------------------------------------------------------

func TestTypedRPCWrappersAndPTYConn(t *testing.T) {
	token, _ := transport.GenerateBearerToken()
	pm := transport.NewPairingManager(transport.PairingConfig{
		HostID:        "host-local",
		HostName:      "workstation",
		WSSURL:        "wss://127.0.0.1:49280/ws",
		DaemonVersion: "0.1.0",
	}, nil)
	mock := newMockDaemonServer("host-local", "workstation", token, pm)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer pool.Close()

	_ = pool.AddHost(protocol.HostInfo{
		ID:      "host-local",
		Name:    "workstation",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token)
	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	ctx := context.Background()

	// Projects
	proj, err := pool.OpenProject(ctx, "host-local", "/repo/skein", "skein")
	if err != nil || proj.ID != "proj-1" {
		t.Fatalf("OpenProject: %v, %+v", err, proj)
	}
	projs, err := pool.ListProjects(ctx, "host-local")
	if err != nil || len(projs) != 1 {
		t.Fatalf("ListProjects: %v, %+v", err, projs)
	}

	// Worktrees
	wt, err := pool.CreateWorktree(ctx, "host-local", client.CreateWorktreeParams{
		ProjectID:  proj.ID,
		Name:       "wt-feat",
		Branch:     "feat/client",
		BaseBranch: "main",
		Path:       "/tmp/wt-1",
	})
	if err != nil || wt.ID != "wt-1" || wt.BaseBranch != "main" {
		t.Fatalf("CreateWorktree: %v, %+v", err, wt)
	}
	mock.mu.Lock()
	gotWTCreate := mock.lastWorktreeCreate
	mock.mu.Unlock()
	if gotWTCreate.WorktreeDir != "/tmp/wt-1" || gotWTCreate.BaseRef != "main" {
		t.Fatalf("expected canonical worktree_dir and base_ref populated, got %+v", gotWTCreate)
	}
	wts, err := pool.ListWorktrees(ctx, "host-local", proj.ID)
	if err != nil || len(wts) != 1 {
		t.Fatalf("ListWorktrees: %v, %+v", err, wts)
	}
	diff, err := pool.DiffWorktree(ctx, "host-local", wt.ID)
	if err != nil || diff.TotalAdditions != 1 {
		t.Fatalf("DiffWorktree: %v, %+v", err, diff)
	}
	if err := pool.ApplyHunk(ctx, "host-local", wt.ID, diff.Patch); err != nil {
		t.Fatalf("ApplyHunk: %v", err)
	}
	if err := pool.RevertHunk(ctx, "host-local", wt.ID, diff.Patch); err != nil {
		t.Fatalf("RevertHunk: %v", err)
	}
	if err := pool.MergeWorktree(ctx, "host-local", client.MergeWorktreeParams{
		ProjectID:     proj.ID,
		WorktreeID:    wt.ID,
		Strategy:      "squash",
		CommitMessage: "feat(client): add multi-host pool",
	}); err != nil {
		t.Fatalf("MergeWorktree: %v", err)
	}

	// Sessions
	sess, err := pool.CreateSession(ctx, "host-local", protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		Title:      "Wave 3A",
		Harness:    protocol.HarnessAntigravity,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil || sess.ID != "sess-created" {
		t.Fatalf("CreateSession: %v, %+v", err, sess)
	}
	if _, err := pool.GetSession(ctx, "host-local", sess.ID); err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	digest, err := pool.GetSessionDigest(ctx, "host-local", sess.ID)
	if err != nil || digest.Summary != "digest-ok" {
		t.Fatalf("GetSessionDigest: %v, %+v", err, digest)
	}
	renamed, err := pool.RenameSession(ctx, "host-local", sess.ID, "Wave 3A Renamed")
	if err != nil || renamed.Title != "Wave 3A Renamed" {
		t.Fatalf("RenameSession: %v, %+v", err, renamed)
	}
	if err := pool.SetSessionModel(ctx, "host-local", sess.ID, "gemini-4-carbon"); err != nil {
		t.Fatalf("SetSessionModel: %v", err)
	}
	if err := pool.SetSessionAccessMode(ctx, "host-local", sess.ID, protocol.AccessAutoEdit); err != nil {
		t.Fatalf("SetSessionAccessMode: %v", err)
	}
	secondSess, err := pool.CreateSession(ctx, "host-local", protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		Title:      "Second Thread",
		Harness:    protocol.HarnessAntigravity,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil || secondSess.ID == "" || secondSess.ID == sess.ID {
		t.Fatalf("CreateSession (second): %v, %+v", err, secondSess)
	}
	sessions, err := pool.ListSessions(ctx, "host-local", proj.ID, false)
	if err != nil || len(sessions) < 2 {
		t.Fatalf("ListSessions: %v, %+v", err, sessions)
	}
	if err := pool.CancelTurn(ctx, "host-local", sess.ID, "t1"); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := pool.SubmitAnnotations(ctx, "host-local", protocol.SubmitAnnotationsParams{
		SessionID: sess.ID,
		Annotations: []protocol.InlineAnnotation{
			{ID: "ann-1", FilePath: "pool.go", Side: "new", Line: 42, Comment: "Looks solid"},
		},
	}); err != nil {
		t.Fatalf("SubmitAnnotations: %v", err)
	}
	if err := pool.ArchiveSession(ctx, "host-local", secondSess.ID, true); err != nil {
		t.Fatalf("ArchiveSession: %v", err)
	}

	// Remote Pairing management
	invite, err := pool.CreatePairInvite(ctx, "host-local")
	if err != nil || !strings.HasPrefix(invite.OneTimeCode, "SKN-") {
		t.Fatalf("CreatePairInvite: %v, %+v", err, invite)
	}
	if _, err := pm.Exchange(ctx, protocol.PairExchangeRequest{
		ClientName:     "pixel-9",
		ClientPlatform: "android",
		OneTimeCode:    invite.OneTimeCode,
	}); err != nil {
		t.Fatalf("pm.Exchange: %v", err)
	}
	paired, err := pool.ListPairedClients(ctx, "host-local")
	if err != nil || len(paired) != 1 {
		t.Fatalf("ListPairedClients: %v, %+v", err, paired)
	}
	if err := pool.RevokePairedClient(ctx, "host-local", paired[0].ID); err != nil {
		t.Fatalf("RevokePairedClient: %v", err)
	}

	// PTYConn (io.ReadWriteCloser + Resize(cols, rows uint16) error)
	ptyConn, err := pool.OpenPTY(ctx, "host-local", protocol.PTYOpenParams{
		ProjectID: proj.ID,
		Cols:      120,
		Rows:      36,
	})
	if err != nil {
		t.Fatalf("OpenPTY: %v", err)
	}
	var _ io.ReadWriteCloser = ptyConn

	// Read with tiny 3-byte buffer to verify leftover chunk buffering!
	greeting := readExact(t, ptyConn, len("prompt$ "))
	if string(greeting) != "prompt$ " {
		t.Fatalf("expected 'prompt$ ', got %q", string(greeting))
	}

	if _, err := ptyConn.Write([]byte("ls -la\n")); err != nil {
		t.Fatalf("ptyConn.Write: %v", err)
	}
	echoed := readExact(t, ptyConn, len("LS -LA\n"))
	if string(echoed) != "LS -LA\n" {
		t.Fatalf("expected 'LS -LA\\n', got %q", string(echoed))
	}

	if err := ptyConn.Resize(160, 48); err != nil {
		t.Fatalf("ptyConn.Resize: %v", err)
	}
	if mock.ptyResizeCols.Load() != 160 || mock.ptyResizeRows.Load() != 48 {
		t.Fatalf("expected resize 160x48, got %dx%d", mock.ptyResizeCols.Load(), mock.ptyResizeRows.Load())
	}

	mock.broadcastNotification(protocol.NotifyPTYExit, client.PTYExitNotification{
		PTYID:    ptyConn.PTYID(),
		ExitCode: 0,
	})
	waitForCondition(t, 2*time.Second, func() bool {
		_, exited := ptyConn.ExitStatus()
		return exited
	})

	if err := ptyConn.Close(); err != nil {
		t.Fatalf("ptyConn.Close: %v", err)
	}
	if !mock.ptyClosed.Load() {
		t.Fatalf("expected pty.close RPC sent on Close()")
	}

	if err := pool.RemoveWorktree(ctx, "host-local", proj.ID, wt.ID, true); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	if err := pool.RemoveProject(ctx, "host-local", proj.ID); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}

	// Zero mygo dependency check on internal/client
	depOut, err := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/internal/client").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps internal/client: %v\n%s", err, string(depOut))
	}
	if strings.Contains(string(depOut), "github.com/egoist/mygo") {
		t.Fatalf("internal/client MUST NOT import mygo:\n%s", string(depOut))
	}
}

func TestOfflineOptimisticImmediateFailureDismissAndAutoReconnect(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-auto", "autobox", token, nil)
	mock.appendEvent("sess-auto", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-auto",
		HostID: "host-auto",
		Title:  "Auto Reconnect Session",
		Status: protocol.SessionIdle,
	})
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{
		ReconnectSchedule: []time.Duration{25 * time.Millisecond, 50 * time.Millisecond},
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-auto",
		Name:    "autobox",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	// 1. P0-6: StartTurn and SteerTurn while disconnected MUST mark DeliveryFailed=true immediately,
	// preserving attachments and annotations on OptimisticMessage so pending/failed bubbles match delivered ones.
	startAtts := []protocol.ContextAttachment{{Kind: "file", Path: "cmd/skeind/main.go", StartLine: 12}}
	lostStartID, startErr := pool.StartTurn(context.Background(), "host-auto", protocol.StartTurnParams{
		SessionID:   "sess-auto",
		Prompt:      "Offline prompt",
		Attachments: startAtts,
	}, "cmsg-offline-1")
	if startErr == nil || lostStartID != "cmsg-offline-1" {
		t.Fatalf("expected error + cmsg-offline-1, got id=%q err=%v", lostStartID, startErr)
	}
	startAtts[0].Path = "mutated.go"
	steerAnns := []protocol.InlineAnnotation{{FilePath: "internal/client/pool.go", Line: 42, Comment: "Check edge case"}}
	lostSteerID, steerErr := pool.SteerTurn(context.Background(), "host-auto", protocol.SteerTurnParams{
		SessionID:   "sess-auto",
		TurnID:      "t1",
		Instruction: "Offline steer",
		Annotations: steerAnns,
	}, "cmsg-offline-2")
	if steerErr == nil || lostSteerID != "cmsg-offline-2" {
		t.Fatalf("expected error + cmsg-offline-2, got id=%q err=%v", lostSteerID, steerErr)
	}
	steerAnns[0].FilePath = "mutated_ann.go"
	tlOff := pool.Snapshot().Timelines["sess-auto"]
	if tlOff == nil || len(tlOff.Optimistic) != 2 || !tlOff.Optimistic[0].DeliveryFailed || !tlOff.Optimistic[1].DeliveryFailed {
		t.Fatalf("expected both offline optimistic messages immediately marked DeliveryFailed=true, got %+v", tlOff)
	}
	if len(tlOff.Optimistic[0].Attachments) != 1 || tlOff.Optimistic[0].Attachments[0].Path != "cmd/skeind/main.go" {
		t.Fatalf("expected StartTurn optimistic message to preserve cloned attachments, got %+v", tlOff.Optimistic[0].Attachments)
	}
	if len(tlOff.Optimistic[1].Annotations) != 1 || tlOff.Optimistic[1].Annotations[0].FilePath != "internal/client/pool.go" {
		t.Fatalf("expected SteerTurn optimistic message to preserve cloned annotations, got %+v", tlOff.Optimistic[1].Annotations)
	}
	if !pool.DismissOptimistic("cmsg-offline-1") || !pool.DismissOptimistic("cmsg-offline-2") {
		t.Fatal("expected DismissOptimistic to remove offline failed bubbles")
	}

	// 2. P1-1: Unexpected disconnect triggers exponential-backoff auto-reconnect back to PhaseLive.
	if err := pool.ConnectHost(context.Background(), "host-auto"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	mock.dropTurnStarts.Store(true)
	_, _ = pool.StartTurn(context.Background(), "host-auto", protocol.StartTurnParams{
		SessionID: "sess-auto",
		Prompt:    "Drop stream once",
	}, "cmsg-drop-once")
	mock.dropTurnStarts.Store(false)

	waitForCondition(t, 2*time.Second, func() bool {
		st, ok := pool.HostState("host-auto")
		tl := pool.Snapshot().Timelines["sess-auto"]
		return ok && st.Phase == client.PhaseLive && st.Host.Connected &&
			tl != nil && len(tl.Optimistic) == 1 && tl.Optimistic[0].DeliveryFailed
	})

	// 3. Manual DisconnectHost MUST stay disconnected without auto-reconnecting.
	if err := pool.DisconnectHost("host-auto"); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	if st, ok := pool.HostState("host-auto"); !ok || st.Phase != client.PhaseDisconnected {
		t.Fatalf("expected manual disconnect to remain PhaseDisconnected, got %+v", st)
	}
}

// -----------------------------------------------------------------------------
// Regression Tests for Sequence Gap Backfill, Approval Replacement,
// Transport-Error Optimistic Failure, and PTY Close Error Propagation
// -----------------------------------------------------------------------------

func TestPoolReplayGapStopsAndBackfillsWithoutSkipping(t *testing.T) {
	makeSeedEvents := func(hostID, sessionID string) (protocol.EventEnvelope, protocol.EventEnvelope, []protocol.EventEnvelope) {
		var all []protocol.EventEnvelope
		appendOne := func(seq uint64, typ protocol.EventType, payload any) protocol.EventEnvelope {
			ev, err := protocol.NewEventEnvelope(seq, seq, sessionID, "t-gap", time.Now().UTC(), typ, payload)
			if err != nil {
				t.Fatalf("NewEventEnvelope: %v", err)
			}
			all = append(all, *ev)
			return *ev
		}
		appendOne(1, protocol.EventSessionCreated, protocol.Session{
			ID:     sessionID,
			HostID: hostID,
			Title:  "Gap Recovery Session",
			Status: protocol.SessionRunning,
		})
		for seq := uint64(2); seq <= 5; seq++ {
			appendOne(seq, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "msg-gap",
				Role:      protocol.RoleAssistant,
				Delta:     fmt.Sprintf("[%d]", seq),
			})
		}
		ev6 := appendOne(6, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-gap",
			Role:      protocol.RoleAssistant,
			Delta:     "[6]",
		})
		ev7 := appendOne(7, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-gap",
			Role:      protocol.RoleAssistant,
			Delta:     "[7]",
		})
		return ev6, ev7, all
	}

	t.Run("replay_gap_recovery_5_to_7_then_6_7", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-gap-1", "gap-box-1", token, nil)
		ev6, ev7, all := makeSeedEvents("host-gap-1", "sess-gap-1")
		mock.mu.Lock()
		mock.events = append([]protocol.EventEnvelope(nil), all[:5]...)
		mock.nextSeq = 5
		mock.mu.Unlock()

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		var (
			evMu      sync.Mutex
			delivered []uint64
		)
		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			OnEvent: func(hostID string, env protocol.EventEnvelope) {
				if hostID == "host-gap-1" {
					evMu.Lock()
					delivered = append(delivered, env.Seq)
					evMu.Unlock()
				}
			},
		})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-gap-1",
			Name:    "gap-box-1",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(context.Background(), "host-gap-1"); err != nil {
			t.Fatalf("initial ConnectHost: %v", err)
		}
		if err := pool.DisconnectHost("host-gap-1"); err != nil {
			t.Fatalf("DisconnectHost: %v", err)
		}

		// Server advances to seq 7, but first replay returns [7] only (gap at 6),
		// second replay returns [6, 7].
		mock.mu.Lock()
		mock.events = append(mock.events, ev6, ev7)
		mock.nextSeq = 7
		mock.mu.Unlock()

		var replayCalls atomic.Int32
		var afterSeqs []uint64
		var seqMu sync.Mutex
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			call := replayCalls.Add(1)
			seqMu.Lock()
			afterSeqs = append(afterSeqs, p.AfterSeq)
			seqMu.Unlock()
			if call == 1 {
				return protocol.ReplayEventsResult{
					Events:     []protocol.EventEnvelope{ev7},
					CurrentSeq: 7,
					HasMore:    false,
				}, nil, false
			}
			return protocol.ReplayEventsResult{
				Events:     []protocol.EventEnvelope{ev6, ev7},
				CurrentSeq: 7,
				HasMore:    false,
			}, nil, false
		}

		if err := pool.ConnectHost(context.Background(), "host-gap-1"); err != nil {
			t.Fatalf("reconnect ConnectHost: %v", err)
		}

		if replayCalls.Load() != 2 {
			t.Fatalf("expected 2 replay calls (gap then backfill), got %d", replayCalls.Load())
		}
		seqMu.Lock()
		gotAfterSeqs := append([]uint64(nil), afterSeqs...)
		seqMu.Unlock()
		if len(gotAfterSeqs) != 2 || gotAfterSeqs[0] != 5 || gotAfterSeqs[1] != 5 {
			t.Fatalf("expected both replay calls to request AfterSeq=5, got %v", gotAfterSeqs)
		}

		st, ok := pool.HostState("host-gap-1")
		if !ok || st.Phase != client.PhaseLive || st.SyncLocalSeq != 7 {
			t.Fatalf("expected PhaseLive with SyncLocalSeq=7, got %+v", st)
		}

		tl := pool.Snapshot().Timelines["sess-gap-1"]
		if tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "[2][3][4][5][6][7]" {
			t.Fatalf("expected contiguous timeline without skipping seq 6, got %+v", tl)
		}
		evMu.Lock()
		gotDelivered := append([]uint64(nil), delivered...)
		evMu.Unlock()
		expectedSeqs := []uint64{1, 2, 3, 4, 5, 6, 7}
		if len(gotDelivered) != len(expectedSeqs) {
			t.Fatalf("expected delivered seqs %v, got %v", expectedSeqs, gotDelivered)
		}
		for i, want := range expectedSeqs {
			if gotDelivered[i] != want {
				t.Fatalf("expected delivered[%d]=%d, got %v", i, want, gotDelivered)
			}
		}
	})

	t.Run("persistent_replay_gap_never_advances_local_seq_past_5", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-gap-persist", "gap-persist", token, nil)
		_, ev7, all := makeSeedEvents("host-gap-persist", "sess-gap-persist")
		mock.mu.Lock()
		mock.events = append([]protocol.EventEnvelope(nil), all[:5]...)
		mock.nextSeq = 5
		mock.mu.Unlock()

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-gap-persist",
			Name:    "gap-persist",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(context.Background(), "host-gap-persist"); err != nil {
			t.Fatalf("initial ConnectHost: %v", err)
		}
		if err := pool.DisconnectHost("host-gap-persist"); err != nil {
			t.Fatalf("DisconnectHost: %v", err)
		}

		// Server CurrentSeq advances to 7, but replay perpetually omits seq 6 and returns [7].
		mock.mu.Lock()
		mock.nextSeq = 7
		mock.mu.Unlock()

		var replayCalls atomic.Int32
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			replayCalls.Add(1)
			return protocol.ReplayEventsResult{
				Events:     []protocol.EventEnvelope{ev7},
				CurrentSeq: 7,
				HasMore:    false,
			}, nil, false
		}

		err = pool.ConnectHost(context.Background(), "host-gap-persist")
		if err == nil {
			t.Fatalf("expected ConnectHost to fail on persistent sequence gap")
		}
		if replayCalls.Load() != 4 { // 1 initial + maxSeqGapRetries (3)
			t.Fatalf("expected 4 replay attempts (1 + 3 retries), got %d", replayCalls.Load())
		}

		st, ok := pool.HostState("host-gap-persist")
		if !ok || st.Phase != client.PhaseDisconnected || st.LastError == nil {
			t.Fatalf("expected PhaseDisconnected with LastError on persistent gap, got %+v", st)
		}
		if st.SyncLocalSeq != 5 {
			t.Fatalf("CRITICAL: SyncLocalSeq advanced past hole! want 5, got %d", st.SyncLocalSeq)
		}
		tl := pool.Snapshot().Timelines["sess-gap-persist"]
		if tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "[2][3][4][5]" {
			t.Fatalf("expected seq 7 NOT to be applied across hole, got %+v", tl)
		}
	})

	t.Run("live_events_push_gap_enters_syncing_and_backfills_before_applying_7", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-gap-live", "gap-live", token, nil)
		ev6, ev7, all := makeSeedEvents("host-gap-live", "sess-gap-live")
		mock.mu.Lock()
		mock.events = append([]protocol.EventEnvelope(nil), all[:5]...)
		mock.nextSeq = 5
		mock.mu.Unlock()

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		var (
			phaseMu   sync.Mutex
			phases    []client.ConnectionPhase
			evMu      sync.Mutex
			delivered []uint64
		)
		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			OnPhaseChange: func(st client.HostState) {
				if st.Host.ID == "host-gap-live" {
					phaseMu.Lock()
					phases = append(phases, st.Phase)
					phaseMu.Unlock()
				}
			},
			OnEvent: func(hostID string, env protocol.EventEnvelope) {
				if hostID == "host-gap-live" {
					evMu.Lock()
					delivered = append(delivered, env.Seq)
					evMu.Unlock()
				}
			},
		})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-gap-live",
			Name:    "gap-live",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(context.Background(), "host-gap-live"); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		replayStarted := make(chan uint64, 1)
		allowReplay := make(chan struct{})
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			select {
			case replayStarted <- p.AfterSeq:
			default:
			}
			<-allowReplay
			return protocol.ReplayEventsResult{
				Events:     []protocol.EventEnvelope{ev6, ev7},
				CurrentSeq: 7,
				HasMore:    false,
			}, nil, false
		}

		// Store seq 6 & 7 on server without pushing 6, then push ONLY seq 7 live.
		mock.mu.Lock()
		mock.events = append(mock.events, ev6, ev7)
		mock.nextSeq = 7
		mock.mu.Unlock()
		mock.broadcastEvent(ev7)

		afterSeq := <-replayStarted
		if afterSeq != 5 {
			t.Fatalf("expected live backfill replay AfterSeq=5, got %d", afterSeq)
		}

		// While backfill is blocked, host MUST be PhaseSyncingSeq and seq 7 MUST NOT be applied yet.
		if !pool.IsSyncing("host-gap-live") {
			t.Fatalf("expected IsSyncing=true during live gap backfill")
		}
		stMid, _ := pool.HostState("host-gap-live")
		if stMid.Phase != client.PhaseSyncingSeq || stMid.SyncLocalSeq != 5 || stMid.SyncTargetSeq != 7 {
			t.Fatalf("unexpected mid-backfill HostState: %+v", stMid)
		}
		tlMid := pool.Snapshot().Timelines["sess-gap-live"]
		if tlMid == nil || len(tlMid.Messages) != 1 || tlMid.Messages[0].Content != "[2][3][4][5]" {
			t.Fatalf("expected seq 7 queued (not applied) during backfill, got %+v", tlMid)
		}

		// Release backfill replay and verify PhaseLive + full ordered application [6, 7].
		close(allowReplay)
		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState("host-gap-live")
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 7
		})

		tlFinal := pool.Snapshot().Timelines["sess-gap-live"]
		if tlFinal == nil || len(tlFinal.Messages) != 1 || tlFinal.Messages[0].Content != "[2][3][4][5][6][7]" {
			t.Fatalf("expected full ordered projection [2..7], got %+v", tlFinal)
		}
		evMu.Lock()
		gotDelivered := append([]uint64(nil), delivered...)
		evMu.Unlock()
		for i, want := range []uint64{1, 2, 3, 4, 5, 6, 7} {
			if i >= len(gotDelivered) || gotDelivered[i] != want {
				t.Fatalf("expected ordered delivery [1..7], got %v", gotDelivered)
			}
		}
		phaseMu.Lock()
		gotPhases := append([]client.ConnectionPhase(nil), phases...)
		phaseMu.Unlock()
		if !containsSubsequence(gotPhases, []client.ConnectionPhase{
			client.PhaseLive,
			client.PhaseSyncingSeq,
			client.PhaseLive,
		}) {
			t.Fatalf("expected PhaseLive -> PhaseSyncingSeq -> PhaseLive in %v", gotPhases)
		}
	})

	t.Run("subscribe_catchup_queue_gap_backfills_before_entering_live", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-gap-sub", "gap-sub", token, nil)
		ev6, ev7, all := makeSeedEvents("host-gap-sub", "sess-gap-sub")
		mock.mu.Lock()
		mock.events = append([]protocol.EventEnvelope(nil), all[:5]...)
		mock.nextSeq = 5
		mock.mu.Unlock()

		// During MethodEventsSubscribe (when localLastSeq == 5), inject seq 7 into push stream
		// while seq 6 is only available via replay!
		mock.onSubscribe = func(stream transport.Stream, _ protocol.SubscribeEventsParams) {
			mock.mu.Lock()
			mock.events = append(mock.events, ev6, ev7)
			mock.nextSeq = 7
			mock.mu.Unlock()

			notif, _ := protocol.NewNotification(protocol.NotifyEvent, ev7)
			raw, _ := json.Marshal(notif)
			_ = stream.WriteFrame(context.Background(), raw)
		}

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-gap-sub",
			Name:    "gap-sub",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(context.Background(), "host-gap-sub"); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		st, _ := pool.HostState("host-gap-sub")
		if st.Phase != client.PhaseLive || st.SyncLocalSeq != 7 {
			t.Fatalf("expected PhaseLive with SyncLocalSeq=7 after catchupQueue backfill, got %+v", st)
		}
		tl := pool.Snapshot().Timelines["sess-gap-sub"]
		if tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "[2][3][4][5][6][7]" {
			t.Fatalf("expected contiguous timeline [2..7] from catchupQueue backfill, got %+v", tl)
		}
	})

	t.Run("initial_empty_replay_baselines_current_seq_and_catches_subsequent_gap", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-gap-base", "gap-base", token, nil)
		mock.mu.Lock()
		mock.nextSeq = 1
		mock.events = nil
		mock.mu.Unlock()

		var replayCalls atomic.Int32
		ev2, _ := protocol.NewEventEnvelope(2, 1, "sess-base", "t-base", time.Now().UTC(), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-base",
			Role:      protocol.RoleAssistant,
			Delta:     "[2]",
		})
		ev3, _ := protocol.NewEventEnvelope(3, 2, "sess-base", "t-base", time.Now().UTC(), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-base",
			Role:      protocol.RoleAssistant,
			Delta:     "[3]",
		})
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			if replayCalls.Add(1) == 1 {
				return protocol.ReplayEventsResult{
					Events:     nil,
					CurrentSeq: 1,
					HasMore:    false,
				}, nil, false
			}
			return protocol.ReplayEventsResult{
				Events:     []protocol.EventEnvelope{*ev2, *ev3},
				CurrentSeq: 3,
				HasMore:    false,
			}, nil, false
		}

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-gap-base",
			Name:    "gap-base",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(context.Background(), "host-gap-base"); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		// Initial empty replay establishes SyncLocalSeq=1; pushing seq=3 must still detect missing seq=2.
		mock.mu.Lock()
		mock.nextSeq = 3
		mock.events = []protocol.EventEnvelope{*ev2, *ev3}
		mock.mu.Unlock()
		mock.broadcastEvent(*ev3)

		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState("host-gap-base")
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 3
		})
		tl := pool.Snapshot().Timelines["sess-base"]
		if tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "[2][3]" {
			t.Fatalf("expected backfilled baseline timeline [2][3], got %+v", tl)
		}
	})

	t.Run("compacted_replay_crosses_head_middle_and_tail_deleted_session_gaps", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-compacted", "compacted", token, nil)

		// Simulate SQLite store after cascading deletes removed seqs 1..840 (head),
		// 842..850 (middle), and 853..860 (tail), leaving only seq 841, 851, 852 while CurrentSeq=860.
		ev841, _ := protocol.NewEventEnvelope(841, 1, "sess-live", "t-1", time.Now().UTC(), protocol.EventSessionCreated, protocol.Session{
			ID:     "sess-live",
			HostID: "host-compacted",
			Title:  "Surviving session",
			Status: protocol.SessionIdle,
		})
		ev851, _ := protocol.NewEventEnvelope(851, 2, "sess-live", "t-1", time.Now().UTC(), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-1",
			Role:      protocol.RoleAssistant,
			Delta:     "hello ",
		})
		ev852, _ := protocol.NewEventEnvelope(852, 3, "sess-live", "t-1", time.Now().UTC(), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-1",
			Role:      protocol.RoleAssistant,
			Delta:     "world",
		})
		mock.mu.Lock()
		mock.nextSeq = 860
		mock.mu.Unlock()
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			if p.AfterSeq < 841 {
				return protocol.ReplayEventsResult{
					Events:     []protocol.EventEnvelope{*ev841},
					CurrentSeq: 860,
					HasMore:    true,
					Compacted:  true,
				}, nil, false
			}
			if p.AfterSeq < 852 {
				return protocol.ReplayEventsResult{
					Events:     []protocol.EventEnvelope{*ev851, *ev852},
					CurrentSeq: 860,
					HasMore:    false,
					Compacted:  true,
				}, nil, false
			}
			return protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: 860,
				HasMore:    false,
				Compacted:  true,
			}, nil, false
		}

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
		defer pool.Close()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-compacted",
			Name:    "compacted",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(context.Background(), "host-compacted"); err != nil {
			t.Fatalf("ConnectHost across compacted gaps failed: %v", err)
		}

		st, ok := pool.HostState("host-compacted")
		if !ok || st.Phase != client.PhaseLive || st.SyncLocalSeq != 860 {
			t.Fatalf("expected PhaseLive with SyncLocalSeq=860, got ok=%v st=%+v", ok, st)
		}
		tl := pool.Snapshot().Timelines["sess-live"]
		if tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "hello world" {
			t.Fatalf("expected full surviving timeline 'hello world', got %+v", tl)
		}

		// Live push across a compacted gap (seq 861 deleted, seq 862 pushed live) must also recover cleanly.
		ev862, _ := protocol.NewEventEnvelope(862, 4, "sess-live", "t-1", time.Now().UTC(), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-1",
			Role:      protocol.RoleAssistant,
			Delta:     "!",
		})
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			return protocol.ReplayEventsResult{
				Events:     []protocol.EventEnvelope{*ev862},
				CurrentSeq: 862,
				HasMore:    false,
				Compacted:  true,
			}, nil, false
		}
		mock.broadcastEvent(*ev862)

		waitForCondition(t, 2*time.Second, func() bool {
			cur, exists := pool.HostState("host-compacted")
			return exists && cur.Phase == client.PhaseLive && cur.SyncLocalSeq == 862
		})
		tl2 := pool.Snapshot().Timelines["sess-live"]
		if tl2 == nil || len(tl2.Messages) != 1 || tl2.Messages[0].Content != "hello world!" {
			t.Fatalf("expected live backfill across compacted gap to yield 'hello world!', got %+v", tl2)
		}
	})
}

func TestPoolListApprovalsEmptySessionReplacesHostProjection(t *testing.T) {
	tokA, _ := transport.GenerateBearerToken()
	tokB, _ := transport.GenerateBearerToken()
	mockA := newMockDaemonServer("host-a", "box-a", tokA, nil)
	mockB := newMockDaemonServer("host-b", "box-b", tokB, nil)

	// Seed sessions and initial approvals on both hosts.
	mockA.appendEvent("sess-a1", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-a1",
		HostID: "host-a",
		Title:  "A1",
		Status: protocol.SessionRunning,
	})
	mockA.appendEvent("sess-a2", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-a2",
		HostID: "host-a",
		Title:  "A2",
		Status: protocol.SessionRunning,
	})
	mockA.appendEvent("sess-a3", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-a3",
		HostID: "host-a",
		Title:  "A3 Idle",
		Status: protocol.SessionIdle,
	})

	apprA1Stale := protocol.ApprovalRequest{
		ApprovalID: "appr-a1-stale",
		SessionID:  "sess-a1",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf /tmp/stale1",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC().Add(-2 * time.Minute),
	}
	apprA2Stale := protocol.ApprovalRequest{
		ApprovalID: "appr-a2-stale",
		SessionID:  "sess-a2",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf /tmp/stale2",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC().Add(-1 * time.Minute),
	}
	apprA2Keep := protocol.ApprovalRequest{
		ApprovalID: "appr-a2-keep",
		SessionID:  "sess-a2",
		Kind:       protocol.ApprovalFileEdit,
		FilePath:   "pool.go",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC(),
	}
	mockA.appendEvent("sess-a1", "t1", protocol.EventApprovalRequested, apprA1Stale)
	mockA.appendEvent("sess-a2", "t2", protocol.EventApprovalRequested, apprA2Stale)
	mockA.appendEvent("sess-a2", "t2", protocol.EventApprovalRequested, apprA2Keep)

	mockB.appendEvent("sess-b1", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-b1",
		HostID: "host-b",
		Title:  "B1",
		Status: protocol.SessionRunning,
	})
	apprB1Keep := protocol.ApprovalRequest{
		ApprovalID: "appr-b1-keep",
		SessionID:  "sess-b1",
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC(),
	}
	mockB.appendEvent("sess-b1", "tb1", protocol.EventApprovalRequested, apprB1Keep)

	srvA := startMockHTTPServer(t, mockA)
	srvB := startMockHTTPServer(t, mockB)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	_ = pool.AddHost(protocol.HostInfo{
		ID:      "host-a",
		Name:    "box-a",
		Mode:    protocol.TransportLocal,
		Address: "ws://" + strings.TrimPrefix(srvA.URL, "http://") + "/ws",
	}, tokA)
	_ = pool.AddHost(protocol.HostInfo{
		ID:      "host-b",
		Name:    "box-b",
		Mode:    protocol.TransportLocal,
		Address: "ws://" + strings.TrimPrefix(srvB.URL, "http://") + "/ws",
	}, tokB)

	if err := pool.ConnectHost(context.Background(), "host-a"); err != nil {
		t.Fatalf("ConnectHost A: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-b"); err != nil {
		t.Fatalf("ConnectHost B: %v", err)
	}

	// Verify initial stale projection state before ListApprovals replacement.
	snapBefore := pool.Snapshot()
	if len(snapBefore.Approvals["sess-a1"]) != 1 || len(snapBefore.Approvals["sess-a2"]) != 2 || len(snapBefore.Approvals["sess-b1"]) != 1 {
		t.Fatalf("unexpected initial approvals: %+v", snapBefore.Approvals)
	}
	if snapBefore.Sessions["sess-a1"].Status != protocol.SessionWaitingApproval || snapBefore.Sessions["sess-a1"].UnreadApprovals != 1 {
		t.Fatalf("expected sess-a1 waiting approval with unread=1, got %+v", snapBefore.Sessions["sess-a1"])
	}

	// Server A now only holds appr-a2-keep; appr-a1-stale and appr-a2-stale are gone.
	mockA.mu.Lock()
	mockA.approvals = map[string]protocol.ApprovalRequest{
		apprA2Keep.ApprovalID: apprA2Keep,
	}
	mockA.mu.Unlock()

	if _, err := pool.ListApprovals(context.Background(), "host-a", ""); err != nil {
		t.Fatalf("ListApprovals(host-a, ''): %v", err)
	}

	snapMid := pool.Snapshot()
	if _, exists := snapMid.Approvals["sess-a1"]; exists {
		t.Fatalf("expected stale approvals for sess-a1 deleted, got %+v", snapMid.Approvals["sess-a1"])
	}
	if sA1 := snapMid.Sessions["sess-a1"]; sA1.UnreadApprovals != 0 || sA1.Status != protocol.SessionRunning {
		t.Fatalf("expected sess-a1 reset to SessionRunning & UnreadApprovals=0, got %+v", sA1)
	}
	if len(snapMid.Approvals["sess-a2"]) != 1 || snapMid.Approvals["sess-a2"][0].ApprovalID != "appr-a2-keep" {
		t.Fatalf("expected only appr-a2-keep in sess-a2, got %+v", snapMid.Approvals["sess-a2"])
	}
	if sA2 := snapMid.Sessions["sess-a2"]; sA2.UnreadApprovals != 1 || sA2.Status != protocol.SessionWaitingApproval {
		t.Fatalf("expected sess-a2 waiting approval with UnreadApprovals=1, got %+v", sA2)
	}
	if sA3 := snapMid.Sessions["sess-a3"]; sA3.UnreadApprovals != 0 || sA3.Status != protocol.SessionIdle {
		t.Fatalf("expected idle sess-a3 to remain SessionIdle, got %+v", sA3)
	}
	if len(snapMid.Approvals["sess-b1"]) != 1 || snapMid.Approvals["sess-b1"][0].ApprovalID != "appr-b1-keep" {
		t.Fatalf("CRITICAL: host-b approvals were modified during host-a replacement: %+v", snapMid.Approvals["sess-b1"])
	}
	if sB1 := snapMid.Sessions["sess-b1"]; sB1.UnreadApprovals != 1 || sB1.Status != protocol.SessionWaitingApproval {
		t.Fatalf("expected host-b sess-b1 untouched, got %+v", sB1)
	}

	// Empty list on host-a removes all remaining host-a approvals while preserving host-b.
	mockA.mu.Lock()
	mockA.approvals = map[string]protocol.ApprovalRequest{}
	mockA.mu.Unlock()

	if _, err := pool.ListApprovals(context.Background(), "host-a", ""); err != nil {
		t.Fatalf("ListApprovals(host-a, '') empty: %v", err)
	}

	snapEnd := pool.Snapshot()
	if _, exists := snapEnd.Approvals["sess-a2"]; exists {
		t.Fatalf("expected all host-a approvals cleared, got %+v", snapEnd.Approvals["sess-a2"])
	}
	if sA2 := snapEnd.Sessions["sess-a2"]; sA2.UnreadApprovals != 0 || sA2.Status != protocol.SessionRunning {
		t.Fatalf("expected sess-a2 reset to SessionRunning & UnreadApprovals=0, got %+v", sA2)
	}
	if len(snapEnd.Approvals["sess-b1"]) != 1 || snapEnd.Approvals["sess-b1"][0].ApprovalID != "appr-b1-keep" {
		t.Fatalf("expected host-b approval still intact, got %+v", snapEnd.Approvals["sess-b1"])
	}
}

func TestPoolStartTurnAndSteerTurnMarkOptimisticFailedOnTransportError(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-opt-err", "opt-err-box", token, nil)
	mock.appendEvent("sess-opt-err", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-opt-err",
		HostID: "host-opt-err",
		Title:  "Transport Error Optimistic Test",
		Status: protocol.SessionRunning,
	})
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-opt-err",
		Name:    "opt-err-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	// Part A: StartTurn transport drop (non-*protocol.RPCError) marks DeliveryFailed=true immediately.
	if err := pool.ConnectHost(context.Background(), "host-opt-err"); err != nil {
		t.Fatalf("ConnectHost #1: %v", err)
	}
	var notifyCount atomic.Int32
	unsub := pool.Subscribe(func() {
		notifyCount.Add(1)
	})
	defer unsub()

	mock.dropTurnStarts.Store(true)
	startID, startErr := pool.StartTurn(context.Background(), "host-opt-err", protocol.StartTurnParams{
		SessionID: "sess-opt-err",
		Prompt:    "Drop start transport",
	}, "cmsg-start-drop")
	mock.dropTurnStarts.Store(false)
	if startErr == nil {
		t.Fatalf("expected StartTurn transport error")
	}
	var rpcErr *protocol.RPCError
	if errors.As(startErr, &rpcErr) {
		t.Fatalf("expected non-RPC transport error, got *protocol.RPCError: %v", rpcErr)
	}
	tlStart := pool.Snapshot().Timelines["sess-opt-err"]
	if tlStart == nil || len(tlStart.Optimistic) != 1 || tlStart.Optimistic[0].ClientMsgID != startID || !tlStart.Optimistic[0].DeliveryFailed {
		t.Fatalf("expected StartTurn optimistic bubble immediately marked DeliveryFailed=true, got %+v", tlStart)
	}
	if notifyCount.Load() < 2 {
		t.Fatalf("expected subscriber notifications for insert + failure update, got %d", notifyCount.Load())
	}
	if !pool.DismissOptimistic(startID) {
		t.Fatalf("expected DismissOptimistic(%q) to succeed", startID)
	}

	// Part B: SteerTurn transport drop (non-*protocol.RPCError) marks DeliveryFailed=true immediately.
	if err := pool.ConnectHost(context.Background(), "host-opt-err"); err != nil {
		t.Fatalf("ConnectHost #2: %v", err)
	}
	mock.dropTurnSteers.Store(true)
	steerID, steerErr := pool.SteerTurn(context.Background(), "host-opt-err", protocol.SteerTurnParams{
		SessionID:   "sess-opt-err",
		TurnID:      "t1",
		Instruction: "Drop steer transport",
	}, "cmsg-steer-drop")
	mock.dropTurnSteers.Store(false)
	if steerErr == nil {
		t.Fatalf("expected SteerTurn transport error")
	}
	if errors.As(steerErr, &rpcErr) {
		t.Fatalf("expected non-RPC transport error on steer, got *protocol.RPCError: %v", rpcErr)
	}
	tlSteer := pool.Snapshot().Timelines["sess-opt-err"]
	if tlSteer == nil || len(tlSteer.Optimistic) != 1 || tlSteer.Optimistic[0].ClientMsgID != steerID || !tlSteer.Optimistic[0].DeliveryFailed {
		t.Fatalf("expected SteerTurn optimistic bubble immediately marked DeliveryFailed=true, got %+v", tlSteer)
	}
}

func TestPTYConnCloseReturnsRemoteRPCError(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-pty-err", "pty-err-box", token, nil)
	mock.ptyCloseErr = protocol.NewRPCError(
		protocol.CodeNotFound,
		protocol.ErrSessionNotFound,
		"pty stream already closed on daemon",
		map[string]any{"pty_id": "pty-01"},
	)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-pty-err",
		Name:    "pty-err-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-pty-err"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	ptyConn, err := pool.OpenPTY(context.Background(), "host-pty-err", protocol.PTYOpenParams{
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("OpenPTY: %v", err)
	}

	closeErr := ptyConn.Close()
	if closeErr == nil {
		t.Fatalf("expected PTYConn.Close to return MethodPTYClose error")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(closeErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrSessionNotFound {
		t.Fatalf("expected ErrSessionNotFound from PTYConn.Close, got %v", closeErr)
	}
	if !mock.ptyClosed.Load() {
		t.Fatalf("expected MethodPTYClose to be invoked")
	}
	// Idempotent second Close() returns the same captured close error.
	if secondErr := ptyConn.Close(); !errors.Is(secondErr, closeErr) {
		t.Fatalf("expected idempotent Close error %v, got %v", closeErr, secondErr)
	}
}

func TestOpenPTYWebSocketDialFailureClosesRemotePTY(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-pty-ws-fail", "pty-ws-fail", token, nil)
	mock.ptyOpenWSPath = "/ws/pty/missing"
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()
	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-pty-ws-fail",
		Name:    "pty-ws-fail",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-pty-ws-fail"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	_, err = pool.OpenPTY(context.Background(), "host-pty-ws-fail", protocol.PTYOpenParams{Cols: 80, Rows: 24})
	if err == nil {
		t.Fatal("expected OpenPTY to fail when the PTY websocket path is missing")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !mock.ptyClosed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !mock.ptyClosed.Load() {
		t.Fatal("expected MethodPTYClose after PTY websocket dial failure")
	}
}

func TestClientQueueDequeueAndPlanUpdateProjection(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-slice-a", "slice-a-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-slice-a",
		Name:    "slice-a-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-slice-a"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. QueueTurn + live EventTurnQueued projection -> QueuedTurns populated.
	qRes1, err := pool.QueueTurn(context.Background(), "host-slice-a", protocol.QueueTurnParams{
		SessionID: "sess-q",
		Prompt:    "first queued follow-up",
		Attachments: []protocol.ContextAttachment{
			{Kind: "file", Path: "main.go"},
		},
	})
	if err != nil {
		t.Fatalf("QueueTurn 1: %v", err)
	}
	qRes2, err := pool.QueueTurn(context.Background(), "host-slice-a", protocol.QueueTurnParams{
		SessionID: "sess-q",
		Prompt:    "second queued follow-up item",
	})
	if err != nil {
		t.Fatalf("QueueTurn 2: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		tl := pool.Snapshot().Timelines["sess-q"]
		return tl != nil && len(tl.QueuedTurns) == 2
	})
	snapQ := pool.Snapshot()
	if snapQ.Timelines["sess-q"].QueuedTurns[0].QueueID != qRes1.QueueID ||
		len(snapQ.Timelines["sess-q"].QueuedTurns[0].Attachments) != 1 ||
		snapQ.Timelines["sess-q"].QueuedTurns[1].QueueID != qRes2.QueueID {
		t.Fatalf("unexpected projected QueuedTurns: %+v", snapQ.Timelines["sess-q"].QueuedTurns)
	}

	// 2. DequeueTurn removes qRes1 from QueuedTurns.
	if err := pool.DequeueTurn(context.Background(), "host-slice-a", "sess-q", qRes1.QueueID); err != nil {
		t.Fatalf("DequeueTurn: %v", err)
	}
	waitForCondition(t, 2*time.Second, func() bool {
		tl := pool.Snapshot().Timelines["sess-q"]
		return tl != nil && len(tl.QueuedTurns) == 1 && tl.QueuedTurns[0].QueueID == qRes2.QueueID
	})

	// 3. Server-pushed "dispatched" removes qRes2 cleanly.
	mock.appendEvent("sess-q", "", protocol.EventTurnQueued, protocol.TurnQueuedPayload{
		QueueID:   qRes2.QueueID,
		SessionID: "sess-q",
		Action:    "dispatched",
	})
	waitForCondition(t, 2*time.Second, func() bool {
		tl := pool.Snapshot().Timelines["sess-q"]
		return tl != nil && len(tl.QueuedTurns) == 0
	})

	// 4. Projected session SourceContext is deep-cloned on Snapshot().
	mock.appendEvent("sess-ctx-1", "", protocol.EventSessionCreated, protocol.Session{
		ID:      "sess-ctx-1",
		HostID:  "host-slice-a",
		Title:   "Context Snapshot Thread",
		Harness: protocol.HarnessAntigravity,
		Status:  protocol.SessionIdle,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "/workspace/demo",
			WorktreePath: "/workspace/demo",
			Branch:       "feat/origin",
			HeadSHA:      "deadbeef",
			CapturedAt:   time.Now().UTC(),
		},
	})
	waitForCondition(t, 2*time.Second, func() bool {
		_, ok := pool.Snapshot().Sessions["sess-ctx-1"]
		return ok
	})
	snap1 := pool.Snapshot()
	snap1.Sessions["sess-ctx-1"].SourceContext.Branch = "mutated-by-caller"
	snap2 := pool.Snapshot()
	projSess, ok := snap2.Sessions["sess-ctx-1"]
	if !ok || projSess.SourceContext == nil || projSess.SourceContext.Branch != "feat/origin" {
		t.Fatalf("expected immutable SourceContext in snapshot, got %+v", projSess)
	}

	// 5. UpdatePlan persists and projects human-edited PlanSteps.
	steps := []protocol.PlanStep{
		{ID: "p1", Title: "Audit risk boundaries", Status: "done"},
		{ID: "p2", Title: "Wire FIFO turn queue", Status: "in_progress"},
	}
	if err := pool.UpdatePlan(context.Background(), "host-slice-a", protocol.UpdatePlanParams{
		SessionID:   "sess-ctx-1",
		Steps:       steps,
		SendToAgent: true,
		Note:        "Keep changes minimal",
	}); err != nil {
		t.Fatalf("UpdatePlan: %v", err)
	}
	waitForCondition(t, 2*time.Second, func() bool {
		gotSteps := pool.Snapshot().Plans["sess-ctx-1"]
		return len(gotSteps) == 2 && gotSteps[0].Title == "Audit risk boundaries" && gotSteps[1].Status == "in_progress"
	})
}

func TestMultiAgentPoolMethodsAndAutoBranchWorktree(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-ma", "multi-agent-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-ma",
		Name:    "multi-agent-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-ma"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	ctx := context.Background()
	var subNotifies atomic.Int32
	unsub := pool.Subscribe(func() {
		subNotifies.Add(1)
	})
	defer unsub()

	proj, err := pool.OpenProject(ctx, "host-ma", "/repo/skein", "skein")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	// 1. CreateWorktree allows empty Branch so skeind can auto-generate skein/<hex>.
	autoWT, err := pool.CreateWorktree(ctx, "host-ma", client.CreateWorktreeParams{
		ProjectID:  proj.ID,
		BaseBranch: "main",
	})
	if err != nil {
		t.Fatalf("CreateWorktree with empty branch failed: %v", err)
	}
	if !strings.HasPrefix(autoWT.Branch, "skein/") {
		t.Fatalf("expected auto-generated skein/<hex> branch, got %+v", autoWT)
	}
	mock.mu.Lock()
	gotWTReq := mock.lastWorktreeCreate
	mock.mu.Unlock()
	if gotWTReq.Branch != "" || gotWTReq.BaseRef != "main" {
		t.Fatalf("unexpected CreateWorktree wire params: %+v", gotWTReq)
	}

	// 2. MergeWorktreeRaw returns server JSON payload.
	mergeRaw, err := pool.MergeWorktreeRaw(ctx, "host-ma", client.MergeWorktreeParams{
		ProjectID:    proj.ID,
		WorktreeID:   autoWT.ID,
		SourceBranch: autoWT.Branch,
		TargetBranch: "main",
		Strategy:     "squash",
	})
	if err != nil {
		t.Fatalf("MergeWorktreeRaw: %v", err)
	}
	var mergeRes map[string]any
	if err := json.Unmarshal(mergeRaw, &mergeRes); err != nil || mergeRes["merged"] != true || mergeRes["strategy"] != "squash" {
		t.Fatalf("unexpected MergeWorktreeRaw JSON: %s (err=%v)", string(mergeRaw), err)
	}

	// 3. CreateSession with CreateWorktree=true.
	parent, err := pool.CreateSession(ctx, "host-ma", protocol.CreateSessionParams{
		ProjectID:      proj.ID,
		CreateWorktree: true,
		BaseBranch:     "main",
		Title:          "Parent Thread",
		Harness:        protocol.HarnessAntigravity,
		Model:          "gemini-2.5-pro",
		AccessMode:     protocol.AccessAutoEdit,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if parent.WorktreeID != "wt-auto-created" || !parent.Capabilities.CanSteer {
		t.Fatalf("unexpected created parent session: %+v", parent)
	}

	// 4. SetSessionHarness updates Harness, Model, and Capabilities in projection + notifies subscribers.
	beforeHarnessNotifies := subNotifies.Load()
	switched, err := pool.SetSessionHarness(ctx, "host-ma", parent.ID, protocol.HarnessOpenCode, "claude-sonnet-4")
	if err != nil {
		t.Fatalf("SetSessionHarness: %v", err)
	}
	if switched.Harness != protocol.HarnessOpenCode || switched.Model != "claude-sonnet-4" || switched.Capabilities.CanSteer {
		t.Fatalf("unexpected SetSessionHarness response: %+v", switched)
	}
	if subNotifies.Load() <= beforeHarnessNotifies {
		t.Fatalf("expected subscriber notification on SetSessionHarness")
	}
	projParent := pool.Snapshot().Sessions[parent.ID]
	if projParent.Harness != protocol.HarnessOpenCode || projParent.Model != "claude-sonnet-4" || projParent.Capabilities.CanSteer {
		t.Fatalf("expected projection updated with Harness/Model/Capabilities, got %+v", projParent)
	}

	// 5. MoveSessionWorktree (existing worktree + auto-create worktree) updates projection.
	beforeMoveNotifies := subNotifies.Load()
	moved1, err := pool.MoveSessionWorktree(ctx, "host-ma", protocol.MoveSessionWorktreeParams{
		SessionID:  parent.ID,
		WorktreeID: autoWT.ID,
	})
	if err != nil || moved1.WorktreeID != autoWT.ID {
		t.Fatalf("MoveSessionWorktree(existing): %v, %+v", err, moved1)
	}
	if pool.Snapshot().Sessions[parent.ID].WorktreeID != autoWT.ID || subNotifies.Load() <= beforeMoveNotifies {
		t.Fatalf("expected projection updated on MoveSessionWorktree, got %+v", pool.Snapshot().Sessions[parent.ID])
	}
	moved2, err := pool.MoveSessionWorktree(ctx, "host-ma", protocol.MoveSessionWorktreeParams{
		SessionID:      parent.ID,
		CreateWorktree: true,
		Branch:         "feat/moved-branch",
		BaseBranch:     "main",
	})
	if err != nil || moved2.WorktreeID != "wt-moved-auto" {
		t.Fatalf("MoveSessionWorktree(create): %v, %+v", err, moved2)
	}
	if pool.Snapshot().Sessions[parent.ID].WorktreeID != "wt-moved-auto" {
		t.Fatalf("expected projection updated to wt-moved-auto, got %+v", pool.Snapshot().Sessions[parent.ID])
	}

	// 6. PreviewSessionHandoff decodes ContextHandoffPacket.
	pkt, err := pool.PreviewSessionHandoff(ctx, "host-ma", protocol.HandoffPreviewParams{
		SessionID:     parent.ID,
		TargetHarness: protocol.HarnessCodex,
		AfterSeq:      2,
		TokenCap:      2048,
	})
	if err != nil {
		t.Fatalf("PreviewSessionHandoff: %v", err)
	}
	if pkt.SourceSessionID != parent.ID || pkt.TargetHarness != protocol.HarnessCodex || pkt.TokenCap != 2048 || pkt.Mode != "full" || len(pkt.ChangedFiles) != 2 {
		t.Fatalf("unexpected ContextHandoffPacket: %+v", pkt)
	}

	// 7. UpsertMemory + ListMemories roundtrip (insert, update, filter).
	if err := pool.UpsertMemory(ctx, "host-ma", protocol.MemoryUpsertParams{
		ProjectID: proj.ID,
		Scope:     "project",
		Key:       "arch.redline",
		Content:   "Zero mygo imports in internal/client",
		Tags:      []string{"architecture", "client"},
	}); err != nil {
		t.Fatalf("UpsertMemory(project): %v", err)
	}
	if err := pool.UpsertMemory(ctx, "host-ma", protocol.MemoryUpsertParams{
		ProjectID: proj.ID,
		SessionID: parent.ID,
		Scope:     "session",
		Key:       "focus",
		Content:   "Verify cross-harness fork",
	}); err != nil {
		t.Fatalf("UpsertMemory(session): %v", err)
	}
	// Update existing key in-place.
	if err := pool.UpsertMemory(ctx, "host-ma", protocol.MemoryUpsertParams{
		ProjectID: proj.ID,
		Scope:     "project",
		Key:       "arch.redline",
		Content:   "Zero mygo imports in internal/client and pkg/mobile",
		Tags:      []string{"architecture", "mobile"},
	}); err != nil {
		t.Fatalf("UpsertMemory(update): %v", err)
	}
	allMem, err := pool.ListMemories(ctx, "host-ma", proj.ID, "", "")
	if err != nil || len(allMem) != 2 {
		t.Fatalf("ListMemories(all): %v, %+v", err, allMem)
	}
	projMem, err := pool.ListMemories(ctx, "host-ma", proj.ID, "", "project")
	if err != nil || len(projMem) != 1 || projMem[0].Content != "Zero mygo imports in internal/client and pkg/mobile" {
		t.Fatalf("ListMemories(scope=project): %v, %+v", err, projMem)
	}
	sessMem, err := pool.ListMemories(ctx, "host-ma", proj.ID, parent.ID, "session")
	if err != nil || len(sessMem) != 1 || sessMem[0].Key != "focus" {
		t.Fatalf("ListMemories(session): %v, %+v", err, sessMem)
	}
}

func TestProjectionWorktreeSessionsAndDualDiffCache(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-proj", "proj-box", token, nil)

	t1 := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(1 * time.Minute)
	t3 := t1.Add(2 * time.Minute)

	// Sessions across two worktrees, including identical UpdatedAt tie-breaker.
	mock.appendEvent("sess-root", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-root",
		ProjectID:  "proj-1",
		WorktreeID: "wt-shared",
		HostID:     "host-proj",
		Title:      "Root",
		UpdatedAt:  t1,
	})
	mock.appendEvent("sess-child-b", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-child-b",
		ProjectID:  "proj-1",
		WorktreeID: "wt-shared",
		HostID:     "host-proj",
		Title:      "Thread B (tie)",
		UpdatedAt:  t2,
	})
	mock.appendEvent("sess-child-a", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-child-a",
		ProjectID:  "proj-1",
		WorktreeID: "wt-shared",
		HostID:     "host-proj",
		Title:      "Thread A (tie)",
		UpdatedAt:  t2,
	})
	mock.appendEvent("sess-child-newest", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-child-newest",
		ProjectID:  "proj-1",
		WorktreeID: "wt-other",
		HostID:     "host-proj",
		Title:      "Thread Newest",
		UpdatedAt:  t3,
	})

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-proj",
		Name:    "proj-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-proj"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	snap := pool.Snapshot()

	// Empty query returns nil.
	if got := snap.SessionsInWorktree(""); len(got) != 0 {
		t.Fatalf("expected empty SessionsInWorktree(\"\"), got %+v", got)
	}

	// SessionsInWorktree sorted by UpdatedAt desc, ID asc tie-breaker.
	wtSessions := snap.SessionsInWorktree("wt-shared")
	if len(wtSessions) != 3 {
		t.Fatalf("expected 3 sessions in wt-shared, got %d: %+v", len(wtSessions), wtSessions)
	}
	wantWT := []string{"sess-child-a", "sess-child-b", "sess-root"}
	for i, wantID := range wantWT {
		if wtSessions[i].ID != wantID {
			t.Fatalf("SessionsInWorktree[%d] = %q, want %q (all=%v)", i, wtSessions[i].ID, wantID, wtSessions)
		}
	}

	// EventDiffUpdated dual caching: store under BOTH session ID and WorktreeID.
	mock.appendEvent("sess-child-a", "t1", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-shared",
		Patch:          "@@ -1 +1,5 @@",
		TotalAdditions: 5,
		TotalDeletions: 1,
		Files:          []protocol.DiffFileStat{{Path: "a.go", Additions: 5, Deletions: 1}},
	})
	waitForCondition(t, 2*time.Second, func() bool {
		s := pool.Snapshot()
		return s.Diffs["wt-shared"].TotalAdditions == 5 && s.Diffs["sess-child-a"].TotalAdditions == 5
	})

	// Sibling session in the same worktree emits a newer diff: wt-shared key & DiffForWorktree MUST update!
	mock.appendEvent("sess-child-b", "t2", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-shared",
		Patch:          "@@ -1 +1,18 @@",
		TotalAdditions: 18,
		TotalDeletions: 3,
		Files:          []protocol.DiffFileStat{{Path: "b.go", Additions: 18, Deletions: 3}},
	})
	waitForCondition(t, 2*time.Second, func() bool {
		s := pool.Snapshot()
		return s.Diffs["wt-shared"].TotalAdditions == 18 && s.Diffs["sess-child-b"].TotalAdditions == 18
	})

	snapAfter := pool.Snapshot()
	wtDiff, ok := snapAfter.DiffForWorktree("wt-shared")
	if !ok || wtDiff.TotalAdditions != 18 || wtDiff.TotalDeletions != 3 || wtDiff.Patch != "@@ -1 +1,18 @@" {
		t.Fatalf("expected fresh worktree diff (+18/-3) from DiffForWorktree, got %+v (ok=%v)", wtDiff, ok)
	}
	if snapAfter.Diffs["sess-child-a"].TotalAdditions != 5 {
		t.Fatalf("expected sess-child-a diff still cached under its session key, got %+v", snapAfter.Diffs["sess-child-a"])
	}
	if snapAfter.Diffs["sess-child-b"].TotalAdditions != 18 {
		t.Fatalf("expected sess-child-b diff cached under its session key, got %+v", snapAfter.Diffs["sess-child-b"])
	}

	// Verify session-only (no WorktreeID) and worktree-only (no SessionID) EventDiffUpdated still cache properly.
	mock.appendEvent("sess-child-newest", "t3", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		Patch:          "@@ session-only @@",
		TotalAdditions: 2,
	})
	mock.appendEvent("", "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-other",
		Patch:          "@@ worktree-only @@",
		TotalAdditions: 7,
	})
	waitForCondition(t, 2*time.Second, func() bool {
		s := pool.Snapshot()
		return s.Diffs["sess-child-newest"].TotalAdditions == 2 && s.Diffs["wt-other"].TotalAdditions == 7
	})
}

func TestPoolBranchesAndReasoningEffortWrappers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const token = "pool-branches-effort-token"
	mock := newMockDaemonServer("host-br", "local", token, nil)
	httpSrv := startMockHTTPServer(t, mock)
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-br",
		Name:    "local",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-br"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. When server does not support worktree.branches (MethodNotFound), OpenProject & ListWorktrees still succeed.
	proj, err := pool.OpenProject(ctx, "host-br", "/workspace/demo", "demo")
	if err != nil {
		t.Fatalf("OpenProject without worktree.branches support: %v", err)
	}
	if _, err := pool.ListWorktrees(ctx, "host-br", proj.ID); err != nil {
		t.Fatalf("ListWorktrees without worktree.branches support: %v", err)
	}
	if len(pool.Snapshot().Branches[proj.ID]) != 0 {
		t.Fatalf("expected no branches projected when MethodNotFound")
	}

	// 2. Enable worktree.branches on mock server and verify opportunistic sync + deep clone.
	mock.mu.Lock()
	mock.branches = map[string][]protocol.BranchRef{
		proj.ID: {
			{Name: "main", Current: true, IsDefault: true, WorktreeID: "wt-main", WorktreePath: "/workspace/demo"},
			{Name: "feat/composer", WorktreeID: "wt-feat", WorktreePath: "/workspace/.wt/composer"},
		},
	}
	mock.mu.Unlock()

	if _, err := pool.ListWorktrees(ctx, "host-br", proj.ID); err != nil {
		t.Fatalf("ListWorktrees with branches support: %v", err)
	}
	snap := pool.Snapshot()
	if got := snap.Branches[proj.ID]; len(got) != 2 || got[0].Name != "main" || !got[0].Current || got[1].WorktreeID != "wt-feat" {
		t.Fatalf("unexpected projected branches after ListWorktrees: %+v", got)
	}
	// Mutating returned snapshot slice must not affect Pool projection.
	snap.Branches[proj.ID][0].Name = "mutated"
	if pool.Snapshot().Branches[proj.ID][0].Name != "main" {
		t.Fatal("Snapshot().Branches was not deep-cloned")
	}

	// Direct ListBranches call also updates projection.
	directBranches, err := pool.ListBranches(ctx, "host-br", proj.ID)
	if err != nil || len(directBranches) != 2 {
		t.Fatalf("ListBranches: len=%d err=%v", len(directBranches), err)
	}

	// 3. SetSessionModelWithEffort (effort-only and model+effort) and SetSessionHarnessWithEffort.
	sess, err := pool.CreateSession(ctx, "host-br", protocol.CreateSessionParams{
		ProjectID:       proj.ID,
		Title:           "Selector Thread",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := pool.SetSessionModelWithEffort(ctx, "host-br", sess.ID, "", "xhigh"); err != nil {
		t.Fatalf("SetSessionModelWithEffort (effort-only): %v", err)
	}
	if got := pool.Snapshot().Sessions[sess.ID]; got.Model != "gpt-5.3-codex" || got.ReasoningEffort != "xhigh" {
		t.Fatalf("unexpected projected session after effort-only update: %+v", got)
	}
	mock.mu.Lock()
	if _, hasModel := mock.lastSetModelParams["model"]; hasModel || mock.lastSetModelParams["reasoning_effort"] != "xhigh" {
		mock.mu.Unlock()
		t.Fatalf("unexpected wire params for effort-only SetSessionModelWithEffort: %+v", mock.lastSetModelParams)
	}
	mock.mu.Unlock()

	if err := pool.SetSessionModelWithEffort(ctx, "host-br", sess.ID, "o4-mini", "medium"); err != nil {
		t.Fatalf("SetSessionModelWithEffort (model+effort): %v", err)
	}
	if got := pool.Snapshot().Sessions[sess.ID]; got.Model != "o4-mini" || got.ReasoningEffort != "medium" {
		t.Fatalf("unexpected projected session after model+effort update: %+v", got)
	}

	switched, err := pool.SetSessionHarnessWithEffort(ctx, "host-br", sess.ID, protocol.HarnessOMP, "anthropic/claude-opus-4-6", "max")
	if err != nil {
		t.Fatalf("SetSessionHarnessWithEffort: %v", err)
	}
	if switched.Harness != protocol.HarnessOMP || switched.Model != "anthropic/claude-opus-4-6" || switched.ReasoningEffort != "max" {
		t.Fatalf("unexpected SetSessionHarnessWithEffort result: %+v", switched)
	}
	if got := pool.Snapshot().Sessions[sess.ID]; got.ReasoningEffort != "max" {
		t.Fatalf("unexpected projected session after SetSessionHarnessWithEffort: %+v", got)
	}
}

func TestPoolHarnessesUpdatedNotificationAndRefreshHarnessModels(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-cat", "catalog-box", token, nil)
	mock.harnesses = []protocol.HarnessInfo{
		{
			Kind:          protocol.HarnessCodex,
			DisplayName:   "Codex",
			Available:     true,
			CatalogStatus: "loading",
		},
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-cat",
		Name:    "catalog-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-cat"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	var subNotifies atomic.Int32
	unsub := pool.Subscribe(func() {
		subNotifies.Add(1)
	})
	defer unsub()

	// 1. Initial handshake populated Hosts[0].Harnesses with CatalogStatus="loading".
	snapInit := pool.Snapshot()
	if len(snapInit.Hosts) != 1 || len(snapInit.Hosts[0].Harnesses) != 1 || snapInit.Hosts[0].Harnesses[0].CatalogStatus != "loading" {
		t.Fatalf("unexpected initial host harnesses: %+v", snapInit.Hosts)
	}

	// 2. Live NotifyHarnessesUpdated push updates Snapshot().Hosts[0].Harnesses and notifies subscribers!
	fetchedAt1 := time.Date(2026, 6, 1, 14, 0, 0, 0, time.UTC)
	beforePush := subNotifies.Load()
	mock.broadcastNotification(protocol.NotifyHarnessesUpdated, protocol.HarnessesUpdatedPayload{
		Harnesses: []protocol.HarnessInfo{
			{
				Kind:            protocol.HarnessCodex,
				DisplayName:     "Codex",
				Available:       true,
				CatalogStatus:   "ready",
				ModelsFetchedAt: &fetchedAt1,
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true, Efforts: []string{"low", "high"}},
				},
			},
		},
	})
	waitForCondition(t, 2*time.Second, func() bool {
		snap := pool.Snapshot()
		return len(snap.Hosts) == 1 &&
			len(snap.Hosts[0].Harnesses) == 1 &&
			snap.Hosts[0].Harnesses[0].CatalogStatus == "ready" &&
			len(snap.Hosts[0].Harnesses[0].Models) == 1
	})
	if subNotifies.Load() <= beforePush {
		t.Fatal("expected subscriber notification on NotifyHarnessesUpdated")
	}

	// Verify deep-clone immutability on Snapshot().Hosts[0].Harnesses!
	snapPushed := pool.Snapshot()
	snapPushed.Hosts[0].Harnesses[0].Models[0].ID = "mutated-model"
	snapPushed.Hosts[0].Harnesses[0].Models[0].Efforts[0] = "mutated-effort"
	*snapPushed.Hosts[0].Harnesses[0].ModelsFetchedAt = fetchedAt1.Add(time.Hour)
	snapCheck := pool.Snapshot()
	gotH := snapCheck.Hosts[0].Harnesses[0]
	if gotH.Models[0].ID != "gpt-5.3-codex" || gotH.Models[0].Efforts[0] != "low" || !gotH.ModelsFetchedAt.Equal(fetchedAt1) {
		t.Fatalf("HostState.Harnesses was not deep-cloned on Snapshot(): %+v", gotH)
	}

	// 3. RefreshHarnessModels calls harness.refresh_models RPC, updates Pool state, notifies subscribers, and returns deep clone.
	fetchedAt2 := fetchedAt1.Add(2 * time.Minute)
	mock.mu.Lock()
	mock.onRefreshModels = func(p protocol.RefreshHarnessModelsParams) ([]protocol.HarnessInfo, *protocol.RPCError) {
		return []protocol.HarnessInfo{
			{
				Kind:            protocol.HarnessCodex,
				DisplayName:     "Codex",
				Available:       true,
				CatalogStatus:   "ready",
				ModelsFetchedAt: &fetchedAt2,
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.4-codex", DisplayName: "GPT-5.4 Codex", Default: true, Efforts: []string{"medium", "xhigh"}},
					{ID: "o4-mini", DisplayName: "o4-mini"},
				},
			},
		}, nil
	}
	mock.mu.Unlock()

	beforeRefresh := subNotifies.Load()
	refreshed, err := pool.RefreshHarnessModels(ctx, "host-cat", protocol.HarnessCodex, true)
	if err != nil {
		t.Fatalf("RefreshHarnessModels: %v", err)
	}
	if subNotifies.Load() <= beforeRefresh {
		t.Fatal("expected subscriber notification on RefreshHarnessModels")
	}
	mock.mu.Lock()
	gotParams := mock.lastRefreshModels
	mock.mu.Unlock()
	if gotParams.Harness != protocol.HarnessCodex || !gotParams.Force {
		t.Fatalf("unexpected wire RefreshHarnessModelsParams: %+v", gotParams)
	}
	if len(refreshed) != 1 || len(refreshed[0].Models) != 2 || refreshed[0].Models[0].ID != "gpt-5.4-codex" {
		t.Fatalf("unexpected RefreshHarnessModels return value: %+v", refreshed)
	}
	// Mutating returned slice must not affect Pool state.
	refreshed[0].Models[0].ID = "caller-mutated"
	snapAfterRefresh := pool.Snapshot()
	if got := snapAfterRefresh.Hosts[0].Harnesses[0]; len(got.Models) != 2 || got.Models[0].ID != "gpt-5.4-codex" || !got.ModelsFetchedAt.Equal(fetchedAt2) {
		t.Fatalf("unexpected Pool state after RefreshHarnessModels: %+v", got)
	}
}

func TestPoolWorktreeFilesAndSnapshotImmutability(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-files", "files-box", token, nil)
	mock.onWorktreeFiles = func(p protocol.ListWorktreeFilesParams) (protocol.ListWorktreeFilesResult, *protocol.RPCError) {
		if strings.TrimSpace(p.Query) != "" {
			return protocol.ListWorktreeFilesResult{
				WorktreeID: p.WorktreeID,
				Files:      []string{"cmd/app/main.go"},
				Truncated:  false,
			}, nil
		}
		if p.WorktreeID != "" {
			return protocol.ListWorktreeFilesResult{
				WorktreeID: p.WorktreeID,
				Files:      []string{"README.md", "cmd/app/main.go", "internal/client/pool.go"},
				Truncated:  false,
			}, nil
		}
		return protocol.ListWorktreeFilesResult{
			Files:     []string{"README.md", "go.mod"},
			Truncated: true,
		}, nil
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-files",
		Name:    "files-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-files"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	var subNotifies atomic.Int32
	unsub := pool.Subscribe(func() {
		subNotifies.Add(1)
	})
	defer unsub()

	// 1. Full worktree index fetch (empty Query) caches under worktreeID and notifies subscribers.
	beforeWT := subNotifies.Load()
	wtRes, err := pool.ListWorktreeFiles(ctx, "host-files", protocol.ListWorktreeFilesParams{
		ProjectID:  "proj-1",
		WorktreeID: "wt-1",
		Limit:      200,
	})
	if err != nil {
		t.Fatalf("ListWorktreeFiles(wt): %v", err)
	}
	if subNotifies.Load() <= beforeWT {
		t.Fatal("expected subscriber notification on full ListWorktreeFiles fetch")
	}
	if wtRes.WorktreeID != "wt-1" || len(wtRes.Files) != 3 || wtRes.Files[0] != "README.md" {
		t.Fatalf("unexpected ListWorktreeFiles result: %+v", wtRes)
	}

	// Verify deep-copy immutability on BOTH return value and StateSnapshot.WorktreeFiles.
	wtRes.Files[0] = "caller-mutated"
	snap1 := pool.Snapshot()
	if got := snap1.WorktreeFiles["wt-1"]; len(got) != 3 || got[0] != "README.md" {
		t.Fatalf("unexpected projected WorktreeFiles[wt-1]: %+v", got)
	}
	snap1.WorktreeFiles["wt-1"][0] = "snapshot-mutated"
	delete(snap1.WorktreeFiles, "wt-1")
	snapCheck := pool.Snapshot()
	if got := snapCheck.WorktreeFiles["wt-1"]; len(got) != 3 || got[0] != "README.md" {
		t.Fatalf("StateSnapshot.WorktreeFiles was not deep-copied: %+v", got)
	}

	// 2. Project-only full fetch (empty WorktreeID, empty Query) caches under "project:<projectID>".
	projRes, err := pool.ListWorktreeFiles(ctx, "host-files", protocol.ListWorktreeFilesParams{
		ProjectID: "proj-1",
	})
	if err != nil {
		t.Fatalf("ListWorktreeFiles(project): %v", err)
	}
	if !projRes.Truncated || len(projRes.Files) != 2 {
		t.Fatalf("unexpected project-scoped ListWorktreeFiles result: %+v", projRes)
	}
	if got := pool.Snapshot().WorktreeFiles["project:proj-1"]; len(got) != 2 || got[1] != "go.mod" {
		t.Fatalf("expected WorktreeFiles[project:proj-1], got %+v", got)
	}

	// 3. Filtered query (non-empty Query) returns filtered files WITHOUT clobbering cached full index or notifying subscribers.
	beforeQuery := subNotifies.Load()
	qRes, err := pool.ListWorktreeFiles(ctx, "host-files", protocol.ListWorktreeFilesParams{
		WorktreeID: "wt-1",
		Query:      "main.go",
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("ListWorktreeFiles(query): %v", err)
	}
	if len(qRes.Files) != 1 || qRes.Files[0] != "cmd/app/main.go" {
		t.Fatalf("unexpected filtered query result: %+v", qRes)
	}
	if subNotifies.Load() != beforeQuery {
		t.Fatalf("filtered query should not notify subscribers; before=%d after=%d", beforeQuery, subNotifies.Load())
	}
	if got := pool.Snapshot().WorktreeFiles["wt-1"]; len(got) != 3 {
		t.Fatalf("filtered query must not overwrite cached full index, got %+v", got)
	}
}

func TestPoolSessionCommandsAndCommandsUpdatedEvent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-cmds", "cmds-box", token, nil)
	mock.onSessionCommands = func(p protocol.ListSessionCommandsParams) ([]protocol.SlashCommand, *protocol.RPCError) {
		return []protocol.SlashCommand{
			{Name: "plan", Description: "Create implementation plan", InputHint: "<goal>", Source: "agent"},
			{Name: "compact", Description: "Compact conversation context", Source: "builtin"},
		}, nil
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var receivedEvents atomic.Int32
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnEvent: func(_ string, env protocol.EventEnvelope) {
			if env.Type == protocol.EventCommandsUpdated {
				receivedEvents.Add(1)
			}
		},
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-cmds",
		Name:    "cmds-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-cmds"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	sess, err := pool.CreateSession(ctx, "host-cmds", protocol.CreateSessionParams{
		ProjectID: "proj-1",
		Title:     "Commands Thread",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	var subNotifies atomic.Int32
	unsub := pool.Subscribe(func() {
		subNotifies.Add(1)
	})
	defer unsub()

	// 1. Pool.ListSessionCommands fetches commands, updates StateSnapshot.SessionCommands, and notifies subscribers.
	beforeFetch := subNotifies.Load()
	cmds, err := pool.ListSessionCommands(ctx, "host-cmds", sess.ID)
	if err != nil {
		t.Fatalf("ListSessionCommands: %v", err)
	}
	if subNotifies.Load() <= beforeFetch {
		t.Fatal("expected subscriber notification on ListSessionCommands")
	}
	if len(cmds) != 2 || cmds[0].Name != "plan" || cmds[0].InputHint != "<goal>" {
		t.Fatalf("unexpected ListSessionCommands return: %+v", cmds)
	}
	mock.mu.Lock()
	gotWire := mock.lastSessionCommands
	mock.mu.Unlock()
	if gotWire.SessionID != sess.ID {
		t.Fatalf("unexpected wire ListSessionCommandsParams: %+v", gotWire)
	}

	// Verify deep-copy immutability on return value and StateSnapshot.SessionCommands.
	cmds[0].Name = "caller-mutated"
	snap1 := pool.Snapshot()
	if got := snap1.SessionCommands[sess.ID]; len(got) != 2 || got[0].Name != "plan" {
		t.Fatalf("unexpected projected SessionCommands: %+v", got)
	}
	snap1.SessionCommands[sess.ID][0].Name = "snapshot-mutated"
	delete(snap1.SessionCommands, sess.ID)
	if got := pool.Snapshot().SessionCommands[sess.ID]; len(got) != 2 || got[0].Name != "plan" {
		t.Fatalf("StateSnapshot.SessionCommands was not deep-copied: %+v", got)
	}

	// 2. Live EventCommandsUpdated push updates StateSnapshot.SessionCommands and notifies subscribers.
	beforePush := subNotifies.Load()
	mock.appendEvent(sess.ID, "", protocol.EventCommandsUpdated, protocol.CommandsUpdatedPayload{
		Commands: []protocol.SlashCommand{
			{Name: "plan", Description: "Updated plan description", Source: "agent"},
			{Name: "review", Description: "Review diff hunks", InputHint: "<file>", Source: "skill"},
			{Name: "ship", Description: "Run verification suite", Source: "skill"},
		},
	})

	waitForCondition(t, 2*time.Second, func() bool {
		got := pool.Snapshot().SessionCommands[sess.ID]
		return len(got) == 3 && got[1].Name == "review" && got[2].Name == "ship"
	})
	if subNotifies.Load() <= beforePush {
		t.Fatal("expected subscriber notification on live EventCommandsUpdated push")
	}
	if receivedEvents.Load() != 1 {
		t.Fatalf("expected 1 EventCommandsUpdated delivered to OnEvent, got %d", receivedEvents.Load())
	}

	snapAfterPush := pool.Snapshot()
	gotPushed := snapAfterPush.SessionCommands[sess.ID]
	if gotPushed[0].Description != "Updated plan description" || gotPushed[1].InputHint != "<file>" {
		t.Fatalf("unexpected projected commands after EventCommandsUpdated: %+v", gotPushed)
	}
	gotPushed[1].Name = "post-push-mutated"
	if pool.Snapshot().SessionCommands[sess.ID][1].Name != "review" {
		t.Fatal("StateSnapshot.SessionCommands after EventCommandsUpdated was not deep-copied")
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("condition not satisfied within %s", timeout)
}

func readExact(t *testing.T, r io.Reader, n int) []byte {
	t.Helper()
	out := make([]byte, 0, n)
	buf := make([]byte, 3)
	for len(out) < n {
		need := min(len(buf), n-len(out))
		k, err := r.Read(buf[:need])
		if k > 0 {
			out = append(out, buf[:k]...)
		}
		if err != nil {
			t.Fatalf("unexpected read error after %d/%d bytes: %v", len(out), n, err)
		}
	}
	return out
}

func serveRelayHostLoop(ctx context.Context, relayURL string, id transport.RelayIdentity, handler func(context.Context, transport.Stream)) {
	_ = transport.NewRelayHostListener(relayURL, id, handler).Serve(ctx)
}

func containsSubsequence(haystack, needle []client.ConnectionPhase) bool {
	if len(needle) == 0 {
		return true
	}
	j := 0
	for _, item := range haystack {
		if item == needle[j] {
			j++
			if j == len(needle) {
				return true
			}
		}
	}
	return false
}

func TestProjectionPerTurnHarnessAcrossSwitchAndLegacyEvents(t *testing.T) {
	token, _ := transport.GenerateBearerToken()
	mock := newMockDaemonServer("host-harness", "harness-box", token, nil)

	mock.appendEvent("sess-h", "", protocol.EventSessionCreated, protocol.Session{
		ID:      "sess-h",
		HostID:  "host-harness",
		Title:   "Harness switch history",
		Harness: protocol.HarnessCodex,
		Status:  protocol.SessionIdle,
	})

	// Turn 1: Legacy EventTurnStarted WITHOUT harness -> user & assistant messages must leave Harness empty.
	mock.appendEvent("sess-h", "t0-legacy", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t0-legacy",
		Prompt: "Legacy prompt",
	})
	mock.appendEvent("sess-h", "t0-legacy", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "a0",
		Role:      protocol.RoleAssistant,
		Content:   "Legacy answer",
	})
	mock.appendEvent("sess-h", "t0-legacy", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t0-legacy",
		StopReason: "end_turn",
	})

	// Turn 2: Recorded with Codex harness, streamed via EventMessageDelta + EventMessageCompleted.
	mock.appendEvent("sess-h", "t1-codex", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t1-codex",
		Prompt:  "First modern turn",
		Harness: protocol.HarnessCodex,
	})
	mock.appendEvent("sess-h", "t1-codex", protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      "t1-codex",
		Instruction: "Keep it brief",
	})
	mock.appendEvent("sess-h", "t1-codex", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "a1",
		Role:      protocol.RoleAssistant,
		Delta:     "Codex ",
	})
	mock.appendEvent("sess-h", "t1-codex", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "a1",
		Role:      protocol.RoleAssistant,
		Content:   "Codex answer",
	})
	mock.appendEvent("sess-h", "t1-codex", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t1-codex",
		StopReason: "end_turn",
	})

	// Mid-session switch to Antigravity.
	mock.appendEvent("sess-h", "", protocol.EventSessionUpdated, protocol.Session{
		ID:      "sess-h",
		HostID:  "host-harness",
		Title:   "Harness switch history",
		Harness: protocol.HarnessAntigravity,
		Status:  protocol.SessionIdle,
	})

	// Turn 3: Recorded with Antigravity harness, direct EventMessageCompleted without deltas.
	mock.appendEvent("sess-h", "t2-agy", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t2-agy",
		Prompt:  "Second modern turn",
		Harness: protocol.HarnessAntigravity,
	})
	mock.appendEvent("sess-h", "t2-agy", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "a2",
		Role:      protocol.RoleAssistant,
		Content:   "Antigravity answer",
	})
	mock.appendEvent("sess-h", "t2-agy", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t2-agy",
		StopReason: "end_turn",
	})

	// Turn 4: Another legacy turn without harness after a modern turn -> must NOT leak t2-agy's harness.
	mock.appendEvent("sess-h", "t3-no-harness", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t3-no-harness",
		Prompt: "Unlabelled turn",
	})
	mock.appendEvent("sess-h", "t3-no-harness", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "a3",
		Role:      protocol.RoleAssistant,
		Delta:     "Unlabelled answer",
	})

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-harness",
		Name:    "harness-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-harness"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		tl := pool.Snapshot().Timelines["sess-h"]
		return tl != nil && len(tl.Messages) == 9
	})

	snap := pool.Snapshot()
	tl := snap.Timelines["sess-h"]
	if snap.Sessions["sess-h"].Harness != protocol.HarnessAntigravity {
		t.Fatalf("expected active session harness antigravity, got %q", snap.Sessions["sess-h"].Harness)
	}

	byID := make(map[string]client.TimelineMessage, len(tl.Messages))
	for _, m := range tl.Messages {
		byID[m.ID] = m
	}

	if byID["a0"].Harness != "" {
		t.Fatalf("legacy Turn 0 assistant harness = %q, want empty", byID["a0"].Harness)
	}
	if rawLegacy, err := json.Marshal(byID["a0"]); err != nil || strings.Contains(string(rawLegacy), `"harness"`) {
		t.Fatalf("expected empty TimelineMessage.Harness omitted from JSON, got %s (err=%v)", rawLegacy, err)
	}
	if byID["a1"].Harness != protocol.HarnessCodex {
		t.Fatalf("Turn 1 assistant harness = %q, want %q (must survive switch to antigravity)", byID["a1"].Harness, protocol.HarnessCodex)
	}
	if byID["a2"].Harness != protocol.HarnessAntigravity {
		t.Fatalf("Turn 2 assistant harness = %q, want %q", byID["a2"].Harness, protocol.HarnessAntigravity)
	}
	if byID["a3"].Harness != "" {
		t.Fatalf("Turn 3 unlabelled assistant harness = %q, want empty (no cross-turn leak)", byID["a3"].Harness)
	}
}

func TestProjectionDefensiveSessionUpdateAndTurnScopedIDs(t *testing.T) {
	token, _ := transport.GenerateBearerToken()
	mock := newMockDaemonServer("host-scope", "scope-box", token, nil)

	createdAt := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	initialCaps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsModelSwitch: true,
	}
	mock.appendEvent("sess-scope", "", protocol.EventSessionCreated, protocol.Session{
		ID:              "sess-scope",
		ProjectID:       "proj-scope",
		WorktreeID:      "wt-scope-1",
		HostID:          "host-scope",
		Title:           "Initial Title",
		Harness:         protocol.HarnessOMP,
		Model:           "anthropic/claude-sonnet-4",
		ReasoningEffort: "high",
		AccessMode:      protocol.AccessAutoEdit,
		Status:          protocol.SessionIdle,
		Capabilities:    initialCaps,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "/repo",
			WorktreePath: "/repo/wt1",
			Branch:       "feat/wt1",
			HeadSHA:      "abc1234",
			CapturedAt:   createdAt,
		},
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	})

	// Legacy partial EventSessionUpdated omitting ProjectID, WorktreeID, HostID, SourceContext, CreatedAt, Capabilities, etc.
	mock.appendEvent("sess-scope", "", protocol.EventSessionUpdated, protocol.Session{
		ID:     "sess-scope",
		Title:  "Retitled by Adapter",
		Status: protocol.SessionRunning,
	})

	// Turn 1: emits thought "msg-default-th-0" and assistant message "msg-default" (plus Codex-style "item_1").
	mock.appendEvent("sess-scope", "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t1",
		Prompt:  "First question",
		Harness: protocol.HarnessOMP,
	})
	mock.appendEvent("sess-scope", "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "msg-default-th-0",
		Delta:     "Turn 1 thinking",
	})
	mock.appendEvent("sess-scope", "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "msg-default-th-0",
		DurationMs: 120,
		Completed:  true,
	})
	mock.appendEvent("sess-scope", "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-default",
		Role:      protocol.RoleAssistant,
		Delta:     "Turn 1 ",
	})
	mock.appendEvent("sess-scope", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-default",
		Role:      protocol.RoleAssistant,
		Content:   "Turn 1 reply",
	})
	mock.appendEvent("sess-scope", "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "item_1",
		Role:      protocol.RoleAssistant,
		Content:   "Turn 1 item_1 reply",
	})
	mock.appendEvent("sess-scope", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t1",
		StopReason: "end_turn",
	})

	// Turn 2: reuses exact same "msg-default-th-0", "msg-default", and "item_1"!
	mock.appendEvent("sess-scope", "t2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t2",
		Prompt:  "Second question",
		Harness: protocol.HarnessOMP,
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "msg-default-th-0",
		Delta:     "Turn 2 ",
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "msg-default-th-0",
		Delta:      "thinking",
		DurationMs: 250,
		Completed:  true,
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-default",
		Role:      protocol.RoleAssistant,
		Delta:     "Turn 2 ",
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-default",
		Role:      protocol.RoleAssistant,
		Delta:     "streamed",
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-default",
		Role:      protocol.RoleAssistant,
		Content:   "Turn 2 reply",
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "item_1",
		Role:      protocol.RoleAssistant,
		Content:   "Turn 2 item_1 reply",
	})
	mock.appendEvent("sess-scope", "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t2",
		StopReason: "end_turn",
	})

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-scope",
		Name:    "scope-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-scope"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		tl := pool.Snapshot().Timelines["sess-scope"]
		return tl != nil && len(tl.Messages) == 6 && len(tl.Thoughts) == 2
	})

	snap := pool.Snapshot()

	// 1. Verify defensive EventSessionUpdated merge preserved omitted fields.
	gotSess := snap.Sessions["sess-scope"]
	if gotSess.ProjectID != "proj-scope" ||
		gotSess.WorktreeID != "wt-scope-1" ||
		gotSess.HostID != "host-scope" ||
		gotSess.Title != "Retitled by Adapter" ||
		gotSess.Harness != protocol.HarnessOMP ||
		gotSess.Model != "anthropic/claude-sonnet-4" ||
		gotSess.ReasoningEffort != "high" ||
		gotSess.AccessMode != protocol.AccessAutoEdit ||
		gotSess.Capabilities != initialCaps ||
		!gotSess.CreatedAt.Equal(createdAt) {
		t.Fatalf("defensive EventSessionUpdated merge lost fields: %+v", gotSess)
	}
	if gotSess.SourceContext == nil ||
		gotSess.SourceContext.Branch != "feat/wt1" ||
		gotSess.SourceContext.WorktreePath != "/repo/wt1" ||
		gotSess.SourceContext.HeadSHA != "abc1234" {
		t.Fatalf("defensive EventSessionUpdated merge lost SourceContext: %+v", gotSess.SourceContext)
	}

	// 2. Verify Turn 1 and Turn 2 messages are distinct, ordered properly, and never overwrite each other.
	tl := snap.Timelines["sess-scope"]
	if len(tl.Messages) != 6 {
		t.Fatalf("expected 6 messages (2 user + 4 assistant), got %d: %+v", len(tl.Messages), tl.Messages)
	}
	if tl.Messages[0].Role != protocol.RoleUser || tl.Messages[0].TurnID != "t1" {
		t.Fatalf("msg[0] = %+v, want t1 user", tl.Messages[0])
	}
	if tl.Messages[1].ID != "msg-default" || tl.Messages[1].TurnID != "t1" || tl.Messages[1].Content != "Turn 1 reply" || tl.Messages[1].Streaming {
		t.Fatalf("msg[1] = %+v, want t1 msg-default 'Turn 1 reply'", tl.Messages[1])
	}
	if tl.Messages[2].ID != "item_1" || tl.Messages[2].TurnID != "t1" || tl.Messages[2].Content != "Turn 1 item_1 reply" {
		t.Fatalf("msg[2] = %+v, want t1 item_1 'Turn 1 item_1 reply'", tl.Messages[2])
	}
	if tl.Messages[3].Role != protocol.RoleUser || tl.Messages[3].TurnID != "t2" {
		t.Fatalf("msg[3] = %+v, want t2 user", tl.Messages[3])
	}
	if tl.Messages[4].ID != "t2:msg-default" || tl.Messages[4].TurnID != "t2" || tl.Messages[4].Content != "Turn 2 reply" || tl.Messages[4].Streaming {
		t.Fatalf("msg[4] = %+v, want t2:msg-default 'Turn 2 reply'", tl.Messages[4])
	}
	if tl.Messages[5].ID != "t2:item_1" || tl.Messages[5].TurnID != "t2" || tl.Messages[5].Content != "Turn 2 item_1 reply" {
		t.Fatalf("msg[5] = %+v, want t2:item_1 'Turn 2 item_1 reply'", tl.Messages[5])
	}

	// 3. Verify Turn 1 and Turn 2 thoughts are distinct and accumulated under their respective turns.
	if len(tl.Thoughts) != 2 {
		t.Fatalf("expected 2 thought blocks, got %d: %+v", len(tl.Thoughts), tl.Thoughts)
	}
	if tl.Thoughts[0].ThoughtID != "msg-default-th-0" || tl.Thoughts[0].TurnID != "t1" || tl.Thoughts[0].Content != "Turn 1 thinking" || !tl.Thoughts[0].Completed {
		t.Fatalf("thought[0] = %+v, want t1 msg-default-th-0", tl.Thoughts[0])
	}
	if tl.Thoughts[1].ThoughtID != "t2:msg-default-th-0" || tl.Thoughts[1].TurnID != "t2" || tl.Thoughts[1].Content != "Turn 2 thinking" || tl.Thoughts[1].DurationMs != 250 || !tl.Thoughts[1].Completed {
		t.Fatalf("thought[1] = %+v, want t2:msg-default-th-0 'Turn 2 thinking'", tl.Thoughts[1])
	}
}

func TestPoolCursorResetSafetyValveOnServerSeqRegression(t *testing.T) {
	token, _ := transport.GenerateBearerToken()
	mock := newMockDaemonServer("host-reset", "reset-box", token, nil)

	// Server starts with a fresh DB at seq 1..3 while the client holds a stale local cursor (500).
	mock.appendEvent("sess-r1", "", protocol.EventSessionCreated, protocol.Session{
		ID:      "sess-r1",
		HostID:  "host-reset",
		Title:   "Fresh Store Session",
		Harness: protocol.HarnessAntigravity,
		Status:  protocol.SessionIdle,
	})
	mock.appendEvent("sess-r1", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-1",
		Prompt: "First prompt after DB reset",
	})
	mock.appendEvent("sess-r1", "turn-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "Replayed cleanly",
	})

	var (
		replayMu     sync.Mutex
		replayAfters []uint64
	)
	mock.onReplayPage = func(afterSeq uint64) {
		replayMu.Lock()
		replayAfters = append(replayAfters, afterSeq)
		replayMu.Unlock()
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var (
		evMu       sync.Mutex
		seenSeqs   []uint64
		subCounter atomic.Int64
	)
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnEvent: func(_ string, env protocol.EventEnvelope) {
			evMu.Lock()
			seenSeqs = append(seenSeqs, env.Seq)
			evMu.Unlock()
		},
	})
	defer pool.Close()
	unsub := pool.Subscribe(func() { subCounter.Add(1) })
	defer unsub()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-reset",
			Name:    "reset-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: 500, // Stale client cursor ahead of server CurrentSeq=3
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}

	if err := pool.ConnectHost(context.Background(), "host-reset"); err != nil {
		t.Fatalf("ConnectHost with stale cursor: %v", err)
	}

	st, ok := pool.HostState("host-reset")
	if !ok || st.Phase != client.PhaseLive || st.SyncLocalSeq != 3 || st.SyncTargetSeq != 3 {
		t.Fatalf("expected PhaseLive with cursor 3/3 after safety-valve reset, got %+v", st)
	}

	replayMu.Lock()
	gotAfters := append([]uint64(nil), replayAfters...)
	replayMu.Unlock()
	if len(gotAfters) == 0 || gotAfters[0] != 0 {
		t.Fatalf("expected events.replay starting from after_seq=0, got %v", gotAfters)
	}

	// Verify live event seq=4 is applied cleanly and not dropped.
	mock.appendEvent("sess-r1", "turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})
	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-reset")
		return st.SyncLocalSeq == 4
	})

	// Scenario 2: Server wipes DB completely back to CurrentSeq=0 and client reconnects.
	if err := pool.DisconnectHost("host-reset"); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	mock.mu.Lock()
	mock.nextSeq = 0
	mock.events = nil
	mock.mu.Unlock()

	if err := pool.ConnectHost(context.Background(), "host-reset"); err != nil {
		t.Fatalf("ConnectHost after full DB wipe to seq=0: %v", err)
	}
	stZero, _ := pool.HostState("host-reset")
	if stZero.Phase != client.PhaseLive || stZero.SyncLocalSeq != 0 || stZero.SyncTargetSeq != 0 {
		t.Fatalf("expected cursor reset to 0/0 on empty server store, got %+v", stZero)
	}

	// Subsequent live event seq=1 must be received cleanly instead of dropped as <= 4.
	mock.appendEvent("sess-r1", "turn-new", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-new",
		Prompt: "After full wipe",
	})
	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-reset")
		return st.SyncLocalSeq == 1
	})

	snap := pool.Snapshot()
	if snap.Sessions["sess-r1"].LastSeq != 1 {
		t.Fatalf("expected sess-r1 LastSeq=1 after wipe & live event, got %d", snap.Sessions["sess-r1"].LastSeq)
	}
	if subCounter.Load() == 0 {
		t.Fatal("expected subscriber notifications during cursor reset catch-up")
	}
}

func TestPoolHydrateHostWorkspaceAndPartialTolerance(t *testing.T) {
	token, _ := transport.GenerateBearerToken()
	mock := newMockDaemonServer("host-hyd", "hydrate-box", token, nil)

	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.projects["proj-h1"] = protocol.Project{
		ID:            "proj-h1",
		HostID:        "host-hyd",
		Name:          "skein-core",
		RootPath:      "/srv/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-h1"] = []protocol.WorktreeInfo{
		{
			ID:        "wt-h1",
			ProjectID: "proj-h1",
			Name:      "main",
			Path:      "/srv/skein",
			Branch:    "main",
			IsMain:    true,
			UpdatedAt: now,
		},
	}
	mock.branches = map[string][]protocol.BranchRef{
		"proj-h1": {
			{Name: "main", Current: true, IsDefault: true, WorktreeID: "wt-h1"},
			{Name: "feat/mobile", WorktreeID: ""},
		},
	}
	mock.sessions["sess-h1"] = protocol.Session{
		ID:         "sess-h1",
		ProjectID:  "proj-h1",
		WorktreeID: "wt-h1",
		HostID:     "host-hyd",
		Title:      "Hydrated Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	mock.approvals["appr-h1"] = protocol.ApprovalRequest{
		ApprovalID: "appr-h1",
		SessionID:  "sess-h1",
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  now,
	}
	mock.onPeerPolicyGet = func(p protocol.PeerPolicyGetParams) (any, *protocol.RPCError) {
		return protocol.PeerPolicyGetResult{
			ProjectID: p.ProjectID,
			Policy:    protocol.DefaultPeerPolicy(),
		}, nil
	}
	mock.onPeerList = func(p protocol.PeerListParams) (protocol.PeerListResult, *protocol.RPCError) {
		return protocol.PeerListResult{
			ProjectID: p.ProjectID,
			Peers: []protocol.PeerPresence{
				{SessionID: "sess-h1", ProjectID: p.ProjectID, Title: "Hydrated Session", Status: protocol.SessionRunning},
			},
			Overlaps: []protocol.FileOverlap{
				{ProjectID: p.ProjectID, FilePath: "main.go", SessionIDs: []string{"sess-h1", "sess-h2"}, DetectedAt: now},
			},
			Policy: protocol.DefaultPeerPolicy(),
		}, nil
	}
	var peerMessagesFail atomic.Bool
	mock.onPeerMessages = func(p protocol.PeerMessagesParams) (protocol.PeerMessagesResult, *protocol.RPCError) {
		if peerMessagesFail.Load() {
			return protocol.PeerMessagesResult{}, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "peer disabled", nil)
		}
		return protocol.PeerMessagesResult{
			Messages: []protocol.PeerMessage{
				{
					ID:            "pmsg-h1",
					ProjectID:     p.ProjectID,
					FromSessionID: "sess-h2",
					ToSessionID:   "sess-h1",
					Kind:          protocol.PeerMsgInfo,
					Body:          "Hydrated peer note",
					CreatedAt:     now,
				},
			},
			UnreadCount: 1,
		}, nil
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	var notifyCount atomic.Int64
	unsub := pool.Subscribe(func() { notifyCount.Add(1) })
	defer unsub()

	// Unknown / disconnected host must fail fast.
	if err := pool.HydrateHostWorkspace(context.Background(), "host-unknown"); err == nil {
		t.Fatal("expected error hydrating unknown host")
	}

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-hyd",
		Name:    "hydrate-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(context.Background(), "host-hyd"); err == nil {
		t.Fatal("expected error hydrating disconnected host")
	}

	if err := pool.ConnectHost(context.Background(), "host-hyd"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. Full workspace hydration
	if err := pool.HydrateHostWorkspace(context.Background(), "host-hyd"); err != nil {
		t.Fatalf("HydrateHostWorkspace(full): %v", err)
	}

	snap := pool.Snapshot()
	if len(snap.Projects) != 1 || snap.Projects[0].ID != "proj-h1" {
		t.Fatalf("expected proj-h1 hydrated, got %+v", snap.Projects)
	}
	if len(snap.Worktrees["proj-h1"]) != 1 || snap.Worktrees["proj-h1"][0].ID != "wt-h1" {
		t.Fatalf("expected wt-h1 hydrated, got %+v", snap.Worktrees)
	}
	if len(snap.Branches["proj-h1"]) != 2 {
		t.Fatalf("expected 2 branches hydrated, got %+v", snap.Branches)
	}
	if _, ok := snap.DiffForWorktree("wt-h1"); !ok {
		t.Fatalf("expected worktree diff hydrated for wt-h1")
	}
	if _, ok := snap.Diffs["sess-h1"]; !ok {
		t.Fatalf("expected session diff linked for sess-h1")
	}
	sess, ok := snap.Sessions["sess-h1"]
	if !ok || sess.UnreadApprovals != 1 || sess.Status != protocol.SessionWaitingApproval {
		t.Fatalf("expected sess-h1 with 1 approval & waiting_approval, got %+v (ok=%v)", sess, ok)
	}
	if len(snap.AllApprovals()) != 1 || snap.AllApprovals()[0].ApprovalID != "appr-h1" {
		t.Fatalf("expected appr-h1 hydrated, got %+v", snap.AllApprovals())
	}
	if _, ok := snap.PeerPresences["sess-h1"]; !ok {
		t.Fatalf("expected peer presence hydrated for sess-h1, got %+v", snap.PeerPresences)
	}
	if len(snap.PeerOverlaps["proj-h1"]) != 1 {
		t.Fatalf("expected peer overlap hydrated for proj-h1, got %+v", snap.PeerOverlaps)
	}
	if tl := snap.Timelines["sess-h1"]; tl == nil || len(tl.PeerMessages) != 1 || tl.PeerMessages[0].ID != "pmsg-h1" {
		t.Fatalf("expected project peer message hydrated into sess-h1 timeline, got %+v", tl)
	}
	if notifyCount.Load() == 0 {
		t.Fatal("expected subscribers notified during HydrateHostWorkspace")
	}

	// 2. Partial optional sub-call failures (peer disabled + branches MethodNotFound) do NOT block hydration.
	peerMessagesFail.Store(true)
	mock.mu.Lock()
	mock.branches = nil
	mock.mu.Unlock()
	if err := pool.HydrateHostWorkspace(context.Background(), "host-hyd"); err != nil {
		t.Fatalf("expected optional sub-call failures to degrade gracefully, got %v", err)
	}
}

func TestPoolNormalizesDaemonLocalHostIDForProjectsSessionsEventsAndModelRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	// Simulate real skeind whose internal HostID is "local", paired on mobile as "host-MY-WORKSTATION".
	mock := newMockDaemonServer("local", "MY-WORKSTATION", token, nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.mu.Lock()
	mock.projects["proj-local-1"] = protocol.Project{
		ID:            "proj-local-1",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-local-1"] = []protocol.WorktreeInfo{
		{ID: "wt-local-1", ProjectID: "proj-local-1", Name: "main", Branch: "main", IsMain: true, UpdatedAt: now},
	}
	mock.sessions["sess-local-1"] = protocol.Session{
		ID:         "sess-local-1",
		ProjectID:  "proj-local-1",
		WorktreeID: "wt-local-1",
		HostID:     "local",
		Title:      "Paired session",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	mock.harnesses = []protocol.HarnessInfo{
		{Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, CatalogStatus: "loading"},
	}
	mock.onRefreshModels = func(p protocol.RefreshHarnessModelsParams) ([]protocol.HarnessInfo, *protocol.RPCError) {
		return []protocol.HarnessInfo{
			{
				Kind:          protocol.HarnessCodex,
				DisplayName:   "Codex",
				Available:     true,
				CatalogStatus: "ready",
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.4-codex", DisplayName: "GPT-5.4 Codex", Default: true, Efforts: []string{"low", "medium", "high"}},
				},
			},
		}, nil
	}
	mock.mu.Unlock()

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{
		ClientName:           "skein-mobile",
		ClientPlatform:       "mobile",
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	const pairedHostID = "host-MY-WORKSTATION"
	if err := pool.AddHost(protocol.HostInfo{
		ID:      pairedHostID,
		Name:    "MY-WORKSTATION",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, pairedHostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, pairedHostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	snap := pool.Snapshot()
	if len(snap.Projects) != 1 || snap.Projects[0].HostID != pairedHostID {
		t.Fatalf("expected project HostID normalized to %q, got %+v", pairedHostID, snap.Projects)
	}
	sess, ok := snap.Sessions["sess-local-1"]
	if !ok || sess.HostID != pairedHostID {
		t.Fatalf("expected session HostID normalized to %q, got %+v (ok=%v)", pairedHostID, sess, ok)
	}
	if _, linked := snap.Diffs["sess-local-1"]; !linked {
		t.Fatalf("expected HydrateHostWorkspace Phase 4 to link diff for normalized session HostID")
	}

	// Server-pushed EventSessionUpdated with daemon's internal HostID "local" must NOT clobber pairedHostID.
	mock.appendEvent("sess-local-1", "", protocol.EventSessionUpdated, protocol.Session{
		ID:     "sess-local-1",
		HostID: "local",
		Title:  "Updated remotely",
	})
	waitForCondition(t, 2*time.Second, func() bool {
		cur := pool.Snapshot().Sessions["sess-local-1"]
		return cur.Title == "Updated remotely"
	})
	if got := pool.Snapshot().Sessions["sess-local-1"].HostID; got != pairedHostID {
		t.Fatalf("EventSessionUpdated clobbered HostID: got %q, want %q", got, pairedHostID)
	}

	// RefreshHarnessModels using session.HostID must succeed and update the host catalog.
	refreshed, err := pool.RefreshHarnessModels(ctx, sess.HostID, protocol.HarnessCodex, true)
	if err != nil {
		t.Fatalf("RefreshHarnessModels(%q): %v", sess.HostID, err)
	}
	if len(refreshed) != 1 || len(refreshed[0].Models) != 1 || refreshed[0].Models[0].ID != "gpt-5.4-codex" {
		t.Fatalf("unexpected refreshed harnesses: %+v", refreshed)
	}
	hs, found := pool.HostState(pairedHostID)
	if !found || len(hs.Harnesses) != 1 || len(hs.Harnesses[0].Models) != 1 || hs.Harnesses[0].Models[0].ID != "gpt-5.4-codex" {
		t.Fatalf("unexpected HostState harnesses after refresh: %+v (found=%v)", hs, found)
	}
}

func TestPoolHydrateSessionTimelineBackfillsSkippedHistoryIdempotently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-bf", "backfill-box", token, nil)
	mock.replayPageMax = 3 // Force multi-page per-session events.replay pagination.
	now := time.Now().UTC().Truncate(time.Millisecond)

	mock.projects["proj-bf"] = protocol.Project{
		ID:            "proj-bf",
		HostID:        "host-bf",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-bf"] = []protocol.WorktreeInfo{
		{ID: "wt-bf", ProjectID: "proj-bf", Name: "main", Branch: "main", IsMain: true, UpdatedAt: now},
	}

	// Historical Turn 1 & Turn 2 on sess-bf-1 + Turn 1 on sess-bf-2.
	mock.appendEvent("sess-bf-1", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-bf-1",
		ProjectID:  "proj-bf",
		WorktreeID: "wt-bf",
		HostID:     "host-bf",
		Title:      "Backfill Session 1",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Prompt:  "Explain event projection",
		Harness: protocol.HarnessCodex,
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-1",
		Delta:     "Inspecting projectionStore...",
		Completed: true,
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "read_file",
		Kind:       "read",
		Status:     "running",
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-1",
		OutputDelta: "ok-lines",
		Status:      "completed",
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "Part A ",
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "Part B",
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "Part A Part B",
	})
	mock.appendEvent("sess-bf-1", "turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})

	mock.appendEvent("sess-bf-2", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-bf-2",
		ProjectID:  "proj-bf",
		WorktreeID: "wt-bf",
		HostID:     "host-bf",
		Title:      "Backfill Session 2",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	mock.appendEvent("sess-bf-2", "turn-s2-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-s2-1",
		Prompt:  "Check mobile reconnect",
		Harness: protocol.HarnessAntigravity,
	})
	mock.appendEvent("sess-bf-2", "turn-s2-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-s2-1",
		Role:      protocol.RoleAssistant,
		Content:   "Reconnect verified.",
	})
	mock.appendEvent("sess-bf-2", "turn-s2-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-s2-1",
		StopReason: "end_turn",
	})

	mock.appendEvent("sess-bf-1", "turn-2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-2",
		Prompt:  "Add idempotent backfill",
		Harness: protocol.HarnessCodex,
	})
	mock.appendEvent("sess-bf-1", "turn-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Delta:     "Implemented ",
	})
	mock.appendEvent("sess-bf-1", "turn-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Delta:     "without duplicates.",
	})
	lastHistorical := mock.appendEvent("sess-bf-1", "turn-2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-2",
		StopReason: "end_turn",
	})

	mock.mu.Lock()
	mock.sessions["sess-bf-1"] = protocol.Session{
		ID:         "sess-bf-1",
		ProjectID:  "proj-bf",
		WorktreeID: "wt-bf",
		HostID:     "host-bf",
		Title:      "Backfill Session 1",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		LastSeq:    lastHistorical.Seq,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	mock.sessions["sess-bf-2"] = protocol.Session{
		ID:         "sess-bf-2",
		ProjectID:  "proj-bf",
		WorktreeID: "wt-bf",
		HostID:     "host-bf",
		Title:      "Backfill Session 2",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		LastSeq:    13,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	mock.mu.Unlock()

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	// Register with InitialSeq = lastHistorical.Seq so ConnectHost skips initial replay.
	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-bf",
			Name:    "backfill-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: lastHistorical.Seq,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-bf"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Timeline is initially absent because InitialSeq skipped 1..lastHistorical.Seq.
	if tl := pool.Snapshot().Timelines["sess-bf-1"]; tl != nil && len(tl.Messages) > 0 {
		t.Fatalf("expected empty timeline before hydration when InitialSeq skipped replay, got %+v", tl.Messages)
	}

	// Push a live Turn 3 BEFORE HydrateHostWorkspace runs to verify out-of-order historical backfill
	// orders Turn 1..2 before Turn 3 and preserves live running status without duplicating Turn 3.
	mock.appendEvent("sess-bf-1", "turn-3", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-3",
		Prompt:  "Live turn 3 prompt",
		Harness: protocol.HarnessCodex,
	})
	liveEvt := mock.appendEvent("sess-bf-1", "turn-3", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-3",
		Role:      protocol.RoleAssistant,
		Delta:     "Live streaming reply",
	})
	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-bf")
		return st.SyncLocalSeq == liveEvt.Seq
	})

	// HydrateHostWorkspace must backfill all skipped turns for both sessions.
	if err := pool.HydrateHostWorkspace(ctx, "host-bf"); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	assertTimeline1 := func(wantContents []string) {
		t.Helper()
		snap := pool.Snapshot()
		tl := snap.Timelines["sess-bf-1"]
		if tl == nil {
			t.Fatal("expected sess-bf-1 timeline to exist")
		}
		if len(tl.Messages) != len(wantContents) {
			t.Fatalf("sess-bf-1 message count = %d, want %d: %+v", len(tl.Messages), len(wantContents), tl.Messages)
		}
		for i, want := range wantContents {
			if tl.Messages[i].Content != want {
				t.Fatalf("sess-bf-1 message[%d] = %q, want %q", i, tl.Messages[i].Content, want)
			}
		}
		if len(tl.Thoughts) != 1 || tl.Thoughts[0].Content != "Inspecting projectionStore..." {
			t.Fatalf("unexpected sess-bf-1 thoughts: %+v", tl.Thoughts)
		}
		if len(tl.ToolCalls) != 1 || tl.ToolCalls[0].Output != "ok-lines" {
			t.Fatalf("unexpected sess-bf-1 tool calls: %+v", tl.ToolCalls)
		}
	}

	wantAfterHydrate := []string{
		"Explain event projection",
		"Part A Part B",
		"Add idempotent backfill",
		"Implemented without duplicates.",
		"Live turn 3 prompt",
		"Live streaming reply",
	}
	assertTimeline1(wantAfterHydrate)

	snap1 := pool.Snapshot()
	if gotStatus := snap1.Sessions["sess-bf-1"].Status; gotStatus != protocol.SessionRunning {
		t.Fatalf("expected live SessionRunning status preserved after historical backfill, got %q", gotStatus)
	}
	tl2 := snap1.Timelines["sess-bf-2"]
	if tl2 == nil || len(tl2.Messages) != 2 || tl2.Messages[0].Content != "Check mobile reconnect" || tl2.Messages[1].Content != "Reconnect verified." {
		t.Fatalf("expected sess-bf-2 backfilled cleanly, got %+v", tl2)
	}

	// Re-running HydrateSessionTimeline and HydrateHostWorkspace must produce zero duplicates.
	if err := pool.HydrateSessionTimeline(ctx, "host-bf", "sess-bf-1"); err != nil {
		t.Fatalf("HydrateSessionTimeline(repeat): %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, "host-bf"); err != nil {
		t.Fatalf("HydrateHostWorkspace(repeat): %v", err)
	}
	assertTimeline1(wantAfterHydrate)

	// Disconnect, append Turn 3 completion + Turn 4 while offline, reconnect, and re-hydrate.
	if err := pool.DisconnectHost("host-bf"); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	mock.appendEvent("sess-bf-1", "turn-3", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-3",
		StopReason: "end_turn",
	})
	mock.appendEvent("sess-bf-1", "turn-4", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-4",
		Prompt:  "Prompt while disconnected",
		Harness: protocol.HarnessCodex,
	})
	mock.appendEvent("sess-bf-1", "turn-4", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-4",
		Role:      protocol.RoleAssistant,
		Content:   "Reply while disconnected",
	})
	finalEvt := mock.appendEvent("sess-bf-1", "turn-4", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-4",
		StopReason: "end_turn",
	})
	mock.mu.Lock()
	s1 := mock.sessions["sess-bf-1"]
	s1.LastSeq = finalEvt.Seq
	mock.sessions["sess-bf-1"] = s1
	mock.mu.Unlock()

	if err := pool.ConnectHost(ctx, "host-bf"); err != nil {
		t.Fatalf("ConnectHost(reconnect): %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, "host-bf"); err != nil {
		t.Fatalf("HydrateHostWorkspace(after reconnect): %v", err)
	}

	assertTimeline1(append(wantAfterHydrate, "Prompt while disconnected", "Reply while disconnected"))
}

func TestPoolSendMessageOptimisticReconciliationAndLegacyFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Mock server that does NOT implement MethodTurnSend (falls back via default / MethodNotFound)
	// and rejects MethodTurnStart with ErrSessionBusy to verify automatic fallback to MethodTurnQueue!
	mock := newMockDaemonServer("host-sm", "sm-host", "tok", nil)
	now := time.Now().UTC()
	mock.sessions["sess-sm"] = protocol.Session{
		ID:        "sess-sm",
		ProjectID: "proj-sm",
		HostID:    "host-sm",
		Title:     "SendMessage Fallback",
		Harness:   protocol.HarnessOpenCode,
		Status:    protocol.SessionIdle,
		Capabilities: protocol.Capabilities{
			CanSteer:       false,
			SupportsCancel: true,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	mock.onTurnStart = func(_ json.RawMessage) (any, *protocol.RPCError, bool) {
		return nil, protocol.NewRPCError(protocol.CodeConflict, protocol.ErrSessionBusy, "already running", nil), true
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-sm",
			Name:    "sm-host",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token: "tok",
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-sm"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	res, err := pool.SendMessage(ctx, "host-sm", protocol.SendTurnParams{
		SessionID: "sess-sm",
		Prompt:    "Interject despite stale idle status",
		Delivery:  protocol.SendDeliveryAuto,
	}, "cmsg-fallback-1")
	if err != nil {
		t.Fatalf("SendMessage fallback failed: %v", err)
	}
	if res.Action != "queued" || res.QueueID == "" {
		t.Fatalf("unexpected fallback SendMessage result=%+v", res)
	}

	snap := pool.Snapshot()
	tl := snap.Timelines["sess-sm"]
	if tl == nil || len(tl.Optimistic) != 0 {
		t.Fatalf("expected optimistic message reconciled/cleared after queued fallback, got %+v", tl)
	}
}

// -----------------------------------------------------------------------------
// Slice C Regression Tests: RPC Write Cancellation Safety, Backfill Gap Auto-Reconnect,
// and Pool.ResumeConnections (Backoff Wake + Stale Live Liveness Probe)
// -----------------------------------------------------------------------------

type cancelPoisonStream struct {
	mu           sync.Mutex
	closed       bool
	poisoned     bool
	writeCalls   atomic.Int32
	writeEntered chan struct{}
	allowWrite   chan struct{}
	readCh       chan []byte
	closedCh     chan struct{}
}

func newCancelPoisonStream() *cancelPoisonStream {
	return &cancelPoisonStream{
		writeEntered: make(chan struct{}, 4),
		allowWrite:   make(chan struct{}),
		readCh:       make(chan []byte, 16),
		closedCh:     make(chan struct{}),
	}
}

func (s *cancelPoisonStream) Mode() protocol.TransportMode { return protocol.TransportWSS }

func (s *cancelPoisonStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case frame := <-s.readCh:
		return frame, nil
	case <-s.closedCh:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *cancelPoisonStream) WriteFrame(ctx context.Context, payload []byte) error {
	call := s.writeCalls.Add(1)
	s.mu.Lock()
	if s.closed || s.poisoned {
		s.mu.Unlock()
		return io.ErrClosedPipe
	}
	s.mu.Unlock()

	if call == 1 {
		// Hold the first write open until test signals allowWrite, while watching ctx.Done()
		// just like coder/websocket's context.AfterFunc -> c.close().
		s.writeEntered <- struct{}{}
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.poisoned = true
			if !s.closed {
				s.closed = true
				close(s.closedCh)
			}
			s.mu.Unlock()
			return ctx.Err()
		case <-s.allowWrite:
		}
	}

	// Echo a successful JSON-RPC response for the request ID.
	var req protocol.Request
	if err := json.Unmarshal(payload, &req); err == nil && req.ID != nil {
		resp, _ := protocol.NewResponse(*req.ID, map[string]any{"ok": true, "method": req.Method})
		raw, _ := json.Marshal(resp)
		s.readCh <- raw
	}
	return nil
}

func (s *cancelPoisonStream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.closedCh)
	}
	return nil
}

func TestRPCConnCallerCancelDoesNotKillSharedStream(t *testing.T) {
	t.Run("mid_write_caller_cancel_does_not_poison_stream", func(t *testing.T) {
		stream := newCancelPoisonStream()
		var disconnected atomic.Bool
		conn := client.NewRPCConn(stream, nil, func(error) {
			disconnected.Store(true)
		})
		defer func() { _ = conn.Close() }()

		// 1. Pre-canceled context must abort before touching stream.WriteFrame.
		preCanceled, preCancel := context.WithCancel(context.Background())
		preCancel()
		if err := conn.Call(preCanceled, protocol.MethodDaemonPing, map[string]any{}, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled for pre-canceled RPC, got %v", err)
		}
		if stream.writeCalls.Load() != 0 {
			t.Fatalf("pre-canceled RPC must not invoke WriteFrame, got %d calls", stream.writeCalls.Load())
		}

		// 2. Cancel caller context WHILE WriteFrame is in flight.
		callCtx, cancelCall := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			errCh <- conn.Call(callCtx, "slow.write", map[string]any{}, nil)
		}()

		select {
		case <-stream.writeEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for WriteFrame to start")
		}

		cancelCall()
		// Give any hypothetical ctx watcher a moment to observe cancellation before releasing write.
		time.Sleep(30 * time.Millisecond)
		close(stream.allowWrite)

		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected canceled call to return context.Canceled, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for canceled RPC to return")
		}

		stream.mu.Lock()
		poisoned := stream.poisoned
		stream.mu.Unlock()
		if poisoned {
			t.Fatal("caller context cancellation poisoned the shared transport stream")
		}
		if disconnected.Load() {
			t.Fatal("caller context cancellation unexpectedly triggered onDisconnect")
		}

		// 3. Subsequent RPCs on the same RPCConn must still succeed cleanly.
		var out map[string]any
		if err := conn.Call(context.Background(), protocol.MethodDaemonPing, map[string]any{}, &out); err != nil {
			t.Fatalf("subsequent RPC after caller cancel failed: %v", err)
		}
		if out["ok"] != true {
			t.Fatalf("unexpected subsequent RPC result: %+v", out)
		}
	})

	t.Run("real_websocket_mid_flight_cancel_preserves_connection", func(t *testing.T) {
		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		mock := newMockDaemonServer("host-cancel-ws", "cancel-ws", token, nil)
		pingEntered := make(chan struct{}, 1)
		releasePing := make(chan struct{})
		t.Cleanup(func() {
			select {
			case <-releasePing:
			default:
				close(releasePing)
			}
		})
		var pingCalls atomic.Int32
		mock.onDaemonPing = func(ctx context.Context) (any, *protocol.RPCError, bool) {
			if pingCalls.Add(1) == 1 {
				select {
				case pingEntered <- struct{}{}:
				default:
				}
				select {
				case <-releasePing:
				case <-ctx.Done():
					return nil, nil, false
				}
			}
			return map[string]any{"pong": true}, nil, false
		}

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		stream, err := transport.NewLocalDialer().Dial(context.Background(), transport.EndpointConfig{
			HostID:      "host-cancel-ws",
			PrimaryMode: protocol.TransportLocal,
			Address:     wsAddr,
			Token:       token,
		})
		if err != nil {
			t.Fatalf("Dial: %v", err)
		}
		var disconnected atomic.Bool
		conn := client.NewRPCConn(stream, nil, func(error) {
			disconnected.Store(true)
		})
		defer func() { _ = conn.Close() }()

		var hs protocol.AuthHandshakeResponse
		if err := conn.Call(context.Background(), protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
			Token:         token,
			ClientName:    "test",
			ClientVersion: "0.1.0",
			SchemaVersion: protocol.SchemaVersion,
		}, &hs); err != nil {
			t.Fatalf("auth.handshake: %v", err)
		}

		reqCtx, cancelReq := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			errCh <- conn.Call(reqCtx, protocol.MethodDaemonPing, map[string]any{}, nil)
		}()

		select {
		case <-pingEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for server to receive ping")
		}
		cancelReq()

		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for canceled RPC")
		}
		close(releasePing)

		if disconnected.Load() {
			t.Fatal("real websocket RPCConn unexpectedly disconnected after caller cancel")
		}

		var pong map[string]any
		if err := conn.Call(context.Background(), protocol.MethodDaemonPing, map[string]any{}, &pong); err != nil {
			t.Fatalf("subsequent RPC over real websocket failed: %v", err)
		}
		if pong["pong"] != true {
			t.Fatalf("unexpected pong response: %+v", pong)
		}
	})
}

func TestBackfillGapFailureTriggersAutoReconnect(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-bf-fail", "bf-fail", token, nil)

	var all []protocol.EventEnvelope
	appendEv := func(seq uint64, typ protocol.EventType, payload any) protocol.EventEnvelope {
		ev, eErr := protocol.NewEventEnvelope(seq, seq, "sess-bf-fail", "t-1", time.Now().UTC(), typ, payload)
		if eErr != nil {
			t.Fatalf("NewEventEnvelope: %v", eErr)
		}
		all = append(all, *ev)
		return *ev
	}
	appendEv(1, protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-bf-fail",
		HostID: "host-bf-fail",
		Title:  "Backfill Fail Reconnect",
		Status: protocol.SessionRunning,
	})
	for seq := uint64(2); seq <= 5; seq++ {
		appendEv(seq, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-bf-fail",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("[%d]", seq),
		})
	}
	ev6 := appendEv(6, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-bf-fail",
		Role:      protocol.RoleAssistant,
		Delta:     "[6]",
	})
	ev7 := appendEv(7, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-bf-fail",
		Role:      protocol.RoleAssistant,
		Delta:     "[7]",
	})

	mock.mu.Lock()
	mock.events = append([]protocol.EventEnvelope(nil), all[:5]...)
	mock.nextSeq = 5
	mock.mu.Unlock()

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var (
		phaseMu sync.Mutex
		phases  []client.ConnectionPhase
	)
	pool := client.NewPool(client.PoolOptions{
		ReconnectSchedule: []time.Duration{25 * time.Millisecond, 50 * time.Millisecond},
		OnPhaseChange: func(st client.HostState) {
			if st.Host.ID == "host-bf-fail" {
				phaseMu.Lock()
				phases = append(phases, st.Phase)
				phaseMu.Unlock()
			}
		},
	})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-bf-fail",
		Name:    "bf-fail",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-bf-fail"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	var backfillReplayCalls atomic.Int32
	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if backfillReplayCalls.Add(1) == 1 {
			return protocol.ReplayEventsResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "simulated transient replay failure", nil), false
		}
		return protocol.ReplayEventsResult{
			Events:     []protocol.EventEnvelope{ev6, ev7},
			CurrentSeq: 7,
			HasMore:    false,
		}, nil, false
	}

	// Store seq 6 and 7 on server, push only seq 7 to trigger live backfillGap.
	mock.mu.Lock()
	mock.events = append(mock.events, ev6, ev7)
	mock.nextSeq = 7
	mock.mu.Unlock()
	mock.broadcastEvent(ev7)

	// Pool must recover via auto-reconnect (handshakeCount >= 2) and reach PhaseLive at seq 7.
	waitForCondition(t, 3*time.Second, func() bool {
		st, ok := pool.HostState("host-bf-fail")
		return ok && st.Phase == client.PhaseLive && st.Host.Connected && st.SyncLocalSeq == 7 && mock.handshakeCount.Load() >= 2
	})

	tl := pool.Snapshot().Timelines["sess-bf-fail"]
	if tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "[2][3][4][5][6][7]" {
		t.Fatalf("expected full contiguous timeline [2..7] after auto-reconnect, got %+v", tl)
	}

	phaseMu.Lock()
	gotPhases := append([]client.ConnectionPhase(nil), phases...)
	phaseMu.Unlock()
	if !containsSubsequence(gotPhases, []client.ConnectionPhase{
		client.PhaseLive,
		client.PhaseSyncingSeq,
		client.PhaseDisconnected,
		client.PhaseLive,
	}) {
		t.Fatalf("expected PhaseLive -> PhaseSyncingSeq -> PhaseDisconnected -> PhaseLive, got %v", gotPhases)
	}
}

func TestResumeConnectionsWakesBackoffAndDetectsStaleLive(t *testing.T) {
	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	// Host A: disconnected and sleeping on a 10s backoff timer.
	mockA := newMockDaemonServer("host-resume-backoff", "resume-backoff", token, nil)
	mockA.appendEvent("sess-a", "", protocol.EventSessionCreated, protocol.Session{
		ID:     "sess-a",
		HostID: "host-resume-backoff",
		Title:  "Backoff Host",
		Status: protocol.SessionIdle,
	})
	srvA := startMockHTTPServer(t, mockA)
	wsAddrA := "ws://" + strings.TrimPrefix(srvA.URL, "http://") + "/ws"

	// Host B: appears PhaseLive, but first daemon.ping hangs (simulating half-open dead TCP socket).
	mockB := newMockDaemonServer("host-resume-stale", "resume-stale", token, nil)
	releaseHungPing := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-releaseHungPing:
		default:
			close(releaseHungPing)
		}
	})
	var pingCallsB atomic.Int32
	mockB.onDaemonPing = func(ctx context.Context) (any, *protocol.RPCError, bool) {
		if pingCallsB.Add(1) == 1 {
			select {
			case <-releaseHungPing:
			case <-ctx.Done():
			}
			return nil, nil, false
		}
		return map[string]any{"pong": true}, nil, false
	}
	srvB := startMockHTTPServer(t, mockB)
	wsAddrB := "ws://" + strings.TrimPrefix(srvB.URL, "http://") + "/ws"

	// Host C: manually disconnected; must NOT be reconnected by ResumeConnections.
	mockC := newMockDaemonServer("host-resume-manual", "resume-manual", token, nil)
	srvC := startMockHTTPServer(t, mockC)
	wsAddrC := "ws://" + strings.TrimPrefix(srvC.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{
		ReconnectSchedule: []time.Duration{10 * time.Second},
		ResumePingTimeout: 150 * time.Millisecond,
	})
	defer func() { _ = pool.Close() }()

	for _, h := range []protocol.HostInfo{
		{ID: "host-resume-backoff", Name: "resume-backoff", Mode: protocol.TransportLocal, Address: wsAddrA},
		{ID: "host-resume-stale", Name: "resume-stale", Mode: protocol.TransportLocal, Address: wsAddrB},
		{ID: "host-resume-manual", Name: "resume-manual", Mode: protocol.TransportLocal, Address: wsAddrC},
	} {
		if err := pool.AddHost(h, token); err != nil {
			t.Fatalf("AddHost(%s): %v", h.ID, err)
		}
		if err := pool.ConnectHost(context.Background(), h.ID); err != nil {
			t.Fatalf("ConnectHost(%s): %v", h.ID, err)
		}
	}

	// Manually disconnect Host C.
	if err := pool.DisconnectHost("host-resume-manual"); err != nil {
		t.Fatalf("DisconnectHost(host-resume-manual): %v", err)
	}

	// Trigger unexpected disconnect on Host A so it sleeps on the 10s reconnect backoff.
	mockA.dropTurnStarts.Store(true)
	_, _ = pool.StartTurn(context.Background(), "host-resume-backoff", protocol.StartTurnParams{
		SessionID: "sess-a",
		Prompt:    "force drop",
	}, "cmsg-resume-drop")
	mockA.dropTurnStarts.Store(false)

	waitForCondition(t, 2*time.Second, func() bool {
		st, ok := pool.HostState("host-resume-backoff")
		return ok && st.Phase == client.PhaseDisconnected
	})

	// Call ResumeConnections and verify:
	// (a) Host A wakes immediately (well under the 10s backoff) and returns to PhaseLive.
	// (b) Host B fails the 150ms daemon.ping liveness probe, force-disconnects, and reconnects to PhaseLive.
	// (c) Host C remains manually disconnected.
	started := time.Now()
	pool.ResumeConnections(context.Background())

	waitForCondition(t, 2*time.Second, func() bool {
		stA, okA := pool.HostState("host-resume-backoff")
		stB, okB := pool.HostState("host-resume-stale")
		return okA && stA.Phase == client.PhaseLive && stA.Host.Connected && mockA.handshakeCount.Load() >= 2 &&
			okB && stB.Phase == client.PhaseLive && stB.Host.Connected && mockB.handshakeCount.Load() >= 2
	})
	if elapsed := time.Since(started); elapsed >= 3*time.Second {
		t.Fatalf("expected ResumeConnections recovery well before 10s backoff, took %v", elapsed)
	}

	if stC, okC := pool.HostState("host-resume-manual"); !okC || stC.Phase != client.PhaseDisconnected {
		t.Fatalf("expected manually disconnected host to stay PhaseDisconnected, got %+v", stC)
	}
	if mockC.handshakeCount.Load() != 1 {
		t.Fatalf("expected manually disconnected host not to reconnect, got %d handshakes", mockC.handshakeCount.Load())
	}
}

func TestSessionParentLineagePreservedAndPeerSpawnProjected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-spawn", "spawn-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var received atomic.Int32
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnEvent: func(_ string, _ protocol.EventEnvelope) {
			received.Add(1)
		},
	})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-spawn",
		Name:    "spawn-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-spawn"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)

	// 1. EventSessionCreated establishes parent and child with ParentSessionID.
	mock.appendEvent("sess-parent", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-parent",
		ProjectID: "proj-1",
		HostID:    "host-spawn",
		Title:     "Parent Coordinator",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: now,
		UpdatedAt: now,
	})
	mock.appendEvent("sess-child", "", protocol.EventSessionCreated, protocol.Session{
		ID:              "sess-child",
		ProjectID:       "proj-1",
		WorktreeID:      "wt-1",
		HostID:          "host-spawn",
		ParentSessionID: "sess-parent",
		Title:           "Spawned Worker",
		Harness:         protocol.HarnessAntigravity,
		Model:           "gemini-3-pro",
		Status:          protocol.SessionIdle,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	mock.appendEvent("sess-late", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-late",
		ProjectID: "proj-1",
		HostID:    "host-spawn",
		Title:     "Late Parented",
		Harness:   protocol.HarnessOpenCode,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	})

	// 2. Partial EventSessionUpdated (empty ParentSessionID, no ProjectID) must NOT wipe ParentSessionID.
	mock.appendEvent("sess-child", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-child",
		Title:     "Spawned Worker (Renamed)",
		Status:    protocol.SessionRunning,
		UpdatedAt: now.Add(1 * time.Second),
	})

	// 3. Full-metadata EventSessionUpdated carrying ProjectID but omitted ParentSessionID must ALSO preserve ParentSessionID.
	mock.appendEvent("sess-child", "", protocol.EventSessionUpdated, protocol.Session{
		ID:         "sess-child",
		ProjectID:  "proj-1",
		WorktreeID: "wt-1",
		Title:      "Spawned Worker (Active)",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionRunning,
		Additions:  12,
		Deletions:  3,
		UpdatedAt:  now.Add(2 * time.Second),
	})

	// 4. EventSessionUpdated with a non-empty ParentSessionID populates ParentSessionID when previously empty.
	mock.appendEvent("sess-late", "", protocol.EventSessionUpdated, protocol.Session{
		ID:              "sess-late",
		ParentSessionID: "sess-parent",
		UpdatedAt:       now.Add(2 * time.Second),
	})

	// 5. EventPeerMessage with Kind: PeerMsgSpawn projects cleanly onto both parent and child timelines.
	spawnMsg := protocol.PeerMessage{
		ID:            "pmsg-spawn-1",
		ProjectID:     "proj-1",
		FromSessionID: "sess-parent",
		FromTitle:     "Parent Coordinator",
		FromHarness:   protocol.HarnessCodex,
		ToSessionID:   "sess-child",
		ToTitle:       "Spawned Worker (Active)",
		Kind:          protocol.PeerMsgSpawn,
		Body:          "Implement protocol and store contracts",
		Artifacts:     []string{"pkg/protocol/methods.go", "internal/store/store.go"},
		HopDepth:      1,
		CreatedAt:     now.Add(3 * time.Second),
	}
	mock.appendEvent("sess-child", "", protocol.EventPeerMessage, protocol.PeerMessagePayload{Message: spawnMsg})

	waitForCondition(t, 2*time.Second, func() bool {
		return received.Load() == 7
	})

	snap := pool.Snapshot()

	child, ok := snap.Sessions["sess-child"]
	if !ok {
		t.Fatal("expected sess-child in snapshot")
	}
	if child.ParentSessionID != "sess-parent" {
		t.Fatalf("sess-child.ParentSessionID = %q, want %q", child.ParentSessionID, "sess-parent")
	}
	if child.Title != "Spawned Worker (Active)" || child.Status != protocol.SessionRunning || child.Additions != 12 || child.Deletions != 3 {
		t.Fatalf("unexpected sess-child state after updates: %+v", child)
	}

	late, ok := snap.Sessions["sess-late"]
	if !ok || late.ParentSessionID != "sess-parent" {
		t.Fatalf("expected sess-late ParentSessionID updated to sess-parent, got %+v ok=%v", late, ok)
	}

	parentTL := snap.Timelines["sess-parent"]
	childTL := snap.Timelines["sess-child"]
	if parentTL == nil || len(parentTL.PeerMessages) != 1 {
		t.Fatalf("expected 1 PeerMsgSpawn on parent timeline, got %+v", parentTL)
	}
	if childTL == nil || len(childTL.PeerMessages) != 1 {
		t.Fatalf("expected 1 PeerMsgSpawn on child timeline, got %+v", childTL)
	}
	for label, pm := range map[string]protocol.PeerMessage{
		"parent": parentTL.PeerMessages[0],
		"child":  childTL.PeerMessages[0],
	} {
		if pm.ID != "pmsg-spawn-1" || pm.Kind != protocol.PeerMsgSpawn ||
			pm.FromSessionID != "sess-parent" || pm.ToSessionID != "sess-child" ||
			pm.Body != "Implement protocol and store contracts" || len(pm.Artifacts) != 2 {
			t.Fatalf("%s timeline PeerMsgSpawn mismatch: %+v", label, pm)
		}
	}
}

func TestDiffWorktreeAndHydrateClearStaleSessionCounts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, _ := transport.GenerateBearerToken()
	mock := newMockDaemonServer("host-clean", "clean-box", token, nil)

	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.projects["proj-clean"] = protocol.Project{
		ID:            "proj-clean",
		HostID:        "host-clean",
		Name:          "skein",
		RootPath:      "/srv/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-clean"] = []protocol.WorktreeInfo{
		{
			ID:           "wt-clean",
			ProjectID:    "proj-clean",
			Name:         "main",
			Path:         "/srv/skein",
			Branch:       "main",
			Additions:    15726,
			Deletions:    3344,
			ChangedFiles: 12,
			IsMain:       true,
			Dirty:        true,
			UpdatedAt:    now,
		},
	}
	mock.sessions["sess-clean"] = protocol.Session{
		ID:         "sess-clean",
		ProjectID:  "proj-clean",
		WorktreeID: "wt-clean",
		HostID:     "host-clean",
		Title:      "Committed Session",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		Additions:  15726,
		Deletions:  3344,
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	var (
		diffMu   sync.Mutex
		nextDiff = protocol.DiffUpdatedPayload{
			WorktreeID:     "wt-clean",
			Patch:          "",
			Files:          nil,
			TotalAdditions: 0,
			TotalDeletions: 0,
		}
		failDiff bool
	)
	mock.onWorktreeDiff = func(worktreeID string) (protocol.DiffUpdatedPayload, *protocol.RPCError) {
		diffMu.Lock()
		defer diffMu.Unlock()
		if failDiff {
			return protocol.DiffUpdatedPayload{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "transient diff error", nil)
		}
		d := nextDiff
		d.WorktreeID = worktreeID
		return d, nil
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-clean",
		Name:    "clean-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-clean"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. HydrateHostWorkspace with stale daemon session/worktree counts and clean live worktree.diff
	// must clear stale counts to 0/0 on both session and worktree.
	if err := pool.HydrateHostWorkspace(ctx, "host-clean"); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}
	snap := pool.Snapshot()
	sess, ok := snap.Sessions["sess-clean"]
	if !ok {
		t.Fatal("expected sess-clean in snapshot")
	}
	if sess.Additions != 0 || sess.Deletions != 0 {
		t.Fatalf("HydrateHostWorkspace left stale session diff counts: got +%d -%d, want +0 -0", sess.Additions, sess.Deletions)
	}
	wts := snap.Worktrees["proj-clean"]
	if len(wts) != 1 || wts[0].Additions != 0 || wts[0].Deletions != 0 || wts[0].ChangedFiles != 0 || wts[0].Dirty {
		t.Fatalf("HydrateHostWorkspace left stale worktree diff metadata: %+v", wts)
	}

	// 2. Direct DiffWorktree returning non-empty changes updates session and worktree counts.
	diffMu.Lock()
	nextDiff = protocol.DiffUpdatedPayload{
		WorktreeID: "wt-clean",
		Patch:      "--- a/main.go\n+++ b/main.go\n@@ -1 +1,2 @@\n+hello\n",
		Files: []protocol.DiffFileStat{
			{Path: "main.go", Status: "M", Additions: 14, Deletions: 5},
		},
		TotalAdditions: 14,
		TotalDeletions: 5,
	}
	diffMu.Unlock()

	if _, err := pool.DiffWorktree(ctx, "host-clean", "wt-clean"); err != nil {
		t.Fatalf("DiffWorktree (dirty): %v", err)
	}
	snap = pool.Snapshot()
	sess = snap.Sessions["sess-clean"]
	if sess.Additions != 14 || sess.Deletions != 5 {
		t.Fatalf("DiffWorktree (dirty) session counts = +%d -%d, want +14 -5", sess.Additions, sess.Deletions)
	}
	wts = snap.Worktrees["proj-clean"]
	if len(wts) != 1 || wts[0].Additions != 14 || wts[0].Deletions != 5 || wts[0].ChangedFiles != 1 || !wts[0].Dirty {
		t.Fatalf("DiffWorktree (dirty) worktree metadata = %+v", wts)
	}

	// 3. Direct DiffWorktree returning clean 0/0 diff clears previously non-zero session and worktree counts.
	diffMu.Lock()
	nextDiff = protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-clean",
		Patch:          "",
		Files:          nil,
		TotalAdditions: 0,
		TotalDeletions: 0,
	}
	diffMu.Unlock()

	if _, err := pool.DiffWorktree(ctx, "host-clean", "wt-clean"); err != nil {
		t.Fatalf("DiffWorktree (clean): %v", err)
	}
	snap = pool.Snapshot()
	sess = snap.Sessions["sess-clean"]
	if sess.Additions != 0 || sess.Deletions != 0 {
		t.Fatalf("DiffWorktree (clean) left stale session counts: +%d -%d, want +0 -0", sess.Additions, sess.Deletions)
	}
	wts = snap.Worktrees["proj-clean"]
	if len(wts) != 1 || wts[0].Additions != 0 || wts[0].Deletions != 0 || wts[0].ChangedFiles != 0 || wts[0].Dirty {
		t.Fatalf("DiffWorktree (clean) left stale worktree metadata: %+v", wts)
	}

	// 4. HydrateHostWorkspace Phase 4 reconciliation clears stale session counts from ListSessions
	// using the projected clean worktree diff even if Phase 3 DiffWorktree fails transiently.
	diffMu.Lock()
	failDiff = true
	diffMu.Unlock()

	if err := pool.HydrateHostWorkspace(ctx, "host-clean"); err != nil {
		t.Fatalf("HydrateHostWorkspace (phase 4 reconcile): %v", err)
	}
	snap = pool.Snapshot()
	sess = snap.Sessions["sess-clean"]
	if sess.Additions != 0 || sess.Deletions != 0 {
		t.Fatalf("HydrateHostWorkspace Phase 4 failed to clear stale session counts: +%d -%d, want +0 -0", sess.Additions, sess.Deletions)
	}
}

func TestSessionUpdatedStoppedClearsStaleTimelineError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-recover", "recover-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var received atomic.Int32
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnEvent: func(_ string, _ protocol.EventEnvelope) {
			received.Add(1)
		},
	})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-recover",
		Name:    "recover-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-recover"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	const sid = "sess-recover"

	// 1. Create session, add a pending approval, and emit a non-recoverable EventSessionError.
	mock.appendEvent(sid, "", protocol.EventSessionCreated, protocol.Session{
		ID:        sid,
		ProjectID: "proj-recover",
		HostID:    "host-recover",
		Title:     "Initial Title",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: now,
		UpdatedAt: now,
	})
	mock.appendEvent(sid, "turn-1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-1",
		SessionID:  sid,
		TurnID:     "turn-1",
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryCommand,
		Title:      "Run command",
		Command:    "echo hi",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  now.Add(1 * time.Second),
	})
	mock.appendEvent(sid, "turn-1", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: protocol.RPCError{
			Code:      protocol.CodeHarnessUnavailable,
			ErrorCode: protocol.ErrHarnessUnavailable,
			Message:   "unexpected subprocess disconnect",
		},
		Recoverable: false,
	})
	waitForCondition(t, 2*time.Second, func() bool {
		return received.Load() == 3
	})

	snap := pool.Snapshot()
	sess := snap.Sessions[sid]
	tl := snap.Timelines[sid]
	if sess.Status != protocol.SessionError {
		t.Fatalf("status after EventSessionError = %q, want %q", sess.Status, protocol.SessionError)
	}
	if tl == nil || tl.LastError == nil {
		t.Fatalf("expected non-nil tl.LastError after EventSessionError, got %+v", tl)
	}
	if len(snap.Approvals[sid]) != 1 || sess.UnreadApprovals != 1 {
		t.Fatalf("expected 1 pending approval before recovery, got approvals=%d unread=%d", len(snap.Approvals[sid]), sess.UnreadApprovals)
	}

	// 2. Metadata-only EventSessionUpdated (empty Status, new Title) must NOT clear tl.LastError or approvals.
	mock.appendEvent(sid, "", protocol.EventSessionUpdated, protocol.Session{
		ID:        sid,
		Title:     "Renamed While Errored",
		UpdatedAt: now.Add(2 * time.Second),
	})
	waitForCondition(t, 2*time.Second, func() bool {
		return received.Load() == 4
	})

	snap = pool.Snapshot()
	sess = snap.Sessions[sid]
	tl = snap.Timelines[sid]
	if sess.Title != "Renamed While Errored" {
		t.Fatalf("title after metadata-only update = %q, want %q", sess.Title, "Renamed While Errored")
	}
	if sess.Status != protocol.SessionError {
		t.Fatalf("status after metadata-only update = %q, want %q", sess.Status, protocol.SessionError)
	}
	if tl == nil || tl.LastError == nil {
		t.Fatalf("metadata-only EventSessionUpdated accidentally cleared tl.LastError")
	}
	if len(snap.Approvals[sid]) != 1 || sess.UnreadApprovals != 1 {
		t.Fatalf("metadata-only EventSessionUpdated accidentally modified approvals: approvals=%d unread=%d", len(snap.Approvals[sid]), sess.UnreadApprovals)
	}

	// 3. EventSessionUpdated with Status: SessionStopped clears stale tl.LastError and pending approvals.
	mock.appendEvent(sid, "", protocol.EventSessionUpdated, protocol.Session{
		ID:        sid,
		Status:    protocol.SessionStopped,
		UpdatedAt: now.Add(3 * time.Second),
	})
	waitForCondition(t, 2*time.Second, func() bool {
		return received.Load() == 5
	})

	snap = pool.Snapshot()
	sess = snap.Sessions[sid]
	tl = snap.Timelines[sid]
	if sess.Status != protocol.SessionStopped {
		t.Fatalf("status after SessionStopped update = %q, want %q", sess.Status, protocol.SessionStopped)
	}
	if tl == nil || tl.LastError != nil {
		t.Fatalf("expected tl.LastError cleared on SessionStopped, got %+v", tl)
	}
	if len(snap.Approvals[sid]) != 0 || sess.UnreadApprovals != 0 {
		t.Fatalf("expected pending approvals cleared on SessionStopped, got approvals=%d unread=%d", len(snap.Approvals[sid]), sess.UnreadApprovals)
	}

	// 4. EventSessionUpdated with Status: SessionIdle also clears stale tl.LastError,
	// while a subsequent metadata-only update on an already-idle session with a recoverable error does NOT.
	mock.appendEvent(sid, "turn-2", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: protocol.RPCError{
			Code:      protocol.CodeHarnessUnavailable,
			ErrorCode: protocol.ErrHarnessUnavailable,
			Message:   "transient failure",
		},
		Recoverable: false,
	})
	mock.appendEvent(sid, "", protocol.EventSessionUpdated, protocol.Session{
		ID:        sid,
		Status:    protocol.SessionIdle,
		UpdatedAt: now.Add(4 * time.Second),
	})
	waitForCondition(t, 2*time.Second, func() bool {
		return received.Load() == 7
	})

	snap = pool.Snapshot()
	sess = snap.Sessions[sid]
	tl = snap.Timelines[sid]
	if sess.Status != protocol.SessionIdle {
		t.Fatalf("status after SessionIdle update = %q, want %q", sess.Status, protocol.SessionIdle)
	}
	if tl == nil || tl.LastError != nil {
		t.Fatalf("expected tl.LastError cleared on SessionIdle, got %+v", tl)
	}

	// Recoverable error keeps Status == SessionIdle while setting tl.LastError.
	mock.appendEvent(sid, "turn-3", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: protocol.RPCError{
			Code:      protocol.CodeHarnessUnavailable,
			ErrorCode: protocol.ErrHarnessUnavailable,
			Message:   "recoverable warning",
		},
		Recoverable: true,
	})
	mock.appendEvent(sid, "", protocol.EventSessionUpdated, protocol.Session{
		ID:        sid,
		Title:     "Renamed While Idle With Recoverable Error",
		UpdatedAt: now.Add(5 * time.Second),
	})
	waitForCondition(t, 2*time.Second, func() bool {
		return received.Load() == 9
	})

	snap = pool.Snapshot()
	sess = snap.Sessions[sid]
	tl = snap.Timelines[sid]
	if sess.Status != protocol.SessionIdle || sess.Title != "Renamed While Idle With Recoverable Error" {
		t.Fatalf("unexpected session after metadata-only update on idle session: %+v", sess)
	}
	if tl == nil || tl.LastError == nil {
		t.Fatalf("metadata-only EventSessionUpdated on already-idle session accidentally cleared tl.LastError")
	}
}
