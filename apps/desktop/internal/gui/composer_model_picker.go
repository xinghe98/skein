package gui

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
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
	case protocol.HarnessDroid:
		return "❖", "Droid"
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = errMsg
				app.notifyOverlay()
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
	app.notifyOverlay()
	app.notifyComposer()
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 100*time.Second)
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

func effortLevelColor(spec ThemeSpec, level string) style.Color {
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

func (app *App) openModelPicker() {
	if app.securityAlert != nil {
		return
	}
	th := app.activeThread()
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			app.showToastWarning(app.msgs().TooltipSyncingBlocked())
			return
		}
		if app.sessionCreateInFlight {
			app.showToastInfo(app.msgs().ComposerStartingSession(string(app.effectiveComposerHarness())))
			return
		}
	} else if reason := app.threadControlBlockedReason(th); reason != "" {
		app.showToastError(reason)
		return
	}
	if ensureBool(&app.modelPickerOpen).Peek() {
		app.closeModelPicker()
		return
	}
	app.dismissAllTransientOverlays(true)
	ensureBool(&app.modelPickerOpen).Set(true)
	curHarness := app.effectiveComposerHarness()
	if th != nil && th.Harness != "" {
		curHarness = th.Harness
	}
	app.modelPickerTab = string(curHarness)
	if app.modelPickerTab == "" {
		app.modelPickerTab = string(protocol.HarnessCodex)
	}
	ensureString(&app.modelPickerQuery).Set("")
	app.modelPickerSearchWasFocused = false
	app.modelPickerForceCloseOnSettle = false
	app.pendingRoleAccessSessionID = ""
	app.pendingRoleAccessMode = ""
	app.harnessSwitcherErr = ""
	app.vim.SetMode(vim.ModeOverlay)
	app.vim.SetContext(vim.CtxOverlay)
	app.notifyOverlay()
	app.notifyComposer()
	app.notifyVim()
}

func (app *App) closeModelPicker() {
	if !ensureBool(&app.modelPickerOpen).Peek() || app.harnessSwitchInFlight {
		return
	}
	ensureBool(&app.modelPickerOpen).Set(false)
	ensureString(&app.modelPickerQuery).Set("")
	app.modelPickerSearchWasFocused = false
	app.modelPickerForceCloseOnSettle = false
	app.pendingRoleAccessSessionID = ""
	app.pendingRoleAccessMode = ""
	app.harnessSwitcherErr = ""
	app.returnFocusFromComposerPopover()
	app.notifyOverlay()
	app.notifyComposer()
	app.notifyVim()
}

// finishModelPickerSelection settles the unified model picker popover after a
// model or harness selection completes. If the newly active model exposes
// multiple thinking/reasoning effort tiers, the popover stays open on the
// selected harness tab so the user can adjust effort immediately without
// reopening or losing overlay mode. Explicit role quick-switches set
// modelPickerForceCloseOnSettle so one-click role switching closes smoothly.
func (app *App) finishModelPickerSelection(targetHarness protocol.HarnessKind, modelID string) {
	forceClose := app.modelPickerForceCloseOnSettle
	app.modelPickerForceCloseOnSettle = false
	pendingAccSID := app.pendingRoleAccessSessionID
	pendingAccMode := app.pendingRoleAccessMode
	app.pendingRoleAccessSessionID = ""
	app.pendingRoleAccessMode = ""

	curTh := app.activeThread()
	if pendingAccMode != "" && curTh != nil && curTh.ID == pendingAccSID && curTh.AccessMode != pendingAccMode {
		app.applySessionAccessMode(curTh, pendingAccMode)
	}
	if !ensureBool(&app.modelPickerOpen).Peek() {
		return
	}
	if forceClose {
		app.closeModelPicker()
		return
	}
	hostID := app.effectiveComposerHostID()
	if curTh != nil && curTh.HostID != "" {
		hostID = curTh.HostID
	}
	if targetHarness == "" {
		if curTh != nil && curTh.Harness != "" {
			targetHarness = curTh.Harness
		} else {
			targetHarness = app.effectiveComposerHarness()
		}
	}
	_, activeMod := app.resolveActiveModelInfo(curTh)
	mod := activeMod
	if trimmedID := strings.TrimSpace(modelID); trimmedID != "" && targetHarness != "" {
		for _, hi := range app.harnessCatalogForHost(hostID) {
			if hi.Kind != targetHarness {
				continue
			}
			for _, candidate := range hi.Models {
				if candidate.ID == trimmedID || strings.EqualFold(candidate.DisplayName, trimmedID) {
					mod = candidate
					break
				}
			}
			break
		}
	}
	if len(mod.Efforts) > 1 {
		if targetHarness != "" {
			app.modelPickerTab = string(targetHarness)
		}
		ensureString(&app.modelPickerQuery).Set("")
		app.modelPickerSearchWasFocused = false
		app.harnessSwitcherErr = ""
		app.vim.SetMode(vim.ModeOverlay)
		app.vim.SetContext(vim.CtxOverlay)
		app.notifyOverlay()
		app.notifyComposer()
		app.notifyVim()
		return
	}
	app.closeModelPicker()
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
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
		app.finishModelPickerSelection(targetHarness, app.draftModel)
		app.notifyComposer()
		app.notifyOverlay()
		app.notifyTimeline()
		if displayLabel != "" {
			app.showToastSuccess(app.msgs().ToastModelSwitched(displayLabel))
		}
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = reason
			app.notifyOverlay()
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
		app.finishModelPickerSelection(targetHarness, modelID)
		return
	}

	if !th.Capabilities.SupportsModelSwitch {
		errMsg := app.msgs().TooltipUnsupportedModelSwitch()
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = errMsg
			app.notifyOverlay()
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = errMsg
				app.notifyOverlay()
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
		app.notifyComposer()
		app.notifyOverlay()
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
					Tone:    ToastToneSuccess,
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
	app.finishModelPickerSelection(targetHarness, modelID)
	app.notifyComposer()
	app.notifySidebar()
	app.notifyTimeline()
	app.notifyOverlay()
	app.showToastSuccess(m.ToastModelSwitched(displayLabel))
}

func (app *App) canonicalCatalogModelID(hostID string, harness protocol.HarnessKind, modelID string) string {
	trimmed := strings.TrimSpace(modelID)
	if trimmed == "" {
		return ""
	}
	for _, hi := range app.harnessCatalogForHost(hostID) {
		if hi.Kind != harness {
			continue
		}
		for _, mod := range hi.Models {
			if mod.ID == trimmed || strings.EqualFold(mod.ID, trimmed) {
				return mod.ID
			}
		}
		break
	}
	return trimmed
}

func (app *App) activeComposerRoleTuple(curTh *threadItem) (hostID string, harness protocol.HarnessKind, model, effort string) {
	_, activeModel := app.resolveActiveModelInfo(curTh)
	if curTh != nil {
		hostID = curTh.HostID
		harness = curTh.Harness
		if harness == "" {
			harness = app.effectiveComposerHarness()
		}
		model = strings.TrimSpace(curTh.ModelLabel)
		if model == "" {
			model = strings.TrimSpace(activeModel.ID)
		}
		effort = strings.ToLower(strings.TrimSpace(curTh.ReasoningEffort))
		if effort == "" {
			effort = strings.ToLower(strings.TrimSpace(app.resolveEffectiveEffortFor(curTh, activeModel)))
		}
		return hostID, harness, model, effort
	}
	hostID = app.effectiveComposerHostID()
	harness = app.effectiveComposerHarness()
	model = strings.TrimSpace(activeModel.ID)
	if model == "" {
		model = strings.TrimSpace(app.draftModel)
	}
	effort = strings.ToLower(strings.TrimSpace(app.resolveEffectiveEffortFor(nil, activeModel)))
	if effort == "" {
		effort = strings.ToLower(strings.TrimSpace(app.draftEffort))
	}
	return hostID, harness, model, effort
}

func roleQuickDisplayName(m locales.Messages, role protocol.ResolvedModelRole) string {
	if role.Builtin || protocol.IsBuiltinRole(role.Name) {
		title, _ := localizedBuiltinRoleCopy(m, role.Name)
		if strings.TrimSpace(title) != "" {
			return title
		}
	}
	return protocol.CanonicalRoleName(role.Name)
}

