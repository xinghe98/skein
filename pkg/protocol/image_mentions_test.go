package protocol

import "testing"

func TestImageAttachmentOrdinalsAndLookup(t *testing.T) {
	atts := []ContextAttachment{
		{Kind: ContextAttachmentFile, Path: "cmd/skeind/main.go"},
		{Kind: ContextAttachmentFile, Path: "screenshot-150405.png", Content: "data:image/png;base64,iVBORw0KGgo="},
		{Kind: ContextAttachmentSession, Path: "sess-1.png", Content: "Should never be image"},
		{Kind: ContextAttachmentRole, Path: "review", Content: "data:image/png;base64,ignored"},
		{Kind: ContextAttachmentFile, Path: ".skein/inbox/20261227-150410_diagram.webp"},
		{Kind: "image", Path: "blob-without-ext"},
	}

	gotOrds := ImageAttachmentOrdinals(atts)
	wantOrds := []int{0, 1, 0, 0, 2, 3}
	if len(gotOrds) != len(wantOrds) {
		t.Fatalf("ImageAttachmentOrdinals len=%d, want %d", len(gotOrds), len(wantOrds))
	}
	for i := range wantOrds {
		if gotOrds[i] != wantOrds[i] {
			t.Fatalf("ordinals[%d] = %d, want %d (all=%v)", i, gotOrds[i], wantOrds[i], gotOrds)
		}
	}

	if got := ImageAttachmentOrdinalByPath(atts, "screenshot-150405.png"); got != 1 {
		t.Fatalf("OrdinalByPath(screenshot) = %d, want 1", got)
	}
	if got := ImageAttachmentOrdinalByPath(atts, ".skein/inbox/20261227-150410_diagram.webp"); got != 2 {
		t.Fatalf("OrdinalByPath(diagram) = %d, want 2", got)
	}
	if got := ImageAttachmentOrdinalByPath(atts, "blob-without-ext"); got != 3 {
		t.Fatalf("OrdinalByPath(blob) = %d, want 3", got)
	}
	if got := ImageAttachmentOrdinalByPath(atts, "cmd/skeind/main.go"); got != 0 {
		t.Fatalf("OrdinalByPath(go file) = %d, want 0", got)
	}
	if got := ImageAttachmentOrdinalByPath(atts, "sess-1.png"); got != 0 {
		t.Fatalf("OrdinalByPath(session) = %d, want 0", got)
	}

	imgMap := BuildMentionImagesMap(atts)
	if len(imgMap) != 3 {
		t.Fatalf("BuildMentionImagesMap len=%d, want 3: %+v", len(imgMap), imgMap)
	}
	if imgMap[1].Path != "screenshot-150405.png" || imgMap[1].Label != "screenshot-150405.png" {
		t.Fatalf("imgMap[1] = %+v", imgMap[1])
	}
	if imgMap[2].Path != ".skein/inbox/20261227-150410_diagram.webp" || imgMap[2].Label != "20261227-150410_diagram.webp" {
		t.Fatalf("imgMap[2] = %+v", imgMap[2])
	}
}

