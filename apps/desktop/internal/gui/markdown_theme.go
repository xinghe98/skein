package gui

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/xinghe98/skein/pkg/protocol"
)

func markdownHairline(spec ThemeSpec) s.Color {
	if spec.Tokens.HairlineBorder.IsSet() && spec.Tokens.HairlineBorder.A > 0 {
		return spec.Tokens.HairlineBorder
	}
	if spec.UI != nil {
		return spec.UI.Border
	}
	return s.Color{}
}

// markdownCodeBlockSurface returns Skein's recessed code-block well surface:
// SidebarBg (already adapted to A=254 on Windows render themes for grayscale
// AA), falling back to TrayBg then UI.Surface.
func markdownCodeBlockSurface(spec ThemeSpec) s.Color {
	if spec.SidebarBg.IsSet() && spec.SidebarBg.A > 0 {
		return spec.SidebarBg
	}
	if spec.Tokens.TrayBg.IsSet() && spec.Tokens.TrayBg.A > 0 {
		return spec.Tokens.TrayBg
	}
	if spec.UI != nil {
		return spec.UI.Surface
	}
	return s.Color{}
}

// MarkdownCodeBlockSurface exposes the recessed code-block surface for contrast tests.
func MarkdownCodeBlockSurface(spec ThemeSpec) s.Color {
	return markdownCodeBlockSurface(spec)
}

// markdownCodeBlockBorderColor returns the subtle frame stroke for Markdown
// code blocks: a crisp hairline on light surfaces and a quieter whisper stroke
// on dark surfaces so code cards read as recessed wells rather than heavy boxes.
func markdownCodeBlockBorderColor(spec ThemeSpec) s.Color {
	hairline := markdownHairline(spec)
	if spec.Dark {
		return hairline.Alpha(0.55)
	}
	return hairline.Alpha(0.75)
}

// markdownCodeBlockHeaderDivider returns the subtle horizontal divider rule
// separating a fenced code block's title/copy bar from its code body.
func markdownCodeBlockHeaderDivider(spec ThemeSpec) s.Color {
	hairline := markdownHairline(spec)
	if spec.Dark {
		return hairline.Alpha(0.40)
	}
	return hairline.Alpha(0.55)
}

// markdownInlineCodeStyle derives Skein's accent-tinted inline code pill wash
// and calibrated ink, guaranteeing WCAG 2.1 AA (>= 4.5:1) against both the
// primary canvas background and the composited inline-code pill fill.
func markdownInlineCodeStyle(spec ThemeSpec) (fg, bg s.Color) {
	if spec.UI == nil {
		return s.Color{}, s.Color{}
	}
	t := spec.UI
	bgAlpha := float32(0.08)
	mixT := float32(0.42)
	if spec.Dark {
		bgAlpha = 0.11
		mixT = 0.38
	}
	bg = t.Accent.Alpha(bgAlpha)
	rawInk := t.Text.SRGB().Alpha(1.0).MixOklab(t.Accent.SRGB().Alpha(1.0), mixT).SRGB().Alpha(1.0)
	if t.Background.IsSet() && t.Background.A > 0 {
		opaqueBg := t.Background.SRGB().Alpha(1.0)
		fg = ensureContrastOnSurfaces(rawInk, []s.Color{opaqueBg, BlendOver(bg, opaqueBg)}, spec.Dark, wcagAAMinContrast, false)
	} else {
		fg = rawInk
	}
	return fg, bg
}

// MarkdownInlineCodeColors exposes inline-code ink and wash for contrast tests.
func MarkdownInlineCodeColors(spec ThemeSpec) (fg, bg s.Color) {
	return markdownInlineCodeStyle(spec)
}

// markdownThoughtInlineCodeStyle returns a quieter muted-accent inline code
// treatment for expanded reasoning Markdown while preserving WCAG AA contrast.
func markdownThoughtInlineCodeStyle(spec ThemeSpec) (fg, bg s.Color) {
	if spec.UI == nil {
		return s.Color{}, s.Color{}
	}
	t := spec.UI
	bgAlpha := float32(0.06)
	mixT := float32(0.28)
	if spec.Dark {
		bgAlpha = 0.09
		mixT = 0.24
	}
	bg = t.Accent.Alpha(bgAlpha)
	rawInk := t.TextMuted.SRGB().Alpha(1.0).MixOklab(t.Accent.SRGB().Alpha(1.0), mixT).SRGB().Alpha(1.0)
	if t.Background.IsSet() && t.Background.A > 0 {
		opaqueBg := t.Background.SRGB().Alpha(1.0)
		fg = ensureContrastOnSurfaces(rawInk, []s.Color{opaqueBg, BlendOver(bg, opaqueBg)}, spec.Dark, wcagAAMinContrast, false)
	} else {
		fg = rawInk
	}
	return fg, bg
}

