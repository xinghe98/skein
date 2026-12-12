package omp

import (
	"encoding/json"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestOMPInteractiveQuestionClassificationAndResponseMapping(t *testing.T) {
	// Tool approval select must stay an approval, NOT a question.
	approvalFrame := extensionUIRequestFrame{
		ID:      "ui-apr",
		Method:  "select",
		Title:   "Allow tool: bash\nCommand:\n  go test ./...",
		Options: []string{"Approve", "Approve bash for this session", "Deny"},
	}
	if !isOMPApprovalSelectPrompt(approvalFrame) {
		t.Fatal("expected tool approval select to be classified as approval")
	}

	// Non-approval select must be classified as an interactive question.
	selectQuestion := extensionUIRequestFrame{
		ID:      "ui-q-select",
		Method:  "select",
		Title:   "Pick database engine",
		Message: "Which database should we initialize?",
		Options: []string{"SQLite", "PostgreSQL"},
	}
	if isOMPApprovalSelectPrompt(selectQuestion) {
		t.Fatal("expected database choice select NOT to be classified as approval")
	}
	req := buildOMPQuestionPrompt(selectQuestion, "sess-omp-q", "turn-1")
	if len(req.Questions) != 1 || len(req.Questions[0].Options) != 2 || req.Title != "Pick database engine" || req.Message == "" {
		t.Fatalf("unexpected select question prompt: %+v", req)
	}

	resp := buildOMPQuestionUIResponse(selectQuestion.ID, selectQuestion.Method, selectQuestion.Options, protocol.ApprovalResolution{
		Decision: protocol.DecisionAnswer,
		Answers: []protocol.QuestionAnswer{
			{QuestionID: req.Questions[0].ID, OptionIDs: []string{req.Questions[0].Options[1].ID}},
		},
	})
	if resp.Value == nil || *resp.Value != "PostgreSQL" {
		t.Fatalf("expected selected value 'PostgreSQL', got %+v", resp)
	}

	// Editor dialog -> multiline free-text with prefill.
	editorFrame := extensionUIRequestFrame{
		ID:          "ui-q-editor",
		Method:      "editor",
		Title:       "Edit commit message",
		Placeholder: "feat: ...",
		Prefill:     "feat: initial",
	}
	ereq := buildOMPQuestionPrompt(editorFrame, "sess-omp-q", "turn-1")
	if len(ereq.Questions) != 1 || !ereq.Questions[0].Multiline || ereq.Questions[0].InitialValue != "feat: initial" || ereq.Questions[0].Placeholder != "feat: ..." {
		t.Fatalf("unexpected editor question prompt: %+v", ereq)
	}
	editResp := buildOMPQuestionUIResponse(editorFrame.ID, editorFrame.Method, editorFrame.Options, protocol.ApprovalResolution{
		Decision: protocol.DecisionAnswer,
		Answers:  []protocol.QuestionAnswer{{QuestionID: ereq.Questions[0].ID, Other: "feat: updated"}},
	})
	if editResp.Value == nil || *editResp.Value != "feat: updated" {
		t.Fatalf("expected editor value 'feat: updated', got %+v", editResp)
	}
	cancelResp := buildOMPQuestionUIResponse(editorFrame.ID, editorFrame.Method, editorFrame.Options, protocol.ApprovalResolution{
		Decision: protocol.DecisionDeny,
	})
	if cancelResp.Cancelled == nil || !*cancelResp.Cancelled {
		t.Fatalf("expected cancelled:true on deny, got %+v", cancelResp)
	}

	// Structured form with questions produces multi-question prompt.
	structuredForm := extensionUIRequestFrame{
		ID:        "ui-form-structured",
		Method:    "form",
		Title:     "Deploy Form",
		Questions: json.RawMessage(`[{"id":"env","header":"Env","question":"Which env?","options":[{"label":"prod"},{"label":"dev"}]},{"id":"tag","header":"Tag","question":"Release tag?","allowOther":true}]`),
	}
	formReq := buildOMPQuestionPrompt(structuredForm, "sess-omp-q", "turn-1")
	if len(formReq.Questions) != 2 || formReq.Questions[0].ID != "env" || formReq.Questions[1].ID != "tag" {
		t.Fatalf("expected structured form with 2 questions, got %+v", formReq.Questions)
	}
}
