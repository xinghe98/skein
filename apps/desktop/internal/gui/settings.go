package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	settingsPageGeneral    = "general"
	settingsPageAppearance = "appearance"
	settingsPageShortcuts  = "shortcuts"
	settingsPageProjects   = "projects"
	settingsPageHosts      = "hosts"
	settingsPageAbout      = "about"

	desktopAppVersion = "0.1.0"
)

type segmentedOption struct {
	ID    string
	Label string
}

type settingsSearchEntry struct {
	ID       string
	Page     string
	Keywords string
	Render   func(c *ui.Context, spec ThemeSpec)
}

func (app *App) openSettings(page string) {
	if app.securityAlert != nil {
		return
	}
	app.dismissAllTransientOverlays(true)
	if !app.settingsOpen {
		app.prevCtxBeforeSettings = app.vim.Context()
	}
	if page != "" {
		app.settingsPage = page
	}
	if app.settingsPage == "" {
		app.settingsPage = settingsPageGeneral
	}
	app.editorCmdDraft = app.editorCmd
	app.settingsOpen = true
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.modalRootHandle.Focus()

	if app.settingsPage == settingsPageHosts {
		if hid := app.bestPairingHostID(); hid != "" && app.hasLivePoolHost(hid) {
			app.refreshPairedClientsAsync(hid)
		}
		if app.activePairBundle != nil {
			app.startPairingTicker()
		}
	}
}

func (app *App) closeSettings() {
	if !app.settingsOpen {
		return
	}
	app.settingsOpen = false
	app.settingsQuery = ""
	app.stopPairingTicker()
	if !app.vimEnabled {
		if len(app.projects) > 0 {
			app.enterComposerInsert("i")
		} else {
			app.returnToNormalFocus(vim.CtxTimeline)
		}
		return
	}
	ctx := vim.CtxTimeline
	switch app.prevCtxBeforeSettings {
	case vim.CtxSidebar, vim.CtxDiff, vim.CtxTimeline, vim.CtxChat, vim.CtxApproval:
		ctx = app.prevCtxBeforeSettings
	}
	app.returnToNormalFocus(ctx)
}

func (app *App) selectSettingsPage(page string) {
	if page == "" {
		return
	}
	if app.settingsPage != page {
		app.settingsScroll.Y = 0
	}
	app.settingsPage = page
	app.settingsQuery = ""
	if page == settingsPageHosts {
		if hid := app.bestPairingHostID(); hid != "" && app.hasLivePoolHost(hid) {
			app.refreshPairedClientsAsync(hid)
		}
		if app.activePairBundle != nil {
			app.startPairingTicker()
		}
	} else {
		app.stopPairingTicker()
	}
}

func (app *App) stepSettingsPage(delta int) {
	pages := []string{
		settingsPageGeneral,
		settingsPageAppearance,
		settingsPageShortcuts,
		settingsPageProjects,
		settingsPageHosts,
		settingsPageAbout,
	}
	cur := 0
	for i, p := range pages {
		if p == app.settingsPage {
			cur = i
			break
		}
	}
	next := (cur + delta) % len(pages)
	if next < 0 {
		next += len(pages)
	}
	app.selectSettingsPage(pages[next])
}

func (app *App) scrollSettingsBy(deltaDIP float32) {
	next := app.settingsScroll.Y + deltaDIP
	if next < 0 {
		next = 0
	}
	if app.settingsScroll.MaxY > 0 && next > app.settingsScroll.MaxY {
		next = app.settingsScroll.MaxY
	}
	app.settingsScroll.Y = next
}

// -----------------------------------------------------------------------------
// Zeron-style Design System Primitives (ds/settings.luau parity)
// -----------------------------------------------------------------------------

func renderSettingsPageHeader(c *ui.Context, title, subtitle string, trail func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Wrap().Children(func() {
		ui.Column(c).Grow(1).MinWidth(200).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(20).Bold().TextColor(t.Text)
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(13).TextColor(t.TextMuted).MaxWidth(600)
			}
		})
		if trail != nil {
			trail()
		}
	})
}

func renderSettingsSection(c *ui.Context, key, title, hint string, content func()) {
	t := c.Theme()
	ui.Column(c.Key("settings-sec-"+key)).
		Role(ui.RoleGroup).
		Label(title).
		FillWidth().
		Gap(8).
		Children(func() {
			ui.Column(c).FillWidth().Padding(0, 16).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13).Bold().TextColor(t.Text)
				if hint != "" {
					ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted)
				}
			})
			content()
		})
}

func renderSettingsGroup(c *ui.Context, key string, content func()) {
	t := c.Theme()
	ui.Column(c.Key("settings-grp-"+key)).
		FillWidth().
		Radius(12).
		Clip().
		Background(t.Surface).
		Border(1, t.Border).
		Children(content)
}

func renderSettingsRule(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).
		Height(1).
		FillWidth().
		Background(t.Border).
		AccessHidden(true)
}

func renderSettingsRow(c *ui.Context, key, title, desc string, control func()) {
	t := c.Theme()
	ui.Row(c.Key("settings-row-"+key)).
		FillWidth().
		MinHeight(52).
		Padding(12, 16).
		Gap(16).
		AlignItems(ui.Center).
		Wrap().
		Children(func() {
			ui.Column(c).Grow(1).MinWidth(200).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13).Bold().TextColor(t.Text)
				if desc != "" {
					ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
				}
			})
			if control != nil {
				ui.Row(c).Shrink(0).MaxWidth(380).AlignItems(ui.Center).Gap(6).Wrap().Children(control)
			}
		})
}

func renderSegmentedControl(c *ui.Context, keyPrefix string, options []segmentedOption, selectedID string, onSelect func(string)) {
	t := c.Theme()
	ui.Row(c.Key("seg-"+keyPrefix)).
		Role(ui.RoleRadioGroup).
		Gap(4).
		Wrap().
		Children(func() {
			for _, opt := range options {
				opt := opt
				active := opt.ID == selectedID
				btn := ui.Button(c.Key("seg-"+keyPrefix+"-"+opt.ID), opt.Label).
					Role(ui.RoleRadio).
					Checked(active).
					KeepFocus().
					Padding(4, 10).
					Transition(transitionInteractiveColors())
				if active {
					btn.Background(t.SurfaceHover).Border(1, t.Accent).TextColor(t.Text)
				}
				if btn.Clicked() && !active {
					onSelect(opt.ID)
				}
			}
		})
}

// -----------------------------------------------------------------------------
// In-Place Settings Shell
// -----------------------------------------------------------------------------

func (app *App) renderSettingsShell(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	winW, _ := c.Size()
	navWidth := float32(220)
	if winW > 0 && winW < 1020 {
		navWidth = 196
	}
	tb := computeTitleBarClearance(c.TitleBar())
	if !app.isStrictModalOpen() && !app.pickerOpen && !app.commandOpen && !app.isFlashActive() {
		c.OnWindowShortcut(0, ui.KeyEscape, func() {
			app.closeSettings()
		})
	}

	ui.Row(c.Key("settings-shell")).
		Fill().
		Background(t.Background).
		Transition(transitionShellFade()).
		Children(func() {
			// Left Settings Navigation Column
			navCol := ui.Column(c.Key("settings-nav")).
				Width(navWidth).
				FillHeight().
				Gap(8).
				Background(spec.SidebarBg).
				BorderWidth(0, 1, 0, 0).
				BorderColor(t.Border)
			if tb.Integrated {
				navCol.Padding(0, 10, 12, 10)
			} else {
				navCol.Padding(12, 10)
			}
			navCol.Children(func() {
				if tb.Integrated {
					ui.Row(c.Key("settings-nav-titlebar")).
						Height(tb.Height).
						FillWidth().
						DragWindow()
				}
				// Top Lead: ← Back
					backRow := ui.Row(c.Key("btn-settings-back")).
						Role(ui.RoleButton).
						Label(m.SettingsNavBack()).
						Focusable().
						Height(34).
						FillWidth().
						Padding(0, 10).
						Gap(8).
						Radius(8).
						AlignItems(ui.Center).
						Cursor(ui.CursorPointer).
						Transition(transitionInteractiveColors())
					if backRow.Hovered() {
						backRow.Background(t.Surface)
					}
					if backRow.Clicked() {
						app.closeSettings()
					}
					backRow.Children(func() {
						ui.Text(c, "← "+m.SettingsNavBack()).
							FontSize(13).
							Bold().
							TextColor(t.Text).
							Grow(1)
						ui.Text(c, "Esc").
							FontSize(11).
							TextColor(t.TextMuted)
					})

					// Search filter input
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
						ui.TextInput(c.Key("settings-search-input"), &app.settingsQuery).
							Bind(&app.settingsSearchHandle).
							Placeholder(m.SettingsSearchPlaceholder()).
							Label(m.SettingsSearchPlaceholder()).
							Grow(1).
							OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEscape && k.Mods == 0 {
									if strings.TrimSpace(app.settingsQuery) != "" {
										app.settingsQuery = ""
										k.SetText("")
									} else {
										app.closeSettings()
									}
									return true
								}
								return false
							})
						if strings.TrimSpace(app.settingsQuery) != "" {
							if ui.Button(c.Key("btn-settings-search-clear"), "✕").
								Label(m.SettingsSearchClear()).
								KeepFocus().
								Padding(3, 6).
								Clicked() {
								app.settingsQuery = ""
							}
						}
					})

					// Grouped Navigation Items
					ui.Scroll(c.Key("settings-nav-scroll")).Grow(1).FillWidth().Children(func() {
						ui.Column(c.Key("settings-nav-tablist")).Role(ui.RoleTabList).FillWidth().Gap(4).Children(func() {
							app.renderSettingsNavGroup(c, spec, m.SettingsGroupPersonal(), []settingsNavItem{
								{id: settingsPageGeneral, icon: "◎", label: m.SettingsPageGeneral()},
								{id: settingsPageAppearance, icon: "◐", label: m.SettingsPageAppearance()},
								{id: settingsPageShortcuts, icon: "⌨", label: m.SettingsPageShortcuts(), hasWarning: len(app.diagnostics) > 0},
							})
							app.renderSettingsNavGroup(c, spec, m.SettingsGroupWorkspace(), []settingsNavItem{
								{id: settingsPageProjects, icon: "▤", label: m.SettingsPageProjects()},
								{id: settingsPageHosts, icon: "⬡", label: m.SettingsPageHosts()},
							})
							app.renderSettingsNavGroup(c, spec, m.SettingsGroupSystem(), []settingsNavItem{
								{id: settingsPageAbout, icon: "ⓘ", label: m.SettingsPageAbout()},
							})
						})
					})
				})

			// Right Centered Scrollable Content Area (max_w 720 DIP)
			ui.Column(c.Key("settings-content-col")).
				Grow(1).
				FillHeight().
				Background(t.Background).
				Children(func() {
					if tb.Integrated {
						ui.Row(c.Key("settings-content-titlebar")).
							Height(tb.Height).
							FillWidth().
							DragWindow()
					}
					ui.Scroll(c.Key("settings-page-scroll")).
						TrackScroll(&app.settingsScroll).
						Grow(1).
						FillWidth().
						Background(t.Background).
						Children(func() {
							ui.Row(c).FillWidth().Justify(ui.Center).Padding(24, 24, 40, 24).Children(func() {
						ui.Column(c.Key("settings-page-content")).
							Grow(1).
							MaxWidth(720).
							Gap(24).
							Children(func() {
								if app.configSaveNotice != "" {
									ui.Row(c.Key("settings-config-broken-notice")).
										Role(ui.RoleAlert).
										FillWidth().
										Padding(10, 14).
										Gap(8).
										AlignItems(ui.Center).
										Background(spec.BadgeWarning.Alpha(0.14)).
										Border(1, spec.BadgeWarning.Alpha(0.60)).
										Radius(10).
										Transition(transitionInlineBanner()).
										Children(func() {
											ui.Text(c, "⚠ "+app.configSaveNotice).
												FontSize(12).
												TextColor(t.Text).
												Grow(1).
												MinWidth(0)
										})
								}

								pageKey := app.settingsPage
								if strings.TrimSpace(app.settingsQuery) != "" {
									pageKey = "search"
								}
								if pageKey == "" {
									pageKey = settingsPageGeneral
								}
								ui.Column(c.Key("settings-page-"+pageKey)).
									FillWidth().
									Gap(24).
									Transition(transitionViewCrossfade()).
									Children(func() {
										if q := strings.TrimSpace(app.settingsQuery); q != "" {
											app.renderSettingsSearchResults(c, spec, q)
											return
										}

										switch app.settingsPage {
										case settingsPageAppearance:
											app.renderSettingsAppearancePage(c, spec)
										case settingsPageShortcuts:
											app.renderSettingsShortcutsPage(c, spec)
										case settingsPageProjects:
											app.renderSettingsProjectsPage(c, spec)
										case settingsPageHosts:
											app.renderSettingsHostsPage(c, spec)
										case settingsPageAbout:
											app.renderSettingsAboutPage(c, spec)
										default:
											app.renderSettingsGeneralPage(c, spec)
										}
									})
							})
					})
				})
			})
		})
}

