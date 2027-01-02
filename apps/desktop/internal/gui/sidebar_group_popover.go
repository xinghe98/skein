package gui

import (
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type sidebarThreadGroup struct {
	Key            string
	CollapseKey    string
	Title          string
	Badge          string
	BadgeIsHarness bool
	StatusBucket   string
	IsLocalHost    bool
	IsPinned       bool
	Threads        []*threadItem
}

func (app *App) openSidebarGroupMenu() {
	if app.securityAlert != nil || ensureBool(&app.projectModalOpen).Peek() || app.settingsOpen {
		return
	}
	if ensureBool(&app.sidebarGroupMenuOpen).Peek() {
		app.closeSidebarGroupMenu()
		return
	}
	wasOverlay := app.vim != nil && app.vim.Mode() == vim.ModeOverlay
	app.closeComposerNonModalPopovers()
	app.resetNewThreadProjectPickerForDismiss()
	ensureBool(&app.sidebarHostPanelOpen).Set(false)
	ensureBool(&app.pickerOpen).Set(false)
	app.commandOpen = false
	ensureBool(&app.remoteModalOpen).Set(false)
	ensureBool(&app.archivedModalOpen).Set(false)
	if wasOverlay {
		app.returnToNormalFocus(vim.CtxSidebar)
	}
	ensureBool(&app.sidebarGroupMenuOpen).Set(true)
	app.notifySidebar()
	app.notifyOverlay()
}

func (app *App) closeSidebarGroupMenu() {
	ensureBool(&app.sidebarGroupMenuOpen).Set(false)
	app.notifySidebar()
	app.notifyOverlay()
}

func (app *App) toggleSidebarGroupMenu() {
	if ensureBool(&app.sidebarGroupMenuOpen).Peek() {
		app.closeSidebarGroupMenu()
		return
	}
	app.openSidebarGroupMenu()
}

func (app *App) localizedSidebarGroupMode(mode client.SidebarGroupMode) string {
	m := app.msgs()
	switch client.NormalizeSidebarGroupMode(string(mode)) {
	case client.SidebarGroupAttention:
		return m.SidebarViewAttention()
	case client.SidebarGroupStatus:
		return m.SidebarViewStatus()
	case client.SidebarGroupHarness:
		return m.SidebarViewHarness()
	case client.SidebarGroupRecent:
		return m.SidebarViewRecent()
	default:
		return m.SidebarViewProjects()
	}
}

func (app *App) localizedSidebarSortOrder(order client.SidebarSortOrder) string {
	m := app.msgs()
	switch client.NormalizeSidebarSortOrder(string(order)) {
	case client.SidebarSortCreated:
		return m.SidebarSortCreated()
	case client.SidebarSortManual:
		return m.SidebarSortManual()
	default:
		return m.SidebarSortUpdated()
	}
}

func (app *App) renderSidebarGroupMenuTriggerAndPopover(isCompact func() bool) {
	c := ui.Current()
	open := ensureBool(&app.sidebarGroupMenuOpen)
	onSignalFall(open, func() {
		app.notifySidebar()
		app.notifyOverlay()
	})

	trigger := ui.ButtonBase().Key("btn-sidebar-group-menu").
		Group().
		Label(func() string {
			app.shellRev.Get()
			return app.msgs().SidebarGroupMenuLabel()
		}).
		Tooltip(func() string {
			app.sidebarRev.Get()
			app.shellRev.Get()
			curMode := client.NormalizeSidebarGroupMode(app.sidebarView)
			curSort := client.NormalizeSidebarSortOrder(app.sidebarSort)
			return app.msgs().SidebarGroupMenuTooltip(
				app.localizedSidebarGroupMode(curMode),
				app.localizedSidebarSortOrder(curSort),
			)
		}).
		KeepFocus().
		TabStop(false).
		Style(
			s.NoShrink(true),
			s.Height(24),
			s.Gap(3),
			s.Radius(RadiusMD),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			transitionInteractiveColors().attr(),
			s.Dynamic(func() s.Attr {
				app.themeRev.Get()
				app.shellRev.Get()
				spec := app.currentTheme()
				rowHover, _ := app.effectiveSidebarRowStateBg(spec)
				padH := SpaceTight
				if isCompact() {
					padH = Space1
				}
				if open.Get() {
					return s.Of(s.Padding(0, padH), s.Background(rowHover))
				}
				return s.Of(
					s.Padding(0, padH),
					s.Background(spec.Transparent),
					s.Hover(s.Background(rowHover)),
					s.Pressed(s.Background(rowHover)),
				)
			}),
		)

	triggerTextStyle := s.Dynamic(func() s.Attr {
		if open.Get() {
			return s.TextColor(s.Palette.Text)
		}
		return s.Of(
			s.TextColor(s.Palette.TextMuted),
			s.GroupHover(s.TextColor(s.Palette.Text)),
		)
	})

	trigger.Children(func() {
		ui.Text(func() string {
			app.sidebarRev.Get()
			app.shellRev.Get()
			return app.localizedSidebarGroupMode(client.NormalizeSidebarGroupMode(app.sidebarView))
		}).Style(
			s.FontSize(11),
			s.FontWeight(500),
			s.SingleLine(true),
			s.MinWidth(0),
			s.MaxWidth(func() s.Length {
				if isCompact() {
					return s.Px(72)
				}
				return s.Px(94)
			}),
			triggerTextStyle,
		).TruncateMiddle()

		ui.Text("▾").
			Style(s.FontSize(10), s.SingleLine(true), s.NoShrink(true), triggerTextStyle)
	})

	trigger.OnClick(func() {
		app.toggleSidebarGroupMenu()
	})

	ui.PopoverBase(trigger, open, func(panel ui.Element) {
		panel.Key("sidebar-group-popover").
			Role(ui.RoleMenu).
			Label(func() string {
				app.shellRev.Get()
				return app.msgs().SidebarGroupMenuLabel()
			}).
			KeepFocus().
			TabStop(false).
			Style(
				transitionPopover().attr(),
				s.Margin(s.Pad(Space1, 0, 0, 0)),
				s.BorderWidth(1),
				s.Radius(RadiusXL),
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

		padV, padH := EvenInset(Space2)
		itemRadius := NestedRadius(RadiusXL, Space2)

		renderSectionLabel := func(key string, textFn func() string) {
			ui.Text(textFn).Key(key).
				Style(s.FontSize(10), s.FontWeight(600), s.SingleLine(true), s.TextColor(s.Palette.TextMuted), s.Padding(Space1, Space2, SpaceHair, Space2))
		}

		renderRadioItem := func(key string, labelFn func() string, selectedFn func() bool, onSelect func()) {
			item := ui.ButtonBase().Key(key).
				Role(ui.RoleMenuItemRadio).
				Label(labelFn).
				Checked(selectedFn).
				KeepFocus().
				TabStop(false).
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, Space2),
					s.Gap(Space2),
					s.Radius(itemRadius),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
					transitionInteractiveColors().attr(),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						if selectedFn() {
							return s.Background(spec.Tokens.MenuSelectedBg)
						}
						return s.Of(
							s.Background(spec.Transparent),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Pressed(s.Background(s.Palette.SurfaceHover)),
						)
					}),
				)

			item.Children(func() {
				ui.Text(labelFn).
					Style(
						s.FontSize(12),
						s.SingleLine(true),
						s.MinWidth(0),
						s.Grow(1),
						s.TextColor(s.Palette.Text),
						s.FontWeight(func() s.Weight {
							if selectedFn() {
								return s.Semibold
							}
							return s.Regular
						}),
					).TruncateMiddle()

				ui.Show(selectedFn, func() {
					ui.Text("✓").
						Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.Accent))
				})
			})

			item.OnClick(func() {
				onSelect()
				app.closeSidebarGroupMenu()
			})
		}

		ui.Column().Key("sidebar-group-menu-list").
			Style(
				s.Width(func() s.Length {
					popW := float32(212)
					if winW := c.Size().Get().Width; winW > 0 {
						maxW := max(float32(220), winW-2*Space3)
						if popW > maxW {
							popW = maxW
						}
					}
					return s.Px(popW)
				}),
				s.Padding(padV, padH),
				s.Gap(SpaceHair),
			).
			Children(func() {
				renderSectionLabel("sidebar-group-sec-mode", func() string {
					app.shellRev.Get()
					return app.msgs().SidebarGroupByLabel()
				})
				for _, mode := range client.AllSidebarGroupModes() {
					mode := mode
					renderRadioItem(
						"sidebar-group-opt-"+string(mode),
						func() string {
							app.shellRev.Get()
							return app.localizedSidebarGroupMode(mode)
						},
						func() bool {
							app.sidebarRev.Get()
							return client.NormalizeSidebarGroupMode(app.sidebarView) == mode
						},
						func() {
							app.setSidebarViewPreference(string(mode))
						},
					)
				}

				ui.Box().Style(
					s.Width(s.Fill),
					s.Height(1),
					s.Margin(Space1, 0),
					s.Background(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
				)

				renderSectionLabel("sidebar-group-sec-sort", func() string {
					app.shellRev.Get()
					return app.msgs().SidebarSortByLabel()
				})
				for _, order := range client.AllSidebarSortOrders() {
					order := order
					renderRadioItem(
						"sidebar-sort-opt-"+string(order),
						func() string {
							app.shellRev.Get()
							return app.localizedSidebarSortOrder(order)
						},
						func() bool {
							app.sidebarRev.Get()
							return client.NormalizeSidebarSortOrder(app.sidebarSort) == order
						},
						func() {
							app.setSidebarSortPreference(string(order))
						},
					)
				}
			})
	})
}

