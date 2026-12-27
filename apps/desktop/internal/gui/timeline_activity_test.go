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

func TestFormatActivitySummaryTextAllCombinationsBilingual(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	cases := []struct {
		name     string
		sum      client.ActivitySummary
		fallback string
		wantEn   string
		wantZh   string
	}{
		{
			name:   "cmd-only-singular",
			sum:    client.ActivitySummary{CommandCount: 1, TotalCount: 1},
			wantEn: "Ran 1 command",
			wantZh: "已运行 1 条命令",
		},
		{
			name:   "cmd-only-plural",
			sum:    client.ActivitySummary{CommandCount: 3, TotalCount: 3},
			wantEn: "Ran 3 commands",
			wantZh: "已运行 3 条命令",
		},
		{
			name:   "tool-only-singular",
			sum:    client.ActivitySummary{ToolCount: 1, TotalCount: 1},
			wantEn: "Used 1 tool",
			wantZh: "已使用 1 个工具",
		},
		{
			name:   "tool-only-plural",
			sum:    client.ActivitySummary{ToolCount: 4, TotalCount: 4},
			wantEn: "Used 4 tools",
			wantZh: "已使用 4 个工具",
		},
		{
			name:   "edit-only-singular",
			sum:    client.ActivitySummary{EditedFileCount: 1, TotalCount: 1},
			wantEn: "Edited 1 file",
			wantZh: "已编辑 1 个文件",
		},
		{
			name:   "edit-only-plural",
			sum:    client.ActivitySummary{EditedFileCount: 2, TotalCount: 2},
			wantEn: "Edited 2 files",
			wantZh: "已编辑 2 个文件",
		},
		{
			name:   "cmd-and-tool",
			sum:    client.ActivitySummary{CommandCount: 2, ToolCount: 1, TotalCount: 3},
			wantEn: "Ran 2 commands and used 1 tool",
			wantZh: "已运行 2 条命令并已使用 1 个工具",
		},
		{
			name:   "cmd-and-edit",
			sum:    client.ActivitySummary{CommandCount: 1, EditedFileCount: 3, TotalCount: 4},
			wantEn: "Ran 1 command and edited 3 files",
			wantZh: "已运行 1 条命令并已编辑 3 个文件",
		},
		{
			name:   "tool-and-edit",
			sum:    client.ActivitySummary{ToolCount: 2, EditedFileCount: 1, TotalCount: 3},
			wantEn: "Used 2 tools and edited 1 file",
			wantZh: "已使用 2 个工具并已编辑 1 个文件",
		},
		{
			name:   "all-three",
			sum:    client.ActivitySummary{CommandCount: 2, ToolCount: 5, EditedFileCount: 3, TotalCount: 10},
			wantEn: "Ran 2 commands, used 5 tools, and edited 3 files",
			wantZh: "已运行 2 条命令、已使用 5 个工具并已编辑 3 个文件",
		},
		{
			name:   "subagent-only-singular",
			sum:    client.ActivitySummary{SubagentCount: 1, TotalCount: 1},
			wantEn: "Ran 1 subagent",
			wantZh: "已运行 1 个子代理",
		},
		{
			name:   "subagent-only-plural",
			sum:    client.ActivitySummary{SubagentCount: 2, TotalCount: 2},
			wantEn: "Ran 2 subagents",
			wantZh: "已运行 2 个子代理",
		},
		{
			name:   "generic-total-fallback",
			sum:    client.ActivitySummary{TotalCount: 2},
			wantEn: "2 tool calls",
			wantZh: "已执行 2 次工具调用",
		},
		{
			name:     "legacy-worklog-files-fallback",
			sum:      client.ActivitySummary{},
			fallback: "ssh.go & tls.go",
			wantEn:   "Edited ssh.go & tls.go",
			wantZh:   "已编辑 ssh.go & tls.go",
		},
		{
			name:   "empty",
			sum:    client.ActivitySummary{},
			wantEn: "",
			wantZh: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatActivitySummaryText(en, tc.sum, tc.fallback); got != tc.wantEn {
				t.Errorf("en-US = %q, want %q", got, tc.wantEn)
			}
			if got := formatActivitySummaryText(zh, tc.sum, tc.fallback); got != tc.wantZh {
				t.Errorf("zh-CN = %q, want %q", got, tc.wantZh)
			}
		})
	}
}

