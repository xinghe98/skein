package acp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

type acpLegacyModel struct {
	ModelId     string   `json:"modelId"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Meta        acp.Meta `json:"_meta,omitempty"`
}

type acpLegacyModels struct {
	AvailableModels []acpLegacyModel `json:"availableModels,omitempty"`
	CurrentModelId  string           `json:"currentModelId,omitempty"`
}

type acpRawInitResponse struct {
	ProtocolVersion   int                   `json:"protocolVersion,omitempty"`
	AgentCapabilities acp.AgentCapabilities `json:"agentCapabilities,omitempty"`
	AuthMethods       []acp.AuthMethod      `json:"authMethods,omitempty"`
}

type acpRawSessionResponse struct {
	SessionId     acp.SessionId         `json:"sessionId,omitempty"`
	ConfigOptions []json.RawMessage     `json:"configOptions,omitempty"`
	Models        *acpLegacyModels      `json:"models,omitempty"`
	Modes         *acp.SessionModeState `json:"modes,omitempty"`
}

type acpSelectItem struct {
	Value             string
	Name              string
	Description       string
	Group             string
	HasMetaEfforts    bool
	MetaEfforts       []string
	MetaDefaultEffort string
	MetaProvider      string
}

type acpFactoryAgentCapabilitiesMeta struct {
	ModelsList         bool `json:"modelsList"`
	PromptWhileRunning bool `json:"promptWhileRunning"`
	MessageRetraction  bool `json:"messageRetraction"`
}

func parseFactoryAgentCapsMeta(meta acp.Meta) (acpFactoryAgentCapabilitiesMeta, bool) {
	if len(meta) == 0 {
		return acpFactoryAgentCapabilitiesMeta{}, false
	}
	var f acpFactoryAgentCapabilitiesMeta
	if err := meta.Get("factory", &f); err != nil {
		return acpFactoryAgentCapabilitiesMeta{}, false
	}
	return f, true
}

func acpMetaSupportsFactoryModelsList(meta acp.Meta) bool {
	f, ok := parseFactoryAgentCapsMeta(meta)
	return ok && f.ModelsList
}

func acpAgentCapsSupportsPromptWhileRunning(meta acp.Meta) bool {
	f, ok := parseFactoryAgentCapsMeta(meta)
	return ok && f.PromptWhileRunning
}

// normalizeFactoryReasoningEfforts normalizes and orders reasoning effort levels,
// treating models whose ONLY supported levels are "none"/"off" as non-reasoning (nil).
func normalizeFactoryReasoningEfforts(raw []string) []string {
	sorted := adapter.SortEffortLevels(raw)
	if len(sorted) == 0 {
		return nil
	}
	hasReasoning := false
	for _, lvl := range sorted {
		if lvl != "none" && lvl != "off" {
			hasReasoning = true
			break
		}
	}
	if !hasReasoning {
		return nil
	}
	return sorted
}

func parseFactoryModelMeta(meta acp.Meta) (efforts []string, defaultEffort, provider string, hasExplicitEfforts bool) {
	if len(meta) == 0 {
		return nil, "", "", false
	}
	var f struct {
		SupportedReasoningEfforts []string `json:"supportedReasoningEfforts"`
		DefaultReasoningEffort    string   `json:"defaultReasoningEffort"`
		ModelProvider             string   `json:"modelProvider"`
	}
	if err := meta.Get("factory", &f); err != nil {
		return nil, "", "", false
	}
	if f.SupportedReasoningEfforts != nil {
		hasExplicitEfforts = true
		efforts = normalizeFactoryReasoningEfforts(f.SupportedReasoningEfforts)
	}
	if def := adapter.NormalizeEffortLevel(f.DefaultReasoningEffort); def != "" {
		if len(efforts) == 0 && !hasExplicitEfforts {
			if def != "none" && def != "off" {
				defaultEffort = def
			}
		} else if len(efforts) > 0 && slices.Contains(efforts, def) {
			defaultEffort = def
		}
	}
	provider = strings.TrimSpace(f.ModelProvider)
	return efforts, defaultEffort, provider, hasExplicitEfforts
}

type factoryModelEntry struct {
	ID                        string   `json:"id"`
	DisplayName               string   `json:"displayName,omitempty"`
	ShortDisplayName          string   `json:"shortDisplayName,omitempty"`
	ModelProvider             string   `json:"modelProvider,omitempty"`
	SupportedReasoningEfforts []string `json:"supportedReasoningEfforts,omitempty"`
	DefaultReasoningEffort    string   `json:"defaultReasoningEffort,omitempty"`
	IsCustom                  bool     `json:"isCustom,omitempty"`
	Disabled                  bool     `json:"disabled,omitempty"`
}

func extractFactoryModelsList(raw json.RawMessage, preferredDefaultID string) []protocol.ModelInfo {
	var payload struct {
		Models []factoryModelEntry `json:"models"`
	}
	if len(bytes.TrimSpace(raw)) == 0 || json.Unmarshal(raw, &payload) != nil || len(payload.Models) == 0 {
		return nil
	}

	out := make([]protocol.ModelInfo, 0, len(payload.Models))
	seen := make(map[string]struct{}, len(payload.Models))
	for _, m := range payload.Models {
		if m.Disabled {
			continue
		}
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		displayName := nonEmpty(strings.TrimSpace(m.DisplayName), strings.TrimSpace(m.ShortDisplayName), id)
		provider := adapter.InferProviderFromModelID(id, displayName)
		if provider == "" {
			provider = adapter.NormalizeProviderName(m.ModelProvider)
		}

		efforts := normalizeFactoryReasoningEfforts(m.SupportedReasoningEfforts)
		reasoningEffort := ""
		if def := adapter.NormalizeEffortLevel(m.DefaultReasoningEffort); def != "" && len(efforts) > 0 && slices.Contains(efforts, def) {
			reasoningEffort = def
		}

		out = append(out, protocol.ModelInfo{
			ID:              id,
			DisplayName:     displayName,
			Provider:        provider,
			ReasoningEffort: reasoningEffort,
			Efforts:         efforts,
		})
	}
	if len(out) == 0 {
		return nil
	}

	defaultIdx := -1
	if pref := strings.TrimSpace(preferredDefaultID); pref != "" {
		for i := range out {
			if strings.EqualFold(out[i].ID, pref) {
				defaultIdx = i
				break
			}
		}
	}
	if defaultIdx < 0 {
		for i := range out {
			if strings.EqualFold(out[i].ID, "claude-opus-5-5") {
				defaultIdx = i
				break
			}
		}
	}
	if defaultIdx >= 0 {
		out[defaultIdx].Default = true
		if defaultIdx > 0 {
			def := out[defaultIdx]
			copy(out[1:defaultIdx+1], out[0:defaultIdx])
			out[0] = def
		}
	}
	return out
}

func readFactoryDefaultModelID() string {
	var candidates []string
	if factoryHome := strings.TrimSpace(os.Getenv("FACTORY_HOME")); factoryHome != "" {
		candidates = append(candidates, filepath.Join(factoryHome, "settings.json"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		candidates = append(candidates, filepath.Join(home, ".factory", "settings.json"))
	}
	if xdgCfg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgCfg != "" {
		candidates = append(candidates, filepath.Join(xdgCfg, "factory", "settings.json"))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var settings struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(data, &settings) == nil {
			if m := strings.TrimSpace(settings.Model); m != "" {
				return m
			}
		}
	}
	return ""
}

type acpConfigSelect struct {
	ID           string
	Name         string
	Category     string
	CurrentValue string
	Items        []acpSelectItem
}

type acpCollapsedVariant struct {
	BaseID string
	Effort string
}

type acpExtractedModels struct {
	Models               []protocol.ModelInfo
	ModelConfigID        acp.SessionConfigId
	ThoughtConfigID      acp.SessionConfigId
	ThoughtOptions       []string
	ThoughtWireValues    map[string]string // normalized effort -> raw upstream value
	CurrentModel         string
	CurrentEffort        string
	VariantByModelEffort map[string]map[string]string // lower(baseID) -> normalized effort -> raw upstream value
	VariantToBase        map[string]acpCollapsedVariant
}

func parseRawConfigOptions(raw []json.RawMessage) []acpConfigSelect {
	if len(raw) == 0 {
		return nil
	}
	out := make([]acpConfigSelect, 0, len(raw))
	for _, entry := range raw {
		var opt struct {
			ID           string            `json:"id"`
			Name         string            `json:"name"`
			Type         string            `json:"type"`
			Category     string            `json:"category"`
			CurrentValue string            `json:"currentValue"`
			Options      []json.RawMessage `json:"options"`
		}
		if err := json.Unmarshal(entry, &opt); err != nil {
			continue
		}
		if opt.Type != "" && opt.Type != "select" {
			continue
		}
		if opt.Type == "" && len(opt.Options) == 0 {
			continue
		}
		sel := acpConfigSelect{
			ID:           strings.TrimSpace(opt.ID),
			Name:         strings.TrimSpace(opt.Name),
			Category:     strings.TrimSpace(opt.Category),
			CurrentValue: strings.TrimSpace(opt.CurrentValue),
		}
		for _, rawOpt := range opt.Options {
			var item struct {
				Group       string   `json:"group"`
				Name        string   `json:"name"`
				Value       string   `json:"value"`
				Description string   `json:"description"`
				Meta        acp.Meta `json:"_meta"`
				Options     []struct {
					Value       string   `json:"value"`
					Name        string   `json:"name"`
					Description string   `json:"description"`
					Meta        acp.Meta `json:"_meta"`
				} `json:"options"`
			}
			if err := json.Unmarshal(rawOpt, &item); err != nil {
				continue
			}
			if len(item.Options) > 0 || strings.TrimSpace(item.Group) != "" {
				grpName := nonEmpty(strings.TrimSpace(item.Name), strings.TrimSpace(item.Group))
				for _, child := range item.Options {
					val := strings.TrimSpace(child.Value)
					if val == "" {
						continue
					}
					metaEffs, metaDef, metaProv, hasMeta := parseFactoryModelMeta(child.Meta)
					sel.Items = append(sel.Items, acpSelectItem{
						Value:             val,
						Name:              strings.TrimSpace(child.Name),
						Description:       strings.TrimSpace(child.Description),
						Group:             grpName,
						HasMetaEfforts:    hasMeta,
						MetaEfforts:       metaEffs,
						MetaDefaultEffort: metaDef,
						MetaProvider:      metaProv,
					})
				}
				continue
			}
			val := strings.TrimSpace(item.Value)
			if val == "" {
				continue
			}
			metaEffs, metaDef, metaProv, hasMeta := parseFactoryModelMeta(item.Meta)
			sel.Items = append(sel.Items, acpSelectItem{
				Value:             val,
				Name:              strings.TrimSpace(item.Name),
				Description:       strings.TrimSpace(item.Description),
				HasMetaEfforts:    hasMeta,
				MetaEfforts:       metaEffs,
				MetaDefaultEffort: metaDef,
				MetaProvider:      metaProv,
			})
		}
		out = append(out, sel)
	}
	return out
}

func fromSDKConfigOptions(opts []acp.SessionConfigOption) []acpConfigSelect {
	if len(opts) == 0 {
		return nil
	}
	out := make([]acpConfigSelect, 0, len(opts))
	for _, opt := range opts {
		sel := opt.Select
		if sel == nil {
			continue
		}
		cat := ""
		if sel.Category != nil {
			cat = string(*sel.Category)
		}
		parsed := acpConfigSelect{
			ID:           strings.TrimSpace(string(sel.Id)),
			Name:         strings.TrimSpace(sel.Name),
			Category:     strings.TrimSpace(cat),
			CurrentValue: strings.TrimSpace(string(sel.CurrentValue)),
		}
		if sel.Options.Ungrouped != nil {
			for _, item := range *sel.Options.Ungrouped {
				val := strings.TrimSpace(string(item.Value))
				if val == "" {
					continue
				}
				desc := ""
				if item.Description != nil {
					desc = strings.TrimSpace(*item.Description)
				}
				metaEffs, metaDef, metaProv, hasMeta := parseFactoryModelMeta(item.Meta)
				parsed.Items = append(parsed.Items, acpSelectItem{
					Value:             val,
					Name:              strings.TrimSpace(item.Name),
					Description:       desc,
					HasMetaEfforts:    hasMeta,
					MetaEfforts:       metaEffs,
					MetaDefaultEffort: metaDef,
					MetaProvider:      metaProv,
				})
			}
		} else if sel.Options.Grouped != nil {
			for _, grp := range *sel.Options.Grouped {
				grpName := nonEmpty(strings.TrimSpace(grp.Name), strings.TrimSpace(string(grp.Group)))
				for _, item := range grp.Options {
					val := strings.TrimSpace(string(item.Value))
					if val == "" {
						continue
					}
					desc := ""
					if item.Description != nil {
						desc = strings.TrimSpace(*item.Description)
					}
					metaEffs, metaDef, metaProv, hasMeta := parseFactoryModelMeta(item.Meta)
					parsed.Items = append(parsed.Items, acpSelectItem{
						Value:             val,
						Name:              strings.TrimSpace(item.Name),
						Description:       desc,
						Group:             grpName,
						HasMetaEfforts:    hasMeta,
						MetaEfforts:       metaEffs,
						MetaDefaultEffort: metaDef,
						MetaProvider:      metaProv,
					})
				}
			}
		}
		out = append(out, parsed)
	}
	return out
}

var idEffortSuffixes = []struct {
	suffix string
	effort string
}{
	{"extra-high", "xhigh"},
	{"extra_high", "xhigh"},
	{"extrahigh", "xhigh"},
	{"x-high", "xhigh"},
	{"x_high", "xhigh"},
	{"xhigh", "xhigh"},
	{"extra", "xhigh"},
	{"minimal", "minimal"},
	{"medium", "medium"},
	{"ultra", "ultra"},
	{"high", "high"},
	{"none", "none"},
	{"low", "low"},
	{"max", "max"},
	{"off", "off"},
}

func stripEffortSuffixFromID(id, wantEffort string) string {
	trimmed := strings.TrimSpace(id)
	lower := strings.ToLower(trimmed)
	for _, entry := range idEffortSuffixes {
		if entry.effort != wantEffort {
			continue
		}
		for _, sep := range []string{"-", "_", ":"} {
			tail := sep + entry.suffix
			if strings.HasSuffix(lower, tail) && len(trimmed) > len(tail) {
				return trimmed[:len(trimmed)-len(tail)]
			}
		}
	}
	return trimmed
}

func stripAnyEffortSuffixFromID(id string) (baseID, effort string, ok bool) {
	trimmed := strings.TrimSpace(id)
	lower := strings.ToLower(trimmed)
	for _, entry := range idEffortSuffixes {
		for _, sep := range []string{"-", "_", ":"} {
			tail := sep + entry.suffix
			if strings.HasSuffix(lower, tail) && len(trimmed) > len(tail) {
				return trimmed[:len(trimmed)-len(tail)], entry.effort, true
			}
		}
	}
	return trimmed, "", false
}

// splitEffortSuffix extracts a trailing effort suffix from an ACP model display
// name (e.g. `"Gemini 4 Neon (XHigh)"`) or model ID (e.g. `"gemini-4-neon-xhigh"`).
func splitEffortSuffix(id, name string) (baseID, baseName, effort string, ok bool) {
	baseID, baseName, effort, ok, _ = splitEffortSuffixDetailed(id, name)
	return baseID, baseName, effort, ok
}

func splitEffortSuffixDetailed(id, name string) (baseID, baseName, effort string, ok, fromNameParen bool) {
	trimmedID := strings.TrimSpace(id)
	trimmedName := strings.TrimSpace(name)

	if strings.HasSuffix(trimmedName, ")") {
		if openIdx := strings.LastIndexByte(trimmedName, '('); openIdx > 0 {
			label := trimmedName[openIdx+1 : len(trimmedName)-1]
			if eff := adapter.NormalizeEffortLevel(label); eff != "" {
				bName := strings.TrimSpace(trimmedName[:openIdx])
				bID := stripEffortSuffixFromID(trimmedID, eff)
				if bID == "" {
					bID = trimmedID
				}
				return bID, bName, eff, true, true
			}
		}
	}

	if bID, eff, matched := stripAnyEffortSuffixFromID(trimmedID); matched && bID != "" {
		return bID, trimmedName, eff, true, false
	}
	return trimmedID, trimmedName, "", false, false
}

func extractProviderAndDisplayName(id, rawName, group string) (provider, displayName string) {
	displayName = strings.TrimSpace(rawName)
	groupTrimmed := strings.TrimSpace(group)

	if groupTrimmed != "" {
		provider = adapter.NormalizeProviderName(groupTrimmed)
		if provPart, rest, ok := strings.Cut(displayName, "/"); ok &&
			strings.TrimSpace(provPart) != "" &&
			strings.TrimSpace(rest) != "" &&
			!strings.HasSuffix(provPart, " ") &&
			!strings.HasPrefix(rest, " ") &&
			strings.EqualFold(adapter.NormalizeProviderName(provPart), provider) {
			displayName = strings.TrimSpace(rest)
		}
	} else if provPart, rest, ok := strings.Cut(displayName, "/"); ok &&
		strings.TrimSpace(provPart) != "" &&
		strings.TrimSpace(rest) != "" &&
		!strings.HasSuffix(provPart, " ") &&
		!strings.HasPrefix(rest, " ") {
		provider = adapter.NormalizeProviderName(provPart)
		displayName = strings.TrimSpace(rest)
	}

	if provider == "" {
		provider = adapter.InferProviderFromModelID(id, displayName)
	}
	if displayName == "" {
		displayName = id
	}
	return provider, displayName
}

func extractACPModels(selects []acpConfigSelect, legacy *acpLegacyModels, profile harnessProfile) acpExtractedModels {
	var res acpExtractedModels

	var modelSel, thoughtSel *acpConfigSelect
	for i := range selects {
		sel := &selects[i]
		isModel := strings.EqualFold(sel.Category, string(acp.SessionConfigOptionCategoryModel)) ||
			strings.EqualFold(sel.ID, "model")
		isThought := strings.EqualFold(sel.Category, string(acp.SessionConfigOptionCategoryThoughtLevel)) ||
			strings.EqualFold(sel.ID, "thought_level") ||
			strings.EqualFold(sel.ID, "thinking_level") ||
			strings.EqualFold(sel.ID, "reasoning_effort")
		if isModel && modelSel == nil {
			modelSel = sel
		}
		if isThought && thoughtSel == nil {
			thoughtSel = sel
		}
	}

	var thoughtEfforts []string
	if thoughtSel != nil {
		res.ThoughtConfigID = acp.SessionConfigId(thoughtSel.ID)
		res.ThoughtWireValues = make(map[string]string, len(thoughtSel.Items))
		rawThought := make([]string, 0, len(thoughtSel.Items))
		for _, item := range thoughtSel.Items {
			val := strings.TrimSpace(item.Value)
			if val == "" {
				continue
			}
			res.ThoughtOptions = append(res.ThoughtOptions, val)
			if norm := adapter.NormalizeEffortLevel(val); norm != "" {
				rawThought = append(rawThought, norm)
				if _, exists := res.ThoughtWireValues[norm]; !exists {
					res.ThoughtWireValues[norm] = val
				}
			} else if norm := adapter.NormalizeEffortLevel(item.Name); norm != "" {
				rawThought = append(rawThought, norm)
				if _, exists := res.ThoughtWireValues[norm]; !exists {
					res.ThoughtWireValues[norm] = val
				}
			}
		}
		thoughtEfforts = adapter.SortEffortLevels(rawThought)
		if cur := adapter.NormalizeEffortLevel(thoughtSel.CurrentValue); cur != "" {
			res.CurrentEffort = cur
		} else {
			res.CurrentEffort = strings.TrimSpace(thoughtSel.CurrentValue)
		}
	}

	// Parse legacy `models.availableModels` into exact per-base-model effort lists
	// and optional per-model `_meta.factory` reasoning metadata.
	hasLegacy := legacy != nil && len(legacy.AvailableModels) > 0
	legacyEffortsByID := make(map[string][]string)
	legacyEffortsByName := make(map[string][]string)
	legacyKnownIDs := make(map[string]bool)
	legacyHasMetaEffortsByID := make(map[string]bool)
	legacyMetaEffortsByID := make(map[string][]string)
	legacyMetaDefaultByID := make(map[string]string)
	legacyMetaProviderByID := make(map[string]string)
	var legCurBase, legCurEff string

	type parsedLegacyModel struct {
		raw               acpLegacyModel
		baseID            string
		baseName          string
		effort            string
		matched           bool
		fromNameParen     bool
		hasMetaEfforts    bool
		metaEfforts       []string
		metaDefaultEffort string
		metaProvider      string
	}
	var parsedLegacy []parsedLegacyModel
	legacyGroupCount := make(map[string]int)

	if legacy != nil {
		parsedLegacy = make([]parsedLegacyModel, len(legacy.AvailableModels))
		for i, lm := range legacy.AvailableModels {
			mEffs, mDef, mProv, hasMeta := parseFactoryModelMeta(lm.Meta)
			pl := parsedLegacyModel{
				raw:               lm,
				baseID:            strings.TrimSpace(lm.ModelId),
				baseName:          strings.TrimSpace(lm.Name),
				hasMetaEfforts:    hasMeta,
				metaEfforts:       mEffs,
				metaDefaultEffort: mDef,
				metaProvider:      mProv,
			}
			if !hasMeta {
				bID, bName, eff, matched, fromParen := splitEffortSuffixDetailed(lm.ModelId, lm.Name)
				pl.baseID = bID
				pl.baseName = bName
				pl.effort = eff
				pl.matched = matched
				pl.fromNameParen = fromParen
				if matched && bID != "" {
					legacyGroupCount[strings.ToLower(strings.TrimSpace(bID))]++
				}
			}
			parsedLegacy[i] = pl
		}

		curRaw := strings.TrimSpace(legacy.CurrentModelId)
		for _, pl := range parsedLegacy {
			rawID := strings.TrimSpace(pl.raw.ModelId)
			rawKey := strings.ToLower(rawID)
			collapse := !pl.hasMetaEfforts && pl.matched && pl.effort != "" &&
				(legacyGroupCount[strings.ToLower(strings.TrimSpace(pl.baseID))] >= 2 || pl.fromNameParen)

			if collapse {
				idKey := strings.ToLower(strings.TrimSpace(pl.baseID))
				if idKey != "" {
					legacyKnownIDs[idKey] = true
					legacyEffortsByID[idKey] = append(legacyEffortsByID[idKey], pl.effort)
				}
				if nameKey := strings.ToLower(strings.TrimSpace(pl.baseName)); nameKey != "" {
					legacyEffortsByName[nameKey] = append(legacyEffortsByName[nameKey], pl.effort)
				}
				if curRaw != "" && strings.EqualFold(rawID, curRaw) {
					legCurBase = pl.baseID
					legCurEff = pl.effort
				}
			} else {
				if rawKey != "" {
					legacyKnownIDs[rawKey] = true
					if pl.hasMetaEfforts {
						legacyHasMetaEffortsByID[rawKey] = true
						legacyMetaEffortsByID[rawKey] = pl.metaEfforts
						legacyMetaDefaultByID[rawKey] = pl.metaDefaultEffort
					}
					if pl.metaProvider != "" {
						legacyMetaProviderByID[rawKey] = pl.metaProvider
					}
				}
				if curRaw != "" && strings.EqualFold(rawID, curRaw) {
					legCurBase = rawID
					legCurEff = ""
				}
			}
		}
		if curRaw != "" && legCurBase == "" {
			bID, _, eff, matched, _ := splitEffortSuffixDetailed(curRaw, "")
			if matched && legacyGroupCount[strings.ToLower(strings.TrimSpace(bID))] >= 2 {
				legCurBase = bID
				legCurEff = eff
			} else {
				legCurBase = curRaw
			}
		}
	}
	hasLegacyEffortCatalog := len(legacyEffortsByID) > 0 || len(legacyEffortsByName) > 0

	if modelSel != nil {
		res.ModelConfigID = acp.SessionConfigId(modelSel.ID)
	}

	type baseCandidate struct {
		id                string
		name              string
		group             string
		collapsedEfforts  []string
		hasMetaEfforts    bool
		metaEfforts       []string
		metaDefaultEffort string
		metaProvider      string
	}

	var candidates []baseCandidate
	if modelSel != nil && len(modelSel.Items) > 0 {
		// Drop synthetic "default" option when real options exist.
		hasReal := false
		for _, item := range modelSel.Items {
			if !strings.EqualFold(strings.TrimSpace(item.Value), "default") {
				hasReal = true
				break
			}
		}
		filtered := make([]acpSelectItem, 0, len(modelSel.Items))
		for _, item := range modelSel.Items {
			if hasReal && strings.EqualFold(strings.TrimSpace(item.Value), "default") {
				continue
			}
			filtered = append(filtered, item)
		}

		// Detect Antigravity 1.2-style effort-suffixed entries directly inside configOptions[model].
		// Never split models that carry explicit per-model `_meta.factory` reasoning metadata.
		type parsedOption struct {
			item   acpSelectItem
			baseID string
			bName  string
			effort string
			parsed bool
		}
		parsedOpts := make([]parsedOption, len(filtered))
		effortGroupCount := make(map[string]int)
		for i, item := range filtered {
			if item.HasMetaEfforts {
				parsedOpts[i] = parsedOption{
					item:   item,
					baseID: item.Value,
					bName:  item.Name,
					parsed: false,
				}
				continue
			}
			bID, bName, eff, ok := splitEffortSuffix(item.Value, item.Name)
			parsedOpts[i] = parsedOption{
				item:   item,
				baseID: bID,
				bName:  bName,
				effort: eff,
				parsed: ok,
			}
			if ok && bID != "" {
				effortGroupCount[strings.ToLower(bID)]++
			}
		}

		seenBase := make(map[string]int, len(parsedOpts))
		for _, po := range parsedOpts {
			lowerBase := strings.ToLower(po.baseID)
			if po.parsed && !po.item.HasMetaEfforts && effortGroupCount[lowerBase] >= 2 {
				if res.VariantByModelEffort == nil {
					res.VariantByModelEffort = make(map[string]map[string]string)
					res.VariantToBase = make(map[string]acpCollapsedVariant)
				}
				if res.VariantByModelEffort[lowerBase] == nil {
					res.VariantByModelEffort[lowerBase] = make(map[string]string)
				}
				res.VariantByModelEffort[lowerBase][po.effort] = po.item.Value
				res.VariantToBase[po.item.Value] = acpCollapsedVariant{
					BaseID: po.baseID,
					Effort: po.effort,
				}
				if idx, exists := seenBase[lowerBase]; exists {
					candidates[idx].collapsedEfforts = append(candidates[idx].collapsedEfforts, po.effort)
				} else {
					seenBase[lowerBase] = len(candidates)
					candidates = append(candidates, baseCandidate{
						id:               po.baseID,
						name:             nonEmpty(po.bName, po.baseID),
						group:            po.item.Group,
						collapsedEfforts: []string{po.effort},
					})
				}
				continue
			}

			valKey := strings.ToLower(po.item.Value)
			if _, exists := seenBase[valKey]; exists {
				continue
			}
			seenBase[valKey] = len(candidates)

			hasMetaEff := po.item.HasMetaEfforts
			metaEffs := po.item.MetaEfforts
			metaDef := po.item.MetaDefaultEffort
			metaProv := po.item.MetaProvider
			if !hasMetaEff && legacyHasMetaEffortsByID[valKey] {
				hasMetaEff = true
				metaEffs = legacyMetaEffortsByID[valKey]
				if metaDef == "" {
					metaDef = legacyMetaDefaultByID[valKey]
				}
			}
			if metaProv == "" {
				metaProv = legacyMetaProviderByID[valKey]
			}
			candidates = append(candidates, baseCandidate{
				id:                po.item.Value,
				name:              nonEmpty(po.item.Name, po.item.Value),
				group:             po.item.Group,
				hasMetaEfforts:    hasMetaEff,
				metaEfforts:       metaEffs,
				metaDefaultEffort: metaDef,
				metaProvider:      metaProv,
			})
		}

		curVal := strings.TrimSpace(modelSel.CurrentValue)
		if v, ok := res.VariantToBase[curVal]; ok {
			res.CurrentModel = v.BaseID
			if res.CurrentEffort == "" {
				res.CurrentEffort = v.Effort
			}
		} else if curVal != "" && !strings.EqualFold(curVal, "default") {
			res.CurrentModel = curVal
		}
		if res.CurrentModel == "" && legCurBase != "" {
			res.CurrentModel = legCurBase
		}
		if res.CurrentEffort == "" && legCurEff != "" {
			res.CurrentEffort = legCurEff
		}
	} else if hasLegacy {
		// Fallback: build models directly from `legacyModels.AvailableModels`.
		seenBase := make(map[string]int, len(parsedLegacy))
		for _, pl := range parsedLegacy {
			collapse := !pl.hasMetaEfforts && pl.matched && pl.effort != "" &&
				(legacyGroupCount[strings.ToLower(strings.TrimSpace(pl.baseID))] >= 2 || pl.fromNameParen)

			candID := strings.TrimSpace(pl.raw.ModelId)
			candName := strings.TrimSpace(pl.raw.Name)
			var effs []string
			if collapse {
				candID = pl.baseID
				candName = pl.baseName
				effs = []string{pl.effort}
			}
			if candID == "" {
				continue
			}
			key := strings.ToLower(candID)
			if idx, exists := seenBase[key]; exists {
				if len(effs) > 0 {
					candidates[idx].collapsedEfforts = append(candidates[idx].collapsedEfforts, effs...)
				}
				continue
			}
			seenBase[key] = len(candidates)
			candidates = append(candidates, baseCandidate{
				id:                candID,
				name:              nonEmpty(candName, candID),
				collapsedEfforts:  effs,
				hasMetaEfforts:    pl.hasMetaEfforts,
				metaEfforts:       pl.metaEfforts,
				metaDefaultEffort: pl.metaDefaultEffort,
				metaProvider:      pl.metaProvider,
			})
		}
		if res.CurrentModel == "" {
			res.CurrentModel = legCurBase
		}
		if res.CurrentEffort == "" {
			res.CurrentEffort = legCurEff
		}
	}

	if len(candidates) == 0 {
		return res
	}

	out := make([]protocol.ModelInfo, 0, len(candidates))
	defaultIdx := -1
	for _, c := range candidates {
		provider, displayName := extractProviderAndDisplayName(c.id, c.name, c.group)
		if provider == "" && c.metaProvider != "" {
			provider = adapter.NormalizeProviderName(c.metaProvider)
		}
		if provider == "" && profile.kind == protocol.HarnessDroid {
			provider = "Factory"
		}

		var efforts []string
		switch {
		case c.hasMetaEfforts:
			efforts = slices.Clone(c.metaEfforts)
		case len(c.collapsedEfforts) > 0:
			efforts = adapter.SortEffortLevels(c.collapsedEfforts)
		case hasLegacyEffortCatalog:
			idKey := strings.ToLower(c.id)
			if rawEffs := legacyEffortsByID[idKey]; len(rawEffs) > 0 {
				efforts = adapter.SortEffortLevels(rawEffs)
			} else if !legacyKnownIDs[idKey] {
				if rawEffs := legacyEffortsByName[strings.ToLower(displayName)]; len(rawEffs) > 0 {
					efforts = adapter.SortEffortLevels(rawEffs)
				}
			}
		case len(thoughtEfforts) > 0:
			efforts = slices.Clone(thoughtEfforts)
		}

		isDefault := false
		if res.CurrentModel != "" && defaultIdx < 0 && strings.EqualFold(c.id, res.CurrentModel) {
			isDefault = true
			defaultIdx = len(out)
		}

		reasoningEffort := ""
		if len(efforts) > 0 {
			switch {
			case isDefault && res.CurrentEffort != "" && slices.Contains(efforts, res.CurrentEffort):
				reasoningEffort = res.CurrentEffort
			case c.metaDefaultEffort != "" && slices.Contains(efforts, c.metaDefaultEffort):
				reasoningEffort = c.metaDefaultEffort
			case res.CurrentEffort != "" && slices.Contains(efforts, res.CurrentEffort):
				reasoningEffort = res.CurrentEffort
			}
		}

		out = append(out, protocol.ModelInfo{
			ID:              c.id,
			DisplayName:     displayName,
			Provider:        provider,
			ReasoningEffort: reasoningEffort,
			Efforts:         efforts,
			Default:         isDefault,
		})
	}

	if defaultIdx > 0 {
		def := out[defaultIdx]
		copy(out[1:defaultIdx+1], out[0:defaultIdx])
		out[0] = def
	}
	res.Models = out
	return res
}

func modelInfosEqual(a, b []protocol.ModelInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID ||
			a[i].DisplayName != b[i].DisplayName ||
			a[i].Provider != b[i].Provider ||
			a[i].ReasoningEffort != b[i].ReasoningEffort ||
			a[i].Default != b[i].Default ||
			!slices.Equal(a[i].Efforts, b[i].Efforts) {
			return false
		}
	}
	return true
}

const maxTeeLineBytes = 4 * 1024 * 1024

// acpStdoutTeeReader transparently inspects line-delimited JSON frames emitted
// on stdout during the ACP handshake so we can capture legacy `result.models`
// payloads dropped by `acp-go-sdk v0.20.0`, then switches to zero-overhead
// pass-through once handshake completes.
type acpStdoutTeeReader struct {
	r         io.Reader
	capturing atomic.Bool
	mu        sync.Mutex
	pending   []byte
	oversized bool
	onLine    func([]byte)
}

func newACPStdoutTeeReader(r io.Reader, onLine func([]byte)) *acpStdoutTeeReader {
	t := &acpStdoutTeeReader{
		r:      r,
		onLine: onLine,
	}
	t.capturing.Store(true)
	return t
}

func (t *acpStdoutTeeReader) stopCapturing() {
	t.capturing.Store(false)
	t.mu.Lock()
	t.pending = nil
	t.oversized = false
	t.mu.Unlock()
}

func (t *acpStdoutTeeReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 && t.capturing.Load() && t.onLine != nil {
		t.inspectBytes(p[:n])
	}
	return n, err
}

func (t *acpStdoutTeeReader) inspectBytes(chunk []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for len(chunk) > 0 {
		nl := bytes.IndexByte(chunk, '\n')
		if nl < 0 {
			if !t.oversized {
				if len(t.pending)+len(chunk) > maxTeeLineBytes {
					t.pending = nil
					t.oversized = true
				} else {
					t.pending = append(t.pending, chunk...)
				}
			}
			return
		}

		part := chunk[:nl]
		chunk = chunk[nl+1:]

		if t.oversized {
			t.oversized = false
			t.pending = nil
			continue
		}

		var line []byte
		if len(t.pending) > 0 {
			if len(t.pending)+len(part) <= maxTeeLineBytes {
				line = append(t.pending, part...)
			}
			t.pending = t.pending[:0]
		} else {
			line = part
		}

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			t.onLine(trimmed)
		}
	}
}

func extractLegacyModelsFromLine(line []byte) *acpLegacyModels {
	if !bytes.Contains(line, []byte(`"models"`)) {
		return nil
	}
	var env struct {
		Result struct {
			Models *acpLegacyModels `json:"models,omitempty"`
		} `json:"result,omitempty"`
	}
	if err := json.Unmarshal(line, &env); err != nil {
		return nil
	}
	if env.Result.Models == nil {
		return nil
	}
	if len(env.Result.Models.AvailableModels) == 0 && strings.TrimSpace(env.Result.Models.CurrentModelId) == "" {
		return nil
	}
	return env.Result.Models
}

const maxSlashCommandDescriptionRunes = 160

func normalizeCommandDescription(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	collapsed := strings.Join(fields, " ")
	runes := []rune(collapsed)
	if len(runes) > maxSlashCommandDescriptionRunes {
		return strings.TrimSpace(string(runes[:maxSlashCommandDescriptionRunes-1])) + "…"
	}
	return collapsed
}

func inferACPCommandSource(explicitSource string, meta acp.Meta, desc string) string {
	classify := func(raw string) string {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "skill", "skills":
			return "skill"
		case "builtin", "built-in":
			return "builtin"
		case "agent", "command":
			return "agent"
		default:
			return ""
		}
	}
	if src := classify(explicitSource); src != "" {
		return src
	}
	if len(meta) > 0 {
		for _, k := range []string{"source", "kind", "type"} {
			var val string
			if err := meta.Get(k, &val); err == nil {
				if src := classify(val); src != "" {
					return src
				}
			}
		}
	}
	lowerDesc := strings.ToLower(strings.TrimSpace(desc))
	if strings.HasPrefix(lowerDesc, "[skill]") ||
		strings.HasPrefix(lowerDesc, "skill:") ||
		strings.Contains(lowerDesc, "(skill)") {
		return "skill"
	}
	return "agent"
}

func convertACPAvailableCommands(raw []acp.AvailableCommand) []protocol.SlashCommand {
	if len(raw) == 0 {
		return nil
	}
	cmds := make([]protocol.SlashCommand, 0, len(raw))
	for _, ac := range raw {
		name := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ac.Name), "/"))
		if name == "" {
			continue
		}
		hint := ""
		if ac.Input != nil && ac.Input.Unstructured != nil {
			hint = strings.TrimSpace(ac.Input.Unstructured.Hint)
		}
		cmds = append(cmds, protocol.SlashCommand{
			Name:        name,
			Description: normalizeCommandDescription(ac.Description),
			InputHint:   hint,
			Source:      inferACPCommandSource("", ac.Meta, ac.Description),
		})
	}
	merged := adapter.MergeSlashCommands(cmds)
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func extractRawACPInputHint(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var obj struct {
		Hint         string `json:"hint"`
		Unstructured *struct {
			Hint string `json:"hint"`
		} `json:"unstructured,omitempty"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return ""
	}
	if hint := strings.TrimSpace(obj.Hint); hint != "" {
		return hint
	}
	if obj.Unstructured != nil {
		return strings.TrimSpace(obj.Unstructured.Hint)
	}
	return ""
}

