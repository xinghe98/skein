package gui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

type harnessesBusyConfirmState struct {
	hostID         string
	targetHarness  protocol.HarnessKind // empty = upgrade all
	busyHarness    protocol.HarnessKind // harness reported by ErrHarnessUpgradeBusySessions
	activeSessions int
}

type pendingHarnessesOutcome struct {
	seq         uint64
	hostID      string
	action      string // "status" | "check" | "upgrade" | "cancel"
	harness     protocol.HarnessKind
	states      []protocol.HarnessUpgradeState
	busyConfirm *harnessesBusyConfirmState
	errText     string
	quiet       bool
}

type harnessManageRow struct {
	Kind            protocol.HarnessKind
	Info            protocol.HarnessInfo
	Upgrade         protocol.HarnessUpgradeState
	HasUpgradeState bool
	PendingOp       string
}

func (app *App) harnessesAvailableHosts() []client.HostState {
	return app.effectiveHosts()
}

func (app *App) resolveHarnessesHostID(candidate string) string {
	hosts := app.harnessesAvailableHosts()
	findMatch := func(id string) string {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return ""
		}
		for _, hs := range hosts {
			if hs.Host.ID == trimmed {
				return hs.Host.ID
			}
		}
		if resolved := app.resolvePoolHostID(trimmed); resolved != "" {
			for _, hs := range hosts {
				if hs.Host.ID == resolved {
					return hs.Host.ID
				}
			}
		}
		return ""
	}
	if matched := findMatch(candidate); matched != "" {
		return matched
	}
	if matched := findMatch(app.harnessesSelectedHostID); matched != "" {
		return matched
	}
	if matched := findMatch(app.bestPairingHostID()); matched != "" {
		return matched
	}
	if matched := findMatch(app.activeHostID()); matched != "" {
		return matched
	}
	if len(hosts) > 0 && strings.TrimSpace(hosts[0].Host.ID) != "" {
		return hosts[0].Host.ID
	}
	return "host-local"
}

func (app *App) ensureHarnessesSelectedHost() string {
	hid := app.resolveHarnessesHostID(app.harnessesSelectedHostID)
	app.harnessesSelectedHostID = hid
	return hid
}

func (app *App) isHarnessesHostLocked(hostID string) bool {
	if app == nil || app.pool == nil {
		return false
	}
	hid := app.resolveHarnessesHostID(hostID)
	return !app.hasLivePoolHost(hid) || app.isHostConnectingOrSyncing(hid)
}

func harnessPendingKey(hostID string, kind protocol.HarnessKind) string {
	return strings.TrimSpace(hostID) + ":" + strings.ToLower(strings.TrimSpace(string(kind)))
}

func (app *App) setHarnessPendingOp(hostID string, kind protocol.HarnessKind, op string) {
	if app.harnessesPendingOps == nil {
		app.harnessesPendingOps = make(map[string]string)
	}
	key := harnessPendingKey(hostID, kind)
	if op == "" {
		delete(app.harnessesPendingOps, key)
		return
	}
	app.harnessesPendingOps[key] = op
}

func (app *App) harnessPendingOp(hostID string, kind protocol.HarnessKind) string {
	if app.harnessesPendingOps == nil {
		return ""
	}
	return app.harnessesPendingOps[harnessPendingKey(hostID, kind)]
}

func (app *App) harnessManageRowsForHost(hostID string) []harnessManageRow {
	hid := app.resolveHarnessesHostID(hostID)
	catalog := app.harnessCatalogForHost(hid)
	infoByKind := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(catalog))
	for _, hi := range catalog {
		if !isStructuredHarnessInfo(hi) {
			continue
		}
		infoByKind[hi.Kind] = hi
	}
	upgradeByKind := make(map[protocol.HarnessKind]protocol.HarnessUpgradeState)
	if hs, ok := app.hostStateForID(hid); ok {
		for _, st := range hs.HarnessUpgrades {
			kind := protocol.NormalizeHarnessKind(string(st.Kind))
			if kind == "" || kind == protocol.HarnessPTY {
				continue
			}
			st.Kind = kind
			upgradeByKind[kind] = st
			if _, exists := infoByKind[kind]; !exists {
				shortName := protocol.HarnessShortLabel(kind)
				if shortName == "" {
					shortName = string(kind)
				}
				infoByKind[kind] = protocol.HarnessInfo{
					Kind:        kind,
					DisplayName: shortName,
					ShortLabel:  shortName,
					Brand:       protocol.ResolveHarnessBrand(kind),
					Order:       protocol.HarnessOrder(kind),
					Version:     st.CurrentVersion,
					Available:   strings.TrimSpace(st.CurrentVersion) != "",
				}
			}
		}
	}

	// Ensure every registered canonical structured harness is also present.
	for _, desc := range protocol.StructuredHarnessDescriptors() {
		if _, exists := infoByKind[desc.Kind]; !exists {
			infoByKind[desc.Kind] = protocol.HarnessInfo{
				Kind:        desc.Kind,
				DisplayName: desc.ShortLabel,
				ShortLabel:  desc.ShortLabel,
				Brand:       desc.Brand,
				Order:       desc.Order,
				Available:   false,
			}
		}
	}

	kinds := make([]protocol.HarnessKind, 0, len(infoByKind))
	for kind := range infoByKind {
		kinds = append(kinds, kind)
	}
	sort.Slice(kinds, func(i, j int) bool {
		oi, oj := harnessInfoOrder(infoByKind[kinds[i]]), harnessInfoOrder(infoByKind[kinds[j]])
		if oi != oj {
			return oi < oj
		}
		return kinds[i] < kinds[j]
	})

	out := make([]harnessManageRow, 0, len(kinds))
	for _, kind := range kinds {
		hi := infoByKind[kind]
		if strings.TrimSpace(hi.DisplayName) == "" {
			hi.DisplayName = harnessInfoShortLabel(hi)
		}

		up, hasUp := upgradeByKind[kind]
		if !hasUp {
			up = protocol.HarnessUpgradeState{
				Kind:            kind,
				Phase:           protocol.HarnessUpgradePhaseIdle,
				CheckStatus:     protocol.HarnessUpdateCheckUnknown,
				SupportsCheck:   hi.SupportsUpgradeCheck,
				SupportsUpgrade: hi.SupportsUpgrade,
				CurrentVersion:  hi.Version,
			}
		} else if strings.TrimSpace(up.CurrentVersion) == "" && strings.TrimSpace(hi.Version) != "" {
			up.CurrentVersion = hi.Version
		}

		out = append(out, harnessManageRow{
			Kind:            kind,
			Info:            hi,
			Upgrade:         up,
			HasUpgradeState: hasUp,
			PendingOp:       app.harnessPendingOp(hid, kind),
		})
	}
	return out
}

