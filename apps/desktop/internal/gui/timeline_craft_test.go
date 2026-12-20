package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestMotionAsymmetricHoverRevealTransitionInvariants(t *testing.T) {
	tr := transitionHoverRevealAsymmetric()
	if !tr.Opacity || !tr.Colors {
		t.Fatalf("transitionHoverRevealAsymmetric must enable Opacity and Colors: %+v", tr)
	}
	if !tr.Animation.Oklab {
		t.Fatalf("transitionHoverRevealAsymmetric must enable Oklab color interpolation: %+v", tr)
	}
	if tr.Animation.Duration != MotionDurationMicro || tr.ExitDuration != MotionDurationMicro {
		t.Fatalf("transitionHoverRevealAsymmetric durations = (%v, %v), want (%v, %v)",
			tr.Animation.Duration, tr.ExitDuration, MotionDurationMicro, MotionDurationMicro)
	}
	if tr.Animation.Delay != HoverEnterDelay || tr.Delay != HoverEnterDelay {
		t.Fatalf("transitionHoverRevealAsymmetric enter delay = (%v, %v), want %v",
			tr.Animation.Delay, tr.Delay, HoverEnterDelay)
	}
	if tr.ExitDelay != HoverLeaveDelay {
		t.Fatalf("transitionHoverRevealAsymmetric exit delay = %v, want %v", tr.ExitDelay, HoverLeaveDelay)
	}
	if tr.ExitDelay < tr.Animation.Delay {
		t.Fatalf("asymmetric hover delay must linger longer on exit (%v) than enter (%v)",
			tr.ExitDelay, tr.Animation.Delay)
	}
}

func TestTimelineJumpLatestFloatingPillVisibilityAndClick(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 801, MsgKey: "jl-u1", Role: protocol.RoleUser, Content: "First prompt", Done: true},
		{ID: 802, MsgKey: "jl-a1", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "First reply", Done: true},
		{ID: 803, MsgKey: "jl-u2", Role: protocol.RoleUser, Content: "Second prompt", Done: true},
		{ID: 804, MsgKey: "jl-a2", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Final reply", Done: true},
	}
	app.timelineScrollDetached = false
	app.focusedMsgIdx = 3

	tt := ui.NewTester(app.View, 1280, 820)

	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	// 1. Attached at tail -> floating Jump Latest pill MUST NOT appear.
	if _, ok := tt.AccessByRole(ui.RoleButton, en.TimelineJumpLatestLabel()); ok {
		t.Fatalf("expected jump-latest button hidden while attached; access=%+v", tt.AccessAll())
	}
	if tt.HasText(en.TimelineJumpLatest()) {
		t.Fatalf("expected %q hidden while attached; texts=%v", en.TimelineJumpLatest(), tt.Texts())
	}

	// 2. Detach scroll -> floating Jump Latest pill appears cleanly above Composer.
	app.timelineScrollDetached = true
	app.notifyTimeline()
	tt.Frame()

	btnAcc, ok := tt.AccessByRole(ui.RoleButton, en.TimelineJumpLatestLabel())
	if !ok {
		t.Fatalf("expected RoleButton %q when timelineScrollDetached=true; access=%+v",
			en.TimelineJumpLatestLabel(), tt.AccessAll())
	}
	if !tt.HasText(en.TimelineJumpLatest()) {
		t.Fatalf("expected visible text %q on floating jump-latest pill; texts=%v",
			en.TimelineJumpLatest(), tt.Texts())
	}

	// Verify it floats above the composer input field without clipping.
	composerField, okField := tt.AccessByRole(ui.RoleTextField, "Send")
	if !okField {
		t.Fatalf("missing composer-input; access=%+v", tt.AccessAll())
	}
	if btnAcc.Bounds.Y+btnAcc.Bounds.H > composerField.Bounds.Y+2 {
		t.Fatalf("expected jump-latest button (bottom=%.1f) anchored above composer (top=%.1f)",
			btnAcc.Bounds.Y+btnAcc.Bounds.H, composerField.Bounds.Y)
	}

	// 3. Switch to zh-CN while detached -> button label and text localize immediately.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	zhAcc, okZh := tt.AccessByRole(ui.RoleButton, zh.TimelineJumpLatestLabel())
	if !okZh || !tt.HasText(zh.TimelineJumpLatest()) {
		t.Fatalf("expected zh-CN jump-latest button %q / %q; texts=%v access=%+v",
			zh.TimelineJumpLatestLabel(), zh.TimelineJumpLatest(), tt.Texts(), tt.AccessAll())
	}

	// 4. Clicking the floating Jump Latest button re-attaches scroll, focuses latest message, and hides button.
	tt.ClickAt(ui.Point{X: zhAcc.Bounds.X + zhAcc.Bounds.W/2, Y: zhAcc.Bounds.Y + zhAcc.Bounds.H/2})
	if app.timelineScrollDetached {
		t.Fatal("expected clicking jump-latest button to clear timelineScrollDetached")
	}
	if app.focusedMsgIdx != len(th.Messages)-1 {
		t.Fatalf("expected focusedMsgIdx=%d after clicking jump-latest, got %d", len(th.Messages)-1, app.focusedMsgIdx)
	}
	if _, stillVisible := tt.AccessByRole(ui.RoleButton, zh.TimelineJumpLatestLabel()); stillVisible {
		t.Fatalf("expected jump-latest button hidden after clicking; access=%+v", tt.AccessAll())
	}

	// 5. Zero reactive hygiene violations.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("store writes: %v", sw)
	}
}
