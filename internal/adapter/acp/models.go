package acp

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

type acpLegacyModel struct {
	ModelId     string `json:"modelId"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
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
	Value       string
	Name        string
	Description string
	Group       string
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
				Group       string `json:"group"`
				Name        string `json:"name"`
				Value       string `json:"value"`
				Description string `json:"description"`
				Options     []struct {
					Value       string `json:"value"`
					Name        string `json:"name"`
					Description string `json:"description"`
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
					sel.Items = append(sel.Items, acpSelectItem{
						Value:       val,
						Name:        strings.TrimSpace(child.Name),
						Description: strings.TrimSpace(child.Description),
						Group:       grpName,
					})
				}
				continue
			}
			val := strings.TrimSpace(item.Value)
			if val == "" {
				continue
			}
			sel.Items = append(sel.Items, acpSelectItem{
				Value:       val,
				Name:        strings.TrimSpace(item.Name),
				Description: strings.TrimSpace(item.Description),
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
				parsed.Items = append(parsed.Items, acpSelectItem{
					Value:       val,
					Name:        strings.TrimSpace(item.Name),
					Description: desc,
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
					parsed.Items = append(parsed.Items, acpSelectItem{
						Value:       val,
						Name:        strings.TrimSpace(item.Name),
						Description: desc,
						Group:       grpName,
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
				return bID, bName, eff, true
			}
		}
	}

	if bID, eff, matched := stripAnyEffortSuffixFromID(trimmedID); matched && bID != "" {
		return bID, trimmedName, eff, true
	}
	return trimmedID, trimmedName, "", false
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

func extractACPModels(selects []acpConfigSelect, legacy *acpLegacyModels, _ harnessProfile) acpExtractedModels {
	var res acpExtractedModels

	var modelSel, thoughtSel *acpConfigSelect
	for i := range selects {
		sel := &selects[i]
		isModel := strings.EqualFold(sel.Category, string(acp.SessionConfigOptionCategoryModel)) ||
			strings.EqualFold(sel.ID, "model")
		isThought := strings.EqualFold(sel.Category, string(acp.SessionConfigOptionCategoryThoughtLevel)) ||
			strings.EqualFold(sel.ID, "thought_level") ||
			strings.EqualFold(sel.ID, "thinking_level")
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

	// Parse legacy `models.availableModels` into exact per-base-model effort lists.
	hasLegacy := legacy != nil && len(legacy.AvailableModels) > 0
	legacyEffortsByID := make(map[string][]string)
	legacyEffortsByName := make(map[string][]string)
	legacyKnownIDs := make(map[string]bool)
	var legCurBase, legCurEff string

	if legacy != nil {
		if cur := strings.TrimSpace(legacy.CurrentModelId); cur != "" {
			curName := ""
			for _, lm := range legacy.AvailableModels {
				if strings.EqualFold(strings.TrimSpace(lm.ModelId), cur) {
					curName = lm.Name
					break
				}
			}
			bID, _, eff, _ := splitEffortSuffix(cur, curName)
			legCurBase = bID
			legCurEff = eff
		}
		for _, lm := range legacy.AvailableModels {
			bID, bName, eff, matched := splitEffortSuffix(lm.ModelId, lm.Name)
			idKey := strings.ToLower(strings.TrimSpace(bID))
			if idKey != "" {
				legacyKnownIDs[idKey] = true
			}
			if matched && eff != "" {
				if idKey != "" {
					legacyEffortsByID[idKey] = append(legacyEffortsByID[idKey], eff)
				}
				if nameKey := strings.ToLower(strings.TrimSpace(bName)); nameKey != "" {
					legacyEffortsByName[nameKey] = append(legacyEffortsByName[nameKey], eff)
				}
			}
		}
	}

	if modelSel != nil {
		res.ModelConfigID = acp.SessionConfigId(modelSel.ID)
	}

	type baseCandidate struct {
		id               string
		name             string
		group            string
		collapsedEfforts []string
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
			if po.parsed && effortGroupCount[lowerBase] >= 2 {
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
			candidates = append(candidates, baseCandidate{
				id:    po.item.Value,
				name:  nonEmpty(po.item.Name, po.item.Value),
				group: po.item.Group,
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
		// Fallback: build models directly from `legacyModels.AvailableModels` collapsed by effort suffix.
		seenBase := make(map[string]int, len(legacy.AvailableModels))
		for _, lm := range legacy.AvailableModels {
			bID, bName, eff, matched := splitEffortSuffix(lm.ModelId, lm.Name)
			if bID == "" {
				continue
			}
			key := strings.ToLower(bID)
			if idx, exists := seenBase[key]; exists {
				if matched && eff != "" {
					candidates[idx].collapsedEfforts = append(candidates[idx].collapsedEfforts, eff)
				}
				continue
			}
			seenBase[key] = len(candidates)
			var effs []string
			if matched && eff != "" {
				effs = []string{eff}
			}
			candidates = append(candidates, baseCandidate{
				id:               bID,
				name:             nonEmpty(bName, bID),
				collapsedEfforts: effs,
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

		var efforts []string
		switch {
		case len(c.collapsedEfforts) > 0:
			efforts = adapter.SortEffortLevels(c.collapsedEfforts)
		case hasLegacy:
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

		reasoningEffort := ""
		if res.CurrentEffort != "" && len(efforts) > 0 && slices.Contains(efforts, res.CurrentEffort) {
			reasoningEffort = res.CurrentEffort
		}

		isDefault := false
		if res.CurrentModel != "" && defaultIdx < 0 && strings.EqualFold(c.id, res.CurrentModel) {
			isDefault = true
			defaultIdx = len(out)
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
