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
	s "github.com/egoist/mygo/style"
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
	Render   func(spec ThemeSpec)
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
	ensureString(&app.editorCmdDraft).Set(app.editorCmd)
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
	app.notifyShell()
	app.notifySettings()
	app.notifyOverlay()
	app.notifyVim()
}

func (app *App) closeSettings() {
	if !app.settingsOpen {
		return
	}
	app.keymapEditOpen = false
	app.keymapEditRecording = false
	app.keymapEditErr = ""
	app.keymapEditOrigSlot = nil
	app.settingsOpen = false
	ensureString(&app.settingsQuery).Set("")
	app.stopPairingTicker()
	app.notifyShell()
	app.notifySettings()
	app.notifyOverlay()
	app.notifyVim()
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
		app.settingsScroll.ScrollTo(app.settingsScroll.X(), 0)
	}
	app.settingsPage = page
	ensureString(&app.settingsQuery).Set("")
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
	app.notifySettings()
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
	next := app.settingsScroll.Y() + deltaDIP
	if next < 0 {
		next = 0
	}
	if app.settingsScroll.MaxY() > 0 && next > app.settingsScroll.MaxY() {
		next = app.settingsScroll.MaxY()
	}
	app.settingsScroll.ScrollTo(app.settingsScroll.X(), next)
}

// -----------------------------------------------------------------------------
// Zeron-style Design System Primitives (ds/settings.luau parity)
// -----------------------------------------------------------------------------

func renderSettingsPageHeader(title, subtitle string, trail func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			if subtitle != "" {
				ui.Text(subtitle).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxWidth(600))
			}
		})
		if trail != nil {
			trail()
		}
	})
}

func renderSettingsSection(key, title, hint string, content func()) {
	ui.Column().Key("settings-sec-"+key).
		Role(ui.RoleGroup).
		Label(title).
		Style(s.Width(s.Fill), s.Gap(8)).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				if hint != "" {
					ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
			content()
		})
}

func renderSettingsGroup(key string, content func()) {
	ui.Column().Key("settings-grp-"+key).
		Style(s.Width(s.Fill), s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.
			Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
			Border)).
		Children(content)
}

func renderSettingsRule() {
	ui.Box().
		Style(s.Height(1), s.Width(s.Fill), s.Background(s.Palette.
			Border)).
		AccessHidden(true)
}

func boundSwitchSignal(initial bool, read func() bool) *ui.Signal[bool] {
	sig := ui.NewSignal(initial)
	ui.Watch(read, func(v, _ bool) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	return sig
}

func renderSettingsRow(key, title, desc string, control func()) {
	ui.Row().Key("settings-row-"+key).
		Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(12, 16), s.Gap(16), s.Align(s.Center), s.Wrap(true)).
		Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				if desc != "" {
					ui.Text(desc).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
			if control != nil {
				ui.Row().Style(s.NoShrink(true), s.MaxWidth(380), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(control)
			}
		})
}

func renderSegmentedControl(keyPrefix string, options []segmentedOption, selectedFn func() string, onSelect func(string)) {
	ui.Row().Key("seg-"+keyPrefix).
		Role(ui.RoleRadioGroup).
		Style(s.Gap(4), s.Wrap(true)).
		Children(func() {
			for _, opt := range options {
				opt := opt
				isActive := func() bool {
					return selectedFn() == opt.ID
				}
				btn := ui.Button(opt.Label).Key("seg-" + keyPrefix + "-" + opt.ID).
					Role(ui.RoleRadio).
					Checked(isActive).
					KeepFocus().
					Style(
						s.Padding(4, 10),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						s.When(isActive,
							s.Background(s.Palette.SurfaceHover),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Accent),
							s.TextColor(s.Palette.Text),
						),
						transitionInteractiveColors().attr(),
					)
				btn.OnClick(func() {
					if !ui.Untrack(isActive) {
						onSelect(opt.ID)
					}
				})
			}
		})
}

// -----------------------------------------------------------------------------
// In-Place Settings Shell
// -----------------------------------------------------------------------------

type settingsPageViewKey struct {
	page     string
	hasQuery bool
	locale   string
}

