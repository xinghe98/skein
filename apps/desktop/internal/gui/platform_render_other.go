//go:build !windows

package gui

import "github.com/egoist/mygo/ui"

func platformDefaultUIFont() string {
	return GeneratedMetrics().Typography.UIFontFamily
}

func platformUseGrayscaleTextBackdrop() bool {
	return false
}

func prepareRenderTheme(spec ThemeSpec) ThemeSpec {
	return spec
}

func prepareRenderThemeCatalog(list []ThemeSpec) []ThemeSpec {
	return list
}

func configurePlatformRootSurface(_ *ui.Context) {}
