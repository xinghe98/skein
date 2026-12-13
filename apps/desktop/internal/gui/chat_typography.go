package gui

import s "github.com/egoist/mygo/style"

// Native session typography tiers for chat prose, composer, reasoning,
// activity rows, and inline metadata. App chrome continues to use bundled
// Geist via platformDefaultUIFont(), while chat session text uses the native
// OS sans stack via platformChatFont().
const (
	chatBodyFontSize       = float32(15)
	chatBodyLineHeight     = float32(1.625) // relaxed body leading
	chatComposerLineHeight = float32(1.54)  // 20/13 composer leading
	chatThoughtFontSize    = float32(14)
	chatThoughtLineHeight  = float32(1.55)
	chatRowFontSize        = float32(13) // assistant meta row, activity summary bar, tool rows, subagent row titles
	chatDetailFontSize     = float32(12) // code fence title, table header bar, activity details, subagent chip, turn metrics, peer artifacts label
	chatBadgeFontSize      = float32(11) // micro pills: active/failed/status badges, diff stats, duration, micro headers, peer trigger & est pills
	chatCodeSizeRatio      = float32(13.0 / 15.0)
	chatCodeLineHeight     = float32(1.5)
)

// chatHeadingScale defines the calm H1-H6 markdown heading scale ladder.
var chatHeadingScale = [6]float32{1.2857, 1.1429, 1.0714, 1.00, 1.00, 1.00}

// chatProseStyle applies the native chat font stack, body size, and relaxed
// leading used for user messages, search/flash overlays, and prose blocks.
func chatProseStyle() s.Attr {
	return s.Of(
		s.Font(platformChatFont()),
		s.FontSize(chatBodyFontSize),
		s.LineHeight(chatBodyLineHeight),
	)
}
