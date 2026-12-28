package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

// CollabKind identifies whether a collaboration entry is an initial subagent
// assignment or a follow-up message sent to an existing colleague.
type CollabKind string

const (
	CollabKindAssignment CollabKind = "assignment"
	CollabKindFollowUp   CollabKind = "followup"
)

const (
	maxCollabDisplayNameRunes = 40
	maxCollabSummaryRunes     = 120
	maxCollabBriefRunes       = 6000
	maxCollabHandoffRunes     = 4000
	maxCollabUpdates          = 3
)

// SubagentTelemetry captures structured cost, throughput, token, and timing
// telemetry for a Skein-managed cross-harness subagent execution.
type SubagentTelemetry struct {
	CostUSD          float64        `json:"cost_usd,omitempty"`
	CostSource       string         `json:"cost_source,omitempty"` // "reported" | "estimated" | "unknown"
	TokensPerSec     float64        `json:"tokens_per_sec,omitempty"`
	ThroughputTier   ThroughputTier `json:"throughput_tier,omitempty"`
	TotalTokens      int64          `json:"total_tokens,omitempty"`
	InputTokens      int64          `json:"input_tokens,omitempty"`
	OutputTokens     int64          `json:"output_tokens,omitempty"`
	ReasoningTokens  int64          `json:"reasoning_tokens,omitempty"`
	CachedTokens     int64          `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64          `json:"cache_write_tokens,omitempty"`
	DurationMs       int64          `json:"duration_ms,omitempty"`
	ActiveStreamMs   int64          `json:"active_stream_ms,omitempty"`
	TTFTMs           int64          `json:"ttft_ms,omitempty"`
}

// SubagentCollab is the Layer 1 cross-platform view model for a subagent
// assignment or follow-up message. Desktop and mobile UIs render directly from
// these structured fields without parsing raw JSON payloads.
type SubagentCollab struct {
	Kind               CollabKind           `json:"kind"`
	ChildSessionID     string               `json:"child_session_id,omitempty"`
	Role               string               `json:"role,omitempty"`
	Harness            protocol.HarnessKind `json:"harness,omitempty"`
	DisplayName        string               `json:"display_name,omitempty"`
	NameSource         string               `json:"name_source,omitempty"` // role|agent_type|description|type|ordinal
	Monogram           string               `json:"monogram,omitempty"`
	Ordinal            int                  `json:"ordinal,omitempty"`
	ToneIndex          int                  `json:"tone_index"` // 0..3: (Ordinal-1) % 4
	Summary            string               `json:"summary,omitempty"`
	Brief              string               `json:"brief,omitempty"`
	BriefSections      []CollabBriefSection `json:"brief_sections,omitempty"`
	BriefTruncated     bool                 `json:"brief_truncated,omitempty"`
	BriefOriginalBytes int                  `json:"brief_original_bytes,omitempty"`
	SubTasks           []CollabSubTask      `json:"sub_tasks,omitempty"`
	TypeCode           string               `json:"type_code,omitempty"`      // generalist|research|image|reviewer|custom
	TypeRaw            string               `json:"type_raw,omitempty"`
	ModelCode          string               `json:"model_code,omitempty"`     // same|pro|flash|flash_lite|custom
	ModelRaw           string               `json:"model_raw,omitempty"`
	ModelDisplay       string               `json:"model_display,omitempty"`
	Effort             string               `json:"effort,omitempty"`
	Ephemeral          bool                 `json:"ephemeral,omitempty"`
	WorkspaceCode      string               `json:"workspace_code,omitempty"` // shared|branch|copy
	Phase              string               `json:"phase,omitempty"`          // pending|dispatched|working|reported|failed
	ConversationID     string               `json:"conversation_id,omitempty"`
	Updates            []CollabUpdate       `json:"updates,omitempty"`
	Handoff            string               `json:"handoff,omitempty"`
	FollowUps          []CollabFollowUp     `json:"follow_ups,omitempty"`
	Recipient          string               `json:"recipient,omitempty"`
	LinkedItemID       string               `json:"linked_item_id,omitempty"`
	Metrics            *SubagentTelemetry   `json:"metrics,omitempty"`
}

// CollabBriefSection represents a logical markdown section inside a colleague's
// assignment brief so UIs can show task/context/deliverable inline and fold rules.
type CollabBriefSection struct {
	Kind    string `json:"kind"` // task|context|deliverable|rules|other
	Heading string `json:"heading,omitempty"`
	Body    string `json:"body"`
}

// CollabSubTask captures a structured sub-task entry from fan-out task tools (e.g. OMP `task`).
type CollabSubTask struct {
	Name  string `json:"name,omitempty"`
	Agent string `json:"agent,omitempty"`
	Task  string `json:"task,omitempty"`
}

// CollabUpdate records a concise progress update reported while a colleague works.
type CollabUpdate struct {
	Text string    `json:"text"`
	At   time.Time `json:"at,omitempty"`
}

// CollabFollowUp records a follow-up message (`send_message`) linked to a colleague assignment.
type CollabFollowUp struct {
	ItemID string    `json:"item_id,omitempty"`
	Text   string    `json:"text"`
	At     time.Time `json:"at,omitempty"`
}

var (
	reMarkdownHeading   = regexp.MustCompile(`^#{1,4}\s+(.+?)\s*#*$`)
	reAllCapsLabelOnly  = regexp.MustCompile(`^([A-Z][A-Z0-9 _/-]{2,})[:：]\s*$`)
	reAllCapsLabelLine  = regexp.MustCompile(`^([A-Z][A-Z0-9 _/-]{3,})[:：]\s+(.+)$`)
	reKnownLabelOnly    = regexp.MustCompile(`(?i)^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s*$`)
	reKnownLabelLine    = regexp.MustCompile(`(?i)^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s+(.+)$`)
	reTaskHeadingMatch  = regexp.MustCompile(`(?i)^(task|goal|objective|任务|目标|需求)`)
	reGreetingOnly      = regexp.MustCompile(`(?i)^(hi|hello|hey|你好|您好)[\s,!！，。.]*$`)
	reGreetingPrefix    = regexp.MustCompile(`(?i)^(hi|hello|hey|你好|您好)[\s,!！，]+`)
	reRoleBoilerplate   = regexp.MustCompile(`(?i)^you are\s+`)
	reConversationIDKV  = regexp.MustCompile(`(?i)"conversation_?id"\s*:\s*"([^"]+)"`)
	reProgressLine      = regexp.MustCompile(`(?i)^(running\s+(agent|background\s+task)\b|spawned\b|\[progress\]\s*)`)
	reAsyncNoticeLine   = regexp.MustCompile(`(?i)^(the\s+subagent\s+(will\s+send\s+you\s+a\s+message|is\s+running\s+in\s+the\s+background|runs\s+asynchronously)\b|do\s+not\s+poll\b|you\s+will\s+be\s+notified\b)`)
	collabMonogramStops = map[string]bool{
		"the": true, "a": true, "an": true, "of": true, "for": true,
		"and": true, "to": true, "in": true, "on": true, "with": true,
		"agent": true, "subagent": true, "sa": true,
	}
	collabMetaOnlyKeys = map[string]bool{
		"conversationid": true, "conversation_id": true,
		"role": true, "typename": true, "type_name": true,
		"status": true, "model": true, "workspace": true,
		"agent_id": true, "id": true,
	}
)

// isCollabTool reports whether a tool call name or kind belongs to the
// subagent/colleague collaboration family (used for 24 KiB input bounding).
func isCollabTool(name, kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "subagent", "agent", "collab_agent":
		return true
	}
	base := normalizeToolBaseName(name)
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

func isFollowUpToolName(name string) bool {
	base := normalizeToolBaseName(name)
	if base == "send_message" {
		return true
	}
	return strings.TrimSpace(strings.TrimPrefix(base, "run ")) == "send_message"
}

func isSubagentSpawnToolName(name string) bool {
	base := normalizeToolBaseName(name)
	switch base {
	case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
		return true
	}
	if strings.HasPrefix(base, "run ") {
		switch strings.TrimSpace(strings.TrimPrefix(base, "run ")) {
		case "subagent", "invoke_subagent", "spawn_agent", "sub_agent", "dispatch_agent":
			return true
		}
	}
	return false
}

