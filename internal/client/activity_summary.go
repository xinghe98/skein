package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

// ActivityCategory classifies a deduplicated tool call / worklog item into the
// canonical compact aggregated summary buckets shared across desktop and mobile UIs.
type ActivityCategory string

const (
	ActivityCategoryCommand  ActivityCategory = "command"
	ActivityCategoryEdit     ActivityCategory = "edit"
	ActivityCategoryTool     ActivityCategory = "tool"
	ActivityCategorySubagent ActivityCategory = "subagent"
)

// Canonical activity access classifications surfaced on ActivityItem for
// read/write/execute/subagent visual affordances across Desktop and Mobile.
const (
	ActivityAccessRead     = "read"
	ActivityAccessWrite    = "write"
	ActivityAccessExecute  = "execute"
	ActivityAccessSubagent = "subagent"
)

// Canonical normalized approval decision markers stamped onto ToolCallState and
// ActivityItem when an approval gate resolves.
const (
	ApprovalDecisionAllowedOnce    = "allowed_once"
	ApprovalDecisionAllowedSession = "allowed_session"
	ApprovalDecisionDenied         = "denied"
)

const (
	defaultInputPreviewMaxRunes  = 1600
	defaultOutputPreviewMaxRunes = 2400
	defaultTitleMaxRunes         = 160
)

// ActivityItem is a unified, deduplicated view of a tool execution and/or
// worklog entry (merged when ToolCallID == EntryID) ready for summary
// aggregation and click-to-expand detail inspection across all platforms.
type ActivityItem struct {
	ID               string                  `json:"id"`
	TurnID           string                  `json:"turn_id,omitempty"`
	Seq              uint64                  `json:"seq,omitempty"`
	Category         ActivityCategory        `json:"category"`
	AccessKind       string                  `json:"access_kind,omitempty"`
	Kind             string                  `json:"kind"`
	Name             string                  `json:"name,omitempty"`
	Title            string                  `json:"title"`
	Command          string                  `json:"command,omitempty"`
	Summary          string                  `json:"summary,omitempty"`
	InputText        string                  `json:"input_text,omitempty"`
	Output           string                  `json:"output,omitempty"`
	Locations        []protocol.FileLocation `json:"locations,omitempty"`
	FilePaths        []string                `json:"file_paths,omitempty"`
	Additions        int                     `json:"additions,omitempty"`
	Deletions        int                     `json:"deletions,omitempty"`
	Status           string                  `json:"status"`
	ApprovalDecision string                  `json:"approval_decision,omitempty"`
	Active           bool                    `json:"active,omitempty"`
	StartedAt        time.Time               `json:"started_at,omitempty"`
	UpdatedAt        time.Time               `json:"updated_at,omitempty"`
	DurationMs       int64                   `json:"duration_ms,omitempty"`
	Collab           *SubagentCollab         `json:"collab,omitempty"`
}

// ActivitySummary aggregates deduplicated tool calls and worklog entries into
// categorized counts (commands run, tools used, unique edited files) plus the
// chronological detail list for progressive disclosure.
type ActivitySummary struct {
	CommandCount       int            `json:"command_count"`
	ToolCount          int            `json:"tool_count"`
	EditedFileCount    int            `json:"edited_file_count"`
	SubagentCount      int            `json:"subagent_count,omitempty"`
	TotalCount         int            `json:"total_count"`
	ActiveCount        int            `json:"active_count,omitempty"`
	ActiveCommandCount int            `json:"active_command_count,omitempty"`
	FailedCount        int            `json:"failed_count,omitempty"`
	EditedFiles        []string       `json:"edited_files,omitempty"`
	Items              []ActivityItem `json:"items,omitempty"`
}

// ActiveItems returns the subset of items currently in an active running/pending state.
func (s ActivitySummary) ActiveItems() []ActivityItem {
	if s.ActiveCount == 0 || len(s.Items) == 0 {
		return nil
	}
	out := make([]ActivityItem, 0, s.ActiveCount)
	for _, it := range s.Items {
		if it.Active {
			out = append(out, it)
		}
	}
	return out
}

