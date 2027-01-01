package gui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
)

// Spacing scale constants (4px base with optical half-steps).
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

// Single-source reading column hierarchy (prose > composer) and asymmetric
// hover-intent reveal delays generated from design/tokens.json.
var (
	ProseMaxWidth    float32 = generatedTokenMetrics.Layout.ProseMaxWidth
	ComposerMaxWidth float32 = generatedTokenMetrics.Layout.ComposerMaxWidth
	HoverEnterDelay          = time.Duration(generatedTokenMetrics.Interaction.HoverEnterDelayMs) * time.Millisecond
	HoverLeaveDelay          = time.Duration(generatedTokenMetrics.Interaction.HoverLeaveDelayMs) * time.Millisecond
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
	InsetFrameBg     s.Color
	CardBg           s.Color
	TrayBg           s.Color
	PopoverBg        s.Color
	MenuSelectedBg   s.Color
	SliderTrackBg    s.Color
	HairlineBorder   s.Color
	ActiveBorder     s.Color
	DropScrim        s.Color
	BackdropScrim    s.Color
	ComposerShadow   s.Color
	ModalShadow      s.Color
	MutedFileText    s.Color
	StatusWorking    s.Color
	StatusBackground s.Color
	StatusNeedsInput s.Color
	StatusApproval   s.Color
	StatusPlan       s.Color
	StatusDone       s.Color
	StatusFailed     s.Color
	StatusMuted      s.Color
	EffortLow        s.Color
	EffortMedium     s.Color
	EffortHigh       s.Color
	EffortMax        s.Color
	// Colleague1..4 form a 4-hue identity quartet for colleague/subagent cards
	// and monograms, deliberately decoupled from alarm/error hues and calibrated
	// for WCAG AA (>= 4.5:1) over surfaces and 0.14-alpha pill fills.
	Colleague1       s.Color
	Colleague2       s.Color
	Colleague3       s.Color
	Colleague4       s.Color
	GlyphStroke      float32

	// Monochrome primary & secondary button tokens (single-source from design/tokens.json):
	// high-contrast neutral fill so the composer send/stop circle reads crisp without
	// competing with status hues.
	PrimaryBtnBg       s.Color
	PrimaryBtnHoverBg  s.Color
	PrimaryBtnActiveBg s.Color
	PrimaryBtnText     s.Color
	SecondaryBtnBg     s.Color
	SecondaryBtnHover  s.Color
	SecondaryBtnActive s.Color

	// Sidebar row state ramp (signoff 1A). Derived from the sidebar surface the
	// rows actually sit on: SidebarBg for the flat layout, CardBg for inset
	// cards. All steps move toward Text in the same direction so hover, pressed,
	// and selected never invert; selected rows carry no hard border.
	SidebarHoverBg         s.Color
	SidebarPressedBg       s.Color
	SidebarSelectedBg      s.Color
	InsetSidebarHoverBg    s.Color
	InsetSidebarPressedBg  s.Color
	InsetSidebarSelectedBg s.Color

	// IdentityPalette is a six-hue low-chroma categorical palette for project
	// identity badges. It is deliberately decoupled from Status* tokens so a
	// project badge can never be mistaken for a running/approval/error state.
	IdentityPalette [identityPaletteSize]s.Color
}

const identityPaletteSize = 6

// Sidebar row state contrast targets (WCAG ratio against the sidebar surface).
// Acceptance windows: hover 1.08–1.15, selected 1.17–1.35, selected-hover ≥ 0.07.
const (
	sidebarHoverContrastTarget    = 1.095
	sidebarPressedContrastTarget  = 1.140
	sidebarSelectedContrastTarget = 1.190
)

// NestedRadius enforces the concentric corner invariant:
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
// matching container insets on all four edges.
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
// alpha compositing over surface (0.66 dark / 0.68 light), and
// deterministically hardens opacity upward if WCAG 2.1 AA (>= 4.5:1) requires
// stronger contrast.
func DeriveOpticalTextMuted(primary, surface s.Color, dark bool) s.Color {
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

// EnsureContrast guarantees fg achieves at least min WCAG contrast against bg.
// When fg already meets min it is returned unchanged; otherwise alpha is stepped
// upward from fg.A to 255 in 1/255 increments, and if opaque fg still falls short,
// it is hardened toward ContrastInk(bg) in Oklab in 1/255 steps.
func EnsureContrast(fg, bg s.Color, min float64) s.Color {
	if math.IsNaN(min) || min <= 1.0 {
		return fg
	}
	bgSRGB := bg.SRGB()
	bgOpaque := s.RGB(bgSRGB.R, bgSRGB.G, bgSRGB.B)
	if ContrastRatio(fg, bgOpaque) >= min {
		return fg
	}

	fgSRGB := fg.SRGB()
	base := s.RGB(fgSRGB.R, fgSRGB.G, fgSRGB.B)
	startStep := int(fgSRGB.A)
	if startStep < 1 {
		startStep = 1
	}
	for step := startStep; step <= 255; step++ {
		cand := base.Alpha(float32(step) / 255.0)
		if ContrastRatio(cand, bgOpaque) >= min {
			return cand
		}
	}

	target := ContrastInk(bgOpaque)
	for step := 1; step <= 255; step++ {
		t := float32(step) / 255.0
		cand := base.MixOklab(target, t).SRGB()
		if ContrastRatio(cand, bgOpaque) >= min {
			return cand
		}
	}
	return target
}

// QRForegroundColor returns the ISO/IEC 18004 high-contrast dark module ink
// (design/tokens.json qr.foreground).
func QRForegroundColor() s.Color {
	return s.Hex(GeneratedMetrics().QR.Foreground)
}

// QRBackgroundColor returns the ISO/IEC 18004 high-contrast quiet-zone paper
// (design/tokens.json qr.background).
func QRBackgroundColor() s.Color {
	return s.Hex(GeneratedMetrics().QR.Background)
}
