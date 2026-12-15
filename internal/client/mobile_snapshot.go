package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// mobileRecentFullActivityItems is the number of most recent ActivitySummary items
	// per session that keep full 2,400-rune output previews on the mobile JSON wire.
	// Older historical items beyond this window are condensed to mobileHistoricalOutputMaxRunes
	// so long-running sessions with hundreds of read_file calls stay compact on 256 MiB ART heaps.
	mobileRecentFullActivityItems  = 60
	mobileHistoricalOutputMaxRunes = 512
	mobileHistoricalInputMaxRunes  = 512

	mobileHistoricalCollabBriefMaxRunes    = 1200
	mobileHistoricalCollabHandoffMaxRunes  = 800
	mobileHistoricalCollabFollowUpMaxRunes = 280
	mobileHistoricalCollabUpdateMaxRunes   = 200
	mobileHistoricalCollabSubTaskMaxRunes  = 200

	maxProjectedCollabToolInputBytes = 24 * 1024
)

// CompactSnapshotForMobile returns a mobile-wire-optimized view of snap that eliminates
// multi-megabyte structural duplications before JNI / JSON transfer without losing
// user-visible fidelity:
//
//  1. Worktree Diff deduplication: omits session-keyed Diffs[sid] copies whenever
//     Diffs[worktree_id] already carries the exact same worktree diff (mobile resolves
//     diffs[sess.worktreeId] first and falls back to diffs[sessionId]).
//  2. ToolCall <-> ActivitySummary deduplication: when ActivitySummary already carries
//     an item for (ToolCallID, TurnID), clears duplicate Output and Input from ToolCalls[i]
//     while preserving all ordering, status, timing, location, and diff-stat metadata.
//  3. Historical activity condensation: keeps full 2,400-rune previews on the latest 60
//     activity items per session and condenses older historical items to 512-rune previews.
//  4. Attachment binary guard: strips any residual base64 data-URI Content from
//     timeline/optimistic/queued attachments (preserving kind, path, line ranges, and
//     session-mention titles).
func CompactSnapshotForMobile(snap StateSnapshot) StateSnapshot {
	out := snap

	// 1. Deduplicate worktree-scoped diffs (N+1 copies -> 1 copy per unique worktree).
	if len(snap.Diffs) > 0 {
		dedupDiffs := make(map[string]protocol.DiffUpdatedPayload, len(snap.Diffs))
		for key, d := range snap.Diffs {
			wtID := strings.TrimSpace(d.WorktreeID)
			if wtID != "" && key != wtID {
				if wtDiff, ok := snap.Diffs[wtID]; ok &&
					wtDiff.Patch == d.Patch &&
					wtDiff.TotalAdditions == d.TotalAdditions &&
					wtDiff.TotalDeletions == d.TotalDeletions {
					continue
				}
			}
			dedupDiffs[key] = d
		}
		out.Diffs = dedupDiffs
	}

	// 2. Compact timelines (deduplicate ToolCalls vs ActivitySummary + condense old history).
	if len(snap.Timelines) > 0 {
		compactedTimelines := make(map[string]*SessionTimeline, len(snap.Timelines))
		for sid, tl := range snap.Timelines {
			if tl == nil {
				continue
			}
			compactedTimelines[sid] = compactTimelineForMobile(tl)
		}
		out.Timelines = compactedTimelines
	}

	return out
}

