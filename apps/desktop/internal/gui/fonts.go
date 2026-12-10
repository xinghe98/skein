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
// once per process. It is safe for concurrent and repeated calls, and is
// invoked lazily on desktop startup (rather than in init) so non-rendering
// unit tests avoid platform font loader overhead.
func EnsureBuiltinFontsRegistered() error {
	builtinFontsOnce.Do(func() {
		family := GeneratedMetrics().Typography.UIFontFamily
		if family == "" {
			family = fonts.FamilyMiSans
		}
		builtinFontsErr = ui.RegisterFont(fonts.MiSansVF(), family)
	})
	return builtinFontsErr
}