func isGenericCollabName(s string) bool {
	base := normalizeToolBaseName(s)
	base = strings.TrimSpace(strings.TrimPrefix(base, "run "))
	switch base {
	case "", "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
		"task", "agent", "sub_agent", "delegate", "dispatch_agent", "collab_agent", "tool":
		return true
	default:
		return false
	}
}

// BuildSubagentCollab constructs the deterministic Layer 1 SubagentCollab view
// model from raw tool-call JSON input, tool output, optional worklog metadata,
// and normalized status. Returns nil for non-collaboration items.
func BuildSubagentCollab(
	tc ToolCallState,
	wl *protocol.WorkLogPayload,
	normalizedStatus string,
	item ActivityItem,
) *SubagentCollab {
	isFollowUp := isFollowUpToolName(tc.Name) || isFollowUpToolName(item.Name)
	isAssignment := !isFollowUp && (item.Category == ActivityCategorySubagent ||
		ClassifyActivityCategory(tc.Kind, tc.Name) == ActivityCategorySubagent ||
		(wl != nil && (wl.Subagent != nil || ClassifyActivityCategory(wl.Kind, wl.Title) == ActivityCategorySubagent)))
	if !isFollowUp && !isAssignment {
		return nil
	}

	rawMap, ciMap := parseCollabInputMap(tc.Input, item.InputText)
	out := &SubagentCollab{}
	if isFollowUp {
		out.Kind = CollabKindFollowUp
	} else {
		out.Kind = CollabKindAssignment
	}

	if v, ok := lookupCollabField(rawMap, ciMap, "_truncated"); ok {
		if b, isBool := v.(bool); isBool && b {
			out.BriefTruncated = true
		}
	}
	if v, ok := lookupCollabField(rawMap, ciMap, "_original_bytes"); ok {
		if n := jsonNumberToInt(v); n > 0 {
			out.BriefOriginalBytes = n
		}
	}

	out.Recipient = strings.TrimSpace(getCollabString(rawMap, ciMap, "Recipient", "recipient", "to", "agent_id", "target"))

	if isFollowUp {
		brief := normalizeCollabBriefText(getCollabString(rawMap, ciMap, "Message", "message", "Prompt", "prompt", "text", "body", "content"))
		if brief == "" && wl != nil && strings.TrimSpace(wl.Summary) != "" {
			brief = normalizeCollabBriefText(wl.Summary)
		}
		if utf8.RuneCountInString(brief) > maxCollabBriefRunes {
			if out.BriefOriginalBytes == 0 {
				out.BriefOriginalBytes = len(brief)
			}
			out.BriefTruncated = true
			brief = truncateCollabRunes(brief, maxCollabBriefRunes)
		}
		out.Brief = brief
		out.Summary = extractFollowUpSummary(brief)

		rawOutput := tc.Output
		if rawOutput == "" {
			rawOutput = item.Output
		}
		convID, updates, handoff, _ := extractCollabOutputState(rawOutput, wl, firstNonZeroTime(item.UpdatedAt, tc.UpdatedAt))
		out.ConversationID = convID
		out.Updates = updates
		out.Handoff = handoff
		out.Phase = resolveCollabPhase(out.Kind, normalizedStatus, tc.Name, item.Name, out.Handoff, out.ConversationID, false)
		return out
	}

	// Assignment path
	out.SubTasks = extractCollabSubTasks(rawMap, ciMap)

	var subMeta *protocol.SubagentRunMeta
	if wl != nil && wl.Subagent != nil {
		subMeta = wl.Subagent
		out.ChildSessionID = strings.TrimSpace(subMeta.ChildSessionID)
		out.Role = strings.TrimSpace(subMeta.Role)
		out.Harness = protocol.HarnessKind(strings.TrimSpace(string(subMeta.Harness)))
		out.Effort = strings.TrimSpace(subMeta.ReasoningEffort)
		out.Ephemeral = subMeta.Ephemeral
	}

	rawType := getCollabString(rawMap, ciMap, "TypeName", "type_name", "agent_type", "subagent_type", "agent")
	if rawType == "" && subMeta != nil && out.Role != "" {
		rawType = out.Role
	}
	if rawType == "" && len(out.SubTasks) > 0 {
		rawType = inferSubTasksRawType(out.SubTasks)
	}
	out.TypeCode, out.TypeRaw = mapCollabTypeCode(rawType)
	if out.TypeCode == "" && subMeta != nil {
		out.TypeCode = "generalist"
	}

	rawModel := getCollabString(rawMap, ciMap, "Model", "model")
	if subMeta != nil && strings.TrimSpace(subMeta.Model) != "" {
		rawModel = strings.TrimSpace(subMeta.Model)
	}
	out.ModelCode, out.ModelRaw = mapCollabModelCode(rawModel)
	if subMeta != nil && strings.TrimSpace(subMeta.Model) != "" {
		m := strings.TrimSpace(subMeta.Model)
		if out.ModelRaw == "" {
			out.ModelRaw = m
		}
		out.ModelDisplay = m
	}

	rawWorkspace := getCollabString(rawMap, ciMap, "Workspace", "workspace", "isolation")
	out.WorkspaceCode = mapCollabWorkspaceCode(rawWorkspace)

	roleVal := getCollabString(rawMap, ciMap, "Role", "role")
	agentTypeVal := getCollabString(rawMap, ciMap, "agent_type", "subagent_type")
	nameVal := getCollabString(rawMap, ciMap, "name", "Name")
	titleVal := getCollabString(rawMap, ciMap, "Title", "title")
	descVal := getCollabString(rawMap, ciMap, "description", "Description")

	switch {
	case subMeta != nil && wl != nil && strings.TrimSpace(wl.Title) != "" && wl.Title != item.ID && !isGenericCollabName(wl.Title):
		out.DisplayName = cleanCollabDisplayName(wl.Title)
		out.NameSource = "role"
	case subMeta != nil && out.Role != "" && !isGenericCollabName(out.Role):
		out.DisplayName = formatRoleDisplayName(out.Role)
		out.NameSource = "role"
	case roleVal != "" && !isGenericCollabName(roleVal):
		out.DisplayName = cleanCollabDisplayName(roleVal)
		out.NameSource = "role"
	case agentTypeVal != "" && !isGenericCollabName(agentTypeVal):
		out.DisplayName = cleanCollabDisplayName(agentTypeVal)
		out.NameSource = "agent_type"
	case nameVal != "" && !isGenericCollabName(nameVal):
		out.DisplayName = cleanCollabDisplayName(nameVal)
		out.NameSource = "role"
	case len(out.SubTasks) == 1 && out.SubTasks[0].Name != "" && !isGenericCollabName(out.SubTasks[0].Name):
		out.DisplayName = cleanCollabDisplayName(out.SubTasks[0].Name)
		out.NameSource = "role"
	case titleVal != "" && !isGenericCollabName(titleVal):
		out.DisplayName = cleanCollabDisplayName(titleVal)
		out.NameSource = "role"
	case wl != nil && strings.TrimSpace(wl.Title) != "" && wl.Title != item.ID && !isGenericCollabName(wl.Title):
		out.DisplayName = cleanCollabDisplayName(wl.Title)
		out.NameSource = "role"
	case len(rawMap) == 0 && wl == nil && strings.TrimSpace(item.Title) != "" && item.Title != item.ID && !isGenericCollabName(item.Title):
		out.DisplayName = cleanCollabDisplayName(item.Title)
		out.NameSource = "role"
	case descVal != "" && !isGenericCollabName(descVal):
		out.DisplayName = ""
		out.NameSource = "description"
	case out.TypeCode != "":
		out.DisplayName = ""
		out.NameSource = "type"
	default:
		out.DisplayName = ""
		out.NameSource = "ordinal"
	}

	out.Monogram = deriveCollabMonogram(out.DisplayName, out.NameSource, out.TypeCode)

	brief := getCollabString(rawMap, ciMap, "Prompt", "prompt", "Message", "message", "instructions", "task")
	if subMeta != nil && strings.TrimSpace(subMeta.Prompt) != "" {
		brief = subMeta.Prompt
	}
	ctxText := getCollabString(rawMap, ciMap, "context", "Context")
	if brief == "" && len(out.SubTasks) > 0 {
		brief = synthesizeSubTasksBrief(ctxText, out.SubTasks)
	} else if brief == "" && ctxText != "" {
		brief = ctxText
	} else if brief == "" && descVal != "" {
		brief = descVal
	} else if brief == "" && wl != nil && strings.TrimSpace(wl.Summary) != "" {
		brief = wl.Summary
	}

	brief = normalizeCollabBriefText(brief)
	if brief != "" {
		out.BriefSections = parseBriefSections(brief)
	}
	if utf8.RuneCountInString(brief) > maxCollabBriefRunes {
		if out.BriefOriginalBytes == 0 {
			out.BriefOriginalBytes = len(brief)
		}
		out.BriefTruncated = true
		brief = truncateCollabRunes(brief, maxCollabBriefRunes)
		trimBriefSectionsToMaxRunes(out.BriefSections, maxCollabBriefRunes)
	}
	out.Brief = brief

	summaryWL := wl
	if subMeta != nil && wl != nil && !IsActivityStatusActive(normalizedStatus) && reProgressLine.MatchString(strings.TrimSpace(wl.Summary)) && out.Brief != "" {
		cp := *wl
		cp.Summary = ""
		summaryWL = &cp
	}
	out.Summary = extractAssignmentSummary(descVal, titleVal, out.DisplayName, out.SubTasks, summaryWL, out.Brief, out.BriefSections)

	rawOutput := tc.Output
	if rawOutput == "" {
		rawOutput = item.Output
	}
	convID, updates, handoff, matchedCreated := extractCollabOutputState(rawOutput, wl, firstNonZeroTime(item.UpdatedAt, tc.UpdatedAt))
	if subMeta != nil && strings.TrimSpace(subMeta.FinalReply) != "" {
		handoff = FormatOutputPreview(normalizeCollabBriefText(subMeta.FinalReply), maxCollabHandoffRunes)
	}
	out.ConversationID = convID
	out.Updates = updates
	out.Handoff = handoff
	out.Phase = resolveCollabPhase(out.Kind, normalizedStatus, tc.Name, item.Name, out.Handoff, out.ConversationID, matchedCreated)
	if subMeta != nil {
		out.Metrics = buildSubagentTelemetry(subMeta)
	}

	return out
}