func (app *App) roleQuickTooltip(m locales.Messages, role protocol.ResolvedModelRole) string {
	target := role.EffectiveTarget.Normalized()
	spec := string(target.Harness)
	if target.Model != "" {
		spec += "/" + target.Model
	}
	if target.Effort != "" {
		spec += " (" + app.effortDisplayName(target.Effort) + ")"
	}
	if role.AccessMode != "" {
		spec += " · " + localizedRoleAccessLabel(m, role.AccessMode)
	}
	if when := strings.TrimSpace(role.When); when != "" {
		return spec + " — " + when
	}
	return spec
}

func (app *App) selectActiveThreadRole(role protocol.ResolvedModelRole) {
	if app.harnessSwitchInFlight || app.sessionCreateInFlight {
		return
	}
	target := role.EffectiveTarget.Normalized()
	if !protocol.IsStructuredHarness(target.Harness) {
		return
	}
	roleName := protocol.CanonicalRoleName(role.Name)
	accessMode := role.AccessMode
	m := app.msgs()
	roleLabel := roleQuickDisplayName(m, role)
	th := app.activeThread()

	// Draft mode (activeThread == nil)
	if th == nil {
		if app.activeProject() == nil {
			return
		}
		if app.isActiveHostSyncing() {
			reason := m.TooltipSyncingBlocked()
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
			} else {
				app.showToastError(reason)
			}
			return
		}
		hostID := app.effectiveComposerHostID()
		if selectable, _, _ := app.harnessOptionStatus(hostID, target.Harness); !selectable {
			reason := m.ErrHarnessUnavailable(string(target.Harness))
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
			} else {
				app.showToastError(reason)
			}
			return
		}
		app.preferredHarness = target.Harness
		resolvedModel := app.canonicalCatalogModelID(hostID, target.Harness, target.Model)
		if resolvedModel == "" {
			resolvedModel = app.resolveNewThreadModel(hostID, target.Harness)
		}
		app.draftModel = resolvedModel
		if target.Effort != "" {
			app.draftEffort = target.Effort
		} else {
			app.draftEffort = ""
			_, mod := app.resolveActiveModelInfo(nil)
			app.draftEffort = app.resolveEffectiveEffortFor(nil, mod)
		}
		app.setDefaultModelPreference(target.Harness, app.draftModel, app.draftEffort)
		if accessMode != "" && accessMode != app.effectiveDraftAccessMode() {
			app.applySessionAccessMode(nil, accessMode)
		}
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.closeModelPicker()
		} else if app.vim.Mode() == vim.ModeOverlay {
			app.returnFocusFromComposerPopover()
		}
		app.notifyComposer()
		app.notifyOverlay()
		app.notifyTimeline()
		if roleName != "" {
			targetDisplay, _, _, hLabel := app.resolveRoleModelDisplay(hostID, target.Harness, app.draftModel, true)
			summary := hLabel
			if targetDisplay != "" && !strings.EqualFold(targetDisplay, hLabel) {
				summary = hLabel + " · " + targetDisplay
			}
			app.showToastSuccess(m.ToastRoleSwitched(roleLabel, summary))
		}
		return
	}

	// Existing session mode (th != nil)
	if app.isThreadRunning(th) {
		reason := m.ErrSessionBusy()
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = reason
			app.notifyOverlay()
		} else {
			app.showToastError(reason)
		}
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = reason
			app.notifyOverlay()
		} else {
			app.showToastError(reason)
		}
		return
	}

	resolvedModel := app.canonicalCatalogModelID(th.HostID, target.Harness, target.Model)
	needHarnessSwitch := target.Harness != th.Harness
	if !needHarnessSwitch && resolvedModel == "" {
		resolvedModel = strings.TrimSpace(th.ModelLabel)
		if resolvedModel == "" {
			resolvedModel = app.resolveNewThreadModel(th.HostID, target.Harness)
		}
	}
	needModelOrEffortSwitch := !needHarnessSwitch &&
		(resolvedModel != th.ModelLabel || (target.Effort != "" && !strings.EqualFold(target.Effort, th.ReasoningEffort)))
	needAccessSwitch := accessMode != "" && accessMode != th.AccessMode

	app.harnessSwitcherErr = ""
	if needHarnessSwitch || needModelOrEffortSwitch {
		app.modelPickerForceCloseOnSettle = true
		if needAccessSwitch {
			app.pendingRoleAccessSessionID = th.ID
			app.pendingRoleAccessMode = accessMode
		} else {
			app.pendingRoleAccessSessionID = ""
			app.pendingRoleAccessMode = ""
		}
		if needHarnessSwitch {
			app.switchActiveThreadHarnessWithModel(target.Harness, resolvedModel, target.Effort)
		} else {
			app.selectActiveThreadModel(target.Harness, resolvedModel, target.Effort)
		}
		if !app.harnessSwitchInFlight && app.harnessSwitcherErr != "" {
			app.modelPickerForceCloseOnSettle = false
			app.pendingRoleAccessSessionID = ""
			app.pendingRoleAccessMode = ""
			return
		}
		if needAccessSwitch && th.AccessMode != accessMode {
			app.applySessionAccessMode(th, accessMode)
		}
		if !app.harnessSwitchInFlight && ensureBool(&app.modelPickerOpen).Peek() {
			app.closeModelPicker()
		}
		return
	}

	if needAccessSwitch {
		app.applySessionAccessMode(th, accessMode)
	}
	if ensureBool(&app.modelPickerOpen).Peek() {
		app.closeModelPicker()
	}
	app.notifyComposer()
	app.notifyOverlay()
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
			if ensureBool(&app.modelPickerOpen).Peek() {
				app.harnessSwitcherErr = reason
				app.notifyOverlay()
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
		app.notifyComposer()
		app.notifyOverlay()
		return
	}
	if strings.EqualFold(th.ReasoningEffort, effort) {
		return
	}
	if reason := app.threadControlBlockedReason(th); reason != "" {
		if ensureBool(&app.modelPickerOpen).Peek() {
			app.harnessSwitcherErr = reason
			app.notifyOverlay()
		} else {
			app.showToastError(reason)
		}
		return
	}

	app.setDefaultEffortPreference(effort)
	th.ReasoningEffort = effort
	app.notifyComposer()
	app.notifyOverlay()
	app.notifySidebar()
	if app.pool != nil {
		if !app.hasLivePoolHost(th.HostID) {
			app.harnessSwitcherErr = app.msgs().RemoteHostDisconnectedErr()
			app.notifyOverlay()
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

func (app *App) renderModelPickerChipAndPopover(_ ThemeSpec, _ *threadItem, compact, ultraCompact bool) {
	c := ui.Current()
	open := ensureBool(&app.modelPickerOpen)

	ui.Show(func() bool {
		app.composerRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		return app.activeThread() != nil || app.activeProject() != nil
	}, func() {
		type chipSnap struct {
			disabled    bool
			brand       protocol.BrandID
			roleLabel   string
			displayName string
			effortText  string
			accLabel    string
			tip         string
		}

		readChip := func() chipSnap {
			app.composerRev.Get()
			app.overlayRev.Get()
			app.sidebarRev.Get()
			app.timelineRev.Get()
			app.shellRev.Get()
			app.settingsRev.Get()
			app.themeRev.Get()
			curTh := app.activeThread()
			m := app.msgs()
			syncing := app.isActiveHostSyncing()
			running := app.isThreadRunning(curTh)
			starting := app.sessionCreateInFlight
			disabled := running || syncing || app.harnessSwitchInFlight || starting

			_, activeModel := app.resolveActiveModelInfo(curTh)
			curHarness := app.effectiveComposerHarness()
			if curTh != nil && curTh.Harness != "" {
				curHarness = curTh.Harness
			}
			_, harnessShort := harnessMarkAndShortName(curHarness)
			displayName := strings.TrimSpace(activeModel.DisplayName)
			if displayName == "" && curTh != nil {
				displayName = strings.TrimSpace(curTh.ModelLabel)
			}
			if displayName == "" {
				displayName = harnessShort
			} else if displayName == strings.TrimSpace(activeModel.ID) {
				displayName = prettyModelName(displayName)
			}
			activeEffort := app.resolveEffectiveEffortFor(curTh, activeModel)
			effortText := ""
			if activeEffort != "" {
				effortText = app.effortDisplayName(activeEffort)
			}

			roleHostID, roleHarness, roleModel, roleEffort := app.activeComposerRoleTuple(curTh)
			roleLabel := ""
			if matchedRole, ok := protocol.MatchActiveRole(app.rolesForHost(roleHostID), roleHarness, roleModel, roleEffort); ok &&
				protocol.CanonicalRoleName(matchedRole.Name) != protocol.BuiltinRoleDefault {
				roleLabel = roleQuickDisplayName(m, matchedRole)
			}

			modelSummary := harnessShort + " · " + displayName
			if effortText != "" {
				modelSummary += " · " + effortText
			}
			accLabel := modelSummary
			if roleLabel != "" {
				accLabel = roleLabel + " · " + modelSummary
			}
			actionHint := m.ComposerSwitchHarnessTooltip()
			if curTh == nil {
				actionHint = m.ComposerChooseHarnessTooltip()
			}
			tip := m.ModelPickerLabel() + ": " + modelSummary + " — " + actionHint
			if roleLabel != "" {
				tip = m.ModelPickerRoleChipTooltip(roleLabel, modelSummary) + " — " + actionHint
			}
			if syncing {
				tip = m.TooltipSyncingBlocked()
			} else if running {
				tip = m.ErrSessionBusy()
			} else if app.harnessSwitchInFlight {
				tip = m.HarnessSwitchingStatus()
			} else if starting {
				tip = m.ComposerStartingSession(string(curHarness))
			}
			brand := protocol.ResolveModelBrand(activeModel.ID, activeModel.DisplayName, activeModel.Provider, curHarness)
			return chipSnap{
				disabled:    disabled,
				brand:       brand,
				roleLabel:   roleLabel,
				displayName: displayName,
				effortText:  effortText,
				accLabel:    accLabel,
				tip:         tip,
			}
		}

		readDensity := func() (isCompact, isUltra bool) {
			app.shellRev.Get()
			if app.sidebarWidthSig != nil {
				app.sidebarWidthSig.Get()
			}
			if app.rightPanelWidthSig != nil {
				app.rightPanelWidthSig.Get()
			}
			winW := c.Size().Get().Width
			if winW > 0 {
				centerW := app.estimatedCenterWidth(winW)
				return winW < 1080 || (centerW > 0 && centerW < 560), centerW > 0 && centerW < 450
			}
			return compact, ultraCompact
		}

		isDisabled := func() bool { return readChip().disabled }

		trigger := ui.ButtonBase().Key("composer-model-chip").
			Group().
			Role(ui.RoleButton).
			Label(func() string { return readChip().accLabel }).
			Tooltip(func() string { return readChip().tip }).
			KeepFocus().
			Disabled(isDisabled).
			Style(
				style.Height(26),
				style.Padding(func() style.Edges {
					comp, ultra := readDensity()
					if ultra || comp {
						return style.Pad(0, SpaceTight)
					}
					return style.Pad(0, Space2)
				}),
				style.Gap(Space1),
				style.Radius(RadiusLG),
				style.Align(style.Center),
				transitionInteractiveColors().attr(),
				style.When(func() bool { return !isDisabled() },
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(style.Palette.SurfaceHover)),
					style.Pressed(style.Background(style.Palette.SurfaceHover)),
				),
				style.When(open, style.Background(style.Palette.SurfaceHover)),
			)

		trigger.Children(func() {
			ui.Image(func() ui.ImageSource { return brandLogoSVG(readChip().brand) }).
				Fit(ui.Contain).
				Style(
					style.Width(14),
					style.Height(14),
					style.NoShrink(true),
					style.Opacity(func() float32 {
						if isDisabled() {
							return 0.45
						}
						return 1
					}),
				)
			ui.Show(func() bool { return readChip().roleLabel != "" }, func() {
				ui.Text(func() string { return readChip().roleLabel }).
					Key("composer-model-role-badge").
					Style(
						style.FontSize(10.5),
						style.FontWeight(style.Semibold),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(style.Palette.Accent),
						style.Background(style.Palette.Accent.Alpha(0.14)),
						style.Padding(1, SpaceTight),
						style.Radius(RadiusPill),
					)
			})
			ui.Text(func() string { return readChip().displayName }).
				Style(
					style.FontSize(12),
					style.SingleLine(true),
					style.MaxWidth(func() style.Length {
						comp, ultra := readDensity()
						if ultra {
							return style.Px(104)
						}
						if comp {
							return style.Px(128)
						}
						return style.Px(160)
					}),
					style.TextColor(func() style.Color {
						if !isDisabled() && open.Get() {
							return style.Palette.Text
						}
						return style.Palette.TextMuted
					}),
					style.When(func() bool { return !isDisabled() }, style.GroupHover(style.TextColor(style.Palette.Text))),
				).TruncateMiddle()

			ui.Show(func() bool {
				comp, _ := readDensity()
				return !comp && readChip().effortText != ""
			}, func() {
				ui.Text(func() string { return readChip().effortText }).
					Style(style.FontSize(11), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
			})
			ui.Text("▾").Style(style.FontSize(10), style.SingleLine(true), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
		})

		trigger.OnClick(func() {
			curTh := app.activeThread()
			if !app.isThreadRunning(curTh) && !app.isActiveHostSyncing() && !app.harnessSwitchInFlight && !app.sessionCreateInFlight {
				app.openModelPicker()
			}
		})

		onSignalFall(open, func() {
			if app.harnessSwitchInFlight {
				open.Set(true)
				return
			}
			ensureString(&app.modelPickerQuery).Set("")
			app.modelPickerSearchWasFocused = false
			app.modelPickerForceCloseOnSettle = false
			app.pendingRoleAccessSessionID = ""
			app.pendingRoleAccessMode = ""
			app.harnessSwitcherErr = ""
			if !app.isComposerInputBlocked() && (app.vim.Mode() == vim.ModeOverlay || app.vim.Context() == vim.CtxOverlay) {
				app.returnFocusFromComposerPopover()
			}
			app.notifyOverlay()
			app.notifyComposer()
			app.notifyVim()
		})

		ui.PopoverBase(trigger, open, func(panel ui.Element) {
			panel.Key("composer-model-popover").
				Style(
					transitionPopover().attr(),
					style.Radius(RadiusXL),
					style.BorderWidth(1),
					style.Dynamic(func() style.Attr {
						app.themeRev.Get()
						curSpec := app.currentTheme()
						return style.Of(
							style.Background(curSpec.Tokens.PopoverBg),
							style.BorderColor(curSpec.Tokens.HairlineBorder),
							style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: curSpec.Tokens.ModalShadow}),
						)
					}),
				)

			panel.OverlayShortcut(0, ui.KeyEscape, func() {
				if app.harnessSwitchInFlight {
					return
				}
				app.closeModelPicker()
			})

			app.renderModelPickerCatalog()
		}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: SpaceTight, EdgeMargin: Space2})
	})
}

