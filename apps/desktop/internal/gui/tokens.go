package gui

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// Spacing scale constants (4px base with Zeron optical half-steps).
const (
	SpaceHair  float32 = 2
	Space1     float32 = 4
	SpaceTight float32 = 6
	Space2     float32 = 8
	SpaceSnug  float32 = 10
	Space3     float32 = 12
	Space4     float32 = 16
	Space5     float32 = 24
	Space6     float32 = 32
)

// Radius scale constants for containers, cards, composer dock, and pills.
const (
	RadiusSM       float32 = 4
	RadiusMD       float32 = 6
	RadiusLG       float32 = 8
	RadiusXL       float32 = 12
	RadiusCard     float32 = 14
	RadiusComposer float32 = 16
	RadiusPill     float32 = 999
)

// Optical irradiation compensation weights for dark and light modes.
// Light strokes on dark backgrounds bloom perceptually, so dark mode uses
// a slightly lighter stroke weight (1.17) than light mode (1.45).
const (
	GlyphStrokeDark  float32 = 1.17
	GlyphStrokeLight float32 = 1.45
)

const (
	opticalMutedAlphaDark  float32 = 0.66
	opticalMutedAlphaLight float32 = 0.68
	controlTrayStepInset   float32 = 24
	controlTrayMinWidth    float32 = 240
	wcagAAMinContrast      float64 = 4.5
)

// SurfaceTokens holds theme-derived semantic surface, border, scrim, shadow,
// status, effort, and optical stroke tokens so UI chrome never embeds raw hex/RGB literals.
type SurfaceTokens struct {
	InsetFrameBg     ui.Color
	CardBg           ui.Color
	TrayBg           ui.Color
	PopoverBg        ui.Color
	MenuSelectedBg   ui.Color
	SliderTrackBg    ui.Color
	HairlineBorder   ui.Color
	ActiveBorder     ui.Color
	DropScrim        ui.Color
	BackdropScrim    ui.Color
	ComposerShadow   ui.Color
	ModalShadow      ui.Color
	MutedFileText    ui.Color
	StatusWorking    ui.Color
	StatusNeedsInput ui.Color
	StatusApproval   ui.Color
	StatusPlan       ui.Color
	StatusDone       ui.Color
	StatusFailed     ui.Color
	StatusMuted      ui.Color
	EffortLow        ui.Color
	EffortMedium     ui.Color
	EffortHigh       ui.Color
	EffortMax        ui.Color
	GlyphStroke      float32

	// Zeron monochrome primary & secondary button tokens (ds/button.luau,
	// zeron-dark.json / zeron-light.json): high-contrast neutral fill so the
	// composer send/stop circle reads crisp without competing with status hues.
	PrimaryBtnBg       ui.Color
	PrimaryBtnHoverBg  ui.Color
	PrimaryBtnActiveBg ui.Color
	PrimaryBtnText     ui.Color
	SecondaryBtnBg     ui.Color
	SecondaryBtnHover  ui.Color
	SecondaryBtnActive ui.Color

	// Sidebar row state ramp (signoff 1A). Derived from the sidebar surface the
	// rows actually sit on: SidebarBg for the flat layout, CardBg for inset
	// cards. Both steps move toward Text in the same direction so hover and
	// selected never invert; selected rows carry no hard border.
	SidebarHoverBg         ui.Color
	SidebarSelectedBg      ui.Color
	InsetSidebarHoverBg    ui.Color
	InsetSidebarSelectedBg ui.Color

	// IdentityPalette is a six-hue low-chroma categorical palette for project
	// identity badges. It is deliberately decoupled from Status* tokens so a
	// project badge can never be mistaken for a running/approval/error state.
	IdentityPalette [identityPaletteSize]ui.Color
}

const identityPaletteSize = 6

// Sidebar row state contrast targets (WCAG ratio against the sidebar surface).
// Acceptance windows: hover 1.08–1.15, selected 1.17–1.35, selected-hover ≥ 0.07.
const (
	sidebarHoverContrastTarget    = 1.105
	sidebarSelectedContrastTarget = 1.235
)

