// Package codex implements the Skein adapter.Driver and adapter.SessionHandle
// for `codex app-server --listen stdio:// -c analytics.enabled=false`.
//
// Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI package.
//   - Tolerates outbound Codex frames that omit `"jsonrpc": "2.0"`.
//   - Never writes blank lines to stdin; serializes compact JSON + '\n' under a write lock.
//   - Processes server->client approval requests on separate goroutines so stdout scanning never blocks.
package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

// codexEnvelope decodes all 3 frame shapes emitted by `codex app-server` on stdout:
//  1. Responses to client requests (`ID` non-null, `Method == ""`)
//  2. Server->client notifications (`ID` empty/null, `Method != ""`)
//  3. Server->client bidirectional requests (`ID` non-null, `Method != ""`)
//
// Note: `codex app-server` omits `"jsonrpc": "2.0"` on all outbound frames.
type codexEnvelope struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *codexRPCError  `json:"error,omitempty"`
}

type codexRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Inbound client->server frames omit `"jsonrpc"` to match Codex v2 canonical wire format.
type codexClientRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type codexClientNotification struct {
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type codexClientResultResponse struct {
	ID     json.RawMessage `json:"id"`
	Result any             `json:"result"`
}

type codexClientErrorResponse struct {
	ID    json.RawMessage `json:"id"`
	Error *codexRPCError  `json:"error"`
}

func hasNonNullID(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func normalizeIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return "s:" + s
		}
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err == nil {
		return "n:" + strconv.FormatInt(n, 10)
	}
	return "raw:" + string(trimmed)
}

func formatIDLabel(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return s
		}
	}
	return string(trimmed)
}

// --- Handshake, Thread & Turn Request/Response Schemas ---

type initializeParams struct {
	ClientInfo   clientInfo         `json:"clientInfo"`
	Capabilities clientCapabilities `json:"capabilities"`
}

type clientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Version string `json:"version"`
}

type clientCapabilities struct {
	ExperimentalAPI bool `json:"experimentalApi"`
}

type initializeResult struct {
	UserAgent      string `json:"userAgent,omitempty"`
	CodexHome      string `json:"codexHome,omitempty"`
	PlatformFamily string `json:"platformFamily,omitempty"`
	PlatformOS     string `json:"platformOs,omitempty"`
}

type threadStartParams struct {
	Cwd               string `json:"cwd,omitempty"`
	Model             string `json:"model,omitempty"`
	ApprovalPolicy    string `json:"approvalPolicy,omitempty"`
	Sandbox           string `json:"sandbox,omitempty"`
	ApprovalsReviewer string `json:"approvalsReviewer,omitempty"`
}

type threadResumeParams struct {
	ThreadID       string `json:"threadId"`
	Cwd            string `json:"cwd,omitempty"`
	Model          string `json:"model,omitempty"`
	ApprovalPolicy string `json:"approvalPolicy,omitempty"`
	Sandbox        string `json:"sandbox,omitempty"`
}

type modelListParams struct {
	Limit         int    `json:"limit,omitempty"`
	Cursor        string `json:"cursor,omitempty"`
	IncludeHidden bool   `json:"includeHidden"`
}

type codexReasoningEffortOption struct {
	ReasoningEffort string `json:"reasoningEffort"`
	Description     string `json:"description,omitempty"`
}

func (o *codexReasoningEffortOption) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*o = codexReasoningEffortOption{}
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*o = codexReasoningEffortOption{ReasoningEffort: s}
		return nil
	}
	type plain codexReasoningEffortOption
	var p plain
	if err := json.Unmarshal(trimmed, &p); err != nil {
		return err
	}
	*o = codexReasoningEffortOption(p)
	return nil
}

