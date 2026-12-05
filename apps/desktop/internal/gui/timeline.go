package gui

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderChatHeader(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	th := app.activeThread()
	winW, _ := c.Size()
	centerW := app.estimatedCenterWidth(winW)
	narrowCenter := centerW > 0 && centerW < 520
	compactCenter := centerW > 0 && centerW < 420
	tightCenter := centerW > 0 && centerW < 380

	borderW := float32(1)
	borderCol := spec.Tokens.HairlineBorder
	if !app.insetCards && app.vim.Mode() == vim.ModeNormal && (app.vim.Context() == vim.CtxChat || app.vim.Context() == vim.CtxTimeline) {
		borderW = BorderEmphasisWidth(spec.Dark, true)
		borderCol = spec.Tokens.ActiveBorder
	}
	pillRadius := NestedRadius(RadiusCard, SpaceSnug)
	headerPadH := float32(14)
	headerGap := Space2
	btnPadH := Space2
	if tightCenter {
		headerPadH = Space2
		headerGap = Space1
		btnPadH = SpaceTight
	}

	ui.Row(c.Key("chat-header")).
		Height(44).
		FillWidth().
		Padding(0, headerPadH).
		Gap(headerGap).
		AlignItems(ui.Center).
		Background(spec.HeaderBg).
		BorderWidth(0, 0, borderW, 0).
		BorderColor(borderCol).
		Children(func() {
			if !app.sidebarOpen {
				if ui.Button(c.Key("btn-expand-sidebar"), "◧").
					Label(m.HeaderToggleSidebar()).
					KeepFocus().
					Padding(Space1, btnPadH).
					Clicked() {
					_ = reg.Execute(vim.ActionToggleSidebar, nil)
				}
			}

			if th != nil {
				ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
					if !compactCenter {
						ui.Text(c, th.ProjectName+" /").FontSize(13).SingleLine().TextColor(t.TextMuted)
					}
					titleEl := ui.EditableText(c.Key("thread-title-"+th.ID), &th.Title).
						Bind(&app.titleWrapHandle).
						SingleLine().
						MinWidth(0).
						Grow(1)
					if titleEl.Changed() {
						app.renameActiveSession(th)
					}
					if titleEl.FocusWithin() || app.titleWrapHandle.FocusWithin(c) {
						if !app.titleEditActive {
							app.titleEditActive = true
							app.titleEditOrig = th.Title
							app.vim.SetMode(vim.ModeInsert)
							app.vim.SetContext(vim.CtxChat)
						}
					} else if app.titleEditActive {
						app.titleEditActive = false
						app.renameActiveSession(th)
						if app.vim.Mode() == vim.ModeInsert && !app.composerHandle.Focused(c) {
							app.returnToNormalFocus(vim.CtxChat)
						}
					}
					if !narrowCenter {
						ui.Text(c, "["+th.HostCapsule+"]").
							FontSize(11).
							SingleLine().
							TextColor(t.Accent).
							Background(t.Accent.Alpha(0.14)).
							Padding(SpaceHair, SpaceTight).
							Radius(pillRadius)
					}
					if hs, ok := app.activeHostState(); ok {
						if statusPill, pillCol, clickable := app.hostBannerBadge(spec, hs); statusPill != "" {
							if clickable && app.pool != nil {
								if ui.Button(c.Key("btn-header-reconnect"), statusPill).
									KeepFocus().
									TextColor(pillCol).
									Background(pillCol.Alpha(0.14)).
									Padding(SpaceHair, SpaceTight).
									Radius(pillRadius).
									Clicked() {
									hid := hs.Host.ID
									app.bgWG.Add(1)
									go func() {
										defer app.bgWG.Done()
										ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
										defer cancel()
										if err := app.pool.ConnectHost(ctx, hid); err != nil {
											app.enqueueActionError(err)
										} else {
											app.refreshHostWorkspace(app.bgCtx, hid)
										}
										app.poolDirty.Store(true)
										app.invalidateUI()
									}()
								}
							} else {
								ui.Text(c, statusPill).
									Key("header-sync-pill").
									Role(ui.RoleStatus).
									FontSize(11).
									Bold().
									SingleLine().
									TextColor(pillCol).
									Background(pillCol.Alpha(0.14)).
									Padding(SpaceHair, SpaceTight).
									Radius(pillRadius)
							}
						}
					} else if app.pool != nil && !app.usingLivePool && app.localConnectErr != "" {
						ui.Text(c, m.RemoteOfflineFallback()).
							Key("header-offline-pill").
							Role(ui.RoleStatus).
							FontSize(11).
							SingleLine().
							TextColor(spec.Tokens.StatusApproval).
							Background(spec.Tokens.StatusApproval.Alpha(0.14)).
							Padding(SpaceHair, SpaceTight).
							Radius(pillRadius)
					}
				})
			} else {
				ui.Spacer(c)
			}

			if th != nil && (th.Additions > 0 || th.Deletions > 0 || app.mergeConflict != nil || app.commitPopoverOpen || (th.SourceBranch() != "" && th.SourceBranch() != "main")) {
				commitFull := m.HeaderCommitSummary(th.Additions, th.Deletions)
				commitText := commitFull
				if tightCenter {
					commitText = "±"
				}
				commitBtn := ui.Button(c.Key("btn-commit-summary"), commitText).
					Label(commitFull).
					Tooltip(commitFull).
					KeepFocus().
					Padding(Space1, btnPadH)
				if commitBtn.Clicked() {
					_ = reg.Execute(vim.ActionToggleCommitPopover, nil)
				}
				app.renderCommitPopover(c, spec, commitBtn, th)
			}

			if th != nil {
				editorName := app.EditorDisplayName()
				editorLabel := m.HeaderOpenEditor(editorName)
				if ui.Button(c.Key("btn-open-editor"), editorName).
					Label(editorLabel).
					Tooltip(editorLabel).
					KeepFocus().
					Padding(Space1, btnPadH).
					Clicked() {
					_ = reg.Execute(actionOpenInEditor, nil)
				}

				if ui.Button(c.Key("btn-toggle-terminal"), "⌨").
					Label(m.HeaderToggleTerminal()).
					KeepFocus().
					Padding(Space1, btnPadH).
					Clicked() {
					_ = reg.Execute(vim.ActionToggleTerminal, nil)
				}
				if ui.Button(c.Key("btn-toggle-right"), "◨").
					Label(m.HeaderToggleRightPanel()).
					KeepFocus().
					Padding(Space1, btnPadH).
					Clicked() {
					_ = reg.Execute(vim.ActionToggleRightPanel, nil)
				}
			}
		})
}

