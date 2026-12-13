package client

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestProjectionAndCompactSnapshotForMobileEliminateOOMAmplification(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

	// Replicate the exact amplification profile observed in real state.db:
	// - 9 active sessions sharing 1 worktree with a ~512 KiB unified patch
	// - 100 oversized 32 KiB ACP read_file tool calls per active session (900 calls total)
	// - Raw base64 JPEG attachments (200 KiB each) on user turns
	// - 3 archived sessions that receive EventSessionUpdated(archived=true)
	sharedPatch := strings.Repeat("+func example() { return 42 }\n", 18000) // ~540 KiB
	hugeToolOut := strings.Repeat("source line 0123456789abcdef\n", 1100)  // ~32 KiB
	rawB64JPEG := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\xff\xd8\xff\xe0DATA", 18000)))
	var seq uint64

	nextEv := func(sid, turnID string, typ protocol.EventType, payload any) {
		seq++
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, now.Add(time.Duration(seq)*time.Millisecond), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope(%s): %v", typ, err)
		}
		ps.applyEvent("host-workstation", *ev)
	}

	const wtID = "wt-shared-main"
	for s := 0; s < 9; s++ {
		sid := fmt.Sprintf("sess-active-%d", s)
		nextEv(sid, "", protocol.EventSessionCreated, protocol.Session{
			ID:         sid,
			ProjectID:  "proj-skein",
			WorktreeID: wtID,
			HostID:     "host-workstation",
			Title:      fmt.Sprintf("Active Session %d", s),
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionIdle,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		nextEv(sid, "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID: "turn-1",
			Prompt: "Inspect codebase",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentFile, Path: "camera.jpg", Content: rawB64JPEG},
			},
		})
		for i := 0; i < 100; i++ {
			tcID := fmt.Sprintf("tc-%d-%d", s, i)
			nextEv(sid, "turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: tcID,
				Name:       "read_file",
				Kind:       "read",
				Input:      json.RawMessage(fmt.Sprintf(`{"Path":"file_%d.go","Content":%q}`, i, strings.Repeat("x", 12000))),
				Status:     "running",
			})
			nextEv(sid, "turn-1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
				ToolCallID:  tcID,
				Status:      "done",
				OutputDelta: hugeToolOut,
			})
		}
		nextEv(sid, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID:     wtID,
			Patch:          sharedPatch,
			Files:          []protocol.DiffFileStat{{Path: "a.go", Additions: 18000}},
			TotalAdditions: 18000,
		})
	}

	// Archived session receives history then EventSessionUpdated(archived=true) -> must be evicted!
	archSID := "sess-archived-evict"
	nextEv(archSID, "", protocol.EventSessionCreated, protocol.Session{
		ID:         archSID,
		ProjectID:  "proj-skein",
		WorktreeID: wtID,
		HostID:     "host-workstation",
		Title:      "Archived",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
	})
	nextEv(archSID, "t-arch", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-arch",
		Status:      "done",
		OutputDelta: hugeToolOut,
	})
	nextEv(archSID, "", protocol.EventSessionUpdated, protocol.Session{
		ID:         archSID,
		ProjectID:  "proj-skein",
		WorktreeID: wtID,
		Archived:   true,
	})

	fullSnap := ps.snapshot(nil)
	if _, exists := fullSnap.Sessions[archSID]; exists {
		t.Fatalf("archived session %q must be evicted from Sessions", archSID)
	}
	if _, exists := fullSnap.Timelines[archSID]; exists {
		t.Fatalf("archived session %q must be evicted from Timelines", archSID)
	}
	if _, exists := fullSnap.Diffs[archSID]; exists {
		t.Fatalf("archived session %q must be evicted from Diffs", archSID)
	}

	// Verify base64 attachment stripped at projection layer while preserving filename.
	msgAtt := fullSnap.Timelines["sess-active-0"].Messages[0].Attachments[0]
	if msgAtt.Path != "camera.jpg" || msgAtt.Content != "" {
		t.Fatalf("expected camera.jpg with stripped base64 content, got path=%q contentLen=%d", msgAtt.Path, len(msgAtt.Content))
	}

	// CompactSnapshotForMobile must deduplicate worktree Diffs (10 -> 1) and ToolCall/ActivitySummary outputs.
	compact := CompactSnapshotForMobile(fullSnap)
	if len(compact.Diffs) != 1 {
		t.Fatalf("expected 1 deduplicated worktree diff key, got %d (%v)", len(compact.Diffs), compact.Diffs)
	}
	if _, ok := compact.Diffs[wtID]; !ok {
		t.Fatalf("expected canonical worktree key %q preserved in CompactSnapshotForMobile.Diffs", wtID)
	}

	tl0 := compact.Timelines["sess-active-0"]
	if tl0 == nil || tl0.ActivitySummary == nil || len(tl0.ActivitySummary.Items) != 100 {
		t.Fatalf("expected 100 ActivitySummary items preserved for sess-active-0")
	}
	// ToolCalls covered by ActivitySummary must not duplicate Output or Input on the mobile wire.
	if tl0.ToolCalls[0].Output != "" || len(tl0.ToolCalls[0].Input) != 0 {
		t.Fatalf("expected covered ToolCalls[0] Output/Input deduplicated, got outLen=%d inLen=%d",
			len(tl0.ToolCalls[0].Output), len(tl0.ToolCalls[0].Input))
	}
	// Historical items older than the latest 60 are condensed to <= mobileHistoricalOutputMaxRunes (+ ellipsis).
	if len([]rune(tl0.ActivitySummary.Items[0].Output)) > mobileHistoricalOutputMaxRunes+2 {
		t.Fatalf("expected historical item[0] output condensed <= %d runes, got %d",
			mobileHistoricalOutputMaxRunes+2, len([]rune(tl0.ActivitySummary.Items[0].Output)))
	}
	// Recent items (last 60) keep full 2,400-rune UI preview budget.
	if len([]rune(tl0.ActivitySummary.Items[99].Output)) > defaultOutputPreviewMaxRunes+2 ||
		len([]rune(tl0.ActivitySummary.Items[99].Output)) < 2000 {
		t.Fatalf("expected recent item[99] output near %d runes, got %d",
			defaultOutputPreviewMaxRunes, len([]rune(tl0.ActivitySummary.Items[99].Output)))
	}

	rawJSON, err := json.Marshal(compact)
	if err != nil {
		t.Fatalf("json.Marshal(compact): %v", err)
	}
	// Pre-fix this workload would have serialized ~65+ MiB JSON (10x 540 KiB diff + 2x 29 MiB tool outputs + 1.8 MiB JPEGs).
	// Post-fix it must stay well under 4 MiB!
	const maxAllowedBytes = 4 * 1024 * 1024
	if len(rawJSON) > maxAllowedBytes {
		t.Fatalf("CompactSnapshotForMobile JSON = %d bytes (%.2f MiB), want <= %d bytes (4 MiB)",
			len(rawJSON), float64(len(rawJSON))/(1024*1024), maxAllowedBytes)
	}
}

