package gui

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/design/fonts"
)

var (
	builtinFontsOnce sync.Once
	builtinFontsErr  error
)

// EnsureBuiltinFontsRegistered lazily registers skein's embedded canonical UI
// variable typeface (design/fonts/ttf/GeistVF.ttf) with MyGo's text engine
// once per process.
//
// Passing an empty family name preserves the font's own OpenType family name
// ("Geist") and keeps Windows DirectWrite on IDWriteFontSetBuilder1::AddFontFile.
// Latin and technical glyphs render in Geist across the standard CSS weight axis
// (100..900) while CJK falls back cleanly to each OS's native CJK typeface.
func EnsureBuiltinFontsRegistered() error {
	builtinFontsOnce.Do(func() {
		builtinFontsErr = ui.RegisterFont(fonts.GeistVF(), "")
	})
	return builtinFontsErr
}
