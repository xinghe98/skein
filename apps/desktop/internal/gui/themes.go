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
	"github.com/egoist/mygo/ui"
)

// ThemeSpec bundles a named MyGo *ui.Theme alongside semantic surface tokens
// used by T3 Code layout chrome (sidebar, floating composer, status bar).
type ThemeSpec struct {
	Name              string
	Dark              bool
	UI                *ui.Theme
	Tokens            SurfaceTokens
	SidebarBg         ui.Color
	HeaderBg          ui.Color
	ComposerBg        ui.Color
	StatusNormal      ui.Color
	StatusInsert      ui.Color
	StatusTerm        ui.Color
	StatusVisual      ui.Color
	StatusCommand     ui.Color
	StatusOverlay     ui.Color
	StatusPillText    ui.Color
	FlashLabelBg      ui.Color
	FlashLabelFg      ui.Color
	BadgeSuccess      ui.Color
	BadgeWarning      ui.Color
	BadgeAddition     ui.Color
	BadgeDeletion     ui.Color
	FocusNormal       ui.Color
	SearchHighlightBg ui.Color
	Transparent       ui.Color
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
		spec = buildT3Dark()
	} else {
		spec = buildT3Light()
	}

	name := strings.TrimSpace(doc.Name)
	if name == "" {
		base := filepath.Base(filePath)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	spec.Name = name
	spec.Dark = isDark

	uiTheme := *spec.UI
	applyColor := func(key, hexVal string, dst *ui.Color) {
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
	var sidebarHoverOverride, sidebarSelectedOverride ui.Color
	applyColor("sidebar_hover_bg", doc.SidebarHoverBg, &sidebarHoverOverride)
	applyColor("sidebar_selected_bg", doc.SidebarSelectedBg, &sidebarSelectedOverride)

	if strings.TrimSpace(doc.FocusNormal) != "" {
		applyColor("focus_normal", doc.FocusNormal, &spec.FocusNormal)
	} else if strings.TrimSpace(doc.StatusNormal) != "" && ContrastRatio(spec.StatusNormal, spec.ComposerBg) >= 3.0 {
		spec.FocusNormal = spec.StatusNormal
	} else {
		spec.FocusNormal = spec.UI.Accent
	}
	spec.Transparent = ui.RGBA(0, 0, 0, 0)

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

func parseHexColor(raw string) (ui.Color, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "#") {
		return ui.Color{}, errors.New("expected #RGB, #RRGGBB, or #RRGGBBAA")
	}
	hexPart := s[1:]
	switch len(hexPart) {
	case 3:
		r, err1 := strconv.ParseUint(strings.Repeat(hexPart[0:1], 2), 16, 8)
		g, err2 := strconv.ParseUint(strings.Repeat(hexPart[1:2], 2), 16, 8)
		b, err3 := strconv.ParseUint(strings.Repeat(hexPart[2:3], 2), 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return ui.Color{}, errors.New("invalid hex digits")
		}
		return ui.RGB(uint8(r), uint8(g), uint8(b)), nil
	case 6:
		v, err := strconv.ParseUint(hexPart, 16, 32)
		if err != nil {
			return ui.Color{}, errors.New("invalid hex digits")
		}
		return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), nil
	case 8:
		v, err := strconv.ParseUint(hexPart, 16, 32)
		if err != nil {
			return ui.Color{}, errors.New("invalid hex digits")
		}
		return ui.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(uint8(v))/255.0), nil
	default:
		return ui.Color{}, fmt.Errorf("unexpected hex length %d", len(hexPart))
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

// BuiltinThemes returns the six built-in themes in canonical order:
// T3 Dark (0), Everforest (1), Gruvbox (2), T3 Light (3), Zeron Dark (4), and Zeron Light (5).
func BuiltinThemes() []ThemeSpec {
	return []ThemeSpec{
		buildT3Dark(),
		buildEverforest(),
		buildGruvbox(),
		buildT3Light(),
		buildZeronDark(),
		buildZeronLight(),
	}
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
	tok := spec.Tokens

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
				tok.PopoverBg = ui.Hex("#1c1c1f")
			}
		} else {
			if u.Surface.A > 0 {
				tok.PopoverBg = u.Surface.SRGB().Alpha(1.0)
			} else {
				tok.PopoverBg = ui.Hex("#ffffff")
			}
		}
	}
	if tok.MenuSelectedBg.A == 0 {
		if spec.Dark {
			tok.MenuSelectedBg = ui.Hex("#ebebeb").Alpha(0.10)
		} else {
			tok.MenuSelectedBg = ui.RGBA(15, 23, 42, 0.07)
		}
	}
	if tok.SliderTrackBg.A == 0 {
		if spec.Dark {
			if u.Background.A > 0 {
				tok.SliderTrackBg = u.Background.MixOklab(ui.Hex("#000000"), 0.25).SRGB().Alpha(1.0)
			} else {
				tok.SliderTrackBg = ui.Hex("#111114")
			}
		} else {
			if u.Surface.A > 0 && u.Border.A > 0 {
				tok.SliderTrackBg = u.Surface.MixOklab(u.Border, 0.35).SRGB().Alpha(1.0)
			} else {
				tok.SliderTrackBg = ui.Hex("#eaeaf0")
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
			tok.DropScrim = ui.RGBA(0, 0, 0, 0.42)
		} else {
			tok.DropScrim = ui.RGBA(15, 23, 42, 0.24)
		}
	}
	if tok.BackdropScrim.A == 0 {
		if spec.Dark {
			tok.BackdropScrim = ui.RGBA(0, 0, 0, 0.56)
		} else {
			tok.BackdropScrim = ui.RGBA(15, 23, 42, 0.44)
		}
	}
	if tok.ComposerShadow.A == 0 {
		if spec.Dark {
			tok.ComposerShadow = ui.RGBA(0, 0, 0, 0.26)
		} else {
			tok.ComposerShadow = ui.RGBA(15, 23, 42, 0.10)
		}
	}
	if tok.ModalShadow.A == 0 {
		if spec.Dark {
			tok.ModalShadow = ui.RGBA(0, 0, 0, 0.44)
		} else {
			tok.ModalShadow = ui.RGBA(15, 23, 42, 0.18)
		}
	}

	rawSurfaces := []ui.Color{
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
	surfaces := make([]ui.Color, 0, len(rawSurfaces))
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

	tok.StatusWorking = ensureContrastOnSurfaces(tok.StatusWorking, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusNeedsInput = ensureContrastOnSurfaces(tok.StatusNeedsInput, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusApproval = ensureContrastOnSurfaces(tok.StatusApproval, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusPlan = ensureContrastOnSurfaces(tok.StatusPlan, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusDone = ensureContrastOnSurfaces(tok.StatusDone, surfaces, spec.Dark, wcagAAMinContrast, true)
	tok.StatusFailed = ensureContrastOnSurfaces(tok.StatusFailed, surfaces, spec.Dark, wcagAAMinContrast, true)
	if spec.ComposerBg.A > 0 {
		tok.StatusFailed = ensureContrastOnSurfacesWithPillAlpha(
			tok.StatusFailed,
			[]ui.Color{spec.ComposerBg.SRGB().Alpha(1.0)},
			spec.Dark,
			wcagAAMinContrast,
			0.22,
		)
	}

	if tok.EffortLow.A == 0 {
		if spec.Dark {
			tok.EffortLow = ui.Hex("#8c9bb0")
		} else {
			tok.EffortLow = ui.Hex("#475569")
		}
	}
	if tok.EffortMedium.A == 0 {
		if spec.Dark {
			tok.EffortMedium = ui.Hex("#56b6e6")
		} else {
			tok.EffortMedium = ui.Hex("#0369a1")
		}
	}
	if tok.EffortHigh.A == 0 {
		if spec.Dark {
			tok.EffortHigh = ui.Hex("#f5b942")
		} else {
			tok.EffortHigh = ui.Hex("#a15207")
		}
	}
	if tok.EffortMax.A == 0 {
		if spec.Dark {
			tok.EffortMax = ui.Hex("#f07c65")
		} else {
			tok.EffortMax = ui.Hex("#b93829")
		}
	}
	effortSurfaces := []ui.Color{
		tok.PopoverBg.SRGB().Alpha(1.0),
		tok.SliderTrackBg.SRGB().Alpha(1.0),
	}
	tok.EffortLow = ensureContrastOnSurfaces(tok.EffortLow, effortSurfaces, spec.Dark, wcagAAMinContrast, false)
	tok.EffortMedium = ensureContrastOnSurfaces(tok.EffortMedium, effortSurfaces, spec.Dark, wcagAAMinContrast, false)
	tok.EffortHigh = ensureContrastOnSurfaces(tok.EffortHigh, effortSurfaces, spec.Dark, wcagAAMinContrast, false)
	tok.EffortMax = ensureContrastOnSurfaces(tok.EffortMax, effortSurfaces, spec.Dark, wcagAAMinContrast, false)

	if tok.GlyphStroke <= 0 {
		tok.GlyphStroke = GlyphStrokeWeight(spec.Dark)
	}

	// Zeron monochrome primary & secondary button tokens (single-source from design/tokens.json).
	btnSpec := GeneratedMetrics().Buttons
	if tok.PrimaryBtnBg.A == 0 {
		if spec.Dark {
			tok.PrimaryBtnBg = ui.Hex(btnSpec.DarkPrimaryBg)
			tok.PrimaryBtnHoverBg = ui.Hex(btnSpec.DarkPrimaryHoverBg)
			tok.PrimaryBtnActiveBg = ui.Hex(btnSpec.DarkPrimaryActiveBg)
			tok.PrimaryBtnText = ui.Hex(btnSpec.DarkPrimaryText)
		} else {
			tok.PrimaryBtnBg = ui.Hex(btnSpec.LightPrimaryBg)
			tok.PrimaryBtnHoverBg = ui.Hex(btnSpec.LightPrimaryHoverBg)
			tok.PrimaryBtnActiveBg = ui.Hex(btnSpec.LightPrimaryActiveBg)
			tok.PrimaryBtnText = ui.Hex(btnSpec.LightPrimaryText)
		}
	}
	if tok.SecondaryBtnBg.A == 0 {
		if spec.Dark {
			tint := ui.Hex(btnSpec.DarkSecondaryTint)
			tok.SecondaryBtnBg = tint.Alpha(btnSpec.DarkSecondaryAlpha)
			tok.SecondaryBtnHover = tint.Alpha(btnSpec.DarkSecondaryHoverAlpha)
			tok.SecondaryBtnActive = tint.Alpha(btnSpec.DarkSecondaryActiveAlpha)
		} else {
			tint := ui.Hex(btnSpec.LightSecondaryTint)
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
	flatHover, flatSelected := deriveSidebarRowState(flatSidebar, u.Text)
	if tok.SidebarHoverBg.A == 0 {
		tok.SidebarHoverBg = flatHover
	}
	if tok.SidebarSelectedBg.A == 0 {
		tok.SidebarSelectedBg = flatSelected
	}
	if tok.InsetSidebarHoverBg.A == 0 || tok.InsetSidebarSelectedBg.A == 0 {
		insetHover, insetSelected := deriveSidebarRowState(tok.CardBg, u.Text)
		if tok.InsetSidebarHoverBg.A == 0 {
			tok.InsetSidebarHoverBg = insetHover
		}
		if tok.InsetSidebarSelectedBg.A == 0 {
			tok.InsetSidebarSelectedBg = insetSelected
		}
	}

	if tok.IdentityPalette[0].A == 0 {
		tok.IdentityPalette = deriveIdentityPalette(spec.Dark, []ui.Color{
			flatSidebar.SRGB().Alpha(1.0),
			tok.CardBg.SRGB().Alpha(1.0),
		})
	}
	if spec.FocusNormal.A == 0 {
		spec.FocusNormal = u.Accent
	}
	if spec.SearchHighlightBg.A == 0 {
		spec.SearchHighlightBg = ui.Hex("#f59e0b").Alpha(0.22)
	}
	spec.Transparent = ui.RGBA(0, 0, 0, 0)

	spec.Tokens = tok
	return spec
}

// deriveSidebarRowState pushes the actual sidebar surface toward Text in Oklab
// until each step reaches its WCAG contrast target. Light themes therefore
// darken and dark themes lighten, both steps in the same direction.
func deriveSidebarRowState(surface, text ui.Color) (hover, selected ui.Color) {
	base := surface.SRGB().Alpha(1.0)
	hover = mixTowardContrast(base, text, sidebarHoverContrastTarget)
	selected = mixTowardContrast(base, text, sidebarSelectedContrastTarget)
	return hover, selected
}

func mixTowardContrast(base, toward ui.Color, target float64) ui.Color {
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
func sidebarRowStateBg(spec ThemeSpec, insetCards bool) (hover, selected ui.Color) {
	if insetCards {
		return spec.Tokens.InsetSidebarHoverBg, spec.Tokens.InsetSidebarSelectedBg
	}
	return spec.Tokens.SidebarHoverBg, spec.Tokens.SidebarSelectedBg
}

// identityHues are six evenly spread categorical hues (rose, sand, sage,
// teal, slate, mauve) rendered at low Oklch chroma so project badges read as
// quiet identity marks instead of status signals.
var identityHues = [identityPaletteSize]float32{20, 75, 145, 195, 255, 310}

func deriveIdentityPalette(dark bool, surfaces []ui.Color) [identityPaletteSize]ui.Color {
	var out [identityPaletteSize]ui.Color
	lightness, chroma := float32(0.52), float32(0.055)
	if dark {
		lightness, chroma = 0.76, 0.05
	}
	for i, h := range identityHues {
		col := ui.Oklch(lightness, chroma, h).SRGB().Alpha(1.0)
		out[i] = ensureContrastOnSurfaces(col, surfaces, dark, wcagAAMinContrast, false)
	}
	return out
}

func deriveOpticalTextMutedForSurfaces(primary ui.Color, surfaces []ui.Color, dark bool) ui.Color {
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

func ensureContrastOnSurfaces(fg ui.Color, surfaces []ui.Color, dark bool, minRatio float64, checkPill bool) ui.Color {
	pillAlpha := float32(0)
	if checkPill {
		pillAlpha = 0.14
	}
	return ensureContrastOnSurfacesWithPillAlpha(fg, surfaces, dark, minRatio, pillAlpha)
}

func ensureContrastOnSurfacesWithPillAlpha(fg ui.Color, surfaces []ui.Color, dark bool, minRatio float64, pillAlpha float32) ui.Color {
	base := fg.SRGB().Alpha(1.0)
	if len(surfaces) == 0 {
		return base
	}
	meetsAll := func(c ui.Color) bool {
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
	target := ui.Hex("#0b0d11")
	if dark {
		target = ui.Hex("#ffffff")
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
func BlendOver(fg, bg ui.Color) ui.Color {
	return fg.Over(bg)
}

// ContrastRatio computes the WCAG 2.1 contrast ratio between fg and bg (1.0..21.0).
func ContrastRatio(fg, bg ui.Color) float64 {
	if fg.A < 255 {
		fg = fg.Over(bg)
	}
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	hi := max(l1, l2)
	lo := min(l1, l2)
	return (hi + 0.05) / (lo + 0.05)
}

// ContrastInk returns either deep ink (#0b0d11) or pure white (#ffffff),
// selecting whichever achieves higher WCAG 2.1 contrast against bg.
func ContrastInk(bg ui.Color) ui.Color {
	dark := ui.Hex("#0b0d11")
	light := ui.Hex("#ffffff")
	if ContrastRatio(dark, bg) >= ContrastRatio(light, bg) {
		return dark
	}
	return light
}

// EffectiveFlashLabelFg returns spec.FlashLabelFg if it meets WCAG AA (>= 4.5:1)
// against spec.FlashLabelBg, otherwise falling back to ContrastInk(spec.FlashLabelBg).
func EffectiveFlashLabelFg(spec ThemeSpec) ui.Color {
	if spec.FlashLabelFg.A > 0 && ContrastRatio(spec.FlashLabelFg, spec.FlashLabelBg) >= 4.5 {
		return spec.FlashLabelFg
	}
	return ContrastInk(spec.FlashLabelBg)
}

// VisualSelectionBg returns the translucent Visual-mode selection fill (22% alpha)
// calibrated so primary text over Surface and ComposerBg meets WCAG 2.1 AA (>= 4.5:1)
// across all built-in themes.
func VisualSelectionBg(spec ThemeSpec) ui.Color {
	return spec.StatusVisual.Alpha(0.22)
}

func relativeLuminance(c ui.Color) float64 {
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
	t := *base.WithAccent(ui.Hex(p.Accent))
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex(p.Background)
	t.Surface = ui.Hex(p.Surface)
	t.SurfaceHover = ui.Hex(p.SurfaceHover)
	t.Border = ui.Hex(p.BorderSubtle)
	t.Text = ui.Hex(p.Text)
	t.TextMuted = ui.Hex(p.TextMuted)
	t.Radius = radius
	t.Spacing = 3
	t.InactiveAccent = t.Accent
	return t
}

func buildT3Dark() ThemeSpec {
	p := mustGeneratedThemePalette("t3_dark")
	t := uiThemeFromGeneratedPalette(p, 8)
	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:   ui.Hex(p.InsetFrameBg),
			PopoverBg:      ui.Hex(p.PopoverBg),
			MenuSelectedBg: ui.Hex(p.Text).Alpha(0.10),
			SliderTrackBg:  ui.Hex(p.SliderTrackBg),
			EffortLow:      ui.Hex(p.EffortLow),
			EffortMedium:   ui.Hex(p.EffortMedium),
			EffortHigh:     ui.Hex(p.EffortHigh),
			EffortMax:      ui.Hex(p.EffortMax),
		},
		SidebarBg:         ui.Hex(p.SurfaceInset),
		HeaderBg:          ui.Hex(p.HeaderBg),
		ComposerBg:        ui.Hex(p.ComposerBg),
		StatusNormal:      ui.Hex("#4f46e5"),
		StatusInsert:      ui.Hex("#10b981"),
		StatusTerm:        ui.Hex("#f59e0b"),
		StatusVisual:      ui.Hex(p.StatusSteer),
		StatusCommand:     ui.Hex(p.StatusRelay),
		StatusOverlay:     ui.Hex(p.StatusInfo),
		StatusPillText:    ui.Hex("#ffffff"),
		FlashLabelBg:      ui.Hex("#f59e0b"),
		FlashLabelFg:      ui.Hex(p.AccentText),
		BadgeSuccess:      ui.Hex(p.BadgeSuccess),
		BadgeWarning:      ui.Hex(p.BadgeWarning),
		BadgeAddition:     ui.Hex(p.BadgeAddition),
		BadgeDeletion:     ui.Hex(p.BadgeDeletion),
		FocusNormal:       ui.Hex(p.Accent),
		SearchHighlightBg: ui.Hex("#f59e0b").Alpha(0.22),
		Transparent:       ui.RGBA(0, 0, 0, 0),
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
			InsetFrameBg:   ui.Hex(p.InsetFrameBg),
			PopoverBg:      ui.Hex(p.PopoverBg),
			MenuSelectedBg: ui.Hex(p.Text).Alpha(0.08),
			SliderTrackBg:  ui.Hex(p.SliderTrackBg),
			EffortLow:      ui.Hex(p.EffortLow),
			EffortMedium:   ui.Hex(p.EffortMedium),
			EffortHigh:     ui.Hex(p.EffortHigh),
			EffortMax:      ui.Hex(p.EffortMax),
		},
		SidebarBg:         ui.Hex(p.SurfaceInset),
		HeaderBg:          ui.Hex(p.HeaderBg),
		ComposerBg:        ui.Hex(p.ComposerBg),
		StatusNormal:      ui.Hex(p.EffortMedium),
		StatusInsert:      ui.Hex("#83c092"),
		StatusTerm:        ui.Hex(p.BadgeWarning),
		StatusVisual:      ui.Hex("#d699b6"),
		StatusCommand:     ui.Hex("#a7c080"),
		StatusOverlay:     ui.Hex(p.EffortMax),
		StatusPillText:    ui.Hex(p.SurfaceInset),
		FlashLabelBg:      ui.Hex(p.EffortMax),
		FlashLabelFg:      ui.Hex(p.SurfaceInset),
		BadgeSuccess:      ui.Hex(p.BadgeSuccess),
		BadgeWarning:      ui.Hex(p.BadgeWarning),
		BadgeAddition:     ui.Hex(p.BadgeAddition),
		BadgeDeletion:     ui.Hex(p.BadgeDeletion),
		FocusNormal:       ui.Hex(p.EffortMedium),
		SearchHighlightBg: ui.Hex(p.BadgeWarning).Alpha(0.20),
		Transparent:       ui.RGBA(0, 0, 0, 0),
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
			InsetFrameBg:   ui.Hex(p.InsetFrameBg),
			PopoverBg:      ui.Hex(p.PopoverBg),
			MenuSelectedBg: ui.Hex(p.Text).Alpha(0.10),
			SliderTrackBg:  ui.Hex(p.SliderTrackBg),
			EffortLow:      ui.Hex(p.EffortLow),
			EffortMedium:   ui.Hex(p.EffortMedium),
			EffortHigh:     ui.Hex(p.EffortHigh),
			EffortMax:      ui.Hex(p.EffortMax),
		},
		SidebarBg:         ui.Hex(p.SurfaceInset),
		HeaderBg:          ui.Hex(p.HeaderBg),
		ComposerBg:        ui.Hex(p.ComposerBg),
		StatusNormal:      ui.Hex(p.EffortMedium),
		StatusInsert:      ui.Hex(p.BadgeSuccess),
		StatusTerm:        ui.Hex(p.EffortMax),
		StatusVisual:      ui.Hex("#d3869b"),
		StatusCommand:     ui.Hex(p.Accent),
		StatusOverlay:     ui.Hex(p.Accent),
		StatusPillText:    ui.Hex(p.Background),
		FlashLabelBg:      ui.Hex("#fb4934"),
		FlashLabelFg:      ui.Hex(p.Background),
		BadgeSuccess:      ui.Hex(p.BadgeSuccess),
		BadgeWarning:      ui.Hex(p.BadgeWarning),
		BadgeAddition:     ui.Hex(p.BadgeAddition),
		BadgeDeletion:     ui.Hex(p.BadgeDeletion),
		FocusNormal:       ui.Hex(p.EffortMedium),
		SearchHighlightBg: ui.Hex(p.Accent).Alpha(0.20),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildT3Light() ThemeSpec {
	p := mustGeneratedThemePalette("t3_light")
	t := uiThemeFromGeneratedPalette(p, 8)
	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:   ui.Hex(p.InsetFrameBg),
			PopoverBg:      ui.Hex(p.PopoverBg),
			MenuSelectedBg: ui.RGBA(15, 23, 42, 0.07),
			SliderTrackBg:  ui.Hex(p.SliderTrackBg),
			EffortLow:      ui.Hex(p.EffortLow),
			EffortMedium:   ui.Hex(p.EffortMedium),
			EffortHigh:     ui.Hex(p.EffortHigh),
			EffortMax:      ui.Hex(p.EffortMax),
		},
		SidebarBg:         ui.Hex(p.SurfaceInset),
		HeaderBg:          ui.Hex(p.HeaderBg),
		ComposerBg:        ui.Hex(p.ComposerBg),
		StatusNormal:      ui.Hex(p.Accent),
		StatusInsert:      ui.Hex("#047857"),
		StatusTerm:        ui.Hex("#b45309"),
		StatusVisual:      ui.Hex(p.StatusSteer),
		StatusCommand:     ui.Hex(p.EffortMedium),
		StatusOverlay:     ui.Hex(p.StatusInfo),
		StatusPillText:    ui.Hex(p.AccentText),
		FlashLabelBg:      ui.Hex("#be123c"),
		FlashLabelFg:      ui.Hex(p.AccentText),
		BadgeSuccess:      ui.Hex(p.BadgeSuccess),
		BadgeWarning:      ui.Hex(p.BadgeWarning),
		BadgeAddition:     ui.Hex(p.BadgeAddition),
		BadgeDeletion:     ui.Hex(p.BadgeDeletion),
		FocusNormal:       ui.Hex(p.Accent),
		SearchHighlightBg: ui.Hex("#f59e0b").Alpha(0.24),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildZeronDark() ThemeSpec {
	p := mustGeneratedThemePalette("zeron_dark")
	accent := ui.Hex(p.Accent)
	t := uiThemeFromGeneratedPalette(p, RadiusLG)

	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     ui.Hex(p.InsetFrameBg),
			CardBg:           ui.Hex(p.Surface),
			TrayBg:           ui.Hex(p.SurfaceHover),
			PopoverBg:        ui.Hex(p.PopoverBg),
			MenuSelectedBg:   ui.Hex("#ebebeb").Alpha(0.09),
			SliderTrackBg:    ui.Hex(p.SliderTrackBg),
			HairlineBorder:   ui.Hex(p.BorderSubtle),
			ActiveBorder:     accent,
			DropScrim:        ui.RGBA(0, 0, 0, 0.44),
			BackdropScrim:    ui.RGBA(0, 0, 0, 0.58),
			ComposerShadow:   ui.RGBA(0, 0, 0, 0.28),
			ModalShadow:      ui.RGBA(0, 0, 0, 0.46),
			StatusWorking:    ui.Hex(p.StatusInfo),
			StatusNeedsInput: ui.Hex(p.BadgeWarning),
			StatusApproval:   ui.Hex(p.BadgeWarning),
			StatusPlan:       accent,
			StatusDone:       ui.Hex(p.BadgeSuccess),
			StatusFailed:     ui.Hex(p.BadgeDeletion),
			EffortLow:        ui.Hex(p.EffortLow),
			EffortMedium:     ui.Hex(p.EffortMedium),
			EffortHigh:       ui.Hex(p.EffortHigh),
			EffortMax:        ui.Hex(p.EffortMax),
			GlyphStroke:      GlyphStrokeDark,
		},
		SidebarBg:         ui.Hex(p.SurfaceInset),
		HeaderBg:          ui.Hex(p.HeaderBg),
		ComposerBg:        ui.Hex(p.ComposerBg),
		StatusNormal:      accent,
		StatusInsert:      ui.Hex(p.BadgeSuccess),
		StatusTerm:        ui.Hex(p.BadgeWarning),
		StatusVisual:      ui.Hex(p.StatusSteer),
		StatusCommand:     ui.Hex(p.StatusRelay),
		StatusOverlay:     ui.Hex(p.StatusInfo),
		StatusPillText:    ui.Hex(p.InsetFrameBg),
		FlashLabelBg:      ui.Hex(p.BadgeWarning),
		FlashLabelFg:      ui.Hex(p.InsetFrameBg),
		BadgeSuccess:      ui.Hex(p.BadgeSuccess),
		BadgeWarning:      ui.Hex(p.BadgeWarning),
		BadgeAddition:     ui.Hex(p.BadgeAddition),
		BadgeDeletion:     ui.Hex(p.BadgeDeletion),
		FocusNormal:       accent,
		SearchHighlightBg: ui.Hex(p.BadgeWarning).Alpha(0.20),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildZeronLight() ThemeSpec {
	p := mustGeneratedThemePalette("zeron_light")
	accent := ui.Hex(p.Accent)
	t := uiThemeFromGeneratedPalette(p, RadiusLG)

	return finalizeThemeSpec(ThemeSpec{
		Name: p.Name,
		Dark: p.Dark,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     ui.Hex(p.InsetFrameBg),
			CardBg:           ui.Hex(p.Surface),
			TrayBg:           ui.Hex(p.SurfaceHover),
			PopoverBg:        ui.Hex(p.PopoverBg),
			MenuSelectedBg:   ui.RGBA(0, 0, 0, 0.06),
			SliderTrackBg:    ui.Hex(p.SliderTrackBg),
			HairlineBorder:   ui.Hex(p.BorderSubtle),
			ActiveBorder:     accent,
			DropScrim:        ui.RGBA(15, 23, 42, 0.24),
			BackdropScrim:    ui.RGBA(15, 23, 42, 0.44),
			ComposerShadow:   ui.RGBA(15, 23, 42, 0.10),
			ModalShadow:      ui.RGBA(15, 23, 42, 0.18),
			StatusWorking:    ui.Hex(p.StatusInfo),
			StatusNeedsInput: ui.Hex(p.BadgeWarning),
			StatusApproval:   ui.Hex(p.BadgeWarning),
			StatusPlan:       accent,
			StatusDone:       ui.Hex(p.BadgeSuccess),
			StatusFailed:     ui.Hex(p.BadgeDeletion),
			EffortLow:        ui.Hex(p.EffortLow),
			EffortMedium:     ui.Hex(p.EffortMedium),
			EffortHigh:       ui.Hex(p.EffortHigh),
			EffortMax:        ui.Hex(p.EffortMax),
			GlyphStroke:      GlyphStrokeLight,
		},
		SidebarBg:         ui.Hex(p.SurfaceInset),
		HeaderBg:          ui.Hex(p.HeaderBg),
		ComposerBg:        ui.Hex(p.ComposerBg),
		StatusNormal:      accent,
		StatusInsert:      ui.Hex(p.BadgeSuccess),
		StatusTerm:        ui.Hex(p.BadgeWarning),
		StatusVisual:      ui.Hex(p.StatusSteer),
		StatusCommand:     ui.Hex(p.StatusRelay),
		StatusOverlay:     ui.Hex(p.StatusInfo),
		StatusPillText:    ui.Hex(p.AccentText),
		FlashLabelBg:      ui.Hex("#9f1f3d"),
		FlashLabelFg:      ui.Hex(p.AccentText),
		BadgeSuccess:      ui.Hex(p.BadgeSuccess),
		BadgeWarning:      ui.Hex(p.BadgeWarning),
		BadgeAddition:     ui.Hex(p.BadgeAddition),
		BadgeDeletion:     ui.Hex(p.BadgeDeletion),
		FocusNormal:       accent,
		SearchHighlightBg: ui.Hex("#f59e0b").Alpha(0.22),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}
