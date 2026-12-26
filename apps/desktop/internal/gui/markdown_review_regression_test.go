package gui

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestMarkdownStreamingTailTableQuoteAlertCarouselNotStuck(t *testing.T) {
	wsDir := t.TempDir()
	designDir := filepath.Join(wsDir, "design")
	if err := os.MkdirAll(designDir, 0o755); err != nil {
		t.Fatalf("mkdir design: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "live.png"), makeTestPNGSized(t, 48, 48, color.RGBA{R: 50, G: 140, B: 230, A: 255}), 0o644); err != nil {
		t.Fatalf("write live.png: %v", err)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
	}
	if th := app.activeThread(); th != nil {
		th.WorktreePath = wsDir
		th.HostID = "host-local"
	}
	app.captureMarkdownImageScopeSnapshot()

	// 1. Streaming trailing Table: Editorial Ledger renders LIVE and stays intact when done.
	t.Run("StreamingTrailingTable", func(t *testing.T) {
		srcSig := ui.NewSignal("| Metric | Value |\n| --- | --- |\n| Latency | 12ms |")
		doneSig := ui.NewSignal(false)
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 640)
		opts.Reveal = &markdown.Reveal{Unit: markdown.AtOnce}

		tt := ui.NewTester(func() {
			markdown.Stream(srcSig, doneSig, opts)
		}, 900, 600)
		tt.Advance(200 * time.Millisecond)

		if !tt.HasText("Copy Excel") || !tt.HasText("Export CSV") || !tt.HasText("Latency") {
			t.Fatalf("expected Editorial Ledger Table live while streaming; texts=%v", tt.Texts())
		}
		doneSig.Set(true)
		tt.Advance(200 * time.Millisecond)
		if !tt.HasText("Copy Excel") || !tt.HasText("Export CSV") || !tt.HasText("12ms") {
			t.Fatalf("expected Editorial Ledger Table retained after stream completion; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "streaming-trailing-table")
	})

	// 2. Streaming trailing GitHub Alert: renders LIVE and stays intact after stream completion.
	t.Run("StreamingTrailingGitHubAlert", func(t *testing.T) {
		srcSig := ui.NewSignal("> [!TIP]\n> Streamed tip stays styled.")
		doneSig := ui.NewSignal(false)
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 640)
		opts.Reveal = &markdown.Reveal{Unit: markdown.AtOnce}

		tt := ui.NewTester(func() {
			markdown.Stream(srcSig, doneSig, opts)
		}, 900, 600)
		tt.Advance(200 * time.Millisecond)

		if !tt.HasText("Tip") || !tt.HasText("Streamed tip stays styled.") {
			t.Fatalf("expected GitHub Alert live while streaming; texts=%v", tt.Texts())
		}
		doneSig.Set(true)
		tt.Advance(200 * time.Millisecond)
		if !tt.HasText("Tip") || !tt.HasText("Streamed tip stays styled.") {
			t.Fatalf("expected GitHub Alert retained after stream completion; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "streaming-trailing-alert")
	})

	// 3. Streaming trailing Carousel (unclosed fence while streaming): renders LIVE once image arrives.
	t.Run("StreamingTrailingCarousel", func(t *testing.T) {
		srcSig := ui.NewSignal("````carousel\n![Live Slide](design/live.png)")
		doneSig := ui.NewSignal(false)
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 640)
		opts.Reveal = &markdown.Reveal{Unit: markdown.AtOnce}

		tt := ui.NewTester(func() {
			markdown.Stream(srcSig, doneSig, opts)
		}, 900, 600)
		waitOfficeCond(t, tt, 3*time.Second, func() bool {
			return tt.HasText("Live Slide") && tt.HasText("Preview")
		}, "carousel slide rendered live while streaming")

		doneSig.Set(true)
		tt.Advance(200 * time.Millisecond)
		if !tt.HasText("Live Slide") || !tt.HasText("Preview") {
			t.Fatalf("expected Carousel retained after stream completion; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "streaming-trailing-carousel")
	})
}

func TestMarkdownTableCellGuardsRefLinksQuotesAndHTMLBlocks(t *testing.T) {
	t.Run("GuardTableCellInlineMarkdownAndPipeUnescape", func(t *testing.T) {
		if got := unescapeTableCellPipes("`a \\| b`"); got != "`a | b`" {
			t.Errorf("unescapeTableCellPipes = %q, want %q", got, "`a | b`")
		}
		blockSamples := []struct {
			raw          string
			wantPrefix   string
			mustStayPara bool
		}{
			{"* item", `\* item`, true},
			{"- bullet", `\- bullet`, true},
			{"+ plus", `\+ plus`, true},
			{"1. **step**", `1\. **step**`, true},
			{"2) item", `2\) item`, true},
			{"# Title [x](y)", `\# Title [x](y)`, true},
			{"> **quoted**", `\> **quoted**`, true},
			{"***", `\***`, true},
			{"---", `\---`, true},
			{"___", `\___`, true},
			{"```go", "\\```go", true},
			{"~~~sh", `\~~~sh`, true},
		}
		for _, tc := range blockSamples {
			guarded := guardTableCellInlineMarkdown(tc.raw)
			if guarded != tc.wantPrefix {
				t.Errorf("guardTableCellInlineMarkdown(%q) = %q, want %q", tc.raw, guarded, tc.wantPrefix)
			}
			doc := parser.Parse(guarded)
			if doc.Len() < 2 || doc.Block(1).Kind != parser.Paragraph {
				t.Errorf("guarded cell %q parsed as block kind %v, want Paragraph", guarded, doc.Block(1).Kind)
			}
		}
		// Inline formatting and triple-backtick inline code spans must NOT be broken.
		for _, keep := range []string{"**bold**", "*italic*", "***both***", "```inline```"} {
			if got := guardTableCellInlineMarkdown(keep); got != keep {
				t.Errorf("guardTableCellInlineMarkdown(%q) altered valid inline syntax to %q", keep, got)
			}
		}
	})

	t.Run("TableCellHasInlineMarkdownExpandedDetection", func(t *testing.T) {
		for _, yes := range []string{
			"www.example.com",
			"dev@example.com",
			"$x_1 + x_2$",
			"a &amp; b",
			`a \(x\) b`,
		} {
			if !tableCellHasInlineMarkdown(yes) {
				t.Errorf("expected tableCellHasInlineMarkdown(%q) == true", yes)
			}
		}
		if tableCellHasInlineMarkdown("plain 123ms") {
			t.Error("expected plain text cell to return false")
		}
	})

	t.Run("EditorialTableRefLinksPipeUnescapeHTMLStripAndNestedQuote", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		md := strings.Join([]string{
			"| Syntax | Result | Reference |",
			"| --- | --- | --- |",
			"| `a \\| b` | <b>Bold</b><br>Line2 | [Spec][spec] |",
			"| * item | # Heading [x](https://x.test) | dev@example.com |",
			"",
			"> Outer quote with [Spec][spec] and nested table:",
			">",
			"> | Inner | Val |",
			"> | --- | --- |",
			"> | K1 | V1 |",
			"",
			"[spec]: https://example.com/spec",
		}, "\n")

		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
		tt := ui.NewTester(func() {
			app.uiCtxMu.Lock()
			app.uiCtx = ui.Current()
			app.uiCtxMu.Unlock()
			markdown.View(preprocessMarkdownForDisplay(md), opts)
		}, 900, 800)
		tt.Advance(200 * time.Millisecond)

		joined := strings.Join(tt.Texts(), "\n")
		for _, want := range []string{
			"a | b",
			"Bold",
			"Line2",
			"Spec",
			"* item",
			"# Heading",
			"dev@example.com",
			"Outer quote",
			"Inner",
			"K1",
			"V1",
		} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing %q in rendered markdown; texts:\n%s", want, joined)
			}
		}
		// Raw <b> or <br> tags must NOT leak into cell accessibility labels!
		if _, leaked := tt.AccessByRole(ui.RoleCell, "<b>Bold</b><br>Line2"); leaked {
			t.Fatal("expected inline HTML tags stripped from RoleCell accessibility label")
		}
		if _, clean := tt.AccessByRole(ui.RoleCell, "Bold Line2"); !clean {
			t.Fatalf("expected clean RoleCell label 'Bold Line2'; texts=%v", tt.Texts())
		}
		// Clicking reference link [Spec][spec] inside table opens https://example.com/spec!
		clickAccessLink(t, tt, "Spec")
		if got := tt.OpenedURLs(); len(got) == 0 || got[0] != "https://example.com/spec" {
			t.Fatalf("expected reference link [Spec][spec] inside table to open https://example.com/spec, got %q", got)
		}
		assertZeroReactiveHygiene(t, tt, "editorial-table-and-nested-quote")
	})

	t.Run("ContainerAwareTableFitsMeasureAndListIndentAndCopyMarkdown", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		// Narrow container (e.g. Preview Drawer 320px) triggers ScrollX for a 420px table,
		// while a 680px container fits it edge-to-edge.
		if app.markdownTableFitsMeasure(nil, 420, 320, nil, 0) {
			t.Fatal("expected 420px table NOT to fit inside 320px container")
		}
		if !app.markdownTableFitsMeasure(nil, 420, 680, nil, 0) {
			t.Fatal("expected 420px table to fit inside 680px container")
		}
		// Nested inside a list (indent=48px): 420px table no longer fits 450px container (450-48=402 < 420).
		if app.markdownTableFitsMeasure(nil, 420, 450, nil, 48) {
			t.Fatal("expected 420px table NOT to fit 450px container after 48px list nesting indent")
		}

		// Plain-text cells in <=40 cell Editorial Ledger tables participate in Select All + Copy as Markdown.
		md := "Before table.\n\n| Name | Value |\n| --- | --- |\n| PlainAlpha | **BoldBeta** |\n| PlainGamma | PlainDelta |\n\nAfter table."
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
		tt := ui.NewTester(func() {
			markdown.View(md, opts)
		}, 900, 600)
		tt.Frame()
		// Focus/click inside the view, Select All, Copy as Markdown (Ctrl+Shift+C / Cmd+Shift+C).
		tt.ClickAt(ui.Point{X: 40, Y: 10})
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
		tt.Frame()
		copied := tt.Clipboard()
		for _, want := range []string{"PlainAlpha", "BoldBeta", "PlainGamma", "PlainDelta"} {
			if !strings.Contains(copied, want) {
				t.Fatalf("Copy as Markdown on Editorial Ledger table dropped cell %q; copied=%q", want, copied)
			}
		}
		assertZeroReactiveHygiene(t, tt, "editorial-table-copy-markdown")
	})

	t.Run("RawHTMLBlocksCommentsBreaksDetailsAndLocalImg", func(t *testing.T) {
		wsDir := t.TempDir()
		designDir := filepath.Join(wsDir, "design")
		if err := os.MkdirAll(designDir, 0o755); err != nil {
			t.Fatalf("mkdir design: %v", err)
		}
		if err := os.WriteFile(filepath.Join(designDir, "html_shot.png"), makeTestPNGSized(t, 40, 30, color.RGBA{R: 90, G: 180, B: 120, A: 255}), 0o644); err != nil {
			t.Fatalf("write html_shot.png: %v", err)
		}

		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()
		if pg := app.activeProject(); pg != nil {
			pg.RootPath = wsDir
			pg.HostID = "host-local"
		}
		if th := app.activeThread(); th != nil {
			th.WorktreePath = wsDir
			th.HostID = "host-local"
		}
		app.captureMarkdownImageScopeSnapshot()

		md := strings.Join([]string{
			"<!-- secret html comment -->",
			"",
			"<br/>",
			"",
			"<details>",
			"<summary>Architecture Notes</summary>",
			"Revealed **inner detail** text.",
			"</details>",
			"",
			`<img src="design/html_shot.png" alt="HTML Shot">`,
		}, "\n")

		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
		tt := ui.NewTester(func() {
			markdown.View(preprocessMarkdownForDisplay(md), opts)
		}, 900, 700)

		waitOfficeCond(t, tt, 3*time.Second, func() bool {
			return tt.HasText("Architecture Notes") && tt.HasText("HTML Shot") && tt.HasText("Preview")
		}, "HTML details summary and local <img> card rendered")

		if tt.HasText("secret html comment") {
			t.Fatalf("HTML comment must be hidden; texts=%v", tt.Texts())
		}
		if tt.HasText("<br/>") {
			t.Fatalf("standalone <br/> must render spacer, not raw text; texts=%v", tt.Texts())
		}
		if tt.HasText("inner detail") {
			t.Fatalf("collapsed <details> body must start hidden; texts=%v", tt.Texts())
		}

		if err := tt.Click("Architecture Notes"); err != nil {
			t.Fatalf("click <details> summary: %v", err)
		}
		if !tt.HasText("inner detail") {
			t.Fatalf("expected <details> body revealed after click; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "raw-html-block-handling")
	})
}

func TestPreviewDrawerMDXRelativeImagesAndMultiChunkOutlineAnchor(t *testing.T) {
	wsDir := t.TempDir()
	guidesDir := filepath.Join(wsDir, "docs", "guides")
	assetsDir := filepath.Join(wsDir, "docs", "assets")
	if err := os.MkdirAll(guidesDir, 0o755); err != nil {
		t.Fatalf("mkdir guides: %v", err)
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(guidesDir, "flow.png"), makeTestPNGSized(t, 44, 32, color.RGBA{R: 40, G: 110, B: 220, A: 255}), 0o644); err != nil {
		t.Fatalf("write flow.png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "arch.png"), makeTestPNGSized(t, 44, 32, color.RGBA{R: 200, G: 90, B: 60, A: 255}), 0o644); err != nil {
		t.Fatalf("write arch.png: %v", err)
	}
	outsideSecret := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outsideSecret, makeTestPNGSized(t, 16, 16, color.RGBA{R: 255, G: 0, B: 0, A: 255}), 0o644); err != nil {
		t.Fatalf("write secret.png: %v", err)
	}

	mdxRel := "docs/guides/overview.mdx"
	mdxContent := strings.Join([]string{
		"# MDX Architecture",
		"",
		"## Build & Test",
		"",
		"![Local Flow](./flow.png)",
		"",
		"![Sibling Asset](../assets/arch.png)",
		"",
		"## Summary",
		"",
		"First summary section.",
		"",
		"## Summary",
		"",
		"Second summary section.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(wsDir, filepath.FromSlash(mdxRel)), []byte(mdxContent), 0o644); err != nil {
		t.Fatalf("write overview.mdx: %v", err)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
		pg.HostCapsule = "local"
	}
	if th := app.activeThread(); th != nil {
		th.WorktreePath = wsDir
		th.HostID = "host-local"
		th.HostCapsule = "local"
	}

	// Verify safe relative paths resolve inside previewBaseDir while escaping traversal is blocked.
	snap := app.captureMarkdownImageScopeSnapshotWithBaseDir("docs/guides")
	if target, err := resolveMarkdownImageTargetWithScope("./flow.png", snap); err != nil || !strings.HasSuffix(target.previewTarget, "docs/guides/flow.png") {
		t.Fatalf("./flow.png target = (%+v, %v), want docs/guides/flow.png", target, err)
	}
	if target, err := resolveMarkdownImageTargetWithScope("../assets/arch.png", snap); err != nil || !strings.HasSuffix(target.previewTarget, "docs/assets/arch.png") {
		t.Fatalf("../assets/arch.png target = (%+v, %v), want docs/assets/arch.png", target, err)
	}
	if _, err := resolveMarkdownImageTargetWithScope("../../../secret.png", snap); err == nil {
		t.Fatal("expected ../../../secret.png to be rejected as escaping workspace")
	}

	// Open .mdx in Preview Drawer -> renders as Markdown with both relative images loaded!
	app.openArtifactPreview(mdxRel, protocol.ArtifactCategoryDocument)
	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("MDX Architecture") && tt.HasText("Local Flow") && tt.HasText("Sibling Asset") && tt.HasText("Preview")
	}, "MDX preview and relative ./ and ../ images rendered")

	// Document Outline recognizes .mdx preview!
	title, headings, targetMsgID, _ := app.resolveOutlineTarget()
	if title != "overview.mdx" || targetMsgID != -1 || len(headings) != 4 {
		t.Fatalf("resolveOutlineTarget for .mdx = (title=%q msgID=%d headings=%+v)", title, targetMsgID, headings)
	}
	if !app.scrollActiveMarkdownAnchor(-1, "build-test") {
		t.Fatal("expected Outline scrollActiveMarkdownAnchor(-1, 'build-test') to match Preview Drawer heading")
	}
	if !app.scrollActiveMarkdownAnchor(-1, "summary-1") {
		t.Fatal("expected Outline scrollActiveMarkdownAnchor(-1, 'summary-1') to match duplicate Preview Drawer heading")
	}

	// Multi-chunk timeline anchor jump via scrollActiveMarkdownAnchor across chunkIdx 0 and 1.
	chunkTT := ui.NewTester(func() {
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 640)
		mv0 := markdown.View("# Intro\n\nChunk zero.", opts)
		mv1 := markdown.View("## Build & Test\n\nChunk one.", opts)
		app.registerMarkdownView(777, 0, mv0)
		app.registerMarkdownView(777, 1, mv1)
	}, 900, 600)
	chunkTT.Frame()
	if !app.scrollActiveMarkdownAnchor(777, "build-test") {
		t.Fatal("expected scrollActiveMarkdownAnchor(777, 'build-test') to find heading in chunk 1")
	}
	if !app.scrollActiveMarkdownAnchor(0, "#build-test") {
		t.Fatal("expected handleMarkdownLink-style scrollActiveMarkdownAnchor(0, '#build-test') to succeed")
	}
	assertZeroReactiveHygiene(t, tt, "preview-drawer-mdx-and-relative-images")
}
