package gui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	pickerCatAll     = "all"
	pickerCatThreads = "threads"
	pickerCatFiles   = "files"
	pickerCatActions = "actions"
	pickerCatHosts   = "hosts"
)

type pickerItem struct {
	ID          string
	Category    string
	Title       string
	Subtitle    string
	Binding     string
	Thread      *threadItem
	FileIdx     int
	FileStat    protocol.DiffFileStat
	ActionSpec  vim.ActionSpec
	HostState   client.HostState
	HasHostData bool
}

func normalizePickerCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case pickerCatThreads:
		return pickerCatThreads
	case pickerCatFiles:
		return pickerCatFiles
	case pickerCatActions:
		return pickerCatActions
	case pickerCatHosts:
		return pickerCatHosts
	default:
		return pickerCatAll
	}
}

func (app *App) openPicker(initialCat string) {
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	app.pickerExecuted = false
	ensureBool(&app.pickerOpen).Set(true)
	cat := normalizePickerCategory(initialCat)
	if !app.activeProjectIsGit() && cat == pickerCatFiles {
		cat = pickerCatAll
	}
	app.pickerCategory = cat
	ensureString(&app.pickerQuery).Set("")
	app.pickerIdx = 0
	app.pickerFocusPending = true
	app.pickerList.ScrollIntoView(0)
	app.vim.SetMode(vim.ModePicker)
	app.vim.SetContext(vim.CtxPicker)
	app.notifyOverlay()
	app.notifyVim()
}

func (app *App) closePicker() {
	if !ensureBool(&app.pickerOpen).Peek() {
		return
	}
	app.pickerExecuted = false
	ensureBool(&app.pickerOpen).Set(false)
	app.returnToNormalFocus(app.restoredOverlayContext())
	app.notifyOverlay()
}

func (app *App) collectPickerItems() []pickerItem {
	var items []pickerItem

	// 1. Threads
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			sub := fmt.Sprintf("%s · %s", pg.Name, th.HostCapsule)
			if pg.IsGit() {
				sub = fmt.Sprintf("%s · %s · %s", pg.Name, th.HostCapsule, th.SourceBranch())
			}
			items = append(items, pickerItem{
				ID:       "thread:" + th.ID,
				Category: pickerCatThreads,
				Title:    th.Title,
				Subtitle: sub,
				Thread:   th,
			})
		}
	}

	// 2. Files (Git diff files only)
	isGit := app.activeProjectIsGit()
	if isGit {
		for i, f := range app.diffFiles {
			items = append(items, pickerItem{
				ID:       fmt.Sprintf("file:%d:%s", i, f.Path),
				Category: pickerCatFiles,
				Title:    f.Path,
				Subtitle: fmt.Sprintf("[%s] +%d -%d", f.Status, f.Additions, f.Deletions),
				FileIdx:  i,
				FileStat: f,
			})
		}
	}

	// 3. Actions (dynamically enumerated from ActionRegistry + live Engine bindings,
	//    excluding internal anonymous lua.keymap.* wrappers)
	specs := app.vim.Registry().List()
	actionItems := make([]pickerItem, 0, len(specs))
	for _, spec := range specs {
		if strings.HasPrefix(spec.ID, "lua.keymap.") {
			continue
		}
		if !isGit && isGitOnlyPickerAction(spec.ID) {
			continue
		}
		binds := app.vim.BindingsForAction(spec.ID)
		actionItems = append(actionItems, pickerItem{
			ID:         "action:" + spec.ID,
			Category:   pickerCatActions,
			Title:      spec.ID,
			Subtitle:   app.localizedActionDesc(spec.ID, spec.Description),
			Binding:    strings.Join(binds, ", "),
			ActionSpec: spec,
		})
	}
	items = append(items, actionItems...)

	// 4. Hosts
	hosts := app.effectiveHosts()
	for _, hs := range hosts {
		sub := fmt.Sprintf("%s · %s", hs.ActiveMode, app.localizedPhase(hs.Phase))
		badge := ""
		if hs.ActiveMode != "" {
			badge = strings.ToUpper(string(hs.ActiveMode))
		}
		items = append(items, pickerItem{
			ID:          "host:" + hs.Host.ID,
			Category:    pickerCatHosts,
			Title:       hs.Host.Name,
			Subtitle:    sub,
			Binding:     badge,
			HostState:   hs,
			HasHostData: true,
		})
	}

	return items
}

func (app *App) effectiveHosts() []client.HostState {
	if len(app.hosts) > 0 {
		return app.hosts
	}
	seen := make(map[string]bool)
	var out []client.HostState
	for _, pg := range app.projects {
		hid := pg.HostID
		if hid == "" {
			hid = "host-" + pg.HostCapsule
		}
		if seen[hid] {
			continue
		}
		seen[hid] = true
		mode := protocol.TransportLocal
		if strings.Contains(pg.HostCapsule, "SSH") {
			mode = protocol.TransportSSH
		} else if strings.Contains(pg.HostCapsule, "WSS") {
			mode = protocol.TransportWSS
		} else if strings.Contains(pg.HostCapsule, "Relay") {
			mode = protocol.TransportRelay
		}
		out = append(out, client.HostState{
			Host: protocol.HostInfo{
				ID:            hid,
				Name:          pg.HostCapsule,
				Mode:          mode,
				Address:       "127.0.0.1",
				ZeroTelemetry: true,
			},
			ActiveMode: mode,
			Phase:      client.PhaseDisconnected,
		})
	}
	return out
}

