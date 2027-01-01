package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func setupCompactionTestSession(t *testing.T, ctx context.Context, st *store.Store, sessID string) {
	t.Helper()
	_ = st.UpsertProject(ctx, protocol.Project{
		ID:            "proj_compact",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/workspace/skein",
		DefaultBranch: "main",
	})
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         sessID,
		ProjectID:  "proj_compact",
		HostID:     "local",
		Title:      "Compaction Session " + sessID,
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
	}); err != nil {
		t.Fatalf("CreateSession(%s): %v", sessID, err)
	}
}

func TestIncrementalTurnCompactionOnMessageAndTurnCompleted(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "incremental-compact.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	const sid = "sess_inc_1"
	setupCompactionTestSession(t, ctx, st, sid)

	// Start turn 1.
	evStart, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_1",
		Prompt: "Analyze repository",
	})
	if err != nil {
		t.Fatalf("AppendEvent turn_started: %v", err)
	}

	// Emit 400 per-token thought deltas -> should coalesce into 1 row on turn_completed.
	var wantThought strings.Builder
	var firstThoughtSeq uint64
	for i := 0; i < 400; i++ {
		tok := fmt.Sprintf("step-%03d ", i)
		wantThought.WriteString(tok)
		ev, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th_1",
			Delta:     tok,
		})
		if err != nil {
			t.Fatalf("AppendEvent thought delta %d: %v", i, err)
		}
		if i == 0 {
			firstThoughtSeq = ev.Seq
		}
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th_1",
		DurationMs: 2450,
		Completed:  true,
	}); err != nil {
		t.Fatalf("AppendEvent thought completed: %v", err)
	}

	// Emit an interleaved message (deltas before tool.started, completed after tool.updated)
	// so the earliest seq anchor must survive while intermediate deltas are pruned.
	evInterleavedFirst, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg_interleaved",
		Role:      protocol.RoleAssistant,
		Delta:     "Checking ",
	})
	if err != nil {
		t.Fatalf("AppendEvent msg_interleaved first: %v", err)
	}
	for i := 0; i < 25; i++ {
		if _, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg_interleaved",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("chunk%d ", i),
		}); err != nil {
			t.Fatalf("AppendEvent msg_interleaved %d: %v", i, err)
		}
	}

	// Emit tool.started + 30 tool.updated rows with incremental OutputDelta and evolving stats.
	evToolStart, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc_1",
		Name:       "run_command",
		Kind:       "execute",
		Status:     "running",
	})
	if err != nil {
		t.Fatalf("AppendEvent tool_started: %v", err)
	}
	var wantToolOut strings.Builder
	var lastToolUpdateSeq uint64
	for i := 0; i < 30; i++ {
		chunk := fmt.Sprintf("line-%02d\n", i)
		wantToolOut.WriteString(chunk)
		status := "running"
		var locs []protocol.FileLocation
		var add, del int
		if i == 10 {
			locs = []protocol.FileLocation{{Path: "internal/store/compaction.go", StartLine: 1}}
		}
		if i == 29 {
			status = "done"
			add = 18
			del = 3
		}
		ev, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
			ToolCallID:  "tc_1",
			Status:      status,
			OutputDelta: chunk,
			Locations:   locs,
			Additions:   add,
			Deletions:   del,
		})
		if err != nil {
			t.Fatalf("AppendEvent tool_updated %d: %v", i, err)
		}
		lastToolUpdateSeq = ev.Seq
	}

	// Complete the interleaved message -> should keep 1 empty-delta anchor at evInterleavedFirst.Seq.
	if _, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg_interleaved",
		Role:      protocol.RoleAssistant,
		Content:   "Checking completed cleanly.",
	}); err != nil {
		t.Fatalf("AppendEvent msg_interleaved completed: %v", err)
	}

	// Emit a contiguous final message (100 deltas followed immediately by message.completed)
	// -> all 100 deltas must be deleted immediately on message.completed.
	for i := 0; i < 100; i++ {
		if _, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg_final",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("tok-%d ", i),
		}); err != nil {
			t.Fatalf("AppendEvent msg_final delta %d: %v", i, err)
		}
	}
	evFinalDone, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg_final",
		Role:      protocol.RoleAssistant,
		Content:   "All checks passed.",
	})
	if err != nil {
		t.Fatalf("AppendEvent msg_final completed: %v", err)
	}

	// Complete the turn -> coalesces thought.delta + tool.updated in the same atomic tx.
	evTurnDone, err := st.AppendEvent(ctx, sid, "turn_1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn_1",
		StopReason: "end_turn",
		DurationMs: 4200,
	})
	if err != nil {
		t.Fatalf("AppendEvent turn_completed: %v", err)
	}

	// CurrentSeq must never regress.
	if st.CurrentSeq() != evTurnDone.Seq {
		t.Fatalf("CurrentSeq = %d, want %d", st.CurrentSeq(), evTurnDone.Seq)
	}

	res, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: sid,
		AfterSeq:  0,
		Limit:     1000,
	})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	if res.HasMore {
		t.Fatalf("expected all compacted events to fit in 1 page, got HasMore=true (len=%d)", len(res.Events))
	}

	// Expected surviving rows (8 total instead of 561!):
	// 1. turn.started
	// 2. thought.delta (coalesced at firstThoughtSeq)
	// 3. message.delta (empty anchor for msg_interleaved at evInterleavedFirst.Seq)
	// 4. tool.started
	// 5. tool.updated (coalesced at lastToolUpdateSeq)
	// 6. message.completed (msg_interleaved)
	// 7. message.completed (msg_final; all 100 deltas purged)
	// 8. turn.completed
	if len(res.Events) != 8 {
		var types []string
		for _, e := range res.Events {
			types = append(types, fmt.Sprintf("%d:%s", e.Seq, e.Type))
		}
		t.Fatalf("compacted event count = %d (%v), want 8", len(res.Events), types)
	}

	if res.Events[0].Seq != evStart.Seq || res.Events[0].Type != protocol.EventTurnStarted {
		t.Fatalf("event[0] = %d:%s, want turn.started", res.Events[0].Seq, res.Events[0].Type)
	}

	// Verify coalesced thought row.
	if res.Events[1].Seq != firstThoughtSeq || res.Events[1].Type != protocol.EventThoughtDelta {
		t.Fatalf("event[1] = %d:%s, want seq=%d thought.delta", res.Events[1].Seq, res.Events[1].Type, firstThoughtSeq)
	}
	var gotThought protocol.ThoughtDeltaPayload
	if err := json.Unmarshal(res.Events[1].Payload, &gotThought); err != nil {
		t.Fatalf("unmarshal thought: %v", err)
	}
	if gotThought.ThoughtID != "th_1" || gotThought.Delta != wantThought.String() || gotThought.DurationMs != 2450 || !gotThought.Completed {
		t.Fatalf("unexpected coalesced thought: id=%q len=%d wantLen=%d dur=%d completed=%v",
			gotThought.ThoughtID, len(gotThought.Delta), wantThought.Len(), gotThought.DurationMs, gotThought.Completed)
	}

	// Verify interleaved message anchor keeps original seq & empty delta before tool.started.
	if res.Events[2].Seq != evInterleavedFirst.Seq || res.Events[2].Type != protocol.EventMessageDelta {
		t.Fatalf("event[2] = %d:%s, want anchor seq=%d message.delta", res.Events[2].Seq, res.Events[2].Type, evInterleavedFirst.Seq)
	}
	var anchorMsg protocol.MessageDeltaPayload
	if err := json.Unmarshal(res.Events[2].Payload, &anchorMsg); err != nil {
		t.Fatalf("unmarshal anchorMsg: %v", err)
	}
	if anchorMsg.MessageID != "msg_interleaved" || anchorMsg.Delta != "" {
		t.Fatalf("unexpected anchor message payload: %+v", anchorMsg)
	}

	// Verify tool.started + coalesced tool.updated at lastToolUpdateSeq.
	if res.Events[3].Seq != evToolStart.Seq || res.Events[3].Type != protocol.EventToolCallStarted {
		t.Fatalf("event[3] = %d:%s, want tool.started", res.Events[3].Seq, res.Events[3].Type)
	}
	if res.Events[4].Seq != lastToolUpdateSeq || res.Events[4].Type != protocol.EventToolCallUpdated {
		t.Fatalf("event[4] = %d:%s, want seq=%d tool.updated", res.Events[4].Seq, res.Events[4].Type, lastToolUpdateSeq)
	}
	var gotTool protocol.ToolCallUpdatePayload
	if err := json.Unmarshal(res.Events[4].Payload, &gotTool); err != nil {
		t.Fatalf("unmarshal tool: %v", err)
	}
	if gotTool.ToolCallID != "tc_1" || gotTool.Status != "done" || gotTool.OutputDelta != wantToolOut.String() ||
		len(gotTool.Locations) != 1 || gotTool.Locations[0].Path != "internal/store/compaction.go" ||
		gotTool.Additions != 18 || gotTool.Deletions != 3 {
		t.Fatalf("unexpected coalesced tool update: %+v", gotTool)
	}

	// Verify msg_final has only message.completed (no deltas left).
	if res.Events[6].Seq != evFinalDone.Seq || res.Events[6].Type != protocol.EventMessageCompleted {
		t.Fatalf("event[6] = %d:%s, want msg_final message.completed", res.Events[6].Seq, res.Events[6].Type)
	}
	if res.Events[7].Seq != evTurnDone.Seq || res.Events[7].Type != protocol.EventTurnCompleted {
		t.Fatalf("event[7] = %d:%s, want turn.completed", res.Events[7].Seq, res.Events[7].Type)
	}
}

