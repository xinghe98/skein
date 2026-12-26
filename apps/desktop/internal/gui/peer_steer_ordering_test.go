package gui_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func indexInTexts(texts []string, needle string) int {
	for i, txt := range texts {
		if strings.Contains(txt, needle) {
			return i
		}
	}
	return -1
}

func TestDesktopTimeline_SteeredBubbleAndPeerOverlapStayAboveFinalAssistantReply(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-steer-order-1"

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	mock.timelines[sid] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload: mustMarshal(protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "Optimize VPN reconnect",
				Harness: protocol.HarnessAntigravity,
			}),
		},
		{
			Seq:       2,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageDelta,
			Timestamp: baseTS.Add(2 * time.Second),
			Payload: mustMarshal(protocol.MessageDeltaPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Delta:     "PRE_STEER_STEP_ALPHA",
			}),
		},
		{
			Seq:       3,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(3 * time.Second),
			Payload: mustMarshal(protocol.MessageCompletedPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Content:   "PRE_STEER_STEP_ALPHA",
			}),
		},
		{
			Seq:       4,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnSteered,
			Timestamp: baseTS.Add(8 * time.Second),
			Payload: mustMarshal(protocol.TurnSteeredPayload{
				TurnID:      turnID,
				Instruction: "HUMAN_STEER_KEEP_OTHER_FEATURES",
			}),
		},
		{
			Seq:       5,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnSteered,
			Timestamp: baseTS.Add(9 * time.Second),
			Payload: mustMarshal(protocol.TurnSteeredPayload{
				TurnID:      turnID,
				Instruction: "[skein peer overlap] PEER_OVERLAP_APP_GO touched by sess-alpha",
			}),
		},
		// Post-steer final answer colliding on turn-1-msg-1 (historical ACP replay):
		{
			Seq:       6,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageDelta,
			Timestamp: baseTS.Add(15 * time.Second),
			Payload: mustMarshal(protocol.MessageDeltaPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Delta:     "POST_STEER_FINAL_SUMMARY_OMEGA",
			}),
		},
		{
			Seq:       7,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(16 * time.Second),
			Payload: mustMarshal(protocol.MessageCompletedPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Content:   "POST_STEER_FINAL_SUMMARY_OMEGA",
			}),
		},
		{
			Seq:       8,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnCompleted,
			Timestamp: baseTS.Add(17 * time.Second),
			Payload: mustMarshal(protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
			}),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	// Tall viewport so every timeline row renders without virtualized clipping.
	tt := ui.NewTester(app.View, 1380, 1400)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	texts := tt.Texts()
	idxPre := indexInTexts(texts, "PRE_STEER_STEP_ALPHA")
	idxSteer := indexInTexts(texts, "HUMAN_STEER_KEEP_OTHER_FEATURES")
	idxOverlap := indexInTexts(texts, "PEER_OVERLAP_APP_GO")
	idxFinal := indexInTexts(texts, "POST_STEER_FINAL_SUMMARY_OMEGA")
	if idxPre < 0 || idxSteer < 0 || idxOverlap < 0 || idxFinal < 0 {
		t.Fatalf("expected all 4 timeline items rendered; idx=(pre=%d steer=%d overlap=%d final=%d) texts=%v",
			idxPre, idxSteer, idxOverlap, idxFinal, texts)
	}
	if !(idxPre < idxSteer && idxSteer < idxOverlap && idxOverlap < idxFinal) {
		t.Fatalf("expected PreSteer(%d) < SteeredBubble(%d) < OverlapPeerCard(%d) < FinalAssistantReply(%d); texts=%v",
			idxPre, idxSteer, idxOverlap, idxFinal, texts)
	}
}

func TestDesktopTimeline_MidStreamPeerCardStaysAboveFinalCompletedReply(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-midstream-peer-1"

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	midPeer := protocol.PeerMessage{
		ID:            "pmsg-midstream-desktop",
		ProjectID:     "proj-peer",
		FromSessionID: "sess-alpha",
		FromTitle:     "Alpha Router Refactor",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		ToSessionID:   sid,
		ToTitle:       "Beta Handler Tests",
		Kind:          protocol.PeerMsgInfo,
		Body:          "MID_STREAM_PEER_NOTE",
		DeliveredSeq:  3,
		CreatedAt:     baseTS.Add(10 * time.Second),
	}
	mock.peerMessages = []protocol.PeerMessage{midPeer}
	mock.timelines[sid] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload: mustMarshal(protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "Generate full report",
				Harness: protocol.HarnessAntigravity,
			}),
		},
		{
			Seq:       2,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageDelta,
			Timestamp: baseTS.Add(2 * time.Second),
			Payload: mustMarshal(protocol.MessageDeltaPayload{
				MessageID: "msg-stream-1",
				Role:      protocol.RoleAssistant,
				Delta:     "Streaming start... ",
			}),
		},
		{
			Seq:       3,
			SessionID: sid,
			Type:      protocol.EventPeerMessage,
			Timestamp: baseTS.Add(10 * time.Second),
			Payload: mustMarshal(protocol.PeerMessagePayload{
				Message: midPeer,
			}),
		},
		{
			Seq:       4,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(35 * time.Second),
			Payload: mustMarshal(protocol.MessageCompletedPayload{
				MessageID: "msg-stream-1",
				Role:      protocol.RoleAssistant,
				Content:   "Streaming start... FINAL_COMPLETED_REPORT_TAIL",
			}),
		},
		{
			Seq:       5,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnCompleted,
			Timestamp: baseTS.Add(36 * time.Second),
			Payload: mustMarshal(protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
			}),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1400)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	texts := tt.Texts()
	idxPeer := indexInTexts(texts, "MID_STREAM_PEER_NOTE")
	idxReply := indexInTexts(texts, "FINAL_COMPLETED_REPORT_TAIL")
	if idxPeer < 0 || idxReply < 0 {
		t.Fatalf("expected peer card and final reply rendered; idx=(peer=%d reply=%d) texts=%v", idxPeer, idxReply, texts)
	}
	if idxPeer >= idxReply {
		t.Fatalf("expected mid-stream peer card (%d) above completed final assistant reply (%d); texts=%v", idxPeer, idxReply, texts)
	}
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func assertUniqueTimelineRowIDs(t *testing.T, phase string, rows []gui.TimelineMessageDebugForTest) {
	t.Helper()
	seenIDs := make(map[int]string, len(rows))
	seenKeys := make(map[string]int, len(rows))
	for i, r := range rows {
		if r.ID <= 0 {
			t.Fatalf("%s: row[%d] (%q) has non-positive ID %d", phase, i, r.MsgKey, r.ID)
		}
		if prevKey, dup := seenIDs[r.ID]; dup {
			t.Fatalf("%s: duplicate timeline row ID %d between %q and row[%d] %q; rows=%+v", phase, r.ID, prevKey, i, r.MsgKey, rows)
		}
		seenIDs[r.ID] = r.MsgKey
		if r.MsgKey != "" {
			if prevIdx, dup := seenKeys[r.MsgKey]; dup {
				t.Fatalf("%s: duplicate timeline MsgKey %q between row[%d] and row[%d]; rows=%+v", phase, r.MsgKey, prevIdx, i, rows)
			}
			seenKeys[r.MsgKey] = i
		}
	}
}

