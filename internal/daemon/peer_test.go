package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

// -----------------------------------------------------------------------------
// Peer Recording Test Driver (captures ExtraEnv, TurnRequests, SteerRequests,
// supports hold/release turns and echoing raw TurnStartedPayload to test sanitization)
// -----------------------------------------------------------------------------

type peerTestDriver struct {
	kind     protocol.HarnessKind
	canSteer bool

	mu                   sync.Mutex
	unavailable          bool
	supportsMCP          bool
	binaryPath           string
	models               []protocol.ModelInfo
	holdNewTurns         bool
	failNextStartSession error
	failNextStartTurn    error
	handles              []*peerTestHandle
}

func newPeerTestDriver(kind protocol.HarnessKind, canSteer bool) *peerTestDriver {
	return &peerTestDriver{
		kind:     kind,
		canSteer: canSteer,
	}
}

func (d *peerTestDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *peerTestDriver) SetAvailable(avail bool) {
	d.mu.Lock()
	d.unavailable = !avail
	d.mu.Unlock()
}

func (d *peerTestDriver) SetSupportsMCP(enabled bool) {
	d.mu.Lock()
	d.supportsMCP = enabled
	d.mu.Unlock()
}

func (d *peerTestDriver) SetBinaryPath(p string) {
	d.mu.Lock()
	d.binaryPath = p
	d.mu.Unlock()
}

func (d *peerTestDriver) SetModels(models []protocol.ModelInfo) {
	d.mu.Lock()
	d.models = adapter.CloneModelInfos(models)
	d.mu.Unlock()
}

func (d *peerTestDriver) SetHoldNewTurns(hold bool) {
	d.mu.Lock()
	d.holdNewTurns = hold
	d.mu.Unlock()
}

func (d *peerTestDriver) SetFailNextStartSession(err error) {
	d.mu.Lock()
	d.failNextStartSession = err
	d.mu.Unlock()
}

func (d *peerTestDriver) SetFailNextStartTurn(err error) {
	d.mu.Lock()
	d.failNextStartTurn = err
	d.mu.Unlock()
}

func (d *peerTestDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	d.mu.Lock()
	avail := !d.unavailable
	binPath := d.binaryPath
	models := adapter.CloneModelInfos(d.models)
	d.mu.Unlock()

	info := protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "PeerMock " + string(d.kind),
		Available:   avail,
		Version:     "peer-mock-1.0",
		BinaryPath:  binPath,
		Models:      models,
		Capabilities: protocol.Capabilities{
			CanSteer:            d.canSteer,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}
	if len(models) > 0 && avail {
		info.CatalogStatus = daemon.CatalogStatusReady
	}
	return info, nil
}

func (d *peerTestDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	failSess := d.failNextStartSession
	d.failNextStartSession = nil
	failTurn := d.failNextStartTurn
	d.failNextStartTurn = nil
	holdNew := d.holdNewTurns
	supportsMCP := d.supportsMCP
	d.mu.Unlock()
	if failSess != nil {
		return nil, failSess
	}

	sessCtx, cancel := context.WithCancel(context.Background())
	envCopy := make(map[string]string, len(cfg.ExtraEnv))
	for k, v := range cfg.ExtraEnv {
		envCopy[k] = v
	}
	h := &peerTestHandle{
		kind:            d.kind,
		cfg:             cfg,
		extraEnv:        envCopy,
		canSteer:        d.canSteer,
		holdTurns:       holdNew,
		failNextTurnErr: failTurn,
		echoTurnStarted: true,
		turnGates:       make(map[string]chan struct{}),
		sessCtx:         sessCtx,
		cancel:          cancel,
	}
	d.mu.Lock()
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	if supportsMCP {
		return &mcpCapablePeerHandle{peerTestHandle: h}, nil
	}
	return h, nil
}

func (d *peerTestDriver) HandleForSession(sessionID string) *peerTestHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.handles) - 1; i >= 0; i-- {
		if d.handles[i].cfg.SessionID == sessionID {
			return d.handles[i]
		}
	}
	return nil
}

type peerTestHandle struct {
	kind     protocol.HarnessKind
	cfg      adapter.SessionConfig
	extraEnv map[string]string
	canSteer bool

	mu              sync.Mutex
	holdTurns       bool
	failNextTurnErr error
	echoTurnStarted bool
	echoTurnSteered bool
	turnReqs        []adapter.TurnRequest
	steerReqs       []adapter.SteerRequest
	turnGates       map[string]chan struct{}
	onTurnStart     func(h *peerTestHandle, req adapter.TurnRequest)

	sessCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  atomic.Bool
}

var (
	_ adapter.SessionHandle       = (*peerTestHandle)(nil)
	_ adapter.ResumeTokenProvider = (*peerTestHandle)(nil)
)

type mcpCapablePeerHandle struct {
	*peerTestHandle
}

var _ adapter.MCPMountStatusProvider = (*mcpCapablePeerHandle)(nil)

func (h *mcpCapablePeerHandle) MountedMCPServers() []string {
	if len(h.cfg.MCPServers) == 0 {
		return nil
	}
	out := make([]string, 0, len(h.cfg.MCPServers))
	for _, srv := range h.cfg.MCPServers {
		if srv.Name != "" && srv.Command != "" {
			out = append(out, srv.Name)
		}
	}
	return out
}

func (h *peerTestHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *peerTestHandle) ResumeToken() string        { return "rtok_" + h.cfg.SessionID }

func (h *peerTestHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            h.canSteer,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *peerTestHandle) SetHoldTurns(hold bool) {
	h.mu.Lock()
	h.holdTurns = hold
	h.mu.Unlock()
}

func (h *peerTestHandle) SetEchoTurnSteered(echo bool) {
	h.mu.Lock()
	h.echoTurnSteered = echo
	h.mu.Unlock()
}

func (h *peerTestHandle) ReleaseAllTurns() {
	h.mu.Lock()
	for id, ch := range h.turnGates {
		select {
		case <-ch:
		default:
			close(ch)
		}
		delete(h.turnGates, id)
	}
	h.mu.Unlock()
}

func (h *peerTestHandle) TurnRequests() []adapter.TurnRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]adapter.TurnRequest, len(h.turnReqs))
	copy(out, h.turnReqs)
	return out
}

func (h *peerTestHandle) SteerRequests() []adapter.SteerRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]adapter.SteerRequest, len(h.steerReqs))
	copy(out, h.steerReqs)
	return out
}

func (h *peerTestHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	if h.failNextTurnErr != nil {
		err := h.failNextTurnErr
		h.failNextTurnErr = nil
		h.mu.Unlock()
		return err
	}
	reqCopy := adapter.TurnRequest{
		TurnID:      req.TurnID,
		Prompt:      req.Prompt,
		Attachments: slices.Clone(req.Attachments),
	}
	h.turnReqs = append(h.turnReqs, reqCopy)
	hold := h.holdTurns
	echo := h.echoTurnStarted
	cb := h.onTurnStart
	var gate chan struct{}
	if hold {
		gate = make(chan struct{})
		h.turnGates[req.TurnID] = gate
	}
	h.mu.Unlock()

	if echo {
		// Deliberately echo req.Prompt and req.Attachments (like Codex/OMP adapters do)
		// to prove Orchestrator strips injected peer_awareness/handoff preambles.
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnStarted, req.TurnID, protocol.TurnStartedPayload{
			TurnID:      req.TurnID,
			Prompt:      req.Prompt,
			Attachments: slices.Clone(req.Attachments),
		})
	}

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		if cb != nil {
			cb(h, reqCopy)
		}
		if gate != nil {
			select {
			case <-gate:
			case <-h.sessCtx.Done():
				return
			}
		}
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "ack: " + req.Prompt,
		})
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}()
	return nil
}

func (h *peerTestHandle) SteerTurn(_ context.Context, req adapter.SteerRequest) error {
	h.mu.Lock()
	reqCopy := adapter.SteerRequest{
		TurnID:      req.TurnID,
		Instruction: req.Instruction,
		Attachments: slices.Clone(req.Attachments),
		Annotations: slices.Clone(req.Annotations),
	}
	h.steerReqs = append(h.steerReqs, reqCopy)
	echo := h.echoTurnSteered
	h.mu.Unlock()

	if echo {
		// Deliberately echo req.Attachments to prove Orchestrator strips hydrated
		// @session XML before persisting EventTurnSteered.
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnSteered, req.TurnID, protocol.TurnSteeredPayload{
			TurnID:      req.TurnID,
			Instruction: req.Instruction,
			Attachments: slices.Clone(req.Attachments),
			Annotations: slices.Clone(req.Annotations),
		})
	}
	return nil
}

func (h *peerTestHandle) CancelTurn(_ context.Context, turnID string) error {
	h.mu.Lock()
	if ch, ok := h.turnGates[turnID]; ok {
		select {
		case <-ch:
		default:
			close(ch)
		}
		delete(h.turnGates, turnID)
	}
	h.mu.Unlock()
	return nil
}

func (h *peerTestHandle) SetModel(context.Context, string) error              { return nil }
func (h *peerTestHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }

func (h *peerTestHandle) Close() error {
	h.closed.Store(true)
	h.cancel()
	h.ReleaseAllTurns()
	h.wg.Wait()
	return nil
}

func ptrMode(m protocol.PeerPolicyMode) *protocol.PeerPolicyMode       { return &m }
func ptrAmbient(a protocol.PeerAmbientMode) *protocol.PeerAmbientMode  { return &a }
func ptrBool(v bool) *bool                                             { return &v }
func ptrInt(v int) *int                                                { return &v }

func dialLocalNoHeader(t *testing.T, ctx context.Context, srv *daemon.Server) *testRPCClient {
	t.Helper()
	stream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		Address: srv.LoopbackWSURL(),
	})
	if err != nil {
		t.Fatalf("local dial (no header): %v", err)
	}
	cli := newTestRPCClient(stream)
	t.Cleanup(func() { _ = cli.Close() })
	return cli
}

// -----------------------------------------------------------------------------
// 1. Scoped SKEIN_PEER_TOKEN Auth, Loopback-Only Enforcement, RBAC & Revocation
// -----------------------------------------------------------------------------

func TestPeerScopedAuthTransportAndRBAC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// Start in-process mock yetone/alma-relay blind relay so we can verify TransportRelay rejects SKEIN_PEER_TOKEN.
	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayURL := relaySrv.URL()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	homeDir := filepath.Join(t.TempDir(), "skein-home")
	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:       homeDir,
		WSSListen:     "127.0.0.1:0",
		RelayURL:      relayURL,
		RelayAutoBind: true,
		Drivers:       []adapter.Driver{drv},
	})

	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo1 := initGitRepo(t)
	repo2 := initGitRepo(t)

	var proj1, proj2 daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo1, Name: "proj-alpha"}, &proj1); err != nil {
		t.Fatalf("project.open 1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo2, Name: "proj-beta"}, &proj2); err != nil {
		t.Fatalf("project.open 2: %v", err)
	}

	var sessA, sessB, sessOther protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Alpha-A", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Alpha-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj2.ID, Title: "Beta-C", Harness: protocol.HarnessCodex,
	}, &sessOther); err != nil {
		t.Fatalf("create sessOther: %v", err)
	}

	// Verify StartSession received all 5 scoped SKEIN_* env vars and wrote 0600 cred JSON.
	hA := drv.HandleForSession(sessA.ID)
	if hA == nil {
		t.Fatal("expected live handle for sessA")
	}
	peerToken := hA.extraEnv["SKEIN_PEER_TOKEN"]
	credFile := hA.extraEnv["SKEIN_PEER_CRED_FILE"]
	if !strings.HasPrefix(peerToken, "skp_") || len(peerToken) != 68 {
		t.Fatalf("unexpected SKEIN_PEER_TOKEN format: %q (len=%d)", peerToken, len(peerToken))
	}
	if hA.extraEnv["SKEIN_SESSION_ID"] != sessA.ID || hA.extraEnv["SKEIN_PROJECT_ID"] != proj1.ID {
		t.Fatalf("unexpected session/project env: %+v", hA.extraEnv)
	}
	wantAddr := "http://" + srv.LoopbackAddr()
	if hA.extraEnv["SKEIN_PEER_ADDR"] != wantAddr {
		t.Fatalf("SKEIN_PEER_ADDR=%q, want %q", hA.extraEnv["SKEIN_PEER_ADDR"], wantAddr)
	}
	wantCredPath := filepath.Join(homeDir, "run", "peer_"+sessA.ID+".json")
	if credFile != wantCredPath {
		t.Fatalf("SKEIN_PEER_CRED_FILE=%q, want %q", credFile, wantCredPath)
	}
	info, err := os.Stat(credFile)
	if err != nil {
		t.Fatalf("stat peer cred file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("expected 0600 permissions on peer cred file, got %#o", info.Mode().Perm())
	}
	rawCred, err := os.ReadFile(credFile)
	if err != nil {
		t.Fatalf("read peer cred file: %v", err)
	}
	var parsedCred struct {
		Addr      string `json:"addr"`
		WSURL     string `json:"ws_url"`
		Token     string `json:"token"`
		SessionID string `json:"session_id"`
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(rawCred, &parsedCred); err != nil {
		t.Fatalf("unmarshal peer cred file: %v", err)
	}
	if parsedCred.Addr != wantAddr || parsedCred.WSURL != srv.LoopbackWSURL() ||
		parsedCred.Token != peerToken || parsedCred.SessionID != sessA.ID || parsedCred.ProjectID != proj1.ID {
		t.Fatalf("peer cred file mismatch: %+v", parsedCred)
	}

	// Verify SKEIN_PEER_TOKEN works on TransportLocal via header pre-auth.
	peerCli := dialLocalRPC(t, ctx, srv, peerToken)
	var pingRes map[string]any
	if err := peerCli.Call(ctx, protocol.MethodDaemonPing, nil, &pingRes); err != nil {
		t.Fatalf("peer daemon.ping failed: %v", err)
	}
	if pingRes["pong"] != true {
		t.Fatalf("unexpected ping response: %+v", pingRes)
	}

	// Verify SKEIN_PEER_TOKEN works on TransportLocal via auth.handshake (without header).
	peerHSCli := dialLocalNoHeader(t, ctx, srv)
	var hsResp protocol.AuthHandshakeResponse
	if err := peerHSCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{Token: peerToken}, &hsResp); err != nil {
		t.Fatalf("peer auth.handshake on loopback failed: %v", err)
	}

	// Verify peer.list returns only same-project siblings (excludes self by default and excludes proj2).
	var listRes protocol.PeerListResult
	if err := peerCli.Call(ctx, protocol.MethodPeerList, protocol.PeerListParams{}, &listRes); err != nil {
		t.Fatalf("peer.list failed: %v", err)
	}
	if listRes.ProjectID != proj1.ID || len(listRes.Peers) != 1 || listRes.Peers[0].SessionID != sessB.ID {
		t.Fatalf("expected only sibling sessB in proj1, got %+v", listRes)
	}

	// Verify peer cannot forge from_session_id in peer.send (target sessB must be actively working).
	hB := drv.HandleForSession(sessB.ID)
	hB.SetHoldTurns(true)
	var tbAuth daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "working on alpha-b"},
	}, &tbAuth); err != nil {
		t.Fatalf("turn.start sessB: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var sendRes protocol.PeerSendResult
	if err := peerCli.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		FromSessionID: sessB.ID, // spoofed!
		ToSessionID:   sessB.ID,
		Body:          "hello from A",
	}, &sendRes); err != nil {
		t.Fatalf("peer.send failed: %v", err)
	}
	if sendRes.Message.FromSessionID != sessA.ID {
		t.Fatalf("expected bound sender %q, got %q", sessA.ID, sendRes.Message.FromSessionID)
	}
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, tbAuth.TurnID)

	// Verify cross-project scope denial on peer.* methods.
	var dummy any
	if err := peerCli.Call(ctx, protocol.MethodPeerList, protocol.PeerListParams{ProjectID: proj2.ID}, &dummy); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project peer.list, got %v", err)
	}
	if err := peerCli.Call(ctx, protocol.MethodPeerDigest, protocol.PeerDigestParams{TargetSessionID: sessOther.ID}, &dummy); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project peer.digest, got %v", err)
	}
	if err := peerCli.Call(ctx, protocol.MethodPeerDiff, protocol.PeerDiffParams{TargetSessionID: sessOther.ID}, &dummy); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project peer.diff, got %v", err)
	}
	if err := peerCli.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{ToSessionID: sessOther.ID, Body: "cross"}, &dummy); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project peer.send, got %v", err)
	}

	// Verify strict RBAC: peer connection MUST be rejected with CodeUnauthorized on admin methods and peer.policy_set.
	forbiddenMethods := []struct {
		method string
		params any
	}{
		{protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{ProjectID: proj1.ID, Policy: ptrMode(protocol.PeerPolicyAutoCollaborate)}},
		{protocol.MethodSessionList, daemon.SessionListParams{}},
		{protocol.MethodSessionCreate, protocol.CreateSessionParams{ProjectID: proj1.ID, Harness: protocol.HarnessCodex}},
		{protocol.MethodProjectList, nil},
		{protocol.MethodTurnStart, daemon.StartTurnRPCParams{StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "hi"}}},
		{protocol.MethodApprovalList, daemon.ApprovalListParams{}},
		{protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}},
		{protocol.MethodPTYOpen, protocol.PTYOpenParams{ProjectID: proj1.ID}},
		{protocol.MethodDaemonInfo, nil},
	}
	for _, tc := range forbiddenMethods {
		err := peerCli.Call(ctx, tc.method, tc.params, &dummy)
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized {
			t.Fatalf("expected CodeUnauthorized for peer calling %q, got %v", tc.method, err)
		}
	}

	// Verify broadcastNotification (NotifyHarnessesUpdated) reaches admin but NOT peer connections.
	if err := adminCli.Call(ctx, protocol.MethodHarnessRefreshModels, protocol.RefreshHarnessModelsParams{}, &dummy); err != nil {
		t.Fatalf("harness.refresh_models: %v", err)
	}
	select {
	case <-adminCli.harnessesCh:
	case <-time.After(3 * time.Second):
		t.Fatal("expected admin connection to receive NotifyHarnessesUpdated")
	}
	select {
	case leaked := <-peerCli.harnessesCh:
		t.Fatalf("peer connection MUST NOT receive broadcast notifications, got %+v", leaked)
	case <-time.After(150 * time.Millisecond):
	}

	// SECURITY RED LINE #1: SKEIN_PEER_TOKEN MUST be rejected over TransportWSS (header & auth.handshake).
	wssDialer := transport.NewWSSDialer()
	_, wssHdrErr := wssDialer.Dial(ctx, transport.EndpointConfig{
		Address:               srv.WSSURL(),
		Token:                 peerToken,
		CertFingerprintSHA256: srv.CertFingerprintSHA256(),
	})
	if wssHdrErr == nil {
		t.Fatal("expected WSS header auth with SKEIN_PEER_TOKEN to be rejected")
	}
	wssStream, err := wssDialer.Dial(ctx, transport.EndpointConfig{
		Address:               srv.WSSURL(),
		CertFingerprintSHA256: srv.CertFingerprintSHA256(),
	})
	if err != nil {
		t.Fatalf("unauthenticated WSS dial: %v", err)
	}
	wssCli := newTestRPCClient(wssStream)
	defer wssCli.Close()
	if err := wssCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{Token: peerToken}, &hsResp); err == nil {
		t.Fatal("expected WSS auth.handshake with SKEIN_PEER_TOKEN to be rejected")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized {
			t.Fatalf("expected CodeUnauthorized on WSS peer handshake, got %v", err)
		}
	}

	// SECURITY RED LINE #2: SKEIN_PEER_TOKEN MUST be rejected over TransportRelay.
	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for outbound alma-relay agent registration")
	}
	ep := srv.RelayEndpoint()
	if ep == nil {
		t.Fatal("expected relay endpoint configured")
	}
	relayStream, err := transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
		RelayFallback: ep,
	})
	if err != nil {
		t.Fatalf("RelayDialer.Dial: %v", err)
	}
	relayCli := newTestRPCClient(relayStream)
	defer relayCli.Close()
	if err := relayCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{Token: peerToken}, &hsResp); err == nil {
		t.Fatal("expected Relay auth.handshake with SKEIN_PEER_TOKEN to be rejected")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized {
			t.Fatalf("expected CodeUnauthorized on Relay peer handshake, got %v", err)
		}
	}

	// Verify CloseSession revokes peer token and deletes <HomeDir>/run/peer_<sessionID>.json.
	if err := srv.Orchestrator().CloseSession(sessA.ID); err != nil {
		t.Fatalf("CloseSession(sessA): %v", err)
	}
	if _, statErr := os.Stat(credFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected peer cred file deleted on CloseSession, statErr=%v", statErr)
	}
	if _, ok := srv.PeerAuth().VerifyPeerToken(peerToken); ok {
		t.Fatal("expected peer token revoked after CloseSession")
	}
	if _, dialErr := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		Address: srv.LoopbackWSURL(),
		Token:   peerToken,
	}); dialErr == nil {
		t.Fatal("expected revoked peer token to be rejected on new loopback dial")
	}

	// Verify ArchiveSession revokes peer token & deletes cred file for sessB.
	credFileB := hB.extraEnv["SKEIN_PEER_CRED_FILE"]
	tokenB := hB.extraEnv["SKEIN_PEER_TOKEN"]
	if err := adminCli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{SessionID: sessB.ID}, &dummy); err != nil {
		t.Fatalf("session.archive(sessB): %v", err)
	}
	if _, statErr := os.Stat(credFileB); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected peer cred file deleted on ArchiveSession, statErr=%v", statErr)
	}
	if _, ok := srv.PeerAuth().VerifyPeerToken(tokenB); ok {
		t.Fatal("expected peer token revoked after ArchiveSession")
	}

	// Verify Server.Shutdown cleans up remaining peer cred files (sessOther).
	hOther := drv.HandleForSession(sessOther.ID)
	credFileOther := hOther.extraEnv["SKEIN_PEER_CRED_FILE"]
	if _, statErr := os.Stat(credFileOther); statErr != nil {
		t.Fatalf("expected cred file for sessOther before shutdown: %v", statErr)
	}
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, statErr := os.Stat(credFileOther); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected peer cred file deleted on Server.Shutdown, statErr=%v", statErr)
	}
}

