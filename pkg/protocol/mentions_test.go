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

func TestExtractWorkspaceDirectoriesAndDirectoryMentions(t *testing.T) {
	files := []string{
		"README.md",
		"apps/desktop/internal/gui/app.go",
		"apps/desktop/internal/gui/settings.go",
		"docs/design specs/v2.md",
		"./internal\\transport\\tls.go",
	}
	dirs := ExtractWorkspaceDirectories(files)
	wantDirs := []string{
		"apps/",
		"apps/desktop/",
		"apps/desktop/internal/",
		"apps/desktop/internal/gui/",
		"docs/",
		"docs/design specs/",
		"internal/",
		"internal/transport/",
	}
	if len(dirs) != len(wantDirs) {
		t.Fatalf("ExtractWorkspaceDirectories len=%d (%v), want %d (%v)", len(dirs), dirs, len(wantDirs), wantDirs)
	}
	for i := range wantDirs {
		if dirs[i] != wantDirs[i] {
			t.Fatalf("dirs[%d]=%q, want %q", i, dirs[i], wantDirs[i])
		}
	}
	if got := MentionPathDisplayBase("apps/desktop/internal/gui/"); got != "gui/" {
		t.Fatalf("MentionPathDisplayBase(dir) = %q, want %q", got, "gui/")
	}
	if got := MentionPathDisplayBase("apps/desktop/internal/gui/app.go"); got != "app.go" {
		t.Fatalf("MentionPathDisplayBase(file) = %q, want %q", got, "app.go")
	}

	atts := []ContextAttachment{
		{Kind: ContextAttachmentFile, Path: "apps/desktop/internal/gui/"},
		{Kind: ContextAttachmentFile, Path: "docs/design specs/"},
		{Kind: ContextAttachmentRole, Path: "review", Content: "codex/gpt-5.3"},
	}
	lookup := BuildBubbleMentionLookup(atts, nil, nil)
	prompt := `请让@review看看@apps/desktop/internal/gui/这个目录和@"docs/design specs/"里的文档，还有@gui/简写`
	spans, extracted := FindMentionSpans(prompt, lookup)
	if len(spans) != 4 {
		t.Fatalf("expected 4 spans (role + 3 dir refs), got %d: %+v", len(spans), spans)
	}
	if got := prompt[spans[0].Start:spans[0].End]; got != "@review" || spans[0].Kind != MentionKindRole {
		t.Fatalf("span[0]=%q kind=%s, want @review role", got, spans[0].Kind)
	}
	if got := prompt[spans[1].Start:spans[1].End]; got != "@apps/desktop/internal/gui/" || spans[1].Target != "apps/desktop/internal/gui/" || spans[1].Label != "gui/" {
		t.Fatalf("span[1]=%q (%+v), want @apps/desktop/internal/gui/", got, spans[1])
	}
	if got := prompt[spans[2].Start:spans[2].End]; got != `@"docs/design specs/"` || spans[2].Target != "docs/design specs/" || spans[2].Label != "design specs/" {
		t.Fatalf("span[2]=%q (%+v), want @\"docs/design specs/\"", got, spans[2])
	}
	if got := prompt[spans[3].Start:spans[3].End]; got != "@gui/" || spans[3].Target != "apps/desktop/internal/gui/" {
		t.Fatalf("span[3]=%q (%+v), want @gui/ -> apps/desktop/internal/gui/", got, spans[3])
	}
	if len(extracted) != 3 {
		t.Fatalf("expected 3 deduplicated attachments (2 dirs + 1 role), got %+v", extracted)
	}
}

