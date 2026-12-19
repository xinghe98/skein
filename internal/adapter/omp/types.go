package omp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

// --- Inbound Commands (skeind -> omp stdin) ---

type negotiateProtocolCmd struct {
	ID              string `json:"id"`
	Type            string `json:"type"`
	ProtocolVersion int    `json:"protocolVersion"`
}

type setEventFilterCmd struct {
	ID             string   `json:"id"`
	Type           string   `json:"type"`
	Events         []string `json:"events"` // intentionally omits omitempty so nil encodes as null
	MessageUpdates string   `json:"messageUpdates"`
}

type simpleCmd struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type ompImage struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

type promptCmd struct {
	ID      string     `json:"id"`
	Type    string     `json:"type"`
	Message string     `json:"message"`
	Images  []ompImage `json:"images,omitempty"`
}

type steerCmd struct {
	ID      string     `json:"id"`
	Type    string     `json:"type"`
	Message string     `json:"message"`
	Images  []ompImage `json:"images,omitempty"`
}

type setModelCmd struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Provider string `json:"provider"`
	ModelID  string `json:"modelId"`
}

type setThinkingLevelCmd struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Level string `json:"level"`
}

type extensionUIResponseFrame struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	Value     *string `json:"value,omitempty"`
	Confirmed *bool   `json:"confirmed,omitempty"`
	Cancelled *bool   `json:"cancelled,omitempty"`
}

// --- Outbound Frames (omp stdout -> skeind) ---

type readyFrame struct {
	Type                           string `json:"type"`
	ProtocolVersion                int    `json:"protocolVersion"`
	SupportedProtocolVersions      []int  `json:"supportedProtocolVersions"`
	MaxFrameBytes                  int    `json:"maxFrameBytes"`
	MaxReassembledFrameBytes       int    `json:"maxReassembledFrameBytes"`
	SupportsBashExcludeFromContext bool   `json:"supportsBashExcludeFromContext"`
}

func (r readyFrame) supportsProtocolV2() bool {
	for _, v := range r.SupportedProtocolVersions {
		if v == 2 {
			return true
		}
	}
	return false
}

type ompFlexibleError struct {
	Message   string `json:"message"`
	Category  string `json:"category,omitempty"`
	Transient bool   `json:"transient,omitempty"`
}

func (e *ompFlexibleError) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*e = ompFlexibleError{}
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*e = ompFlexibleError{Message: s}
		return nil
	}
	type alias ompFlexibleError
	var obj alias
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		*e = ompFlexibleError{Message: string(trimmed)}
		return nil
	}
	*e = ompFlexibleError(obj)
	return nil
}

type rpcResponseFrame struct {
	ID      string            `json:"id"`
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Success bool              `json:"success"`
	Data    json.RawMessage   `json:"data,omitempty"`
	Error   *ompFlexibleError `json:"error,omitempty"`
}

type ompModelRef struct {
	Provider string
	ID       string
}

func (m *ompModelRef) CanonicalID() string {
	if m == nil {
		return ""
	}
	if m.Provider != "" && m.ID != "" {
		if strings.HasPrefix(m.ID, m.Provider+"/") {
			return m.ID
		}
		return m.Provider + "/" + m.ID
	}
	return m.ID
}

