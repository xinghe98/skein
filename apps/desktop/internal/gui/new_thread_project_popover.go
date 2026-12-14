package gui

import (
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
)

const (
	newThreadProjRowH              float32 = 42
	newThreadProjFooterRowH        float32 = 32
	newThreadProjListMaxH          float32 = 264
	newThreadProjOpenProjectRowKey         = "open-project"
)

type newThreadProjAvailability int

const (
	newThreadProjOnline newThreadProjAvailability = iota
	newThreadProjSyncing
	newThreadProjOffline
)

type newThreadProjRowKind int

const (
	newThreadProjRowProject newThreadProjRowKind = iota
	newThreadProjRowOpenProject
)

type newThreadProjRow struct {
	Key          string
	Kind         newThreadProjRowKind
	ProjectIdx   int
	Project      *projectGroup
	Label        string
	PathDisplay  string
	FullPath     string
	HostLabel    string
	ShowHost     bool
	IsCurrent    bool
	IsFolder     bool
	Availability newThreadProjAvailability
}

func (r newThreadProjRow) Selectable() bool {
	return r.Kind == newThreadProjRowOpenProject || r.Availability == newThreadProjOnline
}

var (
	newThreadPickerHomeOnce sync.Once
	newThreadPickerHomeDir  string
)

func cachedUserHomeDir() string {
	newThreadPickerHomeOnce.Do(func() {
		if h, err := os.UserHomeDir(); err == nil {
			newThreadPickerHomeDir = strings.TrimSpace(h)
		}
	})
	return newThreadPickerHomeDir
}

