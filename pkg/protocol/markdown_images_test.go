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

func TestNormalizeImageReferenceURL_EscapesHashPercentAndUNC(t *testing.T) {
	cases := []struct {
		name   string
		raw    string
		want   string
		wantOK bool
	}{
		// CommonMark escaped destinations vs Windows backslash paths.
		{"escaped parens relative", `assets/fig\(1\).png`, "assets/fig(1).png", true},
		{"escaped space relative", `my\ photo.png`, "my photo.png", true},
		{"escaped brackets and underscore", `assets/v1\_\[final\].png`, "assets/v1_[final].png", true},
		{"windows drive with dot dir", `C:\Users\alice\.gemini\brain\a.png`, "C:/Users/alice/.gemini/brain/a.png", true},
		{"windows drive with underscore dir", `C:\Users\alice\_work\a.png`, "C:/Users/alice/_work/a.png", true},
		{"windows relative dot slash", `.\_work\a.png`, "_work/a.png", true},
		{"windows relative subdir dot dir", `dir\.gemini\a.png`, "dir/.gemini/a.png", true},
		{"windows leading backslash underscore dir", `\_work\a.png`, "/_work/a.png", true},

		// Local filenames containing '#' or '%'.
		{"local filename with hash", `screenshots/issue#42.png`, "screenshots/issue#42.png", true},
		{"local filename with hash and fragment", `screenshots/issue#42.png#dark`, "screenshots/issue#42.png", true},
		{"windows csharp dir with hash", `C:\proj\c#\logo.png`, "C:/proj/c#/logo.png", true},
		{"file uri with hash before ext and fragment", `file:///C:/proj/issue#42.png#top`, "C:/proj/issue#42.png", true},
		{"local filename with literal percent25", `sales_50%25.png`, "sales_50%25.png", true},
		{"file uri decodes percent25", `file:///C:/repo/sales_50%25.png`, "C:/repo/sales_50%.png", true},
		{"commonmark percent20 decoded", `my%20photo.png`, "my photo.png", true},
		{"windows path does not percent decode", `C:\Users\alice\sales_50%25.png`, "C:/Users/alice/sales_50%25.png", true},

		// UNC paths and non-localhost file:// URIs.
		{"unc backslash path", `\\server\share\dir\a.png`, "//server/share/dir/a.png", true},
		{"unc slash path preserved", `//server/share/dir/../a.png`, "//server/share/a.png", true},
		{"file uri non-localhost server", `file://server/share/a.png`, "//server/share/a.png", true},
		{"file uri four slashes unc", `file:////server/share/sub%20dir/a.png`, "//server/share/sub dir/a.png", true},
		{"file uri bare server rejected", `file://server`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := protocol.NormalizeImageReferenceURL(tc.raw)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("NormalizeImageReferenceURL(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestExtractMarkdownImageRefs_EscapedDestsAndParenTitles(t *testing.T) {
	md := "" +
		`![Escaped](assets/fig\(1\).png)` + "\n\n" +
		`![WinPath](C:\Users\alice\.gemini\brain\a.png)` + "\n\n" +
		`![Space](my\ photo.png)` + "\n\n" +
		`![Diagram](diagram.png (Diagram Title))` + "\n\n" +
		`![DiagramEsc](diagram2.png (Diagram \(v2\) Title))` + "\n\n" +
		`![Bracketed](<my diagram.png> (Title))` + "\n"

	refs := protocol.ExtractMarkdownImageRefs(md)
	want := []string{
		"assets/fig(1).png",
		"C:/Users/alice/.gemini/brain/a.png",
		"my photo.png",
		"diagram.png",
		"diagram2.png",
		"my diagram.png",
	}
	if len(refs) != len(want) {
		t.Fatalf("got %d refs (%+v), want %d", len(refs), refs, len(want))
	}
	for i, w := range want {
		if refs[i].NormalizedPath != w || !refs[i].Explicit || !refs[i].Standalone {
			t.Errorf("ref[%d] = %+v, want NormalizedPath=%q Explicit=true Standalone=true", i, refs[i], w)
		}
	}
}

func TestExtractMarkdownImageRefs_LinkedLocalImages(t *testing.T) {
	md := "" +
		"- External link wrapping local image: [![badge](local.png)](https://example.com)\n" +
		"- Local thumb linking full image: [![thumb](thumb.png)](full.png)\n" +
		"- Empty alt thumb linking full image: [![](thumb2.png)](full2.png)\n"

	refs := protocol.ExtractMarkdownImageRefs(md)
	if len(refs) != 5 {
		t.Fatalf("expected 5 refs, got %d: %+v", len(refs), refs)
	}
	if refs[0].NormalizedPath != "local.png" || !refs[0].Explicit || refs[0].Standalone || refs[0].Alt != "badge" {
		t.Fatalf("ref[0] mismatch: %+v", refs[0])
	}
	if refs[1].NormalizedPath != "thumb.png" || !refs[1].Explicit || refs[1].Standalone || refs[1].Alt != "thumb" {
		t.Fatalf("ref[1] mismatch: %+v", refs[1])
	}
	if refs[2].NormalizedPath != "full.png" || refs[2].Explicit || refs[2].Standalone || refs[2].Alt != "thumb" {
		t.Fatalf("ref[2] should clean markdown image alt instead of literal syntax: %+v", refs[2])
	}
	if refs[3].NormalizedPath != "thumb2.png" || refs[3].Alt != "thumb2.png" {
		t.Fatalf("ref[3] mismatch: %+v", refs[3])
	}
	if refs[4].NormalizedPath != "full2.png" || refs[4].Alt != "full2.png" {
		t.Fatalf("ref[4] mismatch: %+v", refs[4])
	}
}

func TestExtractMarkdownImageRefs_SkipAllCodeBlocksAndCarouselNestedCode(t *testing.T) {
	md := "" +
		"Intro paragraph.\n\n" +
		"    ![IndentedCode4Spaces](ignored/indent4.png)\n" +
		"    ![IndentedCodeContinued](ignored/indent4b.png)\n\n" +
		"\t![TabIndentedCode](ignored/tab.png)\n\n" +
		"> ```markdown\n" +
		"> ![InQuotedFence](ignored/quoted_fence.png)\n" +
		"> ```\n\n" +
		"- List item with indented fence:\n" +
		"    ```markdown\n" +
		"    ![InListFence](ignored/list_fence.png)\n" +
		"    ```\n\n" +
		"````carousel\n" +
		"```markdown\n" +
		"![NestedFenceInCarousel](ignored/carousel_nested.png)\n" +
		"```\n" +
		"<!-- slide -->\n" +
		"`![InlineCodeInCarousel](ignored/carousel_inline.png)`\n" +
		"<!-- slide -->\n" +
		"\\![EscapedInCarousel](ignored/carousel_escaped.png)\n" +
		"<!-- slide -->\n" +
		"![RealSlide](slides/real.png)\n" +
		"````\n\n" +
		"![AfterAll](real/after.png)\n"

	refs := protocol.ExtractMarkdownImageRefs(md)
	if len(refs) != 2 {
		t.Fatalf("expected only 2 real refs (carousel slide + after), got %d: %+v", len(refs), refs)
	}
	if refs[0].NormalizedPath != "slides/real.png" || !refs[0].Explicit || !refs[0].Standalone {
		t.Fatalf("ref[0] mismatch: %+v", refs[0])
	}
	if refs[1].NormalizedPath != "real/after.png" || !refs[1].Explicit || !refs[1].Standalone {
		t.Fatalf("ref[1] mismatch: %+v", refs[1])
	}
}

func TestExtractMarkdownImageRefs_MultiLineParagraphStandaloneDetection(t *testing.T) {
	md := "" +
		"Here is the screenshot:\n" +
		"![MixedAfterProse](mixed/after_prose.png)\n\n" +
		"![MixedBeforeProse](mixed/before_prose.png)\n" +
		"Caption without blank line.\n\n" +
		"> Quoted prose:\n" +
		"> ![MixedInQuote](mixed/in_quote.png)\n\n" +
		"# Heading\n" +
		"![AfterHeading](standalone/after_heading.png)\n" +
		"- List boundary\n" +
		"![AfterList](standalone/after_list.png)\n\n" +
		"![Pair1](standalone/pair1.png)\n" +
		"![Pair2](standalone/pair2.png)\n"

	refs := protocol.ExtractMarkdownImageRefs(md)
	wantStandalone := map[string]bool{
		"mixed/after_prose.png":        false,
		"mixed/before_prose.png":       false,
		"mixed/in_quote.png":           false,
		"standalone/after_heading.png": true,
		"standalone/after_list.png":    true,
		"standalone/pair1.png":         true,
		"standalone/pair2.png":         true,
	}
	if len(refs) != len(wantStandalone) {
		t.Fatalf("got %d refs (%+v), want %d", len(refs), refs, len(wantStandalone))
	}
	for _, r := range refs {
		want, ok := wantStandalone[r.NormalizedPath]
		if !ok {
			t.Errorf("unexpected ref: %+v", r)
			continue
		}
		if r.Standalone != want || !r.Explicit {
			t.Errorf("ref %q: Standalone=%v Explicit=%v, want Standalone=%v Explicit=true", r.NormalizedPath, r.Standalone, r.Explicit, want)
		}
	}
}

func TestExtractMarkdownImageRefs_ParensSpacesInlineCodeAndBarePaths(t *testing.T) {
	md := "" +
		"- Inline code with parens+space: `screenshot (1).png` and `assets/fig(2).png` and `assets/shot (copy 1).png`\n" +
		"- Inline code literal percent: `sales_50%25.png` and hash `screenshots/issue#42.png`\n" +
		"- Inline code non-images rejected: `foo(bar)`, `a = b.png`, `open screenshot.png`, `rm -f a.png`, `render(a.png)`\n" +
		"- Bare Windows with parens+space: Saved to C:\\Users\\alice\\screenshot (1).png.\n" +
		"- Bare POSIX inside outer parens: (see /Users/alice/docs/fig(1).png)\n" +
		"- Bare POSIX followed by parenthetical prose: See /Users/alice/docs/clean.png (updated)\n" +
		"- Bare UNC path: Shared at \\\\fileserver\\share\\reports\\chart.png，请查看。\n"

	refs := protocol.ExtractMarkdownImageRefs(md)
	want := []string{
		"screenshot (1).png",
		"assets/fig(2).png",
		"assets/shot (copy 1).png",
		"sales_50%25.png",
		"screenshots/issue#42.png",
		"C:/Users/alice/screenshot (1).png",
		"/Users/alice/docs/fig(1).png",
		"/Users/alice/docs/clean.png",
		"//fileserver/share/reports/chart.png",
	}
	if len(refs) != len(want) {
		t.Fatalf("got %d refs (%+v), want %d (%v)", len(refs), refs, len(want), want)
	}
	for i, w := range want {
		if refs[i].NormalizedPath != w {
			t.Errorf("ref[%d].NormalizedPath = %q, want %q", i, refs[i].NormalizedPath, w)
		}
	}
}
