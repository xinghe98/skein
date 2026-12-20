package gui_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
)

// DesignTokenViolation records a raw color literal call outside permitted token files.
type DesignTokenViolation struct {
	File   string
	Line   int
	Column int
	Call   string
}

func (v DesignTokenViolation) String() string {
	return fmt.Sprintf("%s:%d:%d: raw %s(...) call (use ThemeSpec.Tokens or // design-lint:allow)",
		v.File, v.Line, v.Column, v.Call)
}

var defaultAllowedTokenFiles = map[string]bool{
	"themes.go": true,
	"tokens.go": true,
	"qr.go":     true,
}

var forbiddenRawColorFuncs = map[string]bool{
	"Hex":   true,
	"RGB":   true,
	"RGBA":  true,
	"Oklch": true,
}

// AuditDesignTokens scans all non-test *.go files in dir using go/parser + go/ast
// and flags raw ui.Hex/ui.RGB/ui.RGBA/ui.Oklch calls outside themes.go, tokens.go,
// qr.go, extraAllowedFiles, or lines carrying `// design-lint:allow`.
func AuditDesignTokens(dir string, extraAllowedFiles map[string]bool) ([]DesignTokenViolation, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var goFiles []string
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if defaultAllowedTokenFiles[name] || extraAllowedFiles[name] {
			continue
		}
		goFiles = append(goFiles, name)
	}
	sort.Strings(goFiles)

	fset := token.NewFileSet()
	var violations []DesignTokenViolation

	for _, name := range goFiles {
		fullPath := filepath.Join(dir, name)
		file, parseErr := parser.ParseFile(fset, fullPath, nil, parser.ParseComments)
		if parseErr != nil {
			return nil, fmt.Errorf("parse %s: %w", fullPath, parseErr)
		}

		// Identify local identifiers bound to github.com/egoist/mygo/ui or github.com/egoist/mygo/style.
		uiIdents := map[string]bool{}
		for _, imp := range file.Imports {
			impPath, unqErr := strconv.Unquote(imp.Path.Value)
			if unqErr != nil || (impPath != "github.com/egoist/mygo/ui" && impPath != "github.com/egoist/mygo/style") {
				continue
			}
			if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
				uiIdents[imp.Name.Name] = true
			} else if impPath == "github.com/egoist/mygo/style" {
				uiIdents["style"] = true
			} else {
				uiIdents["ui"] = true
			}
		}
		if len(uiIdents) == 0 {
			continue
		}

		allowedLines := map[int]bool{}
		for _, cg := range file.Comments {
			for _, cmt := range cg.List {
				if strings.Contains(cmt.Text, "design-lint:allow") {
					pos := fset.Position(cmt.Pos())
					allowedLines[pos.Line] = true
				}
			}
		}

		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok || !uiIdents[ident.Name] {
				return true
			}
			if !forbiddenRawColorFuncs[sel.Sel.Name] {
				return true
			}
			startPos := fset.Position(call.Pos())
			endPos := fset.Position(call.End())
			if allowedLines[startPos.Line] || allowedLines[endPos.Line] {
				return true
			}
			violations = append(violations, DesignTokenViolation{
				File:   name,
				Line:   startPos.Line,
				Column: startPos.Column,
				Call:   ident.Name + "." + sel.Sel.Name,
			})
			return true
		})
	}

	return violations, nil
}

