package gui

import (
	"slices"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopStartupSilentDuringReplayHydrationAndOldEscalations(t *testing.T) {
	baseNow := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	curNow := baseNow

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
	})
	defer app.Close()
	app.SetNowFuncForTest(func() time.Time { return curNow })
	app.SetHeadlessWindowBlurredForTest(true) // Even while unfocused, startup must stay completely silent.
	app.SoundPlayer().ClearRecentCues()
	app.DesktopNotifier().ClearRecentNotifications()

	hostLocal := client.HostState{
		Host:  protocol.HostInfo{ID: "host-local", Name: "local", Mode: protocol.TransportLocal},
		Phase: client.PhaseSyncingSeq,
	}

	// 1. Multi-page PhaseSyncingSeq replay during startup:
	//    Page 1 has a running session; Page 2 transitions it to Idle, adds an errored session,
	//    and surfaces an old (>5m) pending approval. Must emit ZERO sounds and ZERO notifications.
	replayPage1 := client.StateSnapshot{
		Hosts: []client.HostState{hostLocal},
		Sessions: map[string]protocol.Session{
			"sess-hist-1": {
				ID:        "sess-hist-1",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Historical run",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionRunning,
			},
		},
	}
	app.emitLifecycleHooksFromSnapshot(replayPage1)

	oldApproval := protocol.ApprovalRequest{
		ApprovalID: "appr-old-1",
		SessionID:  "sess-hist-wait",
		Kind:       protocol.ApprovalCommand,
		Command:    "git push",
		CreatedAt:  baseNow.Add(-5 * time.Minute),
	}
	replayPage2 := client.StateSnapshot{
		Hosts: []client.HostState{hostLocal},
		Sessions: map[string]protocol.Session{
			"sess-hist-1": {
				ID:        "sess-hist-1",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Historical run",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionIdle,
			},
			"sess-hist-err": {
				ID:        "sess-hist-err",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Historical error",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionError,
			},
			"sess-hist-wait": {
				ID:        "sess-hist-wait",
				HostID:    "host-local",
				ProjectID: "proj-1",
				Title:     "Old pending approval",
				Harness:   protocol.HarnessCodex,
				Status:    protocol.SessionWaitingApproval,
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"sess-hist-wait": {oldApproval},
		},
	}
	app.setAllPendingApprovals([]pendingApprovalItem{{
		Request:      oldApproval,
		SessionID:    "sess-hist-wait",
		SessionTitle: "Old pending approval",
		HostID:       "host-local",
		Boundary:     protocol.BoundaryNetwork,
		CreatedAt:    oldApproval.CreatedAt,
	}})
	app.emitLifecycleHooksFromSnapshot(replayPage2)

	if cues := app.SoundPlayer().RecentCues(); len(cues) != 0 {
		t.Fatalf("PhaseSyncingSeq startup replay must play 0 sounds, got %v", cues)
	}
	if notifs := app.DesktopNotifier().RecentNotifications(); len(notifs) != 0 {
		t.Fatalf("PhaseSyncingSeq startup replay must emit 0 notifications, got %+v", notifs)
	}

	// 2. Multi-phase HydrateHostWorkspace (PhaseLive + Hydrating=true):
	//    Phase 1 loads projects; Phase 2 loads pre-existing approvals + errored sessions;
	//    Phase 3 loads pre-existing peer alerts; Phase 4 clears Hydrating=false.
	//    All phases and the final baseline commit snapshot must play 0 sounds and 0 notifications.
	hostHydrating := client.HostState{
		Host:      hostLocal.Host,
		Phase:     client.PhaseLive,
		Hydrating: true,
	}
	app.emitLifecycleHooksFromSnapshot(client.StateSnapshot{
		Hosts:    []client.HostState{hostHydrating},
		Projects: []protocol.Project{{ID: "proj-1", HostID: "host-local", Name: "skein"}},
	})

	oldApproval2 := protocol.ApprovalRequest{
		ApprovalID: "appr-old-2",
		SessionID:  "sess-hist-wait-2",
		Kind:       protocol.ApprovalCommand,
		Command:    "npm publish",
		CreatedAt:  baseNow.Add(-10 * time.Minute),
	}
	hydratedSnap := client.StateSnapshot{
		Hosts:    []client.HostState{hostHydrating},
		Projects: []protocol.Project{{ID: "proj-1", HostID: "host-local", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"sess-hist-1": {
				ID: "sess-hist-1", HostID: "host-local", ProjectID: "proj-1",
				Title: "Historical run", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
			},
			"sess-hist-err": {
				ID: "sess-hist-err", HostID: "host-local", ProjectID: "proj-1",
				Title: "Historical error", Harness: protocol.HarnessCodex, Status: protocol.SessionError,
			},
			"sess-hist-wait-2": {
				ID: "sess-hist-wait-2", HostID: "host-local", ProjectID: "proj-1",
				Title: "Old pending approval 2", Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"sess-hist-wait-2": {oldApproval2},
		},
		Timelines: map[string]*client.SessionTimeline{
			"sess-hist-1": {
				SessionID: "sess-hist-1",
				PeerMessages: []protocol.PeerMessage{{
					ID:            "pmsg-old-1",
					ProjectID:     "proj-1",
					FromSessionID: "sess-other",
					ToSessionID:   "sess-hist-1",
					Kind:          protocol.PeerMsgAlert,
					Body:          "Old peer alert before startup",
					CreatedAt:     baseNow.Add(-8 * time.Minute),
				}},
			},
		},
	}
	app.setAllPendingApprovals([]pendingApprovalItem{{
		Request:      oldApproval2,
		SessionID:    "sess-hist-wait-2",
		SessionTitle: "Old pending approval 2",
		HostID:       "host-local",
		Boundary:     protocol.BoundaryNetwork,
		CreatedAt:    oldApproval2.CreatedAt,
	}})
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)

	// Hydration completes -> Hydrating flips to false (baseline commit snapshot).
	hostLive := client.HostState{
		Host:      hostLocal.Host,
		Phase:     client.PhaseLive,
		Hydrating: false,
	}
	hydratedSnap.Hosts = []client.HostState{hostLive}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)

	// Even on the subsequent 1-second sidebar age tick, pre-existing >2m approvals must stay silent!
	curNow = curNow.Add(1 * time.Second)
	app.TickAttentionForTest(curNow)

	if cues := app.SoundPlayer().RecentCues(); len(cues) != 0 {
		t.Fatalf("startup hydration & pre-existing >120s approval must play 0 sounds, got %v", cues)
	}
	if notifs := app.DesktopNotifier().RecentNotifications(); len(notifs) != 0 {
		t.Fatalf("startup hydration & pre-existing >120s approval must emit 0 notifications, got %+v", notifs)
	}

	// 3. Connecting a second remote host AFTER local is already baselined must NOT fire
	//    sounds for the remote host's pre-existing errored sessions or initial disconnect failure.
	hostRemoteFailed := client.HostState{
		Host:      protocol.HostInfo{ID: "host-remote", Name: "remote-box", Mode: protocol.TransportWSS},
		Phase:     client.PhaseDisconnected,
		LastError: protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "initial dial failed", nil),
	}
	hydratedSnap.Hosts = []client.HostState{hostLive, hostRemoteFailed}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)

	hostRemoteHydrating := client.HostState{
		Host:      hostRemoteFailed.Host,
		Phase:     client.PhaseLive,
		Hydrating: true,
	}
	hydratedSnap.Hosts = []client.HostState{hostLive, hostRemoteHydrating}
	hydratedSnap.Sessions["sess-remote-err"] = protocol.Session{
		ID: "sess-remote-err", HostID: "host-remote", ProjectID: "proj-r",
		Title: "Remote old error", Harness: protocol.HarnessCodex, Status: protocol.SessionError,
	}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)

	hostRemoteLive := client.HostState{
		Host:      hostRemoteFailed.Host,
		Phase:     client.PhaseLive,
		Hydrating: false,
	}
	hydratedSnap.Hosts = []client.HostState{hostLive, hostRemoteLive}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)

	if cues := app.SoundPlayer().RecentCues(); len(cues) != 0 {
		t.Fatalf("remote host initial failure & hydration must play 0 sounds, got %v", cues)
	}
	if notifs := app.DesktopNotifier().RecentNotifications(); len(notifs) != 0 {
		t.Fatalf("remote host initial failure & hydration must emit 0 notifications, got %+v", notifs)
	}

	// 4. AFTER baseline completes, real live events MUST fire sounds (coalesced per pass)
	//    and clean manual disconnect (LastError == nil) stays silent while unexpected drop alerts.
	newAppr1 := protocol.ApprovalRequest{
		ApprovalID: "appr-live-1",
		SessionID:  "sess-hist-1",
		Kind:       protocol.ApprovalCommand,
		Command:    "rm -rf tmp",
		CreatedAt:  curNow,
	}
	newAppr2 := protocol.ApprovalRequest{
		ApprovalID: "appr-live-2",
		SessionID:  "sess-hist-1",
		Kind:       protocol.ApprovalCommand,
		Command:    "curl https://example.com",
		CreatedAt:  curNow,
	}
	hydratedSnap.Approvals["sess-hist-1"] = []protocol.ApprovalRequest{newAppr1, newAppr2}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)

	cues := app.SoundPlayer().RecentCues()
	if len(cues) != 1 || cues[0] != SoundCueNeedsInput {
		t.Fatalf("two simultaneous live approvals should coalesce to 1 SoundCueNeedsInput, got %v", cues)
	}

	// Clean manual disconnect (LastError == nil) must NOT play SoundCueAttention.
	app.SoundPlayer().ClearRecentCues()
	hydratedSnap.Hosts = []client.HostState{
		hostLive,
		{Host: hostRemoteLive.Host, Phase: client.PhaseDisconnected, LastError: nil},
	}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)
	if cues := app.SoundPlayer().RecentCues(); len(cues) != 0 {
		t.Fatalf("clean manual disconnect (LastError==nil) must play 0 sounds, got %v", cues)
	}

	// Unexpected disconnect from live (LastError != nil) DOES play SoundCueAttention.
	hydratedSnap.Hosts = []client.HostState{
		{
			Host:      hostLive.Host,
			Phase:     client.PhaseDisconnected,
			LastError: protocol.NewRPCError(protocol.CodeRelayError, protocol.ErrRelayUnreachable, "socket dropped", nil),
		},
		{Host: hostRemoteLive.Host, Phase: client.PhaseDisconnected, LastError: nil},
	}
	app.emitLifecycleHooksFromSnapshot(hydratedSnap)
	if !slices.Contains(app.SoundPlayer().RecentCues(), SoundCueAttention) {
		t.Fatalf("unexpected live disconnect expected SoundCueAttention, got %v", app.SoundPlayer().RecentCues())
	}
}
