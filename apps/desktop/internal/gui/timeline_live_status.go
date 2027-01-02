package gui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const liveStatusRowMsgID = -9002

// resolveLiveStatusThread resolves the thread targeted by the bottom live status
// row, preserving draft-starting isolation when threadID is draftPendingThreadID.
func (app *App) resolveLiveStatusThread(threadID string) *threadItem {
	if threadID == draftPendingThreadID {
		return app.activeThread()
	}
	if th := app.activeThread(); th != nil && th.ID == threadID {
		return th
	}
	return app.threadByID(threadID)
}

// resolveTimelineLiveStatus derives the canonical Layer 1 bottom live status
// projection for the active thread (or draft session start) so an unfinished
// turn always exposes its current phase and loader at the very bottom of the
// timeline regardless of output length.
func (app *App) resolveTimelineLiveStatus(th *threadItem) client.TimelineLiveStatus {
	isStarting := false
	if app.sessionCreateInFlight {
		if th == nil {
			isStarting = true
		} else if len(th.Messages) == 0 && app.draftPendingSessionID != "" && th.ID == app.draftPendingSessionID {
			isStarting = true
		}
	}
	if th == nil {
		return client.ResolveTimelineLiveStatus(client.TimelineLiveStatusInput{
			IsStartingSession: isStarting,
		})
	}

	isRunning := app.isThreadRunning(th)
	bgSum := threadBackgroundSummary(th)
	bgCount := len(bgSum.Items)
	if bgCount == 0 && bgSum.Active {
		bgCount = bgSum.SubagentCount + bgSum.ToolCount
	}
	in := client.TimelineLiveStatusInput{
		SessionStatus:         th.Status,
		Archived:              th.Archived,
		IsRunning:             isRunning,
		HasPendingApproval:    th.PendingApproval != nil && th.Status != protocol.SessionIdle && th.Status != protocol.SessionError && th.Status != protocol.SessionStopped,
		IsQuestionApproval:    isQuestionApproval(th.PendingApproval),
		IsStartingSession:     isStarting,
		BackgroundSubagents:   bgSum.SubagentCount,
		BackgroundTools:       bgSum.ToolCount,
		BackgroundKind:        bgSum.PrimaryKind,
		BackgroundTitle:       bgSum.PrimaryTitle,
		BackgroundStartedAtMs: bgSum.EarliestStartedAtMs,
		BackgroundCount:       bgCount,
	}
	if !isRunning || th.Status == protocol.SessionError || th.Status == protocol.SessionStopped {
		return client.ResolveTimelineLiveStatus(in)
	}

	var (
		hasDominant         bool
		dominantActivity    client.ActivityItem
		hasSubagentFallback bool
		subagentFallback    client.ActivityItem
		totalActiveCount    int
	)
	for i := len(th.Messages) - 1; i >= 0; i-- {
		m := th.Messages[i]
		if m == nil || m.Role != protocol.RoleAssistant || m.PeerCard != nil {
			continue
		}
		seq := uint64(i + 1)
		if sum := resolveMessageActivity(m); sum.ActiveCount > 0 {
			totalActiveCount += sum.ActiveCount
			if dom, ok := dominantActiveActivityItem(sum); ok {
				if dom.Category != client.ActivityCategorySubagent {
					if !hasDominant {
						dominantActivity = dom
						hasDominant = true
					}
				} else if !hasSubagentFallback {
					subagentFallback = dom
					hasSubagentFallback = true
				}
			}
		}
		if m.ThoughtStreaming && !in.HasActiveThought {
			in.HasActiveThought = true
			in.LatestThoughtSeq = seq
		}
		if !m.Done && strings.TrimSpace(m.Content) != "" && !in.HasStreamingContent {
			in.HasStreamingContent = true
			in.LatestMessageSeq = seq
		}
	}
	if !hasDominant && hasSubagentFallback {
		dominantActivity = subagentFallback
		hasDominant = true
	}
	if hasDominant {
		title := strings.TrimSpace(dominantActivity.Title)
		if title == "" {
			title = strings.TrimSpace(dominantActivity.Command)
		}
		in.HasActiveActivity = true
		in.ActiveActivityCat = dominantActivity.Category
		in.ActiveActivityKind = dominantActivity.Kind
		in.ActiveActivityName = dominantActivity.Name
		in.ActiveActivityTitle = title
		in.ActiveActivityCount = totalActiveCount
	}

	return client.ResolveTimelineLiveStatus(in)
}

