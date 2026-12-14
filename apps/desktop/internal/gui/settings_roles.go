package gui

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	roleUnavailableNotConfigured     = "not_configured"
	roleUnavailableHarnessUnavail    = "harness_unavailable"
	roleUnavailableModelNotFound     = "model_not_found"
	roleUnavailableEffortUnsupported = "effort_unsupported"
)

type pendingRolesOutcome struct {
	seq       uint64
	hostID    string
	action    string // "list" | "set"
	roles     []protocol.ResolvedModelRole
	toastText string
	errText   string
}

func (app *App) initRolesSignals() {
	if app.rolesEditorNameDraft == nil {
		app.rolesEditorNameDraft = ui.NewSignal("")
	}
	if app.rolesEditorModelDraft == nil {
		app.rolesEditorModelDraft = ui.NewSignal("")
	}
	if app.rolesEditorModelQuery == nil {
		app.rolesEditorModelQuery = ui.NewSignal("")
	}
	if app.rolesEditorWhenDraft == nil {
		app.rolesEditorWhenDraft = ui.NewSignal("")
	}
	if app.rolesEditorEphemeralSig == nil {
		app.rolesEditorEphemeralSig = ui.NewSignal(false)
	}
	app.rolesEditorFallbackPick = -1
}

func (app *App) rolesAvailableHosts() []client.HostState {
	return app.effectiveHosts()
}

func (app *App) resolveRolesHostID(candidate string) string {
	hosts := app.rolesAvailableHosts()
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
	if matched := findMatch(app.rolesSelectedHostID); matched != "" {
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

func (app *App) ensureRolesSelectedHost() string {
	hid := app.resolveRolesHostID(app.rolesSelectedHostID)
	app.rolesSelectedHostID = hid
	return hid
}

func (app *App) isRolesHostLocked(hostID string) bool {
	if app == nil || app.pool == nil {
		return false
	}
	hid := app.resolveRolesHostID(hostID)
	return app.isHostConnectingOrSyncing(hid)
}

// canonicalResolvedRoles returns the 4 canonical built-in roles in stable UI order
// followed by custom roles sorted alphabetically by slug.
func canonicalResolvedRoles(raw []protocol.ResolvedModelRole) []protocol.ResolvedModelRole {
	byName := make(map[string]protocol.ResolvedModelRole, len(raw))
	for _, r := range raw {
		norm := protocol.NormalizeRoleName(r.Name)
		if norm == "" {
			continue
		}
		cp := r
		cp.Name = norm
		cp.Builtin = protocol.IsBuiltinRole(norm)
		if len(r.Fallback) > 0 {
			cp.Fallback = slices.Clone(r.Fallback)
		}
		byName[norm] = cp
	}

	builtins := protocol.BuiltinRoleNames()
	out := make([]protocol.ResolvedModelRole, 0, len(builtins)+len(byName))
	seen := make(map[string]bool, len(builtins)+len(byName))
	for _, name := range builtins {
		seen[name] = true
		if existing, ok := byName[name]; ok {
			out = append(out, existing)
			continue
		}
		out = append(out, protocol.ResolvedModelRole{
			Name:              name,
			Builtin:           true,
			Configured:        false,
			UnavailableReason: roleUnavailableNotConfigured,
			AccessMode:        protocol.DefaultRoleAccessMode(name),
			Ephemeral:         protocol.DefaultRoleEphemeral(name),
		})
	}

	var customNames []string
	for name := range byName {
		if !seen[name] {
			customNames = append(customNames, name)
		}
	}
	sort.Strings(customNames)
	for _, name := range customNames {
		out = append(out, byName[name])
	}
	return out
}

func (app *App) rolesForHost(hostID string) []protocol.ResolvedModelRole {
	hid := app.resolveRolesHostID(hostID)
	if hs, ok := app.hostStateForID(hid); ok && len(hs.Roles) > 0 {
		return canonicalResolvedRoles(hs.Roles)
	}
	if app.offlineRoles != nil {
		if cached, ok := app.offlineRoles[hid]; ok && len(cached) > 0 {
			return canonicalResolvedRoles(cached)
		}
	}
	return canonicalResolvedRoles(nil)
}

func roleConfigFromResolved(r protocol.ResolvedModelRole) protocol.ModelRoleConfig {
	ep := r.Ephemeral
	return protocol.ModelRoleConfig{
		Harness:    r.Target.Harness,
		Model:      r.Target.Model,
		Effort:     r.Target.Effort,
		AccessMode: r.AccessMode,
		When:       r.When,
		Ephemeral:  &ep,
		Fallback:   slices.Clone(r.Fallback),
	}.Normalized()
}

// buildRoleConfigMapFromResolved converts the host's resolved role list into the
// canonical atomic configuration map expected by `roles.set`, omitting unconfigured
// built-in slots that have no overrides.
func buildRoleConfigMapFromResolved(roles []protocol.ResolvedModelRole) map[string]protocol.ModelRoleConfig {
	out := make(map[string]protocol.ModelRoleConfig, len(roles))
	for _, r := range roles {
		name := protocol.NormalizeRoleName(r.Name)
		if name == "" {
			continue
		}
		cfg := roleConfigFromResolved(r)
		if protocol.IsBuiltinRole(name) {
			hasPrimary := cfg.HasTarget()
			hasOverrides := cfg.AccessMode != "" && cfg.AccessMode != protocol.DefaultRoleAccessMode(name)
			hasWhen := cfg.When != ""
			hasEphemeralOverride := cfg.EffectiveEphemeral(name) != protocol.DefaultRoleEphemeral(name)
			if !hasPrimary && !r.Configured && !hasOverrides && !hasWhen && !hasEphemeralOverride && len(cfg.Fallback) == 0 {
				continue
			}
			out[name] = cfg
			continue
		}
		if cfg.HasTarget() {
			out[name] = cfg
		}
	}
	return out
}

func (app *App) resolveOfflineRoles(hostID string, roles map[string]protocol.ModelRoleConfig) []protocol.ResolvedModelRole {
	catalog := app.harnessCatalogForHost(hostID)
	availByHarness := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(catalog))
	for _, hi := range catalog {
		availByHarness[hi.Kind] = hi
	}
	targetAvailable := func(t protocol.ModelRoleTarget) (bool, string) {
		n := t.Normalized()
		if n.Harness == "" {
			return false, roleUnavailableNotConfigured
		}
		if !protocol.IsStructuredHarness(n.Harness) {
			return false, roleUnavailableHarnessUnavail
		}
		hi, ok := availByHarness[n.Harness]
		if !ok || !hi.Available {
			return false, roleUnavailableHarnessUnavail
		}
		if (hi.CatalogStatus == "" || hi.CatalogStatus == "ready") && len(hi.Models) > 0 {
			var matched *protocol.ModelInfo
			if n.Model != "" {
				for i := range hi.Models {
					if hi.Models[i].ID == n.Model ||
						strings.EqualFold(hi.Models[i].ID, n.Model) ||
						strings.EqualFold(strings.TrimSpace(hi.Models[i].DisplayName), n.Model) {
						matched = &hi.Models[i]
						break
					}
				}
				if matched == nil {
					return false, roleUnavailableModelNotFound
				}
			} else if n.Effort != "" {
				for i := range hi.Models {
					if hi.Models[i].Default {
						matched = &hi.Models[i]
						break
					}
				}
				if matched == nil {
					matched = &hi.Models[0]
				}
			}
			if n.Effort != "" && matched != nil && len(matched.Efforts) > 0 {
				supported := false
				for _, cand := range matched.Efforts {
					if strings.EqualFold(strings.TrimSpace(cand), n.Effort) {
						supported = true
						break
					}
				}
				if !supported {
					return false, roleUnavailableEffortUnsupported
				}
			}
		}
		return true, ""
	}

	raw := make([]protocol.ResolvedModelRole, 0, len(roles)+4)
	for rawName, cfg := range roles {
		name := protocol.NormalizeRoleName(rawName)
		if name == "" {
			continue
		}
		norm := cfg.Normalized()
		primary := norm.PrimaryTarget()
		res := protocol.ResolvedModelRole{
			Name:       name,
			Builtin:    protocol.IsBuiltinRole(name),
			Configured: primary.Harness != "",
			Target:     primary,
			Fallback:   slices.Clone(norm.Fallback),
			AccessMode: norm.EffectiveAccessMode(name),
			When:       norm.When,
			Ephemeral:  norm.EffectiveEphemeral(name),
		}
		if primary.Harness == "" {
			res.UnavailableReason = roleUnavailableNotConfigured
		} else {
			if ok, reason := targetAvailable(primary); ok {
				res.EffectiveTarget = primary
				res.Available = true
			} else {
				res.UnavailableReason = reason
				for _, fb := range norm.Fallback {
					if fbOK, _ := targetAvailable(fb); fbOK {
						res.EffectiveTarget = fb
						res.FallbackUsed = true
						res.Available = true
						res.UnavailableReason = ""
						break
					}
				}
			}
		}
		raw = append(raw, res)
	}
	return canonicalResolvedRoles(raw)
}

func (app *App) roleUnavailableReasonTooltip(m locales.Messages, role protocol.ResolvedModelRole) string {
	reason := strings.TrimSpace(role.UnavailableReason)
	if reason == "" {
		return ""
	}
	_, harnessLabel := harnessMarkAndShortName(role.Target.Harness)
	if strings.TrimSpace(harnessLabel) == "" {
		harnessLabel = strings.TrimSpace(string(role.Target.Harness))
	}
	modelLabel := strings.TrimSpace(role.Target.Model)
	effortLabel := strings.TrimSpace(role.Target.Effort)
	if effortLabel != "" {
		effortLabel = app.effortDisplayName(effortLabel)
	}
	switch reason {
	case roleUnavailableNotConfigured:
		return m.SettingsRoleReasonNotConfigured()
	case roleUnavailableHarnessUnavail:
		if harnessLabel == "" {
			return m.SettingsRoleUnavailable()
		}
		return m.SettingsRoleReasonHarnessUnavailable(harnessLabel)
	case roleUnavailableModelNotFound:
		if modelLabel == "" {
			return m.SettingsRoleUnavailable()
		}
		if harnessLabel == "" {
			harnessLabel = string(role.Target.Harness)
		}
		return m.SettingsRoleReasonModelNotFound(modelLabel, harnessLabel)
	case roleUnavailableEffortUnsupported:
		if effortLabel == "" {
			return m.SettingsRoleUnavailable()
		}
		return m.SettingsRoleReasonEffortUnsupported(effortLabel)
	default:
		return reason
	}
}

func (app *App) roleCatalogEntriesForHost(hostID, query string) []modelCatalogEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	catalog := app.harnessCatalogForHost(hostID)
	entries := make([]modelCatalogEntry, 0, 32)
	for _, hi := range catalog {
		if !protocol.IsStructuredHarness(hi.Kind) {
			continue
		}
		_, shortName := harnessMarkAndShortName(hi.Kind)
		hLabel := strings.TrimSpace(hi.DisplayName)
		if hLabel == "" {
			hLabel = shortName
		}
		for _, mod := range hi.Models {
			if strings.TrimSpace(mod.ID) == "" {
				continue
			}
			if q != "" {
				hay := strings.ToLower(mod.ID + " " + mod.DisplayName + " " + mod.Provider + " " + string(hi.Kind) + " " + hLabel)
				if !strings.Contains(hay, q) {
					continue
				}
			}
			entries = append(entries, modelCatalogEntry{
				Harness:      hi.Kind,
				HarnessLabel: hLabel,
				Available:    hi.Available,
				Model:        mod,
			})
		}
	}
	return entries
}

