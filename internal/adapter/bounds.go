package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxEmittedToolOutputBytes bounds cumulative tool output text persisted per
	// tool call across all adapters (ACP, Codex, OMP). Both desktop and mobile UI
	// detail drawers preview up to 2,400 runes, so 16 KiB keeps generous context
	// while preventing 46 KiB+ read_file dumps or multi-MiB command logs from
	// bloating SQLite, replay frames, and mobile snapshots.
	MaxEmittedToolOutputBytes = 16 * 1024

	// MaxEmittedToolInputBytes bounds raw JSON tool arguments persisted on
	// EventToolCallStarted so full-file write_file/edit_file bodies are not
	// duplicated verbatim into session_events while preserving key metadata
	// (command, path, query, subagent role) as valid JSON.
	MaxEmittedToolInputBytes = 8 * 1024

	// MaxEmittedCollabInputBytes bounds raw JSON tool arguments persisted for
	// subagent / colleague collaboration tool calls (invoke_subagent, spawn_agent,
	// task, send_message, etc.). Collaboration spawns are infrequent per turn, so a
	// 24 KiB budget has negligible SQLite footprint while preserving human briefs.
	MaxEmittedCollabInputBytes = 24 * 1024
)

var (
	priorityInputKeys = []string{
		"command", "cmd", "CommandLine", "command_line", "script",
		"path", "Path", "file_path", "filePath", "TargetFile", "cwd",
		"query", "Query", "pattern", "regex", "search",
		"Role", "role", "TypeName", "type_name", "agent_type", "subagent_type",
		"Model", "model", "Workspace", "workspace", "isolation",
		"Recipient", "recipient", "to", "agent_id",
		"description", "Description", "name", "Title", "title",
		"StartLine", "EndLine", "start_line", "end_line",
	}
	narrativeInputKeys = []string{
		"Prompt", "prompt", "Message", "message", "instructions", "context", "task", "tasks",
	}
)

// IsCollabTool reports whether a tool call represents subagent orchestration or
// colleague collaboration (spawning, defining, or messaging subagents).
func IsCollabTool(name, kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "subagent", "agent", "collab_agent":
		return true
	}
	base := normalizeBoundsToolBaseName(name)
	switch base {
	case "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
		"task", "agent", "sub_agent", "delegate", "dispatch_agent":
		return true
	}
	if strings.HasPrefix(base, "run ") {
		switch strings.TrimSpace(strings.TrimPrefix(base, "run ")) {
		case "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
			"sub_agent", "dispatch_agent":
			return true
		}
	}
	return false
}

// IsCollabFollowUpOrMetaTool reports whether a collaboration tool name is a
// follow-up messaging or subagent-definition tool (as opposed to spawning a colleague).
func IsCollabFollowUpOrMetaTool(name string) bool {
	base := normalizeBoundsToolBaseName(name)
	base = strings.TrimSpace(strings.TrimPrefix(base, "run "))
	return base == "send_message" || base == "define_subagent"
}

func normalizeBoundsToolBaseName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if idx := strings.LastIndexAny(s, ":/\\"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	return s
}

// BoundToolInputJSONFor applies tool-aware input bounding: subagent and colleague
// collaboration tools receive MaxEmittedCollabInputBytes (24 KiB), while all other
// tools receive MaxEmittedToolInputBytes (8 KiB).
func BoundToolInputJSONFor(name, kind string, raw json.RawMessage) json.RawMessage {
	if IsCollabTool(name, kind) {
		return BoundToolInputJSON(raw, MaxEmittedCollabInputBytes)
	}
	return BoundToolInputJSON(raw, MaxEmittedToolInputBytes)
}

// BoundToolOutputDelta caps cumulative emitted tool output bytes for a single tool
// call at maxBytes (defaulting to MaxEmittedToolOutputBytes when <= 0). Once the
// budget is exhausted, subsequent deltas return empty string without re-emitting
// truncation markers.
func BoundToolOutputDelta(emittedSoFar *int, delta string, maxBytes int) string {
	if delta == "" {
		return ""
	}
	if maxBytes <= 0 {
		maxBytes = MaxEmittedToolOutputBytes
	}
	used := 0
	if emittedSoFar != nil {
		used = *emittedSoFar
	}
	if used >= maxBytes {
		return ""
	}
	remaining := maxBytes - used
	if len(delta) <= remaining {
		if emittedSoFar != nil {
			*emittedSoFar = used + len(delta)
		}
		return delta
	}

	omitted := len(delta) - remaining
	prefix := truncateUTF8Bytes(delta, remaining)
	if emittedSoFar != nil {
		*emittedSoFar = maxBytes
	}
	return fmt.Sprintf("%s\n... (output truncated; %d bytes omitted)", prefix, omitted)
}

