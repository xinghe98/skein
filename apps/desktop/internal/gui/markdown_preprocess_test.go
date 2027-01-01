package gui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/syntax"
)

func TestPreprocessMarkdownForDisplay(t *testing.T) {
	t.Run("EscapesUppercaseGenericTagsWithoutBreakingHTMLFormatting", func(t *testing.T) {
		in := "Use Vec<S>, Option<B>, Iterator<I>, Result<U>, func Foo<B>(v B), and standalone <S> param.\n\nKeep <b>bold</b>, <i>italic</i>, <s>struck</s>, <u>under</u>, and <B>CAPS</B> working.\n\nCode span `Vec<S>` stays raw."
		got := preprocessMarkdownForDisplay(in)

		for _, want := range []string{
			`Vec\<S>`,
			`Option\<B>`,
			`Iterator\<I>`,
			`Result\<U>`,
			`func Foo\<B>(v B)`,
			`standalone \<S> param`,
			`<b>bold</b>`,
			`<i>italic</i>`,
			`<s>struck</s>`,
			`<u>under</u>`,
			`<B>CAPS</B>`,
			"`Vec<S>`",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("preprocessed output missing %q;\ngot:\n%s", want, got)
			}
		}

		// Verify MyGo parses Vec\<S> as literal text "Vec<S>" rather than HTML tag.
		doc := parser.Parse(got)
		firstPara := parser.PlainText(doc.Inlines(1))
		for _, want := range []string{"Vec<S>", "Option<B>", "Iterator<I>", "Result<U>", "func Foo<B>(v B)", "standalone <S> param"} {
			if !strings.Contains(firstPara, want) {
				t.Errorf("parsed plain text missing %q; got %q", want, firstPara)
			}
		}
	})

	t.Run("EscapesInnerSingleTildeInDoubleTildeStrikethrough", func(t *testing.T) {
		in := "Price: ~~cost ~50 to ~60 dollars~~ and ~~code `~50` inside~~ and ~50 outside."
		got := preprocessMarkdownForDisplay(in)

		if !strings.Contains(got, `~~cost \~50 to \~60 dollars~~`) {
			t.Errorf("expected inner single tildes escaped; got %q", got)
		}
		if !strings.Contains(got, "~~code `~50` inside~~") {
			t.Errorf("code span tilde inside strikethrough must not be escaped; got %q", got)
		}
		if !strings.HasSuffix(got, "and ~50 outside.") {
			t.Errorf("standalone single tilde outside strikethrough must stay unchanged; got %q", got)
		}

		// Verify MyGo parses a real Strikethrough node containing "cost ~50 to ~60 dollars".
		doc := parser.Parse(got)
		inlines := doc.Inlines(1)
		foundStrike := false
		for k := range inlines {
			if inlines[k].Kind == parser.Strikethrough {
				txt := parser.PlainText(inlines[k+1 : inlines[k].Next])
				if txt == "cost ~50 to ~60 dollars" {
					foundStrike = true
				}
			}
		}
		if !foundStrike {
			t.Fatalf("expected MyGo Strikethrough node with 'cost ~50 to ~60 dollars'; inlines=%+v", inlines)
		}
	})

	t.Run("RewritesLangColonPathAndPowerShellFences", func(t *testing.T) {
		in := strings.Join([]string{
			"```go:internal/router.go",
			"Vec<S> := ~~cost ~50~~",
			"```",
			"",
			"```go:ignored.go title=\"preferred.go\"",
			"var x = 1",
			"```",
			"",
			"```pwsh",
			"Write-Host 'hi'",
			"```",
			"",
			"```powershell title=\"scripts/check.ps1\"",
			"Get-ChildItem",
			"```",
			"",
			"```ps1:scripts/build.ps1",
			"$ErrorActionPreference = 'Stop'",
			"```",
			"",
			"````carousel",
			"![Slide](design/a.png)",
			"````",
		}, "\n")

		got := preprocessMarkdownForDisplay(in)
		if !strings.Contains(got, "Vec<S> := ~~cost ~50~~") {
			t.Fatalf("code block body must NOT be preprocessed; got:\n%s", got)
		}
		if !strings.Contains(got, "````carousel\n") {
			t.Fatalf("carousel fence must stay untouched; got:\n%s", got)
		}

		doc := parser.Parse(got)
		type codeExpect struct {
			lang  string
			title string
		}
		wantCodes := []codeExpect{
			{lang: "go", title: "internal/router.go"},
			{lang: "go", title: "preferred.go"},
			{lang: "bash", title: "pwsh"},
			{lang: "bash", title: "scripts/check.ps1"},
			{lang: "bash", title: "scripts/build.ps1"},
			{lang: "carousel", title: "carousel"},
		}
		var gotCodes []codeExpect
		for i := 1; i < doc.Len(); i++ {
			b := doc.Block(i)
			if b.Kind == parser.CodeBlock {
				gotCodes = append(gotCodes, codeExpect{
					lang:  b.Language(),
					title: parseCodeBlockFenceTitle(b.Language(), b.Info()),
				})
			}
		}
		if len(gotCodes) != len(wantCodes) {
			t.Fatalf("code blocks = %+v, want %+v", gotCodes, wantCodes)
		}
		for i, want := range wantCodes {
			if gotCodes[i] != want {
				t.Errorf("code block[%d] = %+v, want %+v", i, gotCodes[i], want)
			}
			if want.lang != "carousel" && syntax.LanguageNamed(gotCodes[i].lang) == nil {
				t.Errorf("code block[%d] lang %q has no MyGo syntax tokenizer", i, gotCodes[i].lang)
			}
		}
	})

	t.Run("NormalizesWindowsAndUNCPathsInLinkDestinations", func(t *testing.T) {
		in := strings.Join([]string{
			`Image: ![Shot](C:\Users\alice\.gemini\brain\shot_1.png "My \"Title\"")`,
			`Angle: ![Space](<C:\Users\alice\.gemini\my shot_2.png>)`,
			`UNC: [Share](\\fileserver\share\.hidden\file_name.md)`,
			`Code: ` + "`" + `[x](C:\Users\alice\.gemini\raw.png)` + "`",
			`Ref: [brain-pic]`,
			``,
			`[brain-pic]: C:\Users\alice\.gemini\brain\ref_pic.png`,
		}, "\n")

		got := preprocessMarkdownForDisplay(in)
		if !strings.Contains(got, `![Shot](C:/Users/alice/.gemini/brain/shot_1.png "My \"Title\"")`) {
			t.Errorf("Windows destination not normalized or title corrupted:\n%s", got)
		}
		if !strings.Contains(got, `![Space](<C:/Users/alice/.gemini/my shot_2.png>)`) {
			t.Errorf("Angle Windows destination not normalized:\n%s", got)
		}
		if !strings.Contains(got, `[Share](//fileserver/share/.hidden/file_name.md)`) {
			t.Errorf("UNC destination not normalized:\n%s", got)
		}
		if !strings.Contains(got, "`[x](C:\\Users\\alice\\.gemini\\raw.png)`") {
			t.Errorf("inline code span must not be mutated:\n%s", got)
		}

		// Verify MyGo parses exact intact paths (no lost backslashes on \. or \_).
		doc := parser.Parse(got)
		var dests []string
		for i := 1; i < doc.Len(); i++ {
			for _, inl := range doc.Inlines(i) {
				if inl.Kind == parser.Image || inl.Kind == parser.Link {
					dests = append(dests, inl.Dest)
				}
			}
		}
		wantDests := []string{
			"C:/Users/alice/.gemini/brain/shot_1.png",
			"C:/Users/alice/.gemini/my shot_2.png",
			"//fileserver/share/.hidden/file_name.md",
			"C:/Users/alice/.gemini/brain/ref_pic.png",
		}
		if len(dests) != len(wantDests) {
			t.Fatalf("parsed dests = %q, want %q", dests, wantDests)
		}
		for i := range wantDests {
			if dests[i] != wantDests[i] {
				t.Errorf("dest[%d] = %q, want %q", i, dests[i], wantDests[i])
			}
		}
	})

	t.Run("IdempotentAndFastPath", func(t *testing.T) {
		samples := []string{
			"Plain prose with zero special markdown characters.",
			"Vec<S> and ~~cost ~50~~ and ![a](C:\\Users\\a\\.gemini\\b_1.png)\n\n```go:a/b.go\ncode\n```\n\n```pwsh\nls\n```",
		}
		for _, sample := range samples {
			once := preprocessMarkdownForDisplay(sample)
			twice := preprocessMarkdownForDisplay(once)
			if once != twice {
				t.Errorf("preprocessMarkdownForDisplay not idempotent:\nonce:  %q\ntwice: %q", once, twice)
			}
		}
	})
}

