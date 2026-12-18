package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestAppendEvent_LateApprovalCancelDoesNotClobberSessionError(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-1",
		Name:          "demo",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("upsert project: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:        "sess-1",
		ProjectID: "proj-1",
		Title:     "Quota recovery",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if _, err := st.AppendEvent(ctx, "sess-1", "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "t1",
		Harness: protocol.HarnessAntigravity,
		Prompt:  "hello",
	}); err != nil {
		t.Fatalf("append turn started: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess-1", "t1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "ask_question",
		Status:     "running",
	}); err != nil {
		t.Fatalf("append tool started: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess-1", "t1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-1",
		SessionID:  "sess-1",
		Title:      "ask_question",
	}); err != nil {
		t.Fatalf("append approval requested: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess-1", "t1", protocol.EventSessionError, protocol.SessionErrorPayload{
		Recoverable: true,
		Error:       *protocol.NewRPCError(protocol.CodeRateLimited, protocol.ErrQuotaExhausted, "model_usage_exhausted", nil),
	}); err != nil {
		t.Fatalf("append session error: %v", err)
	}
	if _, err := st.AppendEvent(ctx, "sess-1", "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t1",
		StopReason: "error",
		Harness:    protocol.HarnessAntigravity,
	}); err != nil {
		t.Fatalf("append turn completed: %v", err)
	}
	// Late elicitation cancel with legacy "context canceled" note must NOT revert status to running.
	if _, err := st.AppendEvent(ctx, "sess-1", "t1", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "appr-1",
		SessionID:  "sess-1",
		Decision:   protocol.DecisionDeny,
		Note:       "context canceled",
	}); err != nil {
		t.Fatalf("append approval resolved: %v", err)
	}

	sess, err := st.GetSession(ctx, "sess-1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Status != protocol.SessionError {
		t.Fatalf("Status = %q, want %q", sess.Status, protocol.SessionError)
	}
	if sess.UnreadApprovals != 0 {
		t.Fatalf("UnreadApprovals = %d, want 0", sess.UnreadApprovals)
	}
	digest, err := st.GetSessionDigest(ctx, "sess-1")
	if err != nil {
		t.Fatalf("get digest: %v", err)
	}
	if digest.ActiveTool != "" || digest.PendingApproval != nil {
		t.Fatalf("expected active_tool & pending_approval cleared in digest, got %+v", digest)
	}
}
