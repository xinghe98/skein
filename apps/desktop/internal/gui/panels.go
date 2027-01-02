package gui

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) clockNow() time.Time {
	app.uiCtxMu.Lock()
	c := app.uiCtx
	app.uiCtxMu.Unlock()
	if c != nil {
		if now := c.Now(); !now.IsZero() {
			return now
		}
	}
	if !app.lastFrameNow.IsZero() {
		return app.lastFrameNow
	}
	return time.Now()
}

func (app *App) renderRightPanel(_ ThemeSpec) {
	c := ui.Current()
	reg := app.vim.Registry()

	col := ui.Column().Key("right-panel").
		Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.shellRev.Get()
				app.themeRev.Get()
				app.vimRev.Get()
				spec := app.currentTheme()
				tb := computeTitleBarClearance(c.TitleBar().Get())
				diffFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxDiff
				if app.usesInsetCardChrome(tb) {
					return insetPaneCardAttr(spec, tb, spec.Tokens.CardBg, diffFocused)
				}
				// Zeron canvas rule: the inspector is a content pane, so it
				// shares the primary canvas (pure white in light themes) and is
				// separated from the timeline only by its left hairline.
				panelBg := spec.SidebarBg
				if spec.UI != nil && spec.UI.Background.A > 0 {
					panelBg = spec.UI.Background
				}
				return s.Of(
					s.Background(panelBg),
					s.Radius(0),
					s.BorderWidth(0, 0, 0, 1),
					s.BorderColor(paneFocusBorderColor(spec, diffFocused)),
				)
			}),
		)
	col = animatePanelSlideEnter(app.hasRenderedFrame, col, 10, 0)

	col.Children(func() {
		// Tab Header: [Diff] [Files(N)] [Plan] ... [✕]
		ui.Row().Key("right-panel-header").
			Style(
				s.Width(s.Fill),
				s.Gap(SpaceTight),
				s.Align(s.Center),
				s.Dynamic(func() s.Attr {
					app.shellRev.Get()
					app.themeRev.Get()
					app.vimRev.Get()
					spec := app.currentTheme()
					tb := computeTitleBarClearance(c.TitleBar().Get())
					shellPad := app.shellOuterInsets(tb)
					diffFocused := app.vimEnabled && app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxDiff
					tabBorderW, tabBorderCol := paneFocusHeaderBorder(spec, diffFocused && !app.usesInsetCardChrome(tb))
					padRight := titleBarEdgePad(SpaceSnug, tb.Right, shellPad.Right)
					return s.Of(
						s.Height(tb.Height),
						s.Padding(0, padRight, 0, SpaceSnug),
						s.BorderColor(tabBorderCol),
						s.BorderWidth(0, 0, tabBorderW, 0),
					)
				}),
			).DragWindow().
			Children(func() {
				ui.Row().Key("right-panel-tablist").Role(ui.RoleTabList).Style(s.Gap(Space1), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.DynamicOn(func() string {
						app.shellRev.Get()
						app.sidebarRev.Get()
						app.diffRev.Get()
						app.officeRev.Get()
						tabs := app.rightPanelTabsForActiveWorkspace()
						var b strings.Builder
						for _, t := range tabs {
							fmt.Fprintf(&b, "%d,", t)
						}
						return b.String()
					}, func(_ string) {
						for _, tabID := range app.rightPanelTabsForActiveWorkspace() {
							switch tabID {
							case rightTabDiff:
								app.renderTabButton(rightTabDiff, func() string {
									app.shellRev.Get()
									return app.msgs().RightTabDiff()
								})
							case rightTabFiles:
								app.renderTabButton(rightTabFiles, func() string {
									app.shellRev.Get()
									app.diffRev.Get()
									return app.msgs().RightTabFiles(len(app.diffFiles))
								})
							case rightTabArtifacts:
								app.renderTabButton(rightTabArtifacts, func() string {
									app.shellRev.Get()
									return app.msgs().RightTabArtifacts()
								})
							case rightTabOutline:
								app.renderTabButton(rightTabOutline, func() string {
									app.shellRev.Get()
									return app.msgs().RightTabOutline()
								})
							case rightTabPlan:
								app.renderTabButton(rightTabPlan, func() string {
									app.shellRev.Get()
									return app.msgs().RightTabPlan()
								})
							}
						}
					})
				})
				ui.Spacer()
				ui.Button("✕").Key("btn-close-right").
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().RightClose()
					}).
					KeepFocus().Style(s.Padding(3, Space2), s.NoShrink(true)).
					OnClick(func() {
						_ = reg.Execute(vim.ActionToggleRightPanel, nil)
					})
			})

		ui.Box().Key("right-panel-body").Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() int {
				app.diffRev.Get()
				app.planRev.Get()
				app.officeRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				tab := app.rightTab
				if !app.activeProjectIsGit() && (tab == rightTabDiff || tab == rightTabFiles) {
					tab = rightTabArtifacts
				}
				return tab
			}, func(tab int) {
				switch tab {
				case rightTabFiles:
					ui.Box().Key("right-tab-body-files").
						Style(s.Width(s.Fill), s.Height(s.Fill), transitionViewCrossfade().attr()).
						Children(func() {
							app.renderFilesTab()
						})
				case rightTabArtifacts:
					ui.Box().Key("right-tab-body-artifacts").
						Style(s.Width(s.Fill), s.Height(s.Fill), transitionViewCrossfade().attr()).
						Children(func() {
							app.renderArtifactsTab()
						})
				case rightTabOutline:
					ui.Box().Key("right-tab-body-outline").
						Style(s.Width(s.Fill), s.Height(s.Fill), transitionViewCrossfade().attr()).
						Children(func() {
							app.renderOutlineTab()
						})
				case rightTabPlan:
					ui.Box().Key("right-tab-body-plan").
						Style(s.Width(s.Fill), s.Height(s.Fill), transitionViewCrossfade().attr()).
						Children(func() {
							app.renderPlanTab()
						})
				default:
					ui.Box().Key("right-tab-body-diff").
						Style(s.Width(s.Fill), s.Height(s.Fill), transitionViewCrossfade().attr()).
						Children(func() {
							app.renderDiffTab()
						})
				}
			})
		})
	})
}

func (app *App) rightPanelTabsForActiveWorkspace() []int {
	if !app.activeProjectIsGit() {
		return []int{rightTabArtifacts, rightTabOutline, rightTabPlan}
	}
	return []int{rightTabDiff, rightTabFiles, rightTabPlan, rightTabArtifacts, rightTabOutline}
}

type rightTabMatchKey struct{}

func (app *App) renderTabButton(idx int, labelFn func() string) {
	selectedFn := func() bool {
		app.diffRev.Get()
		app.planRev.Get()
		app.officeRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		tab := app.rightTab
		if !app.activeProjectIsGit() && (tab == rightTabDiff || tab == rightTabFiles) {
			tab = rightTabArtifacts
		}
		return tab == idx
	}
	btn := ui.ButtonBase().Key(fmt.Sprintf("right-tab-%d", idx)).
		Role(ui.RoleTab).
		Checked(selectedFn).
		Label(labelFn).
		KeepFocus().
		Style(
			s.Align(s.Center),
			s.Justify(s.Center),
			s.NoShrink(true),
			s.Padding(4, 7),
			s.Radius(RadiusMD),
			s.BorderWidth(1),
			s.Cursor(s.CursorPointer),
			s.Background(s.Palette.Surface),
			s.BorderColor(s.Palette.Border),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			s.When(selectedFn,
				s.Background(s.Palette.SurfaceHover),
				s.ZIndex(1),
			),
			transitionInteractiveColors().attr(),
		)
	btn.Children(func() {
		ui.Show(selectedFn, func() {
			ui.Box().Key(fmt.Sprintf("right-tab-ind-%d", idx)).
				AccessHidden(true).
				Style(
					s.Position(s.Absolute),
					s.Left(SpaceTight),
					s.Right(SpaceTight),
					s.Bottom(0),
					s.Height(2),
					s.Radius(1),
					s.Background(s.Palette.Accent),
					transitionMatchIndicator(rightTabMatchKey{}).attr(),
				)
		})
		ui.Text(labelFn).Style(
			s.FontSize(12),
			s.FontWeight(s.Medium),
			s.SingleLine(true),
			s.TextColor(s.Palette.TextMuted),
			s.When(selectedFn, s.TextColor(s.Palette.Text)),
		)
	})
	btn.OnClick(func() {
		if app.rightTab == rightTabPlan && idx != rightTabPlan {
			app.planInputWasFocused = false
			if app.vim.Mode() == vim.ModeInsert && app.vim.Context() == vim.CtxOverlay {
				app.returnToNormalFocus(vim.CtxDiff)
			}
		}
		app.rightTab = idx
		if idx == rightTabDiff {
			app.ensureActiveDiffPatchParsed()
		} else if idx == rightTabArtifacts {
			app.ensureArtifactsLoaded(false)
		}
		app.notifyDiff()
		app.notifyPlan()
		app.notifyOffice()
	})
}

