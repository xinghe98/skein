package gui

import (
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSyncChatMarkdownThemeAcrossAllThemes(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("expected 6 built-in themes, got %d", len(builtins))
	}

	wantHeadingSizes := chatHeadingScale
	wantHeadingTops := [6]float32{24.0 / 15.0, 21.0 / 15.0, 18.0 / 15.0, 15.0 / 15.0, 14.0 / 15.0, 14.0 / 15.0}
	wantHeadingBottoms := [6]float32{8.0 / 15.0, 8.0 / 15.0, 6.0 / 15.0, 6.0 / 15.0, 5.0 / 15.0, 5.0 / 15.0}

	dst := &markdown.Theme{}
	for _, spec := range builtins {
		syncChatMarkdownTheme(dst, spec.UI, spec)

		if dst.FontSize != chatBodyFontSize {
			t.Errorf("%s: FontSize = %v, want %v", spec.Name, dst.FontSize, chatBodyFontSize)
		}
		if math.Abs(float64(dst.LineHeight-chatBodyLineHeight)) > 1e-4 {
			t.Errorf("%s: LineHeight = %v, want %v", spec.Name, dst.LineHeight, chatBodyLineHeight)
		}
		if math.Abs(float64(dst.CodeLineHeight-chatCodeLineHeight)) > 1e-4 {
			t.Errorf("%s: CodeLineHeight = %v, want %v", spec.Name, dst.CodeLineHeight, chatCodeLineHeight)
		}
		if dst.Font != platformChatFont() {
			t.Errorf("%s: Font = %q, want %q", spec.Name, dst.Font, platformChatFont())
		}
		if dst.CodeFont != platformCodeFont() {
			t.Errorf("%s: CodeFont = %q, want %q", spec.Name, dst.CodeFont, platformCodeFont())
		}
		if dst.Text != spec.UI.Text || dst.Muted != spec.UI.TextMuted || dst.Link != spec.UI.Accent {
			t.Errorf("%s: prose colors mismatch: Text=%+v Muted=%+v Link=%+v", spec.Name, dst.Text, dst.Muted, dst.Link)
		}
		if dst.LinkWeight != s.Medium {
			t.Errorf("%s: LinkWeight = %v, want %v", spec.Name, dst.LinkWeight, s.Medium)
		}
		if dst.Strong != spec.UI.Text || dst.StrongWeight != s.Semibold {
			t.Errorf("%s: Strong=%+v StrongWeight=%v, want Text and Semibold (%v)", spec.Name, dst.Strong, dst.StrongWeight, s.Semibold)
		}
		if math.Abs(float64(dst.BlockSpacing-12.0/15.0)) > 1e-4 ||
			math.Abs(float64(dst.ItemSpacing-6.0/15.0)) > 1e-4 ||
			math.Abs(float64(dst.ListIndent-24.0/15.0)) > 1e-4 {
			t.Errorf("%s: spacing mismatch: Block=%v Item=%v Indent=%v", spec.Name, dst.BlockSpacing, dst.ItemSpacing, dst.ListIndent)
		}

		// Atelier Editorial H1-H6 ladder: exact integer DIPs, H2 hairline rule, H6 muted.
		for i := range dst.Headings {
			h := dst.Headings[i]
			if math.Abs(float64(h.Size-wantHeadingSizes[i])) > 1e-4 {
				t.Errorf("%s: Headings[%d].Size = %v, want %v", spec.Name, i, h.Size, wantHeadingSizes[i])
			}
			if h.Weight != s.Semibold {
				t.Errorf("%s: Headings[%d].Weight = %v, want %v", spec.Name, i, h.Weight, s.Semibold)
			}
			wantRule := i == 1
			if h.Rule != wantRule {
				t.Errorf("%s: Headings[%d].Rule = %v, want %v", spec.Name, i, h.Rule, wantRule)
			}
			if math.Abs(float64(h.Top-wantHeadingTops[i])) > 1e-4 || math.Abs(float64(h.Bottom-wantHeadingBottoms[i])) > 1e-4 {
				t.Errorf("%s: Headings[%d] spacing = (%v, %v), want (%v, %v)",
					spec.Name, i, h.Top, h.Bottom, wantHeadingTops[i], wantHeadingBottoms[i])
			}
			wantCol := spec.UI.Text
			if i == 5 {
				wantCol = spec.UI.TextMuted
			}
			if h.Color != wantCol {
				t.Errorf("%s: Headings[%d].Color = %+v, want %+v", spec.Name, i, h.Color, wantCol)
			}
		}

		// Accent-tinted inline code (calibrated ink + soft accent wash)
		wantCodeFg, wantCodeBg := markdownInlineCodeStyle(spec)
		if dst.Code != wantCodeFg || dst.CodeBackground != wantCodeBg {
			t.Errorf("%s: inline code mismatch: Code=%+v Bg=%+v, want %+v / %+v", spec.Name, dst.Code, dst.CodeBackground, wantCodeFg, wantCodeBg)
		}
		if ratio := ContrastRatio(dst.Code, spec.UI.Background); ratio < wcagAAMinContrast {
			t.Errorf("%s: inline code contrast vs Background %.2f:1 < %.1f:1", spec.Name, ratio, wcagAAMinContrast)
		}
		if ratio := ContrastRatio(dst.Code, BlendOver(dst.CodeBackground, spec.UI.Background)); ratio < wcagAAMinContrast {
			t.Errorf("%s: inline code contrast vs wash %.2f:1 < %.1f:1", spec.Name, ratio, wcagAAMinContrast)
		}
		if math.Abs(float64(dst.CodeSize-chatCodeSizeRatio)) > 1e-4 || math.Abs(float64(dst.InlineCodeSize-chatCodeSizeRatio)) > 1e-4 {
			t.Errorf("%s: CodeSize=%v InlineCodeSize=%v, want %v", spec.Name, dst.CodeSize, dst.InlineCodeSize, chatCodeSizeRatio)
		}

		// Blockquotes & Alerts
		if dst.QuoteBar != markdownQuoteBarColor(spec) || dst.QuoteBarWidth != 2 {
			t.Errorf("%s: QuoteBar=%+v Width=%v, want %+v and width 2", spec.Name, dst.QuoteBar, dst.QuoteBarWidth, markdownQuoteBarColor(spec))
		}
		if dst.QuoteText != markdownQuoteTextColor(spec) {
			t.Errorf("%s: QuoteText=%+v, want %+v", spec.Name, dst.QuoteText, markdownQuoteTextColor(spec))
		}
		if ratio := ContrastRatio(dst.QuoteText, BlendOver(markdownQuoteSurface(spec), spec.UI.Background)); ratio < wcagAAMinContrast {
			t.Errorf("%s: QuoteText contrast over quote surface %.2f:1 < %.1f:1", spec.Name, ratio, wcagAAMinContrast)
		}
		for idx := range dst.Alerts {
			wantInk, _, _, _ := markdownAlertColors(spec, idx)
			if dst.Alerts[idx] != wantInk {
				t.Errorf("%s: Alerts[%d] = %+v, want %+v", spec.Name, idx, dst.Alerts[idx], wantInk)
			}
		}

		// Horizontal rule & recessed SidebarBg code well + calibrated syntax palette
		if dst.Rule != markdownRuleColor(spec) {
			t.Errorf("%s: Rule = %+v, want %+v", spec.Name, dst.Rule, markdownRuleColor(spec))
		}
		wantSurface := markdownCodeBlockSurface(spec)
		if dst.CodeBlockBackground != wantSurface || dst.CodeBlockBackground != spec.SidebarBg {
			t.Errorf("%s: CodeBlockBackground = %+v, want recessed SidebarBg %+v", spec.Name, dst.CodeBlockBackground, spec.SidebarBg)
		}
		if dst.CodeBlockBorder != markdownCodeBlockBorderColor(spec) {
			t.Errorf("%s: CodeBlockBorder = %+v, want %+v", spec.Name, dst.CodeBlockBorder, markdownCodeBlockBorderColor(spec))
		}
		if dst.CodeBlockRadius != RadiusLG || math.Abs(float64(dst.CodeBlockPadding-14.0/15.0)) > 1e-4 {
			t.Errorf("%s: CodeBlockRadius=%v Padding=%v, want %v / %v", spec.Name, dst.CodeBlockRadius, dst.CodeBlockPadding, RadiusLG, float32(14.0/15.0))
		}
		if dst.CodeColors == nil {
			t.Fatalf("%s: expected non-nil calibrated CodeColors", spec.Name)
		}
		if dst.CodeColors.Text != spec.UI.Text {
			t.Errorf("%s: CodeColors.Text = %+v, want %+v", spec.Name, dst.CodeColors.Text, spec.UI.Text)
		}
		if dst.CodeColors.Tokens[syntax.TokenComment].Italic {
			t.Errorf("%s: CodeColors TokenComment should remain upright to avoid synthetic CJK oblique aliasing", spec.Name)
		}
		if !dst.CodeColors.Tokens[syntax.TokenHeading].Bold || !dst.CodeColors.Tokens[syntax.TokenStrong].Bold {
			t.Errorf("%s: CodeColors TokenHeading and TokenStrong should be bold", spec.Name)
		}
		if !dst.CodeColors.Tokens[syntax.TokenEmphasis].Italic {
			t.Errorf("%s: CodeColors TokenEmphasis should be italic", spec.Name)
		}

		// Editorial ledger tables (transparent header & stripes, integer 12x8 padding)
		if dst.TableBorder != spec.Tokens.HairlineBorder {
			t.Errorf("%s: TableBorder = %+v, want %+v", spec.Name, dst.TableBorder, spec.Tokens.HairlineBorder)
		}
		if !dst.TableHeader.IsSet() || dst.TableHeader.A != 0 {
			t.Errorf("%s: TableHeader = %+v, want set transparent (A==0)", spec.Name, dst.TableHeader)
		}
		if !dst.TableStripe.IsSet() || dst.TableStripe.A != 0 {
			t.Errorf("%s: TableStripe = %+v, want set transparent (A==0)", spec.Name, dst.TableStripe)
		}
		if math.Abs(float64(dst.TableCellPadding[0]-12.0/15.0)) > 1e-4 || math.Abs(float64(dst.TableCellPadding[1]-8.0/15.0)) > 1e-4 {
			t.Errorf("%s: TableCellPadding = %+v, want [%v, %v]", spec.Name, dst.TableCellPadding, float32(12.0/15.0), float32(8.0/15.0))
		}
		if dst.TableMaxColumn != 24 {
			t.Errorf("%s: TableMaxColumn = %v, want 24", spec.Name, dst.TableMaxColumn)
		}
		if dst.Mark != spec.BadgeWarning.Alpha(0.24) || dst.Checkbox != spec.UI.Accent {
			t.Errorf("%s: Mark=%+v Checkbox=%+v mismatch", spec.Name, dst.Mark, dst.Checkbox)
		}
	}
}

