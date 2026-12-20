package client_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestBuildInterleavedTimeline_NilAndEmpty(t *testing.T) {
	items := client.BuildInterleavedTimeline(nil, protocol.HarnessCodex, nil, false)
	if items == nil || len(items) != 0 {
		t.Fatalf("expected non-nil empty slice for nil timeline, got %#v", items)
	}
	raw, err := json.Marshal(items)
	if err != nil || string(raw) != "[]" {
		t.Fatalf("expected [] JSON for nil timeline, got %q err=%v", string(raw), err)
	}

	empty := client.BuildInterleavedTimeline(&client.SessionTimeline{SessionID: "s-empty"}, protocol.HarnessCodex, nil, false)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice for empty timeline, got %#v", empty)
	}
}

func TestBuildInterleavedTimeline_MultiTurnInterleavingAndHarnessIdentity(t *testing.T) {
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	tl := &client.SessionTimeline{
		SessionID: "sess-multi",
		// Intentionally out of seq order to verify deterministic seq sorting.
		Messages: []client.TimelineMessage{
			{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: "Now refactor presenter", Timestamp: base.Add(4 * time.Second)},
			{ID: "a1", Seq: 3, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Investigated auth", Timestamp: base.Add(2 * time.Second)},
			{ID: "a2", Seq: 7, TurnID: "t2", Role: protocol.RoleAssistant, Content: "Refactored cleanly", Timestamp: base.Add(6 * time.Second)},
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Check auth", Timestamp: base},
			{ID: "sys1", Seq: 4, Role: protocol.RoleSystem, Content: "Switched harness to agy", Timestamp: base.Add(3 * time.Second)},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th2", Seq: 6, TurnID: "t2", Content: "Planning refactor", Completed: true, Timestamp: base.Add(5 * time.Second)},
			{ThoughtID: "th1", Seq: 2, TurnID: "t1", Content: "Checking files", Completed: true, Timestamp: base.Add(1 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc1", Seq: 2, TurnID: "t1", Name: "read_file", Kind: "read", Status: "done", Timestamp: base.Add(1 * time.Second)},
			{ToolCallID: "tc2", Seq: 6, TurnID: "t2", Name: "edit_file", Kind: "edit", Status: "done", Timestamp: base.Add(5 * time.Second)},
		},
		Optimistic: []client.OptimisticMessage{
			{ClientMsgID: "cmsg-1", SessionID: "sess-multi", Kind: client.OptimisticKindTurnStart, Text: "Follow up", CreatedAt: base.Add(7 * time.Second)},
		},
		LastError: &protocol.SessionErrorPayload{
			Error:       *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "boom", nil),
			Recoverable: true,
		},
	}
	diff := &protocol.DiffUpdatedPayload{
		WorktreeID: "wt-1",
		Files: []protocol.DiffFileStat{
			{Path: "internal/client/presenter.go", Status: "A", Additions: 120, Deletions: 0},
			{Path: "pkg/mobile/bridge.go", Status: "M", Additions: 25, Deletions: 4},
		},
	}

	items := client.BuildInterleavedTimeline(tl, protocol.HarnessOpenCode, diff, false)
	wantKinds := []client.TimelineRenderKind{
		client.TimelineKindUser,
		client.TimelineKindAssistantTurn,
		client.TimelineKindSystem,
		client.TimelineKindUser,
		client.TimelineKindAssistantTurn,
		client.TimelineKindOptimistic,
		client.TimelineKindSessionError,
	}
	if len(items) != len(wantKinds) {
		t.Fatalf("got %d items, want %d: %+v", len(items), len(wantKinds), items)
	}
	for i, wk := range wantKinds {
		if items[i].Kind != wk {
			t.Fatalf("item[%d].Kind = %q, want %q", i, items[i].Kind, wk)
		}
	}

	// Turn 1 assistant preserves codex harness, gets only t1 thought/tool, NO diff summary.
	asst1 := items[1]
	if asst1.TurnID != "t1" || asst1.Harness != protocol.HarnessCodex {
		t.Fatalf("asst1 turn/harness = %q/%q, want t1/codex", asst1.TurnID, asst1.Harness)
	}
	if len(asst1.Thoughts) != 1 || asst1.Thoughts[0].ThoughtID != "th1" {
		t.Fatalf("asst1 thoughts = %+v, want [th1]", asst1.Thoughts)
	}
	if len(asst1.ToolCalls) != 1 || asst1.ToolCalls[0].ToolCallID != "tc1" {
		t.Fatalf("asst1 tools = %+v, want [tc1]", asst1.ToolCalls)
	}
	if asst1.ShowDiffSummary || asst1.DiffFilesCount != 0 {
		t.Fatalf("asst1 should not carry diff summary: %+v", asst1)
	}

	// Turn 2 assistant preserves agy harness, gets only t2 thought/tool, AND carries diff summary.
	asst2 := items[4]
	if asst2.TurnID != "t2" || asst2.Harness != protocol.HarnessAntigravity {
		t.Fatalf("asst2 turn/harness = %q/%q, want t2/agy", asst2.TurnID, asst2.Harness)
	}
	if len(asst2.Thoughts) != 1 || asst2.Thoughts[0].ThoughtID != "th2" {
		t.Fatalf("asst2 thoughts = %+v, want [th2]", asst2.Thoughts)
	}
	if len(asst2.ToolCalls) != 1 || asst2.ToolCalls[0].ToolCallID != "tc2" {
		t.Fatalf("asst2 tools = %+v, want [tc2]", asst2.ToolCalls)
	}
	if !asst2.ShowDiffSummary || asst2.DiffFilesCount != 2 || asst2.DiffAdditions != 145 || asst2.DiffDeletions != 4 {
		t.Fatalf("asst2 diff summary mismatch: %+v", asst2)
	}

	if items[5].Optimistic == nil || items[5].Optimistic.ClientMsgID != "cmsg-1" {
		t.Fatalf("expected optimistic tail item, got %+v", items[5])
	}
	if items[6].SessionError == nil || items[6].SessionError.Error.ErrorCode != protocol.ErrInternal {
		t.Fatalf("expected session_error tail item, got %+v", items[6])
	}
}

func TestBuildInterleavedTimeline_Turn2SyntheticPlaceholderAndNoBackAttachment(t *testing.T) {
	base := time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC)

	// Sub-case A: Turn 2 user followed by thought + running tool, before assistant message.delta arrives.
	tl := &client.SessionTimeline{
		SessionID: "sess-t2",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Turn 1", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Done 1", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: "Turn 2", Timestamp: base.Add(2 * time.Second)},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th2", Seq: 4, TurnID: "t2", Content: "Thinking on turn 2...", Completed: false, Timestamp: base.Add(3 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc2", Seq: 5, TurnID: "t2", Name: "bash", Kind: "execute", Status: "running", Timestamp: base.Add(4 * time.Second)},
		},
	}

	items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, true)
	if len(items) != 4 {
		t.Fatalf("expected 4 items [u1, a1, u2, synth-a2], got %d: %+v", len(items), items)
	}
	if len(items[1].Thoughts) != 0 || len(items[1].ToolCalls) != 0 {
		t.Fatalf("turn 1 assistant must NOT receive turn 2 thoughts/tools: %+v", items[1])
	}
	synth := items[3]
	if synth.Kind != client.TimelineKindAssistantTurn || !synth.IsSyntheticPlaceholder || !synth.IsStreaming {
		t.Fatalf("expected synthetic streaming assistant_turn at index 3, got %+v", synth)
	}
	if synth.Message != nil {
		t.Fatalf("synthetic placeholder must have nil Message, got %+v", synth.Message)
	}
	if synth.TurnID != "t2" || synth.Harness != protocol.HarnessOMP {
		t.Fatalf("synthetic placeholder turn/harness = %q/%q, want t2/omp", synth.TurnID, synth.Harness)
	}
	if len(synth.Thoughts) != 1 || len(synth.ActiveToolCalls) != 1 {
		t.Fatalf("expected 1 thought and 1 active tool on synthetic placeholder, got %+v", synth)
	}

	// Sub-case B: Turn 2 user followed ONLY by WorkLog (no thought, no tool, no assistant yet).
	tlWorkLog := &client.SessionTimeline{
		SessionID: "sess-t2-wl",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Turn 1", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Done 1", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: "Turn 2 worklog", Timestamp: base.Add(2 * time.Second)},
		},
		WorkLog: []protocol.WorkLogPayload{
			{EntryID: "wl-sub", Kind: "subagent", Title: "Researcher", Status: "running"},
			{EntryID: "wl-edit", Kind: "edit", Title: "Updated presenter.go", Status: "done"},
		},
	}
	wlDiff := &protocol.DiffUpdatedPayload{
		Files: []protocol.DiffFileStat{{Path: "a.go", Additions: 7, Deletions: 2}},
	}
	wlItems := client.BuildInterleavedTimeline(tlWorkLog, protocol.HarnessCodex, wlDiff, true)
	if len(wlItems) != 4 {
		t.Fatalf("expected 4 items [u1, a1, u2, synth-wl], got %d", len(wlItems))
	}
	if len(wlItems[1].PinnedSubagents) != 0 || len(wlItems[1].RegularWorkLogs) != 0 {
		t.Fatalf("turn 1 assistant must NOT absorb turn 2 worklogs: %+v", wlItems[1])
	}
	wlSynth := wlItems[3]
	if !wlSynth.IsSyntheticPlaceholder || !wlSynth.IsStreaming || wlSynth.TurnID != "t2" || wlSynth.Harness != protocol.HarnessAntigravity {
		t.Fatalf("unexpected worklog synthetic placeholder: %+v", wlSynth)
	}
	if len(wlSynth.PinnedSubagents) != 1 || wlSynth.PinnedSubagents[0].EntryID != "wl-sub" {
		t.Fatalf("expected pinned subagent on turn 2 synthetic block, got %+v", wlSynth.PinnedSubagents)
	}
	if len(wlSynth.RegularWorkLogs) != 1 || wlSynth.RegularWorkLogs[0].EntryID != "wl-edit" {
		t.Fatalf("expected regular worklog on turn 2 synthetic block, got %+v", wlSynth.RegularWorkLogs)
	}
	if !wlSynth.ShowDiffSummary || wlSynth.DiffFilesCount != 1 || wlSynth.DiffAdditions != 7 || wlSynth.DiffDeletions != 2 {
		t.Fatalf("expected diff attached to latest synthetic block, got %+v", wlSynth)
	}

	// Sub-case C: Unanswered Turn 1 with thought gets flushed BEFORE Turn 2 user message.
	tlFlush := &client.SessionTimeline{
		SessionID: "sess-flush",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "First", Timestamp: base},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Content: "Second", Timestamp: base.Add(3 * time.Second)},
			{ID: "a2", Seq: 5, TurnID: "t2", Role: protocol.RoleAssistant, Content: "Answer 2", Timestamp: base.Add(4 * time.Second)},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th1", Seq: 2, TurnID: "t1", Content: "Cancelled thought", Completed: true, Timestamp: base.Add(time.Second)},
		},
		Turns: map[string]client.TurnSummary{
			"t1": {TurnID: "t1", StopReason: "cancelled", Completed: true},
		},
	}
	flushItems := client.BuildInterleavedTimeline(tlFlush, protocol.HarnessCodex, nil, true)
	if len(flushItems) != 4 {
		t.Fatalf("expected [u1, synth-t1, u2, a2], got %d: %+v", len(flushItems), flushItems)
	}
	if flushItems[1].Kind != client.TimelineKindAssistantTurn || flushItems[1].TurnID != "t1" || !flushItems[1].IsSyntheticPlaceholder || flushItems[1].IsStreaming {
		t.Fatalf("expected completed non-streaming flushed t1 placeholder at index 1, got %+v", flushItems[1])
	}
	if flushItems[2].Kind != client.TimelineKindUser || flushItems[2].TurnID != "t2" {
		t.Fatalf("expected u2 at index 2, got %+v", flushItems[2])
	}
}

func TestBuildInterleavedTimeline_SubagentPinningAndActiveToolSplitting(t *testing.T) {
	tl := &client.SessionTimeline{
		SessionID: "sess-split",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Run tools"},
			{ID: "a1", Seq: 10, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Working..."},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc-empty", Seq: 2, TurnID: "t1", Name: "t_empty", Status: ""},
			{ToolCallID: "tc-run", Seq: 3, TurnID: "t1", Name: "t_run", Status: "running"},
			{ToolCallID: "tc-pend", Seq: 4, TurnID: "t1", Name: "t_pend", Status: "PENDING"},
			{ToolCallID: "tc-prog", Seq: 5, TurnID: "t1", Name: "t_prog", Status: " in_progress "},
			{ToolCallID: "tc-done", Seq: 6, TurnID: "t1", Name: "t_done", Status: "done"},
			{ToolCallID: "tc-fail", Seq: 7, TurnID: "t1", Name: "t_fail", Status: "failed"},
		},
		WorkLog: []protocol.WorkLogPayload{
			{EntryID: "w1", Kind: "subagent", Title: "Sub A", Status: "running"},
			{EntryID: "w2", Kind: "edit", Title: "Edit B", Status: "done"},
			{EntryID: "w3", Kind: "SubAgent", Title: "Sub C", Status: "done"},
			{EntryID: "w4", Kind: "command", Title: "go test", Status: "done"},
		},
	}

	items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, false)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	asst := items[1]
	if len(asst.ToolCalls) != 6 {
		t.Fatalf("ToolCalls len = %d, want 6", len(asst.ToolCalls))
	}
	if len(asst.ActiveToolCalls) != 4 {
		t.Fatalf("ActiveToolCalls len = %d, want 4: %+v", len(asst.ActiveToolCalls), asst.ActiveToolCalls)
	}
	if len(asst.CompletedToolCalls) != 2 {
		t.Fatalf("CompletedToolCalls len = %d, want 2: %+v", len(asst.CompletedToolCalls), asst.CompletedToolCalls)
	}
	if len(asst.PinnedSubagents) != 2 {
		t.Fatalf("PinnedSubagents len = %d, want 2: %+v", len(asst.PinnedSubagents), asst.PinnedSubagents)
	}
	if len(asst.RegularWorkLogs) != 2 {
		t.Fatalf("RegularWorkLogs len = %d, want 2: %+v", len(asst.RegularWorkLogs), asst.RegularWorkLogs)
	}
	if !asst.IsStreaming {
		t.Fatal("expected IsStreaming=true when active tool calls exist")
	}
}

