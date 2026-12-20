package client

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSummarizeActivityDeduplicatesMergesAndCategorizes(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	toolCalls := []ToolCallState{
		{
			ToolCallID: "call-cmd-1",
			Seq:        10,
			TurnID:     "turn-1",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"go test -count=1 ./apps/desktop/..."}`),
			Output:     "ok github.com/xinghe98/skein/apps/desktop/internal/gui 1.2s",
			Status:     "done",
			Timestamp:  t0,
			UpdatedAt:  t0.Add(1200 * time.Millisecond),
		},
		{
			ToolCallID: "call-read-1",
			Seq:        11,
			TurnID:     "turn-1",
			Name:       "read_file",
			Kind:       "read",
			Input:      json.RawMessage(`{"path":"apps/desktop/internal/gui/timeline.go"}`),
			Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline.go", StartLine: 100}},
			Status:     "done",
			Timestamp:  t0.Add(2 * time.Second),
			UpdatedAt:  t0.Add(2050 * time.Millisecond),
		},
		{
			ToolCallID: "call-edit-1",
			Seq:        12,
			TurnID:     "turn-1",
			Name:       "apply_patch",
			Kind:       "edit",
			Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/timeline.go", StartLine: 1060}},
			Additions:  24,
			Deletions:  8,
			Status:     "done",
			Timestamp:  t0.Add(3 * time.Second),
			UpdatedAt:  t0.Add(3100 * time.Millisecond),
		},
		{
			ToolCallID: "call-edit-2",
			Seq:        13,
			TurnID:     "turn-1",
			Name:       "edit_file",
			Kind:       "edit",
			// Same file edited a second time (with Windows separator) must deduplicate in EditedFileCount.
			Locations: []protocol.FileLocation{{Path: `apps\desktop\internal\gui\timeline.go`, StartLine: 1120}},
			Additions: 5,
			Deletions: 2,
			Status:    "done",
			Timestamp: t0.Add(4 * time.Second),
		},
		{
			ToolCallID: "call-cmd-running",
			Seq:        14,
			TurnID:     "turn-1",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"go vet ./..."}`),
			Status:     "running",
			Timestamp:  t0.Add(5 * time.Second),
		},
	}

	workLog := []protocol.WorkLogPayload{
		// Matches call-cmd-1 by EntryID == ToolCallID: must merge, NOT double-count.
		{
			EntryID: "call-cmd-1",
			TurnID:  "turn-1",
			Kind:    "command",
			Title:   "go test -count=1 ./apps/desktop/...",
			Summary: "/workspace/skein",
			Status:  "done",
		},
		// Matches call-edit-1 by EntryID == ToolCallID and adds second file path.
		{
			EntryID:   "call-edit-1",
			TurnID:    "turn-1",
			Kind:      "edit",
			Title:     "Updated timeline activity summary",
			FilePaths: []string{"apps/desktop/internal/gui/timeline.go", "apps/desktop/internal/gui/app.go"},
			Additions: 24,
			Deletions: 8,
			Status:    "done",
		},
		// Standalone subagent worklog entry.
		{
			EntryID: "sub-reviewer",
			TurnID:  "turn-1",
			Kind:    "subagent",
			Title:   "Code Reviewer",
			Status:  "done",
		},
	}

	got := SummarizeActivity(toolCalls, workLog)
	if got.TotalCount != 6 {
		t.Fatalf("TotalCount = %d, want 6 (5 deduplicated tool calls + 1 subagent); items=%+v", got.TotalCount, got.Items)
	}
	if got.CommandCount != 2 {
		t.Fatalf("CommandCount = %d, want 2", got.CommandCount)
	}
	if got.ToolCount != 1 {
		t.Fatalf("ToolCount = %d, want 1", got.ToolCount)
	}
	if got.EditedFileCount != 2 {
		t.Fatalf("EditedFileCount = %d, want 2 (unique timeline.go + app.go); edited=%v", got.EditedFileCount, got.EditedFiles)
	}
	if got.SubagentCount != 1 {
		t.Fatalf("SubagentCount = %d, want 1", got.SubagentCount)
	}
	if got.ActiveCount != 1 || got.ActiveCommandCount != 1 {
		t.Fatalf("ActiveCount=%d ActiveCommandCount=%d, want 1 and 1", got.ActiveCount, got.ActiveCommandCount)
	}

	// Merged command retains command string, cwd summary, output, and duration.
	cmdItem := got.Items[0]
	if cmdItem.Command != "go test -count=1 ./apps/desktop/..." ||
		cmdItem.Summary != "/workspace/skein" ||
		cmdItem.DurationMs != 1200 ||
		cmdItem.Output == "" {
		t.Fatalf("merged command item incomplete: %+v", cmdItem)
	}

	// Merged edit item prefers WorkLog title and preserves both deduplicated files.
	editItem := got.Items[2]
	if editItem.Title != "Updated timeline activity summary" || len(editItem.FilePaths) != 2 {
		t.Fatalf("merged edit item unexpected: %+v", editItem)
	}

	// ActiveItems and SubagentItems helpers return exact slices.
	if active := got.ActiveItems(); len(active) != 1 || active[0].ID != "call-cmd-running" {
		t.Fatalf("ActiveItems() = %+v, want [call-cmd-running]", active)
	}
	if subs := got.SubagentItems(); len(subs) != 1 || subs[0].Title != "Code Reviewer" {
		t.Fatalf("SubagentItems() = %+v, want [Code Reviewer]", subs)
	}
}