func TestSyncThoughtMarkdownThemeHarmonized(t *testing.T) {
	dst := &markdown.Theme{}
	for _, spec := range BuiltinThemes() {
		syncThoughtMarkdownTheme(dst, spec.UI, spec)
		if dst.FontSize != chatThoughtFontSize {
			t.Errorf("%s: thought FontSize = %v, want %v", spec.Name, dst.FontSize, chatThoughtFontSize)
		}
		if dst.Font != platformChatFont() {
			t.Errorf("%s: thought Font = %q, want %q", spec.Name, dst.Font, platformChatFont())
		}
		if dst.CodeFont != platformCodeFont() {
			t.Errorf("%s: thought CodeFont = %q, want %q", spec.Name, dst.CodeFont, platformCodeFont())
		}
		if math.Abs(float64(dst.LineHeight-chatThoughtLineHeight)) > 1e-4 {
			t.Errorf("%s: thought LineHeight = %v, want %v", spec.Name, dst.LineHeight, chatThoughtLineHeight)
		}
		if math.Abs(float64(dst.CodeLineHeight-chatThoughtCodeLineHeight)) > 1e-4 {
			t.Errorf("%s: thought CodeLineHeight = %v, want %v", spec.Name, dst.CodeLineHeight, chatThoughtCodeLineHeight)
		}
		if math.Abs(float64(dst.CodeSize-chatThoughtCodeSizeRatio)) > 1e-4 || math.Abs(float64(dst.InlineCodeSize-chatThoughtCodeSizeRatio)) > 1e-4 {
			t.Errorf("%s: thought CodeSize=%v InlineCodeSize=%v, want %v", spec.Name, dst.CodeSize, dst.InlineCodeSize, chatThoughtCodeSizeRatio)
		}
		wantCodeFg, wantCodeBg := markdownThoughtInlineCodeStyle(spec)
		if dst.Code != wantCodeFg || dst.CodeBackground != wantCodeBg {
			t.Errorf("%s: thought inline code = (%+v, %+v), want (%+v, %+v)", spec.Name, dst.Code, dst.CodeBackground, wantCodeFg, wantCodeBg)
		}
		if dst.CodeBlockBackground != markdownCodeBlockSurface(spec) {
			t.Errorf("%s: thought CodeBlockBackground = %+v, want %+v", spec.Name, dst.CodeBlockBackground, markdownCodeBlockSurface(spec))
		}
		if dst.CodeBlockBorder != markdownCodeBlockBorderColor(spec) {
			t.Errorf("%s: thought CodeBlockBorder = %+v, want %+v", spec.Name, dst.CodeBlockBorder, markdownCodeBlockBorderColor(spec))
		}
		if dst.CodeColors == nil {
			t.Errorf("%s: thought CodeColors must be non-nil calibrated palette", spec.Name)
		}
		wantQuoteBar := spec.UI.Accent.Alpha(0.35)
		if spec.Dark {
			wantQuoteBar = spec.UI.Accent.Alpha(0.40)
		}
		if dst.QuoteBarWidth != 2 || dst.QuoteBar != wantQuoteBar {
			t.Errorf("%s: thought QuoteBar=%+v Width=%v, want %+v / 2", spec.Name, dst.QuoteBar, dst.QuoteBarWidth, wantQuoteBar)
		}
		if dst.Rule != markdownRuleColor(spec) {
			t.Errorf("%s: thought Rule = %+v, want %+v", spec.Name, dst.Rule, markdownRuleColor(spec))
		}
		if dst.CodeBlockRadius != RadiusLG {
			t.Errorf("%s: thought CodeBlockRadius = %v, want %v", spec.Name, dst.CodeBlockRadius, RadiusLG)
		}
		if math.Abs(float64(dst.BlockSpacing-8.0/14.0)) > 1e-4 || math.Abs(float64(dst.ItemSpacing-4.0/14.0)) > 1e-4 {
			t.Errorf("%s: thought spacing = (%v, %v), want (%v, %v)", spec.Name, dst.BlockSpacing, dst.ItemSpacing, float32(8.0/14.0), float32(4.0/14.0))
		}
		if !dst.TableHeader.IsSet() || dst.TableHeader.A != 0 {
			t.Errorf("%s: thought TableHeader = %+v, want set transparent", spec.Name, dst.TableHeader)
		}
		if math.Abs(float64(dst.TableCellPadding[0]-10.0/14.0)) > 1e-4 || math.Abs(float64(dst.TableCellPadding[1]-6.0/14.0)) > 1e-4 {
			t.Errorf("%s: thought TableCellPadding = %+v, want [%v, %v]", spec.Name, dst.TableCellPadding, float32(10.0/14.0), float32(6.0/14.0))
		}
	}
}