// EnrichSubagentCollabContext backfills parent session harness, model, and effort
// metadata onto native harness subagent cards that do not carry explicit Skein
// cross-harness SubagentRunMeta.
func EnrichSubagentCollabContext(
	items []ActivityItem,
	sessionHarness protocol.HarnessKind,
	sessionModel string,
	sessionEffort string,
) {
	if len(items) == 0 {
		return
	}
	sessHarness := protocol.HarnessKind(strings.TrimSpace(string(sessionHarness)))
	sessModel := strings.TrimSpace(sessionModel)
	sessEffort := strings.TrimSpace(sessionEffort)
	for i := range items {
		c := items[i].Collab
		if c == nil || c.Kind != CollabKindAssignment {
			continue
		}
		if c.Harness == "" && sessHarness != "" {
			c.Harness = sessHarness
		}
		if c.ModelDisplay == "" {
			if raw := strings.TrimSpace(c.ModelRaw); raw != "" {
				c.ModelDisplay = raw
			} else if c.ModelCode == "same" && sessModel != "" {
				c.ModelDisplay = sessModel
				if c.Effort == "" && sessEffort != "" {
					c.Effort = sessEffort
				}
			}
		}
	}
}

func buildSubagentTelemetry(meta *protocol.SubagentRunMeta) *SubagentTelemetry {
	if meta == nil {
		return nil
	}
	if meta.DurationMs <= 0 && meta.ActiveStreamMs <= 0 && meta.TTFTMs <= 0 && meta.TokensPerSec <= 0 && meta.Usage == nil {
		return nil
	}
	t := &SubagentTelemetry{
		DurationMs:     max(int64(0), meta.DurationMs),
		ActiveStreamMs: max(int64(0), meta.ActiveStreamMs),
		TTFTMs:         max(int64(0), meta.TTFTMs),
	}
	var genTok int64
	if meta.Usage != nil {
		uncachedIn, cacheRead, cacheWrite, outTok, reasonTok := protocol.EffectiveTokenComponents(meta.Harness, *meta.Usage)
		t.TotalTokens = protocol.EffectiveTotalTokens(meta.Harness, *meta.Usage)
		t.InputTokens = uncachedIn
		t.OutputTokens = outTok
		t.ReasoningTokens = reasonTok
		t.CachedTokens = cacheRead
		t.CacheWriteTokens = cacheWrite
		if meta.Usage.CostUSD > 0 && !math.IsNaN(meta.Usage.CostUSD) && !math.IsInf(meta.Usage.CostUSD, 0) {
			t.CostUSD = meta.Usage.CostUSD
		}
		t.CostSource = strings.TrimSpace(meta.Usage.CostSource)
		genTok = outTok + reasonTok
	}
	tps := roundTPS(meta.TokensPerSec)
	if tps <= 0 && genTok > 0 {
		denomMs := t.ActiveStreamMs
		if denomMs <= 0 {
			denomMs = t.DurationMs
		}
		if denomMs > 0 {
			tps = roundTPS(float64(genTok) / (float64(denomMs) / 1000.0))
		}
	}
	t.TokensPerSec = tps
	t.ThroughputTier = ThroughputSpeedTier(tps)
	return t
}

func formatRoleDisplayName(role string) string {
	trimmed := strings.TrimSpace(role)
	if trimmed == "" {
		return ""
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	})
	if len(parts) == 0 {
		return cleanCollabDisplayName(trimmed)
	}
	for i, p := range parts {
		runes := []rune(p)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
			parts[i] = string(runes)
		}
	}
	return cleanCollabDisplayName(strings.Join(parts, " "))
}

func cloneSubagentRunMeta(in *protocol.SubagentRunMeta) *protocol.SubagentRunMeta {
	if in == nil {
		return nil
	}
	cp := *in
	if in.Usage != nil {
		u := *in.Usage
		cp.Usage = &u
	}
	return &cp
}

func mergeSubagentRunMeta(base, incoming *protocol.SubagentRunMeta) *protocol.SubagentRunMeta {
	if base == nil {
		return cloneSubagentRunMeta(incoming)
	}
	if incoming == nil {
		return cloneSubagentRunMeta(base)
	}
	out := cloneSubagentRunMeta(base)
	if s := strings.TrimSpace(incoming.ChildSessionID); s != "" {
		out.ChildSessionID = s
	}
	if s := strings.TrimSpace(incoming.Role); s != "" {
		out.Role = s
	}
	if incoming.Harness != "" {
		out.Harness = incoming.Harness
	}
	if s := strings.TrimSpace(incoming.Model); s != "" {
		out.Model = s
	}
	if s := strings.TrimSpace(incoming.ReasoningEffort); s != "" {
		out.ReasoningEffort = s
	}
	if incoming.Ephemeral {
		out.Ephemeral = true
	}
	if s := strings.TrimSpace(incoming.Prompt); s != "" {
		out.Prompt = incoming.Prompt
	}
	if s := strings.TrimSpace(incoming.FinalReply); s != "" {
		out.FinalReply = incoming.FinalReply
	}
	if incoming.DurationMs > 0 {
		out.DurationMs = incoming.DurationMs
	}
	if incoming.ActiveStreamMs > 0 {
		out.ActiveStreamMs = incoming.ActiveStreamMs
	}
	if incoming.TTFTMs > 0 {
		out.TTFTMs = incoming.TTFTMs
	}
	if incoming.TokensPerSec > 0 {
		out.TokensPerSec = incoming.TokensPerSec
	}
	if incoming.Usage != nil {
		u := *incoming.Usage
		out.Usage = &u
	}
	return out
}