func compareTimestampDesc(a, b time.Time) int {
	aZero, bZero := a.IsZero(), b.IsZero()
	if aZero && bZero {
		return 0
	}
	if aZero != bZero {
		if !aZero {
			return -1
		}
		return 1
	}
	if a.After(b) {
		return -1
	}
	if b.After(a) {
		return 1
	}
	return 0
}

func sortThreadsByOrder(threads []*threadItem, order client.SidebarSortOrder) {
	norm := client.NormalizeSidebarSortOrder(string(order))
	sort.SliceStable(threads, func(i, j int) bool {
		a, b := threads[i], threads[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		var primaryA, primaryB, secondaryA, secondaryB time.Time
		if norm == client.SidebarSortCreated {
			primaryA, primaryB = a.CreatedAt, b.CreatedAt
			secondaryA, secondaryB = a.UpdatedAt, b.UpdatedAt
		} else {
			primaryA, primaryB = a.UpdatedAt, b.UpdatedAt
			secondaryA, secondaryB = a.CreatedAt, b.CreatedAt
		}
		if cmp := compareTimestampDesc(primaryA, primaryB); cmp != 0 {
			return cmp < 0
		}
		if cmp := compareTimestampDesc(secondaryA, secondaryB); cmp != 0 {
			return cmp < 0
		}
		return a.ID < b.ID
	})
}

func (app *App) sortedThreadsForProject(pg *projectGroup) []*threadItem {
	if pg == nil || len(pg.Threads) == 0 {
		return nil
	}
	out := make([]*threadItem, 0, len(pg.Threads))
	for _, th := range pg.Threads {
		if th == nil || th.Ephemeral {
			continue
		}
		out = append(out, th)
	}
	sortThreadsByOrder(out, client.NormalizeSidebarSortOrder(app.sidebarSort))
	return orderThreadsWithChildren(out)
}

func (app *App) unpinnedThreadsForProject(pg *projectGroup) []*threadItem {
	if pg == nil || len(pg.Threads) == 0 {
		return nil
	}
	out := make([]*threadItem, 0, len(pg.Threads))
	for _, th := range pg.Threads {
		if th == nil || th.Pinned || th.Ephemeral {
			continue
		}
		out = append(out, th)
	}
	sortThreadsByOrder(out, client.NormalizeSidebarSortOrder(app.sidebarSort))
	return orderThreadsWithChildren(out)
}

func (app *App) buildPinnedGroup(threads []*threadItem, sortOrder client.SidebarSortOrder) (*sidebarThreadGroup, []*threadItem) {
	if len(threads) == 0 {
		return nil, nil
	}
	var pinned, unpinned []*threadItem
	for _, th := range threads {
		if th == nil {
			continue
		}
		if th.Pinned {
			pinned = append(pinned, th)
		} else {
			unpinned = append(unpinned, th)
		}
	}
	if len(pinned) == 0 {
		return nil, unpinned
	}
	sortThreadsByOrder(pinned, sortOrder)
	pinned = orderThreadsWithChildren(pinned)
	return &sidebarThreadGroup{
		Key:         client.SidebarGroupKindPinned,
		CollapseKey: client.SidebarGroupKindPinned,
		Title:       app.msgs().SidebarSectionPinned(),
		IsPinned:    true,
		Threads:     pinned,
	}, unpinned
}

func (app *App) buildProjectGroups(threads []*threadItem, sortOrder client.SidebarSortOrder) []sidebarThreadGroup {
	pinnedGrp, unpinned := app.buildPinnedGroup(threads, sortOrder)
	byProj := make(map[string][]*threadItem, len(app.projects))
	for _, th := range unpinned {
		if th == nil {
			continue
		}
		byProj[th.ProjectID] = append(byProj[th.ProjectID], th)
	}
	groups := make([]sidebarThreadGroup, 0, len(app.projects)+1)
	if pinnedGrp != nil {
		groups = append(groups, *pinnedGrp)
	}
	seen := make(map[string]bool, len(app.projects))
	for _, pg := range app.orderedProjectsForSidebar(sortOrder) {
		if pg == nil || seen[pg.ID] {
			continue
		}
		seen[pg.ID] = true
		items := byProj[pg.ID]
		if len(items) == 0 {
			continue
		}
		sortThreadsByOrder(items, sortOrder)
		items = orderThreadsWithChildren(items)
		groups = append(groups, sidebarThreadGroup{
			Key:         pg.ID,
			CollapseKey: "project:" + pg.ID,
			Title:       pg.Name,
			Threads:     items,
		})
	}
	return groups
}

func (app *App) collectSidebarMatchedThreads() []*threadItem {
	q := strings.ToLower(strings.TrimSpace(ensureString(&app.sidebarQuery).Peek()))
	var matched []*threadItem
	for _, pg := range app.projects {
		if pg == nil || !app.matchesSidebarHostFilter(pg.HostID) {
			continue
		}
		for _, th := range pg.Threads {
			if th == nil || th.Ephemeral {
				continue
			}
			branchMatch := pg.IsGit() && strings.Contains(strings.ToLower(th.SourceBranch()), q)
			if q != "" &&
				!strings.Contains(strings.ToLower(th.Title), q) &&
				!strings.Contains(strings.ToLower(pg.Name), q) &&
				!branchMatch {
				continue
			}
			matched = append(matched, th)
		}
	}
	return matched
}

func (app *App) effectiveThreadStatusBucket(th *threadItem) string {
	if th == nil {
		return "settled"
	}
	rollup := app.parentSubagentRollup(th)
	st := th.Status
	if st != protocol.SessionWaitingApproval && st != protocol.SessionError && (app.isThreadRunning(th) || rollup.Count > 0) {
		st = protocol.SessionRunning
	}
	return client.SessionStatusBucket(st, th.PendingApproval != nil || rollup.WaitingApproval)
}

func (app *App) buildStatusGroups(threads []*threadItem, sortOrder client.SidebarSortOrder) []sidebarThreadGroup {
	pinnedGrp, unpinned := app.buildPinnedGroup(threads, sortOrder)
	m := app.msgs()
	buckets := map[string][]*threadItem{
		"needs_you": nil,
		"working":   nil,
		"settled":   nil,
	}
	for _, th := range unpinned {
		b := app.effectiveThreadStatusBucket(th)
		buckets[b] = append(buckets[b], th)
	}

	order := []struct {
		key   string
		title string
	}{
		{key: "needs_you", title: m.SidebarSectionNeedsYou()},
		{key: "working", title: m.SidebarSectionWorking()},
		{key: "settled", title: m.SidebarSectionSettled()},
	}

	groups := make([]sidebarThreadGroup, 0, len(order)+1)
	if pinnedGrp != nil {
		groups = append(groups, *pinnedGrp)
	}
	for _, spec := range order {
		items := buckets[spec.key]
		if len(items) == 0 {
			continue
		}
		switch spec.key {
		case "needs_you":
			sortThreadsByWaitingSinceAsc(app, items)
		case "working":
			sortThreadsByWorkingSinceAsc(app, items)
		default:
			sortThreadsByOrder(items, sortOrder)
		}
		items = orderThreadsWithChildren(items)
		groups = append(groups, sidebarThreadGroup{
			Key:          spec.key,
			CollapseKey:  "status:" + spec.key,
			Title:        spec.title,
			StatusBucket: spec.key,
			Threads:      items,
		})
	}
	return groups
}

func normalizeSidebarHostID(raw string) string {
	hid := strings.TrimSpace(raw)
	if hid == "" {
		return "host-local"
	}
	return hid
}

func formatHostTransportBadge(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	switch strings.ToLower(trimmed) {
	case string(protocol.TransportLocal):
		return "local"
	case string(protocol.TransportSSH):
		return "SSH"
	case string(protocol.TransportRelay), "relay(e2ee)":
		return "Relay(E2EE)"
	case string(protocol.TransportWSS):
		return "WSS"
	default:
		return trimmed
	}
}

func hostTransportLabel(hs client.HostState) string {
	mode := hs.ActiveMode
	if mode == "" {
		mode = hs.Host.Mode
	}
	return formatHostTransportBadge(string(mode))
}

func (app *App) sidebarHostScopeEntries() []client.SidebarHostScopeEntry {
	byID := make(map[string]*client.SidebarHostScopeEntry, max(len(app.hosts), len(app.projects)))
	ensure := func(rawID string) *client.SidebarHostScopeEntry {
		hid := normalizeSidebarHostID(rawID)
		if e, ok := byID[hid]; ok {
			return e
		}
		e := &client.SidebarHostScopeEntry{
			HostID:  hid,
			Name:    hid,
			IsLocal: client.IsLocalHostIdentity(hid, hid, ""),
		}
		byID[hid] = e
		return e
	}

	fromHosts := make(map[string]bool, len(app.hosts))
	for _, hs := range app.hosts {
		hid := strings.TrimSpace(hs.Host.ID)
		if hid == "" {
			continue
		}
		fromHosts[hid] = true
		e := ensure(hid)
		if name := strings.TrimSpace(hs.Host.Name); name != "" {
			e.Name = name
		}
		tr := strings.TrimSpace(string(hs.ActiveMode))
		if tr == "" {
			tr = strings.TrimSpace(string(hs.Host.Mode))
		}
		e.IsLocal = client.IsLocalHostIdentity(hid, e.Name, tr)
		if tr != "" {
			e.Transport = formatHostTransportBadge(tr)
		} else if e.IsLocal {
			e.Transport = "local"
		}
		e.Connected = hs.Phase == client.PhaseLive || hs.Host.Connected
	}

	seenProj := make(map[string]bool, len(app.projects))
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		if pid := strings.TrimSpace(pg.ID); pid != "" {
			if seenProj[pid] {
				continue
			}
			seenProj[pid] = true
		}
		hid := normalizeSidebarHostID(pg.HostID)
		e := ensure(hid)
		if !fromHosts[hid] {
			capsule := strings.TrimSpace(pg.HostCapsule)
			if client.IsLocalHostIdentity(hid, "", "") || strings.EqualFold(capsule, "local") || (strings.TrimSpace(pg.HostID) == "" && capsule == "") {
				e.Name = "local"
				e.Transport = "local"
				e.IsLocal = true
			} else if name, transport, ok := strings.Cut(capsule, "·"); ok {
				if n := strings.TrimSpace(name); n != "" {
					e.Name = n
				}
				if tr := strings.TrimSpace(transport); tr != "" {
					e.Transport = formatHostTransportBadge(tr)
				}
				e.IsLocal = client.IsLocalHostIdentity(hid, e.Name, e.Transport)
			} else if capsule != "" {
				e.Name = capsule
				e.IsLocal = client.IsLocalHostIdentity(hid, e.Name, e.Transport)
			}
		}
		e.ProjectCount++
		for _, th := range pg.Threads {
			if th == nil || th.Ephemeral {
				continue
			}
			e.SessionCount++
		}
	}

	out := make([]client.SidebarHostScopeEntry, 0, len(byID))
	for _, e := range byID {
		out = append(out, *e)
	}
	projs, sessions := app.projectAndSessionSortProtos()
	client.SortSidebarHostScopeEntries(out, projs, sessions, client.NormalizeSidebarSortOrder(app.sidebarSort))
	return out
}

