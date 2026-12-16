package daemon_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/peercli"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/mobile"
	"github.com/xinghe98/skein/pkg/protocol"
)

type mobileEventRecorder struct {
	mu     sync.Mutex
	events []protocol.EventEnvelope
}

func (r *mobileEventRecorder) OnEventJSON(_ string, _ int64, eventJSON string) {
	var env protocol.EventEnvelope
	if json.Unmarshal([]byte(eventJSON), &env) != nil {
		return
	}
	r.mu.Lock()
	r.events = append(r.events, env)
	r.mu.Unlock()
}

func (r *mobileEventRecorder) OnConnectionState(string, string, bool, string) {}

func (r *mobileEventRecorder) HasEventType(typ protocol.EventType) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ev := range r.events {
		if ev.Type == typ {
			return true
		}
	}
	return false
}

func (r *mobileEventRecorder) CountEventType(typ protocol.EventType) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, ev := range r.events {
		if ev.Type == typ {
			n++
		}
	}
	return n
}

func runPeerCLIJSON[T any](
	t *testing.T,
	ctx context.Context,
	env map[string]string,
	args ...string,
) T {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := peercli.Run(ctx, args, peercli.RunOptions{
		Stdout: &stdout,
		Stderr: &stderr,
		LookupEnv: func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		},
	})
	if code != 0 {
		t.Fatalf("peercli %v failed (exit=%d): stderr=%s stdout=%s", args, code, stderr.String(), stdout.String())
	}
	var out T
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("decode peercli %v JSON failed: %v\nraw=%s", args, err, stdout.String())
	}
	return out
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestPeerCLIToRealDaemonEndToEndAndSecurity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)
	drv := newPeerTestDriver(protocol.HarnessCodex, true)

	autoPol := protocol.DefaultPeerPolicy()
	autoPol.Policy = protocol.PeerPolicyAutoCollaborate
	autoPol.WakeCooldownSec = 0

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "host-peer-e2e",
		HostName:           "peer-e2e-box",
		LoopbackListen:     "127.0.0.1:0",
		WSSListen:          "127.0.0.1:0",
		WriteEndpoint:      true,
		Drivers:            []adapter.Driver{drv},
		PeerPolicy:         &autoPol,
		SkipCatalogPrewarm: true,
	})

	adminPool := client.NewPool(client.PoolOptions{HomeDir: homeDir, DisableAutoReconnect: true})
	defer adminPool.Close()

	hs, err := adminPool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	proj, err := adminPool.OpenProject(ctx, hs.Host.ID, repoRoot, "peer-e2e-repo")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	wtBDir := filepath.Join(t.TempDir(), "wt-peer-b")
	wtB, err := adminPool.CreateWorktree(ctx, hs.Host.ID, client.CreateWorktreeParams{
		ProjectID: proj.ID,
		Name:      "peer-b",
		Branch:    "feat/peer-b",
		Path:      wtBDir,
	})
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}

	sessA, err := adminPool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "Peer Alpha",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession(A): %v", err)
	}
	sessB, err := adminPool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wtB.ID,
		Title:      "Peer Beta",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession(B): %v", err)
	}

	handleA := drv.HandleForSession(sessA.ID)
	handleB := drv.HandleForSession(sessB.ID)
	if handleA == nil || handleB == nil {
		t.Fatalf("expected live handles for sessA and sessB")
	}

	// 1. Verify ExtraEnv & real 0600 credential file match peercli.DiscoverCredentials.
	for _, tc := range []struct {
		name string
		sess protocol.Session
		env  map[string]string
	}{
		{"sessA", sessA, handleA.extraEnv},
		{"sessB", sessB, handleB.extraEnv},
	} {
		for _, key := range []string{
			peercli.EnvCredFile,
			peercli.EnvAddr,
			peercli.EnvToken,
			peercli.EnvSessionID,
			peercli.EnvProjectID,
		} {
			if strings.TrimSpace(tc.env[key]) == "" {
				t.Fatalf("%s missing required env %s: %+v", tc.name, key, tc.env)
			}
		}
		credPath := tc.env[peercli.EnvCredFile]
		info, statErr := os.Stat(credPath)
		if statErr != nil {
			t.Fatalf("%s cred file %q missing: %v", tc.name, credPath, statErr)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("%s cred file mode=%#o want 0600", tc.name, info.Mode().Perm())
		}
		credsFromFile, err := peercli.DiscoverCredentials(func(k string) (string, bool) {
			if k == peercli.EnvCredFile {
				return credPath, true
			}
			return "", false
		})
		if err != nil {
			t.Fatalf("%s DiscoverCredentials(cred file): %v", tc.name, err)
		}
		if credsFromFile.SessionID != tc.sess.ID || credsFromFile.ProjectID != proj.ID || credsFromFile.WSURL != srv.LoopbackWSURL() {
			t.Fatalf("%s unexpected cred file values: %+v (want ws=%s)", tc.name, credsFromFile, srv.LoopbackWSURL())
		}
	}

	// 2. Verify fallback env discovery (SKEIN_PEER_ADDR http://... -> ws://.../ws without SKEIN_PEER_CRED_FILE).
	envAFallback := map[string]string{
		peercli.EnvAddr:      handleA.extraEnv[peercli.EnvAddr],
		peercli.EnvToken:     handleA.extraEnv[peercli.EnvToken],
		peercli.EnvSessionID: handleA.extraEnv[peercli.EnvSessionID],
		peercli.EnvProjectID: handleA.extraEnv[peercli.EnvProjectID],
	}
	listViaFallback := runPeerCLIJSON[protocol.PeerListResult](t, ctx, envAFallback, "list", "--json")
	if listViaFallback.ProjectID != proj.ID || len(listViaFallback.Peers) != 1 || listViaFallback.Peers[0].SessionID != sessB.ID {
		t.Fatalf("peercli list (fallback env) = %+v", listViaFallback)
	}

	// From here on use cred-file-only env to exercise SKEIN_PEER_CRED_FILE end-to-end.
	envA := map[string]string{peercli.EnvCredFile: handleA.extraEnv[peercli.EnvCredFile]}
	envB := map[string]string{peercli.EnvCredFile: handleB.extraEnv[peercli.EnvCredFile]}

	listWithSelf := runPeerCLIJSON[protocol.PeerListResult](t, ctx, envA, "list", "--include-self", "--json")
	if len(listWithSelf.Peers) != 2 {
		t.Fatalf("peercli list --include-self expected 2 peers, got %+v", listWithSelf.Peers)
	}

	// 3. peercli claim on both sessions: while idle, NO overlap is raised; once both sessions
	//    are actively working (SessionRunning), overlap detection and direct peer.send succeed!
	claimAIdle := runPeerCLIJSON[protocol.PeerClaimResult](t, ctx, envA, "claim", "README.md", "--note", "alpha docs", "--json")
	if len(claimAIdle.Claims) != 1 {
		t.Fatalf("claimA expected 1 claim, got %+v", claimAIdle)
	}
	claimBIdle := runPeerCLIJSON[protocol.PeerClaimResult](t, ctx, envB, "claim", "README.md", "--note", "beta docs", "--json")
	if len(claimBIdle.Overlaps) != 0 {
		t.Fatalf("expected 0 overlaps while both sessions are idle, got %+v", claimBIdle.Overlaps)
	}

	// Hold active working turns on both sessA and sessB -> overlap & live peer messaging engage.
	handleA.SetHoldTurns(true)
	handleB.SetHoldTurns(true)
	if _, err := adminPool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessA.ID,
		Prompt:    "Work on alpha docs",
	}, "cmsg-peer-a-work"); err != nil {
		t.Fatalf("StartTurn(A work): %v", err)
	}
	if _, err := adminPool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessB.ID,
		Prompt:    "Work on beta docs",
	}, "cmsg-peer-b-work"); err != nil {
		t.Fatalf("StartTurn(B work): %v", err)
	}
	waitUntil(t, 5*time.Second, "sessA and sessB working with README.md overlap", func() bool {
		if !srv.Orchestrator().IsSessionWorking(sessA.ID) || !srv.Orchestrator().IsSessionWorking(sessB.ID) {
			return false
		}
		list := runPeerCLIJSON[protocol.PeerListResult](t, ctx, envA, "list", "--json")
		return len(list.Overlaps) == 1 && list.Overlaps[0].FilePath == "README.md"
	})

	// 4. peercli send & messages (--unread --mark-read) between working sessions.
	sentQ := runPeerCLIJSON[protocol.PeerSendResult](t, ctx, envA,
		"send", sessB.ID, "Can you check README.md?", "--kind", "question", "--json")
	if sentQ.Message.ID == "" || sentQ.Message.FromSessionID != sessA.ID || sentQ.Message.ToSessionID != sessB.ID {
		t.Fatalf("unexpected sentQ: %+v", sentQ)
	}

	inboxB := runPeerCLIJSON[protocol.PeerMessagesResult](t, ctx, envB, "messages", "--unread", "--mark-read", "--json")
	if len(inboxB.Messages) != 1 || inboxB.Messages[0].ID != sentQ.Message.ID || inboxB.UnreadCount != 0 {
		t.Fatalf("unexpected inboxB: %+v", inboxB)
	}

	// Release initial held turns so we can verify read-only inspection of non-working sessions next.
	handleA.SetHoldTurns(false)
	handleB.SetHoldTurns(false)
	handleA.ReleaseAllTurns()
	handleB.ReleaseAllTurns()
	waitUntil(t, 5*time.Second, "sessA and sessB return to idle", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessA.ID) && !srv.Orchestrator().IsSessionRunning(sessB.ID)
	})

	// 5. peercli read (full digest) after running a real turn on sessB — works even while sessB is idle!
	if _, err := adminPool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessB.ID,
		Prompt:    "Summarize README updates for peer alpha",
	}, "cmsg-peer-b-1"); err != nil {
		t.Fatalf("StartTurn(B): %v", err)
	}
	waitUntil(t, 5*time.Second, "sessB turn completed", func() bool {
		snap := adminPool.Snapshot()
		return snap.Sessions[sessB.ID].Status == protocol.SessionIdle &&
			snap.Timelines[sessB.ID] != nil && len(snap.Timelines[sessB.ID].Messages) >= 4
	})

	digestB := runPeerCLIJSON[protocol.PeerDigestResult](t, ctx, envA, "read", sessB.ID, "--full", "--json")
	if digestB.SessionID != sessB.ID || !strings.Contains(digestB.DigestText, "Summarize README updates") {
		t.Fatalf("unexpected peercli read digestB: %+v", digestB)
	}

	// 6. peercli diff against real modified file in sessB's worktree (works while sessB is idle!).
	readmeB := filepath.Join(wtB.Path, "README.md")
	if err := os.WriteFile(readmeB, []byte("# skein\nupdated by peer beta\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(README.md): %v", err)
	}
	diffB := runPeerCLIJSON[protocol.PeerDiffResult](t, ctx, envA, "diff", sessB.ID, "--json")
	if diffB.SessionID != sessB.ID || diffB.TotalAdditions == 0 || !strings.Contains(diffB.Patch, "updated by peer beta") {
		t.Fatalf("unexpected peercli diffB: %+v", diffB)
	}

	// 7. peercli wait: (a) idle immediate, (b) reactive reply (between working sessions), (c) reactive waiting_approval.
	waitIdle := runPeerCLIJSON[protocol.PeerWaitResult](t, ctx, envA, "wait", sessB.ID, "--until", "idle", "--timeout", "2s", "--json")
	if !waitIdle.Matched || waitIdle.Reason != string(protocol.SessionIdle) {
		t.Fatalf("expected immediate idle wait match, got %+v", waitIdle)
	}

	// (b) Reactive wait --until reply (hold sessA working so B can reply to working A).
	handleA.SetHoldTurns(true)
	if _, err := adminPool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessA.ID,
		Prompt:    "Await peer beta reply",
	}, "cmsg-peer-a-await"); err != nil {
		t.Fatalf("StartTurn(A await): %v", err)
	}
	waitUntil(t, 3*time.Second, "sessA running", func() bool {
		return srv.Orchestrator().IsSessionWorking(sessA.ID)
	})

	replyWaitCh := make(chan protocol.PeerWaitResult, 1)
	go func() {
		replyWaitCh <- runPeerCLIJSON[protocol.PeerWaitResult](t, ctx, envA,
			"wait", sessB.ID, "--until", "reply", "--reply-to", sentQ.Message.ID, "--timeout", "5s", "--json")
	}()
	time.Sleep(120 * time.Millisecond)
	sentReply := runPeerCLIJSON[protocol.PeerSendResult](t, ctx, envB,
		"send", sessA.ID, "Reviewed and updated README.md", "--kind", "answer", "--reply-to", sentQ.Message.ID, "--json")
	select {
	case wRes := <-replyWaitCh:
		if !wRes.Matched || wRes.Reply == nil || wRes.Reply.ID != sentReply.Message.ID {
			t.Fatalf("unexpected wait reply result: %+v", wRes)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for peercli wait --until reply")
	}
	handleA.SetHoldTurns(false)
	handleA.ReleaseAllTurns()
	waitUntil(t, 3*time.Second, "sessA returns to idle", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessA.ID)
	})

	// (c) Reactive wait --until waiting_approval (cross-slice B1<->B2 seam fix).
	handleB.SetHoldTurns(true)
	if _, err := adminPool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessB.ID,
		Prompt:    "Hold turn to trigger approval",
	}, "cmsg-peer-b-hold"); err != nil {
		t.Fatalf("StartTurn(B hold): %v", err)
	}
	waitUntil(t, 3*time.Second, "sessB running", func() bool {
		return srv.Orchestrator().IsSessionRunning(sessB.ID)
	})

	aprWaitCh := make(chan protocol.PeerWaitResult, 1)
	go func() {
		aprWaitCh <- runPeerCLIJSON[protocol.PeerWaitResult](t, ctx, envA,
			"wait", sessB.ID, "--until", "waiting_approval", "--timeout", "5s", "--json")
	}()
	time.Sleep(120 * time.Millisecond)

	aprCtx, cancelApr := context.WithCancel(ctx)
	defer cancelApr()
	go func() {
		_, _ = srv.Orchestrator().Approvals().RequestApproval(aprCtx, protocol.ApprovalRequest{
			SessionID: sessB.ID,
			Kind:      protocol.ApprovalCommand,
			Command:   "git status",
			Options:   []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		})
	}()
	select {
	case wRes := <-aprWaitCh:
		if !wRes.Matched || wRes.Reason != string(protocol.SessionWaitingApproval) {
			t.Fatalf("unexpected wait waiting_approval result: %+v", wRes)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for peercli wait --until waiting_approval")
	}
	cancelApr()
	handleB.SetHoldTurns(false)
	handleB.ReleaseAllTurns()

	// Release claims cleanly: sessB still touches README.md in its worktree diff, so releasing
	// sessB's claim keeps the overlap against sessA's claim until sessA also releases its claim.
	_ = runPeerCLIJSON[protocol.PeerClaimResult](t, ctx, envB, "claim", "--release", "--json")
	released := runPeerCLIJSON[protocol.PeerClaimResult](t, ctx, envA, "claim", "--release", "--json")
	if len(released.Overlaps) != 0 {
		t.Fatalf("expected 0 overlaps after both claims released, got %+v", released.Overlaps)
	}

	// 8. Security RBAC: peer token calling admin RPC methods must fail with CodeUnauthorized.
	credsA, err := peercli.DiscoverCredentials(func(k string) (string, bool) {
		v, ok := envA[k]
		return v, ok
	})
	if err != nil {
		t.Fatalf("DiscoverCredentials(A): %v", err)
	}
	pClient, err := peercli.Dial(ctx, credsA)
	if err != nil {
		t.Fatalf("peercli.Dial(A): %v", err)
	}
	defer pClient.Close()

	for _, adminCall := range []struct {
		method string
		params any
	}{
		{protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyOff)}},
		{protocol.MethodSessionCreate, protocol.CreateSessionParams{ProjectID: proj.ID, Harness: protocol.HarnessCodex}},
		{protocol.MethodProjectRemove, map[string]any{"project_id": proj.ID}},
	} {
		err := pClient.Call(ctx, adminCall.method, adminCall.params, nil)
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized || rpcErr.ErrorCode != protocol.ErrUnauthorized {
			t.Fatalf("expected CodeUnauthorized for peer calling %s, got %v", adminCall.method, err)
		}
	}

	// 9. Security transport gate: peer token MUST be rejected on TransportWSS (non-loopback transport).
	wssDialer := transport.NewWSSDialer()
	_, wssPeerErr := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-peer-e2e",
		PrimaryMode:           protocol.TransportWSS,
		Address:               srv.WSSURL(),
		Token:                 credsA.Token,
		CertFingerprintSHA256: srv.CertFingerprintSHA256(),
	})
	var wssRPCErr *protocol.RPCError
	if !errors.As(wssPeerErr, &wssRPCErr) || wssRPCErr.Code != protocol.CodeUnauthorized {
		t.Fatalf("expected peer token rejected with CodeUnauthorized over TransportWSS, got %v", wssPeerErr)
	}
	// Sanity check: admin token DOES succeed over the exact same TransportWSS listener.
	adminWSSStream, err := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-peer-e2e",
		PrimaryMode:           protocol.TransportWSS,
		Address:               srv.WSSURL(),
		Token:                 srv.LocalToken(),
		CertFingerprintSHA256: srv.CertFingerprintSHA256(),
	})
	if err != nil {
		t.Fatalf("expected admin token to succeed over TransportWSS, got %v", err)
	}
	_ = adminWSSStream.Close()
}

