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
	base := fg.SRGB().Alpha(1.0)
	if len(surfaces) == 0 {
		return base
	}
	meetsAll := func(c ui.Color) bool {
		for _, bg := range surfaces {
			if ContrastRatio(c, bg) < minRatio {
				return false
			}
			if checkPill {
				pillBg := BlendOver(c.Alpha(0.14), bg)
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

func buildT3Dark() ThemeSpec {
	t := *ui.DarkTheme().WithAccent(ui.Hex("#939dff"))
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex("#0f1115")
	t.Surface = ui.Hex("#181b22")
	t.SurfaceHover = ui.Hex("#20242e")
	t.Border = ui.Hex("#272b36")
	t.Text = ui.Hex("#e6e9ef")
	t.TextMuted = ui.Hex("#949cb0")
	t.Radius = 8
	t.Spacing = 3
	t.InactiveAccent = t.Accent
	return finalizeThemeSpec(ThemeSpec{
		Name: "T3 Dark",
		Dark: true,
		UI:   &t,
		Tokens: SurfaceTokens{
			PopoverBg:      ui.Hex("#1c1f28"),
			MenuSelectedBg: ui.Hex("#e6e9ef").Alpha(0.10),
			SliderTrackBg:  ui.Hex("#111319"),
			EffortLow:      ui.Hex("#8c9bb0"),
			EffortMedium:   ui.Hex("#56b6e6"),
			EffortHigh:     ui.Hex("#f5b942"),
			EffortMax:      ui.Hex("#f07c65"),
		},
		SidebarBg:         ui.Hex("#0b0d11"),
		HeaderBg:          ui.Hex("#12151c"),
		ComposerBg:        ui.Hex("#171a23"),
		StatusNormal:      ui.Hex("#4f46e5"),
		StatusInsert:      ui.Hex("#10b981"),
		StatusTerm:        ui.Hex("#f59e0b"),
		StatusVisual:      ui.Hex("#c084fc"),
		StatusCommand:     ui.Hex("#22d3ee"),
		StatusOverlay:     ui.Hex("#60a5fa"),
		StatusPillText:    ui.Hex("#ffffff"),
		FlashLabelBg:      ui.Hex("#f59e0b"),
		FlashLabelFg:      ui.Hex("#0b0d11"),
		BadgeSuccess:      ui.Hex("#4ade80"),
		BadgeWarning:      ui.Hex("#fbbf24"),
		BadgeAddition:     ui.Hex("#34d399"),
		BadgeDeletion:     ui.Hex("#f87171"),
		FocusNormal:       ui.Hex("#939dff"),
		SearchHighlightBg: ui.Hex("#f59e0b").Alpha(0.22),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildEverforest() ThemeSpec {
	t := *ui.DarkTheme().WithAccent(ui.Hex("#b8d094"))
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex("#272e33")
	t.Surface = ui.Hex("#2e383c")
	t.SurfaceHover = ui.Hex("#374145")
	t.Border = ui.Hex("#414b50")
	t.Text = ui.Hex("#d8ccb2")
	t.TextMuted = ui.Hex("#a5b3a9")
	t.Radius = 8
	t.Spacing = 3
	t.InactiveAccent = t.Accent
	return finalizeThemeSpec(ThemeSpec{
		Name: "Everforest",
		Dark: true,
		UI:   &t,
		Tokens: SurfaceTokens{
			PopoverBg:      ui.Hex("#2d363b"),
			MenuSelectedBg: ui.Hex("#d8ccb2").Alpha(0.08),
			SliderTrackBg:  ui.Hex("#21282c"),
			EffortLow:      ui.Hex("#9da9a0"),
			EffortMedium:   ui.Hex("#7fbbb3"),
			EffortHigh:     ui.Hex("#dbbc7f"),
			EffortMax:      ui.Hex("#e69875"),
		},
		SidebarBg:         ui.Hex("#1e2326"),
		HeaderBg:          ui.Hex("#232a2e"),
		ComposerBg:        ui.Hex("#2e383c"),
		StatusNormal:      ui.Hex("#7fbbb3"),
		StatusInsert:      ui.Hex("#83c092"),
		StatusTerm:        ui.Hex("#dbbc7f"),
		StatusVisual:      ui.Hex("#d699b6"),
		StatusCommand:     ui.Hex("#a7c080"),
		StatusOverlay:     ui.Hex("#e69875"),
		StatusPillText:    ui.Hex("#1e2326"),
		FlashLabelBg:      ui.Hex("#e69875"),
		FlashLabelFg:      ui.Hex("#1e2326"),
		BadgeSuccess:      ui.Hex("#a7c080"),
		BadgeWarning:      ui.Hex("#dbbc7f"),
		BadgeAddition:     ui.Hex("#a7c080"),
		BadgeDeletion:     ui.Hex("#f59698"),
		FocusNormal:       ui.Hex("#7fbbb3"),
		SearchHighlightBg: ui.Hex("#dbbc7f").Alpha(0.20),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildGruvbox() ThemeSpec {
	t := *ui.DarkTheme().WithAccent(ui.Hex("#fabd2f"))
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex("#1d2021")
	t.Surface = ui.Hex("#282828")
	t.SurfaceHover = ui.Hex("#32302f")
	t.Border = ui.Hex("#3c3836")
	t.Text = ui.Hex("#ebdbb2")
	t.TextMuted = ui.Hex("#b5a692")
	t.Radius = 8
	t.Spacing = 3
	t.InactiveAccent = t.Accent
	return finalizeThemeSpec(ThemeSpec{
		Name: "Gruvbox",
		Dark: true,
		UI:   &t,
		Tokens: SurfaceTokens{
			PopoverBg:      ui.Hex("#2c2a29"),
			MenuSelectedBg: ui.Hex("#ebdbb2").Alpha(0.10),
			SliderTrackBg:  ui.Hex("#1b1d1e"),
			EffortLow:      ui.Hex("#a89984"),
			EffortMedium:   ui.Hex("#83a598"),
			EffortHigh:     ui.Hex("#fabd2f"),
			EffortMax:      ui.Hex("#fe8019"),
		},
		SidebarBg:         ui.Hex("#181a1b"),
		HeaderBg:          ui.Hex("#202223"),
		ComposerBg:        ui.Hex("#282828"),
		StatusNormal:      ui.Hex("#83a598"),
		StatusInsert:      ui.Hex("#b8bb26"),
		StatusTerm:        ui.Hex("#fe8019"),
		StatusVisual:      ui.Hex("#d3869b"),
		StatusCommand:     ui.Hex("#fabd2f"),
		StatusOverlay:     ui.Hex("#fabd2f"),
		StatusPillText:    ui.Hex("#1d2021"),
		FlashLabelBg:      ui.Hex("#fb4934"),
		FlashLabelFg:      ui.Hex("#1d2021"),
		BadgeSuccess:      ui.Hex("#b8bb26"),
		BadgeWarning:      ui.Hex("#fabd2f"),
		BadgeAddition:     ui.Hex("#b8bb26"),
		BadgeDeletion:     ui.Hex("#ff7466"),
		FocusNormal:       ui.Hex("#83a598"),
		SearchHighlightBg: ui.Hex("#fabd2f").Alpha(0.20),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildT3Light() ThemeSpec {
	t := *ui.LightTheme().WithAccent(ui.Hex("#4338ca"))
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex("#f8fafc")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#f1f5f9")
	t.Border = ui.Hex("#cbd5e1")
	t.Text = ui.Hex("#0f172a")
	t.TextMuted = ui.Hex("#475569")
	t.Radius = 8
	t.Spacing = 3
	t.InactiveAccent = t.Accent
	return finalizeThemeSpec(ThemeSpec{
		Name: "T3 Light",
		Dark: false,
		UI:   &t,
		Tokens: SurfaceTokens{
			PopoverBg:      ui.Hex("#ffffff"),
			MenuSelectedBg: ui.RGBA(15, 23, 42, 0.07),
			SliderTrackBg:  ui.Hex("#e8edf4"),
			EffortLow:      ui.Hex("#475569"),
			EffortMedium:   ui.Hex("#0369a1"),
			EffortHigh:     ui.Hex("#a15207"),
			EffortMax:      ui.Hex("#b93829"),
		},
		SidebarBg:         ui.Hex("#f1f5f9"),
		HeaderBg:          ui.Hex("#ffffff"),
		ComposerBg:        ui.Hex("#ffffff"),
		StatusNormal:      ui.Hex("#4338ca"),
		StatusInsert:      ui.Hex("#047857"),
		StatusTerm:        ui.Hex("#b45309"),
		StatusVisual:      ui.Hex("#7e22ce"),
		StatusCommand:     ui.Hex("#0369a1"),
		StatusOverlay:     ui.Hex("#1d4ed8"),
		StatusPillText:    ui.Hex("#ffffff"),
		FlashLabelBg:      ui.Hex("#be123c"),
		FlashLabelFg:      ui.Hex("#ffffff"),
		BadgeSuccess:      ui.Hex("#166534"),
		BadgeWarning:      ui.Hex("#92400e"),
		BadgeAddition:     ui.Hex("#166534"),
		BadgeDeletion:     ui.Hex("#b91c1c"),
		FocusNormal:       ui.Hex("#4338ca"),
		SearchHighlightBg: ui.Hex("#f59e0b").Alpha(0.24),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildZeronDark() ThemeSpec {
	accent := ui.Hex("#a890c4")
	t := *ui.DarkTheme().WithAccent(accent)
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex("#101014")
	t.Surface = ui.Hex("#16161b")
	t.SurfaceHover = ui.Hex("#1e1e25")
	t.Border = ui.Hex("#2a2a35")
	t.Text = ui.Hex("#ededef")
	t.TextMuted = DeriveOpticalTextMuted(t.Text, t.SurfaceHover, true)
	t.Radius = RadiusLG
	t.Spacing = 3
	t.InactiveAccent = t.Accent

	return finalizeThemeSpec(ThemeSpec{
		Name: "Zeron Dark",
		Dark: true,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     ui.Hex("#08080a"),
			CardBg:           ui.Hex("#16161b"),
			TrayBg:           ui.Hex("#1e1e25"),
			PopoverBg:        ui.Hex("#1c1c1f"),
			MenuSelectedBg:   ui.Hex("#ebebeb").Alpha(0.09),
			SliderTrackBg:    ui.Hex("#111114"),
			HairlineBorder:   ui.Hex("#282832"),
			ActiveBorder:     accent,
			DropScrim:        ui.RGBA(0, 0, 0, 0.44),
			BackdropScrim:    ui.RGBA(0, 0, 0, 0.58),
			ComposerShadow:   ui.RGBA(0, 0, 0, 0.28),
			ModalShadow:      ui.RGBA(0, 0, 0, 0.46),
			StatusWorking:    ui.Hex("#8ab4e8"),
			StatusNeedsInput: ui.Hex("#d9b56c"),
			StatusApproval:   ui.Hex("#d9b56c"),
			StatusPlan:       accent,
			StatusDone:       ui.Hex("#7bc49c"),
			StatusFailed:     ui.Hex("#e08289"),
			EffortLow:        ui.Hex("#88a0b8"),
			EffortMedium:     ui.Hex("#6db4cf"),
			EffortHigh:       ui.Hex("#d4a84f"),
			EffortMax:        ui.Hex("#e08360"),
			GlyphStroke:      GlyphStrokeDark,
		},
		SidebarBg:         ui.Hex("#0b0b0e"),
		HeaderBg:          ui.Hex("#131318"),
		ComposerBg:        ui.Hex("#18181f"),
		StatusNormal:      accent,
		StatusInsert:      ui.Hex("#7bc49c"),
		StatusTerm:        ui.Hex("#d9b56c"),
		StatusVisual:      ui.Hex("#c39bd3"),
		StatusCommand:     ui.Hex("#7ec4cf"),
		StatusOverlay:     ui.Hex("#8ab4e8"),
		StatusPillText:    ui.Hex("#08080a"),
		FlashLabelBg:      ui.Hex("#d9b56c"),
		FlashLabelFg:      ui.Hex("#08080a"),
		BadgeSuccess:      ui.Hex("#7bc49c"),
		BadgeWarning:      ui.Hex("#d9b56c"),
		BadgeAddition:     ui.Hex("#7bc49c"),
		BadgeDeletion:     ui.Hex("#e08289"),
		FocusNormal:       accent,
		SearchHighlightBg: ui.Hex("#d9b56c").Alpha(0.20),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}

func buildZeronLight() ThemeSpec {
	accent := ui.Hex("#6b46b5")
	t := *ui.LightTheme().WithAccent(accent)
	t.AccentText = ContrastInk(t.Accent)
	t.Background = ui.Hex("#f6f6f9")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#ececf2")
	t.Border = ui.Hex("#d2d2dc")
	t.Text = ui.Hex("#1b1b1d")
	t.TextMuted = DeriveOpticalTextMuted(t.Text, t.SurfaceHover, false)
	t.Radius = RadiusLG
	t.Spacing = 3
	t.InactiveAccent = t.Accent

	return finalizeThemeSpec(ThemeSpec{
		Name: "Zeron Light",
		Dark: false,
		UI:   &t,
		Tokens: SurfaceTokens{
			InsetFrameBg:     ui.Hex("#e8e8ee"),
			CardBg:           ui.Hex("#ffffff"),
			TrayBg:           ui.Hex("#ececf2"),
			PopoverBg:        ui.Hex("#ffffff"),
			MenuSelectedBg:   ui.RGBA(0, 0, 0, 0.06),
			SliderTrackBg:    ui.Hex("#eaeaf0"),
			HairlineBorder:   ui.Hex("#d4d4de"),
			ActiveBorder:     accent,
			DropScrim:        ui.RGBA(15, 23, 42, 0.24),
			BackdropScrim:    ui.RGBA(15, 23, 42, 0.44),
			ComposerShadow:   ui.RGBA(15, 23, 42, 0.10),
			ModalShadow:      ui.RGBA(15, 23, 42, 0.18),
			StatusWorking:    ui.Hex("#25589e"),
			StatusNeedsInput: ui.Hex("#8c5608"),
			StatusApproval:   ui.Hex("#8c5608"),
			StatusPlan:       accent,
			StatusDone:       ui.Hex("#1e6b48"),
			StatusFailed:     ui.Hex("#a82838"),
			EffortLow:        ui.Hex("#466280"),
			EffortMedium:     ui.Hex("#256b8a"),
			EffortHigh:       ui.Hex("#99620d"),
			EffortMax:        ui.Hex("#b44a22"),
			GlyphStroke:      GlyphStrokeLight,
		},
		SidebarBg:         ui.Hex("#eeeef3"),
		HeaderBg:          ui.Hex("#ffffff"),
		ComposerBg:        ui.Hex("#ffffff"),
		StatusNormal:      accent,
		StatusInsert:      ui.Hex("#1e6b48"),
		StatusTerm:        ui.Hex("#8c5608"),
		StatusVisual:      ui.Hex("#7a3fa0"),
		StatusCommand:     ui.Hex("#18647a"),
		StatusOverlay:     ui.Hex("#25589e"),
		StatusPillText:    ui.Hex("#ffffff"),
		FlashLabelBg:      ui.Hex("#9f1f3d"),
		FlashLabelFg:      ui.Hex("#ffffff"),
		BadgeSuccess:      ui.Hex("#1e6b48"),
		BadgeWarning:      ui.Hex("#8c5608"),
		BadgeAddition:     ui.Hex("#1e6b48"),
		BadgeDeletion:     ui.Hex("#a82838"),
		FocusNormal:       accent,
		SearchHighlightBg: ui.Hex("#f59e0b").Alpha(0.22),
		Transparent:       ui.RGBA(0, 0, 0, 0),
	})
}
