package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func isQuestionApproval(req *protocol.ApprovalRequest) bool {
	if req == nil {
		return false
	}
	return req.Kind == protocol.ApprovalQuestion || len(req.Questions) > 0
}

func desktopQuestionID(q protocol.QuestionPrompt, idx int) string {
	if id := strings.TrimSpace(q.ID); id != "" {
		return id
	}
	return fmt.Sprintf("q_%d", idx)
}

func isDesktopQuestionStepAnswered(q protocol.QuestionPrompt, selected map[string]bool, otherText string) bool {
	if q.Skippable {
		return true
	}
	if strings.TrimSpace(otherText) != "" {
		return true
	}
	for _, on := range selected {
		if on {
			return true
		}
	}
	return false
}

func (app *App) syncQuestionDraftForApproval(req *protocol.ApprovalRequest) {
	if !isQuestionApproval(req) {
		if app.questionApprovalID != "" {
			app.questionApprovalID = ""
			app.questionStepIdx = 0
			app.questionSelected = make(map[string]map[string]bool)
			app.questionOtherMap = make(map[string]string)
			if app.questionOtherSig != nil {
				app.questionOtherSig.Set("")
			}
		}
		return
	}
	if app.questionApprovalID == req.ApprovalID {
		if len(req.Questions) > 0 && app.questionStepIdx >= len(req.Questions) {
			app.questionStepIdx = len(req.Questions) - 1
		}
		return
	}
	app.questionApprovalID = req.ApprovalID
	app.questionStepIdx = 0
	app.questionSelected = make(map[string]map[string]bool, len(req.Questions))
	app.questionOtherMap = make(map[string]string, len(req.Questions))
	for i, q := range req.Questions {
		qid := desktopQuestionID(q, i)
		if len(q.Options) == 0 && strings.TrimSpace(q.InitialValue) != "" {
			app.questionOtherMap[qid] = q.InitialValue
		}
	}
	if app.questionOtherSig != nil {
		initialText := ""
		if len(req.Questions) > 0 {
			initialText = app.questionOtherMap[desktopQuestionID(req.Questions[0], 0)]
		}
		app.questionOtherSig.Set(initialText)
	}
}

func (app *App) flushCurrentQuestionOther(req *protocol.ApprovalRequest) {
	if req == nil || len(req.Questions) == 0 || app.questionOtherSig == nil {
		return
	}
	idx := app.questionStepIdx
	if idx < 0 || idx >= len(req.Questions) {
		idx = 0
	}
	qid := desktopQuestionID(req.Questions[idx], idx)
	if app.questionOtherMap == nil {
		app.questionOtherMap = make(map[string]string)
	}
	app.questionOtherMap[qid] = app.questionOtherSig.Peek()
}

func (app *App) selectQuestionStep(req *protocol.ApprovalRequest, nextIdx int) {
	if req == nil || len(req.Questions) == 0 {
		return
	}
	app.flushCurrentQuestionOther(req)
	if nextIdx < 0 {
		nextIdx = 0
	}
	if nextIdx >= len(req.Questions) {
		nextIdx = len(req.Questions) - 1
	}
	app.questionStepIdx = nextIdx
	nextQID := desktopQuestionID(req.Questions[nextIdx], nextIdx)
	if app.questionOtherSig != nil {
		app.questionOtherSig.Set(app.questionOtherMap[nextQID])
	}
	app.notifyTimeline()
}

func (app *App) toggleQuestionOption(req *protocol.ApprovalRequest, q protocol.QuestionPrompt, qIdx int, optID string) {
	if req == nil || app.isActiveHostSyncing() || app.approvalInFlight {
		return
	}
	qid := desktopQuestionID(q, qIdx)
	if app.questionSelected == nil {
		app.questionSelected = make(map[string]map[string]bool)
	}
	cur := app.questionSelected[qid]
	if cur == nil {
		cur = make(map[string]bool)
		app.questionSelected[qid] = cur
	}
	if q.MultiSelect {
		if cur[optID] {
			delete(cur, optID)
		} else {
			cur[optID] = true
		}
	} else {
		app.questionSelected[qid] = map[string]bool{optID: true}
		if app.questionOtherMap != nil {
			app.questionOtherMap[qid] = ""
		}
		if app.questionOtherSig != nil {
			app.questionOtherSig.Set("")
		}
	}
	app.notifyTimeline()
}

