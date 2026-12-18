package protocol

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Canonical built-in model role slugs (minimalist 4-role baseline).
const (
	BuiltinRoleDefault = "default"
	BuiltinRoleTask    = "task"
	BuiltinRoleReview  = "review"
	BuiltinRolePlan    = "plan"

	// LegacyBuiltinRoleFast is a transparent compatibility alias migrated to BuiltinRoleTask.
	LegacyBuiltinRoleFast = "fast"

	MaxRoleNameLen   = 32
	MaxRoleWhenRunes = 160
	MaxRoleFallbacks = 4
	MaxCustomRoles   = 32
)

// BuiltinRoleNames returns the canonical built-in model role slugs in stable UI order.
func BuiltinRoleNames() []string {
	return []string{
		BuiltinRoleDefault,
		BuiltinRoleTask,
		BuiltinRoleReview,
		BuiltinRolePlan,
	}
}

// NormalizeRoleName canonicalizes a role identifier to trimmed lowercase.
func NormalizeRoleName(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// CanonicalRoleName normalizes raw and resolves legacy built-in aliases ("fast" -> "task").
func CanonicalRoleName(raw string) string {
	name := NormalizeRoleName(raw)
	if name == LegacyBuiltinRoleFast {
		return BuiltinRoleTask
	}
	return name
}

// NormalizeRoleConfigMap canonicalizes role map keys (migrating legacy "fast" -> "task" while
// letting an explicit "task" entry take precedence over legacy "fast").
func NormalizeRoleConfigMap(in map[string]ModelRoleConfig) map[string]ModelRoleConfig {
	out := make(map[string]ModelRoleConfig, len(in))
	for rawName, rc := range in {
		norm := NormalizeRoleName(rawName)
		if norm == "" || norm == LegacyBuiltinRoleFast {
			continue
		}
		out[norm] = rc.Normalized()
	}
	for rawName, rc := range in {
		if NormalizeRoleName(rawName) != LegacyBuiltinRoleFast {
			continue
		}
		if _, exists := out[BuiltinRoleTask]; !exists {
			out[BuiltinRoleTask] = rc.Normalized()
		}
	}
	return out
}

// IsBuiltinRole reports whether raw matches one of the 4 built-in role slots (including legacy aliases).
func IsBuiltinRole(raw string) bool {
	switch CanonicalRoleName(raw) {
	case BuiltinRoleDefault, BuiltinRoleTask, BuiltinRoleReview, BuiltinRolePlan:
		return true
	default:
		return false
	}
}

// ValidateRoleName validates a role slug against ^[a-z0-9][a-z0-9_-]{0,31}$.
func ValidateRoleName(raw string) error {
	name := NormalizeRoleName(raw)
	if name == "" {
		return NewRPCError(CodeInvalidParams, ErrInvalidParams, "role name is required", nil)
	}
	if len(name) > MaxRoleNameLen {
		return NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("role name %q exceeds maximum length %d", raw, MaxRoleNameLen),
			map[string]any{"role": raw, "max_len": MaxRoleNameLen},
		)
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		isLowerAlpha := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		if i == 0 {
			if !isLowerAlpha && !isDigit {
				return NewRPCError(
					CodeInvalidParams,
					ErrInvalidParams,
					fmt.Sprintf("invalid role name %q (must start with a-z or 0-9)", raw),
					map[string]any{"role": raw},
				)
			}
			continue
		}
		if !isLowerAlpha && !isDigit && ch != '-' && ch != '_' {
			return NewRPCError(
				CodeInvalidParams,
				ErrInvalidParams,
				fmt.Sprintf("invalid role name %q (allowed characters: a-z, 0-9, -, _)", raw),
				map[string]any{"role": raw},
			)
		}
	}
	return nil
}