type settingsNavItem struct {
	id         string
	icon       string
	label      string
	hasWarning bool
}

func (app *App) renderSettingsNavGroup(c *ui.Context, spec ThemeSpec, heading string, items []settingsNavItem) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(3).Padding(10, 0, 2, 0).Children(func() {
		ui.Text(c, heading).
			FontSize(11).
			Bold().
			TextColor(t.TextMuted).
			Padding(0, 10, 2, 10)
		for _, it := range items {
			it := it
			active := strings.TrimSpace(app.settingsQuery) == "" && app.settingsPage == it.id
			row := ui.Row(c.Key("settings-nav-"+it.id)).
				Role(ui.RoleTab).
				Selected(active).
				Label(it.label).
				Focusable().
				Height(32).
				FillWidth().
				Padding(0, 10).
				Gap(8).
				Radius(8).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer).
				Transition(transitionInteractiveColors())
			if active {
				row.Background(t.SurfaceHover).Border(1, t.Border)
			} else if row.Hovered() {
				row.Background(t.Surface)
			}
			if row.Clicked() {
				app.selectSettingsPage(it.id)
			}
			row.Children(func() {
				iconCol := t.TextMuted
				txtCol := t.TextMuted
				if active {
					iconCol = t.Accent
					txtCol = t.Text
				}
				ui.Text(c, it.icon).FontSize(12).TextColor(iconCol)
				lbl := ui.Text(c, it.label).
					FontSize(13).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					TextColor(txtCol).
					Grow(1)
				if active {
					lbl.Bold()
				}
				if it.hasWarning {
					ui.Box(c).Size(7, 7).Radius(999).Background(spec.BadgeWarning)
				}
			})
		}
	})
}

// -----------------------------------------------------------------------------
// Cross-Page Search Aggregation
// -----------------------------------------------------------------------------

func (app *App) settingsSearchCatalog() []settingsSearchEntry {
	m := app.msgs()
	return []settingsSearchEntry{
		{
			ID:       "language",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsRowLanguage() + " " + m.SettingsRowLanguageDesc() + " language locale en-us zh-cn 语言 中文 english",
			Render:   app.renderSettingRowLanguage,
		},
		{
			ID:       "default-harness",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsRowDefaultHarness() + " " + m.SettingsRowDefaultHarnessDesc() + " harness agent codex omp opencode agy 引擎 默认",
			Render:   app.renderSettingRowDefaultHarness,
		},
		{
			ID:       "default-env-mode",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsRowDefaultEnvMode() + " " + m.SettingsRowDefaultEnvModeDesc() + " workspace env mode local worktree git 工作区 工作树 本地",
			Render:   app.renderSettingRowDefaultEnvMode,
		},
		{
			ID:       "editor",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsRowEditorPreset() + " " + m.SettingsRowEditorCmd() + " editor nvim cursor code zed hx 编辑器",
			Render:   app.renderSettingRowEditorPreset,
		},
		{
			ID:       "editor-cmd",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsRowEditorCmd() + " " + m.SettingsRowEditorCmdDesc() + " command template 命令模板",
			Render:   app.renderSettingRowEditorCmd,
		},
		{
			ID:       "reset-layout",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsRowResetLayout() + " " + m.SettingsRowResetLayoutDesc() + " layout sidebar panel terminal height 布局 尺寸",
			Render:   app.renderSettingRowResetLayout,
		},
		{
			ID:       "sound-enabled",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsSecNotifications() + " " + m.SettingsRowSoundEnabled() + " " + m.SettingsRowSoundEnabledDesc() + " sound audio chime notification 声音 提示音 通知",
			Render:   app.renderSettingRowSoundEnabled,
		},
		{
			ID:       "approval-policy",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsSecNotifications() + " " + m.SettingsRowApprovalBoundary() + " " + m.SettingsRowApprovalBoundaryDesc() + " approval boundary policy ask 审批 边界 策略",
			Render:   app.renderSettingRowApprovalPolicy,
		},
		{
			ID:       "peer-policy",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsSecPeerCollaboration() + " " + m.SettingsRowPeerPolicy() + " " + m.SettingsRowPeerPolicyDesc() + " peer collaboration policy off ambient read ask wake auto 多会话 协同 协作 策略 唤醒",
			Render:   app.renderSettingRowPeerPolicy,
		},
		{
			ID:       "peer-ambient",
			Page:     m.SettingsPageGeneral(),
			Keywords: m.SettingsPageGeneral() + " " + m.SettingsSecPeerCollaboration() + " " + m.SettingsRowPeerAmbient() + " " + m.SettingsRowPeerAmbientDesc() + " peer sibling context updates ambient delta injection awareness 无感 感知 变更 上下文 同步",
			Render:   app.renderSettingRowPeerAmbient,
		},
		{
			ID:       "theme",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsSecTheme() + " theme dark light zeron everforest gruvbox color 主题 外观",
			Render:   app.renderSettingBlockThemes,
		},
		{
			ID:       "statusbar",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsRowStatusbar() + " " + m.SettingsRowStatusbarDesc() + " statusbar minimal lualine hidden 状态栏",
			Render:   app.renderSettingRowStatusbar,
		},
		{
			ID:       "tabline",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsRowTabline() + " " + m.SettingsRowTablineDesc() + " tabline tabs 标签栏",
			Render:   app.renderSettingRowTabline,
		},
		{
			ID:       "inset-cards",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsRowInsetCards() + " " + m.SettingsRowInsetCardsDesc() + " inset card frame shell concentric 内嵌 卡片 圆角",
			Render:   app.renderSettingRowInsetCards,
		},
		{
			ID:       "sidebar-view",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsRowSidebarView() + " " + m.SettingsRowSidebarViewDesc() + " sidebar attention inbox projects status host harness recent group triage 侧栏 待办 项目 状态 主机 引擎 最近 分组",
			Render:   app.renderSettingRowSidebarView,
		},
		{
			ID:       "sidebar-sort",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsRowSidebarSort() + " " + m.SettingsRowSidebarSortDesc() + " sidebar sort updated created order 侧栏 排序 更新 创建",
			Render:   app.renderSettingRowSidebarSort,
		},
		{
			ID:       "diff-order",
			Page:     m.SettingsPageAppearance(),
			Keywords: m.SettingsPageAppearance() + " " + m.SettingsRowDiffOrder() + " " + m.SettingsRowDiffOrderDesc() + " diff smart alpha order 差异 排序 智能",
			Render:   app.renderSettingRowDiffOrder,
		},
		{
			ID:       "vim-mode",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsRowVimMode() + " " + m.SettingsRowVimModeDesc() + " vim modal mode normal insert hjkl colemak standard keyboard 模态 普通 模式 开关",
			Render:   app.renderSettingRowVimMode,
		},
		{
			ID:       "preset",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsRowPreset() + " " + m.SettingsRowPresetDesc() + " preset qwerty colemak hjkl neui keymap 键位 快捷键",
			Render:   app.renderSettingRowPreset,
		},
		{
			ID:       "match-mode",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsRowMatchMode() + " " + m.SettingsRowMatchModeDesc() + " logical physical scancode 逻辑 物理",
			Render:   app.renderSettingRowMatchMode,
		},
		{
			ID:       "submit-focus",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsRowSubmitFocus() + " " + m.SettingsRowSubmitFocusDesc() + " " + m.SettingsSubmitFocusTimeline() + " " + m.SettingsSubmitFocusComposer() + " submit focus timeline composer 发送 焦点",
			Render:   app.renderSettingRowSubmitFocus,
		},
		{
			ID:       "ime-mode",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsRowIMEMode() + " " + m.SettingsRowIMEModeDesc() + " ime input method cjk 输入法",
			Render:   app.renderSettingRowIMEMode,
		},
		{
			ID:       "config-reload",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsRowHotReload() + " " + m.SettingsRowConfigFiles() + " config.toml keymap.toml hooks.toml init.lua lua reload diagnostics 配置 重载 诊断 插件",
			Render:   app.renderSettingRowHotReload,
		},
		{
			ID:       "keymap-inspector",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsSecKeymapInspector() + " keymap bindings inspector effective shortcuts 键位 速查 快捷键",
			Render: func(c *ui.Context, spec ThemeSpec) {
				count := len(app.vim.EffectiveBindings())
				renderSettingsRow(c, "search-keymap-inspector", m.SettingsSecKeymapInspector(), m.SettingsKeymapSearchSummary(count), func() {
					if ui.Button(c.Key("btn-search-goto-keymap"), m.SettingsGotoKeymapBtn()).
						Padding(5, 12).
						Clicked() {
						app.selectSettingsPage(settingsPageShortcuts)
					}
				})
			},
		},
		{
			ID:       "projects",
			Page:     m.SettingsPageProjects(),
			Keywords: m.SettingsPageProjects() + " " + m.SettingsPageProjectsDesc() + " project repository git folder open 项目 仓库 文件夹",
			Render: func(c *ui.Context, spec ThemeSpec) {
				renderSettingsRow(c, "search-projects", m.SettingsPageProjects(), m.SettingsPageProjectsDesc(), func() {
					if ui.PrimaryButton(c.Key("btn-search-add-proj"), m.SettingsProjectsAddBtn()).
						Padding(5, 12).
						Clicked() {
						app.openProjectModal(false)
					}
				})
			},
		},
		{
			ID:       "hosts",
			Page:     m.SettingsPageHosts(),
			Keywords: m.SettingsPageHosts() + " " + m.SettingsPageHostsDesc() + " host remote ssh wss relay qr pairing pin device 主机 配对 二维码",
			Render: func(c *ui.Context, spec ThemeSpec) {
				renderSettingsRow(c, "search-hosts", m.SettingsPageHosts(), m.SettingsPageHostsDesc(), func() {
					if ui.Button(c.Key("btn-search-goto-hosts"), m.SettingsPageHosts()+" →").
						Padding(5, 12).
						Clicked() {
						app.selectSettingsPage(settingsPageHosts)
					}
				})
			},
		},
		{
			ID:       "about",
			Page:     m.SettingsPageAbout(),
			Keywords: m.SettingsPageAbout() + " " + m.SettingsPageAboutDesc() + " about version protocol runtime go platform 关于 版本 协议",
			Render: func(c *ui.Context, spec ThemeSpec) {
				renderSettingsRow(c, "search-about", m.SettingsAboutApp(), "v"+desktopAppVersion+" · "+protocol.SchemaVersion, func() {
					if ui.Button(c.Key("btn-search-goto-about"), m.SettingsPageAbout()+" →").
						Padding(5, 12).
						Clicked() {
						app.selectSettingsPage(settingsPageAbout)
					}
				})
			},
		},
	}
}