func (app *App) projectAndSessionSortProtos() ([]protocol.Project, []protocol.Session) {
	if app == nil || len(app.projects) == 0 {
		return nil, nil
	}
	projs := make([]protocol.Project, 0, len(app.projects))
	sessCap := 0
	for _, pg := range app.projects {
		if pg != nil {
			sessCap += len(pg.Threads)
		}
	}
	sessions := make([]protocol.Session, 0, sessCap)
	for _, pg := range app.projects {
		if pg == nil {
			continue
		}
		hid := normalizeSidebarHostID(pg.HostID)
		projs = append(projs, protocol.Project{
			ID:        pg.ID,
			HostID:    hid,
			Name:      pg.Name,
			SortOrder: pg.SortOrder,
			CreatedAt: pg.CreatedAt,
			UpdatedAt: pg.UpdatedAt,
		})
		for _, th := range pg.Threads {
			if th == nil || th.Ephemeral || th.Archived {
				continue
			}
			sessions = append(sessions, protocol.Session{
				ID:        th.ID,
				ProjectID: pg.ID,
				HostID:    hid,
				Ephemeral: th.Ephemeral,
				Archived:  th.Archived,
				CreatedAt: th.CreatedAt,
				UpdatedAt: th.UpdatedAt,
			})
		}
	}
	return projs, sessions
}