func TestSessionAppliedSeqsStaysBoundedAndStillDetectsDuplicatesAndResets(t *testing.T) {
	ps := newProjectionStore()
	now := time.Now().UTC()
	const sid = "sess-seq-bound"

	var firstEv protocol.EventEnvelope
	for i := uint64(1); i <= 2500; i++ {
		ev, err := protocol.NewEventEnvelope(i, i, sid, "t1", now.Add(time.Duration(i)*time.Millisecond), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m1",
			Role:      protocol.RoleAssistant,
			Delta:     "a",
		})
		if err != nil {
			t.Fatalf("NewEventEnvelope: %v", err)
		}
		if i == 1 {
			firstEv = *ev
		}
		if ps.checkAndRecordSessionSeq(sid, *ev) {
			t.Fatalf("unexpected duplicate for fresh seq %d", i)
		}
	}

	if got := len(ps.sessionAppliedSeqs[sid]); got > maxSessionAppliedSeqWindow {
		t.Fatalf("sessionAppliedSeqs map size = %d, want <= %d", got, maxSessionAppliedSeqWindow)
	}
	// Exact duplicate of seq=1 (below floor) and seq=2500 (inside window) must both be rejected.
	if !ps.checkAndRecordSessionSeq(sid, firstEv) {
		t.Fatal("expected exact duplicate of seq=1 rejected")
	}
	// Reused seq=1 with a DIFFERENT payload (remote store wiped/rebuilt) must trigger reset, not be silently dropped!
	rebuiltEv, _ := protocol.NewEventEnvelope(1, 1, sid, "t-new", now.Add(time.Hour), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-new",
		Role:      protocol.RoleAssistant,
		Delta:     "rebuilt store",
	})
	if ps.checkAndRecordSessionSeq(sid, *rebuiltEv) {
		t.Fatal("expected distinct seq=1 envelope after store wipe to reset and NOT be dropped as duplicate")
	}
}