func compactTimelineForMobile(tl *SessionTimeline) *SessionTimeline {
	cp := *tl

	if len(tl.Messages) > 0 {
		msgs := make([]TimelineMessage, len(tl.Messages))
		for i, m := range tl.Messages {
			m.Attachments = sanitizeProjectedAttachments(m.Attachments)
			msgs[i] = m
		}
		cp.Messages = msgs
	}
	if len(tl.Optimistic) > 0 {
		opts := make([]OptimisticMessage, len(tl.Optimistic))
		for i, opt := range tl.Optimistic {
			opt.Attachments = sanitizeProjectedAttachments(opt.Attachments)
			opts[i] = opt
		}
		cp.Optimistic = opts
	}
	if len(tl.QueuedTurns) > 0 {
		qts := make([]QueuedTurn, len(tl.QueuedTurns))
		for i, q := range tl.QueuedTurns {
			q.Attachments = sanitizeProjectedAttachments(q.Attachments)
			qts[i] = q
		}
		cp.QueuedTurns = qts
	}

	var coveredByID map[string]string // item.ID -> item.TurnID
	if tl.ActivitySummary != nil && len(tl.ActivitySummary.Items) > 0 {
		sumCopy := *tl.ActivitySummary
		items := make([]ActivityItem, len(tl.ActivitySummary.Items))
		coveredByID = make(map[string]string, len(tl.ActivitySummary.Items))
		cutoff := len(tl.ActivitySummary.Items) - mobileRecentFullActivityItems
		if cutoff < 0 {
			cutoff = 0
		}
		for i, it := range tl.ActivitySummary.Items {
			id := strings.TrimSpace(it.ID)
			if id != "" {
				coveredByID[id] = strings.TrimSpace(it.TurnID)
			}
			if i < cutoff {
				if it.Output != "" {
					it.Output = FormatOutputPreview(it.Output, mobileHistoricalOutputMaxRunes)
				}
				if it.InputText != "" {
					it.InputText = FormatOutputPreview(it.InputText, mobileHistoricalInputMaxRunes)
				}
				if it.Collab != nil {
					it.Collab = compactHistoricalCollabForMobile(it.Collab)
				}
			} else {
				if it.Output != "" {
					it.Output = FormatOutputPreview(it.Output, defaultOutputPreviewMaxRunes)
				}
				if it.Collab != nil {
					it.Collab = cloneSubagentCollab(it.Collab)
				}
			}
			items[i] = it
		}
		sumCopy.Items = items
		cp.ActivitySummary = &sumCopy
	}

	if len(tl.ToolCalls) > 0 && len(coveredByID) > 0 {
		tcs := make([]ToolCallState, len(tl.ToolCalls))
		for i, tc := range tl.ToolCalls {
			id := strings.TrimSpace(tc.ToolCallID)
			if coveredTurn, ok := coveredByID[id]; ok {
				tcTurn := strings.TrimSpace(tc.TurnID)
				if tcTurn == "" || coveredTurn == tcTurn {
					tc.Output = ""
					tc.Input = nil
				}
			}
			tcs[i] = tc
		}
		cp.ToolCalls = tcs
	}

	return &cp
}

func appendBoundedToolOutput(existing, delta string, maxRunes int) string {
	if delta == "" {
		return existing
	}
	if maxRunes <= 0 {
		return existing + delta
	}
	existingRunes := utf8.RuneCountInString(existing)
	if existingRunes >= maxRunes {
		return existing
	}
	remaining := maxRunes - existingRunes
	if len(delta) <= remaining || utf8.RuneCountInString(delta) <= remaining {
		return existing + delta
	}
	runes := []rune(delta)
	omitted := len(runes) - remaining
	prefix := strings.TrimRight(string(runes[:remaining]), "\r\n")
	return fmt.Sprintf("%s%s\n… (+%d chars truncated)", existing, prefix, omitted)
}

func compactHistoricalCollabForMobile(in *SubagentCollab) *SubagentCollab {
	if in == nil {
		return nil
	}
	cp := cloneSubagentCollab(in)

	for i := range cp.FollowUps {
		if utf8.RuneCountInString(cp.FollowUps[i].Text) > mobileHistoricalCollabFollowUpMaxRunes {
			cp.FollowUps[i].Text = truncateCollabRunes(cp.FollowUps[i].Text, mobileHistoricalCollabFollowUpMaxRunes)
		}
	}
	for i := range cp.Updates {
		if utf8.RuneCountInString(cp.Updates[i].Text) > mobileHistoricalCollabUpdateMaxRunes {
			cp.Updates[i].Text = truncateCollabRunes(cp.Updates[i].Text, mobileHistoricalCollabUpdateMaxRunes)
		}
	}
	for i := range cp.SubTasks {
		if utf8.RuneCountInString(cp.SubTasks[i].Task) > mobileHistoricalCollabSubTaskMaxRunes {
			cp.SubTasks[i].Task = truncateCollabRunes(cp.SubTasks[i].Task, mobileHistoricalCollabSubTaskMaxRunes)
		}
	}
	if cp.Handoff != "" && utf8.RuneCountInString(cp.Handoff) > mobileHistoricalCollabHandoffMaxRunes {
		cp.Handoff = truncateCollabRunes(cp.Handoff, mobileHistoricalCollabHandoffMaxRunes)
	}

	trimmedBrief := trimBriefSectionsToMaxRunes(cp.BriefSections, mobileHistoricalCollabBriefMaxRunes)

	if cp.Brief != "" && utf8.RuneCountInString(cp.Brief) > mobileHistoricalCollabBriefMaxRunes {
		cp.Brief = truncateCollabRunes(cp.Brief, mobileHistoricalCollabBriefMaxRunes)
		trimmedBrief = true
	}
	if trimmedBrief {
		cp.BriefTruncated = true
		if cp.BriefOriginalBytes == 0 && len(in.Brief) > 0 {
			cp.BriefOriginalBytes = len(in.Brief)
		}
	}
	return cp
}