func (app *App) orderedProjectsForSidebar(sortOrder client.SidebarSortOrder) []*projectGroup {
	if app == nil || len(app.projects) == 0 {
		return nil
	}
	norm := client.NormalizeSidebarSortOrder(string(sortOrder))
	if norm == client.SidebarSortManual {
		out := make([]*projectGroup, 0, len(app.projects))
		for _, pg := range app.projects {
			if pg != nil {
				out = append(out, pg)
			}
		}
		return out
	}
	projs, sessions := app.projectAndSessionSortProtos()
	client.SortProjectsBySidebarOrder(projs, sessions, norm)
	byID := make(map[string]*projectGroup, len(app.projects))
	for _, pg := range app.projects {
		if pg != nil && pg.ID != "" {
			if _, dup := byID[pg.ID]; !dup {
				byID[pg.ID] = pg
			}
		}
	}
	out := make([]*projectGroup, 0, len(projs))
	seen := make(map[string]bool, len(projs))
	for _, p := range projs {
		if p.ID == "" || seen[p.ID] {
			continue
		}
		if pg := byID[p.ID]; pg != nil {
			seen[p.ID] = true
			out = append(out, pg)
		}
	}
	return out
}

func (app *App) orderedHostProjectIDs(hostID string, sortOrder client.SidebarSortOrder) []string {
	if app == nil || len(app.projects) == 0 {
		return nil
	}
	targetHost := normalizeSidebarHostID(hostID)
	ordered := app.orderedProjectsForSidebar(sortOrder)
	ids := make([]string, 0, len(ordered))
	seen := make(map[string]bool, len(ordered))
	for _, pg := range ordered {
		if pg == nil || pg.ID == "" || seen[pg.ID] {
			continue
		}
		if normalizeSidebarHostID(pg.HostID) != targetHost {
			continue
		}
		seen[pg.ID] = true
		ids = append(ids, pg.ID)
	}
	return ids
}

