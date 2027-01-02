package gui

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderChatHeader(_ ThemeSpec) {
	c := ui.Current()
	reg := app.vim.Registry()
	pillRadius := NestedRadius(RadiusCard, SpaceSnug)

	// Keep app.titleEditDraft synchronized with the active thread's title and
	// process pending keyboard-initiated inline renames outside the View body.
	type titleSyncKey struct {
		threadID string
		title    string
		editing  bool
		pending  bool
	}
	ui.Watch(func() titleSyncKey {
		ensureString(&app.activeThreadIDSig).Get()
		app.shellRev.Get()
		app.sidebarRev.Get()
		app.timelineRev.Get()
		app.vimRev.Get()
		cur := app.activeThread()
		tid, ttl := "", ""
		if cur != nil {
			tid, ttl = cur.ID, cur.Title
		}
		return titleSyncKey{
			threadID: tid,
			title:    ttl,
			editing:  app.titleEditActive,
			pending:  app.renameFocusPending,
		}
	}, func(cur, _ titleSyncKey) {
		draft := ensureString(&app.titleEditDraft)
		if cur.pending && cur.threadID != "" {
			app.renameFocusPending = false
			app.titleEditActive = true
			app.titleEditOrig = cur.title
			draft.Set(cur.title)
			app.vim.SetMode(vim.ModeInsert)
			app.vim.SetContext(vim.CtxChat)
			app.notifyVim()
			app.notifyShell()
			if app.titleWrapHandle.Valid() {
				app.titleWrapHandle.Focus()
			}
			return
		}
		if !cur.editing && draft.Peek() != cur.title {
			draft.Set(cur.title)
		}
	})

	centerWidthFn := func() float32 {
		app.shellRev.Get()
		return app.estimatedCenterWidth(c.Size().Get().Width)
	}
	isNarrowCenter := func() bool {
		cw := centerWidthFn()
		return cw > 0 && cw < 520
	}
	isCompactCenter := func() bool {
		cw := centerWidthFn()
		return cw > 0 && cw < 420
	}
	isTightCenter := func() bool {
		cw := centerWidthFn()
		return cw > 0 && cw < 380
	}
	headerBtnPadH := func() float32 {
		if isTightCenter() {
			return SpaceTight
		}
		return Space2
	}

	renderHostStatusPills := func(reconnectTimeout time.Duration) {
		ui.Dynamic(func() {
			ensureString(&app.activeThreadIDSig).Get()
			app.shellRev.Get()
			app.sidebarRev.Get()
			app.timelineRev.Get()
			app.themeRev.Get()
			spec := app.currentTheme()
			m := app.msgs()
			if hs, ok := app.activeHostState(); ok {
				if statusPill, pillCol, clickable := app.hostBannerBadge(spec, hs); statusPill != "" {
					if clickable && app.pool != nil {
						hid := hs.Host.ID
						isLocal := isLocalHostState(hs)
						ui.Button(statusPill).Key("btn-header-reconnect").
							KeepFocus().
							Style(
								style.TextColor(pillCol),
								style.Background(pillCol.Alpha(0.14)),
								style.Padding(SpaceHair, SpaceTight),
								style.Radius(pillRadius),
							).
							OnClick(func() {
								if isLocal {
									app.retryLocalConnect()
									return
								}
								app.beginHostSync(hid)
								app.bgWG.Add(1)
								go func() {
									defer app.bgWG.Done()
									defer func() {
										app.endHostSync(hid)
										app.poolDirty.Store(true)
										app.invalidateUI()
									}()
									ctx, cancel := context.WithTimeout(app.bgCtx, reconnectTimeout)
									defer cancel()
									if err := app.pool.ConnectHost(ctx, hid); err != nil {
										app.enqueueActionError(err)
									} else {
										app.refreshHostWorkspace(app.bgCtx, hid)
									}
								}()
							})
					} else {
						ui.Text(statusPill).
							Key("header-sync-pill").
							Role(ui.RoleStatus).
							Style(
								style.FontSize(11),
								style.FontWeight(style.Bold),
								style.SingleLine(true),
								style.TextColor(pillCol),
								style.Background(pillCol.Alpha(0.14)),
								style.Padding(SpaceHair, SpaceTight),
								style.Radius(pillRadius),
							)
					}
				}
			} else if app.pool != nil && !app.hasLivePoolHost("host-local") && app.localConnectErrorText() != "" {
				col := spec.BadgeDeletion
				ui.Button(m.HostPhaseDisconnected()+" · "+m.RemoteReconnectAction()).
					Key("header-offline-pill").
					KeepFocus().
					Disabled(app.isLocalConnecting()).
					Style(
						style.FontSize(11),
						style.TextColor(col),
						style.Background(col.Alpha(0.14)),
						style.Padding(SpaceHair, SpaceTight),
						style.Radius(pillRadius),
					).
					OnClick(func() {
						app.retryLocalConnect()
					})
			}
		})
	}

	commitTitleEdit := func(newTitle string) {
		app.titleEditActive = false
		if cur := app.activeThread(); cur != nil {
			cur.Title = newTitle
			app.renameActiveSession(cur)
			ensureString(&app.titleEditDraft).Set(cur.Title)
		}
		if app.vim.Mode() == vim.ModeInsert && !app.composerHandle.Focused() {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
		app.notifyShell()
		app.notifySidebar()
	}

	cancelTitleEdit := func() {
		app.titleEditActive = false
		if cur := app.activeThread(); cur != nil {
			if app.titleEditOrig != "" {
				cur.Title = app.titleEditOrig
			}
			ensureString(&app.titleEditDraft).Set(cur.Title)
		}
		if app.vim.Mode() == vim.ModeInsert && !app.composerHandle.Focused() {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
		app.notifyShell()
		app.notifySidebar()
	}

	ui.Row().Key("chat-header").
		Style(
			style.Width(style.Fill),
			style.Align(style.Center),
			style.Dynamic(func() style.Attr {
				app.shellRev.Get()
				app.themeRev.Get()
				app.vimRev.Get()
				spec := app.currentTheme()
				winW := c.Size().Get().Width
				cw := app.estimatedCenterWidth(winW)
				tight := cw > 0 && cw < 380

				tb := computeTitleBarClearance(c.TitleBar().Get())
				centerFocused := app.vimEnabled &&
					(app.vim.Mode() == vim.ModeNormal || app.vim.Mode() == vim.ModeVisual || app.vim.Mode() == vim.ModeOpPending) &&
					(app.vim.Context() == vim.CtxChat || app.vim.Context() == vim.CtxTimeline)
				borderW, borderCol := paneFocusHeaderBorder(spec, centerFocused && !app.usesInsetCardChrome(tb))

				headerPadH := float32(14)
				headerGap := Space2
				if tight {
					headerPadH = Space2
					headerGap = Space1
				}
				shellPad := app.shellOuterInsets(tb)
				padLeft := headerPadH
				if !app.sidebarOpen {
					padLeft = titleBarEdgePad(headerPadH, tb.Left, shellPad.Left)
				}
				padRight := headerPadH
				if !app.rightPanelOpen {
					padRight = titleBarEdgePad(headerPadH, tb.Right, shellPad.Right)
				}

				return style.Of(
					style.Height(tb.Height),
					style.Padding(0, padRight, 0, padLeft),
					style.Gap(headerGap),
					style.Background(spec.HeaderBg),
					style.BorderColor(borderCol),
					style.BorderWidth(0, 0, borderW, 0),
				)
			}),
		).
		DragWindow().
		Children(func() {
			ui.Show(func() bool {
				app.shellRev.Get()
				return !app.sidebarOpen
			}, func() {
				ui.Button("").Key("btn-expand-sidebar").
					Label(func() string {
						app.themeRev.Get()
						return app.msgs().HeaderToggleSidebar()
					}).
					KeepFocus().
					Style(style.Padding(func() style.Edges {
						return style.Pad(Space1, headerBtnPadH())
					})).
					Children(func() {
						ui.Icon(iconPanelLeft).Style(style.Width(16), style.Height(16))
					}).
					OnClick(func() {
						_ = reg.Execute(vim.ActionToggleSidebar, nil)
					})
			})

			type headerTargetKey struct {
				hasThread  bool
				threadID   string
				hasProject bool
				projectID  string
			}
			ui.DynamicOn(func() headerTargetKey {
				ensureString(&app.activeThreadIDSig).Get()
				app.shellRev.Get()
				app.sidebarRev.Get()
				if cur := app.activeThread(); cur != nil {
					return headerTargetKey{hasThread: true, threadID: cur.ID}
				}
				if pg := app.activeProject(); pg != nil {
					return headerTargetKey{hasProject: true, projectID: pg.ID}
				}
				return headerTargetKey{}
			}, func(k headerTargetKey) {
				if k.hasThread {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(SpaceTight)).Children(func() {
						ui.Show(func() bool { return !isCompactCenter() }, func() {
							ui.Text(func() string {
								app.sidebarRev.Get()
								app.timelineRev.Get()
								if cur := app.activeThread(); cur != nil {
									return cur.ProjectName + " /"
								}
								return ""
							}).Style(style.FontSize(13), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
						})

						ui.Show(func() bool {
							app.shellRev.Get()
							app.vimRev.Get()
							return app.titleEditActive
						}, func() {
							draft := ensureString(&app.titleEditDraft)
							inp := ui.TextInput(draft).
								OnTextKey(func(tk ui.TextKey) bool {
									if tk.Key == ui.KeyEscape && tk.Mods == 0 {
										cancelTitleEdit()
										return true
									}
									if tk.Key == ui.KeyEnter && tk.Mods == 0 {
										draft.Set(tk.Text())
										commitTitleEdit(tk.Text())
										return true
									}
									return false
								}).
								OnSubmit(func() {
									commitTitleEdit(draft.Peek())
								}).
								Key("thread-title-"+k.threadID).
								Ref(&app.titleWrapHandle).
								AutoFocus().
								Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1))
							inp.OnFocus(func(in bool) {
								if !in && app.titleEditActive {
									commitTitleEdit(draft.Peek())
								}
							})
						}, func() {
							draft := ensureString(&app.titleEditDraft)
							titleBox := ui.Box().
								Key("thread-title-"+k.threadID).
								DragWindow().
								OnWindowDoubleClick(func() {
									if cur := app.activeThread(); cur != nil {
										app.titleEditOrig = cur.Title
										draft.Set(cur.Title)
									}
									app.titleEditActive = true
									app.vim.SetMode(vim.ModeInsert)
									app.vim.SetContext(vim.CtxChat)
									app.notifyVim()
									app.notifyShell()
								}).
								Style(style.MinWidth(0), style.Align(style.Center))
							titleBox.Children(func() {
								ui.Text(draft).
									Style(style.FontSize(13), style.FontWeight(style.Bold), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text)).
									TruncateMiddle()
							})
						})

						type parentPillState struct {
							parentID     string
							parentHostID string
							parentLabel  string
							exists       bool
						}
						ui.DynamicOn(func() parentPillState {
							app.sidebarRev.Get()
							app.timelineRev.Get()
							app.shellRev.Get()
							cur := app.activeThread()
							if cur == nil || strings.TrimSpace(cur.ParentSessionID) == "" || isTightCenter() {
								return parentPillState{}
							}
							_, label, exists := app.resolveParentThread(cur)
							return parentPillState{
								parentID:     strings.TrimSpace(cur.ParentSessionID),
								parentHostID: cur.HostID,
								parentLabel:  label,
								exists:       exists,
							}
						}, func(ps parentPillState) {
							if ps.parentID == "" {
								return
							}
							btn := ui.ButtonBase().Key("btn-thread-parent-"+ps.parentID).
								Role(ui.RoleButton).
								KeepFocus().
								Disabled(!ps.exists).
								DimDisabled(false).
								Label(func() string {
									app.themeRev.Get()
									m := app.msgs()
									if ps.exists {
										return m.ThreadParentTooltip(ps.parentLabel)
									}
									return m.ThreadParentBadge(ps.parentLabel) + " · " + m.PeerCardJumpTargetClosed()
								}).
								Tooltip(func() string {
									app.themeRev.Get()
									m := app.msgs()
									if ps.exists {
										return m.ThreadParentTooltip(ps.parentLabel)
									}
									return m.PeerCardJumpTargetClosed()
								}).
								Style(
									style.NoShrink(true),
									style.MaxWidth(190),
									style.Align(style.Center),
									style.Gap(Space1),
									style.Padding(SpaceHair, SpaceTight),
									style.Radius(pillRadius),
									transitionInteractiveColors().attr(),
									style.Dynamic(func() style.Attr {
										app.themeRev.Get()
										spec := app.currentTheme()
										if !ps.exists {
											return style.Of(
												style.Background(spec.Tokens.TrayBg),
												style.BorderWidth(1),
												style.BorderColor(spec.Tokens.HairlineBorder),
											)
										}
										col := spec.Tokens.StatusPlan
										return style.Of(
											style.Cursor(style.CursorPointer),
											style.Background(col.Alpha(0.14)),
											style.BorderWidth(1),
											style.BorderColor(col.Alpha(0.35)),
											style.Hover(
												style.BorderColor(col.Alpha(0.65)),
											),
										)
									}),
								)
							btn.Children(func() {
								inkFn := func() style.Color {
									app.themeRev.Get()
									spec := app.currentTheme()
									if !ps.exists {
										return spec.UI.TextMuted
									}
									return spec.Tokens.StatusPlan
								}
								ui.Text("↳").Style(
									style.FontSize(11),
									style.FontWeight(600),
									style.SingleLine(true),
									style.NoShrink(true),
									style.TextColor(inkFn),
								)
								ui.Text(func() string {
									app.themeRev.Get()
									return app.msgs().ThreadParentBadge(ps.parentLabel)
								}).Style(
									style.FontSize(11),
									style.FontWeight(500),
									style.SingleLine(true),
									style.MinWidth(0),
									style.TextColor(inkFn),
								).TruncateMiddle()
							})
							if ps.exists {
								targetHostID := ps.parentHostID
								targetSID := ps.parentID
								btn.OnClick(func() {
									_ = reg.Execute(actionPeerJumpToThread, map[string]string{
										"host_id":    targetHostID,
										"session_id": targetSID,
									})
								})
							}
						})

						ui.Show(func() bool { return !isNarrowCenter() }, func() {
							ui.Text(func() string {
								app.sidebarRev.Get()
								app.timelineRev.Get()
								if cur := app.activeThread(); cur != nil {
									return "[" + cur.HostCapsule + "]"
								}
								return ""
							}).Style(
								style.FontSize(11),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(style.Palette.Accent),
								style.Background(style.Palette.Accent.Alpha(0.14)),
								style.Padding(SpaceHair, SpaceTight),
								style.Radius(pillRadius),
							)
						})

						renderHostStatusPills(8 * time.Second)

						ui.Show(func() bool {
							app.sidebarRev.Get()
							app.timelineRev.Get()
							cur := app.activeThread()
							return cur != nil && !isThreadRunningItem(cur) && threadHasBackgroundActivity(cur)
						}, func() {
							ui.Text(func() string {
								return app.msgs().HeaderBackgroundBadge()
							}).Key("chat-header-bg-badge").
								Style(
									style.FontSize(11),
									style.FontWeight(style.Medium),
									style.SingleLine(true),
									style.NoShrink(true),
									style.TextColor(func() style.Color {
										app.themeRev.Get()
										return app.currentTheme().Tokens.StatusBackground
									}),
									style.Background(func() style.Color {
										app.themeRev.Get()
										return app.currentTheme().Tokens.StatusBackground.Alpha(0.14)
									}),
									style.Padding(SpaceHair, SpaceTight),
									style.Radius(pillRadius),
								)
						})
					})
					return
				}

				if k.hasProject {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(SpaceTight)).Children(func() {
						ui.Show(func() bool { return !isCompactCenter() }, func() {
							ui.Text(func() string {
								app.sidebarRev.Get()
								if pg := app.activeProject(); pg != nil {
									return pg.Name + " /"
								}
								return ""
							}).Style(style.FontSize(13), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
						})

						ui.Text(func() string {
							app.sidebarRev.Get()
							app.themeRev.Get()
							if isCompactCenter() {
								if pg := app.activeProject(); pg != nil {
									return pg.Name
								}
							}
							return app.msgs().HeaderDraftThread()
						}).Style(style.FontSize(13), style.FontWeight(style.Bold), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text)).
							TruncateMiddle()

						ui.Show(func() bool {
							app.sidebarRev.Get()
							pg := app.activeProject()
							return !isNarrowCenter() && pg != nil && pg.HostCapsule != ""
						}, func() {
							ui.Text(func() string {
								app.sidebarRev.Get()
								if pg := app.activeProject(); pg != nil {
									return "[" + pg.HostCapsule + "]"
								}
								return ""
							}).Style(
								style.FontSize(11),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(style.Palette.Accent),
								style.Background(style.Palette.Accent.Alpha(0.14)),
								style.Padding(SpaceHair, SpaceTight),
								style.Radius(pillRadius),
							)
						})

						renderHostStatusPills(15 * time.Second)
					})
					return
				}

				ui.Spacer()
			})

			app.renderHeaderWideReadingBtn(isNarrowCenter)

			ui.Show(func() bool {
				app.shellRev.Get()
				app.sidebarRev.Get()
				app.timelineRev.Get()
				app.diffRev.Get()
				app.overlayRev.Get()
				if !app.activeProjectIsGit() {
					return false
				}
				open := ensureBool(&app.commitPopoverOpen).Get()
				cur := app.activeThread()
				return cur != nil && (cur.Additions > 0 || cur.Deletions > 0 || app.mergeConflict != nil || open || (cur.SourceBranch() != "" && cur.SourceBranch() != app.resolveMergeTargetBranch(cur)))
			}, func() {
				// "Commit" + changed-file count badge; the +N -M totals moved to the
				// tooltip so the header no longer repeats the timeline diff summary.
				commitBtn := ui.Button("").Key("btn-commit-summary").
					Label(func() string {
						app.themeRev.Get()
						return app.msgs().HeaderCommitButton()
					}).
					Tooltip(func() string {
						app.timelineRev.Get()
						app.diffRev.Get()
						app.themeRev.Get()
						if cur := app.activeThread(); cur != nil {
							return app.msgs().HeaderCommitSummary(cur.Additions, cur.Deletions)
						}
						return ""
					}).
					KeepFocus().
					Style(
						style.Gap(SpaceTight),
						style.Align(style.Center),
						style.Padding(func() style.Edges {
							return style.Pad(Space1, headerBtnPadH())
						}),
					).
					Children(func() {
						ui.Text(func() string {
							app.themeRev.Get()
							return app.msgs().HeaderCommitButton()
						}).Style(style.FontSize(12), style.SingleLine(true))
						ui.Show(func() bool {
							app.diffRev.Get()
							return len(app.diffFiles) > 0 && !isTightCenter()
						}, func() {
							ui.Text(func() string {
								app.diffRev.Get()
								return fmt.Sprintf("%d", len(app.diffFiles))
							}).Key("btn-commit-file-count").
								Style(
									style.FontSize(10),
									style.FontFeatures("tnum"),
									style.SingleLine(true),
									style.TextColor(style.Palette.TextMuted),
									style.Background(style.Palette.TextMuted.Alpha(0.14)),
									style.Padding(0, 5),
									style.Radius(RadiusSM),
								).
								Tooltip(func() string {
									app.diffRev.Get()
									app.themeRev.Get()
									return app.msgs().TimelineFilesChangedCount(len(app.diffFiles))
								})
						})
					})
				commitBtn.OnClick(func() {
					_ = reg.Execute(vim.ActionToggleCommitPopover, nil)
				})
				app.renderCommitPopover(app.currentTheme(), commitBtn, app.activeThread())
			})

			ui.Show(func() bool {
				ensureString(&app.activeThreadIDSig).Get()
				app.shellRev.Get()
				app.sidebarRev.Get()
				return app.activeThread() != nil || app.activeProject() != nil
			}, func() {
				ui.Show(func() bool {
					ensureString(&app.activeThreadIDSig).Get()
					app.shellRev.Get()
					app.sidebarRev.Get()
					app.archivedRev.Get()
					cur := app.activeThread()
					return cur != nil && !cur.Archived
				}, func() {
					ui.Button("").Key("btn-toggle-pin").
						Label(func() string {
							ensureString(&app.activeThreadIDSig).Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							app.timelineRev.Get()
							app.themeRev.Get()
							if cur := app.activeThread(); cur != nil && cur.Pinned {
								return app.msgs().SessionActionUnpin()
							}
							return app.msgs().SessionActionPin()
						}).
						Tooltip(func() string {
							ensureString(&app.activeThreadIDSig).Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							app.timelineRev.Get()
							app.themeRev.Get()
							if cur := app.activeThread(); cur != nil && cur.Pinned {
								return app.msgs().SessionActionUnpin()
							}
							return app.msgs().SessionActionPin()
						}).
						KeepFocus().
						Style(
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Padding(func() style.Edges {
								return style.Pad(Space1, headerBtnPadH())
							}),
						).
						Children(func() {
							ui.Icon(iconPin).Style(
								style.Width(15),
								style.Height(15),
								style.TextColor(func() style.Color {
									ensureString(&app.activeThreadIDSig).Get()
									app.sidebarRev.Get()
									app.shellRev.Get()
									app.timelineRev.Get()
									app.themeRev.Get()
									if cur := app.activeThread(); cur != nil && cur.Pinned {
										return style.Palette.Accent
									}
									return style.Palette.TextMuted
								}),
							)
						}).
						OnClick(func() {
							_ = reg.Execute(vim.ActionSessionTogglePin, nil)
						})
				})
				ui.Button("").Key("btn-toggle-terminal").
					Label(func() string {
						app.themeRev.Get()
						return app.msgs().HeaderToggleTerminal()
					}).
					Tooltip(func() string {
						app.themeRev.Get()
						return app.msgs().HeaderToggleTerminal()
					}).
					KeepFocus().
					Style(
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Padding(func() style.Edges {
							return style.Pad(Space1, headerBtnPadH())
						}),
					).
					Children(func() {
						ui.Icon(iconSquareTerminal).Style(
							style.Width(15),
							style.Height(15),
							style.TextColor(style.Palette.TextMuted),
						)
					}).
					OnClick(func() {
						_ = reg.Execute(vim.ActionToggleTerminal, nil)
					})
				ui.Button("").Key("btn-toggle-right").
					Label(func() string {
						app.themeRev.Get()
						return app.msgs().HeaderToggleRightPanel()
					}).
					Tooltip(func() string {
						app.themeRev.Get()
						return app.msgs().HeaderToggleRightPanel()
					}).
					KeepFocus().
					Style(
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Padding(func() style.Edges {
							return style.Pad(Space1, headerBtnPadH())
						}),
					).
					Children(func() {
						ui.Icon(iconPanelRight).Style(
							style.Width(15),
							style.Height(15),
							style.TextColor(style.Palette.TextMuted),
						)
					}).
					OnClick(func() {
						_ = reg.Execute(vim.ActionToggleRightPanel, nil)
					})
			})
		})
}

func (app *App) renderCommitPopover(_ ThemeSpec, anchor ui.Element, _ *threadItem) {
	open := ensureBool(&app.commitPopoverOpen)
	onSignalFall(open, func() {
		if app.mergeInFlight {
			open.Set(true)
			return
		}
		app.commitInputWasFocused = false
		app.returnFocusFromComposerPopover()
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		panel.Style(transitionPopover().attr())

		validationErrFn := func() string {
			app.overlayRev.Get()
			app.diffRev.Get()
			app.themeRev.Get()
			if app.commitStrategy != "squash" {
				return ""
			}
			trimmed := strings.TrimSpace(ensureString(&app.commitMsgDraft).Get())
			if trimmed == "" {
				return app.msgs().CommitValidationEmpty()
			}
			if strings.HasPrefix(strings.ToLower(trimmed), "merge branch") {
				return app.msgs().CommitValidationBareMerge()
			}
			return ""
		}

		mergeInFlightFn := func() bool {
			app.overlayRev.Get()
			app.diffRev.Get()
			return app.mergeInFlight
		}

		isSquashFn := func() bool {
			app.overlayRev.Get()
			app.diffRev.Get()
			return app.commitStrategy == "squash"
		}

		isRebaseFn := func() bool {
			app.overlayRev.Get()
			app.diffRev.Get()
			return app.commitStrategy == "rebase_ff"
		}

		selectedStrategyStyle := style.Of(
			style.Background(style.Palette.SurfaceHover),
			style.BorderWidth(1),
			style.BorderColor(style.Palette.Accent),
		)

		ui.Column().Key("commit-popover").
			Style(
				style.Width(360),
				style.Padding(Space3, 14),
				style.Gap(SpaceSnug),
				style.Radius(RadiusCard),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return style.Of(
						style.Background(spec.ComposerBg),
						style.BorderWidth(1),
						style.BorderColor(spec.Tokens.HairlineBorder),
						style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 26, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			).
			Children(func() {
				ui.Text(func() string {
					app.sidebarRev.Get()
					app.timelineRev.Get()
					app.diffRev.Get()
					app.themeRev.Get()
					if cur := app.activeThread(); cur != nil {
						return app.msgs().CommitPopoverTitle(cur.SourceBranch(), app.resolveMergeTargetBranch(cur))
					}
					return ""
				}).Style(style.FontSize(13), style.FontWeight(style.Bold))

				ui.Row().Key("commit-strategy-group").Role(ui.RoleRadioGroup).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.Button(func() string {
						app.themeRev.Get()
						return app.msgs().CommitStrategySquash()
					}).Key("btn-strategy-squash").
						Role(ui.RoleRadio).
						Checked(isSquashFn).
						Disabled(mergeInFlightFn).
						KeepFocus().
						Style(
							style.Padding(4, 8),
							style.Grow(1),
							transitionInteractiveColors().attr(),
							style.When(isSquashFn, selectedStrategyStyle),
						).
						OnClick(func() {
							if !app.mergeInFlight {
								app.commitStrategy = "squash"
								app.notifyOverlay()
								app.notifyDiff()
							}
						})

					ui.Button(func() string {
						app.themeRev.Get()
						return app.msgs().CommitStrategyRebaseFF()
					}).Key("btn-strategy-rebase").
						Role(ui.RoleRadio).
						Checked(isRebaseFn).
						Disabled(mergeInFlightFn).
						KeepFocus().
						Style(
							style.Padding(4, 8),
							style.Grow(1),
							transitionInteractiveColors().attr(),
							style.When(isRebaseFn, selectedStrategyStyle),
						).
						OnClick(func() {
							if !app.mergeInFlight {
								app.commitStrategy = "rebase_ff"
								app.commitInputWasFocused = false
								if app.vim.Mode() == vim.ModeInsert {
									app.vim.SetMode(vim.ModeOverlay)
									app.vim.SetContext(vim.CtxOverlay)
									app.modalRootHandle.Focus()
								}
								app.notifyVim()
								app.notifyOverlay()
								app.notifyDiff()
							}
						})
				})

				ui.Show(isSquashFn, func() {
					msgInput := ui.TextInput(ensureString(&app.commitMsgDraft)).
						Placeholder(func() string {
							app.themeRev.Get()
							return app.msgs().CommitMessagePlaceholder()
						}).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if !app.mergeInFlight {
									ensureBool(&app.commitPopoverOpen).Set(false)
									app.commitInputWasFocused = false
									app.returnFocusFromComposerPopover()
								}
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								ensureString(&app.commitMsgDraft).Set(k.Text())
								app.applyLinearMerge()
								return true
							}
							return false
						}).Key("commit-msg-input").
						Ref(&app.commitInputHandle).
						Label(func() string {
							app.themeRev.Get()
							return app.msgs().CommitMessagePlaceholder()
						}).
						Style(style.Width(style.Fill))

					msgInput.OnPressInside(func() {
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxOverlay)
						app.notifyVim()
					})
					msgInput.OnFocus(func(on bool) {
						if on && !app.commitInputWasFocused {
							app.vim.SetMode(vim.ModeInsert)
							app.vim.SetContext(vim.CtxOverlay)
							app.notifyVim()
						}
						app.commitInputWasFocused = on
					})
				})

				ui.Show(func() bool { return validationErrFn() != "" }, func() {
					ui.Text(validationErrFn).Role(ui.RoleAlert).
						Style(
							style.FontSize(11),
							style.TextColor(func() style.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeDeletion
							}),
						)
				})

				ui.Show(func() bool {
					app.overlayRev.Get()
					app.diffRev.Get()
					return app.mergeErrText != ""
				}, func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						app.diffRev.Get()
						return app.mergeErrText
					}).Role(ui.RoleAlert).
						Style(
							style.FontSize(11),
							style.TextColor(func() style.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeDeletion
							}),
						)
				})

				ui.Show(func() bool {
					app.overlayRev.Get()
					app.diffRev.Get()
					return app.mergeConflict != nil
				}, func() {
					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.diffRev.Get()
						app.themeRev.Get()
						mc := app.mergeConflict
						if mc == nil {
							return
						}
						spec := app.currentTheme()
						m := app.msgs()
						ui.Column().Key("merge-conflict-card").
							Role(ui.RoleAlert).
							Style(
								style.Width(style.Fill),
								style.Padding(8, 10),
								style.Gap(6),
								style.Background(spec.BadgeDeletion.Alpha(0.10)),
								style.BorderWidth(1),
								style.BorderColor(spec.BadgeDeletion.Alpha(0.65)),
								style.Radius(8),
							).
							Children(func() {
								ui.Text("⚠ "+m.MergeConflictTitle(mc.Branch)).
									Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(spec.BadgeDeletion))
								if len(mc.ConflictedFiles) > 0 {
									ui.Text(m.MergeConflictFilesLabel()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									for _, cf := range mc.ConflictedFiles {
										ui.Text("• "+cf).Style(style.FontSize(11), style.TextColor(style.Palette.Text))
									}
								}
								ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true)).Children(func() {
									ui.PrimaryButton(m.MergeConflictAskAgent()).Key("btn-conflict-ask-agent").Style(style.Padding(4, 10)).
										OnClick(func() {
											app.askAgentToResolveConflict(mc)
										})
									ui.Button(m.MergeConflictOpenEditor(app.EditorDisplayName())).Key("btn-conflict-editor").Style(style.Padding(4, 10)).
										OnClick(func() {
											target := ""
											if len(mc.ConflictedFiles) > 0 {
												target = mc.ConflictedFiles[0]
											}
											_ = app.OpenInEditor(target, 1)
										})
								})
							})
					})
				})

				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Justify(style.End)).Children(func() {
					ui.Button(func() string {
						app.themeRev.Get()
						return app.msgs().CommitActionCancel()
					}).Key("btn-commit-cancel").
						Disabled(mergeInFlightFn).
						Style(style.Padding(4, 10)).
						OnClick(func() {
							if !app.mergeInFlight {
								app.mergeConflict = nil
								app.mergeErrText = ""
								ensureBool(&app.commitPopoverOpen).Set(false)
								app.commitInputWasFocused = false
								app.returnFocusFromComposerPopover()
								app.notifyDiff()
								app.notifyOverlay()
							}
						})
					ui.PrimaryButton(func() string {
						app.overlayRev.Get()
						app.diffRev.Get()
						app.themeRev.Get()
						if app.mergeInFlight {
							return app.msgs().CommitMerging()
						}
						return app.msgs().CommitActionConfirm()
					}).Key("btn-commit-confirm").
						Disabled(func() bool {
							return validationErrFn() != "" || mergeInFlightFn()
						}).
						Style(style.Padding(4, 12)).
						OnClick(func() {
							if !app.mergeInFlight {
								app.applyLinearMerge()
							}
						})
				})
			})
	})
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