func TestInsertImageMentionsAtRange(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		selStart   int
		selEnd     int
		ordinals   []int
		wantText   string
		wantCursor int
	}{
		{
			name:       "empty input single image adds trailing space",
			text:       "",
			selStart:   0,
			selEnd:     0,
			ordinals:   []int{1},
			wantText:   "[Image #1] ",
			wantCursor: len("[Image #1] "),
		},
		{
			name:       "after CJK prose inserts leading and trailing spaces",
			text:       "请看这个报错",
			selStart:   len("请看这个报错"),
			selEnd:     len("请看这个报错"),
			ordinals:   []int{1},
			wantText:   "请看这个报错 [Image #1] ",
			wantCursor: len("请看这个报错 [Image #1] "),
		},
		{
			name:       "consecutive paste after trailing space avoids double space",
			text:       "[Image #1] ",
			selStart:   len("[Image #1] "),
			selEnd:     len("[Image #1] "),
			ordinals:   []int{2},
			wantText:   "[Image #1] [Image #2] ",
			wantCursor: len("[Image #1] [Image #2] "),
		},
		{
			name:       "middle of CJK text inserts spaces on both sides",
			text:       "对比和这个",
			selStart:   len("对比"),
			selEnd:     len("对比"),
			ordinals:   []int{1},
			wantText:   "对比 [Image #1] 和这个",
			wantCursor: len("对比 [Image #1] "),
		},
		{
			name:       "before existing space omits extra trailing space",
			text:       "compare and that",
			selStart:   len("compare"),
			selEnd:     len("compare"),
			ordinals:   []int{1},
			wantText:   "compare [Image #1] and that",
			wantCursor: len("compare [Image #1]"),
		},
		{
			name:       "inside parentheses omits outer spaces",
			text:       "check()",
			selStart:   len("check("),
			selEnd:     len("check("),
			ordinals:   []int{1},
			wantText:   "check([Image #1])",
			wantCursor: len("check([Image #1]"),
		},
		{
			name:       "before CJK punctuation omits trailing space",
			text:       "看看，谢谢",
			selStart:   len("看看"),
			selEnd:     len("看看"),
			ordinals:   []int{1},
			wantText:   "看看 [Image #1]，谢谢",
			wantCursor: len("看看 [Image #1]"),
		},
		{
			name:       "replaces selected range cleanly",
			text:       "看看旧图的问题",
			selStart:   len("看看"),
			selEnd:     len("看看旧图"),
			ordinals:   []int{1},
			wantText:   "看看 [Image #1] 的问题",
			wantCursor: len("看看 [Image #1] "),
		},
		{
			name:       "batch multi-image paste separates tokens with single space",
			text:       "对比",
			selStart:   len("对比"),
			selEnd:     len("对比"),
			ordinals:   []int{1, 2},
			wantText:   "对比 [Image #1] [Image #2] ",
			wantCursor: len("对比 [Image #1] [Image #2] "),
		},
		{
			name:       "reversed selection bounds are normalized",
			text:       "hello world",
			selStart:   len("hello world"),
			selEnd:     len("hello "),
			ordinals:   []int{1},
			wantText:   "hello [Image #1] ",
			wantCursor: len("hello [Image #1] "),
		},
		{
			name:       "empty or non-positive ordinals are no-op",
			text:       "keep me",
			selStart:   2,
			selEnd:     4,
			ordinals:   []int{0, -1},
			wantText:   "keep me",
			wantCursor: 4,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotCur := InsertImageMentionsAtRange(tc.text, tc.selStart, tc.selEnd, tc.ordinals)
			if gotText != tc.wantText || gotCur != tc.wantCursor {
				t.Fatalf("InsertImageMentionsAtRange(%q, %d, %d, %v) = (%q, %d), want (%q, %d)",
					tc.text, tc.selStart, tc.selEnd, tc.ordinals, gotText, gotCur, tc.wantText, tc.wantCursor)
			}
		})
	}
}

func TestRemoveImageMentionAndRenumber(t *testing.T) {
	tests := []struct {
		name           string
		text           string
		cursor         int
		removedOrdinal int
		wantText       string
		wantCursor     int
	}{
		{
			name:           "sole token with trailing space becomes empty",
			text:           "[Image #1] ",
			cursor:         len("[Image #1] "),
			removedOrdinal: 1,
			wantText:       "",
			wantCursor:     0,
		},
		{
			name:           "remove first of two renumbers second and keeps clean spacing",
			text:           "[Image #1] [Image #2] ",
			cursor:         len("[Image #1] [Image #2] "),
			removedOrdinal: 1,
			wantText:       "[Image #1] ",
			wantCursor:     len("[Image #1] "),
		},
		{
			name:           "remove second of two preserves trailing space after first",
			text:           "[Image #1] [Image #2] ",
			cursor:         len("[Image #1] [Image #2] "),
			removedOrdinal: 2,
			wantText:       "[Image #1] ",
			wantCursor:     len("[Image #1] "),
		},
		{
			name:           "remove middle token in CJK prose avoids double space and shifts #3 to #2",
			text:           "对比 [Image #1]、[Image #2] 和 [Image #3] 的差异",
			cursor:         len("对比 [Image #1]、[Image #2] 和 [Image #3] 的差异"),
			removedOrdinal: 2,
			wantText:       "对比 [Image #1]、和 [Image #2] 的差异",
			wantCursor:     len("对比 [Image #1]、和 [Image #2] 的差异"),
		},
		{
			name:           "remove first in prose shifts #2 to #1 and preserves cursor before later text",
			text:           "请看 [Image #1] 和 [Image #2] 哪里不同",
			cursor:         len("请看 [Image #1] "),
			removedOrdinal: 1,
			wantText:       "请看 和 [Image #1] 哪里不同",
			wantCursor:     len("请看 "),
		},
		{
			name:           "trailing token at end trims preceding space",
			text:           "请看 [Image #1]",
			cursor:         len("请看 [Image #1]"),
			removedOrdinal: 1,
			wantText:       "请看",
			wantCursor:     len("请看"),
		},
		{
			name:           "token before CJK comma trims preceding space",
			text:           "看看 [Image #1]，谢谢",
			cursor:         len("看看 [Image #1]"),
			removedOrdinal: 1,
			wantText:       "看看，谢谢",
			wantCursor:     len("看看"),
		},
		{
			name:           "duplicate occurrences of removed ordinal all removed cleanly",
			text:           "[Image #1] [Image #1] ",
			cursor:         len("[Image #1] [Image #1] "),
			removedOrdinal: 1,
			wantText:       "",
			wantCursor:     0,
		},
		{
			name:           "code-fenced and inline-backtick mentions are untouched",
			text:           "说明 `[Image #1]` 和 `[Image #2]`，真实引用 [Image #1] 与 [Image #2] ",
			cursor:         len("说明 `[Image #1]` 和 `[Image #2]`，真实引用 [Image #1] 与 [Image #2] "),
			removedOrdinal: 1,
			wantText:       "说明 `[Image #1]` 和 `[Image #2]`，真实引用 与 [Image #1] ",
			wantCursor:     len("说明 `[Image #1]` 和 `[Image #2]`，真实引用 与 [Image #1] "),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotCur := RemoveImageMentionAndRenumber(tc.text, tc.cursor, tc.removedOrdinal)
			if gotText != tc.wantText || gotCur != tc.wantCursor {
				t.Fatalf("RemoveImageMentionAndRenumber(%q, %d, %d) = (%q, %d), want (%q, %d)",
					tc.text, tc.cursor, tc.removedOrdinal, gotText, gotCur, tc.wantText, tc.wantCursor)
			}
		})
	}
}