func TestBuildInterleavedTimeline_PeerMessageTwoPointerInterleaving(t *testing.T) {
	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	tl := &client.SessionTimeline{
		SessionID: "sess-peer",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 2, TurnID: "t1", Role: protocol.RoleUser, Content: "Start", Timestamp: base.Add(2 * time.Second)},
			{ID: "a1", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Mid", Timestamp: base.Add(4 * time.Second)},
			{ID: "u2", Seq: 6, TurnID: "t2", Role: protocol.RoleUser, Content: "Next", Timestamp: base.Add(6 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{
			{ID: "pm-after", DeliveredSeq: 8, Kind: protocol.PeerMsgInfo, Body: "After all", CreatedAt: base.Add(8 * time.Second)},
			{ID: "pm-before", DeliveredSeq: 1, Kind: protocol.PeerMsgAlert, Body: "Before u1", CreatedAt: base.Add(1 * time.Second)},
			{ID: "pm-mid", DeliveredSeq: 5, Kind: protocol.PeerMsgQuestion, Body: "Between a1 and u2", CreatedAt: base.Add(5 * time.Second)},
		},
	}

	items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, false)
	wantOrder := []string{"peer-pm-before", "u-u1-2", "a-a1-4", "peer-pm-mid", "u-u2-6", "peer-pm-after"}
	if len(items) != len(wantOrder) {
		t.Fatalf("got %d items, want %d", len(items), len(wantOrder))
	}
	for i, wantKey := range wantOrder {
		if items[i].Key != wantKey {
			t.Fatalf("items[%d].Key = %q, want %q", i, items[i].Key, wantKey)
		}
	}

	// Also verify DeliveredSeq fallback when timestamps are zero.
	tlSeqOnly := &client.SessionTimeline{
		SessionID: "sess-peer-seq",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 10, TurnID: "t1", Role: protocol.RoleUser, Content: "U1"},
			{ID: "a1", Seq: 30, TurnID: "t1", Role: protocol.RoleAssistant, Content: "A1"},
		},
		PeerMessages: []protocol.PeerMessage{
			{ID: "pm-20", DeliveredSeq: 20, Kind: protocol.PeerMsgInfo, Body: "Seq 20"},
		},
	}
	seqItems := client.BuildInterleavedTimeline(tlSeqOnly, protocol.HarnessCodex, nil, false)
	if len(seqItems) != 3 || seqItems[0].Kind != client.TimelineKindUser || seqItems[1].Kind != client.TimelineKindPeer || seqItems[2].Kind != client.TimelineKindAssistantTurn {
		t.Fatalf("unexpected seq-based peer interleaving: %+v", seqItems)
	}
}

func TestBuildAttentionBuckets_PriorityTriageAndSettledOverflow(t *testing.T) {
	base := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)

	// Empty snapshot produces non-nil empty slices.
	emptyBuckets := client.BuildAttentionBuckets(client.StateSnapshot{})
	if emptyBuckets.NeedsYou == nil || emptyBuckets.Working == nil || emptyBuckets.Ready == nil || emptyBuckets.Settled == nil {
		t.Fatalf("expected non-nil empty slices on empty snapshot, got %+v", emptyBuckets)
	}

	sessions := map[string]protocol.Session{
		"s-appr-git": {
			ID: "s-appr-git", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1",
			Title: "Force push release", Harness: protocol.HarnessCodex,
			Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
			SourceContext: &protocol.SessionSourceContext{Branch: "feat/pinned-source"},
			Additions:     42, Deletions: 9,
			UpdatedAt: base.Add(10 * time.Minute),
		},
		"s-appr-secret": {
			ID: "s-appr-secret", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1",
			Title: "Read env", Harness: protocol.HarnessAntigravity,
			Status:    protocol.SessionRunning, // Even if running, pending approval promotes to NeedsYou!
			UpdatedAt: base.Add(20 * time.Minute),
		},
		"s-err": {
			ID: "s-err", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1",
			Title: "Broken build", Harness: protocol.HarnessOpenCode,
			Status: protocol.SessionError, UpdatedAt: base.Add(30 * time.Minute),
		},
		"s-work-old": {
			ID: "s-work-old", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1",
			Title: "Older worker", Harness: protocol.HarnessCodex,
			Status: protocol.SessionRunning, UpdatedAt: base.Add(5 * time.Minute),
		},
		"s-work-new": {
			ID: "s-work-new", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1",
			Title: "Newer worker", Harness: protocol.HarnessOMP,
			Status: protocol.SessionRunning, UpdatedAt: base.Add(15 * time.Minute),
		},
	}

	// Add 15 idle/stopped sessions so 12 land in Ready and 3 overflow into Settled.
	for i := 1; i <= 15; i++ {
		id := fmt.Sprintf("s-idle-%02d", i)
		status := protocol.SessionIdle
		if i == 1 {
			status = protocol.SessionStopped
		}
		sessions[id] = protocol.Session{
			ID: id, HostID: "h1", ProjectID: "p1", WorktreeID: "wt1",
			Title:     fmt.Sprintf("Idle %d", i),
			Status:    status,
			UpdatedAt: base.Add(time.Duration(i) * time.Second),
		}
	}

	snap := client.StateSnapshot{
		Hosts: []client.HostState{
			{Host: protocol.HostInfo{ID: "h1", Name: "dev-box"}},
		},
		Projects: []protocol.Project{
			{ID: "p1", HostID: "h1", Name: "skein", RootPath: "/srv/skein", DefaultBranch: "main"},
		},
		Worktrees: map[string][]protocol.WorktreeInfo{
			"p1": {{ID: "wt1", ProjectID: "p1", Path: "/srv/skein-wt1", Branch: "wt/shared-branch"}},
		},
		Sessions: sessions,
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-appr-git": {
				{
					ApprovalID: "ap-1", SessionID: "s-appr-git", Kind: protocol.ApprovalCommand,
					Command: "git push --force origin main", CreatedAt: base.Add(10 * time.Minute),
				},
			},
			"s-appr-secret": {
				{
					ApprovalID: "ap-2", SessionID: "s-appr-secret", Kind: protocol.ApprovalFileEdit,
					FilePath: ".env.local", CreatedAt: base.Add(20 * time.Minute),
				},
				{
					ApprovalID: "ap-3", SessionID: "s-appr-secret", Kind: protocol.ApprovalCommand,
					Command: "echo hi", CreatedAt: base.Add(21 * time.Minute),
				},
			},
		},
		Timelines: map[string]*client.SessionTimeline{
			"s-err": {
				SessionID: "s-err",
				LastError: &protocol.SessionErrorPayload{
					Error: *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "harness crashed", nil),
				},
			},
		},
		PeerOverlaps: map[string][]protocol.FileOverlap{
			"p1": {
				{ProjectID: "p1", FilePath: "internal/client/presenter.go", SessionIDs: []string{"s-appr-git", "s-work-new"}},
				{ProjectID: "p1", FilePath: "pkg/mobile/bridge.go", SessionIDs: []string{"s-appr-git", "s-work-old"}},
			},
		},
		Diffs: map[string]protocol.DiffUpdatedPayload{
			"s-appr-secret": {
				Files: []protocol.DiffFileStat{{Path: ".env.local", Additions: 3, Deletions: 1}},
			},
		},
	}

	buckets := client.BuildAttentionBuckets(snap)

	// NeedsYou: 2 approvals (longest waiting first: s-appr-git at +10m before s-appr-secret at +20m) followed by 1 error.
	if len(buckets.NeedsYou) != 3 {
		t.Fatalf("NeedsYou len = %d, want 3: %+v", len(buckets.NeedsYou), buckets.NeedsYou)
	}
	if buckets.NeedsYou[0].SessionID != "s-appr-git" ||
		buckets.NeedsYou[0].ReasonKind != client.AttentionReasonApproval ||
		buckets.NeedsYou[0].RiskBoundary != string(protocol.BoundaryDestructiveGit) ||
		buckets.NeedsYou[0].ReasonSummary != "git push --force origin main" ||
		buckets.NeedsYou[0].SourceBranch != "feat/pinned-source" ||
		buckets.NeedsYou[0].ProjectName != "skein" ||
		buckets.NeedsYou[0].OverlapCount != 2 ||
		buckets.NeedsYou[0].Additions != 42 || buckets.NeedsYou[0].Deletions != 9 ||
		buckets.NeedsYou[0].WaitingSince == nil || !buckets.NeedsYou[0].WaitingSince.Equal(base.Add(10*time.Minute)) {
		t.Fatalf("unexpected NeedsYou[0]: %+v", buckets.NeedsYou[0])
	}
	if buckets.NeedsYou[1].SessionID != "s-appr-secret" ||
		buckets.NeedsYou[1].ReasonKind != client.AttentionReasonApproval ||
		buckets.NeedsYou[1].RiskBoundary != string(protocol.BoundarySecrets) ||
		buckets.NeedsYou[1].ReasonSummary != ".env.local" ||
		buckets.NeedsYou[1].UnreadApprovals != 2 ||
		buckets.NeedsYou[1].Additions != 3 || buckets.NeedsYou[1].Deletions != 1 ||
		buckets.NeedsYou[1].WaitingSince == nil || !buckets.NeedsYou[1].WaitingSince.Equal(base.Add(20*time.Minute)) {
		t.Fatalf("unexpected NeedsYou[1]: %+v", buckets.NeedsYou[1])
	}
	if buckets.NeedsYou[2].SessionID != "s-err" ||
		buckets.NeedsYou[2].ReasonKind != client.AttentionReasonError ||
		buckets.NeedsYou[2].ReasonSummary != "harness crashed" ||
		buckets.NeedsYou[2].SourceBranch != "wt/shared-branch" ||
		buckets.NeedsYou[2].WaitingSince == nil || !buckets.NeedsYou[2].WaitingSince.Equal(base.Add(30*time.Minute)) {
		t.Fatalf("unexpected NeedsYou[2]: %+v", buckets.NeedsYou[2])
	}

	// Working: 2 running sessions, longest running first (s-work-old at +5m before s-work-new at +15m).
	if len(buckets.Working) != 2 || buckets.Working[0].SessionID != "s-work-old" || buckets.Working[1].SessionID != "s-work-new" {
		t.Fatalf("unexpected Working bucket: %+v", buckets.Working)
	}
	if buckets.Working[0].WorkingSince == nil || !buckets.Working[0].WorkingSince.Equal(base.Add(5*time.Minute)) ||
		buckets.Working[1].WorkingSince == nil || !buckets.Working[1].WorkingSince.Equal(base.Add(15*time.Minute)) {
		t.Fatalf("unexpected WorkingSince timestamps: %+v", buckets.Working)
	}

	// Ready (12) + Settled (3) split.
	if len(buckets.Ready) != 12 || len(buckets.Settled) != 3 {
		t.Fatalf("Ready/Settled = %d/%d, want 12/3", len(buckets.Ready), len(buckets.Settled))
	}
	if buckets.Ready[0].SessionID != "s-idle-15" || buckets.Ready[11].SessionID != "s-idle-04" {
		t.Fatalf("unexpected Ready ordering: first=%q last=%q", buckets.Ready[0].SessionID, buckets.Ready[11].SessionID)
	}
	if buckets.Settled[0].SessionID != "s-idle-03" || buckets.Settled[2].SessionID != "s-idle-01" {
		t.Fatalf("unexpected Settled ordering: first=%q last=%q", buckets.Settled[0].SessionID, buckets.Settled[2].SessionID)
	}
}

func TestValidateLinearMerge(t *testing.T) {
	// Squash empty -> error_code="empty"
	rEmpty := client.ValidateLinearMerge("squash", "   \t ", "Skein App!", "Add Presenter Layer")
	if rEmpty.Valid || rEmpty.ErrorCode != client.MergeErrEmpty || rEmpty.DefaultTitle != "feat(skein-app): Add Presenter Layer" {
		t.Fatalf("unexpected empty squash result: %+v", rEmpty)
	}

	// Squash bare merge branch (case-insensitive) -> error_code="bare_merge_title"
	for _, bad := range []string{"Merge branch 'feat/kmp'", "  merge branch main", "MERGE BRANCH 'x' into main"} {
		res := client.ValidateLinearMerge("SQUASH", bad, "skein", "Fix")
		if res.Valid || res.ErrorCode != client.MergeErrBareMergeTitle {
			t.Fatalf("expected bare_merge_title for %q, got %+v", bad, res)
		}
	}

	// Squash valid semantic title
	rValid := client.ValidateLinearMerge("squash", "feat(client): add presenter", "skein", "Presenter")
	if !rValid.Valid || rValid.ErrorCode != "" {
		t.Fatalf("expected valid squash commit, got %+v", rValid)
	}

	// Rebase + FF allows empty or arbitrary commit message
	rRebase := client.ValidateLinearMerge("rebase_ff", "Merge branch 'ignored'", "", "\n\n  First real line\nSecond line")
	if !rRebase.Valid || rRebase.ErrorCode != "" || rRebase.DefaultTitle != "feat(workspace): First real line" {
		t.Fatalf("unexpected rebase_ff result: %+v", rRebase)
	}

	// Long CJK summary truncates safely at 72 runes without corrupting UTF-8.
	longCJK := strings.Repeat("共享层实现", 20) // 100 runes
	rCJK := client.ValidateLinearMerge("squash", "feat(kmp): ok", "///", longCJK)
	if !utf8.ValidString(rCJK.DefaultTitle) {
		t.Fatalf("DefaultTitle is not valid UTF-8: %q", rCJK.DefaultTitle)
	}
	prefix := "feat(workspace): "
	if !strings.HasPrefix(rCJK.DefaultTitle, prefix) {
		t.Fatalf("expected prefix %q in %q", prefix, rCJK.DefaultTitle)
	}
	summaryRunes := utf8.RuneCountInString(strings.TrimPrefix(rCJK.DefaultTitle, prefix))
	if summaryRunes != 72 {
		t.Fatalf("summary rune count = %d, want 72", summaryRunes)
	}

	// Blank sessionTitle falls back to "update changes".
	rFallback := client.ValidateLinearMerge("squash", "fix: ok", "api.v2", "   ")
	if rFallback.DefaultTitle != "feat(api.v2): update changes" {
		t.Fatalf("DefaultTitle = %q, want %q", rFallback.DefaultTitle, "feat(api.v2): update changes")
	}
}

func TestRankWorktreeFiles(t *testing.T) {
	files := []string{
		"internal/client/presenter.go",      // exact basename for "presenter.go" (100)
		"internal/client/presenter_test.go", // basename prefix for "presenter" (80)
		"pkg/mobile/my_presenter_ext.go",    // basename contains "presenter" (60)
		"docs/presenter/readme.md",          // path contains "presenter" (40)
		"a/p_r_e_s_e_n_t_e_r.txt",           // subsequence for "presenter" (20)
		"unrelated/foo.go",                  // no match
	}
	modified := []string{
		"a\\p_r_e_s_e_n_t_e_r.txt", // modified Windows path (deduped with files, floats to top!)
	}

	ranked := client.RankWorktreeFiles(files, modified, "presenter", 10)
	if len(ranked) != 5 {
		t.Fatalf("expected 5 matched files, got %d: %+v", len(ranked), ranked)
	}
	// Modified subsequence floats to index 0 ahead of unmodified basename prefix (80).
	if !ranked[0].Modified || ranked[0].Score != 20 {
		t.Fatalf("expected modified file first with score 20, got %+v", ranked[0])
	}
	// Remaining unmodified files sorted strictly by score: 80, 80, 60, 40.
	wantPaths := []string{
		"internal/client/presenter.go",      // 80 (prefix "presenter")
		"internal/client/presenter_test.go", // 80 (prefix "presenter")
		"pkg/mobile/my_presenter_ext.go",    // 60 (basename contains)
		"docs/presenter/readme.md",          // 40 (path contains)
	}
	wantScores := []int{80, 80, 60, 40}
	for i, wp := range wantPaths {
		got := ranked[i+1]
		if got.Path != wp || got.Score != wantScores[i] || got.Modified {
			t.Fatalf("ranked[%d] = %+v, want path=%q score=%d modified=false", i+1, got, wp, wantScores[i])
		}
	}

	// Exact basename match gets score 100 and sorts ahead of subsequence matches (score 20).
	exact := client.RankWorktreeFiles(files, nil, "presenter.go", 10)
	if len(exact) != 3 || exact[0].Path != "internal/client/presenter.go" || exact[0].Score != 100 || exact[1].Score != 20 || exact[2].Score != 20 {
		t.Fatalf("expected exact basename score 100 ahead of two score-20 subsequences, got %+v", exact)
	}

	// Empty query returns all with score 10, modified first, respecting limit.
	emptyQ := client.RankWorktreeFiles(files, []string{"unrelated/foo.go"}, "", 2)
	if len(emptyQ) != 2 || emptyQ[0].Path != "unrelated/foo.go" || !emptyQ[0].Modified || emptyQ[0].Score != 10 {
		t.Fatalf("unexpected empty query result: %+v", emptyQ)
	}
}

