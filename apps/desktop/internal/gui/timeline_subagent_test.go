package gui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestColleagueCardsSideBySideMutualExclusionAndLedger(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}

	baseTS := time.Date(2026, 6, 15, 19, 32, 0, 0, time.UTC)
	promptA := strings.Join([]string{
		"## Task",
		"Replace the effort segmented buttons with a smooth continuous slider across desktop and mobile.",
		"",
		"## Context",
		"Current composer effort selector uses discrete buttons in composer_model_picker.go.",
		"",
		"## Deliverable",
		"Return changed file list and verification test output.",
		"",
		"## CRITICAL WORKSPACE SAFETY RULES",
		"- NEVER touch app.go or pool_bridge.go while sibling sessions are editing them.",
	}, "\n")
	promptB := "Trace every subagent event from ACP ingestion to desktop and mobile timeline rendering."

	msg := &timelineMessage{
		ID:      901,
		MsgKey:  "msg-collab-pair",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessAntigravity,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-cmd-pre",
				Seq:        1,
				TurnID:     "t-pair",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./internal/client/..."}`),
				Output:     "ok github.com/xinghe98/skein/internal/client",
				Status:     "done",
				Timestamp:  baseTS,
				UpdatedAt:  baseTS.Add(400 * time.Millisecond),
			},
			{
				ToolCallID: "tc-sub-a",
				Seq:        2,
				TurnID:     "t-pair",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input: mustJSON(t, map[string]any{
					"TypeName":  "self",
					"Role":      "Mobile Effort Slider Engineer",
					"Model":     "inherit",
					"Workspace": "branch",
					"Prompt":    promptA,
				}),
				Output:    "Created the following subagent: {\"conversationId\":\"conv-slider-1\"}\nImplemented continuous effort slider and passed all contrast gates.",
				Status:    "done",
				Timestamp: baseTS.Add(1 * time.Second),
				UpdatedAt: baseTS.Add(135 * time.Second),
			},
			{
				ToolCallID: "tc-sub-b",
				Seq:        3,
				TurnID:     "t-pair",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input: mustJSON(t, map[string]any{
					"TypeName":  "research",
					"Role":      "代码库调研员",
					"Model":     "inherit",
					"Workspace": "inherit",
					"Prompt":    promptB,
				}),
				Output:    "Mapped ACP tool events through SummarizeActivity into timeline projections.",
				Status:    "done",
				Timestamp: baseTS.Add(2 * time.Second),
				UpdatedAt: baseTS.Add(50 * time.Second),
			},
			{
				ToolCallID: "tc-fu-linked",
				Seq:        4,
				TurnID:     "t-pair",
				Name:       "send_message",
				Kind:       "tool",
				Input: mustJSON(t, map[string]any{
					"Recipient": "conv-slider-1",
					"Message":   "Remember to update the iOS Widget palette tokens as well.",
				}),
				Output:    "Delivered message to conv-slider-1",
				Status:    "done",
				Timestamp: baseTS.Add(4 * time.Second),
				UpdatedAt: baseTS.Add(4100 * time.Millisecond),
			},
			{
				ToolCallID: "tc-fu-unlinked",
				Seq:        5,
				TurnID:     "t-pair",
				Name:       "send_message",
				Kind:       "tool",
				Input: mustJSON(t, map[string]any{
					"Recipient": "parent-coordinator",
					"Message":   "Ready for Wave 3 integration review.",
				}),
				Output:    "Message queued for parent-coordinator",
				Status:    "done",
				Timestamp: baseTS.Add(5 * time.Second),
				UpdatedAt: baseTS.Add(5100 * time.Millisecond),
			},
		},
		Content: "Both colleagues finished their assigned slices.",
		Done:    true,
	}
	populateMessageActivity(msg)

	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 900, MsgKey: "u-pair", Role: protocol.RoleUser, Content: "Run parallel slices", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Two parallel colleagues rendered side-by-side with distinct monograms, roles, and zero robot emoji.
	if !tt.HasText("2 colleagues") || !tt.HasText("Mobile Effort Slider Engineer") || !tt.HasText("代码库调研员") {
		t.Fatalf("expected 2 colleague cards visible; texts=%v", tt.Texts())
	}
	if !tt.HasText("ME") || !tt.HasText("代") {
		t.Fatalf("expected distinct monograms ME and 代; texts=%v", tt.Texts())
	}
	if !tt.HasText("Own branch · Generalist · Same model") || !tt.HasText("Shared workspace · Read-only research · Same model") {
		t.Fatalf("expected human metadata chips on colleague cards; texts=%v", tt.Texts())
	}
	for _, forbidden := range []string{"🤖", "Run invoke_subagent", "Agent ·"} {
		if tt.HasText(forbidden) {
			t.Fatalf("found forbidden legacy string %q in rendered colleague UI; texts=%v", forbidden, tt.Texts())
		}
	}

	cardA, okA := tt.AccessByRole(ui.RoleButton, "Mobile Effort Slider Engineer")
	cardB, okB := tt.AccessByRole(ui.RoleButton, "代码库调研员")
	if !okA || !okB {
		t.Fatalf("expected accessible buttons for both colleague cards; okA=%v okB=%v", okA, okB)
	}
	if cardB.Bounds.X <= cardA.Bounds.X+cardA.Bounds.W*0.5 {
		t.Fatalf("expected Card B positioned to the right of Card A in a 2-column row; A=%+v B=%+v", cardA.Bounds, cardB.Bounds)
	}
	if dy := cardA.Bounds.Y - cardB.Bounds.Y; dy < -2 || dy > 2 {
		t.Fatalf("expected Card A and Card B aligned on the same row; A=%+v B=%+v", cardA.Bounds, cardB.Bounds)
	}
	if dw := cardA.Bounds.W - cardB.Bounds.W; dw < -3 || dw > 3 {
		t.Fatalf("expected equal column widths for side-by-side pair; A=%+v B=%+v", cardA.Bounds, cardB.Bounds)
	}

	// 2. Click Card A -> opens full-width Collaboration Ledger below the row!
	if err := tt.Click("Mobile Effort Slider Engineer"); err != nil {
		t.Fatalf("click Card A: %v", err)
	}
	for _, want := range []string{
		"Lead",
		"assigned to Mobile Effort Slider Engineer",
		"Context",
		"Deliverable",
		"Remember to update the iOS Widget palette tokens as well.",
		"follow-up",
		"handoff",
		"Implemented continuous effort slider and passed all contrast gates.",
		"▸ Ground rules (1)",
		"▸ View raw payload",
		"Copy transcript",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected Collaboration Ledger for Card A to contain %q; texts=%v", want, tt.Texts())
		}
	}
	// Ground rules and raw JSON must stay folded by default.
	if tt.HasText("NEVER touch app.go or pool_bridge.go") {
		t.Fatalf("expected ground rules folded by default; texts=%v", tt.Texts())
	}
	if tt.HasText(`"TypeName"`) || tt.HasText("conv=conv-slider-1") {
		t.Fatalf("expected raw payload collapsed by default; texts=%v", tt.Texts())
	}

	// Verify drawer spans full width below the card row.
	rawBtnAcc, okRaw := tt.AccessByRole(ui.RoleButton, "▸ View raw payload")
	if !okRaw {
		t.Fatalf("expected accessible raw payload toggle button; access=%+v", tt.AccessAll())
	}
	if rawBtnAcc.Bounds.Y < cardA.Bounds.Y+cardA.Bounds.H {
		t.Fatalf("expected Collaboration Ledger rendered below Card A row; drawerBtn=%+v cardA=%+v", rawBtnAcc.Bounds, cardA.Bounds)
	}
	if rawBtnAcc.Bounds.W < cardA.Bounds.W*1.5 {
		t.Fatalf("expected Collaboration Ledger to span full timeline width (> 1.5x single card width); drawerW=%.1f cardW=%.1f", rawBtnAcc.Bounds.W, cardA.Bounds.W)
	}

	// 3. Expand & collapse Ground rules inside the ledger.
	if err := tt.Click("▸ Ground rules (1)"); err != nil {
		t.Fatalf("expand ground rules: %v", err)
	}
	if !tt.HasText("NEVER touch app.go or pool_bridge.go") || !tt.HasText("▾ Ground rules (1)") {
		t.Fatalf("expected ground rules prose visible after toggle; texts=%v", tt.Texts())
	}
	if err := tt.Click("▾ Ground rules (1)"); err != nil {
		t.Fatalf("collapse ground rules: %v", err)
	}
	if tt.HasText("NEVER touch app.go or pool_bridge.go") {
		t.Fatalf("expected ground rules hidden after collapsing; texts=%v", tt.Texts())
	}

	// 4. Expand & collapse Raw payload disclosure.
	if err := tt.Click("▸ View raw payload"); err != nil {
		t.Fatalf("expand raw payload: %v", err)
	}
	if !tt.HasText("▾ Hide raw payload") || !tt.HasText("conv=conv-slider-1") || !tt.HasText("Input") || !tt.HasText("Output") {
		t.Fatalf("expected raw payload metadata and Input/Output sections when expanded; texts=%v", tt.Texts())
	}
	if err := tt.Click("▾ Hide raw payload"); err != nil {
		t.Fatalf("collapse raw payload: %v", err)
	}
	if tt.HasText("conv=conv-slider-1") {
		t.Fatalf("expected raw payload hidden after collapsing; texts=%v", tt.Texts())
	}

	// 5. Copy transcript copies clean human-readable record (zero JSON).
	if err := tt.Click("Copy transcript"); err != nil {
		t.Fatalf("click Copy transcript: %v", err)
	}
	if !tt.HasText("Copied") {
		t.Fatalf("expected Copied feedback on Copy transcript button; texts=%v", tt.Texts())
	}
	copied := app.readClipboardText()
	for _, want := range []string{
		"Lead assigned to Mobile Effort Slider Engineer:",
		"Replace the effort segmented buttons",
		"Lead follow-up:\nRemember to update the iOS Widget palette tokens as well.",
		"Mobile Effort Slider Engineer handoff:\nImplemented continuous effort slider and passed all contrast gates.",
	} {
		if !strings.Contains(copied, want) {
			t.Fatalf("copied transcript missing %q; got:\n%s", want, copied)
		}
	}
	if strings.Contains(copied, `"TypeName"`) {
		t.Fatalf("copied transcript must not dump raw JSON; got:\n%s", copied)
	}

	// 6. Row-level mutual exclusion: clicking Card B swaps the below-row drawer from Card A to Card B!
	if err := tt.Click("代码库调研员"); err != nil {
		t.Fatalf("click Card B while Card A open: %v", err)
	}
	if tt.HasText("Implemented continuous effort slider and passed all contrast gates.") {
		t.Fatalf("expected Card A ledger closed when clicking sibling Card B in the same row; texts=%v", tt.Texts())
	}
	if !tt.HasText("assigned to 代码库调研员") || !tt.HasText("Mapped ACP tool events through SummarizeActivity into timeline projections.") {
		t.Fatalf("expected Card B Collaboration Ledger swapped in; texts=%v", tt.Texts())
	}

	// Clicking Card B again closes the ledger completely.
	if err := tt.Click("代码库调研员"); err != nil {
		t.Fatalf("collapse Card B ledger: %v", err)
	}
	if tt.HasText("Mapped ACP tool events through SummarizeActivity into timeline projections.") {
		t.Fatalf("expected Card B ledger closed on second click; texts=%v", tt.Texts())
	}

	// 7. Tools-expanded mode: linked send_message is omitted as a separate row, subagents render
	// as wide Colleague Cards, and unlinked send_message renders a clean human follow-up drawer!
	app.toolsExpanded[msg.toolFoldKey()] = true
	app.notifyTimeline()
	tt.Frame()
	if tt.HasText("Remember to update the iOS Widget palette tokens as well.") {
		t.Fatalf("linked send_message must stay folded into target colleague ledger, not appear as a separate tool row; texts=%v", tt.Texts())
	}
	if !tt.HasText("Ready for Wave 3 integration review.") {
		t.Fatalf("expected unlinked send_message row visible in expanded tools panel; texts=%v", tt.Texts())
	}
	if err := tt.Click("Ready for Wave 3 integration review."); err != nil {
		t.Fatalf("expand unlinked send_message row: %v", err)
	}
	if !tt.HasText("follow-up → parent-coordinator") || !tt.HasText("▸ View raw payload") {
		t.Fatalf("expected unlinked send_message to open human follow-up note drawer with raw toggle; texts=%v", tt.Texts())
	}

	// 8. Switch locale to zh-CN and verify localized Collaboration Ledger copy!
	delete(app.toolsExpanded, msg.toolFoldKey())
	app.pairCopyTarget = ""
	app.localeOverride = "zh-CN"
	app.activityItemExpanded[activityDetailKey(msg.toolFoldKey(), "tc-sub-a")] = true
	app.notifyTheme()
	app.notifyTimeline()
	tt.Frame()
	for _, wantZh := range []string{
		"2 位协作者",
		"主控",
		"交办给 Mobile Effort Slider Engineer",
		"追加嘱咐",
		"交接结论",
		"▸ 工作约定（1 条）",
		"▸ 查看原始报文",
		"复制协作记录",
	} {
		if !tt.HasText(wantZh) {
			t.Fatalf("expected zh-CN colleague ledger text %q; texts=%v", wantZh, tt.Texts())
		}
	}
	if err := tt.Click("复制协作记录"); err != nil {
		t.Fatalf("click zh-CN copy transcript: %v", err)
	}
	if !tt.HasText("已复制") {
		t.Fatalf("expected zh-CN 已复制 feedback; texts=%v", tt.Texts())
	}
}