func TestProjectionStampsWorkLogTurnIDToolUpdatedAtAndActivitySummary(t *testing.T) {
	ps := newProjectionStore()
	t0 := time.Date(2026, 12, 6, 12, 10, 0, 0, time.UTC)

	ev1, _ := protocol.NewEventEnvelope(1, 1, "sess-act", "turn-a", t0, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "bash",
		Kind:       "execute",
		Input:      json.RawMessage(`{"command":"go vet ./..."}`),
		Status:     "running",
	})
	ev2, _ := protocol.NewEventEnvelope(2, 2, "sess-act", "turn-a", t0.Add(450*time.Millisecond), protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-1",
		Status:      "done",
		OutputDelta: "vet clean",
	})
	ev3, _ := protocol.NewEventEnvelope(3, 3, "sess-act", "turn-a", t0.Add(460*time.Millisecond), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "tc-1",
		Kind:    "command",
		Title:   "go vet ./...",
		Status:  "done",
	})

	ps.applyEvent("host-local", *ev1)
	ps.applyEvent("host-local", *ev2)
	ps.applyEvent("host-local", *ev3)

	snap := ps.snapshot(nil)
	tl := snap.Timelines["sess-act"]
	if tl == nil {
		t.Fatal("expected projected timeline for sess-act")
	}
	if len(tl.WorkLog) != 1 || tl.WorkLog[0].TurnID != "turn-a" {
		t.Fatalf("expected WorkLog[0].TurnID stamped from envelope, got %+v", tl.WorkLog)
	}
	if len(tl.ToolCalls) != 1 || !tl.ToolCalls[0].UpdatedAt.Equal(t0.Add(450*time.Millisecond)) {
		t.Fatalf("expected ToolCall UpdatedAt recorded, got %+v", tl.ToolCalls)
	}
	if tl.ActivitySummary == nil || tl.ActivitySummary.CommandCount != 1 || tl.ActivitySummary.TotalCount != 1 {
		t.Fatalf("expected deduplicated snapshot ActivitySummary with 1 command, got %+v", tl.ActivitySummary)
	}
	if tl.ActivitySummary.Items[0].DurationMs != 450 {
		t.Fatalf("expected DurationMs=450, got %d", tl.ActivitySummary.Items[0].DurationMs)
	}
}