// BoundToolInputJSON returns raw unchanged when len(raw) <= maxBytes (defaulting
// to MaxEmittedToolInputBytes when <= 0). Oversized JSON objects are condensed
// into a valid compact JSON object that retains key metadata fields (command,
// path, query, role, model, workspace, recipient, etc.) and allocates the
// remaining byte budget to narrative fields (Prompt, Message, instructions,
// context, task, tasks) when present.
func BoundToolInputJSON(raw json.RawMessage, maxBytes int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if maxBytes <= 0 {
		maxBytes = MaxEmittedToolInputBytes
	}
	if len(trimmed) <= maxBytes {
		return append(json.RawMessage(nil), trimmed...)
	}

	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil && len(obj) > 0 {
		narrativeSet := make(map[string]bool, len(narrativeInputKeys))
		presentNarr := make([]string, 0, len(narrativeInputKeys))
		for _, nk := range narrativeInputKeys {
			narrativeSet[nk] = true
			if _, ok := obj[nk]; ok {
				presentNarr = append(presentNarr, nk)
			}
		}

		buildBase := func(includeOthers bool, priorityLimit int) map[string]any {
			out := make(map[string]any, len(obj)+2)
			kept := make(map[string]bool, len(priorityInputKeys))
			for _, k := range priorityInputKeys {
				if narrativeSet[k] {
					continue
				}
				if v, ok := obj[k]; ok {
					out[k] = condenseJSONValue(v, priorityLimit)
					kept[k] = true
				}
			}
			if includeOthers {
				for k, v := range obj {
					if kept[k] || narrativeSet[k] {
						continue
					}
					out[k] = condenseJSONValue(v, 256)
				}
			}
			out["_truncated"] = true
			out["_original_bytes"] = len(trimmed)
			return out
		}

		if len(presentNarr) > 0 {
			base := buildBase(true, 512)
			encodedOthers, err := json.Marshal(base)
			if err != nil || maxBytes-len(encodedOthers)-128 < 512 {
				base = buildBase(false, 512)
				encodedOthers, err = json.Marshal(base)
			}
			if err == nil && len(encodedOthers) < maxBytes-128 {
				if encoded := encodeWithNarrativeBudget(base, obj, presentNarr, len(encodedOthers), maxBytes); len(encoded) > 0 {
					return encoded
				}
			}
		}

		condensed := buildBase(true, 512)
		for _, nk := range presentNarr {
			condensed[nk] = condenseJSONValue(obj[nk], 256)
		}
		if encoded, err := json.Marshal(condensed); err == nil && len(encoded) <= maxBytes {
			return encoded
		}

		// Fallback keeping only priority keys when the object has many keys.
		minimal := buildBase(false, 256)
		if encoded, err := json.Marshal(minimal); err == nil && len(encoded) <= maxBytes {
			return encoded
		}
	}

	previewLimit := min(maxBytes/2, 1024)
	fallback, err := json.Marshal(map[string]any{
		"_truncated":      true,
		"_original_bytes": len(trimmed),
		"preview":         truncateUTF8Bytes(string(trimmed), previewLimit),
	})
	if err != nil {
		return nil
	}
	return fallback
}

