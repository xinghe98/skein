package gui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// markdownCodeBlockBorderColor returns the subtle frame stroke for Markdown
// code blocks: a crisp hairline on light surfaces and a quieter whisper stroke
// on dark surfaces so code cards read as recessed trays rather than heavy boxes.
func markdownCodeBlockBorderColor(spec ThemeSpec) s.Color {
	hairline := spec.Tokens.HairlineBorder
	if !hairline.IsSet() && spec.UI != nil {
		hairline = spec.UI.Border
	}
	if spec.Dark {
		return hairline.Alpha(0.55)
	}
	return hairline
}

// syncChatMarkdownTheme populates dst with Skein's editorial Markdown
// typography, spacing, editorial quote/table rules, and theme-derived tokens
// without embedding raw color literals.
func syncChatMarkdownTheme(dst *markdown.Theme, t *ui.Theme, spec ThemeSpec) {
	if dst == nil || t == nil {
		return
	}

	transparent := spec.Transparent
	if !transparent.IsSet() {
		transparent = s.Transparent
	}
	trayBg := spec.Tokens.TrayBg
	if !trayBg.IsSet() {
		trayBg = t.SurfaceHover
	}
	hairline := spec.Tokens.HairlineBorder
	if !hairline.IsSet() {
		hairline = t.Border
	}

	// Editorial blockquote ink: softly stepped down when AA contrast holds,
	// falling back to primary text ink on low-headroom custom themes.
	quoteText := t.Text.Alpha(0.88)
	if t.Background.IsSet() && ContrastRatio(quoteText, t.Background.SRGB().Alpha(1.0)) < wcagAAMinContrast {
		quoteText = t.Text
	}

	ruleColor := hairline
	if spec.Dark {
		ruleColor = t.TextMuted.Alpha(0.30)
	}

	// Prose base (15px native system sans, relaxed leading)
	dst.FontSize = chatBodyFontSize
	dst.LineHeight = chatBodyLineHeight
	dst.CodeLineHeight = chatCodeLineHeight
	dst.Font = platformChatFont()
	dst.CodeFont = "" // leave empty so MyGo resolves its default monospace stack
	dst.Text = t.Text
	dst.Muted = t.TextMuted
	dst.Link = t.Accent
	dst.LinkWeight = s.Medium
	dst.Strong = t.Text
	dst.StrongWeight = s.Semibold

	// Rhythm & list indentation
	dst.BlockSpacing = 0.72
	dst.ItemSpacing = 0.28
	dst.ListIndent = 1.45

	// Chat-proportional H1-H6 ladder: semibold, no bottom rules, H6 muted.
	dst.Headings = [6]markdown.HeadingStyle{
		{Size: chatHeadingScale[0], Weight: s.Semibold, Color: t.Text, Top: 1.35, Bottom: 0.48, Rule: false},
		{Size: chatHeadingScale[1], Weight: s.Semibold, Color: t.Text, Top: 1.28, Bottom: 0.46, Rule: false},
		{Size: chatHeadingScale[2], Weight: s.Semibold, Color: t.Text, Top: 1.18, Bottom: 0.42, Rule: false},
		{Size: chatHeadingScale[3], Weight: s.Semibold, Color: t.Text, Top: 1.05, Bottom: 0.38, Rule: false},
		{Size: chatHeadingScale[4], Weight: s.Semibold, Color: t.Text, Top: 1.00, Bottom: 0.36, Rule: false},
		{Size: chatHeadingScale[5], Weight: s.Semibold, Color: t.TextMuted, Top: 1.00, Bottom: 0.36, Rule: false},
	}

	// Inline code (foreground/9% pill, 13px at 15px prose)
	dst.Code = t.Text
	dst.CodeBackground = t.Text.Alpha(0.09)
	dst.CodeSize = chatCodeSizeRatio
	dst.InlineCodeSize = chatCodeSizeRatio

	// Editorial blockquotes & semantic GitHub alerts
	dst.QuoteBar = t.Text.Alpha(0.32)
	dst.QuoteBarWidth = 2
	dst.QuoteText = quoteText
	dst.Alerts = [5]markdown.Color{
		spec.Tokens.StatusPlan,
		spec.BadgeSuccess,
		t.Accent,
		spec.BadgeWarning,
		spec.BadgeDeletion,
	}

	// Horizontal rules
	dst.Rule = ruleColor

	// Unified recessed code blocks (preserve MyGo's theme-aware syntax colors)
	dst.CodeBlockBackground = trayBg
	dst.CodeBlockBorder = markdownCodeBlockBorderColor(spec)
	dst.CodeBlockRadius = RadiusLG
	dst.CodeBlockPadding = 0.85
	dst.CodeColors = nil

	// Diagnostics-style editorial tables (transparent thead, no zebra bars)
	dst.TableBorder = hairline
	dst.TableHeader = transparent
	dst.TableStripe = transparent
	dst.TableCellPadding = [2]float32{0.75, 0.45}
	dst.TableMaxColumn = 24

	// Mark & task checkboxes
	dst.Mark = spec.BadgeWarning.Alpha(0.24)
	dst.Checkbox = t.Accent
}

