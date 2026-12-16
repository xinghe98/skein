package gui

import (
	"time"

	s "github.com/egoist/mygo/style"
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

// motionTransition is the 1.0 form of the old ElementTransition: an
// ui.Animate plus optional enter and exit poses. Attach it with attr().
type motionTransition struct {
	Colors, Opacity, Pose, Flip bool
	Animation                   ui.Animation
	ExitDuration                time.Duration
	ExitEase                    ui.Easing
	Enter, Exit                 []s.Attr
}

func (m motionTransition) attr() s.Attr {
	attrs := []s.Attr{ui.Animate(&ui.Transition{
		Colors:       m.Colors,
		Opacity:      m.Opacity,
		Pose:         m.Pose,
		Flip:         m.Flip,
		Animation:    m.Animation,
		ExitDuration: m.ExitDuration,
		ExitEase:     m.ExitEase,
	})}
	if len(m.Enter) > 0 {
		attrs = append(attrs, s.Enter(m.Enter...))
	}
	if len(m.Exit) > 0 {
		attrs = append(attrs, s.Exit(m.Exit...))
	}
	return s.Of(attrs...)
}

func fadePose(y, scale float32) []s.Attr {
	attrs := []s.Attr{s.Opacity(0)}
	if y != 0 {
		attrs = append(attrs, s.Y(y))
	}
	if scale != 0 && scale != 1 {
		attrs = append(attrs, s.Scale(scale))
	}
	return attrs
}

// transitionInteractiveColors smoothly interpolates background and border color
// changes in Oklab space without moving layout bounds.
func transitionInteractiveColors() motionTransition {
	return motionTransition{
		Colors: true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     ui.EaseOut,
			Oklab:    true,
		},
	}
}

// transitionOpacityFast smoothly interpolates paint-only opacity changes
// (e.g. stale-while-revalidate content dimming) with zero spatial shift.
func transitionOpacityFast() motionTransition {
	return motionTransition{
		Opacity: true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     ui.EaseOut,
		},
	}
}

// transitionCardInteractive smoothly interpolates card background/border colors
// in Oklab space alongside paint-only GPU pose transforms (such as tactile press
// scale detents). MyGo automatically disables spatial pose under OS ReduceMotion
// while keeping Oklab color fades intact.
func transitionCardInteractive() motionTransition {
	return motionTransition{
		Colors: true,
		Pose:   true,
		Animation: ui.Animation{
			Duration: MotionDurationMicro,
			Ease:     ui.EaseOut,
			Oklab:    true,
		},
	}
}

// transitionModalBackdrop fades a modal scrim (and its ghost snapshot on close)
// cleanly while preserving immediate pointer/focus pass-through during exit.
func transitionModalBackdrop() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Animation:    ui.Animation{Duration: MotionDurationModal, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitModal,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(0, 0),
		Exit:         fadePose(0, 0),
	}
}

