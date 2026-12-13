package gui

import (
	"encoding/json"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestActivityLoaderKindForCategoriesAndTools(t *testing.T) {
	cases := []struct {
		name     string
		cat      client.ActivityCategory
		kind     string
		toolName string
		want     activityLoaderKind
	}{
		{
			name:     "command-category",
			cat:      client.ActivityCategoryCommand,
			kind:     "execute",
			toolName: "bash",
			want:     activityLoaderCommand,
		},
		{
			name:     "command-unclassified",
			cat:      "",
			kind:     "command",
			toolName: "run_command",
			want:     activityLoaderCommand,
		},
		{
			name:     "scan-read",
			cat:      client.ActivityCategoryTool,
			kind:     "read",
			toolName: "read_file",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-view-file",
			cat:      client.ActivityCategoryTool,
			kind:     "tool",
			toolName: "view_file",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-search",
			cat:      client.ActivityCategoryTool,
			kind:     "search",
			toolName: "codebase_search",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-web-search",
			cat:      client.ActivityCategoryTool,
			kind:     "web_search",
			toolName: "web_search",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-fetch",
			cat:      client.ActivityCategoryTool,
			kind:     "fetch",
			toolName: "fetch_url",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-grep",
			cat:      client.ActivityCategoryTool,
			kind:     "grep",
			toolName: "grep_files",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-glob",
			cat:      client.ActivityCategoryTool,
			kind:     "",
			toolName: "glob",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-find",
			cat:      client.ActivityCategoryTool,
			kind:     "",
			toolName: "find_by_name",
			want:     activityLoaderScan,
		},
		{
			name:     "scan-list-and-ls",
			cat:      client.ActivityCategoryTool,
			kind:     "list",
			toolName: "ls",
			want:     activityLoaderScan,
		},
		{
			name:     "tool-mcp",
			cat:      client.ActivityCategoryTool,
			kind:     "mcp",
			toolName: "mcp_github_create_issue",
			want:     activityLoaderTool,
		},
		{
			name:     "tool-generic-no-substring-false-positive",
			cat:      client.ActivityCategoryTool,
			kind:     "tool",
			toolName: "thread_blacklist_sync",
			want:     activityLoaderTool,
		},
		{
			name:     "edit-category",
			cat:      client.ActivityCategoryEdit,
			kind:     "edit",
			toolName: "edit_file",
			want:     activityLoaderEdit,
		},
		{
			name:     "write-edit-category",
			cat:      client.ActivityCategoryEdit,
			kind:     "write",
			toolName: "write_file",
			want:     activityLoaderEdit,
		},
		{
			name:     "write-unclassified",
			cat:      "",
			kind:     "write",
			toolName: "write_file",
			want:     activityLoaderEdit,
		},
		{
			name:     "subagent-category",
			cat:      client.ActivityCategorySubagent,
			kind:     "subagent",
			toolName: "invoke_subagent",
			want:     activityLoaderSubagent,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := activityLoaderKindFor(tc.cat, tc.kind, tc.toolName); got != tc.want {
				t.Fatalf("activityLoaderKindFor(%q, %q, %q) = %v, want %v", tc.cat, tc.kind, tc.toolName, got, tc.want)
			}
		})
	}

	allKinds := []activityLoaderKind{
		activityLoaderCommand,
		activityLoaderScan,
		activityLoaderTool,
		activityLoaderEdit,
		activityLoaderSubagent,
		activityLoaderStreaming,
	}
	for _, spec := range BuiltinThemes() {
		for _, k := range allKinds {
			col := activityLoaderAccentColor(spec, k)
			if col.A == 0 {
				t.Fatalf("theme %q kind %v returned transparent accent color", spec.Name, k)
			}
		}
	}
}