func (app *App) filterPickerItems(all []pickerItem) []pickerItem {
	type scored struct {
		item  pickerItem
		score int
		order int
	}
	q := strings.TrimSpace(ensureString(&app.pickerQuery).Peek())
	activeCat := app.pickerCategory
	if !app.activeProjectIsGit() && activeCat == pickerCatFiles {
		activeCat = pickerCatAll
	}
	var matches []scored
	for idx, it := range all {
		if activeCat != "" && activeCat != pickerCatAll && it.Category != activeCat {
			continue
		}
		if q == "" {
			matches = append(matches, scored{item: it, score: 1, order: idx})
			continue
		}
		haystack := it.Category + " " + app.localizedPickerCategory(it.Category) + " " + it.Title + " " + it.Subtitle + " " + it.Binding
		if sc, ok := fuzzyScore(q, haystack); ok {
			matches = append(matches, scored{item: it, score: sc, order: idx})
		}
	}
	if q != "" {
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].score != matches[j].score {
				return matches[i].score > matches[j].score
			}
			return matches[i].order < matches[j].order
		})
	}
	out := make([]pickerItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}

func fuzzyScore(query, target string) (int, bool) {
	ql := strings.ToLower(strings.TrimSpace(query))
	if ql == "" {
		return 1, true
	}
	tl := strings.ToLower(target)
	if strings.Contains(tl, ql) {
		bonus := 200
		if strings.HasPrefix(tl, ql) {
			bonus += 100
		}
		return bonus - len(tl)/8, true
	}
	qRunes := []rune(ql)
	tRunes := []rune(tl)
	qi := 0
	score := 0
	lastMatch := -2
	for ti, tr := range tRunes {
		if tr == qRunes[qi] {
			score += 10
			if ti == lastMatch+1 {
				score += 12
			}
			if ti == 0 || !unicode.IsLetter(tRunes[ti-1]) && !unicode.IsDigit(tRunes[ti-1]) {
				score += 8
			}
			lastMatch = ti
			qi++
			if qi == len(qRunes) {
				return score, true
			}
		}
	}
	return 0, false
}

func (app *App) executePickerItem(it pickerItem) {
	app.pickerExecuted = true
	switch it.Category {
	case pickerCatThreads:
		if it.Thread != nil {
			app.selectActiveThread(it.Thread)
		}
		ensureBool(&app.pickerOpen).Set(false)
		app.returnToNormalFocus(vim.CtxTimeline)

	case pickerCatFiles:
		if !app.activeProjectIsGit() {
			ensureBool(&app.pickerOpen).Set(false)
			app.returnToNormalFocus(app.restoredOverlayContext())
			break
		}
		app.activeHunkIdx = 0
		app.selectDiffFile(it.FileIdx)
		app.rightPanelOpen = true
		app.rightTab = rightTabDiff
		ensureBool(&app.pickerOpen).Set(false)
		app.returnToNormalFocus(vim.CtxDiff)
		app.notifyShell()
		app.notifyDiff()
		app.notifyPlan()

	case pickerCatActions:
		ensureBool(&app.pickerOpen).Set(false)
		prevCtx := app.restoredOverlayContext()
		app.returnToNormalFocus(prevCtx)
		if it.ActionSpec.ID != "" {
			if err := app.vim.Registry().Execute(it.ActionSpec.ID, nil); err != nil {
				app.showToastError(err.Error())
			}
		}

	case pickerCatHosts:
		ensureBool(&app.pickerOpen).Set(false)
		app.openSettings(settingsPageHosts)
	}
	app.notifyOverlay()
}

func (app *App) poolSnapshotOrEmpty() client.StateSnapshot {
	if app.pool != nil {
		return app.pool.Snapshot()
	}
	return client.StateSnapshot{}
}