// -----------------------------------------------------------------------------
// 2. Presence Tracker, Overlap Detection, Delta Ambient Injection, EventTurnStarted
//    Sanitization, SessionDigest Enrichment & SteerOnConflict Deduplication
// -----------------------------------------------------------------------------

func TestPeerPresenceOverlapAmbientInjectionAndSanitization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "overlap-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Backend API", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Router Refactor", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}

	// Subscribe to events to verify EventPeerOverlapUpdated & EventPeerPresenceUpdated fanout.
	var subRes daemon.SubscribeEventsResult
	if err := adminCli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	// Enable steer_on_conflict on project so we can also test deduplicated conflict steering.
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		SteerOnConflict: ptrBool(true),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)

	// Start an active turn on sessB so sessB is actively working (only working siblings
	// participate in live ambient awareness and overlap coordination).
	hB.SetHoldTurns(true)
	var tb0 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "Refactor router middleware"},
	}, &tb0); err != nil {
		t.Fatalf("turn.start sessB: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// Start Turn 1 on sessA with a normal user attachment.
	// Expect ambient <skein_workspace_peers> injected as ContextAttachment{Kind: "peer_awareness"},
	// while persisted EventTurnStarted strips peer_awareness and preserves only the original attachment!
	origAtt := protocol.ContextAttachment{Kind: "file", Path: "README.md"}
	var t1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID:   sessA.ID,
			Prompt:      "Implement auth handler",
			Attachments: []protocol.ContextAttachment{origAtt},
		},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t1.TurnID)

	reqs1 := hA.TurnRequests()
	if len(reqs1) != 1 {
		t.Fatalf("expected 1 turn request on hA, got %d", len(reqs1))
	}
	var foundPeerAtt string
	for _, att := range reqs1[0].Attachments {
		if att.Kind == "peer_awareness" {
			foundPeerAtt = att.Content
		}
	}
	if !strings.Contains(foundPeerAtt, "<skein_workspace_peers") || !strings.Contains(foundPeerAtt, sessB.ID) {
		t.Fatalf("expected peer_awareness XML mentioning sessB, got %q", foundPeerAtt)
	}

	// Verify EventTurnStarted in SQLite is completely clean (zero peer_awareness pollution!).
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sessA.ID, Limit: 200})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	checkedTurn1 := false
	for _, ev := range rep.Events {
		if ev.Type == protocol.EventTurnStarted && ev.TurnID == t1.TurnID {
			var p protocol.TurnStartedPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatalf("unmarshal EventTurnStarted: %v", err)
			}
			if p.Prompt != "Implement auth handler" {
				t.Fatalf("polluted EventTurnStarted prompt: %q", p.Prompt)
			}
			if len(p.Attachments) != 1 || p.Attachments[0].Kind != "file" || p.Attachments[0].Path != "README.md" {
				t.Fatalf("polluted EventTurnStarted attachments: %+v", p.Attachments)
			}
			checkedTurn1 = true
		}
	}
	if !checkedTurn1 {
		t.Fatal("did not find EventTurnStarted for turn #1")
	}

	// Start Turn 2 on sessA with NO sibling changes -> MUST inject ZERO peer_awareness (zero token overhead).
	var t2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Add unit tests",
		},
	}, &t2); err != nil {
		t.Fatalf("turn.start #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t2.TurnID)

	reqs2 := hA.TurnRequests()
	if len(reqs2) != 2 {
		t.Fatalf("expected 2 turn requests on hA, got %d", len(reqs2))
	}
	for _, att := range reqs2[1].Attachments {
		if att.Kind == "peer_awareness" {
			t.Fatalf("expected ZERO peer_awareness injection when unchanged, got %q", att.Content)
		}
	}

	// Now hold a turn on sessA, have sessA edit pkg/shared.go, and have sessB claim pkg/** -> triggers overlap + single-line steer!
	hA.SetHoldTurns(true)
	var t3 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Refactor pkg/shared.go",
		},
	}, &t3); err != nil {
		t.Fatalf("turn.start #3: %v", err)
	}

	// Emit a mutating tool call on sessA touching pkg/shared.go.
	if err := hA.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, t3.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_edit_1",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "pkg/shared.go"}},
		Status:     "running",
	}); err != nil {
		t.Fatalf("emit tool call: %v", err)
	}

	// sessB declares glob claim on pkg/** via its peer connection.
	peerCliB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])
	var claimRes protocol.PeerClaimResult
	if err := peerCliB.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
		Paths: []string{"pkg/**"},
		Note:  "updating shared types",
	}, &claimRes); err != nil {
		t.Fatalf("peer.claim: %v", err)
	}
	if len(claimRes.Overlaps) == 0 {
		t.Fatalf("expected overlap on pkg/shared.go, got %+v", claimRes)
	}
	foundSharedOverlap := false
	for _, ov := range claimRes.Overlaps {
		if ov.FilePath == "pkg/shared.go" && len(ov.SessionIDs) == 2 && ov.SameWorktree {
			foundSharedOverlap = true
		}
	}
	if !foundSharedOverlap {
		t.Fatalf("expected overlap for pkg/shared.go with 2 sessions & SameWorktree=true, got %+v", claimRes.Overlaps)
	}

	// Wait for deduplicated single-line SteerOnConflict steer on hA.
	waitForCondition(t, 4*time.Second, "steer_on_conflict notice delivered to sessA", func() bool {
		return len(hA.SteerRequests()) == 1
	})
	steerInstr := hA.SteerRequests()[0].Instruction
	if strings.Contains(steerInstr, "\n") || !strings.Contains(steerInstr, "pkg/shared.go") {
		t.Fatalf("expected single-line overlap steer mentioning pkg/shared.go, got %q", steerInstr)
	}

	// Emit another diff update touching the same file -> MUST NOT trigger a second duplicate steer!
	if err := hA.cfg.Sink.Emit(ctx, protocol.EventDiffUpdated, t3.TurnID, protocol.DiffUpdatedPayload{
		WorktreeID: sessA.WorktreeID,
		Files:      []protocol.DiffFileStat{{Path: "pkg/shared.go", Status: "M", Additions: 3}},
	}); err != nil {
		t.Fatalf("emit diff updated: %v", err)
	}
	srv.PeerPresence().Sync(ctx)
	time.Sleep(100 * time.Millisecond)
	if got := len(hA.SteerRequests()); got != 1 {
		t.Fatalf("expected SteerOnConflict deduplicated to 1 steer, got %d", got)
	}

	// Send a silent peer message with a base64 blob from sessB -> sessA to verify SessionDigest enrichment & sanitization!
	var msgRes protocol.PeerSendResult
	if err := peerCliB.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessA.ID,
		Kind:        protocol.PeerMsgAlert,
		Body:        "Watch out! data:image/png;base64,AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, &msgRes); err != nil {
		t.Fatalf("silent peer.send B->A: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// Verify session.digest enriches OverlapCount >= 1 and UnreadPeerCount == 1.
	var digest protocol.SessionDigest
	if err := adminCli.Call(ctx, protocol.MethodSessionDigest, daemon.SessionIDParams{SessionID: sessA.ID}, &digest); err != nil {
		t.Fatalf("session.digest: %v", err)
	}
	if digest.OverlapCount < 1 || digest.UnreadPeerCount != 1 {
		t.Fatalf("expected OverlapCount>=1 and UnreadPeerCount=1 on SessionDigest, got overlap=%d unread=%d",
			digest.OverlapCount, digest.UnreadPeerCount)
	}

	// Release Turn 3, declare sessA's claim on pkg/shared.go, then run Turn 4 on sessA ->
	// MUST inject updated ambient XML containing overlaps (against working sessB's pkg/** claim) + sanitized unread message!
	hA.SetHoldTurns(false)
	hA.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t3.TurnID)

	peerCliA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	var claimResA protocol.PeerClaimResult
	if err := peerCliA.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
		Paths: []string{"pkg/shared.go"},
		Note:  "continuing shared refactor",
	}, &claimResA); err != nil {
		t.Fatalf("peer.claim sessA: %v", err)
	}

	var t4 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Continue work",
		},
	}, &t4); err != nil {
		t.Fatalf("turn.start #4: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t4.TurnID)

	reqs4 := hA.TurnRequests()
	var turn4Ambient string
	for _, att := range reqs4[len(reqs4)-1].Attachments {
		if att.Kind == "peer_awareness" {
			turn4Ambient = att.Content
		}
	}
	if !strings.Contains(turn4Ambient, "<overlaps") || !strings.Contains(turn4Ambient, "<unread_messages") {
		t.Fatalf("expected overlaps and unread_messages in turn #4 ambient XML, got %q", turn4Ambient)
	}
	if strings.Contains(turn4Ambient, "AAAAAAAA") || !strings.Contains(turn4Ambient, "[binary omitted]") {
		t.Fatalf("expected base64 payload sanitized in ambient XML, got %q", turn4Ambient)
	}

	// Disable ambient mode -> BuildAmbientPreamble MUST strictly return "".
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Ambient:   ptrAmbient(protocol.PeerAmbientOff),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set ambient=off: %v", err)
	}
	if xml := srv.PeerPresence().BuildAmbientPreamble(ctx, sessB.ID, proj.ID, 400); xml != "" {
		t.Fatalf("expected empty ambient preamble when ambient=off, got %q", xml)
	}
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, tb0.TurnID)
}

// -----------------------------------------------------------------------------
// 3. Guardrails: Policy Modes, Hop-Depth Circuit Breaker, Cooldown Rate Limit,
//    Ask-on-Wake Caller-Anchored Approval & Session Caching, Queue vs Steer
// -----------------------------------------------------------------------------

func TestPeerSendGuardrailsHopDepthCooldownAndAskOnWake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "guardrails"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessA, sessB, sessC protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Agent-A", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Agent-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Agent-C", Harness: protocol.HarnessCodex,
	}, &sessC); err != nil {
		t.Fatalf("create sessC: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	hC := drv.HandleForSession(sessC.ID)
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	peerB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])
	peerC := dialLocalRPC(t, ctx, srv, hC.extraEnv["SKEIN_PEER_TOKEN"])

	// Keep sessA, sessB, sessC actively working when testing live peer guardrails.
	hA.SetHoldTurns(true)
	hB.SetHoldTurns(true)
	hC.SetHoldTurns(true)
	var tA0, tB0, tC0 daemon.StartTurnRPCResult
	for _, tc := range []struct {
		sessID string
		prompt string
		out    *daemon.StartTurnRPCResult
	}{
		{sessA.ID, "working on A", &tA0},
		{sessB.ID, "working on B", &tB0},
		{sessC.ID, "working on C", &tC0},
	} {
		if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
			StartTurnParams: protocol.StartTurnParams{SessionID: tc.sessID, Prompt: tc.prompt},
		}, tc.out); err != nil {
			t.Fatalf("start held turn on %s: %v", tc.sessID, err)
		}
	}
	t.Cleanup(func() {
		hA.SetHoldTurns(false)
		hB.SetHoldTurns(false)
		hC.SetHoldTurns(false)
		hA.ReleaseAllTurns()
		hB.ReleaseAllTurns()
		hC.ReleaseAllTurns()
	})
	srv.PeerPresence().Sync(ctx)

	// 3a. Default policy is auto_collaborate; switching explicitly to ambient_read allows
	// silent send to working peers while rejecting wake with ErrPeerDisabled.
	var defPolRes protocol.PeerPolicyGetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicyGet, protocol.PeerPolicyGetParams{
		ProjectID: proj.ID,
	}, &defPolRes); err != nil {
		t.Fatalf("peer.policy_get default: %v", err)
	}
	if defPolRes.Policy.Policy != protocol.PeerPolicyAutoCollaborate {
		t.Fatalf("expected default peer policy auto_collaborate, got %+v", defPolRes.Policy)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyAmbientRead),
	}, &polRes); err != nil {
		t.Fatalf("set policy=ambient_read: %v", err)
	}
	var silentRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Body: "silent note", Wake: false,
	}, &silentRes); err != nil {
		t.Fatalf("expected silent send allowed under ambient_read, got %v", err)
	}
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Body: "wake attempt", Wake: true,
	}, &silentRes); !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
		t.Fatalf("expected ErrPeerDisabled for wake under ambient_read, got %v", err)
	}

	// 3b. Policy "off": even silent send is rejected with ErrPeerDisabled.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyOff),
	}, &polRes); err != nil {
		t.Fatalf("set policy=off: %v", err)
	}
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Body: "blocked note",
	}, &silentRes); !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
		t.Fatalf("expected ErrPeerDisabled under off policy, got %v", err)
	}

	// 3c. ask_on_wake: approval MUST anchor on callerSessionID (sessA) with BoundaryPeerWake,
	// NEVER auto-approve even under AccessFullAuto, NEVER modify target sessB status while pending,
	// and cache DecisionApproveSession per (sessA, sessB).
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAskOnWake),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("set policy=ask_on_wake: %v", err)
	}

	// First attempt: Deny -> must NOT wake sessB.
	denyErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerSendResult
		denyErrCh <- peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
			ToSessionID: sessB.ID, Body: "please review API", Wake: true,
		}, &r)
	}()

	var pending []protocol.ApprovalRequest
	waitForCondition(t, 4*time.Second, "pending BoundaryPeerWake approval on caller sessA", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessA.ID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1
	})
	if pending[0].SessionID != sessA.ID || pending[0].Boundary != protocol.BoundaryPeerWake {
		t.Fatalf("expected approval on caller sessA with BoundaryPeerWake, got %+v", pending[0])
	}
	// Verify target sessB has ZERO pending approvals and stays idle!
	var targetPending []protocol.ApprovalRequest
	if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessB.ID}, &targetPending); err != nil {
		t.Fatalf("approval.list(sessB): %v", err)
	}
	if len(targetPending) != 0 {
		t.Fatalf("target sessB MUST NOT hold wake approval, got %+v", targetPending)
	}
	var resApr protocol.ApprovalResolution
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  sessA.ID,
		Decision:   protocol.DecisionDeny,
	}, &resApr); err != nil {
		t.Fatalf("approval.respond deny: %v", err)
	}
	if err := <-denyErrCh; !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
		t.Fatalf("expected ErrPeerDisabled after wake denial, got %v", err)
	}
	if len(hB.TurnRequests()) != 1 {
		t.Fatalf("sessB must not have been woken/queued after denial, got %d turns", len(hB.TurnRequests()))
	}

	// Second attempt: ApproveSession -> queues onto working sessB and caches grant for (sessA, sessB).
	approveResCh := make(chan protocol.PeerSendResult, 1)
	approveErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerSendResult
		err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
			ToSessionID: sessB.ID, Body: "please run migration", Wake: true,
		}, &r)
		approveResCh <- r
		approveErrCh <- err
	}()

	waitForCondition(t, 4*time.Second, "second pending BoundaryPeerWake approval", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessA.ID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1
	})
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  sessA.ID,
		Decision:   protocol.DecisionApproveSession,
	}, &resApr); err != nil {
		t.Fatalf("approval.respond approve_session: %v", err)
	}
	if err := <-approveErrCh; err != nil {
		t.Fatalf("approved wake failed: %v", err)
	}
	aprSendRes := <-approveResCh
	if !aprSendRes.Queued || aprSendRes.ApprovalID != pending[0].ApprovalID {
		t.Fatalf("expected Queued=true with ApprovalID=%q on working target, got %+v", pending[0].ApprovalID, aprSendRes)
	}

	// Third attempt (same pair A->B): MUST succeed immediately using cached session grant without approval!
	var cachedRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Body: "follow-up check", Wake: true,
	}, &cachedRes); err != nil {
		t.Fatalf("cached ask_on_wake failed: %v", err)
	}
	if !cachedRes.Queued || cachedRes.ApprovalID != "" {
		t.Fatalf("expected immediate cached queue without new approval, got %+v", cachedRes)
	}

	// 3d. Broadcast NEVER wakes/queues/steers any sibling session.
	turnsBefore := len(hC.TurnRequests())
	var bcastRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: "", Body: "broadcast status", Wake: true,
	}, &bcastRes); err != nil {
		t.Fatalf("broadcast peer.send failed: %v", err)
	}
	if bcastRes.Woke || bcastRes.Queued || bcastRes.Steered {
		t.Fatalf("broadcast must never wake/queue/steer, got %+v", bcastRes)
	}
	if len(hC.TurnRequests()) != turnsBefore {
		t.Fatalf("sessC must not be woken by broadcast")
	}

	// 3e. Hop-depth circuit breaker (max_hop_depth = 2): A(0) -> B(1) -> C(2) -> A(3 BLOCKED!).
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		MaxHopDepth:     ptrInt(2),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("set auto_collaborate max_hop_depth=2: %v", err)
	}

	// While B is working, test QueueTurn default vs SteerTurn opt-in.
	var qRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Body: "queued while busy", Wake: true, Steer: false,
	}, &qRes); err != nil {
		t.Fatalf("wake queued on running B failed: %v", err)
	}
	if !qRes.Queued || qRes.Steered {
		t.Fatalf("expected Queued=true, Steered=false when target running and steer=false, got %+v", qRes)
	}
	// Hop 1: A (hop 0) -> steers working B (raises active turn hopDepth to 1)
	var stRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Body: "steered while busy", Wake: true, Steer: true,
	}, &stRes); err != nil {
		t.Fatalf("wake steer on running B failed: %v", err)
	}
	if !stRes.Steered {
		t.Fatalf("expected Steered=true when target running and steer=true & CanSteer=true, got %+v", stRes)
	}
	if got := srv.Orchestrator().ActiveTurnHopDepth(sessB.ID); got != 1 {
		t.Fatalf("expected sessB active turn hopDepth=1, got %d", got)
	}

	// Hop 2: B (hop 1) -> steers working C (raises active turn hopDepth to 2)
	var hop2Res protocol.PeerSendResult
	if err := peerB.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessC.ID, Body: "hop 2", Wake: true, Steer: true,
	}, &hop2Res); err != nil {
		t.Fatalf("hop 2 B->C failed: %v", err)
	}
	if got := srv.Orchestrator().ActiveTurnHopDepth(sessC.ID); got != 2 {
		t.Fatalf("expected sessC active turn hopDepth=2, got %d", got)
	}

	// Hop 3: C (hop 2) -> A MUST trip hop-depth circuit breaker!
	var hop3Res protocol.PeerSendResult
	err := peerC.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessA.ID, Body: "hop 3 blocked", Wake: true,
	}, &hop3Res)
	if !protocol.IsErrorCode(err, protocol.ErrPeerHopLimitExceeded) {
		t.Fatalf("expected ErrPeerHopLimitExceeded on hop 3, got %v", err)
	}

	// 3f. Wake cooldown rate limiting (wake_cooldown_sec = 30) while sessC is working.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		WakeCooldownSec: ptrInt(30),
	}, &polRes); err != nil {
		t.Fatalf("set wake_cooldown_sec=30: %v", err)
	}
	var cd1 protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessC.ID, Body: "first wake", Wake: true,
	}, &cd1); err != nil {
		t.Fatalf("first wake before cooldown failed: %v", err)
	}
	var cd2 protocol.PeerSendResult
	cdErr := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessC.ID, Body: "second wake too soon", Wake: true,
	}, &cd2)
	if !protocol.IsErrorCode(cdErr, protocol.ErrPeerRateLimited) {
		t.Fatalf("expected ErrPeerRateLimited on immediate second wake, got %v", cdErr)
	}
}

// -----------------------------------------------------------------------------
// 4. Reactive peer.wait (Zero Polling), peer.digest, peer.diff & Concurrency Safety
// -----------------------------------------------------------------------------