func (app *App) renderCommitPopover(c *ui.Context, spec ThemeSpec, anchor ui.Element, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	if !app.commitPopoverOpen {
		return
	}
	pop := ui.Popover(c, anchor, &app.commitPopoverOpen, func() {
		ui.Column(c.Key("commit-popover")).
			Width(360).
			Padding(Space3, 14).
			Gap(SpaceSnug).
			Background(spec.ComposerBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusCard).
			Shadow(0, 10, 26, 0, spec.Tokens.ModalShadow).
			Children(func() {
				ui.Text(c, m.CommitPopoverTitle(th.SourceBranch())).FontSize(13).Bold()

				ui.Row(c.Key("commit-strategy-group")).Role(ui.RoleRadioGroup).FillWidth().Gap(6).Children(func() {
					squashBtn := ui.Button(c.Key("btn-strategy-squash"), m.CommitStrategySquash()).
						Role(ui.RoleRadio).
						Checked(app.commitStrategy == "squash").
						Disabled(app.mergeInFlight).
						KeepFocus().
						Padding(4, 8).
						Grow(1)
					if app.commitStrategy == "squash" {
						squashBtn.Background(t.SurfaceHover).Border(1, t.Accent)
					}
					if squashBtn.Clicked() && !app.mergeInFlight {
						app.commitStrategy = "squash"
					}

					rebaseBtn := ui.Button(c.Key("btn-strategy-rebase"), m.CommitStrategyRebaseFF()).
						Role(ui.RoleRadio).
						Checked(app.commitStrategy == "rebase_ff").
						Disabled(app.mergeInFlight).
						KeepFocus().
						Padding(4, 8).
						Grow(1)
					if app.commitStrategy == "rebase_ff" {
						rebaseBtn.Background(t.SurfaceHover).Border(1, t.Accent)
					}
					if rebaseBtn.Clicked() && !app.mergeInFlight {
						app.commitStrategy = "rebase_ff"
						app.commitInputWasFocused = false
						if app.vim.Mode() == vim.ModeInsert {
							app.returnToNormalFocus(vim.CtxChat)
						}
					}
				})

				var validationErr string
				if app.commitStrategy == "squash" {
					msgInput := ui.TextInput(c.Key("commit-msg-input"), &app.commitMsgDraft).
						Bind(&app.commitInputHandle).
						Placeholder(m.CommitMessagePlaceholder()).
						Label(m.CommitMessagePlaceholder()).
						FillWidth().
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								app.commitPopoverOpen = false
								app.returnToNormalFocus(vim.CtxChat)
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								app.commitMsgDraft = k.Text()
								app.applyLinearMerge()
								return true
							}
							return false
						})
					commitFocused := app.commitInputHandle.Focused(c)
					if msgInput.PressedInside() || (commitFocused && !app.commitInputWasFocused) {
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxOverlay)
					}
					app.commitInputWasFocused = commitFocused
					trimmed := strings.TrimSpace(app.commitMsgDraft)
					if trimmed == "" {
						validationErr = m.CommitValidationEmpty()
					} else if strings.HasPrefix(strings.ToLower(trimmed), "merge branch") {
						validationErr = m.CommitValidationBareMerge()
					}
				}

				if validationErr != "" {
					ui.Text(c, validationErr).Role(ui.RoleAlert).FontSize(11).TextColor(spec.BadgeDeletion)
				}
				if app.mergeErrText != "" {
					ui.Text(c, app.mergeErrText).Role(ui.RoleAlert).FontSize(11).TextColor(spec.BadgeDeletion)
				}

				if mc := app.mergeConflict; mc != nil {
					ui.Column(c.Key("merge-conflict-card")).
						Role(ui.RoleAlert).
						FillWidth().
						Padding(8, 10).
						Gap(6).
						Background(spec.BadgeDeletion.Alpha(0.10)).
						Border(1, spec.BadgeDeletion.Alpha(0.65)).
						Radius(8).
						Children(func() {
							ui.Text(c, "⚠ "+m.MergeConflictTitle(mc.Branch)).
								FontSize(12).
								Bold().
								TextColor(spec.BadgeDeletion)
							if len(mc.ConflictedFiles) > 0 {
								ui.Text(c, m.MergeConflictFilesLabel()).FontSize(11).TextColor(t.TextMuted)
								for _, cf := range mc.ConflictedFiles {
									ui.Text(c, "• "+cf).FontSize(11).TextColor(t.Text)
								}
							}
							ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
								if ui.PrimaryButton(c.Key("btn-conflict-ask-agent"), m.MergeConflictAskAgent()).
									Padding(4, 10).
									Clicked() {
									app.askAgentToResolveConflict(mc)
								}
								if ui.Button(c.Key("btn-conflict-editor"), m.MergeConflictOpenEditor(app.EditorDisplayName())).
									Padding(4, 10).
									Clicked() {
									target := ""
									if len(mc.ConflictedFiles) > 0 {
										target = mc.ConflictedFiles[0]
									}
									_ = app.OpenInEditor(target, 1)
								}
							})
						})
				}

				ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c.Key("btn-commit-cancel"), m.CommitActionCancel()).
						Disabled(app.mergeInFlight).
						Padding(4, 10).
						Clicked() && !app.mergeInFlight {
						app.mergeConflict = nil
						app.mergeErrText = ""
						app.commitPopoverOpen = false
						app.returnToNormalFocus(vim.CtxChat)
					}
					confirmLbl := m.CommitActionConfirm()
					if app.mergeInFlight {
						confirmLbl = m.CommitMerging()
					}
					if ui.PrimaryButton(c.Key("btn-commit-confirm"), confirmLbl).
						Disabled(validationErr != "" || app.mergeInFlight).
						Padding(4, 12).
						Clicked() && !app.mergeInFlight {
						app.applyLinearMerge()
					}
				})
			})
	})
	if pop.Dismissed() && app.vim.Mode() != vim.ModeNormal {
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func (msg *timelineMessage) toolFoldKey() string {
	if msg == nil {
		return ""
	}
	if msg.MsgKey != "" {
		return msg.MsgKey
	}
	return fmt.Sprintf("msg-%d", msg.ID)
}

func (app *App) isToolsExpanded(msg *timelineMessage) bool {
	if msg == nil || app.toolsExpanded == nil {
		return false
	}
	return app.toolsExpanded[msg.toolFoldKey()]
}

func (app *App) hasToolsExplicitToggle(msg *timelineMessage) bool {
	if msg == nil || app.toolsExpanded == nil {
		return false
	}
	_, ok := app.toolsExpanded[msg.toolFoldKey()]
	return ok
}

func isToolCallActive(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "in_progress", "pending":
		return true
	default:
		return false
	}
}

func planStepGlyphAndColor(spec ThemeSpec, status string, threadRunning bool) (string, ui.Color) {
	switch status {
	case "done":
		return "✓", spec.Tokens.StatusDone
	case "in_progress":
		if threadRunning {
			return "●", spec.Tokens.StatusWorking
		}
		return "◎", spec.Tokens.StatusMuted
	case "failed":
		return "✕", spec.Tokens.StatusFailed
	case "skipped":
		return "⊘", spec.Tokens.StatusMuted
	default:
		return "○", spec.Tokens.StatusMuted
	}
}

