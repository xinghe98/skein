package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func buildHandoffDraft(
	th *threadItem,
	goal string,
	diffFiles []protocol.DiffFileStat,
	planSteps []protocol.PlanStep,
) string {
	var b strings.Builder
	trimmedGoal := strings.TrimSpace(goal)
	if trimmedGoal != "" {
		b.WriteString("## Goal\n")
		b.WriteString(trimmedGoal)
		b.WriteString("\n\n")
	}

	if th != nil {
		b.WriteString("## Source Context\n")
		fmt.Fprintf(&b, "- Thread: %s\n", th.Title)
		if th.ProjectName != "" {
			fmt.Fprintf(&b, "- Project: %s\n", th.ProjectName)
		}
		if branch := th.SourceBranch(); branch != "" {
			fmt.Fprintf(&b, "- Branch: %s\n", branch)
		}
		if th.WorktreePath != "" {
			fmt.Fprintf(&b, "- Worktree: %s\n", th.WorktreePath)
		}
		b.WriteString("\n")
	}

	if ordered := OrderDiffFiles(diffFiles, DiffOrderSmart); len(ordered) > 0 {
		b.WriteString("## Touched Files\n")
		limit := min(len(ordered), 8)
		for _, item := range ordered[:limit] {
			fmt.Fprintf(&b, "- `%s` (+%d -%d)\n", item.Stat.Path, item.Stat.Additions, item.Stat.Deletions)
		}
		if len(ordered) > limit {
			fmt.Fprintf(&b, "- (+%d more files)\n", len(ordered)-limit)
		}
		b.WriteString("\n")
	}

	var remaining []protocol.PlanStep
	for _, st := range planSteps {
		if st.Status != "done" && st.Status != "skipped" {
			remaining = append(remaining, st)
		}
	}
	if len(remaining) > 0 {
		b.WriteString("## Remaining Plan Items\n")
		for _, st := range remaining {
			fmt.Fprintf(&b, "- [%s] %s\n", st.Status, st.Title)
		}
		b.WriteString("\n")
	}

	if th != nil {
		for i := len(th.Messages) - 1; i >= 0; i-- {
			msg := th.Messages[i]
			if msg.Role == protocol.RoleAssistant && strings.TrimSpace(msg.Content) != "" {
				snippet := truncateRunes(strings.TrimSpace(msg.Content), 240)
				if len([]rune(strings.TrimSpace(msg.Content))) > 240 {
					snippet += "…"
				}
				b.WriteString("## Latest Summary\n")
				b.WriteString(snippet)
				b.WriteString("\n")
				break
			}
		}
	}

	return strings.TrimSpace(b.String())
}