type codexModelEntry struct {
	ID                        string                       `json:"id"`
	Model                     string                       `json:"model,omitempty"`
	DisplayName               string                       `json:"displayName,omitempty"`
	Description               string                       `json:"description,omitempty"`
	Hidden                    bool                         `json:"hidden,omitempty"`
	IsDefault                 bool                         `json:"isDefault,omitempty"`
	ContextWindow             int64                        `json:"contextWindow,omitempty"`
	ModelContextWindow        int64                        `json:"modelContextWindow,omitempty"`
	DefaultReasoningEffort    string                       `json:"defaultReasoningEffort,omitempty"`
	SupportedReasoningEfforts []codexReasoningEffortOption `json:"supportedReasoningEfforts,omitempty"`
}

type modelListResult struct {
	Data       []codexModelEntry `json:"data"`
	Models     []codexModelEntry `json:"models,omitempty"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

func parseCodexModels(entries []codexModelEntry) []protocol.ModelInfo {
	if len(entries) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(entries))
	out := make([]protocol.ModelInfo, 0, len(entries))
	defaultIdx := -1

	for _, entry := range entries {
		if entry.Hidden {
			continue
		}
		id := strings.TrimSpace(entry.Model)
		if id == "" {
			id = strings.TrimSpace(entry.ID)
		}
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		displayName := strings.TrimSpace(entry.DisplayName)
		if displayName == "" {
			displayName = id
		}

		rawEfforts := make([]string, 0, len(entry.SupportedReasoningEfforts))
		for _, opt := range entry.SupportedReasoningEfforts {
			if s := strings.TrimSpace(opt.ReasoningEffort); s != "" {
				rawEfforts = append(rawEfforts, s)
			}
		}
		efforts := adapter.SortEffortLevels(rawEfforts)
		defaultEffort := adapter.NormalizeEffortLevel(entry.DefaultReasoningEffort)

		isDefault := false
		if entry.IsDefault && defaultIdx < 0 {
			isDefault = true
			defaultIdx = len(out)
		}

		ctxWin := entry.ContextWindow
		if ctxWin <= 0 {
			ctxWin = entry.ModelContextWindow
		}
		out = append(out, protocol.ModelInfo{
			ID:              id,
			DisplayName:     displayName,
			Provider:        "OpenAI",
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

const maxCodexCommandDescriptionRunes = 160

type skillsListParams struct {
	Cwds []string `json:"cwds,omitempty"`
}

type codexSkillEntry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ShortDesc   string `json:"shortDescription,omitempty"`
	Path        string `json:"path,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

type codexSkillsBucket struct {
	Cwd    string            `json:"cwd,omitempty"`
	Skills []codexSkillEntry `json:"skills,omitempty"`
}

type skillsListResult struct {
	Data   []codexSkillsBucket `json:"data,omitempty"`
	Skills []codexSkillEntry   `json:"skills,omitempty"`
}

func codexBuiltinCommands() []protocol.SlashCommand {
	return []protocol.SlashCommand{
		{Name: "plan", Description: "Switch to plan mode / propose a plan before editing", Source: "builtin"},
		{Name: "review", Description: "Review current workspace changes and diff", Source: "builtin"},
		{Name: "compact", Description: "Summarize conversation history to free context window", Source: "builtin"},
		{Name: "diff", Description: "Inspect current git diff", Source: "builtin"},
		{Name: "new", Description: "Start a fresh conversation", Source: "builtin"},
	}
}

func normalizeCodexCommandDescription(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	collapsed := strings.Join(fields, " ")
	runes := []rune(collapsed)
	if len(runes) > maxCodexCommandDescriptionRunes {
		return strings.TrimSpace(string(runes[:maxCodexCommandDescriptionRunes-1])) + "…"
	}
	return collapsed
}

func parseCodexSkills(raw json.RawMessage) ([]protocol.SlashCommand, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var res skillsListResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	entries := make([]codexSkillEntry, 0, len(res.Skills))
	for _, bucket := range res.Data {
		entries = append(entries, bucket.Skills...)
	}
	entries = append(entries, res.Skills...)
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]protocol.SlashCommand, 0, len(entries))
	for _, entry := range entries {
		if entry.Enabled != nil && !*entry.Enabled {
			continue
		}
		name := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(entry.Name), "/"))
		if name == "" {
			continue
		}
		desc := entry.Description
		if strings.TrimSpace(desc) == "" {
			desc = entry.ShortDesc
		}
		out = append(out, protocol.SlashCommand{
			Name:        name,
			Description: normalizeCodexCommandDescription(desc),
			Source:      "skill",
		})
	}
	return adapter.MergeSlashCommands(out), nil
}

