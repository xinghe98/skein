package gui

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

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
	if app.vimEnabled && !app.insetCards &&
		(app.vim.Mode() == vim.ModeNormal || app.vim.Mode() == vim.ModeVisual || app.vim.Mode() == vim.ModeOpPending) &&
		(app.vim.Context() == vim.CtxChat || app.vim.Context() == vim.CtxTimeline) {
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
				if ui.Button(c.Key("btn-expand-sidebar"), "").
					Label(m.HeaderToggleSidebar()).
					KeepFocus().
					Padding(Space1, btnPadH).
					Children(func() {
						ui.Icon(c, iconPanelLeft).Size(16, 16)
					}).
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
					if app.renameFocusPending {
						app.renameFocusPending = false
						app.titleEditActive = true
						app.titleEditOrig = th.Title
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxChat)
						titleEl.Focus()
						app.titleWrapHandle.Focus(c)
					} else if titleEl.FocusWithin() || app.titleWrapHandle.FocusWithin(c) {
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
							app.returnToNormalFocus(vim.CtxTimeline)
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
			} else if pg := app.activeProject(); pg != nil {
				ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
					if !compactCenter {
						ui.Text(c, pg.Name+" /").FontSize(13).SingleLine().TextColor(t.TextMuted)
					}
					draftTitle := m.HeaderDraftThread()
					if compactCenter {
						draftTitle = pg.Name
					}
					ui.Text(c, draftTitle).
						FontSize(13).
						Bold().
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.Text).
						Grow(1)
					if !narrowCenter && pg.HostCapsule != "" {
						ui.Text(c, "["+pg.HostCapsule+"]").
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
										ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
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

			if th != nil && (th.Additions > 0 || th.Deletions > 0 || app.mergeConflict != nil || app.commitPopoverOpen || (th.SourceBranch() != "" && th.SourceBranch() != app.resolveMergeTargetBranch(th))) {
				// "Commit" + changed-file count badge; the +N -M totals moved to the
				// tooltip so the header no longer repeats the timeline diff summary.
				commitFull := m.HeaderCommitSummary(th.Additions, th.Deletions)
				fileCount := len(app.diffFiles)
				commitBtn := ui.Button(c.Key("btn-commit-summary"), "").
					Label(m.HeaderCommitButton()).
					Tooltip(commitFull).
					KeepFocus().
					Gap(SpaceTight).
					AlignItems(ui.Center).
					Padding(Space1, btnPadH).
					Children(func() {
						ui.Text(c, m.HeaderCommitButton()).FontSize(12).SingleLine()
						if fileCount > 0 && !tightCenter {
							ui.Text(c.Key("btn-commit-file-count"), fmt.Sprintf("%d", fileCount)).
								FontSize(10).
								FontFeatures("tnum").
								SingleLine().
								Tooltip(m.TimelineFilesChangedCount(fileCount)).
								TextColor(t.TextMuted).
								Background(t.TextMuted.Alpha(0.14)).
								Padding(0, 5).
								Radius(RadiusPill)
						}
					})
				if commitBtn.Clicked() {
					_ = reg.Execute(vim.ActionToggleCommitPopover, nil)
				}
				app.renderCommitPopover(c, spec, commitBtn, th)
			}

			if th != nil || app.activeProject() != nil {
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
				ui.Text(c, m.CommitPopoverTitle(th.SourceBranch(), app.resolveMergeTargetBranch(th))).FontSize(13).Bold()

				ui.Row(c.Key("commit-strategy-group")).Role(ui.RoleRadioGroup).FillWidth().Gap(6).Children(func() {
					squashBtn := ui.Button(c.Key("btn-strategy-squash"), m.CommitStrategySquash()).
						Role(ui.RoleRadio).
						Checked(app.commitStrategy == "squash").
						Disabled(app.mergeInFlight).
						KeepFocus().
						Padding(4, 8).
						Grow(1).
						Transition(transitionInteractiveColors())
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
						Grow(1).
						Transition(transitionInteractiveColors())
					if app.commitStrategy == "rebase_ff" {
						rebaseBtn.Background(t.SurfaceHover).Border(1, t.Accent)
					}
					if rebaseBtn.Clicked() && !app.mergeInFlight {
						app.commitStrategy = "rebase_ff"
						app.commitInputWasFocused = false
						if app.vim.Mode() == vim.ModeInsert {
							app.vim.SetMode(vim.ModeOverlay)
							app.vim.SetContext(vim.CtxOverlay)
							app.modalRootHandle.Focus()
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
								if !app.mergeInFlight {
									app.commitPopoverOpen = false
									app.commitInputWasFocused = false
									app.returnFocusFromComposerPopover()
								}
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
						app.commitInputWasFocused = false
						app.returnFocusFromComposerPopover()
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
	pop.Transition(transitionPopover())
	if pop.Dismissed() {
		if app.mergeInFlight {
			app.commitPopoverOpen = true
		} else {
			app.commitInputWasFocused = false
			app.returnFocusFromComposerPopover()
		}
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

func (msg *timelineMessage) peerFoldKey() string {
	if msg == nil {
		return ""
	}
	if msg.PeerCard != nil && strings.TrimSpace(msg.PeerCard.MessageID) != "" {
		return "peer-" + strings.TrimSpace(msg.PeerCard.MessageID)
	}
	if msg.MsgKey != "" {
		return msg.MsgKey
	}
	return fmt.Sprintf("peer-msg-%d", msg.ID)
}

func (app *App) isPeerCardExpanded(msg *timelineMessage) bool {
	if msg == nil || app.peerCardExpanded == nil {
		return false
	}
	return app.peerCardExpanded[msg.peerFoldKey()]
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
		if app.timelineVisualMsgIdx >= len(msgs) {
			app.timelineVisualMsgIdx = -1
			app.timelineVisualCtrl = nil
		}
		if app.timelineResetPending {
			app.timelineResetPending = false
			app.timelineList = ui.ListState{}
			app.timelineScroll = ui.ScrollState{}
			if !app.timelineScrollDetached {
				app.timelineList.ScrollToEnd()
			}
		}

		threadID := ""
		if th != nil {
			threadID = th.ID
		}
		tailID := 0
		if len(msgs) > 0 {
			tailID = msgs[len(msgs)-1].ID
		}
		scrollChangedThisFrame := false
		if threadID != app.lastTimelineThreadID {
			if app.lastTimelineThreadID != "" {
				app.timelineList = ui.ListState{}
				app.timelineScroll = ui.ScrollState{}
				app.timelineList.ScrollToEnd()
				app.timelineScrollDetached = false
				app.timelineProgrammaticScroll = true
			}
			if len(msgs) > 0 && (app.focusedMsgIdx < 0 || app.focusedMsgIdx >= len(msgs) || app.timelinePinToLatest) {
				app.focusedMsgIdx = len(msgs) - 1
			}
			app.lastTimelineThreadID = threadID
			app.lastTimelineMsgCount = len(msgs)
			app.lastTimelineLastMsgID = tailID
			app.lastTimelineScrollY = app.timelineScroll.Y
			if threadID == "" {
				app.timelineProgrammaticScroll = false
			}
			if len(msgs) > 0 && app.timelinePinToLatest && (app.timelineScroll.MaxY <= 0 || app.timelineList.AtEnd()) {
				app.timelinePinToLatest = false
			}
		} else if len(msgs) > 0 {
			msgsAdvanced := len(msgs) > app.lastTimelineMsgCount || tailID != app.lastTimelineLastMsgID
			scrollDelta := app.timelineScroll.Y - app.lastTimelineScrollY
			if scrollDelta > 1 || scrollDelta < -1 {
				scrollChangedThisFrame = true
			}
			wasProgrammatic := app.timelineProgrammaticScroll
			if scrollChangedThisFrame && app.timelineProgrammaticScroll {
				app.timelineProgrammaticScroll = false
			}
			// Manual scroll up while pinned cancels the pin so user intent wins.
			if app.timelinePinToLatest && !wasProgrammatic && app.timelineScroll.MaxY > 0 && scrollDelta < -2 {
				app.timelinePinToLatest = false
				app.timelineScrollDetached = true
			}
			if app.timelinePinToLatest {
				app.focusedMsgIdx = len(msgs) - 1
				if app.timelineScroll.MaxY > 0 && !app.timelineList.AtEnd() {
					app.timelineList.ScrollToEnd()
					app.timelineProgrammaticScroll = true
				}
				if msgsAdvanced {
					app.timelinePinToLatest = false
				}
			} else if msgsAdvanced {
				wasFollowing := app.timelineList.AtEnd() || (app.lastTimelineMsgCount > 0 && app.focusedMsgIdx >= app.lastTimelineMsgCount-1)
				if wasFollowing && app.timelineVisualMsgIdx < 0 {
					app.focusedMsgIdx = len(msgs) - 1
				}
			} else if scrollChangedThisFrame && !wasProgrammatic && app.timelineScroll.MaxY > 0 {
				if app.timelineScroll.Y >= app.timelineScroll.MaxY-4 || (scrollDelta > 0 && app.timelineList.AtEnd()) {
					app.focusedMsgIdx = len(msgs) - 1
					app.syncFocusToViewport = false
					app.timelineScrollDetached = false
				} else if app.timelineScroll.Y <= 1 {
					app.focusedMsgIdx = 0
					app.syncFocusToViewport = false
					app.timelineScrollDetached = true
				} else {
					app.timelineScrollDetached = true
					app.syncFocusToViewport = true
					if first, last := app.timelineList.Visible(); last >= first && first >= 0 && last < len(msgs) {
						if app.focusedMsgIdx < first {
							app.focusedMsgIdx = first
						}
						if app.focusedMsgIdx > last {
							app.focusedMsgIdx = last
						}
					}
				}
			}
			app.lastTimelineMsgCount = len(msgs)
			app.lastTimelineLastMsgID = tailID
			app.lastTimelineScrollY = app.timelineScroll.Y
		} else {
			app.lastTimelineMsgCount = 0
			app.lastTimelineLastMsgID = 0
			app.lastTimelineScrollY = app.timelineScroll.Y
		}

		if app.syncFocusToViewport && len(msgs) > 0 {
			if app.timelineScroll.MaxY > 0 && app.timelineScroll.Y >= app.timelineScroll.MaxY-2 {
				app.focusedMsgIdx = len(msgs) - 1
				app.syncFocusToViewport = false
			} else if app.timelineScroll.MaxY > 0 && app.timelineScroll.Y <= 1 {
				app.focusedMsgIdx = 0
				app.syncFocusToViewport = false
			} else if first, last := app.timelineList.Visible(); last >= first && first >= 0 && last < len(msgs) {
				if app.focusedMsgIdx < first {
					app.focusedMsgIdx = first
				}
				if app.focusedMsgIdx > last {
					app.focusedMsgIdx = last
				}
				if !scrollChangedThisFrame {
					app.syncFocusToViewport = false
				}
			}
		}

		app.timelineList.Key = func(i int) any { return msgs[i].ID }
		app.timelineList.FollowEnd = app.timelineVisualMsgIdx < 0
		app.timelineList.FollowAnimation = &ui.Smooth

		ui.Row(c).Grow(1).FillWidth().Children(func() {
			listEl := ui.List(c.Key("messages-timeline"), &app.timelineList, len(msgs), func(i int) {
				app.renderTimelineMessage(c, spec, th, i, msgs[i])
			}).TrackScroll(&app.timelineScroll).Role(ui.RoleLog).Grow(1).FillHeight().Padding(18, 24).Gap(Space4).Children(func() {
				if len(msgs) == 0 {
					if th == nil && app.sessionCreateInFlight {
						startHarness := app.draftStartingHarness
						if startHarness == "" {
							startHarness = app.effectiveComposerHarness()
						}
						ui.Column(c.Key("draft-starting-preview")).FillWidth().MaxWidth(760).Margin(ui.Auto).Gap(Space3).Children(func() {
							if strings.TrimSpace(app.draftPendingPrompt) != "" {
								ui.Row(c).FillWidth().Children(func() {
									ui.Spacer(c)
									ui.Column(c).
										Padding(10, 14).
										Gap(6).
										Radius(14).
										MaxWidth(560).
										Background(t.Surface).
										Border(1, t.Border).
										Children(func() {
											ui.Text(c, app.draftPendingPrompt).Selectable()
											ui.Text(c, m.OptimisticPending()).Role(ui.RoleStatus).FontSize(11).TextColor(t.TextMuted)
										})
								})
							}
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
								ui.Text(c, m.ComposerStartingSession(string(startHarness))).
									Role(ui.RoleStatus).
									FontSize(12).
									Bold().
									TextColor(t.Accent).
									Background(t.Accent.Alpha(0.14)).
									Padding(4, 10).
									Radius(RadiusPill)
							})
						})
					} else if th == nil {
						if pg := app.activeProject(); pg != nil {
							draftBr := app.resolveDraftBranch(pg)
							draftHint := m.TimelineDraftReadyHint(pg.Name, draftBr, string(app.effectiveComposerHarness()), app.vim.InsertHintKey())
							if !app.vimEnabled {
								draftHint = m.TimelineDraftReadyHintStandard(pg.Name, draftBr, string(app.effectiveComposerHarness()))
							}
							ui.Text(c, draftHint).
								TextColor(t.TextMuted).
								Margin(ui.Auto)
						} else {
							emptyHint := m.TimelineEmptyHint(app.vim.InsertHintKey())
							if !app.vimEnabled {
								emptyHint = m.TimelineEmptyHintStandard()
							}
							ui.Text(c, emptyHint).
								TextColor(t.TextMuted).
								Margin(ui.Auto)
						}
					} else {
						emptyHint := m.TimelineEmptyHint(app.vim.InsertHintKey())
						if !app.vimEnabled {
							emptyHint = m.TimelineEmptyHintStandard()
						}
						ui.Text(c, emptyHint).
							TextColor(t.TextMuted).
							Margin(ui.Auto)
					}
				}
			})
			// Long-conversation turn rail: right side, hugging the scrollbar track,
			// only when the conversation is long enough to scroll (signoff D8-B).
			if timelineShowsTurnRail(len(msgs), app.timelineScroll.MaxY) {
				app.renderTimelineTurnRail(c, spec, msgs)
			}
			if listEl.PressedInside() && app.timelineVisualMsgIdx < 0 &&
				(app.vim.Mode() == vim.ModeTerminal ||
					app.vim.Mode() == vim.ModePicker ||
					app.vim.Mode() == vim.ModeDiffNote ||
					app.vim.Mode() == vim.ModeCommand ||
					(app.vim.Context() == vim.CtxComposer && app.vim.Mode() == vim.ModeInsert) ||
					(app.vim.Context() == vim.CtxOverlay && app.vim.Mode() == vim.ModeInsert)) {
				if app.timelineSearchOpen {
					app.closeTimelineSearch(true)
				} else {
					app.commandOpen = false
					app.commandWasFocused = false
					if !app.vimEnabled {
						app.blurWorkspaceRootFocus(vim.CtxTimeline)
					} else {
						app.returnToNormalFocus(vim.CtxTimeline)
					}
				}
			}
		})

		// Centered floating Composer dock with telescoping step-narrower trays above
		const composerMaxW float32 = 780
		_, dockWinH := c.Size()
		compactDock := dockWinH > 0 && dockWinH < 620
		dockPadH := float32(20)
		dockPadBottom := SpaceSnug
		dockGap := SpaceTight
		if compactDock {
			dockPadH = 10
			dockPadBottom = Space1
			dockGap = Space1
		}
		ui.Row(c).FillWidth().Padding(0, dockPadH, dockPadBottom, dockPadH).Justify(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MaxWidth(composerMaxW).AlignItems(ui.Center).Gap(dockGap).Children(func() {
				if app.timelineSearchOpen || app.timelineSearchConfirmed != "" {
					app.renderTimelineSearchBar(c, spec)
				}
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
				app.renderComposerFooter(c, spec, th)
			})
		})
	})
}

func (app *App) renderTimelineSearchBar(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	prefix := "/"
	if app.timelineSearchBackward {
		prefix = "?"
	}

	activeQuery := app.activeTimelineSearchQuery()
	matches := app.timelineSearchMatches(activeQuery)

	borderCol := t.Border
	if app.timelineSearchOpen {
		borderCol = spec.StatusCommand
	}

	ui.Row(c.Key("timeline-search-bar")).
		Role(ui.RoleSearch).
		FillWidth().
		Padding(6, 12).
		Gap(8).
		AlignItems(ui.Center).
		Background(spec.ComposerBg).
		Border(1, borderCol).
		Radius(8).
		Transition(transitionInlineBanner()).
		Children(func() {
			ui.Text(c, prefix).
				FontSize(13).
				Bold().
				TextColor(spec.StatusCommand)

			if app.timelineSearchOpen {
				inp := ui.TextInput(c.Key("timeline-search-input"), &app.timelineSearchQuery).
					Bind(&app.timelineSearchHandle).
					Placeholder(m.TimelineSearchPlaceholder()).
					Label(m.TimelineSearchPlaceholder()).
					Grow(1).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							app.closeTimelineSearch(false)
							return true
						}
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							app.timelineSearchQuery = k.Text()
							app.closeTimelineSearch(true)
							return true
						}
						return false
					})
				if inp.Changed() {
					app.updateTimelineSearchLive()
					matches = app.timelineSearchMatches(app.timelineSearchQuery)
				}
				if app.timelineSearchFocusPending {
					app.timelineSearchFocusPending = false
					app.timelineSearchHandle.Focus(c)
				} else {
					focused := app.timelineSearchHandle.Focused(c)
					if app.timelineSearchWasFocused && !focused && app.timelineSearchOpen {
						app.closeTimelineSearch(true)
						return
					}
					if focused {
						app.timelineSearchWasFocused = true
					}
				}
			} else {
				ui.Text(c, app.timelineSearchConfirmed).
					FontSize(12).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(t.Text).
					Grow(1)
			}

			if strings.TrimSpace(activeQuery) != "" {
				if len(matches) > 0 {
					cur := max(0, min(app.timelineSearchMatchIdx, len(matches)-1)) + 1
					ui.Text(c.Key("timeline-search-count"), m.TimelineSearchMatches(cur, len(matches))).
						Role(ui.RoleStatus).
						FontSize(11).
						Bold().
						SingleLine().
						TextColor(t.Accent).
						Background(t.Accent.Alpha(0.14)).
						Padding(2, 6).
						Radius(4).
						ContentTransition(contentTransitionNumeric())
				} else {
					ui.Text(c, m.TimelineSearchNoMatch()).
						Key("timeline-search-nomatch").
						Role(ui.RoleStatus).
						FontSize(11).
						Bold().
						SingleLine().
						TextColor(spec.BadgeDeletion)
				}
			}

			if ui.Button(c.Key("btn-timeline-search-close"), "✕").
				Label(m.TimelineSearchCloseLabel()).
				KeepFocus().
				Padding(2, 6).
				Clicked() {
				app.closeTimelineSearch(false)
			}
		})
}