func (app *App) roleEffortsForSelection(hostID string, harness protocol.HarnessKind, modelID string) []string {
	trimmedModel := strings.TrimSpace(modelID)
	if harness != "" && trimmedModel != "" {
		for _, hi := range app.harnessCatalogForHost(hostID) {
			if hi.Kind != harness {
				continue
			}
			for _, mod := range hi.Models {
				if mod.ID == trimmedModel || strings.EqualFold(mod.DisplayName, trimmedModel) {
					if len(mod.Efforts) > 0 {
						out := make([]string, 0, len(mod.Efforts))
						for _, ef := range mod.Efforts {
							norm := strings.ToLower(strings.TrimSpace(ef))
							if norm != "" && protocol.IsValidRoleEffort(norm) {
								out = append(out, norm)
							}
						}
						if len(out) > 0 {
							return out
						}
					}
					break
				}
			}
		}
	}
	return []string{"low", "medium", "high", "xhigh"}
}

// -----------------------------------------------------------------------------
// Async Host Roles RPC Bridge (ListRoles & SetRoles)
// -----------------------------------------------------------------------------

func (app *App) refreshHostRolesAsync(hostID string, refresh bool) {
	if app == nil {
		return
	}
	hid := app.resolveRolesHostID(hostID)
	if app.pool == nil {
		app.rolesLoading = false
		app.rolesErr = ""
		app.notifySettings()
		return
	}
	if !app.hasLivePoolHost(hid) {
		if refresh {
			app.rolesErr = app.msgs().RemoteHostDisconnectedErr()
			app.notifySettings()
		}
		return
	}
	resolvedHID := app.resolvePoolHostID(hid)
	app.rolesReqSeq++
	seq := app.rolesReqSeq
	m := app.msgs()
	app.rolesLoading = true
	if refresh {
		app.rolesErr = ""
	}
	app.notifySettings()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		roles, err := app.pool.ListRoles(ctx, resolvedHID, refresh)
		out := &pendingRolesOutcome{
			seq:    seq,
			hostID: resolvedHID,
			action: "list",
			roles:  roles,
		}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			out.errText = localizeRPCErrorWith(m, err)
		}
		app.poolMu.Lock()
		app.pendingRolesOutcome = out
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) saveHostRolesAsync(hostID string, roles map[string]protocol.ModelRoleConfig) {
	app.saveHostRolesWithToastAsync(hostID, roles, app.msgs().RolesSavedToast())
}

