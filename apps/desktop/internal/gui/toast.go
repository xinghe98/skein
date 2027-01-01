package gui

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ToastTone classifies the semantic severity of an in-app toast notification.
type ToastTone uint8

const (
	ToastToneNeutral ToastTone = iota
	ToastToneInfo
	ToastToneSuccess
	ToastToneWarning
	ToastToneDanger
)

func (t ToastTone) String() string {
	switch t {
	case ToastToneInfo:
		return "info"
	case ToastToneSuccess:
		return "success"
	case ToastToneWarning:
		return "warning"
	case ToastToneDanger:
		return "danger"
	default:
		return "neutral"
	}
}

// ToastAction describes an optional inline secondary action button inside a toast card.
type ToastAction struct {
	Label string
	Run   func()
	Keep  bool
}

// ToastSpec configures a single toast notification.
type ToastSpec struct {
	Title      string
	Body       string
	Tone       ToastTone
	Action     *ToastAction
	Duration   time.Duration
	Persistent bool
	Key        string
}

type toastTimerHandle interface {
	Stop() bool
}

type toastEntry struct {
	ID           uint64
	Spec         ToastSpec
	Duration     time.Duration
	Remaining    time.Duration
	ShownAt      time.Time
	TimerStarted time.Time
	Timer        toastTimerHandle
	TimerGen     uint64
}

type toastCenter struct {
	mu      sync.Mutex
	nextID  uint64
	entries []*toastEntry
	hovered bool

	// Test seams (nil in production -> uses time.Now and time.AfterFunc).
	nowFn       func() time.Time
	afterFuncFn func(d time.Duration, fn func()) toastTimerHandle
}

func (tc *toastCenter) now() time.Time {
	if tc.nowFn != nil {
		return tc.nowFn()
	}
	return time.Now()
}

func defaultToastDuration(tone ToastTone) time.Duration {
	m := GeneratedMetrics().Toast
	switch tone {
	case ToastToneInfo:
		return time.Duration(m.DurationInfoMs) * time.Millisecond
	case ToastToneSuccess:
		return time.Duration(m.DurationSuccessMs) * time.Millisecond
	case ToastToneWarning:
		return time.Duration(m.DurationWarningMs) * time.Millisecond
	case ToastToneDanger:
		return time.Duration(m.DurationDangerMs) * time.Millisecond
	default:
		return time.Duration(m.DurationNeutralMs) * time.Millisecond
	}
}

func resolveToastDuration(spec ToastSpec) time.Duration {
	if spec.Persistent || spec.Duration < 0 {
		return 0
	}
	if spec.Duration > 0 {
		return spec.Duration
	}
	return defaultToastDuration(spec.Tone)
}

func toastMaxVisible() int {
	if n := GeneratedMetrics().Toast.MaxVisible; n > 0 {
		return n
	}
	return 4
}

func (app *App) canScheduleToastTimersLocked() bool {
	if app.toasts.afterFuncFn != nil {
		return true
	}
	return !app.headless && app.window() != nil
}

func (app *App) armToastTimerLocked(e *toastEntry, now time.Time) {
	if e == nil || e.Duration <= 0 || e.Remaining <= 0 || app.toasts.hovered || !app.canScheduleToastTimersLocked() {
		return
	}
	if e.Timer != nil {
		e.Timer.Stop()
		e.Timer = nil
	}
	e.TimerGen++
	gen := e.TimerGen
	id := e.ID
	d := e.Remaining
	e.TimerStarted = now
	if app.toasts.afterFuncFn != nil {
		e.Timer = app.toasts.afterFuncFn(d, func() {
			app.onToastTimerFired(id, gen)
		})
		return
	}
	e.Timer = time.AfterFunc(d, func() {
		app.postUI(func() {
			app.onToastTimerFired(id, gen)
		})
	})
}