// markdownCodeSyntaxColors constructs Skein's theme-calibrated syntax palette
// purely from spec.UI and spec.Tokens (matching Mobile 1:1) and ensures every
// token color meets WCAG 2.1 AA (>= 4.5:1) over the recessed code surface.
func markdownCodeSyntaxColors(spec ThemeSpec) *markdown.CodeColors {
	if spec.UI == nil {
		return nil
	}
	t := spec.UI
	var surfaces []s.Color
	if codeBg := markdownCodeBlockSurface(spec); codeBg.IsSet() && codeBg.A > 0 {
		surfaces = []s.Color{codeBg.SRGB().Alpha(1.0)}
	}
	pick := func(primary, fallback s.Color) s.Color {
		c := primary
		if !c.IsSet() || c.A == 0 {
			c = fallback
		}
		if !c.IsSet() || c.A == 0 {
			c = t.Text
		}
		if len(surfaces) > 0 {
			return ensureContrastOnSurfaces(c, surfaces, spec.Dark, wcagAAMinContrast, false)
		}
		return c.SRGB().Alpha(1.0)
	}

	kw := pick(t.Accent, t.Text)
	str := pick(spec.BadgeSuccess, t.Success)
	fn := pick(spec.Tokens.Colleague1, spec.Tokens.StatusPlan)
	typ := pick(spec.Tokens.Colleague4, spec.BadgeWarning)
	num := pick(spec.Tokens.Colleague3, spec.StatusVisual)
	cmt := pick(t.TextMuted, t.Text)
	del := pick(spec.BadgeDeletion, t.Danger)

	cc := &markdown.CodeColors{Text: t.Text}
	cc.Tokens[syntax.TokenKeyword].Color = kw
	cc.Tokens[syntax.TokenOperator].Color = kw

	cc.Tokens[syntax.TokenString].Color = str
	cc.Tokens[syntax.TokenRegexp].Color = str
	cc.Tokens[syntax.TokenTag].Color = str
	cc.Tokens[syntax.TokenInserted].Color = str

	cc.Tokens[syntax.TokenFunction].Color = fn
	cc.Tokens[syntax.TokenMeta].Color = fn
	cc.Tokens[syntax.TokenHeading] = markdown.TokenStyle{Color: fn, Bold: true}
	cc.Tokens[syntax.TokenLink].Color = fn
	cc.Tokens[syntax.TokenCode].Color = fn

	cc.Tokens[syntax.TokenType].Color = typ
	cc.Tokens[syntax.TokenAttribute].Color = typ

	cc.Tokens[syntax.TokenNumber].Color = num
	cc.Tokens[syntax.TokenConstant].Color = num
	cc.Tokens[syntax.TokenEscape].Color = num
	cc.Tokens[syntax.TokenProperty].Color = num

	// Keep comments upright (avoid synthetic oblique aliasing on 13px CJK glyphs at 100% DPI).
	cc.Tokens[syntax.TokenComment] = markdown.TokenStyle{Color: cmt}

	cc.Tokens[syntax.TokenDeleted].Color = del
	cc.Tokens[syntax.TokenInvalid].Color = del

	cc.Tokens[syntax.TokenStrong].Bold = true
	cc.Tokens[syntax.TokenEmphasis].Italic = true
	return cc
}

// MarkdownCodeSyntaxColors exposes the calibrated syntax palette for contrast tests.
func MarkdownCodeSyntaxColors(spec ThemeSpec) *markdown.CodeColors {
	return markdownCodeSyntaxColors(spec)
}

// markdownQuoteSurface returns the whisper-tinted blockquote backdrop wash.
func markdownQuoteSurface(spec ThemeSpec) s.Color {
	if spec.UI == nil {
		return s.Color{}
	}
	if spec.Dark {
		return spec.UI.Text.Alpha(0.04)
	}
	return spec.UI.Text.Alpha(0.03)
}

// MarkdownQuoteSurface exposes the blockquote surface wash for contrast tests.
func MarkdownQuoteSurface(spec ThemeSpec) s.Color {
	return markdownQuoteSurface(spec)
}

func markdownQuoteBarColor(spec ThemeSpec) s.Color {
	if spec.UI == nil {
		return s.Color{}
	}
	if spec.Dark {
		return spec.UI.Accent.Alpha(0.50)
	}
	return spec.UI.Accent.Alpha(0.45)
}

// markdownQuoteTextColor returns editorial blockquote ink, stepped down to 88%
// when WCAG AA holds over both the main canvas and composited quote wash.
func markdownQuoteTextColor(spec ThemeSpec) s.Color {
	if spec.UI == nil {
		return s.Color{}
	}
	t := spec.UI
	quoteText := t.Text.Alpha(0.88)
	if t.Background.IsSet() && t.Background.A > 0 {
		opaqueBg := t.Background.SRGB().Alpha(1.0)
		quoteBg := BlendOver(markdownQuoteSurface(spec), opaqueBg)
		if ContrastRatio(quoteText, opaqueBg) < wcagAAMinContrast ||
			ContrastRatio(quoteText, quoteBg) < wcagAAMinContrast {
			return t.Text
		}
	}
	return quoteText
}

// MarkdownQuoteTextColor exposes blockquote ink for contrast tests.
func MarkdownQuoteTextColor(spec ThemeSpec) s.Color {
	return markdownQuoteTextColor(spec)
}

func markdownRuleColor(spec ThemeSpec) s.Color {
	if spec.Dark && spec.UI != nil {
		return spec.UI.TextMuted.Alpha(0.24)
	}
	return markdownHairline(spec).Alpha(0.80)
}