func planStepGlyphAndColor(spec ThemeSpec, status string, threadRunning bool) (string, style.Color) {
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

const (
	markdownMetaCacheMaxEntries       = 1024
	markdownMetaCacheMaxBytes         = 32 * 1024 * 1024
	largeMarkdownChunkThreshold       = 6144
	largeMarkdownChunkTargetBytes     = 3584
	largeMarkdownStreamChunkThreshold = largeMarkdownChunkThreshold * 2
)

type markdownContentMeta struct {
	content       string
	hasTables     bool
	hasRichBlocks bool
	hasOutline    bool
	outline       []protocol.OutlineHeading
	galleryImages []protocol.MarkdownImageRef
	chunks        []string
}

var emptyMarkdownContentMeta = markdownContentMeta{
	chunks: []string{""},
}

type markdownMetaCacheEntry struct {
	ptrKey  markdownPtrKey
	key     markdownTextCacheKey
	base    markdownContentMeta
	chunked *markdownContentMeta
	bytes   int
	lruPrev *markdownMetaCacheEntry
	lruNext *markdownMetaCacheEntry
}

// markdownChunksEntry is the lightweight chunk-only cache result: it computes
// disjoint block-level chunks plus extracted reference/footnote definitions
// without running table/outline/gallery extraction or parser.Parse.
type markdownChunksEntry struct {
	ptrKey         markdownPtrKey
	key            markdownTextCacheKey
	content        string
	chunks         []string
	linkDefsSuffix string
	footnoteDefs   map[string]string
	bytes          int
	lruPrev        *markdownChunksEntry
	lruNext        *markdownChunksEntry
}

var emptyMarkdownChunksEntry = markdownChunksEntry{chunks: []string{""}}

type markdownCodeBlockExpandState struct {
	wrapped      bool
	visibleLines int
}

type timelineRowMemoKey struct {
	hasThread    bool
	threadID     string
	msgSig       uint64
	msgCount     int
	vimEnabled   bool
	visualIdx    int
	flashActive  bool
	draftActive  bool
	draftPrompt  string
	draftAttHash uint64
	liveActive   bool
	listRev      uint64
}

type timelineRowMemoState struct {
	key   timelineRowMemoKey
	items []timelineRowItem
}

// markdownMetaCache caches expensive Markdown structural inspections (tables,
// heading outlines, and safe block-level chunk splits for huge messages) and
// lightweight chunk-only splits with a 1024-entry / 32 MiB LRU budget and an
// O(1) string-header fast path with exact content verification on hash hits.
type markdownMetaCache struct {
	mu           sync.Mutex
	maxEntries   int
	maxBytes     int
	entries      map[markdownTextCacheKey]*markdownMetaCacheEntry
	byPtr        map[markdownPtrKey]*markdownMetaCacheEntry
	lruHead      *markdownMetaCacheEntry
	lruTail      *markdownMetaCacheEntry
	totalBytes   int
	chunkEntries map[markdownTextCacheKey]*markdownChunksEntry
	chunkByPtr   map[markdownPtrKey]*markdownChunksEntry
	chunkHead    *markdownChunksEntry
	chunkTail    *markdownChunksEntry
	chunkBytes   int
	hits         uint64
	misses       uint64
	chunkHits    uint64
	chunkMisses  uint64
	codeStates   map[string]markdownCodeBlockExpandState
	codeWrap     map[string]bool
	tableRows    map[string]int
	rowMemo      timelineRowMemoState
	rowMemoValid bool
}

func newMarkdownMetaCache(maxEntries int) *markdownMetaCache {
	if maxEntries <= 0 {
		maxEntries = markdownMetaCacheMaxEntries
	}
	return &markdownMetaCache{
		maxEntries:   maxEntries,
		maxBytes:     markdownMetaCacheMaxBytes,
		entries:      make(map[markdownTextCacheKey]*markdownMetaCacheEntry, maxEntries),
		byPtr:        make(map[markdownPtrKey]*markdownMetaCacheEntry, maxEntries),
		chunkEntries: make(map[markdownTextCacheKey]*markdownChunksEntry, maxEntries),
		chunkByPtr:   make(map[markdownPtrKey]*markdownChunksEntry, maxEntries),
		codeStates:   make(map[string]markdownCodeBlockExpandState),
		codeWrap:     make(map[string]bool),
		tableRows:    make(map[string]int),
	}
}

func (app *App) ensureMarkdownMetaCache() *markdownMetaCache {
	if app == nil {
		return nil
	}
	if app.mdMetaCache == nil {
		app.mdMetaCache = newMarkdownMetaCache(markdownMetaCacheMaxEntries)
	}
	return app.mdMetaCache
}

func (app *App) cachedMarkdownMeta(content string, allowChunking bool) *markdownContentMeta {
	if content == "" {
		return &emptyMarkdownContentMeta
	}
	if app == nil {
		return buildStandaloneMarkdownMeta(content, allowChunking)
	}
	return app.ensureMarkdownMetaCache().GetOrCompute(content, allowChunking)
}

// cachedMarkdownChunks computes/reuses only the lightweight block-level chunk
// split and extracted Markdown definitions; it never runs table/outline/gallery
// extraction or parser.Parse, keeping cold session entry instant.
func (app *App) cachedMarkdownChunks(content string, isStreaming bool) *markdownChunksEntry {
	_ = isStreaming
	if content == "" {
		return &emptyMarkdownChunksEntry
	}
	if app == nil {
		return buildStandaloneMarkdownChunks(content)
	}
	return app.ensureMarkdownMetaCache().GetOrComputeChunks(content)
}

func buildStandaloneMarkdownChunks(content string) *markdownChunksEntry {
	split := splitMarkdownIntoChunks(content, largeMarkdownChunkTargetBytes)
	return &markdownChunksEntry{
		content:        content,
		chunks:         split.chunks,
		linkDefsSuffix: split.linkDefsSuffix,
		footnoteDefs:   split.footnoteDefs,
	}
}

func markdownMetaEntryBytes(content string) int {
	return len(content) + len(content)/4 + 256
}

func markdownChunkEntryBytes(content string, entry *markdownChunksEntry) int {
	n := len(content) + len(content)/4 + 256
	n += len(entry.chunks) * 24
	n += len(entry.linkDefsSuffix) * 2
	for label, def := range entry.footnoteDefs {
		n += len(label) + len(def)
	}
	return n
}

func (c *markdownMetaCache) unlinkMetaLocked(e *markdownMetaCacheEntry) {
	if e.lruPrev != nil {
		e.lruPrev.lruNext = e.lruNext
	} else if c.lruHead == e {
		c.lruHead = e.lruNext
	}
	if e.lruNext != nil {
		e.lruNext.lruPrev = e.lruPrev
	} else if c.lruTail == e {
		c.lruTail = e.lruPrev
	}
	e.lruPrev, e.lruNext = nil, nil
}

func (c *markdownMetaCache) pushFrontMetaLocked(e *markdownMetaCacheEntry) {
	e.lruPrev = nil
	e.lruNext = c.lruHead
	if c.lruHead != nil {
		c.lruHead.lruPrev = e
	} else {
		c.lruTail = e
	}
	c.lruHead = e
}

func (c *markdownMetaCache) touchMetaLocked(e *markdownMetaCacheEntry) {
	c.unlinkMetaLocked(e)
	c.pushFrontMetaLocked(e)
}

func (c *markdownMetaCache) removeMetaLocked(e *markdownMetaCacheEntry) {
	if e == nil {
		return
	}
	c.unlinkMetaLocked(e)
	if c.entries[e.key] == e {
		delete(c.entries, e.key)
	}
	if c.byPtr[e.ptrKey] == e {
		delete(c.byPtr, e.ptrKey)
	}
	c.totalBytes -= e.bytes
	if c.totalBytes < 0 {
		c.totalBytes = 0
	}
}

func (c *markdownMetaCache) insertMetaLocked(e *markdownMetaCacheEntry) {
	c.entries[e.key] = e
	c.byPtr[e.ptrKey] = e
	c.totalBytes += e.bytes
	c.pushFrontMetaLocked(e)
}

func (c *markdownMetaCache) evictMetaLocked() {
	maxN := c.maxEntries
	if maxN <= 0 {
		maxN = markdownMetaCacheMaxEntries
	}
	maxB := c.maxBytes
	if maxB <= 0 {
		maxB = markdownMetaCacheMaxBytes
	}
	for (len(c.entries) > maxN || c.totalBytes > maxB) && len(c.entries) > 1 && c.lruTail != nil {
		c.removeMetaLocked(c.lruTail)
	}
}

func (c *markdownMetaCache) unlinkChunkLocked(e *markdownChunksEntry) {
	if e.lruPrev != nil {
		e.lruPrev.lruNext = e.lruNext
	} else if c.chunkHead == e {
		c.chunkHead = e.lruNext
	}
	if e.lruNext != nil {
		e.lruNext.lruPrev = e.lruPrev
	} else if c.chunkTail == e {
		c.chunkTail = e.lruPrev
	}
	e.lruPrev, e.lruNext = nil, nil
}

func (c *markdownMetaCache) pushFrontChunkLocked(e *markdownChunksEntry) {
	e.lruPrev = nil
	e.lruNext = c.chunkHead
	if c.chunkHead != nil {
		c.chunkHead.lruPrev = e
	} else {
		c.chunkTail = e
	}
	c.chunkHead = e
}

func (c *markdownMetaCache) touchChunkLocked(e *markdownChunksEntry) {
	c.unlinkChunkLocked(e)
	c.pushFrontChunkLocked(e)
}

func (c *markdownMetaCache) removeChunkLocked(e *markdownChunksEntry) {
	if e == nil {
		return
	}
	c.unlinkChunkLocked(e)
	if c.chunkEntries[e.key] == e {
		delete(c.chunkEntries, e.key)
	}
	if c.chunkByPtr[e.ptrKey] == e {
		delete(c.chunkByPtr, e.ptrKey)
	}
	c.chunkBytes -= e.bytes
	if c.chunkBytes < 0 {
		c.chunkBytes = 0
	}
}

func (c *markdownMetaCache) insertChunkLocked(e *markdownChunksEntry) {
	c.chunkEntries[e.key] = e
	c.chunkByPtr[e.ptrKey] = e
	c.chunkBytes += e.bytes
	c.pushFrontChunkLocked(e)
}

func (c *markdownMetaCache) evictChunkLocked() {
	maxN := c.maxEntries
	if maxN <= 0 {
		maxN = markdownMetaCacheMaxEntries
	}
	maxB := c.maxBytes
	if maxB <= 0 {
		maxB = markdownMetaCacheMaxBytes
	}
	for (len(c.chunkEntries) > maxN || c.chunkBytes > maxB) && len(c.chunkEntries) > 1 && c.chunkTail != nil {
		c.removeChunkLocked(c.chunkTail)
	}
}

func (c *markdownMetaCache) GetOrComputeChunks(content string) *markdownChunksEntry {
	if content == "" {
		return &emptyMarkdownChunksEntry
	}
	if c == nil {
		return buildStandaloneMarkdownChunks(content)
	}
	pk := makeMarkdownPtrKey(content)
	c.mu.Lock()
	if e := c.chunkByPtr[pk]; e != nil && e.content == content {
		c.chunkHits++
		c.touchChunkLocked(e)
		c.mu.Unlock()
		return e
	}
	key := hashMarkdownTextKey(content)
	if e := c.chunkEntries[key]; e != nil && e.content == content {
		c.chunkHits++
		c.chunkByPtr[pk] = e
		c.touchChunkLocked(e)
		c.mu.Unlock()
		return e
	}
	c.mu.Unlock()

	split := splitMarkdownIntoChunks(content, largeMarkdownChunkTargetBytes)
	entry := &markdownChunksEntry{
		ptrKey:         pk,
		key:            key,
		content:        content,
		chunks:         split.chunks,
		linkDefsSuffix: split.linkDefsSuffix,
		footnoteDefs:   split.footnoteDefs,
	}
	entry.bytes = markdownChunkEntryBytes(content, entry)

	c.mu.Lock()
	c.chunkMisses++
	if prev := c.chunkEntries[key]; prev != nil {
		c.removeChunkLocked(prev)
	}
	if c.chunkByPtr == nil {
		c.chunkByPtr = make(map[markdownPtrKey]*markdownChunksEntry)
	}
	if c.chunkEntries == nil {
		c.chunkEntries = make(map[markdownTextCacheKey]*markdownChunksEntry)
	}
	c.insertChunkLocked(entry)
	c.evictChunkLocked()
	c.mu.Unlock()
	return entry
}

func normalizeMarkdownDefLabel(label string) string {
	return strings.ToLower(strings.TrimSpace(label))
}

// chunkForDisplay returns chunk chunkIdx annotated with the extracted shared
// reference link definitions (when the chunk contains a reference) and any
// cross-chunk footnote definitions it references.
func (entry *markdownChunksEntry) chunkForDisplay(chunkIdx int) string {
	if entry == nil || chunkIdx < 0 || chunkIdx >= len(entry.chunks) {
		return ""
	}
	chunk := entry.chunks[chunkIdx]
	if len(entry.chunks) <= 1 {
		return chunk
	}
	if entry.linkDefsSuffix == "" && len(entry.footnoteDefs) == 0 {
		return chunk
	}
	if !strings.ContainsRune(chunk, '[') {
		return chunk
	}
	var extra []string
	if entry.linkDefsSuffix != "" && !strings.Contains(chunk, entry.linkDefsSuffix) {
		extra = append(extra, entry.linkDefsSuffix)
	}
	if len(entry.footnoteDefs) > 0 && strings.Contains(chunk, "[^") {
		labels := make([]string, 0, len(entry.footnoteDefs))
		for label := range entry.footnoteDefs {
			labels = append(labels, label)
		}
		sort.Strings(labels)
		added := make(map[string]bool, len(labels))
		for pos := 0; pos < len(chunk); {
			rel := strings.Index(chunk[pos:], "[^")
			if rel < 0 {
				break
			}
			start := pos + rel + 2
			endRel := strings.IndexByte(chunk[start:], ']')
			if endRel <= 0 {
				pos = start
				continue
			}
			rawLabel := chunk[start : start+endRel]
			pos = start + endRel + 1
			if pos < len(chunk) && chunk[pos] == ':' {
				continue
			}
			norm := normalizeMarkdownDefLabel(rawLabel)
			if added[norm] {
				continue
			}
			defText, ok := entry.footnoteDefs[norm]
			if !ok {
				continue
			}
			if markdownContainsFoldASCII(chunk, "[^"+norm+"]:") {
				continue
			}
			added[norm] = true
			extra = append(extra, defText)
		}
	}
	if len(extra) == 0 {
		return chunk
	}
	return chunk + "\n\n" + strings.Join(extra, "\n\n")
}

func (app *App) markdownCodeBlockExpandState(key string) markdownCodeBlockExpandState {
	st := markdownCodeBlockExpandState{visibleLines: markdownCodeInitialVisibleLines}
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return st
	}
	c.mu.Lock()
	if saved, ok := c.codeStates[key]; ok {
		st = saved
	}
	c.mu.Unlock()
	if st.visibleLines <= 0 {
		st.visibleLines = markdownCodeInitialVisibleLines
	}
	return st
}

func (app *App) setMarkdownCodeBlockExpandState(key string, st markdownCodeBlockExpandState) {
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	c.codeStates[key] = st
	c.mu.Unlock()
}

func (app *App) markdownCodeWrappedState(key string) bool {
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return false
	}
	c.mu.Lock()
	w := c.codeWrap[key]
	c.mu.Unlock()
	return w
}

func (app *App) setMarkdownCodeWrappedState(key string, wrapped bool) {
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	c.codeWrap[key] = wrapped
	c.mu.Unlock()
}

func (app *App) markdownTableVisibleRows(key string, fallback int) int {
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return fallback
	}
	c.mu.Lock()
	rows, ok := c.tableRows[key]
	c.mu.Unlock()
	if !ok || rows <= 0 {
		return fallback
	}
	return rows
}

func (app *App) setMarkdownTableVisibleRows(key string, rows int) {
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return
	}
	c.mu.Lock()
	c.tableRows[key] = rows
	c.mu.Unlock()
}

func hasMarkdownQuoteOrHTMLBlock(content string) bool {
	if strings.Contains(content, ">") || strings.Contains(content, "<!--") {
		return true
	}
	// Case-insensitive ASCII check for <details without allocating a lowered copy.
	const needle = "details"
	for i := 0; i < len(content); i++ {
		if content[i] != '<' {
			continue
		}
		j := i + 1
		if j < len(content) && content[j] == '/' {
			j++
		}
		if j+len(needle) <= len(content) && strings.EqualFold(content[j:j+len(needle)], needle) {
			return true
		}
	}
	return false
}

func computeMarkdownMetaBase(content string) markdownContentMeta {
	hasTables := false
	if strings.Contains(content, "|") {
		hasTables = len(client.ExtractMarkdownTables(content)) > 0
	}
	hasInlineImg := strings.Contains(content, "![")
	hasRichBlocks := hasTables || hasInlineImg || containsCarouselFence(content) || hasMarkdownQuoteOrHTMLBlock(content) || hasOversizedMarkdownCodeBlock(content)
	var outline []protocol.OutlineHeading
	if strings.Contains(content, "#") {
		outline = client.ExtractMarkdownOutline(content)
	}
	var galleryImages []protocol.MarkdownImageRef
	if raw := protocol.ExtractMarkdownGalleryImageRefs(content); len(raw) > 0 {
		galleryImages = filterDesktopGalleryImageRefs(content, raw)
	}
	return markdownContentMeta{
		content:       content,
		hasTables:     hasTables,
		hasRichBlocks: hasRichBlocks,
		hasOutline:    len(outline) >= 2,
		outline:       outline,
		galleryImages: galleryImages,
		chunks:        []string{content},
	}
}

func buildStandaloneMarkdownMeta(content string, allowChunking bool) *markdownContentMeta {
	meta := computeMarkdownMetaBase(content)
	if allowChunking && len(content) > largeMarkdownChunkThreshold {
		meta.chunks = splitMarkdownIntoSafeBlocks(content, largeMarkdownChunkTargetBytes)
	}
	return &meta
}

func (c *markdownMetaCache) resultForEntry(entry *markdownMetaCacheEntry, preloaded *markdownContentMeta, allowChunking bool) *markdownContentMeta {
	if !allowChunking || len(entry.base.content) <= largeMarkdownChunkThreshold {
		return &entry.base
	}
	if preloaded != nil {
		return preloaded
	}
	c.mu.Lock()
	res := entry.chunked
	c.mu.Unlock()
	if res != nil {
		return res
	}
	chunks := splitMarkdownIntoSafeBlocks(entry.base.content, largeMarkdownChunkTargetBytes)
	c.mu.Lock()
	if entry.chunked == nil {
		if len(chunks) <= 1 {
			entry.chunked = &entry.base
		} else {
			cp := entry.base
			cp.chunks = chunks
			entry.chunked = &cp
		}
	}
	res = entry.chunked
	c.mu.Unlock()
	return res
}

func (c *markdownMetaCache) GetOrCompute(content string, allowChunking bool) *markdownContentMeta {
	if content == "" {
		return &emptyMarkdownContentMeta
	}
	if c == nil {
		return buildStandaloneMarkdownMeta(content, allowChunking)
	}
	pk := makeMarkdownPtrKey(content)

	c.mu.Lock()
	if e := c.byPtr[pk]; e != nil && e.base.content == content {
		c.hits++
		c.touchMetaLocked(e)
		preloaded := e.chunked
		c.mu.Unlock()
		return c.resultForEntry(e, preloaded, allowChunking)
	}
	key := hashMarkdownTextKey(content)
	if e := c.entries[key]; e != nil && e.base.content == content {
		c.hits++
		c.byPtr[pk] = e
		c.touchMetaLocked(e)
		preloaded := e.chunked
		c.mu.Unlock()
		return c.resultForEntry(e, preloaded, allowChunking)
	}
	c.mu.Unlock()

	entry := &markdownMetaCacheEntry{
		ptrKey: pk,
		key:    key,
		base:   computeMarkdownMetaBase(content),
	}
	if allowChunking && len(content) > largeMarkdownChunkThreshold {
		chunks := splitMarkdownIntoSafeBlocks(content, largeMarkdownChunkTargetBytes)
		if len(chunks) <= 1 {
			entry.chunked = &entry.base
		} else {
			cp := entry.base
			cp.chunks = chunks
			entry.chunked = &cp
		}
	}
	entry.bytes = markdownMetaEntryBytes(content)
	preloaded := entry.chunked

	c.mu.Lock()
	c.misses++
	if prev := c.entries[key]; prev != nil {
		c.removeMetaLocked(prev)
	}
	c.insertMetaLocked(entry)
	c.evictMetaLocked()
	c.mu.Unlock()

	return c.resultForEntry(entry, preloaded, allowChunking)
}

func isBlankMarkdownLine(line string) bool {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t', '\r':
		default:
			return false
		}
	}
	return true
}

func isATXHeadingLine(line string) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		return false
	}
	hashes := 0
	for i < len(line) && line[i] == '#' {
		hashes++
		i++
	}
	if hashes == 0 || hashes > 6 {
		return false
	}
	if i >= len(line) {
		return true
	}
	return line[i] == ' ' || line[i] == '\t' || line[i] == '\r'
}

func parseMarkdownFenceOpen(line string) (fenceChar byte, fenceLen int, ok bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) {
		return 0, 0, false
	}
	ch := line[i]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for i+n < len(line) && line[i+n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.IndexByte(line[i+n:], '`') >= 0 {
		return 0, 0, false
	}
	return ch, n, true
}

func isMarkdownFenceClose(line string, fenceChar byte, fenceLen int) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != fenceChar {
		return false
	}
	n := 0
	for i+n < len(line) && line[i+n] == fenceChar {
		n++
	}
	if n < fenceLen {
		return false
	}
	for j := i + n; j < len(line); j++ {
		if line[j] != ' ' && line[j] != '\t' && line[j] != '\r' {
			return false
		}
	}
	return true
}

const maxChunkSkipRefDefBytes = 64 * 1024

func parseMarkdownFenceOpenRelaxed(line string) (fenceChar byte, fenceLen int, quoteDepth int, ok bool) {
	unquoted, qDepth := stripBlockquotePrefixes(line)
	// CommonMark: 4+ leading spaces at top level are an indented code block, never a fence open.
	if markdownLeadingIndentCols(unquoted) > 3 {
		return 0, 0, 0, false
	}
	trimmed := strings.TrimLeft(unquoted, " \t")
	if len(trimmed) < 3 {
		return 0, 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, 0, false
	}
	if ch == '`' && strings.IndexByte(trimmed[n:], '`') >= 0 {
		return 0, 0, 0, false
	}
	return ch, n, qDepth, true
}

func isMarkdownFenceCloseRelaxed(line string, fenceChar byte, fenceLen, quoteDepth int) bool {
	unquoted := line
	if quoteDepth > 0 {
		unquoted = stripNBlockquotePrefixes(line, quoteDepth)
	}
	if markdownLeadingIndentCols(unquoted) > 3 {
		return false
	}
	trimmed := strings.TrimLeft(unquoted, " \t")
	if len(trimmed) < fenceLen || trimmed[0] != fenceChar {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == fenceChar {
		n++
	}
	if n < fenceLen {
		return false
	}
	for j := n; j < len(trimmed); j++ {
		if trimmed[j] != ' ' && trimmed[j] != '\t' && trimmed[j] != '\r' {
			return false
		}
	}
	return true
}

// parseMarkdownDefLine recognizes true CommonMark link reference definitions
// (`[label]: destination`) and footnote definitions (`[^id]: body`) while
// rejecting prose lines like `[INFO]: Starting server` or `[0]: 42`.
func parseMarkdownDefLine(line string) (isFootnote bool, label string, ok bool) {
	unquoted := line
	if qd, rest := stripMarkdownQuotePrefixes(line); qd > 0 {
		unquoted = rest
	}
	i := 0
	for i < len(unquoted) && i < 3 && unquoted[i] == ' ' {
		i++
	}
	if i >= len(unquoted) || unquoted[i] != '[' {
		return false, "", false
	}
	if i+1 < len(unquoted) && unquoted[i+1] == '^' {
		end := strings.IndexByte(unquoted[i+2:], ']')
		if end <= 0 {
			return false, "", false
		}
		after := i + 2 + end + 1
		if after >= len(unquoted) || unquoted[after] != ':' {
			return false, "", false
		}
		return true, unquoted[i+2 : i+2+end], true
	}
	j := i + 1
	for j < len(unquoted) && unquoted[j] != ']' {
		if unquoted[j] == '\\' && j+1 < len(unquoted) {
			j += 2
			continue
		}
		if unquoted[j] == '[' {
			return false, "", false
		}
		j++
	}
	if j >= len(unquoted) || j <= i+1 {
		return false, "", false
	}
	label = unquoted[i+1 : j]
	if strings.TrimSpace(label) == "" {
		return false, "", false
	}
	after := j + 1
	if after >= len(unquoted) || unquoted[after] != ':' {
		return false, "", false
	}
	rest := strings.TrimLeft(unquoted[after+1:], " \t")
	if rest == "" {
		return false, "", false
	}
	if rest[0] == '<' {
		end := strings.IndexByte(rest[1:], '>')
		return false, label, end >= 0
	}
	tok := rest
	if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
		tok = rest[:sp]
	}
	if tok == "" {
		return false, "", false
	}
	if !strings.ContainsAny(tok, ":/\\.#") {
		return false, "", false
	}
	return false, label, true
}

func isMarkdownRefOrFootnoteDefLine(line string) bool {
	_, _, ok := parseMarkdownDefLine(line)
	return ok
}

func isTopLevelOrderedListItemLine(line string) bool {
	unquoted := line
	if qd, rest := stripMarkdownQuotePrefixes(line); qd > 0 {
		_ = rest
		return false
	}
	cols := 0
	i := 0
	for i < len(unquoted) && unquoted[i] == ' ' {
		cols++
		i++
	}
	if cols > 1 || i >= len(unquoted) {
		return false
	}
	digits := 0
	for i < len(unquoted) && unquoted[i] >= '0' && unquoted[i] <= '9' && digits < 10 {
		digits++
		i++
	}
	if digits == 0 || digits > 9 || i >= len(unquoted) {
		return false
	}
	if unquoted[i] != '.' && unquoted[i] != ')' {
		return false
	}
	i++
	return i < len(unquoted) && (unquoted[i] == ' ' || unquoted[i] == '\t')
}

func isOrderedListItemLine(line string) bool {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	digits := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		digits++
		i++
	}
	if digits == 0 || digits > 9 || i >= len(line) {
		return false
	}
	if line[i] != '.' && line[i] != ')' {
		return false
	}
	i++
	return i < len(line) && (line[i] == ' ' || line[i] == '\t')
}

func isIndentedListContinuationLine(line string) bool {
	return strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")
}

func isBlockquoteLine(line string) bool {
	trimmed := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(trimmed, ">")
}

func peekNextNonBlankLine(content string, start int) (string, bool) {
	for pos := start; pos < len(content); {
		nl := strings.IndexByte(content[pos:], '\n')
		var line string
		if nl < 0 {
			line = content[pos:]
			pos = len(content)
		} else {
			line = content[pos : pos+nl]
			pos += nl + 1
		}
		if !isBlankMarkdownLine(line) {
			return line, true
		}
	}
	return "", false
}

func updateDetailsDepth(depth int, line string) int {
	for i := 0; i < len(line); {
		rel := strings.IndexByte(line[i:], '<')
		if rel < 0 {
			break
		}
		pos := i + rel
		if len(line)-pos >= len("</details>") && strings.EqualFold(line[pos:pos+len("</details>")], "</details>") {
			if depth > 0 {
				depth--
			}
			i = pos + len("</details>")
			continue
		}
		if len(line)-pos >= len("<details") && strings.EqualFold(line[pos:pos+len("<details")], "<details") {
			after := pos + len("<details")
			if after >= len(line) || line[after] == '>' || line[after] == ' ' || line[after] == '\t' || line[after] == '\r' {
				depth++
				i = after
				continue
			}
		}
		i = pos + 1
	}
	return depth
}

type markdownChunkSplit struct {
	chunks         []string
	linkDefsSuffix string
	footnoteDefs   map[string]string
}

// splitMarkdownIntoSafeBlocks splits a large Markdown document into
// virtualizable block-level chunks (~targetBytes each) strictly at top-level
// blank lines, before ATX headings, or before top-level ordered list items
// outside fenced code blocks (0..3 leading spaces), GFM pipe tables, display
// math blocks, and <details> HTML blocks. Reference link / footnote definition
// lines are extracted into a shared suffix/map so chunks resolve links intact.
func splitMarkdownIntoSafeBlocks(content string, targetBytes int) []string {
	return splitMarkdownIntoChunks(content, targetBytes).chunks
}