func (app *App) onToastTimerFired(id, gen uint64) {
	app.toasts.mu.Lock()
	if app.toasts.hovered {
		app.toasts.mu.Unlock()
		return
	}
	idx := -1
	for i, e := range app.toasts.entries {
		if e.ID == id {
			if e.TimerGen != gen || e.Timer == nil {
				app.toasts.mu.Unlock()
				return
			}
			e.Timer = nil
			idx = i
			break
		}
	}
	if idx < 0 {
		app.toasts.mu.Unlock()
		return
	}
	app.toasts.entries = append(app.toasts.entries[:idx], app.toasts.entries[idx+1:]...)
	if len(app.toasts.entries) == 0 {
		app.toasts.hovered = false
	}
	latestTitle, latestIsErr := latestToastMirrorLocked(app.toasts.entries)
	app.toasts.mu.Unlock()

	app.toastText = latestTitle
	app.toastIsError = latestIsErr
	app.notifyOverlay()
}

func latestToastMirrorLocked(entries []*toastEntry) (string, bool) {
	if len(entries) == 0 {
		return "", false
	}
	last := entries[len(entries)-1]
	return last.Spec.Title, last.Spec.Tone == ToastToneDanger
}

func (app *App) showToastSpec(spec ToastSpec) uint64 {
	spec.Title = strings.TrimSpace(spec.Title)
	spec.Body = strings.TrimSpace(spec.Body)
	spec.Key = strings.TrimSpace(spec.Key)
	if spec.Title == "" {
		return 0
	}
	dur := resolveToastDuration(spec)

	app.toasts.mu.Lock()
	now := app.toasts.now()

	// Deduplication: match by explicit Key when non-empty, otherwise by
	// (Key == "" && Title && Body && Tone). Refresh shownAt, reset remaining
	// duration, and reschedule timer without pushing a duplicate.
	matchIdx := -1
	for i, e := range app.toasts.entries {
		if spec.Key != "" {
			if e.Spec.Key == spec.Key {
				matchIdx = i
				break
			}
		} else if e.Spec.Key == "" &&
			e.Spec.Title == spec.Title &&
			e.Spec.Body == spec.Body &&
			e.Spec.Tone == spec.Tone {
			matchIdx = i
			break
		}
	}

	var id uint64
	if matchIdx >= 0 {
		e := app.toasts.entries[matchIdx]
		if e.Timer != nil {
			e.Timer.Stop()
			e.Timer = nil
		}
		e.TimerGen++
		e.Spec = spec
		e.Duration = dur
		e.Remaining = dur
		e.ShownAt = now
		e.TimerStarted = time.Time{}
		if matchIdx != len(app.toasts.entries)-1 {
			app.toasts.entries = append(app.toasts.entries[:matchIdx], app.toasts.entries[matchIdx+1:]...)
			app.toasts.entries = append(app.toasts.entries, e)
		}
		app.armToastTimerLocked(e, now)
		id = e.ID
	} else {
		app.toasts.nextID++
		id = app.toasts.nextID
		e := &toastEntry{
			ID:        id,
			Spec:      spec,
			Duration:  dur,
			Remaining: dur,
			ShownAt:   now,
		}
		app.toasts.entries = append(app.toasts.entries, e)
		maxVis := toastMaxVisible()
		if len(app.toasts.entries) > maxVis {
			overflow := len(app.toasts.entries) - maxVis
			for i := 0; i < overflow; i++ {
				evicted := app.toasts.entries[i]
				if evicted.Timer != nil {
					evicted.Timer.Stop()
					evicted.Timer = nil
				}
				evicted.TimerGen++
			}
			app.toasts.entries = append([]*toastEntry(nil), app.toasts.entries[overflow:]...)
		}
		app.armToastTimerLocked(e, now)
	}

	latestTitle, latestIsErr := latestToastMirrorLocked(app.toasts.entries)
	app.toasts.mu.Unlock()

	app.toastText = latestTitle
	app.toastIsError = latestIsErr
	app.notifyOverlay()
	return id
}

func (app *App) showToast(msg string, isError bool) {
	tone := ToastToneNeutral
	if isError {
		tone = ToastToneDanger
	}
	app.showToastSpec(ToastSpec{
		Title: msg,
		Tone:  tone,
	})
}

func (app *App) showToastError(msg string) {
	app.showToastDanger(msg)
}

func (app *App) showToastNeutral(title string) uint64 {
	return app.showToastSpec(ToastSpec{Title: title, Tone: ToastToneNeutral})
}