func (app *App) renderPickerModal(_ ThemeSpec) {
	open := ensureBool(&app.pickerOpen)
	onSignalFall(open, func() {
		if !app.pickerExecuted {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.pickerExecuted = false
		app.notifyOverlay()
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		querySig := ensureString(&app.pickerQuery)

		filteredMemo := ui.NewMemoFunc(func() []pickerItem {
			querySig.Get()
			app.overlayRev.Get()
			app.sidebarRev.Get()
			app.diffRev.Get()
			app.settingsRev.Get()
			return app.filterPickerItems(app.collectPickerItems())
		}, nil)

		backdrop.Key("picker-modal-backdrop").Style(
			style.Padding(style.Pad(Space5)),
			transitionModalBackdrop().attr(),
			style.Background(func() style.Color {
				app.themeRev.Get()
				return app.currentTheme().Tokens.BackdropScrim
			}),
		)
		panel.Key("picker-modal-panel")
		animateModalPanelEnter(panel)
		panel.Style(
			style.Width(860),
			style.MaxWidth(style.Percent(94)),
			style.Height(520),
			style.MaxHeight(style.Percent(88)),
			style.Padding(14),
			style.Gap(SpaceSnug),
			style.BorderWidth(1),
			style.Radius(RadiusCard),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				spec := app.currentTheme()
				return style.Of(
					style.Background(spec.ComposerBg),
					style.BorderColor(spec.Tokens.HairlineBorder),
					style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: spec.Tokens.ModalShadow}),
				)
			}),
		)

		// Header + Filter Input + Category Tabs
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(func() string {
				app.shellRev.Get()
				return "⌘ " + app.msgs().PickerTitle()
			}).Style(style.FontSize(13), style.FontWeight(style.Bold))
			ui.Spacer()
			ui.Text(func() string {
				app.shellRev.Get()
				return app.msgs().PickerSelectHint()
			}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})

		cats := []struct {
			id      string
			labelFn func() string
		}{
			{pickerCatAll, func() string { app.shellRev.Get(); return app.msgs().PickerTabAll() }},
			{pickerCatThreads, func() string { app.shellRev.Get(); return app.msgs().PickerTabThreads() }},
			{pickerCatFiles, func() string { app.shellRev.Get(); return app.msgs().PickerTabFiles() }},
			{pickerCatActions, func() string { app.shellRev.Get(); return app.msgs().PickerTabActions() }},
			{pickerCatHosts, func() string { app.shellRev.Get(); return app.msgs().PickerTabHosts() }},
		}

		inp := ui.TextInput(querySig).
			Placeholder(func() string {
				app.shellRev.Get()
				return app.msgs().PickerPlaceholder()
			}).
			OnTextKey(func(k ui.TextKey) bool {
				liveFiltered := func() []pickerItem {
					return app.filterPickerItems(app.collectPickerItems())
				}
				switch k.Key {
				case ui.KeyEscape:
					if k.Mods == 0 {
						app.closePicker()
						return true
					}
				case ui.KeyDown:
					if items := liveFiltered(); len(items) > 0 {
						app.pickerIdx = (app.pickerIdx + 1) % len(items)
						app.pickerList.ScrollIntoView(app.pickerIdx)
						app.notifyOverlay()
					}
					return true
				case ui.KeyUp:
					if items := liveFiltered(); len(items) > 0 {
						app.pickerIdx = (app.pickerIdx - 1 + len(items)) % len(items)
						app.pickerList.ScrollIntoView(app.pickerIdx)
						app.notifyOverlay()
					}
					return true
				case ui.KeyTab:
					visibleCats := make([]string, 0, len(cats))
					isGit := app.activeProjectIsGit()
					for _, cat := range cats {
						if !isGit && cat.id == pickerCatFiles {
							continue
						}
						visibleCats = append(visibleCats, cat.id)
					}
					if len(visibleCats) == 0 {
						return true
					}
					cur := 0
					for ci, cid := range visibleCats {
						if cid == app.pickerCategory {
							cur = ci
							break
						}
					}
					delta := 1
					if k.Mods&ui.Shift != 0 {
						delta = -1
					}
					next := (cur + delta + len(visibleCats)) % len(visibleCats)
					app.pickerCategory = visibleCats[next]
					app.pickerIdx = 0
					app.pickerList.ScrollIntoView(0)
					app.notifyOverlay()
					return true
				case ui.KeyN, ui.KeyJ:
					if k.Mods&ui.Ctrl != 0 && k.Mods&(ui.Super|ui.Alt) == 0 {
						if items := liveFiltered(); len(items) > 0 {
							app.pickerIdx = (app.pickerIdx + 1) % len(items)
							app.pickerList.ScrollIntoView(app.pickerIdx)
							app.notifyOverlay()
						}
						return true
					}
				case ui.KeyP, ui.KeyK:
					if k.Mods&ui.Ctrl != 0 && k.Mods&(ui.Super|ui.Alt) == 0 {
						if items := liveFiltered(); len(items) > 0 {
							app.pickerIdx = (app.pickerIdx - 1 + len(items)) % len(items)
							app.pickerList.ScrollIntoView(app.pickerIdx)
							app.notifyOverlay()
						}
						return true
					}
				case ui.KeyEnter:
					if items := liveFiltered(); len(items) > 0 {
						idx := max(0, min(app.pickerIdx, len(items)-1))
						app.executePickerItem(items[idx])
					}
					return true
				}
				return false
			}).Key("picker-query-input").
			Ref(&app.pickerInputHandle).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().PickerPlaceholder()
			}).
			Style(style.Width(style.Fill))

		if app.pickerFocusPending {
			app.pickerFocusPending = false
			inp.AutoFocus()
		}
		inp.OnChange(func() {
			app.pickerIdx = 0
			app.pickerList.ScrollIntoView(0)
			app.notifyOverlay()
		})

		// Category Filter Pills
		ui.Row().Key("picker-category-tabs").Role(ui.RoleTabList).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			for _, cat := range cats {
				cat := cat
				renderCatTab := func() {
					activeFn := func() bool {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.sidebarRev.Get()
						effCat := app.pickerCategory
						if !app.activeProjectIsGit() && effCat == pickerCatFiles {
							effCat = pickerCatAll
						}
						return effCat == cat.id
					}
					btn := ui.Button(cat.labelFn).Key("picker-cat-" + cat.id).
						Role(ui.RoleTab).
						Checked(activeFn).
						KeepFocus().
						Style(
							style.Padding(3, 10),
							transitionInteractiveColors().attr(),
							style.Dynamic(func() style.Attr {
								if activeFn() {
									return style.Of(
										style.Background(style.Palette.SurfaceHover),
										style.BorderWidth(1),
										style.BorderColor(style.Palette.Accent),
									)
								}
								return style.Of(
									style.Hover(style.Background(style.Palette.SurfaceHover)),
									style.Pressed(style.Background(style.Palette.SurfaceHover)),
								)
							}),
						)
					btn.OnClick(func() {
						app.pickerCategory = cat.id
						app.pickerIdx = 0
						app.pickerList.ScrollIntoView(0)
						app.notifyOverlay()
					})
				}
				if cat.id == pickerCatFiles {
					ui.Show(func() bool {
						app.shellRev.Get()
						app.sidebarRev.Get()
						app.overlayRev.Get()
						return app.activeProjectIsGit()
					}, renderCatTab)
				} else {
					renderCatTab()
				}
			}
		})

		// Dual-Column Body: Left Scrollable List + Right Live Preview Pane
		ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.Gap(12)).Children(func() {
			// Left Column
			ui.Box().Key("picker-left-pane").
				Style(
					style.Width(360),
					style.Height(style.Fill),
					style.Padding(4),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Border),
					style.Radius(8),
					style.Background(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().SidebarBg
					}),
				).
				Children(func() {
					ui.Show(func() bool {
						return len(filteredMemo.Get()) == 0
					}, func() {
						ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(20, 12)).Children(func() {
							ui.Text(func() string {
								app.shellRev.Get()
								return app.msgs().PickerEmpty(querySig.Get())
							}).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						})
					}, func() {
						bindList(&app.pickerList, ui.List(filteredMemo, func(it pickerItem) string {
							return it.ID
						}, func(it pickerItem, r ui.ListRow) {
							selectedFn := func() bool {
								app.overlayRev.Get()
								querySig.Get()
								items := filteredMemo.Get()
								if len(items) == 0 {
									return false
								}
								cur := max(0, min(app.pickerIdx, len(items)-1))
								return r.Index() == cur
							}
							row := ui.Row().Key("picker-row-"+it.ID).
								Role(ui.RoleOption).
								Checked(selectedFn).
								Label(it.Title).
								Style(
									style.Width(style.Fill),
									style.Padding(6, 8),
									style.Gap(8),
									style.BorderWidth(1),
									style.BorderColor(style.Transparent),
									style.Radius(6),
									style.Align(style.Center),
									style.Cursor(style.CursorPointer),
									transitionInteractiveColors().attr(),
									style.Dynamic(func() style.Attr {
										if selectedFn() {
											return style.Of(
												style.Background(style.Palette.SurfaceHover),
												style.BorderColor(style.Palette.Accent.Alpha(0.35)),
											)
										}
										return style.Of(
											style.Hover(style.Background(style.Palette.Surface)),
											style.Pressed(style.Background(style.Palette.Surface)),
										)
									}),
								)

							row.OnClick(func() {
								app.pickerIdx = r.Index()
								app.executePickerItem(it)
							})
							row.Children(func() {
								ui.Text(func() string {
									app.shellRev.Get()
									return app.localizedPickerCategory(it.Category)
								}).Style(
									style.FontSize(10),
									style.FontWeight(style.Bold),
									style.TextColor(style.Palette.Accent),
									style.Background(style.Palette.Accent.Alpha(0.14)),
									style.Padding(1, 5),
									style.Radius(4),
								)
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									ui.Text(it.Title).Style(style.FontSize(12), style.FontWeight(style.Bold), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle()
									if it.Subtitle != "" {
										ui.Text(it.Subtitle).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle()
									}
								})
								if it.Binding != "" {
									ui.Text(it.Binding).
										Style(
											style.FontSize(10),
											style.MaxWidth(116),
											style.SingleLine(true),
											style.TextColor(style.Palette.TextMuted),
											style.Background(style.Palette.Surface),
											style.Padding(1, 5),
											style.Radius(4),
										).TruncateMiddle().
										Tooltip(it.Binding)
								}
							})
						})).Key("picker-left-scroll").
							Role(ui.RoleListBox).
							Label(func() string {
								app.shellRev.Get()
								return app.msgs().PickerTitle()
							}).
							Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(4))
					})
				})

			// Right Column: Live Preview Pane
			ui.ScrollView().Key("picker-preview-scroll").
				Style(
					style.Grow(1),
					style.Height(style.Fill),
					style.Padding(12),
					style.Background(style.Palette.Surface),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Border),
					style.Radius(8),
				).
				Children(func() {
					ui.Dynamic(func() {
						items := filteredMemo.Get()
						app.overlayRev.Get()
						app.themeRev.Get()
						app.shellRev.Get()
						if len(items) == 0 {
							ui.Text(app.msgs().PickerSelectHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							return
						}
						idx := max(0, min(app.pickerIdx, len(items)-1))
						app.renderPickerPreview(app.currentTheme(), items[idx])
					})
				})
		})
	})
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}