func splitMarkdownIntoChunks(content string, targetBytes int) markdownChunkSplit {
	if targetBytes <= 0 {
		targetBytes = largeMarkdownChunkTargetBytes
	}
	if len(content) <= targetBytes {
		return markdownChunkSplit{chunks: []string{content}}
	}
	est := len(content)/targetBytes + 2
	chunks := make([]string, 0, est)
	var linkDefsBuilder strings.Builder
	footnoteDefs := make(map[string]string, 4)
	var footnoteLabel string
	var footnoteBuilder strings.Builder
	flushFootnote := func() {
		if footnoteLabel == "" {
			return
		}
		def := strings.TrimRight(footnoteBuilder.String(), "\r\n")
		if def != "" {
			if _, exists := footnoteDefs[footnoteLabel]; !exists {
				footnoteDefs[footnoteLabel] = def
			}
		}
		footnoteLabel = ""
		footnoteBuilder.Reset()
	}
	appendChunk := func(start, end int) {
		if end <= start {
			return
		}
		chunk := strings.TrimRight(content[start:end], "\r\n")
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
	}

	hasBracketClose := strings.Contains(content, `\]`)
	hasDollarClose := strings.Count(content, "$$") >= 2
	chunkStart := 0
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	fenceQuoteDepth := 0
	inTable := false
	inMathDollar := false
	dollarMathQuoteDepth := 0
	inMathBracket := false
	bracketMathQuoteDepth := 0
	detailsDepth := 0
	prevWasQuote := false
	skippingBlanks := false
	paragraphActive := false

	for pos := 0; pos < len(content); {
		lineStart := pos
		nl := strings.IndexByte(content[pos:], '\n')
		var lineEnd, nextPos int
		if nl < 0 {
			lineEnd = len(content)
			nextPos = len(content)
		} else {
			lineEnd = pos + nl
			nextPos = lineEnd + 1
		}
		line := content[lineStart:lineEnd]

		if skippingBlanks {
			if isBlankMarkdownLine(line) {
				chunkStart = nextPos
				pos = nextPos
				continue
			}
			skippingBlanks = false
			chunkStart = lineStart
		}

		if footnoteLabel != "" {
			if isBlankMarkdownLine(line) {
				footnoteBuilder.WriteString(line)
				footnoteBuilder.WriteByte('\n')
			} else {
				_, uq := stripMarkdownQuotePrefixes(line)
				if markdownLeadingIndentCols(uq) >= 4 {
					footnoteBuilder.WriteString(line)
					footnoteBuilder.WriteByte('\n')
					pos = nextPos
					continue
				}
				flushFootnote()
			}
		}

		if inFence {
			_, actualDepth := stripBlockquotePrefixes(line)
			if fenceQuoteDepth > 0 && actualDepth < fenceQuoteDepth {
				inFence = false
				fenceChar, fenceLen, fenceQuoteDepth = 0, 0, 0
			} else if isMarkdownFenceCloseRelaxed(line, fenceChar, fenceLen, fenceQuoteDepth) {
				inFence = false
				fenceChar, fenceLen, fenceQuoteDepth = 0, 0, 0
				pos = nextPos
				continue
			} else {
				pos = nextPos
				continue
			}
		}

		if inMathDollar {
			_, actualDepth := stripBlockquotePrefixes(line)
			if dollarMathQuoteDepth > 0 && actualDepth < dollarMathQuoteDepth {
				inMathDollar = false
				dollarMathQuoteDepth = 0
			} else {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "$$") || strings.HasSuffix(trimmed, "$$") {
					inMathDollar = false
					dollarMathQuoteDepth = 0
				}
				pos = nextPos
				continue
			}
		}

		if inMathBracket {
			_, actualDepth := stripBlockquotePrefixes(line)
			if bracketMathQuoteDepth > 0 && actualDepth < bracketMathQuoteDepth {
				inMathBracket = false
				bracketMathQuoteDepth = 0
			} else {
				if strings.Contains(line, `\]`) {
					inMathBracket = false
					bracketMathQuoteDepth = 0
				}
				pos = nextPos
				continue
			}
		}

		unquoted, qDepth := stripBlockquotePrefixes(line)

		if isBlankMarkdownLine(line) {
			inTable = false
			paragraphActive = false
			canSplitHere := detailsDepth == 0 && lineStart > chunkStart && lineStart-chunkStart >= targetBytes
			if canSplitHere {
				if nextLine, hasNext := peekNextNonBlankLine(content, nextPos); hasNext {
					if isIndentedListContinuationLine(nextLine) {
						canSplitHere = false
					} else if prevWasQuote && isBlockquoteLine(nextLine) {
						canSplitHere = false
					}
				}
			}
			if canSplitHere {
				appendChunk(chunkStart, lineStart)
				chunkStart = nextPos
				skippingBlanks = true
				prevWasQuote = false
			}
			pos = nextPos
			continue
		}

		if ch, n, qd, ok := parseMarkdownFenceOpenRelaxed(line); ok {
			inFence = true
			fenceChar, fenceLen, fenceQuoteDepth = ch, n, qd
			inTable = false
			paragraphActive = false
			pos = nextPos
			continue
		}

		trimmedLine := strings.TrimSpace(unquoted)
		if strings.HasPrefix(trimmedLine, "$$") {
			if strings.HasPrefix(trimmedLine, "$$") && (trimmedLine == "$$" || !strings.HasSuffix(trimmedLine[2:], "$$")) && hasDollarClose {
				inMathDollar = true
				dollarMathQuoteDepth = qDepth
			}
			inTable = false
			paragraphActive = false
			prevWasQuote = isBlockquoteLine(line)
			pos = nextPos
			continue
		}
		if strings.HasPrefix(trimmedLine, `\[`) {
			if !strings.Contains(trimmedLine[2:], `\]`) && hasBracketClose {
				inMathBracket = true
				bracketMathQuoteDepth = qDepth
			}
			inTable = false
			paragraphActive = false
			prevWasQuote = isBlockquoteLine(line)
			pos = nextPos
			continue
		}

		if strings.ContainsRune(line, '<') {
			detailsDepth = updateDetailsDepth(detailsDepth, line)
		}

		if !paragraphActive && qDepth == 0 {
			if isFootnote, label, ok := parseMarkdownDefLine(line); ok {
				if isFootnote {
					footnoteLabel = normalizeMarkdownDefLabel(label)
					footnoteBuilder.Reset()
					footnoteBuilder.WriteString(line)
					footnoteBuilder.WriteByte('\n')
				} else {
					linkDefsBuilder.WriteString(line)
					linkDefsBuilder.WriteByte('\n')
				}
				paragraphActive = false
				prevWasQuote = isBlockquoteLine(line)
				inTable = false
				pos = nextPos
				continue
			}
		}

		if detailsDepth == 0 && lineStart > chunkStart && lineStart-chunkStart >= targetBytes && isTopLevelOrderedListItemLine(line) {
			appendChunk(chunkStart, lineStart)
			chunkStart = lineStart
		}

		if !inTable && detailsDepth == 0 && isATXHeadingLine(unquoted) {
			if lineStart > chunkStart && lineStart-chunkStart >= targetBytes {
				appendChunk(chunkStart, lineStart)
				chunkStart = lineStart
			}
			paragraphActive = false
			prevWasQuote = false
			pos = nextPos
			continue
		}
		prevWasQuote = isBlockquoteLine(line)
		if strings.IndexByte(unquoted, '|') >= 0 {
			inTable = true
			paragraphActive = false
		} else {
			inTable = false
			if isPreprocessHeadingBoundary(unquoted) || isPreprocessThematicBreak(unquoted) || isPreprocessHTMLBlockLine(unquoted) {
				paragraphActive = false
			} else {
				paragraphActive = true
			}
		}
		pos = nextPos
	}
	flushFootnote()

	if chunkStart < len(content) {
		tail := strings.TrimRight(content[chunkStart:], "\r\n")
		if tail != "" {
			chunks = append(chunks, tail)
		}
	}
	if len(chunks) <= 1 {
		return markdownChunkSplit{chunks: []string{content}}
	}
	res := markdownChunkSplit{chunks: chunks}
	if b := linkDefsBuilder.String(); b != "" {
		res.linkDefsSuffix = strings.TrimRight(b, "\r\n")
	}
	if len(footnoteDefs) > 0 {
		res.footnoteDefs = footnoteDefs
	}
	return res
}

func (app *App) markdownOptsFor(withTableBlock bool) *markdown.Options {
	if app.mdOpts.Theme == nil || app.mdPlainOpts.Theme == nil {
		app.configureMarkdownOptions()
	}
	if withTableBlock {
		return &app.mdOpts
	}
	return &app.mdPlainOpts
}

type timelineRowItem struct {
	threadID     string
	msgID        int
	role         protocol.MessageRole
	isPeerCard   bool
	isLiveStatus bool
	chunkIdx     int
	chunkCount   int
}

// Equal lets ui.List keep mounted rows stable as chunkCount grows during
// streaming (the live count is resolved reactively inside the row body).
func (a timelineRowItem) Equal(b timelineRowItem) bool {
	return a.threadID == b.threadID &&
		a.msgID == b.msgID &&
		a.role == b.role &&
		a.isPeerCard == b.isPeerCard &&
		a.isLiveStatus == b.isLiveStatus &&
		a.chunkIdx == b.chunkIdx
}

type timelineRowKey struct {
	threadID string
	msgID    int
	chunkIdx int
}

func logicalTimelineRowCount(items []timelineRowItem) int {
	n := 0
	for _, it := range items {
		if !it.isLiveStatus && it.chunkIdx == 0 {
			n++
		}
	}
	return n
}

func logicalTimelineRowItems(items []timelineRowItem) []timelineRowItem {
	needsFilter := false
	for _, it := range items {
		if it.isLiveStatus || it.chunkIdx > 0 {
			needsFilter = true
			break
		}
	}
	if !needsFilter {
		return items
	}
	out := make([]timelineRowItem, 0, len(items))
	for _, it := range items {
		if !it.isLiveStatus && it.chunkIdx == 0 {
			out = append(out, it)
		}
	}
	return out
}

func timelineRowToMsgIdx(items []timelineRowItem, rowIdx int) int {
	if len(items) == 0 || rowIdx < 0 {
		return -1
	}
	if rowIdx >= len(items) {
		rowIdx = len(items) - 1
	}
	msgIdx := -1
	for i := 0; i <= rowIdx; i++ {
		if !items[i].isLiveStatus && items[i].chunkIdx == 0 {
			msgIdx++
		}
	}
	if msgIdx < 0 {
		return -1
	}
	return msgIdx
}

func timelineMsgToFirstRowIdx(items []timelineRowItem, msgIdx int) int {
	if len(items) == 0 || msgIdx < 0 {
		return -1
	}
	curMsg := -1
	lastMsgRow := -1
	for i, it := range items {
		if it.isLiveStatus {
			continue
		}
		lastMsgRow = i
		if it.chunkIdx == 0 {
			curMsg++
			if curMsg == msgIdx {
				return i
			}
		}
	}
	return lastMsgRow
}

func timelineMsgToLastRowIdx(items []timelineRowItem, msgIdx int) int {
	first := timelineMsgToFirstRowIdx(items, msgIdx)
	if first < 0 || first >= len(items) {
		return first
	}
	cnt := items[first].chunkCount
	if cnt <= 1 {
		return first
	}
	last := first + cnt - 1
	if last >= len(items) {
		last = len(items) - 1
	}
	return last
}

func (app *App) timelineMessageChunkCount(msg *timelineMessage, msgIdx int) int {
	if msg == nil || msg.PeerCard != nil || msg.Role != protocol.RoleAssistant {
		return 1
	}
	isVisualMsg := app.vimEnabled && msgIdx == app.timelineVisualMsgIdx && app.timelineVisualCtrl != nil
	isFlashActive := app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != ""
	if isVisualMsg || isFlashActive {
		return 1
	}
	threshold := largeMarkdownChunkThreshold
	if !msg.Done {
		threshold = largeMarkdownStreamChunkThreshold
	}
	if len(msg.Content) <= threshold {
		return 1
	}
	entry := app.cachedMarkdownChunks(msg.Content, !msg.Done)
	if len(entry.chunks) > 1 {
		return len(entry.chunks)
	}
	return 1
}

func (app *App) timelineMessageChunkText(msg *timelineMessage, chunkIdx int) string {
	if msg == nil {
		return ""
	}
	entry := app.cachedMarkdownChunks(msg.Content, !msg.Done)
	if len(entry.chunks) <= 1 {
		if chunkIdx == 0 {
			return msg.Content
		}
		return ""
	}
	return entry.chunkForDisplay(chunkIdx)
}

func (app *App) buildTimelineRowItems() []timelineRowItem {
	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		if dm := app.pendingDraftUserMessage(th); dm != nil {
			rows := []timelineRowItem{{
				threadID:   draftPendingThreadID,
				msgID:      dm.ID,
				role:       dm.Role,
				isPeerCard: false,
				chunkIdx:   0,
				chunkCount: 1,
			}}
			if app.resolveTimelineLiveStatus(th).Active {
				rows = append(rows, timelineRowItem{
					threadID:     draftPendingThreadID,
					msgID:        liveStatusRowMsgID,
					isLiveStatus: true,
					chunkIdx:     0,
					chunkCount:   1,
				})
			}
			return rows
		}
		if th != nil && app.resolveTimelineLiveStatus(th).Active {
			return []timelineRowItem{{
				threadID:     th.ID,
				msgID:        liveStatusRowMsgID,
				isLiveStatus: true,
				chunkIdx:     0,
				chunkCount:   1,
			}}
		}
		return nil
	}
	out := make([]timelineRowItem, 0, len(th.Messages)+1)
	for msgIdx, msg := range th.Messages {
		if msg == nil {
			continue
		}
		chunkCount := app.timelineMessageChunkCount(msg, msgIdx)
		for ci := range chunkCount {
			out = append(out, timelineRowItem{
				threadID:   th.ID,
				msgID:      msg.ID,
				role:       msg.Role,
				isPeerCard: msg.PeerCard != nil,
				chunkIdx:   ci,
				chunkCount: chunkCount,
			})
		}
	}
	if app.resolveTimelineLiveStatus(th).Active {
		out = append(out, timelineRowItem{
			threadID:     th.ID,
			msgID:        liveStatusRowMsgID,
			isLiveStatus: true,
			chunkIdx:     0,
			chunkCount:   1,
		})
	}
	return out
}

func (app *App) timelineRowItemsMemoKey() timelineRowMemoKey {
	key := timelineRowMemoKey{
		vimEnabled: app.vimEnabled,
		visualIdx:  app.timelineVisualMsgIdx,
	}
	if app.timelineListRev != nil {
		key.listRev = app.timelineListRev.Peek()
	}
	if app.isFlashActive() && app.flashRuntime != nil && app.flashRuntime.Query() != "" {
		key.flashActive = true
	}
	th := app.activeThread()
	if th != nil {
		key.hasThread = true
		key.threadID = th.ID
		key.msgCount = len(th.Messages)
		var h uint64 = 14695981039346656037
		mix := func(v uint64) {
			h ^= v
			h *= 1099511628211
		}
		for _, m := range th.Messages {
			if m == nil {
				mix(0x9e3779b97f4a7c15)
				continue
			}
			mix(uint64(m.ID))
			mix(uint64(len(m.Content)))
			if m.Done {
				mix(1)
			} else {
				mix(2)
			}
			if m.PeerCard != nil {
				mix(3)
			}
		}
		key.msgSig = h
	}
	if dm := app.pendingDraftUserMessage(th); dm != nil {
		key.draftActive = true
		key.draftPrompt = dm.Content
		key.draftAttHash = uint64(len(dm.Attachments))*131 + uint64(len(dm.RawAttachments))
	}
	if app.resolveTimelineLiveStatus(th).Active {
		key.liveActive = true
	}
	return key
}

// currentTimelineRowItems reuses the active timelineRowItem slice across
// scroll/anchor/range helpers instead of rebuilding it per call.
func (app *App) currentTimelineRowItems() []timelineRowItem {
	c := app.ensureMarkdownMetaCache()
	if c == nil {
		return app.buildTimelineRowItems()
	}
	key := app.timelineRowItemsMemoKey()
	c.mu.Lock()
	if c.rowMemoValid && c.rowMemo.key == key {
		items := c.rowMemo.items
		c.mu.Unlock()
		return items
	}
	c.mu.Unlock()
	items := app.buildTimelineRowItems()
	c.mu.Lock()
	c.rowMemo = timelineRowMemoState{key: key, items: items}
	c.rowMemoValid = true
	c.mu.Unlock()
	return items
}

func (app *App) timelineFirstRowForMsgIdx(msgIdx int) int {
	if msgIdx < 0 {
		return 0
	}
	items := app.currentTimelineRowItems()
	row := timelineMsgToFirstRowIdx(items, msgIdx)
	if row < 0 {
		return 0
	}
	return row
}

func (app *App) timelineRowRangeToMsgRange(firstRow, lastRow int) (firstMsg, lastMsg int, ok bool) {
	items := app.currentTimelineRowItems()
	if len(items) == 0 || lastRow < firstRow || firstRow < 0 || firstRow >= len(items) {
		return 0, 0, false
	}
	if lastRow >= len(items) {
		lastRow = len(items) - 1
	}
	firstMsg = timelineRowToMsgIdx(items, firstRow)
	lastMsg = timelineRowToMsgIdx(items, lastRow)
	if firstMsg < 0 || lastMsg < firstMsg {
		return 0, 0, false
	}
	return firstMsg, lastMsg, true
}

func (app *App) timelineRowForOutlineHeading(msgIdx int, heading protocol.OutlineHeading) int {
	items := app.currentTimelineRowItems()
	firstRow := timelineMsgToFirstRowIdx(items, msgIdx)
	if firstRow < 0 {
		return 0
	}
	if firstRow >= len(items) || items[firstRow].chunkCount <= 1 {
		return firstRow
	}
	msgs := app.activeTimelineMessages()
	if msgIdx < 0 || msgIdx >= len(msgs) || msgs[msgIdx] == nil {
		return firstRow
	}
	entry := app.cachedMarkdownChunks(msgs[msgIdx].Content, !msgs[msgIdx].Done)
	for ci, chunk := range entry.chunks {
		for _, ch := range client.ExtractMarkdownOutline(chunk) {
			if (heading.Slug != "" && ch.Slug == heading.Slug) || (heading.Title != "" && ch.Title == heading.Title && ch.Level == heading.Level) {
				target := firstRow + ci
				if target < len(items) {
					return target
				}
				return firstRow
			}
		}
	}
	return firstRow
}

const (
	draftPendingThreadID = "__draft_pending__"
	draftPendingMsgID    = -9001
)

func (app *App) pendingDraftUserMessage(th *threadItem) *timelineMessage {
	if !app.sessionCreateInFlight || strings.TrimSpace(app.draftPendingPrompt) == "" {
		return nil
	}
	if th != nil && (len(th.Messages) > 0 || app.draftPendingSessionID == "" || th.ID != app.draftPendingSessionID) {
		return nil
	}
	return &timelineMessage{
		ID:             draftPendingMsgID,
		MsgKey:         "draft-pending-user",
		Role:           protocol.RoleUser,
		Content:        app.draftPendingPrompt,
		Attachments:    app.draftPendingAttachments,
		RawAttachments: app.draftPendingRawAttachments,
		Done:           true,
		IsOptimistic:   true,
	}
}

func (app *App) activeTimelineMessages() []*timelineMessage {
	th := app.activeThread()
	if th != nil && len(th.Messages) > 0 {
		return th.Messages
	}
	if dm := app.pendingDraftUserMessage(th); dm != nil {
		return []*timelineMessage{dm}
	}
	return nil
}

func (app *App) resolveTimelineMessage(threadID string, msgID int, msgIdxFn func() int) (*threadItem, *timelineMessage) {
	if threadID == draftPendingThreadID && msgID == draftPendingMsgID {
		th := app.activeThread()
		return th, app.pendingDraftUserMessage(th)
	}
	th := app.activeThread()
	if th == nil || th.ID != threadID {
		th = nil
		for _, cand := range app.flatThreads {
			if cand != nil && cand.ID == threadID {
				th = cand
				break
			}
		}
		if th == nil {
			for _, pg := range app.projects {
				if pg == nil {
					continue
				}
				for _, cand := range pg.Threads {
					if cand != nil && cand.ID == threadID {
						th = cand
						break
					}
				}
				if th != nil {
					break
				}
			}
		}
		if th == nil && app.ephemeralThreads != nil {
			th = app.ephemeralThreads[threadID]
		}
	}
	if th == nil || len(th.Messages) == 0 {
		return th, nil
	}
	if msgIdxFn != nil {
		idx := ui.Untrack(msgIdxFn)
		if idx >= 0 && idx < len(th.Messages) && th.Messages[idx] != nil && th.Messages[idx].ID == msgID {
			return th, th.Messages[idx]
		}
	}
	for _, m := range th.Messages {
		if m != nil && m.ID == msgID {
			return th, m
		}
	}
	return th, nil
}

func (app *App) renderChatPane(_ ThemeSpec) {
	c := ui.Current()

	listItems := ui.NewMemoFunc(func() []timelineRowItem {
		ensureString(&app.activeThreadIDSig).Get()
		if app.timelineListRev != nil {
			app.timelineListRev.Get()
		}
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.vimRev.Get()
		app.overlayRev.Get()
		return app.buildTimelineRowItems()
	}, slices.Equal)

	ui.Column().Key("chat-pane").
		Style(style.Width(style.Fill), style.Height(style.Fill)).
		OnFileDragOver(func(over bool) {
			ensureBool(&app.composerFileDragOver).Set(over)
		}).
		OnFileDrop(func(files []string) {
			ensureBool(&app.composerFileDragOver).Set(false)
			app.handleDroppedLocalFiles(files)
		}).
		Children(func() {
			// Centered MessagesTimeline with optional right-edge Turn Minimap Rail
			timelineRow := ui.Row().Style(style.Grow(1), style.Width(style.Fill))
			timelineRow.OnPressInside(func() {
				if app.timelineVisualMsgIdx >= 0 {
					return
				}
				mode := app.vim.Mode()
				ctx := app.vim.Context()
				if mode == vim.ModeTerminal ||
					mode == vim.ModePicker ||
					mode == vim.ModeDiffNote ||
					mode == vim.ModeCommand ||
					(ctx == vim.CtxComposer && mode == vim.ModeInsert) ||
					(ctx == vim.CtxOverlay && mode == vim.ModeInsert) {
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

			timelineRow.Children(func() {
				detachedSig := ui.NewSignal(app.timelineScrollDetached)
				ui.Box().Key("messages-timeline-viewport").
					Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).
					Children(func() {
						listEl := bindList(&app.timelineList, ui.List(listItems, func(it timelineRowItem) timelineRowKey {
							return timelineRowKey{threadID: it.threadID, msgID: it.msgID, chunkIdx: it.chunkIdx}
						}, func(it timelineRowItem, r ui.ListRow) {
							rowIdx := ui.Untrack(r.Index)
							logicalIdxFn := func() int {
								return timelineRowToMsgIdx(listItems.Get(), r.Index())
							}
							app.renderTimelineMessage(app.currentTheme(), it, logicalIdxFn, rowIdx)
						}))
						listEl = listEl.EstimatedRowHeight(140).FollowEnd()
						listEl.Key("messages-timeline").
							TrackScroll(app.timelineScroll).
							Role(ui.RoleLog).
							Style(
								style.Width(style.Fill),
								style.Height(style.Fill),
								style.Gap(0),
								style.Dynamic(func() style.Attr {
									winH := c.Size().Get().Height
									padV := float32(18)
									if winH > 0 && winH < 620 {
										padV = Space1
									}
									return style.Padding(padV, 24)
								}),
							)

						// Render empty/draft states outside the virtual ui.List so dynamic text updates
						// always run normal non-virtual flexbox layout even when the viewport size is unchanged.
						ui.Show(func() bool {
							return len(listItems.Get()) == 0
						}, func() {
							ui.Column().Key("messages-timeline-empty").
								Style(
									style.Position(style.Absolute),
									style.Top(0),
									style.Right(0),
									style.Bottom(0),
									style.Left(0),
									style.Padding(18, 24),
									style.Gap(Space3),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Overflow(style.Scroll),
									transitionViewCrossfade().attr(),
								).
								Children(func() {
									ui.Show(func() bool {
										app.timelineRev.Get()
										app.sidebarRev.Get()
										app.shellRev.Get()
										app.composerRev.Get()
										return !(app.activeThread() == nil && app.sessionCreateInFlight)
									}, func() {
										renderMascotIfRoom(mascotWelcome, mascotTimelineHeightDp, mascotLandingMinHeightDp)
									})
									ui.Dynamic(func() {
										app.timelineRev.Get()
										app.sidebarRev.Get()
										app.shellRev.Get()
										app.composerRev.Get()
										app.vimRev.Get()
										app.themeRev.Get()
										m := app.msgs()
										th := app.activeThread()
										if th == nil && app.sessionCreateInFlight {
											startHarness := app.draftStartingHarness
											if startHarness == "" {
												startHarness = app.effectiveComposerHarness()
											}
											statusText := app.composerStartingStatusText(startHarness)
											c := ui.Current()
											ui.Row().
												Key("draft-starting-status").
												Role(ui.RoleStatus).
												Label(statusText).
												Style(
													style.Align(style.Center),
													style.Gap(SpaceTight),
													style.Background(style.Palette.Accent.Alpha(0.14)),
													style.Padding(4, 10),
													style.Radius(RadiusMD),
												).
												Children(func() {
													renderInlineSpinnerBox(
														"draft-starting-spinner",
														14,
														style.Palette.Accent,
														style.Palette.TextMuted,
														"",
														app.shouldAnimateThinkingIn(c),
														c != nil && c.Preferences().ReduceMotion,
													)
													ui.Text(statusText).Style(
														style.FontSize(12),
														style.FontWeight(style.Bold),
														style.TextColor(style.Palette.Accent),
													)
												})
											return
										}
										if th == nil {
											if pg := app.activeProject(); pg != nil {
												harnessLabel := string(app.effectiveComposerHarness())
												var draftHint string
												if !pg.IsGit() {
													draftHint = m.TimelineDraftReadyHintFolder(pg.Name, harnessLabel)
													if !app.vimEnabled {
														draftHint = m.TimelineDraftReadyHintFolderStandard(pg.Name, harnessLabel)
													}
												} else {
													draftBr := app.resolveDraftBranch(pg)
													draftHint = m.TimelineDraftReadyHint(pg.Name, draftBr, harnessLabel, app.vim.InsertHintKey())
													if !app.vimEnabled {
														draftHint = m.TimelineDraftReadyHintStandard(pg.Name, draftBr, harnessLabel)
													}
												}
												ui.Text(draftHint).
													Style(style.TextColor(style.Palette.TextMuted), style.MaxWidth(640), style.TextAlign(style.Center))
												return
											}
										}
										emptyHint := m.TimelineEmptyHint(app.vim.InsertHintKey())
										if !app.vimEnabled {
											emptyHint = m.TimelineEmptyHintStandard()
										}
										ui.Text(emptyHint).
											Style(style.TextColor(style.Palette.TextMuted), style.MaxWidth(640), style.TextAlign(style.Center))
									})
								})
						})

						// Long-conversation turn rail: overlaid inside the 24px right padding gutter
						// so showing/hiding it when scrollMaxY crosses 0 never squeezes content width
						// or triggers full-thread text reflow (signoff D8-B).
						ui.Show(func() bool {
							return timelineShowsTurnRail(logicalTimelineRowCount(listItems.Get()), app.timelineScroll.MaxY())
						}, func() {
							app.renderTimelineTurnRail(app.currentTheme(), listItems)
						})

						// Floating "↓ Latest" jump pill anchored cleanly right above the Composer dock
						// only when scrolled away from the live tail (app.timelineScrollDetached == true).
						ui.Show(func() bool {
							detachedSig.Get()
							ensureInt(&app.focusedMsgIdxSig).Get()
							app.timelineRev.Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							items := listItems.Get()
							_ = app.timelineScroll.Y()
							_ = app.timelineScroll.MaxY()
							_ = app.timelineList.AtEnd()
							return len(items) > 0 && app.timelineScrollDetached
						}, func() {
							ui.Row().Key("timeline-jump-latest-wrap").
								PassThrough(true).
								Style(
									style.Position(style.Absolute),
									style.Left(0),
									style.Right(0),
									style.Bottom(Space2),
									style.Justify(style.Center),
									style.ZIndex(3),
								).
								Children(func() {
									jumpBtn := ui.ButtonBase().Key("btn-timeline-jump-latest").
										Role(ui.RoleButton).
										Label(func() string {
											app.shellRev.Get()
											app.themeRev.Get()
											return app.msgs().TimelineJumpLatestLabel()
										}).
										KeepFocus().
										TabStop(false).
										Style(
											style.Height(28),
											style.Padding(0, SpaceSnug),
											style.Gap(Space1),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Radius(RadiusLG),
											style.Cursor(style.CursorPointer),
											transitionInlineTray().attr(),
											style.Dynamic(func() style.Attr {
												app.themeRev.Get()
												spec := app.currentTheme()
												return style.Of(
													style.Background(spec.Tokens.PopoverBg),
													style.BorderWidth(1),
													style.BorderColor(spec.Tokens.HairlineBorder),
													style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: spec.Tokens.ComposerShadow}),
													style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(spec.Tokens.HairlineBorder)),
													style.Pressed(style.Background(spec.Tokens.MenuSelectedBg), style.BorderWidth(1), style.BorderColor(spec.Tokens.HairlineBorder)),
												)
											}),
										)
									jumpBtn.OnClick(func() {
										app.scrollTimelineToLatestOnSend()
										detachedSig.Set(false)
										app.notifyTimeline()
									})
									jumpBtn.Children(func() {
										ui.Text("↓").
											AccessHidden(true).
											Style(
												style.FontSize(12),
												style.FontWeight(style.Medium),
												style.SingleLine(true),
												style.TextColor(style.Palette.TextMuted),
											)
										ui.Text(func() string {
											app.shellRev.Get()
											app.themeRev.Get()
											return app.msgs().TimelineJumpLatest()
										}).Style(
											style.Font(platformChatFont()),
											style.FontSize(12),
											style.FontWeight(style.Medium),
											style.SingleLine(true),
											style.TextColor(style.Palette.Text),
										)
									})
								})
						})
					})

				// Reactive timeline auto-scroll, pin-to-latest, thread-switch reset,
				// and viewport focus tracking — kept outside View/Effect so writes are clean.
				// Subscribe to listItems (not timelineRev/sidebarRev/shellRev directly)
				// so ui.List's internal bindItems watch (registered first on listItems)
				// always updates the virtual list count before this watch calls ScrollToEnd.
				type timelineScrollSyncSnap struct {
					threadID      string
					rowCount      int
					tailID        int
					tailChunk     int
					hasLiveStatus bool
					scrollY       float32
					scrollMaxY    float32
					atEnd         bool
					resetPending  bool
					pinToLatest   bool
				}
				ui.Watch(func() timelineScrollSyncSnap {
					items := listItems.Get()
					sy := app.timelineScroll.Y()
					sMaxY := app.timelineScroll.MaxY()
					atEnd := app.timelineList.AtEnd()
					tid := ""
					cnt := len(items)
					tailID := 0
					tailChunk := 0
					hasLiveStatus := false
					if cnt > 0 {
						tid = items[0].threadID
						if items[cnt-1].isLiveStatus {
							hasLiveStatus = true
						}
						for i := cnt - 1; i >= 0; i-- {
							if !items[i].isLiveStatus {
								tailID = items[i].msgID
								tailChunk = items[i].chunkIdx
								break
							}
						}
					} else if th := app.activeThread(); th != nil {
						tid = th.ID
					}
					return timelineScrollSyncSnap{
						threadID:      tid,
						rowCount:      cnt,
						tailID:        tailID,
						tailChunk:     tailChunk,
						hasLiveStatus: hasLiveStatus,
						scrollY:       sy,
						scrollMaxY:    sMaxY,
						atEnd:         atEnd,
						resetPending:  app.timelineResetPending,
						pinToLatest:   app.timelinePinToLatest,
					}
				}, func(cur, prev timelineScrollSyncSnap) {
					prevFocused := app.focusedMsgIdx
					nextFocused := prevFocused
					prevVisual := app.timelineVisualMsgIdx
					items := listItems.Peek()
					msgs := app.activeTimelineMessages()
					if app.timelineVisualMsgIdx >= len(msgs) {
						app.timelineVisualMsgIdx = -1
						app.timelineVisualCtrl = nil
					}
					if app.timelineResetPending {
						app.timelineResetPending = false
						if len(msgs) == 0 {
							app.timelineScroll.ScrollTo(0, 0)
						} else if !app.timelineScrollDetached {
							app.timelineList.ScrollToEnd()
						}
					}

					clampFocusedToVisible := func() bool {
						firstRow, lastRow := app.timelineList.Visible()
						if lastRow < firstRow || firstRow < 0 || firstRow >= len(items) {
							return false
						}
						if lastRow >= len(items) {
							lastRow = len(items) - 1
						}
						firstMsg := timelineRowToMsgIdx(items, firstRow)
						lastMsg := timelineRowToMsgIdx(items, lastRow)
						if firstMsg < 0 || lastMsg < firstMsg || lastMsg >= len(msgs) {
							return false
						}
						if nextFocused < firstMsg {
							nextFocused = firstMsg
						}
						if nextFocused > lastMsg {
							nextFocused = lastMsg
						}
						return true
					}

					scrollChangedThisFrame := false
					if cur.threadID != app.lastTimelineThreadID {
						if app.lastTimelineThreadID != "" {
							if len(msgs) == 0 {
								app.timelineScroll.ScrollTo(0, 0)
							} else {
								app.timelineList.ScrollToEnd()
							}
							app.timelineScrollDetached = false
							app.timelineProgrammaticScroll = true
							app.timelinePinToLatest = true
						}
						if len(msgs) > 0 && (nextFocused < 0 || nextFocused >= len(msgs) || app.timelinePinToLatest) {
							nextFocused = len(msgs) - 1
						}
						app.lastTimelineThreadID = cur.threadID
						app.lastTimelineMsgCount = len(msgs)
						app.lastTimelineLastMsgID = cur.tailID
						app.lastTimelineScrollY = cur.scrollY
						if cur.threadID == "" {
							app.timelineProgrammaticScroll = false
						}
						if len(msgs) > 0 && app.timelinePinToLatest && cur.atEnd && cur.scrollMaxY > 0 {
							app.timelinePinToLatest = false
						}
					} else if len(msgs) > 0 {
						msgsAdvanced := len(msgs) > app.lastTimelineMsgCount || cur.tailID != app.lastTimelineLastMsgID
						scrollDelta := cur.scrollY - app.lastTimelineScrollY
						if scrollDelta > 1 || scrollDelta < -1 {
							scrollChangedThisFrame = true
						}
						wasProgrammatic := app.timelineProgrammaticScroll
						if scrollChangedThisFrame && app.timelineProgrammaticScroll {
							app.timelineProgrammaticScroll = false
						}
						curDistFromEnd := cur.scrollMaxY - cur.scrollY
						prevDistFromEnd := prev.scrollMaxY - prev.scrollY
						// Manual scroll up while pinned cancels the pin so user intent wins.
						// Never cancel pin or detach while cur.atEnd is true (e.g. scrollMaxY contracted).
						if app.timelinePinToLatest && !wasProgrammatic && !cur.atEnd && cur.scrollMaxY > 0 &&
							scrollDelta < -2 && curDistFromEnd > prevDistFromEnd+2 {
							app.timelinePinToLatest = false
							app.timelineScrollDetached = true
						}
						if app.timelinePinToLatest {
							nextFocused = len(msgs) - 1
							needJump := !cur.atEnd
							if needJump {
								app.timelineList.ScrollToEnd()
								app.timelineProgrammaticScroll = true
							}
							if cur.atEnd && (msgsAdvanced || cur.scrollMaxY > 0) {
								app.timelinePinToLatest = false
							}
						} else if msgsAdvanced {
							wasFollowing := cur.atEnd || (app.lastTimelineMsgCount > 0 && nextFocused >= app.lastTimelineMsgCount-1)
							if wasFollowing && app.timelineVisualMsgIdx < 0 {
								nextFocused = len(msgs) - 1
							}
						} else if scrollChangedThisFrame && !wasProgrammatic && cur.scrollMaxY > 0 {
							if cur.atEnd || cur.scrollY >= cur.scrollMaxY-4 {
								nextFocused = len(msgs) - 1
								app.syncFocusToViewport = false
								app.timelineScrollDetached = false
								if !cur.atEnd {
									app.timelineList.ScrollToEnd()
								}
							} else if curDistFromEnd > prevDistFromEnd+1 || !prev.atEnd {
								if cur.scrollY <= 1 {
									nextFocused = 0
									app.syncFocusToViewport = false
									app.timelineScrollDetached = true
								} else {
									app.timelineScrollDetached = true
									app.syncFocusToViewport = true
									clampFocusedToVisible()
								}
							}
						}
						app.lastTimelineMsgCount = len(msgs)
						app.lastTimelineLastMsgID = cur.tailID
						app.lastTimelineScrollY = cur.scrollY
					} else {
						app.lastTimelineMsgCount = 0
						app.lastTimelineLastMsgID = 0
						app.lastTimelineScrollY = cur.scrollY
					}

					if app.syncFocusToViewport && len(msgs) > 0 {
						if cur.scrollMaxY > 0 && cur.scrollY >= cur.scrollMaxY-2 {
							nextFocused = len(msgs) - 1
							app.syncFocusToViewport = false
						} else if cur.scrollMaxY > 0 && cur.scrollY <= 1 {
							nextFocused = 0
							app.syncFocusToViewport = false
						} else if clampFocusedToVisible() && !scrollChangedThisFrame {
							app.syncFocusToViewport = false
						}
					}

					if nextFocused != prevFocused {
						app.setFocusedMsgIdx(nextFocused)
					} else if app.focusedMsgIdxSig != nil && app.focusedMsgIdxSig.Peek() != nextFocused {
						app.focusedMsgIdxSig.Set(nextFocused)
					}
					if detachedSig.Peek() != app.timelineScrollDetached {
						detachedSig.Set(app.timelineScrollDetached)
					}
					if app.timelineVisualMsgIdx != prevVisual {
						app.notifyTimeline()
					}
				})
			})

			// Centered floating Composer dock with telescoping step-narrower trays above
			composerMaxW := ComposerMaxWidth
			ui.Row().
				Style(
					style.Width(style.Fill),
					style.Justify(style.Center),
					style.Padding(func() style.Edges {
						dockWinH := c.Size().Get().Height
						if dockWinH > 0 && dockWinH < 620 {
							return style.Pad(0, 10, Space1, 10)
						}
						return style.Pad(0, 20, SpaceSnug, 20)
					}),
				).
				Children(func() {
					ui.Column().
						Style(
							style.Grow(1),
							style.MinWidth(0),
							style.MaxWidth(composerMaxW),
							style.Align(style.Center),
							style.Gap(func() float32 {
								dockWinH := c.Size().Get().Height
								if dockWinH > 0 && dockWinH < 620 {
									return Space1
								}
								return SpaceTight
							}),
						).
						Children(func() {
							ui.Show(func() bool {
								app.timelineRev.Get()
								app.overlayRev.Get()
								return app.timelineSearchOpen || app.timelineSearchConfirmed != ""
							}, func() {
								app.renderTimelineSearchBar(app.currentTheme())
							})

							ui.Show(func() bool {
								app.planRev.Get()
								app.shellRev.Get()
								app.sidebarRev.Get()
								return len(app.planSteps) > 0
							}, func() {
								app.renderPlanTray(app.currentTheme(), app.activeThread(), ControlTrayWidth(composerMaxW, 2))
							})

							ui.Show(func() bool {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.shellRev.Get()
								ensureString(&app.activeThreadIDSig).Get()
								return app.shouldShowSubagentTray(app.activeThread())
							}, func() {
								app.renderActiveSubagentsTray(app.currentTheme(), app.activeThread(), ControlTrayWidth(composerMaxW, 1))
							})

							ui.Show(func() bool {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.shellRev.Get()
								cur := app.activeThread()
								return cur != nil && len(cur.QueuedTurns) > 0
							}, func() {
								app.renderQueueTray(app.currentTheme(), app.activeThread(), ControlTrayWidth(composerMaxW, 1))
							})

							ui.Show(func() bool {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.shellRev.Get()
								cur := app.activeThread()
								return cur != nil && cur.LastError != nil
							}, func() {
								app.renderSessionErrorCard(app.currentTheme(), app.activeThread(), ControlTrayWidth(composerMaxW, 1))
							})

							ui.Show(func() bool {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.shellRev.Get()
								cur := app.activeThread()
								return cur != nil && cur.PendingApproval != nil && !isQuestionApproval(cur.PendingApproval)
							}, func() {
								app.renderApprovalBanner(app.currentTheme(), app.activeThread(), nil, ControlTrayWidth(composerMaxW, 1))
							})

							ui.Show(func() bool {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.shellRev.Get()
								cur := app.activeThread()
								return cur != nil && isQuestionApproval(cur.PendingApproval)
							}, func() {
								app.renderStructuredQuestionCard(app.currentTheme(), app.activeThread(), ControlTrayWidth(composerMaxW, 1))
							})

							app.renderFloatingComposer(app.currentTheme(), nil)
							app.renderComposerFooter(app.currentTheme(), nil)
						})
				})
		})
}