func (app *App) showToastInfo(title string) uint64 {
	return app.showToastSpec(ToastSpec{Title: title, Tone: ToastToneInfo})
}

func (app *App) showToastSuccess(title string) uint64 {
	return app.showToastSpec(ToastSpec{Title: title, Tone: ToastToneSuccess})
}

func (app *App) showToastWarning(title string) uint64 {
	return app.showToastSpec(ToastSpec{Title: title, Tone: ToastToneWarning})
}

func (app *App) showToastDanger(title string) uint64 {
	return app.showToastSpec(ToastSpec{Title: title, Tone: ToastToneDanger})
}

func (app *App) dismissToast(id uint64) {
	app.toasts.mu.Lock()
	idx := -1
	for i, e := range app.toasts.entries {
		if e.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		app.toasts.mu.Unlock()
		return
	}
	e := app.toasts.entries[idx]
	if e.Timer != nil {
		e.Timer.Stop()
		e.Timer = nil
	}
	e.TimerGen++
	app.toasts.entries = append(app.toasts.entries[:idx], app.toasts.entries[idx+1:]...)
	if len(app.toasts.entries) == 0 {
		app.toasts.hovered = false
	}
	latestTitle, latestIsErr := latestToastMirrorLocked(app.toasts.entries)
	app.toasts.mu.Unlock()

	app.toastText = latestTitle
	app.toastIsError = latestIsErr
	app.notifyOverlay()
}

func (app *App) dismissToastByKey(key string) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return
	}
	app.toasts.mu.Lock()
	idx := -1
	for i, e := range app.toasts.entries {
		if e.Spec.Key == trimmed {
			idx = i
			break
		}
	}
	if idx < 0 {
		app.toasts.mu.Unlock()
		return
	}
	e := app.toasts.entries[idx]
	if e.Timer != nil {
		e.Timer.Stop()
		e.Timer = nil
	}
	e.TimerGen++
	app.toasts.entries = append(app.toasts.entries[:idx], app.toasts.entries[idx+1:]...)
	if len(app.toasts.entries) == 0 {
		app.toasts.hovered = false
	}
	latestTitle, latestIsErr := latestToastMirrorLocked(app.toasts.entries)
	app.toasts.mu.Unlock()

	app.toastText = latestTitle
	app.toastIsError = latestIsErr
	app.notifyOverlay()
}

func (app *App) clearToast() {
	app.toasts.mu.Lock()
	for _, e := range app.toasts.entries {
		if e.Timer != nil {
			e.Timer.Stop()
			e.Timer = nil
		}
		e.TimerGen++
	}
	app.toasts.entries = nil
	app.toasts.hovered = false
	app.toasts.mu.Unlock()

	app.toastText = ""
	app.toastIsError = false
	app.notifyOverlay()
}

func (app *App) stopAllToastTimers() {
	app.toasts.mu.Lock()
	for _, e := range app.toasts.entries {
		if e.Timer != nil {
			e.Timer.Stop()
			e.Timer = nil
		}
		e.TimerGen++
	}
	app.toasts.mu.Unlock()
}

func (app *App) scheduleAllPendingToastTimers() {
	app.toasts.mu.Lock()
	if !app.canScheduleToastTimersLocked() || app.toasts.hovered {
		app.toasts.mu.Unlock()
		return
	}
	now := app.toasts.now()
	var kept []*toastEntry
	removed := false
	for _, e := range app.toasts.entries {
		if e.Duration > 0 && e.Remaining <= 0 {
			if e.Timer != nil {
				e.Timer.Stop()
				e.Timer = nil
			}
			e.TimerGen++
			removed = true
			continue
		}
		if e.Duration > 0 && e.Timer == nil {
			app.armToastTimerLocked(e, now)
		}
		kept = append(kept, e)
	}
	if removed {
		app.toasts.entries = kept
		if len(app.toasts.entries) == 0 {
			app.toasts.hovered = false
		}
		latestTitle, latestIsErr := latestToastMirrorLocked(app.toasts.entries)
		app.toasts.mu.Unlock()
		app.toastText = latestTitle
		app.toastIsError = latestIsErr
		app.notifyOverlay()
		return
	}
	app.toasts.mu.Unlock()
}