func TestDesktopTimeline_PostSteerAndPostQuestionActivityRendersBelowBarrierNotAboveMsg1(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-3 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-1"

	for i := range mock.sessions {
		if mock.sessions[i].ID == sid {
			mock.sessions[i].Harness = protocol.HarnessAntigravity
			mock.sessions[i].Status = protocol.SessionRunning
			mock.sessions[i].UpdatedAt = baseTS
		}
	}

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1800)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	push := func(seq uint64, offsetSec int, typ protocol.EventType, payload any) {
		mock.PushEvent(protocol.EventEnvelope{
			Seq:       seq,
			SessionID: sid,
			TurnID:    turnID,
			Type:      typ,
			Timestamp: baseTS.Add(time.Duration(offsetSec) * time.Second),
			Payload:   mustMarshal(payload),
		})
	}
	waitSeq := func(wantSeq uint64, desc string) []gui.TimelineMessageDebugForTest {
		waitForCondition(t, tt, 3*time.Second, func() bool {
			hs, ok := pool.HostState("host-local")
			return ok && hs.SyncLocalSeq >= wantSeq
		}, desc)
		app.SyncFromPool()
		tt.Frame()
		return app.InspectThreadTimelineForTest("host-local", sid)
	}

	// Phase 1: User -> thought-1 -> completed msg-1 (ask_question lead-in) -> ask_question
	// + post-answer thought-2 & read_file while session is still running.
	push(1, 1, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  turnID,
		Prompt:  "未见修复范围",
		Harness: protocol.HarnessAntigravity,
	})
	push(2, 2, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-1",
		Delta:      "Previous message omitted ask_question.",
		DurationMs: 1200,
		Completed:  true,
	})
	push(3, 3, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "抱歉，上一轮漏发了选项卡片，现补上请直接点选：",
	})
	push(4, 4, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "抱歉，上一轮漏发了选项卡片，现补上请直接点选：",
	})
	push(5, 5, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-ask",
		Name:       "ask_question",
		Kind:       "other",
		Status:     "done",
	})
	push(6, 5, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-ask",
		TurnID:  turnID,
		Kind:    "tool",
		Title:   "Run ask_question",
		Status:  "done",
	})
	push(7, 20, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-2",
		Delta:      "Checking tests after option 1 selected.",
		DurationMs: 2500,
		Completed:  true,
	})
	push(8, 22, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-read-pre",
		Name:       "read_file",
		Kind:       "read",
		Status:     "done",
	})

	rows1 := waitSeq(8, "Phase 1 post-ask_question live activity")
	assertUniqueTimelineRowIDs(t, "Phase 1", rows1)
	if len(rows1) != 3 {
		t.Fatalf("Phase 1: expected 3 rows [User, msg-1, live-post-msg1], got %d: %+v", len(rows1), rows1)
	}
	if rows1[1].MsgKey != "msg-1" || !rows1[1].Done {
		t.Fatalf("Phase 1: expected settled msg-1 at index 1, got %+v", rows1[1])
	}
	if !strings.Contains(rows1[1].ThoughtText, "Previous message omitted ask_question.") ||
		strings.Contains(rows1[1].ThoughtText, "Checking tests after option 1 selected.") {
		t.Fatalf("Phase 1: msg-1 thought must contain ONLY pre-msg-1 thought, got %q", rows1[1].ThoughtText)
	}
	if len(rows1[1].ToolCallIDs) != 0 || len(rows1[1].WorkLogIDs) != 0 || len(rows1[1].ActivityItemIDs) != 0 {
		t.Fatalf("Phase 1: msg-1 must NOT absorb post-msg-1 tools/activity, got %+v", rows1[1])
	}
	if rows1[1].HasTurnMetrics {
		t.Fatalf("Phase 1: msg-1 must NOT hold live TurnMetrics while post-msg-1 card is active, got %+v", rows1[1])
	}
	if rows1[2].MsgKey != "turn-pending-sess-beta-turn-1-seg-1" || rows1[2].Done {
		t.Fatalf("Phase 1: expected live post-msg-1 pending card below msg-1, got %+v", rows1[2])
	}
	if !stringSlicesEqual(rows1[2].ToolCallIDs, []string{"tc-ask", "tc-read-pre"}) ||
		!stringSlicesEqual(rows1[2].ActivityItemIDs, []string{"tc-ask", "tc-read-pre"}) {
		t.Fatalf("Phase 1: post-msg-1 pending card tools/activity mismatch: %+v", rows1[2])
	}

	// Phase 2: Human steer arrives, followed by post-steer streaming thought & running command.
	push(9, 25, protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: "具体代码交给 @task，你只负责审核是否完成",
	})
	push(10, 30, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-3",
		Delta:     "Checking skeind peer roles for @task...",
		Completed: false,
	})
	push(11, 32, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-roles",
		Name:       "run_command",
		Kind:       "execute",
		Status:     "running",
	})
	push(12, 32, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-roles",
		TurnID:  turnID,
		Kind:    "command",
		Title:   "skeind peer roles --json",
		Status:  "running",
	})

	rows2 := waitSeq(12, "Phase 2 post-Steer1 live activity")
	assertUniqueTimelineRowIDs(t, "Phase 2", rows2)
	// Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), live-post-steer1(4)]
	if len(rows2) != 5 {
		t.Fatalf("Phase 2: expected 5 rows [User, msg-1, pre-steer1, Steer1, live-post-steer1], got %d: %+v", len(rows2), rows2)
	}
	if len(rows2[1].ToolCallIDs) != 0 || len(rows2[1].ActivityItemIDs) != 0 || rows2[1].HasTurnMetrics {
		t.Fatalf("Phase 2: msg-1 must stay clean without post-steer tools/activity/TurnMetrics: %+v", rows2[1])
	}
	if rows2[2].MsgKey != "turn-pending-sess-beta-turn-1-seg-1" || !rows2[2].Done ||
		!stringSlicesEqual(rows2[2].ActivityItemIDs, []string{"tc-ask", "tc-read-pre"}) || rows2[2].HasTurnMetrics {
		t.Fatalf("Phase 2: pre-steer1 card must be settled above Steer1 with scoped activity only, got %+v", rows2[2])
	}
	if rows2[3].Role != protocol.RoleUser || !rows2[3].Steered || !strings.Contains(rows2[3].Content, "@task") {
		t.Fatalf("Phase 2: expected Steer1 bubble at index 3, got %+v", rows2[3])
	}
	postSteer := rows2[4]
	if postSteer.MsgKey != "turn-pending-sess-beta-turn-1-seg-2" || postSteer.Done || !postSteer.ThoughtStreaming {
		t.Fatalf("Phase 2: expected live post-steer1 card at index 4, got %+v", postSteer)
	}
	if !strings.Contains(postSteer.ThoughtText, "Checking skeind peer roles for @task...") ||
		strings.Contains(postSteer.ThoughtText, "Checking tests after option 1 selected.") {
		t.Fatalf("Phase 2: post-steer1 thought must contain ONLY post-steer thought, got %q", postSteer.ThoughtText)
	}
	if !stringSlicesEqual(postSteer.ToolCallIDs, []string{"tc-roles"}) ||
		!stringSlicesEqual(postSteer.ActivityItemIDs, []string{"tc-roles"}) ||
		postSteer.ActivityActiveCount != 1 {
		t.Fatalf("Phase 2: post-steer1 activity must be scoped strictly to tc-roles (active=1), got %+v", postSteer)
	}
	if !postSteer.HasTurnMetrics || !postSteer.TurnMetricsIsLive {
		t.Fatalf("Phase 2: expected live TurnMetrics on bottom post-steer1 card, got %+v", postSteer)
	}

	// Phase 3: Post-steer1 activity finishes, then user sends Steer2 while model is silent.
	push(13, 120, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID:  "th-3",
		DurationMs: 90000,
		Completed:  true,
	})
	push(14, 120, protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc-roles",
		Status:     "done",
	})
	push(15, 120, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-roles",
		TurnID:  turnID,
		Kind:    "command",
		Title:   "skeind peer roles --json",
		Status:  "done",
	})
	push(16, 150, protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: "怎么还没反应",
	})

	rows3 := waitSeq(16, "Phase 3 live waiting placeholder below Steer2")
	assertUniqueTimelineRowIDs(t, "Phase 3", rows3)
	// Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), pre-steer2(4), Steer2(5), waiting-placeholder(6)]
	if len(rows3) != 7 {
		t.Fatalf("Phase 3: expected 7 rows with live waiting placeholder below Steer2, got %d: %+v", len(rows3), rows3)
	}
	if !rows3[4].Done || rows3[4].ThoughtStreaming || !stringSlicesEqual(rows3[4].ActivityItemIDs, []string{"tc-roles"}) || rows3[4].HasTurnMetrics {
		t.Fatalf("Phase 3: pre-steer2 card should be settled above Steer2 without stale TurnMetrics, got %+v", rows3[4])
	}
	if rows3[5].Role != protocol.RoleUser || !rows3[5].Steered || rows3[5].Content != "怎么还没反应" {
		t.Fatalf("Phase 3: expected Steer2 at index 5, got %+v", rows3[5])
	}
	waitPlaceholder := rows3[6]
	if waitPlaceholder.Role != protocol.RoleAssistant || waitPlaceholder.Done || !waitPlaceholder.ThoughtStreaming ||
		!strings.HasPrefix(waitPlaceholder.MsgKey, "turn-pending-sess-beta-turn-1-steer-") {
		t.Fatalf("Phase 3: expected live Thinking placeholder below Steer2 at index 6, got %+v", waitPlaceholder)
	}
	if !waitPlaceholder.HasTurnMetrics || !waitPlaceholder.TurnMetricsIsLive {
		t.Fatalf("Phase 3: expected live TurnMetrics on trailing steer placeholder, got %+v", waitPlaceholder)
	}
	adoptedRowID := waitPlaceholder.ID

	// Phase 4a: Post-Steer2 tool arrives first -> creates turn-pending-...-seg-3 adopting the waiting placeholder's row ID.
	push(17, 165, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-write-prompt",
		Name:       "write_file",
		Kind:       "edit",
		Status:     "done",
	})
	rows4a := waitSeq(17, "Phase 4a post-Steer2 tool card")
	assertUniqueTimelineRowIDs(t, "Phase 4a", rows4a)
	if len(rows4a) != 7 {
		t.Fatalf("Phase 4a: expected 7 rows, got %d: %+v", len(rows4a), rows4a)
	}
	if rows4a[6].MsgKey != "turn-pending-sess-beta-turn-1-seg-3" || rows4a[6].Done {
		t.Fatalf("Phase 4a: expected live seg-3 pending card at index 6, got %+v", rows4a[6])
	}
	if rows4a[6].ID != adoptedRowID {
		t.Fatalf("Phase 4a: expected seg-3 pending card to adopt waiting placeholder row ID %d, got %d", adoptedRowID, rows4a[6].ID)
	}
	if !stringSlicesEqual(rows4a[6].ActivityItemIDs, []string{"tc-write-prompt"}) {
		t.Fatalf("Phase 4a: expected seg-3 activity scoped to tc-write-prompt, got %+v", rows4a[6])
	}

	// Phase 4b: msg-2 arrives -> reconcileTimelineMessages must adopt the post-steer seg-3 pending card's row ID
	// even though msg-1 in the same turn already matched by MsgKey!
	push(18, 170, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Content:   "现已并行派发 @task 子任务：",
	})
	rows4b := waitSeq(18, "Phase 4b msg-2 adopts post-steer pending card")
	assertUniqueTimelineRowIDs(t, "Phase 4b", rows4b)
	if len(rows4b) != 7 {
		t.Fatalf("Phase 4b: expected 7 rows after msg-2 adopts seg-2 pending card, got %d: %+v", len(rows4b), rows4b)
	}
	if rows4b[6].MsgKey != "msg-2" {
		t.Fatalf("Phase 4b: expected msg-2 at index 6, got %+v", rows4b[6])
	}
	if rows4b[6].ID != adoptedRowID {
		t.Fatalf("Phase 4b: expected msg-2 to preserve adopted post-steer row ID %d, got %d", adoptedRowID, rows4b[6].ID)
	}
	if !stringSlicesEqual(rows4b[6].ToolCallIDs, []string{"tc-write-prompt"}) ||
		!stringSlicesEqual(rows4b[6].ActivityItemIDs, []string{"tc-write-prompt"}) {
		t.Fatalf("Phase 4b: expected msg-2 to own ONLY tc-write-prompt, got %+v", rows4b[6])
	}

	// Phase 4c: Subagent worklog (Seq=19) + msg-3 (Seq=20) + TurnCompleted + SessionIdle.
	push(19, 171, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "peer_spawn_sess_child_1",
		TurnID:  turnID,
		Kind:    "subagent",
		Title:   "task-dewarp",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "sess_child_1",
			Role:           "task",
			Harness:        protocol.HarnessDroid,
		},
	})
	push(20, 175, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-3",
		Role:      protocol.RoleAssistant,
		Content:   "子任务已在后台运行中。",
	})
	push(21, 180, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: "end_turn",
		DurationMs: 179000,
	})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       22,
		SessionID: sid,
		Type:      protocol.EventSessionUpdated,
		Timestamp: baseTS.Add(181 * time.Second),
		Payload: mustMarshal(protocol.Session{
			ID:         sid,
			ProjectID:  "proj-peer",
			WorktreeID: "wt-beta",
			HostID:     "host-local",
			Title:      "Beta Handler Tests",
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionIdle,
			UpdatedAt:  baseTS.Add(181 * time.Second),
		}),
	})

	rows4 := waitSeq(22, "Phase 4c completed multi-segment turn")
	assertUniqueTimelineRowIDs(t, "Phase 4c", rows4)
	// Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), pre-steer2(4), Steer2(5), msg-2(6), msg-3(7)]
	if len(rows4) != 8 {
		t.Fatalf("Phase 4: expected 8 rows after completion, got %d: %+v", len(rows4), rows4)
	}
	if len(rows4[1].ToolCallIDs) != 0 || len(rows4[1].WorkLogIDs) != 0 || len(rows4[1].ActivityItemIDs) != 0 || rows4[1].ActivitySubagentCount != 0 {
		t.Fatalf("Phase 4: msg-1 must remain clean without post-steer tools/subagents, got %+v", rows4[1])
	}
	if !rows4[2].Done || !stringSlicesEqual(rows4[2].ActivityItemIDs, []string{"tc-ask", "tc-read-pre"}) {
		t.Fatalf("Phase 4: pre-steer1 card activity mismatch: %+v", rows4[2])
	}
	if !rows4[4].Done || !stringSlicesEqual(rows4[4].ActivityItemIDs, []string{"tc-roles"}) {
		t.Fatalf("Phase 4: pre-steer2 card activity mismatch: %+v", rows4[4])
	}
	if rows4[6].MsgKey != "msg-2" || rows4[6].ID != adoptedRowID || !rows4[6].Done ||
		!stringSlicesEqual(rows4[6].ToolCallIDs, []string{"tc-write-prompt"}) ||
		!stringSlicesEqual(rows4[6].ActivityItemIDs, []string{"tc-write-prompt"}) ||
		rows4[6].ActivitySubagentCount != 0 {
		t.Fatalf("Phase 4: msg-2 must keep adopted ID=%d and ONLY tc-write-prompt activity, got %+v", adoptedRowID, rows4[6])
	}
	if rows4[7].MsgKey != "msg-3" || rows4[7].ID == adoptedRowID || !rows4[7].Done ||
		len(rows4[7].ToolCallIDs) != 0 ||
		!stringSlicesEqual(rows4[7].WorkLogIDs, []string{"peer_spawn_sess_child_1"}) ||
		!stringSlicesEqual(rows4[7].ActivityItemIDs, []string{"peer_spawn_sess_child_1"}) ||
		rows4[7].ActivitySubagentCount != 1 {
		t.Fatalf("Phase 4: msg-3 must be distinct from msg-2 and own ONLY peer_spawn_sess_child_1 subagent activity, got %+v", rows4[7])
	}
	if !rows4[7].HasTurnMetrics || rows4[7].TurnMetricsIsLive {
		t.Fatalf("Phase 4: final completed msg-3 should hold settled TurnMetrics, got %+v", rows4[7])
	}

	// Verify rendered UI text order matches chronological segment layout.
	texts := tt.Texts()
	idxMsg1 := indexInTexts(texts, "抱歉，上一轮漏发了选项卡片")
	idxSteer1 := indexInTexts(texts, "具体代码交给 @task")
	idxSteer2 := indexInTexts(texts, "怎么还没反应")
	idxMsg2 := indexInTexts(texts, "现已并行派发 @task 子任务")
	idxMsg3 := indexInTexts(texts, "子任务已在后台运行中")
	if idxMsg1 < 0 || idxSteer1 < 0 || idxSteer2 < 0 || idxMsg2 < 0 || idxMsg3 < 0 {
		t.Fatalf("Phase 4 UI: missing rendered segment text; idx=(msg1=%d steer1=%d steer2=%d msg2=%d msg3=%d) texts=%v",
			idxMsg1, idxSteer1, idxSteer2, idxMsg2, idxMsg3, texts)
	}
	if !(idxMsg1 < idxSteer1 && idxSteer1 < idxSteer2 && idxSteer2 < idxMsg2 && idxMsg2 < idxMsg3) {
		t.Fatalf("Phase 4 UI: expected msg1(%d) < steer1(%d) < steer2(%d) < msg2(%d) < msg3(%d)",
			idxMsg1, idxSteer1, idxSteer2, idxMsg2, idxMsg3)
	}
}