// -----------------------------------------------------------------------------
// Async Harness Upgrade RPC Bridge
// -----------------------------------------------------------------------------

func (app *App) queueHarnessesOutcome(out pendingHarnessesOutcome) {
	app.poolMu.Lock()
	app.pendingHarnessesOutcomes = append(app.pendingHarnessesOutcomes, out)
	app.poolMu.Unlock()
	app.poolDirty.Store(true)
	app.invalidateUI()
}

func (app *App) refreshHarnessUpgradeStatusAsync(hostID string) {
	if app == nil {
		return
	}
	hid := app.resolveHarnessesHostID(hostID)
	if app.pool == nil || !app.hasLivePoolHost(hid) {
		app.harnessesLoading = false
		app.notifySettings()
		return
	}
	resolvedHID := app.resolvePoolHostID(hid)
	app.harnessesReqSeq++
	seq := app.harnessesReqSeq
	app.harnessesStatusSeq = seq
	app.harnessesLoading = true
	m := app.msgs()
	app.notifySettings()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		res, err := app.pool.GetHarnessUpgradeStatus(ctx, resolvedHID, "")
		out := pendingHarnessesOutcome{
			seq:    seq,
			hostID: resolvedHID,
			action: "status",
			states: res.States,
			quiet:  true,
		}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			if !protocol.IsErrorCode(err, protocol.ErrMethodNotFound) {
				out.errText = localizeRPCErrorWith(m, err)
			}
		}
		app.queueHarnessesOutcome(out)
	}()
}

func (app *App) checkHarnessUpdatesAsync(hostID string, harness protocol.HarnessKind, force bool) {
	if app == nil {
		return
	}
	hid := app.resolveHarnessesHostID(hostID)
	if app.pool == nil || !app.hasLivePoolHost(hid) {
		app.harnessesErr = app.msgs().RemoteHostDisconnectedErr()
		app.notifySettings()
		return
	}
	resolvedHID := app.resolvePoolHostID(hid)
	app.harnessesReqSeq++
	seq := app.harnessesReqSeq
	m := app.msgs()
	app.harnessesErr = ""
	if harness == "" {
		app.harnessesCheckingAll = true
		app.harnessesCheckAllSeq = seq
	} else {
		app.setHarnessPendingOp(hid, harness, "check")
	}
	app.notifySettings()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 45*time.Second)
		defer cancel()
		res, err := app.pool.CheckHarnessUpdates(ctx, resolvedHID, harness, force)
		out := pendingHarnessesOutcome{
			seq:     seq,
			hostID:  resolvedHID,
			action:  "check",
			harness: harness,
			states:  res.States,
		}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			out.errText = localizeRPCErrorWith(m, err)
		}
		app.queueHarnessesOutcome(out)
	}()
}

func (app *App) upgradeHarnessAsync(hostID string, harness protocol.HarnessKind, force bool) {
	if app == nil {
		return
	}
	hid := app.resolveHarnessesHostID(hostID)
	if app.pool == nil || !app.hasLivePoolHost(hid) {
		app.harnessesErr = app.msgs().RemoteHostDisconnectedErr()
		app.notifySettings()
		return
	}
	resolvedHID := app.resolvePoolHostID(hid)
	app.harnessesReqSeq++
	seq := app.harnessesReqSeq
	m := app.msgs()
	app.harnessesErr = ""
	if force {
		app.harnessesBusyConfirm = nil
	}
	if harness != "" {
		app.setHarnessPendingOp(hid, harness, "upgrade")
	}
	app.notifySettings()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 30*time.Second)
		defer cancel()
		res, err := app.pool.UpgradeHarness(ctx, resolvedHID, harness, force)
		out := pendingHarnessesOutcome{
			seq:     seq,
			hostID:  resolvedHID,
			action:  "upgrade",
			harness: harness,
			states:  res.States,
		}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.ErrorCode == protocol.ErrHarnessUpgradeBusySessions {
				busyKind := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(extractRPCStringArg(rpcErr.Args, "harness"))))
				if busyKind == "" {
					busyKind = harness
				}
				active := extractRPCIntArg(rpcErr.Args, "active_sessions", "activeSessions")
				if active <= 0 {
					active = 1
				}
				out.busyConfirm = &harnessesBusyConfirmState{
					hostID:         resolvedHID,
					targetHarness:  harness,
					busyHarness:    busyKind,
					activeSessions: active,
				}
			} else {
				out.errText = localizeRPCErrorWith(m, err)
			}
		}
		app.queueHarnessesOutcome(out)
	}()
}