func mergeWorkLogPayload(existing, incoming protocol.WorkLogPayload) protocol.WorkLogPayload {
	out := existing
	out.FilePaths = slices.Clone(existing.FilePaths)
	out.Subagent = cloneSubagentRunMeta(existing.Subagent)
	if strings.TrimSpace(incoming.EntryID) != "" {
		out.EntryID = incoming.EntryID
	}
	if strings.TrimSpace(incoming.TurnID) != "" {
		out.TurnID = incoming.TurnID
	}
	if incoming.Seq > 0 && (out.Seq == 0 || incoming.Seq < out.Seq) {
		out.Seq = incoming.Seq
	}
	if strings.TrimSpace(incoming.Kind) != "" {
		out.Kind = incoming.Kind
	}
	if t := strings.TrimSpace(incoming.Title); t != "" &&
		(strings.TrimSpace(out.Title) == "" || isGenericCollabName(out.Title) || !isGenericCollabName(t)) {
		out.Title = incoming.Title
	}
	if strings.TrimSpace(incoming.Summary) != "" {
		out.Summary = incoming.Summary
	} else if IsActivityStatusActive(existing.Status) &&
		incoming.Status != "" &&
		!IsActivityStatusActive(incoming.Status) &&
		reProgressLine.MatchString(strings.TrimSpace(existing.Summary)) {
		out.Summary = ""
	}
	if len(incoming.FilePaths) > 0 {
		_, mergedPaths := mergeLocationsAndPaths(nil, append(out.FilePaths, incoming.FilePaths...))
		out.FilePaths = mergedPaths
	}
	if incoming.Additions > out.Additions {
		out.Additions = incoming.Additions
	}
	if incoming.Deletions > out.Deletions {
		out.Deletions = incoming.Deletions
	}
	if strings.TrimSpace(incoming.Status) != "" {
		if strings.TrimSpace(out.Status) != "" {
			out.Status = mergeActivityStatus(out.Status, incoming.Status)
		} else {
			out.Status = incoming.Status
		}
	}
	out.Subagent = mergeSubagentRunMeta(out.Subagent, incoming.Subagent)
	return out
}

// finalizeCollabPostPass builds SubagentCollab records from raw (unpreviewed)
// tool inputs/outputs, assigns deterministic per-turn ordinals and tones,
// cleans generic subagent titles, and links send_message follow-ups onto their
// target colleague assignments.
func finalizeCollabPostPass(
	items []ActivityItem,
	rawTCByIdx map[int]ToolCallState,
	rawWLsByIdx map[int][]protocol.WorkLogPayload,
) {
	if len(items) == 0 {
		return
	}

	// Pass 1: build SubagentCollab for every eligible assignment or follow-up item.
	for i := range items {
		tc := rawTCByIdx[i]
		wls := rawWLsByIdx[i]
		var effectiveWL *protocol.WorkLogPayload
		if len(wls) == 1 {
			cp := wls[0]
			effectiveWL = &cp
		} else if len(wls) > 1 {
			merged := wls[0]
			for _, nextWL := range wls[1:] {
				merged = mergeWorkLogPayload(merged, nextWL)
			}
			effectiveWL = &merged
		}

		if items[i].Category != ActivityCategorySubagent &&
			!isFollowUpToolName(items[i].Name) &&
			!isFollowUpToolName(tc.Name) &&
			(effectiveWL == nil || effectiveWL.Subagent == nil) {
			continue
		}

		collab := BuildSubagentCollab(tc, effectiveWL, items[i].Status, items[i])
		if collab == nil {
			continue
		}
		if effectiveWL != nil && effectiveWL.Subagent != nil && effectiveWL.Subagent.DurationMs > 0 {
			items[i].DurationMs = effectiveWL.Subagent.DurationMs
		}

		// Fold distinct progress summaries from earlier WorkLog updates for this item.
		if len(wls) > 1 {
			var extra []CollabUpdate
			seen := make(map[string]bool, len(collab.Updates)+len(wls))
			for _, wl := range wls[:len(wls)-1] {
				note := strings.TrimSpace(wl.Summary)
				if note == "" || note == collab.Summary || note == collab.Brief || seen[note] {
					continue
				}
				if IsActivityStatusActive(wl.Status) || reProgressLine.MatchString(note) {
					seen[note] = true
					extra = append(extra, CollabUpdate{Text: note})
				}
			}
			for _, u := range collab.Updates {
				if !seen[u.Text] {
					seen[u.Text] = true
					extra = append(extra, u)
				}
			}
			if len(extra) > maxCollabUpdates {
				extra = extra[len(extra)-maxCollabUpdates:]
			}
			collab.Updates = extra
		}

		items[i].Collab = collab
	}

	// Pass 2: assign deterministic per-turn ordinals, ToneIndex, Monogram fallback, and clean Title.
	turnOrdinals := make(map[string]int)
	for i := range items {
		c := items[i].Collab
		if items[i].Category != ActivityCategorySubagent || c == nil || c.Kind != CollabKindAssignment {
			continue
		}
		turnKey := strings.TrimSpace(items[i].TurnID)
		turnOrdinals[turnKey]++
		ord := turnOrdinals[turnKey]
		c.Ordinal = ord
		c.ToneIndex = (ord - 1) % 4
		if c.Monogram == "" {
			c.Monogram = fmt.Sprintf("#%d", ord)
		}

		switch {
		case c.DisplayName != "" && c.NameSource != "description":
			items[i].Title = c.DisplayName
		case c.Summary != "":
			items[i].Title = c.Summary
		case isGenericCollabName(items[i].Title):
			items[i].Title = fmt.Sprintf("#%d", ord)
		}
	}

	// Pass 3: link send_message follow-ups to target colleague assignments.
	for i := range items {
		c := items[i].Collab
		if c == nil || c.Kind != CollabKindFollowUp {
			continue
		}
		recipient := strings.TrimSpace(c.Recipient)
		targetIdx := findCollabFollowUpTarget(items, i, recipient)
		if targetIdx >= 0 {
			c.LinkedItemID = items[targetIdx].ID
			text := strings.TrimSpace(c.Brief)
			if text == "" {
				text = strings.TrimSpace(c.Summary)
			}
			if text != "" {
				items[targetIdx].Collab.FollowUps = append(items[targetIdx].Collab.FollowUps, CollabFollowUp{
					ItemID: items[i].ID,
					Text:   text,
					At:     items[i].StartedAt,
				})
			}
			if c.Summary != "" && isGenericCollabName(items[i].Title) {
				items[i].Title = c.Summary
			}
		} else {
			items[i].Category = ActivityCategoryTool
			c.LinkedItemID = ""
			if c.Summary != "" && isGenericCollabName(items[i].Title) {
				items[i].Title = c.Summary
			}
		}
	}
}

func findCollabFollowUpTarget(items []ActivityItem, followUpIdx int, recipient string) int {
	if recipient == "" {
		return -1
	}
	turnID := strings.TrimSpace(items[followUpIdx].TurnID)

	matchByID := func(idx int) bool {
		cand := items[idx]
		if cand.Category != ActivityCategorySubagent || cand.Collab == nil || cand.Collab.Kind != CollabKindAssignment {
			return false
		}
		if cid := strings.TrimSpace(cand.Collab.ConversationID); cid != "" && strings.EqualFold(cid, recipient) {
			return true
		}
		if childID := strings.TrimSpace(cand.Collab.ChildSessionID); childID != "" && strings.EqualFold(childID, recipient) {
			return true
		}
		return false
	}
	matchByNameOrRole := func(idx int) bool {
		cand := items[idx]
		if cand.Category != ActivityCategorySubagent || cand.Collab == nil || cand.Collab.Kind != CollabKindAssignment {
			return false
		}
		if dn := strings.TrimSpace(cand.Collab.DisplayName); dn != "" && strings.EqualFold(dn, recipient) {
			return true
		}
		if role := strings.TrimSpace(cand.Collab.Role); role != "" && strings.EqualFold(role, recipient) {
			return true
		}
		return false
	}

	// 1. Prefer same TurnID (ConversationID/ChildSessionID first, then DisplayName/Role; nearest preceding first, then any in turn).
	for j := followUpIdx - 1; j >= 0; j-- {
		if strings.TrimSpace(items[j].TurnID) == turnID && matchByID(j) {
			return j
		}
	}
	for j := followUpIdx + 1; j < len(items); j++ {
		if strings.TrimSpace(items[j].TurnID) == turnID && matchByID(j) {
			return j
		}
	}
	for j := followUpIdx - 1; j >= 0; j-- {
		if strings.TrimSpace(items[j].TurnID) == turnID && matchByNameOrRole(j) {
			return j
		}
	}
	for j := followUpIdx + 1; j < len(items); j++ {
		if strings.TrimSpace(items[j].TurnID) == turnID && matchByNameOrRole(j) {
			return j
		}
	}

	// 2. Fallback: any assignment across turns (preceding first, then later WorkLog-only items whose Seq <= followUp.Seq).
	fuSeq := items[followUpIdx].Seq
	isPriorOrUnsequenced := func(j int) bool {
		return fuSeq == 0 || items[j].Seq == 0 || items[j].Seq <= fuSeq
	}
	for j := followUpIdx - 1; j >= 0; j-- {
		if matchByID(j) {
			return j
		}
	}
	for j := len(items) - 1; j > followUpIdx; j-- {
		if isPriorOrUnsequenced(j) && matchByID(j) {
			return j
		}
	}
	for j := followUpIdx - 1; j >= 0; j-- {
		if matchByNameOrRole(j) {
			return j
		}
	}
	for j := len(items) - 1; j > followUpIdx; j-- {
		if isPriorOrUnsequenced(j) && matchByNameOrRole(j) {
			return j
		}
	}
	return -1
}