var (
	projectedCollabPriorityKeys = []string{
		"command", "cmd", "CommandLine", "command_line", "script",
		"path", "Path", "file_path", "filePath", "TargetFile", "cwd",
		"query", "Query", "pattern", "regex", "search",
		"Role", "role", "TypeName", "type_name", "agent_type", "subagent_type",
		"Model", "model", "Workspace", "workspace", "isolation",
		"Recipient", "recipient", "to", "agent_id",
		"description", "Description", "name", "Title", "title",
		"StartLine", "EndLine", "start_line", "end_line",
	}
	projectedCollabNarrativeKeys = []string{
		"Prompt", "prompt", "Message", "message", "instructions", "context", "task", "tasks",
	}
)

// boundProjectedToolInputFor applies tool-aware bounding for projected tool call
// inputs: subagent/collaboration tools retain up to 24 KiB with full metadata
// and remaining-budget narrative condensation (never stripping Prompt, Message,
// Model, Workspace, Recipient, tasks, or context), while regular tools stay at
// maxProjectedToolInputBytes (4 KiB).
func boundProjectedToolInputFor(name, kind string, raw json.RawMessage) json.RawMessage {
	if isCollabTool(name, kind) {
		return boundProjectedCollabInput(raw, maxProjectedCollabToolInputBytes)
	}
	return boundProjectedToolInput(raw, maxProjectedToolInputBytes)
}

func boundProjectedCollabInput(raw json.RawMessage, maxBytes int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return bytes.Clone(trimmed)
	}

	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil && len(obj) > 0 {
		narrativeSet := make(map[string]bool, len(projectedCollabNarrativeKeys))
		presentNarr := make([]string, 0, len(projectedCollabNarrativeKeys))
		for _, nk := range projectedCollabNarrativeKeys {
			narrativeSet[nk] = true
			if _, ok := obj[nk]; ok {
				presentNarr = append(presentNarr, nk)
			}
		}

		buildBase := func(includeOthers bool, priorityLimit int) map[string]any {
			out := make(map[string]any, len(obj)+2)
			kept := make(map[string]bool, len(projectedCollabPriorityKeys))
			for _, k := range projectedCollabPriorityKeys {
				if narrativeSet[k] {
					continue
				}
				if v, ok := obj[k]; ok {
					out[k] = condenseProjectedJSONValue(v, priorityLimit)
					kept[k] = true
				}
			}
			if includeOthers {
				for k, v := range obj {
					if kept[k] || narrativeSet[k] {
						continue
					}
					out[k] = condenseProjectedJSONValue(v, 256)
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
				if encoded := encodeProjectedWithNarrativeBudget(base, obj, presentNarr, len(encodedOthers), maxBytes); len(encoded) > 0 {
					return encoded
				}
			}
		}

		condensed := buildBase(true, 512)
		for _, nk := range presentNarr {
			condensed[nk] = condenseProjectedJSONValue(obj[nk], 256)
		}
		if encoded, err := json.Marshal(condensed); err == nil && len(encoded) <= maxBytes {
			return encoded
		}

		minimal := buildBase(false, 256)
		if encoded, err := json.Marshal(minimal); err == nil && len(encoded) <= maxBytes {
			return encoded
		}
	}

	preview := FormatOutputPreview(string(trimmed), min(maxBytes/2, 512))
	fallback, err := json.Marshal(map[string]any{
		"_truncated":      true,
		"_original_bytes": len(trimmed),
		"preview":         preview,
	})
	if err != nil {
		return nil
	}
	return fallback
}