// markdownAlertColors returns calibrated (ink, bg, border, bar) colors for the
// 5 GitHub alert kinds: 0=Note, 1=Tip, 2=Important, 3=Warning, 4=Caution.
func markdownAlertColors(spec ThemeSpec, idx int) (ink, bg, border, bar s.Color) {
	if spec.UI == nil {
		return s.Color{}, s.Color{}, s.Color{}, s.Color{}
	}
	t := spec.UI
	var col s.Color
	switch idx {
	case 1: // Tip
		col = spec.BadgeSuccess
		if !col.IsSet() || col.A == 0 {
			col = t.Success
		}
	case 2: // Important
		col = t.Accent
	case 3: // Warning
		col = spec.BadgeWarning
		if !col.IsSet() || col.A == 0 {
			col = t.Warning
		}
	case 4: // Caution
		col = spec.BadgeDeletion
		if !col.IsSet() || col.A == 0 {
			col = t.Danger
		}
	default: // 0: Note
		col = spec.Tokens.StatusPlan
		if !col.IsSet() || col.A == 0 {
			col = t.Accent
		}
	}
	if !col.IsSet() || col.A == 0 {
		col = t.Accent
	}

	bgAlpha := float32(0.06)
	borderAlpha := float32(0.18)
	if spec.Dark {
		bgAlpha = 0.10
		borderAlpha = 0.26
	}
	bg = col.Alpha(bgAlpha)
	border = col.Alpha(borderAlpha)
	bar = col.Alpha(0.85)
	ink = col.SRGB().Alpha(1.0)
	if t.Background.IsSet() && t.Background.A > 0 {
		opaqueBg := t.Background.SRGB().Alpha(1.0)
		ink = ensureContrastOnSurfaces(col, []s.Color{opaqueBg, BlendOver(bg, opaqueBg)}, spec.Dark, wcagAAMinContrast, false)
	}
	return ink, bg, border, bar
}

// MarkdownAlertColors exposes alert ink/surface/border/bar tokens for contrast tests.
func MarkdownAlertColors(spec ThemeSpec, idx int) (ink, bg, border, bar s.Color) {
	return markdownAlertColors(spec, idx)
}