func TestWindowPlanSteps(t *testing.T) {
	if empty := client.WindowPlanSteps(nil, 0, 0); empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	makeSteps := func(statuses ...string) []protocol.PlanStep {
		out := make([]protocol.PlanStep, len(statuses))
		for i, st := range statuses {
			out[i] = protocol.PlanStep{ID: fmt.Sprintf("st-%d", i), Title: fmt.Sprintf("Step %d", i), Status: st}
		}
		return out
	}

	// 6 steps <= default maxUnwindowed (6): return all 6.
	six := makeSteps("done", "done", "in_progress", "pending", "pending", "pending")
	if got := client.WindowPlanSteps(six, 0, 0); len(got) != 6 {
		t.Fatalf("expected all 6 steps unwindowed, got %d", len(got))
	}

	// 8 steps with in_progress in the middle (index 4) -> window [3, 4, 5].
	mid := makeSteps("done", "done", "done", "done", "in_progress", "pending", "pending", "pending")
	gotMid := client.WindowPlanSteps(mid, 0, 0)
	if len(gotMid) != 3 || gotMid[0].ID != "st-3" || gotMid[1].ID != "st-4" || gotMid[2].ID != "st-5" {
		t.Fatalf("unexpected mid window: %+v", gotMid)
	}

	// 8 steps with in_progress at start (index 0) -> clamped [0, 1, 2].
	start := makeSteps("in_progress", "pending", "pending", "pending", "pending", "pending", "pending", "pending")
	gotStart := client.WindowPlanSteps(start, 6, 3)
	if len(gotStart) != 3 || gotStart[0].ID != "st-0" || gotStart[2].ID != "st-2" {
		t.Fatalf("unexpected start window: %+v", gotStart)
	}

	// 8 steps with no in_progress -> centered on first pending (index 2) -> [1, 2, 3].
	pend := makeSteps("done", "done", "pending", "pending", "pending", "pending", "pending", "pending")
	gotPend := client.WindowPlanSteps(pend, 6, 3)
	if len(gotPend) != 3 || gotPend[0].ID != "st-1" || gotPend[1].ID != "st-2" || gotPend[2].ID != "st-3" {
		t.Fatalf("unexpected pending window: %+v", gotPend)
	}

	// 8 steps all done -> anchored at last step -> [5, 6, 7].
	allDone := makeSteps("done", "done", "done", "done", "done", "done", "done", "done")
	gotDone := client.WindowPlanSteps(allDone, 6, 3)
	if len(gotDone) != 3 || gotDone[0].ID != "st-5" || gotDone[2].ID != "st-7" {
		t.Fatalf("unexpected all-done window: %+v", gotDone)
	}
}

func TestComputeLiveActivityState(t *testing.T) {
	base := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)

	// 1. Empty snapshot -> inactive idle.
	empty := client.ComputeLiveActivityState(client.StateSnapshot{})
	if empty.Active || empty.Status != client.LiveStatusIdle || empty.RunningSessionCount != 0 || empty.PendingApprovalCount != 0 {
		t.Fatalf("unexpected empty live activity: %+v", empty)
	}

	// 2. Error-only snapshot -> inactive error.
	errSnap := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "mac-studio"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-err": {
				ID: "s-err", HostID: "h1", ProjectID: "p1", Title: "Failed migration",
				Harness: protocol.HarnessCodex, Status: protocol.SessionError, UpdatedAt: base,
			},
		},
	}
	errLive := client.ComputeLiveActivityState(errSnap)
	if errLive.Active || errLive.Status != client.LiveStatusError || errLive.SessionID != "s-err" || errLive.HostName != "mac-studio" {
		t.Fatalf("unexpected error live activity: %+v", errLive)
	}

	// 3. Running sessions only -> active=true, picks newest UpdatedAt, computes plan & active tool.
	runSnap := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "linux-gpu"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-run-old": {
				ID: "s-run-old", HostID: "h1", ProjectID: "p1", Title: "Old runner",
				Harness: protocol.HarnessOpenCode, Status: protocol.SessionRunning, UpdatedAt: base,
			},
			"s-run-new": {
				ID: "s-run-new", HostID: "h1", ProjectID: "p1", Title: "Build KMP Presenter",
				Harness: protocol.HarnessAntigravity, Status: protocol.SessionRunning, UpdatedAt: base.Add(2 * time.Minute),
			},
		},
		Timelines: map[string]*client.SessionTimeline{
			"s-run-new": {
				SessionID: "s-run-new",
				ToolCalls: []client.ToolCallState{
					{ToolCallID: "tc1", Name: "read_file", Status: "done"},
					{ToolCallID: "tc2", Name: "go_test", Status: "running"},
				},
			},
		},
		Plans: map[string][]protocol.PlanStep{
			"s-run-new": {
				{ID: "1", Title: "Write presenter", Status: "done"},
				{ID: "2", Title: "Wire mobile bridge", Status: "in_progress"},
				{ID: "3", Title: "Run race tests", Status: "pending"},
			},
		},
	}
	runLive := client.ComputeLiveActivityState(runSnap)
	if !runLive.Active || runLive.Status != client.LiveStatusRunning || runLive.SessionID != "s-run-new" {
		t.Fatalf("unexpected running live activity: %+v", runLive)
	}
	if runLive.HostName != "linux-gpu" || runLive.ProjectName != "skein" || runLive.Harness != protocol.HarnessAntigravity {
		t.Fatalf("unexpected host/project/harness: %+v", runLive)
	}
	if runLive.ActiveTool != "go_test" || runLive.PlanDone != 1 || runLive.PlanTotal != 3 || runLive.PlanCurrentStep != "Wire mobile bridge" {
		t.Fatalf("unexpected tool/plan fields: %+v", runLive)
	}
	if runLive.RunningSessionCount != 2 || runLive.PendingApprovalCount != 0 || runLive.UpdatedAtUnixMs != base.Add(2*time.Minute).UnixMilli() {
		t.Fatalf("unexpected counters/timestamp: %+v", runLive)
	}

	// 4. Waiting-approval session beats a NEWER running session; classifies risk boundary.
	mixedSnap := runSnap
	mixedSnap.Sessions = map[string]protocol.Session{
		"s-run-new": runSnap.Sessions["s-run-new"], // base + 2m
		"s-wait-1": {
			ID: "s-wait-1", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1", Title: "Deploy prod",
			Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
			UpdatedAt: base.Add(30 * time.Second), // Older than s-run-new, yet higher priority!
		},
		"s-wait-2": {
			ID: "s-wait-2", HostID: "h1", ProjectID: "p1", WorktreeID: "wt1", Title: "Clean workspace",
			Harness: protocol.HarnessOMP, Status: protocol.SessionWaitingApproval, UnreadApprovals: 2,
			UpdatedAt: base.Add(90 * time.Second), // Newer waiting session beats s-wait-1!
		},
	}
	mixedSnap.Worktrees = map[string][]protocol.WorktreeInfo{
		"p1": {{ID: "wt1", ProjectID: "p1", Path: "/srv/skein-wt1"}},
	}
	mixedSnap.Approvals = map[string][]protocol.ApprovalRequest{
		"s-wait-1": {
			{ApprovalID: "ap-1", SessionID: "s-wait-1", Kind: protocol.ApprovalNetwork, Command: "curl https://example.com", CreatedAt: base.Add(30 * time.Second)},
		},
		"s-wait-2": {
			{ApprovalID: "ap-2", SessionID: "s-wait-2", Kind: protocol.ApprovalCommand, Command: "git reset --hard HEAD~1", CreatedAt: base.Add(90 * time.Second)},
			{ApprovalID: "ap-3", SessionID: "s-wait-2", Kind: protocol.ApprovalFileEdit, FilePath: "README.md", CreatedAt: base.Add(95 * time.Second)},
		},
	}

	waitLive := client.ComputeLiveActivityState(mixedSnap)
	if !waitLive.Active || waitLive.Status != client.LiveStatusWaitingApproval || waitLive.SessionID != "s-wait-2" {
		t.Fatalf("expected newest waiting_approval session s-wait-2, got %+v", waitLive)
	}
	if waitLive.PendingApprovalCount != 3 || waitLive.RunningSessionCount != 1 {
		t.Fatalf("expected pending=3 running=1, got pending=%d running=%d", waitLive.PendingApprovalCount, waitLive.RunningSessionCount)
	}
	if waitLive.TopApprovalBoundary != string(protocol.BoundaryDestructiveGit) || waitLive.TopApprovalSummary != "git reset --hard HEAD~1" {
		t.Fatalf("unexpected top approval metadata: boundary=%q summary=%q", waitLive.TopApprovalBoundary, waitLive.TopApprovalSummary)
	}
}