func TestStartupCompactionCoalescesBloatedLegacyDBAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-bloat.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	const idleSID = "sess_bloated_idle"
	const runningSID = "sess_live_running"
	setupCompactionTestSession(t, ctx, st, idleSID)
	setupCompactionTestSession(t, ctx, st, runningSID)
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Seed a bloated pre-compaction SQLite DB directly via raw INSERTs (simulating an
	// existing state.db with thousands of token deltas before upgrading skeind).
	rawDB, err := sql.Open("sqlite", dbPath+"?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	tx, err := rawDB.BeginTx(ctx, nil)
	if err != nil {
		_ = rawDB.Close()
		t.Fatalf("begin raw tx: %v", err)
	}
	var seqCounter uint64
	insertRaw := func(sid string, sSeq uint64, turnID string, typ protocol.EventType, payload any) uint64 {
		t.Helper()
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", typ, err)
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO session_events (session_id, session_seq, turn_id, event_type, payload_json, created_at_ms)
			VALUES (?, ?, ?, ?, ?, ?)
		`, sid, sSeq, turnID, string(typ), string(b), time.Now().UTC().UnixMilli())
		if err != nil {
			t.Fatalf("raw insert (%s, %s): %v", sid, typ, err)
		}
		id, _ := res.LastInsertId()
		seqCounter = uint64(id)
		return seqCounter
	}

	var idleSSeq uint64
	nextIdleSeq := func() uint64 { idleSSeq++; return idleSSeq }

	insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "Deep task"})
	// 5,000 thought deltas split across two separate thought blocks sharing the same thought_id
	// (separated by Completed=true) to verify split fidelity!
	var wantTh1, wantTh2 strings.Builder
	for i := 0; i < 3000; i++ {
		tok := fmt.Sprintf("a%d ", i)
		wantTh1.WriteString(tok)
		insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th_shared", Delta: tok,
		})
	}
	insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_shared", DurationMs: 1500, Completed: true,
	})
	for i := 0; i < 2000; i++ {
		tok := fmt.Sprintf("b%d ", i)
		wantTh2.WriteString(tok)
		insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th_shared", Delta: tok,
		})
	}
	insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_shared", DurationMs: 900, Completed: true,
	})

	// 1,000 message deltas + completion.
	for i := 0; i < 1000; i++ {
		insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m1", Role: protocol.RoleAssistant, Delta: "word ",
		})
	}
	insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Content: "Final concise answer.",
	})
	insertRaw(idleSID, nextIdleSeq(), "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})

	// Running session with an active uncompleted turn: its uncompleted thought.delta rows
	// must stay untouched on reopen, while completed thought blocks are safe to coalesce.
	var runSSeq uint64
	nextRunSeq := func() uint64 { runSSeq++; return runSSeq }
	insertRaw(runningSID, nextRunSeq(), "t_live", protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t_live", Prompt: "Running"})
	insertRaw(runningSID, nextRunSeq(), "t_live", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th_live", Delta: "part1 "})
	insertRaw(runningSID, nextRunSeq(), "t_live", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{ThoughtID: "th_live", Delta: "part2 "})
	maxRawSeq := seqCounter

	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET status = 'running', last_seq = ?, session_seq = ? WHERE id = ?`, maxRawSeq, runSSeq, runningSID); err != nil {
		t.Fatalf("update running session status: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit raw tx: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close rawDB: %v", err)
	}

	// Reopen via store.Open -> triggers startup compaction.
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if reopened.CurrentSeq() != maxRawSeq {
		_ = reopened.Close()
		t.Fatalf("CurrentSeq = %d, want %d (must not regress)", reopened.CurrentSeq(), maxRawSeq)
	}

	idleReplay, err := reopened.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: idleSID,
		AfterSeq:  0,
		Limit:     100,
	})
	if err != nil {
		_ = reopened.Close()
		t.Fatalf("ReplayEvents(idleSID): %v", err)
	}
	if idleReplay.HasMore {
		_ = reopened.Close()
		t.Fatalf("expected compacted idle session to fit in 1 page, got HasMore=true")
	}
	// Expected: turn.started, thought1, thought2, message.completed, turn.completed = 5 rows (down from 6,006!)
	if len(idleReplay.Events) != 5 {
		_ = reopened.Close()
		t.Fatalf("compacted idle session rows = %d, want 5", len(idleReplay.Events))
	}
	var gotTh1, gotTh2 protocol.ThoughtDeltaPayload
	_ = json.Unmarshal(idleReplay.Events[1].Payload, &gotTh1)
	_ = json.Unmarshal(idleReplay.Events[2].Payload, &gotTh2)
	if gotTh1.Delta != wantTh1.String() || !gotTh1.Completed || gotTh1.DurationMs != 1500 {
		_ = reopened.Close()
		t.Fatalf("thought block 1 mismatch: len=%d want=%d completed=%v dur=%d", len(gotTh1.Delta), wantTh1.Len(), gotTh1.Completed, gotTh1.DurationMs)
	}
	if gotTh2.Delta != wantTh2.String() || !gotTh2.Completed || gotTh2.DurationMs != 900 {
		_ = reopened.Close()
		t.Fatalf("thought block 2 mismatch: len=%d want=%d completed=%v dur=%d", len(gotTh2.Delta), wantTh2.Len(), gotTh2.Completed, gotTh2.DurationMs)
	}

	// Verify active running session's open thought deltas were NOT prematurely compacted.
	runReplay, err := reopened.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: runningSID,
		AfterSeq:  0,
		Limit:     100,
	})
	if err != nil {
		_ = reopened.Close()
		t.Fatalf("ReplayEvents(runningSID): %v", err)
	}
	if len(runReplay.Events) != 3 {
		_ = reopened.Close()
		t.Fatalf("running session open turn events = %d, want 3 (untouched)", len(runReplay.Events))
	}

	// Second reopen must be strictly idempotent.
	if err := reopened.Close(); err != nil {
		t.Fatalf("Close reopened: %v", err)
	}
	reopened2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer func() { _ = reopened2.Close() }()

	idleReplay2, err := reopened2.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: idleSID,
		AfterSeq:  0,
		Limit:     100,
	})
	if err != nil {
		t.Fatalf("ReplayEvents second reopen: %v", err)
	}
	if len(idleReplay2.Events) != len(idleReplay.Events) {
		t.Fatalf("second reopen changed event count: %d vs %d", len(idleReplay2.Events), len(idleReplay.Events))
	}
	for i := range idleReplay.Events {
		if idleReplay2.Events[i].Seq != idleReplay.Events[i].Seq ||
			string(idleReplay2.Events[i].Payload) != string(idleReplay.Events[i].Payload) {
			t.Fatalf("second reopen mutated event[%d]", i)
		}
	}
}