// syncMarkdownThemes keeps both primary chat Markdown (app.mdOpts.Theme) and
// expanded reasoning Markdown (app.thoughtMdOpts.Theme) synchronized with the
// active ThemeSpec.
func (app *App) syncMarkdownThemes() {
	if app == nil || len(app.themes) == 0 {
		return
	}
	spec := app.currentTheme()
	if spec.UI == nil {
		return
	}
	if app.mdOpts.Theme == nil {
		app.mdOpts.Theme = &markdown.Theme{}
	}
	syncChatMarkdownTheme(app.mdOpts.Theme, spec.UI, spec)

	if app.thoughtMdOpts.Theme == nil {
		app.thoughtMdOpts.Theme = &markdown.Theme{}
	}
	syncThoughtMarkdownTheme(app.thoughtMdOpts.Theme, spec.UI, spec)

	app.mdPlainOpts.Theme = app.mdOpts.Theme
	app.mdTableInnerOpts.Theme = app.mdOpts.Theme
	app.mdPreviewOpts.Theme = app.mdOpts.Theme
}

// parseCodeBlockFenceTitle extracts a display label for a fenced code block
// following Skein Markdown conventions:
//  1. Explicit key/value metadata in info: title="...", title='...',
//     filename="...", file="..." (or unquoted equivalents).
//  2. Colon-delimited lang:path syntax (e.g. go:internal/router.go -> internal/router.go).
//  3. Trimmed language fallback (or "" if unlabeled).
func parseCodeBlockFenceTitle(language, info string) string {
	trimmedInfo := strings.TrimSpace(info)
	trimmedLang := strings.TrimSpace(language)

	if trimmedInfo != "" {
		if metaTitle := extractFenceMetaAttr(trimmedInfo, "title", "filename", "file"); metaTitle != "" {
			return metaTitle
		}
	}

	firstTok := trimmedInfo
	if idx := strings.IndexAny(firstTok, " \t"); idx >= 0 {
		firstTok = firstTok[:idx]
	}
	if firstTok == "" {
		firstTok = trimmedLang
	}
	if pathPart, ok := splitFenceLangPath(firstTok); ok {
		return pathPart
	}
	if trimmedLang != "" && trimmedLang != firstTok {
		if pathPart, ok := splitFenceLangPath(trimmedLang); ok {
			return pathPart
		}
	}

	return trimmedLang
}

