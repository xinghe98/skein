package client

import (
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestResolveTimelineLiveStatusPriorityAndPhases(t *testing.T) {
	tests := []struct {
		name      string
		in        TimelineLiveStatusInput
		wantAct   bool
		wantPhase TimelineLivePhase
		wantDet   string
		wantCnt   int
	}{
		{
			name:    "idle completed session hides bottom status",
			in:      TimelineLiveStatusInput{SessionStatus: protocol.SessionIdle, IsRunning: false},
			wantAct: false,
		},
		{
			name: "archived session stays hidden even if running flag set",
			in: TimelineLiveStatusInput{
				SessionStatus: protocol.SessionRunning,
				Archived:      true,
				IsRunning:     true,
			},
			wantAct: false,
		},
		{
			name: "error session hides live status",
			in: TimelineLiveStatusInput{
				SessionStatus: protocol.SessionError,
				IsRunning:     true,
			},
			wantAct: false,
		},
		{
			name: "stopped session hides live status",
			in: TimelineLiveStatusInput{
				SessionStatus: protocol.SessionStopped,
				IsRunning:     true,
			},
			wantAct: false,
		},
		{
			name: "starting draft session takes precedence",
			in: TimelineLiveStatusInput{
				IsStartingSession: true,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseStarting,
		},
		{
			name: "waiting approval beats running activity and streaming",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionWaitingApproval,
				IsRunning:           false,
				HasPendingApproval:  true,
				HasActiveActivity:   true,
				HasStreamingContent: true,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseWaitingApproval,
		},
		{
			name: "waiting question uses dedicated question phase",
			in: TimelineLiveStatusInput{
				SessionStatus:      protocol.SessionWaitingApproval,
				HasPendingApproval: true,
				IsQuestionApproval: true,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseWaitingQuestion,
		},
		{
			name: "active command takes precedence over thinking and streaming",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasActiveThought:    true,
				HasStreamingContent: true,
				HasActiveActivity:   true,
				ActiveActivityCat:   ActivityCategoryCommand,
				ActiveActivityName:  "run_command",
				ActiveActivityTitle: "go test ./internal/client/...",
				ActiveActivityCount: 2,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseRunningCommand,
			wantDet:   "go test ./internal/client/...",
			wantCnt:   2,
		},
		{
			name: "active file edit maps to editing_files",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasActiveActivity:   true,
				ActiveActivityCat:   ActivityCategoryEdit,
				ActiveActivityName:  "edit_file",
				ActiveActivityTitle: "TurnMetricsBadge.kt",
				ActiveActivityCount: 1,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseEditingFiles,
			wantDet:   "TurnMetricsBadge.kt",
			wantCnt:   1,
		},
		{
			name: "active scan tool maps to searching",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasActiveActivity:   true,
				ActiveActivityCat:   ActivityCategoryTool,
				ActiveActivityKind:  "grep",
				ActiveActivityName:  "grep_search",
				ActiveActivityTitle: "Search TurnMetricsFooter",
				ActiveActivityCount: 1,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseSearching,
			wantDet:   "Search TurnMetricsFooter",
			wantCnt:   1,
		},
		{
			name: "active subagent maps to running_subagent",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasActiveActivity:   true,
				ActiveActivityCat:   ActivityCategorySubagent,
				ActiveActivityName:  "invoke_subagent",
				ActiveActivityTitle: "Desktop UI implementer",
				ActiveActivityCount: 1,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseRunningSubagent,
			wantDet:   "Desktop UI implementer",
			wantCnt:   1,
		},
		{
			name: "active generic tool maps to running_tool",
			in: TimelineLiveStatusInput{
				SessionStatus:      protocol.SessionRunning,
				IsRunning:          true,
				HasActiveActivity:  true,
				ActiveActivityCat:  ActivityCategoryTool,
				ActiveActivityName: "mcp_build_artifact",
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseRunningTool,
			wantDet:   "mcp_build_artifact",
			wantCnt:   1,
		},
		{
			name: "active tool fallback classifies when activity list has not synced yet",
			in: TimelineLiveStatusInput{
				SessionStatus:      protocol.SessionRunning,
				IsRunning:          true,
				ActiveToolFallback: "bash",
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseRunningCommand,
			wantDet:   "bash",
			wantCnt:   1,
		},
		{
			name: "thinking without streaming content reports thinking",
			in: TimelineLiveStatusInput{
				SessionStatus:    protocol.SessionRunning,
				IsRunning:        true,
				HasActiveThought: true,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseThinking,
		},
		{
			name: "streaming reply content without active thought reports streaming",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasStreamingContent: true,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseStreaming,
		},
		{
			name: "streaming reply with stale uncompleted thought favors streaming when message seq is newer",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasActiveThought:    true,
				HasStreamingContent: true,
				LatestThoughtSeq:    12,
				LatestMessageSeq:    18,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseStreaming,
		},
		{
			name: "new thought started after partial message favors thinking when thought seq is newer",
			in: TimelineLiveStatusInput{
				SessionStatus:       protocol.SessionRunning,
				IsRunning:           true,
				HasActiveThought:    true,
				HasStreamingContent: true,
				LatestThoughtSeq:    22,
				LatestMessageSeq:    18,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseThinking,
		},
		{
			name: "running session with empty gap between steps reports working fallback",
			in: TimelineLiveStatusInput{
				SessionStatus: protocol.SessionRunning,
				IsRunning:     true,
			},
			wantAct:   true,
			wantPhase: TimelineLivePhaseWorking,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveTimelineLiveStatus(tc.in)
			if got.Active != tc.wantAct {
				t.Fatalf("Active = %v, want %v (full=%+v)", got.Active, tc.wantAct, got)
			}
			if got.Phase != tc.wantPhase {
				t.Fatalf("Phase = %q, want %q (full=%+v)", got.Phase, tc.wantPhase, got)
			}
			if tc.wantDet != "" && got.Detail != tc.wantDet {
				t.Fatalf("Detail = %q, want %q", got.Detail, tc.wantDet)
			}
			if tc.wantCnt > 0 && got.ActiveCount != tc.wantCnt {
				t.Fatalf("ActiveCount = %d, want %d", got.ActiveCount, tc.wantCnt)
			}
		})
	}
}

func TestResolveTimelineLiveStatusFromSnapshotAndDetailNormalization(t *testing.T) {
	sess := protocol.Session{
		ID:     "sess-live-1",
		Status: protocol.SessionRunning,
	}
	tl := &SessionTimeline{
		SessionID: sess.ID,
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Run full checks"},
			{ID: "a1", Seq: 5, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Streaming long reply...", Streaming: true},
		},
		Thoughts: []ThoughtBlock{
			{ThoughtID: "th1", Seq: 2, TurnID: "t1", Content: "Planning steps", Completed: true},
		},
		ToolCalls: []ToolCallState{
			{ToolCallID: "tc1", Seq: 3, TurnID: "t1", Kind: "command", Name: "bash", Status: "running"},
		},
		WorkLog: []protocol.WorkLogPayload{
			{EntryID: "tc1", TurnID: "t1", Kind: "command", Title: "go test\n  ./...", Status: "running"},
		},
	}

	// Active tool takes precedence over streaming reply text.
	gotTool := ResolveTimelineLiveStatusFromSnapshot(sess, tl, "", false, false, false)
	if !gotTool.Active || gotTool.Phase != TimelineLivePhaseRunningCommand || gotTool.Detail != "go test ./..." {
		t.Fatalf("expected active command status, got %+v", gotTool)
	}

	// Once tool finishes, streaming reply text drives streaming phase.
	tl.ToolCalls[0].Status = "done"
	tl.WorkLog[0].Status = "done"
	gotStream := ResolveTimelineLiveStatusFromSnapshot(sess, tl, "", false, false, false)
	if !gotStream.Active || gotStream.Phase != TimelineLivePhaseStreaming {
		t.Fatalf("expected streaming phase after tool done, got %+v", gotStream)
	}

	// Once message finishes and session becomes idle, status hides cleanly.
	tl.Messages[1].Streaming = false
	sess.Status = protocol.SessionIdle
	gotDone := ResolveTimelineLiveStatusFromSnapshot(sess, tl, "", false, false, false)
	if gotDone.Active {
		t.Fatalf("expected inactive status when idle and done, got %+v", gotDone)
	}

	// Detail truncation preserves valid UTF-8 runes with trailing ellipsis.
	longZh := "正在分析超长会话日志与全链路状态同步门禁并且校验桌面端和移动端的渲染性能指标以确保不会出现卡死或者渲染异常情况"
	norm := NormalizeLiveStatusDetail("  "+longZh+"\n\t第二行  ", 24)
	if len([]rune(norm)) != 24 || !([]rune(norm)[23] == '…') {
		t.Fatalf("expected 24-rune truncated detail ending in ellipsis, got %q (%d runes)", norm, len([]rune(norm)))
	}
}