func (app *App) stepRightTab(delta int) {
	app.rightPanelOpen = true
	tabs := app.rightPanelTabsForActiveWorkspace()
	if len(tabs) == 0 {
		tabs = []int{rightTabDiff, rightTabFiles, rightTabArtifacts, rightTabOutline, rightTabPlan}
	}
	cur := 0
	for i, t := range tabs {
		if t == app.rightTab {
			cur = i
			break
		}
	}
	next := (cur + delta) % len(tabs)
	if next < 0 {
		next += len(tabs)
	}
	app.rightTab = tabs[next]
	if app.rightTab == rightTabDiff {
		app.ensureActiveDiffPatchParsed()
	} else if app.rightTab == rightTabArtifacts {
		app.ensureArtifactsLoaded(false)
	}
	app.notifyShell()
	app.notifyDiff()
	app.notifyPlan()
	app.notifyOffice()
}

func (app *App) setRightTab(tab int) {
	app.rightPanelOpen = true
	if tab < rightTabDiff {
		tab = rightTabDiff
	} else if tab > rightTabOutline {
		tab = rightTabOutline
	}
	if !app.activeProjectIsGit() && (tab == rightTabDiff || tab == rightTabFiles) {
		tab = rightTabArtifacts
	}
	app.rightTab = tab
	if tab == rightTabDiff {
		app.ensureActiveDiffPatchParsed()
	} else if tab == rightTabArtifacts {
		app.ensureArtifactsLoaded(false)
	}
	app.notifyShell()
	app.notifyDiff()
	app.notifyPlan()
	app.notifyOffice()
}

func (app *App) currentDiffHunkIndex() int {
	if app.diffState == nil {
		return 0
	}
	hunks := app.diffState.Hunks()
	if len(hunks) == 0 {
		return 0
	}
	if app.activeHunkIdx < 0 {
		return 0
	}
	if app.activeHunkIdx >= len(hunks) {
		return len(hunks) - 1
	}
	return app.activeHunkIdx
}

func (app *App) stepDiffHunk(delta int) {
	if !app.activeProjectIsGit() {
		return
	}
	app.rightPanelOpen = true
	app.rightTab = rightTabDiff
	app.ensureActiveDiffPatchParsed()
	if app.diffState == nil {
		app.notifyShell()
		app.notifyDiff()
		return
	}
	hunks := app.diffState.Hunks()
	if len(hunks) == 0 {
		app.activeHunkIdx = 0
		app.notifyShell()
		app.notifyDiff()
		return
	}
	cur := app.currentDiffHunkIndex()
	app.activeHunkIdx = max(0, min(cur+delta, len(hunks)-1))
	app.diffState.GoToHunk(app.activeHunkIdx)
	app.notifyShell()
	app.notifyDiff()
}

func (app *App) renderDiffTab() {
	ui.Watch(func() bool {
		app.diffRev.Get()
		app.shellRev.Get()
		return app.rightPanelOpen && app.rightTab == rightTabDiff && !app.diffPatchParsed
	}, func(needsParse, _ bool) {
		if needsParse {
			app.ensureActiveDiffPatchParsed()
		}
	})
	ui.Show(func() bool {
		app.diffRev.Get()
		return len(app.diffFiles) == 0
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20, Space4), s.Gap(Space3)).Children(func() {
			renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp)
			ui.Text(func() string {
				app.shellRev.Get()
				return app.msgs().DiffEmptyHint()
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// Active file bar (basename-first for deep/CJK paths) + Hunk Keep/Revert & Inline Note actions
			activeDiffFile := func() (protocol.DiffFileStat, bool) {
				if app.activeFileIdx < 0 || app.activeFileIdx >= len(app.diffFiles) {
					return protocol.DiffFileStat{}, false
				}
				return app.diffFiles[app.activeFileIdx], true
			}
			hasHunksFn := func() bool {
				app.diffRev.Get()
				return app.diffState != nil && len(app.diffState.Hunks()) > 0
			}
			ui.Show(func() bool {
				app.diffRev.Get()
				_, ok := activeDiffFile()
				return ok
			}, func() {
				ui.Column().
					Style(
						s.Width(s.Fill),
						s.Padding(6, 12),
						s.Gap(6),
						s.Background(s.Palette.Surface),
						s.BorderColor(s.Palette.Border),
						s.BorderWidth(0, 0, 1, 0),
					).
					Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(func() string {
								app.diffRev.Get()
								if f, ok := activeDiffFile(); ok {
									return f.Status
								}
								return ""
							}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
							ui.Text(func() string {
								app.diffRev.Get()
								if f, ok := activeDiffFile(); ok {
									return path.Base(f.Path)
								}
								return ""
							}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true))
							ui.Show(func() bool {
								app.diffRev.Get()
								f, ok := activeDiffFile()
								if !ok {
									return false
								}
								dir := path.Dir(f.Path)
								return dir != "." && dir != ""
							}, func() {
								ui.Text(func() string {
									app.diffRev.Get()
									if f, ok := activeDiffFile(); ok {
										return path.Dir(f.Path)
									}
									return ""
								}).
									Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1)).
									TruncateMiddle()
							}, func() {
								ui.Spacer()
							})
							ui.Text(func() string {
								app.diffRev.Get()
								if f, ok := activeDiffFile(); ok {
									return fmt.Sprintf("+%d", f.Additions)
								}
								return "+0"
							}).Style(s.FontSize(11), s.TextColor(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeAddition
							}))
							ui.Text(func() string {
								app.diffRev.Get()
								if f, ok := activeDiffFile(); ok {
									return fmt.Sprintf("-%d", f.Deletions)
								}
								return "-0"
							}).Style(s.FontSize(11), s.TextColor(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeDeletion
							}))
						})
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Show(hasHunksFn, func() {
								ui.Text(func() string {
									app.diffRev.Get()
									app.shellRev.Get()
									n := 0
									if app.diffState != nil {
										n = len(app.diffState.Hunks())
									}
									if n <= 0 {
										return ""
									}
									curPos := min(max(1, app.activeHunkIdx+1), n)
									return app.msgs().DiffHunkPosition(curPos, n)
								}).Key("diff-hunk-pos").
									Style(
										s.FontSize(11),
										s.FontWeight(s.Bold),
										s.TextColor(s.Palette.Accent),
										s.Background(s.Palette.Accent.Alpha(0.14)),
										s.Padding(2, 7),
										s.Radius(4),
									).
									ContentTransition(contentTransitionNumeric())
								ui.Button("‹").Key("btn-diff-hunk-prev").
									Label(func() string {
										app.shellRev.Get()
										return app.msgs().DiffHunkPrevLabel()
									}).
									KeepFocus().Style(s.Padding(2, 6)).
									OnClick(func() {
										app.stepDiffHunk(-1)
									})
								ui.Button("›").Key("btn-diff-hunk-next").
									Label(func() string {
										app.shellRev.Get()
										return app.msgs().DiffHunkNextLabel()
									}).
									KeepFocus().Style(s.Padding(2, 6)).
									OnClick(func() {
										app.stepDiffHunk(1)
									})
							})
							ui.Button(func() string {
								app.shellRev.Get()
								return app.msgs().DiffKeepHunk()
							}).Key("btn-diff-keep").
								KeepFocus().
								Disabled(func() bool { return !hasHunksFn() }).
								Style(s.Padding(2, 8)).
								OnClick(func() {
									if app.diffState != nil && len(app.diffState.Hunks()) > 0 {
										_ = app.vim.Registry().Execute(vim.ActionDiffApplyHunk, nil)
									}
								})
							ui.Button(func() string {
								app.shellRev.Get()
								return app.msgs().DiffRevertHunk()
							}).Key("btn-diff-revert").
								KeepFocus().
								Disabled(func() bool { return !hasHunksFn() }).
								Style(s.Padding(2, 8)).
								OnClick(func() {
									if app.diffState != nil && len(app.diffState.Hunks()) > 0 {
										_ = app.vim.Registry().Execute(vim.ActionDiffRevertHunk, nil)
									}
								})
							ui.Button(func() string {
								app.shellRev.Get()
								return "+ " + app.msgs().DiffAddAnnotation()
							}).Key("btn-add-diff-note").
								KeepFocus().Style(s.Padding(SpaceHair, Space2)).
								OnClick(func() {
									_ = app.vim.Registry().Execute(vim.ActionDiffAddNote, nil)
								})
							ui.Show(func() bool {
								app.diffRev.Get()
								return len(app.diffNotes) > 0
							}, func() {
								ui.PrimaryButton(func() string {
									app.diffRev.Get()
									app.shellRev.Get()
									m := app.msgs()
									if app.sendingNotes {
										return m.DiffSendingNotes()
									}
									return m.DiffSendAllNotes(len(app.diffNotes))
								}).Key("btn-send-all-notes").
									KeepFocus().
									Disabled(func() bool {
										app.diffRev.Get()
										return app.sendingNotes
									}).
									Style(s.Padding(SpaceHair, Space2)).
									OnClick(func() {
										if !app.sendingNotes {
											_ = app.vim.Registry().Execute(vim.ActionDiffSendAllNotes, nil)
										}
									})
							})
							ui.Spacer()
							app.renderDiffOrderToggleBtn()
						})
					})
			})

			editor.DiffView(app.diffState).Key("diff-viewer").Style(s.Grow(1), s.Width(s.Fill))
		})
	})
}