func cloneSubagentTelemetry(in *SubagentTelemetry) *SubagentTelemetry {
	if in == nil {
		return nil
	}
	cp := *in
	return &cp
}

func mergeSubagentTelemetry(base, incoming *SubagentTelemetry) *SubagentTelemetry {
	if base == nil {
		return cloneSubagentTelemetry(incoming)
	}
	if incoming == nil {
		return cloneSubagentTelemetry(base)
	}
	out := cloneSubagentTelemetry(base)
	if incoming.CostUSD > 0 {
		out.CostUSD = incoming.CostUSD
	}
	if incoming.CostSource != "" {
		out.CostSource = incoming.CostSource
	}
	if incoming.TokensPerSec > 0 {
		out.TokensPerSec = incoming.TokensPerSec
	}
	if incoming.ThroughputTier != "" {
		out.ThroughputTier = incoming.ThroughputTier
	}
	if incoming.TotalTokens > 0 {
		out.TotalTokens = incoming.TotalTokens
	}
	if incoming.InputTokens > 0 {
		out.InputTokens = incoming.InputTokens
	}
	if incoming.OutputTokens > 0 {
		out.OutputTokens = incoming.OutputTokens
	}
	if incoming.ReasoningTokens > 0 {
		out.ReasoningTokens = incoming.ReasoningTokens
	}
	if incoming.CachedTokens > 0 {
		out.CachedTokens = incoming.CachedTokens
	}
	if incoming.CacheWriteTokens > 0 {
		out.CacheWriteTokens = incoming.CacheWriteTokens
	}
	if incoming.DurationMs > 0 {
		out.DurationMs = incoming.DurationMs
	}
	if incoming.ActiveStreamMs > 0 {
		out.ActiveStreamMs = incoming.ActiveStreamMs
	}
	if incoming.TTFTMs > 0 {
		out.TTFTMs = incoming.TTFTMs
	}
	return out
}

func cloneSubagentCollab(in *SubagentCollab) *SubagentCollab {
	if in == nil {
		return nil
	}
	cp := *in
	cp.BriefSections = slices.Clone(in.BriefSections)
	cp.SubTasks = slices.Clone(in.SubTasks)
	cp.Updates = slices.Clone(in.Updates)
	cp.FollowUps = slices.Clone(in.FollowUps)
	cp.Metrics = cloneSubagentTelemetry(in.Metrics)
	return &cp
}

func mergeSubagentCollab(base, incoming *SubagentCollab) *SubagentCollab {
	if base == nil {
		return cloneSubagentCollab(incoming)
	}
	if incoming == nil {
		return cloneSubagentCollab(base)
	}
	out := cloneSubagentCollab(base)
	if incoming.ChildSessionID != "" {
		out.ChildSessionID = incoming.ChildSessionID
	}
	if incoming.Role != "" {
		out.Role = incoming.Role
	}
	if incoming.Harness != "" {
		out.Harness = incoming.Harness
	}
	if out.DisplayName == "" && incoming.DisplayName != "" {
		out.DisplayName = incoming.DisplayName
		out.NameSource = incoming.NameSource
	}
	if out.Monogram == "" && incoming.Monogram != "" {
		out.Monogram = incoming.Monogram
	}
	if out.Summary == "" && incoming.Summary != "" {
		out.Summary = incoming.Summary
	}
	if out.Brief == "" && incoming.Brief != "" {
		out.Brief = incoming.Brief
		out.BriefSections = slices.Clone(incoming.BriefSections)
	}
	if incoming.BriefTruncated {
		out.BriefTruncated = true
	}
	if incoming.BriefOriginalBytes > out.BriefOriginalBytes {
		out.BriefOriginalBytes = incoming.BriefOriginalBytes
	}
	if len(out.SubTasks) == 0 && len(incoming.SubTasks) > 0 {
		out.SubTasks = slices.Clone(incoming.SubTasks)
	}
	if out.TypeCode == "" && incoming.TypeCode != "" {
		out.TypeCode = incoming.TypeCode
		out.TypeRaw = incoming.TypeRaw
	}
	if out.ModelCode == "" && incoming.ModelCode != "" {
		out.ModelCode = incoming.ModelCode
		out.ModelRaw = incoming.ModelRaw
	}
	if incoming.ModelDisplay != "" {
		out.ModelDisplay = incoming.ModelDisplay
	}
	if incoming.Effort != "" {
		out.Effort = incoming.Effort
	}
	if incoming.Ephemeral {
		out.Ephemeral = true
	}
	if out.WorkspaceCode == "" && incoming.WorkspaceCode != "" {
		out.WorkspaceCode = incoming.WorkspaceCode
	}
	if incoming.ConversationID != "" {
		out.ConversationID = incoming.ConversationID
	}
	if incoming.Handoff != "" {
		out.Handoff = incoming.Handoff
	}
	if len(incoming.Updates) > 0 {
		out.Updates = slices.Clone(incoming.Updates)
	}
	if len(incoming.FollowUps) > 0 {
		out.FollowUps = slices.Clone(incoming.FollowUps)
	}
	if incoming.Phase != "" {
		out.Phase = incoming.Phase
	}
	if out.Recipient == "" && incoming.Recipient != "" {
		out.Recipient = incoming.Recipient
	}
	if out.LinkedItemID == "" && incoming.LinkedItemID != "" {
		out.LinkedItemID = incoming.LinkedItemID
	}
	if incoming.Metrics != nil {
		out.Metrics = mergeSubagentTelemetry(out.Metrics, incoming.Metrics)
	}
	return out
}

// --- Parsing helpers ---

func parseCollabInputMap(raw json.RawMessage, fallbackInputText string) (map[string]any, map[string]any) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		fb := strings.TrimSpace(fallbackInputText)
		if strings.HasPrefix(fb, "{") {
			trimmed = []byte(fb)
		}
	}
	if len(trimmed) == 0 {
		return nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil || len(obj) == 0 {
		return nil, nil
	}
	ci := make(map[string]any, len(obj))
	for k, v := range obj {
		lk := strings.ToLower(k)
		if _, exists := ci[lk]; !exists {
			ci[lk] = v
		}
	}
	return obj, ci
}

func lookupCollabField(rawMap, ciMap map[string]any, keys ...string) (any, bool) {
	if len(rawMap) == 0 {
		return nil, false
	}
	for _, k := range keys {
		if v, ok := rawMap[k]; ok && v != nil {
			return v, true
		}
	}
	for _, k := range keys {
		if v, ok := ciMap[strings.ToLower(k)]; ok && v != nil {
			return v, true
		}
	}
	return nil, false
}

