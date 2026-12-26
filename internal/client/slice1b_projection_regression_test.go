package client

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

func mustSlice1BEnvelope(t *testing.T, seq uint64, sid, turnID string, ts time.Time, typ protocol.EventType, payload any) protocol.EventEnvelope {
	t.Helper()
	env, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, ts, typ, payload)
	if err != nil {
		t.Fatalf("NewEventEnvelope(%s, seq=%d): %v", typ, seq, err)
	}
	return *env
}

// P0-1: Unbackfilled session receiving >512 live deltas compacts live seqs into
// sessionLiveAppliedRange without raising sessionAppliedFloor across unbackfilled 1..1000.
func TestP0_1_LiveDeltaCompactionBeforeBackfillPreservesHistoricalMessages(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	const sid = "sess-p01-whitebox"

	// Hydrate session metadata as if restored at initial_seq=1000 (not yet backfilled).
	ps.upsertAuthoritativeSession(protocol.Session{
		ID:         sid,
		ProjectID:  "proj-1",
		WorktreeID: "wt-1",
		HostID:     "host-1",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionRunning,
		LastSeq:    1000,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, true)

	// Receive 600 live deltas (seq 1001..1600) triggering compaction of sessionAppliedSeqs.
	for seq := uint64(1001); seq <= 1600; seq++ {
		ev := mustSlice1BEnvelope(t, seq, sid, "live-t", now.Add(time.Duration(seq)*time.Millisecond), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "live-m",
			Role:      protocol.RoleAssistant,
			Delta:     "a",
		})
		ps.applyEvent("host-1", ev)
	}

	if got := len(ps.sessionAppliedSeqs[sid]); got > maxSessionAppliedSeqWindow {
		t.Fatalf("expected sessionAppliedSeqs bounded <= %d during live stream, got %d", maxSessionAppliedSeqWindow, got)
	}
	if floor := ps.sessionAppliedFloor[sid]; floor != 0 {
		t.Fatalf("expected sessionAppliedFloor to stay 0 before backfill, got %d", floor)
	}
	if lr, ok := ps.sessionLiveAppliedRange[sid]; !ok || lr.lo < 1001 || lr.hi < 1001 {
		t.Fatalf("expected compacted live seqs tracked in sessionLiveAppliedRange >= 1001, got ok=%v range=%+v", ok, lr)
	}

	// Replay 1..1000 across two backfill pages.
	page1 := make([]protocol.EventEnvelope, 0, 500)
	page2 := make([]protocol.EventEnvelope, 0, 500)
	for seq := uint64(1); seq <= 1000; seq++ {
		var ev protocol.EventEnvelope
		if seq == 1 {
			ev = mustSlice1BEnvelope(t, 1, sid, "", now, protocol.EventSessionCreated, protocol.Session{
				ID:        sid,
				ProjectID: "proj-1",
				HostID:    "host-1",
				Harness:   protocol.HarnessAntigravity,
				Status:    protocol.SessionIdle,
				CreatedAt: now,
				UpdatedAt: now,
			})
		} else {
			ev = mustSlice1BEnvelope(t, seq, sid, fmt.Sprintf("hist-t-%d", seq), now.Add(time.Duration(seq)*time.Millisecond), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: fmt.Sprintf("hist-m-%d", seq),
				Role:      protocol.RoleAssistant,
				Content:   fmt.Sprintf("msg-%d", seq),
			})
		}
		if seq <= 500 {
			page1 = append(page1, ev)
		} else {
			page2 = append(page2, ev)
		}
	}

	ps.applySessionHistoryEventsCore("host-1", sid, page1, true, false)
	ps.applySessionHistoryEventsCore("host-1", sid, page2, true, false)
	ps.sortSessionTimelineBySeq(sid)
	ps.markSessionBackfilled(sid)

	tl := ps.timelines[sid]
	if tl == nil {
		t.Fatal("expected timeline")
	}
	// 999 historical messages (seq 2..1000) + 1 live message (seq 1001..1600) = 1000 messages.
	if len(tl.Messages) != 1000 {
		t.Fatalf("expected all 1000 messages (999 historical + 1 live), got %d", len(tl.Messages))
	}
	if tl.Messages[0].Seq != 2 || tl.Messages[0].Content != "msg-2" {
		t.Fatalf("expected seq=2 historical message first, got %+v", tl.Messages[0])
	}
	if tl.Messages[998].Seq != 1000 || tl.Messages[998].Content != "msg-1000" {
		t.Fatalf("expected seq=1000 historical message at index 998, got %+v", tl.Messages[998])
	}
	if tl.Messages[999].ID != "live-m" || len(tl.Messages[999].Content) != 600 {
		t.Fatalf("expected live message intact with 600 chars, got id=%q len=%d", tl.Messages[999].ID, len(tl.Messages[999].Content))
	}
	if got := len(ps.sessionAppliedSeqs[sid]); got > maxSessionAppliedSeqWindow {
		t.Fatalf("expected sessionAppliedSeqs bounded <= %d after backfill, got %d", maxSessionAppliedSeqWindow, got)
	}
	if _, stillLiveRange := ps.sessionLiveAppliedRange[sid]; stillLiveRange {
		t.Fatal("expected sessionLiveAppliedRange collapsed into sessionAppliedFloor on markSessionBackfilled")
	}
}

