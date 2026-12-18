package protocol

import (
	"slices"
	"sort"
	"strings"
	"sync"
)

// HarnessDescriptor is the single-source metadata definition for a harness.
// Built-in harnesses are pre-registered at package init, and new/custom harnesses
// can be plugged in via RegisterHarnessDescriptor without editing switch tables
// across daemon, client, desktop, or mobile layers.
type HarnessDescriptor struct {
	Kind                      HarnessKind `json:"kind"`
	DisplayName               string      `json:"display_name"`
	ShortLabel                string      `json:"short_label"`
	QuotaDisplayName          string      `json:"quota_display_name,omitempty"`
	DefaultModelHint          string      `json:"default_model_hint,omitempty"`
	Brand                     BrandID     `json:"brand,omitempty"`
	Aliases                   []string    `json:"aliases,omitempty"`
	SearchAliases             []string    `json:"search_aliases,omitempty"`
	Order                     int         `json:"order"`
	QuotaOrder                int         `json:"quota_order"`
	InputTokensIncludesCached bool        `json:"input_tokens_includes_cached,omitempty"`
	FoldUnsupportedQuotas     bool        `json:"fold_unsupported_quotas,omitempty"`
	Structured                bool        `json:"structured"`
}

var (
	harnessRegMu sync.RWMutex
	harnessReg   = map[HarnessKind]HarnessDescriptor{}
	harnessAlias = map[string]HarnessKind{}
)

func init() {
	builtins := []HarnessDescriptor{
		{
			Kind:                      HarnessCodex,
			DisplayName:               "Codex CLI",
			ShortLabel:                "Codex",
			QuotaDisplayName:          "Codex",
			DefaultModelHint:          "codex app-server",
			Brand:                     BrandCodex,
			SearchAliases:             []string{"codex"},
			Order:                     10,
			QuotaOrder:                10,
			InputTokensIncludesCached: true,
			FoldUnsupportedQuotas:     false,
			Structured:                true,
		},
		{
			Kind:                  HarnessOMP,
			DisplayName:           "OMP",
			ShortLabel:            "OMP",
			QuotaDisplayName:      "OMP",
			DefaultModelHint:      "omp",
			Brand:                 BrandOMP,
			SearchAliases:         []string{"omp", "oh-my-pi"},
			Order:                 20,
			QuotaOrder:            30,
			FoldUnsupportedQuotas: false,
			Structured:            true,
		},
		{
			Kind:                  HarnessOpenCode,
			DisplayName:           "OpenCode",
			ShortLabel:            "OpenCode",
			QuotaDisplayName:      "OpenCode",
			DefaultModelHint:      "opencode",
			Brand:                 BrandOpenCode,
			SearchAliases:         []string{"opencode"},
			Order:                 30,
			QuotaOrder:            50,
			FoldUnsupportedQuotas: true,
			Structured:            true,
		},
		{
			Kind:                  HarnessAntigravity,
			DisplayName:           "Antigravity",
			ShortLabel:            "Antigravity",
			QuotaDisplayName:      "Antigravity",
			DefaultModelHint:      "agy acp",
			Brand:                 BrandAntigravity,
			Aliases:               []string{"antigravity"},
			SearchAliases:         []string{"agy", "antigravity"},
			Order:                 40,
			QuotaOrder:            20,
			FoldUnsupportedQuotas: false,
			Structured:            true,
		},
		{
			Kind:                  HarnessDroid,
			DisplayName:           "Droid",
			ShortLabel:            "Droid",
			QuotaDisplayName:      "Factory Droid",
			DefaultModelHint:      "droid acp",
			Brand:                 BrandDroid,
			Aliases:               []string{"factory"},
			SearchAliases:         []string{"droid", "factory"},
			Order:                 50,
			QuotaOrder:            40,
			FoldUnsupportedQuotas: true,
			Structured:            true,
		},
		{
			Kind:        HarnessPTY,
			DisplayName: "Terminal",
			ShortLabel:  "PTY",
			Order:       999,
			QuotaOrder:  999,
			Structured:  false,
		},
	}
	for _, desc := range builtins {
		RegisterHarnessDescriptor(desc)
	}
}