func (app *App) renderSettingsShell(_ ThemeSpec) {
	c := ui.Current()
	size := c.Size()
	titleBar := c.TitleBar()
	querySig := ensureString(&app.settingsQuery)

	ui.Show(func() bool {
		app.overlayRev.Get()
		app.vimRev.Get()
		picker := ensureBool(&app.pickerOpen).Get()
		remote := ensureBool(&app.remoteModalOpen).Get()
		proj := ensureBool(&app.projectModalOpen).Get()
		return !app.isStrictModalOpen() &&
			!picker &&
			!remote &&
			!proj &&
			!app.commandOpen &&
			!app.isFlashActive() &&
			!app.keymapEditOpen
	}, func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			app.closeSettings()
		})
	})

	ui.Row().Key("settings-shell").
		Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(s.Palette.Background),
			transitionShellFade().attr(),
		).
		Children(func() {
			// Left Settings Navigation Column
			navCol := ui.Column().Key("settings-nav").
				Style(
					s.Width(func() s.Length {
						if w := size.Get().Width; w > 0 && w < 1020 {
							return s.Px(196)
						}
						return s.Px(220)
					}),
					s.Height(s.Fill),
					s.Gap(8),
					s.Background(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().SidebarBg
					}),
					s.BorderColor(s.Palette.Border),
					s.BorderWidth(0, 1, 0, 0),
					s.Padding(func() s.Edges {
						tb := computeTitleBarClearance(titleBar.Get())
						if tb.Integrated {
							return s.Pad(0, 10, 12, 10)
						}
						return s.Pad(12, 10)
					}),
				)
			navCol.Children(func() {
				ui.Show(func() bool {
					return computeTitleBarClearance(titleBar.Get()).Integrated
				}, func() {
					ui.Row().Key("settings-nav-titlebar").
						Style(
							s.Height(func() s.Length {
								return s.Px(computeTitleBarClearance(titleBar.Get()).Height)
							}),
							s.Width(s.Fill),
						).
						DragWindow()
				})
				// Top Lead: ← Back
				backRow := ui.Row().Key("btn-settings-back").
					Role(ui.RoleButton).
					Label(func() string {
						app.settingsRev.Get()
						return app.msgs().SettingsNavBack()
					}).
					Focusable().
					Style(
						s.Height(34), s.Width(s.Fill), s.Padding(0, 10), s.Gap(8), s.Radius(8), s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.Surface)),
						s.Pressed(s.Background(s.Palette.SurfaceHover)),
						transitionInteractiveColors().attr(),
					)
				backRow.OnClick(func() {
					app.closeSettings()
				})
				backRow.Children(func() {
					ui.Text(func() string {
						app.settingsRev.Get()
						return "← " + app.msgs().SettingsNavBack()
					}).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.Grow(1))
					ui.Text("Esc").
						Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})

				// Search filter input (mounted persistently outside dynamic results/page body)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
					ui.TextInput(querySig).
						Placeholder(func() string {
							app.settingsRev.Get()
							return app.msgs().SettingsSearchPlaceholder()
						}).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if strings.TrimSpace(querySig.Peek()) != "" {
									querySig.Set("")
									k.SetText("")
								} else {
									app.closeSettings()
								}
								return true
							}
							return false
						}).Key("settings-search-input").
						Ref(&app.settingsSearchHandle).
						Label(func() string {
							app.settingsRev.Get()
							return app.msgs().SettingsSearchPlaceholder()
						}).
						Style(s.Grow(1))

					ui.Show(func() bool {
						return strings.TrimSpace(querySig.Get()) != ""
					}, func() {
						ui.Button("✕").Key("btn-settings-search-clear").
							Label(func() string {
								app.settingsRev.Get()
								return app.msgs().SettingsSearchClear()
							}).
							KeepFocus().
							Style(s.Padding(3, 6)).
							OnClick(func() {
								querySig.Set("")
							})
					})
				})

				// Grouped Navigation Items
				ui.ScrollView().Key("settings-nav-scroll").Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
					ui.Column().Key("settings-nav-tablist").Role(ui.RoleTabList).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						app.renderSettingsNavGroup(
							func() string { app.settingsRev.Get(); return app.msgs().SettingsGroupPersonal() },
							[]settingsNavItem{
								{id: settingsPageGeneral, icon: "◎", labelFn: func() string { app.settingsRev.Get(); return app.msgs().SettingsPageGeneral() }},
								{id: settingsPageAppearance, icon: "◐", labelFn: func() string { app.settingsRev.Get(); return app.msgs().SettingsPageAppearance() }},
								{
									id:         settingsPageShortcuts,
									icon:       "⌨",
									labelFn:    func() string { app.settingsRev.Get(); return app.msgs().SettingsPageShortcuts() },
									hasWarning: func() bool { app.settingsRev.Get(); return len(app.diagnostics) > 0 },
								},
							},
						)
						app.renderSettingsNavGroup(
							func() string { app.settingsRev.Get(); return app.msgs().SettingsGroupWorkspace() },
							[]settingsNavItem{
								{id: settingsPageProjects, icon: "▤", labelFn: func() string { app.settingsRev.Get(); return app.msgs().SettingsPageProjects() }},
								{id: settingsPageHosts, icon: "⬡", labelFn: func() string { app.settingsRev.Get(); return app.msgs().SettingsPageHosts() }},
							},
						)
						app.renderSettingsNavGroup(
							func() string { app.settingsRev.Get(); return app.msgs().SettingsGroupSystem() },
							[]settingsNavItem{
								{id: settingsPageAbout, icon: "ⓘ", labelFn: func() string { app.settingsRev.Get(); return app.msgs().SettingsPageAbout() }},
							},
						)
					})
				})
			})

			// Right Centered Scrollable Content Area (max_w 720 DIP)
			ui.Column().Key("settings-content-col").
				Style(s.Grow(1), s.Height(s.Fill), s.Background(s.Palette.Background)).
				Children(func() {
					ui.Show(func() bool {
						return computeTitleBarClearance(titleBar.Get()).Integrated
					}, func() {
						ui.Row().Key("settings-content-titlebar").
							Style(
								s.Height(func() s.Length {
									return s.Px(computeTitleBarClearance(titleBar.Get()).Height)
								}),
								s.Width(s.Fill),
							).
							DragWindow()
					})
					ui.ScrollView().Key("settings-page-scroll").
						TrackScroll(app.settingsScroll).
						Style(s.Grow(1), s.Width(s.Fill), s.Background(s.Palette.Background)).
						Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(24, 24, 40, 24)).Children(func() {
								ui.Column().Key("settings-page-content").
									Style(s.Grow(1), s.MaxWidth(720), s.Gap(24)).
									Children(func() {
										ui.Show(func() bool {
											app.settingsRev.Get()
											return app.configSaveNotice != ""
										}, func() {
											ui.Row().Key("settings-config-broken-notice").
												Role(ui.RoleAlert).
												Style(
													s.Width(s.Fill), s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.BorderWidth(1), s.Radius(10),
													s.Background(func() s.Color {
														app.themeRev.Get()
														return app.currentTheme().BadgeWarning.Alpha(0.14)
													}),
													s.BorderColor(func() s.Color {
														app.themeRev.Get()
														return app.currentTheme().BadgeWarning.Alpha(0.60)
													}),
													transitionInlineBanner().attr(),
												).
												Children(func() {
													ui.Text(func() string {
														app.settingsRev.Get()
														return "⚠ " + app.configSaveNotice
													}).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
												})
										})

										ui.DynamicOn(func() settingsPageViewKey {
											app.settingsRev.Get()
											page := app.settingsPage
											if page == "" {
												page = settingsPageGeneral
											}
											hasQuery := strings.TrimSpace(querySig.Get()) != ""
											if hasQuery {
												page = "search"
											}
											return settingsPageViewKey{
												page:     page,
												hasQuery: hasQuery,
												locale:   app.effectiveLocale(),
											}
										}, func(k settingsPageViewKey) {
											spec := app.currentTheme()
											ui.Column().Key("settings-page-"+k.page).
												Style(s.Width(s.Fill), s.Gap(24), transitionViewCrossfade().attr()).
												Children(func() {
													if k.hasQuery {
														app.renderSettingsSearchResults(spec)
														return
													}

													switch k.page {
													case settingsPageAppearance:
														app.renderSettingsAppearancePage(spec)
													case settingsPageShortcuts:
														app.renderSettingsShortcutsPage(spec)
													case settingsPageProjects:
														app.renderSettingsProjectsPage(spec)
													case settingsPageHosts:
														app.renderSettingsHostsPage(spec)
													case settingsPageAbout:
														app.renderSettingsAboutPage(spec)
													default:
														app.renderSettingsGeneralPage(spec)
													}
												})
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
	labelFn    func() string
	hasWarning func() bool
}

func (app *App) renderSettingsNavGroup(headingFn func() string, items []settingsNavItem) {
	querySig := ensureString(&app.settingsQuery)
	ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.Padding(10, 0, 2, 0)).Children(func() {
		ui.Text(headingFn).
			Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Padding(0, 10, 2, 10))
		for _, it := range items {
			it := it
			isActive := func() bool {
				app.settingsRev.Get()
				return strings.TrimSpace(querySig.Get()) == "" && app.settingsPage == it.id
			}
			row := ui.Row().Key("settings-nav-"+it.id).
				Role(ui.RoleTab).
				Selected(isActive).
				Label(it.labelFn).
				Focusable().
				Style(
					s.Height(32), s.Width(s.Fill), s.Padding(0, 10), s.Gap(8), s.Radius(8), s.Align(s.Center), s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.Surface)),
					s.Pressed(s.Background(s.Palette.SurfaceHover)),
					s.Checked(
						s.Background(s.Palette.SurfaceHover),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.TextColor(s.Palette.Text),
					),
					transitionInteractiveColors().attr(),
				)

			row.OnClick(func() {
				app.selectSettingsPage(it.id)
			})
			row.Children(func() {
				ui.Text(it.icon).Style(
					s.FontSize(12),
					s.TextColor(s.Palette.TextMuted),
					s.When(isActive, s.TextColor(s.Palette.Accent)),
				)
				ui.Text(it.labelFn).
					Style(
						s.FontSize(13), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Grow(1),
						s.When(isActive, s.TextColor(s.Palette.Text), s.FontWeight(s.Bold)),
					).TruncateMiddle()
				if it.hasWarning != nil {
					ui.Show(it.hasWarning, func() {
						ui.Box().Style(
							s.Width(7), s.Height(7), s.Radius(999),
							s.Background(func() s.Color {
								app.themeRev.Get()
								return app.currentTheme().BadgeWarning
							}),
						)
					})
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
			ID:       "plugins",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsSecPlugins() + " " + m.SettingsSecPluginsDesc() + " plugin plugins flash which-key lua 移植 插件",
			Render: func(spec ThemeSpec) {
				renderSettingsRow("search-plugins", m.SettingsSecPlugins(), m.SettingsSecPluginsDesc(), func() {
					ui.Button(m.SettingsPageShortcuts() + " →").Key("btn-search-goto-plugins").Style(s.Padding(5, 12)).
						OnClick(func() {
							app.selectSettingsPage(settingsPageShortcuts)
						})
				})
			},
		},
		{
			ID:       "keymap-inspector",
			Page:     m.SettingsPageShortcuts(),
			Keywords: m.SettingsPageShortcuts() + " " + m.SettingsSecKeymapInspector() + " keymap bindings inspector effective shortcuts 键位 速查 快捷键",
			Render: func(spec ThemeSpec) {
				count := len(app.vim.EffectiveBindings())
				renderSettingsRow("search-keymap-inspector", m.SettingsSecKeymapInspector(), m.SettingsKeymapSearchSummary(count), func() {
					ui.Button(m.SettingsGotoKeymapBtn()).Key("btn-search-goto-keymap").Style(s.Padding(5, 12)).
						OnClick(func() {
							app.selectSettingsPage(settingsPageShortcuts)
						})
				})
			},
		},
		{
			ID:       "projects",
			Page:     m.SettingsPageProjects(),
			Keywords: m.SettingsPageProjects() + " " + m.SettingsPageProjectsDesc() + " project repository git folder open 项目 仓库 文件夹",
			Render: func(spec ThemeSpec) {
				renderSettingsRow("search-projects", m.SettingsPageProjects(), m.SettingsPageProjectsDesc(), func() {
					ui.PrimaryButton(m.SettingsProjectsAddBtn()).Key("btn-search-add-proj").Style(s.Padding(5, 12)).
						OnClick(func() {
							app.openProjectModal(false)
						})
				})
			},
		},
		{
			ID:       "hosts",
			Page:     m.SettingsPageHosts(),
			Keywords: m.SettingsPageHosts() + " " + m.SettingsPageHostsDesc() + " host remote ssh wss relay qr pairing pin device 主机 配对 二维码",
			Render: func(spec ThemeSpec) {
				renderSettingsRow("search-hosts", m.SettingsPageHosts(), m.SettingsPageHostsDesc(), func() {
					ui.Button(m.SettingsPageHosts() + " →").Key("btn-search-goto-hosts").Style(s.Padding(5, 12)).
						OnClick(func() {
							app.selectSettingsPage(settingsPageHosts)
						})
				})
			},
		},
		{
			ID:       "about",
			Page:     m.SettingsPageAbout(),
			Keywords: m.SettingsPageAbout() + " " + m.SettingsPageAboutDesc() + " about version protocol runtime go platform 关于 版本 协议",
			Render: func(spec ThemeSpec) {
				renderSettingsRow("search-about", m.SettingsAboutApp(), "v"+desktopAppVersion+" · "+protocol.SchemaVersion, func() {
					ui.Button(m.SettingsPageAbout() + " →").Key("btn-search-goto-about").Style(s.Padding(5, 12)).
						OnClick(func() {
							app.selectSettingsPage(settingsPageAbout)
						})
				})
			},
		},
	}
}

func (app *App) renderSettingsSearchResults(_ ThemeSpec) {
	m := app.msgs()
	querySig := ensureString(&app.settingsQuery)

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(12), s.Wrap(true)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(4)).Children(func() {
			ui.Text(m.SettingsSearchResultsTitle()).Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			ui.Text(func() string {
				return m.SettingsSearchResultsSubtitle(strings.TrimSpace(querySig.Get()))
			}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.MaxWidth(600))
		})
		ui.Button(m.SettingsSearchClear()).Key("btn-search-results-clear").Style(s.Padding(5, 12)).
			OnClick(func() {
				querySig.Set("")
			})
	})

	ui.Dynamic(func() {
		query := strings.TrimSpace(querySig.Get())
		spec := app.currentTheme()
		ql := strings.ToLower(query)

		var matched []settingsSearchEntry
		for _, entry := range app.settingsSearchCatalog() {
			if strings.Contains(strings.ToLower(entry.Keywords), ql) {
				matched = append(matched, entry)
			}
		}

		if len(matched) == 0 {
			renderSettingsGroup("search-empty", func() {
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(28, 20), s.Gap(10)).Children(func() {
					ui.Text(m.SettingsSearchEmpty(query)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					ui.Button(m.SettingsSearchClear()).Key("btn-search-empty-clear").Style(s.Padding(5, 12)).
						OnClick(func() {
							querySig.Set("")
						})
				})
			})
			return
		}

		renderSettingsGroup("search-results", func() {
			for i, entry := range matched {
				if i > 0 {
					renderSettingsRule()
				}
				entry.Render(spec)
			}
		})
	})
}

// -----------------------------------------------------------------------------
// Page 1: General
// -----------------------------------------------------------------------------

func (app *App) renderSettingsGeneralPage(spec ThemeSpec) {
	m := app.msgs()
	renderSettingsPageHeader(m.SettingsPageGeneral(), m.SettingsPageGeneralDesc(), nil)

	renderSettingsSection("language", m.SettingsSecLanguage(), m.SettingsSecLanguageHint(), func() {
		renderSettingsGroup("language", func() {
			app.renderSettingRowLanguage(spec)
		})
	})

	renderSettingsSection("session-defaults", m.SettingsSecSessionDefaults(), m.SettingsSecSessionDefaultsHint(), func() {
		renderSettingsGroup("session-defaults", func() {
			app.renderSettingRowDefaultHarness(spec)
			renderSettingsRule()
			app.renderSettingRowDefaultEnvMode(spec)
			renderSettingsRule()
			app.renderSettingRowVimMode(spec)
		})
	})

	renderSettingsSection("external-tools", m.SettingsSecExternalTools(), "", func() {
		renderSettingsGroup("external-tools", func() {
			app.renderSettingRowEditorPreset(spec)
			renderSettingsRule()
			app.renderSettingRowEditorCmd(spec)
			renderSettingsRule()
			app.renderSettingRowResetLayout(spec)
		})
	})

	renderSettingsSection("notifications", m.SettingsSecNotifications(), "", func() {
		renderSettingsGroup("notifications", func() {
			app.renderSettingRowSoundEnabled(spec)
			renderSettingsRule()
			app.renderSettingRowApprovalPolicy(spec)
		})
	})

	renderSettingsSection("peer-collaboration", m.SettingsSecPeerCollaboration(), m.SettingsSecPeerCollaborationHint(), func() {
		renderSettingsGroup("peer-collaboration", func() {
			app.renderSettingRowPeerPolicy(spec)
			renderSettingsRule()
			app.renderSettingRowPeerAmbient(spec)
		})
	})
}

func (app *App) renderSettingRowPeerPolicy(_ ThemeSpec) {
	m := app.msgs()
	reg := app.vim.Registry()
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

	ui.Column().Key("settings-row-peer-policy").
		Style(s.Width(s.Fill), s.Padding(Space3, Space4), s.Gap(SpaceSnug)).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
				ui.Text(m.SettingsRowPeerPolicy()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				ui.Text(m.SettingsRowPeerPolicyDesc()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Column().Key("seg-peer-policy").
				Role(ui.RoleRadioGroup).
				Label(m.SettingsRowPeerPolicy()).
				Style(s.Width(s.Fill), s.Gap(SpaceTight)).
				Children(func() {
					for _, opt := range options {
						opt := opt
						isActive := func() bool {
							app.settingsRev.Get()
							app.shellRev.Get()
							return string(app.PeerPolicyMode()) == opt.ID
						}
						card := ui.Row().Key("seg-peer-policy-"+opt.ID).
							Role(ui.RoleRadio).
							Checked(isActive).
							Label(opt.Label).
							Focusable().
							Style(
								s.Width(s.Fill), s.Align(s.Start), s.Padding(SpaceSnug, Space3), s.Gap(SpaceSnug), s.Radius(RadiusLG), s.Cursor(s.CursorPointer),
								s.Background(s.Palette.Background),
								s.BorderWidth(1),
								s.BorderColor(func() s.Color {
									app.themeRev.Get()
									return app.currentTheme().Tokens.HairlineBorder
								}),
								s.Hover(
									s.Background(s.Palette.SurfaceHover.Alpha(0.55)),
									s.BorderColor(s.Palette.Border),
								),
								s.Pressed(
									s.Background(s.Palette.SurfaceHover),
								),
								s.Checked(
									s.Background(s.Palette.SurfaceHover),
									s.BorderColor(s.Palette.Accent),
								),
								transitionInteractiveColors().attr(),
							)
						card.OnClick(func() {
							if string(app.PeerPolicyMode()) != opt.ID {
								_ = reg.Execute(actionPeerSetPolicy, map[string]string{"policy": opt.ID})
								app.notifySettings()
							}
						})
						card.Children(func() {
							ui.Box().Style(s.Width(16), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true).Children(func() {
								dot := ui.Box().
									Style(
										s.Width(14), s.Height(14), s.Radius(RadiusPill), s.Align(s.Center), s.Justify(s.Center),
										s.BorderWidth(1.25), s.BorderColor(s.Palette.TextMuted.Alpha(0.55)),
										s.When(isActive, s.BorderWidth(1.5), s.BorderColor(s.Palette.Accent)),
									).
									AccessHidden(true)
								dot.Children(func() {
									ui.Show(isActive, func() {
										ui.Box().Style(s.Width(6), s.Height(6), s.Radius(RadiusPill), s.Background(s.Palette.Accent)).
											AccessHidden(true)
									})
								})
							})
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
								ui.Text(opt.Label).
									Style(
										s.FontSize(13), s.TextColor(s.Palette.Text),
										s.When(isActive, s.FontWeight(s.Bold)),
									)
								ui.Text(opt.Desc).
									Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							})
						})
					}
				})
		})
}

func (app *App) renderSettingRowPeerAmbient(_ ThemeSpec) {
	m := app.msgs()
	reg := app.vim.Registry()
	policyOff := func() bool {
		app.settingsRev.Get()
		app.shellRev.Get()
		return app.PeerPolicyMode() == protocol.PeerPolicyOff
	}
	sig := boundSwitchSignal(app.PeerAmbientMode() == protocol.PeerAmbientDelta, func() bool {
		app.settingsRev.Get()
		app.shellRev.Get()
		return app.PeerAmbientMode() == protocol.PeerAmbientDelta
	})
	renderSettingsRow("peer-ambient", m.SettingsRowPeerAmbient(), m.SettingsRowPeerAmbientDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-peer-ambient").
			Label(m.SettingsRowPeerAmbient()).
			Disabled(policyOff).
			OnChange(func() {
				if app.PeerPolicyMode() == protocol.PeerPolicyOff {
					return
				}
				next := string(protocol.PeerAmbientOff)
				if sig.Peek() {
					next = string(protocol.PeerAmbientDelta)
				}
				_ = reg.Execute(actionPeerSetPolicy, map[string]string{"ambient": next})
				app.notifySettings()
			})
	})
}