func shortenProjectPath(rawPath, userHome string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	home := strings.TrimSpace(userHome)
	if home == "" {
		return trimmed
	}
	homeTrim := strings.TrimRight(home, `/\`)
	if homeTrim == "" {
		return trimmed
	}
	normPath := strings.ReplaceAll(trimmed, `\`, "/")
	normHome := strings.ReplaceAll(homeTrim, `\`, "/")

	caseInsensitive := len(normHome) >= 2 && normHome[1] == ':'
	pathMatch := normPath
	homeMatch := normHome
	if caseInsensitive {
		pathMatch = strings.ToLower(normPath)
		homeMatch = strings.ToLower(normHome)
	}
	if pathMatch == homeMatch {
		return "~"
	}
	if strings.HasPrefix(pathMatch, homeMatch+"/") {
		rest := trimmed[len(homeTrim):]
		return "~" + rest
	}
	return trimmed
}

// buildNewThreadProjectRows filters and orders projects for the Global New
// Session Project Selector popover, always appending the pinned footer action
// row ("open-project") at the end.
func buildNewThreadProjectRows(
	projects []*projectGroup,
	hosts []client.HostState,
	activeProjID string,
	query string,
	availabilityFn func(hostID string) newThreadProjAvailability,
	openProjectLabel string,
) []newThreadProjRow {
	return buildNewThreadProjectRowsWithHome(
		projects,
		hosts,
		activeProjID,
		query,
		availabilityFn,
		openProjectLabel,
		cachedUserHomeDir(),
	)
}

func buildNewThreadProjectRowsWithHome(
	projects []*projectGroup,
	hosts []client.HostState,
	activeProjID string,
	query string,
	availabilityFn func(hostID string) newThreadProjAvailability,
	openProjectLabel string,
	userHome string,
) []newThreadProjRow {
	hostByID := make(map[string]client.HostState, len(hosts))
	distinctHosts := make(map[string]bool, len(hosts))
	for _, hs := range hosts {
		id := strings.TrimSpace(hs.Host.ID)
		if id != "" {
			hostByID[id] = hs
			distinctHosts[id] = true
		} else if name := strings.TrimSpace(hs.Host.Name); name != "" {
			distinctHosts[name] = true
		}
	}
	for _, pg := range projects {
		if pg == nil {
			continue
		}
		id := strings.TrimSpace(pg.HostID)
		if id == "" {
			id = strings.TrimSpace(pg.HostCapsule)
		}
		if id != "" {
			distinctHosts[id] = true
		}
	}
	multipleHosts := len(distinctHosts) > 1
	q := strings.ToLower(strings.TrimSpace(query))

	projectRows := make([]newThreadProjRow, 0, len(projects))
	for i, pg := range projects {
		if pg == nil {
			continue
		}
		hs, hasHS := hostByID[pg.HostID]
		resolvedHostName := ""
		capsuleFromHost := ""
		if hasHS {
			resolvedHostName = strings.TrimSpace(hs.Host.Name)
			capsuleFromHost = strings.TrimSpace(formatHostCapsule(hs))
		}
		hostLabel := strings.TrimSpace(pg.HostCapsule)
		if hostLabel == "" {
			hostLabel = capsuleFromHost
		}
		if hostLabel == "" {
			hostLabel = resolvedHostName
		}
		if hostLabel == "" {
			hostLabel = strings.TrimSpace(pg.HostID)
		}

		if q != "" {
			matched := strings.Contains(strings.ToLower(pg.Name), q) ||
				strings.Contains(strings.ToLower(pg.RootPath), q) ||
				strings.Contains(strings.ToLower(pg.HostCapsule), q) ||
				strings.Contains(strings.ToLower(resolvedHostName), q) ||
				strings.Contains(strings.ToLower(hostLabel), q)
			if !matched {
				continue
			}
		}

		isLocal := false
		if hasHS {
			isLocal = isLocalHostState(hs)
		} else {
			isLocal = strings.TrimSpace(pg.HostID) == "" ||
				pg.HostID == "host-local" ||
				strings.EqualFold(strings.TrimSpace(pg.HostCapsule), "local")
		}
		showHost := (multipleHosts || !isLocal) && hostLabel != ""

		avail := newThreadProjOnline
		if availabilityFn != nil {
			avail = availabilityFn(pg.HostID)
		}

		key := "proj:" + pg.ID
		if strings.TrimSpace(pg.ID) == "" {
			key = "proj-idx:" + strconv.Itoa(i)
		}
		label := strings.TrimSpace(pg.Name)
		if label == "" {
			label = pg.ID
		}
		projectRows = append(projectRows, newThreadProjRow{
			Key:          key,
			Kind:         newThreadProjRowProject,
			ProjectIdx:   i,
			Project:      pg,
			Label:        label,
			PathDisplay:  shortenProjectPath(pg.RootPath, userHome),
			FullPath:     strings.TrimSpace(pg.RootPath),
			HostLabel:    hostLabel,
			ShowHost:     showHost,
			IsCurrent:    activeProjID != "" && pg.ID == activeProjID,
			IsFolder:     !pg.IsGit(),
			Availability: avail,
		})
	}

	// Keep online projects ahead of syncing/offline projects while preserving
	// stable sidebar project order within each availability tier.
	sort.SliceStable(projectRows, func(i, j int) bool {
		return projectRows[i].Availability < projectRows[j].Availability
	})

	projectRows = append(projectRows, newThreadProjRow{
		Key:        newThreadProjOpenProjectRowKey,
		Kind:       newThreadProjRowOpenProject,
		ProjectIdx: -1,
		Label:      openProjectLabel,
	})
	return projectRows
}

func splitNewThreadProjectRows(rows []newThreadProjRow) (projectRows []newThreadProjRow, footerRow *newThreadProjRow, listRightPad float32) {
	projectRows = rows
	if n := len(rows); n > 0 && rows[n-1].Kind == newThreadProjRowOpenProject {
		projectRows = rows[:n-1]
		fr := rows[n-1]
		footerRow = &fr
	}
	overflow := fixedListOverflows(len(projectRows), newThreadProjRowH, popoverListGap, newThreadProjListMaxH)
	return projectRows, footerRow, popoverListRightInset(overflow)
}

func newThreadProjDefaultHighlight(rows []newThreadProjRow) string {
	for _, r := range rows {
		if r.Selectable() {
			return r.Key
		}
	}
	return ""
}

func newThreadProjRowIndex(rows []newThreadProjRow, key string) int {
	for i, r := range rows {
		if r.Key == key {
			return i
		}
	}
	return -1
}

func newThreadProjStepHighlight(rows []newThreadProjRow, currentKey string, delta int) string {
	if len(rows) == 0 {
		return ""
	}
	cur := newThreadProjRowIndex(rows, currentKey)
	if cur < 0 || !rows[cur].Selectable() {
		def := newThreadProjDefaultHighlight(rows)
		cur = newThreadProjRowIndex(rows, def)
		if cur < 0 {
			return ""
		}
	}
	if delta > 0 {
		for i := cur + 1; i < len(rows); i++ {
			if rows[i].Selectable() {
				return rows[i].Key
			}
		}
		return rows[cur].Key
	}
	if delta < 0 {
		for i := cur - 1; i >= 0; i-- {
			if rows[i].Selectable() {
				return rows[i].Key
			}
		}
		return rows[cur].Key
	}
	return rows[cur].Key
}

// IsNewThreadProjectPickerOpen reports whether the global New Session project
// selector popover anchored on the sidebar header is open.
func (app *App) IsNewThreadProjectPickerOpen() bool {
	return app != nil && ensureBool(&app.newThreadProjPickerOpen).Peek()
}

func (app *App) setNewThreadProjHighlight(key string) {
	app.newThreadProjHighlightKey = key
	ensureString(&app.newThreadProjHighlightSig).Set(key)
}

func (app *App) resetNewThreadProjectPickerState() {
	ensureString(&app.newThreadProjQuery).Set("")
	app.setNewThreadProjHighlight("")
	app.newThreadProjFocusPending = false
}

func (app *App) resetNewThreadProjectPickerForDismiss() {
	if app == nil {
		return
	}
	if ensureBool(&app.newThreadProjPickerOpen).Peek() {
		app.newThreadProjClosingProgrammatic = true
		ensureBool(&app.newThreadProjPickerOpen).Set(false)
	}
	app.resetNewThreadProjectPickerState()
}

func (app *App) projectAvailabilityForNewThread(hostID string) newThreadProjAvailability {
	if app.pool == nil {
		return newThreadProjOnline
	}
	if app.isHostConnectingOrSyncing(hostID) {
		return newThreadProjSyncing
	}
	if !app.hasLivePoolHost(hostID) {
		return newThreadProjOffline
	}
	return newThreadProjOnline
}

func (app *App) buildLiveNewThreadProjectRows(query string) []newThreadProjRow {
	activeProjID := ""
	if pg := app.activeProject(); pg != nil {
		activeProjID = pg.ID
	}
	return buildNewThreadProjectRows(
		app.projects,
		app.effectiveHosts(),
		activeProjID,
		query,
		app.projectAvailabilityForNewThread,
		app.msgs().NewThreadPickerOpenProject(),
	)
}

func (app *App) openNewThreadProjectPicker() {
	if app.securityAlert != nil || ensureBool(&app.projectModalOpen).Peek() || app.settingsOpen || app.sessionCreateInFlight {
		return
	}
	if len(app.projects) == 0 {
		app.openProjectModal(false)
		return
	}
	if ensureBool(&app.newThreadProjPickerOpen).Peek() {
		app.closeNewThreadProjectPicker(true)
		return
	}
	app.capturePrevOverlayContext()
	app.dismissAllTransientOverlays(true)
	if !app.sidebarOpen {
		app.sidebarOpen = true
		app.notifyShell()
	}
	app.newThreadProjClosingProgrammatic = false
	ensureString(&app.newThreadProjQuery).Set("")
	app.setNewThreadProjHighlight("")
	app.newThreadProjFocusPending = true
	ensureBool(&app.newThreadProjPickerOpen).Set(true)
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifySidebar()
	app.notifyOverlay()
	app.notifyVim()
}

func (app *App) closeNewThreadProjectPicker(restoreFocus bool) {
	if !ensureBool(&app.newThreadProjPickerOpen).Peek() {
		return
	}
	app.newThreadProjClosingProgrammatic = true
	ensureBool(&app.newThreadProjPickerOpen).Set(false)
	app.resetNewThreadProjectPickerState()
	if restoreFocus {
		app.returnToNormalFocus(app.restoredOverlayContext())
	}
	app.notifySidebar()
	app.notifyOverlay()
	app.notifyVim()
}

func (app *App) toggleNewThreadProjectPicker() {
	if ensureBool(&app.newThreadProjPickerOpen).Peek() {
		app.closeNewThreadProjectPicker(true)
		return
	}
	app.openNewThreadProjectPicker()
}

func (app *App) activateNewThreadProjectRow(r newThreadProjRow) {
	if app.sessionCreateInFlight || !r.Selectable() {
		return
	}
	if r.Kind == newThreadProjRowOpenProject {
		app.closeNewThreadProjectPicker(false)
		app.openProjectModal(false)
		return
	}
	if r.Project == nil || r.ProjectIdx < 0 || r.ProjectIdx >= len(app.projects) {
		return
	}
	app.closeNewThreadProjectPicker(false)
	if app.collapsedProjects == nil {
		app.collapsedProjects = make(map[string]bool)
	}
	app.collapsedProjects[r.Project.ID] = false
	app.createNewThread(r.ProjectIdx)
	if app.vimEnabled {
		app.returnToNormalFocus(vim.CtxTimeline)
	} else {
		app.focusStandardComposerIfReady()
	}
}

func (app *App) handleNewThreadProjectKey(key ui.Key, rows []newThreadProjRow) bool {
	switch key {
	case ui.KeyEscape:
		app.closeNewThreadProjectPicker(true)
		return true
	case ui.KeyDown:
		app.setNewThreadProjHighlight(newThreadProjStepHighlight(rows, app.newThreadProjHighlightKey, +1))
		return true
	case ui.KeyUp:
		app.setNewThreadProjHighlight(newThreadProjStepHighlight(rows, app.newThreadProjHighlightKey, -1))
		return true
	case ui.KeyEnter:
		if app.sessionCreateInFlight {
			return true
		}
		idx := newThreadProjRowIndex(rows, app.newThreadProjHighlightKey)
		if idx < 0 || !rows[idx].Selectable() {
			idx = newThreadProjRowIndex(rows, newThreadProjDefaultHighlight(rows))
		}
		if idx >= 0 && idx < len(rows) && rows[idx].Selectable() {
			app.activateNewThreadProjectRow(rows[idx])
		}
		return true
	}
	return false
}

func (app *App) renderNewThreadProjectRow(_ ThemeSpec, r newThreadProjRow, rows []newThreadProjRow, itemRadius float32) {
	m := app.msgs()
	hlSig := ensureString(&app.newThreadProjHighlightSig)
	selectable := r.Selectable()
	busy := app.sessionCreateInFlight
	disabled := !selectable || busy

	isHighlightedFn := func() bool {
		hl := hlSig.Get()
		if hl == "" {
			hl = app.newThreadProjHighlightKey
		}
		if idx := newThreadProjRowIndex(rows, hl); idx < 0 || !rows[idx].Selectable() {
			hl = newThreadProjDefaultHighlight(rows)
		}
		return selectable && hl == r.Key
	}

	row := ui.Row().Key("new-thread-project-row-"+r.Key).
		Role(ui.RoleOption).
		Label(r.Label).
		Checked(r.IsCurrent).
		Disabled(disabled).
		Focusable().
		KeepFocus().
		Style(
			s.Width(s.Fill),
			s.Height(newThreadProjRowH),
			s.Padding(0, Space2),
			s.Gap(Space2),
			s.Radius(itemRadius),
			s.Align(s.Center),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				curSpec := app.currentTheme()
				highlighted := isHighlightedFn()
				switch {
				case highlighted:
					return s.Of(s.Background(curSpec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(curSpec.Transparent))
				case !disabled:
					return s.Of(
						s.BorderWidth(1),
						s.BorderColor(curSpec.Transparent),
						s.Hover(s.Background(curSpec.Tokens.MenuSelectedBg)),
						s.Pressed(s.Background(curSpec.Tokens.MenuSelectedBg)),
					)
				default:
					return s.Of(s.BorderWidth(1), s.BorderColor(curSpec.Transparent), s.Opacity(0.60))
				}
			}),
		)
	if !disabled {
		row.Style(s.Cursor(s.CursorPointer))
	} else {
		row.Style(s.Cursor(s.CursorDefault))
	}
	row.OnHover(func(in bool) {
		if in && selectable && !app.sessionCreateInFlight && app.newThreadProjHighlightKey != r.Key {
			app.setNewThreadProjHighlight(r.Key)
		}
	})
	row.OnClick(func() {
		if selectable && !app.sessionCreateInFlight {
			app.activateNewThreadProjectRow(r)
		}
	})

	row.Children(func() {
		curSpec := app.currentTheme()
		renderProjectBadge(curSpec, r.Project.ID, r.Project.Name, r.Project.IconHash, r.Project.IconPNGBase64, 20, 20, 9, 0, 0)

		nameCol := s.Palette.Text
		if !selectable {
			nameCol = s.Palette.TextMuted
		}
		nameWeight := s.Weight(500)
		if r.IsCurrent {
			nameWeight = s.Weight(600)
		}

		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space1)).Children(func() {
				ui.Text(r.Label).
					Style(
						s.FontSize(12.5),
						s.FontWeight(nameWeight),
						s.SingleLine(true),
						s.MinWidth(0),
						s.TextColor(nameCol),
					).TruncateMiddle()
				if r.IsFolder {
					ui.Text(m.WorkspaceKindFolder()).
						Style(
							s.FontSize(9.5),
							s.FontWeight(500),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
							s.Background(s.Palette.SurfaceHover),
							s.Padding(0, 4),
							s.Radius(RadiusSM),
						)
				}
			})
			if r.PathDisplay != "" {
				ui.Text(r.PathDisplay).
					Style(
						s.FontSize(10.5),
						s.SingleLine(true),
						s.MinWidth(0),
						s.TextColor(s.Palette.TextMuted),
					).
					TruncateMiddle().
					Tooltip(r.FullPath)
			}
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.NoShrink(true)).Children(func() {
			if r.ShowHost && r.HostLabel != "" {
				ui.Text("@ "+r.HostLabel).
					Style(
						s.FontSize(10.5),
						s.SingleLine(true),
						s.MaxWidth(96),
						s.TextColor(s.Palette.TextMuted),
					).TruncateMiddle()
			}
			switch r.Availability {
			case newThreadProjSyncing:
				ui.Text(m.NewThreadPickerHostSyncing()).Key("new-thread-project-status-"+r.Key).
					Style(
						s.FontSize(10.5),
						s.FontWeight(500),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(curSpec.Tokens.StatusApproval),
					)
			case newThreadProjOffline:
				ui.Text(m.NewThreadPickerHostOffline()).Key("new-thread-project-status-"+r.Key).
					Style(
						s.FontSize(10.5),
						s.FontWeight(500),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					)
			default:
				if r.IsCurrent {
					ui.Text("✓").Key("new-thread-project-current-"+r.Key).
						Tooltip(m.NewThreadPickerCurrentBadge()).
						Style(
							s.FontSize(12),
							s.FontWeight(s.Bold),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.Accent),
						)
				}
			}
		})
	})
}

func (app *App) renderNewThreadProjectFooterRow(_ ThemeSpec, r newThreadProjRow, rows []newThreadProjRow, itemRadius float32) {
	m := app.msgs()
	hlSig := ensureString(&app.newThreadProjHighlightSig)
	busy := app.sessionCreateInFlight

	isHighlightedFn := func() bool {
		hl := hlSig.Get()
		if hl == "" {
			hl = app.newThreadProjHighlightKey
		}
		if idx := newThreadProjRowIndex(rows, hl); idx < 0 || !rows[idx].Selectable() {
			hl = newThreadProjDefaultHighlight(rows)
		}
		return hl == r.Key
	}

	row := ui.Row().Key("new-thread-project-open-project").
		Role(ui.RoleButton).
		Label(r.Label).
		Tooltip(m.NewThreadPickerOpenProjectHint()).
		Disabled(busy).
		Focusable().
		KeepFocus().
		Style(
			s.Width(s.Fill),
			s.Height(newThreadProjFooterRowH),
			s.Padding(0, Space2),
			s.Gap(Space2),
			s.Radius(itemRadius),
			s.Align(s.Center),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				curSpec := app.currentTheme()
				if isHighlightedFn() {
					return s.Of(s.Background(curSpec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(curSpec.Transparent))
				}
				if !busy {
					return s.Of(
						s.BorderWidth(1),
						s.BorderColor(curSpec.Transparent),
						s.Hover(s.Background(curSpec.Tokens.MenuSelectedBg)),
						s.Pressed(s.Background(curSpec.Tokens.MenuSelectedBg)),
					)
				}
				return s.Of(s.BorderWidth(1), s.BorderColor(curSpec.Transparent))
			}),
		)
	if !busy {
		row.Style(s.Cursor(s.CursorPointer))
	}
	row.OnHover(func(in bool) {
		if in && !app.sessionCreateInFlight && app.newThreadProjHighlightKey != r.Key {
			app.setNewThreadProjHighlight(r.Key)
		}
	})
	row.OnClick(func() {
		if !app.sessionCreateInFlight {
			app.activateNewThreadProjectRow(r)
		}
	})
	row.Children(func() {
		ui.Icon(iconFolderPlus).Style(
			s.Width(14),
			s.Height(14),
			s.NoShrink(true),
			s.TextColor(s.Palette.Accent),
		)
		ui.Text(r.Label).
			Style(
				s.FontSize(12),
				s.FontWeight(500),
				s.SingleLine(true),
				s.MinWidth(0),
				s.Grow(1),
				s.TextColor(s.Palette.Text),
			).TruncateMiddle()
	})
}

func (app *App) renderNewThreadProjectTriggerAndPopover(isCompact func() bool) {
	open := ensureBool(&app.newThreadProjPickerOpen)
	onSignalFall(open, func() {
		wasProgrammatic := app.newThreadProjClosingProgrammatic
		app.newThreadProjClosingProgrammatic = false
		app.resetNewThreadProjectPickerState()
		if !wasProgrammatic && !app.isComposerInputBlocked() &&
			(app.vim.Mode() == vim.ModeOverlay || app.vim.Context() == vim.CtxOverlay) {
			app.returnToNormalFocus(app.restoredOverlayContext())
		}
		app.notifySidebar()
		app.notifyOverlay()
		app.notifyVim()
	})

	isDisabled := func() bool {
		app.sidebarRev.Get()
		app.shellRev.Get()
		return app.sessionCreateInFlight
	}

	newThreadShortcut := "Ctrl+N"
	if runtime.GOOS == "darwin" {
		newThreadShortcut = "⌘N"
	}

	trigger := ui.ButtonBase().Key("btn-sidebar-new-thread").
		Group().
		Label(func() string {
			app.shellRev.Get()
			return app.msgs().SidebarNewThread()
		}).
		Tooltip(func() string {
			app.shellRev.Get()
			return app.msgs().SidebarNewThread() + " (" + newThreadShortcut + ") — " + app.msgs().NewThreadPickerTitle()
		}).
		Disabled(isDisabled).
		KeepFocus().
		Style(
			s.Width(s.Fill),
			s.Height(30),
			s.Padding(0, Space2),
			s.Gap(Space2),
			s.Radius(RadiusMD),
			s.Align(s.Center),
			s.Justify(s.Start),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				app.shellRev.Get()
				spec := app.currentTheme()
				if isDisabled() {
					return s.Background(spec.Transparent)
				}
				rowHover, _ := app.effectiveSidebarRowStateBg(spec)
				if open.Get() {
					return s.Background(rowHover)
				}
				return s.Of(
					s.Background(spec.Transparent),
					s.Hover(s.Background(rowHover)),
					s.Pressed(s.Background(rowHover)),
				)
			}),
		)

	trigger.Children(func() {
		ui.Box().AccessHidden(true).
			Style(s.Width(15), s.Height(15), s.NoShrink(true)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				col := s.Palette.TextMuted
				if app.sessionCreateInFlight {
					col = s.Palette.TextMuted.Alpha(0.45)
				} else if open.Peek() {
					col = s.Palette.Text
				}
				drawSidebarPlusIcon(p, r, col)
			})
		ui.Text(func() string {
			app.shellRev.Get()
			return app.msgs().SidebarNewThread()
		}).Style(
			s.FontSize(13),
			s.FontWeight(GeneratedMetrics().Typography.VFWeightMedium),
			s.SingleLine(true),
			s.MinWidth(0),
			s.Grow(1),
			s.Dynamic(func() s.Attr {
				if isDisabled() {
					return s.TextColor(s.Palette.TextMuted.Alpha(0.45))
				}
				return s.TextColor(s.Palette.Text)
			}),
		).TruncateMiddle()
		ui.Show(func() bool { return !isCompact() }, func() {
			ui.Text(newThreadShortcut).Style(
				s.FontSize(11),
				s.SingleLine(true),
				s.NoShrink(true),
				s.TextColor(s.Palette.TextMuted.Alpha(0.65)),
			)
		})
	})

	trigger.OnClick(func() {
		if !app.sessionCreateInFlight {
			_ = app.vim.Registry().Execute(actionNewThreadProjectPicker, nil)
		}
	})

	ui.PopoverBase(trigger, open, func(panel ui.Element) {
		panel.Key("new-thread-project-popover").
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().NewThreadPickerTitle()
			}).
			Style(
				transitionPopover().attr(),
				s.Radius(RadiusXL),
				s.BorderWidth(1),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.Tokens.PopoverBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: spec.Tokens.ModalShadow}),
					)
				}),
			)

		panel.OverlayShortcut(0, ui.KeyEscape, func() {
			app.closeNewThreadProjectPicker(true)
		})

		padV, padH := EvenInset(Space2)
		itemRadius := NestedRadius(RadiusXL, Space2)
		querySig := ensureString(&app.newThreadProjQuery)

		handleRootKey := func(key ui.Key) {
			rows := app.buildLiveNewThreadProjectRows(querySig.Peek())
			app.handleNewThreadProjectKey(key, rows)
		}

		rootCol := ui.Column().Key("new-thread-project-root").
			Style(
				s.Width(func() s.Length { return s.Px(clampedPopoverWidth(304)) }),
				s.Padding(padV, padH),
				s.Gap(SpaceTight),
			)

		rootCol.OverlayShortcut(0, ui.KeyDown, func() { handleRootKey(ui.KeyDown) })
		rootCol.OverlayShortcut(0, ui.KeyUp, func() { handleRootKey(ui.KeyUp) })
		rootCol.OverlayShortcut(0, ui.KeyEnter, func() { handleRootKey(ui.KeyEnter) })
		rootCol.OverlayShortcut(ui.Ctrl, ui.KeyN, func() { handleRootKey(ui.KeyDown) })
		rootCol.OverlayShortcut(ui.Ctrl, ui.KeyP, func() { handleRootKey(ui.KeyUp) })

		rootCol.Children(func() {
			ui.Row().Key("new-thread-project-title-row").
				Style(s.Width(s.Fill), s.Padding(SpaceHair, Space1, 0, Space1), s.Align(s.Center)).
				Children(func() {
					ui.Text(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().NewThreadPickerTitle()
					}).
						Tooltip(func() string {
							app.shellRev.Get()
							return app.msgs().NewThreadPickerSubtitle()
						}).
						Style(s.FontSize(11), s.FontWeight(600), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
				})

			searchLabelFn := func() string {
				app.overlayRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				return app.msgs().NewThreadPickerSearchPlaceholder()
			}
			searchInp := ui.TextInput(querySig).
				Placeholder(searchLabelFn).
				ReadOnly(isDisabled).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods&ui.Ctrl != 0 && k.Mods&(ui.Super|ui.Alt) == 0 {
						switch k.Key {
						case ui.KeyN:
							rows := app.buildLiveNewThreadProjectRows(k.Text())
							return app.handleNewThreadProjectKey(ui.KeyDown, rows)
						case ui.KeyP:
							rows := app.buildLiveNewThreadProjectRows(k.Text())
							return app.handleNewThreadProjectKey(ui.KeyUp, rows)
						}
					}
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyEnter, ui.KeyEscape, ui.KeyUp, ui.KeyDown:
						liveText := k.Text()
						if k.Key == ui.KeyEnter && liveText != querySig.Peek() {
							querySig.Set(liveText)
						}
						rows := app.buildLiveNewThreadProjectRows(liveText)
						return app.handleNewThreadProjectKey(k.Key, rows)
					}
					return false
				})

			searchEl := searchInp.Key("new-thread-project-search").
				Ref(&app.newThreadProjSearchHandle).
				Label(searchLabelFn).
				Style(s.Width(s.Fill), s.FontSize(12), s.Height(28), s.Padding(0, Space2)).
				OnFocus(func(focused bool) {
					if focused {
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxOverlay)
						app.notifyVim()
					}
				}).
				OnPressInside(func() {
					app.vim.SetMode(vim.ModeInsert)
					app.vim.SetContext(vim.CtxOverlay)
					app.notifyVim()
				}).
				OnChange(func() {
					app.setNewThreadProjHighlight("")
					app.notifyOverlay()
				})

			if app.newThreadProjFocusPending {
				app.newThreadProjFocusPending = false
				searchEl.AutoFocus()
			}
			ui.Watch(func() uint64 {
				return app.overlayRev.Get()
			}, func(_, _ uint64) {
				if app.newThreadProjFocusPending {
					app.newThreadProjFocusPending = false
					app.newThreadProjSearchHandle.Focus()
				}
			})

			ui.ScrollView().Key("new-thread-project-scroll").
				ScrollbarStyle(popoverScrollbarStyle(nil)).
				Style(s.Width(s.Fill), s.MaxHeight(newThreadProjListMaxH)).
				Children(func() {
					ui.Dynamic(func() {
						app.overlayRev.Get()
						app.sidebarRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						query := strings.TrimSpace(querySig.Get())
						curSpec := app.currentTheme()
						m := app.msgs()

						rows := app.buildLiveNewThreadProjectRows(query)
						projectRows, _, listRightPad := splitNewThreadProjectRows(rows)

						ui.Column().
							Style(s.Width(s.Fill), s.Padding(0, listRightPad, 0, 0), s.Gap(popoverListGap)).
							Children(func() {
								if len(projectRows) == 0 {
									ui.Column().Key("new-thread-project-no-matches").
										Style(s.Width(s.Fill), s.Padding(Space3, Space2), s.Align(s.Center), s.Justify(s.Center)).
										Children(func() {
											ui.Text(m.NewThreadPickerNoMatches()).
												Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
										})
									return
								}
								for _, r := range projectRows {
									app.renderNewThreadProjectRow(curSpec, r, rows, itemRadius)
								}
							})
					})
				})

			ui.Dynamic(func() {
				app.overlayRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				query := strings.TrimSpace(querySig.Get())
				curSpec := app.currentTheme()

				rows := app.buildLiveNewThreadProjectRows(query)
				_, footerRow, listRightPad := splitNewThreadProjectRows(rows)
				if footerRow == nil {
					return
				}

				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(curSpec.Tokens.HairlineBorder))
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, listRightPad, 0, 0)).Children(func() {
					app.renderNewThreadProjectFooterRow(curSpec, *footerRow, rows, itemRadius)
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: Space1, EdgeMargin: Space2})
}
