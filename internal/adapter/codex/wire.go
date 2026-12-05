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

type threadForkParams struct {
	ThreadID          string `json:"threadId"`
	Cwd               string `json:"cwd,omitempty"`
	Model             string `json:"model,omitempty"`
	ApprovalPolicy    string `json:"approvalPolicy,omitempty"`
	Sandbox           string `json:"sandbox,omitempty"`
	ApprovalsReviewer string `json:"approvalsReviewer,omitempty"`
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
	ThreadID   string `json:"threadId"`
	TurnID     string `json:"turnId"`
	TokenUsage struct {
		Last  codexTokenBreakdown `json:"last"`
		Total codexTokenBreakdown `json:"total"`
	} `json:"tokenUsage"`
}

type codexTokenBreakdown struct {
	InputTokens           int64 `json:"inputTokens"`
	OutputTokens          int64 `json:"outputTokens"`
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	TotalTokens           int64 `json:"totalTokens"`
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

type approvalRequestParams struct {
	ApprovalID             string          `json:"approvalId,omitempty"`
	ThreadID               string          `json:"threadId,omitempty"`
	TurnID                 string          `json:"turnId,omitempty"`
	ItemID                 string          `json:"itemId,omitempty"`
	Command                string          `json:"command,omitempty"`
	Cwd                    string          `json:"cwd,omitempty"`
	Reason                 string          `json:"reason,omitempty"`
	GrantRoot              string          `json:"grantRoot,omitempty"`
	NetworkApprovalContext json.RawMessage `json:"networkApprovalContext,omitempty"`
	Permissions            json.RawMessage `json:"permissions,omitempty"`
	ServerName             string          `json:"serverName,omitempty"`
	Message                string          `json:"message,omitempty"`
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
func buildTurnInputs(prompt string, attachments []protocol.ContextAttachment) []codexUserInput {
	var contextBlocks []string
	var structured []codexUserInput

	for _, att := range attachments {
		hasRange := att.StartLine > 0 || att.EndLine > 0
		if att.Kind == "file" && !hasRange && att.Path != "" {
			if isImageExtension(att.Path) {
				structured = append(structured, codexUserInput{
					Type: "localImage",
					Path: att.Path,
				})
				continue
			}
			structured = append(structured, codexUserInput{
				Type: "mention",
				Name: filepath.Base(att.Path),
				Path: att.Path,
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
	if att.Path != "" {
		attrs = append(attrs, fmt.Sprintf("path=%q", att.Path))
	}
	if att.StartLine > 0 && att.EndLine > 0 {
		attrs = append(attrs, fmt.Sprintf("lines=\"%d-%d\"", att.StartLine, att.EndLine))
	} else if att.StartLine > 0 {
		attrs = append(attrs, fmt.Sprintf("lines=\"%d\"", att.StartLine))
	}
	if att.Kind != "" && att.Kind != "file" && att.Kind != "range" {
		attrs = append(attrs, fmt.Sprintf("kind=%q", att.Kind))
	}
	attrStr := ""
	if len(attrs) > 0 {
		attrStr = " " + strings.Join(attrs, " ")
	}
	return fmt.Sprintf("<context_attachment%s>%s</context_attachment>", attrStr, att.Content)
}

// buildSteerInputs formats InlineAnnotations (`<diff_review_note ...>`) and mid-turn instructions.
func buildSteerInputs(instruction string, annotations []protocol.InlineAnnotation) []codexUserInput {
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
	return []codexUserInput{{
		Type: "text",
		Text: text.String(),
	}}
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