func TestFindMentionSpans_ImageMentionsAndBubbleLookup(t *testing.T) {
	atts := []ContextAttachment{
		{Kind: ContextAttachmentRole, Path: "review", Content: "codex/gpt-5.3"},
		{Kind: ContextAttachmentFile, Path: "apps/desktop/internal/gui/app.go"},
		{Kind: ContextAttachmentFile, Path: ".skein/inbox/20261227-150405_screenshot-150405.png"},
		{Kind: ContextAttachmentFile, Path: "diagram.webp", Content: "data:image/webp;base64,UklGRg=="},
	}

	lookup := BuildBubbleMentionLookup(atts, nil, nil)
	text := "请 @review 对照 [Image #1] 和 [Image #2] 检查 @app.go，忽略 [Image #3]、[Image #0]、[Image #01] 以及 `[Image #1]`"
	spans, extracted := FindMentionSpans(text, lookup)
	if len(spans) != 4 {
		t.Fatalf("expected 4 spans (@review, [Image #1], [Image #2], @app.go), got %d: %+v", len(spans), spans)
	}
	want := []struct {
		tok    string
		kind   MentionKind
		target string
	}{
		{"@review", MentionKindRole, "review"},
		{"[Image #1]", MentionKindImage, ".skein/inbox/20261227-150405_screenshot-150405.png"},
		{"[Image #2]", MentionKindImage, "diagram.webp"},
		{"@app.go", MentionKindFile, "apps/desktop/internal/gui/app.go"},
	}
	for i, w := range want {
		gotTok := text[spans[i].Start:spans[i].End]
		if gotTok != w.tok || spans[i].Kind != w.kind || spans[i].Target != w.target {
			t.Errorf("span[%d]: got (%q, %s, %q), want (%q, %s, %q)",
				i, gotTok, spans[i].Kind, spans[i].Target, w.tok, w.kind, w.target)
		}
	}
	// Image mentions must not synthesize duplicate ContextAttachments.
	if len(extracted) != 2 {
		t.Fatalf("expected 2 extracted non-image attachments (@review + @app.go), got %d: %+v", len(extracted), extracted)
	}

	// Prompt containing ONLY [Image #1] (no '@' anywhere) must still resolve.
	onlyImg := "看看 [Image #1] 这里怎么改"
	onlySpans, onlyAtts := FindMentionSpans(onlyImg, lookup)
	if len(onlySpans) != 1 || onlyImg[onlySpans[0].Start:onlySpans[0].End] != "[Image #1]" || onlySpans[0].Kind != MentionKindImage {
		t.Fatalf("expected single image span without '@', got %+v", onlySpans)
	}
	if len(onlyAtts) != 0 {
		t.Fatalf("expected 0 synthesized attachments for [Image #1], got %+v", onlyAtts)
	}

	// Zero image attachments => [Image #1] produces zero false positives.
	noImgLookup := BuildBubbleMentionLookup([]ContextAttachment{
		{Kind: ContextAttachmentFile, Path: "cmd/skeind/main.go"},
	}, nil, nil)
	if noSpans, _ := FindMentionSpans("See [Image #1] here", noImgLookup); len(noSpans) != 0 {
		t.Fatalf("expected 0 spans when no image attachments exist, got %+v", noSpans)
	}
}