func (app *App) cancelHarnessUpgradeAsync(hostID string, harness protocol.HarnessKind) {
	if app == nil {
		return
	}
	hid := app.resolveHarnessesHostID(hostID)
	if app.pool == nil || !app.hasLivePoolHost(hid) {
		app.harnessesErr = app.msgs().RemoteHostDisconnectedErr()
		app.notifySettings()
		return
	}
	resolvedHID := app.resolvePoolHostID(hid)
	app.harnessesReqSeq++
	seq := app.harnessesReqSeq
	m := app.msgs()
	if harness != "" {
		app.setHarnessPendingOp(hid, harness, "cancel")
	}
	app.notifySettings()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		res, err := app.pool.CancelHarnessUpgrade(ctx, resolvedHID, harness)
		out := pendingHarnessesOutcome{
			seq:     seq,
			hostID:  resolvedHID,
			action:  "cancel",
			harness: harness,
			states:  res.States,
		}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			out.errText = localizeRPCErrorWith(m, err)
		}
		app.queueHarnessesOutcome(out)
	}()
}

func (app *App) applyPendingHarnessesOutcomes(outcomes []pendingHarnessesOutcome) {
	if app == nil || len(outcomes) == 0 {
		return
	}
	for _, out := range outcomes {
		if out.harness != "" {
			app.setHarnessPendingOp(out.hostID, out.harness, "")
			if sel := app.resolveHarnessesHostID(app.harnessesSelectedHostID); sel != out.hostID {
				app.setHarnessPendingOp(sel, out.harness, "")
			}
		}
		switch out.action {
		case "status":
			if out.seq == app.harnessesStatusSeq {
				app.harnessesLoading = false
			}
		case "check":
			if out.harness == "" && out.seq == app.harnessesCheckAllSeq {
				app.harnessesCheckingAll = false
			}
		}
		if out.busyConfirm != nil {
			bc := *out.busyConfirm
			app.harnessesBusyConfirm = &bc
			app.harnessesErr = ""
			if !app.settingsOpen || app.settingsPage != settingsPageHarnesses {
				label := app.harnessShortLabel(out.hostID, bc.busyHarness)
				if strings.TrimSpace(label) == "" {
					label = string(bc.busyHarness)
				}
				app.showToastError(app.msgs().ErrHarnessUpgradeBusySessions(label, bc.activeSessions))
			}
			continue
		}
		if out.errText != "" {
			if !out.quiet {
				app.harnessesErr = out.errText
				if !app.settingsOpen || app.settingsPage != settingsPageHarnesses {
					app.showToastError(out.errText)
				}
			}
		} else if !out.quiet {
			app.harnessesErr = ""
			if out.action == "upgrade" {
				app.harnessesBusyConfirm = nil
			}
		}
	}
}

// -----------------------------------------------------------------------------
// Formatting Helpers
// -----------------------------------------------------------------------------

func formatHarnessVersionTag(raw string) string {
	norm := protocol.NormalizeHarnessVersion(raw)
	if norm == "" {
		return ""
	}
	return "v" + norm
}

func boundHarnessLogForDisplay(raw string) string {
	cleaned := strings.TrimSpace(protocol.StripANSIEscapes(raw))
	if cleaned == "" {
		return ""
	}
	const maxLines = 40
	const maxRunes = 3600
	lines := strings.Split(cleaned, "\n")
	if len(lines) > maxLines {
		lines = append([]string{"…"}, lines[len(lines)-maxLines:]...)
	}
	joined := strings.Join(lines, "\n")
	runes := []rune(joined)
	if len(runes) > maxRunes {
		joined = "…\n" + string(runes[len(runes)-maxRunes:])
	}
	return joined
}