func TestInlineActiveActivityPreview(t *testing.T) {
	// Empty or idle summaries yield no inline preview.
	if got := InlineActiveActivityPreview(ActivitySummary{}); got != "" {
		t.Fatalf("empty summary preview = %q, want empty", got)
	}
	idle := ActivitySummary{
		TotalCount: 1,
		Items: []ActivityItem{
			{ID: "done-1", Category: ActivityCategoryCommand, Command: "go test ./...", Status: "done", Active: false},
		},
	}
	if got := InlineActiveActivityPreview(idle); got != "" {
		t.Fatalf("idle summary preview = %q, want empty", got)
	}

	// Prefers latest active non-subagent, non-linked-followup item, collapses multiline
	// whitespace, and follows Command -> Title -> Name -> Kind precedence.
	mixed := ActivitySummary{
		TotalCount:  4,
		ActiveCount: 3,
		Items: []ActivityItem{
			{
				ID:       "tc-old",
				Category: ActivityCategoryTool,
				Title:    "read_file timeline.go",
				Status:   "running",
				Active:   true,
			},
			{
				ID:       "tc-cmd",
				Category: ActivityCategoryCommand,
				Command:  "go test\n\t./apps/desktop/...",
				Title:    "Run command",
				Status:   "running",
				Active:   true,
			},
			{
				ID:       "tc-fu",
				Category: ActivityCategoryTool,
				Name:     "send_message",
				Title:    "Follow up with subagent",
				Status:   "running",
				Active:   true,
				Collab: &SubagentCollab{
					Kind:         CollabKindFollowUp,
					LinkedItemID: "tc-sub",
				},
			},
			{
				ID:       "tc-sub",
				Category: ActivityCategorySubagent,
				Title:    "Code Auditor",
				Status:   "running",
				Active:   true,
			},
		},
	}
	if got := InlineActiveActivityPreview(mixed); got != "go test ./apps/desktop/..." {
		t.Fatalf("mixed inline preview = %q, want %q", got, "go test ./apps/desktop/...")
	}

	// Falls back to Title -> Name -> Kind when Command is empty.
	fallbackTitle := ActivitySummary{
		ActiveCount: 1,
		Items: []ActivityItem{
			{ID: "tc-read", Category: ActivityCategoryTool, Title: "read_file  main.go", Name: "read_file", Kind: "read", Active: true},
		},
	}
	if got := InlineActiveActivityPreview(fallbackTitle); got != "read_file main.go" {
		t.Fatalf("title fallback preview = %q, want %q", got, "read_file main.go")
	}

	fallbackName := ActivitySummary{
		ActiveCount: 1,
		Items: []ActivityItem{
			{ID: "tc-name", Category: ActivityCategoryTool, Name: "grep_search", Kind: "search", Active: true},
		},
	}
	if got := InlineActiveActivityPreview(fallbackName); got != "grep_search" {
		t.Fatalf("name fallback preview = %q, want %q", got, "grep_search")
	}

	fallbackKind := ActivitySummary{
		ActiveCount: 1,
		Items: []ActivityItem{
			{ID: "tc-kind", Category: ActivityCategoryTool, Kind: "search", Active: true},
		},
	}
	if got := InlineActiveActivityPreview(fallbackKind); got != "search" {
		t.Fatalf("kind fallback preview = %q, want %q", got, "search")
	}

	// Only subagents active -> returns empty (subagents render in colleague cards).
	onlySubagent := ActivitySummary{
		ActiveCount: 1,
		Items: []ActivityItem{
			{ID: "tc-sub-only", Category: ActivityCategorySubagent, Title: "Researcher", Active: true},
		},
	}
	if got := InlineActiveActivityPreview(onlySubagent); got != "" {
		t.Fatalf("subagent-only preview = %q, want empty", got)
	}
}