func (app *App) renderTimelineMessage(c *ui.Context, spec ThemeSpec, th *threadItem, msgIdx int, msg *timelineMessage) {
	t := c.Theme()
	m := app.msgs()

	isVisualCard := app.vimEnabled && msgIdx == app.timelineVisualMsgIdx && app.timelineVisualCtrl != nil
	// The focus marker only exists while the timeline itself owns modal focus
	// (Normal / Visual / OpPending in CtxTimeline); CtxChat and the composer
	// never show it (signoff 5.2).
	isFocusedCard := app.vimEnabled && (isVisualCard ||
		((app.vim.Mode() == vim.ModeNormal || app.vim.Mode() == vim.ModeVisual || app.vim.Mode() == vim.ModeOpPending) &&
			app.vim.Context() == vim.CtxTimeline &&
			msgIdx == app.focusedMsgIdx))

	hasFocusedCode := false
	if app.vimEnabled && app.focusedCodeMsgIdx == msgIdx && app.focusedCodeIdx >= 0 {
		blocks := extractFencedCodeBlocks(msg.Content)
		hasFocusedCode = app.focusedCodeIdx < len(blocks)
	}

	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		// Focus marker: a 3x16 Accent@0.6 tick inside the 8px left slot, aligned
		// with the message's first line, instead of a full-height left border
		// (which ran parallel to the expanded thinking rail).
		tickCol := spec.Transparent
		if isFocusedCard {
			tickCol = t.Accent.Alpha(0.6)
			if isVisualCard {
				tickCol = spec.StatusVisual.Alpha(0.8)
			}
		}
		tickY := timelineFocusTickOffset(msg.Role)
		col := ui.Column(c.Key(fmt.Sprintf("timeline-msg-col-%d", msg.ID))).
			Grow(1).
			MaxWidth(760).
			Gap(8).
			Padding(0, 0, 0, timelineFocusSlotW)
		if isFocusedCard {
			col.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + tickY, W: timelineFocusTickW, H: timelineFocusTickH}, tickCol, timelineFocusTickW/2)
			})
		}
		col.Children(func() {
			if msg.PeerCard != nil {
				app.renderTimelinePeerCard(c, spec, th, msgIdx, msg, isVisualCard)
				return
			}
			if msg.Role == protocol.RoleUser {
				ui.Row(c).FillWidth().Children(func() {
					ui.Spacer(c)
					bubbleBorder := t.Border
					if isVisualCard {
						bubbleBorder = spec.StatusVisual
					} else if msg.DeliveryFailed {
						bubbleBorder = spec.BadgeDeletion
					} else if isFocusedCard {
						bubbleBorder = t.Accent
					}
					bubbleCol := ui.Column(c).
						Padding(10, 14).
						Gap(6).
						Radius(14).
						Background(t.Surface).
						Border(1, bubbleBorder)
					if isVisualCard {
						bubbleCol.FillWidth()
					} else {
						bubbleCol.MaxWidth(560)
					}
					bubbleCol.Children(func() {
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
						if isVisualCard {
							app.renderTimelineVisualCardBody(c, spec, msg)
						} else {
							if hasFocusedCode {
								app.renderTimelineCodeFocusedPill(c, msg.ID)
							}
							if !app.renderFlashHighlightedRich(c, spec, fmt.Sprintf("msg:%d", msgIdx), msg.Content, t.Text) {
								if q := app.activeTimelineSearchQuery(); q == "" || !renderSearchHighlightedRich(c, spec, msg.Content, q, t.Text) {
									ui.Text(c, msg.Content).Selectable()
								}
							}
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

			// Assistant: Harness provenance + Thinking disclosure + WorkLog + ToolCalls + Content + Files Changed Chip
			app.renderAssistantHarnessAndThought(c, spec, th, msg)

			// Folded Tools / WorkLog Summary + Zeron Subagent Chips (Less Noise default)
			hasChildItems := len(msg.WorkLogEntries) > 0 || len(msg.ToolCalls) > 0
			if msg.WorkLogFiles != "" || hasChildItems {
				expanded := app.isToolsExpanded(msg)
				toolCount := len(msg.ToolCalls) + len(msg.WorkLogEntries)
				summaryText := ""
				if msg.WorkLogFiles != "" {
					// The +N -M totals live only in the Diff summary below the reply.
					summaryText = m.TimelineEditedSummary(msg.WorkLogFiles)
					if toolCount > 0 {
						summaryText = fmt.Sprintf("%s · %s", summaryText, m.TimelineWorkSummary(toolCount))
					}
				} else {
					summaryText = m.TimelineWorkSummary(toolCount)
				}
				if app.renderInlineDisclosure(c, spec, fmt.Sprintf("worklog-row-%d", msg.ID), summaryText, expanded, true) {
					if hasChildItems {
						key := msg.toolFoldKey()
						app.toolsExpanded[key] = !expanded
					} else {
						app.rightPanelOpen = true
						app.rightTab = rightTabDiff
					}
				}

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
					ui.Column(c.Key(fmt.Sprintf("tools-body-%d", msg.ID))).
						FillWidth().
						Gap(Space2).
						Transition(transitionDisclosureBody()).
						Children(func() {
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
						})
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

			if isVisualCard {
				ui.Column(c.Key(fmt.Sprintf("timeline-visual-card-%d", msg.ID))).
					FillWidth().
					Padding(10, 12).
					Gap(8).
					Radius(10).
					Background(t.Surface).
					Border(1, spec.StatusVisual).
					Children(func() {
						app.renderTimelineVisualCardBody(c, spec, msg)
					})
			} else {
				if hasFocusedCode {
					app.renderTimelineCodeFocusedPill(c, msg.ID)
				}
				if !app.renderFlashHighlightedRich(c, spec, fmt.Sprintf("msg:%d", msgIdx), msg.Content, t.Text) {
					if q := app.activeTimelineSearchQuery(); q != "" {
						app.renderAssistantSearchSnippetPill(c, spec, msg, q)
					}
					if msg.Done {
						markdown.View(c, msg.Content, &app.mdOpts)
					} else {
						markdown.Stream(c, msg.Content, &app.mdOpts)
					}
				}
			}

			if msg.ShowFilesChip && th != nil {
				app.renderTimelineDiffSummary(c, spec, th, msg)
			}
		})
	})
}

func (app *App) peerKindBadge(spec ThemeSpec, kind protocol.PeerMessageKind) (label string, fg, bg, border ui.Color) {
	m := app.msgs()
	switch kind {
	case protocol.PeerMsgQuestion:
		col := spec.Tokens.StatusWorking
		return m.PeerKindQuestion(), col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgAnswer:
		col := spec.Tokens.StatusDone
		return m.PeerKindAnswer(), col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgAlert:
		col := spec.Tokens.StatusApproval
		return m.PeerKindAlert(), col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgHandoff:
		col := spec.Tokens.StatusPlan
		return m.PeerKindHandoff(), col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgClaim:
		return m.PeerKindClaim(), spec.UI.TextMuted, spec.Tokens.CardBg, spec.Tokens.HairlineBorder
	default:
		col := spec.Tokens.StatusPlan
		return m.PeerKindInfo(), col, col.Alpha(0.14), col.Alpha(0.35)
	}
}

func peerCardJumpTarget(th *threadItem, pc *timelinePeerCard) (hostID, sessionID string) {
	if pc == nil {
		return "", ""
	}
	if th != nil {
		hostID = th.HostID
	}
	targetSID := strings.TrimSpace(pc.FromSessionID)
	if th != nil && targetSID == th.ID && strings.TrimSpace(pc.ToSessionID) != "" {
		targetSID = strings.TrimSpace(pc.ToSessionID)
	}
	if targetSID == "" || (th != nil && targetSID == th.ID) {
		return "", ""
	}
	return hostID, targetSID
}

func (app *App) formatPeerSenderTag(pc *timelinePeerCard) string {
	if pc == nil {
		return "[" + app.msgs().PeerSenderFallback() + "]"
	}
	harness := strings.TrimSpace(string(pc.FromHarness))
	branch := strings.TrimSpace(pc.FromBranch)
	switch {
	case harness != "" && branch != "":
		return fmt.Sprintf("[%s · %s]", harness, branch)
	case harness != "":
		return fmt.Sprintf("[%s]", harness)
	case branch != "":
		return fmt.Sprintf("[%s]", branch)
	case strings.TrimSpace(pc.FromTitle) != "":
		return fmt.Sprintf("[%s]", strings.TrimSpace(pc.FromTitle))
	case strings.TrimSpace(pc.FromSessionID) != "":
		return fmt.Sprintf("[%s]", strings.TrimSpace(pc.FromSessionID))
	default:
		return "[" + app.msgs().PeerSenderFallback() + "]"
	}
}

func (app *App) renderTimelinePeerCard(c *ui.Context, spec ThemeSpec, th *threadItem, msgIdx int, msg *timelineMessage, isVisualCard bool) {
	if msg == nil || msg.PeerCard == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	pc := msg.PeerCard

	expanded := app.isPeerCardExpanded(msg)
	showBody := expanded || isVisualCard
	arrow := "▸"
	if showBody {
		arrow = "▾"
	}
	senderTag := app.formatPeerSenderTag(pc)
	kindLabel, kindFg, kindBg, kindBorder := app.peerKindBadge(spec, pc.Kind)
	toggleLabel := m.PeerCardExpandLabel(senderTag)
	if expanded {
		toggleLabel = m.PeerCardCollapseLabel(senderTag)
	}
	summary := pc.Summary
	if summary == "" {
		summary = summarizePeerBody(pc.Body)
	}

	ui.Column(c.Key(fmt.Sprintf("peer-card-%d", msg.ID))).
		FillWidth().
		Gap(Space1).
		Children(func() {
			headerRow := ui.Row(c.Key(fmt.Sprintf("peer-card-toggle-%d", msg.ID))).
				Role(ui.RoleButton).
				Expanded(showBody).
				Label(toggleLabel).
				Focusable().
				KeepFocus().
				TabStop(false).
				FillWidth().
				Gap(Space2).
				AlignItems(ui.Center).
				Padding(Space1+1, SpaceSnug).
				Radius(NestedRadius(RadiusCard, Space2)).
				Cursor(ui.CursorPointer).
				Transition(transitionInteractiveColors())
			if headerRow.Hovered() {
				headerRow.Background(t.SurfaceHover).Border(1, t.Accent.Alpha(0.45))
			} else {
				headerRow.Background(spec.Tokens.TrayBg).Border(1, spec.Tokens.HairlineBorder)
			}
			if headerRow.Clicked() {
				app.focusedMsgIdx = msgIdx
				if app.peerCardExpanded == nil {
					app.peerCardExpanded = make(map[string]bool)
				}
				app.peerCardExpanded[msg.peerFoldKey()] = !expanded
			}
			headerRow.Children(func() {
				ui.Text(c, arrow).
					FontSize(11).
					Shrink(0).
					TextColor(t.TextMuted)
				ui.Text(c, senderTag).
					FontSize(11).
					Bold().
					SingleLine().
					MaxWidth(240).
					TruncateMiddle().
					Tooltip(senderTag).
					Shrink(0).
					TextColor(t.Text)
				ui.Text(c, kindLabel).
					Key(fmt.Sprintf("peer-card-kind-%d", msg.ID)).
					FontSize(10).
					Bold().
					SingleLine().
					Shrink(0).
					TextColor(kindFg).
					Background(kindBg).
					Border(1, kindBorder).
					Padding(1, SpaceTight).
					Radius(RadiusSM)
				if summary != "" {
					ui.Text(c, summary).
						FontSize(12).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.TextMuted).
						Grow(1)
				}
			})

			if !showBody {
				if q := app.activeTimelineSearchQuery(); q != "" {
					app.renderAssistantSearchSnippetPill(c, spec, msg, q)
				}
			}

			if showBody {
				targetHostID, targetSID := peerCardJumpTarget(th, pc)
				canJump := targetSID != ""
				bodyBorder := spec.Tokens.HairlineBorder
				if isVisualCard {
					bodyBorder = spec.StatusVisual
				}

				ui.Column(c.Key(fmt.Sprintf("peer-card-body-%d", msg.ID))).
					FillWidth().
					Padding(Space2, Space3).
					Gap(Space2).
					Radius(NestedRadius(RadiusCard, Space2)).
					Background(spec.Tokens.CardBg).
					Border(1, bodyBorder).
					Transition(transitionDisclosureBody()).
					Children(func() {
						if pc.FromTitle != "" {
							metaLine := pc.FromTitle
							if pc.ToTitle != "" {
								metaLine = pc.FromTitle + " → " + pc.ToTitle
							}
							ui.Text(c, metaLine).
								FontSize(11).
								SingleLine().
								TruncateMiddle().
								MinWidth(0).
								TextColor(t.TextMuted)
						}
						if isVisualCard {
							app.renderTimelineVisualCardBody(c, spec, msg)
						} else if strings.TrimSpace(pc.Body) != "" {
							if !app.renderFlashHighlightedRich(c, spec, fmt.Sprintf("msg:%d", msgIdx), pc.Body, t.Text) {
								if q := app.activeTimelineSearchQuery(); q == "" || !renderSearchHighlightedRich(c, spec, pc.Body, q, t.Text) {
									ui.Text(c, pc.Body).
										Selectable().
										FontSize(12).
										TextColor(t.Text)
								}
							}
						}
						if len(pc.Artifacts) > 0 {
							ui.Column(c).FillWidth().Gap(Space1).Children(func() {
								ui.Text(c, m.PeerCardArtifactsLabel()).
									FontSize(11).
									Bold().
									TextColor(t.TextMuted)
								ui.Row(c).FillWidth().Gap(SpaceTight).Wrap().Children(func() {
									for ai, art := range pc.Artifacts {
										ui.Text(c, art).
											Key(fmt.Sprintf("peer-artifact-%d-%d", msg.ID, ai)).
											FontSize(11).
											SingleLine().
											TruncateMiddle().
											MinWidth(0).
											MaxWidth(260).
											Tooltip(art).
											TextColor(t.TextMuted).
											Background(spec.Tokens.TrayBg).
											Border(1, spec.Tokens.HairlineBorder).
											Padding(1, SpaceTight).
											Radius(RadiusSM)
									}
								})
							})
						}
						if canJump {
							targetExists := app.hasThread(targetHostID, targetSID)
							ui.Row(c).FillWidth().Justify(ui.End).AlignItems(ui.Center).Children(func() {
								if targetExists {
									ctaCol := spec.Tokens.StatusPlan
									if ui.Button(c.Key(fmt.Sprintf("btn-peer-jump-%d", msg.ID)), m.PeerCardJumpToThread()+" ↗").
										KeepFocus().
										TextColor(ctaCol).
										Background(ctaCol.Alpha(0.14)).
										Border(1, ctaCol.Alpha(0.35)).
										Padding(Space1, Space2).
										Radius(RadiusSM).
										Clicked() {
										_ = reg.Execute(actionPeerJumpToThread, map[string]string{
											"host_id":    targetHostID,
											"session_id": targetSID,
										})
									}
								} else {
									ui.Button(c.Key(fmt.Sprintf("btn-peer-jump-%d", msg.ID)), m.PeerCardJumpToThread()).
										Disabled(true).
										KeepFocus().
										Label(m.PeerCardJumpToThread() + " · " + m.PeerCardJumpTargetClosed()).
										Tooltip(m.PeerCardJumpTargetClosed()).
										TextColor(t.TextMuted).
										Background(spec.Tokens.TrayBg).
										Border(1, spec.Tokens.HairlineBorder).
										Padding(Space1, Space2).
										Radius(RadiusSM)
								}
							})
						}
					})
			}
		})
}

func (app *App) renderTimelineVisualCardBody(c *ui.Context, spec ThemeSpec, msg *timelineMessage) {
	m := app.msgs()
	ctrl := app.timelineVisualCtrl
	if ctrl == nil {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, "● "+m.TimelineVisualBanner()).
			Key(fmt.Sprintf("timeline-visual-banner-%d", msg.ID)).
			Role(ui.RoleStatus).
			FontSize(11).
			Bold().
			SingleLine().
			TruncateMiddle().
			MinWidth(0).
			TextColor(ContrastInk(spec.StatusVisual)).
			Background(spec.StatusVisual).
			Padding(2, 8).
			Radius(999)
	})
	ctrl.syncBeforeTimelineVisualBuild(spec, msg.Content, m.TimelineVisualBanner())
	ctrl.buildView(c, fmt.Sprintf("timeline-visual-editor-%d", msg.ID)).FillWidth()
}

func (app *App) renderTimelineCodeFocusedPill(c *ui.Context, msgID int) {
	t := c.Theme()
	m := app.msgs()
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		ui.Text(c, "⟨/⟩ "+m.TimelineCodeFocusedBadge(app.focusedCodeIdx+1)).
			Key(fmt.Sprintf("code-focus-badge-%d", msgID)).
			Role(ui.RoleStatus).
			FontSize(11).
			Bold().
			SingleLine().
			TextColor(t.Accent).
			Background(t.Accent.Alpha(0.14)).
			Border(1, t.Accent.Alpha(0.55)).
			Padding(2, 8).
			Radius(999)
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
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf("+%d", tc.Additions)).
						FontSize(10).
						SingleLine().
						TextColor(spec.BadgeAddition)
					ui.Text(c, fmt.Sprintf("-%d", tc.Deletions)).
						FontSize(10).
						SingleLine().
						TextColor(spec.BadgeDeletion)
				})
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
		Transition(transitionInlineTray()).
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
				ui.Column(c.Key("plan-tray-steps")).
					FillWidth().
					Gap(Space1).
					Transition(transitionDisclosureBody()).
					Children(func() {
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
		Transition(transitionInlineTray()).
		Children(func() {
			ui.Row(c.Key("composer-queue-tray-header")).
				FillWidth().
				AlignItems(ui.Center).
				Gap(SpaceTight).
				Children(func() {
					ui.Text(c, m.QueueTrayTitle(len(th.QueuedTurns))).
						FontSize(11).
						Bold().
						SingleLine().
						Shrink(0).
						TextColor(t.TextMuted)
					if steerBlocked {
						ui.Text(c, "· "+m.QueueTrayAutoSteerHint()).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							MinWidth(0).
							TextColor(t.TextMuted)
					}
				})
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
						if !steerBlocked {
							steerBtn := ui.Button(c.Key("btn-queue-steer-"+q.QueueID), m.QueueTraySteerNow()).
								KeepFocus().
								Disabled(syncing).
								Padding(SpaceHair+1, Space2)
							if steerBtn.Clicked() && !syncing {
								app.promoteQueuedTurn(q.QueueID)
							}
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
		Transition(transitionInlineTray()).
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

	borderW := float32(1)
	borderCol := boundaryCol.Alpha(0.55)
	if app.vimEnabled && app.vim.Context() == vim.CtxApproval {
		borderW = 2
		borderCol = boundaryCol
	}

	_, bannerWinH := c.Size()
	bannerPadV := Space2
	bannerPadH := Space3
	bannerGap := Space2
	if bannerWinH > 0 && bannerWinH < 620 {
		bannerPadV = SpaceTight
		bannerPadH = SpaceSnug
		bannerGap = Space1
	}

	ui.Column(c.Key("approval-banner")).
		Role(ui.RoleAlert).
		FillWidth().
		MaxWidth(maxW).
		Padding(bannerPadV, bannerPadH).
		Gap(bannerGap).
		Radius(RadiusXL).
		Background(boundaryCol.Alpha(0.12)).
		Border(borderW, borderCol).
		Transition(transitionInlineTray()).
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
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						Tooltip(req.Command).
						TextColor(t.Text).
						Grow(1)
				})
				if app.vimEnabled {
					ui.Text(c, m.ApprovalShortcutHint(app.vim.Leader())).
						Key("approval-shortcut-hint").
						FontSize(11).
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.TextMuted)
				}
				if syncing {
					ui.Text(c, m.ApprovalSyncingLocked()).
						Role(ui.RoleStatus).
						FontSize(11).
						Bold().
						TextColor(spec.Tokens.StatusApproval)
				}
			})
			ui.Row(c).FillWidth().Gap(SpaceTight).Wrap().Justify(ui.End).AlignItems(ui.Center).Children(func() {
				approveOnceLbl := m.ApprovalApproveOnce()
				approveSessLbl := m.ApprovalApproveSession()
				denyLbl := m.ApprovalDeny()
				if !app.vimEnabled {
					approveOnceLbl = m.ApprovalApproveOnceStandard()
					approveSessLbl = m.ApprovalApproveSessionStandard()
					denyLbl = m.ApprovalDenyStandard()
				}
				approveOnceBtn := ui.PrimaryButton(c.Key("btn-approve-once"), approveOnceLbl).
					KeepFocus().
					Disabled(disabled).
					Padding(Space1, SpaceSnug)
				if syncing {
					approveOnceBtn.Tooltip(m.TooltipSyncingBlocked())
				}
				if approveOnceBtn.Clicked() && !disabled {
					_ = reg.Execute(vim.ActionApprovalOnce, nil)
				}

				approveSessBtn := ui.Button(c.Key("btn-approve-session"), approveSessLbl).
					KeepFocus().
					Disabled(disabled).
					Padding(Space1, SpaceSnug)
				if syncing {
					approveSessBtn.Tooltip(m.TooltipSyncingBlocked())
				}
				if approveSessBtn.Clicked() && !disabled {
					_ = reg.Execute(vim.ActionApprovalSession, nil)
				}

				denyBtn := ui.Button(c.Key("btn-approve-deny"), denyLbl).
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

// actionKeycap reverse-looks-up the live keymap binding for actionID through
// the ActionRegistry engine (so user keymap overrides are honored) and
// formats it for the current platform, e.g. "⌘↵" on macOS or "Ctrl+↵" on
// Windows/Linux. It returns "" when the action has no single-chord binding.
func actionKeycap(app *App, actionID string) string {
	if app == nil || app.vim == nil {
		return ""
	}
	return pickActionKeycap(app.vim.BindingsForAction(actionID), runtime.GOOS)
}

// pickActionKeycap chooses the most platform-idiomatic chord among bindings
// (Cmd chords on macOS, Ctrl chords elsewhere; Alt-only chords last).
func pickActionKeycap(bindings []string, goos string) string {
	var chords []string
	for _, b := range bindings {
		b = strings.TrimSpace(b)
		if len(b) > 2 && strings.HasPrefix(b, "<") && strings.HasSuffix(b, ">") && strings.Count(b, "<") == 1 {
			chords = append(chords, b)
		}
	}
	if len(chords) == 0 {
		return ""
	}
	score := func(seq string) int {
		mods, _ := splitChord(seq)
		hasCmd, hasCtrl, hasAlt := false, false, false
		for _, md := range mods {
			switch md {
			case "cmd":
				hasCmd = true
			case "ctrl":
				hasCtrl = true
			case "alt":
				hasAlt = true
			}
		}
		s := 0
		if goos == "darwin" {
			if hasCmd {
				s += 4
			} else if hasCtrl {
				s += 2
			}
		} else {
			if hasCtrl {
				s += 4
			} else if hasCmd {
				s += 3
			}
		}
		if hasAlt {
			s--
		}
		return s
	}
	best := chords[0]
	for _, ch := range chords[1:] {
		if score(ch) > score(best) {
			best = ch
		}
	}
	return formatChordKeycap(best, goos)
}

// splitChord parses "<Cmd-S-Enter>" into normalized modifiers and the key.
func splitChord(seq string) (mods []string, key string) {
	inner := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(seq), "<"), ">")
	parts := strings.Split(inner, "-")
	if len(parts) == 0 {
		return nil, ""
	}
	key = parts[len(parts)-1]
	if key == "" && len(parts) >= 2 { // "<C-->" style minus key
		key = "-"
		parts = parts[:len(parts)-1]
	}
	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(p) {
		case "c", "ctrl":
			mods = append(mods, "ctrl")
		case "cmd", "d":
			mods = append(mods, "cmd")
		case "s", "shift":
			mods = append(mods, "shift")
		case "a", "m", "alt", "meta":
			mods = append(mods, "alt")
		}
	}
	return mods, key
}

