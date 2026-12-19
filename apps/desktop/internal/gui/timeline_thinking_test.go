package gui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestBuildTimelineFromSnapshotTurn1AndTurn2PlusLiveThinking(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	sess := protocol.Session{
		ID:        "sess-think-proj",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionRunning,
		UpdatedAt: t0,
	}

	// 1. Turn 1 just started (SessionRunning, user prompt only, awaiting first thought/answer chunk).
	tlTurn1Pending := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Audit pool_bridge", Timestamp: t0},
		},
	}
	msgs := app.buildTimelineFromSnapshot(sess, tlTurn1Pending, protocol.DiffUpdatedPayload{})
	if len(msgs) != 2 {
		t.Fatalf("Turn 1 pending: len(msgs) = %d, want 2 (user + pending thinking)", len(msgs))
	}
	if msgs[1].Role != protocol.RoleAssistant || msgs[1].Harness != protocol.HarnessAntigravity {
		t.Fatalf("Turn 1 pending: got role=%s harness=%s, want assistant/antigravity", msgs[1].Role, msgs[1].Harness)
	}
	if !msgs[1].ThoughtStreaming || msgs[1].ThoughtSec != "" || msgs[1].Done {
		t.Fatalf("Turn 1 pending: got streaming=%v sec=%q done=%v, want true/\"\"/false",
			msgs[1].ThoughtStreaming, msgs[1].ThoughtSec, msgs[1].Done)
	}
	if !msgs[1].ThoughtStartedAt.Equal(t0) {
		t.Fatalf("Turn 1 pending: ThoughtStartedAt = %v, want %v", msgs[1].ThoughtStartedAt, t0)
	}

	// 2. Turn 1 receives live streaming thought (DurationMs == 0, Completed == false): must NOT fake "0.5".
	tlTurn1Streaming := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Audit pool_bridge", Timestamp: t0},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "Reading pool_bridge.go lines 987-1166", DurationMs: 0, Completed: false, Timestamp: t0.Add(200 * time.Millisecond)},
		},
	}
	msgs = app.buildTimelineFromSnapshot(sess, tlTurn1Streaming, protocol.DiffUpdatedPayload{})
	if len(msgs) != 2 {
		t.Fatalf("Turn 1 streaming thought: len(msgs) = %d, want 2", len(msgs))
	}
	if !msgs[1].ThoughtStreaming || msgs[1].ThoughtSec != "" {
		t.Fatalf("Turn 1 streaming thought must stay live with empty ThoughtSec (no fake 0.5), got streaming=%v sec=%q",
			msgs[1].ThoughtStreaming, msgs[1].ThoughtSec)
	}
	if msgs[1].ThoughtText != "Reading pool_bridge.go lines 987-1166" {
		t.Fatalf("Turn 1 streaming thought text mismatch: %q", msgs[1].ThoughtText)
	}

	// 3. Turn 2+ regression test: Turn 1 has a completed assistant reply (lastAssistantIdx >= 0),
	//    and Turn 2 begins with NO tools yet. Previously `lastAssistantIdx == -1 || len(unattachedTools) > 0`
	//    DROPPED Turn 2's streaming thought completely!
	t2 := t0.Add(10 * time.Second)
	tlTurn2Awaiting := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Audit pool_bridge", Timestamp: t0},
			{ID: "a1", Seq: 3, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Turn 1 answer.", Streaming: false, Timestamp: t0.Add(3 * time.Second)},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Content: "Now design the animation.", Timestamp: t2},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "Turn 1 reasoning", DurationMs: 1200, Completed: true, Timestamp: t0.Add(200 * time.Millisecond)},
		},
	}
	msgs = app.buildTimelineFromSnapshot(sess, tlTurn2Awaiting, protocol.DiffUpdatedPayload{})
	if len(msgs) != 4 {
		t.Fatalf("Turn 2 awaiting first chunk: len(msgs) = %d, want 4", len(msgs))
	}
	if msgs[1].ThoughtSec != "1.2" || msgs[1].ThoughtStreaming || msgs[1].Harness != protocol.HarnessAntigravity {
		t.Fatalf("Turn 1 assistant unexpectedly altered: sec=%q streaming=%v harness=%s", msgs[1].ThoughtSec, msgs[1].ThoughtStreaming, msgs[1].Harness)
	}
	if !msgs[3].ThoughtStreaming || msgs[3].Done || msgs[3].Harness != protocol.HarnessAntigravity {
		t.Fatalf("Turn 2 awaiting placeholder invalid: streaming=%v done=%v harness=%s", msgs[3].ThoughtStreaming, msgs[3].Done, msgs[3].Harness)
	}

	// User clicks to expand Turn 2 while awaiting first chunk.
	app.thoughtExpanded[msgs[3].MsgKey] = true

	// 4. Turn 2 emits MULTIPLE thought blocks (think -> tool -> think) with NO assistant reply yet.
	//    Must aggregate BOTH thoughts verbatim (NOT overwrite earlier thought) AND keep ThoughtOpen=true!
	tlTurn2MultiThought := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages:  tlTurn2Awaiting.Messages,
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "Turn 1 reasoning", DurationMs: 1200, Completed: true, Timestamp: t0.Add(200 * time.Millisecond)},
			{ThoughtID: "th-2a", Seq: 5, TurnID: "t2", Content: "First segment: checking tokens & motion.go", DurationMs: 650, Completed: true, Timestamp: t2.Add(150 * time.Millisecond)},
			{ThoughtID: "th-2b", Seq: 6, TurnID: "t2", Content: "Second segment: composing 60fps braided weave", DurationMs: 0, Completed: false, Timestamp: t2.Add(900 * time.Millisecond)},
		},
	}
	msgs = app.buildTimelineFromSnapshot(sess, tlTurn2MultiThought, protocol.DiffUpdatedPayload{})
	if len(msgs) != 4 {
		t.Fatalf("Turn 2 multi-segment streaming thought: len(msgs) = %d, want 4 (must NOT drop on Turn 2+)", len(msgs))
	}
	wantCombined := "First segment: checking tokens & motion.go\n\nSecond segment: composing 60fps braided weave"
	if msgs[3].ThoughtText != wantCombined {
		t.Fatalf("Turn 2 multi-segment thought overwritten or altered:\ngot:  %q\nwant: %q", msgs[3].ThoughtText, wantCombined)
	}
	if !msgs[3].ThoughtStreaming || msgs[3].ThoughtSec != "" || msgs[3].Done {
		t.Fatalf("Turn 2 active multi-segment thought state invalid: streaming=%v sec=%q done=%v",
			msgs[3].ThoughtStreaming, msgs[3].ThoughtSec, msgs[3].Done)
	}
	if !msgs[3].ThoughtStartedAt.Equal(t2.Add(150 * time.Millisecond)) {
		t.Fatalf("Turn 2 ThoughtStartedAt = %v, want earliest segment timestamp %v", msgs[3].ThoughtStartedAt, t2.Add(150*time.Millisecond))
	}
	if !msgs[3].ThoughtOpen {
		t.Fatal("expected user's expanded toggle on Turn 2 pending card to stay open when thought deltas arrive")
	}

	// 5. Turn 2 completes both thought segments and produces final assistant reply:
	//    durations sum (650ms + 850ms = 1.5s), full verbatim text preserved, expanded state migrates cleanly!
	sessIdle := sess
	sessIdle.Status = protocol.SessionIdle
	tlTurn2Completed := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: append(append([]client.TimelineMessage(nil), tlTurn2Awaiting.Messages...), client.TimelineMessage{
			ID: "a2", Seq: 7, TurnID: "t2", Role: protocol.RoleAssistant, Content: "Animation implemented.", Streaming: false, Timestamp: t2.Add(2 * time.Second),
		}),
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "Turn 1 reasoning", DurationMs: 1200, Completed: true, Timestamp: t0.Add(200 * time.Millisecond)},
			{ThoughtID: "th-2a", Seq: 5, TurnID: "t2", Content: "First segment: checking tokens & motion.go", DurationMs: 650, Completed: true, Timestamp: t2.Add(150 * time.Millisecond)},
			{ThoughtID: "th-2b", Seq: 6, TurnID: "t2", Content: "Second segment: composing 60fps braided weave", DurationMs: 850, Completed: true, Timestamp: t2.Add(900 * time.Millisecond)},
		},
	}
	msgs = app.buildTimelineFromSnapshot(sessIdle, tlTurn2Completed, protocol.DiffUpdatedPayload{})
	if len(msgs) != 4 {
		t.Fatalf("Turn 2 completed: len(msgs) = %d, want 4", len(msgs))
	}
	if msgs[3].ThoughtStreaming || msgs[3].ThoughtSec != "1.5" || !msgs[3].Done {
		t.Fatalf("Turn 2 completed thought mismatch: streaming=%v sec=%q done=%v", msgs[3].ThoughtStreaming, msgs[3].ThoughtSec, msgs[3].Done)
	}
	if msgs[3].ThoughtText != wantCombined {
		t.Fatalf("Turn 2 completed thought text mismatch: %q", msgs[3].ThoughtText)
	}
	if !msgs[3].ThoughtOpen {
		t.Fatal("expected Turn 2 expanded state to migrate cleanly from pending card to finalized assistant message")
	}

	// 6. Completed thought with DurationMs == 0 must NOT show fake "0.5s".
	tlZeroDur := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u3", Seq: 8, TurnID: "turn-3", Role: protocol.RoleUser, Content: "Quick check", Timestamp: t2},
			{ID: "a3", Seq: 10, TurnID: "turn-3", Role: protocol.RoleAssistant, Content: "Done.", Streaming: false, Timestamp: t2},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-3", Seq: 9, TurnID: "turn-3", Content: "Instant thought without reported duration", DurationMs: 0, Completed: true, Timestamp: t2},
		},
	}
	msgs = app.buildTimelineFromSnapshot(sessIdle, tlZeroDur, protocol.DiffUpdatedPayload{})
	if len(msgs) != 2 {
		t.Fatalf("zero-duration completed thought: len(msgs) = %d, want 2", len(msgs))
	}
	if msgs[1].ThoughtStreaming || msgs[1].ThoughtSec != "" || msgs[1].ThoughtText != "Instant thought without reported duration" {
		t.Fatalf("zero-duration completed thought unexpected: streaming=%v sec=%q text=%q",
			msgs[1].ThoughtStreaming, msgs[1].ThoughtSec, msgs[1].ThoughtText)
	}
}

