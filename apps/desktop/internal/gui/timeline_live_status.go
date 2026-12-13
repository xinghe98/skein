package gui

import (
	"fmt"
	"strings"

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

	in := client.TimelineLiveStatusInput{
		SessionStatus:      th.Status,
		IsRunning:          app.isThreadRunning(th),
		HasPendingApproval: th.PendingApproval != nil && th.Status != protocol.SessionIdle,
		IsQuestionApproval: isQuestionApproval(th.PendingApproval),
		IsStartingSession:  isStarting,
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
func timelineLiveStatusLabel(m locales.Messages, phase client.TimelineLivePhase) string {
	switch phase {
	case client.TimelineLivePhaseWaitingApproval:
		return m.TimelineLiveStatusWaitingApproval()
	case client.TimelineLivePhaseWaitingQuestion:
		return m.TimelineLiveStatusWaitingQuestion()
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

type timelineLiveStatusKey struct {
	active       bool
	phase        client.TimelineLivePhase
	actCat       client.ActivityCategory
	actKind      string
	actName      string
	detail       string
	activeCount  int
	locale       string
	themeRev     uint64
	animate      bool
	reduceMotion bool
}

// renderTimelineBottomLiveStatus renders the always-visible, borderless live
// status + semantic loader row at the very bottom of the active timeline until
// the turn completes.
func (app *App) renderTimelineBottomLiveStatus(_ ThemeSpec, threadID string) {
	c := ui.Current()
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center)).Children(func() {
		ui.Column().Key("timeline-bottom-live-status-col").
			Style(
				style.Grow(1),
				style.MaxWidth(func() style.Length {
					app.shellRev.Get()
					app.settingsRev.Get()
					if app.wideReading {
						return style.Px(1120)
					}
					return style.Px(760)
				}),
				style.Padding(0, 0, 0, timelineFocusSlotW),
			).
			Children(func() {
				ui.DynamicOn(func() timelineLiveStatusKey {
					app.timelineRev.Get()
					app.sidebarRev.Get()
					app.shellRev.Get()
					app.composerRev.Get()
					tRev := app.themeRev.Get()
					st := app.resolveTimelineLiveStatus(app.resolveLiveStatusThread(threadID))
					if !st.Active {
						return timelineLiveStatusKey{themeRev: tRev}
					}
					return timelineLiveStatusKey{
						active:       true,
						phase:        st.Phase,
						actCat:       st.ActivityCategory,
						actKind:      st.ActivityKind,
						actName:      st.ActivityName,
						detail:       st.Detail,
						activeCount:  st.ActiveCount,
						locale:       app.effectiveLocale(),
						themeRev:     tRev,
						animate:      app.shouldAnimateThinkingIn(c),
						reduceMotion: c.Preferences().ReduceMotion,
					}
				}, func(k timelineLiveStatusKey) {
					if !k.active {
						return
					}
					spec := app.currentTheme()
					m := locales.In(k.locale)
					label := timelineLiveStatusLabel(m, k.phase)
					if label == "" {
						return
					}

					detailText := ""
					if k.detail != "" {
						detailText = "· " + k.detail
						if k.activeCount > 1 {
							detailText += fmt.Sprintf(" (+%d)", k.activeCount-1)
						}
					} else if k.activeCount > 1 {
						detailText = fmt.Sprintf("(+%d)", k.activeCount-1)
					}
					a11yText := label
					if detailText != "" {
						a11yText = label + " " + detailText
					}

					statusCol := TimelineLiveStatusColor(spec, k.phase)
					accent := statusCol
					if spec.UI != nil && spec.UI.Accent.IsSet() {
						accent = spec.UI.Accent
					}
					muted := style.Palette.TextMuted
					if spec.UI != nil && spec.UI.TextMuted.IsSet() {
						muted = spec.UI.TextMuted
					}
					strokeW := GlyphStrokeWeight(spec.Dark)

					ui.Row().Key("timeline-bottom-live-status").
						Role(ui.RoleStatus).
						Label(a11yText).
						Style(
							style.Width(style.Fill),
							style.MinHeight(assistantMetaRowH),
							style.Align(style.Center),
							style.Gap(SpaceTight),
						).
						Children(func() {
							loaderBox := ui.Box().Key("timeline-bottom-live-status-loader").
								AccessHidden(true).
								Style(
									style.Width(assistantMetaSlot),
									style.Height(assistantMetaSlot),
									style.NoShrink(true),
								)
							phase := k.phase
							actCat := k.actCat
							actKind := k.actKind
							actName := k.actName
							anim := k.animate
							rm := k.reduceMotion

							switch phase {
							case client.TimelineLivePhaseWaitingApproval, client.TimelineLivePhaseWaitingQuestion:
								loaderBox.Draw(func(p *ui.Painter, r ui.Rect) {
									drawGentleEllipsisLoader(p, r, statusCol, anim, rm)
								})
							case client.TimelineLivePhaseRunningCommand,
								client.TimelineLivePhaseEditingFiles,
								client.TimelineLivePhaseSearching,
								client.TimelineLivePhaseRunningSubagent,
								client.TimelineLivePhaseRunningTool:
								loaderKind := activityLoaderKindFor(actCat, actKind, actName)
								loaderAccent := activityLoaderAccentColor(spec, loaderKind)
								loaderBox.Draw(func(p *ui.Painter, r ui.Rect) {
									drawActivityLoader(p, r, loaderKind, loaderAccent, muted, strokeW, anim, rm, false)
								})
							default:
								loaderBox.Draw(func(p *ui.Painter, r ui.Rect) {
									drawThinkingWeaveLoader(p, r, accent, muted, strokeW, anim, rm, false)
								})
							}

							ui.Text(label).
								Style(
									style.Font(platformChatFont()),
									style.FontSize(chatRowFontSize),
									style.FontWeight(style.Medium),
									style.SingleLine(true),
									style.NoShrink(true),
									style.TextColor(statusCol),
								)

							if detailText != "" {
								ui.Text(detailText).
									Style(
										style.Font(platformChatFont()),
										style.FontSize(chatDetailFontSize),
										style.SingleLine(true),
										style.MinWidth(0),
										style.Grow(1),
										style.TextColor(style.Palette.TextMuted),
									).
									TruncateMiddle()
							}
						})
				})
			})
	})
}