func cloneHarnessDescriptor(d HarnessDescriptor) HarnessDescriptor {
	cp := d
	if len(d.Aliases) > 0 {
		cp.Aliases = slices.Clone(d.Aliases)
	}
	if len(d.SearchAliases) > 0 {
		cp.SearchAliases = slices.Clone(d.SearchAliases)
	}
	return cp
}

// RegisterHarnessDescriptor registers or updates a HarnessDescriptor in the global protocol
// registry so new harnesses become first-class citizens across validation, config aliases,
// sidebar grouping, quotas, upgrades, and UI projection.
func RegisterHarnessDescriptor(desc HarnessDescriptor) {
	normKind := HarnessKind(strings.ToLower(strings.TrimSpace(string(desc.Kind))))
	if normKind == "" {
		return
	}
	desc.Kind = normKind
	if strings.TrimSpace(desc.DisplayName) == "" {
		desc.DisplayName = string(normKind)
	}
	if strings.TrimSpace(desc.ShortLabel) == "" {
		desc.ShortLabel = desc.DisplayName
	}
	if strings.TrimSpace(desc.QuotaDisplayName) == "" {
		desc.QuotaDisplayName = desc.DisplayName
	}
	if strings.TrimSpace(desc.DefaultModelHint) == "" {
		desc.DefaultModelHint = string(normKind)
	}
	if desc.Order == 0 {
		desc.Order = 500
	}
	if desc.QuotaOrder == 0 {
		desc.QuotaOrder = desc.Order
	}

	var normAliases []string
	seenAlias := map[string]struct{}{string(normKind): {}}
	for _, raw := range desc.Aliases {
		a := strings.ToLower(strings.TrimSpace(raw))
		if a == "" {
			continue
		}
		if _, dup := seenAlias[a]; dup {
			continue
		}
		seenAlias[a] = struct{}{}
		normAliases = append(normAliases, a)
	}
	desc.Aliases = normAliases

	var normSearch []string
	seenSearch := map[string]struct{}{}
	for _, raw := range append([]string{string(normKind), desc.DisplayName, desc.ShortLabel}, desc.SearchAliases...) {
		a := strings.ToLower(strings.TrimSpace(raw))
		if a == "" {
			continue
		}
		if _, dup := seenSearch[a]; dup {
			continue
		}
		seenSearch[a] = struct{}{}
		normSearch = append(normSearch, a)
	}
	desc.SearchAliases = normSearch

	harnessRegMu.Lock()
	// Remove stale aliases if re-registering an existing kind.
	if prev, exists := harnessReg[normKind]; exists {
		for _, old := range prev.Aliases {
			if harnessAlias[old] == normKind {
				delete(harnessAlias, old)
			}
		}
	}
	harnessReg[normKind] = cloneHarnessDescriptor(desc)
	for _, a := range desc.Aliases {
		harnessAlias[a] = normKind
	}
	harnessRegMu.Unlock()
}

// UnregisterHarnessDescriptor removes a custom harness descriptor (primarily for unit tests).
func UnregisterHarnessDescriptor(kind HarnessKind) {
	normKind := HarnessKind(strings.ToLower(strings.TrimSpace(string(kind))))
	if normKind == "" {
		return
	}
	harnessRegMu.Lock()
	if prev, exists := harnessReg[normKind]; exists {
		for _, old := range prev.Aliases {
			if harnessAlias[old] == normKind {
				delete(harnessAlias, old)
			}
		}
		delete(harnessReg, normKind)
	}
	harnessRegMu.Unlock()
}

// NormalizeHarnessKind trims, lowercases, and resolves registered aliases
// (e.g. "antigravity" -> "agy", "factory" -> "droid").
func NormalizeHarnessKind(raw string) HarnessKind {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	harnessRegMu.RLock()
	defer harnessRegMu.RUnlock()
	if target, ok := harnessAlias[trimmed]; ok {
		return target
	}
	return HarnessKind(trimmed)
}