func (m *ompModelRef) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*m = ompModelRef{}
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		if prov, id, ok := strings.Cut(s, "/"); ok {
			*m = ompModelRef{Provider: prov, ID: id}
		} else {
			*m = ompModelRef{ID: s}
		}
		return nil
	}
	var obj struct {
		Provider string `json:"provider"`
		ID       string `json:"id"`
		ModelID  string `json:"modelId"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	id := obj.ID
	if id == "" {
		id = obj.ModelID
	}
	*m = ompModelRef{Provider: obj.Provider, ID: id}
	return nil
}

type todoTask struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Title   string `json:"title"`
	Status  string `json:"status"`
}

type todoPhase struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Tasks []todoTask `json:"tasks"`
}

type getStateData struct {
	SessionID      string       `json:"sessionId"`
	SessionFile    string       `json:"sessionFile"`
	Model          *ompModelRef `json:"model"`
	ThinkingLevel  string       `json:"thinkingLevel"`
	ThinkingLevels []string     `json:"thinkingLevels"`
	TodoPhases     []todoPhase  `json:"todoPhases"`
}

type ompThinkingSpec struct {
	Mode         string   `json:"mode,omitempty"`
	Efforts      []string `json:"efforts,omitempty"`
	DefaultLevel string   `json:"defaultLevel,omitempty"`
}

type ompAvailableModelEntry struct {
	Provider          string           `json:"provider"`
	ID                string           `json:"id"`
	Name              string           `json:"name,omitempty"`
	ContextWindow     int64            `json:"contextWindow,omitempty"`
	ContextWindowAlt  int64            `json:"context_window,omitempty"`
	Reasoning         *bool            `json:"reasoning,omitempty"`
	Thinking          *ompThinkingSpec `json:"thinking,omitempty"`
	ThinkingLevels    []string         `json:"thinkingLevels,omitempty"`
	Hidden            bool             `json:"hidden,omitempty"`
	Deprecated        bool             `json:"deprecated,omitempty"`
}

type ompAvailableModelsData struct {
	Models []ompAvailableModelEntry `json:"models"`
}

func parseOMPAvailableModels(raw json.RawMessage, state getStateData) []protocol.ModelInfo {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	var entries []ompAvailableModelEntry
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil
		}
	} else {
		var data ompAvailableModelsData
		if err := json.Unmarshal(trimmed, &data); err != nil {
			return nil
		}
		entries = data.Models
	}
	if len(entries) == 0 {
		return nil
	}

	defaultModelID := ""
	if state.Model != nil {
		defaultModelID = strings.TrimSpace(state.Model.CanonicalID())
	}

	seen := make(map[string]struct{}, len(entries))
	out := make([]protocol.ModelInfo, 0, len(entries))
	defaultIdx := -1

	for _, entry := range entries {
		if entry.Hidden || entry.Deprecated {
			continue
		}
		prov := strings.TrimSpace(entry.Provider)
		rawID := strings.TrimSpace(entry.ID)
		if rawID == "" {
			continue
		}

		canonicalID := rawID
		if prov != "" && !strings.HasPrefix(rawID, prov+"/") {
			canonicalID = prov + "/" + rawID
		}
		if _, dup := seen[canonicalID]; dup {
			continue
		}
		seen[canonicalID] = struct{}{}

		displayName := strings.TrimSpace(entry.Name)
		if displayName == "" {
			displayName = rawID
		}

		providerName := adapter.NormalizeProviderName(prov)
		if providerName == "" {
			providerName = adapter.InferProviderFromModelID(canonicalID, displayName)
		}

		var rawEfforts []string
		switch {
		case entry.Thinking != nil && len(entry.Thinking.Efforts) > 0:
			rawEfforts = entry.Thinking.Efforts
		case len(entry.ThinkingLevels) > 0:
			rawEfforts = entry.ThinkingLevels
		case entry.Reasoning == nil || *entry.Reasoning:
			rawEfforts = state.ThinkingLevels
		}
		efforts := adapter.SortEffortLevels(rawEfforts)

		isDefault := false
		if defaultModelID != "" && defaultIdx < 0 && strings.EqualFold(canonicalID, defaultModelID) {
			isDefault = true
			defaultIdx = len(out)
		}

		defaultEffort := ""
		if entry.Thinking != nil && strings.TrimSpace(entry.Thinking.DefaultLevel) != "" {
			defaultEffort = adapter.NormalizeEffortLevel(entry.Thinking.DefaultLevel)
		} else if isDefault {
			defaultEffort = adapter.NormalizeEffortLevel(state.ThinkingLevel)
		}

		ctxWin := entry.ContextWindow
		if ctxWin <= 0 {
			ctxWin = entry.ContextWindowAlt
		}
		out = append(out, protocol.ModelInfo{
			ID:              canonicalID,
			DisplayName:     displayName,
			Provider:        providerName,
			ReasoningEffort: defaultEffort,
			Efforts:         efforts,
			Default:         isDefault,
			ContextWindow:   ctxWin,
		})
	}

	if defaultIdx > 0 {
		def := out[defaultIdx]
		copy(out[1:defaultIdx+1], out[0:defaultIdx])
		out[0] = def
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type messageUpdateFrame struct {
	Type                  string                `json:"type"`
	MessageID             string                `json:"messageId"`
	AssistantMessageEvent assistantMessageEvent `json:"assistantMessageEvent"`
}

type assistantMessageEvent struct {
	Type         string `json:"type"`
	ContentIndex int    `json:"contentIndex"`
	Delta        string `json:"delta"`
	Content      string `json:"content,omitempty"`
}

type ompContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ompUsageCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

type ompUsage struct {
	Input            int64         `json:"input"`
	InputTokens      int64         `json:"inputTokens"`
	Output           int64         `json:"output"`
	OutputTokens     int64         `json:"outputTokens"`
	CacheRead        int64         `json:"cacheRead"`
	CachedTokens     int64         `json:"cachedTokens"`
	CacheWrite       int64         `json:"cacheWrite"`
	CacheWriteTokens int64         `json:"cacheWriteTokens"`
	Reasoning        int64         `json:"reasoning"`
	ReasoningTokens  int64         `json:"reasoningTokens"`
	ThinkingTokens   int64         `json:"thinkingTokens"`
	Cost             *ompUsageCost `json:"cost,omitempty"`
}

func (u ompUsage) toTokenUsage() (protocol.TokenUsage, bool) {
	inTok := max(int64(0), max(u.Input, u.InputTokens))
	outTok := max(int64(0), max(u.Output, u.OutputTokens))
	cacheTok := max(int64(0), max(u.CacheRead, u.CachedTokens))
	cacheWriteTok := max(int64(0), max(u.CacheWrite, u.CacheWriteTokens))
	reasonTok := max(int64(0), max(u.Reasoning, max(u.ReasoningTokens, u.ThinkingTokens)))
	var costUSD float64
	var costSource string
	if u.Cost != nil && u.Cost.Total > 0 {
		costUSD = u.Cost.Total
		costSource = protocol.UsageCostSourceReported
	}
	present := inTok > 0 || outTok > 0 || cacheTok > 0 || cacheWriteTok > 0 || reasonTok > 0 || costUSD > 0
	return protocol.TokenUsage{
		InputTokens:      inTok,
		OutputTokens:     outTok,
		ReasoningTokens:  reasonTok,
		CachedTokens:     cacheTok,
		CacheWriteTokens: cacheWriteTok,
		CostUSD:          costUSD,
		CostSource:       costSource,
	}, present
}

type ompMessage struct {
	Role          string           `json:"role"`
	Provider      string           `json:"provider,omitempty"`
	Model         string           `json:"model,omitempty"`
	UpstreamModel string           `json:"upstreamModel,omitempty"`
	StopReason    string           `json:"stopReason"`
	ErrorMessage  string           `json:"errorMessage,omitempty"`
	Content       []ompContentItem `json:"content"`
	Text          string           `json:"text"`
	Usage         *ompUsage        `json:"usage"`
}

func (m ompMessage) canonicalModel() string {
	model := strings.TrimSpace(m.Model)
	if model == "" {
		model = strings.TrimSpace(m.UpstreamModel)
	}
	if model == "" {
		return ""
	}
	prov := strings.TrimSpace(m.Provider)
	if prov != "" && !strings.HasPrefix(model, prov+"/") {
		return prov + "/" + model
	}
	return model
}

type messageEndFrame struct {
	Type      string     `json:"type"`
	MessageID string     `json:"messageId"`
	Message   ompMessage `json:"message"`
}

type toolExecutionStartFrame struct {
	Type       string          `json:"type"`
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args"`
	Intent     string          `json:"intent"`
}

