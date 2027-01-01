package gui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ThemeSpec bundles a named MyGo *ui.Theme alongside semantic surface tokens
// used by Skein desktop layout chrome (sidebar, floating composer, status bar).
type ThemeSpec struct {
	Name              string
	Dark              bool
	UI                *ui.Theme
	Tokens            SurfaceTokens
	SidebarBg         style.Color
	HeaderBg          style.Color
	ComposerBg        style.Color
	StatusNormal      style.Color
	StatusInsert      style.Color
	StatusTerm        style.Color
	StatusVisual      style.Color
	StatusCommand     style.Color
	StatusOverlay     style.Color
	StatusPillText    style.Color
	FlashLabelBg      style.Color
	FlashLabelFg      style.Color
	BadgeSuccess      style.Color
	BadgeWarning      style.Color
	BadgeAddition     style.Color
	BadgeDeletion     style.Color
	FocusNormal       style.Color
	SearchHighlightBg style.Color
	Transparent       style.Color
}

type tomlThemeDoc struct {
	Name              string `toml:"name"`
	Dark              *bool  `toml:"dark"`
	Accent            string `toml:"accent"`
	Background        string `toml:"background"`
	Surface           string `toml:"surface"`
	SurfaceHover      string `toml:"surface_hover"`
	Border            string `toml:"border"`
	Text              string `toml:"text"`
	TextMuted         string `toml:"text_muted"`
	SidebarBg         string `toml:"sidebar_bg"`
	HeaderBg          string `toml:"header_bg"`
	ComposerBg        string `toml:"composer_bg"`
	StatusNormal      string `toml:"status_normal"`
	StatusInsert      string `toml:"status_insert"`
	StatusTerm        string `toml:"status_term"`
	StatusVisual      string `toml:"status_visual"`
	StatusCommand     string `toml:"status_command"`
	StatusOverlay     string `toml:"status_overlay"`
	StatusPillText    string `toml:"status_pill_text"`
	FlashLabelBg      string `toml:"flash_label_bg"`
	FlashLabelFg      string `toml:"flash_label_fg"`
	BadgeSuccess      string `toml:"badge_success"`
	BadgeWarning      string `toml:"badge_warning"`
	BadgeAddition     string `toml:"badge_addition"`
	BadgeDeletion     string `toml:"badge_deletion"`
	FocusNormal       string `toml:"focus_normal"`
	SearchHighlightBg string `toml:"search_highlight_bg"`
	SidebarHoverBg    string `toml:"sidebar_hover_bg"`
	SidebarSelectedBg string `toml:"sidebar_selected_bg"`
}

// LoadCustomThemes loads every *.toml file in themesDir, validates TOML syntax
// and hex colors, and returns valid ThemeSpecs alongside structured diagnostics
// for any malformed files without crashing.
func LoadCustomThemes(themesDir string) ([]ThemeSpec, []DiagnosticItem) {
	if strings.TrimSpace(themesDir) == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(themesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []DiagnosticItem{{
			File:    themesDir,
			Line:    1,
			Column:  1,
			Code:    "ERR_THEME_IO",
			Message: err.Error(),
		}}
	}

	var files []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".toml") {
			continue
		}
		files = append(files, filepath.Join(themesDir, ent.Name()))
	}
	sort.Strings(files)

	var out []ThemeSpec
	var diags []DiagnosticItem
	for _, path := range files {
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			diags = append(diags, DiagnosticItem{
				File:    path,
				Line:    1,
				Column:  1,
				Code:    "ERR_THEME_IO",
				Message: readErr.Error(),
			})
			continue
		}
		spec, fileDiags := parseThemeTOML(path, string(raw))
		if len(fileDiags) > 0 {
			diags = append(diags, fileDiags...)
			continue
		}
		out = append(out, spec)
	}
	return out, diags
}

