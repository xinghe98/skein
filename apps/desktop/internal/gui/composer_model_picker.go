package gui

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type modelCatalogEntry struct {
	Harness      protocol.HarnessKind
	HarnessLabel string
	Available    bool
	Model        protocol.ModelInfo
}

func harnessMarkAndShortName(kind protocol.HarnessKind) (mark, shortName string) {
	switch kind {
	case protocol.HarnessCodex:
		return "◈", "Codex"
	case protocol.HarnessOMP:
		return "◆", "OMP"
	case protocol.HarnessOpenCode:
		return "◎", "OpenCode"
	case protocol.HarnessAntigravity:
		return "✦", "Antigravity"
	default:
		if kind != "" {
			return "●", string(kind)
		}
		return "◈", "Codex"
	}
}

func (app *App) harnessCatalogForHost(hostID string) []protocol.HarnessInfo {
	hs, hasHost := app.hostStateForID(hostID)
	// Pure offline smoke mode (no pool attached and no host records): use demo fixtures.
	if app.pool == nil && !hasHost && len(app.hosts) == 0 {
		return seedOfflineSmokeHarnesses()
	}

	byKind := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(structuredHarnesses))
	if hasHost && len(hs.Harnesses) > 0 {
		for _, hi := range hs.Harnesses {
			if isStructuredHarness(hi.Kind) {
				byKind[hi.Kind] = hi
			}
		}
	}

	out := make([]protocol.HarnessInfo, 0, len(structuredHarnesses))
	for _, hk := range structuredHarnesses {
		_, shortName := harnessMarkAndShortName(hk)
		if hi, ok := byKind[hk]; ok {
			if strings.TrimSpace(hi.DisplayName) == "" {
				hi.DisplayName = shortName
			}
			out = append(out, hi)
			continue
		}
		out = append(out, protocol.HarnessInfo{
			Kind:        hk,
			DisplayName: shortName,
			Available:   false,
		})
	}
	return out
}

func (app *App) refreshHostModelsAsync(hostID string, harness protocol.HarnessKind, force bool) {
	if app.pool == nil {
		return
	}
	if !app.hasLivePoolHost(hostID) {
		if force {
			errMsg := app.msgs().RemoteHostDisconnectedErr()
			if app.modelPickerOpen {
				app.harnessSwitcherErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
		}
		return
	}
	if app.refreshModelsInFlight {
		return
	}
	resolvedHostID := app.resolvePoolHostID(hostID)
	m := app.msgs()
	if force {
		app.harnessSwitcherErr = ""
	}
	app.refreshModelsInFlight = true
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 35*time.Second)
		defer cancel()
		_, err := app.pool.RefreshHarnessModels(ctx, resolvedHostID, harness, force)
		app.poolMu.Lock()
		app.pendingRefreshModelsDone = true
		if err != nil && force {
			app.pendingHarnessErr = localizeRPCErrorWith(m, err)
		}
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) resolveNewThreadModel(hostID string, harness protocol.HarnessKind) string {
	catalog := app.harnessCatalogForHost(hostID)
	if app.defaultModel != "" && (app.defaultHarness == "" || protocol.HarnessKind(app.defaultHarness) == harness) {
		for _, hi := range catalog {
			if hi.Kind != harness {
				continue
			}
			for _, mod := range hi.Models {
				if mod.ID == app.defaultModel {
					return mod.ID
				}
			}
		}
	}
	for _, hi := range catalog {
		if hi.Kind != harness {
			continue
		}
		for _, mod := range hi.Models {
			if mod.Default && mod.ID != "" {
				return mod.ID
			}
		}
		if len(hi.Models) > 0 && hi.Models[0].ID != "" {
			return hi.Models[0].ID
		}
	}
	return ""
}

func (app *App) isModelInHarnessCatalog(hostID string, harness protocol.HarnessKind, modelID string) bool {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return false
	}
	for _, hi := range app.harnessCatalogForHost(hostID) {
		if hi.Kind != harness {
			continue
		}
		for _, mod := range hi.Models {
			if mod.ID == trimmed {
				return true
			}
		}
	}
	return false
}

func (app *App) resolveActiveModelInfo(th *threadItem) (protocol.HarnessInfo, protocol.ModelInfo) {
	var hostID string
	var harness protocol.HarnessKind
	var target string
	if th != nil {
		hostID = th.HostID
		harness = th.Harness
		target = strings.TrimSpace(th.ModelLabel)
	} else {
		if app.activeProject() == nil {
			return protocol.HarnessInfo{}, protocol.ModelInfo{}
		}
		hostID = app.effectiveComposerHostID()
		harness = app.effectiveComposerHarness()
		target = strings.TrimSpace(app.draftModel)
		if target != "" && !app.isModelInHarnessCatalog(hostID, harness, target) {
			target = ""
		}
		if target == "" {
			target = app.resolveNewThreadModel(hostID, harness)
		}
	}
	catalog := app.harnessCatalogForHost(hostID)
	var activeHI protocol.HarnessInfo
	foundHI := false
	for _, hi := range catalog {
		if hi.Kind == harness {
			activeHI = hi
			foundHI = true
			break
		}
	}
	if !foundHI {
		_, shortName := harnessMarkAndShortName(harness)
		activeHI = protocol.HarnessInfo{
			Kind:        harness,
			DisplayName: shortName,
			Available:   app.pool == nil,
		}
	}

	for _, mod := range activeHI.Models {
		if target != "" && (mod.ID == target || strings.EqualFold(mod.DisplayName, target)) {
			return activeHI, mod
		}
	}
	if target != "" && !strings.EqualFold(target, string(harness)) {
		// Preserve unknown/custom model ID reported by a daemon or test while keeping default efforts if any.
		return activeHI, protocol.ModelInfo{
			ID:          target,
			DisplayName: target,
		}
	}
	for _, mod := range activeHI.Models {
		if mod.Default {
			return activeHI, mod
		}
	}
	if len(activeHI.Models) > 0 {
		return activeHI, activeHI.Models[0]
	}
	return activeHI, protocol.ModelInfo{ID: string(harness), DisplayName: activeHI.DisplayName}
}

func (app *App) resolveEffectiveEffortFor(th *threadItem, mod protocol.ModelInfo) string {
	if len(mod.Efforts) == 0 {
		return ""
	}
	candidates := []string{}
	if th != nil && strings.TrimSpace(th.ReasoningEffort) != "" {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(th.ReasoningEffort)))
	} else if th == nil {
		if strings.TrimSpace(app.draftEffort) != "" {
			candidates = append(candidates, strings.ToLower(strings.TrimSpace(app.draftEffort)))
		}
		if strings.TrimSpace(app.defaultEffort) != "" {
			candidates = append(candidates, strings.ToLower(strings.TrimSpace(app.defaultEffort)))
		}
	}
	if strings.TrimSpace(mod.ReasoningEffort) != "" {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(mod.ReasoningEffort)))
	}
	for _, cand := range candidates {
		for _, ef := range mod.Efforts {
			if strings.EqualFold(ef, cand) {
				return ef
			}
		}
	}
	return mod.Efforts[len(mod.Efforts)/2]
}