func (app *App) renderTimelineSearchBar(_ ThemeSpec) {
	ui.Row().Key("timeline-search-bar").
		Role(ui.RoleSearch).
		Style(
			style.Width(style.Fill),
			style.Padding(6, 12),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(8),
			transitionInlineBanner().attr(),
			style.Dynamic(func() style.Attr {
				app.timelineRev.Get()
				app.overlayRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				borderCol := style.Palette.Border
				if app.timelineSearchOpen {
					borderCol = spec.StatusCommand
				}
				return style.Of(
					style.Background(spec.ComposerBg),
					style.BorderWidth(1),
					style.BorderColor(borderCol),
				)
			}),
		).
		Children(func() {
			ui.Text(func() string {
				app.timelineRev.Get()
				app.overlayRev.Get()
				if app.timelineSearchBackward {
					return "?"
				}
				return "/"
			}).Style(
				style.FontSize(13),
				style.FontWeight(style.Bold),
				style.TextColor(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().StatusCommand
				}),
			)

			ui.Show(func() bool {
				app.timelineRev.Get()
				app.overlayRev.Get()
				return app.timelineSearchOpen
			}, func() {
				inp := ui.TextInput(ensureString(&app.timelineSearchQuery)).
					Placeholder(func() string {
						app.themeRev.Get()
						return app.msgs().TimelineSearchPlaceholder()
					}).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							app.closeTimelineSearch(false)
							return true
						}
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							ensureString(&app.timelineSearchQuery).Set(k.Text())
							app.closeTimelineSearch(true)
							return true
						}
						return false
					}).
					Key("timeline-search-input").
					Ref(&app.timelineSearchHandle).
					AutoFocus().
					Label(func() string {
						app.themeRev.Get()
						return app.msgs().TimelineSearchPlaceholder()
					}).
					Style(style.Grow(1))

				inp.OnChange(func() {
					app.updateTimelineSearchLive()
				})
				inp.OnFocus(func(focused bool) {
					if focused {
						app.timelineSearchWasFocused = true
						app.timelineSearchFocusPending = false
						return
					}
					if app.timelineSearchWasFocused && app.timelineSearchOpen {
						app.closeTimelineSearch(true)
					}
				})

				ui.Watch(func() uint64 {
					return app.timelineRev.Get() + app.overlayRev.Get()
				}, func(_, _ uint64) {
					if app.timelineSearchFocusPending && app.timelineSearchOpen {
						app.timelineSearchFocusPending = false
						if app.timelineSearchHandle.Valid() {
							app.timelineSearchHandle.Focus()
						}
					}
				})
			}, func() {
				ui.Text(func() string {
					app.timelineRev.Get()
					app.overlayRev.Get()
					return app.timelineSearchConfirmed
				}).Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text), style.Grow(1)).
					TruncateMiddle()
			})

			searchCountState := func() (hasQuery bool, cur, total int) {
				app.timelineRev.Get()
				app.overlayRev.Get()
				activeQuery := app.activeTimelineSearchQuery()
				if strings.TrimSpace(activeQuery) == "" {
					return false, 0, 0
				}
				matches := app.timelineSearchMatches(activeQuery)
				if len(matches) == 0 {
					return true, 0, 0
				}
				return true, max(0, min(app.timelineSearchMatchIdx, len(matches)-1)) + 1, len(matches)
			}

			ui.Show(func() bool {
				hasQuery, _, total := searchCountState()
				return hasQuery && total > 0
			}, func() {
				ui.Text(func() string {
					app.themeRev.Get()
					app.shellRev.Get()
					_, cur, total := searchCountState()
					if total == 0 {
						return ""
					}
					return app.msgs().TimelineSearchMatches(cur, total)
				}).Key("timeline-search-count").
					Role(ui.RoleStatus).
					Style(
						style.FontSize(11),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.TextColor(style.Palette.Accent),
						style.Background(style.Palette.Accent.Alpha(0.14)),
						style.Padding(2, 6),
						style.Radius(4),
					).
					ContentTransition(contentTransitionNumeric())
			})

			ui.Show(func() bool {
				hasQuery, _, total := searchCountState()
				return hasQuery && total == 0
			}, func() {
				ui.Text(func() string {
					app.themeRev.Get()
					app.shellRev.Get()
					return app.msgs().TimelineSearchNoMatch()
				}).Key("timeline-search-nomatch").
					Role(ui.RoleStatus).
					Style(
						style.FontSize(11),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.TextColor(func() style.Color {
							app.themeRev.Get()
							return app.currentTheme().BadgeDeletion
						}),
					)
			})

			ui.Button("✕").Key("btn-timeline-search-close").
				Label(func() string {
					app.themeRev.Get()
					return app.msgs().TimelineSearchCloseLabel()
				}).
				KeepFocus().
				Style(style.Padding(2, 6)).
				OnClick(func() {
					app.closeTimelineSearch(false)
				})
		})
}

func timelineRowTopGap(rowIdx int, item timelineRowItem) float32 {
	if rowIdx <= 0 {
		return 0
	}
	if item.chunkIdx == 0 || item.isLiveStatus {
		return Space4
	}
	return Space3
}

func (app *App) renderTimelineMessage(_ ThemeSpec, item timelineRowItem, msgIdxFn func() int, rowIdx int) {
	if item.isLiveStatus {
		app.renderTimelineBottomLiveStatus(app.currentTheme(), item.threadID)
		return
	}
	c := ui.Current()
	threadID := item.threadID
	msgID := item.msgID
	resolve := func() (*threadItem, *timelineMessage) {
		return app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
	}

	isVisualFn := func() bool {
		app.timelineRev.Get()
		app.vimRev.Get()
		return app.vimEnabled && msgIdxFn() == app.timelineVisualMsgIdx && app.timelineVisualCtrl != nil
	}
	// The focus marker only exists while the timeline itself owns modal focus
	// (Normal / Visual / OpPending in CtxTimeline); CtxChat and the composer
	// never show it (signoff 5.2).
	isFocusedFn := func() bool {
		ensureInt(&app.focusedMsgIdxSig).Get()
		app.timelineRev.Get()
		app.vimRev.Get()
		if !app.vimEnabled {
			return false
		}
		idx := msgIdxFn()
		if idx == app.timelineVisualMsgIdx && app.timelineVisualCtrl != nil {
			return true
		}
		mode := app.vim.Mode()
		return (mode == vim.ModeNormal || mode == vim.ModeVisual || mode == vim.ModeOpPending) &&
			app.vim.Context() == vim.CtxTimeline &&
			idx == app.focusedMsgIdx
	}
	hasFocusedCodeFn := func() bool {
		app.timelineRev.Get()
		app.vimRev.Get()
		if !app.vimEnabled || app.focusedCodeMsgIdx != msgIdxFn() || app.focusedCodeIdx < 0 {
			return false
		}
		_, curMsg := resolve()
		if curMsg == nil {
			return false
		}
		return app.focusedCodeIdx < len(extractFencedCodeBlocks(curMsg.Content))
	}
	flashQueryFn := func() string {
		app.overlayRev.Get()
		app.vimRev.Get()
		if !app.isFlashActive() || app.flashRuntime == nil {
			return ""
		}
		return app.flashRuntime.Query()
	}

	rowAttrs := []style.Attr{style.Width(style.Fill), style.Justify(style.Center)}
	if topGap := timelineRowTopGap(rowIdx, item); topGap > 0 {
		rowAttrs = append(rowAttrs, style.Padding(topGap, 0, 0, 0))
	}
	if item.chunkIdx == 0 {
		rowAttrs = append(rowAttrs, transitionTimelineEntry().attr())
	}
	ui.Row().Style(rowAttrs...).Children(func() {
		// Focus marker: a 3x16 Accent@0.6 tick inside the 8px left slot, aligned
		// with the message's first line, instead of a full-height left border
		// (which ran parallel to the expanded thinking rail).
		tickY := timelineFocusTickOffset(item.role)
		colKey := fmt.Sprintf("timeline-msg-col-%d", msgID)
		if item.chunkIdx > 0 {
			colKey = fmt.Sprintf("timeline-msg-col-%d-c%d", msgID, item.chunkIdx)
		}
		colGap := float32(8)
		if item.chunkCount > 1 && item.chunkIdx > 0 && item.chunkIdx < item.chunkCount-1 {
			colGap = 0
		}
		col := ui.Column().Key(colKey).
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
				style.Gap(colGap),
				style.Padding(0, 0, 0, timelineFocusSlotW),
			)

		if item.chunkIdx == 0 {
			tickFocused := false
			tickCol := style.Transparent
			ui.Effect(func() {
				app.themeRev.Get()
				focused := isFocusedFn()
				visual := isVisualFn()
				spec := app.currentTheme()
				nextCol := spec.Transparent
				if focused {
					if visual {
						nextCol = spec.StatusVisual.Alpha(0.8)
					} else {
						nextCol = style.Palette.Accent.Alpha(0.6)
					}
				}
				if focused != tickFocused || nextCol != tickCol {
					tickFocused = focused
					tickCol = nextCol
					col.Repaint()
				}
			})
			col.Draw(func(p *ui.Painter, r ui.Rect) {
				if !tickFocused {
					return
				}
				p.Fill(ui.Rect{X: r.X, Y: r.Y + tickY, W: timelineFocusTickW, H: timelineFocusTickH}, tickCol, timelineFocusTickW/2)
			})
		}

		col.Children(func() {
			if item.isPeerCard {
				app.renderTimelinePeerCard(app.currentTheme(), threadID, msgID, msgIdxFn, isVisualFn)
				return
			}

			if item.role == protocol.RoleUser {
				ui.Column().Style(style.Width(style.Fill), style.Gap(Space1)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(SpaceTight)).Children(func() {
						ui.Show(func() bool {
							return !isVisualFn()
						}, func() {
							ui.Spacer()
						})
						type optimisticPendingKey struct {
							show         bool
							themeRev     uint64
							reduceMotion bool
						}
						ui.DynamicOn(func() optimisticPendingKey {
							app.timelineRev.Get()
							_, curMsg := resolve()
							show := !isVisualFn() && curMsg != nil && curMsg.IsOptimistic && !curMsg.DeliveryFailed
							return optimisticPendingKey{
								show:         show,
								themeRev:     app.themeRev.Get(),
								reduceMotion: c != nil && c.Preferences().ReduceMotion,
							}
						}, func(k optimisticPendingKey) {
							if !k.show {
								return
							}
							m := app.msgs()
							renderGentleEllipsisLoader(
								fmt.Sprintf("optimistic-dots-%d", msgID),
								style.Palette.TextMuted,
								m.OptimisticPending(),
								func() bool {
									app.timelineRev.Get()
									return app.shouldAnimateThinkingIn(c)
								},
								k.reduceMotion,
							)
						})
						bubbleCol := ui.Column().
							Style(
								style.Padding(10, 14),
								style.Gap(6),
								style.Radius(14),
								style.BorderWidth(1),
								style.Dynamic(func() style.Attr {
									app.timelineRev.Get()
									app.themeRev.Get()
									_, curMsg := resolve()
									visual := isVisualFn()
									focused := isFocusedFn()
									spec := app.currentTheme()
									bubbleBg := spec.SidebarBg
									if spec.Dark && spec.UI != nil {
										bubbleBg = spec.UI.SurfaceHover
									}
									bubbleBorder := style.Palette.Border
									if visual {
										bubbleBorder = spec.StatusVisual
									} else if curMsg != nil && curMsg.DeliveryFailed {
										bubbleBorder = spec.BadgeDeletion
									} else if focused {
										bubbleBorder = style.Palette.Accent
									}
									if visual {
										return style.Of(style.Background(bubbleBg), style.BorderColor(bubbleBorder), style.Width(style.Fill))
									}
									return style.Of(style.Background(bubbleBg), style.BorderColor(bubbleBorder), style.MaxWidth(560), style.MinWidth(0))
								}),
							)
						bubbleCol.Children(func() {
							ui.Show(func() bool {
								app.timelineRev.Get()
								_, curMsg := resolve()
								return curMsg != nil && curMsg.Steered
							}, func() {
								ui.Text(func() string {
									app.themeRev.Get()
									return app.msgs().ComposerSteeredBadge()
								}).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent))
							})
							ui.DynamicOn(func() string {
								app.timelineRev.Get()
								themeRev := app.themeRev.Get()
								_, curMsg := resolve()
								return userBubbleAttachmentsCacheKey(curMsg, themeRev)
							}, func(attKey string) {
								if attKey == "" {
									return
								}
								_, curMsg := resolve()
								if curMsg == nil {
									return
								}
								app.renderUserBubbleAttachments(app.currentTheme(), msgID, curMsg.RawAttachments, curMsg.Attachments)
							})

							type userBodyKey struct {
								isVisual         bool
								hasFocusedCode   bool
								skipEmptyBody    bool
								flashQuery       string
								searchQuery      string
								highlightContent string
								mentionAttKey    string
								themeRev         uint64
							}
							ui.DynamicOn(func() userBodyKey {
								app.timelineRev.Get()
								app.overlayRev.Get()
								tRev := app.themeRev.Get()
								fq := flashQueryFn()
								sq := app.activeTimelineSearchQuery()
								hc := ""
								mAttKey := ""
								skipEmpty := false
								if _, curMsg := resolve(); curMsg != nil {
									hasMentions := strings.ContainsRune(curMsg.Content, '@') && (len(curMsg.RawAttachments) > 0 || len(curMsg.Attachments) > 0)
									if fq != "" || sq != "" || hasMentions {
										hc = curMsg.Content
									}
									if hasMentions {
										mAttKey = userBubbleAttachmentsCacheKey(curMsg, tRev)
									}
									if strings.TrimSpace(curMsg.Content) == "" && (len(curMsg.RawAttachments) > 0 || len(curMsg.Attachments) > 0) {
										skipEmpty = true
									}
								}
								return userBodyKey{
									isVisual:         isVisualFn(),
									hasFocusedCode:   hasFocusedCodeFn(),
									skipEmptyBody:    skipEmpty,
									flashQuery:       fq,
									searchQuery:      sq,
									highlightContent: hc,
									mentionAttKey:    mAttKey,
									themeRev:         tRev,
								}
							}, func(k userBodyKey) {
								spec := app.currentTheme()
								if k.isVisual {
									app.renderTimelineVisualCardBody(spec, threadID, msgID, msgIdxFn)
									return
								}
								if k.hasFocusedCode {
									app.renderTimelineCodeFocusedPill(msgID)
								}
								if k.skipEmptyBody && !k.hasFocusedCode && k.flashQuery == "" && k.searchQuery == "" {
									return
								}
								if k.flashQuery != "" {
									idx := ui.Untrack(msgIdxFn)
									if _, curMsg := resolve(); curMsg != nil {
										if app.renderFlashHighlightedRich(spec, fmt.Sprintf("msg:%d", idx), curMsg.Content, style.Palette.Text) {
											return
										}
									}
								}
								if k.mentionAttKey != "" {
									if _, curMsg := resolve(); curMsg != nil {
										if spans, ok := buildUserBubbleMentionSpans(spec, curMsg.Content, curMsg.RawAttachments, curMsg.Attachments, k.searchQuery); ok {
											ui.Spans(spans).Style(chatProseStyle()).Selectable()
											return
										}
									}
								}
								if k.searchQuery != "" {
									if _, curMsg := resolve(); curMsg != nil {
										if renderSearchHighlightedRich(spec, curMsg.Content, k.searchQuery, style.Palette.Text) {
											return
										}
									}
								}
								ui.Text(func() string {
									app.timelineRev.Get()
									_, curMsg := resolve()
									if curMsg == nil {
										return ""
									}
									return curMsg.Content
								}).Style(chatProseStyle()).Selectable()
							})
						})
					})

					type optimisticFailedKey struct {
						failed      bool
						clientMsgID string
						themeRev    uint64
					}
					ui.DynamicOn(func() optimisticFailedKey {
						app.timelineRev.Get()
						_, curMsg := resolve()
						if curMsg == nil || !curMsg.IsOptimistic || !curMsg.DeliveryFailed {
							return optimisticFailedKey{}
						}
						return optimisticFailedKey{
							failed:      true,
							clientMsgID: curMsg.ClientMsgID,
							themeRev:    app.themeRev.Get(),
						}
					}, func(k optimisticFailedKey) {
						if !k.failed {
							return
						}
						spec := app.currentTheme()
						m := app.msgs()
						clientMsgID := k.clientMsgID
						ui.Row().Role(ui.RoleAlert).Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
							ui.Button(m.OptimisticDeliveryFailed()).Key("btn-retry-"+clientMsgID).
								KeepFocus().
								Style(style.TextColor(spec.BadgeDeletion), style.Padding(2, 8)).
								OnClick(func() {
									app.retryOptimisticMessage(clientMsgID)
								})
							ui.Button(m.OptimisticDismiss()).Key("btn-dismiss-" + clientMsgID).
								KeepFocus().Style(style.Padding(2, 8)).
								OnClick(func() {
									app.dismissOptimisticMessage(clientMsgID)
								})
						})
					})
				})
				return
			}

			if item.role == protocol.RoleSystem {
				app.renderTimelineSystemCard(app.currentTheme(), threadID, msgID, msgIdxFn, isVisualFn, flashQueryFn)
				return
			}

			// Assistant: Harness provenance + Thinking disclosure + Activity summary & details + Content + Files Changed Chip
			isFirstChunk := item.chunkIdx == 0

			if isFirstChunk {
				app.renderAssistantHarnessAndThought(app.currentTheme(), threadID, msgID, msgIdxFn)
				app.renderTimelineActivitySection(app.currentTheme(), threadID, msgID, msgIdxFn)
			}

			type asstBodyKey struct {
				isVisual         bool
				hasFocusedCode   bool
				chunkIdx         int
				isSettledChunk   bool
				useRichOpts      bool
				flashQuery       string
				highlightContent string
				themeRev         uint64
			}
			ui.DynamicOn(func() asstBodyKey {
				app.timelineRev.Get()
				app.overlayRev.Get()
				fq := flashQueryFn()
				hc := ""
				useRichOpts := true
				isSettledChunk := false
				if _, curMsg := resolve(); curMsg != nil {
					chunkCount := app.timelineMessageChunkCount(curMsg, msgIdxFn())
					isSettledChunk = chunkCount > 1 && item.chunkIdx < chunkCount-1
					if isFirstChunk && fq != "" {
						hc = curMsg.Content
					}
					if isSettledChunk || curMsg.Done {
						chunkText := app.timelineMessageChunkText(curMsg, item.chunkIdx)
						useRichOpts = app.cachedMarkdownMeta(chunkText, false).hasRichBlocks
					}
				}
				return asstBodyKey{
					isVisual:         isVisualFn(),
					hasFocusedCode:   isFirstChunk && hasFocusedCodeFn(),
					chunkIdx:         item.chunkIdx,
					isSettledChunk:   isSettledChunk,
					useRichOpts:      useRichOpts,
					flashQuery:       fq,
					highlightContent: hc,
					themeRev:         app.themeRev.Get(),
				}
			}, func(k asstBodyKey) {
				spec := app.currentTheme()
				if k.isVisual {
					if !isFirstChunk {
						return
					}
					ui.Column().Key(fmt.Sprintf("timeline-visual-card-%d", msgID)).
						Style(
							style.Width(style.Fill),
							style.Padding(10, 12),
							style.Gap(8),
							style.Radius(10),
							style.Background(style.Palette.Surface),
							style.BorderWidth(1),
							style.BorderColor(spec.StatusVisual),
						).
						Children(func() {
							app.renderTimelineVisualCardBody(spec, threadID, msgID, msgIdxFn)
						})
					return
				}
				if k.hasFocusedCode {
					app.renderTimelineCodeFocusedPill(msgID)
				}
				if k.flashQuery != "" {
					if !isFirstChunk {
						return
					}
					idx := ui.Untrack(msgIdxFn)
					if _, curMsg := resolve(); curMsg != nil {
						if app.renderFlashHighlightedRich(spec, fmt.Sprintf("msg:%d", idx), curMsg.Content, style.Palette.Text) {
							return
						}
					}
				}
				if isFirstChunk {
					ui.Dynamic(func() {
						app.timelineRev.Get()
						app.overlayRev.Get()
						app.themeRev.Get()
						sq := app.activeTimelineSearchQuery()
						if sq == "" {
							return
						}
						if _, curMsg := resolve(); curMsg != nil {
							app.renderAssistantSearchSnippetPill(app.currentTheme(), curMsg, sq)
						}
					})
				}
				mdOpts := app.markdownOptsFor(k.useRichOpts)
				chunkIdx := item.chunkIdx
				var mv *markdown.ViewElement
				if k.isSettledChunk {
					mv = markdown.View(
						func() string {
							app.timelineRev.Get()
							_, curMsg := resolve()
							return preprocessMarkdownForDisplay(app.timelineMessageChunkText(curMsg, chunkIdx))
						},
						mdOpts,
					)
				} else {
					mv = markdown.Stream(
						func() string {
							app.timelineRev.Get()
							_, curMsg := resolve()
							return preprocessMarkdownForDisplay(app.timelineMessageChunkText(curMsg, chunkIdx))
						},
						func() bool {
							app.timelineRev.Get()
							_, curMsg := resolve()
							if curMsg == nil {
								return true
							}
							return curMsg.Done || !app.shouldAnimateThinkingIn(c)
						},
						mdOpts,
					)
				}
				app.registerMarkdownView(msgID, chunkIdx, mv)
				ui.OnCleanup(func() {
					app.unregisterMarkdownView(msgID, chunkIdx, mv)
				})
			})

			isLastChunkFn := func() bool {
				app.timelineRev.Get()
				_, curMsg := resolve()
				if curMsg == nil {
					return true
				}
				return item.chunkIdx >= app.timelineMessageChunkCount(curMsg, msgIdxFn())-1
			}
			ui.Show(isLastChunkFn, func() {
				type asstGalleryKey struct {
					show     bool
					content  string
					themeRev uint64
				}
				ui.DynamicOn(func() asstGalleryKey {
					app.timelineRev.Get()
					app.overlayRev.Get()
					_, curMsg := resolve()
					if curMsg == nil || !curMsg.Done || isVisualFn() {
						return asstGalleryKey{}
					}
					meta := app.cachedMarkdownMeta(curMsg.Content, false)
					if len(meta.galleryImages) == 0 {
						return asstGalleryKey{}
					}
					return asstGalleryKey{
						show:     true,
						content:  curMsg.Content,
						themeRev: app.themeRev.Get(),
					}
				}, func(gk asstGalleryKey) {
					if !gk.show {
						return
					}
					meta := app.cachedMarkdownMeta(gk.content, false)
					app.renderInlineImageGalleryRefs(fmt.Sprintf("asst-gallery-%d", msgID), meta.galleryImages)
				})

				app.renderTimelineAssistantFooter(threadID, msgID, msgIdxFn)
			})
		})
	})
}