func (app *App) renderSettingRowSoundEnabled(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.soundConfig.Enabled, func() bool {
		app.settingsRev.Get()
		return app.soundConfig.Enabled
	})
	renderSettingsRow("sound-enabled", m.SettingsRowSoundEnabled(), m.SettingsRowSoundEnabledDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-sound").
			Label(m.SettingsRowSoundEnabled()).
			OnChange(func() { app.setSoundEnabledPreference(sig.Peek()) })
	})
}

func (app *App) renderSettingRowApprovalPolicy(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("approval-policy", m.SettingsRowApprovalBoundary(), m.SettingsRowApprovalBoundaryDesc(), func() {
		renderSegmentedControl("approval-mode", []segmentedOption{
			{ID: "boundary", Label: m.SettingsApprovalBoundaryMode()},
			{ID: "ask_all", Label: m.SettingsApprovalAskAllMode()},
		}, func() string {
			app.settingsRev.Get()
			return app.approvalMode
		}, func(next string) {
			app.setApprovalModePreference(next)
		})
	})
}

func (app *App) renderSettingRowLanguage(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("language", m.SettingsRowLanguage(), m.SettingsRowLanguageDesc(), func() {
		renderSegmentedControl("lang", []segmentedOption{
			{ID: "auto", Label: m.SettingsLangAuto()},
			{ID: "en-US", Label: m.SettingsLangEn()},
			{ID: "zh-CN", Label: m.SettingsLangZh()},
		}, func() string {
			app.settingsRev.Get()
			if app.localeOverride == "en-US" {
				return "en-US"
			}
			if app.localeOverride == "zh-CN" {
				return "zh-CN"
			}
			return "auto"
		}, func(next string) {
			app.setLanguagePreference(next)
		})
	})
}