type ompToolResult struct {
	Content []ompContentItem `json:"content"`
	Details json.RawMessage  `json:"details"`
}

func (r ompToolResult) extractText() string {
	var sb strings.Builder
	for _, item := range r.Content {
		if item.Type == "" || item.Type == "text" {
			sb.WriteString(item.Text)
		}
	}
	return sb.String()
}

type toolExecutionUpdateFrame struct {
	Type          string          `json:"type"`
	ToolCallID    string          `json:"toolCallId"`
	ToolName      string          `json:"toolName"`
	Args          json.RawMessage `json:"args"`
	PartialResult ompToolResult   `json:"partialResult"`
}

type toolStreamUpdateFrame struct {
	Type          string         `json:"type"`
	ToolCallID    string         `json:"toolCallId"`
	ToolName      string         `json:"toolName"`
	Delta         string         `json:"delta"`
	Text          string         `json:"text"`
	Output        string         `json:"output"`
	PartialResult *ompToolResult `json:"partialResult,omitempty"`
}

type toolExecutionEndFrame struct {
	Type       string          `json:"type"`
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args"`
	Result     ompToolResult   `json:"result"`
	IsError    bool            `json:"isError"`
}

type subagentLifecycleFrame struct {
	Type       string `json:"type"`
	SubagentID string `json:"subagentId"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Task       string `json:"task"`
	Status     string `json:"status"`
	Summary    string `json:"summary"`
	IsError    bool   `json:"isError"`
}

type promptResultFrame struct {
	Type           string            `json:"type"`
	ID             string            `json:"id"`
	AgentInvoked   bool              `json:"agentInvoked"`
	Status         string            `json:"status"`
	SessionSettled *bool             `json:"sessionSettled"`
	Error          *ompFlexibleError `json:"error,omitempty"`
}

type agentEndFrame struct {
	Type         string `json:"type"`
	WillContinue bool   `json:"willContinue,omitempty"`
}

type extensionErrorFrame struct {
	Type          string            `json:"type"`
	ExtensionPath string            `json:"extensionPath"`
	Event         string            `json:"event"`
	Error         *ompFlexibleError `json:"error"`
}

type noticeFrame struct {
	Type     string `json:"type"`
	Level    string `json:"level"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Message  string `json:"message"`
}

type extensionUIRequestFrame struct {
	Type        string          `json:"type"`
	ID          string          `json:"id"`
	Method      string          `json:"method"`
	Title       string          `json:"title,omitempty"`
	Message     string          `json:"message,omitempty"`
	Value       string          `json:"value,omitempty"`
	Placeholder string          `json:"placeholder,omitempty"`
	Prefill     string          `json:"prefill,omitempty"`
	Options     []string        `json:"options,omitempty"`
	Questions   json.RawMessage `json:"questions,omitempty"`
	TargetID    string          `json:"targetId,omitempty"`
}

