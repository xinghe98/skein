package gui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestTimelineLiveStatusAllPhasesBilingualAndLongThreadBottomVisibility(t *testing.T) {
	baseNow := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)

	type phaseCase struct {
		name         string
		setup        func(app *App, th *threadItem)
		wantPhase    client.TimelineLivePhase
		wantEn       string
		wantZh       string
		wantDetail   string
		wantRoleText string // expected substring in RoleStatus accessible name (en-US)
	}

	cases := []phaseCase{
		{
			name: "thinking",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				th.Messages = []*timelineMessage{
					{ID: 10, MsgKey: "u-think", Role: protocol.RoleUser, Content: "Analyze architecture", Done: true},
					{
						ID:               11,
						MsgKey:           "a-think",
						Role:             protocol.RoleAssistant,
						Harness:          protocol.HarnessOMP,
						ThoughtStreaming: true,
						ThoughtStartedAt: baseNow,
						Done:             false,
					},
				}
			},
			wantPhase:    client.TimelineLivePhaseThinking,
			wantEn:       "Thinking",
			wantZh:       "正在思考",
			wantRoleText: "Thinking",
		},
		{
			name: "running-command-with-detail-and-multi-count",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				msg := &timelineMessage{
					ID:      21,
					MsgKey:  "a-cmd",
					Role:    protocol.RoleAssistant,
					Harness: protocol.HarnessOMP,
					ToolCalls: []client.ToolCallState{
						{
							ToolCallID: "tc-read-bg",
							Seq:        1,
							Name:       "read_file",
							Kind:       "read",
							Input:      json.RawMessage(`{"path":"timeline.go"}`),
							Status:     "running",
							Timestamp:  baseNow.Add(-2 * time.Second),
						},
						{
							ToolCallID: "tc-cmd-1",
							Seq:        2,
							Name:       "bash",
							Kind:       "execute",
							Input:      json.RawMessage(`{"command":"go test -count=1 ./apps/desktop/..."}`),
							Status:     "running",
							Timestamp:  baseNow.Add(-time.Second),
						},
					},
					Done: false,
				}
				populateMessageActivity(msg)
				th.Messages = []*timelineMessage{
					{ID: 20, MsgKey: "u-cmd", Role: protocol.RoleUser, Content: "Run desktop tests", Done: true},
					msg,
				}
			},
			wantPhase:    client.TimelineLivePhaseRunningCommand,
			wantEn:       "Running command",
			wantZh:       "正在运行命令",
			wantDetail:   "· go test -count=1 ./apps/desktop/... (+1)",
			wantRoleText: "Running command · go test -count=1 ./apps/desktop/... (+1)",
		},
		{
			name: "editing-files",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				msg := &timelineMessage{
					ID:      31,
					MsgKey:  "a-edit",
					Role:    protocol.RoleAssistant,
					Harness: protocol.HarnessOMP,
					ToolCalls: []client.ToolCallState{
						{
							ToolCallID: "tc-edit-1",
							Seq:        1,
							Name:       "edit_file",
							Kind:       "edit",
							Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline_live_status.go", StartLine: 1}},
							Status:     "running",
							Timestamp:  baseNow.Add(-time.Second),
						},
					},
					Done: false,
				}
				populateMessageActivity(msg)
				th.Messages = []*timelineMessage{
					{ID: 30, MsgKey: "u-edit", Role: protocol.RoleUser, Content: "Edit live status", Done: true},
					msg,
				}
			},
			wantPhase:    client.TimelineLivePhaseEditingFiles,
			wantEn:       "Editing files",
			wantZh:       "正在编辑文件",
			wantDetail:   "· timeline_live_status.go",
			wantRoleText: "Editing files · timeline_live_status.go",
		},
		{
			name: "searching",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				msg := &timelineMessage{
					ID:      41,
					MsgKey:  "a-search",
					Role:    protocol.RoleAssistant,
					Harness: protocol.HarnessOMP,
					ToolCalls: []client.ToolCallState{
						{
							ToolCallID: "tc-search-1",
							Seq:        1,
							Name:       "grep_search",
							Kind:       "grep",
							Input:      json.RawMessage(`{"query":"ResolveTimelineLiveStatus"}`),
							Status:     "running",
							Timestamp:  baseNow.Add(-time.Second),
						},
					},
					Done: false,
				}
				populateMessageActivity(msg)
				th.Messages = []*timelineMessage{
					{ID: 40, MsgKey: "u-search", Role: protocol.RoleUser, Content: "Search symbol", Done: true},
					msg,
				}
			},
			wantPhase:    client.TimelineLivePhaseSearching,
			wantEn:       "Reading & searching",
			wantZh:       "正在读取与检索",
			wantDetail:   "· grep_search · ResolveTimelineLiveStatus",
			wantRoleText: "Reading & searching · grep_search · ResolveTimelineLiveStatus",
		},
		{
			name: "running-subagent",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				msg := &timelineMessage{
					ID:      51,
					MsgKey:  "a-sub",
					Role:    protocol.RoleAssistant,
					Harness: protocol.HarnessOMP,
					WorkLogEntries: []protocol.WorkLogPayload{
						{
							EntryID: "wl-sub-1",
							Kind:    "subagent",
							Title:   "Audit parity manifest",
							Status:  "running",
						},
					},
					Done: false,
				}
				populateMessageActivity(msg)
				th.Messages = []*timelineMessage{
					{ID: 50, MsgKey: "u-sub", Role: protocol.RoleUser, Content: "Delegate audit", Done: true},
					msg,
				}
			},
			wantPhase:    client.TimelineLivePhaseRunningSubagent,
			wantEn:       "Running subagent",
			wantZh:       "子任务协作中",
			wantDetail:   "· Audit parity manifest",
			wantRoleText: "Running subagent · Audit parity manifest",
		},
		{
			name: "running-tool",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				msg := &timelineMessage{
					ID:      61,
					MsgKey:  "a-tool",
					Role:    protocol.RoleAssistant,
					Harness: protocol.HarnessOMP,
					ToolCalls: []client.ToolCallState{
						{
							ToolCallID: "tc-mcp-1",
							Seq:        1,
							Name:       "mcp_build_artifact",
							Kind:       "mcp",
							Status:     "running",
							Timestamp:  baseNow.Add(-time.Second),
						},
					},
					Done: false,
				}
				populateMessageActivity(msg)
				th.Messages = []*timelineMessage{
					{ID: 60, MsgKey: "u-tool", Role: protocol.RoleUser, Content: "Build artifact", Done: true},
					msg,
				}
			},
			wantPhase:    client.TimelineLivePhaseRunningTool,
			wantEn:       "Running tool",
			wantZh:       "正在调用工具",
			wantDetail:   "· mcp_build_artifact",
			wantRoleText: "Running tool · mcp_build_artifact",
		},
		{
			name: "streaming-after-long-multi-chunk-conversation",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				var longSection strings.Builder
				for i := 1; i <= 40; i++ {
					longSection.WriteString("## Section Heading\n\n")
					longSection.WriteString(strings.Repeat("Detailed technical architecture analysis paragraph ensuring multi-chunk virtualization and deep scrolling. ", 10))
					longSection.WriteString("\n\n")
				}
				th.Messages = []*timelineMessage{
					{ID: 70, MsgKey: "u-long-1", Role: protocol.RoleUser, Content: "Write a huge architecture report", Done: true},
					{ID: 71, MsgKey: "a-long-1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: longSection.String(), Done: true},
					{ID: 72, MsgKey: "u-long-2", Role: protocol.RoleUser, Content: "Now stream a second long section", Done: true},
					{
						ID:      73,
						MsgKey:  "a-long-2",
						Role:    protocol.RoleAssistant,
						Harness: protocol.HarnessCodex,
						Content: strings.Repeat("Streaming live output paragraph at the very end of a long conversation.\n\n", 18),
						Done:    false,
					},
				}
			},
			wantPhase:    client.TimelineLivePhaseStreaming,
			wantEn:       "Generating reply",
			wantZh:       "正在输出",
			wantRoleText: "Generating reply",
		},
		{
			name: "waiting-approval",
			setup: func(_ *App, th *threadItem) {
				th.Status = protocol.SessionWaitingApproval
				th.PendingApproval = &protocol.ApprovalRequest{
					ApprovalID: "appr-live-1",
					SessionID:  th.ID,
					Kind:       protocol.ApprovalCommand,
					Command:    "rm -rf /tmp/test-cache",
				}
				th.Messages = []*timelineMessage{
					{ID: 80, MsgKey: "u-appr", Role: protocol.RoleUser, Content: "Clean cache", Done: true},
					{ID: 81, MsgKey: "a-appr", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Requesting permission to run cleanup.", Done: false},
				}
			},
			wantPhase:    client.TimelineLivePhaseWaitingApproval,
			wantEn:       "Waiting for approval",
			wantZh:       "等待审批",
			wantRoleText: "Waiting for approval",
		},
		{
			name: "waiting-question",
			setup: func(app *App, th *threadItem) {
				th.Status = protocol.SessionWaitingApproval
				th.PendingApproval = &protocol.ApprovalRequest{
					ApprovalID: "q-live-1",
					SessionID:  th.ID,
					Kind:       protocol.ApprovalQuestion,
					Title:      "Choose target environment",
					Questions: []protocol.QuestionPrompt{
						{ID: "env", Question: "Which environment?"},
					},
				}
				app.syncQuestionDraftForApproval(th.PendingApproval)
				th.Messages = []*timelineMessage{
					{ID: 90, MsgKey: "u-q", Role: protocol.RoleUser, Content: "Deploy", Done: true},
				}
			},
			wantPhase:    client.TimelineLivePhaseWaitingQuestion,
			wantEn:       "Waiting for answer",
			wantZh:       "等待回答",
			wantRoleText: "Waiting for answer",
		},
		{
			name: "working-gap-after-user-prompt-without-assistant-message",
			setup: func(_ *App, th *threadItem) {
				th.PendingApproval = nil
				th.Status = protocol.SessionRunning
				th.Messages = []*timelineMessage{
					{ID: 100, MsgKey: "u-gap", Role: protocol.RoleUser, Content: "Start background task", Done: true},
				}
			},
			wantPhase:    client.TimelineLivePhaseWorking,
			wantEn:       "Working",
			wantZh:       "处理中",
			wantRoleText: "Working",
		},
		{
			name: "starting-draft-session-with-pending-user-prompt",
			setup: func(app *App, _ *threadItem) {
				app.draftProjectMode = true
				app.sessionCreateInFlight = true
				app.draftPendingPrompt = "Boot a brand new draft thread"
				app.draftPendingSessionID = ""
			},
			wantPhase:    client.TimelineLivePhaseStarting,
			wantEn:       "Starting session",
			wantZh:       "正在启动会话",
			wantRoleText: "Starting session",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: "en-US"})
			defer app.Close()

			th := app.activeThread()
			if th == nil {
				t.Fatal("expected active smoke thread")
			}
			app.planSteps = nil
			tc.setup(app, th)

			gotStatus := app.resolveTimelineLiveStatus(app.activeThread())
			if !gotStatus.Active || gotStatus.Phase != tc.wantPhase {
				t.Fatalf("resolveTimelineLiveStatus() = %+v, want Active=true Phase=%q", gotStatus, tc.wantPhase)
			}

			rows := app.buildTimelineRowItems()
			if len(rows) == 0 || !rows[len(rows)-1].isLiveStatus {
				t.Fatalf("expected trailing isLiveStatus row at bottom of timeline rows, got %+v", rows)
			}
			// Logical message count and index helpers must ignore the synthetic live status tail row.
			wantLogical := len(app.activeTimelineMessages())
			if gotLogical := logicalTimelineRowCount(rows); gotLogical != wantLogical {
				t.Fatalf("logicalTimelineRowCount = %d, want %d", gotLogical, wantLogical)
			}
			if wantLogical > 0 {
				if gotIdx := timelineRowToMsgIdx(rows, len(rows)-1); gotIdx != wantLogical-1 {
					t.Fatalf("timelineRowToMsgIdx(lastRow) = %d, want %d", gotIdx, wantLogical-1)
				}
				if firstRow := timelineMsgToFirstRowIdx(rows, wantLogical-1); firstRow < 0 || rows[firstRow].isLiveStatus {
					t.Fatalf("timelineMsgToFirstRowIdx(%d) pointed at invalid/live-status row %d", wantLogical-1, firstRow)
				}
			}

			app.notifyTimelineList()
			app.notifyTimeline()

			tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
			// Ensure long multi-chunk conversations are scrolled to end so the bottom live status row is visible.
			app.timelineList.ScrollToEnd()
			tt.Frame()

			if !tt.HasText(tc.wantEn) {
				t.Fatalf("en-US missing bottom live status text %q; texts=%v", tc.wantEn, tt.Texts())
			}
			if tc.wantDetail != "" && !tt.HasText(tc.wantDetail) {
				t.Fatalf("en-US missing bottom live status detail %q; texts=%v", tc.wantDetail, tt.Texts())
			}
			accEn, ok := tt.AccessByRole(ui.RoleStatus, tc.wantRoleText)
			if !ok || accEn.Bounds.W <= 0 || accEn.Bounds.H <= 0 {
				t.Fatalf("en-US expected visible RoleStatus %q, ok=%v acc=%+v all=%+v", tc.wantRoleText, ok, accEn, tt.AccessAll())
			}

			// Verify bottom status sits strictly below the last rendered message in long multi-chunk threads.
			if tc.name == "streaming-after-long-multi-chunk-conversation" {
				if logAcc, okLog := tt.AccessByRole(ui.RoleLog, ""); okLog {
					if accEn.Bounds.Y < logAcc.Bounds.Y || accEn.Bounds.Y+accEn.Bounds.H > logAcc.Bounds.Y+logAcc.Bounds.H+1 {
						t.Fatalf("expected bottom live status visible inside RoleLog viewport: status=%+v log=%+v", accEn.Bounds, logAcc.Bounds)
					}
				}
			}

			// Headless mode must remain strictly static with 0 animation frame spin.
			if tt.FrameRequested() {
				t.Fatal("headless bottom live status must not schedule animation frames")
			}

			// Flip locale to zh-CN and verify localized label renders immediately.
			app.localeOverride = "zh-CN"
			app.notifyAll()
			tt.Frame()
			if !tt.HasText(tc.wantZh) {
				t.Fatalf("zh-CN missing bottom live status text %q; texts=%v", tc.wantZh, tt.Texts())
			}
			if _, okZh := tt.AccessByRole(ui.RoleStatus, tc.wantZh); !okZh {
				// AccessByRole checks exact accessible name; when detail is present, verify matching status node exists.
				foundZh := false
				for _, a := range tt.AccessAll() {
					if a.Role == ui.RoleStatus && strings.HasPrefix(a.Name, tc.wantZh) {
						foundZh = true
						break
					}
				}
				if !foundZh {
					t.Fatalf("zh-CN missing RoleStatus prefixed with %q; access=%+v", tc.wantZh, tt.AccessAll())
				}
			}

			// Zero reactive hygiene violations.
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("untracked signal reads: %v", u)
			}
			if w := tt.OwnedWrites(); len(w) > 0 {
				t.Errorf("owned-scope signal writes: %v", w)
			}
			if se := tt.StaticEffects(); len(se) > 0 {
				t.Errorf("static effects: %v", se)
			}
			if sw := tt.StoreWrites(); len(sw) > 0 {
				t.Errorf("store writes: %v", sw)
			}
		})
	}
}