func (app *App) renderChatPane(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	th := app.activeThread()

	ui.Column(c.Key("chat-pane")).Fill().Children(func() {
		// Centered MessagesTimeline with optional Left-Edge Turn Minimap Rail
		var msgs []*timelineMessage
		if th != nil {
			msgs = th.Messages
		}
		app.timelineList.Key = func(i int) any { return msgs[i].ID }
		app.timelineList.FollowEnd = true
		app.timelineList.FollowAnimation = &ui.Smooth

		ui.Row(c).Grow(1).FillWidth().Children(func() {
			if len(msgs) > 1 {
				railGap := Space1
				baseTickH := float32(8)
				asstTickH := float32(10)
				curTickH := float32(14)
				if len(msgs) > 60 {
					railGap = 1
					baseTickH = 3
					asstTickH = 4
					curTickH = 6
				} else if len(msgs) > 24 {
					railGap = SpaceHair
					baseTickH = 4
					asstTickH = 6
					curTickH = 8
				}
				ui.Column(c.Key("timeline-turn-rail")).
					Width(14).
					FillHeight().
					Clip().
					Padding(Space4, SpaceHair).
					Gap(railGap).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Children(func() {
						activeMsgIdx := app.focusedMsgIdx
						if activeMsgIdx < 0 || activeMsgIdx >= len(msgs) {
							activeMsgIdx = len(msgs) - 1
						}
						for i, msg := range msgs {
							i, msg := i, msg
							isCurrent := i == activeMsgIdx
							tickW := float32(3)
							tickH := baseTickH
							tickCol := spec.Tokens.HairlineBorder
							if msg.Role == protocol.RoleAssistant {
								tickH = asstTickH
								if msg.Done {
									tickCol = spec.Tokens.StatusDone.Alpha(0.75)
								} else {
									tickCol = spec.Tokens.StatusWorking
								}
							}
							if isCurrent {
								tickW = 4
								tickH = curTickH
								tickCol = t.Accent
							}
							lbl := m.TimelineTurnRailLabel(i+1, len(msgs))
							tick := ui.Box(c.Key(fmt.Sprintf("turn-rail-tick-%d", i))).
								Role(ui.RoleButton).
								Label(lbl).
								Tooltip(lbl).
								Focusable().
								TabStop(false).
								Size(tickW, tickH).
								Radius(RadiusPill).
								Background(tickCol).
								Cursor(ui.CursorPointer)
							if tick.Clicked() {
								app.focusedMsgIdx = i
								app.timelineList.ScrollIntoView(i)
								app.returnToNormalFocus(vim.CtxTimeline)
							}
						}
					})
			}

			listEl := ui.List(c.Key("messages-timeline"), &app.timelineList, len(msgs), func(i int) {
				app.renderTimelineMessage(c, spec, th, i, msgs[i])
			}).Role(ui.RoleLog).Grow(1).FillHeight().Padding(18, 24).Gap(Space4).Children(func() {
				if len(msgs) == 0 {
					ui.Text(c, m.TimelineEmptyHint(app.vim.InsertHintKey())).
						TextColor(t.TextMuted).
						Margin(ui.Auto)
				}
			})
			if listEl.PressedInside() && (app.vim.Mode() == vim.ModeTerminal || app.vim.Mode() == vim.ModePicker || app.vim.Mode() == vim.ModeDiffNote || app.vim.Mode() == vim.ModeCommand || (app.vim.Mode() == vim.ModeInsert && app.vim.Context() == vim.CtxOverlay)) {
				app.commandOpen = false
				app.commandWasFocused = false
				app.returnToNormalFocus(vim.CtxTimeline)
			}
		})

		// Centered floating Composer dock with telescoping step-narrower trays above
		const composerMaxW float32 = 780
		ui.Row(c).FillWidth().Padding(0, 20, SpaceSnug, 20).Justify(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MaxWidth(composerMaxW).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
				if len(app.planSteps) > 0 {
					app.renderPlanTray(c, spec, th, ControlTrayWidth(composerMaxW, 2))
				}
				if th != nil && len(th.QueuedTurns) > 0 {
					app.renderQueueTray(c, spec, th, ControlTrayWidth(composerMaxW, 1))
				}
				if th != nil && th.LastError != nil {
					app.renderSessionErrorCard(c, spec, th, ControlTrayWidth(composerMaxW, 1))
				}
				if th != nil && th.PendingApproval != nil {
					app.renderApprovalBanner(c, spec, th, th.PendingApproval, ControlTrayWidth(composerMaxW, 1))
				}
				app.renderFloatingComposer(c, spec, th)
				app.renderBranchToolbar(c, spec, th)
			})
		})
	})
}