func TestDollarMathExtensionAndAnchorSlugMatcher(t *testing.T) {
	t.Run("ExtDollarMathPreservesUnderscoresAndCurrency", func(t *testing.T) {
		d := parser.New(parser.Default | parser.ExtDollarMath)
		d.Set("Inline $x_1 + x_2 * y_3$ and currency $5 and $10.")
		inlines := d.Inlines(1)
		foundMath := false
		for _, n := range inlines {
			if n.Kind == parser.Emphasis {
				t.Fatalf("ExtDollarMath must not turn underscores inside $x_1 + x_2$ into Emphasis: %+v", inlines)
			}
			if n.Kind == parser.Math && n.Text == "x_1 + x_2 * y_3" {
				foundMath = true
			}
		}
		if !foundMath {
			t.Fatalf("expected inline parser.Math node for x_1 + x_2 * y_3; inlines=%+v", inlines)
		}
	})

	t.Run("MatchMarkdownAnchorBlockHandlesSkeinMyGoDuplicatesSetextAndCJK", func(t *testing.T) {
		src := strings.Join([]string{
			"Overview",
			"========",
			"",
			"## Build & Test",
			"",
			"## Summary",
			"",
			"## Summary",
			"",
			"## 系统架构",
		}, "\n")
		d := parser.Parse(src)

		var headingBlocks []int
		for i := 1; i < d.Len(); i++ {
			if d.Block(i).Kind == parser.Heading {
				headingBlocks = append(headingBlocks, i)
			}
		}
		if len(headingBlocks) != 5 {
			t.Fatalf("expected 5 heading blocks, got %d", len(headingBlocks))
		}

		cases := []struct {
			anchor string
			want   int
		}{
			{"overview", headingBlocks[0]},
			{"#overview", headingBlocks[0]},
			{"build-test", headingBlocks[1]},                           // Skein collapsed slug
			{"build--test", headingBlocks[1]},                          // MyGo raw GitHub slug
			{"summary", headingBlocks[2]},                              // 1st duplicate
			{"summary-1", headingBlocks[3]},                            // 2nd duplicate
			{"系统架构", headingBlocks[4]},                                 // raw CJK
			{"%E7%B3%BB%E7%BB%9F%E6%9E%B6%E6%9E%84", headingBlocks[4]}, // percent-encoded CJK
			{"does-not-exist", -1},
		}
		for _, tc := range cases {
			if got := matchMarkdownAnchorBlock(d, tc.anchor); got != tc.want {
				t.Errorf("matchMarkdownAnchorBlock(%q) = %d, want %d", tc.anchor, got, tc.want)
			}
		}
	})
}

