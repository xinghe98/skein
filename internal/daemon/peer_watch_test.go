package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPeerScopedWakeLeaseReplyAndHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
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
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "lease-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessA, sessB, sessUnrelated protocol.Session
	for _, spec := range []struct {
		dst   *protocol.Session
		title string
	}{
		{&sessA, "Perf-Refactor"},
		{&sessB, "Swipe-Back"},
		{&sessUnrelated, "Old-Unrelated-Chat"},
	} {
		if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: proj.ID, Title: spec.title, Harness: protocol.HarnessCodex,
		}, spec.dst); err != nil {
			t.Fatalf("create %s: %v", spec.title, err)
		}
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	hU := drv.HandleForSession(sessUnrelated.ID)
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	peerB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])

	// Start working turns on both A and B.
	hA.SetHoldTurns(true)
	hB.SetHoldTurns(true)
	t.Cleanup(func() {
		hA.SetHoldTurns(false)
		hA.ReleaseAllTurns()
		hB.SetHoldTurns(false)
		hB.ReleaseAllTurns()
	})
	var tA, tB daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Optimize animation"},
	}, &tA); err != nil {
		t.Fatalf("turn.start A: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessB.ID, Prompt: "Coordinate swipe-back"},
	}, &tB); err != nil {
		t.Fatalf("turn.start B: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// 1. B messages working A ("ping me when done") -> automatically grants A -> B one-shot wake lease.
	var msgFromB protocol.PeerSendResult
	if err := peerB.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessA.ID,
		Kind:        protocol.PeerMsgAnswer,
		Body:        "Agreed! Ping me when perf refactor is done.",
	}, &msgFromB); err != nil {
		t.Fatalf("peer.send B->A: %v", err)
	}

	// 2. B ends its turn and goes idle (the classic deadlock state!).
	hB.SetHoldTurns(false)
	hB.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessB.ID, tB.TurnID)
	srv.PeerPresence().Sync(ctx)
	turnsBBefore := len(hB.TurnRequests())

	// 3. Unrelated idle session MUST still be rejected with ERR_PEER_TARGET_NOT_WORKING!
	var unrelatedRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessUnrelated.ID,
		Kind:        protocol.PeerMsgAnswer,
		Body:        "should never disturb unrelated idle session",
		Wake:        true,
	}, &unrelatedRes); !protocol.IsErrorCode(err, protocol.ErrPeerTargetNotWorking) {
		t.Fatalf("expected ERR_PEER_TARGET_NOT_WORKING for unrelated idle session, got res=%+v err=%v", unrelatedRes, err)
	}
	if len(hU.TurnRequests()) != 0 {
		t.Fatalf("unrelated idle session was woken unexpectedly: %d turns", len(hU.TurnRequests()))
	}

	// 4. A finishes its work and sends --wake --reply-to back to idle B -> SUCCEEDS and wakes B!
	var wakeRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID,
		Kind:        protocol.PeerMsgAnswer,
		ReplyToID:   msgFromB.Message.ID,
		Body:        "Perf refactor landed! Ready for your swipe-back changes.",
		Wake:        true,
	}, &wakeRes); err != nil {
		t.Fatalf("expected leased reply wake A->idle B to succeed, got %v", err)
	}
	if !wakeRes.Woke {
		t.Fatalf("expected wakeRes.Woke=true, got %+v", wakeRes)
	}
	waitForCondition(t, 4*time.Second, "sessB receives woken turn from A", func() bool {
		return len(hB.TurnRequests()) == turnsBBefore+1
	})
	lastTurnB := hB.TurnRequests()[turnsBBefore]
	if !strings.Contains(lastTurnB.Prompt, "Perf refactor landed!") {
		t.Fatalf("woken turn on B missing handoff message: %q", lastTurnB.Prompt)
	}

	// Wait for B's woken turn to finish so B is idle again (B did NOT send another message to A).
	waitForCondition(t, 4*time.Second, "sessB returns to idle after woken turn", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessB.ID)
	})
	srv.PeerPresence().Sync(ctx)

	// 5. One-shot lease was consumed: a SECOND wake attempt from A -> idle B MUST fail with ERR_PEER_TARGET_NOT_WORKING!
	var secondRes protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID,
		Kind:        protocol.PeerMsgHandoff,
		Body:        "second unleased ping must be blocked",
		Wake:        true,
	}, &secondRes); !protocol.IsErrorCode(err, protocol.ErrPeerTargetNotWorking) {
		t.Fatalf("expected second unleased wake A->idle B to fail with ERR_PEER_TARGET_NOT_WORKING, got res=%+v err=%v", secondRes, err)
	}
}