func resolveEffectiveEffort(th *threadItem, mod protocol.ModelInfo) string {
	if len(mod.Efforts) == 0 {
		return ""
	}
	candidates := []string{}
	if th != nil && strings.TrimSpace(th.ReasoningEffort) != "" {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(th.ReasoningEffort)))
	}
	if strings.TrimSpace(mod.ReasoningEffort) != "" {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(mod.ReasoningEffort)))
	}
	for _, cand := range candidates {
		for _, ef := range mod.Efforts {
			if strings.EqualFold(ef, cand) {
				return ef
			}
		}
	}
	return mod.Efforts[len(mod.Efforts)/2]
}

func (app *App) effortDisplayName(level string) string {
	m := app.msgs()
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "none":
		return m.EffortNone()
	case "off":
		return m.EffortOff()
	case "minimal":
		return m.EffortMinimal()
	case "low":
		return m.EffortLow()
	case "medium":
		return m.EffortMedium()
	case "high":
		return m.EffortHigh()
	case "xhigh":
		return m.EffortXHigh()
	case "max":
		return m.EffortMax()
	case "ultra":
		return m.EffortUltra()
	default:
		return strings.TrimSpace(level)
	}
}

func effortLevelColor(spec ThemeSpec, level string) ui.Color {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "none", "off", "minimal", "low":
		return spec.Tokens.EffortLow
	case "medium":
		return spec.Tokens.EffortMedium
	case "high":
		return spec.Tokens.EffortHigh
	case "xhigh", "max", "ultra":
		return spec.Tokens.EffortMax
	default:
		return spec.Tokens.EffortMedium
	}
}

func (app *App) openModelPicker(expanded bool) {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			app.showToastError(app.msgs().TooltipSyncingBlocked())
			return
		}
		if app.sessionCreateInFlight {
			app.showToast(app.msgs().ComposerStartingSession(string(app.effectiveComposerHarness())), false)
			return
		}
	} else if reason := app.threadControlBlockedReason(th); reason != "" {
		app.showToastError(reason)
		return
	}
	if app.modelPickerOpen && !expanded {
		app.closeModelPicker()
		return
	}
	app.dismissAllTransientOverlays(true)
	_, mod := app.resolveActiveModelInfo(th)
	app.modelPickerOpen = true
	app.modelPickerExpanded = expanded || len(mod.Efforts) <= 1
	curHarness := app.effectiveComposerHarness()
	if th != nil && th.Harness != "" {
		curHarness = th.Harness
	}
	app.modelPickerTab = string(curHarness)
	if app.modelPickerTab == "" {
		app.modelPickerTab = string(protocol.HarnessCodex)
	}
	app.modelPickerQuery = ""
	app.modelPickerSearchWasFocused = false
	app.harnessSwitcherErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
}

func (app *App) closeModelPicker() {
	if !app.modelPickerOpen || app.harnessSwitchInFlight {
		return
	}
	app.modelPickerOpen = false
	app.modelPickerExpanded = false
	app.modelPickerQuery = ""
	app.modelPickerSearchWasFocused = false
	app.harnessSwitcherErr = ""
	app.returnFocusFromComposerPopover()
}

func (app *App) selectActiveThreadModel(targetHarness protocol.HarnessKind, modelID, effort string) {
	if app.harnessSwitchInFlight || app.sessionCreateInFlight || !isStructuredHarness(targetHarness) {
		return
	}
	modelID = strings.TrimSpace(modelID)
	effort = strings.ToLower(strings.TrimSpace(effort))
	th := app.activeThread()
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			reason := app.msgs().TooltipSyncingBlocked()
			if app.modelPickerOpen {
				app.harnessSwitcherErr = reason
			} else {
				app.showToastError(reason)
			}
			return
		}
		curHarness := app.effectiveComposerHarness()
		if targetHarness != curHarness {
			app.switchActiveThreadHarnessWithModel(targetHarness, modelID, effort)
			return
		}
		hostID := app.effectiveComposerHostID()
		if selectable, _, _ := app.harnessOptionStatus(hostID, targetHarness); !selectable {
			reason := app.msgs().ErrHarnessUnavailable(string(targetHarness))
			if app.modelPickerOpen {
				app.harnessSwitcherErr = reason
			} else {
				app.showToastError(reason)
			}
			return
		}
		if modelID != "" {
			app.draftModel = modelID
		}
		if effort != "" {
			app.draftEffort = effort
		} else {
			_, mod := app.resolveActiveModelInfo(nil)
			app.draftEffort = app.resolveEffectiveEffortFor(nil, mod)
		}
		app.setDefaultModelPreference(targetHarness, app.draftModel, app.draftEffort)
		displayLabel := app.draftModel
		for _, hi := range app.harnessCatalogForHost(hostID) {
			if hi.Kind != targetHarness {
				continue
			}
			for _, mod := range hi.Models {
				if mod.ID == app.draftModel && strings.TrimSpace(mod.DisplayName) != "" {
					displayLabel = mod.DisplayName
					break
				}
			}
		}
		app.closeModelPicker()
		if displayLabel != "" {
			app.showToast(app.msgs().ToastModelSwitched(displayLabel), false)
		}
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.modelPickerOpen {
			app.harnessSwitcherErr = reason
		} else {
			app.showToastError(reason)
		}
		return
	}

	if targetHarness != th.Harness {
		app.switchActiveThreadHarnessWithModel(targetHarness, modelID, effort)
		return
	}

	if modelID == th.ModelLabel && (effort == "" || strings.EqualFold(effort, th.ReasoningEffort)) {
		app.closeModelPicker()
		return
	}

	if !th.Capabilities.SupportsModelSwitch {
		errMsg := app.msgs().TooltipUnsupportedModelSwitch()
		if app.modelPickerOpen {
			app.harnessSwitcherErr = errMsg
		} else {
			app.showToastError(errMsg)
		}
		return
	}

	m := app.msgs()
	app.setDefaultModelPreference(targetHarness, modelID, effort)
	displayLabel := modelID
	for _, hi := range app.harnessCatalogForHost(th.HostID) {
		if hi.Kind != targetHarness {
			continue
		}
		for _, mod := range hi.Models {
			if mod.ID == modelID && strings.TrimSpace(mod.DisplayName) != "" {
				displayLabel = mod.DisplayName
				break
			}
		}
	}

	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			errMsg := m.RemoteHostDisconnectedErr()
			if app.modelPickerOpen {
				app.harnessSwitcherErr = errMsg
			} else {
				app.showToastError(errMsg)
			}
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		successMsg := m.ToastModelSwitched(displayLabel)
		app.harnessSwitcherErr = ""
		app.harnessSwitchInFlight = true
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
			defer cancel()
			err := app.pool.SetSessionModelWithEffort(ctx, hostID, sessID, modelID, effort)
			app.poolMu.Lock()
			app.pendingHarnessDone = true
			if err != nil {
				app.pendingHarnessErr = localizeRPCErrorWith(m, err)
			} else {
				app.pendingHarnessSucceeded = true
				app.pendingHarnessErr = ""
				app.pendingToasts = append(app.pendingToasts, pendingToastItem{
					Text:    successMsg,
					IsError: false,
				})
			}
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
		return
	}

	th.ModelLabel = modelID
	if effort != "" {
		th.ReasoningEffort = effort
	}
	app.closeModelPicker()
	app.showToast(m.ToastModelSwitched(displayLabel), false)
}

