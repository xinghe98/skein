package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/internal/office"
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

type questionDraftState struct {
	approvalID string
	stepIdx    int
	selected   map[string]map[string]bool
	otherMap   map[string]string
	otherSig   *ui.Signal[string]
}

func questionDraftKey(req *protocol.ApprovalRequest) string {
	if req == nil {
		return ""
	}
	if id := strings.TrimSpace(req.ApprovalID); id != "" {
		return id
	}
	if sid := strings.TrimSpace(req.SessionID); sid != "" {
		return "session:" + sid
	}
	return "__default__"
}

func (app *App) mirrorQuestionDraftToLegacyFields(d *questionDraftState) {
	if app == nil {
		return
	}
	if d == nil {
		app.questionApprovalID = ""
		app.questionStepIdx = 0
		app.questionSelected = make(map[string]map[string]bool)
		app.questionOtherMap = make(map[string]string)
		if app.questionOtherSig == nil {
			app.questionOtherSig = ui.NewSignal("")
		} else {
			app.questionOtherSig.Set("")
		}
		return
	}
	app.questionApprovalID = d.approvalID
	app.questionStepIdx = d.stepIdx
	app.questionSelected = d.selected
	app.questionOtherMap = d.otherMap
	app.questionOtherSig = d.otherSig
}

func (app *App) ensureQuestionDraft(req *protocol.ApprovalRequest) *questionDraftState {
	if app == nil || !isQuestionApproval(req) {
		return nil
	}
	key := questionDraftKey(req)
	if app.questionDrafts == nil {
		app.questionDrafts = make(map[string]*questionDraftState)
	}
	if d := app.questionDrafts[key]; d != nil {
		if len(req.Questions) > 0 {
			if d.stepIdx < 0 {
				d.stepIdx = 0
			}
			if d.stepIdx >= len(req.Questions) {
				d.stepIdx = len(req.Questions) - 1
			}
		} else {
			d.stepIdx = 0
		}
		if d.selected == nil {
			d.selected = make(map[string]map[string]bool)
		}
		if d.otherMap == nil {
			d.otherMap = make(map[string]string)
		}
		if d.otherSig == nil {
			initialText := ""
			if len(req.Questions) > 0 {
				initialText = d.otherMap[desktopQuestionID(req.Questions[d.stepIdx], d.stepIdx)]
			}
			d.otherSig = ui.NewSignal(initialText)
		}
		return d
	}

	d := &questionDraftState{
		approvalID: req.ApprovalID,
		stepIdx:    0,
		selected:   make(map[string]map[string]bool, len(req.Questions)),
		otherMap:   make(map[string]string, len(req.Questions)),
	}
	for i, q := range req.Questions {
		qid := desktopQuestionID(q, i)
		if len(q.Options) == 0 && strings.TrimSpace(q.InitialValue) != "" {
			d.otherMap[qid] = q.InitialValue
		}
	}
	initialText := ""
	if len(req.Questions) > 0 {
		initialText = d.otherMap[desktopQuestionID(req.Questions[0], 0)]
	}
	d.otherSig = ui.NewSignal(initialText)
	app.questionDrafts[key] = d
	return d
}

func (app *App) clearQuestionDraft(req *protocol.ApprovalRequest) {
	if app == nil || req == nil {
		return
	}
	key := questionDraftKey(req)
	if app.questionDrafts != nil {
		delete(app.questionDrafts, key)
	}
	if app.questionApprovalID == req.ApprovalID || (req.ApprovalID == "" && app.questionApprovalID == key) {
		app.mirrorQuestionDraftToLegacyFields(nil)
	}
}

func (app *App) syncQuestionDraftForApproval(req *protocol.ApprovalRequest) {
	if !isQuestionApproval(req) {
		if app.questionApprovalID != "" {
			app.mirrorQuestionDraftToLegacyFields(nil)
		}
		return
	}
	d := app.ensureQuestionDraft(req)
	app.mirrorQuestionDraftToLegacyFields(d)
}

func (app *App) flushCurrentQuestionOther(req *protocol.ApprovalRequest) {
	if req == nil || len(req.Questions) == 0 {
		return
	}
	d := app.ensureQuestionDraft(req)
	if d == nil || d.otherSig == nil {
		return
	}
	idx := d.stepIdx
	if idx < 0 || idx >= len(req.Questions) {
		idx = 0
	}
	qid := desktopQuestionID(req.Questions[idx], idx)
	if d.otherMap == nil {
		d.otherMap = make(map[string]string)
	}
	d.otherMap[qid] = d.otherSig.Peek()
}

func (app *App) selectQuestionStep(req *protocol.ApprovalRequest, nextIdx int) {
	if req == nil || len(req.Questions) == 0 {
		return
	}
	d := app.ensureQuestionDraft(req)
	if d == nil {
		return
	}
	app.flushCurrentQuestionOther(req)
	if nextIdx < 0 {
		nextIdx = 0
	}
	if nextIdx >= len(req.Questions) {
		nextIdx = len(req.Questions) - 1
	}
	d.stepIdx = nextIdx
	nextQID := desktopQuestionID(req.Questions[nextIdx], nextIdx)
	if d.otherSig != nil {
		d.otherSig.Set(d.otherMap[nextQID])
	}
	app.mirrorQuestionDraftToLegacyFields(d)
	app.notifyTimeline()
	app.notifyOverlay()
}