func TestDesktopTimeline_PeerSteerBarrierFlushesPreSteerAndProjectsLivePlaceholder(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-peer-steer-1"

	for i := range mock.sessions {
		if mock.sessions[i].ID == sid {
			mock.sessions[i].Harness = protocol.HarnessAntigravity
			mock.sessions[i].Status = protocol.SessionRunning
			mock.sessions[i].UpdatedAt = baseTS
		}
	}

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	mock.timelines[sid] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload: mustMarshal(protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "Edit router.go",
				Harness: protocol.HarnessAntigravity,
			}),
		},
		{
			Seq:       2,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventToolCallStarted,
			Timestamp: baseTS.Add(2 * time.Second),
			Payload: mustMarshal(protocol.ToolCallPayload{
				ToolCallID: "tc-pre-peer",
				Name:       "read_file",
				Kind:       "read",
				Status:     "done",
			}),
		},
		{
			Seq:       3,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnSteered,
			Timestamp: baseTS.Add(5 * time.Second),
			Payload: mustMarshal(protocol.TurnSteeredPayload{
				TurnID:      turnID,
				Instruction: "[skein peer overlap] router.go also edited by sess-alpha",
			}),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1400)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	rows := app.InspectThreadTimelineForTest("host-local", sid)
	// Expected: [User(0), pre-peer-steer settled tool card(1), PeerSteeredTurn alert card(2), live Thinking placeholder(3)]
	if len(rows) != 4 {
		t.Fatalf("expected 4 rows [User, pre-steer-tool, peer-steer-card, live-placeholder], got %d: %+v", len(rows), rows)
	}
	if !rows[1].Done || !stringSlicesEqual(rows[1].ToolCallIDs, []string{"tc-pre-peer"}) {
		t.Fatalf("expected settled pre-peer-steer tool card at index 1, got %+v", rows[1])
	}
	if !rows[2].PeerSteeredTurn {
		t.Fatalf("expected PeerSteeredTurn card at index 2, got %+v", rows[2])
	}
	if rows[3].Role != protocol.RoleAssistant || rows[3].Done || !rows[3].ThoughtStreaming ||
		!strings.HasPrefix(rows[3].MsgKey, "turn-pending-sess-beta-turn-peer-steer-1-peersteer-") {
		t.Fatalf("expected live peer-steer waiting placeholder at index 3, got %+v", rows[3])
	}
}