type threadResponseResult struct {
	Thread struct {
		ID   string `json:"id"`
		Name string `json:"name,omitempty"`
	} `json:"thread"`
	Model string `json:"model,omitempty"`
}

type codexUserInput struct {
	Type string `json:"type"`           // "text" | "localImage" | "mention"
	Text string `json:"text,omitempty"` // for "text"
	Path string `json:"path,omitempty"` // for "localImage" | "mention"
	Name string `json:"name,omitempty"` // for "mention"
}

type turnStartParams struct {
	ThreadID       string           `json:"threadId"`
	Input          []codexUserInput `json:"input"`
	Cwd            string           `json:"cwd,omitempty"`
	Model          string           `json:"model,omitempty"`
	Effort         string           `json:"effort,omitempty"`
	ApprovalPolicy string           `json:"approvalPolicy,omitempty"`
	Sandbox        string           `json:"sandbox,omitempty"`
}

type turnStartResult struct {
	Turn codexTurnObject `json:"turn"`
}

type turnSteerParams struct {
	ThreadID       string           `json:"threadId"`
	ExpectedTurnID string           `json:"expectedTurnId"`
	Input          []codexUserInput `json:"input"`
}

type turnSteerResult struct {
	TurnID string `json:"turnId"`
}

type turnInterruptParams struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

type codexTurnObject struct {
	ID         string          `json:"id"`
	Status     string          `json:"status"`
	DurationMs *int64          `json:"durationMs,omitempty"`
	Error      *codexTurnError `json:"error,omitempty"`
}

type codexTurnError struct {
	Message        string          `json:"message"`
	CodexErrorInfo json.RawMessage `json:"codexErrorInfo,omitempty"`
	AdditionalInfo string          `json:"additionalDetails,omitempty"`
}

func (e *codexTurnError) isContextWindowExceeded() bool {
	if e == nil || len(e.CodexErrorInfo) == 0 {
		return false
	}
	raw := strings.ToLower(string(bytes.TrimSpace(e.CodexErrorInfo)))
	return strings.Contains(raw, "contextwindowexceeded") || strings.Contains(raw, "context_window_exceeded")
}

// --- Server->Client Notification Payloads ---

type turnLifecycleParams struct {
	ThreadID string          `json:"threadId"`
	Turn     codexTurnObject `json:"turn"`
}

type itemLifecycleParams struct {
	ThreadID string    `json:"threadId"`
	TurnID   string    `json:"turnId"`
	Item     codexItem `json:"item"`
}

type codexItem struct {
	Type             string                `json:"type"`
	ID               string                `json:"id"`
	Status           string                `json:"status,omitempty"`
	Text             string                `json:"text,omitempty"`
	Phase            string                `json:"phase,omitempty"`
	Command          string                `json:"command,omitempty"`
	Cwd              string                `json:"cwd,omitempty"`
	ExitCode         *int                  `json:"exitCode,omitempty"`
	DurationMs       *int64                `json:"durationMs,omitempty"`
	AggregatedOutput string                `json:"aggregatedOutput,omitempty"`
	CommandActions   []codexCommandAction  `json:"commandActions,omitempty"`
	Changes          []codexFileEditChange `json:"changes,omitempty"`
	Server           string                `json:"server,omitempty"`
	Tool             string                `json:"tool,omitempty"`
	Arguments        json.RawMessage       `json:"arguments,omitempty"`
	Query            string                `json:"query,omitempty"`
	Path             string                `json:"path,omitempty"`
	Prompt           string                `json:"prompt,omitempty"`
}