// syncChatMarkdownTheme populates dst with Skein's Atelier Editorial Markdown
// typography, integer-DIP rhythm, calibrated syntax palette, and theme-derived
// tokens without embedding raw color literals.
func syncChatMarkdownTheme(dst *markdown.Theme, t *ui.Theme, spec ThemeSpec) {
	if dst == nil || t == nil {
		return
	}
	if spec.UI == nil {
		spec.UI = t
	}

	transparent := spec.Transparent
	if !transparent.IsSet() {
		transparent = s.Transparent
	}
	hairline := markdownHairline(spec)
	inlineCodeInk, inlineCodeBg := markdownInlineCodeStyle(spec)

	// Prose base (15px Geist + 2D CJK fallback, exact 24px leading)
	dst.FontSize = chatBodyFontSize
	dst.LineHeight = chatBodyLineHeight
	dst.CodeLineHeight = chatCodeLineHeight
	dst.Font = platformChatFont()
	dst.CodeFont = platformCodeFont()
	dst.Text = t.Text
	dst.Muted = t.TextMuted
	dst.Link = t.Accent
	dst.LinkWeight = s.Medium
	dst.Strong = t.Text
	dst.StrongWeight = s.Semibold

	// Integer-DIP rhythm & list indentation (12px blocks, 6px tight items, 24px list indent)
	dst.BlockSpacing = 12.0 / 15.0
	dst.ItemSpacing = 6.0 / 15.0
	dst.ListIndent = 24.0 / 15.0

	// Atelier Editorial H1-H6 ladder: exact integer DIPs (21/18/16/15/14/13px),
	// H2 hairline anchor rule, H6 muted.
	dst.Headings = [6]markdown.HeadingStyle{
		{Size: chatHeadingScale[0], Weight: s.Semibold, Color: t.Text, Top: 24.0 / 15.0, Bottom: 8.0 / 15.0, Rule: false},
		{Size: chatHeadingScale[1], Weight: s.Semibold, Color: t.Text, Top: 21.0 / 15.0, Bottom: 8.0 / 15.0, Rule: true},
		{Size: chatHeadingScale[2], Weight: s.Semibold, Color: t.Text, Top: 18.0 / 15.0, Bottom: 6.0 / 15.0, Rule: false},
		{Size: chatHeadingScale[3], Weight: s.Semibold, Color: t.Text, Top: 15.0 / 15.0, Bottom: 6.0 / 15.0, Rule: false},
		{Size: chatHeadingScale[4], Weight: s.Semibold, Color: t.Text, Top: 14.0 / 15.0, Bottom: 5.0 / 15.0, Rule: false},
		{Size: chatHeadingScale[5], Weight: s.Semibold, Color: t.TextMuted, Top: 14.0 / 15.0, Bottom: 5.0 / 15.0, Rule: false},
	}

	// Inline code (accent-harmonized ink + soft accent wash, exact 13px at 15px prose)
	dst.Code = inlineCodeInk
	dst.CodeBackground = inlineCodeBg
	dst.CodeSize = chatCodeSizeRatio
	dst.InlineCodeSize = chatCodeSizeRatio

	// Editorial blockquotes & semantic GitHub alerts
	dst.QuoteBar = markdownQuoteBarColor(spec)
	dst.QuoteBarWidth = 2
	dst.QuoteText = markdownQuoteTextColor(spec)
	for idx := range dst.Alerts {
		ink, _, _, _ := markdownAlertColors(spec, idx)
		dst.Alerts[idx] = ink
	}

	// Horizontal rules
	dst.Rule = markdownRuleColor(spec)

	// Recessed code wells with Skein-calibrated WCAG-AA syntax palette
	dst.CodeBlockBackground = markdownCodeBlockSurface(spec)
	dst.CodeBlockBorder = markdownCodeBlockBorderColor(spec)
	dst.CodeBlockRadius = RadiusLG
	dst.CodeBlockPadding = 14.0 / 15.0
	dst.CodeColors = markdownCodeSyntaxColors(spec)

	// Editorial ledger tables (transparent header & stripes, integer 12x8px padding)
	dst.TableBorder = hairline
	dst.TableHeader = transparent
	dst.TableStripe = transparent
	dst.TableCellPadding = [2]float32{12.0 / 15.0, 8.0 / 15.0}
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

var markdownCodeCopySVGs = sync.OnceValues(func() (copyIcon, checkIcon *ui.SVG) {
	copyIcon, _ = ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3"><rect x="5.5" y="5.5" width="8" height="8" rx="1.6"/><path d="M10.5 3.6V3.2A1.7 1.7 0 0 0 8.8 1.5H4.2A1.7 1.7 0 0 0 2.5 3.2v4.6a1.7 1.7 0 0 0 1.7 1.7h.4"/></svg>`))
	checkIcon, _ = ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8.5l3 3 6-7"/></svg>`))
	return copyIcon, checkIcon
})

func (app *App) isMarkdownCodeBlockCopyDisabled(b *markdown.CodeBlockView) bool {
	if b == nil {
		return true
	}
	if !b.Open() {
		return false
	}
	if strings.TrimSpace(b.Code()) == "" {
		return true
	}
	if app != nil {
		if app.timelineRev != nil {
			app.timelineRev.Get()
		}
		if th := app.activeThread(); th != nil && len(th.Messages) > 0 {
			last := th.Messages[len(th.Messages)-1]
			if last != nil && !last.Done && last.Role == protocol.RoleAssistant {
				return true
			}
		}
	}
	return false
}

// renderUnifiedCodeBlock renders Skein's recessed code well: a quiet
// SidebarBg container with a hairline-separated mono fence-title + localized
// wrap toggle + copy header row directly above the syntax-highlighted code body.
func (app *App) renderUnifiedCodeBlock(b *markdown.CodeBlockView) ui.Element {
	if b == nil {
		return ui.Element{}
	}
	if app == nil {
		return markdown.DefaultCodeBlock(b)
	}

	titleFn := func() string {
		b.Open()
		return parseCodeBlockFenceTitle(b.Language, b.Info)
	}
	groupLabelFn := func() string {
		if t := titleFn(); t != "" {
			return "Code, " + t
		}
		return "Code"
	}

	wrapKey := fmt.Sprintf("mdcode-%x-%d", hashMarkdownTextKey(b.Language+"\x00"+b.Info).hash, b.SourceLine())
	wrapped := ui.NewSignal(app.markdownCodeWrappedState(wrapKey))
	copied := ui.NewSignal(false)
	c := ui.Current()
	var cancelCopyTimer func()
	ui.OnCleanup(func() {
		if cancelCopyTimer != nil {
			cancelCopyTimer()
			cancelCopyTimer = nil
		}
	})

	box := ui.Column().
		Role(ui.RoleGroup).
		Label(groupLabelFn).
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
					s.Background(markdownCodeBlockSurface(spec)),
					s.BorderColor(markdownCodeBlockBorderColor(spec)),
				)
			}),
		)

	return box.Children(func() {
		ui.Row().
			Style(
				s.Width(s.Fill),
				s.Padding(SpaceTight, Space2, SpaceTight, Space3),
				s.Align(s.Center),
				s.Gap(Space2),
				s.BorderWidth(0, 0, 1, 0),
				s.Dynamic(func() s.Attr {
					if app.themeRev != nil {
						app.themeRev.Get()
					}
					return s.BorderColor(markdownCodeBlockHeaderDivider(app.currentTheme()))
				}),
			).
			Children(func() {
				ui.Show(func() bool { return titleFn() != "" }, func() {
					ui.Text(titleFn).
						Style(
							s.Font(platformCodeFont()),
							s.FontSize(chatDetailFontSize),
							s.FontWeight(s.Medium),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle().
						Unselectable()
				})
				ui.Spacer()
				wrapBtn := ui.ButtonBase().
					Key(fmt.Sprintf("md-code-wrap-%x", hashMarkdownTextKey(wrapKey).hash)).
					Role(ui.RoleButton).
					Label(func() string {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						return app.msgs().MarkdownCodeToggleWrap()
					}).
					Checked(func() bool { return wrapped.Get() }).
					KeepFocus().
					TabStop(false).
					Style(
						s.Padding(2, SpaceTight),
						s.Radius(RadiusSM),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Dynamic(func() s.Attr {
							if app.themeRev != nil {
								app.themeRev.Get()
							}
							if wrapped.Get() {
								return s.Background(app.currentTheme().Tokens.MenuSelectedBg)
							}
							return s.Attr{}
						}),
					)
				wrapBtn.Children(func() {
					ui.Text(func() string {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						return app.msgs().MarkdownCodeWrapShort()
					}).Style(
						s.Font(platformChatFont()),
						s.FontSize(chatDetailFontSize),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
					).Unselectable()
				})
				wrapBtn.OnClick(func() {
					next := !wrapped.Peek()
					wrapped.Set(next)
					app.setMarkdownCodeWrappedState(wrapKey, next)
				})
				ui.Box().Style(s.NoShrink(true)).Children(func() {
					disabledFn := func() bool {
						return app.isMarkdownCodeBlockCopyDisabled(b)
					}
					copyIcon, checkIcon := markdownCodeCopySVGs()
					btn := ui.ButtonBase().
						Role(ui.RoleButton).
						Label(func() string {
							if app.themeRev != nil {
								app.themeRev.Get()
							}
							return app.msgs().MarkdownCodeCopyLabel()
						}).
						Disabled(disabledFn).
						KeepFocus().
						TabStop(false).
						Style(
							s.Padding(2, SpaceTight),
							s.Radius(RadiusSM),
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Disabled(s.Opacity(0.5)),
						)
					btn.Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(Space1)).Children(func() {
							ui.Show(copied.Get, func() {
								if checkIcon != nil {
									ui.Icon(checkIcon).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								}
							}, func() {
								if copyIcon != nil {
									ui.Icon(copyIcon).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								}
							})
							ui.Text(func() string {
								if app.themeRev != nil {
									app.themeRev.Get()
								}
								if copied.Get() {
									return app.msgs().MarkdownCodeCopied()
								}
								return app.msgs().MarkdownCodeCopy()
							}).Style(
								s.Font(platformChatFont()),
								s.FontSize(chatDetailFontSize),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							).Unselectable()
						})
					})
					btn.OnClick(func() {
						code := b.Code()
						app.writeClipboardText(code)
						copied.Set(true)
						if cancelCopyTimer != nil {
							cancelCopyTimer()
							cancelCopyTimer = nil
						}
						if c != nil {
							cancelCopyTimer = c.After(2*time.Second, func() {
								copied.Set(false)
							})
						}
					})
				})
			})
		ui.Show(wrapped.Get, func() {
			spec := app.currentTheme()
			fontSize, lineHeight, padEm := app.markdownCodeBodyMetrics()
			pad := padEm * fontSize
			tabSize := float32(4)
			if b.TabSize > 0 {
				tabSize = b.TabSize
			}
			ui.DynamicOn(b.Code, func(code string) {
				lines := splitMarkdownCodeLines(code)
				ui.Column().
					Style(
						s.Width(s.Fill),
						s.Padding(pad*0.25, pad, pad, pad),
					).
					Children(func() {
						renderTokenizedMarkdownCodeBody(lines, b.Language, spec, fontSize, lineHeight, tabSize, true)
					})
			})
		}, func() {
			b.Body()
		})
	})
}