func TestPeerWaitDigestDiffAndConcurrency(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "wait-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Waiter-A", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Worker-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	peerB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])

	// 4a. peer.wait until="idle": blocks while B runs, wakes immediately when B completes!
	hB.SetHoldTurns(true)
	var tb daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "long build"},
	}, &tb); err != nil {
		t.Fatalf("turn.start on B: %v", err)
	}

	waitIdleCh := make(chan protocol.PeerWaitResult, 1)
	waitIdleErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerWaitResult
		err := peerA.Call(ctx, protocol.MethodPeerWait, protocol.PeerWaitParams{
			TargetSessionID: sessB.ID,
			Until:           "idle",
			TimeoutMS:       5000,
		}, &r)
		waitIdleCh <- r
		waitIdleErrCh <- err
	}()

	time.Sleep(80 * time.Millisecond)
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()

	if err := <-waitIdleErrCh; err != nil {
		t.Fatalf("peer.wait(idle) failed: %v", err)
	}
	waitIdleRes := <-waitIdleCh
	if !waitIdleRes.Matched || waitIdleRes.TimedOut || waitIdleRes.Reason != string(protocol.SessionIdle) {
		t.Fatalf("expected Matched=true Reason=idle, got %+v", waitIdleRes)
	}

	// 4b. peer.wait until="reply" with reply_to_id: wakes reactively when working B replies to working A!
	hA.SetHoldTurns(true)
	hB.SetHoldTurns(true)
	var taReply, tbReply daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "wait for B"},
	}, &taReply); err != nil {
		t.Fatalf("turn.start on A: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "handle question"},
	}, &tbReply); err != nil {
		t.Fatalf("turn.start on B: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var qMsg protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID, Kind: protocol.PeerMsgQuestion, Body: "what port?",
	}, &qMsg); err != nil {
		t.Fatalf("peer.send question: %v", err)
	}

	waitReplyCh := make(chan protocol.PeerWaitResult, 1)
	waitReplyErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerWaitResult
		err := peerA.Call(ctx, protocol.MethodPeerWait, protocol.PeerWaitParams{
			TargetSessionID: sessB.ID,
			ReplyToID:       qMsg.Message.ID,
			Until:           "reply",
			TimeoutMS:       5000,
		}, &r)
		waitReplyCh <- r
		waitReplyErrCh <- err
	}()

	time.Sleep(60 * time.Millisecond)
	var ansMsg protocol.PeerSendResult
	if err := peerB.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessA.ID,
		Kind:        protocol.PeerMsgAnswer,
		ReplyToID:   qMsg.Message.ID,
		Body:        "port 8080",
	}, &ansMsg); err != nil {
		t.Fatalf("peer.send answer: %v", err)
	}

	if err := <-waitReplyErrCh; err != nil {
		t.Fatalf("peer.wait(reply) failed: %v", err)
	}
	waitReplyRes := <-waitReplyCh
	if !waitReplyRes.Matched || waitReplyRes.Reply == nil || waitReplyRes.Reply.Body != "port 8080" {
		t.Fatalf("expected reply match with 'port 8080', got %+v", waitReplyRes)
	}
	hA.SetHoldTurns(false)
	hB.SetHoldTurns(false)
	hA.ReleaseAllTurns()
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, taReply.TurnID)
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, tbReply.TurnID)

	// 4c. peer.wait timeout returns TimedOut=true, Matched=false.
	var timeoutRes protocol.PeerWaitResult
	if err := peerA.Call(ctx, protocol.MethodPeerWait, protocol.PeerWaitParams{
		TargetSessionID: sessB.ID,
		ReplyToID:       "pmsg_nonexistent",
		Until:           "reply",
		TimeoutMS:       80,
	}, &timeoutRes); err != nil {
		t.Fatalf("peer.wait timeout call failed: %v", err)
	}
	if timeoutRes.Matched || !timeoutRes.TimedOut || timeoutRes.Reason != "timeout" {
		t.Fatalf("expected timeout result, got %+v", timeoutRes)
	}

	// 4d. peer.digest & peer.diff (with MaxBytes truncation).
	var digRes protocol.PeerDigestResult
	if err := peerA.Call(ctx, protocol.MethodPeerDigest, protocol.PeerDigestParams{
		TargetSessionID: sessB.ID,
		Mode:            "full",
	}, &digRes); err != nil {
		t.Fatalf("peer.digest: %v", err)
	}
	if digRes.SessionID != sessB.ID || !strings.Contains(digRes.DigestText, "long build") {
		t.Fatalf("unexpected peer.digest result: %+v", digRes)
	}

	// Modify a file in repo to generate a non-empty diff and verify MaxBytes capping.
	bigContent := strings.Repeat("line of diff content for peer.diff truncation test\n", 40)
	if err := os.WriteFile(filepath.Join(repo, "peer_diff_probe.txt"), []byte(bigContent), 0o600); err != nil {
		t.Fatalf("write diff file: %v", err)
	}
	var diffRes protocol.PeerDiffResult
	if err := peerA.Call(ctx, protocol.MethodPeerDiff, protocol.PeerDiffParams{
		TargetSessionID: sessB.ID,
		MaxBytes:        120,
	}, &diffRes); err != nil {
		t.Fatalf("peer.diff: %v", err)
	}
	if !diffRes.Truncated || len(diffRes.Patch) > 120 || diffRes.TotalAdditions < 40 {
		t.Fatalf("expected truncated diff <= 120 bytes with >=40 additions, got trunc=%v len=%d add=%d",
			diffRes.Truncated, len(diffRes.Patch), diffRes.TotalAdditions)
	}

	// 4e. peer.messages mark_read updates unread_count to 0.
	var msgsRes protocol.PeerMessagesResult
	if err := peerA.Call(ctx, protocol.MethodPeerMessages, protocol.PeerMessagesParams{
		UnreadOnly: true,
		MarkRead:   true,
	}, &msgsRes); err != nil {
		t.Fatalf("peer.messages: %v", err)
	}
	if len(msgsRes.Messages) == 0 || msgsRes.UnreadCount != 0 {
		t.Fatalf("expected unread messages marked read (remaining=0), got len=%d unread=%d", len(msgsRes.Messages), msgsRes.UnreadCount)
	}

	// 4f. Concurrent stress under -race across list/claim/send/messages/ambient.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				var lr protocol.PeerListResult
				_ = peerA.Call(ctx, protocol.MethodPeerList, protocol.PeerListParams{}, &lr)
				var cr protocol.PeerClaimResult
				_ = peerB.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
					Paths: []string{fmt.Sprintf("pkg/file_%d.go", idx)},
				}, &cr)
				var sr protocol.PeerSendResult
				_ = peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
					ToSessionID: sessB.ID,
					Body:        fmt.Sprintf("concurrent-%d-%d", idx, j),
				}, &sr)
				_ = srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400)
			}
		}()
	}
	wg.Wait()
}

// -----------------------------------------------------------------------------
// 5. Concurrent Wake Cooldown TOCTOU & Denied-Approval Reservation Rollback
// -----------------------------------------------------------------------------

func TestPeerWakeCooldownConcurrentTOCTOUAndRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "toctou"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Harness: protocol.HarnessCodex, Title: "caller-a",
	}, &sessA); err != nil {
		t.Fatalf("session.create A: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Harness: protocol.HarnessCodex, Title: "target-b",
	}, &sessB); err != nil {
		t.Fatalf("session.create B: %v", err)
	}

	// Set policy to ask_on_wake with 30s cooldown first to verify rollback when approval is denied.
	polAsk := protocol.PeerPolicyAskOnWake
	cooldownSec := 30
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          &polAsk,
		WakeCooldownSec: &cooldownSec,
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set ask_on_wake: %v", err)
	}

	credA, _, err := srv.PeerAuth().IssueForSession(sessA.ID, proj.ID)
	if err != nil {
		t.Fatalf("issue credA: %v", err)
	}
	peerA1 := dialLocalRPC(t, ctx, srv, credA.Token)
	peerA2 := dialLocalRPC(t, ctx, srv, credA.Token)

	// Keep target sessB actively working so ask_on_wake approval & cooldown TOCTOU paths execute.
	hB := drv.HandleForSession(sessB.ID)
	hB.SetHoldTurns(true)
	var tbTOCTOU daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "active target work"},
	}, &tbTOCTOU); err != nil {
		t.Fatalf("turn.start sessB: %v", err)
	}
	t.Cleanup(func() {
		hB.SetHoldTurns(false)
		hB.ReleaseAllTurns()
	})
	srv.PeerPresence().Sync(ctx)

	// Trigger a wake under ask_on_wake, deny the approval, and verify cooldown reservation is rolled back.
	denyDone := make(chan error, 1)
	go func() {
		var sr protocol.PeerSendResult
		denyDone <- peerA1.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
			ToSessionID: sessB.ID,
			Kind:        protocol.PeerMsgQuestion,
			Body:        "wake-to-be-denied",
			Wake:        true,
		}, &sr)
	}()

	var pending []protocol.ApprovalRequest
	waitForCondition(t, 5*time.Second, "pending peer_wake approval", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessA.ID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1 && pending[0].Boundary == protocol.BoundaryPeerWake
	})

	var decRes protocol.ApprovalResolution
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  sessA.ID,
		Decision:   protocol.DecisionDeny,
	}, &decRes); err != nil {
		t.Fatalf("approval.respond deny: %v", err)
	}
	if err := <-denyDone; !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
		t.Fatalf("expected ERR_PEER_DISABLED on denied wake, got %v", err)
	}

	// Switch to auto_collaborate with 30s cooldown: because the denied wake rolled back its
	// reservation, launching 2 concurrent wake calls now MUST allow exactly 1 to succeed and
	// reject the other with ERR_PEER_RATE_LIMITED (closing the TOCTOU window).
	polAuto := protocol.PeerPolicyAutoCollaborate
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          &polAuto,
		WakeCooldownSec: &cooldownSec,
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set auto_collaborate: %v", err)
	}

	startCh := make(chan struct{})
	type wakeOutcome struct {
		res protocol.PeerSendResult
		err error
	}
	outCh := make(chan wakeOutcome, 2)
	callOne := func(cli interface {
		Call(context.Context, string, any, any) error
	}, idx int) {
		<-startCh
		var sr protocol.PeerSendResult
		callErr := cli.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
			ToSessionID: sessB.ID,
			Kind:        protocol.PeerMsgQuestion,
			Body:        fmt.Sprintf("concurrent-wake-%d", idx),
			Wake:        true,
		}, &sr)
		outCh <- wakeOutcome{res: sr, err: callErr}
	}
	go callOne(peerA1, 0)
	go callOne(peerA2, 1)
	close(startCh)

	var succeeded, rateLimited int
	for i := 0; i < 2; i++ {
		out := <-outCh
		switch {
		case out.err == nil && (out.res.Woke || out.res.Queued || out.res.Steered):
			succeeded++
		case protocol.IsErrorCode(out.err, protocol.ErrPeerRateLimited):
			rateLimited++
		default:
			t.Fatalf("unexpected concurrent wake outcome #%d: res=%+v err=%v", i, out.res, out.err)
		}
	}
	if succeeded != 1 || rateLimited != 1 {
		t.Fatalf("expected exactly 1 succeeded and 1 ERR_PEER_RATE_LIMITED under concurrent wake, got succeeded=%d rateLimited=%d",
			succeeded, rateLimited)
	}
}

// -----------------------------------------------------------------------------
// 6. Explicit @session Mention Hydration, Timeline Sanitization, Cross-Project
//    Isolation & PeerPolicyOff Enforcement
// -----------------------------------------------------------------------------

func TestPeerSessionMentionHydrationSanitizationAndIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo1 := initGitRepo(t)
	repo2 := initGitRepo(t)

	var proj1, proj2 daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo1, Name: "mention-alpha"}, &proj1); err != nil {
		t.Fatalf("project.open 1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo2, Name: "mention-beta"}, &proj2); err != nil {
		t.Fatalf("project.open 2: %v", err)
	}

	var sessA, sessB, sessOther protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Frontend Caller", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Auth Backend", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj2.ID, Title: "Secret Cross-Project Session", Harness: protocol.HarnessCodex,
	}, &sessOther); err != nil {
		t.Fatalf("create sessOther: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	hOther := drv.HandleForSession(sessOther.ID)

	// Seed rich activity in sibling sessB (prompt, touched file, claimed path).
	var seedB daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessB.ID,
			Prompt:    "Implement OAuth2 token refresher",
		},
	}, &seedB); err != nil {
		t.Fatalf("seed sessB turn: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, seedB.TurnID)
	if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, seedB.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_b_edit",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "internal/auth/refresh.go"}},
		Status:     "done",
	}); err != nil {
		t.Fatalf("emit sessB tool call: %v", err)
	}
	peerCliB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])
	var claimRes protocol.PeerClaimResult
	if err := peerCliB.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
		Paths: []string{"internal/auth/**"},
		Note:  "owning auth refresh flow",
	}, &claimRes); err != nil {
		t.Fatalf("peer.claim sessB: %v", err)
	}

	// Seed sensitive activity in cross-project sessOther.
	var seedOther daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessOther.ID,
			Prompt:    "Top secret billing formula XYZ-999",
		},
	}, &seedOther); err != nil {
		t.Fatalf("seed sessOther turn: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessOther.ID, seedOther.TurnID)
	if err := hOther.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, seedOther.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_other_edit",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "billing/secret_formula.go"}},
		Status:     "done",
	}); err != nil {
		t.Fatalf("emit sessOther tool call: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// 1. Default policy is auto_collaborate; explicitly switch to ambient_read to test read-only
	//    hydration on StartTurn: Harness receives rich hydrated <skein_mentioned_session> XML,
	//    while SQLite EventTurnStarted keeps the clean original attachment (zero XML pollution!).
	var defPolRes protocol.PeerPolicyGetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicyGet, protocol.PeerPolicyGetParams{
		ProjectID: proj1.ID,
	}, &defPolRes); err != nil {
		t.Fatalf("peer.policy_get default: %v", err)
	}
	if defPolRes.Policy.Policy != protocol.PeerPolicyAutoCollaborate {
		t.Fatalf("expected default peer policy auto_collaborate, got %+v", defPolRes.Policy)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj1.ID,
		Policy:    ptrMode(protocol.PeerPolicyAmbientRead),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set ambient_read: %v", err)
	}
	var t1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Align login UI with sibling auth changes",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentSession, Path: sessB.ID, Content: sessB.Title},
			},
		},
	}, &t1); err != nil {
		t.Fatalf("turn.start with @session: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t1.TurnID)

	reqs1 := hA.TurnRequests()
	if len(reqs1) != 1 {
		t.Fatalf("expected 1 turn request on hA, got %d", len(reqs1))
	}
	var hydratedT1 string
	for _, att := range reqs1[0].Attachments {
		if att.Kind == protocol.ContextAttachmentSession && att.Path == sessB.ID {
			hydratedT1 = att.Content
		}
	}
	for _, want := range []string{
		"<skein_mentioned_session",
		fmt.Sprintf("id=%q", sessB.ID),
		`title="Auth Backend"`,
		`same_worktree="true"`,
		`policy="ambient_read"`,
		"<touched_files",
		"internal/auth/refresh.go",
		"<claimed_paths",
		"internal/auth/**",
		"<digest>",
		"Implement OAuth2 token refresher",
		"<collaboration_hint>",
		"skeind peer read " + sessB.ID,
		"skeind peer diff " + sessB.ID,
		"read-only under ambient_read policy",
		"</skein_mentioned_session>",
	} {
		if !strings.Contains(hydratedT1, want) {
			t.Fatalf("hydrated TurnStart XML missing %q:\n%s", want, hydratedT1)
		}
	}
	if strings.Contains(hydratedT1, "skeind peer send") {
		t.Fatalf("ambient_read hint must stay read-only, got:\n%s", hydratedT1)
	}

	rep1, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sessA.ID, Limit: 200})
	if err != nil {
		t.Fatalf("ReplayEvents turn 1: %v", err)
	}
	checkedT1 := false
	for _, ev := range rep1.Events {
		if ev.Type == protocol.EventTurnStarted && ev.TurnID == t1.TurnID {
			var p protocol.TurnStartedPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatalf("unmarshal EventTurnStarted: %v", err)
			}
			if len(p.Attachments) != 1 ||
				p.Attachments[0].Kind != protocol.ContextAttachmentSession ||
				p.Attachments[0].Path != sessB.ID ||
				p.Attachments[0].Content != sessB.Title {
				t.Fatalf("polluted EventTurnStarted attachments: %+v", p.Attachments)
			}
			if strings.Contains(p.Attachments[0].Content, "<skein_mentioned_session") {
				t.Fatalf("EventTurnStarted must not persist hydrated XML: %q", p.Attachments[0].Content)
			}
			checkedT1 = true
		}
	}
	if !checkedT1 {
		t.Fatal("did not find EventTurnStarted for turn #1")
	}

	// 2. SteerTurn with @session attachment under auto_collaborate policy (with adapter echoing
	//    req.Attachments):
	//    - When mentioned sessB is idle (not working), <collaboration_hint> MUST instruct read-only inspection.
	//    - When mentioned sessB is working (running), <collaboration_hint> includes send/ask coordination.
	//    - EventTurnSteered in SQLite preserves the clean original attachment!
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj1.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set auto_collaborate: %v", err)
	}

	hA.SetHoldTurns(true)
	hA.SetEchoTurnSteered(true)
	var t2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Start refactoring login form",
		},
	}, &t2); err != nil {
		t.Fatalf("turn.start #2 (held): %v", err)
	}

	// First steer while sessB is idle -> hydrated XML MUST keep digest/files AND emit read-only hint.
	var steerIdleRes daemon.SteerTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnSteer, daemon.SteerTurnRPCParams{
		SteerTurnParams: protocol.SteerTurnParams{
			SessionID:   sessA.ID,
			TurnID:      t2.TurnID,
			Instruction: "Inspect finished sibling auth changes",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentSession, Path: sessB.ID, Content: sessB.Title},
			},
		},
	}, &steerIdleRes); err != nil {
		t.Fatalf("turn.steer with idle @session: %v", err)
	}

	// Now start an active turn on sessB so sessB is working -> steer XML emits live send/ask hint.
	hB.SetHoldTurns(true)
	var tbWorking daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessB.ID,
			Prompt:    "Continue auth refresh endpoint",
		},
	}, &tbWorking); err != nil {
		t.Fatalf("turn.start sessB working: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var steerRes daemon.SteerTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnSteer, daemon.SteerTurnRPCParams{
		SteerTurnParams: protocol.SteerTurnParams{
			SessionID:   sessA.ID,
			TurnID:      t2.TurnID,
			Instruction: "Coordinate token schema with sibling",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentSession, Path: sessB.ID, Content: sessB.Title},
			},
		},
	}, &steerRes); err != nil {
		t.Fatalf("turn.steer with @session: %v", err)
	}

	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, tbWorking.TurnID)
	hA.SetHoldTurns(false)
	hA.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t2.TurnID)

	steers := hA.SteerRequests()
	if len(steers) != 2 {
		t.Fatalf("expected 2 steer requests on hA, got %d", len(steers))
	}
	hydratedIdleSteer := steers[0].Attachments[0].Content
	for _, want := range []string{
		"<skein_mentioned_session",
		`status="idle"`,
		`policy="auto_collaborate"`,
		"internal/auth/refresh.go",
		"is not working (status=idle) and is read-only",
		"skeind peer read " + sessB.ID,
	} {
		if !strings.Contains(hydratedIdleSteer, want) {
			t.Fatalf("hydrated idle SteerTurn XML missing %q:\n%s", want, hydratedIdleSteer)
		}
	}
	if strings.Contains(hydratedIdleSteer, "skeind peer send") || strings.Contains(hydratedIdleSteer, "skeind peer ask") {
		t.Fatalf("idle mentioned session hint must stay read-only, got:\n%s", hydratedIdleSteer)
	}

	if len(steers[1].Attachments) != 1 {
		t.Fatalf("expected 1 steer attachment on hA, got %+v", steers[1].Attachments)
	}
	hydratedSteer := steers[1].Attachments[0].Content
	for _, want := range []string{
		"<skein_mentioned_session",
		`status="running"`,
		`policy="auto_collaborate"`,
		"internal/auth/refresh.go",
		`skeind peer send --to ` + sessB.ID + ` "<msg>" --wake`,
		`skeind peer ask --to ` + sessB.ID + ` "<msg>"`,
	} {
		if !strings.Contains(hydratedSteer, want) {
			t.Fatalf("hydrated working SteerTurn XML missing %q:\n%s", want, hydratedSteer)
		}
	}

	rep2, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sessA.ID, Limit: 200})
	if err != nil {
		t.Fatalf("ReplayEvents turn 2: %v", err)
	}
	checkedSteer := false
	for _, ev := range rep2.Events {
		if ev.Type == protocol.EventTurnSteered && ev.TurnID == t2.TurnID {
			var p protocol.TurnSteeredPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatalf("unmarshal EventTurnSteered: %v", err)
			}
			if len(p.Attachments) != 1 ||
				p.Attachments[0].Kind != protocol.ContextAttachmentSession ||
				p.Attachments[0].Path != sessB.ID ||
				p.Attachments[0].Content != sessB.Title {
				t.Fatalf("polluted EventTurnSteered attachments: %+v", p.Attachments)
			}
			checkedSteer = true
		}
	}
	if !checkedSteer {
		t.Fatal("did not find EventTurnSteered for turn #2")
	}

	// 3. Cross-project @session mention MUST be strictly blocked (zero leakage).
	var t3 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Attempt cross-project mention",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentSession, Path: sessOther.ID, Content: ""},
			},
		},
	}, &t3); err != nil {
		t.Fatalf("turn.start #3 (cross-project): %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t3.TurnID)

	reqs3 := hA.TurnRequests()
	lastReq3 := reqs3[len(reqs3)-1]
	for _, att := range lastReq3.Attachments {
		for _, forbidden := range []string{
			"<skein_mentioned_session",
			"Secret Cross-Project Session",
			"billing/secret_formula.go",
			"XYZ-999",
		} {
			if strings.Contains(att.Content, forbidden) {
				t.Fatalf("cross-project mention leaked %q in attachment %+v", forbidden, att)
			}
		}
	}

	// 4. PeerPolicyOff respects isolation: emits policy="off" stub with NO digest/files/claims.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj1.ID,
		Policy:    ptrMode(protocol.PeerPolicyOff),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set off: %v", err)
	}

	var t4 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Mention sibling while policy is off",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentSession, Path: sessB.ID, Content: sessB.Title},
			},
		},
	}, &t4); err != nil {
		t.Fatalf("turn.start #4 (policy=off): %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t4.TurnID)

	reqs4 := hA.TurnRequests()
	lastReq4 := reqs4[len(reqs4)-1]
	var offContent string
	for _, att := range lastReq4.Attachments {
		if att.Kind == protocol.ContextAttachmentSession && att.Path == sessB.ID {
			offContent = att.Content
		}
	}
	for _, want := range []string{
		"<skein_mentioned_session",
		fmt.Sprintf("id=%q", sessB.ID),
		`title="Auth Backend"`,
		`policy="off"`,
		"disabled by project policy",
		"</skein_mentioned_session>",
	} {
		if !strings.Contains(offContent, want) {
			t.Fatalf("policy=off XML missing %q:\n%s", want, offContent)
		}
	}
	for _, forbidden := range []string{
		"internal/auth/refresh.go",
		"internal/auth/**",
		"Implement OAuth2 token refresher",
		"<digest>",
		"<touched_files",
	} {
		if strings.Contains(offContent, forbidden) {
			t.Fatalf("policy=off XML leaked %q:\n%s", forbidden, offContent)
		}
	}

	// Confirm EventTurnStarted for turn #4 also kept the clean original title.
	rep4, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sessA.ID, Limit: 200})
	if err != nil {
		t.Fatalf("ReplayEvents turn 4: %v", err)
	}
	checkedT4 := false
	for _, ev := range rep4.Events {
		if ev.Type == protocol.EventTurnStarted && ev.TurnID == t4.TurnID {
			var p protocol.TurnStartedPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatalf("unmarshal EventTurnStarted turn 4: %v", err)
			}
			if len(p.Attachments) != 1 || p.Attachments[0].Content != sessB.Title {
				t.Fatalf("polluted EventTurnStarted turn 4 attachments: %+v", p.Attachments)
			}
			checkedT4 = true
		}
	}
	if !checkedT4 {
		t.Fatal("did not find EventTurnStarted for turn #4")
	}

	// 5. Duplicate session mentions in a single turn both hydrate cleanly without timeline pollution.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj1.ID,
		Policy:    ptrMode(protocol.PeerPolicyAmbientRead),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set ambient_read: %v", err)
	}
	var t5 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessA.ID,
			Prompt:    "Duplicate mention check",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentSession, Path: sessB.ID, Content: sessB.Title},
				{Kind: protocol.ContextAttachmentSession, Path: sessB.ID, Content: sessB.Title},
			},
		},
	}, &t5); err != nil {
		t.Fatalf("turn.start #5 (duplicate mentions): %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t5.TurnID)

	reqs5 := hA.TurnRequests()
	lastReq5 := reqs5[len(reqs5)-1]
	hydratedCount := 0
	for _, att := range lastReq5.Attachments {
		if att.Kind == protocol.ContextAttachmentSession && att.Path == sessB.ID {
			if !strings.Contains(att.Content, "<skein_mentioned_session") {
				t.Fatalf("expected duplicate mention entry hydrated, got %q", att.Content)
			}
			hydratedCount++
		}
	}
	if hydratedCount != 2 {
		t.Fatalf("expected 2 hydrated session attachments, got %d", hydratedCount)
	}
}

// -----------------------------------------------------------------------------
// 7. SKEIND_BIN Injection in PeerAuthManager.BuildSessionEnv
// -----------------------------------------------------------------------------

func TestPeerAuthSkeindBinInjection(t *testing.T) {
	homeDir := t.TempDir()
	mgr := daemon.NewPeerAuthManager(homeDir, func() (string, string) {
		return "http://127.0.0.1:41234", "ws://127.0.0.1:41234/ws"
	})

	// Under `go test`, os.Executable() is a *.test binary and must NOT be injected as SKEIND_BIN.
	envDefault := mgr.BuildSessionEnv("sess_bin_1", "proj_1")
	if envDefault == nil {
		t.Fatal("expected non-nil session env")
	}
	if got := envDefault["SKEIND_BIN"]; got != "" {
		t.Fatalf("expected SKEIND_BIN unset for test binary, got %q", got)
	}

	// Explicit override injects SKEIND_BIN deterministically.
	customBin := filepath.Join(t.TempDir(), "skeind")
	mgr.SetSkeindBin(customBin)
	envOverride := mgr.BuildSessionEnv("sess_bin_1", "proj_1")
	if got := envOverride["SKEIND_BIN"]; got != filepath.Clean(customBin) {
		t.Fatalf("SKEIND_BIN = %q, want %q", got, filepath.Clean(customBin))
	}

	// Clearing override restores automatic detection.
	mgr.SetSkeindBin("")
	envReset := mgr.BuildSessionEnv("sess_bin_1", "proj_1")
	if got := envReset["SKEIND_BIN"]; got != "" {
		t.Fatalf("expected SKEIND_BIN cleared after reset, got %q", got)
	}
}

// -----------------------------------------------------------------------------
// 8. peer.harnesses Discovery, BinaryPath Scrubbing & Policy/Scope Guardrails
// -----------------------------------------------------------------------------

func TestPeerHarnessesDiscoveryScrubAndSecurity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetBinaryPath("/opt/secret/bin/codex")
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"low", "medium", "high"}, Default: true},
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Efforts: []string{"low", "medium"}},
	})
	drvOMP := newPeerTestDriver(protocol.HarnessOMP, true)
	drvOMP.SetBinaryPath("/opt/secret/bin/omp")
	drvOMP.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4", DisplayName: "Claude Sonnet 4", Efforts: []string{"medium", "high", "max"}, Default: true},
	})
	drvDroid := newPeerTestDriver(protocol.HarnessDroid, false)
	drvDroid.SetBinaryPath("/opt/secret/bin/droid")
	drvDroid.SetAvailable(false)
	drvPTY := newPeerTestDriver(protocol.HarnessPTY, false)
	drvPTY.SetBinaryPath("/bin/sh")

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex, drvOMP, drvDroid, drvPTY},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo1 := initGitRepo(t)
	repo2 := initGitRepo(t)
	var proj1, proj2 daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo1, Name: "harnesses-1"}, &proj1); err != nil {
		t.Fatalf("project.open 1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo2, Name: "harnesses-2"}, &proj2); err != nil {
		t.Fatalf("project.open 2: %v", err)
	}

	var sessA protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Caller", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	hA := drvCodex.HandleForSession(sessA.ID)
	peerCli := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])

	// 1. Peer lists all structured harnesses -> excludes PTY, scrubs BinaryPath, returns models & efforts.
	var res protocol.PeerHarnessesResult
	if err := peerCli.Call(ctx, protocol.MethodPeerHarnesses, protocol.PeerHarnessesParams{}, &res); err != nil {
		t.Fatalf("peer.harnesses: %v", err)
	}
	if len(res.Harnesses) != 3 {
		t.Fatalf("expected 3 structured harnesses (codex, omp, droid; no pty), got %d: %+v", len(res.Harnesses), res.Harnesses)
	}
	seen := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(res.Harnesses))
	for _, hi := range res.Harnesses {
		if hi.Kind == protocol.HarnessPTY {
			t.Fatalf("peer.harnesses must never expose PTY: %+v", hi)
		}
		if hi.BinaryPath != "" {
			t.Fatalf("peer.harnesses must scrub BinaryPath, got %q on %s", hi.BinaryPath, hi.Kind)
		}
		seen[hi.Kind] = hi
	}
	if !seen[protocol.HarnessCodex].Available || len(seen[protocol.HarnessCodex].Models) != 2 {
		t.Fatalf("unexpected codex harness info: %+v", seen[protocol.HarnessCodex])
	}
	if seen[protocol.HarnessDroid].Available {
		t.Fatalf("expected droid Available=false, got %+v", seen[protocol.HarnessDroid])
	}

	// Verify admin auth.handshake still retains real BinaryPath (scrubbing happened on clones only).
	var hsInfo protocol.AuthHandshakeResponse
	if err := adminCli.Call(ctx, protocol.MethodAuthHandshake, nil, &hsInfo); err != nil {
		t.Fatalf("auth.handshake: %v", err)
	}
	foundCodexBin := false
	for _, hi := range hsInfo.Harnesses {
		if hi.Kind == protocol.HarnessCodex && hi.BinaryPath == "/opt/secret/bin/codex" {
			foundCodexBin = true
		}
	}
	if !foundCodexBin {
		t.Fatalf("expected admin auth.handshake to preserve BinaryPath, got %+v", hsInfo.Harnesses)
	}

	// 2. Filter by harness + refresh=true keeps BinaryPath scrubbed.
	var filtered protocol.PeerHarnessesResult
	if err := peerCli.Call(ctx, protocol.MethodPeerHarnesses, protocol.PeerHarnessesParams{
		Harness: protocol.HarnessOMP,
		Refresh: true,
	}, &filtered); err != nil {
		t.Fatalf("peer.harnesses(omp, refresh): %v", err)
	}
	if len(filtered.Harnesses) != 1 || filtered.Harnesses[0].Kind != protocol.HarnessOMP || filtered.Harnesses[0].BinaryPath != "" {
		t.Fatalf("unexpected filtered peer.harnesses result: %+v", filtered)
	}

	// 3. Invalid filter (pty / unknown) returns CodeInvalidParams.
	for _, bad := range []protocol.HarnessKind{protocol.HarnessPTY, "bogus"} {
		err := peerCli.Call(ctx, protocol.MethodPeerHarnesses, protocol.PeerHarnessesParams{Harness: bad}, &filtered)
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams for harness=%q, got %v", bad, err)
		}
	}

	// 4. Cross-project scope denied.
	if err := peerCli.Call(ctx, protocol.MethodPeerHarnesses, protocol.PeerHarnessesParams{ProjectID: proj2.ID}, &filtered); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project peer.harnesses, got %v", err)
	}

	// 5. Policy off rejects peer.harnesses with ErrPeerDisabled.
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj1.ID, Policy: ptrMode(protocol.PeerPolicyOff),
	}, &polRes); err != nil {
		t.Fatalf("set policy=off: %v", err)
	}
	if err := peerCli.Call(ctx, protocol.MethodPeerHarnesses, protocol.PeerHarnessesParams{}, &filtered); !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
		t.Fatalf("expected ErrPeerDisabled under policy=off, got %v", err)
	}
}