func TestVisibleLiveActivityItemsAntiFlickerDwell(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 0, 1, 0, time.UTC)

	fast := client.ActivityItem{
		ID:        "tc-fast",
		Category:  client.ActivityCategoryCommand,
		Title:     "echo hi",
		Active:    true,
		StartedAt: now.Add(-100 * time.Millisecond), // 100ms < 250ms dwell
	}
	veryFast := client.ActivityItem{
		ID:        "tc-very-fast",
		Category:  client.ActivityCategoryTool,
		Title:     "read_file",
		Active:    true,
		StartedAt: now.Add(-200 * time.Millisecond), // 50ms remaining
	}
	slow := client.ActivityItem{
		ID:        "tc-slow",
		Category:  client.ActivityCategoryCommand,
		Title:     "go test ./...",
		Active:    true,
		StartedAt: now.Add(-400 * time.Millisecond), // >= 250ms dwell
	}
	done := client.ActivityItem{
		ID:        "tc-done",
		Category:  client.ActivityCategoryCommand,
		Title:     "ls",
		Active:    false,
		StartedAt: now.Add(-2 * time.Second),
	}
	noTS := client.ActivityItem{
		ID:       "tc-no-ts",
		Category: client.ActivityCategoryCommand,
		Title:    "git status",
		Active:   true,
	}

	// 1. Sub-250ms fast call is suppressed with accurate wakeup remaining.
	vis, wake := visibleLiveActivityItems([]client.ActivityItem{fast, done}, now, false)
	if len(vis) != 0 {
		t.Fatalf("expected fast <250ms call suppressed, got %+v", vis)
	}
	if wake != 150*time.Millisecond {
		t.Fatalf("expected nextWakeup=150ms, got %v", wake)
	}

	// 2. Mixed calls: >=250ms reveals immediately, smallest remaining dwell is returned for fast calls.
	vis, wake = visibleLiveActivityItems([]client.ActivityItem{fast, veryFast, slow, done}, now, false)
	if len(vis) != 1 || vis[0].ID != "tc-slow" {
		t.Fatalf("expected only tc-slow visible, got %+v", vis)
	}
	if wake != 50*time.Millisecond {
		t.Fatalf("expected smallest remaining dwell 50ms, got %v", wake)
	}

	// 3. Advancing past dwell reveals all active items with zero wakeup.
	later := now.Add(200 * time.Millisecond)
	vis, wake = visibleLiveActivityItems([]client.ActivityItem{fast, veryFast, slow, done}, later, false)
	if len(vis) != 3 || wake != 0 {
		t.Fatalf("expected all 3 active items visible with wakeup=0 after dwell, got len=%d wake=%v", len(vis), wake)
	}

	// 4. Instant/headless mode reveals active calls immediately without waiting for dwell.
	vis, wake = visibleLiveActivityItems([]client.ActivityItem{fast, done}, now, true)
	if len(vis) != 1 || vis[0].ID != "tc-fast" || wake != 0 {
		t.Fatalf("expected instant mode to reveal tc-fast immediately, got vis=%+v wake=%v", vis, wake)
	}

	// 5. Missing StartedAt reveals immediately so legacy events without timestamps aren't stuck hidden.
	vis, wake = visibleLiveActivityItems([]client.ActivityItem{noTS}, now, false)
	if len(vis) != 1 || vis[0].ID != "tc-no-ts" || wake != 0 {
		t.Fatalf("expected zero-timestamp active item visible immediately, got vis=%+v wake=%v", vis, wake)
	}

	// 6. Remote host clock skew (StartedAt > 50ms in the future) reveals immediately instead of stalling.
	futureSkewed := client.ActivityItem{
		ID:        "tc-future-skew",
		Category:  client.ActivityCategoryCommand,
		Title:     "cargo test",
		Active:    true,
		StartedAt: now.Add(2 * time.Second),
	}
	futureEdge := client.ActivityItem{
		ID:        "tc-future-edge",
		Category:  client.ActivityCategoryCommand,
		Title:     "go build ./...",
		Active:    true,
		StartedAt: now.Add(60 * time.Millisecond),
	}
	vis, wake = visibleLiveActivityItems([]client.ActivityItem{futureSkewed, futureEdge}, now, false)
	if len(vis) != 2 || vis[0].ID != "tc-future-skew" || vis[1].ID != "tc-future-edge" || wake != 0 {
		t.Fatalf("expected future-skewed (>50ms) active items visible immediately, got vis=%+v wake=%v", vis, wake)
	}

	// 7. Minor clock jitter within the 50ms grace window still waits up to liveActivityDwell.
	minorJitter := client.ActivityItem{
		ID:        "tc-minor-jitter",
		Category:  client.ActivityCategoryTool,
		Title:     "grep_files",
		Active:    true,
		StartedAt: now.Add(30 * time.Millisecond),
	}
	vis, wake = visibleLiveActivityItems([]client.ActivityItem{minorJitter}, now, false)
	if len(vis) != 0 || wake != liveActivityDwell {
		t.Fatalf("expected minor 30ms jitter suppressed with full dwell wakeup=%v, got vis=%+v wake=%v", liveActivityDwell, vis, wake)
	}
}