func formatChordKeycap(seq, goos string) string {
	mods, key := splitChord(seq)
	switch strings.ToLower(key) {
	case "enter", "cr", "return":
		key = "↵"
	case "space":
		key = "Space"
	case "esc":
		key = "Esc"
	default:
		if len(key) == 1 {
			key = strings.ToUpper(key)
		}
	}
	has := func(name string) bool {
		for _, md := range mods {
			if md == name {
				return true
			}
		}
		return false
	}
	if goos == "darwin" {
		var b strings.Builder
		if has("cmd") {
			b.WriteString("⌘")
		}
		if has("ctrl") {
			b.WriteString("⌃")
		}
		if has("alt") {
			b.WriteString("⌥")
		}
		if has("shift") {
			b.WriteString("⇧")
		}
		b.WriteString(key)
		return b.String()
	}
	var parts []string
	if has("ctrl") || has("cmd") {
		parts = append(parts, "Ctrl")
	}
	if has("alt") {
		parts = append(parts, "Alt")
	}
	if has("shift") {
		parts = append(parts, "Shift")
	}
	return strings.Join(append(parts, key), "+")
}

// composerControlH is the single height shared by Zeron's circular/pill controls
// in the composer's trailing row (ds/button.luau size="sm" = 28px).
const composerControlH float32 = 28