func (app *App) setToastStackHovered(hovered bool) {
	app.toasts.mu.Lock()
	if app.toasts.hovered == hovered {
		app.toasts.mu.Unlock()
		return
	}
	app.toasts.hovered = hovered
	now := app.toasts.now()

	if hovered {
		for _, e := range app.toasts.entries {
			if e.Duration > 0 && e.Timer != nil {
				e.Timer.Stop()
				e.Timer = nil
				e.TimerGen++
				if !e.TimerStarted.IsZero() {
					if elapsed := now.Sub(e.TimerStarted); elapsed > 0 {
						e.Remaining -= elapsed
						if e.Remaining < 0 {
							e.Remaining = 0
						}
					}
				}
				e.TimerStarted = time.Time{}
			}
		}
		app.toasts.mu.Unlock()
		return
	}

	var kept []*toastEntry
	removed := false
	for _, e := range app.toasts.entries {
		if e.Duration > 0 && e.Remaining <= 0 {
			e.TimerGen++
			removed = true
			continue
		}
		if e.Duration > 0 && e.Timer == nil {
			app.armToastTimerLocked(e, now)
		}
		kept = append(kept, e)
	}
	if removed {
		app.toasts.entries = kept
		latestTitle, latestIsErr := latestToastMirrorLocked(app.toasts.entries)
		app.toasts.mu.Unlock()
		app.toastText = latestTitle
		app.toastIsError = latestIsErr
		app.notifyOverlay()
		return
	}
	app.toasts.mu.Unlock()
}

func (app *App) triggerToastAction(id uint64) {
	var run func()
	shouldDismiss := false

	app.toasts.mu.Lock()
	for _, e := range app.toasts.entries {
		if e.ID == id {
			if e.Spec.Action != nil {
				run = e.Spec.Action.Run
				shouldDismiss = !e.Spec.Action.Keep
			}
			break
		}
	}
	app.toasts.mu.Unlock()

	if shouldDismiss {
		app.dismissToast(id)
	}
	if run != nil {
		run()
	}
}

func (app *App) visibleToasts() []toastEntry {
	app.toasts.mu.Lock()
	defer app.toasts.mu.Unlock()
	if len(app.toasts.entries) == 0 {
		return nil
	}
	maxVis := toastMaxVisible()
	start := 0
	if len(app.toasts.entries) > maxVis {
		start = len(app.toasts.entries) - maxVis
	}
	out := make([]toastEntry, 0, len(app.toasts.entries)-start)
	for _, e := range app.toasts.entries[start:] {
		out = append(out, toastEntry{
			ID:        e.ID,
			Spec:      e.Spec,
			Duration:  e.Duration,
			Remaining: e.Remaining,
			ShownAt:   e.ShownAt,
		})
	}
	return out
}

func (app *App) hasVisibleToasts() bool {
	app.toasts.mu.Lock()
	defer app.toasts.mu.Unlock()
	return len(app.toasts.entries) > 0
}

// -----------------------------------------------------------------------------
// Toast Visual Styling & Layout (Zeron ds/toast.luau)
// -----------------------------------------------------------------------------

func toastGlyphForTone(tone ToastTone) *ui.SVG {
	switch tone {
	case ToastToneSuccess:
		return iconCircleCheck
	case ToastToneWarning, ToastToneDanger:
		return iconTriangleAlert
	default:
		return iconInfo
	}
}

func toastToneInk(spec ThemeSpec, tone ToastTone) style.Color {
	switch tone {
	case ToastToneInfo:
		return spec.Tokens.StatusWorking
	case ToastToneSuccess:
		return spec.BadgeSuccess
	case ToastToneWarning:
		return spec.BadgeWarning
	case ToastToneDanger:
		return spec.BadgeDeletion
	default:
		return spec.UI.TextMuted
	}
}

func toastCardBg(spec ThemeSpec, tone ToastTone) style.Color {
	base := spec.Tokens.PopoverBg
	if tone == ToastToneNeutral {
		return base
	}
	return BlendOver(toastToneInk(spec, tone).Alpha(0.06), base)
}

func toastCardBorder(spec ThemeSpec, tone ToastTone) style.Color {
	base := spec.Tokens.HairlineBorder
	if tone == ToastToneNeutral {
		return base
	}
	return BlendOver(toastToneInk(spec, tone).Alpha(0.32), base)
}