// -----------------------------------------------------------------------------
// 9. peer.spawn Happy Path, Worktree Inheritance/Creation, Atomic Rollback &
//    Orchestrator Hardening
// -----------------------------------------------------------------------------

func TestPeerSpawnHappyPathWorktreeAndAtomicRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"low", "medium", "high"}, Default: true},
	})
	drvOMP := newPeerTestDriver(protocol.HarnessOMP, true)
	drvOMP.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4", DisplayName: "Claude Sonnet 4", Efforts: []string{"medium", "high", "max"}, Default: true},
	})

	autoPol := protocol.DefaultPeerPolicy()
	autoPol.Policy = protocol.PeerPolicyAutoCollaborate
	autoPol.WakeCooldownSec = 0

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex, drvOMP},
		PeerPolicy:         &autoPol,
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo1 := initGitRepo(t)
	repo2 := initGitRepo(t)
	var proj1, proj2 daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo1, Name: "spawn-main"}, &proj1); err != nil {
		t.Fatalf("project.open 1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo2, Name: "spawn-other"}, &proj2); err != nil {
		t.Fatalf("project.open 2: %v", err)
	}

	// Create a secondary worktree in proj1 and bind parent session A to it to verify default worktree inheritance.
	wtADir := filepath.Join(t.TempDir(), "wt-parent-a")
	var wtA protocol.WorktreeInfo
	if err := adminCli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: proj1.ID,
		Branch:    "feat/parent-a",
		Path:      wtADir,
	}, &wtA); err != nil {
		t.Fatalf("worktree.create wtA: %v", err)
	}

	// Orchestrator hardening: session.create MUST reject cross-project worktree_id & unknown access_mode.
	var wtOtherList []protocol.WorktreeInfo
	if err := adminCli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: proj2.ID}, &wtOtherList); err != nil || len(wtOtherList) == 0 {
		t.Fatalf("worktree.list proj2: %v len=%d", err, len(wtOtherList))
	}
	var badSess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, WorktreeID: wtOtherList[0].ID, Harness: protocol.HarnessCodex,
	}, &badSess); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project worktree_id in session.create, got %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Harness: protocol.HarnessCodex, AccessMode: protocol.AccessMode("super_admin"),
	}, &badSess); err == nil {
		t.Fatal("expected invalid access_mode in session.create to fail")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams for invalid access_mode, got %v", err)
		}
	}

	var parentSess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  proj1.ID,
		WorktreeID: wtA.ID,
		Title:      "Parent Alpha",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAutoEdit,
	}, &parentSess); err != nil {
		t.Fatalf("create parentSess: %v", err)
	}
	hParent := drvCodex.HandleForSession(parentSess.ID)
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])

	// 1. Happy path spawn: explicit harness/model/effort/prompt, inherits caller worktree by default,
	//    allows monotonic downgrade (auto_edit -> plan), sets ParentSessionID, dispatches at hop=1,
	//    emits PeerMsgSpawn, and includes <reply_hint> in child's Turn 1 prompt!
	drvOMP.SetHoldNewTurns(true)
	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		FromSessionID:   "sess_spoofed_ignored",
		Harness:         protocol.HarnessOMP,
		Model:           "Claude Sonnet 4", // display name -> resolves to canonical ID "claude-sonnet-4"
		ReasoningEffort: "HIGH",            // normalizes to "high"
		Prompt:          "Audit internal/auth.go for token leaks",
		Artifacts:       []string{"internal/auth.go"},
		AccessMode:      protocol.AccessPlan,
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn happy path: %v", err)
	}
	drvOMP.SetHoldNewTurns(false)

	child := spawnRes.Session
	if child.ID == "" || child.ParentSessionID != parentSess.ID {
		t.Fatalf("expected child ParentSessionID=%q, got %+v", parentSess.ID, child)
	}
	if child.WorktreeID != wtA.ID {
		t.Fatalf("expected child to inherit caller worktree %q, got %q", wtA.ID, child.WorktreeID)
	}
	if child.Harness != protocol.HarnessOMP || child.Model != "claude-sonnet-4" || child.ReasoningEffort != "high" || child.AccessMode != protocol.AccessPlan {
		t.Fatalf("unexpected child config: %+v", child)
	}
	if !spawnRes.Dispatched || spawnRes.HopDepth != 1 || spawnRes.DeliveredSeq == 0 {
		t.Fatalf("unexpected spawn dispatch metadata: %+v", spawnRes)
	}
	if spawnRes.Message == nil || spawnRes.Message.Kind != protocol.PeerMsgSpawn ||
		spawnRes.Message.FromSessionID != parentSess.ID || spawnRes.Message.ToSessionID != child.ID {
		t.Fatalf("unexpected PeerMsgSpawn message: %+v", spawnRes.Message)
	}
	if gotHop := srv.Orchestrator().ActiveTurnHopDepth(child.ID); gotHop != 1 {
		t.Fatalf("expected child active turn hopDepth=1, got %d", gotHop)
	}

	// Verify ParentSessionID persisted in SQLite.
	persistedChild, err := srv.Store().GetSession(ctx, child.ID)
	if err != nil || persistedChild.ParentSessionID != parentSess.ID {
		t.Fatalf("persisted child mismatch: sess=%+v err=%v", persistedChild, err)
	}

	// Verify child handle received <skein_peer_message kind="spawn"> with <reply_hint> & <artifacts>.
	hChild := drvOMP.HandleForSession(child.ID)
	if hChild == nil {
		t.Fatal("expected live handle for spawned child")
	}
	childReqs := hChild.TurnRequests()
	if len(childReqs) != 1 {
		t.Fatalf("expected 1 turn request on spawned child, got %d", len(childReqs))
	}
	wantHint := fmt.Sprintf(`<reply_hint>To reply to the sender, run: skeind peer send %s "<your reply>" --wake --kind answer --reply-to %s</reply_hint>`, parentSess.ID, spawnRes.Message.ID)
	for _, want := range []string{
		"<skein_peer_message",
		`kind="spawn"`,
		fmt.Sprintf("from=%q", parentSess.ID),
		"Audit internal/auth.go for token leaks",
		"<artifacts>internal/auth.go</artifacts>",
		wantHint,
	} {
		if !strings.Contains(childReqs[0].Prompt, want) {
			t.Fatalf("child initial prompt missing %q:\n%s", want, childReqs[0].Prompt)
		}
	}
	hChild.ReleaseAllTurns()
	waitForCondition(t, 4*time.Second, "spawned child finishes Turn 1", func() bool {
		return !srv.Orchestrator().IsSessionRunning(child.ID)
	})

	// Verify peer.list immediately sees spawned child.
	var listRes protocol.PeerListResult
	if err := peerParent.Call(ctx, protocol.MethodPeerList, protocol.PeerListParams{}, &listRes); err != nil {
		t.Fatalf("peer.list after spawn: %v", err)
	}
	foundChildInList := false
	for _, p := range listRes.Peers {
		if p.SessionID == child.ID {
			foundChildInList = true
		}
	}
	if !foundChildInList {
		t.Fatalf("expected peer.list to include spawned child %q, got %+v", child.ID, listRes.Peers)
	}

	// 2. Spawn with CreateWorktree: true creates an isolated worktree and rejects pre-existing branch with CodeConflict.
	var isoRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:        protocol.HarnessOMP,
		CreateWorktree: true,
		WorktreeBranch: "feat/peer-iso-1",
		Title:          "Isolated Worker",
	}, &isoRes); err != nil {
		t.Fatalf("peer.spawn create_worktree: %v", err)
	}
	if isoRes.Dispatched || isoRes.Session.WorktreeID == "" || isoRes.Session.WorktreeID == wtA.ID {
		t.Fatalf("expected idle child in fresh isolated worktree, got %+v", isoRes)
	}
	isoWT, err := srv.Store().GetWorktree(ctx, isoRes.Session.WorktreeID)
	if err != nil || isoWT.Branch != "feat/peer-iso-1" {
		t.Fatalf("unexpected isolated worktree: %+v err=%v", isoWT, err)
	}
	if _, statErr := os.Stat(isoWT.Path); statErr != nil {
		t.Fatalf("expected isolated worktree path %q to exist: %v", isoWT.Path, statErr)
	}

	// Spawning again with the same branch MUST fail with CodeConflict without deleting the existing branch.
	var dupRes protocol.PeerSpawnResult
	dupErr := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:        protocol.HarnessOMP,
		CreateWorktree: true,
		WorktreeBranch: "feat/peer-iso-1",
	}, &dupRes)
	var dupRPCErr *protocol.RPCError
	if !errors.As(dupErr, &dupRPCErr) || dupRPCErr.Code != protocol.CodeConflict {
		t.Fatalf("expected CodeConflict for pre-existing branch in peer.spawn, got %v", dupErr)
	}

	// Invalid branch / base ref fail with CodeInvalidParams.
	for _, badParams := range []protocol.PeerSpawnParams{
		{Harness: protocol.HarnessOMP, CreateWorktree: true, WorktreeBranch: "--bad-branch"},
		{Harness: protocol.HarnessOMP, CreateWorktree: true, WorktreeBranch: "feat/good-name", BaseBranch: "--bad-base"},
		{Harness: protocol.HarnessOMP, WorktreeID: wtA.ID, CreateWorktree: true},
	} {
		err := peerParent.Call(ctx, protocol.MethodPeerSpawn, badParams, &dupRes)
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams for %+v, got %v", badParams, err)
		}
	}

	// 3. Atomic rollback on StartPeerTurn failure: cleans up child session, auto-worktree dir/DB row,
	//    newly created branch, and leaks zero orphan PeerMessages!
	sessionsBefore, err := srv.Store().ListSessions(ctx, proj1.ID, true)
	if err != nil {
		t.Fatalf("ListSessions before rollback test: %v", err)
	}
	wtsBefore, err := srv.Store().ListWorktrees(ctx, proj1.ID)
	if err != nil {
		t.Fatalf("ListWorktrees before rollback test: %v", err)
	}
	msgsBefore, err := srv.Store().ListPeerMessages(ctx, store.PeerMessageFilter{ProjectID: proj1.ID})
	if err != nil {
		t.Fatalf("ListPeerMessages before rollback test: %v", err)
	}

	drvOMP.SetFailNextStartTurn(errors.New("simulated initial prompt dispatch crash"))
	var failSpawnRes protocol.PeerSpawnResult
	failErr := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:        protocol.HarnessOMP,
		CreateWorktree: true,
		WorktreeBranch: "feat/rollback-clean-branch",
		Prompt:         "this dispatch will fail atomically",
	}, &failSpawnRes)
	if failErr == nil || !strings.Contains(failErr.Error(), "simulated initial prompt dispatch crash") {
		t.Fatalf("expected StartPeerTurn failure propagated, got %v", failErr)
	}

	sessionsAfter, _ := srv.Store().ListSessions(ctx, proj1.ID, true)
	wtsAfter, _ := srv.Store().ListWorktrees(ctx, proj1.ID)
	msgsAfter, _ := srv.Store().ListPeerMessages(ctx, store.PeerMessageFilter{ProjectID: proj1.ID})
	if len(sessionsAfter) != len(sessionsBefore) {
		t.Fatalf("atomic rollback leaked session: before=%d after=%d", len(sessionsBefore), len(sessionsAfter))
	}
	if len(wtsAfter) != len(wtsBefore) {
		t.Fatalf("atomic rollback leaked worktree row: before=%d after=%d", len(wtsBefore), len(wtsAfter))
	}
	if len(msgsAfter) != len(msgsBefore) {
		t.Fatalf("atomic rollback leaked peer message: before=%d after=%d", len(msgsBefore), len(msgsAfter))
	}
	wtMgr := worktree.NewManager("")
	existsRollbackBranch, err := wtMgr.BranchExists(ctx, repo1, "feat/rollback-clean-branch")
	if err != nil || existsRollbackBranch {
		t.Fatalf("expected newly created rollback branch deleted, exists=%v err=%v", existsRollbackBranch, err)
	}

	// 4. Safe rollbackAutoWorktree MUST NEVER delete a pre-existing user branch when CreateSession fails!
	runGitCmd(t, repo1, "branch", "feat/preexisting-user-branch")
	drvOMP.SetFailNextStartSession(errors.New("simulated driver start failure"))
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:      proj1.ID,
		Harness:        protocol.HarnessOMP,
		CreateWorktree: true,
		WorktreeBranch: "feat/preexisting-user-branch",
	}, &badSess); err == nil {
		t.Fatal("expected session.create with failing driver to return error")
	}
	stillExists, err := wtMgr.BranchExists(ctx, repo1, "feat/preexisting-user-branch")
	if err != nil || !stillExists {
		t.Fatalf("pre-existing user branch MUST be preserved on rollback! exists=%v err=%v", stillExists, err)
	}
}

// -----------------------------------------------------------------------------
// 10. peer.spawn Security Guardrails (Policies, ask_on_wake BoundaryPeerSpawn,
//     AccessMode Clamp, Catalog Validation, Lineage/Hop Breaker, Cooldown & Caps)
// -----------------------------------------------------------------------------