func (app *App) renderTimelineMessage(c *ui.Context, spec ThemeSpec, th *threadItem, msgIdx int, msg *timelineMessage) {
	t := c.Theme()
	m := app.msgs()

	isFocusedCard := app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxTimeline && msgIdx == app.focusedMsgIdx
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		col := ui.Column(c).Grow(1).MaxWidth(760).Gap(8)
		if isFocusedCard {
			col.Padding(0, 0, 0, 8).BorderWidth(0, 0, 0, 2).BorderColor(t.Accent)
		}
		col.Children(func() {
			if msg.Role == protocol.RoleUser {
				ui.Row(c).FillWidth().Children(func() {
					ui.Spacer(c)
					bubbleBorder := t.Border
					if msg.DeliveryFailed {
						bubbleBorder = spec.BadgeDeletion
					}
					ui.Column(c).
						MaxWidth(560).
						Padding(10, 14).
						Gap(6).
						Radius(14).
						Background(t.Surface).
						Border(1, bubbleBorder).
						Children(func() {
							if msg.Steered {
								ui.Text(c, m.ComposerSteeredBadge()).
									FontSize(10).
									Bold().
									TextColor(t.Accent)
							}
							if len(msg.Attachments) > 0 {
								ui.Row(c).Gap(6).Wrap().Children(func() {
									for _, att := range msg.Attachments {
										ui.Text(c, att).
											FontSize(11).
											TextColor(t.Accent).
											Background(t.Accent.Alpha(0.14)).
											Padding(2, 6).
											Radius(4)
									}
								})
							}
							if !app.renderFlashHighlightedRich(c, spec, fmt.Sprintf("msg:%d", msgIdx), msg.Content, t.Text) {
								ui.Text(c, msg.Content).Selectable()
							}
							if msg.IsOptimistic {
								if msg.DeliveryFailed {
									ui.Row(c).Role(ui.RoleAlert).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
										if ui.Button(c.Key("btn-retry-"+msg.ClientMsgID), m.OptimisticDeliveryFailed()).
											KeepFocus().
											TextColor(spec.BadgeDeletion).
											Padding(2, 8).
											Clicked() {
											app.retryOptimisticMessage(msg.ClientMsgID)
										}
										if ui.Button(c.Key("btn-dismiss-"+msg.ClientMsgID), m.OptimisticDismiss()).
											KeepFocus().
											Padding(2, 8).
											Clicked() {
											app.dismissOptimisticMessage(msg.ClientMsgID)
										}
									})
								} else {
									ui.Text(c, m.OptimisticPending()).Role(ui.RoleStatus).FontSize(11).TextColor(t.TextMuted)
								}
							}
						})
				})
				return
			}

			// Assistant: Thought + WorkLog + ToolCalls + Streaming Markdown + Files Changed Chip
			if msg.ThoughtSec != "" {
				thoughtRow := ui.Row(c.Key(fmt.Sprintf("thought-row-%d", msg.ID))).
					Role(ui.RoleButton).
					Expanded(msg.ThoughtOpen).
					Label(m.TimelineThought(msg.ThoughtSec)).
					Focusable().
					KeepFocus().
					TabStop(false).
					Gap(6).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer)
				if thoughtRow.Clicked() && msg.ThoughtText != "" {
					msg.ThoughtOpen = !msg.ThoughtOpen
					if msg.MsgKey != "" {
						app.thoughtExpanded[msg.MsgKey] = msg.ThoughtOpen
					}
				}
				thoughtRow.Children(func() {
					arrow := "▸"
					if msg.ThoughtOpen {
						arrow = "▾"
					}
					ui.Text(c, arrow+" "+m.TimelineThought(msg.ThoughtSec)).
						FontSize(12).
						TextColor(t.TextMuted)
				})
				if msg.ThoughtOpen && msg.ThoughtText != "" {
					ui.Text(c, msg.ThoughtText).
						FontSize(12).
						TextColor(t.TextMuted).
						Padding(6, 10).
						BorderWidth(0, 0, 0, 2).
						BorderColor(t.Border)
				}
			}

			// Folded Tools / WorkLog Summary + Zeron Subagent Chips (Less Noise default)
			hasChildItems := len(msg.WorkLogEntries) > 0 || len(msg.ToolCalls) > 0
			if msg.WorkLogFiles != "" || hasChildItems {
				expanded := app.isToolsExpanded(msg)
				toolCount := len(msg.ToolCalls) + len(msg.WorkLogEntries)
				summaryText := ""
				if msg.WorkLogFiles != "" {
					summaryText = m.TimelineEditedSummary(msg.WorkLogFiles, msg.WorkLogAdd, msg.WorkLogDel)
					if toolCount > 0 {
						summaryText = fmt.Sprintf("%s · %s", summaryText, m.TimelineWorkSummary(toolCount))
					}
				} else {
					summaryText = m.TimelineWorkSummary(toolCount)
				}
				arrow := "▸"
				if expanded {
					arrow = "▾"
				}
				worklogRow := ui.Row(c.Key(fmt.Sprintf("worklog-row-%d", msg.ID))).
					Role(ui.RoleButton).
					Expanded(expanded).
					Label(summaryText).
					Focusable().
					KeepFocus().
					TabStop(false).
					Gap(Space2).
					AlignItems(ui.Center).
					Padding(Space1+1, SpaceSnug).
					Radius(NestedRadius(RadiusCard, Space2)).
					Background(spec.Tokens.TrayBg).
					Border(1, spec.Tokens.HairlineBorder).
					Cursor(ui.CursorPointer)
				if worklogRow.Clicked() {
					if hasChildItems {
						key := msg.toolFoldKey()
						app.toolsExpanded[key] = !expanded
					} else {
						app.rightPanelOpen = true
						app.rightTab = rightTabDiff
					}
				}
				worklogRow.Children(func() {
					ui.Text(c, arrow+" "+summaryText).
						FontSize(12).
						TextColor(t.TextMuted)
				})

				// Always surface Zeron-style subagent chips cleanly even when tool details are folded
				var subagents []protocol.WorkLogPayload
				for _, wl := range msg.WorkLogEntries {
					if strings.EqualFold(wl.Kind, "subagent") {
						subagents = append(subagents, wl)
					}
				}
				if len(subagents) > 0 && !expanded {
					ui.Row(c).FillWidth().Gap(SpaceTight).Wrap().Children(func() {
						for si, sa := range subagents {
							ui.Row(c.Key(fmt.Sprintf("subagent-chip-%d-%d", msg.ID, si))).
								Padding(SpaceHair+1, Space2).
								Gap(Space1).
								AlignItems(ui.Center).
								Background(spec.Tokens.StatusPlan.Alpha(0.14)).
								Border(1, spec.Tokens.StatusPlan.Alpha(0.35)).
								Radius(RadiusPill).
								Children(func() {
									ui.Text(c, "🤖 "+m.TimelineSubagentBadge()+" · "+sa.Title).
										FontSize(11).
										Bold().
										SingleLine().
										TextColor(spec.Tokens.StatusPlan)
								})
						}
					})
				}

				if expanded {
					if len(msg.WorkLogEntries) > 0 {
						ui.Column(c).FillWidth().Gap(Space1).Children(func() {
							for wi, wl := range msg.WorkLogEntries {
								if strings.EqualFold(wl.Kind, "subagent") {
									ui.Row(c.Key(fmt.Sprintf("wl-item-%d-%d", msg.ID, wi))).
										FillWidth().
										Padding(Space1, Space2).
										Gap(SpaceTight).
										AlignItems(ui.Center).
										Background(spec.Tokens.StatusPlan.Alpha(0.12)).
										Border(1, spec.Tokens.StatusPlan.Alpha(0.30)).
										Radius(NestedRadius(RadiusCard, Space2)).
										Children(func() {
											ui.Text(c, "🤖 "+m.TimelineSubagentBadge()).FontSize(10).Bold().TextColor(spec.Tokens.StatusPlan)
											ui.Text(c, wl.Title).FontSize(11).TextColor(t.Text).Grow(1).SingleLine()
										})
									continue
								}
								fileSummary := ""
								if len(wl.FilePaths) > 0 {
									fileSummary = filepath.Base(wl.FilePaths[0])
								}
								ui.Row(c.Key(fmt.Sprintf("wl-item-%d-%d", msg.ID, wi))).
									FillWidth().
									Padding(3, Space2).
									Gap(SpaceTight).
									Background(spec.Tokens.TrayBg).
									Radius(RadiusSM).
									Children(func() {
										ui.Text(c, "["+wl.Kind+"]").FontSize(10).Bold().TextColor(t.Accent)
										ui.Text(c, wl.Title).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
										if fileSummary != "" {
											ui.Text(c, fileSummary).FontSize(11).TextColor(t.TextMuted)
										}
									})
							}
						})
					}
					if len(msg.ToolCalls) > 0 {
						ui.Column(c).FillWidth().Gap(Space1).Children(func() {
							for ti, tc := range msg.ToolCalls {
								app.renderToolCallCard(c, spec, msg.ID, ti, tc)
							}
						})
					}
				} else if !app.hasToolsExplicitToggle(msg) && len(msg.ToolCalls) > 0 {
					// Keep actively running tool calls visible live while historical/done tools remain folded
					var activeCalls []struct {
						idx int
						tc  client.ToolCallState
					}
					for ti, tc := range msg.ToolCalls {
						if isToolCallActive(tc.Status) {
							activeCalls = append(activeCalls, struct {
								idx int
								tc  client.ToolCallState
							}{ti, tc})
						}
					}
					if len(activeCalls) > 0 {
						ui.Column(c).FillWidth().Gap(Space1).Children(func() {
							for _, item := range activeCalls {
								app.renderToolCallCard(c, spec, msg.ID, item.idx, item.tc)
							}
						})
					}
				}
			}

			if !app.renderFlashHighlightedRich(c, spec, fmt.Sprintf("msg:%d", msgIdx), msg.Content, t.Text) {
				if msg.Done {
					markdown.View(c, msg.Content, &app.mdOpts)
				} else {
					markdown.Stream(c, msg.Content, &app.mdOpts)
				}
			}

			if msg.ShowFilesChip && th != nil {
				if ui.Button(c.Key("chip-files-changed"), "▤ "+m.TimelineFilesChangedChip(len(app.diffFiles), th.Additions, th.Deletions)).
					Padding(5, 10).
					Clicked() {
					app.rightPanelOpen = true
					app.rightTab = rightTabDiff
				}
			}
		})
	})
}