func (app *App) saveHostRolesWithToastAsync(
	hostID string,
	roles map[string]protocol.ModelRoleConfig,
	toastText string,
) {
	if app == nil {
		return
	}
	hid := app.resolveRolesHostID(hostID)

	normalizedMap := make(map[string]protocol.ModelRoleConfig, len(roles))
	customCount := 0
	for rawName, cfg := range roles {
		name := protocol.NormalizeRoleName(rawName)
		if err := cfg.Validate(name); err != nil {
			errText := app.localizeRPCError(err)
			app.rolesErr = errText
			app.rolesEditorErr = errText
			app.showToastError(errText)
			app.notifySettings()
			return
		}
		if !protocol.IsBuiltinRole(name) {
			customCount++
		}
		normalizedMap[name] = cfg.Normalized()
	}
	if customCount > protocol.MaxCustomRoles {
		errText := app.msgs().SettingsRoleErrMaxCustom(protocol.MaxCustomRoles)
		app.rolesErr = errText
		app.rolesEditorErr = errText
		app.showToastError(errText)
		app.notifySettings()
		return
	}

	if app.pool == nil {
		resolved := app.resolveOfflineRoles(hid, normalizedMap)
		if app.offlineRoles == nil {
			app.offlineRoles = make(map[string][]protocol.ResolvedModelRole)
		}
		app.offlineRoles[hid] = resolved
		for i := range app.hosts {
			if app.hosts[i].Host.ID == hid {
				app.hosts[i].Roles = resolved
				if app.hostMap != nil {
					app.hostMap[hid] = app.hosts[i]
				}
			}
		}
		app.rolesSaving = false
		app.rolesErr = ""
		app.closeRoleEditor()
		if toastText != "" {
			app.showToast(toastText, false)
		}
		app.notifySettings()
		return
	}

	if !app.hasLivePoolHost(hid) {
		errText := app.msgs().RemoteHostDisconnectedErr()
		app.rolesErr = errText
		app.rolesEditorErr = errText
		app.showToastError(errText)
		app.notifySettings()
		return
	}

	resolvedHID := app.resolvePoolHostID(hid)
	app.rolesReqSeq++
	seq := app.rolesReqSeq
	m := app.msgs()
	app.rolesSaving = true
	app.rolesErr = ""
	app.rolesEditorErr = ""
	app.notifySettings()

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 15*time.Second)
		defer cancel()
		updated, err := app.pool.SetRoles(ctx, resolvedHID, normalizedMap)
		out := &pendingRolesOutcome{
			seq:       seq,
			hostID:    resolvedHID,
			action:    "set",
			roles:     updated,
			toastText: toastText,
		}
		if err != nil {
			if ctx.Err() != nil && app.bgCtx.Err() != nil {
				return
			}
			out.errText = localizeRPCErrorWith(m, err)
		}
		app.poolMu.Lock()
		app.pendingRolesOutcome = out
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		app.invalidateUI()
	}()
}

func (app *App) applyPendingRolesOutcome(out *pendingRolesOutcome) {
	if app == nil || out == nil || out.seq != app.rolesReqSeq {
		return
	}
	if out.action == "list" {
		app.rolesLoading = false
	} else if out.action == "set" {
		app.rolesSaving = false
	}
	if out.errText != "" {
		app.rolesErr = out.errText
		if out.action == "set" {
			app.rolesEditorErr = out.errText
			app.showToastError(out.errText)
		}
		return
	}
	app.rolesErr = ""
	if out.action == "set" {
		app.closeRoleEditor()
		if out.toastText != "" {
			app.showToast(out.toastText, false)
		}
	}
}

// -----------------------------------------------------------------------------
// Role Editor State Mutations
// -----------------------------------------------------------------------------

func (app *App) closeRoleEditor() {
	app.rolesEditorOpen = false
	app.rolesEditorIsNew = false
	app.rolesEditorName = ""
	app.rolesEditorHarness = ""
	app.rolesEditorModel = ""
	app.rolesEditorEffort = ""
	app.rolesEditorAccessMode = ""
	app.rolesEditorEphemeral = false
	app.rolesEditorFallbacks = nil
	app.rolesEditorModelPicker = false
	app.rolesEditorFallbackPick = -1
	app.rolesEditorErr = ""
	if app.rolesEditorModelQuery != nil {
		app.rolesEditorModelQuery.Set("")
	}
}

func (app *App) openRoleEditorForRole(role protocol.ResolvedModelRole) {
	app.initRolesSignals()
	normName := protocol.NormalizeRoleName(role.Name)
	app.rolesEditorOpen = true
	app.rolesEditorIsNew = false
	app.rolesEditorName = normName
	app.rolesEditorNameDraft.Set(normName)
	app.rolesEditorHarness = role.Target.Harness
	app.rolesEditorModel = strings.TrimSpace(role.Target.Model)
	app.rolesEditorModelDraft.Set(app.rolesEditorModel)
	app.rolesEditorModelQuery.Set("")
	app.rolesEditorModelPicker = false
	app.rolesEditorEffort = strings.ToLower(strings.TrimSpace(role.Target.Effort))
	app.rolesEditorAccessMode = role.AccessMode
	app.rolesEditorWhenDraft.Set(strings.TrimSpace(role.When))
	app.rolesEditorEphemeral = role.Ephemeral
	app.rolesEditorEphemeralSig.Set(role.Ephemeral)
	app.rolesEditorFallbacks = slices.Clone(role.Fallback)
	app.rolesEditorFallbackPick = -1
	app.rolesEditorErr = ""
	app.notifySettings()
}

func (app *App) openNewCustomRoleEditor() {
	app.initRolesSignals()
	app.rolesEditorOpen = true
	app.rolesEditorIsNew = true
	app.rolesEditorName = ""
	app.rolesEditorNameDraft.Set("")
	app.rolesEditorHarness = ""
	app.rolesEditorModel = ""
	app.rolesEditorModelDraft.Set("")
	app.rolesEditorModelQuery.Set("")
	app.rolesEditorModelPicker = true
	app.rolesEditorEffort = ""
	app.rolesEditorAccessMode = ""
	app.rolesEditorWhenDraft.Set("")
	app.rolesEditorEphemeral = true
	app.rolesEditorEphemeralSig.Set(true)
	app.rolesEditorFallbacks = nil
	app.rolesEditorFallbackPick = -1
	app.rolesEditorErr = ""
	app.notifySettings()
}

func (app *App) selectRoleEditorCatalogModel(hostID string, entry modelCatalogEntry) {
	app.rolesEditorHarness = entry.Harness
	app.rolesEditorModel = strings.TrimSpace(entry.Model.ID)
	ensureString(&app.rolesEditorModelDraft).Set(app.rolesEditorModel)
	app.rolesEditorModelPicker = false
	app.rolesEditorErr = ""
	if app.rolesEditorEffort != "" {
		allowed := app.roleEffortsForSelection(hostID, app.rolesEditorHarness, app.rolesEditorModel)
		if !slices.Contains(allowed, app.rolesEditorEffort) {
			app.rolesEditorEffort = ""
		}
	}
	app.notifySettings()
}

func (app *App) selectRoleEditorFallbackCatalogModel(idx int, entry modelCatalogEntry) {
	if idx < 0 || idx >= len(app.rolesEditorFallbacks) {
		return
	}
	app.rolesEditorFallbacks[idx].Harness = entry.Harness
	app.rolesEditorFallbacks[idx].Model = strings.TrimSpace(entry.Model.ID)
	app.rolesEditorFallbackPick = -1
	app.rolesEditorErr = ""
	app.notifySettings()
}

