package gui

import (
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type fakeToastTimer struct {
	mu       sync.Mutex
	fireAt   time.Time
	fn       func()
	stopped  bool
	fired    bool
	duration time.Duration
}

func (ft *fakeToastTimer) Stop() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if ft.stopped || ft.fired {
		return false
	}
	ft.stopped = true
	return true
}

type fakeToastClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeToastTimer
}

func newFakeToastClock(start time.Time) *fakeToastClock {
	return &fakeToastClock{now: start}
}

func (fc *fakeToastClock) Now() time.Time {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.now
}

func (fc *fakeToastClock) AfterFunc(d time.Duration, fn func()) toastTimerHandle {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	ft := &fakeToastTimer{
		fireAt:   fc.now.Add(d),
		fn:       fn,
		duration: d,
	}
	fc.timers = append(fc.timers, ft)
	return ft
}

func (fc *fakeToastClock) Advance(d time.Duration) {
	fc.mu.Lock()
	target := fc.now.Add(d)
	fc.mu.Unlock()

	for {
		fc.mu.Lock()
		var next *fakeToastTimer
		for _, ft := range fc.timers {
			ft.mu.Lock()
			active := !ft.stopped && !ft.fired && !ft.fireAt.After(target)
			ft.mu.Unlock()
			if !active {
				continue
			}
			if next == nil || ft.fireAt.Before(next.fireAt) {
				next = ft
			}
		}
		if next == nil {
			fc.now = target
			fc.mu.Unlock()
			return
		}
		next.mu.Lock()
		next.fired = true
		fn := next.fn
		fireAt := next.fireAt
		next.mu.Unlock()
		fc.now = fireAt
		fc.mu.Unlock()

		if fn != nil {
			fn()
		}
	}
}

func (fc *fakeToastClock) activeTimerCount() int {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	n := 0
	for _, ft := range fc.timers {
		ft.mu.Lock()
		if !ft.stopped && !ft.fired {
			n++
		}
		ft.mu.Unlock()
	}
	return n
}

func installFakeToastClock(app *App, start time.Time) *fakeToastClock {
	clk := newFakeToastClock(start)
	app.toasts.mu.Lock()
	app.toasts.nowFn = clk.Now
	app.toasts.afterFuncFn = clk.AfterFunc
	app.toasts.mu.Unlock()
	return clk
}

func TestToastDefaultDurationsMatchDesignTokens(t *testing.T) {
	m := GeneratedMetrics().Toast
	if m.Width != 340 || m.MaxVisible != 4 {
		t.Fatalf("unexpected generated toast metrics: %+v", m)
	}
	want := map[ToastTone]time.Duration{
		ToastToneNeutral: 4000 * time.Millisecond,
		ToastToneInfo:    4000 * time.Millisecond,
		ToastToneSuccess: 4000 * time.Millisecond,
		ToastToneWarning: 7000 * time.Millisecond,
		ToastToneDanger:  0,
	}
	for tone, wantDur := range want {
		if got := defaultToastDuration(tone); got != wantDur {
			t.Errorf("defaultToastDuration(%s) = %v, want %v", tone, got, wantDur)
		}
	}

	if got := resolveToastDuration(ToastSpec{Title: "x", Tone: ToastToneInfo, Persistent: true}); got != 0 {
		t.Errorf("Persistent toast duration = %v, want 0", got)
	}
	if got := resolveToastDuration(ToastSpec{Title: "x", Tone: ToastToneInfo, Duration: -1}); got != 0 {
		t.Errorf("Negative duration toast = %v, want 0", got)
	}
	if got := resolveToastDuration(ToastSpec{Title: "x", Tone: ToastToneDanger, Duration: 2500 * time.Millisecond}); got != 2500*time.Millisecond {
		t.Errorf("Explicit duration override on danger toast = %v, want 2.5s", got)
	}
}