func TestTimelineLiveStatusUnmountsOnIdleLiveAnimationAndReduceMotion(t *testing.T) {
	baseNow := time.Date(2026, 12, 13, 18, 30, 0, 0, time.UTC)

	// 1. Live non-headless desktop mode:
	//    - Working gap after user prompt (no assistant message yet -> ONLY bottom live status animates in timeline)
	//      advances pixels cleanly across Advance.
	//    - Transitioning to Idle + Done unmounts the bottom row completely with 0 FrameRequested & 0 Timers.
	app := New(Options{Headless: false, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning
	th.Messages = []*timelineMessage{
		{ID: 501, MsgKey: "u-anim", Role: protocol.RoleUser, Content: "Do something long", Done: true},
	}
	app.planSteps = nil
	app.notifyTimelineList()
	app.notifyTimeline()

	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Working"); !ok {
		t.Fatalf("expected live bottom RoleStatus 'Working'; access=%+v", tt.AccessAll())
	}
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected live bottom status loader in non-headless mode to schedule animation frames")
	}
	imgA := cloneRGBA(tt.Image())
	tt.Advance(250 * time.Millisecond)
	imgB := cloneRGBA(tt.Image())
	if imageRGBAEqual(imgA, imgB) {
		t.Fatal("expected live bottom status loader pixels to advance across clock Advance")
	}

	// Switch to WaitingApproval -> still visible and animates gentle ellipsis.
	th.Status = protocol.SessionWaitingApproval
	th.PendingApproval = &protocol.ApprovalRequest{
		ApprovalID: "appr-anim",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
	}
	app.notifyTimeline()
	app.notifySidebar()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Waiting for approval"); !ok {
		t.Fatalf("expected RoleStatus 'Waiting for approval'; access=%+v", tt.AccessAll())
	}
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected WaitingApproval gentle ellipsis loader to schedule animation frames in live mode")
	}

	// Complete turn -> Idle & Done unmounts bottom live status row completely and settles idle.
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      502,
		MsgKey:  "a-done",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		Content: "All finished.",
		Done:    true,
	})
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifySidebar()
	tt.Frame()
	tt.Advance(500 * time.Millisecond)

	if rows := app.buildTimelineRowItems(); len(rows) != 2 || rows[len(rows)-1].isLiveStatus {
		t.Fatalf("expected bottom live status row unmounted when idle, got rows=%+v", rows)
	}
	if _, stillWorking := tt.AccessByRole(ui.RoleStatus, "Working"); stillWorking {
		t.Fatal("expected 'Working' bottom live status unmounted when idle")
	}
	if _, stillWaiting := tt.AccessByRole(ui.RoleStatus, "Waiting for approval"); stillWaiting {
		t.Fatal("expected 'Waiting for approval' bottom live status unmounted when idle")
	}
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Fatalf("expected 0 frames/timers once turn completed and idle; frameReq=%v timers=%d",
			tt.FrameRequested(), tt.Timers())
	}
	idleImgA := cloneRGBA(tt.Image())
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !imageRGBAEqual(idleImgA, tt.Image()) {
		t.Fatal("expected completed idle timeline to render statically without drift")
	}

	// 2. ReduceMotion (even with Headless: false): renders visible bottom status deterministically
	//    with ZERO scheduled frames or timers and pixel-identical snapshots across Advance.
	appRM := New(Options{Headless: false, InitialLocale: "zh-CN"})
	defer appRM.Close()
	thRM := appRM.activeThread()
	thRM.PendingApproval = nil
	thRM.Status = protocol.SessionRunning
	cmdMsg := &timelineMessage{
		ID:      601,
		MsgKey:  "a-rm-cmd",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-rm-1",
				Seq:        1,
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"git status"}`),
				Status:     "running",
				Timestamp:  baseNow.Add(-time.Second),
			},
		},
		Done: false,
	}
	populateMessageActivity(cmdMsg)
	thRM.Messages = []*timelineMessage{
		{ID: 600, MsgKey: "u-rm", Role: protocol.RoleUser, Content: "检查状态", Done: true},
		cmdMsg,
	}
	appRM.planSteps = nil
	appRM.notifyTimelineList()
	appRM.notifyTimeline()

	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if !ttRM.HasText("正在运行命令") || !ttRM.HasText("· git status") {
		t.Fatalf("expected zh-CN bottom live status under ReduceMotion; texts=%v", ttRM.Texts())
	}
	ttRM.Advance(300 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("expected 0 frames/timers under ReduceMotion; frameReq=%v timers=%d",
			ttRM.FrameRequested(), ttRM.Timers())
	}
	rmA := cloneRGBA(ttRM.Image())
	ttRM.Advance(350 * time.Millisecond)
	ttRM.Frame()
	if !imageRGBAEqual(rmA, ttRM.Image()) {
		t.Fatal("expected deterministic pixel-identical bottom live status under ReduceMotion")
	}

	if u := ttRM.Untracked(); len(u) > 0 {
		t.Errorf("ReduceMotion untracked signal reads: %v", u)
	}
	if w := ttRM.OwnedWrites(); len(w) > 0 {
		t.Errorf("ReduceMotion owned-scope signal writes: %v", w)
	}
	if se := ttRM.StaticEffects(); len(se) > 0 {
		t.Errorf("ReduceMotion static effects: %v", se)
	}
	if sw := ttRM.StoreWrites(); len(sw) > 0 {
		t.Errorf("ReduceMotion store writes: %v", sw)
	}
}

func TestTimelineLiveStatusWCAGAAContrastAllBuiltinThemes(t *testing.T) {
	const minAA = 4.5
	phases := []client.TimelineLivePhase{
		client.TimelineLivePhaseWaitingApproval,
		client.TimelineLivePhaseWaitingQuestion,
		client.TimelineLivePhaseStarting,
		client.TimelineLivePhaseRunningCommand,
		client.TimelineLivePhaseEditingFiles,
		client.TimelineLivePhaseSearching,
		client.TimelineLivePhaseRunningSubagent,
		client.TimelineLivePhaseRunningTool,
		client.TimelineLivePhaseThinking,
		client.TimelineLivePhaseStreaming,
		client.TimelineLivePhaseWorking,
	}

	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("expected 6 builtin themes, got %d", len(builtins))
	}
	for _, spec := range builtins {
		u := spec.UI
		if ratio := ContrastRatio(u.TextMuted, u.Background); ratio < minAA {
			t.Errorf("theme %q detail TextMuted/Background failed WCAG AA: %.2f:1 < %.1f:1", spec.Name, ratio, minAA)
		}
		for _, phase := range phases {
			fg := TimelineLiveStatusColor(spec, phase)
			if fg.A == 0 {
				t.Errorf("theme %q phase %q returned transparent foreground color", spec.Name, phase)
				continue
			}
			if ratio := ContrastRatio(fg, u.Background); ratio < minAA {
				t.Errorf("theme %q phase %q failed WCAG AA over Background: %.2f:1 < %.1f:1", spec.Name, phase, ratio, minAA)
			}
		}
	}
}

func TestTimelineLiveStatusInPlacePhaseTransitionsAndScrollPinOnShrink(t *testing.T) {
	baseNow := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	app.planSteps = nil
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning

	// Build a scrollable multi-turn conversation (>= 8 messages so turn rail is active).
	msgs := make([]*timelineMessage, 0, 10)
	for i := 0; i < 4; i++ {
		msgs = append(msgs,
			&timelineMessage{
				ID:      800 + i*2,
				MsgKey:  "u-scroll-" + string(rune('a'+i)),
				Role:    protocol.RoleUser,
				Content: "Review subsystem architecture slice and scrolling invariants.",
				Done:    true,
			},
			&timelineMessage{
				ID:      801 + i*2,
				MsgKey:  "a-scroll-" + string(rune('a'+i)),
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Content: strings.Repeat("Detailed technical analysis paragraph ensuring scrollable timeline viewport height.\n\n", 8),
				Done:    true,
			},
		)
	}
	liveMsg := &timelineMessage{
		ID:      820,
		MsgKey:  "a-live-phase",
		TurnID:  "turn-live-phase",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-phase-1",
				Seq:        1,
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./apps/desktop/..."}`),
				Status:     "running",
				Timestamp:  baseNow,
			},
		},
		Content: strings.Repeat("Live streaming tail paragraph line before contraction.\n\n", 10),
		Done:    false,
	}
	populateMessageActivity(liveMsg)
	msgs = append(msgs,
		&timelineMessage{ID: 819, MsgKey: "u-live-phase", Role: protocol.RoleUser, Content: "Run checks and edit files", Done: true},
		liveMsg,
	)
	// Measure RoleLog width with 2 short messages (turn rail hidden), then expand to 10
	// scrollable messages (turn rail visible) and verify 0px horizontal width squeeze.
	th.Messages = msgs[:2]
	app.notifyTimelineList()
	app.notifyTimeline()

	tt := ui.NewTesterWith(app.View, 1280, 720, ui.TesterOptions{Now: baseNow})
	logNoRail, okLog := tt.AccessByRole(ui.RoleLog, "")
	if !okLog {
		t.Fatal("expected RoleLog before turn rail mounts")
	}

	th.Messages = msgs
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()
	app.timelineList.ScrollToEnd()
	tt.Frame()

	if app.timelineScroll.MaxY() <= 0 || !app.timelineList.AtEnd() {
		t.Fatalf("expected scrollable timeline pinned at end, got maxY=%.2f atEnd=%v",
			app.timelineScroll.MaxY(), app.timelineList.AtEnd())
	}
	if app.timelineScrollDetached {
		t.Fatal("expected timelineScrollDetached=false when pinned at end")
	}

	logWithRail, okLog := tt.AccessByRole(ui.RoleLog, "")
	if !okLog {
		t.Fatal("expected RoleLog after turn rail mounts")
	}
	if dw := logNoRail.Bounds.W - logWithRail.Bounds.W; dw < -0.5 || dw > 0.5 {
		t.Fatalf("expected overlay turn rail to cause 0px width squeeze on RoleLog: before=%.2f after=%.2f",
			logNoRail.Bounds.W, logWithRail.Bounds.W)
	}
	railTickLbl := app.msgs().TimelineTurnRailLabel(1, len(msgs))
	railTick, okTick := tt.AccessByRole(ui.RoleButton, railTickLbl)
	if !okTick || railTick.Bounds.W <= 0 || railTick.Bounds.H <= 0 {
		t.Fatalf("expected visible & accessible turn rail tick %q, ok=%v tick=%+v", railTickLbl, okTick, railTick)
	}

	// 1. Isolated bottom live-status component check: phase/tool/detail transitions
	//    with invariant shape (hasDetail=true across tool phases, or hasDetail=false
	//    across Working -> Thinking -> Streaming -> WaitingApproval) must mutate text,
	//    color, and 30fps loader state in-place with ZERO recreated UI nodes.
	ttIsolated := ui.NewTesterWith(func() {
		app.renderTimelineBottomLiveStatus(app.currentTheme(), th.ID)
	}, 760, 48, ui.TesterOptions{Now: baseNow})
	if _, ok := ttIsolated.AccessByRole(ui.RoleStatus, "Running command · go test ./apps/desktop/..."); !ok {
		t.Fatalf("expected isolated Running command RoleStatus; access=%+v", ttIsolated.AccessAll())
	}
	madeIsolatedBefore := ttIsolated.Stats().Made

	// Transition A: RunningCommand -> EditingFiles ( both hasDetail=true )
	liveMsg.ToolCalls = []client.ToolCallState{
		{
			ToolCallID: "tc-phase-2",
			Seq:        2,
			Name:       "edit_file",
			Kind:       "edit",
			Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline.go", StartLine: 1907}},
			Status:     "running",
			Timestamp:  baseNow.Add(time.Second),
		},
	}
	populateMessageActivity(liveMsg)
	app.notifyTimeline()
	ttIsolated.Frame()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Editing files · timeline.go"); !ok {
		t.Fatalf("expected in-place updated RoleStatus 'Editing files · timeline.go'; access=%+v", tt.AccessAll())
	}

	// Transition B: EditingFiles -> Searching ( still hasDetail=true )
	liveMsg.ToolCalls = []client.ToolCallState{
		{
			ToolCallID: "tc-phase-3",
			Seq:        3,
			Name:       "grep_search",
			Kind:       "grep",
			Input:      json.RawMessage(`{"query":"FollowEnd"}`),
			Status:     "running",
			Timestamp:  baseNow.Add(2 * time.Second),
		},
	}
	populateMessageActivity(liveMsg)
	app.notifyTimeline()
	ttIsolated.Frame()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Reading & searching · grep_search · FollowEnd"); !ok {
		t.Fatalf("expected in-place updated RoleStatus 'Reading & searching · grep_search · FollowEnd'; access=%+v", tt.AccessAll())
	}

	if gotMade := ttIsolated.Stats().Made; gotMade != madeIsolatedBefore {
		t.Fatalf("expected 0 UI nodes recreated inside renderTimelineBottomLiveStatus across phase/detail transitions, made before=%d after=%d",
			madeIsolatedBefore, gotMade)
	}
	if u := ttIsolated.Untracked(); len(u) > 0 {
		t.Errorf("isolated live status untracked signal reads: %v", u)
	}
	if w := ttIsolated.OwnedWrites(); len(w) > 0 {
		t.Errorf("isolated live status owned-scope signal writes: %v", w)
	}
	if se := ttIsolated.StaticEffects(); len(se) > 0 {
		t.Errorf("isolated live status static effects: %v", se)
	}
	if sw := ttIsolated.StoreWrites(); len(sw) > 0 {
		t.Errorf("isolated live status store writes: %v", sw)
	}

	// 2. Content contraction at bottom (shrinking scrollMaxY & scrollY while atEnd remains true)
	//    must NOT spuriously set timelineScrollDetached=true.
	maxYBeforeShrink := app.timelineScroll.MaxY()
	liveMsg.ToolCalls[0].Status = "completed"
	populateMessageActivity(liveMsg)
	liveMsg.Content = "Shortened tail paragraph after contraction."
	app.notifyTimeline()
	tt.Frame()

	if app.timelineScroll.MaxY() >= maxYBeforeShrink {
		t.Fatalf("expected scrollMaxY to contract (before=%.2f after=%.2f)", maxYBeforeShrink, app.timelineScroll.MaxY())
	}
	if !app.timelineList.AtEnd() || app.timelineScrollDetached {
		t.Fatalf("scrollMaxY contraction while pinned at bottom must not detach auto-follow: atEnd=%v detached=%v",
			app.timelineList.AtEnd(), app.timelineScrollDetached)
	}

	// 3. Zero reactive hygiene violations.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}
