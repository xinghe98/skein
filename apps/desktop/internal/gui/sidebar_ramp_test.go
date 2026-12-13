package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
)

// TestSidebarRowStateRampAllThemesBothLayouts verifies S1 (signoff 1A) for all
// six built-in themes in both the flat (SidebarBg) and inset (CardBg) layout:
// hover 1.08–1.15, selected 1.17–1.35, selected-hover ≥ 0.07, and both steps
// move toward Text in the same direction.
func TestSidebarRowStateRampAllThemesBothLayouts(t *testing.T) {
	for _, spec := range BuiltinThemes() {
		for _, inset := range []bool{false, true} {
			surface := spec.SidebarBg
			mode := "flat"
			if inset {
				surface = spec.Tokens.CardBg
				mode = "inset"
			}
			hover, selected := sidebarRowStateBg(spec, inset)
			pressed := sidebarRowPressedBg(spec, inset)
			hr := ContrastRatio(hover, surface)
			pr := ContrastRatio(pressed, surface)
			sr := ContrastRatio(selected, surface)
			if hr < 1.08 || hr > 1.15 {
				t.Errorf("%s/%s hover contrast %.3f outside [1.08,1.15] (surface %v hover %v)", spec.Name, mode, hr, surface, hover)
			}
			if pr <= hr || pr >= sr {
				t.Errorf("%s/%s pressed contrast %.3f must sit strictly between hover %.3f and selected %.3f", spec.Name, mode, pr, hr, sr)
			}
			if sr < 1.17 || sr > 1.35 {
				t.Errorf("%s/%s selected contrast %.3f outside [1.17,1.35] (surface %v selected %v)", spec.Name, mode, sr, surface, selected)
			}
			if sr-hr < 0.07 {
				t.Errorf("%s/%s selected-hover delta %.3f < 0.07", spec.Name, mode, sr-hr)
			}
			ls, lh, lp, lsel := relativeLuminance(surface), relativeLuminance(hover), relativeLuminance(pressed), relativeLuminance(selected)
			if spec.Dark {
				if !(ls < lh && lh < lp && lp < lsel) {
					t.Errorf("%s/%s dark ramp must lighten monotonically: %f < %f < %f < %f", spec.Name, mode, ls, lh, lp, lsel)
				}
			} else if !(ls > lh && lh > lp && lp > lsel) {
				t.Errorf("%s/%s light ramp must darken monotonically: %f > %f > %f > %f", spec.Name, mode, ls, lh, lp, lsel)
			}
		}
	}
}

func TestSidebarRowStateTOMLOverrideAppliesToFlatOnly(t *testing.T) {
	dir := t.TempDir()
	src := "name = \"Custom Flat\"\ndark = false\nsidebar_bg = \"#f1f5f9\"\nsidebar_hover_bg = \"#e2e8f0\"\nsidebar_selected_bg = \"#cbd5e1\"\n"
	if err := os.WriteFile(filepath.Join(dir, "custom.toml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	specs, diags := LoadCustomThemes(dir)
	if len(diags) > 0 || len(specs) != 1 {
		t.Fatalf("load custom theme: specs=%d diags=%v", len(specs), diags)
	}
	spec := specs[0]
	hover, selected := sidebarRowStateBg(spec, false)
	if hover != style.Hex("#e2e8f0") || selected != style.Hex("#cbd5e1") {
		t.Fatalf("flat overrides not applied: hover=%v selected=%v", hover, selected)
	}
	insetHover, insetSelected := sidebarRowStateBg(spec, true)
	if insetHover == hover || insetSelected == selected {
		t.Fatalf("inset ramp must stay derived, got hover=%v selected=%v", insetHover, insetSelected)
	}
	if r := ContrastRatio(insetSelected, spec.Tokens.CardBg); r < 1.17 || r > 1.35 {
		t.Fatalf("inset derived selected contrast %.3f out of range", r)
	}
}

func TestIdentityPaletteIsDecoupledFromStatusTokens(t *testing.T) {
	for _, spec := range BuiltinThemes() {
		status := []style.Color{
			spec.Tokens.StatusWorking, spec.Tokens.StatusApproval, spec.Tokens.StatusDone,
			spec.Tokens.StatusFailed, spec.Tokens.StatusPlan, spec.Tokens.StatusNeedsInput,
		}
		seen := map[style.Color]bool{}
		for i, c := range spec.Tokens.IdentityPalette {
			if c.A == 0 {
				t.Fatalf("%s identity[%d] not derived", spec.Name, i)
			}
			if seen[c] {
				t.Fatalf("%s identity palette has duplicate %v", spec.Name, c)
			}
			seen[c] = true
			for _, s := range status {
				if c == s {
					t.Fatalf("%s identity[%d] %v reuses a status token", spec.Name, i, c)
				}
			}
			if r := ContrastRatio(c, spec.SidebarBg); r < wcagAAMinContrast {
				t.Fatalf("%s identity[%d] contrast %.2f on sidebar < AA", spec.Name, i, r)
			}
		}
	}
}