func TestTimelineHarnessProvenanceAllFourHarnesses(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.Messages = []*timelineMessage{
		{ID: 501, MsgKey: "m-agy", Role: protocol.RoleAssistant, Harness: protocol.HarnessAntigravity, Content: "From Antigravity", Done: true},
		{ID: 502, MsgKey: "m-codex", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "From Codex", Done: true},
		{ID: 503, MsgKey: "m-omp", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "From OMP", Done: true},
		{ID: 504, MsgKey: "m-oc", Role: protocol.RoleAssistant, Harness: protocol.HarnessOpenCode, Content: "From OpenCode", Done: true},
	}

	app.planSteps = nil
	tt := ui.NewTester(app.View, 1380, 900)
	for _, want := range []string{"Antigravity", "Codex", "OMP", "OpenCode"} {
		if !tt.HasText(want) {
			t.Fatalf("expected harness provenance token %q rendered in timeline; texts=%v", want, tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleImage, want); !ok {
			t.Fatalf("expected colored brand logo %q in timeline meta row; access=%+v", want, tt.AccessAll())
		}
	}
	for _, legacy := range []string{"✦", "◈", "◆", "◎"} {
		if tt.HasText(legacy) {
			t.Fatalf("legacy monochrome harness glyph %q must be replaced by colored brand logo; texts=%v", legacy, tt.Texts())
		}
	}
}

func TestTimelineLiveThinkingDisplayExpandVerbatimAndBilingual(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// --- Chinese (zh-CN) lifecycle: awaiting -> expand skeleton -> live elapsed -> verbatim stream -> completed toggle ---
	appZh := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer appZh.Close()

	thZh := appZh.activeThread()
	thZh.Harness = protocol.HarnessAntigravity
	thZh.Status = protocol.SessionRunning
	liveMsg := &timelineMessage{
		ID:               701,
		MsgKey:           "turn-pending-zh-t2",
		Role:             protocol.RoleAssistant,
		Harness:          protocol.HarnessAntigravity,
		ThoughtStreaming: true,
		ThoughtStartedAt: baseNow,
		Done:             false,
	}
	thZh.Messages = []*timelineMessage{
		{ID: 700, MsgKey: "u-zh", Role: protocol.RoleUser, Content: "请展示思考过程", Done: true},
		liveMsg,
	}

	ttZh := ui.NewTesterWith(appZh.View, 1380, 860, ui.TesterOptions{Now: baseNow})

	if !ttZh.HasText("Antigravity") {
		t.Fatalf("expected harness provenance Antigravity in zh-CN timeline; texts=%v", ttZh.Texts())
	}
	acc, ok := ttZh.AccessByRole(ui.RoleButton, "思考中")
	if !ok {
		t.Fatalf("expected RoleButton '思考中' for live thinking; all=%+v", ttZh.AccessAll())
	}
	if acc.Expanded {
		t.Fatal("expected live thinking disclosure collapsed by default")
	}

	// Click to expand while waiting for first reasoning chunk -> shows waiting hint & shimmer skeleton.
	if err := ttZh.Click("思考中"); err != nil {
		t.Fatalf("click live thinking row in zh-CN: %v", err)
	}
	if !liveMsg.ThoughtOpen {
		t.Fatal("expected liveMsg.ThoughtOpen == true after clicking")
	}
	if !ttZh.HasText("等待推理内容…") {
		t.Fatalf("expected waiting hint after expanding empty live thought; texts=%v", ttZh.Texts())
	}

	// Advance 1.8s -> elapsed seconds updates live without fake 0.5s.
	ttZh.Advance(1800 * time.Millisecond)
	ttZh.Frame()
	if !ttZh.HasText("思考中 1.8s") {
		t.Fatalf("expected live elapsed label '思考中 1.8s'; texts=%v", ttZh.Texts())
	}

	// Stream verbatim harness thinking text into the expanded disclosure.
	liveMsg.ThoughtText = "第一段：检查 pool_bridge.go 的多轮投影逻辑。\n\n第二段：保留原始思考文本 `after_seq` 与全部细节。"
	appZh.notifyTimeline()
	ttZh.Frame()
	if !ttZh.HasText("第一段：检查 pool_bridge.go 的多轮投影逻辑。") || !ttZh.HasText("第二段：保留原始思考文本") {
		t.Fatalf("expected verbatim live thinking content rendered; texts=%v", ttZh.Texts())
	}

	// Transition cleanly to completed state -> duration summary + toggle collapse/re-expand.
	liveMsg.ThoughtStreaming = false
	liveMsg.ThoughtSec = "2.3"
	liveMsg.Content = "已经修复并添加了加载动画。"
	liveMsg.Done = true
	thZh.Status = protocol.SessionIdle
	appZh.notifyTimeline()
	ttZh.Frame()

	if !ttZh.HasText("思考 2.3s") {
		t.Fatalf("expected completed label '思考 2.3s'; texts=%v", ttZh.Texts())
	}
	if ttZh.HasText("思考中") {
		t.Fatalf("did not expect live '思考中' after thought completed; texts=%v", ttZh.Texts())
	}
	// Click to collapse completed thought.
	if err := ttZh.Click("思考 2.3s"); err != nil {
		t.Fatalf("click completed thought to collapse: %v", err)
	}
	if liveMsg.ThoughtOpen {
		t.Fatal("expected completed thought collapsed after click")
	}
	if ttZh.HasText("第一段：检查 pool_bridge.go") {
		t.Fatal("expected completed thought body hidden after collapsing")
	}

	// --- English (en-US) live thinking + completed toggle ---
	appEn := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer appEn.Close()

	thEn := appEn.activeThread()
	thEn.Harness = protocol.HarnessCodex
	thEn.Status = protocol.SessionRunning
	liveEn := &timelineMessage{
		ID:               801,
		MsgKey:           "turn-pending-en-t2",
		Role:             protocol.RoleAssistant,
		Harness:          protocol.HarnessCodex,
		ThoughtStreaming: true,
		ThoughtStartedAt: baseNow,
		ThoughtText:      "Checking TLS pinning invariants across worker slices.",
		Done:             false,
	}
	thEn.Messages = []*timelineMessage{
		{ID: 800, MsgKey: "u-en", Role: protocol.RoleUser, Content: "Verify thinking UI", Done: true},
		liveEn,
	}
	ttEn := ui.NewTesterWith(appEn.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	if !ttEn.HasText("Codex") || !ttEn.HasText("Thinking") {
		t.Fatalf("expected Codex + Thinking in en-US; texts=%v", ttEn.Texts())
	}
	ttEn.Advance(1400 * time.Millisecond)
	ttEn.Frame()
	if !ttEn.HasText("Thinking 1.4s") {
		t.Fatalf("expected 'Thinking 1.4s' after 1.4s elapsed; texts=%v", ttEn.Texts())
	}
	if err := ttEn.Click("Thinking 1.4s"); err != nil {
		t.Fatalf("click en-US live thinking row: %v", err)
	}
	if !ttEn.HasText("Checking TLS pinning invariants across worker slices.") {
		t.Fatalf("expected verbatim en-US streaming thinking text; texts=%v", ttEn.Texts())
	}

	// Completed thought without reported DurationMs shows clean 'Thought' / '思考过程' (no fake 0.5s) and remains expandable.
	liveEn.ThoughtStreaming = false
	liveEn.ThoughtSec = ""
	liveEn.ThoughtOpen = false
	liveEn.Done = true
	thEn.Status = protocol.SessionIdle
	appEn.notifyTimeline()
	ttEn.Frame()
	if !ttEn.HasText("Thought") || ttEn.HasText("0.5s") {
		t.Fatalf("expected clean 'Thought' without fake 0.5s for zero-duration completed thought; texts=%v", ttEn.Texts())
	}
	if err := ttEn.Click("Thought"); err != nil {
		t.Fatalf("click zero-duration completed Thought row: %v", err)
	}
	if !ttEn.HasText("Checking TLS pinning invariants across worker slices.") {
		t.Fatalf("expected zero-duration completed thought body to expand; texts=%v", ttEn.Texts())
	}
}

func TestTimelineThinkingAnimationDeterministicHeadlessReduceMotionAndThemes(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 1. Headless default (EnableMotion: false) terminates immediately with zero pending frames.
	appHeadless := New(Options{Headless: true, InitialLocale: "en-US"})
	defer appHeadless.Close()
	th := appHeadless.activeThread()
	th.Status = protocol.SessionRunning
	th.Messages = []*timelineMessage{
		{ID: 900, MsgKey: "u-h", Role: protocol.RoleUser, Content: "Run", Done: true},
		{
			ID:               901,
			MsgKey:           "a-h",
			Role:             protocol.RoleAssistant,
			Harness:          protocol.HarnessAntigravity,
			ThoughtStreaming: true,
			ThoughtOpen:      true,
			Done:             false,
		},
	}
	ttHeadless := ui.NewTesterWith(appHeadless.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if ttHeadless.FrameRequested() {
		t.Fatal("expected headless default live thinking frame to terminate deterministically without pending animation spin")
	}

	// 2. Headless + EnableMotion: true does NOT spin FramePending (safe for headless tests)
	//    while evaluating continuous time phase from p.Now() when clock advances.
	appMotion := New(Options{Headless: true, EnableMotion: true, InitialLocale: "en-US"})
	defer appMotion.Close()
	thM := appMotion.activeThread()
	thM.Status = protocol.SessionRunning
	thM.Messages = []*timelineMessage{
		{ID: 910, MsgKey: "u-m", Role: protocol.RoleUser, Content: "Animate", Done: true},
		{
			ID:               911,
			MsgKey:           "a-m",
			Role:             protocol.RoleAssistant,
			Harness:          protocol.HarnessOMP,
			ThoughtStreaming: true,
			ThoughtOpen:      true,
			Done:             false,
		},
	}
	ttMotion := ui.NewTesterWith(appMotion.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	// Settle any initial disclosure enter transition first.
	ttMotion.Advance(300 * time.Millisecond)
	if ttMotion.FrameRequested() {
		t.Fatal("expected headless EnableMotion live thinking to NOT trigger infinite AnimationFrameRate spin")
	}
	imgA := cloneRGBA(ttMotion.Image())
	ttMotion.Advance(320 * time.Millisecond)
	ttMotion.Frame()
	imgB := cloneRGBA(ttMotion.Image())
	if !imageRGBAEqual(imgA, imgB) {
		t.Fatal("expected non-animating (headless) thinking loader to rest on a fixed phase with no static-frame drift")
	}

	// 2b. Real desktop mode (Headless: false, ReduceMotion: false) schedules 60fps GPU frames
	//     automatically while thinking and stops scheduling once thinking completes.
	appDesktop := New(Options{Headless: false, InitialLocale: "en-US"})
	defer appDesktop.Close()
	thD := appDesktop.activeThread()
	thD.PendingApproval = nil
	thD.Status = protocol.SessionRunning
	liveD := &timelineMessage{
		ID:               915,
		MsgKey:           "a-desktop",
		Role:             protocol.RoleAssistant,
		Harness:          protocol.HarnessAntigravity,
		ThoughtStreaming: true,
		ThoughtOpen:      true,
		Done:             false,
	}
	thD.Messages = []*timelineMessage{
		{ID: 914, MsgKey: "u-desktop", Role: protocol.RoleUser, Content: "Live 60fps", Done: true},
		liveD,
	}
	ttDesktop := ui.NewTesterWith(appDesktop.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if !ttDesktop.FrameRequested() && ttDesktop.Timers() == 0 {
		t.Fatal("expected real desktop live thinking to schedule 60fps animation frames")
	}
	deskImgA := cloneRGBA(ttDesktop.Image())
	ttDesktop.Advance(250 * time.Millisecond)
	deskImgB := cloneRGBA(ttDesktop.Image())
	if imageRGBAEqual(deskImgA, deskImgB) {
		t.Fatal("expected real desktop 60fps thinking animation pixels to progress across Advance")
	}
	// Once thinking completes, animation settles completely idle.
	liveD.ThoughtStreaming = false
	liveD.ThoughtSec = "1.1"
	liveD.ThoughtText = "Final thought."
	liveD.Content = "Final reply."
	liveD.Done = true
	thD.Status = protocol.SessionIdle
	appDesktop.notifyTimeline()
	ttDesktop.Frame()
	ttDesktop.Advance(500 * time.Millisecond)
	if ttDesktop.FrameRequested() || ttDesktop.Timers() > 0 {
		t.Fatal("expected desktop thinking animation to stop scheduling frames once completed")
	}

	// 3. OS ReduceMotion renders a calm, pixel-identical static indicator with zero pending frames.
	appRM := New(Options{Headless: true, EnableMotion: true, InitialLocale: "en-US"})
	defer appRM.Close()
	thRM := appRM.activeThread()
	thRM.Status = protocol.SessionRunning
	thRM.Messages = []*timelineMessage{
		{ID: 920, MsgKey: "u-rm", Role: protocol.RoleUser, Content: "Static", Done: true},
		{
			ID:               921,
			MsgKey:           "a-rm",
			Role:             protocol.RoleAssistant,
			Harness:          protocol.HarnessOpenCode,
			ThoughtStreaming: true,
			ThoughtOpen:      true,
			Done:             false,
		},
	}
	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	ttRM.Advance(300 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatal("expected ReduceMotion live thinking to have zero pending frames or timers")
	}
	rmA := cloneRGBA(ttRM.Image())
	ttRM.Advance(400 * time.Millisecond)
	ttRM.Frame()
	rmB := cloneRGBA(ttRM.Image())
	if !imageRGBAEqual(rmA, rmB) {
		t.Fatal("expected ReduceMotion live thinking indicator & rail to stay completely static")
	}

	// 4. Smoke render live thinking across all 6 built-in themes (both dark and light).
	for i, spec := range BuiltinThemes() {
		appHeadless.themeIdx = i
		appHeadless.notifyTheme()
		ttHeadless.Frame()
		if !ttHeadless.HasText("Thinking") {
			t.Fatalf("theme %q failed to render live thinking header", spec.Name)
		}
		if strings.TrimSpace(spec.Name) == "" {
			t.Fatal("unexpected empty theme name")
		}
	}
}

func TestTimelineApplySnapshotTurn2StreamingLifecycle(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 14, 0, 0, 0, time.UTC)
	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.ID = "sess-1"
	th.Harness = protocol.HarnessAntigravity

	projectStage := func(status protocol.SessionStatus, tl *client.SessionTimeline) {
		sess := protocol.Session{
			ID: "sess-1", Harness: protocol.HarnessAntigravity,
			Status: status, CreatedAt: baseNow, UpdatedAt: baseNow,
		}
		th.Status = status
		th.Messages = app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
		app.notifyTimeline()
	}

	// Stage 1: Turn 1 done, Turn 2 just started (running, awaiting first thought delta).
	t2 := baseNow.Add(5 * time.Second)
	tl1 := &client.SessionTimeline{
		SessionID: "sess-1",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "第一轮提问", Timestamp: baseNow},
			{ID: "a1", Seq: 3, TurnID: "t1", Role: protocol.RoleAssistant, Content: "第一轮回复完成。", Timestamp: baseNow.Add(2 * time.Second)},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Content: "第二轮请展开思考", Timestamp: t2},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "第一轮思考内容", DurationMs: 900, Completed: true, Timestamp: baseNow.Add(100 * time.Millisecond)},
		},
	}
	projectStage(protocol.SessionRunning, tl1)
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: t2})

	if !tt.HasText("Antigravity") || !tt.HasText("思考中") {
		t.Fatalf("Stage 1 expected Antigravity + 思考中 on Turn 2 start; texts=%v", tt.Texts())
	}
	if err := tt.Click("思考中"); err != nil {
		t.Fatalf("Stage 1 click Turn 2 思考中: %v", err)
	}
	if !tt.HasText("等待推理内容…") {
		t.Fatalf("Stage 1 expected waiting skeleton message after expand; texts=%v", tt.Texts())
	}

	// Stage 2: Turn 2 emits two thought blocks while still running (must stay open & preserve both verbatim).
	tl2 := &client.SessionTimeline{
		SessionID: "sess-1",
		Messages:  tl1.Messages,
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "第一轮思考内容", DurationMs: 900, Completed: true, Timestamp: baseNow.Add(100 * time.Millisecond)},
			{ThoughtID: "th-2a", Seq: 5, TurnID: "t2", Content: "步骤一：定位多轮投影缺陷", DurationMs: 700, Completed: true, Timestamp: t2.Add(100 * time.Millisecond)},
			{ThoughtID: "th-2b", Seq: 6, TurnID: "t2", Content: "步骤二：原样保留全部思考块", DurationMs: 0, Completed: false, Timestamp: t2.Add(900 * time.Millisecond)},
		},
	}
	projectStage(protocol.SessionRunning, tl2)
	tt.Advance(1300 * time.Millisecond)

	if !tt.HasText("思考中 1.2s") {
		t.Fatalf("Stage 2 expected live elapsed '思考中 1.2s'; texts=%v", tt.Texts())
	}
	if !tt.HasText("步骤一：定位多轮投影缺陷") || !tt.HasText("步骤二：原样保留全部思考块") {
		t.Fatalf("Stage 2 expected BOTH verbatim Turn 2 thought segments visible while expanded; texts=%v", tt.Texts())
	}

	// Stage 3: Turn 2 completes with final assistant answer -> expansion persists & duration sums to 1.6s.
	tl3 := &client.SessionTimeline{
		SessionID: "sess-1",
		Messages: append(append([]client.TimelineMessage(nil), tl1.Messages...), client.TimelineMessage{
			ID: "a2", Seq: 7, TurnID: "t2", Role: protocol.RoleAssistant, Content: "第二轮最终答案。", Timestamp: t2.Add(2 * time.Second),
		}),
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-1", Seq: 2, TurnID: "t1", Content: "第一轮思考内容", DurationMs: 900, Completed: true, Timestamp: baseNow.Add(100 * time.Millisecond)},
			{ThoughtID: "th-2a", Seq: 5, TurnID: "t2", Content: "步骤一：定位多轮投影缺陷", DurationMs: 700, Completed: true, Timestamp: t2.Add(100 * time.Millisecond)},
			{ThoughtID: "th-2b", Seq: 6, TurnID: "t2", Content: "步骤二：原样保留全部思考块", DurationMs: 900, Completed: true, Timestamp: t2.Add(900 * time.Millisecond)},
		},
	}
	projectStage(protocol.SessionIdle, tl3)
	tt.Frame()

	if !tt.HasText("思考 1.6s") || !tt.HasText("第二轮最终答案。") {
		t.Fatalf("Stage 3 expected completed '思考 1.6s' and final answer; texts=%v", tt.Texts())
	}
	if !tt.HasText("步骤一：定位多轮投影缺陷") || !tt.HasText("步骤二：原样保留全部思考块") {
		t.Fatalf("Stage 3 expected Turn 2 expanded state preserved across pending->assistant transition; texts=%v", tt.Texts())
	}
}

