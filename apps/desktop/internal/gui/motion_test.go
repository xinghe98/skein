package gui

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func imageRGBAEqual(a, b *image.RGBA) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Bounds() == b.Bounds() && bytes.Equal(a.Pix, b.Pix)
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func TestMotionTokensInvariants(t *testing.T) {
	durations := map[string]time.Duration{
		"MotionDurationMicro":     MotionDurationMicro,
		"MotionDurationFast":      MotionDurationFast,
		"MotionDurationModal":     MotionDurationModal,
		"MotionDurationExitFast":  MotionDurationExitFast,
		"MotionDurationExitModal": MotionDurationExitModal,
		"MotionDurationContent":   MotionDurationContent,
	}
	for name, d := range durations {
		if d <= 0 || d > 250*time.Millisecond {
			t.Fatalf("%s = %v, want restrained duration in (0, 250ms]", name, d)
		}
	}
	if MotionDurationExitFast > MotionDurationFast {
		t.Fatalf("expected ExitFast (%v) <= Fast (%v)", MotionDurationExitFast, MotionDurationFast)
	}
	if MotionDurationExitModal > MotionDurationModal {
		t.Fatalf("expected ExitModal (%v) <= Modal (%v)", MotionDurationExitModal, MotionDurationModal)
	}

	colorsOnly := transitionInteractiveColors()
	if !colorsOnly.Colors || colorsOnly.Pose || colorsOnly.Opacity || colorsOnly.Flip {
		t.Fatalf("transitionInteractiveColors must animate colors only: %+v", colorsOnly)
	}
	if !colorsOnly.Animation.Oklab || colorsOnly.Animation.Duration != MotionDurationMicro {
		t.Fatalf("transitionInteractiveColors must use Oklab micro duration: %+v", colorsOnly.Animation)
	}

	named := map[string]motionTransition{
		"modalBackdrop":  transitionModalBackdrop(),
		"popover":        transitionPopover(),
		"toast":          transitionToast(),
		"overlayBar":     transitionOverlayBar(),
		"inlineBanner":   transitionInlineBanner(),
		"inlineTray":     transitionInlineTray(),
		"disclosureBody": transitionDisclosureBody(),
		"viewCrossfade":  transitionViewCrossfade(),
		"shellFade":      transitionShellFade(),
	}
	for name, tr := range named {
		if !tr.Colors {
			t.Fatalf("%s must enable Colors to avoid implicit layout Position/Size animation", name)
		}
		if len(tr.Enter) == 0 || len(tr.Exit) == 0 {
			t.Fatalf("%s must define both Enter and Exit motions", name)
		}
		if tr.ExitDuration > tr.Animation.Duration {
			t.Fatalf("%s exit duration (%v) must not exceed enter duration (%v)", name, tr.ExitDuration, tr.Animation.Duration)
		}
	}

	pop := transitionPopover()
	if !pop.Flip {
		t.Fatalf("transitionPopover must enable Flip")
	}
	spring := motionModalSpring()
	if spring.Spring.Bounce != 0 || spring.Spring.Duration != MotionDurationModal {
		t.Fatalf("motionModalSpring must be critically damped (Bounce=0, Duration=%v), got %+v", MotionDurationModal, spring.Spring)
	}
	numCT := contentTransitionNumeric()
	if !numCT.Numeric || numCT.Animation.Duration != MotionDurationContent {
		t.Fatalf("contentTransitionNumeric invalid: %+v", numCT)
	}
}

func TestMotionDefaultsEnabledForDesktopWindow(t *testing.T) {
	desktopApp := New(Options{Headless: false, InitialLocale: "en-US"})
	defer desktopApp.Close()
	if !desktopApp.motionEnabled {
		t.Fatal("expected motion enabled by default for real desktop windows (Headless: false)")
	}

	headlessDefault := New(Options{Headless: true, InitialLocale: "en-US"})
	defer headlessDefault.Close()
	if headlessDefault.motionEnabled {
		t.Fatal("expected motion disabled by default in headless mode unless EnableMotion: true")
	}

	headlessMotion := New(Options{Headless: true, EnableMotion: true, InitialLocale: "en-US"})
	defer headlessMotion.Close()
	if !headlessMotion.motionEnabled {
		t.Fatal("expected motion enabled when Headless: true with EnableMotion: true")
	}
}

func TestMotionModalEnterExitSettlesCleanly(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if tt.FrameRequested() {
		t.Fatal("expected initial boot frame to stay idle without startup motion spin")
	}

	// Open Project modal -> backdrop fade + panel spring entrance must activate.
	app.openProjectModal(false)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected active enter animation frame pending immediately after opening modal")
	}

	tt.Advance(50 * time.Millisecond)
	midEnterImg := cloneRGBA(tt.Image())

	tt.Advance(450 * time.Millisecond)
	settledEnterImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midEnterImg, settledEnterImg) {
		t.Fatal("expected modal enter transition pixels to progress between 50ms and settled state")
	}
	if tt.FrameRequested() {
		t.Fatal("expected modal enter transition to settle completely idle after 500ms")
	}

	// Dismiss modal with Escape -> backdrop exit fade must run and clean up completely.
	tt.Key(0, ui.KeyEscape)
	if ensureBool(&app.projectModalOpen).Get() {
		t.Fatal("expected Escape to close project modal")
	}
	if !tt.FrameRequested() {
		t.Fatal("expected exit fade animation pending right after dismissing modal")
	}

	tt.Advance(50 * time.Millisecond)
	midExitImg := cloneRGBA(tt.Image())

	tt.Advance(400 * time.Millisecond)
	settledExitImg := cloneRGBA(tt.Image())
	if imageRGBAEqual(midExitImg, settledExitImg) {
		t.Fatal("expected modal exit fade pixels to progress between 50ms and cleared state")
	}
	if tt.FrameRequested() {
		t.Fatal("expected modal exit ghost to clean up and leave tester idle")
	}
}