func TestDominantActiveActivityItem(t *testing.T) {
	if _, ok := dominantActiveActivityItem(client.ActivitySummary{}); ok {
		t.Fatal("expected empty summary to return ok=false")
	}

	onlyDone := client.ActivitySummary{
		Items: []client.ActivityItem{
			{ID: "cmd-1", Category: client.ActivityCategoryCommand, Active: false},
			{ID: "sub-1", Category: client.ActivityCategorySubagent, Active: false},
		},
	}
	if _, ok := dominantActiveActivityItem(onlyDone); ok {
		t.Fatal("expected summary with no active items to return ok=false")
	}

	// Prefer latest active non-subagent even when an active subagent comes later.
	mixed := client.ActivitySummary{
		ActiveCount: 3,
		Items: []client.ActivityItem{
			{ID: "cmd-1", Category: client.ActivityCategoryCommand, Active: true},
			{ID: "edit-2", Category: client.ActivityCategoryEdit, Active: true},
			{ID: "sub-3", Category: client.ActivityCategorySubagent, Active: true},
		},
	}
	got, ok := dominantActiveActivityItem(mixed)
	if !ok || got.ID != "edit-2" {
		t.Fatalf("mixed active items: got (%q, %v), want (\"edit-2\", true)", got.ID, ok)
	}

	// Fall back to latest active subagent when only subagents are active.
	onlySubagents := client.ActivitySummary{
		ActiveCount: 2,
		Items: []client.ActivityItem{
			{ID: "cmd-done", Category: client.ActivityCategoryCommand, Active: false},
			{ID: "sub-1", Category: client.ActivityCategorySubagent, Active: true},
			{ID: "sub-2", Category: client.ActivityCategorySubagent, Active: true},
		},
	}
	got, ok = dominantActiveActivityItem(onlySubagents)
	if !ok || got.ID != "sub-2" {
		t.Fatalf("subagent-only active items: got (%q, %v), want (\"sub-2\", true)", got.ID, ok)
	}
}

func TestGentleEllipsisLoaderDeterministicAndLive(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	spec := BuiltinThemes()[0]

	// 1. Static/headless mode: no pending frames, pixel-identical across Advance, RoleStatus label without visible text.
	staticView := func() {
		ui.Box().Style(s.Width(120), s.Height(48), s.Background(spec.UI.Background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			renderGentleEllipsisLoader("gentle-static", spec.UI.TextMuted, "Sending…", false, false)
		})
	}
	ttStatic := ui.NewTesterWith(staticView, 120, 48, ui.TesterOptions{Now: baseNow})
	if ttStatic.FrameRequested() {
		t.Fatal("expected static gentle ellipsis loader to have FramePending() == false")
	}
	for _, a := range ttStatic.AccessAll() {
		if a.Role == ui.RoleText {
			t.Fatalf("expected gentle ellipsis loader to render dots only without visible RoleText; got %+v", a)
		}
	}
	acc, ok := ttStatic.AccessByRole(ui.RoleStatus, "Sending…")
	if !ok {
		t.Fatalf("expected RoleStatus 'Sending…' on gentle ellipsis loader; all=%+v", ttStatic.AccessAll())
	}
	if acc.Bounds.W != 22 || acc.Bounds.H != 12 {
		t.Fatalf("expected gentle ellipsis bounds 22x12, got %.1fx%.1f", acc.Bounds.W, acc.Bounds.H)
	}
	staticA := cloneRGBA(ttStatic.Image())
	ttStatic.Advance(500 * time.Millisecond)
	ttStatic.Frame()
	staticB := cloneRGBA(ttStatic.Image())
	if !imageRGBAEqual(staticA, staticB) {
		t.Fatal("expected static gentle ellipsis loader pixels to stay identical across Advance")
	}

	// 2. ReduceMotion mode: even if animate=true is passed, painter must stay deterministic with zero pending frames.
	rmView := func() {
		ui.Box().Style(s.Width(120), s.Height(48), s.Background(spec.UI.Background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			renderGentleEllipsisLoader("gentle-rm", spec.UI.TextMuted, "Sending…", true, true)
		})
	}
	ttRM := ui.NewTesterWith(rmView, 120, 48, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatal("expected ReduceMotion gentle ellipsis loader to have no pending frames or timers")
	}
	rmA := cloneRGBA(ttRM.Image())
	ttRM.Advance(500 * time.Millisecond)
	ttRM.Frame()
	rmB := cloneRGBA(ttRM.Image())
	if !imageRGBAEqual(rmA, rmB) {
		t.Fatal("expected ReduceMotion gentle ellipsis loader pixels to stay identical across Advance")
	}

	// 3. Live animated mode: schedules frames, progresses pixels across Advance, and settles idle once inactive.
	liveAnimate := ui.NewSignal(true)
	liveView := func() {
		ui.Box().Style(s.Width(120), s.Height(48), s.Background(spec.UI.Background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			renderGentleEllipsisLoader("gentle-live", spec.UI.TextMuted, "Sending…", liveAnimate, false)
		})
	}
	ttLive := ui.NewTesterWith(liveView, 120, 48, ui.TesterOptions{Now: baseNow})
	if !ttLive.FrameRequested() && ttLive.Timers() == 0 {
		t.Fatal("expected live gentle ellipsis loader to schedule animation frames")
	}
	liveA := cloneRGBA(ttLive.Image())
	ttLive.Advance(250 * time.Millisecond)
	liveB := cloneRGBA(ttLive.Image())
	if imageRGBAEqual(liveA, liveB) {
		t.Fatal("expected live gentle ellipsis loader pixels to progress across Advance")
	}
	liveAnimate.Set(false)
	ttLive.Frame()
	ttLive.Advance(250 * time.Millisecond)
	if ttLive.FrameRequested() || ttLive.Timers() > 0 {
		t.Fatal("expected gentle ellipsis loader to settle idle once animation stops")
	}
}