func (app *App) toggleQuestionOption(req *protocol.ApprovalRequest, q protocol.QuestionPrompt, qIdx int, optID string) {
	app.toggleQuestionOptionForHost(req, q, qIdx, optID, "")
}

func (app *App) toggleQuestionOptionForHost(req *protocol.ApprovalRequest, q protocol.QuestionPrompt, qIdx int, optID, hostID string) {
	if req == nil || app.isHostSyncingFor(hostID) || app.approvalInFlight {
		return
	}
	d := app.ensureQuestionDraft(req)
	if d == nil {
		return
	}
	qid := desktopQuestionID(q, qIdx)
	if d.selected == nil {
		d.selected = make(map[string]map[string]bool)
	}
	cur := d.selected[qid]
	if cur == nil {
		cur = make(map[string]bool)
		d.selected[qid] = cur
	}
	if q.MultiSelect {
		if cur[optID] {
			delete(cur, optID)
		} else {
			cur[optID] = true
		}
	} else {
		d.selected[qid] = map[string]bool{optID: true}
		if d.otherMap != nil {
			d.otherMap[qid] = ""
		}
		if d.otherSig != nil && d.stepIdx == qIdx {
			d.otherSig.Set("")
		}
	}
	app.mirrorQuestionDraftToLegacyFields(d)
	app.notifyTimeline()
	app.notifyOverlay()
}

func (app *App) buildDesktopQuestionAnswers(req *protocol.ApprovalRequest) []protocol.QuestionAnswer {
	if req == nil || len(req.Questions) == 0 {
		return nil
	}
	d := app.ensureQuestionDraft(req)
	if d == nil {
		return nil
	}
	app.flushCurrentQuestionOther(req)
	out := make([]protocol.QuestionAnswer, 0, len(req.Questions))
	for i, q := range req.Questions {
		qid := desktopQuestionID(q, i)
		sel := d.selected[qid]
		var optIDs []string
		for _, opt := range q.Options {
			if sel[opt.ID] {
				optIDs = append(optIDs, opt.ID)
			}
		}
		out = append(out, protocol.QuestionAnswer{
			QuestionID: qid,
			OptionIDs:  optIDs,
			Other:      strings.TrimSpace(d.otherMap[qid]),
		})
	}
	return out
}

func (app *App) resolveQuestion(cancelled bool) {
	th := app.activeThread()
	if th == nil || !isQuestionApproval(th.PendingApproval) {
		return
	}
	req := *th.PendingApproval
	var answers []protocol.QuestionAnswer
	if !cancelled {
		answers = app.buildDesktopQuestionAnswers(&req)
	}
	app.resolveQuestionForSession(th.ID, th.HostID, &req, answers, cancelled)
}

