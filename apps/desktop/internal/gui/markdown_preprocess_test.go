package gui

import (
	"strings"
	"testing"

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
			{"build-test", headingBlocks[1]},   // Skein collapsed slug
			{"build--test", headingBlocks[1]},  // MyGo raw GitHub slug
			{"summary", headingBlocks[2]},      // 1st duplicate
			{"summary-1", headingBlocks[3]},    // 2nd duplicate
			{"系统架构", headingBlocks[4]},         // raw CJK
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