func TestBuildTimelineFromSnapshotPreservesPerTurnHarnessAndFallsBackToSession(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	t0 := time.Date(2026, 6, 1, 14, 0, 0, 0, time.UTC)
	sess := protocol.Session{
		ID:        "sess-switch",
		Harness:   protocol.HarnessAntigravity, // Current active harness after mid-session switch.
		Status:    protocol.SessionRunning,
		UpdatedAt: t0.Add(6 * time.Second),
	}

	// 1. Multi-turn timeline after switching harness:
	//    - Legacy Turn 0 (empty message Harness) falls back to sess.Harness.
	//    - Turn 1 (assistant message carries HarnessCodex) preserves Codex.
	//    - Turn 2 (assistant message carries HarnessOMP) preserves OMP.
	//    - Turn 3 (live running user turn awaiting first chunk) uses Turn 3's recorded Harness.
	tl := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u0", Seq: 1, TurnID: "t0", Role: protocol.RoleUser, Content: "Legacy turn", Timestamp: t0},
			{ID: "a0", Seq: 2, TurnID: "t0", Role: protocol.RoleAssistant, Content: "Legacy reply", Timestamp: t0.Add(time.Second)},

			{ID: "u1", Seq: 3, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Codex turn", Timestamp: t0.Add(2 * time.Second)},
			{ID: "a1", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Codex reply", Timestamp: t0.Add(3 * time.Second)},

			{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: "OMP turn", Timestamp: t0.Add(4 * time.Second)},
			{ID: "a2", Seq: 6, TurnID: "t2", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "OMP reply", Timestamp: t0.Add(5 * time.Second)},

			{ID: "u3", Seq: 7, TurnID: "turn-3", Role: protocol.RoleUser, Harness: protocol.HarnessOpenCode, Content: "Live opencode turn", Timestamp: t0.Add(6 * time.Second)},
		},
	}

	msgs := app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
	byKey := make(map[string]*timelineMessage, len(msgs))
	for _, m := range msgs {
		byKey[m.MsgKey] = m
	}

	if got := byKey["a0"].Harness; got != protocol.HarnessAntigravity {
		t.Fatalf("legacy Turn 0 assistant harness = %q, want fallback %q", got, protocol.HarnessAntigravity)
	}
	if got := byKey["a1"].Harness; got != protocol.HarnessCodex {
		t.Fatalf("Turn 1 assistant harness = %q, want preserved %q", got, protocol.HarnessCodex)
	}
	if got := byKey["a2"].Harness; got != protocol.HarnessOMP {
		t.Fatalf("Turn 2 assistant harness = %q, want preserved %q", got, protocol.HarnessOMP)
	}
	if liveCard := byKey[pendingTurnMsgKey(sess.ID, "turn-3")]; liveCard == nil || liveCard.Harness != protocol.HarnessOpenCode || !liveCard.ThoughtStreaming {
		t.Fatalf("Turn 3 live pending card = %+v, want streaming harness %q", liveCard, protocol.HarnessOpenCode)
	}

	// 2. Assistant message with empty Harness strictly falls back to sess.Harness even if user msg had a harness.
	tlMsgFallback := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u-fb", Seq: 1, TurnID: "t-fb", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "User", Timestamp: t0},
			{ID: "a-fb", Seq: 2, TurnID: "t-fb", Role: protocol.RoleAssistant, Content: "Assistant without harness", Timestamp: t0.Add(time.Second)},
		},
	}
	fbMsgs := app.buildTimelineFromSnapshot(sess, tlMsgFallback, protocol.DiffUpdatedPayload{})
	if len(fbMsgs) != 2 || fbMsgs[1].Harness != protocol.HarnessAntigravity {
		t.Fatalf("assistant with empty Harness should fall back to sess.Harness (%q), got %+v", protocol.HarnessAntigravity, fbMsgs)
	}

	// 3. Tool-only historical turn (unattached tool card) preserves its turn's recorded harness after switch.
	tlToolOnly := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u-tool", Seq: 1, TurnID: "t-tool", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: "Run command", Timestamp: t0},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc-omp", Seq: 2, TurnID: "t-tool", Name: "bash", Kind: "command", Status: "done", Timestamp: t0.Add(200 * time.Millisecond)},
		},
	}
	toolMsgs := app.buildTimelineFromSnapshot(sess, tlToolOnly, protocol.DiffUpdatedPayload{})
	if len(toolMsgs) != 2 || toolMsgs[1].Harness != protocol.HarnessOMP {
		t.Fatalf("tool-only turn card should preserve %q, got %+v", protocol.HarnessOMP, toolMsgs)
	}
}