func (app *App) renderSettingRowDefaultHarness(_ ThemeSpec) {
	m := app.msgs()
	opts := []segmentedOption{
		{ID: "", Label: m.SettingsHarnessAuto()},
		{ID: string(protocol.HarnessCodex), Label: string(protocol.HarnessCodex)},
		{ID: string(protocol.HarnessOMP), Label: string(protocol.HarnessOMP)},
		{ID: string(protocol.HarnessOpenCode), Label: string(protocol.HarnessOpenCode)},
		{ID: string(protocol.HarnessAntigravity), Label: string(protocol.HarnessAntigravity)},
	}
	renderSettingsRow("default-harness", m.SettingsRowDefaultHarness(), m.SettingsRowDefaultHarnessDesc(), func() {
		renderSegmentedControl("default-harness", opts, func() string {
			app.settingsRev.Get()
			return strings.TrimSpace(app.defaultHarness)
		}, func(next string) {
			app.setDefaultHarnessPreference(next)
		})
	})
}

func (app *App) renderSettingRowDefaultEnvMode(_ ThemeSpec) {
	m := app.msgs()
	opts := []segmentedOption{
		{ID: "local", Label: m.EnvModeLocal()},
		{ID: "worktree", Label: m.EnvModeWorktree()},
	}
	renderSettingsRow("default-env-mode", m.SettingsRowDefaultEnvMode(), m.SettingsRowDefaultEnvModeDesc(), func() {
		renderSegmentedControl("default-env-mode", opts, func() string {
			app.settingsRev.Get()
			return normalizeEnvMode(app.envMode)
		}, func(next string) {
			app.setDefaultEnvModePreference(next)
		})
	})
}

func (app *App) renderSettingRowEditorPreset(_ ThemeSpec) {
	m := app.msgs()
	presets := []segmentedOption{
		{ID: "nvim", Label: "nvim"},
		{ID: "cursor", Label: "cursor"},
		{ID: "code", Label: "code"},
		{ID: "zed", Label: "zed"},
		{ID: "hx", Label: "hx"},
	}
	renderSettingsRow("editor-preset", m.SettingsRowEditorPreset(), m.SettingsRowEditorPresetDesc(), func() {
		renderSegmentedControl("editor-preset", presets, func() string {
			app.settingsRev.Get()
			return strings.ToLower(app.EditorDisplayName())
		}, func(next string) {
			app.setEditorPreference(next)
		})
	})
}

func (app *App) renderSettingRowEditorCmd(_ ThemeSpec) {
	m := app.msgs()
	draftSig := ensureString(&app.editorCmdDraft)
	renderSettingsRow("editor-cmd", m.SettingsRowEditorCmd(), m.SettingsRowEditorCmdDesc(), func() {
		ui.TextInput(draftSig).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					draftSig.Set(k.Text())
					app.setEditorPreference(k.Text())
					return true
				}
				return false
			}).Key("settings-editor-cmd-input").
			Label(m.SettingsRowEditorCmd()).
			Style(s.Width(220))

		ui.Button(m.SettingsEditorApply()).Key("btn-settings-editor-save").
			Disabled(func() bool {
				app.settingsRev.Get()
				draft := strings.TrimSpace(draftSig.Get())
				return draft == "" || draft == strings.TrimSpace(app.editorCmd)
			}).
			KeepFocus().
			Style(s.Padding(4, 10)).
			OnClick(func() {
				draft := strings.TrimSpace(draftSig.Peek())
				if draft != "" && draft != strings.TrimSpace(app.editorCmd) {
					app.setEditorPreference(draft)
				}
			})
	})
}

func (app *App) renderSettingRowResetLayout(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("reset-layout", m.SettingsRowResetLayout(), m.SettingsRowResetLayoutDesc(), func() {
		ui.Button(m.SettingsResetLayoutBtn()).Key("btn-settings-reset-layout").
			KeepFocus().Style(s.Padding(4, 12)).
			OnClick(func() {
				app.resetLayoutPreferences()
			})
	})
}

// -----------------------------------------------------------------------------
// Page 2: Appearance
// -----------------------------------------------------------------------------

func (app *App) renderSettingsAppearancePage(spec ThemeSpec) {
	m := app.msgs()
	renderSettingsPageHeader(m.SettingsPageAppearance(), m.SettingsPageAppearanceDesc(), nil)

	renderSettingsSection("theme", m.SettingsSecTheme(), m.SettingsSecThemeHint(), func() {
		renderSettingsGroup("theme", func() {
			app.renderSettingBlockThemes(spec)
			renderSettingsRule()
			app.renderSettingRowCustomThemes(spec)
		})
	})

	renderSettingsSection("chrome", m.SettingsSecChrome(), "", func() {
		renderSettingsGroup("chrome", func() {
			app.renderSettingRowStatusbar(spec)
			renderSettingsRule()
			app.renderSettingRowTabline(spec)
			renderSettingsRule()
			app.renderSettingRowInsetCards(spec)
			renderSettingsRule()
			app.renderSettingRowSidebarView(spec)
			renderSettingsRule()
			app.renderSettingRowSidebarSort(spec)
			renderSettingsRule()
			app.renderSettingRowDiffOrder(spec)
		})
	})
}

func (app *App) renderSettingBlockThemes(_ ThemeSpec) {
	builtins := BuiltinThemes()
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

	ui.Column().Key("settings-theme-grid").Style(s.Width(s.Fill), s.Padding(14, 16), s.Gap(10)).Children(func() {
		for rowStart := 0; rowStart < len(ordered); rowStart += 2 {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				for j := rowStart; j < min(rowStart+2, len(ordered)); j++ {
					th := ordered[j]
					app.renderThemeSwatchTile(th)
				}
			})
		}
	})
}