type codexCommandAction struct {
	Type string `json:"type"`
	Path string `json:"path,omitempty"`
}

type codexFileEditChange struct {
	Path string          `json:"path"`
	Kind json.RawMessage `json:"kind,omitempty"`
	Diff string          `json:"diff,omitempty"`
}

type itemDeltaParams struct {
	ThreadID     string `json:"threadId"`
	TurnID       string `json:"turnId"`
	ItemID       string `json:"itemId"`
	Delta        string `json:"delta,omitempty"`
	Diff         string `json:"diff,omitempty"`
	Patch        string `json:"patch,omitempty"`
	Path         string `json:"path,omitempty"`
	Message      string `json:"message,omitempty"`
	SummaryIndex int    `json:"summaryIndex,omitempty"`
}

type turnDiffUpdatedParams struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
	Diff     string `json:"diff"`
}

type turnPlanUpdatedParams struct {
	ThreadID    string          `json:"threadId"`
	TurnID      string          `json:"turnId"`
	Explanation string          `json:"explanation,omitempty"`
	Plan        []codexPlanStep `json:"plan"`
}

type codexPlanStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}

type tokenUsageUpdatedParams struct {
	ThreadID           string `json:"threadId"`
	TurnID             string `json:"turnId"`
	ModelContextWindow int64  `json:"modelContextWindow,omitempty"`
	TokenUsage         struct {
		Last               codexTokenBreakdown `json:"last"`
		Total              codexTokenBreakdown `json:"total"`
		ModelContextWindow int64               `json:"modelContextWindow,omitempty"`
		ContextWindow      int64               `json:"contextWindow,omitempty"`
	} `json:"tokenUsage"`
}

type codexTokenBreakdown struct {
	InputTokens           int64 `json:"inputTokens"`
	OutputTokens          int64 `json:"outputTokens"`
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	CacheWriteInputTokens int64 `json:"cacheWriteInputTokens"`
	TotalTokens           int64 `json:"totalTokens"`
}

func (b codexTokenBreakdown) hasAny() bool {
	return b.InputTokens > 0 ||
		b.OutputTokens > 0 ||
		b.ReasoningOutputTokens > 0 ||
		b.CachedInputTokens > 0 ||
		b.CacheWriteInputTokens > 0 ||
		b.TotalTokens > 0
}

type threadNameUpdatedParams struct {
	ThreadID   string `json:"threadId"`
	ThreadName string `json:"threadName"`
	Name       string `json:"name,omitempty"`
}

type threadStatusChangedParams struct {
	ThreadID string          `json:"threadId"`
	Status   json.RawMessage `json:"status"`
}

type serverRequestResolvedParams struct {
	ThreadID  string          `json:"threadId"`
	RequestID json.RawMessage `json:"requestId"`
}

type errorNotificationParams struct {
	ThreadID  string          `json:"threadId,omitempty"`
	TurnID    string          `json:"turnId,omitempty"`
	WillRetry bool            `json:"willRetry"`
	Error     *codexTurnError `json:"error"`
}

// --- Server->Client Bidirectional Approval Schemas ---

type codexUserInputOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type codexUserInputQuestion struct {
	ID       string                 `json:"id"`
	Header   string                 `json:"header,omitempty"`
	Question string                 `json:"question"`
	IsOther  bool                   `json:"isOther,omitempty"`
	IsSecret bool                   `json:"isSecret,omitempty"`
	Options  []codexUserInputOption `json:"options,omitempty"`
}