func (app *App) renderSettingsSearchResults(c *ui.Context, spec ThemeSpec, query string) {
	t := c.Theme()
	m := app.msgs()
	ql := strings.ToLower(query)

	var matched []settingsSearchEntry
	for _, entry := range app.settingsSearchCatalog() {
		if strings.Contains(strings.ToLower(entry.Keywords), ql) {
			matched = append(matched, entry)
		}
	}

	renderSettingsPageHeader(c, m.SettingsSearchResultsTitle(), m.SettingsSearchResultsSubtitle(query), func() {
		if ui.Button(c.Key("btn-search-results-clear"), m.SettingsSearchClear()).
			Padding(5, 12).
			Clicked() {
			app.settingsQuery = ""
		}
	})

	if len(matched) == 0 {
		renderSettingsGroup(c, "search-empty", func() {
			ui.Column(c).FillWidth().Center().Padding(28, 20).Gap(10).Children(func() {
				ui.Text(c, m.SettingsSearchEmpty(query)).FontSize(13).TextColor(t.TextMuted)
				if ui.Button(c.Key("btn-search-empty-clear"), m.SettingsSearchClear()).
					Padding(5, 12).
					Clicked() {
					app.settingsQuery = ""
				}
			})
		})
		return
	}

	renderSettingsGroup(c, "search-results", func() {
		for i, entry := range matched {
			if i > 0 {
				renderSettingsRule(c)
			}
			entry.Render(c, spec)
		}
	})
}

// -----------------------------------------------------------------------------
// Page 1: General
// -----------------------------------------------------------------------------

