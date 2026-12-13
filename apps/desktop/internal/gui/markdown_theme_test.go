package gui

import (
	"math"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSyncChatMarkdownThemeAcrossAllThemes(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("expected 6 built-in themes, got %d", len(builtins))
	}

	wantHeadingSizes := chatHeadingScale
	wantHeadingTops := [6]float32{1.35, 1.28, 1.18, 1.05, 1.00, 1.00}
	wantHeadingBottoms := [6]float32{0.48, 0.46, 0.42, 0.38, 0.36, 0.36}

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
		if dst.CodeFont != "" {
			t.Errorf("%s: CodeFont = %q, want empty so MyGo default monospace applies", spec.Name, dst.CodeFont)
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
		if math.Abs(float64(dst.BlockSpacing-0.72)) > 1e-4 ||
			math.Abs(float64(dst.ItemSpacing-0.28)) > 1e-4 ||
			math.Abs(float64(dst.ListIndent-1.45)) > 1e-4 {
			t.Errorf("%s: spacing mismatch: Block=%v Item=%v Indent=%v", spec.Name, dst.BlockSpacing, dst.ItemSpacing, dst.ListIndent)
		}

		// Chat-proportional H1-H6 ladder: semibold, no bottom rules, H6 muted.
		for i := range dst.Headings {
			h := dst.Headings[i]
			if math.Abs(float64(h.Size-wantHeadingSizes[i])) > 1e-4 {
				t.Errorf("%s: Headings[%d].Size = %v, want %v", spec.Name, i, h.Size, wantHeadingSizes[i])
			}
			if h.Weight != s.Semibold {
				t.Errorf("%s: Headings[%d].Weight = %v, want %v", spec.Name, i, h.Weight, s.Semibold)
			}
			if h.Rule {
				t.Errorf("%s: Headings[%d].Rule = true, want false", spec.Name, i)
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

		// Inline code
		if dst.Code != spec.UI.Text || dst.CodeBackground != spec.UI.Text.Alpha(0.09) {
			t.Errorf("%s: inline code mismatch: Code=%+v Bg=%+v", spec.Name, dst.Code, dst.CodeBackground)
		}
		if math.Abs(float64(dst.CodeSize-chatCodeSizeRatio)) > 1e-4 || math.Abs(float64(dst.InlineCodeSize-chatCodeSizeRatio)) > 1e-4 {
			t.Errorf("%s: CodeSize=%v InlineCodeSize=%v, want %v", spec.Name, dst.CodeSize, dst.InlineCodeSize, chatCodeSizeRatio)
		}

		// Blockquotes & Alerts
		if dst.QuoteBar != spec.UI.Text.Alpha(0.32) || dst.QuoteBarWidth != 2 {
			t.Errorf("%s: QuoteBar=%+v Width=%v, want Text@0.32 and width 2", spec.Name, dst.QuoteBar, dst.QuoteBarWidth)
		}
		if ratio := ContrastRatio(dst.QuoteText, spec.UI.Background); ratio < wcagAAMinContrast {
			t.Errorf("%s: QuoteText contrast %.2f:1 < %.1f:1", spec.Name, ratio, wcagAAMinContrast)
		}
		wantAlerts := [5]markdown.Color{
			spec.Tokens.StatusPlan,
			spec.BadgeSuccess,
			spec.UI.Accent,
			spec.BadgeWarning,
			spec.BadgeDeletion,
		}
		if dst.Alerts != wantAlerts {
			t.Errorf("%s: Alerts = %+v, want %+v", spec.Name, dst.Alerts, wantAlerts)
		}

		// Horizontal rule & code block frame
		wantRule := spec.Tokens.HairlineBorder
		wantCB := spec.Tokens.HairlineBorder
		if spec.Dark {
			wantRule = spec.UI.TextMuted.Alpha(0.30)
			wantCB = spec.Tokens.HairlineBorder.Alpha(0.55)
		}
		if dst.Rule != wantRule {
			t.Errorf("%s: Rule = %+v, want %+v", spec.Name, dst.Rule, wantRule)
		}
		if dst.CodeBlockBackground != spec.Tokens.TrayBg {
			t.Errorf("%s: CodeBlockBackground = %+v, want %+v", spec.Name, dst.CodeBlockBackground, spec.Tokens.TrayBg)
		}
		if dst.CodeBlockBorder != wantCB {
			t.Errorf("%s: CodeBlockBorder = %+v, want %+v", spec.Name, dst.CodeBlockBorder, wantCB)
		}
		if dst.CodeBlockRadius != RadiusLG || math.Abs(float64(dst.CodeBlockPadding-0.85)) > 1e-4 {
			t.Errorf("%s: CodeBlockRadius=%v Padding=%v, want %v / 0.85", spec.Name, dst.CodeBlockRadius, dst.CodeBlockPadding, RadiusLG)
		}
		if dst.CodeColors != nil {
			t.Errorf("%s: expected CodeColors == nil (MyGo default theme-aware palette)", spec.Name)
		}

		// Clean editorial tables (transparent header & stripes, generous padding)
		if dst.TableBorder != spec.Tokens.HairlineBorder {
			t.Errorf("%s: TableBorder = %+v, want %+v", spec.Name, dst.TableBorder, spec.Tokens.HairlineBorder)
		}
		if !dst.TableHeader.IsSet() || dst.TableHeader.A != 0 {
			t.Errorf("%s: TableHeader = %+v, want set transparent (A==0)", spec.Name, dst.TableHeader)
		}
		if !dst.TableStripe.IsSet() || dst.TableStripe.A != 0 {
			t.Errorf("%s: TableStripe = %+v, want set transparent (A==0)", spec.Name, dst.TableStripe)
		}
		if math.Abs(float64(dst.TableCellPadding[0]-0.75)) > 1e-4 || math.Abs(float64(dst.TableCellPadding[1]-0.45)) > 1e-4 {
			t.Errorf("%s: TableCellPadding = %+v, want [0.75, 0.45]", spec.Name, dst.TableCellPadding)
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
		if math.Abs(float64(dst.LineHeight-chatThoughtLineHeight)) > 1e-4 {
			t.Errorf("%s: thought LineHeight = %v, want %v", spec.Name, dst.LineHeight, chatThoughtLineHeight)
		}
		if math.Abs(float64(dst.CodeLineHeight-chatCodeLineHeight)) > 1e-4 {
			t.Errorf("%s: thought CodeLineHeight = %v, want %v", spec.Name, dst.CodeLineHeight, chatCodeLineHeight)
		}
		if math.Abs(float64(dst.CodeSize-0.86)) > 1e-4 || math.Abs(float64(dst.InlineCodeSize-0.86)) > 1e-4 {
			t.Errorf("%s: thought CodeSize=%v InlineCodeSize=%v, want 0.86", spec.Name, dst.CodeSize, dst.InlineCodeSize)
		}
		if dst.QuoteBarWidth != 2 || dst.QuoteBar != spec.UI.TextMuted.Alpha(0.35) {
			t.Errorf("%s: thought QuoteBar=%+v Width=%v, want TextMuted@0.35 / 2", spec.Name, dst.QuoteBar, dst.QuoteBarWidth)
		}
		if dst.CodeBlockRadius != RadiusLG {
			t.Errorf("%s: thought CodeBlockRadius = %v, want %v", spec.Name, dst.CodeBlockRadius, RadiusLG)
		}
		if !dst.TableHeader.IsSet() || dst.TableHeader.A != 0 {
			t.Errorf("%s: thought TableHeader = %+v, want set transparent", spec.Name, dst.TableHeader)
		}
		if math.Abs(float64(dst.TableCellPadding[0]-0.65)) > 1e-4 || math.Abs(float64(dst.TableCellPadding[1]-0.35)) > 1e-4 {
			t.Errorf("%s: thought TableCellPadding = %+v, want [0.65, 0.35]", spec.Name, dst.TableCellPadding)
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
		"Updated `HandleRequest` with **strict validation**.",
		"",
		"> Editorial note: keep code trays visually quiet.",
		"",
		"```go title=\"router.go\"",
		"func HandleRequest(path string) bool {",
		"    return path != \"\"",
		"}",
		"```",
		"",
		"```",
		"unlabeled snippet line",
		"```",
		"",
		"| Route | Status |",
		"| --- | --- |",
		"| /health | OK |",
	}, "\n")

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

	tt := ui.NewTester(app.View, 1380, 860)
	tt.Advance(2 * time.Second)

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"Routing Architecture",
		"HandleRequest",
		"strict validation",
		"Editorial note: keep code trays visually quiet.",
		"router.go",
		"func HandleRequest(path string) bool {",
		"unlabeled snippet line",
		"Route",
		"/health",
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
		if app.mdOpts.Theme.Text != spec.UI.Text {
			t.Fatalf("theme %q: mdOpts.Theme.Text = %+v, want %+v", spec.Name, app.mdOpts.Theme.Text, spec.UI.Text)
		}
		if app.mdOpts.Theme.CodeBlockBackground != spec.Tokens.TrayBg {
			t.Fatalf("theme %q: mdOpts.Theme.CodeBlockBackground = %+v, want %+v", spec.Name, app.mdOpts.Theme.CodeBlockBackground, spec.Tokens.TrayBg)
		}
		if app.thoughtMdOpts.Theme.CodeBlockBackground != spec.Tokens.TrayBg {
			t.Fatalf("theme %q: thoughtMdOpts.Theme.CodeBlockBackground = %+v, want %+v", spec.Name, app.thoughtMdOpts.Theme.CodeBlockBackground, spec.Tokens.TrayBg)
		}
	}

	assertZeroReactiveHygiene(t, tt, "skein-markdown-render-and-theme-switch")
}

func TestPlatformChatFontSeparationAndVimEditorDefaults(t *testing.T) {
	chatFont := strings.TrimSpace(platformChatFont())
	if chatFont == "" {
		t.Fatal("platformChatFont() must be non-empty")
	}
	if strings.HasPrefix(strings.ToLower(chatFont), "geist") {
		t.Fatalf("platformChatFont() = %q, must use native OS sans rather than bundled Geist chrome font", chatFont)
	}
	if primaryFontFamily(platformDefaultUIFont()) != GeneratedMetrics().Typography.UIFontFamily {
		t.Fatalf("platformDefaultUIFont() = %q, must keep chrome on %q", platformDefaultUIFont(), GeneratedMetrics().Typography.UIFontFamily)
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