// P0-2: Live-before-backfill out-of-order hardening across messages, thoughts,
// tool calls, approvals, errors, plans, diffs, and queued turns.
func TestP0_2_LiveBeforeBackfillOutOfOrderHardening(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 5, 0, 0, time.UTC)

	t.Run("MessagesCompletedAndStreamingOutOfOrder", func(t *testing.T) {
		ps := newProjectionStore()
		const sid = "sess-ooo-msg"

		// Completed message arrives live first at seq=20.
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 20, sid, "t1", now.Add(20*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "m-done",
			Role:      protocol.RoleAssistant,
			Content:   "Final completed text",
		}))
		// Streaming message receives newer live delta seq=32 first.
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 32, sid, "t2", now.Add(32*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-stream",
			Role:      protocol.RoleAssistant,
			Delta:     " world!",
		}))

		// Backfill delivers older events out-of-order:
		// seq=15 delta for m-done, seq=18 older completion for m-done, seq=30 & seq=31 deltas for m-stream.
		ps.applySessionHistoryEvents("h1", sid, []protocol.EventEnvelope{
			mustSlice1BEnvelope(t, 15, sid, "t1", now.Add(15*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "m-done",
				Role:      protocol.RoleAssistant,
				Delta:     "older-chunk",
			}),
			mustSlice1BEnvelope(t, 18, sid, "t1", now.Add(18*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "m-done",
				Role:      protocol.RoleAssistant,
				Content:   "Older stale completion",
			}),
			mustSlice1BEnvelope(t, 30, sid, "t2", now.Add(30*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "m-stream",
				Role:      protocol.RoleAssistant,
				Delta:     "Hello",
			}),
			mustSlice1BEnvelope(t, 31, sid, "t2", now.Add(31*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "m-stream",
				Role:      protocol.RoleAssistant,
				Delta:     " dear",
			}),
		})

		tl := ps.timelines[sid]
		if len(tl.Messages) != 2 {
			t.Fatalf("expected 2 messages, got %d: %+v", len(tl.Messages), tl.Messages)
		}
		if tl.Messages[0].ID != "m-done" || tl.Messages[0].Streaming || tl.Messages[0].Content != "Final completed text" || tl.Messages[0].Seq != 15 || tl.Messages[0].LastSeq != 20 {
			t.Fatalf("completed message corrupted by backfill: %+v", tl.Messages[0])
		}
		if tl.Messages[1].ID != "m-stream" || !tl.Messages[1].Streaming || tl.Messages[1].Content != "Hello dear world!" || tl.Messages[1].Seq != 30 || tl.Messages[1].LastSeq != 32 {
			t.Fatalf("streaming message out-of-order chunks misordered: %+v", tl.Messages[1])
		}
	})

	t.Run("ThoughtsCompletedAndStreamingOutOfOrder", func(t *testing.T) {
		ps := newProjectionStore()
		const sid = "sess-ooo-th"

		// Live completed thought tail arrives first (seq=22).
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 22, sid, "t1", now.Add(22*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID:  "th-1",
			Delta:      " conclusion.",
			DurationMs: 1200,
			Completed:  true,
		}))
		// Live open thought receives newer chunk seq=42 first.
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 42, sid, "t2", now.Add(42*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th-2",
			Delta:     " step-2",
			Completed: false,
		}))

		// Backfill delivers earlier deltas for both thoughts.
		ps.applySessionHistoryEvents("h1", sid, []protocol.EventEnvelope{
			mustSlice1BEnvelope(t, 20, sid, "t1", now.Add(20*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-1",
				Delta:     "First",
				Completed: false,
			}),
			mustSlice1BEnvelope(t, 21, sid, "t1", now.Add(21*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-1",
				Delta:     " reasoning",
				Completed: false,
			}),
			mustSlice1BEnvelope(t, 40, sid, "t2", now.Add(40*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-2",
				Delta:     "step-1",
				Completed: false,
			}),
		})

		tl := ps.timelines[sid]
		if len(tl.Thoughts) != 2 {
			t.Fatalf("expected 2 thoughts (no ::seg1 duplicate), got %d: %+v", len(tl.Thoughts), tl.Thoughts)
		}
		if tl.Thoughts[0].ThoughtID != "th-1" || !tl.Thoughts[0].Completed || tl.Thoughts[0].Content != "First reasoning conclusion." || tl.Thoughts[0].Seq != 20 || tl.Thoughts[0].LastSeq != 22 {
			t.Fatalf("completed thought mis-merged during backfill: %+v", tl.Thoughts[0])
		}
		if tl.Thoughts[1].ThoughtID != "th-2" || tl.Thoughts[1].Completed || tl.Thoughts[1].Content != "step-1 step-2" || tl.Thoughts[1].Seq != 40 || tl.Thoughts[1].LastSeq != 42 {
			t.Fatalf("open thought out-of-order chunks misordered: %+v", tl.Thoughts[1])
		}
	})

	t.Run("ToolCallLiveDoneBeforeHistoricalStartedAndRunningUpdate", func(t *testing.T) {
		ps := newProjectionStore()
		const sid = "sess-ooo-tool"

		// Live completion update arrives at seq=52 before backfill.
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 52, sid, "t1", now.Add(52*time.Second), protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
			ToolCallID:  "tc-1",
			Status:      "done",
			OutputDelta: "line2\n",
			Additions:   12,
			Deletions:   3,
		}))
		// Stamp an approval decision live.
		ps.timelines[sid].ToolCalls[0].ApprovalDecision = ApprovalDecisionAllowedOnce

		// Backfill delivers historical Started (seq=50) and intermediate running Updated (seq=51).
		ps.applySessionHistoryEvents("h1", sid, []protocol.EventEnvelope{
			mustSlice1BEnvelope(t, 50, sid, "t1", now.Add(50*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-1",
				Name:       "run_command",
				Kind:       "command",
				Input:      json.RawMessage(`{"command":"go test ./..."}`),
				Status:     "running",
			}),
			mustSlice1BEnvelope(t, 51, sid, "t1", now.Add(51*time.Second), protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
				ToolCallID:  "tc-1",
				Status:      "running",
				OutputDelta: "line1\n",
			}),
		})

		tl := ps.timelines[sid]
		if len(tl.ToolCalls) != 1 {
			t.Fatalf("expected 1 merged tool call, got %d", len(tl.ToolCalls))
		}
		tc := tl.ToolCalls[0]
		if tc.Status != "done" {
			t.Fatalf("expected terminal status 'done' preserved, got %q", tc.Status)
		}
		if tc.Name != "run_command" || tc.Kind != "command" || !strings.Contains(string(tc.Input), "go test") {
			t.Fatalf("expected missing metadata merged from historical ToolCallStarted, got %+v", tc)
		}
		if tc.Output != "line1\nline2\n" {
			t.Fatalf("expected seq-ordered tool output 'line1\\nline2\\n', got %q", tc.Output)
		}
		if tc.Additions != 12 || tc.Deletions != 3 || tc.ApprovalDecision != ApprovalDecisionAllowedOnce {
			t.Fatalf("expected stats & approval decision preserved, got +%d/-%d decision=%q", tc.Additions, tc.Deletions, tc.ApprovalDecision)
		}
		if tc.Seq != 50 || tc.LastSeq != 52 {
			t.Fatalf("expected Seq=50 LastSeq=52, got Seq=%d LastSeq=%d", tc.Seq, tc.LastSeq)
		}
	})

	t.Run("ApprovalsErrorsPlansDiffsAndQueuesNeverResurrect", func(t *testing.T) {
		ps := newProjectionStore()
		const sid = "sess-ooo-state"

		// Live state at seq 100..108:
		// - approval appr-1 already resolved at seq=100
		// - live turn t2 started at seq=101 (clearing any prior error) with running tool tc-live at seq=102
		// - newer plan at seq=103
		// - newer diff at seq=104
		// - queue item q-1 already dispatched at seq=105
		// - live error on t2 at seq=106
		// - live pending approval appr-live on t2 at seq=107
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 100, sid, "t1", now.Add(100*time.Second), protocol.EventApprovalResolved, protocol.ApprovalResolution{
			ApprovalID: "appr-1",
			SessionID:  sid,
			Decision:   protocol.DecisionApproveOnce,
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 101, sid, "t2", now.Add(101*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "t2",
			Prompt:  "Live turn 2",
			Harness: protocol.HarnessCodex,
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 102, sid, "t2", now.Add(102*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "tc-live",
			Name:       "read_file",
			Status:     "running",
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 103, sid, "t2", now.Add(103*time.Second), protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
			Steps: []protocol.PlanStep{{ID: "p2", Title: "Current Plan", Status: "in_progress"}},
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 104, sid, "t2", now.Add(104*time.Second), protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
			WorktreeID:     "wt-1",
			TotalAdditions: 42,
			TotalDeletions: 7,
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 105, sid, "t2", now.Add(105*time.Second), protocol.EventTurnQueued, protocol.TurnQueuedPayload{
			QueueID:   "q-1",
			SessionID: sid,
			Action:    "dispatched",
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 106, sid, "t2", now.Add(106*time.Second), protocol.EventSessionError, protocol.SessionErrorPayload{
			Recoverable: true,
			Error:       protocol.RPCError{ErrorCode: protocol.ErrInternal, Message: "Live warning"},
		}))
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 107, sid, "t2", now.Add(107*time.Second), protocol.EventApprovalRequested, protocol.ApprovalRequest{
			ApprovalID: "appr-live",
			SessionID:  sid,
			TurnID:     "t2",
			Kind:       protocol.ApprovalCommand,
			Command:    "go test",
		}))

		// Backfill older Turn 1 events (seq 10..20):
		// - Turn 1 started (must NOT clear seq=106 live error or finalize seq=102 live tool!)
		// - Historical approval appr-1 (resolved at seq=100) + appr-unclosed (cleared by t1 TurnCompleted at seq=19)
		// - Historical error at seq=14
		// - Stale plan at seq=15, stale diff at seq=16
		// - Stale queue "queued" for q-1 at seq=17
		// - Turn 1 completed at seq=19
		ps.applySessionHistoryEvents("h1", sid, []protocol.EventEnvelope{
			mustSlice1BEnvelope(t, 10, sid, "t1", now.Add(10*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  "t1",
				Prompt:  "Historical turn 1",
				Harness: protocol.HarnessCodex,
			}),
			mustSlice1BEnvelope(t, 11, sid, "t1", now.Add(11*time.Second), protocol.EventApprovalRequested, protocol.ApprovalRequest{
				ApprovalID: "appr-1",
				SessionID:  sid,
				TurnID:     "t1",
				Kind:       protocol.ApprovalCommand,
				Command:    "old cmd",
			}),
			mustSlice1BEnvelope(t, 12, sid, "t1", now.Add(12*time.Second), protocol.EventApprovalRequested, protocol.ApprovalRequest{
				ApprovalID: "appr-unclosed",
				SessionID:  sid,
				TurnID:     "t1",
				Kind:       protocol.ApprovalCommand,
				Command:    "unclosed t1 cmd",
			}),
			mustSlice1BEnvelope(t, 14, sid, "t1", now.Add(14*time.Second), protocol.EventSessionError, protocol.SessionErrorPayload{
				Recoverable: false,
				Error:       protocol.RPCError{ErrorCode: protocol.ErrInternal, Message: "Old stale error"},
			}),
			mustSlice1BEnvelope(t, 15, sid, "t1", now.Add(15*time.Second), protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
				Steps: []protocol.PlanStep{{ID: "p1", Title: "Stale Plan", Status: "pending"}},
			}),
			mustSlice1BEnvelope(t, 16, sid, "t1", now.Add(16*time.Second), protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
				WorktreeID:     "wt-1",
				TotalAdditions: 1,
				TotalDeletions: 1,
			}),
			mustSlice1BEnvelope(t, 17, sid, "t1", now.Add(17*time.Second), protocol.EventTurnQueued, protocol.TurnQueuedPayload{
				QueueID:   "q-1",
				SessionID: sid,
				Prompt:    "Already dispatched",
				Action:    "queued",
			}),
			mustSlice1BEnvelope(t, 19, sid, "t1", now.Add(19*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     "t1",
				StopReason: "end_turn",
			}),
		})

		tl := ps.timelines[sid]
		// Only appr-live remains pending; appr-1 and appr-unclosed must NOT be present.
		if len(ps.approvals[sid]) != 1 || ps.approvals[sid][0].ApprovalID != "appr-live" {
			t.Fatalf("expected only appr-live pending, got %+v", ps.approvals[sid])
		}
		if tl.LastError == nil || tl.LastError.Error.Message != "Live warning" {
			t.Fatalf("expected live error 'Live warning' preserved (not wiped or overwritten by stale error), got %+v", tl.LastError)
		}
		if len(tl.ToolCalls) != 1 || tl.ToolCalls[0].ToolCallID != "tc-live" || tl.ToolCalls[0].Status != "running" {
			t.Fatalf("expected live running tool tc-live preserved (not finalized by historical TurnStarted), got %+v", tl.ToolCalls)
		}
		if len(ps.plans[sid]) != 1 || ps.plans[sid][0].Title != "Current Plan" {
			t.Fatalf("expected newer plan preserved, got %+v", ps.plans[sid])
		}
		if ps.diffs[sid].TotalAdditions != 42 || ps.diffs[sid].TotalDeletions != 7 {
			t.Fatalf("expected newer diff preserved, got %+v", ps.diffs[sid])
		}
		if len(tl.QueuedTurns) != 0 {
			t.Fatalf("expected already-dispatched queue item q-1 not resurrected, got %+v", tl.QueuedTurns)
		}
	})
}

