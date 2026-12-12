package daemon_test

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDaemonAndClientPoolEndToEndIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Start in-process mock yetone/alma-relay blind-forwarding server.
	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayURL := relaySrv.URL()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)
	drv := newMockDriver(protocol.HarnessCodex, true)

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-e2e",
		HostName:       "dev-station",
		LoopbackListen: "127.0.0.1:0",
		WSSListen:      "127.0.0.1:0",
		RelayURL:       relayURL,
		RelayAutoBind:  true,
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{drv},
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

	// Ensure outbound alma-relay host agent is registered before dialing remotePool.
	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for outbound alma-relay agent registration")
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

func TestDaemonDeleteSessionSequenceGapAllowsFreshClientConnectLocal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)
	drv := newMockDriver(protocol.HarnessCodex, true)

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-gap-e2e",
		HostName:       "dev-gap-station",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{drv},
	})

	seedPool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer seedPool.Close()

	hs, err := seedPool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("seed ConnectLocal: %v", err)
	}

	proj, err := seedPool.OpenProject(ctx, hs.Host.ID, repoRoot, "gap-repo")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	// Create 3 sessions so deleting #1 creates a head seq gap and deleting #3 creates a tail seq gap.
	s1, err := seedPool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "First session (will be deleted)",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	})
	if err != nil {
		t.Fatalf("CreateSession s1: %v", err)
	}
	s2, err := seedPool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "Surviving middle session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	})
	if err != nil {
		t.Fatalf("CreateSession s2: %v", err)
	}
	s3, err := seedPool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "Last session (will be deleted)",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	})
	if err != nil {
		t.Fatalf("CreateSession s3: %v", err)
	}

	// Delete s1 and s3 to cascade-delete their session_events and leave head + tail seq gaps.
	if err := seedPool.DeleteSession(ctx, hs.Host.ID, s1.ID); err != nil {
		t.Fatalf("DeleteSession s1: %v", err)
	}
	if err := seedPool.DeleteSession(ctx, hs.Host.ID, s3.ID); err != nil {
		t.Fatalf("DeleteSession s3: %v", err)
	}

	replayCheck, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{AfterSeq: 0, Limit: 500})
	if err != nil {
		t.Fatalf("Store.ReplayEvents: %v", err)
	}
	if !replayCheck.Compacted {
		t.Fatalf("expected Store.ReplayEvents to report Compacted=true")
	}
	if len(replayCheck.Events) == 0 || replayCheck.Events[0].Seq <= 1 {
		t.Fatalf("expected deleted first session to create head seq gap (>1), got %+v", replayCheck.Events)
	}

	// Now simulate a freshly launched desktop client connecting with localLastSeq=0.
	freshPool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer freshPool.Close()

	freshHS, err := freshPool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("fresh ConnectLocal failed across deleted-session seq gap: %v", err)
	}
	if freshHS.Phase != client.PhaseLive || !freshHS.Host.Connected {
		t.Fatalf("expected fresh client PhaseLive, got %+v", freshHS)
	}
	if freshHS.SyncLocalSeq < replayCheck.CurrentSeq {
		t.Fatalf("expected fresh SyncLocalSeq >= %d (crossed tail gap), got %d", replayCheck.CurrentSeq, freshHS.SyncLocalSeq)
	}
	if err := freshPool.HydrateHostWorkspace(ctx, freshHS.Host.ID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}
	snap := freshPool.Snapshot()
	if snap.Sessions[s2.ID].Title != "Surviving middle session" {
		t.Fatalf("expected surviving session %q in fresh snapshot, got %+v", s2.ID, snap.Sessions)
	}

	// Opening another local project must succeed immediately on the live local host.
	repoRoot2 := initGitRepo(t)
	proj2, err := freshPool.OpenProject(ctx, freshHS.Host.ID, repoRoot2, "second-local-repo")
	if err != nil {
		t.Fatalf("OpenProject on fresh connected client failed: %v", err)
	}
	if proj2.ID == "" {
		t.Fatal("expected non-empty opened project ID")
	}
}
