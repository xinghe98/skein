package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Motion timing tokens for skein's MyGo Native UI transitions.
//
// Design principles:
//   - Restrained, tactile desktop timing (100ms–180ms), never sluggish or bouncy.
//   - Every transition respects OS Preferences.ReduceMotion natively (spatial
//     motion disables while color and opacity fades remain smooth).
//   - Interactive surfaces avoid Collapse: true so hit-testing and 920×580
//     layout bounds stay immediately responsive from frame 0.
const (
	MotionDurationMicro     = 120 * time.Millisecond
	MotionDurationFast      = 150 * time.Millisecond
	MotionDurationModal     = 180 * time.Millisecond
	MotionDurationExitFast  = 100 * time.Millisecond
	MotionDurationExitModal = 120 * time.Millisecond
	MotionDurationContent   = 140 * time.Millisecond
)

// transitionInteractiveColors smoothly interpolates background and border color
// changes in Oklab space without moving layout bounds.
func transitionInteractiveColors() ui.ElementTransition {
	return ui.ElementTransition{
		Colors: true,
		Animation: &ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     ui.EaseOut,
			Oklab:    true,
		},
	}
}

// transitionModalBackdrop fades a modal scrim (and its ghost snapshot on close)
// cleanly while preserving immediate pointer/focus pass-through during exit.
func transitionModalBackdrop() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationModal,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitModal,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// modalPanelEnterPose defines the subtle initial elevation and scale for modal
// panels before springing cleanly to rest.
func modalPanelEnterPose() ui.Pose {
	return ui.Pose{
		Y:     6,
		Scale: 0.985,
		Fade:  0.25,
	}
}

// motionModalSpring returns a critically damped spring (Bounce: 0) for crisp
// modal panel entrances without overshoot.
func motionModalSpring() ui.Animation {
	return ui.Animation{
		Spring: ui.SpringOptions{
			Duration: MotionDurationModal,
			Bounce:   0,
		},
	}
}

// animateEnterPose runs a paint-only GPU pose entrance on an element's first
// mounted frame (e.g. a modal dialog panel inside a newly opened backdrop or a
// toggled split drawer). Under OS ReduceMotion, spatial offsets/scale are
// stripped and only subtle opacity fade runs.
func animateEnterPose(c *ui.Context, el ui.Element, from ui.Pose, anim ui.Animation) ui.Element {
	if c.Instant() {
		return el
	}
	entered := ui.Local(el, "skein-enter-pose", func() bool { return false })
	p := ui.Pose{}
	if !*entered {
		b := el.Bounds()
		if b.W == 0 && b.H == 0 {
			if c.Preferences().ReduceMotion {
				p = ui.Pose{Fade: from.Fade}
			} else {
				p = from
			}
			c.Invalidate()
		} else {
			*entered = true
		}
	}
	return el.AnimatePose(p, anim)
}

// animateModalPanelEnter adds a subtle spring rise + scale entrance to a modal
// dialog panel whose parent backdrop handles opacity fade-in and fade-out.
func animateModalPanelEnter(c *ui.Context, panel ui.Element) ui.Element {
	return animateEnterPose(c, panel, modalPanelEnterPose(), motionModalSpring())
}

// animatePanelSlideEnter glides a toggled workspace pane (sidebar, right review
// panel, or bottom terminal drawer) into place once the initial boot frame has
// already rendered, keeping frame-0 startup layout completely still.
func animatePanelSlideEnter(c *ui.Context, enabled bool, el ui.Element, dx, dy float32) ui.Element {
	if c.Instant() {
		return el
	}
	entered := ui.Local(el, "skein-enter-pose", func() bool { return false })
	if !enabled {
		*entered = true
		return el
	}
	return animateEnterPose(c, el, ui.Pose{
		X:    dx,
		Y:    dy,
		Fade: 0.85,
	}, ui.Animation{
		Duration: MotionDurationFast,
		Ease:     ui.EaseOut,
	})
}

// transitionPopover animates anchored popovers (Commit, Merge-Back) with
// direction-aware Flip so panels opening above their anchor glide upward.
func transitionPopover() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: -6, Scale: 0.98, Flip: true},
		Exit:         &ui.Motion{Opacity: 0, Y: -4, Scale: 0.98, Flip: true},
	}
}

// transitionToast animates top-right action feedback toasts.
func transitionToast() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitModal,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: -8, Scale: 0.98},
		Exit:         &ui.Motion{Opacity: 0, Y: -6, Scale: 0.98},
	}
}

// transitionOverlayBar animates bottom-anchored transient overlays (:command,
// which-key sheet, flash jump status).
func transitionOverlayBar() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: 6},
		Exit:         &ui.Motion{Opacity: 0, Y: 4},
	}
}

// transitionInlineBanner animates top-anchored inline alerts and bars
// (diagnostic banner, timeline search bar, modal validation banners).
func transitionInlineBanner() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: -4},
		Exit:         &ui.Motion{Opacity: 0, Y: -4},
	}
}

// transitionInlineTray animates bottom/composer-docked trays and floating pills
// (approval banner, plan tray, queue tray, session error card, diff note card,
// and Needs-You jump pill).
func transitionInlineTray() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: 5},
		Exit:         &ui.Motion{Opacity: 0, Y: 4},
	}
}

// transitionDisclosureBody animates collapsible inline bodies (thought folds,
// tool/worklog lists, expanded plan steps, and project thread lists).
func transitionDisclosureBody() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: -4},
		Exit:         &ui.Motion{Opacity: 0, Y: -3},
	}
}

// transitionViewCrossfade animates in-place content switches (Settings pages,
// Right Panel Diff/Files/Plan tabs, Sidebar Attention/Projects views).
func transitionViewCrossfade() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0, Y: 4},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// transitionShellFade crossfades full-shell swaps (Workspace <-> Settings)
// cleanly in place without shifting viewport geometry.
func transitionShellFade() ui.ElementTransition {
	return ui.ElementTransition{
		Colors:       true,
		Duration:     MotionDurationFast,
		Ease:         ui.EaseOut,
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        &ui.Motion{Opacity: 0},
		Exit:         &ui.Motion{Opacity: 0},
	}
}

// contentTransitionText crossfades dynamic short text badges (e.g. Vim mode
// pill, active workspace context label).
func contentTransitionText() ui.ContentTransition {
	return ui.ContentTransition{
		Animation: &ui.Animation{
			Duration: MotionDurationContent,
			Ease:     ui.EaseOut,
		},
	}
}

// contentTransitionNumeric rolls changing counter digits smoothly (e.g. diff
// hunk counter, Needs-You count, pairing countdown).
func contentTransitionNumeric() ui.ContentTransition {
	return ui.ContentTransition{
		Numeric: true,
		Animation: &ui.Animation{
			Duration: MotionDurationContent,
			Ease:     ui.EaseOut,
		},
	}
}