func getCollabString(rawMap, ciMap map[string]any, keys ...string) string {
	if len(rawMap) == 0 {
		return ""
	}
	for _, k := range keys {
		if v, ok := rawMap[k]; ok {
			if s, ok := v.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	for _, k := range keys {
		if v, ok := ciMap[strings.ToLower(k)]; ok {
			if s, ok := v.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func jsonNumberToInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return 0
}

func extractCollabSubTasks(rawMap, ciMap map[string]any) []CollabSubTask {
	rawTasks, ok := lookupCollabField(rawMap, ciMap, "tasks", "Tasks")
	if !ok {
		return nil
	}
	arr, ok := rawTasks.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]CollabSubTask, 0, len(arr))
	for _, elem := range arr {
		m, ok := elem.(map[string]any)
		if !ok || len(m) == 0 {
			continue
		}
		ci := make(map[string]any, len(m))
		for k, v := range m {
			lk := strings.ToLower(k)
			if _, exists := ci[lk]; !exists {
				ci[lk] = v
			}
		}
		st := CollabSubTask{
			Name:  strings.TrimSpace(getCollabString(m, ci, "name", "id", "title")),
			Agent: strings.TrimSpace(getCollabString(m, ci, "agent", "type", "subagent_type", "agent_type", "role")),
			Task:  strings.TrimSpace(getCollabString(m, ci, "task", "prompt", "description", "instructions")),
		}
		if st.Name != "" || st.Agent != "" || st.Task != "" {
			out = append(out, st)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func inferSubTasksRawType(subTasks []CollabSubTask) string {
	if len(subTasks) == 0 {
		return ""
	}
	if len(subTasks) == 1 {
		return subTasks[0].Agent
	}
	var commonCode string
	var commonRaw string
	for _, st := range subTasks {
		if strings.TrimSpace(st.Agent) == "" {
			continue
		}
		code, raw := mapCollabTypeCode(st.Agent)
		if commonCode == "" {
			commonCode = code
			commonRaw = st.Agent
			_ = raw
			continue
		}
		if code != commonCode {
			return "generalist"
		}
	}
	if commonRaw != "" {
		return commonRaw
	}
	return "generalist"
}

func mapCollabTypeCode(raw string) (code, rawOut string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	switch strings.ToLower(trimmed) {
	case "self", "default", "general", "generalist", "general-purpose", "general_purpose", "worker", "coding":
		return "generalist", ""
	case "research", "researcher", "explore", "explorer", "scout":
		return "research", ""
	case "image", "image-generator", "image_generator", "imagegen":
		return "image", ""
	case "review", "reviewer", "code-reviewer", "code_reviewer", "audit", "auditor":
		return "reviewer", ""
	default:
		return "custom", trimmed
	}
}

func mapCollabModelCode(raw string) (code, rawOut string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	switch strings.ToLower(trimmed) {
	case "inherit", "same", "default":
		return "same", ""
	case "pro":
		return "pro", ""
	case "flash":
		return "flash", ""
	case "flash_lite", "flash-lite", "flashlite":
		return "flash_lite", ""
	default:
		return "custom", trimmed
	}
}

func mapCollabWorkspaceCode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "inherit", "shared", "none":
		return "shared"
	case "branch":
		return "branch"
	case "share", "copy", "worktree":
		return "copy"
	default:
		return ""
	}
}

func cleanCollabDisplayName(s string) string {
	norm := strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	firstLine := ""
	for _, line := range strings.Split(norm, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			firstLine = t
			break
		}
	}
	out := cleanSingleLine(firstLine, 0)
	out = strings.TrimSpace(strings.TrimRight(out, ".。"))
	return truncateCollabRunes(out, maxCollabDisplayNameRunes)
}

func deriveCollabMonogram(displayName, nameSource, typeCode string) string {
	if displayName != "" && nameSource != "description" {
		if hasHanRune(displayName) {
			trimmed := strings.TrimSpace(displayName)
			for _, prefix := range []string{"子代理", "负责", "子"} {
				if strings.HasPrefix(trimmed, prefix) {
					rest := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
					if hasHanRune(rest) {
						trimmed = rest
						break
					}
				}
			}
			for _, r := range trimmed {
				if unicode.Is(unicode.Han, r) {
					return string(r)
				}
			}
		}

		tokens := splitAlphaNumTokens(displayName)
		filtered := make([]string, 0, len(tokens))
		for _, tok := range tokens {
			if !collabMonogramStops[strings.ToLower(tok)] {
				filtered = append(filtered, tok)
			}
		}
		if len(filtered) == 0 {
			filtered = tokens
		}
		if len(filtered) >= 2 {
			r1, _ := utf8.DecodeRuneInString(filtered[0])
			r2, _ := utf8.DecodeRuneInString(filtered[1])
			return strings.ToUpper(string([]rune{r1, r2}))
		}
		if len(filtered) == 1 {
			w := filtered[0]
			if utf8.RuneCountInString(w) == 2 && isAllUpperASCII(w) {
				return w
			}
			r1, _ := utf8.DecodeRuneInString(w)
			return strings.ToUpper(string(r1))
		}
	}

	switch typeCode {
	case "research":
		return "R"
	case "image":
		return "I"
	case "reviewer":
		return "C"
	case "generalist":
		return "G"
	default:
		return ""
	}
}

func hasHanRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func splitAlphaNumTokens(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func isAllUpperASCII(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return s != ""
}

func synthesizeSubTasksBrief(ctxText string, subTasks []CollabSubTask) string {
	var sb strings.Builder
	if ctx := strings.TrimSpace(ctxText); ctx != "" {
		sb.WriteString("## Context\n")
		sb.WriteString(ctx)
		sb.WriteString("\n\n")
	}
	if len(subTasks) == 1 && subTasks[0].Task != "" {
		if sb.Len() > 0 {
			sb.WriteString("## Task\n")
		}
		sb.WriteString(subTasks[0].Task)
		return sb.String()
	}
	sb.WriteString("## Task\n")
	for i, st := range subTasks {
		if i > 0 {
			sb.WriteByte('\n')
		}
		switch {
		case st.Name != "" && st.Task != "":
			sb.WriteString("- **")
			sb.WriteString(st.Name)
			sb.WriteString("**: ")
			sb.WriteString(st.Task)
		case st.Name != "":
			sb.WriteString("- ")
			sb.WriteString(st.Name)
		default:
			sb.WriteString("- ")
			sb.WriteString(st.Task)
		}
	}
	return sb.String()
}

func normalizeCollabBriefText(s string) string {
	if s == "" {
		return ""
	}
	norm := strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.TrimSpace(norm)
}

func parseBriefSections(brief string) []CollabBriefSection {
	trimmed := strings.TrimSpace(brief)
	if trimmed == "" {
		return nil
	}

	type rawSec struct {
		heading string
		lines   []string
	}
	lines := strings.Split(trimmed, "\n")
	var rawSecs []rawSec
	cur := rawSec{}
	inFence := false

	flush := func() {
		body := strings.TrimSpace(strings.Join(cur.lines, "\n"))
		if body != "" {
			rawSecs = append(rawSecs, rawSec{
				heading: cur.heading,
				lines:   []string{body},
			})
		}
		cur = rawSec{}
	}

	for _, line := range lines {
		trimLine := strings.TrimSpace(line)
		if strings.HasPrefix(trimLine, "```") || strings.HasPrefix(trimLine, "~~~") {
			inFence = !inFence
			cur.lines = append(cur.lines, line)
			continue
		}
		if !inFence {
			if heading, inlineBody, matched := matchBriefSectionHeader(trimLine); matched {
				flush()
				cur.heading = heading
				if inlineBody != "" {
					cur.lines = append(cur.lines, inlineBody)
				}
				continue
			}
		}
		cur.lines = append(cur.lines, line)
	}
	flush()

	if len(rawSecs) == 0 {
		return []CollabBriefSection{{Kind: "task", Body: trimmed}}
	}

	out := make([]CollabBriefSection, 0, len(rawSecs))
	for idx, rs := range rawSecs {
		out = append(out, CollabBriefSection{
			Kind:    classifyBriefSectionKind(rs.heading, idx == 0),
			Heading: rs.heading,
			Body:    rs.lines[0],
		})
	}
	return out
}

func matchBriefSectionHeader(trimLine string) (heading, inlineBody string, ok bool) {
	if trimLine == "" {
		return "", "", false
	}
	if m := reMarkdownHeading.FindStringSubmatch(trimLine); m != nil {
		h := strings.TrimSpace(strings.TrimRight(m[1], ":："))
		if h != "" {
			return h, "", true
		}
	}
	if m := reKnownLabelOnly.FindStringSubmatch(trimLine); m != nil {
		return strings.TrimSpace(m[1]), "", true
	}
	if m := reAllCapsLabelOnly.FindStringSubmatch(trimLine); m != nil && countUpperASCII(m[1]) >= 2 {
		return strings.TrimSpace(m[1]), "", true
	}
	if m := reKnownLabelLine.FindStringSubmatch(trimLine); m != nil {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), true
	}
	if m := reAllCapsLabelLine.FindStringSubmatch(trimLine); m != nil && countUpperASCII(m[1]) >= 4 && strings.Contains(strings.TrimSpace(m[1]), " ") {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), true
	}
	return "", "", false
}

func countUpperASCII(s string) int {
	n := 0
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			n++
		}
	}
	return n
}