func TestComputeLiveActivityState_MultiRowPhasesAndCounts(t *testing.T) {
	base := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)

	// 1. Empty snapshot -> completed primary phase, zero counts, empty rows.
	empty := client.ComputeLiveActivityState(client.StateSnapshot{})
	if empty.PrimaryPhase != client.LivePhaseCompleted || len(empty.Rows) != 0 ||
		empty.ActiveCount != 0 || empty.AttentionCount != 0 || empty.FailedCount != 0 {
		t.Fatalf("unexpected empty multi-row fields: %+v", empty)
	}

	// 2. Question-only waiting session -> PrimaryPhase="waiting_for_input" while Status="waiting_approval".
	questionSnap := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "workstation"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-question": {
				ID: "s-question", HostID: "h1", ProjectID: "p1", Title: "Clarify API contract",
				Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
				UnreadApprovals: 1, UpdatedAt: base.Add(2 * time.Minute),
			},
			"s-running": {
				ID: "s-running", HostID: "h1", ProjectID: "p1", Title: "Run unit tests",
				Harness: protocol.HarnessOMP, Status: protocol.SessionRunning,
				UpdatedAt: base.Add(3 * time.Minute),
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-question": {
				{
					ApprovalID: "ap-q1", SessionID: "s-question", Kind: protocol.ApprovalQuestion,
					Questions: []protocol.QuestionPrompt{{ID: "q1", Question: "Use SQLite or Postgres?"}},
					CreatedAt: base.Add(2*time.Minute + 5*time.Second),
				},
			},
		},
	}
	qLive := client.ComputeLiveActivityState(questionSnap)
	if !qLive.Active || qLive.Status != client.LiveStatusWaitingApproval || qLive.PrimaryPhase != client.LivePhaseWaitingInput {
		t.Fatalf("expected waiting_approval status with waiting_for_input primary phase, got %+v", qLive)
	}
	if qLive.AttentionCount != 1 || qLive.ActiveCount != 2 || qLive.FailedCount != 0 || len(qLive.Rows) != 2 {
		t.Fatalf("unexpected question counts/rows: %+v", qLive)
	}
	if qLive.Rows[0].SessionID != "s-question" || qLive.Rows[0].Phase != client.LivePhaseWaitingInput ||
		qLive.Rows[0].HostName != "workstation" || qLive.Rows[0].ProjectName != "skein" ||
		qLive.Rows[0].Title != "Clarify API contract" || qLive.Rows[0].Harness != protocol.HarnessCodex ||
		qLive.Rows[0].UpdatedAtUnixMs != base.Add(2*time.Minute+5*time.Second).UnixMilli() {
		t.Fatalf("unexpected question row[0]: %+v", qLive.Rows[0])
	}
	if qLive.Rows[1].SessionID != "s-running" || qLive.Rows[1].Phase != client.LivePhaseRunning {
		t.Fatalf("unexpected running row[1]: %+v", qLive.Rows[1])
	}

	// 3. Multi-row priority (waiting_for_approval > waiting_for_input > orphan > running) + max 5 cap.
	//    Note: waiting_for_input is NEWER than waiting_for_approval, yet approval still comes first!
	multiSnap := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "dev-host"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-appr-old": {
				ID: "s-appr-old", HostID: "h1", ProjectID: "p1", Title: "Approve deploy",
				Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
				UnreadApprovals: 1, UpdatedAt: base.Add(1 * time.Minute),
			},
			"s-appr-new": {
				ID: "s-appr-new", HostID: "h1", ProjectID: "p1", Title: "Approve git push",
				Harness: protocol.HarnessAntigravity, Status: protocol.SessionWaitingApproval,
				UnreadApprovals: 1, UpdatedAt: base.Add(2 * time.Minute),
			},
			"s-input-newest": {
				ID: "s-input-newest", HostID: "h1", ProjectID: "p1", Title: "Answer design question",
				Harness: protocol.HarnessOMP, Status: protocol.SessionWaitingApproval,
				UnreadApprovals: 1, UpdatedAt: base.Add(10 * time.Minute),
			},
			"s-run-1": {
				ID: "s-run-1", HostID: "h1", ProjectID: "p1", Title: "Running newest",
				Harness: protocol.HarnessOpenCode, Status: protocol.SessionRunning,
				UpdatedAt: base.Add(9 * time.Minute),
			},
			"s-run-2": {
				ID: "s-run-2", HostID: "h1", ProjectID: "p1", Title: "Running older",
				Harness: protocol.HarnessDroid, Status: protocol.SessionRunning,
				UpdatedAt: base.Add(8 * time.Minute),
			},
			"s-err-ignored": {
				ID: "s-err-ignored", HostID: "h1", ProjectID: "p1", Title: "Errored while active",
				Harness: protocol.HarnessCodex, Status: protocol.SessionError,
				UpdatedAt: base.Add(11 * time.Minute),
			},
			"s-idle-ignored": {
				ID: "s-idle-ignored", HostID: "h1", ProjectID: "p1", Title: "Idle while active",
				Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
				UpdatedAt: base.Add(12 * time.Minute),
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-appr-old": {
				{ApprovalID: "ap-a1", SessionID: "s-appr-old", Kind: protocol.ApprovalCommand, Command: "deploy.sh", CreatedAt: base.Add(1 * time.Minute)},
			},
			"s-appr-new": {
				{ApprovalID: "ap-a2", SessionID: "s-appr-new", Kind: protocol.ApprovalCommand, Command: "git push --force", CreatedAt: base.Add(2 * time.Minute)},
			},
			"s-input-newest": {
				{ApprovalID: "ap-q2", SessionID: "s-input-newest", Kind: protocol.ApprovalQuestion, Title: "Pick color palette", CreatedAt: base.Add(10 * time.Minute)},
			},
			// Two orphan approvals for the same unprojected session deduplicate into 1 orphan row.
			"s-orphan-1": {
				{ApprovalID: "ap-o1", SessionID: "s-orphan-1", Kind: protocol.ApprovalCommand, Command: "npm publish", CreatedAt: base.Add(3 * time.Minute)},
				{ApprovalID: "ap-o2", SessionID: "s-orphan-1", Kind: protocol.ApprovalQuestion, Title: "Ignored duplicate", CreatedAt: base.Add(4 * time.Minute)},
			},
		},
	}
	multiLive := client.ComputeLiveActivityState(multiSnap)
	if !multiLive.Active || multiLive.Status != client.LiveStatusWaitingApproval ||
		multiLive.PrimaryPhase != client.LivePhaseWaitingApproval || multiLive.SessionID != "s-appr-new" {
		t.Fatalf("expected s-appr-new primary waiting_for_approval, got %+v", multiLive)
	}
	// AttentionCount = 3 waiting sessions + 1 unique orphan session = 4; ActiveCount = 4 + 2 running = 6.
	if multiLive.AttentionCount != 4 || multiLive.ActiveCount != 6 || multiLive.FailedCount != 0 ||
		multiLive.PendingApprovalCount != 5 || multiLive.RunningSessionCount != 2 {
		t.Fatalf("unexpected multi counts: %+v", multiLive)
	}
	// Rows capped at 5: [s-appr-new, s-appr-old, s-input-newest, s-orphan-1, s-run-1] (s-run-2 capped out).
	wantRows := []struct {
		id    string
		phase string
		title string
	}{
		{"s-appr-new", client.LivePhaseWaitingApproval, "Approve git push"},
		{"s-appr-old", client.LivePhaseWaitingApproval, "Approve deploy"},
		{"s-input-newest", client.LivePhaseWaitingInput, "Answer design question"},
		{"s-orphan-1", client.LivePhaseWaitingApproval, "npm publish"},
		{"s-run-1", client.LivePhaseRunning, "Running newest"},
	}
	if len(multiLive.Rows) != len(wantRows) {
		t.Fatalf("expected 5 capped rows, got %d: %+v", len(multiLive.Rows), multiLive.Rows)
	}
	for i, w := range wantRows {
		r := multiLive.Rows[i]
		if r.SessionID != w.id || r.Phase != w.phase || r.Title != w.title {
			t.Fatalf("row[%d] = %+v, want {id=%q phase=%q title=%q}", i, r, w.id, w.phase, w.title)
		}
	}

	// Verify snake_case JSON wire format for KMP / Swift / ColorOS Fluid Cloud consumers.
	rawJSON, err := json.Marshal(multiLive)
	if err != nil {
		t.Fatalf("json.Marshal(multiLive): %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(multiLive): %v", err)
	}
	if decoded["primary_phase"] != client.LivePhaseWaitingApproval ||
		int(decoded["active_count"].(float64)) != 6 ||
		int(decoded["attention_count"].(float64)) != 4 {
		t.Fatalf("unexpected JSON wire fields: %s", string(rawJSON))
	}

	// 4. Orphan-only approval (question + command) + running session populates Rows & PrimaryPhase cleanly.
	orphanSnap := client.StateSnapshot{
		Sessions: map[string]protocol.Session{
			"s-bg": {ID: "s-bg", Title: "Background build", Status: protocol.SessionRunning, UpdatedAt: base.Add(5 * time.Minute)},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-orphan-q": {
				{
					ApprovalID: "ap-oq", SessionID: "s-orphan-q", Kind: protocol.ApprovalQuestion,
					Questions: []protocol.QuestionPrompt{{ID: "q1", Question: "Confirm target env?"}},
					CreatedAt: base.Add(1 * time.Minute),
				},
			},
			"s-orphan-cmd": {
				{
					ApprovalID: "ap-oc", SessionID: "s-orphan-cmd", Kind: protocol.ApprovalCommand,
					Command:   "rm -rf /tmp/build",
					CreatedAt: base.Add(2 * time.Minute),
				},
			},
		},
	}
	orphanLive := client.ComputeLiveActivityState(orphanSnap)
	if !orphanLive.Active || orphanLive.Status != client.LiveStatusWaitingApproval ||
		orphanLive.PrimaryPhase != client.LivePhaseWaitingInput || orphanLive.SessionID != "s-orphan-q" ||
		orphanLive.AttentionCount != 2 || orphanLive.ActiveCount != 3 || orphanLive.FailedCount != 0 ||
		len(orphanLive.Rows) != 3 {
		t.Fatalf("unexpected orphan+running live state: %+v", orphanLive)
	}
	if orphanLive.Rows[0].SessionID != "s-orphan-q" || orphanLive.Rows[0].Phase != client.LivePhaseWaitingInput ||
		orphanLive.Rows[0].Title != "Confirm target env?" ||
		orphanLive.Rows[1].SessionID != "s-orphan-cmd" || orphanLive.Rows[1].Phase != client.LivePhaseWaitingApproval ||
		orphanLive.Rows[2].SessionID != "s-bg" || orphanLive.Rows[2].Phase != client.LivePhaseRunning {
		t.Fatalf("unexpected orphan+running rows: %+v", orphanLive.Rows)
	}

	// 5. Error-only snapshot (6 errored sessions) -> inactive, capped at 5 failed rows, FailedCount=5.
	errSessions := make(map[string]protocol.Session, 6)
	for i := 1; i <= 6; i++ {
		id := fmt.Sprintf("s-err-%d", i)
		errSessions[id] = protocol.Session{
			ID: id, HostID: "h1", ProjectID: "p1", Title: fmt.Sprintf("Failed %d", i),
			Harness: protocol.HarnessCodex, Status: protocol.SessionError,
			UpdatedAt: base.Add(time.Duration(i) * time.Minute),
		}
	}
	errLive := client.ComputeLiveActivityState(client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "ci-box"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: errSessions,
	})
	if errLive.Active || errLive.Status != client.LiveStatusError || errLive.PrimaryPhase != client.LivePhaseFailed ||
		errLive.ActiveCount != 0 || errLive.AttentionCount != 0 || errLive.FailedCount != 5 || len(errLive.Rows) != 5 {
		t.Fatalf("unexpected error-only live state: %+v", errLive)
	}
	if errLive.Rows[0].SessionID != "s-err-6" || errLive.Rows[4].SessionID != "s-err-2" {
		t.Fatalf("unexpected error row ordering: %+v", errLive.Rows)
	}
	for i, r := range errLive.Rows {
		if r.Phase != client.LivePhaseFailed {
			t.Fatalf("errLive.Rows[%d].Phase = %q, want failed", i, r.Phase)
		}
	}

	// 6. Idle-only snapshot -> inactive, 1 completed row for newest idle session.
	idleLive := client.ComputeLiveActivityState(client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "macbook"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-idle-old": {
				ID: "s-idle-old", HostID: "h1", ProjectID: "p1", Title: "Older finished",
				Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base,
			},
			"s-idle-new": {
				ID: "s-idle-new", HostID: "h1", ProjectID: "p1", Title: "Latest finished",
				Harness: protocol.HarnessOMP, Status: protocol.SessionIdle, UpdatedAt: base.Add(5 * time.Minute),
			},
		},
	})
	if idleLive.Active || idleLive.Status != client.LiveStatusIdle || idleLive.PrimaryPhase != client.LivePhaseCompleted ||
		idleLive.ActiveCount != 0 || idleLive.AttentionCount != 0 || idleLive.FailedCount != 0 || len(idleLive.Rows) != 1 {
		t.Fatalf("unexpected idle-only live state: %+v", idleLive)
	}
	if idleLive.Rows[0].SessionID != "s-idle-new" || idleLive.Rows[0].Phase != client.LivePhaseCompleted ||
		idleLive.Rows[0].Title != "Latest finished" || idleLive.Rows[0].HostName != "macbook" ||
		idleLive.Rows[0].ProjectName != "skein" || idleLive.Rows[0].Harness != protocol.HarnessOMP {
		t.Fatalf("unexpected idle row[0]: %+v", idleLive.Rows[0])
	}
}

func TestBuildInterleavedTimeline_PendingThinkingPlaceholderAfterConfirmedSend(t *testing.T) {
	base := time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)

	// 1. While optimistic send is still in flight (not yet confirmed by remote host),
	// keep optimistic bubble at tail with NO premature thinking placeholder.
	optTL := &client.SessionTimeline{
		SessionID: "sess-think",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "First", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Reply", Timestamp: base.Add(time.Second)},
		},
		Optimistic: []client.OptimisticMessage{
			{ClientMsgID: "cmsg-2", SessionID: "sess-think", Kind: client.OptimisticKindTurnStart, Text: "Second"},
		},
	}
	optItems := client.BuildInterleavedTimeline(optTL, protocol.HarnessCodex, nil, true)
	if len(optItems) != 3 || optItems[2].Kind != client.TimelineKindOptimistic {
		t.Fatalf("expected 3 items ending with optimistic sending bubble, got %+v", optItems)
	}

	// 2. Once host confirms turn.started (optimistic cleared, user turn confirmed, session running),
	// project immediate synthetic streaming thinking placeholder even before any thought/reply arrives.
	confirmedTL := &client.SessionTimeline{
		SessionID: "sess-think",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "First", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Reply", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: "Second", Timestamp: base.Add(2 * time.Second)},
		},
	}
	confirmedItems := client.BuildInterleavedTimeline(confirmedTL, protocol.HarnessCodex, nil, true)
	if len(confirmedItems) != 4 {
		t.Fatalf("expected 4 items [u1, a1, u2, thinking-placeholder], got %d: %+v", len(confirmedItems), confirmedItems)
	}
	ph := confirmedItems[3]
	if ph.Kind != client.TimelineKindAssistantTurn || !ph.IsSyntheticPlaceholder || !ph.IsStreaming {
		t.Fatalf("expected synthetic streaming assistant placeholder at tail, got %+v", ph)
	}
	if ph.Key != "asst-pending-sess-think-t2" || ph.TurnID != "t2" || ph.Harness != protocol.HarnessOMP {
		t.Fatalf("unexpected placeholder identity: key=%q turn=%q harness=%q", ph.Key, ph.TurnID, ph.Harness)
	}

	// 3. When session is idle (not running) or turn is completed, do NOT append a placeholder.
	idleItems := client.BuildInterleavedTimeline(confirmedTL, protocol.HarnessCodex, nil, false)
	if len(idleItems) != 3 {
		t.Fatalf("expected 3 items when idle, got %d", len(idleItems))
	}
	doneTL := *confirmedTL
	doneTL.Turns = map[string]client.TurnSummary{"t2": {TurnID: "t2", Completed: true}}
	doneItems := client.BuildInterleavedTimeline(&doneTL, protocol.HarnessCodex, nil, true)
	if len(doneItems) != 3 {
		t.Fatalf("expected 3 items when turn is already marked completed, got %d", len(doneItems))
	}
}

func TestRankProjectSessions_FilterMergeOrderingAndDraftMode(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	// Empty input yields non-nil empty slice that marshals to [].
	empty := client.RankProjectSessions(nil, nil, nil, "", "p1", "", 0)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}
	rawEmpty, err := json.Marshal(empty)
	if err != nil || string(rawEmpty) != "[]" {
		t.Fatalf("expected [] JSON, got %q err=%v", string(rawEmpty), err)
	}

	sessions := []protocol.Session{
		{ID: "   ", ProjectID: "p1", Title: "Blank ID skipped"},
		{ID: "s-self", ProjectID: "p1", Title: "Current Session", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning, UpdatedAt: base.Add(99 * time.Minute)},
		{ID: "s-other-proj", ProjectID: "p2", Title: "Other Project", Harness: protocol.HarnessCodex, Status: protocol.SessionRunning, UpdatedAt: base.Add(98 * time.Minute)},
		{ID: "s-idle-new", ProjectID: "p1", WorktreeID: "wt-name-only", Title: "Idle Newer", Harness: protocol.HarnessOpenCode, Status: protocol.SessionIdle, UpdatedAt: base.Add(40 * time.Minute)},
		{ID: "s-err", ProjectID: "p1", WorktreeID: "wt-branch", Title: "Errored Task", Harness: protocol.HarnessDroid, Status: protocol.SessionError, UpdatedAt: base.Add(10 * time.Minute)},
		{ID: "s-wait", ProjectID: "p1", Title: "Waiting Review", Harness: protocol.HarnessAntigravity, Status: protocol.SessionIdle, UpdatedAt: base.Add(20 * time.Minute)},
		{ID: "s-run", ProjectID: "p1", Title: "", Harness: protocol.HarnessOMP, Status: "", SourceContext: &protocol.SessionSourceContext{Branch: "feat/source-ctx"}, UpdatedAt: base.Add(30 * time.Minute)},
		// Duplicate ID should be ignored (first occurrence wins).
		{ID: "s-run", ProjectID: "p1", Title: "Duplicate Title", Harness: protocol.HarnessCodex, Status: protocol.SessionStopped, UpdatedAt: base.Add(50 * time.Minute)},
		// Tie-breaker candidates: same status (idle) and same UpdatedAt.
		{ID: "s-tie-b", ProjectID: "p1", Title: "alpha", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base.Add(5 * time.Minute)},
		{ID: "s-tie-a", ProjectID: "p1", Title: "Alpha", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base.Add(5 * time.Minute)},
		{ID: "s-tie-z", ProjectID: "p1", Title: "beta", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base.Add(5 * time.Minute)},
		// Empty status & title falls back to idle and SessionID.
		{ID: "s-fallback-id", ProjectID: "p1", Title: "  ", Harness: protocol.HarnessCodex, UpdatedAt: base.Add(1 * time.Minute)},
	}

	presences := map[string]protocol.PeerPresence{
		"s-wait": {
			SessionID:    "s-wait",
			ProjectID:    "p1",
			Status:       protocol.SessionWaitingApproval,
			Branch:       "feat/pres-branch",
			ActiveTool:   "edit_file",
			TouchedFiles: []string{"a.go", "b.go"},
		},
		"s-run": {
			SessionID:    "s-run",
			ProjectID:    "p1",
			Title:        "Presence Fallback Title",
			Status:       protocol.SessionRunning,
			ActiveTool:   "bash",
			TouchedFiles: []string{"c.go"},
		},
	}
	worktrees := map[string]protocol.WorktreeInfo{
		"wt-branch":    {ID: "wt-branch", ProjectID: "p1", Name: "wt-name", Branch: "feat/wt-branch"},
		"wt-name-only": {ID: "wt-name-only", ProjectID: "p1", Name: "wt-fallback-name", Branch: ""},
	}

	// Normal mode: filters to p1 and excludes s-self.
	ranked := client.RankProjectSessions(sessions, presences, worktrees, " s-self ", " p1 ", "", 0)
	wantOrder := []string{"s-run", "s-wait", "s-err", "s-idle-new", "s-tie-a", "s-tie-b", "s-tie-z", "s-fallback-id"}
	if len(ranked) != len(wantOrder) {
		t.Fatalf("got %d ranked sessions, want %d: %+v", len(ranked), len(wantOrder), ranked)
	}
	for i, wantID := range wantOrder {
		if ranked[i].SessionID != wantID {
			t.Fatalf("ranked[%d].SessionID = %q, want %q (all=%+v)", i, ranked[i].SessionID, wantID, ranked)
		}
		if ranked[i].Score != 10 {
			t.Fatalf("ranked[%d].Score = %d, want 10 for empty query", i, ranked[i].Score)
		}
	}

	// Verify metadata resolution priority across presence, worktree, and source context.
	if ranked[0].Title != "Presence Fallback Title" || ranked[0].Status != protocol.SessionRunning ||
		ranked[0].Branch != "feat/source-ctx" || ranked[0].ActiveTool != "bash" || ranked[0].TouchedCount != 1 {
		t.Fatalf("unexpected s-run metadata: %+v", ranked[0])
	}
	if ranked[1].Status != protocol.SessionWaitingApproval || ranked[1].Branch != "feat/pres-branch" ||
		ranked[1].ActiveTool != "edit_file" || ranked[1].TouchedCount != 2 {
		t.Fatalf("unexpected s-wait metadata: %+v", ranked[1])
	}
	if ranked[2].Branch != "feat/wt-branch" {
		t.Fatalf("expected wt.Branch for s-err, got %+v", ranked[2])
	}
	if ranked[3].Branch != "wt-fallback-name" {
		t.Fatalf("expected wt.Name fallback for s-idle-new, got %+v", ranked[3])
	}
	if ranked[7].Title != "s-fallback-id" || ranked[7].Status != protocol.SessionIdle {
		t.Fatalf("expected ID/idle fallback for s-fallback-id, got %+v", ranked[7])
	}

	// Draft mode (currentSessionID == ""): includes s-self at top (running + newest).
	draft := client.RankProjectSessions(sessions, presences, worktrees, "", "p1", "", 0)
	if len(draft) != len(wantOrder)+1 || draft[0].SessionID != "s-self" {
		t.Fatalf("expected Draft mode to include s-self first, got len=%d first=%+v", len(draft), draft[0])
	}

	// Limit capping + default limit (12) when limit <= 0.
	many := make([]protocol.Session, 20)
	for i := 0; i < 20; i++ {
		many[i] = protocol.Session{
			ID:        fmt.Sprintf("s-%02d", i),
			ProjectID: "p1",
			Title:     fmt.Sprintf("Session %02d", i),
			Status:    protocol.SessionIdle,
			UpdatedAt: base.Add(time.Duration(i) * time.Minute),
		}
	}
	defaultCapped := client.RankProjectSessions(many, nil, nil, "", "p1", "", 0)
	if len(defaultCapped) != client.DefaultRankedSessionsLimit {
		t.Fatalf("default limit len = %d, want %d", len(defaultCapped), client.DefaultRankedSessionsLimit)
	}
	explicitCapped := client.RankProjectSessions(many, nil, nil, "", "p1", "", 3)
	if len(explicitCapped) != 3 || explicitCapped[0].SessionID != "s-19" || explicitCapped[2].SessionID != "s-17" {
		t.Fatalf("explicit limit=3 mismatch: %+v", explicitCapped)
	}
}