func (app *App) localizedPickerCategory(cat string) string {
	m := app.msgs()
	switch normalizePickerCategory(cat) {
	case pickerCatThreads:
		return m.PickerTabThreads()
	case pickerCatFiles:
		return m.PickerTabFiles()
	case pickerCatActions:
		return m.PickerTabActions()
	case pickerCatHosts:
		return m.PickerTabHosts()
	default:
		return m.PickerTabAll()
	}
}

func (app *App) localizedSessionStatus(st protocol.SessionStatus) string {
	m := app.msgs()
	switch st {
	case protocol.SessionRunning:
		return m.StatusRunning()
	case protocol.SessionWaitingApproval:
		return m.StatusWaitingApproval()
	case protocol.SessionError:
		return m.StatusError()
	default:
		return m.StatusIdle()
	}
}

func (app *App) localizedMessageRole(role protocol.MessageRole) string {
	m := app.msgs()
	switch role {
	case protocol.RoleUser:
		return m.RoleUserLabel()
	case protocol.RoleAssistant:
		return m.RoleAssistantLabel()
	case protocol.RoleSystem:
		return m.RoleSystemLabel()
	default:
		return strings.ToUpper(string(role))
	}
}

func (app *App) localizedContextName(ctx vim.Context) string {
	m := app.msgs()
	switch ctx {
	case "", vim.CtxChat, vim.CtxTimeline:
		return m.CtxNameTimeline()
	case vim.CtxComposer:
		return m.CtxNameComposer()
	case vim.CtxCompletion:
		return m.CtxNameCompletion()
	case vim.CtxSidebar:
		return m.CtxNameSidebar()
	case vim.CtxDiff:
		return m.CtxNameDiff()
	case vim.CtxPTY:
		return m.CtxNamePTY()
	case vim.CtxApproval:
		return m.CtxNameApproval()
	case vim.CtxPicker:
		return m.CtxNamePicker()
	case vim.CtxOverlay:
		return m.CtxNameOverlay()
	case vim.CtxGlobal:
		return m.CtxNameGlobal()
	default:
		return string(ctx)
	}
}

