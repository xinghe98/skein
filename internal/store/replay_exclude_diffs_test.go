package store_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func setupReplayDiffStore(t *testing.T) (*store.Store, protocol.Session) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "replay_exclude_diffs.sqlite"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Now().UTC()
	proj := protocol.Project{
		ID:            "proj-diff",
		HostID:        "host-local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	sess := protocol.Session{
		ID:        "sess-diff",
		ProjectID: proj.ID,
		HostID:    "host-local",
		Title:     "Diff Exclusion Session",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return st, sess
}

func makeLargeDiffPayload(tag string, sizeBytes int) protocol.DiffUpdatedPayload {
	line := "+" + tag + "_" + strings.Repeat("x", 120) + "\n"
	reps := sizeBytes/len(line) + 1
	return protocol.DiffUpdatedPayload{
		WorktreeID: "wt-diff",
		Patch:      "diff --git a/big.txt b/big.txt\n" + strings.Repeat(line, reps),
		Files: []protocol.DiffFileStat{
			{
				Path:      "big.txt",
				Status:    "M",
				Additions: reps,
			},
		},
		TotalAdditions: reps,
	}
}

func TestReplayEventsExcludeDiffsSessionAndHostBehavior(t *testing.T) {
	ctx := context.Background()
	st, sess := setupReplayDiffStore(t)

	ev1, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-1",
		Prompt: "modify large file",
	})
	if err != nil {
		t.Fatalf("AppendEvent turn.started: %v", err)
	}
	ev2, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "working on it",
	})
	if err != nil {
		t.Fatalf("AppendEvent message.delta: %v", err)
	}
	// Earlier large diff (gets superseded by final diff below via AppendEvent compaction).
	if _, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventDiffUpdated, makeLargeDiffPayload("mid", 300*1024)); err != nil {
		t.Fatalf("AppendEvent mid diff.updated: %v", err)
	}
	ev4, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
	})
	if err != nil {
		t.Fatalf("AppendEvent tool.started: %v", err)
	}
	ev5, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "working on it — done",
	})
	if err != nil {
		t.Fatalf("AppendEvent message.completed: %v", err)
	}
	ev6, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent turn.completed: %v", err)
	}
	// Final event in the session (and entire store) IS a huge multi-hundred-KB diff.updated.
	lastDiff, err := st.AppendEvent(ctx, sess.ID, "turn-1", protocol.EventDiffUpdated, makeLargeDiffPayload("final", 400*1024))
	if err != nil {
		t.Fatalf("AppendEvent final diff.updated: %v", err)
	}

	wantNonDiffSeqs := []uint64{ev1.Seq, ev2.Seq, ev4.Seq, ev5.Seq, ev6.Seq}

	// 1. Session replay with ExcludeDiffs: true omits diff.updated while preserving all
	// other events in ascending Seq order and keeping CurrentSeq accurate even though
	// the session's last event IS diff.updated.
	resExcluded, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID:    sess.ID,
		AfterSeq:     0,
		Limit:        100,
		ExcludeDiffs: true,
	})
	if err != nil {
		t.Fatalf("ReplayEvents(ExcludeDiffs=true): %v", err)
	}
	if resExcluded.HasMore {
		t.Fatalf("expected HasMore=false, got true")
	}
	if !resExcluded.Compacted {
		t.Fatalf("expected Compacted=true, got false")
	}
	if resExcluded.CurrentSeq != lastDiff.Seq {
		t.Fatalf("CurrentSeq = %d, want %d (must include trailing diff.updated watermark)", resExcluded.CurrentSeq, lastDiff.Seq)
	}
	if len(resExcluded.Events) != len(wantNonDiffSeqs) {
		t.Fatalf("len(Events) = %d, want %d", len(resExcluded.Events), len(wantNonDiffSeqs))
	}
	for i, ev := range resExcluded.Events {
		if ev.Type == protocol.EventDiffUpdated {
			t.Fatalf("unexpected diff.updated in ExcludeDiffs=true replay at index %d (seq=%d)", i, ev.Seq)
		}
		if ev.Seq != wantNonDiffSeqs[i] {
			t.Fatalf("event[%d].Seq = %d, want %d", i, ev.Seq, wantNonDiffSeqs[i])
		}
		if i > 0 && ev.Seq <= resExcluded.Events[i-1].Seq {
			t.Fatalf("events not strictly ascending at index %d: %d <= %d", i, ev.Seq, resExcluded.Events[i-1].Seq)
		}
	}

	// 2. Session replay with ExcludeDiffs: false still includes diff.updated as before.
	resIncluded, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID:    sess.ID,
		AfterSeq:     0,
		Limit:        100,
		ExcludeDiffs: false,
	})
	if err != nil {
		t.Fatalf("ReplayEvents(ExcludeDiffs=false): %v", err)
	}
	if resIncluded.CurrentSeq != lastDiff.Seq {
		t.Fatalf("CurrentSeq = %d, want %d", resIncluded.CurrentSeq, lastDiff.Seq)
	}
	if len(resIncluded.Events) != len(wantNonDiffSeqs)+1 {
		t.Fatalf("len(Events) = %d, want %d (non-diff events + latest diff.updated)", len(resIncluded.Events), len(wantNonDiffSeqs)+1)
	}
	lastEv := resIncluded.Events[len(resIncluded.Events)-1]
	if lastEv.Seq != lastDiff.Seq || lastEv.Type != protocol.EventDiffUpdated {
		t.Fatalf("last event = (%d, %s), want (%d, %s)", lastEv.Seq, lastEv.Type, lastDiff.Seq, protocol.EventDiffUpdated)
	}

	// 3. Host-level replay (SessionID == "") ignores ExcludeDiffs so live incremental
	// catch-up still delivers diff.updated updates.
	resHost, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID:    "",
		AfterSeq:     ev6.Seq,
		Limit:        100,
		ExcludeDiffs: true,
	})
	if err != nil {
		t.Fatalf("ReplayEvents(host-level): %v", err)
	}
	if len(resHost.Events) != 1 || resHost.Events[0].Seq != lastDiff.Seq || resHost.Events[0].Type != protocol.EventDiffUpdated {
		t.Fatalf("host-level replay should ignore ExcludeDiffs and return diff.updated seq=%d, got %+v", lastDiff.Seq, resHost.Events)
	}
}