func (app *App) setActiveThreadEffort(th *threadItem, effort string) {
	if app.harnessSwitchInFlight || app.sessionCreateInFlight {
		return
	}
	effort = strings.ToLower(strings.TrimSpace(effort))
	if effort == "" {
		return
	}
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			reason := app.msgs().TooltipSyncingBlocked()
			if app.modelPickerOpen {
				app.harnessSwitcherErr = reason
			} else {
				app.showToastError(reason)
			}
			return
		}
		if strings.EqualFold(app.draftEffort, effort) {
			return
		}
		app.draftEffort = effort
		app.setDefaultEffortPreference(effort)
		return
	}
	if strings.EqualFold(th.ReasoningEffort, effort) {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		if app.modelPickerOpen {
			app.harnessSwitcherErr = reason
		} else {
			app.showToastError(reason)
		}
		return
	}

	app.setDefaultEffortPreference(effort)
	th.ReasoningEffort = effort
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.harnessSwitcherErr = app.msgs().RemoteHostDisconnectedErr()
			return
		}
		hostID := app.resolvePoolHostID(th.HostID)
		sessID := th.ID
		modelID := th.ModelLabel
		m := app.msgs()
		app.bgWG.Add(1)
		go func() {
			defer app.bgWG.Done()
			ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
			defer cancel()
			if err := app.pool.SetSessionModelWithEffort(ctx, hostID, sessID, modelID, effort); err != nil {
				app.enqueueActionErrorWith(m, err)
			}
			app.poolDirty.Store(true)
			app.invalidateUI()
		}()
	}
}

func matchesModelQuery(mod protocol.ModelInfo, query string) (matched bool, wordStart bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true, true
	}
	fields := []string{
		strings.ToLower(mod.DisplayName),
		strings.ToLower(mod.ID),
		strings.ToLower(mod.Provider),
		strings.ToLower(strings.TrimSpace(mod.DisplayName + " " + mod.Provider)),
	}
	for _, f := range fields {
		if f == "" {
			continue
		}
		idx := strings.Index(f, q)
		if idx < 0 {
			continue
		}
		if idx == 0 {
			return true, true
		}
		prev := f[idx-1]
		if prev == ' ' || prev == '-' || prev == '_' || prev == '/' || prev == '.' {
			return true, true
		}
		matched = true
	}
	return matched, false
}

func (app *App) filteredModelsForPickerTab(th *threadItem, catalog []protocol.HarnessInfo, tab, query string) (entries []modelCatalogEntry, tabInfo protocol.HarnessInfo, tabAvailable bool, tabLabel string) {
	m := app.msgs()
	if tab == "starred" {
		tabAvailable = true
		tabLabel = m.ModelPickerStarred()
		var startHits, subHits []modelCatalogEntry
		for _, hi := range catalog {
			_, shortName := harnessMarkAndShortName(hi.Kind)
			for _, mod := range hi.Models {
				if !app.isModelStarred(hi.Kind, mod.ID) {
					continue
				}
				ok, ws := matchesModelQuery(mod, query)
				if !ok {
					continue
				}
				entry := modelCatalogEntry{
					Harness:      hi.Kind,
					HarnessLabel: shortName,
					Available:    hi.Available,
					Model:        mod,
				}
				if ws {
					startHits = append(startHits, entry)
				} else {
					subHits = append(subHits, entry)
				}
			}
		}
		return append(startHits, subHits...), protocol.HarnessInfo{Available: true, CatalogStatus: "ready"}, tabAvailable, tabLabel
	}

	targetKind := protocol.HarnessKind(tab)
	for _, hi := range catalog {
		if hi.Kind != targetKind {
			continue
		}
		_, shortName := harnessMarkAndShortName(hi.Kind)
		tabLabel = shortName
		tabAvailable = hi.Available
		var startHits, subHits []modelCatalogEntry
		for _, mod := range hi.Models {
			ok, ws := matchesModelQuery(mod, query)
			if !ok {
				continue
			}
			entry := modelCatalogEntry{
				Harness:      hi.Kind,
				HarnessLabel: shortName,
				Available:    hi.Available,
				Model:        mod,
			}
			if ws {
				startHits = append(startHits, entry)
			} else {
				subHits = append(subHits, entry)
			}
		}
		return append(startHits, subHits...), hi, tabAvailable, tabLabel
	}
	return nil, protocol.HarnessInfo{Kind: targetKind}, false, tab
}

func (app *App) renderModelPickerChipAndPopover(c *ui.Context, spec ThemeSpec, th *threadItem, compact, ultraCompact bool) {
	if th == nil && app.activeProject() == nil {
		return
	}
	t := c.Theme()
	m := app.msgs()
	syncing := app.isActiveHostSyncing()
	running := app.isThreadRunning(th)
	starting := app.sessionCreateInFlight
	disabled := running || syncing || app.harnessSwitchInFlight || starting

	_, activeModel := app.resolveActiveModelInfo(th)
	curHarness := app.effectiveComposerHarness()
	if th != nil && th.Harness != "" {
		curHarness = th.Harness
	}
	_, harnessShort := harnessMarkAndShortName(curHarness)
	displayName := strings.TrimSpace(activeModel.DisplayName)
	if displayName == "" && th != nil {
		displayName = strings.TrimSpace(th.ModelLabel)
	}
	if displayName == "" {
		displayName = harnessShort
	} else if displayName == strings.TrimSpace(activeModel.ID) {
		// Unknown/custom model reported only by ID: present it gracefully.
		displayName = prettyModelName(displayName)
	}
	efforts := activeModel.Efforts
	activeEffort := app.resolveEffectiveEffortFor(th, activeModel)
	effortText := ""
	if activeEffort != "" {
		effortText = app.effortDisplayName(activeEffort)
	}

	accLabel := harnessShort + " · " + displayName
	if effortText != "" {
		accLabel += " · " + effortText
	}
	actionHint := m.ComposerSwitchHarnessTooltip()
	if th == nil {
		actionHint = m.ComposerChooseHarnessTooltip()
	}
	tip := m.ModelPickerLabel() + ": " + accLabel + " — " + actionHint
	if syncing {
		tip = m.TooltipSyncingBlocked()
	} else if running {
		tip = m.ErrSessionBusy()
	} else if app.harnessSwitchInFlight {
		tip = m.HarnessSwitchingStatus()
	} else if starting {
		tip = m.ComposerStartingSession(string(curHarness))
	}

	maxNameW := float32(160)
	padH := Space2
	if ultraCompact {
		maxNameW = 104
		padH = SpaceTight
	} else if compact {
		maxNameW = 128
		padH = SpaceTight
	}

	trigger := ui.ButtonBase(c.Key("composer-model-chip")).
		Role(ui.RoleButton).
		Label(accLabel).
		Tooltip(tip).
		KeepFocus().
		Disabled(disabled).
		Height(26).
		Padding(0, padH).
		Gap(Space1).
		Radius(RadiusLG).
		AlignItems(ui.Center).
		Transition(transitionInteractiveColors())
	if !disabled {
		trigger.Cursor(ui.CursorPointer)
	}
	if app.modelPickerOpen || (trigger.Hovered() && !disabled) {
		trigger.Background(t.SurfaceHover)
	}

	textCol := t.TextMuted
	if !disabled && (app.modelPickerOpen || trigger.Hovered()) {
		textCol = t.Text
	}

	chipBrand := protocol.ResolveModelBrand(activeModel.ID, activeModel.DisplayName, activeModel.Provider, curHarness)
	trigger.Children(func() {
		logo := renderBrandLogo(c, chipBrand, 14)
		if disabled {
			logo.Opacity(0.45)
		}
		ui.Text(c, displayName).
			FontSize(12).
			SingleLine().
			TruncateMiddle().
			MaxWidth(maxNameW).
			TextColor(textCol)
		if effortText != "" && !compact {
			ui.Text(c, effortText).
				FontSize(11).
				SingleLine().
				Shrink(0).
				TextColor(t.TextMuted)
		}
		ui.Text(c, "▾").FontSize(10).SingleLine().Shrink(0).TextColor(t.TextMuted)
	})

	if trigger.Clicked() && !disabled {
		app.openModelPicker(false)
	}

	if !app.modelPickerOpen {
		return
	}

	collapsedByEsc := false
	pop := ui.PopoverBase(c, trigger, &app.modelPickerOpen, func(panel ui.Element) {
		panel.Key("composer-model-popover").
			AttachTo(trigger, ui.AnchorTopEnd, ui.AnchorBottomEnd).
			Margin(0, 0, SpaceTight, 0).
			AttachEdgeMargin(Space2).
			Background(spec.Tokens.PopoverBg).
			Border(1, spec.Tokens.HairlineBorder).
			Radius(RadiusXL).
			Shadow(0, 10, 28, 0, spec.Tokens.ModalShadow)

		if !app.modelPickerExpanded && len(efforts) > 1 {
			app.renderModelPickerStage1(c, spec, th, activeModel, efforts, activeEffort)
		} else {
			if len(efforts) > 1 && app.harnessSwitcherErr == "" && !app.harnessSwitchInFlight && panel.OverlayShortcut(0, ui.KeyEscape) {
				app.modelPickerExpanded = false
				app.modelPickerQuery = ""
				app.modelPickerSearchWasFocused = false
				collapsedByEsc = true
				app.renderModelPickerStage1(c, spec, th, activeModel, efforts, activeEffort)
				return
			}
			collapsedByEsc = app.renderModelPickerStage2(c, spec, th, activeModel, efforts, activeEffort)
		}
	})

	if pop.Valid() {
		pop.Transition(transitionPopover())
	}
	if pop.Dismissed() {
		if app.harnessSwitchInFlight {
			app.modelPickerOpen = true
		} else if collapsedByEsc {
			app.modelPickerOpen = true
		} else {
			app.modelPickerExpanded = false
			app.modelPickerQuery = ""
			app.modelPickerSearchWasFocused = false
			app.harnessSwitcherErr = ""
			app.returnFocusFromComposerPopover()
		}
	}
}