func TestBuildTimelineFromSnapshotCollapsesDegenerateDotAndWhitespaceFillers(t *testing.T) {
	mustMarshal := func(t *testing.T, v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	buildAndInspect := func(
		t *testing.T,
		sessHarness protocol.HarnessKind,
		status protocol.SessionStatus,
		events []protocol.EventEnvelope,
	) ([]gui.TimelineMessageDebugForTest, []string) {
		t.Helper()
		mock := newPeerMockDaemon("host-local")
		sid := "sess-beta"
		for i := range mock.sessions {
			if mock.sessions[i].ID == sid {
				mock.sessions[i].Harness = sessHarness
				mock.sessions[i].Status = status
			}
		}
		mock.timelines[sid] = events

		pool := connectPeerMockPool(t, mock)
		defer pool.Close()
		hydratePeerWorkspace(t, pool, "host-local")

		app := gui.New(gui.Options{
			Headless:      true,
			InitialLocale: "zh-CN",
			Pool:          pool,
		})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 1400)
		app.SyncFromPool()
		if !app.JumpToThread("host-local", sid) {
			t.Fatalf("expected JumpToThread(%s) to succeed", sid)
		}
		tt.Frame()
		return app.InspectThreadTimelineForTest("host-local", sid), tt.Texts()
	}

	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	ev := func(t *testing.T, seq uint64, offsetSec int, turnID string, typ protocol.EventType, payload any) protocol.EventEnvelope {
		t.Helper()
		return protocol.EventEnvelope{
			Seq:       seq,
			SessionID: sid,
			TurnID:    turnID,
			Type:      typ,
			Timestamp: baseTS.Add(time.Duration(offsetSec) * time.Second),
			Payload:   mustMarshal(t, payload),
		}
	}

	t.Run("running_turn_collapses_three_filler_rounds_into_single_unified_activity_card", func(t *testing.T) {
		turnID := "turn-running-filler"
		// Session harness differs from the turn's recorded harness to verify that
		// per-turn harness identity survives filtering out all filler assistant messages.
		rows, texts := buildAndInspect(t, protocol.HarnessCodex, protocol.SessionRunning, []protocol.EventEnvelope{
			ev(t, 1, 1, turnID, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "重构前端页面",
				Harness: protocol.HarnessOMP,
			}),
			// Round 1: thought + "." filler + tool + worklog
			ev(t, 2, 2, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID:  "th-1",
				Delta:      "Inspecting repository layout",
				DurationMs: 400,
				Completed:  true,
			}),
			ev(t, 3, 2, turnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "msg-dot-1",
				Role:      protocol.RoleAssistant,
				Delta:     ".",
			}),
			ev(t, 4, 3, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-dot-1",
				Role:      protocol.RoleAssistant,
				Content:   ".",
			}),
			ev(t, 5, 3, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-1",
				Name:       "read_file",
				Kind:       "read",
				Status:     "done",
			}),
			ev(t, 6, 3, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
				EntryID: "tc-1",
				TurnID:  turnID,
				Kind:    "tool",
				Title:   "Read PRODUCT.md",
				Status:  "done",
			}),
			// Round 2: thought + "\n" filler + tool + worklog
			ev(t, 7, 5, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID:  "th-2",
				Delta:      "Editing layout components",
				DurationMs: 800,
				Completed:  true,
			}),
			ev(t, 8, 6, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-nl-2",
				Role:      protocol.RoleAssistant,
				Content:   "\n",
			}),
			ev(t, 9, 6, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-2",
				Name:       "edit_file",
				Kind:       "edit",
				Status:     "done",
			}),
			ev(t, 10, 6, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
				EntryID: "tc-2",
				TurnID:  turnID,
				Kind:    "edit",
				Title:   "Edit App.tsx",
				Status:  "done",
			}),
			// Round 3: streaming thought + "..." filler + running tool + running worklog
			ev(t, 11, 8, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-3",
				Delta:     "Running build verification",
				Completed: false,
			}),
			ev(t, 12, 8, turnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "msg-dots-3",
				Role:      protocol.RoleAssistant,
				Delta:     "...",
			}),
			ev(t, 13, 9, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-dots-3",
				Role:      protocol.RoleAssistant,
				Content:   "...",
			}),
			ev(t, 14, 9, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-3",
				Name:       "run_command",
				Kind:       "execute",
				Status:     "running",
			}),
			ev(t, 15, 9, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
				EntryID: "tc-3",
				TurnID:  turnID,
				Kind:    "command",
				Title:   "npm run build",
				Status:  "running",
			}),
		})

		if len(rows) != 2 {
			t.Fatalf("expected 2 rows [User, 1 unified running activity card], got %d: %+v", len(rows), rows)
		}
		card := rows[1]
		if card.Role != protocol.RoleAssistant {
			t.Fatalf("expected assistant card at index 1, got %+v", card)
		}
		if card.Done {
			t.Fatalf("expected running unified activity card to have Done=false, got %+v", card)
		}
		if card.Content != "" {
			t.Fatalf("expected empty content on unified activity card (no '.' filler body), got %q", card.Content)
		}
		if card.Harness != protocol.HarnessOMP {
			t.Fatalf("expected per-turn harness %q preserved on unified activity card, got %q", protocol.HarnessOMP, card.Harness)
		}
		for _, wantThought := range []string{"Inspecting repository layout", "Editing layout components", "Running build verification"} {
			if !strings.Contains(card.ThoughtText, wantThought) {
				t.Fatalf("expected unified ThoughtText to contain %q, got %q", wantThought, card.ThoughtText)
			}
		}
		if !card.ThoughtStreaming {
			t.Fatalf("expected ThoughtStreaming=true while th-3 is active, got %+v", card)
		}
		wantIDs := []string{"tc-1", "tc-2", "tc-3"}
		if !stringSlicesEqual(card.ToolCallIDs, wantIDs) {
			t.Fatalf("expected ToolCallIDs=%v, got %v", wantIDs, card.ToolCallIDs)
		}
		if !stringSlicesEqual(card.WorkLogIDs, wantIDs) {
			t.Fatalf("expected WorkLogIDs=%v, got %v", wantIDs, card.WorkLogIDs)
		}
		if !stringSlicesEqual(card.ActivityItemIDs, wantIDs) || card.ActivityActiveCount != 1 {
			t.Fatalf("expected unified ActivityItemIDs=%v with ActiveCount=1, got items=%v active=%d",
				wantIDs, card.ActivityItemIDs, card.ActivityActiveCount)
		}
		for _, txt := range texts {
			if strings.TrimSpace(txt) == "." || strings.TrimSpace(txt) == "..." {
				t.Fatalf("rendered timeline must not contain standalone filler body %q; texts=%v", txt, texts)
			}
		}
	})

	t.Run("completed_turn_folds_filler_rounds_into_final_assistant_reply", func(t *testing.T) {
		turnID := "turn-done-filler"
		rows, texts := buildAndInspect(t, protocol.HarnessCodex, protocol.SessionIdle, []protocol.EventEnvelope{
			ev(t, 1, 1, turnID, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "完成重构并汇报",
				Harness: protocol.HarnessOMP,
			}),
			// Round 1: thought + "." + tool + worklog
			ev(t, 2, 2, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID:  "th-1",
				Delta:      "Auditing existing widgets",
				DurationMs: 600,
				Completed:  true,
			}),
			ev(t, 3, 3, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-dot-1",
				Role:      protocol.RoleAssistant,
				Content:   ".",
			}),
			ev(t, 4, 3, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-1",
				Name:       "read_file",
				Kind:       "read",
				Status:     "done",
			}),
			ev(t, 5, 3, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
				EntryID: "tc-1",
				TurnID:  turnID,
				Kind:    "tool",
				Title:   "Read widget.go",
				Status:  "done",
			}),
			// Round 2: thought + "\n" + tool + worklog
			ev(t, 6, 5, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID:  "th-2",
				Delta:      "Refactoring timeline projection",
				DurationMs: 900,
				Completed:  true,
			}),
			ev(t, 7, 6, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-nl-2",
				Role:      protocol.RoleAssistant,
				Content:   "\n",
			}),
			ev(t, 8, 6, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-2",
				Name:       "edit_file",
				Kind:       "edit",
				Status:     "done",
			}),
			ev(t, 9, 6, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
				EntryID: "tc-2",
				TurnID:  turnID,
				Kind:    "edit",
				Title:   "Edit widget.go",
				Status:  "done",
			}),
			// Real final assistant reply
			ev(t, 10, 8, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID:  "th-3",
				Delta:      "Preparing final summary",
				DurationMs: 300,
				Completed:  true,
			}),
			ev(t, 11, 9, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-final",
				Role:      protocol.RoleAssistant,
				Content:   "重构已完成",
			}),
			ev(t, 12, 10, turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
				DurationMs: 9000,
			}),
		})

		if len(rows) != 2 {
			t.Fatalf("expected 2 rows [User, 1 completed assistant card], got %d: %+v", len(rows), rows)
		}
		card := rows[1]
		if card.MsgKey != "msg-final" || !card.Done || card.Content != "重构已完成" {
			t.Fatalf("expected completed final reply '重构已完成', got %+v", card)
		}
		if card.Harness != protocol.HarnessOMP {
			t.Fatalf("expected per-turn harness %q preserved, got %q", protocol.HarnessOMP, card.Harness)
		}
		for _, wantThought := range []string{"Auditing existing widgets", "Refactoring timeline projection", "Preparing final summary"} {
			if !strings.Contains(card.ThoughtText, wantThought) {
				t.Fatalf("expected final card ThoughtText to contain %q, got %q", wantThought, card.ThoughtText)
			}
		}
		wantIDs := []string{"tc-1", "tc-2"}
		if !stringSlicesEqual(card.ToolCallIDs, wantIDs) ||
			!stringSlicesEqual(card.WorkLogIDs, wantIDs) ||
			!stringSlicesEqual(card.ActivityItemIDs, wantIDs) {
			t.Fatalf("expected final card to inherit all tools/worklogs %v, got tools=%v worklogs=%v activity=%v",
				wantIDs, card.ToolCallIDs, card.WorkLogIDs, card.ActivityItemIDs)
		}
		if indexInTexts(texts, "重构已完成") < 0 {
			t.Fatalf("expected final reply text '重构已完成' rendered; texts=%v", texts)
		}
		for _, txt := range texts {
			if strings.TrimSpace(txt) == "." {
				t.Fatalf("rendered timeline must not contain standalone '.' card; texts=%v", texts)
			}
		}
	})

	t.Run("real_assistant_reply_starting_with_dot_after_tools_not_suppressed", func(t *testing.T) {
		turnID := "turn-dot-prefix"
		rows, texts := buildAndInspect(t, protocol.HarnessOMP, protocol.SessionIdle, []protocol.EventEnvelope{
			ev(t, 1, 1, turnID, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "把缓存目录加入忽略文件",
				Harness: protocol.HarnessOMP,
			}),
			ev(t, 2, 2, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-gitignore",
				Name:       "edit_file",
				Kind:       "edit",
				Status:     "done",
			}),
			ev(t, 3, 2, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
				EntryID: "tc-gitignore",
				TurnID:  turnID,
				Kind:    "edit",
				Title:   "Edit .gitignore",
				Status:  "done",
			}),
			ev(t, 4, 4, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-gitignore",
				Role:      protocol.RoleAssistant,
				Content:   ".gitignore 已更新",
			}),
			ev(t, 5, 5, turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
				DurationMs: 4000,
			}),
		})

		if len(rows) != 2 {
			t.Fatalf("expected 2 rows [User, '.gitignore 已更新'], got %d: %+v", len(rows), rows)
		}
		if rows[1].MsgKey != "msg-gitignore" || !rows[1].Done || rows[1].Content != ".gitignore 已更新" {
			t.Fatalf("dot-prefixed real reply must not be suppressed, got %+v", rows[1])
		}
		if !stringSlicesEqual(rows[1].ToolCallIDs, []string{"tc-gitignore"}) ||
			!stringSlicesEqual(rows[1].WorkLogIDs, []string{"tc-gitignore"}) {
			t.Fatalf("expected dot-prefixed reply to keep tool/worklog tc-gitignore, got %+v", rows[1])
		}
		if indexInTexts(texts, ".gitignore 已更新") < 0 {
			t.Fatalf("expected '.gitignore 已更新' rendered; texts=%v", texts)
		}
	})

	t.Run("standalone_completed_dot_reply_without_tools_or_steers_is_preserved", func(t *testing.T) {
		turnID := "turn-literal-dot"
		rows, _ := buildAndInspect(t, protocol.HarnessOMP, protocol.SessionIdle, []protocol.EventEnvelope{
			ev(t, 1, 1, turnID, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "Reply with a single dot only",
				Harness: protocol.HarnessOMP,
			}),
			ev(t, 2, 2, turnID, protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID:  "th-literal-dot",
				Delta:      "User explicitly requested a literal dot.",
				DurationMs: 250,
				Completed:  true,
			}),
			ev(t, 3, 3, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-literal-dot",
				Role:      protocol.RoleAssistant,
				Content:   ".",
			}),
			ev(t, 4, 4, turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
				DurationMs: 3000,
			}),
		})

		if len(rows) != 2 {
			t.Fatalf("expected 2 rows [User, literal '.' assistant reply], got %d: %+v", len(rows), rows)
		}
		if rows[1].MsgKey != "msg-literal-dot" || !rows[1].Done || rows[1].Content != "." {
			t.Fatalf("standalone completed '.' reply without tools/worklogs/steers must be preserved, got %+v", rows[1])
		}
		if !strings.Contains(rows[1].ThoughtText, "User explicitly requested a literal dot.") {
			t.Fatalf("expected thought preserved on literal '.' reply, got %q", rows[1].ThoughtText)
		}
		if len(rows[1].ToolCallIDs) != 0 || len(rows[1].WorkLogIDs) != 0 {
			t.Fatalf("expected zero tools/worklogs on literal '.' reply, got %+v", rows[1])
		}
	})
}