func (app *App) submitRoleEditorSave(hostID string) bool {
	if app == nil || app.rolesSaving {
		return false
	}
	hid := app.resolveRolesHostID(hostID)
	m := app.msgs()

	roleName := protocol.NormalizeRoleName(app.rolesEditorName)
	if app.rolesEditorIsNew {
		roleName = protocol.NormalizeRoleName(ensureString(&app.rolesEditorNameDraft).Peek())
	}
	if err := protocol.ValidateRoleName(roleName); err != nil {
		app.rolesEditorErr = app.localizeRPCError(err)
		app.notifySettings()
		return false
	}

	existing := app.rolesForHost(hid)
	if app.rolesEditorIsNew {
		customCount := 0
		for _, r := range existing {
			if r.Name == roleName {
				app.rolesEditorErr = m.SettingsRoleErrDuplicateName(roleName)
				app.notifySettings()
				return false
			}
			if !r.Builtin {
				customCount++
			}
		}
		if customCount >= protocol.MaxCustomRoles {
			app.rolesEditorErr = m.SettingsRoleErrMaxCustom(protocol.MaxCustomRoles)
			app.notifySettings()
			return false
		}
	}

	modelID := strings.TrimSpace(ensureString(&app.rolesEditorModelDraft).Peek())
	harness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(app.rolesEditorHarness))))
	if !protocol.IsBuiltinRole(roleName) && harness == "" {
		app.rolesEditorErr = m.SettingsRoleErrCustomTargetRequired()
		app.notifySettings()
		return false
	}

	whenText := strings.TrimSpace(ensureString(&app.rolesEditorWhenDraft).Peek())
	if utf8.RuneCountInString(whenText) > protocol.MaxRoleWhenRunes {
		runes := []rune(whenText)
		whenText = strings.TrimSpace(string(runes[:protocol.MaxRoleWhenRunes]))
	}
	ephemeral := ensureBool(&app.rolesEditorEphemeralSig).Peek()
	app.rolesEditorEphemeral = ephemeral

	cleanFallbacks := make([]protocol.ModelRoleTarget, 0, len(app.rolesEditorFallbacks))
	for _, fb := range app.rolesEditorFallbacks {
		n := fb.Normalized()
		if n.Harness == "" && n.Model == "" && n.Effort == "" {
			continue
		}
		cleanFallbacks = append(cleanFallbacks, n)
	}

	cfg := protocol.ModelRoleConfig{
		Harness:    harness,
		Model:      modelID,
		Effort:     strings.ToLower(strings.TrimSpace(app.rolesEditorEffort)),
		AccessMode: app.rolesEditorAccessMode,
		When:       whenText,
		Ephemeral:  &ephemeral,
		Fallback:   cleanFallbacks,
	}.Normalized()

	if err := cfg.Validate(roleName); err != nil {
		app.rolesEditorErr = app.localizeRPCError(err)
		app.notifySettings()
		return false
	}

	nextMap := buildRoleConfigMapFromResolved(existing)
	nextMap[roleName] = cfg
	app.saveHostRolesAsync(hid, nextMap)
	return true
}

func (app *App) clearBuiltinRole(hostID, roleName string) {
	if app == nil || app.rolesSaving {
		return
	}
	normName := protocol.NormalizeRoleName(roleName)
	if !protocol.IsBuiltinRole(normName) {
		return
	}
	hid := app.resolveRolesHostID(hostID)
	nextMap := buildRoleConfigMapFromResolved(app.rolesForHost(hid))
	delete(nextMap, normName)
	app.saveHostRolesWithToastAsync(hid, nextMap, app.msgs().RolesClearedToast(normName))
}

func (app *App) deleteCustomRole(hostID, roleName string) {
	if app == nil || app.rolesSaving {
		return
	}
	normName := protocol.NormalizeRoleName(roleName)
	if normName == "" || protocol.IsBuiltinRole(normName) {
		return
	}
	hid := app.resolveRolesHostID(hostID)
	nextMap := buildRoleConfigMapFromResolved(app.rolesForHost(hid))
	delete(nextMap, normName)
	app.saveHostRolesWithToastAsync(hid, nextMap, app.msgs().RolesDeletedToast(normName))
}

// -----------------------------------------------------------------------------
// Page: Settings -> Model Roles
// -----------------------------------------------------------------------------

func localizedBuiltinRoleCopy(m locales.Messages, name string) (title, desc string) {
	switch protocol.NormalizeRoleName(name) {
	case protocol.BuiltinRoleDefault:
		return m.SettingsRoleTitleDefault(), m.SettingsRoleDescDefault()
	case protocol.BuiltinRoleFast:
		return m.SettingsRoleTitleFast(), m.SettingsRoleDescFast()
	case protocol.BuiltinRoleReview:
		return m.SettingsRoleTitleReview(), m.SettingsRoleDescReview()
	case protocol.BuiltinRolePlan:
		return m.SettingsRoleTitlePlan(), m.SettingsRoleDescPlan()
	default:
		return name, ""
	}
}

func localizedRoleAccessLabel(m locales.Messages, mode protocol.AccessMode) string {
	switch mode {
	case protocol.AccessPlan:
		return m.ComposerPlanShort()
	case protocol.AccessAsk:
		return m.ComposerAccessSupervised()
	case protocol.AccessAutoEdit:
		return m.ComposerAccessEdits()
	case protocol.AccessFullAuto:
		return m.ComposerAccessFull()
	default:
		return m.SettingsRoleEditorAccessDefault()
	}
}

type rolesSectionRenderKey struct {
	hostID       string
	rolesSig     string
	editorOpen   bool
	editorIsNew  bool
	editorName   string
	editorHar    protocol.HarnessKind
	editorModel  string
	editorEff    string
	editorAcc    protocol.AccessMode
	editorPicker bool
	editorFbPick int
	editorFbSig  string
	editorErr    string
	saving       bool
	loading      bool
	locked       bool
	locale       string
	themeRev     uint64
}

func rolesListSignature(roles []protocol.ResolvedModelRole) string {
	var b strings.Builder
	for _, r := range roles {
		fmt.Fprintf(&b, "%s:%v:%v:%s/%s/%s:%s/%s/%s:%v:%v:%s:%s:%s:%v:%d|",
			r.Name, r.Builtin, r.Configured,
			r.Target.Harness, r.Target.Model, r.Target.Effort,
			r.EffectiveTarget.Harness, r.EffectiveTarget.Model, r.EffectiveTarget.Effort,
			r.FallbackUsed, r.Available, r.UnavailableReason,
			r.AccessMode, r.When, r.Ephemeral, len(r.Fallback),
		)
	}
	return b.String()
}

func roleFallbacksSignature(fbs []protocol.ModelRoleTarget) string {
	if len(fbs) == 0 {
		return ""
	}
	var b strings.Builder
	for _, fb := range fbs {
		fmt.Fprintf(&b, "%s/%s/%s|", fb.Harness, fb.Model, fb.Effort)
	}
	return b.String()
}