func (app *App) renderTimelineSystemCard(
	_ ThemeSpec,
	threadID string,
	msgID int,
	msgIdxFn func() int,
	isVisualFn func() bool,
	flashQueryFn func() string,
) {
	resolve := func() (*threadItem, *timelineMessage) {
		return app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
	}

	ui.Column().Key(fmt.Sprintf("system-card-%d", msgID)).
		Role(ui.RoleStatus).
		Style(
			style.Width(style.Fill),
			style.MinWidth(0),
			style.Padding(Space2, Space3),
			style.Gap(Space1),
			style.Radius(RadiusLG),
			style.BorderWidth(1),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				borderCol := spec.Tokens.HairlineBorder
				if isVisualFn() {
					borderCol = spec.StatusVisual
				}
				return style.Of(
					style.Background(spec.Tokens.TrayBg),
					style.BorderColor(borderCol),
				)
			}),
		).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(Space1)).Children(func() {
				ui.Text(func() string {
					app.themeRev.Get()
					return app.msgs().RoleSystemLabel()
				}).Key(fmt.Sprintf("system-card-label-%d", msgID)).
					Style(
						style.Font(platformChatFont()),
						style.FontSize(chatBadgeFontSize),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.TextColor(style.Palette.TextMuted),
					)
			})

			type sysBodyKey struct {
				isVisual         bool
				flashQuery       string
				highlightContent string
				themeRev         uint64
			}
			ui.DynamicOn(func() sysBodyKey {
				app.timelineRev.Get()
				app.overlayRev.Get()
				fq := flashQueryFn()
				hc := ""
				if fq != "" {
					if _, curMsg := resolve(); curMsg != nil {
						hc = curMsg.Content
					}
				}
				return sysBodyKey{
					isVisual:         isVisualFn(),
					flashQuery:       fq,
					highlightContent: hc,
					themeRev:         app.themeRev.Get(),
				}
			}, func(k sysBodyKey) {
				spec := app.currentTheme()
				if k.isVisual {
					app.renderTimelineVisualCardBody(spec, threadID, msgID, msgIdxFn)
					return
				}
				if k.flashQuery != "" {
					idx := ui.Untrack(msgIdxFn)
					if _, curMsg := resolve(); curMsg != nil {
						if app.renderFlashHighlightedRich(spec, fmt.Sprintf("msg:%d", idx), curMsg.Content, style.Palette.Text) {
							return
						}
					}
				}
				ui.Dynamic(func() {
					app.timelineRev.Get()
					app.overlayRev.Get()
					app.themeRev.Get()
					sq := app.activeTimelineSearchQuery()
					if sq == "" {
						return
					}
					if _, curMsg := resolve(); curMsg != nil {
						app.renderAssistantSearchSnippetPill(app.currentTheme(), curMsg, sq)
					}
				})
				markdown.View(
					func() string {
						app.timelineRev.Get()
						_, curMsg := resolve()
						if curMsg == nil {
							return ""
						}
						return preprocessMarkdownForDisplay(curMsg.Content)
					},
					app.markdownOptsFor(true),
				)
			})
		})
}

// PeerKindBadgeStyle returns the WCAG AA semantic foreground, background, and border
// colors for a peer timeline card kind badge.
func PeerKindBadgeStyle(spec ThemeSpec, kind protocol.PeerMessageKind) (fg, bg, border style.Color) {
	switch kind {
	case protocol.PeerMsgQuestion:
		col := spec.Tokens.StatusWorking
		return col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgAnswer:
		col := spec.Tokens.StatusDone
		return col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgAlert:
		col := spec.Tokens.StatusApproval
		return col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgHandoff, protocol.PeerMsgSpawn:
		col := spec.Tokens.StatusPlan
		return col, col.Alpha(0.14), col.Alpha(0.35)
	case protocol.PeerMsgClaim:
		return spec.UI.TextMuted, spec.Tokens.CardBg, spec.Tokens.HairlineBorder
	default:
		col := spec.Tokens.StatusPlan
		return col, col.Alpha(0.14), col.Alpha(0.35)
	}
}

func (app *App) peerKindBadge(spec ThemeSpec, kind protocol.PeerMessageKind) (label string, fg, bg, border style.Color) {
	m := app.msgs()
	fg, bg, border = PeerKindBadgeStyle(spec, kind)
	switch kind {
	case protocol.PeerMsgQuestion:
		return m.PeerKindQuestion(), fg, bg, border
	case protocol.PeerMsgAnswer:
		return m.PeerKindAnswer(), fg, bg, border
	case protocol.PeerMsgAlert:
		return m.PeerKindAlert(), fg, bg, border
	case protocol.PeerMsgHandoff:
		return m.PeerKindHandoff(), fg, bg, border
	case protocol.PeerMsgClaim:
		return m.PeerKindClaim(), fg, bg, border
	case protocol.PeerMsgSpawn:
		return m.PeerCardKindSpawn(), fg, bg, border
	default:
		return m.PeerKindInfo(), fg, bg, border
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

func formatPeerParticipantTag(harness protocol.HarnessKind, branch, title, sessionID, fallback string) string {
	h := strings.TrimSpace(string(harness))
	b := strings.TrimSpace(branch)
	switch {
	case h != "" && b != "":
		return fmt.Sprintf("[%s · %s]", h, b)
	case h != "":
		return fmt.Sprintf("[%s]", h)
	case b != "":
		return fmt.Sprintf("[%s]", b)
	case strings.TrimSpace(title) != "":
		return fmt.Sprintf("[%s]", strings.TrimSpace(title))
	case strings.TrimSpace(sessionID) != "":
		return fmt.Sprintf("[%s]", strings.TrimSpace(sessionID))
	default:
		return "[" + fallback + "]"
	}
}

func peerCardHeaderHarness(pc *timelinePeerCard) protocol.HarnessKind {
	if pc == nil {
		return ""
	}
	switch pc.Direction {
	case client.PeerDirectionBroadcastOut:
		return ""
	case client.PeerDirectionOutgoing:
		if pc.ToHarness != "" {
			return pc.ToHarness
		}
		return pc.CounterpartHarness
	default:
		if pc.FromHarness != "" {
			return pc.FromHarness
		}
		return pc.CounterpartHarness
	}
}

func peerCardIsOutgoing(dir client.PeerDirection) bool {
	return client.IsPeerDirectionOutgoing(dir)
}

func peerCardIsBroadcast(dir client.PeerDirection) bool {
	return client.IsPeerDirectionBroadcast(dir)
}

func (app *App) peerCardDirectionBadge(spec ThemeSpec, dir client.PeerDirection) (label string, fg, bg style.Color) {
	m := app.msgs()
	if peerCardIsOutgoing(dir) {
		bg = peerTimelineText(spec)
		return "↗ " + m.PeerCardSent(), ContrastInk(bg), bg
	}
	bg = spec.Tokens.StatusWorking
	return "↘ " + m.PeerCardReceived(), ContrastInk(bg), bg
}

func (app *App) peerCardToggleLabel(pc *timelinePeerCard, expanded bool) string {
	m := app.msgs()
	senderTag := app.formatPeerSenderTag(pc)
	var dir client.PeerDirection
	if pc != nil {
		dir = pc.Direction
	}
	switch dir {
	case client.PeerDirectionOutgoing:
		if expanded {
			return m.PeerCardA11yCollapseOutgoing(senderTag)
		}
		return m.PeerCardA11yExpandOutgoing(senderTag)
	case client.PeerDirectionBroadcastIn, client.PeerDirectionBroadcastOut:
		if expanded {
			return m.PeerCardA11yCollapseBroadcast()
		}
		return m.PeerCardA11yExpandBroadcast()
	default:
		if expanded {
			return m.PeerCardCollapseLabel(senderTag)
		}
		return m.PeerCardExpandLabel(senderTag)
	}
}

func hasPeerCardMessage(th *threadItem, peerMessageID string) bool {
	if th == nil {
		return false
	}
	targetID := strings.TrimSpace(peerMessageID)
	if targetID == "" {
		return false
	}
	for _, m := range th.Messages {
		if m != nil && m.PeerCard != nil && strings.TrimSpace(m.PeerCard.MessageID) == targetID {
			return true
		}
	}
	return false
}

func (app *App) focusPeerCardMessage(th *threadItem, peerMessageID string) bool {
	if app == nil || th == nil {
		return false
	}
	targetID := strings.TrimSpace(peerMessageID)
	if targetID == "" {
		return false
	}
	for i, m := range th.Messages {
		if m == nil || m.PeerCard == nil || strings.TrimSpace(m.PeerCard.MessageID) != targetID {
			continue
		}
		if app.peerCardExpanded == nil {
			app.peerCardExpanded = make(map[string]bool)
		}
		app.peerCardExpanded[m.peerFoldKey()] = true
		app.setFocusedMsgIdx(i)
		app.timelinePinToLatest = false
		app.timelineProgrammaticScroll = true
		app.timelineScrollDetached = true
		app.timelineList.HoldPlace()
		app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(i))
		app.notifyTimeline()
		return true
	}
	return false
}

func (app *App) formatPeerSenderTag(pc *timelinePeerCard) string {
	fallback := app.msgs().PeerSenderFallback()
	if pc == nil {
		return "[" + fallback + "]"
	}
	isGit := app.activeProjectIsGit()
	switch pc.Direction {
	case client.PeerDirectionBroadcastOut:
		return "[" + app.msgs().PeerCardBroadcast() + "]"
	case client.PeerDirectionOutgoing:
		toH := pc.ToHarness
		if toH == "" {
			toH = pc.CounterpartHarness
		}
		toB := ""
		if isGit {
			toB = strings.TrimSpace(pc.ToBranch)
			if toB == "" {
				toB = strings.TrimSpace(pc.CounterpartBranch)
			}
		}
		toT := strings.TrimSpace(pc.ToTitle)
		if toT == "" {
			toT = strings.TrimSpace(pc.CounterpartTitle)
		}
		toSID := strings.TrimSpace(pc.ToSessionID)
		if toSID == "" {
			toSID = strings.TrimSpace(pc.CounterpartSessionID)
		}
		return formatPeerParticipantTag(toH, toB, toT, toSID, fallback)
	default:
		fromH := pc.FromHarness
		if fromH == "" {
			fromH = pc.CounterpartHarness
		}
		fromB := ""
		if isGit {
			fromB = strings.TrimSpace(pc.FromBranch)
			if fromB == "" {
				fromB = strings.TrimSpace(pc.CounterpartBranch)
			}
		}
		fromT := strings.TrimSpace(pc.FromTitle)
		if fromT == "" {
			fromT = strings.TrimSpace(pc.CounterpartTitle)
		}
		fromSID := strings.TrimSpace(pc.FromSessionID)
		if fromSID == "" {
			fromSID = strings.TrimSpace(pc.CounterpartSessionID)
		}
		return formatPeerParticipantTag(fromH, fromB, fromT, fromSID, fallback)
	}
}

func (app *App) peerMarkdownOpts(spec ThemeSpec, withTableBlock bool) *markdown.Options {
	if app.mdOpts.Theme == nil || app.mdPlainOpts.Theme == nil {
		app.configureMarkdownOptions()
	}
	t := spec.UI
	if t == nil {
		t = ui.Current().Theme()
	}
	theme := &markdown.Theme{}
	syncChatMarkdownTheme(theme, t, spec)
	theme.FontSize = chatDetailFontSize // crisp 12px peer slip prose (down from 15px chat prose)
	theme.LineHeight = 1.45             // ~17.4px tight readable leading
	theme.BlockSpacing = 0.36
	theme.ItemSpacing = 0.16
	theme.ListIndent = 1.25
	theme.CodeSize = 11.0 / 12.0
	theme.CodeLineHeight = 1.42
	theme.CodeBlockRadius = RadiusSM
	theme.CodeBlockPadding = 0.50
	theme.Headings = [6]markdown.HeadingStyle{
		{Size: 1.10, Weight: style.Semibold, Color: t.Text, Top: 0.56, Bottom: 0.20, Rule: false},
		{Size: 1.06, Weight: style.Semibold, Color: t.Text, Top: 0.48, Bottom: 0.18, Rule: false},
		{Size: 1.03, Weight: style.Semibold, Color: t.Text, Top: 0.44, Bottom: 0.16, Rule: false},
		{Size: 1.00, Weight: style.Semibold, Color: t.Text, Top: 0.38, Bottom: 0.14, Rule: false},
		{Size: 1.00, Weight: style.Semibold, Color: t.Text, Top: 0.34, Bottom: 0.14, Rule: false},
		{Size: 1.00, Weight: style.Semibold, Color: t.TextMuted, Top: 0.34, Bottom: 0.14, Rule: false},
	}
	peerBodyMaxW := float32(640)
	if app.wideReading {
		peerBodyMaxW = 1000
	}
	return app.cloneMarkdownOptsForContainer(theme, withTableBlock, peerBodyMaxW)
}

func (app *App) renderTimelinePeerCard(_ ThemeSpec, threadID string, msgID int, msgIdxFn func() int, isVisualFn func() bool) {
	c := ui.Current()
	reg := app.vim.Registry()
	resolvePeer := func() (*threadItem, *timelineMessage, *timelinePeerCard) {
		curTh, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
		if curMsg == nil {
			return curTh, nil, nil
		}
		return curTh, curMsg, curMsg.PeerCard
	}

	showBodyFn := func() bool {
		app.timelineRev.Get()
		_, curMsg, _ := resolvePeer()
		return app.isPeerCardExpanded(curMsg) || isVisualFn()
	}

	ui.Row().Key(fmt.Sprintf("peer-card-%d", msgID)).
		Style(style.Width(style.Fill), style.Align(style.Stretch)).
		Children(func() {
			// Shuttle Column gutter: aligns the selvedge knot/ring/snag, weft string,
			// expanded tie-off thread, and coupled running stitch with the assistant mark axis.
			gutter := ui.Box().Key(fmt.Sprintf("peer-card-accent-%d", msgID)).
				AccessHidden(true).
				Style(style.Width(peerGutterW), style.NoShrink(true))

			var gutterState peerSelvedgeState
			gutterAnimate := false
			gutterReduceMotion := false
			ui.Effect(func() {
				app.timelineRev.Get()
				app.themeRev.Get()
				app.sidebarRev.Get()
				opened := showBodyFn()
				curTh, curMsg, pc := resolvePeer()
				idx := msgIdxFn()
				gutterState = app.peerSelvedgeStateFor(curTh, curMsg, pc, idx, opened)
				gutterAnimate = app.shouldAnimateThinkingIn(c)
				gutterReduceMotion = c.Preferences().ReduceMotion
				gutter.Repaint()
			})
			gutter.Draw(func(p *ui.Painter, r ui.Rect) {
				slow := !gutterState.startedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(gutterState.startedAt) > thinkingLoaderSlowAfter
				drawPeerSelvedge(p, r, gutterState, gutterAnimate, gutterReduceMotion, slow)
			})

			stack := ui.Column().Key(fmt.Sprintf("peer-card-stack-%d", msgID)).
				Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Gap(0),
					style.Radius(RadiusLG),
					style.Overflow(style.Clip),
					style.Dynamic(func() style.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						return style.Of(style.Background(spec.Tokens.CardBg))
					}),
				)
			var (
				cardBorderCol    style.Color
				cardBorderDashed bool
			)
			ui.Effect(func() {
				app.timelineRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				_, _, pc := resolvePeer()
				inBorder, _, _, outBorder := app.peerDirectionColors(spec)
				cardBorderDashed = pc != nil && peerCardIsOutgoing(pc.Direction)
				if cardBorderDashed {
					cardBorderCol = outBorder
				} else {
					cardBorderCol = inBorder
				}
				stack.Repaint()
			})
			stack.DrawOver(func(p *ui.Painter, r ui.Rect) {
				if r.W < 8 || r.H < 8 {
					return
				}
				outline := peerCardOutlinePath(r, 0.5)
				col := resolvePainterColor(p, cardBorderCol)
				if cardBorderDashed {
					p.StrokePath(outline.Dash(0, 3.5, 3), 1, col)
					return
				}
				p.StrokePath(outline, 1, col)
			})
			stack.Children(func() {
				headerRow := ui.Row().Key(fmt.Sprintf("peer-card-toggle-%d", msgID)).
					Role(ui.RoleButton).
					Expanded(showBodyFn).
					Label(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						_, curMsg, pc := resolvePeer()
						return app.peerCardToggleLabel(pc, app.isPeerCardExpanded(curMsg) || isVisualFn())
					}).
					Focusable().
					KeepFocus().
					TabStop(false).
					Style(
						style.Width(style.Fill),
						style.MinWidth(0),
						style.MinHeight(peerHeaderH),
						style.Gap(Space1),
						style.Align(style.Center),
						style.Wrap(true),
						style.Padding(SpaceHair, Space2),
						style.Cursor(style.CursorPointer),
						transitionInteractiveColors().attr(),
						style.Dynamic(func() style.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							_, _, pc := resolvePeer()
							headerBg := spec.Tokens.TrayBg
							if pc != nil && peerCardIsOutgoing(pc.Direction) {
								headerBg = spec.Tokens.CardBg
							}
							return style.Of(style.Background(headerBg), style.BorderWidth(0))
						}),
					)

				togglePeerCardExpanded := func() {
					app.setFocusedMsgIdx(ui.Untrack(msgIdxFn))
					_, curMsg, _ := resolvePeer()
					if curMsg == nil {
						return
					}
					if app.peerCardExpanded == nil {
						app.peerCardExpanded = make(map[string]bool)
					}
					fk := curMsg.peerFoldKey()
					app.peerCardExpanded[fk] = !app.peerCardExpanded[fk]
					app.notifyTimeline()
				}
				headerRow.OnClick(togglePeerCardExpanded)
				headerRow.Children(func() {
					// 1. Direction badge: incoming = StatusWorking solid, outgoing = Text solid.
					ui.Text(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						_, _, pc := resolvePeer()
						var dir client.PeerDirection
						if pc != nil {
							dir = pc.Direction
						}
						lbl, _, _ := app.peerCardDirectionBadge(app.currentTheme(), dir)
						return lbl
					}).Key(fmt.Sprintf("peer-card-direction-%d", msgID)).
						Style(
							style.FontSize(9.5),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.NoShrink(true),
							style.Padding(1, 5),
							style.Radius(RadiusSM),
							style.Dynamic(func() style.Attr {
								app.timelineRev.Get()
								app.themeRev.Get()
								_, _, pc := resolvePeer()
								var dir client.PeerDirection
								if pc != nil {
									dir = pc.Direction
								}
								_, fg, bg := app.peerCardDirectionBadge(app.currentTheme(), dir)
								return style.Of(
									style.TextColor(fg),
									style.Background(bg),
									style.BorderWidth(0),
								)
							}),
						)

					// 2. Independent broadcast chip when direction is broadcast.
					ui.Show(func() bool {
						app.timelineRev.Get()
						_, _, pc := resolvePeer()
						return pc != nil && peerCardIsBroadcast(pc.Direction)
					}, func() {
						ui.Text(func() string {
							app.themeRev.Get()
							return app.msgs().PeerCardBroadcastChip()
						}).Style(
							style.FontSize(9.5),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.NoShrink(true),
							style.Padding(1, 5),
							style.Radius(RadiusSM),
							style.Dynamic(func() style.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return style.Of(
									style.TextColor(peerTimelineTextMuted(spec)),
									style.Background(spec.Tokens.CardBg),
									style.BorderWidth(1),
									style.BorderColor(spec.Tokens.HairlineBorder),
								)
							}),
						)
					})

					// 3. Semantic kind pill.
					ui.Text(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						_, _, pc := resolvePeer()
						var kind protocol.PeerMessageKind
						if pc != nil {
							kind = pc.Kind
						}
						lbl, _, _, _ := app.peerKindBadge(app.currentTheme(), kind)
						return lbl
					}).Key(fmt.Sprintf("peer-card-kind-%d", msgID)).
						Style(
							style.FontSize(9.5),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.NoShrink(true),
							style.Padding(1, 5),
							style.Radius(RadiusSM),
							style.Dynamic(func() style.Attr {
								app.timelineRev.Get()
								app.themeRev.Get()
								_, _, pc := resolvePeer()
								var kind protocol.PeerMessageKind
								if pc != nil {
									kind = pc.Kind
								}
								_, kindFg, kindBg, kindBorder := app.peerKindBadge(app.currentTheme(), kind)
								return style.Of(
									style.TextColor(kindFg),
									style.Background(kindBg),
									style.BorderWidth(1),
									style.BorderColor(kindBorder),
								)
							}),
						)

					// 4. 12px counterpart/sender harness brand logo when known.
					type peerLogoKey struct {
						harness  protocol.HarnessKind
						themeRev uint64
					}
					ui.DynamicOn(func() peerLogoKey {
						app.timelineRev.Get()
						_, _, pc := resolvePeer()
						return peerLogoKey{
							harness:  peerCardHeaderHarness(pc),
							themeRev: app.themeRev.Get(),
						}
					}, func(k peerLogoKey) {
						if k.harness == "" {
							return
						}
						renderBrandLogo(protocol.ResolveHarnessBrand(k.harness), 12).AccessHidden(true)
					})

					// 5. Counterpart tag — the header's only flexible region.
					senderTagFn := func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						_, _, pc := resolvePeer()
						return app.formatPeerSenderTag(pc)
					}
					ui.Text(senderTagFn).
						Style(
							style.FontSize(10.5),
							style.FontWeight(style.Semibold),
							style.SingleLine(true),
							style.Grow(1),
							style.MinWidth(0),
							style.TextColor(style.Palette.Text),
						).
						TruncateMiddle().
						Tooltip(senderTagFn)

					// 5b. Compact secondary badges (woke/steered/hop) right-aligned before the clock.
					ui.Show(func() bool {
						app.timelineRev.Get()
						app.themeRev.Get()
						_, _, pc := resolvePeer()
						return pc != nil && (pc.WokeTurn || pc.SteeredTurn)
					}, func() {
						ui.Text(func() string {
							app.timelineRev.Get()
							app.themeRev.Get()
							_, _, pc := resolvePeer()
							if pc == nil {
								return ""
							}
							if pc.WokeTurn {
								return "· " + app.msgs().PeerCardWokeBadge()
							}
							if pc.SteeredTurn {
								return "· " + app.msgs().PeerCardSteeredBadge()
							}
							return ""
						}).Style(
							style.FontSize(9.5),
							style.SingleLine(true),
							style.NoShrink(true),
							style.TextColor(style.Palette.TextMuted),
						)
					})
					ui.Show(func() bool {
						app.timelineRev.Get()
						_, _, pc := resolvePeer()
						return pc != nil && pc.HopDepth >= 2
					}, func() {
						ui.Text(func() string {
							app.themeRev.Get()
							app.timelineRev.Get()
							_, _, pc := resolvePeer()
							if pc == nil || pc.HopDepth < 2 {
								return ""
							}
							return "· " + app.msgs().PeerCardHopDepth(pc.HopDepth)
						}).Style(
							style.FontSize(9.5),
							style.FontFeatures("tnum"),
							style.SingleLine(true),
							style.NoShrink(true),
							style.TextColor(style.Palette.TextMuted),
						)
					})

					// 6. Header clock (tnum) and trailing disclosure chevron.
					ui.Show(func() bool {
						app.timelineRev.Get()
						_, _, pc := resolvePeer()
						return pc != nil && !pc.CreatedAt.IsZero()
					}, func() {
						ui.Text(func() string {
							app.timelineRev.Get()
							_, _, pc := resolvePeer()
							if pc == nil || pc.CreatedAt.IsZero() {
								return ""
							}
							return pc.CreatedAt.Local().Format("15:04")
						}).Style(
							style.FontSize(9.5),
							style.FontFeatures("tnum"),
							style.SingleLine(true),
							style.NoShrink(true),
							style.TextColor(style.Palette.TextMuted),
						)
					})
					app.renderDisclosureChevron(showBodyFn)
				})

				hasBodyContentFn := func() bool {
					app.timelineRev.Get()
					if showBodyFn() {
						return true
					}
					_, _, pc := resolvePeer()
					if pc == nil {
						return false
					}
					if strings.TrimSpace(pc.ReplyToID) != "" || strings.TrimSpace(pc.ReplyToPreview) != "" {
						return true
					}
					if strings.TrimSpace(pc.Summary) != "" || client.SummarizePeerPreview(pc.Body, 180) != "" {
						return true
					}
					return false
				}

				ui.Show(hasBodyContentFn, func() {
					headerDivider := ui.Box().Key(fmt.Sprintf("peer-card-header-divider-%d", msgID)).
						AccessHidden(true).
						Style(style.Width(style.Fill), style.Height(1), style.NoShrink(true))
					var (
						dividerSolid bool
						dividerCol   style.Color
					)
					ui.Effect(func() {
						app.timelineRev.Get()
						app.themeRev.Get()
						spec := app.currentTheme()
						_, _, pc := resolvePeer()
						dividerSolid = pc == nil || !peerCardIsOutgoing(pc.Direction)
						if dividerSolid {
							dividerCol = spec.Tokens.HairlineBorder
						} else {
							dividerCol = EnsureContrast(peerTimelineTextMuted(spec), spec.Tokens.CardBg, 3.0)
						}
						headerDivider.Repaint()
					})
					headerDivider.Draw(func(p *ui.Painter, r ui.Rect) {
						col := resolvePainterColor(p, dividerCol)
						if dividerSolid {
							p.Fill(r, col, 0)
							return
						}
						var line ui.Path
						line.MoveTo(r.X, r.Y+r.H/2).LineTo(r.X+r.W, r.Y+r.H/2).Dash(0, 3, 2.5)
						p.StrokePath(&line, 1, col)
					})
				})

				ui.Dynamic(func() {
					app.timelineRev.Get()
					app.overlayRev.Get()
					app.themeRev.Get()
					if q := app.activeTimelineSearchQuery(); q != "" {
						if _, curMsg, _ := resolvePeer(); curMsg != nil {
							app.renderAssistantSearchSnippetPill(app.currentTheme(), curMsg, q)
						}
					}
				})

				ui.Show(hasBodyContentFn, func() {
					ui.Column().Key(fmt.Sprintf("peer-card-body-%d", msgID)).
						Style(
							style.Width(style.Fill),
							style.Gap(Space1),
							transitionDisclosureBody().attr(),
							style.Dynamic(func() style.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								padAttr := style.Padding(Space1, Space2)
								if showBodyFn() {
									padAttr = style.Padding(SpaceTight, SpaceSnug)
								}
								return style.Of(
									padAttr,
									style.Background(spec.Tokens.CardBg),
									style.BorderWidth(0),
								)
							}),
						).
						Children(func() {
							// 1. Route bridge row: [FromLogo] FromTitle [FromBranch] ──◆──› [ToLogo] ToTitle [ToBranch] (or All peers).
							type peerRouteKey struct {
								fromLabel   string
								fromHarness protocol.HarnessKind
								fromBranch  string
								toLabel     string
								toHarness   protocol.HarnessKind
								toBranch    string
								isBroadcast bool
								kind        protocol.PeerMessageKind
								dir         client.PeerDirection
								fromCurrent bool
								toCurrent   bool
								themeRev    uint64
							}
							ui.Show(showBodyFn, func() {
								ui.DynamicOn(func() peerRouteKey {
									app.timelineRev.Get()
									app.sidebarRev.Get()
									app.shellRev.Get()
									tRev := app.themeRev.Get()
									_, _, pc := resolvePeer()
									if pc == nil {
										return peerRouteKey{themeRev: tRev}
									}
									isGit := app.activeProjectIsGit()
									fromLbl := strings.TrimSpace(pc.FromTitle)
									if fromLbl == "" {
										fromLbl = strings.TrimSpace(pc.FromSessionID)
									}
									if fromLbl == "" {
										return peerRouteKey{themeRev: tRev}
									}
									isBroadcast := peerCardIsBroadcast(pc.Direction) || strings.TrimSpace(pc.ToSessionID) == ""
									toLbl := strings.TrimSpace(pc.ToTitle)
									fromBranch := ""
									toBranch := ""
									if isGit {
										fromBranch = strings.TrimSpace(pc.FromBranch)
										toBranch = strings.TrimSpace(pc.ToBranch)
									}
									if isBroadcast {
										toLbl = app.msgs().PeerCardBroadcast()
										toBranch = ""
									} else if toLbl == "" {
										toLbl = strings.TrimSpace(pc.ToSessionID)
									}
									cur := strings.TrimSpace(threadID)
									fromCurrent := cur != "" && strings.TrimSpace(pc.FromSessionID) == cur
									toCurrent := !isBroadcast && cur != "" && strings.TrimSpace(pc.ToSessionID) == cur
									if isBroadcast && !fromCurrent {
										toCurrent = true
									}
									return peerRouteKey{
										fromLabel:   fromLbl,
										fromHarness: pc.FromHarness,
										fromBranch:  fromBranch,
										toLabel:     toLbl,
										toHarness:   pc.ToHarness,
										toBranch:    toBranch,
										isBroadcast: isBroadcast,
										kind:        pc.Kind,
										dir:         pc.Direction,
										fromCurrent: fromCurrent,
										toCurrent:   toCurrent,
										themeRev:    tRev,
									}
								}, func(k peerRouteKey) {
									if k.fromLabel == "" {
										return
									}
									spec := app.currentTheme()
									routeRow := ui.Row().Key(fmt.Sprintf("peer-route-%d", msgID)).
										Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(Space1), style.Wrap(true))
									if k.toLabel != "" {
										routeRow = routeRow.Role(ui.RoleGroup).Label(app.msgs().PeerCardRouteLabel(k.fromLabel, k.toLabel))
									}
									routeRow.Children(func() {
										if k.fromHarness != "" {
											renderBrandLogo(protocol.ResolveHarnessBrand(k.fromHarness), 11).AccessHidden(true)
										}
										ui.Text(k.fromLabel).
											Style(style.FontSize(10), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).
											TruncateMiddle()
										if k.fromBranch != "" {
											ui.Text(k.fromBranch).
												Style(
													style.Font(platformCodeFont()),
													style.FontSize(9.5),
													style.SingleLine(true),
													style.NoShrink(true),
													style.Padding(1, Space1),
													style.Radius(RadiusSM),
													style.TextColor(style.Palette.TextMuted),
													style.Background(spec.Tokens.TrayBg),
													style.BorderWidth(0),
												)
										}
										renderThreadChip := func() {
											accent := peerTimelineAccent(spec)
											ui.Text(func() string {
												app.themeRev.Get()
												return app.msgs().PeerCardThisThread()
											}).Style(
												style.FontSize(9),
												style.FontWeight(style.Bold),
												style.SingleLine(true),
												style.NoShrink(true),
												style.Padding(1, Space1),
												style.Radius(RadiusSM),
												style.TextColor(ContrastInk(accent)),
												style.Background(accent),
											)
										}
										if k.fromCurrent {
											renderThreadChip()
										}
										if k.toLabel != "" {
											_, kindFg, _, _ := app.peerKindBadge(spec, k.kind)
											bridgeLine := EnsureContrast(kindFg, spec.Tokens.CardBg, 3.0)
											shuttleCol := EnsureContrast(kindFg, spec.Tokens.CardBg, 3.0)
											isBcast := k.isBroadcast
											var bridgeProgress float32 = 1
											bridgeBox := ui.Box().Key(fmt.Sprintf("peer-route-bridge-%d", msgID)).
												AccessHidden(true).
												Style(style.Width(32), style.Height(10), style.NoShrink(true))
											app.bindShuttleMountSweep(c, bridgeBox, &bridgeProgress)
											bridgeBox.Draw(func(p *ui.Painter, r ui.Rect) {
												drawPeerRouteBridgeProgress(p, r, bridgeLine, shuttleCol, isBcast, bridgeProgress)
											})
											if !k.isBroadcast && k.toHarness != "" {
												renderBrandLogo(protocol.ResolveHarnessBrand(k.toHarness), 11).AccessHidden(true)
											}
											ui.Text(k.toLabel).
												Style(style.FontSize(10), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).
												TruncateMiddle()
											if !k.isBroadcast && k.toBranch != "" {
												ui.Text(k.toBranch).
													Style(
														style.Font(platformCodeFont()),
														style.FontSize(9.5),
														style.SingleLine(true),
														style.NoShrink(true),
														style.Padding(1, Space1),
														style.Radius(RadiusSM),
														style.TextColor(style.Palette.TextMuted),
														style.Background(spec.Tokens.TrayBg),
														style.BorderWidth(0),
													)
											}
											if k.toCurrent {
												renderThreadChip()
											}
										}
									})
								})
							})

							// 2. Stitched reply-to quote ribbon — always visible (collapsed and expanded).
							hasReplyQuoteFn := func() bool {
								app.timelineRev.Get()
								_, _, pc := resolvePeer()
								if pc == nil {
									return false
								}
								return strings.TrimSpace(pc.ReplyToID) != "" || strings.TrimSpace(pc.ReplyToPreview) != ""
							}
							replyQuoteFn := func() string {
								app.timelineRev.Get()
								app.themeRev.Get()
								_, _, pc := resolvePeer()
								if pc == nil {
									return ""
								}
								m := app.msgs()
								sender := strings.TrimSpace(pc.ReplyToSender)
								if strings.TrimSpace(pc.ReplyToSenderSessionID) == strings.TrimSpace(threadID) {
									sender = m.PeerCardYou()
								}
								if sender == "" {
									sender = "[" + m.PeerSenderFallback() + "]"
								}
								preview := strings.TrimSpace(pc.ReplyToPreview)
								if preview == "" {
									return "↩ " + m.PeerCardEarlierReply()
								}
								return "↩ " + m.PeerCardReplyContext(sender, preview)
							}
							ui.Show(hasReplyQuoteFn, func() {
								canJumpReplyFn := func() bool {
									app.timelineRev.Get()
									curTh, _, pc := resolvePeer()
									return pc != nil && hasPeerCardMessage(curTh, pc.ReplyToID)
								}
								ui.DynamicOn(canJumpReplyFn, func(canJump bool) {
									quoteAttrs := []style.Attr{
										style.Width(style.Fill),
										style.MinWidth(0),
										style.Align(style.Center),
										style.Padding(SpaceHair+1, SpaceSnug),
										style.Radius(RadiusSM),
										style.Dynamic(func() style.Attr {
											app.themeRev.Get()
											spec := app.currentTheme()
											return style.Of(
												style.Background(spec.Tokens.TrayBg),
												style.BorderWidth(0),
											)
										}),
									}
									quoteRow := ui.Row().Key(fmt.Sprintf("peer-reply-quote-%d", msgID))
									if canJump {
										quoteRow = quoteRow.Role(ui.RoleButton).Label(replyQuoteFn).Focusable().KeepFocus().TabStop(false)
										quoteAttrs = append(quoteAttrs, style.Cursor(style.CursorPointer))
										quoteRow.OnClick(func() {
											curTh, _, pc := resolvePeer()
											if curTh == nil || pc == nil {
												return
											}
											_ = app.focusPeerCardMessage(curTh, pc.ReplyToID)
										})
									}
									quoteRow.Style(quoteAttrs...)
									var quoteStitchCol style.Color
									ui.Effect(func() {
										app.themeRev.Get()
										spec := app.currentTheme()
										quoteStitchCol = EnsureContrast(peerTimelineTextMuted(spec), spec.Tokens.TrayBg, 3.0)
										quoteRow.Repaint()
									})
									quoteRow.Draw(func(p *ui.Painter, r ui.Rect) {
										drawPeerQuoteStitch(p, r, resolvePainterColor(p, quoteStitchCol))
									})
									quoteRow.Children(func() {
										ui.Text(replyQuoteFn).
											Style(
												style.FontSize(10),
												style.LineHeight(1.35),
												style.MinWidth(0),
												style.Grow(1),
												style.MaxLines(func() int {
													if showBodyFn() {
														return 2
													}
													return 1
												}),
												style.TextColor(style.Palette.TextMuted),
											).
											Tooltip(replyQuoteFn)
									})
								})
							})

							// 3. Markdown body (preserving Visual / Flash highlight branches; search keeps 12px Markdown via snippet pill).
							type peerBodyKey struct {
								expanded      bool
								isVisual      bool
								useTableOpts  bool
								chunkCount    int
								flashQuery    string
								highlightBody string
								themeRev      uint64
							}
							ui.DynamicOn(func() peerBodyKey {
								app.timelineRev.Get()
								app.overlayRev.Get()
								app.vimRev.Get()
								fq := ""
								if app.isFlashActive() && app.flashRuntime != nil {
									fq = app.flashRuntime.Query()
								}
								hb := ""
								useTableOpts := false
								chunkCount := 0
								if _, _, pc := resolvePeer(); pc != nil {
									if fq != "" {
										hb = pc.Body
									}
									if showBodyFn() && strings.TrimSpace(pc.Body) != "" {
										useTableOpts = app.cachedMarkdownMeta(pc.Body, false).hasRichBlocks
										if len(pc.Body) > largeMarkdownStreamChunkThreshold {
											chunkCount = len(app.cachedMarkdownChunks(pc.Body, true).chunks)
										}
									}
								}
								return peerBodyKey{
									expanded:      showBodyFn(),
									isVisual:      isVisualFn(),
									useTableOpts:  useTableOpts,
									chunkCount:    chunkCount,
									flashQuery:    fq,
									highlightBody: hb,
									themeRev:      app.themeRev.Get(),
								}
							}, func(k peerBodyKey) {
								spec := app.currentTheme()
								if !k.expanded {
									summaryFn := func() string {
										app.timelineRev.Get()
										_, _, pc := resolvePeer()
										if pc == nil {
											return ""
										}
										if s := strings.TrimSpace(pc.Summary); s != "" {
											return s
										}
										return client.SummarizePeerPreview(pc.Body, 180)
									}
									ui.Show(func() bool { return summaryFn() != "" }, func() {
										ui.Row().
											Style(style.Width(style.Fill), style.MinWidth(0), style.Cursor(style.CursorPointer)).
											OnClick(togglePeerCardExpanded).
											Children(func() {
												ui.Text(summaryFn).
													Style(
														style.Width(style.Fill),
														style.FontSize(11),
														style.LineHeight(1.38),
														style.MaxLines(2),
														style.MinWidth(0),
														style.TextColor(style.Palette.Text),
													).
													Tooltip(summaryFn)
											})
									})
									return
								}
								if k.isVisual {
									app.renderTimelineVisualCardBody(spec, threadID, msgID, msgIdxFn)
									return
								}
								if k.flashQuery != "" {
									if _, _, pc := resolvePeer(); pc != nil && strings.TrimSpace(pc.Body) != "" {
										idx := ui.Untrack(msgIdxFn)
										if app.renderFlashHighlightedRich(spec, fmt.Sprintf("msg:%d", idx), pc.Body, style.Palette.Text) {
											return
										}
									}
								}
								ui.Show(func() bool {
									app.timelineRev.Get()
									_, _, pc := resolvePeer()
									return pc != nil && strings.TrimSpace(pc.Body) != ""
								}, func() {
									if k.chunkCount > 1 {
										ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
											for ci := range k.chunkCount {
												chunkIdx := ci
												markdown.View(
													func() string {
														app.timelineRev.Get()
														_, _, pc := resolvePeer()
														if pc == nil {
															return ""
														}
														entry := app.cachedMarkdownChunks(pc.Body, true)
														if len(entry.chunks) <= 1 {
															if chunkIdx == 0 {
																return preprocessMarkdownForDisplay(pc.Body)
															}
															return ""
														}
														return preprocessMarkdownForDisplay(entry.chunkForDisplay(chunkIdx))
													},
													app.peerMarkdownOpts(spec, k.useTableOpts),
												)
											}
										})
										return
									}
									markdown.Stream(
										func() string {
											app.timelineRev.Get()
											_, _, pc := resolvePeer()
											if pc == nil {
												return ""
											}
											return preprocessMarkdownForDisplay(pc.Body)
										},
										func() bool { return true },
										app.peerMarkdownOpts(spec, k.useTableOpts),
									)
								})
								if _, _, pc := resolvePeer(); pc != nil && strings.TrimSpace(pc.Body) != "" {
									meta := app.cachedMarkdownMeta(pc.Body, false)
									if len(meta.galleryImages) > 0 {
										app.renderInlineImageGalleryRefs(fmt.Sprintf("peer-gallery-%d", msgID), meta.galleryImages)
									}
								}
							})

							// 4. Artifacts row with painted file glyph (expanded only).
							ui.DynamicOn(func() string {
								app.timelineRev.Get()
								_, _, pc := resolvePeer()
								if pc == nil || len(pc.Artifacts) == 0 || !showBodyFn() {
									return ""
								}
								return strings.Join(pc.Artifacts, "\x00")
							}, func(artKey string) {
								if artKey == "" {
									return
								}
								artifacts := strings.Split(artKey, "\x00")
								ui.Column().Style(style.Width(style.Fill), style.Gap(SpaceHair)).Children(func() {
									ui.Text(func() string {
										app.themeRev.Get()
										return app.msgs().PeerCardArtifactsLabel()
									}).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
									ui.Row().Style(style.Width(style.Fill), style.Gap(Space1), style.Wrap(true)).Children(func() {
										artSurface := style.Dynamic(func() style.Attr {
											app.themeRev.Get()
											spec := app.currentTheme()
											return style.Of(
												style.Background(spec.Tokens.TrayBg),
												style.BorderWidth(0),
											)
										})
										for ai, art := range artifacts {
											artPath := art
											artBtn := ui.ButtonBase().Key(fmt.Sprintf("peer-artifact-%d-%d", msgID, ai)).
												Role(ui.RoleButton).
												Label(artPath).
												Tooltip(artPath).
												KeepFocus().
												TabStop(false).
												Style(
													style.Align(style.Center),
													style.Gap(Space1),
													style.MinWidth(0),
													style.MaxWidth(240),
													style.Padding(1, Space1+1),
													style.Radius(RadiusSM),
													style.Cursor(style.CursorPointer),
													transitionInteractiveColors().attr(),
													artSurface,
													style.Hover(style.Background(style.Palette.SurfaceHover)),
												)
											artBtn.Children(func() {
												ui.Box().AccessHidden(true).
													Style(style.Width(8), style.Height(10), style.NoShrink(true)).
													Draw(func(p *ui.Painter, r ui.Rect) {
														drawPeerFileGlyph(p, r, style.Palette.TextMuted)
													})
												ui.Text(artPath).
													Style(
														style.FontSize(10),
														style.SingleLine(true),
														style.MinWidth(0),
														style.TextColor(style.Palette.TextMuted),
													).
													TruncateMiddle()
											})
											artBtn.OnClick(func() {
												app.handleMarkdownLink(artPath)
											})
										}
									})
								})
							})

							// 5. Footer: quiet meta (hop N · HH:MM) + Jump to thread CTA.
							footerMetaFn := func() string {
								app.timelineRev.Get()
								app.themeRev.Get()
								_, _, pc := resolvePeer()
								if pc == nil {
									return ""
								}
								var parts []string
								m := app.msgs()
								if pc.WokeTurn {
									parts = append(parts, m.PeerCardWokeBadge())
								} else if pc.SteeredTurn {
									parts = append(parts, m.PeerCardSteeredBadge())
								}
								if pc.HopDepth >= 2 {
									parts = append(parts, m.PeerCardHopDepth(pc.HopDepth))
								}
								if !pc.CreatedAt.IsZero() {
									parts = append(parts, pc.CreatedAt.Local().Format("15:04"))
								}
								return strings.Join(parts, " · ")
							}
							hasFooterFn := func() bool {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								if !showBodyFn() {
									return false
								}
								curTh, _, pc := resolvePeer()
								if pc == nil {
									return false
								}
								if pc.WokeTurn || pc.SteeredTurn || pc.HopDepth >= 2 || !pc.CreatedAt.IsZero() {
									return true
								}
								_, sid := peerCardJumpTarget(curTh, pc)
								return sid != ""
							}
							ui.Show(hasFooterFn, func() {
								ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space1)).Children(func() {
									ui.Text(footerMetaFn).
										Style(
											style.FontSize(9.5),
											style.FontFeatures("tnum"),
											style.SingleLine(true),
											style.MinWidth(0),
											style.Grow(1),
											style.TextColor(style.Palette.TextMuted),
										)

									type peerJumpKey struct {
										hostID string
										sid    string
									}
									ui.DynamicOn(func() peerJumpKey {
										app.timelineRev.Get()
										app.sidebarRev.Get()
										curTh, _, pc := resolvePeer()
										hid, sid := peerCardJumpTarget(curTh, pc)
										return peerJumpKey{hostID: hid, sid: sid}
									}, func(jk peerJumpKey) {
										if jk.sid == "" {
											return
										}
										targetHostID, targetSID := jk.hostID, jk.sid
										ui.Show(func() bool {
											app.sidebarRev.Get()
											return app.hasThread(targetHostID, targetSID)
										}, func() {
											ui.Button(func() string {
												app.themeRev.Get()
												return app.msgs().PeerCardJumpToThread() + " ↗"
											}).Key(fmt.Sprintf("btn-peer-jump-%d", msgID)).
												KeepFocus().
												Style(
													style.FontSize(10.5),
													style.Padding(SpaceHair+1, SpaceTight),
													style.Radius(RadiusSM),
													style.Dynamic(func() style.Attr {
														app.themeRev.Get()
														ctaCol := app.currentTheme().Tokens.StatusPlan
														return style.Of(
															style.TextColor(ctaCol),
															style.Background(ctaCol.Alpha(0.14)),
															style.BorderWidth(1),
															style.BorderColor(ctaCol.Alpha(0.35)),
														)
													}),
												).
												OnClick(func() {
													_ = reg.Execute(actionPeerJumpToThread, map[string]string{
														"host_id":    targetHostID,
														"session_id": targetSID,
													})
												})
										}, func() {
											ui.Button(func() string {
												app.themeRev.Get()
												return app.msgs().PeerCardJumpToThread()
											}).Key(fmt.Sprintf("btn-peer-jump-%d", msgID)).
												Disabled(true).
												KeepFocus().
												Label(func() string {
													app.themeRev.Get()
													m := app.msgs()
													return m.PeerCardJumpToThread() + " · " + m.PeerCardJumpTargetClosed()
												}).
												Tooltip(func() string {
													app.themeRev.Get()
													return app.msgs().PeerCardJumpTargetClosed()
												}).
												Style(
													style.FontSize(10.5),
													style.TextColor(style.Palette.TextMuted),
													style.Padding(SpaceHair+1, SpaceTight),
													style.Radius(RadiusSM),
													style.Dynamic(func() style.Attr {
														app.themeRev.Get()
														spec := app.currentTheme()
														return style.Of(
															style.Background(spec.Tokens.TrayBg),
															style.BorderWidth(1),
															style.BorderColor(spec.Tokens.HairlineBorder),
														)
													}),
												)
										})
									})
								})
							})

							ui.Show(func() bool {
								return !isVisualFn()
							}, func() {
								app.renderExpandedCardCollapseFooter(fmt.Sprintf("btn-peer-collapse-%d", msgID), true, func() {
									_, curMsg, _ := resolvePeer()
									if curMsg == nil || app.peerCardExpanded == nil {
										return
									}
									fk := curMsg.peerFoldKey()
									if app.peerCardExpanded[fk] {
										app.peerCardExpanded[fk] = false
										app.notifyTimeline()
									}
								})
							})
						})
				})

				ui.Show(func() bool {
					app.timelineRev.Get()
					_, _, pc := resolvePeer()
					return pc != nil && pc.Replies.Count > 0
				}, func() {
					repliesSummaryFn := func() client.PeerRepliesSummary {
						app.timelineRev.Get()
						_, _, pc := resolvePeer()
						if pc == nil {
							return client.PeerRepliesSummary{}
						}
						return pc.Replies
					}
					ui.Column().Key(fmt.Sprintf("peer-replies-%d", msgID)).
						Style(style.Width(style.Fill), style.Gap(0)).
						Children(func() {
							ui.Box().AccessHidden(true).
								Style(
									style.Width(style.Fill),
									style.Height(1),
									style.NoShrink(true),
									style.Dynamic(func() style.Attr {
										app.themeRev.Get()
										return style.Of(style.Background(app.currentTheme().Tokens.HairlineBorder))
									}),
								)
							receiptRow := ui.Row().Key(fmt.Sprintf("peer-replies-receipt-%d", msgID)).
								Role(ui.RoleButton).
								Label(func() string {
									app.timelineRev.Get()
									app.themeRev.Get()
									r := repliesSummaryFn()
									m := app.msgs()
									sender := strings.TrimSpace(r.LatestSenderTag)
									if strings.TrimSpace(r.LatestSenderID) == strings.TrimSpace(threadID) {
										sender = m.PeerCardYou()
									}
									if sender == "" {
										sender = "[" + m.PeerSenderFallback() + "]"
									}
									return "↩ " + m.PeerCardRepliesCount(r.Count) + " · " + sender
								}).
								Style(
									style.Width(style.Fill),
									style.MinWidth(0),
									style.Padding(Space1, Space2),
									style.Gap(SpaceHair),
									style.Cursor(style.CursorPointer),
									style.Dynamic(func() style.Attr {
										app.themeRev.Get()
										return style.Of(
											style.Background(app.currentTheme().Tokens.TrayBg),
											style.BorderWidth(0),
										)
									}),
								)
							receiptRow.OnClick(func() {
								curTh, _, pc := resolvePeer()
								if curTh == nil || pc == nil {
									return
								}
								_ = app.focusPeerCardMessage(curTh, pc.Replies.LatestMessageID)
							})
							receiptRow.Children(func() {
								ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(SpaceHair)).Children(func() {
									ui.Row().Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Center), style.Gap(Space1)).Children(func() {
										ui.Text("↩").
											Style(
												style.FontSize(10),
												style.SingleLine(true),
												style.NoShrink(true),
												style.Dynamic(func() style.Attr {
													app.themeRev.Get()
													return style.Of(style.TextColor(app.currentTheme().Tokens.StatusDone))
												}),
											)
										ui.Text(func() string {
											app.timelineRev.Get()
											app.themeRev.Get()
											return app.msgs().PeerCardRepliesCount(repliesSummaryFn().Count)
										}).Style(
											style.FontSize(10),
											style.FontWeight(style.Bold),
											style.SingleLine(true),
											style.NoShrink(true),
											style.TextColor(style.Palette.Text),
										)
										ui.Text(func() string {
											app.timelineRev.Get()
											app.themeRev.Get()
											r := repliesSummaryFn()
											sender := strings.TrimSpace(r.LatestSenderTag)
											if strings.TrimSpace(r.LatestSenderID) == strings.TrimSpace(threadID) {
												sender = app.msgs().PeerCardYou()
											}
											if sender == "" {
												sender = "[" + app.msgs().PeerSenderFallback() + "]"
											}
											return "· " + sender
										}).Style(
											style.FontSize(9.5),
											style.SingleLine(true),
											style.MinWidth(0),
											style.Grow(1),
											style.TextColor(style.Palette.TextMuted),
										).TruncateMiddle()
									})
									ui.Text(func() string {
										return repliesSummaryFn().LatestPreview
									}).Style(
										style.Width(style.Fill),
										style.FontSize(10.5),
										style.LineHeight(1.35),
										style.MaxLines(func() int {
											if showBodyFn() {
												return 2
											}
											return 1
										}),
										style.MinWidth(0),
										style.TextColor(style.Palette.Text),
									)
								})
							})
						})
				})
			})
		})
}