// timelineLiveStatusLabel maps a canonical Layer 1 TimelineLivePhase onto its
// localized desktop status text.
func timelineLiveStatusLabelFor(m locales.Messages, st client.TimelineLiveStatus) string {
	if st.Phase == client.TimelineLivePhaseWaitingBackground {
		switch st.BackgroundKind {
		case protocol.BackgroundActivityCommand:
			return m.TimelineLiveStatusWaitingBackgroundCommand()
		case protocol.BackgroundActivitySubagent, protocol.BackgroundActivitySwarm:
			return m.TimelineLiveStatusWaitingBackgroundSubagent()
		case protocol.BackgroundActivityTimer:
			return m.TimelineLiveStatusWaitingBackgroundTimer()
		case protocol.BackgroundActivityPeerWatch:
			return m.TimelineLiveStatusWaitingBackgroundPeer()
		default:
			return m.TimelineLiveStatusWaitingBackground()
		}
	}
	return timelineLiveStatusLabel(m, st.Phase)
}

func timelineLiveStatusLabel(m locales.Messages, phase client.TimelineLivePhase) string {
	switch phase {
	case client.TimelineLivePhaseWaitingApproval:
		return m.TimelineLiveStatusWaitingApproval()
	case client.TimelineLivePhaseWaitingQuestion:
		return m.TimelineLiveStatusWaitingQuestion()
	case client.TimelineLivePhaseWaitingBackground:
		return m.TimelineLiveStatusWaitingBackground()
	case client.TimelineLivePhaseStarting:
		return m.TimelineLiveStatusStarting()
	case client.TimelineLivePhaseRunningCommand:
		return m.TimelineLiveStatusRunningCommand()
	case client.TimelineLivePhaseEditingFiles:
		return m.TimelineLiveStatusEditingFiles()
	case client.TimelineLivePhaseSearching:
		return m.TimelineLiveStatusSearching()
	case client.TimelineLivePhaseRunningSubagent:
		return m.TimelineLiveStatusRunningSubagent()
	case client.TimelineLivePhaseRunningTool:
		return m.TimelineLiveStatusRunningTool()
	case client.TimelineLivePhaseThinking:
		return m.TimelineLiveStatusThinking()
	case client.TimelineLivePhaseStreaming:
		return m.TimelineLiveStatusStreaming()
	case client.TimelineLivePhaseWorking:
		return m.TimelineLiveStatusWorking()
	default:
		return ""
	}
}

// TimelineLiveStatusColor returns the WCAG AA (>= 4.5:1 over Background)
// theme-derived semantic foreground color for a timeline bottom live status phase.
func TimelineLiveStatusColor(spec ThemeSpec, phase client.TimelineLivePhase) style.Color {
	fallback := style.Palette.Text
	if spec.UI != nil && spec.UI.Text.IsSet() {
		fallback = spec.UI.Text
	}
	switch phase {
	case client.TimelineLivePhaseWaitingApproval, client.TimelineLivePhaseWaitingQuestion:
		if spec.Tokens.StatusApproval.IsSet() {
			return spec.Tokens.StatusApproval
		}
		return fallback
	case client.TimelineLivePhaseWaitingBackground:
		if spec.Tokens.StatusBackground.IsSet() {
			return spec.Tokens.StatusBackground
		}
		if spec.Tokens.StatusWorking.IsSet() {
			return spec.Tokens.StatusWorking.Alpha(0.75)
		}
		return fallback
	case client.TimelineLivePhaseNone:
		if spec.UI != nil && spec.UI.TextMuted.IsSet() {
			return spec.UI.TextMuted
		}
		return style.Palette.TextMuted
	default:
		if spec.Tokens.StatusWorking.IsSet() {
			return spec.Tokens.StatusWorking
		}
		return fallback
	}
}