func TestPeerWatchAsyncWakesCallerOnTargetCompletionAndReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	autoPol := protocol.DefaultPeerPolicy()
	autoPol.Policy = protocol.PeerPolicyAutoCollaborate
	autoPol.WakeCooldownSec = 0

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		PeerPolicy:         &autoPol,
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo1 := initGitRepo(t)
	repo2 := initGitRepo(t)

	var proj1, proj2 daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo1, Name: "watch-p1"}, &proj1); err != nil {
		t.Fatalf("project.open p1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo2, Name: "watch-p2"}, &proj2); err != nil {
		t.Fatalf("project.open p2: %v", err)
	}

	var sessA, sessB, sessOtherProj protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Target-A", Harness: protocol.HarnessCodex,
	}, &sessA); err != nil {
		t.Fatalf("create A: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj1.ID, Title: "Watcher-B", Harness: protocol.HarnessCodex,
	}, &sessB); err != nil {
		t.Fatalf("create B: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj2.ID, Title: "Other-Proj", Harness: protocol.HarnessCodex,
	}, &sessOtherProj); err != nil {
		t.Fatalf("create Other-Proj: %v", err)
	}

	hA := drv.HandleForSession(sessA.ID)
	hB := drv.HandleForSession(sessB.ID)
	peerB := dialLocalRPC(t, ctx, srv, hB.extraEnv["SKEIN_PEER_TOKEN"])

	// 1. Guardrails: cross-project and self-watch rejected.
	var badWatch protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessOtherProj.ID,
	}, &badWatch); !protocol.IsErrorCode(err, protocol.ErrPeerScopeDenied) {
		t.Fatalf("expected ERR_PEER_SCOPE_DENIED for cross-project watch, got %v", err)
	}
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessB.ID,
	}, &badWatch); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ERR_INVALID_PARAMS for self-watch, got %v", err)
	}

	// 2. Watching an already-idle target returns AlreadyMatched=true immediately.
	var alreadyRes protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessA.ID,
		Until:           "idle",
	}, &alreadyRes); err != nil {
		t.Fatalf("peer.watch already idle: %v", err)
	}
	if !alreadyRes.AlreadyMatched || alreadyRes.Wait == nil || !alreadyRes.Wait.Matched {
		t.Fatalf("expected AlreadyMatched=true with Wait result, got %+v", alreadyRes)
	}

	// 3. Start running turn on A; B arms peer.watch(until=idle, note=...) and ends its own turn -> goes idle!
	hA.SetHoldTurns(true)
	t.Cleanup(func() {
		hA.SetHoldTurns(false)
		hA.ReleaseAllTurns()
	})
	var tA daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Refactor scaffold"},
	}, &tA); err != nil {
		t.Fatalf("turn.start A: %v", err)
	}
	_ = hA.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tA.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_scaffold",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "SkeinAppScaffold.kt"}},
		Status:     "running",
	})
	_ = hA.cfg.Sink.Emit(ctx, protocol.EventMessageCompleted, tA.TurnID, protocol.MessageCompletedPayload{
		MessageID: "msg_a_final",
		Role:      protocol.RoleAssistant,
		Content:   "Perf optimization landed on SkeinAppScaffold.kt",
	})
	srv.PeerPresence().Sync(ctx)

	var armed protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessA.ID,
		Until:           "idle",
		TimeoutMS:       60000,
		Note:            "Resume iOS swipe-back right after A completes",
	}, &armed); err != nil {
		t.Fatalf("peer.watch arm: %v", err)
	}
	if armed.AlreadyMatched || armed.WatchID == "" || armed.ExpiresAt == nil {
		t.Fatalf("expected armed watch with watch_id and expires_at, got %+v", armed)
	}
	turnsBBefore := len(hB.TurnRequests())

	// 4. Release A's turn -> daemon MUST automatically wake idle B with watch trigger XML + note + final_reply!
	hA.SetHoldTurns(false)
	hA.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, tA.TurnID)

	waitForCondition(t, 5*time.Second, "peer.watch automatically wakes idle caller B", func() bool {
		return len(hB.TurnRequests()) == turnsBBefore+1
	})
	wakePrompt := hB.TurnRequests()[turnsBBefore].Prompt
	for _, want := range []string{
		"<skein_peer_watch_triggered",
		armed.WatchID,
		sessA.ID,
		"Resume iOS swipe-back right after A completes",
		"ack: Refactor scaffold",
		"SkeinAppScaffold.kt",
	} {
		if !strings.Contains(wakePrompt, want) {
			t.Fatalf("watch wake prompt missing %q:\n%s", want, wakePrompt)
		}
	}

	// Wait for B's woken turn to complete before testing cancel.
	waitForCondition(t, 4*time.Second, "sessB finishes woken turn", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessB.ID)
	})

	// 5. Cancel watch: arm a new watch on A, cancel it, then complete A -> B MUST NOT wake!
	hA.SetHoldTurns(true)
	var tA2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sessA.ID, Prompt: "Second pass"},
	}, &tA2); err != nil {
		t.Fatalf("turn.start A2: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var armed2 protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessA.ID,
		Until:           "idle",
	}, &armed2); err != nil {
		t.Fatalf("peer.watch arm2: %v", err)
	}
	var cancelRes protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessA.ID,
		Cancel:          true,
	}, &cancelRes); err != nil {
		t.Fatalf("peer.watch cancel: %v", err)
	}
	if !cancelRes.Cancelled || cancelRes.CancelledCount != 1 {
		t.Fatalf("expected Cancelled=true CancelledCount=1, got %+v", cancelRes)
	}
	turnsBeforeCancelRelease := len(hB.TurnRequests())
	hA.SetHoldTurns(false)
	hA.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sessA.ID, tA2.TurnID)
	time.Sleep(150 * time.Millisecond)
	if len(hB.TurnRequests()) != turnsBeforeCancelRelease {
		t.Fatalf("cancelled watch unexpectedly woke B: %d -> %d", turnsBeforeCancelRelease, len(hB.TurnRequests()))
	}

	// 6. Watch until=reply wakes idle B on a non-wake peer.send reply.
	peerA := dialLocalRPC(t, ctx, srv, hA.extraEnv["SKEIN_PEER_TOKEN"])
	var replyWatch protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessA.ID,
		Until:           "reply",
		ReplyToID:       "pmsg_req_1",
	}, &replyWatch); err != nil {
		t.Fatalf("peer.watch until=reply: %v", err)
	}
	turnsBeforeReply := len(hB.TurnRequests())
	var sendNoWake protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID,
		Kind:        protocol.PeerMsgAnswer,
		ReplyToID:   "pmsg_req_1",
		Body:        "Non-wake reply payload",
		Wake:        false,
	}, &sendNoWake); err != nil {
		t.Fatalf("peer.send non-wake reply: %v", err)
	}
	waitForCondition(t, 4*time.Second, "watch(until=reply) wakes idle B", func() bool {
		return len(hB.TurnRequests()) == turnsBeforeReply+1
	})
	if !strings.Contains(hB.TurnRequests()[turnsBeforeReply].Prompt, "Non-wake reply payload") {
		t.Fatalf("reply watch wake missing reply body: %q", hB.TurnRequests()[turnsBeforeReply].Prompt)
	}
	waitForCondition(t, 4*time.Second, "sessB finishes reply-watch turn", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessB.ID)
	})

	// 7. When B has watch(until=reply) AND A replies with Wake=true, B must be woken ONCE (no duplicate wake).
	var dedupWatch protocol.PeerWatchResult
	if err := peerB.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sessA.ID,
		Until:           "reply",
		ReplyToID:       "pmsg_req_2",
	}, &dedupWatch); err != nil {
		t.Fatalf("peer.watch dedup: %v", err)
	}
	turnsBeforeDedup := len(hB.TurnRequests())
	var sendWithWake protocol.PeerSendResult
	if err := peerA.Call(ctx, protocol.MethodPeerSend, protocol.PeerSendParams{
		ToSessionID: sessB.ID,
		Kind:        protocol.PeerMsgAnswer,
		ReplyToID:   "pmsg_req_2",
		Body:        "Direct wake reply payload",
		Wake:        true,
	}, &sendWithWake); err != nil {
		t.Fatalf("peer.send wake reply: %v", err)
	}
	waitForCondition(t, 4*time.Second, "direct wake delivers turn to B", func() bool {
		return len(hB.TurnRequests()) == turnsBeforeDedup+1
	})
	waitForCondition(t, 4*time.Second, "sessB finishes direct-wake turn", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sessB.ID)
	})
	time.Sleep(150 * time.Millisecond)
	if len(hB.TurnRequests()) != turnsBeforeDedup+1 {
		t.Fatalf("expected strictly 1 wake when direct --wake supersedes peer.watch, got %d turns", len(hB.TurnRequests())-turnsBeforeDedup)
	}
}