// SubagentItems returns the subset of items representing subagent assignments.
func (s ActivitySummary) SubagentItems() []ActivityItem {
	if s.SubagentCount == 0 || len(s.Items) == 0 {
		return nil
	}
	out := make([]ActivityItem, 0, s.SubagentCount)
	for _, it := range s.Items {
		if it.Category == ActivityCategorySubagent && (it.Collab == nil || it.Collab.Kind != CollabKindFollowUp) {
			out = append(out, it)
		}
	}
	return out
}

// HasActivity reports whether any tool call or worklog item was recorded.
func (s ActivitySummary) HasActivity() bool {
	return s.TotalCount > 0 || len(s.Items) > 0
}

// InlineActiveActivityPreview returns a single-line headline for the latest
// actively running non-subagent, non-linked-followup activity item so collapsed
// summary bars on Desktop and Mobile can show live tool/command progress inline
// with zero vertical layout shift.
func InlineActiveActivityPreview(sum ActivitySummary) string {
	if sum.ActiveCount <= 0 || len(sum.Items) == 0 {
		return ""
	}
	for i := len(sum.Items) - 1; i >= 0; i-- {
		it := sum.Items[i]
		if !it.Active || it.Category == ActivityCategorySubagent {
			continue
		}
		if it.Collab != nil && it.Collab.Kind == CollabKindFollowUp && it.Collab.LinkedItemID != "" {
			continue
		}
		for _, candidate := range []string{it.Command, it.Title, it.Name, it.Kind} {
			if clean := cleanSingleLine(candidate, defaultTitleMaxRunes); clean != "" {
				return clean
			}
		}
	}
	return ""
}

// IsActivityStatusActive reports whether a raw or normalized status represents
// an actively running or pending execution.
func IsActivityStatusActive(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "in_progress", "pending":
		return true
	default:
		return false
	}
}

// NormalizeActivityStatus canonicalizes harness/adapter status strings into
// "running", "pending", "done", or "failed".
func NormalizeActivityStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "running", "in_progress":
		return "running"
	case "pending", "queued":
		return "pending"
	case "done", "completed", "ok", "succeeded", "success":
		return "done"
	case "failed", "error", "cancelled", "canceled", "aborted", "denied":
		return "failed"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

// ClassifyActivityCategory maps a protocol tool/worklog kind and tool name into
// one of the four canonical summary categories (command, edit, subagent, tool).
func ClassifyActivityCategory(kind, name string) ActivityCategory {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch k {
	case "subagent", "agent", "collab_agent":
		return ActivityCategorySubagent
	case "command", "execute", "shell", "bash", "terminal":
		return ActivityCategoryCommand
	case "edit", "write", "patch", "delete", "create", "file_edit", "file_change":
		return ActivityCategoryEdit
	case "read", "search", "mcp", "web_search", "fetch", "think", "handoff":
		return ActivityCategoryTool
	}

	baseName := normalizeToolBaseName(name)
	switch baseName {
	case "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
		"exec", "execute", "run_command", "run_shell_command", "terminal", "run_tests":
		return ActivityCategoryCommand
	case "edit", "edit_file", "write", "write_file", "write_to_file",
		"apply_patch", "patch", "str_replace", "replace_file_content",
		"multi_replace_file_content", "create_file", "delete_file", "remove_file":
		return ActivityCategoryEdit
	case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
		return ActivityCategorySubagent
	default:
		if isSubagentSpawnToolName(name) {
			return ActivityCategorySubagent
		}
		return ActivityCategoryTool
	}
}