func (app *App) toastTopOffset() float32 {
	top := float32(54)
	if app.showTabline && !app.settingsOpen {
		top += 32
	}
	if !app.diagDismissed && len(app.diagnostics) > 0 && !app.settingsOpen {
		top += 44
	}
	return top
}

func (app *App) toastRightOffset(winW float32) float32 {
	rightOffset := Space4
	rightW := app.rightPanelWidthSig.Get()
	if rightW <= 0 {
		rightW = app.rightPanelWidth
	}
	if app.rightPanelOpen && !app.settingsOpen && rightW > 0 && winW >= rightW+280 {
		rightOffset = rightW + Space4
	}
	return rightOffset
}

func (app *App) toastCardWidth(winW, rightOffset float32) float32 {
	w := GeneratedMetrics().Toast.Width
	if w <= 0 {
		w = 340
	}
	if winW > 0 {
		availW := winW - rightOffset - Space4
		sideW := app.sidebarWidthSig.Get()
		if sideW <= 0 {
			sideW = app.sidebarWidth
		}
		if app.sidebarOpen && !app.settingsOpen && sideW > 0 && availW-sideW >= 240 {
			availW -= sideW
		}
		w = min(w, max(float32(240), availW))
	}
	return w
}

func (app *App) renderToastStack(_ ThemeSpec) {
	c := ui.Current()
	ui.Show(func() bool {
		app.overlayRev.Get()
		app.shellRev.Get()
		app.settingsRev.Get()
		return app.securityAlert == nil && (app.hasVisibleToasts() || app.shouldShowFloatingDesktopUpdateCard())
	}, func() {
		ui.Overlay(func() {
			ui.Column().Key("toast-stack").
				OnHover(func(in bool) {
					app.setToastStackHovered(in)
				}).
				Style(
					style.Position(style.Absolute),
					style.Gap(Space2),
					style.Align(style.End),
					transitionToast().attr(),
					style.Dynamic(func() style.Attr {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.settingsRev.Get()
						winW := c.Size().Get().Width
						return style.Of(
							style.Top(app.toastTopOffset()),
							style.Right(app.toastRightOffset(winW)),
						)
					}),
				).
				Children(func() {
					app.renderDesktopUpdateFloatingCard(c)
					ui.Dynamic(func() {
						app.overlayRev.Get()
						entries := app.visibleToasts()
						// Render newest first so the latest notification anchors at the top-right edge.
						for i := len(entries) - 1; i >= 0; i-- {
							app.renderToastCard(c, entries[i])
						}
					})
				})
		})
	})
}