func TestToastDeduplicationByKeyAndTuple(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clk := installFakeToastClock(app, base)

	// 1. Dedupe by explicit Key refreshes shownAt, updates content, and resets full timer.
	id1 := app.showToastSpec(ToastSpec{
		Key:   "sync-job",
		Title: "Syncing host",
		Body:  "Step 1",
		Tone:  ToastToneInfo,
	})
	clk.Advance(3 * time.Second)
	id2 := app.showToastSpec(ToastSpec{
		Key:   "sync-job",
		Title: "Syncing host (retry)",
		Body:  "Step 2",
		Tone:  ToastToneInfo,
	})
	if id1 != id2 {
		t.Fatalf("expected matching Key to reuse entry ID: got %d vs %d", id1, id2)
	}
	vis := app.visibleToasts()
	if len(vis) != 1 {
		t.Fatalf("expected 1 toast after Key dedupe, got %d", len(vis))
	}
	if vis[0].Spec.Title != "Syncing host (retry)" || vis[0].Spec.Body != "Step 2" {
		t.Fatalf("expected Key dedupe to update spec, got %+v", vis[0].Spec)
	}
	if !vis[0].ShownAt.Equal(base.Add(3 * time.Second)) {
		t.Fatalf("expected ShownAt refreshed to +3s, got %v", vis[0].ShownAt)
	}
	// 2s later (5s total since original push, only 2s since refresh) must still be alive.
	clk.Advance(2 * time.Second)
	if len(app.visibleToasts()) != 1 {
		t.Fatalf("expected refreshed toast to remain visible 2s after refresh")
	}
	// Another 2s (4s since refresh) must auto-dismiss.
	clk.Advance(2 * time.Second)
	if len(app.visibleToasts()) != 0 {
		t.Fatalf("expected refreshed toast to expire 4s after refresh")
	}

	// 2. Dedupe by (Key == "" && Title && Body && Tone).
	idA := app.showToastSpec(ToastSpec{Title: "Copied", Body: "main.go", Tone: ToastToneSuccess})
	clk.Advance(2500 * time.Millisecond)
	idA2 := app.showToastSpec(ToastSpec{Title: "Copied", Body: "main.go", Tone: ToastToneSuccess})
	if idA != idA2 {
		t.Fatalf("expected matching (Title, Body, Tone) to reuse ID: got %d vs %d", idA, idA2)
	}
	// Different Tone or Body creates a new entry.
	idB := app.showToastSpec(ToastSpec{Title: "Copied", Body: "main.go", Tone: ToastToneInfo})
	idC := app.showToastSpec(ToastSpec{Title: "Copied", Body: "other.go", Tone: ToastToneSuccess})
	if idB == idA || idC == idA || idB == idC {
		t.Fatalf("expected distinct entries for different tone/body, got %d, %d, %d", idA, idB, idC)
	}
	if len(app.visibleToasts()) != 3 {
		t.Fatalf("expected 3 visible toasts, got %d", len(app.visibleToasts()))
	}
}

func TestToastStackMaxVisibleCap(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clk := installFakeToastClock(app, base)

	for i := 1; i <= 6; i++ {
		app.showToastInfo(fmt.Sprintf("Toast %d", i))
	}
	vis := app.visibleToasts()
	if len(vis) != GeneratedMetrics().Toast.MaxVisible {
		t.Fatalf("visibleToasts len = %d, want %d", len(vis), GeneratedMetrics().Toast.MaxVisible)
	}
	wantTitles := []string{"Toast 3", "Toast 4", "Toast 5", "Toast 6"}
	for i, want := range wantTitles {
		if vis[i].Spec.Title != want {
			t.Errorf("visible[%d].Title = %q, want %q", i, vis[i].Spec.Title, want)
		}
	}
	if clk.activeTimerCount() != 4 {
		t.Errorf("expected evicted toasts' timers stopped (active=%d, want 4)", clk.activeTimerCount())
	}
	if app.toastText != "Toast 6" || app.toastIsError {
		t.Errorf("mirror mismatch: toastText=%q toastIsError=%v", app.toastText, app.toastIsError)
	}
}