func TestRankProjectSessions_QueryScoringTiers(t *testing.T) {
	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	sessions := []protocol.Session{
		{ID: "id-exact", ProjectID: "p1", Title: "Auth", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-prefix", ProjectID: "p1", Title: "Auth Middleware", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-word-dash", ProjectID: "p1", Title: "fix-auth-token", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-word-slash", ProjectID: "p1", Title: "api/auth", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-word-dot", ProjectID: "p1", Title: "pkg.auth", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-contains", ProjectID: "p1", Title: "OAuth2 Handler", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-branch-prefix", ProjectID: "p1", Title: "Unrelated 1", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, SourceContext: &protocol.SessionSourceContext{Branch: "auth/refactor"}, UpdatedAt: base},
		{ID: "auth-999", ProjectID: "p1", Title: "Unrelated 2", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, SourceContext: &protocol.SessionSourceContext{Branch: "feat/oauth-lib"}, UpdatedAt: base},
		{ID: "id-branch-contains", ProjectID: "p1", Title: "Unrelated 3", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, SourceContext: &protocol.SessionSourceContext{Branch: "feat/auth-v2"}, UpdatedAt: base},
		{ID: "sess-auth-77", ProjectID: "p1", Title: "Unrelated 4", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-intent", ProjectID: "p1", Title: "Unrelated 5", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-tool", ProjectID: "p1", Title: "Unrelated 6", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-subseq", ProjectID: "p1", Title: "A_u_t_h", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
		{ID: "id-nomatch", ProjectID: "p1", Title: "Database Migration", Harness: protocol.HarnessCodex, Status: protocol.SessionIdle, UpdatedAt: base},
	}
	presences := map[string]protocol.PeerPresence{
		"id-intent": {SessionID: "id-intent", CurrentIntent: "Debugging auth refresh loop"},
		"id-tool":   {SessionID: "id-tool", ActiveTool: "auth_verify"},
	}

	got := client.RankProjectSessions(sessions, presences, nil, "", "p1", "AUTH", 20)
	want := []struct {
		id    string
		score int
	}{
		{"id-exact", 100},
		{"id-prefix", 85},
		{"id-word-slash", 75}, // "api/auth" < "fix-auth-token" < "pkg.auth"
		{"id-word-dash", 75},
		{"id-word-dot", 75},
		{"id-contains", 65},
		{"id-branch-prefix", 55},
		{"auth-999", 50}, // SessionID prefix (50) beats branch contains (45) even though auth-999 also has branch contains!
		{"id-branch-contains", 45},
		{"sess-auth-77", 40},
		{"id-intent", 30},
		{"id-tool", 30},
		{"id-subseq", 20},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d matches, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].SessionID != w.id || got[i].Score != w.score {
			t.Fatalf("got[%d] = {%q, %d}, want {%q, %d} (all=%+v)", i, got[i].SessionID, got[i].Score, w.id, w.score, got)
		}
	}

	// Verify harness alias/short-name matching (score 35) for all supported harnesses.
	harnessSessions := []protocol.Session{
		{ID: "sess-1", ProjectID: "p1", Title: "Work 1", Harness: protocol.HarnessAntigravity, UpdatedAt: base},
		{ID: "sess-2", ProjectID: "p1", Title: "Work 2", Harness: protocol.HarnessOMP, UpdatedAt: base},
		{ID: "sess-3", ProjectID: "p1", Title: "Work 3", Harness: protocol.HarnessOpenCode, UpdatedAt: base},
		{ID: "sess-4", ProjectID: "p1", Title: "Work 4", Harness: protocol.HarnessCodex, UpdatedAt: base},
		{ID: "sess-5", ProjectID: "p1", Title: "Work 5", Harness: protocol.HarnessDroid, UpdatedAt: base},
	}
	for query, wantID := range map[string]string{
		"antigravity": "sess-1",
		"agy":         "sess-1",
		"oh-my-pi":    "sess-2",
		"omp":         "sess-2",
		"opencode":    "sess-3",
		"codex":       "sess-4",
		"droid":       "sess-5",
	} {
		res := client.RankProjectSessions(harnessSessions, nil, nil, "", "p1", query, 10)
		if len(res) != 1 || res[0].SessionID != wantID || res[0].Score != 35 {
			t.Fatalf("harness query %q -> %+v, want [{%s score=35}]", query, res, wantID)
		}
	}

	// Verify ActivePriority tie-breaking when two sessions have the same query Score.
	tieSessions := []protocol.Session{
		{ID: "s-idle", ProjectID: "p1", Title: "Payments API", Status: protocol.SessionIdle, UpdatedAt: base.Add(10 * time.Minute)},
		{ID: "s-running", ProjectID: "p1", Title: "Payments UI", Status: protocol.SessionRunning, UpdatedAt: base},
	}
	tieRes := client.RankProjectSessions(tieSessions, nil, nil, "", "p1", "payments", 10)
	if len(tieRes) != 2 || tieRes[0].SessionID != "s-running" || tieRes[1].SessionID != "s-idle" {
		t.Fatalf("expected running session to beat newer idle session on equal query score, got %+v", tieRes)
	}
}

func TestPresenterPeerSpawnTimelineAndAttentionBoundary(t *testing.T) {
	base := time.Date(2026, 12, 12, 14, 15, 0, 0, time.UTC)

	tl := &client.SessionTimeline{
		SessionID: "s-parent",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Delegate audit", Timestamp: base},
			{ID: "a1", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Spawned child session", Timestamp: base.Add(4 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-spawn-1",
				ProjectID:     "p1",
				FromSessionID: "s-parent",
				ToSessionID:   "s-child",
				Kind:          protocol.PeerMsgSpawn,
				Body:          "Review boundary rules",
				DeliveredSeq:  2,
				CreatedAt:     base.Add(2 * time.Second),
			},
		},
	}
	items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, false)
	if len(items) != 3 || items[1].Kind != client.TimelineKindPeer ||
		items[1].PeerMessage == nil || items[1].PeerMessage.Kind != protocol.PeerMsgSpawn {
		t.Fatalf("expected interleaved PeerMsgSpawn item at index 1, got %+v", items)
	}

	// Outgoing PeerMsgSpawn targeting a hidden ephemeral subagent already surfaced as a
	// parent Colleague Card (WorkLogEntry Kind="subagent", Subagent.Ephemeral=true) MUST
	// be suppressed in the parent timeline while non-ephemeral (--keep-open) spawns remain.
	tlEphemeral := &client.SessionTimeline{
		SessionID: "s-parent",
		Messages:  tl.Messages,
		WorkLog: []protocol.WorkLogPayload{
			{
				EntryID: "peer_spawn_s-ephemeral",
				TurnID:  "t1",
				Kind:    "subagent",
				Title:   "Cross-Harness Reviewer",
				Status:  "done",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID: "s-ephemeral",
					Harness:        protocol.HarnessAntigravity,
					Model:          "gemini-4-neon",
					Ephemeral:      true,
					Prompt:         "Audit sidebar_tree.go",
					FinalReply:     "Looks clean.",
				},
			},
			{
				EntryID: "peer_spawn_s-persistent",
				TurnID:  "t1",
				Kind:    "subagent",
				Title:   "Persistent Child",
				Status:  "done",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID: "s-persistent",
					Harness:        protocol.HarnessOMP,
					Model:          "claude-sonnet-4-6",
					Ephemeral:      false,
					Prompt:         "Keep open",
				},
			},
		},
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-spawn-eph",
				ProjectID:     "p1",
				FromSessionID: "s-parent",
				ToSessionID:   "s-ephemeral",
				Kind:          protocol.PeerMsgSpawn,
				Body:          "Audit sidebar_tree.go",
				DeliveredSeq:  2,
				CreatedAt:     base.Add(2 * time.Second),
			},
			{
				ID:            "pm-spawn-keepopen",
				ProjectID:     "p1",
				FromSessionID: "s-parent",
				ToSessionID:   "s-persistent",
				Kind:          protocol.PeerMsgSpawn,
				Body:          "Keep open",
				DeliveredSeq:  3,
				CreatedAt:     base.Add(3 * time.Second),
			},
		},
	}
	ephItems := client.BuildInterleavedTimeline(tlEphemeral, protocol.HarnessCodex, nil, false)
	var seenPeerIDs []string
	var seenSubagentCard bool
	for _, it := range ephItems {
		if it.Kind == client.TimelineKindPeer && it.PeerMessage != nil {
			seenPeerIDs = append(seenPeerIDs, it.PeerMessage.ID)
		}
		if it.Kind == client.TimelineKindAssistantTurn {
			for _, wl := range it.PinnedSubagents {
				if wl.Subagent != nil && wl.Subagent.ChildSessionID == "s-ephemeral" && wl.Subagent.Harness == protocol.HarnessAntigravity && wl.Subagent.Ephemeral {
					seenSubagentCard = true
				}
			}
		}
	}
	if !seenSubagentCard {
		t.Fatalf("expected parent timeline to keep cross-harness ephemeral Colleague Card, got %+v", ephItems)
	}
	if len(seenPeerIDs) != 1 || seenPeerIDs[0] != "pm-spawn-keepopen" {
		t.Fatalf("expected redundant ephemeral PeerMsgSpawn suppressed and keep-open preserved, got peerIDs=%v", seenPeerIDs)
	}

	snap := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "dev-box"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-parent": {
				ID:              "s-parent",
				HostID:          "h1",
				ProjectID:       "p1",
				Title:           "Parent Coordinator",
				Harness:         protocol.HarnessCodex,
				Status:          protocol.SessionWaitingApproval,
				UnreadApprovals: 1,
				UpdatedAt:       base,
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-parent": {
				{
					ApprovalID: "ap-spawn-1",
					SessionID:  "s-parent",
					Kind:       protocol.ApprovalCommand,
					Boundary:   protocol.BoundaryPeerSpawn,
					Command:    "peer.spawn codex",
					CreatedAt:  base,
				},
			},
		},
	}

	buckets := client.BuildAttentionBuckets(snap)
	if len(buckets.NeedsYou) != 1 || buckets.NeedsYou[0].RiskBoundary != string(protocol.BoundaryPeerSpawn) {
		t.Fatalf("expected NeedsYou RiskBoundary=%q, got %+v", protocol.BoundaryPeerSpawn, buckets.NeedsYou)
	}
	live := client.ComputeLiveActivityState(snap)
	if !live.Active || live.Status != client.LiveStatusWaitingApproval || live.TopApprovalBoundary != string(protocol.BoundaryPeerSpawn) {
		t.Fatalf("expected LiveActivity TopApprovalBoundary=%q, got %+v", protocol.BoundaryPeerSpawn, live)
	}
}