const (
	markdownOversizedCodeLineThreshold  = 160
	markdownOversizedCodeBytesThreshold = 20 * 1024
	markdownOversizedCodeMaxLineBytes   = 4096
	markdownCodeChunkLines              = 48
	markdownCodeInitialVisibleLines     = 64
	markdownCodeShowMoreStep            = 200
	markdownCodeExpandAllCap            = 4096
	markdownCodeDisplayClampBytes       = 4096
	markdownCodeWrappedSplitBytes       = 16384
)

func (app *App) markdownCodeBodyMetrics() (fontSize, lineHeight, padEm float32) {
	fontSize = chatBodyFontSize * chatCodeSizeRatio
	lineHeight = chatCodeLineHeight
	padEm = 14.0 / 15.0
	if app != nil && app.mdOpts.Theme != nil {
		th := app.mdOpts.Theme
		if th.FontSize > 0 && th.CodeSize > 0 {
			fontSize = th.FontSize * th.CodeSize
		}
		if th.CodeLineHeight > 0 {
			lineHeight = th.CodeLineHeight
		}
		if th.CodeBlockPadding > 0 {
			padEm = th.CodeBlockPadding
		}
	}
	return fontSize, lineHeight, padEm
}

func splitMarkdownCodeLines(code string) []string {
	code = strings.TrimSuffix(code, "\n")
	if code == "" {
		return []string{""}
	}
	return strings.Split(code, "\n")
}

func markdownCodeTokenColor(cc *markdown.CodeColors, kind syntax.TokenKind) s.Color {
	if cc != nil {
		if c := cc.Tokens[kind].Color; c.IsSet() {
			return c
		}
		if cc.Text.IsSet() {
			return cc.Text
		}
	}
	return s.Palette.Text
}

func markdownSyntaxLanguageNamed(lang string) *syntax.Language {
	if lang == "" {
		return nil
	}
	if l := syntax.LanguageNamed(lang); l != nil {
		return l
	}
	if mapped, ok := mapFenceLanguageAlias(lang); ok {
		if l := syntax.LanguageNamed(mapped); l != nil {
			return l
		}
	}
	return nil
}

// markdownClampCodeDisplayLine enforces two hard layout-safety bounds: an
// unwrapped display line is clamped to <= 4096 bytes (with UTF-8 boundary and
// ellipsis) so DirectWrite never overflows uint16 glyph clusters and MyGo never
// refuses the 32 MiB layout cache; wrapped lines are split into <= 16384-byte
// sub-lines for the same reason.
func markdownClampCodeDisplayLine(line string, wrapped bool) []string {
	if wrapped {
		if len(line) <= markdownCodeWrappedSplitBytes {
			return []string{line}
		}
		out := make([]string, 0, len(line)/markdownCodeWrappedSplitBytes+1)
		for len(line) > markdownCodeWrappedSplitBytes {
			cut := markdownCodeWrappedSplitBytes
			for cut > 0 && cut < len(line) && !utf8.RuneStart(line[cut]) {
				cut--
			}
			if cut <= 0 {
				cut = markdownCodeWrappedSplitBytes
			}
			out = append(out, line[:cut])
			line = line[cut:]
		}
		if line != "" {
			out = append(out, line)
		}
		return out
	}
	if len(line) <= markdownCodeDisplayClampBytes {
		return []string{line}
	}
	limit := markdownCodeDisplayClampBytes - len(" …")
	cut := limit
	if cut > len(line) {
		cut = len(line)
	}
	for cut > 0 && cut < len(line) && !utf8.RuneStart(line[cut]) {
		cut--
	}
	if cut <= 0 {
		cut = limit
	}
	return []string{line[:cut] + " …"}
}