func modelPickerPopoverWidth(c *ui.Context, desired, minW float32) float32 {
	winW, _ := c.Size()
	if winW <= 0 {
		return desired
	}
	return min(desired, max(minW, winW-2*Space3))
}

func (app *App) renderModelPickerStage1(c *ui.Context, spec ThemeSpec, th *threadItem, activeModel protocol.ModelInfo, efforts []string, activeEffort string) {
	t := c.Theme()
	m := app.msgs()
	busy := app.harnessSwitchInFlight || app.sessionCreateInFlight
	popoverW := modelPickerPopoverWidth(c, 320, 240)
	itemRadius := NestedRadius(RadiusXL, SpaceTight)
	curHarness := app.effectiveComposerHarness()
	if th != nil && th.Harness != "" {
		curHarness = th.Harness
	}
	_, harnessShort := harnessMarkAndShortName(curHarness)

	ui.Column(c.Key("model-picker-stage1")).
		Width(popoverW).
		Padding(Space2).
		Gap(Space1).
		Children(func() {
			// Current model trigger row -> expands to Stage 2
			curRow := ui.Row(c.Key("model-picker-current-row")).
				Role(ui.RoleButton).
				Label(activeModel.DisplayName).
				Disabled(busy).
				Focusable().
				FillWidth().
				Padding(SpaceTight, Space2).
				Gap(Space2).
				Radius(itemRadius).
				AlignItems(ui.Center).
				Transition(transitionInteractiveColors())
			if !busy {
				curRow.Cursor(ui.CursorPointer)
				if curRow.Hovered() {
					curRow.Background(t.SurfaceHover)
				}
			}
			if curRow.Clicked() && !busy {
				app.modelPickerExpanded = true
				app.modelPickerTab = string(curHarness)
				app.modelPickerQuery = ""
			}
			curRow.Children(func() {
				renderBrandLogo(c, protocol.ResolveModelBrand(activeModel.ID, activeModel.DisplayName, activeModel.Provider, curHarness), 16)
				ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
					ui.Text(c, activeModel.DisplayName).FontSize(13).Bold().SingleLine().TruncateMiddle().TextColor(t.Text)
					sub := harnessShort
					if strings.TrimSpace(activeModel.Provider) != "" {
						sub = harnessShort + " · " + activeModel.Provider
					}
					ui.Text(c, sub).FontSize(11).SingleLine().TruncateMiddle().TextColor(t.TextMuted)
				})
				ui.Text(c, "▾").FontSize(11).Shrink(0).TextColor(t.TextMuted)
			})

			ui.Box(c).FillWidth().Height(1).Margin(SpaceHair, 0).Background(spec.Tokens.HairlineBorder)

			app.renderEffortSlider(c, spec, th, modelPickerDisplayName(activeModel), efforts, activeEffort, busy, popoverW-2*Space2)

			if busy {
				ui.Row(c.Key("model-picker-status")).
					Role(ui.RoleStatus).
					FillWidth().
					Padding(SpaceTight, Space2).
					Background(t.Accent.Alpha(0.14)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, m.HarnessSwitchingStatus()).FontSize(11).Bold().TextColor(t.Accent)
					})
			}
			if app.harnessSwitcherErr != "" {
				app.renderModelPickerErrorCard(c, spec, itemRadius)
			}
		})
}