func isOMPApprovalSelectPrompt(f extensionUIRequestFrame) bool {
	combined := strings.ToLower(strings.TrimSpace(f.Title + "\n" + f.Message))
	if strings.Contains(combined, "allow tool:") ||
		strings.Contains(combined, "permission") ||
		strings.Contains(combined, "approve") {
		return true
	}
	for _, opt := range f.Options {
		low := strings.ToLower(strings.TrimSpace(opt))
		if low == "approve" || low == "allow" || low == "allow once" || low == "deny" || low == "reject" ||
			strings.HasPrefix(low, "approve ") || strings.HasPrefix(low, "allow ") {
			return true
		}
	}
	return false
}

func buildOMPQuestionPrompt(f extensionUIRequestFrame, sessionID, turnID string) protocol.ApprovalRequest {
	promptText := strings.TrimSpace(f.Title)
	if msg := strings.TrimSpace(f.Message); msg != "" {
		if promptText != "" && promptText != msg {
			promptText += "\n\n" + msg
		} else {
			promptText = msg
		}
	}
	if promptText == "" {
		promptText = f.Method
	}

	var questions []protocol.QuestionPrompt
	if len(bytes.TrimSpace(f.Questions)) > 0 {
		var rawQs []struct {
			ID          string `json:"id"`
			Header      string `json:"header"`
			Question    string `json:"question"`
			MultiSelect bool   `json:"multiSelect"`
			AllowOther  bool   `json:"allowOther"`
			Multiline   bool   `json:"multiline"`
			IsSecret    bool   `json:"isSecret"`
			Placeholder string `json:"placeholder"`
			Prefill     string `json:"prefill"`
			Options     []struct {
				ID          string `json:"id"`
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		}
		if err := json.Unmarshal(f.Questions, &rawQs); err == nil && len(rawQs) > 0 {
			questions = make([]protocol.QuestionPrompt, 0, len(rawQs))
			for qi, rq := range rawQs {
				qid := strings.TrimSpace(rq.ID)
				if qid == "" {
					qid = fmt.Sprintf("q%d", qi+1)
				}
				opts := make([]protocol.QuestionOption, 0, len(rq.Options))
				for oi, ro := range rq.Options {
					oid := strings.TrimSpace(ro.ID)
					if oid == "" {
						oid = fmt.Sprintf("option-%d", oi)
					}
					lbl := strings.TrimSpace(ro.Label)
					if lbl == "" {
						lbl = oid
					}
					opts = append(opts, protocol.QuestionOption{
						ID:          oid,
						Label:       lbl,
						Description: strings.TrimSpace(ro.Description),
					})
				}
				questions = append(questions, protocol.QuestionPrompt{
					ID:           qid,
					Header:       strings.TrimSpace(rq.Header),
					Question:     strings.TrimSpace(rq.Question),
					MultiSelect:  rq.MultiSelect,
					Options:      opts,
					AllowOther:   rq.AllowOther || len(opts) == 0,
					Multiline:    rq.Multiline,
					InitialValue: rq.Prefill,
					Placeholder:  strings.TrimSpace(rq.Placeholder),
					IsSecret:     rq.IsSecret,
				})
			}
		}
	}

	if len(questions) == 0 {
		q := protocol.QuestionPrompt{
			ID:           f.ID,
			Header:       strings.TrimSpace(f.Title),
			Question:     promptText,
			Placeholder:  strings.TrimSpace(f.Placeholder),
			InitialValue: f.Prefill,
			Multiline:    f.Method == "editor",
			AllowOther:   f.Method != "select",
		}
		if f.Method == "select" {
			opts := make([]protocol.QuestionOption, 0, len(f.Options))
			for i, opt := range f.Options {
				label := opt
				if label == "" {
					label = "Empty value"
				}
				opts = append(opts, protocol.QuestionOption{
					ID:    fmt.Sprintf("option-%d", i),
					Label: label,
				})
			}
			q.Options = opts
		}
		questions = []protocol.QuestionPrompt{q}
	}

	return protocol.ApprovalRequest{
		ApprovalID: f.ID,
		SessionID:  sessionID,
		TurnID:     turnID,
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      strings.TrimSpace(f.Title),
		Message:    strings.TrimSpace(f.Message),
		Questions:  questions,
		Options:    []protocol.ApprovalDecision{protocol.DecisionAnswer, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC(),
	}
}

func buildOMPQuestionUIResponse(id, method string, rawOptions []string, res protocol.ApprovalResolution) extensionUIResponseFrame {
	if res.Decision == protocol.DecisionDeny || len(res.Answers) == 0 {
		cancelled := true
		return extensionUIResponseFrame{
			Type:      "extension_ui_response",
			ID:        id,
			Cancelled: &cancelled,
		}
	}
	ans := res.Answers[0]
	if method == "select" {
		if len(ans.OptionIDs) > 0 {
			var idx int
			if _, err := fmt.Sscanf(ans.OptionIDs[0], "option-%d", &idx); err == nil && idx >= 0 && idx < len(rawOptions) {
				v := rawOptions[idx]
				return extensionUIResponseFrame{
					Type:  "extension_ui_response",
					ID:    id,
					Value: &v,
				}
			}
			v := ans.OptionIDs[0]
			return extensionUIResponseFrame{
				Type:  "extension_ui_response",
				ID:    id,
				Value: &v,
			}
		}
		cancelled := true
		return extensionUIResponseFrame{
			Type:      "extension_ui_response",
			ID:        id,
			Cancelled: &cancelled,
		}
	}
	v := ans.Other
	return extensionUIResponseFrame{
		Type:  "extension_ui_response",
		ID:    id,
		Value: &v,
	}
}

type activeToolCall struct {
	toolCallID         string
	toolName           string
	intent             string
	argsRaw            json.RawMessage
	locations          []protocol.FileLocation
	filePaths          []string
	command            string
	cwd                string
	partialText        string
	emittedOutputBytes int
}

// --- Formatting & Mapping Helpers ---

func ompBaselineCapabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func formatPromptAndAttachments(worktreePath, prompt string, attachments []protocol.ContextAttachment) (string, []ompImage) {
	if len(attachments) == 0 {
		return prompt, nil
	}

	var blocks []string
	var images []ompImage

	for _, att := range attachments {
		if img, ok := adapter.DecodeImageAttachment(worktreePath, att); ok {
			images = append(images, ompImage{
				Type:     "image",
				Data:     img.Base64,
				MimeType: img.MimeType,
			})
			continue
		}

		var attrs []string
		if att.Kind != "" {
			attrs = append(attrs, fmt.Sprintf("kind=%q", att.Kind))
		}
		if att.Path != "" {
			attrs = append(attrs, fmt.Sprintf("path=%q", att.Path))
		}
		if att.StartLine > 0 {
			if att.EndLine >= att.StartLine {
				attrs = append(attrs, fmt.Sprintf("lines=\"%d-%d\"", att.StartLine, att.EndLine))
			} else {
				attrs = append(attrs, fmt.Sprintf("lines=\"%d\"", att.StartLine))
			}
		}
		attrStr := ""
		if len(attrs) > 0 {
			attrStr = " " + strings.Join(attrs, " ")
		}
		if att.Content != "" {
			blocks = append(blocks, fmt.Sprintf("<context_attachment%s>\n%s\n</context_attachment>", attrStr, att.Content))
		} else {
			blocks = append(blocks, fmt.Sprintf("<context_attachment%s></context_attachment>", attrStr))
		}
	}

	if len(blocks) == 0 {
		return prompt, images
	}
	prefix := strings.Join(blocks, "\n")
	if strings.TrimSpace(prompt) == "" {
		return prefix, images
	}
	return prefix + "\n\n" + prompt, images
}

func formatSteerMessage(instruction string, annotations []protocol.InlineAnnotation) string {
	if len(annotations) == 0 {
		return instruction
	}
	var notes []string
	for _, ann := range annotations {
		side := ann.Side
		if side == "" {
			side = "new"
		}
		notes = append(notes, fmt.Sprintf(
			"<diff_review_note file=%q side=%q line=\"%d\">%s</diff_review_note>",
			ann.FilePath, side, ann.Line, ann.Comment,
		))
	}
	joined := strings.Join(notes, "\n")
	if strings.TrimSpace(instruction) == "" {
		return joined
	}
	return joined + "\n\n" + instruction
}

func classifyToolCallKind(toolName string) string {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	if strings.HasPrefix(lower, "mcp__") || strings.HasPrefix(lower, "mcp_") {
		return "mcp"
	}
	switch lower {
	case "read", "read_file", "view":
		return "read"
	case "edit", "write", "write_file", "ast_edit", "apply_patch", "notebook_edit":
		return "edit"
	case "bash", "python", "sh", "shell", "execute":
		return "execute"
	case "grep", "find", "glob", "ast_grep", "web_search", "search":
		return "search"
	default:
		return "other"
	}
}

func classifyWorkLogKind(toolName string) string {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	switch lower {
	case "edit", "write", "write_file", "ast_edit", "apply_patch", "notebook_edit":
		return "edit"
	case "read", "read_file", "view":
		return "read"
	case "grep", "find", "glob", "ast_grep", "web_search", "search":
		return "search"
	case "task", "subagent":
		return "subagent"
	default:
		return "command"
	}
}

func classifyApprovalKind(toolName string) protocol.ApprovalKind {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	if strings.HasPrefix(lower, "mcp__") || strings.HasPrefix(lower, "mcp_") {
		return protocol.ApprovalExternalMCP
	}
	switch lower {
	case "edit", "write", "write_file", "ast_edit", "apply_patch", "notebook_edit":
		return protocol.ApprovalFileEdit
	case "fetch", "web_search", "web_fetch", "curl":
		return protocol.ApprovalNetwork
	default:
		return protocol.ApprovalCommand
	}
}

func extractToolArgsMeta(argsRaw json.RawMessage) (locations []protocol.FileLocation, filePaths []string, command string, cwd string) {
	if len(argsRaw) == 0 {
		return nil, nil, "", ""
	}
	var obj map[string]any
	if err := json.Unmarshal(argsRaw, &obj); err != nil {
		return nil, nil, "", ""
	}
	readStr := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
		return ""
	}
	readInt := func(keys ...string) int {
		for _, k := range keys {
			if f, ok := obj[k].(float64); ok && f > 0 {
				return int(f)
			}
		}
		return 0
	}

	if p := readStr("path", "file_path", "filePath"); p != "" {
		startLine := readInt("start_line", "startLine", "offset", "line")
		endLine := readInt("end_line", "endLine")
		locations = append(locations, protocol.FileLocation{
			Path:      p,
			StartLine: startLine,
			EndLine:   endLine,
		})
		filePaths = append(filePaths, p)
	}
	if rawPaths, ok := obj["paths"].([]any); ok {
		for _, item := range rawPaths {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				locations = append(locations, protocol.FileLocation{Path: s})
				filePaths = append(filePaths, s)
			}
		}
	}

	command = readStr("command", "cmd", "code")
	cwd = readStr("cwd", "workdir")
	return locations, filePaths, command, cwd
}