func TestCompactionRespectsChunkBoundsSteerBarriersApprovalsAndEmptyCompletion(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "edge-cases.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	const sid = "sess_edges"
	setupCompactionTestSession(t, ctx, st, sid)

	// 1. Oversized thought block (> 256 KiB total) splits into multiple <= 256 KiB chunks,
	// with Completed=true ONLY on the final chunk.
	if _, err := st.AppendEvent(ctx, sid, "turn_big", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_big", Prompt: "Big reasoning",
	}); err != nil {
		t.Fatalf("turn_started big: %v", err)
	}
	chunk10K := strings.Repeat("r", 10*1024)
	var wantBig strings.Builder
	for i := 0; i < 60; i++ { // 600 KiB total -> 3 chunks (250K + 250K + 100K)
		wantBig.WriteString(chunk10K)
		if _, err := st.AppendEvent(ctx, sid, "turn_big", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th_big", Delta: chunk10K,
		}); err != nil {
			t.Fatalf("thought big %d: %v", i, err)
		}
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_big", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_big", DurationMs: 9900, Completed: true,
	}); err != nil {
		t.Fatalf("thought big done: %v", err)
	}
	// Empty MessageCompleted must preserve message.delta rows.
	if _, err := st.AppendEvent(ctx, sid, "turn_big", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m_empty_comp", Role: protocol.RoleAssistant, Delta: "kept-text",
	}); err != nil {
		t.Fatalf("msg delta empty comp: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_big", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m_empty_comp", Role: protocol.RoleAssistant, Content: "",
	}); err != nil {
		t.Fatalf("msg completed empty: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_big", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "turn_big", StopReason: "end_turn",
	}); err != nil {
		t.Fatalf("turn_completed big: %v", err)
	}

	// 2. Steered turn: pre-steer & post-steer thoughts and messages must stay separated by turn.steered.
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_steer", Prompt: "Initial",
	}); err != nil {
		t.Fatalf("turn_steer start: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_s", Delta: "pre-1 ",
	}); err != nil {
		t.Fatalf("pre thought 1: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_s", Delta: "pre-2",
	}); err != nil {
		t.Fatalf("pre thought 2: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m_s", Role: protocol.RoleAssistant, Delta: "pre-msg",
	}); err != nil {
		t.Fatalf("pre msg: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID: "turn_steer", Instruction: "Change direction",
	}); err != nil {
		t.Fatalf("turn.steered: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_s", Delta: "post-1 ",
	}); err != nil {
		t.Fatalf("post thought 1: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th_s", Delta: "post-2", Completed: true,
	}); err != nil {
		t.Fatalf("post thought 2: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m_s", Role: protocol.RoleAssistant, Delta: "post-msg",
	}); err != nil {
		t.Fatalf("post msg delta: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m_s", Role: protocol.RoleAssistant, Content: "pre-msgpost-msg",
	}); err != nil {
		t.Fatalf("post msg completed: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_steer", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "turn_steer", StopReason: "end_turn",
	}); err != nil {
		t.Fatalf("turn_steer completed: %v", err)
	}

	// 3. Approval boundary inside tool.updated run must not merge updates across approval.resolved.
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_appr", Prompt: "Run cmd",
	}); err != nil {
		t.Fatalf("turn_appr start: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc_a", Name: "bash", Kind: "execute", Status: "running",
	}); err != nil {
		t.Fatalf("tc_a start: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_a", Status: "running", OutputDelta: "pre-appr-1 ",
	}); err != nil {
		t.Fatalf("tc_a upd 1: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_a", Status: "running", OutputDelta: "pre-appr-2 ",
	}); err != nil {
		t.Fatalf("tc_a upd 2: %v", err)
	}
	evApprReq, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr_a", SessionID: sid, TurnID: "turn_appr", ToolCallID: "tc_a", Kind: protocol.ApprovalCommand, Command: "ls",
	})
	if err != nil {
		t.Fatalf("appr_a req: %v", err)
	}
	evApprRes, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "appr_a", SessionID: sid, Decision: protocol.DecisionApproveOnce,
	})
	if err != nil {
		t.Fatalf("appr_a res: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_a", Status: "running", OutputDelta: "post-appr-1 ",
	}); err != nil {
		t.Fatalf("tc_a upd 3: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc_a", Status: "done", OutputDelta: "post-appr-2",
	}); err != nil {
		t.Fatalf("tc_a upd 4: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sid, "turn_appr", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "turn_appr", StopReason: "end_turn",
	}); err != nil {
		t.Fatalf("turn_appr completed: %v", err)
	}

	res, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sid, AfterSeq: 0, Limit: 500})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}

	// Verify big thought chunks.
	var bigThoughts []protocol.ThoughtDeltaPayload
	var emptyCompDeltaKept bool
	var preSteerThought, postSteerThought string
	var steerMsgDeltas int
	var preApprToolSeq, postApprToolSeq uint64
	for _, ev := range res.Events {
		switch {
		case ev.TurnID == "turn_big" && ev.Type == protocol.EventThoughtDelta:
			var p protocol.ThoughtDeltaPayload
			_ = json.Unmarshal(ev.Payload, &p)
			bigThoughts = append(bigThoughts, p)
		case ev.TurnID == "turn_big" && ev.Type == protocol.EventMessageDelta:
			var p protocol.MessageDeltaPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if p.MessageID == "m_empty_comp" && p.Delta == "kept-text" {
				emptyCompDeltaKept = true
			}
		case ev.TurnID == "turn_steer" && ev.Type == protocol.EventThoughtDelta:
			var p protocol.ThoughtDeltaPayload
			_ = json.Unmarshal(ev.Payload, &p)
			if strings.HasPrefix(p.Delta, "pre-") {
				preSteerThought += p.Delta
			} else if strings.HasPrefix(p.Delta, "post-") {
				postSteerThought += p.Delta
			}
		case ev.TurnID == "turn_steer" && ev.Type == protocol.EventMessageDelta:
			steerMsgDeltas++
		case ev.TurnID == "turn_appr" && ev.Type == protocol.EventToolCallUpdated:
			if ev.Seq < evApprReq.Seq {
				preApprToolSeq = ev.Seq
			} else if ev.Seq > evApprRes.Seq {
				postApprToolSeq = ev.Seq
			}
		}
	}

	if len(bigThoughts) != 3 {
		t.Fatalf("expected 600 KiB thought split into 3 chunks (<=256KiB each), got %d", len(bigThoughts))
	}
	var gotBig strings.Builder
	for i, ch := range bigThoughts {
		if len(ch.Delta) > 256*1024 {
			t.Fatalf("chunk[%d] len=%d exceeded 256 KiB", i, len(ch.Delta))
		}
		if i < len(bigThoughts)-1 && (ch.Completed || ch.DurationMs != 0) {
			t.Fatalf("non-final chunk[%d] must have Completed=false DurationMs=0, got %+v", i, ch)
		}
		if i == len(bigThoughts)-1 && (!ch.Completed || ch.DurationMs != 9900) {
			t.Fatalf("final chunk must have Completed=true DurationMs=9900, got %+v", ch)
		}
		gotBig.WriteString(ch.Delta)
	}
	if gotBig.String() != wantBig.String() {
		t.Fatalf("reconstructed big thought len=%d, want %d", gotBig.Len(), wantBig.Len())
	}
	if !emptyCompDeltaKept {
		t.Fatal("expected EventMessageDelta preserved when EventMessageCompleted had empty Content")
	}
	if preSteerThought != "pre-1 pre-2" || postSteerThought != "post-1 post-2" {
		t.Fatalf("steered thoughts corrupted: pre=%q post=%q", preSteerThought, postSteerThought)
	}
	if steerMsgDeltas != 2 {
		t.Fatalf("expected steered turn message deltas preserved (2), got %d", steerMsgDeltas)
	}
	if preApprToolSeq == 0 || postApprToolSeq == 0 {
		t.Fatalf("expected tool.updated kept on both sides of approval boundary, got pre=%d post=%d", preApprToolSeq, postApprToolSeq)
	}

	// Verify reopen idempotency on chunked rows too.
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = st2.Close() }()
	res2, err := st2.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sid, AfterSeq: 0, Limit: 500})
	if err != nil {
		t.Fatalf("ReplayEvents after reopen: %v", err)
	}
	if len(res2.Events) != len(res.Events) {
		t.Fatalf("reopen altered chunked/edge-case row count: %d vs %d", len(res2.Events), len(res.Events))
	}
}