// IsStructuredHarness reports whether h is a registered structured agent harness
// eligible for model role routing (excluding the raw PTY escape hatch).
func IsStructuredHarness(h HarnessKind) bool {
	norm := HarnessKind(strings.ToLower(strings.TrimSpace(string(h))))
	if norm == "" {
		return false
	}
	harnessRegMu.RLock()
	desc, ok := harnessReg[norm]
	harnessRegMu.RUnlock()
	return ok && desc.Structured
}

// IsValidRoleEffort reports whether raw is empty or one of Skein's canonical effort tiers.
func IsValidRoleEffort(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
		return true
	default:
		return false
	}
}

// IsValidRoleAccessMode reports whether mode is empty or one of the 4 canonical AccessModes.
func IsValidRoleAccessMode(mode AccessMode) bool {
	switch AccessMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case "", AccessPlan, AccessAsk, AccessAutoEdit, AccessFullAuto:
		return true
	default:
		return false
	}
}

// DefaultRoleEphemeral returns the default ephemeral lifecycle flag for role when
// no explicit override is configured. Only `default` (the top-level session preset)
// remains a visible regular session; `task`, `review`, `plan`, and user-defined
// subagent roles default to ephemeral (hidden from main sidebar list, surfaced in
// parent's subagent UI, auto-slept on completion).
func DefaultRoleEphemeral(role string) bool {
	switch CanonicalRoleName(role) {
	case BuiltinRoleDefault:
		return false
	default:
		return true
	}
}

// DefaultRoleAccessMode returns the default access mode for role when not explicitly overridden.
func DefaultRoleAccessMode(role string) AccessMode {
	switch CanonicalRoleName(role) {
	case BuiltinRoleReview, BuiltinRolePlan:
		return AccessPlan
	default:
		return ""
	}
}

// ModelRoleTarget binds a specific structured harness, model identifier, and optional effort tier.
type ModelRoleTarget struct {
	Harness HarnessKind `json:"harness"`
	Model   string      `json:"model,omitempty"`
	Effort  string      `json:"effort,omitempty"`
}

// Normalized returns a trimmed, lowercased-harness/effort copy of t.
func (t ModelRoleTarget) Normalized() ModelRoleTarget {
	return ModelRoleTarget{
		Harness: HarnessKind(strings.ToLower(strings.TrimSpace(string(t.Harness)))),
		Model:   strings.TrimSpace(t.Model),
		Effort:  strings.ToLower(strings.TrimSpace(t.Effort)),
	}
}

// IsEmpty reports whether both Harness and Model are empty.
func (t ModelRoleTarget) IsEmpty() bool {
	n := t.Normalized()
	return n.Harness == "" && n.Model == ""
}

// Validate checks that a non-empty ModelRoleTarget references a valid structured harness and effort tier.
func (t ModelRoleTarget) Validate(roleName string, allowEmpty bool) error {
	n := t.Normalized()
	if n.Harness == "" && n.Model == "" && n.Effort == "" {
		if allowEmpty {
			return nil
		}
		return NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("role %q fallback target must specify harness", roleName),
			map[string]any{"role": roleName},
		)
	}
	if !IsStructuredHarness(n.Harness) {
		return NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("role %q has invalid harness %q (allowed: codex, omp, opencode, agy, droid)", roleName, t.Harness),
			map[string]any{"role": roleName, "harness": string(t.Harness)},
		)
	}
	if !IsValidRoleEffort(n.Effort) {
		return NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("role %q has invalid effort %q", roleName, t.Effort),
			map[string]any{"role": roleName, "effort": t.Effort},
		)
	}
	return nil
}

// ModelRoleConfig defines a persisted user/host configuration for one model role.
type ModelRoleConfig struct {
	Harness    HarnessKind       `json:"harness,omitempty"`
	Model      string            `json:"model,omitempty"`
	Effort     string            `json:"effort,omitempty"`
	AccessMode AccessMode        `json:"access_mode,omitempty"`
	When       string            `json:"when,omitempty"`
	Ephemeral  *bool             `json:"ephemeral,omitempty"`
	Fallback   []ModelRoleTarget `json:"fallback,omitempty"`
}