func TestStreamingCursorLoaderDeterministicAndLive(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	spec := BuiltinThemes()[0]
	strokeW := GlyphStrokeWeight(spec.Dark)
	accent := activityLoaderAccentColor(spec, activityLoaderStreaming)

	// Static & ReduceMotion determinism.
	for _, tc := range []struct {
		name         string
		animate      bool
		reduceMotion bool
	}{
		{name: "headless-static", animate: false, reduceMotion: false},
		{name: "reduce-motion", animate: true, reduceMotion: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := func() {
				ui.Box().Style(s.Width(64), s.Height(40), s.Background(spec.UI.Background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Box().Key("streaming-loader").Style(s.Width(14), s.Height(14)).Draw(func(p *ui.Painter, r ui.Rect) {
						drawActivityLoader(p, r, activityLoaderStreaming, accent, spec.UI.TextMuted, strokeW, tc.animate, tc.reduceMotion, false)
					})
				})
			}
			tt := ui.NewTesterWith(view, 64, 40, ui.TesterOptions{
				Now:          baseNow,
				ReduceMotion: tc.reduceMotion,
				Preferences:  ui.Preferences{ReduceMotion: tc.reduceMotion},
			})
			if tt.FrameRequested() || tt.Timers() > 0 {
				t.Fatalf("%s: expected no pending frames or timers", tc.name)
			}
			imgA := cloneRGBA(tt.Image())
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			imgB := cloneRGBA(tt.Image())
			if !imageRGBAEqual(imgA, imgB) {
				t.Fatalf("%s: expected static pixels across Advance", tc.name)
			}
		})
	}

	// Live animation & settle.
	active := ui.NewSignal(true)
	liveView := func() {
		ui.Box().Style(s.Width(64), s.Height(40), s.Background(spec.UI.Background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Box().Key("streaming-loader-live").Style(s.Width(14), s.Height(14)).Draw(func(p *ui.Painter, r ui.Rect) {
				drawActivityLoader(p, r, activityLoaderStreaming, accent, spec.UI.TextMuted, strokeW, active.Get(), false, false)
			})
		})
	}
	ttLive := ui.NewTesterWith(liveView, 64, 40, ui.TesterOptions{Now: baseNow})
	if !ttLive.FrameRequested() && ttLive.Timers() == 0 {
		t.Fatal("expected live streaming cursor loader to schedule frames")
	}
	liveA := cloneRGBA(ttLive.Image())
	ttLive.Advance(250 * time.Millisecond)
	liveB := cloneRGBA(ttLive.Image())
	if imageRGBAEqual(liveA, liveB) {
		t.Fatal("expected live streaming cursor loader pixels to progress across Advance")
	}
	active.Set(false)
	ttLive.Frame()
	ttLive.Advance(250 * time.Millisecond)
	if ttLive.FrameRequested() || ttLive.Timers() > 0 {
		t.Fatal("expected streaming cursor loader to settle idle once inactive")
	}
}