func (app *App) renderThemeSwatchTile(preview ThemeSpec) {
	isSelected := func() bool {
		app.themeRev.Get()
		app.settingsRev.Get()
		return strings.EqualFold(app.currentTheme().Name, preview.Name)
	}
	tile := ui.Column().Key("settings-theme-tile-"+preview.Name).
		Role(ui.RoleRadio).
		Checked(isSelected).
		Label(preview.Name).
		Focusable().
		Style(
			s.Grow(1), s.MinHeight(64), s.Padding(10, 12), s.Gap(8), s.Radius(8), s.Cursor(s.CursorPointer),
			s.Background(s.Palette.Background),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Hover(
				s.Background(s.Palette.Surface),
				s.BorderColor(s.Palette.BorderStrong),
			),
			s.Pressed(
				s.Background(s.Palette.SurfaceHover),
			),
			s.Checked(
				s.Background(s.Palette.SurfaceHover),
				s.BorderColor(s.Palette.Accent),
			),
			transitionInteractiveColors().attr(),
		)
	tile.OnClick(func() {
		app.setThemePreference(preview.Name)
	})
	tile.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(14), s.Height(14), s.Radius(999), s.Background(preview.UI.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				ui.Box().Style(s.Width(14), s.Height(14), s.Radius(999), s.Background(preview.UI.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				ui.Box().Style(s.Width(14), s.Height(14), s.Radius(999), s.Background(preview.UI.Accent), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			})
			ui.Spacer()
			ui.Show(isSelected, func() {
				ui.Text("✓").Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
			})
		})
		ui.Text(preview.Name).
			Style(
				s.FontSize(13), s.SingleLine(true), s.TextColor(s.Palette.Text),
				s.When(isSelected, s.FontWeight(s.Bold)),
			)
	})
}

func (app *App) renderSettingRowCustomThemes(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("custom-themes", m.SettingsRowCustomThemes(), m.SettingsRowCustomThemesDesc(), func() {
		ui.Dynamic(func() {
			app.themeRev.Get()
			app.settingsRev.Get()
			var customNames []string
			builtins := BuiltinThemes()
			if len(app.themes) > len(builtins) {
				for _, th := range app.themes[len(builtins):] {
					customNames = append(customNames, th.Name)
				}
			}
			if len(customNames) == 0 {
				ui.Text(m.SettingsCustomThemesNone()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			}
			opts := make([]segmentedOption, 0, len(customNames))
			for _, cn := range customNames {
				opts = append(opts, segmentedOption{ID: cn, Label: cn})
			}
			renderSegmentedControl("custom-theme", opts, func() string {
				app.themeRev.Get()
				app.settingsRev.Get()
				return app.currentTheme().Name
			}, func(next string) {
				app.setThemePreference(next)
			})
		})
		ui.Button(m.SettingsRescanThemesBtn()).Key("btn-settings-rescan-themes").
			KeepFocus().Style(s.Padding(4, 10)).
			OnClick(func() {
				app.ReloadConfigs()
			})
	})
}

func (app *App) renderSettingRowStatusbar(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("statusbar", m.SettingsRowStatusbar(), m.SettingsRowStatusbarDesc(), func() {
		renderSegmentedControl("statusbar", []segmentedOption{
			{ID: "minimal", Label: m.SettingsStatusbarMinimal()},
			{ID: "lualine", Label: m.SettingsStatusbarLualine()},
			{ID: "hidden", Label: m.SettingsStatusbarHidden()},
		}, func() string {
			app.settingsRev.Get()
			app.themeRev.Get()
			return app.statusbarStyle
		}, func(next string) {
			app.setStatusbarPreference(next)
		})
	})
}

func (app *App) renderSettingRowTabline(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.showTabline, func() bool {
		app.settingsRev.Get()
		app.shellRev.Get()
		return app.showTabline
	})
	renderSettingsRow("tabline", m.SettingsRowTabline(), m.SettingsRowTablineDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-tabline").
			Label(m.SettingsRowTabline()).
			OnChange(func() { app.setShowTablinePreference(sig.Peek()) })
	})
}

func (app *App) renderSettingRowInsetCards(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.insetCards, func() bool {
		app.settingsRev.Get()
		app.shellRev.Get()
		return app.insetCards
	})
	renderSettingsRow("inset-cards", m.SettingsRowInsetCards(), m.SettingsRowInsetCardsDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-inset-cards").
			Label(m.SettingsRowInsetCards()).
			OnChange(func() { app.setInsetCardsPreference(sig.Peek()) })
	})
}

func (app *App) renderSettingRowSidebarView(_ ThemeSpec) {
	m := app.msgs()
	modes := client.AllSidebarGroupModes()
	opts := make([]segmentedOption, 0, len(modes))
	for _, mode := range modes {
		opts = append(opts, segmentedOption{
			ID:    string(mode),
			Label: app.localizedSidebarGroupMode(mode),
		})
	}
	renderSettingsRow("sidebar-view", m.SettingsRowSidebarView(), m.SettingsRowSidebarViewDesc(), func() {
		renderSegmentedControl("sidebar-view", opts, func() string {
			app.settingsRev.Get()
			app.sidebarRev.Get()
			return string(client.NormalizeSidebarGroupMode(app.sidebarView))
		}, func(next string) {
			app.setSidebarViewPreference(next)
		})
	})
}

func (app *App) renderSettingRowSidebarSort(_ ThemeSpec) {
	m := app.msgs()
	orders := client.AllSidebarSortOrders()
	opts := make([]segmentedOption, 0, len(orders))
	for _, order := range orders {
		opts = append(opts, segmentedOption{
			ID:    string(order),
			Label: app.localizedSidebarSortOrder(order),
		})
	}
	renderSettingsRow("sidebar-sort", m.SettingsRowSidebarSort(), m.SettingsRowSidebarSortDesc(), func() {
		renderSegmentedControl("sidebar-sort", opts, func() string {
			app.settingsRev.Get()
			app.sidebarRev.Get()
			return string(client.NormalizeSidebarSortOrder(app.sidebarSort))
		}, func(next string) {
			app.setSidebarSortPreference(next)
		})
	})
}

func (app *App) renderSettingRowDiffOrder(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("diff-order", m.SettingsRowDiffOrder(), m.SettingsRowDiffOrderDesc(), func() {
		renderSegmentedControl("diff-order", []segmentedOption{
			{ID: DiffOrderSmart, Label: m.DiffOrderSmart()},
			{ID: DiffOrderAlpha, Label: m.DiffOrderAlpha()},
		}, func() string {
			app.settingsRev.Get()
			app.diffRev.Get()
			return app.diffOrderMode
		}, func(next string) {
			app.setDiffOrderPreference(next)
		})
	})
}

// -----------------------------------------------------------------------------
// Page 3: Shortcuts & Input
// -----------------------------------------------------------------------------