// resolveQuestionForSession submits or cancels a structured question approval
// for any session (active or background) without mutating app.activeThreadID.
func (app *App) resolveQuestionForSession(
	sessionID, hostID string,
	req *protocol.ApprovalRequest,
	answers []protocol.QuestionAnswer,
	cancelled bool,
) {
	if app == nil || !isQuestionApproval(req) {
		return
	}
	if app.isHostSyncingFor(hostID) {
		app.showToastWarning(app.msgs().TooltipSyncingBlocked())
		return
	}
	if app.approvalInFlight {
		return
	}
	targetSessionID := strings.TrimSpace(sessionID)
	if targetSessionID == "" {
		targetSessionID = req.SessionID
	}
	targetHostID := strings.TrimSpace(hostID)
	th := app.findThread(targetHostID, targetSessionID)
	if targetHostID == "" && th != nil {
		targetHostID = th.HostID
	}
	reqCopy := *req
	if app.pool != nil {
		if !app.hasLivePoolHost(targetHostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		resolvedHost := app.resolvePoolHostID(targetHostID)
		app.approvalInFlight = true
		app.notifyTimeline()
		app.notifyOverlay()
		ansCopy := append([]protocol.QuestionAnswer(nil), answers...)
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			err := app.pool.RespondQuestion(ctx, resolvedHost, targetSessionID, reqCopy.ApprovalID, ansCopy, cancelled)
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
	if th != nil && th.PendingApproval != nil && (reqCopy.ApprovalID == "" || th.PendingApproval.ApprovalID == reqCopy.ApprovalID) {
		th.PendingApproval = nil
		th.Status = protocol.SessionIdle
		app.drainNextQueuedTurn(th)
	}
	delete(app.peekDeferredIDs, reqCopy.ApprovalID)
	delete(app.peekDetailsExpanded, reqCopy.ApprovalID)
	delete(app.approvalEscalationTier, reqCopy.ApprovalID)
	delete(app.approvalNudged, reqCopy.ApprovalID)
	app.clearQuestionDraft(&reqCopy)
	app.rebuildLocalPendingApprovals()
	app.rebuildFlatThreads()
	if !app.IsPeekOverlayOpen() && (app.vim.Context() == vim.CtxApproval || app.vim.Context() == vim.CtxOverlay) {
		app.returnToNormalFocus(vim.CtxTimeline)
	}
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyComposer()
	app.notifyOverlay()
}

func (app *App) renderStructuredQuestionCard(spec ThemeSpec, _ *threadItem, maxW float32) {
	app.renderStructuredQuestionCardForTarget(
		spec,
		func() (*threadItem, *protocol.ApprovalRequest, string, string) {
			cur := app.activeThread()
			if cur == nil || !isQuestionApproval(cur.PendingApproval) {
				return nil, nil, "", ""
			}
			return cur, cur.PendingApproval, cur.ID, cur.HostID
		},
		"",
		maxW,
	)
}

func (app *App) renderStructuredQuestionCardForTarget(
	_ ThemeSpec,
	resolveTarget func() (*threadItem, *protocol.ApprovalRequest, string, string),
	keyPrefix string,
	maxW float32,
) {
	c := ui.Current()
	isPeek := keyPrefix != ""

	syncingFn := func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		app.timelineRev.Get()
		app.overlayRev.Get()
		_, _, _, hostID := resolveTarget()
		return app.isHostSyncingFor(hostID)
	}
	disabledFn := func() bool {
		app.overlayRev.Get()
		return syncingFn() || app.approvalInFlight
	}

	ui.Column().Key(keyPrefix+"question-card").
		Role(ui.RoleAlert).
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.MinHeight(0),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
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
			type questionCardKey struct {
				valid           bool
				draftKey        string
				approvalID      string
				targetSessionID string
				targetHostID    string
				stepIdx         int
				title           string
				message         string
				questionCount   int
				locale          string
				themeRev        uint64
				maxW            float32
			}
			ui.DynamicOn(func() questionCardKey {
				app.timelineRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.overlayRev.Get()
				tRev := app.themeRev.Get()

				_, req, targetSessionID, targetHostID := resolveTarget()
				if req == nil {
					return questionCardKey{themeRev: tRev}
				}
				draft := app.ensureQuestionDraft(req)
				stepIdx := 0
				if draft != nil {
					stepIdx = draft.stepIdx
				}
				return questionCardKey{
					valid:           true,
					draftKey:        questionDraftKey(req),
					approvalID:      req.ApprovalID,
					targetSessionID: targetSessionID,
					targetHostID:    targetHostID,
					stepIdx:         stepIdx,
					title:           strings.TrimSpace(req.Title),
					message:         strings.TrimSpace(req.Message),
					questionCount:   len(req.Questions),
					locale:          app.effectiveLocale(),
					themeRev:        tRev,
					maxW:            maxW,
				}
			}, func(qk questionCardKey) {
				if !qk.valid {
					return
				}
				th, req, targetSessionID, targetHostID := resolveTarget()
				if req == nil {
					return
				}
				draft := app.ensureQuestionDraft(req)
				if draft == nil {
					return
				}
				spec := app.currentTheme()
				m := app.msgs()
				accent := spec.Tokens.StatusPlan
				questions := req.Questions
				stepIdx := draft.stepIdx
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

				hasNext := len(questions) > 0 && stepIdx < len(questions)-1
				isPrimaryDisabled := func(track bool) bool {
					if track {
						app.overlayRev.Get()
						app.timelineRev.Get()
						if disabledFn() {
							return true
						}
					} else {
						if app.isHostSyncingFor(targetHostID) || app.approvalInFlight {
							return true
						}
					}
					if len(questions) == 0 {
						return false
					}
					var liveOther string
					if draft.otherSig != nil {
						if track {
							liveOther = draft.otherSig.Get()
						} else {
							liveOther = draft.otherSig.Peek()
						}
					}
					if hasNext && curQ != nil {
						return !isDesktopQuestionStepAnswered(*curQ, draft.selected[curQID], liveOther)
					}
					for i, q := range questions {
						qid := desktopQuestionID(q, i)
						other := draft.otherMap[qid]
						if i == stepIdx {
							other = liveOther
						}
						if !isDesktopQuestionStepAnswered(q, draft.selected[qid], other) {
							return true
						}
					}
					return false
				}
				primaryDisabled := func() bool {
					return isPrimaryDisabled(true)
				}

				submitAnswer := func(cancelled bool) {
					var answers []protocol.QuestionAnswer
					if !cancelled {
						answers = app.buildDesktopQuestionAnswers(req)
					}
					app.resolveQuestionForSession(targetSessionID, targetHostID, req, answers, cancelled)
				}

				// 1. Pinned Header row: badge + title + step counter
				ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(Space2), style.Align(style.Center)).Children(func() {
					ui.Text(m.ApprovalBoundaryQuestion()).
						Key(keyPrefix+"question-boundary-badge").
						Style(
							style.FontSize(10),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.Padding(SpaceHair, SpaceTight),
							style.Radius(RadiusSM),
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
							Key(keyPrefix+"question-step-counter").
							Style(
								style.FontSize(11),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(style.Palette.TextMuted),
							)
					}
				})

				// 2. Pinned Multi-question step tabs (reactive answered indicator without tearing down focused input)
				if len(questions) > 1 {
					ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(Space1), style.Wrap(true)).Children(func() {
						for idx, q := range questions {
							qIdx := idx
							qid := desktopQuestionID(q, idx)
							isCur := idx == stepIdx
							baseLabel := strings.TrimSpace(q.Header)
							if baseLabel == "" {
								baseLabel = fmt.Sprintf("%d", idx+1)
							}
							bg := spec.Tokens.SecondaryBtnBg
							fg := spec.UI.TextMuted
							borderCol := spec.Tokens.HairlineBorder
							weight := style.Regular
							if isCur {
								bg = spec.Tokens.MenuSelectedBg
								fg = spec.UI.Text
								borderCol = spec.Tokens.ActiveBorder
								weight = style.Bold
							}
							ui.Button(func() string {
								app.timelineRev.Get()
								app.overlayRev.Get()
								otherVal := draft.otherMap[qid]
								if isCur && draft.otherSig != nil {
									otherVal = draft.otherSig.Get()
								}
								if len(draft.selected[qid]) > 0 || strings.TrimSpace(otherVal) != "" {
									return "✓ " + baseLabel
								}
								return baseLabel
							}).
								Key(fmt.Sprintf("%squestion-step-tab-%d", keyPrefix, qIdx)).
								KeepFocus().
								Style(
									style.FontSize(11),
									style.FontWeight(weight),
									style.Padding(SpaceHair, Space2),
									style.Radius(RadiusSM),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(borderCol),
									style.TextColor(fg),
								).
								OnClick(func() {
									app.selectQuestionStep(req, qIdx)
								})
						}
					})
				}

				// 3. Scrollable middle: message, prompt markdown, artifact chips, options & free-text input
				ui.ScrollView().Key(fmt.Sprintf("%squestion-body-scroll-%s-%d", keyPrefix, qk.draftKey, stepIdx)).
					Style(
						style.Width(style.Fill),
						style.MinHeight(0),
						style.MaxHeight(func() style.Length {
							winH := c.Size().Get().Height
							capH := float32(340)
							if isPeek {
								capH = 380
							}
							if winH > 0 {
								var avail float32
								if isPeek {
									avail = winH*0.86 - 260
								} else {
									avail = winH - 340
								}
								if avail < 120 {
									avail = 120
								}
								if avail < capH {
									capH = avail
								}
							}
							return style.Px(capH)
						}),
					).
					Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(Space2)).Children(func() {
							if msg := strings.TrimSpace(req.Message); msg != "" && (curQ == nil || msg != strings.TrimSpace(curQ.Question)) {
								app.renderQuestionMarkdownText(spec, keyPrefix+"question-msg-"+req.ApprovalID, msg, true, maxW)
							}

							if curQ != nil {
								qVal := *curQ
								if strings.TrimSpace(qVal.Header) != "" || qVal.MultiSelect || qVal.Skippable {
									ui.Row().Style(style.Width(style.Fill), style.Gap(Space2), style.Align(style.Center), style.Wrap(true)).Children(func() {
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
									ui.Column().
										Key(keyPrefix+"question-prompt-text").
										Style(style.Width(style.Fill), style.Gap(Space1)).
										Children(func() {
											app.renderQuestionMarkdownText(spec, fmt.Sprintf("%squestion-q-%s-%s", keyPrefix, req.ApprovalID, curQID), promptText, false, maxW)
										})
								}

								if chips := app.resolveQuestionArtifactChips(th, req, curQ); len(chips) > 0 {
									ui.Row().
										Key(fmt.Sprintf("%squestion-artifact-chips-%s-%s", keyPrefix, req.ApprovalID, curQID)).
										Style(style.Width(style.Fill), style.Gap(Space1), style.Wrap(true)).
										Children(func() {
											for ci, chip := range chips {
												ch := chip
												glyph := questionArtifactChipGlyph(ch.Category)
												btn := ui.ButtonBase().
													Key(fmt.Sprintf("%squestion-artifact-chip-%d", keyPrefix, ci)).
													Role(ui.RoleButton).
													Label(ch.DisplayName + " · " + m.ArtifactsActionPreview()).
													Tooltip(ch.ResolvedPath).
													KeepFocus().
													Style(
														style.Padding(Space1, Space2),
														style.Radius(RadiusMD),
														style.Gap(Space1),
														style.Align(style.Center),
														style.BorderWidth(1),
														style.Background(spec.Tokens.CardBg),
														style.BorderColor(spec.Tokens.HairlineBorder),
														style.Cursor(style.CursorPointer),
														style.Hover(
															style.Background(style.Palette.SurfaceHover),
															style.BorderColor(style.Palette.Accent.Alpha(0.55)),
														),
													)
												btn.Children(func() {
													ui.Text(glyph).Style(
														style.FontSize(11),
														style.SingleLine(true),
														style.NoShrink(true),
														style.TextColor(style.Palette.TextMuted),
													)
													ui.Text(ch.DisplayName).Style(
														style.FontSize(11.5),
														style.FontWeight(style.Medium),
														style.SingleLine(true),
														style.TextColor(style.Palette.Text),
													)
													ui.Text("· "+m.ArtifactsActionPreview()).Style(
														style.FontSize(11),
														style.SingleLine(true),
														style.NoShrink(true),
														style.TextColor(style.Palette.Accent),
													)
												})
												btn.OnClick(func() {
													app.openArtifactPreview(ch.ResolvedPath, ch.Category)
												})
											}
										})
								}

								if len(qVal.Options) > 0 {
									optRole := ui.RoleRadio
									if qVal.MultiSelect {
										optRole = ui.RoleCheckBox
									}
									ui.Column().Style(style.Width(style.Fill), style.Gap(Space1)).Children(func() {
										for optIdx, opt := range qVal.Options {
											option := opt
											optKeyID := option.ID
											if optKeyID == "" {
												optKeyID = fmt.Sprintf("idx-%d", optIdx)
											}
											lbl := strings.TrimSpace(option.Label)
											if lbl == "" {
												lbl = option.ID
											}
											if lbl == "" {
												lbl = fmt.Sprintf("%d", optIdx+1)
											}
											selectedFn := func() bool {
												app.timelineRev.Get()
												app.overlayRev.Get()
												return draft.selected[curQID][option.ID]
											}
											optBtn := ui.ButtonBase().
												Key(fmt.Sprintf("%squestion-opt-%d-%s", keyPrefix, optIdx, optKeyID)).
												Role(optRole).
												Checked(selectedFn).
												Label(lbl).
												Focusable().
												KeepFocus().
												TabStop(false).
												Style(
													style.Width(style.Fill),
													style.Padding(SpaceTight, Space2),
													style.Gap(Space2),
													style.Align(style.Center),
													style.Radius(RadiusMD),
													style.BorderWidth(1),
													style.Cursor(style.CursorPointer),
													transitionInteractiveColors().attr(),
													style.Dynamic(func() style.Attr {
														app.themeRev.Get()
														curSpec := app.currentTheme()
														curAccent := curSpec.Tokens.StatusPlan
														if selectedFn() {
															return style.Of(
																style.Background(curAccent.Alpha(0.14)),
																style.BorderColor(curAccent.Alpha(0.75)),
																style.Hover(
																	style.Background(curAccent.Alpha(0.20)),
																	style.BorderColor(curAccent),
																),
															)
														}
														return style.Of(
															style.Background(curSpec.Tokens.CardBg),
															style.BorderColor(style.Palette.Border),
															style.Hover(
																style.Background(style.Palette.SurfaceHover),
																style.BorderColor(curAccent.Alpha(0.55)),
															),
														)
													}),
												)
											optBtn.OnClick(func() {
												app.toggleQuestionOptionForHost(req, qVal, stepIdx, option.ID, targetHostID)
											})
											optBtn.Children(func() {
												ui.Text(func() string {
													selected := selectedFn()
													if qVal.MultiSelect {
														if selected {
															return "☑"
														}
														return "☐"
													}
													if selected {
														return "●"
													}
													return "○"
												}).Style(
													style.FontSize(12),
													style.FontWeight(style.Bold),
													style.NoShrink(true),
													style.TextColor(func() style.Color {
														app.themeRev.Get()
														if selectedFn() {
															return app.currentTheme().Tokens.StatusPlan
														}
														return style.Palette.TextMuted
													}),
												)
												ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(SpaceHair)).Children(func() {
													ui.Text(lbl).Style(
														style.FontSize(12),
														style.TextColor(style.Palette.Text),
														style.Dynamic(func() style.Attr {
															if selectedFn() {
																return style.FontWeight(style.Bold)
															}
															return style.FontWeight(style.Regular)
														}),
													)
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
										app.recordUserTyping(app.now())
										val := draft.otherSig.Peek()
										if draft.otherMap == nil {
											draft.otherMap = make(map[string]string)
										}
										draft.otherMap[curQID] = val
										if !qVal.MultiSelect && strings.TrimSpace(val) != "" {
											if len(draft.selected[curQID]) > 0 {
												delete(draft.selected, curQID)
												app.mirrorQuestionDraftToLegacyFields(draft)
												app.notifyTimeline()
												app.notifyOverlay()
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
											if app.IsPeekOverlayOpen() {
												app.vim.SetContext(vim.CtxApproval)
											} else {
												app.vim.SetContext(vim.CtxTimeline)
											}
										}
									}
									onInputSubmit := func() {
										if isPrimaryDisabled(false) {
											return
										}
										if hasNext {
											app.selectQuestionStep(req, stepIdx+1)
										} else {
											submitAnswer(false)
										}
									}
									if qVal.Multiline {
										ta := ui.TextArea(draft.otherSig).
											Placeholder(placeholder).
											ReadOnly(disabledFn).
											OnChange(onTextChanged).
											OnSubmit(onInputSubmit)
										ta.Key(keyPrefix+"question-other-textarea-"+curQID).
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
										inp := ui.TextInput(draft.otherSig).
											Placeholder(placeholder).
											Password(qVal.IsSecret).
											ReadOnly(disabledFn).
											OnChange(onTextChanged).
											OnSubmit(onInputSubmit)
										inp.Key(keyPrefix+"question-other-input-"+curQID).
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
						})
					})

				// 4. Pinned syncing alert + Footer action bar: Cancel · Back · Next/Submit
				ui.Show(syncingFn, func() {
					ui.Text(m.ApprovalSyncingLocked()).
						Role(ui.RoleStatus).
						Style(style.FontSize(11), style.FontWeight(style.Bold), style.NoShrink(true), style.TextColor(spec.Tokens.StatusApproval))
				})

				ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(SpaceTight), style.Justify(style.End), style.Align(style.Center)).Children(func() {
					ui.Button(m.QuestionActionCancel()).
						Key(keyPrefix+"btn-question-cancel").
						KeepFocus().
						Disabled(disabledFn).
						Style(style.Padding(Space1, SpaceSnug)).
						OnClick(func() {
							submitAnswer(true)
						})

					if stepIdx > 0 {
						ui.Button(m.QuestionActionBack()).
							Key(keyPrefix+"btn-question-back").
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
						Key(keyPrefix+"btn-question-submit").
						KeepFocus().
						Disabled(primaryDisabled).
						Style(style.Padding(Space1, SpaceSnug)).
						OnClick(func() {
							if hasNext {
								app.selectQuestionStep(req, stepIdx+1)
							} else {
								submitAnswer(false)
							}
						})
				})
			})
		})
}

const (
	questionArtifactChipLimit       = 6
	questionRecentMessageScanWindow = 16
)

type questionArtifactChip struct {
	DisplayName  string
	ResolvedPath string
	Category     string
}

func questionArtifactChipGlyph(category string) string {
	switch category {
	case protocol.ArtifactCategoryImage:
		return "🖼"
	case protocol.ArtifactCategorySpreadsheet:
		return "📊"
	default:
		return "📄"
	}
}

func isQuestionPreviewableArtifactExt(p string) bool {
	return protocol.IsPreviewableDocExt(p) ||
		protocol.IsPreviewableTableExt(p) ||
		isMarkdownInlineImageExt(p)
}

func (app *App) questionMarkdownOpts(spec ThemeSpec, muted bool, withRichBlocks bool, maxW float32) *markdown.Options {
	if app.mdOpts.Theme == nil || app.mdPlainOpts.Theme == nil {
		app.configureMarkdownOptions()
	}
	t := spec.UI
	if t == nil {
		t = ui.Current().Theme()
	}
	theme := &markdown.Theme{}
	if muted {
		syncThoughtMarkdownTheme(theme, t, spec)
		theme.FontSize = 12
	} else {
		syncChatMarkdownTheme(theme, t, spec)
		theme.FontSize = 13
	}
	theme.LineHeight = 1.48
	theme.BlockSpacing = 0.35
	theme.ItemSpacing = 0.22
	theme.ListIndent = 1.30
	theme.CodeBlockRadius = RadiusMD
	theme.CodeBlockPadding = 0.65
	headingColor := t.Text
	if muted {
		headingColor = t.TextMuted
	}
	theme.Headings = [6]markdown.HeadingStyle{
		{Size: 1.12, Weight: style.Semibold, Color: headingColor, Top: 0.72, Bottom: 0.26, Rule: false},
		{Size: 1.07, Weight: style.Semibold, Color: headingColor, Top: 0.64, Bottom: 0.24, Rule: false},
		{Size: 1.03, Weight: style.Semibold, Color: headingColor, Top: 0.56, Bottom: 0.22, Rule: false},
		{Size: 1.00, Weight: style.Semibold, Color: headingColor, Top: 0.48, Bottom: 0.20, Rule: false},
		{Size: 1.00, Weight: style.Semibold, Color: headingColor, Top: 0.44, Bottom: 0.18, Rule: false},
		{Size: 1.00, Weight: style.Semibold, Color: t.TextMuted, Top: 0.44, Bottom: 0.18, Rule: false},
	}
	bodyMaxW := maxW - Space3*2
	if bodyMaxW < 240 {
		bodyMaxW = maxW
	}
	return app.cloneMarkdownOptsForContainer(theme, withRichBlocks, bodyMaxW)
}

func (app *App) renderQuestionMarkdownText(spec ThemeSpec, keyPrefix, text string, muted bool, maxW float32) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return
	}
	meta := app.cachedMarkdownMeta(clean, false)
	opts := app.questionMarkdownOpts(spec, muted, meta.hasRichBlocks, maxW)
	markdown.View(preprocessMarkdownForDisplay(clean), opts)
	if len(meta.galleryImages) > 0 {
		app.renderInlineImageGalleryRefs(keyPrefix+"-gallery", meta.galleryImages)
	}
}

var (
	reQuestionExternalURL  = regexp.MustCompile(`(?i)\b(?:https?|mailto|ftp|ftps|ws|wss|ssh|data|javascript)://[^\s<>()\[\]"'` + "`" + `]+`)
	reQuestionFileURI      = regexp.MustCompile(`(?i)file://[^\s<>()\[\]"'` + "`" + `，。；：！？（）【】「」、]+`)
	reQuestionMdLink       = regexp.MustCompile(`!?\[[^\]]*\]\((<[^>\r\n]+>|(?:[^()\r\n]|\([^()\r\n]*\))+)\)`)
	reQuestionInlineCode   = regexp.MustCompile("`([^`\r\n]+)`")
	reQuestionBareArtifact = regexp.MustCompile(`(?i)(?:[A-Za-z]:[/\\]|/)?[A-Za-z0-9_.\-]+(?:[/\\][A-Za-z0-9_.\-]+)*\.(?:md|markdown|txt|docx|xlsx|csv|tsv|png|jpe?g|webp|gif|bmp|svg)\b`)
	reQuestionAnyPathToken = regexp.MustCompile(`(?i)(?:file://[^\s<>()\[\]"'` + "`" + `，。；：！？（）【】「」、]+|(?:[A-Za-z]:[/\\]|/)[^\s<>()\[\]"'` + "`" + `，。；：！？（）【】「」、]+\.(?:md|markdown|txt|docx|xlsx|csv|tsv|png|jpe?g|webp|gif|bmp|svg)|[A-Za-z0-9_.\-]+(?:[/\\][A-Za-z0-9_.\-]+)+\.(?:md|markdown|txt|docx|xlsx|csv|tsv|png|jpe?g|webp|gif|bmp|svg))`)
)

func maskExternalURLsForArtifactScan(text string) string {
	return reQuestionExternalURL.ReplaceAllStringFunc(text, func(s string) string {
		return strings.Repeat(" ", len(s))
	})
}

func extractQuestionMentionedArtifacts(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	masked := maskExternalURLsForArtifactScan(text)
	var out []string
	seen := make(map[string]bool, 4)

	addToken := func(raw string) {
		cand := strings.TrimSpace(raw)
		if cand == "" {
			return
		}
		// Strip optional Markdown link title after whitespace inside (...).
		if strings.HasPrefix(cand, "<") && strings.HasSuffix(cand, ">") && len(cand) >= 2 {
			cand = strings.TrimSpace(cand[1 : len(cand)-1])
		} else if idx := strings.IndexAny(cand, " \t"); idx > 0 && !strings.HasPrefix(strings.ToLower(cand), "file://") {
			// Keep spaces only if no trailing quoted title follows; strip optional title.
			tail := strings.TrimSpace(cand[idx:])
			if strings.HasPrefix(tail, `"`) || strings.HasPrefix(tail, `'`) {
				cand = strings.TrimSpace(cand[:idx])
			}
		}
		if hasNonFileURIScheme(cand) {
			return
		}
		norm, ok := protocol.NormalizeImageReferenceURL(cand)
		if !ok || hasDotDotSegment(norm) || !isQuestionPreviewableArtifactExt(norm) {
			return
		}
		key := strings.ToLower(desktopImageRefDedupKey(norm))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, norm)
	}

	masked = reQuestionMdLink.ReplaceAllStringFunc(masked, func(match string) string {
		if m := reQuestionMdLink.FindStringSubmatch(match); len(m) >= 2 {
			addToken(m[1])
		}
		return strings.Repeat(" ", len(match))
	})
	for _, m := range reQuestionInlineCode.FindAllStringSubmatch(masked, -1) {
		if len(m) >= 2 {
			addToken(m[1])
		}
	}
	for _, m := range reQuestionFileURI.FindAllString(masked, -1) {
		addToken(strings.TrimRight(m, ".,:;!?"))
	}
	for _, m := range reQuestionBareArtifact.FindAllString(masked, -1) {
		addToken(m)
	}
	return out
}

func collectArtifactPathsFromJSON(raw []byte, emit func(string)) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		collectArtifactPathsFromText(trimmed, emit)
		return
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			s := strings.TrimSpace(x)
			if s == "" {
				return
			}
			if norm, ok := protocol.NormalizeImageReferenceURL(s); ok && isQuestionPreviewableArtifactExt(norm) {
				emit(norm)
			}
			if len(s) <= 8192 {
				collectArtifactPathsFromText(s, emit)
			}
		case []any:
			for _, elem := range x {
				walk(elem)
			}
		case map[string]any:
			for _, val := range x {
				walk(val)
			}
		}
	}
	walk(parsed)
}