func TestPeerSpawnSecurityGuardrails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"low", "medium", "high"}, Default: true},
	})
	drvOMP := newPeerTestDriver(protocol.HarnessOMP, true)
	drvOMP.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4", DisplayName: "Claude Sonnet 4", Efforts: []string{"medium", "high"}, Default: true},
	})
	drvDroid := newPeerTestDriver(protocol.HarnessDroid, false)
	drvDroid.SetAvailable(false)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex, drvOMP, drvDroid},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo1 := initGitRepo(t)
	repo2 := initGitRepo(t)
	var proj1, proj2 daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo1, Name: "spawn-sec-1"}, &proj1); err != nil {
		t.Fatalf("project.open 1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo2, Name: "spawn-sec-2"}, &proj2); err != nil {
		t.Fatalf("project.open 2: %v", err)
	}

	var wtOther []protocol.WorktreeInfo
	if err := adminCli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: proj2.ID}, &wtOther); err != nil || len(wtOther) == 0 {
		t.Fatalf("worktree.list proj2: %v", err)
	}

	var sessFull, sessPlan protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "FullAuto Caller", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto,
	}, &sessFull); err != nil {
		t.Fatalf("create sessFull: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Plan Caller", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessPlan,
	}, &sessPlan); err != nil {
		t.Fatalf("create sessPlan: %v", err)
	}

	peerFull := dialLocalRPC(t, ctx, srv, drvCodex.HandleForSession(sessFull.ID).extraEnv["SKEIN_PEER_TOKEN"])
	peerPlan := dialLocalRPC(t, ctx, srv, drvCodex.HandleForSession(sessPlan.ID).extraEnv["SKEIN_PEER_TOKEN"])

	// 1. session.create remains strictly blocked (CodeUnauthorized) for peer tokens.
	var dummy any
	if err := peerFull.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Harness: protocol.HarnessCodex,
	}, &dummy); err == nil {
		t.Fatal("expected session.create blocked for peer")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized {
			t.Fatalf("expected CodeUnauthorized for peer session.create, got %v", err)
		}
	}

	// 2. Policy off & ambient_read reject peer.spawn with ErrPeerDisabled.
	var polRes protocol.PeerPolicySetResult
	for _, blockedMode := range []protocol.PeerPolicyMode{protocol.PeerPolicyOff, protocol.PeerPolicyAmbientRead} {
		if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
			ProjectID: proj1.ID, Policy: ptrMode(blockedMode),
		}, &polRes); err != nil {
			t.Fatalf("set policy=%s: %v", blockedMode, err)
		}
		var r protocol.PeerSpawnResult
		if err := peerFull.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness: protocol.HarnessCodex,
		}, &r); !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
			t.Fatalf("expected ErrPeerDisabled for peer.spawn under %s, got %v", blockedMode, err)
		}
	}

	// 3. ask_on_wake: anchors BoundaryPeerSpawn approval on caller (NEVER auto-approves even under AccessFullAuto),
	//    DecisionDeny rolls back cooldown, DecisionApproveSession caches ONLY per (caller, harness).
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj1.ID,
		Policy:          ptrMode(protocol.PeerPolicyAskOnWake),
		WakeCooldownSec: ptrInt(30),
	}, &polRes); err != nil {
		t.Fatalf("set policy=ask_on_wake cooldown=30: %v", err)
	}

	denyErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerSpawnResult
		denyErrCh <- peerFull.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness: protocol.HarnessCodex,
			Model:   "gpt-5-codex",
			Prompt:  "spawn to deny",
		}, &r)
	}()

	var pending []protocol.ApprovalRequest
	waitForCondition(t, 4*time.Second, "pending BoundaryPeerSpawn approval on caller", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessFull.ID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1
	})
	if pending[0].SessionID != sessFull.ID || pending[0].Boundary != protocol.BoundaryPeerSpawn || pending[0].ReasonCode != "peer_spawn" {
		t.Fatalf("unexpected spawn approval request: %+v", pending[0])
	}
	var resApr protocol.ApprovalResolution
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  sessFull.ID,
		Decision:   protocol.DecisionDeny,
	}, &resApr); err != nil {
		t.Fatalf("approval.respond deny: %v", err)
	}
	if err := <-denyErrCh; !protocol.IsErrorCode(err, protocol.ErrPeerDisabled) {
		t.Fatalf("expected ErrPeerDisabled on denied spawn, got %v", err)
	}

	// Immediately retry (proves denied approval rolled back the 30s cooldown reservation!) and ApproveSession for codex.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj1.ID,
		Policy:          ptrMode(protocol.PeerPolicyAskOnWake),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("set cooldown=0 for session grant test: %v", err)
	}

	aprResCh := make(chan protocol.PeerSpawnResult, 1)
	aprErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerSpawnResult
		err := peerFull.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness: protocol.HarnessCodex,
		}, &r)
		aprResCh <- r
		aprErrCh <- err
	}()
	waitForCondition(t, 4*time.Second, "second pending BoundaryPeerSpawn approval", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessFull.ID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1
	})
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  sessFull.ID,
		Decision:   protocol.DecisionApproveSession,
	}, &resApr); err != nil {
		t.Fatalf("approval.respond approve_session: %v", err)
	}
	if err := <-aprErrCh; err != nil {
		t.Fatalf("approved spawn failed: %v", err)
	}
	_ = <-aprResCh

	// Second codex spawn uses cached (sessFull, codex) grant -> succeeds immediately without approval!
	var cachedSpawn protocol.PeerSpawnResult
	if err := peerFull.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &cachedSpawn); err != nil {
		t.Fatalf("cached codex spawn failed: %v", err)
	}

	// Spawning a DIFFERENT harness (omp) MUST STILL prompt for BoundaryPeerSpawn approval!
	ompErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerSpawnResult
		ompErrCh <- peerFull.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness: protocol.HarnessOMP,
		}, &r)
	}()
	waitForCondition(t, 4*time.Second, "BoundaryPeerSpawn approval required for different harness omp", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessFull.ID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1
	})
	if pending[0].Boundary != protocol.BoundaryPeerSpawn || !strings.Contains(pending[0].Command, "peer.spawn omp") {
		t.Fatalf("expected BoundaryPeerSpawn for omp, got %+v", pending[0])
	}
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  sessFull.ID,
		Decision:   protocol.DecisionApproveOnce,
	}, &resApr); err != nil {
		t.Fatalf("approval.respond approve_once omp: %v", err)
	}
	if err := <-ompErrCh; err != nil {
		t.Fatalf("approved omp spawn failed: %v", err)
	}

	// Switch to auto_collaborate with cooldown=0 to test remaining guardrails cleanly.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj1.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		MaxHopDepth:     ptrInt(2),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("set auto_collaborate max_hop_depth=2: %v", err)
	}

	// 4. AccessMode monotonic privilege clamp: plan caller CANNOT escalate to ask / auto_edit / full_auto.
	for _, higher := range []protocol.AccessMode{protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto} {
		var r protocol.PeerSpawnResult
		if err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness:    protocol.HarnessCodex,
			AccessMode: higher,
		}, &r); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
			t.Fatalf("expected ErrPeerScopeDenied when plan caller requests access_mode=%s, got %v", higher, err)
		}
	}
	// Plan caller omitting AccessMode inherits AccessPlan safely.
	var planChildRes protocol.PeerSpawnResult
	if err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &planChildRes); err != nil {
		t.Fatalf("plan caller default access_mode spawn failed: %v", err)
	}
	if planChildRes.Session.AccessMode != protocol.AccessPlan {
		t.Fatalf("expected inherited AccessPlan, got %q", planChildRes.Session.AccessMode)
	}

	// 5. Cross-project project_id & worktree_id rejected with ErrPeerScopeDenied.
	var scopeRes protocol.PeerSpawnResult
	if err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		ProjectID: proj2.ID,
		Harness:   protocol.HarnessCodex,
	}, &scopeRes); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project project_id, got %v", err)
	}
	if err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		WorktreeID: wtOther[0].ID,
		Harness:    protocol.HarnessCodex,
	}, &scopeRes); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ErrPeerScopeDenied on cross-project worktree_id, got %v", err)
	}

	// 6. Catalog validation: unavailable harness, unknown model, unsupported effort, invalid effort, invalid harness.
	{
		var r protocol.PeerSpawnResult
		err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness: protocol.HarnessDroid,
		}, &r)
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeHarnessUnavailable {
			t.Fatalf("expected CodeHarnessUnavailable for unavailable droid, got %v", err)
		}

		for _, tc := range []struct {
			name   string
			params protocol.PeerSpawnParams
		}{
			{"pty_harness", protocol.PeerSpawnParams{Harness: protocol.HarnessPTY}},
			{"unknown_model", protocol.PeerSpawnParams{Harness: protocol.HarnessCodex, Model: "gpt-999-missing"}},
			{"unsupported_effort", protocol.PeerSpawnParams{Harness: protocol.HarnessCodex, Model: "gpt-5-codex", ReasoningEffort: "ultra"}},
			{"unsupported_effort_default_model", protocol.PeerSpawnParams{Harness: protocol.HarnessCodex, ReasoningEffort: "max"}},
			{"invalid_effort", protocol.PeerSpawnParams{Harness: protocol.HarnessCodex, ReasoningEffort: "ludicrous"}},
			{"invalid_access_mode", protocol.PeerSpawnParams{Harness: protocol.HarnessCodex, AccessMode: protocol.AccessMode("root")}},
		} {
			err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, tc.params, &r)
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
				t.Fatalf("%s: expected CodeInvalidParams, got %v", tc.name, err)
			}
		}
	}

	// 7. Lineage depth circuit breaker (max_hop_depth = 2):
	//    planChildRes is depth 1 -> can spawn grandchild (depth 2) -> grandchild CANNOT spawn depth 3!
	peerDepth1 := dialLocalRPC(t, ctx, srv, drvCodex.HandleForSession(planChildRes.Session.ID).extraEnv["SKEIN_PEER_TOKEN"])
	var depth2Res protocol.PeerSpawnResult
	if err := peerDepth1.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &depth2Res); err != nil {
		t.Fatalf("depth 1 -> depth 2 spawn failed: %v", err)
	}
	if depth2Res.HopDepth != 2 {
		t.Fatalf("expected HopDepth=2 for grandchild, got %d", depth2Res.HopDepth)
	}
	peerDepth2 := dialLocalRPC(t, ctx, srv, drvCodex.HandleForSession(depth2Res.Session.ID).extraEnv["SKEIN_PEER_TOKEN"])
	var depth3Res protocol.PeerSpawnResult
	if err := peerDepth2.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &depth3Res); !protocol.IsErrorCode(err, protocol.ErrPeerHopLimitExceeded) {
		t.Fatalf("expected ErrPeerHopLimitExceeded at lineage depth 3 (max=2), got %v", err)
	}

	// 8. Parallel fan-out spawns are NOT throttled by wake_cooldown_sec (cooldown governs peer.send --wake only).
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj1.ID,
		WakeCooldownSec: ptrInt(30),
	}, &polRes); err != nil {
		t.Fatalf("set cooldown=30: %v", err)
	}
	var cd1, cd2 protocol.PeerSpawnResult
	if err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &cd1); err != nil {
		t.Fatalf("first spawn under wake_cooldown_sec=30 failed: %v", err)
	}
	if err := peerPlan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &cd2); err != nil {
		t.Fatalf("immediate second spawn should not be blocked by wake_cooldown_sec, got %v", err)
	}

	// 9. Horizontal active children concurrency cap (maxActiveChildrenPerParent = 6) on a fresh project.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj2.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("set proj2 auto_collaborate: %v", err)
	}
	var fanRoot protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj2.ID, Title: "Fanout Root", Harness: protocol.HarnessCodex,
	}, &fanRoot); err != nil {
		t.Fatalf("create fanRoot: %v", err)
	}
	peerFan := dialLocalRPC(t, ctx, srv, drvCodex.HandleForSession(fanRoot.ID).extraEnv["SKEIN_PEER_TOKEN"])
	drvCodex.SetHoldNewTurns(true)
	defer drvCodex.SetHoldNewTurns(false)
	spawnedIDs := make([]string, 0, 6)
	for i := 0; i < 6; i++ {
		var r protocol.PeerSpawnResult
		if err := peerFan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness: protocol.HarnessCodex,
			Title:   fmt.Sprintf("ActiveChild-%d", i+1),
			Prompt:  fmt.Sprintf("run task %d", i+1),
		}, &r); err != nil {
			t.Fatalf("fanout active child #%d failed: %v", i+1, err)
		}
		spawnedIDs = append(spawnedIDs, r.Session.ID)
	}
	var overCap protocol.PeerSpawnResult
	if overCapErr := peerFan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
		Title:   "ActiveChild-7-OverCap",
		Prompt:  "should be rejected by active slot cap",
	}, &overCap); !protocol.IsErrorCode(overCapErr, protocol.ErrPeerRateLimited) {
		t.Fatalf("expected ErrPeerRateLimited on 7th active child (cap=6), got %v", overCapErr)
	}
	// Release active children so their slots free up; subsequent spawn MUST succeed.
	drvCodex.SetHoldNewTurns(false)
	for _, cid := range spawnedIDs {
		if h := drvCodex.HandleForSession(cid); h != nil {
			h.ReleaseAllTurns()
		}
	}
	waitForCondition(t, 5*time.Second, "active children complete and release slots", func() bool {
		for _, cid := range spawnedIDs {
			if srv.Orchestrator().IsSessionRunning(cid) {
				return false
			}
		}
		return true
	})
	var afterRelease protocol.PeerSpawnResult
	if err := peerFan.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
		Title:   "ActiveChild-AfterRelease",
		Prompt:  "slot freed",
	}, &afterRelease); err != nil {
		t.Fatalf("spawn after active children completed should succeed, got %v", err)
	}
}

// -----------------------------------------------------------------------------
// 11. Solo-Session Turn 1 <skein_peer_tools> Injection (Once-Only, Policy-Aware)
// -----------------------------------------------------------------------------

func TestPeerSoloToolsHintFirstTurnAndDelta(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "solo-tools"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var solo protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Solo Agent", Harness: protocol.HarnessCodex,
	}, &solo); err != nil {
		t.Fatalf("create solo: %v", err)
	}
	hSolo := drv.HandleForSession(solo.ID)

	// 1. Under policy=off or ambient=off, solo Turn 1 MUST NOT inject anything and MUST NOT consume the one-shot flag.
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyOff),
	}, &polRes); err != nil {
		t.Fatalf("set policy=off: %v", err)
	}
	if xml := srv.PeerPresence().BuildAmbientPreamble(ctx, solo.ID, proj.ID, 400); xml != "" {
		t.Fatalf("expected empty preamble under policy=off, got %q", xml)
	}
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyAutoCollaborate), Ambient: ptrAmbient(protocol.PeerAmbientOff),
	}, &polRes); err != nil {
		t.Fatalf("set ambient=off: %v", err)
	}
	if xml := srv.PeerPresence().BuildAmbientPreamble(ctx, solo.ID, proj.ID, 400); xml != "" {
		t.Fatalf("expected empty preamble under ambient=off, got %q", xml)
	}

	// 2. Re-enable auto_collaborate + delta: Solo Turn 1 MUST inject <skein_peer_tools policy="auto_collaborate">!
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyAutoCollaborate), Ambient: ptrAmbient(protocol.PeerAmbientDelta),
	}, &polRes); err != nil {
		t.Fatalf("set auto_collaborate + delta: %v", err)
	}
	var t1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: solo.ID, Prompt: "Plan the architecture"},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, solo.ID, t1.TurnID)

	reqs := hSolo.TurnRequests()
	if len(reqs) != 1 || len(reqs[0].Attachments) != 1 || reqs[0].Attachments[0].Kind != "peer_awareness" {
		t.Fatalf("expected 1 peer_awareness attachment on solo Turn 1, got %+v", reqs)
	}
	toolsAtt := reqs[0].Attachments[0].Content
	for _, want := range []string{
		`<skein_peer_tools policy="auto_collaborate">`,
		"skeind peer harnesses",
		"skeind peer spawn",
		"</skein_peer_tools>",
	} {
		if !strings.Contains(toolsAtt, want) {
			t.Fatalf("solo Turn 1 peer_awareness missing %q:\n%s", want, toolsAtt)
		}
	}
	if strings.Contains(toolsAtt, "<skein_workspace_peers") {
		t.Fatalf("solo session should not emit empty <skein_workspace_peers>:\n%s", toolsAtt)
	}

	// 3. Turn 2 on same solo session (still no siblings): MUST inject ZERO peer_awareness!
	var t2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: solo.ID, Prompt: "Refine details"},
	}, &t2); err != nil {
		t.Fatalf("turn.start #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, solo.ID, t2.TurnID)

	reqs = hSolo.TurnRequests()
	if len(reqs) != 2 || len(reqs[1].Attachments) != 0 {
		t.Fatalf("expected ZERO attachments on solo Turn 2, got %+v", reqs[1].Attachments)
	}

	// 4. Verify ambient_read solo session receives read-only <skein_peer_tools> (NO spawn/send).
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyAmbientRead), Ambient: ptrAmbient(protocol.PeerAmbientDelta),
	}, &polRes); err != nil {
		t.Fatalf("set ambient_read: %v", err)
	}
	var readOnlySess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "ReadOnly Solo", Harness: protocol.HarnessCodex,
	}, &readOnlySess); err != nil {
		t.Fatalf("create readOnlySess: %v", err)
	}
	roXML := srv.PeerPresence().BuildAmbientPreamble(ctx, readOnlySess.ID, proj.ID, 400)
	toolsEnd := strings.Index(roXML, "</skein_peer_tools>")
	if toolsEnd < 0 {
		t.Fatalf("missing </skein_peer_tools> in ambient_read preamble:\n%s", roXML)
	}
	roToolsBlock := roXML[:toolsEnd+len("</skein_peer_tools>")]
	if !strings.Contains(roToolsBlock, `<skein_peer_tools policy="ambient_read">`) ||
		!strings.Contains(roToolsBlock, "skeind peer harnesses") ||
		strings.Contains(roToolsBlock, "skeind peer spawn") ||
		strings.Contains(roToolsBlock, "skeind peer send") {
		t.Fatalf("unexpected ambient_read tools hint XML:\n%s", roToolsBlock)
	}
}

// -----------------------------------------------------------------------------
// 12. SKEIN_BIN + PATH Prepending, Policy-Aware Ambient Hints & Cursor Refresh,
//     and Two-Way <skein_peer_message> Branch Provenance + <reply_hint>
// -----------------------------------------------------------------------------

func TestPeerAuthBuildSessionEnvSkeindBinAndPath(t *testing.T) {
	homeDir := t.TempDir()
	mgr := daemon.NewPeerAuthManager(homeDir, func() (string, string) {
		return "http://127.0.0.1:18971", "ws://127.0.0.1:18971/ws"
	})

	// 1. Default go test executable (not skeind / skeind.exe) MUST NOT pollute SKEIN_BIN or PATH.
	t.Run("non_skeind_default_test_binary_no_pollution", func(t *testing.T) {
		env := mgr.BuildSessionEnv("sess-test-bin", "proj-1")
		if env == nil {
			t.Fatal("expected non-nil session env")
		}
		if _, ok := env["SKEIN_BIN"]; ok {
			t.Fatalf("expected no SKEIN_BIN for go test binary, got %q", env["SKEIN_BIN"])
		}
		if _, ok := env["PATH"]; ok {
			t.Fatalf("expected no PATH override for go test binary, got %q", env["PATH"])
		}
	})

	// 2. Explicit non-skeind binary path MUST NOT set SKEIN_BIN or PATH.
	t.Run("non_skeind_custom_binary_no_pollution", func(t *testing.T) {
		mgr.SetExePathFnForTest(func() (string, error) {
			return filepath.Join(t.TempDir(), "daemon.test.exe"), nil
		})
		t.Cleanup(func() { mgr.SetExePathFnForTest(nil) })

		env := mgr.BuildSessionEnv("sess-other-bin", "proj-1")
		if _, ok := env["SKEIN_BIN"]; ok {
			t.Fatalf("expected no SKEIN_BIN for non-skeind binary, got %q", env["SKEIN_BIN"])
		}
		if _, ok := env["PATH"]; ok {
			t.Fatalf("expected no PATH override for non-skeind binary, got %q", env["PATH"])
		}
	})

	// 3. Running as skeind or skeind.exe sets SKEIN_BIN and prepends executable dir to PATH.
	for _, binName := range []string{"skeind", "skeind.exe", "SKEIND.EXE"} {
		t.Run("prepends_path_for_"+binName, func(t *testing.T) {
			binDir := filepath.Join(t.TempDir(), "skein-bin")
			exePath := filepath.Join(binDir, binName)
			existingDir := filepath.Join(t.TempDir(), "existing-tools")
			t.Setenv("PATH", existingDir)

			mgr.SetExePathFnForTest(func() (string, error) { return exePath, nil })
			t.Cleanup(func() { mgr.SetExePathFnForTest(nil) })

			env := mgr.BuildSessionEnv("sess-bin-"+strings.ToLower(binName), "proj-1")
			if env["SKEIN_BIN"] != exePath {
				t.Fatalf("SKEIN_BIN = %q, want %q", env["SKEIN_BIN"], exePath)
			}
			if env["SKEIND_BIN"] != exePath {
				t.Fatalf("SKEIND_BIN = %q, want %q", env["SKEIND_BIN"], exePath)
			}
			wantPath := filepath.Clean(binDir) + string(os.PathListSeparator) + existingDir
			if env["PATH"] != wantPath {
				t.Fatalf("PATH = %q, want %q", env["PATH"], wantPath)
			}
		})
	}

	// 4. Does not duplicate binDir if already present in PATH (including trailing slash / Windows case-insensitivity).
	t.Run("no_duplicate_path_entry", func(t *testing.T) {
		binDir := filepath.Join(t.TempDir(), "SkeinBin")
		exePath := filepath.Join(binDir, "skeind.exe")
		otherDir := filepath.Join(t.TempDir(), "other")
		entryInPath := binDir + string(filepath.Separator)
		if runtime.GOOS == "windows" {
			entryInPath = strings.ToLower(binDir) + string(filepath.Separator)
		}
		origPath := otherDir + string(os.PathListSeparator) + entryInPath
		t.Setenv("PATH", origPath)

		mgr.SetExePathFnForTest(func() (string, error) { return exePath, nil })
		t.Cleanup(func() { mgr.SetExePathFnForTest(nil) })

		env := mgr.BuildSessionEnv("sess-dedup", "proj-1")
		if env["SKEIN_BIN"] != exePath {
			t.Fatalf("SKEIN_BIN = %q, want %q", env["SKEIN_BIN"], exePath)
		}
		if env["PATH"] != origPath {
			t.Fatalf("expected PATH unchanged when dir already present: got %q, want %q", env["PATH"], origPath)
		}
	})

	// 5. Handles empty PATH cleanly without trailing separator.
	t.Run("empty_path", func(t *testing.T) {
		binDir := filepath.Join(t.TempDir(), "solo-bin")
		exePath := filepath.Join(binDir, "skeind")
		t.Setenv("PATH", "")

		mgr.SetExePathFnForTest(func() (string, error) { return exePath, nil })
		t.Cleanup(func() { mgr.SetExePathFnForTest(nil) })

		env := mgr.BuildSessionEnv("sess-empty-path", "proj-1")
		if env["PATH"] != filepath.Clean(binDir) {
			t.Fatalf("PATH = %q, want %q", env["PATH"], filepath.Clean(binDir))
		}
	})
}

