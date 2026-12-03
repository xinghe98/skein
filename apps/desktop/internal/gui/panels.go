package gui

import (
	"context"
	"fmt"
	"path"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) clockNow() time.Time {
	if !app.lastFrameNow.IsZero() {
		return app.lastFrameNow
	}
	return time.Now()
}

func (app *App) renderRightPanel(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()

	ui.Column(c.Key("right-panel")).
		Fill().
		Background(spec.HeaderBg).
		BorderWidth(0, 0, 0, 1).
		BorderColor(t.Border).
		Children(func() {
			// Tab Header: [Diff] [Files(N)] [Plan] ... [✕]
			tabBorderW := float32(1)
			tabBorderCol := t.Border
			if app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxDiff {
				tabBorderW = 2
				tabBorderCol = t.Accent
			}
			ui.Row(c).
				Height(40).
				FillWidth().
				Padding(0, 10).
				Gap(6).
				AlignItems(ui.Center).
				BorderWidth(0, 0, tabBorderW, 0).
				BorderColor(tabBorderCol).
				Children(func() {
					ui.Row(c.Key("right-panel-tablist")).Role(ui.RoleTabList).Gap(6).AlignItems(ui.Center).Children(func() {
						app.renderTabButton(c, rightTabDiff, m.RightTabDiff())
						app.renderTabButton(c, rightTabFiles, m.RightTabFiles(len(app.diffFiles)))
						app.renderTabButton(c, rightTabPlan, m.RightTabPlan())
					})
					ui.Spacer(c)
					if ui.Button(c.Key("btn-close-right"), "✕").
						Label(m.RightClose()).
						KeepFocus().
						Padding(3, 8).
						Clicked() {
						_ = reg.Execute(vim.ActionToggleRightPanel, nil)
					}
				})

			switch app.rightTab {
			case rightTabFiles:
				app.renderFilesTab(c, spec)
			case rightTabPlan:
				app.renderPlanTab(c, spec)
			default:
				app.renderDiffTab(c, spec)
			}
		})
}

func (app *App) renderTabButton(c *ui.Context, idx int, label string) {
	t := c.Theme()
	selected := app.rightTab == idx
	btn := ui.Button(c.Key(fmt.Sprintf("right-tab-%d", idx)), label).
		Role(ui.RoleTab).
		Selected(selected).
		KeepFocus().
		Padding(4, 10)
	if selected {
		btn.Background(t.SurfaceHover).Border(1, t.Accent)
	}
	if btn.Clicked() {
		app.rightTab = idx
	}
}

func (app *App) renderDiffTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()

	if len(app.diffFiles) == 0 {
		ui.Column(c).Fill().Center().Padding(20, 16).Children(func() {
			ui.Text(c, m.DiffEmptyHint()).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}

	ui.Column(c).Fill().Children(func() {
		// Active file bar (basename-first for deep/CJK paths) + Hunk Keep/Revert & Inline Note actions
		if app.activeFileIdx < len(app.diffFiles) {
			f := app.diffFiles[app.activeFileIdx]
			base := path.Base(f.Path)
			dir := path.Dir(f.Path)
			ui.Column(c).
				FillWidth().
				Padding(6, 12).
				Gap(6).
				Background(t.Surface).
				BorderWidth(0, 0, 1, 0).
				BorderColor(t.Border).
				Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, f.Status).FontSize(12).Bold().TextColor(t.Accent)
						ui.Text(c, base).FontSize(12).Bold().SingleLine()
						if dir != "." && dir != "" {
							ui.Text(c, dir).
								FontSize(11).
								TextColor(t.TextMuted).
								SingleLine().
								TruncateMiddle().
								Grow(1)
						} else {
							ui.Spacer(c)
						}
						ui.Text(c, fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)).
							FontSize(11).
							TextColor(spec.BadgeAddition)
					})
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						hasHunks := app.diffState != nil && len(app.diffState.Hunks()) > 0
						reg := app.vim.Registry()
						if ui.Button(c.Key("btn-diff-keep"), m.DiffKeepHunk()).
							KeepFocus().
							Disabled(!hasHunks).
							Padding(2, 8).
							Clicked() && hasHunks {
							_ = reg.Execute(vim.ActionDiffApplyHunk, nil)
						}
						if ui.Button(c.Key("btn-diff-revert"), m.DiffRevertHunk()).
							KeepFocus().
							Disabled(!hasHunks).
							Padding(2, 8).
							Clicked() && hasHunks {
							_ = reg.Execute(vim.ActionDiffRevertHunk, nil)
						}
						if ui.Button(c.Key("btn-add-diff-note"), "+ "+m.DiffAddAnnotation()).
							KeepFocus().
							Padding(2, 8).
							Clicked() {
							_ = reg.Execute(vim.ActionDiffAddNote, nil)
						}
						if len(app.diffNotes) > 0 {
							sendAllLabel := m.DiffSendAllNotes(len(app.diffNotes))
							if app.sendingNotes {
								sendAllLabel = m.DiffSendingNotes()
							}
							if ui.PrimaryButton(c.Key("btn-send-all-notes"), sendAllLabel).
								KeepFocus().
								Disabled(app.sendingNotes).
								Padding(2, 8).
								Clicked() && !app.sendingNotes {
								_ = reg.Execute(vim.ActionDiffSendAllNotes, nil)
							}
						}
					})
				})
		}

		app.syncDiffAnnotations()
		editor.DiffView(c.Key("diff-viewer"), app.diffState).Grow(1).FillWidth()
	})
}