func TestPreprocessMarkdownSliceCRegressions(t *testing.T) {
	t.Run("FlushesParaOnBlockBoundaries", func(t *testing.T) {
		in := strings.Join([]string{
			"- item one <B>",
			"- item two </B>",
			"",
			"| a <B> |",
			"| b </B> |",
			"",
			"> quote <B>",
			"",
			"<S> standalone",
		}, "\n")
		got := preprocessMarkdownForDisplay(in)
		if gotCount := strings.Count(got, `\<B>`); gotCount != 3 {
			t.Fatalf("expected 3 independently flushed unmatched <B> escapes (list item, table row, quote), got %d:\n%s", gotCount, got)
		}
		if !strings.Contains(got, `\<S> standalone`) {
			t.Fatalf("expected <S> escaped after block boundary flush:\n%s", got)
		}
	})

	t.Run("LinearScanBudgetUnmatchedTokens", func(t *testing.T) {
		in := strings.Repeat("unmatched ` backtick ~~ open <B and a ~50 span ", 1200)
		start := time.Now()
		got := preprocessMarkdownForDisplay(in)
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Fatalf("preprocess of unmatched tokens took %v; expected linear O(N) scan budget", elapsed)
		}
		if got == "" {
			t.Fatal("expected non-empty preprocessed output")
		}
	})

	t.Run("BlockquoteNestedIndentedCodeAndRefDefs", func(t *testing.T) {
		in := strings.Join([]string{
			">     ```go",
			">     Vec<S> := ~~cost ~50~~",
			">     ```",
			"",
			"> [cfg]: apps\\desktop\\a.toml",
		}, "\n")
		got := preprocessMarkdownForDisplay(in)
		if !strings.Contains(got, ">     ```go") || !strings.Contains(got, ">     Vec<S> := ~~cost ~50~~") {
			t.Fatalf("blockquote-nested 4-space indented code must stay verbatim:\n%s", got)
		}
		if !strings.Contains(got, "> [cfg]: apps/desktop/a.toml") {
			t.Fatalf("blockquote-nested relative backslash link ref def not normalized:\n%s", got)
		}
	})

	t.Run("WindowsDriveFencesAndAliases", func(t *testing.T) {
		in := strings.Join([]string{
			"```C:\\Users\\alice\\config.json",
			"{}",
			"```",
			"",
			"```D:/notes/out.txt",
			"hello",
			"```",
			"",
			"```zsh",
			"echo hi",
			"```",
			"",
			"```cjs",
			"module.exports = 1",
			"```",
			"",
			"```jsonc",
			`{"a": 1}`,
			"```",
			"",
			"```bat",
			"dir",
			"```",
			"",
			"```conf",
			"k=v",
			"```",
		}, "\n")
		got := preprocessMarkdownForDisplay(in)
		doc := parser.Parse(got)
		type codeExpect struct {
			lang  string
			title string
		}
		want := []codeExpect{
			{lang: "json", title: `C:\Users\alice\config.json`},
			{lang: "text", title: "D:/notes/out.txt"},
			{lang: "bash", title: "zsh"},
			{lang: "js", title: "cjs"},
			{lang: "json", title: "jsonc"},
			{lang: "bash", title: "bat"},
			{lang: "toml", title: "conf"},
		}
		var gotCodes []codeExpect
		for i := 1; i < doc.Len(); i++ {
			b := doc.Block(i)
			if b.Kind == parser.CodeBlock {
				gotCodes = append(gotCodes, codeExpect{
					lang:  b.Language(),
					title: parseCodeBlockFenceTitle(b.Language(), b.Info()),
				})
			}
		}
		if len(gotCodes) != len(want) {
			t.Fatalf("code blocks = %+v, want %+v", gotCodes, want)
		}
		for i := range want {
			if gotCodes[i] != want[i] {
				t.Errorf("code block[%d] = %+v, want %+v", i, gotCodes[i], want[i])
			}
			if want[i].lang != "text" && syntax.LanguageNamed(gotCodes[i].lang) == nil {
				t.Errorf("code block[%d] lang %q has no MyGo syntax tokenizer", i, gotCodes[i].lang)
			}
		}
	})

	t.Run("BracketMathAndDollarFalsePositives", func(t *testing.T) {
		in := strings.Join([]string{
			`\[INFO] Server started`,
			"",
			"Follow-up line stays visible.",
			"",
			"Shell vars $HOME/$USER, $PATH, ${VAR}, and costs $50 + $100.",
			"",
			"Inline math $x_i + x_2$ and $\\alpha + \\beta$ works.",
		}, "\n")
		got := preprocessMarkdownForDisplay(in)
		doc := parser.New(parser.Default | parser.ExtDollarMath)
		doc.Set(got)
		var paraTexts []string
		mathCount := 0
		for i := 1; i < doc.Len(); i++ {
			b := doc.Block(i)
			if b.Kind == parser.Paragraph {
				paraTexts = append(paraTexts, parser.PlainText(doc.Inlines(i)))
			}
			for _, inl := range doc.Inlines(i) {
				if inl.Kind == parser.Math {
					mathCount++
				}
			}
		}
		joined := strings.Join(paraTexts, "\n")
		for _, want := range []string{
			"[INFO] Server started",
			"Follow-up line stays visible.",
			"$HOME/$USER",
			"$PATH",
			"${VAR}",
			"$50 + $100",
		} {
			if !strings.Contains(joined, want) {
				t.Fatalf("preprocessed/parsed prose missing literal %q; joined=%q\ngot:\n%s", want, joined, got)
			}
		}
		if mathCount < 2 {
			t.Fatalf("expected genuine $x_i + x_2$ and $\\alpha + \\beta$ math spans preserved, got %d math nodes", mathCount)
		}
	})

	t.Run("LowercaseGenericsAndHTMLTags", func(t *testing.T) {
		in := "Types Vec<u>, Option<s>, Node<sub>, Diff<del>, comparison a<b and c>d, x<a && y>z.\n\nKeep H<sub>2</sub>O, <b>bold</b>, <code>x</code>, and <br>."
		got := preprocessMarkdownForDisplay(in)
		for _, want := range []string{`Vec\<u>`, `Option\<s>`, `Node\<sub>`, `Diff\<del>`, `a\<b and c>d`, `x\<a && y>z`} {
			if !strings.Contains(got, want) {
				t.Errorf("preprocessed output missing %q;\ngot:\n%s", want, got)
			}
		}
		for _, keep := range []string{"H<sub>2</sub>O", "<b>bold</b>", "<code>x</code>", "<br>"} {
			if !strings.Contains(got, keep) {
				t.Errorf("real formatting HTML %q was altered;\ngot:\n%s", keep, got)
			}
		}
		doc := parser.Parse(got)
		firstPara := parser.PlainText(doc.Inlines(1))
		for _, want := range []string{"Vec<u>", "Option<s>", "Node<sub>", "Diff<del>", "a<b and c>d", "x<a && y>z"} {
			if !strings.Contains(firstPara, want) {
				t.Errorf("parsed first paragraph missing %q; got %q", want, firstPara)
			}
		}
	})

	t.Run("MultiBlockDetailsWithBlankLines", func(t *testing.T) {
		in := "<details>\n<summary>More</summary>\n\nLine one **bold**.\n\nLine two.\n</details>\n\nAfter."
		got := preprocessMarkdownForDisplay(in)
		if !strings.Contains(got, preprocessDetailsBlankSentinel) {
			t.Fatalf("expected blank-line sentinel inside multi-block <details>:\n%s", got)
		}
		doc := parser.Parse(got)
		sawClosedDetailsHTML := false
		for i := 1; i < doc.Len(); i++ {
			b := doc.Block(i)
			if b.Kind == parser.HTMLBlock && b.Start >= 0 && b.End > b.Start {
				src := doc.Source()[b.Start:b.End]
				if strings.Contains(src, "<details") && strings.Contains(src, "</details>") {
					sawClosedDetailsHTML = true
				}
			}
		}
		if !sawClosedDetailsHTML {
			t.Fatalf("expected MyGo to parse a single complete <details> HTML block after sentinel rewriting:\n%s", got)
		}
		parsed, ok := parseHTMLDetailsBlock(strings.TrimSpace(got))
		if !ok || !parsed.complete || parsed.summary != "More" {
			t.Fatalf("parseHTMLDetailsBlock = (%+v, %v)", parsed, ok)
		}
		if strings.Contains(parsed.body, preprocessDetailsBlankSentinel) {
			t.Fatalf("sentinel leaked into details body: %q", parsed.body)
		}
		if !strings.Contains(parsed.body, "Line one **bold**.") || !strings.Contains(parsed.body, "Line two.") {
			t.Fatalf("multi-block details body truncated: %q", parsed.body)
		}
	})

	t.Run("GFMAlertsSameLineAndInsideLists", func(t *testing.T) {
		in := strings.Join([]string{
			"> [!NOTE] Same-line note text",
			"",
			"- > [!TIP] Same-line tip text",
		}, "\n")
		got := preprocessMarkdownForDisplay(in)
		if !strings.Contains(got, "> [!NOTE]\n> Same-line note text") {
			t.Fatalf("same-line GFM alert not normalized:\n%s", got)
		}
		if !strings.Contains(got, "- > [!TIP]\n  > Same-line tip text") {
			t.Fatalf("list-nested same-line GFM alert not normalized:\n%s", got)
		}
		doc := parser.Parse(got)
		sawAlert := false
		for i := 1; i < doc.Len(); i++ {
			if b := doc.Block(i); b.Kind == parser.Quote && b.Alert == parser.AlertNote {
				sawAlert = true
			}
		}
		if !sawAlert {
			t.Fatalf("expected MyGo to recognize normalized NOTE alert:\n%s", got)
		}
	})

	t.Run("RelativeBackslashLinkPathsAndCJKGlobGuard", func(t *testing.T) {
		in := "See [cfg](apps\\desktop\\foo_bar.go) and [cfg2](.\\config\\_default.toml) plus src/**，**核心** and `**/*.go` and **/*.go."
		got := preprocessMarkdownForDisplay(in)
		if !strings.Contains(got, "[cfg](apps/desktop/foo_bar.go)") || !strings.Contains(got, "[cfg2](./config/_default.toml)") {
			t.Fatalf("relative backslash link destinations not normalized:\n%s", got)
		}
		if !strings.Contains(got, `src/\*\*，**核心**`) {
			t.Fatalf("CJK glob ** before punctuation not escaped while keeping **核心** bold:\n%s", got)
		}
		if !strings.Contains(got, `\*\*/\*.go`) {
			t.Fatalf("**/*.go glob not escaped:\n%s", got)
		}
		if !strings.Contains(got, "`**/*.go`") {
			t.Fatalf("inline code glob must stay raw:\n%s", got)
		}
	})
}