// P1-1: Empty MessageID on EventMessageCompleted matches active streaming message in ev.TurnID.
func TestP1_1_EmptyMessageIDCompletionMergesWithStreamingTurnMessage(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 10, 10, 0, 0, time.UTC)
	const sid = "sess-p11"

	ps.applyEvent("h1", mustSlice1BEnvelope(t, 1, sid, "t1", now, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "",
		Role:      protocol.RoleAssistant,
		Delta:     "Hello ",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 2, sid, "t1", now.Add(time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "",
		Role:      protocol.RoleAssistant,
		Content:   "Hello world",
	}))
	// Also verify empty MessageID with empty TurnID falls back to msg-<seq>.
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 3, sid, "", now.Add(2*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "",
		Role:      protocol.RoleAssistant,
		Content:   "Unkeyed reply",
	}))

	tl := ps.timelines[sid]
	if len(tl.Messages) != 2 {
		t.Fatalf("expected 2 messages (merged t1 + unkeyed fallback), got %d: %+v", len(tl.Messages), tl.Messages)
	}
	if tl.Messages[0].ID != "msg-t1" || tl.Messages[0].Content != "Hello world" || tl.Messages[0].Streaming {
		t.Fatalf("expected merged streaming message msg-t1, got %+v", tl.Messages[0])
	}
	if tl.Messages[1].ID != "msg-3" || tl.Messages[1].Content != "Unkeyed reply" {
		t.Fatalf("expected fallback msg-3 for empty turnID, got %+v", tl.Messages[1])
	}
}

// P1-2: Identical tool call & worklog IDs across distinct turns never overwrite each other.
func TestP1_2_ToolCallAndWorkLogScopedByTurnID(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 10, 15, 0, 0, time.UTC)
	const sid = "sess-p12"

	ps.applyEvent("h1", mustSlice1BEnvelope(t, 1, sid, "turn-1", now, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "call_1",
		Name:       "read_file",
		Kind:       "read",
		Status:     "done",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 2, sid, "turn-1", now.Add(time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl_1",
		TurnID:  "turn-1",
		Title:   "Turn 1 log",
		Kind:    "tool",
		Status:  "done",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 3, sid, "turn-2", now.Add(2*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "call_1",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 4, sid, "turn-2", now.Add(3*time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl_1",
		TurnID:  "turn-2",
		Title:   "Turn 2 log",
		Kind:    "tool",
		Status:  "running",
	}))

	tl := ps.timelines[sid]
	if len(tl.ToolCalls) != 2 {
		t.Fatalf("expected 2 tool calls across turn-1 and turn-2, got %d: %+v", len(tl.ToolCalls), tl.ToolCalls)
	}
	if len(tl.WorkLog) != 2 {
		t.Fatalf("expected 2 worklogs across turn-1 and turn-2, got %d: %+v", len(tl.WorkLog), tl.WorkLog)
	}
	sum := SummarizeActivity(tl.ToolCalls, tl.WorkLog)
	if sum.TotalCount != 4 {
		t.Fatalf("expected 4 distinct activity items (2 turns x 2 ids), got %d: %+v", sum.TotalCount, sum.Items)
	}

	snap := ps.snapshot(nil)
	compact := CompactSnapshotForMobile(snap)
	ctl := compact.Timelines[sid]
	if ctl == nil || ctl.ActivitySummary == nil || ctl.ActivitySummary.TotalCount != 4 {
		t.Fatalf("expected compacted mobile snapshot to retain all 4 turn-scoped items, got %+v", ctl)
	}
}

// P1-4: appendBoundedToolOutput preserves head + tail and accurately updates omitted count.
func TestP1_4_AppendBoundedToolOutputHeadAndTailPreservation(t *testing.T) {
	const maxRunes = 40
	// First chunk reaches exact maxRunes.
	out := appendBoundedToolOutput("", "HEAD_0123456789_____TAIL_0123456789_____", maxRunes)
	if utf8.RuneCountInString(out) != maxRunes {
		t.Fatalf("expected exact %d runes before overflow, got %d", maxRunes, utf8.RuneCountInString(out))
	}
	// Second chunk overflows exact maxRunes -> splits into head + marker + tail.
	out = appendBoundedToolOutput(out, "NEXT_CHUNK_11111", maxRunes)
	if !strings.HasPrefix(out, "HEAD_0123456789_____") {
		t.Fatalf("expected head preserved, got %q", out)
	}
	if !strings.HasSuffix(out, "NEXT_CHUNK_11111") {
		t.Fatalf("expected newest tail preserved, got %q", out)
	}
	if !strings.Contains(out, "(+16 chars omitted)") {
		t.Fatalf("expected exact (+16 chars omitted) marker, got %q", out)
	}
	// Third chunk updates omitted count and keeps newest tail.
	out = appendBoundedToolOutput(out, "FINAL_9999", maxRunes)
	if !strings.HasPrefix(out, "HEAD_0123456789_____") {
		t.Fatalf("expected head preserved after third chunk, got %q", out)
	}
	if !strings.HasSuffix(out, "FINAL_9999") {
		t.Fatalf("expected newest tail preserved after third chunk, got %q", out)
	}
	if !strings.Contains(out, "(+26 chars omitted)") {
		t.Fatalf("expected exact (+26 chars omitted) marker after third chunk, got %q", out)
	}
}

// P1-5: Markdown-safe truncation closes fences, drops broken link/image/table tails, and respects rune limits.
func TestP1_5_TruncateMarkdownSafeRunesAndCollabCompaction(t *testing.T) {
	t.Run("ClosesBacktickFence", func(t *testing.T) {
		src := "Intro line\n```go\nfunc main() {\n\tfmt.Println(\"hello world from skein\")\n}\n```"
		got := truncateMarkdownSafeRunes(src, 42)
		if utf8.RuneCountInString(got) > 42 {
			t.Fatalf("exceeded maxRunes 42: got %d (%q)", utf8.RuneCountInString(got), got)
		}
		if !strings.Contains(got, "\n```\n…") {
			t.Fatalf("expected unclosed backtick fence closed cleanly, got %q", got)
		}
	})

	t.Run("ClosesTildeFence", func(t *testing.T) {
		src := "Header\n~~~python\nprint('alpha beta gamma delta epsilon')\n~~~"
		got := truncateMarkdownSafeRunes(src, 36)
		if utf8.RuneCountInString(got) > 36 {
			t.Fatalf("exceeded maxRunes 36: got %d (%q)", utf8.RuneCountInString(got), got)
		}
		if !strings.Contains(got, "\n~~~\n…") {
			t.Fatalf("expected unclosed tilde fence closed cleanly, got %q", got)
		}
	})

	t.Run("DropsBrokenTrailingLinkAndImageAndTableDelimiter", func(t *testing.T) {
		linkSrc := "Read the docs [architecture guide](https://example.com/very/long/url/that/gets/cut)"
		gotLink := truncateMarkdownSafeRunes(linkSrc, 48)
		if strings.Contains(gotLink, "](") || strings.Contains(gotLink, "[architecture") {
			t.Fatalf("expected broken trailing link dropped, got %q", gotLink)
		}

		imgSrc := "See preview ![screenshot](https://example.com/images/very-long-name.png)"
		gotImg := truncateMarkdownSafeRunes(imgSrc, 35)
		if strings.Contains(gotImg, "![") {
			t.Fatalf("expected broken trailing image dropped, got %q", gotImg)
		}

		tableSrc := "Summary\n| Col A | Col B |\n| ----- | :---- |\n| val1  | val2  |"
		gotTable := truncateMarkdownSafeRunes(tableSrc, 38)
		if strings.Contains(gotTable, "| -----") {
			t.Fatalf("expected partial table delimiter dropped, got %q", gotTable)
		}
	})

	t.Run("CJKValidUTF8AndMobileCollabCompaction", func(t *testing.T) {
		cjk := "说明文字\n```go\n// 中文注释内容非常长需要被安全截断并闭合代码块\nvar x = 1\n```\n" + strings.Repeat("甲乙丙丁", 400)
		got := truncateMarkdownSafeRunes(cjk, 48)
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) > 48 {
			t.Fatalf("invalid UTF-8 or exceeded bound: valid=%v runes=%d", utf8.ValidString(got), utf8.RuneCountInString(got))
		}
		if !strings.Contains(got, "\n```\n…") {
			t.Fatalf("expected fenced code block closed on CJK text, got %q", got)
		}

		c := &SubagentCollab{
			Brief: "Intro\n```go\n" + strings.Repeat("fmt.Println(\"x\")\n", 120) + "```",
		}
		c = compactHistoricalCollabForMobile(c)
		if utf8.RuneCountInString(c.Brief) > mobileHistoricalCollabBriefMaxRunes {
			t.Fatalf("expected compacted brief <= %d runes, got %d", mobileHistoricalCollabBriefMaxRunes, utf8.RuneCountInString(c.Brief))
		}
		if inFence, _, _ := scanUnclosedMarkdownFence(c.Brief); inFence {
			t.Fatalf("expected compacted mobile collab brief to have no unclosed fence: %q", c.Brief)
		}
	})
}