func TestPeerAmbientPolicyHintCursorInvalidationAndBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "ambient-policy"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAmbientRead),
		Ambient:   ptrAmbient(protocol.PeerAmbientDelta),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set ambient_read: %v", err)
	}

	var sessA protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Solo-A", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// Solo session Turn 1 emits one-shot <skein_peer_tools> (no <skein_workspace_peers>),
	// and subsequent solo calls emit "" (zero token waste).
	firstSolo := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400)
	if !strings.Contains(firstSolo, `<skein_peer_tools policy="ambient_read">`) || strings.Contains(firstSolo, "<skein_workspace_peers") {
		t.Fatalf("expected one-shot tools hint without workspace peers for solo session, got %q", firstSolo)
	}
	if xml := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400); xml != "" {
		t.Fatalf("expected empty ambient XML for subsequent solo call, got %q", xml)
	}

	// Create sibling session -> while idle, ambient preamble emits "" (zero noise for non-working siblings).
	// Once sibling starts working (SessionRunning), ambient_read emits policy="ambient_read" and read-only hint.
	var sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Sibling-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	if idleXML := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400); idleXML != "" {
		t.Fatalf("expected empty ambient XML when sibling sessB is idle, got %q", idleXML)
	}

	hB := drv.HandleForSession(sessB.ID)
	hB.SetHoldTurns(true)
	var tbAmb daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "working on sibling B"},
	}, &tbAmb); err != nil {
		t.Fatalf("start turn on sessB: %v", err)
	}
	t.Cleanup(func() {
		hB.SetHoldTurns(false)
		hB.ReleaseAllTurns()
	})
	srv.PeerPresence().Sync(ctx)

	xmlRead := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400)
	for _, want := range []string{
		fmt.Sprintf(`<skein_workspace_peers project=%q mode="delta" policy="ambient_read">`, proj.ID),
		sessB.ID,
		`<collaboration_hint>Read-only awareness (ambient_read): inspect siblings (working or non-working) via ` + "`skeind peer list`" + `, ` + "`skeind peer read <id>`" + `, or ` + "`skeind peer diff <id>`" + `, or leave a silent note to a working sibling via ` + "`skeind peer send <id> \"<msg>\"`" + ` (wake disabled).</collaboration_hint>`,
		"</skein_workspace_peers>",
	} {
		if !strings.Contains(xmlRead, want) {
			t.Fatalf("ambient_read XML missing %q:\n%s", want, xmlRead)
		}
	}
	if len(xmlRead) > 400*4 {
		t.Fatalf("ambient_read XML exceeded maxBytes: len=%d", len(xmlRead))
	}

	// No state or policy change -> cursor holds and returns "".
	if repeat := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400); repeat != "" {
		t.Fatalf("expected empty delta when unchanged, got %q", repeat)
	}

	// Switch policy ambient_read -> ask_on_wake with NO sibling changes -> cursor MUST invalidate!
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAskOnWake),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set ask_on_wake: %v", err)
	}

	xmlAsk := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 400)
	wantWakeHint := `<collaboration_hint>Coordinate with working siblings via ` + "`skeind peer read <id>`" + `, ` + "`skeind peer diff <id>`" + `, ` + "`skeind peer send <id> \"<msg>\" --wake`" + `, or ` + "`skeind peer ask <id> \"<msg>\"`" + `. Non-working sessions are read-only (` + "`skeind peer list`" + ` / ` + "`read`" + ` / ` + "`diff`" + `).</collaboration_hint>`
	for _, want := range []string{
		fmt.Sprintf(`<skein_workspace_peers project=%q mode="delta" policy="ask_on_wake">`, proj.ID),
		wantWakeHint,
	} {
		if !strings.Contains(xmlAsk, want) {
			t.Fatalf("ask_on_wake XML missing %q:\n%s", want, xmlAsk)
		}
	}

	// Switch policy ask_on_wake -> auto_collaborate -> cursor invalidates again!
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set auto_collaborate: %v", err)
	}

	xmlAuto := srv.PeerPresence().BuildAmbientPreamble(ctx, sessA.ID, proj.ID, 160)
	if len(xmlAuto) == 0 || len(xmlAuto) > 160*4 {
		t.Fatalf("auto_collaborate XML length out of tight budget [1..640]: len=%d\n%s", len(xmlAuto), xmlAuto)
	}
	if !strings.Contains(xmlAuto, `policy="auto_collaborate"`) || !strings.Contains(xmlAuto, wantWakeHint) {
		t.Fatalf("auto_collaborate XML missing policy or hint:\n%s", xmlAuto)
	}
}

func TestPeerWakeMessageBranchProvenanceAndReplyHint(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "reply-hint-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	wtDir := filepath.Join(t.TempDir(), "wt-sender")
	var wt protocol.WorktreeInfo
	if err := adminCli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: proj.ID,
		Name:      "sender-wt",
		Branch:    "feat/sender-branch",
		Path:      wtDir,
	}, &wt); err != nil {
		t.Fatalf("worktree.create: %v", err)
	}

	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		Title:      "Sender Alpha",
		Harness:    protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Receiver Beta",
		Harness:   protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])

	// Hold an active working turn on sessB so peer.send --wake delivers to a working peer.
	hB.SetHoldTurns(true)
	var tb0 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "working on endpoint"},
	}, &tb0); err != nil {
		t.Fatalf("turn.start sessB: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var sendRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID,
		Kind:        protocol.PeerMsgQuestion,
		Body:        "Should endpoint return 201 or 200?",
		Artifacts:   []string{"internal/api/handler.go"},
		Wake:        true,
	}, &sendRes); err != nil {
		t.Fatalf("peer.send wake: %v", err)
	}
	if !sendRes.Queued {
		t.Fatalf("expected Queued=true on working sessB, got %+v", sendRes)
	}
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForCondition(t, 4*time.Second, "sessB dequeues peer turn", func() bool {
		return len(hB.TurnRequests()) == 2
	})

	gotPrompt := hB.TurnRequests()[1].Prompt
	wantPrompt := fmt.Sprintf(
		"<skein_peer_message id=%q from=%q from_title=%q from_harness=%q from_branch=%q kind=%q hop_depth=\"1\">\n"+
			"Should endpoint return 201 or 200?\n"+
			"<artifacts>internal/api/handler.go</artifacts>\n"+
			"<reply_hint>To reply to the sender, run: skeind peer send %s \"<your reply>\" --wake --kind answer --reply-to %s</reply_hint>\n"+
			"</skein_peer_message>",
		sendRes.Message.ID,
		sessA.ID,
		"Sender Alpha",
		string(protocol.HarnessCodex),
		"feat/sender-branch",
		string(protocol.PeerMsgQuestion),
		sessA.ID,
		sendRes.Message.ID,
	)
	if gotPrompt != wantPrompt {
		t.Fatalf("woken peer prompt schema mismatch:\n got:\n%s\n\nwant:\n%s", gotPrompt, wantPrompt)
	}
}

// -----------------------------------------------------------------------------
// 13. Working-Only Active Collaboration & Read-Only Non-Working Sessions
// -----------------------------------------------------------------------------

func TestPeerWorkingOnlyCollaborationAndReadOnlyNonWorking(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	// Seed a pre-existing dirty file on the shared worktree BEFORE any session starts.
	if err := os.WriteFile(filepath.Join(repo, "preexisting_dirty.txt"), []byte("from earlier work\n"), 0o600); err != nil {
		t.Fatalf("write preexisting_dirty.txt: %v", err)
	}

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "working-only"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		SteerOnConflict: ptrBool(true),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	var sessWorkA, sessWorkB, sessIdle, sessErr, sessStopped protocol.Session
	for _, tc := range []struct {
		title string
		out   *protocol.Session
	}{
		{"Worker-A", &sessWorkA},
		{"Worker-B", &sessWorkB},
		{"Finished-Idle", &sessIdle},
		{"Errored-Task", &sessErr},
		{"Stopped-Task", &sessStopped},
	} {
		if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: proj.ID, Title: tc.title, Harness: protocol.HarnessCodex,
		}, tc.out); err != nil {
			t.Fatalf("create %s: %v", tc.title, err)
		}
	}

	hA := drv.HandleForSession(sessWorkA.ID)
	hB := drv.HandleForSession(sessWorkB.ID)
	hIdle := drv.HandleForSession(sessIdle.ID)
	hErr := drv.HandleForSession(sessErr.ID)
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	peerIdle := dialLocalRPC(t, ctx, srv, hIdle.extraEnv["SKEIN_PEER_TOKEN"])

	// 1. Seed rich history on sessIdle (prompt + edited file + claim) then let it finish -> idle.
	var tIdle daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessIdle.ID, Prompt: "Document auth flow design"},
	}, &tIdle); err != nil {
		t.Fatalf("turn.start sessIdle: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessIdle.ID, tIdle.TurnID)
	if err := hIdle.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tIdle.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_idle_edit",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "shared/config.go"}},
		Status:     "done",
	}); err != nil {
		t.Fatalf("emit idle edit: %v", err)
	}
	var claimIdle protocol.PeerClaimResult
	if err := peerIdle.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
		Paths: []string{"shared/**"},
		Note:  "old claim from finished task",
	}, &claimIdle); err != nil {
		t.Fatalf("peer.claim sessIdle: %v", err)
	}

	// Put sessErr into error state and sessStopped into stopped state.
	if err := hErr.cfg.Sink.Emit(ctx, protocol.EventSessionError, "", protocol.SessionErrorPayload{
		Error: *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "synthetic failure", nil),
	}); err != nil {
		t.Fatalf("emit sessErr error: %v", err)
	}
	if err := srv.Orchestrator().CloseSession(sessStopped.ID); err != nil {
		t.Fatalf("CloseSession(sessStopped): %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// 2. Start ONLY sessWorkA on the shared worktree and have it edit shared/config.go.
	//    Verify:
	//    - Ambient preamble injects ONLY <skein_peer_tools> (ZERO <skein_workspace_peers> for non-working siblings!)
	//    - ZERO overlaps against idle/error/stopped sessions (even though sessIdle edited & claimed shared/config.go!)
	//    - ZERO SteerOnConflict notices delivered to sessWorkA!
	hA.SetHoldTurns(true)
	var tA1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessWorkA.ID, Prompt: "Update shared/config.go"},
	}, &tA1); err != nil {
		t.Fatalf("turn.start sessWorkA: %v", err)
	}
	t.Cleanup(func() {
		hA.SetHoldTurns(false)
		hB.SetHoldTurns(false)
		hA.ReleaseAllTurns()
		hB.ReleaseAllTurns()
	})
	srv.PeerPresence().Sync(ctx)

	reqsA := hA.TurnRequests()
	if len(reqsA) != 1 {
		t.Fatalf("expected 1 turn request on hA, got %d", len(reqsA))
	}
	for _, att := range reqsA[0].Attachments {
		if att.Kind == "peer_awareness" && strings.Contains(att.Content, "<skein_workspace_peers") {
			t.Fatalf("expected ZERO <skein_workspace_peers> when only non-working siblings exist, got:\n%s", att.Content)
		}
	}

	if err := hA.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tA1.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_a_edit",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "shared/config.go"}},
		Status:     "running",
	}); err != nil {
		t.Fatalf("emit workA edit: %v", err)
	}
	// Also simulate shared-worktree fan-out EventDiffUpdated (TurnID="") with pre-existing dirty files.
	if err := hIdle.cfg.Sink.Emit(ctx, protocol.EventDiffUpdated, "", protocol.DiffUpdatedPayload{
		WorktreeID: sessIdle.WorktreeID,
		Files: []protocol.DiffFileStat{
			{Path: "preexisting_dirty.txt", Status: "M", Additions: 1},
			{Path: "shared/config.go", Status: "M", Additions: 2},
		},
	}); err != nil {
		t.Fatalf("emit fanout diff: %v", err)
	}
	srv.PeerPresence().Sync(ctx)
	time.Sleep(120 * time.Millisecond)

	var listSolo protocol.PeerListResult
	if err := peerA.Call(ctx, protocol.MethodPeerList, protocol.PeerListParams{}, &listSolo); err != nil {
		t.Fatalf("peer.list solo working: %v", err)
	}
	if len(listSolo.Peers) < 4 {
		t.Fatalf("expected non-working siblings still discoverable in peer.list, got %+v", listSolo.Peers)
	}
	if len(listSolo.Overlaps) != 0 {
		t.Fatalf("expected 0 overlaps against non-working sessions, got %+v", listSolo.Overlaps)
	}
	if got := len(hA.SteerRequests()); got != 0 {
		t.Fatalf("expected 0 conflict steers when no other session is working, got %d (%+v)", got, hA.SteerRequests())
	}

	// 3. Working session A CAN read non-working sessions via peer.digest (read) and peer.diff!
	var digIdle protocol.PeerDigestResult
	if err := peerA.Call(ctx, protocol.MethodPeerDigest, protocol.PeerDigestParams{
		TargetSessionID: sessIdle.ID,
		Mode:            "full",
	}, &digIdle); err != nil {
		t.Fatalf("expected peer.digest on idle session to succeed, got %v", err)
	}
	if !strings.Contains(digIdle.DigestText, "Document auth flow design") {
		t.Fatalf("expected idle session digest content readable, got %+v", digIdle)
	}
	if !slices.Contains(digIdle.TouchedFiles, "shared/config.go") {
		t.Fatalf("expected idle session historical touched file preserved for reading, got %+v", digIdle.TouchedFiles)
	}
	var diffIdle protocol.PeerDiffResult
	if err := peerA.Call(ctx, protocol.MethodPeerDiff, protocol.PeerDiffParams{
		TargetSessionID: sessIdle.ID,
	}, &diffIdle); err != nil {
		t.Fatalf("expected peer.diff on idle session to succeed, got %v", err)
	}

	// 4. Active collaboration (peer.send silent / --wake / --steer) targeting non-working sessions
	//    (idle, error, stopped) MUST be rejected with ERR_PEER_TARGET_NOT_WORKING and NEVER wake them!
	idleTurnsBefore := len(hIdle.TurnRequests())
	for _, tc := range []struct {
		name   string
		target string
		wake   bool
		steer  bool
	}{
		{"idle_silent", sessIdle.ID, false, false},
		{"idle_wake", sessIdle.ID, true, false},
		{"idle_steer", sessIdle.ID, true, true},
		{"error_wake", sessErr.ID, true, false},
		{"stopped_wake", sessStopped.ID, true, false},
	} {
		var sr protocol.PeerSendResult
		err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
			ToSessionID: tc.target,
			Kind:        protocol.PeerMsgQuestion,
			Body:        "should not disturb " + tc.name,
			Wake:        tc.wake,
			Steer:       tc.steer,
		}, &sr)
		if !protocol.IsErrorCode(err, protocol.ErrPeerTargetNotWorking) {
			t.Fatalf("%s: expected ERR_PEER_TARGET_NOT_WORKING, got res=%+v err=%v", tc.name, sr, err)
		}
	}
	if len(hIdle.TurnRequests()) != idleTurnsBefore {
		t.Fatalf("idle session must NEVER be woken; turns grew from %d to %d", idleTurnsBefore, len(hIdle.TurnRequests()))
	}

	// 5. Start sessWorkB on the SAME shared worktree editing a DIFFERENT file (other/feature.go):
	//    MUST still produce 0 overlaps and 0 conflict steers despite preexisting_dirty.txt!
	hB.SetHoldTurns(true)
	var tB1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessWorkB.ID, Prompt: "Edit other/feature.go"},
	}, &tB1); err != nil {
		t.Fatalf("turn.start sessWorkB: %v", err)
	}
	if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tB1.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_b_other",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "other/feature.go"}},
		Status:     "running",
	}); err != nil {
		t.Fatalf("emit workB other edit: %v", err)
	}
	// Emit worktree diff for both preexisting + A's + B's files -> B must NOT falsely overlap A!
	if err := hB.cfg.Sink.Emit(ctx, protocol.EventDiffUpdated, tB1.TurnID, protocol.DiffUpdatedPayload{
		WorktreeID: sessWorkB.WorktreeID,
		Files: []protocol.DiffFileStat{
			{Path: "other/feature.go", Status: "M", Additions: 1},
			{Path: "preexisting_dirty.txt", Status: "M", Additions: 1},
			{Path: "shared/config.go", Status: "M", Additions: 2},
		},
	}); err != nil {
		t.Fatalf("emit workB diff: %v", err)
	}
	srv.PeerPresence().Sync(ctx)
	time.Sleep(120 * time.Millisecond)

	if ovs := srv.PeerPresence().OverlapsForProject(proj.ID); len(ovs) != 0 {
		t.Fatalf("expected 0 overlaps when working A and B edit different files on shared worktree, got %+v", ovs)
	}
	if len(hA.SteerRequests()) != 0 || len(hB.SteerRequests()) != 0 {
		t.Fatalf("expected 0 steers when A and B edit disjoint files, got A=%d B=%d", len(hA.SteerRequests()), len(hB.SteerRequests()))
	}

	// 6. Now have working sessWorkB edit the SAME file (shared/config.go) -> REAL overlap + 1 steer!
	if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tB1.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_b_same",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "shared/config.go"}},
		Status:     "running",
	}); err != nil {
		t.Fatalf("emit workB same edit: %v", err)
	}
	srv.PeerPresence().Sync(ctx)
	waitForCondition(t, 4*time.Second, "working overlap steer delivered to sessWorkA", func() bool {
		return len(hA.SteerRequests()) == 1
	})
	if !strings.Contains(hA.SteerRequests()[0].Instruction, sessWorkB.ID) ||
		strings.Contains(hA.SteerRequests()[0].Instruction, sessIdle.ID) {
		t.Fatalf("conflict steer must cite ONLY working sessWorkB (never sessIdle), got %q", hA.SteerRequests()[0].Instruction)
	}

	// 7. Put sessWorkB into waiting_approval -> overlap MUST immediately clear AND peer.send to B MUST fail!
	aprCtx, cancelApr := context.WithCancel(ctx)
	aprDone := make(chan struct{})
	go func() {
		defer close(aprDone)
		_, _ = srv.Orchestrator().Approvals().RequestApproval(aprCtx, protocol.ApprovalRequest{
			SessionID: sessWorkB.ID,
			TurnID:    tB1.TurnID,
			Kind:      protocol.ApprovalCommand,
			Command:   "rm -rf /tmp/probe",
			Options:   []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		})
	}()
	waitForCondition(t, 4*time.Second, "sessWorkB enters waiting_approval and clears overlaps", func() bool {
		srv.PeerPresence().Sync(ctx)
		return !srv.Orchestrator().IsSessionWorking(sessWorkB.ID) && len(srv.PeerPresence().OverlapsForProject(proj.ID)) == 0
	})
	var srWaitApr protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessWorkB.ID,
		Body:        "blocked while waiting approval",
		Wake:        true,
	}, &srWaitApr); !protocol.IsErrorCode(err, protocol.ErrPeerTargetNotWorking) {
		t.Fatalf("expected ERR_PEER_TARGET_NOT_WORKING for waiting_approval target, got res=%+v err=%v", srWaitApr, err)
	}
	// Resolve sessWorkB's approval -> resumes working!
	var pendingB []protocol.ApprovalRequest
	if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessWorkB.ID}, &pendingB); err != nil || len(pendingB) != 1 {
		t.Fatalf("expected 1 pending approval on sessWorkB, got %+v err=%v", pendingB, err)
	}
	var decB protocol.ApprovalResolution
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pendingB[0].ApprovalID,
		SessionID:  sessWorkB.ID,
		Decision:   protocol.DecisionApproveOnce,
	}, &decB); err != nil {
		t.Fatalf("approve sessWorkB: %v", err)
	}
	cancelApr()
	<-aprDone
	waitForCondition(t, 4*time.Second, "sessWorkB resumes working", func() bool {
		srv.PeerPresence().Sync(ctx)
		return srv.Orchestrator().IsSessionWorking(sessWorkB.ID)
	})

	// 8. ask_on_wake race safety: target sessWorkB is working when peer.send --wake starts,
	//    then finishes (-> idle) while user approval is pending -> approving MUST NOT cold-wake B!
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAskOnWake),
	}, &polRes); err != nil {
		t.Fatalf("set ask_on_wake: %v", err)
	}
	raceErrCh := make(chan error, 1)
	go func() {
		var r protocol.PeerSendResult
		raceErrCh <- peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
			ToSessionID: sessWorkB.ID,
			Body:        "race test after B finishes",
			Wake:        true,
		}, &r)
	}()
	var pendingA []protocol.ApprovalRequest
	waitForCondition(t, 4*time.Second, "pending peer_wake approval on caller sessWorkA", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessWorkA.ID}, &pendingA); err != nil {
			return false
		}
		return len(pendingA) == 1 && pendingA[0].Boundary == protocol.BoundaryPeerWake
	})
	// Finish sessWorkB BEFORE user clicks Approve!
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessWorkB.ID, tB1.TurnID)
	turnsBBeforeApprove := len(hB.TurnRequests())

	var decA protocol.ApprovalResolution
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pendingA[0].ApprovalID,
		SessionID:  sessWorkA.ID,
		Decision:   protocol.DecisionApproveOnce,
	}, &decA); err != nil {
		t.Fatalf("approve peer_wake on A: %v", err)
	}
	if err := <-raceErrCh; !protocol.IsErrorCode(err, protocol.ErrPeerTargetNotWorking) {
		t.Fatalf("expected ERR_PEER_TARGET_NOT_WORKING when target finished during approval wait, got %v", err)
	}
	if len(hB.TurnRequests()) != turnsBBeforeApprove {
		t.Fatalf("sessWorkB must NOT be cold-woken after finishing during approval wait: got %d turns, want %d",
			len(hB.TurnRequests()), turnsBBeforeApprove)
	}
	srv.PeerPresence().Sync(ctx)
	if ovs := srv.PeerPresence().OverlapsForProject(proj.ID); len(ovs) != 0 {
		t.Fatalf("expected 0 overlaps after sessWorkB finished, got %+v", ovs)
	}
}