func collectArtifactPathsFromText(text string, emit func(string)) {
	if strings.TrimSpace(text) == "" {
		return
	}
	masked := maskExternalURLsForArtifactScan(text)
	masked = reQuestionMdLink.ReplaceAllStringFunc(masked, func(match string) string {
		if m := reQuestionMdLink.FindStringSubmatch(match); len(m) >= 2 {
			emit(m[1])
		}
		return strings.Repeat(" ", len(match))
	})
	for _, m := range reQuestionInlineCode.FindAllStringSubmatch(masked, -1) {
		if len(m) >= 2 {
			emit(m[1])
		}
	}
	for _, m := range reQuestionAnyPathToken.FindAllString(masked, -1) {
		emit(strings.TrimRight(m, ".,:;!?"))
	}
}

func (app *App) collectRecentThreadArtifactPaths(th *threadItem) []string {
	var paths []string
	seen := make(map[string]bool, 16)

	emit := func(raw string) {
		cand := strings.TrimSpace(raw)
		if cand == "" || hasNonFileURIScheme(cand) {
			return
		}
		norm, ok := protocol.NormalizeImageReferenceURL(cand)
		if !ok || hasDotDotSegment(norm) || !isQuestionPreviewableArtifactExt(norm) {
			return
		}
		key := strings.ToLower(desktopImageRefDedupKey(norm))
		if seen[key] {
			return
		}
		seen[key] = true
		paths = append(paths, norm)
	}

	if th != nil && len(th.Messages) > 0 {
		start := len(th.Messages) - 1
		minIdx := max(0, len(th.Messages)-questionRecentMessageScanWindow)
		for i := start; i >= minIdx; i-- {
			msg := th.Messages[i]
			if msg == nil {
				continue
			}
			// Newest tool calls / activity items first.
			act := resolveMessageActivity(msg)
			for j := len(act.Items) - 1; j >= 0; j-- {
				it := act.Items[j]
				for _, fp := range it.FilePaths {
					emit(fp)
				}
				for _, loc := range it.Locations {
					emit(loc.Path)
				}
				if it.InputText != "" {
					collectArtifactPathsFromJSON([]byte(it.InputText), emit)
				}
				if it.Output != "" {
					collectArtifactPathsFromText(it.Output, emit)
				}
				if it.Title != "" {
					collectArtifactPathsFromText(it.Title, emit)
				}
				if it.Summary != "" {
					collectArtifactPathsFromText(it.Summary, emit)
				}
				if it.Collab != nil {
					collectArtifactPathsFromText(it.Collab.Handoff, emit)
					collectArtifactPathsFromText(it.Collab.Brief, emit)
					for _, upd := range it.Collab.Updates {
						collectArtifactPathsFromText(upd.Text, emit)
					}
				}
			}
			for j := len(msg.ToolCalls) - 1; j >= 0; j-- {
				tc := msg.ToolCalls[j]
				for _, loc := range tc.Locations {
					emit(loc.Path)
				}
				if len(tc.Input) > 0 {
					collectArtifactPathsFromJSON(tc.Input, emit)
				}
				if tc.Output != "" {
					collectArtifactPathsFromText(tc.Output, emit)
				}
			}
			for j := len(msg.WorkLogEntries) - 1; j >= 0; j-- {
				wl := msg.WorkLogEntries[j]
				for _, fp := range wl.FilePaths {
					emit(fp)
				}
				collectArtifactPathsFromText(wl.Title, emit)
				collectArtifactPathsFromText(wl.Summary, emit)
			}
			if msg.Content != "" {
				collectArtifactPathsFromText(msg.Content, emit)
			}
		}
	}

	for _, df := range app.diffFiles {
		emit(df.Path)
	}
	_, _, _, wtPaths := app.markdownLinkContext()
	for _, wp := range wtPaths {
		emit(wp)
	}
	return paths
}

