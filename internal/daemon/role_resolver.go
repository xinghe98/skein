package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

// Canonical machine-readable unavailable reasons for ResolvedModelRole.UnavailableReason.
const (
	RoleUnavailableNotConfigured     = "not_configured"
	RoleUnavailableHarnessUnavail    = "harness_unavailable"
	RoleUnavailableModelNotFound     = "model_not_found"
	RoleUnavailableEffortUnsupported = "effort_unsupported"
)

// RoleManagerConfig configures a host RoleManager.
type RoleManagerConfig struct {
	Store        *store.Store
	Orch         *Orchestrator
	DefaultRoles map[string]protocol.ModelRoleConfig
	OnUpdated    func([]protocol.ResolvedModelRole)
}

// RoleManager resolves host model role definitions (persisted SQLite overrides or
// config.toml defaults) against live harness probes and model catalogs, persists
// atomic updates via Store, and notifies listeners on change.
type RoleManager struct {
	store *store.Store
	orch  *Orchestrator

	mu           sync.RWMutex
	defaultRoles map[string]protocol.ModelRoleConfig
	onUpdated    func([]protocol.ResolvedModelRole)
}

// NewRoleManager constructs a RoleManager.
func NewRoleManager(cfg RoleManagerConfig) *RoleManager {
	defaults := make(map[string]protocol.ModelRoleConfig, len(cfg.DefaultRoles))
	for rawName, rc := range cfg.DefaultRoles {
		name := protocol.NormalizeRoleName(rawName)
		if name == "" {
			continue
		}
		defaults[name] = rc.Normalized()
	}
	return &RoleManager{
		store:        cfg.Store,
		orch:         cfg.Orch,
		defaultRoles: defaults,
		onUpdated:    cfg.OnUpdated,
	}
}

// SetOnUpdated installs or replaces the callback invoked after SetRoles persists an update.
func (m *RoleManager) SetOnUpdated(fn func([]protocol.ResolvedModelRole)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.onUpdated = fn
	m.mu.Unlock()
}

func (m *RoleManager) loadRawRoles(ctx context.Context) (map[string]protocol.ModelRoleConfig, error) {
	if m == nil {
		return map[string]protocol.ModelRoleConfig{}, nil
	}
	if m.store != nil {
		stored, found, err := m.store.GetModelRoles(ctx, "")
		if err != nil {
			return nil, err
		}
		if found {
			out := make(map[string]protocol.ModelRoleConfig, len(stored))
			for k, v := range stored {
				if name := protocol.NormalizeRoleName(k); name != "" {
					out[name] = v.Normalized()
				}
			}
			return out, nil
		}
	}
	m.mu.RLock()
	out := make(map[string]protocol.ModelRoleConfig, len(m.defaultRoles))
	for k, v := range m.defaultRoles {
		out[k] = v.Clone()
	}
	m.mu.RUnlock()
	return out, nil
}

// ListResolvedRoles evaluates all 4 built-in role slots (in canonical order) followed
// by custom roles (sorted alphabetically) against live host harness probes & catalogs.
func (m *RoleManager) ListResolvedRoles(ctx context.Context, refresh bool) ([]protocol.ResolvedModelRole, error) {
	rawRoles, err := m.loadRawRoles(ctx)
	if err != nil {
		return nil, err
	}

	var harnesses []protocol.HarnessInfo
	if m != nil && m.orch != nil {
		if refresh {
			harnesses, err = m.orch.RefreshHarnessModels(ctx, "", true)
			if err != nil {
				return nil, err
			}
		} else {
			harnesses = m.orch.ProbeAllFast(ctx)
		}
	}

	harnessByKind := make(map[protocol.HarnessKind]protocol.HarnessInfo, len(harnesses))
	for _, hi := range harnesses {
		harnessByKind[hi.Kind] = hi
	}

	builtins := protocol.BuiltinRoleNames()
	customNames := make([]string, 0, len(rawRoles))
	for name := range rawRoles {
		if !protocol.IsBuiltinRole(name) {
			customNames = append(customNames, name)
		}
	}
	slices.Sort(customNames)

	ordered := make([]string, 0, len(builtins)+len(customNames))
	ordered = append(ordered, builtins...)
	ordered = append(ordered, customNames...)

	resolved := make([]protocol.ResolvedModelRole, 0, len(ordered))
	for _, name := range ordered {
		rc, exists := rawRoles[name]
		if exists {
			rc = rc.Normalized()
		}
		resolved = append(resolved, resolveSingleModelRole(name, rc, exists, harnessByKind))
	}
	return resolved, nil
}