func TestBuildTimelinePerTurnWorkLogScopingAndDeduplication(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	t0 := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	sess := protocol.Session{
		ID:      "sess-scope",
		Harness: protocol.HarnessCodex,
		Status:  protocol.SessionIdle,
	}
	tl := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Turn 1 prompt", Timestamp: t0},
			{ID: "a1", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Turn 1 reply", Timestamp: t0.Add(2 * time.Second)},
			{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Content: "Turn 2 prompt", Timestamp: t0.Add(3 * time.Second)},
			{ID: "a2", Seq: 8, TurnID: "t2", Role: protocol.RoleAssistant, Content: "Turn 2 reply", Timestamp: t0.Add(5 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{
			// Turn 1: tc-shared matches wl-shared (same ID) -> must deduplicate to 1 edit!
			{
				ToolCallID: "tc-shared",
				Seq:        2,
				TurnID:     "t1",
				Name:       "edit_file",
				Kind:       "edit",
				Locations:  []protocol.FileLocation{{Path: "pkg/a.go", StartLine: 10}},
				Status:     "done",
				Timestamp:  t0.Add(500 * time.Millisecond),
				UpdatedAt:  t0.Add(800 * time.Millisecond),
			},
			// Turn 2: bash command
			{
				ToolCallID: "tc-cmd-2",
				Seq:        6,
				TurnID:     "t2",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./pkg/..."}`),
				Status:     "done",
				Timestamp:  t0.Add(4 * time.Second),
				UpdatedAt:  t0.Add(4500 * time.Millisecond),
			},
		},
		WorkLog: []protocol.WorkLogPayload{
			// Empty TurnID, matched via EntryID == ToolCallID ("tc-shared") -> scopes to Turn 1 & merges!
			{
				EntryID:   "tc-shared",
				Kind:      "edit",
				Title:     "Updated pkg/a.go",
				FilePaths: []string{"pkg/a.go"},
				Additions: 15,
				Deletions: 2,
				Status:    "done",
			},
			// Explicit TurnID t1 edit touching pkg/a.go again -> EditedFileCount stays 1 (deduplicated file)!
			{
				EntryID:   "wl-t1-second-edit",
				TurnID:    "t1",
				Kind:      "edit",
				Title:     "Cleaned imports in pkg/a.go",
				FilePaths: []string{"pkg/a.go"},
				Additions: 1,
				Deletions: 1,
				Status:    "done",
			},
			// Explicit TurnID t2 worklog
			{
				EntryID: "wl-t2-search",
				TurnID:  "t2",
				Kind:    "search",
				Title:   "Searched symbols",
				Status:  "done",
			},
		},
	}

	msgs := app.buildTimelineFromSnapshot(sess, tl, protocol.DiffUpdatedPayload{})
	if len(msgs) != 4 {
		t.Fatalf("expected 4 projected messages, got %d", len(msgs))
	}

	a1 := msgs[1]
	a2 := msgs[3]
	if a1.MsgKey != "a1" || a2.MsgKey != "a2" {
		t.Fatalf("unexpected assistant ordering: %q, %q", a1.MsgKey, a2.MsgKey)
	}
	// Turn 1: 2 deduplicated items (tc-shared merged + wl-t1-second-edit), 1 unique edited file ("pkg/a.go")
	if a1.Activity.TotalCount != 2 || a1.Activity.EditedFileCount != 1 || a1.Activity.CommandCount != 0 || a1.Activity.ToolCount != 0 {
		t.Fatalf("Turn 1 activity unexpected: %+v", a1.Activity)
	}
	if a1.WorkLogFiles != "a.go" {
		t.Fatalf("Turn 1 deduplicated WorkLogFiles = %q, want %q", a1.WorkLogFiles, "a.go")
	}
	// Turn 2: 1 command + 1 tool, zero edits leaked from Turn 1!
	if a2.Activity.TotalCount != 2 || a2.Activity.CommandCount != 1 || a2.Activity.ToolCount != 1 || a2.Activity.EditedFileCount != 0 {
		t.Fatalf("Turn 2 activity unexpected (leaked worklogs?): %+v", a2.Activity)
	}
}

func TestTimelineActivityHeadlessExpandDetailsAndLiveRunningRow(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}

	baseTS := time.Date(2026, 4, 1, 14, 0, 0, 0, time.UTC)
	longOutput := strings.Repeat("PASS line output\n", 220) // > 2400 runes -> triggers truncation notice

	// Build a realistic message with:
	// - one ToolCall + matching WorkLog entry sharing ID "tc-dup-cmd" (must deduplicate to 1 command!)
	// - one read_file tool call with JSON input & output
	// - one edit worklog touching 2 files
	// - one actively running command so the live running row renders!
	tcs := []client.ToolCallState{
		{
			ToolCallID: "tc-dup-cmd",
			Seq:        1,
			TurnID:     "t-act",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"go test -v ./apps/desktop/..."}`),
			Output:     longOutput,
			Status:     "done",
			Timestamp:  baseTS,
			UpdatedAt:  baseTS.Add(1500 * time.Millisecond),
		},
		{
			ToolCallID: "tc-read-1",
			Seq:        2,
			TurnID:     "t-act",
			Name:       "read_file",
			Kind:       "read",
			Input:      json.RawMessage(`{"path":"apps/desktop/internal/gui/timeline.go","start_line":1}`),
			Output:     "package gui\n// timeline content",
			Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline.go", StartLine: 1, EndLine: 25}},
			Status:     "done",
			Timestamp:  baseTS.Add(2 * time.Second),
			UpdatedAt:  baseTS.Add(2120 * time.Millisecond),
		},
		{
			ToolCallID: "tc-live-cmd",
			Seq:        3,
			TurnID:     "t-act",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"go vet ./apps/desktop/..."}`),
			Output:     "analyzing packages...",
			Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline_activity.go", StartLine: 12}},
			Status:     "running",
			Timestamp:  baseTS.Add(3 * time.Second),
		},
		{
			ToolCallID: "tc-failed-cmd",
			Seq:        4,
			TurnID:     "t-act",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"golangci-lint run"}`),
			Output:     "exit status 1",
			Status:     "failed",
			Timestamp:  baseTS.Add(3500 * time.Millisecond),
			UpdatedAt:  baseTS.Add(3900 * time.Millisecond),
		},
	}
	wls := []protocol.WorkLogPayload{
		// Same ID as tc-dup-cmd -> MUST merge, not double-count!
		{
			EntryID: "tc-dup-cmd",
			TurnID:  "t-act",
			Kind:    "command",
			Title:   "go test -v ./apps/desktop/...",
			Summary: "Desktop test suite completed",
			Status:  "done",
		},
		{
			EntryID:   "wl-edit-1",
			TurnID:    "t-act",
			Kind:      "edit",
			Title:     "Refactored timeline activity bar",
			FilePaths: []string{"apps/desktop/internal/gui/timeline.go", "apps/desktop/internal/gui/timeline_activity.go"},
			Additions: 42,
			Deletions: 9,
			Status:    "done",
		},
	}

	msg := &timelineMessage{
		ID:             501,
		MsgKey:         "msg-activity-e2e",
		Role:           protocol.RoleAssistant,
		Harness:        protocol.HarnessOMP,
		ToolCalls:      tcs,
		WorkLogEntries: wls,
		Content:        "Upgraded timeline activity display.",
		Done:           false,
	}
	populateMessageActivity(msg)

	if msg.Activity.TotalCount != 5 || msg.Activity.CommandCount != 3 || msg.Activity.ToolCount != 1 || msg.Activity.EditedFileCount != 2 || msg.Activity.ActiveCount != 1 || msg.Activity.FailedCount != 1 {
		t.Fatalf("unexpected deduplicated ActivitySummary: %+v", msg.Activity)
	}

	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 500, MsgKey: "u-act", Role: protocol.RoleUser, Content: "Upgrade timeline activity UI", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Default collapsed compact horizontal summary bar shows inline active preview
	// + active/failed badges WITHOUT mounting a height-shifting standalone live row below.
	wantSummary := "Ran 3 commands, used 1 tool, and edited 2 files"
	if !tt.HasText(wantSummary) {
		t.Fatalf("expected activity summary bar %q; texts=%v", wantSummary, tt.Texts())
	}
	if !tt.HasText("1 running") {
		t.Fatalf("expected active badge '1 running' on collapsed summary bar; texts=%v", tt.Texts())
	}
	if !tt.HasText("1 failed") {
		t.Fatalf("expected failed badge '1 failed' alongside active badge on collapsed summary bar; texts=%v", tt.Texts())
	}
	if !tt.HasText("· go vet ./apps/desktop/...") {
		t.Fatalf("expected inline active preview '· go vet ./apps/desktop/...' inside collapsed summary bar; texts=%v", tt.Texts())
	}
	if tt.HasText("timeline_activity.go:L12") || tt.HasText("Running") {
		t.Fatalf("expected NO standalone live running row mounted below collapsed summary bar; texts=%v", tt.Texts())
	}
	// Historical items stay collapsed until expanded.
	if tt.HasText("Refactored timeline activity bar") || tt.HasText("read_file") {
		t.Fatalf("expected completed activity items folded by default; texts=%v", tt.Texts())
	}

	// 2. Clicking the collapsed summary bar expands the activity panel; clicking
	// the running command item opens its command/output detail drawer.
	if err := tt.Click(wantSummary); err != nil {
		t.Fatalf("expand activity summary bar: %v", err)
	}
	if !tt.HasText("Refactored timeline activity bar") || !tt.HasText("read_file") {
		t.Fatalf("expected clicking summary bar to expand activity panel; texts=%v", tt.Texts())
	}
	if err := tt.Click("go vet ./apps/desktop/..."); err != nil {
		t.Fatalf("click running command row inside expanded panel: %v", err)
	}
	if !tt.HasText("Command") || !tt.HasText("analyzing packages...") {
		t.Fatalf("expected clicking running command row to open its command/output detail drawer; texts=%v", tt.Texts())
	}
	// Collapse live row drawer before inspecting the next item so each drawer's Copy action is unambiguous.
	if err := tt.Click("go vet ./apps/desktop/..."); err != nil {
		t.Fatalf("collapse live running row detail: %v", err)
	}

	// 3. Clicking the deduplicated command item expands its detail drawer with truncated output notice.
	if err := tt.Click("go test -v ./apps/desktop/..."); err != nil {
		t.Fatalf("click completed command row: %v", err)
	}
	if !tt.HasText("Desktop test suite completed") || !tt.HasText("Output") || !tt.HasText("(truncated, showing first 2,400 chars)") {
		t.Fatalf("expected expanded command drawer with summary and truncated output indicator; texts=%v", tt.Texts())
	}
	if err := tt.Click("go test -v ./apps/desktop/..."); err != nil {
		t.Fatalf("collapse completed command row detail: %v", err)
	}

	// 4. Clicking the read_file tool item expands its JSON Input and Files pills (:L1-L25) with 1-tap Copy.
	if err := tt.Click("read_file"); err != nil {
		t.Fatalf("click read_file row: %v", err)
	}
	if !tt.HasText("Input") || !tt.HasText("Files") || !tt.HasText("apps/desktop/internal/gui/timeline.go:L1-L25") {
		t.Fatalf("expected expanded tool drawer with Input and Files (:L1-L25); texts=%v", tt.Texts())
	}
	if !tt.HasText("Copy") {
		t.Fatalf("expected 1-tap Copy button inside expanded activity detail drawer; texts=%v", tt.Texts())
	}
	if err := tt.Click("Copy"); err != nil {
		t.Fatalf("click 1-tap Copy button: %v", err)
	}
	if !tt.HasText("Copied") {
		t.Fatalf("expected Copied feedback after clicking 1-tap Copy button; texts=%v", tt.Texts())
	}
	copiedText := app.readClipboardText()
	if !strings.Contains(copiedText, "Files:\napps/desktop/internal/gui/timeline.go:L1-L25") || !strings.Contains(copiedText, "Input:\n") || !strings.Contains(copiedText, "Output:\npackage gui") {
		t.Fatalf("expected formatted read_file activity detail text copied to clipboard, got %q", copiedText)
	}

	// 5. Clicking read_file again collapses its detail drawer cleanly.
	if err := tt.Click("read_file"); err != nil {
		t.Fatalf("collapse read_file row: %v", err)
	}
	if tt.HasText("apps/desktop/internal/gui/timeline.go:L1-L25") {
		t.Fatalf("expected read_file detail drawer collapsed after second click; texts=%v", tt.Texts())
	}

	// 6. Clicking the horizontal summary bar collapses the entire activity panel.
	if err := tt.Click(wantSummary); err != nil {
		t.Fatalf("collapse activity summary bar: %v", err)
	}
	if tt.HasText("Refactored timeline activity bar") || tt.HasText("read_file") {
		t.Fatalf("expected expanded activity panel collapsed after clicking summary bar; texts=%v", tt.Texts())
	}

	// 7. Switching to zh-CN renders localized compact activity summary, inline preview, running+failed badges, and 1-tap 复制/已复制.
	app.localeOverride = "zh-CN"
	app.notifyTheme()
	app.notifyTimeline()
	app.notifyShell()
	tt.Frame()
	wantZhSummary := "已运行 3 条命令、已使用 1 个工具并已编辑 2 个文件"
	if !tt.HasText(wantZhSummary) || !tt.HasText("· go vet ./apps/desktop/...") || !tt.HasText("1 处理中") || !tt.HasText("1 失败") {
		t.Fatalf("expected zh-CN activity summary %q with inline preview and '1 处理中'/'1 失败' badges; texts=%v", wantZhSummary, tt.Texts())
	}
	if err := tt.Click(wantZhSummary); err != nil {
		t.Fatalf("expand activity summary bar in zh-CN: %v", err)
	}
	if err := tt.Click("go vet ./apps/desktop/..."); err != nil {
		t.Fatalf("click running command row in zh-CN: %v", err)
	}
	if !tt.HasText("复制") {
		t.Fatalf("expected zh-CN 1-tap 复制 button inside detail drawer; texts=%v", tt.Texts())
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click zh-CN 复制 button: %v", err)
	}
	if !tt.HasText("已复制") {
		t.Fatalf("expected zh-CN 已复制 feedback after clicking 复制; texts=%v", tt.Texts())
	}
	zhCopied := app.readClipboardText()
	if !strings.Contains(zhCopied, "命令:") || !strings.Contains(zhCopied, "go vet ./apps/desktop/...") || !strings.Contains(zhCopied, "输出:") {
		t.Fatalf("expected formatted zh-CN activity detail in clipboard, got %q", zhCopied)
	}
}

func TestTimelineActivityCollapsedBarZeroJitterCompactHeightAndLiveExpandedUpdate(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}

	baseTS := time.Date(2026, 4, 1, 14, 30, 0, 0, time.UTC)
	bodyText := "Streaming reply body below activity bar."
	msg := &timelineMessage{
		ID:      551,
		MsgKey:  "msg-zero-jitter",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-1",
				Seq:        1,
				TurnID:     "t-jitter",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./pkg/..."}`),
				Status:     "running",
				Timestamp:  baseTS,
			},
		},
		Content: bodyText,
		Done:    false,
	}
	populateMessageActivity(msg)

	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 550, MsgKey: "u-jitter", Role: protocol.RoleUser, Content: "Check zero jitter", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	findSummaryBounds := func(step string) (ui.Rect, ui.Rect) {
		t.Helper()
		sum := resolveMessageActivity(msg)
		st := formatActivitySummaryText(app.msgs(), sum, msg.WorkLogFiles)
		wantLabel := app.msgs().TimelineActivityExpandLabel(st)
		btn, ok := tt.AccessByRole(ui.RoleButton, wantLabel)
		if !ok {
			t.Fatalf("[%s] expected collapsed summary button %q; access=%+v", step, wantLabel, tt.AccessAll())
		}
		bodyRect, okBody := tt.Find(bodyText)
		if !okBody {
			t.Fatalf("[%s] expected body text %q; texts=%v", step, bodyText, tt.Texts())
		}
		return btn.Bounds, bodyRect
	}

	// Step 1: 1 active command.
	baseBtnBounds, baseBodyBounds := findSummaryBounds("1-active")
	if baseBtnBounds.H != activitySummaryRowH {
		t.Fatalf("expected compact collapsed summary bar height %.1fpx, got %.2fpx", activitySummaryRowH, baseBtnBounds.H)
	}
	if inlineRect, ok := tt.Find("· go test ./pkg/..."); !ok || inlineRect.W <= 40 {
		t.Fatalf("expected visible inline active command preview (>40px wide), ok=%v rect=%+v; texts=%v", ok, inlineRect, tt.Texts())
	}

	// Step 2: 3 parallel active tool/command calls -> height & body Y MUST NOT MOVE by even 0.01px!
	msg.ToolCalls = append(msg.ToolCalls,
		client.ToolCallState{
			ToolCallID: "tc-2",
			Seq:        2,
			TurnID:     "t-jitter",
			Name:       "read_file",
			Kind:       "read",
			Input:      json.RawMessage(`{"path":"internal/client/activity_summary.go"}`),
			Status:     "running",
			Timestamp:  baseTS.Add(100 * time.Millisecond),
		},
		client.ToolCallState{
			ToolCallID: "tc-3",
			Seq:        3,
			TurnID:     "t-jitter",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"go vet ./apps/desktop/..."}`),
			Status:     "running",
			Timestamp:  baseTS.Add(200 * time.Millisecond),
		},
	)
	populateMessageActivity(msg)
	app.notifyTimeline()
	tt.Frame()

	btn2, body2 := findSummaryBounds("3-parallel-active")
	if btn2.H != baseBtnBounds.H || body2.Y != baseBodyBounds.Y {
		t.Fatalf("3-parallel-active jitter detected: barH %.2f->%.2f, bodyY %.2f->%.2f",
			baseBtnBounds.H, btn2.H, baseBodyBounds.Y, body2.Y)
	}
	if !tt.HasText("· go vet ./apps/desktop/...") || !tt.HasText("3 running") {
		t.Fatalf("expected latest active preview and '3 running' badge; texts=%v", tt.Texts())
	}

	// Step 3: 1 failed + 1 edited + 1 still running -> both active & failed badges present, 0px jitter!
	msg.ToolCalls[0].Status = "failed"
	msg.ToolCalls[0].UpdatedAt = baseTS.Add(500 * time.Millisecond)
	msg.ToolCalls[1].Status = "done"
	msg.ToolCalls[1].UpdatedAt = baseTS.Add(600 * time.Millisecond)
	msg.WorkLogEntries = []protocol.WorkLogPayload{
		{
			EntryID:   "wl-edit",
			TurnID:    "t-jitter",
			Kind:      "edit",
			Title:     "Edited timeline_activity.go",
			FilePaths: []string{"apps/desktop/internal/gui/timeline_activity.go"},
			Status:    "done",
		},
	}
	populateMessageActivity(msg)
	app.notifyTimeline()
	tt.Frame()

	btn3, body3 := findSummaryBounds("active-plus-failed")
	if btn3.H != baseBtnBounds.H || body3.Y != baseBodyBounds.Y {
		t.Fatalf("active-plus-failed jitter detected: barH %.2f->%.2f, bodyY %.2f->%.2f",
			baseBtnBounds.H, btn3.H, baseBodyBounds.Y, body3.Y)
	}

	// Step 4: All calls settle to idle (active badge & inline preview disappear) -> 0px jitter!
	msg.ToolCalls[2].Status = "done"
	msg.ToolCalls[2].Output = "vet ok"
	msg.ToolCalls[2].UpdatedAt = baseTS.Add(900 * time.Millisecond)
	msg.Done = true
	populateMessageActivity(msg)
	app.notifyTimeline()
	tt.Frame()

	btn4, body4 := findSummaryBounds("all-settled")
	if btn4.H != baseBtnBounds.H || body4.Y != baseBodyBounds.Y {
		t.Fatalf("all-settled jitter detected: barH %.2f->%.2f, bodyY %.2f->%.2f",
			baseBtnBounds.H, btn4.H, baseBodyBounds.Y, body4.Y)
	}
	if tt.HasText("· go vet ./apps/desktop/...") {
		t.Fatalf("expected inline active preview cleared once all tools complete; texts=%v", tt.Texts())
	}

	// Step 5: Expand panel while a new command is running, then complete it in-place and verify reactive update.
	msg.Done = false
	msg.ToolCalls = append(msg.ToolCalls, client.ToolCallState{
		ToolCallID: "tc-4",
		Seq:        4,
		TurnID:     "t-jitter",
		Name:       "bash",
		Kind:       "execute",
		Input:      json.RawMessage(`{"command":"git status -sb"}`),
		Output:     "scanning...",
		Status:     "running",
		Timestamp:  baseTS.Add(1 * time.Second),
	})
	populateMessageActivity(msg)
	app.notifyTimeline()
	tt.Frame()

	summaryTitle := formatActivitySummaryText(app.msgs(), resolveMessageActivity(msg), msg.WorkLogFiles)
	if err := tt.Click(summaryTitle); err != nil {
		t.Fatalf("expand summary panel for live-update check: %v", err)
	}
	if err := tt.Click("git status -sb"); err != nil {
		t.Fatalf("expand tc-4 detail drawer while running: %v", err)
	}
	if !tt.HasText("running") || !tt.HasText("scanning...") {
		t.Fatalf("expected open tc-4 row showing running status and initial output; texts=%v", tt.Texts())
	}

	msg.ToolCalls[3].Status = "done"
	msg.ToolCalls[3].Output = "## main...origin/main"
	msg.ToolCalls[3].UpdatedAt = baseTS.Add(1450 * time.Millisecond)
	populateMessageActivity(msg)
	app.notifyTimeline()
	tt.Frame()

	if !tt.HasText("## main...origin/main") || !tt.HasText("450ms") {
		t.Fatalf("expected expanded tc-4 row and open drawer to update reactively upon completion; texts=%v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if txt == "running" {
			t.Fatalf("expected running status badge replaced by done after completion; texts=%v", tt.Texts())
		}
	}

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

func TestTimelineFoldedSubagentChipExpandsOwnDetailWithoutOpeningToolList(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}

	baseTS := time.Date(2026, 4, 1, 15, 0, 0, 0, time.UTC)
	msg := &timelineMessage{
		ID:      601,
		MsgKey:  "msg-subagent-inline",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessAntigravity,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-cmd-1",
				Seq:        1,
				TurnID:     "t-sub",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./pkg/..."}`),
				Output:     "ok github.com/xinghe98/skein/pkg/protocol",
				Status:     "done",
				Timestamp:  baseTS,
				UpdatedAt:  baseTS.Add(500 * time.Millisecond),
			},
			{
				ToolCallID: "tc-sub-1",
				Seq:        2,
				TurnID:     "t-sub",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input:      json.RawMessage(`{"Role":"Mobile UI Auditor","Prompt":"Audit subagent hit targets"}`),
				Output:     "Found click target hijack in folded subagent chip",
				Status:     "done",
				Timestamp:  baseTS.Add(1 * time.Second),
				UpdatedAt:  baseTS.Add(2 * time.Second),
			},
		},
		WorkLogEntries: []protocol.WorkLogPayload{
			{
				EntryID: "tc-sub-1",
				TurnID:  "t-sub",
				Kind:    "subagent",
				Title:   "Subagent Reviewer",
				Status:  "done",
			},
		},
		Content: "Completed subagent review.",
		Done:    true,
	}
	populateMessageActivity(msg)

	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 600, MsgKey: "u-sub", Role: protocol.RoleUser, Content: "Audit subagent cards", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	// Folded by default: summary bar + colleague card visible (zero 🤖 / generic prefix), completed command folded.
	if !tt.HasText("Ran 1 command") || !tt.HasText("1 colleague") || !tt.HasText("Mobile UI Auditor") || !tt.HasText("Audit subagent hit targets") {
		t.Fatalf("expected summary bar and folded colleague card; texts=%v", tt.Texts())
	}
	if tt.HasText("🤖") {
		t.Fatalf("expected zero robot emoji in colleague card; texts=%v", tt.Texts())
	}
	if tt.HasText("go test ./pkg/...") {
		t.Fatalf("expected completed command folded before clicking summary bar; texts=%v", tt.Texts())
	}

	// Clicking the folded colleague card opens ONLY its Collaboration Ledger inline, NOT the tool list!
	if err := tt.Click("Mobile UI Auditor"); err != nil {
		t.Fatalf("click folded colleague card: %v", err)
	}
	if app.isToolsExpanded(msg) {
		t.Fatal("clicking folded colleague card must NOT expand the main tool summary drawer")
	}
	if tt.HasText("go test ./pkg/...") {
		t.Fatalf("clicking folded colleague card must keep completed commands folded; texts=%v", tt.Texts())
	}
	if !tt.HasText("assigned to Mobile UI Auditor") || !tt.HasText("Audit subagent hit targets") || !tt.HasText("Found click target hijack in folded subagent chip") || !tt.HasText("▸ View raw payload") {
		t.Fatalf("expected folded colleague card to open Collaboration Ledger inline with raw payload collapsed; texts=%v", tt.Texts())
	}

	// Clicking the colleague card again collapses its inline Collaboration Ledger.
	if err := tt.Click("Mobile UI Auditor"); err != nil {
		t.Fatalf("collapse folded colleague card: %v", err)
	}
	if tt.HasText("Found click target hijack in folded subagent chip") {
		t.Fatalf("expected Collaboration Ledger collapsed on second click; texts=%v", tt.Texts())
	}
}