func (app *App) renderDiffNoteCard(c *ui.Context, noteID int) {
	t := c.Theme()
	m := app.msgs()
	idx := -1
	for i := range app.diffNotes {
		if app.diffNotes[i].ID == noteID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	note := &app.diffNotes[idx]

	ui.Column(c.Key(fmt.Sprintf("diff-note-%d", noteID))).
		FillWidth().
		Padding(6, 12).
		Gap(6).
		Background(t.Surface).
		Border(1, t.Accent.Alpha(0.5)).
		Radius(8).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "💬 "+m.DiffAnnotationTitle(note.Line+1)).
					FontSize(11).
					Bold().
					TextColor(t.Accent).
					Grow(1)
				if ui.PrimaryButton(c.Key(fmt.Sprintf("send-note-%d", noteID)), m.DiffAnnotationSend()).
					KeepFocus().
					Disabled(app.sendingNotes).
					Padding(2, 8).
					Clicked() && !app.sendingNotes {
					app.sendAnnotationToAgent(*note)
					app.returnToNormalFocus(vim.CtxDiff)
				}
				if ui.Button(c.Key(fmt.Sprintf("del-note-%d", noteID)), m.DiffAnnotationRemove()).
					KeepFocus().
					Padding(2, 8).
					Clicked() {
					app.removeInlineNote(noteID)
					app.returnToNormalFocus(vim.CtxDiff)
				}
			})
			h := app.noteHandles[noteID]
			noteInput := ui.TextInput(c.Key(fmt.Sprintf("note-input-%d", noteID)), &note.Text).
				Bind(&h).
				Label(m.DiffAnnotationTitle(note.Line + 1)).
				FillWidth().
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						app.returnToNormalFocus(vim.CtxDiff)
						return true
					}
					if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods&ui.Cmd != 0) {
						note.Text = k.Text()
						app.sendAnnotationToAgent(*note)
						app.returnToNormalFocus(vim.CtxDiff)
						return true
					}
					return false
				})
			app.noteHandles[noteID] = h
			if app.pendingFocusNoteID == noteID {
				app.pendingFocusNoteID = 0
				h.Focus(c)
			}
			noteFocused := h.Focused(c)
			if noteInput.PressedInside() || (noteFocused && !app.noteWasFocused[noteID]) {
				app.vim.SetMode(vim.ModeDiffNote)
				app.vim.SetContext(vim.CtxDiff)
			}
			app.noteWasFocused[noteID] = noteFocused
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
	app.removeInlineNote(n.ID)
}

func (app *App) removeInlineNote(noteID int) {
	kept := app.diffNotes[:0]
	for _, n := range app.diffNotes {
		if n.ID != noteID {
			kept = append(kept, n)
		}
	}
	app.diffNotes = kept
	app.syncDiffAnnotations()
}

func (app *App) renderFilesTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	if len(app.diffFiles) == 0 {
		ui.Column(c).Fill().Center().Padding(20, 16).Children(func() {
			ui.Text(c, m.DiffEmptyHint()).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	ui.Scroll(c).Fill().Padding(10, 12).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for i, f := range app.diffFiles {
				i, f := i, f
				base := path.Base(f.Path)
				dir := path.Dir(f.Path)
				row := ui.Row(c.Key(fmt.Sprintf("diff-file-%d", i))).
					Role(ui.RoleButton).
					Label(f.Path).
					Focusable().
					TabStop(false).
					FillWidth().
					Padding(8, 10).
					Gap(8).
					Radius(6).
					AlignItems(ui.Center).
					Cursor(ui.CursorPointer)
				if i == app.activeFileIdx {
					row.Background(t.SurfaceHover).Border(1, t.Border)
				} else if row.Hovered() {
					row.Background(t.Surface)
				}
				if row.Clicked() {
					app.selectDiffFile(i)
					app.rightTab = rightTabDiff
					app.returnToNormalFocus(vim.CtxDiff)
				}
				row.Children(func() {
					ui.Text(c, f.Status).FontSize(12).Bold().TextColor(t.Accent)
					if app.isFlashActive() && app.vim.FlashQuery() != "" {
						ui.Box(c).Grow(1).MinWidth(0).Children(func() {
							app.renderFlashTextLine(c, spec, fmt.Sprintf("file:%d", i), f.Path, 12, t.Text, false)
						})
					} else {
						ui.Text(c, base).FontSize(13).Bold().SingleLine()
						if dir != "." && dir != "" {
							ui.Text(c, dir).
								FontSize(11).
								TextColor(t.TextMuted).
								SingleLine().
								TruncateMiddle().
								Grow(1)
						} else {
							ui.Spacer(c)
						}
					}
					ui.Text(c, fmt.Sprintf("+%d", f.Additions)).FontSize(12).TextColor(spec.BadgeAddition)
					ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).FontSize(12).TextColor(spec.BadgeDeletion)
				})
			}
		})
	})
}