func (app *App) renderModelPickerStage2(c *ui.Context, spec ThemeSpec, th *threadItem, activeModel protocol.ModelInfo, efforts []string, activeEffort string) (collapsedByEsc bool) {
	t := c.Theme()
	m := app.msgs()
	busy := app.harnessSwitchInFlight || app.sessionCreateInFlight
	popoverW := modelPickerPopoverWidth(c, 396, 280)
	itemRadius := NestedRadius(RadiusXL, SpaceTight)
	hostID := app.effectiveComposerHostID()
	curHarness := app.effectiveComposerHarness()
	curModelLabel := activeModel.ID
	if th != nil {
		hostID = th.HostID
		curHarness = th.Harness
		if th.ModelLabel != "" {
			curModelLabel = th.ModelLabel
		}
	}
	catalog := app.harnessCatalogForHost(hostID)

	if app.modelPickerTab == "" {
		app.modelPickerTab = string(curHarness)
	}
	entries, tabInfo, tabAvailable, tabLabel := app.filteredModelsForPickerTab(th, catalog, app.modelPickerTab, app.modelPickerQuery)

	// Automatically trigger a non-forced live catalog fetch once per host+harness
	// when the user views an available harness whose catalog has not been populated yet.
	if app.pool != nil && app.modelPickerTab != "starred" && tabAvailable &&
		len(tabInfo.Models) == 0 && tabInfo.CatalogStatus == "" && !app.refreshModelsInFlight {
		autoKey := app.resolvePoolHostID(hostID) + ":" + string(tabInfo.Kind)
		if app.autoRefreshCatalogKeys == nil {
			app.autoRefreshCatalogKeys = make(map[string]bool)
		}
		if !app.autoRefreshCatalogKeys[autoKey] {
			app.autoRefreshCatalogKeys[autoKey] = true
			app.refreshHostModelsAsync(hostID, tabInfo.Kind, false)
		}
	}

	var refreshTarget protocol.HarnessKind
	if app.modelPickerTab != "starred" {
		refreshTarget = protocol.HarnessKind(app.modelPickerTab)
	}
	refreshBusy := app.refreshModelsInFlight || tabInfo.CatalogStatus == "loading"
	hasStaleWarning := app.modelPickerTab != "starred" && tabInfo.CatalogStatus == "error" && strings.TrimSpace(tabInfo.CatalogError) != ""
	// Rows are fixed height: 32px single line when every model in the tab comes
	// from one provider (subtitle hidden), 40px when a provider subtitle shows.
	showSubtitle := modelPickerNeedsSubtitle(app.modelPickerTab, entries)
	rowH := popoverListRowH
	if showSubtitle {
		rowH = modelPickerTwoLineRowH
	}
	listCount := len(entries)
	if hasStaleWarning {
		listCount++
	}
	listPadRight := popoverListRightInset(fixedListOverflows(listCount, rowH, popoverListGap, modelPickerListMaxH))

	tabPadH := Space2
	if popoverW < 340 {
		tabPadH = SpaceTight
	}

	ui.Column(c.Key("model-picker-stage2")).
		Width(popoverW).
		Padding(Space2).
		Gap(Space1).
		Children(func() {
			// 1. Horizontal Provider Tab Bar (Starred + Codex / OMP / OpenCode / Antigravity)
			ui.Column(c).FillWidth().Gap(0).Children(func() {
				ui.Row(c.Key("model-picker-tabs")).
					Role(ui.RoleTabList).
					FillWidth().
					Padding(0, SpaceHair, 0, SpaceHair).
					Justify(ui.SpaceBetween).
					Gap(Space1).
					AlignItems(ui.End).
					Children(func() {
						// Starred tab
						starActive := app.modelPickerTab == "starred"
						starTab := ui.Column(c.Key("model-tab-starred")).
							Role(ui.RoleTab).
							Label(m.ModelPickerStarred()).
							Tooltip(m.ModelPickerStarred()).
							Checked(starActive).
							Focusable().
							Shrink(0).
							MinWidth(36).
							AlignItems(ui.Center).
							Padding(Space1, tabPadH, 0, tabPadH).
							Gap(Space1).
							Cursor(ui.CursorPointer).
							Transition(transitionInteractiveColors())
						if starTab.Hovered() && !starActive {
							starTab.Background(t.SurfaceHover).Radius(RadiusSM)
						}
						if starTab.Clicked() {
							app.modelPickerTab = "starred"
							app.modelPickerQuery = ""
						}
						starTab.Children(func() {
							col := t.TextMuted
							if starActive {
								col = t.Accent
							}
							ui.Row(c).Height(22).AlignItems(ui.Center).Children(func() {
								tabStar := iconStar
								if starActive {
									tabStar = iconStarFilled
								}
								ui.Icon(c, tabStar).Size(14, 14).TextColor(col)
							})
							indCol := spec.Transparent
							if starActive {
								indCol = t.Accent
							}
							ui.Box(c).AlignSelf(ui.Stretch).MinWidth(16).Height(2).Radius(RadiusPill).Background(indCol)
						})

						for _, hi := range catalog {
							hi := hi
							tabID := string(hi.Kind)
							_, shortName := harnessMarkAndShortName(hi.Kind)
							isActive := app.modelPickerTab == tabID
							tab := ui.Column(c.Key("model-tab-"+tabID)).
								Role(ui.RoleTab).
								Label(shortName).
								Tooltip(shortName).
								Checked(isActive).
								Focusable().
								Shrink(0).
								MinWidth(36).
								AlignItems(ui.Center).
								Padding(Space1, tabPadH, 0, tabPadH).
								Gap(Space1).
								Cursor(ui.CursorPointer).
								Transition(transitionInteractiveColors())
							if tab.Hovered() && !isActive {
								tab.Background(t.SurfaceHover).Radius(RadiusSM)
							}
							if tab.Clicked() {
								app.modelPickerTab = tabID
								app.modelPickerQuery = ""
							}
							tab.Children(func() {
								ui.Row(c).Height(22).AlignItems(ui.Center).Gap(Space1).Children(func() {
									logo := renderBrandLogo(c, protocol.ResolveHarnessBrand(hi.Kind), 16)
									if !hi.Available && !isActive {
										logo.Opacity(0.42)
									}
									// "In use" dot: the session's current harness. The underline
									// below means "browsing"; both may show at once (signoff 1B).
									if hi.Kind == curHarness {
										ui.Box(c.Key("model-tab-inuse-"+tabID)).
											Label(m.ModelPickerInUseDot()).
											Size(4, 4).
											Shrink(0).
											Radius(RadiusPill).
											Background(t.Accent)
									}
								})
								indCol := spec.Transparent
								if isActive {
									indCol = t.Accent
								}
								ui.Box(c).AlignSelf(ui.Stretch).Height(2).Radius(RadiusPill).Background(indCol)
							})
						}
					})

				ui.Box(c).FillWidth().Height(1).Background(spec.Tokens.HairlineBorder)
			})

			// 2. Live Search Box + Live Catalog Refresh Button
			placeholder := m.ModelPickerSearchAgent(tabLabel)
			if app.modelPickerTab == "starred" {
				placeholder = m.ModelPickerSearchStarred()
			}
			searchBorder := spec.Tokens.HairlineBorder
			if app.modelPickerSearchWasFocused {
				searchBorder = t.Accent.Alpha(0.65)
			}
			// Search field (12px, 28px tall) with the catalog refresh embedded as its
			// trailing icon; its right inset is the shared popoverEdgeInset token.
			ui.Row(c.Key("model-picker-search-box")).
				FillWidth().
				Height(28).
				Padding(0, popoverEdgeInset, 0, popoverEdgeInset).
				Gap(Space1).
				Radius(RadiusMD).
				Border(1, searchBorder).
				AlignItems(ui.Center).
				Transition(transitionInteractiveColors()).
				Children(func() {
					searchInp := ui.TextInputBase(c.Key("model-picker-search"), &app.modelPickerQuery).
						Bind(&app.modelPickerSearchHandle).
						Placeholder(placeholder).
						Label(placeholder).
						FontSize(12).
						Grow(1).
						MinWidth(0).
						ReadOnly(busy).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if busy {
									return true
								}
								if len(efforts) > 1 && app.harnessSwitcherErr == "" {
									app.modelPickerExpanded = false
									app.modelPickerQuery = ""
									collapsedByEsc = true
									return true
								}
								app.closeModelPicker()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								if !busy && len(entries) > 0 && entries[0].Available {
									first := entries[0]
									app.selectActiveThreadModel(first.Harness, first.Model.ID, first.Model.ReasoningEffort)
								}
								return true
							}
							return false
						})
					focused := app.modelPickerSearchHandle.Focused(c)
					if searchInp.PressedInside() || (focused && !app.modelPickerSearchWasFocused) {
						app.vim.SetMode(vim.ModeInsert)
						app.vim.SetContext(vim.CtxOverlay)
					}
					app.modelPickerSearchWasFocused = focused
					if searchInp.Changed() {
						app.harnessSwitcherErr = ""
					}

					if app.pool != nil {
						refreshDisabled := busy || refreshBusy
						refreshLabel := m.ModelPickerRefresh()
						if refreshBusy {
							refreshLabel = m.ModelPickerRefreshing()
						}
						refreshBtn := ui.ButtonBase(c.Key("model-picker-refresh")).
							Role(ui.RoleButton).
							Label(refreshLabel).
							Tooltip(refreshLabel).
							KeepFocus().
							Disabled(refreshDisabled).
							Size(24, 24).
							Radius(RadiusSM).
							Center().
							Shrink(0)
						if !refreshDisabled {
							refreshBtn.Cursor(ui.CursorPointer)
							if refreshBtn.Hovered() {
								refreshBtn.Background(t.SurfaceHover)
							}
						}
						refreshBtn.Children(func() {
							col := t.TextMuted
							if refreshBusy {
								col = t.Accent
							} else if refreshBtn.Hovered() && !refreshDisabled {
								col = t.Text
							}
							spin := ui.Icon(c.Key("model-picker-refresh-icon"), iconRefreshCw).Size(14, 14).TextColor(col)
							if refreshBusy && app.shouldAnimateThinking(c) {
								spin.Rotate(spin.Loop("refresh-spin", time.Second, ui.Linear) * 360)
							}
						})
						if refreshBtn.Clicked() && !refreshDisabled {
							if refreshTarget != "" && app.autoRefreshCatalogKeys != nil {
								delete(app.autoRefreshCatalogKeys, app.resolvePoolHostID(hostID)+":"+string(refreshTarget))
							}
							app.refreshHostModelsAsync(hostID, refreshTarget, true)
						}
					}
				})

			// 3. Scrollable Model List
			ui.Scroll(c.Key("model-picker-scroll")).
				Label(m.ModelPickerLabel()).
				FillWidth().
				MaxHeight(modelPickerListMaxH).
				Clip().
				ScrollbarStyle(popoverScrollbarStyle(t)).
				ScrollbarInsets(Space1, 0, Space1, 0).
				Children(func() {
					ui.Column(c).FillWidth().Padding(0, listPadRight, 0, 0).Gap(popoverListGap).Children(func() {
						if app.modelPickerTab != "starred" && !tabAvailable && tabInfo.CatalogStatus != "auth_required" {
							ui.Column(c).FillWidth().Padding(Space4, Space2).Gap(Space1).AlignItems(ui.Center).Children(func() {
								ui.Text(c, m.HarnessStatusUnavailable()).FontSize(11).Bold().TextColor(t.TextMuted)
								ui.Text(c, m.ModelPickerAgentUnavailable(tabLabel)).FontSize(11).TextColor(t.TextMuted)
							})
							return
						}
						if app.modelPickerTab != "starred" && len(entries) == 0 && strings.TrimSpace(app.modelPickerQuery) == "" {
							switch tabInfo.CatalogStatus {
							case "loading":
								ui.Column(c.Key("model-picker-loading-state")).
									FillWidth().
									Padding(Space4, Space2).
									Gap(Space1).
									AlignItems(ui.Center).
									Children(func() {
										ui.Text(c, m.ModelPickerLoading()).FontSize(11).Bold().TextColor(t.Accent)
										ui.Text(c, m.ModelPickerLoadingHint(tabLabel)).FontSize(11).TextColor(t.TextMuted)
									})
								return
							case "auth_required":
								ui.Column(c.Key("model-picker-auth-state")).
									Role(ui.RoleAlert).
									FillWidth().
									Padding(Space4, Space2).
									Gap(Space1).
									AlignItems(ui.Center).
									Children(func() {
										ui.Text(c, m.ModelPickerAuthRequired()).FontSize(11).Bold().TextColor(spec.BadgeWarning)
										ui.Text(c, m.ModelPickerAuthRequiredHint(tabLabel)).FontSize(11).TextColor(t.TextMuted)
										if app.pool != nil {
											if ui.Button(c.Key("model-picker-auth-refresh"), m.ModelPickerRefresh()).
												Disabled(busy || refreshBusy).
												Padding(SpaceHair, Space2).
												Clicked() && !busy && !refreshBusy {
												app.refreshHostModelsAsync(hostID, tabInfo.Kind, true)
											}
										}
									})
								return
							case "error":
								ui.Column(c.Key("model-picker-error-state")).
									Role(ui.RoleAlert).
									FillWidth().
									Padding(Space4, Space2).
									Gap(Space1).
									AlignItems(ui.Center).
									Children(func() {
										ui.Text(c, m.ModelPickerLoadError()).FontSize(11).Bold().TextColor(spec.BadgeDeletion)
										if strings.TrimSpace(tabInfo.CatalogError) != "" {
											ui.Text(c, tabInfo.CatalogError).FontSize(10).TextColor(t.TextMuted)
										}
										if app.pool != nil {
											if ui.Button(c.Key("model-picker-err-refresh"), m.ModelPickerRefresh()).
												Disabled(busy || refreshBusy).
												Padding(SpaceHair, Space2).
												Clicked() && !busy && !refreshBusy {
												app.refreshHostModelsAsync(hostID, tabInfo.Kind, true)
											}
										}
									})
								return
							}
						}
						if len(entries) == 0 {
							ui.Column(c).FillWidth().Padding(Space4, Space2).Gap(Space1).AlignItems(ui.Center).Children(func() {
								q := strings.TrimSpace(app.modelPickerQuery)
								if q != "" {
									where := m.ModelPickerWhereModels()
									if app.modelPickerTab == "starred" {
										where = m.ModelPickerWhereStarred()
									}
									ui.Text(c, m.ModelPickerNotFound()).FontSize(11).Bold().TextColor(t.TextMuted)
									ui.Text(c, m.ModelPickerNotFoundHint(where, q)).FontSize(11).TextColor(t.TextMuted)
								} else if app.modelPickerTab == "starred" {
									ui.Text(c, m.ModelPickerNoStarred()).FontSize(11).Bold().TextColor(t.TextMuted)
									ui.Text(c, m.ModelPickerNoStarredHint()).FontSize(11).TextColor(t.TextMuted)
								} else if refreshBusy {
									ui.Text(c, m.ModelPickerLoading()).FontSize(11).Bold().TextColor(t.Accent)
									ui.Text(c, m.ModelPickerLoadingHint(tabLabel)).FontSize(11).TextColor(t.TextMuted)
								} else {
									ui.Text(c, m.ModelPickerNoModels()).FontSize(11).Bold().TextColor(t.TextMuted)
									ui.Text(c, m.ModelPickerNoneToOffer(tabLabel)).FontSize(11).TextColor(t.TextMuted)
								}
							})
							return
						}
						if hasStaleWarning {
							ui.Row(c.Key("model-picker-stale-warning")).
								Role(ui.RoleStatus).
								FillWidth().
								Padding(SpaceHair, Space2).
								Background(spec.BadgeWarning.Alpha(0.10)).
								Radius(RadiusSM).
								Children(func() {
									ui.Text(c, "⚠ "+tabInfo.CatalogError).
										FontSize(10).
										TextColor(spec.BadgeWarning).
										SingleLine().
										TruncateMiddle().
										Grow(1).
										MinWidth(0)
								})
						}

						for _, entry := range entries {
							entry := entry
							isSelected := curHarness == entry.Harness && (curModelLabel == entry.Model.ID || strings.EqualFold(activeModel.ID, entry.Model.ID))
							rowDisabled := busy || (!entry.Available && !isSelected)
							starred := app.isModelStarred(entry.Harness, entry.Model.ID)
							rowKey := "model-opt-" + string(entry.Harness) + "-" + entry.Model.ID

							outer := ui.Row(c.Key(rowKey+"-wrap")).
								FillWidth().
								Height(rowH).
								Padding(0, popoverEdgeInset, 0, 0).
								Radius(itemRadius).
								AlignItems(ui.Center).
								Gap(SpaceHair).
								Transition(transitionInteractiveColors())
							if isSelected {
								outer.Background(spec.Tokens.MenuSelectedBg)
							} else if outer.Hovered() && !rowDisabled {
								outer.Background(t.SurfaceHover)
							}
							showStar := starred || outer.Hovered() || outer.FocusWithin()

							outer.Children(func() {
								opt := ui.Row(c.Key(rowKey)).
									Role(ui.RoleOption).
									Label(entry.Model.DisplayName).
									Checked(isSelected).
									Disabled(rowDisabled).
									Focusable().
									Grow(1).
									MinWidth(0).
									FillHeight().
									Padding(0, Space1, 0, Space2).
									Gap(SpaceTight).
									AlignItems(ui.Center)
								if !rowDisabled {
									opt.Cursor(ui.CursorPointer)
								}
								if opt.Clicked() && !rowDisabled {
									app.selectActiveThreadModel(entry.Harness, entry.Model.ID, entry.Model.ReasoningEffort)
								}
								opt.Children(func() {
									// Fixed 16px leading slot: ✓ marks the model in use.
									ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() {
										if isSelected {
											ui.Text(c, "✓").FontSize(12).Bold().SingleLine().TextColor(t.Accent)
										}
									})
									logo := renderBrandLogo(c, protocol.ResolveModelBrand(entry.Model.ID, entry.Model.DisplayName, entry.Model.Provider, entry.Harness), 15)
									if rowDisabled {
										logo.Opacity(0.45)
									}
									ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
										nameCol := t.Text
										if rowDisabled {
											nameCol = t.TextMuted
										}
										ui.Text(c, entry.Model.DisplayName).
											FontSize(12).
											SingleLine().
											TruncateMiddle().
											MinWidth(0).
											TextColor(nameCol)
										if !showSubtitle {
											return
										}
										sub := strings.TrimSpace(entry.Model.Provider)
										if app.modelPickerTab == "starred" {
											if sub != "" {
												sub = entry.HarnessLabel + " · " + sub
											} else {
												sub = entry.HarnessLabel
											}
										}
										if sub != "" {
											ui.Text(c, sub).
												FontSize(10.5).
												SingleLine().
												TruncateMiddle().
												MinWidth(0).
												TextColor(t.TextMuted)
										}
									})
								})

								starTip := m.ModelPickerStar()
								starIcon := iconStar
								starCol := t.TextMuted
								if starred {
									starTip = m.ModelPickerUnstar()
									starIcon = iconStarFilled
									starCol = t.Accent
								}
								// The star keeps its 24px slot (stable trailing column) but is only
								// painted on hover, keyboard focus, or when the model is starred.
								starBtn := ui.ButtonBase(c.Key(rowKey+"-star")).
									Role(ui.RoleButton).
									Label(starTip+" "+entry.Model.DisplayName).
									Tooltip(starTip).
									KeepFocus().
									Disabled(busy).
									Size(24, 24).
									Radius(RadiusSM).
									Center().
									Shrink(0)
								if !busy {
									starBtn.Cursor(ui.CursorPointer)
									if starBtn.Hovered() {
										starBtn.Background(t.SurfaceHover)
									}
								}
								starBtn.Children(func() {
									if showStar || starBtn.Focused() {
										ui.Icon(c, starIcon).Size(13, 13).TextColor(starCol)
									}
								})
								if starBtn.Clicked() && !busy {
									app.toggleStarredModel(entry.Harness, entry.Model.ID)
								}
							})
						}
					})
				})

			// 4. Docked EffortSlider below list. The slider always belongs to the
			// session's CURRENT model, so it only renders on the current harness tab
			// or the Starred tab (titled with the model name). Other tabs get a
			// placeholder of identical height so the upward-opening popover and its
			// tab bar never jump while browsing (signoff 1B).
			if len(efforts) > 1 {
				ui.Box(c).FillWidth().Height(1).Margin(SpaceHair, 0).Background(spec.Tokens.HairlineBorder)
				if modelPickerShowsEffortSlider(app.modelPickerTab, curHarness) {
					app.renderEffortSlider(c, spec, th, modelPickerDisplayName(activeModel), efforts, activeEffort, busy, popoverW-2*Space2)
				} else {
					ui.Column(c.Key("effort-slider-placeholder")).
						Role(ui.RoleStatus).
						FillWidth().
						Height(effortSliderBlockH).
						Padding(0, popoverEdgeInset).
						Justify(ui.Center).
						AlignItems(ui.Center).
						Children(func() {
							ui.Text(c, m.ModelPickerEffortOtherTabHint()).
								FontSize(11).
								SingleLine().
								TruncateMiddle().
								MinWidth(0).
								TextColor(t.TextMuted)
						})
				}
			}

			// 5. Inline switching status & RoleAlert error card
			if busy {
				ui.Row(c.Key("model-picker-status")).
					Role(ui.RoleStatus).
					FillWidth().
					Padding(SpaceTight, Space2).
					Background(t.Accent.Alpha(0.14)).
					Radius(itemRadius).
					Transition(transitionInlineBanner()).
					Children(func() {
						ui.Text(c, m.HarnessSwitchingStatus()).FontSize(11).Bold().TextColor(t.Accent)
					})
			}
			if app.harnessSwitcherErr != "" {
				app.renderModelPickerErrorCard(c, spec, itemRadius)
			}
		})

	return collapsedByEsc
}