func TestTimelineActivityAccessDotsApprovalChipsAndFastDurationRule(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}

	baseTS := time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)
	msg := &timelineMessage{
		ID:      701,
		MsgKey:  "msg-activity-craft",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID:       "tc-read-fast",
				Seq:              1,
				TurnID:           "t-craft",
				Name:             "read_file",
				Kind:             "read",
				Input:            json.RawMessage(`{"path":"apps/desktop/internal/gui/tokens.go"}`),
				Output:           "package gui",
				Status:           "done",
				ApprovalDecision: client.ApprovalDecisionAllowedOnce,
				Timestamp:        baseTS,
				UpdatedAt:        baseTS.Add(120 * time.Millisecond), // < 1s fast!
			},
			{
				ToolCallID:       "tc-write-slow",
				Seq:              2,
				TurnID:           "t-craft",
				Name:             "edit_file",
				Kind:             "edit",
				Locations:        []protocol.FileLocation{{Path: "apps/desktop/internal/gui/motion.go", StartLine: 40}},
				Output:           "applied patch",
				Status:           "done",
				ApprovalDecision: client.ApprovalDecisionAllowedSession,
				Timestamp:        baseTS.Add(1 * time.Second),
				UpdatedAt:        baseTS.Add(2500 * time.Millisecond), // >= 1s slow!
			},
			{
				ToolCallID:       "tc-exec-denied",
				Seq:              3,
				TurnID:           "t-craft",
				Name:             "bash",
				Kind:             "execute",
				Input:            json.RawMessage(`{"command":"rm -rf tmp_probe"}`),
				Output:           "user denied command",
				Status:           "failed",
				ApprovalDecision: client.ApprovalDecisionDenied,
				Timestamp:        baseTS.Add(3 * time.Second),
				UpdatedAt:        baseTS.Add(3350 * time.Millisecond), // < 1s fast!
			},
		},
		Content: "Inspected access classification and approvals.",
		Done:    true,
	}
	populateMessageActivity(msg)

	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 700, MsgKey: "u-craft", Role: protocol.RoleUser, Content: "Verify craft metadata", Done: true},
		msg,
	}
	app.focusedMsgIdx = 1

	tt := ui.NewTester(app.View, 1380, 860)

	summaryTitle := formatActivitySummaryText(app.msgs(), resolveMessageActivity(msg), msg.WorkLogFiles)
	if err := tt.Click(summaryTitle); err != nil {
		t.Fatalf("expand activity summary panel: %v", err)
	}

	// 1. Semantic access classification dots present for read, write, and execute (6x6 circle).
	for _, wantAccess := range []string{"Read", "Write", "Execute"} {
		rect, ok := tt.Find(wantAccess)
		if !ok {
			t.Fatalf("expected access dot label %q; texts=%v", wantAccess, tt.Texts())
		}
		if rect.W != 6 || rect.H != 6 {
			t.Fatalf("expected 6x6 access dot for %q, got bounds=%+v", wantAccess, rect)
		}
	}

	// 2. Resolved approval decision chips render cleanly in en-US.
	for _, wantChip := range []string{"Allowed once", "Allowed session", "Denied"} {
		if !tt.HasText(wantChip) {
			t.Fatalf("expected en-US approval decision chip %q; texts=%v", wantChip, tt.Texts())
		}
	}

	// 3. <1s fast durations ("120ms", "350ms") are hidden when settled & detail drawer is collapsed,
	//    while >=1s duration ("1.5s") stays visible!
	if tt.HasText("120ms") {
		t.Fatalf("expected settled <1s duration '120ms' hidden while detail drawer collapsed; texts=%v", tt.Texts())
	}
	if tt.HasText("350ms") {
		t.Fatalf("expected settled <1s duration '350ms' hidden while detail drawer collapsed; texts=%v", tt.Texts())
	}
	if !tt.HasText("1.5s") {
		t.Fatalf("expected settled >=1s duration '1.5s' visible; texts=%v", tt.Texts())
	}

	// 4. Hovering a collapsed fast row reveals its duration, and leaving hides it again.
	if err := tt.Hover("read_file"); err != nil {
		t.Fatalf("hover read_file row: %v", err)
	}
	if !tt.HasText("120ms") {
		t.Fatalf("expected fast duration '120ms' revealed on row hover; texts=%v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	if tt.HasText("120ms") {
		t.Fatalf("expected fast duration '120ms' hidden after pointer leaves collapsed row; texts=%v", tt.Texts())
	}

	// 5. Expanding the fast row's detail drawer keeps its "120ms" duration visible even when unhovered.
	if err := tt.Click("read_file"); err != nil {
		t.Fatalf("expand read_file detail drawer: %v", err)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	if !tt.HasText("120ms") {
		t.Fatalf("expected fast duration '120ms' visible when detail drawer expanded; texts=%v", tt.Texts())
	}
	// Collapsing it again and moving pointer off the row hides "120ms".
	if err := tt.Click("read_file"); err != nil {
		t.Fatalf("collapse read_file detail drawer: %v", err)
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	if tt.HasText("120ms") {
		t.Fatalf("expected fast duration '120ms' hidden again after collapsing drawer and leaving hover; texts=%v", tt.Texts())
	}

	// 6. Switch to zh-CN: access dot labels and approval decision chips localize immediately.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()

	zh := locales.In("zh-CN")
	for _, wantAccess := range []string{zh.ToolAccessRead(), zh.ToolAccessWrite(), zh.ToolAccessExecute()} {
		rect, ok := tt.Find(wantAccess)
		if !ok || rect.W != 6 || rect.H != 6 {
			t.Fatalf("expected zh-CN 6x6 access dot %q; ok=%v rect=%+v texts=%v", wantAccess, ok, rect, tt.Texts())
		}
	}
	for _, wantChip := range []string{zh.ApprovalDecisionAllowedOnce(), zh.ApprovalDecisionAllowedSession(), zh.ApprovalDecisionDenied()} {
		if !tt.HasText(wantChip) {
			t.Fatalf("expected zh-CN approval decision chip %q; texts=%v", wantChip, tt.Texts())
		}
	}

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

func TestTimelineActivityTurnPendingAdoptionDetailHashExtraInputAndNonExpandableRow(t *testing.T) {
	// 1. P3: Subagent access label bilingual coverage.
	if got := activityAccessLabel(locales.In("en-US"), client.ActivityAccessSubagent); got != "Subagent" {
		t.Fatalf("en-US ToolAccessSubagent = %q, want %q", got, "Subagent")
	}
	if got := activityAccessLabel(locales.In("zh-CN"), client.ActivityAccessSubagent); got != "子代理" {
		t.Fatalf("zh-CN ToolAccessSubagent = %q, want %q", got, "子代理")
	}

	// 2. P2-6: hashActivityItemDetail distinguishes same-length content mutations.
	itA := client.ActivityItem{ID: "tc-1", Command: "echo aaa", Output: "111", Summary: "ok"}
	itB := client.ActivityItem{ID: "tc-1", Command: "echo bbb", Output: "111", Summary: "ok"}
	if hashActivityItemDetail(itA) == hashActivityItemDetail(itB) {
		t.Fatal("hashActivityItemDetail must detect same-length command mutation")
	}
	itC := client.ActivityItem{ID: "tc-1", Command: "echo aaa", Output: "222", Summary: "ok"}
	if hashActivityItemDetail(itA) == hashActivityItemDetail(itC) {
		t.Fatal("hashActivityItemDetail must detect same-length output mutation")
	}

	// 3. P2-7: activityInputHasExtraFields hides redundant command-only JSON, shows extra fields.
	if activityInputHasExtraFields("go test ./...", `{"command":"go test ./..."}`) {
		t.Fatal("command-only JSON input must not trigger redundant Input block")
	}
	if !activityInputHasExtraFields("go test ./...", `{"command":"go test ./...","timeout":30}`) {
		t.Fatal("JSON input with extra fields must render Input block alongside Command")
	}

	// 4. P1-5: turn-pending-* placeholder adoption in-place (*pm = *nm) rebinds subagent foldKey!
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	baseTS := time.Date(2026, 4, 2, 11, 0, 0, 0, time.UTC)

	pendingMsg := &timelineMessage{
		ID:      910,
		MsgKey:  "turn-pending-t-adopt",
		TurnID:  "t-adopt",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-adopt-sub",
				Seq:        1,
				TurnID:     "t-adopt",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input:      json.RawMessage(`{"Role":"Schema Auditor","Prompt":"Check schema invariants"}`),
				Output:     "Adopted colleague output visible",
				Status:     "done",
				Timestamp:  baseTS,
				UpdatedAt:  baseTS.Add(time.Second),
			},
		},
		Done: false,
	}
	populateMessageActivity(pendingMsg)

	th.Messages = []*timelineMessage{
		{ID: 909, MsgKey: "u-adopt", Role: protocol.RoleUser, Content: "Audit schema", Done: true},
		pendingMsg,
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1380, 860)
	if !tt.HasText("Schema Auditor") {
		t.Fatalf("expected pending subagent colleague card rendered; texts=%v", tt.Texts())
	}

	// Adopt placeholder in-place to final message key "msg-adopted-final".
	adopted := &timelineMessage{
		ID:        9999,
		MsgKey:    "msg-adopted-final",
		TurnID:    "t-adopt",
		Role:      protocol.RoleAssistant,
		Harness:   protocol.HarnessCodex,
		ToolCalls: pendingMsg.ToolCalls,
		Content:   "Schema audit complete.",
		Done:      true,
	}
	populateMessageActivity(adopted)
	nextMsgs := []*timelineMessage{th.Messages[0], adopted}
	reconcileTimelineMessages(th.Messages, nextMsgs)
	th.Messages = nextMsgs
	if th.Messages[1] != pendingMsg || th.Messages[1].MsgKey != "msg-adopted-final" {
		t.Fatalf("expected in-place Pass-3 adoption onto same pointer with new MsgKey, got ptr=%p key=%q",
			th.Messages[1], th.Messages[1].MsgKey)
	}
	app.notifyTimeline()
	tt.Frame()

	// Locate / expand via the NEW foldKey ("msg-adopted-final") must open the colleague ledger!
	newFoldKey := th.Messages[1].toolFoldKey()
	if newFoldKey != "msg-adopted-final" {
		t.Fatalf("expected updated foldKey 'msg-adopted-final', got %q", newFoldKey)
	}
	if app.activityItemExpanded == nil {
		app.activityItemExpanded = make(map[string]bool)
	}
	app.activityItemExpanded[activityDetailKey(newFoldKey, "tc-adopt-sub")] = true
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("Adopted colleague output visible") {
		t.Fatalf("subagent section still bound to stale foldKey after Pass-3 adoption! texts=%v", tt.Texts())
	}

	// 5. P3 & P2-7: Non-expandable activity row does NOT expose RoleButton;
	//    command row with extra JSON fields renders both Command and Input blocks.
	msg2 := &timelineMessage{
		ID:      920,
		MsgKey:  "msg-non-expandable",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-empty",
				Seq:        1,
				Name:       "ping_tool",
				Kind:       "other",
				Status:     "done",
				Timestamp:  baseTS,
			},
			{
				ToolCallID: "tc-extra-cmd",
				Seq:        2,
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"echo hi","timeout_ms":5000}`),
				Output:     "hi",
				Status:     "done",
				Timestamp:  baseTS,
			},
		},
		Content: "Done.",
		Done:    true,
	}
	populateMessageActivity(msg2)
	th.Messages = []*timelineMessage{
		{ID: 919, MsgKey: "u-ne", Role: protocol.RoleUser, Content: "Run", Done: true},
		msg2,
	}
	if app.toolsExpanded == nil {
		app.toolsExpanded = make(map[string]bool)
	}
	app.toolsExpanded[msg2.toolFoldKey()] = true
	app.activityItemExpanded[activityDetailKey(msg2.toolFoldKey(), "tc-extra-cmd")] = true
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()

	if !tt.HasText("ping_tool") {
		t.Fatalf("expected non-expandable ping_tool row rendered; texts=%v", tt.Texts())
	}
	if _, asBtn := tt.AccessByRole(ui.RoleButton, "ping_tool"); asBtn {
		t.Fatal("non-expandable activity row must NOT expose RoleButton")
	}
	if !tt.HasText("timeout_ms") {
		t.Fatalf("expected extra JSON field 'timeout_ms' rendered in Input block alongside Command; texts=%v", tt.Texts())
	}
}

func TestBorderlessActivityTextButtonAndBottomCollapseAcrossExpandedCards(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	baseTS := time.Date(2026, 12, 27, 7, 15, 0, 0, time.UTC)

	msg := &timelineMessage{
		ID:          950,
		MsgKey:      "msg-collapse-test",
		TurnID:      "turn-collapse",
		Role:        protocol.RoleAssistant,
		Harness:     protocol.HarnessCodex,
		ThoughtText: "Step 1: inspect architecture.\n\nStep 2: verify bottom collapse button.",
		ThoughtSec:  "1.8",
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-cmd-1",
				Seq:        1,
				TurnID:     "turn-collapse",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"echo ok"}`),
				Output:     "ok-output-body",
				Status:     "done",
				Timestamp:  baseTS,
				UpdatedAt:  baseTS.Add(1500 * time.Millisecond),
			},
			{
				ToolCallID: "tc-sub-1",
				Seq:        2,
				TurnID:     "turn-collapse",
				Name:       "invoke_subagent",
				Kind:       "subagent",
				Input:      json.RawMessage(`{"Role":"QA Helper","Prompt":"Verify collapse footer"}`),
				Output:     "Subagent handoff body text",
				Status:     "done",
				Timestamp:  baseTS.Add(2 * time.Second),
				UpdatedAt:  baseTS.Add(3 * time.Second),
			},
		},
		Content: "All checks completed.",
		Done:    true,
	}
	populateMessageActivity(msg)

	peerMsg := &timelineMessage{
		ID:     951,
		MsgKey: "peer-collapse-test",
		Role:   protocol.RoleSystem,
		PeerCard: &timelinePeerCard{
			MessageID:     "pm-951",
			Kind:          "report",
			FromSessionID: "sess-other",
			FromTitle:     "Peer Worker",
			FromHarness:   protocol.HarnessCodex,
			ToSessionID:   th.ID,
			ToTitle:       th.Title,
			Body:          "Detailed peer report body paragraph for collapse testing.",
			CreatedAt:     baseTS.Add(4 * time.Second),
		},
		Done: true,
	}

	th.Messages = []*timelineMessage{
		{ID: 949, MsgKey: "u-collapse", Role: protocol.RoleUser, Content: "Check cards", Done: true},
		msg,
		peerMsg,
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1380, 900)

	// 1. Borderless compact activity summary text button height matches assistantMetaRowH (22px).
	summaryTitle := formatActivitySummaryText(app.msgs(), resolveMessageActivity(msg), msg.WorkLogFiles)
	summaryRect, ok := tt.Find(summaryTitle)
	if !ok {
		t.Fatalf("expected activity summary text button %q; texts=%v", summaryTitle, tt.Texts())
	}
	if summaryRect.H > activitySummaryRowH {
		t.Fatalf("activity summary text button height = %.1f, want <= %.1f", summaryRect.H, activitySummaryRowH)
	}

	// 2. Expand Activity Summary -> click bottom Collapse button -> collapses cleanly.
	if err := tt.Click(summaryTitle); err != nil {
		t.Fatalf("expand activity summary: %v", err)
	}
	if !app.isToolsExpanded(msg) {
		t.Fatal("expected activity summary expanded")
	}
	if err := tt.Click("Collapse"); err != nil {
		t.Fatalf("click bottom Collapse button on activity summary: %v", err)
	}
	if app.isToolsExpanded(msg) {
		t.Fatal("expected bottom Collapse button to collapse activity summary")
	}

	// 3. Expand folded Subagent Colleague Ledger -> click bottom Collapse button -> collapses cleanly.
	if err := tt.Click("QA Helper"); err != nil {
		t.Fatalf("expand QA Helper colleague ledger: %v", err)
	}
	if !tt.HasText("Subagent handoff body text") {
		t.Fatalf("expected colleague ledger body visible; texts=%v", tt.Texts())
	}
	if err := tt.Click("Collapse"); err != nil {
		t.Fatalf("click bottom Collapse button on colleague ledger: %v", err)
	}
	if tt.HasText("Subagent handoff body text") {
		t.Fatal("expected bottom Collapse button to collapse colleague ledger")
	}

	// 4. Expand Thinking block -> click bottom Collapse button -> collapses cleanly.
	thoughtLabel := app.formatThoughtHeaderLabel(time.Now(), msg)
	if err := tt.Click(thoughtLabel); err != nil {
		t.Fatalf("expand thought body %q: %v", thoughtLabel, err)
	}
	if !msg.ThoughtOpen {
		t.Fatal("expected thought body open")
	}
	if err := tt.Click("Collapse"); err != nil {
		t.Fatalf("click bottom Collapse button on thought body: %v", err)
	}
	if msg.ThoughtOpen {
		t.Fatal("expected bottom Collapse button to collapse thought body")
	}

	// 5. Expand PeerCard -> switch to zh-CN -> click bottom "收起" button -> collapses cleanly.
	if app.peerCardExpanded == nil {
		app.peerCardExpanded = make(map[string]bool)
	}
	app.peerCardExpanded[peerMsg.peerFoldKey()] = true
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	if !app.isPeerCardExpanded(peerMsg) {
		t.Fatal("expected peer card expanded")
	}
	if err := tt.Click("收起"); err != nil {
		t.Fatalf("click zh-CN bottom 收起 button on peer card: %v", err)
	}
	if app.isPeerCardExpanded(peerMsg) {
		t.Fatal("expected bottom 收起 button to collapse peer card")
	}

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
