package protocol

import "testing"

func TestFindMentionSpans_CJKAndBoundaries(t *testing.T) {
	lookup := MentionLookup{
		SessionByID: map[string]MentionSessionRef{
			"sess_abc123": {ID: "sess_abc123", Title: "Harness端订阅用量统计实现"},
		},
		SessionByTitle: map[string]MentionSessionRef{
			"harness端订阅用量统计实现": {ID: "sess_abc123", Title: "Harness端订阅用量统计实现"},
		},
		SessionByRawTitle: map[string]MentionSessionRef{
			"harness端订阅用量统计实现": {ID: "sess_abc123", Title: "Harness端订阅用量统计实现"},
		},
		Roles: map[string]MentionRoleRef{
			"task":   {Name: "task", TargetSummary: "droid/deepseek-v4.1-flash-1017"},
			"review": {Name: "review", TargetSummary: "codex/gpt-5.3-codex · medium"},
		},
		ExactFiles: map[string]string{
			"apps/desktop/internal/gui/app.go": "apps/desktop/internal/gui/app.go",
			"docs/方案.md":                       "docs/方案.md",
			"docs/Q3 Budget 2026.xlsx":         "docs/Q3 Budget 2026.xlsx",
			"task/foo.go":                      "task/foo.go",
			"task.go":                          "task.go",
			"task":                             "task",
		},
		UniqueFileBase: map[string]string{
			"app.go": "apps/desktop/internal/gui/app.go",
			"方案.md":  "docs/方案.md",
			"foo.go": "task/foo.go",
			"task.go": "task.go",
			"task":   "task",
		},
	}

	// 1. Real-world Chinese prompt with glued CJK before/after @role, @file, and @[session].
	prompt := "再审核一下ui审美，邀请@task一起做商议，请看@app.go这个文件，以及@docs/方案.md，并对照@[Harness端订阅用量统计实现]和@review！"
	spans, atts := FindMentionSpans(prompt, lookup)
	if len(spans) != 5 {
		t.Fatalf("expected 5 mention spans, got %d: %+v", len(spans), spans)
	}
	wantTokens := []struct {
		text   string
		kind   MentionKind
		target string
	}{
		{"@task", MentionKindRole, "task"},
		{"@app.go", MentionKindFile, "apps/desktop/internal/gui/app.go"},
		{"@docs/方案.md", MentionKindFile, "docs/方案.md"},
		{"@[Harness端订阅用量统计实现]", MentionKindSession, "sess_abc123"},
		{"@review", MentionKindRole, "review"},
	}
	for i, want := range wantTokens {
		got := prompt[spans[i].Start:spans[i].End]
		if got != want.text || spans[i].Kind != want.kind || spans[i].Target != want.target {
			t.Errorf("span[%d]: got (%q, %s, %q), want (%q, %s, %q)",
				i, got, spans[i].Kind, spans[i].Target, want.text, want.kind, want.target)
		}
	}
	if len(atts) != 5 {
		t.Fatalf("expected 5 extracted attachments, got %d: %+v", len(atts), atts)
	}

	// 2. False-positive guards remain airtight.
	guard := `Mail a@task.com and dev@review, check @task/foo.go and @task.go, skip [@task], @[Unmatched @task title], and @"docs/Q3 Budget 2026.xlsx"`
	guardSpans, guardAtts := FindMentionSpans(guard, lookup)
	for _, sp := range guardSpans {
		if sp.Kind == MentionKindRole {
			t.Fatalf("false-positive role span %q: %+v", guard[sp.Start:sp.End], sp)
		}
	}
	if len(guardAtts) != 3 {
		t.Fatalf("expected 3 file attachments (quoted xlsx + task/foo.go + task.go), got %+v", guardAtts)
	}

	// 3. Line-numbered file mention.
	linePrompt := "看看 @apps/desktop/internal/gui/app.go:L42 和 @sess_abc123"
	lineSpans, _ := FindMentionSpans(linePrompt, lookup)
	if len(lineSpans) != 2 {
		t.Fatalf("expected 2 spans, got %+v", lineSpans)
	}
	if got := linePrompt[lineSpans[0].Start:lineSpans[0].End]; got != "@apps/desktop/internal/gui/app.go:L42" || lineSpans[0].StartLine != 42 {
		t.Fatalf("unexpected line-numbered file span: %q (%+v)", got, lineSpans[0])
	}
	if got := linePrompt[lineSpans[1].Start:lineSpans[1].End]; got != "@sess_abc123" || lineSpans[1].Kind != MentionKindSession {
		t.Fatalf("unexpected session ID span: %q (%+v)", got, lineSpans[1])
	}
}

func TestBuildBubbleMentionLookup_NoFalsePositives(t *testing.T) {
	atts := []ContextAttachment{
		{Kind: ContextAttachmentSession, Path: "sess-1", Content: "Auth Rewrite"},
		{Kind: ContextAttachmentRole, Path: "task", Content: "droid/deepseek-v4.1-flash-1017"},
		{Kind: ContextAttachmentFile, Path: "cmd/skeind/main.go"},
	}
	lookup := BuildBubbleMentionLookup(atts, nil, nil)
	text := "Ask @task and @unattached_role to check @main.go and @other.go with @[Auth Rewrite]"
	spans, _ := FindMentionSpans(text, lookup)
	if len(spans) != 3 {
		t.Fatalf("expected exactly 3 attached mention spans, got %d: %+v", len(spans), spans)
	}
	got := []string{
		text[spans[0].Start:spans[0].End],
		text[spans[1].Start:spans[1].End],
		text[spans[2].Start:spans[2].End],
	}
	want := []string{"@task", "@main.go", "@[Auth Rewrite]"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("span[%d]=%q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}
