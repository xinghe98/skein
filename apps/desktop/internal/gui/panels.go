package gui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) clockNow() time.Time {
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
			ui.Row(c).
				Height(40).
				FillWidth().
				Padding(0, 10).
				Gap(6).
				AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).
				BorderColor(t.Border).
				Children(func() {
					app.renderTabButton(c, rightTabDiff, m.RightTabDiff())
					app.renderTabButton(c, rightTabFiles, m.RightTabFiles(len(app.diffFiles)))
					app.renderTabButton(c, rightTabPlan, m.RightTabPlan())
					ui.Spacer(c)
					if ui.Button(c.Key("btn-close-right"), "✕").
						Label(m.RightClose()).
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
	btn := ui.Button(c.Key(fmt.Sprintf("right-tab-%d", idx)), label).Padding(4, 10)
	if app.rightTab == idx {
		btn.Background(t.SurfaceHover).Border(1, t.Accent)
	}
	if btn.Clicked() {
		app.rightTab = idx
	}
}

func (app *App) renderDiffTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()

	ui.Column(c).Fill().Children(func() {
		// Active file bar + quick Add Inline Note button
		if app.activeFileIdx < len(app.diffFiles) {
			f := app.diffFiles[app.activeFileIdx]
			ui.Row(c).
				FillWidth().
				Padding(6, 12).
				Gap(8).
				AlignItems(ui.Center).
				Background(t.Surface).
				BorderWidth(0, 0, 1, 0).
				BorderColor(t.Border).
				Children(func() {
					ui.Text(c, f.Status+" "+f.Path).FontSize(12).Bold().Grow(1).SingleLine()
					ui.Text(c, fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)).
						FontSize(11).
						TextColor(spec.BadgeAddition)
					if ui.Button(c.Key("btn-add-diff-note"), "+ "+m.DiffAddAnnotation()).
						Padding(3, 8).
						Clicked() {
						app.addInlineNote(editor.DiffNew, 2)
					}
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
					Padding(2, 8).
					Clicked() {
					app.sendAnnotationToAgent(*note)
				}
				if ui.Button(c.Key(fmt.Sprintf("del-note-%d", noteID)), m.DiffAnnotationRemove()).
					Padding(2, 8).
					Clicked() {
					app.removeInlineNote(noteID)
				}
			})
			ui.TextInput(c.Key(fmt.Sprintf("note-input-%d", noteID)), &note.Text).FillWidth()
		})
}

func (app *App) sendAnnotationToAgent(n diffNote) {
	th := app.activeThread()
	if th == nil {
		return
	}
	filePath := "file"
	if n.FileIdx < len(app.diffFiles) {
		filePath = app.diffFiles[n.FileIdx].Path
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
	ui.Scroll(c).Fill().Padding(10, 12).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for i, f := range app.diffFiles {
				i, f := i, f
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
					if app.vim.Mode() == vim.ModeNormal {
						app.modalRootHandle.Focus()
					}
				}
				row.Children(func() {
					ui.Text(c, f.Status).FontSize(12).Bold().TextColor(t.Accent)
					ui.Text(c, f.Path).FontSize(13).Grow(1).SingleLine()
					ui.Text(c, fmt.Sprintf("+%d", f.Additions)).FontSize(12).TextColor(spec.BadgeAddition)
					ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).FontSize(12).TextColor(spec.BadgeDeletion)
				})
			}
		})
	})
}

func (app *App) renderPlanTab(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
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
						ui.Text(c, st.Title).Grow(1)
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
							app.spawnLocalPTY()
						}
					}
					if ui.Button(c.Key("btn-close-terminal"), "✕").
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
				reason := "on-demand"
				if app.termErr != "" {
					reason = app.termErr
				}
				ui.Column(c).Grow(1).FillWidth().Center().Children(func() {
					ui.Text(c, m.TerminalUnavailable(reason)).TextColor(t.TextMuted)
				})
			}
		})
}

func (app *App) renderStatusBar(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	mode := app.vim.Mode()

	pillColor := spec.StatusNormal
	switch mode {
	case vim.ModeInsert:
		pillColor = spec.StatusInsert
	case vim.ModeTerminal:
		pillColor = spec.StatusTerm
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
				TextColor(ui.Hex("#ffffff")).
				Background(pillColor).
				Padding(1, 6).
				Radius(3)
			ui.Text(c, m.StatusBarLeft(string(mode), string(app.vim.Preset()), string(app.vim.Context()))).
				FontSize(11).
				TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, m.StatusBarRight(spec.Name)).
				FontSize(11).
				TextColor(t.TextMuted)
		})
}