func (app *App) openHandoffModal() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	app.dismissAllTransientOverlays(true)
	app.handoffModalOpen = true
	app.handoffGoalDraft = ""
	app.handoffPromptDirty = false
	app.handoffModalErr = ""
	app.handoffInFlight = false
	app.handoffPromptDraft = buildHandoffDraft(th, "", app.diffFiles, app.planSteps)
	app.handoffFocusPending = true
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) closeHandoffModal() {
	if !app.handoffModalOpen {
		return
	}
	app.handoffModalOpen = false
	app.handoffModalErr = ""
	app.handoffInFlight = false
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) submitHandoffModal() {
	if app.handoffInFlight {
		return
	}
	th := app.activeThread()
	if th == nil {
		app.closeHandoffModal()
		return
	}
	goal := strings.TrimSpace(app.handoffGoalDraft)
	prompt := strings.TrimSpace(app.handoffPromptDraft)
	if prompt == "" {
		prompt = buildHandoffDraft(th, goal, app.diffFiles, app.planSteps)
	}
	if prompt == "" {
		return
	}
	title := goal
	if title == "" {
		title = th.Title + " → " + app.msgs().ComposerHandoff()
	}

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.handoffModalErr = app.msgs().RemoteHostDisconnectedErr()
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		params := protocol.SessionHandoffParams{
			SessionID:     th.ID,
			Goal:          goal,
			SummaryPrompt: prompt,
			Title:         title,
			WorktreeID:    th.WorktreeID,
		}
		app.handoffInFlight = true
		app.handoffModalErr = ""
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			res, err := app.pool.HandoffSession(ctx, hostID, params)
			app.poolMu.Lock()
			app.pendingHandoffDone = true
			if err != nil {
				app.pendingHandoffErr = app.localizeRPCError(err)
			} else {
				app.pendingHandoffErr = ""
				if res.Session.ID != "" {
					app.pendingActiveThreadID = res.Session.ID
				}
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	// Offline / smoke mode: create a linked child thread with opening handoff prompt.
	var srcCtx *protocol.SessionSourceContext
	if th.SourceContext != nil {
		cp := *th.SourceContext
		srcCtx = &cp
	} else {
		srcCtx = &protocol.SessionSourceContext{
			WorktreePath: th.WorktreePath,
			Branch:       th.SourceBranch(),
		}
	}
	app.nextMsgID++
	childID := fmt.Sprintf("sess-handoff-%d", app.nextMsgID)
	app.nextMsgID++
	openMsgID := app.nextMsgID
	child := &threadItem{
		ID:            childID,
		ProjectID:     th.ProjectID,
		ProjectName:   th.ProjectName,
		HostID:        th.HostID,
		HostCapsule:   th.HostCapsule,
		WorktreeID:    th.WorktreeID,
		WorktreeName:  th.WorktreeName,
		WorktreePath:  th.WorktreePath,
		BranchName:    th.SourceBranch(),
		Title:         title,
		Age:           "now",
		Harness:       th.Harness,
		ModelLabel:    th.ModelLabel,
		AccessMode:    th.AccessMode,
		Status:        protocol.SessionIdle,
		Capabilities:  th.Capabilities,
		SourceContext: srcCtx,
		Messages: []*timelineMessage{
			{
				ID:      openMsgID,
				MsgKey:  fmt.Sprintf("%s-open-%d", childID, openMsgID),
				Role:    protocol.RoleUser,
				Content: prompt,
				Done:    true,
			},
		},
	}
	for _, pg := range app.projects {
		if pg.ID == th.ProjectID {
			pg.Threads = append([]*threadItem{child}, pg.Threads...)
			break
		}
	}
	app.awaitingHandoffThreadID = ""
	app.awaitingHandoffUntil = time.Time{}
	app.activeThreadID = child.ID
	app.rebuildFlatThreads()
	app.selectActiveThread(child)
	app.closeHandoffModal()
}

func (app *App) renderHandoffModal(c *ui.Context, spec ThemeSpec) {
	if !app.handoffModalOpen || app.securityAlert != nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	th := app.activeThread()
	busy := app.handoffInFlight
	_, winH := c.Size()
	compact := winH > 0 && winH < 660

	scrimPad := Space5
	panelInset := Space4
	promptMinLines, promptMaxLines := 6, 12
	if compact {
		scrimPad = Space3
		panelInset = Space3
		promptMinLines, promptMaxLines = 4, 7
	}
	promptBoxInset := Space1
	promptBoxRadius := RadiusLG
	promptInnerRadius := NestedRadius(promptBoxRadius, promptBoxInset)

	ui.Overlay(c, func() {
		scrim := ui.Box(c.Key("handoff-modal-scrim")).
			Absolute().
			Left(0).Top(0).Right(0).Bottom(0).
			Center().
			Modal().
			Background(spec.Tokens.BackdropScrim).
			Padding(EvenInset(scrimPad)).
			OnClick(func() {})
		if scrim.OverlayShortcut(0, ui.KeyEscape) && !busy {
			app.closeHandoffModal()
		}
		scrim.Children(func() {
			ui.Column(c.Key("handoff-modal-panel")).
				Role(ui.RoleDialog).
				Label(m.HandoffModalTitle()).
				Width(620).
				MaxWidthPercent(92).
				MaxHeightPercent(88).
				Clip().
				Padding(EvenInset(panelInset)).
				Gap(Space3).
				Background(spec.ComposerBg).
				Border(1, spec.Tokens.HairlineBorder).
				Radius(RadiusComposer).
				Shadow(0, 14, 36, 0, spec.Tokens.ModalShadow).
				OnClick(func() {}).
				Children(func() {
					// Fixed Header
					ui.Row(c.Key("handoff-modal-header")).
						FillWidth().
						Shrink(0).
						AlignItems(ui.Start).
						Gap(Space3).
						Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
								ui.Text(c, m.HandoffModalTitle()).
									FontSize(16).
									Bold().
									TextColor(t.Text)
								ui.Text(c, m.HandoffModalSubtitle()).
									FontSize(12).
									TextColor(t.TextMuted)
							})
							closeBtn := ui.Button(c.Key("btn-handoff-close"), "✕").
								Role(ui.RoleButton).
								Label(m.CommonClose()).
								MinWidth(32).
								MinHeight(32).
								Disabled(busy).
								Radius(RadiusMD).
								TextColor(t.TextMuted).
								Padding(Space1, Space2)
							if closeBtn.Hovered() {
								closeBtn.Background(t.SurfaceHover).TextColor(t.Text)
							}
							if closeBtn.Clicked() && !busy {
								app.closeHandoffModal()
							}
						})

					// Scrollable Body
					ui.Scroll(c.Key("handoff-modal-body")).
						Grow(1).
						FillWidth().
						Children(func() {
							ui.Column(c).FillWidth().Gap(Space3).Children(func() {
								// Input 1: Next Thread Goal
								ui.Column(c).FillWidth().Gap(SpaceTight).Children(func() {
									ui.Text(c, m.HandoffGoalLabel()).
										FontSize(12).
										Bold().
										TextColor(t.TextMuted)
									goalInput := ui.TextInput(c.Key("handoff-goal-input"), &app.handoffGoalDraft).
										Bind(&app.handoffGoalHandle).
										Placeholder(m.HandoffGoalPlaceholder()).
										Label(m.HandoffGoalLabel()).
										FillWidth().
										Radius(RadiusMD).
										OnTextKey(func(k ui.TextKey) bool {
											if k.Key == ui.KeyEscape && k.Mods == 0 {
												if !busy {
													app.closeHandoffModal()
												}
												return true
											}
											if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 && k.Mods&(ui.Shift|ui.Alt) == 0 {
												if !busy {
													app.handoffGoalDraft = k.Text()
													if !app.handoffPromptDirty {
														app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
													}
													if strings.TrimSpace(app.handoffPromptDraft) != "" {
														app.submitHandoffModal()
													}
												}
												return true
											}
											return false
										})
									if app.handoffFocusPending {
										app.handoffFocusPending = false
										app.handoffGoalHandle.Focus(c)
									}
									if goalInput.Changed() && !app.handoffPromptDirty {
										app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
									}
								})

								// Input 2: Editable Handoff Prompt + Refresh Draft
								ui.Column(c).FillWidth().Gap(SpaceTight).Children(func() {
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(Space2).Children(func() {
										ui.Text(c, m.HandoffDraftLabel()).
											FontSize(12).
											Bold().
											TextColor(t.TextMuted).
											Grow(1)
										if ui.Button(c.Key("btn-handoff-refresh"), m.HandoffRegenerateBtn()).
											KeepFocus().
											Disabled(busy).
											Radius(RadiusMD).
											Padding(SpaceHair+1, SpaceSnug).
											Clicked() && !busy {
											app.handoffPromptDirty = false
											app.handoffPromptDraft = buildHandoffDraft(th, app.handoffGoalDraft, app.diffFiles, app.planSteps)
										}
									})
									ui.Box(c).
										FillWidth().
										Padding(EvenInset(promptBoxInset)).
										Background(spec.Tokens.CardBg).
										Border(1, spec.Tokens.HairlineBorder).
										Radius(promptBoxRadius).
										Children(func() {
											promptArea := ui.TextAreaBase(c.Key("handoff-prompt-input"), &app.handoffPromptDraft).
												Bind(&app.handoffPromptHandle).
												Label(m.HandoffDraftLabel()).
												Lines(promptMinLines, promptMaxLines).
												FillWidth().
												Padding(EvenInset(Space1)).
												Radius(promptInnerRadius).
												OnTextKey(func(k ui.TextKey) bool {
													if k.Key == ui.KeyEscape && k.Mods == 0 {
														if !busy {
															app.closeHandoffModal()
														}
														return true
													}
													if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 && k.Mods&(ui.Shift|ui.Alt) == 0 {
														if !busy {
															app.handoffPromptDraft = k.Text()
															if strings.TrimSpace(app.handoffPromptDraft) != "" {
																app.submitHandoffModal()
															}
														}
														return true
													}
													return false
												})
											if promptArea.Changed() {
												app.handoffPromptDirty = true
											}
										})
								})

								if app.handoffModalErr != "" {
									ui.Row(c.Key("handoff-modal-error")).
										Role(ui.RoleAlert).
										FillWidth().
										Padding(Space2, SpaceSnug).
										Gap(Space2).
										AlignItems(ui.Center).
										Background(spec.Tokens.StatusFailed.Alpha(0.10)).
										Border(1, spec.Tokens.StatusFailed.Alpha(0.60)).
										Radius(RadiusLG).
										Children(func() {
											ui.Text(c, "⚠ "+app.handoffModalErr).
												FontSize(12).
												TextColor(spec.Tokens.StatusFailed).
												Grow(1).
												MinWidth(0)
										})
								}
							})
						})

					// Fixed Footer Actions
					ui.Row(c.Key("handoff-modal-footer")).
						FillWidth().
						Shrink(0).
						Gap(Space2).
						Justify(ui.End).
						AlignItems(ui.Center).
						Children(func() {
							if ui.Button(c.Key("btn-handoff-cancel"), m.HandoffCancelBtn()).
								Disabled(busy).
								Radius(RadiusMD).
								Padding(SpaceTight, Space4).
								Clicked() && !busy {
								app.closeHandoffModal()
							}
							canCreate := strings.TrimSpace(app.handoffPromptDraft) != "" && !busy
							createLbl := m.HandoffCreateBtn()
							if busy {
								createLbl = m.HandoffCreatingBtn()
							}
							if ui.PrimaryButton(c.Key("btn-handoff-create"), createLbl).
								Disabled(!canCreate).
								Radius(RadiusMD).
								Padding(SpaceTight, Space4).
								Clicked() && canCreate {
								app.submitHandoffModal()
							}
						})
				})
		})
	})
}