func (app *App) localizedWhichKeyGroup(groupID, key, fallback string) string {
	m := app.msgs()
	switch groupID {
	case "approval":
		return m.WhichKeyGroupApproval()
	case "diff":
		return m.WhichKeyGroupDiff()
	case "open":
		return m.WhichKeyGroupOpen()
	case "picker":
		return m.WhichKeyGroupPicker()
	case "window":
		return m.WhichKeyGroupWindow()
	case "fold_view":
		return m.WhichKeyGroupFoldView()
	case "yank":
		return m.WhichKeyGroupYank()
	case "prev":
		return m.WhichKeyGroupPrev()
	case "next":
		return m.WhichKeyGroupNext()
	case "goto":
		return m.WhichKeyGroupGoto()
	default:
		if fallback != "" {
			return fallback
		}
		return "+" + key
	}
}

func (app *App) localizedActionDesc(actionID, fallback string) string {
	m := app.msgs()
	switch actionID {
	case vim.ActionModeNormal:
		return m.ActionDescModeNormal()
	case vim.ActionModeInsert:
		return m.ActionDescModeInsert()
	case vim.ActionModeTerminal:
		return m.ActionDescModeTerminal()
	case vim.ActionNavLeft:
		return m.ActionDescNavLeft()
	case vim.ActionNavDown:
		return m.ActionDescNavDown()
	case vim.ActionNavUp:
		return m.ActionDescNavUp()
	case vim.ActionNavRight:
		return m.ActionDescNavRight()
	case vim.ActionNavDownFast:
		return m.ActionDescNavDownFast()
	case vim.ActionNavUpFast:
		return m.ActionDescNavUpFast()
	case vim.ActionNavLineStart:
		return m.ActionDescNavLineStart()
	case vim.ActionNavLineEnd:
		return m.ActionDescNavLineEnd()
	case vim.ActionNavTop:
		return m.ActionDescNavTop()
	case vim.ActionNavBottom:
		return m.ActionDescNavBottom()
	case vim.ActionPaneLeft:
		return m.ActionDescPaneLeft()
	case vim.ActionPaneDown:
		return m.ActionDescPaneDown()
	case vim.ActionPaneUp:
		return m.ActionDescPaneUp()
	case vim.ActionPaneRight:
		return m.ActionDescPaneRight()
	case vim.ActionPaneTimeline:
		return m.ActionDescPaneTimeline()
	case vim.ActionPaneComposer:
		return m.ActionDescPaneComposer()
	case vim.ActionPaneCycle:
		return m.ActionDescPaneCycle()
	case vim.ActionPanePrev:
		return m.ActionDescPanePrev()
	case vim.ActionToggleSidebar:
		return m.ActionDescToggleSidebar()
	case vim.ActionToggleTerminal:
		return m.ActionDescToggleTerminal()
	case vim.ActionToggleRightPanel:
		return m.ActionDescToggleRightPanel()
	case vim.ActionPickerOpen:
		return m.ActionDescPickerOpen()
	case vim.ActionCommandOpen:
		return m.ActionDescCommandOpen()
	case vim.ActionComposerSubmit:
		return m.ActionDescComposerSubmit()
	case vim.ActionComposerNewline:
		return m.ActionDescComposerNewline()
	case vim.ActionCompletionNext:
		return m.ActionDescCompletionNext()
	case vim.ActionCompletionPrev:
		return m.ActionDescCompletionPrev()
	case vim.ActionCompletionAccept:
		return m.ActionDescCompletionAccept()
	case vim.ActionCompletionDismiss:
		return m.ActionDescCompletionDismiss()
	case vim.ActionFlashStart:
		return m.ActionDescFlashStart()
	case vim.ActionWhichKeyShow:
		return m.ActionDescWhichKeyShow()
	case vim.ActionShortcutsOpen:
		return m.ActionDescShortcutsOpen()
	case vim.ActionCycleTheme:
		return m.ActionDescCycleTheme()
	case vim.ActionToggleLocale:
		return m.ActionDescToggleLocale()
	case vim.ActionTogglePreset:
		return m.ActionDescTogglePreset()
	case vim.ActionToggleVimMode:
		return m.ActionToggleVimModeDesc()
	case vim.ActionNewThread:
		return m.ActionDescNewThread()
	case actionNewThreadProjectPicker:
		return m.ActionDescNewThreadChooseProject()
	case vim.ActionSessionSelect1, vim.ActionSessionSelect2, vim.ActionSessionSelect3,
		vim.ActionSessionSelect4, vim.ActionSessionSelect5, vim.ActionSessionSelect6,
		vim.ActionSessionSelect7, vim.ActionSessionSelect8, vim.ActionSessionSelect9:
		if slot, ok := vim.SessionSelectSlotForAction(actionID); ok {
			return m.ActionDescSelectSessionSlot(slot)
		}
		return fallback
	case actionRemoteHostsOpen:
		return m.ActionDescRemoteHosts()
	case actionProjectOpenModal:
		return m.ActionDescOpenProject()
	case actionProjectMoveUp:
		return m.ProjectActionMoveUp()
	case actionProjectMoveDown:
		return m.ProjectActionMoveDown()
	case actionSettingsOpen:
		return m.ActionDescSettingsOpen()
	case actionSettingsClose:
		return m.ActionDescSettingsClose()
	case actionUsageOpen:
		return m.ActionDescUsageOpen()
	case actionArchivedOpen:
		return m.ArchivedSessionsTitle()
	case actionAppCheckUpdates:
		return m.ActionAppCheckUpdates()
	case actionHarnessesOpen:
		return m.ActionDescHarnessesOpen()
	case actionHarnessCheckUpdates:
		return m.ActionDescHarnessCheckUpdates()
	case actionHarnessUpgradeAll:
		return m.ActionDescHarnessUpgradeAll()
	case actionOpenInEditor:
		return m.ActionDescOpenEditor()
	case actionSwitchHarness:
		return m.ActionDescSwitchHarness()
	case actionSelectModel:
		return m.ModelPickerLabel()
	case actionSelectAccess:
		return m.ComposerAccessLabel()
	case actionSelectWorktree:
		return m.ActionDescSelectWorktree()
	case actionToggleEnvMode:
		return m.ActionDescToggleEnvMode()
	case actionRefreshModels:
		return m.ActionDescRefreshModels()
	case actionPeerSetPolicy:
		return m.ActionDescPeerSetPolicy()
	case actionPeerJumpToThread:
		return m.ActionDescPeerJumpToThread()
	case vim.ActionTimelineToggleFold:
		return m.ActionDescToggleFold()
	case vim.ActionTimelineScrollDown:
		return m.ActionDescTimelineScrollDown()
	case vim.ActionTimelineScrollUp:
		return m.ActionDescTimelineScrollUp()
	case vim.ActionTimelineHalfDown:
		return m.ActionDescTimelineHalfDown()
	case vim.ActionTimelineHalfUp:
		return m.ActionDescTimelineHalfUp()
	case vim.ActionTimelinePageDown:
		return m.ActionDescTimelinePageDown()
	case vim.ActionTimelinePageUp:
		return m.ActionDescTimelinePageUp()
	case vim.ActionTimelineCenter:
		return m.ActionDescTimelineCenter()
	case vim.ActionTimelineTopAlign:
		return m.ActionDescTimelineTopAlign()
	case vim.ActionTimelineBotAlign:
		return m.ActionDescTimelineBotAlign()
	case vim.ActionTimelineMsgNext:
		return m.ActionDescTimelineMsgNext()
	case vim.ActionTimelineMsgPrev:
		return m.ActionDescTimelineMsgPrev()
	case vim.ActionTimelineCodeNext:
		return m.ActionDescTimelineCodeNext()
	case vim.ActionTimelineCodePrev:
		return m.ActionDescTimelineCodePrev()
	case vim.ActionTimelineYankMsg:
		return m.ActionDescTimelineYankMsg()
	case vim.ActionTimelineYankCode:
		return m.ActionDescTimelineYankCode()
	case vim.ActionTimelineVisualChar:
		return m.ActionDescTimelineVisualChar()
	case vim.ActionTimelineVisualLine:
		return m.ActionDescTimelineVisualLine()
	case vim.ActionSearchForward:
		return m.ActionDescSearchForward()
	case vim.ActionSearchBackward:
		return m.ActionDescSearchBackward()
	case vim.ActionSearchNext:
		return m.ActionDescSearchNext()
	case vim.ActionSearchPrev:
		return m.ActionDescSearchPrev()
	case vim.ActionBufInsertAfter:
		return m.ActionDescBufInsertAfter()
	case vim.ActionBufInsertLineStart:
		return m.ActionDescBufInsertLineStart()
	case vim.ActionBufInsertLineEnd:
		return m.ActionDescBufInsertLineEnd()
	case vim.ActionBufOpenBelow:
		return m.ActionDescBufOpenBelow()
	case vim.ActionBufOpenAbove:
		return m.ActionDescBufOpenAbove()
	case vim.ActionSidebarSearch:
		return m.ActionDescSidebarSearch()
	case vim.ActionSidebarRename:
		return m.ActionDescSidebarRename()
	case vim.ActionSidebarToggleFold:
		return m.ActionDescSidebarToggleFold()
	case vim.ActionSessionSleep:
		return m.ActionDescSessionSleep()
	case vim.ActionSessionToggleUnread:
		return m.ActionDescSessionToggleUnread()
	case vim.ActionSessionToggleMute:
		return m.ActionDescSessionToggleMute()
	case vim.ActionSessionTogglePin:
		return m.ActionDescSessionTogglePin()
	case vim.ActionSessionDelete:
		return m.ActionDescSessionDelete()
	case vim.ActionRightTabNext:
		return m.ActionDescRightTabNext()
	case vim.ActionRightTabPrev:
		return m.ActionDescRightTabPrev()
	case vim.ActionRightTabDiff:
		return m.ActionDescRightTabDiff()
	case vim.ActionRightTabFiles:
		return m.ActionDescRightTabFiles()
	case vim.ActionRightTabPlan:
		return m.ActionDescRightTabPlan()
	case vim.ActionToggleCommitPopover:
		return m.ActionDescToggleCommit()
	case vim.ActionDiffAddNote:
		return m.ActionDescDiffAddNote()
	case vim.ActionDiffSendAllNotes:
		return m.ActionDescDiffSendNotes()
	case vim.ActionDiffApplyHunk:
		return m.ActionDescDiffKeepHunk()
	case vim.ActionDiffRevertHunk:
		return m.ActionDescDiffRevertHunk()
	case vim.ActionDiffHunkNext:
		return m.ActionDescDiffHunkNext()
	case vim.ActionDiffHunkPrev:
		return m.ActionDescDiffHunkPrev()
	case vim.ActionDiffFileNext:
		return m.ActionDescDiffFileNext()
	case vim.ActionDiffFilePrev:
		return m.ActionDescDiffFilePrev()
	case vim.ActionPTYLeave:
		return m.ActionDescPTYLeave()
	case vim.ActionApprovalOnce:
		return m.ActionDescApprovalOnce()
	case vim.ActionApprovalSession:
		return m.ActionDescApprovalSession()
	case vim.ActionApprovalDeny:
		return m.ActionDescApprovalDeny()
	case vim.ActionApprovalFocus:
		return m.ActionDescApprovalFocus()
	case vim.ActionApprovalPeekToggle:
		return m.ActionDescApprovalPeek()
	case vim.ActionApprovalPeekNext:
		return m.ApprovalPeekTitle() + " · " + m.ApprovalPeekNext()
	case vim.ActionApprovalPeekPrev:
		return m.ApprovalPeekTitle() + " · " + m.ApprovalPeekPrev()
	case vim.ActionApprovalPeekDefer:
		return m.ApprovalPeekTitle() + " · " + m.ApprovalPeekDefer()
	case vim.ActionApprovalPeekJumpSession:
		return m.ApprovalPeekTitle() + " · " + m.ApprovalPeekOpenSession()
	case vim.ActionToggleIME:
		return m.ActionDescToggleIME()
	case vim.ActionComposerQueue:
		return m.ComposerQueue()
	case vim.ActionComposerSteer:
		return m.ComposerSteer()
	case vim.ActionTurnStop:
		return m.ComposerStop()
	case vim.ActionSidebarViewAttention:
		return m.ActionDescSidebarViewAttention()
	case vim.ActionSidebarViewProjects:
		return m.ActionDescSidebarViewProjects()
	case vim.ActionSidebarViewStatus:
		return m.ActionDescSidebarViewStatus()
	case vim.ActionSidebarViewHost:
		return m.ActionDescSidebarViewHost()
	case vim.ActionSidebarViewHarness:
		return m.ActionDescSidebarViewHarness()
	case vim.ActionSidebarViewRecent:
		return m.ActionDescSidebarViewRecent()
	case vim.ActionSidebarSortUpdated:
		return m.ActionDescSidebarSortUpdated()
	case vim.ActionSidebarSortCreated:
		return m.ActionDescSidebarSortCreated()
	case vim.ActionSidebarSortManual:
		return m.ActionDescSidebarSortManual()
	case vim.ActionSidebarToggleGroupMenu:
		return m.ActionDescSidebarToggleGroupMenu()
	case vim.ActionSidebarCycleView:
		return m.ActionDescSidebarCycleView()
	case vim.ActionJumpNextNeedsYou:
		return m.SidebarJumpNeedsYou()
	case vim.ActionDiffToggleOrder:
		return m.SettingsRowDiffOrder()
	case vim.ActionTimelineToggleTools:
		return m.ActionDescToggleFold()
	case vim.ActionPlanEditToggle:
		return m.PlanEditBtn()
	case vim.ActionToggleInsetCards:
		return m.SettingsRowInsetCards()
	case vim.ActionToggleSound:
		return m.SettingsRowSoundEnabled()
	case actionToggleDesktopNotify:
		return m.SettingsRowDesktopNotify()
	}
	if fallback != "" {
		return fallback
	}
	return actionID
}

