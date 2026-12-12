package daemon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestApprovalQueueQuestionNeverAutoApprovesAndDeliversAnswers(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-q",
		Name:          "proj-q",
		RootPath:      "/workspace",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-q",
		ProjectID:  "proj-q",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionRunning,
		CreatedAt:  now,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	hub := NewEventHub(32)
	q := NewApprovalQueue(st, hub)
	defer q.Close()
	q.SetBoundaryPolicy(ApprovalBoundaryPolicy{AutoApproveWorkspaceWrites: true})
	q.SetWorkspaceResolver(func(string) (string, protocol.AccessMode) {
		return "/workspace", protocol.AccessFullAuto
	})

	req := protocol.ApprovalRequest{
		ApprovalID: "apr-q-1",
		SessionID:  "sess-q",
		TurnID:     "turn-1",
		Kind:       protocol.ApprovalQuestion,
		Title:      "Choose strategy",
		Questions: []protocol.QuestionPrompt{
			{
				ID:       "strategy",
				Question: "Squash or rebase?",
				Options: []protocol.QuestionOption{
					{ID: "squash", Label: "Squash"},
					{ID: "rebase", Label: "Rebase"},
				},
			},
		},
	}

	resCh := make(chan protocol.ApprovalResolution, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := q.RequestApproval(ctx, req)
		if err != nil {
			errCh <- err
			return
		}
		resCh <- res
	}()

	// Wait for the pending question to appear (confirming it was NOT auto-approved).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pending := q.ListPending("sess-q")
		if len(pending) == 1 {
			if pending[0].Boundary != protocol.BoundaryQuestion {
				t.Fatalf("expected BoundaryQuestion, got %q", pending[0].Boundary)
			}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if pending := q.ListPending("sess-q"); len(pending) != 1 {
		t.Fatalf("expected 1 pending question (never auto-approved), got %d", len(pending))
	}

	submitted := []protocol.QuestionAnswer{
		{QuestionID: "strategy", OptionIDs: []string{"squash"}},
	}
	resolved, err := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr-q-1",
		SessionID:  "sess-q",
		Decision:   protocol.DecisionAnswer,
		Answers:    submitted,
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Decision != protocol.DecisionAnswer || len(resolved.Answers) != 1 || resolved.Answers[0].OptionIDs[0] != "squash" {
		t.Fatalf("unexpected resolved payload: %+v", resolved)
	}

	select {
	case err := <-errCh:
		t.Fatalf("RequestApproval failed: %v", err)
	case got := <-resCh:
		if got.Decision != protocol.DecisionAnswer || len(got.Answers) != 1 || got.Answers[0].OptionIDs[0] != "squash" {
			t.Fatalf("adapter received unexpected resolution: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RequestApproval to unblock")
	}
}