func TestPeerMessageDeliveredSeqPersistedOnSendAndSpawn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	drv.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"low", "medium", "high"}, Default: true},
	})
	autoPol := protocol.DefaultPeerPolicy()
	autoPol.Policy = protocol.PeerPolicyAutoCollaborate
	autoPol.WakeCooldownSec = 0

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		PeerPolicy:         &autoPol,
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "delivered-seq-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Worker-A", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Worker-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])

	// Hold an active turn on sessB so direct peer.send succeeds.
	hB.SetHoldTurns(true)
	t.Cleanup(func() {
		hB.SetHoldTurns(false)
		hB.ReleaseAllTurns()
	})
	var tb daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "working"},
	}, &tb); err != nil {
		t.Fatalf("turn.start sessB: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// 1. SendPeerMessage persists DeliveredSeq in SQLite (GetPeerMessage + ListPeerMessages).
	var sendRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID,
		Kind:        protocol.PeerMsgInfo,
		Body:        "sync contract update",
	}, &sendRes); err != nil {
		t.Fatalf("peer.send: %v", err)
	}
	if sendRes.Message.DeliveredSeq == 0 {
		t.Fatalf("expected non-zero DeliveredSeq on PeerSendResult, got %+v", sendRes.Message)
	}

	gotSend, ok, err := srv.Store().GetPeerMessage(ctx, sendRes.Message.ID)
	if err != nil || !ok {
		t.Fatalf("GetPeerMessage(send): ok=%v err=%v", ok, err)
	}
	if gotSend.DeliveredSeq != sendRes.Message.DeliveredSeq {
		t.Fatalf("GetPeerMessage(send).DeliveredSeq = %d, want %d", gotSend.DeliveredSeq, sendRes.Message.DeliveredSeq)
	}

	var listB protocol.PeerMessagesResult
	if err := adminCli.Call(ctx, protocol.MethodPeerMessages, protocol.PeerMessagesParams{
		ProjectID: proj.ID,
		SessionID: sessB.ID,
	}, &listB); err != nil {
		t.Fatalf("peer.messages(sessB): %v", err)
	}
	foundSend := false
	for _, m := range listB.Messages {
		if m.ID == sendRes.Message.ID {
			foundSend = true
			if m.DeliveredSeq != sendRes.Message.DeliveredSeq {
				t.Fatalf("ListPeerMessages(sessB) DeliveredSeq = %d, want %d", m.DeliveredSeq, sendRes.Message.DeliveredSeq)
			}
		}
	}
	if !foundSend {
		t.Fatalf("expected send message %q in ListPeerMessages(sessB): %+v", sendRes.Message.ID, listB.Messages)
	}

	// 2. SpawnPeerSession persists DeliveredSeq in SQLite (GetPeerMessage + ListPeerMessages).
	var spawnRes protocol.PeerSpawnResult
	if err := peerA.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
		Prompt:  "verify child delivered_seq persistence",
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn: %v", err)
	}
	if spawnRes.DeliveredSeq == 0 || spawnRes.Message == nil || spawnRes.Message.DeliveredSeq != spawnRes.DeliveredSeq {
		t.Fatalf("unexpected spawn DeliveredSeq metadata: res=%+v msg=%+v", spawnRes, spawnRes.Message)
	}

	gotSpawn, ok, err := srv.Store().GetPeerMessage(ctx, spawnRes.Message.ID)
	if err != nil || !ok {
		t.Fatalf("GetPeerMessage(spawn): ok=%v err=%v", ok, err)
	}
	if gotSpawn.DeliveredSeq != spawnRes.DeliveredSeq {
		t.Fatalf("GetPeerMessage(spawn).DeliveredSeq = %d, want %d", gotSpawn.DeliveredSeq, spawnRes.DeliveredSeq)
	}

	var listChild protocol.PeerMessagesResult
	if err := adminCli.Call(ctx, protocol.MethodPeerMessages, protocol.PeerMessagesParams{
		ProjectID: proj.ID,
		SessionID: spawnRes.Session.ID,
	}, &listChild); err != nil {
		t.Fatalf("peer.messages(child): %v", err)
	}
	foundSpawn := false
	for _, m := range listChild.Messages {
		if m.ID == spawnRes.Message.ID {
			foundSpawn = true
			if m.DeliveredSeq != spawnRes.DeliveredSeq {
				t.Fatalf("ListPeerMessages(child) DeliveredSeq = %d, want %d", m.DeliveredSeq, spawnRes.DeliveredSeq)
			}
		}
	}
	if !foundSpawn {
		t.Fatalf("expected spawn message %q in ListPeerMessages(child): %+v", spawnRes.Message.ID, listChild.Messages)
	}
}

// -----------------------------------------------------------------------------
// 14. Regression: Windows /C:/... & file:///C:/... Path Normalization + Dedup
// -----------------------------------------------------------------------------

func TestPeerWindowsLeadingSlashAndFileURIPathNormalization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Part A: Cross-platform explicit Windows drive-letter & Unix path normalization via PeerPresenceTracker.
	t.Run("cross_platform_windows_and_unix_paths", func(t *testing.T) {
		st := openTestStore(t)
		hub := daemon.NewEventHub(256)
		tracker := daemon.NewPeerPresenceTracker(ctx, daemon.PeerPresenceConfig{
			Store: st,
			Hub:   hub,
		})
		t.Cleanup(tracker.Close)

		const winRoot = `C:\Users\dev\skein`
		proj := protocol.Project{ID: "proj_win_norm", HostID: "local", Name: "skein", RootPath: winRoot}
		if err := st.UpsertProject(ctx, proj); err != nil {
			t.Fatalf("UpsertProject: %v", err)
		}
		sess := protocol.Session{
			ID:        "sess_win_norm",
			ProjectID: proj.ID,
			HostID:    "local",
			Title:     "WinNorm",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionRunning,
			SourceContext: &protocol.SessionSourceContext{
				WorktreePath: winRoot,
				RepoRoot:     winRoot,
			},
		}
		if err := st.CreateSession(ctx, sess); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
		createdEnv, err := st.AppendEvent(ctx, sess.ID, "", protocol.EventSessionCreated, sess)
		if err != nil {
			t.Fatalf("append session.created: %v", err)
		}
		hub.Publish(createdEnv)

		turnEnv, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "t1", Prompt: "normalize windows paths",
		})
		if err != nil {
			t.Fatalf("append turn.started: %v", err)
		}
		hub.Publish(turnEnv)

		tcEnv, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "tc_win_1",
			Name:       "edit_file",
			Kind:       "edit",
			Status:     "running",
			Locations: []protocol.FileLocation{
				{Path: `C:\Users\dev\skein\pkg\SharedCase.go`},
				{Path: `/C:/Users/dev/skein/pkg/SharedCase.go`},
				{Path: `/c:\users\dev\skein\pkg\SharedCase.go`},
				{Path: `file:///C:/Users/dev/skein/pkg/SharedCase.go`},
				{Path: `C:\Users\dev\.gemini\plan.md`},
				{Path: `/C:/Users/dev/.gemini/plan.md`},
				{Path: `c:\Users\dev\.gemini\plan.md`},
				{Path: `/tmp/unix_file.go`},
			},
		})
		if err != nil {
			t.Fatalf("append tool_call.started: %v", err)
		}
		hub.Publish(tcEnv)
		tracker.Sync(ctx)

		pres, ok := tracker.GetSessionPresence(sess.ID)
		if !ok {
			t.Fatal("expected session presence tracked")
		}
		want := []string{
			"/tmp/unix_file.go",
			"C:/Users/dev/.gemini/plan.md",
			"pkg/SharedCase.go",
		}
		if !slices.Equal(pres.TouchedFiles, want) {
			t.Fatalf("TouchedFiles = %v, want %v", pres.TouchedFiles, want)
		}
	})

	// Part B: End-to-end overlap & SteerOnConflict deduplication across native, /C:/..., and file:///... paths.
	t.Run("end_to_end_single_overlap_and_single_steer", func(t *testing.T) {
		drv := newPeerTestDriver(protocol.HarnessCodex, true)
		srv, _ := startTestServer(t, daemon.Config{
			Drivers:            []adapter.Driver{drv},
			SkipCatalogPrewarm: true,
		})
		adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
		repo := initGitRepo(t)

		var proj daemon.ProjectOpenResult
		if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "win-path-e2e"}, &proj); err != nil {
			t.Fatalf("project.open: %v", err)
		}
		var polRes protocol.PeerPolicySetResult
		if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
			ProjectID:       proj.ID,
			Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
			SteerOnConflict: ptrBool(true),
		}, &polRes); err != nil {
			t.Fatalf("peer.policy_set: %v", err)
		}

		var sessA, sessB protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: proj.ID, Title: "Editor-A", Harness: protocol.HarnessCodex,
		}, &sessA); err != nil {
			t.Fatalf("create sessA: %v", err)
		}
		if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: proj.ID, Title: "Editor-B", Harness: protocol.HarnessCodex,
		}, &sessB); err != nil {
			t.Fatalf("create sessB: %v", err)
		}

		hA := drv.HandleForSession(sessA.ID)
		hB := drv.HandleForSession(sessB.ID)
		hA.SetHoldTurns(true)
		hB.SetHoldTurns(true)
		t.Cleanup(func() {
			hA.SetHoldTurns(false)
			hB.SetHoldTurns(false)
			hA.ReleaseAllTurns()
			hB.ReleaseAllTurns()
		})

		var tA, tB daemon.StartTurnRPCResult
		if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
			StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "edit shared.go in A"},
		}, &tA); err != nil {
			t.Fatalf("turn.start A: %v", err)
		}
		if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
			StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "edit shared.go in B"},
		}, &tB); err != nil {
			t.Fatalf("turn.start B: %v", err)
		}
		srv.PeerPresence().Sync(ctx)

		nativePath := filepath.Join(repo, "pkg", "shared.go")
		slashPath := filepath.ToSlash(nativePath)
		leadingSlashPath := slashPath
		if !strings.HasPrefix(leadingSlashPath, "/") {
			leadingSlashPath = "/" + leadingSlashPath
		}
		fileURIPath := "file:///" + strings.TrimPrefix(slashPath, "/")

		// Session A edits via native path AND /C:/... variant.
		if err := hA.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tA.TurnID, protocol.ToolCallPayload{
			ToolCallID: "tc_a_win",
			Name:       "edit_file",
			Kind:       "edit",
			Status:     "running",
			Locations: []protocol.FileLocation{
				{Path: nativePath},
				{Path: leadingSlashPath},
			},
		}); err != nil {
			t.Fatalf("emit A edit: %v", err)
		}
		// Session B edits via /C:/... AND file:///C:/... variants.
		if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tB.TurnID, protocol.ToolCallPayload{
			ToolCallID: "tc_b_win",
			Name:       "edit_file",
			Kind:       "edit",
			Status:     "running",
			Locations: []protocol.FileLocation{
				{Path: leadingSlashPath},
				{Path: fileURIPath},
			},
		}); err != nil {
			t.Fatalf("emit B edit: %v", err)
		}
		srv.PeerPresence().Sync(ctx)

		presA, okA := srv.PeerPresence().GetSessionPresence(sessA.ID)
		presB, okB := srv.PeerPresence().GetSessionPresence(sessB.ID)
		if !okA || !okB {
			t.Fatalf("expected both session presences tracked: okA=%v okB=%v", okA, okB)
		}
		wantFiles := []string{"pkg/shared.go"}
		if !slices.Equal(presA.TouchedFiles, wantFiles) || !slices.Equal(presB.TouchedFiles, wantFiles) {
			t.Fatalf("expected single normalized pkg/shared.go in both peers; got A=%v B=%v", presA.TouchedFiles, presB.TouchedFiles)
		}

		ovs := srv.PeerPresence().OverlapsForProject(proj.ID)
		if len(ovs) != 1 || ovs[0].FilePath != "pkg/shared.go" {
			t.Fatalf("expected exactly 1 overlap on pkg/shared.go, got %+v", ovs)
		}

		waitForCondition(t, 4*time.Second, "both peers receive conflict steer", func() bool {
			return len(hA.SteerRequests()) >= 1 && len(hB.SteerRequests()) >= 1
		})
		// Emit another variant edit to confirm zero duplicate conflict steers.
		if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallUpdated, tB.TurnID, protocol.ToolCallUpdatePayload{
			ToolCallID: "tc_b_win",
			Status:     "done",
			Additions:  3,
			Locations:  []protocol.FileLocation{{Path: nativePath}},
		}); err != nil {
			t.Fatalf("emit B update: %v", err)
		}
		srv.PeerPresence().Sync(ctx)

		if len(hA.SteerRequests()) != 1 || len(hB.SteerRequests()) != 1 {
			t.Fatalf("expected exactly 1 [skein peer overlap] steer per peer, got A=%d B=%d",
				len(hA.SteerRequests()), len(hB.SteerRequests()))
		}
		if !strings.Contains(hA.SteerRequests()[0].Instruction, "[skein peer overlap] pkg/shared.go") {
			t.Fatalf("unexpected steer instruction on A: %q", hA.SteerRequests()[0].Instruction)
		}
	})
}

// -----------------------------------------------------------------------------
// 15. Regression: Fair Multi-Peer Budget Allocation under Default token_cap=400
// -----------------------------------------------------------------------------

func TestPeerAmbientMultiPeerFairBudgetAllocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "fair-budget"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
		Ambient:   ptrAmbient(protocol.PeerAmbientDelta),
		TokenCap:  ptrInt(protocol.PeerDefaultTokenCap), // 400 tokens = 1600 bytes
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	var selfSess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "主调度会话", Harness: protocol.HarnessCodex,
	}, &selfSess); err != nil {
		t.Fatalf("create selfSess: %v", err)
	}
	// Consume the one-shot <skein_peer_tools> preamble first so subsequent BuildAmbientPreamble
	// returns the pure <skein_workspace_peers> block bounded by token_cap=400 (1600 bytes).
	_ = srv.PeerPresence().BuildAmbientPreamble(ctx, selfSess.ID, proj.ID, protocol.PeerDefaultTokenCap)

	longFiles := []string{
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SettingsModelRolesSection.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/state/SkeinAppViewModel.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ActivitySummaryCard.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/TimelineLiveStatusBar.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/TurnMetricsBadge.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SkeinAppScaffold.kt",
		"apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/ArtifactsPane.kt",
		"apps/desktop/internal/gui/settings_roles.go",
		"apps/desktop/internal/gui/timeline_live_status.go",
		"internal/daemon/peer_presence.go",
		"internal/daemon/orchestrator.go",
	}

	specs := []struct {
		title  string
		intent string
	}{
		{"移动端模型角色设置页面重构任务", "正在重构移动端模型角色配置页并补齐双语词条与端到端同步门禁验证"},
		{"桌面端侧边栏多会话协同卡片优化", "正在修复桌面端多会话协同状态投影以及文件冲突提醒展示层级问题"},
		{"守护进程共享工作树差异基线修复", "正在排查共享工作树后台差异刷新顺序与子代理文件修改归属漏报问题"},
		{"跨端协议与移动端契约生成器对齐", "正在更新跨端设计令牌并校验桌面与移动端单测与对比度门禁全绿"},
	}

	siblings := make([]protocol.Session, len(specs))
	for i, sp := range specs {
		if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: proj.ID, Title: sp.title, Harness: protocol.HarnessCodex,
		}, &siblings[i]); err != nil {
			t.Fatalf("create sibling %d: %v", i, err)
		}
		h := drv.HandleForSession(siblings[i].ID)
		h.SetHoldTurns(true)
		t.Cleanup(func() {
			h.SetHoldTurns(false)
			h.ReleaseAllTurns()
		})

		var tr daemon.StartTurnRPCResult
		if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
			StartTurnParams: protocol.StartTurnParams{SessionID: siblings[i].ID, Prompt: sp.intent},
		}, &tr); err != nil {
			t.Fatalf("turn.start sibling %d: %v", i, err)
		}
		// Give each sibling 12 distinct long Kotlin/Go touched files so we test realistic multi-peer
		// visibility without creating an artificial 12-file overlap storm on every file.
		locs := make([]protocol.FileLocation, len(longFiles))
		for j, fp := range longFiles {
			ext := filepath.Ext(fp)
			base := strings.TrimSuffix(fp, ext)
			locs[j] = protocol.FileLocation{Path: fmt.Sprintf("%sPeer%d%s", base, i+1, ext)}
		}
		if err := h.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tr.TurnID, protocol.ToolCallPayload{
			ToolCallID: fmt.Sprintf("tc_sib_%d", i),
			Name:       "edit_file",
			Kind:       "edit",
			Status:     "running",
			Locations:  locs,
		}); err != nil {
			t.Fatalf("emit sibling %d edits: %v", i, err)
		}
	}
	srv.PeerPresence().Sync(ctx)

	xml := srv.PeerPresence().BuildAmbientPreamble(ctx, selfSess.ID, proj.ID, protocol.PeerDefaultTokenCap)
	if xml == "" {
		t.Fatal("expected non-empty <skein_workspace_peers> XML for 4 working siblings")
	}
	if len(xml) > protocol.PeerDefaultTokenCap*4 {
		t.Fatalf("ambient XML exceeded default 1600-byte budget: len=%d\n%s", len(xml), xml)
	}
	if !strings.Contains(xml, `<peers count="4">`) {
		t.Fatalf("expected <peers count=\"4\">, got:\n%s", xml)
	}
	if strings.Contains(xml, "- ... (+") {
		t.Fatalf("expected ZERO truncated/hidden peers under default token_cap=400, got:\n%s", xml)
	}
	for i, sib := range siblings {
		if !strings.Contains(xml, sib.ID) {
			t.Fatalf("sibling #%d (%s) missing from ambient peers XML:\n%s", i, sib.ID, xml)
		}
	}
	if !strings.Contains(xml, "intent=") || !strings.Contains(xml, "files=[") {
		t.Fatalf("expected all 4 Chinese siblings to retain intent and compacted files summary, got:\n%s", xml)
	}

	// Also verify that even under a concurrent overlap storm across multiple files, <overlaps>
	// NEVER starves <peers> into hiding working siblings!
	for i, sib := range siblings {
		h := drv.HandleForSession(sib.ID)
		reqs := h.TurnRequests()
		overlapLocs := make([]protocol.FileLocation, 6)
		for j := 0; j < 6; j++ {
			overlapLocs[j] = protocol.FileLocation{Path: longFiles[j]}
		}
		if err := h.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, reqs[0].TurnID, protocol.ToolCallPayload{
			ToolCallID: fmt.Sprintf("tc_ov_%d", i),
			Name:       "edit_file",
			Kind:       "edit",
			Status:     "running",
			Locations:  overlapLocs,
		}); err != nil {
			t.Fatalf("emit overlap edits for sibling %d: %v", i, err)
		}
	}
	srv.PeerPresence().Sync(ctx)

	stormXML := srv.PeerPresence().BuildAmbientPreamble(ctx, selfSess.ID, proj.ID, protocol.PeerDefaultTokenCap)
	if len(stormXML) == 0 || len(stormXML) > protocol.PeerDefaultTokenCap*4 {
		t.Fatalf("storm ambient XML out of budget [1..1600]: len=%d\n%s", len(stormXML), stormXML)
	}
	if !strings.Contains(stormXML, "<overlaps") {
		t.Fatalf("expected <overlaps> section during overlap storm:\n%s", stormXML)
	}
	peersStart := strings.Index(stormXML, "<peers ")
	peersEnd := strings.Index(stormXML, "</peers>")
	if peersStart < 0 || peersEnd <= peersStart {
		t.Fatalf("missing <peers> section during overlap storm:\n%s", stormXML)
	}
	peersBlock := stormXML[peersStart:peersEnd]
	if strings.Contains(peersBlock, "- ... (+") {
		t.Fatalf("expected ZERO hidden peers even during overlap storm:\n%s", stormXML)
	}
	for i, sib := range siblings {
		if !strings.Contains(peersBlock, sib.ID) {
			t.Fatalf("sibling #%d (%s) starved from <peers> during overlap storm:\n%s", i, sib.ID, stormXML)
		}
	}
}

// -----------------------------------------------------------------------------
// 16. Regression: Shared-Worktree EventDiffUpdated Ordering & Clean Git Baseline
// -----------------------------------------------------------------------------

