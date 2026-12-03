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
	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/internal/transport"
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
	sessions  map[string]protocol.Session
	approvals map[string]protocol.ApprovalRequest

	replayPageMax  int
	onReplayPage   func(afterSeq uint64)
	dropTurnStarts atomic.Bool

	subsMu      sync.Mutex
	subscribers []transport.Stream

	ptyResizeCols atomic.Uint32
	ptyResizeRows atomic.Uint32
	ptyClosed     atomic.Bool

	lastWorktreeCreate client.CreateWorktreeParams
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
		m.mu.Lock()
		curSeq := m.nextSeq
		m.mu.Unlock()
		return protocol.AuthHandshakeResponse{
			HostID:        m.hostID,
			HostName:      m.hostName,
			DaemonVersion: "0.1.0-mock",
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    curSeq,
			ZeroTelemetry: true,
			Harnesses: []protocol.HarnessInfo{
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
			},
		}, nil, false
	}

	if !*authenticated {
		return nil, protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrUnauthorized, "unauthenticated", nil), false
	}

	switch method {
	case protocol.MethodEventsReplay:
		var p protocol.ReplayEventsParams
		_ = json.Unmarshal(params, &p)
		if m.onReplayPage != nil {
			m.onReplayPage(p.AfterSeq)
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

	case protocol.MethodWorktreeList:
		var p struct {
			ProjectID string `json:"project_id"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		list := append([]protocol.WorktreeInfo(nil), m.worktrees[p.ProjectID]...)
		m.mu.Unlock()
		return list, nil, false

	case protocol.MethodWorktreeCreate:
		var p client.CreateWorktreeParams
		_ = json.Unmarshal(params, &p)
		wtPath := p.WorktreeDir
		if wtPath == "" {
			wtPath = "/tmp/wt-1"
		}
		wt := protocol.WorktreeInfo{
			ID:         "wt-1",
			ProjectID:  p.ProjectID,
			Name:       p.Name,
			Path:       wtPath,
			Branch:     p.Branch,
			BaseBranch: p.BaseRef,
			UpdatedAt:  time.Now().UTC(),
		}
		m.mu.Lock()
		m.lastWorktreeCreate = p
		m.worktrees[p.ProjectID] = append(m.worktrees[p.ProjectID], wt)
		m.mu.Unlock()
		return wt, nil, false

	case protocol.MethodWorktreeDiff:
		var p struct {
			WorktreeID string `json:"worktree_id"`
		}
		_ = json.Unmarshal(params, &p)
		return protocol.DiffUpdatedPayload{
			WorktreeID:     p.WorktreeID,
			Patch:          "--- a/main.go\n+++ b/main.go\n@@ -1 +1,2 @@\n package main\n+// ok\n",
			TotalAdditions: 1,
		}, nil, false

	case protocol.MethodWorktreeApplyHunk, protocol.MethodWorktreeRevertHunk, protocol.MethodWorktreeMerge, protocol.MethodWorktreeRemove:
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodSessionList:
		m.mu.Lock()
		list := make([]protocol.Session, 0, len(m.sessions))
		for _, s := range m.sessions {
			list = append(list, s)
		}
		m.mu.Unlock()
		return list, nil, false

	case protocol.MethodSessionCreate:
		var p protocol.CreateSessionParams
		_ = json.Unmarshal(params, &p)
		sess := protocol.Session{
			ID:         "sess-created",
			ProjectID:  p.ProjectID,
			WorktreeID: p.WorktreeID,
			HostID:     m.hostID,
			Title:      p.Title,
			Harness:    p.Harness,
			Model:      p.Model,
			AccessMode: p.AccessMode,
			Status:     protocol.SessionIdle,
			CreatedAt:  time.Now().UTC(),
			UpdatedAt:  time.Now().UTC(),
		}
		m.mu.Lock()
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

	case protocol.MethodSessionFork:
		var p struct {
			SessionID string `json:"session_id"`
			Title     string `json:"title"`
		}
		_ = json.Unmarshal(params, &p)
		forked := protocol.Session{
			ID:              "sess-forked",
			ParentSessionID: p.SessionID,
			HostID:          m.hostID,
			Title:           p.Title,
			Status:          protocol.SessionIdle,
		}
		m.mu.Lock()
		m.sessions[forked.ID] = forked
		m.mu.Unlock()
		return forked, nil, false

	case protocol.MethodSessionArchive, protocol.MethodSessionSetModel, protocol.MethodSessionSetAccessMode:
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodTurnStart:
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
		m.mu.Lock()
		list := make([]protocol.ApprovalRequest, 0, len(m.approvals))
		for _, a := range m.approvals {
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
		return protocol.PTYOpenResult{
			PTYID:  "pty-01",
			WSPath: "/ws/pty/pty-01",
		}, nil, false

	case protocol.MethodPTYResize:
		var p protocol.PTYResizeParams
		_ = json.Unmarshal(params, &p)
		m.ptyResizeCols.Store(uint32(p.Cols))
		m.ptyResizeRows.Store(uint32(p.Rows))
		return map[string]any{"ok": true}, nil, false

	case protocol.MethodPTYClose:
		m.ptyClosed.Store(true)
		return map[string]any{"ok": true}, nil, false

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
	// 1. Spin up real zero-telemetry skein-relay blind-forwarding server.
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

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
			RelayURL:            relayWSURL,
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

	// Start outbound host listener bound to skein-relay (serving one active stream
	// before re-binding, matching skeind's serveOutboundRelayLoop).
	hostCtx, cancelHost := context.WithCancel(context.Background())
	t.Cleanup(cancelHost)
	go serveRelayHostLoop(hostCtx, relayWSURL, relayID, mock.serveStream)

	// Wait until host route is registered in relayHub.
	waitForCondition(t, 2*time.Second, func() bool {
		return relayHub.ActiveRoutes() == 1
	})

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
	// 1. Start a live relay + host listener to prove fallback WOULD succeed if attempted.
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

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
	t.Cleanup(cancelHost)
	var relayContacted atomic.Bool
	go serveRelayHostLoop(hostCtx, relayWSURL, relayID, func(ctx context.Context, s transport.Stream) {
		relayContacted.Store(true)
		mock.serveStream(ctx, s)
	})
	waitForCondition(t, 2*time.Second, func() bool { return relayHub.ActiveRoutes() == 1 })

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
		RelayURL:              relayWSURL,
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
	relayHub := relay.NewHub(16)
	relaySrv := httptest.NewServer(relay.NewWSHandler(relayHub))
	t.Cleanup(relaySrv.Close)
	relayWSURL := "ws://" + strings.TrimPrefix(relaySrv.URL, "http://") + "/v1/route"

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
	t.Cleanup(cancelHost)
	go serveRelayHostLoop(hostCtx, relayWSURL, actualRelayID, mock.serveStream)
	waitForCondition(t, 2*time.Second, func() bool { return relayHub.ActiveRoutes() == 1 })

	pool := client.NewPool(client.PoolOptions{})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:                  "host-relay-spoof",
		Name:                "relay-spoof",
		Mode:                protocol.TransportRelay,
		Address:             relayWSURL,
		RelayURL:            relayWSURL,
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
	forked, err := pool.ForkSession(ctx, "host-local", sess.ID, "Forked", wt.ID)
	if err != nil || forked.ParentSessionID != sess.ID {
		t.Fatalf("ForkSession: %v, %+v", err, forked)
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
	if err := pool.ArchiveSession(ctx, "host-local", forked.ID, true); err != nil {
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

	// 1. P0-6: StartTurn and SteerTurn while disconnected MUST mark DeliveryFailed=true immediately.
	lostStartID, startErr := pool.StartTurn(context.Background(), "host-auto", protocol.StartTurnParams{
		SessionID: "sess-auto",
		Prompt:    "Offline prompt",
	}, "cmsg-offline-1")
	if startErr == nil || lostStartID != "cmsg-offline-1" {
		t.Fatalf("expected error + cmsg-offline-1, got id=%q err=%v", lostStartID, startErr)
	}
	lostSteerID, steerErr := pool.SteerTurn(context.Background(), "host-auto", protocol.SteerTurnParams{
		SessionID:   "sess-auto",
		TurnID:      "t1",
		Instruction: "Offline steer",
	}, "cmsg-offline-2")
	if steerErr == nil || lostSteerID != "cmsg-offline-2" {
		t.Fatalf("expected error + cmsg-offline-2, got id=%q err=%v", lostSteerID, steerErr)
	}
	tlOff := pool.Snapshot().Timelines["sess-auto"]
	if tlOff == nil || len(tlOff.Optimistic) != 2 || !tlOff.Optimistic[0].DeliveryFailed || !tlOff.Optimistic[1].DeliveryFailed {
		t.Fatalf("expected both offline optimistic messages immediately marked DeliveryFailed=true, got %+v", tlOff)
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
	for ctx.Err() == nil {
		stream, err := transport.AcceptRelayStream(ctx, relayURL, id.RouteID, id, nil)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(15 * time.Millisecond)
			continue
		}
		handler(ctx, stream)
		_ = stream.Close()
	}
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
