package gui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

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
	app.pickerOpen = true
	app.pickerCategory = normalizePickerCategory(initialCat)
	app.pickerQuery = ""
	app.pickerIdx = 0
	app.pickerFocusPending = true
	app.pickerList.ScrollIntoView(0)
	app.vim.SetMode(vim.ModePicker)
	app.vim.SetContext(vim.CtxPicker)
}

func (app *App) closePicker() {
	if !app.pickerOpen {
		return
	}
	app.pickerExecuted = false
	app.pickerOpen = false
	app.returnToNormalFocus(app.restoredOverlayContext())
}

func (app *App) collectPickerItems() []pickerItem {
	var items []pickerItem

	// 1. Threads
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			items = append(items, pickerItem{
				ID:       "thread:" + th.ID,
				Category: pickerCatThreads,
				Title:    th.Title,
				Subtitle: fmt.Sprintf("%s · %s · %s", pg.Name, th.HostCapsule, th.SourceBranch()),
				Thread:   th,
			})
		}
	}

	// 2. Files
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

	// 3. Actions (dynamically enumerated from ActionRegistry + live Engine bindings,
	//    excluding internal anonymous lua.keymap.* wrappers)
	specs := app.vim.Registry().List()
	actionItems := make([]pickerItem, 0, len(specs))
	for _, spec := range specs {
		if strings.HasPrefix(spec.ID, "lua.keymap.") {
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
	q := strings.TrimSpace(app.pickerQuery)
	var matches []scored
	for idx, it := range all {
		if app.pickerCategory != "" && app.pickerCategory != pickerCatAll && it.Category != app.pickerCategory {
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
		app.pickerOpen = false
		app.returnToNormalFocus(vim.CtxTimeline)

	case pickerCatFiles:
		app.activeHunkIdx = 0
		app.selectDiffFile(it.FileIdx)
		app.rightPanelOpen = true
		app.rightTab = rightTabDiff
		app.pickerOpen = false
		app.returnToNormalFocus(vim.CtxDiff)

	case pickerCatActions:
		app.pickerOpen = false
		prevCtx := app.restoredOverlayContext()
		app.returnToNormalFocus(prevCtx)
		if it.ActionSpec.ID != "" {
			if err := app.vim.Registry().Execute(it.ActionSpec.ID, nil); err != nil {
				app.showToastError(err.Error())
			}
		}

	case pickerCatHosts:
		app.pickerOpen = false
		app.openSettings(settingsPageHosts)
	}
}

func (app *App) poolSnapshotOrEmpty() client.StateSnapshot {
	if app.pool != nil {
		return app.pool.Snapshot()
	}
	return client.StateSnapshot{}
}

func (app *App) renderPickerModal(c *ui.Context, spec ThemeSpec) {
	if !app.pickerOpen {
		if app.pickerWasOpen {
			app.pickerWasOpen = false
			if app.vim.Mode() == vim.ModePicker {
				app.returnToNormalFocus(app.restoredOverlayContext())
			}
		}
		return
	}
	app.pickerWasOpen = true
	t := c.Theme()
	m := app.msgs()

	allItems := app.collectPickerItems()
	filtered := app.filterPickerItems(allItems)
	if len(filtered) == 0 {
		app.pickerIdx = 0
	} else {
		app.pickerIdx = max(0, min(app.pickerIdx, len(filtered)-1))
	}

	dlg := ui.DialogBase(c.Key("picker-modal-backdrop"), &app.pickerOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(spec.Tokens.BackdropScrim).Padding(Space5).Transition(transitionModalBackdrop())
		panel.Key("picker-modal-panel")
		animateModalPanelEnter(c, panel)
		panel.Width(860).
			MaxWidthPercent(94).
			Height(520).
			MaxHeightPercent(88).
			Padding(14).
			Gap(SpaceSnug).
			Background(spec.ComposerBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusCard).
			Shadow(0, 12, 32, 0, spec.Tokens.ModalShadow).
			Children(func() {
				// Header + Filter Input + Category Tabs
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "⌘ "+m.PickerTitle()).FontSize(13).Bold()
					ui.Spacer(c)
					ui.Text(c, m.PickerSelectHint()).FontSize(11).TextColor(t.TextMuted)
				})

				cats := []struct {
					id, label string
				}{
					{pickerCatAll, m.PickerTabAll()},
					{pickerCatThreads, m.PickerTabThreads()},
					{pickerCatFiles, m.PickerTabFiles()},
					{pickerCatActions, m.PickerTabActions()},
					{pickerCatHosts, m.PickerTabHosts()},
				}

				inp := ui.TextInput(c.Key("picker-query-input"), &app.pickerQuery).
					Bind(&app.pickerInputHandle).
					Placeholder(m.PickerPlaceholder()).
					Label(m.PickerPlaceholder()).
					FillWidth().
					OnTextKey(func(k ui.TextKey) bool {
						switch k.Key {
						case ui.KeyEscape:
							if k.Mods == 0 {
								app.closePicker()
								return true
							}
						case ui.KeyDown:
							if len(filtered) > 0 {
								app.pickerIdx = (app.pickerIdx + 1) % len(filtered)
								app.pickerList.ScrollIntoView(app.pickerIdx)
							}
							return true
						case ui.KeyUp:
							if len(filtered) > 0 {
								app.pickerIdx = (app.pickerIdx - 1 + len(filtered)) % len(filtered)
								app.pickerList.ScrollIntoView(app.pickerIdx)
							}
							return true
						case ui.KeyTab:
							cur := 0
							for ci, cat := range cats {
								if cat.id == app.pickerCategory {
									cur = ci
									break
								}
							}
							delta := 1
							if k.Mods&ui.Shift != 0 {
								delta = -1
							}
							next := (cur + delta + len(cats)) % len(cats)
							app.pickerCategory = cats[next].id
							app.pickerIdx = 0
							app.pickerList.ScrollIntoView(0)
							return true
						case ui.KeyN, ui.KeyJ:
							if k.Mods&ui.Ctrl != 0 && k.Mods&(ui.Super|ui.Alt) == 0 {
								if len(filtered) > 0 {
									app.pickerIdx = (app.pickerIdx + 1) % len(filtered)
									app.pickerList.ScrollIntoView(app.pickerIdx)
								}
								return true
							}
						case ui.KeyP, ui.KeyK:
							if k.Mods&ui.Ctrl != 0 && k.Mods&(ui.Super|ui.Alt) == 0 {
								if len(filtered) > 0 {
									app.pickerIdx = (app.pickerIdx - 1 + len(filtered)) % len(filtered)
									app.pickerList.ScrollIntoView(app.pickerIdx)
								}
								return true
							}
						case ui.KeyEnter:
							if len(filtered) > 0 && app.pickerIdx < len(filtered) {
								app.executePickerItem(filtered[app.pickerIdx])
							}
							return true
						}
						return false
					})
				if app.pickerFocusPending {
					app.pickerFocusPending = false
					app.pickerInputHandle.Focus(c)
				}
				if inp.Changed() {
					app.pickerIdx = 0
					app.pickerList.ScrollIntoView(0)
				}

				// Category Filter Pills
				ui.Row(c.Key("picker-category-tabs")).Role(ui.RoleTabList).FillWidth().Gap(6).Children(func() {
					for _, cat := range cats {
						active := app.pickerCategory == cat.id
						btn := ui.Button(c.Key("picker-cat-"+cat.id), cat.label).
							Role(ui.RoleTab).
							Selected(active).
							KeepFocus().
							Padding(3, 10).
							Transition(transitionInteractiveColors())
						if active {
							btn.Background(t.SurfaceHover).Border(1, t.Accent)
						}
						if btn.Clicked() {
							app.pickerCategory = cat.id
							app.pickerIdx = 0
							app.pickerList.ScrollIntoView(0)
						}
					}
				})

				// Dual-Column Body: Left Scrollable List + Right Live Preview Pane
				ui.Row(c).Grow(1).FillWidth().Gap(12).Children(func() {
					// Left Column
					app.pickerList.Key = func(i int) any { return filtered[i].ID }
					ui.List(c.Key("picker-left-scroll"), &app.pickerList, len(filtered), func(i int) {
						it := filtered[i]
						selected := i == app.pickerIdx
						row := ui.Row(c.Key("picker-row-"+it.ID)).
							Role(ui.RoleOption).
							Checked(selected).
							Selected(selected).
							Label(it.Title).
							FillWidth().
							Padding(6, 8).
							Gap(8).
							Radius(6).
							AlignItems(ui.Center).
							Cursor(ui.CursorPointer).
							Transition(transitionInteractiveColors())
						if selected {
							row.Background(t.SurfaceHover).Border(1, t.Accent)
						} else if row.Hovered() {
							row.Background(t.Surface)
						}
						if row.Clicked() {
							app.pickerIdx = i
							app.executePickerItem(it)
						}
						row.Children(func() {
							ui.Text(c, app.localizedPickerCategory(it.Category)).
								FontSize(10).
								Bold().
								TextColor(t.Accent).
								Background(t.Accent.Alpha(0.14)).
								Padding(1, 5).
								Radius(4)
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, it.Title).FontSize(12).Bold().SingleLine().TruncateMiddle().MinWidth(0)
								if it.Subtitle != "" {
									ui.Text(c, it.Subtitle).FontSize(11).TextColor(t.TextMuted).SingleLine().TruncateMiddle().MinWidth(0)
								}
							})
							if it.Binding != "" {
								ui.Text(c, it.Binding).
									FontSize(10).
									MaxWidth(116).
									SingleLine().
									TruncateMiddle().
									Tooltip(it.Binding).
									TextColor(t.TextMuted).
									Background(t.Surface).
									Padding(1, 5).
									Radius(4)
							}
						})
					}).
						Role(ui.RoleListBox).
						Label(m.PickerTitle()).
						Width(360).
						FillHeight().
						Padding(4).
						Gap(4).
						Background(spec.SidebarBg).
						Border(1, t.Border).
						Radius(8).
						Children(func() {
							if len(filtered) == 0 {
								ui.Column(c).Fill().Center().Padding(20, 12).Children(func() {
									ui.Text(c, m.PickerEmpty(app.pickerQuery)).FontSize(12).TextColor(t.TextMuted)
								})
							}
						})

					// Right Column: Live Preview Pane
					ui.Scroll(c.Key("picker-preview-scroll")).
						Grow(1).
						FillHeight().
						Padding(12).
						Background(t.Surface).
						Border(1, t.Border).
						Radius(8).
						Children(func() {
							if len(filtered) == 0 || app.pickerIdx >= len(filtered) {
								ui.Text(c, m.PickerSelectHint()).FontSize(12).TextColor(t.TextMuted)
								return
							}
							app.renderPickerPreview(c, spec, filtered[app.pickerIdx])
						})
				})
			})
	})

	if dlg.Dismissed() {
		app.pickerWasOpen = false
		if !app.pickerExecuted {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.pickerExecuted = false
	} else if !app.pickerOpen {
		app.pickerWasOpen = false
		app.pickerExecuted = false
	}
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
	case vim.CtxComposer, vim.CtxCompletion:
		return m.CtxNameComposer()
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
	case actionRemoteHostsOpen:
		return m.ActionDescRemoteHosts()
	case actionProjectOpenModal:
		return m.ActionDescOpenProject()
	case actionSettingsOpen:
		return m.ActionDescSettingsOpen()
	case actionSettingsClose:
		return m.ActionDescSettingsClose()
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
	}
	if fallback != "" {
		return fallback
	}
	return actionID
}