func (app *App) effectiveSidebarHostFilter() string {
	return client.NormalizeSidebarHostFilter(app.sidebarHostFilter, app.sidebarHostScopeEntries())
}

func (app *App) matchesSidebarHostFilter(hostID string) bool {
	eff := app.effectiveSidebarHostFilter()
	if eff == "" {
		return true
	}
	return normalizeSidebarHostID(hostID) == eff
}

func (app *App) localizedHostDisplayName(entry client.SidebarHostScopeEntry) string {
	name := strings.TrimSpace(entry.Name)
	if entry.IsLocal && (name == "" ||
		strings.EqualFold(name, "local") ||
		strings.EqualFold(name, "localhost") ||
		name == "host-local") {
		return app.msgs().SidebarHostLocal()
	}
	if name != "" {
		return name
	}
	return entry.HostID
}

func (app *App) buildHarnessGroups(threads []*threadItem, sortOrder client.SidebarSortOrder) []sidebarThreadGroup {
	pinnedGrp, unpinned := app.buildPinnedGroup(threads, sortOrder)
	byKind := make(map[protocol.HarnessKind][]*threadItem)
	for _, th := range unpinned {
		kind := th.Harness
		if kind == "" {
			kind = protocol.HarnessCodex
		}
		byKind[kind] = append(byKind[kind], th)
	}

	canonical := protocol.CanonicalStructuredHarnesses()
	seen := make(map[protocol.HarnessKind]bool, len(canonical))
	groups := make([]sidebarThreadGroup, 0, len(byKind)+1)
	if pinnedGrp != nil {
		groups = append(groups, *pinnedGrp)
	}

	appendKind := func(kind protocol.HarnessKind) {
		items := byKind[kind]
		if len(items) == 0 {
			return
		}
		sortThreadsByOrder(items, sortOrder)
		items = orderThreadsWithChildren(items)
		shortName := app.harnessShortLabel("", kind)
		if shortName == "" {
			shortName = string(kind)
		}
		groups = append(groups, sidebarThreadGroup{
			Key:            string(kind),
			CollapseKey:    "harness:" + string(kind),
			Title:          shortName,
			Badge:          "●",
			BadgeIsHarness: true,
			Threads:        items,
		})
	}

	for _, kind := range canonical {
		seen[kind] = true
		appendKind(kind)
	}

	var extras []protocol.HarnessKind
	for kind := range byKind {
		if !seen[kind] {
			extras = append(extras, kind)
		}
	}
	sort.Slice(extras, func(i, j int) bool {
		oi, oj := app.harnessOrder("", extras[i]), app.harnessOrder("", extras[j])
		if oi != oj {
			return oi < oj
		}
		return string(extras[i]) < string(extras[j])
	})
	for _, kind := range extras {
		appendKind(kind)
	}

	return groups
}