func (app *App) renderToolCallCard(c *ui.Context, spec ThemeSpec, msgID, idx int, tc client.ToolCallState) {
	t := c.Theme()
	m := app.msgs()
	statusLabel := m.ToolCallRunning()
	statusCol := spec.Tokens.StatusWorking
	switch tc.Status {
	case "done", "completed", "ok":
		statusLabel = m.ToolCallDone()
		statusCol = spec.Tokens.StatusDone
	case "failed", "error":
		statusLabel = m.ToolCallFailed()
		statusCol = spec.Tokens.StatusFailed
	}
	locText := ""
	if len(tc.Locations) > 0 {
		loc := tc.Locations[0]
		locText = filepath.Base(loc.Path)
		if loc.StartLine > 0 {
			locText = fmt.Sprintf("%s:L%d", locText, loc.StartLine)
		}
	}
	ui.Row(c.Key(fmt.Sprintf("tc-item-%d-%d", msgID, idx))).
		FillWidth().
		Padding(4, 8).
		Gap(8).
		AlignItems(ui.Center).
		Background(t.Surface).
		Border(1, t.Border).
		Radius(6).
		Children(func() {
			ui.Text(c, statusLabel).
				FontSize(10).
				Bold().
				TextColor(statusCol).
				Background(statusCol.Alpha(0.14)).
				Padding(1, 5).
				Radius(4)
			ui.Text(c, tc.Name).
				FontSize(11).
				Bold().
				TextColor(t.Text).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				Grow(1)
			if locText != "" {
				ui.Text(c, locText).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
			if tc.Additions > 0 || tc.Deletions > 0 {
				ui.Text(c, fmt.Sprintf("+%d -%d", tc.Additions, tc.Deletions)).
					FontSize(10).
					TextColor(spec.BadgeAddition)
			}
		})
}

func (app *App) renderPlanTray(c *ui.Context, spec ThemeSpec, th *threadItem, maxW float32) {
	total := len(app.planSteps)
	if total == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	doneCount := 0
	activeIdx := -1
	firstPending := -1
	for i, st := range app.planSteps {
		switch st.Status {
		case "done":
			doneCount++
		case "in_progress":
			if activeIdx == -1 {
				activeIdx = i
			}
		case "pending":
			if firstPending == -1 {
				firstPending = i
			}
		}
	}
	if activeIdx == -1 {
		if firstPending >= 0 {
			activeIdx = firstPending
		} else {
			activeIdx = total - 1
		}
	}
	allDone := doneCount == total
	threadRunning := app.isThreadRunning(th)

	headline := m.PlanTraySummary(doneCount, total)
	if allDone {
		headline = m.PlanTrayAllDone(total)
	} else if activeIdx >= 0 && activeIdx < total && strings.TrimSpace(app.planSteps[activeIdx].Title) != "" {
		headline = headline + " · " + app.planSteps[activeIdx].Title
	}
	arrow := "▸"
	if app.planTrayExpanded {
		arrow = "▾"
	}

	ui.Column(c.Key("composer-plan-tray")).
		FillWidth().
		MaxWidth(maxW).
		Padding(SpaceTight, Space3).
		Gap(SpaceTight).
		Radius(RadiusXL).
		Background(spec.Tokens.TrayBg).
		Border(1, spec.Tokens.HairlineBorder).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(Space2).Children(func() {
				toggle := ui.Row(c.Key("plan-tray-toggle")).
					Role(ui.RoleButton).
					Expanded(app.planTrayExpanded).
					Label(headline).
					Focusable().
					KeepFocus().
					TabStop(false).
					Grow(1).
					MinWidth(0).
					AlignItems(ui.Center).
					Gap(Space2).
					Cursor(ui.CursorPointer)
				if toggle.Clicked() {
					app.planTrayExpanded = !app.planTrayExpanded
					if !app.planTrayExpanded {
						app.planTrayShowAll = false
					}
				}
				toggle.Children(func() {
					glyph, glyphCol := planStepGlyphAndColor(spec, app.planSteps[activeIdx].Status, threadRunning)
					if allDone {
						glyph = "✓"
						glyphCol = spec.Tokens.StatusDone
					}
					ui.Text(c, glyph).FontSize(11).Bold().TextColor(glyphCol)
					ui.Text(c, headline).
						FontSize(12).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.Text).
						Grow(1)
					ui.Text(c, arrow).FontSize(11).TextColor(t.TextMuted)
				})

				if ui.Button(c.Key("btn-plan-tray-edit"), m.PlanTrayEditBtn()).
					KeepFocus().
					Padding(SpaceHair, Space2).
					Radius(NestedRadius(RadiusXL, SpaceTight)).
					Clicked() {
					app.enterPlanEditMode()
				}
			})

			if app.planTrayExpanded {
				start, end := 0, total
				if total > 6 && !app.planTrayShowAll {
					start = max(0, min(activeIdx-1, total-3))
					end = min(total, start+3)
				}
				ui.Column(c).FillWidth().Gap(Space1).Children(func() {
					if start > 0 {
						if ui.Button(c.Key("plan-tray-earlier"), m.PlanTrayEarlier(start)).
							KeepFocus().
							Padding(SpaceHair, Space2).
							Clicked() {
							app.planTrayShowAll = true
						}
					}
					for i := start; i < end; i++ {
						st := app.planSteps[i]
						glyph, col := planStepGlyphAndColor(spec, st.Status, threadRunning)
						ui.Row(c.Key(fmt.Sprintf("plan-tray-step-%d", i))).
							FillWidth().
							Gap(Space2).
							AlignItems(ui.Center).
							Children(func() {
								ui.Text(c, glyph).FontSize(11).Bold().TextColor(col)
								title := ui.Text(c, st.Title).
									FontSize(12).
									SingleLine().
									TruncateMiddle().
									MinWidth(0).
									Grow(1)
								if st.Status == "skipped" || st.Status == "done" {
									title.TextColor(t.TextMuted)
								}
								if st.Status == "skipped" {
									title.Strikethrough()
								}
							})
					}
					if end < total {
						if ui.Button(c.Key("plan-tray-later"), m.PlanTrayLater(total-end)).
							KeepFocus().
							Padding(SpaceHair, Space2).
							Clicked() {
							app.planTrayShowAll = true
						}
					}
				})
			}
		})
}