func TestDesktopTimeline_LiveMultiSegmentTurnKeepsUniqueIDsAndSurvivesComposerFocus(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-multi-live-1"

	for i := range mock.sessions {
		if mock.sessions[i].ID == sid {
			mock.sessions[i].Harness = protocol.HarnessAntigravity
			mock.sessions[i].Status = protocol.SessionRunning
			mock.sessions[i].UpdatedAt = baseTS
		}
	}

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1600)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	push := func(seq uint64, offsetSec int, typ protocol.EventType, payload any) {
		mock.PushEvent(protocol.EventEnvelope{
			Seq:       seq,
			SessionID: sid,
			TurnID:    turnID,
			Type:      typ,
			Timestamp: baseTS.Add(time.Duration(offsetSec) * time.Second),
			Payload:   mustMarshal(payload),
		})
	}
	waitSeq := func(wantSeq uint64, desc string) []gui.TimelineMessageDebugForTest {
		waitForCondition(t, tt, 3*time.Second, func() bool {
			hs, ok := pool.HostState("host-local")
			return ok && hs.SyncLocalSeq >= wantSeq
		}, desc)
		app.SyncFromPool()
		tt.Frame()
		return app.InspectThreadTimelineForTest("host-local", sid)
	}

	// Phase 1: Pre-msg-1 tool emits pending-0 ("turn-pending-sess-beta-turn-multi-live-1").
	push(1, 1, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  turnID,
		Prompt:  "Fix multi-segment timeline collision",
		Harness: protocol.HarnessAntigravity,
	})
	push(2, 2, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-pre-1",
		Name:       "read_file",
		Kind:       "read",
		Status:     "done",
	})

	rows1 := waitSeq(2, "Phase 1 pre-msg-1 pending-0")
	assertUniqueTimelineRowIDs(t, "MultiSegment Phase 1", rows1)
	if len(rows1) != 2 {
		t.Fatalf("Phase 1: expected 2 rows [User, pending-0], got %d: %+v", len(rows1), rows1)
	}
	if rows1[1].MsgKey != "turn-pending-sess-beta-turn-multi-live-1" {
		t.Fatalf("Phase 1: expected pending-0 key, got %q", rows1[1].MsgKey)
	}
	pending0ID := rows1[1].ID

	// Phase 2: msg-1 arrives and adopts pending-0's row ID.
	push(3, 3, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "MULTI_SEG_REPLY_ONE_ALPHA",
	})
	push(4, 4, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "MULTI_SEG_REPLY_ONE_ALPHA",
	})

	rows2 := waitSeq(4, "Phase 2 msg-1 adopts pending-0")
	assertUniqueTimelineRowIDs(t, "MultiSegment Phase 2", rows2)
	if len(rows2) != 2 {
		t.Fatalf("Phase 2: expected 2 rows [User, msg-1], got %d: %+v", len(rows2), rows2)
	}
	if rows2[1].MsgKey != "msg-1" || rows2[1].ID != pending0ID {
		t.Fatalf("Phase 2: expected msg-1 to retain pending-0 ID %d, got %+v", pending0ID, rows2[1])
	}

	// Phase 3: Post-msg-1 tool arrives -> MUST create seg-1 pending card with a distinct row ID.
	push(5, 6, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-post-1",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
	})

	rows3 := waitSeq(5, "Phase 3 post-msg-1 pending-1")
	assertUniqueTimelineRowIDs(t, "MultiSegment Phase 3", rows3)
	if len(rows3) != 3 {
		t.Fatalf("Phase 3: expected 3 rows [User, msg-1, pending-1], got %d: %+v", len(rows3), rows3)
	}
	if rows3[1].MsgKey != "msg-1" || rows3[1].ID != pending0ID {
		t.Fatalf("Phase 3: expected msg-1 to keep pending-0 ID %d, got %+v", pending0ID, rows3[1])
	}
	if rows3[2].MsgKey != "turn-pending-sess-beta-turn-multi-live-1-seg-1" {
		t.Fatalf("Phase 3: expected seg-1 pending key, got %+v", rows3[2])
	}
	pending1ID := rows3[2].ID
	if pending1ID == pending0ID {
		t.Fatalf("Phase 3: pending-1 ID collided with msg-1/pending-0 ID %d", pending0ID)
	}

	// Phase 4: Tool finishes and msg-2 streams + completes, adopting pending-1's ID.
	push(6, 7, protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID: "tc-post-1",
		Status:     "done",
	})
	push(7, 8, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Delta:     "MULTI_SEG_REPLY_TWO_OMEGA",
	})
	push(8, 9, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Content:   "MULTI_SEG_REPLY_TWO_OMEGA",
	})
	push(9, 10, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: "end_turn",
		DurationMs: 9000,
	})
	mock.PushEvent(protocol.EventEnvelope{
		Seq:       10,
		SessionID: sid,
		Type:      protocol.EventSessionUpdated,
		Timestamp: baseTS.Add(11 * time.Second),
		Payload: mustMarshal(protocol.Session{
			ID:         sid,
			ProjectID:  "proj-peer",
			WorktreeID: "wt-beta",
			HostID:     "host-local",
			Title:      "Beta Handler Tests",
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionIdle,
			UpdatedAt:  baseTS.Add(11 * time.Second),
		}),
	})

	rows4 := waitSeq(10, "Phase 4 msg-2 adopts pending-1")
	assertUniqueTimelineRowIDs(t, "MultiSegment Phase 4", rows4)
	if len(rows4) != 3 {
		t.Fatalf("Phase 4: expected 3 rows [User, msg-1, msg-2], got %d: %+v", len(rows4), rows4)
	}
	if rows4[1].MsgKey != "msg-1" || rows4[1].ID != pending0ID {
		t.Fatalf("Phase 4: expected msg-1 to retain pending-0 ID %d, got %+v", pending0ID, rows4[1])
	}
	if rows4[2].MsgKey != "msg-2" || rows4[2].ID != pending1ID {
		t.Fatalf("Phase 4: expected msg-2 to adopt pending-1 ID %d, got %+v", pending1ID, rows4[2])
	}

	checkBothVisible := func(stage string) {
		t.Helper()
		texts := tt.Texts()
		idx1 := indexInTexts(texts, "MULTI_SEG_REPLY_ONE_ALPHA")
		idx2 := indexInTexts(texts, "MULTI_SEG_REPLY_TWO_OMEGA")
		if idx1 < 0 || idx2 < 0 || idx1 >= idx2 {
			t.Fatalf("%s: expected both msg-1 and msg-2 rendered in order (idx1=%d idx2=%d); texts=%v", stage, idx1, idx2, texts)
		}
	}
	checkBothVisible("Phase 4 initial render")

	// Phase 5: Repeated SyncFromPool + clicking/focusing the composer (triggers notifyTimeline()).
	for i := 0; i < 3; i++ {
		app.SyncFromPool()
		tt.Frame()
	}
	clickedComposer := false
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleTextField && node.Bounds.W > 100 && node.Bounds.H > 10 {
			tt.ClickAt(ui.Point{
				X: node.Bounds.X + node.Bounds.W/2,
				Y: node.Bounds.Y + node.Bounds.H/2,
			})
			clickedComposer = true
			break
		}
	}
	if !clickedComposer {
		// Fallback to entering composer insert mode via Vim keybinding if textbox role differs.
		tt.Type("i")
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	// Also enter insert mode via 'i' to guarantee enterComposerInsert -> notifyTimeline() ran.
	tt.Type("i")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	rowsAfterFocus := app.InspectThreadTimelineForTest("host-local", sid)
	assertUniqueTimelineRowIDs(t, "Phase 5 after composer focus", rowsAfterFocus)
	if len(rowsAfterFocus) != 3 || rowsAfterFocus[1].ID != pending0ID || rowsAfterFocus[2].ID != pending1ID {
		t.Fatalf("Phase 5: expected stable IDs [%d, %d] after composer focus, got %+v", pending0ID, pending1ID, rowsAfterFocus)
	}
	checkBothVisible("Phase 5 after composer focus")

	// Phase 6: Switching away to another session and back keeps both segments intact.
	if !app.JumpToThread("host-local", "sess-alpha") {
		t.Fatalf("expected JumpToThread(sess-alpha) to succeed")
	}
	tt.Frame()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) return to succeed", sid)
	}
	tt.Frame()
	checkBothVisible("Phase 6 after session switch round-trip")
}