func TestParseCodeBlockFenceTitle(t *testing.T) {
	cases := []struct {
		name     string
		language string
		info     string
		want     string
	}{
		{
			name:     "DoubleQuotedTitle",
			language: "go",
			info:     `go title="internal/router.go"`,
			want:     "internal/router.go",
		},
		{
			name:     "SingleQuotedTitle",
			language: "ts",
			info:     `ts title='src/components/Chat.tsx'`,
			want:     "src/components/Chat.tsx",
		},
		{
			name:     "FilenameAttr",
			language: "go",
			info:     `go filename="cmd/skeind/main.go"`,
			want:     "cmd/skeind/main.go",
		},
		{
			name:     "FileAttr",
			language: "rust",
			info:     `rust file="src/lib.rs"`,
			want:     "src/lib.rs",
		},
		{
			name:     "TitleWithSpacesAndExtraMeta",
			language: "bash",
			info:     `bash highlight=2 title="Build and verify"`,
			want:     "Build and verify",
		},
		{
			name:     "LangColonPathInInfo",
			language: "go:internal/router.go",
			info:     "go:internal/router.go",
			want:     "internal/router.go",
		},
		{
			name:     "LangColonPathWithExtraTokens",
			language: "go:pkg/protocol/types.go",
			info:     "go:pkg/protocol/types.go linenos",
			want:     "pkg/protocol/types.go",
		},
		{
			name:     "ExplicitTitleBeatsLangColon",
			language: "go:ignored.go",
			info:     `go:ignored.go title="preferred.go"`,
			want:     "preferred.go",
		},
		{
			name:     "NoFalseMatchOnPartialKeyName",
			language: "go",
			info:     `go subtitle="ignored" profile="prod"`,
			want:     "go",
		},
		{
			name:     "PlainLanguageFallback",
			language: "  python  ",
			info:     "python",
			want:     "python",
		},
		{
			name:     "UnlabeledFence",
			language: "",
			info:     "",
			want:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseCodeBlockFenceTitle(tc.language, tc.info); got != tc.want {
				t.Fatalf("parseCodeBlockFenceTitle(%q, %q) = %q, want %q", tc.language, tc.info, got, tc.want)
			}
		})
	}
}

