package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClassifyApprovalBoundaryQuestionNeverAutoApproves(t *testing.T) {
	req := ApprovalRequest{
		ApprovalID: "q-1",
		SessionID:  "sess-1",
		Kind:       ApprovalQuestion,
		Title:      "Choose DB",
		Questions: []QuestionPrompt{
			{ID: "db", Question: "Which database?"},
		},
	}
	got := ClassifyApprovalBoundary(req, "/repo")
	if got != BoundaryQuestion {
		t.Fatalf("expected BoundaryQuestion, got %q", got)
	}
	if ShouldAutoApproveBoundary(got, "/repo", true, AccessFullAuto) {
		t.Fatal("question boundary must never auto-approve even in AccessFullAuto")
	}
}

func TestParseElicitationFormAndBuildContent(t *testing.T) {
	schema := json.RawMessage(`{
		"type": "object",
		"required": ["framework", "confirm", "port"],
		"properties": {
			"framework": {
				"type": "string",
				"title": "Framework",
				"description": "Select a backend framework",
				"default": "go",
				"oneOf": [
					{"const": "go", "title": "Go"},
					{"const": "rust", "title": "Rust"},
					{"const": "other", "title": "Other"}
				]
			},
			"framework_other": {
				"type": "string",
				"description": "Custom framework"
			},
			"confirm": {
				"type": "boolean",
				"title": "Proceed?",
				"default": true
			},
			"features": {
				"type": "array",
				"title": "Features",
				"items": {
					"type": "string",
					"enum": ["auth", "metrics", "tracing"]
				}
			},
			"port": {
				"type": "integer",
				"title": "Port",
				"default": 8080
			}
		}
	}`)

	form, err := ParseElicitationForm("Configure service", schema, true)
	if err != nil {
		t.Fatalf("ParseElicitationForm: %v", err)
	}
	// framework_other must be paired onto framework, leaving 4 questions.
	if len(form.Questions) != 4 {
		t.Fatalf("expected 4 questions (sibling *_other paired), got %d: %+v", len(form.Questions), form.Questions)
	}

	qFramework := form.Questions[0]
	if qFramework.ID != "q1" || qFramework.Header != "Framework" || !qFramework.AllowOther || qFramework.Skippable {
		t.Fatalf("unexpected framework question: %+v", qFramework)
	}
	// "other" const should be stripped into AllowOther; Go default gets (Recommended).
	if len(qFramework.Options) != 2 || !strings.Contains(qFramework.Options[0].Label, "Recommended") {
		t.Fatalf("unexpected framework options: %+v", qFramework.Options)
	}

	qConfirm := form.Questions[1]
	if qConfirm.ID != "q2" || len(qConfirm.Options) != 2 {
		t.Fatalf("unexpected boolean question: %+v", qConfirm)
	}

	qFeatures := form.Questions[2]
	if qFeatures.ID != "q3" || !qFeatures.MultiSelect || !qFeatures.Skippable {
		t.Fatalf("unexpected array question: %+v", qFeatures)
	}

	qPort := form.Questions[3]
	if qPort.ID != "q4" || len(qPort.Options) != 0 {
		t.Fatalf("unexpected integer question: %+v", qPort)
	}

	content, err := form.BuildContent([]QuestionAnswer{
		{QuestionID: qFramework.ID, Other: "Zig"},
		{QuestionID: qConfirm.ID, OptionIDs: []string{qConfirm.Options[0].ID}},
		{QuestionID: qFeatures.ID, OptionIDs: []string{qFeatures.Options[0].ID, qFeatures.Options[2].ID}},
		{QuestionID: qPort.ID, Other: "9090"},
	})
	if err != nil {
		t.Fatalf("BuildContent: %v", err)
	}
	if content["framework"] != "other" || content["framework_other"] != "Zig" {
		t.Fatalf("expected framework='other' and framework_other='Zig', got %#v", content)
	}
	if b, ok := content["confirm"].(bool); !ok || !b {
		t.Fatalf("expected confirm=true bool, got %#v", content["confirm"])
	}
	feats, ok := content["features"].([]string)
	if !ok || len(feats) != 2 || feats[0] != "auth" || feats[1] != "tracing" {
		t.Fatalf("expected features=[auth tracing], got %#v", content["features"])
	}
	if port, ok := content["port"].(int64); !ok || port != 9090 {
		t.Fatalf("expected port=int64(9090), got %T %#v", content["port"], content["port"])
	}
}

func TestParseElicitationFormCapsAtEightQuestions(t *testing.T) {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"q1": {"type": "string"},
			"q2": {"type": "string"},
			"q3": {"type": "string"},
			"q4": {"type": "string"},
			"q5": {"type": "string"},
			"q6": {"type": "string"},
			"q7": {"type": "string"},
			"q8": {"type": "string"},
			"q9": {"type": "string"},
			"q10": {"type": "string"}
		}
	}`)

	form, err := ParseElicitationForm("Many fields", schema, true)
	if err != nil {
		t.Fatalf("ParseElicitationForm: %v", err)
	}
	if len(form.Questions) != 8 {
		t.Fatalf("expected cap at 8 questions, got %d", len(form.Questions))
	}
	content, err := form.BuildContent([]QuestionAnswer{{QuestionID: "q1", Other: "val1"}})
	if err != nil {
		t.Fatalf("BuildContent: %v", err)
	}
	if msg, ok := content["q9"].(string); !ok || !strings.Contains(msg, "Not shown") {
		t.Fatalf("expected overflow message on q9, got %#v", content["q9"])
	}
}