func parseThemeTOML(filePath, raw string) (ThemeSpec, []DiagnosticItem) {
	var doc tomlThemeDoc
	md, err := toml.Decode(raw, &doc)
	if err != nil {
		return ThemeSpec{}, []DiagnosticItem{parseTOMLErrorItem(filePath, "ERR_THEME_TOML_SYNTAX", err)}
	}

	var diags []DiagnosticItem
	for _, uk := range md.Undecoded() {
		line, col := findTOMLKeyLineCol(raw, uk.String())
		diags = append(diags, DiagnosticItem{
			File:    filePath,
			Line:    line,
			Column:  col,
			Code:    "ERR_THEME_UNKNOWN_KEY",
			Message: fmt.Sprintf("unknown theme key %q", uk.String()),
		})
	}

	isDark := true
	if doc.Dark != nil {
		isDark = *doc.Dark
	}
	var spec ThemeSpec
	if isDark {
		spec = buildSkeinDark()
	} else {
		spec = buildSkeinLight()
	}

	name := strings.TrimSpace(doc.Name)
	if name == "" {
		base := filepath.Base(filePath)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	spec.Name = name
	spec.Dark = isDark

	uiTheme := *spec.UI
	applyColor := func(key, hexVal string, dst *style.Color) {
		if strings.TrimSpace(hexVal) == "" {
			return
		}
		col, parseErr := parseHexColor(hexVal)
		if parseErr != nil {
			line, colNo := findTOMLKeyLineCol(raw, key)
			diags = append(diags, DiagnosticItem{
				File:    filePath,
				Line:    line,
				Column:  colNo,
				Code:    "ERR_THEME_COLOR",
				Message: fmt.Sprintf("invalid color for %s (%q): %v", key, hexVal, parseErr),
			})
			return
		}
		*dst = col
	}

	if strings.TrimSpace(doc.Accent) != "" {
		col, parseErr := parseHexColor(doc.Accent)
		if parseErr != nil {
			line, colNo := findTOMLKeyLineCol(raw, "accent")
			diags = append(diags, DiagnosticItem{
				File:    filePath,
				Line:    line,
				Column:  colNo,
				Code:    "ERR_THEME_COLOR",
				Message: fmt.Sprintf("invalid color for accent (%q): %v", doc.Accent, parseErr),
			})
		} else {
			uiTheme = *uiTheme.WithAccent(col)
			uiTheme.AccentText = ContrastInk(col)
			uiTheme.InactiveAccent = col
		}
	}

	applyColor("background", doc.Background, &uiTheme.Background)
	applyColor("surface", doc.Surface, &uiTheme.Surface)
	applyColor("surface_hover", doc.SurfaceHover, &uiTheme.SurfaceHover)
	applyColor("border", doc.Border, &uiTheme.Border)
	applyColor("text", doc.Text, &uiTheme.Text)
	applyColor("text_muted", doc.TextMuted, &uiTheme.TextMuted)
	// Keep MyGo's pressed state on the resolved theme ramp (custom surface_hover
	// / text overrides would otherwise leave a stale built-in pressed grey).
	uiTheme.SurfacePressed = deriveSurfacePressed(uiTheme.SurfaceHover, uiTheme.Text)
	spec.UI = &uiTheme

	applyColor("sidebar_bg", doc.SidebarBg, &spec.SidebarBg)
	applyColor("header_bg", doc.HeaderBg, &spec.HeaderBg)
	applyColor("composer_bg", doc.ComposerBg, &spec.ComposerBg)
	applyColor("status_normal", doc.StatusNormal, &spec.StatusNormal)
	applyColor("status_insert", doc.StatusInsert, &spec.StatusInsert)
	applyColor("status_term", doc.StatusTerm, &spec.StatusTerm)
	applyColor("status_visual", doc.StatusVisual, &spec.StatusVisual)
	applyColor("status_command", doc.StatusCommand, &spec.StatusCommand)
	applyColor("status_overlay", doc.StatusOverlay, &spec.StatusOverlay)
	applyColor("status_pill_text", doc.StatusPillText, &spec.StatusPillText)
	applyColor("flash_label_bg", doc.FlashLabelBg, &spec.FlashLabelBg)
	applyColor("flash_label_fg", doc.FlashLabelFg, &spec.FlashLabelFg)
	applyColor("badge_success", doc.BadgeSuccess, &spec.BadgeSuccess)
	applyColor("badge_warning", doc.BadgeWarning, &spec.BadgeWarning)
	applyColor("badge_addition", doc.BadgeAddition, &spec.BadgeAddition)
	applyColor("badge_deletion", doc.BadgeDeletion, &spec.BadgeDeletion)
	applyColor("search_highlight_bg", doc.SearchHighlightBg, &spec.SearchHighlightBg)
	// Optional flat-sidebar row state overrides; inset cards always derive.
	var sidebarHoverOverride, sidebarSelectedOverride style.Color
	applyColor("sidebar_hover_bg", doc.SidebarHoverBg, &sidebarHoverOverride)
	applyColor("sidebar_selected_bg", doc.SidebarSelectedBg, &sidebarSelectedOverride)

	if strings.TrimSpace(doc.FocusNormal) != "" {
		applyColor("focus_normal", doc.FocusNormal, &spec.FocusNormal)
	} else if strings.TrimSpace(doc.StatusNormal) != "" && ContrastRatio(spec.StatusNormal, spec.ComposerBg) >= 3.0 {
		spec.FocusNormal = spec.StatusNormal
	} else {
		spec.FocusNormal = spec.UI.Accent
	}
	spec.Transparent = style.RGBA(0, 0, 0, 0)

	if len(diags) > 0 {
		return ThemeSpec{}, diags
	}
	// Reset SurfaceTokens so finalizeThemeSpec derives all semantic tokens
	// (including popover, menu selection, slider track, and effort ramp)
	// cleanly from the resolved dark/light base and custom TOML overrides.
	spec.Tokens = SurfaceTokens{
		SidebarHoverBg:    sidebarHoverOverride,
		SidebarSelectedBg: sidebarSelectedOverride,
	}
	return finalizeThemeSpec(spec), nil
}

func parseHexColor(raw string) (style.Color, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "#") {
		return style.Color{}, errors.New("expected #RGB, #RRGGBB, or #RRGGBBAA")
	}
	hexPart := s[1:]
	switch len(hexPart) {
	case 3:
		r, err1 := strconv.ParseUint(strings.Repeat(hexPart[0:1], 2), 16, 8)
		g, err2 := strconv.ParseUint(strings.Repeat(hexPart[1:2], 2), 16, 8)
		b, err3 := strconv.ParseUint(strings.Repeat(hexPart[2:3], 2), 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return style.Color{}, errors.New("invalid hex digits")
		}
		return style.RGB(uint8(r), uint8(g), uint8(b)), nil
	case 6:
		v, err := strconv.ParseUint(hexPart, 16, 32)
		if err != nil {
			return style.Color{}, errors.New("invalid hex digits")
		}
		return style.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), nil
	case 8:
		v, err := strconv.ParseUint(hexPart, 16, 32)
		if err != nil {
			return style.Color{}, errors.New("invalid hex digits")
		}
		return style.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(uint8(v))/255.0), nil
	default:
		return style.Color{}, fmt.Errorf("unexpected hex length %d", len(hexPart))
	}
}

func parseTOMLErrorItem(file, code string, err error) DiagnosticItem {
	line, col := 1, 1
	msg := err.Error()
	var pe toml.ParseError
	if errors.As(err, &pe) {
		if pe.Position.Line > 0 {
			line = pe.Position.Line
		} else if pe.Line > 0 {
			line = pe.Line
		}
		if pe.Position.Col > 0 {
			col = pe.Position.Col
		}
		if strings.TrimSpace(pe.Message) != "" {
			msg = strings.TrimSpace(pe.Message)
		}
	}
	return DiagnosticItem{
		File:    file,
		Line:    line,
		Column:  col,
		Code:    code,
		Message: msg,
	}
}

func findTOMLKeyLineCol(raw, key string) (int, int) {
	lines := strings.Split(raw, "\n")
	for idx, lineText := range lines {
		trimmed := strings.TrimSpace(lineText)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(lineText, '=')
		if eq < 0 {
			continue
		}
		lhs := strings.Trim(strings.TrimSpace(lineText[:eq]), `"'`)
		if lhs == key {
			rhs := lineText[eq+1:]
			lead := len(rhs) - len(strings.TrimLeft(rhs, " \t"))
			return idx + 1, max(1, eq+1+lead+1)
		}
	}
	return 1, 1
}

const defaultBuiltinThemeName = "Dusk Light"

// BuiltinThemes returns the six built-in themes in canonical order:
// Skein Dark (0), Everforest (1), Gruvbox (2), Skein Light (3), Dusk Dark (4), and Dusk Light (5).
func BuiltinThemes() []ThemeSpec {
	return []ThemeSpec{
		buildSkeinDark(),
		buildEverforest(),
		buildGruvbox(),
		buildSkeinLight(),
		buildDuskDark(),
		buildDuskLight(),
	}
}

func defaultBuiltinThemeIndex(list []ThemeSpec) int {
	for i, th := range list {
		if strings.EqualFold(strings.TrimSpace(th.Name), defaultBuiltinThemeName) {
			return i
		}
	}
	return 0
}