func (app *App) renderQueueTray(c *ui.Context, spec ThemeSpec, th *threadItem, maxW float32) {
	if th == nil || len(th.QueuedTurns) == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	syncing := app.isActiveHostSyncing()
	steerBlocked := app.isSteerBlocked(th)

	ui.Column(c.Key("composer-queue-tray")).
		FillWidth().
		MaxWidth(maxW).
		Padding(EvenInset(Space2)).
		Gap(SpaceTight).
		Radius(RadiusXL).
		Background(spec.Tokens.TrayBg).
		Border(1, spec.Tokens.HairlineBorder).
		Children(func() {
			ui.Text(c, m.QueueTrayTitle(len(th.QueuedTurns))).
				FontSize(11).
				Bold().
				TextColor(t.TextMuted)
			for _, q := range th.QueuedTurns {
				q := q
				ui.Row(c.Key("queue-item-"+q.QueueID)).
					FillWidth().
					Padding(Space1, Space2).
					Gap(Space2).
					AlignItems(ui.Center).
					Background(spec.Tokens.CardBg).
					Border(1, spec.Tokens.HairlineBorder).
					Radius(NestedRadius(RadiusXL, Space2)).
					Children(func() {
						ui.Text(c, q.Prompt).
							FontSize(12).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.Text).
							Grow(1)
						steerBtn := ui.Button(c.Key("btn-queue-steer-"+q.QueueID), m.QueueTraySteerNow()).
							KeepFocus().
							Disabled(syncing || steerBlocked).
							Padding(SpaceHair+1, Space2)
						if steerBlocked {
							steerBtn.Tooltip(m.TooltipUnsupportedSteer())
						}
						if steerBtn.Clicked() && !syncing && !steerBlocked {
							app.promoteQueuedTurn(q.QueueID)
						}
						if ui.Button(c.Key("btn-queue-remove-"+q.QueueID), m.QueueTrayRemove()).
							KeepFocus().
							Disabled(syncing).
							Padding(SpaceHair+1, Space2).
							Clicked() && !syncing {
							app.removeQueuedTurn(q.QueueID)
						}
					})
			}
		})
}

func (app *App) renderSessionErrorCard(c *ui.Context, spec ThemeSpec, th *threadItem, maxW float32) {
	if th == nil || th.LastError == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	rpcCopy := th.LastError.Error
	errMsg := app.localizeRPCError(&rpcCopy)
	ui.Row(c.Key("session-error-card-"+th.ID)).
		Role(ui.RoleAlert).
		FillWidth().
		MaxWidth(maxW).
		Padding(Space2, Space3).
		Gap(Space2).
		AlignItems(ui.Center).
		Background(spec.Tokens.StatusFailed.Alpha(0.10)).
		Border(1, spec.Tokens.StatusFailed.Alpha(0.65)).
		Radius(RadiusXL).
		Children(func() {
			ui.Text(c, "✕ "+m.SessionErrorTitle()).
				FontSize(12).
				Bold().
				TextColor(spec.Tokens.StatusFailed)
			ui.Text(c, errMsg).
				FontSize(12).
				TextColor(t.Text).
				Grow(1).
				MinWidth(0)
		})
}

func (app *App) approvalBoundaryBadge(spec ThemeSpec, boundary protocol.ApprovalBoundary) (string, ui.Color) {
	m := app.msgs()
	switch boundary {
	case protocol.BoundaryWorkspaceWrite:
		return m.ApprovalBoundaryWorkspace(), spec.Tokens.StatusWorking
	case protocol.BoundaryOutsideWorkspace:
		return m.ApprovalBoundaryOutside(), spec.Tokens.StatusApproval
	case protocol.BoundaryNetwork:
		return m.ApprovalBoundaryNetwork(), spec.Tokens.StatusApproval
	case protocol.BoundarySecrets:
		return m.ApprovalBoundarySecrets(), spec.Tokens.StatusFailed
	case protocol.BoundaryDestructiveGit:
		return m.ApprovalBoundaryDestructive(), spec.Tokens.StatusFailed
	default:
		return m.ApprovalBoundaryCommand(), spec.Tokens.StatusApproval
	}
}