func TestBuildInterleavedTimeline_PeerWokenTurnSuppressionProvenanceAndPlaceholders(t *testing.T) {
	base := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	wakePrompt := `<skein_peer_message id="pmsg_1" from="sess_a" from_title="Alpha Router" from_harness="codex" kind="question" hop_depth="1">
Are you modifying router.go?
<artifacts>internal/daemon/router.go</artifacts>
<reply_hint>To reply to the sender, run: skeind peer send sess_a "<your reply>" --kind answer --reply-to pmsg_1</reply_hint>
</skein_peer_message>`

	peerMsg := protocol.PeerMessage{
		ID:            "pmsg_1",
		ProjectID:     "proj-1",
		FromSessionID: "sess_a",
		FromTitle:     "Alpha Router",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha", // Enriches legacy XML lacking from_branch!
		ToSessionID:   "sess_b",
		ToTitle:       "Beta Worker",
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Are you modifying router.go?",
		Artifacts:     []string{"internal/daemon/router.go"},
		HopDepth:      1,
		DeliveredSeq:  3,
		CreatedAt:     base.Add(3 * time.Second),
	}

	// 1. Peer-woken turn WITH assistant reply: suppresses raw XML user bubble, marks PeerWokeTurn,
	//    and propagates enriched PeerTrigger to AssistantTurnBlock.
	tlCompleted := &client.SessionTimeline{
		SessionID: "sess_b",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessOpenCode, Content: "Human start", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOpenCode, Content: "Human reply", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOpenCode, Content: wakePrompt, Timestamp: base.Add(4 * time.Second)},
			{ID: "a2", Seq: 5, TurnID: "t2", Role: protocol.RoleAssistant, Harness: protocol.HarnessOpenCode, Content: "Yes, touching lines 40-80.", Timestamp: base.Add(5 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{peerMsg},
	}

	items := client.BuildInterleavedTimeline(tlCompleted, protocol.HarnessOpenCode, nil, false)
	wantKinds := []client.TimelineRenderKind{
		client.TimelineKindUser,
		client.TimelineKindAssistantTurn,
		client.TimelineKindPeer,
		client.TimelineKindAssistantTurn,
	}
	if len(items) != len(wantKinds) {
		t.Fatalf("got %d items, want %d: %+v", len(items), len(wantKinds), items)
	}
	for i, wk := range wantKinds {
		if items[i].Kind != wk {
			t.Fatalf("items[%d].Kind = %q, want %q", i, items[i].Kind, wk)
		}
	}
	if items[1].PeerTrigger != nil {
		t.Fatalf("human turn 1 assistant should NOT carry PeerTrigger: %+v", items[1].PeerTrigger)
	}
	peerItem := items[2]
	if peerItem.Key != "peer-pmsg_1" || peerItem.PeerDirection != client.PeerDirectionIncoming || !peerItem.PeerWokeTurn || peerItem.PeerSteeredTurn {
		t.Fatalf("unexpected peer item metadata: %+v", peerItem)
	}
	asst2 := items[3]
	if asst2.TurnID != "t2" || asst2.PeerTrigger == nil {
		t.Fatalf("expected PeerTrigger on peer-woken assistant turn 2, got %+v", asst2)
	}
	if asst2.PeerTrigger.MessageID != "pmsg_1" ||
		asst2.PeerTrigger.FromSessionID != "sess_a" ||
		asst2.PeerTrigger.FromHarness != protocol.HarnessCodex ||
		asst2.PeerTrigger.FromBranch != "feat/alpha" ||
		asst2.PeerTrigger.Kind != protocol.PeerMsgQuestion ||
		asst2.PeerTrigger.Body != "Are you modifying router.go?" {
		t.Fatalf("unexpected enriched PeerTrigger on asst2: %+v", asst2.PeerTrigger)
	}

	// 2. Peer-woken turn BEFORE assistant delta arrives (thoughts/tools streaming):
	//    synthetic placeholder carries PeerTrigger and does NOT back-attach to Turn 1.
	tlStreamingTools := &client.SessionTimeline{
		SessionID: "sess_b",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessOpenCode, Content: "Human start", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOpenCode, Content: "Human reply", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: wakePrompt, Timestamp: base.Add(4 * time.Second)},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th2", Seq: 5, TurnID: "t2", Content: "Inspecting router.go...", Completed: false, Timestamp: base.Add(5 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc2", Seq: 6, TurnID: "t2", Name: "read_file", Kind: "read", Status: "running", Timestamp: base.Add(6 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{peerMsg},
	}
	streamItems := client.BuildInterleavedTimeline(tlStreamingTools, protocol.HarnessOpenCode, nil, true)
	if len(streamItems) != 4 {
		t.Fatalf("expected [u1, a1, peer, synth-a2], got %d: %+v", len(streamItems), streamItems)
	}
	synthTools := streamItems[3]
	if synthTools.Kind != client.TimelineKindAssistantTurn || !synthTools.IsSyntheticPlaceholder || !synthTools.IsStreaming ||
		synthTools.TurnID != "t2" || synthTools.Harness != protocol.HarnessAntigravity ||
		synthTools.PeerTrigger == nil || synthTools.PeerTrigger.MessageID != "pmsg_1" {
		t.Fatalf("unexpected synthetic placeholder for peer-woken turn with tools: %+v", synthTools)
	}

	// 3. Peer-woken turn immediately after turn.started (running, before any thought/tool/delta):
	//    emits immediate tail synthetic thinking placeholder carrying PeerTrigger.
	tlImmediate := &client.SessionTimeline{
		SessionID: "sess_b",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Human start", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Human reply", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: wakePrompt, Timestamp: base.Add(4 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{peerMsg},
	}
	immItems := client.BuildInterleavedTimeline(tlImmediate, protocol.HarnessOpenCode, nil, true)
	if len(immItems) != 4 {
		t.Fatalf("expected [u1, a1, peer, immediate-synth-a2], got %d: %+v", len(immItems), immItems)
	}
	immSynth := immItems[3]
	if immSynth.Kind != client.TimelineKindAssistantTurn || !immSynth.IsSyntheticPlaceholder || !immSynth.IsStreaming ||
		immSynth.TurnID != "t2" || immSynth.Harness != protocol.HarnessOMP ||
		immSynth.PeerTrigger == nil || immSynth.PeerTrigger.MessageID != "pmsg_1" {
		t.Fatalf("unexpected immediate synthetic thinking placeholder for peer-woken turn: %+v", immSynth)
	}

	// 4. Peer-woken turn with WorkLog only (no thought/tool/delta):
	//    WorkLog synthesizes a Turn 2 placeholder with PeerTrigger and never back-attaches onto Turn 1.
	tlWorkLog := &client.SessionTimeline{
		SessionID: "sess_b",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Human start", Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Human reply", Timestamp: base.Add(time.Second)},
			{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: wakePrompt, Timestamp: base.Add(4 * time.Second)},
		},
		WorkLog: []protocol.WorkLogPayload{
			{EntryID: "wl-1", Kind: "subagent", Title: "Peer investigator", Status: "running"},
		},
		PeerMessages: []protocol.PeerMessage{peerMsg},
	}
	wlItems := client.BuildInterleavedTimeline(tlWorkLog, protocol.HarnessOpenCode, nil, true)
	if len(wlItems) != 4 {
		t.Fatalf("expected [u1, a1, peer, synth-wl-a2], got %d: %+v", len(wlItems), wlItems)
	}
	if len(wlItems[1].PinnedSubagents) != 0 {
		t.Fatalf("Turn 1 assistant must NOT absorb Turn 2 peer-woken WorkLog: %+v", wlItems[1])
	}
	if wlItems[2].Kind != client.TimelineKindPeer || wlItems[3].Kind != client.TimelineKindAssistantTurn ||
		!wlItems[3].IsSyntheticPlaceholder || wlItems[3].PeerTrigger == nil || wlItems[3].PeerTrigger.MessageID != "pmsg_1" {
		t.Fatalf("unexpected worklog peer-woken projection: %+v", wlItems)
	}
}

func TestBuildInterleavedTimeline_PeerSteerOverlapOrphanAndReplyThreading(t *testing.T) {
	base := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)

	// 1. Peer-steered turn + [skein peer overlap] steer on a running turn:
	//    neither emits TimelineKindUser; matching peer gets PeerSteeredTurn; overlap becomes alert peer card.
	steerXML := `<skein_peer_message id="pmsg_steer" from="sess_a" from_title="Alpha" from_harness="codex" from_branch="feat/alpha" kind="alert">
Hold off on editing entities.go!
</skein_peer_message>`
	overlapNotice := `[skein peer overlap] internal/daemon/router.go is also touched or claimed by sess_c(Gamma); coordinate before overwriting.`

	tlSteer := &client.SessionTimeline{
		SessionID: "sess_b",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Refactor router", Timestamp: base},
			{ID: "st1", Seq: 3, TurnID: "t1", Role: protocol.RoleUser, Steered: true, Content: steerXML, Timestamp: base.Add(3 * time.Second)},
			{ID: "st2", Seq: 4, TurnID: "t1", Role: protocol.RoleUser, Steered: true, Content: overlapNotice, Timestamp: base.Add(4 * time.Second)},
			{ID: "a1", Seq: 5, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Coordinated with Alpha and Gamma.", Timestamp: base.Add(5 * time.Second)},
		},
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pmsg_steer",
				FromSessionID: "sess_a",
				FromTitle:     "Alpha",
				FromHarness:   protocol.HarnessCodex,
				FromBranch:    "feat/alpha",
				ToSessionID:   "sess_b",
				Kind:          protocol.PeerMsgAlert,
				Body:          "Hold off on editing entities.go!",
				DeliveredSeq:  2,
				CreatedAt:     base.Add(2 * time.Second),
			},
		},
	}

	steerItems := client.BuildInterleavedTimeline(tlSteer, protocol.HarnessCodex, nil, false)
	// Expected: [u1(seq 1), peer-pmsg_steer(seq 2), peer-overlap-st2(seq 4), a1(seq 5)]
	if len(steerItems) != 4 {
		t.Fatalf("expected 4 items with raw steer XML & overlap notice suppressed, got %d: %+v", len(steerItems), steerItems)
	}
	if steerItems[0].Kind != client.TimelineKindUser ||
		steerItems[1].Kind != client.TimelineKindPeer ||
		steerItems[2].Kind != client.TimelineKindPeer ||
		steerItems[3].Kind != client.TimelineKindAssistantTurn {
		t.Fatalf("unexpected kinds for steered timeline: %+v", steerItems)
	}
	if steerItems[1].Key != "peer-pmsg_steer" || !steerItems[1].PeerSteeredTurn || steerItems[1].PeerWokeTurn {
		t.Fatalf("expected PeerSteeredTurn=true on matched peer steer card: %+v", steerItems[1])
	}
	overlapCard := steerItems[2]
	if !overlapCard.PeerSteeredTurn || overlapCard.PeerWokeTurn ||
		overlapCard.PeerDirection != client.PeerDirectionIncoming ||
		overlapCard.PeerMessage == nil || overlapCard.PeerMessage.Kind != protocol.PeerMsgAlert ||
		overlapCard.PeerMessage.Body != "internal/daemon/router.go is also touched or claimed by sess_c(Gamma); coordinate before overwriting." {
		t.Fatalf("unexpected synthesized overlap peer alert card: %+v", overlapCard)
	}
	// Non-overlap peer steer trigger must NOT be overwritten by subsequent overlap notice on same turn.
	if steerItems[3].PeerTrigger == nil || steerItems[3].PeerTrigger.MessageID != "pmsg_steer" || steerItems[3].PeerTrigger.OverlapNotice {
		t.Fatalf("expected non-overlap PeerTrigger preserved on assistant turn, got %+v", steerItems[3].PeerTrigger)
	}

	// 2. Orphan <skein_peer_message> without EventPeerMessage in tl.PeerMessages:
	//    synthesizes clean TimelineKindPeer card instead of raw user bubble.
	orphanXML := `<skein_peer_message id="pmsg_orphan" from="sess_a" from_title="Alpha" from_harness="codex" from_branch="feat/alpha" kind="handoff">
Take over tests in presenter_test.go.
<artifacts>internal/client/presenter_test.go</artifacts>
<reply_hint>To reply: skeind peer send sess_a "<your reply>" --kind answer --reply-to pmsg_orphan</reply_hint>
</skein_peer_message>`
	tlOrphan := &client.SessionTimeline{
		SessionID: "sess_b",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: orphanXML, Timestamp: base},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "On it!", Timestamp: base.Add(time.Second)},
		},
	}
	orphanItems := client.BuildInterleavedTimeline(tlOrphan, protocol.HarnessOpenCode, nil, false)
	if len(orphanItems) != 2 || orphanItems[0].Kind != client.TimelineKindPeer || orphanItems[1].Kind != client.TimelineKindAssistantTurn {
		t.Fatalf("expected [synthesized-peer, assistant], got %+v", orphanItems)
	}
	if orphanItems[0].Key != "peer-pmsg_orphan" || !orphanItems[0].PeerWokeTurn || orphanItems[0].PeerSteeredTurn ||
		orphanItems[0].PeerDirection != client.PeerDirectionIncoming ||
		orphanItems[0].PeerMessage == nil || orphanItems[0].PeerMessage.Body != "Take over tests in presenter_test.go." ||
		len(orphanItems[0].PeerMessage.Artifacts) != 1 || orphanItems[0].PeerMessage.Artifacts[0] != "internal/client/presenter_test.go" {
		t.Fatalf("unexpected orphan synthesized peer card: %+v", orphanItems[0])
	}
	if orphanItems[1].PeerTrigger == nil || orphanItems[1].PeerTrigger.MessageID != "pmsg_orphan" {
		t.Fatalf("expected PeerTrigger on assistant turn woken by orphan peer prompt: %+v", orphanItems[1])
	}

	// 3. Reply-to threading & directionality (incoming question -> outgoing answer -> broadcast).
	tlReply := &client.SessionTimeline{
		SessionID: "sess_b",
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-q1",
				FromSessionID: "sess_a",
				FromTitle:     "Alpha Router",
				FromHarness:   protocol.HarnessCodex,
				FromBranch:    "feat/alpha",
				ToSessionID:   "sess_b",
				Kind:          protocol.PeerMsgQuestion,
				Body:          "Are you modifying router.go?\nNeed to know before merge.",
				DeliveredSeq:  1,
				CreatedAt:     base,
			},
			{
				ID:            "pm-a1",
				FromSessionID: "sess_b",
				FromTitle:     "Beta Worker",
				FromHarness:   protocol.HarnessOpenCode,
				FromBranch:    "feat/beta",
				ToSessionID:   "sess_a",
				ToTitle:       "Alpha Router",
				Kind:          protocol.PeerMsgAnswer,
				ReplyToID:     "pm-q1",
				Body:          "Finished router.go edits; safe to merge.",
				DeliveredSeq:  2,
				CreatedAt:     base.Add(time.Second),
			},
			{
				ID:            "pm-bc",
				FromSessionID: "sess_b",
				FromTitle:     "Beta Worker",
				FromHarness:   protocol.HarnessOpenCode,
				ToSessionID:   "",
				Kind:          protocol.PeerMsgInfo,
				Body:          "All checks green.",
				DeliveredSeq:  3,
				CreatedAt:     base.Add(2 * time.Second),
			},
		},
	}
	replyItems := client.BuildInterleavedTimeline(tlReply, protocol.HarnessOpenCode, nil, false)
	if len(replyItems) != 3 {
		t.Fatalf("expected 3 peer items, got %d", len(replyItems))
	}
	if replyItems[0].PeerDirection != client.PeerDirectionIncoming || replyItems[0].PeerReplySender != "" {
		t.Fatalf("unexpected question peer item: %+v", replyItems[0])
	}
	if replyItems[1].PeerDirection != client.PeerDirectionOutgoing ||
		replyItems[1].PeerReplySender != "[codex · feat/alpha]" ||
		replyItems[1].PeerReplyPreview != "Are you modifying router.go?" {
		t.Fatalf("unexpected threaded answer peer item: %+v", replyItems[1])
	}
	if replyItems[2].PeerDirection != client.PeerDirectionBroadcastOut {
		t.Fatalf("expected broadcast_out on self broadcast, got %+v", replyItems[2])
	}
}

