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
// variable typeface (design/fonts/ttf/MiSansVF.ttf) with MyGo's text engine
// once per process.
//
// Passing an empty family name preserves the font's own OpenType family name
// ("MiSans VF") and keeps Windows DirectWrite on IDWriteFontSetBuilder1::AddFontFile
// instead of MyGo's alias-rewriting AddFontFaceReference path (which corrupts
// variable-font Semibold (600) CJK glyph weights on DirectWrite). It is safe for
// concurrent and repeated calls, and is invoked lazily on desktop startup
// (rather than in init) so non-rendering unit tests avoid font loader overhead.
func EnsureBuiltinFontsRegistered() error {
	builtinFontsOnce.Do(func() {
		builtinFontsErr = ui.RegisterFont(fonts.MiSansVF(), "")
	})
	return builtinFontsErr
}
