package client

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSnapshotNormalizesNilMapSlicesToEmptyJSONArrays(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)

	// 1. Project plan.updated with nil Steps (both {"steps":null} and {}).
	planNilEv, err := protocol.NewEventEnvelope(
		1, 1, "sess-plan-nil", "", now,
		protocol.EventPlanUpdated,
		protocol.PlanUpdatedPayload{Steps: nil},
	)
	if err != nil {
		t.Fatalf("NewEventEnvelope(plan.updated): %v", err)
	}
	ps.applyEvent("host-1", *planNilEv)

	cmdsNilEv, err := protocol.NewEventEnvelope(
		2, 2, "sess-plan-nil", "", now,
		protocol.EventCommandsUpdated,
		protocol.CommandsUpdatedPayload{Commands: nil},
	)
	if err != nil {
		t.Fatalf("NewEventEnvelope(commands.updated): %v", err)
	}
	ps.applyEvent("host-1", *cmdsNilEv)

	// 2. Also inject direct nil map slice values across all map-of-slice StateSnapshot fields
	// to verify snapshot() never emits JSON null for any map value or top-level slice.
	ps.worktrees["proj-1"] = nil
	ps.branches["proj-1"] = nil
	ps.worktreeFiles["wt-1"] = nil
	ps.sessionCommands["sess-cmds-nil"] = nil
	ps.plans["sess-raw-nil"] = nil
	ps.approvals["sess-appr-nil"] = nil
	ps.peerOverlaps["proj-1"] = nil
	ps.timelines["sess-nil-tl"] = nil

	snap := ps.snapshot(nil)

	rawBytes, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("json.Marshal(snap): %v", err)
	}
	rawJSON := string(rawBytes)

	if strings.Contains(rawJSON, ":null") {
		t.Fatalf("StateSnapshot JSON must never contain :null map/slice values, got:\n%s", rawJSON)
	}

	for _, wantFragment := range []string{
		`"hosts":[]`,
		`"projects":[]`,
		`"worktrees":{"proj-1":[]}`,
		`"branches":{"proj-1":[]}`,
		`"worktree_files":{"wt-1":[]}`,
		`"approvals":{"sess-appr-nil":[]}`,
		`"peer_overlaps":{"proj-1":[]}`,
		`"sess-plan-nil":[]`,
		`"sess-raw-nil":[]`,
	} {
		if !strings.Contains(rawJSON, wantFragment) {
			t.Fatalf("expected fragment %s in StateSnapshot JSON:\n%s", wantFragment, rawJSON)
		}
	}
	if strings.Contains(rawJSON, `"sess-nil-tl"`) {
		t.Fatalf("expected nil *SessionTimeline entry omitted from timelines map:\n%s", rawJSON)
	}
}

func TestPeerMessageCloneAndMergePreserveToHarnessAndToBranch(t *testing.T) {
	readAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	original := protocol.PeerMessage{
		ID:          "pm-to-fields",
		ProjectID:   "proj",
		ToSessionID: "sess-b",
		ToTitle:     "Beta",
		ToHarness:   protocol.HarnessOMP,
		ToBranch:    "feat/beta",
		Kind:        protocol.PeerMsgQuestion,
		Body:        "hello",
		Artifacts:   []string{"a.go"},
		ReadAt:      &readAt,
	}
	cloned := clonePeerMessage(original)
	if cloned.ToHarness != protocol.HarnessOMP || cloned.ToBranch != "feat/beta" {
		t.Fatalf("clonePeerMessage dropped To fields: %+v", cloned)
	}
	cloned.Artifacts[0] = "mutated"
	if original.Artifacts[0] != "a.go" {
		t.Fatal("clonePeerMessage aliased Artifacts")
	}

	existing := original
	incoming := protocol.PeerMessage{
		ID:      original.ID,
		Kind:    protocol.PeerMsgAnswer,
		Body:    "updated",
		ToTitle: "Beta Updated",
	}
	merged := mergePeerMessageUpdate(existing, incoming)
	if merged.ToHarness != protocol.HarnessOMP || merged.ToBranch != "feat/beta" ||
		merged.ToTitle != "Beta Updated" || merged.Body != "updated" {
		t.Fatalf("mergePeerMessageUpdate lost To fields: %+v", merged)
	}
	if merged.ReadAt == nil || !merged.ReadAt.Equal(readAt) {
		t.Fatalf("mergePeerMessageUpdate dropped ReadAt: %+v", merged)
	}
}
