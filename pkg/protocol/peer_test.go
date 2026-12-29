package protocol_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPeerPolicyModesValidationAndDefaults(t *testing.T) {
	def := protocol.DefaultPeerPolicy()
	if def.Policy != protocol.PeerPolicyAutoCollaborate ||
		def.Ambient != protocol.PeerAmbientDelta ||
		!def.SteerOnConflict ||
		def.MaxHopDepth != 4 ||
		def.TokenCap != 400 ||
		def.WakeCooldownSec != 5 {
		t.Fatalf("unexpected DefaultPeerPolicy: %+v", def)
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("DefaultPeerPolicy().Validate() = %v, want nil", err)
	}

	for _, m := range []protocol.PeerPolicyMode{
		protocol.PeerPolicyOff,
		protocol.PeerPolicyAmbientRead,
		protocol.PeerPolicyAskOnWake,
		protocol.PeerPolicyAutoCollaborate,
	} {
		if !m.Valid() {
			t.Fatalf("expected PeerPolicyMode %q to be valid", m)
		}
	}
	if protocol.PeerPolicyMode("invalid").Valid() {
		t.Fatal("expected unknown PeerPolicyMode to be invalid")
	}

	for _, a := range []protocol.PeerAmbientMode{protocol.PeerAmbientOff, protocol.PeerAmbientDelta} {
		if !a.Valid() {
			t.Fatalf("expected PeerAmbientMode %q to be valid", a)
		}
	}
	if protocol.PeerAmbientMode("full").Valid() {
		t.Fatal("expected unknown PeerAmbientMode to be invalid")
	}

	for _, k := range []protocol.PeerMessageKind{
		protocol.PeerMsgInfo,
		protocol.PeerMsgQuestion,
		protocol.PeerMsgAnswer,
		protocol.PeerMsgAlert,
		protocol.PeerMsgHandoff,
		protocol.PeerMsgClaim,
		protocol.PeerMsgSpawn,
	} {
		if !k.Valid() {
			t.Fatalf("expected PeerMessageKind %q to be valid", k)
		}
	}
	if protocol.PeerMessageKind("ping").Valid() {
		t.Fatal("expected unknown PeerMessageKind to be invalid")
	}

	// Boundary checks on Validate().
	minValid := protocol.PeerPolicy{
		Policy:          protocol.PeerPolicyOff,
		Ambient:         protocol.PeerAmbientOff,
		SteerOnConflict: true,
		MaxHopDepth:     1,
		TokenCap:        128,
		WakeCooldownSec: 0,
	}
	if err := minValid.Validate(); err != nil {
		t.Fatalf("minValid.Validate() = %v, want nil", err)
	}
	maxValid := protocol.PeerPolicy{
		Policy:          protocol.PeerPolicyAutoCollaborate,
		Ambient:         protocol.PeerAmbientDelta,
		MaxHopDepth:     8,
		TokenCap:        2000,
		WakeCooldownSec: 300,
	}
	if err := maxValid.Validate(); err != nil {
		t.Fatalf("maxValid.Validate() = %v, want nil", err)
	}

	invalidCases := []struct {
		name string
		mod  func(*protocol.PeerPolicy)
	}{
		{"invalid policy", func(p *protocol.PeerPolicy) { p.Policy = "yolo" }},
		{"invalid ambient", func(p *protocol.PeerPolicy) { p.Ambient = "all" }},
		{"hop too low", func(p *protocol.PeerPolicy) { p.MaxHopDepth = 0 }},
		{"hop too high", func(p *protocol.PeerPolicy) { p.MaxHopDepth = 9 }},
		{"token cap too low", func(p *protocol.PeerPolicy) { p.TokenCap = 127 }},
		{"token cap too high", func(p *protocol.PeerPolicy) { p.TokenCap = 2001 }},
		{"cooldown negative", func(p *protocol.PeerPolicy) { p.WakeCooldownSec = -1 }},
		{"cooldown too high", func(p *protocol.PeerPolicy) { p.WakeCooldownSec = 301 }},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			p := protocol.DefaultPeerPolicy()
			tc.mod(&p)
			if err := p.Validate(); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
				t.Fatalf("Validate() = %v, want ErrInvalidParams", err)
			}
		})
	}
}