func (app *App) renderSettingsShortcutsPage(spec ThemeSpec) {
	m := app.msgs()
	renderSettingsPageHeader(m.SettingsPageShortcuts(), m.SettingsPageShortcutsDesc(), nil)

	isVim := func() bool {
		app.settingsRev.Get()
		app.vimRev.Get()
		return app.vimEnabled
	}

	renderSettingsSection("keymap", m.SettingsSecKeymap(), "", func() {
		renderSettingsGroup("keymap", func() {
			app.renderSettingRowVimMode(spec)
			renderSettingsRule()
			ui.Show(isVim, func() {
				app.renderSettingRowPreset(spec)
				renderSettingsRule()
				app.renderSettingRowMatchMode(spec)
				renderSettingsRule()
				renderSettingsRow("submit-key", m.SettingsRowSubmitKey(), m.SettingsRowSubmitKeyDesc(), func() {
					ui.Text(m.SettingsSubmitKeyValue()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				renderSettingsRule()
				app.renderSettingRowSubmitFocus(spec)
			}, func() {
				renderSettingsRow("submit-key", m.SettingsRowSubmitKey(), m.SettingsRowSubmitKeyDesc(), func() {
					ui.Text(m.SettingsSubmitKeyValue()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})

	ui.Show(func() bool { return !isVim() }, func() {
		renderSettingsSection("standard-shortcuts", m.SettingsSecStandardShortcuts(), "", func() {
			renderSettingsGroup("standard-shortcuts", func() {
				ui.Column().Key("settings-standard-shortcuts-body").
					Style(s.Width(s.Fill), s.Padding(14, 16), transitionDisclosureBody().attr()).
					Children(func() {
						ui.Text(m.SettingsStandardModeSummary()).
							Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
			})
		})
	})

	ui.Show(isVim, func() {
		renderSettingsSection("ime", m.SettingsSecIME(), "", func() {
			renderSettingsGroup("ime", func() {
				app.renderSettingRowIMEMode(spec)
			})
		})
	})

	renderSettingsSection("config-diag", m.SettingsSecConfig(), "", func() {
		renderSettingsGroup("config-diag", func() {
			app.renderSettingRowHotReload(spec)
			renderSettingsRule()
			app.renderSettingRowConfigFiles(spec)
			ui.Show(func() bool {
				app.settingsRev.Get()
				return len(app.diagnostics) > 0
			}, func() {
				renderSettingsRule()
				app.renderSettingBlockDiagnostics(spec)
			})
		})
	})

	// VS Code-style Keyboard Shortcuts editor: always available in both Vim & Standard modes,
	// listing every registered action (bound & unbound) with live recording and keymap.toml persistence.
	renderSettingsSection("keymap-inspector", m.SettingsSecKeymapInspector(), "", func() {
		renderSettingsGroup("keymap-inspector", func() {
			app.renderSettingBlockKeymapInspector(spec)
		})
	})

	renderSettingsSection("plugins", m.SettingsSecPlugins(), m.SettingsSecPluginsDesc(), func() {
		renderSettingsGroup("plugins", func() {
			app.renderSettingBlockPlugins(spec)
		})
	})
}

func (app *App) renderSettingRowVimMode(_ ThemeSpec) {
	m := app.msgs()
	sig := boundSwitchSignal(app.vimEnabled, func() bool {
		app.settingsRev.Get()
		app.vimRev.Get()
		return app.vimEnabled
	})
	renderSettingsRow("vim-mode", m.SettingsRowVimMode(), m.SettingsRowVimModeDesc(), func() {
		ui.Switch(sig, "").Key("switch-settings-vim-mode").
			Label(m.SettingsRowVimMode()).
			OnChange(func() { app.setVimModePreference(sig.Peek()) })
	})
}

func (app *App) renderSettingRowPreset(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("preset", m.SettingsRowPreset(), m.SettingsRowPresetDesc(), func() {
		renderSegmentedControl("preset", []segmentedOption{
			{ID: string(vim.PresetQwertyHJKL), Label: string(vim.PresetQwertyHJKL)},
			{ID: string(vim.PresetColemakNEUI), Label: string(vim.PresetColemakNEUI)},
		}, func() string {
			app.settingsRev.Get()
			app.vimRev.Get()
			return string(app.vim.Preset())
		}, func(next string) {
			app.setPresetPreference(vim.Preset(next))
		})
	})
}

func (app *App) renderSettingRowMatchMode(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("match-mode", m.SettingsRowMatchMode(), m.SettingsRowMatchModeDesc(), func() {
		renderSegmentedControl("match-mode", []segmentedOption{
			{ID: string(vim.MatchLogical), Label: m.SettingsMatchLogical()},
			{ID: string(vim.MatchPhysical), Label: m.SettingsMatchPhysical()},
		}, func() string {
			app.settingsRev.Get()
			app.vimRev.Get()
			return string(app.vim.MatchMode())
		}, func(next string) {
			app.setMatchModePreference(vim.MatchMode(next))
		})
	})
}

func (app *App) renderSettingRowSubmitFocus(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("submit-focus", m.SettingsRowSubmitFocus(), m.SettingsRowSubmitFocusDesc(), func() {
		renderSegmentedControl("submit-focus", []segmentedOption{
			{ID: "timeline", Label: m.SettingsSubmitFocusTimeline()},
			{ID: "composer", Label: m.SettingsSubmitFocusComposer()},
		}, func() string {
			app.settingsRev.Get()
			if app.submitFocus == "composer" {
				return "composer"
			}
			return "timeline"
		}, func(next string) {
			app.setSubmitFocusPreference(next)
		})
	})
}

func (app *App) renderSettingRowIMEMode(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("ime-mode", m.SettingsRowIMEMode(), m.SettingsRowIMEModeDesc(), func() {
		renderSegmentedControl("ime-mode", []segmentedOption{
			{ID: "remember", Label: m.SettingsIMERemember()},
			{ID: "off_on_normal", Label: m.SettingsIMEOffOnNormal()},
			{ID: "always_off", Label: m.SettingsIMEAlwaysOff()},
		}, func() string {
			app.settingsRev.Get()
			app.vimRev.Get()
			return app.imeMode
		}, func(next string) {
			app.setIMEModePreference(next)
		})
	})
}

func (app *App) renderSettingRowHotReload(_ ThemeSpec) {
	m := app.msgs()
	statusColor := func() s.Color {
		app.settingsRev.Get()
		app.themeRev.Get()
		curSpec := app.currentTheme()
		if len(app.diagnostics) > 0 {
			return curSpec.BadgeWarning
		}
		return curSpec.BadgeSuccess
	}
	renderSettingsRow("hot-reload", m.SettingsRowHotReload(), "", func() {
		ui.Text(func() string {
			app.settingsRev.Get()
			if len(app.diagnostics) > 0 {
				return m.SettingsHotReloadErrors(len(app.diagnostics))
			}
			return m.SettingsHotReloadOK()
		}).Style(
			s.FontSize(11), s.FontWeight(s.Bold),
			s.TextColor(statusColor),
			s.Background(func() s.Color { return statusColor().Alpha(0.14) }),
			s.Padding(3, 8), s.Radius(999),
		)
		ui.Button(m.SettingsReloadNowBtn()).Key("btn-settings-reload-now").
			KeepFocus().Style(s.Padding(4, 10)).
			OnClick(func() {
				app.ReloadConfigs()
			})
	})
}

func (app *App) renderSettingRowConfigFiles(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsRow("config-files", m.SettingsRowConfigFiles(), m.SettingsRowConfigFilesDesc(), func() {
		for _, fname := range []string{"config.toml", "keymap.toml", "hooks.toml", "init.lua"} {
			fname := fname
			ui.Button(fname).Key("btn-open-cfg-" + fname).
				KeepFocus().Style(s.Padding(4, 10)).
				OnClick(func() {
					targetPath := app.ensureConfigFileTemplate(fname)
					_ = app.OpenInEditor(targetPath, 1)
				})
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

func (app *App) renderSettingBlockDiagnostics(_ ThemeSpec) {
	m := app.msgs()
	ui.Column().Key("settings-diag-list").Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
		ui.Text(m.SettingsRowDiagnostics()).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
		ui.Dynamic(func() {
			app.settingsRev.Get()
			app.themeRev.Get()
			spec := app.currentTheme()
			for i, d := range app.diagnostics {
				d := d
				base := filepath.Base(d.File)
				if base == "" || base == "." {
					base = d.File
				}
				ui.Row().Key(fmt.Sprintf("settings-diag-%d", i)).
					Role(ui.RoleAlert).
					Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Align(s.Center), s.Background(spec.BadgeWarning.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(spec.BadgeWarning.Alpha(0.50)), s.Radius(8)).
					Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Textf("%s:%d:%d (%s)", base, max(1, d.Line), max(1, d.Column), d.Code).
								Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
							ui.Text(d.Message).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
						})
						ui.Button(m.DiagOpenEditor(app.EditorDisplayName(), max(1, d.Line))).Key(fmt.Sprintf("btn-settings-diag-open-%d", i)).
							KeepFocus().Style(s.Padding(3, 8)).
							OnClick(func() {
								target := d.File
								if target != "" && !filepath.IsAbs(target) && app.homeDir != "" {
									target = filepath.Join(app.homeDir, target)
								}
								_ = app.OpenInEditor(target, max(1, d.Line))
							})
					})
			}
		})
	})
}

// -----------------------------------------------------------------------------
// Page 4: Projects
// -----------------------------------------------------------------------------

func (app *App) renderSettingsProjectsPage(_ ThemeSpec) {
	m := app.msgs()
	renderSettingsPageHeader(m.SettingsPageProjects(), m.SettingsPageProjectsDesc(), func() {
		ui.PrimaryButton(m.SettingsProjectsAddBtn()).Key("btn-settings-add-project").Style(s.Padding(6, 14)).
			OnClick(func() {
				app.openProjectModal(false)
			})
	})

	renderSettingsSection("opened-projects", m.SettingsSecOpenedProjects(), "", func() {
		renderSettingsGroup("opened-projects", func() {
			ui.Dynamic(func() {
				app.settingsRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				if len(app.projects) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(28, 20), s.Gap(10)).Children(func() {
						ui.Text(m.SettingsProjectsEmpty()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						ui.PrimaryButton(m.SettingsProjectsAddBtn()).Key("btn-settings-projects-empty-add").Style(s.Padding(6, 14)).
							OnClick(func() {
								app.openProjectModal(false)
							})
					})
					return
				}
				for i, pg := range app.projects {
					i, pg := i, pg
					if i > 0 {
						renderSettingsRule()
					}
					ui.Row().Key("settings-proj-"+pg.ID).
						Style(
							s.Width(s.Fill), s.MinHeight(56), s.Padding(12, 16), s.Gap(12), s.Align(s.Center), s.Wrap(true),
							s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.45))),
						).
						Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(3)).Children(func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
									ui.Text(pg.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
									ui.Text("["+pg.HostCapsule+"]").
										Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Background(spec.SidebarBg), s.Padding(1, 6), s.Radius(4))
									if pg.DefaultBranch != "" {
										ui.Text(pg.DefaultBranch).Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
									}
									ui.Text(m.SettingsProjectThreadCount(len(pg.Threads))).
										Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
								if pg.RootPath != "" {
									ui.Text(pg.RootPath).
										Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle().
										Tooltip(pg.RootPath)
								}
							})
							ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Button(m.SettingsProjectOpenBtn()).Key("btn-settings-proj-focus-" + pg.ID).
									KeepFocus().Style(s.Padding(4, 10)).
									OnClick(func() {
										app.focusProject(pg)
										app.notifyShell()
										app.notifySettings()
									})
								ui.Button(m.SettingsProjectNewThreadBtn()).Key("btn-settings-proj-new-" + pg.ID).
									KeepFocus().Style(s.Padding(4, 10)).
									OnClick(func() {
										app.settingsOpen = false
										app.notifyShell()
										app.notifySettings()
										app.createNewThread(i)
										if !app.vimEnabled {
											app.enterComposerInsert("i")
										} else {
											app.returnToNormalFocus(vim.CtxTimeline)
										}
									})
							})
						})
				}
			})
		})
	})
}

