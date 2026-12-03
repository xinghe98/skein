package gui

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func (app *App) renderSidebar(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()

	ui.Column(c.Key("sidebar")).
		Fill().
		Background(spec.SidebarBg).
		BorderWidth(0, 1, 0, 0).
		BorderColor(t.Border).
		Children(func() {
			// Top Brand + Collapse Bar (44px) with active context indicator
			headerBorderW := float32(1)
			headerBorderCol := t.Border
			if app.vim.Mode() == vim.ModeNormal && app.vim.Context() == vim.CtxSidebar {
				headerBorderW = 2
				headerBorderCol = t.Accent
			}
			ui.Row(c).
				Height(44).
				FillWidth().
				Padding(0, 12).
				Gap(8).
				AlignItems(ui.Center).
				BorderWidth(0, 0, headerBorderW, 0).
				BorderColor(headerBorderCol).
				Children(func() {
					ui.Text(c, "sk").
						FontSize(12).
						Bold().
						TextColor(t.AccentText).
						Background(t.Accent).
						Padding(3, 6).
						Radius(6)
					ui.Text(c, "skein").FontSize(14).Bold()
					ui.Spacer(c)
					pickerKeyHint := "Ctrl+P"
					if runtime.GOOS == "darwin" {
						pickerKeyHint = "⌘P"
					}
					if ui.Button(c.Key("btn-open-picker"), pickerKeyHint).
						Label(m.SidebarPickerButton()).
						KeepFocus().
						Padding(3, 6).
						Clicked() {
						_ = reg.Execute(vim.ActionPickerOpen, nil)
					}
					if ui.Button(c.Key("btn-collapse-sidebar"), "◧").
						Label(m.HeaderToggleSidebar()).
						KeepFocus().
						Padding(4, 8).
						Clicked() {
						_ = reg.Execute(vim.ActionToggleSidebar, nil)
					}
				})

			// Search Threads & Files
			ui.Box(c).FillWidth().Padding(10, 10, 6, 10).Children(func() {
				search := ui.TextInput(c.Key("sidebar-search"), &app.sidebarQuery).
					Bind(&app.searchHandle).
					Placeholder(m.SidebarSearchPlaceholder()).
					Label(m.SidebarSearchPlaceholder()).
					FillWidth().
					OnTextKey(func(k ui.TextKey) bool {
						if (k.Key == ui.KeyEscape || k.Key == ui.KeyEnter) && k.Mods == 0 {
							app.returnToNormalFocus(vim.CtxSidebar)
							return true
						}
						return false
					})
				searchFocused := app.searchHandle.Focused(c)
				if search.PressedInside() || (searchFocused && !app.searchWasFocused) {
					app.vim.SetMode(vim.ModePicker)
					app.vim.SetContext(vim.CtxSidebar)
				}
				app.searchWasFocused = searchFocused
				if search.Changed() {
					app.rebuildFlatThreads()
				}
			})

			// Scrollable Project -> Threads hierarchy
			ui.Scroll(c).Grow(1).FillWidth().Padding(6, 8).Children(func() {
				if app.usingLivePool && len(app.projects) == 0 && strings.TrimSpace(app.sidebarQuery) == "" {
					hostLabel := "local"
					if hs, ok := app.activeHostState(); ok && hs.Host.Name != "" {
						hostLabel = hs.Host.Name
					}
					ui.Column(c).FillWidth().Center().Padding(20, 8).Children(func() {
						ui.Text(c, m.EmptyWorkspaceTitle(hostLabel)).
							FontSize(12).
							TextColor(t.TextMuted)
					})
					return
				}
				if len(app.flatThreads) == 0 {
					ui.Column(c).FillWidth().Center().Padding(20, 8).Children(func() {
						ui.Text(c, m.SidebarSearchEmpty(app.sidebarQuery)).
							FontSize(12).
							TextColor(t.TextMuted)
					})
					return
				}
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					for pIdx, pg := range app.projects {
						pIdx, pg := pIdx, pg
						app.renderProjectGroup(c, spec, pIdx, pg)
					}
				})
			})

			// Bottom Remote Hosts (Zero-Telemetry badge) & Settings
			ui.Column(c).
				FillWidth().
				Padding(10, 12).
				Gap(6).
				BorderWidth(1, 0, 0, 0).
				BorderColor(t.Border).
				Children(func() {
					remoteRow := ui.Row(c.Key("btn-remote-hosts")).
						Role(ui.RoleButton).
						Label(m.SidebarRemoteHosts(app.remoteHostCount())).
						Focusable().
						TabStop(false).
						FillWidth().
						AlignItems(ui.Center).
						Gap(6).
						Padding(3, 4).
						Radius(6).
						Cursor(ui.CursorPointer)
					if remoteRow.Hovered() {
						remoteRow.Background(t.Surface)
					}
					if remoteRow.Clicked() {
						_ = reg.Execute(actionRemoteHostsOpen, nil)
					}
					remoteRow.Children(func() {
						ui.Text(c, "◎ "+m.SidebarRemoteHosts(app.remoteHostCount())).
							FontSize(12).
							TextColor(t.TextMuted).
							Grow(1)
						ui.Text(c, m.SidebarZeroTelemetry()).
							FontSize(11).
							Bold().
							TextColor(spec.BadgeSuccess).
							Background(spec.BadgeSuccess.Alpha(0.14)).
							Padding(2, 6).
							Radius(999)
					})
					settingsRow := ui.Row(c.Key("btn-sidebar-settings")).
						Role(ui.RoleButton).
						Label(m.SidebarSettings()).
						Focusable().
						TabStop(false).
						FillWidth().
						Padding(3, 4).
						Radius(6).
						Cursor(ui.CursorPointer)
					if settingsRow.Hovered() {
						settingsRow.Background(t.Surface)
					}
					if settingsRow.Clicked() {
						cfgFile := "config.toml"
						if app.homeDir != "" {
							cfgFile = filepath.Join(app.homeDir, "config.toml")
						}
						_ = app.OpenInEditor(cfgFile, 1)
					}
					settingsRow.Children(func() {
						ui.Text(c, "⚙ "+m.SidebarSettings()).
							FontSize(12).
							TextColor(t.TextMuted)
					})
				})
		})
}