func (app *App) renderApprovalBanner(c *ui.Context, spec ThemeSpec, th *threadItem, req *protocol.ApprovalRequest, maxW float32) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	syncing := app.isActiveHostSyncing()
	disabled := syncing || app.approvalInFlight
	workspaceRoot := ""
	if th != nil {
		workspaceRoot = th.WorktreePath
	}
	boundary := protocol.ClassifyApprovalBoundary(*req, workspaceRoot)
	boundaryLabel, boundaryCol := app.approvalBoundaryBadge(spec, boundary)

	ui.Column(c.Key("approval-banner")).
		Role(ui.RoleAlert).
		FillWidth().
		MaxWidth(maxW).
		Padding(Space2, Space3).
		Gap(Space2).
		Radius(RadiusXL).
		Background(boundaryCol.Alpha(0.12)).
		Border(1, boundaryCol.Alpha(0.55)).
		Children(func() {
			ui.Column(c).FillWidth().Gap(Space1).Children(func() {
				ui.Row(c).FillWidth().Gap(Space2).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, boundaryLabel).
						Key("approval-boundary-badge").
						FontSize(10).
						Bold().
						SingleLine().
						TextColor(boundaryCol).
						Background(spec.Tokens.CardBg).
						Border(1, boundaryCol.Alpha(0.55)).
						Padding(SpaceHair, SpaceTight).
						Radius(NestedRadius(RadiusXL, Space2))
					ui.Text(c, "⚠ "+m.ApprovalBannerTitle(req.Command)).
						FontSize(12).
						Bold().
						TextColor(t.Text).
						Grow(1).
						MinWidth(0)
				})
				if syncing {
					ui.Text(c, m.ApprovalSyncingLocked()).
						Role(ui.RoleStatus).
						FontSize(11).
						Bold().
						TextColor(spec.Tokens.StatusApproval)
				}
			})
			ui.Row(c).FillWidth().Gap(SpaceTight).Wrap().Justify(ui.End).AlignItems(ui.Center).Children(func() {
				approveOnceBtn := ui.PrimaryButton(c.Key("btn-approve-once"), m.ApprovalApproveOnce()).
					KeepFocus().
					Disabled(disabled).
					Padding(Space1, SpaceSnug)
				if syncing {
					approveOnceBtn.Tooltip(m.TooltipSyncingBlocked())
				}
				if approveOnceBtn.Clicked() && !disabled {
					_ = reg.Execute(vim.ActionApprovalOnce, nil)
				}

				approveSessBtn := ui.Button(c.Key("btn-approve-session"), m.ApprovalApproveSession()).
					KeepFocus().
					Disabled(disabled).
					Padding(Space1, SpaceSnug)
				if syncing {
					approveSessBtn.Tooltip(m.TooltipSyncingBlocked())
				}
				if approveSessBtn.Clicked() && !disabled {
					_ = reg.Execute(vim.ActionApprovalSession, nil)
				}

				denyBtn := ui.Button(c.Key("btn-approve-deny"), m.ApprovalDeny()).
					KeepFocus().
					Disabled(disabled).
					Padding(Space1, SpaceSnug)
				if syncing {
					denyBtn.Tooltip(m.TooltipSyncingBlocked())
				}
				if denyBtn.Clicked() && !disabled {
					_ = reg.Execute(vim.ActionApprovalDeny, nil)
				}
			})
		})
}

func composerQueueHintKey() string {
	if runtime.GOOS == "darwin" {
		return "⌘+Shift+Enter"
	}
	return "Ctrl+Shift+Enter"
}

func (app *App) renderFloatingComposer(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	winW, _ := c.Size()
	centerW := app.estimatedCenterWidth(winW)

	isInsert := app.vim.Mode() == vim.ModeInsert && app.vim.Context() == vim.CtxComposer
	placeholder := m.ComposerPlaceholder()
	if !isInsert {
		placeholder = m.ComposerPlaceholderNormal(
			app.vim.InsertHintKey(),
			app.vim.NavHintKeys(),
		)
	}

	borderCol := spec.Tokens.HairlineBorder
	if isInsert {
		borderCol = spec.Tokens.ActiveBorder
	}

	card := ui.Column(c.Key("chat-composer")).
		FillWidth().
		Padding(SpaceSnug, 14).
		Gap(Space2).
		Radius(RadiusComposer).
		Background(spec.ComposerBg).
		Border(BorderEmphasisWidth(spec.Dark, isInsert), borderCol).
		Shadow(0, 8, 24, 0, spec.Tokens.ComposerShadow)

	if card.PressedInside() && !isInsert {
		_ = reg.Execute(vim.ActionModeInsert, nil)
	}

	targetID := "composer"
	if th != nil {
		targetID = th.ID
	}
	app.vim.SetActiveTarget(targetID)
	if isInsert {
		app.vim.SetTokenPrefix(lastWordPrefix(app.composerDraft))
	} else if app.vim.Context() != vim.CtxComposer {
		app.vim.SetTokenPrefix("")
	}

	card.Children(func() {
		area := ui.TextAreaBase(c.Key("composer-input"), &app.composerDraft).
			Bind(&app.composerHandle).
			Lines(2, 6).
			FillWidth().
			Label(m.ComposerSend()).
			Placeholder(placeholder).
			ReadOnly(!isInsert).
			InputMethod(app.vim.InputMethodEnabled()).
			OnTextKey(func(k ui.TextKey) bool {
				return app.handleComposerTextKey(c.Now(), k)
			})
		if area.Changed() {
			app.vim.SetTokenPrefix(lastWordPrefix(app.composerDraft))
		}

		// Bottom composer controls: [Model · Access · Handoff · Fork] | [Enter hint · IME · Stop / Queue / Steer / Send]
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Gap(Space2).Children(func() {
			modelLabel := "codex"
			accessLabel := m.ComposerAccessAsk()
			if th != nil {
				modelLabel = "● " + th.ModelLabel
				switch th.AccessMode {
				case protocol.AccessAutoEdit:
					accessLabel = m.ComposerAccessAutoEdit()
				case protocol.AccessPlan:
					accessLabel = m.ComposerAccessPlan()
				default:
					accessLabel = m.ComposerAccessAsk()
				}
			}

			ui.Row(c).AlignItems(ui.Center).Gap(SpaceTight).Wrap().MaxWidthPercent(100).Children(func() {
				canModelSwitch := th != nil && th.Capabilities.SupportsModelSwitch
				modelBtn := ui.Button(c.Key("btn-model-switch"), modelLabel).
					KeepFocus().
					Disabled(!canModelSwitch).
					MaxWidth(150).
					SingleLine().
					Padding(3, Space2).
					Radius(RadiusMD)
				if !canModelSwitch {
					modelBtn.Tooltip(m.TooltipUnsupportedModelSwitch())
				}
				if modelBtn.Clicked() && canModelSwitch {
					app.cycleSessionModel(th)
				}

				if th != nil && ui.Button(c.Key("btn-cycle-access"), accessLabel+" ▾").
					KeepFocus().
					Padding(3, Space2).
					Radius(RadiusMD).
					Clicked() {
					if app.pool != nil {
						if !app.hasLivePoolHost(th.HostID) {
							app.showToastError(m.RemoteHostDisconnectedErr())
						} else {
							nextMode := nextAccessMode(th.AccessMode)
							hid := app.resolvePoolHostID(th.HostID)
							sid := th.ID
							app.bgWG.Add(1)
							go func() {
								defer app.bgWG.Done()
								ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
								defer cancel()
								if err := app.pool.SetSessionAccessMode(ctx, hid, sid, nextMode); err != nil {
									app.enqueueActionError(err)
								}
								app.poolDirty.Store(true)
								app.invalidateUI()
							}()
						}
					} else {
						th.AccessMode = nextAccessMode(th.AccessMode)
					}
				}

				if th != nil {
					if ui.Button(c.Key("btn-handoff-session"), m.ComposerHandoff()).
						KeepFocus().
						Padding(3, Space2).
						Radius(RadiusMD).
						Clicked() {
						_ = reg.Execute(vim.ActionSessionHandoff, nil)
					}

					canFork := th.Capabilities.CanFork
					forkBtn := ui.Button(c.Key("btn-fork-session"), m.ComposerForkSession()).
						KeepFocus().
						Disabled(!canFork).
						Padding(3, Space2).
						Radius(RadiusMD)
					if !canFork {
						forkBtn.Tooltip(m.TooltipUnsupportedFork())
					}
					if forkBtn.Clicked() && canFork {
						_ = reg.Execute(actionForkSession, nil)
					}
				}
			})

			syncing := app.isActiveHostSyncing()
			running := app.isThreadRunning(th)
			hasDraft := strings.TrimSpace(app.composerDraft) != ""

			ui.Row(c).AlignItems(ui.Center).Gap(SpaceTight).Justify(ui.End).Wrap().MaxWidthPercent(100).Children(func() {
				if centerW == 0 || centerW >= 660 {
					enterHint := m.ComposerEnterHintSend()
					if running {
						enterHint = m.ComposerEnterHintSteer(composerQueueHintKey())
					}
					ui.Text(c, enterHint).
						FontSize(11).
						SingleLine().
						TextColor(t.TextMuted)
				}

				if isInsert && app.vim.IsASCIIGuardActive() {
					ui.Text(c, m.ImeCapsuleGuard()).
						Key("ime-ascii-guard-pill").
						Role(ui.RoleStatus).
						FontSize(11).
						TextColor(t.Accent).
						Background(t.Accent.Alpha(0.14)).
						Padding(SpaceHair, Space2).
						Radius(RadiusPill)
				}

				if running && th != nil {
					canCancel := th.Capabilities.SupportsCancel
					stopBtn := ui.Button(c.Key("btn-stop-turn"), "■ "+m.ComposerStop()).
						KeepFocus().
						Disabled(!canCancel || syncing).
						Padding(5, Space3).
						Radius(RadiusMD)
					if canCancel && !syncing {
						stopBtn.TextColor(spec.Tokens.StatusFailed).
							Border(1, spec.Tokens.StatusFailed.Alpha(0.45))
					}
					if syncing {
						stopBtn.Tooltip(m.TooltipSyncingBlocked())
					} else if !canCancel {
						stopBtn.Tooltip(m.TooltipUnsupportedCancel())
					}
					if stopBtn.Clicked() && canCancel && !syncing {
						_ = reg.Execute(vim.ActionTurnStop, nil)
					}

					canSteer := th.Capabilities.CanSteer
					if !canSteer {
						queueBtn := ui.PrimaryButton(c.Key("btn-queue-turn"), m.ComposerQueue()).
							KeepFocus().
							Disabled(!hasDraft || syncing).
							Padding(5, Space3).
							Radius(RadiusMD)
						if syncing {
							queueBtn.Tooltip(m.TooltipSyncingBlocked())
						}
						if queueBtn.Clicked() && hasDraft && !syncing {
							_ = reg.Execute(vim.ActionComposerQueue, nil)
						}

						steerBtn := ui.Button(c.Key("btn-send-turn"), m.ComposerSteer()+" ↵").
							KeepFocus().
							Disabled(true).
							Padding(5, Space3).
							Radius(RadiusMD).
							TextColor(t.TextMuted)
						if syncing {
							steerBtn.Tooltip(m.TooltipSyncingBlocked())
						} else {
							steerBtn.Tooltip(m.TooltipUnsupportedSteer())
						}
					} else {
						queueBtn := ui.Button(c.Key("btn-queue-turn"), m.ComposerQueue()).
							KeepFocus().
							Disabled(!hasDraft || syncing).
							Padding(5, Space3).
							Radius(RadiusMD)
						if syncing {
							queueBtn.Tooltip(m.TooltipSyncingBlocked())
						}
						if queueBtn.Clicked() && hasDraft && !syncing {
							_ = reg.Execute(vim.ActionComposerQueue, nil)
						}

						steerBtn := ui.PrimaryButton(c.Key("btn-send-turn"), m.ComposerSteer()+" ↵").
							KeepFocus().
							Disabled(!hasDraft || syncing).
							Padding(5, Space3).
							Radius(RadiusMD)
						if syncing {
							steerBtn.Tooltip(m.TooltipSyncingBlocked())
						}
						if steerBtn.Clicked() && hasDraft && !syncing {
							_ = reg.Execute(vim.ActionComposerSteer, nil)
						}
					}
				} else {
					sendBtn := ui.PrimaryButton(c.Key("btn-send-turn"), m.ComposerSend()+" ↵").
						KeepFocus().
						Disabled(!hasDraft || syncing).
						Padding(5, 14).
						Radius(RadiusMD)
					if syncing {
						sendBtn.Tooltip(m.TooltipSyncingBlocked())
					}
					if sendBtn.Clicked() && hasDraft && !syncing {
						_ = reg.Execute(vim.ActionComposerSubmit, nil)
					}
				}
			})
		})
	})
}