func TestClassifyActivityAccessKindAndFastDuration(t *testing.T) {
	cases := []struct {
		name     string
		kind     string
		toolName string
		category string
		want     string
	}{
		{name: "subagent kind", kind: "subagent", toolName: "delegate", category: "", want: ActivityAccessSubagent},
		{name: "subagent category", kind: "", toolName: "worker", category: string(ActivityCategorySubagent), want: ActivityAccessSubagent},
		{name: "execute kind", kind: "execute", toolName: "bash", category: string(ActivityCategoryCommand), want: ActivityAccessExecute},
		{name: "run_command name", kind: "", toolName: "run_command", category: string(ActivityCategoryTool), want: ActivityAccessExecute},
		{name: "terminal kind", kind: "terminal", toolName: "", category: "", want: ActivityAccessExecute},
		{name: "edit kind", kind: "edit", toolName: "apply_patch", category: string(ActivityCategoryEdit), want: ActivityAccessWrite},
		{name: "mkdir tool name", kind: "", toolName: "mkdir", category: string(ActivityCategoryTool), want: ActivityAccessWrite},
		{name: "rm tool name", kind: "", toolName: "rm", category: string(ActivityCategoryTool), want: ActivityAccessWrite},
		{name: "mv tool name", kind: "", toolName: "mv", category: string(ActivityCategoryTool), want: ActivityAccessWrite},
		{name: "rename tool name", kind: "", toolName: "rename", category: string(ActivityCategoryTool), want: ActivityAccessWrite},
		{name: "read tool", kind: "read", toolName: "read_file", category: string(ActivityCategoryTool), want: ActivityAccessRead},
		{name: "grep search", kind: "search", toolName: "grep", category: string(ActivityCategoryTool), want: ActivityAccessRead},
		{name: "glob tool", kind: "", toolName: "glob", category: "", want: ActivityAccessRead},
		{name: "mcp tool", kind: "mcp", toolName: "mcp:docs:lookup", category: "", want: ActivityAccessRead},
		{name: "fetch web", kind: "fetch", toolName: "web_search", category: "", want: ActivityAccessRead},
		{name: "default unknown non-mutating", kind: "", toolName: "custom_inspector", category: "", want: ActivityAccessRead},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyActivityAccessKind(tc.kind, tc.toolName, tc.category); got != tc.want {
				t.Fatalf("ClassifyActivityAccessKind(%q, %q, %q) = %q, want %q",
					tc.kind, tc.toolName, tc.category, got, tc.want)
			}
		})
	}

	if IsFastActivityDuration(-10) || IsFastActivityDuration(0) || IsFastActivityDuration(1000) || IsFastActivityDuration(1500) {
		t.Fatal("expected <=0 and >=1000ms not fast")
	}
	if !IsFastActivityDuration(1) || !IsFastActivityDuration(450) || !IsFastActivityDuration(999) {
		t.Fatal("expected 1..999ms to be fast")
	}
}

