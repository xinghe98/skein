package client

import (
	"strings"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestHasComposerDraftContent(t *testing.T) {
	if HasComposerDraftContent("", nil) {
		t.Fatal("empty text + nil attachments should not be a draft")
	}
	if HasComposerDraftContent("   \n\t  ", nil) {
		t.Fatal("whitespace-only text should not be a draft")
	}
	if !HasComposerDraftContent("hello", nil) {
		t.Fatal("non-empty text should be a draft")
	}
	if !HasComposerDraftContent("   ", []protocol.ContextAttachment{{Kind: protocol.ContextAttachmentFile, Path: "a.go"}}) {
		t.Fatal("attachments without text should be a draft")
	}
}

func TestFormatComposerDraftSnippet(t *testing.T) {
	if ok, snip := FormatComposerDraftSnippet("  \n ", nil, "zh-CN"); ok || snip != "" {
		t.Fatalf("got (%v, %q), want (false, \"\")", ok, snip)
	}

	ok, snip := FormatComposerDraftSnippet("  第一行\n\t第二行   第三词  ", nil, "zh-CN")
	if !ok || snip != "第一行 第二行 第三词" {
		t.Fatalf("got (%v, %q), want (true, %q)", ok, snip, "第一行 第二行 第三词")
	}

	longText := strings.Repeat("a", 140)
	ok, snip = FormatComposerDraftSnippet(longText, nil, "en-US")
	if !ok || !strings.HasSuffix(snip, "…") || len([]rune(snip)) != defaultDraftSnippetMaxRunes+1 {
		t.Fatalf("unexpected truncation: ok=%v len=%d snip=%q", ok, len([]rune(snip)), snip)
	}

	ok, snip = FormatComposerDraftSnippet("", []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: `C:\repo\src\login.go`},
	}, "zh-CN")
	if !ok || snip != "[login.go]" {
		t.Fatalf("single file attachment got (%v, %q), want [login.go]", ok, snip)
	}

	ok, snip = FormatComposerDraftSnippet("", []protocol.ContextAttachment{
		{Kind: "image", Content: "data:image/png;base64,AAAA"},
	}, "zh-CN")
	if !ok || snip != "[图片]" {
		t.Fatalf("single image zh got (%v, %q), want [图片]", ok, snip)
	}

	ok, snip = FormatComposerDraftSnippet("", []protocol.ContextAttachment{
		{Kind: "image", Content: "data:image/png;base64,AAAA"},
	}, "en-US")
	if !ok || snip != "[Image]" {
		t.Fatalf("single image en got (%v, %q), want [Image]", ok, snip)
	}

	ok, snip = FormatComposerDraftSnippet("", []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: "a.go"},
		{Kind: protocol.ContextAttachmentFile, Path: "b.go"},
	}, "zh-CN")
	if !ok || snip != "[2 个附件]" {
		t.Fatalf("multi attachments zh got (%v, %q), want [2 个附件]", ok, snip)
	}

	ok, snip = FormatComposerDraftSnippet("", []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: "a.go"},
		{Kind: protocol.ContextAttachmentFile, Path: "b.go"},
	}, "en-US")
	if !ok || snip != "[2 attachments]" {
		t.Fatalf("multi attachments en got (%v, %q), want [2 attachments]", ok, snip)
	}
}