func makeAllFiveActiveActivityMessage(startedAt time.Time, active bool) *timelineMessage {
	status := "running"
	if !active {
		status = "done"
	}
	msg := &timelineMessage{
		ID:      820,
		MsgKey:  "msg-all-loaders",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		ToolCalls: []client.ToolCallState{
			{
				ToolCallID: "tc-cmd",
				Seq:        1,
				TurnID:     "t-loaders",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./pkg/..."}`),
				Status:     status,
				Timestamp:  startedAt,
			},
			{
				ToolCallID: "tc-scan",
				Seq:        2,
				TurnID:     "t-loaders",
				Name:       "read_file",
				Kind:       "read",
				Input:      json.RawMessage(`{"path":"apps/desktop/internal/gui/timeline_loaders.go"}`),
				Status:     status,
				Timestamp:  startedAt,
			},
			{
				ToolCallID: "tc-tool",
				Seq:        3,
				TurnID:     "t-loaders",
				Name:       "mcp_github_issue",
				Kind:       "mcp",
				Input:      json.RawMessage(`{"repo":"skein"}`),
				Status:     status,
				Timestamp:  startedAt,
			},
			{
				ToolCallID: "tc-edit",
				Seq:        4,
				TurnID:     "t-loaders",
				Name:       "edit_file",
				Kind:       "edit",
				Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline_activity.go", StartLine: 412}},
				Status:     status,
				Timestamp:  startedAt,
			},
		},
		WorkLogEntries: []protocol.WorkLogPayload{
			{
				EntryID: "wl-sub",
				TurnID:  "t-loaders",
				Kind:    "subagent",
				Title:   "Audit loader motion",
				Status:  status,
			},
		},
		Content: "Running diverse non-thinking loaders.",
		Done:    !active,
	}
	populateMessageActivity(msg)
	return msg
}