func (app *App) renderModelPickerErrorCard(c *ui.Context, spec ThemeSpec, radius float32) {
	ui.Row(c.Key("model-picker-error")).
		Role(ui.RoleAlert).
		FillWidth().
		Padding(SpaceTight, Space2).
		Gap(SpaceTight).
		AlignItems(ui.Center).
		Background(spec.BadgeDeletion.Alpha(0.10)).
		Border(1, spec.BadgeDeletion.Alpha(0.75)).
		Radius(radius).
		Transition(transitionInlineBanner()).
		Children(func() {
			ui.Text(c, "⚠ "+app.harnessSwitcherErr).
				FontSize(11).
				TextColor(spec.BadgeDeletion).
				Grow(1).
				MinWidth(0)
		})
}

// Effort slider geometry. The block height is fixed so the "other tab"
// placeholder can match it exactly (no popover height jump).
const (
	effortSliderBlockH     float32 = 74
	effortSliderHeaderH    float32 = 16
	effortSliderTrackRowH  float32 = 22
	effortSliderStopsRowH  float32 = 18
	modelPickerTwoLineRowH float32 = 40
	modelPickerListMaxH    float32 = 232
)

// modelPickerShowsEffortSlider reports whether the reasoning slider (which
// always edits the session's CURRENT model) may render for the browsed tab.
func modelPickerShowsEffortSlider(tab string, curHarness protocol.HarnessKind) bool {
	return tab == "starred" || tab == string(curHarness)
}