func TestSummarizeActivityPopulatesAccessKindAndPropagatesApprovalDecision(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)

	sum := SummarizeActivity(
		[]ToolCallState{
			{
				ToolCallID:       "tc-cmd",
				Seq:              1,
				TurnID:           "turn-1",
				Name:             "bash",
				Kind:             "execute",
				Input:            json.RawMessage(`{"command":"git status"}`),
				Status:           "done",
				ApprovalDecision: ApprovalDecisionAllowedOnce,
				Timestamp:        t0,
				UpdatedAt:        t0.Add(300 * time.Millisecond),
			},
			{
				ToolCallID:       "tc-edit",
				Seq:              2,
				TurnID:           "turn-1",
				Name:             "apply_patch",
				Kind:             "edit",
				Status:           "failed",
				ApprovalDecision: ApprovalDecisionDenied,
				Timestamp:        t0.Add(time.Second),
			},
			{
				ToolCallID: "tc-read",
				Seq:        3,
				TurnID:     "turn-1",
				Name:       "read_file",
				Kind:       "read",
				Status:     "done",
				Timestamp:  t0.Add(2 * time.Second),
			},
		},
		[]protocol.WorkLogPayload{
			// Merged with tc-cmd: must preserve ApprovalDecision and AccessKind="execute".
			{
				EntryID: "tc-cmd",
				TurnID:  "turn-1",
				Kind:    "command",
				Title:   "git status",
				Status:  "done",
			},
			// Standalone read worklog whose Title ends with "/edit" must NOT be misclassified as write!
			{
				EntryID: "wl-read-path",
				TurnID:  "turn-1",
				Kind:    "read",
				Title:   "pkg/foo/edit",
				Status:  "done",
			},
			// Standalone subagent worklog -> AccessKind="subagent".
			{
				EntryID: "wl-sub",
				TurnID:  "turn-1",
				Kind:    "subagent",
				Title:   "Auditor",
				Status:  "done",
			},
		},
	)

	byID := make(map[string]ActivityItem, len(sum.Items))
	for _, it := range sum.Items {
		byID[it.ID] = it
	}
	if byID["tc-cmd"].AccessKind != ActivityAccessExecute || byID["tc-cmd"].ApprovalDecision != ApprovalDecisionAllowedOnce {
		t.Fatalf("tc-cmd unexpected access/decision: %+v", byID["tc-cmd"])
	}
	if byID["tc-edit"].AccessKind != ActivityAccessWrite || byID["tc-edit"].ApprovalDecision != ApprovalDecisionDenied {
		t.Fatalf("tc-edit unexpected access/decision: %+v", byID["tc-edit"])
	}
	if byID["tc-read"].AccessKind != ActivityAccessRead || byID["tc-read"].ApprovalDecision != "" {
		t.Fatalf("tc-read unexpected access/decision: %+v", byID["tc-read"])
	}
	if byID["wl-read-path"].AccessKind != ActivityAccessRead {
		t.Fatalf("wl-read-path misclassified: %+v", byID["wl-read-path"])
	}
	if byID["wl-sub"].AccessKind != ActivityAccessSubagent {
		t.Fatalf("wl-sub unexpected access: %+v", byID["wl-sub"])
	}

	raw, err := json.Marshal(byID["tc-cmd"])
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if wire["access_kind"] != ActivityAccessExecute || wire["approval_decision"] != ApprovalDecisionAllowedOnce {
		t.Fatalf("unexpected JSON wire fields: %s", string(raw))
	}
}