func TestTimelineActivityDiverseLoadersDeterministicHeadlessReduceMotionAndLive(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	startedAt := baseNow.Add(-1 * time.Second) // Past 250ms anti-flicker dwell.

	// 1. Headless mode: all 5 active activity loader kinds render deterministically (collapsed & expanded).
	t.Run("headless-deterministic-all-5-categories", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		th := app.activeThread()
		th.PendingApproval = nil
		th.Status = protocol.SessionRunning
		msg := makeAllFiveActiveActivityMessage(startedAt, true)
		th.Messages = []*timelineMessage{
			{ID: 819, MsgKey: "u-loaders", Role: protocol.RoleUser, Content: "Verify loaders", Done: true},
			msg,
		}
		app.focusedMsgIdx = 1

		tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
		// Settle initial inline-banner mount transition before asserting zero loader spin.
		tt.Advance(300 * time.Millisecond)
		if tt.FrameRequested() {
			t.Fatal("expected headless collapsed activity loaders to have FramePending() == false")
		}
		if !tt.HasText("5 running") || !tt.HasText("Running") || !tt.HasText("1 colleague") || !tt.HasText("Audit loader motion") || !tt.HasText("Working") {
			t.Fatalf("expected existing running/colleague labels preserved; texts=%v", tt.Texts())
		}
		if tt.HasText("🤖") {
			t.Fatalf("expected zero robot emoji in colleague card; texts=%v", tt.Texts())
		}
		colA := cloneRGBA(tt.Image())
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		colB := cloneRGBA(tt.Image())
		if !imageRGBAEqual(colA, colB) {
			t.Fatal("expected headless collapsed activity loaders to be pixel-identical across Advance")
		}

		// Expanded view also stays deterministic with subagent + regular category loaders.
		app.toolsExpanded[msg.toolFoldKey()] = true
		app.notifyTimeline()
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		if tt.FrameRequested() {
			t.Fatal("expected headless expanded activity loaders to have FramePending() == false")
		}
		if !tt.HasText("Audit loader motion") || !tt.HasText("Working") || !tt.HasText("running") {
			t.Fatalf("expected expanded colleague and running status labels preserved; texts=%v", tt.Texts())
		}
		if tt.HasText("🤖") {
			t.Fatalf("expected zero robot emoji in expanded colleague card; texts=%v", tt.Texts())
		}
		expA := cloneRGBA(tt.Image())
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		expB := cloneRGBA(tt.Image())
		if !imageRGBAEqual(expA, expB) {
			t.Fatal("expected headless expanded activity loaders to be pixel-identical across Advance")
		}
	})

	// 2. ReduceMotion mode (even with Headless: false): zero pending frames and pixel-identical snapshots.
	t.Run("reduce-motion-deterministic-all-5-categories", func(t *testing.T) {
		app := New(Options{Headless: false, InitialLocale: "en-US"})
		defer app.Close()

		th := app.activeThread()
		th.PendingApproval = nil
		th.Status = protocol.SessionRunning
		msg := makeAllFiveActiveActivityMessage(startedAt, true)
		th.Messages = []*timelineMessage{
			{ID: 829, MsgKey: "u-rm-loaders", Role: protocol.RoleUser, Content: "Verify ReduceMotion", Done: true},
			msg,
		}
		app.focusedMsgIdx = 1

		tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{
			Now:          baseNow,
			ReduceMotion: true,
			Preferences:  ui.Preferences{ReduceMotion: true},
		})
		tt.Advance(300 * time.Millisecond)
		if tt.FrameRequested() || tt.Timers() > 0 {
			t.Fatal("expected ReduceMotion collapsed activity loaders to have no pending frames or timers")
		}
		rmColA := cloneRGBA(tt.Image())
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		rmColB := cloneRGBA(tt.Image())
		if !imageRGBAEqual(rmColA, rmColB) {
			t.Fatal("expected ReduceMotion collapsed activity loaders to stay pixel-identical across Advance")
		}

		app.toolsExpanded[msg.toolFoldKey()] = true
		app.notifyTimeline()
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		if tt.FrameRequested() || tt.Timers() > 0 {
			t.Fatal("expected ReduceMotion expanded activity loaders to have no pending frames or timers")
		}
		rmExpA := cloneRGBA(tt.Image())
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		rmExpB := cloneRGBA(tt.Image())
		if !imageRGBAEqual(rmExpA, rmExpB) {
			t.Fatal("expected ReduceMotion expanded activity loaders to stay pixel-identical across Advance")
		}
	})

	// 3. Live desktop animation for each of the 5 active activity loader kinds individually,
	//    verifying continuous GPU frame progression while active and clean settlement once done.
	liveCases := []struct {
		name     string
		toolCall *client.ToolCallState
		workLog  *protocol.WorkLogPayload
	}{
		{
			name: "command-pulse",
			toolCall: &client.ToolCallState{
				ToolCallID: "tc-live-cmd",
				Seq:        1,
				TurnID:     "t-live",
				Name:       "bash",
				Kind:       "execute",
				Input:      json.RawMessage(`{"command":"go test ./..."}`),
				Status:     "running",
				Timestamp:  startedAt,
			},
		},
		{
			name: "scan-radar",
			toolCall: &client.ToolCallState{
				ToolCallID: "tc-live-scan",
				Seq:        1,
				TurnID:     "t-live",
				Name:       "grep_files",
				Kind:       "search",
				Input:      json.RawMessage(`{"query":"drawActivityLoader"}`),
				Status:     "running",
				Timestamp:  startedAt,
			},
		},
		{
			name: "tool-orbit",
			toolCall: &client.ToolCallState{
				ToolCallID: "tc-live-tool",
				Seq:        1,
				TurnID:     "t-live",
				Name:       "mcp_github_issue",
				Kind:       "mcp",
				Input:      json.RawMessage(`{"repo":"skein"}`),
				Status:     "running",
				Timestamp:  startedAt,
			},
		},
		{
			name: "edit-shimmer",
			toolCall: &client.ToolCallState{
				ToolCallID: "tc-live-edit",
				Seq:        1,
				TurnID:     "t-live",
				Name:       "edit_file",
				Kind:       "edit",
				Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline_loaders.go", StartLine: 10}},
				Status:     "running",
				Timestamp:  startedAt,
			},
		},
		{
			name: "subagent-relay",
			workLog: &protocol.WorkLogPayload{
				EntryID: "wl-live-sub",
				TurnID:  "t-live",
				Kind:    "subagent",
				Title:   "Explore loader visuals",
				Status:  "running",
			},
		},
	}

	for idx, lc := range liveCases {
		lc := lc
		t.Run("live-"+lc.name, func(t *testing.T) {
			app := New(Options{Headless: false, InitialLocale: "en-US"})
			defer app.Close()

			th := app.activeThread()
			th.PendingApproval = nil
			th.Status = protocol.SessionRunning

			msg := &timelineMessage{
				ID:      850 + idx,
				MsgKey:  "msg-live-" + lc.name,
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessOMP,
				Content: "Working on " + lc.name,
				Done:    false,
			}
			if lc.toolCall != nil {
				tcCopy := *lc.toolCall
				msg.ToolCalls = []client.ToolCallState{tcCopy}
			}
			if lc.workLog != nil {
				wlCopy := *lc.workLog
				msg.WorkLogEntries = []protocol.WorkLogPayload{wlCopy}
			}
			populateMessageActivity(msg)

			th.Messages = []*timelineMessage{
				{ID: 840 + idx, MsgKey: "u-live-" + lc.name, Role: protocol.RoleUser, Content: "Run " + lc.name, Done: true},
				msg,
			}
			app.focusedMsgIdx = 1

			tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
			// Let any initial mount transition settle first; loader must keep scheduling paced frames.
			tt.Advance(250 * time.Millisecond)
			if !tt.FrameRequested() && tt.Timers() == 0 {
				t.Fatalf("%s: expected live collapsed loader to keep scheduling frames", lc.name)
			}
			colA := cloneRGBA(tt.Image())
			tt.Advance(250 * time.Millisecond)
			colB := cloneRGBA(tt.Image())
			if imageRGBAEqual(colA, colB) {
				t.Fatalf("%s: expected live collapsed loader pixels to progress across Advance", lc.name)
			}

			// Expanded view must also animate cleanly.
			app.toolsExpanded[msg.toolFoldKey()] = true
			app.notifyTimeline()
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			if !tt.FrameRequested() && tt.Timers() == 0 {
				t.Fatalf("%s: expected live expanded loader to keep scheduling frames", lc.name)
			}
			expA := cloneRGBA(tt.Image())
			tt.Advance(250 * time.Millisecond)
			expB := cloneRGBA(tt.Image())
			if imageRGBAEqual(expA, expB) {
				t.Fatalf("%s: expected live expanded loader pixels to progress across Advance", lc.name)
			}

			// Once the activity completes, all animation settles completely idle.
			for i := range msg.ToolCalls {
				msg.ToolCalls[i].Status = "done"
			}
			for i := range msg.WorkLogEntries {
				msg.WorkLogEntries[i].Status = "done"
			}
			populateMessageActivity(msg)
			msg.Done = true
			th.Status = protocol.SessionIdle
			app.notifyTimeline()
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			if tt.FrameRequested() || tt.Timers() > 0 {
				t.Fatalf("%s: expected activity loader to settle completely idle once done", lc.name)
			}
		})
	}
}

