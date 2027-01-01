package gui

import (
	"fmt"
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

func TestMarkdownSliceCLocalizedAlertsDetailsFrontmatterAndThoughtBlocks(t *testing.T) {
	for _, locale := range []string{"en-US", "zh-CN"} {
		t.Run("LocalizedAlertTitles/"+locale, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: locale})
			defer app.Close()
			opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
			md := strings.Join([]string{
				"> [!NOTE]",
				"> Note body text.",
				"",
				"> [!WARNING]",
				"> Warning body text.",
				"",
				"- > [!TIP]",
				"  > Nested tip body text.",
			}, "\n")
			tt := ui.NewTester(func() {
				app.uiCtxMu.Lock()
				app.uiCtx = ui.Current()
				app.uiCtxMu.Unlock()
				markdown.View(preprocessMarkdownForDisplay(md), opts)
			}, 900, 700)
			tt.Advance(100 * time.Millisecond)
			m := app.msgs()
			joined := strings.Join(tt.Texts(), "\n")
			for _, want := range []string{
				m.MarkdownAlertNote(), "Note body text.",
				m.MarkdownAlertWarning(), "Warning body text.",
				m.MarkdownAlertTip(), "Nested tip body text.",
			} {
				if !strings.Contains(joined, want) {
					t.Fatalf("%s: localized alert render missing %q; texts:\n%s", locale, want, joined)
				}
			}
			assertZeroReactiveHygiene(t, tt, "localized-alerts-"+locale)
		})
	}

	t.Run("MultiBlockDetailsWithBlankLinesAndOmittedSummary", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
		md := strings.Join([]string{
			"<details>",
			"",
			"First detail paragraph.",
			"",
			"Second detail paragraph.",
			"</details>",
			"",
			"<details>",
			"<summary>Multi Block</summary>",
			"",
			"Block alpha.",
			"",
			"Block beta.",
			"</details>",
		}, "\n")
		tt := ui.NewTester(func() {
			app.uiCtxMu.Lock()
			app.uiCtx = ui.Current()
			app.uiCtxMu.Unlock()
			markdown.View(preprocessMarkdownForDisplay(md), opts)
		}, 900, 700)
		tt.Frame()
		m := app.msgs()
		if !tt.HasText(m.MarkdownDetailsDefault()) {
			t.Fatalf("omitted <summary> should use localized MarkdownDetailsDefault(); texts=%v", tt.Texts())
		}
		if !tt.HasText("Multi Block") {
			t.Fatalf("explicit <summary> missing; texts=%v", tt.Texts())
		}
		if tt.HasText("First detail paragraph.") || tt.HasText("Block alpha.") {
			t.Fatalf("collapsed multi-block <details> leaked body; texts=%v", tt.Texts())
		}
		if err := tt.Click(m.MarkdownDetailsDefault()); err != nil {
			t.Fatalf("click default details summary: %v", err)
		}
		if err := tt.Click("Multi Block"); err != nil {
			t.Fatalf("click multi-block summary: %v", err)
		}
		tt.Frame()
		for _, want := range []string{"First detail paragraph.", "Second detail paragraph.", "Block alpha.", "Block beta."} {
			if !tt.HasText(want) {
				t.Fatalf("expanded multi-block details missing %q; texts=%v", want, tt.Texts())
			}
		}
		assertZeroReactiveHygiene(t, tt, "multi-block-details")
	})

	t.Run("FrontmatterNotRenderedAsSetextAndThoughtSystemUseRichBlocks", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()
		opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
		md := "---\ntitle: Hidden Metadata\n---\n\n# Visible Heading\n\nBody text."
		tt := ui.NewTester(func() {
			app.uiCtxMu.Lock()
			app.uiCtx = ui.Current()
			app.uiCtxMu.Unlock()
			markdown.View(preprocessMarkdownForDisplay(md), opts)
		}, 900, 600)
		tt.Frame()
		if !tt.HasText("Visible Heading") || !tt.HasText("Body text.") {
			t.Fatalf("frontmatter document body missing; texts=%v", tt.Texts())
		}
		if tt.HasText("Hidden Metadata") {
			t.Fatalf("YAML frontmatter leaked as Setext heading; texts=%v", tt.Texts())
		}
		if app.markdownOptsFor(true).Block == nil {
			t.Fatal("markdownOptsFor(true) (RoleSystem) must wire the rich custom Block hook")
		}
		if app.ensureThoughtMdOpts().Block == nil {
			t.Fatal("expanded ThoughtText markdown opts must wire the rich custom Block hook")
		}
		assertZeroReactiveHygiene(t, tt, "frontmatter-rendering")
	})
}