// ResolveForSpawn validates roleName and returns the live-resolved role configuration
// for spawning a subagent. Returns ErrRoleNotFound if unknown/unconfigured, or
// ErrRoleUnavailable if neither primary nor fallback targets are available on this host.
func (m *RoleManager) ResolveForSpawn(ctx context.Context, roleName string) (protocol.ResolvedModelRole, error) {
	name := protocol.NormalizeRoleName(roleName)
	if err := protocol.ValidateRoleName(name); err != nil {
		return protocol.ResolvedModelRole{}, err
	}

	roles, err := m.ListResolvedRoles(ctx, false)
	if err != nil {
		return protocol.ResolvedModelRole{}, err
	}
	for _, r := range roles {
		if r.Name != name {
			continue
		}
		if !r.Configured {
			return protocol.ResolvedModelRole{}, protocol.NewRPCError(
				protocol.CodeNotFound,
				protocol.ErrRoleNotFound,
				fmt.Sprintf("model role %q is not configured", name),
				map[string]any{"role": name},
			)
		}
		if !r.Available {
			return protocol.ResolvedModelRole{}, protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrRoleUnavailable,
				fmt.Sprintf("model role %q is unavailable (%s)", name, r.UnavailableReason),
				map[string]any{
					"role":    name,
					"reason":  r.UnavailableReason,
					"harness": string(r.Target.Harness),
					"model":   r.Target.Model,
				},
			)
		}
		return r, nil
	}
	return protocol.ResolvedModelRole{}, protocol.NewRPCError(
		protocol.CodeNotFound,
		protocol.ErrRoleNotFound,
		fmt.Sprintf("model role %q not found", name),
		map[string]any{"role": name},
	)
}

// SetRoles validates and atomically persists the host model role map, recomputes live
// resolution, invokes the configured onUpdated callback, and returns the resolved roles.
func (m *RoleManager) SetRoles(ctx context.Context, roles map[string]protocol.ModelRoleConfig) ([]protocol.ResolvedModelRole, error) {
	if m == nil || m.store == nil {
		return nil, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"role store is unavailable",
			nil,
		)
	}
	if err := m.store.UpsertModelRoles(ctx, "", roles); err != nil {
		return nil, err
	}
	resolved, err := m.ListResolvedRoles(ctx, false)
	if err != nil {
		return nil, err
	}

	m.mu.RLock()
	cb := m.onUpdated
	m.mu.RUnlock()
	if cb != nil {
		cb(cloneResolvedModelRoles(resolved))
	}
	return resolved, nil
}

// ListPeerRoles returns all configured roles (built-ins in canonical order first, then
// custom roles alphabetically) with live availability for `skeind peer roles`.
func (m *RoleManager) ListPeerRoles(ctx context.Context) ([]protocol.ResolvedModelRole, error) {
	all, err := m.ListResolvedRoles(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.ResolvedModelRole, 0, len(all))
	for _, r := range all {
		if r.Configured {
			out = append(out, r)
		}
	}
	return out, nil
}

// AmbientAvailableRoles returns only configured, live-available non-default roles
// suitable for compact `<skein_roles>` ambient prompt injection.
func (m *RoleManager) AmbientAvailableRoles(ctx context.Context) []protocol.ResolvedModelRole {
	if m == nil {
		return nil
	}
	all, err := m.ListResolvedRoles(ctx, false)
	if err != nil {
		return nil
	}
	var out []protocol.ResolvedModelRole
	for _, r := range all {
		if r.Configured && r.Available && r.Name != protocol.BuiltinRoleDefault {
			out = append(out, r)
		}
	}
	return out
}