func TestBootConnectingShowsLoaderOnlyWithoutVisibleDaemonText(t *testing.T) {
	baseNow := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		locale string
		label  string
	}{
		{locale: "en-US", label: "Connecting to local daemon…"},
		{locale: "zh-CN", label: "正在连接本机守护进程…"},
	} {
		t.Run("headless-"+tc.locale, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: tc.locale})
			defer app.Close()

			app.poolMu.Lock()
			app.bootConnecting = true
			app.poolMu.Unlock()
			app.projects = nil
			app.flatThreads = nil
			app.notifyShell()

			tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
			tt.Advance(300 * time.Millisecond)
			if tt.FrameRequested() || tt.Timers() > 0 {
				t.Fatalf("[%s] expected headless boot loader to have zero pending frames", tc.locale)
			}

			acc, ok := tt.AccessByRole(ui.RoleStatus, tc.label)
			if !ok {
				t.Fatalf("[%s] expected RoleStatus %q on boot loader; access=%+v", tc.locale, tc.label, tt.AccessAll())
			}
			if acc.Bounds.W != 28 || acc.Bounds.H != 28 {
				t.Fatalf("[%s] expected boot loader bounds 28x28, got %.1fx%.1f", tc.locale, acc.Bounds.W, acc.Bounds.H)
			}
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleText && (a.Name == tc.label || a.Value == tc.label) {
					t.Fatalf("[%s] boot state must not render visible daemon-connecting text node: %+v", tc.locale, a)
				}
			}

			imgA := cloneRGBA(tt.Image())
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			imgB := cloneRGBA(tt.Image())
			if !imageRGBAEqual(imgA, imgB) {
				t.Fatalf("[%s] expected headless boot loader pixels to stay identical across Advance", tc.locale)
			}

			// Clearing bootConnecting unmounts the loader and reveals empty landing state.
			app.poolMu.Lock()
			app.bootConnecting = false
			app.poolMu.Unlock()
			app.notifyShell()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleStatus, tc.label); ok {
				t.Fatalf("[%s] expected boot loader unmounted after bootConnecting=false", tc.locale)
			}
		})
	}

	t.Run("live-animates-and-settles", func(t *testing.T) {
		app := New(Options{Headless: false, InitialLocale: "zh-CN"})
		defer app.Close()

		app.poolMu.Lock()
		app.bootConnecting = true
		app.poolMu.Unlock()
		app.projects = nil
		app.flatThreads = nil
		app.notifyShell()

		tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
		tt.Advance(250 * time.Millisecond)
		if !tt.FrameRequested() && tt.Timers() == 0 {
			t.Fatal("expected live boot loader to schedule animation frames while connecting")
		}
		imgA := cloneRGBA(tt.Image())
		tt.Advance(250 * time.Millisecond)
		imgB := cloneRGBA(tt.Image())
		if imageRGBAEqual(imgA, imgB) {
			t.Fatal("expected live boot loader pixels to progress across Advance")
		}

		app.poolMu.Lock()
		app.bootConnecting = false
		app.poolMu.Unlock()
		app.notifyShell()
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
		if tt.FrameRequested() || tt.Timers() > 0 {
			t.Fatal("expected boot loader to settle completely idle after initialization completes")
		}
	})
}