func TestColleagueDispatchedPhaseAnimatesWhileTurnActiveAndSettlesWhenDone(t *testing.T) {
	baseNow := time.Date(2026, 6, 15, 20, 0, 0, 0, time.UTC)
	app := New(Options{Headless: false, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning

	msg := &timelineMessage{
		ID:      911,
		MsgKey:  "msg-collab-async",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessAntigravity,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-async-1",
				Seq:        1,
				TurnID:     "t-async",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input: mustJSON(t, map[string]any{
					"TypeName":  "self",
					"Role":      "Parity Verifier",
					"Model":     "inherit",
					"Workspace": "branch",
					"Prompt":    "Run full parity gates across Go and KMP.",
				}),
				// agy async spawn returns Status="done" immediately with only conversationId!
				Output:    "Created the following subagent: {\"conversationId\":\"conv-async-99\"}",
				Status:    "done",
				Timestamp: baseNow.Add(-2 * time.Second),
				UpdatedAt: baseNow.Add(-1900 * time.Millisecond),
			},
		},
		Content: "Waiting for Parity Verifier in the background.",
		Done:    false,
	}
	populateMessageActivity(msg)

	if len(msg.Activity.Items) != 1 || msg.Activity.Items[0].Collab == nil || msg.Activity.Items[0].Collab.Phase != "dispatched" {
		t.Fatalf("expected Layer 1 phase=dispatched for async agy spawn, got %+v", msg.Activity.Items)
	}

	th.Messages = []*timelineMessage{
		{ID: 910, MsgKey: "u-async", Role: protocol.RoleUser, Content: "Verify parity", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	tt.Advance(250 * time.Millisecond)

	// 1. While parent turn is active (!msg.Done), dispatched colleague visibly animates as Working!
	if !tt.HasText("Parity Verifier") || !tt.HasText("Working") {
		t.Fatalf("expected dispatched colleague to display 'Working' while parent turn is active; texts=%v", tt.Texts())
	}
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected dispatched colleague presence ring to schedule animation frames while !msg.Done")
	}
	liveA := cloneRGBA(tt.Image())
	tt.Advance(250 * time.Millisecond)
	liveB := cloneRGBA(tt.Image())
	if imageRGBAEqual(liveA, liveB) {
		t.Fatal("expected dispatched colleague presence ring pixels to animate across Advance while !msg.Done")
	}

	// Opening ledger while !msg.Done shows active working presence.
	if err := tt.Click("Parity Verifier"); err != nil {
		t.Fatalf("open dispatched colleague ledger: %v", err)
	}
	if !tt.HasText("is working") || !tt.HasText("Working independently. Results will return here when done…") {
		t.Fatalf("expected active working presence inside ledger while !msg.Done; texts=%v", tt.Texts())
	}

	// 2. Once parent turn completes (msg.Done = true), colleague settles calmly to "Handed off"
	//    (never fake "Reported back" ✓) and stops all frame scheduling!
	msg.Done = true
	th.Status = protocol.SessionIdle
	app.notifyTimeline()
	tt.Frame()
	tt.Advance(500 * time.Millisecond)

	if !tt.HasText("Handed off") || !tt.HasText("picked this up") || !tt.HasText("Handed off to work independently") {
		t.Fatalf("expected dispatched colleague to settle to 'Handed off' once msg.Done=true; texts=%v", tt.Texts())
	}
	if tt.HasText("Reported back") {
		t.Fatalf("async dispatched colleague without handoff must never claim 'Reported back'; texts=%v", tt.Texts())
	}
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Fatal("expected settled dispatched colleague to stop all animation frames and timers once msg.Done=true")
	}
	settledA := cloneRGBA(tt.Image())
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	settledB := cloneRGBA(tt.Image())
	if !imageRGBAEqual(settledA, settledB) {
		t.Fatal("expected settled dispatched colleague pixels to stay static across Advance")
	}
}