func (app *App) renderSettingsRolesPage(_ ThemeSpec) {
	m := app.msgs()

	// Escape closes the inline role editor cleanly without closing Settings.
	ui.Show(func() bool {
		app.settingsRev.Get()
		return app.rolesEditorOpen
	}, func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			app.closeRoleEditor()
			app.notifySettings()
		})
	})

	// 1. Page Header with Refresh + Add Role actions
	renderSettingsPageHeader(m.SettingsPageRoles(), m.SettingsPageRolesDesc(), func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(SpaceTight), s.NoShrink(true)).Children(func() {
			refreshDisabled := func() bool {
				app.settingsRev.Get()
				app.shellRev.Get()
				hid := app.resolveRolesHostID(app.rolesSelectedHostID)
				return app.rolesLoading || app.rolesSaving || app.isRolesHostLocked(hid)
			}
			refreshBtn := ui.ButtonBase().Key("btn-roles-refresh").
				Group().
				Label(m.SettingsRolesRefreshBtn()).
				Tooltip(m.SettingsRolesRefreshBtn()).
				KeepFocus().
				Disabled(refreshDisabled).
				Style(
					s.NoShrink(true),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(SpaceTight),
					s.Padding(SpaceTight, Space3),
					s.Radius(RadiusLG),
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
			refreshBtn.Children(func() {
				ui.Icon(iconRefreshCw).Style(
					s.Width(13),
					s.Height(13),
					s.TextColor(s.Palette.TextMuted),
					s.GroupHover(s.TextColor(s.Palette.Text)),
				)
				ui.Text(m.SettingsRolesRefreshBtn()).Style(
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Text),
				)
			})
			refreshBtn.OnClick(func() {
				hid := app.ensureRolesSelectedHost()
				if !app.rolesLoading && !app.rolesSaving && !app.isRolesHostLocked(hid) {
					app.refreshHostRolesAsync(hid, true)
				}
			})

			ui.PrimaryButton(m.SettingsRolesAddBtn()).Key("btn-roles-add-custom").
				Disabled(func() bool {
					app.settingsRev.Get()
					app.shellRev.Get()
					hid := app.resolveRolesHostID(app.rolesSelectedHostID)
					if app.rolesSaving || app.isRolesHostLocked(hid) {
						return true
					}
					customCnt := 0
					for _, r := range app.rolesForHost(hid) {
						if !r.Builtin {
							customCnt++
						}
					}
					return customCnt >= protocol.MaxCustomRoles
				}).
				Style(s.Padding(SpaceTight, Space3)).
				OnClick(func() {
					app.ensureRolesSelectedHost()
					app.openNewCustomRoleEditor()
				})
		})
	})

	// 2. Host Selector (shown whenever multiple hosts are configured)
	type rolesHostBarKey struct {
		sig        string
		selectedID string
		themeRev   uint64
	}
	ui.DynamicOn(func() rolesHostBarKey {
		app.settingsRev.Get()
		app.shellRev.Get()
		tRev := app.themeRev.Get()
		hosts := app.rolesAvailableHosts()
		var b strings.Builder
		for _, hs := range hosts {
			fmt.Fprintf(&b, "%s:%s:%s|", hs.Host.ID, hs.Host.Name, hs.Phase)
		}
		return rolesHostBarKey{
			sig:        b.String(),
			selectedID: app.resolveRolesHostID(app.rolesSelectedHostID),
			themeRev:   tRev,
		}
	}, func(hk rolesHostBarKey) {
		hosts := app.rolesAvailableHosts()
		if len(hosts) <= 1 {
			return
		}
		spec := app.currentTheme()
		ui.Row().Key("roles-host-selector").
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
					btn := ui.ButtonBase().Key("btn-roles-host-" + hs.Host.ID).
						Role(ui.RoleRadio).
						Checked(func() bool {
							app.settingsRev.Get()
							return app.resolveRolesHostID(app.rolesSelectedHostID) == hs.Host.ID
						}).
						Label(hs.Host.Name).
						KeepFocus().
						Style(
							s.Padding(Space1, SpaceSnug),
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
						if app.rolesSelectedHostID != hs.Host.ID {
							app.rolesSelectedHostID = hs.Host.ID
							app.rolesErr = ""
							app.closeRoleEditor()
							app.refreshHostRolesAsync(hs.Host.ID, false)
							app.notifySettings()
						}
					})
				}
			})
	})

	// 3. Page-level error banner
	ui.Show(func() bool {
		app.settingsRev.Get()
		return strings.TrimSpace(app.rolesErr) != "" && !app.rolesEditorOpen
	}, func() {
		ui.Row().Key("roles-page-error").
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
						s.BorderColor(spec.Tokens.StatusFailed.Alpha(0.42)),
					)
				}),
			).
			Children(func() {
				ui.Text(func() string {
					app.settingsRev.Get()
					return app.rolesErr
				}).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
			})
	})

	// 4. Built-in Roles & Custom Roles sections
	resolveSectionKey := func() rolesSectionRenderKey {
		app.settingsRev.Get()
		app.shellRev.Get()
		tRev := app.themeRev.Get()
		hid := app.resolveRolesHostID(app.rolesSelectedHostID)
		roles := app.rolesForHost(hid)
		return rolesSectionRenderKey{
			hostID:       hid,
			rolesSig:     rolesListSignature(roles),
			editorOpen:   app.rolesEditorOpen,
			editorIsNew:  app.rolesEditorIsNew,
			editorName:   app.rolesEditorName,
			editorHar:    app.rolesEditorHarness,
			editorModel:  app.rolesEditorModel,
			editorEff:    app.rolesEditorEffort,
			editorAcc:    app.rolesEditorAccessMode,
			editorPicker: app.rolesEditorModelPicker,
			editorFbPick: app.rolesEditorFallbackPick,
			editorFbSig:  roleFallbacksSignature(app.rolesEditorFallbacks),
			editorErr:    app.rolesEditorErr,
			saving:       app.rolesSaving,
			loading:      app.rolesLoading,
			locked:       app.isRolesHostLocked(hid),
			locale:       app.effectiveLocale(),
			themeRev:     tRev,
		}
	}

	ui.DynamicOn(resolveSectionKey, func(k rolesSectionRenderKey) {
		spec := app.currentTheme()
		curMsgs := app.msgs()
		allRoles := app.rolesForHost(k.hostID)
		var builtinRoles, customRoles []protocol.ResolvedModelRole
		for _, r := range allRoles {
			if r.Builtin {
				builtinRoles = append(builtinRoles, r)
			} else {
				customRoles = append(customRoles, r)
			}
		}

		// Built-in Roles group (4 canonical slots: default, fast, review, plan)
		renderSettingsSection("roles-builtin", curMsgs.SettingsRolesSecBuiltin(), curMsgs.SettingsRolesSecBuiltinHint(), func() {
			renderSettingsGroup("roles-builtin", func() {
				for i, role := range builtinRoles {
					if i > 0 {
						renderSettingsRule()
					}
					app.renderRoleListRow(spec, curMsgs, k.hostID, role, k.locked || k.saving)
					if k.editorOpen && !k.editorIsNew && k.editorName == role.Name {
						renderSettingsRule()
						app.renderRoleInlineEditor(spec, curMsgs, k.hostID, role)
					}
				}
			})
		})

		// Custom Roles group
		renderSettingsSection("roles-custom", curMsgs.SettingsRolesSecCustom(), curMsgs.SettingsRolesSecCustomHint(), func() {
			renderSettingsGroup("roles-custom", func() {
				if len(customRoles) == 0 && !(k.editorOpen && k.editorIsNew) {
					ui.Row().Key("roles-custom-empty").
						Style(s.Width(s.Fill), s.Padding(Space3, Space4), s.Align(s.Center), s.Gap(Space3), s.Wrap(true)).
						Children(func() {
							ui.Text(curMsgs.SettingsRolesCustomEmpty()).
								Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(180))
							ui.Button(curMsgs.SettingsRolesAddBtn()).Key("btn-roles-custom-empty-add").
								Disabled(k.locked || k.saving).
								KeepFocus().
								Style(s.Padding(4, 10)).
								OnClick(func() {
									app.ensureRolesSelectedHost()
									app.openNewCustomRoleEditor()
								})
						})
					return
				}

				for i, role := range customRoles {
					if i > 0 {
						renderSettingsRule()
					}
					app.renderRoleListRow(spec, curMsgs, k.hostID, role, k.locked || k.saving)
					if k.editorOpen && !k.editorIsNew && k.editorName == role.Name {
						renderSettingsRule()
						app.renderRoleInlineEditor(spec, curMsgs, k.hostID, role)
					}
				}

				if k.editorOpen && k.editorIsNew {
					if len(customRoles) > 0 {
						renderSettingsRule()
					}
					app.renderRoleInlineEditor(spec, curMsgs, k.hostID, protocol.ResolvedModelRole{
						Builtin:   false,
						Ephemeral: true,
					})
				}
			})
		})
	})
}