func (app *App) buildDesktopQuestionAnswers(req *protocol.ApprovalRequest) []protocol.QuestionAnswer {
	if req == nil || len(req.Questions) == 0 {
		return nil
	}
	app.flushCurrentQuestionOther(req)
	out := make([]protocol.QuestionAnswer, 0, len(req.Questions))
	for i, q := range req.Questions {
		qid := desktopQuestionID(q, i)
		sel := app.questionSelected[qid]
		var optIDs []string
		for _, opt := range q.Options {
			if sel[opt.ID] {
				optIDs = append(optIDs, opt.ID)
			}
		}
		out = append(out, protocol.QuestionAnswer{
			QuestionID: qid,
			OptionIDs:  optIDs,
			Other:      strings.TrimSpace(app.questionOtherMap[qid]),
		})
	}
	return out
}

func (app *App) resolveQuestion(cancelled bool) {
	if app.isActiveHostSyncing() {
		app.showToastError(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.approvalInFlight {
		return
	}
	th := app.activeThread()
	if th == nil || !isQuestionApproval(th.PendingApproval) {
		return
	}
	req := *th.PendingApproval
	var answers []protocol.QuestionAnswer
	if !cancelled {
		answers = app.buildDesktopQuestionAnswers(&req)
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		app.approvalInFlight = true
		app.notifyTimeline()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			err := app.pool.RespondQuestion(ctx, hostID, req.SessionID, req.ApprovalID, answers, cancelled)
			app.poolMu.Lock()
			app.pendingApprovalDone = true
			app.poolMu.Unlock()
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	app.syncQuestionDraftForApproval(nil)
	app.rebuildFlatThreads()
	app.drainNextQueuedTurn(th)
	if app.vim.Context() == vim.CtxApproval || app.vim.Context() == vim.CtxOverlay {
		app.returnToNormalFocus(vim.CtxTimeline)
	}
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyComposer()
}

func (app *App) renderStructuredQuestionCard(_ ThemeSpec, _ *threadItem, maxW float32) {
	currentReq := func() (*threadItem, *protocol.ApprovalRequest) {
		cur := app.activeThread()
		if cur == nil || !isQuestionApproval(cur.PendingApproval) {
			return nil, nil
		}
		return cur, cur.PendingApproval
	}
	syncingFn := func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		app.timelineRev.Get()
		return app.isActiveHostSyncing()
	}
	disabledFn := func() bool {
		app.overlayRev.Get()
		return syncingFn() || app.approvalInFlight
	}

	ui.Column().Key("question-card").
		Role(ui.RoleAlert).
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
				app.timelineRev.Get()
				app.sidebarRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				accent := spec.Tokens.StatusPlan
				return style.Of(
					style.Padding(Space3, Space3),
					style.Gap(Space2),
					style.Background(spec.ComposerBg),
					style.BorderWidth(1),
					style.BorderColor(accent.Alpha(0.7)),
				)
			}),
		).
		Children(func() {
			ui.Dynamic(func() {
				app.timelineRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.overlayRev.Get()
				app.themeRev.Get()

				_, req := currentReq()
				if req == nil {
					return
				}
				app.syncQuestionDraftForApproval(req)
				spec := app.currentTheme()
				m := app.msgs()
				accent := spec.Tokens.StatusPlan
				questions := req.Questions
				stepIdx := app.questionStepIdx
				if len(questions) > 0 {
					if stepIdx < 0 {
						stepIdx = 0
					}
					if stepIdx >= len(questions) {
						stepIdx = len(questions) - 1
					}
				} else {
					stepIdx = 0
				}

				var curQ *protocol.QuestionPrompt
				curQID := ""
				if len(questions) > 0 {
					curQ = &questions[stepIdx]
					curQID = desktopQuestionID(*curQ, stepIdx)
				}

				titleText := strings.TrimSpace(req.Title)
				if titleText == "" {
					titleText = m.QuestionTrayTitle()
				}

				// Header row: badge + title + step counter
				ui.Row().Style(style.Width(style.Fill), style.Gap(Space2), style.Align(style.Center)).Children(func() {
					ui.Text(m.ApprovalBoundaryQuestion()).
						Key("question-boundary-badge").
						Style(
							style.FontSize(10),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.Padding(SpaceHair, SpaceTight),
							style.Radius(NestedRadius(RadiusXL, Space2)),
							style.TextColor(accent),
							style.Background(spec.Tokens.CardBg),
							style.BorderWidth(1),
							style.BorderColor(accent.Alpha(0.55)),
						)
					ui.Text(titleText).
						Style(
							style.FontSize(12),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.MinWidth(0),
							style.Grow(1),
							style.TextColor(style.Palette.Text),
						).
						TruncateMiddle()
					if len(questions) > 1 {
						ui.Text(m.QuestionStepCounter(stepIdx+1, len(questions))).
							Key("question-step-counter").
							Style(
								style.FontSize(11),
								style.SingleLine(true),
								style.TextColor(style.Palette.TextMuted),
							)
					}
				})

				if msg := strings.TrimSpace(req.Message); msg != "" && (curQ == nil || msg != strings.TrimSpace(curQ.Question)) {
					ui.Text(msg).
						Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Width(style.Fill))
				}

				// Multi-question step pills
				if len(questions) > 1 {
					ui.Row().Style(style.Width(style.Fill), style.Gap(Space1), style.Wrap(true)).Children(func() {
						for idx, q := range questions {
							qIdx := idx
							qid := desktopQuestionID(q, idx)
							isCur := idx == stepIdx
							answered := len(app.questionSelected[qid]) > 0 || strings.TrimSpace(app.questionOtherMap[qid]) != ""
							label := strings.TrimSpace(q.Header)
							if label == "" {
								label = fmt.Sprintf("%d", idx+1)
							}
							if answered {
								label = "✓ " + label
							}
							bg := spec.Tokens.SecondaryBtnBg
							fg := style.Palette.TextMuted
							if isCur {
								bg = accent.Alpha(0.20)
								fg = accent
							}
							ui.Button(label).
								Key(fmt.Sprintf("question-step-tab-%d", qIdx)).
								KeepFocus().
								Style(
									style.FontSize(11),
									style.Padding(SpaceHair, Space2),
									style.Radius(RadiusPill),
									style.Background(bg),
									style.TextColor(fg),
								).
								OnClick(func() {
									app.selectQuestionStep(req, qIdx)
								})
						}
					})
				}

				// Active question body + options
				if curQ != nil {
					qVal := *curQ
					if strings.TrimSpace(qVal.Header) != "" || qVal.MultiSelect || qVal.Skippable {
						ui.Row().Style(style.Width(style.Fill), style.Gap(Space2), style.Align(style.Center)).Children(func() {
							if hdr := strings.TrimSpace(qVal.Header); hdr != "" {
								ui.Text(hdr).Style(
									style.FontSize(11),
									style.FontWeight(style.Bold),
									style.TextColor(accent),
								)
							}
							if qVal.MultiSelect {
								ui.Text(m.QuestionMultiHint()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
							if qVal.Skippable {
								ui.Text(m.QuestionOptionalBadge()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
						})
					}

					if promptText := strings.TrimSpace(qVal.Question); promptText != "" {
						ui.Text(promptText).
							Key("question-prompt-text").
							Style(
								style.FontSize(13),
								style.FontWeight(style.Medium),
								style.TextColor(style.Palette.Text),
								style.Width(style.Fill),
							)
					}

					if len(qVal.Options) > 0 {
						selMap := app.questionSelected[curQID]
						ui.Column().Style(style.Width(style.Fill), style.Gap(Space1)).Children(func() {
							for _, opt := range qVal.Options {
								option := opt
								selected := selMap[option.ID]
								indicator := "○"
								if qVal.MultiSelect {
									if selected {
										indicator = "☑"
									} else {
										indicator = "☐"
									}
								} else if selected {
									indicator = "●"
								}
								rowBG := spec.Tokens.CardBg
								rowBorder := style.Palette.Border
								if selected {
									rowBG = accent.Alpha(0.14)
									rowBorder = accent.Alpha(0.75)
								}
								ui.Row().
									Key("question-opt-"+option.ID).
									Style(
										style.Width(style.Fill),
										style.Padding(SpaceTight, Space2),
										style.Gap(Space2),
										style.Align(style.Center),
										style.Radius(RadiusMD),
										style.Background(rowBG),
										style.BorderWidth(1),
										style.BorderColor(rowBorder),
									).
									OnClick(func() {
										app.toggleQuestionOption(req, qVal, stepIdx, option.ID)
									}).
									Children(func() {
										indColor := style.Palette.TextMuted
										if selected {
											indColor = accent
										}
										ui.Text(indicator).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(indColor))
										ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(SpaceHair)).Children(func() {
											lbl := strings.TrimSpace(option.Label)
											if lbl == "" {
												lbl = option.ID
											}
											weight := style.Regular
											if selected {
												weight = style.Bold
											}
											ui.Text(lbl).Style(style.FontSize(12), style.FontWeight(weight), style.TextColor(style.Palette.Text))
											if desc := strings.TrimSpace(option.Description); desc != "" {
												ui.Text(desc).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
											}
										})
									})
							}
						})
					}

					// Free-text or "Other" input
					if qVal.AllowOther || len(qVal.Options) == 0 {
						placeholder := strings.TrimSpace(qVal.Placeholder)
						if placeholder == "" {
							if len(qVal.Options) > 0 {
								placeholder = m.QuestionOtherPlaceholder()
							} else {
								placeholder = m.QuestionAnswerPlaceholder()
							}
						}
						if len(qVal.Options) > 0 {
							ui.Text(m.QuestionOtherLabel()).
								Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						}
						onTextChanged := func() {
							val := app.questionOtherSig.Peek()
							if app.questionOtherMap == nil {
								app.questionOtherMap = make(map[string]string)
							}
							app.questionOtherMap[curQID] = val
							if !qVal.MultiSelect && strings.TrimSpace(val) != "" {
								if len(app.questionSelected[curQID]) > 0 {
									delete(app.questionSelected, curQID)
									app.notifyTimeline()
								}
							}
						}
						onFocus := func(focused bool) {
							app.questionInputFocus = focused
							if focused {
								app.vim.SetMode(vim.ModeInsert)
								app.vim.SetContext(vim.CtxOverlay)
							} else if app.vim.Context() == vim.CtxOverlay {
								app.vim.SetMode(vim.ModeNormal)
								app.vim.SetContext(vim.CtxTimeline)
							}
						}
						if qVal.Multiline {
							ta := ui.TextArea(app.questionOtherSig).
								Placeholder(placeholder).
								ReadOnly(disabledFn).
								OnChange(onTextChanged).
								OnSubmit(func() {
									if stepIdx < len(questions)-1 {
										app.selectQuestionStep(req, stepIdx+1)
									} else {
										app.resolveQuestion(false)
									}
								})
							ta.Key("question-other-textarea-"+curQID).
								OnFocus(onFocus).
								Style(
									style.Width(style.Fill),
									style.MinHeight(68),
									style.MaxHeight(140),
									style.FontSize(12),
									style.Padding(SpaceTight, Space2),
									style.Radius(RadiusMD),
								)
						} else {
							inp := ui.TextInput(app.questionOtherSig).
								Placeholder(placeholder).
								Password(qVal.IsSecret).
								ReadOnly(disabledFn).
								OnChange(onTextChanged).
								OnSubmit(func() {
									if stepIdx < len(questions)-1 {
										app.selectQuestionStep(req, stepIdx+1)
									} else {
										app.resolveQuestion(false)
									}
								})
							inp.Key("question-other-input-"+curQID).
								OnFocus(onFocus).
								Style(
									style.Width(style.Fill),
									style.Height(30),
									style.FontSize(12),
									style.Padding(0, Space2),
									style.Radius(RadiusMD),
								)
						}
					}
				}

				if syncingFn() {
					ui.Text(m.ApprovalSyncingLocked()).
						Role(ui.RoleStatus).
						Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(spec.Tokens.StatusApproval))
				}

				// Footer action bar: Cancel · Back · Next/Submit
				hasNext := len(questions) > 0 && stepIdx < len(questions)-1
				primaryDisabled := func() bool {
					app.overlayRev.Get()
					app.timelineRev.Get()
					if disabledFn() {
						return true
					}
					if len(questions) == 0 {
						return false
					}
					liveOther := app.questionOtherSig.Get()
					if hasNext && curQ != nil {
						return !isDesktopQuestionStepAnswered(*curQ, app.questionSelected[curQID], liveOther)
					}
					for i, q := range questions {
						qid := desktopQuestionID(q, i)
						other := app.questionOtherMap[qid]
						if i == stepIdx {
							other = liveOther
						}
						if !isDesktopQuestionStepAnswered(q, app.questionSelected[qid], other) {
							return true
						}
					}
					return false
				}

				ui.Row().Style(style.Width(style.Fill), style.Gap(SpaceTight), style.Justify(style.End), style.Align(style.Center)).Children(func() {
					ui.Button(m.QuestionActionCancel()).
						Key("btn-question-cancel").
						KeepFocus().
						Disabled(disabledFn).
						Style(style.Padding(Space1, SpaceSnug)).
						OnClick(func() {
							app.resolveQuestion(true)
						})

					if stepIdx > 0 {
						ui.Button(m.QuestionActionBack()).
							Key("btn-question-back").
							KeepFocus().
							Disabled(disabledFn).
							Style(style.Padding(Space1, SpaceSnug)).
							OnClick(func() {
								app.selectQuestionStep(req, stepIdx-1)
							})
					}

					primaryLabel := m.QuestionActionSubmit()
					if hasNext {
						primaryLabel = m.QuestionActionNext()
					}
					ui.PrimaryButton(primaryLabel).
						Key("btn-question-submit").
						KeepFocus().
						Disabled(primaryDisabled).
						Style(style.Padding(Space1, SpaceSnug)).
						OnClick(func() {
							if hasNext {
								app.selectQuestionStep(req, stepIdx+1)
							} else {
								app.resolveQuestion(false)
							}
						})
				})
			})
		})
}