// ClassifyActivityAccessKind classifies a tool call or worklog item into one of
// the four canonical access classes ("read", "write", "execute", "subagent")
// shared across Desktop and Mobile activity strips.
func ClassifyActivityAccessKind(kind, name, category string) string {
	cat := strings.ToLower(strings.TrimSpace(category))
	k := strings.ToLower(strings.TrimSpace(kind))
	baseName := normalizeToolBaseName(name)

	if cat == string(ActivityCategorySubagent) {
		return ActivityAccessSubagent
	}
	switch k {
	case "subagent", "agent", "collab_agent":
		return ActivityAccessSubagent
	case "command", "execute", "exec", "bash", "shell", "terminal", "run_command", "run_shell_command":
		return ActivityAccessExecute
	case "edit", "write", "patch", "apply_patch", "create", "delete", "file_edit", "file_change",
		"rm", "mv", "rename", "mkdir", "remove":
		return ActivityAccessWrite
	}

	if cat == string(ActivityCategoryCommand) {
		return ActivityAccessExecute
	}
	if cat == string(ActivityCategoryEdit) {
		return ActivityAccessWrite
	}

	switch baseName {
	case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
		return ActivityAccessSubagent
	case "command", "execute", "exec", "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
		"terminal", "run_command", "run_shell_command", "run_tests":
		return ActivityAccessExecute
	case "edit", "edit_file", "write", "write_file", "write_to_file",
		"patch", "apply_patch", "str_replace", "replace_file_content", "multi_replace_file_content",
		"create", "create_file", "delete", "delete_file", "remove", "remove_file",
		"rm", "mv", "move", "move_file", "rename", "rename_file", "mkdir", "make_directory":
		return ActivityAccessWrite
	case "read", "read_file", "search", "grep", "grep_search", "glob", "find", "find_by_name",
		"list", "list_dir", "ls", "view", "view_file", "fetch", "web", "web_search", "search_web",
		"inspect", "think", "mcp":
		return ActivityAccessRead
	}

	switch ClassifyActivityCategory(kind, name) {
	case ActivityCategorySubagent:
		return ActivityAccessSubagent
	case ActivityCategoryCommand:
		return ActivityAccessExecute
	case ActivityCategoryEdit:
		return ActivityAccessWrite
	default:
		return ActivityAccessRead
	}
}

// IsFastActivityDuration reports whether durationMs represents a fast sub-second
// tool execution (0 < durationMs < 1000ms) eligible for quiet/collapsed display.
func IsFastActivityDuration(durationMs int64) bool {
	return durationMs > 0 && durationMs < AttentionQuietWindowMs
}

