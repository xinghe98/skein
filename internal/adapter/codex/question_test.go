package codex

import (
	"encoding/json"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestCodexRequestUserInputAndFormElicitationMapping(t *testing.T) {
	s := &Session{
		sessionID:   "sess-codex-q",
		accessMode:  protocol.AccessFullAuto,
	}

	// 1. item/tool/requestUserInput -> ApprovalQuestion + exact Codex wire answers map.
	var userInputParams approvalRequestParams
	rawUserInput := json.RawMessage(`{
		"itemId": "item-1",
		"questions": [
			{
				"id": "target",
				"header": "Target",
				"question": "Which target?",
				"options": [
					{"label": "Staging", "description": "Safe test env"},
					{"label": "Production", "description": "Live users"}
				]
			},
			{
				"id": "notes",
				"header": "Notes",
				"question": "Release notes?",
				"isOther": true,
				"isSecret": true
			}
		]
	}`)
	if err := json.Unmarshal(rawUserInput, &userInputParams); err != nil {
		t.Fatalf("unmarshal userInputParams: %v", err)
	}

	req, form := s.buildApprovalRequest("item/tool/requestUserInput", "apr-c-1", "turn-1", userInputParams)
	if form != nil {
		t.Fatalf("expected nil elicitation form for requestUserInput, got %+v", form)
	}
	if req.Kind != protocol.ApprovalQuestion || req.Boundary != protocol.BoundaryQuestion {
		t.Fatalf("expected ApprovalQuestion/BoundaryQuestion, got %s/%s", req.Kind, req.Boundary)
	}
	if len(req.Questions) != 2 || !req.Questions[1].IsSecret || !req.Questions[1].AllowOther {
		t.Fatalf("unexpected built questions: %+v", req.Questions)
	}

	wireRes := buildCodexUserInputWireResult(req.Questions, []protocol.QuestionAnswer{
		{QuestionID: "target", OptionIDs: []string{req.Questions[0].Options[1].ID}},
		{QuestionID: "notes", Other: "ship carefully"},
	}, false)
	wireJSON, err := json.Marshal(wireRes)
	if err != nil {
		t.Fatalf("marshal wireRes: %v", err)
	}
	var decoded struct {
		Answers map[string]struct {
			Answers []string `json:"answers"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(wireJSON, &decoded); err != nil {
		t.Fatalf("unmarshal wireRes: %v", err)
	}
	if got := decoded.Answers["target"].Answers; len(got) != 1 || got[0] != "Production" {
		t.Fatalf("expected target=['Production'], got %#v", got)
	}
	if got := decoded.Answers["notes"].Answers; len(got) != 1 || got[0] != "ship carefully" {
		t.Fatalf("expected notes=['ship carefully'], got %#v", got)
	}

	// Cancelled requestUserInput produces empty answers map.
	cancelWire := buildCodexUserInputWireResult(req.Questions, nil, true)
	cancelJSON, _ := json.Marshal(cancelWire)
	var decodedCancel struct {
		Answers map[string]any `json:"answers"`
	}
	_ = json.Unmarshal(cancelJSON, &decodedCancel)
	if len(decodedCancel.Answers) != 0 {
		t.Fatalf("expected empty answers on cancel, got %#v", decodedCancel.Answers)
	}

	// 2. mcpServer/elicitation/request (mode=form) -> ParsedElicitationForm + ApprovalQuestion.
	var elicitParams approvalRequestParams
	rawElicit := json.RawMessage(`{
		"serverName": "deploy-mcp",
		"mode": "form",
		"message": "Confirm rollout",
		"requestedSchema": {
			"type": "object",
			"required": ["confirm"],
			"properties": {
				"confirm": {"type": "boolean", "title": "Continue?"}
			}
		}
	}`)
	if err := json.Unmarshal(rawElicit, &elicitParams); err != nil {
		t.Fatalf("unmarshal elicitParams: %v", err)
	}
	elicitReq, parsedForm := s.buildApprovalRequest("mcpServer/elicitation/request", "apr-c-2", "turn-1", elicitParams)
	if parsedForm == nil || elicitReq.Kind != protocol.ApprovalQuestion || elicitReq.Title != "deploy-mcp" {
		t.Fatalf("unexpected form elicitation request: req=%+v form=%+v", elicitReq, parsedForm)
	}
	content, err := parsedForm.BuildContent([]protocol.QuestionAnswer{
		{QuestionID: elicitReq.Questions[0].ID, OptionIDs: []string{elicitReq.Questions[0].Options[0].ID}},
	})
	if err != nil {
		t.Fatalf("BuildContent: %v", err)
	}
	if content["confirm"] != true {
		t.Fatalf("expected confirm=true, got %#v", content)
	}
}