func resolveSingleModelRole(
	name string,
	rc protocol.ModelRoleConfig,
	exists bool,
	harnesses map[protocol.HarnessKind]protocol.HarnessInfo,
) protocol.ResolvedModelRole {
	builtin := protocol.IsBuiltinRole(name)
	res := protocol.ResolvedModelRole{
		Name:       name,
		Builtin:    builtin,
		AccessMode: rc.EffectiveAccessMode(name),
		When:       rc.When,
		Ephemeral:  rc.EffectiveEphemeral(name),
	}
	if !exists || !rc.HasTarget() {
		res.Configured = false
		res.Available = false
		res.UnavailableReason = RoleUnavailableNotConfigured
		return res
	}

	primary := rc.PrimaryTarget()
	res.Configured = true
	res.Target = primary
	if len(rc.Fallback) > 0 {
		res.Fallback = slices.Clone(rc.Fallback)
	}

	if eff, ok, reason := evaluateRoleTarget(primary, harnesses); ok {
		res.EffectiveTarget = eff
		res.FallbackUsed = false
		res.Available = true
		return res
	} else {
		for _, fb := range rc.Fallback {
			if fbEff, fbOK, _ := evaluateRoleTarget(fb, harnesses); fbOK {
				res.EffectiveTarget = fbEff
				res.FallbackUsed = true
				res.Available = true
				return res
			}
		}
		res.Available = false
		res.UnavailableReason = reason
		return res
	}
}

func evaluateRoleTarget(
	target protocol.ModelRoleTarget,
	harnesses map[protocol.HarnessKind]protocol.HarnessInfo,
) (protocol.ModelRoleTarget, bool, string) {
	norm := target.Normalized()
	if !protocol.IsStructuredHarness(norm.Harness) {
		return protocol.ModelRoleTarget{}, false, RoleUnavailableHarnessUnavail
	}
	hi, ok := harnesses[norm.Harness]
	if !ok || !hi.Available {
		return protocol.ModelRoleTarget{}, false, RoleUnavailableHarnessUnavail
	}

	eff := norm
	if eff.Effort != "" {
		if canonical := adapter.NormalizeEffortLevel(eff.Effort); canonical != "" {
			eff.Effort = canonical
		} else {
			return protocol.ModelRoleTarget{}, false, RoleUnavailableEffortUnsupported
		}
	}

	if hi.CatalogStatus == CatalogStatusReady && len(hi.Models) > 0 {
		var matched *protocol.ModelInfo
		if eff.Model != "" {
			for i := range hi.Models {
				if hi.Models[i].ID == eff.Model {
					matched = &hi.Models[i]
					break
				}
			}
			if matched == nil {
				for i := range hi.Models {
					if strings.EqualFold(hi.Models[i].ID, eff.Model) ||
						strings.EqualFold(strings.TrimSpace(hi.Models[i].DisplayName), eff.Model) {
						matched = &hi.Models[i]
						eff.Model = hi.Models[i].ID
						break
					}
				}
			}
			if matched == nil {
				return protocol.ModelRoleTarget{}, false, RoleUnavailableModelNotFound
			}
		} else if eff.Effort != "" {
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

		if eff.Effort != "" && matched != nil && len(matched.Efforts) > 0 {
			supported := false
			for _, candidate := range matched.Efforts {
				if adapter.NormalizeEffortLevel(candidate) == eff.Effort ||
					strings.EqualFold(strings.TrimSpace(candidate), eff.Effort) {
					supported = true
					break
				}
			}
			if !supported {
				return protocol.ModelRoleTarget{}, false, RoleUnavailableEffortUnsupported
			}
		}
	}

	return eff, true, ""
}

func cloneResolvedModelRoles(list []protocol.ResolvedModelRole) []protocol.ResolvedModelRole {
	if len(list) == 0 {
		return []protocol.ResolvedModelRole{}
	}
	out := make([]protocol.ResolvedModelRole, len(list))
	for i, r := range list {
		cp := r
		if len(r.Fallback) > 0 {
			cp.Fallback = slices.Clone(r.Fallback)
		}
		out[i] = cp
	}
	return out
}