type approvalRequestParams struct {
	ApprovalID             string                   `json:"approvalId,omitempty"`
	ThreadID               string                   `json:"threadId,omitempty"`
	TurnID                 string                   `json:"turnId,omitempty"`
	ItemID                 string                   `json:"itemId,omitempty"`
	Command                string                   `json:"command,omitempty"`
	Cwd                    string                   `json:"cwd,omitempty"`
	Reason                 string                   `json:"reason,omitempty"`
	GrantRoot              string                   `json:"grantRoot,omitempty"`
	NetworkApprovalContext json.RawMessage          `json:"networkApprovalContext,omitempty"`
	Permissions            json.RawMessage          `json:"permissions,omitempty"`
	ServerName             string                   `json:"serverName,omitempty"`
	Message                string                   `json:"message,omitempty"`
	Mode                   string                   `json:"mode,omitempty"`
	RequestedSchema        json.RawMessage          `json:"requestedSchema,omitempty"`
	Questions              []codexUserInputQuestion `json:"questions,omitempty"`
}

type decisionApprovalResponse struct {
	Decision string `json:"decision"`
}

type permissionsApprovalResponse struct {
	Permissions json.RawMessage `json:"permissions"`
	Scope       string          `json:"scope"`
}

type elicitationResponse struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content"`
}

type codexUserInputAnswerEntry struct {
	Answers []string `json:"answers"`
}

type codexUserInputResponse struct {
	Answers map[string]codexUserInputAnswerEntry `json:"answers"`
}

func buildCodexUserInputWireResult(questions []protocol.QuestionPrompt, answers []protocol.QuestionAnswer, cancelled bool) any {
	res := codexUserInputResponse{
		Answers: make(map[string]codexUserInputAnswerEntry, len(questions)),
	}
	if cancelled {
		return res
	}
	byID := make(map[string]protocol.QuestionAnswer, len(answers))
	for _, a := range answers {
		byID[strings.TrimSpace(a.QuestionID)] = a
	}
	for _, q := range questions {
		ans, ok := byID[q.ID]
		if !ok {
			continue
		}
		optByID := make(map[string]string, len(q.Options))
		for _, o := range q.Options {
			optByID[o.ID] = o.Label
		}
		var vals []string
		for _, oid := range ans.OptionIDs {
			if label, found := optByID[oid]; found {
				vals = append(vals, label)
			} else if strings.TrimSpace(oid) != "" {
				vals = append(vals, oid)
			}
		}
		if trimmed := strings.TrimSpace(ans.Other); trimmed != "" {
			vals = append(vals, trimmed)
		}
		if len(vals) > 0 {
			res.Answers[q.ID] = codexUserInputAnswerEntry{Answers: vals}
		}
	}
	return res
}

func buildApprovalWireResult(method string, rawPermissions json.RawMessage, decision protocol.ApprovalDecision, cancelled bool) any {
	switch method {
	case "item/permissions/requestApproval":
		if cancelled || decision == protocol.DecisionDeny {
			return permissionsApprovalResponse{
				Permissions: json.RawMessage("{}"),
				Scope:       "turn",
			}
		}
		perms := bytes.TrimSpace(rawPermissions)
		if len(perms) == 0 || bytes.Equal(perms, []byte("null")) {
			perms = []byte("{}")
		}
		scope := "turn"
		if decision == protocol.DecisionApproveSession {
			scope = "session"
		}
		return permissionsApprovalResponse{
			Permissions: json.RawMessage(perms),
			Scope:       scope,
		}

	case "mcpServer/elicitation/request":
		if cancelled {
			return elicitationResponse{Action: "cancel", Content: nil}
		}
		switch decision {
		case protocol.DecisionApproveOnce, protocol.DecisionApproveSession:
			return elicitationResponse{Action: "accept", Content: map[string]any{}}
		default:
			return elicitationResponse{Action: "decline", Content: nil}
		}

	default:
		// item/commandExecution/requestApproval, item/fileChange/requestApproval
		if cancelled {
			return decisionApprovalResponse{Decision: "cancel"}
		}
		switch decision {
		case protocol.DecisionApproveOnce:
			return decisionApprovalResponse{Decision: "accept"}
		case protocol.DecisionApproveSession:
			return decisionApprovalResponse{Decision: "acceptForSession"}
		default:
			return decisionApprovalResponse{Decision: "decline"}
		}
	}
}