func (app *App) renderSettingsGeneralPage(c *ui.Context, spec ThemeSpec) {
	m := app.msgs()
	renderSettingsPageHeader(c, m.SettingsPageGeneral(), m.SettingsPageGeneralDesc(), nil)

	renderSettingsSection(c, "language", m.SettingsSecLanguage(), m.SettingsSecLanguageHint(), func() {
		renderSettingsGroup(c, "language", func() {
			app.renderSettingRowLanguage(c, spec)
		})
	})

	renderSettingsSection(c, "session-defaults", m.SettingsSecSessionDefaults(), m.SettingsSecSessionDefaultsHint(), func() {
		renderSettingsGroup(c, "session-defaults", func() {
			app.renderSettingRowDefaultHarness(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowDefaultEnvMode(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowVimMode(c, spec)
		})
	})

	renderSettingsSection(c, "external-tools", m.SettingsSecExternalTools(), "", func() {
		renderSettingsGroup(c, "external-tools", func() {
			app.renderSettingRowEditorPreset(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowEditorCmd(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowResetLayout(c, spec)
		})
	})

	renderSettingsSection(c, "notifications", m.SettingsSecNotifications(), "", func() {
		renderSettingsGroup(c, "notifications", func() {
			app.renderSettingRowSoundEnabled(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowApprovalPolicy(c, spec)
		})
	})

	renderSettingsSection(c, "peer-collaboration", m.SettingsSecPeerCollaboration(), m.SettingsSecPeerCollaborationHint(), func() {
		renderSettingsGroup(c, "peer-collaboration", func() {
			app.renderSettingRowPeerPolicy(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowPeerAmbient(c, spec)
		})
	})
}

func (app *App) renderSettingRowPeerPolicy(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	reg := app.vim.Registry()
	selected := string(app.PeerPolicyMode())
	options := []struct {
		ID    string
		Label string
		Desc  string
	}{
		{
			ID:    string(protocol.PeerPolicyOff),
			Label: m.SettingsPeerPolicyOff(),
			Desc:  m.SettingsPeerPolicyOffDesc(),
		},
		{
			ID:    string(protocol.PeerPolicyAmbientRead),
			Label: m.SettingsPeerPolicyAmbientRead(),
			Desc:  m.SettingsPeerPolicyAmbientReadDesc(),
		},
		{
			ID:    string(protocol.PeerPolicyAskOnWake),
			Label: m.SettingsPeerPolicyAskOnWake(),
			Desc:  m.SettingsPeerPolicyAskOnWakeDesc(),
		},
		{
			ID:    string(protocol.PeerPolicyAutoCollaborate),
			Label: m.SettingsPeerPolicyAutoCollaborate(),
			Desc:  m.SettingsPeerPolicyAutoCollaborateDesc(),
		},
	}

	ui.Column(c.Key("settings-row-peer-policy")).
		FillWidth().
		Padding(Space3, Space4).
		Gap(SpaceSnug).
		Children(func() {
			ui.Column(c).FillWidth().Gap(SpaceHair).Children(func() {
				ui.Text(c, m.SettingsRowPeerPolicy()).FontSize(13).Bold().TextColor(t.Text)
				ui.Text(c, m.SettingsRowPeerPolicyDesc()).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Column(c.Key("seg-peer-policy")).
				Role(ui.RoleRadioGroup).
				Label(m.SettingsRowPeerPolicy()).
				FillWidth().
				Gap(SpaceTight).
				Children(func() {
					for _, opt := range options {
						opt := opt
						active := opt.ID == selected
						card := ui.Row(c.Key("seg-peer-policy-"+opt.ID)).
							Role(ui.RoleRadio).
							Checked(active).
							Label(opt.Label).
							Focusable().
							FillWidth().
							AlignItems(ui.Start).
							Padding(SpaceSnug, Space3).
							Gap(SpaceSnug).
							Radius(RadiusLG).
							Cursor(ui.CursorPointer).
							Transition(transitionInteractiveColors())
						if active {
							card.Background(t.SurfaceHover).Border(1, t.Accent)
						} else if card.Hovered() {
							card.Background(t.SurfaceHover.Alpha(0.55)).Border(1, t.Border)
						} else {
							card.Background(t.Background).Border(1, spec.Tokens.HairlineBorder)
						}
						if card.Clicked() && !active {
							_ = reg.Execute(actionPeerSetPolicy, map[string]string{"policy": opt.ID})
						}
						card.Children(func() {
							ui.Box(c).Size(16, 18).Shrink(0).Center().AccessHidden(true).Children(func() {
								dot := ui.Box(c).
									Size(14, 14).
									Radius(RadiusPill).
									Center().
									AccessHidden(true)
								if active {
									dot.Border(1.5, t.Accent)
								} else {
									dot.Border(1.25, t.TextMuted.Alpha(0.55))
								}
								dot.Children(func() {
									if active {
										ui.Box(c).
											Size(6, 6).
											Radius(RadiusPill).
											Background(t.Accent).
											AccessHidden(true)
									}
								})
							})
							ui.Column(c).Grow(1).MinWidth(0).Gap(SpaceHair).Children(func() {
								title := ui.Text(c, opt.Label).
									FontSize(13).
									TextColor(t.Text)
								if active {
									title.Bold()
								}
								ui.Text(c, opt.Desc).
									FontSize(11.5).
									TextColor(t.TextMuted)
							})
						})
					}
				})
		})
}

func (app *App) renderSettingRowPeerAmbient(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	reg := app.vim.Registry()
	policyOff := app.PeerPolicyMode() == protocol.PeerPolicyOff
	val := app.PeerAmbientMode() == protocol.PeerAmbientDelta
	renderSettingsRow(c, "peer-ambient", m.SettingsRowPeerAmbient(), m.SettingsRowPeerAmbientDesc(), func() {
		sw := ui.Switch(c.Key("switch-settings-peer-ambient"), &val).
			Label(m.SettingsRowPeerAmbient()).
			Disabled(policyOff)
		if !policyOff && sw.Changed() {
			next := string(protocol.PeerAmbientOff)
			if val {
				next = string(protocol.PeerAmbientDelta)
			}
			_ = reg.Execute(actionPeerSetPolicy, map[string]string{"ambient": next})
		}
	})
}

func (app *App) renderSettingRowSoundEnabled(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	val := app.soundConfig.Enabled
	renderSettingsRow(c, "sound-enabled", m.SettingsRowSoundEnabled(), m.SettingsRowSoundEnabledDesc(), func() {
		sw := ui.Switch(c.Key("switch-settings-sound"), &val).
			Label(m.SettingsRowSoundEnabled())
		if sw.Changed() {
			app.setSoundEnabledPreference(val)
		}
	})
}

func (app *App) renderSettingRowApprovalPolicy(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "approval-policy", m.SettingsRowApprovalBoundary(), m.SettingsRowApprovalBoundaryDesc(), func() {
		renderSegmentedControl(c, "approval-mode", []segmentedOption{
			{ID: "boundary", Label: m.SettingsApprovalBoundaryMode()},
			{ID: "ask_all", Label: m.SettingsApprovalAskAllMode()},
		}, app.approvalMode, func(next string) {
			app.setApprovalModePreference(next)
		})
	})
}

func (app *App) renderSettingRowLanguage(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	selected := "auto"
	if app.localeOverride == "en-US" {
		selected = "en-US"
	} else if app.localeOverride == "zh-CN" {
		selected = "zh-CN"
	}
	renderSettingsRow(c, "language", m.SettingsRowLanguage(), m.SettingsRowLanguageDesc(), func() {
		renderSegmentedControl(c, "lang", []segmentedOption{
			{ID: "auto", Label: m.SettingsLangAuto()},
			{ID: "en-US", Label: m.SettingsLangEn()},
			{ID: "zh-CN", Label: m.SettingsLangZh()},
		}, selected, func(next string) {
			app.setLanguagePreference(next)
		})
	})
}

func (app *App) renderSettingRowDefaultHarness(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	selected := strings.TrimSpace(app.defaultHarness)
	opts := []segmentedOption{
		{ID: "", Label: m.SettingsHarnessAuto()},
		{ID: string(protocol.HarnessCodex), Label: string(protocol.HarnessCodex)},
		{ID: string(protocol.HarnessOMP), Label: string(protocol.HarnessOMP)},
		{ID: string(protocol.HarnessOpenCode), Label: string(protocol.HarnessOpenCode)},
		{ID: string(protocol.HarnessAntigravity), Label: string(protocol.HarnessAntigravity)},
	}
	renderSettingsRow(c, "default-harness", m.SettingsRowDefaultHarness(), m.SettingsRowDefaultHarnessDesc(), func() {
		renderSegmentedControl(c, "default-harness", opts, selected, func(next string) {
			app.setDefaultHarnessPreference(next)
		})
	})
}

func (app *App) renderSettingRowDefaultEnvMode(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	selected := normalizeEnvMode(app.envMode)
	opts := []segmentedOption{
		{ID: "local", Label: m.EnvModeLocal()},
		{ID: "worktree", Label: m.EnvModeWorktree()},
	}
	renderSettingsRow(c, "default-env-mode", m.SettingsRowDefaultEnvMode(), m.SettingsRowDefaultEnvModeDesc(), func() {
		renderSegmentedControl(c, "default-env-mode", opts, selected, func(next string) {
			app.setDefaultEnvModePreference(next)
		})
	})
}

func (app *App) renderSettingRowEditorPreset(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	cur := strings.ToLower(app.EditorDisplayName())
	presets := []segmentedOption{
		{ID: "nvim", Label: "nvim"},
		{ID: "cursor", Label: "cursor"},
		{ID: "code", Label: "code"},
		{ID: "zed", Label: "zed"},
		{ID: "hx", Label: "hx"},
	}
	renderSettingsRow(c, "editor-preset", m.SettingsRowEditorPreset(), m.SettingsRowEditorPresetDesc(), func() {
		renderSegmentedControl(c, "editor-preset", presets, cur, func(next string) {
			app.setEditorPreference(next)
		})
	})
}

func (app *App) renderSettingRowEditorCmd(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	if app.editorCmdDraft == "" && app.editorCmd != "" {
		app.editorCmdDraft = app.editorCmd
	}
	renderSettingsRow(c, "editor-cmd", m.SettingsRowEditorCmd(), m.SettingsRowEditorCmdDesc(), func() {
		ui.TextInput(c.Key("settings-editor-cmd-input"), &app.editorCmdDraft).
			Label(m.SettingsRowEditorCmd()).
			Width(220).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					app.editorCmdDraft = k.Text()
					app.setEditorPreference(app.editorCmdDraft)
					return true
				}
				return false
			})
		dirty := strings.TrimSpace(app.editorCmdDraft) != "" && strings.TrimSpace(app.editorCmdDraft) != strings.TrimSpace(app.editorCmd)
		if ui.Button(c.Key("btn-settings-editor-save"), m.SettingsEditorApply()).
			Disabled(!dirty).
			KeepFocus().
			Padding(4, 10).
			Clicked() && dirty {
			app.setEditorPreference(app.editorCmdDraft)
		}
	})
}

func (app *App) renderSettingRowResetLayout(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "reset-layout", m.SettingsRowResetLayout(), m.SettingsRowResetLayoutDesc(), func() {
		if ui.Button(c.Key("btn-settings-reset-layout"), m.SettingsResetLayoutBtn()).
			KeepFocus().
			Padding(4, 12).
			Clicked() {
			app.resetLayoutPreferences()
		}
	})
}

// -----------------------------------------------------------------------------
// Page 2: Appearance
// -----------------------------------------------------------------------------

func (app *App) renderSettingsAppearancePage(c *ui.Context, spec ThemeSpec) {
	m := app.msgs()
	renderSettingsPageHeader(c, m.SettingsPageAppearance(), m.SettingsPageAppearanceDesc(), nil)

	renderSettingsSection(c, "theme", m.SettingsSecTheme(), m.SettingsSecThemeHint(), func() {
		renderSettingsGroup(c, "theme", func() {
			app.renderSettingBlockThemes(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowCustomThemes(c, spec)
		})
	})

	renderSettingsSection(c, "chrome", m.SettingsSecChrome(), "", func() {
		renderSettingsGroup(c, "chrome", func() {
			app.renderSettingRowStatusbar(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowTabline(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowInsetCards(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowSidebarView(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowSidebarSort(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowDiffOrder(c, spec)
		})
	})
}

func (app *App) renderSettingBlockThemes(c *ui.Context, spec ThemeSpec) {
	builtins := BuiltinThemes()
	curName := app.currentTheme().Name
	// Order 3x2 grid: [T3 Dark, T3 Light] / [Zeron Dark, Zeron Light] / [Everforest, Gruvbox]
	ordered := make([]ThemeSpec, 0, len(builtins))
	byName := map[string]ThemeSpec{}
	for _, b := range builtins {
		byName[b.Name] = b
	}
	for _, name := range []string{"T3 Dark", "T3 Light", "Zeron Dark", "Zeron Light", "Everforest", "Gruvbox"} {
		if th, ok := byName[name]; ok {
			ordered = append(ordered, th)
		}
	}

	ui.Column(c.Key("settings-theme-grid")).FillWidth().Padding(14, 16).Gap(10).Children(func() {
		for rowStart := 0; rowStart < len(ordered); rowStart += 2 {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				for j := rowStart; j < min(rowStart+2, len(ordered)); j++ {
					th := ordered[j]
					app.renderThemeSwatchTile(c, spec, th, strings.EqualFold(curName, th.Name))
				}
			})
		}
	})
}

func (app *App) renderThemeSwatchTile(c *ui.Context, _ ThemeSpec, preview ThemeSpec, selected bool) {
	t := c.Theme()
	tile := ui.Column(c.Key("settings-theme-tile-"+preview.Name)).
		Role(ui.RoleRadio).
		Checked(selected).
		Label(preview.Name).
		Focusable().
		Grow(1).
		MinHeight(64).
		Padding(10, 12).
		Gap(8).
		Radius(8).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())
	if selected {
		tile.Background(t.SurfaceHover).Border(1, t.Accent)
	} else {
		tile.Background(t.Background).Border(1, t.Border)
	}
	if tile.Clicked() {
		app.setThemePreference(preview.Name)
	}
	tile.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(14, 14).Radius(999).Background(preview.UI.Background).Border(1, t.Border)
				ui.Box(c).Size(14, 14).Radius(999).Background(preview.UI.Surface).Border(1, t.Border)
				ui.Box(c).Size(14, 14).Radius(999).Background(preview.UI.Accent).Border(1, t.Border)
			})
			ui.Spacer(c)
			if selected {
				ui.Text(c, "✓").FontSize(12).Bold().TextColor(t.Accent)
			}
		})
		nameTxt := ui.Text(c, preview.Name).
			FontSize(13).
			SingleLine().
			TextColor(t.Text)
		if selected {
			nameTxt.Bold()
		}
	})
}