func TestHeadlessMarkdownUnifiedCodeRenderingAndThemeSwitching(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	if app.mdOpts.Theme == nil || app.mdOpts.CodeBlock == nil {
		t.Fatalf("expected mdOpts.Theme and mdOpts.CodeBlock initialized on New()")
	}
	if app.thoughtMdOpts.Theme == nil || app.thoughtMdOpts.CodeBlock == nil {
		t.Fatalf("expected thoughtMdOpts.Theme and thoughtMdOpts.CodeBlock initialized on New()")
	}
	if app.mdOpts.Theme.FontSize != chatBodyFontSize {
		t.Fatalf("initial mdOpts.Theme.FontSize = %v, want %v", app.mdOpts.Theme.FontSize, chatBodyFontSize)
	}
	if app.mdOpts.Theme.Font != platformChatFont() {
		t.Fatalf("initial mdOpts.Theme.Font = %q, want %q", app.mdOpts.Theme.Font, platformChatFont())
	}
	if app.mdOpts.Theme.StrongWeight != s.Semibold {
		t.Fatalf("initial mdOpts.Theme.StrongWeight = %v, want %v", app.mdOpts.Theme.StrongWeight, s.Semibold)
	}
	if math.Abs(float64(app.mdOpts.Theme.LineHeight-chatBodyLineHeight)) > 1e-4 {
		t.Fatalf("initial mdOpts.Theme.LineHeight = %v, want %v", app.mdOpts.Theme.LineHeight, chatBodyLineHeight)
	}
	if app.thoughtMdOpts.Theme.FontSize != chatThoughtFontSize {
		t.Fatalf("initial thoughtMdOpts.Theme.FontSize = %v, want %v", app.thoughtMdOpts.Theme.FontSize, chatThoughtFontSize)
	}
	if math.Abs(float64(app.thoughtMdOpts.Theme.LineHeight-chatThoughtLineHeight)) > 1e-4 {
		t.Fatalf("initial thoughtMdOpts.Theme.LineHeight = %v, want %v", app.thoughtMdOpts.Theme.LineHeight, chatThoughtLineHeight)
	}

	sampleMD := strings.Join([]string{
		"# Routing Architecture",
		"",
		"## Request Pipeline",
		"",
		"Updated `HandleRequest` with **strict validation**.",
		"",
		"> Editorial note: keep code trays visually quiet.",
		"",
		"> [!TIP]",
		"> Run `go test -race` before shipping desktop releases.",
		"",
		"> [!WARNING]",
		"> Keep schema contracts aligned across desktop and mobile.",
		"",
		"```go title=\"router.go\"",
		"// 验证路由路径是否有效",
		"func HandleRequest(path string) bool {",
		"    return path != \"\"",
		"}",
		"```",
		"",
		"```",
		"unlabeled snippet line",
		"```",
		"",
		"| Route | Latency | Status |",
		"| :--- | :---: | ---: |",
		"| `/health` | **12ms** | OK |",
		"| /metrics | 48ms | Ready |",
	}, "\n")

	for idx, ic := range markdownAlertSVGs() {
		if ic == nil {
			t.Fatalf("markdownAlertSVGs()[%d] failed to parse SVG", idx)
		}
	}

	th := app.activeThread()
	th.Messages = []*timelineMessage{
		{
			ID:          990,
			Role:        protocol.RoleAssistant,
			Harness:     protocol.HarnessOMP,
			Done:        true,
			ThoughtSec:  "0.9",
			ThoughtOpen: true,
			ThoughtText: "Checking `router.go` layout:\n\n```go:internal/router.go\nvar ready = true\n```",
			Content:     sampleMD,
		},
	}
	app.notifyTimeline()

	tt := ui.NewTester(app.View, 1380, 1080)
	tt.Advance(2 * time.Second)

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"Routing Architecture",
		"Request Pipeline",
		"HandleRequest",
		"strict validation",
		"Editorial note: keep code trays visually quiet.",
		"Tip",
		"go test -race",
		"Warning",
		"Keep schema contracts aligned across desktop and mobile.",
		"router.go",
		"func HandleRequest(path string) bool {",
		"unlabeled snippet line",
		"Route",
		"Latency",
		"Status",
		"/health",
		"12ms",
		"/metrics",
		"Ready",
		"Copy Excel",
		"Export CSV",
		"Expand",
		"internal/router.go",
		"var ready = true",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("rendered markdown missing %q; full text:\n%s", want, joined)
		}
	}

	// Switch across all 6 built-in themes and verify live theme sync + zero reactive issues.
	for i := range app.themes {
		app.themeIdx = i
		app.notifyTheme()
		tt.Frame()

		spec := app.currentTheme()
		wantCodeBg := markdownCodeBlockSurface(spec)
		if app.mdOpts.Theme.Text != spec.UI.Text {
			t.Fatalf("theme %q: mdOpts.Theme.Text = %+v, want %+v", spec.Name, app.mdOpts.Theme.Text, spec.UI.Text)
		}
		if app.mdOpts.Theme.CodeBlockBackground != wantCodeBg {
			t.Fatalf("theme %q: mdOpts.Theme.CodeBlockBackground = %+v, want %+v", spec.Name, app.mdOpts.Theme.CodeBlockBackground, wantCodeBg)
		}
		if app.thoughtMdOpts.Theme.CodeBlockBackground != wantCodeBg {
			t.Fatalf("theme %q: thoughtMdOpts.Theme.CodeBlockBackground = %+v, want %+v", spec.Name, app.thoughtMdOpts.Theme.CodeBlockBackground, wantCodeBg)
		}
		if app.mdOpts.Theme.CodeColors == nil || app.thoughtMdOpts.Theme.CodeColors == nil {
			t.Fatalf("theme %q: expected calibrated non-nil CodeColors", spec.Name)
		}
	}

	assertZeroReactiveHygiene(t, tt, "skein-markdown-render-and-theme-switch")
}

