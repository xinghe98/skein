//go:build !windows

package gui

import "github.com/egoist/mygo/ui"

func platformDefaultUIFont() string {
	return GeneratedMetrics().Typography.UIFontFamily + ", PingFang SC, Noto Sans CJK SC, Noto Sans SC, Helvetica Neue, sans-serif"
}

// platformChatFont returns the non-Windows native OS sans stack for chat
// session text, keeping app chrome on bundled Geist while prose uses system-ui.
func platformChatFont() string {
	return "system-ui, PingFang SC, Noto Sans CJK SC, Noto Sans SC, Helvetica Neue, sans-serif"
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