func (app *App) renderSettingRowCustomThemes(c *ui.Context, _ ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	var customNames []string
	builtins := BuiltinThemes()
	if len(app.themes) > len(builtins) {
		for _, th := range app.themes[len(builtins):] {
			customNames = append(customNames, th.Name)
		}
	}
	renderSettingsRow(c, "custom-themes", m.SettingsRowCustomThemes(), m.SettingsRowCustomThemesDesc(), func() {
		if len(customNames) == 0 {
			ui.Text(c, m.SettingsCustomThemesNone()).FontSize(12).TextColor(t.TextMuted)
		} else {
			curName := app.currentTheme().Name
			opts := make([]segmentedOption, 0, len(customNames))
			for _, cn := range customNames {
				opts = append(opts, segmentedOption{ID: cn, Label: cn})
			}
			renderSegmentedControl(c, "custom-theme", opts, curName, func(next string) {
				app.setThemePreference(next)
			})
		}
		if ui.Button(c.Key("btn-settings-rescan-themes"), m.SettingsRescanThemesBtn()).
			KeepFocus().
			Padding(4, 10).
			Clicked() {
			app.ReloadConfigs()
		}
	})
}

func (app *App) renderSettingRowStatusbar(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "statusbar", m.SettingsRowStatusbar(), m.SettingsRowStatusbarDesc(), func() {
		renderSegmentedControl(c, "statusbar", []segmentedOption{
			{ID: "minimal", Label: m.SettingsStatusbarMinimal()},
			{ID: "lualine", Label: m.SettingsStatusbarLualine()},
			{ID: "hidden", Label: m.SettingsStatusbarHidden()},
		}, app.statusbarStyle, func(next string) {
			app.setStatusbarPreference(next)
		})
	})
}

func (app *App) renderSettingRowTabline(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	val := app.showTabline
	renderSettingsRow(c, "tabline", m.SettingsRowTabline(), m.SettingsRowTablineDesc(), func() {
		sw := ui.Switch(c.Key("switch-settings-tabline"), &val).
			Label(m.SettingsRowTabline())
		if sw.Changed() {
			app.setShowTablinePreference(val)
		}
	})
}

func (app *App) renderSettingRowInsetCards(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	val := app.insetCards
	renderSettingsRow(c, "inset-cards", m.SettingsRowInsetCards(), m.SettingsRowInsetCardsDesc(), func() {
		sw := ui.Switch(c.Key("switch-settings-inset-cards"), &val).
			Label(m.SettingsRowInsetCards())
		if sw.Changed() {
			app.setInsetCardsPreference(val)
		}
	})
}

func (app *App) renderSettingRowSidebarView(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	modes := client.AllSidebarGroupModes()
	opts := make([]segmentedOption, 0, len(modes))
	for _, mode := range modes {
		opts = append(opts, segmentedOption{
			ID:    string(mode),
			Label: app.localizedSidebarGroupMode(mode),
		})
	}
	renderSettingsRow(c, "sidebar-view", m.SettingsRowSidebarView(), m.SettingsRowSidebarViewDesc(), func() {
		renderSegmentedControl(c, "sidebar-view", opts, string(client.NormalizeSidebarGroupMode(app.sidebarView)), func(next string) {
			app.setSidebarViewPreference(next)
		})
	})
}

func (app *App) renderSettingRowSidebarSort(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	orders := client.AllSidebarSortOrders()
	opts := make([]segmentedOption, 0, len(orders))
	for _, order := range orders {
		opts = append(opts, segmentedOption{
			ID:    string(order),
			Label: app.localizedSidebarSortOrder(order),
		})
	}
	renderSettingsRow(c, "sidebar-sort", m.SettingsRowSidebarSort(), m.SettingsRowSidebarSortDesc(), func() {
		renderSegmentedControl(c, "sidebar-sort", opts, string(client.NormalizeSidebarSortOrder(app.sidebarSort)), func(next string) {
			app.setSidebarSortPreference(next)
		})
	})
}

func (app *App) renderSettingRowDiffOrder(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "diff-order", m.SettingsRowDiffOrder(), m.SettingsRowDiffOrderDesc(), func() {
		renderSegmentedControl(c, "diff-order", []segmentedOption{
			{ID: DiffOrderSmart, Label: m.DiffOrderSmart()},
			{ID: DiffOrderAlpha, Label: m.DiffOrderAlpha()},
		}, app.diffOrderMode, func(next string) {
			app.setDiffOrderPreference(next)
		})
	})
}

// -----------------------------------------------------------------------------
// Page 3: Shortcuts & Input
// -----------------------------------------------------------------------------

func (app *App) renderSettingsShortcutsPage(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	renderSettingsPageHeader(c, m.SettingsPageShortcuts(), m.SettingsPageShortcutsDesc(), nil)

	renderSettingsSection(c, "keymap", m.SettingsSecKeymap(), "", func() {
		renderSettingsGroup(c, "keymap", func() {
			app.renderSettingRowVimMode(c, spec)
			renderSettingsRule(c)
			if app.vimEnabled {
				app.renderSettingRowPreset(c, spec)
				renderSettingsRule(c)
				app.renderSettingRowMatchMode(c, spec)
				renderSettingsRule(c)
				renderSettingsRow(c, "submit-key", m.SettingsRowSubmitKey(), m.SettingsRowSubmitKeyDesc(), func() {
					ui.Text(c, m.SettingsSubmitKeyValue()).FontSize(12).TextColor(t.TextMuted)
				})
				renderSettingsRule(c)
				app.renderSettingRowSubmitFocus(c, spec)
			} else {
				renderSettingsRow(c, "submit-key", m.SettingsRowSubmitKey(), m.SettingsRowSubmitKeyDesc(), func() {
					ui.Text(c, m.SettingsSubmitKeyValue()).FontSize(12).TextColor(t.TextMuted)
				})
			}
		})
	})

	if !app.vimEnabled {
		renderSettingsSection(c, "standard-shortcuts", m.SettingsSecStandardShortcuts(), "", func() {
			renderSettingsGroup(c, "standard-shortcuts", func() {
				ui.Column(c.Key("settings-standard-shortcuts-body")).
					FillWidth().
					Padding(14, 16).
					Transition(transitionDisclosureBody()).
					Children(func() {
						ui.Text(c, m.SettingsStandardModeSummary()).
							FontSize(12).
							TextColor(t.TextMuted)
					})
			})
		})
	}

	if app.vimEnabled {
		renderSettingsSection(c, "ime", m.SettingsSecIME(), "", func() {
			renderSettingsGroup(c, "ime", func() {
				app.renderSettingRowIMEMode(c, spec)
			})
		})
	}

	renderSettingsSection(c, "config-diag", m.SettingsSecConfig(), "", func() {
		renderSettingsGroup(c, "config-diag", func() {
			app.renderSettingRowHotReload(c, spec)
			renderSettingsRule(c)
			app.renderSettingRowConfigFiles(c, spec)
			if len(app.diagnostics) > 0 {
				renderSettingsRule(c)
				app.renderSettingBlockDiagnostics(c, spec)
			}
		})
	})

	if app.vimEnabled {
		renderSettingsSection(c, "keymap-inspector", m.SettingsSecKeymapInspector(), "", func() {
			renderSettingsGroup(c, "keymap-inspector", func() {
				app.renderSettingBlockKeymapInspector(c, spec)
			})
		})
	}
}

func (app *App) renderSettingRowVimMode(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	val := app.vimEnabled
	renderSettingsRow(c, "vim-mode", m.SettingsRowVimMode(), m.SettingsRowVimModeDesc(), func() {
		sw := ui.Switch(c.Key("switch-settings-vim-mode"), &val).
			Label(m.SettingsRowVimMode())
		if sw.Changed() {
			app.setVimModePreference(val)
		}
	})
}

func (app *App) renderSettingRowPreset(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "preset", m.SettingsRowPreset(), m.SettingsRowPresetDesc(), func() {
		renderSegmentedControl(c, "preset", []segmentedOption{
			{ID: string(vim.PresetQwertyHJKL), Label: string(vim.PresetQwertyHJKL)},
			{ID: string(vim.PresetColemakNEUI), Label: string(vim.PresetColemakNEUI)},
		}, string(app.vim.Preset()), func(next string) {
			app.setPresetPreference(vim.Preset(next))
		})
	})
}

func (app *App) renderSettingRowMatchMode(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "match-mode", m.SettingsRowMatchMode(), m.SettingsRowMatchModeDesc(), func() {
		renderSegmentedControl(c, "match-mode", []segmentedOption{
			{ID: string(vim.MatchLogical), Label: m.SettingsMatchLogical()},
			{ID: string(vim.MatchPhysical), Label: m.SettingsMatchPhysical()},
		}, string(app.vim.MatchMode()), func(next string) {
			app.setMatchModePreference(vim.MatchMode(next))
		})
	})
}

func (app *App) renderSettingRowSubmitFocus(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	cur := app.submitFocus
	if cur != "composer" {
		cur = "timeline"
	}
	renderSettingsRow(c, "submit-focus", m.SettingsRowSubmitFocus(), m.SettingsRowSubmitFocusDesc(), func() {
		renderSegmentedControl(c, "submit-focus", []segmentedOption{
			{ID: "timeline", Label: m.SettingsSubmitFocusTimeline()},
			{ID: "composer", Label: m.SettingsSubmitFocusComposer()},
		}, cur, func(next string) {
			app.setSubmitFocusPreference(next)
		})
	})
}

func (app *App) renderSettingRowIMEMode(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "ime-mode", m.SettingsRowIMEMode(), m.SettingsRowIMEModeDesc(), func() {
		renderSegmentedControl(c, "ime-mode", []segmentedOption{
			{ID: "remember", Label: m.SettingsIMERemember()},
			{ID: "off_on_normal", Label: m.SettingsIMEOffOnNormal()},
			{ID: "always_off", Label: m.SettingsIMEAlwaysOff()},
		}, app.imeMode, func(next string) {
			app.setIMEModePreference(next)
		})
	})
}