// P1-6: lightweightSnapshotFor{Grouping,LiveActivity,Attention} detect in-harness subagents
// and enrich cross-harness child sessions identically to full Snapshot().
func TestP1_6_LightweightSnapshotsPreserveInHarnessSubagentsAndEnrichment(t *testing.T) {
	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	now := time.Date(2026, 12, 26, 10, 20, 0, 0, time.UTC)
	const (
		hostID   = "host-p16"
		projID   = "proj-p16"
		wtID     = "wt-p16"
		parentID = "sess-parent"
		childID  = "sess-child"
	)

	pool.mu.Lock()
	pool.hosts[hostID] = &hostEntry{
		state: HostState{
			Host:  protocol.HostInfo{ID: hostID, Name: "box"},
			Phase: PhaseLive,
		},
	}
	pool.hostOrder = []string{hostID}
	pool.proj.projects[projID] = protocol.Project{
		ID:            projID,
		HostID:        hostID,
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
	}
	pool.proj.projectHosts[projID] = hostID
	pool.proj.worktrees[projID] = []protocol.WorktreeInfo{{
		ID:        wtID,
		ProjectID: projID,
		Name:      "main",
		Branch:    "main",
		IsMain:    true,
	}}
	pool.proj.upsertAuthoritativeSession(protocol.Session{
		ID:         parentID,
		ProjectID:  projID,
		WorktreeID: wtID,
		HostID:     hostID,
		Title:      "Parent Session",
		Harness:    protocol.HarnessAntigravity,
		Model:      "claude-sonnet-4",
		Status:     protocol.SessionRunning,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, true)
	pool.proj.upsertAuthoritativeSession(protocol.Session{
		ID:              childID,
		ParentSessionID: parentID,
		ProjectID:       projID,
		WorktreeID:      wtID,
		HostID:          hostID,
		Title:           "Child Subagent",
		Role:            "reviewer",
		Harness:         protocol.HarnessCodex,
		Status:          protocol.SessionRunning,
		Ephemeral:       true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, true)
	pool.proj.applyEvent(hostID, mustSlice1BEnvelope(t, 1, parentID, "t1", now, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t1",
		Prompt:  "Run parallel research",
		Harness: protocol.HarnessAntigravity,
	}))
	pool.proj.applyEvent(hostID, mustSlice1BEnvelope(t, 2, parentID, "t1", now.Add(time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "sub-in-harness",
		Name:       "invoke_subagent",
		Kind:       "subagent",
		Input:      json.RawMessage(`{"Role":"Codebase Researcher","Prompt":"Inspect projection"}`),
		Status:     "running",
	}))
	pool.proj.applyEvent(hostID, mustSlice1BEnvelope(t, 3, parentID, "t1", now.Add(2*time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-child",
		TurnID:  "t1",
		Title:   "Reviewer",
		Kind:    "subagent",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: childID,
			Role:           "reviewer",
			Harness:        protocol.HarnessCodex,
			Model:          "gpt-5-codex",
			Ephemeral:      true,
		},
	}))
	pool.mu.Unlock()

	fullSnap := pool.Snapshot()

	// Verify BuildActiveSubagentsByParent produces identical in-harness + child enrichment
	// on all 3 lightweight snapshot projections compared to full Snapshot().
	fullSubs := BuildActiveSubagentsByParent(fullSnap)
	if len(fullSubs[parentID]) != 2 {
		t.Fatalf("expected 2 active subagents (in-harness + child) on full snapshot, got %+v", fullSubs[parentID])
	}
	pool.mu.RLock()
	hosts := pool.collectHostStatesLocked()
	lightGroupingSnap := pool.proj.lightweightSnapshotForGrouping(hosts, SidebarGroupAttention)
	lightLiveSnap := pool.proj.lightweightSnapshotForLiveActivity(hosts)
	lightAttnSnap := pool.proj.lightweightSnapshotForAttention(hosts)
	pool.mu.RUnlock()

	for name, lightSnap := range map[string]StateSnapshot{
		"grouping":     lightGroupingSnap,
		"liveActivity": lightLiveSnap,
		"attention":    lightAttnSnap,
	} {
		lightSubs := BuildActiveSubagentsByParent(lightSnap)
		if !reflect.DeepEqual(lightSubs, fullSubs) {
			t.Fatalf("lightweightSnapshotFor(%s) BuildActiveSubagentsByParent mismatch:\nlight=%+v\nfull=%+v", name, lightSubs, fullSubs)
		}
	}

	fullGroups := GroupSessions(fullSnap, SidebarGroupAttention, SidebarSortUpdated, "")
	lightGroups := pool.GroupedSessions(SidebarGroupAttention, SidebarSortUpdated, "")
	if !reflect.DeepEqual(lightGroups, fullGroups) {
		t.Fatalf("GroupedSessions mismatch:\nlight=%+v\nfull=%+v", lightGroups, fullGroups)
	}

	fullLive := ComputeLiveActivityState(fullSnap)
	lightLive := pool.ComputeLiveActivityState()
	if !reflect.DeepEqual(lightLive, fullLive) {
		t.Fatalf("ComputeLiveActivityState mismatch:\nlight=%+v\nfull=%+v", lightLive, fullLive)
	}

	fullAttn := BuildAttentionBuckets(fullSnap)
	lightAttn := pool.BuildAttentionBuckets()
	if !reflect.DeepEqual(lightAttn, fullAttn) {
		t.Fatalf("BuildAttentionBuckets mismatch:\nlight=%+v\nfull=%+v", lightAttn, fullAttn)
	}
}