func TestPeerProtocolMethodsAndDTOsRoundTrip(t *testing.T) {
	methods := map[string]string{
		"list":       protocol.MethodPeerList,
		"digest":     protocol.MethodPeerDigest,
		"diff":       protocol.MethodPeerDiff,
		"send":       protocol.MethodPeerSend,
		"messages":   protocol.MethodPeerMessages,
		"wait":       protocol.MethodPeerWait,
		"watch":      protocol.MethodPeerWatch,
		"claim":      protocol.MethodPeerClaim,
		"harnesses":  protocol.MethodPeerHarnesses,
		"spawn":      protocol.MethodPeerSpawn,
		"policy_get": protocol.MethodPeerPolicyGet,
		"policy_set": protocol.MethodPeerPolicySet,
	}
	for suffix, got := range methods {
		want := "peer." + suffix
		if got != want {
			t.Fatalf("method constant = %q, want %q", got, want)
		}
	}

	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	readAt := now.Add(3 * time.Second)

	// SessionDigest additive omitempty fields.
	plainDigest := protocol.SessionDigest{
		SessionID: "sess_plain",
		Status:    protocol.SessionIdle,
		Title:     "Plain",
		UpdatedAt: now,
	}
	rawPlainDigest, err := json.Marshal(plainDigest)
	if err != nil {
		t.Fatalf("marshal plain SessionDigest: %v", err)
	}
	if strings.Contains(string(rawPlainDigest), "overlap_count") || strings.Contains(string(rawPlainDigest), "unread_peer_count") {
		t.Fatalf("expected overlap_count/unread_peer_count omitted when zero, got %s", string(rawPlainDigest))
	}
	peerDigest := plainDigest
	peerDigest.OverlapCount = 2
	peerDigest.UnreadPeerCount = 3
	rawPeerDigest, err := json.Marshal(peerDigest)
	if err != nil {
		t.Fatalf("marshal peer SessionDigest: %v", err)
	}
	var decDigest protocol.SessionDigest
	if err := json.Unmarshal(rawPeerDigest, &decDigest); err != nil {
		t.Fatalf("unmarshal SessionDigest: %v", err)
	}
	if decDigest.OverlapCount != 2 || decDigest.UnreadPeerCount != 3 {
		t.Fatalf("SessionDigest peer counts mismatch: %+v", decDigest)
	}

	// PeerWatchParams / PeerWatchResult & PeerSpawnParams.NotifyParent round-trips.
	watchExp := now.Add(30 * time.Minute)
	roundTrip(t, protocol.PeerWatchParams{
		CallerSessionID: "sess_b",
		TargetSessionID: "sess_a",
		ReplyToID:       "pmsg_1",
		Until:           "reply",
		TimeoutMS:       1800000,
		Note:            "resume swipe-back after perf",
	}, func(got protocol.PeerWatchParams) {
		if got.CallerSessionID != "sess_b" || got.TargetSessionID != "sess_a" || got.ReplyToID != "pmsg_1" || got.Until != "reply" || got.Note != "resume swipe-back after perf" {
			t.Fatalf("PeerWatchParams roundtrip mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerWatchResult{
		WatchID:         "pwatch_1",
		CallerSessionID: "sess_b",
		TargetSessionID: "sess_a",
		Until:           "idle",
		AlreadyMatched:  true,
		ExpiresAt:       &watchExp,
		Wait:            &protocol.PeerWaitResult{Matched: true, Reason: "idle", FinalReply: "done"},
	}, func(got protocol.PeerWatchResult) {
		if got.WatchID != "pwatch_1" || !got.AlreadyMatched || got.Wait == nil || got.Wait.FinalReply != "done" || got.ExpiresAt == nil || !got.ExpiresAt.Equal(watchExp) {
			t.Fatalf("PeerWatchResult roundtrip mismatch: %+v", got)
		}
	})
	notifyTrue := true
	roundTrip(t, protocol.PeerSpawnParams{
		Harness:      protocol.HarnessCodex,
		Prompt:       "audit",
		NotifyParent: &notifyTrue,
	}, func(got protocol.PeerSpawnParams) {
		if got.NotifyParent == nil || !*got.NotifyParent {
			t.Fatalf("PeerSpawnParams.NotifyParent roundtrip mismatch: %+v", got)
		}
	})

	// PeerPresence, PeerClaim, FileOverlap, PeerMessage round-trips via PeerListResult.
	presence := protocol.PeerPresence{
		SessionID:     "sess_a",
		ProjectID:     "proj_1",
		Title:         "Refactor protocol",
		Harness:       protocol.HarnessCodex,
		Model:         "gpt-5.3-codex",
		WorktreeID:    "wt_a",
		Branch:        "feat/peer-a",
		WorktreePath:  "/repo/.wt/peer-a",
		Status:        protocol.SessionRunning,
		ActiveTool:    "edit_file",
		CurrentIntent: "Updating peer contracts",
		TouchedFiles:  []string{"pkg/protocol/entities.go"},
		ClaimedPaths:  []string{"pkg/protocol/**"},
		LastSeq:       42,
		UpdatedAt:     now,
	}
	claim := protocol.PeerClaim{
		ID:        "pclm_1",
		ProjectID: "proj_1",
		SessionID: "sess_a",
		PathGlob:  "pkg/protocol/**",
		Note:      "Wave A contract owner",
		CreatedAt: now,
	}
	overlap := protocol.FileOverlap{
		ProjectID:     "proj_1",
		FilePath:      "pkg/protocol/entities.go",
		SessionIDs:    []string{"sess_a", "sess_b"},
		SessionTitles: []string{"Refactor protocol", "Audit RPC"},
		Branches:      []string{"feat/peer-a", "feat/peer-b"},
		SameWorktree:  false,
		DetectedAt:    now,
	}

	listRes := protocol.PeerListResult{
		ProjectID: "proj_1",
		Peers:     []protocol.PeerPresence{presence},
		Overlaps:  []protocol.FileOverlap{overlap},
		Claims:    []protocol.PeerClaim{claim},
		Policy:    protocol.DefaultPeerPolicy(),
	}
	roundTrip(t, listRes, func(got protocol.PeerListResult) {
		if got.ProjectID != "proj_1" || len(got.Peers) != 1 || len(got.Overlaps) != 1 || len(got.Claims) != 1 {
			t.Fatalf("PeerListResult roundtrip mismatch: %+v", got)
		}
		if got.Peers[0].SessionID != "sess_a" || got.Peers[0].LastSeq != 42 || !got.Peers[0].UpdatedAt.Equal(now) {
			t.Fatalf("PeerPresence roundtrip mismatch: %+v", got.Peers[0])
		}
		if got.Overlaps[0].FilePath != "pkg/protocol/entities.go" || len(got.Overlaps[0].SessionIDs) != 2 {
			t.Fatalf("FileOverlap roundtrip mismatch: %+v", got.Overlaps[0])
		}
		if got.Claims[0].PathGlob != "pkg/protocol/**" || got.Policy != protocol.DefaultPeerPolicy() {
			t.Fatalf("PeerClaim/Policy roundtrip mismatch: %+v", got)
		}
	})

	// PeerDigestParams / PeerDigestResult.
	roundTrip(t, protocol.PeerDigestParams{
		CallerSessionID: "sess_b",
		TargetSessionID: "sess_a",
		Mode:            "delta",
		AfterSeq:        10,
		TokenCap:        400,
	}, func(got protocol.PeerDigestParams) {
		if got.TargetSessionID != "sess_a" || got.Mode != "delta" || got.AfterSeq != 10 || got.TokenCap != 400 {
			t.Fatalf("PeerDigestParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerDigestResult{
		SessionID:       "sess_a",
		ProjectID:       "proj_1",
		Title:           "Refactor protocol",
		Harness:         protocol.HarnessCodex,
		Branch:          "feat/peer-a",
		Status:          protocol.SessionRunning,
		Mode:            "delta",
		FromSeq:         10,
		ToSeq:           42,
		TokenCap:        400,
		EstimatedTokens: 120,
		Summary:         "Added peer DTOs",
		TouchedFiles:    []string{"pkg/protocol/entities.go"},
		PlanSteps:       []protocol.PlanStep{{ID: "s1", Title: "Add DTOs", Status: "done"}},
		DigestText:      "Summary text",
		GeneratedAt:     now,
	}, func(got protocol.PeerDigestResult) {
		if got.ToSeq != 42 || got.EstimatedTokens != 120 || len(got.PlanSteps) != 1 || !got.GeneratedAt.Equal(now) {
			t.Fatalf("PeerDigestResult mismatch: %+v", got)
		}
	})

	// PeerDiffParams / PeerDiffResult.
	roundTrip(t, protocol.PeerDiffParams{
		CallerSessionID: "sess_b",
		TargetSessionID: "sess_a",
		MaxBytes:        8192,
	}, func(got protocol.PeerDiffParams) {
		if got.TargetSessionID != "sess_a" || got.MaxBytes != 8192 {
			t.Fatalf("PeerDiffParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerDiffResult{
		SessionID:      "sess_a",
		WorktreeID:     "wt_a",
		Branch:         "feat/peer-a",
		Patch:          "diff --git a/a.go b/a.go",
		Files:          []protocol.DiffFileStat{{Path: "a.go", Status: "M", Additions: 5, Deletions: 2}},
		TotalAdditions: 5,
		TotalDeletions: 2,
		Truncated:      true,
	}, func(got protocol.PeerDiffResult) {
		if got.SessionID != "sess_a" || !got.Truncated || got.TotalAdditions != 5 || len(got.Files) != 1 {
			t.Fatalf("PeerDiffResult mismatch: %+v", got)
		}
	})

	// PeerSendParams / PeerSendResult & unread vs read PeerMessage.
	unreadMsg := protocol.PeerMessage{
		ID:            "pmsg_1",
		ProjectID:     "proj_1",
		FromSessionID: "sess_a",
		FromTitle:     "Session A",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/peer-a",
		ToSessionID:   "sess_b",
		ToTitle:       "Session B",
		ToHarness:     protocol.HarnessOMP,
		ToBranch:      "feat/peer-b",
		Kind:          protocol.PeerMsgQuestion,
		ReplyToID:     "",
		Body:          "Are you modifying config.go?",
		Artifacts:     []string{"internal/config/config.go"},
		HopDepth:      1,
		DeliveredSeq:  55,
		CreatedAt:     now,
	}
	rawUnread, err := json.Marshal(unreadMsg)
	if err != nil {
		t.Fatalf("marshal unread PeerMessage: %v", err)
	}
	if strings.Contains(string(rawUnread), "read_at") {
		t.Fatalf("expected read_at omitted when nil, got %s", string(rawUnread))
	}
	readMsg := unreadMsg
	readMsg.ReadAt = &readAt
	roundTrip(t, protocol.PeerSendParams{
		ProjectID:     "proj_1",
		FromSessionID: "sess_a",
		ToSessionID:   "sess_b",
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Are you modifying config.go?",
		ReplyToID:     "pmsg_0",
		Artifacts:     []string{"internal/config/config.go"},
		Wake:          true,
		Steer:         false,
		MarkRead:      true,
	}, func(got protocol.PeerSendParams) {
		if !got.Wake || got.Steer || !got.MarkRead || got.Kind != protocol.PeerMsgQuestion || got.ReplyToID != "pmsg_0" {
			t.Fatalf("PeerSendParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerSendResult{
		Message:    readMsg,
		Woke:       true,
		Queued:     false,
		Steered:    false,
		ApprovalID: "apr_peer_1",
	}, func(got protocol.PeerSendResult) {
		if !got.Woke || got.ApprovalID != "apr_peer_1" || got.Message.ReadAt == nil || !got.Message.ReadAt.Equal(readAt) ||
			got.Message.ToHarness != protocol.HarnessOMP || got.Message.ToBranch != "feat/peer-b" {
			t.Fatalf("PeerSendResult mismatch: %+v", got)
		}
	})

	// PeerMessagesParams / PeerMessagesResult.
	roundTrip(t, protocol.PeerMessagesParams{
		ProjectID:   "proj_1",
		SessionID:   "sess_b",
		UnreadOnly:  true,
		MarkRead:    true,
		MessageIDs:  []string{"pmsg_1"},
		Limit:       25,
		IncludeSent: true,
	}, func(got protocol.PeerMessagesParams) {
		if !got.UnreadOnly || !got.MarkRead || !got.IncludeSent || got.Limit != 25 || len(got.MessageIDs) != 1 {
			t.Fatalf("PeerMessagesParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerMessagesResult{
		Messages:    []protocol.PeerMessage{unreadMsg},
		UnreadCount: 1,
	}, func(got protocol.PeerMessagesResult) {
		if len(got.Messages) != 1 || got.UnreadCount != 1 {
			t.Fatalf("PeerMessagesResult mismatch: %+v", got)
		}
	})

	// PeerWaitParams / PeerWaitResult.
	roundTrip(t, protocol.PeerWaitParams{
		CallerSessionID: "sess_a",
		TargetSessionID: "sess_b",
		ReplyToID:       "pmsg_1",
		Until:           "reply",
		TimeoutMS:       15000,
	}, func(got protocol.PeerWaitParams) {
		if got.Until != "reply" || got.TimeoutMS != 15000 || got.ReplyToID != "pmsg_1" {
			t.Fatalf("PeerWaitParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerWaitResult{
		Matched:  true,
		TimedOut: false,
		Reason:   "reply_received",
		Presence: &presence,
		Reply:    &readMsg,
	}, func(got protocol.PeerWaitResult) {
		if !got.Matched || got.Presence == nil || got.Reply == nil || got.Reply.ID != "pmsg_1" {
			t.Fatalf("PeerWaitResult mismatch: %+v", got)
		}
	})

	// PeerClaimParams / PeerClaimResult.
	roundTrip(t, protocol.PeerClaimParams{
		ProjectID: "proj_1",
		SessionID: "sess_a",
		Paths:     []string{"pkg/protocol/**"},
		Note:      "owning protocol",
		Release:   false,
	}, func(got protocol.PeerClaimParams) {
		if len(got.Paths) != 1 || got.Note != "owning protocol" || got.Release {
			t.Fatalf("PeerClaimParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerClaimResult{
		Claims:   []protocol.PeerClaim{claim},
		Overlaps: []protocol.FileOverlap{overlap},
	}, func(got protocol.PeerClaimResult) {
		if len(got.Claims) != 1 || len(got.Overlaps) != 1 {
			t.Fatalf("PeerClaimResult mismatch: %+v", got)
		}
	})

	// PeerPolicyGetParams / PeerPolicySetParams partial update preserving explicit zero values.
	mode := protocol.PeerPolicyAskOnWake
	steer := false
	cooldown := 0
	setParams := protocol.PeerPolicySetParams{
		ProjectID:       "proj_1",
		Policy:          &mode,
		SteerOnConflict: &steer,
		WakeCooldownSec: &cooldown,
	}
	roundTrip(t, setParams, func(got protocol.PeerPolicySetParams) {
		if got.Policy == nil || *got.Policy != protocol.PeerPolicyAskOnWake {
			t.Fatalf("expected policy ask_on_wake, got %+v", got.Policy)
		}
		if got.Ambient != nil || got.MaxHopDepth != nil || got.TokenCap != nil {
			t.Fatalf("expected omitted pointer fields nil, got %+v", got)
		}
		if got.SteerOnConflict == nil || *got.SteerOnConflict != false {
			t.Fatalf("expected explicit false SteerOnConflict preserved, got %+v", got.SteerOnConflict)
		}
		if got.WakeCooldownSec == nil || *got.WakeCooldownSec != 0 {
			t.Fatalf("expected explicit 0 WakeCooldownSec preserved, got %+v", got.WakeCooldownSec)
		}
	})
	roundTrip(t, protocol.PeerPolicyGetResult{
		ProjectID: "proj_1",
		Policy:    protocol.DefaultPeerPolicy(),
		Inherited: true,
	}, func(got protocol.PeerPolicyGetResult) {
		if !got.Inherited || got.Policy != protocol.DefaultPeerPolicy() {
			t.Fatalf("PeerPolicyGetResult mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerPolicySetResult{
		ProjectID: "proj_1",
		Policy:    protocol.DefaultPeerPolicy(),
	}, func(got protocol.PeerPolicySetResult) {
		if got.ProjectID != "proj_1" || got.Policy != protocol.DefaultPeerPolicy() {
			t.Fatalf("PeerPolicySetResult mismatch: %+v", got)
		}
	})
}

func TestPeerEventsRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 6, 8, 5, 0, 0, time.UTC)

	evMsg, err := protocol.NewEventEnvelope(101, 1, "sess_b", "", now, protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{
			ID:            "pmsg_101",
			ProjectID:     "proj_1",
			FromSessionID: "sess_a",
			ToSessionID:   "sess_b",
			Kind:          protocol.PeerMsgInfo,
			Body:          "Ready for review",
			CreatedAt:     now,
		},
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope EventPeerMessage: %v", err)
	}
	if evMsg.Type != "peer.message" {
		t.Fatalf("unexpected EventPeerMessage type: %q", evMsg.Type)
	}
	var decMsg protocol.PeerMessagePayload
	if err := json.Unmarshal(evMsg.Payload, &decMsg); err != nil || decMsg.Message.ID != "pmsg_101" {
		t.Fatalf("PeerMessagePayload decode mismatch: %+v err=%v", decMsg, err)
	}

	evPres, err := protocol.NewEventEnvelope(102, 2, "sess_a", "", now, protocol.EventPeerPresenceUpdated, protocol.PeerPresenceUpdatedPayload{
		ProjectID: "proj_1",
		Peers: []protocol.PeerPresence{{
			SessionID: "sess_a",
			ProjectID: "proj_1",
			Title:     "Session A",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionRunning,
			UpdatedAt: now,
		}},
	})
	if err != nil || evPres.Type != "peer.presence_updated" {
		t.Fatalf("NewEventEnvelope EventPeerPresenceUpdated: ev=%+v err=%v", evPres, err)
	}
	var decPres protocol.PeerPresenceUpdatedPayload
	if err := json.Unmarshal(evPres.Payload, &decPres); err != nil || len(decPres.Peers) != 1 {
		t.Fatalf("PeerPresenceUpdatedPayload decode mismatch: %+v err=%v", decPres, err)
	}

	evOverlap, err := protocol.NewEventEnvelope(103, 3, "sess_a", "", now, protocol.EventPeerOverlapUpdated, protocol.PeerOverlapUpdatedPayload{
		ProjectID: "proj_1",
		Overlaps: []protocol.FileOverlap{{
			ProjectID:  "proj_1",
			FilePath:   "internal/config/config.go",
			SessionIDs: []string{"sess_a", "sess_b"},
			DetectedAt: now,
		}},
	})
	if err != nil || evOverlap.Type != "peer.overlap_updated" {
		t.Fatalf("NewEventEnvelope EventPeerOverlapUpdated: ev=%+v err=%v", evOverlap, err)
	}
	var decOverlap protocol.PeerOverlapUpdatedPayload
	if err := json.Unmarshal(evOverlap.Payload, &decOverlap); err != nil || len(decOverlap.Overlaps) != 1 {
		t.Fatalf("PeerOverlapUpdatedPayload decode mismatch: %+v err=%v", decOverlap, err)
	}

	evPolicy, err := protocol.NewEventEnvelope(104, 4, "sess_a", "", now, protocol.EventPeerPolicyUpdated, protocol.PeerPolicyUpdatedPayload{
		ProjectID: "proj_1",
		Policy:    protocol.DefaultPeerPolicy(),
	})
	if err != nil || evPolicy.Type != "peer.policy_updated" {
		t.Fatalf("NewEventEnvelope EventPeerPolicyUpdated: ev=%+v err=%v", evPolicy, err)
	}
	var decPolicy protocol.PeerPolicyUpdatedPayload
	if err := json.Unmarshal(evPolicy.Payload, &decPolicy); err != nil || decPolicy.Policy != protocol.DefaultPeerPolicy() {
		t.Fatalf("PeerPolicyUpdatedPayload decode mismatch: %+v err=%v", decPolicy, err)
	}
}

func TestBoundaryPeerWakeNeverAutoApprovesEvenUnderFullAuto(t *testing.T) {
	if protocol.BoundaryPeerWake != "peer_wake" {
		t.Fatalf("BoundaryPeerWake = %q, want peer_wake", protocol.BoundaryPeerWake)
	}

	req := protocol.ApprovalRequest{
		Kind:     protocol.ApprovalCommand,
		Boundary: protocol.BoundaryPeerWake,
		Command:  "peer wake sess_b",
	}
	if got := protocol.ClassifyApprovalBoundary(req, "/workspace/skein"); got != protocol.BoundaryPeerWake {
		t.Fatalf("ClassifyApprovalBoundary(BoundaryPeerWake) = %q, want %q", got, protocol.BoundaryPeerWake)
	}

	modes := []protocol.AccessMode{
		protocol.AccessAsk,
		protocol.AccessAutoEdit,
		protocol.AccessFullAuto,
		protocol.AccessPlan,
	}
	for _, mode := range modes {
		for _, autoWS := range []bool{false, true} {
			if protocol.ShouldAutoApproveBoundary(protocol.BoundaryPeerWake, "/workspace/skein", autoWS, mode) {
				t.Fatalf("BoundaryPeerWake MUST never auto-approve (mode=%q autoWS=%v)", mode, autoWS)
			}
		}
	}

	// Sanity check: BoundaryWorkspaceWrite still auto-approves under AccessFullAuto with valid root.
	if !protocol.ShouldAutoApproveBoundary(protocol.BoundaryWorkspaceWrite, "/workspace/skein", false, protocol.AccessFullAuto) {
		t.Fatal("expected BoundaryWorkspaceWrite to auto-approve under AccessFullAuto with workspaceRoot")
	}
	if protocol.ShouldAutoApproveBoundary(protocol.BoundaryWorkspaceWrite, "", true, protocol.AccessFullAuto) {
		t.Fatal("expected empty workspaceRoot to fail closed")
	}
}

func TestPeerErrorCodesAndHelpers(t *testing.T) {
	errDisabled := protocol.NewPeerDisabledError("", map[string]any{"project_id": "proj_1"})
	errHop := protocol.NewPeerHopLimitError(4, 5)
	errRate := protocol.NewPeerRateLimitedError(5, map[string]any{"target_session_id": "sess_b"})
	errScope := protocol.NewPeerScopeDeniedError("", map[string]any{"from_project_id": "p1", "to_project_id": "p2"})
	errNotWorking := protocol.NewPeerTargetNotWorkingError("sess_idle", protocol.SessionIdle)

	cases := []struct {
		err      *protocol.RPCError
		wantCode int
		wantEC   protocol.ErrorCode
	}{
		{errDisabled, protocol.CodePolicyViolation, protocol.ErrPeerDisabled},
		{errHop, protocol.CodePolicyViolation, protocol.ErrPeerHopLimitExceeded},
		{errRate, protocol.CodeRateLimited, protocol.ErrPeerRateLimited},
		{errScope, protocol.CodePolicyViolation, protocol.ErrPeerScopeDenied},
		{errNotWorking, protocol.CodeConflict, protocol.ErrPeerTargetNotWorking},
	}
	for _, tc := range cases {
		if tc.err.Code != tc.wantCode || tc.err.ErrorCode != tc.wantEC {
			t.Fatalf("unexpected RPCError: got %+v, want code=%d errCode=%q", tc.err, tc.wantCode, tc.wantEC)
		}
		wrapped := fmt.Errorf("rpc failed: %w", tc.err)
		if !protocol.IsPeerError(wrapped) {
			t.Fatalf("expected IsPeerError(%v) = true", wrapped)
		}
		if !protocol.IsErrorCode(wrapped, tc.wantEC) {
			t.Fatalf("expected IsErrorCode(%v, %q) = true", wrapped, tc.wantEC)
		}
	}

	if errHop.Args["max_hop_depth"] != 4 || errHop.Args["hop_depth"] != 5 {
		t.Fatalf("unexpected hop limit args: %+v", errHop.Args)
	}
	if errRate.Args["retry_after_sec"] != 5 || errRate.Args["target_session_id"] != "sess_b" {
		t.Fatalf("unexpected rate limit args: %+v", errRate.Args)
	}
	if errNotWorking.Args["to_session_id"] != "sess_idle" || errNotWorking.Args["status"] != string(protocol.SessionIdle) {
		t.Fatalf("unexpected target-not-working args: %+v", errNotWorking.Args)
	}

	if !protocol.SessionRunning.IsWorking() {
		t.Fatal("expected SessionRunning.IsWorking() = true")
	}
	for _, st := range []protocol.SessionStatus{
		protocol.SessionIdle,
		protocol.SessionWaitingApproval,
		protocol.SessionError,
		protocol.SessionStopped,
		"",
	} {
		if st.IsWorking() {
			t.Fatalf("expected %q.IsWorking() = false", st)
		}
	}

	nonPeer := protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "not found", nil)
	if protocol.IsPeerError(nonPeer) {
		t.Fatal("expected IsPeerError(ErrSessionNotFound) = false")
	}
	if protocol.IsPeerError(nil) || protocol.IsErrorCode(nil, protocol.ErrPeerDisabled) {
		t.Fatal("expected nil error checks to return false")
	}
}

func TestPeerSpawnProtocolContractsAndBoundary(t *testing.T) {
	if protocol.PeerMsgSpawn != "spawn" || !protocol.PeerMsgSpawn.Valid() {
		t.Fatalf("PeerMsgSpawn = %q valid=%v, want \"spawn\" valid=true", protocol.PeerMsgSpawn, protocol.PeerMsgSpawn.Valid())
	}

	if protocol.BoundaryPeerSpawn != "peer_spawn" {
		t.Fatalf("BoundaryPeerSpawn = %q, want peer_spawn", protocol.BoundaryPeerSpawn)
	}
	spawnReq := protocol.ApprovalRequest{
		Kind:     protocol.ApprovalCommand,
		Boundary: protocol.BoundaryPeerSpawn,
		Command:  "peer spawn codex",
	}
	if got := protocol.ClassifyApprovalBoundary(spawnReq, "/workspace/skein"); got != protocol.BoundaryPeerSpawn {
		t.Fatalf("ClassifyApprovalBoundary(BoundaryPeerSpawn) = %q, want %q", got, protocol.BoundaryPeerSpawn)
	}
	for _, mode := range []protocol.AccessMode{
		protocol.AccessAsk,
		protocol.AccessAutoEdit,
		protocol.AccessFullAuto,
		protocol.AccessPlan,
	} {
		for _, autoWS := range []bool{false, true} {
			if protocol.ShouldAutoApproveBoundary(protocol.BoundaryPeerSpawn, "/workspace/skein", autoWS, mode) {
				t.Fatalf("BoundaryPeerSpawn MUST never auto-approve (mode=%q autoWS=%v)", mode, autoWS)
			}
		}
	}

	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)

	// Session.ParentSessionID omitempty + populated JSON round-trip.
	rootSess := protocol.Session{
		ID:        "sess_root",
		ProjectID: "proj_1",
		HostID:    "local",
		Title:     "Root",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	rawRoot, err := json.Marshal(rootSess)
	if err != nil {
		t.Fatalf("marshal root Session: %v", err)
	}
	if strings.Contains(string(rawRoot), "parent_session_id") {
		t.Fatalf("expected parent_session_id omitted when empty, got %s", string(rawRoot))
	}
	childSess := rootSess
	childSess.ID = "sess_child"
	childSess.ParentSessionID = "sess_root"
	childSess.Title = "Child worker"
	roundTrip(t, childSess, func(got protocol.Session) {
		if got.ID != "sess_child" || got.ParentSessionID != "sess_root" {
			t.Fatalf("Session ParentSessionID roundtrip mismatch: %+v", got)
		}
	})

	// CreateSessionParams.ParentSessionID omitempty + populated JSON round-trip.
	plainCreate := protocol.CreateSessionParams{
		ProjectID: "proj_1",
		Harness:   protocol.HarnessCodex,
	}
	rawCreate, err := json.Marshal(plainCreate)
	if err != nil {
		t.Fatalf("marshal plain CreateSessionParams: %v", err)
	}
	if strings.Contains(string(rawCreate), "parent_session_id") {
		t.Fatalf("expected CreateSessionParams.parent_session_id omitted when empty, got %s", string(rawCreate))
	}
	roundTrip(t, protocol.CreateSessionParams{
		ProjectID:       "proj_1",
		WorktreeID:      "wt_1",
		ParentSessionID: "sess_root",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "high",
		AccessMode:      protocol.AccessAutoEdit,
	}, func(got protocol.CreateSessionParams) {
		if got.ParentSessionID != "sess_root" || got.Harness != protocol.HarnessCodex || got.ReasoningEffort != "high" {
			t.Fatalf("CreateSessionParams roundtrip mismatch: %+v", got)
		}
	})

	// PeerHarnessesParams / PeerHarnessesResult round-trip.
	roundTrip(t, protocol.PeerHarnessesParams{
		ProjectID: "proj_1",
		Harness:   protocol.HarnessCodex,
		Refresh:   true,
	}, func(got protocol.PeerHarnessesParams) {
		if got.ProjectID != "proj_1" || got.Harness != protocol.HarnessCodex || !got.Refresh {
			t.Fatalf("PeerHarnessesParams mismatch: %+v", got)
		}
	})
	roundTrip(t, protocol.PeerHarnessesResult{
		Harnesses: []protocol.HarnessInfo{
			{
				Kind:        protocol.HarnessCodex,
				DisplayName: "Codex",
				Available:   true,
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Efforts: []string{"low", "medium", "high"}},
				},
			},
		},
	}, func(got protocol.PeerHarnessesResult) {
		if len(got.Harnesses) != 1 || got.Harnesses[0].Kind != protocol.HarnessCodex || got.Harnesses[0].BinaryPath != "" || len(got.Harnesses[0].Models) != 1 || len(got.Harnesses[0].Models[0].Efforts) != 3 {
			t.Fatalf("PeerHarnessesResult mismatch: %+v", got)
		}
	})

	// PeerSpawnParams / PeerSpawnResult round-trip (both with and without Message/DeliveredSeq).
	roundTrip(t, protocol.PeerSpawnParams{
		ProjectID:       "proj_1",
		FromSessionID:   "sess_root",
		Harness:         protocol.HarnessAntigravity,
		Model:           "gemini-3-pro",
		ReasoningEffort: "high",
		Title:           "Audit protocol",
		Locale:          "zh-CN",
		Prompt:          "Verify boundary policies",
		Artifacts:       []string{"pkg/protocol/boundary.go"},
		WorktreeID:      "wt_1",
		CreateWorktree:  true,
		WorktreeBranch:  "feat/peer-spawn-audit",
		BaseBranch:      "main",
		AccessMode:      protocol.AccessAsk,
	}, func(got protocol.PeerSpawnParams) {
		if got.FromSessionID != "sess_root" || got.Harness != protocol.HarnessAntigravity ||
			got.Model != "gemini-3-pro" || got.ReasoningEffort != "high" ||
			got.Locale != "zh-CN" || !got.CreateWorktree || got.WorktreeBranch != "feat/peer-spawn-audit" ||
			got.BaseBranch != "main" || got.AccessMode != protocol.AccessAsk ||
			len(got.Artifacts) != 1 || got.Artifacts[0] != "pkg/protocol/boundary.go" {
			t.Fatalf("PeerSpawnParams mismatch: %+v", got)
		}
	})

	minimalSpawnRes := protocol.PeerSpawnResult{
		Session:    childSess,
		Dispatched: false,
		HopDepth:   1,
	}
	rawMinimalSpawn, err := json.Marshal(minimalSpawnRes)
	if err != nil {
		t.Fatalf("marshal minimal PeerSpawnResult: %v", err)
	}
	if strings.Contains(string(rawMinimalSpawn), `"message"`) || strings.Contains(string(rawMinimalSpawn), `"delivered_seq"`) {
		t.Fatalf("expected message and delivered_seq omitted when empty, got %s", string(rawMinimalSpawn))
	}

	spawnMsg := protocol.PeerMessage{
		ID:            "pmsg_spawn_1",
		ProjectID:     "proj_1",
		FromSessionID: "sess_root",
		ToSessionID:   "sess_child",
		Kind:          protocol.PeerMsgSpawn,
		Body:          "Verify boundary policies",
		Artifacts:     []string{"pkg/protocol/boundary.go"},
		HopDepth:      2,
		DeliveredSeq:  99,
		CreatedAt:     now,
	}
	roundTrip(t, protocol.PeerSpawnResult{
		Session:      childSess,
		Message:      &spawnMsg,
		Dispatched:   true,
		HopDepth:     2,
		DeliveredSeq: 99,
	}, func(got protocol.PeerSpawnResult) {
		if got.Session.ParentSessionID != "sess_root" || !got.Dispatched || got.HopDepth != 2 || got.DeliveredSeq != 99 ||
			got.Message == nil || got.Message.ID != "pmsg_spawn_1" || got.Message.Kind != protocol.PeerMsgSpawn {
			t.Fatalf("PeerSpawnResult mismatch: %+v", got)
		}
	})
}

func roundTrip[T any](t *testing.T, in T, check func(T)) {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal %T: %v", in, err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal %T (%s): %v", in, string(raw), err)
	}
	check(out)
}