func TestFindMentionSpans_UnclosedDelimitersDoNotSwallowNextLine(t *testing.T) {
	lookup := MentionLookup{
		SessionByTitle: map[string]MentionSessionRef{
			"auth rewrite": {ID: "sess-1", Title: "Auth Rewrite"},
		},
		Roles: map[string]MentionRoleRef{
			"task": {Name: "task", TargetSummary: "fast"},
		},
		ExactFiles: map[string]string{
			"docs/Q3 Budget 2026.xlsx": "docs/Q3 Budget 2026.xlsx",
		},
	}

	text := "Draft @[unclosed session\nPlease coordinate with @[Auth Rewrite] and @task\nAlso @\"unclosed file\nCheck @\"docs/Q3 Budget 2026.xlsx\""
	spans, atts := FindMentionSpans(text, lookup)
	if len(spans) != 3 {
		t.Fatalf("expected 3 mentions on subsequent lines, got %d: %+v", len(spans), spans)
	}
	want := []string{"@[Auth Rewrite]", "@task", `@"docs/Q3 Budget 2026.xlsx"`}
	for i, w := range want {
		if got := text[spans[i].Start:spans[i].End]; got != w {
			t.Errorf("span[%d] = %q, want %q", i, got, w)
		}
	}
	if len(atts) != 3 {
		t.Fatalf("expected 3 attachments, got %+v", atts)
	}
}

func TestFindMentionSpans_SkipsFencedAndInlineCode(t *testing.T) {
	lookup := MentionLookup{
		SessionByTitle: map[string]MentionSessionRef{
			"auth rewrite":    {ID: "sess-1", Title: "Auth Rewrite"},
			"fix `foo` bug":   {ID: "sess-2", Title: "Fix `foo` bug"},
		},
		Roles: map[string]MentionRoleRef{
			"task":   {Name: "task", TargetSummary: "task-model"},
			"plan":   {Name: "plan", TargetSummary: "plan-model"},
			"review": {Name: "review", TargetSummary: "review-model"},
		},
		ExactFiles: map[string]string{
			"app.go":                   "app.go",
			"docs/Q3 Budget 2026.xlsx": "docs/Q3 Budget 2026.xlsx",
		},
		UniqueFileBase: map[string]string{
			"app.go": "app.go",
		},
	}

	text := "" +
		"```python\n" +
		"@task\n" +
		"def run():\n" +
		"    # @[Auth Rewrite] @app.go\n" +
		"    pass\n" +
		"```\n\n" +
		"~~~ts\n" +
		"@plan\n" +
		"class Service {}\n" +
		"~~~\n\n" +
		"> ```python\n" +
		"> @review\n" +
		"> ```\n\n" +
		"Inline code `@review`, `` `@task` ``, `@[Auth Rewrite]`, `@\"docs/Q3 Budget 2026.xlsx\"`, and `@app.go` must be ignored.\n" +
		"Real mentions: ask @task, @[Fix `foo` bug], and @app.go!"

	spans, atts := FindMentionSpans(text, lookup)
	if len(spans) != 3 {
		t.Fatalf("expected exactly 3 real mentions outside code, got %d: %+v", len(spans), spans)
	}
	want := []struct {
		tok    string
		kind   MentionKind
		target string
	}{
		{"@task", MentionKindRole, "task"},
		{"@[Fix `foo` bug]", MentionKindSession, "sess-2"},
		{"@app.go", MentionKindFile, "app.go"},
	}
	for i, w := range want {
		got := text[spans[i].Start:spans[i].End]
		if got != w.tok || spans[i].Kind != w.kind || spans[i].Target != w.target {
			t.Errorf("span[%d] = (%q, %s, %q), want (%q, %s, %q)",
				i, got, spans[i].Kind, spans[i].Target, w.tok, w.kind, w.target)
		}
	}
	if len(atts) != 3 {
		t.Fatalf("expected 3 attachments, got %+v", atts)
	}

	// Unclosed stray backtick must not suppress mentions in the same or later paragraph.
	stray := "don`t miss @task\n\nAlso check @review"
	straySpans, _ := FindMentionSpans(stray, lookup)
	if len(straySpans) != 2 || stray[straySpans[0].Start:straySpans[0].End] != "@task" || stray[straySpans[1].Start:straySpans[1].End] != "@review" {
		t.Fatalf("unclosed stray backtick should not swallow mentions, got %+v", straySpans)
	}

	// Escaped backtick must not open a code span.
	escaped := "\\`@task` should still mention @task"
	escSpans, _ := FindMentionSpans(escaped, lookup)
	if len(escSpans) != 2 {
		t.Fatalf("expected 2 @task spans with escaped backtick, got %+v", escSpans)
	}
}