func (app *App) renderRoleListRow(
	spec ThemeSpec,
	m locales.Messages,
	hostID string,
	role protocol.ResolvedModelRole,
	disabled bool,
) {
	title := role.Name
	desc := strings.TrimSpace(role.When)
	if role.Builtin {
		bt, bd := localizedBuiltinRoleCopy(m, role.Name)
		title = bt
		if desc == "" {
			desc = bd
		}
	}

	isEditing := app.rolesEditorOpen && !app.rolesEditorIsNew && app.rolesEditorName == role.Name

	displayTarget := role.Target
	if role.EffectiveTarget.Harness != "" {
		displayTarget = role.EffectiveTarget
	}
	hasBinding := role.Configured && displayTarget.Harness != ""

	var metaTags []string
	if role.AccessMode != "" {
		metaTags = append(metaTags, localizedRoleAccessLabel(m, role.AccessMode))
	}
	if role.Ephemeral {
		metaTags = append(metaTags, m.SettingsRoleBadgeEphemeral())
	}

	ui.Row().Key("settings-role-row-"+role.Name).
		Style(
			s.Width(s.Fill),
			s.MinHeight(56),
			s.Padding(Space3, Space4),
			s.Gap(Space3),
			s.Align(s.Center),
			s.Wrap(true),
			func() s.Attr {
				if isEditing {
					return s.Background(s.Palette.SurfaceHover.Alpha(0.55))
				}
				return s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.35)))
			}(),
		).
		Children(func() {
			// Left column: Title + slug + tags + one-line description
			ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(SpaceHair+1)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(SpaceTight), s.Wrap(true)).Children(func() {
					ui.Text(title).Style(
						s.FontSize(13),
						s.FontWeight(s.Bold),
						s.TextColor(s.Palette.Text),
					)
					if role.Builtin {
						ui.Text(role.Name).Style(
							s.Font("monospace"),
							s.FontSize(10.5),
							s.TextColor(s.Palette.TextMuted),
							s.Background(spec.Tokens.TrayBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
							s.Padding(1, SpaceTight),
							s.Radius(RadiusSM),
						)
					}
					if len(metaTags) > 0 {
						ui.Text(strings.Join(metaTags, " · ")).Style(
							s.FontSize(11),
							s.TextColor(s.Palette.TextMuted),
						)
					}
				})
				if desc != "" {
					ui.Text(desc).Style(
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
					)
				}
			})

			// Right column: Current binding readout + status badge + edit/delete actions
			ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
				if hasBinding {
					_, hLabel := harnessMarkAndShortName(displayTarget.Harness)
					modelText := strings.TrimSpace(displayTarget.Model)
					if modelText == "" {
						modelText = hLabel
					}
					ui.Row().Key("role-binding-"+role.Name).
						Style(
							s.Align(s.Center),
							s.Gap(Space1),
							s.Padding(Space1-1, Space2),
							s.Radius(RadiusMD),
							s.Background(spec.Tokens.TrayBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							renderBrandLogo(protocol.ResolveHarnessBrand(displayTarget.Harness), 14).
								Label(hLabel).
								Tooltip(hLabel).
								Style(s.TextColor(s.Palette.Text))
							ui.Text(modelText).Style(
								s.Font("monospace"),
								s.FontSize(11.5),
								s.SingleLine(true),
								s.MaxWidth(200),
								s.TextColor(s.Palette.Text),
							).TruncateMiddle().Tooltip(hLabel + " · " + modelText)
							if ef := strings.TrimSpace(displayTarget.Effort); ef != "" {
								ui.Text(app.effortDisplayName(ef)).Style(
									s.FontSize(10.5),
									s.FontWeight(s.Medium),
									s.SingleLine(true),
									s.TextColor(effortLevelColor(spec, ef)),
								)
							}
						})

					if role.FallbackUsed {
						_, effLabel := harnessMarkAndShortName(role.EffectiveTarget.Harness)
						ui.Text(m.SettingsRoleFallbackActive(effLabel)).
							Key("role-status-fallback-"+role.Name).
							Style(
								s.FontSize(10.5),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.TextColor(spec.BadgeWarning),
								s.Background(spec.BadgeWarning.Alpha(0.14)),
								s.Padding(2, SpaceTight),
								s.Radius(RadiusPill),
							)
					} else if !role.Available {
						tip := app.roleUnavailableReasonTooltip(m, role)
						badge := ui.Text(m.SettingsRoleUnavailable()).
							Key("role-status-unavail-"+role.Name).
							Style(
								s.FontSize(10.5),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.TextColor(spec.Tokens.StatusFailed),
								s.Background(spec.Tokens.StatusFailed.Alpha(0.12)),
								s.Padding(2, SpaceTight),
								s.Radius(RadiusPill),
							)
						if tip != "" {
							badge.Tooltip(tip)
						}
					}
				} else {
					ui.Text(m.SettingsRoleUnconfigured()).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}

				editLabel := m.SettingsRoleEditBtn()
				if !hasBinding {
					editLabel = m.SettingsRoleConfigureBtn()
				}
				if isEditing {
					editLabel = m.SettingsRoleCancelBtn()
				}
				ui.Button(editLabel).Key("btn-role-edit-" + role.Name).
					Disabled(disabled).
					KeepFocus().
					Style(s.Padding(4, 10)).
					OnClick(func() {
						if isEditing {
							app.closeRoleEditor()
							app.notifySettings()
							return
						}
						app.openRoleEditorForRole(role)
					})

				if !role.Builtin {
					ui.Button(m.SettingsRoleDeleteBtn()).Key("btn-role-delete-" + role.Name).
						Disabled(disabled).
						KeepFocus().
						Style(s.Padding(4, 10)).
						OnClick(func() {
							app.deleteCustomRole(hostID, role.Name)
						})
				}
			})
		})
}