func (app *App) renderPickerPreview(spec ThemeSpec, it pickerItem) {
	m := app.msgs()

	ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(app.localizedPickerCategory(it.Category)).
				Style(
					style.FontSize(10),
					style.FontWeight(style.Bold),
					style.TextColor(style.Palette.Accent),
					style.Background(style.Palette.Accent.Alpha(0.14)),
					style.Padding(2, 6),
					style.Radius(4),
				)
			ui.Text(it.Title).Style(style.FontSize(14), style.FontWeight(style.Bold), style.Grow(1))
		})

		switch it.Category {
		case pickerCatThreads:
			if th := it.Thread; th != nil {
				isGit := app.threadIsGit(th)
				if isGit {
					ui.Textf("%s · %s · %s (%s)", th.ProjectName, th.HostCapsule, th.WorktreeName, th.SourceBranch()).
						Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				} else {
					ui.Textf("%s · %s", th.ProjectName, th.HostCapsule).
						Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Text(app.localizedSessionStatus(th.Status)).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
					if isGit {
						ui.Textf("+%d", th.Additions).Style(style.FontSize(11), style.TextColor(spec.BadgeAddition))
						ui.Textf("-%d", th.Deletions).Style(style.FontSize(11), style.TextColor(spec.BadgeDeletion))
					}
				})
				start := max(0, len(th.Messages)-3)
				for _, msg := range th.Messages[start:] {
					ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(4), style.Background(spec.ComposerBg), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
						roleLabel := app.localizedMessageRole(msg.Role)
						if msg.PeerCard != nil {
							kindLabel, _, _, _ := app.peerKindBadge(spec, msg.PeerCard.Kind)
							roleLabel = app.formatPeerSenderTag(msg.PeerCard) + " · " + kindLabel
						}
						ui.Text(roleLabel).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
						snippet := truncateRunes(msg.Content, 220)
						if len([]rune(msg.Content)) > 220 {
							snippet += "…"
						}
						ui.Text(snippet).Style(style.FontSize(12))
					})
				}
			}

		case pickerCatFiles:
			ui.Text(it.Subtitle).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			app.ensureActiveDiffPatchParsedOnly()
			var preview string
			if it.FileIdx >= 0 && it.FileIdx < len(app.parsedPatches) {
				preview = editor.FormatPatch([]editor.FilePatch{app.parsedPatches[it.FileIdx]})
			}
			if preview == "" {
				preview = m.DiffEmptyHint()
			}
			if len([]rune(preview)) > 900 {
				preview = truncateRunes(preview, 900) + "\n…"
			}
			ui.Text(preview).Style(style.FontSize(11), style.TextColor(style.Palette.Text))

		case pickerCatActions:
			ui.Text(it.Subtitle).Style(style.FontSize(12))
			if it.Binding != "" {
				ui.Text(it.Binding).
					Style(
						style.FontSize(12),
						style.FontWeight(style.Bold),
						style.TextColor(style.Palette.Accent),
						style.Background(style.Palette.Accent.Alpha(0.14)),
						style.Padding(4, 8),
						style.Radius(6),
					)
			}
			ui.PrimaryButton(m.PickerExecuteAction()).Key("btn-picker-exec").Style(style.Padding(5, 12)).
				OnClick(func() {
					app.executePickerItem(it)
				})

		case pickerCatHosts:
			hs := it.HostState
			ui.Textf("%s · %s", hs.ActiveMode, app.localizedPhase(hs.Phase)).Style(style.FontSize(12))
			if hs.Host.Address != "" {
				ui.Text(hs.Host.Address).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
			if hs.Host.RelayURL != "" {
				ui.Text(hs.Host.RelayURL).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			}
		}
	})
}
