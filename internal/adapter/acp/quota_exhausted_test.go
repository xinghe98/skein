package acp

import (
	"context"
	"testing"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestConvertACPError_ClassifiesQuotaExhausted(t *testing.T) {
	reqErr := &acp.RequestError{
		Code:    -32603,
		Message: "Internal error: Agent turn ended: model_usage_exhausted",
	}
	rpcErr := convertACPError("ACP prompt failed", reqErr, "")
	if rpcErr.ErrorCode != protocol.ErrQuotaExhausted {
		t.Fatalf("ErrorCode = %q, want %q", rpcErr.ErrorCode, protocol.ErrQuotaExhausted)
	}
	if rpcErr.Code != protocol.CodeRateLimited {
		t.Fatalf("Code = %d, want %d", rpcErr.Code, protocol.CodeRateLimited)
	}
	if !protocol.IsQuotaExhaustedRPCError(rpcErr) {
		t.Fatal("IsQuotaExhaustedRPCError returned false")
	}
}

func TestFinalizeOpenToolsLocked_DrainsAndMarksFailed(t *testing.T) {
	s := &sessionHandle{
		tools: map[string]*trackedToolCall{
			"tool-ask": {
				id:      "tool-ask",
				name:    "ask_question",
				title:   "Run ask_question",
				acpKind: acp.ToolKindOther,
				status:  acp.ToolCallStatusInProgress,
			},
		},
	}

	events := s.finalizeOpenToolsLocked("turn-1", "failed")
	if len(s.tools) != 0 {
		t.Fatalf("expected s.tools drained, still has %d entries", len(s.tools))
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2 (ToolCallUpdated + WorkLogEntry)", len(events))
	}
	if events[0].typ != protocol.EventToolCallUpdated {
		t.Fatalf("events[0].typ = %q, want EventToolCallUpdated", events[0].typ)
	}
	tc, ok := events[0].payload.(protocol.ToolCallUpdatePayload)
	if !ok || tc.ToolCallID != "tool-ask" || tc.Status != "failed" {
		t.Fatalf("unexpected ToolCallUpdatePayload: %#v", events[0].payload)
	}
	wl, ok := events[1].payload.(protocol.WorkLogPayload)
	if !ok || wl.EntryID != "tool-ask" || wl.Status != "failed" {
		t.Fatalf("unexpected WorkLogPayload: %#v", events[1].payload)
	}
}

func TestSessionSnapshotLocked_PreservesErrorStatus(t *testing.T) {
	s := &sessionHandle{
		profile: harnessProfile{kind: protocol.HarnessAntigravity},
		status:  protocol.SessionError,
	}
	snap := s.sessionSnapshotLocked()
	if snap.Status != protocol.SessionError {
		t.Fatalf("Status = %q, want %q", snap.Status, protocol.SessionError)
	}

	s.activeTurn = &turnState{turnID: "t1", promptCtx: context.Background()}
	snap = s.sessionSnapshotLocked()
	if snap.Status != protocol.SessionRunning {
		t.Fatalf("Status with activeTurn = %q, want %q", snap.Status, protocol.SessionRunning)
	}

	s.closed = true
	snap = s.sessionSnapshotLocked()
	if snap.Status != protocol.SessionStopped {
		t.Fatalf("Status when closed = %q, want %q", snap.Status, protocol.SessionStopped)
	}
}