// zeronComposerPrimaryCircle renders Zeron's signature 28x28 circular primary
// composer button (ds/composer.luau send_control / stop_button): monochrome
// near-white (dark) or near-black (light) fill, borderless, opacity 0.4 when
// disabled, centering a 14px arrow-up glyph or 10x10 rounded-3px stop square.
func zeronComposerPrimaryCircle(
	c *ui.Context,
	spec ThemeSpec,
	key, label, tooltip string,
	disabled bool,
	content func(ink ui.Color),
) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Size(composerControlH, composerControlH).
		Shrink(0).
		Radius(RadiusPill).
		Center().
		Transition(transitionInteractiveColors())
	bg := spec.Tokens.PrimaryBtnBg
	if disabled {
		btn.Opacity(0.4)
	} else {
		btn.Cursor(ui.CursorPointer)
		switch {
		case btn.Pressed():
			bg = spec.Tokens.PrimaryBtnActiveBg
		case btn.Hovered():
			bg = spec.Tokens.PrimaryBtnHoverBg
		}
	}
	btn.Background(bg)
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		content(spec.Tokens.PrimaryBtnText)
	})
	return btn
}

// zeronComposerPrimaryPill renders Zeron's 28px monochrome primary pill button
// with visible verb label + leading/trailing glyph so mid-turn Steer and Queue
// actions remain self-describing without hovering.
func zeronComposerPrimaryPill(
	c *ui.Context,
	spec ThemeSpec,
	key, label, tooltip string,
	disabled bool,
	content func(ink ui.Color),
) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Height(composerControlH).
		Padding(0, SpaceSnug).
		Gap(Space1).
		Shrink(0).
		Radius(RadiusPill).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Transition(transitionInteractiveColors())
	bg := spec.Tokens.PrimaryBtnBg
	if disabled {
		btn.Opacity(0.4)
	} else {
		btn.Cursor(ui.CursorPointer)
		switch {
		case btn.Pressed():
			bg = spec.Tokens.PrimaryBtnActiveBg
		case btn.Hovered():
			bg = spec.Tokens.PrimaryBtnHoverBg
		}
	}
	btn.Background(bg)
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		content(spec.Tokens.PrimaryBtnText)
	})
	return btn
}