// LookupHarnessDescriptor finds the HarnessDescriptor for a canonical kind or alias.
func LookupHarnessDescriptor(kind HarnessKind) (HarnessDescriptor, bool) {
	norm := NormalizeHarnessKind(string(kind))
	if norm == "" {
		return HarnessDescriptor{}, false
	}
	harnessRegMu.RLock()
	defer harnessRegMu.RUnlock()
	desc, ok := harnessReg[norm]
	if !ok {
		return HarnessDescriptor{}, false
	}
	return cloneHarnessDescriptor(desc), true
}

// AllHarnessDescriptors returns all registered descriptors sorted by (Order, Kind).
func AllHarnessDescriptors() []HarnessDescriptor {
	harnessRegMu.RLock()
	out := make([]HarnessDescriptor, 0, len(harnessReg))
	for _, d := range harnessReg {
		out = append(out, cloneHarnessDescriptor(d))
	}
	harnessRegMu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// StructuredHarnessDescriptors returns all registered structured AI harnesses (excluding pty)
// in stable canonical UI order.
func StructuredHarnessDescriptors() []HarnessDescriptor {
	all := AllHarnessDescriptors()
	out := make([]HarnessDescriptor, 0, len(all))
	for _, d := range all {
		if d.Structured {
			out = append(out, d)
		}
	}
	return out
}

// HarnessDisplayName returns the human-readable display name for kind.
func HarnessDisplayName(kind HarnessKind) string {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.DisplayName
	}
	return strings.TrimSpace(string(kind))
}

// HarnessShortLabel returns the compact badge/tab label for kind.
func HarnessShortLabel(kind HarnessKind) string {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.ShortLabel
	}
	return strings.TrimSpace(string(kind))
}

// HarnessQuotaDisplayName returns the canonical display name used on quota cards.
func HarnessQuotaDisplayName(kind HarnessKind) string {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.QuotaDisplayName
	}
	return strings.TrimSpace(string(kind))
}

// HarnessDefaultModelHint returns the fallback model/command hint label when a harness has no probed models yet.
func HarnessDefaultModelHint(kind HarnessKind) string {
	if d, ok := LookupHarnessDescriptor(kind); ok && d.DefaultModelHint != "" {
		return d.DefaultModelHint
	}
	if s := strings.TrimSpace(string(kind)); s != "" {
		return s
	}
	return string(HarnessCodex)
}

// HarnessOrder returns the canonical UI/sidebar sort rank for kind.
func HarnessOrder(kind HarnessKind) int {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.Order
	}
	return 900
}

// HarnessQuotaOrder returns the canonical quota card sort rank for kind.
func HarnessQuotaOrder(kind HarnessKind) int {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.QuotaOrder
	}
	return 900
}

// HarnessAliases returns all config/CLI aliases registered for kind (excluding kind itself).
func HarnessAliases(kind HarnessKind) []string {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.Aliases
	}
	return nil
}

// HarnessSearchMatches reports whether queryLower matches kind's canonical name, display name, or search aliases.
func HarnessSearchMatches(kind HarnessKind, queryLower string) bool {
	q := strings.ToLower(strings.TrimSpace(queryLower))
	if q == "" {
		return true
	}
	if d, ok := LookupHarnessDescriptor(kind); ok {
		for _, alias := range d.SearchAliases {
			if strings.Contains(alias, q) {
				return true
			}
		}
		return false
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(string(kind))), q)
}

// HarnessInputTokensIncludesCached reports whether kind reports prompt input_tokens
// inclusive of cached_tokens (requiring OpenAI-style cache hit rate denominator math).
func HarnessInputTokensIncludesCached(kind HarnessKind) bool {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.InputTokensIncludesCached
	}
	return false
}

// HarnessFoldsUnsupportedQuotas reports whether a 0-window QuotaStatusUnsupported entry
// for kind should fold into the compact unsupported-harnesses footnote in unfiltered views.
// Newly plugged-in harnesses default to true unless explicitly marked multi-provider.
func HarnessFoldsUnsupportedQuotas(kind HarnessKind) bool {
	if d, ok := LookupHarnessDescriptor(kind); ok {
		return d.FoldUnsupportedQuotas
	}
	return true
}