func TestPendingDraftUserMessageHandoffAndIsolation(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// Not in-flight -> nil.
	if got := app.pendingDraftUserMessage(nil); got != nil {
		t.Fatalf("expected nil when sessionCreateInFlight=false, got %+v", got)
	}

	app.sessionCreateInFlight = true
	app.draftPendingPrompt = "Handoff check"
	app.draftPendingAttachments = []string{"@main.go"}
	app.draftPendingSessionID = ""

	// 1. Draft mode (th == nil) -> synthetic optimistic user message with attachments.
	dm := app.pendingDraftUserMessage(nil)
	if dm == nil || dm.ID != draftPendingMsgID || dm.Content != "Handoff check" || !dm.IsOptimistic || dm.Role != protocol.RoleUser {
		t.Fatalf("unexpected draft pending message: %+v", dm)
	}
	if len(dm.Attachments) != 1 || dm.Attachments[0] != "@main.go" {
		t.Fatalf("expected attachment chip @main.go, got %v", dm.Attachments)
	}

	// 2. Unrelated thread while CreateSession is in-flight -> must NOT leak draft prompt.
	other := &threadItem{ID: "sess-other"}
	if got := app.pendingDraftUserMessage(other); got != nil {
		t.Fatalf("expected nil for unrelated thread %q, got %+v", other.ID, got)
	}

	// 3. Handoff window: newly created thread activated with 0 messages before StartTurn registers optimistic item.
	created := &threadItem{ID: "sess-new"}
	app.draftPendingSessionID = "sess-new"
	handoff := app.pendingDraftUserMessage(created)
	if handoff == nil || handoff.ID != draftPendingMsgID || handoff.Content != "Handoff check" {
		t.Fatalf("expected synthetic draft message preserved during 0-message handoff window, got %+v", handoff)
	}
	if got := app.pendingDraftUserMessage(other); got != nil {
		t.Fatalf("expected nil for unrelated thread even after draftPendingSessionID set, got %+v", got)
	}

	// 4. Once real message (optimistic or confirmed) lands in th.Messages -> yields to real thread messages.
	created.Messages = []*timelineMessage{{ID: 123, Role: protocol.RoleUser, Content: "Handoff check", IsOptimistic: true}}
	if got := app.pendingDraftUserMessage(created); got != nil {
		t.Fatalf("expected nil once real message landed in created thread, got %+v", got)
	}

	// 5. Empty prompt (e.g. "+ New Thread" button without prompt) -> nil.
	app.draftPendingPrompt = "   "
	if got := app.pendingDraftUserMessage(nil); got != nil {
		t.Fatalf("expected nil for blank draftPendingPrompt, got %+v", got)
	}
}