type toolResultDetails struct {
	Diff       string      `json:"diff"`
	Additions  int         `json:"additions"`
	Deletions  int         `json:"deletions"`
	TodoPhases []todoPhase `json:"todoPhases"`
	Phases     []todoPhase `json:"phases"`
	Todos      []todoTask  `json:"todos"`
	Tasks      []todoTask  `json:"tasks"`
}

func parseDiffUpdated(worktreeID, patch, fallbackPath string) protocol.DiffUpdatedPayload {
	var files []protocol.DiffFileStat
	var cur *protocol.DiffFileStat
	totalAdd := 0
	totalDel := 0

	flushCur := func() {
		if cur != nil && cur.Path != "" {
			files = append(files, *cur)
		}
		cur = nil
	}

	lines := strings.Split(patch, "\n")
	for _, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flushCur()
			parts := strings.Fields(line)
			p := ""
			oldP := ""
			if len(parts) >= 4 {
				oldP = strings.TrimPrefix(parts[2], "a/")
				p = strings.TrimPrefix(parts[3], "b/")
			}
			cur = &protocol.DiffFileStat{
				Path:   p,
				Status: "M",
			}
			if oldP != "" && p != "" && oldP != p {
				cur.OldPath = oldP
				cur.Status = "R"
			}
		case strings.HasPrefix(line, "new file mode "):
			if cur != nil {
				cur.Status = "A"
			}
		case strings.HasPrefix(line, "deleted file mode "):
			if cur != nil {
				cur.Status = "D"
			}
		case strings.HasPrefix(line, "--- "):
			src := strings.TrimSpace(strings.TrimPrefix(line, "--- "))
			if src == "/dev/null" && cur != nil {
				cur.Status = "A"
			}
		case strings.HasPrefix(line, "+++ "):
			dst := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if dst == "/dev/null" {
				if cur != nil {
					cur.Status = "D"
				}
			} else {
				cleanDst := strings.TrimPrefix(dst, "b/")
				if cur == nil {
					cur = &protocol.DiffFileStat{Path: cleanDst, Status: "M"}
				} else if cur.Path == "" {
					cur.Path = cleanDst
				}
			}
		case strings.HasPrefix(line, "+"):
			if cur == nil && fallbackPath != "" {
				cur = &protocol.DiffFileStat{Path: fallbackPath, Status: "M"}
			}
			if cur != nil {
				cur.Additions++
			}
			totalAdd++
		case strings.HasPrefix(line, "-"):
			if cur == nil && fallbackPath != "" {
				cur = &protocol.DiffFileStat{Path: fallbackPath, Status: "M"}
			}
			if cur != nil {
				cur.Deletions++
			}
			totalDel++
		}
	}
	flushCur()

	if len(files) == 0 && fallbackPath != "" && (totalAdd > 0 || totalDel > 0) {
		files = append(files, protocol.DiffFileStat{
			Path:      fallbackPath,
			Status:    "M",
			Additions: totalAdd,
			Deletions: totalDel,
		})
	}

	return protocol.DiffUpdatedPayload{
		WorktreeID:     worktreeID,
		Patch:          patch,
		Files:          files,
		TotalAdditions: totalAdd,
		TotalDeletions: totalDel,
	}
}

func mapTodoStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "done":
		return "done"
	case "in_progress", "inprogress", "active", "running":
		return "in_progress"
	case "skipped", "cancelled", "canceled":
		return "skipped"
	case "failed", "error":
		return "failed"
	default:
		return "pending"
	}
}

func flattenTodoPhases(phases []todoPhase) []protocol.PlanStep {
	var steps []protocol.PlanStep
	stepIdx := 0
	for _, ph := range phases {
		for _, t := range ph.Tasks {
			stepIdx++
			id := t.ID
			if id == "" {
				id = fmt.Sprintf("step-%d", stepIdx)
			}
			title := t.Content
			if title == "" {
				title = t.Title
			}
			steps = append(steps, protocol.PlanStep{
				ID:     id,
				Title:  title,
				Status: mapTodoStatus(t.Status),
			})
		}
	}
	return steps
}

func flattenTodoTasks(tasks []todoTask) []protocol.PlanStep {
	steps := make([]protocol.PlanStep, 0, len(tasks))
	for i, t := range tasks {
		id := t.ID
		if id == "" {
			id = fmt.Sprintf("step-%d", i+1)
		}
		title := t.Content
		if title == "" {
			title = t.Title
		}
		steps = append(steps, protocol.PlanStep{
			ID:     id,
			Title:  title,
			Status: mapTodoStatus(t.Status),
		})
	}
	return steps
}