func (app *App) renderDiffNoteCard(noteID int) {
	findNote := func() *diffNote {
		for i := range app.diffNotes {
			if app.diffNotes[i].ID == noteID {
				return &app.diffNotes[i]
			}
		}
		return nil
	}
	note := findNote()
	if note == nil {
		return
	}
	noteLine := note.Line
	noteSig := app.diffNoteDraft(noteID, note.Text)

	ui.Column().Key(fmt.Sprintf("diff-note-%d", noteID)).
		Style(
			s.Width(s.Fill),
			s.Padding(6, 12),
			s.Gap(6),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Accent.Alpha(0.5)),
			s.Radius(8),
			transitionInlineTray().attr(),
		).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					app.shellRev.Get()
					return "💬 " + app.msgs().DiffAnnotationTitle(noteLine+1)
				}).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.Grow(1))
				ui.PrimaryButton(func() string {
					app.shellRev.Get()
					return app.msgs().DiffAnnotationSend()
				}).Key(fmt.Sprintf("send-note-%d", noteID)).
					KeepFocus().
					Disabled(func() bool {
						app.diffRev.Get()
						return app.sendingNotes
					}).
					Style(s.Padding(2, 8)).
					OnClick(func() {
						if !app.sendingNotes {
							if n := findNote(); n != nil {
								n.Text = noteSig.Peek()
								app.sendAnnotationToAgent(*n)
							}
							app.returnToNormalFocus(vim.CtxDiff)
						}
					})
				ui.Button(func() string {
					app.shellRev.Get()
					return app.msgs().DiffAnnotationRemove()
				}).Key(fmt.Sprintf("del-note-%d", noteID)).
					KeepFocus().Style(s.Padding(2, 8)).
					OnClick(func() {
						app.removeInlineNote(noteID)
						app.returnToNormalFocus(vim.CtxDiff)
					})
			})
			var h ui.Element
			noteInput := ui.TextAreaBase(noteSig).
				Lines(2, 5).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						app.returnToNormalFocus(vim.CtxDiff)
						return true
					}
					if k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 {
						return false
					}
					if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods&ui.Cmd != 0) {
						noteSig.Set(k.Text())
						if n := findNote(); n != nil {
							n.Text = k.Text()
							app.sendAnnotationToAgent(*n)
						}
						app.returnToNormalFocus(vim.CtxDiff)
						return true
					}
					return false
				}).Key(fmt.Sprintf("note-input-%d", noteID)).
				Ref(&h).
				Label(func() string {
					app.shellRev.Get()
					return app.msgs().DiffAnnotationTitle(noteLine + 1)
				}).
				Style(
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Background(s.Palette.Background),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Focused(s.BorderColor(s.Palette.Accent)),
					s.Radius(6),
				)

			app.noteHandles[noteID] = h
			if app.pendingFocusNoteID == noteID {
				app.pendingFocusNoteID = 0
				noteInput.AutoFocus()
			}
			noteInput.OnPressInside(func() {
				app.vim.SetMode(vim.ModeDiffNote)
				app.vim.SetContext(vim.CtxDiff)
				app.notifyVim()
			})
			noteInput.OnFocus(func(focused bool) {
				if focused && !app.noteWasFocused[noteID] {
					app.vim.SetMode(vim.ModeDiffNote)
					app.vim.SetContext(vim.CtxDiff)
					app.notifyVim()
				}
				app.noteWasFocused[noteID] = focused
			})
			noteInput.OnChange(func() {
				if n := findNote(); n != nil {
					n.Text = noteSig.Peek()
				}
				app.syncDiffAnnotations()
				app.notifyDiff()
			})
		})
}

func (app *App) sendAnnotationToAgent(n diffNote) {
	if app.sendingNotes {
		return
	}
	th := app.activeThread()
	if th == nil {
		return
	}
	filePath := "file"
	if n.FileIdx < len(app.diffFiles) {
		filePath = app.diffFiles[n.FileIdx].Path
	}
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.showToastError(app.msgs().RemoteHostDisconnectedErr())
			return
		}
		sideStr := "new"
		if n.Side == editor.DiffOld {
			sideStr = "old"
		}
		ann := protocol.InlineAnnotation{
			ID:        fmt.Sprintf("note-%d", n.ID),
			FilePath:  filePath,
			Side:      sideStr,
			Line:      n.Line + 1,
			Comment:   n.Text,
			CreatedAt: time.Now().UTC(),
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		noteID := n.ID
		app.sendingNotes = true
		app.scrollTimelineToLatestOnSend()
		app.notifyDiff()
		app.notifyTimeline()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			err := app.pool.SubmitAnnotations(ctx, hostID, protocol.SubmitAnnotationsParams{
				SessionID:   sessID,
				Prompt:      n.Text,
				Annotations: []protocol.InlineAnnotation{ann},
			})
			app.poolMu.Lock()
			if err == nil {
				app.pendingRemovedNoteIDs = append(app.pendingRemovedNoteIDs, noteID)
			}
			app.pendingSendingNotesDone = true
			app.poolMu.Unlock()
			if err != nil {
				app.enqueueActionError(err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}
	app.nextMsgID++
	th.Messages = append(th.Messages, &timelineMessage{
		ID:          app.nextMsgID,
		Role:        protocol.RoleUser,
		Attachments: []string{fmt.Sprintf("@%s:L%d", filePath, n.Line+1)},
		Content:     n.Text,
		Done:        true,
	})
	app.scrollTimelineToLatestOnSend()
	app.removeInlineNote(n.ID)
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyDiff()
}

func (app *App) removeInlineNote(noteID int) {
	kept := app.diffNotes[:0]
	for _, n := range app.diffNotes {
		if n.ID != noteID {
			kept = append(kept, n)
		}
	}
	app.diffNotes = kept
	delete(app.diffNoteDrafts, noteID)
	delete(app.noteHandles, noteID)
	delete(app.noteWasFocused, noteID)
	app.syncDiffAnnotations()
	app.notifyDiff()
}

func (app *App) renderDiffOrderToggleBtn() {
	reg := app.vim.Registry()
	btn := ui.Button(func() string {
		app.diffRev.Get()
		app.shellRev.Get()
		m := app.msgs()
		if app.diffOrderMode == DiffOrderAlpha {
			return m.DiffOrderAlpha()
		}
		return m.DiffOrderSmart()
	}).Key("btn-diff-sort-mode").
		KeepFocus().
		Style(
			s.Padding(SpaceHair, Space2),
			s.Radius(RadiusMD),
			s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return s.Of(
					s.Background(spec.Tokens.TrayBg),
					s.BorderColor(spec.Tokens.HairlineBorder),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfaceHover)),
				)
			}),
		)
	btn.OnClick(func() {
		_ = reg.Execute(vim.ActionDiffToggleOrder, nil)
	})
}