func harnessStatusPillStyle(
	spec ThemeSpec,
	m locales.Messages,
	row harnessManageRow,
) (label string, fg, bg s.Color) {
	up := row.Upgrade
	if row.PendingOp == "check" || up.Phase == protocol.HarnessUpgradePhaseChecking {
		return m.SettingsHarnessStatusChecking(), spec.UI.Accent, spec.UI.Accent.Alpha(0.14)
	}
	if row.PendingOp == "upgrade" || up.Phase == protocol.HarnessUpgradePhaseUpgrading {
		return m.SettingsHarnessStatusUpgrading(), spec.UI.Accent, spec.UI.Accent.Alpha(0.14)
	}
	if !row.Info.Available {
		return m.SettingsHarnessStatusNotInstalled(), spec.UI.TextMuted, spec.Tokens.TrayBg
	}

	switch up.Phase {
	case protocol.HarnessUpgradePhaseSucceeded:
		prev := formatHarnessVersionTag(up.PreviousVersion)
		cur := formatHarnessVersionTag(up.CurrentVersion)
		if prev != "" && cur != "" && prev != cur {
			return fmt.Sprintf("%s · %s → %s", m.SettingsHarnessStatusUpgraded(), prev, cur),
				spec.Tokens.StatusDone, spec.Tokens.StatusDone.Alpha(0.14)
		}
		return m.SettingsHarnessStatusUpgraded(), spec.Tokens.StatusDone, spec.Tokens.StatusDone.Alpha(0.14)
	case protocol.HarnessUpgradePhaseFailed:
		return m.SettingsHarnessStatusFailed(), spec.Tokens.StatusFailed, spec.Tokens.StatusFailed.Alpha(0.14)
	case protocol.HarnessUpgradePhaseCancelled:
		return m.SettingsHarnessStatusCancelled(), spec.UI.TextMuted, spec.Tokens.TrayBg
	case protocol.HarnessUpgradePhaseUnsupported:
		return m.SettingsHarnessStatusExternal(), spec.Tokens.StatusApproval, spec.Tokens.StatusApproval.Alpha(0.14)
	}

	switch up.CheckStatus {
	case protocol.HarnessUpdateCheckAvailable:
		cur := formatHarnessVersionTag(up.CurrentVersion)
		latest := formatHarnessVersionTag(up.LatestVersion)
		if cur != "" && latest != "" && cur != latest {
			return fmt.Sprintf("%s → %s", cur, latest),
				spec.UI.Accent, spec.UI.Accent.Alpha(0.14)
		}
		return m.SettingsHarnessStatusUpdateAvailable(), spec.UI.Accent, spec.UI.Accent.Alpha(0.14)
	case protocol.HarnessUpdateCheckUpToDate:
		return m.SettingsHarnessStatusUpToDate(), spec.Tokens.StatusDone, spec.Tokens.StatusDone.Alpha(0.14)
	case protocol.HarnessUpdateCheckUnsupported:
		return m.SettingsHarnessStatusExternal(), spec.Tokens.StatusApproval, spec.Tokens.StatusApproval.Alpha(0.14)
	case protocol.HarnessUpdateCheckError:
		return m.SettingsHarnessStatusFailed(), spec.Tokens.StatusFailed, spec.Tokens.StatusFailed.Alpha(0.14)
	}

	if up.Phase == protocol.HarnessUpgradePhaseUpToDate {
		return m.SettingsHarnessStatusUpToDate(), spec.Tokens.StatusDone, spec.Tokens.StatusDone.Alpha(0.14)
	}
	if row.HasUpgradeState && !up.SupportsUpgrade {
		return m.SettingsHarnessStatusExternal(), spec.Tokens.StatusApproval, spec.Tokens.StatusApproval.Alpha(0.14)
	}
	return m.SettingsHarnessStatusInstalled(), spec.UI.TextMuted, spec.Tokens.TrayBg
}

func harnessMetaSummaryLine(m locales.Messages, row harnessManageRow) string {
	var parts []string
	curVer := formatHarnessVersionTag(row.Upgrade.CurrentVersion)
	if curVer == "" {
		curVer = formatHarnessVersionTag(row.Info.Version)
	}
	if curVer != "" {
		if row.Upgrade.CheckStatus == protocol.HarnessUpdateCheckAvailable {
			if latest := formatHarnessVersionTag(row.Upgrade.LatestVersion); latest != "" && latest != curVer {
				parts = append(parts, fmt.Sprintf("%s → %s", curVer, latest))
			} else {
				parts = append(parts, curVer)
			}
		} else {
			parts = append(parts, curVer)
		}
	} else if row.Info.Available {
		parts = append(parts, m.SettingsHarnessVersionUnknown())
	}

	if len(row.Info.Models) > 0 {
		parts = append(parts, m.SettingsHarnessModelsCount(len(row.Info.Models)))
	} else if row.Info.Available {
		switch strings.ToLower(strings.TrimSpace(row.Info.CatalogStatus)) {
		case "loading":
			parts = append(parts, m.SettingsHarnessCatalogLoading())
		case "auth_required":
			parts = append(parts, m.SettingsHarnessCatalogAuthRequired())
		case "error":
			parts = append(parts, m.SettingsHarnessCatalogError())
		}
	}

	if row.Upgrade.ActiveSessions > 0 {
		parts = append(parts, m.SettingsHarnessActiveSessions(row.Upgrade.ActiveSessions))
	}

	return strings.Join(parts, " · ")
}

func (app *App) isHarnessLogOpen(hostID string, row harnessManageRow) bool {
	if strings.TrimSpace(row.Upgrade.OutputTail) == "" && strings.TrimSpace(row.Upgrade.ErrorMessage) == "" {
		return false
	}
	key := harnessPendingKey(hostID, row.Kind)
	if app.harnessesLogExpanded != nil {
		if explicit, ok := app.harnessesLogExpanded[key]; ok {
			return explicit
		}
	}
	return row.Upgrade.Phase == protocol.HarnessUpgradePhaseUpgrading ||
		row.Upgrade.Phase == protocol.HarnessUpgradePhaseFailed
}

