package gui

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestComposerMentionHighlightingAndCJKExtraction(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	hostID := app.resolveRolesHostID(th.HostID)
	app.offlineRoles = map[string][]protocol.ResolvedModelRole{
		hostID: {
			{
				Name:            protocol.BuiltinRoleTask,
				Builtin:         true,
				Configured:      true,
				Available:       true,
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
			},
			{
				Name:            protocol.BuiltinRoleReview,
				Builtin:         true,
				Configured:      true,
				Available:       true,
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex", Effort: "medium"},
			},
		},
	}
	if pg := app.activeProject(); pg != nil {
		pg.Threads = append(pg.Threads, &threadItem{
			ID:        "sess-usage-ui",
			ProjectID: pg.ID,
			HostID:    th.HostID,
			Title:     "Harness端订阅用量统计实现",
			Harness:   protocol.HarnessAntigravity,
			Status:    protocol.SessionRunning,
		})
	}

	// Real-world Chinese prompt with CJK glued to @task, @file, and @[session].
	prompt := "再审核一下ui审美，邀请@task一起做商议，请看@app.go这个文件并对照@[Harness端订阅用量统计实现]"
	atts := app.extractPromptAttachments(th, prompt)
	var sawSess, sawRole, sawFile bool
	for _, a := range atts {
		switch a.Kind {
		case protocol.ContextAttachmentSession:
			if a.Path == "sess-usage-ui" {
				sawSess = true
			}
		case protocol.ContextAttachmentRole:
			if a.Path == "task" {
				sawRole = true
			}
		case protocol.ContextAttachmentFile:
			if a.Path == "apps/desktop/internal/gui/app.go" {
				sawFile = true
			}
		}
	}
	if !sawSess || !sawRole || !sawFile {
		t.Fatalf("expected session+role+file attachments from CJK prompt, got %+v", atts)
	}

	// Verify live composer editor attaches syntax language + TextBackgrounds for all 3 mentions.
	app.composerDraft = prompt
	app.notifyComposer()
	tt := ui.NewTester(app.View, 1440, 900)
	tt.Frame()

	ctrl := app.composerCtrl
	if ctrl == nil {
		t.Fatal("expected mounted composer controller")
	}
	if len(ctrl.state.TextBackgrounds) != 3 {
		t.Fatalf("expected 3 composer TextBackgrounds (role, file, session), got %d: %+v",
			len(ctrl.state.TextBackgrounds), ctrl.state.TextBackgrounds)
	}
	spec := app.currentTheme()
	wantBg := []struct {
		token string
		kind  protocol.MentionKind
	}{
		{"@task", protocol.MentionKindRole},
		{"@app.go", protocol.MentionKindFile},
		{"@[Harness端订阅用量统计实现]", protocol.MentionKindSession},
	}
	for i, want := range wantBg {
		bg := ctrl.state.TextBackgrounds[i]
		gotTok := prompt[bg.Start:bg.End]
		if gotTok != want.token {
			t.Errorf("TextBackground[%d] token = %q, want %q", i, gotTok, want.token)
		}
		wantCol := mentionColorForKind(spec, want.kind).Alpha(mentionPillBgAlpha)
		if bg.Color != wantCol {
			t.Errorf("TextBackground[%d] color = %+v, want %+v", i, bg.Color, wantCol)
		}
	}

	lang := ctrl.state.Buffer.Language()
	if lang == nil || lang.Tokenizer == nil {
		t.Fatal("expected composer buffer to attach mention syntax.Language")
	}
	toks, _ := lang.Tokenizer.Tokenize(prompt, 0, nil)
	var seenRoleTok, seenFileTok, seenSessTok bool
	pos := 0
	for _, tk := range toks {
		seg := prompt[pos:tk.End]
		switch tk.Kind {
		case syntax.TokenMeta:
			if seg == "@task" {
				seenRoleTok = true
			}
		case syntax.TokenType:
			if seg == "@app.go" {
				seenFileTok = true
			}
		case syntax.TokenLink:
			if seg == "@[Harness端订阅用量统计实现]" {
				seenSessTok = true
			}
		}
		pos = tk.End
	}
	if !seenRoleTok || !seenFileTok || !seenSessTok {
		t.Fatalf("expected tokenizer to emit TokenMeta(@task), TokenType(@app.go), TokenLink(@[session]); toks=%+v", toks)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

func TestUserBubbleInlineMentionSpansAndSearchLayering(t *testing.T) {
	spec := buildSkeinDark()
	rawAtts := []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentSession, Path: "sess-1", Content: "Backend Auth"},
		{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "droid/deepseek-v4.1-flash-1017"},
		{Kind: protocol.ContextAttachmentFile, Path: "cmd/skeind/main.go"},
	}
	content := "邀请@task一起看@main.go和@[Backend Auth]，忽略@unknown"

	spans, ok := buildUserBubbleMentionSpans(spec, content, rawAtts, nil, "")
	if !ok || len(spans) == 0 {
		t.Fatalf("expected styled spans for user bubble mentions, ok=%v spans=%+v", ok, spans)
	}
	var rebuilt string
	var gotRole, gotFile, gotSess bool
	for _, sp := range spans {
		rebuilt += sp.Text
		switch sp.Text {
		case "@task":
			gotRole = true
		case "@main.go":
			gotFile = true
		case "@[Backend Auth]":
			gotSess = true
		}
	}
	if rebuilt != content {
		t.Fatalf("rebuilt span text %q != original %q", rebuilt, content)
	}
	if !gotRole || !gotFile || !gotSess {
		t.Fatalf("expected separate styled spans for @task, @main.go, @[Backend Auth]; spans=%+v", spans)
	}

	// Layering search query over mentions preserves exact full text.
	searchSpans, ok := buildUserBubbleMentionSpans(spec, content, rawAtts, nil, "main")
	if !ok {
		t.Fatal("expected search-layered spans")
	}
	var rebuiltSearch string
	foundSearchHit := false
	for _, sp := range searchSpans {
		rebuiltSearch += sp.Text
		if sp.Text == "main" {
			foundSearchHit = true
		}
	}
	if rebuiltSearch != content || !foundSearchHit {
		t.Fatalf("search layering mismatch: rebuilt=%q foundSearchHit=%v spans=%+v", rebuiltSearch, foundSearchHit, searchSpans)
	}

	// Headless UI render of user bubble with all 3 mention types (pills + inline spans)
	// and clicking session pill jumps to sibling session.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	if pg := app.activeProject(); pg != nil {
		pg.Threads = append(pg.Threads, &threadItem{
			ID:        "sess-1",
			ProjectID: pg.ID,
			HostID:    th.HostID,
			Title:     "Backend Auth",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
		})
		app.rebuildFlatThreads()
	}

	th.Messages = []*timelineMessage{
		{
			ID:             4201,
			MsgKey:         "u-mentions-all",
			Role:           protocol.RoleUser,
			Attachments:    formatTimelineAttachmentChips(rawAtts, nil),
			RawAttachments: rawAtts,
			Content:        content,
			Done:           true,
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	for _, want := range []string{"@task", "@main.go", "◈ @Backend Auth"} {
		if !tt.HasText(want) {
			t.Fatalf("expected rendered user bubble mention pill %q; texts=%v", want, tt.Texts())
		}
	}

	// Clicking the session pill navigates to sibling session "sess-1".
	sessRect, found := tt.Find("◈ @Backend Auth")
	if !found || sessRect.W <= 0 || sessRect.H <= 0 {
		t.Fatalf("expected rendered session pill bounds; found=%v rect=%+v", found, sessRect)
	}
	tt.ClickAt(ui.Point{X: sessRect.X + sessRect.W/2, Y: sessRect.Y + sessRect.H/2})
	tt.Frame()
	if cur := app.activeThread(); cur == nil || cur.ID != "sess-1" {
		t.Fatalf("expected clicking session pill to switch to sess-1, got %+v", cur)
	}
}

func TestBuildUserBubbleMentionSpansUnicodeCaseFoldSearchHighlight(t *testing.T) {
	spec := buildSkeinDark()
	// Turkish dotted capital 'İ' (U+0130, 2 UTF-8 bytes) lowercases in Go to
	// "i\u0307" (3 UTF-8 bytes), changing byte length under strings.ToLower.
	content := "Check İstanbul config for @main.go and TokenMatch"
	rawAtts := []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: "cmd/skeind/main.go"},
	}
	spans, ok := buildUserBubbleMentionSpans(spec, content, rawAtts, nil, "tokenmatch")
	if !ok || len(spans) == 0 {
		t.Fatalf("expected styled spans with Unicode case-fold fallback; ok=%v spans=%+v", ok, spans)
	}
	var rebuilt string
	foundSearch := false
	for _, sp := range spans {
		rebuilt += sp.Text
		if sp.Text == "TokenMatch" {
			foundSearch = true
		}
	}
	if rebuilt != content {
		t.Fatalf("rebuilt text mismatch: got %q, want %q", rebuilt, content)
	}
	if !foundSearch {
		t.Fatalf("expected search highlight preserved for 'TokenMatch' after 'İ'; spans=%+v", spans)
	}
}