func (app *App) renderTimelineVisualCardBody(_ ThemeSpec, threadID string, msgID int, msgIdxFn func() int) {
	ctrl := app.timelineVisualCtrl
	if ctrl == nil {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		ui.Text(func() string {
			app.themeRev.Get()
			return "● " + app.msgs().TimelineVisualBanner()
		}).Key(fmt.Sprintf("timeline-visual-banner-%d", msgID)).
			Role(ui.RoleStatus).
			Style(
				style.FontSize(11),
				style.FontWeight(style.Bold),
				style.SingleLine(true),
				style.MinWidth(0),
				style.Padding(2, 8),
				style.Radius(RadiusSM),
				style.Dynamic(func() style.Attr {
					app.themeRev.Get()
					bg := app.currentTheme().StatusVisual
					return style.Of(style.TextColor(ContrastInk(bg)), style.Background(bg))
				}),
			).TruncateMiddle()
	})

	type visualSyncKey struct {
		vimRev      uint64
		themeRev    uint64
		timelineRev uint64
		version     uint64
	}
	ui.Watch(func() visualSyncKey {
		return visualSyncKey{
			vimRev:      app.vimRev.Get(),
			themeRev:    app.themeRev.Get(),
			timelineRev: app.timelineRev.Get(),
			version:     ctrl.state.Version(),
		}
	}, func(_, _ visualSyncKey) {
		_, curMsg := app.resolveTimelineMessage(threadID, msgID, msgIdxFn)
		content := ""
		if curMsg != nil {
			content = curMsg.Content
		}
		ctrl.syncBeforeTimelineVisualBuild(app.currentTheme(), content, app.msgs().TimelineVisualBanner())
		if ctrl.focusPending && ctrl.handle.Valid() {
			ctrl.focusPending = false
			ctrl.handle.Focus()
		}
	})
	ctrl.buildView(fmt.Sprintf("timeline-visual-editor-%d", msgID)).Style(style.Width(style.Fill))
}

func (app *App) renderTimelineCodeFocusedPill(msgID int) {
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
		ui.Text(func() string {
			app.timelineRev.Get()
			app.themeRev.Get()
			return "⟨/⟩ " + app.msgs().TimelineCodeFocusedBadge(app.focusedCodeIdx+1)
		}).Key(fmt.Sprintf("code-focus-badge-%d", msgID)).
			Role(ui.RoleStatus).
			Style(
				style.FontSize(11),
				style.FontWeight(style.Bold),
				style.SingleLine(true),
				style.TextColor(style.Palette.Accent),
				style.Background(style.Palette.Accent.Alpha(0.14)),
				style.BorderWidth(1),
				style.BorderColor(style.Palette.Accent.Alpha(0.55)),
				style.Padding(2, 8),
				style.Radius(RadiusSM),
			)
	})
}

func (app *App) renderPlanTray(_ ThemeSpec, _ *threadItem, maxW float32) {
	computePlanSummary := func() (doneCount, total, activeIdx int, allDone, threadRunning bool, headline string) {
		total = len(app.planSteps)
		if total == 0 {
			return 0, 0, -1, false, false, ""
		}
		activeIdx = -1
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
		allDone = doneCount == total
		threadRunning = app.isThreadRunning(app.activeThread())
		m := app.msgs()
		headline = m.PlanTraySummary(doneCount, total)
		if allDone {
			headline = m.PlanTrayAllDone(total)
		} else if activeIdx >= 0 && activeIdx < total && strings.TrimSpace(app.planSteps[activeIdx].Title) != "" {
			headline = headline + " · " + app.planSteps[activeIdx].Title
		}
		return doneCount, total, activeIdx, allDone, threadRunning, headline
	}

	headlineFn := func() string {
		app.planRev.Get()
		app.timelineRev.Get()
		app.themeRev.Get()
		_, _, _, _, _, headline := computePlanSummary()
		return headline
	}

	ui.Column().Key("composer-plan-tray").
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.Padding(SpaceTight, Space3),
			style.Gap(SpaceTight),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return style.Of(
					style.Background(spec.Tokens.TrayBg),
					style.BorderWidth(1),
					style.BorderColor(spec.Tokens.HairlineBorder),
				)
			}),
		).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space2)).Children(func() {
				toggle := ui.Row().Key("plan-tray-toggle").
					Role(ui.RoleButton).
					Expanded(func() bool {
						app.planRev.Get()
						return app.planTrayExpanded
					}).
					Label(headlineFn).
					Focusable().
					KeepFocus().
					TabStop(false).
					Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(Space2), style.Cursor(style.CursorPointer))
				toggle.OnClick(func() {
					app.planTrayExpanded = !app.planTrayExpanded
					if !app.planTrayExpanded {
						app.planTrayShowAll = false
					}
					app.notifyPlan()
				})
				toggle.Children(func() {
					ui.Text(func() string {
						app.planRev.Get()
						app.timelineRev.Get()
						app.themeRev.Get()
						_, total, activeIdx, allDone, threadRunning, _ := computePlanSummary()
						if total == 0 {
							return ""
						}
						if allDone {
							return "✓"
						}
						glyph, _ := planStepGlyphAndColor(app.currentTheme(), app.planSteps[activeIdx].Status, threadRunning)
						return glyph
					}).Style(
						style.FontSize(11),
						style.FontWeight(style.Bold),
						style.TextColor(func() style.Color {
							app.planRev.Get()
							app.timelineRev.Get()
							app.themeRev.Get()
							spec := app.currentTheme()
							_, total, activeIdx, allDone, threadRunning, _ := computePlanSummary()
							if total == 0 || allDone {
								return spec.Tokens.StatusDone
							}
							_, col := planStepGlyphAndColor(spec, app.planSteps[activeIdx].Status, threadRunning)
							return col
						}),
					)
					ui.Text(headlineFn).
						Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text), style.Grow(1)).
						TruncateMiddle()

					app.renderDisclosureChevron(func() bool {
						app.planRev.Get()
						return app.planTrayExpanded
					})
				})

				ui.Button(func() string {
					app.themeRev.Get()
					return app.msgs().PlanTrayEditBtn()
				}).Key("btn-plan-tray-edit").
					KeepFocus().
					Style(style.Padding(SpaceHair, Space2), style.Radius(NestedRadius(RadiusXL, SpaceTight))).
					OnClick(func() {
						app.enterPlanEditMode()
					})
			})

			ui.Show(func() bool {
				app.planRev.Get()
				return app.planTrayExpanded
			}, func() {
				renderStepsCol := func() {
					ui.Column().Key("plan-tray-steps").
						Style(style.Width(style.Fill), style.Gap(Space1), transitionDisclosureBody().attr()).
						Children(func() {
							ui.Dynamic(func() {
								app.planRev.Get()
								app.timelineRev.Get()
								app.themeRev.Get()
								spec := app.currentTheme()
								m := app.msgs()
								_, total, activeIdx, _, threadRunning, _ := computePlanSummary()
								if total == 0 {
									return
								}
								start, end := 0, total
								if total > 6 && !app.planTrayShowAll {
									start = max(0, min(activeIdx-1, total-3))
									end = min(total, start+3)
								}
								if start > 0 {
									ui.Button(m.PlanTrayEarlier(start)).Key("plan-tray-earlier").
										KeepFocus().Style(style.Padding(SpaceHair, Space2)).
										OnClick(func() {
											app.planTrayShowAll = true
											app.notifyPlan()
										})
								}
								for i := start; i < end; i++ {
									st := app.planSteps[i]
									glyph, col := planStepGlyphAndColor(spec, st.Status, threadRunning)
									ui.Row().Key(fmt.Sprintf("plan-tray-step-%d", i)).
										Style(style.Width(style.Fill), style.Gap(Space2), style.Align(style.Center)).
										Children(func() {
											ui.Text(glyph).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(col))
											titleAttrs := []style.Attr{
												style.FontSize(12),
												style.SingleLine(true),
												style.MinWidth(0),
												style.Grow(1),
											}
											if st.Status == "skipped" || st.Status == "done" {
												titleAttrs = append(titleAttrs, style.TextColor(style.Palette.TextMuted))
											}
											if st.Status == "skipped" {
												titleAttrs = append(titleAttrs, style.Strikethrough(true))
											}
											ui.Text(st.Title).Style(titleAttrs...).TruncateMiddle()
										})
								}
								if end < total {
									ui.Button(m.PlanTrayLater(total - end)).Key("plan-tray-later").
										KeepFocus().Style(style.Padding(SpaceHair, Space2)).
										OnClick(func() {
											app.planTrayShowAll = true
											app.notifyPlan()
										})
								}
							})
						})
				}
				ui.Show(func() bool {
					app.planRev.Get()
					return app.planTrayShowAll
				}, func() {
					ui.ScrollView().Key("plan-tray-steps-scroll").
						Style(style.Width(style.Fill), style.MaxHeight(240)).
						Children(renderStepsCol)
				}, renderStepsCol)
			})
		})
}

type indexedQueuedTurn struct {
	idx  int
	turn client.QueuedTurn
}