func encodeWithNarrativeBudget(
	base map[string]any,
	obj map[string]any,
	presentNarr []string,
	encodedOthersLen int,
	maxBytes int,
) json.RawMessage {
	budget := maxBytes - encodedOthersLen - 128
	if budget <= 0 {
		return nil
	}

	// Pre-measure exact marshaled lengths of each narrative value so small fields
	// (e.g. a short context paired with a large tasks array) stay untouched while
	// oversized fields split the remaining budget evenly.
	rawSizes := make(map[string]int, len(presentNarr))
	for _, k := range presentNarr {
		if b, err := json.Marshal(obj[k]); err == nil {
			rawSizes[k] = len(b) + len(k) + 6
		}
	}

	for attempt := 0; attempt < 6 && budget > 32; attempt++ {
		cand := make(map[string]any, len(base)+len(presentNarr))
		for k, v := range base {
			cand[k] = v
		}

		rem := budget
		largeKeys := make([]string, 0, len(presentNarr))
		for _, k := range presentNarr {
			fair := rem / max(1, len(presentNarr))
			if sz := rawSizes[k]; sz > 0 && sz <= fair {
				cand[k] = obj[k]
				rem -= sz
			} else {
				largeKeys = append(largeKeys, k)
			}
		}

		if len(largeKeys) > 0 {
			perKey := (rem - len(largeKeys)*16) / len(largeKeys)
			if perKey < 48 {
				perKey = 48
			}
			for _, k := range largeKeys {
				cand[k] = condenseNarrativeValue(obj[k], max(32, perKey-len(k)-6))
			}
		}

		encoded, err := json.Marshal(cand)
		if err == nil && len(encoded) <= maxBytes {
			return encoded
		}
		if err != nil {
			return nil
		}

		overflow := len(encoded) - maxBytes
		narrActual := len(encoded) - encodedOthersLen
		narrTarget := maxBytes - encodedOthersLen - 64
		if narrTarget <= 32 {
			break
		}
		scaled := int(float64(budget)*float64(narrTarget)/float64(max(narrActual, 1))) - 32
		nextBudget := min(scaled, budget-overflow-32)
		if nextBudget >= budget {
			nextBudget = budget / 2
		}
		budget = nextBudget
	}
	return nil
}

func condenseNarrativeValue(v any, maxBytes int) any {
	if maxBytes <= 0 {
		return ""
	}
	switch x := v.(type) {
	case string:
		if len(x) <= maxBytes {
			return x
		}
		return truncateUTF8Bytes(x, max(0, maxBytes-len("…"))) + "…"
	case []any:
		if len(x) == 0 {
			return x
		}
		maxItems := min(len(x), 16)
		perItem := max(96, (maxBytes/max(1, maxItems))-24)
		out := make([]any, 0, maxItems+1)
		for _, item := range x[:maxItems] {
			out = append(out, condenseNarrativeItem(item, perItem))
		}
		if len(x) > maxItems {
			out = append(out, fmt.Sprintf("… (+%d items)", len(x)-maxItems))
		}
		return out
	default:
		return condenseJSONValue(v, maxBytes)
	}
}

func condenseNarrativeItem(v any, budget int) any {
	m, ok := v.(map[string]any)
	if !ok {
		return condenseNarrativeValue(v, budget)
	}
	out := make(map[string]any, len(m))
	metaBytes := 0
	var taskKeys []string
	for k, val := range m {
		switch strings.ToLower(k) {
		case "task", "prompt", "description", "instructions", "message", "context":
			taskKeys = append(taskKeys, k)
		default:
			cv := condenseJSONValue(val, 256)
			out[k] = cv
			if s, ok := cv.(string); ok {
				metaBytes += len(s) + len(k) + 6
			} else {
				metaBytes += len(k) + 16
			}
		}
	}
	rem := max(64, budget-metaBytes)
	perTask := max(48, rem/max(1, len(taskKeys)))
	for _, k := range taskKeys {
		out[k] = condenseNarrativeValue(m[k], perTask)
	}
	return out
}

func condenseJSONValue(v any, maxStrBytes int) any {
	switch x := v.(type) {
	case string:
		if len(x) <= maxStrBytes {
			return x
		}
		return truncateUTF8Bytes(x, maxStrBytes) + "…"
	case []any:
		if len(x) > 8 {
			out := make([]any, 0, 9)
			for _, item := range x[:8] {
				out = append(out, condenseJSONValue(item, maxStrBytes/2))
			}
			out = append(out, fmt.Sprintf("… (+%d items)", len(x)-8))
			return out
		}
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, condenseJSONValue(item, maxStrBytes/2))
		}
		return out
	case map[string]any:
		out := make(map[string]any, min(len(x), 8))
		count := 0
		for k, val := range x {
			if count >= 8 {
				out["_omitted_keys"] = len(x) - count
				break
			}
			out[k] = condenseJSONValue(val, maxStrBytes/2)
			count++
		}
		return out
	default:
		return v
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) == 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], "\r\n")
}