func TestAssistantHeaderMetaSlotStaysAnimatedInDeadZoneBeforeProse(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 1. Live mode (Headless: false): when !Done and both thinking and tools finished
	//    while prose Content is still empty, the header slot MUST stay animated
	//    (never dropping to the static harness brand logo) and settle once Done=true.
	app := New(Options{Headless: false, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	deadZoneMsg := &timelineMessage{
		ID:               961,
		MsgKey:           "asst-dead-zone",
		Role:             protocol.RoleAssistant,
		Harness:          protocol.HarnessAntigravity,
		ThoughtStreaming: false,
		ThoughtSec:       "1.2",
		ThoughtText:      "Completed reasoning before emitting prose.",
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-dz-1",
				Seq:        1,
				Name:       "read_file",
				Kind:       "read",
				Status:     "done",
				Timestamp:  baseNow.Add(-time.Second),
			},
		},
		Content: "",
		Done:    false,
	}
	populateMessageActivity(deadZoneMsg)
	th.Messages = []*timelineMessage{
		{ID: 960, MsgKey: "u-dz", Role: protocol.RoleUser, Content: "Inspect and reply", Done: true},
		deadZoneMsg,
	}
	app.planSteps = nil

	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	metaHasStaticBrandLogo := func(tester *ui.Tester) bool {
		_, ok := tester.AccessByRole(ui.RoleImage, "Antigravity")
		return ok
	}

	if metaHasStaticBrandLogo(tt) {
		t.Fatal("assistant header meta-slot must NOT fall back to static brand logo while !Done and awaiting prose")
	}
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected assistant header meta-slot to animate in dead-zone (!Done, ThoughtStreaming=false, ActiveCount=0, Content==\"\")")
	}
	imgA := cloneRGBA(tt.Image())
	tt.Advance(250 * time.Millisecond)
	imgB := cloneRGBA(tt.Image())
	if imageRGBAEqual(imgA, imgB) {
		t.Fatal("expected assistant header meta-slot loader pixels to progress across Advance in dead-zone")
	}

	// Once prose begins streaming (still !Done), slot transitions to streaming cursor and stays animated.
	deadZoneMsg.Content = "Emitting final prose…"
	app.notifyTimeline()
	tt.Frame()
	if metaHasStaticBrandLogo(tt) {
		t.Fatal("assistant header meta-slot must NOT show static brand logo while streaming prose")
	}
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected assistant header meta-slot to stay animated while streaming prose")
	}

	// Once Done=true, static brand logo returns and all animation frames settle idle.
	deadZoneMsg.Done = true
	app.notifyTimeline()
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if !metaHasStaticBrandLogo(tt) {
		t.Fatalf("expected static brand logo restored in assistant header once Done=true; access=%+v", tt.AccessAll())
	}
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Fatalf("expected assistant header animation to settle idle once Done=true; frameReq=%v timers=%d",
			tt.FrameRequested(), tt.Timers())
	}

	// 2. ReduceMotion: dead-zone still renders loader (not static brand logo) with 0 scheduled frames.
	appRM := New(Options{Headless: false, InitialLocale: "en-US"})
	defer appRM.Close()
	thRM := appRM.activeThread()
	thRM.PendingApproval = nil
	thRM.Status = protocol.SessionIdle
	thRM.Messages = []*timelineMessage{
		{ID: 970, MsgKey: "u-dz-rm", Role: protocol.RoleUser, Content: "ReduceMotion dead-zone", Done: true},
		{
			ID:               971,
			MsgKey:           "asst-dz-rm",
			Role:             protocol.RoleAssistant,
			Harness:          protocol.HarnessAntigravity,
			ThoughtStreaming: false,
			ThoughtSec:       "1.2",
			ThoughtText:      "Done thinking.",
			Content:          "",
			Done:             false,
		},
	}
	appRM.planSteps = nil
	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if metaHasStaticBrandLogo(ttRM) {
		t.Fatal("ReduceMotion dead-zone must still render loader slot rather than static brand logo while !Done")
	}
	ttRM.Advance(300 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("expected 0 frames/timers in ReduceMotion dead-zone; frameReq=%v timers=%d",
			ttRM.FrameRequested(), ttRM.Timers())
	}
}

