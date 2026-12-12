package client_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPeerEventsProjectionDeepCopyAndOverlapsForSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-peer", "peer-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var peerEventCount atomic.Int32
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		OnEvent: func(_ string, env protocol.EventEnvelope) {
			switch env.Type {
			case protocol.EventPeerMessage,
				protocol.EventPeerPresenceUpdated,
				protocol.EventPeerOverlapUpdated,
				protocol.EventPeerPolicyUpdated:
				peerEventCount.Add(1)
			}
		},
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-peer",
		Name:    "peer-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-peer"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	mock.appendEvent("sess-a", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-a",
		ProjectID: "proj-1",
		HostID:    "host-peer",
		Title:     "Alpha",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: now,
		UpdatedAt: now,
	})
	mock.appendEvent("sess-b", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-b",
		ProjectID: "proj-1",
		HostID:    "host-peer",
		Title:     "Beta",
		Harness:   protocol.HarnessOpenCode,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	})
	mock.appendEvent("sess-c", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-c",
		ProjectID: "proj-1",
		HostID:    "host-peer",
		Title:     "Gamma",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	})

	// 1. EventPeerMessage: direct message projects to both sender & recipient and deduplicates by ID.
	readTS := now.Add(2 * time.Second)
	directMsg := protocol.PeerMessage{
		ID:            "pmsg-1",
		ProjectID:     "proj-1",
		FromSessionID: "sess-a",
		FromTitle:     "Alpha",
		ToSessionID:   "sess-b",
		ToTitle:       "Beta",
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Are you modifying router.go?",
		Artifacts:     []string{"internal/daemon/router.go"},
		CreatedAt:     now.Add(1 * time.Second),
	}
	mock.appendEvent("sess-b", "", protocol.EventPeerMessage, protocol.PeerMessagePayload{Message: directMsg})

	// Re-emit same message ID with ReadAt populated to verify deduplication and in-place update.
	directMsgUpdated := directMsg
	directMsgUpdated.ReadAt = &readTS
	mock.appendEvent("sess-b", "", protocol.EventPeerMessage, protocol.PeerMessagePayload{Message: directMsgUpdated})

	// Broadcast message (ToSessionID == "") projects to all sessions in proj-1.
	broadcastMsg := protocol.PeerMessage{
		ID:            "pmsg-2",
		ProjectID:     "proj-1",
		FromSessionID: "sess-c",
		FromTitle:     "Gamma",
		Kind:          protocol.PeerMsgInfo,
		Body:          "Finished schema migration",
		CreatedAt:     now.Add(3 * time.Second),
	}
	mock.appendEvent("", "", protocol.EventPeerMessage, protocol.PeerMessagePayload{Message: broadcastMsg})

	// 2. EventPeerPresenceUpdated: projects PeerPresences keyed by sessionID.
	mock.appendEvent("", "", protocol.EventPeerPresenceUpdated, protocol.PeerPresenceUpdatedPayload{
		ProjectID: "proj-1",
		Peers: []protocol.PeerPresence{
			{
				SessionID:    "sess-a",
				ProjectID:    "proj-1",
				Title:        "Alpha",
				Harness:      protocol.HarnessCodex,
				Status:       protocol.SessionRunning,
				TouchedFiles: []string{"internal/client/pool.go"},
				ClaimedPaths: []string{"internal/client/**"},
				LastSeq:      10,
				UpdatedAt:    now,
			},
			{
				SessionID:    "sess-b",
				ProjectID:    "proj-1",
				Title:        "Beta",
				Harness:      protocol.HarnessOpenCode,
				Status:       protocol.SessionIdle,
				TouchedFiles: []string{"internal/client/pool.go", "README.md"},
				LastSeq:      11,
				UpdatedAt:    now,
			},
		},
	})

	// 3. EventPeerOverlapUpdated: projects PeerOverlaps[projectID] in deterministic order.
	mock.appendEvent("", "", protocol.EventPeerOverlapUpdated, protocol.PeerOverlapUpdatedPayload{
		ProjectID: "proj-1",
		Overlaps: []protocol.FileOverlap{
			{
				ProjectID:     "proj-1",
				FilePath:      "z_file.go",
				SessionIDs:    []string{"sess-a", "sess-b"},
				SessionTitles: []string{"Alpha", "Beta"},
				Branches:      []string{"feat/a", "feat/b"},
				SameWorktree:  false,
				DetectedAt:    now,
			},
			{
				ProjectID:     "proj-1",
				FilePath:      "a_file.go",
				SessionIDs:    []string{"sess-a", "sess-c"},
				SessionTitles: []string{"Alpha", "Gamma"},
				Branches:      []string{"feat/a", "feat/a"},
				SameWorktree:  true,
				DetectedAt:    now,
			},
			{
				ProjectID:     "proj-1",
				FilePath:      "b_only_bc.go",
				SessionIDs:    []string{"sess-b", "sess-c"},
				SessionTitles: []string{"Beta", "Gamma"},
				Branches:      []string{"feat/b", "feat/c"},
				SameWorktree:  false,
				DetectedAt:    now,
			},
		},
	})

	// 4. EventPeerPolicyUpdated: both host-level (empty ProjectID) and project-level policies.
	hostPolicy := protocol.DefaultPeerPolicy()
	hostPolicy.Policy = protocol.PeerPolicyAskOnWake
	mock.appendEvent("", "", protocol.EventPeerPolicyUpdated, protocol.PeerPolicyUpdatedPayload{
		Policy: hostPolicy,
	})
	projPolicy := protocol.DefaultPeerPolicy()
	projPolicy.Policy = protocol.PeerPolicyAutoCollaborate
	projPolicy.SteerOnConflict = true
	mock.appendEvent("", "", protocol.EventPeerPolicyUpdated, protocol.PeerPolicyUpdatedPayload{
		ProjectID: "proj-1",
		Policy:    projPolicy,
	})

	waitForCondition(t, 2*time.Second, func() bool {
		return peerEventCount.Load() == 7
	})

	snap := pool.Snapshot()

	// Verify deduplicated direct + broadcast peer messages on timelines.
	if got := snap.Timelines["sess-a"].PeerMessages; len(got) != 2 || got[0].ID != "pmsg-1" || got[0].ReadAt == nil || got[1].ID != "pmsg-2" {
		t.Fatalf("unexpected sess-a PeerMessages: %+v", got)
	}
	if got := snap.Timelines["sess-b"].PeerMessages; len(got) != 2 || got[0].ID != "pmsg-1" || got[1].ID != "pmsg-2" {
		t.Fatalf("unexpected sess-b PeerMessages: %+v", got)
	}
	if got := snap.Timelines["sess-c"].PeerMessages; len(got) != 1 || got[0].ID != "pmsg-2" {
		t.Fatalf("unexpected sess-c PeerMessages: %+v", got)
	}

	// Verify PeerPresences.
	if len(snap.PeerPresences) != 2 || snap.PeerPresences["sess-a"].Title != "Alpha" || snap.PeerPresences["sess-b"].Title != "Beta" {
		t.Fatalf("unexpected PeerPresences: %+v", snap.PeerPresences)
	}

	// Verify OverlapsForSession returns stable file-sorted matches only for the requested session.
	overlapsA := snap.OverlapsForSession("sess-a")
	if len(overlapsA) != 2 || overlapsA[0].FilePath != "a_file.go" || overlapsA[1].FilePath != "z_file.go" {
		t.Fatalf("unexpected OverlapsForSession(sess-a): %+v", overlapsA)
	}
	overlapsB := snap.OverlapsForSession("sess-b")
	if len(overlapsB) != 2 || overlapsB[0].FilePath != "b_only_bc.go" || overlapsB[1].FilePath != "z_file.go" {
		t.Fatalf("unexpected OverlapsForSession(sess-b): %+v", overlapsB)
	}
	if got := snap.OverlapsForSession("unknown-sess"); len(got) != 0 {
		t.Fatalf("expected no overlaps for unknown session, got %+v", got)
	}

	// Verify PeerPolicies & PeerPolicyForProject fallback.
	if got, ok := snap.PeerPolicies["host-peer"]; !ok || got.Policy != protocol.PeerPolicyAskOnWake {
		t.Fatalf("unexpected host-level PeerPolicy: %+v ok=%v", got, ok)
	}
	if got, ok := snap.PeerPolicies["proj-1"]; !ok || got.Policy != protocol.PeerPolicyAutoCollaborate || !got.SteerOnConflict {
		t.Fatalf("unexpected proj-1 PeerPolicy: %+v ok=%v", got, ok)
	}
	if got, ok := snap.PeerPolicyForProject("host-peer", "proj-1"); !ok || got.Policy != protocol.PeerPolicyAutoCollaborate {
		t.Fatalf("PeerPolicyForProject(proj-1) = %+v ok=%v", got, ok)
	}
	if got, ok := snap.PeerPolicyForProject("host-peer", "proj-other"); !ok || got.Policy != protocol.PeerPolicyAskOnWake {
		t.Fatalf("PeerPolicyForProject(fallback host) = %+v ok=%v", got, ok)
	}

	// Verify strict deep-copy isolation on StateSnapshot & OverlapsForSession return values.
	snap.Timelines["sess-a"].PeerMessages[0].Artifacts[0] = "mutated-artifact"
	*snap.Timelines["sess-a"].PeerMessages[0].ReadAt = time.Unix(0, 0).UTC()
	snap.PeerPresences["sess-a"].TouchedFiles[0] = "mutated-touched"
	snap.PeerPresences["sess-a"].ClaimedPaths[0] = "mutated-claim"
	snap.PeerOverlaps["proj-1"][0].SessionIDs[0] = "mutated-sid"
	overlapsA[0].FilePath = "mutated-path"
	delete(snap.PeerPolicies, "proj-1")

	fresh := pool.Snapshot()
	if fresh.Timelines["sess-a"].PeerMessages[0].Artifacts[0] != "internal/daemon/router.go" {
		t.Fatal("PeerMessages.Artifacts was not deep-copied")
	}
	if !fresh.Timelines["sess-a"].PeerMessages[0].ReadAt.Equal(readTS) {
		t.Fatal("PeerMessages.ReadAt was not deep-copied")
	}
	if fresh.PeerPresences["sess-a"].TouchedFiles[0] != "internal/client/pool.go" || fresh.PeerPresences["sess-a"].ClaimedPaths[0] != "internal/client/**" {
		t.Fatal("PeerPresences slices were not deep-copied")
	}
	if fresh.PeerOverlaps["proj-1"][0].SessionIDs[0] != "sess-a" || fresh.OverlapsForSession("sess-a")[0].FilePath != "a_file.go" {
		t.Fatal("PeerOverlaps was not deep-copied")
	}
	if fresh.PeerPolicies["proj-1"].Policy != protocol.PeerPolicyAutoCollaborate {
		t.Fatal("PeerPolicies map was not deep-copied")
	}

	// Verify EventPeerPresenceUpdated replaces departed peers for the project.
	mock.appendEvent("", "", protocol.EventPeerPresenceUpdated, protocol.PeerPresenceUpdatedPayload{
		ProjectID: "proj-1",
		Peers: []protocol.PeerPresence{
			{SessionID: "sess-a", ProjectID: "proj-1", Title: "Alpha", Status: protocol.SessionIdle},
		},
	})
	waitForCondition(t, 2*time.Second, func() bool {
		return len(pool.Snapshot().PeerPresences) == 1
	})
	if _, stillHasB := pool.Snapshot().PeerPresences["sess-b"]; stillHasB {
		t.Fatal("expected departed sess-b removed from PeerPresences on project presence update")
	}
}