func TestPeerSpawnAsyncNotifyParentOnCompletion(t *testing.T) {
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
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "spawn-notify-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent-Coord", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}

	hParent := drv.HandleForSession(parent.ID)
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])

	// Hold child turns so we control completion timing precisely.
	drv.SetHoldNewTurns(true)
	t.Cleanup(func() {
		drv.SetHoldNewTurns(false)
	})

	// 1. Spawn async child with NotifyParent=true while parent is idle -> child settles -> parent wakes automatically!
	notifyTrue := true
	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:      protocol.HarnessCodex,
		Title:        "Audit Worker",
		Prompt:       "Inspect internal/audit.go",
		NotifyParent: &notifyTrue,
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn notify_parent=true: %v", err)
	}
	childID := spawnRes.Session.ID
	hChild := drv.HandleForSession(childID)
	if hChild == nil {
		t.Fatalf("missing child handle for %s", childID)
	}
	waitForCondition(t, 3*time.Second, "child turn started", func() bool {
		return len(hChild.TurnRequests()) == 1
	})
	childTurnID := hChild.TurnRequests()[0].TurnID
	_ = hChild.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, childTurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_audit",
		Name:       "edit_file",
		Kind:       "edit",
		Locations:  []protocol.FileLocation{{Path: "internal/audit.go"}},
		Status:     "running",
	})
	_ = hChild.cfg.Sink.Emit(ctx, protocol.EventMessageCompleted, childTurnID, protocol.MessageCompletedPayload{
		MessageID: "msg_child_done",
		Role:      protocol.RoleAssistant,
		Content:   "Subagent audit done: 0 issues found.",
	})

	parentTurnsBefore := len(hParent.TurnRequests())
	hChild.SetHoldTurns(false)
	hChild.ReleaseAllTurns()

	waitForCondition(t, 5*time.Second, "parent auto-woken on async child completion", func() bool {
		return len(hParent.TurnRequests()) == parentTurnsBefore+1
	})
	notifyPrompt := hParent.TurnRequests()[parentTurnsBefore].Prompt
	for _, want := range []string{
		"<skein_subagent_completed",
		childID,
		"ack: Inspect internal/audit.go",
		"internal/audit.go",
	} {
		if !strings.Contains(notifyPrompt, want) {
			t.Fatalf("subagent completion wake prompt missing %q:\n%s", want, notifyPrompt)
		}
	}

	// Wait for parent woken turn to complete.
	waitForCondition(t, 4*time.Second, "parent finishes woken turn", func() bool {
		return !srv.Orchestrator().IsSessionRunning(parent.ID)
	})

	// 2. Spawn with NotifyParent=false -> parent MUST NOT receive a follow-up wake turn!
	notifyFalse := false
	parentTurnsBeforeNoNotify := len(hParent.TurnRequests())
	var spawnRes2 protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:      protocol.HarnessCodex,
		Title:        "Silent Worker",
		Prompt:       "Fire and forget",
		NotifyParent: &notifyFalse,
	}, &spawnRes2); err != nil {
		t.Fatalf("peer.spawn notify_parent=false: %v", err)
	}
	hChild2 := drv.HandleForSession(spawnRes2.Session.ID)
	hChild2.SetHoldTurns(false)
	hChild2.ReleaseAllTurns()
	waitForCondition(t, 4*time.Second, "second child finishes", func() bool {
		return !srv.Orchestrator().IsSessionRunning(spawnRes2.Session.ID)
	})
	time.Sleep(150 * time.Millisecond)
	if len(hParent.TurnRequests()) != parentTurnsBeforeNoNotify {
		t.Fatalf("NotifyParent=false unexpectedly woke parent: %d -> %d", parentTurnsBeforeNoNotify, len(hParent.TurnRequests()))
	}
}

