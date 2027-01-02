package gui

import (
	_ "embed"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

//go:embed mascot/sidebar_working.png
var sidebarMascotWorkingPNG []byte

//go:embed mascot/sidebar_typing.png
var sidebarMascotTypingPNG []byte

//go:embed mascot/sidebar_needs_input.png
var sidebarMascotNeedsInputPNG []byte

const (
	sidebarMascotFrameCount        = 4
	sidebarWorkingFrameDuration    = 140 * time.Millisecond
	sidebarNeedsInputFrameDuration = 190 * time.Millisecond
	sidebarMascotSize              float32 = 22
	sidebarMascotNestedSize        float32 = 18
	sidebarMascotAnimFPS           float32 = 15
	sidebarUnreadBadgeSize         float32 = 9
	sidebarUnreadBadgeCompactSize  float32 = 8

	mascotStartingStageSize        float32 = 76
	mascotStartingStageCompactSize float32 = 48
	mascotStartingInlineSize       float32 = 20
	mascotStartingChipSize         float32 = 16
	mascotStartingButtonSize       float32 = 20
)

// sidebarMascotOverlayMetrics returns the overlapping harness badge geometry
// when a mascot character is paired with harness icon(s) on its right edge.
func sidebarMascotOverlayMetrics(compact bool) (mascotSize, chipSize, logoSize, firstLeft, topOffset, stride float32) {
	if compact {
		// 18px mascot + 12px circular harness badge at (11, 6) -> 7px overlap, 23x18 total.
		return sidebarMascotNestedSize, 12, 7.5, 11, 6, 8
	}
	// 22px mascot + 14px circular harness badge at (14, 8) -> 8px overlap, 28x22 total.
	return sidebarMascotSize, 14, 9, 14, 8, 9
}

// sidebarMascotCompositeWidth computes the total horizontal footprint of the
// mascot character with harness badge(s) overlapped on its right side.
func sidebarMascotCompositeWidth(harnessCount int, compact bool) float32 {
	mascotSize, chipSize, _, firstLeft, _, stride := sidebarMascotOverlayMetrics(compact)
	if harnessCount <= 0 {
		return mascotSize
	}
	vis := harnessCount
	if vis > sidebarHarnessStackMaxVisible {
		vis = sidebarHarnessStackMaxVisible
	}
	return firstLeft + chipSize + float32(vis-1)*stride
}

var (
	sidebarWorkingMascotCache    cachedMascot
	sidebarTypingMascotCache     cachedMascot
	sidebarNeedsInputMascotCache cachedMascot
)

// sidebarMascotBitmap lazily decodes and memoizes the 4-frame horizontal sprite
// sheet for working or needs-input sidebar session cards. WORKING cards use the
// full-body working sheet while tools run (motion bounce) and the typing sheet
// (head/body locked, only the hands cycle) while the agent is replying.
func sidebarMascotBitmap(dot client.SessionCardStatusDot, motion client.SessionCardMascotMotion) *ui.Bitmap {
	switch dot {
	case client.SessionCardDotWorking:
		if motion == client.SessionCardMascotMotionTyping {
			sidebarTypingMascotCache.once.Do(func() {
				sidebarTypingMascotCache.bmp = decodeMascotBytes("sidebar_typing.png", sidebarMascotTypingPNG)
			})
			return sidebarTypingMascotCache.bmp
		}
		sidebarWorkingMascotCache.once.Do(func() {
			sidebarWorkingMascotCache.bmp = decodeMascotBytes("sidebar_working.png", sidebarMascotWorkingPNG)
		})
		return sidebarWorkingMascotCache.bmp
	case client.SessionCardDotNeedsInput:
		sidebarNeedsInputMascotCache.once.Do(func() {
			sidebarNeedsInputMascotCache.bmp = decodeMascotBytes("sidebar_needs_input.png", sidebarMascotNeedsInputPNG)
		})
		return sidebarNeedsInputMascotCache.bmp
	default:
		return nil
	}
}

// sidebarMascotPhaseOffset computes a deterministic per-session frame offset in
// [0, sidebarMascotFrameCount) using FNV-1a 32-bit hashing so sibling sessions
// animate slightly out of phase instead of moving in robotic lockstep.
func sidebarMascotPhaseOffset(sessionID string) int {
	if strings.TrimSpace(sessionID) == "" {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(sessionID))
	return int(h.Sum32() % sidebarMascotFrameCount)
}

// sidebarMascotFrameAndBob resolves the current sprite frame index [0..3] and
// subtle vertical micro-bob offset (in DIPs). The typing motion (agent replying)
// cycles frames with zero bob so the character stays still and only types.
// Headless renders and ReduceMotion deterministically hold Frame 0 with zero
// vertical offset.
func sidebarMascotFrameAndBob(dot client.SessionCardStatusDot, motion client.SessionCardMascotMotion, sessionID string, now time.Time, animate, reduceMotion bool) (frameIdx int, dy float32) {
	if !animate || reduceMotion || now.IsZero() {
		return 0, 0
	}
	var durMs int64
	var bobAmp, bobPeriod float64
	switch dot {
	case client.SessionCardDotWorking:
		durMs = sidebarWorkingFrameDuration.Milliseconds()
		if motion != client.SessionCardMascotMotionTyping {
			bobAmp = 0.55
			bobPeriod = 0.28
		}
	case client.SessionCardDotNeedsInput:
		durMs = sidebarNeedsInputFrameDuration.Milliseconds()
		bobAmp = 0.75
		bobPeriod = 0.76
	default:
		return 0, 0
	}
	ns := now.UnixNano() % int64(time.Hour)
	if ns < 0 {
		ns += int64(time.Hour)
	}
	elapsedMs := ns / int64(time.Millisecond)
	phase := sidebarMascotPhaseOffset(sessionID)
	frameIdx = (int((elapsedMs/durMs)%sidebarMascotFrameCount) + phase) % sidebarMascotFrameCount
	if bobAmp == 0 {
		return frameIdx, 0
	}
	sec := thinkingAnimSeconds(now)
	dy = float32(bobAmp * math.Sin((sec/bobPeriod)*2*math.Pi+float64(phase)*math.Pi/2))
	return frameIdx, dy
}

// mascotWorkingLoaderFrameAndBob resolves the 4-frame sprite index [0..3] and
// subtle vertical micro-bob offset (in DIPs) for the shared session-launch
// mascot loader across hero stage, timeline bottom status, worktree chip, and
// send button slots. Headless renders and ReduceMotion deterministically hold
// Frame 0 with zero vertical offset.
func mascotWorkingLoaderFrameAndBob(size float32, now time.Time, animate, reduceMotion bool) (frameIdx int, dy float32) {
	if !animate || reduceMotion || now.IsZero() {
		return 0, 0
	}
	durMs := sidebarWorkingFrameDuration.Milliseconds()
	ns := now.UnixNano() % int64(time.Hour)
	if ns < 0 {
		ns += int64(time.Hour)
	}
	elapsedMs := ns / int64(time.Millisecond)
	frameIdx = int((elapsedMs / durMs) % sidebarMascotFrameCount)
	var bobAmp, bobPeriod float64
	if size >= 40 {
		bobAmp = min(2.2, max(1.2, float64(size)*0.028))
		bobPeriod = 1.12
	} else {
		bobAmp = 0.55
		bobPeriod = 0.28
	}
	sec := thinkingAnimSeconds(now)
	dy = float32(bobAmp * math.Sin((sec/bobPeriod)*2*math.Pi))
	return frameIdx, dy
}

// drawWorkingMascotLoader paints the 4-frame chibi working mascot sprite sheet
// aspect-ratio-preserved and centered inside r, falling back to a semantic dot
// if decoding fails. Only requests animation frames when animate && !reduceMotion.
func drawWorkingMascotLoader(p *ui.Painter, r ui.Rect, fallbackCol s.Color, animate, reduceMotion bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	bmp := sidebarMascotBitmap(client.SessionCardDotWorking, client.SessionCardMascotMotionBounce)
	if bmp == nil {
		drawSidebarMascotFallbackDot(p, r, fallbackCol)
		return
	}
	bw, bh := bmp.Size()
	if bw < sidebarMascotFrameCount || bh <= 0 {
		drawSidebarMascotFallbackDot(p, r, fallbackCol)
		return
	}
	rm := reduceMotion || p.ReduceMotion()
	liveAnim := animate && !rm
	if liveAnim {
		p.AnimationFrameRate(sidebarMascotAnimFPS)
	}
	frameIdx, dy := mascotWorkingLoaderFrameAndBob(min(r.W, r.H), p.Now(), liveAnim, rm)
	fw := float32(bw) / float32(sidebarMascotFrameCount)
	fh := float32(bh)
	src := ui.Rect{
		X: float32(frameIdx) * fw,
		Y: 0,
		W: fw,
		H: fh,
	}
	scale := min(r.W/fw, r.H/fh)
	dstW := fw * scale
	dstH := fh * scale
	dst := ui.Rect{
		X: r.X + (r.W-dstW)*0.5,
		Y: r.Y + (r.H-dstH)*0.5 + dy,
		W: dstW,
		H: dstH,
	}
	p.ImageRegion(bmp, src, dst)
}

func renderWorkingMascotLoaderBox(key string, size float32, fallbackCol s.Color, accLabel string, animate, reduceMotion bool) {
	box := ui.Box().Key(key).
		Style(s.Width(size), s.Height(size), s.NoShrink(true))
	if accLabel != "" {
		box.Role(ui.RoleStatus).Label(accLabel)
	} else {
		box.AccessHidden(true)
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		drawWorkingMascotLoader(p, r, fallbackCol, animate, reduceMotion)
	})
}