// SummarizeActivity merges and deduplicates tool calls and worklog entries into
// a single deterministic ActivitySummary. Entries sharing ToolCallID == EntryID
// are merged into one item rather than double-counted, and edited file paths are
// deduplicated across repeated edits.
func SummarizeActivity(toolCalls []ToolCallState, workLog []protocol.WorkLogPayload) ActivitySummary {
	if len(toolCalls) == 0 && len(workLog) == 0 {
		return ActivitySummary{}
	}

	items := make([]ActivityItem, 0, len(toolCalls)+len(workLog))
	indexByTurnAndID := make(map[string]int, len(toolCalls)+len(workLog))
	unkeyedByID := make(map[string]int)
	latestByID := make(map[string]int, len(toolCalls)+len(workLog))
	rawTCByIdx := make(map[int]ToolCallState, len(toolCalls))
	rawWLsByIdx := make(map[int][]protocol.WorkLogPayload, len(workLog))

	activityKey := func(turnID, id string) string {
		return turnID + "\x00" + id
	}
	lookupActivityIdx := func(turnID, id string) int {
		if id == "" {
			return -1
		}
		if turnID != "" {
			if idx, ok := indexByTurnAndID[activityKey(turnID, id)]; ok {
				return idx
			}
			if idx, ok := unkeyedByID[id]; ok {
				return idx
			}
			return -1
		}
		if idx, ok := unkeyedByID[id]; ok {
			return idx
		}
		if idx, ok := latestByID[id]; ok {
			return idx
		}
		return -1
	}
	recordActivityIdx := func(turnID, id string, idx int) {
		if id == "" {
			return
		}
		latestByID[id] = idx
		if turnID != "" {
			indexByTurnAndID[activityKey(turnID, id)] = idx
			if prevUnkeyed, ok := unkeyedByID[id]; ok && prevUnkeyed == idx {
				delete(unkeyedByID, id)
			}
		} else {
			unkeyedByID[id] = idx
		}
	}

	for i, tc := range toolCalls {
		id := strings.TrimSpace(tc.ToolCallID)
		if id == "" {
			id = fmt.Sprintf("tc-%d-%d", tc.Seq, i)
		}
		turnID := strings.TrimSpace(tc.TurnID)
		cat := ClassifyActivityCategory(tc.Kind, tc.Name)
		status := NormalizeActivityStatus(tc.Status)
		cmd := ""
		if cat == ActivityCategoryCommand {
			cmd = ExtractCommandFromInput(tc.Input)
		}
		locs, paths := mergeLocationsAndPaths(tc.Locations, nil)
		title := buildToolCallTitle(cat, tc.Name, cmd, tc.Input, locs, paths)
		inputPreview := FormatInputPreview(tc.Input, defaultInputPreviewMaxRunes)
		var durMs int64
		if !tc.Timestamp.IsZero() && !tc.UpdatedAt.IsZero() && tc.UpdatedAt.After(tc.Timestamp) {
			durMs = tc.UpdatedAt.Sub(tc.Timestamp).Milliseconds()
		}

		item := ActivityItem{
			ID:               id,
			TurnID:           turnID,
			Seq:              tc.Seq,
			Category:         cat,
			AccessKind:       ClassifyActivityAccessKind(tc.Kind, tc.Name, string(cat)),
			Kind:             normalizeActivityKind(tc.Kind, cat),
			Name:             strings.TrimSpace(tc.Name),
			Title:            title,
			Command:          cmd,
			InputText:        inputPreview,
			Output:           FormatOutputPreview(tc.Output, defaultOutputPreviewMaxRunes),
			Locations:        locs,
			FilePaths:        paths,
			Additions:        max(0, tc.Additions),
			Deletions:        max(0, tc.Deletions),
			Status:           status,
			ApprovalDecision: strings.TrimSpace(tc.ApprovalDecision),
			Active:           IsActivityStatusActive(status),
			StartedAt:        tc.Timestamp,
			UpdatedAt:        tc.UpdatedAt,
			DurationMs:       durMs,
		}

		if existingIdx := lookupActivityIdx(turnID, id); existingIdx >= 0 {
			items[existingIdx] = mergeActivityItems(items[existingIdx], item)
			recordActivityIdx(items[existingIdx].TurnID, id, existingIdx)
			prevTC := rawTCByIdx[existingIdx]
			if len(bytes.TrimSpace(prevTC.Input)) == 0 && len(bytes.TrimSpace(tc.Input)) > 0 {
				prevTC.Input = tc.Input
			}
			if tc.Output != "" {
				prevTC.Output = tc.Output
			}
			if prevTC.Name == "" && tc.Name != "" {
				prevTC.Name = tc.Name
			}
			if prevTC.Kind == "" && tc.Kind != "" {
				prevTC.Kind = tc.Kind
			}
			if tc.UpdatedAt.After(prevTC.UpdatedAt) {
				prevTC.UpdatedAt = tc.UpdatedAt
			}
			rawTCByIdx[existingIdx] = prevTC
		} else {
			idx := len(items)
			recordActivityIdx(turnID, id, idx)
			items = append(items, item)
			rawTCByIdx[idx] = tc
		}
	}

	for i, wl := range workLog {
		id := strings.TrimSpace(wl.EntryID)
		wlTurnID := strings.TrimSpace(wl.TurnID)
		matchedIdx := -1
		if id != "" {
			matchedIdx = lookupActivityIdx(wlTurnID, id)
		} else {
			id = fmt.Sprintf("wl-%d", i)
		}

		wlCat := ClassifyActivityCategory(wl.Kind, wl.Title)
		if wl.Subagent != nil {
			wlCat = ActivityCategorySubagent
		}
		wlStatus := NormalizeActivityStatus(wl.Status)
		wlTitle := cleanSingleLine(wl.Title, defaultTitleMaxRunes)
		wlSummary := cleanSingleLine(wl.Summary, defaultTitleMaxRunes)

		if matchedIdx >= 0 {
			existing := items[matchedIdx]
			if existing.TurnID == "" && wlTurnID != "" {
				existing.TurnID = wlTurnID
				recordActivityIdx(existing.TurnID, id, matchedIdx)
			}
			// Preserve specific categories (e.g. subagent, command, edit) when the
			// WorkLog carries a more specific classification than a generic tool call,
			// while keeping send_message follow-ups from being misclassified by legacy
			// "command" worklog defaults.
			if wlCat == ActivityCategorySubagent ||
				(existing.Category == ActivityCategoryTool && wlCat != ActivityCategoryTool && !isFollowUpToolName(existing.Name)) {
				existing.Category = wlCat
				existing.Kind = normalizeActivityKind(wl.Kind, wlCat)
			}
			locs, paths := mergeLocationsAndPaths(existing.Locations, wl.FilePaths)
			existing.Locations = locs
			existing.FilePaths = paths
			if wl.Additions > existing.Additions {
				existing.Additions = wl.Additions
			}
			if wl.Deletions > existing.Deletions {
				existing.Deletions = wl.Deletions
			}
			if wl.Subagent != nil && wl.Subagent.DurationMs > 0 {
				existing.DurationMs = wl.Subagent.DurationMs
			}
			if wlSummary != "" && (existing.Summary == "" || (wl.Subagent != nil && !IsActivityStatusActive(wlStatus))) {
				existing.Summary = wlSummary
			}
			if existing.Category == ActivityCategoryCommand && existing.Command == "" && wlTitle != "" && !isGenericCommandTitle(wlTitle) {
				existing.Command = strings.TrimSpace(wl.Title)
			}
			existing.Title = choosePreferredTitle(existing, wlTitle)
			existing.Status = mergeActivityStatus(existing.Status, wlStatus)
			existing.Active = IsActivityStatusActive(existing.Status)
			existing.AccessKind = ClassifyActivityAccessKind(existing.Kind, existing.Name, string(existing.Category))
			items[matchedIdx] = existing
			rawWLsByIdx[matchedIdx] = append(rawWLsByIdx[matchedIdx], wl)
			continue
		}

		locs, paths := mergeLocationsAndPaths(nil, wl.FilePaths)
		cmd := ""
		if wlCat == ActivityCategoryCommand && wlTitle != "" && !isGenericCommandTitle(wlTitle) {
			cmd = strings.TrimSpace(wl.Title)
		}
		title := wlTitle
		if title == "" {
			title = formatFallbackFilesTitle(paths, strings.TrimSpace(wl.Kind))
		}
		if title == "" {
			title = id
		}
		var durMs int64
		if wl.Subagent != nil && wl.Subagent.DurationMs > 0 {
			durMs = wl.Subagent.DurationMs
		}

		item := ActivityItem{
			ID:         id,
			TurnID:     wlTurnID,
			Seq:        wl.Seq,
			Category:   wlCat,
			AccessKind: ClassifyActivityAccessKind(wl.Kind, "", string(wlCat)),
			Kind:       normalizeActivityKind(wl.Kind, wlCat),
			Title:      title,
			Command:    cmd,
			Summary:    wlSummary,
			Locations:  locs,
			FilePaths:  paths,
			Additions:  max(0, wl.Additions),
			Deletions:  max(0, wl.Deletions),
			Status:     wlStatus,
			Active:     IsActivityStatusActive(wlStatus),
			DurationMs: durMs,
		}
		idx := len(items)
		if id != "" {
			recordActivityIdx(wlTurnID, id, idx)
		}
		items = append(items, item)
		rawWLsByIdx[idx] = append(rawWLsByIdx[idx], wl)
	}

	finalizeCollabPostPass(items, rawTCByIdx, rawWLsByIdx)

	for i := range items {
		items[i].AccessKind = ClassifyActivityAccessKind(items[i].Kind, items[i].Name, string(items[i].Category))
	}

	summary := ActivitySummary{
		Items: items,
	}

	seenEdited := make(map[string]bool)
	unkeyedEdits := 0
	for _, it := range items {
		isLinkedFollowUp := it.Collab != nil && it.Collab.Kind == CollabKindFollowUp && it.Collab.LinkedItemID != ""
		if isLinkedFollowUp {
			continue
		}
		summary.TotalCount++
		if it.Active {
			summary.ActiveCount++
			if it.Category == ActivityCategoryCommand {
				summary.ActiveCommandCount++
			}
		}
		if it.Status == "failed" {
			summary.FailedCount++
		}
		switch it.Category {
		case ActivityCategoryCommand:
			summary.CommandCount++
		case ActivityCategorySubagent:
			if it.Collab == nil || it.Collab.Kind != CollabKindFollowUp {
				summary.SubagentCount++
			}
		case ActivityCategoryEdit:
			addedAnyPath := false
			for _, fp := range it.FilePaths {
				norm := normalizeActivityPathKey(fp)
				if norm == "" {
					continue
				}
				addedAnyPath = true
				if !seenEdited[norm] {
					seenEdited[norm] = true
					summary.EditedFiles = append(summary.EditedFiles, fp)
				}
			}
			if !addedAnyPath {
				unkeyedEdits++
			}
		default:
			summary.ToolCount++
		}
	}
	summary.EditedFileCount = len(summary.EditedFiles) + unkeyedEdits
	return summary
}

