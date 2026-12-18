package client

import (
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestProjection_QuotaExhaustedSettlesToolsAndAllowsCleanHandoff(t *testing.T) {
	ps := newProjectionStore()
	now := time.Now().UTC()
	sid := "sess_quota"

	// 1. Create session + start turn + start Run ask_question + spawn background child subagent.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       1,
		SessionID: sid,
		Type:      protocol.EventSessionCreated,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.Session{
			ID:        sid,
			HostID:    "local",
			ProjectID: "proj-1",
			Title:     "Quota test",
			Harness:   protocol.HarnessAntigravity,
			Model:     "gemini-4-neon",
			Status:    protocol.SessionIdle,
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       2,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventTurnStarted,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Harness: protocol.HarnessAntigravity,
			Prompt:  "Review project",
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       3,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventToolCallStarted,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.ToolCallPayload{
			ToolCallID: "tc-ask",
			Name:       "ask_question",
			Kind:       "other",
			Status:     "running",
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       4,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventWorkLogEntry,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.WorkLogPayload{
			EntryID: "tc-ask",
			Kind:    "tool",
			Title:   "Run ask_question",
			Status:  "running",
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       5,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventWorkLogEntry,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.WorkLogPayload{
			EntryID: "peer_spawn_child1",
			Kind:    "subagent",
			Title:   "Background child",
			Status:  "running",
			Subagent: &protocol.SubagentRunMeta{
				ChildSessionID: "child-1",
				Harness:        protocol.HarnessCodex,
				Ephemeral:      true,
			},
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       6,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventApprovalRequested,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.ApprovalRequest{
			ApprovalID: "appr-1",
			SessionID:  sid,
			Title:      "Ask question",
		}),
	})

	// 2. ACP returns quota exhausted (Recoverable: true because process stays alive).
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       7,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventSessionError,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.SessionErrorPayload{
			Recoverable: true,
			Error: *protocol.NewRPCError(
				protocol.CodeRateLimited,
				protocol.ErrQuotaExhausted,
				"ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
				nil,
			),
		}),
	})
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       8,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventTurnCompleted,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.TurnCompletedPayload{
			TurnID:     "turn-1",
			StopReason: "error",
			Harness:    protocol.HarnessAntigravity,
		}),
	})
	// Late elicitation cancellation with legacy "context canceled" note arrives AFTER turn error.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       9,
		SessionID: sid,
		TurnID:    "turn-1",
		Type:      protocol.EventApprovalResolved,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.ApprovalResolution{
			ApprovalID: "appr-1",
			SessionID:  sid,
			Decision:   protocol.DecisionDeny,
			Note:       "context canceled",
		}),
	})

	snap := ps.snapshot(nil)
	sess := snap.Sessions[sid]
	tl := snap.Timelines[sid]

	if sess.Status != protocol.SessionError {
		t.Fatalf("Status = %q, want %q (late approval cancel must not flip back to running)", sess.Status, protocol.SessionError)
	}
	if IsSessionEffectivelyRunning(sess, tl) {
		t.Fatal("session must NOT appear running after quota exhaustion")
	}
	if tl.LastError == nil || tl.LastError.Error.ErrorCode != protocol.ErrQuotaExhausted {
		t.Fatalf("unexpected LastError: %+v", tl.LastError)
	}
	if len(tl.ToolCalls) != 1 || tl.ToolCalls[0].Status != "failed" {
		t.Fatalf("orphaned ask_question tool call must be finalized to failed, got %+v", tl.ToolCalls)
	}
	// Non-subagent worklog closed to failed, cross-harness child subagent worklog preserved.
	var askStatus, childStatus string
	for _, wl := range tl.WorkLog {
		switch wl.EntryID {
		case "tc-ask":
			askStatus = wl.Status
		case "peer_spawn_child1":
			childStatus = wl.Status
		}
	}
	if askStatus != "failed" {
		t.Fatalf("tc-ask worklog status = %q, want failed", askStatus)
	}
	if childStatus != "running" {
		t.Fatalf("child subagent worklog status = %q, want running preserved", childStatus)
	}

	// 3. Switch harness -> daemon emits EventSessionUpdated with Status: SessionIdle.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       10,
		SessionID: sid,
		Type:      protocol.EventSessionUpdated,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.Session{
			ID:        sid,
			HostID:    "local",
			ProjectID: "proj-1",
			Title:     "Quota test",
			Harness:   protocol.HarnessCodex,
			Model:     "gpt-5.4",
			Status:    protocol.SessionIdle,
		}),
	})
	snap = ps.snapshot(nil)
	if snap.Sessions[sid].Status != protocol.SessionIdle {
		t.Fatalf("after switch harness, Status = %q, want idle", snap.Sessions[sid].Status)
	}
	if snap.Timelines[sid].LastError != nil {
		t.Fatalf("after switch harness to idle, LastError should be nil, got %+v", snap.Timelines[sid].LastError)
	}

	// 4. Starting a new turn also clears any prior LastError cleanly.
	ps.applyEvent("local", protocol.EventEnvelope{
		Seq:       11,
		SessionID: sid,
		TurnID:    "turn-2",
		Type:      protocol.EventTurnStarted,
		Timestamp: now,
		Payload: mustMarshalPayload(t, protocol.TurnStartedPayload{
			TurnID:  "turn-2",
			Harness: protocol.HarnessCodex,
			Prompt:  "Continue",
		}),
	})
	snap = ps.snapshot(nil)
	live := ResolveTimelineLiveStatusFromSnapshot(snap.Sessions[sid], snap.Timelines[sid], "", false, false, false)
	if live.Phase == TimelineLivePhaseRunningTool {
		t.Fatalf("new turn must not show stale RunningTool from failed turn-1: %+v", live)
	}
}