func extractFenceMetaAttr(info string, keys ...string) string {
	lower := strings.ToLower(info)
	for _, key := range keys {
		needle := key + "="
		searchFrom := 0
		for searchFrom < len(lower) {
			rel := strings.Index(lower[searchFrom:], needle)
			if rel < 0 {
				break
			}
			pos := searchFrom + rel
			// Require a clean token boundary before the attribute name so
			// "subtitle=" or "profile=" do not match "title=" / "file=".
			if pos > 0 {
				prev := lower[pos-1]
				if prev != ' ' && prev != '\t' && prev != '{' && prev != ',' {
					searchFrom = pos + len(needle)
					continue
				}
			}
			valStart := pos + len(needle)
			if valStart >= len(info) {
				break
			}
			if val, nextIdx, ok := readFenceAttrValue(info, valStart); ok {
				val = strings.TrimSpace(val)
				if val != "" {
					return val
				}
				searchFrom = nextIdx
				continue
			}
			searchFrom = valStart
		}
	}
	return ""
}

func readFenceAttrValue(src string, start int) (string, int, bool) {
	if start >= len(src) {
		return "", start, false
	}
	quote := src[start]
	if quote == '"' || quote == '\'' {
		var b strings.Builder
		for i := start + 1; i < len(src); i++ {
			ch := src[i]
			if ch == '\\' && i+1 < len(src) && (src[i+1] == quote || src[i+1] == '\\') {
				b.WriteByte(src[i+1])
				i++
				continue
			}
			if ch == quote {
				return b.String(), i + 1, true
			}
			b.WriteByte(ch)
		}
		return "", len(src), false
	}
	end := start
	for end < len(src) && src[end] != ' ' && src[end] != '\t' && src[end] != '}' && src[end] != ',' {
		end++
	}
	if end == start {
		return "", start, false
	}
	return src[start:end], end, true
}

func splitFenceLangPath(tok string) (string, bool) {
	colon := strings.IndexByte(tok, ':')
	if colon <= 0 || colon >= len(tok)-1 {
		return "", false
	}
	prefix := tok[:colon]
	rest := strings.TrimSpace(tok[colon+1:])
	if rest == "" || strings.HasPrefix(rest, "//") {
		return "", false
	}
	// Do not strip a Windows drive letter such as "C:/path/file.go".
	if len(prefix) == 1 && (strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "\\")) {
		return "", false
	}
	if strings.ContainsAny(prefix, "/\\") {
		return "", false
	}
	return rest, true
}

// renderUnifiedCodeBlock renders Skein's seamless unified code card: a single
// recessed TrayBg container with a flush mono fence-title/language + copy
// header row directly above the syntax-highlighted code body.
func (app *App) renderUnifiedCodeBlock(b *markdown.CodeBlockView) ui.Element {
	if b == nil {
		return ui.Element{}
	}
	if app == nil {
		return markdown.DefaultCodeBlock(b)
	}

	title := parseCodeBlockFenceTitle(b.Language, b.Info)
	groupLabel := "Code"
	if title != "" {
		groupLabel = "Code, " + title
	}

	box := ui.Column().
		Role(ui.RoleGroup).
		Label(groupLabel).
		Style(
			s.Width(s.Fill),
			s.Radius(RadiusLG),
			s.Overflow(s.Clip),
			s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				if app.themeRev != nil {
					app.themeRev.Get()
				}
				spec := app.currentTheme()
				return s.Of(
					s.Background(spec.Tokens.TrayBg),
					s.BorderColor(markdownCodeBlockBorderColor(spec)),
				)
			}),
		)

	return box.Children(func() {
		ui.Row().
			Style(
				s.Width(s.Fill),
				s.Padding(SpaceTight, SpaceTight, 0, Space3),
				s.Align(s.Center),
				s.Gap(Space2),
			).
			Children(func() {
				if title != "" {
					ui.Text(title).
						Style(
							s.Font("monospace"),
							s.FontSize(chatDetailFontSize),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle().
						Unselectable()
				}
				ui.Spacer()
				ui.Box().Style(s.NoShrink(true)).Children(func() {
					b.CopyButton()
				})
			})
		b.Body()
	})
}