// NestedRadius enforces Zeron's concentric corner invariant:
// inner radius = max(0, outer - inset); pills stay pills.
func NestedRadius(outer, inset float32) float32 {
	if math.IsNaN(float64(outer)) || outer <= 0 {
		return 0
	}
	if outer >= RadiusPill {
		return RadiusPill
	}
	if math.IsNaN(float64(inset)) || inset <= 0 {
		return outer
	}
	r := outer - inset
	if r < 0 {
		return 0
	}
	return r
}

// EvenInset returns equal (vertical, horizontal) padding values to enforce
// Zeron Rule 6 (matching container insets on all four edges).
func EvenInset(v float32) (float32, float32) {
	if math.IsNaN(float64(v)) || v < 0 {
		return 0, 0
	}
	return v, v
}

// ControlTrayWidth returns step-narrower widths for stacked telescoping trays
// anchored above the floating composer (composerMaxW - step*24, clamped cleanly).
func ControlTrayWidth(composerMaxW float32, step int) float32 {
	if math.IsNaN(float64(composerMaxW)) || composerMaxW <= 0 {
		return 0
	}
	if step <= 0 {
		return composerMaxW
	}
	w := composerMaxW - float32(step)*controlTrayStepInset
	floor := controlTrayMinWidth
	if composerMaxW < floor {
		floor = composerMaxW * 0.5
	}
	if w < floor {
		return floor
	}
	return w
}

// GlyphStrokeWeight returns the optically compensated vector glyph stroke
// weight for dark vs light themes.
func GlyphStrokeWeight(dark bool) float32 {
	if dark {
		return GlyphStrokeDark
	}
	return GlyphStrokeLight
}

// BorderEmphasisWidth returns the optically balanced border stroke width in DIPs.
// Active borders step up for focus/selection clarity while compensating for
// dark-mode irradiation; resting borders remain hairline.
func BorderEmphasisWidth(dark bool, active bool) float32 {
	if active {
		if dark {
			return 1.5
		}
		return 2.0
	}
	return 1.0
}

// DeriveOpticalTextMuted derives a muted ink color from primary ink using
// Zeron-style alpha compositing over surface (0.66 dark / 0.68 light), and
// deterministically hardens opacity upward if WCAG 2.1 AA (>= 4.5:1) requires
// stronger contrast.
func DeriveOpticalTextMuted(primary, surface ui.Color, dark bool) ui.Color {
	baseInk := primary.SRGB().Alpha(1.0)
	bg := surface.SRGB().Alpha(1.0)

	startAlpha := opticalMutedAlphaLight
	if dark {
		startAlpha = opticalMutedAlphaDark
	}

	startStep := int(math.Ceil(float64(startAlpha) * 255.0))
	if startStep < 1 {
		startStep = 1
	}
	if startStep > 255 {
		startStep = 255
	}

	for step := startStep; step <= 255; step++ {
		a := float32(step) / 255.0
		cand := BlendOver(baseInk.Alpha(a), bg)
		if ContrastRatio(cand, bg) >= wcagAAMinContrast {
			return cand
		}
	}

	// If primary itself lacks WCAG AA contrast against surface, harden toward
	// the highest-contrast neutral ink so callers always receive an AA-safe token.
	target := ContrastInk(bg)
	for step := 1; step <= 255; step++ {
		t := float32(step) / 255.0
		cand := baseInk.MixOklab(target, t).SRGB()
		if ContrastRatio(cand, bg) >= wcagAAMinContrast {
			return cand
		}
	}
	return target
}

// QRForegroundColor returns the ISO/IEC 18004 high-contrast dark module ink.
func QRForegroundColor() ui.Color {
	return ui.Hex("#111318")
}

// QRBackgroundColor returns the ISO/IEC 18004 high-contrast quiet-zone paper.
func QRBackgroundColor() ui.Color {
	return ui.Hex("#ffffff")
}