// zeronComposerSecondaryCircle renders Zeron's quiet 28x28 circular secondary
// button (used for Stop when a follow-up draft is ready to send/queue).
func zeronComposerSecondaryCircle(
	c *ui.Context,
	spec ThemeSpec,
	t *ui.Theme,
	key, label, tooltip string,
	disabled, dangerHover bool,
	content func(ink ui.Color),
) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Size(composerControlH, composerControlH).
		Shrink(0).
		Radius(RadiusPill).
		Center().
		Transition(transitionInteractiveColors())
	bg := spec.Tokens.SecondaryBtnBg
	ink := t.TextMuted
	if disabled {
		btn.Opacity(0.4)
	} else {
		btn.Cursor(ui.CursorPointer)
		switch {
		case dangerHover && (btn.Hovered() || btn.Pressed()):
			bg = spec.Tokens.StatusFailed.Alpha(0.14)
			ink = spec.Tokens.StatusFailed
		case btn.Pressed():
			bg = spec.Tokens.SecondaryBtnActive
			ink = t.Text
		case btn.Hovered():
			bg = spec.Tokens.SecondaryBtnHover
			ink = t.Text
		}
	}
	btn.Background(bg)
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		content(ink)
	})
	return btn
}

// zeronComposerSecondaryPill renders Zeron's quiet 28px secondary pill button
// (used for Queue beside the primary Steer pill when typing mid-turn).
func zeronComposerSecondaryPill(
	c *ui.Context,
	spec ThemeSpec,
	t *ui.Theme,
	key, label, tooltip string,
	disabled bool,
) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Height(composerControlH).
		Padding(0, SpaceSnug).
		Shrink(0).
		Radius(RadiusPill).
		AlignItems(ui.Center).
		Justify(ui.Center).
		Transition(transitionInteractiveColors())
	bg := spec.Tokens.SecondaryBtnBg
	if disabled {
		btn.Opacity(0.4)
	} else {
		btn.Cursor(ui.CursorPointer)
		switch {
		case btn.Pressed():
			bg = spec.Tokens.SecondaryBtnActive
		case btn.Hovered():
			bg = spec.Tokens.SecondaryBtnHover
		}
	}
	btn.Background(bg)
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(12).SingleLine().TextColor(t.Text)
	})
	return btn
}

