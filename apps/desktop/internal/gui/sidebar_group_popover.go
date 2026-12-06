package gui

import (
	"fmt"
	"sort"
	"strings"
	"time"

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
	Threads        []*threadItem
}

func (app *App) openSidebarGroupMenu() {
	if app.securityAlert != nil || app.projectModalOpen || app.settingsOpen {
		return
	}
	if app.sidebarGroupMenuOpen {
		app.closeSidebarGroupMenu()
		return
	}
	wasOverlay := app.vim != nil && app.vim.Mode() == vim.ModeOverlay
	app.closeComposerNonModalPopovers()
	app.pickerOpen = false
	app.commandOpen = false
	app.remoteModalOpen = false
	if wasOverlay {
		app.returnToNormalFocus(vim.CtxSidebar)
	}
	app.sidebarGroupMenuOpen = true
}

func (app *App) closeSidebarGroupMenu() {
	app.sidebarGroupMenuOpen = false
}

func (app *App) toggleSidebarGroupMenu() {
	if app.sidebarGroupMenuOpen {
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

func (app *App) renderSidebarGroupMenuTriggerAndPopover(
	c *ui.Context,
	spec ThemeSpec,
	rowHover ui.Color,
	compactHeader bool,
) {
	t := c.Theme()
	m := app.msgs()

	curMode := client.NormalizeSidebarGroupMode(app.sidebarView)
	curSort := client.NormalizeSidebarSortOrder(app.sidebarSort)
	curModeLabel := app.localizedSidebarGroupMode(curMode)
	curSortLabel := app.localizedSidebarSortOrder(curSort)

	padH := SpaceTight
	maxLabelW := float32(94)
	if compactHeader {
		padH = Space1
		maxLabelW = 72
	}

	trigger := ui.ButtonBase(c.Key("btn-sidebar-group-menu")).
		Label(m.SidebarGroupMenuLabel()).
		Tooltip(m.SidebarGroupMenuTooltip(curModeLabel, curSortLabel)).
		KeepFocus().
		TabStop(false).
		Shrink(0).
		Height(24).
		Padding(0, padH).
		Gap(3).
		Radius(RadiusMD).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Transition(transitionInteractiveColors())

	txtCol := t.TextMuted
	if app.sidebarGroupMenuOpen || trigger.Hovered() {
		trigger.Background(rowHover)
		txtCol = t.Text
	}

	trigger.Children(func() {
		ui.Text(c, curModeLabel).
			FontSize(11).
			FontWeight(500).
			SingleLine().
			TruncateMiddle().
			MaxWidth(maxLabelW).
			MinWidth(0).
			TextColor(txtCol)
		ui.Text(c, "▾").
			FontSize(10).
			SingleLine().
			Shrink(0).
			TextColor(txtCol)
	})

	if trigger.Clicked() {
		app.toggleSidebarGroupMenu()
	}

	if !app.sidebarGroupMenuOpen {
		return
	}

	pop := ui.PopoverBase(c, trigger, &app.sidebarGroupMenuOpen, func(panel ui.Element) {
		panel.Key("sidebar-group-popover").
			Role(ui.RoleMenu).
			Label(m.SidebarGroupMenuLabel()).
			KeepFocus().
			TabStop(false).
			AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd).
			Margin(Space1, 0, 0, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		popW := clampedPopoverWidth(c, 212)
		padV, padH := EvenInset(Space2)
		itemRadius := NestedRadius(RadiusXL, Space2)

		renderSectionLabel := func(key, text string) {
			ui.Text(c.Key(key), text).
				FontSize(10).
				FontWeight(600).
				SingleLine().
				TextColor(t.TextMuted).
				Padding(Space1, Space2, SpaceHair, Space2)
		}

		renderRadioItem := func(key, label string, selected bool, onSelect func()) {
			item := ui.ButtonBase(c.Key(key)).
				Role(ui.RoleMenuItemRadio).
				Label(label).
				Checked(selected).
				KeepFocus().
				TabStop(false).
				FillWidth().
				Padding(SpaceTight, Space2).
				Gap(Space2).
				Radius(itemRadius).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer).
				Transition(transitionInteractiveColors())

			if selected {
				item.Background(spec.Tokens.MenuSelectedBg)
			} else if item.Hovered() {
				item.Background(t.SurfaceHover)
			}

			item.Children(func() {
				lbl := ui.Text(c, label).
					FontSize(12).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					Grow(1).
					TextColor(t.Text)
				if selected {
					lbl.FontWeight(600)
				}
				if selected {
					ui.Text(c, "✓").
						FontSize(12).
						Bold().
						SingleLine().
						Shrink(0).
						TextColor(t.Accent)
				}
			})

			if item.Clicked() {
				onSelect()
				app.closeSidebarGroupMenu()
			}
		}

		ui.Column(c.Key("sidebar-group-menu-list")).
			Width(popW).
			Padding(padV, padH).
			Gap(SpaceHair).
			Children(func() {
				renderSectionLabel("sidebar-group-sec-mode", m.SidebarGroupByLabel())
				for _, mode := range client.AllSidebarGroupModes() {
					mode := mode
					renderRadioItem(
						"sidebar-group-opt-"+string(mode),
						app.localizedSidebarGroupMode(mode),
						curMode == mode,
						func() {
							app.setSidebarViewPreference(string(mode))
						},
					)
				}

				ui.Box(c).FillWidth().Height(1).Margin(Space1, 0).Background(spec.Tokens.HairlineBorder)

				renderSectionLabel("sidebar-group-sec-sort", m.SidebarSortByLabel())
				for _, order := range client.AllSidebarSortOrders() {
					order := order
					renderRadioItem(
						"sidebar-sort-opt-"+string(order),
						app.localizedSidebarSortOrder(order),
						curSort == order,
						func() {
							app.setSidebarSortPreference(string(order))
						},
					)
				}
			})
	})

	if pop.Valid() {
		pop.Transition(transitionPopover())
	}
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
	out := make([]*threadItem, len(pg.Threads))
	copy(out, pg.Threads)
	sortThreadsByOrder(out, client.NormalizeSidebarSortOrder(app.sidebarSort))
	return out
}

func (app *App) collectSidebarMatchedThreads() []*threadItem {
	q := strings.ToLower(strings.TrimSpace(app.sidebarQuery))
	var matched []*threadItem
	for _, pg := range app.projects {
		for _, th := range pg.Threads {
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
	m := app.msgs()
	buckets := map[string][]*threadItem{
		"needs_you": nil,
		"working":   nil,
		"settled":   nil,
	}
	for _, th := range threads {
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

	groups := make([]sidebarThreadGroup, 0, len(order))
	for _, spec := range order {
		items := buckets[spec.key]
		if len(items) == 0 {
			continue
		}
		sortThreadsByOrder(items, sortOrder)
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
	byKey := make(map[string]*sidebarThreadGroup)
	orderKeys := make([]string, 0, 4)

	for _, th := range threads {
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
	return groups
}

func (app *App) buildHarnessGroups(threads []*threadItem, sortOrder client.SidebarSortOrder) []sidebarThreadGroup {
	byKind := make(map[protocol.HarnessKind][]*threadItem)
	for _, th := range threads {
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
	}
	seen := make(map[protocol.HarnessKind]bool, len(canonical))
	groups := make([]sidebarThreadGroup, 0, len(byKind))

	appendKind := func(kind protocol.HarnessKind) {
		items := byKind[kind]
		if len(items) == 0 {
			return
		}
		sortThreadsByOrder(items, sortOrder)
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

func (app *App) renderSidebarCollapsibleGroup(
	c *ui.Context,
	spec ThemeSpec,
	g sidebarThreadGroup,
	active *threadItem,
	hasQuery bool,
) {
	t := c.Theme()
	rowHover, _ := sidebarRowStateBg(spec, app.insetCards)
	collapsed := !hasQuery && app.collapsedGroups[g.CollapseKey]
	foldGlyph := "▾"
	if collapsed {
		foldGlyph = "▸"
	}

	ui.Column(c.Key("sgroup-" + g.CollapseKey)).FillWidth().Gap(Space1).Children(func() {
		hdr := ui.ButtonBase(c.Key("sgroup-toggle-" + g.CollapseKey)).
			Label(g.Title).
			KeepFocus().
			TabStop(false).
			FillWidth().
			Padding(Space1, Space2).
			Gap(Space1).
			Radius(RadiusMD).
			AlignItems(ui.Center).
			Cursor(ui.CursorPointer).
			Transition(transitionInteractiveColors())

		txtCol := t.TextMuted
		if hdr.Hovered() {
			hdr.Background(rowHover)
			txtCol = t.Text
		}

		hdr.Children(func() {
			ui.Text(c, foldGlyph).
				FontSize(11).
				SingleLine().
				Shrink(0).
				Width(10).
				TextColor(txtCol)

			if g.StatusBucket != "" {
				var dotCol ui.Color
				switch g.StatusBucket {
				case "needs_you":
					dotCol = spec.Tokens.StatusApproval
				case "working":
					dotCol = spec.Tokens.StatusWorking
				default:
					dotCol = spec.Tokens.StatusDone
				}
				ui.Box(c).Size(6, 6).Shrink(0).Radius(RadiusPill).Background(dotCol)
			}

			if g.Badge != "" && g.BadgeIsHarness {
				ui.Text(c, g.Badge).
					FontSize(12).
					SingleLine().
					Shrink(0).
					TextColor(txtCol)
			}

			ui.Text(c, g.Title).
				FontSize(11).
				FontWeight(600).
				SingleLine().
				TruncateMiddle().
				MinWidth(0).
				TextColor(txtCol)

			if g.Badge != "" && !g.BadgeIsHarness {
				ui.Text(c, g.Badge).
					FontSize(9).
					FontWeight(500).
					SingleLine().
					Shrink(0).
					TextColor(t.TextMuted).
					Background(spec.Tokens.TrayBg).
					Border(1, spec.Tokens.HairlineBorder).
					Padding(1, Space1).
					Radius(RadiusSM)
			}

			ui.Spacer(c)

			ui.Text(c.Key("sgroup-count-"+g.CollapseKey), fmt.Sprintf("%d", len(g.Threads))).
				FontSize(11).
				FontFeatures("tnum").
				SingleLine().
				Shrink(0).
				TextColor(t.TextMuted).
				ContentTransition(contentTransitionNumeric())
		})

		if hdr.Clicked() {
			if app.collapsedGroups == nil {
				app.collapsedGroups = make(map[string]bool)
			}
			app.collapsedGroups[g.CollapseKey] = !app.collapsedGroups[g.CollapseKey]
			app.rebuildFlatThreads()
			app.returnToNormalFocus(vim.CtxSidebar)
		}

		if collapsed {
			return
		}

		ui.Column(c.Key("sgroup-threads-" + g.CollapseKey)).
			FillWidth().
			Gap(Space1).
			Transition(transitionDisclosureBody()).
			Children(func() {
				for _, th := range g.Threads {
					th := th
					app.renderT3ThreadRow(c, spec, th, active, false, false)
				}
			})
	})
}