// ExtractCommandFromInput inspects a tool call's JSON input payload and extracts
// the shell command text when present.
func ExtractCommandFromInput(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return ""
	}
	for _, key := range []string{"command", "cmd", "CommandLine", "command_line", "script"} {
		if val, ok := obj[key]; ok {
			if s, ok := val.(string); ok {
				if clean := strings.TrimSpace(s); clean != "" {
					return clean
				}
			}
		}
	}
	if argv, ok := obj["argv"].([]any); ok && len(argv) > 0 {
		parts := make([]string, 0, len(argv))
		for _, a := range argv {
			if s, ok := a.(string); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, strings.TrimSpace(s))
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, " ")
		}
	}
	return ""
}

// FormatInputPreview formats raw tool input JSON into a concise readable string
// bounded to maxRunes so detail drawers stay responsive on large payloads.
func FormatInputPreview(raw json.RawMessage, maxRunes int) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("{}")) {
		return ""
	}
	var buf bytes.Buffer
	out := string(trimmed)
	if err := json.Indent(&buf, trimmed, "", "  "); err == nil {
		out = buf.String()
	}
	if maxRunes > 0 && utf8.RuneCountInString(out) > maxRunes {
		runes := []rune(out)
		return strings.TrimSpace(string(runes[:maxRunes])) + "…"
	}
	return out
}