func TestReplayEventsExcludeDiffsMultiPagePaginationAndByteBudget(t *testing.T) {
	ctx := context.Background()
	st, sess := setupReplayDiffStore(t)

	// Interleave 7 non-diff events around a large 320 KiB diff.updated in the middle
	// so pagination crosses past the omitted diff without hiccups.
	var wantSeqs []uint64
	for i := 0; i < 3; i++ {
		ev, err := st.AppendEvent(ctx, sess.ID, "turn-page", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-page",
			Role:      protocol.RoleAssistant,
			Delta:     strings.Repeat("a", 300),
		})
		if err != nil {
			t.Fatalf("AppendEvent pre-diff %d: %v", i, err)
		}
		wantSeqs = append(wantSeqs, ev.Seq)
	}
	diffEv, err := st.AppendEvent(ctx, sess.ID, "turn-page", protocol.EventDiffUpdated, makeLargeDiffPayload("interleaved", 320*1024))
	if err != nil {
		t.Fatalf("AppendEvent interleaved diff.updated: %v", err)
	}
	for i := 0; i < 4; i++ {
		ev, err := st.AppendEvent(ctx, sess.ID, "turn-page", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-page",
			Role:      protocol.RoleAssistant,
			Delta:     strings.Repeat("b", 300),
		})
		if err != nil {
			t.Fatalf("AppendEvent post-diff %d: %v", i, err)
		}
		wantSeqs = append(wantSeqs, ev.Seq)
	}
	latestSeq := wantSeqs[len(wantSeqs)-1]

	// A. Limit-based multi-page pagination (Limit=2) with ExcludeDiffs: true.
	var (
		collected []uint64
		afterSeq  uint64
		pages     int
	)
	for {
		page, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID:    sess.ID,
			AfterSeq:     afterSeq,
			Limit:        2,
			ExcludeDiffs: true,
		})
		if err != nil {
			t.Fatalf("ReplayEvents(limit page %d): %v", pages, err)
		}
		pages++
		if !page.Compacted {
			t.Fatalf("page %d expected Compacted=true", pages)
		}
		if page.CurrentSeq != latestSeq {
			t.Fatalf("page %d CurrentSeq = %d, want %d", pages, page.CurrentSeq, latestSeq)
		}
		for _, ev := range page.Events {
			if ev.Type == protocol.EventDiffUpdated || ev.Seq == diffEv.Seq {
				t.Fatalf("page %d unexpectedly returned diff.updated seq=%d", pages, ev.Seq)
			}
			collected = append(collected, ev.Seq)
			afterSeq = ev.Seq
		}
		if !page.HasMore {
			break
		}
		if pages > 10 {
			t.Fatalf("limit pagination did not converge after %d pages", pages)
		}
	}
	if pages != 4 {
		t.Fatalf("expected 4 pages for 7 non-diff events with Limit=2, got %d", pages)
	}
	if len(collected) != len(wantSeqs) {
		t.Fatalf("collected %d seqs, want %d (%v vs %v)", len(collected), len(wantSeqs), collected, wantSeqs)
	}
	for i := range wantSeqs {
		if collected[i] != wantSeqs[i] {
			t.Fatalf("collected[%d] = %d, want %d", i, collected[i], wantSeqs[i])
		}
	}

	// B. Byte-budget multi-page pagination with a tight maxBytes (1400 bytes) proves
	// the 320 KiB diff.updated is filtered in SQL and never consumes the byte budget.
	st.SetReplayMaxBytesForTest(1400)
	defer st.SetReplayMaxBytesForTest(0)

	collected = nil
	afterSeq = 0
	pages = 0
	for {
		page, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
			SessionID:    sess.ID,
			AfterSeq:     afterSeq,
			Limit:        100,
			ExcludeDiffs: true,
		})
		if err != nil {
			t.Fatalf("ReplayEvents(byte-budget page %d): %v", pages, err)
		}
		pages++
		for _, ev := range page.Events {
			if ev.Type == protocol.EventDiffUpdated {
				t.Fatalf("byte-budget page %d unexpectedly returned diff.updated", pages)
			}
			collected = append(collected, ev.Seq)
			afterSeq = ev.Seq
		}
		if !page.HasMore {
			break
		}
		if pages > 20 {
			t.Fatalf("byte-budget pagination did not converge after %d pages", pages)
		}
	}
	if pages < 2 {
		t.Fatalf("expected byte-budget pagination to split across >= 2 pages, got %d", pages)
	}
	if len(collected) != len(wantSeqs) {
		t.Fatalf("byte-budget collected %d seqs, want %d", len(collected), len(wantSeqs))
	}
	for i := range wantSeqs {
		if collected[i] != wantSeqs[i] {
			t.Fatalf("byte-budget collected[%d] = %d, want %d", i, collected[i], wantSeqs[i])
		}
	}
}