func TestSidebarWorkingBadgeLoaderLiveAndReduceMotion(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 1. Real desktop mode (Headless: false): sidebar Working badge mounts animated GPU
	//    loader (no static "◌ Working" glyph), schedules frames while running, and
	//    settles idle as soon as the thread stops running.
	app := New(Options{Headless: false, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning
	th.Messages = nil // No timeline loaders; only sidebar working badge & dot animate.
	app.planSteps = nil
	app.notifySidebar()

	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if !tt.HasText("Working") || tt.HasText("◌ Working") {
		t.Fatalf("expected animated Working badge without static '◌ Working'; texts=%v", tt.Texts())
	}
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected sidebar working loader to schedule GPU animation frames in live mode")
	}
	imgA := cloneRGBA(tt.Image())
	tt.Advance(250 * time.Millisecond)
	imgB := cloneRGBA(tt.Image())
	if imageRGBAEqual(imgA, imgB) {
		t.Fatal("expected sidebar working loader pixels to progress across Advance")
	}

	// Stopping the thread settles animation completely idle.
	th.Status = protocol.SessionIdle
	app.notifySidebar()
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Fatalf("expected sidebar working loader to settle idle once SessionIdle; frameReq=%v timers=%d",
			tt.FrameRequested(), tt.Timers())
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
		t.Errorf("outside store writes: %v", sw)
	}

	// 2. ReduceMotion (even with Headless: false): zero frames scheduled and pixel-identical across Advance.
	appRM := New(Options{Headless: false, InitialLocale: "zh-CN"})
	defer appRM.Close()
	thRM := appRM.activeThread()
	thRM.PendingApproval = nil
	thRM.Status = protocol.SessionRunning
	thRM.Messages = nil
	appRM.planSteps = nil
	appRM.notifySidebar()

	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if !ttRM.HasText("运行中") || ttRM.HasText("◌ 运行中") {
		t.Fatalf("expected localized zh-CN animated badge '运行中' without static '◌ 运行中'; texts=%v", ttRM.Texts())
	}
	ttRM.Advance(300 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("expected 0 frames/timers for sidebar working loader under ReduceMotion; frameReq=%v timers=%d",
			ttRM.FrameRequested(), ttRM.Timers())
	}
	rmA := cloneRGBA(ttRM.Image())
	ttRM.Advance(400 * time.Millisecond)
	ttRM.Frame()
	if !imageRGBAEqual(rmA, ttRM.Image()) {
		t.Fatal("expected sidebar working loader pixels to stay static under ReduceMotion")
	}
}