func parseAvailableCommandsNotification(params json.RawMessage) ([]protocol.SlashCommand, bool) {
	if len(bytes.TrimSpace(params)) == 0 {
		return nil, false
	}
	var env struct {
		Update struct {
			SessionUpdate     string `json:"sessionUpdate"`
			AvailableCommands []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Source      string          `json:"source,omitempty"`
				Meta        acp.Meta        `json:"_meta,omitempty"`
				Input       json.RawMessage `json:"input,omitempty"`
			} `json:"availableCommands"`
		} `json:"update"`
	}
	if err := json.Unmarshal(params, &env); err != nil {
		return nil, false
	}
	if env.Update.SessionUpdate != "available_commands_update" {
		return nil, false
	}
	cmds := make([]protocol.SlashCommand, 0, len(env.Update.AvailableCommands))
	for _, ac := range env.Update.AvailableCommands {
		name := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ac.Name), "/"))
		if name == "" {
			continue
		}
		cmds = append(cmds, protocol.SlashCommand{
			Name:        name,
			Description: normalizeCommandDescription(ac.Description),
			InputHint:   extractRawACPInputHint(ac.Input),
			Source:      inferACPCommandSource(ac.Source, ac.Meta, ac.Description),
		})
	}
	return adapter.MergeSlashCommands(cmds), true
}

func slashCommandsEqual(a, b []protocol.SlashCommand) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