func TestProjectionApprovalResolvedCorrelatesDecisionAndInvalidatesActivityCache(t *testing.T) {
	ps := newProjectionStore()
	t0 := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	const sid = "sess-appr-corr"

	apply := func(seq uint64, typ protocol.EventType, payload any) {
		t.Helper()
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, "turn-1", t0.Add(time.Duration(seq)*time.Second), typ, payload)
		if err != nil {
			t.Fatalf("NewEventEnvelope(%s): %v", typ, err)
		}
		ps.applyEvent("host-local", *ev)
	}

	// 1. Exact ToolCallID match -> approve_once => "allowed_once".
	apply(1, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-exact",
		Name:       "bash",
		Kind:       "execute",
		Input:      json.RawMessage(`{"command":"go test ./..."}`),
		Status:     "running",
	})
	apply(2, protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "ap-1",
		SessionID:  sid,
		TurnID:     "turn-1",
		ToolCallID: "tc-exact",
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
		CreatedAt:  t0.Add(2 * time.Second),
	})
	// Prime ActivitySummary cache before approval resolution.
	preSnap := ps.snapshot(nil)
	if preSnap.Timelines[sid].ActivitySummary.Items[0].ApprovalDecision != "" {
		t.Fatalf("expected empty decision before resolution, got %q", preSnap.Timelines[sid].ActivitySummary.Items[0].ApprovalDecision)
	}

	apply(3, protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "ap-1",
		SessionID:  sid,
		Decision:   protocol.DecisionApproveOnce,
		ResolvedAt: t0.Add(3 * time.Second),
	})

	// 2. Match by FilePath (no ToolCallID) -> approve_session => "allowed_session".
	apply(4, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-path",
		Name:       "write_file",
		Kind:       "edit",
		Input:      json.RawMessage(`{"file_path":"docs/notes.md"}`),
		Locations:  []protocol.FileLocation{{Path: "docs/notes.md"}},
		Status:     "running",
	})
	apply(5, protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "ap-2",
		SessionID:  sid,
		TurnID:     "turn-1",
		Kind:       protocol.ApprovalFileEdit,
		FilePath:   "docs\\notes.md",
		CreatedAt:  t0.Add(5 * time.Second),
	})
	apply(6, protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "ap-2",
		SessionID:  sid,
		Decision:   protocol.DecisionApproveSession,
		ResolvedAt: t0.Add(6 * time.Second),
	})

	// 3. Fallback to most recent active tool call when neither ToolCallID nor command/path matches -> deny => "denied".
	apply(7, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-fallback",
		Name:       "bash",
		Kind:       "execute",
		Input:      json.RawMessage(`{"command":"rm -rf /tmp/x"}`),
		Status:     "running",
	})
	apply(8, protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "ap-3",
		SessionID:  sid,
		TurnID:     "turn-1",
		Kind:       protocol.ApprovalCommand,
		CreatedAt:  t0.Add(8 * time.Second),
	})
	apply(9, protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "ap-3",
		SessionID:  sid,
		Decision:   protocol.DecisionDeny,
		ResolvedAt: t0.Add(9 * time.Second),
	})

	// 4. Question "answer" decision must NOT overwrite an existing tool call's ApprovalDecision.
	apply(10, protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "ap-q",
		SessionID:  sid,
		TurnID:     "turn-1",
		Kind:       protocol.ApprovalQuestion,
		CreatedAt:  t0.Add(10 * time.Second),
	})
	apply(11, protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "ap-q",
		SessionID:  sid,
		Decision:   protocol.DecisionAnswer,
		ResolvedAt: t0.Add(11 * time.Second),
	})

	snap := ps.snapshot(nil)
	tl := snap.Timelines[sid]
	if tl == nil || tl.ActivitySummary == nil || len(tl.ToolCalls) != 3 {
		t.Fatalf("unexpected timeline after approval resolutions: %+v", tl)
	}

	wantDecisions := map[string]string{
		"tc-exact":    ApprovalDecisionAllowedOnce,
		"tc-path":     ApprovalDecisionAllowedSession,
		"tc-fallback": ApprovalDecisionDenied,
	}
	for _, tc := range tl.ToolCalls {
		if got, want := tc.ApprovalDecision, wantDecisions[tc.ToolCallID]; got != want {
			t.Fatalf("ToolCall %q ApprovalDecision = %q, want %q", tc.ToolCallID, got, want)
		}
	}
	for _, it := range tl.ActivitySummary.Items {
		if got, want := it.ApprovalDecision, wantDecisions[it.ID]; got != want {
			t.Fatalf("ActivitySummary item %q ApprovalDecision = %q, want %q", it.ID, got, want)
		}
	}

	// Verify wire normalization aliases.
	if normalizeApprovalDecision("allow_once") != ApprovalDecisionAllowedOnce ||
		normalizeApprovalDecision("once") != ApprovalDecisionAllowedOnce ||
		normalizeApprovalDecision("allow_session") != ApprovalDecisionAllowedSession ||
		normalizeApprovalDecision("session") != ApprovalDecisionAllowedSession ||
		normalizeApprovalDecision("denied") != ApprovalDecisionDenied ||
		normalizeApprovalDecision("reject") != ApprovalDecisionDenied ||
		normalizeApprovalDecision(protocol.DecisionAnswer) != "" {
		t.Fatal("unexpected normalizeApprovalDecision alias mapping")
	}
}