// PrimaryTarget returns the role's primary (Harness, Model, Effort) triple.
func (c ModelRoleConfig) PrimaryTarget() ModelRoleTarget {
	return ModelRoleTarget{
		Harness: c.Harness,
		Model:   c.Model,
		Effort:  c.Effort,
	}.Normalized()
}

// HasTarget reports whether a primary harness target is configured.
func (c ModelRoleConfig) HasTarget() bool {
	return c.PrimaryTarget().Harness != ""
}

// EffectiveEphemeral returns the resolved ephemeral lifecycle policy for roleName.
func (c ModelRoleConfig) EffectiveEphemeral(roleName string) bool {
	if c.Ephemeral != nil {
		return *c.Ephemeral
	}
	return DefaultRoleEphemeral(roleName)
}

// EffectiveAccessMode returns the resolved default access mode for roleName.
func (c ModelRoleConfig) EffectiveAccessMode(roleName string) AccessMode {
	if mode := AccessMode(strings.ToLower(strings.TrimSpace(string(c.AccessMode)))); mode != "" {
		return mode
	}
	return DefaultRoleAccessMode(roleName)
}

// Clone returns a deep copy of c.
func (c ModelRoleConfig) Clone() ModelRoleConfig {
	cp := c
	if c.Ephemeral != nil {
		v := *c.Ephemeral
		cp.Ephemeral = &v
	}
	if len(c.Fallback) > 0 {
		cp.Fallback = slices.Clone(c.Fallback)
	}
	return cp
}

// Normalized returns a cleaned copy of c with canonical lowercase harness/effort/access_mode
// and bounded routing hint text.
func (c ModelRoleConfig) Normalized() ModelRoleConfig {
	cp := c.Clone()
	primary := cp.PrimaryTarget()
	cp.Harness = primary.Harness
	cp.Model = primary.Model
	cp.Effort = primary.Effort
	cp.AccessMode = AccessMode(strings.ToLower(strings.TrimSpace(string(cp.AccessMode))))
	cp.When = strings.TrimSpace(cp.When)
	if utf8.RuneCountInString(cp.When) > MaxRoleWhenRunes {
		runes := []rune(cp.When)
		cp.When = strings.TrimSpace(string(runes[:MaxRoleWhenRunes]))
	}
	if len(cp.Fallback) > 0 {
		out := make([]ModelRoleTarget, 0, len(cp.Fallback))
		for _, fb := range cp.Fallback {
			n := fb.Normalized()
			if n.Harness == "" && n.Model == "" && n.Effort == "" {
				continue
			}
			out = append(out, n)
		}
		cp.Fallback = out
	}
	return cp
}

// Validate verifies all fields of c for roleName. Built-in roles may leave Harness empty
// (representing an unconfigured slot); custom roles must specify a valid primary target.
func (c ModelRoleConfig) Validate(roleName string) error {
	if err := ValidateRoleName(roleName); err != nil {
		return err
	}
	normName := NormalizeRoleName(roleName)
	n := c.Normalized()
	allowEmpty := IsBuiltinRole(normName)
	if err := n.PrimaryTarget().Validate(normName, allowEmpty); err != nil {
		return err
	}
	if !IsValidRoleAccessMode(n.AccessMode) {
		return NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("role %q has invalid access_mode %q (allowed: plan, ask, auto_edit, full_auto)", normName, n.AccessMode),
			map[string]any{"role": normName, "access_mode": string(n.AccessMode)},
		)
	}
	if len(n.Fallback) > MaxRoleFallbacks {
		return NewRPCError(
			CodeInvalidParams,
			ErrInvalidParams,
			fmt.Sprintf("role %q exceeds max %d fallback targets", normName, MaxRoleFallbacks),
			map[string]any{"role": normName, "max_fallbacks": MaxRoleFallbacks},
		)
	}
	for i, fb := range n.Fallback {
		if err := fb.Validate(normName, false); err != nil {
			return NewRPCError(
				CodeInvalidParams,
				ErrInvalidParams,
				fmt.Sprintf("role %q fallback[%d]: %s", normName, i, err.Error()),
				map[string]any{"role": normName, "fallback_index": i},
			)
		}
	}
	return nil
}