func TestColleagueMoreThanFourDisclosureSubTasksAndAllThemes(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	baseTS := time.Date(2026, 6, 15, 21, 0, 0, 0, time.UTC)

	tcs := []client.ToolCallState{
		{
			ToolCallID: "tc-fan-1",
			Seq:        1,
			TurnID:     "t-fan",
			Name:       "task",
			Kind:       "subagent",
			Input: mustJSON(t, map[string]any{
				"context":         "Coordinate cross-platform schema updates.",
				"_truncated":      true,
				"_original_bytes": 15565,
				"tasks": []map[string]any{
					{"name": "Go Schema", "agent": "worker", "task": "Add SubagentCollab struct"},
					{"name": "KMP Mirror", "agent": "worker", "task": "Mirror ProtocolModels.kt"},
				},
			}),
			Output:    "Both parallel subtasks completed.",
			Status:    "done",
			Timestamp: baseTS,
			UpdatedAt: baseTS.Add(10 * time.Second),
		},
	}
	roles := []string{"Schema Auditor", "Theme Calibrator", "Parity Checker", "Docs Writer", "Release Verifier"}
	for i, role := range roles {
		tcs = append(tcs, client.ToolCallState{
			ToolCallID: "tc-fan-" + string(rune('2'+i)),
			Seq:        uint64(i + 2),
			TurnID:     "t-fan",
			Name:       "invoke_subagent",
			Kind:       "subagent",
			Input: mustJSON(t, map[string]any{
				"TypeName": "research",
				"Role":     role,
				"Prompt":   "Verify " + role + " slice.",
			}),
			Output:    role + " done.",
			Status:    "done",
			Timestamp: baseTS.Add(time.Duration(i+1) * time.Second),
			UpdatedAt: baseTS.Add(time.Duration(i+3) * time.Second),
		})
	}

	msg := &timelineMessage{
		ID:        921,
		MsgKey:    "msg-collab-fanout",
		Role:      protocol.RoleAssistant,
		Harness:   protocol.HarnessOMP,
		ToolCalls: tcs,
		Content:   "Completed 6 colleague runs.",
		Done:      true,
	}
	populateMessageActivity(msg)

	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 920, MsgKey: "u-fan", Role: protocol.RoleUser, Content: "Fan out 6 colleagues", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Only first 4 visible + "▸ 2 more colleagues" toggle button.
	if !tt.HasText("6 colleagues") || !tt.HasText("▸ 2 more colleagues") {
		t.Fatalf("expected 6 colleagues header and '▸ 2 more colleagues' disclosure; texts=%v", tt.Texts())
	}
	if tt.HasText("Docs Writer") || tt.HasText("Release Verifier") {
		t.Fatalf("expected 5th and 6th colleagues hidden behind 'more' disclosure; texts=%v", tt.Texts())
	}

	// 2. Click "▸ 2 more colleagues" -> reveals 5th & 6th colleagues.
	if err := tt.Click("▸ 2 more colleagues"); err != nil {
		t.Fatalf("expand more colleagues: %v", err)
	}
	if !tt.HasText("Docs Writer") || !tt.HasText("Release Verifier") || !tt.HasText("▾ Show fewer colleagues") {
		t.Fatalf("expected all 6 colleagues visible after expanding more; texts=%v", tt.Texts())
	}

	// 3. Open the OMP fan-out colleague (first item) -> renders structured Parallel tasks (2) + truncated notice.
	app.activityItemExpanded[activityDetailKey(msg.toolFoldKey(), "tc-fan-1")] = true
	app.notifyTimeline()
	tt.Frame()
	for _, want := range []string{
		"Parallel tasks (2)",
		"Go Schema",
		"KMP Mirror",
		"This brief was truncated when recorded (original 15.2 KB)",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected OMP fan-out ledger to contain %q; texts=%v", want, tt.Texts())
		}
	}

	// 4. Verify rendering across all 6 built-in themes produces zero panics or missing tokens.
	for i := range app.themes {
		app.themeIdx = i
		app.syncMarkdownThemes()
		app.notifyTheme()
		tt.Frame()
	}
}