func classifyBriefSectionKind(heading string, isFirst bool) string {
	h := strings.ToLower(strings.TrimSpace(heading))
	if h == "" {
		if isFirst {
			return "task"
		}
		return "other"
	}

	rulesTokens := []string{
		"safety", "rule", "constraint", "guideline", "warning", "important",
		"do not", "forbidden", "must not", "never ", "boundary", "red line",
		"约束", "规则", "约定", "注意事项", "红线", "禁止", "严禁",
	}
	for _, tok := range rulesTokens {
		if strings.Contains(h, tok) {
			return "rules"
		}
	}

	deliverableTokens := []string{
		"return", "deliver", "output", "report", "acceptance", "verif",
		"返回", "交付", "验收", "产出", "汇报",
	}
	for _, tok := range deliverableTokens {
		if strings.Contains(h, tok) {
			return "deliverable"
		}
	}

	contextTokens := []string{
		"background", "context", "ground truth", "current", "existing", "architecture",
		"现状", "背景", "上下文",
	}
	for _, tok := range contextTokens {
		if strings.Contains(h, tok) {
			return "context"
		}
	}

	taskTokens := []string{
		"task", "goal", "objective", "scope", "mission", "assignment", "requirement",
		"任务", "目标", "范围", "需求", "分工",
	}
	for _, tok := range taskTokens {
		if strings.Contains(h, tok) {
			return "task"
		}
	}

	if isFirst {
		return "task"
	}
	return "other"
}

func extractFollowUpSummary(brief string) string {
	for _, line := range strings.Split(brief, "\n") {
		if clean := cleanSingleLine(line, maxCollabSummaryRunes); clean != "" {
			return clean
		}
	}
	return ""
}

func extractAssignmentSummary(
	descVal string,
	titleVal string,
	displayName string,
	subTasks []CollabSubTask,
	wl *protocol.WorkLogPayload,
	brief string,
	sections []CollabBriefSection,
) string {
	if descVal != "" && !isGenericCollabName(descVal) {
		return cleanSingleLine(descVal, maxCollabSummaryRunes)
	}
	if len(subTasks) > 1 {
		labels := make([]string, 0, len(subTasks))
		for _, st := range subTasks {
			if st.Name != "" {
				labels = append(labels, st.Name)
			} else if st.Task != "" {
				labels = append(labels, firstSubstantiveSentence(st.Task))
			}
		}
		if len(labels) == 2 {
			return cleanSingleLine(labels[0]+", "+labels[1], maxCollabSummaryRunes)
		}
		if len(labels) > 2 {
			return cleanSingleLine(fmt.Sprintf("%s, %s +%d", labels[0], labels[1], len(labels)-2), maxCollabSummaryRunes)
		}
	}
	if wl != nil && strings.TrimSpace(wl.Summary) != "" && !isGenericCollabName(wl.Summary) {
		return cleanSingleLine(wl.Summary, maxCollabSummaryRunes)
	}
	if titleVal != "" && !isGenericCollabName(titleVal) && !strings.EqualFold(cleanCollabDisplayName(titleVal), displayName) {
		return cleanSingleLine(titleVal, maxCollabSummaryRunes)
	}

	// Prefer first substantive line under an explicit Task/Goal/Objective heading.
	for _, sec := range sections {
		if sec.Heading != "" && reTaskHeadingMatch.MatchString(strings.TrimSpace(sec.Heading)) {
			if s := firstSubstantiveSentence(sec.Body); s != "" {
				return cleanSingleLine(s, maxCollabSummaryRunes)
			}
		}
	}

	// Next prefer the first non-rules section.
	for _, sec := range sections {
		if sec.Kind == "rules" {
			continue
		}
		if s := firstSubstantiveSentence(sec.Body); s != "" {
			return cleanSingleLine(s, maxCollabSummaryRunes)
		}
	}

	if brief != "" {
		if s := firstSubstantiveSentence(brief); s != "" {
			return cleanSingleLine(s, maxCollabSummaryRunes)
		}
	}
	return ""
}

func firstSubstantiveSentence(text string) string {
	paras := extractSubstantiveParagraphs(text)
	if len(paras) == 0 {
		return ""
	}
	for i, para := range paras {
		candidate := strings.TrimSpace(reGreetingPrefix.ReplaceAllString(para, ""))
		if candidate == "" {
			continue
		}
		if reRoleBoilerplate.MatchString(candidate) {
			_, rest := splitFirstSentence(candidate)
			rest = strings.TrimSpace(rest)
			if rest != "" {
				sent, _ := splitFirstSentence(rest)
				return strings.TrimSpace(sent)
			}
			// Drop leading role statement ONLY when another substantive paragraph follows.
			if i+1 < len(paras) {
				continue
			}
		}
		sent, _ := splitFirstSentence(candidate)
		if sent != "" {
			return strings.TrimSpace(sent)
		}
	}
	sent, _ := splitFirstSentence(paras[0])
	return strings.TrimSpace(sent)
}

func extractSubstantiveParagraphs(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var paras []string
	var cur []string
	inFence := false

	flush := func() {
		if len(cur) == 0 {
			return
		}
		joined := cleanSingleLine(strings.Join(cur, " "), 0)
		cur = cur[:0]
		if joined == "" || reGreetingOnly.MatchString(joined) {
			return
		}
		paras = append(paras, joined)
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
			flush()
			continue
		}
		if inFence {
			continue
		}
		if line == "" || line == "---" || line == "***" || line == "___" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "#") {
			flush()
			continue
		}
		if reGreetingOnly.MatchString(line) {
			flush()
			continue
		}
		// Strip leading list bullet so bulleted task items read cleanly as prose.
		if after, ok := cutListBulletPrefix(line); ok {
			flush()
			line = strings.TrimSpace(after)
			if strings.HasPrefix(line, "**") {
				line = strings.ReplaceAll(line, "**", "")
			}
			if line != "" {
				paras = append(paras, cleanSingleLine(line, 0))
			}
			continue
		}
		cur = append(cur, line)
	}
	flush()
	return paras
}

// splitFirstSentence splits text into (firstSentence, remainder), being careful
// not to break on dotted filenames (bounds.go) or version numbers (v1.2).
func splitFirstSentence(s string) (string, string) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", ""
	}
	runes := []rune(trimmed)
	inBacktick := false
	for i, r := range runes {
		if r == '`' {
			inBacktick = !inBacktick
			continue
		}
		if inBacktick {
			continue
		}
		switch r {
		case '。', '！', '？':
			return strings.TrimSpace(string(runes[:i+1])), strings.TrimSpace(string(runes[i+1:]))
		case '.', '!', '?':
			if i == len(runes)-1 {
				return strings.TrimSpace(string(runes[:i+1])), ""
			}
			next := runes[i+1]
			if unicode.IsSpace(next) {
				// Avoid splitting on numbered list prefix like "1. "
				if r == '.' && i > 0 && i <= 2 && unicode.IsDigit(runes[i-1]) {
					continue
				}
				return strings.TrimSpace(string(runes[:i+1])), strings.TrimSpace(string(runes[i+1:]))
			}
		}
	}
	return trimmed, ""
}