type timelineLiveStatusShapeKey struct {
	active bool
}

func formatTimelineLiveStatusTexts(st client.TimelineLiveStatus, locale string) (label, detailText, a11yText string) {
	if !st.Active {
		return "", "", ""
	}
	m := locales.In(locale)
	label = timelineLiveStatusLabelFor(m, st)
	if label == "" {
		return "", "", ""
	}
	if st.Detail != "" {
		detailText = "· " + st.Detail
		if st.ActiveCount > 1 {
			detailText += fmt.Sprintf(" (+%d)", st.ActiveCount-1)
		}
	} else if st.ActiveCount > 1 {
		detailText = fmt.Sprintf("(+%d)", st.ActiveCount-1)
	}
	a11yText = label
	if detailText != "" {
		a11yText = label + " " + detailText
	}
	return label, detailText, a11yText
}

func (app *App) renderLiveWaitElapsedText(c *ui.Context, startedAtMs int64, withPrefix bool, fontSize float32) {
	if startedAtMs <= 0 {
		return
	}
	tick := ui.NewSignal(uint64(0))
	ui.Watch(func() uint64 {
		return tick.Get()
	}, func(_, _ uint64) {
		if c == nil || !app.shouldAnimateThinkingIn(c) {
			return
		}
		cancel := c.After(time.Second, func() {
			tick.Set(tick.Peek() + 1)
		})
		ui.OnCleanup(cancel)
	})
	ui.Text(func() string {
		_ = tick.Get()
		dur := formatThinkingElapsed(max(time.Duration(0), time.Since(time.UnixMilli(startedAtMs))))
		if withPrefix {
			return app.msgs().BgActivityElapsed(dur)
		}
		return dur
	}).Style(
		style.Font(platformChatFont()),
		style.FontSize(fontSize),
		style.FontFeatures("tnum"),
		style.SingleLine(true),
		style.NoShrink(true),
		style.TextColor(style.Palette.TextMuted),
	)
}