// P1-7: Pending subagent is active during an active turn; stale "working" in-harness
// subagent on a completed/stopped/errored/superseded turn or idle parent is NOT pinned.
func TestP1_7_ActiveSubagentPendingAndStaleWorkingGating(t *testing.T) {
	pendingItem := ActivityItem{
		ID:       "sub-pending",
		TurnID:   "t1",
		Category: ActivityCategorySubagent,
		Status:   "pending",
		Active:   true,
		Collab:   &SubagentCollab{Kind: CollabKindAssignment, Phase: "pending", DisplayName: "Researcher"},
	}
	workingItem := ActivityItem{
		ID:       "sub-working",
		TurnID:   "t1",
		Category: ActivityCategorySubagent,
		Status:   "running",
		Active:   true,
		Collab:   &SubagentCollab{Kind: CollabKindAssignment, Phase: "working", DisplayName: "Builder"},
	}

	if !isTimelineSubagentItemActive(pendingItem, true) {
		t.Fatal("expected pending subagent to be active when turnActive=true")
	}
	if isTimelineSubagentItemActive(pendingItem, false) {
		t.Fatal("expected pending subagent to be inactive when turnActive=false")
	}
	if !isTimelineSubagentItemActive(workingItem, true) {
		t.Fatal("expected working subagent to be active when turnActive=true")
	}
	if isTimelineSubagentItemActive(workingItem, false) {
		t.Fatal("expected stale working subagent to be inactive when turnActive=false")
	}

	// Verify end-to-end via ResolveActiveSubagentsForParent on completed turn & superseded turn.
	parentIdle := protocol.Session{ID: "p1", Status: protocol.SessionIdle}
	tlCompleted := &SessionTimeline{
		SessionID: "p1",
		Turns:     map[string]TurnSummary{"t1": {TurnID: "t1", Completed: true, StopReason: "end_turn"}},
		ActivitySummary: &ActivitySummary{
			Items: []ActivityItem{workingItem},
		},
	}
	snapCompleted := StateSnapshot{
		Sessions:  map[string]protocol.Session{"p1": parentIdle},
		Timelines: map[string]*SessionTimeline{"p1": tlCompleted},
	}
	if got := ResolveActiveSubagentsForParent(snapCompleted, "p1"); len(got) != 0 {
		t.Fatalf("expected stale working in-harness subagent NOT pinned on completed/idle parent, got %+v", got)
	}

	parentRunning := protocol.Session{ID: "p1", Status: protocol.SessionRunning}
	tlPending := &SessionTimeline{
		SessionID: "p1",
		Messages:  []TimelineMessage{{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser}},
		ActivitySummary: &ActivitySummary{
			Items: []ActivityItem{pendingItem},
		},
	}
	snapPending := StateSnapshot{
		Sessions:  map[string]protocol.Session{"p1": parentRunning},
		Timelines: map[string]*SessionTimeline{"p1": tlPending},
	}
	if got := ResolveActiveSubagentsForParent(snapPending, "p1"); len(got) != 1 || got[0].SourceItemID != "sub-pending" {
		t.Fatalf("expected pending subagent pinned immediately on running turn, got %+v", got)
	}

	// Superseded turn (Turn 2 started while Turn 1 left a stale "working" in-harness subagent) must NOT pin Turn 1's subagent.
	tlSuperseded := &SessionTimeline{
		SessionID: "p1",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser},
			{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser},
		},
		ActivitySummary: &ActivitySummary{
			Items: []ActivityItem{workingItem}, // TurnID: "t1"
		},
	}
	snapSuperseded := StateSnapshot{
		Sessions:  map[string]protocol.Session{"p1": parentRunning},
		Timelines: map[string]*SessionTimeline{"p1": tlSuperseded},
	}
	if got := ResolveActiveSubagentsForParent(snapSuperseded, "p1"); len(got) != 0 {
		t.Fatalf("expected stale working subagent on superseded turn t1 NOT pinned when t2 is active, got %+v", got)
	}
}

// P1-8: Approval lifecycle transitions & turn-scoped Step 3 fallback.
func TestP1_8_ApprovalLifecycleTransitionsAndTurnScopedFallback(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 25, 0, 0, time.UTC)

	t.Run("SyncApprovalDoesNotFlipCompletedTurnToRunning", func(t *testing.T) {
		ps := newProjectionStore()
		const sid = "sess-p18-sync"
		ps.sessions[sid] = protocol.Session{ID: sid, Status: protocol.SessionWaitingApproval, UnreadApprovals: 1}
		ps.timelines[sid] = &SessionTimeline{
			SessionID: sid,
			Messages:  []TimelineMessage{{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser}},
			Turns:     map[string]TurnSummary{"t1": {TurnID: "t1", Completed: true, StopReason: "end_turn"}},
		}
		ps.replaceApprovalsForSession("h1", sid, nil)
		if got := ps.sessions[sid].Status; got != protocol.SessionIdle {
			t.Fatalf("expected completed turn to transition to SessionIdle, got %q", got)
		}

		// Errored turn transitions to SessionError.
		ps.sessions[sid] = protocol.Session{ID: sid, Status: protocol.SessionWaitingApproval, UnreadApprovals: 1}
		ps.timelines[sid].Turns["t1"] = TurnSummary{TurnID: "t1", Completed: true, StopReason: "error"}
		ps.replaceApprovalsForSession("h1", sid, nil)
		if got := ps.sessions[sid].Status; got != protocol.SessionError {
			t.Fatalf("expected errored turn to transition to SessionError, got %q", got)
		}
	})

	t.Run("CancelledApprovalClearsWaitingApproval", func(t *testing.T) {
		ps := newProjectionStore()
		const sid = "sess-p18-cancel"
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 1, sid, "t1", now, protocol.EventApprovalRequested, protocol.ApprovalRequest{
			ApprovalID: "appr-c",
			SessionID:  sid,
			TurnID:     "t1",
			Kind:       protocol.ApprovalCommand,
			Command:    "rm -rf /tmp/x",
		}))
		if ps.sessions[sid].Status != protocol.SessionWaitingApproval {
			t.Fatalf("expected SessionWaitingApproval, got %q", ps.sessions[sid].Status)
		}
		ps.applyEvent("h1", mustSlice1BEnvelope(t, 2, sid, "t1", now.Add(time.Second), protocol.EventApprovalResolved, protocol.ApprovalResolution{
			ApprovalID: "appr-c",
			SessionID:  sid,
			Decision:   protocol.DecisionDeny,
			Note:       "cancelled",
		}))
		if ps.sessions[sid].Status == protocol.SessionWaitingApproval {
			t.Fatal("expected cancelled approval resolution to clear SessionWaitingApproval")
		}
		if ps.sessions[sid].Status != protocol.SessionIdle {
			t.Fatalf("expected SessionIdle after cancelled approval, got %q", ps.sessions[sid].Status)
		}
	})

	t.Run("AttachApprovalFallbackNeverStampsAcrossTurns", func(t *testing.T) {
		tl := &SessionTimeline{
			SessionID: "sess-p18-turn",
			ToolCalls: []ToolCallState{
				{ToolCallID: "tc-t1", TurnID: "t1", Name: "run_command", Status: "running"},
			},
		}
		req := &protocol.ApprovalRequest{
			ApprovalID: "appr-t2",
			TurnID:     "t2",
			Kind:       protocol.ApprovalCommand,
		}
		if attachApprovalDecisionToToolCall(tl, req, ApprovalDecisionDenied) {
			t.Fatal("expected Step 3 fallback NOT to stamp tool call from different turn t1")
		}
		if tl.ToolCalls[0].ApprovalDecision != "" {
			t.Fatalf("expected turn-1 tool call untouched, got %q", tl.ToolCalls[0].ApprovalDecision)
		}
	})
}

// P2-1: Post-prose tool calls stay below prose even after turn completion with no second assistant message.
func TestP2_1_PostProseToolCallsStayBelowProseAfterTurnCompletion(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 30, 0, 0, time.UTC)
	tl := &SessionTimeline{
		SessionID: "sess-p21",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Do the work", Timestamp: now},
			{ID: "a1", Seq: 2, LastSeq: 3, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Let me run a check.", Streaming: false, Timestamp: now.Add(time.Second)},
		},
		ToolCalls: []ToolCallState{
			{ToolCallID: "tc-post", Seq: 5, TurnID: "t1", Name: "run_command", Kind: "command", Status: "done", Timestamp: now.Add(2 * time.Second)},
		},
		Turns: map[string]TurnSummary{
			"t1": {TurnID: "t1", Completed: true, CompletedSeq: 6, StopReason: "end_turn"},
		},
	}

	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, false)
	if len(items) != 3 {
		t.Fatalf("expected 3 render items (user, prose assistant, trailing post-prose tool block), got %d: %+v", len(items), items)
	}
	if items[1].Message == nil || items[1].Message.Content != "Let me run a check." || len(items[1].ToolCalls) != 0 {
		t.Fatalf("expected prose item at index 1 without post-prose tool teleported above it, got %+v", items[1])
	}
	if items[2].Message != nil || len(items[2].ToolCalls) != 1 || items[2].ToolCalls[0].ToolCallID != "tc-post" {
		t.Fatalf("expected post-prose tool call in trailing block at index 2, got %+v", items[2])
	}
}