func finalizeThemeSpec(spec ThemeSpec) ThemeSpec {
	if spec.UI == nil {
		var base ui.Theme
		if spec.Dark {
			base = *ui.DarkTheme()
		} else {
			base = *ui.LightTheme()
		}
		spec.UI = &base
	}
	u := spec.UI
	if u.Font == "" {
		u.Font = platformDefaultUIFont()
	}
	tok := spec.Tokens
	// Fallbacks for partially specified (custom) themes come from the canonical
	// Skein palette in design/tokens.json, never from ad-hoc grey literals, so
	// every derived neutral stays on the Zeron cool greyscale.
	defaultPalette := mustGeneratedThemePalette("skein_light")
	if spec.Dark {
		defaultPalette = mustGeneratedThemePalette("skein_dark")
	}

	if tok.InsetFrameBg.A == 0 {
		if spec.SidebarBg.A > 0 {
			tok.InsetFrameBg = spec.SidebarBg
		} else {
			tok.InsetFrameBg = u.Background
		}
	}
	if tok.CardBg.A == 0 {
		tok.CardBg = u.Surface
	}
	if tok.TrayBg.A == 0 {
		tok.TrayBg = u.SurfaceHover
	}
	if tok.PopoverBg.A == 0 {
		if spec.Dark {
			if u.Surface.A > 0 && u.SurfaceHover.A > 0 {
				tok.PopoverBg = u.Surface.MixOklab(u.SurfaceHover, 0.45).SRGB().Alpha(1.0)
			} else {
				tok.PopoverBg = style.Hex(defaultPalette.PopoverBg)
			}
		} else {
			if u.Surface.A > 0 {
				tok.PopoverBg = u.Surface.SRGB().Alpha(1.0)
			} else {
				tok.PopoverBg = style.Hex(defaultPalette.PopoverBg)
			}
		}
	}
	if tok.MenuSelectedBg.A == 0 {
		tok.MenuSelectedBg = menuSelectedTint(u.Text, defaultPalette, spec.Dark)
	}
	if tok.SliderTrackBg.A == 0 {
		if spec.Dark {
			if u.Background.A > 0 {
				tok.SliderTrackBg = u.Background.MixOklab(neutralInkDark(), 0.25).SRGB().Alpha(1.0)
			} else {
				tok.SliderTrackBg = style.Hex(defaultPalette.SliderTrackBg)
			}
		} else {
			if u.Surface.A > 0 && u.Border.A > 0 {
				tok.SliderTrackBg = u.Surface.MixOklab(u.Border, 0.35).SRGB().Alpha(1.0)
			} else {
				tok.SliderTrackBg = style.Hex(defaultPalette.SliderTrackBg)
			}
		}
	}
	if tok.HairlineBorder.A == 0 {
		tok.HairlineBorder = u.Border
	}
	if tok.ActiveBorder.A == 0 {
		tok.ActiveBorder = u.Accent
	}
	if tok.DropScrim.A == 0 {
		if spec.Dark {
			tok.DropScrim = scrimInk(true).Alpha(0.42)
		} else {
			tok.DropScrim = scrimInk(false).Alpha(0.24)
		}
	}
	if tok.BackdropScrim.A == 0 {
		if spec.Dark {
			tok.BackdropScrim = scrimInk(true).Alpha(0.56)
		} else {
			tok.BackdropScrim = scrimInk(false).Alpha(0.44)
		}
	}
	if tok.ComposerShadow.A == 0 {
		// Shadows deliberately stay pure black: they model occlusion depth, and a
		// black wash keeps the underlying surface hue (only lowering chroma), so
		// they remain on the Zeron ramp without weakening dark-theme elevation.
		if spec.Dark {
			tok.ComposerShadow = style.RGBA(0, 0, 0, 0.26)
		} else {
			tok.ComposerShadow = style.RGBA(0, 0, 0, 0.10)
		}
	}
	if tok.ModalShadow.A == 0 {
		if spec.Dark {
			tok.ModalShadow = style.RGBA(0, 0, 0, 0.44)
		} else {
			tok.ModalShadow = style.RGBA(0, 0, 0, 0.18)
		}
	}

	rawSurfaces := []style.Color{
		u.Background,
		u.Surface,
		u.SurfaceHover,
		tok.InsetFrameBg,
		tok.CardBg,
		tok.TrayBg,
		tok.PopoverBg,
		spec.SidebarBg,
		spec.HeaderBg,
		spec.ComposerBg,
	}
	surfaces := make([]style.Color, 0, len(rawSurfaces))
	for _, s := range rawSurfaces {
		if s.A > 0 {
			surfaces = append(surfaces, s.SRGB().Alpha(1.0))
		}
	}

	if tok.MutedFileText.A == 0 {
		tok.MutedFileText = deriveOpticalTextMutedForSurfaces(u.Text, surfaces, spec.Dark)
	} else {
		tok.MutedFileText = ensureContrastOnSurfaces(tok.MutedFileText, surfaces, spec.Dark, wcagAAMinContrast, false)
	}

	if tok.StatusWorking.A == 0 {
		if spec.StatusOverlay.A > 0 {
			tok.StatusWorking = spec.StatusOverlay
		} else {
			tok.StatusWorking = u.Accent
		}
	}
	if tok.StatusNeedsInput.A == 0 {
		if spec.BadgeWarning.A > 0 {
			tok.StatusNeedsInput = spec.BadgeWarning
		} else {
			tok.StatusNeedsInput = u.Accent
		}
	}
	if tok.StatusApproval.A == 0 {
		if spec.BadgeWarning.A > 0 {
			tok.StatusApproval = spec.BadgeWarning
		} else {
			tok.StatusApproval = u.Accent
		}
	}
	if tok.StatusPlan.A == 0 {
		tok.StatusPlan = u.Accent
	}
	if tok.StatusDone.A == 0 {
		if spec.BadgeSuccess.A > 0 {
			tok.StatusDone = spec.BadgeSuccess
		} else {
			tok.StatusDone = u.Accent
		}
	}
	if tok.StatusFailed.A == 0 {
		if spec.BadgeDeletion.A > 0 {
			tok.StatusFailed = spec.BadgeDeletion
		} else {
			tok.StatusFailed = u.Accent
		}
	}
	if tok.StatusMuted.A == 0 {
		tok.StatusMuted = deriveOpticalTextMutedForSurfaces(u.Text, surfaces, spec.Dark)
	} else {
		tok.StatusMuted = ensureContrastOnSurfaces(tok.StatusMuted, surfaces, spec.Dark, wcagAAMinContrast, false)
	}
	if tok.StatusBackground.A == 0 {
		tok.StatusBackground = style.Color{
			R: uint8(float64(tok.StatusMuted.R)*0.55 + float64(tok.StatusWorking.R)*0.45),
			G: uint8(float64(tok.StatusMuted.G)*0.55 + float64(tok.StatusWorking.G)*0.45),
			B: uint8(float64(tok.StatusMuted.B)*0.55 + float64(tok.StatusWorking.B)*0.45),
			A: 255,
		}
	}

	tok.StatusWorking = ensureContrastOnSurfaces(tok.StatusWorking, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusBackground = ensureContrastOnSurfaces(tok.StatusBackground, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusNeedsInput = ensureContrastOnSurfaces(tok.StatusNeedsInput, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusApproval = ensureContrastOnSurfaces(tok.StatusApproval, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusPlan = ensureContrastOnSurfaces(tok.StatusPlan, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusDone = ensureContrastOnSurfaces(tok.StatusDone, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusFailed = ensureContrastOnSurfaces(tok.StatusFailed, surfaces, spec.Dark, wcagAAMinContrast, true)
	if spec.ComposerBg.A > 0 {
		tok.StatusFailed = ensureContrastOnSurfacesWithPillAlpha(
			tok.StatusFailed,
			[]style.Color{spec.ComposerBg.SRGB().Alpha(1.0)},
			spec.Dark,
			wcagAAMinContrast,
			0.22,
		)
	}

	if tok.EffortLow.A == 0 {
		tok.EffortLow = style.Hex(defaultPalette.EffortLow)
	}
	if tok.EffortMedium.A == 0 {
		tok.EffortMedium = style.Hex(defaultPalette.EffortMedium)
	}
	if tok.EffortHigh.A == 0 {
		tok.EffortHigh = style.Hex(defaultPalette.EffortHigh)
	}
	if tok.EffortMax.A == 0 {
		tok.EffortMax = style.Hex(defaultPalette.EffortMax)
	}
	effortSurfaces := []style.Color{
		tok.PopoverBg.SRGB().Alpha(1.0),
		tok.SliderTrackBg.SRGB().Alpha(1.0),
	}
	tok.EffortLow = ensureContrastOnSurfaces(tok.EffortLow, effortSurfaces, spec.Dark, wcagAAMinContrast, false)
	tok.EffortMedium = ensureContrastOnSurfaces(tok.EffortMedium, effortSurfaces, spec.Dark, wcagAAMinContrast, false)
	tok.EffortHigh = ensureContrastOnSurfaces(tok.EffortHigh, effortSurfaces, spec.Dark, wcagAAMinContrast, false)
	tok.EffortMax = ensureContrastOnSurfaces(tok.EffortMax, effortSurfaces, spec.Dark, wcagAAMinContrast, false)

	if tok.Colleague1.A == 0 {
		tok.Colleague1 = style.Hex(defaultPalette.Colleague1)
	}
	if tok.Colleague2.A == 0 {
		tok.Colleague2 = style.Hex(defaultPalette.Colleague2)
	}
	if tok.Colleague3.A == 0 {
		tok.Colleague3 = style.Hex(defaultPalette.Colleague3)
	}
	if tok.Colleague4.A == 0 {
		tok.Colleague4 = style.Hex(defaultPalette.Colleague4)
	}
	tok.Colleague1 = ensureContrastOnSurfaces(tok.Colleague1, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.Colleague2 = ensureContrastOnSurfaces(tok.Colleague2, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.Colleague3 = ensureContrastOnSurfaces(tok.Colleague3, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.Colleague4 = ensureContrastOnSurfaces(tok.Colleague4, surfaces, spec.Dark, wcagAAMinContrast, true)

	if tok.GlyphStroke <= 0 {
		tok.GlyphStroke = GlyphStrokeWeight(spec.Dark)
	}

	// Monochrome primary & secondary button tokens (single-source from design/tokens.json).
	btnSpec := GeneratedMetrics().Buttons
	if tok.PrimaryBtnBg.A == 0 {
		if spec.Dark {
			tok.PrimaryBtnBg = style.Hex(btnSpec.DarkPrimaryBg)
			tok.PrimaryBtnHoverBg = style.Hex(btnSpec.DarkPrimaryHoverBg)
			tok.PrimaryBtnActiveBg = style.Hex(btnSpec.DarkPrimaryActiveBg)
			tok.PrimaryBtnText = style.Hex(btnSpec.DarkPrimaryText)
		} else {
			tok.PrimaryBtnBg = style.Hex(btnSpec.LightPrimaryBg)
			tok.PrimaryBtnHoverBg = style.Hex(btnSpec.LightPrimaryHoverBg)
			tok.PrimaryBtnActiveBg = style.Hex(btnSpec.LightPrimaryActiveBg)
			tok.PrimaryBtnText = style.Hex(btnSpec.LightPrimaryText)
		}
	}
	if tok.SecondaryBtnBg.A == 0 {
		if spec.Dark {
			tint := style.Hex(btnSpec.DarkSecondaryTint)
			tok.SecondaryBtnBg = tint.Alpha(btnSpec.DarkSecondaryAlpha)
			tok.SecondaryBtnHover = tint.Alpha(btnSpec.DarkSecondaryHoverAlpha)
			tok.SecondaryBtnActive = tint.Alpha(btnSpec.DarkSecondaryActiveAlpha)
		} else {
			tint := style.Hex(btnSpec.LightSecondaryTint)
			tok.SecondaryBtnBg = tint.Alpha(btnSpec.LightSecondaryAlpha)
			tok.SecondaryBtnHover = tint.Alpha(btnSpec.LightSecondaryHoverAlpha)
			tok.SecondaryBtnActive = tint.Alpha(btnSpec.LightSecondaryActiveAlpha)
		}
	}

	// Sidebar row state ramp: flat rows sit on SidebarBg, inset rows on CardBg.
	flatSidebar := spec.SidebarBg
	if flatSidebar.A == 0 {
		flatSidebar = u.Background
	}
	flatHover, flatPressed, flatSelected := deriveSidebarRowState(flatSidebar, u.Text)
	hasFlatOverride := tok.SidebarHoverBg.A != 0 || tok.SidebarSelectedBg.A != 0
	if tok.SidebarHoverBg.A == 0 {
		tok.SidebarHoverBg = flatHover
	}
	if tok.SidebarSelectedBg.A == 0 {
		tok.SidebarSelectedBg = flatSelected
	}
	if tok.SidebarPressedBg.A == 0 {
		if hasFlatOverride {
			tok.SidebarPressedBg = tok.SidebarHoverBg.MixOklab(tok.SidebarSelectedBg, 0.5).SRGB().Alpha(1.0)
		} else {
			tok.SidebarPressedBg = flatPressed
		}
	}
	if tok.InsetSidebarHoverBg.A == 0 || tok.InsetSidebarPressedBg.A == 0 || tok.InsetSidebarSelectedBg.A == 0 {
		insetHover, insetPressed, insetSelected := deriveSidebarRowState(tok.CardBg, u.Text)
		if tok.InsetSidebarHoverBg.A == 0 {
			tok.InsetSidebarHoverBg = insetHover
		}
		if tok.InsetSidebarPressedBg.A == 0 {
			tok.InsetSidebarPressedBg = insetPressed
		}
		if tok.InsetSidebarSelectedBg.A == 0 {
			tok.InsetSidebarSelectedBg = insetSelected
		}
	}

	if tok.IdentityPalette[0].A == 0 {
		tok.IdentityPalette = deriveIdentityPalette(spec.Dark, []style.Color{
			flatSidebar.SRGB().Alpha(1.0),
			tok.CardBg.SRGB().Alpha(1.0),
		})
	}
	if spec.FocusNormal.A == 0 {
		spec.FocusNormal = u.Accent
	}
	if spec.SearchHighlightBg.A == 0 {
		spec.SearchHighlightBg = style.Hex("#f59e0b").Alpha(0.22)
	}
	spec.Transparent = style.RGBA(0, 0, 0, 0)

	spec.Tokens = tok
	return spec
}

// Menu row selection overlays: a faint wash of the theme's own primary ink, so
// the composited row stays on the theme's greyscale (Zeron cool band for the
// built-ins) instead of a pure-black/pure-grey overlay that clashes with the
// cool hover ramp.
const (
	menuSelectedAlphaDark  float32 = 0.10
	menuSelectedAlphaLight float32 = 0.07
)

func menuSelectedTint(text style.Color, fallback GeneratedThemePalette, dark bool) style.Color {
	ink := text
	if ink.A == 0 {
		ink = style.Hex(fallback.Text)
	}
	alpha := menuSelectedAlphaLight
	if dark {
		alpha = menuSelectedAlphaDark
	}
	return ink.SRGB().Alpha(alpha)
}

// surfacePressedInkMix (design/tokens.json optical.surface_pressed_ink_mix) is
// the Oklab step from SurfaceHover toward primary ink used for MyGo's
// SurfacePressed palette slot (~ one ramp step deeper).
func surfacePressedInkMix() float32 {
	return GeneratedMetrics().Optical.SurfacePressedInkMix
}

// deriveSurfacePressed keeps MyGo's pressed/checked palette slot on the
// theme's own neutral ramp instead of MyGo's built-in zinc default, so pure
// achromatic themes stay achromatic and Zeron themes stay in the cool band.
func deriveSurfacePressed(hover, text style.Color) style.Color {
	if hover.A == 0 || text.A == 0 {
		return hover
	}
	return hover.SRGB().Alpha(1.0).MixOklab(text.SRGB().Alpha(1.0), surfacePressedInkMix()).SRGB().Alpha(1.0)
}

// deriveSidebarRowState pushes the actual sidebar surface toward Text in Oklab
// until each step reaches its WCAG contrast target. Light themes therefore
// darken and dark themes lighten, all steps in the same direction.
func deriveSidebarRowState(surface, text style.Color) (hover, pressed, selected style.Color) {
	base := surface.SRGB().Alpha(1.0)
	hover = mixTowardContrast(base, text, sidebarHoverContrastTarget)
	pressed = mixTowardContrast(base, text, sidebarPressedContrastTarget)
	selected = mixTowardContrast(base, text, sidebarSelectedContrastTarget)
	return hover, pressed, selected
}

func mixTowardContrast(base, toward style.Color, target float64) style.Color {
	towardOpaque := toward.SRGB().Alpha(1.0)
	const steps = 400
	for i := 1; i <= steps; i++ {
		cand := base.MixOklab(towardOpaque, float32(i)/steps).SRGB().Alpha(1.0)
		if ContrastRatio(cand, base) >= target {
			return cand
		}
	}
	return towardOpaque
}

// sidebarRowStateBg returns the (hover, selected) row backgrounds for the
// sidebar layout currently in use.
func sidebarRowStateBg(spec ThemeSpec, insetCards bool) (hover, selected style.Color) {
	if insetCards {
		return spec.Tokens.InsetSidebarHoverBg, spec.Tokens.InsetSidebarSelectedBg
	}
	return spec.Tokens.SidebarHoverBg, spec.Tokens.SidebarSelectedBg
}

// sidebarRowPressedBg returns the tactile pressed background for the sidebar
// layout currently in use.
func sidebarRowPressedBg(spec ThemeSpec, insetCards bool) style.Color {
	if insetCards {
		return spec.Tokens.InsetSidebarPressedBg
	}
	return spec.Tokens.SidebarPressedBg
}

// colleagueToneColor returns one of the 4 theme-calibrated colleague identity
// colors indexed by toneIndex (wrapping safely for any integer), falling back
// to spec.Tokens.StatusPlan if the token is uninitialized.
func colleagueToneColor(spec ThemeSpec, toneIndex int) style.Color {
	var col style.Color
	switch ((toneIndex % 4) + 4) % 4 {
	case 0:
		col = spec.Tokens.Colleague1
	case 1:
		col = spec.Tokens.Colleague2
	case 2:
		col = spec.Tokens.Colleague3
	default:
		col = spec.Tokens.Colleague4
	}
	if col.A == 0 {
		return spec.Tokens.StatusPlan
	}
	return col
}

// ColleagueToneColor exposes colleagueToneColor for external tests and callers.
func ColleagueToneColor(spec ThemeSpec, toneIndex int) style.Color {
	return colleagueToneColor(spec, toneIndex)
}

// identityHues are six evenly spread categorical hues (rose, sand, sage,
// teal, slate, mauve) rendered at low Oklch chroma so project badges read as
// quiet identity marks instead of status signals.
var identityHues = [identityPaletteSize]float32{20, 75, 145, 195, 255, 310}

func deriveIdentityPalette(dark bool, surfaces []style.Color) [identityPaletteSize]style.Color {
	var out [identityPaletteSize]style.Color
	lightness, chroma := float32(0.52), float32(0.055)
	if dark {
		lightness, chroma = 0.76, 0.05
	}
	for i, h := range identityHues {
		col := style.Oklch(lightness, chroma, h).SRGB().Alpha(1.0)
		out[i] = ensureContrastOnSurfaces(col, surfaces, dark, wcagAAMinContrast, false)
	}
	return out
}

func deriveOpticalTextMutedForSurfaces(primary style.Color, surfaces []style.Color, dark bool) style.Color {
	if len(surfaces) == 0 {
		return primary.SRGB().Alpha(1.0)
	}
	worst := surfaces[0]
	worstRatio := ContrastRatio(primary, worst)
	for _, s := range surfaces[1:] {
		if r := ContrastRatio(primary, s); r < worstRatio {
			worstRatio = r
			worst = s
		}
	}
	cand := DeriveOpticalTextMuted(primary, worst, dark)
	return ensureContrastOnSurfaces(cand, surfaces, dark, wcagAAMinContrast, false)
}

func ensureContrastOnSurfaces(fg style.Color, surfaces []style.Color, dark bool, minRatio float64, checkPill bool) style.Color {
	pillAlpha := float32(0)
	if checkPill {
		pillAlpha = 0.14
	}
	return ensureContrastOnSurfacesWithPillAlpha(fg, surfaces, dark, minRatio, pillAlpha)
}

func ensureContrastOnSurfacesWithPillAlpha(fg style.Color, surfaces []style.Color, dark bool, minRatio float64, pillAlpha float32) style.Color {
	base := fg.SRGB().Alpha(1.0)
	if len(surfaces) == 0 {
		return base
	}
	meetsAll := func(c style.Color) bool {
		for _, bg := range surfaces {
			if ContrastRatio(c, bg) < minRatio {
				return false
			}
			if pillAlpha > 0 {
				pillBg := BlendOver(c.Alpha(pillAlpha), bg)
				if ContrastRatio(c, pillBg) < minRatio {
					return false
				}
			}
		}
		return true
	}
	if meetsAll(base) {
		return base
	}
	target := neutralInkDark()
	if dark {
		target = neutralInkLight()
	}
	for step := 1; step <= 100; step++ {
		t := float32(step) / 100.0
		cand := base.MixOklab(target, t).SRGB().Alpha(1.0)
		if meetsAll(cand) {
			return cand
		}
	}
	return target
}

// BlendOver composites fg (with straight alpha) over opaque bg.
func BlendOver(fg, bg style.Color) style.Color {
	return fg.Over(bg)
}

// ContrastRatio computes the WCAG 2.1 contrast ratio between fg and bg (1.0..21.0).
func ContrastRatio(fg, bg style.Color) float64 {
	if fg.A < 255 {
		fg = fg.Over(bg)
	}
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	hi := max(l1, l2)
	lo := min(l1, l2)
	return (hi + 0.05) / (lo + 0.05)
}

// neutralInkDark is the deepest neutral ink of the design system (Zeron zinc-950,
// #09090B): the text colour design/tokens.json assigns to ink on light filled
// neutrals (buttons.dark_primary_text), reused for every "darkest ink" need.
func neutralInkDark() style.Color {
	return style.Hex(GeneratedMetrics().Buttons.DarkPrimaryText)
}

// neutralInkLight is the paper-white ink used on dark filled neutrals
// (buttons.light_primary_text, pure #FFFFFF).
func neutralInkLight() style.Color {
	return style.Hex(GeneratedMetrics().Buttons.LightPrimaryText)
}

// scrimInk is the ink base of drop/backdrop scrims, shared with mobile:
// dark themes use the deepest neutral (buttons.dark_primary_text, #09090B),
// light themes the primary-fill ink (buttons.light_primary_bg, #18181B), so a
// dimmed canvas stays on the Zeron cool ramp instead of a pure-black wash.
func scrimInk(dark bool) style.Color {
	if dark {
		return neutralInkDark()
	}
	return style.Hex(GeneratedMetrics().Buttons.LightPrimaryBg)
}

// ContrastInk returns either the deep neutral ink (neutralInkDark, #09090B) or
// paper white (neutralInkLight, #FFFFFF), selecting whichever achieves higher
// WCAG 2.1 contrast against bg.
func ContrastInk(bg style.Color) style.Color {
	dark := neutralInkDark()
	light := neutralInkLight()
	if ContrastRatio(dark, bg) >= ContrastRatio(light, bg) {
		return dark
	}
	return light
}

// EffectiveFlashLabelFg returns spec.FlashLabelFg if it meets WCAG AA (>= 4.5:1)
// against spec.FlashLabelBg, otherwise falling back to ContrastInk(spec.FlashLabelBg).
func EffectiveFlashLabelFg(spec ThemeSpec) style.Color {
	if spec.FlashLabelFg.A > 0 && ContrastRatio(spec.FlashLabelFg, spec.FlashLabelBg) >= 4.5 {
		return spec.FlashLabelFg
	}
	return ContrastInk(spec.FlashLabelBg)
}

// VisualSelectionBg returns the translucent Visual-mode selection fill (22% alpha)
// calibrated so primary text over Surface and ComposerBg meets WCAG 2.1 AA (>= 4.5:1)
// across all built-in themes.
func VisualSelectionBg(spec ThemeSpec) style.Color {
	return spec.StatusVisual.Alpha(0.22)
}

func relativeLuminance(c style.Color) float64 {
	srgb := c.SRGB()
	lin := func(u uint8) float64 {
		v := float64(u) / 255.0
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(srgb.R) + 0.7152*lin(srgb.G) + 0.0722*lin(srgb.B)
}

func mustGeneratedThemePalette(id string) GeneratedThemePalette {
	p, ok := GeneratedThemePaletteByID(id)
	if !ok {
		panic("gui: missing generated theme palette " + id)
	}
	return p
}

func uiThemeFromGeneratedPalette(p GeneratedThemePalette, radius float32) ui.Theme {
	var base *ui.Theme
	if p.Dark {
		base = ui.DarkTheme()
	} else {
		base = ui.LightTheme()
	}
	t := *base.WithAccent(style.Hex(p.Accent))
	t.AccentText = ContrastInk(t.Accent)
	t.Background = style.Hex(p.Background)
	t.Surface = style.Hex(p.Surface)
	t.SurfaceHover = style.Hex(p.SurfaceHover)
	t.Border = style.Hex(p.BorderSubtle)
	t.Text = style.Hex(p.Text)
	t.TextMuted = style.Hex(p.TextMuted)
	t.SurfacePressed = deriveSurfacePressed(t.SurfaceHover, t.Text)
	t.Radius = radius
	t.Spacing = 3
	t.Font = platformDefaultUIFont()
	t.InactiveAccent = t.Accent
	return t
}

func buildSkeinDark() ThemeSpec {
	p := mustGeneratedThemePalette("skein_dark")
	t := uiThemeFromGeneratedPalette(p, 8)
	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     style.Hex(p.InsetFrameBg),
			PopoverBg:        style.Hex(p.PopoverBg),
			MenuSelectedBg:   style.Hex(p.Text).Alpha(0.10),
			SliderTrackBg:    style.Hex(p.SliderTrackBg),
			StatusBackground: style.Hex(p.StatusBackground),
			EffortLow:        style.Hex(p.EffortLow),
			EffortMedium:   style.Hex(p.EffortMedium),
			EffortHigh:     style.Hex(p.EffortHigh),
			EffortMax:      style.Hex(p.EffortMax),
			Colleague1:     style.Hex(p.Colleague1),
			Colleague2:     style.Hex(p.Colleague2),
			Colleague3:     style.Hex(p.Colleague3),
			Colleague4:     style.Hex(p.Colleague4),
		},
		SidebarBg:         style.Hex(p.SurfaceInset),
		HeaderBg:          style.Hex(p.HeaderBg),
		ComposerBg:        style.Hex(p.ComposerBg),
		StatusNormal:      style.Hex("#4f46e5"),
		StatusInsert:      style.Hex("#10b981"),
		StatusTerm:        style.Hex("#f59e0b"),
		StatusVisual:      style.Hex(p.StatusSteer),
		StatusCommand:     style.Hex(p.StatusRelay),
		StatusOverlay:     style.Hex(p.StatusInfo),
		StatusPillText:    neutralInkLight(),
		FlashLabelBg:      style.Hex("#f59e0b"),
		FlashLabelFg:      style.Hex(p.AccentText),
		BadgeSuccess:      style.Hex(p.BadgeSuccess),
		BadgeWarning:      style.Hex(p.BadgeWarning),
		BadgeAddition:     style.Hex(p.BadgeAddition),
		BadgeDeletion:     style.Hex(p.BadgeDeletion),
		FocusNormal:       style.Hex(p.Accent),
		SearchHighlightBg: style.Hex("#f59e0b").Alpha(0.22),
		Transparent:       style.RGBA(0, 0, 0, 0),
	})
}

func buildEverforest() ThemeSpec {
	p := mustGeneratedThemePalette("everforest")
	t := uiThemeFromGeneratedPalette(p, 8)
	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     style.Hex(p.InsetFrameBg),
			PopoverBg:        style.Hex(p.PopoverBg),
			MenuSelectedBg:   style.Hex(p.Text).Alpha(0.08),
			SliderTrackBg:    style.Hex(p.SliderTrackBg),
			StatusBackground: style.Hex(p.StatusBackground),
			EffortLow:        style.Hex(p.EffortLow),
			EffortMedium:   style.Hex(p.EffortMedium),
			EffortHigh:     style.Hex(p.EffortHigh),
			EffortMax:      style.Hex(p.EffortMax),
			Colleague1:     style.Hex(p.Colleague1),
			Colleague2:     style.Hex(p.Colleague2),
			Colleague3:     style.Hex(p.Colleague3),
			Colleague4:     style.Hex(p.Colleague4),
		},
		SidebarBg:         style.Hex(p.SurfaceInset),
		HeaderBg:          style.Hex(p.HeaderBg),
		ComposerBg:        style.Hex(p.ComposerBg),
		StatusNormal:      style.Hex(p.EffortMedium),
		StatusInsert:      style.Hex("#83c092"),
		StatusTerm:        style.Hex(p.BadgeWarning),
		StatusVisual:      style.Hex("#d699b6"),
		StatusCommand:     style.Hex("#a7c080"),
		StatusOverlay:     style.Hex(p.EffortMax),
		StatusPillText:    style.Hex(p.SurfaceInset),
		FlashLabelBg:      style.Hex(p.EffortMax),
		FlashLabelFg:      style.Hex(p.SurfaceInset),
		BadgeSuccess:      style.Hex(p.BadgeSuccess),
		BadgeWarning:      style.Hex(p.BadgeWarning),
		BadgeAddition:     style.Hex(p.BadgeAddition),
		BadgeDeletion:     style.Hex(p.BadgeDeletion),
		FocusNormal:       style.Hex(p.EffortMedium),
		SearchHighlightBg: style.Hex(p.BadgeWarning).Alpha(0.20),
		Transparent:       style.RGBA(0, 0, 0, 0),
	})
}

func buildGruvbox() ThemeSpec {
	p := mustGeneratedThemePalette("gruvbox")
	t := uiThemeFromGeneratedPalette(p, 8)
	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     style.Hex(p.InsetFrameBg),
			PopoverBg:        style.Hex(p.PopoverBg),
			MenuSelectedBg:   style.Hex(p.Text).Alpha(0.10),
			SliderTrackBg:    style.Hex(p.SliderTrackBg),
			StatusBackground: style.Hex(p.StatusBackground),
			EffortLow:        style.Hex(p.EffortLow),
			EffortMedium:   style.Hex(p.EffortMedium),
			EffortHigh:     style.Hex(p.EffortHigh),
			EffortMax:      style.Hex(p.EffortMax),
			Colleague1:     style.Hex(p.Colleague1),
			Colleague2:     style.Hex(p.Colleague2),
			Colleague3:     style.Hex(p.Colleague3),
			Colleague4:     style.Hex(p.Colleague4),
		},
		SidebarBg:         style.Hex(p.SurfaceInset),
		HeaderBg:          style.Hex(p.HeaderBg),
		ComposerBg:        style.Hex(p.ComposerBg),
		StatusNormal:      style.Hex(p.EffortMedium),
		StatusInsert:      style.Hex(p.BadgeSuccess),
		StatusTerm:        style.Hex(p.EffortMax),
		StatusVisual:      style.Hex("#d3869b"),
		StatusCommand:     style.Hex(p.Accent),
		StatusOverlay:     style.Hex(p.Accent),
		StatusPillText:    style.Hex(p.Background),
		FlashLabelBg:      style.Hex("#fb4934"),
		FlashLabelFg:      style.Hex(p.Background),
		BadgeSuccess:      style.Hex(p.BadgeSuccess),
		BadgeWarning:      style.Hex(p.BadgeWarning),
		BadgeAddition:     style.Hex(p.BadgeAddition),
		BadgeDeletion:     style.Hex(p.BadgeDeletion),
		FocusNormal:       style.Hex(p.EffortMedium),
		SearchHighlightBg: style.Hex(p.Accent).Alpha(0.20),
		Transparent:       style.RGBA(0, 0, 0, 0),
	})
}

func buildSkeinLight() ThemeSpec {
	p := mustGeneratedThemePalette("skein_light")
	t := uiThemeFromGeneratedPalette(p, 8)
	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     style.Hex(p.InsetFrameBg),
			PopoverBg:        style.Hex(p.PopoverBg),
			MenuSelectedBg:   style.Hex(p.Text).Alpha(menuSelectedAlphaLight),
			SliderTrackBg:    style.Hex(p.SliderTrackBg),
			StatusBackground: style.Hex(p.StatusBackground),
			EffortLow:        style.Hex(p.EffortLow),
			EffortMedium:   style.Hex(p.EffortMedium),
			EffortHigh:     style.Hex(p.EffortHigh),
			EffortMax:      style.Hex(p.EffortMax),
			Colleague1:     style.Hex(p.Colleague1),
			Colleague2:     style.Hex(p.Colleague2),
			Colleague3:     style.Hex(p.Colleague3),
			Colleague4:     style.Hex(p.Colleague4),
		},
		SidebarBg:         style.Hex(p.SurfaceInset),
		HeaderBg:          style.Hex(p.HeaderBg),
		ComposerBg:        style.Hex(p.ComposerBg),
		StatusNormal:      style.Hex(p.Accent),
		StatusInsert:      style.Hex("#047857"),
		StatusTerm:        style.Hex("#b45309"),
		StatusVisual:      style.Hex(p.StatusSteer),
		StatusCommand:     style.Hex(p.EffortMedium),
		StatusOverlay:     style.Hex(p.StatusInfo),
		StatusPillText:    style.Hex(p.AccentText),
		FlashLabelBg:      style.Hex("#be123c"),
		FlashLabelFg:      style.Hex(p.AccentText),
		BadgeSuccess:      style.Hex(p.BadgeSuccess),
		BadgeWarning:      style.Hex(p.BadgeWarning),
		BadgeAddition:     style.Hex(p.BadgeAddition),
		BadgeDeletion:     style.Hex(p.BadgeDeletion),
		FocusNormal:       style.Hex(p.Accent),
		SearchHighlightBg: style.Hex("#f59e0b").Alpha(0.24),
		Transparent:       style.RGBA(0, 0, 0, 0),
	})
}

