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

func (app *App) openPicker(initialCat string) {
	if initialCat == "" {
		initialCat = pickerCatAll
	}
	app.pickerOpen = true
	app.pickerCategory = initialCat
	app.pickerQuery = ""
	app.pickerIdx = 0
	app.pickerFocusPending = true
	app.vim.SetMode(vim.ModePicker)
	app.vim.SetContext(vim.CtxPicker)
}

func (app *App) closePicker() {
	if !app.pickerOpen {
		return
	}
	app.pickerOpen = false
	app.returnToNormalFocus(vim.CtxChat)
}

func (app *App) collectPickerItems() []pickerItem {
	var items []pickerItem
	m := app.msgs()

	// 1. Threads
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
			items = append(items, pickerItem{
				ID:       "thread:" + th.ID,
				Category: pickerCatThreads,
				Title:    th.Title,
				Subtitle: fmt.Sprintf("%s · %s · %s", pg.Name, th.HostCapsule, th.BranchName),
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

	// 3. Actions (from ActionRegistry)
	reg := app.vim.Registry()
	bindingsByAction := presetActionKeyMap(app.vim.Preset())
	var actionItems []pickerItem
	for _, id := range knownActionIDs() {
		spec, ok := reg.Spec(id)
		if !ok {
			continue
		}
		actionItems = append(actionItems, pickerItem{
			ID:         "action:" + spec.ID,
			Category:   pickerCatActions,
			Title:      spec.ID,
			Subtitle:   spec.Description,
			Binding:    strings.Join(bindingsByAction[spec.ID], ", "),
			ActionSpec: spec,
		})
	}
	sort.Slice(actionItems, func(i, j int) bool {
		return actionItems[i].Title < actionItems[j].Title
	})
	items = append(items, actionItems...)

	// 4. Hosts
	hosts := app.effectiveHosts()
	for _, hs := range hosts {
		sub := fmt.Sprintf("%s · %s", hs.ActiveMode, app.localizedPhase(hs.Phase))
		badge := ""
		if hs.Host.ZeroTelemetry {
			badge = m.SidebarZeroTelemetry()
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
		haystack := it.Category + " " + it.Title + " " + it.Subtitle + " " + it.Binding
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
	switch it.Category {
	case pickerCatThreads:
		if it.Thread != nil {
			for i, th := range app.flatThreads {
				if th.ID == it.Thread.ID {
					app.activeIdx = i
					break
				}
			}
			app.activeThreadID = it.Thread.ID
			app.focusedMsgIdx = -1
			app.vim.SetActiveTarget(it.Thread.ID)
			app.syncActiveThreadPanels(it.Thread, app.poolSnapshotOrEmpty())
		}
		app.closePicker()

	case pickerCatFiles:
		app.selectDiffFile(it.FileIdx)
		app.rightPanelOpen = true
		app.rightTab = rightTabDiff
		app.pickerOpen = false
		app.returnToNormalFocus(vim.CtxDiff)

	case pickerCatActions:
		app.closePicker()
		if it.ActionSpec.ID != "" {
			_ = app.vim.Registry().Execute(it.ActionSpec.ID, nil)
		}

	case pickerCatHosts:
		app.closePicker()
		app.openRemoteHostsModal()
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
				app.returnToNormalFocus(vim.CtxChat)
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

	dlg := ui.DialogBase(c, &app.pickerOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.48)).Padding(24)
		panel.Width(860).
			MaxWidthPercent(94).
			Height(520).
			MaxHeightPercent(88).
			Padding(14).
			Gap(10).
			Background(spec.ComposerBg).
			Border(1, t.Border).
			Radius(12).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.36)).
			Children(func() {
				// Header + Filter Input + Category Tabs
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "⌘ "+m.PickerTitle()).FontSize(13).Bold()
					ui.Spacer(c)
					ui.Text(c, m.PickerSelectHint()).FontSize(11).TextColor(t.TextMuted)
				})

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
								app.pickerIdx = min(len(filtered)-1, app.pickerIdx+1)
							}
							return true
						case ui.KeyUp:
							if len(filtered) > 0 {
								app.pickerIdx = max(0, app.pickerIdx-1)
							}
							return true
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
				}

				// Category Filter Pills
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					cats := []struct {
						id, label string
					}{
						{pickerCatAll, m.PickerTabAll()},
						{pickerCatThreads, m.PickerTabThreads()},
						{pickerCatFiles, m.PickerTabFiles()},
						{pickerCatActions, m.PickerTabActions()},
						{pickerCatHosts, m.PickerTabHosts()},
					}
					for _, cat := range cats {
						btn := ui.Button(c.Key("picker-cat-"+cat.id), cat.label).
							KeepFocus().
							Padding(3, 10)
						if app.pickerCategory == cat.id {
							btn.Background(t.SurfaceHover).Border(1, t.Accent)
						}
						if btn.Clicked() {
							app.pickerCategory = cat.id
							app.pickerIdx = 0
						}
					}
				})

				// Dual-Column Body: Left Scrollable List + Right Live Preview Pane
				ui.Row(c).Grow(1).FillWidth().Gap(12).Children(func() {
					// Left Column
					ui.Scroll(c.Key("picker-left-scroll")).
						Width(360).
						FillHeight().
						Padding(4).
						Background(spec.SidebarBg).
						Border(1, t.Border).
						Radius(8).
						Children(func() {
							if len(filtered) == 0 {
								ui.Column(c).Fill().Center().Padding(20, 12).Children(func() {
									ui.Text(c, m.PickerEmpty(app.pickerQuery)).FontSize(12).TextColor(t.TextMuted)
								})
								return
							}
							ui.Column(c).FillWidth().Gap(4).Children(func() {
								for i, it := range filtered {
									i, it := i, it
									selected := i == app.pickerIdx
									row := ui.Row(c.Key("picker-row-"+it.ID)).
										Role(ui.RoleOption).
										Label(it.Title).
										FillWidth().
										Padding(6, 8).
										Gap(8).
										Radius(6).
										AlignItems(ui.Center).
										Cursor(ui.CursorPointer)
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
										ui.Text(c, strings.ToUpper(it.Category)).
											FontSize(10).
											Bold().
											TextColor(t.Accent).
											Background(t.Accent.Alpha(0.14)).
											Padding(1, 5).
											Radius(4)
										ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
											ui.Text(c, it.Title).FontSize(12).Bold().SingleLine()
											if it.Subtitle != "" {
												ui.Text(c, it.Subtitle).FontSize(11).TextColor(t.TextMuted).SingleLine()
											}
										})
										if it.Binding != "" {
											ui.Text(c, it.Binding).
												FontSize(10).
												TextColor(t.TextMuted).
												Background(t.Surface).
												Padding(1, 5).
												Radius(4)
										}
									})
								}
							})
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
								ui.Text(c, m.PickerEmpty(app.pickerQuery)).FontSize(12).TextColor(t.TextMuted)
								return
							}
							app.renderPickerPreview(c, spec, filtered[app.pickerIdx])
						})
				})
			})
	})

	if dlg.Dismissed() || !app.pickerOpen {
		app.pickerWasOpen = false
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func (app *App) renderPickerPreview(c *ui.Context, spec ThemeSpec, it pickerItem) {
	t := c.Theme()
	m := app.msgs()

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, strings.ToUpper(it.Category)).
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
				ui.Text(c, fmt.Sprintf("%s · %s · %s (%s)", th.ProjectName, th.HostCapsule, th.WorktreeName, th.BranchName)).
					FontSize(12).
					TextColor(t.TextMuted)
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, string(th.Status)).FontSize(11).TextColor(t.Accent)
					ui.Text(c, fmt.Sprintf("+%d", th.Additions)).FontSize(11).TextColor(spec.BadgeAddition)
					ui.Text(c, fmt.Sprintf("-%d", th.Deletions)).FontSize(11).TextColor(spec.BadgeDeletion)
				})
				start := max(0, len(th.Messages)-3)
				for _, msg := range th.Messages[start:] {
					ui.Column(c).FillWidth().Padding(8, 10).Gap(4).Background(spec.ComposerBg).Border(1, t.Border).Radius(6).Children(func() {
						ui.Text(c, strings.ToUpper(string(msg.Role))).FontSize(10).Bold().TextColor(t.TextMuted)
						snippet := msg.Content
						if len(snippet) > 220 {
							snippet = snippet[:220] + "…"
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
			if len(preview) > 900 {
				preview = preview[:900] + "\n…"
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
			if hs.Host.ZeroTelemetry {
				ui.Text(c, m.SidebarZeroTelemetry()).
					FontSize(11).
					Bold().
					TextColor(spec.BadgeSuccess).
					Background(spec.BadgeSuccess.Alpha(0.14)).
					Padding(3, 8).
					Radius(999)
			}
		}
	})
}

func knownActionIDs() []string {
	return []string{
		vim.ActionModeNormal,
		vim.ActionModeInsert,
		vim.ActionModeTerminal,
		vim.ActionNavLeft,
		vim.ActionNavDown,
		vim.ActionNavUp,
		vim.ActionNavRight,
		vim.ActionNavDownFast,
		vim.ActionNavUpFast,
		vim.ActionNavLineStart,
		vim.ActionNavLineEnd,
		vim.ActionNavTop,
		vim.ActionNavBottom,
		vim.ActionPaneLeft,
		vim.ActionPaneDown,
		vim.ActionPaneUp,
		vim.ActionPaneRight,
		vim.ActionToggleSidebar,
		vim.ActionToggleTerminal,
		vim.ActionToggleRightPanel,
		vim.ActionPickerOpen,
		vim.ActionCommandOpen,
		vim.ActionComposerSubmit,
		vim.ActionComposerNewline,
		vim.ActionApprovalOnce,
		vim.ActionApprovalSession,
		vim.ActionApprovalDeny,
		vim.ActionDiffAddNote,
		vim.ActionDiffSendAllNotes,
		vim.ActionDiffApplyHunk,
		vim.ActionDiffRevertHunk,
		vim.ActionPTYLeave,
		vim.ActionCycleTheme,
		vim.ActionToggleLocale,
		vim.ActionTogglePreset,
		vim.ActionNewThread,
		vim.ActionToggleIME,
		vim.ActionFlashStart,
		vim.ActionTimelineToggleFold,
		vim.ActionToggleCommitPopover,
		actionRemoteHostsOpen,
		actionOpenInEditor,
		actionForkSession,
	}
}

func presetActionKeyMap(preset vim.Preset) map[string][]string {
	out := make(map[string][]string)
	seen := make(map[string]bool)
	for _, r := range vim.BuiltinPresetRules(preset) {
		if r.ActionID == "" || r.Unbind {
			continue
		}
		sig := r.ActionID + "|" + r.Sequence
		if seen[sig] {
			continue
		}
		seen[sig] = true
		out[r.ActionID] = append(out[r.ActionID], r.Sequence)
	}
	return out
}