// renderTokenizedMarkdownCodeBody renders code lines in bounded 48-line
// batches (one ui.Spans element per batch) with MyGo-compatible syntax token
// colors, clamping/wrapping pathological long lines.
func renderTokenizedMarkdownCodeBody(lines []string, lang string, spec ThemeSpec, fontSize, lineHeight, tabSize float32, wrapped bool) ui.Element {
	if tabSize <= 0 {
		tabSize = 4
	}
	var cc *markdown.CodeColors
	if spec.UI != nil {
		cc = markdownCodeSyntaxColors(spec)
	}
	if cc == nil {
		cc = markdown.DefaultCodeColors()
	}
	var tok syntax.Tokenizer
	if l := markdownSyntaxLanguageNamed(lang); l != nil {
		tok = l.Tokenizer
	}
	base := s.Of(
		s.Font(platformCodeFont()),
		s.FontSize(fontSize),
		s.LineHeight(lineHeight),
		s.TabSize(tabSize),
	)
	colStyle := s.Of(s.Width(s.Fill), s.Align(s.Start))
	if wrapped {
		colStyle = s.Width(s.Fill)
	}
	col := ui.Column().Style(colStyle)
	col.Children(func() {
		display := make([]string, 0, len(lines))
		for _, ln := range lines {
			display = append(display, markdownClampCodeDisplayLine(ln, wrapped)...)
		}
		var state uint64
		for start := 0; start < len(display); start += markdownCodeChunkLines {
			end := min(start+markdownCodeChunkLines, len(display))
			spans := make([]ui.Span, 0, (end-start)*4)
			for li := start; li < end; li++ {
				if li > start {
					spans = append(spans, ui.Span{Text: "\n"})
				}
				line := display[li]
				if tok == nil {
					if line != "" {
						spans = append(spans, ui.Span{Text: line, Style: s.TextColor(markdownCodeTokenColor(cc, syntax.TokenText))})
					}
					continue
				}
				toks, nextState := tok.Tokenize(line, state, nil)
				state = nextState
				pos := 0
				for _, tk := range toks {
					stop := min(tk.End, len(line))
					if stop > pos {
						sp := ui.Span{Text: line[pos:stop], Style: s.TextColor(markdownCodeTokenColor(cc, tk.Kind))}
						if ts := cc.Tokens[tk.Kind]; ts.Bold {
							sp.Style = s.Of(sp.Style, s.FontWeight(s.Semibold))
						} else if ts.Italic {
							sp.Style = s.Of(sp.Style, s.Italic(true))
						}
						spans = append(spans, sp)
					}
					pos = max(pos, stop)
				}
				if pos < len(line) {
					spans = append(spans, ui.Span{Text: line[pos:], Style: s.TextColor(markdownCodeTokenColor(cc, syntax.TokenText))})
				}
			}
			if len(spans) == 0 {
				spans = append(spans, ui.Span{Text: " "})
			}
			ui.Spans(spans).
				Style(s.Of(base, s.NoWrap(!wrapped))).
				Selectable()
		}
	})
	return col
}

func markdownMaxLineBytesInRange(src string, start, end int) int {
	if start < 0 {
		start = 0
	}
	if end > len(src) {
		end = len(src)
	}
	if end <= start {
		return 0
	}
	maxLen := 0
	lineLen := 0
	for i := start; i < end; i++ {
		if src[i] == '\n' {
			if lineLen > maxLen {
				maxLen = lineLen
			}
			lineLen = 0
			continue
		}
		lineLen++
		if lineLen > maxLen {
			maxLen = lineLen
		}
	}
	if lineLen > maxLen {
		maxLen = lineLen
	}
	return maxLen
}

func markdownCodeBlockNeedsWindowing(d *parser.Document, i int, b *parser.Block) bool {
	if d == nil || b == nil || b.Kind != parser.CodeBlock {
		return false
	}
	if d.LineCount(i) > markdownOversizedCodeLineThreshold {
		return true
	}
	if b.End-b.Start > markdownOversizedCodeBytesThreshold {
		return true
	}
	return markdownMaxLineBytesInRange(d.Source(), b.Start, b.End) > markdownOversizedCodeMaxLineBytes
}