func (app *App) renderPickerPreview(c *ui.Context, spec ThemeSpec, it pickerItem) {
	t := c.Theme()
	m := app.msgs()

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, app.localizedPickerCategory(it.Category)).
				FontSize(10).
				Bold().
				TextColor(t.Accent).
				Background(t.Accent.Alpha(0.14)).
				Padding(2, 6).
				Radius(4)
			ui.Text(c, it.Title).FontSize(14).Bold().Grow(1)
		})

		switch it.Category {
		case pickerCatThreads:
			if th := it.Thread; th != nil {
				ui.Text(c, fmt.Sprintf("%s · %s · %s (%s)", th.ProjectName, th.HostCapsule, th.WorktreeName, th.SourceBranch())).
					FontSize(12).
					TextColor(t.TextMuted)
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, app.localizedSessionStatus(th.Status)).FontSize(11).TextColor(t.Accent)
					ui.Text(c, fmt.Sprintf("+%d", th.Additions)).FontSize(11).TextColor(spec.BadgeAddition)
					ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).FontSize(11).TextColor(spec.BadgeDeletion)
				})
				start := max(0, len(th.Messages)-3)
				for _, msg := range th.Messages[start:] {
					ui.Column(c).FillWidth().Padding(8, 10).Gap(4).Background(spec.ComposerBg).Border(1, t.Border).Radius(6).Children(func() {
						roleLabel := app.localizedMessageRole(msg.Role)
						if msg.PeerCard != nil {
							kindLabel, _, _, _ := app.peerKindBadge(spec, msg.PeerCard.Kind)
							roleLabel = app.formatPeerSenderTag(msg.PeerCard) + " · " + kindLabel
						}
						ui.Text(c, roleLabel).FontSize(10).Bold().TextColor(t.TextMuted)
						snippet := truncateRunes(msg.Content, 220)
						if len([]rune(msg.Content)) > 220 {
							snippet += "…"
						}
						ui.Text(c, snippet).FontSize(12)
					})
				}
			}

		case pickerCatFiles:
			ui.Text(c, it.Subtitle).FontSize(12).TextColor(t.TextMuted)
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
			ui.Text(c, preview).FontSize(11).TextColor(t.Text)

		case pickerCatActions:
			ui.Text(c, it.Subtitle).FontSize(12)
			if it.Binding != "" {
				ui.Text(c, it.Binding).
					FontSize(12).
					Bold().
					TextColor(t.Accent).
					Background(t.Accent.Alpha(0.14)).
					Padding(4, 8).
					Radius(6)
			}
			if ui.PrimaryButton(c.Key("btn-picker-exec"), m.PickerExecuteAction()).
				Padding(5, 12).
				Clicked() {
				app.executePickerItem(it)
			}

		case pickerCatHosts:
			hs := it.HostState
			ui.Text(c, fmt.Sprintf("%s · %s", hs.ActiveMode, app.localizedPhase(hs.Phase))).FontSize(12)
			if hs.Host.Address != "" {
				ui.Text(c, hs.Host.Address).FontSize(12).TextColor(t.TextMuted)
			}
			if hs.Host.RelayURL != "" {
				ui.Text(c, hs.Host.RelayURL).FontSize(11).TextColor(t.TextMuted)
			}
		}
	})
}