func matchMentionAgainstCandidates(mention string, candidates []string) (string, bool) {
	mentionClean := strings.TrimPrefix(mention, "./")
	if mentionClean == "" {
		return "", false
	}
	isBare := !strings.Contains(mentionClean, "/")

	// Tier 1: exact normalized match (case-insensitive).
	for _, cand := range candidates {
		if strings.EqualFold(strings.TrimPrefix(cand, "./"), mentionClean) {
			return cand, true
		}
	}
	// Tier 2: suffix "/mention" match (preferring newest candidate from recent turns).
	for _, cand := range candidates {
		if hasPathSuffix(cand, mentionClean, true) {
			return cand, true
		}
	}
	// Tier 3: bare filename basename match.
	if isBare {
		for _, cand := range candidates {
			if strings.EqualFold(path.Base(cand), mentionClean) {
				return cand, true
			}
		}
	}
	return "", false
}

func (app *App) normalizeQuestionChipTarget(cand, wtRoot, scopeRoot, projRoot string, isLocal bool) (string, bool) {
	if cand == "" || hasDotDotSegment(cand) {
		return "", false
	}
	if !isSlashAbsPath(cand) {
		return strings.TrimPrefix(cand, "./"), true
	}
	for _, root := range []string{wtRoot, scopeRoot, projRoot} {
		if root == "" {
			continue
		}
		if rel, ok := stripWorkspaceRootPrefix(cand, root); ok && !hasDotDotSegment(rel) {
			return strings.TrimPrefix(rel, "./"), true
		}
	}
	if protocol.IsAgentArtifactSubpath(cand) {
		return cand, true
	}
	if isLocal {
		for _, root := range []string{wtRoot, scopeRoot, projRoot} {
			if _, disp, _, err := office.ResolveReadablePreviewPath(root, cand, true); err == nil && disp != "" {
				return disp, true
			}
		}
	}
	return "", false
}