func TestMarkdownSliceCCodeWrapAndWindowedOversizedCode(t *testing.T) {
	// Clamp helpers: unwrapped >4096-byte lines clamp with ellipsis; wrapped lines split <=16384.
	longLine := strings.Repeat("a", 5000)
	clamped := markdownClampCodeDisplayLine(longLine, false)
	if len(clamped) != 1 || len(clamped[0]) > 4096 || !strings.HasSuffix(clamped[0], " …") {
		t.Fatalf("unwrapped clamp = len=%d suffix=%q", len(clamped[0]), clamped[0][len(clamped[0])-4:])
	}
	wrappedLong := strings.Repeat("b", 20000)
	splitWrapped := markdownClampCodeDisplayLine(wrappedLong, true)
	if len(splitWrapped) < 2 {
		t.Fatalf("wrapped >16384-byte line should split into multiple sub-lines, got %d", len(splitWrapped))
	}
	for i, part := range splitWrapped {
		if len(part) > 16384 {
			t.Fatalf("wrapped part %d too long: %d", i, len(part))
		}
	}

	// Oversize detection thresholds.
	if hasOversizedMarkdownCodeBlock("```go\n" + strings.Repeat("x := 1\n", 10) + "```") {
		t.Fatal("small block should not be oversized")
	}
	if !hasOversizedMarkdownCodeBlock("```go\n" + strings.Repeat("x := 1\n", 200) + "```") {
		t.Fatal(">160-line block must be oversized")
	}
	if !hasOversizedMarkdownCodeBlock("```text\n" + strings.Repeat("a", 5000) + "\n```") {
		t.Fatal(">4096-byte line block must be oversized")
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
	m := app.msgs()

	// Small block exposes Soft-Wrap toggle; toggling keeps body visible.
	t.Run("SoftWrapToggle", func(t *testing.T) {
		md := "```go\nfmt.Println(\"hi\")\n```"
		tt := ui.NewTester(func() {
			app.uiCtxMu.Lock()
			app.uiCtx = ui.Current()
			app.uiCtxMu.Unlock()
			markdown.View(preprocessMarkdownForDisplay(md), opts)
		}, 900, 500)
		tt.Frame()
		if !tt.HasText(m.MarkdownCodeWrapShort()) {
			t.Fatalf("expected wrap toggle text %q; texts=%v", m.MarkdownCodeWrapShort(), tt.Texts())
		}
		info, ok := tt.AccessByRole(ui.RoleButton, m.MarkdownCodeToggleWrap())
		if !ok {
			t.Fatalf("expected wrap toggle button %q; texts=%v", m.MarkdownCodeToggleWrap(), tt.Texts())
		}
		tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		tt.Frame()
		if !tt.HasText(`fmt.Println("hi")`) {
			t.Fatalf("wrapped code body missing after toggle; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "soft-wrap-toggle")
	})

	t.Run("WindowedOversizedCodeShowMoreExpandCollapseAndFullCopy", func(t *testing.T) {
		var sb strings.Builder
		sb.WriteString("```go\n")
		for i := 0; i < 300; i++ {
			fmt.Fprintf(&sb, "line %03d := compute%d()\n", i, i)
		}
		sb.WriteString("```")
		md := sb.String()
		tt := ui.NewTester(func() {
			app.uiCtxMu.Lock()
			app.uiCtx = ui.Current()
			app.uiCtxMu.Unlock()
			markdown.View(preprocessMarkdownForDisplay(md), opts)
		}, 1200, 7000)
		tt.Frame()
		if !tt.HasText("line 000 := compute0()") {
			t.Fatalf("expected first visible code line; texts=%v", tt.Texts())
		}
		if tt.HasText("line 299 := compute299()") {
			t.Fatalf("expected initial window to hide line 299; texts=%v", tt.Texts())
		}
		// Show +200 more lines.
		moreLabel := m.MarkdownCodeShowMore(200, 64, 300)
		moreBtn, ok := tt.AccessByRole(ui.RoleButton, moreLabel)
		if !ok {
			t.Fatalf("expected ShowMore button %q; buttons=%v", moreLabel, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: moreBtn.Bounds.X + moreBtn.Bounds.W/2, Y: moreBtn.Bounds.Y + moreBtn.Bounds.H/2})
		tt.Frame()
		if !tt.HasText("line 263 := compute263()") {
			t.Fatalf("expected +200 lines visible after ShowMore; texts=%v", tt.Texts())
		}
		if tt.HasText("line 299 := compute299()") {
			t.Fatalf("expected line 299 still hidden before ExpandAll; texts=%v", tt.Texts())
		}
		// Expand all 300 lines.
		expandLabel := m.MarkdownCodeExpandAll(300)
		expandBtn, ok := tt.AccessByRole(ui.RoleButton, expandLabel)
		if !ok {
			t.Fatalf("expected ExpandAll button %q; buttons=%v", expandLabel, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: expandBtn.Bounds.X + expandBtn.Bounds.W/2, Y: expandBtn.Bounds.Y + expandBtn.Bounds.H/2})
		tt.Frame()
		if !tt.HasText("line 299 := compute299()") {
			t.Fatalf("expected all 300 lines visible after ExpandAll; texts=%v", tt.Texts())
		}
		// Copy button copies complete unmodified code even while windowed.
		copyBtn, ok := tt.AccessByRole(ui.RoleButton, m.MarkdownCodeCopyLabel())
		if !ok {
			t.Fatalf("expected code copy button %q", m.MarkdownCodeCopyLabel())
		}
		tt.ClickAt(ui.Point{X: copyBtn.Bounds.X + copyBtn.Bounds.W/2, Y: copyBtn.Bounds.Y + copyBtn.Bounds.H/2})
		tt.Frame()
		copied := app.readClipboardText()
		if !strings.Contains(copied, "line 000 := compute0()") || !strings.Contains(copied, "line 299 := compute299()") {
			t.Fatalf("windowed code Copy did not copy full block: len=%d", len(copied))
		}
		// Collapse back to initial 64 lines.
		collapseBtn, ok := tt.AccessByRole(ui.RoleButton, m.MarkdownCodeCollapse())
		if !ok {
			t.Fatalf("expected Collapse button %q; buttons=%v", m.MarkdownCodeCollapse(), tt.Texts())
		}
		tt.ClickAt(ui.Point{X: collapseBtn.Bounds.X + collapseBtn.Bounds.W/2, Y: collapseBtn.Bounds.Y + collapseBtn.Bounds.H/2})
		tt.Frame()
		if tt.HasText("line 299 := compute299()") {
			t.Fatalf("expected line 299 hidden after Collapse; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "windowed-oversized-code")
	})
}

func TestMarkdownSliceCWindowedGiantTableAndCellDetection(t *testing.T) {
	// Strict inline markdown detection: no false positives for snake_case, currency, index, comparison.
	for _, plain := range []string{
		"snake_case_value",
		"$100",
		"$50 + $100",
		"arr[0]",
		"a < b",
		"plain 123ms",
	} {
		if tableCellHasInlineMarkdown(plain) {
			t.Errorf("tableCellHasInlineMarkdown(%q) = true, want false", plain)
		}
	}
	for _, mdCell := range []string{
		"`code`",
		"**bold**",
		"*italic*",
		"~~strike~~",
		"__strong__",
		"[label](https://example.com)",
		"[label][ref]",
		"![img](design/a.png)",
		"<br>",
		"<b>bold</b>",
		"a &amp; b",
		`a \(x\) b`,
		"$x_1 + x_2$",
		"www.example.com",
		"dev@example.com",
	} {
		if !tableCellHasInlineMarkdown(mdCell) {
			t.Errorf("tableCellHasInlineMarkdown(%q) = false, want true", mdCell)
		}
	}
	// Backslash parity for escaped table pipes.
	if got := unescapeTableCellPipes(`a \| b`); got != `a | b` {
		t.Errorf(`unescapeTableCellPipes("a \| b") = %q, want "a | b"`, got)
	}
	if got := unescapeTableCellPipes(`a \\| b`); got != `a \\| b` {
		t.Errorf(`unescapeTableCellPipes("a \\| b") = %q, want "a \\| b"`, got)
	}
	if got := unescapeTableCellPipes(`a \\\| b`); got != `a \\| b` {
		t.Errorf(`unescapeTableCellPipes("a \\\| b") = %q, want "a \\| b"`, got)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	opts := app.cloneMarkdownOptsForContainer(app.mdOpts.Theme, true, 680)
	m := app.msgs()

	var sb strings.Builder
	sb.WriteString("| Index | Name | Detail |\n| --- | --- | --- |\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&sb, "| %d | **row-%02d** | value-%02d |\n", i, i, i)
	}
	tt := ui.NewTester(func() {
		app.uiCtxMu.Lock()
		app.uiCtx = ui.Current()
		app.uiCtxMu.Unlock()
		markdown.View(preprocessMarkdownForDisplay(sb.String()), opts)
	}, 1200, 5000)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "row-00") || !strings.Contains(joined, "row-11") {
		t.Fatalf("expected initial 12 rows visible; texts:\n%s", joined)
	}
	if strings.Contains(joined, "row-30") {
		t.Fatalf("expected rows beyond initial 12 hidden; texts:\n%s", joined)
	}
	moreLabel := m.MarkdownTableShowMore(40, 12, 60)
	moreBtn, ok := tt.AccessByRole(ui.RoleButton, moreLabel)
	if !ok {
		t.Fatalf("expected table ShowMore button %q; texts=%v", moreLabel, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: moreBtn.Bounds.X + moreBtn.Bounds.W/2, Y: moreBtn.Bounds.Y + moreBtn.Bounds.H/2})
	tt.Frame()
	joined = strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "row-30") || !strings.Contains(joined, "row-51") {
		t.Fatalf("expected +40 rows visible after ShowMore; texts:\n%s", joined)
	}
	if strings.Contains(joined, "row-55") {
		t.Fatalf("expected remaining 8 rows still hidden until show-all/collapse; texts:\n%s", joined)
	}
	collapseBtn, ok := tt.AccessByRole(ui.RoleButton, m.MarkdownTableCollapse())
	if !ok {
		t.Fatalf("expected table Collapse button %q; texts=%v", m.MarkdownTableCollapse(), tt.Texts())
	}
	tt.ClickAt(ui.Point{X: collapseBtn.Bounds.X + collapseBtn.Bounds.W/2, Y: collapseBtn.Bounds.Y + collapseBtn.Bounds.H/2})
	tt.Frame()
	joined = strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "row-30") || !strings.Contains(joined, "row-11") {
		t.Fatalf("expected collapse back to initial 12 rows; texts:\n%s", joined)
	}
	assertZeroReactiveHygiene(t, tt, "windowed-giant-table")
}