func TestComposerImageMentionInsertionHighlightingRenumberingAndBubbleSpans(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	app.applyVimMode(false)

	tt := ui.NewTester(app.View, 1440, 900)
	tt.Frame()

	ctrl := app.composerCtrl
	if ctrl == nil {
		t.Fatal("expected mounted composer controller")
	}

	// 1. Place cursor in the middle of CJK prose and paste clipboard image #1.
	initial := "对比和下面这个"
	mid := len("对比")
	app.composerDraft = initial
	app.syncComposerFromDraft()
	ctrl.buf.SetSelection(mid, mid)
	ctrl.syncSelectionToState()
	tt.Frame()

	png1 := makeTestPNGWithColor(t, color.RGBA{R: 220, G: 80, B: 60, A: 255})
	png2 := makeTestPNGWithColor(t, color.RGBA{R: 60, G: 160, B: 220, A: 255})
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{png1}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	wantAfter1 := "对比 [Image #1] 和下面这个"
	if app.ComposerDraft() != wantAfter1 {
		t.Fatalf("after middle paste draft = %q, want %q", app.ComposerDraft(), wantAfter1)
	}
	if gotCur := ctrl.state.Cursor(); gotCur != len("对比 [Image #1] ") {
		t.Fatalf("cursor after middle paste = %d, want %d", gotCur, len("对比 [Image #1] "))
	}

	// Verify top chip displays #1 badge alongside filename.
	if !tt.HasText("#1") {
		t.Fatalf("expected top image chip to display '#1' badge; texts=%v", tt.Texts())
	}

	// 2. Move cursor to end and drop/pick an image file -> inserts [Image #2] at end.
	endPos := len(app.ComposerDraft())
	ctrl.buf.SetSelection(endPos, endPos)
	ctrl.syncSelectionToState()
	tt.Frame()

	imgPath := filepath.Join(t.TempDir(), "layout.png")
	if err := os.WriteFile(imgPath, png2, 0o644); err != nil {
		t.Fatalf("write layout.png: %v", err)
	}
	app.handleDroppedLocalFiles([]string{imgPath})
	tt.Frame()

	wantAfter2 := "对比 [Image #1] 和下面这个 [Image #2] "
	if app.ComposerDraft() != wantAfter2 {
		t.Fatalf("after drop image draft = %q, want %q", app.ComposerDraft(), wantAfter2)
	}
	if !tt.HasText("#1") || !tt.HasText("#2") {
		t.Fatalf("expected '#1' and '#2' chip badges; texts=%v", tt.Texts())
	}

	// Verify live composer editor highlights both [Image #1] and [Image #2] with Colleague4 + TokenString.
	spec := app.currentTheme()
	wantBgCol := mentionColorForKind(spec, protocol.MentionKindImage).Alpha(mentionPillBgAlpha)
	if len(ctrl.state.TextBackgrounds) != 2 {
		t.Fatalf("expected 2 image mention TextBackgrounds, got %d: %+v", len(ctrl.state.TextBackgrounds), ctrl.state.TextBackgrounds)
	}
	for i, wantTok := range []string{"[Image #1]", "[Image #2]"} {
		bg := ctrl.state.TextBackgrounds[i]
		if gotTok := wantAfter2[bg.Start:bg.End]; gotTok != wantTok {
			t.Errorf("TextBackground[%d] token = %q, want %q", i, gotTok, wantTok)
		}
		if bg.Color != wantBgCol {
			t.Errorf("TextBackground[%d] color = %+v, want %+v", i, bg.Color, wantBgCol)
		}
	}
	lang := ctrl.state.Buffer.Language()
	if lang == nil || lang.Tokenizer == nil {
		t.Fatal("expected mention syntax language attached for image-only composer text")
	}
	toks, _ := lang.Tokenizer.Tokenize(wantAfter2, 0, nil)
	imgTokCount := 0
	for _, tk := range toks {
		if tk.Kind == syntax.TokenString {
			imgTokCount++
		}
	}
	if imgTokCount != 2 {
		t.Fatalf("expected 2 syntax.TokenString tokens for [Image #1]/[Image #2], got %d (toks=%+v)", imgTokCount, toks)
	}

	// 3. Re-dropping exact same layout.png reuses ordinal #2 without duplicating attachment.
	app.handleDroppedLocalFiles([]string{imgPath})
	tt.Frame()
	if len(app.composerAttachments) != 2 {
		t.Fatalf("re-dropping exact same image must keep 2 attachments, got %d", len(app.composerAttachments))
	}
	if app.ComposerDraft() != "对比 [Image #1] 和下面这个 [Image #2] [Image #2] " {
		t.Fatalf("re-dropping exact same image should insert [Image #2] ref, got %q", app.ComposerDraft())
	}

	// 4. Removing image #1 deletes [Image #1] cleanly and shifts [Image #2] -> [Image #1].
	firstKey := app.composerAttachments[0].Path
	app.removeComposerAttachment(firstKey)
	tt.Frame()

	if len(app.composerAttachments) != 1 {
		t.Fatalf("expected 1 remaining attachment after removing #1, got %d", len(app.composerAttachments))
	}
	wantAfterRemove := "对比 和下面这个 [Image #1] [Image #1] "
	if app.ComposerDraft() != wantAfterRemove {
		t.Fatalf("after removing #1 draft = %q, want %q", app.ComposerDraft(), wantAfterRemove)
	}
	if !tt.HasText("#1") || tt.HasText("#2") {
		t.Fatalf("expected only '#1' badge after removing first image; texts=%v", tt.Texts())
	}

	// 5. User bubble inline spans highlight staged .skein/inbox image references and ignore out-of-range #2.
	stagedAtts := []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: ".skein/inbox/20261227-150405_layout.png"},
	}
	bubbleText := "请看 [Image #1] 布局，忽略 [Image #2] 和 `[Image #1]`"
	spans, ok := buildUserBubbleMentionSpans(spec, bubbleText, stagedAtts, nil, "")
	if !ok || len(spans) == 0 {
		t.Fatalf("expected user bubble spans for [Image #1], ok=%v spans=%+v", ok, spans)
	}
	rebuilt := ""
	imgSpanHits := 0
	for _, sp := range spans {
		rebuilt += sp.Text
		if sp.Text == "[Image #1]" {
			imgSpanHits++
		}
	}
	if rebuilt != bubbleText {
		t.Fatalf("rebuilt bubble text %q != %q", rebuilt, bubbleText)
	}
	if imgSpanHits != 1 {
		t.Fatalf("expected exactly 1 highlighted [Image #1] span, got %d (spans=%+v)", imgSpanHits, spans)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}