func buildDuskDark() ThemeSpec {
	p := mustGeneratedThemePalette("dusk_dark")
	accent := style.Hex(p.Accent)
	t := uiThemeFromGeneratedPalette(p, RadiusLG)

	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     style.Hex(p.InsetFrameBg),
			CardBg:           style.Hex(p.Surface),
			TrayBg:           style.Hex(p.SurfaceHover),
			PopoverBg:        style.Hex(p.PopoverBg),
			MenuSelectedBg:   style.Hex(p.Text).Alpha(0.09),
			SliderTrackBg:    style.Hex(p.SliderTrackBg),
			HairlineBorder:   style.Hex(p.BorderSubtle),
			ActiveBorder:     accent,
			DropScrim:        scrimInk(true).Alpha(0.44),
			BackdropScrim:    scrimInk(true).Alpha(0.58),
			ComposerShadow:   style.RGBA(0, 0, 0, 0.28),
			ModalShadow:      style.RGBA(0, 0, 0, 0.46),
			StatusWorking:    style.Hex(p.StatusInfo),
			StatusBackground: style.Hex(p.StatusBackground),
			StatusNeedsInput: style.Hex(p.BadgeWarning),
			StatusApproval:   style.Hex(p.BadgeWarning),
			StatusPlan:       accent,
			StatusDone:       style.Hex(p.BadgeSuccess),
			StatusFailed:     style.Hex(p.BadgeDeletion),
			EffortLow:        style.Hex(p.EffortLow),
			EffortMedium:     style.Hex(p.EffortMedium),
			EffortHigh:       style.Hex(p.EffortHigh),
			EffortMax:        style.Hex(p.EffortMax),
			Colleague1:       style.Hex(p.Colleague1),
			Colleague2:       style.Hex(p.Colleague2),
			Colleague3:       style.Hex(p.Colleague3),
			Colleague4:       style.Hex(p.Colleague4),
			GlyphStroke:      GlyphStrokeDark,
		},
		SidebarBg:         style.Hex(p.SurfaceInset),
		HeaderBg:          style.Hex(p.HeaderBg),
		ComposerBg:        style.Hex(p.ComposerBg),
		StatusNormal:      accent,
		StatusInsert:      style.Hex(p.BadgeSuccess),
		StatusTerm:        style.Hex(p.BadgeWarning),
		StatusVisual:      style.Hex(p.StatusSteer),
		StatusCommand:     style.Hex(p.StatusRelay),
		StatusOverlay:     style.Hex(p.StatusInfo),
		StatusPillText:    style.Hex(p.InsetFrameBg),
		FlashLabelBg:      style.Hex(p.BadgeWarning),
		FlashLabelFg:      style.Hex(p.InsetFrameBg),
		BadgeSuccess:      style.Hex(p.BadgeSuccess),
		BadgeWarning:      style.Hex(p.BadgeWarning),
		BadgeAddition:     style.Hex(p.BadgeAddition),
		BadgeDeletion:     style.Hex(p.BadgeDeletion),
		FocusNormal:       accent,
		SearchHighlightBg: style.Hex(p.BadgeWarning).Alpha(0.20),
		Transparent:       style.RGBA(0, 0, 0, 0),
	})
}