func TestPeerDaemonToClientPoolAndMobileBridgeEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)
	drv := newPeerTestDriver(protocol.HarnessCodex, true)

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "host-peer-bridge",
		HostName:           "peer-bridge-box",
		LoopbackListen:     "127.0.0.1:0",
		WriteEndpoint:      true,
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})

	// Connect client.Pool via local discovery.
	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir, DisableAutoReconnect: true})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	hostID := hs.Host.ID

	// Connect a real pkg/mobile.Bridge to the same real daemon.Server over loopback WS.
	rec := &mobileEventRecorder{}
	bridge := mobile.NewBridge(rec)
	defer bridge.Close()

	mobileHostID := "host-mobile-peer"
	hostJSONBytes, err := json.Marshal(protocol.HostInfo{
		ID:      mobileHostID,
		Name:    "peer-bridge-box",
		Mode:    protocol.TransportLocal,
		Address: srv.LoopbackWSURL(),
	})
	if err != nil {
		t.Fatalf("marshal mobile HostInfo: %v", err)
	}
	if err := bridge.AddLocalOrSSHHostJSON(string(hostJSONBytes), srv.LocalToken()); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON: %v", err)
	}
	if err := bridge.ConnectHost(mobileHostID); err != nil {
		t.Fatalf("bridge.ConnectHost: %v", err)
	}

	// 1. Ephemeral Seq==0 EventPeerPolicyUpdated (0 sessions exist yet) MUST reach BOTH Pool and Mobile Bridge!
	if _, err := pool.SetPeerPolicy(ctx, hostID, protocol.PeerPolicySetParams{
		Policy: ptrMode(protocol.PeerPolicyAskOnWake),
	}); err != nil {
		t.Fatalf("SetPeerPolicy(host ask_on_wake): %v", err)
	}
	waitUntil(t, 3*time.Second, "mobile bridge receives Seq=0 EventPeerPolicyUpdated", func() bool {
		if !rec.HasEventType(protocol.EventPeerPolicyUpdated) {
			return false
		}
		rawSnap, snapErr := bridge.SnapshotJSON()
		if snapErr != nil {
			return false
		}
		var snap client.StateSnapshot
		if json.Unmarshal([]byte(rawSnap), &snap) != nil {
			return false
		}
		pol, ok := snap.PeerPolicies[mobileHostID]
		return ok && pol.Policy == protocol.PeerPolicyAskOnWake
	})

	// 2. OpenProject + ListProjects + RefreshHostPeers hydrate project peer policy,
	//    and inherited project policy tracks subsequent host-level updates until explicitly overridden.
	proj, err := pool.OpenProject(ctx, hostID, repoRoot, "bridge-peer-repo")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if _, err := pool.ListProjects(ctx, hostID); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	pool.RefreshHostPeers(ctx, hostID)
	if pol, ok := pool.Snapshot().PeerPolicyForProject(hostID, proj.ID); !ok || pol.Policy != protocol.PeerPolicyAskOnWake {
		t.Fatalf("expected hydrated inherited ask_on_wake policy, got %+v ok=%v", pol, ok)
	}

	// Update host-level policy via Mobile Bridge -> Pool's inherited project policy MUST update automatically.
	autoBody, _ := json.Marshal(protocol.PeerPolicySetParams{
		Policy: ptrMode(protocol.PeerPolicyAutoCollaborate),
	})
	if err := bridge.SetPeerPolicyJSON(mobileHostID, string(autoBody)); err != nil {
		t.Fatalf("bridge.SetPeerPolicyJSON(host auto): %v", err)
	}
	waitUntil(t, 3*time.Second, "Pool inherited project policy propagates host auto_collaborate", func() bool {
		snap := pool.Snapshot()
		pol, ok := snap.PeerPolicyForProject(hostID, proj.ID)
		return ok && pol.Policy == protocol.PeerPolicyAutoCollaborate &&
			snap.PeerPolicies[hostID].Policy == protocol.PeerPolicyAutoCollaborate
	})

	// Set explicit project-level override (ambient_read), then change host default -> explicit project override stays!
	if _, err := pool.SetPeerPolicy(ctx, hostID, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAmbientRead),
	}); err != nil {
		t.Fatalf("SetPeerPolicy(project ambient_read): %v", err)
	}
	if _, err := pool.SetPeerPolicy(ctx, hostID, protocol.PeerPolicySetParams{
		Policy: ptrMode(protocol.PeerPolicyAskOnWake),
	}); err != nil {
		t.Fatalf("SetPeerPolicy(host ask_on_wake again): %v", err)
	}
	if pol, ok := pool.Snapshot().PeerPolicyForProject(hostID, proj.ID); !ok || pol.Policy != protocol.PeerPolicyAmbientRead {
		t.Fatalf("explicit project override should not be overwritten by host update, got %+v ok=%v", pol, ok)
	}

	// Verify mobile GetPeerPolicyJSON returns the explicit project override.
	mobProjPolRaw, err := bridge.GetPeerPolicyJSON(mobileHostID, proj.ID)
	if err != nil {
		t.Fatalf("bridge.GetPeerPolicyJSON: %v", err)
	}
	var mobProjPol protocol.PeerPolicy
	if err := json.Unmarshal([]byte(mobProjPolRaw), &mobProjPol); err != nil || mobProjPol.Policy != protocol.PeerPolicyAmbientRead {
		t.Fatalf("unexpected mobile project policy JSON=%s err=%v", mobProjPolRaw, err)
	}

	// Switch project policy to auto_collaborate for live peer collaboration tests.
	if _, err := pool.SetPeerPolicy(ctx, hostID, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}); err != nil {
		t.Fatalf("SetPeerPolicy(project auto): %v", err)
	}

	// 3. Create two working sessions, create overlap via peercli claim, send a peer message,
	//    and verify live projection on BOTH client.Pool and pkg/mobile.Bridge.
	sessA, err := pool.CreateSession(ctx, hostID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Bridge Alpha",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession(A): %v", err)
	}
	sessB, err := pool.CreateSession(ctx, hostID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Bridge Beta",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession(B): %v", err)
	}
	handleA := drv.HandleForSession(sessA.ID)
	handleB := drv.HandleForSession(sessB.ID)
	envA := map[string]string{peercli.EnvCredFile: handleA.extraEnv[peercli.EnvCredFile]}
	envB := map[string]string{peercli.EnvCredFile: handleB.extraEnv[peercli.EnvCredFile]}

	// Start active working turns on both sessions so overlap & peer messaging engage.
	handleA.SetHoldTurns(true)
	handleB.SetHoldTurns(true)
	if _, err := pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
		SessionID: sessA.ID,
		Prompt:    "Working on Bridge Alpha",
	}, "cmsg-bridge-a-work"); err != nil {
		t.Fatalf("StartTurn(A work): %v", err)
	}
	if _, err := pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
		SessionID: sessB.ID,
		Prompt:    "Working on Bridge Beta",
	}, "cmsg-bridge-b-work"); err != nil {
		t.Fatalf("StartTurn(B work): %v", err)
	}
	waitUntil(t, 5*time.Second, "sessA and sessB working", func() bool {
		return srv.Orchestrator().IsSessionWorking(sessA.ID) && srv.Orchestrator().IsSessionWorking(sessB.ID)
	})

	_ = runPeerCLIJSON[protocol.PeerClaimResult](t, ctx, envA, "claim", "internal/api.go", "--note", "A owns api", "--json")
	_ = runPeerCLIJSON[protocol.PeerClaimResult](t, ctx, envB, "claim", "internal/api.go", "--note", "B touches api", "--json")
	sentMsg := runPeerCLIJSON[protocol.PeerSendResult](t, ctx, envB,
		"send", sessA.ID, "Heads up: I also need internal/api.go", "--kind", "alert", "--json")

	waitUntil(t, 5*time.Second, "Pool projects PeerPresences, PeerOverlaps, OverlapsForSession, and PeerMessages", func() bool {
		snap := pool.Snapshot()
		if len(snap.PeerPresences) < 2 {
			return false
		}
		if _, ok := snap.PeerPresences[sessA.ID]; !ok {
			return false
		}
		if _, ok := snap.PeerPresences[sessB.ID]; !ok {
			return false
		}
		ovs := snap.OverlapsForSession(sessA.ID)
		if len(ovs) != 1 || ovs[0].FilePath != "internal/api.go" {
			return false
		}
		tlA := snap.Timelines[sessA.ID]
		tlB := snap.Timelines[sessB.ID]
		return tlA != nil && len(tlA.PeerMessages) == 1 && tlA.PeerMessages[0].ID == sentMsg.Message.ID &&
			tlB != nil && len(tlB.PeerMessages) == 1 && tlB.PeerMessages[0].ID == sentMsg.Message.ID
	})

	// Verify Mobile Bridge received all live peer events and JSON facades match daemon state.
	waitUntil(t, 5*time.Second, "Mobile Bridge receives live peer presence, overlap, and message events", func() bool {
		return rec.HasEventType(protocol.EventPeerPresenceUpdated) &&
			rec.HasEventType(protocol.EventPeerOverlapUpdated) &&
			rec.HasEventType(protocol.EventPeerMessage)
	})

	mobPeersRaw, err := bridge.ListPeersJSON(mobileHostID, proj.ID)
	if err != nil {
		t.Fatalf("bridge.ListPeersJSON: %v", err)
	}
	var mobPeers protocol.PeerListResult
	if err := json.Unmarshal([]byte(mobPeersRaw), &mobPeers); err != nil {
		t.Fatalf("unmarshal ListPeersJSON: %v", err)
	}
	if len(mobPeers.Peers) != 2 || len(mobPeers.Overlaps) != 1 || mobPeers.Overlaps[0].FilePath != "internal/api.go" {
		t.Fatalf("unexpected mobile ListPeersJSON: %+v", mobPeers)
	}

	mobMsgsRaw, err := bridge.ListPeerMessagesJSON(mobileHostID, sessA.ID, 20)
	if err != nil {
		t.Fatalf("bridge.ListPeerMessagesJSON: %v", err)
	}
	var mobMsgs protocol.PeerMessagesResult
	if err := json.Unmarshal([]byte(mobMsgsRaw), &mobMsgs); err != nil {
		t.Fatalf("unmarshal ListPeerMessagesJSON: %v", err)
	}
	if len(mobMsgs.Messages) != 1 || mobMsgs.Messages[0].ID != sentMsg.Message.ID {
		t.Fatalf("unexpected mobile ListPeerMessagesJSON: %+v", mobMsgs)
	}

	// Finish sessA's initial held turn while keeping sessB working so sessA's next turn
	// receives fresh <skein_workspace_peers> delta for working sessB + unread peer message!
	handleA.SetHoldTurns(false)
	handleA.ReleaseAllTurns()
	waitUntil(t, 5*time.Second, "sessA initial held turn completed", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessA.ID)
	})

	// 4. B2<->B1<->B3 ambient injection + EventTurnStarted sanitization end-to-end:
	//    Start a turn on sessA with a user attachment; verify harness receives peer_awareness
	//    at index 0 while Pool's projected timeline stays completely clean.
	userAtt := protocol.ContextAttachment{Kind: "file", Path: "README.md", Content: "# skein"}
	if _, err := pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
		SessionID:   sessA.ID,
		Prompt:      "Coordinate on internal/api.go",
		Attachments: []protocol.ContextAttachment{userAtt},
	}, "cmsg-clean-1"); err != nil {
		t.Fatalf("StartTurn(A): %v", err)
	}
	waitUntil(t, 5*time.Second, "sessA turn completed and projected cleanly", func() bool {
		snap := pool.Snapshot()
		tl := snap.Timelines[sessA.ID]
		return snap.Sessions[sessA.ID].Status == protocol.SessionIdle && tl != nil && len(tl.Messages) >= 4
	})
	handleB.SetHoldTurns(false)
	handleB.ReleaseAllTurns()
	waitUntil(t, 5*time.Second, "sessB held turn completed", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessB.ID)
	})

	reqsA := handleA.TurnRequests()
	if len(reqsA) != 2 {
		t.Fatalf("expected 2 TurnRequests on handleA, got %d", len(reqsA))
	}
	lastReqA := reqsA[len(reqsA)-1]
	if len(lastReqA.Attachments) != 2 ||
		lastReqA.Attachments[0].Kind != "peer_awareness" ||
		!strings.Contains(lastReqA.Attachments[0].Content, "<skein_workspace_peers") ||
		lastReqA.Attachments[1].Path != "README.md" {
		t.Fatalf("expected harness TurnRequest to contain peer_awareness + README.md, got %+v", lastReqA.Attachments)
	}

	tlA := pool.Snapshot().Timelines[sessA.ID]
	var userMsg *client.TimelineMessage
	for i := range tlA.Messages {
		if tlA.Messages[i].Role == protocol.RoleUser && tlA.Messages[i].Content == "Coordinate on internal/api.go" {
			userMsg = &tlA.Messages[i]
			break
		}
	}
	if userMsg == nil {
		t.Fatalf("did not find projected user message for Coordinate on internal/api.go: %+v", tlA.Messages)
	}
	if len(userMsg.Attachments) != 1 || userMsg.Attachments[0].Kind != "file" || userMsg.Attachments[0].Path != "README.md" {
		t.Fatalf("expected peer_awareness stripped from projected EventTurnStarted attachments, got %+v", userMsg.Attachments)
	}

	// 5. Archiving ALL sessions emits final EventPeerPresenceUpdated (Seq=0) clearing PeerPresences
	//    on the independent Mobile Bridge client!
	if err := pool.ArchiveSession(ctx, hostID, sessA.ID, true); err != nil {
		t.Fatalf("ArchiveSession(A): %v", err)
	}
	if err := pool.ArchiveSession(ctx, hostID, sessB.ID, true); err != nil {
		t.Fatalf("ArchiveSession(B): %v", err)
	}
	waitUntil(t, 5*time.Second, "Mobile Bridge clears PeerPresences after last session archived", func() bool {
		rawSnap, snapErr := bridge.SnapshotJSON()
		if snapErr != nil {
			return false
		}
		var snap client.StateSnapshot
		if json.Unmarshal([]byte(rawSnap), &snap) != nil {
			return false
		}
		return len(snap.PeerPresences) == 0 && len(snap.PeerOverlaps) == 0
	})
}

func TestPeerSpawnLiveProjectionEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-spawn-e2e")
	repoRoot := initGitRepo(t)
	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetBinaryPath("/host/bin/codex")
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"low", "medium", "high"}, Default: true},
	})
	drvOMP := newPeerTestDriver(protocol.HarnessOMP, true)
	drvOMP.SetBinaryPath("/host/bin/omp")
	drvOMP.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4", DisplayName: "Claude Sonnet 4", Efforts: []string{"medium", "high"}, Default: true},
	})

	autoPol := protocol.DefaultPeerPolicy()
	autoPol.Policy = protocol.PeerPolicyAutoCollaborate
	autoPol.WakeCooldownSec = 0

	_, _ = startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "host-spawn-e2e",
		HostName:           "spawn-e2e-box",
		LoopbackListen:     "127.0.0.1:0",
		WriteEndpoint:      true,
		Drivers:            []adapter.Driver{drvCodex, drvOMP},
		PeerPolicy:         &autoPol,
		SkipCatalogPrewarm: true,
	})

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir, DisableAutoReconnect: true})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "spawn-e2e-repo")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	parent, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "Orchestrator Parent",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	})
	if err != nil {
		t.Fatalf("CreateSession(parent): %v", err)
	}

	hParent := drvCodex.HandleForSession(parent.ID)
	creds, err := peercli.DiscoverCredentials(func(k string) (string, bool) {
		v, ok := hParent.extraEnv[k]
		return v, ok
	})
	if err != nil {
		t.Fatalf("DiscoverCredentials(parent): %v", err)
	}
	pClient, err := peercli.Dial(ctx, creds)
	if err != nil {
		t.Fatalf("peercli.Dial(parent): %v", err)
	}
	defer pClient.Close()

	// 1. Discover harnesses via peer.harnesses (BinaryPath scrubbed).
	var harnessesRes protocol.PeerHarnessesResult
	if err := pClient.Call(ctx, protocol.MethodPeerHarnesses, protocol.PeerHarnessesParams{}, &harnessesRes); err != nil {
		t.Fatalf("peer.harnesses: %v", err)
	}
	if len(harnessesRes.Harnesses) != 2 {
		t.Fatalf("expected 2 harnesses, got %+v", harnessesRes.Harnesses)
	}
	for _, h := range harnessesRes.Harnesses {
		if h.BinaryPath != "" {
			t.Fatalf("expected BinaryPath scrubbed in peer.harnesses, got %+v", h)
		}
	}

	// 2. Spawn managed child on omp via peer.spawn and verify live projection on client.Pool!
	var spawnRes protocol.PeerSpawnResult
	if err := pClient.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:         protocol.HarnessOMP,
		Model:           "claude-sonnet-4",
		ReasoningEffort: "high",
		Title:           "OMP Reviewer",
		Prompt:          "Review the diff and report back",
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn: %v", err)
	}
	child := spawnRes.Session
	if child.ParentSessionID != parent.ID || !child.Ephemeral || !spawnRes.Dispatched || spawnRes.Message == nil || spawnRes.Message.Kind != protocol.PeerMsgSpawn {
		t.Fatalf("unexpected peer.spawn result: %+v", spawnRes)
	}

	waitUntil(t, 5*time.Second, "client.Pool projects ephemeral cross-harness child WorkLogEntry and PeerMsgSpawn", func() bool {
		snap := pool.Snapshot()
		projChild, ok := snap.Sessions[child.ID]
		if !ok || projChild.ParentSessionID != parent.ID || !projChild.Ephemeral {
			return false
		}
		tlParent := snap.Timelines[parent.ID]
		tlChild := snap.Timelines[child.ID]
		if tlParent == nil || tlChild == nil {
			return false
		}
		hasSpawn := func(tl *client.SessionTimeline) bool {
			for _, m := range tl.PeerMessages {
				if m.ID == spawnRes.Message.ID && m.Kind == protocol.PeerMsgSpawn {
					return true
				}
			}
			return false
		}
		hasSubagentCard := false
		for _, wl := range tlParent.WorkLog {
			if wl.Kind == "subagent" && wl.Subagent != nil && wl.Subagent.ChildSessionID == child.ID && wl.Subagent.Ephemeral && wl.Subagent.Harness == protocol.HarnessOMP {
				hasSubagentCard = true
				break
			}
		}
		if !hasSpawn(tlParent) || !hasSpawn(tlChild) || !hasSubagentCard {
			return false
		}
		// Parent timeline presentation must surface the cross-harness Colleague Card
		// and suppress the duplicate outgoing PeerMsgSpawn card.
		for _, it := range client.BuildInterleavedTimeline(tlParent, parent.Harness, nil, false) {
			if it.Kind == client.TimelineKindPeer && it.PeerMessage != nil && it.PeerMessage.ID == spawnRes.Message.ID {
				return false
			}
		}
		return true
	})
}
