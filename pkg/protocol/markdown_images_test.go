package protocol_test

import (
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestExtractMarkdownImageRefsComprehensive(t *testing.T) {
	md := "" +
		"# Logo Candidates\n\n" +
		"Standalone image:\n\n" +
		"![Option A](design/logo/option_a.png)\n\n" +
		"````carousel\n" +
		"![Orig](C:/Users/alice/.gemini/antigravity-cli/brain/abc/scratch/original-icon.png)\n" +
		"<!-- slide -->\n" +
		"![B](C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_b.jpg)\n" +
		"````\n\n" +
		"```markdown\n" +
		"![Ignored Inside Code](ignored/code.png)\n" +
		"[Ignored Link](ignored/link.jpg)\n" +
		"```\n\n" +
		"- Linked file: [Icon Preview](file:///C:/Users/alice/repo/apps/desktop/resources/icon.png)\n" +
		"- Duplicate of standalone: [Option A Link](design/logo/option_a.png)\n" +
		"- Inline image in list: ![Inline Badge](charts/badge.webp)\n" +
		"- Inline code ref: `screenshots/login.bmp`\n" +
		"- Autolink: <file:///C:/Users/alice/repo/out/chart%201.png>\n" +
		"- Bare local path: 保存到了 C:\\Users\\alice\\.gemini\\antigravity-cli\\brain\\abc\\illus_c.jpg，请查看。\n" +
		"- External blocked: ![Tracker](https://example.com/pixel.png) and [Web](https://example.com/a.png)\n"

	refs := protocol.ExtractMarkdownImageRefs(md)
	if len(refs) != 8 {
		t.Fatalf("expected 8 deduplicated local image refs, got %d: %+v", len(refs), refs)
	}

	// 0: standalone Option A (must stay Standalone=true even though linked later)
	if refs[0].NormalizedPath != "design/logo/option_a.png" || !refs[0].Explicit || !refs[0].Standalone {
		t.Fatalf("ref[0] mismatch: %+v", refs[0])
	}
	// 1 & 2: carousel slides (Standalone=true, Explicit=true)
	if refs[1].NormalizedPath != "C:/Users/alice/.gemini/antigravity-cli/brain/abc/scratch/original-icon.png" || !refs[1].Standalone || !refs[1].Explicit {
		t.Fatalf("ref[1] mismatch: %+v", refs[1])
	}
	if refs[2].NormalizedPath != "C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_b.jpg" || !refs[2].Standalone || !refs[2].Explicit {
		t.Fatalf("ref[2] mismatch: %+v", refs[2])
	}
	// 3: Markdown file:// link (promoted gallery, Explicit=false, Standalone=false)
	if refs[3].NormalizedPath != "C:/Users/alice/repo/apps/desktop/resources/icon.png" || refs[3].Explicit || refs[3].Standalone || refs[3].Alt != "Icon Preview" {
		t.Fatalf("ref[3] mismatch: %+v", refs[3])
	}
	// 4: Inline ![Inline Badge](charts/badge.webp) inside list (Explicit=true, Standalone=false)
	if refs[4].NormalizedPath != "charts/badge.webp" || !refs[4].Explicit || refs[4].Standalone {
		t.Fatalf("ref[4] mismatch: %+v", refs[4])
	}
	// 5: Inline code `screenshots/login.bmp`
	if refs[5].NormalizedPath != "screenshots/login.bmp" || refs[5].Explicit || refs[5].Standalone {
		t.Fatalf("ref[5] mismatch: %+v", refs[5])
	}
	// 6: Autolink with %20 decoded
	if refs[6].NormalizedPath != "C:/Users/alice/repo/out/chart 1.png" || refs[6].Explicit || refs[6].Standalone {
		t.Fatalf("ref[6] mismatch: %+v", refs[6])
	}
	// 7: Bare Windows local path
	if refs[7].NormalizedPath != "C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_c.jpg" || refs[7].Explicit || refs[7].Standalone {
		t.Fatalf("ref[7] mismatch: %+v", refs[7])
	}
}

func TestExtractMarkdownImageRefsAllEightFormsAndGalleryDedup(t *testing.T) {
	md := "" +
		"![Option A](design/logo/option_a.png)\n\n" +
		"````carousel\n" +
		"![Orig](C:/Users/alice/.gemini/antigravity-cli/brain/abc/scratch/original-icon.png)\n" +
		"<!-- slide -->\n" +
		"![B](C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_b.jpg)\n" +
		"````\n\n" +
		"- [Icon Preview](file:///C:/Users/alice/repo/apps/desktop/resources/icon.png)\n" +
		"- [Option A Link](design/logo/option_a.png)\n" +
		"- ![Inline Badge](charts/badge.webp)\n" +
		"- `screenshots/login.bmp`\n" +
		"- <file:///C:/Users/alice/repo/out/chart%201.png>\n" +
		"- Saved to C:\\Users\\alice\\.gemini\\antigravity-cli\\brain\\abc\\illus_c.jpg，请查看。\n"

	all := protocol.ExtractMarkdownImageRefs(md)
	if len(all) != 8 {
		t.Fatalf("expected 8 unique refs, got %d: %+v", len(all), all)
	}
	gallery := protocol.ExtractMarkdownGalleryImageRefs(md)
	if len(gallery) != 5 {
		t.Fatalf("expected 5 non-standalone gallery refs, got %d: %+v", len(gallery), gallery)
	}
	if gallery[3].NormalizedPath != "C:/Users/alice/repo/out/chart 1.png" {
		t.Fatalf("expected percent-decoded autolink path, got %q", gallery[3].NormalizedPath)
	}
	if gallery[4].NormalizedPath != "C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_c.jpg" {
		t.Fatalf("expected bare Windows path extracted without CJK punctuation, got %q", gallery[4].NormalizedPath)
	}
}

func TestNormalizeImageReferenceURLAndAgentArtifactSubpath(t *testing.T) {
	cases := []struct {
		raw        string
		want       string
		wantOK     bool
		wantBrain  bool
	}{
		{"file:///C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.jpg", "C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.jpg", true, true},
		{"file://localhost/Users/alice/.gemini/antigravity/brain/id1/a.png?v=1#top", "/Users/alice/.gemini/antigravity/brain/id1/a.png", true, true},
		{"<./design/my%20logo.png>", "design/my logo.png", true, false},
		{"https://example.com/a.png", "", false, false},
		{"data:image/png;base64,AAAA", "", false, false},
		{"javascript:alert(1)", "", false, false},
	}
	for _, tc := range cases {
		got, ok := protocol.NormalizeImageReferenceURL(tc.raw)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("NormalizeImageReferenceURL(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
		}
		if gotBrain := protocol.IsAgentArtifactSubpath(tc.raw); gotBrain != tc.wantBrain {
			t.Errorf("IsAgentArtifactSubpath(%q) = %v, want %v", tc.raw, gotBrain, tc.wantBrain)
		}
	}
}