func TestResolveSessionDiffCountsPrefersLiveCleanDiff(t *testing.T) {
	base := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)

	snap := client.StateSnapshot{
		Hosts: []client.HostState{
			{Host: protocol.HostInfo{ID: "h1", Name: "dev-box"}},
		},
		Projects: []protocol.Project{
			{ID: "p1", HostID: "h1", Name: "skein", RootPath: "/srv/skein", DefaultBranch: "main"},
		},
		Sessions: map[string]protocol.Session{
			"s-live-session-clean": {
				ID: "s-live-session-clean", HostID: "h1", ProjectID: "p1", WorktreeID: "wt-a",
				Title: "Session clean live diff", Status: protocol.SessionIdle,
				Additions: 15726, Deletions: 3344,
				UpdatedAt: base.Add(4 * time.Minute),
			},
			"s-live-wt-clean": {
				ID: "s-live-wt-clean", HostID: "h1", ProjectID: "p1", WorktreeID: "wt-b",
				Title: "Worktree clean live diff", Status: protocol.SessionIdle,
				Additions: 420, Deletions: 99,
				UpdatedAt: base.Add(3 * time.Minute),
			},
			"s-live-wt-nonzero": {
				ID: "s-live-wt-nonzero", HostID: "h1", ProjectID: "p1", WorktreeID: "wt-c",
				Title: "Worktree non-zero live diff", Status: protocol.SessionIdle,
				Additions: 15726, Deletions: 3344,
				UpdatedAt: base.Add(2 * time.Minute),
			},
			"s-fallback-no-diff": {
				ID: "s-fallback-no-diff", HostID: "h1", ProjectID: "p1", WorktreeID: "wt-d",
				Title: "Fallback without live diff", Status: protocol.SessionIdle,
				Additions: 42, Deletions: 9,
				UpdatedAt: base.Add(1 * time.Minute),
			},
		},
		Diffs: map[string]protocol.DiffUpdatedPayload{
			"s-live-session-clean": {
				WorktreeID:     "wt-a",
				TotalAdditions: 0,
				TotalDeletions: 0,
			},
			"wt-b": {
				WorktreeID:     "wt-b",
				TotalAdditions: 0,
				TotalDeletions: 0,
			},
			"wt-c": {
				WorktreeID: "wt-c",
				Files: []protocol.DiffFileStat{
					{Path: "internal/client/presenter.go", Additions: 7, Deletions: 2},
				},
			},
		},
	}

	buckets := client.BuildAttentionBuckets(snap)
	if len(buckets.Ready) != 4 {
		t.Fatalf("Ready len = %d, want 4: %+v", len(buckets.Ready), buckets.Ready)
	}

	byID := make(map[string]client.AttentionEntry, len(buckets.Ready))
	for _, entry := range buckets.Ready {
		byID[entry.SessionID] = entry
	}

	want := map[string][2]int{
		"s-live-session-clean": {0, 0},
		"s-live-wt-clean":      {0, 0},
		"s-live-wt-nonzero":    {7, 2},
		"s-fallback-no-diff":   {42, 9},
	}
	for sid, counts := range want {
		got, ok := byID[sid]
		if !ok {
			t.Fatalf("missing attention entry for %s", sid)
		}
		if got.Additions != counts[0] || got.Deletions != counts[1] {
			t.Fatalf("session %s diff counts = +%d -%d, want +%d -%d", sid, got.Additions, got.Deletions, counts[0], counts[1])
		}
	}
}

func TestComputeLiveActivityState_ExcludesMutedSessionsPreservesOrphans(t *testing.T) {
	base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

	// 1. Only muted sessions (waiting_approval, waiting_input, running, error, idle) -> completely inactive idle.
	mutedOnly := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "dev-host"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein"}},
		Sessions: map[string]protocol.Session{
			"s-muted-appr": {
				ID: "s-muted-appr", HostID: "h1", ProjectID: "p1", Title: "Muted approval",
				Harness: protocol.HarnessCodex, Status: protocol.SessionWaitingApproval,
				UnreadApprovals: 2, Muted: true, UpdatedAt: base.Add(5 * time.Minute),
			},
			"s-muted-input": {
				ID: "s-muted-input", HostID: "h1", ProjectID: "p1", Title: "Muted question",
				Harness: protocol.HarnessOMP, Status: protocol.SessionWaitingApproval,
				UnreadApprovals: 1, Muted: true, UpdatedAt: base.Add(4 * time.Minute),
			},
			"s-muted-run": {
				ID: "s-muted-run", HostID: "h1", ProjectID: "p1", Title: "Muted runner",
				Harness: protocol.HarnessAntigravity, Status: protocol.SessionRunning,
				Muted: true, UpdatedAt: base.Add(3 * time.Minute),
			},
			"s-muted-err": {
				ID: "s-muted-err", HostID: "h1", ProjectID: "p1", Title: "Muted error",
				Harness: protocol.HarnessOpenCode, Status: protocol.SessionError,
				Muted: true, UpdatedAt: base.Add(2 * time.Minute),
			},
			"s-muted-idle": {
				ID: "s-muted-idle", HostID: "h1", ProjectID: "p1", Title: "Muted idle",
				Harness: protocol.HarnessDroid, Status: protocol.SessionIdle,
				Muted: true, UpdatedAt: base.Add(1 * time.Minute),
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-muted-appr": {
				{ApprovalID: "ap-m1", SessionID: "s-muted-appr", Kind: protocol.ApprovalCommand, Command: "rm -rf /tmp/x", CreatedAt: base.Add(5 * time.Minute)},
			},
			"s-muted-input": {
				{ApprovalID: "ap-m2", SessionID: "s-muted-input", Kind: protocol.ApprovalQuestion, Questions: []protocol.QuestionPrompt{{ID: "q1", Question: "Pick?"}}, CreatedAt: base.Add(4 * time.Minute)},
			},
		},
	}
	gotMutedOnly := client.ComputeLiveActivityState(mutedOnly)
	if gotMutedOnly.Active || gotMutedOnly.Status != client.LiveStatusIdle ||
		gotMutedOnly.SessionID != "" || gotMutedOnly.PendingApprovalCount != 0 ||
		gotMutedOnly.RunningSessionCount != 0 || gotMutedOnly.ActiveCount != 0 ||
		gotMutedOnly.AttentionCount != 0 || gotMutedOnly.FailedCount != 0 ||
		len(gotMutedOnly.Rows) != 0 {
		t.Fatalf("expected muted-only sessions to be completely excluded from LiveActivity, got %+v", gotMutedOnly)
	}

	// 2. Muted waiting_approval + muted error + unmuted running sibling -> only unmuted sibling surfaces.
	mixed := mutedOnly
	mixed.Sessions = map[string]protocol.Session{
		"s-muted-appr":  mutedOnly.Sessions["s-muted-appr"],
		"s-muted-input": mutedOnly.Sessions["s-muted-input"],
		"s-muted-err":   mutedOnly.Sessions["s-muted-err"],
		"s-unmuted-run": {
			ID: "s-unmuted-run", HostID: "h1", ProjectID: "p1", Title: "Active unmuted task",
			Harness: protocol.HarnessCodex, Status: protocol.SessionRunning,
			Muted: false, UpdatedAt: base.Add(1 * time.Minute),
		},
	}
	gotMixed := client.ComputeLiveActivityState(mixed)
	if !gotMixed.Active || gotMixed.Status != client.LiveStatusRunning ||
		gotMixed.SessionID != "s-unmuted-run" || gotMixed.PendingApprovalCount != 0 ||
		gotMixed.RunningSessionCount != 1 || gotMixed.AttentionCount != 0 ||
		gotMixed.ActiveCount != 1 || len(gotMixed.Rows) != 1 ||
		gotMixed.Rows[0].SessionID != "s-unmuted-run" {
		t.Fatalf("expected only unmuted sibling to project, got %+v", gotMixed)
	}

	// 3. True orphan approval (session ID absent from snap.Sessions) stays intact alongside muted sessions.
	withOrphan := mutedOnly
	withOrphan.Approvals = map[string][]protocol.ApprovalRequest{
		"s-muted-appr": mutedOnly.Approvals["s-muted-appr"],
		"s-orphan-live": {
			{ApprovalID: "ap-orph", SessionID: "s-orphan-live", Kind: protocol.ApprovalCommand, Command: "git push --force", CreatedAt: base.Add(6 * time.Minute)},
		},
	}
	gotOrphan := client.ComputeLiveActivityState(withOrphan)
	if !gotOrphan.Active || gotOrphan.Status != client.LiveStatusWaitingApproval ||
		gotOrphan.SessionID != "s-orphan-live" || gotOrphan.PendingApprovalCount != 1 ||
		gotOrphan.AttentionCount != 1 || len(gotOrphan.Rows) != 1 ||
		gotOrphan.Rows[0].SessionID != "s-orphan-live" {
		t.Fatalf("expected orphan approval to remain intact while muted session stays excluded, got %+v", gotOrphan)
	}
}

func TestBuildInterleavedTimeline_UnkeyedSettledBlockDoesNotStealTurnOwnershipOrMetrics(t *testing.T) {
	base := time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC)
	steerXML := `<skein_peer_message id="pmsg_t1" from="sess_a" from_title="Alpha" from_harness="codex" kind="info">
Check presenter metrics
</skein_peer_message>`

	findByKey := func(items []client.TimelineRenderItem, key string) *client.TimelineRenderItem {
		for i := range items {
			if items[i].Key == key {
				return &items[i]
			}
		}
		return nil
	}

	makeBaseTL := func() *client.SessionTimeline {
		return &client.SessionTimeline{
			SessionID: "sess-unkeyed",
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: "Summarize state", Timestamp: base},
				{ID: "st1", Seq: 2, TurnID: "t1", Role: protocol.RoleUser, Steered: true, Content: steerXML, Timestamp: base.Add(time.Second)},
				{ID: "a1", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Summary complete.", Streaming: false, Timestamp: base.Add(3 * time.Second)},
			},
			Thoughts: []client.ThoughtBlock{
				{ThoughtID: "th-unkeyed", Seq: 2, TurnID: "", Content: "Settled unkeyed thought", Completed: true, Timestamp: base.Add(time.Second)},
			},
			ToolCalls: []client.ToolCallState{
				{ToolCallID: "tc-unkeyed", Seq: 3, TurnID: "", Name: "read_file", Kind: "read", Status: "done", Timestamp: base.Add(2 * time.Second)},
			},
			Turns: map[string]client.TurnSummary{
				"t1": {
					TurnID:         "t1",
					StopReason:     "end_turn",
					DurationMs:     3000,
					ActiveStreamMs: 2000,
					Completed:      true,
					Usage: &protocol.TokenUsage{
						InputTokens:  1200,
						OutputTokens: 300,
					},
				},
			},
		}
	}

	const (
		asst1Key   = "a-a1-4"
		unkeyedKey = "asst-pending-sess-unkeyed-thought-th-unkeyed"
	)

	// 1. Answered Turn 1 with settled unkeyed thought+tool: both idle and running sessions
	//    must leave the unkeyed block unbound/non-streaming and preserve Turn 1's TurnMetrics.
	for _, running := range []bool{false, true} {
		items := client.BuildInterleavedTimeline(makeBaseTL(), protocol.HarnessCodex, nil, running)
		asst1 := findByKey(items, asst1Key)
		unkeyed := findByKey(items, unkeyedKey)
		if asst1 == nil || unkeyed == nil {
			t.Fatalf("running=%v: missing expected items (asst1=%v unkeyed=%v) in %+v", running, asst1 != nil, unkeyed != nil, items)
		}
		if unkeyed.TurnID != "" || unkeyed.IsStreaming || unkeyed.PeerTrigger != nil || !unkeyed.IsSyntheticPlaceholder {
			t.Fatalf("running=%v: expected unbound non-streaming unkeyed block with nil PeerTrigger, got %+v", running, unkeyed)
		}
		if unkeyed.Harness != protocol.HarnessCodex {
			t.Fatalf("running=%v: expected unbound unkeyed block harness=codex, got %q", running, unkeyed.Harness)
		}
		if asst1.TurnID != "t1" || asst1.IsStreaming || asst1.PeerTrigger == nil || asst1.PeerTrigger.MessageID != "pmsg_t1" {
			t.Fatalf("running=%v: unexpected Turn 1 assistant block: %+v", running, asst1)
		}
		if asst1.TurnMetrics == nil || asst1.TurnMetrics.IsEstimated || asst1.TurnMetrics.TotalTokens != 1500 || asst1.TurnMetrics.DurationMs != 3000 {
			t.Fatalf("running=%v: Turn 1 real assistant lost TurnMetrics: %+v", running, asst1.TurnMetrics)
		}
	}

	// 2. Subsequent Turn 2 running with user message + keyed Turn 2 tool (no assistant reply message yet):
	//    Turn 2's keyed synthetic block claims "t2", so the settled unkeyed block stays unbound & non-streaming.
	tlTurn2Synth := makeBaseTL()
	tlTurn2Synth.Messages = append(tlTurn2Synth.Messages, client.TimelineMessage{
		ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: "Run checks", Timestamp: base.Add(4 * time.Second),
	})
	tlTurn2Synth.ToolCalls = append(tlTurn2Synth.ToolCalls, client.ToolCallState{
		ToolCallID: "tc2", Seq: 6, TurnID: "t2", Name: "bash", Kind: "execute", Status: "running", Timestamp: base.Add(5 * time.Second),
	})
	itemsT2Synth := client.BuildInterleavedTimeline(tlTurn2Synth, protocol.HarnessCodex, nil, true)
	asst1Synth := findByKey(itemsT2Synth, asst1Key)
	asst2Synth := findByKey(itemsT2Synth, "asst-pending-sess-unkeyed-t2")
	unkeyedSynth := findByKey(itemsT2Synth, unkeyedKey)
	if asst1Synth == nil || asst2Synth == nil || unkeyedSynth == nil {
		t.Fatalf("missing expected items for Turn 2 keyed placeholder: %+v", itemsT2Synth)
	}
	if unkeyedSynth.TurnID != "" || unkeyedSynth.IsStreaming || unkeyedSynth.PeerTrigger != nil {
		t.Fatalf("settled unkeyed block must remain unbound & non-streaming while Turn 2 synthetic placeholder runs: %+v", unkeyedSynth)
	}
	if asst2Synth.TurnID != "t2" || !asst2Synth.IsStreaming || !asst2Synth.IsSyntheticPlaceholder {
		t.Fatalf("expected streaming synthetic Turn 2 block, got %+v", asst2Synth)
	}
	if asst1Synth.TurnMetrics == nil || asst1Synth.TurnMetrics.TotalTokens != 1500 || asst1Synth.TurnMetrics.DurationMs != 3000 {
		t.Fatalf("Turn 1 real assistant lost TurnMetrics during Turn 2 synthetic run: %+v", asst1Synth.TurnMetrics)
	}

	// 3. Subsequent Turn 2 running with user message + active assistant message:
	//    settled unkeyed block stays IsStreaming=false and does not steal Turn 2's TurnID.
	tlTurn2Active := makeBaseTL()
	tlTurn2Active.Messages = append(tlTurn2Active.Messages,
		client.TimelineMessage{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: "Write patch", Timestamp: base.Add(4 * time.Second)},
		client.TimelineMessage{ID: "a2", Seq: 6, TurnID: "t2", Role: protocol.RoleAssistant, Harness: protocol.HarnessAntigravity, Content: "Patching...", Streaming: true, Timestamp: base.Add(5 * time.Second)},
	)
	itemsT2Active := client.BuildInterleavedTimeline(tlTurn2Active, protocol.HarnessCodex, nil, true)
	asst1Active := findByKey(itemsT2Active, asst1Key)
	asst2Active := findByKey(itemsT2Active, "a-a2-6")
	unkeyedActive := findByKey(itemsT2Active, unkeyedKey)
	if asst1Active == nil || asst2Active == nil || unkeyedActive == nil {
		t.Fatalf("missing expected items for Turn 2 active assistant: %+v", itemsT2Active)
	}
	if unkeyedActive.TurnID != "" || unkeyedActive.IsStreaming || unkeyedActive.PeerTrigger != nil {
		t.Fatalf("settled unkeyed block must remain unbound & non-streaming while Turn 2 assistant streams: %+v", unkeyedActive)
	}
	if asst2Active.TurnID != "t2" || !asst2Active.IsStreaming {
		t.Fatalf("expected active streaming Turn 2 assistant block, got %+v", asst2Active)
	}
	if asst1Active.TurnMetrics == nil || asst1Active.TurnMetrics.TotalTokens != 1500 || asst1Active.TurnMetrics.DurationMs != 3000 {
		t.Fatalf("Turn 1 real assistant lost TurnMetrics during Turn 2 assistant stream: %+v", asst1Active.TurnMetrics)
	}
}

