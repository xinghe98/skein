//go:build !windows

package gui

import "github.com/egoist/mygo/ui"

func platformDefaultUIFont() string {
	return GeneratedMetrics().Typography.UIFontFamily + ", PingFang SC, Noto Sans CJK SC, Noto Sans SC, Helvetica Neue, sans-serif"
}

// platformChatFont returns the non-Windows font stack for chat prose and
// Markdown, unifying Latin and digits on bundled Geist with native 2D CJK
// fallbacks (PingFang SC / Noto Sans CJK SC / Noto Sans SC).
func platformChatFont() string {
	return GeneratedMetrics().Typography.UIFontFamily + ", PingFang SC, Noto Sans CJK SC, Noto Sans SC, Helvetica Neue, sans-serif"
}

// platformCodeFont returns the non-Windows monospace font stack with explicit
// CJK fallback so CJK comments and identifiers in code blocks and inline code
// render cleanly alongside SF Mono / Menlo / JetBrains Mono.
func platformCodeFont() string {
	return "SF Mono, Menlo, JetBrains Mono, PingFang SC, Noto Sans CJK SC, Noto Sans SC, monospace"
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