func (app *App) renderSettingRowHotReload(c *ui.Context, spec ThemeSpec) {
	m := app.msgs()
	statusText := m.SettingsHotReloadOK()
	statusCol := spec.BadgeSuccess
	if len(app.diagnostics) > 0 {
		statusText = m.SettingsHotReloadErrors(len(app.diagnostics))
		statusCol = spec.BadgeWarning
	}
	renderSettingsRow(c, "hot-reload", m.SettingsRowHotReload(), "", func() {
		ui.Text(c, statusText).
			FontSize(11).
			Bold().
			TextColor(statusCol).
			Background(statusCol.Alpha(0.14)).
			Padding(3, 8).
			Radius(999)
		if ui.Button(c.Key("btn-settings-reload-now"), m.SettingsReloadNowBtn()).
			KeepFocus().
			Padding(4, 10).
			Clicked() {
			app.ReloadConfigs()
		}
	})
}

func (app *App) renderSettingRowConfigFiles(c *ui.Context, _ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow(c, "config-files", m.SettingsRowConfigFiles(), m.SettingsRowConfigFilesDesc(), func() {
		for _, fname := range []string{"config.toml", "keymap.toml", "hooks.toml", "init.lua"} {
			fname := fname
			if ui.Button(c.Key("btn-open-cfg-"+fname), fname).
				KeepFocus().
				Padding(4, 10).
				Clicked() {
				targetPath := app.ensureConfigFileTemplate(fname)
				_ = app.OpenInEditor(targetPath, 1)
			}
		}
	})
}

func formatBindingTarget(eb vim.EffectiveBinding) string {
	if eb.ActionID != "" {
		return eb.ActionID
	}
	if len(eb.Pipeline) > 0 {
		steps := make([]string, 0, len(eb.Pipeline))
		for _, st := range eb.Pipeline {
			if st.Action != "" {
				steps = append(steps, st.Action)
			}
		}
		if len(steps) > 0 {
			return strings.Join(steps, " → ")
		}
	}
	if eb.RHS != "" {
		if eb.Remap {
			return "remap → " + eb.RHS
		}
		return "→ " + eb.RHS
	}
	return "—"
}

func (app *App) keymapSourceBadge(spec ThemeSpec, src vim.BindingSource) (string, ui.Color) {
	m := app.msgs()
	switch src {
	case vim.SourcePreset:
		return m.SettingsKeymapSourcePreset(), spec.UI.TextMuted
	case vim.SourceTOML:
		return m.SettingsKeymapSourceTOML(), spec.BadgeSuccess
	case vim.SourcePlugin:
		return m.SettingsKeymapSourcePlugin(), spec.StatusVisual
	case vim.SourceApp:
		return m.SettingsKeymapSourceApp(), spec.UI.Accent
	default:
		return m.SettingsKeymapSourceApp(), spec.UI.Accent
	}
}

func (app *App) renderSettingBlockKeymapInspector(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()

	allBindings := app.vim.EffectiveBindings()
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(app.keymapFilter)))

	type inspectorRow struct {
		eb      vim.EffectiveBinding
		scope   string
		target  string
		desc    string
		srcText string
		srcCol  ui.Color
	}

	filtered := make([]inspectorRow, 0, len(allBindings))
	for _, eb := range allBindings {
		ctxLocalized := app.localizedContextName(eb.Context)
		scope := fmt.Sprintf("%s · %s", eb.Mode, ctxLocalized)
		target := formatBindingTarget(eb)
		desc := eb.Description
		if eb.ActionID != "" {
			desc = app.localizedActionDesc(eb.ActionID, eb.Description)
		}
		srcText, srcCol := app.keymapSourceBadge(spec, eb.Source)

		if len(tokens) > 0 {
			haystack := strings.ToLower(strings.Join([]string{
				string(eb.Mode),
				string(eb.Context),
				ctxLocalized,
				eb.Sequence,
				eb.ActionID,
				target,
				eb.RHS,
				eb.Description,
				desc,
				string(eb.Source),
				srcText,
			}, " "))
			matched := true
			for _, tok := range tokens {
				if !strings.Contains(haystack, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}

		filtered = append(filtered, inspectorRow{
			eb:      eb,
			scope:   scope,
			target:  target,
			desc:    desc,
			srcText: srcText,
			srcCol:  srcCol,
		})
	}

	ui.Column(c.Key("settings-keymap-inspector-block")).FillWidth().Children(func() {
		// Top Filter Input Row
		ui.Row(c.Key("settings-keymap-filter-row")).
			FillWidth().
			Padding(10, 14).
			Gap(8).
			AlignItems(ui.Center).
			Children(func() {
				ui.TextInput(c.Key("settings-keymap-filter"), &app.keymapFilter).
					Bind(&app.keymapFilterHandle).
					Placeholder(m.SettingsKeymapFilterPlaceholder()).
					Label(m.SettingsKeymapFilterPlaceholder()).
					Grow(1).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							if strings.TrimSpace(app.keymapFilter) != "" {
								app.keymapFilter = ""
								k.SetText("")
							} else {
								app.modalRootHandle.Focus(c)
							}
							return true
						}
						return false
					})
				if strings.TrimSpace(app.keymapFilter) != "" {
					if ui.Button(c.Key("btn-keymap-filter-clear"), "✕").
						Label(m.SettingsSearchClear()).
						KeepFocus().
						Padding(3, 6).
						Clicked() {
						app.keymapFilter = ""
					}
				}
			})

		renderSettingsRule(c)

		// Four-Column Header
		ui.Row(c.Key("settings-keymap-header")).
			FillWidth().
			Padding(8, 14).
			Gap(10).
			AlignItems(ui.Center).
			Background(spec.SidebarBg).
			Children(func() {
				ui.Text(c, m.SettingsKeymapColContext()).
					FontSize(11).
					Bold().
					Width(152).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColKeys()).
					FontSize(11).
					Bold().
					Width(124).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColAction()).
					FontSize(11).
					Bold().
					Grow(1).
					MinWidth(0).
					SingleLine().
					TextColor(t.TextMuted)
				ui.Text(c, m.SettingsKeymapColSource()).
					FontSize(11).
					Bold().
					Width(92).
					SingleLine().
					TextColor(t.TextMuted)
			})

		if len(filtered) == 0 {
			renderSettingsRule(c)
			ui.Column(c.Key("settings-keymap-empty")).
				FillWidth().
				Center().
				Padding(20, 14).
				Children(func() {
					ui.Text(c, m.SettingsSearchEmpty(app.keymapFilter)).
						FontSize(12).
						TextColor(t.TextMuted)
				})
			return
		}

		for i, r := range filtered {
			renderSettingsRule(c)
			rowKey := fmt.Sprintf("keymap-row-%d-%s-%s-%s", i, r.eb.Mode, r.eb.Context, r.eb.Sequence)
			ui.Row(c.Key(rowKey)).
				FillWidth().
				Padding(7, 14).
				Gap(10).
				AlignItems(ui.Center).
				Children(func() {
					// Column 1: Scope (Mode · Context)
					ui.Box(c).Width(152).MinWidth(0).Children(func() {
						ui.Text(c, r.scope).
							FontSize(11).
							SingleLine().
							TruncateMiddle().
							TextColor(t.TextMuted)
					})

					// Column 2: Keys
					ui.Row(c).Width(124).MinWidth(0).AlignItems(ui.Center).Children(func() {
						ui.Text(c, r.eb.Sequence).
							FontSize(11).
							Bold().
							SingleLine().
							TruncateMiddle().
							Tooltip(r.eb.Sequence).
							TextColor(t.Accent).
							Background(t.Accent.Alpha(0.14)).
							Padding(2, 6).
							Radius(4)
					})

					// Column 3: Action / Target + Description
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, r.target).
							FontSize(12).
							Bold().
							SingleLine().
							TruncateMiddle().
							Tooltip(r.target).
							TextColor(t.Text)
						if r.desc != "" && r.desc != r.target {
							ui.Text(c, r.desc).
								FontSize(11).
								SingleLine().
								TruncateMiddle().
								TextColor(t.TextMuted)
						}
					})

					// Column 4: Source Badge
					ui.Row(c).Width(92).MinWidth(0).AlignItems(ui.Center).Children(func() {
						ui.Text(c, r.srcText).
							FontSize(10).
							Bold().
							SingleLine().
							TruncateMiddle().
							TextColor(r.srcCol).
							Background(spec.SidebarBg).
							Border(1, t.Border).
							Padding(2, 7).
							Radius(999)
					})
				})
		}
	})
}

func (app *App) renderSettingBlockDiagnostics(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	ui.Column(c.Key("settings-diag-list")).FillWidth().Padding(12, 16).Gap(8).Children(func() {
		ui.Text(c, m.SettingsRowDiagnostics()).FontSize(12).Bold().TextColor(t.TextMuted)
		for i, d := range app.diagnostics {
			d := d
			base := filepath.Base(d.File)
			if base == "" || base == "." {
				base = d.File
			}
			ui.Row(c.Key(fmt.Sprintf("settings-diag-%d", i))).
				Role(ui.RoleAlert).
				FillWidth().
				Padding(8, 10).
				Gap(8).
				AlignItems(ui.Center).
				Background(spec.BadgeWarning.Alpha(0.12)).
				Border(1, spec.BadgeWarning.Alpha(0.50)).
				Radius(8).
				Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, fmt.Sprintf("%s:%d:%d (%s)", base, max(1, d.Line), max(1, d.Column), d.Code)).
							FontSize(11).
							Bold().
							TextColor(t.Text)
						ui.Text(c, d.Message).FontSize(12).TextColor(t.Text)
					})
					if ui.Button(c.Key(fmt.Sprintf("btn-settings-diag-open-%d", i)), m.DiagOpenEditor(app.EditorDisplayName(), max(1, d.Line))).
						KeepFocus().
						Padding(3, 8).
						Clicked() {
						target := d.File
						if target != "" && !filepath.IsAbs(target) && app.homeDir != "" {
							target = filepath.Join(app.homeDir, target)
						}
						_ = app.OpenInEditor(target, max(1, d.Line))
					}
				})
		}
	})
}

// -----------------------------------------------------------------------------
// Page 4: Projects
// -----------------------------------------------------------------------------