// --- AccessMode, ThreadStatus, Attachment & Unified Diff Helpers ---

func mapAccessMode(mode protocol.AccessMode) (approvalPolicy string, sandbox string, err error) {
	switch mode {
	case "", protocol.AccessAsk:
		return "untrusted", "workspace-write", nil
	case protocol.AccessAutoEdit:
		return "on-request", "workspace-write", nil
	case protocol.AccessFullAuto:
		return "never", "danger-full-access", nil
	case protocol.AccessPlan:
		return "untrusted", "read-only", nil
	default:
		return "", "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported access_mode %q", mode),
			map[string]any{"access_mode": string(mode)},
		)
	}
}

// parseThreadStatus maps Codex v2 thread/status/changed status (either string or
// tagged object `{"type":"active","activeFlags":["waitingOnApproval"]}`) to protocol.SessionStatus.
func parseThreadStatus(raw json.RawMessage) (protocol.SessionStatus, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}

	var statusType string
	var activeFlags []string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &statusType); err != nil {
			return "", false
		}
	} else {
		var obj struct {
			Type        string   `json:"type"`
			ActiveFlags []string `json:"activeFlags,omitempty"`
		}
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return "", false
		}
		statusType = obj.Type
		activeFlags = obj.ActiveFlags
	}

	switch statusType {
	case "active", "running", "inProgress":
		for _, f := range activeFlags {
			if f == "waitingOnApproval" || f == "waitingOnUserInput" {
				return protocol.SessionWaitingApproval, true
			}
		}
		return protocol.SessionRunning, true
	case "waitingOnApproval":
		return protocol.SessionWaitingApproval, true
	case "idle", "notLoaded":
		return protocol.SessionIdle, true
	case "systemError", "error":
		return protocol.SessionError, true
	default:
		return "", false
	}
}

func isImageExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}

// buildTurnInputs maps a TurnRequest's Prompt and ContextAttachments into Codex v2 input items
// per docs/harness-protocols.md Section 2.3.
func buildTurnInputs(worktreePath, prompt string, attachments []protocol.ContextAttachment) []codexUserInput {
	return buildTurnInputsWithImageMaterializer(worktreePath, prompt, attachments, nil)
}

func buildTurnInputsWithImageMaterializer(
	worktreePath, prompt string,
	attachments []protocol.ContextAttachment,
	materializeImage func(adapter.ImageAttachmentData) (string, error),
) []codexUserInput {
	var contextBlocks []string
	var structured []codexUserInput
	trimmedWorktree := strings.TrimSpace(worktreePath)

	for _, att := range attachments {
		hasRange := att.StartLine > 0 || att.EndLine > 0
		if !hasRange && strings.TrimSpace(att.Content) != "" && materializeImage != nil {
			if img, ok := adapter.DecodeImageAttachment("", att); ok {
				if localPath, err := materializeImage(img); err == nil && strings.TrimSpace(localPath) != "" {
					structured = append(structured, codexUserInput{
						Type: "localImage",
						Path: localPath,
					})
					continue
				}
			}
		}
		if att.Kind == "file" && !hasRange && att.Path != "" {
			resolvedPath := att.Path
			if !filepath.IsAbs(resolvedPath) && trimmedWorktree != "" {
				resolvedPath = filepath.Join(trimmedWorktree, resolvedPath)
			}
			if isImageExtension(att.Path) {
				structured = append(structured, codexUserInput{
					Type: "localImage",
					Path: resolvedPath,
				})
				continue
			}
			structured = append(structured, codexUserInput{
				Type: "mention",
				Name: filepath.Base(att.Path),
				Path: resolvedPath,
			})
			if att.Content != "" {
				contextBlocks = append(contextBlocks, formatContextAttachmentXML(att))
			}
			continue
		}
		contextBlocks = append(contextBlocks, formatContextAttachmentXML(att))
	}

	var textBuilder strings.Builder
	if len(contextBlocks) > 0 {
		textBuilder.WriteString(strings.Join(contextBlocks, "\n"))
		if prompt != "" {
			textBuilder.WriteString("\n\n")
		}
	}
	textBuilder.WriteString(prompt)

	inputs := make([]codexUserInput, 0, 1+len(structured))
	if textBuilder.Len() > 0 || len(structured) == 0 {
		inputs = append(inputs, codexUserInput{
			Type: "text",
			Text: textBuilder.String(),
		})
	}
	inputs = append(inputs, structured...)
	return inputs
}