func (app *App) renderQueueTray(_ ThemeSpec, _ *threadItem, maxW float32) {
	syncingFn := func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		app.timelineRev.Get()
		return app.isActiveHostSyncing()
	}
	steerBlockedFn := func() bool {
		app.timelineRev.Get()
		app.sidebarRev.Get()
		return app.isSteerBlocked(app.activeThread())
	}

	ui.Column().Key("composer-queue-tray").
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.Padding(EvenInset(Space2)),
			style.Gap(SpaceTight),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return style.Of(
					style.Background(spec.Tokens.TrayBg),
					style.BorderWidth(1),
					style.BorderColor(spec.Tokens.HairlineBorder),
				)
			}),
		).
		Children(func() {
			ui.Row().Key("composer-queue-tray-header").
				Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(SpaceTight)).
				Children(func() {
					ui.Text(func() string {
						app.timelineRev.Get()
						app.sidebarRev.Get()
						app.themeRev.Get()
						n := 0
						if cur := app.activeThread(); cur != nil {
							n = len(cur.QueuedTurns)
						}
						return app.msgs().QueueTrayTitle(n)
					}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))

					ui.Show(steerBlockedFn, func() {
						ui.Text(func() string {
							app.themeRev.Get()
							return "· " + app.msgs().QueueTrayAutoSteerHint()
						}).Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).
							TruncateMiddle()
					})
				})

			ui.ScrollView().Key("composer-queue-tray-scroll").
				Style(style.Width(style.Fill), style.MaxHeight(180)).
				Children(func() {
					ui.Column().
						Style(style.Width(style.Fill), style.Gap(0)).
						Children(func() {
							ui.For(func() []indexedQueuedTurn {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.shellRev.Get()
								cur := app.activeThread()
								if cur == nil || len(cur.QueuedTurns) == 0 {
									return nil
								}
								out := make([]indexedQueuedTurn, len(cur.QueuedTurns))
								for i, q := range cur.QueuedTurns {
									out[i] = indexedQueuedTurn{idx: i, turn: q}
								}
								return out
							}, func(e indexedQueuedTurn) string {
								return e.turn.QueueID
							}, func(e indexedQueuedTurn) {
								q := e.turn
								preview := client.FormatQueuedTurnPreview(q.Prompt)
								ui.Row().Key("queue-item-"+q.QueueID).
									Style(
										style.Width(style.Fill),
										style.Padding(SpaceTight, Space1),
										style.Gap(Space2),
										style.Align(style.Center),
										style.Radius(0),
										transitionInteractiveColors().attr(),
										style.Dynamic(func() style.Attr {
											app.themeRev.Get()
											spec := app.currentTheme()
											return style.Of(
												style.Background(spec.Transparent),
												style.BorderWidth(1, 0, 0, 0),
												style.BorderColor(spec.Tokens.HairlineBorder),
												style.Hover(style.Background(style.Palette.SurfaceHover)),
											)
										}),
									).
									Children(func() {
										ui.Textf("#%d", e.idx+1).
											Style(style.FontSize(11), style.FontFeatures("tnum"), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
										ui.Text(preview).
											Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text), style.Grow(1)).
											TruncateMiddle()

										if q.Interrupt {
											ui.Text(func() string {
												app.themeRev.Get()
												return app.msgs().QueueTrayInterruptingBadge()
											}).Style(style.FontSize(11), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
										} else {
											canPromoteFn := func() bool {
												if !steerBlockedFn() {
													return true
												}
												cur := app.activeThread()
												return cur != nil && cur.Capabilities.SupportsCancel
											}
											ui.Show(canPromoteFn, func() {
												ui.Button(func() string {
													app.themeRev.Get()
													if steerBlockedFn() {
														return app.msgs().QueueTrayInterruptNow()
													}
													return app.msgs().QueueTraySteerNow()
												}).Key("btn-queue-steer-" + q.QueueID).
													KeepFocus().
													Disabled(syncingFn).
													Style(style.Padding(SpaceHair+1, Space2)).
													OnClick(func() {
														if !app.isActiveHostSyncing() {
															app.promoteQueuedTurn(q.QueueID)
														}
													})
											})
										}
										ui.Button(func() string {
											app.themeRev.Get()
											return app.msgs().QueueTrayRemove()
										}).Key("btn-queue-remove-" + q.QueueID).
											KeepFocus().
											Disabled(syncingFn).
											Style(style.Padding(SpaceHair+1, Space2)).
											OnClick(func() {
												if !app.isActiveHostSyncing() {
													app.removeQueuedTurn(q.QueueID)
												}
											})
									})
							})
						})
				})
		})
}

func (app *App) renderSessionErrorCard(_ ThemeSpec, th *threadItem, maxW float32) {
	tid := ""
	if th != nil {
		tid = th.ID
	}
	readErr := func() (*threadItem, *protocol.SessionErrorPayload, bool) {
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		app.themeRev.Get()
		cur := app.activeThread()
		if cur == nil || cur.LastError == nil {
			return cur, nil, false
		}
		return cur, cur.LastError, protocol.IsQuotaExhaustedRPCError(&cur.LastError.Error)
	}
	dismissLabelFn := func() string {
		app.themeRev.Get()
		return app.msgs().SessionErrorDismissBtn()
	}

	ui.Row().Key("session-error-card-"+tid).
		Role(ui.RoleAlert).
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.Padding(Space2, Space3),
			style.Gap(Space2),
			style.Align(style.Center),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				col := app.currentTheme().Tokens.StatusFailed
				return style.Of(
					style.Background(col.Alpha(0.10)),
					style.BorderWidth(1),
					style.BorderColor(col.Alpha(0.65)),
				)
			}),
		).
		Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(SpaceHair)).Children(func() {
				ui.Text(func() string {
					_, _, isQuota := readErr()
					m := app.msgs()
					if isQuota {
						return m.SessionErrorQuotaTitle()
					}
					return "✕ " + m.SessionErrorTitle()
				}).Key("session-error-title").
					Style(
						style.FontSize(12),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.MinWidth(0),
						style.TextColor(func() style.Color {
							app.themeRev.Get()
							return app.currentTheme().Tokens.StatusFailed
						}),
					).TruncateMiddle()
				ui.ScrollView().Key("session-error-message-scroll").
					Style(style.Width(style.Fill), style.MaxHeight(160)).
					Children(func() {
						ui.Text(func() string {
							_, lastErr, _ := readErr()
							if lastErr == nil {
								return ""
							}
							rpcCopy := lastErr.Error
							return app.localizeRPCError(&rpcCopy)
						}).Key("session-error-message").
							Selectable().
							Tooltip(func() string {
								_, lastErr, isQuota := readErr()
								if !isQuota || lastErr == nil {
									return ""
								}
								raw := strings.TrimSpace(lastErr.Error.Message)
								if raw == "" {
									return ""
								}
								rpcCopy := lastErr.Error
								if raw == strings.TrimSpace(app.localizeRPCError(&rpcCopy)) {
									return ""
								}
								return raw
							}).
							Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.MinWidth(0))
					})
			})

			ui.Row().Style(style.Align(style.Center), style.Gap(SpaceTight), style.NoShrink(true)).Children(func() {
				ui.Show(func() bool {
					_, _, isQuota := readErr()
					return isQuota
				}, func() {
					ui.PrimaryButton(func() string {
						app.themeRev.Get()
						return app.msgs().SessionErrorSwitchModelBtn()
					}).Key("btn-error-switch-model").
						KeepFocus().
						Disabled(func() bool {
							app.shellRev.Get()
							app.sidebarRev.Get()
							app.timelineRev.Get()
							app.overlayRev.Get()
							return app.isActiveHostSyncing() || app.harnessSwitchInFlight || app.sessionCreateInFlight
						}).
						Style(
							style.Padding(Space1, SpaceSnug),
							style.Radius(RadiusMD),
							style.FontSize(11),
							style.FontWeight(style.Medium),
							style.SingleLine(true),
							style.NoShrink(true),
						).
						OnClick(func() {
							app.openModelPicker()
						})
				})

				ui.ButtonBase().Key("btn-error-dismiss").
					Role(ui.RoleButton).
					Label(dismissLabelFn).
					Tooltip(dismissLabelFn).
					KeepFocus().
					Style(
						style.Width(24),
						style.Height(24),
						style.Radius(NestedRadius(RadiusXL, Space2)),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.NoShrink(true),
						style.Cursor(style.CursorPointer),
						transitionInteractiveColors().attr(),
						style.Dynamic(func() style.Attr {
							app.themeRev.Get()
							spec := app.currentTheme()
							return style.Of(
								style.Background(spec.Transparent),
								style.Hover(style.Background(spec.Tokens.SecondaryBtnBg)),
								style.Pressed(style.Background(spec.Tokens.SecondaryBtnHover)),
							)
						}),
					).
					OnClick(func() {
						if cur := app.activeThread(); cur != nil {
							app.dismissSessionError(cur.ID)
						} else if tid != "" {
							app.dismissSessionError(tid)
						}
					}).
					Children(func() {
						ui.Text("×").Style(
							style.FontSize(14),
							style.FontWeight(style.Medium),
							style.TextColor(style.Palette.Text),
						)
					})
			})
		})
}

// ApprovalBoundaryColor returns the WCAG AA semantic accent color for boundary.
func ApprovalBoundaryColor(spec ThemeSpec, boundary protocol.ApprovalBoundary) style.Color {
	switch boundary {
	case protocol.BoundaryWorkspaceWrite:
		return spec.Tokens.StatusWorking
	case protocol.BoundaryOutsideWorkspace, protocol.BoundaryNetwork, protocol.BoundaryPeerWake, protocol.BoundaryPeerSpawn:
		return spec.Tokens.StatusApproval
	case protocol.BoundarySecrets, protocol.BoundaryDestructiveGit:
		return spec.Tokens.StatusFailed
	case protocol.BoundaryQuestion:
		return spec.Tokens.StatusPlan
	default:
		return spec.Tokens.StatusApproval
	}
}

func (app *App) approvalBoundaryBadge(spec ThemeSpec, boundary protocol.ApprovalBoundary) (string, style.Color) {
	m := app.msgs()
	col := ApprovalBoundaryColor(spec, boundary)
	switch boundary {
	case protocol.BoundaryWorkspaceWrite:
		return m.ApprovalBoundaryWorkspace(), col
	case protocol.BoundaryOutsideWorkspace:
		return m.ApprovalBoundaryOutside(), col
	case protocol.BoundaryNetwork:
		return m.ApprovalBoundaryNetwork(), col
	case protocol.BoundarySecrets:
		return m.ApprovalBoundarySecrets(), col
	case protocol.BoundaryDestructiveGit:
		return m.ApprovalBoundaryDestructive(), col
	case protocol.BoundaryQuestion:
		return m.ApprovalBoundaryQuestion(), col
	case protocol.BoundaryPeerWake:
		return m.ApprovalBoundaryPeerWake(), col
	case protocol.BoundaryPeerSpawn:
		return m.ApprovalBoundaryPeerSpawn(), col
	default:
		return m.ApprovalBoundaryCommand(), col
	}
}

func approvalRequestSummary(req *protocol.ApprovalRequest) string {
	if req == nil {
		return ""
	}
	for _, candidate := range []string{req.Command, req.FilePath, req.Title, req.ReasonCode, string(req.Kind)} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (app *App) renderApprovalBanner(_ ThemeSpec, _ *threadItem, _ *protocol.ApprovalRequest, maxW float32) {
	c := ui.Current()
	reg := app.vim.Registry()

	currentReq := func() (*threadItem, *protocol.ApprovalRequest) {
		cur := app.activeThread()
		if cur == nil {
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
	boundaryInfo := func() (string, style.Color) {
		spec := app.currentTheme()
		cur, req := currentReq()
		if req == nil {
			return "", spec.Tokens.StatusApproval
		}
		workspaceRoot := ""
		if cur != nil {
			workspaceRoot = cur.WorktreePath
		}
		boundary := protocol.ClassifyApprovalBoundary(*req, workspaceRoot)
		return app.approvalBoundaryBadge(spec, boundary)
	}
	syncTooltipFn := func() string {
		app.themeRev.Get()
		if syncingFn() {
			return app.msgs().TooltipSyncingBlocked()
		}
		return ""
	}

	approvalDetailsKey := func(req *protocol.ApprovalRequest) string {
		if req == nil {
			return ""
		}
		if id := strings.TrimSpace(req.ApprovalID); id != "" {
			return id
		}
		return "session:" + strings.TrimSpace(req.SessionID)
	}
	approvalHasDetails := func(req *protocol.ApprovalRequest) bool {
		if req == nil {
			return false
		}
		summary := approvalRequestSummary(req)
		return strings.TrimSpace(req.Command) != "" ||
			strings.TrimSpace(req.Cwd) != "" ||
			len(req.FilePaths) > 0 ||
			strings.TrimSpace(req.Patch) != "" ||
			(strings.TrimSpace(req.Message) != "" && strings.TrimSpace(req.Message) != summary)
	}
	detailsOpenFn := func() bool {
		app.timelineRev.Get()
		app.overlayRev.Get()
		_, req := currentReq()
		if req == nil || app.peekDetailsExpanded == nil {
			return false
		}
		return app.peekDetailsExpanded[approvalDetailsKey(req)]
	}

	ui.Column().Key("approval-banner").
		Role(ui.RoleAlert).
		Style(
			style.Width(style.Fill),
			style.MaxWidth(maxW),
			style.Radius(RadiusXL),
			transitionInlineTray().attr(),
			style.Dynamic(func() style.Attr {
				app.timelineRev.Get()
				app.sidebarRev.Get()
				app.vimRev.Get()
				app.themeRev.Get()
				_, boundaryCol := boundaryInfo()
				borderW := float32(1)
				borderCol := boundaryCol.Alpha(0.55)
				if app.vimEnabled && app.vim.Context() == vim.CtxApproval {
					borderW = 2
					borderCol = boundaryCol
				}
				bannerWinH := c.Size().Get().Height
				bannerPadV := Space2
				bannerPadH := Space3
				bannerGap := Space2
				if bannerWinH > 0 && bannerWinH < 620 {
					bannerPadV = SpaceTight
					bannerPadH = SpaceSnug
					bannerGap = Space1
				}
				return style.Of(
					style.Padding(bannerPadV, bannerPadH),
					style.Gap(bannerGap),
					style.Background(boundaryCol.Alpha(0.12)),
					style.BorderWidth(borderW),
					style.BorderColor(borderCol),
				)
			}),
		).
		Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(Space1)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(Space2), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text(func() string {
						app.timelineRev.Get()
						app.sidebarRev.Get()
						app.themeRev.Get()
						lbl, _ := boundaryInfo()
						return lbl
					}).Key("approval-boundary-badge").
						Style(
							style.FontSize(10),
							style.FontWeight(style.Bold),
							style.SingleLine(true),
							style.Padding(SpaceHair, SpaceTight),
							style.Radius(RadiusSM),
							style.Dynamic(func() style.Attr {
								app.timelineRev.Get()
								app.sidebarRev.Get()
								app.themeRev.Get()
								spec := app.currentTheme()
								_, boundaryCol := boundaryInfo()
								return style.Of(
									style.TextColor(boundaryCol),
									style.Background(spec.Tokens.CardBg),
									style.BorderWidth(0),
								)
							}),
						)
					ui.Text(func() string {
						app.timelineRev.Get()
						app.sidebarRev.Get()
						app.themeRev.Get()
						_, req := currentReq()
						if req == nil {
							return ""
						}
						return "⚠ " + app.msgs().ApprovalBannerTitle(approvalRequestSummary(req))
					}).Style(style.FontSize(12), style.FontWeight(style.Bold), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.Text), style.Grow(1)).
						TruncateMiddle().
						Tooltip(func() string {
							app.timelineRev.Get()
							app.sidebarRev.Get()
							if _, req := currentReq(); req != nil {
								return approvalRequestSummary(req)
							}
							return ""
						})
				})

				ui.Show(func() bool {
					app.vimRev.Get()
					return app.vimEnabled
				}, func() {
					ui.Text(func() string {
						app.vimRev.Get()
						app.themeRev.Get()
						return app.msgs().ApprovalShortcutHint(app.vim.Leader())
					}).Key("approval-shortcut-hint").
						Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).
						TruncateMiddle()
				})

				ui.Show(syncingFn, func() {
					ui.Text(func() string {
						app.themeRev.Get()
						return app.msgs().ApprovalSyncingLocked()
					}).Role(ui.RoleStatus).
						Style(
							style.FontSize(11),
							style.FontWeight(style.Bold),
							style.TextColor(func() style.Color {
								app.themeRev.Get()
								return app.currentTheme().Tokens.StatusApproval
							}),
						)
				})

				ui.Show(func() bool {
					app.timelineRev.Get()
					app.sidebarRev.Get()
					_, req := currentReq()
					return approvalHasDetails(req) && detailsOpenFn()
				}, func() {
					type approvalDetailsDrawerKey struct {
						id       string
						cmd      string
						cwd      string
						files    string
						msg      string
						patch    string
						themeRev uint64
					}
					ui.DynamicOn(func() approvalDetailsDrawerKey {
						app.timelineRev.Get()
						app.sidebarRev.Get()
						tRev := app.themeRev.Get()
						_, req := currentReq()
						if req == nil {
							return approvalDetailsDrawerKey{themeRev: tRev}
						}
						return approvalDetailsDrawerKey{
							id:       approvalDetailsKey(req),
							cmd:      strings.TrimSpace(req.Command),
							cwd:      strings.TrimSpace(req.Cwd),
							files:    strings.Join(req.FilePaths, "\n"),
							msg:      strings.TrimSpace(req.Message),
							patch:    strings.TrimSpace(req.Patch),
							themeRev: tRev,
						}
					}, func(dk approvalDetailsDrawerKey) {
						if dk.id == "" {
							return
						}
						spec := app.currentTheme()
						tok := app.surfaceTokens()
						_, req := currentReq()
						summary := ""
						if req != nil {
							summary = approvalRequestSummary(req)
						}
						ui.ScrollView().Key("approval-details-scroll").
							Style(
								style.Width(style.Fill),
								style.MaxHeight(180),
								style.Padding(Space2),
								style.Radius(RadiusMD),
								style.Background(tok.TrayBg),
								style.BorderWidth(1),
								style.BorderColor(tok.HairlineBorder),
							).
							Children(func() {
								ui.Column().Style(style.Width(style.Fill), style.Gap(Space1)).Children(func() {
									if dk.cmd != "" {
										ui.Text(dk.cmd).
											Key("approval-detail-command").
											Style(style.Font(platformCodeFont()), style.FontSize(11.5), style.TextColor(spec.UI.Text)).
											Selectable()
									}
									if dk.cwd != "" {
										ui.Text(dk.cwd).
											Key("approval-detail-cwd").
											Style(style.FontSize(11), style.TextColor(spec.UI.TextMuted)).
											Selectable()
									}
									if dk.files != "" {
										ui.Text(dk.files).
											Key("approval-detail-files").
											Style(style.FontSize(11), style.TextColor(spec.UI.TextMuted)).
											Selectable()
									}
									if dk.msg != "" && dk.msg != summary {
										ui.Text(dk.msg).
											Key("approval-detail-message").
											Style(style.FontSize(11.5), style.TextColor(spec.UI.TextMuted)).
											Selectable()
									}
									if dk.patch != "" {
										ui.Text(dk.patch).
											Key("approval-detail-patch").
											Style(style.Font(platformCodeFont()), style.FontSize(11), style.TextColor(spec.UI.Text)).
											Selectable()
									}
									app.renderExpandedCardCollapseFooter("btn-approval-details-collapse", true, func() {
										if app.peekDetailsExpanded == nil {
											return
										}
										if app.peekDetailsExpanded[dk.id] {
											app.peekDetailsExpanded[dk.id] = false
											app.notifyTimeline()
										}
									})
								})
							})
					})
				})
			})

			ui.Row().Style(style.Width(style.Fill), style.Gap(SpaceTight), style.Wrap(true), style.Justify(style.End), style.Align(style.Center)).Children(func() {
				ui.Show(func() bool {
					app.timelineRev.Get()
					app.sidebarRev.Get()
					_, req := currentReq()
					return approvalHasDetails(req)
				}, func() {
					ui.Button(func() string {
						app.themeRev.Get()
						if detailsOpenFn() {
							return app.msgs().ApprovalDetailsHide()
						}
						return app.msgs().ApprovalDetailsShow()
					}).Key("btn-approval-details-toggle").
						KeepFocus().
						Style(style.Padding(Space1, Space2), style.Radius(RadiusSM)).
						OnClick(func() {
							_, req := currentReq()
							if req == nil {
								return
							}
							key := approvalDetailsKey(req)
							if app.peekDetailsExpanded == nil {
								app.peekDetailsExpanded = make(map[string]bool)
							}
							app.peekDetailsExpanded[key] = !app.peekDetailsExpanded[key]
							app.notifyTimeline()
							app.notifyOverlay()
						})
					ui.Spacer()
				})

				ui.PrimaryButton(func() string {
					app.vimRev.Get()
					app.themeRev.Get()
					if !app.vimEnabled {
						return app.msgs().ApprovalApproveOnceStandard()
					}
					return app.msgs().ApprovalApproveOnce()
				}).Key("btn-approve-once").
					KeepFocus().
					Disabled(disabledFn).
					Tooltip(syncTooltipFn).
					Style(style.Padding(Space1, SpaceSnug)).
					OnClick(func() {
						if !app.isActiveHostSyncing() && !app.approvalInFlight {
							_ = reg.Execute(vim.ActionApprovalOnce, nil)
						}
					})

				ui.Button(func() string {
					app.vimRev.Get()
					app.themeRev.Get()
					if !app.vimEnabled {
						return app.msgs().ApprovalApproveSessionStandard()
					}
					return app.msgs().ApprovalApproveSession()
				}).Key("btn-approve-session").
					KeepFocus().
					Disabled(disabledFn).
					Tooltip(syncTooltipFn).
					Style(style.Padding(Space1, SpaceSnug)).
					OnClick(func() {
						if !app.isActiveHostSyncing() && !app.approvalInFlight {
							_ = reg.Execute(vim.ActionApprovalSession, nil)
						}
					})

				ui.Button(func() string {
					app.vimRev.Get()
					app.themeRev.Get()
					if !app.vimEnabled {
						return app.msgs().ApprovalDenyStandard()
					}
					return app.msgs().ApprovalDeny()
				}).Key("btn-approve-deny").
					KeepFocus().
					Disabled(disabledFn).
					Tooltip(syncTooltipFn).
					Style(style.Padding(Space1, SpaceSnug)).
					OnClick(func() {
						if !app.isActiveHostSyncing() && !app.approvalInFlight {
							_ = reg.Execute(vim.ActionApprovalDeny, nil)
						}
					})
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

// composerControlH is the single height shared by circular and pill controls
// in the composer's trailing row (28px).
const composerControlH float32 = 28

type composerPrimaryActionMatchKey struct{}

// composerPrimaryCircle renders the 28x28 circular primary composer button
// (send / stop): monochrome near-white (dark) or near-black (light) fill,
// borderless, opacity 0.4 when disabled, centering a 14px arrow-up glyph or
// 10x10 rounded-3px stop square.
func composerPrimaryCircle(
	spec ThemeSpec,
	key, label, tooltip string,
	disabled bool,
	content func(ink style.Color),
) ui.Element {
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Style(
			style.Width(composerControlH),
			style.Height(composerControlH),
			style.NoShrink(true),
			style.Radius(RadiusPill),
			style.Align(style.Center),
			style.Justify(style.Center),
			transitionComposerActionPrimary(composerPrimaryActionMatchKey{}).attr(),
			style.Background(spec.Tokens.PrimaryBtnBg),
			style.Hover(style.Background(spec.Tokens.PrimaryBtnHoverBg)),
			style.Pressed(style.Background(spec.Tokens.PrimaryBtnActiveBg)),
		)
	if disabled {
		btn.Style(ui.LiveOpacity(0.4))
	} else {
		btn.Style(style.Cursor(style.CursorPointer))
	}
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		content(spec.Tokens.PrimaryBtnText)
	})
	return btn
}

// composerPrimaryPill renders the 28px monochrome primary pill button
// with visible verb label + leading/trailing glyph so mid-turn Steer and Queue
// actions remain self-describing without hovering.
func composerPrimaryPill(
	spec ThemeSpec,
	key, label, tooltip string,
	disabled bool,
	content func(ink style.Color),
) ui.Element {
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Style(
			style.Height(composerControlH),
			style.Padding(0, SpaceSnug),
			style.Gap(Space1),
			style.NoShrink(true),
			style.Radius(RadiusMD),
			style.Align(style.Center),
			style.Justify(style.Center),
			transitionComposerActionPrimary(composerPrimaryActionMatchKey{}).attr(),
			style.Background(spec.Tokens.PrimaryBtnBg),
			style.Hover(style.Background(spec.Tokens.PrimaryBtnHoverBg)),
			style.Pressed(style.Background(spec.Tokens.PrimaryBtnActiveBg)),
		)
	if disabled {
		btn.Style(ui.LiveOpacity(0.4))
	} else {
		btn.Style(style.Cursor(style.CursorPointer))
	}
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		content(spec.Tokens.PrimaryBtnText)
	})
	return btn
}

// composerSecondaryCircle renders the quiet 28x28 circular secondary
// button (used for Stop when a follow-up draft is ready to send/queue).
func composerSecondaryCircle(
	spec ThemeSpec,
	t *ui.Theme,
	key, label, tooltip string,
	disabled, dangerHover bool,
	content func(ink style.Color),
) ui.Element {
	hoverBg := spec.Tokens.SecondaryBtnHover
	pressBg := spec.Tokens.SecondaryBtnActive
	if dangerHover {
		hoverBg = spec.Tokens.StatusFailed.Alpha(0.14)
		pressBg = spec.Tokens.StatusFailed.Alpha(0.22)
	}
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Style(
			style.Width(composerControlH),
			style.Height(composerControlH),
			style.NoShrink(true),
			style.Radius(RadiusPill),
			style.Align(style.Center),
			style.Justify(style.Center),
			transitionComposerActionSecondary().attr(),
			style.Background(spec.Tokens.SecondaryBtnBg),
			style.Hover(style.Background(hoverBg)),
			style.Pressed(style.Background(pressBg)),
		)
	if disabled {
		btn.Style(ui.LiveOpacity(0.4))
	} else {
		btn.Style(style.Cursor(style.CursorPointer))
	}
	ink := style.Palette.TextMuted
	if t != nil {
		ink = t.TextMuted
	}
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		content(ink)
	})
	return btn
}

// composerSecondaryPill renders the quiet 28px secondary pill button
// (used for Queue beside the primary Steer pill when typing mid-turn).
func composerSecondaryPill(
	spec ThemeSpec,
	_ *ui.Theme,
	key, label, tooltip string,
	disabled bool,
) ui.Element {
	btn := ui.ButtonBase().Key(key).
		Role(ui.RoleButton).
		Label(label).
		KeepFocus().
		Disabled(disabled).
		DimDisabled(false).
		Style(
			style.Height(composerControlH),
			style.Padding(0, SpaceSnug),
			style.NoShrink(true),
			style.Radius(RadiusMD),
			style.Align(style.Center),
			style.Justify(style.Center),
			transitionComposerActionSecondary().attr(),
			style.Background(spec.Tokens.SecondaryBtnBg),
			style.Hover(style.Background(spec.Tokens.SecondaryBtnHover)),
			style.Pressed(style.Background(spec.Tokens.SecondaryBtnActive)),
		)
	if disabled {
		btn.Style(ui.LiveOpacity(0.4))
	} else {
		btn.Style(style.Cursor(style.CursorPointer))
	}
	if tooltip != "" {
		btn.Tooltip(tooltip)
	}
	btn.Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(style.Palette.Text))
	})
	return btn
}