func encodeProjectedWithNarrativeBudget(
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
				cand[k] = condenseProjectedNarrativeValue(obj[k], max(32, perKey-len(k)-6))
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

func condenseProjectedNarrativeValue(v any, maxBytes int) any {
	if maxBytes <= 0 {
		return ""
	}
	switch x := v.(type) {
	case string:
		if len(x) <= maxBytes {
			return x
		}
		return truncateProjectedUTF8Bytes(x, max(0, maxBytes-len("…"))) + "…"
	case []any:
		if len(x) == 0 {
			return x
		}
		maxItems := min(len(x), 16)
		perItem := max(96, (maxBytes/max(1, maxItems))-24)
		out := make([]any, 0, maxItems+1)
		for _, item := range x[:maxItems] {
			out = append(out, condenseProjectedNarrativeItem(item, perItem))
		}
		if len(x) > maxItems {
			out = append(out, fmt.Sprintf("… (+%d items)", len(x)-maxItems))
		}
		return out
	default:
		return condenseProjectedJSONValue(v, maxBytes)
	}
}

func condenseProjectedNarrativeItem(v any, budget int) any {
	m, ok := v.(map[string]any)
	if !ok {
		return condenseProjectedNarrativeValue(v, budget)
	}
	out := make(map[string]any, len(m))
	metaBytes := 0
	var taskKeys []string
	for k, val := range m {
		switch strings.ToLower(k) {
		case "task", "prompt", "description", "instructions", "message", "context":
			taskKeys = append(taskKeys, k)
		default:
			cv := condenseProjectedJSONValue(val, 256)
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
		out[k] = condenseProjectedNarrativeValue(m[k], perTask)
	}
	return out
}

func condenseProjectedJSONValue(v any, maxStrBytes int) any {
	switch x := v.(type) {
	case string:
		if len(x) <= maxStrBytes {
			return x
		}
		return truncateProjectedUTF8Bytes(x, maxStrBytes) + "…"
	case []any:
		if len(x) > 8 {
			out := make([]any, 0, 9)
			for _, item := range x[:8] {
				out = append(out, condenseProjectedJSONValue(item, maxStrBytes/2))
			}
			out = append(out, fmt.Sprintf("… (+%d items)", len(x)-8))
			return out
		}
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, condenseProjectedJSONValue(item, maxStrBytes/2))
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
			out[k] = condenseProjectedJSONValue(val, maxStrBytes/2)
			count++
		}
		return out
	default:
		return v
	}
}

func truncateProjectedUTF8Bytes(s string, maxBytes int) string {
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

func boundProjectedToolInput(raw json.RawMessage, maxBytes int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return bytes.Clone(trimmed)
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil && len(obj) > 0 {
		priorityKeys := []string{
			"command", "cmd", "CommandLine", "command_line", "script",
			"path", "Path", "file_path", "filePath", "TargetFile", "cwd",
			"query", "Query", "pattern", "regex", "search",
			"Role", "role", "TypeName", "type_name", "description", "Description",
			"StartLine", "EndLine", "start_line", "end_line",
		}
		condensed := make(map[string]any, len(priorityKeys)+2)
		for _, k := range priorityKeys {
			if v, ok := obj[k]; ok {
				if s, isStr := v.(string); isStr {
					condensed[k] = FormatOutputPreview(s, 320)
				} else {
					condensed[k] = v
				}
			}
		}
		condensed["_truncated"] = true
		condensed["_original_bytes"] = len(trimmed)
		if encoded, err := json.Marshal(condensed); err == nil && len(encoded) <= maxBytes {
			return encoded
		}
	}
	preview := FormatOutputPreview(string(trimmed), min(maxBytes/2, 512))
	fallback, err := json.Marshal(map[string]any{
		"_truncated":      true,
		"_original_bytes": len(trimmed),
		"preview":         preview,
	})
	if err != nil {
		return nil
	}
	return fallback
}

func sanitizeProjectedAttachments(atts []protocol.ContextAttachment) []protocol.ContextAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]protocol.ContextAttachment, len(atts))
	for i, a := range atts {
		kind := strings.TrimSpace(a.Kind)
		if !strings.EqualFold(kind, protocol.ContextAttachmentSession) &&
			!strings.EqualFold(kind, protocol.ContextAttachmentRole) &&
			isProjectedInlineBinary(a.Content) {
			a.Content = ""
		}
		out[i] = a
	}
	return out
}

func isProjectedInlineBinary(content string) bool {
	trimmed := strings.TrimSpace(content)
	if len(trimmed) < 13 {
		return false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma >= 0 && strings.Contains(strings.ToLower(trimmed[5:comma]), ";base64") {
			return true
		}
	}
	if len(trimmed) < 512 {
		return false
	}
	nonWS := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' || c == '-' || c == '_' {
			nonWS++
			continue
		}
		if c == '\r' || c == '\n' {
			continue
		}
		return false
	}
	return nonWS >= 512
}