func (app *App) renderRoleInlineEditor(
	spec ThemeSpec,
	m locales.Messages,
	hostID string,
	role protocol.ResolvedModelRole,
) {
	isNew := app.rolesEditorIsNew
	efforts := app.roleEffortsForSelection(hostID, app.rolesEditorHarness, app.rolesEditorModel)
	effortOpts := make([]segmentedOption, 0, len(efforts)+1)
	effortOpts = append(effortOpts, segmentedOption{ID: "", Label: m.SettingsRoleEditorEffortDefault()})
	for _, ef := range efforts {
		effortOpts = append(effortOpts, segmentedOption{ID: ef, Label: app.effortDisplayName(ef)})
	}

	accessOpts := []segmentedOption{
		{ID: "", Label: m.SettingsRoleEditorAccessDefault()},
		{ID: string(protocol.AccessPlan), Label: m.ComposerPlanShort()},
		{ID: string(protocol.AccessAsk), Label: m.ComposerAccessSupervised()},
		{ID: string(protocol.AccessAutoEdit), Label: m.ComposerAccessEdits()},
		{ID: string(protocol.AccessFullAuto), Label: m.ComposerAccessFull()},
	}

	harnessOpts := make([]segmentedOption, 0, len(structuredHarnesses))
	for _, hk := range structuredHarnesses {
		_, shortName := harnessMarkAndShortName(hk)
		harnessOpts = append(harnessOpts, segmentedOption{ID: string(hk), Label: shortName})
	}

	ui.Column().Key("roles-inline-editor").
		Style(
			s.Width(s.Fill),
			s.Padding(Space3, Space4),
			s.Gap(Space3),
			s.Background(spec.Tokens.TrayBg),
			transitionDisclosureBody().attr(),
		).
		Children(func() {
			// 1. Custom Role Slug input (only when creating a new custom role)
			if isNew {
				ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
					ui.Text(m.SettingsRoleEditorNameLabel()).Style(
						s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
					)
					ui.TextInput(app.rolesEditorNameDraft).
						Placeholder(m.SettingsRoleEditorNamePlaceholder()).
						Key("roles-editor-name-input").
						Label(m.SettingsRoleEditorNameLabel()).
						Style(s.Width(s.Fill), s.MaxWidth(320))
					ui.Text(m.SettingsRoleEditorNameHint()).Style(
						s.FontSize(11), s.TextColor(s.Palette.TextMuted),
					)
				})
			}

			// 2. Primary Model & Harness selection (cross-harness catalog + direct harness/manual fallback)
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space2)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
					ui.Text(m.SettingsRoleEditorModelLabel()).Style(
						s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.Grow(1),
					)
					pickerBtnLabel := m.SettingsRoleEditorPickModelBtn()
					if app.rolesEditorModelPicker {
						pickerBtnLabel = m.SettingsRoleEditorHidePickerBtn()
					}
					ui.Button(pickerBtnLabel).Key("btn-role-primary-picker").
						KeepFocus().
						Style(s.Padding(4, 10)).
						OnClick(func() {
							app.rolesEditorModelPicker = !app.rolesEditorModelPicker
							if app.rolesEditorModelPicker {
								app.rolesEditorFallbackPick = -1
								app.rolesEditorModelQuery.Set("")
							}
							app.notifySettings()
						})
				})

				// Direct harness selection bar
				renderSegmentedControl("role-editor-harness", harnessOpts, func() string {
					app.settingsRev.Get()
					return string(app.rolesEditorHarness)
				}, func(next string) {
					app.rolesEditorHarness = protocol.HarnessKind(next)
					app.rolesEditorErr = ""
					app.notifySettings()
				})

				// Manual model ID input (synced automatically when picking from catalog)
				ui.TextInput(app.rolesEditorModelDraft).
					Placeholder(m.SettingsRoleEditorManualModelPlaceholder()).
					Key("roles-editor-model-input").
					Label(m.SettingsRoleEditorModelLabel()).
					OnChange(func() {
						app.rolesEditorModel = strings.TrimSpace(app.rolesEditorModelDraft.Peek())
					}).
					Style(s.Width(s.Fill))

				// Cross-harness aggregated catalog picker (when toggled open)
				if app.rolesEditorModelPicker {
					app.renderRoleCatalogPickerPanel(spec, m, hostID, "primary", func(entry modelCatalogEntry) {
						app.selectRoleEditorCatalogModel(hostID, entry)
					})
				}
			})

			// 3. Reasoning Effort selector
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
				ui.Text(m.SettingsRoleEditorEffortLabel()).Style(
					s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
				)
				renderSegmentedControl("role-editor-effort", effortOpts, func() string {
					app.settingsRev.Get()
					return app.rolesEditorEffort
				}, func(next string) {
					app.rolesEditorEffort = next
					app.notifySettings()
				})
			})

			// 4. Access Mode selector
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
				ui.Text(m.SettingsRoleEditorAccessLabel()).Style(
					s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
				)
				renderSegmentedControl("role-editor-access", accessOpts, func() string {
					app.settingsRev.Get()
					return string(app.rolesEditorAccessMode)
				}, func(next string) {
					app.rolesEditorAccessMode = protocol.AccessMode(next)
					app.notifySettings()
				})
			})

			// 5. Ephemeral subagent lifecycle switch
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space3), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(200), s.Gap(SpaceHair)).Children(func() {
					ui.Text(m.SettingsRoleEditorEphemeralLabel()).Style(
						s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
					)
					ui.Text(m.SettingsRoleEditorEphemeralDesc()).Style(
						s.FontSize(11.5), s.TextColor(s.Palette.TextMuted),
					)
				})
				ui.Switch(app.rolesEditorEphemeralSig, "").Key("switch-role-editor-ephemeral").
					Label(m.SettingsRoleEditorEphemeralLabel()).
					OnChange(func() {
						app.rolesEditorEphemeral = app.rolesEditorEphemeralSig.Peek()
					})
			})

			// 6. Routing Hint (`when`, <= 160 runes)
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
				ui.Text(m.SettingsRoleEditorWhenLabel()).Style(
					s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
				)
				ui.TextInput(app.rolesEditorWhenDraft).
					Placeholder(m.SettingsRoleEditorWhenPlaceholder()).
					Key("roles-editor-when-input").
					Label(m.SettingsRoleEditorWhenLabel()).
					Style(s.Width(s.Fill))
			})

			// 7. Fallback Targets (0..4)
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space2)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
					ui.Text(m.SettingsRoleEditorFallbacksLabel()).Style(
						s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.Grow(1),
					)
					if len(app.rolesEditorFallbacks) < protocol.MaxRoleFallbacks {
						ui.Button(m.SettingsRoleEditorFallbackAddBtn()).Key("btn-role-fallback-add").
							KeepFocus().
							Style(s.Padding(3, 9)).
							OnClick(func() {
								nextIdx := len(app.rolesEditorFallbacks)
								app.rolesEditorFallbacks = append(app.rolesEditorFallbacks, protocol.ModelRoleTarget{})
								app.rolesEditorModelPicker = false
								app.rolesEditorFallbackPick = nextIdx
								app.rolesEditorModelQuery.Set("")
								app.notifySettings()
							})
					}
				})

				if len(app.rolesEditorFallbacks) == 0 {
					ui.Text(m.SettingsRoleEditorFallbackEmpty()).Style(
						s.FontSize(11.5), s.TextColor(s.Palette.TextMuted),
					)
				} else {
					for fi, fb := range app.rolesEditorFallbacks {
						fi, fb := fi, fb
						app.renderRoleFallbackSlotRow(spec, m, hostID, fi, fb)
					}
				}
			})

			// 8. Validation / Save error banner
			if strings.TrimSpace(app.rolesEditorErr) != "" {
				ui.Text(app.rolesEditorErr).
					Key("roles-editor-error").
					Role(ui.RoleAlert).
					Style(s.FontSize(12), s.TextColor(spec.Tokens.StatusFailed))
			}

			// 9. Action Footer: Save, Clear (built-in), Cancel
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
				saveLbl := m.SettingsRoleSaveBtn()
				if app.rolesSaving {
					saveLbl = m.SettingsRoleSavingBtn()
				}
				ui.PrimaryButton(saveLbl).Key("btn-role-editor-save").
					Disabled(app.rolesSaving).
					Style(s.Padding(5, 14)).
					OnClick(func() {
						app.submitRoleEditorSave(hostID)
					})

				if !isNew && role.Builtin && role.Configured {
					ui.Button(m.SettingsRoleClearBtn()).Key("btn-role-editor-clear").
						Disabled(app.rolesSaving).
						KeepFocus().
						Style(s.Padding(5, 12)).
						OnClick(func() {
							app.clearBuiltinRole(hostID, role.Name)
						})
				}

				ui.Button(m.SettingsRoleCancelBtn()).Key("btn-role-editor-cancel").
					Disabled(app.rolesSaving).
					KeepFocus().
					Style(s.Padding(5, 12)).
					OnClick(func() {
						app.closeRoleEditor()
						app.notifySettings()
					})
			})
		})
}

