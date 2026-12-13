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
)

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
// path, query, role, etc.) and truncates oversized string fields cleanly.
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
		condensed := make(map[string]any, len(obj)+2)
		priorityKeys := []string{
			"command", "cmd", "CommandLine", "command_line", "script",
			"path", "Path", "file_path", "filePath", "TargetFile", "cwd",
			"query", "Query", "pattern", "regex", "search",
			"Role", "role", "TypeName", "type_name", "description", "Description",
			"StartLine", "EndLine", "start_line", "end_line",
		}
		kept := make(map[string]bool, len(priorityKeys))
		for _, k := range priorityKeys {
			if v, ok := obj[k]; ok {
				condensed[k] = condenseJSONValue(v, 512)
				kept[k] = true
			}
		}
		for k, v := range obj {
			if kept[k] {
				continue
			}
			condensed[k] = condenseJSONValue(v, 256)
		}
		condensed["_truncated"] = true
		condensed["_original_bytes"] = len(trimmed)
		if encoded, err := json.Marshal(condensed); err == nil && len(encoded) <= maxBytes {
			return encoded
		}
		// Fallback keeping only priority keys when the object has many keys.
		minimal := make(map[string]any, len(priorityKeys)+2)
		for _, k := range priorityKeys {
			if v, ok := obj[k]; ok {
				minimal[k] = condenseJSONValue(v, 256)
			}
		}
		minimal["_truncated"] = true
		minimal["_original_bytes"] = len(trimmed)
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