func (app *App) renderSettingsProjectsPage(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	renderSettingsPageHeader(c, m.SettingsPageProjects(), m.SettingsPageProjectsDesc(), func() {
		if ui.PrimaryButton(c.Key("btn-settings-add-project"), m.SettingsProjectsAddBtn()).
			Padding(6, 14).
			Clicked() {
			app.openProjectModal(false)
		}
	})

	renderSettingsSection(c, "opened-projects", m.SettingsSecOpenedProjects(), "", func() {
		renderSettingsGroup(c, "opened-projects", func() {
			if len(app.projects) == 0 {
				ui.Column(c).FillWidth().Center().Padding(28, 20).Gap(10).Children(func() {
					ui.Text(c, m.SettingsProjectsEmpty()).FontSize(13).TextColor(t.TextMuted)
					if ui.PrimaryButton(c.Key("btn-settings-projects-empty-add"), m.SettingsProjectsAddBtn()).
						Padding(6, 14).
						Clicked() {
						app.openProjectModal(false)
					}
				})
				return
			}
			for i, pg := range app.projects {
				i, pg := i, pg
				if i > 0 {
					renderSettingsRule(c)
				}
				ui.Row(c.Key("settings-proj-"+pg.ID)).
					FillWidth().
					MinHeight(56).
					Padding(12, 16).
					Gap(12).
					AlignItems(ui.Center).
					Wrap().
					Children(func() {
						ui.Column(c).Grow(1).MinWidth(200).Gap(3).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
								ui.Text(c, pg.Name).FontSize(13).Bold().TextColor(t.Text)
								ui.Text(c, "["+pg.HostCapsule+"]").
									FontSize(11).
									TextColor(t.TextMuted).
									Background(spec.SidebarBg).
									Padding(1, 6).
									Radius(4)
								if pg.DefaultBranch != "" {
									ui.Text(c, pg.DefaultBranch).FontSize(11).TextColor(t.Accent)
								}
								ui.Text(c, m.SettingsProjectThreadCount(len(pg.Threads))).
									FontSize(11).
									TextColor(t.TextMuted)
							})
							if pg.RootPath != "" {
								ui.Text(c, pg.RootPath).
									FontSize(11).
									SingleLine().
									TruncateMiddle().
									MinWidth(0).
									Tooltip(pg.RootPath).
									TextColor(t.TextMuted)
							}
						})
						ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
							if ui.Button(c.Key("btn-settings-proj-focus-"+pg.ID), m.SettingsProjectOpenBtn()).
								KeepFocus().
								Padding(4, 10).
								Clicked() {
								app.focusProject(pg)
							}
							if ui.Button(c.Key("btn-settings-proj-new-"+pg.ID), m.SettingsProjectNewThreadBtn()).
								KeepFocus().
								Padding(4, 10).
								Clicked() {
								app.settingsOpen = false
								app.createNewThread(i)
								if !app.vimEnabled {
									app.enterComposerInsert("i")
								} else {
									app.returnToNormalFocus(vim.CtxTimeline)
								}
							}
						})
					})
			}
		})
	})
}

// -----------------------------------------------------------------------------
// Page 5: Hosts & Pairing (In-Place Settings Integration)
// -----------------------------------------------------------------------------

func (app *App) renderSettingsHostsPage(c *ui.Context, spec ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	renderSettingsPageHeader(c, m.SettingsPageHosts(), m.SettingsPageHostsDesc(), nil)

	// Local-First Trust Boundary info card
	renderSettingsGroup(c, "hosts-trust-boundary", func() {
		ui.Column(c.Key("settings-hosts-trust-card")).
			FillWidth().
			Padding(Space3, Space4).
			Gap(Space1).
			Children(func() {
				ui.Text(c, m.SettingsHostsTrustTitle()).
					FontSize(13).
					Bold().
					TextColor(t.Text)
				ui.Text(c, m.SettingsHostsTrustDesc()).
					FontSize(12).
					TextColor(t.TextMuted)
			})
	})

	// Section 1: Configured Hosts
	hosts := app.effectiveHosts()
	renderSettingsSection(c, "configured-hosts", m.SettingsSecConfiguredHosts(), "", func() {
		renderSettingsGroup(c, "configured-hosts", func() {
			if len(hosts) == 0 {
				ui.Box(c).FillWidth().Padding(16).Children(func() {
					ui.Text(c, m.RemotePairedClientsEmpty()).FontSize(12).TextColor(t.TextMuted)
				})
				return
			}
			for i, hs := range hosts {
				hs := hs
				if i > 0 {
					renderSettingsRule(c)
				}
				ui.Column(c.Key("settings-host-"+hs.Host.ID)).
					FillWidth().
					Padding(12, 16).
					Gap(6).
					Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
							ui.Text(c, hs.Host.Name).FontSize(13).Bold().TextColor(t.Text)
							ui.Text(c, string(hs.ActiveMode)).
								FontSize(11).
								TextColor(t.Accent).
								Background(t.Accent.Alpha(0.14)).
								Padding(2, 6).
								Radius(4)
							phaseColor := t.TextMuted
							phaseBg := spec.SidebarBg
							if hs.Phase == client.PhaseLive {
								phaseColor = spec.BadgeSuccess
								phaseBg = phaseColor.Alpha(0.14)
							} else if hs.Phase == client.PhaseSyncingSeq || hs.Phase == client.PhaseFallbackRelay {
								phaseColor = spec.BadgeWarning
								phaseBg = phaseColor.Alpha(0.14)
							}
							ui.Text(c, app.localizedPhase(hs.Phase)).
								FontSize(11).
								Bold().
								TextColor(phaseColor).
								Background(phaseBg).
								Padding(2, 6).
								Radius(4)
							ui.Text(c, hs.Host.Address).
								FontSize(11).
								TextColor(t.TextMuted).
								SingleLine().
								TruncateMiddle().
								MinWidth(0).
								Tooltip(hs.Host.Address).
								Grow(1)
							if app.pool != nil {
								if hs.Host.Connected {
									if ui.Button(c.Key("btn-host-disc-"+hs.Host.ID), m.RemoteHostDisconnect()).
										Label(m.RemoteHostDisconnectLabel(hs.Host.Name)).
										Padding(3, 8).
										Clicked() {
										app.bgWG.Add(1)
										go func(id string) {
											defer app.bgWG.Done()
											if err := app.pool.DisconnectHost(id); err != nil {
												app.enqueueActionError(err)
											}
											app.poolDirty.Store(true)
											app.invalidateUI()
										}(hs.Host.ID)
									}
								} else {
									if ui.Button(c.Key("btn-host-conn-"+hs.Host.ID), m.RemoteHostConnect()).
										Label(m.RemoteHostConnectLabel(hs.Host.Name)).
										Padding(3, 8).
										Clicked() {
										app.bgWG.Add(1)
										go func(id string) {
											defer app.bgWG.Done()
											ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
											defer cancel()
											if err := app.pool.ConnectHost(ctx, id); err != nil {
												app.poolMu.Lock()
												app.pendingRemoteErr = app.localizeRPCError(err)
												app.poolMu.Unlock()
											} else {
												app.refreshHostWorkspace(app.bgCtx, id)
											}
											app.poolDirty.Store(true)
											app.invalidateUI()
										}(hs.Host.ID)
									}
								}
							}
						})
						if hs.LastError != nil {
							ui.Text(c, app.localizeRPCError(hs.LastError)).
								Role(ui.RoleAlert).
								FontSize(11).
								TextColor(spec.BadgeDeletion)
						}
					})
			}
		})
	})

	// Section 2: Add or Update Host Pin
	renderSettingsSection(c, "host-pin", m.SettingsSecHostPin(), "", func() {
		renderSettingsGroup(c, "host-pin", func() {
			ui.Column(c).FillWidth().Padding(14, 16).Gap(8).Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("remote-bundle-input"), &app.bundleJSONDraft).
						Bind(&app.bundleInputHandle).
						Placeholder(m.RemoteBundlePlaceholder()).
						Label(m.RemoteBundlePlaceholder()).
						Grow(1).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								app.closeSettings()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								app.bundleJSONDraft = k.Text()
								app.importPairingBundleJSON(app.bundleJSONDraft)
								return true
							}
							return false
						})
					if ui.Button(c.Key("btn-bundle-import"), m.RemoteBundleImport()).
						Disabled(strings.TrimSpace(app.bundleJSONDraft) == "").
						Padding(4, 10).
						Clicked() {
						app.importPairingBundleJSON(app.bundleJSONDraft)
					}
				})
				if app.remoteModalErr != "" {
					ui.Text(c, app.remoteModalErr).Role(ui.RoleAlert).FontSize(11).TextColor(spec.BadgeDeletion)
				}
			})
		})
	})

	// Section 3: Mobile & Remote Pairing QR
	renderSettingsSection(c, "pairing-qr", m.SettingsSecPairing(), "", func() {
		renderSettingsGroup(c, "pairing-qr", func() {
			ui.Column(c).FillWidth().Padding(14, 16).Gap(12).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
					genLabel := m.RemoteGeneratePairing()
					if app.activePairBundle != nil && app.activePairBundle.ExpiresAt.Sub(c.Now()) <= 0 {
						genLabel = m.RemoteRegeneratePairing()
					}
					if ui.PrimaryButton(c.Key("btn-gen-pair-code"), genLabel).
						Padding(5, 12).
						Clicked() {
						app.generatePairingInvite(c.Now())
					}
					if app.activePairBundle != nil {
						if app.pool == nil {
							ui.Text(c, m.RemotePairingPreviewBadge()).
								FontSize(11).
								Bold().
								TextColor(spec.BadgeWarning).
								Background(spec.BadgeWarning.Alpha(0.14)).
								Padding(2, 8).
								Radius(999)
						}
						if app.activePairBundle.WSSURL != "" {
							ui.Text(c, m.RemoteChannelDirectWSS()).
								FontSize(11).
								Bold().
								TextColor(spec.BadgeSuccess).
								Background(spec.BadgeSuccess.Alpha(0.14)).
								Padding(2, 8).
								Radius(999)
						}
						if app.activePairBundle.Relay != nil {
							ui.Text(c, m.RemoteChannelRelayFallback()).
								FontSize(11).
								Bold().
								TextColor(spec.BadgeSuccess).
								Background(spec.BadgeSuccess.Alpha(0.14)).
								Padding(2, 8).
								Radius(999)
						}
					}
				})

				if app.pairBundleErr != "" {
					ui.Text(c, app.pairBundleErr).Role(ui.RoleAlert).FontSize(11).TextColor(spec.BadgeDeletion)
				}

				if app.activePairBundle != nil {
					b := app.activePairBundle
					rem := b.ExpiresAt.Sub(c.Now())
					expired := rem <= 0
					if expired {
						app.stopPairingTicker()
					}
					if rem < 0 {
						rem = 0
					}
					progress := rem.Seconds() / 300.0
					if progress > 1 {
						progress = 1
					}
					if progress < 0 {
						progress = 0
					}

					ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
						qr := app.activePairQR
						qrBox := ui.Box(c.Key("pairing-qr-canvas")).
							Size(224, 224).
							Role(ui.RoleImage).
							Label(m.RemotePairingQRLabel(b.OneTimeCode)).
							Border(1, t.Border).
							Radius(8).
							Center().
							Draw(func(p *ui.Painter, r ui.Rect) {
								paintQRCode(p, r, qr, expired, QRForegroundColor(), QRBackgroundColor())
							})
						if expired {
							qrBox.Children(func() {
								ui.Text(c, m.RemotePairingExpiredBadge()).
									FontSize(12).
									Bold().
									TextColor(ContrastInk(spec.BadgeDeletion)).
									Background(spec.BadgeDeletion).
									Padding(4, 10).
									Radius(6)
							})
						}

						ui.Column(c).Grow(1).MinWidth(220).Gap(8).Children(func() {
							ui.Text(c, m.RemotePairingCodeLabel()).FontSize(11).TextColor(t.TextMuted)
							ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
								codeCol := t.Text
								if expired {
									codeCol = t.TextMuted
								}
								ui.Text(c, b.OneTimeCode).
									FontSize(20).
									Bold().
									TextColor(codeCol).
									Background(spec.SidebarBg).
									Border(1, t.Border).
									Padding(6, 12).
									Radius(6)
								copyCodeLabel := m.CopyLabel()
								if app.pairCopyTarget == "code" && c.Now().Before(app.pairCopyUntil) {
									copyCodeLabel = m.CopiedFeedback()
								}
								if ui.Button(c.Key("btn-copy-pair-code"), copyCodeLabel).
									Disabled(expired).
									Padding(4, 10).
									Clicked() {
									if app.win != nil && !app.headless {
										mygo.Clipboard.WriteText(b.OneTimeCode)
									}
									app.markCopiedFeedback("code")
								}
								copyBundleLabel := m.RemoteCopyBundleJSON()
								if app.pairCopyTarget == "bundle" && c.Now().Before(app.pairCopyUntil) {
									copyBundleLabel = m.CopiedFeedback()
								}
								if ui.Button(c.Key("btn-copy-pair-bundle"), copyBundleLabel).
									Disabled(expired).
									Padding(4, 10).
									Clicked() {
									if raw, err := json.MarshalIndent(b, "", "  "); err == nil {
										if app.win != nil && !app.headless {
											mygo.Clipboard.WriteText(string(raw))
										}
										app.markCopiedFeedback("bundle")
									}
								}
							})

							if expired {
								ui.Text(c, m.RemotePairingExpired()).
									Role(ui.RoleAlert).
									FontSize(12).
									Bold().
									TextColor(spec.BadgeDeletion)
							} else {
								ui.Text(c, m.RemotePairingCountdown(formatPairingCountdown(rem))).
									Role(ui.RoleTimer).
									FontSize(12).
									TextColor(t.Text)
							}

							barColor := t.Accent
							if expired {
								barColor = t.TextMuted
							} else if rem < 45*time.Second {
								barColor = spec.BadgeWarning
							}
							ui.Progress(c, progress).
								FillWidth().
								Height(6).
								TextColor(barColor).
								Label(m.RemotePairingCountdown(formatPairingCountdown(rem)))
						})
					})
				}
			})
		})
	})

	// Section 4: Paired Devices
	renderSettingsSection(c, "paired-devices", m.SettingsSecPairedDevices(), "", func() {
		renderSettingsGroup(c, "paired-devices", func() {
			if len(app.pairedClients) == 0 {
				ui.Box(c).FillWidth().Padding(14, 16).Children(func() {
					ui.Text(c, m.RemotePairedClientsEmpty()).FontSize(12).TextColor(t.TextMuted)
				})
				return
			}
			for i, pc := range app.pairedClients {
				pc := pc
				if i > 0 {
					renderSettingsRule(c)
				}
				ui.Row(c.Key("paired-client-"+pc.ID)).
					FillWidth().
					Padding(10, 16).
					Gap(8).
					AlignItems(ui.Center).
					Children(func() {
						ui.Text(c, pc.ClientName).FontSize(13).Bold().TextColor(t.Text)
						ui.Text(c, pc.ClientPlatform).FontSize(12).TextColor(t.TextMuted).Grow(1)
						if pc.Revoked {
							ui.Text(c, m.RemoteRevokedBadge()).
								FontSize(11).
								Bold().
								TextColor(t.TextMuted).
								Background(spec.SidebarBg).
								Padding(2, 8).
								Radius(999)
						} else if app.pool != nil {
							if ui.Button(c.Key("btn-revoke-"+pc.ID), m.RemoteRevokeDevice()).
								Label(m.RemoteRevokeDeviceLabel(pc.ClientName)).
								Padding(3, 8).
								Clicked() {
								hid := app.bestPairingHostID()
								app.bgWG.Add(1)
								go func(hostID, clientID string) {
									defer app.bgWG.Done()
									ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
									defer cancel()
									if err := app.pool.RevokePairedClient(ctx, hostID, clientID); err != nil {
										app.poolMu.Lock()
										app.pendingRemoteErr = app.localizeRPCError(err)
										app.poolMu.Unlock()
									} else {
										app.refreshPairedClientsAsync(hostID)
									}
									app.poolDirty.Store(true)
									app.invalidateUI()
								}(hid, pc.ID)
							}
						}
					})
			}
		})
	})
}