func extractPlanSteps(detailsRaw, argsRaw json.RawMessage) ([]protocol.PlanStep, bool) {
	for _, raw := range []json.RawMessage{detailsRaw, argsRaw} {
		if len(raw) == 0 {
			continue
		}
		var d toolResultDetails
		if err := json.Unmarshal(raw, &d); err != nil {
			continue
		}
		if len(d.TodoPhases) > 0 {
			return flattenTodoPhases(d.TodoPhases), true
		}
		if len(d.Phases) > 0 {
			return flattenTodoPhases(d.Phases), true
		}
		if len(d.Todos) > 0 {
			return flattenTodoTasks(d.Todos), true
		}
		if len(d.Tasks) > 0 {
			return flattenTodoTasks(d.Tasks), true
		}
	}
	return nil, false
}

// --- Section 4.6 Approval Option Selection & Parsing ---

func hasSessionApprovalOption(options []string) bool {
	for _, opt := range options {
		if (strings.HasPrefix(opt, "Approve ") && strings.HasSuffix(opt, " for this session")) ||
			strings.HasPrefix(opt, "Always Approve") {
			return true
		}
	}
	return false
}

func matchApproveOnceOption(options []string) (string, bool) {
	for _, opt := range options {
		if opt == "Approve Once" || opt == "Approve" {
			return opt, true
		}
	}
	for _, opt := range options {
		if strings.HasPrefix(opt, "Approve ") &&
			!strings.HasSuffix(opt, "for this session") &&
			!strings.HasPrefix(opt, "Always ") {
			return opt, true
		}
	}
	return "", false
}

func buildApprovalUIResponse(reqID, method string, options []string, decision protocol.ApprovalDecision) extensionUIResponseFrame {
	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }

	if method == "confirm" {
		confirmed := decision == protocol.DecisionApproveOnce || decision == protocol.DecisionApproveSession
		return extensionUIResponseFrame{
			Type:      "extension_ui_response",
			ID:        reqID,
			Confirmed: boolPtr(confirmed),
		}
	}

	switch decision {
	case protocol.DecisionApproveOnce:
		if val, ok := matchApproveOnceOption(options); ok {
			return extensionUIResponseFrame{
				Type:  "extension_ui_response",
				ID:    reqID,
				Value: strPtr(val),
			}
		}
	case protocol.DecisionApproveSession:
		for _, opt := range options {
			if strings.HasPrefix(opt, "Approve ") && strings.HasSuffix(opt, " for this session") {
				return extensionUIResponseFrame{
					Type:  "extension_ui_response",
					ID:    reqID,
					Value: strPtr(opt),
				}
			}
		}
		for _, opt := range options {
			if strings.HasPrefix(opt, "Always Approve") {
				return extensionUIResponseFrame{
					Type:  "extension_ui_response",
					ID:    reqID,
					Value: strPtr(opt),
				}
			}
		}
		if val, ok := matchApproveOnceOption(options); ok {
			return extensionUIResponseFrame{
				Type:  "extension_ui_response",
				ID:    reqID,
				Value: strPtr(val),
			}
		}
	case protocol.DecisionDeny:
		for _, opt := range options {
			if opt == "Deny" {
				return extensionUIResponseFrame{
					Type:  "extension_ui_response",
					ID:    reqID,
					Value: strPtr(opt),
				}
			}
		}
		return extensionUIResponseFrame{
			Type:      "extension_ui_response",
			ID:        reqID,
			Cancelled: boolPtr(true),
		}
	}

	return extensionUIResponseFrame{
		Type:      "extension_ui_response",
		ID:        reqID,
		Cancelled: boolPtr(true),
	}
}

