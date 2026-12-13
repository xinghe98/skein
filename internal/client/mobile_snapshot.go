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
			} else if it.Output != "" {
				it.Output = FormatOutputPreview(it.Output, defaultOutputPreviewMaxRunes)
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
		if !strings.EqualFold(strings.TrimSpace(a.Kind), protocol.ContextAttachmentSession) && isProjectedInlineBinary(a.Content) {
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