func cloneActivitySummary(in *ActivitySummary) *ActivitySummary {
	if in == nil {
		return nil
	}
	cp := *in
	cp.EditedFiles = slices.Clone(in.EditedFiles)
	if len(in.Items) > 0 {
		cp.Items = make([]ActivityItem, len(in.Items))
		for i, it := range in.Items {
			itCopy := it
			itCopy.Locations = slices.Clone(it.Locations)
			itCopy.FilePaths = slices.Clone(it.FilePaths)
			itCopy.Collab = cloneSubagentCollab(it.Collab)
			cp.Items[i] = itCopy
		}
	}
	return &cp
}

func normalizeToolBaseName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if idx := strings.LastIndexAny(s, ":/\\"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	return s
}

func normalizeActivityKind(rawKind string, cat ActivityCategory) string {
	k := strings.ToLower(strings.TrimSpace(rawKind))
	if k == "" {
		return string(cat)
	}
	if k == "execute" {
		return "command"
	}
	return k
}

func isGenericCommandTitle(title string) bool {
	switch normalizeToolBaseName(title) {
	case "", "bash", "shell", "sh", "zsh", "cmd", "pwsh", "powershell", "command", "execute", "run_command", "terminal":
		return true
	default:
		return false
	}
}

func isGenericEditTitle(title string) bool {
	switch normalizeToolBaseName(title) {
	case "", "edit", "edit_file", "write", "write_file", "apply_patch", "patch", "file_edit", "file_change":
		return true
	default:
		return false
	}
}