func TestDesignSystemConcentricAndOpticalInvariants(t *testing.T) {
	// 1. Spacing & Radius scale monotonicity
	spacings := []float32{
		gui.SpaceHair, gui.Space1, gui.SpaceTight, gui.Space2,
		gui.SpaceSnug, gui.Space3, gui.Space4, gui.Space5, gui.Space6,
	}
	for i := 1; i < len(spacings); i++ {
		if spacings[i] <= spacings[i-1] {
			t.Fatalf("spacing scale not strictly increasing at %d: %v <= %v", i, spacings[i], spacings[i-1])
		}
	}
	radii := []float32{
		gui.RadiusSM, gui.RadiusMD, gui.RadiusLG, gui.RadiusXL,
		gui.RadiusCard, gui.RadiusComposer, gui.RadiusPill,
	}
	for i := 1; i < len(radii); i++ {
		if radii[i] <= radii[i-1] {
			t.Fatalf("radius scale not strictly increasing at %d: %v <= %v", i, radii[i], radii[i-1])
		}
	}

	// 2. Concentric corner invariant
	if got := gui.NestedRadius(gui.RadiusComposer, gui.Space1); got != 12 {
		t.Fatalf("NestedRadius(16, 4) = %v, want 12", got)
	}
	if got := gui.NestedRadius(gui.RadiusCard, gui.SpaceTight); got != 8 {
		t.Fatalf("NestedRadius(14, 6) = %v, want 8", got)
	}
	if got := gui.NestedRadius(gui.RadiusSM, gui.Space4); got != 0 {
		t.Fatalf("NestedRadius(4, 16) = %v, want 0 (clamped)", got)
	}
	if got := gui.NestedRadius(gui.RadiusPill, gui.Space4); got != gui.RadiusPill {
		t.Fatalf("NestedRadius(RadiusPill, 16) = %v, want RadiusPill (%v)", got, gui.RadiusPill)
	}
	if got := gui.NestedRadius(-4, 2); got != 0 {
		t.Fatalf("NestedRadius(-4, 2) = %v, want 0", got)
	}
	if got := gui.NestedRadius(gui.RadiusLG, -2); got != gui.RadiusLG {
		t.Fatalf("NestedRadius(8, -2) = %v, want 8", got)
	}

	// 3. EvenInset & telescoping ControlTrayWidth
	v, h := gui.EvenInset(gui.Space3)
	if v != gui.Space3 || h != gui.Space3 {
		t.Fatalf("EvenInset(12) = (%v, %v), want (12, 12)", v, h)
	}
	v0, h0 := gui.EvenInset(-5)
	if v0 != 0 || h0 != 0 {
		t.Fatalf("EvenInset(-5) = (%v, %v), want (0, 0)", v0, h0)
	}

	if got := gui.ControlTrayWidth(780, 0); got != 780 {
		t.Fatalf("ControlTrayWidth(780, 0) = %v, want 780", got)
	}
	if got := gui.ControlTrayWidth(780, 1); got != 756 {
		t.Fatalf("ControlTrayWidth(780, 1) = %v, want 756", got)
	}
	if got := gui.ControlTrayWidth(780, 2); got != 732 {
		t.Fatalf("ControlTrayWidth(780, 2) = %v, want 732", got)
	}
	if got := gui.ControlTrayWidth(780, 100); got != 240 {
		t.Fatalf("ControlTrayWidth(780, 100) = %v, want 240 (clamped floor)", got)
	}
	if got := gui.ControlTrayWidth(0, 1); got != 0 {
		t.Fatalf("ControlTrayWidth(0, 1) = %v, want 0", got)
	}

	// 3b. Prose > Composer column hierarchy & asymmetric hover-intent reveal timing
	genMetrics := gui.GeneratedMetrics()
	if gui.ProseMaxWidth != genMetrics.Layout.ProseMaxWidth {
		t.Fatalf("ProseMaxWidth = %v, want generated %v", gui.ProseMaxWidth, genMetrics.Layout.ProseMaxWidth)
	}
	if gui.ComposerMaxWidth != genMetrics.Layout.ComposerMaxWidth {
		t.Fatalf("ComposerMaxWidth = %v, want generated %v", gui.ComposerMaxWidth, genMetrics.Layout.ComposerMaxWidth)
	}
	if !(gui.ProseMaxWidth > gui.ComposerMaxWidth) {
		t.Fatalf("Design Rulebook hierarchy violated: ProseMaxWidth (%v) must be strictly > ComposerMaxWidth (%v)",
			gui.ProseMaxWidth, gui.ComposerMaxWidth)
	}
	wantEnter := time.Duration(genMetrics.Interaction.HoverEnterDelayMs) * time.Millisecond
	wantLeave := time.Duration(genMetrics.Interaction.HoverLeaveDelayMs) * time.Millisecond
	if gui.HoverEnterDelay != wantEnter || gui.HoverLeaveDelay != wantLeave {
		t.Fatalf("hover delays = (%v, %v), want generated (%v, %v)",
			gui.HoverEnterDelay, gui.HoverLeaveDelay, wantEnter, wantLeave)
	}
	if !(gui.HoverEnterDelay > 0 && gui.HoverLeaveDelay >= gui.HoverEnterDelay) {
		t.Fatalf("asymmetric hover delay invariant violated: enter=%v leave=%v (want enter>0 && leave>=enter)",
			gui.HoverEnterDelay, gui.HoverLeaveDelay)
	}

	// 4. Optical irradiation parity
	if got := gui.GlyphStrokeWeight(true); got != gui.GlyphStrokeDark {
		t.Fatalf("GlyphStrokeWeight(true) = %v, want %v", got, gui.GlyphStrokeDark)
	}
	if got := gui.GlyphStrokeWeight(false); got != gui.GlyphStrokeLight {
		t.Fatalf("GlyphStrokeWeight(false) = %v, want %v", got, gui.GlyphStrokeLight)
	}
	if gui.GlyphStrokeLight <= gui.GlyphStrokeDark {
		t.Fatalf("expected light glyph stroke (%v) > dark glyph stroke (%v) for irradiation parity",
			gui.GlyphStrokeLight, gui.GlyphStrokeDark)
	}
	if gui.BorderEmphasisWidth(true, true) <= gui.BorderEmphasisWidth(true, false) {
		t.Fatalf("expected active dark border > resting dark border")
	}
	if gui.BorderEmphasisWidth(false, true) <= gui.BorderEmphasisWidth(false, false) {
		t.Fatalf("expected active light border > resting light border")
	}
	if gui.BorderEmphasisWidth(false, true) < gui.BorderEmphasisWidth(true, true) {
		t.Fatalf("expected active light border >= active dark border")
	}

	// 5. DeriveOpticalTextMuted guarantees >= 4.5:1 across dark, light, and low-headroom stress pairs
	stressPairs := []struct {
		name    string
		primary s.Color
		surface s.Color
		dark    bool
	}{
		{"dusk-dark", s.Hex("#ededef"), s.Hex("#121215"), true},
		{"dusk-light", s.Hex("#1b1b1d"), s.Hex("#ffffff"), false},
		{"low-headroom-dark", s.Hex("#b8b8c0"), s.Hex("#363a42"), true},
		{"low-headroom-light", s.Hex("#3a3f4a"), s.Hex("#dfe3ea"), false},
	}
	for _, tc := range stressPairs {
		muted := gui.DeriveOpticalTextMuted(tc.primary, tc.surface, tc.dark)
		if muted.A != 255 {
			t.Errorf("%s: DeriveOpticalTextMuted returned non-opaque alpha %d", tc.name, muted.A)
		}
		ratio := gui.ContrastRatio(muted, tc.surface)
		if ratio < 4.5 {
			t.Errorf("%s: DeriveOpticalTextMuted contrast %.2f:1 < 4.5:1", tc.name, ratio)
		}
		// Must be deterministic across repeated calls.
		muted2 := gui.DeriveOpticalTextMuted(tc.primary, tc.surface, tc.dark)
		if muted != muted2 {
			t.Errorf("%s: DeriveOpticalTextMuted not deterministic: %+v != %+v", tc.name, muted, muted2)
		}
	}

	// 6. ThemeSpec.Tokens completeness across all 6 built-in themes
	for _, spec := range gui.BuiltinThemes() {
		tok := spec.Tokens
		colors := []struct {
			field string
			col   s.Color
		}{
			{"InsetFrameBg", tok.InsetFrameBg},
			{"CardBg", tok.CardBg},
			{"TrayBg", tok.TrayBg},
			{"PopoverBg", tok.PopoverBg},
			{"MenuSelectedBg", tok.MenuSelectedBg},
			{"SliderTrackBg", tok.SliderTrackBg},
			{"HairlineBorder", tok.HairlineBorder},
			{"ActiveBorder", tok.ActiveBorder},
			{"DropScrim", tok.DropScrim},
			{"BackdropScrim", tok.BackdropScrim},
			{"ComposerShadow", tok.ComposerShadow},
			{"ModalShadow", tok.ModalShadow},
			{"MutedFileText", tok.MutedFileText},
			{"StatusWorking", tok.StatusWorking},
			{"StatusNeedsInput", tok.StatusNeedsInput},
			{"StatusApproval", tok.StatusApproval},
			{"StatusPlan", tok.StatusPlan},
			{"StatusDone", tok.StatusDone},
			{"StatusFailed", tok.StatusFailed},
			{"StatusMuted", tok.StatusMuted},
			{"EffortLow", tok.EffortLow},
			{"EffortMedium", tok.EffortMedium},
			{"EffortHigh", tok.EffortHigh},
			{"EffortMax", tok.EffortMax},
			{"PrimaryBtnBg", tok.PrimaryBtnBg},
			{"PrimaryBtnHoverBg", tok.PrimaryBtnHoverBg},
			{"PrimaryBtnActiveBg", tok.PrimaryBtnActiveBg},
			{"PrimaryBtnText", tok.PrimaryBtnText},
			{"SecondaryBtnBg", tok.SecondaryBtnBg},
			{"SecondaryBtnHover", tok.SecondaryBtnHover},
			{"SecondaryBtnActive", tok.SecondaryBtnActive},
		}
		for _, c := range colors {
			if c.col.A == 0 {
				t.Errorf("theme %q Tokens.%s has zero alpha (uninitialized)", spec.Name, c.field)
			}
		}
		if tok.PopoverBg.A != 255 {
			t.Errorf("theme %q Tokens.PopoverBg alpha = %d, want opaque 255", spec.Name, tok.PopoverBg.A)
		}
		if tok.SliderTrackBg.A != 255 {
			t.Errorf("theme %q Tokens.SliderTrackBg alpha = %d, want opaque 255", spec.Name, tok.SliderTrackBg.A)
		}
		menuSelSurface := gui.BlendOver(tok.MenuSelectedBg, tok.PopoverBg)
		activeSegSurface := gui.BlendOver(spec.UI.Accent.Alpha(0.16), tok.PopoverBg)
		for _, chk := range []struct {
			label string
			fg    s.Color
			bg    s.Color
		}{
			{"Text/PopoverBg", spec.UI.Text, tok.PopoverBg},
			{"TextMuted/PopoverBg", spec.UI.TextMuted, tok.PopoverBg},
			{"Text/MenuSelectedBg", spec.UI.Text, menuSelSurface},
			{"TextMuted/MenuSelectedBg", spec.UI.TextMuted, menuSelSurface},
			{"Text/ActiveSidebarSegBg", spec.UI.Text, activeSegSurface},
			{"TextMuted/SliderTrackBg", spec.UI.TextMuted, tok.SliderTrackBg},
			{"EffortLow/PopoverBg", tok.EffortLow, tok.PopoverBg},
			{"EffortMedium/PopoverBg", tok.EffortMedium, tok.PopoverBg},
			{"EffortHigh/PopoverBg", tok.EffortHigh, tok.PopoverBg},
			{"EffortMax/PopoverBg", tok.EffortMax, tok.PopoverBg},
			{"EffortLow/SliderTrackBg", tok.EffortLow, tok.SliderTrackBg},
			{"EffortMedium/SliderTrackBg", tok.EffortMedium, tok.SliderTrackBg},
			{"EffortHigh/SliderTrackBg", tok.EffortHigh, tok.SliderTrackBg},
			{"EffortMax/SliderTrackBg", tok.EffortMax, tok.SliderTrackBg},
		} {
			if ratio := gui.ContrastRatio(chk.fg, chk.bg); ratio < 4.5 {
				t.Errorf("theme %q %s failed WCAG AA: %.2f:1 < 4.5:1", spec.Name, chk.label, ratio)
			}
		}
		wantStroke := gui.GlyphStrokeWeight(spec.Dark)
		if math.Abs(float64(tok.GlyphStroke-wantStroke)) > 1e-4 {
			t.Errorf("theme %q Tokens.GlyphStroke = %v, want %v", spec.Name, tok.GlyphStroke, wantStroke)
		}
	}

	// 7. Custom TOML dark and light themes inherit non-zero composer popover & effort tokens
	customDir := t.TempDir()
	for name, body := range map[string]string{
		"custom_dark.toml":  "name = \"Custom Dark\"\ndark = true\naccent = \"#88c0d0\"\n",
		"custom_light.toml": "name = \"Custom Light\"\ndark = false\naccent = \"#2563eb\"\n",
	} {
		if err := os.WriteFile(filepath.Join(customDir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	customSpecs, customDiags := gui.LoadCustomThemes(customDir)
	if len(customDiags) > 0 || len(customSpecs) != 2 {
		t.Fatalf("LoadCustomThemes = %d specs, %+v diags; want 2 specs, 0 diags", len(customSpecs), customDiags)
	}
	for _, spec := range customSpecs {
		tok := spec.Tokens
		for _, c := range []struct {
			field string
			col   s.Color
		}{
			{"PopoverBg", tok.PopoverBg},
			{"MenuSelectedBg", tok.MenuSelectedBg},
			{"SliderTrackBg", tok.SliderTrackBg},
			{"EffortLow", tok.EffortLow},
			{"EffortMedium", tok.EffortMedium},
			{"EffortHigh", tok.EffortHigh},
			{"EffortMax", tok.EffortMax},
			{"PrimaryBtnBg", tok.PrimaryBtnBg},
			{"PrimaryBtnHoverBg", tok.PrimaryBtnHoverBg},
			{"PrimaryBtnActiveBg", tok.PrimaryBtnActiveBg},
			{"PrimaryBtnText", tok.PrimaryBtnText},
			{"SecondaryBtnBg", tok.SecondaryBtnBg},
			{"SecondaryBtnHover", tok.SecondaryBtnHover},
			{"SecondaryBtnActive", tok.SecondaryBtnActive},
		} {
			if c.col.A == 0 {
				t.Errorf("custom theme %q Tokens.%s has zero alpha (uninitialized)", spec.Name, c.field)
			}
		}
		if tok.PopoverBg.A != 255 {
			t.Errorf("custom theme %q Tokens.PopoverBg alpha = %d, want opaque 255", spec.Name, tok.PopoverBg.A)
		}
	}
}

func TestDesignTokenStaticLint(t *testing.T) {
	violations, err := AuditDesignTokens(".", nil)
	if err != nil {
		t.Fatalf("AuditDesignTokens failed: %v", err)
	}
	for _, v := range violations {
		t.Errorf("design token lint violation: %s", v.String())
	}
}

func TestAuditDesignTokensEnforcement(t *testing.T) {
	dir := t.TempDir()

	// File with forbidden raw color calls AND one explicitly allowed line.
	badSrc := `package sample

import "github.com/egoist/mygo/ui"

func bad() {
	_ = ui.Hex("#ff0000")
	_ = ui.RGB(10, 20, 30)
	_ = ui.RGBA(0, 0, 0, 0.5)
	_ = ui.Hex("#111111") // design-lint:allow
}
`
	if err := os.WriteFile(filepath.Join(dir, "view.go"), []byte(badSrc), 0o600); err != nil {
		t.Fatalf("write view.go: %v", err)
	}
	// Permanently allowed file name (themes.go) must never be flagged.
	if err := os.WriteFile(filepath.Join(dir, "themes.go"), []byte(badSrc), 0o600); err != nil {
		t.Fatalf("write themes.go: %v", err)
	}
	// Test files must be skipped.
	if err := os.WriteFile(filepath.Join(dir, "view_test.go"), []byte(badSrc), 0o600); err != nil {
		t.Fatalf("write view_test.go: %v", err)
	}

	violations, err := AuditDesignTokens(dir, nil)
	if err != nil {
		t.Fatalf("AuditDesignTokens: %v", err)
	}
	if len(violations) != 3 {
		t.Fatalf("expected 3 violations in view.go, got %d: %+v", len(violations), violations)
	}

	// Extra allowlist suppresses view.go cleanly.
	suppressed, err := AuditDesignTokens(dir, map[string]bool{"view.go": true})
	if err != nil {
		t.Fatalf("AuditDesignTokens with extra allowlist: %v", err)
	}
	if len(suppressed) != 0 {
		t.Fatalf("expected 0 violations with allowlist, got %+v", suppressed)
	}
}

func TestDesktopLocalesNoCoreLibraryMentionsAndKeyParity(t *testing.T) {
	readLocaleMessages := func(relPath string) map[string]string {
		t.Helper()
		raw, err := os.ReadFile(relPath)
		if err != nil {
			t.Fatalf("read %s: %v", relPath, err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("unmarshal %s: %v", relPath, err)
		}
		out := make(map[string]string, len(doc))
		for k, v := range doc {
			if strings.HasPrefix(k, "@") {
				continue
			}
			var msg string
			if err := json.Unmarshal(v, &msg); err != nil {
				t.Fatalf("%s key %q is not a string message: %v", relPath, k, err)
			}
			out[k] = msg
		}
		return out
	}

	enPath := filepath.Join("..", "..", "locales", "en-US.json")
	zhPath := filepath.Join("..", "..", "locales", "zh-CN.json")
	enKeys := readLocaleMessages(enPath)
	zhKeys := readLocaleMessages(zhPath)

	for k, v := range enKeys {
		if strings.TrimSpace(v) == "" {
			t.Errorf("%s key %q has empty message", enPath, k)
		}
		if _, ok := zhKeys[k]; !ok {
			t.Errorf("%s is missing key %q present in %s", zhPath, k, enPath)
		}
	}
	var extraZh []string
	for k, v := range zhKeys {
		if strings.TrimSpace(v) == "" {
			t.Errorf("%s key %q has empty message", zhPath, k)
		}
		if _, ok := enKeys[k]; !ok {
			extraZh = append(extraZh, k)
		}
	}
	if len(extraZh) > 0 {
		sort.Strings(extraZh)
		t.Errorf("%s contains extra keys not in %s: %v", zhPath, enPath, extraZh)
	}

	forbiddenCoreLibs := []string{
		"MyGo",
		"Direct3D",
		"Ghostty",
		"Lualine",
		"folke/",
		"alma-relay",
		"KMP",
		"Go Mobile",
		"XCFramework",
		"gomobile",
		"ZXing",
		"AVFoundation",
	}
	forbiddenTelemetry := regexp.MustCompile(`(?i)(telemetry|0tel|零遥测|无遥测)`)

	for _, catalog := range []struct {
		name string
		msgs map[string]string
	}{
		{name: "en-US.json", msgs: enKeys},
		{name: "zh-CN.json", msgs: zhKeys},
	} {
		for k, v := range catalog.msgs {
			lower := strings.ToLower(v)
			for _, term := range forbiddenCoreLibs {
				if strings.Contains(lower, strings.ToLower(term)) {
					t.Errorf("%s key %q mentions forbidden underlying library/framework %q: %q", catalog.name, k, term, v)
				}
			}
			if forbiddenTelemetry.MatchString(v) {
				t.Errorf("%s key %q contains forbidden telemetry marketing copy: %q", catalog.name, k, v)
			}
		}
	}
}