func (app *App) buildSidebarGroupsForMode(mode client.SidebarGroupMode) []sidebarThreadGroup {
	allMatched := app.collectSidebarMatchedThreads()
	if len(allMatched) == 0 {
		return nil
	}
	sortOrder := client.NormalizeSidebarSortOrder(app.sidebarSort)
	switch client.NormalizeSidebarGroupMode(string(mode)) {
	case client.SidebarGroupProjects:
		return app.buildProjectGroups(allMatched, sortOrder)
	case client.SidebarGroupStatus:
		return app.buildStatusGroups(allMatched, sortOrder)
	case client.SidebarGroupHarness:
		return app.buildHarnessGroups(allMatched, sortOrder)
	default:
		return nil
	}
}

func (app *App) renderSidebarCollapsibleGroupByKey(
	viewMode client.SidebarGroupMode,
	collapseKey string,
	shortcutSlots *ui.Memo[map[string]int],
) {
	resolveGroup := func() (sidebarThreadGroup, bool) {
		for _, g := range app.buildSidebarGroupsForMode(viewMode) {
			if g.CollapseKey == collapseKey {
				return g, true
			}
		}
		return sidebarThreadGroup{}, false
	}

	ui.Column().Key("sgroup-"+collapseKey).Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		hdr := ui.ButtonBase().Key("sgroup-toggle-"+collapseKey).
			Group().
			Label(func() string {
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				ensureString(&app.sidebarQuery).Get()
				if g, ok := resolveGroup(); ok {
					return g.Title
				}
				return ""
			}).
			KeepFocus().
			TabStop(false).
			Style(
				s.Width(s.Fill),
				s.Padding(Space1, Space2),
				s.Gap(Space1),
				s.Radius(RadiusMD),
				s.Align(s.Center),
				s.Cursor(s.CursorPointer),
				transitionInteractiveColors().attr(),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					app.shellRev.Get()
					rowHover, _ := app.effectiveSidebarRowStateBg(app.currentTheme())
					return s.Of(s.Hover(s.Background(rowHover)), s.Pressed(s.Background(rowHover)))
				}),
			)

		hdr.Children(func() {
			ui.Text(func() string {
				app.sidebarRev.Get()
				app.shellRev.Get()
				hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
				if !hasQuery && app.collapsedGroups[collapseKey] {
					return "▸"
				}
				return "▾"
			}).Style(
				s.FontSize(11),
				s.SingleLine(true),
				s.NoShrink(true),
				s.Width(10),
				s.TextColor(s.Palette.TextMuted),
				s.GroupHover(s.TextColor(s.Palette.Text)),
			)

			ui.Show(func() bool {
				app.sidebarRev.Get()
				app.shellRev.Get()
				ensureString(&app.sidebarQuery).Get()
				g, ok := resolveGroup()
				return ok && g.IsPinned
			}, func() {
				ui.Icon(iconPin).Style(
					s.Width(11),
					s.Height(11),
					s.NoShrink(true),
					s.TextColor(s.Palette.Accent),
				)
			})

			ui.Show(func() bool {
				app.sidebarRev.Get()
				app.shellRev.Get()
				ensureString(&app.sidebarQuery).Get()
				g, ok := resolveGroup()
				return ok && g.StatusBucket != ""
			}, func() {
				ui.Box().Style(
					s.Width(6),
					s.Height(6),
					s.NoShrink(true),
					s.Radius(RadiusPill),
					s.Background(func() s.Color {
						app.sidebarRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						ensureString(&app.sidebarQuery).Get()
						spec := app.currentTheme()
						g, ok := resolveGroup()
						if !ok {
							return spec.Tokens.StatusDone
						}
						switch g.StatusBucket {
						case "needs_you":
							return spec.Tokens.StatusApproval
						case "working":
							return spec.Tokens.StatusWorking
						default:
							return spec.Tokens.StatusDone
						}
					}),
				)
			})

			ui.DynamicOn(func() string {
				app.sidebarRev.Get()
				app.shellRev.Get()
				ensureString(&app.sidebarQuery).Get()
				g, ok := resolveGroup()
				if !ok || g.Badge == "" || !g.BadgeIsHarness {
					return ""
				}
				return g.Key
			}, func(harnessKey string) {
				if harnessKey == "" {
					return
				}
				hk := protocol.HarnessKind(harnessKey)
				renderHarnessBrandBadge(app.harnessBrand("", hk), app.harnessShortLabel("", hk), hk, 13).
					Style(
						s.TextColor(s.Palette.TextMuted),
						s.GroupHover(s.TextColor(s.Palette.Text)),
					)
			})

			ui.Text(func() string {
				app.sidebarRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				ensureString(&app.sidebarQuery).Get()
				if g, ok := resolveGroup(); ok {
					return g.Title
				}
				return ""
			}).Style(
				s.FontSize(11),
				s.FontWeight(600),
				s.SingleLine(true),
				s.MinWidth(0),
				s.TextColor(s.Palette.TextMuted),
				s.GroupHover(s.TextColor(s.Palette.Text)),
			).TruncateMiddle()

			ui.Show(func() bool {
				app.sidebarRev.Get()
				app.shellRev.Get()
				ensureString(&app.sidebarQuery).Get()
				g, ok := resolveGroup()
				return ok && g.Badge != "" && !g.BadgeIsHarness
			}, func() {
				ui.Text(func() string {
					app.sidebarRev.Get()
					app.shellRev.Get()
					ensureString(&app.sidebarQuery).Get()
					if g, ok := resolveGroup(); ok {
						return g.Badge
					}
					return ""
				}).Style(
					s.FontSize(9),
					s.FontWeight(500),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(s.Palette.TextMuted),
					s.Padding(1, Space1),
					s.Radius(RadiusSM),
					s.Dynamic(func() s.Attr {
						app.themeRev.Get()
						spec := app.currentTheme()
						return s.Of(
							s.Background(spec.Tokens.TrayBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
						)
					}),
				)
			})

			ui.Spacer()

			ui.Text(func() string {
				app.sidebarRev.Get()
				app.shellRev.Get()
				ensureString(&app.sidebarQuery).Get()
				if g, ok := resolveGroup(); ok {
					return strconv.Itoa(len(g.Threads))
				}
				return "0"
			}).Key("sgroup-count-"+collapseKey).
				Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted)).
				ContentTransition(contentTransitionNumeric())
		})

		hdr.OnClick(func() {
			if app.collapsedGroups == nil {
				app.collapsedGroups = make(map[string]bool)
			}
			app.collapsedGroups[collapseKey] = !app.collapsedGroups[collapseKey]
			app.rebuildFlatThreads()
			app.returnToNormalFocus(vim.CtxSidebar)
			app.notifySidebar()
		})

		ui.Show(func() bool {
			app.sidebarRev.Get()
			app.shellRev.Get()
			hasQuery := strings.TrimSpace(ensureString(&app.sidebarQuery).Get()) != ""
			return hasQuery || !app.collapsedGroups[collapseKey]
		}, func() {
			ui.Column().Key("sgroup-threads-"+collapseKey).
				Style(s.Width(s.Fill), s.Gap(0), transitionDisclosureBody().attr()).
				Children(func() {
					ui.For(func() []string {
						app.sidebarRev.Get()
						app.shellRev.Get()
						ensureString(&app.sidebarQuery).Get()
						g, ok := resolveGroup()
						if !ok {
							return nil
						}
						return threadIDsOf(g.Threads)
					}, func(id string) string {
						return id
					}, func(threadID string) {
						app.renderThreadRowByID(threadID, false, false, shortcutSlots, sidebarTreeLineSpec{
							enabled: true,
							metaFn: func() client.SidebarTreeRowMeta {
								g, ok := resolveGroup()
								if !ok || len(g.Threads) == 0 {
									return client.SidebarTreeRowMeta{IsLastBranch: true}
								}
								if meta, found := buildThreadTreeMeta(g.Threads)[threadID]; found {
									return meta
								}
								return client.SidebarTreeRowMeta{IsLastBranch: true}
							},
						})
					})
				})
		})
	})
}