// P2-2: WorkLog sorting uses w.Seq and presenter sorters still sort Seq > 0 items when one item has Seq == 0.
func TestP2_2_WorkLogSeqSortAndMixedZeroSeqPresenterSorting(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 10, 35, 0, 0, time.UTC)
	const sid = "sess-p22"
	ps.timelines[sid] = &SessionTimeline{
		SessionID: sid,
		WorkLog: []protocol.WorkLogPayload{
			{EntryID: "w3", TurnID: "t1", Seq: 30, Title: "third"},
			{EntryID: "w1", TurnID: "t1", Seq: 10, Title: "first"},
			{EntryID: "w2", TurnID: "t1", Seq: 20, Title: "second"},
		},
	}
	ps.sortSessionTimelineBySeq(sid)
	wls := ps.timelines[sid].WorkLog
	if wls[0].EntryID != "w1" || wls[1].EntryID != "w2" || wls[2].EntryID != "w3" {
		t.Fatalf("expected WorkLog sorted by w.Seq (w1, w2, w3), got %+v", wls)
	}

	// Mixed Seq == 0 and out-of-order Seq > 0 across all presenter order helpers.
	msgs := orderMessagesForPresenter([]TimelineMessage{
		{ID: "m0", Seq: 0, Content: "unseq"},
		{ID: "m2", Seq: 20, Content: "second"},
		{ID: "m1", Seq: 10, Content: "first"},
	})
	if msgs[0].ID != "m0" || msgs[1].ID != "m1" || msgs[2].ID != "m2" {
		t.Fatalf("orderMessagesForPresenter failed with mixed Seq==0: %+v", msgs)
	}

	ths := orderThoughtsForPresenter([]ThoughtBlock{
		{ThoughtID: "th0", Seq: 0},
		{ThoughtID: "th2", Seq: 20},
		{ThoughtID: "th1", Seq: 10},
	})
	if ths[0].ThoughtID != "th0" || ths[1].ThoughtID != "th1" || ths[2].ThoughtID != "th2" {
		t.Fatalf("orderThoughtsForPresenter failed with mixed Seq==0: %+v", ths)
	}

	tcs := orderToolCallsForPresenter([]ToolCallState{
		{ToolCallID: "tc0", Seq: 0},
		{ToolCallID: "tc2", Seq: 20},
		{ToolCallID: "tc1", Seq: 10},
	})
	if tcs[0].ToolCallID != "tc0" || tcs[1].ToolCallID != "tc1" || tcs[2].ToolCallID != "tc2" {
		t.Fatalf("orderToolCallsForPresenter failed with mixed Seq==0: %+v", tcs)
	}

	peers := orderPeerMessagesForPresenter([]protocol.PeerMessage{
		{ID: "p0", DeliveredSeq: 0},
		{ID: "p2", DeliveredSeq: 20, CreatedAt: now.Add(2 * time.Second)},
		{ID: "p1", DeliveredSeq: 10, CreatedAt: now.Add(time.Second)},
	})
	if peers[0].ID != "p0" || peers[1].ID != "p1" || peers[2].ID != "p2" {
		t.Fatalf("orderPeerMessagesForPresenter failed with mixed Seq==0: %+v", peers)
	}

	entries := []indexedTimelineEntry{
		{item: TimelineRenderItem{Key: "e0"}, seq: 0},
		{item: TimelineRenderItem{Key: "e2"}, seq: 20, ts: now.Add(2 * time.Second)},
		{item: TimelineRenderItem{Key: "e1"}, seq: 10, ts: now.Add(time.Second)},
	}
	orderIndexedTimelineEntries(entries)
	if entries[0].item.Key != "e0" || entries[1].item.Key != "e1" || entries[2].item.Key != "e2" {
		t.Fatalf("orderIndexedTimelineEntries failed with mixed Seq==0: %+v", entries)
	}
}

// P2-3: WorkLog progress updates preserved in Collab.Updates & follow-ups linked by ChildSessionID and Role.
func TestP2_3_WorkLogProgressUpdatesAndCrossHarnessFollowUpLinking(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 10, 40, 0, 0, time.UTC)
	const sid = "sess-p23"

	ps.applyEvent("h1", mustSlice1BEnvelope(t, 1, sid, "t1", now, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "sub-1",
		TurnID:  "t1",
		Title:   "Security Reviewer",
		Kind:    "subagent",
		Status:  "running",
		Summary: "Step 1: scanning auth handlers",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child-sec-001",
			Role:           "Security Reviewer",
			Harness:        protocol.HarnessCodex,
			Prompt:         "Audit auth layer",
		},
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 2, sid, "t1", now.Add(time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "sub-1",
		TurnID:  "t1",
		Title:   "Security Reviewer",
		Kind:    "subagent",
		Status:  "running",
		Summary: "Step 2: verifying token rotation",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child-sec-001",
			Role:           "Security Reviewer",
			Harness:        protocol.HarnessCodex,
		},
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 3, sid, "t1", now.Add(2*time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "sub-1",
		TurnID:  "t1",
		Title:   "Security Reviewer",
		Kind:    "subagent",
		Status:  "done",
		Summary: "Audit complete",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child-sec-001",
			Role:           "Security Reviewer",
			Harness:        protocol.HarnessCodex,
			FinalReply:     "No critical issues found.",
		},
	}))

	// Follow-up #1 targeting ChildSessionID; Follow-up #2 targeting Role (different case).
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 4, sid, "t1", now.Add(3*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "fu-by-child",
		Name:       "send_message",
		Kind:       "subagent",
		Input:      json.RawMessage(`{"Recipient":"child-sec-001","Message":"Also check cookies"}`),
		Status:     "done",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 5, sid, "t1", now.Add(4*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "fu-by-role",
		Name:       "send_message",
		Kind:       "subagent",
		Input:      json.RawMessage(`{"Recipient":"security reviewer","Message":"Double check CSRF"}`),
		Status:     "done",
	}))

	snap := ps.snapshot(nil)
	tl := snap.Timelines[sid]
	if tl == nil || tl.ActivitySummary == nil || len(tl.ActivitySummary.Items) == 0 {
		t.Fatalf("expected ActivitySummary with subagent item, got %+v", tl)
	}
	var assign *ActivityItem
	for i := range tl.ActivitySummary.Items {
		if tl.ActivitySummary.Items[i].ID == "sub-1" {
			assign = &tl.ActivitySummary.Items[i]
			break
		}
	}
	if assign == nil || assign.Collab == nil {
		t.Fatalf("expected Collab on subagent assignment sub-1, got items=%+v", tl.ActivitySummary.Items)
	}
	if len(assign.Collab.Updates) < 2 || assign.Collab.Updates[0].Text != "Step 1: scanning auth handlers" || assign.Collab.Updates[1].Text != "Step 2: verifying token rotation" {
		t.Fatalf("expected distinct WorkLog progress summaries preserved in Collab.Updates, got %+v", assign.Collab.Updates)
	}
	if len(assign.Collab.FollowUps) != 2 {
		t.Fatalf("expected both follow-ups (by ChildSessionID and by Role) linked onto assignment, got %+v", assign.Collab.FollowUps)
	}
}

