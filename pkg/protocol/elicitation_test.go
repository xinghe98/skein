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

func TestElicitationValidationWriteInsPairingAndMetadata(t *testing.T) {
	t.Run("empty required choice returns error", func(t *testing.T) {
		schema := json.RawMessage(`{
			"type": "object",
			"required": ["env"],
			"properties": {
				"env": {
					"type": "string",
					"enum": ["dev", "prod"]
				}
			}
		}`)
		form, err := ParseElicitationForm("Pick env", schema, false)
		if err != nil {
			t.Fatalf("ParseElicitationForm: %v", err)
		}
		if _, err := form.BuildContent([]QuestionAnswer{{QuestionID: "q1"}}); err == nil {
			t.Fatal("expected error for empty required choice answer, got nil")
		}
		if _, err := form.BuildContent([]QuestionAnswer{{QuestionID: "q1", OptionIDs: []string{"o999"}}}); err == nil {
			t.Fatal("expected error for unknown option ID on required choice, got nil")
		}
	})

	t.Run("single-select write-in with companion and without companion", func(t *testing.T) {
		schemaWithCompanion := json.RawMessage(`{
			"type": "object",
			"required": ["framework"],
			"properties": {
				"framework": {
					"type": "string",
					"oneOf": [
						{"const": "go", "title": "Go"},
						{"const": "other", "title": "Other"}
					]
				},
				"framework_other": {"type": "string"}
			}
		}`)
		form1, err := ParseElicitationForm("Pick", schemaWithCompanion, true)
		if err != nil {
			t.Fatalf("ParseElicitationForm: %v", err)
		}
		// User clicked o1 earlier and then typed custom text "Zig" — must not drop "Zig".
		content1, err := form1.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", OptionIDs: []string{"o1"}, Other: "Zig"},
		})
		if err != nil {
			t.Fatalf("BuildContent: %v", err)
		}
		if content1["framework"] != "other" || content1["framework_other"] != "Zig" {
			t.Fatalf("expected framework='other' & framework_other='Zig', got %#v", content1)
		}

		schemaNoCompanion := json.RawMessage(`{
			"type": "object",
			"required": ["framework"],
			"properties": {
				"framework": {
					"type": "string",
					"enum": ["go", "rust", "other"]
				}
			}
		}`)
		form2, err := ParseElicitationForm("Pick", schemaNoCompanion, true)
		if err != nil {
			t.Fatalf("ParseElicitationForm: %v", err)
		}
		// Without companion field, write-in text must win instead of silently returning stale option.
		content2, err := form2.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", OptionIDs: []string{"o1"}, Other: "Elixir"},
		})
		if err != nil {
			t.Fatalf("BuildContent: %v", err)
		}
		if content2["framework"] != "Elixir" {
			t.Fatalf("expected write-in framework='Elixir', got %#v", content2)
		}
	})

	t.Run("enum and items.enum pair _other __other _custom case-insensitively", func(t *testing.T) {
		schema := json.RawMessage(`{
			"type": "object",
			"required": ["lang", "tags"],
			"properties": {
				"lang": {
					"type": "string",
					"enum": ["Go", "Rust", "Other"]
				},
				"lang_custom": {"type": "string"},
				"tags": {
					"type": "array",
					"items": {
						"type": "string",
						"enum": ["api", "ui", "OTHER"]
					}
				},
				"tags__other": {"type": "string"}
			}
		}`)
		form, err := ParseElicitationForm("Pair enums", schema, false)
		if err != nil {
			t.Fatalf("ParseElicitationForm: %v", err)
		}
		if len(form.Questions) != 2 {
			t.Fatalf("expected 2 paired questions, got %d: %+v", len(form.Questions), form.Questions)
		}
		if len(form.Questions[0].Options) != 2 || !form.Questions[0].AllowOther {
			t.Fatalf("expected 'Other' stripped and AllowOther=true on lang: %+v", form.Questions[0])
		}
		if len(form.Questions[1].Options) != 2 || !form.Questions[1].AllowOther {
			t.Fatalf("expected 'OTHER' stripped and AllowOther=true on tags: %+v", form.Questions[1])
		}

		content, err := form.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", Other: "OCaml"},
			{QuestionID: "q2", OptionIDs: []string{"o1"}, Other: "infra"},
		})
		if err != nil {
			t.Fatalf("BuildContent: %v", err)
		}
		if content["lang"] != "Other" || content["lang_custom"] != "OCaml" {
			t.Fatalf("unexpected lang content: %#v", content)
		}
		tags, ok := content["tags"].([]string)
		if !ok || len(tags) != 2 || tags[0] != "api" || tags[1] != "OTHER" || content["tags__other"] != "infra" {
			t.Fatalf("unexpected tags content: %#v", content)
		}
	})

	t.Run("typed scalar validation rejects non-numeric input", func(t *testing.T) {
		schema := json.RawMessage(`{
			"type": "object",
			"required": ["port", "ratio"],
			"properties": {
				"port": {"type": "integer", "default": 8080},
				"ratio": {"type": "number", "default": 0.75}
			}
		}`)
		form, err := ParseElicitationForm("Numbers", schema, true)
		if err != nil {
			t.Fatalf("ParseElicitationForm: %v", err)
		}
		if _, err := form.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", Other: "not-a-number"},
			{QuestionID: "q2", Other: "0.5"},
		}); err == nil {
			t.Fatal("expected error for non-integer string in integer field")
		}
		if _, err := form.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", Other: "3.14"},
			{QuestionID: "q2", Other: "0.5"},
		}); err == nil {
			t.Fatal("expected error for fractional float in integer field")
		}
		if _, err := form.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", Other: "8080"},
			{QuestionID: "q2", Other: "NaN"},
		}); err == nil {
			t.Fatal("expected error for NaN in number field")
		}
		content, err := form.BuildContent([]QuestionAnswer{
			{QuestionID: "q1", Other: "8080"},
			{QuestionID: "q2", Other: "0.25"},
		})
		if err != nil {
			t.Fatalf("BuildContent valid numbers: %v", err)
		}
		if content["port"] != int64(8080) || content["ratio"] != float64(0.25) {
			t.Fatalf("unexpected parsed numbers: %#v", content)
		}
	})

	t.Run("UI metadata secret defaults and multiline heuristics", func(t *testing.T) {
		longDefault := strings.Repeat("a", 85)
		schema := json.RawMessage(`{
			"type": "object",
			"properties": {
				"api_key": {"type": "string", "format": "password", "default": "s3cr3t"},
				"short_name": {"type": "string", "default": "demo"},
				"multi_default": {"type": "string", "default": "line1\nline2"},
				"long_default": {"type": "string", "default": "` + longDefault + `"},
				"bio": {"type": "string", "format": "multiline"},
				"port": {"type": "integer", "default": 8080},
				"threshold": {"type": "number", "default": 0.75},
				"flag_str": {"type": "string", "default": true}
			}
		}`)
		form, err := ParseElicitationForm("Metadata", schema, true)
		if err != nil {
			t.Fatalf("ParseElicitationForm: %v", err)
		}
		if len(form.Questions) != 8 {
			t.Fatalf("expected 8 questions, got %d", len(form.Questions))
		}
		qKey := form.Questions[0]
		if !qKey.IsSecret || qKey.Multiline || qKey.InitialValue != "s3cr3t" {
			t.Fatalf("api_key metadata mismatch: %+v", qKey)
		}
		qShort := form.Questions[1]
		if qShort.Multiline || qShort.InitialValue != "demo" {
			t.Fatalf("short_name should not force Multiline=true: %+v", qShort)
		}
		qMulti := form.Questions[2]
		if !qMulti.Multiline || qMulti.InitialValue != "line1\nline2" {
			t.Fatalf("multi_default should be multiline: %+v", qMulti)
		}
		qLong := form.Questions[3]
		if !qLong.Multiline || qLong.InitialValue != longDefault {
			t.Fatalf("long_default (>80) should be multiline: %+v", qLong)
		}
		qBio := form.Questions[4]
		if !qBio.Multiline {
			t.Fatalf("format=multiline should set Multiline=true: %+v", qBio)
		}
		qPort := form.Questions[5]
		if qPort.InitialValue != "8080" || qPort.Multiline {
			t.Fatalf("integer default should populate InitialValue='8080', Multiline=false: %+v", qPort)
		}
		qThresh := form.Questions[6]
		if qThresh.InitialValue != "0.75" || qThresh.Multiline {
			t.Fatalf("number default should populate InitialValue='0.75', Multiline=false: %+v", qThresh)
		}
		qFlag := form.Questions[7]
		if qFlag.InitialValue != "true" || qFlag.Multiline {
			t.Fatalf("bool default should populate InitialValue='true', Multiline=false: %+v", qFlag)
		}
	})
}