// hasOversizedMarkdownCodeBlock is the lightweight zero-parse guard that keeps
// messages containing giant code blocks on app.mdOpts (so the windowed code
// renderer runs) even when they contain no tables/quotes/headings.
func hasOversizedMarkdownCodeBlock(content string) bool {
	if len(content) < markdownOversizedCodeLineThreshold {
		return false
	}
	inFence := false
	var fenceChar byte
	fenceLen, fenceQuote := 0, 0
	lines, bytes, maxLine := 0, 0, 0
	for pos := 0; pos < len(content); {
		nl := strings.IndexByte(content[pos:], '\n')
		var line string
		if nl < 0 {
			line = content[pos:]
			pos = len(content)
		} else {
			line = content[pos : pos+nl]
			pos += nl + 1
		}
		if inFence {
			if isMarkdownFenceCloseRelaxed(line, fenceChar, fenceLen, fenceQuote) {
				inFence = false
				fenceChar, fenceLen, fenceQuote = 0, 0, 0
				lines, bytes, maxLine = 0, 0, 0
				continue
			}
			if len(line) > maxLine {
				maxLine = len(line)
			}
			lines++
			bytes += len(line) + 1
			if lines > markdownOversizedCodeLineThreshold || bytes > markdownOversizedCodeBytesThreshold || maxLine > markdownOversizedCodeMaxLineBytes {
				return true
			}
			continue
		}
		if ch, n, qd, ok := parseMarkdownFenceOpenRelaxed(line); ok {
			inFence = true
			fenceChar, fenceLen, fenceQuote = ch, n, qd
			lines, bytes, maxLine = 0, 0, 0
			continue
		}
		unquoted, _ := stripBlockquotePrefixes(line)
		if !isBlankMarkdownLine(unquoted) && markdownLeadingIndentCols(unquoted) >= 4 {
			ln := strings.TrimLeft(unquoted, " \t")
			if len(ln) > maxLine {
				maxLine = len(ln)
			}
			lines++
			bytes += len(ln) + 1
			if lines > markdownOversizedCodeLineThreshold || bytes > markdownOversizedCodeBytesThreshold || maxLine > markdownOversizedCodeMaxLineBytes {
				return true
			}
			continue
		}
		if !isBlankMarkdownLine(line) {
			lines, bytes, maxLine = 0, 0, 0
		}
	}
	return false
}