func (app *App) renderFilesTab() {
	ui.Show(func() bool {
		app.diffRev.Get()
		return len(app.diffFiles) == 0
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20, Space4), s.Gap(Space3)).Children(func() {
			renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp)
			ui.Text(func() string {
				app.shellRev.Get()
				return app.msgs().DiffEmptyHint()
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// Files header bar with Smart / A–Z ordering toggle (mounted persistently outside ScrollView)
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, Space3),
					s.Gap(Space2),
					s.Align(s.Center),
					s.Background(s.Palette.Surface),
					s.BorderColor(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
					s.BorderWidth(0, 0, 1, 0),
				).
				Children(func() {
					ui.Text(func() string {
						app.shellRev.Get()
						return app.msgs().SettingsRowDiffOrder()
					}).
						Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					app.renderDiffOrderToggleBtn()
				})

			type filesTabListKey struct {
				diffFilesRev  uint64
				diffCount     int
				firstPath     string
				lastPath      string
				activeFileIdx int
				orderMode     string
				wsKind        protocol.WorkspaceKind
				themeRev      uint64
				locale        string
			}
			ui.ScrollView().Key("right-files-scroll").TrackScroll(app.filesListScroll).Style(s.Grow(1), s.Width(s.Fill), s.Padding(SpaceSnug, Space3)).Children(func() {
				ui.DynamicOn(func() filesTabListKey {
					app.diffRev.Get()
					themeRev := app.themeRev.Get()
					var firstPath, lastPath string
					if n := len(app.diffFiles); n > 0 {
						firstPath = app.diffFiles[0].Path
						lastPath = app.diffFiles[n-1].Path
					}
					return filesTabListKey{
						diffFilesRev:  app.diffFilesRev,
						diffCount:     len(app.diffFiles),
						firstPath:     firstPath,
						lastPath:      lastPath,
						activeFileIdx: app.activeFileIdx,
						orderMode:     app.diffOrderMode,
						wsKind:        app.activeWorkspaceKind(),
						themeRev:      themeRev,
						locale:        app.effectiveLocale(),
					}
				}, func(_ filesTabListKey) {
					spec := app.currentTheme()
					m := app.msgs()
					ordered := app.orderedDiffFiles()
					if app.diffOrderMode == DiffOrderAlpha {
						ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceTight)).Children(func() {
							for _, item := range ordered {
								app.renderOrderedDiffFileRow(spec, item, true)
							}
						})
						return
					}

					var core, supporting, muted []OrderedDiffFile
					for _, item := range ordered {
						switch item.Importance {
						case DiffImportanceCore:
							core = append(core, item)
						case DiffImportanceSupporting:
							supporting = append(supporting, item)
						default:
							muted = append(muted, item)
						}
					}

					ui.Column().Style(s.Width(s.Fill), s.Gap(Space3)).Children(func() {
						if len(core) > 0 {
							app.renderDiffFileTierGroup(spec, "core", m.DiffTierCore(), s.Palette.Text, core)
						}
						if len(supporting) > 0 {
							app.renderDiffFileTierGroup(spec, "supporting", m.DiffTierSupporting(), s.Palette.TextMuted, supporting)
						}
						if len(muted) > 0 {
							app.renderDiffFileTierGroup(spec, "muted", m.DiffTierMuted(), spec.Tokens.MutedFileText, muted)
						}
					})
				})
			})
		})
	})
}

func (app *App) renderDiffFileTierGroup(
	spec ThemeSpec,
	tierID string,
	heading string,
	headingCol s.Color,
	items []OrderedDiffFile,
) {
	ui.Column().Key("diff-tier-"+tierID).Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
		ui.Text(heading).
			Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(headingCol), s.Padding(SpaceHair, Space1))
		for _, item := range items {
			app.renderOrderedDiffFileRow(spec, item, false)
		}
	})
}

func (app *App) renderOrderedDiffFileRow(spec ThemeSpec, item OrderedDiffFile, showTierTag bool) {
	m := app.msgs()
	i := item.OriginalIdx
	f := item.Stat
	base := path.Base(f.Path)
	dir := path.Dir(f.Path)
	isMuted := item.Importance == DiffImportanceMuted

	nameCol := s.Palette.Text
	if isMuted {
		nameCol = spec.Tokens.MutedFileText
	}
	dirCol := s.Palette.TextMuted
	if isMuted {
		dirCol = spec.Tokens.MutedFileText
	}

	selected := i == app.activeFileIdx
	rowStateStyle := s.Of(
		s.Hover(s.Background(spec.Tokens.TrayBg)),
		s.Pressed(s.Background(spec.Tokens.TrayBg)),
	)
	if selected {
		rowStateStyle = s.Of(s.Background(s.Palette.SurfaceHover), s.BorderColor(spec.Tokens.HairlineBorder))
	}

	row := ui.Row().Key(fmt.Sprintf("diff-file-%d", i)).
		Role(ui.RoleButton).
		Checked(selected).
		Label(f.Path).
		KeepFocus().
		TabStop(false).
		Style(
			s.Width(s.Fill),
			s.Padding(Space2, SpaceSnug),
			s.Gap(Space2),
			s.BorderWidth(1),
			s.BorderColor(s.Transparent),
			s.Radius(NestedRadius(RadiusCard, Space2)),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			rowStateStyle,
		)

	row.OnClick(func() {
		app.activeHunkIdx = 0
		app.selectDiffFile(i)
		app.rightTab = rightTabDiff
		app.returnToNormalFocus(vim.CtxDiff)
		app.notifyDiff()
		app.notifyPlan()
	})
	row.Children(func() {
		statusCol := s.Palette.Accent
		if isMuted {
			statusCol = spec.Tokens.MutedFileText
		}
		ui.Text(f.Status).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(statusCol))
		type diffFileFlashKey struct {
			flashQuery string
			themeRev   uint64
		}
		ui.DynamicOn(func() diffFileFlashKey {
			app.overlayRev.Get()
			app.vimRev.Get()
			fq := ""
			if app.isFlashActive() && app.flashRuntime != nil {
				fq = app.flashRuntime.Query()
			}
			return diffFileFlashKey{
				flashQuery: fq,
				themeRev:   app.themeRev.Get(),
			}
		}, func(fk diffFileFlashKey) {
			curSpec := app.currentTheme()
			if fk.flashQuery != "" {
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					app.renderFlashTextLine(curSpec, fmt.Sprintf("file:%d", i), f.Path, 12, nameCol, false)
				})
				return
			}
			ui.Text(base).Style(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(nameCol))
			if dir != "." && dir != "" {
				ui.Text(dir).
					Style(s.FontSize(11), s.TextColor(dirCol), s.SingleLine(true), s.Grow(1)).
					TruncateMiddle()
			} else {
				ui.Spacer()
			}
		})
		if showTierTag && item.Importance != DiffImportanceCore {
			tag := m.DiffTierSupporting()
			if isMuted {
				tag = m.DiffTierMuted()
			}
			ui.Text(tag).
				Style(s.FontSize(10), s.SingleLine(true), s.TextColor(spec.Tokens.MutedFileText), s.Background(spec.Tokens.TrayBg), s.Padding(1, 5), s.Radius(RadiusSM))
		}
		ui.Textf("+%d", f.Additions).Style(s.FontSize(12), s.TextColor(spec.BadgeAddition))
		ui.Textf("-%d", f.Deletions).Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
	})
}