func (app *App) renderFloatingComposer(c *ui.Context, spec ThemeSpec, th *threadItem) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	ctrl := app.ensureComposerController()

	targetID := "composer"
	if th != nil {
		targetID = th.ID
	}
	app.vim.SetActiveTarget(targetID)

	inComposer := app.vim.Context() == vim.CtxComposer
	mode := app.vim.Mode()
	isInsert := inComposer && mode == vim.ModeInsert

	placeholder := m.ComposerPlaceholder()
	if app.vimEnabled && !isInsert {
		placeholder = m.ComposerPlaceholderNormal(
			app.vim.InsertHintKey(),
			app.vim.NavHintKeys(),
		)
	}

	ctrl.syncBeforeComposerBuild(spec, placeholder, m.ComposerSend())

	winW, winH := c.Size()
	centerW := app.estimatedCenterWidth(winW)
	dockCenterW := centerW
	if dockCenterW <= 0 {
		dockCenterW = 780
	}
	dockW := min(float32(780), max(float32(220), dockCenterW-40))
	textW := max(float32(160), dockW-44)
	colsPerRow := max(18, int(textW/7.8))

	lineCount := 1
	extraWraps := 0
	if ctrl.state.Buffer != nil {
		lineCount = max(1, ctrl.state.Buffer.LineCount())
		for i := 0; i < lineCount && lineCount+extraWraps < 8; i++ {
			if cols := displayColumns(ctrl.state.Buffer.Line(i)); cols > colsPerRow {
				extraWraps += (cols - 1) / colsPerRow
			}
		}
	}
	rows := max(2, lineCount+extraWraps)
	editorH := float32(rows)*21 + 6
	if editorH < 48 {
		editorH = 48
	}
	maxEditorH := float32(168)
	if winH > 0 && winH < 620 {
		maxEditorH = 96
		hasDockTray := (th != nil && (th.PendingApproval != nil || th.LastError != nil || len(th.QueuedTurns) > 0)) ||
			len(app.planSteps) > 0 || app.timelineSearchOpen || app.timelineSearchConfirmed != ""
		if hasDockTray {
			maxEditorH = 50
		}
	}
	if editorH > maxEditorH {
		editorH = maxEditorH
	}

	cardPadV := SpaceSnug
	cardPadH := float32(14)
	cardGap := Space2
	if winH > 0 && winH < 620 {
		cardPadV = SpaceTight
		cardPadH = Space3
		cardGap = SpaceTight
	}

	card := ui.Column(c.Key("chat-composer")).
		FillWidth().
		Padding(cardPadV, cardPadH).
		Gap(cardGap).
		Radius(RadiusComposer).
		Background(spec.ComposerBg).
		Border(1, spec.Tokens.HairlineBorder).
		Shadow(0, 8, 24, 0, spec.Tokens.ComposerShadow).
		Transition(transitionInteractiveColors())

	if inComposer {
		if !app.vimEnabled {
			card.Border(2, t.Accent)
		} else {
			switch {
			case mode == vim.ModeInsert:
				card.Border(2, spec.StatusInsert)
			case mode == vim.ModeVisual || ctrl.buf.Visual() != vim.VisualNone:
				card.Border(2, spec.StatusVisual)
			default:
				card.Border(2, spec.FocusNormal)
			}
		}
	}

	card.Children(func() {
		if app.vimEnabled && inComposer && !isInsert {
			ui.Row(c.Key("composer-modal-bar")).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				var pillBg ui.Color
				var hintText string
				switch {
				case mode == vim.ModeVisual || ctrl.buf.Visual() != vim.VisualNone:
					pillBg = spec.StatusVisual
					hintText = m.ComposerHintVisual()
				case mode == vim.ModeOpPending || ctrl.buf.PendingOp() != "":
					pillBg = spec.FocusNormal
					pendingStr := ctrl.buf.PendingDisplay()
					if pendingStr == "" {
						pendingStr = "op"
					}
					hintText = m.ComposerHintOpPending(pendingStr)
				default:
					pillBg = spec.FocusNormal
					upKey := formatComposerUpHintKey(app.vim.Leader(), app.vim.Preset())
					hintText = m.ComposerHintModal(upKey, app.vim.InsertHintKey())
				}

				ui.Text(c, hintText).
					Key("composer-modal-hint").
					Role(ui.RoleStatus).
					FontSize(11).
					Bold().
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(ContrastInk(pillBg)).
					Background(pillBg).
					Padding(2, 8).
					Radius(999)

				ui.Spacer(c)

				if mode == vim.ModeNormal && ctrl.buf.Visual() == vim.VisualNone && ctrl.buf.PendingOp() == "" {
					if ui.Button(c.Key("btn-composer-enter-insert"), m.ComposerEnterInsertBtn(app.vim.InsertHintKey())).
						KeepFocus().
						Shrink(0).
						Padding(2, 8).
						Clicked() {
						app.enterComposerInsert("i")
						isInsert = true
						ctrl.syncBeforeComposerBuild(spec, m.ComposerPlaceholder(), m.ComposerSend())
					}
				}
			})
		}

		editorEl := ctrl.buildView(c, "composer-input").
			Height(editorH).
			FillWidth()
		if editorEl.PressedInside() && (!inComposer || (!app.vimEnabled && !isInsert)) {
			app.enterComposerInsert("i")
		}

		// Bottom composer controls: quiet leading hint/IME on the left, Zeron 28x28
		// circular monochrome action button(s) anchored cleanly to the right.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(Space2).Children(func() {
			syncing := app.isActiveHostSyncing()
			running := app.isThreadRunning(th)
			starting := app.sessionCreateInFlight
			hasDraft := strings.TrimSpace(app.composerDraft) != ""
			hideEnterHint := app.vimEnabled && inComposer && (mode == vim.ModeVisual || mode == vim.ModeOpPending || ctrl.buf.Visual() != vim.VisualNone || ctrl.buf.PendingOp() != "")

			ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(SpaceTight).Children(func() {
				if starting {
					startHarness := app.draftStartingHarness
					if startHarness == "" {
						startHarness = app.effectiveComposerHarness()
					}
					ui.Text(c, m.ComposerStartingSession(string(startHarness))).
						Key("composer-starting-status").
						Role(ui.RoleStatus).
						FontSize(11).
						Bold().
						SingleLine().
						TruncateMiddle().
						MinWidth(0).
						TextColor(t.Accent).
						Background(t.Accent.Alpha(0.14)).
						Padding(SpaceHair, Space2).
						Radius(RadiusPill)
				} else if !hideEnterHint && !running && (centerW == 0 || centerW >= 660) {
					ui.Text(c, m.ComposerEnterHintSend()).
						FontSize(11).
						SingleLine().
						MinWidth(0).
						TextColor(t.TextMuted)
				}

				if app.vimEnabled && isInsert && app.vim.IsASCIIGuardActive() {
					ui.Text(c, m.ImeCapsuleGuard()).
						Key("ime-ascii-guard-pill").
						Role(ui.RoleStatus).
						FontSize(11).
						Shrink(0).
						TextColor(t.Accent).
						Background(t.Accent.Alpha(0.14)).
						Padding(SpaceHair, Space2).
						Radius(RadiusPill)
				}
			})

			ui.Row(c).AlignItems(ui.Center).Gap(Space2).Shrink(0).Children(func() {
				if running && th != nil {
					canCancel := th.Capabilities.SupportsCancel
					stopEnabled := canCancel && !syncing
					stopTip := m.ComposerStop()
					switch {
					case syncing:
						stopTip = m.TooltipSyncingBlocked()
					case !canCancel:
						stopTip = m.TooltipUnsupportedCancel()
					}

					// Zeron stopping() state: when running with an empty draft, the
					// primary 28x28 monochrome circle morphs cleanly into Stop
					// (10x10 rounded-3px square inside the circle).
					if !hasDraft {
						stopBtn := zeronComposerPrimaryCircle(c, spec, "btn-stop-turn", m.ComposerStop(), stopTip, !stopEnabled, func(ink ui.Color) {
							ui.Box(c).Size(10, 10).Radius(3).Background(ink)
						})
						if stopBtn.Clicked() && stopEnabled {
							_ = reg.Execute(vim.ActionTurnStop, nil)
						}
						return
					}

					// Running with a non-empty draft: quiet secondary Stop circle beside
					// a labeled Zeron primary pill (Steer or Queue) so the user can tell
					// Steer vs Queue vs idle Send apart without hovering.
					stopBtn := zeronComposerSecondaryCircle(c, spec, t, "btn-stop-turn", m.ComposerStop(), stopTip, !stopEnabled, true, func(ink ui.Color) {
						ui.Box(c).Size(10, 10).Radius(3).Background(ink)
					})
					if stopBtn.Clicked() && stopEnabled {
						_ = reg.Execute(vim.ActionTurnStop, nil)
					}

					canSteer := th.Capabilities.CanSteer
					steerKey := actionKeycap(app, vim.ActionComposerSteer)
					queueKey := actionKeycap(app, vim.ActionComposerQueue)
					queueTip := m.ComposerQueue()
					if queueKey != "" {
						queueTip = m.ComposerQueueTooltip(queueKey)
					}
					if syncing {
						queueTip = m.TooltipSyncingBlocked()
					}

					if canSteer {
						queueDisabled := syncing
						queueBtn := zeronComposerSecondaryPill(c, spec, t, "btn-queue-turn", m.ComposerQueue(), queueTip, queueDisabled)
						if queueBtn.Clicked() && !queueDisabled {
							_ = reg.Execute(vim.ActionComposerQueue, nil)
						}

						steerTip := m.ComposerSteerTooltip(steerKey)
						if syncing {
							steerTip = m.TooltipSyncingBlocked()
						}
						steerDisabled := syncing
						steerBtn := zeronComposerPrimaryPill(c, spec, "btn-send-turn", m.ComposerSteer(), steerTip, steerDisabled, func(ink ui.Color) {
							ui.Text(c, m.ComposerSteer()).FontSize(12).FontWeight(500).SingleLine().TextColor(ink)
							ui.Icon(c, iconArrowUp).Size(14, 14).Shrink(0).TextColor(ink)
						})
						if steerBtn.Clicked() && !steerDisabled {
							_ = reg.Execute(vim.ActionComposerSteer, nil)
						}
					} else {
						queueDisabled := syncing
						sendAfterTurnTip := m.ComposerSendAfterTurnTooltip("Enter")
						if syncing {
							sendAfterTurnTip = m.TooltipSyncingBlocked()
						}
						queueBtn := zeronComposerPrimaryPill(c, spec, "btn-queue-turn", m.ComposerQueue(), sendAfterTurnTip, queueDisabled, func(ink ui.Color) {
							ui.Text(c, m.ComposerQueue()).FontSize(12).FontWeight(500).SingleLine().TextColor(ink)
							ui.Icon(c, iconArrowUp).Size(14, 14).Shrink(0).TextColor(ink)
						})
						if queueBtn.Clicked() && !queueDisabled {
							_ = reg.Execute(vim.ActionComposerSubmit, nil)
						}
					}
					return
				}

				startHarness := app.draftStartingHarness
				if startHarness == "" {
					startHarness = app.effectiveComposerHarness()
				}
				sendTip := m.ComposerSendTooltip()
				sendLabel := m.ComposerSend()
				switch {
				case syncing:
					sendTip = m.TooltipSyncingBlocked()
				case starting:
					sendTip = m.ComposerStartingSession(string(startHarness))
					sendLabel = sendTip
				}
				sendDisabled := !hasDraft || syncing || starting
				animateLoader := app.shouldAnimateThinking(c)
				reduceMotion := c.Preferences().ReduceMotion
				strokeW := GlyphStrokeWeight(!spec.Dark)
				sendBtn := zeronComposerPrimaryCircle(c, spec, "btn-send-turn", sendLabel, sendTip, sendDisabled, func(ink ui.Color) {
					if starting {
						ui.Box(c.Key("btn-send-turn-loader")).Size(14, 14).Draw(func(p *ui.Painter, r ui.Rect) {
							drawThinkingWeaveLoader(p, r, ink, ink.Alpha(0.55), strokeW, animateLoader, reduceMotion, false)
						})
						return
					}
					ui.Icon(c, iconArrowUp).Size(14, 14).TextColor(ink)
				})
				if sendBtn.Clicked() && !sendDisabled {
					_ = reg.Execute(vim.ActionComposerSubmit, nil)
				}
			})
		})
	})

	app.renderComposerAutocompleteOverlay(c, spec, card, th, dockW)
}