func (app *App) renderProjectGroup(c *ui.Context, spec ThemeSpec, projIdx int, pg *projectGroup) {
	t := c.Theme()
	m := app.msgs()
	active := app.activeThread()

	if app.sidebarQuery != "" {
		matched := false
		for _, th := range pg.Threads {
			if app.indexOfThread(th.ID) >= 0 {
				matched = true
				break
			}
		}
		if !matched {
			return
		}
	}

	ui.Column(c.Key("proj-" + pg.ID)).FillWidth().Gap(3).Children(func() {
		// Project Header + Host Capsule + New Thread (+)
		capsule := pg.HostCapsule
		if app.sidebarWidth > 0 && app.sidebarWidth < 220 {
			if idx := strings.Index(capsule, "·"); idx > 0 {
				capsule = capsule[:idx]
			}
		}
		ui.Row(c).FillWidth().Padding(2, 6).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, "▾ "+pg.Name).
				FontSize(12).
				Bold().
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				TextColor(t.TextMuted).
				Grow(1)
			ui.Text(c, "["+capsule+"]").
				FontSize(11).
				SingleLine().
				MaxWidth(96).
				TruncateMiddle().
				Tooltip(pg.HostCapsule).
				TextColor(t.TextMuted).
				Background(t.Surface).
				Padding(1, 5).
				Radius(4)
			if ui.Button(c.Key("new-thread-"+pg.ID), "+").
				Label(m.SidebarNewThread()).
				Padding(1, 6).
				Clicked() {
				app.createNewThread(projIdx)
			}
		})

		// Threads inside Project
		for _, th := range pg.Threads {
			th := th
			flatIdx := app.indexOfThread(th.ID)
			if flatIdx < 0 {
				continue
			}
			isSelected := active != nil && active.ID == th.ID
			row := ui.Row(c.Key("thread-" + th.ID)).
				Role(ui.RoleButton).
				Label(th.Title).
				Focusable().
				TabStop(false).
				FillWidth().
				Padding(6, 8).
				Gap(6).
				Radius(6).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer)

			if isSelected {
				row.Background(t.SurfaceHover).Border(1, t.Border)
			} else if row.Hovered() {
				row.Background(t.Surface)
			}
			if row.Clicked() {
				app.selectActiveThread(th)
				app.returnToNormalFocus(vim.CtxSidebar)
			}

			row.Children(func() {
				dot, dotColor := threadStatusGlyph(spec, th)
				ui.Text(c, dot).FontSize(12).Bold().TextColor(dotColor)
				if app.isFlashActive() && app.vim.FlashQuery() != "" {
					ui.Box(c).Grow(1).MinWidth(0).Children(func() {
						app.renderFlashTextLine(c, spec, "thread:"+th.ID, th.Title, 13, t.Text, false)
					})
				} else {
					ui.Text(c, th.Title).
						FontSize(13).
						SingleLine().
						Grow(1)
				}
				if th.Additions > 0 {
					ui.Text(c, fmt.Sprintf("+%d", th.Additions)).
						FontSize(11).
						TextColor(spec.BadgeAddition)
				}
				if th.Deletions > 0 {
					ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).
						FontSize(11).
						TextColor(spec.BadgeDeletion)
				}
				ui.Text(c, th.Age).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
}

func (app *App) indexOfThread(id string) int {
	for i, th := range app.flatThreads {
		if th.ID == id {
			return i
		}
	}
	return -1
}

func threadStatusGlyph(spec ThemeSpec, th *threadItem) (string, ui.Color) {
	if th.Status == protocol.SessionError {
		return "✕", spec.BadgeDeletion
	}
	if th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval {
		return "▸!", spec.BadgeWarning
	}
	if th.Status == protocol.SessionRunning {
		return "●", spec.StatusInsert
	}
	return "○", spec.UI.TextMuted
}