// ResolvedModelRole is the host-evaluated view of a model role returned by roles.list,
// roles.set, roles.updated, and peer.roles.
type ResolvedModelRole struct {
	Name              string            `json:"name"`
	Builtin           bool              `json:"builtin"`
	Configured        bool              `json:"configured"`
	Target            ModelRoleTarget   `json:"target,omitempty"`
	Fallback          []ModelRoleTarget `json:"fallback,omitempty"`
	EffectiveTarget   ModelRoleTarget   `json:"effective_target,omitempty"`
	FallbackUsed      bool              `json:"fallback_used,omitempty"`
	Available         bool              `json:"available"`
	UnavailableReason string            `json:"unavailable_reason,omitempty"`
	AccessMode        AccessMode        `json:"access_mode,omitempty"`
	When              string            `json:"when,omitempty"`
	Ephemeral         bool              `json:"ephemeral"`
}

// SubagentRunMeta carries structured harness/model/cost/throughput/handoff telemetry
// embedded inside a parent session's canonical WorkLogPayload for Skein-managed subagents.
type SubagentRunMeta struct {
	ChildSessionID  string      `json:"child_session_id,omitempty"`
	Role            string      `json:"role,omitempty"`
	Harness         HarnessKind `json:"harness,omitempty"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	Ephemeral       bool        `json:"ephemeral,omitempty"`
	Prompt          string      `json:"prompt,omitempty"`
	FinalReply      string      `json:"final_reply,omitempty"`
	DurationMs      int64       `json:"duration_ms,omitempty"`
	ActiveStreamMs  int64       `json:"active_stream_ms,omitempty"`
	TTFTMs          int64       `json:"ttft_ms,omitempty"`
	TokensPerSec    float64     `json:"tokens_per_sec,omitempty"`
	Usage           *TokenUsage `json:"usage,omitempty"`
}

// RolesListParams requests resolved host model roles.
type RolesListParams struct {
	Refresh bool `json:"refresh,omitempty"`
}

// RolesListResult returns all built-in and custom model roles resolved against live host catalogs.
type RolesListResult struct {
	Roles []ResolvedModelRole `json:"roles"`
}

// RolesSetParams replaces the host's configured model role map atomically.
type RolesSetParams struct {
	Roles map[string]ModelRoleConfig `json:"roles"`
}

// RolesSetResult returns the updated resolved model roles after atomic persistence.
type RolesSetResult struct {
	Roles []ResolvedModelRole `json:"roles"`
}

// RolesUpdatedPayload is broadcast via NotifyRolesUpdated whenever host model roles change.
type RolesUpdatedPayload struct {
	Roles []ResolvedModelRole `json:"roles"`
}

// PeerRolesParams queries available configured roles visible to a peer session.
type PeerRolesParams struct {
	ProjectID string `json:"project_id,omitempty"`
}

// PeerRolesResult returns configured roles resolved for peer delegation (`skeind peer roles`).
type PeerRolesResult struct {
	Roles []ResolvedModelRole `json:"roles"`
}

// DelegatableRoles filters resolved host model roles to non-default roles that are
// configured and currently available with a concrete structured harness target,
// preserving canonical UI order for `@role` autocomplete and explicit delegation.
func DelegatableRoles(roles []ResolvedModelRole) []ResolvedModelRole {
	if len(roles) == 0 {
		return nil
	}
	out := make([]ResolvedModelRole, 0, len(roles))
	seen := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		if !r.Configured || !r.Available {
			continue
		}
		name := CanonicalRoleName(r.Name)
		if name == "" || name == BuiltinRoleDefault {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		target := r.EffectiveTarget.Normalized()
		if !IsStructuredHarness(target.Harness) {
			continue
		}
		seen[name] = struct{}{}
		cp := r
		cp.Name = name
		cp.EffectiveTarget = target
		out = append(out, cp)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// FormatRoleTargetSummary formats a concise human-readable target label for a role's
// effective target (e.g. "droid/deepseek-v4.1-flash-1017" or "codex/gpt-5.3-codex · medium").
func FormatRoleTargetSummary(t ModelRoleTarget) string {
	n := t.Normalized()
	base := string(n.Harness)
	if n.Model != "" {
		if base != "" {
			base += "/"
		}
		base += n.Model
	}
	if n.Effort != "" && base != "" {
		return base + " · " + n.Effort
	}
	return base
}

// ParseDirectRoleDispatch reports whether a user turn is a direct single-role
// delegation invocation of the form `@<role> <task>` (e.g. `@task implement X`).
//
// It matches only when:
//  1. attachments contains exactly one distinct non-default ContextAttachmentRole slug;
//  2. trimmed prompt starts with `@<token>` whose CanonicalRoleName matches that slug,
//     followed by end-of-string or whitespace (never path separators like `/` or `.`);
//  3. after stripping the leading `@<token>`, either a non-empty task prompt remains
//     or at least one non-role attachment (file/session/image) is present.
//
// Multi-role prompts or prose with embedded `@role` mentions return ok=false so
// the parent session orchestrates them instead.
func ParseDirectRoleDispatch(prompt string, attachments []ContextAttachment) (roleSlug string, taskPrompt string, ok bool) {
	var distinctRoles []string
	hasNonRoleAttachment := false
	for _, att := range attachments {
		kind := strings.ToLower(strings.TrimSpace(att.Kind))
		if kind == ContextAttachmentRole {
			slug := CanonicalRoleName(att.Path)
			if slug == "" || slug == BuiltinRoleDefault {
				continue
			}
			if !slices.Contains(distinctRoles, slug) {
				distinctRoles = append(distinctRoles, slug)
			}
			continue
		}
		if kind != "peer_awareness" && kind != "memory" {
			hasNonRoleAttachment = true
		}
	}
	if len(distinctRoles) != 1 {
		return "", "", false
	}
	targetSlug := distinctRoles[0]

	trimmed := strings.TrimSpace(prompt)
	if !strings.HasPrefix(trimmed, "@") {
		return "", "", false
	}
	rest := trimmed[1:]
	tokenEnd := 0
	for tokenEnd < len(rest) {
		ch := rest[tokenEnd]
		isAlpha := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		if isAlpha || isDigit || ch == '-' || ch == '_' {
			tokenEnd++
			continue
		}
		break
	}
	if tokenEnd == 0 {
		return "", "", false
	}
	leadingToken := rest[:tokenEnd]
	if CanonicalRoleName(leadingToken) != targetSlug {
		return "", "", false
	}
	after := rest[tokenEnd:]
	if len(after) > 0 {
		first := after[0]
		if first != ' ' && first != '\t' && first != '\n' && first != '\r' {
			// Reject path-like prefixes (`@task/foo.go`, `@task.go`) or attached punctuation
			// unless it's a colon/comma separator (e.g. `@task: fix bug` or `@task：修一下`).
			if after[0] == ':' || after[0] == ',' {
				after = after[1:]
			} else if strings.HasPrefix(after, "：") {
				after = strings.TrimPrefix(after, "：")
			} else if strings.HasPrefix(after, "，") {
				after = strings.TrimPrefix(after, "，")
			} else {
				return "", "", false
			}
		}
	}
	cleanedTask := strings.TrimSpace(after)
	if cleanedTask == "" && !hasNonRoleAttachment {
		return "", "", false
	}
	return targetSlug, cleanedTask, true
}