// modelPickerNeedsSubtitle hides the provider subtitle when every model in a
// harness tab shares one provider; the Starred tab mixes harnesses and always
// keeps its "Harness · Provider" subtitle.
func modelPickerNeedsSubtitle(tab string, entries []modelCatalogEntry) bool {
	if tab == "starred" {
		return len(entries) > 0
	}
	provider := ""
	for i, e := range entries {
		p := strings.ToLower(strings.TrimSpace(e.Model.Provider))
		if i == 0 {
			provider = p
			continue
		}
		if p != provider {
			return true
		}
	}
	return false
}

func modelPickerDisplayName(mod protocol.ModelInfo) string {
	name := strings.TrimSpace(mod.DisplayName)
	if name == "" || name == strings.TrimSpace(mod.ID) {
		return prettyModelName(firstNonEmptyString(name, mod.ID))
	}
	return name
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

var prettyModelAcronyms = map[string]string{
	"gpt": "GPT", "glm": "GLM", "ai": "AI", "oss": "OSS", "llm": "LLM", "qwq": "QwQ",
}

// prettyModelName turns an unknown model ID such as
// "anthropic/claude-opus-4-6" into "Claude Opus 4.6": the provider prefix is
// dropped, runs of numeric segments join with dots, and words are title-cased.
func prettyModelName(id string) string {
	id = strings.TrimSpace(id)
	if i := strings.LastIndex(id, "/"); i >= 0 && i < len(id)-1 {
		id = id[i+1:]
	}
	if id == "" {
		return ""
	}
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	isNum := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if (r < '0' || r > '9') && r != '.' {
				return false
			}
		}
		return true
	}
	var words []string
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if isNum(p) {
			num := p
			for i+1 < len(parts) && isNum(parts[i+1]) && !strings.Contains(num, ".") && len(parts[i+1]) <= 2 {
				num += "." + parts[i+1]
				i++
			}
			words = append(words, num)
			continue
		}
		if acr, ok := prettyModelAcronyms[strings.ToLower(p)]; ok {
			words = append(words, acr)
			continue
		}
		words = append(words, strings.ToUpper(p[:1])+p[1:])
	}
	return strings.Join(words, " ")
}