func modelPickerPopoverWidth(desired, minW float32) float32 {
	c := ui.Current()
	winW := c.Size().Get().Width
	if winW <= 0 {
		return desired
	}
	return min(desired, max(minW, winW-2*Space3))
}

func (app *App) renderModelPickerCatalog() {
	itemRadius := NestedRadius(RadiusXL, SpaceTight)
	querySig := ensureString(&app.modelPickerQuery)

	busyFn := func() bool {
		app.overlayRev.Get()
		app.composerRev.Get()
		return app.harnessSwitchInFlight || app.sessionCreateInFlight
	}

	readTabState := func() (hostID string, curHarness protocol.HarnessKind, activeTab string, catalog []protocol.HarnessInfo, tabInfo protocol.HarnessInfo, tabAvailable bool, tabLabel string, refreshBusy bool) {
		app.overlayRev.Get()
		app.composerRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		app.themeRev.Get()
		curTh := app.activeThread()
		hostID = app.effectiveComposerHostID()
		curHarness = app.effectiveComposerHarness()
		if curTh != nil {
			hostID = curTh.HostID
			if curTh.Harness != "" {
				curHarness = curTh.Harness
			}
		}
		catalog = app.harnessCatalogForHost(hostID)
		activeTab = app.modelPickerTab
		if activeTab == "" {
			activeTab = string(curHarness)
		}
		if activeTab == "starred" {
			tabAvailable = true
			tabLabel = app.msgs().ModelPickerStarred()
			tabInfo = protocol.HarnessInfo{Available: true, CatalogStatus: "ready"}
		} else {
			targetKind := protocol.HarnessKind(activeTab)
			_, shortName := harnessMarkAndShortName(targetKind)
			tabLabel = shortName
			tabInfo = protocol.HarnessInfo{Kind: targetKind}
			for _, hi := range catalog {
				if hi.Kind == targetKind {
					tabInfo = hi
					tabAvailable = hi.Available
					break
				}
			}
		}
		refreshBusy = app.refreshModelsInFlight || tabInfo.CatalogStatus == "loading"
		return
	}

	// Automatically trigger a non-forced live catalog fetch once per host+harness
	// when the user views an available harness whose catalog has not been populated yet.
	// Uses ui.Watch so the async refresh and its signal notification run outside tracked scopes.
	ui.Watch(func() string {
		hostID, _, activeTab, _, tabInfo, tabAvailable, _, _ := readTabState()
		if app.pool != nil && activeTab != "starred" && tabAvailable &&
			len(tabInfo.Models) == 0 && tabInfo.CatalogStatus == "" && !app.refreshModelsInFlight {
			return hostID + "|" + string(tabInfo.Kind)
		}
		return ""
	}, func(target, _ string) {
		if target == "" {
			return
		}
		hostID, kindStr, ok := strings.Cut(target, "|")
		if !ok {
			return
		}
		autoKey := app.resolvePoolHostID(hostID) + ":" + kindStr
		if app.autoRefreshCatalogKeys == nil {
			app.autoRefreshCatalogKeys = make(map[string]bool)
		}
		if !app.autoRefreshCatalogKeys[autoKey] {
			app.autoRefreshCatalogKeys[autoKey] = true
			app.refreshHostModelsAsync(hostID, protocol.HarnessKind(kindStr), false)
		}
	})

	tabPadFn := func() style.Edges {
		padH := Space2
		if modelPickerPopoverWidth(396, 280) < 340 {
			padH = SpaceTight
		}
		return style.Pad(Space1, padH, 0, padH)
	}

	ui.Column().Key("model-picker-catalog").
		Style(
			style.Width(func() style.Length { return style.Px(modelPickerPopoverWidth(396, 280)) }),
			style.Padding(Space2),
			style.Gap(Space1),
		).
		Children(func() {
			// 0. Quick Model Roles bar (only shown when host has >= 1 configured & available role)
			app.renderModelPickerQuickRoles()

			// 1. Horizontal Provider Tab Bar (Starred + Codex / OMP / OpenCode / Antigravity / Droid)
			ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
				ui.Row().Key("model-picker-tabs").
					Role(ui.RoleTabList).
					Style(style.Width(style.Fill), style.Padding(0, SpaceHair, 0, SpaceHair), style.Justify(style.SpaceBetween), style.Gap(Space1), style.Align(style.End)).
					Children(func() {
						// Starred tab
						starActiveFn := func() bool {
							_, _, activeTab, _, _, _, _, _ := readTabState()
							return activeTab == "starred"
						}
						starLabelFn := func() string {
							app.overlayRev.Get()
							app.shellRev.Get()
							app.themeRev.Get()
							return app.msgs().ModelPickerStarred()
						}
						starTab := ui.Column().Key("model-tab-starred").
							Role(ui.RoleTab).
							Label(starLabelFn).
							Tooltip(starLabelFn).
							Checked(starActiveFn).
							Focusable().
							Style(
								style.NoShrink(true),
								style.MinWidth(36),
								style.Align(style.Center),
								style.Padding(tabPadFn),
								style.Gap(Space1),
								style.Cursor(style.CursorPointer),
								transitionInteractiveColors().attr(),
								style.Hover(style.Background(style.Palette.SurfaceHover), style.Radius(RadiusSM)),
								style.Pressed(style.Background(style.Palette.SurfaceHover), style.Radius(RadiusSM)),
							)
						starTab.OnClick(func() {
							app.modelPickerTab = "starred"
							querySig.Set("")
							app.notifyOverlay()
						})
						starTab.Children(func() {
							ui.Row().Style(style.Height(22), style.Align(style.Center)).Children(func() {
								ui.Icon(func() *ui.SVG {
									if starActiveFn() {
										return iconStarFilled
									}
									return iconStar
								}).Style(
									style.Width(14),
									style.Height(14),
									style.TextColor(func() style.Color {
										if starActiveFn() {
											return style.Palette.Accent
										}
										return style.Palette.TextMuted
									}),
								)
							})
							ui.Box().Style(
								style.AlignSelf(style.Stretch),
								style.MinWidth(16),
								style.Height(2),
								style.Radius(RadiusPill),
								style.Background(func() style.Color {
									app.themeRev.Get()
									if starActiveFn() {
										return style.Palette.Accent
									}
									return app.currentTheme().Transparent
								}),
							)
						})

						for _, hk := range structuredHarnesses {
							hk := hk
							tabID := string(hk)
							_, shortName := harnessMarkAndShortName(hk)
							isActiveFn := func() bool {
								_, _, activeTab, _, _, _, _, _ := readTabState()
								return activeTab == tabID
							}
							isInUseFn := func() bool {
								_, curHarness, _, _, _, _, _, _ := readTabState()
								return hk == curHarness
							}
							isAvailableFn := func() bool {
								_, _, _, catalog, _, _, _, _ := readTabState()
								for _, hi := range catalog {
									if hi.Kind == hk {
										return hi.Available
									}
								}
								return false
							}

							tab := ui.Column().Key("model-tab-"+tabID).
								Group().
								Role(ui.RoleTab).
								Label(shortName).
								Tooltip(shortName).
								Checked(isActiveFn).
								Focusable().
								Style(
									style.NoShrink(true),
									style.MinWidth(36),
									style.Align(style.Center),
									style.Padding(tabPadFn),
									style.Gap(Space1),
									style.Cursor(style.CursorPointer),
									transitionInteractiveColors().attr(),
									style.Hover(style.Background(style.Palette.SurfaceHover), style.Radius(RadiusSM)),
									style.Pressed(style.Background(style.Palette.SurfaceHover), style.Radius(RadiusSM)),
								)
							tab.OnClick(func() {
								app.modelPickerTab = tabID
								querySig.Set("")
								app.notifyOverlay()
							})
							tab.Children(func() {
								ui.Row().Style(style.Height(22), style.Align(style.Center), style.Gap(Space1)).Children(func() {
									renderBrandLogo(protocol.ResolveHarnessBrand(hk), 16).
										Style(
											style.TextColor(func() style.Color {
												if isActiveFn() {
													return style.Palette.Text
												}
												return style.Palette.TextMuted
											}),
											style.GroupHover(style.TextColor(style.Palette.Text)),
											style.Opacity(func() float32 {
												if !isAvailableFn() && !isActiveFn() {
													return 0.42
												}
												return 1
											}),
										)
									// "In use" dot: the session's current harness. The underline
									// below means "browsing"; both may show at once (signoff 1B).
									ui.Show(isInUseFn, func() {
										ui.Box().Key("model-tab-inuse-"+tabID).
											Label(func() string {
												app.overlayRev.Get()
												return app.msgs().ModelPickerInUseDot()
											}).
											Style(
												style.Width(4),
												style.Height(4),
												style.NoShrink(true),
												style.Radius(RadiusPill),
												style.Background(style.Palette.Accent),
											)
									})
								})
								ui.Box().Style(
									style.AlignSelf(style.Stretch),
									style.Height(2),
									style.Radius(RadiusPill),
									style.Background(func() style.Color {
										app.themeRev.Get()
										if isActiveFn() {
											return style.Palette.Accent
										}
										return app.currentTheme().Transparent
									}),
								)
							})
						}
					})

				ui.Box().Style(
					style.Width(style.Fill),
					style.Height(1),
					style.Background(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
				)
			})

			// 2. Persistent Live Search Box + Live Catalog Refresh Button
			placeholderFn := func() string {
				_, _, activeTab, _, _, _, tabLabel, _ := readTabState()
				m := app.msgs()
				if activeTab == "starred" {
					return m.ModelPickerSearchStarred()
				}
				return m.ModelPickerSearchAgent(tabLabel)
			}
			// Search field (12px, 28px tall) with the catalog refresh embedded as its
			// trailing icon; its right inset is the shared popoverEdgeInset token.
			ui.Row().Key("model-picker-search-box").
				Style(
					style.Width(style.Fill),
					style.Height(28),
					style.Padding(0, popoverEdgeInset, 0, popoverEdgeInset),
					style.Gap(Space1),
					style.Radius(RadiusMD),
					style.BorderWidth(1),
					style.BorderColor(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
					style.FocusWithin(style.BorderColor(style.Palette.Accent.Alpha(0.65))),
					style.Align(style.Center),
					transitionInteractiveColors().attr(),
				).
				Children(func() {
					searchInp := ui.TextInputBase(querySig).
						Placeholder(placeholderFn).
						ReadOnly(busyFn).
						OnTextKey(func(k ui.TextKey) bool {
							busy := app.harnessSwitchInFlight || app.sessionCreateInFlight
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if busy {
									return true
								}
								app.closeModelPicker()
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								if !busy {
									curTh := app.activeThread()
									hostID := app.effectiveComposerHostID()
									if curTh != nil {
										hostID = curTh.HostID
									}
									catalog := app.harnessCatalogForHost(hostID)
									tab := app.modelPickerTab
									if tab == "" {
										curHarness := app.effectiveComposerHarness()
										if curTh != nil && curTh.Harness != "" {
											curHarness = curTh.Harness
										}
										tab = string(curHarness)
									}
									entries, _, _, _ := app.filteredModelsForPickerTab(curTh, catalog, tab, k.Text())
									if len(entries) > 0 && entries[0].Available {
										first := entries[0]
										app.modelPickerForceCloseOnSettle = false
										app.pendingRoleAccessSessionID = ""
										app.pendingRoleAccessMode = ""
										app.selectActiveThreadModel(first.Harness, first.Model.ID, first.Model.ReasoningEffort)
									}
								}
								return true
							}
							return false
						})
					searchInp.Key("model-picker-search").
						Ref(&app.modelPickerSearchHandle).
						Label(placeholderFn).
						Style(style.FontSize(12), style.Grow(1), style.MinWidth(0)).
						OnFocus(func(focused bool) {
							app.modelPickerSearchWasFocused = focused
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
							if app.harnessSwitcherErr != "" {
								app.harnessSwitcherErr = ""
								app.notifyOverlay()
							}
						})

					if app.pool != nil {
						refreshBusyFn := func() bool {
							_, _, _, _, _, _, _, rBusy := readTabState()
							return rBusy
						}
						refreshDisabledFn := func() bool {
							return busyFn() || refreshBusyFn()
						}
						refreshLabelFn := func() string {
							rBusy := refreshBusyFn()
							m := app.msgs()
							if rBusy {
								return m.ModelPickerRefreshing()
							}
							return m.ModelPickerRefresh()
						}
						refreshBtn := ui.ButtonBase().Key("model-picker-refresh").
							Group().
							Role(ui.RoleButton).
							Label(refreshLabelFn).
							Tooltip(refreshLabelFn).
							KeepFocus().
							Disabled(refreshDisabledFn).
							Style(
								style.Width(24),
								style.Height(24),
								style.Radius(RadiusSM),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
								style.When(func() bool { return !refreshDisabledFn() },
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(style.Palette.SurfaceHover)),
									style.Pressed(style.Background(style.Palette.SurfaceHover)),
								),
							)
						refreshBtn.Children(func() {
							ui.Show(func() bool {
								return refreshBusyFn() && app.shouldAnimateThinking()
							}, func() {
								turn := ui.Loop(time.Second, ui.Linear)
								ui.Icon(iconRefreshCw).Key("model-picker-refresh-icon").
									Style(
										style.Width(14),
										style.Height(14),
										style.TextColor(style.Palette.Accent),
										style.Rotate(func() float32 { return turn.Get() * 360 }),
									)
							}, func() {
								ui.Icon(iconRefreshCw).Key("model-picker-refresh-icon").
									Style(
										style.Width(14),
										style.Height(14),
										style.TextColor(func() style.Color {
											if refreshBusyFn() {
												return style.Palette.Accent
											}
											return style.Palette.TextMuted
										}),
										style.When(func() bool { return !refreshDisabledFn() && !refreshBusyFn() },
											style.GroupHover(style.TextColor(style.Palette.Text)),
										),
									)
							})
						})
						refreshBtn.OnClick(func() {
							curTh := app.activeThread()
							hostID := app.effectiveComposerHostID()
							curHarness := app.effectiveComposerHarness()
							if curTh != nil {
								hostID = curTh.HostID
								if curTh.Harness != "" {
									curHarness = curTh.Harness
								}
							}
							tab := app.modelPickerTab
							if tab == "" {
								tab = string(curHarness)
							}
							var refreshTarget protocol.HarnessKind
							if tab != "starred" {
								refreshTarget = protocol.HarnessKind(tab)
							}
							rBusy := app.refreshModelsInFlight
							if refreshTarget != "" {
								for _, hi := range app.harnessCatalogForHost(hostID) {
									if hi.Kind == refreshTarget && hi.CatalogStatus == "loading" {
										rBusy = true
										break
									}
								}
							}
							if !app.harnessSwitchInFlight && !app.sessionCreateInFlight && !rBusy {
								if refreshTarget != "" && app.autoRefreshCatalogKeys != nil {
									delete(app.autoRefreshCatalogKeys, app.resolvePoolHostID(hostID)+":"+string(refreshTarget))
								}
								app.refreshHostModelsAsync(hostID, refreshTarget, true)
							}
						})
					}
				})

			// 3. Scrollable Model List (dynamic results inside persistent scroll container)
			ui.ScrollView().Key("model-picker-scroll").
				Label(func() string {
					app.overlayRev.Get()
					return app.msgs().ModelPickerLabel()
				}).
				ScrollbarStyle(popoverScrollbarStyle(nil)).
				ScrollbarInsets(style.Pad(Space1, 0, Space1, 0)).
				Style(style.Width(style.Fill), style.MaxHeight(modelPickerListMaxH)).
				Children(func() {
					ui.Column().Style(
						style.Width(style.Fill),
						style.Gap(popoverListGap),
						style.Padding(func() style.Edges {
							_, _, activeTab, catalog, tabInfo, _, _, _ := readTabState()
							q := querySig.Get()
							entries, _, _, _ := app.filteredModelsForPickerTab(app.activeThread(), catalog, activeTab, q)
							hasStaleWarning := activeTab != "starred" && tabInfo.CatalogStatus == "error" && strings.TrimSpace(tabInfo.CatalogError) != ""
							rowH := popoverListRowH
							if modelPickerNeedsSubtitle(activeTab, entries) {
								rowH = modelPickerTwoLineRowH
							}
							listCount := len(entries)
							if hasStaleWarning {
								listCount++
							}
							rightPad := popoverListRightInset(fixedListOverflows(listCount, rowH, popoverListGap, modelPickerListMaxH))
							return style.Pad(0, rightPad, 0, 0)
						}),
					).Children(func() {
						ui.Dynamic(func() {
							app.themeRev.Get()
							hostID, curHarness, activeTab, catalog, tabInfo, tabAvailable, tabLabel, refreshBusy := readTabState()
							q := querySig.Get()
							curSpec := app.currentTheme()
							curTh := app.activeThread()
							m := app.msgs()
							busy := app.harnessSwitchInFlight || app.sessionCreateInFlight
							_, activeModel := app.resolveActiveModelInfo(curTh)
							curModelLabel := activeModel.ID
							if curTh != nil && curTh.ModelLabel != "" {
								curModelLabel = curTh.ModelLabel
							}

							entries, _, _, _ := app.filteredModelsForPickerTab(curTh, catalog, activeTab, q)
							hasStaleWarning := activeTab != "starred" && tabInfo.CatalogStatus == "error" && strings.TrimSpace(tabInfo.CatalogError) != ""
							showSubtitle := modelPickerNeedsSubtitle(activeTab, entries)
							rowH := popoverListRowH
							if showSubtitle {
								rowH = modelPickerTwoLineRowH
							}

							if activeTab != "starred" && !tabAvailable && tabInfo.CatalogStatus != "auth_required" {
								ui.Column().Style(style.Width(style.Fill), style.Padding(Space4, Space2), style.Gap(Space1), style.Align(style.Center)).Children(func() {
									ui.Text(m.HarnessStatusUnavailable()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
									ui.Text(m.ModelPickerAgentUnavailable(tabLabel)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
								})
								return
							}
							if activeTab != "starred" && len(entries) == 0 && strings.TrimSpace(q) == "" {
								switch tabInfo.CatalogStatus {
								case "loading":
									ui.Column().Key("model-picker-loading-state").
										Style(style.Width(style.Fill), style.Padding(Space4, Space2), style.Gap(Space1), style.Align(style.Center)).
										Children(func() {
											ui.Text(m.ModelPickerLoading()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent))
											ui.Text(m.ModelPickerLoadingHint(tabLabel)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
										})
									return
								case "auth_required":
									ui.Column().Key("model-picker-auth-state").
										Role(ui.RoleAlert).
										Style(style.Width(style.Fill), style.Padding(Space4, Space2), style.Gap(Space1), style.Align(style.Center)).
										Children(func() {
											ui.Text(m.ModelPickerAuthRequired()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(curSpec.BadgeWarning))
											ui.Text(m.ModelPickerAuthRequiredHint(tabLabel)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
											if app.pool != nil {
												kind := tabInfo.Kind
												ui.Button(m.ModelPickerRefresh()).Key("model-picker-auth-refresh").
													Disabled(busy || refreshBusy).Style(style.Padding(SpaceHair, Space2)).
													OnClick(func() {
														if !app.harnessSwitchInFlight && !app.sessionCreateInFlight && !app.refreshModelsInFlight {
															app.refreshHostModelsAsync(hostID, kind, true)
														}
													})
											}
										})
									return
								case "error":
									ui.Column().Key("model-picker-error-state").
										Role(ui.RoleAlert).
										Style(style.Width(style.Fill), style.Padding(Space4, Space2), style.Gap(Space1), style.Align(style.Center)).
										Children(func() {
											ui.Text(m.ModelPickerLoadError()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(curSpec.BadgeDeletion))
											if strings.TrimSpace(tabInfo.CatalogError) != "" {
												ui.Text(tabInfo.CatalogError).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted))
											}
											if app.pool != nil {
												kind := tabInfo.Kind
												ui.Button(m.ModelPickerRefresh()).Key("model-picker-err-refresh").
													Disabled(busy || refreshBusy).Style(style.Padding(SpaceHair, Space2)).
													OnClick(func() {
														if !app.harnessSwitchInFlight && !app.sessionCreateInFlight && !app.refreshModelsInFlight {
															app.refreshHostModelsAsync(hostID, kind, true)
														}
													})
											}
										})
									return
								}
							}
							if len(entries) == 0 {
								ui.Column().Style(style.Width(style.Fill), style.Padding(Space4, Space2), style.Gap(Space1), style.Align(style.Center)).Children(func() {
									qt := strings.TrimSpace(q)
									if qt != "" {
										where := m.ModelPickerWhereModels()
										if activeTab == "starred" {
											where = m.ModelPickerWhereStarred()
										}
										ui.Text(m.ModelPickerNotFound()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
										ui.Text(m.ModelPickerNotFoundHint(where, qt)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									} else if activeTab == "starred" {
										ui.Text(m.ModelPickerNoStarred()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
										ui.Text(m.ModelPickerNoStarredHint()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									} else if refreshBusy {
										ui.Text(m.ModelPickerLoading()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent))
										ui.Text(m.ModelPickerLoadingHint(tabLabel)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									} else {
										ui.Text(m.ModelPickerNoModels()).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.TextMuted))
										ui.Text(m.ModelPickerNoneToOffer(tabLabel)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
									}
								})
								return
							}
							if hasStaleWarning {
								ui.Row().Key("model-picker-stale-warning").
									Role(ui.RoleStatus).
									Style(style.Width(style.Fill), style.Padding(SpaceHair, Space2), style.Background(curSpec.BadgeWarning.Alpha(0.10)), style.Radius(RadiusSM)).
									Children(func() {
										ui.Text("⚠ "+tabInfo.CatalogError).
											Style(style.FontSize(10), style.TextColor(curSpec.BadgeWarning), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).TruncateMiddle()
									})
							}

							for _, entry := range entries {
								entry := entry
								isSelected := curHarness == entry.Harness && (curModelLabel == entry.Model.ID || strings.EqualFold(activeModel.ID, entry.Model.ID))
								rowDisabled := busy || (!entry.Available && !isSelected)
								starred := app.isModelStarred(entry.Harness, entry.Model.ID)
								rowKey := "model-opt-" + string(entry.Harness) + "-" + entry.Model.ID

								outer := ui.Row().Key(rowKey+"-wrap").
									Group().
									Style(
										style.Width(style.Fill),
										style.Height(rowH),
										style.Padding(0, popoverEdgeInset, 0, 0),
										style.Radius(itemRadius),
										style.Align(style.Center),
										style.Gap(SpaceHair),
										transitionInteractiveColors().attr(),
									)
								if isSelected {
									outer.Style(style.Background(curSpec.Tokens.MenuSelectedBg))
								} else if !rowDisabled {
									outer.Style(
										style.Hover(style.Background(style.Palette.SurfaceHover)),
										style.Pressed(style.Background(style.Palette.SurfaceHover)),
									)
								}

								outer.Children(func() {
									opt := ui.Row().Key(rowKey).
										Role(ui.RoleOption).
										Label(entry.Model.DisplayName).
										Checked(isSelected).
										Disabled(rowDisabled).
										Focusable().
										Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, Space1, 0, Space2), style.Gap(SpaceTight), style.Align(style.Center))
									if !rowDisabled {
										opt.Style(style.Cursor(style.CursorPointer))
									}
									opt.OnClick(func() {
										if !rowDisabled {
											app.modelPickerForceCloseOnSettle = false
											app.pendingRoleAccessSessionID = ""
											app.pendingRoleAccessMode = ""
											app.selectActiveThreadModel(entry.Harness, entry.Model.ID, entry.Model.ReasoningEffort)
										}
									})
									opt.Children(func() {
										// Fixed 16px leading slot: ✓ marks the model in use.
										ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
											if isSelected {
												ui.Text("✓").Style(style.FontSize(12), style.FontWeight(style.Bold), style.SingleLine(true), style.TextColor(style.Palette.Accent))
											}
										})
										logo := renderBrandLogo(protocol.ResolveModelBrand(entry.Model.ID, entry.Model.DisplayName, entry.Model.Provider, entry.Harness), 15)
										if rowDisabled {
											logo.Style(style.Opacity(0.45))
										}
										ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
											nameCol := style.Palette.Text
											if rowDisabled {
												nameCol = style.Palette.TextMuted
											}
											ui.Text(entry.Model.DisplayName).
												Style(style.FontSize(12), style.SingleLine(true), style.MinWidth(0), style.TextColor(nameCol)).TruncateMiddle()

											if !showSubtitle {
												return
											}
											sub := strings.TrimSpace(entry.Model.Provider)
											if activeTab == "starred" {
												if sub != "" {
													sub = entry.HarnessLabel + " · " + sub
												} else {
													sub = entry.HarnessLabel
												}
											}
											if sub != "" {
												ui.Text(sub).
													Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).TruncateMiddle()
											}
										})
									})

									starTip := m.ModelPickerStar()
									starIcon := iconStar
									starCol := style.Palette.TextMuted
									if starred {
										starTip = m.ModelPickerUnstar()
										starIcon = iconStarFilled
										starCol = style.Palette.Accent
									}
									// The star keeps its 24px slot (stable trailing column) and reveals
									// cleanly on hover, keyboard focus, or when the model is starred.
									starBtn := ui.ButtonBase().Key(rowKey+"-star").
										Role(ui.RoleButton).
										Label(starTip+" "+entry.Model.DisplayName).
										Tooltip(starTip).
										KeepFocus().
										Disabled(busy).
										Style(
											style.Width(24),
											style.Height(24),
											style.Radius(RadiusSM),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.NoShrink(true),
										)
									if !busy {
										starBtn.Style(
											style.Cursor(style.CursorPointer),
											style.Hover(style.Background(style.Palette.SurfaceHover)),
											style.Pressed(style.Background(style.Palette.SurfaceHover)),
										)
									}
									starBtn.Children(func() {
										ic := ui.Icon(starIcon).Style(style.Width(13), style.Height(13), style.TextColor(starCol))
										if !starred {
											ic.Style(
												style.Opacity(0),
												style.GroupHover(style.Opacity(1)),
												style.GroupFocusWithin(style.Opacity(1)),
											)
										}
									})
									starBtn.OnClick(func() {
										if !app.harnessSwitchInFlight && !app.sessionCreateInFlight {
											app.toggleStarredModel(entry.Harness, entry.Model.ID)
										}
									})
								})
							}
						})
					})
				})

			// 4. Docked EffortSlider below list. The slider always belongs to the
			// session's CURRENT model, so it only renders on the current harness tab
			// or the Starred tab (titled with the model name). Other tabs get a
			// placeholder of identical height so the upward-opening popover and its
			// tab bar never jump while browsing (signoff 1B).
			ui.Show(func() bool {
				app.overlayRev.Get()
				app.composerRev.Get()
				app.sidebarRev.Get()
				app.shellRev.Get()
				_, activeModel := app.resolveActiveModelInfo(app.activeThread())
				return len(activeModel.Efforts) > 1
			}, func() {
				ui.Box().Style(
					style.Width(style.Fill),
					style.Height(1),
					style.Margin(SpaceHair, 0),
					style.Background(func() style.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
				)
				ui.DynamicOn(func() bool {
					_, curHarness, activeTab, _, _, _, _, _ := readTabState()
					return modelPickerShowsEffortSlider(activeTab, curHarness)
				}, func(showSlider bool) {
					if showSlider {
						app.renderEffortSlider(396, 280)
					} else {
						ui.Column().Key("effort-slider-placeholder").
							Role(ui.RoleStatus).
							Style(style.Width(style.Fill), style.Height(effortSliderBlockH), style.NoShrink(true), style.Padding(0, popoverEdgeInset), style.Justify(style.Center), style.Align(style.Center)).
							Children(func() {
								ui.Text(func() string {
									app.overlayRev.Get()
									return app.msgs().ModelPickerEffortOtherTabHint()
								}).Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0), style.TextColor(style.Palette.TextMuted)).TruncateMiddle()
							})
					}
				})
			})

			// 5. Inline switching status & RoleAlert error card
			ui.Show(busyFn, func() {
				ui.Row().Key("model-picker-status").
					Role(ui.RoleStatus).
					Style(
						style.Width(style.Fill),
						style.Padding(SpaceTight, Space2),
						style.Background(style.Palette.Accent.Alpha(0.14)),
						style.Radius(itemRadius),
						transitionInlineBanner().attr(),
					).
					Children(func() {
						ui.Text(func() string {
							app.overlayRev.Get()
							return app.msgs().HarnessSwitchingStatus()
						}).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(style.Palette.Accent))
					})
			})
			ui.Show(func() bool {
				app.overlayRev.Get()
				return app.harnessSwitcherErr != ""
			}, func() {
				app.renderModelPickerErrorCard(itemRadius)
			})
		})
}