func TestDesktopTimeline_MultiSegmentSteerAndPeerSteerInterleavingUniqueKeysAndIDs(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-interleave-1"

	for i := range mock.sessions {
		if mock.sessions[i].ID == sid {
			mock.sessions[i].Harness = protocol.HarnessAntigravity
			mock.sessions[i].Status = protocol.SessionRunning
			mock.sessions[i].UpdatedAt = baseTS
		}
	}

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1800)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	push := func(seq uint64, offsetSec int, typ protocol.EventType, payload any) {
		mock.PushEvent(protocol.EventEnvelope{
			Seq:       seq,
			SessionID: sid,
			TurnID:    turnID,
			Type:      typ,
			Timestamp: baseTS.Add(time.Duration(offsetSec) * time.Second),
			Payload:   mustMarshal(payload),
		})
	}
	waitSeq := func(wantSeq uint64, desc string) []gui.TimelineMessageDebugForTest {
		waitForCondition(t, tt, 3*time.Second, func() bool {
			hs, ok := pool.HostState("host-local")
			return ok && hs.SyncLocalSeq >= wantSeq
		}, desc)
		app.SyncFromPool()
		tt.Frame()
		return app.InspectThreadTimelineForTest("host-local", sid)
	}

	// Step 1: pending-0 before steer.
	push(1, 1, protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  turnID,
		Prompt:  "Refactor timeline",
		Harness: protocol.HarnessAntigravity,
	})
	push(2, 2, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-pre-steer",
		Name:       "read_file",
		Kind:       "read",
		Status:     "done",
	})
	rows1 := waitSeq(2, "Step 1 pending-0")
	assertUniqueTimelineRowIDs(t, "Interleave Step 1", rows1)
	if len(rows1) != 2 || rows1[1].MsgKey != "turn-pending-sess-beta-turn-interleave-1" {
		t.Fatalf("Step 1: expected pending-0, got %+v", rows1)
	}

	// Step 2: Human steer arrives -> pending-0 flushes above steer; waiting placeholder appears below.
	push(3, 4, protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: "INTERLEAVE_HUMAN_STEER",
	})
	rows2 := waitSeq(3, "Step 2 human steer")
	assertUniqueTimelineRowIDs(t, "Interleave Step 2", rows2)

	// Step 3: msg-1 arrives below steer.
	push(4, 6, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Content:   "INTERLEAVE_MSG_ONE",
	})
	rows3 := waitSeq(4, "Step 3 msg-1")
	assertUniqueTimelineRowIDs(t, "Interleave Step 3", rows3)

	// Step 4: Post-msg-1 tool arrives -> creates pending card with seg-2 (0=pre-steer, 1=msg-1, 2=post-msg-1).
	push(5, 8, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-post-msg1",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "done",
	})
	rows4 := waitSeq(5, "Step 4 post-msg-1 tool")
	assertUniqueTimelineRowIDs(t, "Interleave Step 4", rows4)
	if len(rows4) != 5 || rows4[4].MsgKey != "turn-pending-sess-beta-turn-interleave-1-seg-2" {
		t.Fatalf("Step 4: expected seg-2 pending card after pre-steer(0) + msg-1(1), got %+v", rows4)
	}
	seg2ID := rows4[4].ID

	// Step 5: Peer steer arrives, then post-peer-steer tool, then msg-2 completes.
	push(6, 10, protocol.EventTurnSteered, protocol.TurnSteeredPayload{
		TurnID:      turnID,
		Instruction: "[skein peer overlap] INTERLEAVE_PEER_OVERLAP touched by sess-alpha",
	})
	rows5 := waitSeq(6, "Step 5 peer steer")
	assertUniqueTimelineRowIDs(t, "Interleave Step 5", rows5)
	if rows5[4].ID != seg2ID {
		t.Fatalf("Step 5: expected pre-peer-steer seg-2 card to keep ID %d, got %+v", seg2ID, rows5[4])
	}

	push(7, 12, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-post-peer",
		Name:       "run_command",
		Kind:       "execute",
		Status:     "done",
	})
	rows6 := waitSeq(7, "Step 6 post-peer-steer tool")
	assertUniqueTimelineRowIDs(t, "Interleave Step 6", rows6)
	if len(rows6) != 7 || rows6[6].MsgKey != "turn-pending-sess-beta-turn-interleave-1-seg-3" {
		t.Fatalf("Step 6: expected seg-3 pending card below peer steer, got %+v", rows6)
	}
	seg3ID := rows6[6].ID

	push(8, 14, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Content:   "INTERLEAVE_MSG_TWO",
	})
	push(9, 15, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     turnID,
		StopReason: "end_turn",
	})
	rows7 := waitSeq(9, "Step 7 msg-2 completed")
	assertUniqueTimelineRowIDs(t, "Interleave Step 7", rows7)
	if len(rows7) != 7 || rows7[6].MsgKey != "msg-2" || rows7[6].ID != seg3ID {
		t.Fatalf("Step 7: expected msg-2 to adopt seg-3 ID %d, got %+v", seg3ID, rows7)
	}

	texts := tt.Texts()
	idxSteer := indexInTexts(texts, "INTERLEAVE_HUMAN_STEER")
	idxMsg1 := indexInTexts(texts, "INTERLEAVE_MSG_ONE")
	idxPeer := indexInTexts(texts, "INTERLEAVE_PEER_OVERLAP")
	idxMsg2 := indexInTexts(texts, "INTERLEAVE_MSG_TWO")
	if idxSteer < 0 || idxMsg1 < 0 || idxPeer < 0 || idxMsg2 < 0 ||
		!(idxSteer < idxMsg1 && idxMsg1 < idxPeer && idxPeer < idxMsg2) {
		t.Fatalf("expected chronological render order steer(%d) < msg1(%d) < peer(%d) < msg2(%d); texts=%v",
			idxSteer, idxMsg1, idxPeer, idxMsg2, texts)
	}
}