func (app *App) renderSidebarMascotIndicator(
	spec ThemeSpec,
	keyPrefix string,
	th *threadItem,
	dot client.SessionCardStatusDot,
	size float32,
	animate, reduceMotion bool,
) {
	if th == nil {
		return
	}
	m := app.msgs()
	var label string
	var fallbackCol s.Color
	switch dot {
	case client.SessionCardDotWorking:
		label = m.SidebarStatusDotWorking()
		fallbackCol = spec.Tokens.StatusWorking
	case client.SessionCardDotNeedsInput:
		label = m.SidebarStatusDotNeedsInput()
		fallbackCol = spec.Tokens.StatusNeedsInput
	default:
		return
	}
	if size <= 0 {
		size = sidebarMascotSize
	}
	thID := th.ID
	ui.Box().Key(keyPrefix+"-"+thID).
		Role(ui.RoleStatus).
		Label(label).
		Tooltip(label).
		Style(
			s.Position(s.Absolute),
			s.Left(0),
			s.Top(0),
			s.Width(size),
			s.Height(size),
			s.NoShrink(true),
		).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			cur := app.threadByID(thID)
			curDot, motion := app.threadMascotState(cur)
			if curDot != dot {
				// Stale row between a status flip and the next sidebar rebuild:
				// hold the build-time sheet's resting frame.
				motion = client.ResolveSessionCardMascotMotion(dot, true)
			}
			bmp := sidebarMascotBitmap(dot, motion)
			if bmp == nil {
				drawSidebarMascotFallbackDot(p, r, fallbackCol)
				return
			}
			bw, bh := bmp.Size()
			if bw < sidebarMascotFrameCount || bh <= 0 {
				drawSidebarMascotFallbackDot(p, r, fallbackCol)
				return
			}
			rm := reduceMotion || p.ReduceMotion()
			liveAnim := animate && !rm && curDot == dot
			if liveAnim {
				p.AnimationFrameRate(sidebarMascotAnimFPS)
			}
			frameIdx, dy := sidebarMascotFrameAndBob(dot, motion, thID, p.Now(), liveAnim, rm)
			fw := float32(bw) / float32(sidebarMascotFrameCount)
			fh := float32(bh)
			src := ui.Rect{
				X: float32(frameIdx) * fw,
				Y: 0,
				W: fw,
				H: fh,
			}
			scale := min(r.W/fw, r.H/fh)
			dstW := fw * scale
			dstH := fh * scale
			dst := ui.Rect{
				X: r.X + (r.W-dstW)*0.5,
				Y: r.Y + (r.H-dstH)*0.5 + dy,
				W: dstW,
				H: dstH,
			}
			p.ImageRegion(bmp, src, dst)
		})
}