func TestPlatformChatFontSeparationAndVimEditorDefaults(t *testing.T) {
	chatFont := strings.TrimSpace(platformChatFont())
	if chatFont == "" {
		t.Fatal("platformChatFont() must be non-empty")
	}
	wantPrimary := GeneratedMetrics().Typography.UIFontFamily
	if primaryFontFamily(chatFont) != wantPrimary {
		t.Fatalf("platformChatFont() = %q, must unify Latin/digits on bundled %q", chatFont, wantPrimary)
	}
	if primaryFontFamily(platformDefaultUIFont()) != wantPrimary {
		t.Fatalf("platformDefaultUIFont() = %q, must keep chrome on %q", platformDefaultUIFont(), wantPrimary)
	}
	codeFont := strings.TrimSpace(platformCodeFont())
	if codeFont == "" {
		t.Fatal("platformCodeFont() must be non-empty")
	}
	if !strings.Contains(codeFont, "Noto Sans SC") {
		t.Fatalf("platformCodeFont() = %q, must include 2D CJK fallback Noto Sans SC", codeFont)
	}
	if runtime.GOOS == "windows" {
		if !strings.Contains(chatFont, "Noto Sans SC") {
			t.Fatalf("Windows platformChatFont() = %q, must include Noto Sans SC", chatFont)
		}
		if !strings.Contains(codeFont, "Cascadia Mono") {
			t.Fatalf("Windows platformCodeFont() = %q, must prefer Cascadia Mono", codeFont)
		}
	}

	wantFont := editor.Font{Family: platformChatFont(), Size: chatBodyFontSize}
	for _, readOnly := range []bool{false, true} {
		ctrl := newVimEditorController(nil, "hello world", readOnly)
		if ctrl.state.Font != wantFont {
			t.Errorf("newVimEditorController(readOnly=%v).state.Font = %+v, want %+v", readOnly, ctrl.state.Font, wantFont)
		}
		if math.Abs(float64(ctrl.state.LineHeight-chatComposerLineHeight)) > 1e-4 {
			t.Errorf("newVimEditorController(readOnly=%v).state.LineHeight = %v, want %v", readOnly, ctrl.state.LineHeight, chatComposerLineHeight)
		}
	}

	// Verify sync helpers restore native chat font + line height across standard, Vim, and timeline visual builds.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	spec := app.currentTheme()

	for _, vimOn := range []bool{false, true} {
		app.vimEnabled = vimOn
		ctrl := newVimEditorController(app, "draft", false)
		ctrl.state.Font = editor.Font{}
		ctrl.state.LineHeight = 0
		ctrl.syncBeforeComposerBuild(spec, "placeholder", "Composer")
		if ctrl.state.Font != wantFont {
			t.Errorf("syncBeforeComposerBuild(vimEnabled=%v) Font = %+v, want %+v", vimOn, ctrl.state.Font, wantFont)
		}
		if math.Abs(float64(ctrl.state.LineHeight-chatComposerLineHeight)) > 1e-4 {
			t.Errorf("syncBeforeComposerBuild(vimEnabled=%v) LineHeight = %v, want %v", vimOn, ctrl.state.LineHeight, chatComposerLineHeight)
		}
	}

	visCtrl := newVimEditorController(app, "message", true)
	visCtrl.state.Font = editor.Font{}
	visCtrl.state.LineHeight = 0
	visCtrl.syncBeforeTimelineVisualBuild(spec, "message", "Message")
	if visCtrl.state.Font != wantFont {
		t.Errorf("syncBeforeTimelineVisualBuild Font = %+v, want %+v", visCtrl.state.Font, wantFont)
	}
	if math.Abs(float64(visCtrl.state.LineHeight-chatComposerLineHeight)) > 1e-4 {
		t.Errorf("syncBeforeTimelineVisualBuild LineHeight = %v, want %v", visCtrl.state.LineHeight, chatComposerLineHeight)
	}
}