func TestTimelineCompletedToolOnlyKeyedTurnStaysDoneWhileLaterTurnRunning(t *testing.T) {
	t0 := time.Date(2026, 6, 1, 15, 0, 0, 0, time.UTC)
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	sess := protocol.Session{
		ID:        "sess-tool-only-settled",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionRunning,
		UpdatedAt: t0.Add(5 * time.Second),
	}

	// Turn 1 is a completed tool-only turn (no assistant prose, Completed == true),
	// while Turn 2 is actively running in the same session.
	tl := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Run check", Timestamp: t0},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: "Now summarize", Timestamp: t0.Add(4 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc-t1", Seq: 2, TurnID: "t1", Name: "bash", Kind: "command", Status: "done", Timestamp: t0.Add(time.Second)},
		},
		Turns: map[string]client.TurnSummary{
			"t1": {
				TurnID:     "t1",
				Completed:  true,
				DurationMs: 1200,
				Usage: &protocol.TokenUsage{
					InputTokens:  100,
					OutputTokens: 50,
				},
			},
		},
	}

	msgs := app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
	byKey := make(map[string]*timelineMessage, len(msgs))
	for _, m := range msgs {
		byKey[m.MsgKey] = m
	}

	t1Card := byKey[pendingTurnMsgKey(sess.ID, "t1")]
	if t1Card == nil {
		t.Fatalf("expected Turn 1 tool-only card %q; got keys=%v", pendingTurnMsgKey(sess.ID, "t1"), byKey)
	}
	if !t1Card.Done || t1Card.ThoughtStreaming {
		t.Fatalf("completed tool-only Turn 1 must stay Done=true while Turn 2 is running; got done=%v streaming=%v",
			t1Card.Done, t1Card.ThoughtStreaming)
	}
	if t1Card.TurnID != "t1" || t1Card.Harness != protocol.HarnessCodex {
		t.Fatalf("Turn 1 card metadata mismatch: turnID=%q harness=%q", t1Card.TurnID, t1Card.Harness)
	}
	if t1Card.TurnMetrics == nil || t1Card.TurnMetrics.TotalTokens != 150 {
		t.Fatalf("expected Turn 1 completed metrics preserved (150 total tokens), got %+v", t1Card.TurnMetrics)
	}

	t2Card := byKey[pendingTurnMsgKey(sess.ID, "t2")]
	if t2Card == nil {
		t.Fatalf("expected live Turn 2 pending card %q; got keys=%v", pendingTurnMsgKey(sess.ID, "t2"), byKey)
	}
	if t2Card.Done || !t2Card.ThoughtStreaming {
		t.Fatalf("running Turn 2 card must stay live; got done=%v streaming=%v", t2Card.Done, t2Card.ThoughtStreaming)
	}

	// Render timeline: Turn 1 renders its static Codex brand icon while live Turn 2 renders the thinking loader (no static Antigravity logo).
	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = sess.Status
	th.Harness = sess.Harness
	th.Messages = msgs
	app.planSteps = nil
	tt := ui.NewTesterWith(app.View, 1380, 960, ui.TesterOptions{Now: t0.Add(5 * time.Second)})
	if _, ok := tt.AccessByRole(ui.RoleImage, "Codex"); !ok {
		t.Fatalf("expected completed tool-only Turn 1 to render static Codex brand icon; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleImage, "Antigravity"); ok {
		t.Fatalf("expected live Turn 2 to render thinking loader instead of static Antigravity brand icon; access=%+v", tt.AccessAll())
	}

	// Control: an uncompleted tool-only turn while SessionRunning still stays Done=false.
	tlRunningT1 := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Run check", Timestamp: t0},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc-t1", Seq: 2, TurnID: "t1", Name: "bash", Kind: "command", Status: "done", Timestamp: t0.Add(time.Second)},
		},
	}
	runningMsgs := app.buildTimelineFromSnapshot(sess, tlRunningT1, protocol.DiffUpdatedPayload{})
	if len(runningMsgs) != 2 || runningMsgs[1].Done {
		t.Fatalf("uncompleted active tool-only turn must remain Done=false while SessionRunning; got %+v", runningMsgs)
	}
}