func (app *App) renderFloatingComposer(_ ThemeSpec, _ *threadItem) {
	c := ui.Current()
	reg := app.vim.Registry()
	ctrl := app.rebindComposerControllerForRemount()

	// Synchronize retained composer editor.State whenever vim/theme/composer/overlay/popover
	// state or buffer text version changes. Runs in Watch.apply so Refresh() and conditional
	// notifyComposer() are strictly outside View/Effect and cannot loop.
	type composerSyncKey struct {
		vimRev            uint64
		themeRev          uint64
		composerRev       uint64
		overlayRev        uint64
		shellRev          uint64
		sidebarRev        uint64
		pickerOpen        bool
		remoteOpen        bool
		archivedOpen      bool
		projectOpen       bool
		accessOpen        bool
		whereOpen         bool
		modelOpen         bool
		commitOpen        bool
		groupMenuOpen     bool
		newThreadProjOpen bool
		editorVersion     uint64
	}
	syncInitialized := false
	lastNotifiedDraft := app.composerDraft
	lastNotifiedACKind := app.composerACKind
	lastNotifiedACQuery := app.composerACQuery
	lastNotifiedACIdx := app.composerACIdx
	lastNotifiedACLen := len(app.composerACItems)
	lastNotifiedACDismissed := app.composerACDismissed

	ui.Watch(func() composerSyncKey {
		return composerSyncKey{
			vimRev:            app.vimRev.Get(),
			themeRev:          app.themeRev.Get(),
			composerRev:       app.composerRev.Get(),
			overlayRev:        app.overlayRev.Get(),
			shellRev:          app.shellRev.Get(),
			sidebarRev:        app.sidebarRev.Get(),
			pickerOpen:        ensureBool(&app.pickerOpen).Get(),
			remoteOpen:        ensureBool(&app.remoteModalOpen).Get(),
			archivedOpen:      ensureBool(&app.archivedModalOpen).Get(),
			projectOpen:       ensureBool(&app.projectModalOpen).Get(),
			accessOpen:        ensureBool(&app.accessPopoverOpen).Get(),
			whereOpen:         ensureBool(&app.wherePopoverOpen).Get(),
			modelOpen:         ensureBool(&app.modelPickerOpen).Get(),
			commitOpen:        ensureBool(&app.commitPopoverOpen).Get(),
			groupMenuOpen:     ensureBool(&app.sidebarGroupMenuOpen).Get(),
			newThreadProjOpen: ensureBool(&app.newThreadProjPickerOpen).Get(),
			editorVersion:     ctrl.state.Version(),
		}
	}, func(_, _ composerSyncKey) {
		th := app.activeThread()
		targetID := "composer"
		if th != nil {
			targetID = th.ID
		}
		app.vim.SetActiveTarget(targetID)

		spec := app.currentTheme()
		m := app.msgs()
		inComposer := app.vim.Context() == vim.CtxComposer && !app.isComposerInputBlocked()
		isInsert := inComposer && app.vim.Mode() == vim.ModeInsert
		placeholder := m.ComposerPlaceholder()
		if app.vimEnabled && !isInsert {
			placeholder = m.ComposerPlaceholderNormal(
				app.vim.InsertHintKey(),
				app.vim.NavHintKeys(),
			)
		}

		ctrl.syncBeforeComposerBuild(spec, placeholder, m.ComposerSend())

		if ctrl.focusPending && app.composerHandle.Valid() {
			ctrl.focusPending = false
			if !app.isComposerInputBlocked() && app.vim.Mode() != vim.ModeTerminal && app.vim.Mode() != vim.ModeDiffNote {
				app.composerHandle.Focus()
			}
		}

		changed := app.composerDraft != lastNotifiedDraft ||
			app.composerACKind != lastNotifiedACKind ||
			app.composerACQuery != lastNotifiedACQuery ||
			app.composerACIdx != lastNotifiedACIdx ||
			len(app.composerACItems) != lastNotifiedACLen ||
			app.composerACDismissed != lastNotifiedACDismissed
		lastNotifiedDraft = app.composerDraft
		lastNotifiedACKind = app.composerACKind
		lastNotifiedACQuery = app.composerACQuery
		lastNotifiedACIdx = app.composerACIdx
		lastNotifiedACLen = len(app.composerACItems)
		lastNotifiedACDismissed = app.composerACDismissed
		if syncInitialized && changed {
			app.notifyComposer()
		}
		syncInitialized = true
	})

	card := ui.Column().Key("chat-composer").
		OnFileDragOver(func(over bool) {
			ensureBool(&app.composerFileDragOver).Set(over)
		}).
		OnFileDrop(func(files []string) {
			ensureBool(&app.composerFileDragOver).Set(false)
			app.handleDroppedLocalFiles(files)
		}).
		Style(
			style.Width(style.Fill),
			style.Radius(RadiusComposer),
			transitionInteractiveColors().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				app.vimRev.Get()
				app.composerRev.Get()
				app.overlayRev.Get()
				app.shellRev.Get()
				dragOver := ensureBool(&app.composerFileDragOver).Get()
				winH := c.Size().Get().Height
				spec := app.currentTheme()

				cardPadV := SpaceSnug
				cardPadH := float32(14)
				cardGap := Space2
				if winH > 0 && winH < 620 {
					cardPadV = Space2
					cardPadH = SpaceSnug
					cardGap = SpaceTight
				}

				borderW := float32(1)
				borderCol := spec.Tokens.HairlineBorder
				inComposer := app.vim.Context() == vim.CtxComposer
				mode := app.vim.Mode()
				if dragOver {
					borderW = 2
					borderCol = style.Palette.Accent
				} else if inComposer {
					borderW = 2
					if !app.vimEnabled {
						borderCol = style.Palette.Accent
					} else {
						switch {
						case mode == vim.ModeInsert:
							borderCol = spec.StatusInsert
						case mode == vim.ModeVisual || ctrl.buf.Visual() != vim.VisualNone:
							borderCol = spec.StatusVisual
						default:
							borderCol = spec.FocusNormal
						}
					}
				}

				return style.Of(
					style.Padding(cardPadV, cardPadH),
					style.Gap(cardGap),
					style.Background(spec.ComposerBg),
					style.BorderWidth(borderW),
					style.BorderColor(borderCol),
					style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: spec.Tokens.ComposerShadow}),
				)
			}),
		)

	var paintedContextUsage *client.ContextWindowUsage
	var paintedContextSpec ThemeSpec
	ui.Effect(func() {
		app.themeRev.Get()
		app.composerRev.Get()
		app.timelineRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		paintedContextUsage = app.activeComposerContextUsage()
		paintedContextSpec = app.currentTheme()
		card.Repaint()
	})
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		drawComposerTopEdgeContextBar(p, r, paintedContextUsage, paintedContextSpec, RadiusComposer)
	})

	contextDetailExpanded := ui.NewSignal(false)

	card.Children(func() {
		ui.Show(func() bool {
			app.vimRev.Get()
			app.composerRev.Get()
			return app.vimEnabled && app.vim.Context() == vim.CtxComposer && app.vim.Mode() != vim.ModeInsert
		}, func() {
			ui.Row().Key("composer-modal-bar").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				modalPillState := func() (style.Color, string) {
					spec := app.currentTheme()
					m := app.msgs()
					mode := app.vim.Mode()
					switch {
					case mode == vim.ModeVisual || ctrl.buf.Visual() != vim.VisualNone:
						return spec.StatusVisual, m.ComposerHintVisual()
					case mode == vim.ModeOpPending || ctrl.buf.PendingOp() != "":
						pendingStr := ctrl.buf.PendingDisplay()
						if pendingStr == "" {
							pendingStr = "op"
						}
						return spec.FocusNormal, m.ComposerHintOpPending(pendingStr)
					default:
						upKey := formatComposerUpHintKey(app.vim.Leader(), app.vim.Preset())
						return spec.FocusNormal, m.ComposerHintModal(upKey, app.vim.InsertHintKey())
					}
				}

				ui.Text(func() string {
					app.vimRev.Get()
					app.composerRev.Get()
					app.themeRev.Get()
					_, hintText := modalPillState()
					return hintText
				}).Key("composer-modal-hint").
					Role(ui.RoleStatus).
					Style(
						style.FontSize(11),
						style.FontWeight(style.Bold),
						style.SingleLine(true),
						style.MinWidth(0),
						style.Padding(2, 8),
						style.Radius(RadiusSM),
						style.Dynamic(func() style.Attr {
							app.vimRev.Get()
							app.composerRev.Get()
							app.themeRev.Get()
							pillBg, _ := modalPillState()
							return style.Of(style.TextColor(ContrastInk(pillBg)), style.Background(pillBg))
						}),
					).TruncateMiddle()

				ui.Spacer()

				ui.Show(func() bool {
					app.vimRev.Get()
					app.composerRev.Get()
					return app.vim.Mode() == vim.ModeNormal && ctrl.buf.Visual() == vim.VisualNone && ctrl.buf.PendingOp() == ""
				}, func() {
					ui.Button(func() string {
						app.vimRev.Get()
						app.themeRev.Get()
						return app.msgs().ComposerEnterInsertBtn(app.vim.InsertHintKey())
					}).Key("btn-composer-enter-insert").
						KeepFocus().
						Style(style.NoShrink(true), style.Padding(2, 8)).
						OnClick(func() {
							app.enterComposerInsert("i")
						})
				})
			})
		})

		app.renderComposerDropBanner()
		app.renderComposerAttachmentChips()

		// Retained composer editor.View — mounted once for the lifetime of chat-pane.
		editorEl := ctrl.buildView("composer-input").
			Style(
				style.Width(style.Fill),
				style.Height(func() style.Length {
					app.shellRev.Get()
					app.composerRev.Get()
					app.timelineRev.Get()
					app.planRev.Get()
					app.overlayRev.Get()
					ctrl.state.Version()
					sz := c.Size().Get()
					winW, winH := sz.Width, sz.Height
					centerW := app.estimatedCenterWidth(winW)
					dockCenterW := centerW
					if dockCenterW <= 0 {
						dockCenterW = ComposerMaxWidth
					}
					dockW := min(ComposerMaxWidth, max(float32(220), dockCenterW-40))
					textW := max(float32(160), dockW-44)
					colsPerRow := max(16, int(textW/8.4))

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
					editorH := float32(rows)*24 + 6
					if editorH < 52 {
						editorH = 52
					}
					maxEditorH := float32(168)
					if winH > 0 && winH < 620 {
						maxEditorH = 96
						cur := app.activeThread()
						hasDockTray := (cur != nil && (cur.PendingApproval != nil || cur.LastError != nil || len(cur.QueuedTurns) > 0)) ||
							len(app.planSteps) > 0 || app.timelineSearchOpen || app.timelineSearchConfirmed != ""
						if hasDockTray {
							maxEditorH = 50
						}
					}
					if editorH > maxEditorH {
						editorH = maxEditorH
					}
					return style.Px(editorH)
				}),
			)
		editorEl.OnPressInside(func() {
			inComposer := app.vim.Context() == vim.CtxComposer
			isInsert := inComposer && app.vim.Mode() == vim.ModeInsert
			if !inComposer || (!app.vimEnabled && !isInsert) {
				app.enterComposerInsert("i")
			}
		})
		if (!app.vimEnabled && app.canAutoFocusStandardComposer()) ||
			(app.vim.Context() == vim.CtxComposer && !app.isComposerInputBlocked() && app.vim.Mode() != vim.ModeTerminal && app.vim.Mode() != vim.ModeDiffNote) {
			editorEl.AutoFocus()
		}

		// Bottom composer controls: quiet '+' attach trigger & leading hint/IME on the left,
		// 28x28 circular monochrome action button(s) anchored cleanly to the right.
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(Space2)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(SpaceTight)).Children(func() {
				app.renderComposerAttachButtonAndMenu()

				type leadingStatusKey struct {
					mode         int // 0=none, 1=starting, 2=auto-steer, 3=enter-hint, 4=ctrl-c-clear
					startHarness protocol.HarnessKind
					creatingWT   bool
					wtBranch     string
					animate      bool
					reduceMotion bool
					themeRev     uint64
				}
				ui.DynamicOn(func() leadingStatusKey {
					app.composerRev.Get()
					app.timelineRev.Get()
					app.sidebarRev.Get()
					app.shellRev.Get()
					app.vimRev.Get()
					tRev := app.themeRev.Get()
					centerW := app.estimatedCenterWidth(c.Size().Get().Width)
					th := app.activeThread()
					running := app.isThreadRunning(th)
					starting := app.sessionCreateInFlight
					hasDraft := strings.TrimSpace(app.composerDraft) != "" || len(app.composerAttachments) > 0
					inComposer := app.vim.Context() == vim.CtxComposer
					mode := app.vim.Mode()
					hideEnterHint := app.vimEnabled && inComposer && (mode == vim.ModeVisual || mode == vim.ModeOpPending || ctrl.buf.Visual() != vim.VisualNone || ctrl.buf.PendingOp() != "")

					if starting {
						sh := app.draftStartingHarness
						if sh == "" {
							sh = app.effectiveComposerHarness()
						}
						return leadingStatusKey{
							mode:         1,
							startHarness: sh,
							creatingWT:   app.draftStartingCreatingWorktree,
							wtBranch:     app.draftStartingWorktreeBranch,
							animate:      app.shouldAnimateThinkingIn(c),
							reduceMotion: c != nil && c.Preferences().ReduceMotion,
							themeRev:     tRev,
						}
					}
					if ctrl != nil && ctrl.isDoubleCtrlCArmed(app.clockNow()) {
						return leadingStatusKey{mode: 4, themeRev: tRev}
					}
					if running && th != nil && !th.Capabilities.CanSteer && hasDraft {
						return leadingStatusKey{mode: 2, themeRev: tRev}
					}
					if !running && !hasDraft && threadHasBackgroundActivity(th) {
						return leadingStatusKey{mode: 5, themeRev: tRev}
					}
					if !hideEnterHint && !running && (centerW == 0 || centerW >= 660) {
						return leadingStatusKey{mode: 3, themeRev: tRev}
					}
					return leadingStatusKey{mode: 0, themeRev: tRev}
				}, func(k leadingStatusKey) {
					m := app.msgs()
					switch k.mode {
					case 1:
						statusText := app.composerStartingStatusText(k.startHarness)
						ui.Row().
							Key("composer-starting-status").
							Role(ui.RoleStatus).
							Label(statusText).
							Style(
								style.Align(style.Center),
								style.Gap(SpaceTight),
								style.MinWidth(0),
								style.Background(style.Palette.Accent.Alpha(0.14)),
								style.Padding(SpaceHair, Space2),
								style.Radius(RadiusMD),
							).
							Children(func() {
								renderInlineSpinnerBox(
									"composer-starting-spinner",
									14,
									style.Palette.Accent,
									style.Palette.TextMuted,
									"",
									k.animate,
									k.reduceMotion,
								)
								ui.Text(statusText).Style(
									style.FontSize(11),
									style.FontWeight(style.Bold),
									style.SingleLine(true),
									style.MinWidth(0),
									style.TextColor(style.Palette.Accent),
								).TruncateMiddle()
							})
					case 2:
						ui.Text(m.QueueTrayAutoSteerHint()).
							Key("composer-auto-steer-hint").
							Style(style.FontSize(11), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.TextColor(style.Palette.TextMuted))
					case 3:
						ui.Text(m.ComposerEnterHintSend()).
							Style(style.FontSize(11), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.TextColor(style.Palette.TextMuted))
					case 4:
						spec := app.currentTheme()
						ui.Text(m.ComposerCtrlCClearHint()).
							Key("composer-ctrl-c-hint").
							Role(ui.RoleStatus).
							Style(
								style.FontSize(11),
								style.FontWeight(GeneratedMetrics().Typography.VFWeightSemibold),
								style.SingleLine(true),
								style.Ellipsis("…"),
								style.MinWidth(0),
								style.TextColor(spec.Tokens.StatusApproval),
							)
					case 5:
						spec := app.currentTheme()
						ui.Text(m.ComposerBackgroundHint()).
							Key("composer-background-hint").
							Role(ui.RoleStatus).
							Style(
								style.FontSize(11),
								style.SingleLine(true),
								style.Ellipsis("…"),
								style.MinWidth(0),
								style.TextColor(spec.Tokens.StatusBackground),
							)
					}
				})

				ui.Show(func() bool {
					app.vimRev.Get()
					app.composerRev.Get()
					inComposer := app.vim.Context() == vim.CtxComposer
					isInsert := inComposer && app.vim.Mode() == vim.ModeInsert
					return app.vimEnabled && isInsert && app.vim.IsASCIIGuardActive()
				}, func() {
					ui.Text(func() string {
						app.themeRev.Get()
						return app.msgs().ImeCapsuleGuard()
					}).Key("ime-ascii-guard-pill").
						Role(ui.RoleStatus).
						Style(
							style.FontSize(11),
							style.NoShrink(true),
							style.TextColor(style.Palette.Accent),
							style.Background(style.Palette.Accent.Alpha(0.14)),
							style.Padding(SpaceHair, Space2),
							style.Radius(RadiusSM),
						)
				})
			})

			ui.Row().Style(style.Align(style.Center), style.Gap(Space2), style.NoShrink(true)).Children(func() {
				app.renderComposerContextReadout(contextDetailExpanded)

				type composerActionKey struct {
					running       bool
					hasThread     bool
					hasDraft      bool
					starting      bool
					syncing       bool
					canCancel     bool
					canSteer      bool
					startHarness  protocol.HarnessKind
					creatingWT    bool
					wtBranch      string
					themeRev      uint64
					settingsRev   uint64
					animateLoader bool
					reduceMotion  bool
				}
				ui.DynamicOn(func() composerActionKey {
					app.composerRev.Get()
					app.timelineRev.Get()
					app.sidebarRev.Get()
					app.shellRev.Get()
					th := app.activeThread()
					sh := app.draftStartingHarness
					if sh == "" {
						sh = app.effectiveComposerHarness()
					}
					canCancel := th != nil && th.Capabilities.SupportsCancel
					canSteer := th != nil && th.Capabilities.CanSteer
					return composerActionKey{
						running:       app.isThreadRunning(th),
						hasThread:     th != nil,
						hasDraft:      strings.TrimSpace(app.composerDraft) != "" || len(app.composerAttachments) > 0,
						starting:      app.sessionCreateInFlight,
						syncing:       app.isActiveHostSyncing(),
						canCancel:     canCancel,
						canSteer:      canSteer,
						startHarness:  sh,
						creatingWT:    app.draftStartingCreatingWorktree,
						wtBranch:      app.draftStartingWorktreeBranch,
						themeRev:      app.themeRev.Get(),
						settingsRev:   app.settingsRev.Get(),
						animateLoader: app.shouldAnimateThinkingIn(c),
						reduceMotion:  c.Preferences().ReduceMotion,
					}
				}, func(k composerActionKey) {
					spec := app.currentTheme()
					t := spec.UI
					if t == nil {
						t = c.Theme()
					}
					m := app.msgs()

					if k.running && k.hasThread {
						stopEnabled := k.canCancel && !k.syncing
						stopTip := m.ComposerStop()
						switch {
						case k.syncing:
							stopTip = m.TooltipSyncingBlocked()
						case !k.canCancel:
							stopTip = m.TooltipUnsupportedCancel()
						}

						// Stopping state: when running with an empty draft, the
						// primary 28x28 monochrome circle morphs cleanly into Stop
						// (10x10 rounded-3px square inside the circle).
						if !k.hasDraft {
							stopBtn := composerPrimaryCircle(spec, "btn-stop-turn", m.ComposerStop(), stopTip, !stopEnabled, func(ink style.Color) {
								ui.Box().Key("composer-glyph-stop").Style(style.Width(10), style.Height(10), style.Radius(3), style.Background(ink), transitionComposerGlyph().attr())
							})
							stopBtn.OnClick(func() {
								if stopEnabled {
									_ = reg.Execute(vim.ActionTurnStop, nil)
								}
							})
							return
						}

						// Running with a non-empty draft: quiet secondary Stop circle beside
						// a labeled primary pill (Steer or Queue) so the user can tell
						// Steer vs Queue vs idle Send apart without hovering.
						stopBtn := composerSecondaryCircle(spec, t, "btn-stop-turn", m.ComposerStop(), stopTip, !stopEnabled, true, func(ink style.Color) {
							ui.Box().Style(style.Width(10), style.Height(10), style.Radius(3), style.Background(ink))
						})
						stopBtn.OnClick(func() {
							if stopEnabled {
								_ = reg.Execute(vim.ActionTurnStop, nil)
							}
						})

						steerKey := actionKeycap(app, vim.ActionComposerSteer)
						queueKey := actionKeycap(app, vim.ActionComposerQueue)
						queueTip := m.ComposerQueue()
						if queueKey != "" {
							queueTip = m.ComposerQueueTooltip(queueKey)
						}
						if k.syncing {
							queueTip = m.TooltipSyncingBlocked()
						}

						if k.canSteer {
							queueDisabled := k.syncing
							queueBtn := composerSecondaryPill(spec, t, "btn-queue-turn", m.ComposerQueue(), queueTip, queueDisabled)
							queueBtn.OnClick(func() {
								if !queueDisabled {
									_ = reg.Execute(vim.ActionComposerQueue, nil)
								}
							})

							steerTip := m.ComposerSteerTooltip(steerKey)
							if k.syncing {
								steerTip = m.TooltipSyncingBlocked()
							}
							steerDisabled := k.syncing
							steerBtn := composerPrimaryPill(spec, "btn-send-turn", m.ComposerSteer(), steerTip, steerDisabled, func(ink style.Color) {
								ui.Text(m.ComposerSteer()).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.TextColor(ink))
								ui.Icon(iconArrowUp).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(ink))
							})
							steerBtn.OnClick(func() {
								if !steerDisabled {
									_ = reg.Execute(vim.ActionComposerSteer, nil)
								}
							})
						} else {
							queueDisabled := k.syncing
							submitKey := actionKeycap(app, vim.ActionComposerSubmit)
							sendAfterTurnTip := m.QueueTrayAutoSteerHint()
							if submitKey != "" {
								sendAfterTurnTip = m.ComposerSendAfterTurnTooltip(submitKey)
							}
							if k.syncing {
								sendAfterTurnTip = m.TooltipSyncingBlocked()
							}
							queueBtn := composerPrimaryPill(spec, "btn-queue-turn", m.ComposerQueue(), sendAfterTurnTip, queueDisabled, func(ink style.Color) {
								ui.Text(m.ComposerQueue()).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.TextColor(ink))
								ui.Icon(iconArrowUp).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(ink))
							})
							queueBtn.OnClick(func() {
								if !queueDisabled {
									_ = reg.Execute(vim.ActionComposerSubmit, nil)
								}
							})
						}
						return
					}

					sendTip := m.ComposerSendTooltip()
					sendLabel := m.ComposerSend()
					switch {
					case k.syncing:
						sendTip = m.TooltipSyncingBlocked()
					case k.starting:
						sendTip = app.composerStartingStatusText(k.startHarness)
						sendLabel = sendTip
					}
					sendDisabled := !k.hasDraft || k.syncing || k.starting
					strokeW := GlyphStrokeWeight(!spec.Dark)
					sendBtn := composerPrimaryCircle(spec, "btn-send-turn", sendLabel, sendTip, sendDisabled, func(ink style.Color) {
						if k.starting {
							ui.Box().Key("btn-send-turn-loader").Style(style.Width(14), style.Height(14), transitionComposerGlyph().attr()).Draw(func(p *ui.Painter, r ui.Rect) {
								drawThinkingWeaveLoader(p, r, ink, ink.Alpha(0.55), strokeW, k.animateLoader, k.reduceMotion, false)
							})
							return
						}
						ui.Icon(iconArrowUp).Key("composer-glyph-send").Style(style.Width(14), style.Height(14), style.TextColor(ink), transitionComposerGlyph().attr())
					})
					sendBtn.OnClick(func() {
						if !sendDisabled {
							_ = reg.Execute(vim.ActionComposerSubmit, nil)
						}
					})
				})
			})
		})

		app.renderComposerContextDetailDrawer(contextDetailExpanded)
	})

	app.renderComposerAutocompleteOverlay(app.currentTheme(), card, nil, 0)
}

// renderComposerFooter renders the quiet single-row footer bar beneath the composer pill:
// Left: [Access + Plan] [Host › Project › Branch (Place)] [optional shared warning] | Right: [Provider · Model · Effort]
func (app *App) renderComposerFooter(_ ThemeSpec, _ *threadItem) {
	ui.Show(func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		return app.activeThread() != nil || app.activeProject() != nil
	}, func() {
		ui.Row().Key("composer-footer").
			Style(style.Width(style.Fill), style.Padding(0, Space1), style.Gap(Space1), style.Align(style.Center)).
			Children(func() {
				ui.Row().Key("composer-footer-left").
					Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(Space1)).
					Children(func() {
						app.renderAccessChipAndPopover(ThemeSpec{}, nil, false)
						app.renderWhereChipAndPopover(ThemeSpec{}, nil, 0, false, false)
					})

				ui.Row().Key("composer-footer-right").
					Style(style.NoShrink(true), style.Align(style.Center)).
					Children(func() {
						app.renderModelPickerChipAndPopover(ThemeSpec{}, nil, false, false)
					})
			})
	})
}

func (app *App) activeTimelineSearchQuery() string {
	if app.timelineSearchOpen {
		return strings.TrimSpace(ensureString(&app.timelineSearchQuery).Get())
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

func renderSearchHighlightedRich(spec ThemeSpec, text, query string, baseColor style.Color) bool {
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
				Style: style.TextColor(baseColor),
			})
		}
		if end > start {
			spans = append(spans, ui.Span{
				Text:  text[start:end],
				Style: style.Of(style.TextColor(baseColor), style.Background(spec.SearchHighlightBg), style.FontWeight(700), style.Underline(true), style.Radius(3), style.Padding(0, 2)),
			})
		}
		pos = end
	}
	if pos < len(text) {
		spans = append(spans, ui.Span{
			Text:  text[pos:],
			Style: style.TextColor(baseColor),
		})
	}
	ui.Spans(spans).Style(chatProseStyle()).Selectable()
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

func (app *App) renderAssistantSearchSnippetPill(spec ThemeSpec, msg *timelineMessage, query string) {
	pre, matched, post, ok := extractSearchMatchSnippet(msg.Content, query, 48)
	if !ok && msg.ThoughtOpen && msg.ThoughtText != "" {
		pre, matched, post, ok = extractSearchMatchSnippet(msg.ThoughtText, query, 48)
	}
	if !ok {
		return
	}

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
			Text: labelPre,
			Style: style.Of(style.TextColor(style.Palette.TextMuted),
				style.FontWeight(600)),
		})
	}
	if pre != "" {
		spans = append(spans, ui.Span{
			Text:  pre,
			Style: style.TextColor(style.Palette.TextMuted),
		})
	}
	spans = append(spans, ui.Span{
		Text:  matched,
		Style: style.Of(style.TextColor(style.Palette.Text), style.Background(spec.SearchHighlightBg), style.FontWeight(700), style.Underline(true), style.Radius(3), style.Padding(0, 2)),
	})
	if post != "" {
		spans = append(spans, ui.Span{
			Text:  post,
			Style: style.TextColor(style.Palette.TextMuted),
		})
	}
	if labelPost != "" {
		spans = append(spans, ui.Span{
			Text: labelPost,
			Style: style.Of(style.TextColor(style.Palette.TextMuted),
				style.FontWeight(600)),
		})
	}

	ui.Row().Key(fmt.Sprintf("timeline-search-hit-%d", msg.ID)).
		Role(ui.RoleStatus).
		Style(style.Padding(3, 8), style.Radius(6), style.Background(style.Palette.
			Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
			Border), style.Align(style.Center), style.MaxWidth(740)).
		Children(func() {
			ui.Spans(spans).
				Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle()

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
	if role == protocol.RoleSystem {
		return Space2
	}
	return (assistantMetaRowH - timelineFocusTickH) / 2
}

func timelineShowsTurnRail(msgCount int, scrollMaxY float32) bool {
	return msgCount >= timelineTurnRailMinMsgs && scrollMaxY > 0
}

const maxTurnRailTicks = 64

type turnRailEntry struct {
	idx      int
	threadID string
	msgID    int
	role     protocol.MessageRole
}

// sampleTurnRailEntries caps long conversations to at most maxTicks uniform
// ticks while guaranteeing the first message, the active message (if valid),
// and the last message remain represented with their exact original indices.
func sampleTurnRailEntries(items []timelineRowItem, activeIdx int, maxTicks int) []turnRailEntry {
	n := len(items)
	if n == 0 {
		return nil
	}
	if maxTicks <= 0 || n <= maxTicks {
		out := make([]turnRailEntry, n)
		for i, it := range items {
			out[i] = turnRailEntry{
				idx:      i,
				threadID: it.threadID,
				msgID:    it.msgID,
				role:     it.role,
			}
		}
		return out
	}
	if maxTicks == 1 {
		idx := 0
		if activeIdx >= 0 && activeIdx < n {
			idx = activeIdx
		}
		it := items[idx]
		return []turnRailEntry{{
			idx:      idx,
			threadID: it.threadID,
			msgID:    it.msgID,
			role:     it.role,
		}}
	}

	indices := make([]int, maxTicks)
	for slot := 0; slot < maxTicks; slot++ {
		indices[slot] = slot * (n - 1) / (maxTicks - 1)
	}
	indices[0] = 0
	indices[maxTicks-1] = n - 1

	if activeIdx > 0 && activeIdx < n-1 && maxTicks >= 3 {
		found := false
		nearestSlot := 1
		nearestDist := n
		for slot := 0; slot < maxTicks; slot++ {
			if indices[slot] == activeIdx {
				found = true
				break
			}
			if slot > 0 && slot < maxTicks-1 {
				d := indices[slot] - activeIdx
				if d < 0 {
					d = -d
				}
				if d < nearestDist {
					nearestDist = d
					nearestSlot = slot
				}
			}
		}
		if !found {
			indices[nearestSlot] = activeIdx
		}
	}

	sort.Ints(indices)
	out := make([]turnRailEntry, 0, len(indices))
	prev := -1
	for _, idx := range indices {
		if idx == prev || idx < 0 || idx >= n {
			continue
		}
		prev = idx
		it := items[idx]
		out = append(out, turnRailEntry{
			idx:      idx,
			threadID: it.threadID,
			msgID:    it.msgID,
			role:     it.role,
		})
	}
	return out
}

// renderTimelineTurnRail draws the long-conversation minimap on the right,
// next to the scrollbar track. Ticks are monochrome; only the current turn
// uses Accent.
func (app *App) renderTimelineTurnRail(_ ThemeSpec, listItems *ui.Memo[[]timelineRowItem]) {
	idle := style.Palette.TextMuted.Alpha(0.38)

	railMetrics := func(n int) (railGap, baseTickH, asstTickH, curTickH float32) {
		switch {
		case n > 60:
			return 1, 2, 3, 6
		case n > 24:
			return SpaceHair, 3, 5, 8
		default:
			return Space1, 6, 9, 14
		}
	}

	ui.Column().Key("timeline-turn-rail").
		Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Right(6),
			style.Bottom(0),
			style.Width(12),
			style.NoShrink(true),
			style.Height(style.Fill),
			style.Overflow(style.Clip),
			style.Padding(Space4, SpaceHair, Space4, 0),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Gap(func() float32 {
				gap, _, _, _ := railMetrics(logicalTimelineRowCount(listItems.Get()))
				return gap
			}),
		).
		Children(func() {
			ui.For(func() []turnRailEntry {
				ensureInt(&app.focusedMsgIdxSig).Get()
				app.timelineRev.Get()
				logicalItems := logicalTimelineRowItems(listItems.Get())
				activeMsgIdx := app.focusedMsgIdx
				if activeMsgIdx < 0 || activeMsgIdx >= len(logicalItems) {
					activeMsgIdx = len(logicalItems) - 1
				}
				return sampleTurnRailEntries(logicalItems, activeMsgIdx, maxTurnRailTicks)
			}, func(e turnRailEntry) timelineRowKey {
				return timelineRowKey{threadID: e.threadID, msgID: e.msgID}
			}, func(e turnRailEntry) {
				i := e.idx
				lblFn := func() string {
					app.themeRev.Get()
					total := logicalTimelineRowCount(listItems.Get())
					return app.msgs().TimelineTurnRailLabel(i+1, total)
				}
				tick := ui.Box().Key(fmt.Sprintf("turn-rail-tick-%d", i)).
					Role(ui.RoleButton).
					Label(lblFn).
					Tooltip(lblFn).
					Focusable().
					TabStop(false).
					Style(
						style.Radius(RadiusPill),
						style.Cursor(style.CursorPointer),
						style.Dynamic(func() style.Attr {
							ensureInt(&app.focusedMsgIdxSig).Get()
							app.timelineRev.Get()
							total := logicalTimelineRowCount(listItems.Get())
							_, baseTickH, asstTickH, curTickH := railMetrics(total)
							activeMsgIdx := app.focusedMsgIdx
							if activeMsgIdx < 0 || activeMsgIdx >= total {
								activeMsgIdx = total - 1
							}
							isCurrent := i == activeMsgIdx
							tickW := float32(2)
							tickH := baseTickH
							tickCol := idle
							if e.role == protocol.RoleAssistant {
								tickH = asstTickH
							}
							if isCurrent {
								tickW = 3
								tickH = curTickH
								tickCol = style.Palette.Accent
							}
							return style.Of(
								style.Width(tickW),
								style.Height(tickH),
								style.Background(tickCol),
							)
						}),
					)
				tick.OnClick(func() {
					items := listItems.Peek()
					total := logicalTimelineRowCount(items)
					app.setFocusedMsgIdx(i)
					app.syncFocusToViewport = false
					app.timelinePinToLatest = false
					app.timelineProgrammaticScroll = true
					if i >= total-1 {
						app.timelineScrollDetached = false
						app.timelineList.ScrollToEnd()
					} else {
						targetRow := timelineMsgToFirstRowIdx(items, i)
						app.timelineScrollDetached = true
						app.timelineList.HoldPlace()
						app.timelineList.ScrollIntoView(targetRow)
					}
					if !app.vimEnabled {
						app.blurWorkspaceRootFocus(vim.CtxTimeline)
					} else {
						app.returnToNormalFocus(vim.CtxTimeline)
					}
				})
			})
		})
}