func extractCollabOutputState(
	rawOut string,
	wl *protocol.WorkLogPayload,
	updatedAt time.Time,
) (conversationID string, updates []CollabUpdate, handoff string, matchedCreated bool) {
	work := strings.ReplaceAll(strings.ReplaceAll(rawOut, "\r\n", "\n"), "\r", "\n")

	// 1. Strip "Created the following subagent: { ... }" wrapper and capture conversationId.
	// Use an ASCII case-insensitive scan directly against work's byte indices so Unicode
	// case-folding expansions (e.g. U+0130 'İ') can never produce out-of-bounds slices.
	const marker = "created the following subagent:"
	if idx := indexFoldASCII(work, marker); idx >= 0 {
		matchedCreated = true
		afterMarker := idx + len(marker)
		braceOffset := strings.IndexByte(work[afterMarker:], '{')
		if braceOffset >= 0 {
			objStart := afterMarker + braceOffset
			if objEnd := findBalancedJSONObjectEnd(work, objStart); objEnd > objStart {
				jsonChunk := work[objStart:objEnd]
				var meta map[string]any
				if json.Unmarshal([]byte(jsonChunk), &meta) == nil {
					ci := make(map[string]any, len(meta))
					for k, v := range meta {
						ci[strings.ToLower(k)] = v
					}
					if cid := getCollabString(meta, ci, "conversationId", "conversation_id", "agent_id", "id"); cid != "" {
						conversationID = cid
					}
				}
				work = work[:idx] + work[objEnd:]
			} else {
				// Fallback: drop through end of line.
				if nl := strings.IndexByte(work[idx:], '\n'); nl >= 0 {
					work = work[:idx] + work[idx+nl+1:]
				} else {
					work = work[:idx]
				}
			}
		} else {
			if nl := strings.IndexByte(work[idx:], '\n'); nl >= 0 {
				work = work[:idx] + work[idx+nl+1:]
			} else {
				work = work[:idx]
			}
		}
	}

	// 2. Fallback conversationId scan if not extracted from wrapper above.
	if conversationID == "" {
		if m := reConversationIDKV.FindStringSubmatch(rawOut); len(m) >= 2 {
			conversationID = strings.TrimSpace(m[1])
		}
	}

	// 3. Separate progress update lines and async dispatch boilerplate from handoff body.
	var handoffLines []string
	seenUpdates := make(map[string]bool)
	for _, rawLine := range strings.Split(work, "\n") {
		trimLine := strings.TrimSpace(rawLine)
		if trimLine == "" {
			if len(handoffLines) > 0 {
				handoffLines = append(handoffLines, "")
			}
			continue
		}
		if reAsyncNoticeLine.MatchString(trimLine) {
			continue
		}
		if reProgressLine.MatchString(trimLine) {
			if !seenUpdates[trimLine] {
				seenUpdates[trimLine] = true
				updates = append(updates, CollabUpdate{Text: trimLine, At: updatedAt})
			}
			continue
		}
		handoffLines = append(handoffLines, rawLine)
	}

	if wl != nil && IsActivityStatusActive(wl.Status) {
		if note := strings.TrimSpace(wl.Summary); note != "" && reProgressLine.MatchString(note) && !seenUpdates[note] {
			seenUpdates[note] = true
			updates = append(updates, CollabUpdate{Text: note, At: updatedAt})
		}
	}
	if len(updates) > maxCollabUpdates {
		updates = updates[len(updates)-maxCollabUpdates:]
	}

	// 4. Unwrap single-level JSON result envelope in remaining handoff text.
	handoff = strings.TrimSpace(strings.Join(handoffLines, "\n"))
	if strings.HasPrefix(handoff, "{") && strings.HasSuffix(handoff, "}") {
		var env map[string]any
		if json.Unmarshal([]byte(handoff), &env) == nil && len(env) > 0 {
			ci := make(map[string]any, len(env))
			for k, v := range env {
				ci[strings.ToLower(k)] = v
			}
			if conversationID == "" {
				conversationID = getCollabString(env, ci, "conversationId", "conversation_id")
			}
			if unwrapped := getCollabString(env, ci, "result", "output", "handoff", "response", "summary", "text"); unwrapped != "" {
				handoff = strings.TrimSpace(unwrapped)
			} else if isCollabMetaOnlyMap(env) {
				handoff = ""
			}
		}
	}

	if handoff != "" {
		handoff = FormatOutputPreview(handoff, maxCollabHandoffRunes)
	}
	return conversationID, updates, handoff, matchedCreated
}

func findBalancedJSONObjectEnd(s string, start int) int {
	depth := 0
	inStr := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func isCollabMetaOnlyMap(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	for k := range m {
		if !collabMetaOnlyKeys[strings.ToLower(k)] {
			return false
		}
	}
	return true
}

func resolveCollabPhase(
	kind CollabKind,
	normalizedStatus string,
	tcName string,
	itemName string,
	handoff string,
	conversationID string,
	matchedCreated bool,
) string {
	switch normalizedStatus {
	case "pending":
		return "pending"
	case "failed":
		return "failed"
	case "running":
		return "working"
	case "done":
		baseName := normalizeToolBaseName(tcName)
		if baseName == "" {
			baseName = normalizeToolBaseName(itemName)
		}
		baseName = strings.TrimSpace(strings.TrimPrefix(baseName, "run "))
		if kind == CollabKindAssignment && handoff == "" &&
			(baseName == "invoke_subagent" || matchedCreated || conversationID != "") {
			return "dispatched"
		}
		return "reported"
	default:
		return "working"
	}
}

func trimBriefSectionsToMaxRunes(sections []CollabBriefSection, maxTotalRunes int) bool {
	if len(sections) == 0 || maxTotalRunes <= 0 {
		return false
	}
	origLens := make([]int, len(sections))
	totalRunes := 0
	for i, sec := range sections {
		n := utf8.RuneCountInString(sec.Body)
		origLens[i] = n
		totalRunes += n
	}
	if totalRunes <= maxTotalRunes {
		return false
	}

	alloc := make([]int, len(sections))
	fixed := make([]bool, len(sections))
	remBudget := maxTotalRunes
	remCount := len(sections)

	// Keep sections that already fit within an equal share untouched so huge
	// context blocks absorb truncation without mangling short task/rules sections.
	for remCount > 0 {
		fair := remBudget / remCount
		progressed := false
		for i, l := range origLens {
			if fixed[i] {
				continue
			}
			if l <= fair {
				alloc[i] = l
				fixed[i] = true
				remBudget -= l
				remCount--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}

	if remCount > 0 {
		remOrig := 0
		for i, l := range origLens {
			if !fixed[i] {
				remOrig += l
			}
		}
		used := 0
		for i, l := range origLens {
			if fixed[i] {
				continue
			}
			share := (l * remBudget) / max(1, remOrig)
			if share == 0 && l > 0 && remBudget > 0 {
				share = 1
			}
			if share > l {
				share = l
			}
			alloc[i] = share
			used += share
		}
		for used < remBudget {
			bestIdx := -1
			bestGap := 0
			for i, l := range origLens {
				if fixed[i] {
					continue
				}
				if gap := l - alloc[i]; gap > bestGap {
					bestGap = gap
					bestIdx = i
				}
			}
			if bestIdx < 0 {
				break
			}
			alloc[bestIdx]++
			used++
		}
		for used > remBudget {
			bestIdx := -1
			bestAlloc := 0
			for i := range alloc {
				if fixed[i] {
					continue
				}
				if alloc[i] > bestAlloc {
					bestAlloc = alloc[i]
					bestIdx = i
				}
			}
			if bestIdx < 0 || bestAlloc == 0 {
				break
			}
			alloc[bestIdx]--
			used--
		}
	}

	trimmed := false
	for i := range sections {
		if origLens[i] > alloc[i] {
			sections[i].Body = truncateCollabRunes(sections[i].Body, alloc[i])
			trimmed = true
		}
	}
	return trimmed
}

func truncateCollabRunes(s string, maxRunes int) string {
	return truncateMarkdownSafeRunes(s, maxRunes)
}

func firstNonZeroTime(a, b time.Time) time.Time {
	if !a.IsZero() {
		return a
	}
	return b
}

func cutListBulletPrefix(line string) (string, bool) {
	for _, prefix := range []string{"- ", "* ", "• "} {
		if after, ok := strings.CutPrefix(line, prefix); ok {
			return after, true
		}
	}
	return line, false
}

// indexFoldASCII finds the first byte index of lowerASCII (which must contain
// only lowercase ASCII bytes) inside s using ASCII case folding. Because it
// operates directly on s's byte indices without strings.ToLower(), Unicode
// case-folding expansions (such as U+0130 'İ') cannot shift offsets out of bounds.
func indexFoldASCII(s, lowerASCII string) int {
	n := len(lowerASCII)
	if n == 0 {
		return 0
	}
	if n > len(s) {
		return -1
	}
	first := lowerASCII[0]
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			b := s[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != lowerASCII[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}