func TestColleagueHelpersDisplayNameByteSizeAndTranscript(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	// Unnamed duplicate research specialists get ordinal suffixes; unnamed generalist falls back to Colleague N.
	subs := []client.ActivityItem{
		{ID: "a", Collab: &client.SubagentCollab{Ordinal: 1, TypeCode: "research", NameSource: "type"}},
		{ID: "b", Collab: &client.SubagentCollab{Ordinal: 2, TypeCode: "research", NameSource: "type"}},
		{ID: "c", Collab: &client.SubagentCollab{Ordinal: 3, TypeCode: "generalist", NameSource: "ordinal"}},
		{ID: "d", Collab: &client.SubagentCollab{Ordinal: 4, TypeCode: "image", NameSource: "description", DisplayName: "Task description"}},
	}
	tc := colleagueTypeCounts(subs)
	if got := colleagueDisplayName(en, subs[0], 0, tc); got != "Read-only research 1" {
		t.Fatalf("subs[0] en = %q, want %q", got, "Read-only research 1")
	}
	if got := colleagueDisplayName(zh, subs[1], 1, tc); got != "只读调研 2" {
		t.Fatalf("subs[1] zh = %q, want %q", got, "只读调研 2")
	}
	if got := colleagueDisplayName(en, subs[2], 2, tc); got != "Colleague 3" {
		t.Fatalf("subs[2] en = %q, want %q", got, "Colleague 3")
	}
	if got := colleagueDisplayName(zh, subs[3], 3, tc); got != "图像生成" {
		t.Fatalf("subs[3] zh = %q, want %q", got, "图像生成")
	}

	if got := formatCollabByteSize(512); got != "512 B" {
		t.Fatalf("formatCollabByteSize(512) = %q", got)
	}
	if got := formatCollabByteSize(15565); got != "15.2 KB" {
		t.Fatalf("formatCollabByteSize(15565) = %q", got)
	}
	if got := formatCollabByteSize(2 * 1024 * 1024); got != "2.0 MB" {
		t.Fatalf("formatCollabByteSize(2MB) = %q", got)
	}

	// Phase & live checks.
	dispatched := client.ActivityItem{Status: "done", Collab: &client.SubagentCollab{Phase: "dispatched"}}
	if !isSubagentLive(dispatched, true) {
		t.Fatal("expected dispatched subagent to be live while turnActive=true")
	}
	if isSubagentLive(dispatched, false) {
		t.Fatal("expected dispatched subagent to settle when turnActive=false")
	}
	pending := client.ActivityItem{Status: "pending", Active: true, Collab: &client.SubagentCollab{Phase: "pending"}}
	if isSubagentLive(pending, true) {
		t.Fatal("expected pending subagent awaiting approval not to spin as working")
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return b
}

func TestColleagueLedgerSignatureSameLengthMutationAndNonExpandableCard(t *testing.T) {
	// 1. P2-6: colleagueLedgerDataSignature detects same-length subtask & update mutations.
	base := client.ActivityItem{
		ID:     "sa-sig-1",
		Title:  "Worker",
		Status: "running",
		Collab: &client.SubagentCollab{
			Phase:   "working",
			Summary: "Step A",
			SubTasks: []client.CollabSubTask{
				{Name: "Audit file 1", Agent: "research", Task: "Inspect alpha"},
			},
			Updates: []client.CollabUpdate{
				{Text: "Checking alpha"},
			},
		},
	}
	sigBase := colleagueLedgerDataSignature(base)

	mutSubTask := base
	mutSubTask.Collab = &client.SubagentCollab{
		Phase:   "working",
		Summary: "Step A",
		SubTasks: []client.CollabSubTask{
			{Name: "Audit file 2", Agent: "research", Task: "Inspect alpha"},
		},
		Updates: base.Collab.Updates,
	}
	if colleagueLedgerDataSignature(mutSubTask) == sigBase {
		t.Fatal("colleagueLedgerDataSignature must detect same-length SubTask name mutation")
	}

	mutUpdate := base
	mutUpdate.Collab = &client.SubagentCollab{
		Phase:    "working",
		Summary:  "Step A",
		SubTasks: base.Collab.SubTasks,
		Updates: []client.CollabUpdate{
			{Text: "Checking gamma"},
		},
	}
	if colleagueLedgerDataSignature(mutUpdate) == sigBase {
		t.Fatal("colleagueLedgerDataSignature must detect same-length Update text mutation")
	}

	// 2. P3: Non-expandable colleague card (Collab == nil, no details) must NOT expose RoleButton.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	nonExpSub := client.ActivityItem{
		ID:       "sa-bare-1",
		Title:    "Static Helper",
		Category: client.ActivityCategorySubagent,
		Status:   "done",
	}
	msg := &timelineMessage{
		ID:      1401,
		MsgKey:  "msg-sub-nonexp",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		Content: "Done.",
		Done:    true,
		Activity: client.ActivitySummary{
			Items:         []client.ActivityItem{nonExpSub},
			SubagentCount: 1,
			TotalCount:    1,
		},
	}
	th.Messages = []*timelineMessage{
		{ID: 1400, MsgKey: "u-sub-ne", Role: protocol.RoleUser, Content: "Check", Done: true},
		msg,
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1280, 820)
	if !tt.HasText("Static Helper") {
		t.Fatalf("expected non-expandable colleague card rendered; texts=%v", tt.Texts())
	}
	if _, asBtn := tt.AccessByRole(ui.RoleButton, "Static Helper"); asBtn {
		t.Fatal("non-expandable colleague card must NOT expose RoleButton")
	}
}