func drawSidebarMascotFallbackDot(p *ui.Painter, r ui.Rect, col s.Color) {
	resolved := resolvePainterColor(p, col)
	if resolved.A == 0 {
		return
	}
	d := min(r.W, r.H) * 0.35
	if d < 7 {
		d = 7
	}
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	p.Fill(ui.Rect{X: cx - d*0.5, Y: cy - d*0.5, W: d, H: d}, resolved, d*0.5)
}

// renderSidebarMascotWithHarnessOverlap renders the animated sidebar mascot on
// the left with the session's harness icon(s) overlapped cleanly on its lower-right
// edge inside a compact cutout-ring circular chip so both remain crystal clear
// while saving horizontal space on narrow sidebars.
func (app *App) renderSidebarMascotWithHarnessOverlap(
	spec ThemeSpec,
	th *threadItem,
	statusKeyPrefix, harnessKeyPrefix string,
	dot client.SessionCardStatusDot,
	compact bool,
	isSelFn func() bool,
	animate, reduceMotion bool,
) {
	if th == nil {
		return
	}
	harnesses := th.displayHarnesses()
	mascotSize, chipSize, logoSize, firstLeft, topOffset, stride := sidebarMascotOverlayMetrics(compact)
	totalW := sidebarMascotCompositeWidth(len(harnesses), compact)
	tip := app.threadLastTurnHarnessTooltip(th)

	vis := harnesses
	if len(vis) > sidebarHarnessStackMaxVisible {
		vis = vis[:sidebarHarnessStackMaxVisible]
	}

	ui.Box().
		Key(harnessKeyPrefix+"-mascot-wrap-"+th.ID).
		Style(
			s.Width(totalW),
			s.Height(mascotSize),
			s.NoShrink(true),
		).
		Children(func() {
			// 1. Mascot sits on the left edge (x=0, y=0) with independent RoleStatus accessibility.
			app.renderSidebarMascotIndicator(spec, statusKeyPrefix, th, dot, mascotSize, animate, reduceMotion)

			// 2. Harness chip(s) overlap the lower-right side of the mascot, painted back-to-front
			//    so the primary harness sits on top with a surface-matched 1px cutout ring.
			for i := len(vis) - 1; i >= 0; i-- {
				h := vis[i]
				idx := i
				_, shortName := harnessMarkAndShortName(h)
				leftPx := firstLeft + float32(idx)*stride
				chip := ui.Box().
					Key(fmt.Sprintf("%s-%s-%d", harnessKeyPrefix, th.ID, idx)).
					Style(
						s.Position(s.Absolute),
						s.Left(leftPx),
						s.Top(topOffset),
						s.Width(chipSize),
						s.Height(chipSize),
						s.Radius(RadiusPill),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.BorderWidth(1),
						s.Dynamic(func() s.Attr {
							app.themeRev.Get()
							app.shellRev.Get()
							curSpec := app.currentTheme()
							bg := curSpec.Tokens.TrayBg
							if idx == 0 {
								bg = curSpec.Tokens.CardBg
							}
							rowHover, rowSelected := app.effectiveSidebarRowStateBg(curSpec)
							if isSelFn != nil && isSelFn() {
								return s.Of(
									s.Background(bg),
									s.BorderColor(rowSelected),
								)
							}
							return s.Of(
								s.Background(bg),
								s.BorderColor(app.effectiveSidebarRestingBg(curSpec)),
								s.GroupHover(s.BorderColor(rowHover)),
							)
						}),
					)
				if idx == 0 && tip != "" {
					chip.Tooltip(tip)
				}
				chip.Children(func() {
					renderBrandLogo(protocol.ResolveHarnessBrand(h), logoSize).
						Label(shortName).
						Style(
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								if idx == 0 || (isSelFn != nil && isSelFn()) {
									return s.TextColor(s.Palette.Text)
								}
								return s.Of(
									s.TextColor(s.Palette.TextMuted),
									s.GroupHover(s.TextColor(s.Palette.Text)),
								)
							}),
						)
				})
			}
		})
}