func TestPeerAsyncWakeAutoSteersRunningSessionWhenCanSteer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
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
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "auto-steer-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var parent, sibling protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Running-Parent", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Watched-Sibling", Harness: protocol.HarnessCodex,
	}, &sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	hParent := drv.HandleForSession(parent.ID)
	hSibling := drv.HandleForSession(sibling.ID)
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])

	sub, cancelSub := srv.EventHub().Subscribe([]string{parent.ID})
	t.Cleanup(cancelSub)

	// 1. While parent is actively running on a CanSteer=true harness, peer.watch trigger MUST auto-steer mid-turn.
	hParent.SetHoldTurns(true)
	hSibling.SetHoldTurns(true)
	t.Cleanup(func() {
		drv.SetHoldNewTurns(false)
		hParent.SetHoldTurns(false)
		hParent.ReleaseAllTurns()
		hSibling.SetHoldTurns(false)
		hSibling.ReleaseAllTurns()
	})

	var tParent1, tSibling daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: parent.ID, Prompt: "Coordinate parallel slices"},
	}, &tParent1); err != nil {
		t.Fatalf("turn.start parent 1: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sibling.ID, Prompt: "Build API schema"},
	}, &tSibling); err != nil {
		t.Fatalf("turn.start sibling: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var watchRes protocol.PeerWatchResult
	if err := peerParent.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sibling.ID,
		Until:           "idle",
		Note:            "Integrate sibling API schema now",
	}, &watchRes); err != nil {
		t.Fatalf("peer.watch sibling: %v", err)
	}

	hSibling.SetHoldTurns(false)
	hSibling.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, sibling.ID, tSibling.TurnID)

	waitForCondition(t, 5*time.Second, "running parent auto-steered by peer.watch trigger", func() bool {
		return len(hParent.SteerRequests()) == 1
	})
	steer1 := hParent.SteerRequests()[0]
	if steer1.TurnID != tParent1.TurnID {
		t.Fatalf("expected steer on active turn %q, got %q", tParent1.TurnID, steer1.TurnID)
	}
	for _, want := range []string{
		"<skein_peer_watch_triggered",
		sibling.ID,
		"<note>Integrate sibling API schema now</note>",
	} {
		if !strings.Contains(steer1.Instruction, want) {
			t.Fatalf("peer.watch steer instruction missing %q:\n%s", want, steer1.Instruction)
		}
	}

	// Release parent's first turn and confirm 0 queued turns were left behind.
	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, tParent1.TurnID)
	waitForCondition(t, 4*time.Second, "parent returns to idle after turn 1", func() bool {
		return !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	time.Sleep(100 * time.Millisecond)
	if len(hParent.TurnRequests()) != 1 {
		t.Fatalf("expected strictly 1 turn on parent (0 queued turns), got %d", len(hParent.TurnRequests()))
	}

	// 2. While parent is actively running on a CanSteer=true harness, async peer.spawn completion MUST auto-steer mid-turn.
	hParent.SetHoldTurns(true)
	drv.SetHoldNewTurns(true)
	var tParent2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: parent.ID, Prompt: "Supervise spawned worker"},
	}, &tParent2); err != nil {
		t.Fatalf("turn.start parent 2: %v", err)
	}

	notifyTrue := true
	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:      protocol.HarnessCodex,
		Title:        "Steer Subagent",
		Prompt:       "Verify subagent auto-steer",
		NotifyParent: &notifyTrue,
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn: %v", err)
	}
	hChild := drv.HandleForSession(spawnRes.Session.ID)
	waitForCondition(t, 3*time.Second, "child turn started", func() bool {
		return hChild != nil && len(hChild.TurnRequests()) == 1
	})
	drv.SetHoldNewTurns(false)
	hChild.SetHoldTurns(false)
	hChild.ReleaseAllTurns()

	waitForCondition(t, 5*time.Second, "running parent auto-steered by async subagent completion", func() bool {
		return len(hParent.SteerRequests()) == 2
	})
	steer2 := hParent.SteerRequests()[1]
	if steer2.TurnID != tParent2.TurnID {
		t.Fatalf("expected steer on active turn %q, got %q", tParent2.TurnID, steer2.TurnID)
	}
	for _, want := range []string{
		"<skein_subagent_completed",
		spawnRes.Session.ID,
		"ack: Verify subagent auto-steer",
	} {
		if !strings.Contains(steer2.Instruction, want) {
			t.Fatalf("subagent completion steer instruction missing %q:\n%s", want, steer2.Instruction)
		}
	}

	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, tParent2.TurnID)
	waitForCondition(t, 4*time.Second, "parent returns to idle after turn 2", func() bool {
		return !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	time.Sleep(100 * time.Millisecond)
	if len(hParent.TurnRequests()) != 2 {
		t.Fatalf("expected strictly 2 turns on parent (0 queued follow-ups), got %d", len(hParent.TurnRequests()))
	}

	// Verify EventTurnSteered was emitted for both mid-turn deliveries and EventTurnQueued was never emitted.
	steeredEvents := 0
	queuedEvents := 0
drainLoop:
	for {
		select {
		case env := <-sub.Events():
			switch env.Type {
			case protocol.EventTurnSteered:
				steeredEvents++
			case protocol.EventTurnQueued:
				queuedEvents++
			}
		default:
			break drainLoop
		}
	}
	if steeredEvents != 2 {
		t.Fatalf("expected 2 EventTurnSteered events on parent, got %d", steeredEvents)
	}
	if queuedEvents != 0 {
		t.Fatalf("expected 0 EventTurnQueued events on CanSteer=true parent, got %d", queuedEvents)
	}
}

func TestPeerAsyncWakeFallsBackToQueueWhenCannotSteer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, false)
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
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "queue-fallback-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var parent, sibling protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "NonSteerable-Parent", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Watched-Sibling", Harness: protocol.HarnessCodex,
	}, &sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	hParent := drv.HandleForSession(parent.ID)
	hSibling := drv.HandleForSession(sibling.ID)
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])

	sub, cancelSub := srv.EventHub().Subscribe([]string{parent.ID})
	t.Cleanup(cancelSub)

	t.Cleanup(func() {
		drv.SetHoldNewTurns(false)
		hParent.SetHoldTurns(false)
		hParent.ReleaseAllTurns()
		hSibling.SetHoldTurns(false)
		hSibling.ReleaseAllTurns()
	})

	waitForQueuedEvent := func(wantSubstr string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case env := <-sub.Events():
				if env.Type != protocol.EventTurnQueued {
					continue
				}
				var p protocol.TurnQueuedPayload
				if json.Unmarshal(env.Payload, &p) == nil && p.Action == "queued" && strings.Contains(p.Prompt, wantSubstr) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for EventTurnQueued containing %q", wantSubstr)
			}
		}
	}

	// 1. Async peer.spawn completion while CanSteer=false parent is running -> queues and drains after turn ends.
	hParent.SetHoldTurns(true)
	drv.SetHoldNewTurns(true)
	var tParent1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: parent.ID, Prompt: "Long non-steerable turn"},
	}, &tParent1); err != nil {
		t.Fatalf("turn.start parent 1: %v", err)
	}

	notifyTrue := true
	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:      protocol.HarnessCodex,
		Title:        "Queued Subagent",
		Prompt:       "Run background check",
		NotifyParent: &notifyTrue,
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn: %v", err)
	}
	hChild := drv.HandleForSession(spawnRes.Session.ID)
	waitForCondition(t, 3*time.Second, "child turn started", func() bool {
		return hChild != nil && len(hChild.TurnRequests()) == 1
	})
	drv.SetHoldNewTurns(false)
	hChild.SetHoldTurns(false)
	hChild.ReleaseAllTurns()

	waitForQueuedEvent("<skein_subagent_completed")
	if len(hParent.SteerRequests()) != 0 {
		t.Fatalf("expected 0 steer requests on CanSteer=false driver, got %d", len(hParent.SteerRequests()))
	}
	if len(hParent.TurnRequests()) != 1 {
		t.Fatalf("expected queued turn to wait while parent turn 1 is held, got %d turns", len(hParent.TurnRequests()))
	}

	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForCondition(t, 5*time.Second, "queued subagent completion drains after parent finishes turn 1", func() bool {
		return len(hParent.TurnRequests()) == 2 && !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	if !strings.Contains(hParent.TurnRequests()[1].Prompt, "<skein_subagent_completed") {
		t.Fatalf("drained turn 2 missing <skein_subagent_completed:\n%s", hParent.TurnRequests()[1].Prompt)
	}

	// 2. peer.watch trigger while CanSteer=false parent is running -> queues and drains after turn ends.
	hParent.SetHoldTurns(true)
	hSibling.SetHoldTurns(true)
	var tParent2, tSibling daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: parent.ID, Prompt: "Second non-steerable turn"},
	}, &tParent2); err != nil {
		t.Fatalf("turn.start parent 2: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sibling.ID, Prompt: "Sibling task"},
	}, &tSibling); err != nil {
		t.Fatalf("turn.start sibling: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	var watchRes protocol.PeerWatchResult
	if err := peerParent.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: sibling.ID,
		Until:           "idle",
		Note:            "Queue fallback watch note",
	}, &watchRes); err != nil {
		t.Fatalf("peer.watch: %v", err)
	}

	hSibling.SetHoldTurns(false)
	hSibling.ReleaseAllTurns()
	waitForQueuedEvent("<skein_peer_watch_triggered")
	if len(hParent.SteerRequests()) != 0 {
		t.Fatalf("expected 0 steer requests on CanSteer=false driver, got %d", len(hParent.SteerRequests()))
	}

	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForCondition(t, 5*time.Second, "queued peer.watch trigger drains after parent finishes turn 3", func() bool {
		return len(hParent.TurnRequests()) == 4 && !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	drainedWatchPrompt := hParent.TurnRequests()[3].Prompt
	for _, want := range []string{
		"<skein_peer_watch_triggered",
		"<note>Queue fallback watch note</note>",
	} {
		if !strings.Contains(drainedWatchPrompt, want) {
			t.Fatalf("drained watch turn missing %q:\n%s", want, drainedWatchPrompt)
		}
	}
}

func TestPeerSpawnAndPeerWatchDeduplicateCompletionWithNote(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "dedup-watch-proj"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Dedup-Parent", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}

	hParent := drv.HandleForSession(parent.ID)
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])

	t.Cleanup(func() {
		drv.SetHoldNewTurns(false)
		hParent.SetHoldTurns(false)
		hParent.ReleaseAllTurns()
	})

	// Case A: Parent is IDLE when child (spawned with NotifyParent=true AND watched via peer.watch) settles.
	drv.SetHoldNewTurns(true)
	notifyTrue := true
	var spawnIdle protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:      protocol.HarnessCodex,
		Title:        "Idle-Watched Child",
		Prompt:       "Refactor diff parser",
		NotifyParent: &notifyTrue,
	}, &spawnIdle); err != nil {
		t.Fatalf("peer.spawn idle case: %v", err)
	}
	childIdleID := spawnIdle.Session.ID
	hChildIdle := drv.HandleForSession(childIdleID)
	waitForCondition(t, 3*time.Second, "idle-case child turn started", func() bool {
		return hChildIdle != nil && len(hChildIdle.TurnRequests()) == 1
	})
	srv.PeerPresence().Sync(ctx)

	var watchIdle protocol.PeerWatchResult
	if err := peerParent.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
		TargetSessionID: childIdleID,
		Until:           "idle",
		Note:            "Review child diff",
	}, &watchIdle); err != nil {
		t.Fatalf("peer.watch idle case: %v", err)
	}
	if watchIdle.AlreadyMatched || watchIdle.WatchID == "" {
		t.Fatalf("expected armed watch on running child, got %+v", watchIdle)
	}

	drv.SetHoldNewTurns(false)
	hChildIdle.SetHoldTurns(false)
	hChildIdle.ReleaseAllTurns()

	waitForCondition(t, 5*time.Second, "idle parent woken once by combined subagent completion", func() bool {
		return len(hParent.TurnRequests()) == 1 && !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	time.Sleep(200 * time.Millisecond)
	if len(hParent.TurnRequests()) != 1 {
		t.Fatalf("expected STRICTLY 1 wake turn on idle parent (no duplicate watch wake), got %d", len(hParent.TurnRequests()))
	}
	if len(hParent.SteerRequests()) != 0 {
		t.Fatalf("expected 0 steers while parent was idle, got %d", len(hParent.SteerRequests()))
	}
	idlePrompt := hParent.TurnRequests()[0].Prompt
	for _, want := range []string{
		"<skein_subagent_completed",
		childIdleID,
		"<note>Review child diff</note>",
		"ack: Refactor diff parser",
	} {
		if !strings.Contains(idlePrompt, want) {
			t.Fatalf("idle parent completion prompt missing %q:\n%s", want, idlePrompt)
		}
	}
	if strings.Contains(idlePrompt, "<skein_peer_watch_triggered") {
		t.Fatalf("unexpected <skein_peer_watch_triggered> in deduplicated prompt:\n%s", idlePrompt)
	}

	// Case B: Parent is ACTIVELY RUNNING when children (NotifyParent=true + peer.watch) settle.
	// Run multiple rounds to exercise concurrent EventHub delivery orderings between subagentWatcher and peerWatchEntry.
	hParent.SetHoldTurns(true)
	var tParentRun daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: parent.ID, Prompt: "Coordinate multi-slice verification"},
	}, &tParentRun); err != nil {
		t.Fatalf("turn.start running parent: %v", err)
	}

	const rounds = 4
	for i := 0; i < rounds; i++ {
		drv.SetHoldNewTurns(true)
		noteText := fmt.Sprintf("Review child diff #%d", i+1)
		var sp protocol.PeerSpawnResult
		if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Harness:      protocol.HarnessCodex,
			Title:        fmt.Sprintf("Running-Watched Child %d", i+1),
			Prompt:       fmt.Sprintf("Execute slice %d", i+1),
			NotifyParent: &notifyTrue,
		}, &sp); err != nil {
			t.Fatalf("round %d peer.spawn: %v", i+1, err)
		}
		hChild := drv.HandleForSession(sp.Session.ID)
		waitForCondition(t, 3*time.Second, "round child turn started", func() bool {
			return hChild != nil && len(hChild.TurnRequests()) == 1
		})
		srv.PeerPresence().Sync(ctx)

		var pw protocol.PeerWatchResult
		if err := peerParent.Call(ctx, protocol.MethodPeerWatch, protocol.PeerWatchParams{
			TargetSessionID: sp.Session.ID,
			Until:           "idle",
			Note:            noteText,
		}, &pw); err != nil {
			t.Fatalf("round %d peer.watch: %v", i+1, err)
		}

		drv.SetHoldNewTurns(false)
		hChild.SetHoldTurns(false)
		hChild.ReleaseAllTurns()

		wantSteers := i + 1
		waitForCondition(t, 5*time.Second, fmt.Sprintf("round %d single auto-steer delivered", i+1), func() bool {
			return len(hParent.SteerRequests()) == wantSteers
		})
		time.Sleep(120 * time.Millisecond)
		if len(hParent.SteerRequests()) != wantSteers {
			t.Fatalf("round %d expected STRICTLY %d steers (no duplicate peer.watch steer), got %d",
				i+1, wantSteers, len(hParent.SteerRequests()))
		}
		inst := hParent.SteerRequests()[i].Instruction
		for _, want := range []string{
			"<skein_subagent_completed",
			sp.Session.ID,
			"<note>" + noteText + "</note>",
		} {
			if !strings.Contains(inst, want) {
				t.Fatalf("round %d steer instruction missing %q:\n%s", i+1, want, inst)
			}
		}
		if strings.Contains(inst, "<skein_peer_watch_triggered") {
			t.Fatalf("round %d unexpected <skein_peer_watch_triggered> in steer instruction:\n%s", i+1, inst)
		}
	}

	// Release running parent and verify zero queued duplicate wakes were enqueued behind the active turn.
	turnsBeforeRelease := len(hParent.TurnRequests())
	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, tParentRun.TurnID)
	waitForCondition(t, 4*time.Second, "running parent settles to idle", func() bool {
		return !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	time.Sleep(150 * time.Millisecond)
	if len(hParent.TurnRequests()) != turnsBeforeRelease {
		t.Fatalf("expected 0 queued turns after releasing running parent, turns went %d -> %d",
			turnsBeforeRelease, len(hParent.TurnRequests()))
	}
}