// P2-4: ResolveTimelineLiveStatusFromSnapshot respects turn boundaries, prefers tl.ActivitySummary,
// and compares max(tb.Seq, tb.LastSeq) vs max(msg.Seq, msg.LastSeq).
func TestP2_4_ResolveTimelineLiveStatusTurnBoundariesAndSummaryPreference(t *testing.T) {
	sess := protocol.Session{ID: "sess-p24", Status: protocol.SessionRunning}

	// 1. Stale active tool/thought on completed Turn 1 must be ignored while Turn 2 is active.
	tl := &SessionTimeline{
		SessionID: "sess-p24",
		Turns: map[string]TurnSummary{
			"t1": {TurnID: "t1", Completed: true, CompletedSeq: 5, StopReason: "end_turn"},
		},
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser},
			{ID: "u2", Seq: 10, TurnID: "t2", Role: protocol.RoleUser},
			{ID: "a2", Seq: 11, LastSeq: 15, TurnID: "t2", Role: protocol.RoleAssistant, Content: "Streaming reply", Streaming: true},
		},
		ToolCalls: []ToolCallState{
			{ToolCallID: "stale-t1-cmd", Seq: 2, TurnID: "t1", Name: "run_command", Kind: "command", Status: "running"},
		},
		Thoughts: []ThoughtBlock{
			{ThoughtID: "stale-t1-th", Seq: 3, TurnID: "t1", Content: "old thought", Completed: false},
			{ThoughtID: "cur-t2-th", Seq: 12, LastSeq: 14, TurnID: "t2", Content: "t2 thought", Completed: false},
		},
	}
	st := ResolveTimelineLiveStatusFromSnapshot(sess, tl, "", false, false, false)
	if !st.Active || st.Phase != TimelineLivePhaseStreaming {
		t.Fatalf("expected TimelineLivePhaseStreaming (ignoring stale t1 command/thought and comparing LastSeq 15 > 14), got %+v", st)
	}

	// If cur-t2-th has LastSeq=18 > msg LastSeq=15, Thinking wins even though tb.Seq(12) > msg.Seq(11) was smaller than 15.
	tl.Thoughts[1].LastSeq = 18
	st2 := ResolveTimelineLiveStatusFromSnapshot(sess, tl, "", false, false, false)
	if !st2.Active || st2.Phase != TimelineLivePhaseThinking {
		t.Fatalf("expected TimelineLivePhaseThinking when tb.LastSeq(18) > msg.LastSeq(15), got %+v", st2)
	}

	// 2. Compacted timeline with empty raw ToolCalls/WorkLog but populated tl.ActivitySummary.
	compactTL := &SessionTimeline{
		SessionID: "sess-p24",
		Messages:  []TimelineMessage{{ID: "u2", Seq: 10, TurnID: "t2", Role: protocol.RoleUser}},
		ActivitySummary: &ActivitySummary{
			TotalCount:  1,
			ActiveCount: 1,
			Items: []ActivityItem{{
				ID:       "cmd-1",
				Seq:      12,
				TurnID:   "t2",
				Category: ActivityCategoryCommand,
				Kind:     "command",
				Name:     "run_command",
				Title:    "go test ./...",
				Active:   true,
			}},
		},
	}
	st3 := ResolveTimelineLiveStatusFromSnapshot(sess, compactTL, "", false, false, false)
	if !st3.Active || st3.Phase != TimelineLivePhaseRunningCommand || st3.Detail != "go test ./..." {
		t.Fatalf("expected ActivitySummary used when raw slices empty, got %+v", st3)
	}
}

// P2-8: Multi-steer prefix stripping with whitespace/newlines and preserving intentional "." / "..." on steered turns.
func TestP2_8_MultiSteerPrefixStrippingAndNonFillerSteeredReply(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 10, 45, 0, 0, time.UTC)
	const sid = "sess-p28"

	// Turn with 2 steers splitting the same base message ID into 3 segments.
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 1, sid, "t1", now, protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "Start"}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 2, sid, "t1", now.Add(time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Role: protocol.RoleAssistant, Delta: "Part one."}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 3, sid, "t1", now.Add(2*time.Second), protocol.EventTurnSteered, protocol.TurnSteeredPayload{TurnID: "t1", Instruction: "Steer 1"}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 4, sid, "t1", now.Add(3*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Role: protocol.RoleAssistant, Delta: "Part two."}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 5, sid, "t1", now.Add(4*time.Second), protocol.EventTurnSteered, protocol.TurnSteeredPayload{TurnID: "t1", Instruction: "Steer 2"}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 6, sid, "t1", now.Add(5*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{MessageID: "m1", Role: protocol.RoleAssistant, Delta: "Part three."}))
	// Legacy harness sends combined text with extra newlines between segments on MessageCompleted.
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 7, sid, "t1", now.Add(6*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m1",
		Role:      protocol.RoleAssistant,
		Content:   "Part one.\n\nPart two.\n\nPart three.",
	}))

	tl := ps.timelines[sid]
	var assistantContents []string
	for _, m := range tl.Messages {
		if m.Role == protocol.RoleAssistant {
			assistantContents = append(assistantContents, m.Content)
		}
	}
	if len(assistantContents) != 3 || assistantContents[0] != "Part one." || assistantContents[1] != "Part two." || assistantContents[2] != "Part three." {
		t.Fatalf("expected 3 cleanly stripped steer segments, got %q", assistantContents)
	}

	// Intentional "..." reply on a steered turn with NO tools, NO thoughts, and NO other assistant message must NOT be dropped.
	steeredTL := &SessionTimeline{
		SessionID: "sess-p28-dot",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Reply with ellipsis"},
			{ID: "s1", Seq: 2, TurnID: "t1", Role: protocol.RoleUser, Content: "Just three dots", Steered: true},
			{ID: "a1", Seq: 3, TurnID: "t1", Role: protocol.RoleAssistant, Content: "..."},
		},
	}
	items := BuildInterleavedTimeline(steeredTL, protocol.HarnessAntigravity, nil, false)
	foundEllipsis := false
	for _, it := range items {
		if it.Kind == TimelineKindAssistantTurn && it.Message != nil && it.Message.Content == "..." {
			foundEllipsis = true
		}
	}
	if !foundEllipsis {
		t.Fatalf("expected intentional '...' reply preserved on steered turn without tools/thoughts/other assistant message, got %+v", items)
	}
}

// P3-1: Linked follow-up counts consistent with TotalCount/InlineActiveActivityPreview,
// and fallback TurnMetrics aggregates across multi-segment turns.
func TestP3_1_LinkedFollowUpCountsAndMultiSegmentFallbackMetrics(t *testing.T) {
	// 1. Active & failed linked follow-ups must NOT inflate ActiveCount/FailedCount beyond TotalCount.
	tcs := []ToolCallState{
		{
			ToolCallID: "sub-a",
			Seq:        1,
			TurnID:     "t1",
			Name:       "invoke_subagent",
			Kind:       "subagent",
			Input:      json.RawMessage(`{"Role":"Researcher","Prompt":"Scan code"}`),
			Output:     `{"conversationId":"conv-1"}`,
			Status:     "done",
		},
		{
			ToolCallID: "fu-active",
			Seq:        2,
			TurnID:     "t1",
			Name:       "send_message",
			Kind:       "subagent",
			Input:      json.RawMessage(`{"Recipient":"conv-1","Message":"Follow up 1"}`),
			Status:     "running",
		},
		{
			ToolCallID: "fu-failed",
			Seq:        3,
			TurnID:     "t1",
			Name:       "send_message",
			Kind:       "subagent",
			Input:      json.RawMessage(`{"Recipient":"conv-1","Message":"Follow up 2"}`),
			Status:     "failed",
		},
	}
	sum := SummarizeActivity(tcs, nil)
	if sum.TotalCount != 1 {
		t.Fatalf("expected TotalCount=1 (linked follow-ups excluded), got %d", sum.TotalCount)
	}
	if sum.ActiveCount != 0 || sum.FailedCount != 0 {
		t.Fatalf("expected ActiveCount=0 FailedCount=0 matching linked follow-up exclusion, got active=%d failed=%d", sum.ActiveCount, sum.FailedCount)
	}
	if sum.ActiveCount > sum.TotalCount || sum.FailedCount > sum.TotalCount {
		t.Fatalf("invariant broken: active=%d failed=%d total=%d", sum.ActiveCount, sum.FailedCount, sum.TotalCount)
	}

	// 2. Multi-segment turn fallback TurnMetrics aggregates text across all assistant segments & thoughts.
	now := time.Date(2026, 12, 26, 10, 50, 0, 0, time.UTC)
	seg1Text := strings.Repeat("alpha ", 60) // ~360 chars
	seg2Text := strings.Repeat("beta ", 60)  // ~300 chars
	tl := &SessionTimeline{
		SessionID: "sess-p31-metrics",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Go", Timestamp: now},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: seg1Text, Timestamp: now.Add(time.Second)},
			{ID: "s1", Seq: 3, TurnID: "t1", Role: protocol.RoleUser, Content: "Continue", Steered: true, Timestamp: now.Add(2 * time.Second)},
			{ID: "a2", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Content: seg2Text, Timestamp: now.Add(3 * time.Second)},
		},
		Turns: map[string]TurnSummary{
			"t1": {TurnID: "t1", Completed: true, DurationMs: 3000, StopReason: "end_turn"},
		},
	}
	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, false)
	var finalAsst *TimelineRenderItem
	for i := range items {
		if items[i].Kind == TimelineKindAssistantTurn && items[i].TurnMetrics != nil {
			finalAsst = &items[i]
		}
	}
	if finalAsst == nil || finalAsst.TurnMetrics == nil {
		t.Fatalf("expected TurnMetrics on final assistant item, got %+v", items)
	}
	singleSegOnly := ComputeTurnMetrics(protocol.HarnessAntigravity, &TurnSummary{TurnID: "t1", Completed: true, DurationMs: 3000}, &TimelineMessage{Content: seg2Text}, nil, false)
	if finalAsst.TurnMetrics.OutputTokens <= singleSegOnly.OutputTokens {
		t.Fatalf("expected aggregated multi-segment OutputTokens (%d) > single last segment (%d)", finalAsst.TurnMetrics.OutputTokens, singleSegOnly.OutputTokens)
	}
}