func formatContextAttachmentXML(att protocol.ContextAttachment) string {
	var attrs []string
	if att.Kind != "" && att.Kind != "file" && att.Kind != "range" {
		attrs = append(attrs, fmt.Sprintf("kind=%q", att.Kind))
	}
	if att.Path != "" {
		attrs = append(attrs, fmt.Sprintf("path=%q", att.Path))
	}
	if att.StartLine > 0 && att.EndLine > 0 {
		attrs = append(attrs, fmt.Sprintf("lines=\"%d-%d\"", att.StartLine, att.EndLine))
	} else if att.StartLine > 0 {
		attrs = append(attrs, fmt.Sprintf("lines=\"%d\"", att.StartLine))
	}
	attrStr := ""
	if len(attrs) > 0 {
		attrStr = " " + strings.Join(attrs, " ")
	}
	return fmt.Sprintf("<context_attachment%s>%s</context_attachment>", attrStr, att.Content)
}

// buildSteerInputs formats InlineAnnotations (`<diff_review_note ...>`) and mid-turn instructions.
func buildSteerInputs(instruction string, annotations []protocol.InlineAnnotation) []codexUserInput {
	return buildSteerInputsWithAttachments("", instruction, annotations, nil, nil)
}

func buildSteerInputsWithAttachments(
	worktreePath string,
	instruction string,
	annotations []protocol.InlineAnnotation,
	attachments []protocol.ContextAttachment,
	materialize func(adapter.ImageAttachmentData) (string, error),
) []codexUserInput {
	var parts []string
	for _, ann := range annotations {
		side := ann.Side
		if side == "" {
			side = "new"
		}
		parts = append(parts, fmt.Sprintf(
			"<diff_review_note file=%q side=%q line=\"%d\">%s</diff_review_note>",
			ann.FilePath,
			side,
			ann.Line,
			ann.Comment,
		))
	}
	var text strings.Builder
	if len(parts) > 0 {
		text.WriteString(strings.Join(parts, "\n"))
		if instruction != "" {
			text.WriteString("\n\n")
		}
	}
	text.WriteString(instruction)
	if len(attachments) == 0 {
		return []codexUserInput{{
			Type: "text",
			Text: text.String(),
		}}
	}
	return buildTurnInputsWithImageMaterializer(worktreePath, text.String(), attachments, materialize)
}

