package acp

import (
	"context"
	"encoding/json"
	"testing"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestCreateElicitationFormAcceptAndCancel(t *testing.T) {
	ctx := context.Background()
	var capturedReq protocol.ApprovalRequest
	nextDecision := protocol.DecisionAnswer

	gate := &funcApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			capturedReq = req
			if nextDecision == protocol.DecisionDeny {
				return protocol.ApprovalResolution{
					ApprovalID: req.ApprovalID,
					SessionID:  req.SessionID,
					Decision:   protocol.DecisionDeny,
				}, nil
			}
			return protocol.ApprovalResolution{
				ApprovalID: req.ApprovalID,
				SessionID:  req.SessionID,
				Decision:   protocol.DecisionAnswer,
				Answers: []protocol.QuestionAnswer{
					{QuestionID: req.Questions[0].ID, OptionIDs: []string{req.Questions[0].Options[1].ID}},
					{QuestionID: req.Questions[1].ID, OptionIDs: []string{req.Questions[1].Options[0].ID}},
				},
			}, nil
		},
	}

	s := &sessionHandle{
		cfg: adapter.SessionConfig{
			SessionID: "sess-acp-q",
			Approvals: gate,
		},
		pendingPerms: make(map[string]context.CancelFunc),
		activeTurn:   &turnState{turnID: "turn-acp-1"},
	}
	bridge := &acpClientBridge{session: s}

	var formReq acp.CreateElicitationRequest
	raw := []byte(`{
		"sessionId": "acp-sess-1",
		"mode": "form",
		"message": "Select deployment options",
		"requestedSchema": {
			"type": "object",
			"required": ["deploy_env", "dry_run"],
			"properties": {
				"deploy_env": {
					"type": "string",
					"title": "Environment",
					"enum": ["staging", "production"]
				},
				"dry_run": {
					"type": "boolean",
					"title": "Dry run?"
				}
			}
		}
	}`)
	if err := json.Unmarshal(raw, &formReq); err != nil {
		t.Fatalf("unmarshal CreateElicitationRequest: %v", err)
	}

	resp, err := bridge.CreateElicitation(ctx, formReq)
	if err != nil {
		t.Fatalf("CreateElicitation accept: %v", err)
	}
	if capturedReq.Kind != protocol.ApprovalQuestion || capturedReq.Boundary != protocol.BoundaryQuestion {
		t.Fatalf("expected ApprovalQuestion/BoundaryQuestion, got %s/%s", capturedReq.Kind, capturedReq.Boundary)
	}
	if len(capturedReq.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(capturedReq.Questions))
	}
	if resp.Accept == nil {
		t.Fatalf("expected Accept response, got %+v", resp)
	}
	if envVal := resp.Accept.Content["deploy_env"]; envVal.String == nil || *envVal.String != "production" {
		t.Fatalf("expected deploy_env='production', got %+v", envVal)
	}
	if dryVal := resp.Accept.Content["dry_run"]; dryVal.Boolean == nil || !*dryVal.Boolean {
		t.Fatalf("expected dry_run=true, got %+v", dryVal)
	}

	// Verify Deny maps to Cancel.
	nextDecision = protocol.DecisionDeny
	cancelResp, err := bridge.CreateElicitation(ctx, formReq)
	if err != nil {
		t.Fatalf("CreateElicitation cancel: %v", err)
	}
	if cancelResp.Cancel == nil {
		t.Fatalf("expected Cancel response on deny, got %+v", cancelResp)
	}
}