func extractSearchQuery(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return ""
	}
	for _, key := range []string{"query", "Query", "pattern", "regex", "search"} {
		if val, ok := obj[key]; ok {
			if s, ok := val.(string); ok {
				if clean := strings.TrimSpace(s); clean != "" {
					return clean
				}
			}
		}
	}
	return ""
}

func buildToolCallTitle(
	cat ActivityCategory,
	name string,
	cmd string,
	rawInput json.RawMessage,
	locs []protocol.FileLocation,
	paths []string,
) string {
	cleanName := strings.TrimSpace(name)
	switch cat {
	case ActivityCategoryCommand:
		if cmd != "" {
			return cleanSingleLine(cmd, defaultTitleMaxRunes)
		}
	case ActivityCategoryEdit:
		if len(paths) > 0 && isGenericEditTitle(cleanName) {
			return formatFallbackFilesTitle(paths, cleanName)
		}
	default:
		if q := extractSearchQuery(rawInput); q != "" && cleanName != "" {
			return cleanSingleLine(cleanName+" · "+q, defaultTitleMaxRunes)
		}
	}
	if cleanName != "" {
		return cleanSingleLine(cleanName, defaultTitleMaxRunes)
	}
	if len(locs) > 0 && strings.TrimSpace(locs[0].Path) != "" {
		return filepath.Base(strings.TrimSpace(locs[0].Path))
	}
	return string(cat)
}

func choosePreferredTitle(existing ActivityItem, wlTitle string) string {
	if wlTitle == "" || wlTitle == existing.ID {
		return existing.Title
	}
	switch existing.Category {
	case ActivityCategoryCommand:
		if existing.Command != "" {
			return cleanSingleLine(existing.Command, defaultTitleMaxRunes)
		}
		if !isGenericCommandTitle(wlTitle) {
			return wlTitle
		}
		return existing.Title
	case ActivityCategoryEdit:
		if !isGenericEditTitle(wlTitle) {
			return wlTitle
		}
		return existing.Title
	default:
		// If the tool call already carries a distinctive tool name and the worklog
		// title differs (e.g. human intent vs tool name), prefer the richer worklog
		// title while preserving Name on the item.
		if strings.EqualFold(wlTitle, existing.Name) {
			return existing.Title
		}
		return wlTitle
	}
}

func formatFallbackFilesTitle(paths []string, fallback string) string {
	if len(paths) == 0 {
		return fallback
	}
	bases := make([]string, 0, min(3, len(paths)))
	for _, p := range paths {
		b := pathBaseClean(p)
		if b != "" {
			bases = append(bases, b)
		}
		if len(bases) == 3 {
			break
		}
	}
	if len(bases) == 0 {
		return fallback
	}
	if len(paths) > len(bases) {
		return fmt.Sprintf("%s +%d", strings.Join(bases, ", "), len(paths)-len(bases))
	}
	return strings.Join(bases, ", ")
}

func pathBaseClean(p string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if clean == "" {
		return ""
	}
	return path.Base(clean)
}

func normalizeActivityPathKey(p string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if clean == "" {
		return ""
	}
	clean = path.Clean(clean)
	if clean == "." || clean == "/" {
		return ""
	}
	return strings.TrimPrefix(clean, "./")
}

func mergeLocationsAndPaths(locs []protocol.FileLocation, extraPaths []string) ([]protocol.FileLocation, []string) {
	var outLocs []protocol.FileLocation
	var outPaths []string
	seenLoc := make(map[string]bool)
	seenPath := make(map[string]bool)

	for _, loc := range locs {
		p := strings.TrimSpace(loc.Path)
		if p == "" {
			continue
		}
		norm := normalizeActivityPathKey(p)
		locKey := fmt.Sprintf("%s:%d:%d", norm, loc.StartLine, loc.EndLine)
		if !seenLoc[locKey] {
			seenLoc[locKey] = true
			outLocs = append(outLocs, protocol.FileLocation{
				Path:      p,
				StartLine: loc.StartLine,
				EndLine:   loc.EndLine,
			})
		}
		if norm != "" && !seenPath[norm] {
			seenPath[norm] = true
			outPaths = append(outPaths, p)
		}
	}

	for _, rawP := range extraPaths {
		p := strings.TrimSpace(rawP)
		norm := normalizeActivityPathKey(p)
		if norm == "" || seenPath[norm] {
			continue
		}
		seenPath[norm] = true
		outPaths = append(outPaths, p)
	}
	return outLocs, outPaths
}