func TestBuildInterleavedTimeline_UnkeyedBindsToUnansweredUserTurnAndRespectsCompletion(t *testing.T) {
	base := time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC)
	wakePrompt := `<skein_peer_message id="pmsg_wake" from="sess_a" from_title="Alpha" from_harness="codex" kind="question">
Please verify presenter tests
</skein_peer_message>`
	peerMsg := protocol.PeerMessage{
		ID:            "pmsg_wake",
		ProjectID:     "p1",
		FromSessionID: "sess_a",
		FromTitle:     "Alpha",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		ToSessionID:   "sess_b",
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Please verify presenter tests",
		DeliveredSeq:  3,
		CreatedAt:     base.Add(2 * time.Second),
	}

	makeUnansweredTL := func(turnCompleted bool) *client.SessionTimeline {
		tl := &client.SessionTimeline{
			SessionID: "sess_b",
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Turn 1", Timestamp: base},
				{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Done 1", Timestamp: base.Add(time.Second)},
				{ID: "u2", Seq: 4, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessOMP, Content: wakePrompt, Timestamp: base.Add(3 * time.Second)},
			},
			Thoughts: []client.ThoughtBlock{
				{ThoughtID: "th-u2", Seq: 5, TurnID: "", Content: "Checking tests...", Completed: true, Timestamp: base.Add(4 * time.Second)},
			},
			ToolCalls: []client.ToolCallState{
				{ToolCallID: "tc-u2", Seq: 6, TurnID: "", Name: "go_test", Kind: "execute", Status: "done", Timestamp: base.Add(5 * time.Second)},
			},
			PeerMessages: []protocol.PeerMessage{peerMsg},
		}
		if turnCompleted {
			tl.Turns = map[string]client.TurnSummary{
				"t2": {TurnID: "t2", StopReason: "end_turn", Completed: true},
			}
		}
		return tl
	}

	// 1. Unanswered peer-woken Turn 2 while running and not completed:
	//    unkeyed thoughts/tools bind to "t2", keep lastUserHarness & PeerTrigger, stay IsStreaming=true,
	//    and clear pendingPeerWake so no duplicate tail placeholder is appended.
	liveItems := client.BuildInterleavedTimeline(makeUnansweredTL(false), protocol.HarnessCodex, nil, true)
	if len(liveItems) != 4 {
		t.Fatalf("expected 4 items [u1, a1, peer, unkeyed-t2], got %d: %+v", len(liveItems), liveItems)
	}
	bound := liveItems[3]
	if bound.Kind != client.TimelineKindAssistantTurn || !bound.IsSyntheticPlaceholder {
		t.Fatalf("expected synthetic assistant block at index 3, got %+v", bound)
	}
	if bound.TurnID != "t2" || bound.Harness != protocol.HarnessOMP || !bound.IsStreaming {
		t.Fatalf("expected unkeyed block bound to t2/omp streaming=true, got turn=%q harness=%q streaming=%v", bound.TurnID, bound.Harness, bound.IsStreaming)
	}
	if bound.PeerTrigger == nil || bound.PeerTrigger.MessageID != "pmsg_wake" || bound.PeerTrigger.FromBranch != "feat/alpha" {
		t.Fatalf("expected enriched PeerTrigger preserved on bound unkeyed block, got %+v", bound.PeerTrigger)
	}

	// 2. Same unanswered Turn 2 once tl.Turns["t2"].Completed == true:
	//    remains bound to "t2" with PeerTrigger, but IsStreaming drops to false even if isSessionRunning is true.
	doneItems := client.BuildInterleavedTimeline(makeUnansweredTL(true), protocol.HarnessCodex, nil, true)
	if len(doneItems) != 4 {
		t.Fatalf("expected 4 items for completed unanswered turn, got %d: %+v", len(doneItems), doneItems)
	}
	boundDone := doneItems[3]
	if boundDone.TurnID != "t2" || boundDone.IsStreaming || boundDone.PeerTrigger == nil || boundDone.PeerTrigger.MessageID != "pmsg_wake" {
		t.Fatalf("expected completed bound unkeyed block with IsStreaming=false and PeerTrigger intact, got %+v", boundDone)
	}

	// 3. Synthetic WorkLog block respects isTurnCompleted(lastUserTurnID) when worklog entries are settled.
	tlCompletedWL := &client.SessionTimeline{
		SessionID: "sess-wl-done",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Do work", Timestamp: base},
		},
		WorkLog: []protocol.WorkLogPayload{
			{EntryID: "wl-1", Kind: "edit", Title: "Updated file", Status: "done"},
		},
		Turns: map[string]client.TurnSummary{
			"t1": {TurnID: "t1", Completed: true},
		},
	}
	wlDoneItems := client.BuildInterleavedTimeline(tlCompletedWL, protocol.HarnessCodex, nil, true)
	if len(wlDoneItems) != 2 || wlDoneItems[1].Kind != client.TimelineKindAssistantTurn || wlDoneItems[1].IsStreaming {
		t.Fatalf("expected completed WorkLog synthetic block to have IsStreaming=false, got %+v", wlDoneItems)
	}
}

func TestBuildInterleavedTimeline_CompletedToolOnlyKeyedTurnStaysNonStreamingWhileTurn2Runs(t *testing.T) {
	base := time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)

	tl := &client.SessionTimeline{
		SessionID: "sess-toolonly",
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Harness: protocol.HarnessCodex, Content: "Run lint", Timestamp: base},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Harness: protocol.HarnessAntigravity, Content: "Run tests", Timestamp: base.Add(2 * time.Second)},
		},
		ToolCalls: []client.ToolCallState{
			{ToolCallID: "tc1", Seq: 2, TurnID: "t1", Name: "bash", Kind: "execute", Status: "done", Timestamp: base.Add(time.Second)},
		},
		Turns: map[string]client.TurnSummary{
			"t1": {TurnID: "t1", StopReason: "end_turn", Completed: true},
		},
	}

	items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, true)
	// Expected: [u1, synth-t1 (done), u2, pending-t2 (streaming)]
	if len(items) != 4 {
		t.Fatalf("expected 4 items [u1, synth-t1, u2, pending-t2], got %d: %+v", len(items), items)
	}
	t1Synth := items[1]
	if t1Synth.Kind != client.TimelineKindAssistantTurn || !t1Synth.IsSyntheticPlaceholder || t1Synth.TurnID != "t1" {
		t.Fatalf("expected Turn 1 synthetic block at index 1, got %+v", t1Synth)
	}
	if t1Synth.IsStreaming {
		t.Fatalf("completed tool-only keyed Turn 1 synthetic block must stay IsStreaming=false while Turn 2 runs, got %+v", t1Synth)
	}
	if len(t1Synth.CompletedToolCalls) != 1 || len(t1Synth.ActiveToolCalls) != 0 {
		t.Fatalf("expected 1 completed tool and 0 active tools on Turn 1 synthetic block, got %+v", t1Synth)
	}
	t2Pending := items[3]
	if t2Pending.Kind != client.TimelineKindAssistantTurn || t2Pending.TurnID != "t2" || !t2Pending.IsStreaming {
		t.Fatalf("expected streaming Turn 2 placeholder at index 3, got %+v", t2Pending)
	}
}

func TestBuildAttentionBuckets_SubagentWaitingApprovalPinnedAscAndEnrichedFields(t *testing.T) {
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	doneAt := base.Add(-15 * time.Minute)

	snap := client.StateSnapshot{
		Hosts:    []client.HostState{{Host: protocol.HostInfo{ID: "h1", Name: "local"}}},
		Projects: []protocol.Project{{ID: "p1", HostID: "h1", Name: "skein", RootPath: "/srv/skein"}},
		Sessions: map[string]protocol.Session{
			// Idle parent whose ephemeral child subagent awaits approval -> MUST land in NeedsYou!
			"s-parent-subwait": {
				ID: "s-parent-subwait", HostID: "h1", ProjectID: "p1", Title: "Parent with waiting child",
				Harness: protocol.HarnessCodex, Status: protocol.SessionIdle,
				UpdatedAt: base.Add(20 * time.Minute),
			},
			"s-child-wait": {
				ID: "s-child-wait", ParentSessionID: "s-parent-subwait", HostID: "h1", ProjectID: "p1",
				Title: "Child deployer", Harness: protocol.HarnessOMP, Ephemeral: true,
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1,
				CreatedAt: base.Add(1 * time.Minute), UpdatedAt: base.Add(2 * time.Minute),
			},
			// Pinned approval waiting shorter than unpinned still hoists first.
			"s-appr-pinned-new": {
				ID: "s-appr-pinned-new", HostID: "h1", ProjectID: "p1", Title: "Pinned approval newer",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1, Pinned: true,
				UpdatedAt: base.Add(12 * time.Minute),
			},
			"s-appr-pinned-old": {
				ID: "s-appr-pinned-old", HostID: "h1", ProjectID: "p1", Title: "Pinned approval older",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1, Pinned: true,
				UpdatedAt: base.Add(8 * time.Minute),
			},
			// Working sessions: pinned hoists first; unpinned sorted ascending by active turn StartedAt.
			"s-work-pinned": {
				ID: "s-work-pinned", HostID: "h1", ProjectID: "p1", Title: "Pinned worker",
				Status: protocol.SessionRunning, Pinned: true, UpdatedAt: base.Add(19 * time.Minute),
			},
			"s-work-turn-old": {
				ID: "s-work-turn-old", HostID: "h1", ProjectID: "p1", Title: "Long running turn",
				Status: protocol.SessionRunning, UpdatedAt: base.Add(18 * time.Minute),
			},
			"s-work-turn-new": {
				ID: "s-work-turn-new", HostID: "h1", ProjectID: "p1", Title: "Fresh running turn",
				Status: protocol.SessionRunning, UpdatedAt: base.Add(3 * time.Minute),
			},
			// Settled/ready session with Unread, Muted, and LastCompletedAt.
			"s-ready-meta": {
				ID: "s-ready-meta", HostID: "h1", ProjectID: "p1", Title: "Completed unread muted",
				Status: protocol.SessionIdle, Unread: true, Muted: true,
				LastCompletedAt: &doneAt, UpdatedAt: base.Add(1 * time.Minute),
			},
		},
		Approvals: map[string][]protocol.ApprovalRequest{
			"s-child-wait": {
				{
					ApprovalID: "ap-child-1", SessionID: "s-child-wait", Kind: protocol.ApprovalCommand,
					Command: "git push --force", CreatedAt: base.Add(2 * time.Minute),
				},
			},
			"s-appr-pinned-new": {
				{ApprovalID: "ap-pn", SessionID: "s-appr-pinned-new", Kind: protocol.ApprovalCommand, Command: "echo new", CreatedAt: base.Add(12 * time.Minute)},
			},
			"s-appr-pinned-old": {
				{ApprovalID: "ap-po", SessionID: "s-appr-pinned-old", Kind: protocol.ApprovalCommand, Command: "echo old", CreatedAt: base.Add(8 * time.Minute)},
			},
		},
		Timelines: map[string]*client.SessionTimeline{
			"s-work-turn-old": {
				SessionID: "s-work-turn-old",
				Turns: map[string]client.TurnSummary{
					"t-old": {TurnID: "t-old", StartedAt: base.Add(1 * time.Minute), Completed: false},
				},
			},
			"s-work-turn-new": {
				SessionID: "s-work-turn-new",
				Turns: map[string]client.TurnSummary{
					"t-new": {TurnID: "t-new", StartedAt: base.Add(10 * time.Minute), Completed: false},
				},
			},
		},
	}

	buckets := client.BuildAttentionBuckets(snap)

	// NeedsYou order: pinned ascending [s-appr-pinned-old, s-appr-pinned-new], then unpinned ascending [s-child-wait, s-parent-subwait] (tie-break by ID at +2m).
	wantNeeds := []string{"s-appr-pinned-old", "s-appr-pinned-new", "s-child-wait", "s-parent-subwait"}
	if len(buckets.NeedsYou) != len(wantNeeds) {
		t.Fatalf("NeedsYou len = %d, want %d: %+v", len(buckets.NeedsYou), len(wantNeeds), buckets.NeedsYou)
	}
	for i, wantID := range wantNeeds {
		if buckets.NeedsYou[i].SessionID != wantID {
			t.Fatalf("NeedsYou[%d] = %q, want %q (all=%+v)", i, buckets.NeedsYou[i].SessionID, wantID, buckets.NeedsYou)
		}
	}
	parentEntry := buckets.NeedsYou[3]
	if parentEntry.ReasonKind != client.AttentionReasonApproval ||
		parentEntry.UnreadApprovals != 1 ||
		parentEntry.RiskBoundary != string(protocol.BoundaryDestructiveGit) ||
		parentEntry.ReasonSummary != "git push --force" ||
		parentEntry.WaitingSince == nil || !parentEntry.WaitingSince.Equal(base.Add(2*time.Minute)) {
		t.Fatalf("unexpected parent rollup NeedsYou entry: %+v", parentEntry)
	}

	// Working order: pinned first [s-work-pinned], then unpinned ascending by active turn StartedAt [s-work-turn-old (+1m), s-work-turn-new (+10m)].
	wantWork := []string{"s-work-pinned", "s-work-turn-old", "s-work-turn-new"}
	if len(buckets.Working) != len(wantWork) {
		t.Fatalf("Working len = %d, want %d: %+v", len(buckets.Working), len(wantWork), buckets.Working)
	}
	for i, wantID := range wantWork {
		if buckets.Working[i].SessionID != wantID {
			t.Fatalf("Working[%d] = %q, want %q (all=%+v)", i, buckets.Working[i].SessionID, wantID, buckets.Working)
		}
	}
	if buckets.Working[1].WorkingSince == nil || !buckets.Working[1].WorkingSince.Equal(base.Add(1*time.Minute)) ||
		buckets.Working[2].WorkingSince == nil || !buckets.Working[2].WorkingSince.Equal(base.Add(10*time.Minute)) {
		t.Fatalf("unexpected WorkingSince on turn-tracked working entries: %+v", buckets.Working)
	}

	// Ready entry preserves Unread, Muted, LastCompletedAt and omits WaitingSince/WorkingSince in JSON.
	if len(buckets.Ready) != 1 || buckets.Ready[0].SessionID != "s-ready-meta" {
		t.Fatalf("unexpected Ready bucket: %+v", buckets.Ready)
	}
	readyEntry := buckets.Ready[0]
	if !readyEntry.Unread || !readyEntry.Muted || readyEntry.LastCompletedAt == nil || !readyEntry.LastCompletedAt.Equal(doneAt) ||
		readyEntry.WaitingSince != nil || readyEntry.WorkingSince != nil {
		t.Fatalf("unexpected Ready entry enriched fields: %+v", readyEntry)
	}
	rawJSON, err := json.Marshal(readyEntry)
	if err != nil {
		t.Fatalf("json.Marshal(readyEntry): %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(rawJSON, &wire); err != nil {
		t.Fatalf("json.Unmarshal(readyEntry): %v", err)
	}
	if wire["unread"] != true || wire["muted"] != true || wire["last_completed_at"] == nil {
		t.Fatalf("expected unread/muted/last_completed_at in JSON: %s", string(rawJSON))
	}
	if _, hasWait := wire["waiting_since"]; hasWait {
		t.Fatalf("expected waiting_since omitted on Ready entry: %s", string(rawJSON))
	}
	if _, hasWork := wire["working_since"]; hasWork {
		t.Fatalf("expected working_since omitted on Ready entry: %s", string(rawJSON))
	}
}