// P3-3: Peer envelope stripping only strips trailing tags (preserving literal XML mid-body),
// and unrelated ambient peer messages never suppress the trailing running thinking placeholder.
func TestP3_3_PeerTagBodyPreservationAndAmbientPeerThinkingPlaceholder(t *testing.T) {
	raw := `<skein_peer_message id="pm-1" from_session="sess-backend" from_title="Backend" from_harness="codex" from_branch="main" kind="handoff">
Please check how <artifacts>demo.go</artifacts> and <reply_hint>old hint</reply_hint> are handled in the parser.
<artifacts>
internal/client/peer_timeline.go
</artifacts>
<reply_hint>
Reply via skein peer send
</reply_hint>
</skein_peer_message>`

	parsed, ok := ParsePeerTurnPrompt(raw, false)
	if !ok {
		t.Fatal("expected ParsePeerTurnPrompt to succeed")
	}
	if !strings.Contains(parsed.Body, "<artifacts>demo.go</artifacts>") || !strings.Contains(parsed.Body, "<reply_hint>old hint</reply_hint>") {
		t.Fatalf("expected mid-body literal XML tags preserved, got body=%q", parsed.Body)
	}
	if len(parsed.Artifacts) != 1 || parsed.Artifacts[0] != "internal/client/peer_timeline.go" {
		t.Fatalf("expected trailing <artifacts> extracted cleanly, got %+v", parsed.Artifacts)
	}

	// Trailing unrelated broadcast peer message after a confirmed user turn on a running session
	// must NOT suppress the synthetic running thinking placeholder.
	now := time.Date(2026, 12, 26, 10, 55, 0, 0, time.UTC)
	tl := &SessionTimeline{
		SessionID: "sess-p33",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 10, TurnID: "t1", Role: protocol.RoleUser, Content: "Build feature", Timestamp: now},
		},
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-broadcast",
				FromSessionID: "other-sess",
				ToSessionID:   "",
				DeliveredSeq:  11,
				Body:          "FYI I pushed a doc fix",
				CreatedAt:     now.Add(time.Second),
			},
		},
	}
	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, true)
	if len(items) == 0 || items[len(items)-1].Kind != TimelineKindAssistantTurn || !items[len(items)-1].IsSyntheticPlaceholder || !items[len(items)-1].IsStreaming {
		t.Fatalf("expected trailing running synthetic thinking placeholder despite ambient peer message, got %+v", items)
	}
}

// StopReason projection + turn_metrics.go backfill timestamp ordering.
func TestStopReasonProjectionAndTurnMetricsBackfillOrdering(t *testing.T) {
	ps := newProjectionStore()
	now := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)
	const sid = "sess-stop-reason"

	// Out-of-order delta timestamps within rolling rate window: live delta at T+2s arrives before backfill delta at T+1s.
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 1, sid, "t-cancel", now, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t-cancel",
		Prompt:  "Cancel me",
		Harness: protocol.HarnessAntigravity,
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 3, sid, "t-cancel", now.Add(2*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-cancel",
		Role:      protocol.RoleAssistant,
		Delta:     " second",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 2, sid, "t-cancel", now.Add(1*time.Second), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-cancel",
		Role:      protocol.RoleAssistant,
		Delta:     "first",
	}))

	// Verify FirstTokenAt lowered to T+1s and samples sorted chronologically.
	if got := ps.timelines[sid].Turns["t-cancel"].FirstTokenAt; !got.Equal(now.Add(1 * time.Second)) {
		t.Fatalf("expected FirstTokenAt lowered to T+1s on earlier backfill delta, got %v", got)
	}
	tr := ps.turnStreamTrack[turnTrackKey(sid, "t-cancel")]
	if tr == nil || len(tr.samples) != 2 || !tr.samples[0].ts.Before(tr.samples[1].ts) {
		t.Fatalf("expected turnStreamTracker samples sorted chronologically, got %+v", tr)
	}

	ps.applyEvent("h1", mustSlice1BEnvelope(t, 4, sid, "t-cancel", now.Add(6*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t-cancel",
		StopReason: "cancelled",
	}))

	// Normal end_turn should NOT stamp StopReason on message or render item.
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 5, sid, "t-ok", now.Add(7*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t-ok",
		Prompt:  "Normal turn",
		Harness: protocol.HarnessAntigravity,
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 6, sid, "t-ok", now.Add(8*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-ok",
		Role:      protocol.RoleAssistant,
		Content:   "All done",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 7, sid, "t-ok", now.Add(9*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t-ok",
		StopReason: "end_turn",
	}))

	// max_tokens turn where TurnCompleted arrives BEFORE MessageCompleted (out-of-order backfill).
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 10, sid, "t-max", now.Add(12*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t-max",
		StopReason: "max_tokens",
	}))
	ps.applyEvent("h1", mustSlice1BEnvelope(t, 9, sid, "t-max", now.Add(11*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-max",
		Role:      protocol.RoleAssistant,
		Content:   "Truncated output",
	}))
	ps.sortSessionTimelineBySeq(sid)

	tl := ps.timelines[sid]
	if tl.Turns["t-cancel"].StopReason != "cancelled" {
		t.Fatalf("expected TurnSummary.StopReason='cancelled', got %q", tl.Turns["t-cancel"].StopReason)
	}
	items := BuildInterleavedTimeline(tl, protocol.HarnessAntigravity, nil, false)
	byTurn := map[string]TimelineRenderItem{}
	for _, it := range items {
		if it.Kind == TimelineKindAssistantTurn {
			byTurn[it.TurnID] = it
		}
	}
	if byTurn["t-cancel"].StopReason != "cancelled" || byTurn["t-cancel"].Message == nil || byTurn["t-cancel"].Message.StopReason != "cancelled" {
		t.Fatalf("expected cancelled StopReason on TimelineMessage and TimelineRenderItem, got %+v", byTurn["t-cancel"])
	}
	if byTurn["t-ok"].StopReason != "" || (byTurn["t-ok"].Message != nil && byTurn["t-ok"].Message.StopReason != "") {
		t.Fatalf("expected normal end_turn StopReason omitted, got %+v", byTurn["t-ok"])
	}
	if byTurn["t-max"].StopReason != "max_tokens" || byTurn["t-max"].Message == nil || byTurn["t-max"].Message.StopReason != "max_tokens" {
		t.Fatalf("expected max_tokens StopReason even when MessageCompleted backfilled after TurnCompleted, got %+v", byTurn["t-max"])
	}

	// Verify JSON tag name is "stop_reason".
	rawItem, err := json.Marshal(byTurn["t-cancel"])
	if err != nil {
		t.Fatalf("Marshal TimelineRenderItem: %v", err)
	}
	if !strings.Contains(string(rawItem), `"stop_reason":"cancelled"`) {
		t.Fatalf("expected JSON field stop_reason on TimelineRenderItem, got %s", string(rawItem))
	}
	rawMsg, err := json.Marshal(byTurn["t-cancel"].Message)
	if err != nil {
		t.Fatalf("Marshal TimelineMessage: %v", err)
	}
	if !strings.Contains(string(rawMsg), `"stop_reason":"cancelled"`) {
		t.Fatalf("expected JSON field stop_reason on TimelineMessage, got %s", string(rawMsg))
	}
}
