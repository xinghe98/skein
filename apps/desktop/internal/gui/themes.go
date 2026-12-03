package gui

import (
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

func buildT3Dark() ThemeSpec {
	t := *ui.DarkTheme().WithAccent(ui.Hex("#6366f1"))
	t.Background = ui.Hex("#0f1115")
	t.Surface = ui.Hex("#181b22")
	t.SurfaceHover = ui.Hex("#20242e")
	t.Border = ui.Hex("#272b36")
	t.Text = ui.Hex("#e6e9ef")
	t.TextMuted = ui.Hex("#8b92a5")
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
		StatusNormal:   ui.Hex("#6366f1"),
		StatusInsert:   ui.Hex("#10b981"),
		StatusTerm:     ui.Hex("#f59e0b"),
		StatusVisual:   ui.Hex("#a855f7"),
		StatusCommand:  ui.Hex("#06b6d4"),
		StatusOverlay:  ui.Hex("#3b82f6"),
		StatusPillText: ui.Hex("#ffffff"),
		FlashLabelBg:   ui.Hex("#ff007c"),
		FlashLabelFg:   ui.Hex("#ffffff"),
		BadgeSuccess:   ui.Hex("#22c55e"),
		BadgeWarning:   ui.Hex("#f59e0b"),
		BadgeAddition:  ui.Hex("#34d399"),
		BadgeDeletion:  ui.Hex("#f87171"),
	}
}

func buildEverforest() ThemeSpec {
	t := *ui.DarkTheme().WithAccent(ui.Hex("#a7c080"))
	t.Background = ui.Hex("#272e33")
	t.Surface = ui.Hex("#2e383c")
	t.SurfaceHover = ui.Hex("#374145")
	t.Border = ui.Hex("#414b50")
	t.Text = ui.Hex("#d3c6aa")
	t.TextMuted = ui.Hex("#859289")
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
		FlashLabelBg:   ui.Hex("#ff007c"),
		FlashLabelFg:   ui.Hex("#ffffff"),
		BadgeSuccess:   ui.Hex("#a7c080"),
		BadgeWarning:   ui.Hex("#dbbc7f"),
		BadgeAddition:  ui.Hex("#a7c080"),
		BadgeDeletion:  ui.Hex("#e67e80"),
	}
}

func buildGruvbox() ThemeSpec {
	t := *ui.DarkTheme().WithAccent(ui.Hex("#d79921"))
	t.Background = ui.Hex("#1d2021")
	t.Surface = ui.Hex("#282828")
	t.SurfaceHover = ui.Hex("#32302f")
	t.Border = ui.Hex("#3c3836")
	t.Text = ui.Hex("#ebdbb2")
	t.TextMuted = ui.Hex("#a89984")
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
		StatusInsert:   ui.Hex("#98971a"),
		StatusTerm:     ui.Hex("#d65d0e"),
		StatusVisual:   ui.Hex("#d3869b"),
		StatusCommand:  ui.Hex("#83a598"),
		StatusOverlay:  ui.Hex("#fe8019"),
		StatusPillText: ui.Hex("#1d2021"),
		FlashLabelBg:   ui.Hex("#fb4934"),
		FlashLabelFg:   ui.Hex("#1d2021"),
		BadgeSuccess:   ui.Hex("#b8bb26"),
		BadgeWarning:   ui.Hex("#fabd2f"),
		BadgeAddition:  ui.Hex("#b8bb26"),
		BadgeDeletion:  ui.Hex("#fb4934"),
	}
}

func buildT3Light() ThemeSpec {
	t := *ui.LightTheme().WithAccent(ui.Hex("#4f46e5"))
	t.Background = ui.Hex("#f8fafc")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#f1f5f9")
	t.Border = ui.Hex("#e2e8f0")
	t.Text = ui.Hex("#0f172a")
	t.TextMuted = ui.Hex("#64748b")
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
		StatusNormal:   ui.Hex("#4f46e5"),
		StatusInsert:   ui.Hex("#059669"),
		StatusTerm:     ui.Hex("#d97706"),
		StatusVisual:   ui.Hex("#9333ea"),
		StatusCommand:  ui.Hex("#0284c7"),
		StatusOverlay:  ui.Hex("#2563eb"),
		StatusPillText: ui.Hex("#ffffff"),
		FlashLabelBg:   ui.Hex("#e11d48"),
		FlashLabelFg:   ui.Hex("#ffffff"),
		BadgeSuccess:   ui.Hex("#16a34a"),
		BadgeWarning:   ui.Hex("#d97706"),
		BadgeAddition:  ui.Hex("#15803d"),
		BadgeDeletion:  ui.Hex("#dc2626"),
	}
}