func parseApprovalPrompt(
	frame extensionUIRequestFrame,
	activeTools []*activeToolCall,
	sessionID string,
	turnID string,
	worktreePath string,
) protocol.ApprovalRequest {
	var toolName, reason, command, filePath string
	inCommandBlock := false

	rawText := frame.Title
	if frame.Message != "" {
		if rawText != "" {
			rawText += "\n" + frame.Message
		} else {
			rawText = frame.Message
		}
	}

	for _, rawLine := range strings.Split(rawText, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		switch {
		case strings.HasPrefix(trimmed, "Allow tool:"):
			toolName = strings.TrimSpace(strings.TrimPrefix(trimmed, "Allow tool:"))
			inCommandBlock = false
		case strings.HasPrefix(trimmed, "Reason:"):
			reason = strings.TrimSpace(strings.TrimPrefix(trimmed, "Reason:"))
			inCommandBlock = false
		case strings.HasPrefix(trimmed, "Path:"), strings.HasPrefix(trimmed, "File:"):
			_, val, _ := strings.Cut(trimmed, ":")
			filePath = strings.TrimSpace(val)
			inCommandBlock = false
		case strings.HasPrefix(trimmed, "Command:"):
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "Command:"))
			if rest != "" {
				command = strings.TrimSpace(strings.TrimPrefix(rest, "? "))
				inCommandBlock = false
			} else {
				inCommandBlock = true
			}
		default:
			if inCommandBlock && trimmed != "" && command == "" {
				command = strings.TrimSpace(strings.TrimPrefix(trimmed, "? "))
				inCommandBlock = false
			}
		}
	}

	var matched *activeToolCall
	for i := len(activeTools) - 1; i >= 0; i-- {
		tc := activeTools[i]
		if toolName == "" || strings.EqualFold(tc.toolName, toolName) {
			matched = tc
			break
		}
	}

	var toolCallID string
	cwd := worktreePath
	var filePaths []string
	seenPaths := make(map[string]struct{})
	addPath := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		if _, ok := seenPaths[p]; ok {
			return
		}
		seenPaths[p] = struct{}{}
		filePaths = append(filePaths, p)
	}
	addPath(filePath)
	if matched != nil {
		toolCallID = matched.toolCallID
		if toolName == "" {
			toolName = matched.toolName
		}
		if command == "" {
			command = matched.command
		}
		for _, p := range matched.filePaths {
			addPath(p)
		}
		if filePath == "" && len(filePaths) > 0 {
			filePath = filePaths[0]
		}
		if matched.cwd != "" {
			cwd = matched.cwd
		}
	}

	if reason == "" && frame.Title != "" && !strings.HasPrefix(strings.TrimSpace(frame.Title), "Allow tool:") {
		reason = strings.TrimSpace(frame.Title)
	}

	var opts []protocol.ApprovalDecision
	if frame.Method == "select" && hasSessionApprovalOption(frame.Options) {
		opts = []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionApproveSession,
			protocol.DecisionDeny,
		}
	} else {
		opts = []protocol.ApprovalDecision{
			protocol.DecisionApproveOnce,
			protocol.DecisionDeny,
		}
	}

	return protocol.ApprovalRequest{
		ApprovalID: frame.ID,
		SessionID:  sessionID,
		TurnID:     turnID,
		ToolCallID: toolCallID,
		Kind:       classifyApprovalKind(toolName),
		Command:    command,
		Cwd:        cwd,
		FilePath:   filePath,
		FilePaths:  filePaths,
		ReasonCode: reason,
		Options:    opts,
		CreatedAt:  time.Now().UTC(),
	}
}

func isPathWithinWorktree(worktreePath, targetPath string) bool {
	if strings.TrimSpace(worktreePath) == "" {
		return true
	}
	if strings.TrimSpace(targetPath) == "" {
		return false
	}
	absRoot, err := filepath.Abs(worktreePath)
	if err != nil {
		return false
	}
	fullTarget := targetPath
	if !filepath.IsAbs(fullTarget) {
		fullTarget = filepath.Join(absRoot, fullTarget)
	} else {
		fullTarget, err = filepath.Abs(fullTarget)
		if err != nil {
			return false
		}
	}

	cmpRoot := filepath.Clean(absRoot)
	cmpTarget := filepath.Clean(fullTarget)
	if runtime.GOOS == "windows" {
		cmpRoot = strings.ToLower(cmpRoot)
		cmpTarget = strings.ToLower(cmpTarget)
	}

	rel, err := filepath.Rel(cmpRoot, cmpTarget)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
		return false
	}
	return true
}