func (app *App) renderModelPickerQuickRoles() {
	type quickRolesRenderKey struct {
		rolesSig   string
		activeName string
		busy       bool
		locale     string
		themeRev   uint64
	}

	ui.DynamicOn(func() quickRolesRenderKey {
		app.overlayRev.Get()
		app.composerRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		app.settingsRev.Get()
		tRev := app.themeRev.Get()

		curTh := app.activeThread()
		hostID, curHarness, curModel, curEffort := app.activeComposerRoleTuple(curTh)
		quickRoles := protocol.QuickSelectableRoles(app.rolesForHost(hostID))
		if len(quickRoles) == 0 {
			return quickRolesRenderKey{}
		}
		activeName := ""
		if matched, ok := protocol.MatchActiveRole(quickRoles, curHarness, curModel, curEffort); ok {
			activeName = matched.Name
		}
		return quickRolesRenderKey{
			rolesSig:   rolesListSignature(quickRoles),
			activeName: activeName,
			busy:       app.harnessSwitchInFlight || app.sessionCreateInFlight,
			locale:     app.effectiveLocale(),
			themeRev:   tRev,
		}
	}, func(k quickRolesRenderKey) {
		if k.rolesSig == "" {
			return
		}
		curTh := app.activeThread()
		hostID, _, _, _ := app.activeComposerRoleTuple(curTh)
		quickRoles := protocol.QuickSelectableRoles(app.rolesForHost(hostID))
		if len(quickRoles) == 0 {
			return
		}
		curSpec := app.currentTheme()
		m := app.msgs()

		ui.Column().Key("model-picker-roles-section").
			Style(style.Width(style.Fill), style.Gap(Space1)).
			Children(func() {
				ui.Row().Key("model-picker-roles-bar").
					Style(
						style.Width(style.Fill),
						style.Padding(SpaceHair, popoverEdgeInset, SpaceHair, popoverEdgeInset),
						style.Gap(Space1),
						style.Align(style.Center),
						style.Wrap(true),
					).
					Children(func() {
						ui.Text(m.ModelPickerRolesLabel()).
							Style(
								style.FontSize(10.5),
								style.FontWeight(style.Medium),
								style.SingleLine(true),
								style.NoShrink(true),
								style.TextColor(style.Palette.TextMuted),
							)
						for _, role := range quickRoles {
							role := role
							isActive := k.activeName != "" && role.Name == k.activeName
							label := roleQuickDisplayName(m, role)
							tip := app.roleQuickTooltip(m, role)

							btn := ui.ButtonBase().Key("model-picker-role-"+role.Name).
								Role(ui.RoleButton).
								Label(label).
								Tooltip(tip).
								Checked(isActive).
								Disabled(k.busy).
								KeepFocus().
								Style(
									style.NoShrink(true),
									style.Align(style.Center),
									style.Gap(Space1),
									style.Padding(2, Space2),
									style.Radius(RadiusPill),
									style.BorderWidth(1),
									transitionInteractiveColors().attr(),
								)
							if isActive {
								btn.Style(
									style.Background(style.Palette.Accent.Alpha(0.14)),
									style.BorderColor(style.Palette.Accent.Alpha(0.55)),
								)
							} else {
								btn.Style(
									style.Background(curSpec.Tokens.TrayBg),
									style.BorderColor(curSpec.Tokens.HairlineBorder),
								)
							}
							if !k.busy {
								if isActive {
									btn.Style(
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(style.Palette.Accent.Alpha(0.22))),
										style.Pressed(style.Background(style.Palette.Accent.Alpha(0.26))),
									)
								} else {
									btn.Style(
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(style.Palette.SurfaceHover)),
										style.Pressed(style.Background(style.Palette.SurfacePressed)),
									)
								}
							}
							btn.Children(func() {
								target := role.EffectiveTarget.Normalized()
								_, modInfo, _, _ := app.resolveRoleModelDisplay(hostID, target.Harness, target.Model, false)
								brand := protocol.ResolveModelBrand(target.Model, modInfo.DisplayName, modInfo.Provider, target.Harness)
								iconCol := style.Palette.TextMuted
								if isActive {
									iconCol = style.Palette.Accent
								}
								renderBrandLogo(brand, 11).Style(style.TextColor(iconCol), style.NoShrink(true))
								txtCol := style.Palette.Text
								txtWeight := style.Medium
								if isActive {
									txtCol = style.Palette.Accent
									txtWeight = style.Semibold
								}
								ui.Text(label).Style(
									style.FontSize(11),
									style.FontWeight(txtWeight),
									style.SingleLine(true),
									style.NoShrink(true),
									style.TextColor(txtCol),
								)
							})
							btn.OnClick(func() {
								if !app.harnessSwitchInFlight && !app.sessionCreateInFlight {
									app.selectActiveThreadRole(role)
								}
							})
						}
					})

				ui.Box().Style(
					style.Width(style.Fill),
					style.Height(1),
					style.Background(curSpec.Tokens.HairlineBorder),
				)
			})
	})
}