func TestToastAutoDismissHoverPauseAndResume(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clk := installFakeToastClock(app, base)

	app.showToastInfo("Building workspace")
	if len(app.visibleToasts()) != 1 {
		t.Fatalf("expected 1 toast")
	}

	// Advance 1.5s then hover over stack -> 2.5s remaining should be frozen.
	clk.Advance(1500 * time.Millisecond)
	app.setToastStackHovered(true)
	if clk.activeTimerCount() != 0 {
		t.Fatalf("expected all toast timers paused while hovered, active=%d", clk.activeTimerCount())
	}

	// Stay hovered for 20s -> must NOT expire.
	clk.Advance(20 * time.Second)
	vis := app.visibleToasts()
	if len(vis) != 1 {
		t.Fatalf("expected hovered toast to remain visible, got %d", len(vis))
	}
	if vis[0].Remaining != 2500*time.Millisecond {
		t.Fatalf("remaining = %v, want 2.5s", vis[0].Remaining)
	}

	// Unhover -> resumes with remaining 2.5s.
	app.setToastStackHovered(false)
	if clk.activeTimerCount() != 1 {
		t.Fatalf("expected timer resumed on unhover, active=%d", clk.activeTimerCount())
	}
	clk.Advance(2400 * time.Millisecond)
	if len(app.visibleToasts()) != 1 {
		t.Fatalf("expected toast still visible 100ms before expiry")
	}
	clk.Advance(100 * time.Millisecond)
	if len(app.visibleToasts()) != 0 {
		t.Fatalf("expected toast auto-dismissed after remaining 2.5s elapsed")
	}
	if app.toastText != "" || app.toastIsError {
		t.Fatalf("expected mirror cleared after auto-dismiss, got text=%q isErr=%v", app.toastText, app.toastIsError)
	}
}

func TestToastStickyDangerNeverAutoDismissesAndManualDismissWorks(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clk := installFakeToastClock(app, base)

	id := app.showToastDanger("Remote host disconnected")
	if !app.toastIsError || app.toastText != "Remote host disconnected" {
		t.Fatalf("expected danger toast mirror, got text=%q isErr=%v", app.toastText, app.toastIsError)
	}
	if clk.activeTimerCount() != 0 {
		t.Fatalf("expected danger toast to be sticky with 0 active timers, got %d", clk.activeTimerCount())
	}

	clk.Advance(10 * time.Minute)
	if len(app.visibleToasts()) != 1 {
		t.Fatalf("expected sticky danger toast to remain after 10m")
	}

	app.dismissToast(id)
	if len(app.visibleToasts()) != 0 {
		t.Fatalf("expected sticky danger toast dismissed manually")
	}
	if app.toastText != "" || app.toastIsError {
		t.Fatalf("expected mirror cleared after manual dismiss, got text=%q isErr=%v", app.toastText, app.toastIsError)
	}
}

func TestToastActionCallbackAndKeepFlag(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. Default Keep=false dismisses toast and invokes Run safely (including re-entrant toast push).
	ranDismiss := false
	id1 := app.showToastSpec(ToastSpec{
		Title: "Update ready",
		Tone:  ToastToneInfo,
		Action: &ToastAction{
			Label: "Apply",
			Run: func() {
				ranDismiss = true
				app.showToastSuccess("Applied")
			},
		},
	})
	app.triggerToastAction(id1)
	if !ranDismiss {
		t.Fatal("expected action Run callback to execute")
	}
	vis := app.visibleToasts()
	if len(vis) != 1 || vis[0].Spec.Title != "Applied" {
		t.Fatalf("expected original toast dismissed and follow-up toast present, got %+v", vis)
	}
	app.clearToast()

	// 2. Keep=true invokes Run and keeps the toast visible.
	ranKeep := 0
	id2 := app.showToastSpec(ToastSpec{
		Title: "Diagnostics available",
		Tone:  ToastToneWarning,
		Action: &ToastAction{
			Label: "Inspect",
			Keep:  true,
			Run: func() {
				ranKeep++
			},
		},
	})
	app.triggerToastAction(id2)
	if ranKeep != 1 {
		t.Fatalf("expected Keep action Run called once, got %d", ranKeep)
	}
	vis = app.visibleToasts()
	if len(vis) != 1 || vis[0].ID != id2 {
		t.Fatalf("expected Keep=true toast to remain visible, got %+v", vis)
	}
}