func (app *App) renderToastCard(c *ui.Context, entry toastEntry) {
	entryID := entry.ID
	tone := entry.Spec.Tone
	isSticky := entry.Duration == 0

	const (
		toastAnchorHeight float32 = 22
		toastTitleLineH   float32 = 20
		toastEdgeInset    float32 = Space3 - 1 // 11px: 11 + 1px column inset = 12px (Space3) optical edge for text, while keeping the 22px icon/dismiss boxes flush & symmetric.
		toastTextInsetY   float32 = (toastAnchorHeight - toastTitleLineH) / 2
	)

	ui.Row().Key(fmt.Sprintf("toast-%d", entryID)).
		Group().
		Role(ui.RoleAlert).
		Style(
			style.Padding(toastEdgeInset, toastEdgeInset, toastEdgeInset, Space4),
			style.Gap(Space3),
			style.Align(style.Start),
			style.Radius(RadiusXL),
			style.BorderWidth(1),
			transitionToast().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				app.shellRev.Get()
				winW := c.Size().Get().Width
				rightOffset := app.toastRightOffset(winW)
				spec := app.currentTheme()
				return style.Of(
					style.Width(app.toastCardWidth(winW, rightOffset)),
					style.Background(toastCardBg(spec, tone)),
					style.BorderColor(toastCardBorder(spec, tone)),
					style.Shadow(style.BoxShadow{
						X:      0,
						Y:      10,
						Blur:   28,
						Spread: 0,
						Color:  spec.Tokens.ModalShadow,
					}),
				)
			}),
		).
		Children(func() {
			// Leading 16px semantic glyph centered in the shared 22px first-line anchor band.
			ui.Box().Style(
				style.Width(16),
				style.Height(toastAnchorHeight),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				ui.Icon(toastGlyphForTone(tone)).Style(
					style.Width(16),
					style.Height(16),
					style.TextColor(func() style.Color {
						app.themeRev.Get()
						return toastToneInk(app.currentTheme(), tone)
					}),
				)
			})

			// Middle column: primary title, optional muted body, optional secondary action.
			ui.Column().Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Padding(toastTextInsetY, 0, toastTextInsetY, 0),
				style.Gap(SpaceHair),
			).Children(func() {
				ui.Text(entry.Spec.Title).Style(
					style.FontSize(13),
					style.FixedLineHeight(toastTitleLineH),
					style.FontWeight(style.Medium),
					style.TextColor(style.Palette.Text),
				)
				if entry.Spec.Body != "" {
					ui.Text(entry.Spec.Body).Style(
						style.FontSize(12),
						style.TextColor(style.Palette.TextMuted),
					)
				}
				if entry.Spec.Action != nil && strings.TrimSpace(entry.Spec.Action.Label) != "" {
					actionLabel := strings.TrimSpace(entry.Spec.Action.Label)
					ui.Row().Style(style.Padding(Space2, 0, 0, 0)).Children(func() {
						ui.ButtonBase().Key(fmt.Sprintf("btn-toast-action-%d", entryID)).
							Role(ui.RoleButton).
							Label(actionLabel).
							KeepFocus().
							Style(
								style.Padding(Space1, SpaceSnug),
								style.Radius(RadiusMD),
								style.Cursor(style.CursorPointer),
								transitionInteractiveColors().attr(),
								style.Dynamic(func() style.Attr {
									app.themeRev.Get()
									spec := app.currentTheme()
									return style.Of(
										style.Background(spec.Tokens.SecondaryBtnBg),
										style.Hover(style.Background(spec.Tokens.SecondaryBtnHover)),
										style.Pressed(style.Background(spec.Tokens.SecondaryBtnActive)),
									)
								}),
							).
							OnClick(func() {
								app.triggerToastAction(entryID)
							}).
							Children(func() {
								ui.Text(actionLabel).Style(
									style.FontSize(12),
									style.FontWeight(style.Medium),
									style.TextColor(style.Palette.Text),
								)
							})
					})
				}
			})

			// Trailing quiet dismiss icon button: always visible on sticky/danger toasts,
			// hover-revealed with asymmetric hover-intent delay on auto-dismissing toasts.
			dismissRadius := max(RadiusSM, NestedRadius(RadiusXL, 1+toastEdgeInset))
			dismissTransition := transitionInteractiveColors().attr()
			if !isSticky {
				dismissTransition = transitionHoverRevealAsymmetric().attr()
			}
			dismissAttrs := []style.Attr{
				style.Width(toastAnchorHeight),
				style.Height(toastAnchorHeight),
				style.Radius(dismissRadius),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.NoShrink(true),
				style.Cursor(style.CursorPointer),
				dismissTransition,
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return style.Of(
						style.Hover(style.Background(spec.Tokens.SecondaryBtnBg)),
						style.Pressed(style.Background(spec.Tokens.SecondaryBtnHover)),
					)
				}),
			}
			if !isSticky {
				dismissAttrs = append(dismissAttrs,
					style.Opacity(0),
					style.GroupHover(style.Opacity(1)),
					style.GroupFocusWithin(style.Opacity(1)),
				)
			}

			ui.ButtonBase().Key(fmt.Sprintf("btn-toast-dismiss-%d", entryID)).
				Role(ui.RoleButton).
				Label(func() string {
					app.shellRev.Get()
					return app.msgs().ToastDismissLabel()
				}).
				KeepFocus().
				Style(dismissAttrs...).
				OnClick(func() {
					app.dismissToast(entryID)
				}).
				Children(func() {
					ui.Icon(iconX).Style(
						style.Width(14),
						style.Height(14),
						style.TextColor(style.Palette.TextMuted),
					)
				})
		})
}