// ParseUnifiedDiff parses a turn-level unified git diff into per-file DiffFileStats and line totals.
func ParseUnifiedDiff(patch string) (files []protocol.DiffFileStat, totalAdditions int, totalDeletions int) {
	if strings.TrimSpace(patch) == "" {
		return nil, 0, 0
	}

	var cur *protocol.DiffFileStat
	inHunk := false

	flush := func() {
		if cur != nil && (cur.Path != "" || cur.OldPath != "") {
			if cur.Path == "" {
				cur.Path = cur.OldPath
			}
			if cur.Status == "" {
				cur.Status = "M"
			}
			files = append(files, *cur)
		}
		cur = nil
		inHunk = false
	}

	lines := strings.Split(patch, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")

		if strings.HasPrefix(line, "diff --git ") {
			flush()
			oldP, newP := parseDiffGitHeader(line)
			cur = &protocol.DiffFileStat{
				Path:   newP,
				Status: "M",
			}
			if oldP != "" && newP != "" && oldP != newP {
				cur.OldPath = oldP
			}
			continue
		}

		if !inHunk {
			if strings.HasPrefix(line, "new file mode ") {
				if cur == nil {
					cur = &protocol.DiffFileStat{}
				}
				cur.Status = "A"
				continue
			}
			if strings.HasPrefix(line, "deleted file mode ") {
				if cur == nil {
					cur = &protocol.DiffFileStat{}
				}
				cur.Status = "D"
				continue
			}
			if strings.HasPrefix(line, "rename from ") {
				if cur == nil {
					cur = &protocol.DiffFileStat{}
				}
				cur.OldPath = trimDiffPath(strings.TrimPrefix(line, "rename from "), false)
				cur.Status = "R"
				continue
			}
			if strings.HasPrefix(line, "rename to ") {
				if cur == nil {
					cur = &protocol.DiffFileStat{}
				}
				cur.Path = trimDiffPath(strings.TrimPrefix(line, "rename to "), false)
				cur.Status = "R"
				continue
			}
			if strings.HasPrefix(line, "--- ") {
				target := strings.TrimSpace(strings.TrimPrefix(line, "--- "))
				if cur == nil {
					cur = &protocol.DiffFileStat{Status: "M"}
				}
				if target == "/dev/null" {
					cur.Status = "A"
				} else if p := trimDiffPath(target, true); p != "" && cur.Path == "" {
					cur.Path = p
				}
				continue
			}
			if strings.HasPrefix(line, "+++ ") {
				target := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
				if cur == nil {
					cur = &protocol.DiffFileStat{Status: "M"}
				}
				if target == "/dev/null" {
					cur.Status = "D"
				} else if p := trimDiffPath(target, true); p != "" {
					cur.Path = p
				}
				continue
			}
		}

		if strings.HasPrefix(line, "@@ ") {
			if cur == nil {
				cur = &protocol.DiffFileStat{Status: "M"}
			}
			inHunk = true
			continue
		}

		if inHunk && cur != nil {
			if strings.HasPrefix(line, "+") {
				cur.Additions++
				totalAdditions++
			} else if strings.HasPrefix(line, "-") {
				cur.Deletions++
				totalDeletions++
			}
		}
	}
	flush()
	return files, totalAdditions, totalDeletions
}

func parseDiffGitHeader(line string) (oldPath, newPath string) {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "diff --git "))
	// Common unquoted form: `a/foo/bar.go b/foo/bar.go`
	if idx := strings.Index(rest, " b/"); idx > 0 && strings.HasPrefix(rest, "a/") {
		return rest[2:idx], rest[idx+3:]
	}
	fields := strings.Fields(rest)
	if len(fields) >= 2 {
		return trimDiffPath(fields[0], true), trimDiffPath(fields[len(fields)-1], true)
	}
	return "", ""
}

func trimDiffPath(raw string, stripABPrefix bool) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '\t'); idx >= 0 {
		s = s[:idx]
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if unq, err := strconv.Unquote(s); err == nil {
			s = unq
		} else {
			s = s[1 : len(s)-1]
		}
	}
	if stripABPrefix {
		if strings.HasPrefix(s, "a/") || strings.HasPrefix(s, "b/") {
			s = s[2:]
		}
	}
	return s
}

func countPatchLines(diff string) (additions int, deletions int) {
	if strings.TrimSpace(diff) == "" {
		return 0, 0
	}
	inHunk := false
	hasHeaders := false
	for _, rawLine := range strings.Split(diff, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if strings.HasPrefix(line, "@@ ") {
			inHunk = true
			hasHeaders = true
			continue
		}
		if !inHunk && (strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "diff --git ")) {
			hasHeaders = true
			continue
		}
		if inHunk || !hasHeaders {
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") {
				additions++
			} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- ") {
				deletions++
			}
		}
	}
	return additions, deletions
}