func TestPeerSharedWorktreeDiffOrderingAndCleanGitBaseline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t) // clean Git repository

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "shared-wt-order"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		SteerOnConflict: ptrBool(true),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	var sessA, sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Shared-A", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create sessA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Shared-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create sessB: %v", err)
	}
	if sessA.WorktreeID == "" || sessA.WorktreeID != sessB.WorktreeID {
		t.Fatalf("expected shared worktree ID, got A=%q B=%q", sessA.WorktreeID, sessB.WorktreeID)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	hA.SetHoldTurns(true)
	hB.SetHoldTurns(true)
	t.Cleanup(func() {
		hA.SetHoldTurns(false)
		hB.SetHoldTurns(false)
		hA.ReleaseAllTurns()
		hB.ReleaseAllTurns()
	})

	var tA, tB daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "work on A"},
	}, &tA); err != nil {
		t.Fatalf("turn.start A: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "work on B"},
	}, &tB); err != nil {
		t.Fatalf("turn.start B: %v", err)
	}

	// Ensure sessA sorts BEFORE sessB in ListSessions (updated_at_ms DESC) so we deterministically
	// exercise the exact ordering where sibling fan-out previously clobbered sessB's own diff delta.
	gotA, err := srv.Store().GetSession(ctx, sessA.ID)
	if err != nil {
		t.Fatalf("GetSession A: %v", err)
	}
	gotA.UpdatedAt = time.Now().UTC().Add(5 * time.Second)
	if err := srv.Store().UpdateSession(ctx, gotA); err != nil {
		t.Fatalf("UpdateSession A: %v", err)
	}
	listed, err := srv.Store().ListSessions(ctx, proj.ID, false)
	if err != nil || len(listed) < 2 || listed[0].ID != sessA.ID {
		t.Fatalf("expected sessA first in ListSessions, got %+v err=%v", listed, err)
	}
	srv.PeerPresence().Sync(ctx)

	// Subscribe to EventHub to assert exact EventDiffUpdated emission order.
	sub, cancelSub := srv.EventHub().Subscribe(nil)
	t.Cleanup(cancelSub)

	// 1. Session B creates indirect_gen.go on disk (no edit_file tool call) and completes a command tool call,
	//    triggering Orchestrator.runBackgroundDiffRefreshPass(lsB, tB.TurnID).
	if err := os.WriteFile(filepath.Join(repo, "indirect_gen.go"), []byte("package main\n// generated by B\n"), 0o600); err != nil {
		t.Fatalf("write indirect_gen.go: %v", err)
	}
	if err := hB.cfg.Sink.Emit(ctx, protocol.EventToolCallUpdated, tB.TurnID, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_shell_b",
		Status:     "done",
	}); err != nil {
		t.Fatalf("emit B tool done: %v", err)
	}

	var diffOrder []protocol.EventEnvelope
	deadline := time.After(5 * time.Second)
	for len(diffOrder) < 2 {
		select {
		case env := <-sub.Events():
			if env.Type == protocol.EventDiffUpdated {
				diffOrder = append(diffOrder, env)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for 2 EventDiffUpdated envelopes, got %d", len(diffOrder))
		}
	}
	if diffOrder[0].SessionID != sessB.ID || diffOrder[0].TurnID != tB.TurnID {
		t.Fatalf("expected triggering session B (TurnID=%q) EventDiffUpdated FIRST, got session=%q turn=%q",
			tB.TurnID, diffOrder[0].SessionID, diffOrder[0].TurnID)
	}
	if diffOrder[1].SessionID != sessA.ID || diffOrder[1].TurnID != "" {
		t.Fatalf("expected sibling fan-out session A (TurnID=\"\") EventDiffUpdated SECOND, got session=%q turn=%q",
			diffOrder[1].SessionID, diffOrder[1].TurnID)
	}

	srv.PeerPresence().Sync(ctx)
	presA, _ := srv.PeerPresence().GetSessionPresence(sessA.ID)
	presB, _ := srv.PeerPresence().GetSessionPresence(sessB.ID)
	if !slices.Contains(presB.TouchedFiles, "indirect_gen.go") {
		t.Fatalf("expected indirect_gen.go attributed to sessB, got %v", presB.TouchedFiles)
	}
	if slices.Contains(presA.TouchedFiles, "indirect_gen.go") {
		t.Fatalf("sibling fan-out must NOT pollute sessA TouchedFiles, got %v", presA.TouchedFiles)
	}
	if ovs := srv.PeerPresence().OverlapsForProject(proj.ID); len(ovs) != 0 {
		t.Fatalf("expected 0 overlaps after only sessB touched indirect_gen.go, got %+v", ovs)
	}

	// 2. Session A creates a disjoint file on disk and triggers its own diff pass:
	//    must NOT be suppressed by B's fan-out and must produce ZERO false overlaps!
	if err := os.WriteFile(filepath.Join(repo, "disjoint_a.go"), []byte("package main\n// generated by A\n"), 0o600); err != nil {
		t.Fatalf("write disjoint_a.go: %v", err)
	}
	if err := hA.cfg.Sink.Emit(ctx, protocol.EventToolCallUpdated, tA.TurnID, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_shell_a",
		Status:     "done",
	}); err != nil {
		t.Fatalf("emit A tool done: %v", err)
	}

	waitForCondition(t, 4*time.Second, "sessA attributes disjoint_a.go", func() bool {
		srv.PeerPresence().Sync(ctx)
		p, ok := srv.PeerPresence().GetSessionPresence(sessA.ID)
		return ok && slices.Contains(p.TouchedFiles, "disjoint_a.go")
	})
	if ovs := srv.PeerPresence().OverlapsForProject(proj.ID); len(ovs) != 0 {
		t.Fatalf("expected 0 overlaps for disjoint shared-worktree edits, got %+v", ovs)
	}

	// 3. Session A now touches indirect_gen.go -> REAL overlap + steer fires!
	if err := hA.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tA.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_a_collide",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
		Locations:  []protocol.FileLocation{{Path: "indirect_gen.go"}},
	}); err != nil {
		t.Fatalf("emit A collision edit: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	ovs := srv.PeerPresence().OverlapsForProject(proj.ID)
	if len(ovs) != 1 || ovs[0].FilePath != "indirect_gen.go" || !ovs[0].SameWorktree {
		t.Fatalf("expected 1 SameWorktree overlap on indirect_gen.go, got %+v", ovs)
	}
	waitForCondition(t, 4*time.Second, "conflict steer delivered after indirect diff overlap", func() bool {
		return len(hA.SteerRequests()) == 1 && len(hB.SteerRequests()) == 1
	})
}

// -----------------------------------------------------------------------------
// Native MCP Server Mounting (`skein_peer`) & Zero-Pollution Ambient Reduction
// -----------------------------------------------------------------------------

func TestPeerAuthBuildMCPServerConfig(t *testing.T) {
	homeDir := t.TempDir()
	mgr := daemon.NewPeerAuthManager(homeDir, func() (string, string) {
		return "http://127.0.0.1:41999", "ws://127.0.0.1:41999/ws"
	})

	// 1. Nil manager, policy=off, invalid policy, and unset skeindBin all return false.
	var nilMgr *daemon.PeerAuthManager
	if _, ok := nilMgr.BuildMCPServerConfig("sess-1", "proj-1", protocol.PeerPolicyAutoCollaborate); ok {
		t.Fatal("nil PeerAuthManager must return ok=false")
	}
	if _, ok := mgr.BuildMCPServerConfig("sess-1", "proj-1", protocol.PeerPolicyAutoCollaborate); ok {
		t.Fatal("expected ok=false when skeindBin is not resolved (go test binary)")
	}

	fakeBin := filepath.Join(t.TempDir(), "skeind")
	mgr.SetSkeindBin(fakeBin)

	if _, ok := mgr.BuildMCPServerConfig("sess-1", "proj-1", protocol.PeerPolicyOff); ok {
		t.Fatal("expected ok=false when policy is off")
	}
	if _, ok := mgr.BuildMCPServerConfig("sess-1", "proj-1", protocol.PeerPolicyMode("invalid")); ok {
		t.Fatal("expected ok=false for invalid policy")
	}

	// 2. Enabled policy returns exact `skein_peer` config with 0600 cred file and NO SKEIN_PEER_TOKEN in Env.
	cfg, ok := mgr.BuildMCPServerConfig("sess-mcp-1", "proj-mcp-1", protocol.PeerPolicyAutoCollaborate)
	if !ok {
		t.Fatal("expected ok=true when skeindBin and policy are valid")
	}
	if cfg.Name != daemon.PeerMCPServerName {
		t.Fatalf("cfg.Name = %q, want %q", cfg.Name, daemon.PeerMCPServerName)
	}
	if cfg.Command != fakeBin {
		t.Fatalf("cfg.Command = %q, want %q", cfg.Command, fakeBin)
	}
	if !slices.Equal(cfg.Args, []string{"mcp-peer"}) {
		t.Fatalf("cfg.Args = %v, want [mcp-peer]", cfg.Args)
	}
	if _, leaked := cfg.Env["SKEIN_PEER_TOKEN"]; leaked {
		t.Fatalf("SKEIN_PEER_TOKEN must NEVER be placed in MCPServerConfig.Env: %#v", cfg.Env)
	}
	credPath := cfg.Env["SKEIN_PEER_CRED_FILE"]
	if credPath == "" {
		t.Fatalf("expected non-empty SKEIN_PEER_CRED_FILE in Env: %#v", cfg.Env)
	}
	if cfg.Env["SKEIN_PEER_ADDR"] != "http://127.0.0.1:41999" ||
		cfg.Env["SKEIN_SESSION_ID"] != "sess-mcp-1" ||
		cfg.Env["SKEIN_PROJECT_ID"] != "proj-mcp-1" ||
		cfg.Env["SKEIN_PEER_POLICY"] != string(protocol.PeerPolicyAutoCollaborate) {
		t.Fatalf("unexpected MCPServerConfig.Env: %#v", cfg.Env)
	}
	// Verify the 0600 credential file exists on disk and holds a valid scoped token.
	rawCred, err := os.ReadFile(credPath)
	if err != nil {
		t.Fatalf("read peer cred file %q: %v", credPath, err)
	}
	var parsed struct {
		Token     string `json:"token"`
		SessionID string `json:"session_id"`
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(rawCred, &parsed); err != nil {
		t.Fatalf("unmarshal cred file: %v", err)
	}
	if !strings.HasPrefix(parsed.Token, "skp_") || !mgr.IsTokenValidForSession(parsed.Token, "sess-mcp-1") {
		t.Fatalf("cred file token invalid: %+v", parsed)
	}
}

func TestMCPMountedZeroPollutionAmbientAndSwitchFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetSupportsMCP(true)
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Default: true, Efforts: []string{"medium", "high"}},
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Efforts: []string{"low", "medium"}},
	})
	drvOMP := newPeerTestDriver(protocol.HarnessOMP, true) // does NOT implement MCPMountStatusProvider
	drvOMP.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Default: true},
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex, drvOMP},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "Fast helper",
			},
		},
	})
	fakeSkeind := filepath.Join(t.TempDir(), "skeind")
	srv.PeerAuth().SetSkeindBin(fakeSkeind)

	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "mcp-ambient"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
		Ambient:   ptrAmbient(protocol.PeerAmbientDelta),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	// 1. Create MCP-mounted solo Codex session -> receives skein_peer MCPServerConfig (without SKEIN_PEER_TOKEN)
	//    and Turn 1 MUST inject ZERO peer_awareness attachments!
	var sessA protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "MCP-Solo", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("session.create A: %v", err)
	}
	hA := drvCodex.HandleForSession(sessA.ID)
	if len(hA.cfg.MCPServers) != 1 || hA.cfg.MCPServers[0].Name != daemon.PeerMCPServerName {
		t.Fatalf("expected skein_peer MCP server mounted on sessA, got %#v", hA.cfg.MCPServers)
	}
	if _, leaked := hA.cfg.MCPServers[0].Env["SKEIN_PEER_TOKEN"]; leaked {
		t.Fatalf("SKEIN_PEER_TOKEN must not appear in session MCPServerConfig.Env: %#v", hA.cfg.MCPServers[0].Env)
	}

	var t1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Explain the architecture"},
	}, &t1); err != nil {
		t.Fatalf("turn.start #1: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t1.TurnID)

	reqsA := hA.TurnRequests()
	if len(reqsA) != 1 || len(reqsA[0].Attachments) != 0 {
		t.Fatalf("MCP-mounted solo Turn 1 must inject ZERO attachments (zero user pollution), got %+v", reqsA[0].Attachments)
	}

	// 2. Modify model roles mid-session -> Turn 2 on MCP-mounted session STILL injects ZERO <skein_roles>!
	var roleSetRes protocol.RolesSetResult
	if err := adminCli.Call(ctx, protocol.MethodRolesSet, protocol.RolesSetParams{
		Roles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "medium",
				When:    "Updated helper",
			},
			protocol.BuiltinRoleReview: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-codex",
				Effort:  "high",
				When:    "Deep code review",
			},
		},
	}, &roleSetRes); err != nil {
		t.Fatalf("roles.set: %v", err)
	}
	var t2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Next solo step"},
	}, &t2); err != nil {
		t.Fatalf("turn.start #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t2.TurnID)

	reqsA = hA.TurnRequests()
	if len(reqsA) != 2 || len(reqsA[1].Attachments) != 0 {
		t.Fatalf("MCP-mounted Turn 2 after role update must inject ZERO attachments, got %+v", reqsA[1].Attachments)
	}

	// 3. Working sibling + file overlap + unread message -> MCP-mounted session DOES receive `<skein_workspace_peers>`
	//    with `<overlaps>`, `<unread_messages>`, `<peers>`, MCP-oriented `<collaboration_hint>` pointing to `skein_peers`,
	//    and ZERO `<skein_peer_tools>`/`<skein_roles>`!
	var sessB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Sibling-Work", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("session.create B: %v", err)
	}
	hB := drvCodex.HandleForSession(sessB.ID)
	hB.SetHoldTurns(true)
	t.Cleanup(func() {
		hB.SetHoldTurns(false)
		hB.ReleaseAllTurns()
	})
	var tb daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "Refactor auth handler"},
	}, &tb); err != nil {
		t.Fatalf("turn.start B: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// Declare overlapping claims on auth.go from both sessA and working sessB.
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	peerB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])
	if err := peerB.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
		Paths: []string{"internal/auth.go"},
		Note:  "refactoring auth",
	}, nil); err != nil {
		t.Fatalf("peer.claim B: %v", err)
	}
	if err := peerA.Call(ctx, protocol.MethodPeerClaim, protocol.PeerClaimParams{
		Paths: []string{"internal/auth.go"},
		Note:  "checking auth",
	}, nil); err != nil {
		t.Fatalf("peer.claim A: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// Hold Turn 3 on sessA briefly so working sibling B can deliver an unread silent peer message to A,
	// then verify Turn 3 gets <overlaps>+<peers> and Turn 3b gets <unread_messages> with MCP hint!
	hA.SetHoldTurns(true)
	var t3 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Check status with sibling"},
	}, &t3); err != nil {
		t.Fatalf("turn.start #3: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	if err := peerB.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessA.ID,
		Kind:        protocol.PeerMsgAlert,
		Body:        "Please avoid editing internal/auth.go while I refactor it",
	}, nil); err != nil {
		t.Fatalf("peer.send B->A while working: %v", err)
	}
	hA.SetHoldTurns(false)
	hA.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t3.TurnID)
	srv.PeerPresence().Sync(ctx)

	reqsA = hA.TurnRequests()
	if len(reqsA) != 3 || len(reqsA[2].Attachments) != 1 || reqsA[2].Attachments[0].Kind != "peer_awareness" {
		t.Fatalf("expected 1 peer_awareness delta attachment when sibling is working, got %+v", reqsA[2].Attachments)
	}
	deltaContent := reqsA[2].Attachments[0].Content
	if strings.Contains(deltaContent, "<skein_peer_tools") || strings.Contains(deltaContent, "<skein_roles") {
		t.Fatalf("MCP-mounted session must NEVER receive <skein_peer_tools> or <skein_roles>, got:\n%s", deltaContent)
	}
	if !strings.Contains(deltaContent, "<skein_workspace_peers") || !strings.Contains(deltaContent, "<overlaps") || !strings.Contains(deltaContent, sessB.ID) {
		t.Fatalf("expected <skein_workspace_peers> with <overlaps> mentioning working sibling %s, got:\n%s", sessB.ID, deltaContent)
	}
	if !strings.Contains(deltaContent, "MCP tool skein_peers") || strings.Contains(deltaContent, "skeind peer") {
		t.Fatalf("expected MCP-oriented <collaboration_hint> pointing to skein_peers (not CLI), got:\n%s", deltaContent)
	}

	// Next turn delivers the unread peer message delta, still strictly without <skein_peer_tools>/<skein_roles>.
	var t3b daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Follow up on alert"},
	}, &t3b); err != nil {
		t.Fatalf("turn.start #3b: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t3b.TurnID)
	reqsA = hA.TurnRequests()
	if len(reqsA) != 4 || len(reqsA[3].Attachments) != 1 || reqsA[3].Attachments[0].Kind != "peer_awareness" {
		t.Fatalf("expected 1 peer_awareness attachment for unread message delta, got %+v", reqsA[3].Attachments)
	}
	unreadDelta := reqsA[3].Attachments[0].Content
	if strings.Contains(unreadDelta, "<skein_peer_tools") || strings.Contains(unreadDelta, "<skein_roles") {
		t.Fatalf("MCP-mounted unread delta must NEVER inject <skein_peer_tools> or <skein_roles>, got:\n%s", unreadDelta)
	}
	if !strings.Contains(unreadDelta, "<unread_messages") || !strings.Contains(unreadDelta, "avoid editing internal/auth.go") || !strings.Contains(unreadDelta, "MCP tool skein_peers") {
		t.Fatalf("expected <unread_messages> and MCP hint in unread delta, got:\n%s", unreadDelta)
	}

	// Verify ambient_read MCP hint directly via PrepareAmbientPreambleWithOptions as well.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAmbientRead),
	}, &polRes); err != nil {
		t.Fatalf("set ambient_read: %v", err)
	}
	roDelta, _ := srv.PeerPresence().PrepareAmbientPreambleWithOptions(ctx, sessA.ID, proj.ID, daemon.AmbientPreambleOptions{
		MCPToolsMounted: true,
	})
	if strings.Contains(roDelta, "<skein_peer_tools") || !strings.Contains(roDelta, "MCP tool skein_peers (list/read/diff)") || strings.Contains(roDelta, "(send)") {
		t.Fatalf("unexpected ambient_read MCP delta:\n%s", roDelta)
	}

	// Verify backwards-compatible PrepareAmbientPreamble(ctx, sid, pid) still emits CLI <skein_peer_tools>.
	cliXML, _ := srv.PeerPresence().PrepareAmbientPreamble(ctx, sessA.ID, proj.ID)
	if !strings.Contains(cliXML, "<skein_peer_tools") {
		t.Fatalf("expected default PrepareAmbientPreamble to preserve CLI <skein_peer_tools>, got:\n%s", cliXML)
	}

	// Restore auto_collaborate and release sibling B so we can test harness switch cleanly.
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("restore auto_collaborate: %v", err)
	}
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, tb.TurnID)
	srv.PeerPresence().Sync(ctx)

	// 4. Switch sessA from MCP-capable Codex -> non-MCP OMP: peerMCPMounted becomes false,
	//    so OMP Turn 1 falls back cleanly to <skein_peer_tools> + <skein_roles>!
	var switched protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sessA.ID,
		Harness:   protocol.HarnessOMP,
		Model:     "claude-sonnet-4-6",
	}, &switched); err != nil {
		t.Fatalf("session.set_harness -> omp: %v", err)
	}
	hOMP := drvOMP.HandleForSession(sessA.ID)
	var t4 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Continue on OMP"},
	}, &t4); err != nil {
		t.Fatalf("turn.start #4 (omp): %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t4.TurnID)

	ompReqs := hOMP.TurnRequests()
	if len(ompReqs) != 1 {
		t.Fatalf("expected 1 OMP turn request, got %d", len(ompReqs))
	}
	var ompPeerAtt string
	for _, a := range ompReqs[0].Attachments {
		if a.Kind == "peer_awareness" {
			ompPeerAtt += a.Content
		}
	}
	if !strings.Contains(ompPeerAtt, "<skein_peer_tools") || !strings.Contains(ompPeerAtt, "<skein_roles") {
		t.Fatalf("non-MCP OMP fallback must receive <skein_peer_tools> and <skein_roles>, got:\n%s", ompPeerAtt)
	}

	// 5. Switch back OMP -> Codex (MCP mounted again) & update roles:
	//    peerMCPMounted refreshes to true and suppresses <skein_roles>!
	if err := adminCli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sessA.ID,
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5-codex",
	}, &switched); err != nil {
		t.Fatalf("session.set_harness -> codex: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodRolesSet, protocol.RolesSetParams{
		Roles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "Back on codex",
			},
		},
	}, &roleSetRes); err != nil {
		t.Fatalf("roles.set #2: %v", err)
	}
	hACodex2 := drvCodex.HandleForSession(sessA.ID)
	var t5 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Back on MCP Codex"},
	}, &t5); err != nil {
		t.Fatalf("turn.start #5 (codex): %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, t5.TurnID)

	if reqs2 := hACodex2.TurnRequests(); len(reqs2) != 1 || len(reqs2[0].Attachments) != 0 {
		t.Fatalf("expected ZERO attachments after switching back to MCP-mounted Codex, got %+v", reqs2)
	}

	// 6. When skeindBin == "" even an MCP-capable Codex driver does NOT mount skein_peer
	//    and preserves legacy <skein_peer_tools> + <skein_roles> fallback!
	srv.PeerAuth().SetSkeindBin("")
	var sessNoBin protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "NoBin-Fallback", Harness: protocol.HarnessCodex,
	}, &sessNoBin); err != nil {
		t.Fatalf("session.create no-bin: %v", err)
	}
	hNoBin := drvCodex.HandleForSession(sessNoBin.ID)
	if len(hNoBin.cfg.MCPServers) != 0 {
		t.Fatalf("expected 0 MCPServers when skeindBin is empty, got %#v", hNoBin.cfg.MCPServers)
	}
	var tNoBin daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessNoBin.ID, Prompt: "Fallback check"},
	}, &tNoBin); err != nil {
		t.Fatalf("turn.start no-bin: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sessNoBin.ID, tNoBin.TurnID)
	var noBinPeerAtt string
	for _, a := range hNoBin.TurnRequests()[0].Attachments {
		if a.Kind == "peer_awareness" {
			noBinPeerAtt += a.Content
		}
	}
	if !strings.Contains(noBinPeerAtt, "<skein_peer_tools") || !strings.Contains(noBinPeerAtt, "<skein_roles") {
		t.Fatalf("expected CLI fallback <skein_peer_tools> + <skein_roles> when skeindBin is empty, got:\n%s", noBinPeerAtt)
	}
}