// renderEffortSlider draws the monochrome reasoning-effort slider. The N stop
// labels sit in N equal-width cells with centered text, and the track is
// inset by half a cell on each side so every notch lines up with the pixel
// center of its label. innerW is the width the slider block is laid out in.
func (app *App) renderEffortSlider(c *ui.Context, spec ThemeSpec, th *threadItem, modelName string, efforts []string, activeEffort string, disabled bool, innerW float32) {
	if len(efforts) <= 1 {
		return
	}
	t := c.Theme()
	m := app.msgs()
	activeIdx := 0
	for i, ef := range efforts {
		if strings.EqualFold(ef, activeEffort) {
			activeIdx = i
			break
		}
	}
	accent := t.Accent
	trackBg := spec.Tokens.SliderTrackBg
	notchIdle := spec.Tokens.HairlineBorder
	knobCore := spec.Tokens.PopoverBg
	stopCount := len(efforts)
	contentW := max(float32(80), innerW-2*popoverEdgeInset)
	cellW := contentW / float32(stopCount)

	title := m.ModelPickerReasoning()
	if strings.TrimSpace(modelName) != "" {
		title = m.ModelPickerReasoningFor(modelName)
	}

	ui.Column(c.Key("effort-slider-box")).
		FillWidth().
		Height(effortSliderBlockH).
		Padding(Space1, popoverEdgeInset, SpaceTight, popoverEdgeInset).
		Gap(Space1).
		Children(func() {
			ui.Row(c).FillWidth().Height(effortSliderHeaderH).AlignItems(ui.Center).Gap(Space2).Children(func() {
				ui.Text(c.Key("effort-slider-title"), title).
					FontSize(11).
					SingleLine().
					TruncateMiddle().
					MinWidth(0).
					Grow(1).
					TextColor(t.TextMuted)
				ui.Text(c, app.effortDisplayName(efforts[activeIdx])).
					FontSize(11).
					FontWeight(600).
					SingleLine().
					Shrink(0).
					TextColor(t.Text)
			})

			sliderVal := float64(activeIdx)
			slider := ui.SliderBase(c.Key("effort-slider"), &sliderVal, 0, float64(stopCount-1)).
				Step(1).
				Label(m.ModelPickerReasoning()).
				Disabled(disabled).
				Width(contentW).
				Height(effortSliderTrackRowH).
				Padding(0, cellW/2)
			if !disabled {
				slider.Cursor(ui.CursorPointer)
			}
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				half := r.W / float32(stopCount) / 2
				trackX := r.X + half
				trackW := max(float32(8), r.W-2*half)
				trackH := float32(4)
				trackY := r.Y + (r.H-trackH)/2
				p.Fill(ui.Rect{X: trackX, Y: trackY, W: trackW, H: trackH}, trackBg, trackH/2)

				frac := float32(activeIdx) / float32(stopCount-1)
				if fillW := trackW * frac; fillW > 0 {
					p.Fill(ui.Rect{X: trackX, Y: trackY, W: fillW, H: trackH}, accent, trackH/2)
				}
				for i := 0; i < stopCount; i++ {
					nx := trackX + trackW*float32(i)/float32(stopCount-1)
					notchCol := notchIdle
					if i <= activeIdx {
						notchCol = knobCore.Alpha(0.8)
					}
					p.Fill(ui.Rect{X: nx - 1.5, Y: trackY + (trackH-3)/2, W: 3, H: 3}, notchCol, 1.5)
				}
				thumbD := float32(14)
				tx := trackX + trackW*frac - thumbD/2
				ty := r.Y + (r.H-thumbD)/2
				p.Fill(ui.Rect{X: tx, Y: ty, W: thumbD, H: thumbD}, accent, thumbD/2)
				innerD := float32(6)
				p.Fill(ui.Rect{X: tx + (thumbD-innerD)/2, Y: ty + (thumbD-innerD)/2, W: innerD, H: innerD}, knobCore, innerD/2)
			})
			if slider.Changed() && !disabled {
				nextIdx := int(math.Round(sliderVal))
				nextIdx = max(0, min(stopCount-1, nextIdx))
				app.setActiveThreadEffort(th, efforts[nextIdx])
			}

			ui.Row(c.Key("effort-stops-row")).Width(contentW).Height(effortSliderStopsRowH).Gap(0).Children(func() {
				for i, ef := range efforts {
					i, ef := i, ef
					lbl := app.effortDisplayName(ef)
					isCur := i == activeIdx
					btn := ui.ButtonBase(c.Key("effort-stop-"+ef)).
						Role(ui.RoleOption).
						Label(lbl).
						Checked(isCur).
						Disabled(disabled).
						KeepFocus().
						Width(cellW).
						Height(effortSliderStopsRowH).
						Shrink(0).
						Padding(0, 0).
						Radius(RadiusSM).
						Center()
					if !disabled {
						btn.Cursor(ui.CursorPointer)
						if btn.Hovered() && !isCur {
							btn.Background(t.SurfaceHover)
						}
					}
					btn.Children(func() {
						col := t.TextMuted
						if isCur {
							col = t.Text
						}
						txt := ui.Text(c, lbl).FontSize(10.5).SingleLine().TruncateMiddle().MinWidth(0).TextColor(col)
						if isCur {
							txt.FontWeight(600)
						}
					})
					if btn.Clicked() && !disabled {
						app.setActiveThreadEffort(th, ef)
					}
				}
			})
		})
}
