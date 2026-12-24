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
// followed by custom roles sorted alphabetically by slug. Legacy "fast" entries
// migrate cleanly to "task" while letting an explicit "task" entry take precedence.
func canonicalResolvedRoles(raw []protocol.ResolvedModelRole) []protocol.ResolvedModelRole {
	byName := make(map[string]protocol.ResolvedModelRole, len(raw))
	for _, r := range raw {
		rawNorm := protocol.NormalizeRoleName(r.Name)
		canon := protocol.CanonicalRoleName(rawNorm)
		if canon == "" {
			continue
		}
		if rawNorm == protocol.LegacyBuiltinRoleFast {
			if _, exists := byName[canon]; exists {
				continue
			}
		}
		cp := r
		cp.Name = canon
		cp.Builtin = protocol.IsBuiltinRole(canon)
		if len(r.Fallback) > 0 {
			cp.Fallback = slices.Clone(r.Fallback)
		}
		byName[canon] = cp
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
		name := protocol.CanonicalRoleName(r.Name)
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

	normalizedRoles := protocol.NormalizeRoleConfigMap(roles)
	raw := make([]protocol.ResolvedModelRole, 0, len(normalizedRoles)+4)
	for rawName, cfg := range normalizedRoles {
		name := protocol.CanonicalRoleName(rawName)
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
	harnessLabel := app.harnessShortLabel(app.rolesSelectedHostID, role.Target.Harness)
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

func matchesRoleModelQuery(hi protocol.HarnessInfo, shortName string, mod protocol.ModelInfo, query string) (matched bool, wordStart bool) {
	if ok, ws := matchesModelQuery(mod, query); ok {
		return true, ws
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true, true
	}
	fields := []string{
		strings.ToLower(shortName),
		strings.ToLower(string(hi.Kind)),
		strings.ToLower(hi.DisplayName),
		strings.ToLower(strings.TrimSpace(shortName + " " + mod.DisplayName)),
		strings.ToLower(strings.TrimSpace(shortName + " " + mod.ID)),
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

func (app *App) roleCatalogEntriesForHost(hostID, query string) []modelCatalogEntry {
	q := strings.TrimSpace(query)
	catalog := app.harnessCatalogForHost(hostID)
	var availStart, availSub, unavailStart, unavailSub []modelCatalogEntry
	for _, hi := range catalog {
		if !isStructuredHarnessInfo(hi) {
			continue
		}
		hLabel := harnessInfoShortLabel(hi)
		if strings.TrimSpace(hLabel) == "" {
			hLabel = strings.TrimSpace(hi.DisplayName)
		}
		for _, mod := range hi.Models {
			if strings.TrimSpace(mod.ID) == "" {
				continue
			}
			ok, ws := matchesRoleModelQuery(hi, hLabel, mod, q)
			if !ok {
				continue
			}
			entry := modelCatalogEntry{
				Harness:      hi.Kind,
				HarnessLabel: hLabel,
				Available:    hi.Available,
				Model:        mod,
			}
			if q == "" {
				availStart = append(availStart, entry)
				continue
			}
			switch {
			case hi.Available && ws:
				availStart = append(availStart, entry)
			case hi.Available:
				availSub = append(availSub, entry)
			case ws:
				unavailStart = append(unavailStart, entry)
			default:
				unavailSub = append(unavailSub, entry)
			}
		}
	}
	out := make([]modelCatalogEntry, 0, len(availStart)+len(availSub)+len(unavailStart)+len(unavailSub))
	out = append(out, availStart...)
	out = append(out, availSub...)
	out = append(out, unavailStart...)
	out = append(out, unavailSub...)
	return out
}

func (app *App) initialRolePickerTab(hostID string, currentHarness protocol.HarnessKind) string {
	if currentHarness != "" && app.isKnownStructuredHarness(currentHarness) {
		return string(currentHarness)
	}
	catalog := app.harnessCatalogForHost(hostID)
	pref := app.effectiveComposerHarness()
	if pref != "" && app.isKnownStructuredHarness(pref) {
		for _, hi := range catalog {
			if hi.Kind == pref && hi.Available {
				return string(pref)
			}
		}
	}
	for _, hi := range catalog {
		if isStructuredHarnessInfo(hi) && hi.Available && len(hi.Models) > 0 {
			return string(hi.Kind)
		}
	}
	for _, hi := range catalog {
		if isStructuredHarnessInfo(hi) && hi.Available {
			return string(hi.Kind)
		}
	}
	if len(catalog) > 0 {
		return string(catalog[0].Kind)
	}
	return string(protocol.HarnessCodex)
}

func (app *App) rolePickerFilteredEntries(
	hostID string,
	activeTab string,
	query string,
) (entries []modelCatalogEntry, tabInfo protocol.HarnessInfo, tabAvailable bool, tabLabel string, crossHarnessSearch bool) {
	catalog := app.harnessCatalogForHost(hostID)
	if activeTab == "starred" {
		tabAvailable = true
		tabLabel = app.msgs().ModelPickerStarred()
		tabInfo = protocol.HarnessInfo{Available: true, CatalogStatus: "ready"}
	} else {
		targetKind := protocol.HarnessKind(activeTab)
		tabLabel = app.harnessShortLabel(hostID, targetKind)
		tabInfo = protocol.HarnessInfo{Kind: targetKind}
		for _, hi := range catalog {
			if !isStructuredHarnessInfo(hi) {
				continue
			}
			if hi.Kind == targetKind {
				tabInfo = hi
				tabAvailable = hi.Available
				if lbl := harnessInfoShortLabel(hi); lbl != "" {
					tabLabel = lbl
				}
				break
			}
		}
	}

	// Non-empty query searches across all structured harnesses with word-start hits ranked first.
	if strings.TrimSpace(query) != "" {
		return app.roleCatalogEntriesForHost(hostID, query), tabInfo, tabAvailable, tabLabel, true
	}

	if activeTab == "starred" {
		for _, hi := range catalog {
			if !isStructuredHarnessInfo(hi) {
				continue
			}
			shortName := harnessInfoShortLabel(hi)
			for _, mod := range hi.Models {
				if strings.TrimSpace(mod.ID) == "" || !app.isModelStarred(hi.Kind, mod.ID) {
					continue
				}
				entries = append(entries, modelCatalogEntry{
					Harness:      hi.Kind,
					HarnessLabel: shortName,
					Available:    hi.Available,
					Model:        mod,
				})
			}
		}
		return entries, tabInfo, tabAvailable, tabLabel, false
	}

	targetKind := protocol.HarnessKind(activeTab)
	for _, hi := range catalog {
		if !isStructuredHarnessInfo(hi) || hi.Kind != targetKind {
			continue
		}
		shortName := harnessInfoShortLabel(hi)
		for _, mod := range hi.Models {
			if strings.TrimSpace(mod.ID) == "" {
				continue
			}
			entries = append(entries, modelCatalogEntry{
				Harness:      hi.Kind,
				HarnessLabel: shortName,
				Available:    hi.Available,
				Model:        mod,
			})
		}
		break
	}
	return entries, tabInfo, tabAvailable, tabLabel, false
}

// resolveRoleModelDisplay looks up (harness, modelID) in hostID's live catalog
// and returns a human-readable display name, matched ModelInfo, whether the model
// was found in the catalog, and the harness short label.
func (app *App) resolveRoleModelDisplay(
	hostID string,
	harness protocol.HarnessKind,
	modelID string,
	fallbackPretty bool,
) (displayName string, mod protocol.ModelInfo, found bool, harnessLabel string) {
	harnessLabel = app.harnessShortLabel(hostID, harness)
	trimmed := strings.TrimSpace(modelID)
	for _, hi := range app.harnessCatalogForHost(hostID) {
		if hi.Kind != harness {
			continue
		}
		if trimmed != "" {
			for _, candidate := range hi.Models {
				if candidate.ID == trimmed ||
					strings.EqualFold(candidate.ID, trimmed) ||
					strings.EqualFold(strings.TrimSpace(candidate.DisplayName), trimmed) {
					return modelPickerDisplayName(candidate), candidate, true, harnessLabel
				}
			}
		}
		break
	}
	if trimmed == "" {
		return harnessLabel, protocol.ModelInfo{ID: string(harness), DisplayName: harnessLabel}, false, harnessLabel
	}
	if fallbackPretty {
		if pretty := prettyModelName(trimmed); pretty != "" {
			return pretty, protocol.ModelInfo{ID: trimmed, DisplayName: pretty}, false, harnessLabel
		}
	}
	return trimmed, protocol.ModelInfo{ID: trimmed, DisplayName: trimmed}, false, harnessLabel
}

func normalizeRoleEfforts(efforts []string) []string {
	if len(efforts) == 0 {
		return nil
	}
	out := make([]string, 0, len(efforts))
	for _, ef := range efforts {
		norm := strings.ToLower(strings.TrimSpace(ef))
		if norm != "" && protocol.IsValidRoleEffort(norm) && !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out
}

func (app *App) roleEffortsForSelection(hostID string, harness protocol.HarnessKind, modelID string) []string {
	if harness == "" {
		return nil
	}
	trimmedModel := strings.TrimSpace(modelID)
	for _, hi := range app.harnessCatalogForHost(hostID) {
		if hi.Kind != harness {
			continue
		}
		if trimmedModel != "" {
			for _, mod := range hi.Models {
				if mod.ID == trimmedModel ||
					strings.EqualFold(mod.ID, trimmedModel) ||
					strings.EqualFold(strings.TrimSpace(mod.DisplayName), trimmedModel) {
					return normalizeRoleEfforts(mod.Efforts)
				}
			}
			return nil
		}
		for _, mod := range hi.Models {
			if mod.Default {
				return normalizeRoleEfforts(mod.Efforts)
			}
		}
		if len(hi.Models) > 0 {
			return normalizeRoleEfforts(hi.Models[0].Efforts)
		}
		return nil
	}
	return nil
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

	canonicalInput := protocol.NormalizeRoleConfigMap(roles)
	normalizedMap := make(map[string]protocol.ModelRoleConfig, len(canonicalInput))
	customCount := 0
	for rawName, cfg := range canonicalInput {
		name := protocol.CanonicalRoleName(rawName)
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
	app.rolesEditorPickerTab = ""
	app.rolesEditorFallbackPick = -1
	app.rolesEditorErr = ""
	if app.rolesEditorModelQuery != nil {
		app.rolesEditorModelQuery.Set("")
	}
}

func (app *App) openRoleEditorForRole(role protocol.ResolvedModelRole) {
	app.initRolesSignals()
	hid := app.ensureRolesSelectedHost()
	normName := protocol.CanonicalRoleName(role.Name)
	app.rolesEditorOpen = true
	app.rolesEditorIsNew = false
	app.rolesEditorName = normName
	app.rolesEditorNameDraft.Set(normName)
	app.rolesEditorHarness = role.Target.Harness
	app.rolesEditorModel = strings.TrimSpace(role.Target.Model)
	app.rolesEditorModelQuery.Set("")
	app.rolesEditorModelPicker = !role.Configured || role.Target.Harness == ""
	app.rolesEditorPickerTab = app.initialRolePickerTab(hid, role.Target.Harness)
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
	hid := app.ensureRolesSelectedHost()
	app.rolesEditorOpen = true
	app.rolesEditorIsNew = true
	app.rolesEditorName = ""
	app.rolesEditorNameDraft.Set("")
	app.rolesEditorHarness = ""
	app.rolesEditorModel = ""
	app.rolesEditorModelQuery.Set("")
	app.rolesEditorModelPicker = true
	app.rolesEditorPickerTab = app.initialRolePickerTab(hid, "")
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
	app.rolesEditorPickerTab = string(entry.Harness)
	app.rolesEditorModelPicker = false
	app.rolesEditorErr = ""
	ensureString(&app.rolesEditorModelQuery).Set("")
	if app.rolesEditorEffort != "" {
		allowed := app.roleEffortsForSelection(hostID, app.rolesEditorHarness, app.rolesEditorModel)
		if len(allowed) == 0 && len(entry.Model.Efforts) > 0 {
			allowed = normalizeRoleEfforts(entry.Model.Efforts)
		}
		if !slices.Contains(allowed, app.rolesEditorEffort) {
			app.rolesEditorEffort = ""
		}
	}
	app.notifySettings()
}

func (app *App) selectRoleEditorFallbackCatalogModel(hostID string, idx int, entry modelCatalogEntry) {
	if idx < 0 || idx >= len(app.rolesEditorFallbacks) {
		return
	}
	app.rolesEditorFallbacks[idx].Harness = entry.Harness
	app.rolesEditorFallbacks[idx].Model = strings.TrimSpace(entry.Model.ID)
	if ef := strings.ToLower(strings.TrimSpace(app.rolesEditorFallbacks[idx].Effort)); ef != "" {
		allowed := app.roleEffortsForSelection(hostID, entry.Harness, app.rolesEditorFallbacks[idx].Model)
		if len(allowed) == 0 && len(entry.Model.Efforts) > 0 {
			allowed = normalizeRoleEfforts(entry.Model.Efforts)
		}
		if !slices.Contains(allowed, ef) {
			app.rolesEditorFallbacks[idx].Effort = ""
		}
	}
	app.rolesEditorPickerTab = string(entry.Harness)
	app.rolesEditorFallbackPick = -1
	app.rolesEditorErr = ""
	ensureString(&app.rolesEditorModelQuery).Set("")
	app.notifySettings()
}

func (app *App) submitRoleEditorSave(hostID string) bool {
	if app == nil || app.rolesSaving {
		return false
	}
	hid := app.resolveRolesHostID(hostID)
	m := app.msgs()

	roleName := protocol.CanonicalRoleName(app.rolesEditorName)
	if app.rolesEditorIsNew {
		roleName = protocol.CanonicalRoleName(ensureString(&app.rolesEditorNameDraft).Peek())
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

	modelID := strings.TrimSpace(app.rolesEditorModel)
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
	normName := protocol.CanonicalRoleName(roleName)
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
	normName := protocol.CanonicalRoleName(roleName)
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
	switch protocol.CanonicalRoleName(name) {
	case protocol.BuiltinRoleDefault:
		return m.SettingsRoleTitleDefault(), m.SettingsRoleDescDefault()
	case protocol.BuiltinRoleTask:
		return m.SettingsRoleTitleTask(), m.SettingsRoleDescTask()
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

	// Escape collapses an open model catalog picker first, then closes the inline
	// role editor cleanly without closing Settings.
	ui.Show(func() bool {
		app.settingsRev.Get()
		return app.rolesEditorOpen
	}, func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			if app.rolesEditorModelPicker || app.rolesEditorFallbackPick >= 0 {
				app.rolesEditorModelPicker = false
				app.rolesEditorFallbackPick = -1
				ensureString(&app.rolesEditorModelQuery).Set("")
				app.notifySettings()
				return
			}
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
			refreshBtn.Children(func() {
				ui.Icon(iconRefreshCw).Style(
					s.Width(12),
					s.Height(12),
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
				KeepFocus().
				Style(s.FontSize(12), s.Padding(4, 10)).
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

		// Built-in Roles group (4 canonical slots: default, task, review, plan)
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
								Style(s.FontSize(12), s.Padding(3, 9)).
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
			s.MinHeight(52),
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
					displayName, modInfo, _, hLabel := app.resolveRoleModelDisplay(hostID, displayTarget.Harness, displayTarget.Model, false)
					tipText := hLabel + " · " + displayName
					if rawID := strings.TrimSpace(displayTarget.Model); rawID != "" && !strings.EqualFold(rawID, displayName) {
						tipText += " (" + rawID + ")"
					}
					ui.Row().Key("role-binding-"+role.Name).
						Tooltip(tipText).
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
							renderBrandLogo(protocol.ResolveModelBrand(displayTarget.Model, modInfo.DisplayName, modInfo.Provider, displayTarget.Harness), 14).
								Label(displayName).
								Tooltip(tipText).
								Style(s.TextColor(s.Palette.Text))
							ui.Text(func() string {
								app.settingsRev.Get()
								app.overlayRev.Get()
								dn, _, _, _ := app.resolveRoleModelDisplay(hostID, displayTarget.Harness, displayTarget.Model, false)
								return dn
							}).Style(
								s.FontSize(12),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.MaxWidth(200),
								s.TextColor(s.Palette.Text),
							).TruncateMiddle().Tooltip(tipText)
							if strings.TrimSpace(displayTarget.Model) != "" {
								ui.Row().Style(
									s.Align(s.Center),
									s.Gap(SpaceHair+1),
									s.Padding(1, SpaceTight),
									s.Radius(RadiusSM),
									s.Background(spec.Tokens.CardBg),
									s.BorderWidth(1),
									s.BorderColor(spec.Tokens.HairlineBorder),
									s.NoShrink(true),
								).Children(func() {
									renderBrandLogo(protocol.ResolveHarnessBrand(displayTarget.Harness), 11).
										Style(s.TextColor(s.Palette.TextMuted))
									ui.Text(hLabel).Style(
										s.FontSize(10.5),
										s.SingleLine(true),
										s.TextColor(s.Palette.TextMuted),
									)
								})
							}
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
						effLabel := app.harnessShortLabel(app.rolesSelectedHostID, role.EffectiveTarget.Harness)
						ui.Text(m.SettingsRoleFallbackActive(effLabel)).
							Key("role-status-fallback-"+role.Name).
							Style(
								s.FontSize(10.5),
								s.FontWeight(s.Bold),
								s.SingleLine(true),
								s.TextColor(spec.BadgeWarning),
								s.Background(spec.BadgeWarning.Alpha(0.14)),
								s.Padding(2, SpaceTight),
								s.Radius(RadiusSM),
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
								s.Radius(RadiusSM),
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
					Style(s.FontSize(12), s.Padding(3, 9)).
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
						Style(s.FontSize(12), s.Padding(3, 9)).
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

	accessOpts := []segmentedOption{
		{ID: "", Label: m.SettingsRoleEditorAccessDefault()},
		{ID: string(protocol.AccessPlan), Label: m.ComposerPlanShort()},
		{ID: string(protocol.AccessAsk), Label: m.ComposerAccessSupervised()},
		{ID: string(protocol.AccessAutoEdit), Label: m.ComposerAccessEdits()},
		{ID: string(protocol.AccessFullAuto), Label: m.ComposerAccessFull()},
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

			// 2. Primary Model & Harness selection (Composer-grade searchable trigger + catalog)
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space2)).Children(func() {
				ui.Text(m.SettingsRoleEditorModelLabel()).Style(
					s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
				)

				hasTarget := app.rolesEditorHarness != ""
				var triggerDisplay, triggerHarnessLabel, triggerAccLabel string
				var triggerMod protocol.ModelInfo
				if hasTarget {
					triggerDisplay, triggerMod, _, triggerHarnessLabel = app.resolveRoleModelDisplay(
						hostID, app.rolesEditorHarness, app.rolesEditorModel, true,
					)
					triggerAccLabel = triggerHarnessLabel + " · " + triggerDisplay
				} else {
					triggerAccLabel = m.SettingsRoleEditorPickModelBtn()
				}
				triggerBorder := spec.Tokens.HairlineBorder
				if app.rolesEditorModelPicker {
					triggerBorder = s.Palette.Accent.Alpha(0.65)
				}
				chevron := "▾"
				if app.rolesEditorModelPicker {
					chevron = "▴"
				}

				triggerBtn := ui.ButtonBase().Key("btn-role-primary-picker").
					Role(ui.RoleButton).
					Label(triggerAccLabel).
					Tooltip(triggerAccLabel).
					KeepFocus().
					Style(
						s.Width(s.Fill),
						s.MinHeight(34),
						s.Padding(5, 10),
						s.Gap(Space2),
						s.Align(s.Center),
						s.Radius(RadiusMD),
						s.BorderWidth(1),
						s.Background(spec.Tokens.CardBg),
						s.BorderColor(triggerBorder),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						transitionInteractiveColors().attr(),
					)
				triggerBtn.Children(func() {
					if hasTarget {
						renderBrandLogo(protocol.ResolveModelBrand(app.rolesEditorModel, triggerMod.DisplayName, triggerMod.Provider, app.rolesEditorHarness), 15).
							Style(s.TextColor(s.Palette.Text))
						ui.Text(func() string {
							app.settingsRev.Get()
							app.overlayRev.Get()
							dn, _, _, _ := app.resolveRoleModelDisplay(hostID, app.rolesEditorHarness, app.rolesEditorModel, true)
							return dn
						}).Style(
							s.FontSize(12.5),
							s.FontWeight(s.Medium),
							s.SingleLine(true),
							s.Grow(1),
							s.MinWidth(0),
							s.TextColor(s.Palette.Text),
						).TruncateMiddle()
						ui.Row().Style(
							s.Align(s.Center),
							s.Gap(SpaceHair+1),
							s.Padding(1, SpaceTight),
							s.Radius(RadiusSM),
							s.Background(spec.Tokens.TrayBg),
							s.BorderWidth(1),
							s.BorderColor(spec.Tokens.HairlineBorder),
							s.NoShrink(true),
						).Children(func() {
							renderBrandLogo(protocol.ResolveHarnessBrand(app.rolesEditorHarness), 12).
								Style(s.TextColor(s.Palette.TextMuted))
							ui.Text(triggerHarnessLabel).Style(
								s.FontSize(10.5),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
						})
					} else {
						ui.Text(m.SettingsRoleEditorPickModelBtn()).Style(
							s.FontSize(12),
							s.SingleLine(true),
							s.Grow(1),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						)
					}
					ui.Text(chevron).Style(
						s.FontSize(10),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					)
				})
				triggerBtn.OnClick(func() {
					app.rolesEditorModelPicker = !app.rolesEditorModelPicker
					if app.rolesEditorModelPicker {
						app.rolesEditorFallbackPick = -1
						app.rolesEditorPickerTab = app.initialRolePickerTab(hostID, app.rolesEditorHarness)
						ensureString(&app.rolesEditorModelQuery).Set("")
					} else {
						ensureString(&app.rolesEditorModelQuery).Set("")
					}
					app.notifySettings()
				})

				// Composer-grade tabbed & searchable catalog picker (when toggled open)
				if app.rolesEditorModelPicker {
					app.renderRoleCatalogPickerPanel(
						spec, m, hostID, "primary",
						app.rolesEditorHarness, app.rolesEditorModel,
						func(entry modelCatalogEntry) {
							app.selectRoleEditorCatalogModel(hostID, entry)
						},
					)
				}
			})

			// 3. Reasoning Effort selector (dynamically scoped to selected model's catalog efforts)
			type roleEffortSectionKey struct {
				effortsSig string
				showReset  bool
				locale     string
			}
			ui.DynamicOn(func() roleEffortSectionKey {
				app.settingsRev.Get()
				app.overlayRev.Get()
				app.shellRev.Get()
				efforts := app.roleEffortsForSelection(hostID, app.rolesEditorHarness, app.rolesEditorModel)
				return roleEffortSectionKey{
					effortsSig: strings.Join(efforts, "|"),
					showReset:  len(efforts) == 0 && app.rolesEditorEffort != "",
					locale:     app.effectiveLocale(),
				}
			}, func(ek roleEffortSectionKey) {
				if ek.effortsSig == "" && !ek.showReset {
					return
				}
				curMsgs := app.msgs()
				var efforts []string
				if ek.effortsSig != "" {
					efforts = strings.Split(ek.effortsSig, "|")
				}
				effortOpts := make([]segmentedOption, 0, len(efforts)+1)
				effortOpts = append(effortOpts, segmentedOption{ID: "", Label: curMsgs.SettingsRoleEditorEffortDefault()})
				for _, ef := range efforts {
					effortOpts = append(effortOpts, segmentedOption{ID: ef, Label: app.effortDisplayName(ef)})
				}
				ui.Column().Key("roles-editor-effort-section").Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
					ui.Text(curMsgs.SettingsRoleEditorEffortLabel()).Style(
						s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
					)
					app.renderSegmentedControl("role-editor-effort", effortOpts, func() string {
						app.settingsRev.Get()
						return app.rolesEditorEffort
					}, func(next string) {
						app.rolesEditorEffort = next
						app.notifySettings()
					})
				})
			})

			// 4. Access Mode selector
			ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
				ui.Text(m.SettingsRoleEditorAccessLabel()).Style(
					s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text),
				)
				app.renderSegmentedControl("role-editor-access", accessOpts, func() string {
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
							Style(s.FontSize(11.5), s.Padding(2, 8)).
							OnClick(func() {
								nextIdx := len(app.rolesEditorFallbacks)
								app.rolesEditorFallbacks = append(app.rolesEditorFallbacks, protocol.ModelRoleTarget{})
								app.rolesEditorModelPicker = false
								app.rolesEditorFallbackPick = nextIdx
								app.rolesEditorPickerTab = app.initialRolePickerTab(hostID, "")
								ensureString(&app.rolesEditorModelQuery).Set("")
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
					KeepFocus().
					Style(s.FontSize(12), s.Padding(4, 12)).
					OnClick(func() {
						app.submitRoleEditorSave(hostID)
					})

				if !isNew && role.Builtin && role.Configured {
					ui.Button(m.SettingsRoleClearBtn()).Key("btn-role-editor-clear").
						Disabled(app.rolesSaving).
						KeepFocus().
						Style(s.FontSize(12), s.Padding(4, 10)).
						OnClick(func() {
							app.clearBuiltinRole(hostID, role.Name)
						})
				}

				ui.Button(m.SettingsRoleCancelBtn()).Key("btn-role-editor-cancel").
					Disabled(app.rolesSaving).
					KeepFocus().
					Style(s.FontSize(12), s.Padding(4, 10)).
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
					displayName, modInfo, _, hLabel := app.resolveRoleModelDisplay(hostID, fb.Harness, fb.Model, true)
					renderBrandLogo(protocol.ResolveModelBrand(fb.Model, modInfo.DisplayName, modInfo.Provider, fb.Harness), 14).
						Label(displayName).
						Style(s.TextColor(s.Palette.Text))
					ui.Text(func() string {
						app.settingsRev.Get()
						app.overlayRev.Get()
						dn, _, _, _ := app.resolveRoleModelDisplay(hostID, fb.Harness, fb.Model, true)
						return dn
					}).Style(
						s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true),
						s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text),
					).TruncateMiddle()
					ui.Row().Style(
						s.Align(s.Center),
						s.Gap(SpaceHair+1),
						s.Padding(1, SpaceTight),
						s.Radius(RadiusSM),
						s.Background(spec.Tokens.TrayBg),
						s.BorderWidth(1),
						s.BorderColor(spec.Tokens.HairlineBorder),
						s.NoShrink(true),
					).Children(func() {
						renderBrandLogo(protocol.ResolveHarnessBrand(fb.Harness), 11).
							Style(s.TextColor(s.Palette.TextMuted))
						ui.Text(hLabel).Style(
							s.FontSize(10.5), s.SingleLine(true), s.TextColor(s.Palette.TextMuted),
						)
					})
					if ef := strings.TrimSpace(fb.Effort); ef != "" {
						ui.Text(app.effortDisplayName(ef)).Style(
							s.FontSize(10.5), s.FontWeight(s.Medium), s.SingleLine(true),
							s.TextColor(effortLevelColor(spec, ef)),
						)
					}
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
					Style(s.FontSize(11.5), s.Padding(2, 8)).
					OnClick(func() {
						if app.rolesEditorFallbackPick == idx {
							app.rolesEditorFallbackPick = -1
							ensureString(&app.rolesEditorModelQuery).Set("")
						} else {
							app.rolesEditorModelPicker = false
							app.rolesEditorFallbackPick = idx
							app.rolesEditorPickerTab = app.initialRolePickerTab(hostID, fb.Harness)
							ensureString(&app.rolesEditorModelQuery).Set("")
						}
						app.notifySettings()
					})

				ui.Button(m.SettingsRoleEditorFallbackRemoveBtn()).Key(fmt.Sprintf("btn-role-fb-rm-%d", idx)).
					KeepFocus().
					Style(s.FontSize(11.5), s.Padding(2, 8)).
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
				app.renderRoleCatalogPickerPanel(
					spec, m, hostID, fmt.Sprintf("fb-%d", idx),
					fb.Harness, fb.Model,
					func(entry modelCatalogEntry) {
						app.selectRoleEditorFallbackCatalogModel(hostID, idx, entry)
					},
				)
			}
		})
}

const (
	rolePickerSingleRowH  float32 = 30
	rolePickerTwoLineRowH float32 = 38
)

func (app *App) renderRoleCatalogPickerPanel(
	spec ThemeSpec,
	m locales.Messages,
	hostID string,
	scopeKey string,
	currentHarness protocol.HarnessKind,
	currentModel string,
	onPick func(modelCatalogEntry),
) {
	querySig := ensureString(&app.rolesEditorModelQuery)
	itemRadius := NestedRadius(RadiusLG, SpaceTight)

	readTabState := func() (activeTab string, catalog []protocol.HarnessInfo, tabInfo protocol.HarnessInfo, tabAvailable bool, tabLabel string, refreshBusy bool) {
		app.settingsRev.Get()
		app.overlayRev.Get()
		app.shellRev.Get()
		app.themeRev.Get()
		catalog = app.harnessCatalogForHost(hostID)
		activeTab = app.rolesEditorPickerTab
		if activeTab == "" {
			activeTab = app.initialRolePickerTab(hostID, currentHarness)
		}
		if activeTab == "starred" {
			tabAvailable = true
			tabLabel = app.msgs().ModelPickerStarred()
			tabInfo = protocol.HarnessInfo{Available: true, CatalogStatus: "ready"}
		} else {
			targetKind := protocol.HarnessKind(activeTab)
			tabLabel = app.harnessShortLabel(hostID, targetKind)
			tabInfo = protocol.HarnessInfo{Kind: targetKind}
			for _, hi := range catalog {
				if hi.Kind == targetKind {
					tabInfo = hi
					tabAvailable = hi.Available
					if lbl := harnessInfoShortLabel(hi); lbl != "" {
						tabLabel = lbl
					}
					break
				}
			}
		}
		refreshBusy = app.refreshModelsInFlight || tabInfo.CatalogStatus == "loading"
		return
	}

	// Automatically trigger a non-forced live catalog fetch once per host+harness
	// when the picker views an available harness whose catalog is not yet populated.
	ui.Watch(func() string {
		activeTab, _, tabInfo, tabAvailable, _, _ := readTabState()
		if app.pool != nil && activeTab != "starred" && tabAvailable &&
			len(tabInfo.Models) == 0 && tabInfo.CatalogStatus == "" && !app.refreshModelsInFlight {
			return hostID + "|" + string(tabInfo.Kind)
		}
		return ""
	}, func(target, _ string) {
		if target == "" {
			return
		}
		hid, kindStr, ok := strings.Cut(target, "|")
		if !ok {
			return
		}
		autoKey := app.resolvePoolHostID(hid) + ":" + kindStr
		if app.autoRefreshCatalogKeys == nil {
			app.autoRefreshCatalogKeys = make(map[string]bool)
		}
		if !app.autoRefreshCatalogKeys[autoKey] {
			app.autoRefreshCatalogKeys[autoKey] = true
			app.refreshHostModelsAsync(hid, protocol.HarnessKind(kindStr), false)
		}
	})

	ui.Column().Key("role-catalog-picker-"+scopeKey).
		Style(
			s.Width(s.Fill),
			s.Padding(Space2),
			s.Gap(Space1),
			s.Radius(RadiusLG),
			s.Background(spec.Tokens.PopoverBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			// 1. Horizontal Brand Tab Bar (Starred + 5 structured harnesses: codex, omp, opencode, agy, droid)
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
				ui.Row().Key("role-picker-tabs-"+scopeKey).
					Role(ui.RoleTabList).
					Style(
						s.Width(s.Fill),
						s.Padding(0, SpaceHair, 0, SpaceHair),
						s.Justify(s.Start),
						s.Align(s.End),
						s.Gap(Space1),
						s.Wrap(true),
					).
					Children(func() {
						// Starred tab
						starActiveFn := func() bool {
							activeTab, _, _, _, _, _ := readTabState()
							return activeTab == "starred"
						}
						starLabelFn := func() string {
							app.settingsRev.Get()
							app.themeRev.Get()
							return app.msgs().ModelPickerStarred()
						}
						starTab := ui.Column().Key("role-picker-tab-"+scopeKey+"-starred").
							Role(ui.RoleTab).
							Label(starLabelFn).
							Tooltip(starLabelFn).
							Checked(starActiveFn).
							Focusable().
							Style(
								s.NoShrink(true),
								s.MinWidth(34),
								s.Align(s.Center),
								s.Padding(Space1, Space2, 0, Space2),
								s.Gap(Space1),
								s.Cursor(s.CursorPointer),
								transitionInteractiveColors().attr(),
								s.Hover(s.Background(s.Palette.SurfaceHover), s.Radius(RadiusSM)),
								s.Pressed(s.Background(s.Palette.SurfaceHover), s.Radius(RadiusSM)),
							)
						starTab.OnClick(func() {
							app.rolesEditorPickerTab = "starred"
							querySig.Set("")
							app.notifySettings()
						})
						starTab.Children(func() {
							ui.Row().Style(s.Height(22), s.Align(s.Center)).Children(func() {
								ui.Icon(func() *ui.SVG {
									if starActiveFn() {
										return iconStarFilled
									}
									return iconStar
								}).Style(
									s.Width(14),
									s.Height(14),
									s.TextColor(func() s.Color {
										if starActiveFn() {
											return s.Palette.Accent
										}
										return s.Palette.TextMuted
									}),
								)
							})
							ui.Box().Style(
								s.AlignSelf(s.Stretch),
								s.MinWidth(16),
								s.Height(2),
								s.Radius(RadiusPill),
								s.Background(func() s.Color {
									app.themeRev.Get()
									if starActiveFn() {
										return s.Palette.Accent
									}
									return app.currentTheme().Transparent
								}),
							)
						})

						// Dynamic structured harness tabs (never PTY)
						ui.DynamicOn(func() string {
							_, catalog, _, _, _, _ := readTabState()
							var b strings.Builder
							for _, hi := range catalog {
								b.WriteString(string(hi.Kind))
								b.WriteByte(':')
								b.WriteString(harnessInfoShortLabel(hi))
								b.WriteByte(':')
								b.WriteString(string(harnessInfoBrand(hi)))
								b.WriteByte('|')
							}
							return b.String()
						}, func(_ string) {
							catalog := app.harnessCatalogForHost(hostID)
							for _, hi := range catalog {
								hi := hi
								hk := hi.Kind
								tabID := string(hk)
								shortName := harnessInfoShortLabel(hi)
								brand := harnessInfoBrand(hi)
								isActiveFn := func() bool {
									activeTab, _, _, _, _, _ := readTabState()
									return activeTab == tabID
								}
								isAvailableFn := func() bool {
									_, curCatalog, _, _, _, _ := readTabState()
									for _, curHI := range curCatalog {
										if curHI.Kind == hk {
											return curHI.Available
										}
									}
									return false
								}

								tab := ui.Column().Key("role-picker-tab-"+scopeKey+"-"+tabID).
									Group().
									Role(ui.RoleTab).
									Label(shortName).
									Tooltip(shortName).
									Checked(isActiveFn).
									Focusable().
									Style(
										s.NoShrink(true),
										s.Align(s.Center),
										s.Padding(Space1, Space2, 0, Space2),
										s.Gap(Space1),
										s.Cursor(s.CursorPointer),
										transitionInteractiveColors().attr(),
										s.Hover(s.Background(s.Palette.SurfaceHover), s.Radius(RadiusSM)),
										s.Pressed(s.Background(s.Palette.SurfaceHover), s.Radius(RadiusSM)),
									)
								tab.OnClick(func() {
									app.rolesEditorPickerTab = tabID
									querySig.Set("")
									app.notifySettings()
								})
								tab.Children(func() {
									ui.Row().Style(s.Height(22), s.Align(s.Center), s.Gap(Space1)).Children(func() {
										renderHarnessBrandBadge(brand, shortName, hk, 15).
											Style(
												s.TextColor(func() s.Color {
													if isActiveFn() {
														return s.Palette.Text
													}
													return s.Palette.TextMuted
												}),
												s.GroupHover(s.TextColor(s.Palette.Text)),
												s.Opacity(func() float32 {
													if !isAvailableFn() {
														return 0.45
													}
													return 1
												}),
											)
										ui.Text(shortName).Style(
											s.FontSize(11.5),
											s.SingleLine(true),
											s.FontWeight(func() s.Weight {
												if isActiveFn() {
													return s.Medium
												}
												return s.Regular
											}),
											s.TextColor(func() s.Color {
												if isActiveFn() {
													return s.Palette.Text
												}
												return s.Palette.TextMuted
											}),
											s.GroupHover(s.TextColor(s.Palette.Text)),
											s.Opacity(func() float32 {
												if !isAvailableFn() {
													return 0.45
												}
												return 1
											}),
										)
										if currentHarness != "" && hk == currentHarness {
											ui.Box().Key("role-picker-tab-inuse-"+scopeKey+"-"+tabID).
												Label(m.ModelPickerInUseDot()).
												Style(
													s.Width(4),
													s.Height(4),
													s.NoShrink(true),
													s.Radius(RadiusPill),
													s.Background(s.Palette.Accent),
												)
										}
									})
									ui.Box().Style(
										s.AlignSelf(s.Stretch),
										s.Height(2),
										s.Radius(RadiusPill),
										s.Background(func() s.Color {
											app.themeRev.Get()
											if isActiveFn() {
												return s.Palette.Accent
											}
											return app.currentTheme().Transparent
										}),
									)
								})
							}
						})
					})

				ui.Box().Style(
					s.Width(s.Fill),
					s.Height(1),
					s.Background(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
				)
			})

			// 2. Search Bar + Clear (✕) + Live Catalog Refresh (↻) Icon Button
			searchPlaceholderFn := func() string {
				app.settingsRev.Get()
				return app.msgs().SettingsRoleEditorModelSearchPlaceholder()
			}
			ui.Row().Key("role-picker-search-box-"+scopeKey).
				Style(
					s.Width(s.Fill),
					s.Height(30),
					s.Padding(0, popoverEdgeInset, 0, popoverEdgeInset),
					s.Gap(Space1),
					s.Radius(RadiusMD),
					s.BorderWidth(1),
					s.BorderColor(func() s.Color {
						app.themeRev.Get()
						return app.currentTheme().Tokens.HairlineBorder
					}),
					s.FocusWithin(s.BorderColor(s.Palette.Accent.Alpha(0.65))),
					s.Align(s.Center),
					transitionInteractiveColors().attr(),
				).
				Children(func() {
					ui.Icon(iconSearch).AccessHidden(true).Style(
						s.Width(13),
						s.Height(13),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					)
					searchInp := ui.TextInputBase(querySig).
						Placeholder(searchPlaceholderFn).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyEscape && k.Mods == 0 {
								if strings.TrimSpace(k.Text()) != "" {
									querySig.Set("")
									k.SetText("")
								} else {
									app.rolesEditorModelPicker = false
									app.rolesEditorFallbackPick = -1
									querySig.Set("")
									app.notifySettings()
								}
								return true
							}
							if k.Key == ui.KeyEnter && k.Mods == 0 {
								tab := app.rolesEditorPickerTab
								if tab == "" {
									tab = app.initialRolePickerTab(hostID, currentHarness)
								}
								entries, _, _, _, _ := app.rolePickerFilteredEntries(hostID, tab, k.Text())
								for _, cand := range entries {
									if cand.Available {
										onPick(cand)
										break
									}
								}
								return true
							}
							return false
						})
					searchInp.Key("role-catalog-search-"+scopeKey).
						Label(searchPlaceholderFn).
						Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))

					// Clear (✕) button when query is non-empty
					ui.Show(func() bool {
						return strings.TrimSpace(querySig.Get()) != ""
					}, func() {
						clearBtn := ui.ButtonBase().Key("role-picker-search-clear-"+scopeKey).
							Role(ui.RoleButton).
							Label(func() string {
								app.settingsRev.Get()
								return app.msgs().SettingsSearchClear()
							}).
							Tooltip(func() string {
								app.settingsRev.Get()
								return app.msgs().SettingsSearchClear()
							}).
							KeepFocus().
							Style(
								s.Width(22),
								s.Height(22),
								s.Radius(RadiusSM),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.NoShrink(true),
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(s.Palette.SurfaceHover)),
							)
						clearBtn.Children(func() {
							ui.Text("✕").Style(s.FontSize(11), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
						})
						clearBtn.OnClick(func() {
							querySig.Set("")
						})
					})

					// Live Catalog Refresh (↻) icon button
					refreshBusyFn := func() bool {
						_, _, _, _, _, rBusy := readTabState()
						return rBusy
					}
					refreshDisabledFn := func() bool {
						busy := refreshBusyFn()
						return app.pool == nil || busy
					}
					refreshLabelFn := func() string {
						rBusy := refreshBusyFn()
						curMsgs := app.msgs()
						if rBusy {
							return curMsgs.ModelPickerRefreshing()
						}
						return curMsgs.ModelPickerRefresh()
					}
					refreshBtn := ui.ButtonBase().Key("role-picker-refresh-"+scopeKey).
						Group().
						Role(ui.RoleButton).
						Label(refreshLabelFn).
						Tooltip(refreshLabelFn).
						KeepFocus().
						Disabled(refreshDisabledFn).
						Style(
							s.Width(24),
							s.Height(24),
							s.Radius(RadiusSM),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.NoShrink(true),
							s.When(func() bool { return !refreshDisabledFn() },
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.Pressed(s.Background(s.Palette.SurfaceHover)),
							),
						)
					refreshBtn.Children(func() {
						ui.Show(func() bool {
							return refreshBusyFn() && app.shouldAnimateThinking()
						}, func() {
							turn := ui.Loop(time.Second, ui.Linear)
							ui.Icon(iconRefreshCw).Key("role-picker-refresh-icon-"+scopeKey).
								Style(
									s.Width(14),
									s.Height(14),
									s.TextColor(s.Palette.Accent),
									s.Rotate(func() float32 { return turn.Get() * 360 }),
								)
						}, func() {
							ui.Icon(iconRefreshCw).Key("role-picker-refresh-icon-"+scopeKey).
								Style(
									s.Width(14),
									s.Height(14),
									s.TextColor(func() s.Color {
										if refreshBusyFn() {
											return s.Palette.Accent
										}
										return s.Palette.TextMuted
									}),
									func() s.Attr {
										if app.pool == nil {
											return s.Opacity(0.45)
										}
										return s.Opacity(1)
									}(),
									s.When(func() bool { return !refreshDisabledFn() && !refreshBusyFn() },
										s.GroupHover(s.TextColor(s.Palette.Text)),
									),
								)
						})
					})
					refreshBtn.OnClick(func() {
						if app.pool == nil {
							return
						}
						tab := app.rolesEditorPickerTab
						if tab == "" {
							tab = app.initialRolePickerTab(hostID, currentHarness)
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
						if !rBusy {
							if refreshTarget != "" && app.autoRefreshCatalogKeys != nil {
								delete(app.autoRefreshCatalogKeys, app.resolvePoolHostID(hostID)+":"+string(refreshTarget))
							}
							app.refreshHostModelsAsync(hostID, refreshTarget, true)
							app.notifySettings()
						}
					})
				})

			// 3. Scrollable Model List
			ui.ScrollView().Key("role-catalog-scroll-"+scopeKey).
				Label(func() string {
					app.settingsRev.Get()
					return app.msgs().ModelPickerLabel()
				}).
				ScrollbarStyle(popoverScrollbarStyle(nil)).
				ScrollbarInsets(s.Pad(Space1, 0, Space1, 0)).
				Style(s.Width(s.Fill), s.MaxHeight(modelPickerListMaxH)).
				Children(func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Gap(popoverListGap),
						s.Padding(func() s.Edges {
							activeTab, _, tabInfo, _, _, _ := readTabState()
							q := querySig.Get()
							entries, _, _, _, crossHarness := app.rolePickerFilteredEntries(hostID, activeTab, q)
							hasStaleWarning := !crossHarness && activeTab != "starred" && tabInfo.CatalogStatus == "error" && strings.TrimSpace(tabInfo.CatalogError) != ""
							rowH := rolePickerSingleRowH
							if crossHarness || modelPickerNeedsSubtitle(activeTab, entries) {
								rowH = rolePickerTwoLineRowH
							}
							listCount := len(entries)
							if hasStaleWarning {
								listCount++
							}
							rightPad := popoverListRightInset(fixedListOverflows(listCount, rowH, popoverListGap, modelPickerListMaxH))
							return s.Pad(0, rightPad, 0, 0)
						}),
					).Children(func() {
						ui.Dynamic(func() {
							activeTab, _, tabInfo, tabAvailable, tabLabel, refreshBusy := readTabState()
							q := querySig.Get()
							curSpec := app.currentTheme()
							curMsgs := app.msgs()

							entries, _, _, _, crossHarness := app.rolePickerFilteredEntries(hostID, activeTab, q)
							hasStaleWarning := !crossHarness && activeTab != "starred" && tabInfo.CatalogStatus == "error" && strings.TrimSpace(tabInfo.CatalogError) != ""
							showSubtitle := crossHarness || modelPickerNeedsSubtitle(activeTab, entries)
							rowH := rolePickerSingleRowH
							if showSubtitle {
								rowH = rolePickerTwoLineRowH
							}

							if !crossHarness && activeTab != "starred" && !tabAvailable && tabInfo.CatalogStatus != "auth_required" {
								ui.Column().Style(s.Width(s.Fill), s.Padding(Space4, Space2), s.Gap(Space1), s.Align(s.Center)).Children(func() {
									ui.Text(curMsgs.HarnessStatusUnavailable()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
									ui.Text(curMsgs.ModelPickerAgentUnavailable(tabLabel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
								return
							}
							if !crossHarness && activeTab != "starred" && len(entries) == 0 {
								switch tabInfo.CatalogStatus {
								case "loading":
									ui.Column().Key("role-picker-loading-state-"+scopeKey).
										Style(s.Width(s.Fill), s.Padding(Space4, Space2), s.Gap(Space1), s.Align(s.Center)).
										Children(func() {
											ui.Text(curMsgs.ModelPickerLoading()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
											ui.Text(curMsgs.ModelPickerLoadingHint(tabLabel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
										})
									return
								case "auth_required":
									ui.Column().Key("role-picker-auth-state-"+scopeKey).
										Role(ui.RoleAlert).
										Style(s.Width(s.Fill), s.Padding(Space4, Space2), s.Gap(Space1), s.Align(s.Center)).
										Children(func() {
											ui.Text(curMsgs.ModelPickerAuthRequired()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(curSpec.BadgeWarning))
											ui.Text(curMsgs.ModelPickerAuthRequiredHint(tabLabel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
											if app.pool != nil {
												kind := tabInfo.Kind
												ui.Button(curMsgs.ModelPickerRefresh()).Key("role-picker-auth-refresh-"+scopeKey).
													Disabled(refreshBusy).Style(s.FontSize(11.5), s.Padding(2, 8)).
													OnClick(func() {
														if !app.refreshModelsInFlight {
															app.refreshHostModelsAsync(hostID, kind, true)
															app.notifySettings()
														}
													})
											}
										})
									return
								case "error":
									ui.Column().Key("role-picker-error-state-"+scopeKey).
										Role(ui.RoleAlert).
										Style(s.Width(s.Fill), s.Padding(Space4, Space2), s.Gap(Space1), s.Align(s.Center)).
										Children(func() {
											ui.Text(curMsgs.ModelPickerLoadError()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(curSpec.BadgeDeletion))
											if strings.TrimSpace(tabInfo.CatalogError) != "" {
												ui.Text(tabInfo.CatalogError).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
											}
											if app.pool != nil {
												kind := tabInfo.Kind
												ui.Button(curMsgs.ModelPickerRefresh()).Key("role-picker-err-refresh-"+scopeKey).
													Disabled(refreshBusy).Style(s.FontSize(11.5), s.Padding(2, 8)).
													OnClick(func() {
														if !app.refreshModelsInFlight {
															app.refreshHostModelsAsync(hostID, kind, true)
															app.notifySettings()
														}
													})
											}
										})
									return
								}
							}
							if len(entries) == 0 {
								ui.Column().Style(s.Width(s.Fill), s.Padding(Space4, Space2), s.Gap(Space1), s.Align(s.Center)).Children(func() {
									qt := strings.TrimSpace(q)
									if qt != "" {
										ui.Text(curMsgs.ModelPickerNotFound()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
										ui.Text(curMsgs.ModelPickerNotFoundHint(curMsgs.ModelPickerWhereModels(), qt)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									} else if activeTab == "starred" {
										ui.Text(curMsgs.ModelPickerNoStarred()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
										ui.Text(curMsgs.ModelPickerNoStarredHint()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									} else if refreshBusy {
										ui.Text(curMsgs.ModelPickerLoading()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
										ui.Text(curMsgs.ModelPickerLoadingHint(tabLabel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									} else {
										ui.Text(curMsgs.ModelPickerNoModels()).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
										ui.Text(curMsgs.ModelPickerNoneToOffer(tabLabel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
										if app.pool != nil {
											kind := tabInfo.Kind
											ui.Button(curMsgs.ModelPickerRefresh()).Key("role-picker-empty-refresh-"+scopeKey).
												Disabled(refreshBusy).Style(s.FontSize(11.5), s.Padding(2, 8)).
												OnClick(func() {
													if !app.refreshModelsInFlight {
														app.refreshHostModelsAsync(hostID, kind, true)
														app.notifySettings()
													}
												})
										}
									}
								})
								return
							}
							if hasStaleWarning {
								ui.Row().Key("role-picker-stale-warning-"+scopeKey).
									Role(ui.RoleStatus).
									Style(s.Width(s.Fill), s.Padding(SpaceHair, Space2), s.Background(curSpec.BadgeWarning.Alpha(0.10)), s.Radius(RadiusSM)).
									Children(func() {
										ui.Text("⚠ "+tabInfo.CatalogError).
											Style(s.FontSize(10.5), s.TextColor(curSpec.BadgeWarning), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
									})
							}

							for ei, entry := range entries {
								entry := entry
								isSelected := currentHarness == entry.Harness && strings.EqualFold(strings.TrimSpace(currentModel), strings.TrimSpace(entry.Model.ID))
								rowDisabled := !entry.Available && !isSelected
								starred := app.isModelStarred(entry.Harness, entry.Model.ID)
								displayName := modelPickerDisplayName(entry.Model)
								rowKey := fmt.Sprintf("role-cat-%s-%d-%s-%s", scopeKey, ei, entry.Harness, entry.Model.ID)

								outer := ui.Row().Key(rowKey+"-wrap").
									Group().
									Style(
										s.Width(s.Fill),
										s.Height(rowH),
										s.Padding(0, popoverEdgeInset, 0, 0),
										s.Radius(itemRadius),
										s.Align(s.Center),
										s.Gap(SpaceHair),
										transitionInteractiveColors().attr(),
									)
								if isSelected {
									outer.Style(s.Background(curSpec.Tokens.MenuSelectedBg))
								} else if !rowDisabled {
									outer.Style(
										s.Hover(s.Background(s.Palette.SurfaceHover)),
										s.Pressed(s.Background(s.Palette.SurfaceHover)),
									)
								}

								outer.Children(func() {
									opt := ui.Row().Key(rowKey).
										Role(ui.RoleOption).
										Label(displayName).
										Checked(isSelected).
										Disabled(rowDisabled).
										Focusable().
										Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(0, Space1, 0, Space2), s.Gap(SpaceTight), s.Align(s.Center))
									if !rowDisabled {
										opt.Style(s.Cursor(s.CursorPointer))
									}
									opt.OnClick(func() {
										if !rowDisabled {
											onPick(entry)
										}
									})
									opt.Children(func() {
										// Fixed 16px leading ✓ slot for the currently chosen model
										ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
											if isSelected {
												ui.Text("✓").Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(s.Palette.Accent))
											}
										})
										logo := renderBrandLogo(protocol.ResolveModelBrand(entry.Model.ID, entry.Model.DisplayName, entry.Model.Provider, entry.Harness), 15)
										if rowDisabled {
											logo.Style(s.Opacity(0.45))
										}
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(func() {
											nameCol := s.Palette.Text
											if rowDisabled {
												nameCol = s.Palette.TextMuted
											}
											ui.Text(displayName).
												Style(s.FontSize(12), s.SingleLine(true), s.MinWidth(0), s.TextColor(nameCol)).TruncateMiddle()

											if !showSubtitle {
												return
											}
											sub := strings.TrimSpace(entry.Model.Provider)
											if crossHarness || activeTab == "starred" {
												if sub != "" {
													sub = entry.HarnessLabel + " · " + sub
												} else {
													sub = entry.HarnessLabel
												}
											}
											if sub != "" {
												ui.Text(sub).
													Style(s.FontSize(11), s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
											}
										})
										if crossHarness || activeTab == "starred" {
											hLogo := renderBrandLogo(protocol.ResolveHarnessBrand(entry.Harness), 12).
												Tooltip(entry.HarnessLabel).
												Style(s.TextColor(s.Palette.TextMuted))
											if rowDisabled {
												hLogo.Style(s.Opacity(0.45))
											}
										}
									})

									starTip := curMsgs.ModelPickerStar()
									starIcon := iconStar
									starCol := s.Palette.TextMuted
									if starred {
										starTip = curMsgs.ModelPickerUnstar()
										starIcon = iconStarFilled
										starCol = s.Palette.Accent
									}
									starBtn := ui.ButtonBase().Key(rowKey+"-star").
										Role(ui.RoleButton).
										Label(starTip+" "+displayName).
										Tooltip(starTip).
										KeepFocus().
										Style(
											s.Width(24),
											s.Height(24),
											s.Radius(RadiusSM),
											s.Align(s.Center),
											s.Justify(s.Center),
											s.NoShrink(true),
											s.Cursor(s.CursorPointer),
											s.Hover(s.Background(s.Palette.SurfaceHover)),
											s.Pressed(s.Background(s.Palette.SurfaceHover)),
										)
									starBtn.Children(func() {
										ic := ui.Icon(starIcon).Style(s.Width(13), s.Height(13), s.TextColor(starCol))
										if !starred {
											ic.Style(
												s.Opacity(0),
												s.GroupHover(s.Opacity(1)),
												s.GroupFocusWithin(s.Opacity(1)),
												transitionHoverRevealAsymmetric().attr(),
											)
										}
									})
									starBtn.OnClick(func() {
										app.toggleStarredModel(entry.Harness, entry.Model.ID)
										app.notifySettings()
									})
								})
							}
						})
					})
				})
		})
}