func TestToastScheduleAllPendingTimers(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// Enqueue before any timer scheduler / window is attached.
	app.showToastWarning("Queued early")
	if len(app.visibleToasts()) != 1 {
		t.Fatalf("expected early toast stored in stack")
	}

	// Now attach fake scheduler and arm pending timers (mirrors AttachWindow).
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clk := installFakeToastClock(app, base)
	app.scheduleAllPendingToastTimers()
	if clk.activeTimerCount() != 1 {
		t.Fatalf("expected 1 pending toast timer armed, got %d", clk.activeTimerCount())
	}

	clk.Advance(6900 * time.Millisecond)
	if len(app.visibleToasts()) != 1 {
		t.Fatalf("expected warning toast (7s) still visible at 6.9s")
	}
	clk.Advance(100 * time.Millisecond)
	if len(app.visibleToasts()) != 0 {
		t.Fatalf("expected warning toast expired at 7.0s")
	}
}

func TestToastWCAGContrastAllThemesAndTones(t *testing.T) {
	const (
		minAA      = 4.5
		minNonText = 3.0
	)
	tones := []ToastTone{
		ToastToneNeutral,
		ToastToneInfo,
		ToastToneSuccess,
		ToastToneWarning,
		ToastToneDanger,
	}
	themes := BuiltinThemes()
	if len(themes) != 6 {
		t.Fatalf("expected 6 built-in themes, got %d", len(themes))
	}

	for _, spec := range themes {
		for _, tone := range tones {
			bg := toastCardBg(spec, tone)
			titleRatio := ContrastRatio(spec.UI.Text, bg)
			if titleRatio < minAA {
				t.Errorf("theme %q tone %s title contrast = %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
					spec.Name, tone, titleRatio, minAA, spec.UI.Text, bg)
			}
			bodyRatio := ContrastRatio(spec.UI.TextMuted, bg)
			if bodyRatio < minAA {
				t.Errorf("theme %q tone %s body contrast = %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
					spec.Name, tone, bodyRatio, minAA, spec.UI.TextMuted, bg)
			}
			glyph := toastToneInk(spec, tone)
			glyphRatio := ContrastRatio(glyph, bg)
			if glyphRatio < minNonText {
				t.Errorf("theme %q tone %s glyph contrast = %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
					spec.Name, tone, glyphRatio, minNonText, glyph, bg)
			}
			actionBg := BlendOver(spec.Tokens.SecondaryBtnBg, bg)
			actionRatio := ContrastRatio(spec.UI.Text, actionBg)
			if actionRatio < minAA {
				t.Errorf("theme %q tone %s action button contrast = %.2f:1 < %.1f:1",
					spec.Name, tone, actionRatio, minAA)
			}
		}
	}
}

func TestToastStackHeadlessRenderSmoke(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})

	actionRan := false
	app.showToastSpec(ToastSpec{
		Title: "Workspace synced",
		Body:  "All 3 repositories are up to date.",
		Tone:  ToastToneSuccess,
		Action: &ToastAction{
			Label: "View diff",
			Run:   func() { actionRan = true },
		},
	})
	app.showToastDanger("Connection lost")
	tt.Frame()

	if !tt.HasText("Workspace synced") || !tt.HasText("All 3 repositories are up to date.") {
		t.Fatalf("expected success toast title and body rendered; texts=%v", tt.Texts())
	}
	if !tt.HasText("View diff") {
		t.Fatalf("expected action button rendered; texts=%v", tt.Texts())
	}
	if !tt.HasText("Connection lost") {
		t.Fatalf("expected danger toast rendered; texts=%v", tt.Texts())
	}

	// Verify toast sits in the top-right quadrant of the 1280x760 window (clearing header & bottom controls).
	r, ok := tt.Find("Connection lost")
	if !ok {
		t.Fatal("expected to locate danger toast rect")
	}
	if r.X < 800 || r.Y < 48 || r.Y > 200 {
		t.Fatalf("expected top-right toast placement, got rect=%+v", r)
	}

	// Clicking the action button fires callback and dismisses that toast.
	if err := tt.Click("View diff"); err != nil {
		t.Fatalf("click toast action: %v", err)
	}
	tt.Frame()
	if !actionRan {
		t.Fatal("expected clicking View diff action button to invoke callback")
	}
	if tt.HasText("Workspace synced") {
		t.Fatal("expected non-Keep toast dismissed after clicking action button")
	}
	if !tt.HasText("Connection lost") {
		t.Fatal("expected remaining danger toast still rendered")
	}

	// Security alert hides the toast stack cleanly.
	app.securityAlert = &securityAlertState{Host: "example.local", Expected: "AA", Actual: "BB"}
	app.notifyOverlay()
	tt.Frame()
	if tt.HasText("Connection lost") {
		t.Fatal("expected toast stack hidden while securityAlert is active")
	}
	app.securityAlert = nil
	app.clearToast()
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("static effects: %v", s)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}
}

