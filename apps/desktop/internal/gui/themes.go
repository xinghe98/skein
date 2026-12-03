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
	Name           string
	Dark           bool
	UI             *ui.Theme
	SidebarBg      ui.Color
	HeaderBg       ui.Color
	ComposerBg     ui.Color
	StatusNormal   ui.Color
	StatusInsert   ui.Color
	StatusTerm     ui.Color
	StatusVisual   ui.Color
	StatusCommand  ui.Color
	StatusOverlay  ui.Color
	StatusPillText ui.Color
	FlashLabelBg   ui.Color
	FlashLabelFg   ui.Color
	BadgeSuccess   ui.Color
	BadgeWarning   ui.Color
	BadgeAddition  ui.Color
	BadgeDeletion  ui.Color
}

type tomlThemeDoc struct {
	Name           string `toml:"name"`
	Dark           *bool  `toml:"dark"`
	Accent         string `toml:"accent"`
	Background     string `toml:"background"`
	Surface        string `toml:"surface"`
	SurfaceHover   string `toml:"surface_hover"`
	Border         string `toml:"border"`
	Text           string `toml:"text"`
	TextMuted      string `toml:"text_muted"`
	SidebarBg      string `toml:"sidebar_bg"`
	HeaderBg       string `toml:"header_bg"`
	ComposerBg     string `toml:"composer_bg"`
	StatusNormal   string `toml:"status_normal"`
	StatusInsert   string `toml:"status_insert"`
	StatusTerm     string `toml:"status_term"`
	StatusVisual   string `toml:"status_visual"`
	StatusCommand  string `toml:"status_command"`
	StatusOverlay  string `toml:"status_overlay"`
	StatusPillText string `toml:"status_pill_text"`
	FlashLabelBg   string `toml:"flash_label_bg"`
	FlashLabelFg   string `toml:"flash_label_fg"`
	BadgeSuccess   string `toml:"badge_success"`
	BadgeWarning   string `toml:"badge_warning"`
	BadgeAddition  string `toml:"badge_addition"`
	BadgeDeletion  string `toml:"badge_deletion"`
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

	if len(diags) > 0 {
		return ThemeSpec{}, diags
	}
	return spec, nil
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

// BuiltinThemes returns the four built-in themes defined in PLAN.md:
// T3 Dark, Everforest, Gruvbox, and T3 Light.
func BuiltinThemes() []ThemeSpec {
	return []ThemeSpec{
		buildT3Dark(),
		buildEverforest(),
		buildGruvbox(),
		buildT3Light(),
	}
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
	return ThemeSpec{
		Name:           "T3 Dark",
		Dark:           true,
		UI:             &t,
		SidebarBg:      ui.Hex("#0b0d11"),
		HeaderBg:       ui.Hex("#12151c"),
		ComposerBg:     ui.Hex("#171a23"),
		StatusNormal:   ui.Hex("#4f46e5"),
		StatusInsert:   ui.Hex("#10b981"),
		StatusTerm:     ui.Hex("#f59e0b"),
		StatusVisual:   ui.Hex("#c084fc"),
		StatusCommand:  ui.Hex("#22d3ee"),
		StatusOverlay:  ui.Hex("#60a5fa"),
		StatusPillText: ui.Hex("#ffffff"),
		FlashLabelBg:   ui.Hex("#f59e0b"),
		FlashLabelFg:   ui.Hex("#0b0d11"),
		BadgeSuccess:   ui.Hex("#4ade80"),
		BadgeWarning:   ui.Hex("#fbbf24"),
		BadgeAddition:  ui.Hex("#34d399"),
		BadgeDeletion:  ui.Hex("#f87171"),
	}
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
	return ThemeSpec{
		Name:           "Everforest",
		Dark:           true,
		UI:             &t,
		SidebarBg:      ui.Hex("#1e2326"),
		HeaderBg:       ui.Hex("#232a2e"),
		ComposerBg:     ui.Hex("#2e383c"),
		StatusNormal:   ui.Hex("#a7c080"),
		StatusInsert:   ui.Hex("#83c092"),
		StatusTerm:     ui.Hex("#dbbc7f"),
		StatusVisual:   ui.Hex("#d699b6"),
		StatusCommand:  ui.Hex("#7fbbb3"),
		StatusOverlay:  ui.Hex("#e69875"),
		StatusPillText: ui.Hex("#1e2326"),
		FlashLabelBg:   ui.Hex("#e69875"),
		FlashLabelFg:   ui.Hex("#1e2326"),
		BadgeSuccess:   ui.Hex("#a7c080"),
		BadgeWarning:   ui.Hex("#dbbc7f"),
		BadgeAddition:  ui.Hex("#a7c080"),
		BadgeDeletion:  ui.Hex("#f59698"),
	}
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
	return ThemeSpec{
		Name:           "Gruvbox",
		Dark:           true,
		UI:             &t,
		SidebarBg:      ui.Hex("#181a1b"),
		HeaderBg:       ui.Hex("#202223"),
		ComposerBg:     ui.Hex("#282828"),
		StatusNormal:   ui.Hex("#d79921"),
		StatusInsert:   ui.Hex("#b8bb26"),
		StatusTerm:     ui.Hex("#fe8019"),
		StatusVisual:   ui.Hex("#d3869b"),
		StatusCommand:  ui.Hex("#83a598"),
		StatusOverlay:  ui.Hex("#fabd2f"),
		StatusPillText: ui.Hex("#1d2021"),
		FlashLabelBg:   ui.Hex("#fb4934"),
		FlashLabelFg:   ui.Hex("#1d2021"),
		BadgeSuccess:   ui.Hex("#b8bb26"),
		BadgeWarning:   ui.Hex("#fabd2f"),
		BadgeAddition:  ui.Hex("#b8bb26"),
		BadgeDeletion:  ui.Hex("#ff7466"),
	}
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
	return ThemeSpec{
		Name:           "T3 Light",
		Dark:           false,
		UI:             &t,
		SidebarBg:      ui.Hex("#f1f5f9"),
		HeaderBg:       ui.Hex("#ffffff"),
		ComposerBg:     ui.Hex("#ffffff"),
		StatusNormal:   ui.Hex("#4338ca"),
		StatusInsert:   ui.Hex("#047857"),
		StatusTerm:     ui.Hex("#b45309"),
		StatusVisual:   ui.Hex("#7e22ce"),
		StatusCommand:  ui.Hex("#0369a1"),
		StatusOverlay:  ui.Hex("#1d4ed8"),
		StatusPillText: ui.Hex("#ffffff"),
		FlashLabelBg:   ui.Hex("#be123c"),
		FlashLabelFg:   ui.Hex("#ffffff"),
		BadgeSuccess:   ui.Hex("#166534"),
		BadgeWarning:   ui.Hex("#92400e"),
		BadgeAddition:  ui.Hex("#166534"),
		BadgeDeletion:  ui.Hex("#b91c1c"),
	}
}