func TestMotionToastShellSettingsPanelsAndDrawersSettleIdle(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if tt.FrameRequested() {
		t.Fatal("expected initial frame idle")
	}

	// 1. Toast enter and exit
	app.showToast("Transition verified", false)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected toast enter animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected toast enter animation settled idle")
	}
	app.clearToast()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected toast exit animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected toast exit animation settled idle")
	}

	// 2. Workspace <-> Settings shell crossfade & Settings page crossfade
	app.openSettings(settingsPageGeneral)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Settings shell crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected Settings shell crossfade settled idle")
	}

	app.selectSettingsPage(settingsPageAppearance)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected Settings page crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected Settings page crossfade settled idle")
	}

	app.closeSettings()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected returning to workspace crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected workspace return settled idle")
	}

	// 3. Right panel open slide-in, tab crossfade & sidebar Attention/Projects view crossfade
	app.rightPanelOpen = true
	app.notifyShell()
	app.notifyDiff()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected opening right panel slide-in animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected opening right panel slide-in settled idle")
	}

	app.rightTab = rightTabFiles
	app.notifyDiff()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected right panel tab crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected right panel tab crossfade settled idle")
	}

	app.sidebarView = "attention"
	app.notifySidebar()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected sidebar view crossfade pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected sidebar view crossfade settled idle")
	}

	// 4. Terminal drawer, sidebar, and right panel reopen slide-in & settle
	app.toggleTerminal(true)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected terminal drawer entrance animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected terminal drawer entrance settled idle")
	}

	app.sidebarOpen = false
	app.notifyShell()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	app.sidebarOpen = true
	app.notifyShell()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected reopened sidebar slide-in animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected reopened sidebar slide-in settled idle")
	}

	app.rightPanelOpen = false
	app.notifyShell()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	app.rightPanelOpen = true
	app.notifyShell()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected reopened right panel slide-in animation pending")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected reopened right panel slide-in settled idle")
	}

	// 5. Anchored popover (Commit popover) enter & exit settle
	ensureBool(&app.commitPopoverOpen).Set(true)
	app.notifyOverlay()
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected commit popover enter animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected commit popover enter settled idle")
	}
	ensureBool(&app.commitPopoverOpen).Set(false)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected commit popover exit animation pending")
	}
	tt.Advance(400 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected commit popover exit settled idle")
	}

	// 6. Zeron anchored composer popovers (Access, Place/Where, Model) enter & exit settle cleanly
	for _, tc := range []struct {
		name  string
		open  func()
		close func()
	}{
		{"access", func() { app.openAccessPopover() }, func() { app.closeAccessPopover() }},
		{"where", func() { app.openWherePopover() }, func() { app.closeWherePopover() }},
		{"model", func() { app.openModelPicker(false) }, func() { app.closeModelPicker() }},
	} {
		tc.open()
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatalf("expected %s popover enter animation pending", tc.name)
		}
		tt.Advance(400 * time.Millisecond)
		if tt.FrameRequested() {
			t.Fatalf("expected %s popover enter settled idle", tc.name)
		}
		tc.close()
		tt.Frame()
		if !tt.FrameRequested() {
			t.Fatalf("expected %s popover exit animation pending", tc.name)
		}
		tt.Advance(400 * time.Millisecond)
		if tt.FrameRequested() {
			t.Fatalf("expected %s popover exit settled idle", tc.name)
		}
	}
}

func TestMotionReduceMotionDisablesSpatialTravelAndKeepsControlsClickable(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 920, 580, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if tt.FrameRequested() {
		t.Fatal("expected initial frame idle under ReduceMotion")
	}

	// Open Project modal at minimum 920x580 viewport under ReduceMotion.
	app.openProjectModal(false)
	tt.Frame()

	initialRect, ok := tt.Find(app.msgs().ProjectModalTitle())
	if !ok {
		t.Fatal("expected project modal title visible immediately under ReduceMotion")
	}

	tt.Advance(450 * time.Millisecond)
	settledRect, ok := tt.Find(app.msgs().ProjectModalTitle())
	if !ok {
		t.Fatal("expected project modal title visible after settling under ReduceMotion")
	}
	if initialRect != settledRect {
		t.Fatalf("under ReduceMotion, modal spatial bounds must not shift: initial=%+v settled=%+v", initialRect, settledRect)
	}
	if tt.FrameRequested() {
		t.Fatal("expected ReduceMotion modal opacity fade to settle cleanly")
	}

	// Cancel button must remain cleanly clickable at 920x580.
	if err := tt.Click(app.msgs().CommonCancel()); err != nil {
		t.Fatalf("click Cancel under ReduceMotion at 920x580: %v", err)
	}
	if ensureBool(&app.projectModalOpen).Get() {
		t.Fatal("expected Cancel click to close project modal")
	}
	tt.Advance(450 * time.Millisecond)
	if tt.FrameRequested() {
		t.Fatal("expected closed modal to settle cleanly under ReduceMotion")
	}
}