// renderComposerFooter renders Zeron's quiet single-row footer bar beneath the composer pill:
// Left: [Access + Plan] [Host › Project › Branch (Place)] [optional shared warning] | Right: [Provider · Model · Effort]
func (app *App) renderComposerFooter(c *ui.Context, spec ThemeSpec, th *threadItem) {
	if th == nil && app.activeProject() == nil {
		return
	}
	winW, _ := c.Size()
	centerW := app.estimatedCenterWidth(winW)
	compact := (winW > 0 && winW < 1080) || (centerW > 0 && centerW < 560)
	ultraCompact := centerW > 0 && centerW < 450

	ui.Row(c.Key("composer-footer")).
		FillWidth().
		Padding(0, Space1).
		Gap(Space1).
		AlignItems(ui.Center).
		Children(func() {
			ui.Row(c.Key("composer-footer-left")).
				Grow(1).
				MinWidth(0).
				AlignItems(ui.Center).
				Gap(Space1).
				Children(func() {
					app.renderAccessChipAndPopover(c, spec, th, compact)
					app.renderWhereChipAndPopover(c, spec, th, centerW, compact, ultraCompact)
				})

			ui.Row(c.Key("composer-footer-right")).
				Shrink(0).
				AlignItems(ui.Center).
				Children(func() {
					app.renderModelPickerChipAndPopover(c, spec, th, compact, ultraCompact)
				})
		})
}

func (app *App) activeTimelineSearchQuery() string {
	if app.timelineSearchOpen {
		return strings.TrimSpace(app.timelineSearchQuery)
	}
	return strings.TrimSpace(app.timelineSearchConfirmed)
}

func findCaseInsensitiveRanges(text, query string) [][2]int {
	qTrim := strings.TrimSpace(query)
	if text == "" || qTrim == "" {
		return nil
	}
	qRunes := []rune(qTrim)
	for i, r := range qRunes {
		qRunes[i] = unicode.ToLower(r)
	}
	tRunes := make([]rune, 0, len(text))
	byteOffsets := make([]int, 0, len(text)+1)
	for idx, r := range text {
		tRunes = append(tRunes, r)
		byteOffsets = append(byteOffsets, idx)
	}
	byteOffsets = append(byteOffsets, len(text))

	qLen := len(qRunes)
	if qLen == 0 || len(tRunes) < qLen {
		return nil
	}

	var ranges [][2]int
	for i := 0; i+qLen <= len(tRunes); {
		matched := true
		for j := 0; j < qLen; j++ {
			if unicode.ToLower(tRunes[i+j]) != qRunes[j] {
				matched = false
				break
			}
		}
		if matched {
			ranges = append(ranges, [2]int{byteOffsets[i], byteOffsets[i+qLen]})
			i += qLen
		} else {
			i++
		}
	}
	return ranges
}