// -----------------------------------------------------------------------------
// Page 6: About (Pure factual runtime info — zero telemetry marketing)
// -----------------------------------------------------------------------------

func nativeBackendName() string {
	switch runtime.GOOS {
	case "windows":
		return "Direct3D 11"
	case "darwin":
		return "Metal"
	default:
		return "OpenGL"
	}
}

func (app *App) effectiveHomeDirDisplay() string {
	if strings.TrimSpace(app.homeDir) != "" {
		return app.homeDir
	}
	return "~/.skein"
}

func (app *App) renderSettingsAboutPage(c *ui.Context, _ ThemeSpec) {
	t := c.Theme()
	m := app.msgs()
	renderSettingsPageHeader(c, m.SettingsPageAbout(), m.SettingsPageAboutDesc(), nil)

	runtimeInfo := fmt.Sprintf("%s · %s/%s · %s", runtime.Version(), runtime.GOOS, runtime.GOARCH, nativeBackendName())
	homeDisplay := app.effectiveHomeDirDisplay()

	var harnessNames []string
	if hs, ok := app.activeHostState(); ok {
		for _, hi := range hs.Harnesses {
			if hi.Available {
				harnessNames = append(harnessNames, string(hi.Kind))
			}
		}
	}
	harnessText := m.SettingsAboutHarnessesNone()
	if len(harnessNames) > 0 {
		harnessText = strings.Join(harnessNames, ", ")
	}

	renderSettingsSection(c, "about-runtime", m.SettingsSecAboutRuntime(), "", func() {
		renderSettingsGroup(c, "about-runtime", func() {
			renderSettingsRow(c, "about-version", m.SettingsAboutApp(), "v"+desktopAppVersion, func() {
				copyLbl := m.SettingsAboutCopyInfo()
				if app.pairCopyTarget == "about-info" && c.Now().Before(app.pairCopyUntil) {
					copyLbl = m.CopiedFeedback()
				}
				if ui.Button(c.Key("btn-about-copy-info"), copyLbl).
					KeepFocus().
					Padding(4, 10).
					Clicked() {
					info := fmt.Sprintf("skein Desktop v%s\nProtocol: %s\nRuntime: %s\nConfig: %s",
						desktopAppVersion, protocol.SchemaVersion, runtimeInfo, homeDisplay)
					app.writeClipboardText(info)
					app.markCopiedFeedback("about-info")
				}
			})
			renderSettingsRule(c)
			renderSettingsRow(c, "about-protocol", m.SettingsAboutProtocol(), "", func() {
				ui.Text(c, protocol.SchemaVersion).FontSize(12).Bold().TextColor(t.Accent)
			})
			renderSettingsRule(c)
			renderSettingsRow(c, "about-runtime", m.SettingsAboutRuntime(), "", func() {
				ui.Text(c, runtimeInfo).FontSize(12).TextColor(t.TextMuted)
			})
			renderSettingsRule(c)
			renderSettingsRow(c, "about-config-dir", m.SettingsAboutConfigDir(), "", func() {
				ui.Text(c, homeDisplay).
					FontSize(12).
					SingleLine().
					TruncateMiddle().
					MaxWidth(240).
					Tooltip(homeDisplay).
					TextColor(t.TextMuted)
				copyPathLbl := m.SettingsAboutCopyPath()
				if app.pairCopyTarget == "about-path" && c.Now().Before(app.pairCopyUntil) {
					copyPathLbl = m.CopiedFeedback()
				}
				if ui.Button(c.Key("btn-about-copy-path"), copyPathLbl).
					KeepFocus().
					Padding(4, 10).
					Clicked() {
					app.writeClipboardText(homeDisplay)
					app.markCopiedFeedback("about-path")
				}
			})
			renderSettingsRule(c)
			renderSettingsRow(c, "about-harnesses", m.SettingsAboutHarnesses(), "", func() {
				ui.Text(c, harnessText).FontSize(12).TextColor(t.TextMuted)
			})
		})
	})
}
