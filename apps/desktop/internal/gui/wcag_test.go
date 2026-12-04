package gui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
)

func TestBuiltinThemesMeetWCAGAAAndQRContrast(t *testing.T) {
	const minAA = 4.5

	for _, spec := range gui.BuiltinThemes() {
		u := spec.UI
		checks := []struct {
			name string
			fg   ui.Color
			bg   ui.Color
		}{
			{"StatusNormal", gui.ContrastInk(spec.StatusNormal), spec.StatusNormal},
			{"StatusInsert", gui.ContrastInk(spec.StatusInsert), spec.StatusInsert},
			{"StatusTerm", gui.ContrastInk(spec.StatusTerm), spec.StatusTerm},
			{"StatusVisual", gui.ContrastInk(spec.StatusVisual), spec.StatusVisual},
			{"StatusCommand", gui.ContrastInk(spec.StatusCommand), spec.StatusCommand},
			{"StatusOverlay", gui.ContrastInk(spec.StatusOverlay), spec.StatusOverlay},
			{"FlashLabel", gui.EffectiveFlashLabelFg(spec), spec.FlashLabelBg},
			{"Text/Background", u.Text, u.Background},
			{"Text/Surface", u.Text, u.Surface},
			{"Text/DiagBanner", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.16), u.Background)},
			{"TextMuted/Background", u.TextMuted, u.Background},
			{"TextMuted/Surface", u.TextMuted, u.Surface},
			{"TextMuted/SidebarBg", u.TextMuted, spec.SidebarBg},
			{"TextMuted/ComposerBg", u.TextMuted, spec.ComposerBg},
			{"TextMuted/SurfaceHover", u.TextMuted, u.SurfaceHover},
			{"Accent/Surface", u.Accent, u.Surface},
			{"Accent/PickerSelectedPill", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), u.SurfaceHover)},
			{"Accent/HeaderPill", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), spec.HeaderBg)},
			{"Accent/WhichKeyPill", u.Accent, gui.BlendOver(u.Accent.Alpha(0.14), spec.ComposerBg)},
			{"BadgeSuccess/SidebarPill", spec.BadgeSuccess, gui.BlendOver(spec.BadgeSuccess.Alpha(0.14), spec.SidebarBg)},
			{"BadgeSuccess/SurfacePill", spec.BadgeSuccess, gui.BlendOver(spec.BadgeSuccess.Alpha(0.14), u.Surface)},
			{"BadgeSuccess/ComposerPill", spec.BadgeSuccess, gui.BlendOver(spec.BadgeSuccess.Alpha(0.14), spec.ComposerBg)},
			{"BadgeSuccess/SurfaceSecurity", spec.BadgeSuccess, u.Surface},
			{"BadgeWarning/HeaderPill", spec.BadgeWarning, gui.BlendOver(spec.BadgeWarning.Alpha(0.14), spec.HeaderBg)},
			{"BadgeWarning/ApprovalBanner", spec.BadgeWarning, gui.BlendOver(spec.BadgeWarning.Alpha(0.12), u.Background)},
			{"BadgeDeletion/ConflictCard", spec.BadgeDeletion, gui.BlendOver(spec.BadgeDeletion.Alpha(0.10), spec.ComposerBg)},
			{"BadgeDeletion/ComposerErr", spec.BadgeDeletion, spec.ComposerBg},
			{"BadgeDeletion/SurfaceSecurity", spec.BadgeDeletion, u.Surface},
			{"BadgeAddition/SurfaceDiff", spec.BadgeAddition, u.Surface},
			{"BadgeAddition/HeaderBg", spec.BadgeAddition, spec.HeaderBg},
			{"PrimaryButton", gui.ContrastInk(u.Accent), u.Accent},
			// Redesigned Settings & Open Project Modal contrast pairs (WCAG 2.1 AA >= 4.5:1)
			{"SettingsNavActive/Text", u.Text, u.SurfaceHover},
			{"SettingsNavActive/AccentIcon", u.Accent, u.SurfaceHover},
			{"SettingsNavInactive/TextMuted", u.TextMuted, spec.SidebarBg},
			{"SettingsThemeTileSelected/Text", u.Text, u.SurfaceHover},
			{"SettingsThemeTileSelected/Check", u.Accent, u.SurfaceHover},
			{"SettingsBrokenConfigNotice/Text", u.Text, gui.BlendOver(spec.BadgeWarning.Alpha(0.14), u.Background)},
			{"ProjectModalCloseBtn/Rest", u.TextMuted, spec.ComposerBg},
			{"ProjectModalCloseBtn/Hover", u.Text, u.SurfaceHover},
			{"ProjectModalError/Text", spec.BadgeDeletion, gui.BlendOver(spec.BadgeDeletion.Alpha(0.10), spec.ComposerBg)},
		}

		for _, chk := range checks {
			ratio := gui.ContrastRatio(chk.fg, chk.bg)
			if ratio < minAA {
				t.Errorf("theme %q %s failed WCAG AA: %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
					spec.Name, chk.name, ratio, minAA, chk.fg, chk.bg)
			}
		}

		// Verify MyGo PrimaryButton AccentText meets AA as well.
		if ratio := gui.ContrastRatio(u.AccentText, u.Accent); ratio < minAA {
			t.Errorf("theme %q UI.AccentText vs UI.Accent failed WCAG AA: %.2f:1 < %.1f:1 (AccentText=%+v Accent=%+v)",
				spec.Name, ratio, minAA, u.AccentText, u.Accent)
		}
	}

	// QR code foreground (#111318) vs background (#ffffff) must remain >= 15:1 with 4-module quiet zone.
	qrRatio := gui.ContrastRatio(ui.Hex("#111318"), ui.Hex("#ffffff"))
	if qrRatio < 15.0 {
		t.Fatalf("QR foreground/background contrast = %.2f:1, want >= 15.0:1", qrRatio)
	}
	if q := gui.QRQuietZone(); q != 4 {
		t.Fatalf("QRQuietZone() = %d, want 4 per ISO/IEC 18004", q)
	}
}