func (app *App) resolveQuestionArtifactChips(th *threadItem, req *protocol.ApprovalRequest, curQ *protocol.QuestionPrompt) []questionArtifactChip {
	if req == nil {
		return nil
	}
	var combined strings.Builder
	if msg := strings.TrimSpace(req.Message); msg != "" {
		combined.WriteString(msg)
		combined.WriteByte('\n')
	}
	if curQ != nil {
		if q := strings.TrimSpace(curQ.Question); q != "" {
			combined.WriteString(q)
		}
	}
	mentions := extractQuestionMentionedArtifacts(combined.String())
	if len(mentions) == 0 {
		return nil
	}

	_, _, _, scopeRoot, isLocal := app.resolveWorkspaceScope()
	wtRoot, projRoot, _, _ := app.markdownLinkContext()
	if wtRoot == "" {
		wtRoot = scopeRoot
	}
	recentCandidates := app.collectRecentThreadArtifactPaths(th)

	var chips []questionArtifactChip
	seenResolved := make(map[string]bool, len(mentions))

	addChip := func(resolved string) {
		resolved = strings.TrimSpace(resolved)
		if resolved == "" {
			return
		}
		key := strings.ToLower(desktopImageRefDedupKey(resolved))
		if seenResolved[key] {
			return
		}
		seenResolved[key] = true
		chips = append(chips, questionArtifactChip{
			DisplayName:  path.Base(strings.ReplaceAll(resolved, `\`, "/")),
			ResolvedPath: resolved,
			Category:     protocol.ClassifyArtifactCategory(resolved),
		})
	}

	for _, mention := range mentions {
		if len(chips) >= questionArtifactChipLimit {
			break
		}
		if matched, ok := matchMentionAgainstCandidates(mention, recentCandidates); ok {
			if target, ok := app.normalizeQuestionChipTarget(matched, wtRoot, scopeRoot, projRoot, isLocal); ok {
				addChip(target)
				continue
			}
		}
		if parsed, ok := app.parseMarkdownFileLinkForActiveContext(mention); ok &&
			(parsed.MatchedDiffIdx >= 0 || parsed.MatchedWorktreePath != "") {
			target := parsed.RelativePath
			if target == "" {
				target = parsed.DecodedPath
			}
			if normTarget, ok := app.normalizeQuestionChipTarget(target, wtRoot, scopeRoot, projRoot, isLocal); ok {
				addChip(normTarget)
				continue
			}
		}
		if isLocal {
			for _, root := range []string{wtRoot, scopeRoot, projRoot} {
				if root == "" && !protocol.IsAgentArtifactSubpath(mention) {
					continue
				}
				absPath, disp, _, err := office.ResolveReadablePreviewPath(root, mention, true)
				if err == nil {
					if fi, sErr := os.Stat(absPath); sErr == nil && !fi.IsDir() {
						addChip(disp)
						break
					}
				}
			}
		}
	}

	return chips
}