// renderTimelineBottomLiveStatus renders the always-visible, borderless live
// status + semantic loader row at the very bottom of the active timeline until
// the turn completes.
func (app *App) renderTimelineBottomLiveStatus(_ ThemeSpec, threadID string) {
	c := ui.Current()
	readLiveStatus := func() (client.TimelineLiveStatus, string, string, string) {
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		app.composerRev.Get()
		app.themeRev.Get()
		app.settingsRev.Get()
		st := app.resolveTimelineLiveStatus(app.resolveLiveStatusThread(threadID))
		label, detailText, a11yText := formatTimelineLiveStatusTexts(st, app.effectiveLocale())
		if label == "" {
			st.Active = false
		}
		return st, label, detailText, a11yText
	}

	ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center)).Children(func() {
		ui.Column().Key("timeline-bottom-live-status-col").
			Style(
				style.Grow(1),
				style.MinWidth(0),
				style.MaxWidth(func() style.Length {
					app.shellRev.Get()
					app.settingsRev.Get()
					if app.wideReading {
						return style.Px(1120)
					}
					return style.Px(ProseMaxWidth)
				}),
				style.Padding(0, 0, 0, timelineFocusSlotW),
			).
			Children(func() {
				ui.DynamicOn(func() timelineLiveStatusShapeKey {
					st, _, _, _ := readLiveStatus()
					if !st.Active {
						return timelineLiveStatusShapeKey{}
					}
					return timelineLiveStatusShapeKey{
						active: true,
					}
				}, func(shape timelineLiveStatusShapeKey) {
					if !shape.active {
						return
					}

					ui.Row().Key("timeline-bottom-live-status").
						Role(ui.RoleStatus).
						Label(func() string {
							_, _, _, a11yText := readLiveStatus()
							return a11yText
						}).
						Style(
							style.Width(style.Fill),
							style.Height(assistantMetaRowH),
							style.Align(style.Center),
							style.Gap(SpaceTight),
						).
						Children(func() {
							loaderBox := ui.Box().Key("timeline-bottom-live-status-loader").
								AccessHidden(true).
								Style(
									style.Width(func() style.Length {
										st, _, _, _ := readLiveStatus()
										if st.Phase == client.TimelineLivePhaseStarting {
											return style.Px(mascotStartingInlineSize)
										}
										return style.Px(assistantMetaSlot)
									}),
									style.Height(func() style.Length {
										st, _, _, _ := readLiveStatus()
										if st.Phase == client.TimelineLivePhaseStarting {
											return style.Px(mascotStartingInlineSize)
										}
										return style.Px(assistantMetaSlot)
									}),
									style.NoShrink(true),
								)

							loaderKind := activityLoaderKindFor("", "", "")
							var (
								phase        client.TimelineLivePhase
								statusCol    style.Color
								accent       style.Color
								muted        style.Color
								loaderAccent style.Color
								strokeW      float32
								anim         bool
								rm           bool
							)
							ui.Effect(func() {
								st, _, _, _ := readLiveStatus()
								spec := app.currentTheme()
								phase = st.Phase
								statusCol = TimelineLiveStatusColor(spec, st.Phase)
								accent = statusCol
								if spec.UI != nil && spec.UI.Accent.IsSet() {
									accent = spec.UI.Accent
								}
								muted = style.Palette.TextMuted
								if spec.UI != nil && spec.UI.TextMuted.IsSet() {
									muted = spec.UI.TextMuted
								}
								loaderKind = activityLoaderKindFor(st.ActivityCategory, st.ActivityKind, st.ActivityName)
								loaderAccent = activityLoaderAccentColor(spec, loaderKind)
								strokeW = GlyphStrokeWeight(spec.Dark)
								anim = st.Active && app.shouldAnimateThinkingIn(c)
								rm = c != nil && c.Preferences().ReduceMotion
								loaderBox.Repaint()
							})
							loaderBox.Draw(func(p *ui.Painter, r ui.Rect) {
								switch phase {
								case client.TimelineLivePhaseStarting:
									drawWorkingMascotLoader(p, r, statusCol, anim, rm)
								case client.TimelineLivePhaseWaitingApproval, client.TimelineLivePhaseWaitingQuestion:
									drawGentleEllipsisLoader(p, r, statusCol, anim, rm)
								case client.TimelineLivePhaseWaitingBackground:
									drawSubagentRelayLoader(p, r, statusCol, muted, strokeW, anim, rm, true)
								case client.TimelineLivePhaseRunningCommand,
									client.TimelineLivePhaseEditingFiles,
									client.TimelineLivePhaseSearching,
									client.TimelineLivePhaseRunningSubagent,
									client.TimelineLivePhaseRunningTool:
									drawActivityLoader(p, r, loaderKind, loaderAccent, muted, strokeW, anim, rm, false)
								case client.TimelineLivePhaseStreaming:
									drawStreamingCursorLoader(p, r, accent, muted, anim, rm, false)
								default:
									drawThinkingWeaveLoader(p, r, accent, muted, strokeW, anim, rm, false)
								}
							})

							ui.Text(func() string {
								_, label, _, _ := readLiveStatus()
								return label
							}).Style(
								style.Font(platformChatFont()),
								style.FontSize(chatRowFontSize),
								style.FontWeight(style.Medium),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(func() style.Color {
									st, _, _, _ := readLiveStatus()
									return TimelineLiveStatusColor(app.currentTheme(), st.Phase)
								}),
							)

							ui.Text(func() string {
								_, _, detailText, _ := readLiveStatus()
								return detailText
							}).Style(
								style.Font(platformChatFont()),
								style.FontSize(chatDetailFontSize),
								style.FontFeatures("tnum"),
								style.SingleLine(true),
								style.MinWidth(0),
								style.Grow(1),
								style.TextColor(style.Palette.TextMuted),
							).TruncateMiddle()

							ui.DynamicOn(func() int64 {
								st, _, _, _ := readLiveStatus()
								if !st.Active || st.Phase != client.TimelineLivePhaseWaitingBackground || st.StartedAtMs <= 0 {
									return 0
								}
								return st.StartedAtMs
							}, func(startedAtMs int64) {
								app.renderLiveWaitElapsedText(c, startedAtMs, true, chatDetailFontSize)
							})
						})
				})
			})
	})
}