func TestToastCardVerticalAlignment(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "zh-CN"})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})

	cases := []ToastSpec{
		{
			Title:      "Short English toast message",
			Tone:       ToastToneDanger,
			Persistent: true,
		},
		{
			Title:      "远端主机已断开连接，请检查网络",
			Tone:       ToastToneDanger,
			Persistent: true,
		},
		{
			Title:      "工作区已同步完成",
			Body:       "全部 3 个仓库均已是最新提交，无需额外操作。",
			Tone:       ToastToneSuccess,
			Persistent: true,
		},
		{
			Title:      "发现新的版本更新可用",
			Body:       "包含多项界面体验与稳定性修复。",
			Tone:       ToastToneWarning,
			Persistent: true,
			Action: &ToastAction{
				Label: "查看更新",
				Run:   func() {},
			},
		},
	}
	for _, spec := range cases {
		app.showToastSpec(spec)
	}
	tt.Frame()

	var cards []ui.Rect
	var dismissButtons []ui.Rect
	dismissLabel := app.msgs().ToastDismissLabel()
	for _, ai := range tt.AccessAll() {
		if ai.Role == ui.RoleAlert && ai.Bounds.X > 800 {
			cards = append(cards, ai.Bounds)
		}
		if ai.Name == dismissLabel {
			dismissButtons = append(dismissButtons, ai.Bounds)
		}
	}
	if len(cards) != len(cases) || len(dismissButtons) != len(cases) {
		t.Fatalf("expected %d toast cards and dismiss buttons, got cards=%d dismiss=%d", len(cases), len(cards), len(dismissButtons))
	}

	// Render order is newest-first in the stack.
	for i := range cases {
		spec := cases[len(cases)-1-i]
		card := cards[i]
		dismiss := dismissButtons[i]

		titleRect, ok := tt.Find(spec.Title)
		if !ok {
			t.Fatalf("toast %d (%q): title rect not found", i, spec.Title)
		}

		// Dismiss button vertical center must align with the first line of the title (20px fixed line height).
		titleFirstLineCenterY := titleRect.Y + 10
		dismissCenterY := dismiss.Y + dismiss.H/2
		if diff := math.Abs(float64(titleFirstLineCenterY - dismissCenterY)); diff > 0.5 {
			t.Errorf("toast %d (%q): title first-line centerY=%.2f vs dismiss centerY=%.2f (diff=%.2f > 0.5)",
				i, spec.Title, titleFirstLineCenterY, dismissCenterY, diff)
		}

		// Dismiss button must sit symmetrically from the top and right inner border edges.
		topGap := dismiss.Y - (card.Y + 1)
		rightGap := (card.X + card.W - 1) - (dismiss.X + dismiss.W)
		if diff := math.Abs(float64(topGap - rightGap)); diff > 0.5 {
			t.Errorf("toast %d (%q): dismiss topGap=%.2f vs rightGap=%.2f (diff=%.2f > 0.5)",
				i, spec.Title, topGap, rightGap, diff)
		}

		// Single-line toasts (no body, no action) must also be vertically centered within the card.
		if spec.Body == "" && spec.Action == nil {
			cardCenterY := card.Y + card.H/2
			if diff := math.Abs(float64(dismissCenterY - cardCenterY)); diff > 0.5 {
				t.Errorf("single-line toast %d (%q): dismiss centerY=%.2f vs card centerY=%.2f (diff=%.2f > 0.5)",
					i, spec.Title, dismissCenterY, cardCenterY, diff)
			}
			botGap := (card.Y + card.H - 1) - (dismiss.Y + dismiss.H)
			if diff := math.Abs(float64(topGap - botGap)); diff > 0.5 {
				t.Errorf("single-line toast %d (%q): dismiss topGap=%.2f vs botGap=%.2f (diff=%.2f > 0.5)",
					i, spec.Title, topGap, botGap, diff)
			}
		}
	}
}