func buildDuskLight() ThemeSpec {
	p := mustGeneratedThemePalette("dusk_light")
	accent := style.Hex(p.Accent)
	t := uiThemeFromGeneratedPalette(p, RadiusLG)

	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     style.Hex(p.InsetFrameBg),
			CardBg:           style.Hex(p.Surface),
			TrayBg:           style.Hex(p.SurfaceHover),
			PopoverBg:        style.Hex(p.PopoverBg),
			MenuSelectedBg:   style.Hex(p.Text).Alpha(0.06),
			SliderTrackBg:    style.Hex(p.SliderTrackBg),
			HairlineBorder:   style.Hex(p.BorderSubtle),
			ActiveBorder:     accent,
			DropScrim:        scrimInk(false).Alpha(0.24),
			BackdropScrim:    scrimInk(false).Alpha(0.44),
			ComposerShadow:   style.RGBA(0, 0, 0, 0.10),
			ModalShadow:      style.RGBA(0, 0, 0, 0.18),
			StatusWorking:    style.Hex(p.StatusInfo),
			StatusBackground: style.Hex(p.StatusBackground),
			StatusNeedsInput: style.Hex(p.BadgeWarning),
			StatusApproval:   style.Hex(p.BadgeWarning),
			StatusPlan:       accent,
			StatusDone:       style.Hex(p.BadgeSuccess),
			StatusFailed:     style.Hex(p.BadgeDeletion),
			EffortLow:        style.Hex(p.EffortLow),
			EffortMedium:     style.Hex(p.EffortMedium),
			EffortHigh:       style.Hex(p.EffortHigh),
			EffortMax:        style.Hex(p.EffortMax),
			Colleague1:       style.Hex(p.Colleague1),
			Colleague2:       style.Hex(p.Colleague2),
			Colleague3:       style.Hex(p.Colleague3),
			Colleague4:       style.Hex(p.Colleague4),
			GlyphStroke:      GlyphStrokeLight,
		},
		SidebarBg:         style.Hex(p.SurfaceInset),
		HeaderBg:          style.Hex(p.HeaderBg),
		ComposerBg:        style.Hex(p.ComposerBg),
		StatusNormal:      accent,
		StatusInsert:      style.Hex(p.BadgeSuccess),
		StatusTerm:        style.Hex(p.BadgeWarning),
		StatusVisual:      style.Hex(p.StatusSteer),
		StatusCommand:     style.Hex(p.StatusRelay),
		StatusOverlay:     style.Hex(p.StatusInfo),
		StatusPillText:    style.Hex(p.AccentText),
		FlashLabelBg:      style.Hex("#9f1f3d"),
		FlashLabelFg:      style.Hex(p.AccentText),
		BadgeSuccess:      style.Hex(p.BadgeSuccess),
		BadgeWarning:      style.Hex(p.BadgeWarning),
		BadgeAddition:     style.Hex(p.BadgeAddition),
		BadgeDeletion:     style.Hex(p.BadgeDeletion),
		FocusNormal:       accent,
		SearchHighlightBg: style.Hex("#f59e0b").Alpha(0.22),
		Transparent:       style.RGBA(0, 0, 0, 0),
	})
}
