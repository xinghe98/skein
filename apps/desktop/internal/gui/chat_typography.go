package gui

import s "github.com/egoist/mygo/style"

// Native session typography tiers for chat prose, composer, reasoning,
// activity rows, and inline metadata. Both app chrome (platformDefaultUIFont)
// and chat prose (platformChatFont) share bundled 2D-antialiased Geist for
// Latin/digits with 2D CJK fallbacks, while code surfaces use
// platformCodeFont() with explicit 2D CJK fallback.
//
// All Markdown text sizes and line heights align to exact integer DIPs at the
// 15px body / 14px thought base so 1.0x (96 DPI) rendering stays crisp without
// fractional vertical baseline drift.
const (
	chatBodyFontSize          = float32(15)
	chatBodyLineHeight        = float32(1.6)           // exact 24px
	chatComposerLineHeight    = float32(1.54)          // 20/13 composer leading
	chatThoughtFontSize       = float32(14)
	chatThoughtLineHeight     = float32(22.0 / 14.0)   // exact 22px
	chatRowFontSize           = float32(13)            // assistant meta row, activity summary bar, tool rows, subagent row titles
	chatDetailFontSize        = float32(12)            // code fence title, table header bar, activity details, subagent chip, turn metrics, peer artifacts label
	chatBadgeFontSize         = float32(11)            // micro pills: active/failed/status badges, diff stats, duration, micro headers, peer trigger & est pills
	chatCodeSizeRatio         = float32(13.0 / 15.0)   // exact 13px
	chatCodeLineHeight        = float32(20.0 / 13.0)   // exact 20px
	chatThoughtCodeSizeRatio  = float32(12.0 / 14.0)   // exact 12px
	chatThoughtCodeLineHeight = float32(18.0 / 12.0)   // exact 18px
)

// chatHeadingScale defines the exact integer-DIP Atelier Editorial H1-H6
// heading ladder at 15px body base (21, 18, 16, 15, 14, 13px).
var chatHeadingScale = [6]float32{
	21.0 / 15.0,
	18.0 / 15.0,
	16.0 / 15.0,
	1.0,
	14.0 / 15.0,
	13.0 / 15.0,
}

// chatProseStyle applies the native chat font stack, body size, and relaxed
// leading used for user messages, search/flash overlays, and prose blocks.
func chatProseStyle() s.Attr {
	return s.Of(
		s.Font(platformChatFont()),
		s.FontSize(chatBodyFontSize),
		s.LineHeight(chatBodyLineHeight),
	)
}