func TestUnifiedCodeBlockLocalizedCopyAndUnclosedEOFFence(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()

	th := app.activeThread()
	th.Messages = []*timelineMessage{
		{
			ID:      995,
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			// Unclosed fence at EOF in a finished message (e.g. truncated at max tokens).
			Content: "Truncated snippet:\n\n```go\nfmt.Println(\"hello\")\n",
		},
	}
	app.notifyTimeline()

	tt := ui.NewTester(app.View, 1380, 900)
	tt.Advance(2 * time.Second)

	copyBtnLabel := app.msgs().MarkdownCodeCopyLabel()
	copyBtnText := app.msgs().MarkdownCodeCopy()
	copiedBtnText := app.msgs().MarkdownCodeCopied()

	if !tt.HasText(copyBtnText) {
		t.Fatalf("expected localized zh-CN copy button %q; texts=%v", copyBtnText, tt.Texts())
	}
	info, ok := tt.AccessByRole(ui.RoleButton, copyBtnLabel)
	if !ok {
		t.Fatalf("expected code copy button with localized label %q; texts=%v", copyBtnLabel, tt.Texts())
	}
	if info.Disabled {
		t.Fatal("copy button on non-empty unclosed EOF fence in finished message must NOT be permanently disabled")
	}

	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tt.Frame()

	if got := app.readClipboardText(); !strings.Contains(got, `fmt.Println("hello")`) {
		t.Fatalf("clipboard after clicking Copy = %q, want fmt.Println(\"hello\")", got)
	}
	if !tt.HasText(copiedBtnText) {
		t.Fatalf("expected localized copied feedback %q after click; texts=%v", copiedBtnText, tt.Texts())
	}
	assertZeroReactiveHygiene(t, tt, "unified-codeblock-unclosed-fence-copy")
}