func nextPlanStepStatus(cur string) string {
	switch cur {
	case "pending":
		return "in_progress"
	case "in_progress":
		return "done"
	case "done":
		return "skipped"
	default:
		return "pending"
	}
}

func (app *App) appendPlanStepFromDraft() {
	title := strings.TrimSpace(ensureString(&app.planNewStepDraft).Peek())
	if title == "" {
		return
	}
	app.planSteps = append(app.planSteps, protocol.PlanStep{
		ID:     fmt.Sprintf("step-%d", len(app.planSteps)+1),
		Title:  title,
		Status: "pending",
	})
	ensureString(&app.planNewStepDraft).Set("")
	app.planDirty = true
	app.notifyPlan()
}

func localizedPlanStatus(m locales.Messages, status string) string {
	switch status {
	case "in_progress":
		return m.PlanStatusInProgress()
	case "done":
		return m.PlanStatusDone()
	case "skipped":
		return m.PlanStatusSkipped()
	case "failed":
		return m.PlanStatusFailed()
	default:
		return m.PlanStatusPending()
	}
}

func (app *App) renderPlanTab() {
	reg := app.vim.Registry()

	anyPlanInputFocused := func() bool {
		if app.planNewStepHandle.Valid() && app.planNewStepHandle.Focused() {
			return true
		}
		for _, h := range app.planStepHandles {
			if h.Valid() && h.Focused() {
				return true
			}
		}
		return false
	}

	onPlanInputFocus := func(focused bool) {
		if focused {
			app.planInputWasFocused = true
			if app.vim.Mode() != vim.ModeInsert {
				app.vim.SetMode(vim.ModeInsert)
				app.vim.SetContext(vim.CtxOverlay)
				app.notifyVim()
			}
			return
		}
		if app.planInputWasFocused && !anyPlanInputFocused() {
			app.planInputWasFocused = false
			if app.vim.Mode() == vim.ModeInsert && app.vim.Context() == vim.CtxOverlay {
				app.returnToNormalFocus(vim.CtxDiff)
			}
		}
	}

	activePlanSavingFn := func() bool {
		app.planRev.Get()
		app.shellRev.Get()
		return app.isActivePlanSaving()
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Plan Header Bar: Summary · [Unsent] · [Cancel] · [Edit Plan / Done] · [Send Revised Plan / Sending…]
		ui.Row().
			Style(
				s.Width(s.Fill),
				s.MinHeight(36),
				s.Padding(SpaceTight, Space3),
				s.Gap(Space2),
				s.Align(s.Center),
				s.Wrap(true),
				s.Background(s.Palette.Surface),
				s.BorderColor(func() s.Color {
					app.themeRev.Get()
					return app.currentTheme().Tokens.HairlineBorder
				}),
				s.BorderWidth(0, 0, 1, 0),
			).
			Children(func() {
				ui.Text(func() string {
					app.planRev.Get()
					app.shellRev.Get()
					m := app.msgs()
					w := app.rightPanelWidthSig.Get()
					if w <= 0 {
						w = app.rightPanelWidth
					}
					compactRight := w > 0 && w < 360
					if len(app.planSteps) == 0 {
						return m.RightTabPlan()
					}
					doneCount := 0
					for _, st := range app.planSteps {
						if st.Status == "done" {
							doneCount++
						}
					}
					if doneCount == len(app.planSteps) && !compactRight {
						return m.PlanTrayAllDone(len(app.planSteps))
					}
					return m.PlanTraySummary(doneCount, len(app.planSteps))
				}).
					Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).
					TruncateMiddle()

				ui.Row().Style(s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true), s.MaxWidth(s.Percent(100))).Children(func() {
					ui.Show(func() bool {
						app.planRev.Get()
						return !app.planEditMode && app.planDirty
					}, func() {
						ui.Text(func() string {
							app.shellRev.Get()
							return app.msgs().PlanUnsentBadge()
						}).
							Key("plan-unsent-badge").
							Style(
								s.FontSize(10),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.BorderWidth(1),
								s.Padding(SpaceHair, SpaceTight),
								s.Radius(RadiusSM),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									spec := app.currentTheme()
									return s.Of(
										s.TextColor(spec.Tokens.StatusApproval),
										s.Background(spec.Tokens.CardBg),
										s.BorderColor(spec.Tokens.StatusApproval.Alpha(0.55)),
									)
								}),
							)
					})

					ui.Show(func() bool {
						app.planRev.Get()
						return app.planEditMode
					}, func() {
						ui.Button(func() string {
							app.shellRev.Get()
							return app.msgs().PlanCancelEditBtn()
						}).Key("btn-plan-cancel").
							KeepFocus().
							Disabled(activePlanSavingFn).
							Style(s.Padding(SpaceHair+1, Space2)).
							OnClick(func() {
								if !app.isActivePlanSaving() {
									app.cancelPlanEditMode()
								}
							})
					})

					ui.Button(func() string {
						app.planRev.Get()
						app.shellRev.Get()
						if app.planEditMode {
							return app.msgs().PlanDoneEditBtn()
						}
						return app.msgs().PlanEditBtn()
					}).Key("btn-plan-edit-toggle").
						KeepFocus().
						Disabled(activePlanSavingFn).
						Style(s.Padding(SpaceHair+1, Space2)).
						OnClick(func() {
							if !app.isActivePlanSaving() {
								_ = reg.Execute(vim.ActionPlanEditToggle, nil)
							}
						})

					ui.Show(func() bool {
						app.planRev.Get()
						return app.planEditMode || app.planDirty
					}, func() {
						ui.PrimaryButton(func() string {
							app.planRev.Get()
							app.shellRev.Get()
							if app.planSavingInFlight {
								return app.msgs().PlanSendingBtn()
							}
							return app.msgs().PlanSendRevisedBtn()
						}).Key("btn-plan-send-revised").
							KeepFocus().
							Disabled(func() bool {
								app.planRev.Get()
								return len(app.planSteps) == 0 || app.planSavingInFlight
							}).
							Style(s.Padding(SpaceHair+1, SpaceSnug)).
							OnClick(func() {
								if len(app.planSteps) > 0 && !app.planSavingInFlight {
									app.submitRevisedPlan()
								}
							})
					})
				})
			})

		ui.Show(func() bool {
			app.planRev.Get()
			return len(app.planSteps) == 0 && !app.planEditMode
		}, func() {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20, Space4), s.Gap(Space3)).Children(func() {
				renderMascotIfRoom(mascotEmpty, mascotPanelHeightDp, mascotPanelMinHeightDp)
				ui.Text(func() string {
					app.shellRev.Get()
					return app.msgs().PlanEmptyHint()
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		}, func() {
			type planListKey struct {
				editMode bool
				count    int
				stepIDs  string
				threadID string
			}
			ui.ScrollView().Key("right-plan-scroll").TrackScroll(app.planListScroll).Style(s.Grow(1), s.Width(s.Fill), s.Padding(Space3, 14)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(Space2)).Children(func() {
					ui.DynamicOn(func() planListKey {
						app.planRev.Get()
						app.shellRev.Get()
						var sb strings.Builder
						for idx, st := range app.planSteps {
							if idx > 0 {
								sb.WriteByte('\x1f')
							}
							sb.WriteString(st.ID)
						}
						return planListKey{
							editMode: app.planEditMode,
							count:    len(app.planSteps),
							stepIDs:  sb.String(),
							threadID: app.activeThreadID,
						}
					}, func(lk planListKey) {
						for i := 0; i < lk.count && i < len(app.planSteps); i++ {
							i := i
							initTitle := app.planSteps[i].Title

							ui.Row().Key(fmt.Sprintf("plan-step-%d", i)).
								Style(
									s.Width(s.Fill),
									s.Padding(SpaceTight, Space2),
									s.Gap(Space2),
									s.Radius(RadiusLG),
									s.Background(s.Palette.Surface),
									s.BorderWidth(1),
									s.BorderColor(func() s.Color {
										app.themeRev.Get()
										return app.currentTheme().Tokens.HairlineBorder
									}),
									s.Align(s.Center),
								).
								Children(func() {
									if lk.editMode {
										ui.Button(func() string {
											app.planRev.Get()
											app.themeRev.Get()
											app.timelineRev.Get()
											if i >= len(app.planSteps) {
												return ""
											}
											glyph, _ := planStepGlyphAndColor(app.currentTheme(), app.planSteps[i].Status, app.isThreadRunning(app.activeThread()))
											return glyph
										}).Key(fmt.Sprintf("btn-plan-status-%d", i)).
											KeepFocus().
											Disabled(activePlanSavingFn).
											Tooltip(func() string {
												app.planRev.Get()
												app.shellRev.Get()
												if i >= len(app.planSteps) {
													return ""
												}
												return localizedPlanStatus(app.msgs(), app.planSteps[i].Status)
											}).
											Style(
												s.Padding(SpaceHair, SpaceTight),
												s.Radius(RadiusSM),
												s.TextColor(func() s.Color {
													app.planRev.Get()
													app.themeRev.Get()
													app.timelineRev.Get()
													if i >= len(app.planSteps) {
														return s.Palette.Text
													}
													_, col := planStepGlyphAndColor(app.currentTheme(), app.planSteps[i].Status, app.isThreadRunning(app.activeThread()))
													return col
												}),
											).
											OnClick(func() {
												if !app.isActivePlanSaving() && i < len(app.planSteps) {
													app.planSteps[i].Status = nextPlanStepStatus(app.planSteps[i].Status)
													app.planDirty = true
													app.notifyPlan()
												}
											})

										if existing, ok := app.planStepDrafts[i]; ok && existing.Peek() != initTitle {
											delete(app.planStepDrafts, i)
										}
										titleSig := app.planStepDraft(i, initTitle)
										var h ui.Element
										inp := ui.TextInput(titleSig).
											OnTextKey(func(k ui.TextKey) bool {
												if k.Key == ui.KeyEscape && k.Mods == 0 {
													app.returnToNormalFocus(vim.CtxDiff)
													return true
												}
												return false
											}).Key(fmt.Sprintf("plan-step-input-%d", i)).
											Ref(&h).
											Label(func() string {
												app.planRev.Get()
												if i < len(app.planSteps) {
													return app.planSteps[i].Title
												}
												return ""
											}).
											ReadOnly(activePlanSavingFn).
											Style(s.Grow(1), s.MinWidth(0), s.Radius(RadiusSM))

										app.planStepHandles[i] = h
										inp.OnPressInside(func() { onPlanInputFocus(true) })
										inp.OnFocus(onPlanInputFocus)
										inp.OnChange(func() {
											if i < len(app.planSteps) {
												app.planSteps[i].Title = titleSig.Peek()
												app.planDirty = true
												app.notifyPlan()
											}
										})

										ui.Button("✕").Key(fmt.Sprintf("btn-plan-delete-%d", i)).
											Label(func() string {
												app.shellRev.Get()
												return app.msgs().PlanDeleteStepLabel()
											}).
											Tooltip(func() string {
												app.shellRev.Get()
												return app.msgs().PlanDeleteStepLabel()
											}).
											KeepFocus().
											Disabled(activePlanSavingFn).
											Style(s.Padding(SpaceHair, SpaceTight), s.Radius(RadiusSM)).
											OnClick(func() {
												if !app.isActivePlanSaving() {
													app.deletePlanStep(i)
												}
											})
									} else {
										ui.Text(func() string {
											app.planRev.Get()
											app.themeRev.Get()
											app.timelineRev.Get()
											if i >= len(app.planSteps) {
												return ""
											}
											glyph, _ := planStepGlyphAndColor(app.currentTheme(), app.planSteps[i].Status, app.isThreadRunning(app.activeThread()))
											return glyph
										}).Style(
											s.FontWeight(s.Bold),
											s.TextColor(func() s.Color {
												app.planRev.Get()
												app.themeRev.Get()
												app.timelineRev.Get()
												if i >= len(app.planSteps) {
													return s.Palette.Text
												}
												_, col := planStepGlyphAndColor(app.currentTheme(), app.planSteps[i].Status, app.isThreadRunning(app.activeThread()))
												return col
											}),
										)
										ui.Text(func() string {
											app.planRev.Get()
											if i >= len(app.planSteps) {
												return ""
											}
											return app.planSteps[i].Title
										}).Style(
											s.MinWidth(0),
											s.Grow(1),
											s.Dynamic(func() s.Attr {
												app.planRev.Get()
												if i < len(app.planSteps) && app.planSteps[i].Status == "skipped" {
													return s.Of(s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
												}
												return s.Attr{}
											}),
										)
									}
								})
						}
					})

					ui.Show(func() bool {
						app.planRev.Get()
						return app.planEditMode
					}, func() {
						newDraftSig := ensureString(&app.planNewStepDraft)
						ui.Row().Key("plan-add-row").
							Style(
								s.Width(s.Fill),
								s.Padding(SpaceTight, Space2),
								s.Gap(Space2),
								s.Radius(RadiusLG),
								s.BorderWidth(1),
								s.Align(s.Center),
								transitionDisclosureBody().attr(),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									spec := app.currentTheme()
									return s.Of(
										s.Background(spec.Tokens.TrayBg),
										s.BorderColor(spec.Tokens.HairlineBorder),
									)
								}),
							).
							Children(func() {
								addInp := ui.TextInput(newDraftSig).
									Placeholder(func() string {
										app.shellRev.Get()
										return app.msgs().PlanAddStepPlaceholder()
									}).
									OnTextKey(func(k ui.TextKey) bool {
										if k.Key == ui.KeyEscape && k.Mods == 0 {
											app.returnToNormalFocus(vim.CtxDiff)
											return true
										}
										if k.Key == ui.KeyEnter && k.Mods == 0 && !app.isActivePlanSaving() {
											newDraftSig.Set(k.Text())
											app.appendPlanStepFromDraft()
											k.SetText("")
											return true
										}
										return false
									}).Key("plan-add-input").
									Ref(&app.planNewStepHandle).
									Label(func() string {
										app.shellRev.Get()
										return app.msgs().PlanAddStepPlaceholder()
									}).
									ReadOnly(activePlanSavingFn).
									Style(s.Grow(1), s.MinWidth(0), s.Radius(RadiusSM))

								addInp.OnPressInside(func() { onPlanInputFocus(true) })
								addInp.OnFocus(onPlanInputFocus)

								ui.Button(func() string {
									app.shellRev.Get()
									return app.msgs().PlanAddStepBtn()
								}).Key("btn-plan-add-step").
									KeepFocus().
									Disabled(func() bool {
										app.planRev.Get()
										app.shellRev.Get()
										return strings.TrimSpace(newDraftSig.Get()) == "" || app.isActivePlanSaving()
									}).
									Style(s.Padding(Space1, SpaceSnug), s.Radius(RadiusSM)).
									OnClick(func() {
										if strings.TrimSpace(newDraftSig.Peek()) != "" && !app.isActivePlanSaving() {
											app.appendPlanStepFromDraft()
										}
									})
							})
					})
				})
			})
		})
	})
}