func TestPoolPeerRPCWrappersHydrationDegradationAndCleanup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-prpc", "prpc-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-prpc",
		Name:    "prpc-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-prpc"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. Graceful degradation when daemon does not implement peer.* RPC methods (MethodNotFound).
	proj, err := pool.OpenProject(ctx, "host-prpc", "/workspace/peer-demo", "peer-demo")
	if err != nil {
		t.Fatalf("OpenProject without peer.* support failed: %v", err)
	}
	if projs, err := pool.ListProjects(ctx, "host-prpc"); err != nil || len(projs) != 1 {
		t.Fatalf("ListProjects without peer.* support failed: len=%d err=%v", len(projs), err)
	}
	pool.RefreshHostPeers(ctx, "host-prpc")
	if len(pool.Snapshot().PeerPolicies) != 0 || len(pool.Snapshot().PeerPresences) != 0 {
		t.Fatalf("expected empty peer projections when daemon lacks peer.* RPCs")
	}

	// 2. Enable peer.* RPC handlers on mock server.
	var (
		mu          sync.Mutex
		hostPol     = protocol.DefaultPeerPolicy()
		projectPols = map[string]protocol.PeerPolicy{}
	)
	now := time.Now().UTC().Truncate(time.Millisecond)

	mock.mu.Lock()
	mock.onPeerPolicyGet = func(p protocol.PeerPolicyGetParams) (any, *protocol.RPCError) {
		mu.Lock()
		defer mu.Unlock()
		if p.ProjectID != "" {
			if pol, ok := projectPols[p.ProjectID]; ok {
				return protocol.PeerPolicyGetResult{ProjectID: p.ProjectID, Policy: pol, Inherited: false}, nil
			}
			return protocol.PeerPolicyGetResult{ProjectID: p.ProjectID, Policy: hostPol, Inherited: true}, nil
		}
		return protocol.PeerPolicyGetResult{Policy: hostPol, Inherited: false}, nil
	}
	mock.onPeerPolicySet = func(p protocol.PeerPolicySetParams) (any, *protocol.RPCError) {
		mu.Lock()
		defer mu.Unlock()
		base := hostPol
		if p.ProjectID != "" {
			if existing, ok := projectPols[p.ProjectID]; ok {
				base = existing
			}
		}
		if p.Policy != nil {
			base.Policy = *p.Policy
		}
		if p.Ambient != nil {
			base.Ambient = *p.Ambient
		}
		if p.SteerOnConflict != nil {
			base.SteerOnConflict = *p.SteerOnConflict
		}
		if p.MaxHopDepth != nil {
			base.MaxHopDepth = *p.MaxHopDepth
		}
		if p.TokenCap != nil {
			base.TokenCap = *p.TokenCap
		}
		if p.WakeCooldownSec != nil {
			base.WakeCooldownSec = *p.WakeCooldownSec
		}
		if p.ProjectID == "" {
			hostPol = base
		} else {
			projectPols[p.ProjectID] = base
		}
		return protocol.PeerPolicySetResult{ProjectID: p.ProjectID, Policy: base}, nil
	}
	mock.onPeerList = func(p protocol.PeerListParams) (protocol.PeerListResult, *protocol.RPCError) {
		mu.Lock()
		pol := hostPol
		if override, ok := projectPols[p.ProjectID]; ok {
			pol = override
		}
		mu.Unlock()
		return protocol.PeerListResult{
			ProjectID: p.ProjectID,
			Peers: []protocol.PeerPresence{
				{SessionID: "sess-1", ProjectID: p.ProjectID, Title: "S1", Status: protocol.SessionRunning, TouchedFiles: []string{"shared.go"}},
				{SessionID: "sess-2", ProjectID: p.ProjectID, Title: "S2", Status: protocol.SessionRunning, TouchedFiles: []string{"shared.go"}},
				{SessionID: "sess-3", ProjectID: p.ProjectID, Title: "S3", Status: protocol.SessionIdle, TouchedFiles: []string{"shared.go"}},
			},
			Overlaps: []protocol.FileOverlap{
				{
					ProjectID:     p.ProjectID,
					FilePath:      "shared.go",
					SessionIDs:    []string{"sess-1", "sess-2", "sess-3"},
					SessionTitles: []string{"S1", "S2", "S3"},
					Branches:      []string{"b1", "b2", "b3"},
					SameWorktree:  false,
					DetectedAt:    now,
				},
				{
					ProjectID:     p.ProjectID,
					FilePath:      "pair.go",
					SessionIDs:    []string{"sess-1", "sess-2"},
					SessionTitles: []string{"S1", "S2"},
					Branches:      []string{"b1", "b2"},
					SameWorktree:  true,
					DetectedAt:    now,
				},
			},
			Policy: pol,
		}, nil
	}
	mock.onPeerMessages = func(p protocol.PeerMessagesParams) (protocol.PeerMessagesResult, *protocol.RPCError) {
		return protocol.PeerMessagesResult{
			Messages: []protocol.PeerMessage{
				{
					ID:            "pm-new",
					ProjectID:     proj.ID,
					FromSessionID: "sess-2",
					ToSessionID:   "sess-1",
					Kind:          protocol.PeerMsgAnswer,
					Body:          "Second message (newest-first from store)",
					CreatedAt:     now.Add(2 * time.Second),
				},
				{
					ID:            "pm-old",
					ProjectID:     proj.ID,
					FromSessionID: "sess-1",
					ToSessionID:   "sess-2",
					Kind:          protocol.PeerMsgQuestion,
					Body:          "First message",
					CreatedAt:     now.Add(1 * time.Second),
				},
			},
			UnreadCount: 1,
		}, nil
	}
	mock.mu.Unlock()

	// 3. GetPeerPolicy & SetPeerPolicy (host-level + project-level).
	gotHostPol, err := pool.GetPeerPolicy(ctx, "host-prpc", "")
	if err != nil || gotHostPol.Policy != protocol.PeerPolicyAutoCollaborate || !gotHostPol.SteerOnConflict {
		t.Fatalf("GetPeerPolicy(host) = %+v err=%v", gotHostPol, err)
	}
	askMode := protocol.PeerPolicyAskOnWake
	steer := false
	updatedProjPol, err := pool.SetPeerPolicy(ctx, "host-prpc", protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          &askMode,
		SteerOnConflict: &steer,
	})
	if err != nil || updatedProjPol.Policy != protocol.PeerPolicyAskOnWake || updatedProjPol.SteerOnConflict {
		t.Fatalf("SetPeerPolicy(proj) = %+v err=%v", updatedProjPol, err)
	}
	snap := pool.Snapshot()
	if snap.PeerPolicies["host-prpc"].Policy != protocol.PeerPolicyAutoCollaborate || snap.PeerPolicies[proj.ID].Policy != protocol.PeerPolicyAskOnWake {
		t.Fatalf("unexpected projected PeerPolicies: %+v", snap.PeerPolicies)
	}

	// 4. ListPeers hydrates PeerPresences, PeerOverlaps, and PeerPolicies (and deep-clones return).
	peerRes, err := pool.ListPeers(ctx, "host-prpc", protocol.PeerListParams{ProjectID: proj.ID, IncludeSelf: true})
	if err != nil || len(peerRes.Peers) != 3 || len(peerRes.Overlaps) != 2 {
		t.Fatalf("ListPeers = %+v err=%v", peerRes, err)
	}
	peerRes.Peers[0].Title = "mutated"
	if pool.Snapshot().PeerPresences["sess-1"].Title != "S1" {
		t.Fatal("ListPeers return value aliased internal projection")
	}

	// 5. ListPeerMessages hydrates timelines in chronological order and deduplicates on repeated calls.
	msgRes, err := pool.ListPeerMessages(ctx, "host-prpc", protocol.PeerMessagesParams{SessionID: "sess-1", Limit: 50})
	if err != nil || len(msgRes.Messages) != 2 || msgRes.UnreadCount != 1 {
		t.Fatalf("ListPeerMessages = %+v err=%v", msgRes, err)
	}
	if _, err := pool.ListPeerMessages(ctx, "host-prpc", protocol.PeerMessagesParams{SessionID: "sess-1", Limit: 50}); err != nil {
		t.Fatalf("second ListPeerMessages: %v", err)
	}
	tl1 := pool.Snapshot().Timelines["sess-1"]
	if len(tl1.PeerMessages) != 2 || tl1.PeerMessages[0].ID != "pm-old" || tl1.PeerMessages[1].ID != "pm-new" {
		t.Fatalf("expected deduplicated chronological PeerMessages, got %+v", tl1.PeerMessages)
	}

	// 6. ArchiveSession cleans up PeerPresences[sess-1] and trims sess-1 from PeerOverlaps
	// (dropping 2-way pair.go overlap, keeping 3-way shared.go overlap for sess-2 & sess-3).
	if err := pool.ArchiveSession(ctx, "host-prpc", "sess-1", true); err != nil {
		t.Fatalf("ArchiveSession: %v", err)
	}
	snapAfterArchive := pool.Snapshot()
	if _, exists := snapAfterArchive.PeerPresences["sess-1"]; exists {
		t.Fatal("expected sess-1 removed from PeerPresences after ArchiveSession")
	}
	ovsAfterArchive := snapAfterArchive.PeerOverlaps[proj.ID]
	if len(ovsAfterArchive) != 1 || ovsAfterArchive[0].FilePath != "shared.go" || len(ovsAfterArchive[0].SessionIDs) != 2 {
		t.Fatalf("unexpected PeerOverlaps after archiving sess-1: %+v", ovsAfterArchive)
	}

	// 7. RefreshHostPeers re-hydrates peer state cleanly, and RemoveProject wipes project peer state.
	pool.RefreshHostPeers(ctx, "host-prpc")
	if len(pool.Snapshot().PeerPresences) != 3 || len(pool.Snapshot().PeerOverlaps[proj.ID]) != 2 {
		t.Fatalf("RefreshHostPeers did not re-hydrate peer state: pres=%d ovs=%d",
			len(pool.Snapshot().PeerPresences), len(pool.Snapshot().PeerOverlaps[proj.ID]))
	}
	if err := pool.RemoveProject(ctx, "host-prpc", proj.ID); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}
	snapAfterRemoveProj := pool.Snapshot()
	if len(snapAfterRemoveProj.PeerOverlaps[proj.ID]) != 0 || len(snapAfterRemoveProj.PeerPresences) != 0 {
		t.Fatalf("expected project peer overlaps & presences cleared after RemoveProject: ovs=%+v pres=%+v",
			snapAfterRemoveProj.PeerOverlaps, snapAfterRemoveProj.PeerPresences)
	}
	if _, hasProjPol := snapAfterRemoveProj.PeerPolicies[proj.ID]; hasProjPol {
		t.Fatal("expected project PeerPolicy removed after RemoveProject")
	}
	if _, hasHostPol := snapAfterRemoveProj.PeerPolicies["host-prpc"]; !hasHostPol {
		t.Fatal("expected host-level PeerPolicy retained after RemoveProject")
	}

	// 8. RemoveHost clears host-level PeerPolicy.
	if err := pool.RemoveHost("host-prpc"); err != nil {
		t.Fatalf("RemoveHost: %v", err)
	}
	if _, hasHostPol := pool.Snapshot().PeerPolicies["host-prpc"]; hasHostPol {
		t.Fatal("expected host-level PeerPolicy removed after RemoveHost")
	}
}