func (app *App) handleComposerTextKey(now time.Time, k ui.TextKey) bool {
	ts := now
	if ts.IsZero() {
		ts = app.clockNow()
	}
	app.vim.SetContext(vim.CtxComposer)
	app.vim.SetTokenPrefix(lastWordPrefix(k.Text()))

	switch k.Key {
	case ui.KeyEscape:
		if k.Mods == 0 {
			_, handled := app.vim.Dispatch(ts, "<Esc>")
			return handled
		}
	case ui.KeySpace:
		if k.Mods&ui.Ctrl != 0 {
			_, handled := app.vim.Dispatch(ts, "<C-Space>")
			return handled
		}
	case ui.KeyEnter:
		app.composerDraft = k.Text()
		chord := vim.NormalizeKey("Enter", k.Mods&ui.Shift != 0, k.Mods&ui.Alt != 0, k.Mods&(ui.Cmd|ui.Ctrl) != 0)
		act, handled := app.vim.Dispatch(ts, chord)
		if handled && (act == vim.ActionComposerSubmit || act == vim.ActionComposerQueue || act == vim.ActionComposerSteer) {
			if app.composerDraft == "" {
				app.vim.SetTokenPrefix("")
				k.SetText("")
			}
			return true
		}
		if handled && act == vim.ActionComposerNewline {
			return false // Let TextArea insert a line break
		}
	}
	return false
}

func (app *App) renderBranchToolbar(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	if th == nil {
		return
	}
	fullToolbar := "⬡ " + m.BranchToolbarContext(th.HostCapsule, th.WorktreeName, th.SourceBranch())
	ui.Row(c.Key("branch-toolbar")).
		FillWidth().
		Padding(0, SpaceTight).
		AlignItems(ui.Center).
		Children(func() {
			ui.Text(c, fullToolbar).
				FontSize(11).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				Tooltip(fullToolbar).
				TextColor(t.TextMuted).
				Grow(1)
		})
}

func nextAccessMode(cur protocol.AccessMode) protocol.AccessMode {
	switch cur {
	case protocol.AccessAsk:
		return protocol.AccessAutoEdit
	case protocol.AccessAutoEdit:
		return protocol.AccessPlan
	default:
		return protocol.AccessAsk
	}
}
