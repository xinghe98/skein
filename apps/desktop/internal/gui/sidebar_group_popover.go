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
	case client.SidebarGroupHost:
		return m.SidebarViewHost()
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
	for _, pg := range app.projects {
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
		for _, th := range pg.Threads {
			if th == nil || th.Ephemeral {
				continue
			}
			if q != "" &&
				!strings.Contains(strings.ToLower(th.Title), q) &&
				!strings.Contains(strings.ToLower(pg.Name), q) &&
				!strings.Contains(strings.ToLower(th.SourceBranch()), q) {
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
	st := th.Status
	if st != protocol.SessionWaitingApproval && st != protocol.SessionError && app.isThreadRunning(th) {
		st = protocol.SessionRunning
	}
	return client.SessionStatusBucket(st, th.PendingApproval != nil)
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
		sortThreadsByOrder(items, sortOrder)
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

func hostTransportLabel(hs client.HostState) string {
	mode := hs.ActiveMode
	if mode == "" {
		mode = hs.Host.Mode
	}
	switch mode {
	case protocol.TransportLocal:
		return "local"
	case protocol.TransportSSH:
		return "SSH"
	case protocol.TransportRelay:
		return "Relay(E2EE)"
	case protocol.TransportWSS:
		return "WSS"
	default:
		if strings.TrimSpace(string(mode)) != "" {
			return string(mode)
		}
		return ""
	}
}

func (app *App) resolveHostGroupMeta(th *threadItem) (key, title, badge string, isLocal bool) {
	m := app.msgs()
	if hs, ok := app.hostStateForID(th.HostID); ok {
		isLocal = hs.Host.Mode == protocol.TransportLocal
		key = strings.TrimSpace(hs.Host.ID)
		if key == "" {
			key = "host-local"
		}
		if isLocal {
			title = m.SidebarHostLocal()
			if name := strings.TrimSpace(hs.Host.Name); name != "" && !strings.EqualFold(name, "local") && !strings.EqualFold(name, "localhost") {
				title = name
			}
			badge = "local"
			return key, title, badge, true
		}
		title = strings.TrimSpace(hs.Host.Name)
		if title == "" {
			title = key
		}
		badge = hostTransportLabel(hs)
		return key, title, badge, false
	}

	capsule := strings.TrimSpace(th.HostCapsule)
	hostID := strings.TrimSpace(th.HostID)
	if hostID == "host-local" || strings.EqualFold(capsule, "local") || (hostID == "" && capsule == "") {
		if hostID == "" {
			hostID = "host-local"
		}
		return hostID, m.SidebarHostLocal(), "local", true
	}

	key = hostID
	if key == "" {
		key = capsule
	}
	if name, transport, ok := strings.Cut(capsule, "·"); ok {
		title = strings.TrimSpace(name)
		badge = strings.TrimSpace(transport)
		if title == "" {
			title = key
		}
		return key, title, badge, false
	}
	if capsule != "" {
		return key, capsule, "", false
	}
	return key, key, "", false
}

func (app *App) buildHostGroups(threads []*threadItem, sortOrder client.SidebarSortOrder) []sidebarThreadGroup {
	pinnedGrp, unpinned := app.buildPinnedGroup(threads, sortOrder)
	byKey := make(map[string]*sidebarThreadGroup)
	orderKeys := make([]string, 0, 4)

	for _, th := range unpinned {
		key, title, badge, isLocal := app.resolveHostGroupMeta(th)
		g, ok := byKey[key]
		if !ok {
			g = &sidebarThreadGroup{
				Key:         key,
				CollapseKey: "host:" + key,
				Title:       title,
				Badge:       badge,
				IsLocalHost: isLocal,
			}
			byKey[key] = g
			orderKeys = append(orderKeys, key)
		}
		g.Threads = append(g.Threads, th)
	}

	groups := make([]sidebarThreadGroup, 0, len(orderKeys))
	for _, k := range orderKeys {
		g := byKey[k]
		sortThreadsByOrder(g.Threads, sortOrder)
		g.Threads = orderThreadsWithChildren(g.Threads)
		groups = append(groups, *g)
	}

	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].IsLocalHost != groups[j].IsLocalHost {
			return groups[i].IsLocalHost
		}
		ti := strings.ToLower(groups[i].Title)
		tj := strings.ToLower(groups[j].Title)
		if ti != tj {
			return ti < tj
		}
		return groups[i].Key < groups[j].Key
	})
	if pinnedGrp != nil {
		out := make([]sidebarThreadGroup, 0, len(groups)+1)
		out = append(out, *pinnedGrp)
		out = append(out, groups...)
		return out
	}
	return groups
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

	canonical := []protocol.HarnessKind{
		protocol.HarnessCodex,
		protocol.HarnessOMP,
		protocol.HarnessOpenCode,
		protocol.HarnessAntigravity,
		protocol.HarnessDroid,
	}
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
		mark, shortName := harnessMarkAndShortName(kind)
		groups = append(groups, sidebarThreadGroup{
			Key:            string(kind),
			CollapseKey:    "harness:" + string(kind),
			Title:          shortName,
			Badge:          mark,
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
	switch mode {
	case client.SidebarGroupProjects:
		return app.buildProjectGroups(allMatched, sortOrder)
	case client.SidebarGroupStatus:
		return app.buildStatusGroups(allMatched, sortOrder)
	case client.SidebarGroupHost:
		return app.buildHostGroups(allMatched, sortOrder)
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
				renderBrandLogo(protocol.ResolveHarnessBrand(protocol.HarnessKind(harnessKey)), 13).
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