func (app *App) toggleHarnessLogOpen(hostID string, row harnessManageRow) {
	if app.harnessesLogExpanded == nil {
		app.harnessesLogExpanded = make(map[string]bool)
	}
	key := harnessPendingKey(hostID, row.Kind)
	app.harnessesLogExpanded[key] = !app.isHarnessLogOpen(hostID, row)
	app.notifySettings()
}

// -----------------------------------------------------------------------------
// Page: Settings -> Harnesses
// -----------------------------------------------------------------------------

func (app *App) renderSettingsHarnessesPage(_ ThemeSpec) {
	c := ui.Current()
	m := app.msgs()

	// 1. Page Header with Check Updates + Upgrade All actions
	renderSettingsPageHeader(m.SettingsPageHarnesses(), m.SettingsPageHarnessesDesc(), func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(SpaceTight), s.NoShrink(true), s.Wrap(true)).Children(func() {
			checkDisabled := func() bool {
				app.settingsRev.Get()
				app.shellRev.Get()
				hid := app.resolveHarnessesHostID(app.harnessesSelectedHostID)
				if app.harnessesCheckingAll || app.isHarnessesHostLocked(hid) {
					return true
				}
				for _, row := range app.harnessManageRowsForHost(hid) {
					if row.PendingOp == "check" || row.Upgrade.Phase == protocol.HarnessUpgradePhaseChecking {
						return true
					}
				}
				return false
			}

			checkBtn := ui.ButtonBase().Key("btn-harnesses-check-all").
				Group().
				Label(func() string {
					app.settingsRev.Get()
					if app.harnessesCheckingAll {
						return m.SettingsHarnessesCheckingBtn()
					}
					return m.SettingsHarnessesCheckAllBtn()
				}).
				KeepFocus().
				Disabled(checkDisabled).
				Style(
					s.NoShrink(true),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(Space1),
					s.Padding(4, 10),
					s.Radius(RadiusMD),
					s.BorderWidth(1),
					s.Background(s.Palette.Surface),
					s.BorderColor(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					transitionInteractiveColors().attr(),
				)
			checkBtn.Children(func() {
				ui.Icon(iconRefreshCw).Style(
					s.Width(12),
					s.Height(12),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				)
				ui.Text(func() string {
					app.settingsRev.Get()
					if app.harnessesCheckingAll {
						return m.SettingsHarnessesCheckingBtn()
					}
					return m.SettingsHarnessesCheckAllBtn()
				}).Style(
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Text),
				)
			})
			checkBtn.OnClick(func() {
				hid := app.ensureHarnessesSelectedHost()
				if !app.harnessesCheckingAll && !app.isHarnessesHostLocked(hid) {
					app.checkHarnessUpdatesAsync(hid, "", true)
				}
			})

			upgradeAllDisabled := func() bool {
				app.settingsRev.Get()
				app.shellRev.Get()
				hid := app.resolveHarnessesHostID(app.harnessesSelectedHostID)
				if app.isHarnessesHostLocked(hid) {
					return true
				}
				rows := app.harnessManageRowsForHost(hid)
				anyUpgradable := false
				for _, row := range rows {
					if row.PendingOp == "upgrade" || row.Upgrade.Phase == protocol.HarnessUpgradePhaseUpgrading {
						return true
					}
					if row.Info.Available && row.Upgrade.SupportsUpgrade {
						anyUpgradable = true
					}
				}
				return !anyUpgradable
			}

			ui.PrimaryButton(func() string {
				app.settingsRev.Get()
				app.shellRev.Get()
				hid := app.resolveHarnessesHostID(app.harnessesSelectedHostID)
				var states []protocol.HarnessUpgradeState
				if hs, ok := app.hostStateForID(hid); ok {
					states = hs.HarnessUpgrades
				}
				if avail := protocol.CountHarnessUpdatesAvailable(states); avail > 0 {
					return m.SettingsHarnessesUpgradeAllCountBtn(avail)
				}
				return m.SettingsHarnessesUpgradeAllBtn()
			}).Key("btn-harnesses-upgrade-all").
				Disabled(upgradeAllDisabled).
				KeepFocus().
				Style(s.FontSize(12), s.Padding(4, 10)).
				OnClick(func() {
					hid := app.ensureHarnessesSelectedHost()
					app.upgradeHarnessAsync(hid, "", false)
				})
		})
	})

	// 2. Multi-host selector (shown whenever multiple hosts are configured)
	type harnessesHostBarKey struct {
		sig        string
		selectedID string
		themeRev   uint64
	}
	ui.DynamicOn(func() harnessesHostBarKey {
		app.settingsRev.Get()
		app.shellRev.Get()
		tRev := app.themeRev.Get()
		hosts := app.harnessesAvailableHosts()
		var b strings.Builder
		for _, hs := range hosts {
			fmt.Fprintf(&b, "%s:%s:%s|", hs.Host.ID, hs.Host.Name, hs.Phase)
		}
		return harnessesHostBarKey{
			sig:        b.String(),
			selectedID: app.resolveHarnessesHostID(app.harnessesSelectedHostID),
			themeRev:   tRev,
		}
	}, func(hk harnessesHostBarKey) {
		hosts := app.harnessesAvailableHosts()
		if len(hosts) <= 1 {
			return
		}
		spec := app.currentTheme()
		ui.Row().Key("harnesses-host-selector").
			Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).
			Children(func() {
				ui.Text(app.msgs().SettingsRolesHostLabel()).Style(
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.TextMuted),
				)
				for _, hs := range hosts {
					hs := hs
					isSel := hs.Host.ID == hk.selectedID
					dotCol := s.Palette.TextMuted
					if hs.Phase == client.PhaseLive || (app.pool == nil && hs.Host.Connected) {
						dotCol = spec.Tokens.StatusDone
					} else if isConnectingOrSyncingPhase(hs.Phase) {
						dotCol = spec.Tokens.StatusApproval
					}
					btn := ui.ButtonBase().Key("btn-harnesses-host-" + hs.Host.ID).
						Role(ui.RoleRadio).
						Checked(func() bool {
							app.settingsRev.Get()
							return app.resolveHarnessesHostID(app.harnessesSelectedHostID) == hs.Host.ID
						}).
						Label(hs.Host.Name).
						KeepFocus().
						Style(
							s.Padding(3, 9),
							s.Gap(Space1),
							s.Align(s.Center),
							s.Radius(RadiusMD),
							s.BorderWidth(1),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							func() s.Attr {
								if isSel {
									return s.Of(
										s.Background(s.Palette.SurfaceHover),
										s.BorderColor(s.Palette.Accent),
									)
								}
								return s.Of(
									s.Background(s.Palette.Surface),
									s.BorderColor(spec.Tokens.HairlineBorder),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								)
							}(),
						)
					btn.Children(func() {
						ui.Box().AccessHidden(true).Style(
							s.Width(6), s.Height(6), s.Radius(RadiusPill), s.NoShrink(true),
							s.Background(dotCol),
						)
						ui.Text(hs.Host.Name).Style(
							s.FontSize(12),
							s.FontWeight(func() s.Weight {
								if isSel {
									return s.Semibold
								}
								return s.Regular
							}()),
							s.SingleLine(true),
							s.TextColor(s.Palette.Text),
						)
					})
					btn.OnClick(func() {
						if app.harnessesSelectedHostID != hs.Host.ID {
							app.harnessesSelectedHostID = hs.Host.ID
							app.harnessesErr = ""
							app.harnessesBusyConfirm = nil
							app.refreshHarnessUpgradeStatusAsync(hs.Host.ID)
							app.notifySettings()
						}
					})
				}
			})
	})

	// 3. Inline Busy-Sessions Confirmation Banner
	ui.Show(func() bool {
		app.settingsRev.Get()
		if app.harnessesBusyConfirm == nil {
			return false
		}
		hid := app.resolveHarnessesHostID(app.harnessesSelectedHostID)
		return app.harnessesBusyConfirm.hostID == "" ||
			app.harnessesBusyConfirm.hostID == hid ||
			app.harnessesBusyConfirm.hostID == app.resolvePoolHostID(hid)
	}, func() {
		ui.Dynamic(func() {
			app.settingsRev.Get()
			app.themeRev.Get()
			bc := app.harnessesBusyConfirm
			if bc == nil {
				return
			}
			spec := app.currentTheme()
			curMsgs := app.msgs()
			busyName := app.harnessShortLabel(bc.hostID, bc.busyHarness)
			if strings.TrimSpace(busyName) == "" {
				busyName = string(bc.busyHarness)
			}
			confirmCopy := *bc
			ui.Column().Key("harnesses-busy-confirm-banner").
				Role(ui.RoleAlert).
				Style(
					s.Width(s.Fill),
					s.Padding(Space3, Space4),
					s.Gap(Space2),
					s.Radius(RadiusLG),
					s.BorderWidth(1),
					s.Background(spec.Tokens.StatusApproval.Alpha(0.10)),
					s.BorderColor(spec.Tokens.StatusApproval.Alpha(0.40)),
					transitionInlineBanner().attr(),
				).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(Space2)).Children(func() {
						ui.Icon(iconTriangleAlert).Style(
							s.Width(15), s.Height(15), s.NoShrink(true),
							s.TextColor(spec.Tokens.StatusApproval),
						)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
							ui.Text(curMsgs.SettingsHarnessesBusySingleTitle(busyName, confirmCopy.activeSessions)).
								Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
							ui.Text(curMsgs.SettingsHarnessesBusyConfirmDesc()).
								Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					})
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(SpaceTight)).Children(func() {
						ui.Button(curMsgs.SettingsHarnessesDismissBtn()).Key("btn-harnesses-busy-dismiss").
							KeepFocus().
							Style(s.FontSize(12), s.Padding(4, 10)).
							OnClick(func() {
								app.harnessesBusyConfirm = nil
								app.notifySettings()
							})
						ui.PrimaryButton(curMsgs.SettingsHarnessesUpgradeAnywayBtn()).Key("btn-harnesses-busy-force").
							KeepFocus().
							Style(s.FontSize(12), s.Padding(4, 10)).
							OnClick(func() {
								app.harnessesBusyConfirm = nil
								targetHost := confirmCopy.hostID
								if targetHost == "" {
									targetHost = app.ensureHarnessesSelectedHost()
								}
								app.upgradeHarnessAsync(targetHost, confirmCopy.targetHarness, true)
							})
					})
				})
		})
	})

	// 4. Inline Page Error Banner
	ui.Show(func() bool {
		app.settingsRev.Get()
		return strings.TrimSpace(app.harnessesErr) != ""
	}, func() {
		ui.Row().Key("harnesses-page-error").
			Role(ui.RoleAlert).
			Style(
				s.Width(s.Fill),
				s.Padding(Space2, Space3),
				s.Gap(Space2),
				s.Align(s.Center),
				s.Radius(RadiusLG),
				s.BorderWidth(1),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					spec := app.currentTheme()
					return s.Of(
						s.Background(spec.Tokens.StatusFailed.Alpha(0.10)),
						s.BorderColor(spec.Tokens.StatusFailed.Alpha(0.38)),
					)
				}),
				transitionInlineBanner().attr(),
			).
			Children(func() {
				ui.Icon(iconTriangleAlert).Style(
					s.Width(14), s.Height(14), s.NoShrink(true),
					s.TextColor(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.StatusFailed
					}),
				)
				ui.Text(func() string {
					app.settingsRev.Get()
					return app.harnessesErr
				}).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
				ui.ButtonBase().Key("btn-harnesses-err-dismiss").
					Role(ui.RoleButton).
					Label(m.SettingsHarnessesDismissBtn()).
					KeepFocus().
					Style(s.Padding(2), s.Radius(RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
					OnClick(func() {
						app.harnessesErr = ""
						app.notifySettings()
					}).
					Children(func() {
						ui.Icon(iconX).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
					})
			})
	})

	// 5. Grouped Card Listing All Structured Harnesses (canonical + host-reported)
	renderSettingsSection("harnesses-list", m.SettingsHarnessesSecInstalled(), m.SettingsHarnessesSecInstalledHint(), func() {
		renderSettingsGroup("harnesses-list", func() {
			ui.Dynamic(func() {
				app.settingsRev.Get()
				app.shellRev.Get()
				app.themeRev.Get()
				app.overlayRev.Get()

				spec := app.currentTheme()
				curMsgs := app.msgs()
				hid := app.resolveHarnessesHostID(app.harnessesSelectedHostID)
				locked := app.isHarnessesHostLocked(hid)
				rows := app.harnessManageRowsForHost(hid)

				if app.pool != nil && locked {
					ui.Row().Key("harnesses-offline-hint").
						Style(s.Width(s.Fill), s.Padding(SpaceSnug, Space4), s.Align(s.Center), s.Gap(Space2), s.Background(spec.Tokens.TrayBg)).
						Children(func() {
							ui.Text(curMsgs.SettingsHarnessesOfflineHint()).
								Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
					renderSettingsRule()
				}

				for idx, row := range rows {
					row := row
					if idx > 0 {
						renderSettingsRule()
					}
					app.renderHarnessManageRow(c, spec, curMsgs, hid, row, locked)
				}
			})
		})
	})
}

func (app *App) renderHarnessManageRow(
	c *ui.Context,
	spec ThemeSpec,
	m locales.Messages,
	hostID string,
	row harnessManageRow,
	hostLocked bool,
) {
	kind := row.Kind
	kindKey := string(kind)
	up := row.Upgrade
	isActive := protocol.IsHarnessUpgradeActive(up.Phase) || row.PendingOp == "check" || row.PendingOp == "upgrade"
	hasLogOrErr := strings.TrimSpace(up.OutputTail) != "" || strings.TrimSpace(up.ErrorMessage) != ""
	logOpen := app.isHarnessLogOpen(hostID, row)
	pillText, pillFg, pillBg := harnessStatusPillStyle(spec, m, row)
	metaLine := harnessMetaSummaryLine(m, row)

	ui.Column().Key("settings-harness-row-"+kindKey).
		Style(s.Width(s.Fill), s.Padding(Space3, Space4), s.Gap(Space2)).
		Children(func() {
			// Primary Row: Brand Badge + Name/Status/Meta + Per-Harness Action Buttons
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space3), s.Wrap(true)).Children(func() {
				// Brand Logo Tile
				ui.Box().Key("harness-brand-"+kindKey).
					AccessHidden(true).
					Style(
						s.Width(30),
						s.Height(30),
						s.NoShrink(true),
						s.Radius(RadiusMD),
						s.BorderWidth(1),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Background(spec.Tokens.TrayBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.TextColor(s.Palette.Text),
					).
					Children(func() {
						renderHarnessBrandBadge(harnessInfoBrand(row.Info), row.Info.DisplayName, kind, 16)
					})

				// Name + Status Pill + Meta Summary
				ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(SpaceHair)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
						ui.Text(row.Info.DisplayName).
							Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
						ui.Text(pillText).Key("harness-status-pill-"+kindKey).
							Style(
								s.FontSize(11),
								s.FontWeight(s.Semibold),
								s.SingleLine(true),
								s.TextColor(pillFg),
								s.Background(pillBg),
								s.Padding(2, 8),
								s.Radius(RadiusPill),
							)
					})
					if metaLine != "" {
						ui.Text(metaLine).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					}
				})

				// Action Buttons
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).Children(func() {
					if isActive {
						ui.Button(m.SettingsHarnessCancelBtn()).Key("btn-harness-cancel-"+kindKey).
							Disabled(hostLocked || row.PendingOp == "cancel").
							KeepFocus().
							Style(s.FontSize(12), s.Padding(4, 10)).
							OnClick(func() {
								app.cancelHarnessUpgradeAsync(hostID, kind)
							})
					} else if row.Info.Available {
						if up.SupportsCheck {
							ui.Button(m.SettingsHarnessCheckBtn()).Key("btn-harness-check-"+kindKey).
								Disabled(hostLocked).
								KeepFocus().
								Style(s.FontSize(12), s.Padding(4, 10)).
								OnClick(func() {
									app.checkHarnessUpdatesAsync(hostID, kind, true)
								})
						}

						canUpgrade := !hostLocked && up.SupportsUpgrade
						if up.CheckStatus == protocol.HarnessUpdateCheckAvailable && up.SupportsUpgrade {
							ui.PrimaryButton(m.SettingsHarnessUpgradeBtn()).Key("btn-harness-upgrade-"+kindKey).
								Disabled(!canUpgrade).
								KeepFocus().
								Style(s.FontSize(12), s.Padding(4, 10)).
								OnClick(func() {
									app.upgradeHarnessAsync(hostID, kind, false)
								})
						} else {
							ui.Button(m.SettingsHarnessUpgradeBtn()).Key("btn-harness-upgrade-"+kindKey).
								Disabled(!canUpgrade).
								KeepFocus().
								Style(s.FontSize(12), s.Padding(4, 10)).
								OnClick(func() {
									app.upgradeHarnessAsync(hostID, kind, false)
								})
						}
					}

					if hasLogOrErr {
						logBtnLabel := m.SettingsHarnessLogShowBtn()
						if logOpen {
							logBtnLabel = m.SettingsHarnessLogHideBtn()
						}
						ui.Button(logBtnLabel).Key("btn-harness-log-"+kindKey).
							KeepFocus().
							Style(s.FontSize(12), s.Padding(4, 10)).
							OnClick(func() {
								app.toggleHarnessLogOpen(hostID, row)
							})
					}
				})
			})

			// Technical details: Binary path & Command preview (method)
			binPath := strings.TrimSpace(row.Info.BinaryPath)
			cmdPreview := strings.TrimSpace(up.CommandPreview)
			method := strings.TrimSpace(up.Method)
			if binPath != "" || cmdPreview != "" {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 42), s.Gap(SpaceHair)).Children(func() {
					if binPath != "" {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
							ui.Text(m.SettingsHarnessBinaryLabel()).
								Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							ui.Text(binPath).
								Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
								TruncateMiddle().
								Tooltip(binPath)
						})
					}
					if cmdPreview != "" {
						cmdLabel := m.SettingsHarnessCommandLabel()
						if method != "" {
							cmdLabel = fmt.Sprintf("%s (%s)", cmdLabel, method)
						}
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
							ui.Text(cmdLabel).
								Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							ui.Text(cmdPreview).
								Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).
								TruncateMiddle().
								Tooltip(cmdPreview)
						})
					}
				})
			}

			// Expandable Monospace Output Log Tray
			if logOpen && hasLogOrErr {
				fullLog := strings.TrimSpace(protocol.StripANSIEscapes(up.OutputTail))
				errMsg := strings.TrimSpace(up.ErrorMessage)
				copyPayload := fullLog
				if errMsg != "" {
					if copyPayload != "" {
						copyPayload = errMsg + "\n\n" + copyPayload
					} else {
						copyPayload = errMsg
					}
				}
				displayLog := boundHarnessLogForDisplay(up.OutputTail)
				copyTarget := "harness-log-" + kindKey

				ui.Column().Key("harness-log-tray-"+kindKey).
					Style(
						s.Width(s.Fill),
						s.Padding(Space2, SpaceSnug),
						s.Gap(SpaceTight),
						s.Radius(RadiusLG),
						s.BorderWidth(1),
						s.Background(spec.Tokens.TrayBg),
						s.BorderColor(spec.Tokens.HairlineBorder),
					).
					Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(Space2)).Children(func() {
							ui.Text(m.SettingsHarnessLogTitle()).
								Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
							copyLabel := m.SettingsHarnessCopyLogBtn()
							if app.pairCopyTarget == copyTarget && c.Now().Before(app.pairCopyUntil) {
								copyLabel = m.CopiedFeedback()
							}
							ui.Button(copyLabel).Key("btn-harness-copy-log-"+kindKey).
								KeepFocus().
								Style(s.FontSize(11), s.Padding(2, 8)).
								OnClick(func() {
									app.writeClipboardText(copyPayload)
									app.markCopiedFeedback(copyTarget)
								})
						})
						if errMsg != "" {
							ui.Text(errMsg).Key("harness-log-err-"+kindKey).
								Role(ui.RoleAlert).
								Style(s.FontSize(11.5), s.TextColor(spec.Tokens.StatusFailed))
						}
						if displayLog != "" {
							ui.Text(displayLog).Key("harness-log-output-"+kindKey).
								Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Text))
						}
						app.renderExpandedCardCollapseFooter("btn-harness-log-collapse-"+kindKey, true, func() {
							app.toggleHarnessLogOpen(hostID, row)
						})
					})
			}
		})
}