// modalPanelEnterPose defines the subtle initial elevation and scale for modal
// panels before springing cleanly to rest.
func modalPanelEnterPose() s.Transform {
	return s.Transform{
		Y:     6,
		Scale: 0.985,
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

// animateEnterPose runs a paint-only GPU pose entrance the first time an element
// mounts, including inside newly created ui.Split panes where CSS-style s.Enter
// skips nested children of unlaid parents. Under OS ReduceMotion, spatial offsets
// and scale are stripped and only opacity fades in.
func animateEnterPose(el ui.Element, from s.Transform, anim ui.Animation) ui.Element {
	c := ui.Current()
	if c.Instant() {
		return el
	}
	reduce := c.Preferences().ReduceMotion
	if reduce {
		from = s.Transform{}
	}
	fadeAnim := anim
	fadeAnim.NonMotion = true
	op := ui.NewAnimated(0, fadeAnim)
	attrs := []s.Attr{ui.LiveOpacity(op)}
	var ax, ay, as *ui.Animated
	if !reduce {
		var pose ui.AnimatedPose
		hasPose := false
		if from.X != 0 {
			ax = ui.NewAnimated(from.X, anim)
			pose.X = ax
			hasPose = true
		}
		if from.Y != 0 {
			ay = ui.NewAnimated(from.Y, anim)
			pose.Y = ay
			hasPose = true
		}
		if from.Scale != 0 && from.Scale != 1 {
			as = ui.NewAnimated(from.Scale, anim)
			pose.Scale = as
			hasPose = true
		}
		if hasPose {
			attrs = append(attrs, ui.LivePose(pose))
		}
	}
	alive := true
	ui.OnCleanup(func() { alive = false })
	c.Post(func() {
		if !alive {
			return
		}
		op.Animate(1, fadeAnim)
		if ax != nil {
			ax.Animate(0, anim)
		}
		if ay != nil {
			ay.Animate(0, anim)
		}
		if as != nil {
			as.Animate(1, anim)
		}
	})
	return el.Style(attrs...)
}

// animateModalPanelEnter adds a subtle spring rise + scale entrance to a modal
// dialog panel whose parent backdrop handles opacity fade-in and fade-out.
func animateModalPanelEnter(panel ui.Element) ui.Element {
	return animateEnterPose(panel, modalPanelEnterPose(), motionModalSpring())
}

// animatePanelSlideEnter glides a toggled workspace pane (sidebar, right review
// panel, or bottom terminal drawer) into place. A pane that is not enabled yet
// is left still.
func animatePanelSlideEnter(enabled bool, el ui.Element, dx, dy float32) ui.Element {
	if !enabled || ui.Current().Instant() {
		return el
	}
	return animateEnterPose(el, s.Transform{X: dx, Y: dy}, ui.Animation{
		Duration: MotionDurationFast,
		Ease:     ui.EaseOut,
	})
}

// transitionPopover animates anchored popovers (Commit, Merge-Back) with
// direction-aware Flip so panels opening above their anchor glide upward.
func transitionPopover() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Flip:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(-6, 0.98),
		Exit:         fadePose(-4, 0.98),
	}
}

// transitionToast animates top-right Zeron-styled feedback toasts gliding down
// into the stack and subtly scaling/fading out on dismiss.
func transitionToast() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitModal,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(-12, 0),
		Exit:         fadePose(0, 0.96),
	}
}

// transitionOverlayBar animates bottom-anchored transient overlays (:command,
// which-key sheet, flash jump status).
func transitionOverlayBar() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(6, 0),
		Exit:         fadePose(4, 0),
	}
}

// transitionInlineBanner animates top-anchored inline alerts and bars
// (diagnostic banner, timeline search bar, modal validation banners).
func transitionInlineBanner() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(-4, 0),
		Exit:         fadePose(-4, 0),
	}
}

// transitionInlineTray animates bottom/composer-docked trays and floating pills
// (approval banner, plan tray, queue tray, session error card, diff note card,
// and Needs-You jump pill).
func transitionInlineTray() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(5, 0),
		Exit:         fadePose(4, 0),
	}
}

// transitionDisclosureBody animates collapsible inline bodies (thought folds,
// tool/worklog lists, expanded plan steps, and project thread lists).
func transitionDisclosureBody() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(-4, 0),
		Exit:         fadePose(-3, 0),
	}
}

// transitionViewCrossfade animates in-place content switches (Settings pages,
// Right Panel Diff/Files/Plan tabs, Sidebar Attention/Projects views).
func transitionViewCrossfade() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Pose:         true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(4, 0),
		Exit:         fadePose(0, 0),
	}
}

// transitionShellFade crossfades full-shell swaps (Workspace <-> Settings)
// cleanly in place without shifting viewport geometry.
func transitionShellFade() motionTransition {
	return motionTransition{
		Colors:       true,
		Opacity:      true,
		Animation:    ui.Animation{Duration: MotionDurationFast, Ease: ui.EaseOut},
		ExitDuration: MotionDurationExitFast,
		ExitEase:     ui.EaseIn,
		Enter:        fadePose(0, 0),
		Exit:         fadePose(0, 0),
	}
}

// contentTransitionText crossfades dynamic short text badges (e.g. Vim mode
// pill, active workspace context label).
func contentTransitionText() ui.ContentTransition {
	return ui.ContentTransition{
		Animation: ui.Animation{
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
		Animation: ui.Animation{
			Duration: MotionDurationContent,
			Ease:     ui.EaseOut,
		},
	}
}