func (app *App) renderModelPickerErrorCard(radius float32) {
	ui.Row().Key("model-picker-error").
		Role(ui.RoleAlert).
		Style(
			style.Width(style.Fill),
			style.Padding(SpaceTight, Space2),
			style.Gap(SpaceTight),
			style.Align(style.Center),
			style.BorderWidth(1),
			style.Radius(radius),
			transitionInlineBanner().attr(),
			style.Dynamic(func() style.Attr {
				app.themeRev.Get()
				curSpec := app.currentTheme()
				return style.Of(
					style.Background(curSpec.BadgeDeletion.Alpha(0.10)),
					style.BorderColor(curSpec.BadgeDeletion.Alpha(0.75)),
				)
			}),
		).
		Children(func() {
			ui.Text(func() string {
				app.overlayRev.Get()
				return "⚠ " + app.harnessSwitcherErr
			}).Style(
				style.FontSize(11),
				style.TextColor(func() style.Color {
					app.themeRev.Get()
					return app.currentTheme().BadgeDeletion
				}),
				style.Grow(1),
				style.MinWidth(0),
			)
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

func (app *App) activeEffortIndexFor(efforts []string) int {
	if len(efforts) == 0 {
		return 0
	}
	curTh := app.activeThread()
	_, activeModel := app.resolveActiveModelInfo(curTh)
	activeEffort := app.resolveEffectiveEffortFor(curTh, activeModel)
	for i, ef := range efforts {
		if strings.EqualFold(ef, activeEffort) {
			return i
		}
	}
	return 0
}

// renderEffortSlider renders the docked reasoning-effort slider for the
// session's current model. Labels sit in N equal-width cells with centered
// text, and the track is inset by half a cell on each side so every notch
// lines up with the pixel center of its label.
func (app *App) renderEffortSlider(desiredW, minW float32) {
	ui.DynamicOn(func() string {
		app.composerRev.Get()
		app.overlayRev.Get()
		app.sidebarRev.Get()
		app.shellRev.Get()
		_, activeModel := app.resolveActiveModelInfo(app.activeThread())
		if len(activeModel.Efforts) <= 1 {
			return ""
		}
		return strings.Join(activeModel.Efforts, "|")
	}, func(effortsKey string) {
		if effortsKey == "" {
			return
		}
		efforts := strings.Split(effortsKey, "|")
		stopCount := len(efforts)
		if stopCount <= 1 {
			return
		}

		disabledFn := func() bool {
			app.overlayRev.Get()
			app.composerRev.Get()
			return app.harnessSwitchInFlight || app.sessionCreateInFlight
		}
		activeEffortCol := func(spec ThemeSpec, ef string) style.Color {
			if col := effortLevelColor(spec, ef); col.IsSet() {
				return col
			}
			return style.Palette.Accent
		}
		contentWVal := func() float32 {
			innerW := modelPickerPopoverWidth(desiredW, minW) - 2*Space2
			return max(float32(80), innerW-2*popoverEdgeInset)
		}
		cellWVal := func() float32 {
			return contentWVal() / float32(stopCount)
		}

		sliderSig := ui.NewSignal(float64(app.activeEffortIndexFor(efforts)))
		hoverSig := ui.NewSignal(false)
		pressSig := ui.NewSignal(false)
		ui.Watch(func() int {
			app.composerRev.Get()
			app.overlayRev.Get()
			app.sidebarRev.Get()
			app.shellRev.Get()
			return app.activeEffortIndexFor(efforts)
		}, func(idx, _ int) {
			if int(math.Round(sliderSig.Peek())) != idx {
				sliderSig.Set(float64(idx))
			}
		})

		curIdxFn := func() int {
			idx := int(math.Round(sliderSig.Get()))
			return max(0, min(stopCount-1, idx))
		}

		ui.Column().Key("effort-slider-box").
			Style(style.Width(style.Fill), style.Height(effortSliderBlockH), style.NoShrink(true), style.Padding(Space1, popoverEdgeInset, SpaceTight, popoverEdgeInset), style.Gap(Space1)).
			Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Height(effortSliderHeaderH), style.Align(style.Center), style.Gap(Space2)).Children(func() {
					ui.Text(func() string {
						app.composerRev.Get()
						app.overlayRev.Get()
						app.sidebarRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						m := app.msgs()
						_, activeModel := app.resolveActiveModelInfo(app.activeThread())
						modelName := modelPickerDisplayName(activeModel)
						if strings.TrimSpace(modelName) != "" {
							return m.ModelPickerReasoningFor(modelName)
						}
						return m.ModelPickerReasoning()
					}).Key("effort-slider-title").
						Style(style.FontSize(11), style.SingleLine(true), style.MinWidth(0), style.Grow(1), style.TextColor(style.Palette.TextMuted)).TruncateMiddle()

					ui.Text(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.effortDisplayName(efforts[curIdxFn()])
					}).Style(
						style.FontSize(11),
						style.FontWeight(600),
						style.SingleLine(true),
						style.NoShrink(true),
						style.TextColor(func() style.Color {
							app.themeRev.Get()
							return activeEffortCol(app.currentTheme(), efforts[curIdxFn()])
						}),
					)
				})

				slider := ui.SliderBase(sliderSig, 0, float64(stopCount-1), ui.SliderOptions{Step: 1}).Key("effort-slider").
					Label(func() string {
						app.overlayRev.Get()
						app.shellRev.Get()
						app.themeRev.Get()
						return app.msgs().ModelPickerReasoning()
					}).
					Disabled(disabledFn).
					OnHover(func(in bool) { hoverSig.Set(in) }).
					OnPress(func(down bool) { pressSig.Set(down) }).
					Style(
						style.Width(func() style.Length { return style.Px(contentWVal()) }),
						style.Height(effortSliderTrackRowH),
						style.Padding(func() style.Edges { return style.Pad(0, cellWVal()/2) }),
						style.When(func() bool { return !disabledFn() }, style.Cursor(style.CursorPointer)),
					)
				slider.Draw(func(p *ui.Painter, r ui.Rect) {
					curSpec := app.currentTheme()
					trackBg := curSpec.Tokens.SliderTrackBg
					notchIdle := curSpec.Tokens.HairlineBorder
					knobCore := curSpec.Tokens.PopoverBg
					activeIdx := max(0, min(stopCount-1, int(math.Round(sliderSig.Peek()))))
					effortCol := activeEffortCol(curSpec, efforts[activeIdx])

					half := r.W / float32(stopCount) / 2
					trackX := r.X + half
					trackW := max(float32(8), r.W-2*half)
					trackH := float32(4.5)
					trackY := r.Y + (r.H-trackH)/2
					p.Fill(ui.Rect{X: trackX, Y: trackY, W: trackW, H: trackH}, trackBg, trackH/2)

					frac := float32(activeIdx) / float32(stopCount-1)
					if fillW := trackW * frac; fillW > 0 {
						p.Fill(ui.Rect{X: trackX, Y: trackY, W: fillW, H: trackH}, effortCol, trackH/2)
					}
					for i := 0; i < stopCount; i++ {
						nx := trackX + trackW*float32(i)/float32(stopCount-1)
						notchCol := notchIdle
						if i <= activeIdx {
							notchCol = knobCore.Alpha(0.85)
						}
						p.Fill(ui.Rect{X: nx - 1.75, Y: trackY + (trackH-3.5)/2, W: 3.5, H: 3.5}, notchCol, 1.75)
					}
					pressed := pressSig.Peek()
					hovered := hoverSig.Peek()
					disabled := app.harnessSwitchInFlight || app.sessionCreateInFlight
					cx := trackX + trackW*frac
					cy := r.Y + r.H/2
					thumbD := float32(14)
					if pressed && !disabled {
						thumbD = 16
					}
					if (hovered || pressed) && !disabled {
						haloD := thumbD + 6
						p.Fill(ui.Rect{X: cx - haloD/2, Y: cy - haloD/2, W: haloD, H: haloD}, effortCol.Alpha(0.18), haloD/2)
					}
					p.Fill(ui.Rect{X: cx - thumbD/2, Y: cy - thumbD/2, W: thumbD, H: thumbD}, effortCol, thumbD/2)
					innerD := float32(6)
					p.Fill(ui.Rect{X: cx - innerD/2, Y: cy - innerD/2, W: innerD, H: innerD}, knobCore, innerD/2)
				})
				ui.Effect(func() {
					sliderSig.Get()
					hoverSig.Get()
					pressSig.Get()
					app.themeRev.Get()
					slider.Repaint()
				})
				slider.OnChange(func() {
					if app.harnessSwitchInFlight || app.sessionCreateInFlight {
						return
					}
					nextIdx := int(math.Round(sliderSig.Peek()))
					nextIdx = max(0, min(stopCount-1, nextIdx))
					app.setActiveThreadEffort(app.activeThread(), efforts[nextIdx])
				})

				ui.Row().Key("effort-stops-row").
					Style(
						style.Width(func() style.Length { return style.Px(contentWVal()) }),
						style.Height(effortSliderStopsRowH),
						style.Gap(0),
					).
					Children(func() {
						for i, ef := range efforts {
							i, ef := i, ef
							lblFn := func() string {
								app.overlayRev.Get()
								app.shellRev.Get()
								app.themeRev.Get()
								return app.effortDisplayName(ef)
							}
							isCurFn := func() bool { return curIdxFn() == i }
							btn := ui.ButtonBase().Key("effort-stop-"+ef).
								Role(ui.RoleOption).
								Label(lblFn).
								Checked(isCurFn).
								Disabled(disabledFn).
								KeepFocus().
								Style(
									style.Width(func() style.Length { return style.Px(cellWVal()) }),
									style.Height(effortSliderStopsRowH),
									style.NoShrink(true),
									style.Padding(0, 0),
									style.Radius(RadiusSM),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.When(func() bool { return !disabledFn() },
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(style.Palette.SurfaceHover)),
										style.Pressed(style.Background(style.Palette.SurfaceHover)),
									),
								)
							btn.Children(func() {
								ui.Text(lblFn).Style(
									style.FontSize(11),
									style.SingleLine(true),
									style.MinWidth(0),
									style.TextColor(func() style.Color {
										if isCurFn() {
											app.themeRev.Get()
											return activeEffortCol(app.currentTheme(), ef)
										}
										return style.Palette.TextMuted
									}),
									style.FontWeight(func() style.Weight {
										if isCurFn() {
											return style.Semibold
										}
										return style.Regular
									}),
								).TruncateMiddle()
							})
							btn.OnClick(func() {
								if !app.harnessSwitchInFlight && !app.sessionCreateInFlight {
									sliderSig.Set(float64(i))
									app.setActiveThreadEffort(app.activeThread(), ef)
								}
							})
						}
					})
			})
	})
}