func (app *App) renderTerminalDrawer(_ ThemeSpec) {
	reg := app.vim.Registry()

	ui.Watch(app.terminalRev.Get, func(_, _ uint64) {
		if app.termFocusPending && app.termHandle.Valid() {
			app.termFocusPending = false
			app.termHandle.Focus()
		}
	})

	drawerCol := ui.Column().Key("terminal-drawer").
		Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				app.vimRev.Get()
				app.terminalRev.Get()
				spec := app.currentTheme()
				ptyFocused := app.vim.Mode() == vim.ModeTerminal && app.vim.Context() == vim.CtxPTY
				borderW := float32(1)
				borderCol := s.Palette.Border
				if ptyFocused {
					borderW = 2
					borderCol = spec.StatusTerm
				}
				return s.Of(
					s.Background(spec.SidebarBg),
					s.BorderColor(borderCol),
					s.BorderWidth(borderW, 0, 0, 0),
				)
			}),
		)
	drawerCol = animatePanelSlideEnter(app.hasRenderedFrame, drawerCol, 0, 10)
	drawerCol.Children(func() {
		ui.Row().
			Style(
				s.Height(32),
				s.Width(s.Fill),
				s.Padding(0, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					app.vimRev.Get()
					app.terminalRev.Get()
					spec := app.currentTheme()
					ptyFocused := app.vim.Mode() == vim.ModeTerminal && app.vim.Context() == vim.CtxPTY
					borderW := float32(1)
					borderCol := s.Palette.Border
					if ptyFocused {
						borderW = 2
						borderCol = spec.StatusTerm
					}
					return s.Of(
						s.Background(spec.HeaderBg),
						s.BorderColor(borderCol),
						s.BorderWidth(0, 0, borderW, 0),
					)
				}),
			).
			Children(func() {
				ui.Text(func() string {
					app.shellRev.Get()
					return "▸ " + app.msgs().TerminalTitle()
				}).Style(
					s.FontSize(12),
					s.FontWeight(s.Bold),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						app.vimRev.Get()
						app.terminalRev.Get()
						if app.vim.Mode() == vim.ModeTerminal && app.vim.Context() == vim.CtxPTY {
							return s.TextColor(app.currentTheme().StatusTerm)
						}
						return s.Attr{}
					}),
				)
				ui.Text(func() string {
					app.shellRev.Get()
					app.vimRev.Get()
					if !app.vimEnabled {
						return app.msgs().TerminalHintStandard()
					}
					return app.msgs().TerminalHint()
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
				ui.Show(func() bool {
					app.terminalRev.Get()
					return app.term == nil
				}, func() {
					ui.Button(func() string {
						app.shellRev.Get()
						return app.msgs().TerminalSpawnShell()
					}).Key("btn-spawn-pty").Style(s.Padding(2, 8)).
						OnClick(func() {
							app.spawnPTY()
							app.notifyTerminal()
						})
				})
				ui.Button("✕").Key("btn-close-terminal").
					Label(func() string {
						app.shellRev.Get()
						return app.msgs().TerminalCloseLabel()
					}).
					KeepFocus().Style(s.Padding(2, 8)).
					OnClick(func() {
						_ = reg.Execute(vim.ActionToggleTerminal, nil)
					})
			})

		ui.DynamicOn(func() *terminal.Terminal {
			app.terminalRev.Get()
			return app.term
		}, func(term *terminal.Terminal) {
			if term != nil {
				termEl := terminal.View(term).
					Key("terminal-pty-view").
					Ref(&app.termHandle).
					Style(s.Grow(1), s.Width(s.Fill))
				if app.termFocusPending {
					app.termFocusPending = false
					termEl.AutoFocus()
				}
				termEl.OnPressInside(func() {
					if app.vim.Mode() != vim.ModeTerminal {
						app.vim.SetMode(vim.ModeTerminal)
						app.vim.SetContext(vim.CtxPTY)
						app.notifyVim()
						app.notifyTerminal()
					}
				})
				return
			}
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(func() string {
					app.terminalRev.Get()
					app.shellRev.Get()
					m := app.msgs()
					reason := m.TerminalReasonOnDemand()
					if app.termErr != "" {
						reason = app.termErr
					}
					return m.TerminalUnavailable(reason)
				}).Style(s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (app *App) renderTabline(_ ThemeSpec) {
	ui.Show(func() bool {
		app.shellRev.Get()
		app.sidebarRev.Get()
		return app.showTabline && len(app.flatThreads) > 0
	}, func() {
		ui.ScrollView().Key("top-tabline-scroll").
			Style(
				s.Direction(s.Horizontal),
				s.Overflow(s.ScrollX),
				s.Height(28),
				s.Width(s.Fill),
				s.BorderWidth(0, 0, 1, 0),
				transitionInlineBanner().attr(),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.SidebarBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
					)
				}),
			).
			Children(func() {
				ui.Row().Key("top-tabline").
					Style(s.Padding(0, SpaceSnug), s.Gap(SpaceTight), s.Height(s.Fill), s.Align(s.Center)).
					Children(func() {
						ui.Dynamic(func() {
							ensureString(&app.activeThreadIDSig).Get()
							app.sidebarRev.Get()
							app.shellRev.Get()
							app.themeRev.Get()
							m := app.msgs()
							active := app.activeThread()

							// Preserve stable numbered tab order across projects regardless of ephemeral Attention buckets.
							var tabs []*threadItem
							for _, pg := range app.projects {
								for _, th := range pg.Threads {
									if app.indexOfThread(th.ID) >= 0 {
										tabs = append(tabs, th)
									}
								}
							}
							if len(tabs) == 0 {
								tabs = app.flatThreads
							}

							limit := min(len(tabs), 8)
							for i := 0; i < limit; i++ {
								i := i
								th := tabs[i]
								selected := active != nil && active.ID == th.ID
								tabStateStyle := s.Hover(s.Background(s.Palette.SurfaceHover))
								if selected {
									tabStateStyle = s.Of(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
								}
								btn := ui.Button(m.TablinePrefix(i+1, th.Title)).Key("tabline-"+th.ID).
									KeepFocus().
									Style(
										s.MaxWidth(180),
										s.SingleLine(true),
										s.Padding(SpaceHair, Space2),
										transitionInteractiveColors().attr(),
										tabStateStyle,
									)
								btn.OnClick(func() {
									app.returnToNormalFocus(vim.CtxTimeline)
									app.selectActiveThread(th)
								})
							}
						})
					})
			})
	})
}

func (app *App) renderStatusBar(_ ThemeSpec) {
	c := ui.Current()

	pillColorForMode := func(spec ThemeSpec, mode vim.Mode) s.Color {
		switch mode {
		case vim.ModeInsert, vim.ModeDiffNote:
			return spec.StatusInsert
		case vim.ModeTerminal:
			return spec.StatusTerm
		case vim.ModeVisual, vim.ModeOpPending:
			return spec.StatusVisual
		case vim.ModeCommand, vim.ModePicker:
			return spec.StatusCommand
		case vim.ModeOverlay:
			return spec.StatusOverlay
		default:
			return spec.StatusNormal
		}
	}

	ui.DynamicOn(func() string {
		app.shellRev.Get()
		app.settingsRev.Get()
		return app.statusbarStyle
	}, func(styleMode string) {
		if styleMode == "hidden" {
			return
		}

		isLualine := styleMode == "lualine"
		barHeight := float32(22)
		barGap := float32(10)
		if isLualine {
			barHeight = 24
			barGap = 8
		}

		ui.Row().Key("vim-status-bar").
			Style(
				s.Height(barHeight),
				s.Width(s.Fill),
				s.Padding(0, 10),
				s.Gap(barGap),
				s.Align(s.Center),
				s.BorderWidth(1, 0, 0, 0),
				s.Dynamic(func() s.Attr {
					app.shellRev.Get()
					app.themeRev.Get()
					spec := app.currentTheme()
					statusBg := spec.HeaderBg
					if app.usesInsetCardChrome(computeTitleBarClearance(c.TitleBar().Get())) && !app.settingsOpen {
						statusBg = spec.Tokens.InsetFrameBg
					}
					return s.Of(
						s.Background(statusBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
					)
				}),
			).
			Children(func() {
				renderBranchAndDiffStats := func(padV, padH, radius float32) {
					ui.Dynamic(func() {
						app.sidebarRev.Get()
						app.timelineRev.Get()
						app.diffRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						if !app.activeProjectIsGit() {
							return
						}
						th := app.activeThread()
						if th == nil {
							return
						}
						spec := app.currentTheme()
						branch := th.SourceBranch()
						if isLualine || branch != "" {
							ui.Text(branch).
								Style(
									s.FontSize(11),
									s.SingleLine(true),
									s.MaxWidth(140),
									s.TextColor(s.Palette.TextMuted),
									s.Background(s.Palette.Surface),
									s.Padding(padV, padH),
									s.Radius(radius),
								).
								TruncateMiddle().
								Tooltip(branch)
						}
						if th.Additions > 0 || th.Deletions > 0 {
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								ui.Textf("+%d", th.Additions).
									Style(s.FontSize(11), s.TextColor(spec.BadgeAddition))
								ui.Textf("-%d", th.Deletions).
									Style(s.FontSize(11), s.TextColor(spec.BadgeDeletion))
							})
						}
					})
				}

				if isLualine {
					ui.Show(func() bool {
						app.vimRev.Get()
						app.shellRev.Get()
						return app.vimEnabled
					}, func() {
						ui.Text(func() string {
							app.vimRev.Get()
							return " " + string(app.vim.Mode()) + " "
						}).Key("vim-status-mode").
							Style(
								s.FontSize(11),
								s.FontWeight(s.Bold),
								s.Padding(2, 7),
								s.Radius(4),
								transitionInteractiveColors().attr(),
								s.Dynamic(func() s.Attr {
									app.vimRev.Get()
									app.themeRev.Get()
									col := pillColorForMode(app.currentTheme(), app.vim.Mode())
									return s.Of(s.TextColor(ContrastInk(col)), s.Background(col))
								}),
							).
							ContentTransition(contentTransitionText())

						ui.Text(func() string {
							app.vimRev.Get()
							app.shellRev.Get()
							return app.msgs().StatusBarLeft(app.localizedContextName(app.vim.Context()))
						}).Style(
							s.FontSize(11),
							s.FontWeight(s.Bold),
							s.SingleLine(true),
							s.MinWidth(0),
							s.Padding(2, 7),
							s.Radius(4),
							s.Dynamic(func() s.Attr {
								app.vimRev.Get()
								if isPrimaryBufferContext(app.vim.Context()) {
									return s.Of(s.TextColor(s.Palette.Accent), s.Background(s.Palette.Accent.Alpha(0.14)))
								}
								return s.Of(s.TextColor(s.Palette.Text), s.Background(s.Palette.Surface))
							}),
						).TruncateMiddle()

						ui.Show(func() bool {
							app.vimRev.Get()
							app.composerRev.Get()
							app.timelineRev.Get()
							return app.EffectivePendingDisplay() != ""
						}, func() {
							ui.Text(func() string {
								app.vimRev.Get()
								app.composerRev.Get()
								app.timelineRev.Get()
								return app.EffectivePendingDisplay()
							}).Key("vim-status-pending").
								Style(
									s.FontSize(11),
									s.FontWeight(s.Bold),
									s.Padding(2, 7),
									s.Radius(4),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										col := app.currentTheme().StatusCommand
										return s.Of(s.TextColor(ContrastInk(col)), s.Background(col))
									}),
								)
						})
					})

					renderBranchAndDiffStats(2, 7, 4)

					ui.Spacer()

					ui.Show(func() bool {
						app.shellRev.Get()
						app.sidebarRev.Get()
						app.settingsRev.Get()
						winW := c.Size().Get().Width
						_, ok := app.activeHostState()
						return ok && (winW <= 0 || winW >= 920)
					}, func() {
						ui.Text(func() string {
							app.shellRev.Get()
							app.sidebarRev.Get()
							app.settingsRev.Get()
							hs, ok := app.activeHostState()
							if !ok {
								return ""
							}
							return app.msgs().StatusPhaseLabel(hs.Host.Name, app.localizedPhase(hs.Phase))
						}).Style(s.FontSize(11), s.SingleLine(true), s.MaxWidth(240), s.TextColor(s.Palette.TextMuted)).
							TruncateMiddle()
					})
					return
				}

				ui.Show(func() bool {
					app.vimRev.Get()
					app.shellRev.Get()
					return app.vimEnabled
				}, func() {
					ui.Text(func() string {
						app.vimRev.Get()
						return string(app.vim.Mode())
					}).Key("vim-status-mode").
						Style(
							s.FontSize(10),
							s.FontWeight(s.Bold),
							s.Padding(1, 6),
							s.Radius(3),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.vimRev.Get()
								app.themeRev.Get()
								col := pillColorForMode(app.currentTheme(), app.vim.Mode())
								return s.Of(s.TextColor(ContrastInk(col)), s.Background(col))
							}),
						).
						ContentTransition(contentTransitionText())

					ui.Text(func() string {
						app.vimRev.Get()
						app.shellRev.Get()
						return app.msgs().StatusBarLeft(app.localizedContextName(app.vim.Context()))
					}).Style(
						s.FontSize(11),
						s.SingleLine(true),
						s.MinWidth(0),
						s.Padding(1, 6),
						s.Radius(3),
						s.Dynamic(func() s.Attr {
							app.vimRev.Get()
							if isPrimaryBufferContext(app.vim.Context()) {
								return s.Of(s.TextColor(s.Palette.Accent), s.Background(s.Palette.Accent.Alpha(0.14)), s.FontWeight(s.Bold))
							}
							return s.Of(s.TextColor(s.Palette.Text), s.Background(s.Palette.Surface), s.FontWeight(s.Regular))
						}),
					).TruncateMiddle()

					ui.Show(func() bool {
						app.vimRev.Get()
						app.composerRev.Get()
						app.timelineRev.Get()
						return app.EffectivePendingDisplay() != ""
					}, func() {
						ui.Text(func() string {
							app.vimRev.Get()
							app.composerRev.Get()
							app.timelineRev.Get()
							return app.EffectivePendingDisplay()
						}).Key("vim-status-pending").
							Style(
								s.FontSize(10),
								s.FontWeight(s.Bold),
								s.Padding(1, 6),
								s.Radius(4),
								s.Dynamic(func() s.Attr {
									app.themeRev.Get()
									col := app.currentTheme().StatusCommand
									return s.Of(s.TextColor(ContrastInk(col)), s.Background(col))
								}),
							)
					})
				}, func() {
					renderBranchAndDiffStats(1, 6, 3)
				})

				ui.Spacer()

				ui.Show(func() bool {
					app.shellRev.Get()
					app.sidebarRev.Get()
					app.settingsRev.Get()
					_, ok := app.activeHostState()
					return ok
				}, func() {
					ui.Text(func() string {
						app.shellRev.Get()
						app.sidebarRev.Get()
						app.settingsRev.Get()
						hs, ok := app.activeHostState()
						if !ok {
							return ""
						}
						return app.msgs().StatusPhaseLabel(hs.Host.Name, app.localizedPhase(hs.Phase))
					}).Style(s.FontSize(11), s.SingleLine(true), s.MaxWidth(240), s.TextColor(s.Palette.TextMuted)).
						TruncateMiddle()
				})
			})
	})
}

func isPrimaryBufferContext(ctx vim.Context) bool {
	switch ctx {
	case "", vim.CtxChat, vim.CtxTimeline, vim.CtxComposer, vim.CtxCompletion:
		return true
	default:
		return false
	}
}

func formatPendingStatusBadge(count int, seq string) string {
	switch {
	case count > 0 && seq != "":
		return fmt.Sprintf("%d%s", count, seq)
	case count > 0:
		return fmt.Sprintf("%d", count)
	case seq != "":
		return seq
	default:
		return ""
	}
}
