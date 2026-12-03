package daemon_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDaemonAndClientPoolEndToEndIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Start in-process skein-relay blind-forwarding server.
	hub := relay.NewHub(8)
	relayMux := http.NewServeMux()
	relayMux.Handle("/v1/route", relay.NewWSHandler(hub))
	relaySrv := httptest.NewServer(relayMux)
	defer relaySrv.Close()
	relayWSURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http") + "/v1/route"

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)
	drv := newMockDriver(protocol.HarnessCodex, true)

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:       homeDir,
		HostID:        "host-e2e",
		HostName:      "dev-station",
		LoopbackListen: "127.0.0.1:0",
		WSSListen:     "127.0.0.1:0",
		RelayURL:      relayWSURL,
		RelayAutoBind: true,
		WriteEndpoint: true,
		Drivers:       []adapter.Driver{drv},
	})

	// 1. Connect local Pool via ~/.skein/daemon.json discovery.
	localPool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer localPool.Close()

	hs, err := localPool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	if hs.Phase != client.PhaseLive || hs.ActiveMode != protocol.TransportLocal {
		t.Fatalf("expected PhaseLive/local, got %+v", hs)
	}

	// 2. Open repo project, create worktree, create session, run turn with client_msg_id + approval.
	proj, err := localPool.OpenProject(ctx, hs.Host.ID, repoRoot, "skein-e2e")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	wtDir := filepath.Join(t.TempDir(), "wt-e2e")
	wt, err := localPool.CreateWorktree(ctx, hs.Host.ID, client.CreateWorktreeParams{
		ProjectID: proj.ID,
		Name:      "e2e-branch",
		Branch:    "feat/e2e-pool",
		Path:      wtDir,
	})
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}

	sess, err := localPool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		Title:      "Pool E2E session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	cMsgID := "cmsg_e2e_01"
	if _, err := localPool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Verify client pool reconciliation",
	}, cMsgID); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	// Wait for ApprovalRequested in Pool projection.
	var pendingReq protocol.ApprovalRequest
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := localPool.Snapshot()
		if list := snap.Approvals[sess.ID]; len(list) > 0 {
			pendingReq = list[0]
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if pendingReq.ApprovalID == "" {
		t.Fatal("expected projected ApprovalRequest for session")
	}

	if err := localPool.RespondApproval(ctx, hs.Host.ID, protocol.RespondApprovalParams{
		ApprovalID: pendingReq.ApprovalID,
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	}); err != nil {
		t.Fatalf("RespondApproval: %v", err)
	}

	// Wait for turn completion and verify optimistic message reconciled to 0 pending optimistics.
	deadline = time.Now().Add(5 * time.Second)
	completed := false
	for time.Now().Before(deadline) {
		snap := localPool.Snapshot()
		tl := snap.Timelines[sess.ID]
		if tl != nil && len(tl.Optimistic) == 0 && len(tl.Messages) >= 2 {
			doneAssistant := false
			for _, m := range tl.Messages {
				if m.Role == protocol.RoleAssistant && !m.Streaming &&
					(strings.Contains(m.Content, "done:") || strings.Contains(m.Content, "approved(")) {
					doneAssistant = true
				}
			}
			if doneAssistant {
				completed = true
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !completed {
		t.Fatalf("timed out waiting for reconciled timeline; snap=%+v", localPool.Snapshot().Timelines[sess.ID])
	}

	// 3. Test live PTYConn roundtrip through Pool -> daemon /ws/pty/{id}.
	var cmdName string
	var cmdArgs []string
	if runtime.GOOS == "windows" {
		cmdName = "cmd.exe"
		cmdArgs = []string{"/k", "echo POOL_PTY_READY"}
	} else {
		cmdName = "/bin/sh"
		cmdArgs = []string{"-c", "echo POOL_PTY_READY; sleep 2"}
	}
	ptyConn, err := localPool.OpenPTY(ctx, hs.Host.ID, protocol.PTYOpenParams{
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		Command:    cmdName,
		Args:       cmdArgs,
		Cols:       80,
		Rows:       24,
	})
	if err != nil {
		t.Fatalf("OpenPTY: %v", err)
	}
	buf := make([]byte, 4096)
	readOut := ""
	ptyDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(ptyDeadline) {
		n, readErr := ptyConn.Read(buf)
		if n > 0 {
			readOut += string(buf[:n])
			if strings.Contains(readOut, "POOL_PTY_READY") {
				break
			}
		}
		if readErr != nil {
			break
		}
	}
	if !strings.Contains(readOut, "POOL_PTY_READY") {
		_ = ptyConn.Close()
		t.Fatalf("expected POOL_PTY_READY from PTYConn, got %q", readOut)
	}
	if err := ptyConn.Resize(100, 30); err != nil {
		_ = ptyConn.Close()
		t.Fatalf("PTYConn.Resize: %v", err)
	}
	_ = ptyConn.Close()

	// 4. Create PairingBundle on localPool, point WSSURL to closed port to force Relay fallback,
	// and connect a remote client.Pool verifying one-time pairing + after_seq catch-up!
	bundle, err := localPool.CreatePairInvite(ctx, hs.Host.ID)
	if err != nil {
		t.Fatalf("CreatePairInvite: %v", err)
	}
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()
	bundle.WSSURL = fmt.Sprintf("wss://%s/ws", deadAddr)

	// Ensure outbound relay host route is bound before dialing remotePool.
	routeDeadline := time.Now().Add(5 * time.Second)
	for hub.ActiveRoutes() == 0 && time.Now().Before(routeDeadline) {
		time.Sleep(20 * time.Millisecond)
	}

	remotePool := client.NewPool(client.PoolOptions{
		ClientName:     "pool-e2e-mobile",
		ClientPlatform: "android/arm64",
		WSSDialTimeout: 400 * time.Millisecond,
	})
	defer remotePool.Close()

	remoteHost, err := remotePool.RegisterPairingBundle(bundle)
	if err != nil {
		t.Fatalf("RegisterPairingBundle: %v", err)
	}
	if err := remotePool.ConnectHost(ctx, remoteHost.ID); err != nil {
		t.Fatalf("remotePool.ConnectHost (E2EE Relay fallback): %v", err)
	}

	remState, ok := remotePool.HostState(remoteHost.ID)
	if !ok || remState.Phase != client.PhaseLive || remState.ActiveMode != protocol.TransportRelay {
		t.Fatalf("expected remote PhaseLive over TransportRelay, got ok=%v state=%+v", ok, remState)
	}
	remSnap := remotePool.Snapshot()
	if remSnap.Sessions[sess.ID].Title != "Pool E2E session" {
		t.Fatalf("expected caught-up session over E2EE Relay, got %+v", remSnap.Sessions[sess.ID])
	}

	// Verify pairing appears in ListPairedClients via localPool and revokes cleanly.
	clients, err := localPool.ListPairedClients(ctx, hs.Host.ID)
	if err != nil || len(clients) == 0 {
		t.Fatalf("ListPairedClients: len=%d err=%v", len(clients), err)
	}
	if err := localPool.RevokePairedClient(ctx, hs.Host.ID, clients[0].ID); err != nil {
		t.Fatalf("RevokePairedClient: %v", err)
	}
	_ = srv
}