func TestTimelineSettledUnkeyedCardStaysDoneAndRendersStaticBrandIcon(t *testing.T) {
	t0 := time.Date(2026, 6, 1, 16, 0, 0, 0, time.UTC)

	t1Summary := client.TurnSummary{
		TurnID:     "t1",
		Completed:  true,
		DurationMs: 1500,
		Usage: &protocol.TokenUsage{
			InputTokens:  320,
			OutputTokens: 180,
		},
	}
	settledUnkeyedThought := client.ThoughtBlock{
		ThoughtID:  "th-unkeyed-1",
		Seq:        3,
		TurnID:     "",
		Content:    "Historical unkeyed reasoning",
		DurationMs: 800,
		Completed:  true,
		Timestamp:  t0.Add(2 * time.Second),
	}
	settledUnkeyedTool := client.ToolCallState{
		ToolCallID: "tc-unkeyed-1",
		Seq:        4,
		TurnID:     "",
		Name:       "read_file",
		Kind:       "read",
		Status:     "done",
		Timestamp:  t0.Add(3 * time.Second),
	}

	// 1. SessionIdle: settled unkeyed thought+tool after answered completed Turn 1 stays TurnID=="", Done==true,
	//    does not steal Turn 1 metrics, and renders the static brand icon with zero pending animation frames.
	appIdle := New(Options{Headless: false, InitialLocale: "en-US"})
	defer appIdle.Close()

	sessIdle := protocol.Session{
		ID:        "sess-unkeyed-settled",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		UpdatedAt: t0.Add(4 * time.Second),
	}
	tlIdle := &client.SessionTimeline{
		SessionID: sessIdle.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Inspect repo", Timestamp: t0},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Turn 1 answer.", Streaming: false, Timestamp: t0.Add(time.Second)},
		},
		Thoughts:  []client.ThoughtBlock{settledUnkeyedThought},
		ToolCalls: []client.ToolCallState{settledUnkeyedTool},
		Turns:     map[string]client.TurnSummary{"t1": t1Summary},
	}

	idleMsgs := appIdle.buildTimelineFromSnapshot(sessIdle, tlIdle, protocol.DiffUpdatedPayload{})
	idleByKey := make(map[string]*timelineMessage, len(idleMsgs))
	for _, m := range idleMsgs {
		idleByKey[m.MsgKey] = m
	}

	a1Idle := idleByKey["a1"]
	unkeyedIdle := idleByKey["thought-th-unkeyed-1"]
	if a1Idle == nil || unkeyedIdle == nil {
		t.Fatalf("idle: expected both a1 and unkeyed card; got keys=%v", idleByKey)
	}
	if a1Idle.TurnMetrics == nil || a1Idle.TurnMetrics.TotalTokens != 500 {
		t.Fatalf("idle: Turn 1 assistant must keep its 500-token metrics; got %+v", a1Idle.TurnMetrics)
	}
	if unkeyedIdle.TurnID != "" || !unkeyedIdle.Done || unkeyedIdle.ThoughtStreaming {
		t.Fatalf("idle: settled unkeyed card must stay TurnID==\"\", Done==true, ThoughtStreaming==false; got turnID=%q done=%v streaming=%v",
			unkeyedIdle.TurnID, unkeyedIdle.Done, unkeyedIdle.ThoughtStreaming)
	}
	if unkeyedIdle.TurnMetrics != nil {
		t.Fatalf("idle: settled unkeyed card must NOT steal Turn 1 metrics; got %+v", unkeyedIdle.TurnMetrics)
	}

	thIdle := appIdle.activeThread()
	thIdle.PendingApproval = nil
	thIdle.Status = sessIdle.Status
	thIdle.Harness = sessIdle.Harness
	thIdle.Messages = idleMsgs
	appIdle.planSteps = nil
	ttIdle := ui.NewTesterWith(appIdle.View, 1380, 960, ui.TesterOptions{Now: t0.Add(4 * time.Second)})
	if _, ok := ttIdle.AccessByRole(ui.RoleImage, "Antigravity"); !ok {
		t.Fatalf("idle: settled unkeyed card must render static Antigravity brand icon; access=%+v", ttIdle.AccessAll())
	}
	if _, ok := ttIdle.AccessByRole(ui.RoleImage, "Codex"); !ok {
		t.Fatalf("idle: answered Turn 1 must render static Codex brand icon; access=%+v", ttIdle.AccessAll())
	}
	ttIdle.Advance(400 * time.Millisecond)
	if ttIdle.FrameRequested() || ttIdle.Timers() > 0 {
		t.Fatalf("idle: settled unkeyed card must not schedule live loader frames; frameReq=%v timers=%d",
			ttIdle.FrameRequested(), ttIdle.Timers())
	}

	// 2. SessionRunning (Turn 2 actively running): settled unkeyed card STILL stays TurnID=="", Done==true,
	//    does NOT steal Turn 1 metrics, and keeps rendering its static Antigravity brand icon while Turn 2 animates.
	appRun := New(Options{Headless: true, InitialLocale: "en-US"})
	defer appRun.Close()

	sessRunning := protocol.Session{
		ID:        "sess-unkeyed-settled",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionRunning,
		UpdatedAt: t0.Add(8 * time.Second),
	}
	tlRunning := &client.SessionTimeline{
		SessionID: sessRunning.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Inspect repo", Timestamp: t0},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Turn 1 answer.", Streaming: false, Timestamp: t0.Add(time.Second)},
			{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: "Continue with Turn 2", Timestamp: t0.Add(6 * time.Second)},
		},
		Thoughts: []client.ThoughtBlock{
			settledUnkeyedThought,
			{ThoughtID: "th-t2", Seq: 6, TurnID: "t2", Content: "Thinking on Turn 2", DurationMs: 0, Completed: false, Timestamp: t0.Add(7 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{settledUnkeyedTool},
		Turns:     map[string]client.TurnSummary{"t1": t1Summary},
	}

	runMsgs := appRun.buildTimelineFromSnapshot(sessRunning, tlRunning, protocol.DiffUpdatedPayload{})
	runByKey := make(map[string]*timelineMessage, len(runMsgs))
	for _, m := range runMsgs {
		runByKey[m.MsgKey] = m
	}

	a1Run := runByKey["a1"]
	unkeyedRun := runByKey["thought-th-unkeyed-1"]
	t2Run := runByKey[pendingTurnMsgKey(sessRunning.ID, "t2")]
	if a1Run == nil || unkeyedRun == nil || t2Run == nil {
		t.Fatalf("running: expected a1, unkeyed card, and Turn 2 pending card; got keys=%v", runByKey)
	}
	if a1Run.TurnMetrics == nil || a1Run.TurnMetrics.TotalTokens != 500 {
		t.Fatalf("running: Turn 1 assistant must keep its 500-token metrics; got %+v", a1Run.TurnMetrics)
	}
	if unkeyedRun.TurnID != "" || !unkeyedRun.Done || unkeyedRun.ThoughtStreaming {
		t.Fatalf("running: settled unkeyed card must stay TurnID==\"\", Done==true, ThoughtStreaming==false while Turn 2 runs; got turnID=%q done=%v streaming=%v",
			unkeyedRun.TurnID, unkeyedRun.Done, unkeyedRun.ThoughtStreaming)
	}
	if unkeyedRun.TurnMetrics != nil {
		t.Fatalf("running: settled unkeyed card must NOT steal Turn 1 metrics or synthesize live metrics; got %+v", unkeyedRun.TurnMetrics)
	}
	if t2Run.Done || !t2Run.ThoughtStreaming {
		t.Fatalf("running: Turn 2 card must stay live; got done=%v streaming=%v", t2Run.Done, t2Run.ThoughtStreaming)
	}

	thRun := appRun.activeThread()
	thRun.PendingApproval = nil
	thRun.Status = sessRunning.Status
	thRun.Harness = sessRunning.Harness
	thRun.Messages = runMsgs
	appRun.planSteps = nil
	ttRun := ui.NewTesterWith(appRun.View, 1380, 960, ui.TesterOptions{Now: t0.Add(8 * time.Second)})
	if _, ok := ttRun.AccessByRole(ui.RoleImage, "Antigravity"); !ok {
		t.Fatalf("running: settled unkeyed card must keep rendering static Antigravity brand icon while Turn 2 runs; access=%+v", ttRun.AccessAll())
	}
	if _, ok := ttRun.AccessByRole(ui.RoleImage, "OMP"); ok {
		t.Fatalf("running: live Turn 2 (OMP) must render thinking loader rather than static OMP brand icon; access=%+v", ttRun.AccessAll())
	}

	// 3. Orphaned active tool on an idle session stays Done=true (never traps isThreadRunning).
	tlOrphanIdle := &client.SessionTimeline{
		SessionID: sessIdle.ID,
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc-orphan", Seq: 1, TurnID: "", Name: "bash", Kind: "command", Status: "running", Timestamp: t0},
		},
	}
	orphanMsgs := appIdle.buildTimelineFromSnapshot(sessIdle, tlOrphanIdle, protocol.DiffUpdatedPayload{})
	if len(orphanMsgs) != 1 || !orphanMsgs[0].Done {
		t.Fatalf("orphaned active unkeyed tool on idle session must stay Done=true; got %+v", orphanMsgs)
	}
}
