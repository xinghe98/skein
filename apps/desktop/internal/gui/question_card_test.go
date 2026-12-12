package gui

import (
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopStructuredQuestionStateAndSubmit(t *testing.T) {
	app := New(Options{Headless: true})
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread in headless default state")
	}
	th.PendingApproval = &protocol.ApprovalRequest{
		ApprovalID: "apr-q-desk",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Setup wizard",
		Questions: []protocol.QuestionPrompt{
			{
				ID:         "mode",
				Header:     "Mode",
				Question:   "Choose mode",
				AllowOther: true,
				Options: []protocol.QuestionOption{
					{ID: "fast", Label: "Fast"},
					{ID: "thorough", Label: "Thorough"},
				},
			},
			{
				ID:           "note",
				Header:       "Note",
				Question:     "Extra notes",
				InitialValue: "default note",
				Skippable:    true,
			},
		},
	}

	app.syncQuestionDraftForApproval(th.PendingApproval)
	if app.questionApprovalID != "apr-q-desk" || app.questionStepIdx != 0 {
		t.Fatalf("unexpected initial question state: id=%q step=%d", app.questionApprovalID, app.questionStepIdx)
	}
	if app.questionOtherMap["note"] != "default note" {
		t.Fatalf("expected free-text initial_value prefilled, got %q", app.questionOtherMap["note"])
	}

	// Required question 0 is not yet answered.
	if isDesktopQuestionStepAnswered(th.PendingApproval.Questions[0], app.questionSelected["mode"], app.questionOtherMap["mode"]) {
		t.Fatal("expected required question 0 to be unanswered initially")
	}

	// Select option on step 0, advance to step 1, verify answers assembly.
	app.toggleQuestionOption(th.PendingApproval, th.PendingApproval.Questions[0], 0, "thorough")
	if !isDesktopQuestionStepAnswered(th.PendingApproval.Questions[0], app.questionSelected["mode"], "") {
		t.Fatal("expected question 0 to be answered after selecting option")
	}

	app.selectQuestionStep(th.PendingApproval, 1)
	if app.questionStepIdx != 1 || app.questionOtherSig.Peek() != "default note" {
		t.Fatalf("expected step 1 with prefilled signal, got step=%d text=%q", app.questionStepIdx, app.questionOtherSig.Peek())
	}
	app.questionOtherSig.Set("custom note")

	answers := app.buildDesktopQuestionAnswers(th.PendingApproval)
	if len(answers) != 2 {
		t.Fatalf("expected 2 answers, got %d", len(answers))
	}
	if answers[0].QuestionID != "mode" || len(answers[0].OptionIDs) != 1 || answers[0].OptionIDs[0] != "thorough" {
		t.Fatalf("unexpected answer[0]: %+v", answers[0])
	}
	if answers[1].QuestionID != "note" || answers[1].Other != "custom note" {
		t.Fatalf("unexpected answer[1]: %+v", answers[1])
	}

	// Submitting clears PendingApproval in headless local mode.
	app.resolveQuestion(false)
	if th.PendingApproval != nil {
		t.Fatalf("expected PendingApproval cleared after resolveQuestion, got %+v", th.PendingApproval)
	}
}