func (app *App) renderRoleFallbackSlotRow(
	spec ThemeSpec,
	m locales.Messages,
	hostID string,
	idx int,
	fb protocol.ModelRoleTarget,
) {
	picking := app.rolesEditorFallbackPick == idx
	ui.Column().Key(fmt.Sprintf("role-fallback-slot-%d", idx)).
		Style(
			s.Width(s.Fill),
			s.Padding(Space2, SpaceSnug),
			s.Gap(SpaceTight),
			s.Radius(RadiusMD),
			s.Background(spec.Tokens.CardBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2), s.Wrap(true)).Children(func() {
				ui.Textf("#%d", idx+1).Style(
					s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Bold),
					s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted),
				)
				if fb.Harness != "" {
					_, hLabel := harnessMarkAndShortName(fb.Harness)
					renderBrandLogo(protocol.ResolveHarnessBrand(fb.Harness), 13).
						Label(hLabel).
						Style(s.TextColor(s.Palette.Text))
					summary := hLabel
					if strings.TrimSpace(fb.Model) != "" {
						summary += " · " + strings.TrimSpace(fb.Model)
					}
					if strings.TrimSpace(fb.Effort) != "" {
						summary += " · " + app.effortDisplayName(fb.Effort)
					}
					ui.Text(summary).Style(
						s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true),
						s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text),
					).TruncateMiddle()
				} else {
					ui.Text(m.SettingsRoleUnconfigured()).Style(
						s.FontSize(11.5), s.Grow(1), s.TextColor(s.Palette.TextMuted),
					)
				}

				pickLbl := m.SettingsRoleEditorPickModelBtn()
				if picking {
					pickLbl = m.SettingsRoleEditorHidePickerBtn()
				}
				ui.Button(pickLbl).Key(fmt.Sprintf("btn-role-fb-pick-%d", idx)).
					KeepFocus().
					Style(s.Padding(3, 8)).
					OnClick(func() {
						if app.rolesEditorFallbackPick == idx {
							app.rolesEditorFallbackPick = -1
						} else {
							app.rolesEditorModelPicker = false
							app.rolesEditorFallbackPick = idx
							app.rolesEditorModelQuery.Set("")
						}
						app.notifySettings()
					})

				ui.Button(m.SettingsRoleEditorFallbackRemoveBtn()).Key(fmt.Sprintf("btn-role-fb-rm-%d", idx)).
					KeepFocus().
					Style(s.Padding(3, 8)).
					OnClick(func() {
						if idx >= 0 && idx < len(app.rolesEditorFallbacks) {
							app.rolesEditorFallbacks = slices.Delete(app.rolesEditorFallbacks, idx, idx+1)
							if app.rolesEditorFallbackPick == idx {
								app.rolesEditorFallbackPick = -1
							} else if app.rolesEditorFallbackPick > idx {
								app.rolesEditorFallbackPick--
							}
							app.notifySettings()
						}
					})
			})

			if picking {
				// Direct harness fallback buttons + cross-harness model catalog
				harnessOpts := make([]segmentedOption, 0, len(structuredHarnesses))
				for _, hk := range structuredHarnesses {
					_, shortName := harnessMarkAndShortName(hk)
					harnessOpts = append(harnessOpts, segmentedOption{ID: string(hk), Label: shortName})
				}
				renderSegmentedControl(fmt.Sprintf("role-fb-harness-%d", idx), harnessOpts, func() string {
					app.settingsRev.Get()
					if idx >= 0 && idx < len(app.rolesEditorFallbacks) {
						return string(app.rolesEditorFallbacks[idx].Harness)
					}
					return ""
				}, func(next string) {
					if idx >= 0 && idx < len(app.rolesEditorFallbacks) {
						app.rolesEditorFallbacks[idx].Harness = protocol.HarnessKind(next)
						app.notifySettings()
					}
				})

				app.renderRoleCatalogPickerPanel(spec, m, hostID, fmt.Sprintf("fb-%d", idx), func(entry modelCatalogEntry) {
					app.selectRoleEditorFallbackCatalogModel(idx, entry)
				})
			}
		})
}

func (app *App) renderRoleCatalogPickerPanel(
	spec ThemeSpec,
	m locales.Messages,
	hostID string,
	scopeKey string,
	onPick func(modelCatalogEntry),
) {
	querySig := app.rolesEditorModelQuery
	ui.Column().Key("role-catalog-picker-"+scopeKey).
		Style(
			s.Width(s.Fill),
			s.Padding(Space2, Space2),
			s.Gap(SpaceTight),
			s.Radius(RadiusMD),
			s.Background(spec.Tokens.CardBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			ui.TextInput(querySig).
				Placeholder(m.SettingsRoleEditorModelSearchPlaceholder()).
				Key("role-catalog-search-"+scopeKey).
				Label(m.SettingsRoleEditorModelSearchPlaceholder()).
				Style(s.Width(s.Fill))

			ui.ScrollView().Key("role-catalog-scroll-"+scopeKey).
				Style(s.Width(s.Fill), s.MaxHeight(196)).
				Children(func() {
					ui.Dynamic(func() {
						q := querySig.Get()
						app.settingsRev.Get()
						app.themeRev.Get()
						curSpec := app.currentTheme()
						entries := app.roleCatalogEntriesForHost(hostID, q)
						if len(entries) == 0 {
							ui.Box().Style(s.Width(s.Fill), s.Padding(Space2, Space1)).Children(func() {
								ui.Text(m.SettingsRoleEditorCatalogEmpty()).Style(
									s.FontSize(11.5), s.TextColor(s.Palette.TextMuted),
								)
							})
							return
						}
						ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
							for ei, entry := range entries {
								entry := entry
								label := strings.TrimSpace(entry.Model.DisplayName)
								if label == "" {
									label = entry.Model.ID
								}
								rowBtn := ui.ButtonBase().Key(fmt.Sprintf("role-cat-%s-%d-%s-%s", scopeKey, ei, entry.Harness, entry.Model.ID)).
									Role(ui.RoleOption).
									Label(entry.HarnessLabel + " · " + label).
									KeepFocus().
									Style(
										s.Width(s.Fill),
										s.Padding(Space1+1, Space2),
										s.Gap(Space2),
										s.Radius(RadiusSM),
										s.Align(s.Center),
										s.Cursor(s.CursorPointer),
										s.Hover(s.Background(s.Palette.SurfaceHover)),
										s.Pressed(s.Background(curSpec.Tokens.MenuSelectedBg)),
									)
								rowBtn.Children(func() {
									renderBrandLogo(protocol.ResolveModelBrand(entry.Model.ID, entry.Model.DisplayName, entry.Model.Provider, entry.Harness), 14).
										Style(s.TextColor(s.Palette.Text))
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
										ui.Text(label).Style(
											s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true),
											s.TextColor(s.Palette.Text),
										).TruncateMiddle()
										if entry.Model.ID != label {
											ui.Text(entry.Model.ID).Style(
												s.Font("monospace"), s.FontSize(10.5), s.SingleLine(true),
												s.TextColor(s.Palette.TextMuted),
											).TruncateMiddle()
										}
									})
									ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(Space1)).Children(func() {
										renderBrandLogo(protocol.ResolveHarnessBrand(entry.Harness), 12).
											Style(s.TextColor(s.Palette.TextMuted))
										ui.Text(entry.HarnessLabel).Style(
											s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted),
										)
									})
								})
								rowBtn.OnClick(func() {
									onPick(entry)
								})
							}
						})
					})
				})
		})
}