func renderSearchHighlightedRich(c *ui.Context, spec ThemeSpec, text, query string, baseColor ui.Color) bool {
	ranges := findCaseInsensitiveRanges(text, query)
	if len(ranges) == 0 {
		return false
	}
	var spans []ui.Span
	pos := 0
	for _, rg := range ranges {
		start, end := rg[0], rg[1]
		if start > pos {
			spans = append(spans, ui.Span{
				Text:  text[pos:start],
				Color: baseColor,
			})
		}
		if end > start {
			spans = append(spans, ui.Span{
				Text:       text[start:end],
				Color:      baseColor,
				Background: spec.SearchHighlightBg,
				Weight:     700,
				Underline:  true,
				Radius:     3,
				PaddingX:   2,
			})
		}
		pos = end
	}
	if pos < len(text) {
		spans = append(spans, ui.Span{
			Text:  text[pos:],
			Color: baseColor,
		})
	}
	ui.RichText(c, spans...).Selectable()
	return true
}

func collapseInlineWhitespace(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				sb.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		sb.WriteRune(r)
	}
	return strings.TrimSpace(sb.String())
}

func extractSearchMatchSnippet(text, query string, contextRunes int) (pre, matched, post string, ok bool) {
	cleaned := collapseInlineWhitespace(text)
	ranges := findCaseInsensitiveRanges(cleaned, query)
	if len(ranges) == 0 {
		ranges = findCaseInsensitiveRanges(text, query)
		if len(ranges) == 0 {
			return "", "", "", false
		}
		cleaned = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
		ranges = findCaseInsensitiveRanges(cleaned, query)
		if len(ranges) == 0 {
			return "", "", "", false
		}
	}
	startByte, endByte := ranges[0][0], ranges[0][1]
	beforeRunes := []rune(cleaned[:startByte])
	matchRunes := []rune(cleaned[startByte:endByte])
	afterRunes := []rune(cleaned[endByte:])

	half := max(8, contextRunes/2)
	if len(beforeRunes) > half {
		pre = "…" + string(beforeRunes[len(beforeRunes)-half:])
	} else {
		pre = string(beforeRunes)
	}
	matched = string(matchRunes)
	if len(afterRunes) > half {
		post = string(afterRunes[:half]) + "…"
	} else {
		post = string(afterRunes)
	}
	return pre, matched, post, true
}

func (app *App) renderAssistantSearchSnippetPill(c *ui.Context, spec ThemeSpec, msg *timelineMessage, query string) {
	pre, matched, post, ok := extractSearchMatchSnippet(msg.Content, query, 48)
	if !ok && msg.ThoughtOpen && msg.ThoughtText != "" {
		pre, matched, post, ok = extractSearchMatchSnippet(msg.ThoughtText, query, 48)
	}
	if !ok {
		return
	}
	t := c.Theme()
	m := app.msgs()
	sentinel := "\x00"
	tmpl := m.TimelineSearchMatchSnippet(sentinel)
	labelPre, labelPost, hasSentinel := strings.Cut(tmpl, sentinel)
	if !hasSentinel {
		labelPre = tmpl
	}

	var spans []ui.Span
	if labelPre != "" {
		spans = append(spans, ui.Span{
			Text:   labelPre,
			Color:  t.TextMuted,
			Weight: 600,
		})
	}
	if pre != "" {
		spans = append(spans, ui.Span{
			Text:  pre,
			Color: t.TextMuted,
		})
	}
	spans = append(spans, ui.Span{
		Text:       matched,
		Color:      t.Text,
		Background: spec.SearchHighlightBg,
		Weight:     700,
		Underline:  true,
		Radius:     3,
		PaddingX:   2,
	})
	if post != "" {
		spans = append(spans, ui.Span{
			Text:  post,
			Color: t.TextMuted,
		})
	}
	if labelPost != "" {
		spans = append(spans, ui.Span{
			Text:   labelPost,
			Color:  t.TextMuted,
			Weight: 600,
		})
	}

	ui.Row(c.Key(fmt.Sprintf("timeline-search-hit-%d", msg.ID))).
		Role(ui.RoleStatus).
		Padding(3, 8).
		Radius(6).
		Background(t.Surface).
		Border(1, t.Border).
		AlignItems(ui.Center).
		MaxWidth(740).
		Children(func() {
			ui.RichText(c, spans...).
				FontSize(11).
				SingleLine().
				TruncateMiddle().
				MinWidth(0)
		})
}

func formatComposerUpHintKey(leader string, preset vim.Preset) string {
	dirKey := "k"
	if preset == vim.PresetColemakNEUI {
		dirKey = "u"
	}
	ldr := strings.TrimSpace(leader)
	if ldr == "" {
		ldr = "<Space>"
	}
	if strings.EqualFold(ldr, "<Space>") {
		return "Space+" + dirKey
	}
	if strings.HasPrefix(ldr, "<") && strings.HasSuffix(ldr, ">") && len(ldr) > 2 {
		return ldr[1:len(ldr)-1] + "+" + dirKey
	}
	return ldr + dirKey
}

func isWideRune(r rune) bool {
	if r < 0x1100 {
		return false
	}
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x3FFFD)
}

func displayColumns(line string) int {
	cols := 0
	for _, r := range line {
		switch {
		case r == '\t':
			cols += 4
		case isWideRune(r):
			cols += 2
		default:
			cols++
		}
	}
	return cols
}

// Timeline focus marker geometry (signoff 5.2): a short tick in the 8px left
// slot of each message column, aligned with the message's first line.
const (
	timelineFocusSlotW float32 = 8
	timelineFocusTickW float32 = 3
	timelineFocusTickH float32 = 16
	// timelineTurnRailMinMsgs is the minimum conversation length before the
	// right-side turn rail appears (and only when the list can scroll).
	timelineTurnRailMinMsgs = 6
)

// timelineFocusTickOffset returns the tick's Y offset inside the message
// column: assistant replies start with the fixed 20px meta row, user bubbles
// with a 10px top padding before their first text line.
func timelineFocusTickOffset(role protocol.MessageRole) float32 {
	if role == protocol.RoleUser {
		return 10 + 1
	}
	return (assistantMetaRowH - timelineFocusTickH) / 2
}

func timelineShowsTurnRail(msgCount int, scrollMaxY float32) bool {
	return msgCount >= timelineTurnRailMinMsgs && scrollMaxY > 0
}

// renderTimelineTurnRail draws the long-conversation minimap on the right,
// next to the scrollbar track. Ticks are monochrome; only the current turn
// uses Accent.
func (app *App) renderTimelineTurnRail(c *ui.Context, spec ThemeSpec, msgs []*timelineMessage) {
	t := c.Theme()
	m := app.msgs()
	railGap := Space1
	baseTickH := float32(6)
	asstTickH := float32(9)
	curTickH := float32(14)
	switch {
	case len(msgs) > 60:
		railGap, baseTickH, asstTickH, curTickH = 1, 2, 3, 6
	case len(msgs) > 24:
		railGap, baseTickH, asstTickH, curTickH = SpaceHair, 3, 5, 8
	}
	idle := t.TextMuted.Alpha(0.38)
	ui.Column(c.Key("timeline-turn-rail")).
		Width(12).
		FillHeight().
		Clip().
		Padding(Space4, SpaceHair, Space4, 0).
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
				tickW := float32(2)
				tickH := baseTickH
				tickCol := idle
				if msg.Role == protocol.RoleAssistant {
					tickH = asstTickH
				}
				if isCurrent {
					tickW = 3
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
					app.syncFocusToViewport = false
					app.timelinePinToLatest = false
					app.timelineProgrammaticScroll = true
					if i == len(msgs)-1 {
						app.timelineScrollDetached = false
						app.timelineList.ScrollToEnd()
					} else {
						app.timelineScrollDetached = true
						app.timelineList.HoldPlace()
						app.timelineList.ScrollIntoView(i)
					}
					if !app.vimEnabled {
						app.blurWorkspaceRootFocus(vim.CtxTimeline)
					} else {
						app.returnToNormalFocus(vim.CtxTimeline)
					}
				}
			}
		})
}

// renderInlineDisclosure is the shared quiet disclosure primitive used by the
// work-log summary (and mirrored by the thinking meta row): 12px muted text
// ending in › / ⌄, its text optically flush with the reply body (the hover
// background bleeds left through a negative margin). It returns true when
// clicked.
func (app *App) renderInlineDisclosure(c *ui.Context, spec ThemeSpec, key, label string, expanded, clickable bool) bool {
	t := c.Theme()
	arrow := "›"
	if expanded {
		arrow = "⌄"
	}
	row := ui.Row(c.Key(key)).
		Label(label).
		Height(assistantMetaRowH).
		Padding(0, SpaceTight).
		Margin(0, 0, 0, -SpaceTight).
		Gap(Space1).
		Radius(RadiusSM).
		AlignItems(ui.Center).
		AlignSelf(ui.Start).
		Transition(transitionInteractiveColors())
	if clickable {
		row.Role(ui.RoleButton).
			Expanded(expanded).
			Focusable().
			KeepFocus().
			TabStop(false).
			Cursor(ui.CursorPointer)
		switch {
		case row.Pressed():
			row.Background(spec.Tokens.MenuSelectedBg)
		case row.Hovered():
			row.Background(t.SurfaceHover)
		}
	}
	row.Children(func() {
		ui.Text(c, label).
			FontSize(12).
			FontFeatures("tnum").
			SingleLine().
			TruncateMiddle().
			MinWidth(0).
			TextColor(t.TextMuted)
		if clickable {
			ui.Text(c, arrow).FontSize(12).SingleLine().Shrink(0).TextColor(t.TextMuted)
		}
	})
	return clickable && row.Clicked()
}