func mergeActivityStatus(a, b string) string {
	na := NormalizeActivityStatus(a)
	nb := NormalizeActivityStatus(b)
	if na == "failed" || nb == "failed" {
		return "failed"
	}
	if na == "done" || nb == "done" {
		return "done"
	}
	if na == "running" || nb == "running" {
		return "running"
	}
	if nb != "" {
		return nb
	}
	return na
}

func mergeActivityItems(base, incoming ActivityItem) ActivityItem {
	out := base
	if out.TurnID == "" {
		out.TurnID = incoming.TurnID
	}
	if out.Seq == 0 {
		out.Seq = incoming.Seq
	}
	if out.Name == "" {
		out.Name = incoming.Name
	}
	if out.Command == "" {
		out.Command = incoming.Command
	}
	if out.Summary == "" {
		out.Summary = incoming.Summary
	}
	if out.InputText == "" {
		out.InputText = incoming.InputText
	}
	if incoming.Output != "" {
		out.Output = incoming.Output
	}
	if incoming.Title != "" && (out.Title == "" || out.Title == out.ID) {
		out.Title = incoming.Title
	}
	locs, paths := mergeLocationsAndPaths(append(out.Locations, incoming.Locations...), append(out.FilePaths, incoming.FilePaths...))
	out.Locations = locs
	out.FilePaths = paths
	if incoming.Additions > out.Additions {
		out.Additions = incoming.Additions
	}
	if incoming.Deletions > out.Deletions {
		out.Deletions = incoming.Deletions
	}
	out.Status = mergeActivityStatus(out.Status, incoming.Status)
	out.Active = IsActivityStatusActive(out.Status)
	if incoming.ApprovalDecision != "" {
		out.ApprovalDecision = incoming.ApprovalDecision
	}
	if incoming.AccessKind != "" && (out.AccessKind == "" || out.AccessKind == ActivityAccessRead) {
		out.AccessKind = incoming.AccessKind
	}
	if out.StartedAt.IsZero() || (!incoming.StartedAt.IsZero() && incoming.StartedAt.Before(out.StartedAt)) {
		out.StartedAt = incoming.StartedAt
	}
	if incoming.UpdatedAt.After(out.UpdatedAt) {
		out.UpdatedAt = incoming.UpdatedAt
	}
	if !out.StartedAt.IsZero() && !out.UpdatedAt.IsZero() && out.UpdatedAt.After(out.StartedAt) {
		out.DurationMs = out.UpdatedAt.Sub(out.StartedAt).Milliseconds()
	} else if incoming.DurationMs > out.DurationMs {
		out.DurationMs = incoming.DurationMs
	}
	out.Collab = mergeSubagentCollab(out.Collab, incoming.Collab)
	return out
}

func cleanSingleLine(s string, maxRunes int) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(trimmed))
	inSpace := false
	for _, r := range trimmed {
		if r == '\r' || r == '\n' || r == '\t' || r == ' ' {
			if !inSpace {
				sb.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		sb.WriteRune(r)
	}
	out := strings.TrimSpace(sb.String())
	if maxRunes > 0 && utf8.RuneCountInString(out) > maxRunes {
		runes := []rune(out)
		return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
	}
	return out
}

// FormatOutputPreview bounds an activity item's tool output to maxRunes (UTF-8
// rune safe) so ActivitySummary never duplicates multi-kilobyte raw tool dumps
// beyond what desktop and mobile detail drawers preview.
func FormatOutputPreview(raw string, maxRunes int) string {
	trimmed := strings.TrimRight(raw, "\r\n")
	if trimmed == "" || maxRunes <= 0 {
		return trimmed
	}
	if len(trimmed) <= maxRunes {
		return trimmed
	}
	if utf8.RuneCountInString(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	return strings.TrimRight(string(runes[:maxRunes]), " \t\r\n") + "…"
}