// renderWindowedOversizedCodeBlock renders giant code blocks through Skein's
// recessed well with a soft-wrap toggle, full-fidelity copy, 48-line tokenized
// batches, and 64 -> +200 -> expand-all (safely capped) / collapse windowing.
func (app *App) renderWindowedOversizedCodeBlock(d *parser.Document, i int, b *parser.Block, quoteDepth int) ui.Element {
	if app == nil || d == nil || b == nil {
		return ui.Element{}
	}
	lang := b.Language()
	info := b.Info()
	src := d.Source()
	totalLines := d.LineCount(i)
	if totalLines < 1 {
		totalLines = 1
	}
	visibleLimit := min(totalLines, markdownCodeExpandAllCap)
	if visibleLimit < 1 {
		visibleLimit = 1
	}
	key := fmt.Sprintf("mdcode-ovr-%x-%d-%d", hashMarkdownTextKey(src).hash, b.Start, quoteDepth)
	st := app.markdownCodeBlockExpandState(key)
	initialVisible := st.visibleLines
	if initialVisible <= 0 {
		initialVisible = markdownCodeInitialVisibleLines
	}
	if initialVisible > visibleLimit {
		initialVisible = visibleLimit
	}
	collapseTarget := min(markdownCodeInitialVisibleLines, visibleLimit)
	visibleSig := ui.NewSignal(initialVisible)
	wrapSig := ui.NewSignal(st.wrapped)
	persist := func() {
		app.setMarkdownCodeBlockExpandState(key, markdownCodeBlockExpandState{
			wrapped:      wrapSig.Peek(),
			visibleLines: visibleSig.Peek(),
		})
	}

	m := app.msgs()
	titleFn := func() string {
		return parseCodeBlockFenceTitle(lang, info)
	}
	groupLabelFn := func() string {
		if t := titleFn(); t != "" {
			return "Code, " + t
		}
		return "Code"
	}
	copied := ui.NewSignal(false)
	c := ui.Current()
	var cancelCopyTimer func()
	ui.OnCleanup(func() {
		if cancelCopyTimer != nil {
			cancelCopyTimer()
			cancelCopyTimer = nil
		}
	})

	box := ui.Column().
		Key(fmt.Sprintf("md-code-windowed-%d", b.Start)).
		Role(ui.RoleGroup).
		Label(groupLabelFn).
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
					s.Background(markdownCodeBlockSurface(spec)),
					s.BorderColor(markdownCodeBlockBorderColor(spec)),
				)
			}),
		)

	return box.Children(func() {
		// Header row: title + wrap toggle + full-copy button.
		ui.Row().
			Style(
				s.Width(s.Fill),
				s.Padding(SpaceTight, Space2, SpaceTight, Space3),
				s.Align(s.Center),
				s.Gap(Space2),
				s.BorderWidth(0, 0, 1, 0),
				s.Dynamic(func() s.Attr {
					if app.themeRev != nil {
						app.themeRev.Get()
					}
					return s.BorderColor(markdownCodeBlockHeaderDivider(app.currentTheme()))
				}),
			).
			Children(func() {
				ui.Show(func() bool { return titleFn() != "" }, func() {
					ui.Text(titleFn).
						Style(
							s.Font(platformCodeFont()),
							s.FontSize(chatDetailFontSize),
							s.FontWeight(s.Medium),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle().
						Unselectable()
				})
				ui.Spacer()
				wrapBtn := ui.ButtonBase().
					Key(fmt.Sprintf("md-code-win-wrap-%d", b.Start)).
					Role(ui.RoleButton).
					Label(func() string {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						return app.msgs().MarkdownCodeToggleWrap()
					}).
					Checked(func() bool { return wrapSig.Get() }).
					KeepFocus().
					TabStop(false).
					Style(
						s.Padding(2, SpaceTight),
						s.Radius(RadiusSM),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Dynamic(func() s.Attr {
							if app.themeRev != nil {
								app.themeRev.Get()
							}
							if wrapSig.Get() {
								return s.Background(app.currentTheme().Tokens.MenuSelectedBg)
							}
							return s.Attr{}
						}),
					)
				wrapBtn.Children(func() {
					ui.Text(func() string {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						return app.msgs().MarkdownCodeWrapShort()
					}).Style(
						s.Font(platformChatFont()),
						s.FontSize(chatDetailFontSize),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
					).Unselectable()
				})
				wrapBtn.OnClick(func() {
					next := !wrapSig.Peek()
					wrapSig.Set(next)
					persist()
				})
				copyIcon, checkIcon := markdownCodeCopySVGs()
				btn := ui.ButtonBase().
					Key(fmt.Sprintf("md-code-win-copy-%d", b.Start)).
					Role(ui.RoleButton).
					Label(func() string {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						return app.msgs().MarkdownCodeCopyLabel()
					}).
					KeepFocus().
					TabStop(false).
					Style(
						s.Padding(2, SpaceTight),
						s.Radius(RadiusSM),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
					)
				btn.Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(Space1)).Children(func() {
						ui.Show(copied.Get, func() {
							if checkIcon != nil {
								ui.Icon(checkIcon).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							}
						}, func() {
							if copyIcon != nil {
								ui.Icon(copyIcon).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							}
						})
						ui.Text(func() string {
							if app.themeRev != nil {
								app.themeRev.Get()
							}
							if copied.Get() {
								return app.msgs().MarkdownCodeCopied()
							}
							return app.msgs().MarkdownCodeCopy()
						}).Style(
							s.Font(platformChatFont()),
							s.FontSize(chatDetailFontSize),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						).Unselectable()
					})
				})
				btn.OnClick(func() {
					// Copy ALWAYS copies the complete unmodified code block.
					app.writeClipboardText(d.Lines(i))
					copied.Set(true)
					if cancelCopyTimer != nil {
						cancelCopyTimer()
						cancelCopyTimer = nil
					}
					if c != nil {
						cancelCopyTimer = c.After(2*time.Second, func() {
							copied.Set(false)
						})
					}
				})
			})

		// Body + window footer react to wrap/visible state.
		type codeWindowBodyKey struct {
			wrapped bool
			shown   int
		}
		ui.DynamicOn(func() codeWindowBodyKey {
			shown := visibleSig.Get()
			if shown <= 0 {
				shown = initialVisible
			}
			if shown > visibleLimit {
				shown = visibleLimit
			}
			return codeWindowBodyKey{wrapped: wrapSig.Get(), shown: shown}
		}, func(k codeWindowBodyKey) {
			spec := app.currentTheme()
			fontSize, lineHeight, padEm := app.markdownCodeBodyMetrics()
			pad := padEm * fontSize
			lines := make([]string, 0, k.shown)
			for li := range k.shown {
				if li >= totalLines {
					break
				}
				ln, _ := d.Line(i, li)
				lines = append(lines, ln)
			}
			base := s.Of(
				s.Font(platformCodeFont()),
				s.FontSize(fontSize),
				s.LineHeight(lineHeight),
				s.TabSize(4),
			)
			if k.wrapped {
				ui.Column().Style(s.Width(s.Fill), s.Padding(pad*0.25, pad, pad, pad)).Children(func() {
					renderTokenizedMarkdownCodeBody(lines, lang, spec, fontSize, lineHeight, 4, true)
				})
			} else {
				ui.Column().Style(s.Width(s.Fill), base, s.Overflow(s.ScrollX)).Children(func() {
					ui.Column().
						Style(
							s.Padding(pad*0.25, pad, pad, pad),
							s.NoShrink(true),
							s.Align(s.Start),
						).
						Children(func() {
							renderTokenizedMarkdownCodeBody(lines, lang, spec, fontSize, lineHeight, 4, false)
						})
				})
			}

			renderMiniBtn := func(key string, label string, onClick func()) {
				b := ui.ButtonBase().Key(key).
					Role(ui.RoleButton).
					Label(label).
					KeepFocus().
					TabStop(false).
					Style(
						s.Padding(2, SpaceTight),
						s.Radius(RadiusSM),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
					)
				b.Children(func() {
					ui.Text(label).Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
				})
				b.OnClick(onClick)
			}

			needFooter := k.shown < visibleLimit || k.shown > collapseTarget
			if !needFooter {
				return
			}
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, Space3, SpaceTight, Space3),
					s.Gap(Space2),
					s.Align(s.Center),
					s.Wrap(true),
					s.BorderWidth(0, 1, 0, 0),
					s.Dynamic(func() s.Attr {
						if app.themeRev != nil {
							app.themeRev.Get()
						}
						return s.BorderColor(markdownCodeBlockHeaderDivider(app.currentTheme()))
					}),
				).
				Children(func() {
					if k.shown < visibleLimit {
						more := min(markdownCodeShowMoreStep, visibleLimit-k.shown)
						nextShown := k.shown + more
						renderMiniBtn(
							fmt.Sprintf("md-code-win-more-%d-%d", b.Start, k.shown),
							m.MarkdownCodeShowMore(more, k.shown, totalLines),
							func() {
								visibleSig.Set(nextShown)
								persist()
							},
						)
						renderMiniBtn(
							fmt.Sprintf("md-code-win-all-%d", b.Start),
							m.MarkdownCodeExpandAll(visibleLimit),
							func() {
								visibleSig.Set(visibleLimit)
								persist()
							},
						)
					}
					if k.shown > collapseTarget {
						renderMiniBtn(
							fmt.Sprintf("md-code-win-collapse-%d", b.Start),
							m.MarkdownCodeCollapse(),
							func() {
								visibleSig.Set(collapseTarget)
								persist()
							},
						)
					}
				})
		})
	})
}