func (app *App) renderPlanTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	if len(app.planSteps) == 0 {
		ui.Column(c).Fill().Center().Padding(20, 16).Children(func() {
			ui.Text(c, m.PlanEmptyHint()).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	ui.Scroll(c).Fill().Padding(12, 14).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for i, st := range app.planSteps {
				glyph := "○"
				col := t.TextMuted
				switch st.Status {
				case "done":
					glyph = "✓"
					col = spec.BadgeSuccess
				case "in_progress":
					glyph = "●"
					col = t.Accent
				case "failed":
					glyph = "✕"
					col = spec.BadgeDeletion
				case "skipped":
					glyph = "⊘"
					col = t.TextMuted
				}
				ui.Row(c.Key(fmt.Sprintf("plan-step-%d", i))).
					FillWidth().
					Padding(8, 10).
					Gap(8).
					Radius(6).
					Background(t.Surface).
					Border(1, t.Border).
					AlignItems(ui.Center).
					Children(func() {
						ui.Text(c, glyph).Bold().TextColor(col)
						title := ui.Text(c, st.Title).Grow(1)
						if st.Status == "skipped" {
							title.TextColor(t.TextMuted).Strikethrough()
						}
					})
			}
		})
	})
}

func (app *App) renderTerminalDrawer(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()

	ui.Column(c.Key("terminal-drawer")).
		Fill().
		Background(spec.SidebarBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(t.Border).
		Children(func() {
			ui.Row(c).
				Height(32).
				FillWidth().
				Padding(0, 12).
				Gap(8).
				AlignItems(ui.Center).
				Background(spec.HeaderBg).
				BorderWidth(0, 0, 1, 0).
				BorderColor(t.Border).
				Children(func() {
					ui.Text(c, "▸ "+m.TerminalTitle()).FontSize(12).Bold()
					ui.Text(c, m.TerminalHint()).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
					if app.term == nil {
						if ui.Button(c.Key("btn-spawn-pty"), m.TerminalSpawnShell()).
							Padding(2, 8).
							Clicked() {
							app.spawnPTY()
						}
					}
					if ui.Button(c.Key("btn-close-terminal"), "✕").
						Label(m.TerminalCloseLabel()).
						KeepFocus().
						Padding(2, 8).
						Clicked() {
						_ = reg.Execute(vim.ActionToggleTerminal, nil)
					}
				})

			if app.term != nil {
				termEl := terminal.View(c.Key("ghostty-pty-view"), app.term).
					Bind(&app.termHandle).
					Grow(1).
					FillWidth()
				if termEl.PressedInside() && app.vim.Mode() != vim.ModeTerminal {
					app.vim.SetMode(vim.ModeTerminal)
					app.vim.SetContext(vim.CtxPTY)
				}
			} else {
				reason := m.TerminalReasonOnDemand()
				if app.termErr != "" {
					reason = app.termErr
				}
				ui.Column(c).Grow(1).FillWidth().Center().Children(func() {
					ui.Text(c, m.TerminalUnavailable(reason)).TextColor(t.TextMuted)
				})
			}
		})
}

func (app *App) renderTabline(c *ui.Context, spec ThemeSpec) {
	if !app.showTabline || len(app.flatThreads) == 0 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	active := app.activeThread()

	ui.ScrollHorizontal(c.Key("top-tabline-scroll")).
		Height(28).
		FillWidth().
		Background(spec.SidebarBg).
		BorderWidth(0, 0, 1, 0).
		BorderColor(t.Border).
		Children(func() {
			ui.Row(c.Key("top-tabline")).
				Padding(0, 10).
				Gap(6).
				FillHeight().
				AlignItems(ui.Center).
				Children(func() {
					limit := min(len(app.flatThreads), 8)
					for i := 0; i < limit; i++ {
						i := i
						th := app.flatThreads[i]
						selected := active != nil && active.ID == th.ID
						btn := ui.Button(c.Key("tabline-"+th.ID), m.TablinePrefix(i+1, th.Title)).
							MaxWidth(180).
							SingleLine().
							KeepFocus().
							Padding(2, 8)
						if selected {
							btn.Background(t.SurfaceHover).Border(1, t.Accent)
						}
						if btn.Clicked() {
							app.selectActiveThread(th)
							app.returnToNormalFocus(vim.CtxChat)
						}
					}
				})
		})
}

func (app *App) renderStatusBar(c *ui.Context, spec ThemeSpec) {
	if app.statusbarStyle == "hidden" {
		return
	}
	t := c.Theme()
	m := app.msgs()
	mode := app.vim.Mode()
	winW, _ := c.Size()

	pillColor := spec.StatusNormal
	switch mode {
	case vim.ModeInsert, vim.ModeDiffNote:
		pillColor = spec.StatusInsert
	case vim.ModeTerminal:
		pillColor = spec.StatusTerm
	case vim.ModeVisual, vim.ModeOpPending:
		pillColor = spec.StatusVisual
	case vim.ModeCommand, vim.ModePicker:
		pillColor = spec.StatusCommand
	case vim.ModeOverlay:
		pillColor = spec.StatusOverlay
	}
	pillInk := ContrastInk(pillColor)

	if app.statusbarStyle == "lualine" {
		th := app.activeThread()
		ui.Row(c.Key("vim-status-bar")).
			Height(24).
			FillWidth().
			Padding(0, 10).
			Gap(8).
			AlignItems(ui.Center).
			Background(spec.SidebarBg).
			BorderWidth(1, 0, 0, 0).
			BorderColor(t.Border).
			Children(func() {
				ui.Text(c, " "+string(mode)+" ").
					FontSize(10).
					Bold().
					TextColor(pillInk).
					Background(pillColor).
					Padding(2, 7).
					Radius(4)
				ui.Text(c, string(app.vim.Preset())).
					FontSize(10).
					TextColor(t.Text).
					Background(t.Surface).
					Padding(2, 7).
					Radius(4)
				ui.Text(c, string(app.vim.Context())).
					FontSize(10).
					TextColor(t.Accent).
					Background(t.Accent.Alpha(0.14)).
					Padding(2, 7).
					Radius(4)
				if th != nil {
					ui.Text(c, th.BranchName).
						FontSize(10).
						SingleLine().
						TruncateMiddle().
						MaxWidth(140).
						Tooltip(th.BranchName).
						TextColor(t.TextMuted).
						Background(t.Surface).
						Padding(2, 7).
						Radius(4)
					if th.Additions > 0 || th.Deletions > 0 {
						ui.Text(c, fmt.Sprintf("+%d -%d", th.Additions, th.Deletions)).
							FontSize(10).
							TextColor(spec.BadgeAddition)
					}
				}
				if hs, ok := app.activeHostState(); ok && (winW <= 0 || winW >= 1040) {
					ui.Text(c, m.StatusPhaseLabel(hs.Host.Name, app.localizedPhase(hs.Phase))).
						FontSize(10).
						TextColor(t.TextMuted)
				}
				ui.Spacer(c)
				if app.vim.PendingCount() > 0 {
					ui.Text(c, fmt.Sprintf("%d", app.vim.PendingCount())).
						FontSize(10).
						Bold().
						TextColor(t.Accent)
				}
				ui.Text(c, app.effectiveLocale()).
					FontSize(10).
					TextColor(t.TextMuted).
					Background(t.Surface).
					Padding(2, 6).
					Radius(4)
				ui.Text(c, m.StatusBarRight(spec.Name)).
					FontSize(10).
					TextColor(t.TextMuted)
			})
		return
	}

	ui.Row(c.Key("vim-status-bar")).
		Height(22).
		FillWidth().
		Padding(0, 10).
		Gap(10).
		AlignItems(ui.Center).
		Background(spec.SidebarBg).
		BorderWidth(1, 0, 0, 0).
		BorderColor(t.Border).
		Children(func() {
			ui.Text(c, string(mode)).
				FontSize(10).
				Bold().
				TextColor(pillInk).
				Background(pillColor).
				Padding(1, 6).
				Radius(3)
			ui.Text(c, m.StatusBarLeft(string(app.vim.Preset()), string(app.vim.Context()))).
				FontSize(11).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, m.StatusBarRight(spec.Name)).
				FontSize(11).
				TextColor(t.TextMuted)
		})
}