// -----------------------------------------------------------------------------
// Page 5: Hosts & Pairing (In-Place Settings Integration)
// -----------------------------------------------------------------------------

func (app *App) renderSettingsHostsPage(_ ThemeSpec) {
	c := ui.Current()
	m := app.msgs()
	bundleSig := ensureString(&app.bundleJSONDraft)

	// Stop the 1s pairing countdown ticker cleanly once the active bundle expires.
	ui.Watch(func() bool {
		app.settingsRev.Get()
		app.overlayRev.Get()
		return app.activePairBundle != nil && app.activePairBundle.ExpiresAt.Sub(c.Now()) <= 0
	}, func(expired, _ bool) {
		if expired {
			app.stopPairingTicker()
		}
	})

	renderSettingsPageHeader(m.SettingsPageHosts(), m.SettingsPageHostsDesc(), nil)

	// Local-First Trust Boundary info card
	renderSettingsGroup("hosts-trust-boundary", func() {
		ui.Column().Key("settings-hosts-trust-card").
			Style(s.Width(s.Fill), s.Padding(Space3, Space4), s.Gap(Space1)).
			Children(func() {
				ui.Text(m.SettingsHostsTrustTitle()).
					Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				ui.Text(m.SettingsHostsTrustDesc()).
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
	})

	// Section 1: Configured Hosts
	renderSettingsSection("configured-hosts", m.SettingsSecConfiguredHosts(), "", func() {
		renderSettingsGroup("configured-hosts", func() {
			ui.Dynamic(func() {
				app.settingsRev.Get()
				app.overlayRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				hosts := app.effectiveHosts()
				if len(hosts) == 0 {
					ui.Box().Style(s.Width(s.Fill), s.Padding(16)).Children(func() {
						ui.Text(m.RemotePairedClientsEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				for i, hs := range hosts {
					hs := hs
					if i > 0 {
						renderSettingsRule()
					}
					ui.Column().Key("settings-host-"+hs.Host.ID).
						Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(6)).
						Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(hs.Host.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
								ui.Text(string(hs.ActiveMode)).
									Style(s.FontSize(11), s.TextColor(s.Palette.Accent), s.Background(s.Palette.Accent.Alpha(0.14)), s.Padding(2, 6), s.Radius(4))
								phaseColor := s.Palette.TextMuted
								phaseBg := spec.SidebarBg
								if hs.Phase == client.PhaseLive {
									phaseColor = spec.BadgeSuccess
									phaseBg = phaseColor.Alpha(0.14)
								} else if hs.Phase == client.PhaseSyncingSeq || hs.Phase == client.PhaseFallbackRelay {
									phaseColor = spec.BadgeWarning
									phaseBg = phaseColor.Alpha(0.14)
								}
								ui.Text(app.localizedPhase(hs.Phase)).
									Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(phaseColor), s.Background(phaseBg), s.Padding(2, 6), s.Radius(4))
								ui.Text(hs.Host.Address).
									Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0), s.Grow(1)).TruncateMiddle().
									Tooltip(hs.Host.Address)

								if app.pool != nil {
									if hs.Host.Connected {
										ui.Button(m.RemoteHostDisconnect()).Key("btn-host-disc-" + hs.Host.ID).
											Label(m.RemoteHostDisconnectLabel(hs.Host.Name)).Style(s.Padding(3, 8)).
											OnClick(func() {
												app.bgWG.Add(1)
												go func(id string) {
													defer app.bgWG.Done()
													if err := app.pool.DisconnectHost(id); err != nil {
														app.enqueueActionError(err)
													}
													app.poolDirty.Store(true)
													app.invalidateUI()
												}(hs.Host.ID)
											})
									} else {
										ui.Button(m.RemoteHostConnect()).Key("btn-host-conn-" + hs.Host.ID).
											Label(m.RemoteHostConnectLabel(hs.Host.Name)).Style(s.Padding(3, 8)).
											OnClick(func() {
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
											})
									}
								}
							})
							if hs.LastError != nil {
								ui.Text(app.localizeRPCError(hs.LastError)).
									Role(ui.RoleAlert).
									Style(s.FontSize(11), s.TextColor(spec.BadgeDeletion))
							}
						})
				}
			})
		})
	})

	// Section 2: Add or Update Host Pin (bundleJSONDraft mounted outside dynamic previews)
	renderSettingsSection("host-pin", m.SettingsSecHostPin(), "", func() {
		renderSettingsGroup("host-pin", func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(bundleSig).
						Placeholder(m.RemoteBundlePlaceholder()).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								app.closeSettings()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								bundleSig.Set(k.Text())
								app.importPairingBundleJSON(k.Text())
								app.notifySettings()
								return true
							}
							return false
						}).Key("remote-bundle-input").
						Ref(&app.bundleInputHandle).
						Label(m.RemoteBundlePlaceholder()).
						Style(s.Grow(1))

					ui.Button(m.RemoteBundleImport()).Key("btn-bundle-import").
						Disabled(func() bool {
							return strings.TrimSpace(bundleSig.Get()) == ""
						}).
						Style(s.Padding(4, 10)).
						OnClick(func() {
							app.importPairingBundleJSON(bundleSig.Peek())
							app.notifySettings()
						})
				})
				ui.Show(func() bool {
					app.settingsRev.Get()
					app.overlayRev.Get()
					return app.remoteModalErr != ""
				}, func() {
					ui.Text(func() string {
						app.settingsRev.Get()
						app.overlayRev.Get()
						return app.remoteModalErr
					}).Role(ui.RoleAlert).Style(
						s.FontSize(11),
						s.TextColor(func() s.Color {
							app.themeRev.Get()
							return app.currentTheme().BadgeDeletion
						}),
					)
				})
			})
		})
	})

	// Section 3: Mobile & Remote Pairing QR
	renderSettingsSection("pairing-qr", m.SettingsSecPairing(), "", func() {
		renderSettingsGroup("pairing-qr", func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16), s.Gap(12)).Children(func() {
				ui.Dynamic(func() {
					app.settingsRev.Get()
					app.overlayRev.Get()
					app.themeRev.Get()
					spec := app.currentTheme()
					now := c.Now()

					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						genLabel := m.RemoteGeneratePairing()
						if app.activePairBundle != nil && app.activePairBundle.ExpiresAt.Sub(now) <= 0 {
							genLabel = m.RemoteRegeneratePairing()
						}
						ui.PrimaryButton(genLabel).Key("btn-gen-pair-code").Style(s.Padding(5, 12)).
							OnClick(func() {
								app.generatePairingInvite(c.Now())
								app.notifySettings()
							})
						if app.activePairBundle != nil {
							if app.pool == nil {
								ui.Text(m.RemotePairingPreviewBadge()).
									Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(spec.BadgeWarning), s.Background(spec.BadgeWarning.Alpha(0.14)), s.Padding(2, 8), s.Radius(999))
							}
							if app.activePairBundle.WSSURL != "" {
								ui.Text(m.RemoteChannelDirectWSS()).
									Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(spec.BadgeSuccess), s.Background(spec.BadgeSuccess.Alpha(0.14)), s.Padding(2, 8), s.Radius(999))
							}
							if app.activePairBundle.Relay != nil {
								ui.Text(m.RemoteChannelRelayFallback()).
									Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(spec.BadgeSuccess), s.Background(spec.BadgeSuccess.Alpha(0.14)), s.Padding(2, 8), s.Radius(999))
							}
						}
					})

					if app.pairBundleErr != "" {
						ui.Text(app.pairBundleErr).Role(ui.RoleAlert).Style(s.FontSize(11), s.TextColor(spec.BadgeDeletion))
					}

					if app.activePairBundle != nil {
						b := app.activePairBundle
						rem := b.ExpiresAt.Sub(now)
						expired := rem <= 0
						if !expired && c != nil {
							ui.OnCleanup(c.After(rem+50*time.Millisecond, app.notifySettings))
						}
						if app.pairCopyTarget != "" && now.Before(app.pairCopyUntil) && c != nil {
							ui.OnCleanup(c.After(app.pairCopyUntil.Sub(now)+50*time.Millisecond, app.notifySettings))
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

						ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
							qr := app.activePairQR
							qrBox := ui.Box().Key("pairing-qr-canvas").Style(s.Width(224), s.Height(224)).
								Role(ui.RoleImage).
								Label(m.RemotePairingQRLabel(b.OneTimeCode)).
								Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8), s.Align(s.Center), s.Justify(s.Center)).
								Draw(func(p *ui.Painter, r ui.Rect) {
									paintQRCode(p, r, qr, expired, QRForegroundColor(), QRBackgroundColor())
								})
							if expired {
								qrBox.Children(func() {
									ui.Text(m.RemotePairingExpiredBadge()).
										Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(ContrastInk(spec.BadgeDeletion)), s.Background(spec.BadgeDeletion), s.Padding(4, 10), s.Radius(6))
								})
							}

							ui.Column().Style(s.Grow(1), s.MinWidth(220), s.Gap(8)).Children(func() {
								ui.Text(m.RemotePairingCodeLabel()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
									codeCol := s.Palette.Text
									if expired {
										codeCol = s.Palette.TextMuted
									}
									ui.Text(b.OneTimeCode).
										Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(codeCol), s.Background(spec.SidebarBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Padding(6, 12), s.Radius(6))
									copyCodeLabel := m.CopyLabel()
									if app.pairCopyTarget == "code" && now.Before(app.pairCopyUntil) {
										copyCodeLabel = m.CopiedFeedback()
									}
									ui.Button(copyCodeLabel).Key("btn-copy-pair-code").
										Disabled(expired).Style(s.Padding(4, 10)).
										OnClick(func() {
											if app.win != nil && !app.headless {
												mygo.Clipboard.WriteText(b.OneTimeCode)
											}
											app.markCopiedFeedback("code")
										})
									copyBundleLabel := m.RemoteCopyBundleJSON()
									if app.pairCopyTarget == "bundle" && now.Before(app.pairCopyUntil) {
										copyBundleLabel = m.CopiedFeedback()
									}
									ui.Button(copyBundleLabel).Key("btn-copy-pair-bundle").
										Disabled(expired).Style(s.Padding(4, 10)).
										OnClick(func() {
											if raw, err := json.MarshalIndent(b, "", "  "); err == nil {
												if app.win != nil && !app.headless {
													mygo.Clipboard.WriteText(string(raw))
												}
												app.markCopiedFeedback("bundle")
											}
										})
								})

								if expired {
									ui.Text(m.RemotePairingExpired()).
										Role(ui.RoleAlert).
										Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(spec.BadgeDeletion))
								} else {
									ui.Text(m.RemotePairingCountdown(formatPairingCountdown(rem))).
										Role(ui.RoleTimer).
										Style(s.FontSize(12), s.TextColor(s.Palette.Text))
								}

								barColor := s.Palette.Accent
								if expired {
									barColor = s.Palette.TextMuted
								} else if rem < 45*time.Second {
									barColor = spec.BadgeWarning
								}
								ui.ProgressBar(progress).
									Style(s.Width(s.Fill), s.Height(6), s.TextColor(barColor)).
									Label(m.RemotePairingCountdown(formatPairingCountdown(rem)))
							})
						})
					}
				})
			})
		})
	})

	// Section 4: Paired Devices
	renderSettingsSection("paired-devices", m.SettingsSecPairedDevices(), "", func() {
		renderSettingsGroup("paired-devices", func() {
			ui.Dynamic(func() {
				app.settingsRev.Get()
				app.overlayRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				if len(app.pairedClients) == 0 {
					ui.Box().Style(s.Width(s.Fill), s.Padding(14, 16)).Children(func() {
						ui.Text(m.RemotePairedClientsEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				for i, pc := range app.pairedClients {
					pc := pc
					if i > 0 {
						renderSettingsRule()
					}
					ui.Row().Key("paired-client-"+pc.ID).
						Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(8), s.Align(s.Center)).
						Children(func() {
							ui.Text(pc.ClientName).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
							ui.Text(pc.ClientPlatform).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
							if pc.Revoked {
								ui.Text(m.RemoteRevokedBadge()).
									Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Background(spec.SidebarBg), s.Padding(2, 8), s.Radius(999))
							} else if app.pool != nil {
								ui.Button(m.RemoteRevokeDevice()).Key("btn-revoke-" + pc.ID).
									Label(m.RemoteRevokeDeviceLabel(pc.ClientName)).Style(s.Padding(3, 8)).
									OnClick(func() {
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
									})
							}
						})
				}
			})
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

func (app *App) renderSettingsAboutPage(_ ThemeSpec) {
	c := ui.Current()
	m := app.msgs()
	renderSettingsPageHeader(m.SettingsPageAbout(), m.SettingsPageAboutDesc(), nil)

	runtimeInfo := fmt.Sprintf("%s · %s/%s · %s", runtime.Version(), runtime.GOOS, runtime.GOARCH, nativeBackendName())
	homeDisplay := app.effectiveHomeDirDisplay()

	renderSettingsSection("about-runtime", m.SettingsSecAboutRuntime(), "", func() {
		renderSettingsGroup("about-runtime", func() {
			renderSettingsRow("about-version", m.SettingsAboutApp(), "v"+desktopAppVersion, func() {
				ui.Button(func() string {
					app.settingsRev.Get()
					app.overlayRev.Get()
					if app.pairCopyTarget == "about-info" && c.Now().Before(app.pairCopyUntil) {
						return m.CopiedFeedback()
					}
					return m.SettingsAboutCopyInfo()
				}).Key("btn-about-copy-info").
					KeepFocus().Style(s.Padding(4, 10)).
					OnClick(func() {
						info := fmt.Sprintf("skein Desktop v%s\nProtocol: %s\nRuntime: %s\nConfig: %s",
							desktopAppVersion, protocol.SchemaVersion, runtimeInfo, homeDisplay)
						app.writeClipboardText(info)
						app.markCopiedFeedback("about-info")
					})
			})
			renderSettingsRule()
			renderSettingsRow("about-protocol", m.SettingsAboutProtocol(), "", func() {
				ui.Text(protocol.SchemaVersion).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
			})
			renderSettingsRule()
			renderSettingsRow("about-runtime", m.SettingsAboutRuntime(), "", func() {
				ui.Text(runtimeInfo).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			renderSettingsRule()
			renderSettingsRow("about-config-dir", m.SettingsAboutConfigDir(), "", func() {
				ui.Text(homeDisplay).
					Style(s.FontSize(12), s.SingleLine(true), s.MaxWidth(240), s.TextColor(s.Palette.TextMuted)).TruncateMiddle().
					Tooltip(homeDisplay)

				ui.Button(func() string {
					app.settingsRev.Get()
					app.overlayRev.Get()
					if app.pairCopyTarget == "about-path" && c.Now().Before(app.pairCopyUntil) {
						return m.CopiedFeedback()
					}
					return m.SettingsAboutCopyPath()
				}).Key("btn-about-copy-path").
					KeepFocus().Style(s.Padding(4, 10)).
					OnClick(func() {
						app.writeClipboardText(homeDisplay)
						app.markCopiedFeedback("about-path")
					})
			})
			renderSettingsRule()
			renderSettingsRow("about-harnesses", m.SettingsAboutHarnesses(), "", func() {
				ui.Text(func() string {
					app.settingsRev.Get()
					app.shellRev.Get()
					var harnessNames []string
					if hs, ok := app.activeHostState(); ok {
						for _, hi := range hs.Harnesses {
							if hi.Available {
								harnessNames = append(harnessNames, string(hi.Kind))
							}
						}
					}
					if len(harnessNames) > 0 {
						return strings.Join(harnessNames, ", ")
					}
					return m.SettingsAboutHarnessesNone()
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}
